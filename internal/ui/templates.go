package ui

import (
	"math"
	"strconv"
	"strings"

	"foldfly/internal/i18n"
)

// jsFixed matches ECMAScript Number.prototype.toFixed: ties round away
// from zero (strconv.FormatFloat alone uses round-half-to-even).
func jsFixed(value float64, digits int) string {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		value = 0
	}
	if digits < 0 {
		digits = 0
	}
	factor := math.Pow(10, float64(digits))
	rounded := math.Round(math.Abs(value)*factor) / factor
	if value < 0 {
		rounded = -rounded
	}
	return strconv.FormatFloat(rounded, 'f', digits, 64)
}

// fixed1 matches TypeScript's toFixed(1) for presentation values.
func fixed1(value float64) string { return jsFixed(value, 1) }

// FormatSigned mirrors src/ui/templates.ts: non-finite values are treated as 0.
func FormatSigned(value float64, digits int) string {
	text := jsFixed(value, digits)
	if !strings.HasPrefix(text, "-") {
		return "+" + text
	}
	return text
}

func tr(lang i18n.Language, key string, vars i18n.Vars) string {
	return i18n.Translate(lang, key, vars)
}

// Slider emits the shared range control. Only numbers are interpolated
// unescaped; ids, labels and units are escaped in both text and attribute
// contexts.
func Slider(id, label string, min, max, value int, unit string, disabled bool) string {
	var b Builder
	b.Raw(`<label><span>`)
	b.Text(label)
	b.Raw(` <b class="mono">`)
	b.Text(strconv.Itoa(value) + unit)
	b.Raw(`</b></span><input id="`)
	b.Attr(id)
	b.Raw(`" type="range" min="`)
	b.Text(strconv.Itoa(min))
	b.Raw(`" max="`)
	b.Text(strconv.Itoa(max))
	b.Raw(`" step="1" value="`)
	b.Text(strconv.Itoa(value))
	b.Raw(`"`)
	if disabled {
		b.Raw(` disabled`)
	}
	b.Raw(`></label>`)
	return b.String()
}

type ButtonSpec struct {
	Label    string
	Disabled bool
	Visible  bool
}

type FlightInput struct {
	Mode                string
	HasFlight           bool
	Finished            bool
	Landed              bool
	Paused              bool
	SlowMotion          bool
	CompetitionRecorded bool
	ShowShare           bool
	StatusDetail        string
	NoteText            string
	Distance            float64
	Duration            float64
	Height              float64
	ChallengeTarget     float64
	ChallengeValue      float64
	ChallengeUnit       string
	Locks               struct {
		Angle     bool
		Speed     bool
		Wind      bool
		Crosswind bool
	}
	Angle, Speed, Wind, Crosswind int
}

type FlightViewResult struct {
	Status          string
	StatusDetail    string
	Results         [3]string
	ChallengeResult string
	Announcement    string
	Throw           ButtonSpec
	Pause           ButtonSpec
	Slow            ButtonSpec
	AuxDisabled     bool
	Inputs          struct {
		Angle, Speed, Wind, Crosswind, TrimLeft, TrimRight bool
	}
	ShowShare bool
}

