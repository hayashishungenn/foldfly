//go:build js && wasm

package main

import (
	"fmt"
	"strconv"
	"strings"
	"syscall/js"
	"time"

	"foldfly/internal/app"
	"foldfly/internal/fold"
	"foldfly/internal/game"
	"foldfly/internal/game/achievements"
	"foldfly/internal/game/career"
	"foldfly/internal/game/competition"
	"foldfly/internal/game/draft"
	"foldfly/internal/game/hangar"
	"foldfly/internal/game/share"
	"foldfly/internal/i18n"
	"foldfly/internal/paper"
	"foldfly/internal/paperdata"
	"foldfly/internal/ui"
)

// setStage is the single doorway for c.stage writes (taskbook A04): every
// transition validates against internal/app's legal table, and an illegal
// jump is refused with a published marker instead of silently landing.
// Session cleanup stays with callers (abandonFlight etc.); this only owns
// legality so scattered assignments cannot bypass the machine.
func (c *controller) setStage(next string) bool {
	if c.stage == next {
		return true
	}
	if !app.IsLegal(app.Stage(c.stage), app.Stage(next)) {
		c.bridge.Publish("__foldflyIllegalStage", map[string]any{
			"from": c.stage, "to": next,
		})
		return false
	}
	previous := c.stage
	c.stage = next
	// Leaving a daily flight ends its ownership: discard any unsettled
	// throw and restore the pre-daily free-flight winds/label. Illegal or
	// same-stage transitions returned above, so a plain redraw never clears.
	if previous == "flight" && next != "flight" && c.daily != nil {
		c.abandonFlight()
		c.clearDaily()
	}
	// The 3D canvas belongs to the flight/design presentation; dispose the
	// bridge when leaving those stages so GPU resources do not outlive the
	// view (the toggle can rebuild it on re-entry).
	if (previous == "flight" || previous == "design") && next != "flight" && next != "design" && c.bridge3dOK {
		c.view3d = false
		c.disposeBridge3D()
	}
	return true
}

