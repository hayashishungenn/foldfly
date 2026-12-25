package desktopstore

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	// document between publish and read-back. Keep the exact published bytes so
	// the recovery path can be tested after the conflict.
	other := `{"schema":1,"savedAt":"external","entries":{"v":"other"}}`
	var publishedBytes []byte
	s.Hook = func(stage string) error {
		if stage == "post_publish" {
			publishedBytes = []byte(mustRead(t, mainPath))
			return os.WriteFile(mainPath, []byte(other), 0o600)
		}
		return nil
	}
	r := s.Save(map[string]string{"v": "2"})
	s.Hook = nil
	if r.OK || r.Status != SaveStatusUnconfirmed || !r.Published || r.Confirmed {
		t.Fatalf("valid-but-different read-back must be unconfirmed: %+v", r)
	}
	if !strings.Contains(r.Error, "回读字节与写入内容不一致") {
		t.Fatalf("byte mismatch error wrong: %+v", r)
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
	if !strings.Contains(rec.Error, "不一致") || !strings.Contains(rec.Error, rec.ExpectedEntriesDigest) || !strings.Contains(rec.Error, rec.EntriesDigest) || rec.MainSHA256 != otherHash || rec.ExpectedMainSHA256 != sha256Hex(publishedBytes) {
		t.Fatalf("recovery error must name both digests and expose expected/actual bytes: %+v (expected entries %s)", rec, r.EntriesDigest)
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
	// A valid document with the same entries but different metadata (savedAt)
	// is semantically equal yet byte-different: recovery must still refuse it.
	sameEntries := `{"schema":1,"savedAt":"restored","entries":{"v":"2"}}`
	writeFile(t, mainPath, sameEntries)
	if recMeta := s.Recover(); recMeta.OK || recMeta.Recovered || !recMeta.Frozen || !strings.Contains(recMeta.Error, "字节与待确认写入不一致") {
		t.Fatalf("same-entries different-metadata main must not unlock: %+v", recMeta)
	}
	// Once the main holds the exact published bytes again, recovery lifts the
	// freeze and clears the pending transaction.
	writeFile(t, mainPath, string(publishedBytes))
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

func TestByteExactConfirmationRejectsSameEntriesMetadataTrailingAndUnsafePaths(t *testing.T) {
	t.Run("same_entries_different_metadata", func(t *testing.T) {
		dir := t.TempDir()
		s := newStore(t, dir)
		if r := s.Save(map[string]string{"v": "1"}); !r.OK {
			t.Fatal(r)
		}
		mainPath := filepath.Join(dir, SaveName)
		var published []byte
		s.SetHook(func(stage string) error {
			if stage == "post_publish" {
				published = []byte(mustRead(t, mainPath))
				return os.WriteFile(mainPath, []byte(`{"schema":1,"savedAt":"2000-01-01T00:00:00Z","entries":{"v":"2"}}`), 0o600)
			}
			return nil
		})
		r := s.Save(map[string]string{"v": "2"})
		s.SetHook(nil)
		if r.OK || r.Status != SaveStatusUnconfirmed || r.Confirmed || !strings.Contains(r.Error, "回读字节与写入内容不一致") {
			t.Fatalf("same entries with different metadata must be unconfirmed: %+v", r)
		}
		if rec := s.Recover(); rec.OK || rec.Recovered || !rec.Frozen || !strings.Contains(rec.Error, "字节与待确认写入不一致") {
			t.Fatalf("recovery must reject same-entries metadata drift: %+v", rec)
		}
		// Exact published bytes restore confirmation.
		writeFile(t, mainPath, string(published))
		if rec := s.Recover(); !rec.OK || !rec.Recovered || rec.Frozen {
			t.Fatalf("exact published bytes should confirm: %+v", rec)
		}
	})
	t.Run("trailing_bytes", func(t *testing.T) {
		dir := t.TempDir()
		s := newStore(t, dir)
		if r := s.Save(map[string]string{"v": "1"}); !r.OK {
			t.Fatal(r)
		}
		mainPath := filepath.Join(dir, SaveName)
		s.SetHook(func(stage string) error {
			if stage == "post_publish" {
				raw := mustRead(t, mainPath)
				return os.WriteFile(mainPath, []byte(raw+"  \n\t"), 0o600)
			}
			return nil
		})
		r := s.Save(map[string]string{"v": "2"})
		s.SetHook(nil)
		if r.OK || r.Status != SaveStatusUnconfirmed || r.Confirmed {
			t.Fatalf("trailing bytes must not be byte-confirmed: %+v", r)
		}
		if !strings.Contains(r.Error, "回读字节与写入内容不一致") {
			t.Fatalf("trailing bytes error not byte-exact: %+v", r)
		}
		if rec := s.Recover(); rec.OK || !rec.Frozen || !strings.Contains(rec.Error, "字节与待确认写入不一致") {
			t.Fatalf("trailing bytes recovery must stay frozen: %+v", rec)
		}
	})
	t.Run("symlink_readback", func(t *testing.T) {
		dir := t.TempDir()
		s := newStore(t, dir)
		if r := s.Save(map[string]string{"v": "1"}); !r.OK {
			t.Fatal(r)
		}
		mainPath := filepath.Join(dir, SaveName)
		bakPath := filepath.Join(dir, BackupName)
		victim := filepath.Join(dir, "victim.json")
		writeFile(t, victim, `{"schema":1,"savedAt":"x","entries":{"v":"2"}}`)
		victimHash := mustHash(t, victim)
		s.SetHook(func(stage string) error {
			if stage == "post_publish" {
				if err := os.Remove(mainPath); err != nil {
					return err
				}
				return os.Symlink(victim, mainPath)
			}
			return nil
		})
		r := s.Save(map[string]string{"v": "2"})
		s.SetHook(nil)
		if r.OK || r.Status != SaveStatusUnconfirmed || !r.Frozen || !strings.Contains(r.Error, "符号链接") {
			t.Fatalf("symlink main readback must be rejected without following: %+v", r)
		}
		if mustHash(t, victim) != victimHash {
			t.Fatal("symlink target was modified/read as the save")
		}
		if rec := s.Recover(); rec.OK || !rec.Frozen || !strings.Contains(rec.Error, "符号链接") {
			t.Fatalf("recover must not follow symlink main: %+v", rec)
		}
		if got := mustHash(t, bakPath); r.BackupSHA256 != got {
			t.Fatalf("backup hash not read safely: result=%s disk=%s", r.BackupSHA256, got)
		}
		if r2 := s.Save(map[string]string{"v": "3"}); r2.OK || r2.Status != SaveStatusFrozen {
			t.Fatalf("save must stay frozen after symlink anomaly: %+v", r2)
		}
	})
	t.Run("oversize_readback", func(t *testing.T) {
		dir := t.TempDir()
		s := newStore(t, dir)
		if r := s.Save(map[string]string{"v": "1"}); !r.OK {
			t.Fatal(r)
		}
		mainPath := filepath.Join(dir, SaveName)
		big := bytes.Repeat([]byte("A"), MaxLoadBytes+1024)
		s.SetHook(func(stage string) error {
			if stage == "post_publish" {
				return os.WriteFile(mainPath, big, 0o600)
			}
			return nil
		})
		r := s.Save(map[string]string{"v": "2"})
		s.SetHook(nil)
		if r.OK || r.Status != SaveStatusUnconfirmed || !strings.Contains(r.Error, "文件过大") {
			t.Fatalf("oversize main readback must be bounded and rejected: %+v", r)
		}
		if rec := s.Recover(); rec.OK || !rec.Frozen || !strings.Contains(rec.Error, "文件过大") {
			t.Fatalf("recover must reject oversize main without reading it: %+v", rec)
		}
	})
}

func TestSameStoreConcurrentSaveLoadRecover(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	if r := s.Save(map[string]string{"v": "init"}); !r.OK {
		t.Fatalf("initial save: %+v", r)
	}
	var wg sync.WaitGroup
	errs := make(chan string, 64)
	var okMu sync.Mutex
	okVals := map[string]bool{}
	okCount := 0
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < 8; i++ {
				val := fmt.Sprintf("%d-%d", w, i)
				r := s.Save(map[string]string{"v": val})
				if r.OK && r.Status == SaveStatusSaved && r.Confirmed {
					okMu.Lock()
					okVals[val] = true
					okCount++
					okMu.Unlock()
				} else if !r.OK && r.Status != SaveStatusFrozen {
					errs <- fmt.Sprintf("save: %+v", r)
				}
				_ = s.Load()
				_ = s.Recover()
				_ = s.Locked()
				_ = s.ReadOnly()
				_ = s.Backend()
				_ = s.LockError()
				_ = s.LegacyLock()
				s.SetHook(nil)
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
	if okCount == 0 {
		t.Fatalf("concurrent saves must include real confirmed writes, got okCount=0")
	}
	loaded := s.Load()
	if !loaded.OK || loaded.Entries["v"] == "" {
		t.Fatalf("final load invalid after concurrent access: %+v", loaded)
	}
	if !okVals[loaded.Entries["v"]] {
		t.Fatalf("final value %q does not belong to any successful concurrent save (okCount=%d)", loaded.Entries["v"], okCount)
	}
	if left := tempLeftovers(t, dir); len(left) != 0 {
		t.Fatalf("concurrent access left temp files: %v", left)
	}
}

func TestPendingMarkerWriteFailuresAndCorruptMarker(t *testing.T) {
	for _, stage := range []string{"marker_write", "marker_sync", "marker_verify", "marker_rename"} {
		t.Run("prepublish_"+stage, func(t *testing.T) {
			dir := t.TempDir()
			s := newStore(t, dir)
			if r := s.Save(map[string]string{"v": "1"}); !r.OK {
				t.Fatal(r)
			}
			mainHash := mustHash(t, filepath.Join(dir, SaveName))
			bakHash := mustHash(t, filepath.Join(dir, BackupName))
			s.SetHook(func(got string) error {
				if got == stage {
					return errors.New("injected-" + stage)
				}
				return nil
			})
			r := s.Save(map[string]string{"v": "2"})
			s.SetHook(nil)
			if r.OK || r.Status != SaveStatusFailed || r.Published || r.MainChanged || r.Frozen || r.NeedsRecovery {
				t.Fatalf("%s failure must be clean pre-publish failure: %+v", stage, r)
			}
			if !strings.Contains(r.Error, "待确认保存标记") {
				t.Fatalf("%s error not about marker: %+v", stage, r)
			}
			if mustHash(t, filepath.Join(dir, SaveName)) != mainHash || mustHash(t, filepath.Join(dir, BackupName)) != bakHash {
				t.Fatalf("%s failure modified main/backup", stage)
			}
			if _, err := os.Stat(filepath.Join(dir, PendingName)); !os.IsNotExist(err) {
				t.Fatalf("%s failure left durable marker: %v", stage, err)
			}
			if left := tempLeftovers(t, dir); len(left) != 0 {
				t.Fatalf("%s failure left temp files: %v", stage, left)
			}
			// Store remains usable and unfrozen.
			if r2 := s.Save(map[string]string{"v": "3"}); !r2.OK || !r2.Confirmed {
				t.Fatalf("%s: save after marker failure failed: %+v", stage, r2)
			}
		})
	}
	t.Run("marker_clear_failure_keeps_frozen_until_recover", func(t *testing.T) {
		dir := t.TempDir()
		s := newStore(t, dir)
		if r := s.Save(map[string]string{"v": "1"}); !r.OK {
			t.Fatal(r)
		}
		s.SetHook(func(got string) error {
			if got == "marker_clear" {
				return errors.New("injected-marker-clear")
			}
			return nil
		})
		r := s.Save(map[string]string{"v": "2"})
		s.SetHook(nil)
		if r.OK || r.Status != SaveStatusUnconfirmed || !r.Published || !r.Frozen || !r.NeedsRecovery || !strings.Contains(r.Error, "标记清理失败") {
			t.Fatalf("marker_clear failure must stay unconfirmed/frozen: %+v", r)
		}
		if _, err := os.Stat(filepath.Join(dir, PendingName)); err != nil {
			t.Fatalf("marker should remain after clear failure: %v", err)
		}
		if r2 := s.Save(map[string]string{"v": "3"}); r2.OK || r2.Status != SaveStatusFrozen {
			t.Fatalf("save must stay frozen after marker clear failure: %+v", r2)
		}
		rec := s.Recover()
		if !rec.OK || !rec.Recovered || rec.Frozen || rec.Entries["v"] != "2" {
			t.Fatalf("recover should clear marker and unlock: %+v", rec)
		}
		if r3 := s.Save(map[string]string{"v": "4"}); !r3.OK || !r3.Confirmed {
			t.Fatalf("save after recovery failed: %+v", r3)
		}
	})
	t.Run("corrupt_marker_fail_closed_and_explicit_recovery", func(t *testing.T) {
		dir := t.TempDir()
		s := newStore(t, dir)
		if r := s.Save(map[string]string{"v": "1"}); !r.OK {
			t.Fatal(r)
		}
		s.Close()
		writeFile(t, filepath.Join(dir, PendingName), "{corrupt-marker")
		s2 := newStore(t, dir)
		l := s2.Load()
		if !l.OK || !l.Frozen || !l.NeedsRecovery || l.PendingState != "corrupt_marker" || !strings.Contains(l.Notice, "待确认保存标记") {
			t.Fatalf("corrupt marker must load frozen fail-closed: %+v", l)
		}
		if r := s2.Save(map[string]string{"v": "2"}); r.OK || r.Status != SaveStatusFrozen {
			t.Fatalf("corrupt marker must refuse save: %+v", r)
		}
		if rec := s2.Recover(); rec.OK || rec.Recovered || !rec.Frozen || !strings.Contains(rec.Error, "标记损坏") {
			t.Fatalf("corrupt marker Recover must fail closed: %+v", rec)
		}
		acc := s2.AcceptCurrent()
		if !acc.OK || !acc.Accepted || acc.Frozen || acc.Entries["v"] != "1" {
			t.Fatalf("explicit AcceptCurrent should recover corrupt marker with valid main: %+v", acc)
		}
		if r := s2.Save(map[string]string{"v": "3"}); !r.OK || !r.Confirmed {
			t.Fatalf("save after corrupt marker accept failed: %+v", r)
		}
	})
	t.Run("marker_symlink_refused", func(t *testing.T) {
		dir := t.TempDir()
		s := newStore(t, dir)
		if r := s.Save(map[string]string{"v": "1"}); !r.OK {
			t.Fatal(r)
		}
		s.Close()
		victim := filepath.Join(dir, "victim.json")
		writeFile(t, victim, `{"version":1,"entriesDigest":"`+strings.Repeat("a", 64)+`","rawSha256":"`+strings.Repeat("b", 64)+`"}`)
		if err := os.Symlink(victim, filepath.Join(dir, PendingName)); err != nil {
			t.Fatal(err)
		}
		s2 := newStore(t, dir)
		l := s2.Load()
		if !l.Frozen || l.PendingState != "corrupt_marker" || !strings.Contains(l.Notice, "符号链接") {
			t.Fatalf("symlink marker must be refused without following: %+v", l)
		}
		if r := s2.Save(map[string]string{"v": "2"}); r.OK || r.Status != SaveStatusFrozen {
			t.Fatalf("symlink marker must freeze saves: %+v", r)
		}
		if rec := s2.Recover(); rec.OK || rec.Recovered || !rec.Frozen {
			t.Fatalf("symlink marker Recover must fail: %+v", rec)
		}
	})
}

func TestMarkerDirSyncFailureTruthAndCompositeFailures(t *testing.T) {
	setup := func(t *testing.T) (*Store, string, string, string, string) {
		t.Helper()
		dir := t.TempDir()
		s := newStore(t, dir)
		if r := s.Save(map[string]string{"v": "1"}); !r.OK {
			t.Fatal(r)
		}
		if r := s.Save(map[string]string{"v": "2"}); !r.OK {
			t.Fatal(r)
		}
		return s, dir, filepath.Join(dir, SaveName), filepath.Join(dir, BackupName), filepath.Join(dir, PendingName)
	}
	t.Run("marker_dir_sync_fail_cleanup_success_is_plain_failure", func(t *testing.T) {
		s, dir, mainPath, bakPath, markerPath := setup(t)
		mainHash, bakHash := mustHash(t, mainPath), mustHash(t, bakPath)
		s.SetHook(func(stage string) error {
			if stage == "marker_dir_sync" {
				return errors.New("injected-marker-dir-sync")
			}
			return nil
		})
		r := s.Save(map[string]string{"v": "3"})
		s.SetHook(nil)
		if r.OK || r.Status != SaveStatusFailed || r.Published || r.MainChanged || r.Frozen || r.NeedsRecovery {
			t.Fatalf("cleanup success must be plain pre-publish failure: %+v", r)
		}
		if !strings.Contains(r.Error, "已确认清理标记") {
			t.Fatalf("error should state confirmed cleanup: %q", r.Error)
		}
		if _, err := os.Stat(markerPath); !os.IsNotExist(err) {
			t.Fatalf("marker should be absent after confirmed cleanup: %v", err)
		}
		if mustHash(t, mainPath) != mainHash || mustHash(t, bakPath) != bakHash {
			t.Fatal("cleanup-success failure modified main/backup")
		}
		if left := tempLeftovers(t, dir); len(left) != 0 {
			t.Fatalf("cleanup-success failure left temp files: %v", left)
		}
		// Current instance and restart agree: not frozen, marker absent.
		if r2 := s.Save(map[string]string{"v": "3"}); !r2.OK || !r2.Confirmed {
			t.Fatalf("save after confirmed cleanup failure should work: %+v", r2)
		}
		s.Close()
		s2 := newStore(t, dir)
		l := s2.Load()
		if !l.OK || l.Frozen || l.NeedsRecovery || l.Entries["v"] != "3" {
			t.Fatalf("restart after cleanup-success failure must not freeze: %+v", l)
		}
		s2.Close()
	})
	t.Run("marker_dir_sync_fail_cleanup_sync_fail_freezes_with_marker", func(t *testing.T) {
		s, dir, mainPath, bakPath, markerPath := setup(t)
		mainHash, bakHash := mustHash(t, mainPath), mustHash(t, bakPath)
		s.SetHook(func(stage string) error {
			switch stage {
			case "marker_dir_sync", "marker_clear_dir_sync":
				return errors.New("injected-" + stage)
			}
			return nil
		})
		r := s.Save(map[string]string{"v": "3"})
		s.SetHook(nil)
		if r.OK || r.Status != SaveStatusFrozen || r.Published || r.MainChanged || !r.Frozen || !r.NeedsRecovery {
			t.Fatalf("cleanup sync failure must freeze: %+v", r)
		}
		if !strings.Contains(r.Error, "写入已冻结") || !strings.Contains(r.Error, "标记证据") {
			t.Fatalf("frozen error must explain evidence retention: %q", r.Error)
		}
		if r.EntriesDigest == "" {
			t.Fatalf("frozen result needs expected digest: %+v", r)
		}
		if _, err := os.Stat(markerPath); err != nil {
			t.Fatalf("marker evidence must remain on disk after cleanup sync failure: %v", err)
		}
		if mustHash(t, mainPath) != mainHash || mustHash(t, bakPath) != bakHash {
			t.Fatal("cleanup sync failure modified main/backup")
		}
		pending, digest := s.PendingInfo()
		if !pending || digest != r.EntriesDigest {
			t.Fatalf("in-memory pending must match disk marker: pending=%v digest=%s want=%s", pending, digest, r.EntriesDigest)
		}
		if r2 := s.Save(map[string]string{"v": "4"}); r2.OK || r2.Status != SaveStatusFrozen {
			t.Fatalf("subsequent save must be refused frozen: %+v", r2)
		}
		if mustHash(t, mainPath) != mainHash || mustHash(t, bakPath) != bakHash {
			t.Fatal("frozen refusal modified main/backup")
		}
		s.Close()
		s2 := newStore(t, dir)
		l := s2.Load()
		if !l.OK || !l.Frozen || !l.NeedsRecovery || l.PendingDigest != r.EntriesDigest || l.PendingState != PendingStateStuck || l.Entries["v"] != "2" {
			t.Fatalf("restart after cleanup sync failure must agree frozen+pending: %+v", l)
		}
		acc := s2.AcceptCurrent()
		if !acc.OK || !acc.Accepted || acc.Frozen || acc.Entries["v"] != "2" {
			t.Fatalf("explicit accept should recover evidence-frozen store: %+v", acc)
		}
		s2.Close()
	})
	t.Run("marker_dir_sync_fail_cleanup_remove_fail_freezes_with_marker", func(t *testing.T) {
		s, dir, mainPath, bakPath, markerPath := setup(t)
		mainHash, bakHash := mustHash(t, mainPath), mustHash(t, bakPath)
		s.SetHook(func(stage string) error {
			switch stage {
			case "marker_dir_sync", "marker_clear":
				return errors.New("injected-" + stage)
			}
			return nil
		})
		r := s.Save(map[string]string{"v": "3"})
		s.SetHook(nil)
		if r.Status != SaveStatusFrozen || !r.Frozen || !r.NeedsRecovery || !strings.Contains(r.Error, "写入已冻结") {
			t.Fatalf("cleanup remove failure must freeze: %+v", r)
		}
		if _, err := os.Stat(markerPath); err != nil {
			t.Fatalf("marker must remain when cleanup remove fails: %v", err)
		}
		if mustHash(t, mainPath) != mainHash || mustHash(t, bakPath) != bakHash {
			t.Fatal("cleanup remove failure modified main/backup")
		}
		s.Close()
		s2 := newStore(t, dir)
		l := s2.Load()
		if !l.Frozen || l.PendingDigest != r.EntriesDigest || l.PendingState != PendingStateStuck {
			t.Fatalf("restart must agree frozen after cleanup remove failure: %+v", l)
		}
		s2.Close()
	})
	t.Run("dir_sync_plus_verify_final_composite_failure", func(t *testing.T) {
		s, _, mainPath, bakPath, markerPath := setup(t)
		s.SetHook(func(stage string) error {
			switch stage {
			case "dir_sync", "verify_final":
				return errors.New("injected-" + stage)
			}
			return nil
		})
		r := s.Save(map[string]string{"v": "3"})
		s.SetHook(nil)
		if r.OK || r.Status != SaveStatusUnconfirmed || !r.Published || !r.MainChanged || r.Confirmed || !r.Frozen || !r.NeedsRecovery {
			t.Fatalf("dir_sync+verify_final must be unconfirmed frozen: %+v", r)
		}
		if !strings.Contains(r.Warning, "目录同步失败") || !strings.Contains(r.Error, "回读校验失败") {
			t.Fatalf("composite failure must keep both warning and error: warning=%q error=%q", r.Warning, r.Error)
		}
		if _, err := os.Stat(markerPath); err != nil {
			t.Fatalf("composite failure marker missing: %v", err)
		}
		if !strings.Contains(mustRead(t, mainPath), `"v":"3"`) || !strings.Contains(mustRead(t, bakPath), `"v":"2"`) {
			t.Fatal("composite failure published main/backup content wrong")
		}
		if r2 := s.Save(map[string]string{"v": "4"}); r2.Status != SaveStatusFrozen {
			t.Fatalf("save after composite failure must be frozen: %+v", r2)
		}
		rec := s.Recover()
		if !rec.OK || !rec.Recovered || rec.Frozen || rec.Entries["v"] != "3" {
			t.Fatalf("recover after composite failure should unlock verified publish: %+v", rec)
		}
		if r3 := s.Save(map[string]string{"v": "4"}); !r3.OK || !r3.Confirmed {
			t.Fatalf("save after composite recovery failed: %+v", r3)
		}
		s.Close()
	})
	t.Run("archive_collision_over_999_never_overwrites_evidence", func(t *testing.T) {
		dir := t.TempDir()
		s := newStore(t, dir)
		at := time.Unix(1798100000, 0).UTC()
		s.Now = func() time.Time { return at }
		stamp := at.Unix()
		prefix := "foldfly_save.pending-resolved"
		for i := 0; i < 1000; i++ {
			name := fmt.Sprintf("%s-%d.json", prefix, stamp)
			if i > 0 {
				name = fmt.Sprintf("%s-%d-%d.json", prefix, stamp, i)
			}
			writeFile(t, filepath.Join(dir, name), fmt.Sprintf("evidence-%d", i))
		}
		markerPath := filepath.Join(dir, PendingName)
		writeFile(t, markerPath, `{"marker":"raw"}`)
		archived, err := s.archivePendingMarkerLocked(prefix)
		if err != nil {
			t.Fatalf("archive fallback failed: %v", err)
		}
		if archived == fmt.Sprintf("%s-%d-999.json", prefix, stamp) {
			t.Fatalf("archive overwrote last colliding evidence file: %s", archived)
		}
		if !strings.Contains(archived, "-u") {
			t.Fatalf("expected unique -u fallback name, got %s", archived)
		}
		if mustRead(t, filepath.Join(dir, fmt.Sprintf("%s-%d-999.json", prefix, stamp))) != "evidence-999" {
			t.Fatal("colliding evidence file 999 was overwritten")
		}
		if mustRead(t, filepath.Join(dir, archived)) != `{"marker":"raw"}` {
			t.Fatal("marker bytes not preserved in fallback archive")
		}
		if _, err := os.Stat(markerPath); !os.IsNotExist(err) {
			t.Fatalf("marker path should be renamed away: %v", err)
		}
		s.Close()
	})
	t.Run("restore_backup_failure_removes_redundant_conflict_copy", func(t *testing.T) {
		s, dir, mainPath, bakPath, _ := setup(t)
		mainHash, bakHash := mustHash(t, mainPath), mustHash(t, bakPath)
		s.pending = &pendingPublish{entriesDigest: "d", rawSHA256: "h", fromMarker: true}
		s.SetHook(func(stage string) error {
			if stage == "restore_rename" {
				return errors.New("injected-restore-rename")
			}
			return nil
		})
		res := s.RestoreBackup()
		s.SetHook(nil)
		if res.OK || res.Restored || !res.Frozen || !res.NeedsRecovery || !strings.Contains(res.Error, "恢复替换主存档失败") {
			t.Fatalf("restore rename failure must stay frozen: %+v", res)
		}
		if mustHash(t, mainPath) != mainHash || mustHash(t, bakPath) != bakHash {
			t.Fatal("failed restore modified main/backup")
		}
		if s.pending == nil {
			t.Fatal("failed restore cleared pending state")
		}
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "foldfly_save.conflict-") {
				t.Fatalf("failed restore left redundant conflict copy: %s", e.Name())
			}
		}
		s.Close()
	})
}

// Stage 6 extension: real directory-sync failure while clearing the marker
// after a confirmed publish (or verified recovery) must restore marker
// evidence and keep/freeze state consistently across restart.
func TestMarkerClearDirSyncFailureKeepsEvidenceAndFreeze(t *testing.T) {
	t.Run("confirmed_publish_clear_sync_fail", func(t *testing.T) {
		dir := t.TempDir()
		s := newStore(t, dir)
		if r := s.Save(map[string]string{"v": "1"}); !r.OK {
			t.Fatal(r)
		}
		if r := s.Save(map[string]string{"v": "2"}); !r.OK {
			t.Fatal(r)
		}
		mainPath := filepath.Join(dir, SaveName)
		markerPath := filepath.Join(dir, PendingName)
		s.SetHook(func(stage string) error {
			if stage == "marker_clear_dir_sync" {
				return errors.New("injected-clear-sync")
			}
			return nil
		})
		r := s.Save(map[string]string{"v": "3"})
		s.SetHook(nil)
		if r.OK || r.Status != SaveStatusUnconfirmed || !r.Published || !r.Frozen || !r.NeedsRecovery || !strings.Contains(r.Error, "标记清理失败") {
			t.Fatalf("clear-sync failure after confirmed publish must be unconfirmed/frozen: %+v", r)
		}
		if _, err := os.Stat(markerPath); err != nil {
			t.Fatalf("marker evidence must be restored after clear-sync failure: %v", err)
		}
		if !strings.Contains(mustRead(t, mainPath), `"v":"3"`) {
			t.Fatal("confirmed main content missing")
		}
		if r2 := s.Save(map[string]string{"v": "4"}); r2.Status != SaveStatusFrozen {
			t.Fatalf("save after clear-sync failure must stay frozen: %+v", r2)
		}
		s.Close()
		s2 := newStore(t, dir)
		l := s2.Load()
		if !l.OK || !l.Frozen || l.PendingState != PendingStateReady || l.Entries["v"] != "3" {
			t.Fatalf("restart after clear-sync failure must be frozen verified: %+v", l)
		}
		rec := s2.Recover()
		if !rec.OK || !rec.Recovered || rec.Frozen || rec.Entries["v"] != "3" {
			t.Fatalf("recover after clear-sync failure should unlock: %+v", rec)
		}
		if _, err := os.Stat(markerPath); !os.IsNotExist(err) {
			t.Fatalf("marker should be gone after clean recovery: %v", err)
		}
		s2.Close()
	})
	t.Run("recover_clear_sync_fail_keeps_freeze_and_marker", func(t *testing.T) {
		dir := t.TempDir()
		s := newStore(t, dir)
		if r := s.Save(map[string]string{"v": "1"}); !r.OK {
			t.Fatal(r)
		}
		s.SetHook(func(stage string) error {
			if stage == "marker_clear_dir_sync" {
				return errors.New("injected-clear-sync")
			}
			return nil
		})
		r := s.Save(map[string]string{"v": "2"})
		s.SetHook(nil)
		if r.Status != SaveStatusUnconfirmed || !r.Frozen {
			t.Fatalf("setup unconfirmed failed: %+v", r)
		}
		markerPath := filepath.Join(dir, PendingName)
		if _, err := os.Stat(markerPath); err != nil {
			t.Fatalf("setup marker missing: %v", err)
		}
		s.SetHook(func(stage string) error {
			if stage == "marker_clear_dir_sync" {
				return errors.New("injected-clear-sync")
			}
			return nil
		})
		rec := s.Recover()
		s.SetHook(nil)
		if rec.OK || rec.Recovered || !rec.Frozen || !rec.NeedsRecovery || !strings.Contains(rec.Error, "清理待确认标记失败") {
			t.Fatalf("recover clear-sync failure must stay frozen: %+v", rec)
		}
		if _, err := os.Stat(markerPath); err != nil {
			t.Fatalf("recover clear-sync failure must keep marker evidence: %v", err)
		}
		if r2 := s.Save(map[string]string{"v": "3"}); r2.Status != SaveStatusFrozen {
			t.Fatalf("save after failed recover clear must stay frozen: %+v", r2)
		}
		// Simulate process restart right after failed recovery: frozen state
		// and recoverable pending marker must survive reopen.
		s.Close()
		s = newStore(t, dir)
		if p, d := s.PendingInfo(); !p || d == "" {
			t.Fatalf("restart after failed recover clear must preserve pending marker: pending=%v digest=%q", p, d)
		}
		l := s.Load()
		if !l.OK || !l.NeedsRecovery || l.Entries["v"] != "2" {
			t.Fatalf("restart load must stay needs-recovery with v=2: %+v", l)
		}
		if r3 := s.Save(map[string]string{"v": "3"}); r3.Status != SaveStatusFrozen {
			t.Fatalf("save after restart must still stay frozen: %+v", r3)
		}
		rec2 := s.Recover()
		if !rec2.OK || !rec2.Recovered || rec2.Frozen || rec2.Entries["v"] != "2" {
			t.Fatalf("second recover after restart should unlock: %+v", rec2)
		}
		if _, err := os.Stat(markerPath); !os.IsNotExist(err) {
			t.Fatalf("marker should be gone after second recover: %v", err)
		}
		s.Close()
	})
}

// M7: durable marker metadata must survive reload/reconstruction; archive
// directory-sync failure must restore the marker path (no silent unfreeze);
// reinstall sync failure cannot be reported as success.
func TestPendingMarkerMetadataAndArchiveSyncTruth(t *testing.T) {
	t.Run("metadata_preserved_on_reload_and_reconstruct", func(t *testing.T) {
		dir := t.TempDir()
		s := newStore(t, dir)
		at := time.Date(2026, 12, 25, 1, 2, 3, 456, time.UTC)
		s.Now = func() time.Time { return at }
		if r := s.Save(map[string]string{"v": "1"}); !r.OK {
			t.Fatal(r)
		}
		if r := s.Save(map[string]string{"v": "2"}); !r.OK {
			t.Fatal(r)
		}
		entries := map[string]string{"v": "3"}
		_ = entries
		s.SetHook(func(stage string) error {
			if stage == "verify_final" {
				return errors.New("injected-verify")
			}
			return nil
		})
		r := s.Save(map[string]string{"v": "3"})
		s.SetHook(nil)
		if r.Status != SaveStatusUnconfirmed {
			t.Fatalf("setup unconfirmed failed: %+v", r)
		}
		markerPath := filepath.Join(dir, PendingName)
		rawBefore, err := os.ReadFile(markerPath)
		if err != nil {
			t.Fatal(err)
		}
		var m pendingMarker
		if err := json.Unmarshal(rawBefore, &m); err != nil {
			t.Fatal(err)
		}
		if m.PrevMainSHA256 == "" || m.PrevBackupSHA256 == "" || m.CreatedAt != markerTimeText(at) {
			t.Fatalf("marker missing metadata: %+v", m)
		}
		s.Close()
		s2 := newStore(t, dir)
		l := s2.Load()
		if !l.Frozen || l.PendingDigest != m.EntriesDigest {
			t.Fatalf("reload must freeze with marker: %+v", l)
		}
		// On-disk read path returns exact original bytes.
		if got := s2.pendingMarkerRawLocked(); !bytes.Equal(got, rawBefore) {
			t.Fatalf("pendingMarkerRawLocked changed on-disk marker bytes")
		}
		// Fallback reconstruction (marker unreadable/removed) preserves metadata.
		if err := os.Remove(markerPath); err != nil {
			t.Fatal(err)
		}
		got := s2.pendingMarkerRawLocked()
		var m2 pendingMarker
		if err := json.Unmarshal(got, &m2); err != nil {
			t.Fatalf("reconstructed marker invalid: %v raw=%q", err, got)
		}
		if m2.CreatedAt != m.CreatedAt || m2.PrevMainSHA256 != m.PrevMainSHA256 || m2.PrevBackupSHA256 != m.PrevBackupSHA256 || m2.EntriesDigest != m.EntriesDigest || m2.RawSHA256 != m.RawSHA256 {
			t.Fatalf("reconstructed marker lost metadata: got %+v want %+v", m2, m)
		}
		s2.Close()
	})
	t.Run("archive_dir_sync_failure_restores_marker_and_keeps_frozen", func(t *testing.T) {
		dir := t.TempDir()
		s := newStore(t, dir)
		at := time.Unix(1798101234, 0).UTC()
		s.Now = func() time.Time { return at }
		if r := s.Save(map[string]string{"v": "1"}); !r.OK {
			t.Fatal(r)
		}
		s.SetHook(func(stage string) error {
			if stage == "verify_final" {
				return errors.New("injected-verify")
			}
			return nil
		})
		r := s.Save(map[string]string{"v": "2"})
		s.SetHook(nil)
		if r.Status != SaveStatusUnconfirmed {
			t.Fatalf("setup failed: %+v", r)
		}
		markerPath := filepath.Join(dir, PendingName)
		markerBefore, err := os.ReadFile(markerPath)
		if err != nil {
			t.Fatal(err)
		}
		s.SetHook(func(stage string) error {
			if stage == "archive_marker_dir_sync" {
				return errors.New("injected-archive-dir-sync")
			}
			return nil
		})
		acc := s.AcceptCurrent()
		s.SetHook(nil)
		if acc.OK || acc.Accepted || !acc.Frozen || !acc.NeedsRecovery || !strings.Contains(acc.Error, "已恢复待确认标记") {
			t.Fatalf("archive sync failure must fail frozen and restore marker: %+v", acc)
		}
		nowMarker, err := os.ReadFile(markerPath)
		if err != nil || !bytes.Equal(nowMarker, markerBefore) {
			t.Fatalf("marker path not restored byte-identically: err=%v got=%q", err, nowMarker)
		}
		if p, _ := s.PendingInfo(); !p {
			t.Fatal("archive sync failure cleared in-memory pending")
		}
		if r2 := s.Save(map[string]string{"v": "3"}); r2.Status != SaveStatusFrozen {
			t.Fatalf("store must stay frozen after archive sync failure: %+v", r2)
		}
		// Retry succeeds and archives marker as evidence.
		acc2 := s.AcceptCurrent()
		if !acc2.OK || !acc2.Accepted || acc2.Frozen {
			t.Fatalf("accept retry should succeed: %+v", acc2)
		}
		if _, err := os.Stat(markerPath); !os.IsNotExist(err) {
			t.Fatalf("marker path should be gone after successful accept: %v", err)
		}
		entries, _ := os.ReadDir(dir)
		found := false
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "foldfly_save.pending-resolved-") {
				raw := mustRead(t, filepath.Join(dir, e.Name()))
				if raw == string(markerBefore) {
					found = true
				}
			}
		}
		if !found {
			t.Fatal("accepted marker evidence archive missing or altered")
		}
		s.Close()
	})
	t.Run("reinstall_sync_failure_not_reported_as_success", func(t *testing.T) {
		dir := t.TempDir()
		s := newStore(t, dir)
		if r := s.Save(map[string]string{"v": "1"}); !r.OK {
			t.Fatal(r)
		}
		s.SetHook(func(stage string) error {
			switch stage {
			case "marker_dir_sync", "marker_clear_dir_sync", "marker_reinstall_dir_sync":
				return errors.New("injected-" + stage)
			}
			return nil
		})
		r := s.Save(map[string]string{"v": "2"})
		s.SetHook(nil)
		if r.OK || r.Status != SaveStatusFrozen || !r.Frozen || !r.NeedsRecovery {
			t.Fatalf("multi sync failure must freeze: %+v", r)
		}
		if !strings.Contains(r.Error, "无法恢复标记证据") {
			t.Fatalf("error must not claim evidence was durably restored: %q", r.Error)
		}
		if p, _ := s.PendingInfo(); !p {
			t.Fatal("in-memory pending missing after reinstall sync failure")
		}
		if r2 := s.Save(map[string]string{"v": "3"}); r2.Status != SaveStatusFrozen {
			t.Fatalf("save after reinstall sync failure must remain frozen: %+v", r2)
		}
		s.Close()
	})
	t.Run("restore_dir_sync_failure_keeps_frozen_and_retry_no_duplicate_conflict", func(t *testing.T) {
		dir := t.TempDir()
		s := newStore(t, dir)
		if r := s.Save(map[string]string{"v": "1"}); !r.OK {
			t.Fatal(r)
		}
		if r := s.Save(map[string]string{"v": "2"}); !r.OK {
			t.Fatal(r)
		}
		mainPath := filepath.Join(dir, SaveName)
		bakPath := filepath.Join(dir, BackupName)
		// Make main differ from backup so conflict evidence is created.
		writeFile(t, mainPath, `{"schema":1,"savedAt":"conflict","entries":{"v":"conflict"}}`)
		conflictRaw := mustRead(t, mainPath)
		s.pending = &pendingPublish{entriesDigest: "d", rawSHA256: "h", fromMarker: true}
		writeFile(t, filepath.Join(dir, PendingName), `{"version":1,"entriesDigest":"`+strings.Repeat("a", 64)+`","rawSha256":"`+strings.Repeat("b", 64)+`"}`)
		bakHash := mustHash(t, bakPath)
		s.SetHook(func(stage string) error {
			if stage == "restore_dir_sync" {
				return errors.New("injected-restore-dir-sync")
			}
			return nil
		})
		rest := s.RestoreBackup()
		s.SetHook(nil)
		if rest.OK || rest.Restored || rest.Recovered || !rest.Frozen || !rest.NeedsRecovery || !strings.Contains(rest.Error, "目录同步失败") {
			t.Fatalf("restore dir sync failure must stay frozen: %+v", rest)
		}
		if mustHash(t, bakPath) != bakHash {
			t.Fatal("restore failure modified backup")
		}
		if s.pending == nil {
			t.Fatal("restore failure cleared pending state")
		}
		if _, err := os.Stat(filepath.Join(dir, PendingName)); err != nil {
			t.Fatalf("restore failure lost pending marker: %v", err)
		}
		if mustRead(t, mainPath) != mustRead(t, bakPath) {
			t.Fatal("restore failure should leave main already replaced by verified backup")
		}
		conflictsAfterFirst := 0
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "foldfly_save.conflict-") {
				conflictsAfterFirst++
				if mustRead(t, filepath.Join(dir, e.Name())) != conflictRaw {
					t.Fatal("conflict evidence changed")
				}
			}
		}
		if conflictsAfterFirst != 1 {
			t.Fatalf("expected exactly 1 conflict archive, got %d", conflictsAfterFirst)
		}
		// Retry: main already equals backup, so no duplicate conflict copy; succeeds.
		rest2 := s.RestoreBackup()
		if !rest2.OK || !rest2.Restored || rest2.Frozen || rest2.NeedsRecovery {
			t.Fatalf("restore retry should succeed: %+v", rest2)
		}
		entries2, _ := os.ReadDir(dir)
		conflictsAfterRetry := 0
		for _, e := range entries2 {
			if strings.HasPrefix(e.Name(), "foldfly_save.conflict-") {
				conflictsAfterRetry++
			}
		}
		if conflictsAfterRetry != 1 {
			t.Fatalf("retry created duplicate conflict archive: %d", conflictsAfterRetry)
		}
		s.Close()
	})
}

