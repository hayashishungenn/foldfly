package aero

import (
	"math"

	"foldfly/internal/model"
)

// This file ports the TS analysis layer (src/aero/polar.ts) to Go. Every
// coefficient comes from the same SolveAero the integrator uses: the
// analysis layer never maintains a second polar or gate implementation.
// Costs are paid per Prepared geometry; callers cache by flight digest.

// PolarPoint is one point of the computed polar curve.
type PolarPoint struct {
	AlphaDeg         float64
	CL               float64
	CD               float64
	LD               float64
	EnduranceFactor  float64
	EquilibriumSpeed float64
	HorizontalSpeed  float64
	SinkRate         float64
	GroundGlideRatio float64
}

// PolarOperatingPoint is one operating point of the polar (best glide etc.).
type PolarOperatingPoint struct {
	AlphaDeg float64
	CL       float64
	CD       float64
	LD       float64
	Speed    float64
	SinkRate float64
	GammaDeg float64
}

// StabilityModes holds the longitudinal dynamic modes (Stengel reference).
type StabilityModes struct {
	ShortPeriodOmega   float64
	ShortPeriodPeriod  float64
	ShortPeriodDamping float64
	PhugoidOmega       float64
	PhugoidPeriod      float64
	PhugoidDamping     float64
	PitchStiffness     float64
}

// AeroPolar is the complete polar analysis result.
type AeroPolar struct {
	Curve               []PolarPoint
	BestGlide           PolarOperatingPoint
	WindBestGlide       PolarOperatingPoint
	MinSink             PolarOperatingPoint
	StallAngleDeg       float64
	CLMax               float64
	StallSpeed          float64
	WingLoadingPa       float64
	ReynoldsAtBestGlide float64
	VortexLiftSharePct  float64
	Stability           StabilityModes
}

// EffectiveCoefficients evaluates the steady reference coefficients at a
// flight condition: fixed horizontal attitude at launch height, zero
// angular velocity, still air. It is NOT the instantaneous unsteady force
// of a sample (that comes from the integrator's own solve). TS parity:
// polar.ts effectiveCoefficients.
func EffectiveCoefficients(alpha float64, a model.Aero, speed float64, opts SimOptions) (float64, float64) {
	return EffectiveCoefficientsCtx(PrepareSolver(a, "", false, opts), alpha, speed)
}

// EffectiveCoefficientsCtx is EffectiveCoefficients with a prepared solver
// context, so sweeps do not rebuild the gates per point.
func EffectiveCoefficientsCtx(ctx SolverContext, alpha float64, speed float64) (float64, float64) {
	if speed < 0 {
		speed = 0
	}
	st := PhysicsState{
		Position: Vec3{X: 0, Y: LAUNCH_HEIGHT_M, Z: 0},
		Velocity: Vec3{X: speed, Y: 0, Z: 0},
	}
	st.Attitude.Pitch = alpha
	sol := SolveAero(ctx, st, DefaultEnvironment())
	return sol.CL, sol.CD
}

// ComputeReynoldsNumber returns Re = V*c/nu in standard sea-level air.
func ComputeReynoldsNumber(airSpeed float64, chord float64) float64 {
	return math.Max(0, airSpeed) * math.Max(1e-4, chord) / AIR_KINEMATIC_VISCOSITY
}

// PolhamusBreakdown is the leading-edge suction analogy split (NASA TN
// D-3767): potential-flow lift vs leading-edge vortex lift.
type PolhamusBreakdown struct {
	PotentialCL     float64
	VortexCL        float64
	TotalPolhamusCL float64
	VortexSharePct  float64
}

// ComputePolhamusBreakdown mirrors polar.ts computePolhamusBreakdown.
func ComputePolhamusBreakdown(alphaRad float64, a model.Aero) PolhamusBreakdown {
	ar := math.Max(0.2, a.AspectRatio)
	kp := (2 * math.Pi * ar) / (ar + 2*math.Sqrt(1+math.Pow(ar/2, 2)))
	kv := math.Pi * math.Sqrt(math.Max(0.15, 1-math.Pow(ar/(ar+4), 2)))
	sinA := math.Sin(alphaRad)
	cosA := math.Cos(alphaRad)
	potential := kp * sinA * cosA * cosA
	vortex := sign(sinA) * kv * cosA * sinA * sinA
	denom := math.Abs(potential) + math.Abs(vortex)
	share := 0.0
	if denom > 1e-6 {
		share = math.Abs(vortex) / denom * 100
	}
	return PolhamusBreakdown{
		PotentialCL:     potential,
		VortexCL:        vortex,
		TotalPolhamusCL: potential + vortex,
		VortexSharePct:  share,
	}
}

