//go:build js && wasm

package main

import (
	"fmt"
	"strings"
	"syscall/js"
	"time"

	"foldfly/internal/game"
	"foldfly/internal/game/customplane"
	"foldfly/internal/game/hangar"
	"foldfly/internal/game/share"
	"foldfly/internal/i18n"
	"foldfly/internal/paper"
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

func (c *controller) newCustomPlane() customplane.Plane {
	now := time.Now().UTC().Format(time.RFC3339)
	id := fmt.Sprintf("plane-%d", time.Now().UnixNano())
	version := customplane.Version{
		ID: fmt.Sprintf("v-%d", time.Now().UnixNano()), Paper: c.design.Sheet, Gsm: float64(c.gsm), Grade: c.grade,
		Creases: designCreases(c.design.Creases), FoldQuality: 1,
		Adjustments: map[string]customplane.Adjustment{}, Trim: customplane.Trim{},
		FoldEngineVersion: game.CurrentFoldEngineVersion, DesignVersion: customplane.DesignVersion,
		CreatedAt: now, FlightIDs: []string{},
	}
	description := c.text("由自定义折痕保存的纸飞机", "A paper plane saved from custom creases")
	return customplane.Plane{
		ID: id, Name: c.design.Name, Description: description, Origin: "original",
		CreatedAt: now, ModifiedAt: now, CurrentVersionID: version.ID,
		Versions: []customplane.Version{version}, Favorite: false,
		GeometryVersion: 1, FormatVersion: customplane.FormatVersion,
	}
}

func (c *controller) loadHangar() {
	loaded := hangar.Load(func(key string) string { return c.storageGet(key) })
	c.hangar = loaded.Result.Planes
	c.quarantine = append([]string{}, loaded.Result.Rejected...)
	if c.hangarPick == "" && len(c.hangar) > 0 {
		c.hangarPick = c.hangar[0].ID
	}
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

func (c *controller) hangarSave() {
	// Saving always creates a fresh plane from the current design; a damaged
	// whole-file archive is preserved verbatim by hangar.Encode.
	plane := c.newCustomPlane()
	c.hangar = append(c.hangar, plane)
	c.hangarPick = plane.ID
	c.persistHangar()
	c.hangarNotice = c.t("已保存到个人机库")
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
		c.stage = "design"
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
	if len(c.hangar) == 0 {
		b.WriteString(`<p>` + ui.EscapeHTML(c.t("机库为空：把当前设计保存为新机型。")) + `</p>`)
	}
	for _, p := range c.hangar {
		cls := "hangar-card"
		if p.ID == c.hangarPick {
			cls += " selected"
		}
		b.WriteString(`<button class="` + cls + `" data-act="hangar-pick" data-id="` + ui.EscapeAttr(p.ID) + `">`)
		b.WriteString(ui.EscapeHTML(p.Name) + `</button>`)
	}
	c.setHTML(".hangar-list", b.String())
	if len(c.quarantine) > 0 {
		var q strings.Builder
		q.WriteString(`<h3>` + ui.EscapeHTML(c.t("隔离存档（未参与飞行，保存时原样保留）")) + `</h3>`)
		for _, raw := range c.quarantine {
			q.WriteString(`<code>` + ui.EscapeHTML(raw) + `</code>`)
		}
		c.setHTML(".hangar-quarantine", q.String())
		c.visible(".hangar-quarantine", true)
	} else {
		c.visible(".hangar-quarantine", false)
	}
}
