//go:build js && wasm

package main

import (
	"fmt"
	"strconv"
	"strings"
	"syscall/js"
	"time"

	"foldfly/internal/game/customplane"
	"foldfly/internal/game/hangar"
	"foldfly/internal/game/share"
	"foldfly/internal/i18n"
	"foldfly/internal/paper"
	"foldfly/internal/paperdata"
	"foldfly/internal/ui"
)

func designCreases(in []share.Crease) []customplane.Crease {
	out := make([]customplane.Crease, 0, len(in))
	for _, c := range in {
		crease := customplane.Crease{A: c.A, B: c.B, Kind: c.Kind, Layer: c.Layer}
		if c.Open {
			open := true
			crease.Open = &open
		}
		out = append(out, crease)
	}
	return out
}

func customCreases(in []customplane.Crease) []share.Crease {
	out := make([]share.Crease, 0, len(in))
	for _, c := range in {
		out = append(out, share.Crease{A: c.A, B: c.B, Kind: c.Kind, Layer: c.Layer, Open: c.Open != nil && *c.Open})
	}
	return out
}

func customVersion(p customplane.Plane) (customplane.Version, bool) {
	for _, v := range p.Versions {
		if v.ID == p.CurrentVersionID {
			return v, true
		}
	}
	return customplane.Version{}, false
}

func customDesign(p customplane.Plane) share.Design {
	v, ok := customVersion(p)
	if !ok {
		return share.Design{Version: 1, Sheet: "a4", Name: p.Name, Creases: []share.Crease{}}
	}
	return share.Design{Version: 1, Sheet: v.Paper, Name: p.Name, Creases: customCreases(v.Creases)}
}

func (c *controller) loadHangar() {
	loaded := hangar.Load(func(key string) string { return c.storageGet(key) })
	c.hangar = loaded.Result.Planes
	c.quarantine = append([]string{}, loaded.Result.Rejected...)
	// TS parity (main.ts:1954): the selection stays null until the user picks
	// a card. Auto-selecting the first plane would turn another tab's freshly
	// merged plane into a revision target instead of creating a new plane.
}

// mergeHangarFromStorage folds planes written by another tab into this tab
// before a save, so a simultaneous write cannot drop a just-added plane.
func (c *controller) mergeHangarFromStorage() {
	loaded := hangar.Load(func(key string) string { return c.storageGet(key) })
	seen := map[string]bool{}
	for _, p := range c.hangar {
		seen[p.ID] = true
	}
	for _, p := range loaded.Result.Planes {
		if !seen[p.ID] {
			c.hangar = append(c.hangar, p)
			seen[p.ID] = true
		}
	}
	for _, raw := range loaded.Result.Rejected {
		found := false
		for _, q := range c.quarantine {
			if q == raw {
				found = true
			}
		}
		if !found {
			c.quarantine = append(c.quarantine, raw)
		}
	}
}

func (c *controller) persistHangar() {
	c.mergeHangarFromStorage()
	encoded, err := hangar.Encode(c.hangar, c.quarantine)
	if err != nil {
		c.hangarNotice = c.t("保存失败")
		return
	}
	if !c.storageSet(hangar.StorageKey, encoded) {
		c.hangarNotice = c.t("机库保存失败：浏览器存储不可用")
		return
	}
	c.loadHangar()
	c.loadAchievements()
}

func (c *controller) selectedHangar() *customplane.Plane {
	for i := range c.hangar {
		if c.hangar[i].ID == c.hangarPick {
			return &c.hangar[i]
		}
	}
	return nil
}

