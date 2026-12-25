package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"foldfly/internal/platform/desktopstore"
)

func goodRecoverResult(entries map[string]string) desktopstore.RecoverResult {
	digest := digestOfEntries(entries)
	rawMain := "main-sha"
	return desktopstore.RecoverResult{
		OK: true, Recovered: true, MatchesPending: true,
		Entries: entries, EntriesDigest: digest,
		ExpectedEntriesDigest: digest, ExpectedMainSHA256: rawMain,
		MainSHA256: rawMain, BackupSHA256: "backup-sha",
		NeedsRecovery: false, Frozen: false,
		Notice: "自检通过",
	}
}

// Stage 6 P2-2: both recovery-outcome mappings must be defensively consistent
// and never report recovered/confirmed from incomplete or contradictory Store
// results.
func TestPersistOutcomeFromRecoverDefensive(t *testing.T) {
	entries := map[string]string{"a": "1"}
	digest := digestOfEntries(entries)
	good := goodRecoverResult(entries)
	if out := persistOutcomeFromRecover(good); out.Status != "recovered" || !out.OK || !out.Recovered || !out.Confirmed {
		t.Fatalf("valid recover result should map recovered: %+v", out)
	}
	cases := []struct {
		name string
		mod  func(r *desktopstore.RecoverResult)
	}{
		{"matches_pending_false", func(r *desktopstore.RecoverResult) { r.MatchesPending = false }},
		{"expected_main_sha_empty", func(r *desktopstore.RecoverResult) { r.ExpectedMainSHA256 = "" }},
		{"expected_entries_digest_empty", func(r *desktopstore.RecoverResult) { r.ExpectedEntriesDigest = "" }},
		{"digest_mismatch_expected", func(r *desktopstore.RecoverResult) {
			r.ExpectedEntriesDigest = digestOfEntries(map[string]string{"a": "2"})
		}},
		{"entries_content_mismatch_digest", func(r *desktopstore.RecoverResult) { r.Entries = map[string]string{"a": "2"} }},
		{"nil_entries", func(r *desktopstore.RecoverResult) { r.Entries = nil }},
		{"main_sha_empty", func(r *desktopstore.RecoverResult) { r.MainSHA256 = "" }},
		{"main_sha_mismatch_expected", func(r *desktopstore.RecoverResult) { r.MainSHA256 = "different-main-sha" }},
		{"frozen_flag", func(r *desktopstore.RecoverResult) { r.Frozen = true }},
		{"needs_recovery_flag", func(r *desktopstore.RecoverResult) { r.NeedsRecovery = true }},
		{"error_present", func(r *desktopstore.RecoverResult) { r.Error = "boom" }},
		{"recovered_false", func(r *desktopstore.RecoverResult) { r.Recovered = false }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := goodRecoverResult(entries)
			tc.mod(&r)
			out := persistOutcomeFromRecover(r)
			if out.Status == "recovered" || out.OK || out.Recovered || out.Confirmed {
				t.Fatalf("%s must not map recovered/confirmed: %+v", tc.name, out)
			}
			if !out.Frozen || !out.NeedsRecovery {
				t.Fatalf("%s must stay frozen/needs recovery: %+v", tc.name, out)
			}
		})
	}
	// Clean reload without pending publish maps no_recovery, never saved/confirmed.
	clean := goodRecoverResult(entries)
	clean.Recovered = false
	clean.ExpectedEntriesDigest = ""
	clean.ExpectedMainSHA256 = ""
	clean.MatchesPending = false
	outClean := persistOutcomeFromRecover(clean)
	if outClean.Status != "no_recovery" || outClean.Confirmed || outClean.Recovered {
		t.Fatalf("clean reload must map no_recovery without confirmed: %+v", outClean)
	}
	_ = digest
}