func TestLoadCorruptBackupNoticeAndPreexistingMarkerNeverMisattributed(t *testing.T) {
	t.Run("corrupt_backup_without_main", func(t *testing.T) {
		dir := t.TempDir()
		s := newStore(t, dir)
		writeFile(t, filepath.Join(dir, BackupName), "{corrupt-backup")
		l := s.Load()
		if l.OK || !l.CorruptBackup || l.NoticeTone != "warn" || !strings.Contains(l.Notice, "备份存档") || l.Empty {
			t.Fatalf("corrupt backup without main must fail read-only with warning: %+v", l)
		}
		if mustRead(t, filepath.Join(dir, BackupName)) != "{corrupt-backup" {
			t.Fatal("Load modified corrupt backup evidence")
		}
		s.Close()
	})
	t.Run("corrupt_main_and_corrupt_backup", func(t *testing.T) {
		dir := t.TempDir()
		s := newStore(t, dir)
		writeFile(t, filepath.Join(dir, SaveName), "{corrupt-main")
		writeFile(t, filepath.Join(dir, BackupName), "{corrupt-backup")
		l := s.Load()
		if l.OK || !l.CorruptMain || !l.CorruptBackup || l.NoticeTone != "warn" || !strings.Contains(l.Notice, "主存档与备份均不可用") {
			t.Fatalf("corrupt main+backup notice wrong: %+v", l)
		}
		s.Close()
	})
	t.Run("unsafe_backup_symlink_without_main", func(t *testing.T) {
		dir := t.TempDir()
		s := newStore(t, dir)
		victim := filepath.Join(dir, "victim.json")
		writeFile(t, victim, `{"schema":1,"savedAt":"x","entries":{"v":"1"}}`)
		victimBeforeHash := mustHash(t, victim)
		if err := os.Symlink(victim, filepath.Join(dir, BackupName)); err != nil {
			t.Fatal(err)
		}
		l := s.Load()
		if l.OK || !l.CorruptBackup || l.NoticeTone != "warn" || !strings.Contains(l.Notice, "路径异常") {
			t.Fatalf("symlink backup must be reported as unsafe read-only: %+v", l)
		}
		if got := mustHash(t, victim); got != victimBeforeHash {
			t.Fatalf("symlink backup victim was modified during Load: before=%s after=%s", victimBeforeHash, got)
		}
		s.Close()
	})
	t.Run("preexisting_marker_after_open_refused_not_attributed", func(t *testing.T) {
		dir := t.TempDir()
		s := newStore(t, dir)
		if r := s.Save(map[string]string{"v": "1"}); !r.OK {
			t.Fatal(r)
		}
		mainBefore := mustHash(t, filepath.Join(dir, SaveName))
		// A durable marker appears after Open (e.g. another writer/process or
		// crash recovery edge) with a different expected digest.
		foreign := pendingMarker{
			Version: PendingVersion, EntriesDigest: sha256Hex([]byte(`{"x":"y"}`)),
			RawSHA256: "1111111111111111111111111111111111111111111111111111111111111111",
			CreatedAt: "2026-12-25T00:00:00Z",
		}
		foreignRaw, _ := json.Marshal(foreign)
		writeFile(t, filepath.Join(dir, PendingName), string(foreignRaw))
		r := s.Save(map[string]string{"v": "2"})
		if r.OK || r.Status != SaveStatusFrozen || !r.Frozen || !r.NeedsRecovery || !strings.Contains(r.Error, "已存在的待确认保存标记") {
			t.Fatalf("pre-existing marker must freeze and not be attributed to new save: %+v", r)
		}
		if r.EntriesDigest == entriesDigest(map[string]string{"v": "2"}) {
			t.Fatalf("frozen result misattributed digest to new save: %+v", r)
		}
		if mustHash(t, filepath.Join(dir, SaveName)) != mainBefore {
			t.Fatal("pre-existing marker refusal modified main")
		}
		if mustRead(t, filepath.Join(dir, PendingName)) != string(foreignRaw) {
			t.Fatal("pre-existing marker bytes were overwritten")
		}
		s.Close()
		s2 := newStore(t, dir)
		l := s2.Load()
		if !l.Frozen || l.PendingDigest != foreign.EntriesDigest {
			t.Fatalf("restart must load the pre-existing foreign marker frozen: %+v", l)
		}
		s2.Close()
	})
}
