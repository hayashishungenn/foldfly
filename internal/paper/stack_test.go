package paper

import (
	"math"
	"testing"
)

func testProfile(t *testing.T) MaterialProfile {
	t.Helper()
	p, err := NewMaterialProfile(GradeCopy, 80)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestThicknessModel(t *testing.T) {
	p := testProfile(t)
	m := NewThicknessModel(p)
	assertSameBits(t, "single sheet", m.SingleSheetM, p.Thickness)
	if m.Compaction != DefaultCompaction || DefaultCompaction != 0.85 {
		t.Fatalf("unexpected compaction %g", m.Compaction)
	}
	layers := 4.0
	assertSameBits(t, "stack(4)", m.Stack(layers), layers*p.Thickness*DefaultCompaction)
	assertSameBits(t, "stack(3,1)", m.Stack(3, 1), 3*p.Thickness)
	assertSameBits(t, "local(4)", m.Local(layers), layers*p.Thickness*DefaultCompaction)
	for _, degenerate := range []float64{0, -3, 0.4} {
		assertSameBits(t, "stack degenerate", m.Stack(degenerate), p.Thickness*DefaultCompaction)
		assertSameBits(t, "local degenerate", m.Local(degenerate), p.Thickness*DefaultCompaction)
	}
	// Monotone in layer count.
	for _, n := range []float64{1, 2, 4, 8} {
		prev := m.Stack(n - 1)
		if n == 1 {
			prev = 0
		}
		if !(m.Stack(n) >= prev) {
			t.Errorf("stack thickness not monotone at n=%g", n)
		}
	}
}

func TestStructuralStiffness(t *testing.T) {
	p := testProfile(t)
	n := 4.0
	got := StructuralStiffnessOf(p, n)
	assertSameBits(t, "bonded", got.Bonded, math.Pow(n, 3)*p.BendingStiffnessMD)
	assertSameBits(t, "slip", got.Slip, n*p.BendingStiffnessMD)
	assertSameBits(t, "nominal", got.Nominal, math.Sqrt(got.Bonded*got.Slip))
	assertSameBits(t, "ratio", got.Ratio, n*n)
	if got.Assumption == "" {
		t.Error("missing assumption note")
	}
	if !(got.Slip <= got.Nominal && got.Nominal <= got.Bonded) {
		t.Errorf("stiffness bounds violated: %+v", got)
	}

	cd := StructuralStiffnessOf(p, n, CD)
	assertSameBits(t, "cd bonded", cd.Bonded, math.Pow(n, 3)*p.BendingStiffnessCD)
	assertSameBits(t, "cd slip", cd.Slip, n*p.BendingStiffnessCD)
	if !(cd.Bonded < got.Bonded) {
		t.Error("CD stiffness should be below MD stiffness")
	}

	// TS Math.round half-up then clamp to >= 1.
	if !math.IsNaN(StructuralStiffnessOf(p, math.NaN()).Bonded) {
		t.Error("NaN layer count should propagate like TS")
	}
	for _, layers := range []float64{-2, 0, 0.4, 1} {
		s := StructuralStiffnessOf(p, layers)
		assertSameBits(t, "rounded/clamped slip", s.Slip, p.BendingStiffnessMD)
	}
	s26 := StructuralStiffnessOf(p, 2.6)
	assertSameBits(t, "round 2.6 to 3", s26.Slip, 3*p.BendingStiffnessMD)

	previous := StructuralStiffnessOf(p, 1)
	for _, layers := range []float64{2, 3, 8} {
		current := StructuralStiffnessOf(p, layers)
		if !(current.Bonded > previous.Bonded && current.Slip > previous.Slip && current.Ratio > previous.Ratio) {
			t.Errorf("stiffness not increasing at n=%g", layers)
		}
		previous = current
	}
}

func TestCreaseThickness(t *testing.T) {
	for _, id := range []GradeID{GradeCopy, GradeLaser, GradeTissue} {
		p, err := NewMaterialProfile(id, 80)
		if err != nil {
			t.Fatal(err)
		}
		// minFoldRadius = 6t so the rounded-fold term reduces to t/2 here.
		assertSameBits(t, string(id)+" crease", CreaseThickness(p, 4), 4*p.Thickness+p.Thickness*0.5)
		assertSameBits(t, string(id)+" crease degenerate", CreaseThickness(p, 0), p.Thickness+p.Thickness*0.5)
		assertSameBits(t, string(id)+" crease fractional", CreaseThickness(p, 1.5), 1.5*p.Thickness+p.Thickness*0.5)
		if !(CreaseThickness(p, 4) > CreaseThickness(p, 1)) {
			t.Errorf("%s: crease thickness not increasing", id)
		}
	}
}
