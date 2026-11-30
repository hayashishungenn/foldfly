package ui

import (
	"strconv"

	"foldfly/internal/i18n"
	"foldfly/internal/paper"
)

// weightHintKeys mirrors weightHints in src/paper/papers.ts. Values are i18n
// keys, never presentation literals.
var weightHintKeys = map[int]string{
	70:  "轻薄草稿纸 · 翼载荷低，适合微速轻抛",
	80:  "日常打印纸 · 户田拓夫 Sky King 滞空纪录同款克重",
	100: "加厚铜版/激光纸 · 挺括抗弯，Suzanne 与 Mach 5 距离纪录同款克重",
}

// RenderWeightHint renders the explanation for one supported grammage. Unknown
// grammages produce an empty string instead of a guessed description.
func RenderWeightHint(gsm int, lang i18n.Language) string {
	key, ok := weightHintKeys[gsm]
	if !ok {
		return ""
	}
	return tr(lang, key, nil)
}

// RenderMaterialProfile renders the material parameter block for an already
// computed profile. Both the grade hint and the grade name are escaped: custom
// designs may carry user-supplied text in either field.
func RenderMaterialProfile(profile paper.MaterialProfile, lang i18n.Language) string {
	var b Builder
	b.Raw(`<p class="weight-hint">`)
	b.Text(tr(lang, profile.Grade.Hint, nil))
	b.Raw(`</p><p class="weight-hint mono">`)
	b.Text(tr(lang, "厚度 {thickness} µm · 挺度 MD {md} / CD {cd} mN·m · 各向异性 {anisotropy} · 最小折痕半径 {radius} mm · 折痕利落度 {crispness}%", i18n.Vars{
		"thickness":  jsFixed(profile.Thickness*1e6, 0),
		"md":         jsFixed(profile.BendingStiffnessMD*1e3, 2),
		"cd":         jsFixed(profile.BendingStiffnessCD*1e3, 2),
		"anisotropy": jsFixed(profile.Anisotropy, 2),
		"radius":     jsFixed(profile.MinFoldRadius*1000, 2),
		"crispness":  jsFixed(profile.CreaseCrispness*100, 0),
	}))
	b.Raw(` <small>`)
	b.Text(tr(lang, "（经验参数库估算，非实测）", nil))
	b.Raw(`</small></p>`)
	return b.String()
}

// RenderMaterialInfo is the Go port of renderMaterialInfo(id, gsm). Invalid
// grade/grammage pairs render nothing (no exception crosses the template).
func RenderMaterialInfo(id paper.GradeID, gsm float64, lang i18n.Language) string {
	profile, err := paper.NewMaterialProfile(id, gsm)
	if err != nil {
		return ""
	}
	return RenderMaterialProfile(profile, lang)
}

// RenderMaterialDetails wraps RenderMaterialInfo in the collapsible workshop
// control, matching the material details block of src/ui/workshop.ts.
func RenderMaterialDetails(id paper.GradeID, gsm float64, lang i18n.Language) string {
	body := RenderMaterialInfo(id, gsm, lang)
	if body == "" {
		return ""
	}
	var b Builder
	b.Raw(`<details class="config-details" id="material-details"><summary>`)
	b.Text(tr(lang, "查看材质参数", nil))
	b.Raw(`</summary>`)
	b.Raw(body)
	b.Raw(`</details>`)
	return b.String()
}

// PaperGuideEntry is one selectable sheet in the paper/weight explanation.
type PaperGuideEntry struct {
	ID, Name, Dimensions, Hint string
	Selected                   bool
}

// PaperGuideInput carries the already resolved paper configuration. All text
// fields may be user-controlled (custom sheets/designs) and are escaped.
type PaperGuideInput struct {
	Papers     []PaperGuideEntry
	Weights    []int
	GSM        int
	Dimensions string
	WeightHint string
	GradeName  string
	GradeHint  string
}

// RenderPaperGuide renders the paper size, grammage and material explanation.
// Unlike RenderWorkshop it emits no physics results: it is the pure description
// used by configuration panels and archive cards.
func RenderPaperGuide(in PaperGuideInput, lang i18n.Language) string {
	var b Builder
	b.Raw(`<div class="paper-config"><div role="group" aria-labelledby="paper-size-title"><h4 id="paper-size-title">`)
	b.Text(tr(lang, "规格", nil))
	b.Raw(`</h4><div class="paper-options">`)
	for _, p := range in.Papers {
		b.Raw(`<button class="paper-option`)
		if p.Selected {
			b.Raw(` selected`)
		}
		b.Raw(`" data-paper="`)
		b.Attr(p.ID)
		b.Raw(`" aria-pressed="`)
		if p.Selected {
			b.Raw(`true`)
		} else {
			b.Raw(`false`)
		}
		b.Raw(`"><strong>`)
		b.Text(tr(lang, p.Name, nil))
		b.Raw(`</strong></button>`)
	}
	b.Raw(`</div><p class="config-note"><span class="mono">`)
	b.Text(in.Dimensions)
	b.Raw(`</span> · `)
	if len(in.Papers) > 0 {
		b.Text(tr(lang, in.Papers[selectedPaperIndex(in.Papers)].Hint, nil))
	}
	b.Raw(`</p></div><div role="group" aria-labelledby="weight-title"><h4 id="weight-title">`)
	b.Text(tr(lang, "克重", nil))
	b.Raw(`</h4><div class="weights">`)
	for _, w := range in.Weights {
		b.Raw(`<button class="mono`)
		if w == in.GSM {
			b.Raw(` selected`)
		}
		b.Raw(`" data-weight="`)
		b.Text(strconv.Itoa(w))
		b.Raw(`" aria-pressed="`)
		if w == in.GSM {
			b.Raw(`true`)
		} else {
			b.Raw(`false`)
		}
		b.Raw(`">`)
		b.Text(strconv.Itoa(w) + " gsm")
		b.Raw(`</button>`)
	}
	b.Raw(`</div><p class="config-note">`)
	hint := in.WeightHint
	if hint == "" {
		hint = RenderWeightHint(in.GSM, lang)
	} else {
		hint = tr(lang, hint, nil)
	}
	b.Text(hint)
	b.Raw(`</p></div>`)
	if in.GradeName != "" {
		b.Raw(`<div><p class="weight-hint mono">`)
		b.Text(tr(lang, in.GradeName, nil))
		b.Raw(` · `)
		b.Text(strconv.Itoa(in.GSM) + " gsm")
		if in.GradeHint != "" {
			b.Raw(` · `)
			b.Text(tr(lang, in.GradeHint, nil))
		}
		b.Raw(`</p></div>`)
	}
	b.Raw(`</div>`)
	return b.String()
}

func selectedPaperIndex(papers []PaperGuideEntry) int {
	for i, p := range papers {
		if p.Selected {
			return i
		}
	}
	return 0
}
