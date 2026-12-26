package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"foldfly/internal/platform/desktopstore"
)

// v0.7.3 M10.3 bridge residuals from the 004 review reports (red->green in
// docs/FoldFly-v0.7.3-evidence/m10.3-go-red.log / m10.3-go-green.log).

// 004-2 #1: a cached mesh with an empty state digest must not match an empty
// flight geometry digest; Fly drops it instead of presenting stale geometry.
func TestM103_EmptyMeshDigestDoesNotMatchEmptyFlightDigest(t *testing.T) {
	b := testBridge()
	mesh := jsonMap(t, b.FoldMesh(`{"planeId":"dart","paperId":"a4"}`))
	tok, _ := mesh["token"].(string)
	if mesh["ok"] != true || tok == "" || len(b.MeshVertices(tok)) == 0 {
		t.Fatalf("FoldMesh setup failed: %+v", mesh)
	}
	b.mu.Lock()
	b.meshStateDigest = "" // simulate a cached mesh with missing geometry identity
	b.mu.Unlock()
	fly := jsonMap(t, b.Fly(`{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":15}`))
	if fly["ok"] != true {
		t.Fatalf("Fly failed: %+v", fly)
	}
	if len(b.MeshVertices(tok)) != 0 || strings.Contains(b.MeshMeta(), `"ok":true`) {
		t.Fatalf("mesh with empty digest survived Fly with empty geometry digest")
	}
	b.mu.Lock()
	stillSet := b.meshSet
	b.mu.Unlock()
	if stillSet {
		t.Fatalf("meshSet still true after Fly dropped the unidentifiable mesh")
	}
}

// 004-3 P1: StoreSave must refuse to write after a failed Load (read-only).
func TestM103_StoreSaveAfterFailedLoadRefused(t *testing.T) {
	// A symlink main path is an unsafe path: Load fails AND the store latches
	// read-only, so a direct StoreSave must fail closed without touching the
	// link target or creating a backup.
	b := testBridge()
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "secret.json")
	if err := os.WriteFile(target, []byte(`{"schema":1,"savedAt":"t","entries":{"k":"secret"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	mainPath := filepath.Join(dir, desktopstore.SaveName)
	if err := os.Symlink(target, mainPath); err != nil {
		t.Fatal(err)
	}
	o := jsonMap(t, b.StoreOpen(dir))
	if o["ok"] != false || o["unsafe_path"] != true || o["read_only"] != true {
		t.Fatalf("symlink main must open as unsafe read-only failure: %+v", o)
	}
	status := jsonMap(t, b.StoreStatus())
	if status["read_only"] != true {
		t.Fatalf("failed-load store must report read_only: %+v", status)
	}
	r := jsonMap(t, b.StoreSave(`{"x":"1"}`))
	if r["ok"] != false || r["published"] != false || r["error"] == "" {
		t.Fatalf("StoreSave after read-only failed Load must be refused: %+v", r)
	}
	if errText, _ := r["error"].(string); !strings.Contains(errText, "符号链接") {
		t.Fatalf("refusal should name the unsafe path: %+v", r)
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"schema":1,"savedAt":"t","entries":{"k":"secret"}}` {
		t.Fatalf("refused direct save modified symlink target: %q", raw)
	}
	if fi, err := os.Lstat(mainPath); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("symlink main was replaced: %v %v", fi, err)
	}
	if _, err := os.Stat(filepath.Join(dir, desktopstore.BackupName)); !os.IsNotExist(err) {
		t.Fatalf("refused direct save created a backup: %v", err)
	}
}

