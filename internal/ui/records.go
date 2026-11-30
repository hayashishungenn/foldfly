package ui

import (
	"strconv"

	"foldfly/internal/i18n"
)

// GhostSummary is the local personal best of one plane (null values mean no
// record). It mirrors the TS GhostSummary shape without touching storage.
type GhostSummary struct {
	Distance *float64
	Duration *float64
}

// GhostValue converts an optional number into the pointer form used by
// GhostSummary. Use present=false for the TS `null` case.
func GhostValue(value float64, present bool) *float64 {
	if !present {
		return nil
	}
	return &value
}

// GhostRow is one row of the free-challenge records table.
type GhostRow struct {
	PlaneID, PlaneName string
	Best               GhostSummary
}

// RenderGhostRow renders a single local ghost entry. Plane ids are escaped in
// the data attribute; plane names are escaped as text.
func RenderGhostRow(row GhostRow, lang i18n.Language) string {
	var b Builder
	b.Raw(`<tr data-plane="`)
	b.Attr(row.PlaneID)
	b.Raw(`"><td>`)
	b.Text(row.PlaneName)
	b.Raw(`</td><td class="mono">`)
	renderGhostNumber(&b, row.Best.Distance, " m")
	b.Raw(`</td><td class="mono">`)
	renderGhostNumber(&b, row.Best.Duration, " s")
	b.Raw(`</td></tr>`)
	return b.String()
}

func renderGhostNumber(b *Builder, value *float64, unit string) {
	if value == nil || *value <= 0 {
		b.Raw(`—`)
		return
	}
	b.Text(fixed1(*value) + unit)
}

func renderLocalBestText(b *Builder, best GhostSummary, lang i18n.Language) {
	b.Text(tr(lang, "本机最佳：", nil))
	if best.Distance != nil && *best.Distance > 0 {
		b.Text(tr(lang, "距离 {distance} m", i18n.Vars{"distance": fixed1(*best.Distance)}))
	} else {
		b.Text(tr(lang, "距离 —", nil))
	}
	b.Raw(` · `)
	if best.Duration != nil && *best.Duration > 0 {
		b.Text(tr(lang, "滞空 {duration} s", i18n.Vars{"duration": fixed1(*best.Duration)}))
	} else {
		b.Text(tr(lang, "滞空 —", nil))
	}
}

// RenderLocalBest renders the per-plane personal-best line from ghost storage.
func RenderLocalBest(best GhostSummary, lang i18n.Language) string {
	var b Builder
	b.Raw(`<p class="mono detail-pb">`)
	renderLocalBestText(&b, best, lang)
	b.Raw(`</p>`)
	return b.String()
}

// RenderGhostNote renders an instruction/notice line with the ghost-note
// styling. The text is a translation key or untrusted source text; either way
// it is escaped.
func RenderGhostNote(text string, lang i18n.Language) string {
	var b Builder
	b.Raw(`<p class="ghost-note">`)
	b.Text(tr(lang, text, nil))
	b.Raw(`</p>`)
	return b.String()
}

// CompetitionPB is one official-event personal best. PlayerName is untrusted.
type CompetitionPB struct {
	Score      float64
	PlayerName string
}

// CompetitionEventOrder is the fixed row order of the official PB table.
var CompetitionEventOrder = [3]string{"distance", "duration", "accuracy"}

var competitionEventLabels = map[string]string{
	"distance": "距离赛",
	"duration": "滞空赛",
	"accuracy": "精准赛",
}

// RenderCompetitionBestRow renders one official personal best row. Unknown
// events fall back to the event id as the label (escaped, never raw HTML).
func RenderCompetitionBestRow(event string, pb CompetitionPB, lang i18n.Language) string {
	label, ok := competitionEventLabels[event]
	if !ok {
		label = event
	}
	unit := " m"
	if event == "duration" {
		unit = " s"
	}
	var b Builder
	b.Raw(`<tr><td>`)
	b.Text(tr(lang, label, nil))
	b.Raw(`</td><td class="mono">`)
	if pb.Score <= 0 {
		b.Raw(`—`)
	} else {
		b.Text(jsFixed(pb.Score, 2) + unit)
	}
	b.Raw(`</td><td class="mono">`)
	if pb.PlayerName != "" {
		b.Text(pb.PlayerName)
	} else {
		b.Raw(`—`)
	}
	b.Raw(`</td></tr>`)
	return b.String()
}

// AchievementView is one badge. TitleKey/DescriptionKey are optional i18n
// keys and the corresponding source strings are their fallbacks; Vars comes
// from pure game logic and is never trusted as HTML.
type AchievementView struct {
	ID, Title, TitleKey         string
	Description, DescriptionKey string
	Vars                        i18n.Vars
	Unlocked                    bool
}

// RecordsWallInput is the pure data snapshot of collectAchievementContext().
// Only aggregate values are supplied: reading localStorage stays outside the
// template layer.
type RecordsWallInput struct {
	Planes       []GhostRow
	PBs          map[string]CompetitionPB
	Achievements []AchievementView
	CareerDone   int
	CareerTotal  int
}

