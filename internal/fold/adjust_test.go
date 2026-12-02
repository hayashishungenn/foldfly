package fold

import (
	"math"
	"testing"
)

func TestNormalizeOffset(t *testing.T) {
	if _, ok := NormalizeOffset(CreaseOffset{AX: 0.01}); !ok {
		t.Fatal("valid offset rejected")
	}
	if _, ok := NormalizeOffset(CreaseOffset{AX: math.NaN()}); ok {
		t.Fatal("NaN offset accepted")
	}
	if _, ok := NormalizeOffset(CreaseOffset{AX: math.Inf(1)}); ok {
		t.Fatal("infinite offset accepted")
	}
	if _, ok := NormalizeOffset(CreaseOffset{AX: MaxCreaseOffset + 1e-4}); ok {
		t.Fatal("over-limit offset accepted")
	}
	// Within EPS_MATCH of the limit is accepted (TS: > MAX + EPS rejects).
	if _, ok := NormalizeOffset(CreaseOffset{AX: MaxCreaseOffset}); !ok {
		t.Fatal("at-limit offset rejected")
	}
	if _, ok := NormalizeOffset(CreaseOffset{}); ok {
		t.Fatal("all-zero offset accepted")
	}
	if _, ok := NormalizeOffset(CreaseOffset{AX: 1e-9}); ok {
		t.Fatal("negligible offset accepted")
	}
}

func tupleStep(ax, ay, bx, by float64) FoldStep {
	return FoldStep{FoldOperation: FoldOperation{
		FoldBoundary: FoldBoundary{A: FoldPoint{Tuple: []float64{ax, ay}}, B: FoldPoint{Tuple: []float64{bx, by}}},
	}}
}

func TestAdjustProgram(t *testing.T) {
	if out := AdjustProgram(nil, nil); out != nil {
		t.Fatal("nil program must stay nil")
	}
	prog := []FoldStep{tupleStep(0, 0, 1, 1), tupleStep(0.5, 0, 0.5, 1)}
	// No adjustments: the program is returned as-is.
	if out := AdjustProgram(prog, nil); &out[0] != &prog[0] {
		t.Fatal("program without adjustments must be returned as-is")
	}
	// Invalid entries are ignored and also yield the program as-is.
	ignored := Adjustments{AdjustmentKey(0, 0): {AX: 1}}
	if out := AdjustProgram(prog, ignored); &out[0] != &prog[0] {
		t.Fatal("program with only invalid offsets must be returned as-is")
	}
	// A valid offset shifts exactly the keyed step.
	out := AdjustProgram(prog, Adjustments{AdjustmentKey(1, 0): {AX: 0.01, BY: -0.02}})
	if len(out) != 2 {
		t.Fatalf("length changed: %d", len(out))
	}
	if out[0].A.Tuple[0] != 0 || out[0].B.Tuple[0] != 1 {
		t.Fatalf("unkeyed step changed: %+v", out[0])
	}
	if out[1].A.Tuple[0] != 0.51 || out[1].B.Tuple[1] != 0.98 {
		t.Fatalf("keyed step not shifted: %+v", out[1])
	}
	// The input program is never mutated.
	if prog[1].A.Tuple[0] != 0.5 {
		t.Fatal("input program mutated")
	}
}

func TestAdjustProgramOperations(t *testing.T) {
	step := FoldStep{Operations: []FoldOperation{
		{FoldBoundary: FoldBoundary{A: FoldPoint{Tuple: []float64{0, 0}}, B: FoldPoint{Tuple: []float64{1, 0}}}},
		{FoldBoundary: FoldBoundary{A: FoldPoint{Tuple: []float64{0, 1}}, B: FoldPoint{Tuple: []float64{1, 1}}}},
	}}
	prog := []FoldStep{step}
	out := AdjustProgram(prog, Adjustments{AdjustmentKey(0, 1): {BX: 0.02}})
	if len(out[0].Operations) != 2 {
		t.Fatalf("operations lost: %+v", out[0])
	}
	if out[0].Operations[0].B.Tuple[0] != 1 {
		t.Fatal("unkeyed sub-op changed")
	}
	if out[0].Operations[1].B.Tuple[0] != 1.02 {
		t.Fatalf("keyed sub-op not shifted: %+v", out[0].Operations[1])
	}
}

