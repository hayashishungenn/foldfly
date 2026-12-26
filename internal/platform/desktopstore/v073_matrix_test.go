package desktopstore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"foldfly/internal/strictjson"
)

func v073UnexpectedFiles(t *testing.T, dir string, allowed ...string) []string {
	t.Helper()
	ok := map[string]bool{}
	for _, a := range allowed {
		ok[a] = true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if !ok[e.Name()] {
			out = append(out, e.Name())
		}
	}
	return out
}

func v073AssertMarkerFor(t *testing.T, dir, key, value string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, PendingName))
	if err != nil {
		t.Fatalf("pending marker evidence missing: %v", err)
	}
	var m pendingMarker
	if derr := strictjson.DecodeWithLimits(string(raw), &m, MaxMarkerBytes, 4); derr != nil {
		t.Fatalf("pending marker evidence invalid: %v (%s)", derr, raw)
	}
	if m.EntriesDigest != entriesDigest(map[string]string{key: value}) {
		t.Fatalf("marker evidence does not describe attempted transaction %s=%s: %+v", key, value, m)
	}
}

// F02/F03 hook-injection matrix: for every synchronous hook invoked during a
// Save over an existing main+backup, rewrite either main or backup with a
// valid external payload and let the hook succeed. The save must never report
// confirmed success, must preserve the external bytes exactly, must keep real
// transaction marker evidence, must freeze, and must keep refusing after a
// restart. No temp/rollback leftovers or unexpected archives may remain.
func TestV073_F03_SaveHookInjectionMatrix(t *testing.T) {
	stages := []string{
		"read_main", "write", "file_sync", "verify_tmp", "tmp_verify",
		"marker_write", "marker_sync", "marker_verify", "marker_rename", "marker_dir_sync",
		"backup_sync", "backup_verify", "backup_rename",
		"publish_rename", "post_publish", "dir_sync", "verify_final",
		"marker_clear", "marker_clear_dir_sync",
	}
	targets := []string{"main", "backup"}
	for _, stage := range stages {
		for _, target := range targets {
			t.Run(stage+"_"+target, func(t *testing.T) {
				dir := t.TempDir()
				s := newStore(t, dir)
				if r := s.Save(map[string]string{"v": "one"}); !r.OK {
					t.Fatalf("setup one: %+v", r)
				}
				if r := s.Save(map[string]string{"v": "two"}); !r.OK {
					t.Fatalf("setup two: %+v", r)
				}
				mainPath := filepath.Join(dir, SaveName)
				bakPath := filepath.Join(dir, BackupName)
				mainRaw := mustRead(t, mainPath)
				bakRaw := mustRead(t, bakPath)
				external := v073ExternalMain
				targetPath := mainPath
				if target == "backup" {
					external = v073ExternalBackup
					targetPath = bakPath
				}
				fired := false
				s.Hook = func(st string) error {
					if st != stage {
						return nil
					}
					fired = true
					return os.WriteFile(targetPath, []byte(external), 0o600)
				}
				r := s.Save(map[string]string{"v": "three"})
				s.Hook = nil
				if !fired {
					t.Fatalf("hook %s was not invoked during Save", stage)
				}
				if r.OK || r.Confirmed || r.Status == SaveStatusSaved {
					t.Fatalf("%s/%s: external rewrite must never be reported saved: %+v", stage, target, r)
				}
				if !r.Frozen || !r.NeedsRecovery {
					t.Fatalf("%s/%s: must stay frozen/needs_recovery: %+v", stage, target, r)
				}
				if r.Error == "" {
					t.Fatalf("%s/%s: frozen result must carry an explicit error", stage, target)
				}
				if got := mustRead(t, targetPath); got != external {
					t.Fatalf("%s/%s: external bytes were overwritten: got %q", stage, target, got)
				}
				// The non-target file must hold either the pre-save generation
				// (aborted before publish) or the expected rotated/published
				// generation (publish already happened); never external junk.
				if target == "main" {
					gotBak := mustRead(t, bakPath)
					want := bakRaw
					if r.Published {
						want = mainRaw
					}
					if gotBak != want {
						t.Fatalf("%s/main: backup generation wrong: got %q want %q (published=%v)", stage, gotBak, want, r.Published)
					}
				} else {
					gotMain := mustRead(t, mainPath)
					want := mainRaw
					if r.Published {
						want = mustRead(t, filepath.Join(dir, SaveName))
						_ = want
						if !strings.Contains(gotMain, `"v":"three"`) {
							t.Fatalf("%s/backup: published main should be v=three, got %q", stage, gotMain)
						}
					} else if gotMain != mainRaw {
						t.Fatalf("%s/backup: main changed without publish: got %q want %q", stage, gotMain, mainRaw)
					}
				}
				v073AssertMarkerFor(t, dir, "v", "three")
				if extra := v073UnexpectedFiles(t, dir, SaveName, BackupName, LockName, PendingName); len(extra) != 0 {
					t.Fatalf("%s/%s: unexpected files left: %v", stage, target, extra)
				}
				if left := tempLeftovers(t, dir); len(left) != 0 {
					t.Fatalf("%s/%s: temp leftovers: %v", stage, target, left)
				}
				// Restart must still refuse writes and keep the evidence.
				s.Close()
				s2 := Open(dir)
				defer s2.Close()
				if !s2.Locked() {
					t.Fatalf("%s/%s: reopen lock failed: %s", stage, target, s2.LockError())
				}
				if l := s2.Load(); !l.OK || !l.Frozen {
					t.Fatalf("%s/%s: reopened store must load frozen: %+v", stage, target, l)
				}
				if rs := s2.Save(map[string]string{"v": "four"}); rs.OK || !rs.Frozen {
					t.Fatalf("%s/%s: reopened store must refuse writes: %+v", stage, target, rs)
				}
				if got := mustRead(t, targetPath); got != external {
					t.Fatalf("%s/%s: external bytes changed after reopen: %q", stage, target, got)
				}
			})
		}
	}
}

