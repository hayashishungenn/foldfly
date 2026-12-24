package desktopstore

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func mustHash(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		return "<missing>"
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(raw)
}

func tempLeftovers(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			out = append(out, e.Name())
		}
	}
	return out
}

func newStore(t *testing.T, dir string) *Store {
	t.Helper()
	s := Open(dir)
	t.Cleanup(s.Close)
	if !s.Locked() {
		t.Fatalf("expected lock, got read-only: %s", s.LockError())
	}
	return s
}

func TestSaveLoadAtomicBackupAndHashes(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	if s.Backend() != "flock" && s.Backend() != "LockFileEx" {
		t.Fatalf("unexpected backend %q", s.Backend())
	}
	empty := s.Load()
	if !empty.OK || !empty.Empty || len(empty.Entries) != 0 {
		t.Fatalf("empty load wrong: %+v", empty)
	}
	v1 := map[string]string{"a": "1", "b": "{json}"}
	r1 := s.Save(v1)
	if !r1.OK || !r1.Published || !r1.MainChanged || r1.Warning != "" || r1.Error != "" {
		t.Fatalf("first save wrong: %+v", r1)
	}
	if got := mustHash(t, filepath.Join(dir, SaveName)); got != r1.MainSHA256 {
		t.Fatalf("main sha mismatch: %s vs %s", got, r1.MainSHA256)
	}
	if _, err := os.Stat(filepath.Join(dir, BackupName)); !os.IsNotExist(err) {
		t.Fatalf("backup must not exist after first save")
	}
	if left := tempLeftovers(t, dir); len(left) != 0 {
		t.Fatalf("temp leftovers: %v", left)
	}
	parsed, err := parseSave([]byte(mustRead(t, filepath.Join(dir, SaveName))))
	if err != nil || !entriesEqual(parsed.Entries, v1) || parsed.Schema != 1 || parsed.SavedAt == "" {
		t.Fatalf("saved doc wrong: %+v err=%v", parsed, err)
	}
	l1 := s.Load()
	if !l1.OK || l1.ReadOnly || !entriesEqual(l1.Entries, v1) || l1.Recovered {
		t.Fatalf("load v1 wrong: %+v", l1)
	}
	v2 := map[string]string{"a": "2", "c": "three"}
	r2 := s.Save(v2)
	if !r2.OK || !r2.Published {
		t.Fatalf("second save wrong: %+v", r2)
	}
	if r2.BackupSHA256 != r1.MainSHA256 || r2.BackupSHA256 == "" {
		t.Fatalf("backup sha mismatch: %+v", r2)
	}
	bak, err := parseSave([]byte(mustRead(t, filepath.Join(dir, BackupName))))
	if err != nil || !entriesEqual(bak.Entries, v1) {
		t.Fatalf("backup content wrong: %+v err=%v", bak, err)
	}
	cur, err := parseSave([]byte(mustRead(t, filepath.Join(dir, SaveName))))
	if err != nil || !entriesEqual(cur.Entries, v2) {
		t.Fatalf("main content wrong: %+v err=%v", cur, err)
	}
	// Empty entries map is valid.
	if r3 := s.Save(map[string]string{}); !r3.OK {
		t.Fatalf("empty entries save failed: %+v", r3)
	}
	// Invalid entry (contains NUL in key) refused without touching files.
	before := mustHash(t, filepath.Join(dir, SaveName))
	bad := s.Save(map[string]string{"bad\x00key": "v"})
	if bad.OK || bad.Published || bad.Error == "" {
		t.Fatalf("NUL key accepted: %+v", bad)
	}
	if mustHash(t, filepath.Join(dir, SaveName)) != before {
		t.Fatal("refused save changed main")
	}
	// Oversized payload refused.
	big := map[string]string{"k": strings.Repeat("x", MaxSaveBytes+1)}
	over := s.Save(big)
	if over.OK || over.Published || !strings.Contains(over.Error, "过大") {
		t.Fatalf("oversized save not refused: %+v", over)
	}
}

