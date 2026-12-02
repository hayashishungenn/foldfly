package fold

import (
	"math"
	"strings"
	"testing"
)

func testSheet() Sheet { return Sheet{Width: 0.21, Height: 0.297} }

func loadDart(t *testing.T) []FoldStep {
	t.Helper()
	steps, err := LoadPlaneSteps("dart")
	if err != nil {
		t.Fatalf("LoadPlaneSteps(dart): %v", err)
	}
	return steps
}

func TestStateAtCursorMatchesReplayAtBoundaries(t *testing.T) {
	steps := loadDart(t)
	sheet := testSheet()
	for step := 0; step <= len(steps); step++ {
		want, err := Replay(sheet, step, steps)
		if err != nil {
			t.Fatalf("Replay(%d): %v", step, err)
		}
		got, err := StateAtCursor(sheet, steps, Cursor{Step: step})
		if err != nil {
			t.Fatalf("StateAtCursor(%d): %v", step, err)
		}
		if !sameLayersGroups(want, got) {
			t.Fatalf("step %d: cursor state differs from replay", step)
		}
	}
}

func TestResolveInteractiveTargetDart(t *testing.T) {
	steps := loadDart(t)
	sheet := testSheet()

	// Step 2 has two valley sub-ops (TS e2e "第 2/2 侧" anchor).
	target, err := ResolveInteractiveTarget(sheet, steps, Cursor{Step: 2})
	if err != nil || target == nil {
		t.Fatalf("resolve step 2: %v", target)
	}
	if target.SubOpCount != 2 {
		t.Fatalf("SubOpCount = %d, want 2", target.SubOpCount)
	}
	if !strings.HasSuffix(target.Hint, "（第 1/2 侧）") {
		t.Fatalf("hint = %q, want 1/2 side suffix", target.Hint)
	}
	if !strings.HasPrefix(target.Hint, "拖动高亮纸角/纸边至金色目标点") {
		t.Fatalf("hint = %q, want valley base", target.Hint)
	}
	travel := math.Hypot(target.TargetPoint.X-target.GrabPoint.X, target.TargetPoint.Y-target.GrabPoint.Y)
	if math.Abs(target.SnapDistance-travel*0.25) > 1e-12 {
		t.Fatalf("snap %v != travel*0.25 %v", target.SnapDistance, travel*0.25)
	}
	wantRadius := math.Max(0.032, math.Min(sheet.Width, sheet.Height)*0.17)
	if math.Abs(target.GrabRadius-wantRadius) > 1e-12 {
		t.Fatalf("grab radius %v != %v", target.GrabRadius, wantRadius)
	}

	// Step 4 is a single mountain fold: no side suffix.
	mountain, err := ResolveInteractiveTarget(sheet, steps, Cursor{Step: 4})
	if err != nil || mountain == nil {
		t.Fatalf("resolve step 4: %v", mountain)
	}
	if mountain.Hint != "拖动高亮纸边向背面山折对折" {
		t.Fatalf("mountain hint = %q", mountain.Hint)
	}

	// Step 5 opens the wings on its last (only) sub-op.
	wing, err := ResolveInteractiveTarget(sheet, steps, Cursor{Step: 5})
	if err != nil || wing == nil {
		t.Fatalf("resolve step 5: %v", wing)
	}
	if !wing.IsWingOpen || wing.Hint != "拖动机翼外缘沿折痕折下并展开双翼" {
		t.Fatalf("wing target = %+v", wing)
	}

	// Step 1 is an unfold step.
	unfold, err := ResolveInteractiveTarget(sheet, steps, Cursor{Step: 1})
	if err != nil || unfold == nil {
		t.Fatalf("resolve step 1: %v", unfold)
	}
	if !unfold.IsUnfold || unfold.Hint != "拖动折好的纸边向反方向展开" {
		t.Fatalf("unfold target = %+v", unfold)
	}

	// Past-the-end cursor has nothing left to fold.
	done, err := ResolveInteractiveTarget(sheet, steps, Cursor{Step: len(steps)})
	if err != nil || done != nil {
		t.Fatalf("past-end = %v, %v; want nil, nil", done, err)
	}
}

func TestResolveInteractiveTargetFlip(t *testing.T) {
	steps, err := LoadPlaneSteps("mach5")
	if err != nil {
		t.Fatalf("LoadPlaneSteps(mach5): %v", err)
	}
	sheet := testSheet()
	target, err := ResolveInteractiveTarget(sheet, steps, Cursor{Step: 7})
	if err != nil || target == nil {
		t.Fatalf("resolve mach5 step 7: %v", target)
	}
	if !target.IsFlip || target.Hint != "水平拖动纸面将整张纸翻面" {
		t.Fatalf("flip target = %+v", target)
	}
	if math.Abs(target.SnapDistance-sheet.Width*0.2) > 1e-12 {
		t.Fatalf("flip snap %v != width*0.2", target.SnapDistance)
	}
	if math.Abs(target.GrabPoint.X-sheet.Width*0.82) > 1e-12 || math.Abs(target.TargetPoint.X-sheet.Width*0.18) > 1e-12 {
		t.Fatalf("flip grab/target = %v/%v", target.GrabPoint, target.TargetPoint)
	}
}

