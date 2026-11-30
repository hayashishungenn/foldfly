package render2d

import (
	"bytes"
	"testing"

	"foldfly/internal/theme"
)

func comparisonFixture() []ComparisonEntry {
	return []ComparisonEntry{
		{Label: "Alice", ScoreText: "69.1 m", Distance: 69.1, Samples: []FlightSample{
			{T: 0, X: 0, Y: 1.5}, {T: 2, X: 40, Y: 5}, {T: 4, X: 69.1, Y: 0},
		}},
		{Label: "Bob", ScoreText: "42.0 m", Distance: 42, Samples: []FlightSample{
			{T: 0, X: 0, Y: 1.5}, {T: 3, X: 42, Y: 0},
		}},
	}
}

func TestComparisonCommandsDeterministicAndTokens(t *testing.T) {
	a, err := BuildComparisonCommands(comparisonFixture())
	if err != nil {
		t.Fatal(err)
	}
	b, err := BuildComparisonCommands(comparisonFixture())
	if err != nil {
		t.Fatal(err)
	}
	data := mustJSON(t, a)
	if !bytes.Equal(data, mustJSON(t, b)) {
		t.Fatal("comparison stream is not deterministic")
	}
	for _, want := range [][]byte{
		[]byte("Alice · 69.1 m"), []byte("Bob · 42.0 m"), []byte("69 m"),
	} {
		if !bytes.Contains(data, want) {
			t.Fatalf("comparison stream missing %q", want)
		}
	}
	var colors = map[string]bool{theme.Ink: true, theme.MarkRed: true, theme.Gold: true, theme.Pencil: true}
	for _, c := range a.Commands() {
		if c.Fill != "" && !isToken(c.Fill) {
			t.Fatalf("forbidden comparison fill %q", c.Fill)
		}
		for _, color := range []string{c.Color, c.Color2} {
			if color != "" && !colors[color] && !isToken(color) {
				t.Fatalf("forbidden comparison color %q", color)
			}
		}
	}
	empty, err := BuildComparisonCommands(nil)
	if err != nil {
		t.Fatal(err)
	}
	if empty.Len() < 10 {
		t.Fatalf("empty comparison produced %d commands", empty.Len())
	}
}

func TestConfettiCommandsDeterministicAndBounded(t *testing.T) {
	in := ConfettiInput{Seed: 42, Count: 12, Center: Point{X: 480, Y: 200}, SpreadX: 600, SpreadY: 300}
	a, err := BuildConfettiCommands(in)
	if err != nil {
		t.Fatal(err)
	}
	b, err := BuildConfettiCommands(in)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(mustJSON(t, a), mustJSON(t, b)) {
		t.Fatal("confetti stream is not deterministic")
	}
	if a.Len() != 12*4 {
		t.Fatalf("confetti emitted %d commands, want 48", a.Len())
	}
	in.Seed++
	changed, err := BuildConfettiCommands(in)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(mustJSON(t, a), mustJSON(t, changed)) {
		t.Fatal("different seeds produced identical confetti")
	}
	for _, c := range a.Commands() {
		if c.Op == OpPolygon && len(c.Points) != 4 {
			t.Fatalf("confetti piece has %d points", len(c.Points))
		}
		for _, color := range []string{c.Color, c.Color2, c.Fill} {
			if color != "" && !isToken(color) {
				t.Fatalf("forbidden confetti color %q", color)
			}
		}
	}
	in.Count = 1000
	clamped, err := BuildConfettiCommands(in)
	if err != nil {
		t.Fatal(err)
	}
	if clamped.Len() != 120*4 {
		t.Fatalf("confetti count was not clamped: %d", clamped.Len())
	}
}