func TestPersistOutcomeFromRecoveryChoiceDefensive(t *testing.T) {
	entries := map[string]string{"external": "payload"}
	digest := digestOfEntries(entries)
	makeChoice := func() desktopstore.RecoverResult {
		return desktopstore.RecoverResult{
			OK: true, Recovered: true, Accepted: true,
			Entries: entries, EntriesDigest: digest, MainSHA256: "main-sha",
			BackupSHA256: "backup-sha", Notice: "accepted",
		}
	}
	if out := persistOutcomeFromRecoveryChoice(makeChoice()); out.Status != "recovered" || !out.OK || !out.Recovered || !out.Confirmed {
		t.Fatalf("valid accept choice should map recovered: %+v", out)
	}
	restored := makeChoice()
	restored.Accepted = false
	restored.Restored = true
	if out := persistOutcomeFromRecoveryChoice(restored); out.Status != "recovered" {
		t.Fatalf("valid restore choice should map recovered: %+v", out)
	}
	cases := []struct {
		name string
		mod  func(r *desktopstore.RecoverResult)
	}{
		{"both_accepted_and_restored", func(r *desktopstore.RecoverResult) { r.Restored = true }},
		{"neither_accepted_nor_restored", func(r *desktopstore.RecoverResult) { r.Accepted = false }},
		{"main_sha_empty", func(r *desktopstore.RecoverResult) { r.MainSHA256 = "" }},
		{"digest_empty", func(r *desktopstore.RecoverResult) { r.EntriesDigest = "" }},
		{"digest_mismatch_content", func(r *desktopstore.RecoverResult) {
			r.EntriesDigest = digestOfEntries(map[string]string{"external": "other"})
		}},
		{"nil_entries", func(r *desktopstore.RecoverResult) { r.Entries = nil }},
		{"frozen_flag", func(r *desktopstore.RecoverResult) { r.Frozen = true }},
		{"needs_recovery_flag", func(r *desktopstore.RecoverResult) { r.NeedsRecovery = true }},
		{"error_present", func(r *desktopstore.RecoverResult) { r.Error = "boom" }},
		{"ok_false", func(r *desktopstore.RecoverResult) { r.OK = false }},
		{"recovered_false", func(r *desktopstore.RecoverResult) { r.Recovered = false }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := makeChoice()
			tc.mod(&r)
			out := persistOutcomeFromRecoveryChoice(r)
			if out.Status == "recovered" || out.OK || out.Recovered || out.Confirmed || !out.Frozen || !out.NeedsRecovery {
				t.Fatalf("%s must be rejected as frozen/unconfirmed: %+v", tc.name, out)
			}
		})
	}
}

func jsonMap(t *testing.T, raw string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("invalid JSON %q: %v", raw, err)
	}
	return m
}

func testBridge() *FoldFlyBridge { return &FoldFlyBridge{} }

