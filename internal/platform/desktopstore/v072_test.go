package desktopstore

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// ---------------------------------------------------------------------------
// v0.7.2 (build 9) regression tests: S12-S19.
// Each test asserts a durable-safety property that the baseline bccfa34 code
// violated; tests only rely on the pre-existing public hooks (FaultHook stage
// names) plus same-package helpers so they can also be replayed against the
// baseline copy to record red evidence.
// ---------------------------------------------------------------------------

func readIfExists(t *testing.T, path string) (string, bool) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", false
		}
		t.Fatal(err)
	}
	return string(raw), true
}

// S12: a non-ENOENT Lstat error after the marker was removed must not be
// treated as "still present". The store must try to reinstall exact marker
// evidence, and a restart must still refuse writes (durable freeze).
func TestV072_S12_MarkerUnknownStateReinstallsEvidenceAndRestartStaysFrozen(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	if r := s.Save(map[string]string{"a": "1"}); !r.OK {
		t.Fatalf("setup save: %+v", r)
	}
	// Transient non-ENOENT Lstat error once, right after os.Remove succeeded:
	// once the temp file is verified (armed), report EIO for the marker state
	// check the first time the marker path is truly absent on disk.
	armed := false
	calls := 0
	s.SetHook(func(stage string) error {
		switch stage {
		case "verify_tmp":
			armed = true
		case "marker_state_check":
			if armed {
				if _, err := os.Lstat(filepath.Join(dir, PendingName)); os.IsNotExist(err) && calls == 0 {
					calls++
					return syscall.EIO
				}
			}
		}
		return nil
	})
	r := s.Save(map[string]string{"a": "2"})
	if r.OK || !r.Frozen || r.Status != SaveStatusUnconfirmed {
		t.Fatalf("expected unconfirmed/frozen with restored marker evidence, got %+v", r)
	}
	if !strings.Contains(r.Error, "磁盘待确认标记证据已恢复") {
		t.Fatalf("expected restored-evidence detail, got %q", r.Error)
	}
	if calls != 1 {
		t.Fatalf("expected exactly one injected transient state error, got %d", calls)
	}
	markerPath := filepath.Join(dir, PendingName)
	raw, ok := readIfExists(t, markerPath)
	if !ok || raw == "" {
		t.Fatalf("marker evidence must be reinstalled on disk, exists=%v raw=%q", ok, raw)
	}
	if !strings.Contains(raw, `"rawSha256"`) || !strings.Contains(raw, `"entriesDigest"`) {
		t.Fatalf("reinstalled marker must be valid evidence, got %q", raw)
	}
	s.Close()
	// Restart: the durable freeze must NOT be lost.
	s2 := newStore(t, dir)
	loaded := s2.Load()
	if !loaded.Frozen || !loaded.NeedsRecovery || loaded.PendingState == "" {
		t.Fatalf("restart must surface frozen pending state, got %+v", loaded)
	}
	refused := s2.Save(map[string]string{"a": "3"})
	if refused.OK || refused.Status != SaveStatusFrozen || !refused.Frozen {
		t.Fatalf("restart must refuse writes while marker evidence exists, got %+v", refused)
	}
}