// 004-4 P1: a late malformed SessionAction from an older session must not
// claim invalidated=true (it invalidated nothing) and must leave the newer
// session's caches intact.
func TestM103_StaleMalformedSessionActionDoesNotClaimInvalidated(t *testing.T) {
	b := testBridge()
	if o := jsonMap(t, b.StoreOpen(t.TempDir())); o["ok"] != true || o["locked"] != true {
		t.Fatalf("StoreOpen failed: %+v", o)
	}
	if sn := jsonMap(t, b.SessionNew(`{}`)); sn["ok"] != true {
		t.Fatalf("first SessionNew failed: %+v", sn)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	sessionActionBeforeDecodeHook = func(raw string) {
		if raw == "{" {
			close(started)
			<-release
		}
	}
	t.Cleanup(func() { sessionActionBeforeDecodeHook = nil })
	oldDone := make(chan string, 1)
	go func() { oldDone <- b.SessionAction("{") }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("hook did not intercept malformed SessionAction")
	}
	if newer := jsonMap(t, b.SessionNew(`{}`)); newer["ok"] != true {
		close(release)
		t.Fatalf("newer SessionNew failed: %+v", newer)
	}
	close(release)
	oldOut := jsonMap(t, <-oldDone)
	if oldOut["ok"] != false {
		t.Fatalf("late malformed action must fail: %+v", oldOut)
	}
	if inv, ok := oldOut["invalidated"].(bool); ok && inv {
		t.Fatalf("late malformed action from an old session claimed invalidated=true: %+v", oldOut)
	}
	if msg, _ := oldOut["error"].(string); !strings.Contains(msg, "旧会话") {
		t.Fatalf("late malformed action must explain the stale session: %+v", oldOut)
	}
	// Newer session is still usable after the stale malformed call.
	if alive := jsonMap(t, b.SessionAction(`{"type":"open_plane","planeId":"dart"}`)); alive["ok"] != true {
		t.Fatalf("newer session damaged by stale malformed action: %+v", alive)
	}
}

// 004-1 #4: the jsonString fallback must itself emit strict JSON.
func TestM103_JSONStringFallbackStrictJSON(t *testing.T) {
	raw := jsonString(map[string]any{"ok": false, "bad": func() {}})
	var parsed map[string]any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatalf("jsonString fallback is not strict JSON: %v raw=%q", err, raw)
	}
	if parsed["ok"] != false {
		t.Fatalf("fallback must carry ok=false: %q", raw)
	}
	if msg, _ := parsed["error"].(string); !strings.Contains(msg, "json encode") {
		t.Fatalf("fallback must describe the encode failure: %q", raw)
	}
}

// 004-5 #1/#2: legacy probe setters never store NaN/Inf or negative counts.
func TestM103_LegacySettersRejectNonFiniteAndNegative(t *testing.T) {
	b := testBridge()
	b.SetLaunch(math.NaN(), math.Inf(1), math.Inf(-1), 3.5, math.NaN(), 0.2, math.Inf(1), -0.3, "m", "d")
	exact := jsonMap(t, b.GetLaunchExact())
	if exact["ok"] != true {
		t.Fatalf("GetLaunchExact failed after non-finite SetLaunch: %+v", exact)
	}
	launch, _ := exact["launch"].(map[string]any)
	want := map[string]float64{"angleDeg": 0, "speedMps": 0, "windMps": 0, "crossMps": 3.5}
	for k, w := range want {
		if got, _ := launch[k].(float64); got != w {
			t.Fatalf("launch %s=%v want %v (raw=%+v)", k, launch[k], w, launch)
		}
	}
	trim, _ := launch["trimRaw"].([]any)
	if len(trim) != 4 {
		t.Fatalf("trimRaw shape unexpected: %+v", launch["trimRaw"])
	}
	for i, w := range []float64{0, 0.2, 0, -0.3} {
		if got, _ := trim[i].(float64); got != w {
			t.Fatalf("trimRaw[%d]=%v want %v", i, trim[i], w)
		}
	}
	// GetLaunch allocates a Godot builtin, so the unit test asserts the
	// backing snapshot fields directly (bridge_contract covers the packed HUD).
	b.mu.Lock()
	snap := b.launch
	b.mu.Unlock()
	for i, v := range []float64{snap.AngleDeg, snap.SpeedMps, snap.WindMps, snap.CrossMps, snap.TrimRaw[0], snap.TrimRaw[1], snap.TrimRaw[2], snap.TrimRaw[3]} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			t.Fatalf("launch snapshot[%d] non-finite: %v", i, v)
		}
	}
	b.SetMeshSummary("s3|lay1|face2|v7", -5, -2)
	b.mu.Lock()
	faces, verts := b.legacyMeshFaces, b.legacyMeshVerts
	b.mu.Unlock()
	if faces != 0 || verts != 0 {
		t.Fatalf("negative legacy mesh counts not clamped: faces=%d verts=%d", faces, verts)
	}
	b.SetSampleCount(-3)
	if got := b.GetSampleCount(); got != 0 {
		t.Fatalf("negative legacy sample count not clamped: %d", got)
	}
}