// M7 P0: StoreOpen/StoreClose must invalidate the previous session and all
// caches; an A-session can never persist into Store B, and old tokens cannot
// be reused after switching or closing stores.
func TestBridgeStoreSessionIdentityIsolation(t *testing.T) {
	dirA, dirB := t.TempDir(), t.TempDir()
	b := testBridge()

	// Seed B with a real save plus a pending marker scenario later; capture bytes.
	ob := jsonMap(t, b.StoreOpen(dirB))
	if ob["ok"] != true || ob["locked"] != true {
		t.Fatalf("open B failed: %+v", ob)
	}
	if r := jsonMap(t, b.StoreSave(`{"seed":"B"}`)); r["ok"] != true {
		t.Fatalf("seed B save failed: %+v", r)
	}
	b.StoreClose()
	bBytesPath := filepath.Join(dirB, desktopstore.SaveName)
	bBefore, err := os.ReadFile(bBytesPath)
	if err != nil {
		t.Fatal(err)
	}

	// Open A, create a session with cached mesh/sample/active state.
	oa := jsonMap(t, b.StoreOpen(dirA))
	if oa["ok"] != true || oa["locked"] != true {
		t.Fatalf("open A failed: %+v", oa)
	}
	genA := oa["store_generation"]
	if genA == nil {
		t.Fatalf("store_open envelope missing store_generation: %+v", oa)
	}
	sn := jsonMap(t, b.SessionNew(`{}`))
	if sn["ok"] != true || sn["storeGeneration"] != genA {
		t.Fatalf("session_new identity mismatch: %+v", sn)
	}
	for _, raw := range []string{
		`{"type":"open_plane","planeId":"dart"}`,
		`{"type":"begin_fold"}`,
	} {
		if r := jsonMap(t, b.SessionAction(raw)); r["ok"] != true {
			t.Fatalf("action %s failed: %+v", raw, r)
		}
	}
	mesh := jsonMap(t, b.FoldMesh(`{"planeId":"dart","paperId":"a4"}`))
	oldMeshToken, _ := mesh["token"].(string)
	if mesh["ok"] != true || oldMeshToken == "" {
		t.Fatalf("FoldMesh setup failed: %+v", mesh)
	}
	if len(b.MeshVertices(oldMeshToken)) == 0 {
		t.Fatal("mesh buffer missing before switch")
	}
	fly := jsonMap(t, b.Fly(`{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":15}`))
	if fly["ok"] != true {
		t.Fatalf("Fly setup failed: %+v", fly)
	}
	smeta := jsonMap(t, b.SamplesMeta())
	oldSampleRev, _ := smeta["revision"].(string)
	if oldSampleRev == "" || len(b.SamplesChunk(0, 1, oldSampleRev)) == 0 {
		t.Fatalf("sample cache missing before switch: %+v", smeta)
	}
	aHashBefore := hashFileForTest(t, filepath.Join(dirA, desktopstore.SaveName))

	// Switch to B WITHOUT calling SessionNew: old A session/caches must die.
	ob2 := jsonMap(t, b.StoreOpen(dirB))
	if ob2["ok"] != true || ob2["locked"] != true || ob2["session_invalidated"] != true {
		t.Fatalf("switch to B must report invalidated old session: %+v", ob2)
	}
	genB := ob2["store_generation"]
	if genB == genA {
		t.Fatalf("store generation did not advance: %v", genB)
	}
	rAction := jsonMap(t, b.SessionAction(`{"type":"fold_next"}`))
	if rAction["ok"] != false || rAction["invalidated"] != true {
		t.Fatalf("old A session action must be rejected after switching to B: %+v", rAction)
	}
	if b.MeshMeta() == "" || !strings.Contains(b.MeshMeta(), `"ok":false`) {
		t.Fatalf("old mesh meta must be invalid after store switch: %s", b.MeshMeta())
	}
	if len(b.MeshVertices(oldMeshToken)) != 0 {
		t.Fatal("old mesh token returned bytes after store switch")
	}
	if len(b.SamplesChunk(0, 1, oldSampleRev)) != 0 {
		t.Fatal("old sample token returned bytes after store switch")
	}
	if !strings.Contains(b.SamplesMeta(), `"ok":false`) {
		t.Fatalf("old samples meta must be invalid after store switch: %s", b.SamplesMeta())
	}
	bAfter, err := os.ReadFile(bBytesPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(bAfter) != string(bBefore) {
		t.Fatalf("Store B bytes were modified by stale A session: %q -> %q", bBefore, bAfter)
	}
	if hashFileForTest(t, filepath.Join(dirA, desktopstore.SaveName)) != aHashBefore {
		t.Fatal("Store A bytes changed during switch")
	}
	// A new session over B is allowed and bound to B's generation; dirty actions persist to B.
	snB := jsonMap(t, b.SessionNew(`{"seed":"B"}`))
	if snB["ok"] != true || snB["storeGeneration"] != genB {
		t.Fatalf("new session over B wrong identity: %+v", snB)
	}
	if r := jsonMap(t, b.SessionAction(`{"type":"open_plane","planeId":"dart"}`)); r["ok"] != true {
		t.Fatalf("new B session action failed: %+v", r)
	}
	if r := jsonMap(t, b.SessionAction(`{"type":"begin_fold"}`)); r["ok"] != true || r["saved"] != true {
		t.Fatalf("new B session persist failed: %+v", r)
	}
	if hashFileForTest(t, filepath.Join(dirB, desktopstore.SaveName)) == hashFileForTestBytes(bBefore) {
		t.Fatal("new B session did not persist to B")
	}
	// Capture a B mesh token then close store: session/token must die.
	meshB := jsonMap(t, b.FoldMesh(`{"planeId":"dart","paperId":"a4"}`))
	tokB, _ := meshB["token"].(string)
	if tokB == "" {
		t.Fatalf("B mesh setup failed: %+v", meshB)
	}
	// Stale A mesh/sample tokens must remain invalid even AFTER B populates caches.
	if len(b.MeshVertices(oldMeshToken)) != 0 {
		t.Fatal("stale A mesh token accessed B mesh buffer after B populated cache")
	}
	if len(b.SamplesChunk(0, 1, oldSampleRev)) != 0 {
		t.Fatal("stale A sample token accessed B sample buffer after B populated cache")
	}
	closeRes := jsonMap(t, b.StoreClose())
	if closeRes["ok"] != true || closeRes["session_invalidated"] != true {
		t.Fatalf("close must invalidate session: %+v", closeRes)
	}
	if r := jsonMap(t, b.SessionAction(`{"type":"fold_next"}`)); r["ok"] != false || r["invalidated"] != true {
		t.Fatalf("action after StoreClose must be rejected+invalidated: %+v", r)
	}
	if len(b.MeshVertices(tokB)) != 0 || !strings.Contains(b.MeshMeta(), `"ok":false`) {
		t.Fatal("mesh cache survived StoreClose")
	}
	if r := jsonMap(t, b.StoreSave(`{"x":"1"}`)); r["ok"] != false {
		t.Fatalf("direct save after close must fail: %+v", r)
	}
	// SessionNew without a store is read-only and dirty actions cannot persist.
	snNoStore := jsonMap(t, b.SessionNew(`{}`))
	if snNoStore["ok"] != true || snNoStore["readOnly"] != true {
		t.Fatalf("session without store must be read-only: %+v", snNoStore)
	}
	if r := jsonMap(t, b.SessionAction(`{"type":"open_plane","planeId":"dart"}`)); r["ok"] != true {
		t.Fatalf("read-only in-memory navigation failed: %+v", r)
	}
	dirty := jsonMap(t, b.SessionAction(`{"type":"begin_fold"}`))
	if dirty["ok"] != false || dirty["invalidated"] != true {
		t.Fatalf("dirty action without store must fail+rollback: %+v", dirty)
	}
}

func hashFileForTest(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("hashFileForTest failed reading %s: %v", path, err)
	}
	return sha256HexForBridgeTest(raw)
}

