package aero

import (
	"fmt"
	"math"

	"foldfly/internal/model"
)

// Flight is the deterministic 2D/3D-projection result.
type Flight struct {
	Samples  []model.Sample `json:"samples"`
	Distance float64        `json:"distance"`
	Duration float64        `json:"duration"`
	Height   float64        `json:"height"`
	Landed   bool           `json:"landed"`
	Drift    float64        `json:"drift"`
}

type derivativeResult struct {
	ax, ay, az, angular, yawAcc, rollAcc float64
}

func makeSample(t, x, y, pitch, z, psi, phi, vx, vy, vz float64, ctx SolverContext, env Environment) model.Sample {
	state := PhysicsState{
		Position: Vec3{X: x, Y: y, Z: z},
		Velocity: Vec3{X: vx, Y: vy, Z: vz},
		Time:     t,
	}
	state.Attitude.Pitch, state.Attitude.Yaw, state.Attitude.Roll = pitch, psi, phi
	sol := SolveAero(ctx, state, env)
	f := sol.TotalAerodynamicForce
	return model.Sample{
		T: t, X: x, Y: y, Pitch: pitch, Z: z, Psi: psi, Phi: phi,
		VX: vx, VY: vy, VZ: vz,
		Alpha: sol.Alpha, Beta: sol.Beta, AirSpeed: sol.RelativeSpeed,
		Q: sol.DynamicPressure, CL: sol.CL, CD: sol.CD,
		AX: f.X / ctx.Aero.Mass, AY: f.Y/ctx.Aero.Mass - GRAVITY, AZ: f.Z / ctx.Aero.Mass,
	}
}

