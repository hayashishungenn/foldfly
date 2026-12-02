//go:build js && wasm

// Package js is the only library package allowed to touch syscall/js.
package js

import (
	"encoding/json"
	"errors"
	"fmt"
	"syscall/js"

	"foldfly/internal/render2d"
	"foldfly/internal/theme"
	"foldfly/internal/ui"
)

type Bridge struct {
	global   js.Value
	document js.Value
	canvas   js.Value
	ctx      js.Value
	storage  js.Value
	webgl    bool
	funcs    []js.Func
}

func New() *Bridge {
	global := js.Global()
	doc := global.Get("document")
	canvas := doc.Call("getElementById", "frame")
	ctx := canvas.Call("getContext", "2d")
	storage := global.Get("localStorage")
	webgl := false
	for _, name := range []string{"webgl2", "webgl", "experimental-webgl"} {
		probe := doc.Call("createElement", "canvas").Call("getContext", name)
		if probe.Truthy() {
			webgl = true
			break
		}
	}
	return &Bridge{global: global, document: doc, canvas: canvas, ctx: ctx, storage: storage, webgl: webgl}
}

func (b *Bridge) WebGLSupported() bool { return b.webgl }

// DrawFrame is the G2 smoke-test pattern; the real app uses RenderCommands.
func (b *Bridge) DrawFrame(t float64) {
	w := b.canvas.Get("width").Float()
	h := b.canvas.Get("height").Float()
	b.ctx.Set("fillStyle", theme.Paper)
	b.ctx.Call("fillRect", 0, 0, w, h)
	b.ctx.Set("strokeStyle", theme.GridLine)
	b.ctx.Set("lineWidth", 1)
	for x := 0.0; x < w; x += 40 {
		b.ctx.Call("beginPath")
		b.ctx.Call("moveTo", x, 0)
		b.ctx.Call("lineTo", x, h)
		b.ctx.Call("stroke")
	}
	for y := 0.0; y < h; y += 40 {
		b.ctx.Call("beginPath")
		b.ctx.Call("moveTo", 0, y)
		b.ctx.Call("lineTo", w, y)
		b.ctx.Call("stroke")
	}
	b.ctx.Set("fillStyle", theme.Ink)
	b.ctx.Call("fillRect", 24, 24, 120, 8)
	b.ctx.Set("fillStyle", theme.MarkRed)
	b.ctx.Call("fillRect", 24, 44, 48, 4)
}

func jsNumber(v js.Value) float64 {
	if v.Type() == js.TypeNumber {
		return v.Float()
	}
	return 0
}

func jsString(v js.Value) string {
	if v.Type() == js.TypeString {
		return v.String()
	}
	return ""
}

func jsDash(v js.Value) []any {
	if v.Type() != js.TypeObject || v.Length() == 0 {
		return nil
	}
	out := make([]any, v.Length())
	for i := range out {
		out[i] = jsNumber(v.Index(i))
	}
	return out
}

func jsPoints(v js.Value) []render2d.Point {
	if v.Type() != js.TypeObject {
		return nil
	}
	out := make([]render2d.Point, 0, v.Length())
	for i := 0; i < v.Length(); i++ {
		p := v.Index(i)
		out = append(out, render2d.Point{X: jsNumber(p.Get("x")), Y: jsNumber(p.Get("y"))})
	}
	return out
}

func fontCSS(name string, size float64) string {
	if name == render2d.FontMono {
		return ui.MonoFont(int(size))
	}
	return ui.HandFont(int(size))
}

func (b *Bridge) path(points []render2d.Point, close bool) {
	if len(points) == 0 {
		return
	}
	b.ctx.Call("beginPath")
	b.ctx.Call("moveTo", points[0].X, points[0].Y)
	for _, p := range points[1:] {
		b.ctx.Call("lineTo", p.X, p.Y)
	}
	if close {
		b.ctx.Call("closePath")
	}
}

func (b *Bridge) stroke(c js.Value) {
	b.ctx.Set("strokeStyle", jsString(c.Get("color")))
	b.ctx.Set("lineWidth", jsNumber(c.Get("width")))
	dash := jsDash(c.Get("dash"))
	b.ctx.Call("setLineDash", js.ValueOf(dash))
	b.ctx.Call("stroke")
	b.ctx.Call("setLineDash", js.ValueOf([]any{}))
}

