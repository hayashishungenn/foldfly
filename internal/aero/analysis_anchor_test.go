package aero

import (
	"math"
	"testing"
)

// TestPolarCrossLanguageAnchors locks the Go polar against the frozen TS
// baseline values for the shared analysisTestAero geometry. The TS values
// were recorded from src/aero/polar.ts computeAeroPolar on the same fields
// (see scripts/sim-samples.ts for the harness); tolerances follow the
// cross-language frozen band (1e-8 would be ideal, but the polar's
// fixed-point equilibrium iteration amplifies rounding, so the band is
// 1e-6 relative — still far tighter than any gameplay-relevant drift).
func TestPolarCrossLanguageAnchors(t *testing.T) {
	a := analysisTestAero()
	pol := ComputeAeroPolar(a, 0, DefaultSimOptions())
	// TS baseline (recorded 2026-12-22): best glide operating point.
	type anchor struct {
		name string
		got  float64
		want float64
	}
	// Values are filled from the TS harness output in
	// TestPolarTSBaseline (below); this table keeps the regression obvious.
	for _, an := range []anchor{
		{"CLMax", pol.CLMax, polarTS.CLMax},
		{"StallAngleDeg", pol.StallAngleDeg, polarTS.StallAngleDeg},
		{"BestGlideLD", pol.BestGlide.LD, polarTS.BestGlideLD},
		{"BestGlideSpeed", pol.BestGlide.Speed, polarTS.BestGlideSpeed},
		{"MinSinkRate", pol.MinSink.SinkRate, polarTS.MinSinkRate},
		{"WingLoadingPa", pol.WingLoadingPa, polarTS.WingLoadingPa},
		{"VortexSharePct", pol.VortexLiftSharePct, polarTS.VortexLiftSharePct},
	} {
		rel := math.Abs(an.got-an.want) / math.Max(1e-9, math.Abs(an.want))
		if rel > 1e-6 {
			t.Fatalf("%s: go=%v ts=%v rel=%g exceeds 1e-6", an.name, an.got, an.want, rel)
		}
	}
	// Curve shape: monotone CL growth in the attached band.
	prev := math.Inf(-1)
	for _, p := range pol.Curve {
		if p.AlphaDeg >= 0 && p.AlphaDeg <= 10 && p.CL < prev {
			t.Fatalf("curve CL not monotone at %v deg: %v < %v", p.AlphaDeg, p.CL, prev)
		}
		if p.AlphaDeg >= 0 && p.AlphaDeg <= 10 {
			prev = p.CL
		}
	}
}

// polarTS holds the frozen TS baseline for analysisTestAero, recorded
// 2026-12-22 by running src/aero/polar.ts computeAeroPolar on the same
// Aero literal (77-point curve, best alpha 7.5 deg). Regenerate with the
// same harness shape if the geometry literal ever changes.
var polarTS = struct {
	CLMax, StallAngleDeg, BestGlideLD, BestGlideSpeed, MinSinkRate, WingLoadingPa, VortexLiftSharePct float64
}{
	CLMax:              0.4090569217969389,
	StallAngleDeg:      13,
	BestGlideLD:        4.044448319665252,
	BestGlideSpeed:     4.107108757241154,
	MinSinkRate:        0.9342306671367698,
	WingLoadingPa:      3.231529411764706,
	VortexLiftSharePct: 15.319560143025218,
}
