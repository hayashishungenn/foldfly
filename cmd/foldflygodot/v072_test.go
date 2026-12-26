package main

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// v0.7.2 (build 9) bridge concurrency/cache tests: C09-C12.
// ---------------------------------------------------------------------------

// C09: a panic recovered by an older guard() must not invalidate caches minted
// by a newer successful request.
func TestV072_C09_StaleGuardPanicDoesNotWipeNewerCaches(t *testing.T) {
	b := testBridge()
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan string)
	go func() {
		done <- b.guard(func() string {
			close(entered)
			<-release
			panic("injected-stale-guard-panic")
		})
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("guard closure never entered")
	}
	mesh := jsonMap(t, b.FoldMesh(`{"planeId":"dart","paperId":"a4"}`))
	tok, _ := mesh["token"].(string)
	if mesh["ok"] != true || tok == "" || len(b.MeshVertices(tok)) == 0 {
		t.Fatalf("FoldMesh setup failed: %+v", mesh)
	}
	close(release)
	out := <-done
	r := jsonMap(t, out)
	if r["ok"] != false {
		t.Fatalf("panic must return ok=false, got %+v", r)
	}
	if r["invalidated"] == true {
		t.Fatalf("stale panic must not report invalidated (newer request exists): %+v", r)
	}
	if len(b.MeshVertices(tok)) == 0 {
		t.Fatalf("stale guard panic wiped newer mesh cache/token: %s", out)
	}
	mm := jsonMap(t, b.MeshMeta())
	if mm["ok"] != true || mm["token"] != tok {
		t.Fatalf("newer mesh meta must survive stale panic: %+v", mm)
	}
	// A panic from the current request still invalidates as before.
	cur := jsonMap(t, b.guard(func() string { panic("injected-current-panic") }))
	if cur["ok"] != false || cur["invalidated"] != true {
		t.Fatalf("current-request panic must invalidate: %+v", cur)
	}
	if len(b.MeshVertices(tok)) != 0 || !strings.Contains(b.MeshMeta(), `"ok":false`) {
		t.Fatalf("current-request panic must clear mesh cache")
	}
}

// C10: Fly returns the samplesToken atomically with the flight result and the
// legacy SamplesMeta reports the same revision.
func TestV072_C10_FlyReturnsSamplesTokenAtomically(t *testing.T) {
	b := testBridge()
	fly := jsonMap(t, b.Fly(`{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":15}`))
	if fly["ok"] != true {
		t.Fatalf("Fly failed: %+v", fly)
	}
	tok, _ := fly["samplesToken"].(string)
	if tok == "" {
		t.Fatalf("Fly response must carry samplesToken atomically: %+v", fly)
	}
	smeta := jsonMap(t, b.SamplesMeta())
	if smeta["revision"] != tok {
		t.Fatalf("SamplesMeta revision %v != Fly samplesToken %q", smeta["revision"], tok)
	}
	if len(b.SamplesChunk(0, 1, tok)) == 0 {
		t.Fatalf("samplesToken from Fly must read sample bytes")
	}
	// Reset invalidates the token and advances the request sequence.
	b.mu.Lock()
	seqBefore := b.requestSeq
	b.mu.Unlock()
	reset := jsonMap(t, b.Reset())
	if reset["ok"] != true {
		t.Fatalf("Reset failed: %+v", reset)
	}
	b.mu.Lock()
	seqAfter := b.requestSeq
	b.mu.Unlock()
	if seqAfter <= seqBefore {
		t.Fatalf("Reset must advance requestSeq (%d -> %d)", seqBefore, seqAfter)
	}
	if len(b.SamplesChunk(0, 1, tok)) != 0 || !strings.Contains(b.SamplesMeta(), `"ok":false`) {
		t.Fatalf("Reset must invalidate the Fly samplesToken")
	}
}

