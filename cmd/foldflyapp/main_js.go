//go:build js && wasm

package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"syscall/js"

	"foldfly/internal/aero"
	"foldfly/internal/fold"
	"foldfly/internal/i18n"
	"foldfly/internal/model"
	"foldfly/internal/paperdata"
	foldjs "foldfly/internal/platform/js"
	"foldfly/internal/render2d"
	"foldfly/internal/ui"
)

type controller struct {
	bridge        *foldjs.Bridge
	lang          i18n.Language
	plane         string
	gsm           int
	stage         string
	step          int
	state         fold.FoldState
	flight        aero.Flight
	angle         float64
	speed         float64
	wind          float64
	cross         float64
	paused        bool
	done          bool
	shared        bool
	raf           js.Func
	last          float64
	flightElapsed float64
	rate          float64
}

func main() {
	c := &controller{lang: i18n.ZH, plane: "dart", gsm: 80, stage: "paper", angle: 20, speed: 12, rate: 1}
	c.bridge = foldjs.New()
	c.restore()
	c.mount()
	c.bind()
	c.render()
	c.startLoop()
	<-make(chan struct{})
}

func (c *controller) t(key string) string { return i18n.T(c.lang, key) }

func (c *controller) restore() {
	if saved, ok := c.bridgeStorageGet("foldfly-lang"); ok && saved == "en" {
		c.lang = i18n.EN
	}
	if saved, ok := c.bridgeStorageGet("foldfly-g11-config"); ok {
		var cfg struct {
			Plane string  `json:"plane"`
			GSM   int     `json:"gsm"`
			Angle float64 `json:"angle"`
			Speed float64 `json:"speed"`
			Wind  float64 `json:"wind"`
			Cross float64 `json:"crosswind"`
		}
		if json.Unmarshal([]byte(saved), &cfg) == nil {
			if cfg.Plane != "" {
				c.plane = cfg.Plane
			}
			if cfg.GSM > 0 {
				c.gsm = cfg.GSM
			}
			c.angle, c.speed, c.wind, c.cross = cfg.Angle, cfg.Speed, cfg.Wind, cfg.Cross
		}
	}
	if rate := js.Global().Get("sessionStorage").Call("getItem", "fly-rate"); rate.Type() == js.TypeString {
		if v, err := strconv.ParseFloat(rate.String(), 64); err == nil && v >= 1 && v <= 50 {
			c.rate = v
		}
	}
	hash := js.Global().Get("location").Get("hash").String()
	if strings.HasPrefix(hash, "#flight=") {
		decoded, err := url.QueryUnescape(strings.TrimPrefix(hash, "#flight="))
		if err == nil {
			var s struct {
				Plane     string  `json:"plane"`
				GSM       int     `json:"gsm"`
				Angle     float64 `json:"angle"`
				Speed     float64 `json:"speed"`
				Wind      float64 `json:"wind"`
				Crosswind float64 `json:"crosswind"`
			}
			if json.Unmarshal([]byte(decoded), &s) == nil {
				c.plane, c.gsm, c.angle, c.speed, c.wind, c.cross = s.Plane, s.GSM, s.Angle, s.Speed, s.Wind, s.Crosswind
				c.shared = true
				c.stage = "ready"
			}
		}
	}
}

func (c *controller) bridgeStorageGet(key string) (string, bool) {
	v := js.Global().Get("localStorage").Call("getItem", key)
	if v.Type() == js.TypeString {
		return v.String(), true
	}
	return "", false
}

