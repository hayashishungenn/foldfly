//go:build js && wasm

package main

import (
	"fmt"
	"math"

	"foldfly/internal/aero"
	flightpkg "foldfly/internal/flight"
	"foldfly/internal/game"
	"foldfly/internal/model"
	"foldfly/internal/render2d"
	"foldfly/internal/ui"
)

// Stage 5 wiring: the analysis layer (internal/aero/analysis.go) feeds the
// already-implemented render2d HUD/inset drawing. Everything here derives
// from the flight's own samples and the frozen Prepared geometry; nothing
// re-solves physics for display (TS diagnostics.ts parity).

func clampF(v, lo, hi float64) float64 { return math.Min(hi, math.Max(lo, v)) }

// flightTelemetryAt interpolates one telemetry snapshot at elapsed t from
// the recorded samples, exactly like diagnostics.ts telemetryAt: recorded
// velocity/alpha/coefficients win, finite-difference only as the legacy
// fallback for archives that predate recorded channels. The Go integrator
// always records them, so the fallback is defensive only.
func flightTelemetryAt(flight aero.Flight, a model.Aero, launch game.Throw, t float64, finished bool) *render2d.Telemetry {
	samples := flight.Samples
	if len(samples) == 0 {
		return nil
	}
	target := clampF(t, 0, flight.Duration)
	idx := 0
	for idx+1 < len(samples) && samples[idx+1].T < target {
		idx++
	}
	s0 := samples[idx]
	s1 := samples[min(len(samples)-1, idx+1)]
	span := math.Max(1e-6, s1.T-s0.T)
	f := 0.0
	if s1.T > s0.T {
		f = clampF((target-s0.T)/span, 0, 1)
	}
	lerp := func(a, b float64) float64 { return a + (b-a)*f }
	vx := lerp(s0.VX, s1.VX)
	vy := lerp(s0.VY, s1.VY)
	pitch := lerp(s0.Pitch, s1.Pitch)
	airSpeed := lerp(s0.AirSpeed, s1.AirSpeed)
	cl := lerp(s0.CL, s1.CL)
	cd := lerp(s0.CD, s1.CD)
	q := lerp(s0.Q, s1.Q)
	alpha := lerp(s0.Alpha, s1.Alpha)
	if airSpeed <= 0 {
		airSpeed = math.Hypot(vx-launch.Wind, vy)
	}
	if q <= 0 {
		q = 0.5 * aero.AIR_DENSITY * airSpeed * airSpeed * a.WingArea
	}
	groundSpeed := math.Hypot(vx, vy)
	// Relative-wind unit (2D projection; Go samples carry no 3D force
	// directions, matching the TS legacy-degraded fallback).
	wx, wy := math.Cos(pitch), math.Sin(pitch)
	if airSpeed > 1e-4 {
		wx = (vx - launch.Wind) / airSpeed
		wy = vy / airSpeed
	}
	liftSigned := cl * q
	liftSign := 1.0
	if liftSigned < 0 {
		liftSign = -1
	}
	liftMag := math.Abs(liftSigned)
	dragMag := cd * q
	weight := a.Mass * aero.GRAVITY
	loadFactor := 0.0
	if weight > 1e-6 {
		loadFactor = liftSigned / weight
	}
	ld := 0.0
	if cd > 1e-5 {
		ld = cl / cd
	}
	velDir := render2d.Point{X: math.Cos(pitch), Y: math.Sin(pitch)}
	if groundSpeed > 1e-4 {
		velDir = render2d.Point{X: vx / groundSpeed, Y: vy / groundSpeed}
	}
	return &render2d.Telemetry{
		T:                  target,
		AirSpeed:           airSpeed,
		AlphaDeg:           alpha * 180 / math.Pi,
		PitchDeg:           pitch * 180 / math.Pi,
		Reynolds:           aero.ComputeReynoldsNumber(airSpeed, a.Chord),
		LiftToDrag:         ld,
		LoadFactor:         loadFactor,
		VortexLiftSharePct: aero.ComputePolhamusBreakdown(alpha, a).VortexSharePct,
		CD:                 cd,
		CL:                 cl,
		Lift:               liftMag,
		Drag:               dragMag,
		Weight:             weight,
		Speed:              groundSpeed,
		LiftDir:            render2d.Point{X: -wy * liftSign, Y: wx * liftSign},
		DragDir:            render2d.Point{X: -wx, Y: -wy},
		VelocityDir:        velDir,
		Finished:           finished,
	}
}

// polarCacheKey fingerprints the extracted geometry the polar derives
// from. Two flights of the same folded plane on the same paper share one
// polar; any geometry change re-keys.
func polarCacheKey(a model.Aero) string {
	return fmt.Sprintf("%.9g|%.9g|%.9g|%.9g|%.9g|%.9g|%.9g|%.9g",
		a.Mass, a.Span, a.Chord, a.WingArea, a.AspectRatio,
		a.AerodynamicCenter.Y, a.CG.Y, a.PitchInertia)
}

