package render2d

import (
	"math"

	"foldfly/internal/theme"
)

// ConfettiInput is the deterministic seed and layout for a celebration burst.
// No wall-clock time or random global state is consulted.
type ConfettiInput struct {
	Seed             int64
	Count            int
	Center           Point
	SpreadX, SpreadY float64
}

var confettiColors = []string{
	theme.Paper, theme.PaperBack, theme.Gold, theme.MarkRed, theme.Pencil,
}

// BuildConfettiCommands emits rotating paper scraps as small polygons. The
// same seed always yields byte-identical commands.
func BuildConfettiCommands(in ConfettiInput) (Stream, error) {
	var s Stream
	count := in.Count
	if count <= 0 {
		count = 36
	}
	if count > 120 {
		count = 120
	}
	spreadX, spreadY := in.SpreadX, in.SpreadY
	if spreadX <= 0 {
		spreadX = 760
	}
	if spreadY <= 0 {
		spreadY = 320
	}
	seed := in.Seed
	next := func() float64 {
		seed = (seed*1664525 + 1013904223) % 4294967296
		if seed < 0 {
			seed += 4294967296
		}
		return float64(seed) / 4294967296
	}
	for i := 0; i < count; i++ {
		x := in.Center.X + (next()-0.5)*spreadX
		y := in.Center.Y + (next()-0.5)*spreadY
		size := 3 + next()*5
		angle := next() * 2 * math.Pi
		c, sn := math.Cos(angle), math.Sin(angle)
		halfW, halfH := size*0.8, size*0.45
		corners := []Point{{X: -halfW, Y: -halfH}, {X: halfW, Y: -halfH}, {X: halfW, Y: halfH}, {X: -halfW, Y: halfH}}
		pts := make([]Point, 0, len(corners))
		for _, p := range corners {
			pts = append(pts, Point{X: x + p.X*c - p.Y*sn, Y: y + p.X*sn + p.Y*c})
		}
		color := confettiColors[i%len(confettiColors)]
		s.Add(Save())
		s.Add(Alpha(0.55 + 0.4*next()))
		s.Add(Polygon(pts, color, "", 0, 0))
		s.Add(Restore())
	}
	if err := s.Validate(); err != nil {
		return Stream{}, err
	}
	return s, nil
}
