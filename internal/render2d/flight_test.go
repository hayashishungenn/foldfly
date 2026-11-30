package render2d

import (
	"bytes"
	"testing"

	"foldfly/internal/i18n"
	"foldfly/internal/theme"
)

func flightFixture(topView bool) FlightInput {
	return FlightInput{
		Preview: FlightPath{Samples: []FlightSample{
			{T: 0, X: 0, Y: 1.5, Z: 0},
			{T: 1, X: 7, Y: 4, Z: 0.5, Pitch: 0.1},
			{T: 2, X: 15, Y: 3, Z: 1, Psi: 0.2},
		}},
		Ghost: &FlightPath{Samples: []FlightSample{{T: 0, X: 0, Y: 1.5}, {T: 2, X: 12, Y: 2}}},
		Actual: &FlightPath{
			Samples: []FlightSample{{T: 0, X: 0, Y: 1.5}, {T: 1, X: 6, Y: 3}, {T: 2, X: 14, Y: 1, Z: 0.8}},
			Landed:  true, Distance: 14,
		},
		Elapsed: 1.5,
		Launch:  &Launch{Speed: 8, Wind: 2, Crosswind: 1, Angle: 20},
		Options: FlightOptions{
			TopView: topView, HidePreview: false, Paused: !topView,
			AccuracyTarget: 12, HasTarget: true,
		},
		Marks: []MarkLine{{Value: 15, Label: "Suzanne", Color: theme.Pencil}},
		Lang:  i18n.ZH,
	}
}

func TestFlightCommandsDeterministic(t *testing.T) {
	for _, top := range []bool{false, true} {
		a, err := BuildFlightCommands(flightFixture(top))
		if err != nil {
			t.Fatal(err)
		}
		b, err := BuildFlightCommands(flightFixture(top))
		if err != nil {
			t.Fatal(err)
		}
		ja, _ := a.JSON()
		jb, _ := b.JSON()
		if !bytes.Equal(ja, jb) {
			t.Fatalf("topView=%v: non-deterministic commands", top)
		}
		if a.Len() < 10 {
			t.Fatalf("topView=%v: too few commands %d", top, a.Len())
		}
	}
}

func TestFlightTargetLineAndPalette(t *testing.T) {
	side, err := BuildFlightCommands(flightFixture(false))
	if err != nil {
		t.Fatal(err)
	}
	var target, pause bool
	for _, c := range side.Commands() {
		for _, color := range []string{c.Color, c.Color2, c.Fill} {
			if color != "" && !isToken(color) {
				t.Fatalf("forbidden color %q", color)
			}
		}
		if c.Op == OpLine && c.Color == theme.MarkRed && len(c.Dash) == 4 {
			target = true
		}
		if c.Op == OpText && c.Text == "❚❚ 已暂停" {
			pause = true
		}
	}
	if !target || !pause {
		t.Fatalf("target=%v pause=%v", target, pause)
	}

	top, err := BuildFlightCommands(flightFixture(true))
	if err != nil {
		t.Fatal(err)
	}
	foundPaper := false
	for _, c := range top.Commands() {
		if c.Op == OpFillRect && c.Color == theme.Paper {
			foundPaper = true
		}
	}
	if !foundPaper {
		t.Fatal("top view must render on paper background")
	}
}

func TestFlightElapsedLimitsTrajectory(t *testing.T) {
	in := flightFixture(false)
	in.Elapsed = 0.5
	s, err := BuildFlightCommands(in)
	if err != nil {
		t.Fatal(err)
	}
	// Only the preview (three samples) can produce a polyline at t=0.5;
	// actual and ghost have a single sample within the elapsed window.
	for _, c := range s.Commands() {
		if c.Op == OpPolyline && len(c.Points) != 3 {
			t.Fatalf("elapsed filter leaked %d points into a trajectory", len(c.Points))
		}
	}
	var sprite bool
	for _, c := range s.Commands() {
		if c.Op == OpPolygon && c.Color == theme.Ink && len(c.Points) == 4 {
			sprite = true
		}
	}
	if !sprite {
		t.Fatal("missing plane sprite")
	}
}
