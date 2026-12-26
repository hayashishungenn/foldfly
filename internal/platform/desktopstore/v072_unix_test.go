//go:build unix

package desktopstore

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// v0.7.3 F04: the FIFO half of S14 moved out of v072_test.go so the shared
// contract file compiles on Windows (no syscall.Mkfifo there). The marker
// reinstall must reject a named pipe without blocking, following or altering it.
func TestV072_S14_ReinstallRejectsFifoMarker(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	raw := []byte(`{"version":1,"entriesDigest":"abc","rawSha256":"def"}`)
	markerPath := filepath.Join(dir, PendingName)
	if err := syscall.Mkfifo(markerPath, 0o600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	if s.reinstallPendingMarkerLocked(raw) {
		t.Fatalf("FIFO must not be accepted as marker evidence")
	}
	if fi, err := os.Lstat(markerPath); err != nil || fi.Mode()&os.ModeNamedPipe == 0 {
		t.Fatalf("FIFO must stay untouched: %v %v", fi, err)
	}
}
