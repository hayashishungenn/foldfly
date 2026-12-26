//go:build unix

package desktopstore

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// F03 (unsafe marker paths): a FIFO or symlink at the pending marker path is
// never a valid pending marker and must never be hard-linked into an evidence
// archive or removed by AcceptCurrent / RestoreBackup / Recover.
func TestV073_F03_AcceptRefusesFifoMarker(t *testing.T) {
	dir := t.TempDir()
	mainPath := filepath.Join(dir, SaveName)
	writeFile(t, mainPath, `{"schema":1,"savedAt":"2026-12-26T05:00:00Z","entries":{"v":"2"}}`)
	markerPath := filepath.Join(dir, PendingName)
	if err := syscall.Mkfifo(markerPath, 0o600); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}
	s := Open(dir)
	defer s.Close()
	if !s.Locked() {
		t.Fatalf("lock failed: %s", s.LockError())
	}
	l := s.Load()
	if !l.Frozen {
		t.Fatalf("FIFO marker must freeze the store: %+v", l)
	}
	res := s.AcceptCurrent()
	if res.OK || res.Accepted {
		t.Fatalf("F03/FIFO: AcceptCurrent must refuse a FIFO marker path: %+v", res)
	}
	if !res.Frozen || !res.NeedsRecovery || res.Error == "" {
		t.Fatalf("F03/FIFO: refusal must stay frozen with an error: %+v", res)
	}
	fi, err := os.Lstat(markerPath)
	if err != nil {
		t.Fatalf("F03/FIFO: marker path was removed: %v", err)
	}
	if fi.Mode()&os.ModeNamedPipe == 0 {
		t.Fatalf("F03/FIFO: marker path mode changed: %v", fi.Mode())
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Name() != SaveName && e.Name() != PendingName && e.Name() != LockName {
			t.Fatalf("F03/FIFO: unexpected file created by refused Accept: %s", e.Name())
		}
	}
	if rs := s.Save(map[string]string{"v": "3"}); rs.OK || !rs.Frozen {
		t.Fatalf("F03/FIFO: store must stay frozen: %+v", rs)
	}
}

func TestV073_F03_AcceptRefusesSymlinkMarker(t *testing.T) {
	dir := t.TempDir()
	mainPath := filepath.Join(dir, SaveName)
	writeFile(t, mainPath, `{"schema":1,"savedAt":"2026-12-26T05:00:00Z","entries":{"v":"2"}}`)
	target := filepath.Join(dir, "external-target.json")
	targetRaw := `{"external":"target"}`
	writeFile(t, target, targetRaw)
	markerPath := filepath.Join(dir, PendingName)
	if err := os.Symlink(target, markerPath); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	s := Open(dir)
	defer s.Close()
	if !s.Locked() {
		t.Fatalf("lock failed: %s", s.LockError())
	}
	l := s.Load()
	if !l.Frozen {
		t.Fatalf("symlink marker must freeze the store: %+v", l)
	}
	res := s.AcceptCurrent()
	if res.OK || res.Accepted {
		t.Fatalf("F03/symlink: AcceptCurrent must refuse a symlink marker path: %+v", res)
	}
	if !res.Frozen || !res.NeedsRecovery || res.Error == "" {
		t.Fatalf("F03/symlink: refusal must stay frozen with an error: %+v", res)
	}
	fi, err := os.Lstat(markerPath)
	if err != nil {
		t.Fatalf("F03/symlink: marker symlink was removed: %v", err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("F03/symlink: marker path mode changed: %v", fi.Mode())
	}
	if got := mustRead(t, target); got != targetRaw {
		t.Fatalf("F03/symlink: symlink target was modified: %q", got)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Name() != SaveName && e.Name() != PendingName && e.Name() != LockName && e.Name() != "external-target.json" {
			t.Fatalf("F03/symlink: unexpected file created by refused Accept: %s", e.Name())
		}
	}
	if rs := s.Save(map[string]string{"v": "3"}); rs.OK || !rs.Frozen {
		t.Fatalf("F03/symlink: store must stay frozen: %+v", rs)
	}
}

// F03 (archive after link): the archive_after_link hook (new in v0.7.3) swaps
// the corrupt main path with a valid external file between link and remove.
// The external main must survive in place and the transaction must freeze.
func TestV073_F03_ArchiveAfterLinkExternalSwapNotRemoved(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	mainPath := filepath.Join(dir, SaveName)
	writeFile(t, mainPath, "{not valid json")
	invoked := false
	s.Hook = func(stage string) error {
		if stage == "archive_after_link" {
			invoked = true
			tmp := filepath.Join(dir, "ext-swap.tmp")
			if err := os.WriteFile(tmp, []byte(v073ExternalMain), 0o600); err != nil {
				return err
			}
			return os.Rename(tmp, mainPath)
		}
		return nil
	}
	r := s.Save(map[string]string{"v": "new"})
	s.Hook = nil
	if !invoked {
		t.Fatalf("F03/after-link: archive_after_link hook was not invoked (missing sync injection point); result=%+v", r)
	}
	if r.OK || r.Confirmed {
		t.Fatalf("F03/after-link: Save must not succeed after external main swap: %+v", r)
	}
	if got := mustRead(t, mainPath); got != v073ExternalMain {
		t.Fatalf("F03/after-link: external main was removed or overwritten: %q", got)
	}
	if !r.Frozen || !r.NeedsRecovery {
		t.Fatalf("F03/after-link: external swap must freeze: %+v", r)
	}
	if rs := s.Save(map[string]string{"v": "next"}); rs.OK || !rs.Frozen {
		t.Fatalf("F03/after-link: store must remain frozen: %+v", rs)
	}
	_ = time.Now
}
