// Package accuracy implements the deterministic accuracy-event target line and
// miss distance. It depends only on the seeded wind RNG, never on aero.
package accuracy

import (
	"math"

	"foldfly/internal/game/winds"
)

const (
	TargetMin = 8
	TargetMax = 22
)

// TargetFromSeed derives one target line per competition (0.5 m steps).
func TargetFromSeed(seed uint32) float64 {
	rand := winds.SeededRandom(seed)
	raw := TargetMin + rand()*(TargetMax-TargetMin)
	return math.Round(raw*2) / 2
}

// Miss returns the vertical miss distance from the target line. Drift is a
// lateral offset, so the downrange coordinate is sqrt(distance² - drift²).
func Miss(distance, drift, target float64) float64 {
	z := drift
	x2 := distance*distance - z*z
	x := 0.0
	if x2 > 0 {
		x = math.Sqrt(x2)
	}
	return MissAt(x, target)
}

// MissAt returns the miss distance from a resolved landing point: the
// downrange coordinate x is measured against the target line. Negative x
// (short of the launch line) counts as the full distance to the target,
// matching the legacy `x = 0` clamp when distance² - drift² ≤ 0.
func MissAt(x, target float64) float64 {
	if x < 0 {
		x = 0
	}
	return math.Abs(x - target)
}