func TestSaveTruthfulFaultStages(t *testing.T) {
	prePublish := []string{
		"write", "file_sync", "verify_tmp", "read_main",
		"backup_sync", "backup_verify", "backup_rename", "publish_rename",
	}
	for _, stage := range prePublish {
		t.Run("fail_"+stage, func(t *testing.T) {
			dir := t.TempDir()
			s := newStore(t, dir)
			v1 := map[string]string{"v": "1"}
			v2 := map[string]string{"v": "2"}
			if r := s.Save(v1); !r.OK {
				t.Fatal(r)
			}
			if r := s.Save(v2); !r.OK {
				t.Fatal(r)
			}
			beforeMain := mustHash(t, filepath.Join(dir, SaveName))
			beforeBak := mustHash(t, filepath.Join(dir, BackupName))
			beforeTemps := tempLeftovers(t, dir)
			s.Hook = func(st string) error {
				if st == stage {
					return errors.New("injected-" + st)
				}
				return nil
			}
			v3 := map[string]string{"v": "3"}
			r := s.Save(v3)
			s.Hook = nil
			if r.OK || r.Published || r.MainChanged {
				t.Fatalf("stage %s: unexpected success flags: %+v", stage, r)
			}
			if r.Error == "" || !strings.Contains(r.Error, "injected-"+stage) {
				t.Fatalf("stage %s: error not truthful: %+v", stage, r)
			}
			if mustHash(t, filepath.Join(dir, SaveName)) != beforeMain {
				t.Fatalf("stage %s: main changed", stage)
			}
			if mustHash(t, filepath.Join(dir, BackupName)) != beforeBak {
				t.Fatalf("stage %s: backup changed", stage)
			}
			if got := tempLeftovers(t, dir); len(got) != len(beforeTemps) {
				t.Fatalf("stage %s: temp leftovers %v", stage, got)
			}
			// Truthful read-back: disk still has v2.
			l := s.Load()
			if !l.OK || l.Entries["v"] != "2" {
				t.Fatalf("stage %s: load after failure wrong: %+v", stage, l)
			}
			// Retry after clearing the fault saves exactly once.
			retry := s.Save(v3)
			if !retry.OK || !retry.Published {
				t.Fatalf("stage %s: retry failed: %+v", stage, retry)
			}
			if got := s.Load().Entries["v"]; got != "3" {
				t.Fatalf("stage %s: retry content %q", stage, got)
			}
		})
	}

	// Post-publish dir sync failure: save happened; report truth as warning.
	t.Run("dir_sync_warning", func(t *testing.T) {
		dir := t.TempDir()
		s := newStore(t, dir)
		if r := s.Save(map[string]string{"v": "1"}); !r.OK {
			t.Fatal(r)
		}
		s.Hook = func(st string) error {
			if st == "dir_sync" {
				return syscall.EIO
			}
			return nil
		}
		r := s.Save(map[string]string{"v": "2"})
		s.Hook = nil
		if !r.OK || !r.Published || !r.MainChanged {
			t.Fatalf("dir_sync failure must still report published save: %+v", r)
		}
		if !strings.Contains(r.Warning, "目录同步失败") || r.Error != "" {
			t.Fatalf("warning wording wrong: %+v", r)
		}
		if s.Load().Entries["v"] != "2" {
			t.Fatal("published content missing")
		}
	})

	// Post-publish verification failure: must NOT report as not-saved; truthful error.
	t.Run("verify_final_truth", func(t *testing.T) {
		dir := t.TempDir()
		s := newStore(t, dir)
		if r := s.Save(map[string]string{"v": "1"}); !r.OK {
			t.Fatal(r)
		}
		s.Hook = func(st string) error {
			if st == "verify_final" {
				return errors.New("injected-verify-final")
			}
			return nil
		}
		r := s.Save(map[string]string{"v": "2"})
		s.Hook = nil
		if r.OK || r.Error == "" {
			t.Fatalf("verify_final failure must be an error: %+v", r)
		}
		if !r.Published || !r.MainChanged {
			t.Fatalf("verify_final failure must report published truth: %+v", r)
		}
		if !strings.Contains(r.Error, "已替换") || !strings.Contains(r.Error, "injected-verify-final") {
			t.Fatalf("verify_final error not truthful: %+v", r)
		}
		if r.MainSHA256 == "" || r.BackupSHA256 == "" {
			t.Fatalf("hashes missing: %+v", r)
		}
		// Main is actually the new content; backup is the valid previous generation.
		if s.Load().Entries["v"] != "2" {
			t.Fatal("main not actually replaced")
		}
	})

	// ENOSPC simulation from write stage.
	t.Run("enospc", func(t *testing.T) {
		dir := t.TempDir()
		s := newStore(t, dir)
		if r := s.Save(map[string]string{"v": "1"}); !r.OK {
			t.Fatal(r)
		}
		before := mustHash(t, filepath.Join(dir, SaveName))
		s.Hook = func(st string) error {
			if st == "write" {
				return syscall.ENOSPC
			}
			return nil
		}
		r := s.Save(map[string]string{"v": "2"})
		s.Hook = nil
		if r.OK || r.Published || !strings.Contains(r.Error, "no space") {
			t.Fatalf("ENOSPC handling wrong: %+v", r)
		}
		if mustHash(t, filepath.Join(dir, SaveName)) != before {
			t.Fatal("main changed on ENOSPC")
		}
	})
}