// C10: a Fly request that started before Reset cannot write its samples/token
// back into the cache after Reset completed.
func TestV072_C10_InFlightFlyBeforeResetCannotWriteBackCache(t *testing.T) {
	b := testBridge()
	if m := jsonMap(t, b.FoldMesh(`{"planeId":"dart","paperId":"a4"}`)); m["ok"] != true {
		t.Fatalf("FoldMesh setup failed: %+v", m)
	}
	b.mu.Lock()
	seqBefore := b.requestSeq
	b.mu.Unlock()
	globalKernelMu.Lock()
	done := make(chan string, 1)
	go func() {
		done <- b.Fly(`{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":15}`)
	}()
	// Deterministically wait until Fly has taken its request sequence (which it
	// does BEFORE waiting on globalKernelMu).
	deadline := time.Now().Add(5 * time.Second)
	for {
		b.mu.Lock()
		cur := b.requestSeq
		b.mu.Unlock()
		if cur > seqBefore {
			break
		}
		if time.Now().After(deadline) {
			globalKernelMu.Unlock()
			t.Fatal("Fly did not take a request sequence")
		}
		runtime.Gosched()
	}
	reset := jsonMap(t, b.Reset())
	if reset["ok"] != true {
		globalKernelMu.Unlock()
		t.Fatalf("Reset failed: %+v", reset)
	}
	globalKernelMu.Unlock()
	var flyOut string
	select {
	case flyOut = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Fly did not finish after Reset")
	}
	fm := jsonMap(t, flyOut)
	if fm["ok"] != false {
		t.Fatalf("Fly that started before Reset must be refused, got %+v", fm)
	}
	if tok, _ := fm["samplesToken"].(string); tok != "" {
		t.Fatalf("stale Fly must not mint a samplesToken: %+v", fm)
	}
	if len(b.SamplesChunk(0, 1, "")) != 0 || !strings.Contains(b.SamplesMeta(), `"ok":false`) {
		t.Fatalf("stale Fly wrote back sample cache after Reset")
	}
	if strings.Contains(b.MeshMeta(), `"ok":true`) {
		t.Fatalf("stale Fly resurrected mesh cache after Reset")
	}
}

// C11: a late malformed SessionNew (same store generation) must not wipe the
// newer valid session created while it was decoding.
func TestV072_C11_LateMalformedSessionNewDoesNotWipeNewerSession(t *testing.T) {
	b := testBridge()
	dir := t.TempDir()
	if o := jsonMap(t, b.StoreOpen(dir)); o["ok"] != true || o["locked"] != true {
		t.Fatalf("StoreOpen failed: %+v", o)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	sessionNewBeforeDecodeHook = func(raw string) {
		if raw == "{bad-malformed-late" {
			close(started)
			<-release
		}
	}
	t.Cleanup(func() { sessionNewBeforeDecodeHook = nil })
	oldDone := make(chan string, 1)
	go func() { oldDone <- b.SessionNew("{bad-malformed-late") }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatalf("baseline: late SessionNew was not intercepted before decode (sequencing missing)")
	}
	newer := jsonMap(t, b.SessionNew(`{}`))
	if newer["ok"] != true {
		close(release)
		t.Fatalf("newer SessionNew failed: %+v", newer)
	}
	close(release)
	oldOut := jsonMap(t, <-oldDone)
	if oldOut["ok"] != false {
		t.Fatalf("late malformed SessionNew must fail: %+v", oldOut)
	}
	b.mu.Lock()
	sess := b.session
	b.mu.Unlock()
	if sess == nil {
		t.Fatalf("late malformed SessionNew wiped the newer valid session")
	}
	act := jsonMap(t, b.SessionAction(`{"type":"open_plane","planeId":"dart"}`))
	if act["ok"] != true {
		t.Fatalf("newer session must remain usable after late malformed init: %+v", act)
	}
}