// F02 marker integrity: at marker_clear, rewrite/remove/swap the marker path.
// The cleanup must never delete a marker that is not the exact transaction
// bytes; the save must stay frozen with evidence preserved.
func TestV073_F02_MarkerRewriteRemoveSymlinkAtClear(t *testing.T) {
	t.Run("rewritten_marker_preserved", func(t *testing.T) {
		dir := t.TempDir()
		s := newStore(t, dir)
		if r := s.Save(map[string]string{"a": "1"}); !r.OK {
			t.Fatal(r)
		}
		markerPath := filepath.Join(dir, PendingName)
		other := `{"version":1,"entriesDigest":"` + strings.Repeat("c", 64) + `","rawSha256":"` + strings.Repeat("d", 64) + `"}`
		s.Hook = func(stage string) error {
			if stage == "marker_clear" {
				return os.WriteFile(markerPath, []byte(other), 0o600)
			}
			return nil
		}
		r := s.Save(map[string]string{"a": "2"})
		s.Hook = nil
		if r.OK || r.Confirmed || !r.Frozen || !r.NeedsRecovery {
			t.Fatalf("rewritten marker must freeze, not confirm: %+v", r)
		}
		if got := mustRead(t, markerPath); got != other {
			t.Fatalf("external marker bytes must be preserved (not removed/overwritten): %q", got)
		}
		if left := tempLeftovers(t, dir); len(left) != 0 {
			t.Fatalf("temp leftovers: %v", left)
		}
		if rs := s.Save(map[string]string{"a": "3"}); rs.OK || !rs.Frozen {
			t.Fatalf("store must stay frozen: %+v", rs)
		}
	})
	t.Run("removed_marker_reinstalled", func(t *testing.T) {
		dir := t.TempDir()
		s := newStore(t, dir)
		if r := s.Save(map[string]string{"a": "1"}); !r.OK {
			t.Fatal(r)
		}
		markerPath := filepath.Join(dir, PendingName)
		s.Hook = func(stage string) error {
			if stage == "marker_clear" {
				err := os.Remove(markerPath)
				if os.IsNotExist(err) {
					return nil
				}
				return err
			}
			return nil
		}
		r := s.Save(map[string]string{"a": "2"})
		s.Hook = nil
		if r.OK || r.Confirmed || !r.Frozen || !r.NeedsRecovery {
			t.Fatalf("externally removed marker must freeze, not confirm: %+v", r)
		}
		v073AssertMarkerFor(t, dir, "a", "2")
		s.Close()
		s2 := Open(dir)
		defer s2.Close()
		if l := s2.Load(); !l.Frozen {
			t.Fatalf("reopened store must stay frozen: %+v", l)
		}
	})
	t.Run("marker_swapped_to_symlink_preserved", func(t *testing.T) {
		dir := t.TempDir()
		s := newStore(t, dir)
		if r := s.Save(map[string]string{"a": "1"}); !r.OK {
			t.Fatal(r)
		}
		markerPath := filepath.Join(dir, PendingName)
		target := filepath.Join(dir, "external-marker-target")
		targetRaw := `{"external":"marker-target"}`
		writeFile(t, target, targetRaw)
		s.Hook = func(stage string) error {
			if stage == "marker_clear" {
				if err := os.Remove(markerPath); err != nil {
					return err
				}
				return os.Symlink(target, markerPath)
			}
			return nil
		}
		r := s.Save(map[string]string{"a": "2"})
		s.Hook = nil
		if r.OK || r.Confirmed || !r.Frozen || !r.NeedsRecovery {
			t.Fatalf("symlink-swapped marker must freeze, not confirm: %+v", r)
		}
		fi, err := os.Lstat(markerPath)
		if err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("external symlink marker must be preserved: err=%v mode=%v", err, fi)
		}
		if got := mustRead(t, target); got != targetRaw {
			t.Fatalf("symlink target changed: %q", got)
		}
	})
}

