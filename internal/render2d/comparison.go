package render2d

import (
	"fmt"
	"math"

	"foldfly/internal/theme"
)

// ComparisonEntry is one trajectory in the competition settlement overlay.
type ComparisonEntry struct {
	Label     string
	Samples   []FlightSample
	Distance  float64
	ScoreText string
}

// comparisonPalette cycles only through DESIGN tokens; no other color can
// enter the stream.
var comparisonPalette = []string{theme.Ink, theme.MarkRed, theme.Gold, theme.Pencil}

// BuildComparisonCommands draws the multi-player settlement comparison canvas
// as an ordered, deterministic command stream.
func BuildComparisonCommands(entries []ComparisonEntry) (Stream, error) {
	var s Stream
	minX, maxX, maxY := 0.0, 12.0, 4.0
	for _, e := range entries {
		for _, sample := range e.Samples {
			minX = math.Min(minX, sample.X)
			maxX = math.Max(maxX, sample.X)
			maxY = math.Max(maxY, sample.Y)
		}
	}
	scaleX := 840 / math.Max(1, maxX-minX)
	mapX := func(x float64) float64 { return 60 + (x-minX)*scaleX }
	sy := 460 / maxY
	mapY := func(y float64) float64 { return HorizonY - y*sy }

	s.Add(GradientRect(0, 0, CanvasWidth, HorizonY, theme.Sky, theme.SkyHi))
	s.Add(FillRect(0, HorizonY, CanvasWidth, GroundHeight, theme.Grass))
	addGrassBlades(&s, minX, maxX, mapX)
	s.Add(Line(0, HorizonY, CanvasWidth, HorizonY, theme.Ink, 1.5, nil))

	for i, entry := range entries {
		color := comparisonPalette[i%len(comparisonPalette)]
		points := make([]Point, 0, len(entry.Samples))
		for _, sample := range entry.Samples {
			points = append(points, Point{X: mapX(sample.X), Y: mapY(sample.Y)})
		}
		if len(points) >= 2 {
			dash := []float64{8, 5}
			width := 2.2
			if i == 0 {
				dash, width = nil, 3
			}
			s.Add(Polyline(points, color, width, dash))
		}
		s.Add(Circle(mapX(entry.Distance), HorizonY, 4.5, color, "", 0))
	}

	boxH := 20 + float64(len(entries))*20
	s.Add(Save())
	s.Add(Alpha(0.92))
	s.Add(FillRect(24, 16, 290, boxH, theme.Paper))
	s.Add(Restore())
	AddRectOutline(&s, 24, 16, 290, boxH, theme.Ink, 1, nil)
	for i, entry := range entries {
		y := 36 + float64(i)*20
		s.Add(FillRect(36, y-8, 12, 4, comparisonPalette[i%len(comparisonPalette)]))
		s.Add(Text(56, y-2, fmt.Sprintf("%s · %s", entry.Label, entry.ScoreText),
			FontMono, 12, theme.Ink, "left"))
	}
	for i := 0; i <= 4; i++ {
		s.Add(Text(60+840*float64(i)/4, 558,
			fmt.Sprintf("%.0f m", minX+(maxX-minX)*float64(i)/4), FontMono, 16, theme.Ink, "left"))
	}
	if err := s.Validate(); err != nil {
		return Stream{}, err
	}
	return s, nil
}