func TestCorruptMainArchiveAndFailurePreservation(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	v1 := map[string]string{"v": "1"}
	v2 := map[string]string{"v": "2"}
	if r := s.Save(v1); !r.OK {
		t.Fatal(r)
	}
	if r := s.Save(v2); !r.OK {
		t.Fatal(r)
	}
	// Corrupt main, keep valid backup (v1).
	mainPath := filepath.Join(dir, SaveName)
	bakPath := filepath.Join(dir, BackupName)
	corruptRaw := "{corrupt main"
	writeFile(t, mainPath, corruptRaw)
	beforeBak := mustHash(t, bakPath)
	l := s.Load()
	if !l.OK || !l.Recovered || l.Entries["v"] != "1" || !strings.Contains(l.Notice, "备份") {
		t.Fatalf("corrupt main recovery wrong: %+v", l)
	}
	if mustRead(t, mainPath) != corruptRaw {
		t.Fatal("load modified corrupt main")
	}
	// Archive failure: save must abort before overwriting, corrupt main + backup intact.
	s.Hook = func(st string) error {
		if st == "archive_rename" {
			return errors.New("injected-archive")
		}
		return nil
	}
	r := s.Save(v2)
	s.Hook = nil
	if r.OK || r.Published || !strings.Contains(r.Error, "injected-archive") {
		t.Fatalf("archive failure not reported: %+v", r)
	}
	if mustRead(t, mainPath) != corruptRaw {
		t.Fatal("archive failure lost corrupt main evidence")
	}
	if mustHash(t, bakPath) != beforeBak {
		t.Fatal("archive failure changed backup")
	}
	if left := tempLeftovers(t, dir); len(left) != 0 {
		t.Fatalf("temp leftovers after archive failure: %v", left)
	}
	// Retry: corrupt main archived, backup untouched (still valid v1), new main written.
	fixed := time.Unix(1798000000, 0).UTC()
	s.Now = func() time.Time { return fixed }
	r = s.Save(v2)
	if !r.OK || !r.Published || r.Archived == "" {
		t.Fatalf("save after corrupt main failed: %+v", r)
	}
	if mustRead(t, filepath.Join(dir, r.Archived)) != corruptRaw {
		t.Fatal("archived corrupt bytes wrong")
	}
	if mustHash(t, bakPath) != beforeBak {
		t.Fatal("good backup overwritten while archiving corrupt main")
	}
	if got := s.Load(); !got.OK || got.Recovered || got.Entries["v"] != "2" {
		t.Fatalf("load after archive/save wrong: %+v", got)
	}
	// Second corrupt archive in the same unix second gets a unique name and keeps both.
	writeFile(t, mainPath, "second corrupt")
	r2 := s.Save(v1)
	if !r2.OK || r2.Archived == "" || r2.Archived == r.Archived {
		t.Fatalf("second corrupt archive naming wrong: %+v vs %s", r2, r.Archived)
	}
	if mustRead(t, filepath.Join(dir, r2.Archived)) != "second corrupt" {
		t.Fatal("second corrupt archive content wrong")
	}
	if mustRead(t, filepath.Join(dir, r.Archived)) != corruptRaw {
		t.Fatal("first corrupt archive disturbed")
	}
}