func (c *controller) mount() {
	var b strings.Builder
	b.WriteString(`<nav class="progress-nav"><span data-stage-link="paper">` + ui.EscapeHTML(c.t("折纸")) + `</span><span data-stage-link="flight">` + ui.EscapeHTML(c.t("投掷")) + `</span>`)
	b.WriteString(`<button id="lang-toggle" data-act="lang" aria-label="language">` + c.langLabel() + `</button>`)
	b.WriteString(`<button id="sound-toggle" data-act="sound">` + ui.EscapeHTML(c.t("声音开启")) + `</button></nav>`)
	b.WriteString(`<p id="app-notice" role="status"></p>`)

	b.WriteString(`<section id="workshop"><h2 id="title">` + ui.EscapeHTML(c.t("从一张纸开始")) + `</h2>`)
	b.WriteString(`<div class="config"><div id="weights">`)
	for _, w := range paperdata.Weights {
		b.WriteString(`<button data-weight="` + strconv.Itoa(w) + `">` + strconv.Itoa(w) + ` gsm</button>`)
	}
	b.WriteString(`</div><div id="papers">`)
	for _, p := range paperdata.Papers {
		b.WriteString(`<button data-paper="` + ui.EscapeAttr(p.ID) + `">` + ui.EscapeHTML(p.Name) + `</button>`)
	}
	b.WriteString(`</div><div id="planes">`)
	for _, id := range []string{"dart", "suzanne", "mach5", "skyking", "nakamura", "zerofighter", "blackburn"} {
		b.WriteString(`<button data-plane="` + ui.EscapeAttr(id) + `">` + ui.EscapeHTML(c.planeName(id)) + `</button>`)
	}
	b.WriteString(`</div></div>`)
	b.WriteString(`<div class="blueprint-board"><strong>` + ui.EscapeHTML(c.planeName(c.plane)) + `</strong><span>` + ui.EscapeHTML(c.paperName()) + ` · ` + strconv.Itoa(c.gsm) + ` gsm</span>`)
	st, err := c.currentFoldState()
	if err == nil {
		span := c.paperWidthMeters() * 100
		if st.BodyAxisX != nil {
			span = *st.BodyAxisX * 100
		}
		b.WriteString(`<span>` + ui.EscapeHTML(fmt.Sprintf("%.2f", span)) + ` cm</span>`)
	}
	b.WriteString(`</div>`)
	b.WriteString(`<details id="plane-detail"><summary>` + ui.EscapeHTML(c.text("机型详情", "Plane details")) + `</summary><label>` + ui.EscapeHTML(c.text("纸张材质", "Paper grade")) + ` <select id="paper-grade">`)
	for _, g := range []string{"copy", "news", "kraft"} {
		b.WriteString(`<option value="` + g + `">` + ui.EscapeHTML(c.gradeName(g)) + `</option>`)
	}
	b.WriteString(`</select></label><table><tr><td>` + ui.EscapeHTML(c.planeName(c.plane)) + `</td><td>` + ui.EscapeHTML(c.paperName()) + `</td></tr></table></details>`)
	b.WriteString(`<div class="actions"><button id="resume-fold" class="primary" data-act="resume-fold" hidden></button>`)
	b.WriteString(`<button id="start" data-act="start">` + ui.EscapeHTML(c.t("开始折纸")+" →") + `</button>`)
	b.WriteString(`<button id="design-start" data-act="design-start">` + ui.EscapeHTML(c.t("自由设计台")) + `</button>`)
	b.WriteString(`<button id="career-start" data-act="career-start">` + ui.EscapeHTML(c.t("生涯模式")) + `</button>`)
	b.WriteString(`<button id="archive-open" data-act="archive-open">` + ui.EscapeHTML(c.t("成就")) + `</button>`)
	b.WriteString(`<button id="lang" data-act="lang">` + c.langLabel() + `</button>`)
	b.WriteString(`<button id="continue-fold" class="primary" data-act="continue-fold">` + ui.EscapeHTML(c.t("开始折纸")+" →") + `</button></div>`)
	b.WriteString(`<p id="draft-note" hidden></p>`)
	b.WriteString(`<p id="shared-result" class="shared-result" hidden></p></section>`)

	b.WriteString(`<section id="design" hidden><div class="section-head"><h2>` + ui.EscapeHTML(c.t("自由设计台")) + `</h2>`)
	b.WriteString(`<p>` + ui.EscapeHTML(c.t("在画布上点两点定一道折痕")) + `</p><p id="design-msg"></p></div>`)
	b.WriteString(`<div class="actions"><button id="design-guide-h" data-act="guide-h">` + ui.EscapeHTML(c.text("水平辅助线", "Horizontal guide")) + `</button>`)
	b.WriteString(`<button id="design-guide-v" data-act="guide-v">` + ui.EscapeHTML(c.text("垂直辅助线", "Vertical guide")) + `</button>`)
	b.WriteString(`<button id="design-guide-center" data-act="guide-center">` + ui.EscapeHTML(c.text("中线", "Centerline")) + `</button>`)
	b.WriteString(`<button id="design-kind" data-act="design-kind"></button>`)
	b.WriteString(`<button id="design-layer" data-act="design-layer"></button>`)
	b.WriteString(`<button id="design-open" data-act="design-open"></button>`)
	b.WriteString(`<button id="design-snap" data-act="snap"></button>`)
	b.WriteString(`<button id="design-undo" data-act="design-undo">` + ui.EscapeHTML(c.t("撤销上一道")) + `</button>`)
	b.WriteString(`<button id="design-redo" data-act="design-redo">` + ui.EscapeHTML(c.t("重做一道")) + `</button>`)
	b.WriteString(`<button id="design-guide-diag" data-act="guide-diag">` + ui.EscapeHTML(c.text("对角辅助线", "Diagonal guide")) + `</button>`)
	b.WriteString(`<button id="design-clear" data-act="design-clear">` + ui.EscapeHTML(c.t("清空重折")) + `</button>`)
	b.WriteString(`<button id="design-save" data-act="design-save">` + ui.EscapeHTML(c.t("保存到本地")) + `</button>`)
	b.WriteString(`<button id="design-load" data-act="design-load">` + ui.EscapeHTML(c.t("载入本地")) + `</button>`)
	b.WriteString(`<button id="design-hangar" data-act="hangar-open">` + ui.EscapeHTML(c.t("个人机库")) + `</button>`)
	b.WriteString(`<button id="design-share" data-act="design-share">` + ui.EscapeHTML(c.t("分享这次配置")) + `</button>`)
	b.WriteString(`<button id="design-fly" data-act="design-fly">` + ui.EscapeHTML(c.t("上场投掷")+" →") + `</button>`)
	b.WriteString(`<button id="design-back" data-act="design-back">` + ui.EscapeHTML(c.t("返回设计台")) + `</button></div>`)
	b.WriteString(`<div class="section-head"><p id="design-error"></p></div></section>`)

	b.WriteString(`<section id="fold-stage" hidden><div class="fold-panel"><div class="section-head"><div><p class="eyebrow" id="fold-plane"></p><h2 id="fold-heading"></h2><p id="fold-sub"></p></div>`)
	b.WriteString(`<div class="fold-head-tools"><button id="fold-workshop" data-act="fold-workshop">` + ui.EscapeHTML(c.t("返回工坊")) + `</button>`)
	b.WriteString(`<button id="toggle-fold-mode" data-act="toggle-fold-mode"></button>`)
	b.WriteString(`<span class="step-count mono" id="fold-count"></span></div></div>`)
	b.WriteString(`<div class="canvas-wrap fold-canvas"><canvas id="fold-step" width="960" height="600" tabindex="0" aria-label="` + ui.EscapeAttr(c.t("折纸工作台")) + `"></canvas></div>`)
	b.WriteString(`<div class="fold-preview"><label for="fold-preview">` + ui.EscapeHTML(c.t("折纸预览")) + `</label>`)
	b.WriteString(` <input id="fold-preview" type="range" min="0" max="100" step="1" value="0" aria-valuetext="0%">`)
	b.WriteString(` <output class="mono" id="fold-preview-value" for="fold-preview" aria-live="off">0%</output></div>`)
	b.WriteString(`<p id="workshop-notice" class="workshop-notice" role="status" hidden></p>`)
	b.WriteString(`<div class="step-timeline" id="fold-timeline" role="group" aria-label="` + ui.EscapeAttr(c.t("步骤时间轴")) + `"></div>`)
	b.WriteString(`<div class="legend" id="fold-legend"></div>`)
	b.WriteString(`<div class="actions"><button id="back" data-act="fold-back">` + ui.EscapeHTML(c.t("← 上一步")) + `</button>`)
	b.WriteString(`<button id="redo" data-act="fold-redo">` + ui.EscapeHTML(c.t("重做 ↻")) + `</button>`)
	b.WriteString(`<button id="fold-hint" data-act="fold-hint">` + ui.EscapeHTML(c.t("提示")) + `</button>`)
	b.WriteString(`<button id="auto" data-act="fold-auto">` + ui.EscapeHTML(c.t("自动演示")) + `</button>`)
	b.WriteString(`<button id="finish-fold" data-act="finish-fold">` + ui.EscapeHTML(c.t("跳过教学")) + `</button><span class="spacer"></span>`)
	b.WriteString(`<button class="primary" id="fold-next" data-act="fold-next">` + ui.EscapeHTML(c.t("完成这一步 →")) + `</button></div></div></section>`)

	b.WriteString(`<section id="ready" hidden><div class="section-head"><h2 id="ready-title">` + ui.EscapeHTML(c.t("给它一次飞行")) + `</h2><p>` + ui.EscapeHTML(c.t("准备起飞 · 拖动蓄力或调整滑块，查看虚线预演")) + `</p></div>`)
	b.WriteString(`<button id="next" data-act="next">` + ui.EscapeHTML(c.t("投掷纸飞机")+" →") + `</button><p class="shared-result" hidden></p></section>`)

	b.WriteString(`<section id="flight" hidden><div class="flight-panel"><div class="section-head"><h2 id="flight-title">` + ui.EscapeHTML(c.t("给它一次飞行")) + `</h2><p id="flight-sub"></p></div>`)
	b.WriteString(`<div class="controls"><label>` + ui.EscapeHTML(c.t("投掷角度")) + ` <input id="angle" type="range" min="0" max="75" value="` + fmt.Sprintf("%.0f", c.angle) + `"></label>`)
	b.WriteString(`<label>` + ui.EscapeHTML(c.t("投掷力度")) + ` <input id="speed" type="range" min="6" max="28" value="` + fmt.Sprintf("%.0f", c.speed) + `"></label>`)
	b.WriteString(`<label>` + ui.EscapeHTML(c.t("风")) + ` <input id="wind" type="range" min="-4" max="4" value="` + fmt.Sprintf("%.0f", c.wind) + `"></label>`)
	b.WriteString(`<label>` + ui.EscapeHTML(c.t("侧风（右为正）")) + ` <input id="crosswind" type="range" min="-4" max="4" value="` + fmt.Sprintf("%.0f", c.cross) + `"></label></div>`)
	b.WriteString(`<div class="actions"><button id="view3d-toggle" data-act="view3d-toggle" aria-pressed="false">` + ui.EscapeHTML(c.text("三维视图", "3D view")) + `</button>`)
	b.WriteString(`<span id="view3d-status" class="mono"></span></div>`)
	b.WriteString(`<div class="actions" role="group" aria-label="` + ui.EscapeAttr(c.t("镜头")) + `">`)
	b.WriteString(`<button data-act="cam-side" data-cam="side">` + ui.EscapeHTML(c.t("侧视")) + `</button>`)
	b.WriteString(`<button data-act="cam-follow" data-cam="follow">` + ui.EscapeHTML(c.t("跟随")) + `</button>`)
	b.WriteString(`<button data-act="cam-top" data-cam="top">` + ui.EscapeHTML(c.t("俯视")) + `</button>`)
	b.WriteString(`<button data-act="cam-pano" data-cam="pano">` + ui.EscapeHTML(c.t("全景")) + `</button></div>`)
	b.WriteString(`<div class="actions"><button id="daily-start" data-act="daily-start">` + ui.EscapeHTML(c.text("每日挑战", "Daily challenge")) + `</button><span id="daily-info" class="mono"></span></div>`)
	b.WriteString(`<div class="actions"><button id="throw" data-act="throw">` + ui.EscapeHTML(c.throwLabel()) + `</button>`)
	b.WriteString(`<button id="pause-flight" data-act="pause"></button>`)
	b.WriteString(`<button id="share" data-act="share">` + ui.EscapeHTML(c.t("分享这次配置")) + `</button>`)
	b.WriteString(`<button id="mode-comp" data-act="comp-mode">` + ui.EscapeHTML(c.t("正式比赛")) + `</button>`)
	b.WriteString(`<button id="change" data-act="change">` + ui.EscapeHTML(c.t("换纸重折")) + `</button></div>`)
	b.WriteString(`<details id="trim-panel"><summary>` + ui.EscapeHTML(c.t("机翼调校")) + `</summary><div class="controls"><label>` + ui.EscapeHTML(c.t("左上反角")) + ` <input id="trim-left" type="range" min="-20" max="20" step="0.5" value="0"></label>`)
	b.WriteString(`<label>` + ui.EscapeHTML(c.t("右上反角")) + ` <input id="trim-right" type="range" min="-20" max="20" step="0.5" value="0"></label></div></details>`)
	b.WriteString(`<p class="comp-banner" hidden></p><p class="flight-status"></p><div class="results"><div></div><div></div><div></div></div>`)
	b.WriteString(`<p id="challenge-result"></p><p class="shared-result" hidden></p>`)
	b.WriteString(`<details id="aero-deep-panel"><summary>` + ui.EscapeHTML(c.t("高级分析：受力矢量、极曲线、轨迹诊断与几何参数")) + `</summary><div id="aero-deep-content"></div></details>`)
	b.WriteString(`<div class="actions"><button id="comp-next-turn" data-act="comp-next" hidden></button><button id="comp-review-next" data-act="comp-next" hidden></button>`)
	b.WriteString(`<button id="comp-abort" data-act="comp-abort" hidden>` + ui.EscapeHTML(c.t("中途退赛")) + `</button></div></div></section>`)

	b.WriteString(`<section id="comp-setup" hidden><div class="section-head"><h2>` + ui.EscapeHTML(c.t("正式比赛")) + `</h2><p>` + ui.EscapeHTML(c.text("选择项目与选手", "Choose an event and players")) + `</p></div>`)
	b.WriteString(`<div class="actions"><button data-act="comp-event" data-event="distance">` + ui.EscapeHTML(c.t("距离赛")) + `</button>`)
	b.WriteString(`<button id="comp-ev-duration" data-act="comp-event" data-event="duration">` + ui.EscapeHTML(c.t("滞空赛")) + `</button>`)
	b.WriteString(`<button data-act="comp-event" data-event="accuracy">` + ui.EscapeHTML(c.t("精准赛")) + `</button></div>`)
	b.WriteString(`<div class="actions"><button data-act="comp-count" data-comp-count="1" data-count="1">1</button><button id="comp-count-2" data-act="comp-count" data-comp-count="2" data-count="2">2</button>`)
	b.WriteString(`<button data-act="comp-count" data-comp-count="3" data-count="3">3</button><button id="comp-count-4" data-act="comp-count" data-comp-count="4" data-count="4">4</button></div>`)
	b.WriteString(`<div class="actions"><button data-act="comp-grade" data-grade="copy">` + ui.EscapeHTML(c.gradeName("copy")) + `</button>`)
	b.WriteString(`<button data-act="comp-grade" data-grade="news">` + ui.EscapeHTML(c.gradeName("news")) + `</button></div>`)
	b.WriteString(`<p id="comp-setup-info"></p><div id="comp-players"></div><button id="comp-reroll-seed" data-act="comp-reroll">` + ui.EscapeHTML(c.text("重新抽签", "Reroll seed")) + `</button>`)
	b.WriteString(`<button id="comp-start" data-act="comp-start">` + ui.EscapeHTML(c.t("开始正式比赛 →")) + `</button></section>`)

	b.WriteString(`<section id="standings" hidden><div class="section-head"><h2>` + ui.EscapeHTML(c.t("正式比赛排行榜")) + `</h2><p id="standings-info"></p></div>`)
	b.WriteString(`<table class="standings-table"><thead><tr><th>#</th><th>` + ui.EscapeHTML(c.t("选手")) + `</th><th>` + ui.EscapeHTML(c.t("机型")) + `</th><th>` + ui.EscapeHTML(c.t("第 1 投")) + `</th><th>` + ui.EscapeHTML(c.t("第 2 投")) + `</th><th>` + ui.EscapeHTML(c.t("第 3 投")) + `</th><th>` + ui.EscapeHTML(c.t("最佳有效成绩")) + `</th></tr></thead><tbody></tbody></table>`)
	b.WriteString(`<button id="comp-rematch" data-act="comp-rematch">` + ui.EscapeHTML(c.text("重赛", "Rematch")) + `</button></section>`)

	b.WriteString(`<section id="career" hidden><div class="section-head"><h2>` + ui.EscapeHTML(c.t("生涯模式")) + `</h2><p id="career-progress"></p></div>`)
	b.WriteString(`<div class="career-grid"></div><button id="career-back" data-act="career-back">` + ui.EscapeHTML(c.t("返回设计台")) + `</button></section>`)

	b.WriteString(`<section id="archive" hidden><div class="section-head"><h2>` + ui.EscapeHTML(c.t("🏆 纪录墙与成就")) + `</h2><p id="achievement-count"></p></div>`)
	b.WriteString(`<div class="records-wall"></div><div class="achievement-list"></div></section>`)

	b.WriteString(`<aside id="hangar-panel" class="hangar-panel" hidden><div class="section-head"><h2>` + ui.EscapeHTML(c.t("个人机库")) + `</h2><p id="hangar-msg"></p></div>`)
	b.WriteString(`<div class="hangar-list"></div><div class="hangar-detail"></div><div class="hangar-quarantine" hidden></div>`)
	b.WriteString(`<input id="hangar-search" placeholder="` + ui.EscapeAttr(c.t("搜索机型")) + `">`)
	b.WriteString(`<textarea id="hangar-json" rows="6"></textarea><div class="actions">`)
	b.WriteString(`<button id="hangar-save" data-act="hangar-save">` + ui.EscapeHTML(c.t("保存到本地")) + `</button>`)
	b.WriteString(`<button id="hangar-load" data-act="hangar-load">` + ui.EscapeHTML(c.t("载入本地")) + `</button>`)
	b.WriteString(`<input id="hangar-name" placeholder="` + ui.EscapeAttr(c.t("机型名称")) + `">`)
	b.WriteString(`<button id="hangar-rename" data-act="hangar-rename">` + ui.EscapeHTML(c.t("重命名")) + `</button>`)
	b.WriteString(`<button id="hangar-copy" data-act="hangar-copy">` + ui.EscapeHTML(c.t("复制")) + `</button>`)
	b.WriteString(`<button id="hangar-favorite" data-act="hangar-favorite">` + ui.EscapeHTML(c.t("收藏")) + `</button>`)
	b.WriteString(`<button id="hangar-delete" data-act="hangar-delete">` + ui.EscapeHTML(c.t("删除")) + `</button>`)
	b.WriteString(`<button id="hangar-export" data-act="hangar-export">` + ui.EscapeHTML(c.t("导出 JSON")) + `</button>`)
	b.WriteString(`<button id="hangar-import" data-act="hangar-import">` + ui.EscapeHTML(c.t("导入 JSON")) + `</button>`)
	b.WriteString(`<button id="hangar-qimport" data-act="hangar-qimport">` + ui.EscapeHTML(c.t("导入隔离存档")) + `</button>`)
	b.WriteString(`<button id="hangar-qdrop" data-act="hangar-qdrop">` + ui.EscapeHTML(c.t("丢弃隔离存档")) + `</button>`)
	b.WriteString(`<button id="hangar-close" data-act="hangar-close">` + ui.EscapeHTML(c.t("关闭机库")) + `</button></div></aside>`)

	b.WriteString(`<div id="canvas-wrap"><canvas id="fold" width="960" height="600" aria-label="折纸与飞行画布"></canvas><canvas id="flight3d" width="960" height="600" hidden aria-label="` + ui.EscapeAttr(c.t("三维飞行视图")) + `"></canvas></div>`)
	b.WriteString(`<script type="module">import('./three-bridge.js').then(m => { window.__foldflyBridgeModule = m; }).catch(() => { window.__foldflyBridgeModule = null; });</script>`)
	c.bridge.SetHTML("app", b.String())
}

