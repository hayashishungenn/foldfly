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
	ax, ay, az, angular float64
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
// Non-zero crosswind requires the lateral 5-DOF path, which is not part of this stage.
func Simulate(a model.Aero, input model.Throw) (Flight, error) {
	if math.IsNaN(input.Angle) || math.IsInf(input.Angle, 0) ||
		math.IsNaN(input.Speed) || math.IsInf(input.Speed, 0) ||
		math.IsNaN(input.Wind) || math.IsInf(input.Wind, 0) || input.Speed <= 0 {
		return Flight{}, fmt.Errorf("无效的投掷参数")
	}
	if input.Crosswind != 0 {
		return Flight{}, fmt.Errorf("侧向五自由度路径尚未迁移，禁止静默降级")
	}
	ctx := PrepareSolver(a, "empirical", false)
	env := Environment{Wind: input.Wind, Density: AIR_DENSITY, KinematicViscosity: AIR_KINEMATIC_VISCOSITY}
	dt := 1.0 / GAMEPLAY_STEPS_PER_SECOND
	rad := (input.Angle * math.Pi) / 180
	x, y, z := 0.0, LAUNCH_HEIGHT_M, 0.0
	vx, vy, vz := input.Speed*math.Cos(rad), input.Speed*math.Sin(rad), 0.0
	pitch, omega := rad, 0.0
	psi, phi := 0.0, 0.0
	t := 0.0
	height := y
	landed := false
	gates := ctx.Gates
	forceScale := model.ForceScale{Lift: gates.ForceLift, Drag: gates.ForceDrag}

	derivative := func(vx, vy, vz, theta, rate, alt, time float64) derivativeResult {
		vax := vx - input.Wind
		vw := vy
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

	samples := []model.Sample{makeSample(t, x, y, pitch, z, psi, phi, vx, vy, vz, ctx, env)}
	for i := 0; i < GAMEPLAY_STEPS_PER_SECOND*MAX_FLIGHT_SECONDS; i++ {
		oldX, oldY, oldT, oldPitch := x, y, t, pitch
		oldZ, oldPsi, oldPhi := z, psi, phi
		start := derivative(vx, vy, vz, pitch, omega, y, t)
		midVx := vx + (start.ax*dt)/2
		midVy := vy + (start.ay*dt)/2
		midOmega := omega + (start.angular*dt)/2
		mid := derivative(midVx, midVy, vz, pitch+(omega*dt)/2, midOmega, y+(vy*dt)/2, t+dt/2)
		x += midVx * dt
		y += midVy * dt
		pitch += midOmega * dt
		vx += mid.ax * dt
		vy += mid.ay * dt
		omega += mid.angular * dt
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