// RenderCommands consumes a validated render2d command stream. All colors
// originate from DESIGN tokens; shade is realized as a translucent paper wash.
func (b *Bridge) RenderCommands(commands []render2d.DrawCommand) error {
	stream := &render2d.Stream{}
	for _, c := range commands {
		stream.Add(c)
	}
	if err := stream.Validate(); err != nil {
		return err
	}
	data, err := stream.JSON()
	if err != nil {
		return err
	}
	parsed := b.global.Get("JSON").Call("parse", string(data))
	for i := 0; i < parsed.Length(); i++ {
		c := parsed.Index(i)
		switch jsString(c.Get("op")) {
		case render2d.OpClear:
			b.ctx.Set("fillStyle", theme.Paper)
			b.ctx.Call("fillRect", 0, 0, b.canvas.Get("width").Float(), b.canvas.Get("height").Float())
		case render2d.OpSave:
			b.ctx.Call("save")
		case render2d.OpRestore:
			b.ctx.Call("restore")
		case render2d.OpAlpha:
			b.ctx.Set("globalAlpha", jsNumber(c.Get("alpha")))
		case render2d.OpFillRect:
			b.ctx.Set("fillStyle", jsString(c.Get("color")))
			b.ctx.Call("fillRect", jsNumber(c.Get("x")), jsNumber(c.Get("y")), jsNumber(c.Get("w")), jsNumber(c.Get("h")))
		case render2d.OpGradientRect:
			x, y, w, h := jsNumber(c.Get("x")), jsNumber(c.Get("y")), jsNumber(c.Get("w")), jsNumber(c.Get("h"))
			gradient := b.ctx.Call("createLinearGradient", x, y, x+w, y+h)
			gradient.Call("addColorStop", 0, jsString(c.Get("color")))
			gradient.Call("addColorStop", 1, jsString(c.Get("color2")))
			b.ctx.Set("fillStyle", gradient)
			b.ctx.Call("fillRect", x, y, w, h)
		case render2d.OpLine:
			b.path([]render2d.Point{{X: jsNumber(c.Get("x")), Y: jsNumber(c.Get("y"))}, {X: jsNumber(c.Get("x2")), Y: jsNumber(c.Get("y2"))}}, false)
			b.stroke(c)
		case render2d.OpPolyline:
			b.path(jsPoints(c.Get("points")), false)
			b.stroke(c)
		case render2d.OpPolygon:
			points := jsPoints(c.Get("points"))
			b.path(points, true)
			b.ctx.Set("fillStyle", jsString(c.Get("fill")))
			b.ctx.Call("fill")
			if shade := jsNumber(c.Get("shade")); shade > 0 {
				b.ctx.Set("globalAlpha", shade)
				b.ctx.Set("fillStyle", theme.PaperBack)
				b.ctx.Call("fill")
				b.ctx.Set("globalAlpha", 1)
			}
			b.stroke(c)
		case render2d.OpCircle:
			b.ctx.Call("beginPath")
			b.ctx.Call("arc", jsNumber(c.Get("x")), jsNumber(c.Get("y")), jsNumber(c.Get("r")), 0, 2*3.141592653589793)
			if fill := jsString(c.Get("fill")); fill != "" {
				b.ctx.Set("fillStyle", fill)
				b.ctx.Call("fill")
			}
			b.stroke(c)
		case render2d.OpText:
			b.ctx.Set("font", fontCSS(jsString(c.Get("font")), jsNumber(c.Get("size"))))
			b.ctx.Set("fillStyle", jsString(c.Get("color")))
			align := jsString(c.Get("align"))
			if align == "" {
				align = "left"
			}
			b.ctx.Set("textAlign", align)
			b.ctx.Call("fillText", jsString(c.Get("text")), jsNumber(c.Get("x")), jsNumber(c.Get("y")))
		case render2d.OpClipBegin:
			b.path(jsPoints(c.Get("points")), true)
			b.ctx.Call("clip")
		case render2d.OpClipEnd:
			b.ctx.Call("restore")
		default:
			return fmt.Errorf("unknown render op %q", jsString(c.Get("op")))
		}
	}
	return nil
}

func (b *Bridge) StorageRoundtrip(key, value string) (string, error) {
	b.storage.Call("setItem", key, value)
	got := b.storage.Call("getItem", key).String()
	if got != value {
		return got, errors.New("localStorage roundtrip mismatch")
	}
	b.storage.Call("removeItem", key)
	return got, nil
}

func (b *Bridge) StorageGet(key string) (string, bool) {
	v := b.storage.Call("getItem", key)
	if v.Type() != js.TypeString {
		return "", false
	}
	return v.String(), true
}

func (b *Bridge) StorageSet(key, value string) {
	b.storage.Call("setItem", key, value)
}

func (b *Bridge) StorageRemove(key string) { b.storage.Call("removeItem", key) }

func (b *Bridge) ScheduleRAF(callback js.Func) {
	b.global.Call("requestAnimationFrame", callback)
}

func (b *Bridge) Publish(key string, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		return
	}
	b.global.Set(key, b.global.Get("JSON").Call("parse", string(data)))
}

func (b *Bridge) element(id string) js.Value { return b.document.Call("getElementById", id) }

func (b *Bridge) SetText(id, value string) { b.element(id).Set("textContent", value) }
func (b *Bridge) SetHTML(id, value string) { b.element(id).Set("innerHTML", value) }

func (b *Bridge) SetAttribute(id, name, value string) {
	b.element(id).Call("setAttribute", name, value)
}

func (b *Bridge) RemoveAttribute(id, name string) {
	b.element(id).Call("removeAttribute", name)
}

func (b *Bridge) Value(id string) string {
	v := b.element(id).Get("value")
	if v.Type() == js.TypeString {
		return v.String()
	}
	return ""
}

// Listen keeps the callback alive for the lifetime of the bridge.
func (b *Bridge) Listen(target js.Value, event string, callback func(js.Value)) {
	fn := js.FuncOf(func(this js.Value, args []js.Value) any {
		if len(args) > 0 {
			callback(args[0])
		} else {
			callback(js.Undefined())
		}
		return nil
	})
	target.Call("addEventListener", event, fn)
	b.funcs = append(b.funcs, fn)
}

func (b *Bridge) On(id, event string, callback func(js.Value)) {
	b.Listen(b.element(id), event, callback)
}

func (b *Bridge) OnGlobal(event string, callback func(js.Value)) {
	b.Listen(b.global, event, callback)
}

// Dispose releases every js.Func retained by Listen. The app bridge lives for
// the page lifetime so this is only needed for tests, hot reload and long
// sessions that would otherwise leak one Func per listener.
func (b *Bridge) Dispose() {
	for _, fn := range b.funcs {
		fn.Release()
	}
	b.funcs = nil
}

func (b *Bridge) Document() js.Value { return b.document }
func (b *Bridge) Global() js.Value   { return b.global }
