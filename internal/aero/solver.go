package aero

import (
	"math"

	"foldfly/internal/model"
)

// Vec3 is a ground-frame vector in metres and metres per second.
type Vec3 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

// PhysicsState is the instantaneous state passed to the pure solver.
type PhysicsState struct {
	Position        Vec3
	Velocity        Vec3
	Attitude        struct{ Pitch, Yaw, Roll float64 }
	AngularVelocity struct{ Pitch, Yaw, Roll float64 }
	Time            float64
}

// Environment is separate from the aircraft state.
type Environment struct {
	Wind               float64
	Crosswind          float64
	VerticalWind       float64
	Density            float64
	KinematicViscosity float64
	Seed               float64
}

// DefaultEnvironment is the gameplay environment.
func DefaultEnvironment() Environment {
	return Environment{Density: AIR_DENSITY, KinematicViscosity: AIR_KINEMATIC_VISCOSITY}
}

// DragBreakdown splits the drag force into auditable terms (taskbook W5).
// Invariant: Base+ZeroLift+Induced == DynamicPressure*CD within 1e-12
// relative, by construction from the empirical blend identity
// cd = baseCd*(1-blend) + (cd0Clean+cdInduced)*blend.
type DragBreakdown struct {
	Base     float64
	ZeroLift float64
	Induced  float64
	Blend    float64
}

// Solution is the traceable aerodynamic output of one solve.
type Solution struct {
	RelativeVelocity      Vec3
	RelativeSpeed         float64
	Alpha                 float64
	Beta                  float64
	DynamicPressure       float64
	CL                    float64
	CD                    float64
	TotalAerodynamicForce Vec3
	LiftDirection         Vec3
	DragDirection         Vec3
	// Lateral moments (TS solver.solveAero parity). Only consumed by the
	// lateral branch of Simulate; zero for symmetric longitudinal states.
	// PitchMoment is about the trimmed angle; the integrator normalizes it
	// by PitchInertia (TS parity).
	PitchMoment float64
	YawMoment   float64
	RollMoment  float64
	// DragBreakdown is the force split of CD (zero when unavailable).
	Drag DragBreakdown
	// Model identifies the physics model that produced this solution.
	Model ModelID
}

// SimOptions carries the per-flight solver options. It mirrors the TS
// SimulationOptions consumed by prepareSolver: only the material crispness
// channel (shapeKeep) is modelled. Fold quality is inert in TS gameplay
// (qualityForModel is always 1 outside the legacy comparison channel) and
// stays out of the gameplay path.
type SimOptions struct {
	// ShapeKeep gates the empirical endurance/camber terms, exactly like the
	// TS shapeKeep gate: min(1, crispNorm). Values <= 0 or NaN mean "unset"
	// and fall back to 1 (TS parity: an omitted material implies crispNorm 1).
	ShapeKeep float64
}

// DefaultSimOptions is the gameplay baseline: perfect crease retention,
// identical to the previous hardcoded ShapeKeep: 1.
func DefaultSimOptions() SimOptions { return SimOptions{ShapeKeep: 1} }

func (o SimOptions) shapeKeep() float64 {
	if math.IsNaN(o.ShapeKeep) || o.ShapeKeep <= 0 {
		return 1
	}
	return math.Min(1, o.ShapeKeep)
}

// SolverContext is prepared once per flight from geometry and options.
type SolverContext struct {
	Aero         model.Aero
	Gates        GateValues
	HeightMoment bool
	Baseline     bool
	DragModel    string
}