func (c *controller) langLabel() string {
	if c.lang == i18n.EN {
		return "中文"
	}
	return "EN"
}

func (c *controller) planeName(id string) string {
	if c.custom != nil && c.custom.ID == id {
		return c.custom.Name
	}
	return i18n.T(c.lang, c.rawPlaneName(id))
}

func (c *controller) rawPlaneName(id string) string {
	switch id {
	case "dart":
		return "经典尖头机"
	case "mach5":
		return "Mach 5（工程近似）"
	case "zerofighter":
		return "Zero Fighter（工程近似）"
	default:
		return id
	}
}

func (c *controller) paperName() string {
	for _, p := range paperdata.Papers {
		if p.ID == c.paper {
			return i18n.T(c.lang, p.Name)
		}
	}
	return c.paper
}

func (c *controller) gradeName(id string) string {
	switch id {
	case "news":
		return c.t("新闻纸")
	case "kraft":
		return c.t("牛皮纸")
	default:
		return c.text("复印纸", "Copy paper")
	}
}

func (c *controller) throwLabel() string {
	if c.done {
		return c.t("再次投掷 →")
	}
	return c.t("投掷纸飞机 →")
}

// sharedMessage reports the score embedded in an opened #flight= link and
// whether the current model reproduces it (TS main.ts:1415 parity), instead
// of unconditionally claiming reproducibility.
func (c *controller) sharedMessage() string {
	if !c.shared || c.sharedResult == nil {
		return c.text("当前模型可复现", "Current model reproduces this result")
	}
	r := c.sharedResult
	score := c.text(
		fmt.Sprintf("分享的成绩：%.1f m · %.1f s · 最高 %.1f m。", r.Distance, r.Duration, r.Height),
		fmt.Sprintf("Shared result: %.1f m · %.1f s · peak %.1f m.", r.Distance, r.Duration, r.Height),
	)
	reproduced := false
	if pf := c.previewFlight(); pf != nil && pf.Landed {
		reproduced = share.MatchesSharedResult(*r, game.Result{Distance: pf.Distance, Duration: pf.Duration, Height: pf.Height})
	}
	if reproduced {
		return score + c.text("当前模型可复现。", "The current model reproduces it.")
	}
	return score + c.text("当前模型结果不同，可能来自其他版本。", "The current model gives a different result, possibly from another version.")
}

