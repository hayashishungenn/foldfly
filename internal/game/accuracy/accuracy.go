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
	return math.Abs(x - target)
}