// PrepareSolver derives every gate from geometry; no plane ID or tuned coefficient is used.
func PrepareSolver(a model.Aero, dragModel string, heightMoment bool, opts SimOptions) SolverContext {
	fullness := a.WingArea / math.Max(1e-6, a.Span*a.Chord)
	sm := (a.AerodynamicCenter.Y - a.CG.Y) / math.Max(1e-6, a.Chord)
	ar := a.AspectRatio
	slenderness := a.Chord / math.Max(1e-6, a.Span)
	bodyRatio := a.BodySideArea / math.Max(1e-6, a.WingArea)
	empiricalGates := dragModel != "skin-friction" && !heightMoment
	cambered := 0.0
	if empiricalGates {
		cambered = smoothstep(0.61, 0.655, fullness)
	}
	enduranceMode := cambered * smoothstep(1.45, 1.68, ar) * smoothstep(0.062, 0.042, sm)
	penetratorMode := cambered * smoothstep(0.095, 0.12, sm) * smoothstep(1.08, 1.40, slenderness)
	distanceGliderMode := cambered * (1 - enduranceMode) * (1 - penetratorMode) * smoothstep(0.92, 1.04, slenderness) * smoothstep(0.088, 0.068, sm)
	clSlope := (math.Pi * ar) / (1 + math.Sqrt(1+(ar/2)*(ar/2)))
	span := math.Max(1e-4, a.Span)
	cyBeta := 1.1 * (1 + 0.5*math.Min(1, bodyRatio))
	// Lateral gates: TS solver.prepareSolver parity (keel/cgDepth/dihedral
	// proxies, all geometry-derived). See src/aero/solver.ts.
	cnBeta := math.Pi * (a.KeelAftArea * a.KeelAftLever) / math.Max(1e-6, a.WingArea*span)
	cnrNorm := -2*cnBeta*(a.KeelAftLever/span) - cyBeta/3
	return SolverContext{
		Aero: a,
		Gates: GateValues{
			Cambered: cambered, EnduranceMode: enduranceMode, PenetratorMode: penetratorMode,
			DistanceGliderMode: distanceGliderMode, ShapeKeep: opts.shapeKeep(), ClSlope: clSlope,
			AR: ar, Slenderness: slenderness, BodyRatio: bodyRatio, ForceLift: 1, ForceDrag: 1,
			CyBeta: cyBeta, CnBeta: cnBeta, CnrNorm: cnrNorm,
			ClBeta:      -1.1 * (a.BodySideArea * math.Max(0, a.CGDepth)) / math.Max(1e-6, a.WingArea*span),
			ClpNorm:     -2.2 * (ar / (ar + 1.5)),
			RollInertia: math.Max(1e-12, a.Mass*(span/4)*(span/4)),
			YawInertia:  math.Max(1e-12, a.PitchInertia+a.Mass*(span/4)*(span/4)),
		},
		HeightMoment: heightMoment,
		DragModel:    dragModel,
	}
}

func hypot3(x, y, z float64) float64 { return math.Hypot(math.Hypot(x, y), z) }

