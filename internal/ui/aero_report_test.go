package ui

import (
	"strings"
	"testing"

	"foldfly/internal/i18n"
)

func aeroDeepFixture() AeroDeepInput {
	return AeroDeepInput{
		Polar: AeroPolarView{
			BestGlide:           PolarOperatingPoint{AlphaDeg: 4.25, LD: 12.345, Speed: 6.75},
			MinSink:             PolarOperatingPoint{AlphaDeg: 6.25, SinkRate: 0.09, Speed: 5.5},
			StallAngleDeg:       14.25,
			ClMax:               1.234,
			StallSpeed:          4.15,
			ReynoldsAtBestGlide: 34000,
			VortexLiftSharePct:  31.25,
			Stability:           StabilityModes{ShortPeriodPeriod: 1.234, ShortPeriodDamping: 0.25, PhugoidPeriod: 7.891, PhugoidDamping: 0.0123},
			Span:                0.12,
		},
		Phases: []TrajectoryPhaseView{{
			Label:         "第一阶段",
			LabelKey:      "① 高速爬升转换段",
			StartTime:     0.25,
			EndTime:       2.35,
			StartX:        0,
			EndX:          8.86,
			DistanceShare: 32.6,
			SummaryKey:    "顶点空速降至 {speed} m/s，焦点后置静稳定力矩压低机头，捕获配平滑翔角。",
			SummaryVars:   i18n.Vars{"speed": "9.4"},
		}},
		Sweep: LaunchSweepView{
			BestDistance: LaunchSweepPoint{Angle: 15, Distance: 69.14},
			BestDuration: LaunchSweepPoint{Angle: 20, Duration: 27.9},
		},
		PlaneID: "dart",
	}
}

func TestRenderAeroDeepHtmlFormatsPolarAndPhases(t *testing.T) {
	html := RenderAeroDeepHtml(aeroDeepFixture(), i18n.ZH)
	for _, want := range []string{
		`<p class="aero-deep-intro">`, `<div class="phase-list">`,
		"12.35", "4.3°", "6.8 m/s", "0.09 m/s", "α=14.3° (CL=1.23, V_s=4.2 m/s)",
		"T_sp=1.23 s (ζ=0.25)", "T_ph=7.89 s (ζ=0.012)",
		"0.3s → 2.4s · 0.0m → 8.9m（占 33%）",
		"15° (69.1m) · 滞空 20° (27.9s)", "Re ≈ 34.0×10³",
		"31.3%", "h &lt; 12.0 cm", "McCormick 减阻垫升",
		"设计者调校手记 · Smithsonian NASM", "窄三角翼",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("deep report missing %q", want)
		}
	}
	if strings.Contains(html, "h < 12.0") {
		t.Error("ground-effect less-than sign must be escaped")
	}
}

func TestRenderAeroDeepHtmlTranslatesAndUsesFreestyleFallback(t *testing.T) {
	in := aeroDeepFixture()
	in.PlaneID = "unknown-plane"
	html := RenderAeroDeepHtml(in, i18n.EN)
	for _, want := range []string{
		"Best glide ratio", "Critical stall point", "Designer trim notes ·",
		"High-speed climb transition", "Free Design Studio",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("EN deep report missing %q", want)
		}
	}
	if strings.Contains(html, "Smithsonian NASM") {
		t.Error("unknown plane must use the freestyle trim note")
	}
}

func TestRenderAeroDeepHtmlEscapesUserText(t *testing.T) {
	payload := `"><script>alert('x')</script>`
	original := DesignerTrimNotes["dart"]
	DesignerTrimNotes["dart"] = DesignerTrimNote{Source: payload, Trim: payload}
	t.Cleanup(func() { DesignerTrimNotes["dart"] = original })

	in := aeroDeepFixture()
	in.Phases[0].LabelKey = ""
	in.Phases[0].Label = payload
	in.Phases[0].SummaryKey = ""
	in.Phases[0].Summary = payload
	in.Phases[0].SummaryVars = i18n.Vars{"speed": payload}
	html := RenderAeroDeepHtml(in, i18n.ZH)
	if strings.Contains(html, "<script>") || strings.Contains(html, `"" on`) {
		t.Fatalf("deep report contains unescaped payload: %s", html)
	}
	if got := strings.Count(html, "&lt;script&gt;"); got < 4 {
		t.Fatalf("expected at least four escaped payloads, got %d", got)
	}
}
