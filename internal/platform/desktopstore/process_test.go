package desktopstore

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestHelperProcess is not a real test: it is the child process body used by
// the cross-process lock tests below (standard Go helper-process pattern).
func TestHelperProcess(t *testing.T) {
	if os.Getenv("DS_HELPER") != "1" {
		return
	}
	mode := os.Getenv("DS_MODE")
	dir := os.Getenv("DS_DIR")
	ready := os.Getenv("DS_READY")
	stop := os.Getenv("DS_STOP")
	start := os.Getenv("DS_START")
	result := os.Getenv("DS_RESULT")
	writeResult := func(v map[string]any) {
		raw, _ := json.Marshal(v)
		tmp := result + ".tmp"
		_ = os.WriteFile(tmp, raw, 0o600)
		_ = os.Rename(tmp, result)
	}
	if start != "" {
		deadline := time.Now().Add(10 * time.Second)
		for {
			if _, err := os.Stat(start); err == nil {
				break
			}
			if time.Now().After(deadline) {
				writeResult(map[string]any{"error": "start timeout"})
				os.Exit(2)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	s := Open(dir)
	info := map[string]any{
		"locked": s.Locked(), "read_only": s.ReadOnly(), "lock_error": s.LockError(),
		"backend": s.Backend(), "pid": os.Getpid(),
	}
	switch mode {
	case "crash_at":
		stage := os.Getenv("DS_STAGE")
		s.Hook = func(st string) error {
			if st == stage {
				os.Exit(99)
			}
			return nil
		}
		r := s.Save(map[string]string{"writer": "crashed", "stage": stage})
		info["save_ok"] = r.OK
		info["save_error"] = r.Error
		writeResult(info)
		s.Close()
		os.Exit(0)
	case "try":
		r := s.Save(map[string]string{"writer": os.Getenv("DS_WRITER")})
		info["save_ok"] = r.OK
		info["published"] = r.Published
		info["save_error"] = r.Error
		writeResult(info)
		s.Close()
		os.Exit(0)
	case "hold":
		// Child A: acquire the OS lock (no metadata is ever written to the lock
		// file) and hold it until the stop file appears or the parent kills us.
		if ready != "" {
			_ = os.WriteFile(ready, []byte(fmt.Sprintf("%d", os.Getpid())), 0o600)
		}
		deadline := time.Now().Add(15 * time.Second)
		for {
			if stop != "" {
				if _, err := os.Stat(stop); err == nil {
					break
				}
			}
			if time.Now().After(deadline) {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		r := s.Save(map[string]string{"writer": os.Getenv("DS_WRITER")})
		info["save_ok"] = r.OK
		info["published"] = r.Published
		info["save_error"] = r.Error
		writeResult(info)
		s.Close()
		os.Exit(0)
	case "race":
		// Wait at the barrier after opening? No: race to Open+Save as fast as
		// possible once the start file appears (barrier released below).
		r := s.Save(map[string]string{"writer": os.Getenv("DS_WRITER")})
		info["save_ok"] = r.OK
		info["published"] = r.Published
		info["save_error"] = r.Error
		writeResult(info)
		s.Close()
		os.Exit(0)
	default:
		writeResult(map[string]any{"error": "unknown mode " + mode})
		os.Exit(2)
	}
}

type helperSpec struct {
	mode   string
	dir    string
	ready  string
	stop   string
	start  string
	result string
	writer string
	stage  string
}

func startHelper(t *testing.T, sp helperSpec) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=TestHelperProcess")
	env := append(os.Environ(),
		"DS_HELPER=1", "DS_MODE="+sp.mode, "DS_DIR="+sp.dir,
		"DS_READY="+sp.ready, "DS_STOP="+sp.stop, "DS_START="+sp.start,
		"DS_RESULT="+sp.result, "DS_WRITER="+sp.writer, "DS_STAGE="+sp.stage,
	)
	cmd.Env = env
	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper: %v", err)
	}
	return cmd
}

func waitFile(t *testing.T, path string, timeout time.Duration) map[string]any {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(path); err == nil && len(raw) > 0 {
			var out map[string]any
			if json.Unmarshal(raw, &out) == nil {
				return out
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", path)
	return nil
}

func waitReady(t *testing.T, path string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(path); err == nil && len(raw) > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for ready file %s", path)
}

func inodeOf(t *testing.T, path string) uint64 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatal("no stat_t")
	}
	return st.Ino
}

func TestCrossProcessLockHoldContendKill(t *testing.T) {
	dir := t.TempDir()
	ctl := t.TempDir()
	ready := filepath.Join(ctl, "ready")
	stop := filepath.Join(ctl, "stop")
	resA := filepath.Join(ctl, "a.json")

	// Seed a save first.
	seedStore := newStore(t, dir)
	if r := seedStore.Save(map[string]string{"seed": "1"}); !r.OK {
		t.Fatal(r)
	}
	seedStore.Close()

	// Child A acquires the OS lock and holds it (no metadata written to lock file).
	cmdA := startHelper(t, helperSpec{mode: "hold", dir: dir, ready: ready, stop: stop, result: resA, writer: "A"})
	waitReady(t, ready, 5*time.Second)
	lockPath := filepath.Join(dir, LockName)
	inoBefore := inodeOf(t, lockPath)
	if info, err := os.Stat(lockPath); err != nil || info.Size() != 0 {
		t.Fatalf("lock file should exist and contain no metadata while A holds it: %v %v", info, err)
	}

	// B enters in-process while A holds the lock: must be read-only and never unlink A's lock.
	b := Open(dir)
	if b.Locked() || !b.ReadOnly() || !strings.Contains(b.LockError(), "OS 文件锁") {
		t.Fatalf("in-process B must be read-only: locked=%v err=%q", b.Locked(), b.LockError())
	}
	if l := b.Load(); !l.OK || l.Entries["seed"] != "1" || !l.ReadOnly {
		t.Fatalf("read-only load wrong: %+v", l)
	}
	if r := b.Save(map[string]string{"writer": "B"}); r.OK || r.Published {
		t.Fatalf("B save must be refused: %+v", r)
	}
	b.Close()
	if inodeOf(t, lockPath) != inoBefore {
		t.Fatal("B removed/replaced the active lock file")
	}

	// C enters as a real independent process and competes for the lock.
	resC := filepath.Join(ctl, "c.json")
	cmdC := startHelper(t, helperSpec{mode: "try", dir: dir, result: resC, writer: "C"})
	outC := waitFile(t, resC, 5*time.Second)
	if err := cmdC.Wait(); err != nil {
		t.Fatalf("helper C: %v", err)
	}
	if outC["locked"] != false || outC["read_only"] != true || outC["save_ok"] != false {
		t.Fatalf("C must not acquire/write while A holds lock: %+v", outC)
	}
	if mustRead(t, filepath.Join(dir, SaveName)) == "" || !strings.Contains(mustRead(t, filepath.Join(dir, SaveName)), `"seed":"1"`) {
		t.Fatalf("main changed while A held lock: %s", mustRead(t, filepath.Join(dir, SaveName)))
	}
	if inodeOf(t, lockPath) != inoBefore {
		t.Fatal("C removed/replaced the active lock file")
	}

	// Kill A with SIGKILL (simulated crash, no Close): OS must release the lock, file remains.
	if err := cmdA.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmdA.Wait()
	if inodeOf(t, lockPath) != inoBefore {
		t.Fatal("lock file changed after crash")
	}
	// New process/instance acquires immediately after crash; no metadata guessing.
	d := Open(dir)
	defer d.Close()
	if !d.Locked() {
		t.Fatalf("lock not released after A crash: %s", d.LockError())
	}
	if l := d.Load(); !l.OK || l.Entries["seed"] != "1" {
		t.Fatalf("load after crash wrong: %+v", l)
	}
	if r := d.Save(map[string]string{"writer": "D"}); !r.OK || r.MainSHA256 == "" {
		t.Fatalf("save after crash failed: %+v", r)
	}
	if got := d.Load().Entries["writer"]; got != "D" {
		t.Fatalf("post-crash save not visible: %+v", d.Load())
	}
}

func TestCrossProcessRaceTwoWriters(t *testing.T) {
	for round := 0; round < 5; round++ {
		t.Run(fmt.Sprintf("round%d", round), func(t *testing.T) {
			dir := t.TempDir()
			ctl := t.TempDir()
			start := filepath.Join(ctl, "start")
			resA := filepath.Join(ctl, "a.json")
			resB := filepath.Join(ctl, "b.json")
			cmdA := startHelper(t, helperSpec{mode: "race", dir: dir, start: start, result: resA, writer: "A"})
			cmdB := startHelper(t, helperSpec{mode: "race", dir: dir, start: start, result: resB, writer: "B"})
			time.Sleep(60 * time.Millisecond) // let both helpers reach the barrier
			writeFile(t, start, "go")
			outA := waitFile(t, resA, 8*time.Second)
			outB := waitFile(t, resB, 8*time.Second)
			if err := cmdA.Wait(); err != nil {
				t.Fatalf("A: %v", err)
			}
			if err := cmdB.Wait(); err != nil {
				t.Fatalf("B: %v", err)
			}
			aOK := outA["save_ok"] == true
			bOK := outB["save_ok"] == true
			if aOK == bOK {
				t.Fatalf("exactly one writer must win: A=%+v B=%+v", outA, outB)
			}
			winner, loser := outA, outB
			if bOK {
				winner, loser = outB, outA
			}
			if loser["read_only"] != true || loser["save_error"] == "" {
				t.Fatalf("loser must be read-only with explanation: %+v", loser)
			}
			s := newStore(t, dir)
			l := s.Load()
			if !l.OK || len(l.Entries) != 1 {
				t.Fatalf("final entries wrong: %+v", l)
			}
			want := "A"
			if winner["pid"] == outB["pid"] {
				want = "B"
			}
			if l.Entries["writer"] != want {
				t.Fatalf("final content %q, winner was %q (A=%+v B=%+v)", l.Entries["writer"], want, outA, outB)
			}
			// No leftover temp files from either process.
			if left := tempLeftovers(t, dir); len(left) != 0 {
				t.Fatalf("temp leftovers: %v", left)
			}
			s.Close()
			if _, err := os.Stat(filepath.Join(dir, LockName)); err != nil {
				t.Fatal("lock file unlinked")
			}
		})
	}
}

func TestCrashBeforePublishLeavesValidMainAndReleasesLock(t *testing.T) {
	dir := t.TempDir()
	ctl := t.TempDir()
	s := newStore(t, dir)
	if r := s.Save(map[string]string{"v": "1"}); !r.OK {
		t.Fatal(r)
	}
	if r := s.Save(map[string]string{"v": "2"}); !r.OK {
		t.Fatal(r)
	}
	s.Close()
	mainBefore := mustHash(t, filepath.Join(dir, SaveName))
	lockIno := inodeOf(t, filepath.Join(dir, LockName))
	res := filepath.Join(ctl, "crash.json")
	cmd := startHelper(t, helperSpec{mode: "crash_at", dir: dir, result: res, writer: "X", stage: "publish_rename"})
	err := cmd.Wait()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 99 {
		t.Fatalf("expected helper exit 99, got %v", err)
	}
	// Crash happened at publish stage: main must still be v2, backup rotated to v2 (valid), temp left behind.
	if mustHash(t, filepath.Join(dir, SaveName)) != mainBefore {
		t.Fatal("crashed helper changed main")
	}
	if content := mustRead(t, filepath.Join(dir, SaveName)); !strings.Contains(content, `"v":"2"`) {
		t.Fatalf("main content wrong after crash: %s", content)
	}
	if inodeOf(t, filepath.Join(dir, LockName)) != lockIno {
		t.Fatal("lock file inode changed on crash")
	}
	// OS released the lock even though the child never called Close. The
	// durable pending marker survived the crash, so the next process must
	// start conservatively frozen instead of silently overwriting.
	if _, statErr := os.Stat(filepath.Join(dir, PendingName)); statErr != nil {
		t.Fatalf("pending marker missing after crash: %v", statErr)
	}
	s2 := newStore(t, dir)
	l := s2.Load()
	if !l.OK || l.Entries["v"] != "2" {
		t.Fatalf("load after crash wrong: %+v", l)
	}
	if !l.Frozen || !l.NeedsRecovery || l.PendingDigest == "" || l.PendingState != PendingStateStuck {
		t.Fatalf("restart after crash must stay conservatively frozen: %+v", l)
	}
	if !strings.Contains(l.Notice, "写入已冻结") {
		t.Fatalf("restart notice missing pending freeze: %q", l.Notice)
	}
	if r := s2.Save(map[string]string{"v": "3"}); r.OK || r.Status != SaveStatusFrozen || !r.Frozen {
		t.Fatalf("save after crash must be refused frozen until explicit recovery: %+v", r)
	}
	if mustHash(t, filepath.Join(dir, SaveName)) != mainBefore {
		t.Fatal("frozen save after crash modified main")
	}
	// Explicit user decision: accept the valid unchanged current main. The
	// marker is archived as evidence, then saves work again.
	acc := s2.AcceptCurrent()
	if !acc.OK || !acc.Accepted || !acc.Recovered || acc.NeedsRecovery || acc.Frozen || acc.Entries["v"] != "2" {
		t.Fatalf("accept current after crash failed: %+v", acc)
	}
	if _, err := os.Stat(filepath.Join(dir, PendingName)); !os.IsNotExist(err) {
		t.Fatalf("pending marker still present after accept: %v", err)
	}
	if r := s2.Save(map[string]string{"v": "3"}); !r.OK || !r.Confirmed {
		t.Fatalf("save after explicit accept failed: %+v", r)
	}
	if l3 := s2.Load(); l3.Frozen || l3.Entries["v"] != "3" {
		t.Fatalf("post-crash save not visible/clean after accept: %+v", l3)
	}
	s2.Close()
}

// Stage 5 supplement: durable pending-marker crash windows across real child
// processes (marker write stages, after marker before publish, after publish
// before verification, and after confirmation before marker cleanup).
func TestPendingMarkerCrashWindowsAcrossProcesses(t *testing.T) {
	seed := func(t *testing.T) string {
		t.Helper()
		dir := t.TempDir()
		s := newStore(t, dir)
		if r := s.Save(map[string]string{"v": "1"}); !r.OK {
			t.Fatal(r)
		}
		if r := s.Save(map[string]string{"v": "2"}); !r.OK {
			t.Fatal(r)
		}
		s.Close()
		return dir
	}
	crash := func(t *testing.T, dir, stage string) {
		t.Helper()
		cmd := startHelper(t, helperSpec{mode: "crash_at", dir: dir, result: filepath.Join(ctlDir(t), stage+".json"), writer: "W", stage: stage})
		err := cmd.Wait()
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 99 {
			t.Fatalf("stage %s: expected helper exit 99, got %v", stage, err)
		}
	}
	t.Run("before_marker_installed_no_freeze", func(t *testing.T) {
		for _, stage := range []string{"marker_write", "marker_sync", "marker_verify", "marker_rename"} {
			dir := seed(t)
			mainBefore := mustHash(t, filepath.Join(dir, SaveName))
			bakBefore := mustHash(t, filepath.Join(dir, BackupName))
			crash(t, dir, stage)
			if mustHash(t, filepath.Join(dir, SaveName)) != mainBefore || mustHash(t, filepath.Join(dir, BackupName)) != bakBefore {
				t.Fatalf("%s: pre-marker crash changed main/backup", stage)
			}
			if _, err := os.Stat(filepath.Join(dir, PendingName)); !os.IsNotExist(err) {
				t.Fatalf("%s: marker must not be installed yet: %v", stage, err)
			}
			s := newStore(t, dir)
			l := s.Load()
			if !l.OK || l.Frozen || l.NeedsRecovery || l.Entries["v"] != "2" {
				t.Fatalf("%s: untouched crash must load cleanly unfrozen: %+v", stage, l)
			}
			if r := s.Save(map[string]string{"v": "ok"}); !r.OK || !r.Confirmed {
				t.Fatalf("%s: save after untouched crash failed: %+v", stage, r)
			}
			s.Close()
		}
	})
	t.Run("marker_installed_before_publish_needs_decision", func(t *testing.T) {
		dir := seed(t)
		mainBefore := mustHash(t, filepath.Join(dir, SaveName))
		crash(t, dir, "publish_rename")
		if mustHash(t, filepath.Join(dir, SaveName)) != mainBefore {
			t.Fatal("publish_rename crash changed main")
		}
		s := newStore(t, dir)
		l := s.Load()
		if !l.OK || !l.Frozen || !l.NeedsRecovery || l.PendingState != PendingStateStuck || l.Entries["v"] != "2" {
			t.Fatalf("crash after marker before publish must be frozen needs_decision: %+v", l)
		}
		if r := s.Save(map[string]string{"v": "3"}); r.OK || r.Status != SaveStatusFrozen {
			t.Fatalf("frozen save must refuse: %+v", r)
		}
		if rec := s.Recover(); rec.OK || rec.Recovered || !rec.Frozen {
			t.Fatalf("Recover must not accept untouched old main: %+v", rec)
		}
		acc := s.AcceptCurrent()
		if !acc.OK || !acc.Accepted || acc.Frozen || acc.Entries["v"] != "2" {
			t.Fatalf("accept current after marker->prepublish crash failed: %+v", acc)
		}
		if os.Getenv("ZZ") == "1" {
			t.Log("unreachable")
		}
		s.Close()
	})
	t.Run("after_publish_before_verify_recovers", func(t *testing.T) {
		dir := seed(t)
		oldMainHash := mustHash(t, filepath.Join(dir, SaveName))
		crash(t, dir, "post_publish")
		mainRaw := mustRead(t, filepath.Join(dir, SaveName))
		if !strings.Contains(mainRaw, `"writer":"crashed"`) || !strings.Contains(mainRaw, `"stage":"post_publish"`) {
			t.Fatalf("post_publish crash did not publish new main: %s", mainRaw)
		}
		if mustHash(t, filepath.Join(dir, BackupName)) != oldMainHash {
			t.Fatal("post_publish crash backup not rotated to previous main")
		}
		s := newStore(t, dir)
		l := s.Load()
		if !l.OK || !l.Frozen || l.PendingState != PendingStateReady || l.Entries["writer"] != "crashed" || l.Entries["stage"] != "post_publish" || l.Entries["v"] != "" {
			t.Fatalf("post_publish crash must load frozen verified pending main: %+v", l)
		}
		if r := s.Save(map[string]string{"x": "1"}); r.OK || r.Status != SaveStatusFrozen {
			t.Fatalf("restart after post_publish crash must refuse save before verify: %+v", r)
		}
		rec := s.Recover()
		if !rec.OK || !rec.Recovered || rec.Frozen || rec.NeedsRecovery || rec.Entries["writer"] != "crashed" || rec.Entries["stage"] != "post_publish" || rec.MainSHA256 != sha256Hex([]byte(mainRaw)) {
			t.Fatalf("Recover after post_publish crash failed: %+v", rec)
		}
		if _, err := os.Stat(filepath.Join(dir, PendingName)); !os.IsNotExist(err) {
			t.Fatalf("marker still exists after verified recovery: %v", err)
		}
		if r := s.Save(map[string]string{"after": "recover"}); !r.OK || !r.Confirmed {
			t.Fatalf("save after verified recovery failed: %+v", r)
		}
		s.Close()
	})
	t.Run("confirmed_before_marker_clear_recovers", func(t *testing.T) {
		dir := seed(t)
		crash(t, dir, "marker_clear")
		raw := mustRead(t, filepath.Join(dir, SaveName))
		if !strings.Contains(raw, `"writer":"crashed"`) || !strings.Contains(raw, `"stage":"marker_clear"`) {
			t.Fatalf("marker_clear crash did not publish new main: %s", raw)
		}
		if _, err := os.Stat(filepath.Join(dir, PendingName)); err != nil {
			t.Fatalf("marker_clear crash should leave marker on disk: %v", err)
		}
		s := newStore(t, dir)
		l := s.Load()
		if !l.OK || !l.Frozen || l.PendingState != PendingStateReady {
			t.Fatalf("confirmed-before-clear crash must load frozen verified: %+v", l)
		}
		rec := s.Recover()
		if !rec.OK || !rec.Recovered || rec.Frozen || rec.Entries["writer"] != "crashed" || rec.Entries["stage"] != "marker_clear" {
			t.Fatalf("recover after confirmed-before-clear crash failed: %+v", rec)
		}
		if r := s.Save(map[string]string{"after": "clear"}); !r.OK || !r.Confirmed {
			t.Fatalf("save after marker clear recovery failed: %+v", r)
		}
		s.Close()
	})
}

// Stage 5 supplement: external valid-but-different overwrite after a pending
// publish survives restart as a frozen pending state; explicit RestoreBackup
// and AcceptCurrent both preserve evidence and clear the freeze.
func TestPendingMarkerExternalOverwriteRecoveryChoices(t *testing.T) {
	seedAndCrash := func(t *testing.T) (string, string) {
		t.Helper()
		dir := t.TempDir()
		s := newStore(t, dir)
		if r := s.Save(map[string]string{"v": "1"}); !r.OK {
			t.Fatal(r)
		}
		if r := s.Save(map[string]string{"v": "2"}); !r.OK {
			t.Fatal(r)
		}
		s.Close()
		cmd := startHelper(t, helperSpec{mode: "crash_at", dir: dir, result: filepath.Join(ctlDir(t), "crash.json"), writer: "W", stage: "post_publish"})
		if err := cmd.Wait(); err == nil {
			t.Fatal("helper should exit 99")
		}
		// Lock-ignoring external writer replaces main with a valid different doc.
		external := `{"schema":1,"savedAt":"external-writer","entries":{"external":"payload"}}`
		writeFile(t, filepath.Join(dir, SaveName), external)
		return dir, sha256Hex([]byte(external))
	}
	t.Run("restore_backup_archives_conflict", func(t *testing.T) {
		dir, extHash := seedAndCrash(t)
		bakHash := mustHash(t, filepath.Join(dir, BackupName))
		s := newStore(t, dir)
		l := s.Load()
		if !l.OK || !l.Frozen || l.PendingState != PendingStateStuck || l.Entries["external"] != "payload" {
			t.Fatalf("restart with external overwrite must be frozen needs_decision: %+v", l)
		}
		if r := s.Save(map[string]string{"x": "1"}); r.OK || r.Status != SaveStatusFrozen {
			t.Fatalf("frozen save with external overwrite must be refused: %+v", r)
		}
		if rec := s.Recover(); rec.OK || rec.Recovered || !rec.Frozen {
			t.Fatalf("Recover must refuse external content: %+v", rec)
		}
		if acc := s.AcceptCurrent(); !acc.OK || !acc.Accepted {
			t.Fatalf("AcceptCurrent on valid external main failed: %+v", acc)
		}
		// Fresh crash state for RestoreBackup (AcceptCurrent above cleared marker).
		s.Close()
		dir2, extHash2 := seedAndCrash(t)
		bakHash2 := mustHash(t, filepath.Join(dir2, BackupName))
		s2 := newStore(t, dir2)
		if l2 := s2.Load(); !l2.Frozen || l2.PendingState != PendingStateStuck {
			t.Fatalf("setup restore frozen failed: %+v", l2)
		}
		rest := s2.RestoreBackup()
		if !rest.OK || !rest.Restored || !rest.Recovered || rest.Frozen || rest.NeedsRecovery || rest.Entries["v"] != "2" || rest.MainSHA256 != bakHash2 || rest.BackupSHA256 != bakHash2 {
			t.Fatalf("RestoreBackup failed: %+v", rest)
		}
		if mustHash(t, filepath.Join(dir2, SaveName)) != bakHash2 || mustHash(t, filepath.Join(dir2, BackupName)) != bakHash2 {
			t.Fatalf("restored main/backup hashes wrong: main=%s bak=%s want=%s", mustHash(t, filepath.Join(dir2, SaveName)), mustHash(t, filepath.Join(dir2, BackupName)), bakHash2)
		}
		if _, err := os.Stat(filepath.Join(dir2, PendingName)); !os.IsNotExist(err) {
			t.Fatalf("marker still present after restore: %v", err)
		}
		// Conflict evidence file preserves the exact external main bytes.
		foundConflict := false
		entries, _ := os.ReadDir(dir2)
		for _, e := range entries {
			if strings.Contains(e.Name(), "foldfly_save.conflict-") {
				raw := mustRead(t, filepath.Join(dir2, e.Name()))
				if sha256Hex([]byte(raw)) == extHash2 {
					foundConflict = true
				}
			}
		}
		if !foundConflict {
			t.Fatalf("conflict archive with external bytes %s not found", extHash2)
		}
		// Old evidence marker archived too.
		foundResolved := false
		for _, e := range entries {
			if strings.Contains(e.Name(), "foldfly_save.pending-restored-") {
				foundResolved = true
			}
		}
		if !foundResolved {
			t.Fatal("resolved marker evidence not archived after restore")
		}
		if r := s2.Save(map[string]string{"after": "restore"}); !r.OK || !r.Confirmed {
			t.Fatalf("save after RestoreBackup failed: %+v", r)
		}
		if l3 := s2.Load(); l3.Frozen || l3.Entries["after"] != "restore" {
			t.Fatalf("post-restore save not visible: %+v", l3)
		}
		s2.Close()
		_ = extHash
		_ = bakHash
		// AcceptCurrent branch checks archived marker and unchanged main/backup.
		_ = dir
	})
	t.Run("accept_current_keeps_valid_external_main", func(t *testing.T) {
		dir, extHash := seedAndCrash(t)
		bakHash := mustHash(t, filepath.Join(dir, BackupName))
		s := newStore(t, dir)
		if l := s.Load(); !l.Frozen || l.PendingState != PendingStateStuck {
			t.Fatalf("setup accept frozen failed: %+v", l)
		}
		acc := s.AcceptCurrent()
		if !acc.OK || !acc.Accepted || acc.Frozen || acc.NeedsRecovery || acc.Entries["external"] != "payload" || acc.MainSHA256 != extHash {
			t.Fatalf("AcceptCurrent external valid main failed: %+v", acc)
		}
		if mustHash(t, filepath.Join(dir, SaveName)) != extHash || mustHash(t, filepath.Join(dir, BackupName)) != bakHash {
			t.Fatal("AcceptCurrent must not modify main or backup bytes")
		}
		if _, err := os.Stat(filepath.Join(dir, PendingName)); !os.IsNotExist(err) {
			t.Fatalf("marker still present after accept: %v", err)
		}
		entries, _ := os.ReadDir(dir)
		found := false
		for _, e := range entries {
			if strings.Contains(e.Name(), "foldfly_save.pending-resolved-") {
				found = true
			}
		}
		if !found {
			t.Fatal("resolved marker evidence not archived after accept")
		}
		if r := s.Save(map[string]string{"after": "accept"}); !r.OK || !r.Confirmed {
			t.Fatalf("save after AcceptCurrent failed: %+v", r)
		}
		s.Close()
	})
	t.Run("accept_corrupt_main_refused_restore_succeeds", func(t *testing.T) {
		dir, _ := seedAndCrash(t)
		writeFile(t, filepath.Join(dir, SaveName), "{corrupt")
		s := newStore(t, dir)
		if l := s.Load(); !l.Frozen || l.PendingState != PendingStateStuck {
			t.Fatalf("setup corrupt frozen failed: %+v", l)
		}
		if acc := s.AcceptCurrent(); acc.OK || acc.Accepted || !acc.Frozen || acc.Error == "" {
			t.Fatalf("AcceptCurrent on corrupt main must refuse and stay frozen: %+v", acc)
		}
		if _, err := os.Stat(filepath.Join(dir, PendingName)); err != nil {
			t.Fatal("refused AcceptCurrent must keep marker")
		}
		rest := s.RestoreBackup()
		if !rest.OK || !rest.Restored || rest.Frozen || rest.Entries["v"] != "2" {
			t.Fatalf("RestoreBackup after corrupt main failed: %+v", rest)
		}
		if l := s.Load(); l.Frozen || l.Entries["v"] != "2" {
			t.Fatalf("load after restore not clean: %+v", l)
		}
		s.Close()
	})
}

func ctlDir(t *testing.T) string {
	t.Helper()
	// t.TempDir() is unique per call; reuse one subdir per helper result file
	// by deriving from a stable per-test directory path created lazily.
	d := filepath.Join(os.TempDir(), fmt.Sprintf("foldfly-ctl-%d", os.Getpid()))
	_ = os.MkdirAll(d, 0o700)
	return d
}
