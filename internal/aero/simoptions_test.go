package aero

import (
	"math"
	"testing"

	"foldfly/internal/model"
	"foldfly/internal/paper"
)

// SimOptions parity: the zero value means the gameplay baseline (shapeKeep 1),
// exactly like an omitted material in TS prepareSolver.
func TestSimulateDefaultOptionsParity(t *testing.T) {
	a := goldenAero(t, "suzanne", 100)
	in := model.Throw{Angle: 0, Speed: 28}
	base, err := Simulate(a, in, DefaultSimOptions())
	if err != nil {
		t.Fatal(err)
	}
	zero, err := Simulate(a, in, SimOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if base.Distance != zero.Distance || base.Duration != zero.Duration ||
		len(base.Samples) != len(zero.Samples) {
		t.Fatal("zero SimOptions diverged from DefaultSimOptions")
	}
	for i := range base.Samples {
		if base.Samples[i] != zero.Samples[i] {
			t.Fatalf("sample %d not bit-identical under zero SimOptions", i)
		}
	}
}

// The material channel must actually participate: a low-crispness grade
// changes the flight, while copy reproduces the frozen golden baseline.
func TestSimulateShapeKeepParticipates(t *testing.T) {
	a := goldenAero(t, "skyking", 80)
	in := model.Throw{Angle: 20, Speed: 8}
	base, err := Simulate(a, in, DefaultSimOptions())
	if err != nil {
		t.Fatal(err)
	}
	news, err := paper.ShapeKeepForGrade(paper.GradeNews)
	if err != nil {
		t.Fatal(err)
	}
	if news >= 1 {
		t.Fatalf("news shapeKeep %g, fixture assumption broken", news)
	}
	soft, err := Simulate(a, in, SimOptions{ShapeKeep: news})
	if err != nil {
		t.Fatal(err)
	}
	if soft.Distance == base.Distance && soft.Duration == base.Duration {
		t.Fatal("news-grade shapeKeep left the flight unchanged; channel is dead")
	}
	// shapeKeep only scales the empirical endurance/camber terms: the flight
	// stays finite and landed. (Sky King lives on endurance camber, so soft
	// paper shortens it several-fold — the same scaling TS produces from the
	// identical gate formula.)
	if math.IsNaN(soft.Distance) || !soft.Landed {
		t.Errorf("soft-paper flight degenerate: %+v", soft)
	}
}

// The min(1, .) clamp is data-independent: an above-unity shapeKeep behaves
// exactly like the baseline.
func TestSimulateShapeKeepClamp(t *testing.T) {
	a := goldenAero(t, "dart", 80)
	in := model.Throw{Angle: 20, Speed: 8}
	base, err := Simulate(a, in, DefaultSimOptions())
	if err != nil {
		t.Fatal(err)
	}
	clamped, err := Simulate(a, in, SimOptions{ShapeKeep: 2})
	if err != nil {
		t.Fatal(err)
	}
	if clamped.Distance != base.Distance || clamped.Duration != base.Duration ||
		len(clamped.Samples) != len(base.Samples) {
		t.Fatal("ShapeKeep > 1 not clamped to baseline")
	}
}

// Free-mode trim parity: dihedral shrinks the wing before simulation
// (TS trimAero), so a trimmed flight differs from baseAero.
func TestSimulateTrimParticipates(t *testing.T) {
	a := goldenAero(t, "dart", 80)
	in := model.Throw{Angle: 20, Speed: 8}
	base, err := Simulate(a, in, DefaultSimOptions())
	if err != nil {
		t.Fatal(err)
	}
	trimmed, err := paper.TrimAero(a, paper.TrimConfig{DihedralLeft: 10, DihedralRight: 10})
	if err != nil {
		t.Fatal(err)
	}
	if trimmed.Span >= a.Span || trimmed.WingArea >= a.WingArea {
		t.Fatal("trim did not shrink the wing")
	}
	tf, err := Simulate(trimmed, in, DefaultSimOptions())
	if err != nil {
		t.Fatal(err)
	}
	if tf.Distance == base.Distance {
		t.Error("trimmed flight identical to untrimmed; trim channel is dead")
	}
}