// GroundEffectDragFactor is the McCormick/Wieselsberger induced-drag
// reduction factor phi(h/b) = (16h/b)^2 / (1 + (16h/b)^2). Display-only.
func GroundEffectDragFactor(heightM float64, spanM float64) float64 {
	hb := math.Max(0, heightM) / math.Max(0.02, spanM)
	term := 16 * hb
	return (term * term) / (1 + term*term)
}

// ComputeStabilityModes derives the longitudinal dynamic modes from the
// extracted geometry (Stengel, Flight Dynamics). Pure geometry in, modes out.
func ComputeStabilityModes(a model.Aero, speed float64, maxLD float64) StabilityModes {
	v := math.Max(1.5, speed)
	slope := (2 * math.Pi * a.AspectRatio) / (a.AspectRatio + 2)
	lever := math.Max(0, a.AerodynamicCenter.Y-a.CG.Y)
	qS := 0.5 * AIR_DENSITY * v * v * a.WingArea
	mAlpha := (qS * slope * lever) / math.Max(1e-9, a.PitchInertia)
	mQ := (qS * slope * a.WingPitchSecondMoment) / (v * math.Max(1e-9, a.PitchInertia))
	shortOmega := math.Sqrt(math.Max(0.01, mAlpha))
	phugoidOmega := (GRAVITY * math.Sqrt2) / v
	return StabilityModes{
		ShortPeriodOmega:   shortOmega,
		ShortPeriodPeriod:  (2 * math.Pi) / shortOmega,
		ShortPeriodDamping: mQ / (2 * shortOmega),
		PhugoidOmega:       phugoidOmega,
		PhugoidPeriod:      (2 * math.Pi) / phugoidOmega,
		PhugoidDamping:     1 / (math.Sqrt2 * math.Max(1, maxLD)),
		PitchStiffness:     mAlpha,
	}
}

// LaunchSweepPoint is one swept launch angle's outcome.
type LaunchSweepPoint struct {
	Angle    float64
	Distance float64
	Duration float64
	Height   float64
}

// LaunchSweepResult holds the sweep and its two optima.
type LaunchSweepResult struct {
	Points       []LaunchSweepPoint
	BestDistance LaunchSweepPoint
	BestDuration LaunchSweepPoint
}

// SweepLaunchAngles simulates launch angles 0°..60° in 5° steps at the
// given speed and wind through the same Simulate the integrator uses
// (polar.ts sweepLaunchAngles parity). Crosswind and solver options come
// from the prepared flight, so the sweep describes the flown geometry.
func SweepLaunchAngles(a model.Aero, speed float64, wind float64, crosswind float64, opts SimOptions) LaunchSweepResult {
	points := make([]LaunchSweepPoint, 0, 13)
	for angle := 0.0; angle <= 60; angle += 5 {
		res, err := Simulate(a, model.Throw{Angle: angle, Speed: speed, Wind: wind, Crosswind: crosswind}, opts)
		if err != nil {
			points = append(points, LaunchSweepPoint{Angle: angle})
			continue
		}
		points = append(points, LaunchSweepPoint{Angle: angle, Distance: res.Distance, Duration: res.Duration, Height: res.Height})
	}
	best := points[0]
	bestDur := points[0]
	for _, p := range points[1:] {
		if p.Distance > best.Distance {
			best = p
		}
		if p.Duration > bestDur.Duration {
			bestDur = p
		}
	}
	return LaunchSweepResult{Points: points, BestDistance: best, BestDuration: bestDur}
}

