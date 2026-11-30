// Package fold holds pure geometry/folding logic with no DOM or rendering dependencies.
package fold

const (
	EPS_LINE   = 1e-6
	EPS_AREA   = 1e-12
	EPS_CLIP   = 1e-10
	EPS_INSIDE = 1e-7
	EPS_MATCH  = 1e-5
	EPS_VECTOR = 1e-12
)

// FOLD_ENGINE_VERSION is authoritative from G8. External storage keys stay
// on the f5 generation until the G11 atomic runtime switch.
const FOLD_ENGINE_VERSION = 6
