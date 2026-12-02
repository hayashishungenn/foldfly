package paper

import (
	"math"
	"testing"
)

// TS parity: shapeKeep = min(1, crispness/crispness(copy)) from the simOptions
// material channel (src/aero/solver.ts prepareSolver).
func TestShapeKeepForGrade(t *testing.T) {
	got, err := ShapeKeepForGrade(GradeCopy)
	if err != nil {
		t.Fatal(err)
	}
	if got != 1 {
		t.Errorf("copy shapeKeep = %g, want exactly 1", got)
	}
	seen := map[float64]bool{}
	for _, grade := range Grades {
		sk, err := ShapeKeepForGrade(grade.ID)
		if err != nil {
			t.Errorf("%s: %v", grade.ID, err)
			continue
		}
		if math.IsNaN(sk) || sk <= 0 || sk > 1 {
			t.Errorf("%s: shapeKeep %g outside (0,1]", grade.ID, sk)
		}
		seen[sk] = true
	}
	if len(seen) < 2 {
		t.Error("all grades map to the same shapeKeep; material channel is dead")
	}
	// Low-stiffness grades must actually gate the empirical terms down.
	// (crisp values: copy 0.784, laser 0.904, coated 0.74, origami 0.588,
	// news 0.5, kraft 0.64, writing 0.744, tissue 0.444 — only laser
	// exceeds copy and clamps.)
	for _, id := range []GradeID{GradeNews, GradeTissue, GradeKraft, GradeOrigami} {
		sk, err := ShapeKeepForGrade(id)
		if err != nil {
			t.Fatal(err)
		}
		if sk >= 1 {
			t.Errorf("%s: shapeKeep %g, want < 1", id, sk)
		}
	}
	// High-stiffness grades clamp at 1, never above.
	for _, id := range []GradeID{GradeLaser} {
		sk, err := ShapeKeepForGrade(id)
		if err != nil {
			t.Fatal(err)
		}
		if sk != 1 {
			t.Errorf("%s: shapeKeep %g, want clamped 1", id, sk)
		}
	}
}

func TestShapeKeepForGradeUnknown(t *testing.T) {
	// TS paperGrade throws on unknown grades; Go must surface an error,
	// never silently fall back to copy.
	for _, id := range []GradeID{"", "gold", "COPY"} {
		if _, err := ShapeKeepForGrade(id); err == nil {
			t.Errorf("grade %q accepted", id)
		}
	}
}