// FlightView is the Go port of src/ui/flight-view.ts: one pure function used
// by both full renders and per-frame feedback, so text and disabled states
// cannot diverge.
func FlightView(in FlightInput, lang i18n.Language) FlightViewResult {
	var out FlightViewResult
	blocked := in.HasFlight && (!in.Finished || in.CompetitionRecorded)

	switch {
	case !in.HasFlight:
		out.Status = tr(lang, "准备起飞 · 拖动蓄力或调整滑块，查看虚线预演", nil)
	case in.SlowMotion:
		out.Status = tr(lang, "慢动作回放中 (0.4×) · 观察升阻矢量与迎角变化", nil)
	case !in.Finished:
		out.Status = tr(lang, "飞行中 · 观察它的姿态与轨迹", nil)
	case in.Landed:
		out.Status = tr(lang, "试飞完成 · 调整参数，再挑战一次", nil)
	default:
		out.Status = tr(lang, "模拟达到时限 · 重新调整参数", nil)
	}
	out.StatusDetail = in.StatusDetail

	if !in.HasFlight {
		out.Results = [3]string{"—", "—", "—"}
	} else if in.Finished {
		out.Results = [3]string{fixed1(in.Distance), fixed1(in.Duration), fixed1(in.Height)}
	} else {
		out.Results = [3]string{fixed1(in.Distance), fixed1(in.Duration), fixed1(in.Height)}
	}

	switch {
	case in.Mode == "official":
		out.ChallengeResult = in.NoteText
	case !in.HasFlight:
		if in.NoteText != "" {
			out.ChallengeResult = in.NoteText
		} else {
			out.ChallengeResult = tr(lang, "调整投掷，挑战历史里程碑与世界纪录", nil)
		}
	case !in.Finished:
		out.ChallengeResult = tr(lang, "飞行中 · 落地后结算挑战", nil)
	case !in.Landed:
		out.ChallengeResult = tr(lang, "模拟达到时限，未计入纪录", nil)
	case in.Mode == "career":
		if in.NoteText != "" {
			out.ChallengeResult = in.NoteText
		} else {
			out.ChallengeResult = tr(lang, "落地后结算挑战", nil)
		}
	default:
		gap := in.ChallengeTarget - in.ChallengeValue
		if gap < 0 {
			gap = 0
		}
		if gap == 0 {
			out.ChallengeResult = tr(lang, "超过历史目标！", nil)
		} else {
			out.ChallengeResult = tr(lang, "距离历史目标还差 {gap} {unit}", i18n.Vars{
				"gap": fixed1(gap), "unit": in.ChallengeUnit,
			})
		}
	}

	switch {
	case !in.HasFlight || !in.Finished:
		out.Announcement = ""
	case in.Landed:
		out.Announcement = tr(lang, "试飞完成，距离 {distance} 米，滞空 {duration} 秒，最高 {height} 米。", i18n.Vars{
			"distance": fixed1(in.Distance), "duration": fixed1(in.Duration), "height": fixed1(in.Height),
		})
	default:
		out.Announcement = tr(lang, "模拟达到时限，未计入纪录。", nil)
	}

	throwLabel := tr(lang, "投掷纸飞机 →", nil)
	if in.HasFlight {
		if in.Finished {
			if in.Mode == "official" {
				throwLabel = tr(lang, "已计分", nil)
			} else {
				throwLabel = tr(lang, "再次投掷 →", nil)
			}
		} else {
			throwLabel = tr(lang, "飞行中…", nil)
		}
	}
	out.Throw = ButtonSpec{
		Label: throwLabel, Disabled: blocked,
		Visible: !(in.Mode == "official" && in.CompetitionRecorded),
	}
	out.Pause = ButtonSpec{
		Label:    tr(lang, map[bool]string{true: "继续飞行", false: "暂停"}[in.Paused], nil),
		Disabled: in.HasFlight && in.Finished, Visible: in.HasFlight,
	}
	out.Slow = ButtonSpec{
		Label:    tr(lang, "慢动作回放 0.4×", nil),
		Disabled: in.HasFlight && !in.Finished, Visible: in.HasFlight,
	}
	out.AuxDisabled = in.HasFlight && !in.Finished
	out.Inputs.Angle = in.Locks.Angle || blocked
	out.Inputs.Speed = in.Locks.Speed || blocked
	out.Inputs.Wind = in.Locks.Wind || blocked
	out.Inputs.Crosswind = in.Locks.Crosswind || blocked
	out.Inputs.TrimLeft = blocked
	out.Inputs.TrimRight = blocked
	out.ShowShare = in.ShowShare
	return out
}

// RenderFlightView renders the derived view model. It uses only DOM ids,
// data-* and aria attributes from the TS baseline and escapes every dynamic
// string (status details, notes and all labels).
func RenderFlightView(v FlightViewResult, lang i18n.Language) string {
	var b Builder
	b.Raw(`<section class="flight-view" aria-live="polite"><p class="flight-status">`)
	b.Text(v.Status)
	b.Raw(`</p><p class="flight-status-detail">`)
	b.Text(v.StatusDetail)
	b.Raw(`</p><div class="flight-results"><span class="mono" data-result="distance">`)
	b.Text(v.Results[0])
	b.Raw(`</span><span class="mono" data-result="duration">`)
	b.Text(v.Results[1])
	b.Raw(`</span><span class="mono" data-result="height">`)
	b.Text(v.Results[2])
	b.Raw(`</span></div><p class="challenge-result">`)
	b.Text(v.ChallengeResult)
	b.Raw(`</p><p class="flight-announcement" role="status">`)
	b.Text(v.Announcement)
	b.Raw(`</p><div class="flight-controls">`)
	renderButton(&b, "throw", v.Throw)
	renderButton(&b, "pause-flight", v.Pause)
	renderButton(&b, "slow-replay", v.Slow)
	b.Raw(`</div><div class="throw-inputs">`)
	b.Raw(Slider("angle", tr(lang, "投掷角度", nil), 0, 90, 15, "°", v.Inputs.Angle))
	b.Raw(Slider("speed", tr(lang, "投掷速度", nil), 1, 30, 8, " m/s", v.Inputs.Speed))
	b.Raw(Slider("wind", tr(lang, "风速", nil), -10, 10, 0, " m/s", v.Inputs.Wind))
	b.Raw(`</div>`)
	if v.ShowShare {
		b.Raw(`<button id="share">`)
		b.Text(tr(lang, "分享成绩", nil))
		b.Raw(`</button>`)
	}
	b.Raw(`</section>`)
	return b.String()
}