func TestEmptyAndNoBackupAndSchemaCorrupt(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	mainPath := filepath.Join(dir, SaveName)
	writeFile(t, mainPath, "")
	l := s.Load()
	if l.OK || !l.CorruptMain || !strings.Contains(l.Notice, "为空文件") || l.NoticeTone != "warn" {
		t.Fatalf("empty main no backup wrong: %+v", l)
	}
	if mustRead(t, mainPath) != "" {
		t.Fatal("load modified empty main")
	}
	s.Now = func() time.Time { return time.Unix(1798000100, 0).UTC() }
	r := s.Save(map[string]string{"a": "b"})
	if !r.OK || r.Archived == "" {
		t.Fatalf("save after empty main failed: %+v", r)
	}
	if mustRead(t, filepath.Join(dir, r.Archived)) != "" {
		t.Fatal("archived empty main should stay empty evidence")
	}
	// Invalid schema / non-string value / trailing content rejected by parseSave.
	for _, raw := range []string{
		`{"schema":2,"entries":{}}`,
		`{"schema":1,"entries":{"a":1}}`,
		`{"schema":1,"entries":[]}`,
		`{"schema":1,"entries":{"a":null}}`,
		`{"schema":1,"entries":{}} trailing`,
		`null`, `[]`, `""`,
		`{"schema":1,"entries":{},"schema":1}`,
	} {
		if _, err := parseSave([]byte(raw)); err == nil {
			t.Errorf("parseSave accepted invalid doc: %s", raw)
		}
	}
	// Missing main with valid backup recovers (read-only load).
	dir2 := t.TempDir()
	writeFile(t, filepath.Join(dir2, BackupName), `{"schema":1,"savedAt":"t","entries":{"k":"v"}}`)
	s2 := newStore(t, dir2)
	l2 := s2.Load()
	if !l2.OK || !l2.Recovered || l2.Entries["k"] != "v" || !strings.Contains(l2.Notice, "缺失") {
		t.Fatalf("missing-main recovery wrong: %+v", l2)
	}
}

func TestSymlinkAndLegacyLockSafety(t *testing.T) {
	// 1) Symlink lock path refused, symlink target untouched.
	base := t.TempDir()
	realTarget := filepath.Join(base, "target.flock")
	writeFile(t, realTarget, "keep")
	dir := filepath.Join(base, "symlock")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realTarget, filepath.Join(dir, LockName)); err != nil {
		t.Fatal(err)
	}
	s := Open(dir)
	if s.Locked() || !s.ReadOnly() || s.LockError() == "" {
		t.Fatalf("symlink lock must be refused read-only: %+v", s)
	}
	s.Close()
	if mustRead(t, realTarget) != "keep" {
		t.Fatal("symlink target modified")
	}
	if info, err := os.Lstat(filepath.Join(dir, LockName)); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("symlink lock path was replaced")
	}

	// 2) Legacy directory lock: read-only, not removed/renamed, entries still viewable, Save refused.
	for _, legacy := range []struct {
		name  string
		setup func(dir string)
	}{
		{"legacy_dir", func(d string) {
			_ = os.MkdirAll(filepath.Join(d, LegacyLockName), 0o700)
			writeFile(t, filepath.Join(d, LegacyLockName, "owner.json"), `{"pid":99999999}`)
		}},
		{"legacy_empty_dir", func(d string) { _ = os.MkdirAll(filepath.Join(d, LegacyLockName), 0o700) }},
		{"legacy_file", func(d string) { writeFile(t, filepath.Join(d, LegacyLockName), "unknown") }},
	} {
		t.Run(legacy.name, func(t *testing.T) {
			d := filepath.Join(base, legacy.name)
			if err := os.MkdirAll(d, 0o700); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(d, SaveName), `{"schema":1,"savedAt":"t","entries":{"k":"v"}}`)
			legacy.setup(d)
			s := Open(d)
			if s.Locked() || !s.ReadOnly() || !s.LegacyLock() || !strings.Contains(s.LockError(), "旧版") {
				t.Fatalf("legacy lock not treated conservatively: locked=%v ro=%v err=%q", s.Locked(), s.ReadOnly(), s.LockError())
			}
			l := s.Load()
			if !l.OK || l.Entries["k"] != "v" || !l.ReadOnly || !l.LegacyLock {
				t.Fatalf("read-only legacy view should still show entries: %+v", l)
			}
			beforeMain := mustHash(t, filepath.Join(d, SaveName))
			r := s.Save(map[string]string{"k": "changed"})
			if r.OK || r.Published || r.Error == "" {
				t.Fatalf("save under legacy lock must be refused: %+v", r)
			}
			if mustHash(t, filepath.Join(d, SaveName)) != beforeMain {
				t.Fatal("legacy-locked save modified main")
			}
			s.Close()
			if _, err := os.Lstat(filepath.Join(d, LegacyLockName)); err != nil {
				t.Fatalf("legacy lock path was removed: %v", err)
			}
			if _, err := os.Lstat(filepath.Join(d, LockName)); !os.IsNotExist(err) {
				t.Fatalf("must not create OS lock file while legacy lock present")
			}
		})
	}

	// 3) Symlink main file: Load refuses unsafe path; Save refuses; target untouched.
	d := filepath.Join(base, "symmain")
	if err := os.MkdirAll(d, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(base, "secret.json")
	writeFile(t, target, `{"schema":1,"savedAt":"t","entries":{"k":"secret"}}`)
	if err := os.Symlink(target, filepath.Join(d, SaveName)); err != nil {
		t.Fatal(err)
	}
	s = newStore(t, d)
	l := s.Load()
	if l.OK || !l.UnsafePath || !strings.Contains(l.Notice, "符号链接") {
		t.Fatalf("symlink main must be unsafe: %+v", l)
	}
	r := s.Save(map[string]string{"k": "new"})
	if r.OK || r.Published || !strings.Contains(r.Error, "符号链接") {
		t.Fatalf("save over symlink main must be refused: %+v", r)
	}
	if mustRead(t, target) == "" || mustRead(t, target) == `{"schema":1,"savedAt":"t","entries":{"k":"new"}}` {
		t.Fatal("symlink target modified")
	}
	if info, err := os.Lstat(filepath.Join(d, SaveName)); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("symlink main replaced instead of refused")
	}
}

