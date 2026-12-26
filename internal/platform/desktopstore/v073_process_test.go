package desktopstore

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// F03 stability gates: at least 10 real two-process race rounds and 100 rounds
// of dual-process lock contention + restart. Every round must leave exactly
// the expected files (no lost/extra evidence, no duplicate history, no temp
// leftovers) and the winner's save must be the only committed generation.
func TestV073_F03_RaceWriters10Rounds(t *testing.T) {
	for round := 0; round < 10; round++ {
		t.Run(fmt.Sprintf("round%02d", round), func(t *testing.T) {
			dir := t.TempDir()
			ctl := t.TempDir()
			start := filepath.Join(ctl, "start")
			resA := filepath.Join(ctl, "a.json")
			resB := filepath.Join(ctl, "b.json")
			cmdA := startHelper(t, helperSpec{mode: "race", dir: dir, start: start, result: resA, writer: "A"})
			cmdB := startHelper(t, helperSpec{mode: "race", dir: dir, start: start, result: resB, writer: "B"})
			time.Sleep(60 * time.Millisecond)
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
			want := "A"
			if bOK {
				winner, loser = outB, outA
				want = "B"
			}
			if loser["read_only"] != true || loser["save_error"] == "" {
				t.Fatalf("loser must be read-only with explanation: %+v", loser)
			}
			if winner["published"] != true {
				t.Fatalf("winner must publish: %+v", winner)
			}
			s := Open(dir)
			if !s.Locked() {
				s.Close()
				t.Fatalf("reopen lock failed: %s", s.LockError())
			}
			l := s.Load()
			s.Close()
			if !l.OK || l.Frozen || l.NeedsRecovery || len(l.Entries) != 1 || l.Entries["writer"] != want {
				t.Fatalf("final entries wrong: want writer=%s got %+v", want, l)
			}
			if extra := v073UnexpectedFiles(t, dir, SaveName, LockName); len(extra) != 0 {
				t.Fatalf("unexpected files after race: %v", extra)
			}
		})
	}
}

func TestV073_F03_DualProcessLockAndRestart100Rounds(t *testing.T) {
	dir := t.TempDir()
	prevMain := ""
	for round := 0; round < 100; round++ {
		ctl := t.TempDir()
		ready := filepath.Join(ctl, "ready")
		stop := filepath.Join(ctl, "stop")
		result := filepath.Join(ctl, "res.json")
		writer := fmt.Sprintf("round-%03d", round)
		cmd := startHelper(t, helperSpec{mode: "hold", dir: dir, ready: ready, stop: stop, result: result, writer: writer})
		waitReady(t, ready, 10*time.Second)

		// Contender in this process while the child holds the OS lock: read-only,
		// cannot save, plain reload only reads and mutates nothing.
		snapBefore := v073DirSnapshot(t, dir)
		b := Open(dir)
		if b.Locked() || !b.ReadOnly() {
			b.Close()
			t.Fatalf("round %d: contender must be read-only", round)
		}
		if bs := b.Save(map[string]string{"writer": "contender"}); bs.OK || bs.Published {
			b.Close()
			t.Fatalf("round %d: contender save must be refused: %+v", round, bs)
		}
		rec := b.Recover()
		if rec.Recovered || rec.Frozen || rec.NeedsRecovery {
			b.Close()
			t.Fatalf("round %d: read-only reload must not recover/freeze: %+v", round, rec)
		}
		if round == 0 {
			if rec.OK || rec.EntriesDigest != "" {
				b.Close()
				t.Fatalf("round 0: no main exists yet, read-only reload must not pretend to load: %+v", rec)
			}
		} else if !rec.OK || rec.Entries["writer"] != fmt.Sprintf("round-%03d", round-1) {
			b.Close()
			t.Fatalf("round %d: read-only reload should see the previous generation: %+v", round, rec)
		}
		b.Close()
		if ok, _ := v073SnapshotEqual(snapBefore, v073DirSnapshot(t, dir)); !ok {
			t.Fatalf("round %d: read-only contender mutated the directory", round)
		}

		writeFile(t, stop, "go")
		out := waitFile(t, result, 10*time.Second)
		if err := cmd.Wait(); err != nil {
			t.Fatalf("round %d helper: %v", round, err)
		}
		if out["save_ok"] != true || out["published"] != true {
			t.Fatalf("round %d child save failed: %+v", round, out)
		}

		// Restart: a brand-new store in the parent must see exactly this round's
		// generation with the previous generation rotated into backup.
		s := Open(dir)
		if !s.Locked() {
			s.Close()
			t.Fatalf("round %d: restart lock failed: %s", round, s.LockError())
		}
		l := s.Load()
		if !l.OK || l.Frozen || l.NeedsRecovery || len(l.Entries) != 1 || l.Entries["writer"] != writer {
			s.Close()
			t.Fatalf("round %d: restart load wrong: %+v", round, l)
		}
		mainRaw := mustRead(t, filepath.Join(dir, SaveName))
		if round > 0 {
			if got := mustRead(t, filepath.Join(dir, BackupName)); got != prevMain {
				s.Close()
				t.Fatalf("round %d: backup must equal the previous round's main", round)
			}
		}
		prevMain = mainRaw
		s.Close()
		if extra := v073UnexpectedFiles(t, dir, SaveName, BackupName, LockName); len(extra) != 0 {
			t.Fatalf("round %d: unexpected files (lost/duplicate evidence): %v", round, extra)
		}
	}
}
