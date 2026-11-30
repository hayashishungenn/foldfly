package render2d

import (
	"fmt"
	"math"

	"foldfly/internal/theme"
)

type Sheet struct {
	Width  float64
	Height float64
}

type FoldLayer struct {
	Points []Point
	Back   bool
	Depth  int
}

type Crease struct {
	A, B       Point
	Kind       string // "valley" or "mountain"
	Sign       float64
	Historical bool
}

type FoldInput struct {
	Sheet     Sheet
	Layers    []FoldLayer
	Creases   []Crease
	Step      int
	Total     int
	Progress  float64
	ViewMode  string // "folded" (default) or "cp"
	CG, AC    *Point
	BodyAxisX float64
}

// FoldViewport mirrors src/render/fold2d.ts foldViewport: 960x600 canvas
// coordinates, sheet centered horizontally with a 62px top offset.
func FoldViewport(sheet Sheet) (scale, ox, oy float64) {
	if sheet.Width <= 0 || sheet.Height <= 0 {
		return 0, 0, 0
	}
	scale = math.Min(440/sheet.Height, 480/sheet.Width)
	ox = 480 - sheet.Width*scale/2
	oy = 62
	return
}

func sheetToCanvas(p Point, scale, ox, oy float64) Point {
	return Point{X: ox + p.X*scale, Y: oy + p.Y*scale}
}

// BuildFoldCommands generates the fold preview command stream. It performs
// no folding itself: layers and creases come from the pure fold engine.
func BuildFoldCommands(in FoldInput) (Stream, error) {
	var s Stream
	if in.Sheet.Width <= 0 || in.Sheet.Height <= 0 {
		return s, fmt.Errorf("invalid sheet size")
	}
	scale, ox, oy := FoldViewport(in.Sheet)
	s.Add(Clear())
	s.Add(FillRect(0, 0, CanvasWidth, CanvasHeight, theme.Paper))
	// Workbench grid and centerline reference.
	for x := 0.0; x <= CanvasWidth; x += 40 {
		s.Add(Line(x, 0, x, CanvasHeight, theme.GridLine, 0.6, nil))
	}
	for y := 0.0; y <= CanvasHeight; y += 40 {
		s.Add(Line(0, y, CanvasWidth, y, theme.GridLine, 0.6, nil))
	}
	s.Add(Line(CanvasWidth/2, 0, CanvasWidth/2, CanvasHeight, theme.Ink, 0.8, []float64{5, 5}))

	sheetPts := []Point{
		sheetToCanvas(Point{}, scale, ox, oy),
		sheetToCanvas(Point{X: in.Sheet.Width}, scale, ox, oy),
		sheetToCanvas(Point{X: in.Sheet.Width, Y: in.Sheet.Height}, scale, ox, oy),
		sheetToCanvas(Point{Y: in.Sheet.Height}, scale, ox, oy),
	}
	s.Add(Polygon(sheetPts, theme.Paper, theme.Ink, 1.5, 0))

	if in.ViewMode == "cp" {
		for _, crease := range in.Creases {
			addCrease(&s, crease, scale, ox, oy)
		}
	} else {
		for _, layer := range in.Layers {
			if len(layer.Points) < 3 {
				continue
			}
			pts := make([]Point, 0, len(layer.Points))
			for _, p := range layer.Points {
				pts = append(pts, sheetToCanvas(p, scale, ox, oy))
			}
			fill := theme.Paper
			if layer.Back {
				fill = theme.PaperBack
			}
			shade := math.Min(0.24, math.Max(0, float64(layer.Depth))*0.08)
			s.Add(Polygon(pts, fill, theme.Ink, 1.5, shade))
		}
		// Historical crease marks: pale blue dashes, clipped by the caller's
		// polygon stack (the bridge applies the same clip to the next commands).
		for _, crease := range in.Creases {
			if !crease.Historical {
				continue
			}
			a := sheetToCanvas(crease.A, scale, ox, oy)
			b := sheetToCanvas(crease.B, scale, ox, oy)
			s.Add(Line(a.X, a.Y, b.X, b.Y, theme.GridLine, 1.2, []float64{5, 5}))
		}
		for _, crease := range in.Creases {
			if !crease.Historical {
				addCrease(&s, crease, scale, ox, oy)
			}
		}
		// Completed-fold engineering inspection overlay.
		if in.Step >= in.Total && in.Total > 0 {
			cx := in.BodyAxisX
			if cx == 0 {
				cx = in.Sheet.Width / 2
			}
			if in.CG != nil {
				p := sheetToCanvas(Point{X: cx, Y: in.CG.Y}, scale, ox, oy)
				s.Add(Circle(p.X, p.Y, 5, theme.MarkRed, "", 0))
			}
			if in.AC != nil {
				p := sheetToCanvas(Point{X: cx, Y: in.AC.Y}, scale, ox, oy)
				s.Add(Circle(p.X, p.Y, 5, "", theme.Ink, 2))
			}
		}
	}
	if err := s.Validate(); err != nil {
		return Stream{}, err
	}
	return s, nil
}

// addCrease draws the international fold notation: valley is a dashed ink
// line with a hollow arrow; mountain is a dash-dot red line with a solid arrow.
func addCrease(s *Stream, crease Crease, scale, ox, oy float64) {
	a := sheetToCanvas(crease.A, scale, ox, oy)
	b := sheetToCanvas(crease.B, scale, ox, oy)
	dx, dy := b.X-a.X, b.Y-a.Y
	length := math.Hypot(dx, dy)
	if length == 0 {
		return
	}
	color, dash := theme.Ink, []float64{8, 6}
	if crease.Kind == "mountain" {
		color, dash = theme.MarkRed, []float64{10, 4, 2, 4}
	}
	s.Add(Line(a.X, a.Y, b.X, b.Y, color, 2, dash))
	sign := crease.Sign
	if sign == 0 {
		sign = 1
	}
	nx, ny := -dy/length*sign, dx/length*sign
	mx, my := (a.X+b.X)/2, (a.Y+b.Y)/2
	from := Point{X: mx + nx*35, Y: my + ny*35}
	to := Point{X: mx - nx*18, Y: my - ny*18}
	left := Point{X: to.X + nx*12 - dx/length*7, Y: to.Y + ny*12 - dy/length*7}
	right := Point{X: to.X + nx*12 + dx/length*7, Y: to.Y + ny*12 + dy/length*7}
	s.Add(Line(from.X, from.Y, to.X, to.Y, color, 2, nil))
	if crease.Kind == "mountain" {
		s.Add(Polygon([]Point{to, left, right}, color, color, 1, 0))
	} else {
		s.Add(Polygon([]Point{to, left, right}, theme.Paper, color, 1, 0))
	}
}