// renderHangarDetail mirrors the TS hangar detail block (main.ts:1989-1998):
// name, description, the version history with geometry numbers, and the
// first-to-latest CompareVersions facts with the preview endpoints. Like
// the engine diff it displays, it claims facts only, never performance.
func (c *controller) renderHangarDetail() {
	sel := c.selectedHangar()
	if sel == nil {
		c.setHTML(".hangar-detail", `<p>`+ui.EscapeHTML(c.text("选择一架机型查看版本历史与事实对比。", "Select a plane to see its version history and fact comparison."))+`</p>`)
		return
	}
	var b strings.Builder
	b.WriteString(`<div class="hangar-detail"><h4>` + ui.EscapeHTML(sel.Name) + `</h4>`)
	b.WriteString(`<p>` + ui.EscapeHTML(sel.Description) + `</p><ol>`)
	n := len(sel.Versions)
	for i, v := range sel.Versions {
		current := ""
		if v.ID == sel.CurrentVersionID {
			current = c.text("（当前）", " (current)")
		}
		migrated := ""
		if v.MigratedFrom != nil {
			migrated = c.text(" · 已迁移待校核", " · migrated, pending verification")
		}
		geom := sel.GeometryVersion - (n - 1 - i)
		b.WriteString(`<li>` + ui.EscapeHTML(c.text(
			fmt.Sprintf("版本 %d%s：%s %.0f g · %d 道折痕 · 几何 #%d%s", i+1, current, c.hangarPaperName(v.Paper), v.Gsm, len(v.Creases), geom, migrated),
			fmt.Sprintf("Version %d%s: %s %.0f gsm · %d creases · geometry #%d%s", i+1, current, c.hangarPaperName(v.Paper), v.Gsm, len(v.Creases), geom, migrated),
		)) + `</li>`)
	}
	b.WriteString(`</ol>`)
	if n > 1 {
		if diff, err := hangar.CompareVersions(*sel, sel.Versions[0].ID, sel.CurrentVersionID); err == nil {
			changed := func(yes bool) string {
				if yes {
					return c.text("变", "changed")
				}
				return c.text("不变", "unchanged")
			}
			delta := diff.CreaseCountDelta
			deltaText := fmt.Sprintf("%+d", delta)
			b.WriteString(`<p class="mono">` + ui.EscapeHTML(c.text(
				fmt.Sprintf("版本对比：纸张%s · 材质%s · 克重%s · 折痕%s · 几何版本 Δ%+d", changed(diff.PaperChanged), changed(diff.MaterialChanged), changed(diff.GSMChanged), deltaText, diff.GeometryVersionDelta),
				fmt.Sprintf("Version comparison: paper %s · material %s · gsm %s · creases %s · geometry Δ%+d", changed(diff.PaperChanged), changed(diff.MaterialChanged), changed(diff.GSMChanged), deltaText, diff.GeometryVersionDelta),
			)) + `</p>`)
			from, to := c.meta(diff.PreviewFrom, ""), c.meta(diff.PreviewTo, "")
			if from != "" || to != "" {
				b.WriteString(`<p class="mono">` + ui.EscapeHTML(from) + ` → ` + ui.EscapeHTML(to) + `</p>`)
			}
		}
	}
	b.WriteString(`</div>`)
	c.setHTML(".hangar-detail", b.String())
}

func (c *controller) hangarPaperName(id string) string {
	for _, p := range paperdata.Papers {
		if p.ID == id {
			return i18n.T(c.lang, p.Name)
		}
	}
	return id
}

func (c *controller) hangarSave() {
	// TS saveCurrentDesignToHangar parity (main.ts:1958-1980): a selected
	// plane grows a new version, otherwise a fresh plane is created. The
	// live free-flight tuning rides along in both paths; failures report
	// instead of silently producing an invalid record.
	now := time.Now().UTC().Format(time.RFC3339)
	creases := designCreases(c.design.Creases)
	gsm := float64(c.gsm)
	trim := customplane.Trim{
		DihedralLeft: c.trim.DihedralLeft, DihedralRight: c.trim.DihedralRight,
		Winglet: c.trim.Winglet, TrailingEdge: c.trim.TrailingEdge,
	}
	if sel := c.selectedHangar(); sel != nil {
		next, err := customplane.Revise(*sel, customplane.Patch{
			Paper: &c.design.Sheet, Gsm: &gsm, Grade: &c.grade,
			Creases: &creases, Trim: &trim,
		}, now)
		if err != nil {
			c.hangarNotice = c.t("保存失败")
			c.render()
			return
		}
		for i := range c.hangar {
			if c.hangar[i].ID == next.ID {
				c.hangar[i] = next
			}
		}
		c.hangarPick = next.ID
		c.persistHangar()
		c.hangarNotice = c.t("已保存为当前机型的新版本")
		c.render()
		return
	}
	description := c.text("由"+c.hangarPaperName(c.design.Sheet)+"自由设计保存", "Saved from a freestyle design on "+c.design.Sheet)
	plane, err := customplane.Create(customplane.CreateInput{
		Name: c.design.Name, Description: description,
		Paper: c.design.Sheet, Gsm: gsm, Grade: c.grade,
		Creases: creases, Trim: trim,
	}, now)
	if err != nil {
		c.hangarNotice = c.t("保存失败")
		c.render()
		return
	}
	c.hangar = append(c.hangar, plane)
	c.hangarPick = plane.ID
	c.persistHangar()
	c.hangarNotice = c.t("已保存到个人机库")
	c.render()
}