func (c *controller) bind() {
	c.on("aero-deep-panel", "toggle", func(e js.Value) {
		c.fillDeepPanel()
	})
	c.on("app", "click", func(e js.Value) {
		target := e.Get("target")
		if node, ok := c.closest(target, "#fold"); ok && node.Truthy() {
			c.onCanvasClick(e, node)
			return
		}
		node, ok := c.closest(target, "[data-act],[data-plane],[data-weight],[data-paper],[data-stage-link]")
		if !ok || !node.Truthy() {
			return
		}
		c.act(node)
	})
	c.on("app", "input", func(e js.Value) {
		id := c.docString(func() js.Value { return e.Get("target").Get("id") })
		switch id {
		case "angle", "speed", "wind", "crosswind":
			// A daily run freezes both wind channels (D1): ignore writes and
			// snap the slider display back to the frozen half-step value.
			if c.daily != nil && (id == "wind" || id == "crosswind") {
				if c.stage == "flight" {
					c.render()
				}
				break
			}
			v, _ := strconv.ParseFloat(c.value("#"+id), 64)
			switch id {
			case "angle":
				c.angle = v
			case "speed":
				c.speed = v
			case "wind":
				c.wind = v
			case "crosswind":
				c.cross = v
			}
			c.saveConfig()
			// Live dashed rehearsal: the flight canvas previews the current
			// configuration (G11-B3), so sliders must re-render immediately.
			if c.stage == "flight" {
				c.render()
			}
		case "trim-left", "trim-right":
			// TS trim sliders parity (main.ts:1460-1461/1731-1732): free
			// flight only; the sim validates the tuning at throw time.
			if c.comp != nil || c.activeChallenge != "" {
				break
			}
			v, _ := strconv.ParseFloat(c.value("#"+id), 64)
			if v < -paper.TrimBounds.Dihedral {
				v = -paper.TrimBounds.Dihedral
			}
			if v > paper.TrimBounds.Dihedral {
				v = paper.TrimBounds.Dihedral
			}
			if id == "trim-left" {
				c.trim.DihedralLeft = v
			} else {
				c.trim.DihedralRight = v
			}
			if c.stage == "flight" {
				c.render()
			}
		case "hangar-json":
			c.hangarJSON = c.value("#hangar-json")
		case "fold-preview":
			c.previewFold(c.value("#fold-preview"))
		}
	})
	c.on("app", "change", func(e js.Value) {
		switch c.docString(func() js.Value { return e.Get("target").Get("id") }) {
		case "paper-grade":
			c.grade = c.value("#paper-grade")
			c.saveConfig()
			c.render()
		case "hangar-search":
			// Search repaints the list only: a full render would drop
			// the input focus while typing.
			c.hangarSearch = c.value("#hangar-search")
			c.renderHangar()
		}
	})
	c.bridge.OnGlobal("storage", func(e js.Value) {
		defer func() { _ = recover() }()
		key := c.docString(func() js.Value { return e.Get("key") })
		if strings.HasPrefix(key, "foldfly-hangar") {
			c.loadHangar()
			c.renderLists()
		}
	})
	// Drag-to-throw slingshot (E-2) and fold hand-drag (C-7), both delegated
	// at the document level so the handlers survive canvas re-mounts. Each
	// gates on its own stage, so the two gestures never overlap.
	c.bridge.OnGlobal("pointerdown", func(e js.Value) {
		defer func() { _ = recover() }()
		c.foldDown(e)
		c.dragDown(e)
	})
	c.bridge.OnGlobal("pointermove", func(e js.Value) {
		defer func() { _ = recover() }()
		c.foldMove(e)
		c.dragMove(e)
		c.designHoverMove(e)
	})
	c.bridge.OnGlobal("pointerup", func(e js.Value) {
		defer func() { _ = recover() }()
		c.foldUp(e, false)
		c.dragUp(e, false)
	})
	c.bridge.OnGlobal("pointercancel", func(e js.Value) {
		defer func() { _ = recover() }()
		c.foldUp(e, true)
		c.dragUp(e, true)
	})
	// Capture loss (element removed / browser reclaim) must not leave a
	// gesture hanging: treat it exactly like a cancel.
	c.bridge.OnGlobal("lostpointercapture", func(e js.Value) {
		defer func() { _ = recover() }()
		c.foldUp(e, true)
		c.dragUp(e, true)
	})
	// visibilitychange auto-pause (taskbook A04): hide mid-flight pauses the
	// playback clock and silences the wind bed; show resumes without
	// re-settling. Manual pause is never auto-resumed.
	c.bridge.OnGlobal("visibilitychange", func(e js.Value) {
		defer func() { _ = recover() }()
		hidden, good := safe(func() js.Value { return c.bridge.Document().Get("hidden") })
		if !good {
			return
		}
		if hidden.Truthy() {
			if c.stage == "flight" && !c.done && c.flight.Duration > 0 && !c.paused {
				c.paused = true
				c.pausedByVisibility = true
				c.sound.apply(c.sound.ctl.Wind(0))
				c.draw()
			}
			return
		}
		if c.stage == "flight" && c.paused && c.pausedByVisibility {
			c.paused = false
			c.pausedByVisibility = false
			c.last = 0
			c.draw()
		}
	})
	// Keyboard scored folding (taskbook C01): arrows move the virtual grab
	// point from the resolved handle toward the target, Enter commits through
	// the same commitFoldDrag path as a pointer release, Esc reverts. The
	// canvas carries tabindex=0 (ui.go fold canvas) and the handler only acts
	// while the fold canvas holds focus or a keyboard drag is active.
	c.bridge.OnGlobal("keydown", func(e js.Value) {
		defer func() { _ = recover() }()
		c.foldKeyDown(e)
	})
}

func (c *controller) act(node js.Value) {
	if id := c.dataset(node, "act"); id != "" {
		c.action(id, node)
		return
	}
	if w := c.dataset(node, "weight"); w != "" {
		if v, err := strconv.Atoi(w); err == nil {
			c.gsm = v
		}
		c.saveConfig()
		c.render()
		return
	}
	if p := c.dataset(node, "paper"); p != "" {
		c.paper = p
		c.saveConfig()
		c.render()
		return
	}
	if p := c.dataset(node, "plane"); p != "" {
		c.plane = p
		c.custom = nil
		c.saveConfig()
		c.render()
		return
	}
	if stage := c.dataset(node, "stageLink"); stage != "" {
		c.setStage(stage)
		c.render()
	}
}

