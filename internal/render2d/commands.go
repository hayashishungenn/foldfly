// Package render2d emits deterministic Canvas 2D draw commands. The package
// is pure logic: no syscall/js, no DOM and no canvas API. A thin wasm bridge
// consumes the JSON command stream.
package render2d

import (
	"encoding/json"
	"fmt"
	"math"

	"foldfly/internal/ui"
)

// 960x600 mapping mandated by DESIGN.md section 9 and the TS baseline.
const (
	CanvasWidth  = 960
	CanvasHeight = 600
	HorizonY     = 520
	GroundHeight = 60
)

type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Font keys are resolved to ui.HandFont/ui.MonoFont by the bridge. This keeps
// font-family strings out of render code while letting commands stay JSON.
const (
	FontHand = "hand"
	FontMono = "mono"
)

const (
	OpClear        = "clear"
	OpFillRect     = "fillRect"
	OpGradientRect = "gradientRect"
	OpLine         = "line"
	OpPolyline     = "polyline"
	OpPolygon      = "polygon"
	OpCircle       = "circle"
	OpText         = "text"
	OpClipBegin    = "clipBegin"
	OpClipEnd      = "clipEnd"
	OpSave         = "save"
	OpRestore      = "restore"
	OpAlpha        = "alpha"
)

// DrawCommand is a flat, JSON-stable command. Only fields relevant to an op
// are set; colors are ALWAYS one of the ten theme tokens (with opacity and
// layer shading expressed as separate numeric parameters).
type DrawCommand struct {
	Op     string    `json:"op"`
	Points []Point   `json:"points,omitempty"`
	Color  string    `json:"color,omitempty"`
	Color2 string    `json:"color2,omitempty"`
	Fill   string    `json:"fill,omitempty"`
	Shade  float64   `json:"shade,omitempty"`
	X      float64   `json:"x,omitempty"`
	Y      float64   `json:"y,omitempty"`
	X2     float64   `json:"x2,omitempty"`
	Y2     float64   `json:"y2,omitempty"`
	W      float64   `json:"w,omitempty"`
	H      float64   `json:"h,omitempty"`
	R      float64   `json:"r,omitempty"`
	Width  float64   `json:"width,omitempty"`
	Dash   []float64 `json:"dash,omitempty"`
	Text   string    `json:"text,omitempty"`
	Font   string    `json:"font,omitempty"`
	Size   int       `json:"size,omitempty"`
	Align  string    `json:"align,omitempty"`
	Alpha  float64   `json:"alpha,omitempty"`
}

func Clear() DrawCommand          { return DrawCommand{Op: OpClear} }
func Save() DrawCommand           { return DrawCommand{Op: OpSave} }
func Restore() DrawCommand        { return DrawCommand{Op: OpRestore} }
func Alpha(a float64) DrawCommand { return DrawCommand{Op: OpAlpha, Alpha: a} }

func FillRect(x, y, w, h float64, color string) DrawCommand {
	return DrawCommand{Op: OpFillRect, X: x, Y: y, W: w, H: h, Color: color}
}

func GradientRect(x, y, w, h float64, from, to string) DrawCommand {
	return DrawCommand{Op: OpGradientRect, X: x, Y: y, W: w, H: h, Color: from, Color2: to}
}

func Line(x1, y1, x2, y2 float64, color string, width float64, dash []float64) DrawCommand {
	return DrawCommand{Op: OpLine, X: x1, Y: y1, X2: x2, Y2: y2, Color: color, Width: width, Dash: dash}
}

func Polyline(points []Point, color string, width float64, dash []float64) DrawCommand {
	return DrawCommand{Op: OpPolyline, Points: points, Color: color, Width: width, Dash: dash}
}

func Polygon(points []Point, fill, stroke string, width, shade float64) DrawCommand {
	return DrawCommand{Op: OpPolygon, Points: points, Fill: fill, Color: stroke, Width: width, Shade: shade}
}