func renderButton(b *Builder, id string, spec ButtonSpec) {
	if !spec.Visible {
		return
	}
	b.Raw(`<button id="`)
	b.Attr(id)
	b.Raw(`"`)
	if spec.Disabled {
		b.Raw(` disabled`)
	}
	b.Raw(`>`)
	b.Text(spec.Label)
	b.Raw(`</button>`)
}

type Option struct {
	ID    string
	Label string
}

type DraftInfo struct {
	PlaneName string
	Step      int
	Total     int
}

type WorkshopInput struct {
	PaperName, PaperHint, Dimensions string
	GSM                              int
	GradeName                        string
	PlaneName, PlaneDescription      string
	PlaneNote                        string
	SpanCM, MassG                    float64
	Steps                            int
	InvalidShare, InvalidDesign      bool
	Draft                            *DraftInfo
	Papers                           []Option
	Grades                           []Option
	Planes                           []Option
	Weights                          []int
}

// RenderWorkshop builds the workshop section. Plane/paper names and draft
// text are user-controllable in custom designs, so they are always escaped;
// ids from the data files are escaped in attribute context as well.
func RenderWorkshop(in WorkshopInput, lang i18n.Language) string {
	var b Builder
	b.Raw(`<section class="workshop" aria-labelledby="workshop-heading"><div class="workshop-hero"><div class="workshop-intro"><h2 id="workshop-heading">`)
	b.Text(tr(lang, "从一张纸开始", nil))
	b.Raw(`</h2><p>`)
	b.Text(tr(lang, "选一张纸，折出你的飞机，再去试飞场看看它能飞多远。", nil))
	b.Raw(`</p>`)
	if in.InvalidShare {
		b.Raw(`<p class="workshop-notice" role="status">`)
		b.Text(tr(lang, "分享链接无效或来自旧版折序，请重新选择配置。", nil))
		b.Raw(`</p>`)
	}
	if in.InvalidDesign {
		b.Raw(`<p class="workshop-notice" role="status">`)
		b.Text(tr(lang, "设计链接无效或来自不兼容版本。", nil))
		b.Raw(`</p>`)
	}
	b.Raw(`<div class="workshop-actions">`)
	if in.Draft != nil {
		renderButton(&b, "resume-fold", ButtonSpec{Label: tr(lang, "继续上次折纸", nil) + " →", Visible: true})
	}
	startLabel := "开始折纸"
	if in.Draft != nil {
		startLabel = "开始新折"
	}
	renderButton(&b, "start", ButtonSpec{Label: tr(lang, startLabel, nil) + " →", Visible: true})
	renderButton(&b, "design-start", ButtonSpec{Label: tr(lang, "自由设计", nil), Visible: true})
	renderButton(&b, "career-start", ButtonSpec{Label: tr(lang, "生涯模式", nil), Visible: true})
	b.Raw(`</div>`)
	if in.Draft != nil {
		b.Raw(`<p class="draft-note">`)
		b.Text(tr(lang, "{name} · 已完成 {step} / {total} 步 · 本机保留一份进度", i18n.Vars{
			"name": in.Draft.PlaneName, "step": strconv.Itoa(in.Draft.Step), "total": strconv.Itoa(in.Draft.Total),
		}))
		b.Raw(`</p>`)
	}
	b.Raw(`</div><figure class="blueprint-board"><figcaption><span>`)
	b.Text(tr(lang, "当前机型", nil))
	b.Raw(`</span><strong>`)
	b.Text(in.PlaneName)
	b.Raw(`</strong></figcaption><div class="blueprint-art" data-plane="`)
	b.Attr(in.PlaneName)
	b.Raw(`"></div><dl class="blueprint-data"><div><dt>`)
	b.Text(tr(lang, "翼展", nil))
	b.Raw(`</dt><dd>`)
	b.Text(fixed1(in.SpanCM))
	b.Raw(` <small>cm</small></dd></div><div><dt>`)
	b.Text(tr(lang, "质量", nil))
	b.Raw(`</dt><dd>`)
	b.Text(fixed1(in.MassG))
	b.Raw(` <small>g</small></dd></div><div><dt>`)
	b.Text(tr(lang, "折序", nil))
	b.Raw(`</dt><dd>`)
	b.Text(strconv.Itoa(in.Steps))
	b.Raw(` <small>`)
	b.Text(tr(lang, "步", nil))
	b.Raw(`</small></dd></div></dl></figure></div><div class="workshop-grid"><div class="workshop-panel"><div class="panel-heading"><h3>`)
	b.Text(tr(lang, "纸张配置", nil))
	b.Raw(`</h3><p class="mono">`)
	b.Text(strings.Join([]string{in.PaperName, strconv.Itoa(in.GSM) + " gsm", in.GradeName}, " · "))
	b.Raw(`</p></div><div role="group" aria-labelledby="paper-size-title"><h4 id="paper-size-title">`)
	b.Text(tr(lang, "规格", nil))
	b.Raw(`</h4><div class="paper-options">`)
	for _, p := range in.Papers {
		b.Raw(`<button class="paper-option" data-paper="`)
		b.Attr(p.ID)
		b.Raw(`" aria-pressed="false"><strong>`)
		b.Text(p.Label)
		b.Raw(`</strong></button>`)
	}
	b.Raw(`</div><p class="config-note"><span class="mono">`)
	b.Text(in.Dimensions)
	b.Raw(`</span> · `)
	b.Text(in.PaperHint)
	b.Raw(`</p></div><div role="group" aria-labelledby="weight-title"><h4 id="weight-title">`)
	b.Text(tr(lang, "克重", nil))
	b.Raw(`</h4><div class="weights">`)
	for _, w := range in.Weights {
		b.Raw(`<button class="mono" data-weight="`)
		b.Text(strconv.Itoa(w))
		b.Raw(`">`)
		b.Text(strconv.Itoa(w) + " gsm")
		b.Raw(`</button>`)
	}
	b.Raw(`</div></div><div><label for="paper-grade">`)
	b.Text(tr(lang, "材质", nil))
	b.Raw(`</label><select id="paper-grade">`)
	for _, g := range in.Grades {
		b.Raw(`<option value="`)
		b.Attr(g.ID)
		b.Raw(`">`)
		b.Text(g.Label)
		b.Raw(`</option>`)
	}
	b.Raw(`</select></div></div></div><div class="workshop-panel"><div class="panel-heading"><h3 id="plane-choice-title">`)
	b.Text(tr(lang, "选择机型", nil))
	b.Raw(`</h3><p>`)
	b.Text(tr(lang, "预览随选纸和机型更新", nil))
	b.Raw(`</p></div><div class="plane-selector" role="group" aria-labelledby="plane-choice-title">`)
	for _, p := range in.Planes {
		b.Raw(`<button class="plane-option" data-plane="`)
		b.Attr(p.ID)
		b.Raw(`"><strong>`)
		b.Text(p.Label)
		b.Raw(`</strong></button>`)
	}
	b.Raw(`</div><div class="plane-notes"><p>`)
	b.Text(in.PlaneDescription)
	b.Raw(`</p><p class="config-note">`)
	b.Text(in.PlaneNote)
	b.Raw(`</p></div></div></div><div class="workshop-continue"><p>`)
	b.Text(tr(lang, "已选", nil))
	b.Raw(` <strong>`)
	b.Text(strings.Join([]string{in.PaperName, strconv.Itoa(in.GSM) + " gsm", in.PlaneName}, " · "))
	b.Raw(`</strong></p>`)
	renderButton(&b, "continue-fold", ButtonSpec{Label: tr(lang, startLabel, nil) + " →", Visible: true})
	b.Raw(`</div></section>`)
	return b.String()
}