func (c *controller) action(id string, node js.Value) {
	switch id {
	case "lang":
		if c.lang == i18n.ZH {
			c.lang = i18n.EN
		} else {
			c.lang = i18n.ZH
		}
		c.storageSet("foldfly-lang", string(c.lang))
		safe(func() js.Value {
			js.Global().Get("document").Get("documentElement").Set("lang", string(c.lang))
			return js.Undefined()
		})
		c.mount()
		c.render()
	case "sound":
		// TS sound-toggle parity: flip the controller, apply the mute/unmute
		// ramps, and label the button with the new state.
		c.sound.apply(c.sound.ctl.Toggle())
		c.render()
	case "start":
		c.gotoFold()
	case "design-start":
		// TS parity (main.ts:628-635): entering from paper selection starts
		// a fresh workbench on the current sheet.
		c.design = share.Design{Version: 1, Sheet: c.paper, Name: c.text("我的纸飞机", "My plane"), Creases: []share.Crease{}}
		c.setStage("design")
		c.designNotice = ""
		c.designKind, c.designLayer, c.designOpen = "valley", "all", false
		c.designFirst = nil
		c.render()
	case "design-back":
		c.setStage("paper")
		c.render()
	case "design-kind":
		if c.designKind == "mountain" {
			c.designKind = "valley"
		} else {
			c.designKind = "mountain"
		}
		c.render()
	case "design-layer":
		if c.designLayer == "top" {
			c.designLayer = "all"
		} else {
			c.designLayer = "top"
		}
		c.render()
	case "design-open":
		c.designOpen = !c.designOpen
		c.render()
	case "design-undo":
		c.designUndo()
	case "design-redo":
		c.designRedoAction()
	case "guide-diag":
		c.guideCrease("diagonal")
	case "design-clear":
		c.designClear()
	case "design-save":
		c.designNotice = ""
		c.saveDesign()
		c.render()
	case "design-load":
		c.loadDesign()
	case "guide-h":
		c.guideCrease("horizontal")
	case "guide-v":
		c.guideCrease("vertical")
	case "guide-center":
		c.guideCrease("center")
	case "snap":
		c.designSnap = !c.designSnap
		c.designHover = nil
		c.render()
	case "design-share":
		c.shareDesign()
	case "design-fly":
		c.designFly()
	case "hangar-open":
		c.hangarOpen = true
		c.render()
	case "hangar-close":
		c.hangarOpen = false
		c.render()
	case "hangar-pick":
		c.hangarPick = c.dataset(node, "id")
		// TS select parity: touching a card refreshes its last-used stamp.
		for i := range c.hangar {
			if c.hangar[i].ID == c.hangarPick {
				now := time.Now().UTC().Format(time.RFC3339)
				c.hangar[i] = hangar.MarkUsed(c.hangar[i], now)
			}
		}
		c.persistHangar()
		c.render()
	case "hangar-rename":
		name := strings.TrimSpace(c.value("#hangar-name"))
		if name == "" {
			c.hangarNotice = c.t("机型名称不能为空")
			c.render()
			break
		}
		renamed := false
		for i := range c.hangar {
			if c.hangar[i].ID == c.hangarPick {
				now := time.Now().UTC().Format(time.RFC3339)
				if next, err := hangar.Rename(c.hangar[i], name, now); err == nil {
					c.hangar[i] = next
					renamed = true
				}
			}
		}
		if renamed {
			c.hangarNotice = c.t("机型已重命名")
		} else {
			c.hangarNotice = c.t("重命名失败")
		}
		c.persistHangar()
		c.render()
	case "hangar-copy":
		c.hangarCopy()
	case "hangar-favorite":
		for i := range c.hangar {
			if c.hangar[i].ID == c.hangarPick {
				c.hangar[i] = hangar.ToggleFavorite(c.hangar[i])
			}
		}
		c.persistHangar()
		c.render()
	case "hangar-delete":
		kept := c.hangar[:0]
		for _, p := range c.hangar {
			if p.ID != c.hangarPick {
				kept = append(kept, p)
			}
		}
		c.hangar = kept
		c.hangarPick = ""
		c.hangarNotice = c.t("机型已从机库移除")
		c.persistHangar()
		c.render()
	case "hangar-qview":
		if idx, err := strconv.Atoi(c.dataset(node, "idx")); err == nil && idx >= 0 && idx < len(c.quarantine) {
			c.hangarJSON = c.quarantine[idx]
			c.setHTMLValue("#hangar-json", c.hangarJSON)
			c.hangarNotice = c.t("已把隔离原文放入文本框；导入前不会参与飞行")
			c.render()
		}
	case "hangar-qdrop":
		c.quarantine = []string{}
		c.hangarNotice = c.t("已丢弃隔离存档")
		c.persistHangar()
		c.render()
	case "hangar-qimport":
		raw := strings.TrimSpace(c.hangarJSON)
		if raw == "" {
			raw = strings.TrimSpace(c.value("#hangar-json"))
		}
		if raw == "" {
			c.hangarNotice = c.t("请先粘贴隔离存档内容")
			c.render()
			break
		}
		c.quarantine = append(c.quarantine, raw)
		c.hangarJSON = ""
		c.hangarNotice = c.t("已保留隔离存档（不会参与飞行）")
		c.persistHangar()
		c.render()
	case "hangar-save":
		c.hangarSave()
	case "hangar-load":
		c.hangarLoad()
	case "hangar-export":
		c.hangarExport()
	case "hangar-import":
		c.hangarImport()
	case "career-start":
		c.setStage("career")
		c.render()
	case "career-back":
		c.setStage("paper")
		c.render()
	case "career-play":
		c.startChallenge(c.dataset(node, "careerPlay"))
	case "archive-open":
		c.setStage("archive")
		c.render()
	case "archive-back":
		c.setStage("paper")
		c.render()
	case "comp-mode":
		c.setStage("comp-setup")
		c.render()
	case "comp-event":
		c.compEvent = competition.Event(c.dataset(node, "event"))
		c.render()
	case "comp-count":
		n, _ := strconv.Atoi(c.dataset(node, "count"))
		if n >= 1 && n <= 4 {
			c.compPlayers = n
			for len(c.compNames) < n {
				c.compNames = append(c.compNames, "")
			}
			c.compNames = c.compNames[:n]
		}
		c.render()
	case "comp-grade":
		c.compGrade = c.dataset(node, "grade")
		c.render()
	case "comp-reroll":
		c.compSeed++
		c.render()
	case "comp-start":
		c.startCompetition()
	case "comp-abort":
		c.abortCompetition()
	case "comp-next":
		c.nextTurn()
	case "comp-rematch":
		c.comp = nil
		c.setStage("comp-setup")
		c.render()
	case "finish-fold":
		// TS finish-fold parity (main.ts:1081): skipping the tutorial
		// completes every step (keeping committed edits), then the stage
		// hands off to the aim screen.
		if c.foldAnimating {
			break
		}
		if program, err := c.foldProgram(); err == nil {
			c.stopAutoFold()
			c.commitWorkshopFold(draft.Snapshot{Step: len(program)}, nil)
		}
		c.foldProgress, c.foldHint, c.dragStatus = 0, false, fold.DragIdle
		c.setStage("ready")
		c.render()
	case "fold-next":
		// TS #next parity (main.ts:1093): at completion the stage hands off
		// to the aim screen, otherwise one animated advance tick plays.
		if c.foldAnimating {
			break
		}
		program, err := c.foldProgram()
		if err != nil {
			c.notice = c.t("未知的参赛机型")
			c.render()
			break
		}
		if c.foldCursor(len(program)).Step >= len(program) {
			c.stopAutoFold()
			c.setStage("ready")
			c.render()
			break
		}
		c.advanceFold()
	case "next":
		c.setStage("flight")
		c.render()
	case "change":
		c.activeChallenge = ""
		c.setStage("paper")
		c.render()
	case "throw":
		c.throw()
	case "pause":
		c.paused = !c.paused
		c.pausedByVisibility = false
		c.render()
	case "cam-side", "cam-follow", "cam-top", "cam-pano":
		c.camMode = strings.TrimPrefix(id, "cam-")
		c.render()
	case "daily-start":
		c.startDaily()
	case "view3d-toggle":
		c.view3d = !c.view3d
		if c.view3d {
			c.ensureBridge3D()
		} else {
			c.disposeBridge3D()
		}
		c.syncView3dToggle()
		c.render()
	case "share":
		c.shareFlight()
	case "fold-back":
		// TS back parity (main.ts:1042): undo through the stack, otherwise
		// step the cursor back while pruning edits at/after the destination.
		if c.foldAnimating {
			break
		}
		previous := draft.UndoHistory(c.foldHistory)
		if len(c.foldHistory.UndoStack) > 0 {
			c.foldHistory = previous
		} else {
			c.foldHistory = previous
			c.foldHistory.Cursor = draft.SnapshotAt(c.foldHistory.Cursor, previous.Cursor, nil)
		}
		c.saveWorkshopProgress()
		c.stopAutoFold()
		c.foldProgress, c.foldHint, c.dragStatus = 0, false, fold.DragIdle
		c.render()
	case "fold-redo":
		if c.foldAnimating {
			break
		}
		c.foldHistory = draft.RedoHistory(c.foldHistory)
		c.saveWorkshopProgress()
		c.stopAutoFold()
		c.foldProgress, c.foldHint, c.dragStatus = 0, false, fold.DragIdle
		c.render()
	case "fold-hint":
		if c.foldAnimating {
			break
		}
		// TS hint parity (main.ts:1067): toggling the hint never stops the
		// loop; a pending tick still advances and resets the hint on commit.
		c.foldHint = !c.foldHint
		c.render()
	case "toggle-fold-mode":
		// TS toggle-fold-mode parity (main.ts:1015): stop the loop, flip the
		// mode, persist it, and drop transient interaction state.
		if c.foldAnimating {
			break
		}
		c.stopAutoFold()
		c.manualMode = !c.manualMode
		c.saveWorkshopProgress()
		c.foldProgress, c.dragStatus = 0, fold.DragIdle
		c.render()
	case "jump-step":
		// TS timeline parity (main.ts:1029): jumping replays to the step
		// boundary, keeping earlier edits and pruning later ones.
		if c.foldAnimating {
			break
		}
		program, err := c.foldProgram()
		if err != nil {
			break
		}
		target, err := strconv.Atoi(c.dataset(node, "jumpStep"))
		if err != nil {
			break
		}
		if target < 0 {
			target = 0
		}
		if target > len(program) {
			target = len(program)
		}
		c.commitWorkshopFold(draft.Snapshot{Step: target}, nil)
		c.stopAutoFold()
		c.foldProgress, c.foldHint, c.dragStatus = 0, false, fold.DragIdle
		c.render()
	case "resume-fold":
		c.resumeFold()
	case "continue-fold":
		c.gotoFold()
	case "fold-auto":
		// TS auto parity (main.ts:1073): toggle the loop. Stopping
		// mid-animation only flips the button back without disturbing the
		// running tick; the tick sees autoFold=false and does not reschedule.
		if c.foldAnimating && !c.autoFold {
			break
		}
		if program, err := c.foldProgram(); err != nil || c.foldCursor(len(program)).Step >= len(program) {
			break
		}
		c.autoFold = !c.autoFold
		c.clearAutoTimer()
		if c.autoFold {
			c.advanceFold()
		} else if !c.foldAnimating {
			c.render()
		} else {
			c.setText("#auto", c.t("自动演示"))
		}
	case "fold-workshop":
		// TS fold-workshop parity (main.ts:913): the workshop is the paper
		// stage, not the design stage. Leaving the stage stops the loop.
		c.stopAutoFold()
		c.setStage("paper")
		c.render()
	}
}