func Circle(x, y, r float64, fill, stroke string, width float64) DrawCommand {
	return DrawCommand{Op: OpCircle, X: x, Y: y, R: r, Fill: fill, Color: stroke, Width: width}
}

func Text(x, y float64, text, font string, size int, color, align string) DrawCommand {
	return DrawCommand{Op: OpText, X: x, Y: y, Text: text, Font: font, Size: size, Color: color, Align: align}
}

func ClipBegin(points []Point) DrawCommand {
	return DrawCommand{Op: OpClipBegin, Points: points}
}

func ClipEnd() DrawCommand { return DrawCommand{Op: OpClipEnd} }

// AddRectOutline emits a rectangle outline using line commands; the minimal
// bridge op set intentionally has no strokeRect.
func AddRectOutline(s *Stream, x, y, w, h float64, color string, width float64, dash []float64) {
	s.Add(Line(x, y, x+w, y, color, width, dash))
	s.Add(Line(x+w, y, x+w, y+h, color, width, dash))
	s.Add(Line(x+w, y+h, x, y+h, color, width, dash))
	s.Add(Line(x, y+h, x, y, color, width, dash))
}

// AddArc emits an arc as short line segments. Arcs stay inside the tiny op
// vocabulary (OpLine) so no bridge change is needed, and the segment count is
// a pure function of the sweep angle.
func AddArc(s *Stream, cx, cy, r, from, to float64, color string, width float64, dash []float64) {
	if r <= 0 || from == to {
		return
	}
	steps := int(math.Ceil(math.Abs(to-from) / 0.18))
	if steps < 2 {
		steps = 2
	}
	if steps > 48 {
		steps = 48
	}
	prev := Point{X: cx + r*math.Cos(from), Y: cy + r*math.Sin(from)}
	for i := 1; i <= steps; i++ {
		a := from + (to-from)*float64(i)/float64(steps)
		next := Point{X: cx + r*math.Cos(a), Y: cy + r*math.Sin(a)}
		s.Add(Line(prev.X, prev.Y, next.X, next.Y, color, width, dash))
		prev = next
	}
}

// AddArrow emits a line with a triangular head, both using DESIGN tokens.
func AddArrow(s *Stream, from, to Point, color string, width, head float64) {
	s.Add(Line(from.X, from.Y, to.X, to.Y, color, width, nil))
	dx, dy := to.X-from.X, to.Y-from.Y
	length := math.Hypot(dx, dy)
	if length == 0 || head <= 0 {
		return
	}
	ux, uy := dx/length, dy/length
	left := Point{X: to.X - head*ux + head*0.45*uy, Y: to.Y - head*uy - head*0.45*ux}
	right := Point{X: to.X - head*ux - head*0.45*uy, Y: to.Y - head*uy + head*0.45*ux}
	s.Add(Polygon([]Point{to, left, right}, color, color, 0, 0))
}

// ApproxTextWidth is a deterministic text metric for laying out pills without
// consulting the DOM. CJK glyphs are treated as full-width; others as 0.62 em.
func ApproxTextWidth(text string, size int) float64 {
	width := 0.0
	for _, r := range text {
		if r >= 0x2e80 {
			width += float64(size)
		} else {
			width += 0.62 * float64(size)
		}
	}
	return width
}

// AddClipped wraps a clipped drawing block. The bridge implements ClipEnd as
// restore(), so each clip consumes the Save emitted here.
func AddClipped(s *Stream, points []Point, draw func(*Stream)) {
	if len(points) < 3 {
		return
	}
	s.Add(Save())
	s.Add(ClipBegin(points))
	draw(s)
	s.Add(ClipEnd())
}

// Stream is an ordered sequence of commands. It owns its slice so callers
// cannot mutate commands after validation.
type Stream struct{ commands []DrawCommand }

func (s *Stream) Add(c DrawCommand) { s.commands = append(s.commands, c) }

func (s *Stream) Commands() []DrawCommand {
	out := make([]DrawCommand, len(s.commands))
	copy(out, s.commands)
	return out
}

