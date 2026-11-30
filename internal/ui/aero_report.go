package ui

import "foldfly/internal/i18n"

// FreestylePlaneID is the custom-design plane marker used by the TS baseline.
const FreestylePlaneID = "freestyle"

// DesignerTrimNote is the static per-plane tuning note from the TS templates.
type DesignerTrimNote struct {
	Source string
	Trim   string
}

// DesignerTrimNotes mirrors DESIGNER_TRIM_NOTES in src/ui/templates.ts. The
// entries are source text keys: they are fed through i18n and escaped at render
// time, so a caller may safely override an entry with untrusted text.
var DesignerTrimNotes = map[string]DesignerTrimNote{
	"dart": {
		Source: "Smithsonian NASM《How Things Fly》& Stengel (Princeton)",
		Trim:   "窄三角翼（AR≈1.14）依赖 Polhamus 前缘分离涡提供非线性升力；机翼保持微弱正上反角（Y 型约 4°）防滚转，后缘无需大幅上翘，适合 15°–25° 中速平顺投出。",
	},
	"suzanne": {
		Source: "John Collins《The New World Champion Paper Airplane Book》& Make:",
		Trim:   "宽弦高饱满度机翼（0.761）零升阻力极低；出厂调校需将双翼调成轻微正上反角，并在机翼后缘内侧做极微弱上翘配平（Reflex Trim），以 0°–5° 平射冲刺，切忌高仰角猛抛导致纸翼张开失速。",
	},
	"mach5": {
		Source: "Dillon Ruble / Garrett Jensen (Boeing 工程师团队 · AIAA 访谈)",
		Trim:   "灵感源自 NASA X-43A 乘波体，机头多层集中折叠令静稳定余量达 12.4%、抗弯刚度极高；需在后缘赋予微量升降舵上翘（Up-Elevator Trim）平衡重机头，以约 40° 仰角全力高抛，在 13 m 顶点自动压头转入滑翔。",
	},
	"skyking": {
		Source: "户田拓夫 (Takuo Toda · 日本折纸飞机协会 Oriplane)",
		Trim:   "平头锁扣将重心前移，展弦比达 1.71、沉降率仅 0.09 m/s；调校核心是赋予明显正上反角（约 6°–8°）与后缘柔和微翘，以约 20° 仰角轻柔送出（~8 m/s），避免高速气流冲散宽翼弧度。",
	},
	"nakamura": {
		Source: "中村英二（Eiji Nakamura）& 红牛纸飞机世界锦标赛（Red Bull Paper Wings）",
		Trim:   "独特的倒三角锁扣（The Lock）牢固锁定两侧翼层，机翼自平稳能力极强；两翼轻微上抬赋予 4°–6° 上反角，后缘保持平整，以 15° 仰角中速轻快送出，可画出优雅平直的自稳滑翔弹道。",
	},
	"zerofighter": {
		Source: "户田拓夫 (Takuo Toda · Oriplane 公开教学 · 工程近似)",
		Trim:   "零战与 Sky King 同源:更浅的机头带让配重更靠前、静稳定余量更低,配合稍短的展弦比。调校要点是赋予双翼明显正上反角(约 6°–8°)与后缘柔和微翘,以约 20° 仰角轻柔送出(~8 m/s),让宽弦机翼在顶点平缓进入低沉降率滑翔;原机锁扣结构在本作中简化。",
	},
	"blackburn": {
		Source: "Ken Blackburn《The World Record Paper Airplane Book》",
		Trim:   "前缘多重卷折打造极高刚度的防形变配重梁，宽平直机翼翼载荷极低；需赋予机翼略微上反角并在后缘施加微量升降舵上翘，以 20°–25° 仰角全力高抛，飞机冲至最高点后将自动俯冲改平长久滑翔。",
	},
	FreestylePlaneID: {
		Source: "自由设计台",
		Trim:   "自定义折序:升阻特性完全由折叠几何实时提取。建议从 15°–20° 仰角、中速开始试探;若爬升后扎头,把重心前移(多折几道机头配重折);若下沉过快,尝试加大翼展(展翼折痕更靠外)。",
	},
}