func (c *controller) render() {
	for _, item := range []struct {
		id   string
		show bool
	}{
		{"#workshop", c.stage == "paper"},
		{"#design", c.stage == "design"},
		{"#fold-stage", c.stage == "fold"},
		{"#ready", c.stage == "ready"},
		{"#flight", c.stage == "flight"},
		{"#comp-setup", c.stage == "comp-setup"},
		{"#standings", c.stage == "standings"},
		{"#career", c.stage == "career"},
		{"#archive", c.stage == "archive"},
		{"#canvas-wrap", c.stage == "design" || c.stage == "flight" || c.stage == "ready" || c.stage == "standings"},
		{"#hangar-panel", c.hangarOpen},
	} {
		c.visible(item.id, item.show)
	}
	c.setAttr("html", "lang", string(c.lang))
	title := c.t("从一张纸开始")
	switch c.stage {
	case "fold":
		title = c.t("开始折纸")
	case "ready", "flight":
		title = c.t("给它一次飞行")
	case "design":
		title = c.t("自由设计台")
	case "career":
		title = c.t("生涯模式")
	case "archive":
		title = c.t("🏆 纪录墙与成就")
	case "standings":
		title = c.t("正式比赛排行榜")
	case "comp-setup":
		title = c.t("正式比赛")
	}
	c.setText("#title", title)
	c.setText("#flight-title", c.t("给它一次飞行"))
	soundLabel := c.t("声音关闭")
	if c.sound.enabled() {
		soundLabel = c.t("声音开启")
	}
	c.setText("#sound-toggle", soundLabel)
	for _, node := range c.all("#sound-toggle") {
		c.setPressed(node, c.sound.enabled())
	}
	c.renderPaperResume()
	c.renderFoldStage()
	kindLabel := c.text("谷折", "Valley")
	if c.designKind == "mountain" {
		kindLabel = c.text("山折", "Mountain")
	}
	layerLabel := c.text("全部纸层", "All layers")
	if c.designLayer == "top" {
		layerLabel = c.text("仅顶层", "Top layer")
	}
	unfoldLabel := c.text("折后展翼：关", "Unfold wings: off")
	if c.designOpen {
		unfoldLabel = c.text("折后展翼：开", "Unfold wings: on")
	}
	snapLabel := c.text("折痕吸附：关", "Crease snapping: off")
	if c.designSnap {
		snapLabel = c.text("折痕吸附：开", "Crease snapping: on")
	}
	c.setText("#design-kind", kindLabel)
	c.setText("#design-layer", layerLabel)
	c.setText("#design-open", unfoldLabel)
	c.setText("#design-snap", snapLabel)
	favLabel := c.t("收藏")
	if sel := c.selectedHangar(); sel != nil && sel.Favorite {
		favLabel = c.t("取消收藏")
	}
	c.setText("#hangar-favorite", favLabel)
	c.setHTMLValue("#hangar-search", c.hangarSearch)
	c.setText("#hangar-msg", c.hangarNotice)
	c.setText("#design-msg", i18n.Translate(c.lang, "{count} 道折痕", i18n.Vars{"count": strconv.Itoa(len(c.design.Creases))}))
	c.setText("#design-error", c.designNotice)
	c.setText("#app-notice", c.notice)
	c.setText("#challenge-result", c.challengeResult)
	// Stage 5 deep-analysis panel (TS #aero-deep-panel parity); the fill
	// runs here and on the panel's toggle event, since a native details
	// toggle does not pass through Go handlers.
	c.fillDeepPanel()
	c.setText("#shared-result", c.sharedMessage())
	for _, node := range c.all(".shared-result") {
		if c.shared {
			node.Set("textContent", c.sharedMessage())
			node.Call("removeAttribute", "hidden")
		}
	}
	status := ""
	if c.stage == "flight" {
		// TS flightView locks parity: a slider the throw will override is
		// locked instead of silently ignored (official wind, career-fixed
		// angle/speed/wind/crosswind).
		ch, careerActive := career.ByID(c.activeChallenge)
		c.setDisabled("#angle", c.comp == nil && careerActive && ch.Angle != nil)
		c.setDisabled("#speed", c.comp == nil && careerActive && ch.Speed != nil)
		c.setDisabled("#wind", c.comp != nil || careerActive)
		c.setDisabled("#crosswind", careerActive)
		if c.daily != nil {
			// Frozen daily conditions: lock both wind sliders and show the
			// actual half-step values, not a rounded integer.
			c.setAttr("#wind", "step", "0.5")
			c.setAttr("#crosswind", "step", "0.5")
			c.setHTMLValue("#wind", formatDailyWind(c.daily.ch.Wind.Head))
			c.setHTMLValue("#crosswind", formatDailyWind(c.daily.ch.Wind.Cross))
			c.setDisabled("#wind", true)
			c.setDisabled("#crosswind", true)
		} else {
			c.setAttr("#wind", "step", "1")
			c.setAttr("#crosswind", "step", "1")
			c.setHTMLValue("#wind", fmt.Sprintf("%.0f", c.wind))
			c.setHTMLValue("#crosswind", fmt.Sprintf("%.0f", c.cross))
		}
		// TS trim-panel parity (main.ts:1459): the wing-tuning sliders show
		// in free flight only. Values sync from the tuning state (seeded by
		// links/hangar), so the panel never displays a stale zero.
		c.visible("#trim-panel", c.comp == nil && !careerActive)
		// The throw button locks when the turn is already recorded (E-6):
		// it mirrors the throw() refusal instead of inviting a dead click.
		c.setDisabled("#throw", c.comp != nil && c.compRecorded)
		c.setHTMLValue("#trim-left", strconv.FormatFloat(c.trim.DihedralLeft, 'f', 1, 64))
		c.setHTMLValue("#trim-right", strconv.FormatFloat(c.trim.DihedralRight, 'f', 1, 64))
		if c.done {
			status = c.t("试飞完成 · 调整参数，再挑战一次")
		} else if c.paused {
			status = c.t("暂停")
		} else {
			status = c.t("准备起飞 · 拖动蓄力或调整滑块，查看虚线预演")
		}
	}
	c.setText(".flight-status", status)
	c.setText("#daily-info", c.dailyInfoText())
	c.setText("#throw", c.throwLabel())
	c.setText("#pause-flight", c.t("暂停"))
	if c.paused {
		c.setText("#pause-flight", c.t("继续飞行"))
	}
	values := []string{"0.0 m", "0.0 s", "0.0 m"}
	if c.done {
		values = []string{
			fmt.Sprintf("%.1f m", c.flight.Distance),
			fmt.Sprintf("%.1f s", c.flight.Duration),
			fmt.Sprintf("%.1f m", c.flight.Height),
		}
	}
	for i, node := range c.all(".results div") {
		if i < len(values) {
			node.Set("textContent", values[i])
		}
	}
	for _, node := range c.all("[data-weight]") {
		c.setPressed(node, c.dataset(node, "weight") == strconv.Itoa(c.gsm))
	}
	for _, node := range c.all("[data-plane]") {
		c.setPressed(node, c.dataset(node, "plane") == c.plane)
	}
	for _, node := range c.all("[data-paper]") {
		c.setPressed(node, c.dataset(node, "paper") == c.paper)
	}
	for _, node := range c.all("[data-act='comp-event']") {
		c.setPressed(node, c.dataset(node, "event") == string(c.compEvent))
	}
	for _, node := range c.all("[data-act='comp-count']") {
		c.setPressed(node, c.dataset(node, "count") == strconv.Itoa(c.compPlayers))
	}
	for _, node := range c.all("[data-act='comp-grade']") {
		c.setPressed(node, c.dataset(node, "grade") == c.compGrade)
	}
	c.renderComp()
	c.renderLists()
	c.bridge.Publish("__foldflyApp", map[string]any{
		"stage": c.stage, "plane": c.plane, "gsm": c.gsm, "language": string(c.lang),
		"paper": c.paper, "grade": c.grade, "designCreases": len(c.design.Creases),
		"distance": c.flight.Distance, "duration": c.flight.Duration, "done": c.done,
		"paused": c.paused, "challenge": c.activeChallenge, "celebrate": c.celebrate,
		"competitionRecords": len(c.flightRecords()),
		"competitionStatus":  c.competitionStatus(),
		"achievements":       unlockedAchievements(c.achievements),
	})
	c.draw()
}