func (s *Stream) Len() int { return len(s.commands) }

// JSON is deterministic: struct field order and slice order are fixed, and
// no maps are used anywhere in the stream.
func (s *Stream) JSON() ([]byte, error) { return json.Marshal(s.commands) }

// Validate rejects any command that would require a color, font or geometry
// outside the design contract.
func (s *Stream) Validate() error {
	known := map[string]bool{
		OpClear: true, OpFillRect: true, OpGradientRect: true, OpLine: true,
		OpPolyline: true, OpPolygon: true, OpCircle: true, OpText: true,
		OpClipBegin: true, OpClipEnd: true, OpSave: true, OpRestore: true, OpAlpha: true,
	}
	// ClipBegin does not push a canvas state itself; ClipEnd restores the
	// matching Save. Tracking both stacks keeps emitted streams bridge-safe.
	saveDepth, clipDepth := 0, 0
	for i, c := range s.commands {
		if !known[c.Op] {
			return fmt.Errorf("command %d: unknown op %q", i, c.Op)
		}
		for name, color := range map[string]string{"color": c.Color, "color2": c.Color2, "fill": c.Fill} {
			if color != "" && !ui.IsAllowedColor(color) {
				return fmt.Errorf("command %d: %s %q is not a DESIGN token", i, name, color)
			}
		}
		if c.Shade < 0 || c.Shade > 0.24 {
			return fmt.Errorf("command %d: shade %g out of range", i, c.Shade)
		}
		if c.Op == OpSave {
			saveDepth++
		}
		if c.Op == OpRestore {
			if saveDepth <= clipDepth {
				return fmt.Errorf("command %d: restore without matching save", i)
			}
			saveDepth--
		}
		if c.Op == OpClipBegin {
			if saveDepth <= clipDepth {
				return fmt.Errorf("command %d: clipBegin without matching save", i)
			}
			clipDepth++
		}
		if c.Op == OpClipEnd {
			if clipDepth == 0 {
				return fmt.Errorf("command %d: clipEnd without matching clipBegin", i)
			}
			clipDepth--
			saveDepth--
		}
		if c.Op == OpAlpha && (c.Alpha < 0 || c.Alpha > 1) {
			return fmt.Errorf("command %d: alpha %g out of range", i, c.Alpha)
		}
		if c.Width < 0 || c.R < 0 || c.W < 0 || c.H < 0 {
			return fmt.Errorf("command %d: negative geometry", i)
		}
		for _, v := range []float64{c.X, c.Y, c.X2, c.Y2, c.W, c.H, c.R, c.Width, c.Shade, c.Alpha} {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return fmt.Errorf("command %d: non-finite geometry", i)
			}
		}
		for _, p := range c.Points {
			if math.IsNaN(p.X) || math.IsNaN(p.Y) || math.IsInf(p.X, 0) || math.IsInf(p.Y, 0) {
				return fmt.Errorf("command %d: non-finite point", i)
			}
		}
		for _, d := range c.Dash {
			if math.IsNaN(d) || math.IsInf(d, 0) || d < 0 {
				return fmt.Errorf("command %d: invalid dash", i)
			}
		}
		if c.Op == OpPolygon || c.Op == OpClipBegin || c.Op == OpPolyline {
			if len(c.Points) < 2 || (c.Op != OpPolyline && len(c.Points) < 3) {
				return fmt.Errorf("command %d: too few points", i)
			}
		}
		if c.Op == OpText && (c.Font != FontHand && c.Font != FontMono) {
			return fmt.Errorf("command %d: unknown font %q", i, c.Font)
		}
		if c.Op == OpText && c.Align != "" && c.Align != "left" && c.Align != "center" && c.Align != "right" {
			return fmt.Errorf("command %d: unknown text alignment %q", i, c.Align)
		}
	}
	if clipDepth != 0 || saveDepth != 0 {
		return fmt.Errorf("unbalanced save/clip stack: save=%d clip=%d", saveDepth, clipDepth)
	}
	return nil
}
