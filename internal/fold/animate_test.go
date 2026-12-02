package fold

import (
	"math"
	"testing"
)

func polysClose(a, b []AnimFrame, tol float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Back != b[i].Back || math.Abs(a[i].Opacity-b[i].Opacity) > tol {
			return false
		}
		if len(a[i].Polygon) != len(b[i].Polygon) {
			return false
		}
		for j := range a[i].Polygon {
			if math.Abs(a[i].Polygon[j].X-b[i].Polygon[j].X) > tol ||
				math.Abs(a[i].Polygon[j].Y-b[i].Polygon[j].Y) > tol {
				return false
			}
		}
	}
	return true
}

func TestProjectFoldEndpoints(t *testing.T) {
	a := Point{X: 0, Y: 0}
	b := Point{X: 0, Y: 1}
	p := Point{X: 0.05, Y: 0.3}

	// Progress 0 is the identity.
	id, err := ProjectFold(p, a, b, 0, "valley", false)
	if err != nil {
		t.Fatalf("project(0): %v", err)
	}
	if math.Abs(id.X-p.X) > 1e-12 || math.Abs(id.Y-p.Y) > 1e-12 {
		t.Fatalf("progress 0 = %v, want identity", id)
	}

	// Progress 1 mirrors across the crease (x -> -x for this crease).
	mirrored, err := ProjectFold(p, a, b, 1, "valley", false)
	if err != nil {
		t.Fatalf("project(1): %v", err)
	}
	if math.Abs(mirrored.X+p.X) > 1e-9 || math.Abs(mirrored.Y-p.Y) > 1e-9 {
		t.Fatalf("progress 1 = %v, want (-0.05, 0.3)", mirrored)
	}

	// A degenerate crease refuses exactly like the TS throw.
	if _, err := ProjectFold(p, a, a, 0.5, "valley", false); err == nil {
		t.Fatal("degenerate crease must error")
	}
}

func TestFoldFrameFlipSqueeze(t *testing.T) {
	steps, err := LoadPlaneSteps("mach5")
	if err != nil {
		t.Fatalf("mach5: %v", err)
	}
	sheet := testSheet()
	state, err := StateAtCursor(sheet, steps, Cursor{Step: 7})
	if err != nil {
		t.Fatalf("cursor: %v", err)
	}
	// mach5 step 7 is [flip, mountain]: progress 0.2 lands at local 0.4
	// inside the flip sub-operation, before the 0.5 reversal.
	frame, err := FoldFrameAnim(state, sheet, steps[7], 0.2)
	if err != nil {
		t.Fatalf("frame: %v", err)
	}
	if err != nil {
		t.Fatalf("frame: %v", err)
	}
	if len(frame) != len(state.Layers) {
		t.Fatalf("flip frame has %d parts, want %d layers", len(frame), len(state.Layers))
	}
	// local = 0.25 < 0.5: no reversal yet, nothing on its back.
	for _, f := range frame {
		if f.Back {
			t.Fatal("local < 0.5 must not flip backs")
		}
	}
	factor := math.Cos(math.Pi * 0.4)
	for i, f := range frame {
		for j, v := range f.Polygon {
			want := sheet.Width/2 + (state.Layers[i][j].X-sheet.Width/2)*factor
			if math.Abs(v.X-want) > 1e-9 {
				t.Fatalf("squeeze mismatch at part %d vertex %d", i, j)
			}
		}
	}
}

func TestUnfoldFrameReversesFold(t *testing.T) {
	steps := loadDart(t)
	sheet := testSheet()
	before, err := Replay(sheet, 2, steps)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	for _, p := range []float64{0, 0.3, 0.7, 1} {
		un, err := UnfoldFrameAnim(before, sheet, steps[2], p)
		if err != nil {
			t.Fatalf("unfold(%v): %v", p, err)
		}
		fwd, err := FoldFrameAnim(before, sheet, steps[2], 1-p)
		if err != nil {
			t.Fatalf("fold(%v): %v", 1-p, err)
		}
		if !polysClose(un, fwd, 1e-9) {
			t.Fatalf("unfold(%v) != fold(%v)", p, 1-p)
		}
	}
}

func TestWingOpeningFrameFades(t *testing.T) {
	steps := loadDart(t)
	sheet := testSheet()
	state, err := StateAtCursor(sheet, steps, Cursor{Step: 5})
	if err != nil {
		t.Fatalf("cursor: %v", err)
	}
	done, err := Replay(sheet, len(steps), steps)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if len(done.WingLayers) == 0 {
		t.Skip("dart replay exposes no wing layers; fade untestable here")
	}
	// The crease phase matches the plain fold frame.
	early, err := WingOpeningFrameAnim(state, sheet, steps[5], done.WingLayers, 0.3)
	if err != nil {
		t.Fatalf("early: %v", err)
	}
	plain, err := FoldFrameAnim(state, sheet, steps[5], 0.3/0.65)
	if err != nil {
		t.Fatalf("plain: %v", err)
	}
	if !polysClose(early, plain, 1e-9) {
		t.Fatal("p <= foldEnd must equal the fold frame")
	}
	// At completion only the opened wings remain, fully opaque, alternating backs.
	full, err := WingOpeningFrameAnim(state, sheet, steps[5], done.WingLayers, 1)
	if err != nil {
		t.Fatalf("full: %v", err)
	}
	if len(full) != len(done.WingLayers) {
		t.Fatalf("full has %d parts, want %d wings", len(full), len(done.WingLayers))
	}
	for i, f := range full {
		if f.Opacity != 1 || f.Back != (i%2 == 1) {
			t.Fatalf("wing %d = %+v, want opacity 1 back %v", i, f, i%2 == 1)
		}
	}
}