func (c *controller) setPressed(node js.Value, on bool) {
	safe(func() js.Value {
		if on {
			node.Call("setAttribute", "aria-pressed", "true")
		} else {
			node.Call("setAttribute", "aria-pressed", "false")
		}
		return js.Undefined()
	})
}

func (c *controller) flightRecords() []competition.ThrowRecord {
	if c.comp == nil {
		return nil
	}
	return c.comp.Records
}

func (c *controller) competitionStatus() string {
	if c.comp == nil {
		return ""
	}
	return string(c.comp.Status)
}

func unlockedAchievements(m map[string]bool) int {
	n := 0
	for _, v := range m {
		if v {
			n++
		}
	}
	return n
}

// renderPaperResume mirrors the TS paper-stage draft block (workshop.ts):
// a comparable saved draft offers #resume-fold plus the progress note, and
// both start buttons switch to "start fresh" labels.
func (c *controller) renderPaperResume() {
	if c.stage != "paper" {
		return
	}
	show, steps, total := false, 0, 0
	var planeID string
	if d := c.savedDraft; d != nil {
		if program, err := fold.LoadPlaneSteps(d.Plane); err == nil {
			show, planeID = true, d.Plane
			steps = d.History.Cursor.Step
			if steps < 0 {
				steps = 0
			}
			if steps > len(program) {
				steps = len(program)
			}
			total = len(program)
		}
	}
	c.visible("#resume-fold", show)
	c.visible("#draft-note", show)
	startLabel := c.t("开始折纸") + " →"
	if !show {
		c.setText("#start", startLabel)
		c.setText("#continue-fold", startLabel)
		c.setAttr("#start", "class", "primary")
		return
	}
	// A saved draft takes the primary call-to-action (TS workshop parity).
	c.removeAttr("#start", "class")
	c.setText("#resume-fold", c.t("继续上次折纸")+" →")
	c.setText("#draft-note", i18n.Translate(c.lang, "{name} · 已完成 {step} / {total} 步 · 本机保留一份进度", i18n.Vars{
		"name": c.planeName(planeID), "step": strconv.Itoa(steps), "total": strconv.Itoa(total),
	}))
	freshLabel := c.t("开始新折") + " →"
	c.setText("#start", freshLabel)
	c.setText("#continue-fold", freshLabel)
}

// renderFoldStage mirrors the TS fold-stage shell (main.ts:879-893): the
// step heading with side badge, timeline pills, legend, mode toggle and the
// action row. It owns every fold-stage label, so mount() leaves them empty.
func (c *controller) renderFoldStage() {
	if c.stage != "fold" {
		return
	}
	program, err := c.foldProgram()
	if err != nil {
		return
	}
	n := len(program)
	cursor := c.foldCursor(n)
	step := cursor.Step
	c.setText("#fold-plane", c.planeName(c.plane))
	if step >= n {
		c.setText("#fold-heading", c.t("折好了，准备试飞"))
		c.setText("#fold-sub", c.t("轻轻压平折痕，让机翼保持对称；画布已标出重心 CG、气动焦点 AC 与龙骨剖面。"))
	} else {
		head := i18n.Translate(c.lang, "第 {step} 步", i18n.Vars{"step": strconv.Itoa(step + 1)})
		if title := program[step].Title; title != "" {
			head += " · " + c.t(title)
		}
		if target, err := fold.ResolveInteractiveTarget(c.sheet(), program, cursor); err == nil && target != nil && target.SubOpCount > 1 {
			head += " · " + i18n.Translate(c.lang, "第 {current}/{total} 侧", i18n.Vars{
				"current": strconv.Itoa(cursor.SubOp + 1), "total": strconv.Itoa(target.SubOpCount),
			})
		}
		c.setText("#fold-heading", head)
		c.setText("#fold-sub", c.t(program[step].Description))
	}
	c.setText("#fold-count", i18n.Translate(c.lang, "{step} / {total} 步", i18n.Vars{
		"step": strconv.Itoa(step), "total": strconv.Itoa(n),
	}))
	var pills strings.Builder
	for idx := 0; idx <= n; idx++ {
		label := strconv.Itoa(idx)
		if idx == 0 {
			label = c.t("展开")
		} else if idx == n {
			label = c.t("完成")
		}
		cls, aria, dis := "step-pill mono", "", ""
		if idx == step {
			cls += " selected"
			aria = ` aria-current="step"`
		}
		if c.foldAnimating {
			dis = " disabled"
		}
		pills.WriteString(`<button type="button" class="` + cls + `" data-act="jump-step" data-jump-step="` + strconv.Itoa(idx) + `"` + aria + dis + `>` + ui.EscapeHTML(label) + `</button>`)
	}
	c.setHTML("#fold-timeline", pills.String())
	legend := `<span><i class="legend-valley" aria-hidden="true"></i>` + ui.EscapeHTML(c.t("谷折")) + `</span>` +
		`<span><i class="legend-mountain" aria-hidden="true"></i>` + ui.EscapeHTML(c.t("山折")) + `</span>`
	if step >= n {
		legend += `<span>` + ui.EscapeHTML(c.t("⊕ 重心 CG · ◎ 焦点 AC")) + `</span>`
	} else {
		legend += `<span>` + ui.EscapeHTML(c.t("◎ 金圈吸附目标")) + `</span>`
	}
	c.setHTML("#fold-legend", legend)
	modeLabel := c.t("手动折纸")
	if !c.manualMode {
		modeLabel = c.t("自动教学")
	}
	c.setText("#toggle-fold-mode", modeLabel)
	for _, node := range c.all("#toggle-fold-mode") {
		c.setPressed(node, c.manualMode)
	}
	for _, node := range c.all("#fold-hint") {
		c.setPressed(node, c.foldHint)
	}
	canUndo := len(c.foldHistory.UndoStack) > 0 || step > 0 || cursor.SubOp > 0
	c.setDisabled("#back", !canUndo || c.foldAnimating)
	c.setDisabled("#redo", len(c.foldHistory.RedoStack) == 0 || c.foldAnimating)
	c.visible("#fold-hint", step < n)
	c.setDisabled("#fold-hint", c.foldAnimating)
	autoLabel := c.t("自动演示")
	if c.autoFold {
		autoLabel = c.t("停止演示")
	}
	c.setText("#auto", autoLabel)
	// TS auto-button parity (main.ts:892): the loop keeps its own button
	// live mid-animation so the run can be stopped; anything else locks it.
	c.setDisabled("#auto", step >= n || (c.foldAnimating && !c.autoFold))
	c.visible("#finish-fold", step < n)
	c.setDisabled("#finish-fold", c.foldAnimating)
	c.setDisabled("#fold-workshop", c.foldAnimating)
	nextLabel := c.t("完成这一步 →")
	if step >= n {
		nextLabel = c.t("前往试飞 →")
	}
	c.setText("#fold-next", nextLabel)
	c.setDisabled("#fold-next", c.foldAnimating)
	pct := fmt.Sprintf("%.0f", c.foldProgress*100)
	c.setHTMLValue("#fold-preview", pct)
	c.setText("#fold-preview-value", pct+"%")
	c.setAttr("#fold-preview", "aria-valuetext", pct+"%")
	c.setDisabled("#fold-preview", c.autoFold || c.foldAnimating)
	if c.workshopDraftSaved {
		c.visible("#workshop-notice", false)
	} else {
		c.setText("#workshop-notice", c.t("浏览器无法保存折纸进度。"))
		c.visible("#workshop-notice", true)
	}
	c.syncFoldCanvasClass()
}