// C11: a SessionAction decoded after a newer SessionNew must not act on the
// newer session instance in the same store generation.
func TestV072_C11_LateSessionActionDoesNotActOnNewerSession(t *testing.T) {
	b := testBridge()
	dir := t.TempDir()
	if o := jsonMap(t, b.StoreOpen(dir)); o["ok"] != true || o["locked"] != true {
		t.Fatalf("StoreOpen failed: %+v", o)
	}
	if sn := jsonMap(t, b.SessionNew(`{}`)); sn["ok"] != true {
		t.Fatalf("first SessionNew failed: %+v", sn)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	fired := false
	sessionActionBeforeDecodeHook = func(raw string) {
		if raw == `{"type":"open_plane","planeId":"dart"}` && !fired {
			fired = true
			close(started)
			<-release
		}
	}
	t.Cleanup(func() { sessionActionBeforeDecodeHook = nil })
	oldDone := make(chan string, 1)
	go func() { oldDone <- b.SessionAction(`{"type":"open_plane","planeId":"dart"}`) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatalf("baseline: SessionAction was not intercepted before decode (session-instance binding missing)")
	}
	newer := jsonMap(t, b.SessionNew(`{}`))
	if newer["ok"] != true {
		close(release)
		t.Fatalf("newer SessionNew failed: %+v", newer)
	}
	close(release)
	oldOut := jsonMap(t, <-oldDone)
	if oldOut["ok"] != false {
		t.Fatalf("late action from older session must be rejected (must not act on newer session): %+v", oldOut)
	}
	if errText, _ := oldOut["error"].(string); !strings.Contains(errText, "会话") {
		t.Fatalf("late action must explain session switch, got %+v", oldOut)
	}
	// Newer session is still alive and bound to the store.
	if alive := jsonMap(t, b.SessionAction(`{"type":"open_plane","planeId":"dart"}`)); alive["ok"] != true {
		t.Fatalf("newer session must stay usable: %+v", alive)
	}
}

// C12: FlightMesh with a valid sample token but no frozen mesh request must
// clear any cached mesh instead of leaving stale geometry readable.
func TestV072_C12_FlightMeshMissingFrozenRequestClearsMesh(t *testing.T) {
	b := testBridge()
	if o := jsonMap(t, b.StoreOpen(t.TempDir())); o["ok"] != true || o["locked"] != true {
		t.Fatalf("StoreOpen failed: %+v", o)
	}
	if sn := jsonMap(t, b.SessionNew(`{}`)); sn["ok"] != true {
		t.Fatalf("SessionNew failed: %+v", sn)
	}
	mesh := jsonMap(t, b.FoldMesh(`{"planeId":"dart","paperId":"a4"}`))
	meshTok, _ := mesh["token"].(string)
	if mesh["ok"] != true || meshTok == "" || len(b.MeshVertices(meshTok)) == 0 {
		t.Fatalf("FoldMesh setup failed: %+v", mesh)
	}
	fly := jsonMap(t, b.Fly(`{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":15}`))
	smeta := jsonMap(t, b.SamplesMeta())
	srev, _ := smeta["revision"].(string)
	if fly["ok"] != true || srev == "" {
		t.Fatalf("Fly setup failed: %+v meta=%+v", fly, smeta)
	}
	// Fly directly (not via SessionAction) leaves sessionFlightMeshReq nil while
	// samplesToken is valid; the mesh from the identical geometry is still cached.
	b.mu.Lock()
	meshStillCached := b.meshSet
	b.mu.Unlock()
	if !meshStillCached {
		t.Skip("Fly dropped mesh (geometry digest differs); cannot exercise stale mesh branch")
	}
	fm := jsonMap(t, b.FlightMesh(srev))
	if fm["ok"] != false || !strings.Contains(fm["error"].(string), "缺少冻结几何请求") {
		t.Fatalf("FlightMesh without frozen request must fail: %+v", fm)
	}
	if len(b.MeshVertices(meshTok)) != 0 || !strings.Contains(b.MeshMeta(), `"ok":false`) {
		t.Fatalf("FlightMesh missing-request branch must clear cached mesh: meta=%s", b.MeshMeta())
	}
}
