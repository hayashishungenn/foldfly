package ui

import (
	"strings"
	"testing"

	"foldfly/internal/i18n"
	"foldfly/internal/paper"
)

func TestRenderMaterialInfoValuesAndInvalidInput(t *testing.T) {
	html := RenderMaterialInfo(paper.GradeCopy, 80, i18n.ZH)
	for _, want := range []string{
		"厚度 100 µm", "挺度 MD 0.35 / CD 0.20 mN·m",
		"各向异性 1.75", "最小折痕半径 0.60 mm", "折痕利落度 78%",
		"日常办公标准纸", "（经验参数库估算，非实测）",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("material info missing %q: %s", want, html)
		}
	}
	if Get := RenderMaterialInfo("unknown-grade", 80, i18n.ZH); Get != "" {
		t.Errorf("invalid grade should render nothing, got %q", Get)
	}
	if got := RenderMaterialInfo(paper.GradeCopy, -1, i18n.ZH); got != "" {
		t.Errorf("invalid grammage should render nothing, got %q", got)
	}
	en := RenderMaterialInfo(paper.GradeCopy, 80, i18n.EN)
	if !strings.Contains(en, "Thickness 100 µm") || !strings.Contains(en, "not measured") {
		t.Errorf("EN material info = %q", en)
	}
}

func TestRenderMaterialProfileAndDetailsEscapeCustomText(t *testing.T) {
	payload := `"><script>alert('x')</script>`
	profile, err := paper.NewMaterialProfile(paper.GradeCopy, 80)
	if err != nil {
		t.Fatal(err)
	}
	profile.Grade.Hint = payload
	profile.Grade.Name = payload
	html := RenderMaterialProfile(profile, i18n.ZH) + RenderMaterialDetails(paper.GradeCopy, 80, i18n.ZH)
	if strings.Contains(html, "<script>") || strings.Contains(html, `"" on`) {
		t.Fatalf("material markup contains unescaped payload: %s", html)
	}
	if !strings.Contains(html, "&lt;script&gt;") || !strings.Contains(html, "&#39;x&#39;") {
		t.Fatalf("escaped payload missing: %s", html)
	}
}

func TestRenderWeightHint(t *testing.T) {
	if got := RenderWeightHint(70, i18n.ZH); !strings.Contains(got, "轻薄草稿纸") {
		t.Errorf("70 gsm hint = %q", got)
	}
	if got := RenderWeightHint(80, i18n.EN); !strings.Contains(got, "Sky King") {
		t.Errorf("80 gsm EN hint = %q", got)
	}
	if got := RenderWeightHint(120, i18n.ZH); got != "" {
		t.Errorf("unsupported grammage must not invent a hint: %q", got)
	}
}

func TestRenderPaperGuideEscapesAndSelects(t *testing.T) {
	payload := `"><script>alert('x')</script>`
	html := RenderPaperGuide(PaperGuideInput{
		Papers: []PaperGuideEntry{
			{ID: "a4", Name: "A4", Dimensions: "210 × 297 mm", Hint: "ISO √2", Selected: true},
			{ID: payload, Name: payload, Hint: payload},
		},
		Weights:   []int{70, 80, 100},
		GSM:       80,
		GradeName: payload,
		GradeHint: payload,
	}, i18n.ZH)
	if strings.Contains(html, "<script>") || strings.Contains(html, `"" on`) {
		t.Fatalf("paper guide contains unescaped payload: %s", html)
	}
	for _, want := range []string{
		`data-paper="a4" aria-pressed="true"`, `data-paper="&quot;&gt;&lt;script&gt;`,
		`data-weight="80" aria-pressed="true"`, "80 gsm",
		"日常打印纸 · 户田拓夫 Sky King 滞空纪录同款克重",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("paper guide missing %q: %s", want, html)
		}
	}
	empty := RenderPaperGuide(PaperGuideInput{Weights: []int{80}, GSM: 80}, i18n.ZH)
	if !strings.Contains(empty, "80 gsm") {
		t.Fatalf("empty paper list should still render weights: %q", empty)
	}
}