// S13: Recover must re-verify the main bytes after marker removal and before
// clearing the freeze; an external rewrite in that window keeps writes frozen
// and reinstalls the marker. A double failure (marker_clear + reinstall sync)
// must still leave a reopened store refusing writes.
func TestV072_S13_RecoverRechecksMainAfterMarkerRemoval(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	if r := s.Save(map[string]string{"a": "1"}); !r.OK {
		t.Fatalf("setup save: %+v", r)
	}
	// Produce an unconfirmed/frozen pending transaction.
	s.SetHook(func(stage string) error {
		if stage == "verify_final" {
			return errors.New("injected-verify-final")
		}
		return nil
	})
	unconfirmed := s.Save(map[string]string{"a": "2"})
	if unconfirmed.OK || !unconfirmed.Frozen || unconfirmed.Status != SaveStatusUnconfirmed {
		t.Fatalf("setup unconfirmed: %+v", unconfirmed)
	}
	mainPath := filepath.Join(dir, SaveName)
	external := []byte(`{"schema":1,"savedAt":"2026-12-26T00:00:00Z","entries":{"a":"external"}}`)
	// Hook runs after the pre-removal sameFileBytes check passed and before the
	// marker is removed: simulate a non-cooperating external writer.
	s.SetHook(func(stage string) error {
		if stage == "marker_clear" {
			if err := os.WriteFile(mainPath, external, 0o600); err != nil {
				t.Errorf("inject external rewrite: %v", err)
			}
		}
		return nil
	})
	rec := s.Recover()
	if rec.OK || rec.Recovered || rec.Frozen == false {
		t.Fatalf("external rewrite during marker removal must keep freeze, got %+v", rec)
	}
	if !strings.Contains(rec.Error, "清理待确认标记后主存档发生外部变化") {
		t.Fatalf("expected post-removal recheck error, got %q", rec.Error)
	}
	if got, _ := readIfExists(t, mainPath); got != string(external) {
		t.Fatalf("external main must be preserved, got %q", got)
	}
	markerRaw, markerExists := readIfExists(t, filepath.Join(dir, PendingName))
	if !markerExists || markerRaw == "" {
		t.Fatalf("marker evidence must be reinstalled after post-removal mismatch")
	}
	s.Close()
	s2 := newStore(t, dir)
	again := s2.Save(map[string]string{"a": "3"})
	if again.OK || again.Status != SaveStatusFrozen || !again.Frozen {
		t.Fatalf("restart after S13 abort must stay frozen, got %+v", again)
	}
}

func TestV072_S13_DoubleFailureMarkerClearAndReinstallSyncStaysFrozenAfterReopen(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	if r := s.Save(map[string]string{"a": "1"}); !r.OK {
		t.Fatalf("setup save: %+v", r)
	}
	s.SetHook(func(stage string) error {
		if stage == "verify_final" {
			return errors.New("injected-verify-final")
		}
		return nil
	})
	if r := s.Save(map[string]string{"a": "2"}); r.OK || !r.Frozen {
		t.Fatalf("setup unconfirmed: %+v", r)
	}
	s.SetHook(func(stage string) error {
		if stage == "marker_clear" || stage == "marker_reinstall_dir_sync" {
			return errors.New("injected-" + stage)
		}
		return nil
	})
	rec := s.Recover()
	if rec.OK || rec.Recovered || !rec.Frozen || !rec.NeedsRecovery {
		t.Fatalf("double failure must keep freeze, got %+v", rec)
	}
	if !strings.Contains(rec.Error, "清理待确认标记失败") {
		t.Fatalf("expected marker cleanup failure detail, got %q", rec.Error)
	}
	markerRaw, markerExists := readIfExists(t, filepath.Join(dir, PendingName))
	if !markerExists || markerRaw == "" {
		t.Fatalf("marker must remain on disk when marker_clear fails")
	}
	s.Close()
	s2 := newStore(t, dir)
	refused := s2.Save(map[string]string{"a": "3"})
	if refused.OK || refused.Status != SaveStatusFrozen || !refused.Frozen {
		t.Fatalf("reopen after double failure must still refuse writes, got %+v", refused)
	}
}

