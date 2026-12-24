package desktop

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"foldfly/internal/platform/desktopstore"
)

func bridgeSaveOutcome(res desktopstore.SaveResult) PersistOutcome {
	return PersistOutcome{
		Status: res.Status, OK: res.OK, Published: res.Published, MainChanged: res.MainChanged,
		Confirmed: res.Confirmed, NeedsRecovery: res.NeedsRecovery, Frozen: res.Frozen,
		Warning: res.Warning, Error: res.Error, MainSHA256: res.MainSHA256,
		BackupSHA256: res.BackupSHA256, EntriesDigest: res.EntriesDigest,
	}
}

func bridgeRecoverOutcome(res desktopstore.RecoverResult) PersistOutcome {
	out := PersistOutcome{
		RecoveredEntries: res.Entries, Notice: res.Notice, Error: res.Error,
		MainSHA256: res.MainSHA256, BackupSHA256: res.BackupSHA256, EntriesDigest: res.EntriesDigest,
	}
	switch {
	case res.OK && res.Recovered:
		out.Status, out.OK, out.Recovered, out.Confirmed = "recovered", true, true, true
	case res.OK && !res.Recovered && !res.Frozen && !res.NeedsRecovery && res.Error == "" && res.EntriesDigest != "":
		out.Status, out.OK = "no_recovery", true
		if out.Notice == "" {
			out.Notice = "当前没有待确认的发布记录，无需恢复"
		}
	default:
		out.Status, out.NeedsRecovery, out.Frozen = "unconfirmed", true, true
		if out.Error == "" {
			out.Error = "重新加载主存档未确认，继续保持写入冻结"
		}
	}
	return out
}

// Real Store → Session integration (no mocks): post_publish byte corruption,
// freeze, refused retry, failed reload, exact-byte restore, digest-verified
// unlock and a following confirmed save that rotates the backup.
func TestRealStoreSessionUnconfirmedFreezeAndRecovery(t *testing.T) {
	dir := t.TempDir()
	st := desktopstore.Open(dir)
	defer st.Close()
	if !st.Locked() {
		t.Fatalf("store not locked: %s", st.LockError())
	}
	at := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	st.Now = func() time.Time { return at }
	mainPath := filepath.Join(dir, desktopstore.SaveName)
	bakPath := filepath.Join(dir, desktopstore.BackupName)

	s := NewSession(nil)
	s.SetClock(func() time.Time { return at })
	s.SetPersist(func(entries map[string]string) PersistOutcome {
		return bridgeSaveOutcome(st.Save(entries))
	}, func() PersistOutcome {
		return bridgeRecoverOutcome(st.Recover())
	})
	mustAct(t, s, Action{Type: "open_plane", PlaneID: "dart"})
	mustAct(t, s, Action{Type: "begin_fold"})
	// Capture the current main (the generation that the next save rotates into
	// backup); never guess between main and an older backup.
	preMain, err := os.ReadFile(mainPath)
	if err != nil {
		t.Fatal(err)
	}
	preMainHash := sha256HexForTest(preMain)

	// Real post_publish corruption: capture the freshly published bytes, then
	// corrupt the main file before final read-back verification.
	var published []byte
	st.SetHook(func(stage string) error {
		if stage != "post_publish" {
			return nil
		}
		raw, rerr := os.ReadFile(mainPath)
		if rerr != nil {
			return rerr
		}
		published = raw
		return os.WriteFile(mainPath, []byte("{corrupted-during-post-publish"), 0o600)
	})
	out, err := s.Act(Action{Type: "fold_next"})
	if err != nil {
		t.Fatalf("unconfirmed publish must not roll back: %v", err)
	}
	st.SetHook(nil)
	if out.Persist.Status != "unconfirmed" || out.Persist.OK || out.Persist.Confirmed || !out.PersistFrozen || !out.Persist.Frozen || !out.Persist.NeedsRecovery || out.State.Step != 1 {
		t.Fatalf("real store unconfirmed outcome wrong: %+v frozen=%v step=%d", out.Persist, out.PersistFrozen, out.State.Step)
	}
	corruptRaw, _ := os.ReadFile(mainPath)
	if string(corruptRaw) != "{corrupted-during-post-publish" {
		t.Fatalf("main was not actually corrupted on disk: %q", corruptRaw)
	}
	bakRaw, _ := os.ReadFile(bakPath)
	if sha256HexForTest(bakRaw) != preMainHash || out.Persist.BackupSHA256 != preMainHash {
		t.Fatalf("backup must remain the previous valid generation: disk=%s result=%s want=%s", sha256HexForTest(bakRaw), out.Persist.BackupSHA256, preMainHash)
	}
	if out.Persist.MainSHA256 == "" || out.Persist.EntriesDigest == "" || out.Persist.EntriesDigest != storageEntriesDigest(s.StorageSnapshot()) {
		t.Fatalf("structured hashes/digest wrong: %+v session=%s", out.Persist, storageEntriesDigest(s.StorageSnapshot()))
	}

	// A second dirty action is refused without touching disk or invoking a retry.
	before := fingerprint(t, s)
	if _, err := s.Act(Action{Type: "fold_next"}); err == nil || !strings.Contains(err.Error(), "冻结") {
		t.Fatalf("dirty action while frozen must fail: %v", err)
	}
	if fingerprint(t, s) != before || string(mustReadBytes(t, mainPath)) != string(corruptRaw) {
		t.Fatal("frozen action modified session or corrupt main evidence")
	}
	// Reload against corrupt main fails, keeps freeze and evidence.
	outBad, err := s.Act(Action{Type: "reload_store"})
	if err == nil || !strings.Contains(err.Error(), "解析") || !outBad.PersistFrozen || outBad.Persist.Status != "unconfirmed" {
		t.Fatalf("reload with corrupt main must fail frozen: out=%+v err=%v", outBad.Persist, err)
	}
	if string(mustReadBytes(t, mainPath)) != string(corruptRaw) || sha256HexForTest(mustReadBytes(t, bakPath)) != preMainHash {
		t.Fatal("failed reload modified evidence/backup")
	}
	// Exact published bytes restored: reload verifies RecoveredEntries digest +
	// raw hash + session snapshot digest and lifts the freeze.
	if err := os.WriteFile(mainPath, published, 0o600); err != nil {
		t.Fatal(err)
	}
	outGood, err := s.Act(Action{Type: "reload_store"})
	if err != nil || outGood.PersistFrozen || outGood.Persist.Status != "recovered" || !outGood.Persist.OK || !outGood.Persist.Recovered || outGood.Persist.EntriesDigest != out.Persist.EntriesDigest {
		t.Fatalf("exact-byte reload did not unlock: out=%+v err=%v", outGood.Persist, err)
	}
	// Following save confirms normally and rotates the restored main into backup.
	publishedHash := sha256HexForTest(published)
	outNext := mustAct(t, s, Action{Type: "fold_next"})
	if outNext.Persist.Status != "saved" || !outNext.Persist.OK || !outNext.Persist.Confirmed || outNext.PersistFrozen || outNext.State.Step < 2 && !outNext.State.FoldComplete {
		t.Fatalf("post-recovery save not confirmed: %+v step=%d", outNext.Persist, outNext.State.Step)
	}
	if sha256HexForTest(mustReadBytes(t, bakPath)) != publishedHash {
		t.Fatal("backup was not rotated to the recovered published generation")
	}
}

func mustReadBytes(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func sha256HexForTest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