// PolarOperatingPoint is one operating point of the aerodynamic polar.
type PolarOperatingPoint struct {
	AlphaDeg, CL, CD, LD, Speed, SinkRate float64
}

// StabilityModes holds the longitudinal dynamic modes of the polar.
type StabilityModes struct {
	ShortPeriodPeriod, ShortPeriodDamping float64
	PhugoidPeriod, PhugoidDamping         float64
}

// AeroPolarView is the presentation snapshot of computeAeroPolar(aero, wind).
// It contains no logic: the polar computation belongs to the aero package;
// this package only formats the numbers it is given.
type AeroPolarView struct {
	BestGlide           PolarOperatingPoint
	MinSink             PolarOperatingPoint
	StallAngleDeg       float64
	ClMax               float64
	StallSpeed          float64
	ReynoldsAtBestGlide float64
	VortexLiftSharePct  float64
	Stability           StabilityModes
	Span                float64
}

// TrajectoryPhaseView is one formatted flight phase. LabelKey/SummaryKey are
// i18n keys; the source strings are fallbacks, exactly as in tWith().
type TrajectoryPhaseView struct {
	Label, LabelKey     string
	StartTime, EndTime  float64
	StartX, EndX        float64
	DistanceShare       float64
	Summary, SummaryKey string
	SummaryVars         i18n.Vars
}

// LaunchSweepPoint is the best point of the launch-angle sweep.
type LaunchSweepPoint struct {
	Angle              float64
	Distance, Duration float64
}

// LaunchSweepView holds the two best sweep points.
type LaunchSweepView struct {
	BestDistance LaunchSweepPoint
	BestDuration LaunchSweepPoint
}

// AeroDeepInput is the complete view model of renderAeroDeepHtml. The caller
// supplies precomputed polar, phases and sweep values; no physics runs here.
type AeroDeepInput struct {
	Polar   AeroPolarView
	Phases  []TrajectoryPhaseView
	Sweep   LaunchSweepView
	PlaneID string
}