// S14: reinstallPendingMarkerLocked only accepts a regular file whose bytes
// equal raw; a different marker, a symlink or a FIFO is rejected untouched.
func TestV072_S14_ReinstallRequiresExactRegularFileBytes(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	raw := []byte(`{"version":1,"entriesDigest":"abc","rawSha256":"def"}`)
	markerPath := filepath.Join(dir, PendingName)

	// Matching file already present -> accepted.
	writeFile(t, markerPath, string(raw))
	if !s.reinstallPendingMarkerLocked(raw) {
		t.Fatalf("exact regular marker must be accepted")
	}

	// Different contents -> rejected, contents untouched.
	writeFile(t, markerPath, `{"version":1,"entriesDigest":"other","rawSha256":"x"}`)
	if s.reinstallPendingMarkerLocked(raw) {
		t.Fatalf("different marker bytes must not be accepted as evidence")
	}
	if got := mustRead(t, markerPath); got != `{"version":1,"entriesDigest":"other","rawSha256":"x"}` {
		t.Fatalf("different marker must stay untouched, got %q", got)
	}

	// Symlink to external sentinel (even with matching bytes) -> rejected, untouched.
	sentinel := filepath.Join(t.TempDir(), "sentinel.json")
	writeFile(t, sentinel, string(raw))
	if err := os.Remove(markerPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(sentinel, markerPath); err != nil {
		t.Fatal(err)
	}
	if s.reinstallPendingMarkerLocked(raw) {
		t.Fatalf("symlink must not be accepted as marker evidence")
	}
	if fi, err := os.Lstat(markerPath); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("symlink must stay untouched: %v %v", fi, err)
	}
	if got := mustRead(t, sentinel); got != string(raw) {
		t.Fatalf("sentinel target must stay untouched, got %q", got)
	}

	// Absent -> exclusive create restores exact bytes.
	if err := os.Remove(markerPath); err != nil {
		t.Fatal(err)
	}
	if !s.reinstallPendingMarkerLocked(raw) {
		t.Fatalf("absent marker must be recreated")
	}
	if got := mustRead(t, markerPath); got != string(raw) {
		t.Fatalf("recreated marker bytes mismatch: %q", got)
	}
}

// S14 at the Save level: a symlink swapped into the marker path during a failed
// cleanup is rejected (never followed/overwritten) and the Save stays frozen.
func TestV072_S14_SymlinkMarkerRejectedAtSaveCleanup(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	if r := s.Save(map[string]string{"a": "1"}); !r.OK {
		t.Fatalf("setup save: %+v", r)
	}
	sentinel := filepath.Join(t.TempDir(), "sentinel.json")
	writeFile(t, sentinel, "sentinel-untouched")
	markerPath := filepath.Join(dir, PendingName)
	s.SetHook(func(stage string) error {
		if stage == "marker_clear_dir_sync" {
			_ = os.Remove(markerPath)
			_ = os.Symlink(sentinel, markerPath)
			return errors.New("injected-clear-sync")
		}
		return nil
	})
	r := s.Save(map[string]string{"a": "2"})
	if r.OK || !r.Frozen {
		t.Fatalf("save with symlink marker evidence must freeze, got %+v", r)
	}
	if !strings.Contains(r.Error, "无法恢复标记证据") && !strings.Contains(r.Error, "重装待确认标记失败") {
		t.Fatalf("expected loud reinstall failure notice, got %q", r.Error)
	}
	if got := mustRead(t, sentinel); got != "sentinel-untouched" {
		t.Fatalf("symlink target must never be written, got %q", got)
	}
	if fi, err := os.Lstat(markerPath); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("symlink must remain untouched, got %v %v", fi, err)
	}
}

