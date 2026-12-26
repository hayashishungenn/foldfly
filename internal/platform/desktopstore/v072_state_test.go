package desktopstore

import (
	"path/filepath"
	"syscall"
	"testing"
)

// S12 three-state classification test. It references the new markerPathState
// API, so against the baseline code it fails at compile time (undefined
// markerPathStateLocked/markerStateAbsent at bccfa34) — the behavior red
// evidence is recorded in TestV072_S12_MarkerUnknownStateReinstallsEvidenceAndRestartStaysFrozen.
func TestV072_S12_MarkerStateThreeWayClassification(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	markerPath := filepath.Join(dir, PendingName)

	if st, err := s.markerPathStateLocked(); st != markerStateAbsent || err != nil {
		t.Fatalf("absent path must classify absent, got state=%v err=%v", st, err)
	}
	writeFile(t, markerPath, "{}")
	if st, err := s.markerPathStateLocked(); st != markerStatePresent || err != nil {
		t.Fatalf("existing path must classify present, got state=%v err=%v", st, err)
	}
	s.SetHook(func(stage string) error {
		if stage == "marker_state_check" {
			return syscall.EACCES
		}
		return nil
	})
	st, err := s.markerPathStateLocked()
	if st != markerStateUnknown || err == nil {
		t.Fatalf("non-ENOENT Lstat error must classify unknown, got state=%v err=%v", st, err)
	}
	if s.markerAbsentLocked() {
		t.Fatalf("unknown state must never be reported absent (fail-closed)")
	}
}