func TestPermissionDeniedKeepsMain(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	if r := s.Save(map[string]string{"v": "1"}); !r.OK {
		t.Fatal(r)
	}
	before := mustHash(t, filepath.Join(dir, SaveName))
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	r := s.Save(map[string]string{"v": "2"})
	if r.OK || r.Published || r.Error == "" {
		t.Fatalf("save into read-only dir should fail: %+v", r)
	}
	if mustHash(t, filepath.Join(dir, SaveName)) != before {
		t.Fatal("main changed despite permission failure")
	}
	os.Chmod(dir, 0o700)
	// Retry after permission restored succeeds.
	if r := s.Save(map[string]string{"v": "2"}); !r.OK {
		t.Fatalf("retry failed: %+v", r)
	}
}

func TestSameProcessDifferentHandlesConflict(t *testing.T) {
	dir := t.TempDir()
	a := Open(dir)
	defer a.Close()
	if !a.Locked() {
		t.Fatalf("A lock failed: %s", a.LockError())
	}
	b := Open(dir)
	defer b.Close()
	if b.Locked() || !b.ReadOnly() || !strings.Contains(b.LockError(), "OS 文件锁") {
		t.Fatalf("B must be read-only while A holds lock: locked=%v ro=%v err=%q", b.Locked(), b.ReadOnly(), b.LockError())
	}
	if r := b.Save(map[string]string{"x": "1"}); r.OK || r.Published {
		t.Fatalf("B save must fail read-only: %+v", r)
	}
	if !a.Locked() {
		t.Fatal("B probing disturbed A's lock")
	}
	if r := a.Save(map[string]string{"x": "1"}); !r.OK {
		t.Fatalf("A save failed: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(dir, LockName)); err != nil {
		t.Fatal("lock file was removed while held")
	}
	a.Close()
	// Lock file stays (never unlinked), but lock is released for a new handle.
	if _, err := os.Stat(filepath.Join(dir, LockName)); err != nil {
		t.Fatal("lock file unlinked on close")
	}
	c := Open(dir)
	defer c.Close()
	if !c.Locked() {
		t.Fatalf("C cannot acquire after A closed: %s", c.LockError())
	}
}

func TestStaleTempAndJSONRoundTrip(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, ".foldfly_save.json.tmp-999-1-deadbeef")
	writeFile(t, stale, "stale-crash-temp")
	s := newStore(t, dir)
	if l := s.Load(); !l.OK || !l.Empty {
		t.Fatalf("stale temp should be ignored: %+v", l)
	}
	if r := s.Save(map[string]string{"a": "b"}); !r.OK {
		t.Fatalf("save with stale temp failed: %+v", r)
	}
	if mustRead(t, stale) != "stale-crash-temp" {
		t.Fatal("unrelated stale temp was modified or removed")
	}
	// JSON encoding of saved entries uses plain object semantics.
	raw := mustRead(t, filepath.Join(dir, SaveName))
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatal(err)
	}
	if _, ok := doc["entries"]; !ok {
		t.Fatal("entries missing in saved JSON")
	}
	_ = fmt.Sprintf
	_ = time.Now
}

// ---------------------------------------------------------------------------
// Stage 4 P0: published-but-unconfirmed truth, write freeze and digest recovery
// ---------------------------------------------------------------------------