// S15: RestoreBackup must re-verify main bytes before replacing; an external
// rewrite injected at restore_rename must be refused with new bytes, backup
// and marker all preserved.
func TestV072_S15_RestoreBackupRejectsExternalMainRewrite(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	if r := s.Save(map[string]string{"a": "v1"}); !r.OK {
		t.Fatalf("setup save v1: %+v", r)
	}
	s.SetHook(func(stage string) error {
		if stage == "verify_final" {
			return errors.New("injected-verify-final")
		}
		return nil
	})
	if r := s.Save(map[string]string{"a": "v2"}); r.OK || !r.Frozen {
		t.Fatalf("setup unconfirmed v2: %+v", r)
	}
	s.SetHook(nil)
	mainPath := filepath.Join(dir, SaveName)
	backupPath := filepath.Join(dir, BackupName)
	markerPath := filepath.Join(dir, PendingName)
	backupSHA := mustHash(t, backupPath)
	if backupSHA == "<missing>" || backupSHA == "" {
		t.Fatalf("backup missing before restore")
	}
	external := []byte(`{"schema":1,"savedAt":"2026-12-26T01:00:00Z","entries":{"a":"external-during-restore"}}`)
	s.SetHook(func(stage string) error {
		if stage == "restore_rename" {
			if err := os.WriteFile(mainPath, external, 0o600); err != nil {
				t.Errorf("inject external rewrite: %v", err)
			}
		}
		return nil
	})
	rec := s.RestoreBackup()
	if rec.OK || rec.Restored || !rec.Frozen || !rec.NeedsRecovery {
		t.Fatalf("external rewrite must abort restore, got %+v", rec)
	}
	if !strings.Contains(rec.Error, "拒绝替换") {
		t.Fatalf("expected refusal message, got %q", rec.Error)
	}
	if got := mustRead(t, mainPath); got != string(external) {
		t.Fatalf("external main must be preserved, got %q", got)
	}
	if got := mustHash(t, backupPath); got != backupSHA {
		t.Fatalf("backup must be unchanged: %s vs %s", got, backupSHA)
	}
	if raw, ok := readIfExists(t, markerPath); !ok || raw == "" {
		t.Fatalf("pending marker must be preserved after aborted restore")
	}
}

