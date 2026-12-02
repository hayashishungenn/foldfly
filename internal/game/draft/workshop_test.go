package draft

import (
	"testing"

	"foldfly/internal/fold"
)

func workshopSteps() []fold.FoldStep {
	tuple := func(ax, ay, bx, by float64) fold.FoldOperation {
		return fold.FoldOperation{FoldBoundary: fold.FoldBoundary{
			A: fold.FoldPoint{Tuple: []float64{ax, ay}},
			B: fold.FoldPoint{Tuple: []float64{bx, by}},
		}}
	}
	return []fold.FoldStep{
		{FoldOperation: tuple(0, 0, 1, 0)},
		{Unfold: true},
		{FoldOperation: tuple(0, 1, 1, 1), Operations: []fold.FoldOperation{tuple(0, 1, 1, 1), {FoldBoundary: fold.FoldBoundary{
			A: fold.FoldPoint{Tuple: []float64{0.5, 0}},
			B: fold.FoldPoint{Tuple: []float64{0.5, 1}},
		}, Flip: true}}},
	}
}

func TestNextCursor(t *testing.T) {
	steps := workshopSteps()
	if s, o := NextCursor(0, 0, steps); s != 1 || o != 0 {
		t.Fatalf("single-op advance: %d:%d", s, o)
	}
	// An unfold step advances as one cursor unit even without operations.
	if s, o := NextCursor(1, 0, steps); s != 2 || o != 0 {
		t.Fatalf("unfold advance: %d:%d", s, o)
	}
	if s, o := NextCursor(2, 0, steps); s != 2 || o != 1 {
		t.Fatalf("multi-op advance: %d:%d", s, o)
	}
	if s, o := NextCursor(2, 1, steps); s != 3 || o != 0 {
		t.Fatalf("step commit: %d:%d", s, o)
	}
	if s, o := NextCursor(9, 0, steps); s != 3 || o != 0 {
		t.Fatalf("overflow clamps: %d:%d", s, o)
	}
}

func TestPushUndoRedoHistory(t *testing.T) {
	h := CreateHistory()
	next := Snapshot{Step: 1, Edits: map[string]Edit{}}
	h = PushHistory(h, next)
	if h.Cursor.Step != 1 || len(h.UndoStack) != 1 || len(h.RedoStack) != 0 {
		t.Fatalf("push: %+v", h)
	}
	// An identical cursor leaves history untouched.
	same := PushHistory(h, Snapshot{Step: 1, SubOp: 0, Edits: map[string]Edit{}})
	if len(same.UndoStack) != 1 {
		t.Fatal("identical push must not grow the undo stack")
	}
	h = UndoHistory(h)
	if h.Cursor.Step != 0 || len(h.RedoStack) != 1 {
		t.Fatalf("undo: %+v", h)
	}
	h = RedoHistory(h)
	if h.Cursor.Step != 1 || len(h.RedoStack) != 0 || len(h.UndoStack) != 1 {
		t.Fatalf("redo: %+v", h)
	}
	// Empty-stack undo steps the cursor back (TS fallback).
	bare := History{Cursor: Snapshot{Step: 2, SubOp: 1, Edits: map[string]Edit{}}}
	bare = UndoHistory(bare)
	if bare.Cursor.Step != 2 || bare.Cursor.SubOp != 0 {
		t.Fatalf("subop fallback: %+v", bare.Cursor)
	}
	bare = UndoHistory(bare)
	if bare.Cursor.Step != 1 || bare.Cursor.SubOp != 0 {
		t.Fatalf("step fallback: %+v", bare.Cursor)
	}
}

func TestSnapshotAt(t *testing.T) {
	prev := Snapshot{Step: 0, SubOp: 0, Edits: map[string]Edit{}}
	edit := &Edit{Score: 0.8, Offset: &Offset{AX: 0.01}}
	// Folding forward keeps earlier edits and records the just-folded sub-op.
	next := SnapshotAt(prev, Snapshot{Step: 1, SubOp: 0}, edit)
	if next.Step != 1 || len(next.Edits) != 1 || next.Edits["0:0"].Score != 0.8 {
		t.Fatalf("forward: %+v", next)
	}
	// Moving back drops edits at or after the destination.
	back := SnapshotAt(next, Snapshot{Step: 0, SubOp: 0}, nil)
	if len(back.Edits) != 0 {
		t.Fatalf("backward keeps edits: %+v", back.Edits)
	}
	// No edit pointer: earlier edits survive the move.
	kept := SnapshotAt(prev, Snapshot{Step: 1, SubOp: 0}, nil)
	if len(kept.Edits) != len(prev.Edits) {
		t.Fatalf("edits lost: %+v", kept)
	}
}

func TestSnapshotAdjustments(t *testing.T) {
	s := Snapshot{Step: 1, Edits: map[string]Edit{
		"0:0": {Score: 0.5, Offset: &Offset{AX: 0.01, BY: -0.02}},
		"0:1": {Score: 0.9},
		"1:0": {Score: 0.4, Offset: &Offset{}},
	}}
	got := SnapshotAdjustments(s)
	if len(got) != 1 {
		t.Fatalf("offsets extracted: %+v", got)
	}
	o := got["0:0"]
	if o.AX != 0.01 || o.BY != -0.02 {
		t.Fatalf("offset values: %+v", o)
	}
}

func TestSnapshotQuality(t *testing.T) {
	steps := workshopSteps()
	// Step 1 is unfold (skipped), step 2 sub-op 1 is flip (skipped):
	// countable creases are 0:0 and 2:0.
	s := Snapshot{Edits: map[string]Edit{"0:0": {Score: 0.5}}}
	if q := SnapshotQuality(steps, s); q != (0.5+1)/2 {
		t.Fatalf("quality with one scored crease: %v", q)
	}
	// No scores at all: unrecorded sub-ops count as perfect.
	if q := SnapshotQuality(steps, Snapshot{}); q != 1 {
		t.Fatalf("unscored quality: %v", q)
	}
	// A program with no creases at all scores 1.
	blank := []fold.FoldStep{{Unfold: true}}
	if q := SnapshotQuality(blank, Snapshot{}); q != 1 {
		t.Fatalf("blank quality: %v", q)
	}
	// Scores clamp into [0,1].
	clamped := Snapshot{Edits: map[string]Edit{"0:0": {Score: 9}, "2:0": {Score: -2}}}
	if q := SnapshotQuality(steps, clamped); q != 0.5 {
		t.Fatalf("clamped quality: %v", q)
	}
}