func TestConfirmedDurabilityWarningIsSaved(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	if r := s.Save(map[string]string{"v": "1"}); r.Status != SaveStatusSaved || !r.OK || !r.Confirmed || r.NeedsRecovery || r.Frozen {
		t.Fatalf("initial save not confirmed-saved: %+v", r)
	}
	s.Hook = func(stage string) error {
		if stage == "dir_sync" {
			return syscall.EIO
		}
		return nil
	}
	r := s.Save(map[string]string{"v": "2"})
	s.Hook = nil
	if r.Status != SaveStatusSaved || !r.OK || !r.Published || !r.Confirmed || r.NeedsRecovery || r.Frozen {
		t.Fatalf("dir_sync failure with confirmed read-back must stay saved: %+v", r)
	}
	if !strings.Contains(r.Warning, "目录同步失败") || r.Error != "" {
		t.Fatalf("dir_sync warning text wrong: %+v", r)
	}
	if r.MainSHA256 != mustHash(t, filepath.Join(dir, SaveName)) {
		t.Fatalf("main hash mismatch: result=%s disk=%s", r.MainSHA256, mustHash(t, filepath.Join(dir, SaveName)))
	}
	if r.EntriesDigest != entriesDigest(map[string]string{"v": "2"}) {
		t.Fatalf("entries digest wrong: %+v", r)
	}
	// Save is not frozen: another save rotates v2 into backup and confirms v3.
	r3 := s.Save(map[string]string{"v": "3"})
	if r3.Status != SaveStatusSaved || !r3.OK || !r3.Confirmed {
		t.Fatalf("save after durability warning failed: %+v", r3)
	}
	if got := mustRead(t, filepath.Join(dir, BackupName)); !strings.Contains(got, `"v":"2"`) {
		t.Fatalf("backup is not previous confirmed generation: %s", got)
	}
}

func TestVerifyFinalUnconfirmedFreezesAndRecovers(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	if r := s.Save(map[string]string{"v": "1"}); !r.OK {
		t.Fatal(r)
	}
	mainPath := filepath.Join(dir, SaveName)
	bakPath := filepath.Join(dir, BackupName)

	s.Hook = func(stage string) error {
		if stage == "verify_final" {
			return errors.New("injected-verify-final")
		}
		return nil
	}
	r := s.Save(map[string]string{"v": "2"})
	s.Hook = nil
	// Structured fields: published, unconfirmed, frozen, hashes and digest present.
	if r.OK || r.Status != SaveStatusUnconfirmed || !r.Published || !r.MainChanged || r.Confirmed || !r.NeedsRecovery || !r.Frozen {
		t.Fatalf("verify_final must be structured unconfirmed: %+v", r)
	}
	if !strings.Contains(r.Error, "已替换") || !strings.Contains(r.Error, "injected-verify-final") {
		t.Fatalf("unconfirmed error not truthful: %+v", r)
	}
	mainHash2 := mustHash(t, mainPath)
	bakHash1 := mustHash(t, bakPath)
	if r.MainSHA256 != mainHash2 || r.BackupSHA256 != bakHash1 {
		t.Fatalf("hashes do not match disk: %+v main=%s backup=%s", r, mainHash2, bakHash1)
	}
	if r.EntriesDigest != entriesDigest(map[string]string{"v": "2"}) {
		t.Fatalf("expected entries digest missing: %+v", r)
	}
	if got := mustRead(t, mainPath); !strings.Contains(got, `"v":"2"`) {
		t.Fatalf("main not actually replaced by the published content: %s", got)
	}
	if got := mustRead(t, bakPath); !strings.Contains(got, `"v":"1"`) {
		t.Fatalf("backup must keep previous valid generation: %s", got)
	}

	// A second write attempt while pending is refused untouched (no auto retry,
	// no rotation, main/backup byte-identical).
	beforeMain, beforeBak := mustHash(t, mainPath), mustHash(t, bakPath)
	r2 := s.Save(map[string]string{"v": "999"})
	if r2.OK || r2.Published || r2.MainChanged || r2.Status != SaveStatusFrozen || !r2.Frozen || !r2.NeedsRecovery {
		t.Fatalf("second save while frozen must be refused with structured frozen result: %+v", r2)
	}
	if r2.EntriesDigest != r.EntriesDigest {
		t.Fatalf("frozen refusal lost expected digest: %+v", r2)
	}
	if mustHash(t, mainPath) != beforeMain || mustHash(t, bakPath) != beforeBak {
		t.Fatalf("frozen refusal modified files: main %s->%s backup %s->%s", beforeMain, mustHash(t, mainPath), beforeBak, mustHash(t, bakPath))
	}
	if len(tempLeftovers(t, dir)) != 0 {
		t.Fatalf("frozen refusal left temp files: %v", tempLeftovers(t, dir))
	}

	// Recovery reloads the main from disk, matches the pending digest and unlocks.
	rec := s.Recover()
	if !rec.OK || !rec.Recovered || !rec.MatchesPending || rec.NeedsRecovery || rec.Frozen {
		t.Fatalf("recover should confirm main digest and lift freeze: %+v", rec)
	}
	if rec.MainSHA256 != mainHash2 || rec.BackupSHA256 != bakHash1 || rec.EntriesDigest != r.EntriesDigest {
		t.Fatalf("recover hashes/digests wrong: %+v", rec)
	}
	if rec.Entries["v"] != "2" {
		t.Fatalf("recover did not reload published entries: %+v", rec.Entries)
	}
	// After recovery a new save proceeds and rotates v2 to backup.
	r3 := s.Save(map[string]string{"v": "3"})
	if !r3.OK || r3.Status != SaveStatusSaved || !r3.Confirmed || r3.Frozen {
		t.Fatalf("save after successful recovery failed: %+v", r3)
	}
	if got := mustRead(t, mainPath); !strings.Contains(got, `"v":"3"`) {
		t.Fatalf("main not v3 after recovered save: %s", got)
	}
	if got := mustRead(t, bakPath); !strings.Contains(got, `"v":"2"`) {
		t.Fatalf("backup not v2 after recovered save: %s", got)
	}
	// Recover with no pending publish only reloads.
	clean := s.Recover()
	if !clean.OK || clean.Recovered || clean.NeedsRecovery || clean.Frozen || clean.Entries["v"] != "3" {
		t.Fatalf("clean reload result wrong: %+v", clean)
	}
}

