package aero

import (
	"math"
	"testing"

	"foldfly/internal/model"
)

// TestDragBreakdownConservation locks the W5 invariant: the three drag
// terms sum to q*CD, across attached, separated and corrected regimes.
func TestDragBreakdownConservation(t *testing.T) {
	a := analysisTestAero()
	ctx := PrepareSolver(a, "", false, DefaultSimOptions())
	for _, deg := range []float64{-10, -2, 0, 4, 10, 18, 30, 60} {
		st := PhysicsState{
			Position: Vec3{X: 0, Y: LAUNCH_HEIGHT_M, Z: 0},
			Velocity: Vec3{X: 8, Y: 0, Z: 1.5},
		}
		st.Attitude.Pitch = deg * math.Pi / 180
		st.Attitude.Yaw = 0.05
		sol := SolveAero(ctx, st, DefaultEnvironment())
		sum := sol.Drag.Base + sol.Drag.ZeroLift + sol.Drag.Induced
		want := sol.DynamicPressure * sol.CD
		scale := math.Max(1e-9, math.Abs(want))
		if rel := math.Abs(sum-want) / scale; rel > 1e-12 {
			t.Fatalf("alpha=%v deg: breakdown sum %v vs q*CD %v (rel %g) — %v", deg, sum, want, rel, sol)
		}
		if sol.Drag.Blend < -1e-12 || sol.Drag.Blend > 1+1e-12 {
			t.Fatalf("blend out of range: %v", sol.Drag.Blend)
		}
	}
}

// TestSolutionForceDecomposition checks the total force identity under a
// rolled state: |F|² == (lift - side terms)² form via component identity
// against the lift/drag directions is covered by the integrator telemetry
// tests; here we lock the zero-speed degenerate case.
func TestSolutionZeroSpeed(t *testing.T) {
	a := analysisTestAero()
	ctx := PrepareSolver(a, "", false, DefaultSimOptions())
	st := PhysicsState{Position: Vec3{Y: LAUNCH_HEIGHT_M}}
	sol := SolveAero(ctx, st, DefaultEnvironment())
	if sol.RelativeSpeed != 0 || sol.DynamicPressure != 0 {
		t.Fatalf("zero-speed state must have zero dynamic pressure: %+v", sol)
	}
	if sol.TotalAerodynamicForce != (Vec3{}) {
		t.Fatalf("zero-speed force must vanish: %+v", sol.TotalAerodynamicForce)
	}
}

// TestEnergyNonIncreasing is the still-air energy invariant over a full
// flight: specific energy at landing must not exceed the launch value.
func TestEnergyNonIncreasing(t *testing.T) {
	a := analysisTestAero()
	flight, err := Simulate(a, model.Throw{Angle: 20, Speed: 15}, DefaultSimOptions())
	if err != nil {
		t.Fatal(err)
	}
	if len(flight.Samples) < 2 {
		t.Fatal("flight produced too few samples")
	}
	e0 := GRAVITY*flight.Samples[0].Y + 0.5*(flight.Samples[0].VX*flight.Samples[0].VX+flight.Samples[0].VY*flight.Samples[0].VY+flight.Samples[0].VZ*flight.Samples[0].VZ)
	for i, s := range flight.Samples {
		e := GRAVITY*math.Max(0, s.Y) + 0.5*(s.VX*s.VX+s.VY*s.VY+s.VZ*s.VZ)
		if e > e0+1e-6 {
			t.Fatalf("sample %d energy %v exceeds launch %v (still air must not gain energy)", i, e, e0)
		}
	}
}