// ComputeAeroPolar builds the full polar: two-step fixed-point equilibrium
// speed per incidence, best glide (max L/D), wind-corrected best glide
// (max ground glide ratio), minimum sink (max CL^1.5/CD implicitly via
// sink rate) and stall. Mirrors polar.ts computeAeroPolar step for step.
func ComputeAeroPolar(a model.Aero, wind float64, opts SimOptions) AeroPolar {
	ctx := PrepareSolver(a, "", false, opts)
	wingLoading := (a.Mass * GRAVITY) / math.Max(1e-6, a.WingArea)
	refNomSpeed := math.Sqrt((2 * wingLoading) / (AIR_DENSITY * 0.55))
	curve := make([]PolarPoint, 0, 77)
	clMax := 0.1
	stallAngleDeg := 14.0
	for deg := -6.0; deg <= 32.0; deg += 0.5 {
		rad := deg * math.Pi / 180
		estV := refNomSpeed
		for iter := 0; iter < 2; iter++ {
			cl, cd := EffectiveCoefficientsCtx(ctx, rad, estV)
			cR := math.Hypot(cl, cd)
			if cl > 0.02 && cR > 0.02 {
				estV = math.Sqrt((2 * wingLoading) / (AIR_DENSITY * cR))
			}
		}
		cl, cd := EffectiveCoefficientsCtx(ctx, rad, estV)
		if cl > clMax && deg <= 25 {
			clMax = cl
			stallAngleDeg = deg
		}
		cR := math.Hypot(math.Max(0.01, cl), cd)
		ld := 0.0
		if cd > 1e-5 {
			ld = cl / cd
		}
		endurance := 0.0
		if cl > 0 && cd > 1e-5 {
			endurance = math.Pow(cl, 1.5) / cd
		}
		equilibriumSpeed := refNomSpeed * 2
		horizontalSpeed := equilibriumSpeed
		sinkRate := equilibriumSpeed * 0.5
		if cl > 0.03 {
			equilibriumSpeed = math.Sqrt((2 * wingLoading) / (AIR_DENSITY * cR))
			horizontalSpeed = equilibriumSpeed * (cl / cR)
			sinkRate = equilibriumSpeed * (cd / cR)
		}
		groundGlide := 0.0
		if cl > 0.05 && sinkRate > 1e-4 {
			groundGlide = math.Max(0, horizontalSpeed+wind) / sinkRate
		}
		curve = append(curve, PolarPoint{
			AlphaDeg: deg, CL: cl, CD: cd, LD: ld,
			EnduranceFactor: endurance, EquilibriumSpeed: equilibriumSpeed,
			HorizontalSpeed: horizontalSpeed, SinkRate: sinkRate,
			GroundGlideRatio: groundGlide,
		})
	}
	var positive []PolarPoint
	for _, p := range curve {
		if p.AlphaDeg >= 0.5 && p.AlphaDeg <= 20 && p.CL > 0.05 {
			positive = append(positive, p)
		}
	}
	best := positive[0]
	windBest := best
	minSink := positive[0]
	for _, p := range positive[1:] {
		if p.LD > best.LD {
			best = p
		}
		if p.GroundGlideRatio > windBest.GroundGlideRatio {
			windBest = p
		}
		if p.SinkRate < minSink.SinkRate {
			minSink = p
		}
	}
	toOp := func(p PolarPoint) PolarOperatingPoint {
		gamma := -math.Atan2(1, math.Max(0.1, p.LD)) * 180 / math.Pi
		return PolarOperatingPoint{
			AlphaDeg: p.AlphaDeg, CL: p.CL, CD: p.CD, LD: p.LD,
			Speed: p.EquilibriumSpeed, SinkRate: p.SinkRate, GammaDeg: gamma,
		}
	}
	bestGlide := toOp(best)
	return AeroPolar{
		Curve:               curve,
		BestGlide:           bestGlide,
		WindBestGlide:       toOp(windBest),
		MinSink:             toOp(minSink),
		StallAngleDeg:       stallAngleDeg,
		CLMax:               clMax,
		StallSpeed:          math.Sqrt((2 * wingLoading) / (AIR_DENSITY * math.Max(0.1, clMax))),
		WingLoadingPa:       wingLoading,
		ReynoldsAtBestGlide: ComputeReynoldsNumber(bestGlide.Speed, a.Chord),
		VortexLiftSharePct:  ComputePolhamusBreakdown(bestGlide.AlphaDeg*math.Pi/180, a).VortexSharePct,
		Stability:           ComputeStabilityModes(a, bestGlide.Speed, bestGlide.LD),
	}
}