func (c *controller) mount() {
	var b strings.Builder
	b.WriteString(`<section id="workshop"><h2 id="title">` + ui.EscapeHTML(c.t("从一张纸开始")) + `</h2><div class="config">`)
	b.WriteString(`<div id="weights">`)
	for _, w := range paperdata.Weights {
		b.WriteString(`<button data-weight="` + strconv.Itoa(w) + `">` + strconv.Itoa(w) + ` gsm</button>`)
	}
	b.WriteString(`</div><div id="planes">`)
	for _, id := range []string{"dart", "suzanne", "mach5", "skyking", "nakamura", "zerofighter", "blackburn"} {
		b.WriteString(`<button data-plane="` + ui.EscapeAttr(id) + `">` + ui.EscapeHTML(id) + `</button>`)
	}
	b.WriteString(`</div><button id="start">` + ui.EscapeHTML(c.t("开始折纸")+" →") + `</button><button id="lang">EN</button></div><p id="shared-result" class="shared-result" hidden></p></section>`)
	b.WriteString(`<section id="fold" hidden><h2>` + ui.EscapeHTML(c.t("开始折纸")) + `</h2><button id="finish-fold">` + ui.EscapeHTML(c.t("上场投掷")) + `</button></section>`)
	b.WriteString(`<section id="ready" hidden><h2>` + ui.EscapeHTML(c.t("给它一次飞行")) + `</h2><button id="next">` + ui.EscapeHTML(c.t("投掷纸飞机 →")) + `</button><p class="shared-result" hidden></p></section>`)
	b.WriteString(`<section id="flight" hidden><h2 id="flight-title">` + ui.EscapeHTML(c.t("给它一次飞行")) + `</h2><div class="controls">`)
	b.WriteString(`<label>` + ui.EscapeHTML(c.t("投掷角度")) + ` <input id="angle" type="range" min="0" max="75" value="` + strconv.Itoa(int(c.angle)) + `"></label>`)
	b.WriteString(`<label>` + ui.EscapeHTML(c.t("投掷力度")) + ` <input id="speed" type="range" min="6" max="28" value="` + strconv.Itoa(int(c.speed)) + `"></label>`)
	b.WriteString(`<label>` + ui.EscapeHTML(c.t("风")) + ` <input id="wind" type="range" min="-4" max="4" value="` + strconv.Itoa(int(c.wind)) + `"></label>`)
	b.WriteString(`<label>` + ui.EscapeHTML(c.t("侧风（右为正）")) + ` <input id="crosswind" type="range" min="-4" max="4" value="` + strconv.Itoa(int(c.cross)) + `"></label>`)
	b.WriteString(`</div><div class="actions"><button id="throw">` + ui.EscapeHTML(c.t("投掷纸飞机 →")) + `</button><button id="pause-flight">` + ui.EscapeHTML(c.t("暂停")) + `</button><button id="share">` + ui.EscapeHTML(c.t("分享这次配置")) + `</button></div>`)
	b.WriteString(`<p class="flight-status"></p><div class="results"><div></div><div></div><div></div></div><p class="shared-result" hidden></p></section>`)
	c.bridge.SetHTML("app", b.String())
}

func (c *controller) all(selector string) []js.Value {
	list := c.bridge.Document().Call("querySelectorAll", selector)
	out := make([]js.Value, list.Length())
	for i := range out {
		out[i] = list.Index(i)
	}
	return out
}

func (c *controller) bind() {
	for _, node := range c.all("[data-weight]") {
		c.bridge.Listen(node, "click", func(_ js.Value) {
			c.gsm, _ = strconv.Atoi(node.Get("dataset").Get("weight").String())
			c.save()
			c.render()
		})
	}
	for _, node := range c.all("[data-plane]") {
		c.bridge.Listen(node, "click", func(_ js.Value) {
			c.plane = node.Get("dataset").Get("plane").String()
			c.save()
			c.render()
		})
	}
	c.bridge.On("start", "click", func(_ js.Value) { c.gotoFold() })
	c.bridge.On("finish-fold", "click", func(_ js.Value) {
		c.stage = "ready"
		c.render()
	})
	c.bridge.On("next", "click", func(_ js.Value) {
		c.stage = "flight"
		c.render()
	})
	c.bridge.On("throw", "click", func(_ js.Value) { c.launch() })
	c.bridge.On("pause-flight", "click", func(_ js.Value) {
		c.paused = !c.paused
		c.render()
	})
	c.bridge.On("share", "click", func(_ js.Value) { c.share() })
	c.bridge.On("lang", "click", func(_ js.Value) {
		if c.lang == i18n.ZH {
			c.lang = i18n.EN
		} else {
			c.lang = i18n.ZH
		}
		c.bridge.StorageSet("foldfly-lang", string(c.lang))
		c.mount()
		c.bind()
		c.render()
	})
	for _, id := range []string{"angle", "speed", "wind", "crosswind"} {
		name := id
		c.bridge.On(name, "input", func(_ js.Value) {
			v, _ := strconv.ParseFloat(c.bridge.Value(name), 64)
			switch name {
			case "angle":
				c.angle = v
			case "speed":
				c.speed = v
			case "wind":
				c.wind = v
			case "crosswind":
				c.cross = v
			}
			c.save()
		})
	}
}