func TestRealReadBackCorruptionStaysFrozenAndPreservesEvidence(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	if r := s.Save(map[string]string{"v": "1"}); !r.OK {
		t.Fatal(r)
	}
	mainPath := filepath.Join(dir, SaveName)
	bakPath := filepath.Join(dir, BackupName)
	// Real on-disk anomaly: after the atomic publish, the main file is corrupted
	// externally before final read-back. Save must detect the actual bytes.
	s.Hook = func(stage string) error {
		if stage == "post_publish" {
			return os.WriteFile(mainPath, []byte("{corrupted-by-external-writer"), 0o600)
		}
		return nil
	}
	r := s.Save(map[string]string{"v": "2"})
	s.Hook = nil
	if r.OK || r.Status != SaveStatusUnconfirmed || !r.Published || !r.MainChanged || r.Confirmed || !r.NeedsRecovery || !r.Frozen {
		t.Fatalf("real read-back corruption must be structured unconfirmed: %+v", r)
	}
	if !strings.Contains(r.Error, "已替换") || !strings.Contains(r.Error, "回读") {
		t.Fatalf("corruption error not truthful: %+v", r)
	}
	mainRaw := mustRead(t, mainPath)
	mainHash := mustHash(t, mainPath)
	bakHash := mustHash(t, bakPath)
	if !strings.Contains(mustRead(t, bakPath), `"v":"1"`) {
		t.Fatalf("backup must hold previous valid generation: %s", mustRead(t, bakPath))
	}
	if mainRaw != "{corrupted-by-external-writer" || r.MainSHA256 != mainHash || r.BackupSHA256 != bakHash {
		t.Fatalf("hashes do not reflect real disk: %+v raw=%q", r, mainRaw)
	}

	// Recovery against the corrupted main fails and keeps the freeze; nothing is written.
	rec := s.Recover()
	if rec.OK || rec.Recovered || rec.MatchesPending || !rec.NeedsRecovery || !rec.Frozen || rec.Error == "" {
		t.Fatalf("recover must fail on corrupted main and keep freeze: %+v", rec)
	}
	if !strings.Contains(rec.Error, "无法解析") || rec.MainSHA256 != mainHash || rec.BackupSHA256 != bakHash {
		t.Fatalf("recover error/hash wrong: %+v", rec)
	}
	r2 := s.Save(map[string]string{"v": "3"})
	if r2.OK || r2.Status != SaveStatusFrozen || !r2.Frozen {
		t.Fatalf("save after failed recovery must stay frozen: %+v", r2)
	}
	if mustRead(t, mainPath) != mainRaw || mustHash(t, bakPath) != bakHash {
		t.Fatalf("failed recovery/frozen save modified evidence: main=%q bak=%s", mustRead(t, mainPath), mustHash(t, bakPath))
	}

	// Restart: a fresh store (after the previous instance closed/released its
	// lock) loads the backup fallback and reports the corrupt main, never
	// silently deleting it.
	s.Close()
	s2 := newStore(t, dir)
	loaded := s2.Load()
	if !loaded.OK || !loaded.Recovered || !loaded.CorruptMain || loaded.Entries["v"] != "1" {
		t.Fatalf("restart should fall back to one-generation backup: %+v", loaded)
	}
	if !strings.Contains(loaded.Notice, "从备份恢复") {
		t.Fatalf("restart notice must explain backup fallback: %q", loaded.Notice)
	}
	if mustRead(t, mainPath) != mainRaw || mustHash(t, bakPath) != bakHash {
		t.Fatalf("Load must not modify main or backup: main=%q bak=%s", mustRead(t, mainPath), mustHash(t, bakPath))
	}
}

