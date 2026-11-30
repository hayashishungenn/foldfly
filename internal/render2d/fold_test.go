package render2d

import (
	"bytes"
	"testing"

	"foldfly/internal/theme"
)

func foldFixture() FoldInput {
	return FoldInput{
		Sheet: Sheet{Width: 0.21, Height: 0.297},
		Layers: []FoldLayer{
			{Points: []Point{{0, 0}, {0.21, 0}, {0.21, 0.297}, {0, 0.297}}, Depth: 0},
			{Points: []Point{{0.05, 0}, {0.16, 0}, {0.16, 0.15}, {0.05, 0.15}}, Back: true, Depth: 2},
		},
		Creases: []Crease{
			{A: Point{X: 0.05, Y: 0}, B: Point{X: 0.05, Y: 0.297}, Kind: "valley", Sign: 1, Historical: true},
			{A: Point{X: 0.16, Y: 0}, B: Point{X: 0.16, Y: 0.297}, Kind: "mountain", Sign: -1},
			{A: Point{Y: 0.1}, B: Point{X: 0.21, Y: 0.1}, Kind: "valley", Sign: 1},
		},
		Step: 2, Total: 4, Progress: 0.5,
	}
}

func TestFoldCommandsDeterministic(t *testing.T) {
	a, err := BuildFoldCommands(foldFixture())
	if err != nil {
		t.Fatal(err)
	}
	b, err := BuildFoldCommands(foldFixture())
	if err != nil {
		t.Fatal(err)
	}
	ja, _ := a.JSON()
	jb, _ := b.JSON()
	if !bytes.Equal(ja, jb) {
		t.Fatal("fold command stream is not deterministic")
	}
	if a.Len() < 10 {
		t.Fatalf("too few commands: %d", a.Len())
	}
	if a.Commands()[0].Op != OpClear {
		t.Fatal("fold stream must start with clear")
	}
}

func TestFoldCreaseNotationAndTokens(t *testing.T) {
	s, err := BuildFoldCommands(foldFixture())
	if err != nil {
		t.Fatal(err)
	}
	var valleyDash, mountainDash bool
	var shade float64
	for _, c := range s.Commands() {
		if c.Color != "" && !isToken(c.Color) {
			t.Fatalf("non-token stroke %q", c.Color)
		}
		if c.Fill != "" && !isToken(c.Fill) {
			t.Fatalf("non-token fill %q", c.Fill)
		}
		if c.Color == theme.Ink && len(c.Dash) == 2 && c.Width == 2 {
			valleyDash = true
		}
		if c.Color == theme.MarkRed && len(c.Dash) == 4 && c.Width == 2 {
			mountainDash = true
		}
		if c.Shade > shade {
			shade = c.Shade
		}
	}
	if !valleyDash || !mountainDash {
		t.Fatal("expected valley dash and mountain dash-dot creases")
	}
	if shade != 0.16 {
		t.Fatalf("layer depth 2 shade = %g, want 0.16", shade)
	}
}

func TestFoldModesAndViewport(t *testing.T) {
	in := foldFixture()
	in.ViewMode = "cp"
	cp, err := BuildFoldCommands(in)
	if err != nil {
		t.Fatal(err)
	}
	in.ViewMode = "folded"
	folded, _ := BuildFoldCommands(in)
	cpJSON, _ := cp.JSON()
	foldedJSON, _ := folded.JSON()
	if bytes.Equal(cpJSON, foldedJSON) {
		t.Fatal("cp and folded views produced identical command streams")
	}
	if !bytes.Contains(foldedJSON, []byte(theme.PaperBack)) || bytes.Contains(cpJSON, []byte(theme.PaperBack)) {
		t.Fatal("layer stack must appear only in folded view")
	}
	scale, ox, oy := FoldViewport(in.Sheet)
	if scale <= 0 || ox <= 0 || oy != 62 {
		t.Fatalf("viewport = %g %g %g", scale, ox, oy)
	}
	if _, err := BuildFoldCommands(FoldInput{}); err == nil {
		t.Fatal("zero-size sheet accepted")
	}
}

func isToken(color string) bool {
	for _, token := range []string{
		theme.Paper, theme.GridLine, theme.Ink, theme.Pencil, theme.Sky,
		theme.SkyHi, theme.Grass, theme.MarkRed, theme.Gold, theme.PaperBack,
	} {
		if color == token {
			return true
		}
	}
	return false
}