// SolveAero is the single pure entry point shared by integrator and telemetry.
func SolveAero(ctx SolverContext, state PhysicsState, env Environment) Solution {
	a := ctx.Aero
	wind := WindAt(env, state.Time)
	relative := Vec3{
		X: state.Velocity.X - wind.X,
		Y: state.Velocity.Y - wind.Y,
		Z: state.Velocity.Z - wind.Z,
	}
	v := hypot3(relative.X, relative.Y, relative.Z)
	q := 0.5 * env.Density * v * v * a.WingArea
	theta, psi, phi := state.Attitude.Pitch, state.Attitude.Yaw, state.Attitude.Roll
	cosYaw, sinYaw := math.Cos(psi), math.Sin(psi)
	cosT, sinT := math.Cos(theta), math.Sin(theta)
	n := Vec3{X: cosT * cosYaw, Y: sinT, Z: cosT * sinYaw}
	r := Vec3{X: -sinYaw, Y: 0, Z: cosYaw}
	up := Vec3{X: -sinT * cosYaw, Y: cosT, Z: -sinT * sinYaw}
	dot := func(x, y Vec3) float64 { return x.X*y.X + x.Y*y.Y + x.Z*y.Z }
	vbF := dot(relative, n)
	vbR := dot(relative, r)
	vbU := dot(relative, up)
	alpha, beta := 0.0, 0.0
	if v > 1e-9 {
		alpha = math.Atan2(-vbU, vbF)
		beta = math.Atan2(vbR, vbF)
	}
	airDir := Vec3{}
	if v > 1e-9 {
		airDir = Vec3{X: relative.X / v, Y: relative.Y / v, Z: relative.Z / v}
	}
	proj := 0.0
	if v > 1e-9 {
		proj = vbU / v
	}
	liftDir := Vec3{X: up.X - proj*airDir.X, Y: up.Y - proj*airDir.Y, Z: up.Z - proj*airDir.Z}
	ln := hypot3(liftDir.X, liftDir.Y, liftDir.Z)
	if ln > 1e-9 {
		liftDir = Vec3{X: liftDir.X / ln, Y: liftDir.Y / ln, Z: liftDir.Z / ln}
	} else {
		liftDir = up
	}
	dragDir := Vec3{X: -airDir.X, Y: -airDir.Y, Z: -airDir.Z}
	baseCl, baseCd := Coefficients(alpha, a, v, ctx.DragModel)
	cl := baseCl * ctx.Gates.ForceLift
	cd := baseCd * ctx.Gates.ForceDrag
	trim, effectiveRate := 0.0, state.AngularVelocity.Pitch
	dragBreak := DragBreakdown{Base: q * cd}
	if ctx.Gates.Cambered != 0 && v >= 1e-4 && !ctx.Baseline {
		gamma := math.Atan2(relative.Y, math.Hypot(relative.X, relative.Z))
		corr := EmpiricalCorrectionsOf(EmpiricalInput{
			Mass: a.Mass, Gates: ctx.Gates,
			ForceScale: struct{ Lift, Drag float64 }{ctx.Gates.ForceLift, ctx.Gates.ForceDrag},
			Alpha:      alpha, Gamma: gamma, V: v, Alt: state.Position.Y, Q: q,
			Rate: state.AngularVelocity.Pitch, VX: relative.X, VY: relative.Y,
			BaseCl: baseCl, BaseCd: baseCd,
		})
		cl, cd = corr.CL, corr.CD
		trim, effectiveRate = corr.Trim, corr.EffectiveRate
		dragBreak = DragBreakdown{
			Base:     q * baseCd * ctx.Gates.ForceDrag * (1 - corr.CDBlend),
			ZeroLift: q * corr.CD0Clean * corr.CDBlend,
			Induced:  q * corr.CDInduced * corr.CDBlend,
			Blend:    corr.CDBlend,
		}
	}
	lift := q * cl
	drag := q * cd
	sideForce := q * ctx.Gates.CyBeta * math.Sin(beta)
	total := Vec3{
		X: lift*(math.Cos(phi)*liftDir.X+math.Sin(phi)*r.X) - drag*airDir.X - sideForce*r.X,
		Y: lift*(math.Cos(phi)*liftDir.Y+math.Sin(phi)*r.Y) - drag*airDir.Y - sideForce*r.Y,
		Z: lift*(math.Cos(phi)*liftDir.Z+math.Sin(phi)*r.Z) - drag*airDir.Z - sideForce*r.Z,
	}
	// Pitch moment about the trimmed angle (TS parity: the lateral branch of
	// the integrator normalizes this by pitchInertia, like TS).
	// Recomputed here so the integrator need not re-derive trim.
	momentAlpha := alpha - trim
	momentCl, momentCd := Coefficients(momentAlpha, a, v, ctx.DragModel)
	normal := momentCl*ctx.Gates.ForceLift*math.Cos(momentAlpha) + momentCd*ctx.Gates.ForceDrag*math.Sin(momentAlpha)
	axial := momentCd*ctx.Gates.ForceDrag*math.Cos(momentAlpha) - momentCl*ctx.Gates.ForceLift*math.Sin(momentAlpha)
	pressureY := a.WingCentroid.Y + (a.AerodynamicCenter.Y-a.WingCentroid.Y)*math.Cos(momentAlpha)
	lever := pressureY - a.CG.Y
	slope := 2 * math.Pi * ctx.Gates.AR / (ctx.Gates.AR + 2)
	extra := 0.0
	if ctx.HeightMoment {
		extra = axial * a.CGDepth
	}
	pitchMoment := q * a.WingArea * (-normal*lever - slope*effectiveRate*a.WingPitchSecondMoment/math.Max(v, 1e-6) + extra)
	// Lateral moments: TS solver.solveAero parity. qMoment uses span (not
	// wing area); gravity term restores upright roll via cgDepth.
	qMoment := q * a.Span
	yawMoment := qMoment * (ctx.Gates.CnBeta*math.Sin(beta) + ctx.Gates.CnrNorm*(state.AngularVelocity.Yaw*a.Span/(2*math.Max(v, 0.5))))
	rollMoment := qMoment*(ctx.Gates.ClBeta*math.Sin(beta)+ctx.Gates.ClpNorm*(state.AngularVelocity.Roll*a.Span/(2*math.Max(v, 0.5)))) -
		a.Mass*GRAVITY*math.Max(0, a.CGDepth)*math.Sin(phi)
	return Solution{
		RelativeVelocity: relative, RelativeSpeed: v, Alpha: alpha, Beta: beta,
		DynamicPressure: q, CL: cl, CD: cd, TotalAerodynamicForce: total,
		LiftDirection: liftDir, DragDirection: dragDir,
		PitchMoment: pitchMoment, YawMoment: yawMoment, RollMoment: rollMoment,
		Drag: dragBreak, Model: ModelLegacyV7,
	}
}