func (c *controller) save() {
	data, _ := json.Marshal(map[string]any{
		"plane": c.plane, "gsm": c.gsm, "angle": c.angle, "speed": c.speed, "wind": c.wind, "crosswind": c.cross,
	})
	c.bridge.StorageSet("foldfly-g11-config", string(data))
}

func (c *controller) gotoFold() {
	programs, err := fold.AllPlaneSteps()
	if err != nil || len(programs[c.plane]) == 0 {
		return
	}
	paper := paperdata.Papers[0]
	c.state, err = fold.Replay(fold.Sheet{Width: paper.Width, Height: paper.Height}, len(programs[c.plane]), programs[c.plane])
	if err != nil {
		return
	}
	c.step = len(programs[c.plane])
	c.stage = "fold"
	c.render()
}

func (c *controller) launch() {
	programs, err := fold.AllPlaneSteps()
	if err != nil || len(programs[c.plane]) == 0 {
		return
	}
	paper := paperdata.Papers[0]
	state, err := fold.Replay(fold.Sheet{Width: paper.Width, Height: paper.Height}, len(programs[c.plane]), programs[c.plane])
	if err != nil {
		return
	}
	a, err := aero.Extract(state, float64(c.gsm))
	if err != nil {
		return
	}
	c.flight, err = aero.Simulate(a, model.Throw{Angle: c.angle, Speed: c.speed, Wind: c.wind})
	if err != nil {
		return
	}
	c.stage = "flight"
	c.done = false
	c.paused = false
	c.flightElapsed = 0
	c.last = 0
	c.render()
}

func (c *controller) share() {
	index, err := fold.LoadPlaneIndex()
	if err != nil {
		return
	}
	signature := ""
	for _, p := range index.Planes {
		if p.ID == c.plane {
			signature = p.ProgramSignature
		}
	}
	data, _ := json.Marshal(struct {
		Version           int     `json:"version"`
		Plane             string  `json:"plane"`
		Paper             string  `json:"paper"`
		GSM               int     `json:"gsm"`
		Angle             float64 `json:"angle"`
		Speed             float64 `json:"speed"`
		Wind              float64 `json:"wind"`
		Crosswind         float64 `json:"crosswind"`
		Step              int     `json:"step"`
		FoldSignature     string  `json:"foldSignature"`
		FoldEngineVersion int     `json:"foldEngineVersion"`
		ModelVersion      int     `json:"modelVersion"`
	}{1, c.plane, "a4", c.gsm, c.angle, c.speed, c.wind, c.cross, c.step, signature,
		fold.FOLD_ENGINE_VERSION, aero.FLIGHT_MODEL_VERSION})
	encoded := js.Global().Get("encodeURIComponent").Call("call", nil, string(data)).String()
	js.Global().Get("location").Set("hash", "#flight="+encoded)
	c.render()
}

func (c *controller) visible(id string, show bool) {
	if show {
		c.bridge.RemoveAttribute(id, "hidden")
	} else {
		c.bridge.SetAttribute(id, "hidden", "")
	}
}

func (c *controller) render() {
	c.visible("workshop", c.stage == "paper")
	c.visible("fold", c.stage == "fold")
	c.visible("ready", c.stage == "ready")
	c.visible("flight", c.stage == "flight")
	title := c.t("从一张纸开始")
	if c.stage == "ready" || c.stage == "flight" {
		title = c.t("给它一次飞行")
	} else if c.stage == "fold" {
		title = c.t("开始折纸")
	}
	c.bridge.SetText("title", title)
	c.bridge.SetText("flight-title", c.t("给它一次飞行"))
	status := ""
	if c.stage == "flight" {
		if c.done {
			status = c.t("试飞完成 · 调整参数，再挑战一次")
		} else if c.paused {
			status = c.t("暂停")
		}
	}
	sel := c.bridge.Document().Call("querySelector", ".flight-status")
	sel.Set("textContent", status)
	results := c.all(".results div")
	values := []string{"0.0 m", "0.0 s", "0.0 m"}
	if c.done {
		values = []string{
			fmt.Sprintf("%.1f m", c.flight.Distance),
			fmt.Sprintf("%.1f s", c.flight.Duration),
			fmt.Sprintf("%.1f m", c.flight.Height),
		}
	}
	for i, node := range results {
		if i < len(values) {
			node.Set("textContent", values[i])
		}
	}
	if c.shared {
		for _, node := range c.all(".shared-result") {
			node.Set("textContent", "当前模型可复现")
			node.Call("removeAttribute", "hidden")
		}
	}
	for _, node := range c.all("[data-weight]") {
		if node.Get("dataset").Get("weight").String() == strconv.Itoa(c.gsm) {
			node.Call("setAttribute", "aria-pressed", "true")
		} else {
			node.Call("setAttribute", "aria-pressed", "false")
		}
	}
	for _, node := range c.all("[data-plane]") {
		if node.Get("dataset").Get("plane").String() == c.plane {
			node.Call("setAttribute", "aria-pressed", "true")
		} else {
			node.Call("setAttribute", "aria-pressed", "false")
		}
	}
	c.bridge.SetText("pause-flight", c.t("继续飞行"))
	if !c.paused {
		c.bridge.SetText("pause-flight", c.t("暂停"))
	}
	c.bridge.Publish("__foldflyApp", map[string]any{
		"stage": c.stage, "plane": c.plane, "gsm": c.gsm, "language": string(c.lang),
		"distance": c.flight.Distance, "duration": c.flight.Duration, "done": c.done, "paused": c.paused,
	})
	c.draw()
}

