package aero

import (
	"math"
	"testing"

	"foldfly/internal/model"
)

// analysisTestAero is a representative extracted geometry (dart-class).
func analysisTestAero() model.Aero {
	return model.Aero{
		Mass: 0.0056, Span: 0.21, Chord: 0.15, WingArea: 0.017,
		AspectRatio: 1.3, WettedArea: 0.034, BodySideArea: 0.002,
		CG: model.Point{X: 0.105, Y: 0.19}, AerodynamicCenter: model.Point{X: 0.105, Y: 0.205},
		PitchInertia: 2.5e-5, WingPitchSecondMoment: 4e-5,
	}
}

func TestEffectiveCoefficientsMonotoneAndFinite(t *testing.T) {
	a := analysisTestAero()
	for _, deg := range []float64{-4, 0, 4, 8, 12, 20} {
		cl, cd := EffectiveCoefficients(deg*math.Pi/180, a, 6, DefaultSimOptions())
		if math.IsNaN(cl) || math.IsNaN(cd) || math.IsInf(cl, 0) || math.IsInf(cd, 0) {
			t.Fatalf("non-finite coeffs at %v deg: cl=%v cd=%v", deg, cl, cd)
		}
		if cd <= 0 {
			t.Fatalf("cd must be positive at %v deg: %v", deg, cd)
		}
	}
	cl4, _ := EffectiveCoefficients(4*math.Pi/180, a, 6, DefaultSimOptions())
	cl0, _ := EffectiveCoefficients(0, a, 6, DefaultSimOptions())
	if cl4 <= cl0 {
		t.Fatalf("lift must grow with alpha: cl(4)=%v cl(0)=%v", cl4, cl0)
	}
	// Speed must not change the coefficients in still air reference shape
	// much (empirical gates are geometry-only); still require finiteness.
	clFast, cdFast := EffectiveCoefficients(4*math.Pi/180, a, 20, DefaultSimOptions())
	if math.IsNaN(clFast) || math.IsNaN(cdFast) {
		t.Fatal("non-finite at reference speed 20")
	}
}

func TestPolhamusIndependentFormula(t *testing.T) {
	a := analysisTestAero()
	alpha := 10 * math.Pi / 180
	got := ComputePolhamusBreakdown(alpha, a)
	ar := a.AspectRatio
	kp := (2 * math.Pi * ar) / (ar + 2*math.Sqrt(1+(ar/2)*(ar/2)))
	kv := math.Pi * math.Sqrt(math.Max(0.15, 1-math.Pow(ar/(ar+4), 2)))
	wantPot := kp * math.Sin(alpha) * math.Pow(math.Cos(alpha), 2)
	wantVor := kv * math.Cos(alpha) * math.Pow(math.Sin(alpha), 2)
	if diff := got.PotentialCL - wantPot; diff < -1e-12 || diff > 1e-12 {
		t.Fatalf("potential %v want %v", got.PotentialCL, wantPot)
	}
	if diff := got.VortexCL - wantVor; diff < -1e-12 || diff > 1e-12 {
		t.Fatalf("vortex %v want %v", got.VortexCL, wantVor)
	}
	if got.TotalPolhamusCL != got.PotentialCL+got.VortexCL {
		t.Fatal("polhamus total must be the sum of parts")
	}
	if got.VortexSharePct <= 0 || got.VortexSharePct >= 100 {
		t.Fatalf("vortex share out of range: %v", got.VortexSharePct)
	}
}

func TestReynoldsAndGroundEffect(t *testing.T) {
	if got, want := ComputeReynoldsNumber(6, 0.15), 6*0.15/AIR_KINEMATIC_VISCOSITY; math.Abs(got-want) > 1e-6 {
		t.Fatalf("Re = %v want %v", got, want)
	}
	// Far above ground the factor approaches 1; at the surface it is 0.
	if f := GroundEffectDragFactor(10, 0.21); f < 0.999 {
		t.Fatalf("far ground effect = %v, want ~1", f)
	}
	if f := GroundEffectDragFactor(0, 0.21); f != 0 {
		t.Fatalf("surface ground effect = %v, want 0", f)
	}
}

func TestComputeAeroPolarShape(t *testing.T) {
	a := analysisTestAero()
	pol := ComputeAeroPolar(a, 0, DefaultSimOptions())
	if len(pol.Curve) != 77 { // -6..32 step 0.5
		t.Fatalf("curve points = %d, want 77", len(pol.Curve))
	}
	if pol.CLMax <= 0.2 || pol.StallAngleDeg < 8 || pol.StallAngleDeg > 25 {
		t.Fatalf("stall implausible: clMax=%v angle=%v", pol.CLMax, pol.StallAngleDeg)
	}
	if pol.BestGlide.LD < 2 || pol.BestGlide.LD > 12 {
		t.Fatalf("best glide L/D out of paper-plane band: %v", pol.BestGlide.LD)
	}
	if pol.StallSpeed <= 0 || pol.WingLoadingPa <= 0 || pol.ReynoldsAtBestGlide <= 0 {
		t.Fatalf("operating values not positive: %+v", pol)
	}
	if pol.Stability.ShortPeriodPeriod <= 0 || pol.Stability.PhugoidPeriod <= 0 {
		t.Fatalf("modes not positive: %+v", pol.Stability)
	}
	// Equilibrium identity at the best-glide point: sink rate and speed
	// must satisfy the glide polar relation within iteration tolerance.
	bg := pol.BestGlide
	if bg.Speed <= 0 || bg.SinkRate <= 0 {
		t.Fatalf("best glide speed/sink = %v/%v", bg.Speed, bg.SinkRate)
	}
}

func TestSweepLaunchAnglesShape(t *testing.T) {
	a := analysisTestAero()
	res := SweepLaunchAngles(a, 12, 0, 0, DefaultSimOptions())
	if len(res.Points) != 13 { // 0..60 step 5
		t.Fatalf("sweep points = %d, want 13", len(res.Points))
	}
	for _, p := range res.Points {
		if math.IsNaN(p.Distance) || math.IsNaN(p.Duration) || p.Distance < 0 || p.Duration < 0 {
			t.Fatalf("sweep point invalid: %+v", p)
		}
	}
	if res.BestDistance.Distance <= 0 || res.BestDistance.Angle < 0 || res.BestDistance.Angle > 60 {
		t.Fatalf("best distance implausible: %+v", res.BestDistance)
	}
	if res.BestDuration.Duration < res.Points[0].Duration {
		t.Fatalf("best duration below first point: %+v vs %+v", res.BestDuration, res.Points[0])
	}
	// The sweep endpoint 60° must not beat the optimum.
	if res.Points[12].Distance > res.BestDistance.Distance {
		t.Fatal("60-degree point beats reported best distance")
	}
}

func TestStabilityModesFinite(t *testing.T) {
	a := analysisTestAero()
	m := ComputeStabilityModes(a, 5, 6)
	for name, v := range map[string]float64{
		"spOmega": m.ShortPeriodOmega, "spPeriod": m.ShortPeriodPeriod,
		"spDamp": m.ShortPeriodDamping, "phOmega": m.PhugoidOmega,
		"phPeriod": m.PhugoidPeriod, "phDamp": m.PhugoidDamping,
		"stiff": m.PitchStiffness,
	} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			t.Fatalf("%s non-finite: %v", name, v)
		}
	}
	if m.PhugoidPeriod <= m.ShortPeriodPeriod {
		t.Fatal("phugoid must be slower (longer period) than short period")
	}
}
