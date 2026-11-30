package check

import (
	"testing"

	"foldfly/internal/aero"
	"foldfly/internal/fold"
)

// G8 flips the Go-side authoritative constants only. Storage keys remain on
// the f5-a6 generation until the G11 atomic runtime switch (internal/game).
func TestGoVersionConstantsAreG8(t *testing.T) {
	if fold.FOLD_ENGINE_VERSION != 6 {
		t.Errorf("FOLD_ENGINE_VERSION = %d, want 6", fold.FOLD_ENGINE_VERSION)
	}
	if aero.FLIGHT_MODEL_VERSION != 7 {
		t.Errorf("FLIGHT_MODEL_VERSION = %d, want 7", aero.FLIGHT_MODEL_VERSION)
	}
}