// Simulate reproduces the v6 longitudinal fast path at 240 Hz.
// Non-zero crosswind activates the lateral 3-DOF channel (ported from
// src/aero/integrator.ts): side force + weathervane/roll moments integrated
// with the same midpoint scheme. With crosswind == 0 every lateral state stays
// exactly zero and the scalar fast path runs bit-identically (calibration-safe).
// opts carries the material shapeKeep gate (TS simOptions parity); the zero
// value means the gameplay baseline (shapeKeep 1).
func Simulate(a model.Aero, input model.Throw, opts SimOptions) (Flight, error) {
	if math.IsNaN(input.Angle) || math.IsInf(input.Angle, 0) ||
		math.IsNaN(input.Speed) || math.IsInf(input.Speed, 0) ||
		math.IsNaN(input.Wind) || math.IsInf(input.Wind, 0) || input.Speed <= 0 {
		return Flight{}, fmt.Errorf("无效的投掷参数")
	}
	// TS parity: crosswind range gate (was: hard reject of any crosswind,
	// which the app masked with a 0.25 drift fudge factor).
	if math.IsNaN(input.Crosswind) || math.IsInf(input.Crosswind, 0) || math.Abs(input.Crosswind) > 4 {
		return Flight{}, fmt.Errorf("侧风必须在 ±4 m/s 内")
	}
	ctx := PrepareSolver(a, "empirical", false, opts)
	env := Environment{Wind: input.Wind, Crosswind: input.Crosswind, Density: AIR_DENSITY, KinematicViscosity: AIR_KINEMATIC_VISCOSITY}
	dt := 1.0 / GAMEPLAY_STEPS_PER_SECOND
	rad := (input.Angle * math.Pi) / 180
	x, y, z := 0.0, LAUNCH_HEIGHT_M, 0.0
	vx, vy, vz := input.Speed*math.Cos(rad), input.Speed*math.Sin(rad), 0.0
	pitch, omega := rad, 0.0
	psi, yawRate := 0.0, 0.0
	phi, rollRate := 0.0, 0.0
	t := 0.0
	height := y
	landed := false
	gates := ctx.Gates
	forceScale := model.ForceScale{Lift: gates.ForceLift, Drag: gates.ForceDrag}

	derivative := func(dvx, dvy, dvz, theta, rate, dPsi, dYawRate, dPhi, dRollRate, alt, time float64) derivativeResult {
		// Deterministic gust, TS parity (windSeed defaults to 0; Go has no
		// wind-seed input, matching the TS default, so the seed term is 0).
		gustPhase := 2 * math.Pi * 0.4 * time
		wz := 0.0
		if input.Crosswind != 0 {
			wz = input.Crosswind * (1 + 0.3*math.Sin(gustPhase))
		}
		vax := dvx - input.Wind
		vaz := dvz - wz
		vw := dvy
		// Longitudinal fast path: runs only when every lateral state is
		// exactly zero (TS parity: dvz/dPsi/dPhi/rates/vaz all zero).
		lateralActive := dvz != 0 || dPsi != 0 || dPhi != 0 || dYawRate != 0 || dRollRate != 0 || vaz != 0
		if !lateralActive {
			v := math.Hypot(vax, vw)
			gamma := math.Atan2(vw, vax)
			alpha := math.Atan2(math.Sin(theta-gamma), math.Cos(theta-gamma))
			baseCl, baseCd := Coefficients(alpha, a, v, "empirical")
			q := .5 * env.Density * v * v * a.WingArea
			if gates.Cambered == 0 || v < 1e-4 {
				cl := baseCl * forceScale.Lift
				cd := baseCd * forceScale.Drag
				ax := 0.0
				ay := 0.0
				if v != 0 {
					ax = (((-cd*vax - cl*vw) / v) * q) / a.Mass
					ay = (((-cd*vw + cl*vax) / v) * q) / a.Mass
				}
				return derivativeResult{ax: ax, ay: ay - GRAVITY,
					angular: PitchAcceleration(alpha, rate, v, a, "empirical", false, forceScale)}
			}
			corr := EmpiricalCorrectionsOf(EmpiricalInput{
				Mass: a.Mass, Gates: gates, ForceScale: struct{ Lift, Drag float64 }{forceScale.Lift, forceScale.Drag},
				Alpha: alpha, Gamma: gamma, V: v, Alt: alt, Q: q, Rate: rate,
				VX: vax, VY: vw, BaseCl: baseCl, BaseCd: baseCd,
			})
			cl, cd, trim, effectiveRate := corr.CL, corr.CD, corr.Trim, corr.EffectiveRate
			ax := 0.0
			ay := 0.0
			if v != 0 {
				ax = (((-cd*vax - cl*vw) / v) * q) / a.Mass
				ay = (((-cd*vw + cl*vax) / v) * q) / a.Mass
			}
			return derivativeResult{ax: ax, ay: ay - GRAVITY,
				angular: PitchAcceleration(alpha-trim, effectiveRate, v, a, "empirical", false, forceScale)}
		}
		// Lateral branch (TS parity: src/aero/integrator.ts lateralActive path).
		// The longitudinal fast path above is untouched; this runs only when a
		// lateral state is non-zero (in practice: crosswind != 0).
		st := PhysicsState{
			Position: Vec3{X: x, Y: alt, Z: z},
			Velocity: Vec3{X: dvx, Y: dvy, Z: dvz},
			Time:     time,
		}
		st.Attitude.Pitch, st.Attitude.Yaw, st.Attitude.Roll = theta, dPsi, dPhi
		st.AngularVelocity.Pitch, st.AngularVelocity.Yaw, st.AngularVelocity.Roll = rate, dYawRate, dRollRate
		sol := SolveAero(ctx, st, env)
		f := sol.TotalAerodynamicForce
		// TS parity (src/aero/integrator.ts): lateral pitch channel is
		// pitchMoment / pitchInertia; yaw/roll normalize by their own inertias.
		// sol.PitchMoment is recomputed about the trimmed angle inside
		// SolveAero, exactly like TS.
		return derivativeResult{
			ax: f.X / a.Mass, ay: f.Y/a.Mass - GRAVITY, az: f.Z / a.Mass,
			angular: sol.PitchMoment / a.PitchInertia,
			yawAcc:  sol.YawMoment / gates.YawInertia,
			rollAcc: sol.RollMoment / gates.RollInertia,
		}
	}
	samples := []model.Sample{makeSample(t, x, y, pitch, z, psi, phi, vx, vy, vz, ctx, env)}
	for i := 0; i < GAMEPLAY_STEPS_PER_SECOND*MAX_FLIGHT_SECONDS; i++ {
		oldX, oldY, oldT, oldPitch := x, y, t, pitch
		oldZ, oldPsi, oldPhi := z, psi, phi
		start := derivative(vx, vy, vz, pitch, omega, psi, yawRate, phi, rollRate, y, t)
		midVx := vx + (start.ax*dt)/2
		midVy := vy + (start.ay*dt)/2
		midVz := vz + (start.az*dt)/2
		midOmega := omega + (start.angular*dt)/2
		midYawRate := yawRate + (start.yawAcc*dt)/2
		midRollRate := rollRate + (start.rollAcc*dt)/2
		mid := derivative(midVx, midVy, midVz, pitch+(omega*dt)/2, midOmega,
			psi+(yawRate*dt)/2, midYawRate, phi+(rollRate*dt)/2, midRollRate, y+(vy*dt)/2, t+dt/2)
		x += midVx * dt
		y += midVy * dt
		z += midVz * dt
		pitch += midOmega * dt
		psi += midYawRate * dt
		phi += midRollRate * dt
		vx += mid.ax * dt
		vy += mid.ay * dt
		vz += mid.az * dt
		omega += mid.angular * dt
		yawRate += mid.yawAcc * dt
		rollRate += mid.rollAcc * dt
		t += dt
		if oldY >= height && y < oldY && oldT > samples[len(samples)-1].T {
			samples = append(samples, makeSample(oldT, oldX, oldY, oldPitch, oldZ, oldPsi, oldPhi, vx, vy, vz, ctx, env))
		}
		if y > height {
			height = y
		}
		if y <= 0 {
			fraction := oldY / (oldY - y)
			x = oldX + (x-oldX)*fraction
			z = oldZ + (z-oldZ)*fraction
			t = oldT + dt*fraction
			pitch = oldPitch + (pitch-oldPitch)*fraction
			psi = oldPsi + (psi-oldPsi)*fraction
			phi = oldPhi + (phi-oldPhi)*fraction
			y = 0
			landed = true
			samples = append(samples, makeSample(t, x, y, pitch, z, psi, phi, vx, vy, vz, ctx, env))
			break
		}
		if i%(GAMEPLAY_STEPS_PER_SECOND/TELEMETRY_SAMPLES_PER_SECOND) == 0 {
			samples = append(samples, makeSample(t, x, y, pitch, z, psi, phi, vx, vy, vz, ctx, env))
		}
	}
	return Flight{Samples: samples, Distance: math.Hypot(x, z), Duration: t, Height: height, Landed: landed, Drift: z}, nil
}