func TestIsGrabHit(t *testing.T) {
	steps := loadDart(t)
	target, err := ResolveInteractiveTarget(testSheet(), steps, Cursor{Step: 2})
	if err != nil || target == nil {
		t.Fatalf("resolve: %v", target)
	}
	if !IsGrabHit(target, target.GrabPoint) {
		t.Fatal("grab point itself should hit")
	}
	if IsGrabHit(target, Point{X: -1, Y: -1}) {
		t.Fatal("far-off-sheet point must miss")
	}
	if IsGrabHit(nil, Point{}) {
		t.Fatal("nil target must miss")
	}
}

func TestEvaluateDragCommitAndWrongDirection(t *testing.T) {
	steps := loadDart(t)
	target, err := ResolveInteractiveTarget(testSheet(), steps, Cursor{Step: 2})
	if err != nil || target == nil {
		t.Fatalf("resolve: %v", target)
	}
	start := target.GrabPoint

	landed := EvaluateDrag(target, start, target.TargetPoint)
	if !landed.ShouldCommit || landed.Status != DragSnapping {
		t.Fatalf("landing = %+v, want commit/snapping", landed)
	}
	if math.Abs(landed.Progress-1) > 0.08 {
		t.Fatalf("landing progress = %v, want ~1", landed.Progress)
	}

	// Pulling backwards past the -0.14 gate is a wrong-direction drag.
	dx := target.TargetPoint.X - target.GrabPoint.X
	dy := target.TargetPoint.Y - target.GrabPoint.Y
	back := EvaluateDrag(target, start, Point{X: start.X - dx*0.2, Y: start.Y - dy*0.2})
	if back.Status != DragWrongDirection || back.ShouldCommit {
		t.Fatalf("backward = %+v, want wrong-direction", back)
	}

	// A 70% pull along the guide commits through the progress gate.
	mid := EvaluateDrag(target, start, Point{X: start.X + dx*0.7, Y: start.Y + dy*0.7})
	if !mid.ShouldCommit || mid.Status != DragSnapping {
		t.Fatalf("70%% pull = %+v, want commit", mid)
	}

	// Holding still neither commits nor errors.
	hold := EvaluateDrag(target, start, start)
	if hold.ShouldCommit || hold.Status != DragDragging {
		t.Fatalf("hold = %+v, want dragging", hold)
	}
}

func TestFoldAccuracyBounds(t *testing.T) {
	steps := loadDart(t)
	target, err := ResolveInteractiveTarget(testSheet(), steps, Cursor{Step: 2})
	if err != nil || target == nil {
		t.Fatalf("resolve: %v", target)
	}
	if got := FoldAccuracy(target, target.GrabPoint, target.TargetPoint); math.Abs(got-1) > 1e-9 {
		t.Fatalf("exact landing accuracy = %v, want 1", got)
	}
	// A near miss (2mm past the target, as in the TS e2e drag) still scores ~1.
	near := Point{X: target.TargetPoint.X + 0.002, Y: target.TargetPoint.Y + 0.002}
	if got := FoldAccuracy(target, target.GrabPoint, near); got < 0.9 || got > 1 {
		t.Fatalf("near-miss accuracy = %v, want (0.9, 1]", got)
	}
	// Flips never score.
	mach5, err := LoadPlaneSteps("mach5")
	if err != nil {
		t.Fatalf("mach5: %v", err)
	}
	flip, err := ResolveInteractiveTarget(testSheet(), mach5, Cursor{Step: 7})
	if err != nil || flip == nil {
		t.Fatalf("resolve flip: %v", flip)
	}
	if got := FoldAccuracy(flip, flip.GrabPoint, flip.TargetPoint); got != 0 {
		t.Fatalf("flip accuracy = %v, want 0", got)
	}
}

func TestProgramFoldQualitySkips(t *testing.T) {
	program := []FoldStep{
		{FoldOperation: FoldOperation{Kind: "valley"}}, // step 0: normal crease
		{Unfold: true}, // step 1: unfold, never counts
		{FoldOperation: FoldOperation{Kind: "valley", Flip: true}},          // step 2: flip, never counts
		{Operations: []FoldOperation{{Kind: "valley"}, {Kind: "mountain"}}}, // step 3: two creases
	}
	if got := ProgramFoldQuality(program, nil); got != 1 {
		t.Fatalf("no scores = %v, want 1 (unscored counts as perfect)", got)
	}
	scores := map[string]float64{"0:0": 0.5, "3:0": 0, "3:1": 1}
	// (0.5 + 0 + 1) / 3: unfold and flip contribute nothing.
	if got := ProgramFoldQuality(program, scores); math.Abs(got-0.5) > 1e-12 {
		t.Fatalf("quality = %v, want 0.5", got)
	}
	// Scores clamp into [0, 1] like the TS Math.max/Math.min.
	clamped := ProgramFoldQuality(program[:1], map[string]float64{"0:0": 2})
	if clamped != 1 {
		t.Fatalf("clamped = %v, want 1", clamped)
	}
	// A program with no creases at all scores 1.
	if got := ProgramFoldQuality([]FoldStep{{Unfold: true}}, nil); got != 1 {
		t.Fatalf("creaseless = %v, want 1", got)
	}
}