func TestReadBackMismatchAndDigestRecovery(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	if r := s.Save(map[string]string{"v": "1"}); !r.OK {
		t.Fatal(r)
	}
	mainPath := filepath.Join(dir, SaveName)
	bakPath := filepath.Join(dir, BackupName)
	// A lock-ignoring external writer replaces main with a *valid but different*
	// document between publish and read-back.
	other := `{"schema":1,"savedAt":"external","entries":{"v":"other"}}`
	s.Hook = func(stage string) error {
		if stage == "post_publish" {
			return os.WriteFile(mainPath, []byte(other), 0o600)
		}
		return nil
	}
	r := s.Save(map[string]string{"v": "2"})
	s.Hook = nil
	if r.OK || r.Status != SaveStatusUnconfirmed || !r.Published || r.Confirmed {
		t.Fatalf("valid-but-different read-back must be unconfirmed: %+v", r)
	}
	if !strings.Contains(r.Error, "entries 与预期不一致") {
		t.Fatalf("mismatch error wrong: %+v", r)
	}
	otherHash := mustHash(t, mainPath)
	bakHash := mustHash(t, bakPath)
	if !strings.Contains(mustRead(t, bakPath), `"v":"1"`) {
		t.Fatalf("backup must hold previous valid generation: %s", mustRead(t, bakPath))
	}
	rec := s.Recover()
	if rec.OK || rec.Recovered || rec.MatchesPending || !rec.NeedsRecovery || !rec.Frozen {
		t.Fatalf("digest mismatch must keep freeze: %+v", rec)
	}
	if !strings.Contains(rec.Error, "不一致") || !strings.Contains(rec.Error, r.EntriesDigest) || !strings.Contains(rec.Error, rec.EntriesDigest) {
		t.Fatalf("recovery error must name both digests: %+v (expected %s)", rec, r.EntriesDigest)
	}
	if rec.MainSHA256 != otherHash || rec.BackupSHA256 != bakHash {
		t.Fatalf("recovery hashes wrong: %+v", rec)
	}
	if r2 := s.Save(map[string]string{"v": "9"}); r2.OK || r2.Status != SaveStatusFrozen {
		t.Fatalf("save must stay frozen after digest mismatch: %+v", r2)
	}
	if mustRead(t, mainPath) != other || mustHash(t, bakPath) != bakHash {
		t.Fatalf("evidence modified while frozen")
	}
	// Once the main actually holds the intended entries again (verified by
	// reload + digest comparison), recovery lifts the freeze.
	intended := `{"schema":1,"savedAt":"restored","entries":{"v":"2"}}`
	writeFile(t, mainPath, intended)
	rec2 := s.Recover()
	if !rec2.OK || !rec2.Recovered || !rec2.MatchesPending || rec2.NeedsRecovery || rec2.Frozen {
		t.Fatalf("recover with matching digest should unlock: %+v", rec2)
	}
	if rec2.EntriesDigest != r.EntriesDigest || rec2.Entries["v"] != "2" {
		t.Fatalf("recovered digest/entries wrong: %+v", rec2)
	}
	r3 := s.Save(map[string]string{"v": "4"})
	if !r3.OK || r3.Status != SaveStatusSaved || !r3.Confirmed {
		t.Fatalf("save after digest recovery failed: %+v", r3)
	}
}
