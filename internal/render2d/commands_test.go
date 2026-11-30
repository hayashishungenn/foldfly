package render2d

import (
	"bytes"
	"encoding/json"
	"math"
	"testing"

	"foldfly/internal/theme"
	"foldfly/internal/ui"
)

func sampleStream() Stream {
	var s Stream
	s.Add(Clear())
	s.Add(FillRect(0, 0, CanvasWidth, CanvasHeight, theme.Paper))
	s.Add(Line(0, 0, 10, 10, theme.Ink, 1.5, []float64{4, 4}))
	s.Add(Polygon([]Point{{0, 0}, {1, 0}, {0, 1}}, theme.PaperBack, theme.Ink, 1, 0.08))
	s.Add(Text(4, 5, "x", FontMono, 12, theme.Pencil, "left"))
	return s
}

func TestCommandStreamDeterministicJSON(t *testing.T) {
	first, second := sampleStream(), sampleStream()
	a, err := first.JSON()
	if err != nil {
		t.Fatal(err)
	}
	b, err := second.JSON()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatalf("non-deterministic JSON:\n%s\n%s", a, b)
	}
	var decoded []map[string]any
	if err := json.Unmarshal(a, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded) != 5 || decoded[0]["op"] != OpClear || decoded[1]["color"] != theme.Paper {
		t.Fatalf("unexpected command encoding: %s", a)
	}
}

func TestCommandsReturnDefensiveCopy(t *testing.T) {
	copyForMutation := sampleStream()
	cmds := copyForMutation.Commands()
	cmds[0] = Clear()
	if copyForMutation.Commands()[0].Op != OpClear {
		t.Fatal("command mutation leaked into stream")
	}
	cmds[1].Color = "#000000"
	if copyForMutation.Commands()[1].Color != theme.Paper {
		t.Fatal("draw command colors mutated")
	}
}

func TestCommandHelpersAndClipValidation(t *testing.T) {
	var s Stream
	AddRectOutline(&s, 1, 2, 30, 20, theme.Ink, 1, nil)
	if s.Len() != 4 {
		t.Fatalf("rect outline emitted %d lines, want 4", s.Len())
	}
	for _, c := range s.Commands() {
		if c.Op != OpLine || c.Color != theme.Ink {
			t.Fatalf("unexpected rect command %+v", c)
		}
	}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}

	var arcs Stream
	AddArc(&arcs, 100, 100, 32, -math.Pi/2, math.Pi/2, theme.Gold, 3, nil)
	if arcs.Len() < 2 || arcs.Commands()[0].Op != OpLine {
		t.Fatalf("arc must be composed of line segments, got %d commands", arcs.Len())
	}
	var arrows Stream
	AddArrow(&arrows, Point{}, Point{X: 10, Y: 0}, theme.MarkRed, 2, 6)
	if arrows.Len() != 2 || arrows.Commands()[1].Op != OpPolygon {
		t.Fatal("arrow must end with a triangular head")
	}
	if ApproxTextWidth("abc", 12) >= ApproxTextWidth("中文", 12) {
		t.Fatal("CJK text width approximation is not full-width")
	}

	var clipped Stream
	AddClipped(&clipped, []Point{{0, 0}, {10, 0}, {10, 10}}, func(inner *Stream) {
		inner.Add(Line(0, 0, 1, 1, theme.Ink, 1, nil))
	})
	if err := clipped.Validate(); err != nil {
		t.Fatalf("balanced clip stream rejected: %v", err)
	}
	var bad Stream
	bad.Add(ClipEnd())
	if err := bad.Validate(); err == nil {
		t.Fatal("unmatched clipEnd accepted")
	}
	bad = Stream{}
	bad.Add(Save())
	bad.Add(ClipBegin([]Point{{0, 0}, {1, 0}, {0, 1}}))
	if err := bad.Validate(); err == nil {
		t.Fatal("unterminated clip accepted")
	}
	bad = Stream{}
	bad.Add(Text(1, 1, "x", FontMono, 12, theme.Ink, "top"))
	if err := bad.Validate(); err == nil {
		t.Fatal("unsupported text alignment accepted")
	}
}

func TestColorTokenWhitelistInCommands(t *testing.T) {
	whitelistCheck := sampleStream()
	for _, c := range whitelistCheck.Commands() {
		for _, color := range []string{c.Color, c.Color2, c.Fill} {
			if color != "" && !ui.IsAllowedColor(color) {
				t.Fatalf("non-token color %q in command %q", color, c.Op)
			}
		}
	}
	var bad Stream
	bad.Add(FillRect(0, 0, 1, 1, "#123456"))
	if err := bad.Validate(); err == nil {
		t.Fatal("bare hex color accepted")
	}
	bad = Stream{}
	bad.Add(Polygon([]Point{{0, 0}, {1, 0}, {0, 1}}, theme.Gold, theme.Ink, 1, 0.3))
	if err := bad.Validate(); err == nil {
		t.Fatal("out-of-range layer shade accepted")
	}
	bad = Stream{}
	bad.Add(Text(1, 1, "x", "Comic Sans MS", 12, theme.Ink, "left"))
	if err := bad.Validate(); err == nil {
		t.Fatal("unapproved font accepted")
	}
	bad = Stream{}
	bad.Add(Alpha(1.4))
	if err := bad.Validate(); err == nil {
		t.Fatal("out-of-range alpha accepted")
	}
}