func elapsedOf(flight aero.Flight, elapsed float64) (aero.Flight, bool) {
	limited := aero.Flight{Samples: []model.Sample{}, Landed: false, Distance: 0, Duration: elapsed, Height: 0}
	for _, s := range flight.Samples {
		if s.T > elapsed {
			break
		}
		limited.Samples = append(limited.Samples, s)
	}
	if elapsed >= flight.Duration {
		limited.Landed = flight.Landed
		limited.Distance = flight.Distance
		limited.Height = flight.Height
		return limited, true
	}
	if len(limited.Samples) > 0 {
		last := limited.Samples[len(limited.Samples)-1]
		limited.Distance, limited.Height = last.X, last.Y
	}
	return limited, false
}

func (c *controller) draw() {
	if c.stage == "fold" && len(c.state.Layers) > 0 {
		layers := []render2d.FoldLayer{}
		for _, p := range c.state.Layers {
			pts := make([]render2d.Point, 0, len(p))
			for _, v := range p {
				pts = append(pts, render2d.Point{X: v.X, Y: v.Y})
			}
			layers = append(layers, render2d.FoldLayer{Points: pts})
		}
		paper := paperdata.Papers[0]
		stream, err := render2d.BuildFoldCommands(render2d.FoldInput{
			Sheet: render2d.Sheet{Width: paper.Width, Height: paper.Height}, Layers: layers,
			Step: c.step, Total: c.step, Progress: 1,
		})
		if err == nil {
			_ = c.bridge.RenderCommands(stream.Commands())
		}
		return
	}
	if c.stage != "flight" {
		c.bridge.DrawFrame(0)
		return
	}
	elapsed := c.flightElapsed
	if c.done {
		elapsed = c.flight.Duration
	}
	path, finished := elapsedOf(c.flight, elapsed)
	samples := make([]render2d.FlightSample, 0, len(path.Samples))
	for _, s := range path.Samples {
		samples = append(samples, render2d.FlightSample{T: s.T, X: s.X, Y: s.Y, Z: s.Z, Psi: s.Psi, Pitch: s.Pitch})
	}
	actual := &render2d.FlightPath{Samples: samples, Landed: finished, Distance: path.Distance}
	stream, err := render2d.BuildFlightCommands(render2d.FlightInput{
		Preview: render2d.FlightPath{}, Actual: actual, Elapsed: elapsed,
		Launch: &render2d.Launch{Speed: c.speed, Wind: c.wind, Crosswind: c.cross, Angle: c.angle},
		Lang:   c.lang,
	})
	if err == nil {
		_ = c.bridge.RenderCommands(stream.Commands())
	}
}

func (c *controller) startLoop() {
	c.raf = js.FuncOf(func(this js.Value, args []js.Value) any {
		if len(args) > 0 {
			c.tick(args[0].Float())
		}
		js.Global().Call("requestAnimationFrame", c.raf)
		return nil
	})
	js.Global().Call("requestAnimationFrame", c.raf)
}

func (c *controller) tick(now float64) {
	if c.stage != "flight" || c.done || c.paused || c.flight.Duration <= 0 {
		return
	}
	if c.last == 0 {
		c.last = now
	}
	c.flightElapsed += ((now - c.last) / 1000) * c.rate
	c.last = now
	if !math.IsNaN(c.flightElapsed) && c.flightElapsed >= c.flight.Duration {
		c.done = true
		c.render()
	} else {
		c.draw()
	}
}