// RenderAeroDeepHtml renders the advanced-analysis panel: trajectory phases,
// drag polar operating points, stability modes and designer trim notes. Every
// dynamic string (including translation variables) passes through Builder.Text,
// so user-controlled notes cannot inject markup.
func RenderAeroDeepHtml(in AeroDeepInput, lang i18n.Language) string {
	var b Builder
	b.Raw(`<p class="aero-deep-intro">`)
	b.Text(tr(lang, "基于薄翼升阻极曲线 CL(CD)、Polhamus 前缘涡升力模型与 Stengel 纵向动力学实时解算：", nil))
	b.Raw(`</p><div class="phase-list">`)
	for _, p := range in.Phases {
		b.Raw(`<div class="phase-card"><div class="phase-head"><strong>`)
		b.Text(i18n.TWith(lang, p.LabelKey, p.Label, nil))
		b.Raw(`</strong><span class="mono">`)
		b.Text(fixed1(p.StartTime))
		b.Raw(`s → `)
		b.Text(fixed1(p.EndTime))
		b.Raw(`s · `)
		b.Text(fixed1(p.StartX))
		b.Raw(`m → `)
		b.Text(fixed1(p.EndX))
		b.Raw(`m`)
		b.Text(tr(lang, "（占 {share}%）", i18n.Vars{"share": jsFixed(p.DistanceShare, 0)}))
		b.Raw(`</span></div><p>`)
		b.Text(i18n.TWith(lang, p.SummaryKey, p.Summary, p.SummaryVars))
		b.Raw(`</p></div>`)
	}
	b.Raw(`</div><div class="physics-grid aero-polar-grid">`)

	b.Raw(`<span>`)
	b.Text(tr(lang, "最大滑翔比", nil))
	b.Raw(` <b class="mono">`)
	b.Text(jsFixed(in.Polar.BestGlide.LD, 2) + " (@ " + jsFixed(in.Polar.BestGlide.AlphaDeg, 1) + "°, " + jsFixed(in.Polar.BestGlide.Speed, 1) + " m/s)")
	b.Raw(`</b></span><span>`)
	b.Text(tr(lang, "最小沉降率", nil))
	b.Raw(` <b class="mono">`)
	b.Text(jsFixed(in.Polar.MinSink.SinkRate, 2) + " m/s (@ " + jsFixed(in.Polar.MinSink.AlphaDeg, 1) + "°, " + jsFixed(in.Polar.MinSink.Speed, 1) + " m/s)")
	b.Raw(`</b></span><span>`)
	b.Text(tr(lang, "临界失速点", nil))
	b.Raw(` <b class="mono">α=`)
	b.Text(jsFixed(in.Polar.StallAngleDeg, 1) + "° (CL=" + jsFixed(in.Polar.ClMax, 2) + ", V_s=" + jsFixed(in.Polar.StallSpeed, 1) + " m/s)")
	b.Raw(`</b></span><span>`)
	b.Text(tr(lang, "短周期俯仰模态", nil))
	b.Raw(` <b class="mono">T_sp=`)
	b.Text(jsFixed(in.Polar.Stability.ShortPeriodPeriod, 2) + " s (ζ=" + jsFixed(in.Polar.Stability.ShortPeriodDamping, 2) + ")")
	b.Raw(`</b></span><span>`)
	b.Text(tr(lang, "长周期 Phugoid", nil))
	b.Raw(` <b class="mono">T_ph=`)
	b.Text(jsFixed(in.Polar.Stability.PhugoidPeriod, 2) + " s (ζ=" + jsFixed(in.Polar.Stability.PhugoidDamping, 3) + ")")
	b.Raw(`</b></span><span>`)
	b.Text(tr(lang, "当前力度最佳角", nil))
	b.Raw(` <b class="mono">`)
	b.Text(tr(lang, "距离 {distanceAngle}° ({distance}m) · 滞空 {durationAngle}° ({duration}s)", i18n.Vars{
		"distanceAngle": jsFixed(in.Sweep.BestDistance.Angle, 0),
		"distance":      fixed1(in.Sweep.BestDistance.Distance),
		"durationAngle": jsFixed(in.Sweep.BestDuration.Angle, 0),
		"duration":      fixed1(in.Sweep.BestDuration.Duration),
	}))
	b.Raw(`</b></span><span>`)
	b.Text(tr(lang, "配平弦雷诺数", nil))
	b.Raw(` <b class="mono">Re ≈ `)
	b.Text(fixed1(in.Polar.ReynoldsAtBestGlide / 1000))
	b.Raw(`×10³ (`)
	b.Text(tr(lang, "低雷诺数层流区", nil))
	b.Raw(`)</b></span><span>`)
	b.Text(tr(lang, "Polhamus 前缘涡升", nil))
	b.Raw(` <b class="mono">`)
	b.Text(tr(lang, "占总升力 {share}% (@ 配平攻角)", i18n.Vars{"share": jsFixed(in.Polar.VortexLiftSharePct, 1)}))
	b.Raw(`</b></span><span>`)
	b.Text(tr(lang, "近地效应区高度", nil))
	b.Raw(` <b class="mono">h &lt; `)
	b.Text(fixed1(in.Polar.Span*100) + " cm (")
	b.Text(tr(lang, "McCormick 减阻垫升", nil))
	b.Raw(`)</b></span></div>`)

	note, ok := DesignerTrimNotes[in.PlaneID]
	if !ok {
		note = DesignerTrimNotes[FreestylePlaneID]
	}
	b.Raw(`<div class="trim-note-box"><small class="mono">`)
	b.Text(tr(lang, "设计者调校手记 · {source}", i18n.Vars{"source": tr(lang, note.Source, nil)}))
	b.Raw(`</small><p>`)
	b.Text(tr(lang, note.Trim, nil))
	b.Raw(`</p></div>`)
	return b.String()
}