// RenderRecordsWall renders free-challenge ghosts, official PBs, career
// progress and achievement badges. Every name, title, description and
// translation variable is escaped.
func RenderRecordsWall(in RecordsWallInput, lang i18n.Language) string {
	var b Builder
	b.Raw(`<details class="records-wall"><summary>`)
	b.Text(tr(lang, "🏆 纪录墙与成就", nil))
	b.Raw(` <span class="mono">`)
	unlocked := 0
	for _, a := range in.Achievements {
		if a.Unlocked {
			unlocked++
		}
	}
	b.Text(tr(lang, "{count}/{total} 成就", i18n.Vars{
		"count": strconv.Itoa(unlocked), "total": strconv.Itoa(len(in.Achievements)),
	}))
	b.Raw(`</span></summary><div class="wall-grid"><div><h4>`)
	b.Text(tr(lang, "自由挑战纪录", nil))
	b.Raw(`</h4><table class="detail-table"><thead><tr><th>`)
	b.Text(tr(lang, "机型", nil))
	b.Raw(`</th><th>`)
	b.Text(tr(lang, "距离", nil))
	b.Raw(`</th><th>`)
	b.Text(tr(lang, "滞空", nil))
	b.Raw(`</th></tr></thead><tbody>`)
	for _, row := range in.Planes {
		b.Raw(RenderGhostRow(row, lang))
	}
	b.Raw(`</tbody></table><small class="mono">`)
	b.Text(tr(lang, "来自本机自由挑战幽灵存档", nil))
	b.Raw(`</small></div><div><h4>`)
	b.Text(tr(lang, "正式赛个人最佳", nil))
	b.Raw(`</h4><table class="detail-table"><thead><tr><th>`)
	b.Text(tr(lang, "项目", nil))
	b.Raw(`</th><th>`)
	b.Text(tr(lang, "成绩", nil))
	b.Raw(`</th><th>`)
	b.Text(tr(lang, "选手", nil))
	b.Raw(`</th></tr></thead><tbody>`)
	for _, event := range CompetitionEventOrder {
		b.Raw(RenderCompetitionBestRow(event, in.PBs[event], lang))
	}
	b.Raw(`</tbody></table><small class="mono">`)
	b.Text(tr(lang, "生涯进度 {done}/{total} 关", i18n.Vars{
		"done": strconv.Itoa(in.CareerDone), "total": strconv.Itoa(in.CareerTotal),
	}))
	b.Raw(`</small></div><div><h4>`)
	b.Text(tr(lang, "成就", nil))
	b.Raw(`</h4><div class="achievement-grid">`)
	for _, a := range in.Achievements {
		b.Raw(`<div class="achievement`)
		if a.Unlocked {
			b.Raw(` unlocked`)
		}
		b.Raw(`"><strong>`)
		b.Text(i18n.TWith(lang, a.TitleKey, a.Title, a.Vars))
		b.Raw(`</strong><small>`)
		b.Text(i18n.TWith(lang, a.DescriptionKey, a.Description, a.Vars))
		b.Raw(`</small></div>`)
	}
	b.Raw(`</div></div></div></details>`)
	return b.String()
}

// StepView is one fold instruction. TitleKey is optional (data files exported
// before the i18n pass carry only the source title).
type StepView struct {
	Title, TitleKey string
}

// WeightResult is one row of the grade/grammage comparison table.
type WeightResult struct {
	PaperName      string
	GSM            int
	Landed, Failed bool
	Distance       float64
	Duration       float64
}

// PlaneDetailInput is the pure view model of renderPlaneDetail.
type PlaneDetailInput struct {
	Steps          []StepView
	Best           GhostSummary
	GradeName      string
	Rows           []WeightResult
	RecommendAngle int
	RecommendSpeed int
}

// RenderPlaneDetail renders the plane archive detail panel: fold sequence,
// paper grade comparison and the local best. Simulation results are supplied
// by the caller; this function runs no fold/aero computation.
func RenderPlaneDetail(in PlaneDetailInput, lang i18n.Language) string {
	var b Builder
	b.Raw(`<ol class="plane-steps">`)
	for _, s := range in.Steps {
		b.Raw(`<li>`)
		b.Text(i18n.TWith(lang, s.TitleKey, s.Title, nil))
		b.Raw(`</li>`)
	}
	b.Raw(`</ol><table class="detail-table"><thead><tr><th>`)
	b.Text(tr(lang, "纸张（{name}）", i18n.Vars{"name": tr(lang, in.GradeName, nil)}))
	b.Raw(`</th><th>`)
	b.Text(tr(lang, "距离", nil))
	b.Raw(`</th><th>`)
	b.Text(tr(lang, "滞空", nil))
	b.Raw(`</th></tr></thead><tbody>`)
	for _, row := range in.Rows {
		b.Raw(`<tr><td class="mono">`)
		if row.PaperName == "" {
			b.Text("A4")
		} else {
			b.Text(row.PaperName)
		}
		b.Raw(` · `)
		b.Text(strconv.Itoa(row.GSM) + "g")
		b.Raw(`</td>`)
		if row.Failed {
			b.Raw(`<td colspan="2" class="mono">`)
			b.Text(tr(lang, "折序无法完成", nil))
			b.Raw(`</td>`)
		} else if !row.Landed {
			b.Raw(`<td class="mono">`)
			b.Text(tr(lang, "未落地", nil))
			b.Raw(`</td><td class="mono">—</td>`)
		} else {
			b.Raw(`<td class="mono">`)
			b.Text(fixed1(row.Distance) + " m")
			b.Raw(`</td><td class="mono">`)
			b.Text(fixed1(row.Duration) + " s")
			b.Raw(`</td>`)
		}
		b.Raw(`</tr>`)
	}
	b.Raw(`</tbody></table><p class="mono detail-pb">`)
	renderLocalBestText(&b, in.Best, lang)
	b.Raw(` <small>`)
	b.Text(tr(lang, "（对照为示例投掷 {angle}°/{speed} m/s，非实测纪录条件）", i18n.Vars{
		"angle": strconv.Itoa(in.RecommendAngle), "speed": strconv.Itoa(in.RecommendSpeed),
	}))
	b.Raw(`</small></p>`)
	return b.String()
}