func (c *controller) renderLists() {
	if c.stage == "career" {
		c.renderCareer()
	}
	if c.stage == "archive" {
		c.renderArchive()
	}
	if c.stage == "standings" {
		c.renderStandings()
	}
	if c.stage == "comp-setup" {
		c.renderCompSetup()
	}
	if c.hangarOpen {
		c.renderHangar()
	}
}

func (c *controller) renderComp() {
	if c.comp == nil {
		c.visible("#comp-next-turn", false)
		c.visible("#comp-review-next", false)
		c.visible("#comp-abort", false)
		if ch, ok := career.ByID(c.activeChallenge); ok {
			c.visible(".comp-banner", true)
			c.setText(".comp-banner", c.t(ch.Title))
		} else {
			c.visible(".comp-banner", false)
		}
		return
	}
	turn := competition.CurrentTurn(*c.comp)
	c.visible(".comp-banner", true)
	// TS C-03 "reviewing" parity: after a record is committed and before the
	// next turn starts, the banner shows the recorded throw's snapshot (round,
	// player, wind) — the trajectory on screen — not the already-advanced turn.
	if rec, ok := competition.LastRecord(c.comp); ok && c.compRecorded && turn != nil {
		name := rec.PlayerID
		for _, p := range c.comp.Players {
			if p.ID == rec.PlayerID {
				name = p.Name
				break
			}
		}
		c.setText(".comp-banner", c.text(fmt.Sprintf("第 %d 轮 · %s · 侧风 %+.1f", rec.Round, name, rec.Launch.Crosswind),
			fmt.Sprintf("Round %d · %s · crosswind %+.1f", rec.Round, name, rec.Launch.Crosswind)))
	} else if turn != nil {
		c.setText(".comp-banner", c.text(fmt.Sprintf("第 %d 轮 · %s · 侧风 %+.1f", turn.Round, turn.Player.Name, turn.Crosswind),
			fmt.Sprintf("Round %d · %s · crosswind %+.1f", turn.Round, turn.Player.Name, turn.Crosswind)))
	} else {
		c.setText(".comp-banner", c.text("本场比赛投掷结束", "All throws finished"))
	}
	showNext := len(c.comp.Records) > 0 &&
		(c.comp.Status == competition.StatusInProgress || c.comp.Status == competition.StatusFinished)
	c.visible("#comp-next-turn", showNext)
	c.visible("#comp-review-next", showNext)
	c.visible("#comp-abort", c.comp.Status == competition.StatusInProgress)
	if showNext {
		c.setText("#comp-next-turn", c.t("下一位选手 →"))
		c.setText("#comp-review-next", c.t("下一位选手 / 下一投 →"))
	}
}

func (c *controller) renderCareer() {
	var b strings.Builder
	done, total := career.Progress(c.careerState)
	c.setText("#career-progress", i18n.Translate(c.lang, "生涯进度 {done}/{total} 关", i18n.Vars{
		"done": strconv.Itoa(done), "total": strconv.Itoa(total),
	}))
	for _, ch := range career.CareerChallenges {
		entry, ok := c.careerState.Completed[ch.ID]
		classes := "career-card"
		if ok {
			classes += " done"
		}
		if !career.IsUnlocked(c.careerState, ch.ID) {
			classes += " locked"
		}
		b.WriteString(`<article class="` + classes + `"><h3>` + ui.EscapeHTML(c.t(ch.Title)) + `</h3>`)
		b.WriteString(`<p>` + ui.EscapeHTML(c.t(ch.Description)) + `</p>`)
		if ok {
			b.WriteString(`<span class="mono">` + ui.EscapeHTML(fmt.Sprintf("%.2f", entry.Score)) + `</span>`)
		}
		if career.IsUnlocked(c.careerState, ch.ID) {
			b.WriteString(`<button data-act="career-play" data-career-play="` + ui.EscapeAttr(ch.ID) + `">` + ui.EscapeHTML(c.t("开始挑战 →")) + `</button>`)
		}
		b.WriteString(`</article>`)
	}
	c.setHTML(".career-grid", b.String())
}

func (c *controller) renderArchive() {
	c.setText("#achievement-count", i18n.Translate(c.lang, "{count}/{total} 成就", i18n.Vars{
		"count": strconv.Itoa(len(c.achievements)), "total": strconv.Itoa(len(achievements.Achievements)),
	}))
	var records strings.Builder
	for _, key := range []string{"distanceSuzanneMilestone", "distanceMach5Milestone", "durationSkyKing", "durationZeroFighter"} {
		r := milestones[key]
		records.WriteString(`<article><span>` + ui.EscapeHTML(c.t(r.title)) + `</span><strong class="mono">` + ui.EscapeHTML(r.value) + ` ` + ui.EscapeHTML(r.unit) + `</strong></article>`)
	}
	for _, key := range []string{"distance", "duration"} {
		if f, ok := c.ghosts[key]; ok {
			v := f.Distance
			unit := "m"
			if key == "duration" {
				v, unit = f.Duration, "s"
			}
			records.WriteString(`<article><span>` + ui.EscapeHTML(c.t("自由挑战纪录")) + `</span><strong class="mono">` + fmt.Sprintf("%.2f %s", v, unit) + `</strong></article>`)
		}
	}
	c.setHTML(".records-wall", records.String())
	var list strings.Builder
	for _, a := range achievements.Achievements {
		cls := "achievement"
		if c.achievements[a.ID] {
			cls += " unlocked"
		}
		list.WriteString(`<article class="` + cls + `"><strong>` + ui.EscapeHTML(c.meta(a.Title, a.ID)) + `</strong><p>` + ui.EscapeHTML(c.meta(a.Description, a.ID)) + `</p></article>`)
	}
	c.setHTML(".achievement-list", list.String())
}

type milestone struct {
	title string
	value string
	unit  string
}

var milestones = map[string]milestone{
	"distanceSuzanneMilestone": {"Suzanne · 2012", "69.14", "m"},
	"distanceMach5Milestone":   {"Mach 5 · 2022", "88.31", "m"},
	"durationSkyKing":          {"Sky King · 2009", "27.9", "s"},
	"durationZeroFighter":      {"Zero Fighter · 2010", "29.2", "s"},
}