// S16: Open must fail closed when the directory identity cannot be recorded
// (Stat failure), and dirInfo == nil must never pass identity checks.
func TestV072_S16_DirIdentityFailClosed(t *testing.T) {
	orig := statDir
	t.Cleanup(func() { statDir = orig })

	// Stat failure during Open: read-only, no writable access.
	dir := t.TempDir()
	statDir = func(string) (os.FileInfo, error) { return nil, syscall.EACCES }
	s := Open(dir)
	if !s.ReadOnly() {
		t.Fatalf("Open with failing Stat must be read-only, locked=%v err=%q", s.Locked(), s.LockError())
	}
	if s.LockError() == "" {
		t.Fatalf("Open with failing Stat must report a lock error")
	}
	loaded := s.Load()
	if loaded.OK || loaded.ReadOnly == false {
		t.Fatalf("Load with unproven dir identity must refuse, got %+v", loaded)
	}
	save := s.Save(map[string]string{"a": "1"})
	if save.OK || save.Published || save.ReadOnly != true || !strings.Contains(save.Error, "目录身份") {
		t.Fatalf("Save with unproven dir identity must be refused, got %+v", save)
	}
	if _, err := os.Stat(filepath.Join(dir, SaveName)); !os.IsNotExist(err) {
		t.Fatalf("no main file may be created when dir identity is unproven: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, PendingName)); !os.IsNotExist(err) {
		t.Fatalf("no marker may be created when dir identity is unproven: %v", err)
	}
	s.Close()

	// Normal open, then dirInfo == nil forced: fail closed.
	statDir = orig
	s2 := newStore(t, dir)
	s2.dirInfo = nil
	if s2.dirIdentityOKLocked() {
		t.Fatalf("dirInfo == nil must fail closed (false)")
	}
	r := s2.Save(map[string]string{"a": "1"})
	if r.OK || r.Status != SaveStatusFailed || !strings.Contains(r.Error, "目录身份") {
		t.Fatalf("Save with nil dirInfo must be refused, got %+v", r)
	}
	s2.Close()

	// Normal open: identity recorded and stable; Stat failure later refuses Save.
	statDir = orig
	s3 := newStore(t, dir)
	if s3.dirInfo == nil {
		t.Fatalf("normal open must record dirInfo")
	}
	statDir = func(string) (os.FileInfo, error) { return nil, syscall.EIO }
	r3 := s3.Save(map[string]string{"a": "2"})
	if r3.OK || r3.Status != SaveStatusFailed || !strings.Contains(r3.Error, "目录身份") {
		t.Fatalf("Save must refuse when directory identity Stat fails, got %+v", r3)
	}
	statDir = orig
	// Replaced directory (rename away + same path new dir): identity mismatch.
	parent := t.TempDir()
	live := filepath.Join(parent, "store")
	if err := os.Mkdir(live, 0o700); err != nil {
		t.Fatal(err)
	}
	s4 := newStore(t, live)
	if err := os.Rename(live, filepath.Join(parent, "store-old")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(live, 0o700); err != nil {
		t.Fatal(err)
	}
	r4 := s4.Save(map[string]string{"a": "3"})
	if r4.OK || r4.Status != SaveStatusFailed || !strings.Contains(r4.Error, "目录身份") {
		t.Fatalf("Save must refuse after directory replacement, got %+v", r4)
	}
}

// S17: writeTempFile read-back must reject a symlink swapped in for the temp
// path (before fix os.ReadFile followed it and accepted matching bytes).
func TestV072_S17_WriteTempFileRejectsSwappedSymlink(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	entries := map[string]string{"a": "1"}
	raw := []byte(`{"schema":1,"savedAt":"2026-12-26T00:00:00Z","entries":{"a":"1"}}`)
	sentinel := filepath.Join(t.TempDir(), "sentinel.json")
	writeFile(t, sentinel, string(raw))
	var swapped string
	s.SetHook(func(stage string) error {
		if stage == "tmp_verify" {
			// Swap the freshly written temp file for a symlink to the sentinel.
			matches, _ := filepath.Glob(filepath.Join(dir, "*.tmp-*"))
			for _, m := range matches {
				_ = os.Remove(m)
				if err := os.Symlink(sentinel, m); err == nil {
					swapped = m
				}
			}
		}
		return nil
	})
	_, err := s.writeTempFile("foldfly_save.json.tmp", raw, entries, "file_sync", "verify_tmp")
	if err == nil {
		t.Fatalf("symlink read-back must be rejected")
	}
	if !strings.Contains(err.Error(), "路径是符号链接") && !strings.Contains(err.Error(), "回读临时存档失败") {
		t.Fatalf("expected symlink read-back error, got %v", err)
	}
	if swapped == "" {
		t.Fatalf("hook did not find temp file to swap")
	}
	if _, lerr := os.Lstat(swapped); !os.IsNotExist(lerr) {
		t.Fatalf("swapped symlink at temp path must be cleaned up, err=%v", lerr)
	}
	if got := mustRead(t, sentinel); got != string(raw) {
		t.Fatalf("sentinel target must be untouched, got %q", got)
	}
	// Save through the public path must also fail safely (pre-publish failure).
	s.SetHook(func(stage string) error {
		if stage == "tmp_verify" {
			matches, _ := filepath.Glob(filepath.Join(dir, "*.tmp-*"))
			for _, m := range matches {
				_ = os.Remove(m)
				_ = os.Symlink(sentinel, m)
			}
		}
		return nil
	})
	r := s.Save(entries)
	if r.OK || r.Published || r.Status != SaveStatusFailed {
		t.Fatalf("Save must fail before publish when temp read-back sees a symlink: %+v", r)
	}
}

// S18: explicit boundary tests pinning the v0.7.1 old contract ruling — backup
// fallback and corrupt/no-backup main stay WRITABLE (ReadOnly unset) and the
// next Save archives the corrupt main bytes as evidence. Fail-closed paths
// (corrupt backup, unsafe main) remain read-only.
func TestV072_S18_BackupFallbackStaysWritableAndArchivesCorruptMain(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	if r := s.Save(map[string]string{"a": "v1"}); !r.OK {
		t.Fatalf("setup v1: %+v", r)
	}
	if r := s.Save(map[string]string{"a": "v2"}); !r.OK {
		t.Fatalf("setup v2: %+v", r)
	}
	// Backup now holds v1 (valid), main is corrupted externally.
	mainPath := filepath.Join(dir, SaveName)
	backupPath := filepath.Join(dir, BackupName)
	corrupt := "{corrupted-main-evidence"
	writeFile(t, mainPath, corrupt)
	backupSHA := mustHash(t, backupPath)
	loaded := s.Load()
	if !loaded.OK || !loaded.Recovered || !loaded.CorruptMain || loaded.ReadOnly {
		t.Fatalf("backup fallback contract: OK=true Recovered=true CorruptMain=true ReadOnly=false, got %+v", loaded)
	}
	if !entriesEqual(loaded.Entries, map[string]string{"a": "v1"}) {
		t.Fatalf("backup fallback entries wrong: %+v", loaded.Entries)
	}
	saved := s.Save(map[string]string{"a": "v3"})
	if !saved.OK || !saved.Published {
		t.Fatalf("backup fallback must remain writable by contract, got %+v", saved)
	}
	if saved.Archived == "" {
		t.Fatalf("corrupt main must be archived as evidence")
	}
	archived, ok := readIfExists(t, filepath.Join(dir, saved.Archived))
	if !ok || archived != corrupt {
		t.Fatalf("archived evidence must equal corrupt main bytes, exists=%v got=%q", ok, archived)
	}
	if got := mustHash(t, backupPath); got != backupSHA {
		t.Fatalf("valid backup must be preserved on fallback save, got %s want %s", got, backupSHA)
	}
}

func TestV072_S18_CorruptMainNoBackupStaysWritableArchivesEvidence(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	mainPath := filepath.Join(dir, SaveName)
	corrupt := "{corrupt-no-backup"
	writeFile(t, mainPath, corrupt)
	loaded := s.Load()
	if loaded.OK || !loaded.CorruptMain || loaded.ReadOnly || loaded.CorruptBackup {
		t.Fatalf("corrupt main no backup contract: OK=false CorruptMain=true ReadOnly=false, got %+v", loaded)
	}
	saved := s.Save(map[string]string{"a": "fresh"})
	if !saved.OK || !saved.Published {
		t.Fatalf("corrupt main no backup must remain writable by contract, got %+v", saved)
	}
	if saved.Archived == "" {
		t.Fatalf("corrupt main must be archived")
	}
	archived, ok := readIfExists(t, filepath.Join(dir, saved.Archived))
	if !ok || archived != corrupt {
		t.Fatalf("archived bytes mismatch: exists=%v got=%q", ok, archived)
	}
}

func TestV072_S18_CorruptBackupAndUnsafeMainStayReadOnly(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	if r := s.Save(map[string]string{"a": "v1"}); !r.OK {
		t.Fatalf("setup v1: %+v", r)
	}
	writeFile(t, filepath.Join(dir, SaveName), "{corrupt-main")
	writeFile(t, filepath.Join(dir, BackupName), "{corrupt-backup")
	loaded := s.Load()
	if loaded.OK || !loaded.ReadOnly || !loaded.CorruptBackup || !loaded.CorruptMain {
		t.Fatalf("corrupt backup must fail closed read-only, got %+v", loaded)
	}
	s.Close()

	dir2 := t.TempDir()
	s2 := newStore(t, dir2)
	outside := filepath.Join(t.TempDir(), "outside.json")
	writeFile(t, outside, `{"schema":1,"savedAt":"x","entries":{"a":"secret"}}`)
	if err := os.Symlink(outside, filepath.Join(dir2, SaveName)); err != nil {
		t.Fatal(err)
	}
	loaded2 := s2.Load()
	if loaded2.OK || !loaded2.ReadOnly || !loaded2.UnsafePath {
		t.Fatalf("unsafe main must fail closed read-only, got %+v", loaded2)
	}
	r := s2.Save(map[string]string{"a": "x"})
	if r.OK || r.Published {
		t.Fatalf("unsafe main must refuse Save, got %+v", r)
	}
}

// S19: rollback must never overwrite an external main that appeared after the
// corrupt archive was moved away (old os.Rename silently clobbered it).
func TestV072_S19_RollbackLinkDoesNotOverwriteExternalMain(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	mainPath := filepath.Join(dir, SaveName)
	corrupt := "{corrupt-main-for-archive"
	writeFile(t, mainPath, corrupt)
	external := []byte(`{"schema":1,"savedAt":"2026-12-26T02:00:00Z","entries":{"a":"external-new"}}`)
	s.SetHook(func(stage string) error {
		if stage == "publish_rename" {
			// External new main appears after archive moved the corrupt main away.
			if err := os.WriteFile(mainPath, external, 0o600); err != nil {
				t.Errorf("inject external main: %v", err)
			}
			return errors.New("injected-publish-fail")
		}
		return nil
	})
	r := s.Save(map[string]string{"a": "v2"})
	if r.OK || r.Published || !r.Frozen || r.Status != SaveStatusFrozen {
		t.Fatalf("failed rollback with external main must freeze, got %+v", r)
	}
	if got := mustRead(t, mainPath); got != string(external) {
		t.Fatalf("external main must survive rollback, got %q", got)
	}
	foundArchive := false
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "foldfly_save.corrupt-") || strings.HasPrefix(e.Name(), "foldfly_save.json.corrupt-") {
			raw, _ := readIfExists(t, filepath.Join(dir, e.Name()))
			if raw == corrupt {
				foundArchive = true
			}
		}
	}
	if !foundArchive {
		names := []string{}
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("archived corrupt main evidence must survive alongside external main; dir=%v", names)
	}
	if _, ok := readIfExists(t, filepath.Join(dir, PendingName)); !ok {
		t.Fatalf("pending marker must remain while frozen")
	}
}

