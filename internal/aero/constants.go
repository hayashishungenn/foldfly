// Package aero holds pure, geometry-driven aerodynamics with no rendering dependencies.
package aero

const (
	GRAVITY                             = 9.81
	AIR_DENSITY                         = 1.225
	AIR_KINEMATIC_VISCOSITY             = 1.511e-5
	SKIN_FRICTION_VISCOSITY             = 1.5e-5
	GAMEPLAY_STEPS_PER_SECOND           = 240
	HEIGHT_MOMENT_STEPS_PER_SECOND      = 480
	REFERENCE_STEPS_PER_SECOND          = 960
	COARSE_CONVERGENCE_STEPS_PER_SECOND = 120
	MIN_STEPS_PER_SECOND                = 60
	MAX_STEPS_PER_SECOND                = 1920
	TELEMETRY_SAMPLES_PER_SECOND        = 30
	MAX_FLIGHT_SECONDS                  = 60
	LAUNCH_HEIGHT_M                     = 1.5
)

// FLIGHT_MODEL_VERSION is authoritative from G8. External storage keys stay
// on the v6 generation until the G11 atomic runtime switch.
const FLIGHT_MODEL_VERSION = 7