// F02 Accept/Restore hook-injection matrix over the archive/restore hooks.
func TestV073_F02_AcceptRestoreHookMatrix(t *testing.T) {
	acceptStages := []string{"archive_marker_link", "archive_marker_dir_sync"}
	for _, stage := range acceptStages {
		for _, target := range []string{"main", "backup"} {
			t.Run("accept_"+stage+"_"+target, func(t *testing.T) {
				dir := t.TempDir()
				s := newStore(t, dir)
				v073CreatePending(t, s)
				mainPath, bakPath := filepath.Join(dir, SaveName), filepath.Join(dir, BackupName)
				targetPath := mainPath
				external := v073ExternalMain
				if target == "backup" {
					targetPath = bakPath
					external = v073ExternalBackup
				}
				fired := false
				s.Hook = func(st string) error {
					if st != stage {
						return nil
					}
					fired = true
					return os.WriteFile(targetPath, []byte(external), 0o600)
				}
				res := s.AcceptCurrent()
				s.Hook = nil
				if !fired {
					t.Fatalf("hook %s not invoked", stage)
				}
				if res.OK || res.Accepted || res.Recovered {
					t.Fatalf("%s/%s: must not accept after external rewrite: %+v", stage, target, res)
				}
				if !res.Frozen || !res.NeedsRecovery || res.Error == "" {
					t.Fatalf("%s/%s: must freeze with error: %+v", stage, target, res)
				}
				if got := mustRead(t, targetPath); got != external {
					t.Fatalf("%s/%s: external bytes overwritten: %q", stage, target, got)
				}
				if _, err := os.Lstat(filepath.Join(dir, PendingName)); err != nil {
					t.Fatalf("%s/%s: active marker evidence must be reinstalled: %v", stage, target, err)
				}
				if rs := s.Save(map[string]string{"v": "3"}); rs.OK || !rs.Frozen {
					t.Fatalf("%s/%s: store must stay frozen: %+v", stage, target, rs)
				}
			})
		}
	}
	restoreStages := []string{"restore_rename", "restore_dir_sync", "archive_marker_link", "archive_marker_dir_sync"}
	for _, stage := range restoreStages {
		for _, target := range []string{"main", "backup"} {
			t.Run("restore_"+stage+"_"+target, func(t *testing.T) {
				dir := t.TempDir()
				s := newStore(t, dir)
				v073CreatePending(t, s)
				mainPath, bakPath := filepath.Join(dir, SaveName), filepath.Join(dir, BackupName)
				targetPath := mainPath
				external := v073ExternalMain
				if target == "backup" {
					targetPath = bakPath
					external = v073ExternalBackup
				}
				fired := false
				s.Hook = func(st string) error {
					if st != stage {
						return nil
					}
					fired = true
					return os.WriteFile(targetPath, []byte(external), 0o600)
				}
				res := s.RestoreBackup()
				s.Hook = nil
				if !fired {
					t.Fatalf("hook %s not invoked", stage)
				}
				if res.OK || res.Restored || res.Recovered {
					t.Fatalf("%s/%s: must not restore after external rewrite: %+v", stage, target, res)
				}
				if !res.Frozen || !res.NeedsRecovery || res.Error == "" {
					t.Fatalf("%s/%s: must freeze with error: %+v", stage, target, res)
				}
				if got := mustRead(t, targetPath); got != external {
					t.Fatalf("%s/%s: external bytes overwritten: %q", stage, target, got)
				}
				if _, err := os.Lstat(filepath.Join(dir, PendingName)); err != nil {
					t.Fatalf("%s/%s: active marker evidence must remain/reinstall: %v", stage, target, err)
				}
				if rs := s.Save(map[string]string{"v": "3"}); rs.OK || !rs.Frozen {
					t.Fatalf("%s/%s: store must stay frozen: %+v", stage, target, rs)
				}
			})
		}
	}
}

