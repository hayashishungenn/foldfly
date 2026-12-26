package desktop

import (
	"strings"
	"testing"

	"foldfly/internal/game"
)

// v0.7.3 M10.1 F01 session-level contract: a read-only store (OS lock not
// held) must keep its structured read_only status through reload_store,
// accept_store and restore_backup_store. The session stays write-frozen, never
// adopts unverified entries, and never lifts the freeze.
func TestV073SessionReadOnlyRecoveryPreservesStatusAndFreeze(t *testing.T) {
	readOnlyOutcome := PersistOutcome{
		Status: "read_only", OK: false, Confirmed: false, Recovered: false,
		NeedsRecovery: true, Frozen: true,
		Error: "只读模式：未持有独占存档锁，无法核对或解除待确认保存；主存档、备份与待确认标记均未修改",
	}
	s := NewSession(game.NewMemStorageFrom(map[string]string{"keep": "1"}))
	s.SetClock(fixedClock(t))
	s.StartPersistFrozen("expected-digest", "检测到上次保存未确认完成，写入已冻结")

	reloadCalls, acceptCalls, restoreCalls := 0, 0, 0
	s.SetPersist(func(map[string]string) PersistOutcome {
		t.Fatal("read-only frozen session must never attempt a save")
		return PersistOutcome{}
	}, func() PersistOutcome {
		reloadCalls++
		return readOnlyOutcome
	})
	s.SetStoreRecovery(func() PersistOutcome {
		acceptCalls++
		return readOnlyOutcome
	}, func() PersistOutcome {
		restoreCalls++
		return readOnlyOutcome
	})

	out, err := s.Act(Action{Type: "reload_store"})
	if err == nil || !strings.Contains(err.Error(), "只读") {
		t.Fatalf("read-only reload_store must fail with the read-only reason: err=%v", err)
	}
	if out.Persist.Status != "read_only" || out.Persist.OK || out.Persist.Confirmed || out.Persist.Recovered {
		t.Fatalf("read-only reload_store must preserve status=read_only without recovery claims: %+v", out.Persist)
	}
	if !out.PersistFrozen || !out.Persist.Frozen || !out.Persist.NeedsRecovery {
		t.Fatalf("read-only reload_store must keep the session frozen: %+v frozen=%v", out.Persist, out.PersistFrozen)
	}
	if reloadCalls != 1 {
		t.Fatalf("reload callback calls = %d, want 1", reloadCalls)
	}

	for _, act := range []string{"accept_store", "restore_backup_store"} {
		out, err := s.Act(Action{Type: act})
		if err == nil || !strings.Contains(err.Error(), "只读") {
			t.Fatalf("read-only %s must fail with the read-only reason: err=%v", act, err)
		}
		if out.Persist.Status != "read_only" || out.Persist.OK || out.Persist.Confirmed || out.Persist.Recovered {
			t.Fatalf("read-only %s must preserve status=read_only: %+v", act, out.Persist)
		}
		if !out.PersistFrozen || !out.Persist.Frozen || !out.Persist.NeedsRecovery {
			t.Fatalf("read-only %s must keep the session frozen: %+v frozen=%v", act, out.Persist, out.PersistFrozen)
		}
	}
	if acceptCalls != 1 || restoreCalls != 1 {
		t.Fatalf("choice callbacks calls accept=%d restore=%d, want 1/1", acceptCalls, restoreCalls)
	}
	// Storage was never replaced by unverified entries and writes stay frozen.
	if snap := s.StorageSnapshot(); len(snap) != 1 || snap["keep"] != "1" {
		t.Fatalf("read-only recovery must not replace session storage: %+v", snap)
	}
	if _, err := s.Act(Action{Type: "open_plane", PlaneID: "dart"}); err != nil {
		t.Fatalf("non-dirty navigation should still work while frozen: %v", err)
	}
	if _, err := s.Act(Action{Type: "begin_fold"}); err == nil || !strings.Contains(err.Error(), "冻结") {
		t.Fatalf("dirty action must stay frozen after read-only refusals: %v", err)
	}
}
