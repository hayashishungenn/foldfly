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
	// OS released the lock even though the child never called Close.
	s2 := newStore(t, dir)
	l := s2.Load()
	if !l.OK || l.Entries["v"] != "2" {
		t.Fatalf("load after crash wrong: %+v", l)
	}
	if r := s2.Save(map[string]string{"v": "3"}); !r.OK {
		t.Fatalf("save after crash failed: %+v", r)
	}
	if s2.Load().Entries["v"] != "3" {
		t.Fatal("post-crash save not visible")
	}
	s2.Close()
}