// F02 Recover hook matrix: at marker_clear and marker_clear_dir_sync, rewrite
// main or backup externally. Recover must stay frozen and reinstall the marker.
func TestV073_F02_RecoverHookMatrix(t *testing.T) {
	for _, stage := range []string{"marker_clear", "marker_clear_dir_sync"} {
		for _, target := range []string{"main", "backup"} {
			t.Run(stage+"_"+target, func(t *testing.T) {
				dir := t.TempDir()
				s := newStore(t, dir)
				v073CreatePending(t, s)
				mainPath, bakPath := filepath.Join(dir, SaveName), filepath.Join(dir, BackupName)
				targetPath := mainPath
				external := v073ExternalMain
				if target == "backup" {
					targetPath = bakPath
					external = v073ExternalBackup
				}
				fired := false
				s.Hook = func(st string) error {
					if st != stage {
						return nil
					}
					fired = true
					return os.WriteFile(targetPath, []byte(external), 0o600)
				}
				rec := s.Recover()
				s.Hook = nil
				if !fired {
					t.Fatalf("hook %s not invoked", stage)
				}
				if rec.OK || rec.Recovered {
					t.Fatalf("%s/%s: Recover must not unlock after external rewrite: %+v", stage, target, rec)
				}
				if !rec.Frozen || !rec.NeedsRecovery || rec.Error == "" {
					t.Fatalf("%s/%s: Recover must stay frozen with error: %+v", stage, target, rec)
				}
				if got := mustRead(t, targetPath); got != external {
					t.Fatalf("%s/%s: external bytes overwritten: %q", stage, target, got)
				}
				v073AssertMarkerFor(t, dir, "v", "2")
				if rs := s.Save(map[string]string{"v": "3"}); rs.OK || !rs.Frozen {
					t.Fatalf("%s/%s: store must stay frozen: %+v", stage, target, rs)
				}
				s.Close()
				s2 := Open(dir)
				defer s2.Close()
				if l := s2.Load(); !l.OK || !l.Frozen {
					t.Fatalf("%s/%s: reopened store must load frozen: %+v", stage, target, l)
				}
			})
		}
	}
}

// F03 corrupt-main archive hooks with valid external main rewrites.
func TestV073_F03_ArchiveHookMatrix(t *testing.T) {
	for _, stage := range []string{"archive_rename", "archive_after_link"} {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			s := newStore(t, dir)
			mainPath := filepath.Join(dir, SaveName)
			writeFile(t, mainPath, "{not valid json")
			fired := false
			s.Hook = func(st string) error {
				if st != stage {
					return nil
				}
				fired = true
				if stage == "archive_after_link" {
					// Replace main with a brand-new inode (rename), so the archive
					// link still refers to the original corrupt bytes.
					tmp := filepath.Join(dir, "ext-swap.tmp")
					if err := os.WriteFile(tmp, []byte(v073ExternalMain), 0o600); err != nil {
						return err
					}
					return os.Rename(tmp, mainPath)
				}
				return os.WriteFile(mainPath, []byte(v073ExternalMain), 0o600)
			}
			r := s.Save(map[string]string{"v": "new"})
			s.Hook = nil
			if !fired {
				t.Fatalf("hook %s not invoked", stage)
			}
			if r.OK || r.Confirmed || !r.Frozen || !r.NeedsRecovery {
				t.Fatalf("%s: external swap must freeze, not save: %+v", stage, r)
			}
			if got := mustRead(t, mainPath); got != v073ExternalMain {
				t.Fatalf("%s: external main was removed/overwritten: %q", stage, got)
			}
			v073AssertMarkerFor(t, dir, "v", "new")
			if rs := s.Save(map[string]string{"v": "next"}); rs.OK || !rs.Frozen {
				t.Fatalf("%s: store must stay frozen: %+v", stage, rs)
			}
		})
	}
}
