package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"foldfly/internal/platform/desktopstore"
)

// v0.7.3 M10.1 bridge-level acceptance for F01/F02/F03. These tests drive the
// real FoldFlyBridge entry points (StoreOpen/StoreSave/SessionNew/SessionAction)
// against real store hooks, so the structured contract is verified at the
// bridge boundary rather than only inside desktopstore.

const (
	v073BridgeExternalMain   = `{"schema":1,"savedAt":"2026-12-26T05:00:00Z","entries":{"external":"changed"}}`
	v073BridgeExternalBackup = `{"schema":1,"savedAt":"2026-12-26T05:01:00Z","entries":{"external":"backup"}}`
)

func v073BridgeDirSnapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range entries {
		if e.IsDir() {
			out[e.Name()] = "<dir>"
			continue
		}
		raw, rerr := os.ReadFile(filepath.Join(dir, e.Name()))
		if rerr != nil {
			out[e.Name()] = "<unreadable:" + rerr.Error() + ">"
			continue
		}
		sum := sha256.Sum256(raw)
		out[e.Name()] = hex.EncodeToString(sum[:])
	}
	return out
}

func v073BridgeSnapDiff(a, b map[string]string) string {
	names := map[string]bool{}
	for k := range a {
		names[k] = true
	}
	for k := range b {
		names[k] = true
	}
	sorted := make([]string, 0, len(names))
	for k := range names {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	var parts []string
	for _, k := range sorted {
		if a[k] != b[k] {
			parts = append(parts, k+": "+a[k]+" -> "+b[k])
		}
	}
	return strings.Join(parts, "; ")
}

func v073BridgeCreatePending(t *testing.T, b *FoldFlyBridge) {
	t.Helper()
	if b.store == nil {
		t.Fatal("createPending requires an open store")
	}
	if r := jsonMap(t, b.StoreSave(`{"v":"1"}`)); r["ok"] != true || r["status"] != "saved" {
		t.Fatalf("seed save v1 failed: %+v", r)
	}
	b.store.SetHook(func(stage string) error {
		if stage == "verify_final" {
			return errors.New("injected-verify-final")
		}
		return nil
	})
	r := jsonMap(t, b.StoreSave(`{"v":"2"}`))
	b.store.SetHook(nil)
	if r["ok"] != false || r["status"] != "unconfirmed" || r["frozen"] != true || r["needs_recovery"] != true {
		t.Fatalf("pending save v2 must be unconfirmed/frozen: %+v", r)
	}
}

// F01: bridge A holds the lock with a real pending marker; bridge B opens the
// same directory read-only. B's SessionNew + reload_store / accept_store /
// restore_backup_store must all be refused as read_only, must keep B frozen,
// and must not change a single byte in the save directory. Only A's explicit
// reload_store may confirm and lift the freeze.
func TestV073BridgeF01ReadOnlyCompetingInstanceCannotRecoverOrWrite(t *testing.T) {
	dir := t.TempDir()
	a := testBridge()
	oa := jsonMap(t, a.StoreOpen(dir))
	if oa["ok"] != true || oa["locked"] != true || oa["read_only"] == true {
		t.Fatalf("holder A open failed: %+v", oa)
	}
	defer a.StoreClose()
	v073BridgeCreatePending(t, a)

	snapBefore := v073BridgeDirSnapshot(t, dir)
	if _, ok := snapBefore[desktopstore.PendingName]; !ok {
		t.Fatalf("setup did not leave a durable pending marker: %v", snapBefore)
	}

	b := testBridge()
	ob := jsonMap(t, b.StoreOpen(dir))
	if ob["ok"] != true || ob["locked"] != false || ob["read_only"] != true {
		t.Fatalf("contender B must open read-only: %+v", ob)
	}
	defer b.StoreClose()
	if st := jsonMap(t, b.StoreStatus()); st["locked"] != false || st["read_only"] != true {
		t.Fatalf("B StoreStatus must report read-only: %+v", st)
	}
	sn := jsonMap(t, b.SessionNew(`{}`))
	if sn["ok"] != true || sn["readOnly"] != true || sn["persistFrozen"] != true {
		t.Fatalf("B session must be read-only and frozen by the pending marker: %+v", sn)
	}
	for _, action := range []string{
		`{"type":"reload_store"}`,
		`{"type":"accept_store"}`,
		`{"type":"restore_backup_store"}`,
	} {
		env := jsonMap(t, b.SessionAction(action))
		if env["ok"] != false {
			t.Fatalf("F01: B %s must fail read-only: %+v", action, env)
		}
		p, _ := env["persistence"].(map[string]any)
		if p == nil || p["status"] != "read_only" || p["frozen"] != true || p["needs_recovery"] != true {
			t.Fatalf("F01: B %s must report persistence status=read_only frozen: %+v", action, env)
		}
		if p["recovered"] == true || p["confirmed"] == true || p["ok"] == true {
			t.Fatalf("F01: B %s must never claim recovered/confirmed/ok: %+v", action, env)
		}
		if env["persistFrozen"] != true || env["needsRecovery"] != true {
			t.Fatalf("F01: B %s must keep the session frozen: %+v", action, env)
		}
		if e, _ := env["error"].(string); !strings.Contains(e, "只读") {
			t.Fatalf("F01: B %s error must explain read-only refusal: %+v", action, env)
		}
	}
	if snapAfter := v073BridgeDirSnapshot(t, dir); v073BridgeSnapDiff(snapBefore, snapAfter) != "" {
		t.Fatalf("F01: read-only bridge B mutated the save directory: %s", v073BridgeSnapDiff(snapBefore, snapAfter))
	}
	if r := jsonMap(t, b.StoreSave(`{"v":"rogue"}`)); r["ok"] != false || r["read_only"] != true || r["frozen"] != true || (r["status"] != "frozen" && r["status"] != "read_only") {
		t.Fatalf("F01: B direct save must be refused read-only: %+v", r)
	}
	if snapAfter := v073BridgeDirSnapshot(t, dir); v073BridgeSnapDiff(snapBefore, snapAfter) != "" {
		t.Fatalf("F01: B direct save mutated the save directory: %s", v073BridgeSnapDiff(snapBefore, snapAfter))
	}

	// Holder A stays frozen until its own explicit reload_store confirms.
	if r := jsonMap(t, a.StoreSave(`{"v":"while-frozen"}`)); r["ok"] != false || r["frozen"] != true || r["status"] != "frozen" {
		t.Fatalf("F01: holder A must stay frozen before explicit recover: %+v", r)
	}
	// A's session mirrors the unconfirmed snapshot v2 (as it does after an
	// in-session save whose verify_final failed and froze the session).
	sa := jsonMap(t, a.SessionNew(`{"v":"2"}`))
	if sa["ok"] != true || sa["persistFrozen"] != true {
		t.Fatalf("A session must start frozen from the pending marker: %+v", sa)
	}
	rec := jsonMap(t, a.SessionAction(`{"type":"reload_store"}`))
	p, _ := rec["persistence"].(map[string]any)
	if rec["ok"] != true || rec["persistFrozen"] == true || p == nil || p["status"] != "recovered" || p["confirmed"] != true {
		t.Fatalf("F01: holder A reload_store must confirm recovery: %+v", rec)
	}
	// B is still read-only after A recovers; its retry is refused and changes nothing.
	snapAfterA := v073BridgeDirSnapshot(t, dir)
	envB := jsonMap(t, b.SessionAction(`{"type":"reload_store"}`))
	pB, _ := envB["persistence"].(map[string]any)
	if envB["ok"] != false || pB == nil || pB["status"] != "read_only" || envB["persistFrozen"] != true {
		t.Fatalf("F01: B must stay read-only/frozen after A recovered: %+v", envB)
	}
	if snapFinal := v073BridgeDirSnapshot(t, dir); v073BridgeSnapDiff(snapAfterA, snapFinal) != "" {
		t.Fatalf("F01: B retry after A recovery mutated the directory: %s", v073BridgeSnapDiff(snapAfterA, snapFinal))
	}
	// Only after confirmation may A write again.
	if r := jsonMap(t, a.StoreSave(`{"v":"after-recover"}`)); r["ok"] != true || r["status"] != "saved" || r["confirmed"] != true {
		t.Fatalf("F01: holder A save after confirmed recovery failed: %+v", r)
	}
}

// F01 (read-only mapping): a plain read-only reload with no pending marker is
// a no_recovery (never saved/confirmed), and any read-only result with pending
// or an error stays read_only + frozen.
func TestV073BridgeF01PersistOutcomeReadOnlyMapping(t *testing.T) {
	clean := persistOutcomeFromRecover(desktopstore.RecoverResult{
		Status: desktopstore.RecoverStatusReadOnly, OK: true, EntriesDigest: "digest-1", MainSHA256: "main-1",
	})
	if clean.Status != "no_recovery" || !clean.OK || clean.Recovered || clean.Confirmed || clean.Frozen || clean.NeedsRecovery || clean.RecoveredEntries != nil {
		t.Fatalf("clean read-only reload must map to no_recovery: %+v", clean)
	}
	frozen := persistOutcomeFromRecover(desktopstore.RecoverResult{
		Status: desktopstore.RecoverStatusReadOnly, OK: false, Frozen: true, NeedsRecovery: true, ReadOnly: true,
		Error: "只读模式：未持有独占存档锁，无法核对或解除待确认保存",
	})
	if frozen.Status != "read_only" || frozen.OK || frozen.Recovered || frozen.Confirmed || !frozen.Frozen || !frozen.NeedsRecovery {
		t.Fatalf("read-only pending reload must map to read_only+frozen: %+v", frozen)
	}
	choice := persistOutcomeFromRecoveryChoice(desktopstore.RecoverResult{
		Status: desktopstore.RecoverStatusReadOnly, ReadOnly: true, Frozen: true, NeedsRecovery: true,
		Error: "只读模式：未持有独占存档锁，无法接受当前主档或恢复备份",
	})
	if choice.Status != "read_only" || choice.OK || choice.Recovered || choice.Confirmed || !choice.Frozen || !choice.NeedsRecovery {
		t.Fatalf("read-only recovery choice must map to read_only+frozen: %+v", choice)
	}
}

// F02: after marker_clear the main save is externally rewritten. The bridge
// Save must never report saved/confirmed/ok, must freeze and reinstall the
// marker, preserve the external bytes and report the failure on the next open.
func TestV073BridgeF02MarkerClearExternalRewriteNeverSaved(t *testing.T) {
	dir := t.TempDir()
	b := testBridge()
	if o := jsonMap(t, b.StoreOpen(dir)); o["ok"] != true || o["locked"] != true {
		t.Fatalf("open failed: %+v", o)
	}
	defer b.StoreClose()
	if r := jsonMap(t, b.StoreSave(`{"v":"1"}`)); r["ok"] != true || r["status"] != "saved" {
		t.Fatalf("seed save failed: %+v", r)
	}
	mainPath := filepath.Join(dir, desktopstore.SaveName)
	rotatedMainRaw, err := os.ReadFile(mainPath)
	if err != nil {
		t.Fatal(err)
	}
	b.store.SetHook(func(stage string) error {
		if stage == "marker_clear" {
			return os.WriteFile(mainPath, []byte(v073BridgeExternalMain), 0o600)
		}
		return nil
	})
	r := jsonMap(t, b.StoreSave(`{"v":"2"}`))
	b.store.SetHook(nil)
	if r["ok"] != false || r["status"] == "saved" || r["confirmed"] != false || r["frozen"] != true || r["needs_recovery"] != true {
		t.Fatalf("F02: save after marker_clear external rewrite must be unconfirmed/frozen, not saved: %+v", r)
	}
	if r["status"] != "unconfirmed" {
		t.Fatalf("F02: expected status unconfirmed: %+v", r)
	}
	mainAfter, err := os.ReadFile(mainPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(mainAfter) != v073BridgeExternalMain {
		t.Fatalf("F02: external main bytes were not preserved: %q", mainAfter)
	}
	bakAfter, err := os.ReadFile(filepath.Join(dir, desktopstore.BackupName))
	if err != nil {
		t.Fatal(err)
	}
	if string(bakAfter) != string(rotatedMainRaw) {
		t.Fatalf("F02: backup must hold the legally rotated previous main, got %q", bakAfter)
	}
	if _, err := os.Lstat(filepath.Join(dir, desktopstore.PendingName)); err != nil {
		t.Fatalf("F02: pending marker must be reinstalled: %v", err)
	}
	if r2 := jsonMap(t, b.StoreSave(`{"v":"3"}`)); r2["ok"] != false || r2["frozen"] != true || r2["status"] != "frozen" {
		t.Fatalf("F02: store must stay frozen after the failed confirm: %+v", r2)
	}
	// A fresh bridge over the same dir (after close) must still see the frozen pending state.
	b.StoreClose()
	b2 := testBridge()
	o2 := jsonMap(t, b2.StoreOpen(dir))
	if o2["ok"] != true || o2["frozen"] != true || o2["needs_recovery"] != true || o2["pending_state"] == "" {
		t.Fatalf("F02: reopen must surface the frozen pending state: %+v", o2)
	}
	sn := jsonMap(t, b2.SessionNew(`{}`))
	if sn["persistFrozen"] != true || sn["needsRecovery"] != true {
		t.Fatalf("F02: reopened session must start frozen: %+v", sn)
	}
	b2.StoreClose()
}

// F03: publish_rename writes a legitimate external backup between publish and
// the backup rotation. The bridge Save must report failed/frozen, keep the
// external backup bytes intact and leave the pending marker in place.
func TestV073BridgeF03PublishRenameExternalBackupPreserved(t *testing.T) {
	dir := t.TempDir()
	b := testBridge()
	if o := jsonMap(t, b.StoreOpen(dir)); o["ok"] != true || o["locked"] != true {
		t.Fatalf("open failed: %+v", o)
	}
	defer b.StoreClose()
	if r := jsonMap(t, b.StoreSave(`{"v":"1"}`)); r["ok"] != true {
		t.Fatalf("seed save failed: %+v", r)
	}
	mainBefore, err := os.ReadFile(filepath.Join(dir, desktopstore.SaveName))
	if err != nil {
		t.Fatal(err)
	}
	bakPath := filepath.Join(dir, desktopstore.BackupName)
	b.store.SetHook(func(stage string) error {
		if stage == "publish_rename" {
			return os.WriteFile(bakPath, []byte(v073BridgeExternalBackup), 0o600)
		}
		return nil
	})
	r := jsonMap(t, b.StoreSave(`{"v":"2"}`))
	b.store.SetHook(nil)
	if r["ok"] != false || (r["status"] != "frozen" && r["status"] != "failed") || r["frozen"] != true || r["confirmed"] == true {
		t.Fatalf("F03: save after publish_rename external backup rewrite must be frozen/not-saved: %+v", r)
	}
	bakAfter, err := os.ReadFile(bakPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(bakAfter) != v073BridgeExternalBackup {
		t.Fatalf("F03: external backup was overwritten: %q", bakAfter)
	}
	mainAfter, err := os.ReadFile(filepath.Join(dir, desktopstore.SaveName))
	if err != nil {
		t.Fatal(err)
	}
	if string(mainAfter) != string(mainBefore) {
		t.Fatalf("F03: failed save changed main: %q -> %q", mainBefore, mainAfter)
	}
	if _, err := os.Lstat(filepath.Join(dir, desktopstore.PendingName)); err != nil {
		t.Fatalf("F03: pending marker must remain as evidence: %v", err)
	}
	if r2 := jsonMap(t, b.StoreSave(`{"v":"3"}`)); r2["ok"] != false || r2["frozen"] != true || r2["status"] != "frozen" {
		t.Fatalf("F03: store must stay frozen after the failed publish: %+v", r2)
	}
}