// S19(b): publish must re-verify main/backup bytes immediately before replace;
// an external rewrite injected at publish_rename (returning nil) must abort
// publish and survive, freezing the store.
func TestV072_S19_PublishRechecksBeforeReplace(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	if r := s.Save(map[string]string{"a": "v1"}); !r.OK {
		t.Fatalf("setup v1: %+v", r)
	}
	mainPath := filepath.Join(dir, SaveName)
	backupPath := filepath.Join(dir, BackupName)
	external := []byte(`{"schema":1,"savedAt":"2026-12-26T03:00:00Z","entries":{"a":"external-pre-publish"}}`)
	s.SetHook(func(stage string) error {
		if stage == "publish_rename" {
			if err := os.WriteFile(mainPath, external, 0o600); err != nil {
				t.Errorf("inject external rewrite: %v", err)
			}
			return nil // nil error: only the pre-publish re-check can catch this
		}
		return nil
	})
	r := s.Save(map[string]string{"a": "v2"})
	if r.OK || r.Published || !r.Frozen || r.Status != SaveStatusFrozen {
		t.Fatalf("external rewrite before publish must abort and freeze, got %+v", r)
	}
	if got := mustRead(t, mainPath); got != string(external) {
		t.Fatalf("external main must survive aborted publish, got %q", got)
	}
	if _, ok := readIfExists(t, backupPath); ok {
		t.Fatalf("rotated backup must be rolled back when preflight had no backup")
	}
	if !strings.Contains(r.Error, "外部变化") {
		t.Fatalf("expected external-change reason, got %q", r.Error)
	}
	if _, ok := readIfExists(t, filepath.Join(dir, PendingName)); !ok {
		t.Fatalf("pending marker must remain while frozen")
	}
	// The external bytes must remain intact after a restart (frozen pending).
	s.Close()
	s2 := newStore(t, dir)
	refused := s2.Save(map[string]string{"a": "v3"})
	if refused.OK || refused.Status != SaveStatusFrozen {
		t.Fatalf("reopen must refuse writes, got %+v", refused)
	}
	if got := mustRead(t, mainPath); got != string(external) {
		t.Fatalf("external main must remain after reopen, got %q", got)
	}
}
