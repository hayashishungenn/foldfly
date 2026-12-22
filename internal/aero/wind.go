package aero

import "math"

// WindAt returns the air velocity in world coordinates (m/s) at time t for the
// gameplay environment. Positive X is tailwind, positive Y is upward air
// motion and positive Z is wind blowing toward the flyer's right.
//
// It is the single source of the deterministic side-wind gust: both SolveAero
// and the integrator call it, so their relative wind can never drift apart.
func WindAt(env Environment, t float64) Vec3 {
	vWind := 0.0
	if env.Crosswind != 0 {
		vWind = env.Crosswind * (1 + 0.3*math.Sin(2*math.Pi*0.4*t+env.Seed*0.7))
	}
	return Vec3{X: env.Wind, Y: env.VerticalWind, Z: vWind}
}