// hangarCopy duplicates the selected plane as a new derived record with a
// fresh ID (E05): geometry versions are copied verbatim, the display name
// gains a copy suffix, and the engine generation stays untouched.
func (c *controller) hangarCopy() {
	sel := c.selectedHangar()
	if sel == nil {
		c.hangarNotice = c.t("没有可复制的机型")
		c.render()
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	cp := *sel
	cp.ID = customplane.NewID("cp")
	cp.Name = sel.Name + " " + c.text("副本", "copy")
	cp.Origin = "derived"
	src := sel.ID
	cp.DerivedFrom = &src
	cp.CreatedAt, cp.ModifiedAt = now, now
	cp.Versions = append([]customplane.Version{}, sel.Versions...)
	if !customplane.Validate(cp) {
		c.hangarNotice = c.t("复制失败")
		c.render()
		return
	}
	c.hangar = append(c.hangar, cp)
	c.hangarPick = cp.ID
	c.persistHangar()
	c.hangarNotice = i18n.Translate(c.lang, "已复制机型：{name}", i18n.Vars{"name": cp.Name})
	c.render()
}

func (c *controller) hangarLoad() {
	for _, p := range c.hangar {
		if p.ID != c.hangarPick {
			continue
		}
		d := customDesign(p)
		c.design = d
		c.paper, c.plane = d.Sheet, p.ID
		c.custom = &p
		if v, ok := customVersion(p); ok {
			c.gsm, c.grade = int(v.Gsm), v.Grade
			// The plane's stored tuning becomes the current free-flight
			// tuning (trim state is global in TS); invalid entries reset to
			// zero instead of blocking the load.
			if tuned, err := paper.ValidateTrim(paper.TrimConfig{
				DihedralLeft: v.Trim.DihedralLeft, DihedralRight: v.Trim.DihedralRight,
				Winglet: v.Trim.Winglet, TrailingEdge: v.Trim.TrailingEdge,
			}); err == nil {
				c.trim = tuned
			} else {
				c.trim = paper.TrimConfig{}
			}
		}
		c.hangarOpen = false
		c.setStage("design")
		c.saveConfig()
		c.render()
		return
	}
	c.hangarNotice = c.t("载入失败")
	c.render()
}

func (c *controller) hangarExport() {
	for _, p := range c.hangar {
		if p.ID != c.hangarPick {
			continue
		}
		encoded, err := customplane.ExportPlane(p)
		if err != nil {
			c.hangarNotice = c.t("无法导出非法机型")
			c.render()
			return
		}
		c.hangarJSON = encoded
		c.setHTMLValue("#hangar-json", encoded)
		c.hangarNotice = c.t("已导出到文本框")
		c.render()
		return
	}
	c.hangarNotice = c.t("无法导出非法机型")
	c.render()
}

func (c *controller) setHTMLValue(selector, value string) {
	safe(func() js.Value {
		if node, ok := c.query(selector); ok && node.Truthy() {
			node.Set("value", value)
		}
		return js.Undefined()
	})
}

func (c *controller) hangarImport() {
	raw := strings.TrimSpace(c.hangarJSON)
	if raw == "" {
		raw = strings.TrimSpace(c.value("#hangar-json"))
	}
	p, info := customplane.ImportPlane(raw)
	if info.Invalid {
		c.hangarNotice = c.meta(info.Reason, c.text("文件格式无效", "Invalid file"))
		c.render()
		return
	}
	replaced := false
	for i := range c.hangar {
		if c.hangar[i].ID == p.ID {
			c.hangar[i] = p
			replaced = true
		}
	}
	if !replaced {
		c.hangar = append(c.hangar, p)
	}
	c.hangarPick = p.ID
	c.persistHangar()
	c.hangarNotice = i18n.Translate(c.lang, "已导入机型：{name}", i18n.Vars{"name": p.Name})
	c.render()
}

func (c *controller) renderHangar() {
	var b strings.Builder
	b.WriteString(`<p>` + ui.EscapeHTML(c.hangarNotice) + `</p>`)
	planes := hangar.List(c.hangar, hangar.Filter{Search: c.hangarSearch})
	if len(planes) == 0 {
		b.WriteString(`<p>` + ui.EscapeHTML(c.t("机库为空：把当前设计保存为新机型。")) + `</p>`)
	}
	for _, p := range planes {
		cls := "hangar-card"
		if p.ID == c.hangarPick {
			cls += " selected"
		}
		label := p.Name
		if v, ok := customVersion(p); ok {
			star := ""
			if p.Favorite {
				star = " ★"
			}
			label = fmt.Sprintf("%s · %s %dg · %d 折痕%s",
				p.Name, c.hangarPaperName(v.Paper), int(v.Gsm), len(v.Creases), star)
		}
		b.WriteString(`<button class="` + cls + `" data-act="hangar-pick" data-id="` + ui.EscapeAttr(p.ID) + `">`)
		b.WriteString(ui.EscapeHTML(label) + `</button>`)
	}
	c.setHTML(".hangar-list", b.String())
	c.renderHangarDetail()
	if len(c.quarantine) > 0 {
		var q strings.Builder
		q.WriteString(`<h3>` + ui.EscapeHTML(c.t("隔离存档（未参与飞行，保存时原样保留）")) + `</h3>`)
		for i, raw := range c.quarantine {
			preview := raw
			if len([]rune(preview)) > 160 {
				preview = string([]rune(preview)[:160])
			}
			q.WriteString(`<div class="quarantine-row"><code class="mono">` + ui.EscapeHTML(preview) + `</code>`)
			q.WriteString(`<button type="button" data-act="hangar-qview" data-idx="` + strconv.Itoa(i) + `">` + ui.EscapeHTML(c.t("查看原文")) + `</button></div>`)
		}
		c.setHTML(".hangar-quarantine", q.String())
		c.visible(".hangar-quarantine", true)
	} else {
		c.visible(".hangar-quarantine", false)
	}
}