// flightPolarOf returns the polar curve for the current flight's prepared
// geometry, computed once per geometry fingerprint. The launch wind feeds
// the wind-corrected best glide only.
func (c *controller) flightPolarOf(prepared flightpkg.Prepared, wind float64) *render2d.PolarCurve {
	key := polarCacheKey(prepared.Aero) + "|" + fmt.Sprintf("%.6g", wind)
	if c.polarCacheKey == key && c.polarCache != nil {
		return c.polarCache
	}
	pol := aero.ComputeAeroPolar(prepared.Aero, wind, prepared.Options)
	pts := make([]render2d.PolarPoint, 0, len(pol.Curve))
	byAlpha := make(map[float64]render2d.PolarPoint, len(pol.Curve))
	for _, p := range pol.Curve {
		pt := render2d.PolarPoint{AlphaDeg: p.AlphaDeg, CD: p.CD, CL: p.CL}
		pts = append(pts, pt)
		byAlpha[p.AlphaDeg] = pt
	}
	curve := &render2d.PolarCurve{
		Curve:          pts,
		BestGlide:      byAlpha[pol.BestGlide.AlphaDeg],
		MinSink:        byAlpha[pol.MinSink.AlphaDeg],
		BestGlideLD:    pol.BestGlide.LD,
		BestGlideSpeed: pol.BestGlide.Speed,
		MinSinkRate:    pol.MinSink.SinkRate,
		CLMax:          pol.CLMax,
		ShortPeriod:    pol.Stability.ShortPeriodPeriod,
		Phugoid:        pol.Stability.PhugoidPeriod,
	}
	c.polarCacheKey = key
	c.polarCache = curve
	return curve
}

// aeroDeepView assembles the deep-analysis view model from the frozen
// prepared geometry. Phases and sweep stay empty until their Go ports land;
// the report renders the polar block alone in that case.
func aeroDeepView(prepared flightpkg.Prepared, wind float64, planeID string) ui.AeroDeepInput {
	pol := aero.ComputeAeroPolar(prepared.Aero, wind, prepared.Options)
	op := func(p aero.PolarOperatingPoint) ui.PolarOperatingPoint {
		cd := 0.0
		for _, cp := range pol.Curve {
			if cp.AlphaDeg == p.AlphaDeg {
				cd = cp.CD
				break
			}
		}
		return ui.PolarOperatingPoint{AlphaDeg: p.AlphaDeg, CL: p.CL, CD: cd, LD: p.LD, Speed: p.Speed, SinkRate: p.SinkRate}
	}
	return ui.AeroDeepInput{
		Polar: ui.AeroPolarView{
			BestGlide:           op(pol.BestGlide),
			MinSink:             op(pol.MinSink),
			StallAngleDeg:       pol.StallAngleDeg,
			ClMax:               pol.CLMax,
			StallSpeed:          pol.StallSpeed,
			ReynoldsAtBestGlide: pol.ReynoldsAtBestGlide,
			VortexLiftSharePct:  pol.VortexLiftSharePct,
			Stability: ui.StabilityModes{
				ShortPeriodPeriod:  pol.Stability.ShortPeriodPeriod,
				ShortPeriodDamping: pol.Stability.ShortPeriodDamping,
				PhugoidPeriod:      pol.Stability.PhugoidPeriod,
				PhugoidDamping:     pol.Stability.PhugoidDamping,
			},
			Span: prepared.Aero.Span,
		},
		PlaneID: planeID,
	}
}

// flightEnergyOf builds the specific-energy profile from the recorded
// samples (TS polar.ts analyzeTrajectoryPhases first half).
func flightEnergyOf(flight aero.Flight, launch game.Throw) *render2d.EnergyProfile {
	samples := flight.Samples
	if len(samples) == 0 {
		return nil
	}
	y0 := samples[0].Y
	initial := aero.GRAVITY*y0 + 0.5*(launch.Speed*launch.Speed)
	points := make([]render2d.EnergyPoint, 0, len(samples))
	peakIdx := 0
	for i, s := range samples {
		es := aero.GRAVITY*math.Max(0, s.Y) + 0.5*(s.VX*s.VX+s.VY*s.VY)
		points = append(points, render2d.EnergyPoint{T: s.T, X: s.X, Y: s.Y, SpecificEnergy: es})
		if s.Y > samples[peakIdx].Y {
			peakIdx = i
		}
	}
	peak := points[peakIdx]
	potentialConversion := 0.0
	initialKinetic := 0.5 * launch.Speed * launch.Speed
	if initialKinetic > 1e-4 {
		potentialConversion = math.Min(100, math.Max(0, aero.GRAVITY*(peak.Y-y0))/initialKinetic*100)
	}
	climbLoss := 0.0
	if initial > 1e-4 {
		climbLoss = math.Max(0, (initial-peak.SpecificEnergy)/initial*100)
	}
	return &render2d.EnergyProfile{
		Points: points, InitialSpecificEnergy: initial,
		PotentialConversionPct: potentialConversion, ClimbDragLossPct: climbLoss,
	}
}