func hashFileForTestBytes(raw []byte) string { return sha256HexForBridgeTest(raw) }

func sha256HexForBridgeTest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// M7 F3: a recovered panic in guard() must genuinely invalidate cached state.
func TestGuardPanicInvalidatesCaches(t *testing.T) {
	b := testBridge()
	mesh := jsonMap(t, b.FoldMesh(`{"planeId":"dart","paperId":"a4"}`))
	tok, _ := mesh["token"].(string)
	if tok == "" || len(b.MeshVertices(tok)) == 0 {
		t.Fatalf("mesh setup failed: %+v", mesh)
	}
	fly := jsonMap(t, b.Fly(`{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":15}`))
	smeta := jsonMap(t, b.SamplesMeta())
	srev, _ := smeta["revision"].(string)
	if fly["ok"] != true || srev == "" || len(b.SamplesChunk(0, 1, srev)) == 0 {
		t.Fatalf("fly setup failed: fly=%+v meta=%+v", fly, smeta)
	}
	out := b.guard(func() string {
		panic("injected-guard-panic")
	})
	r := jsonMap(t, out)
	if r["ok"] != false || r["invalidated"] != true || !strings.Contains(fmt.Sprint(r["error"]), "injected-guard-panic") {
		t.Fatalf("guard panic response wrong: %+v", r)
	}
	if len(b.MeshVertices(tok)) != 0 || !strings.Contains(b.MeshMeta(), `"ok":false`) {
		t.Fatal("guard panic left stale mesh cache valid")
	}
	if len(b.SamplesChunk(0, 1, srev)) != 0 || !strings.Contains(b.SamplesMeta(), `"ok":false`) {
		t.Fatal("guard panic left stale samples cache valid")
	}
	// Read-only guard panic must NOT wipe newer valid caches.
	mesh2 := jsonMap(t, b.FoldMesh(`{"planeId":"dart","paperId":"a4"}`))
	tok2, _ := mesh2["token"].(string)
	if tok2 == "" {
		t.Fatalf("mesh2 setup failed: %+v", mesh2)
	}
	roOut := jsonMap(t, b.guardReadOnly(func() string {
		panic("readonly-panic")
	}))
	if roOut["ok"] != false || roOut["invalidated"] == true {
		t.Fatalf("guardReadOnly panic response wrong: %+v", roOut)
	}
	if len(b.MeshVertices(tok2)) == 0 {
		t.Fatal("guardReadOnly panic must not invalidate valid mesh cache")
	}
}

