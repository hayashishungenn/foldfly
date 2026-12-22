// Package aero holds pure, geometry-driven aerodynamics with no rendering dependencies.
package aero

import "foldfly/internal/model"

// Physical constants are defined once in internal/model and re-exported
// here so existing call sites keep working. The 6DOF experiment shares
// the same source (no import cycle, no numeric drift).
const (
	GRAVITY                             = model.Gravity
	AIR_DENSITY                         = model.AirDensity
	AIR_KINEMATIC_VISCOSITY             = model.AirKinematicViscosity
	SKIN_FRICTION_VISCOSITY             = model.SkinFrictionViscosity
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
