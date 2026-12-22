package aero

import "math"

// GateValues are the geometry-derived empirical gates (single source).
type GateValues struct {
	Cambered           float64
	EnduranceMode      float64
	PenetratorMode     float64
	DistanceGliderMode float64
	ShapeKeep          float64
	ClSlope            float64
	AR                 float64
	Slenderness        float64
	BodyRatio          float64
	ForceLift          float64
	ForceDrag          float64
	// Lateral gates (ported from TS solver.prepareSolver; geometry-derived,
	// no tuned coefficients). Consumed only by the lateral branch of
	// Simulate; the longitudinal fast path is untouched.
	CyBeta      float64
	CnBeta      float64
	CnrNorm     float64
	ClBeta      float64
	ClpNorm     float64
	RollInertia float64
	YawInertia  float64
}

// EmpiricalInput is assembled by the caller in the original operand order.
type EmpiricalInput struct {
	Mass       float64
	Gates      GateValues
	ForceScale struct{ Lift, Drag float64 }
	Alpha      float64
	Gamma      float64
	V          float64
	Alt        float64
	Q          float64
	Rate       float64
	VX         float64
	VY         float64
	BaseCl     float64
	BaseCd     float64
}

// EmpiricalCorrections is the v6 historical-compatibility correction set.
type EmpiricalCorrections struct {
	CL            float64
	CD            float64
	CLCamber      float64
	Trim          float64
	CD0Clean      float64
	CDInduced     float64
	CDSeparated   float64
	EOswald       float64
	CDBlend       float64
	EffectiveRate float64
}

func smoothstep(edge0, edge1, x float64) float64 {
	t := (x - edge0) / (edge1 - edge0)
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	return t * t * (3 - 2*t)
}

// EmpiricalCorrectionsOf reproduces empirical.ts exactly, including operand order.
func EmpiricalCorrectionsOf(in EmpiricalInput) EmpiricalCorrections {
	g := in.Gates
	speedGate := (in.V * in.V) / (in.V*in.V + 0.08)
	alphaTerm := in.Alpha / 0.24
	attached := math.Exp(-(alphaTerm * alphaTerm)) * speedGate
	climbUnload := smoothstep(0.24, -0.02, in.Gamma)
	shallowGlide := smoothstep(-1.0, -0.30, in.VY) * smoothstep(3.4, 2.5, in.Alt)
	activeEndurance := g.EnduranceMode * smoothstep(0.08, -0.02, in.Gamma) * shallowGlide
	vTerm := in.V / 3.4
	slowEndurance := activeEndurance * math.Exp(-(vTerm * vTerm)) * attached * g.ShapeKeep
	clCamber := 1.92 * slowEndurance
	cl := (in.BaseCl + clCamber) * in.ForceScale.Lift
	steepClimbPenalty := (1 - g.PenetratorMode) * (1 - g.EnduranceMode) * smoothstep(0.016, 0.22, in.Gamma) * 0.024
	weightSupport := 0.76 + 0.0512*g.DistanceGliderMode - 0.0285*g.PenetratorMode + 0.224*slowEndurance
	cosGamma := math.Cos(in.Gamma)
	if cosGamma < 0 {
		cosGamma = 0
	}
	q := in.Q
	if q < 1e-4 {
		q = 1e-4
	}
	neededCl := (in.Mass*GRAVITY*math.Max(0.2, cosGamma)*weightSupport)/q - clCamber
	if neededCl < 0 {
		neededCl = 0
	}
	alphaEq := neededCl / g.ClSlope
	maxTrim := 0.10 + 0.12*slowEndurance
	glideTrim := alphaEq
	if glideTrim > maxTrim {
		glideTrim = maxTrim
	}
	trim := g.Cambered * speedGate * (climbUnload*glideTrim + steepClimbPenalty)
	highSpeedEnduranceBrake := g.EnduranceMode * (smoothstep(2.0, 3.8, in.V)*0.035 + smoothstep(0.35, 0.50, in.Gamma)*0.55)
	overSteepPenetrator := g.PenetratorMode * smoothstep(0.70, 0.92, in.Gamma) * 0.12
	finenessPenalty := 1 + 0.45*math.Max(0, 1.05-g.Slenderness) + 0.25*g.BodyRatio
	cd0Clean := (0.0165-0.0031*g.DistanceGliderMode+0.00090*g.PenetratorMode-0.0138*slowEndurance)*
		finenessPenalty*(1+0.2*(1-g.ShapeKeep)) + highSpeedEnduranceBrake + overSteepPenetrator
	eOswald := (0.80 + 0.15*g.DistanceGliderMode + 0.05*g.PenetratorMode + 7.20*slowEndurance) * (1 - 0.15*(1-g.ShapeKeep))
	cdInduced := (cl * cl) / (math.Pi * g.AR * eOswald)
	cdClean := (cd0Clean + cdInduced) * in.ForceScale.Drag
	climbDragOpen := (1 - g.PenetratorMode) * (1 - g.EnduranceMode) * smoothstep(0.016, 0.22, in.Gamma) * 0.62
	cdBlend := g.Cambered * attached * (1 - climbDragOpen)
	cd := in.BaseCd*(1-cdBlend) + cdClean*cdBlend
	ayApprox := 0.0
	axApprox := 0.0
	if in.V != 0 {
		ayApprox = (((-cd*in.VY+cl*in.VX)/in.V)*in.Q)/in.Mass - GRAVITY
		axApprox = (((-cd*in.VX - cl*in.VY) / in.V) * in.Q) / in.Mass
	}
	gammaDot := (in.VX*ayApprox - in.VY*axApprox) / (in.V*in.V + 2.5)
	effectiveRate := in.Rate - g.Cambered*climbUnload*0.85*gammaDot
	return EmpiricalCorrections{
		CL: cl, CD: cd, CLCamber: clCamber, Trim: trim,
		CD0Clean: cd0Clean, CDInduced: cdInduced, CDSeparated: 0,
		EOswald: eOswald, CDBlend: cdBlend, EffectiveRate: effectiveRate,
	}
}
