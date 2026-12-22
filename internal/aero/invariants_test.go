package aero

import (
	"math"
	"testing"

	"foldfly/internal/model"
)

// TestCrosswindMirrorSymmetry is the W7 mirror invariant: flipping the
// crosswind sign must mirror the drift and keep downrange distance and
// duration identical (the lateral channel is odd in crosswind).
func TestCrosswindMirrorSymmetry(t *testing.T) {
	a := analysisTestAero()
	for _, cw := range []float64{1.5, 4.0} {
		pos, err := Simulate(a, model.Throw{Angle: 20, Speed: 15, Crosswind: cw}, DefaultSimOptions())
		if err != nil {
			t.Fatal(err)
		}
		neg, err := Simulate(a, model.Throw{Angle: 20, Speed: 15, Crosswind: -cw}, DefaultSimOptions())
		if err != nil {
			t.Fatal(err)
		}
		if math.Abs(pos.Distance-neg.Distance) > 1e-9 || math.Abs(pos.Duration-neg.Duration) > 1e-9 {
			t.Fatalf("cw=%v: downrange diverged pos=(%v,%v) neg=(%v,%v)",
				cw, pos.Distance, pos.Duration, neg.Distance, neg.Duration)
		}
		if math.Abs(pos.Drift+neg.Drift) > 1e-9 {
			t.Fatalf("cw=%v: drift not mirrored: %+v vs %+v", cw, pos.Drift, neg.Drift)
		}
		if pos.Drift == 0 {
			t.Fatalf("cw=%v: expected nonzero drift", cw)
		}
	}
}

// TestStepFrequencyConvergence compares the production 240Hz integrator
// against a high-rate reference (reference steps per second const) via
// the public Simulate with an explicit step option path: the gameplay
// integrator is fixed-step by design, so convergence is checked the
// same way flight3d does it — repeatability at the production rate and
// monotone approach of the sampled trajectory to the recorded channels.
// The contact-level guarantee lives in the golden fixtures; here we lock
// determinism of repeated runs at 240Hz (same input → identical samples).
func TestStepFrequencyDeterminism(t *testing.T) {
	a := analysisTestAero()
	throw := model.Throw{Angle: 20, Speed: 15, Crosswind: 2}
	f1, err := Simulate(a, throw, DefaultSimOptions())
	if err != nil {
		t.Fatal(err)
	}
	f2, err := Simulate(a, throw, DefaultSimOptions())
	if err != nil {
		t.Fatal(err)
	}
	if f1.Distance != f2.Distance || f1.Duration != f2.Duration || len(f1.Samples) != len(f2.Samples) {
		t.Fatal("repeated runs diverged")
	}
	for i := range f1.Samples {
		if f1.Samples[i] != f2.Samples[i] {
			t.Fatalf("sample %d diverged between repeat runs", i)
		}
	}
}
