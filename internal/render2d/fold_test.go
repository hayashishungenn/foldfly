package render2d

import (
	"bytes"
	"testing"

	"foldfly/internal/i18n"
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

func TestFoldAnimationFramesMorphAndUnfold(t *testing.T) {
	in := foldFixture()
	in.Progress = 0.5
	in.Frames = []FoldFrame{
		{Points: []Point{{0, 0}, {0.1, 0}, {0.1, 0.1}}, Opacity: 1},
		{Points: []Point{{0.02, 0.02}, {0.12, 0.02}, {0.12, 0.12}}, Back: true, Depth: 2, Opacity: 0.5},
	}
	s, err := BuildFoldCommands(in)
	if err != nil {
		t.Fatal(err)
	}
	var faded bool
	for _, c := range s.Commands() {
		if c.Op == OpAlpha && c.Alpha == 0.5 {
			faded = true
		}
	}
	if !faded {
		t.Fatal("animation frame opacity was not emitted")
	}
	in.Unfold = true
	unfolded, err := BuildFoldCommands(in)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(mustJSON(t, s), mustJSON(t, unfolded)) {
		t.Fatal("unfold order did not change the command stream")
	}

	in.Frames = nil
	in.Unfold = false
	in.FromLayers = []FoldLayer{{Points: []Point{{0, 0}, {0.2, 0}, {0.2, 0.2}}}}
	static, err := BuildFoldCommands(foldFixture())
	if err != nil {
		t.Fatal(err)
	}
	morphed, err := BuildFoldCommands(in)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(mustJSON(t, static), mustJSON(t, morphed)) {
		t.Fatal("interpolated fold frames did not change the stream")
	}
}

func mustJSON(t *testing.T, s Stream) []byte {
	t.Helper()
	data, err := s.JSON()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestFoldInteractionOverlayAndBanner(t *testing.T) {
	in := foldFixture()
	in.Progress = 0
	in.Lang = i18n.EN
	in.Interaction = &FoldInteraction{
		Manual: true, ShowHint: true,
		Target: &FoldInteractionTarget{
			Kind:        "mountain",
			GrabPoint:   Point{X: 0.04, Y: 0.05},
			TargetPoint: Point{X: 0.12, Y: 0.16},
			HintText:    "拖动高亮纸角/纸边至金色目标点{subLabel}（第 1/2 侧）",
			Moving:      []FoldLayer{{Points: []Point{{0, 0}, {0.05, 0}, {0.05, 0.05}}}},
		},
	}
	s, err := BuildFoldCommands(in)
	if err != nil {
		t.Fatal(err)
	}
	var guide, ring, banner bool
	for _, c := range s.Commands() {
		if c.Op == OpLine && c.Color == theme.MarkRed && len(c.Dash) == 2 && c.Width == 2.4 {
			guide = true
		}
		if c.Op == OpCircle && c.Color == theme.MarkRed && c.R == 10 && c.Fill == theme.Paper {
			ring = true
		}
		if c.Op == OpText && bytes.Contains([]byte(c.Text), []byte("Manual fold:")) && bytes.Contains([]byte(c.Text), []byte("Side 1/2")) {
			banner = true
		}
	}
	if !guide || !ring || !banner {
		t.Fatalf("guide=%v ring=%v banner=%v", guide, ring, banner)
	}
	in.Interaction.DragStatus = "wrong-direction"
	wrong, err := BuildFoldCommands(in)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(mustJSON(t, s), mustJSON(t, wrong)) {
		t.Fatal("wrong-direction status did not change the overlay")
	}
	in.Interaction.DragStatus = "snapping"
	snap, err := BuildFoldCommands(in)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(mustJSON(t, wrong), mustJSON(t, snap)) {
		t.Fatal("snapping status did not change the overlay")
	}
}

func TestFoldCPViewClippingAndBadges(t *testing.T) {
	in := foldFixture()
	in.ViewMode = "cp"
	in.Creases[0].StepIndex = 1
	in.Creases[1].StepIndex = 2
	in.Creases[2].Precrease = true
	in.CP = &CPView{
		InteriorVertices:    []Point{{X: 0.105, Y: 0.148}},
		ActiveValleyCount:   2,
		ActiveMountainCount: 1,
		PrecreaseCount:      1,
		InteriorVertexCount: 1,
		TotalLengthM:        0.9,
		MirrorSymmetric:     true,
	}
	s, err := BuildFoldCommands(in)
	if err != nil {
		t.Fatal(err)
	}
	var save, clipBegin, clipEnd int
	var vertex, badge, summary bool
	for _, c := range s.Commands() {
		switch c.Op {
		case OpSave:
			save++
		case OpClipBegin:
			clipBegin++
		case OpClipEnd:
			clipEnd++
		}
		if c.Op == OpCircle && c.Color == theme.Gold && c.Fill == theme.Paper {
			vertex = true
		}
		if c.Op == OpText && c.Text == "1" {
			badge = true
		}
		if c.Op == OpText && bytes.Contains([]byte(c.Text), []byte("折痕图 (CP)")) {
			summary = true
		}
		if c.Color == theme.PaperBack || c.Fill == theme.PaperBack {
			t.Fatal("CP grain must not introduce paperBack outside the folded stack")
		}
	}
	if save == 0 || clipBegin != 1 || clipEnd != 1 || !vertex || !badge || !summary {
		t.Fatalf("save=%d clip=%d/%d vertex=%v badge=%v summary=%v", save, clipBegin, clipEnd, vertex, badge, summary)
	}
}

func TestFoldCompletedBlueprintAndFlipBadge(t *testing.T) {
	in := foldFixture()
	in.Step, in.Total = 4, 4
	in.Flip = true
	in.Stats = &FoldStats{MaxStackLayers: 5, NoseLayers: 8, CreaseCount: 6, ValleyCount: 4, MountainCount: 2}
	in.Blueprint = &FoldBlueprint{
		Span: 0.18, Chord: 0.12, AspectRatio: 1.5,
		CGY: 0.08, ACY: 0.1, NoseY: 0.02, CGDepth: 0.01, StaticMargin: 0.12,
		Mass: 0.005, WingLoading: 3.2, NominalGlideSpeed: 6.4, KeelDepth: 0.02,
		SideLayers: [][]Point{{{0.005, 0.02}, {0.015, 0.09}, {0.02, 0.12}}},
	}
	s, err := BuildFoldCommands(in)
	if err != nil {
		t.Fatal(err)
	}
	data := mustJSON(t, s)
	for _, want := range [][]byte{
		[]byte("⊕ CG 重心"), []byte("◎ AC 焦点"), []byte("翼展 b ="),
		[]byte("侧视龙骨剖面"), []byte("正视剖面与气动快览"), []byte("↻ 本步含翻面操作"),
		[]byte("叠层峰值"),
	} {
		if !bytes.Contains(data, want) {
			t.Fatalf("blueprint stream missing %q", want)
		}
	}
	for _, c := range s.Commands() {
		for _, color := range []string{c.Color, c.Color2, c.Fill} {
			if color != "" && !isToken(color) {
				t.Fatalf("forbidden blueprint color %q", color)
			}
		}
	}
}