func TestAdjustProgramAffineAndBisector(t *testing.T) {
	affine := FoldStep{FoldOperation: FoldOperation{
		FoldBoundary: FoldBoundary{
			A: FoldPoint{Affine: &AffinePoint{X: [2]float64{0.5, 0}, Y: [2]float64{0, 0.5}, Offset: [2]float64{0.01, 0.02}}},
			B: FoldPoint{Tuple: []float64{1, 1}},
		},
	}}
	out := AdjustProgram([]FoldStep{affine}, Adjustments{AdjustmentKey(0, 0): {AX: 0.01, AY: 0.02}})
	// TS quirk parity: the affine width coefficient shifts, Y and the offset
	// stay, and dy is dropped.
	if out[0].A.Affine.X[0] != 0.51 || out[0].A.Affine.Y[1] != 0.5 || out[0].A.Affine.Offset[1] != 0.02 {
		t.Fatalf("affine shift diverged: %+v", out[0].A.Affine)
	}
	bis := FoldStep{FoldOperation: FoldOperation{
		FoldBoundary: FoldBoundary{
			A: FoldPoint{Bisector: &BisectorPoint{
				Vertex:  FoldPoint{Tuple: []float64{0, 0}},
				Through: FoldPoint{Tuple: []float64{1, 0}},
				Other:   FoldPoint{Tuple: []float64{0, 1}},
			}},
			B: FoldPoint{Tuple: []float64{1, 1}},
		},
	}}
	bout := AdjustProgram([]FoldStep{bis}, Adjustments{AdjustmentKey(0, 0): {AX: 0.01, AY: -0.01, BX: 0.02, BY: 0.03}})
	got := bout[0].A.Bisector
	if got.Vertex.Tuple[0] != 0.01 || got.Through.Tuple[1] != -0.01 || got.Other.Tuple[0] != 0.01 {
		t.Fatalf("bisector shift diverged: %+v", got)
	}
	if bout[0].B.Tuple[0] != 1.02 || bout[0].B.Tuple[1] != 1.03 {
		t.Fatalf("bisector B shift diverged: %+v", bout[0].B)
	}
}

func TestOffsetFromMiss(t *testing.T) {
	sheet := Sheet{Width: 0.21, Height: 0.297}
	key, o, ok := OffsetFromMiss(sheet, 2, 1, CreaseOffset{AX: 0.0021, AY: 0, BX: 0, BY: 0})
	if !ok || key != "2:1" {
		t.Fatalf("miss rejected: %v %v", key, o)
	}
	if math.Abs(o.AX-0.0021/0.21) > 1e-12 {
		t.Fatalf("AX wrong: %v", o.AX)
	}
	// Overshoot clamps to the limit (still true geometry).
	_, big, ok := OffsetFromMiss(sheet, 0, 0, CreaseOffset{AX: 10})
	if !ok || big.AX != MaxCreaseOffset {
		t.Fatalf("overshoot not clamped: %v %v", big, ok)
	}
	// A zero miss is a no-op.
	if _, _, ok := OffsetFromMiss(sheet, 0, 0, CreaseOffset{}); ok {
		t.Fatal("zero miss accepted")
	}
	// A partial miss on a zero span is NaN and rejected, exactly like the TS
	// Math.min chain (0/0 propagates through normalizeOffset).
	if _, _, ok := OffsetFromMiss(Sheet{}, 0, 0, CreaseOffset{AX: 1}); ok {
		t.Fatal("zero-span partial miss accepted")
	}
	// A full miss on a zero span overflows to the limit on every lane, like TS.
	full, lim, ok := OffsetFromMiss(Sheet{}, 0, 0, CreaseOffset{AX: 1, AY: -1, BX: 1, BY: -1})
	if !ok || full != "0:0" || lim.AX != MaxCreaseOffset || lim.AY != -MaxCreaseOffset ||
		lim.BX != MaxCreaseOffset || lim.BY != -MaxCreaseOffset {
		t.Fatalf("zero-span miss diverged: %v %v %v", full, lim, ok)
	}
}