// M7 F4: stale request sequences cannot invalidate or overwrite newer results.
func TestStaleRequestCannotInvalidateNewer(t *testing.T) {
	b := testBridge()
	mesh := jsonMap(t, b.FoldMesh(`{"planeId":"dart","paperId":"a4"}`))
	tok, _ := mesh["token"].(string)
	if mesh["ok"] != true || tok == "" {
		t.Fatalf("mesh setup failed: %+v", mesh)
	}
	seqOld := b.nextRequestSeq()
	seqNew := b.nextRequestSeq()
	stale := jsonMap(t, b.failRequest(seqOld, os.ErrInvalid))
	if stale["invalidated"] == true {
		t.Fatalf("stale failure must not report invalidated: %+v", stale)
	}
	if len(b.MeshVertices(tok)) == 0 {
		t.Fatal("stale failure invalidated newer mesh cache")
	}
	current := jsonMap(t, b.failRequest(seqNew, os.ErrInvalid))
	if current["invalidated"] != true {
		t.Fatalf("current failure should invalidate: %+v", current)
	}
	if len(b.MeshVertices(tok)) != 0 {
		t.Fatal("current failure did not invalidate mesh cache")
	}
	// Concurrent FoldMesh/Fly smoke under -race: every response must be valid
	// JSON and stale results must never leave corrupted buffers.
	var wg sync.WaitGroup
	errs := make(chan string, 32)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for _, raw := range []string{
				b.FoldMesh(`{"planeId":"dart","paperId":"a4"}`),
				b.Fly(`{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":15}`),
				b.FoldState(`{"planeId":"dart","paperId":"a4","upToStep":0}`),
			} {
				var m map[string]any
				if err := json.Unmarshal([]byte(raw), &m); err != nil {
					errs <- fmt.Sprintf("invalid JSON from concurrent call: %v (%q)", err, raw)
				}
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}

func TestNoRecoveryClearsRecoveredEntries(t *testing.T) {
	entries := map[string]string{"v": "1"}
	d := digestOfEntries(entries)
	out := persistOutcomeFromRecover(desktopstore.RecoverResult{
		OK:            true,
		Recovered:     false,
		Entries:       entries,
		EntriesDigest: d,
		MainSHA256:    "abc",
	})
	if out.Status != "no_recovery" || !out.OK || out.RecoveredEntries != nil {
		t.Fatalf("no_recovery must clear unverified RecoveredEntries: %+v", out)
	}
	// ok_false with otherwise valid fields must stay unconfirmed/frozen.
	outBad := persistOutcomeFromRecover(desktopstore.RecoverResult{
		OK:                    false,
		Recovered:             true,
		MatchesPending:        true,
		Entries:               entries,
		EntriesDigest:         d,
		ExpectedEntriesDigest: d,
		MainSHA256:            "abc",
		ExpectedMainSHA256:    "abc",
	})
	if outBad.OK || outBad.Confirmed || !outBad.Frozen || !outBad.NeedsRecovery || outBad.RecoveredEntries != nil {
		t.Fatalf("ok_false must fail closed: %+v", outBad)
	}
}
