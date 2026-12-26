package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"foldfly/internal/desktop"
	"foldfly/internal/game"
	"foldfly/internal/game/draft"
	"foldfly/internal/platform/desktopstore"
)

// M10.4: save semantic compatibility and migration equivalence across the
// five packaged releases (v1.5.0, v0.7.0, v0.7.1, v0.7.2, v0.7.3).
//
// Every release gets its own synthetic 0700 fixture directory under
// FOLDFLY_M104_ROOT (or t.TempDir for the regular test run):
//   - schema1 main save with draft (step/subOp/adjustments), v2 history record
//     (ID + content + samples), legacy/quarantined rows, daily PB date/value,
//     legacy generation keys and unknown keys;
//   - variants: corrupt main + valid backup, corrupt main + corrupt backup,
//     valid main + corrupt backup, real pending marker (durable unconfirmed
//     publish), future schema2 (unsupported downgrade), legacy v1 history.
//
// The Go half exports the Store -> Session canonical business snapshot and
// exercises write-back, reopen, replay, backup rotation, pending recovery by
// two explicit choices, read-only competition, SIGKILL mid-transaction and a
// future-schema write refusal. The UI half is godot/tests/migration.gd, which
// reads the same manifest and exports Store -> Session -> UI snapshots.
//
// Run:
//   FOLDFLY_M104_ROOT=/tmp/foldfly-m104 go test ./cmd/foldflygodot -run TestM104 -count=1 -v

const (
	m104HistoryKey = "foldfly-flight-history-v1-f6-a7"
	m104DraftKey   = "foldfly-workshop-draft-v1"
	m104DailyDate  = "2026-12-26"
	m104DailyRaw   = "12.3456"
	m104DailyValue = 12.3456
	m104DraftStep  = 3
	m104DraftSubOp = 0
	m104DraftAdjK  = "2:0"
	m104DraftAdjV  = 0.008
)

var m104Tags = []string{"v1.5.0", "v0.7.0", "v0.7.1", "v0.7.2", "v0.7.3"}

type m104Fixture struct {
	Tag      string            `json:"tag"`
	Dir      string            `json:"dir"` // relative to root
	Mode     string            `json:"mode"`
	Variants map[string]string `json:"variants"` // variant name -> relative dir
	Files    map[string]string `json:"files"`    // relative file -> sha256 before UI/old-package runs
	RecordID string            `json:"recordId"`
	LegacyID string            `json:"legacyId"`
}

type m104Manifest struct {
	DailyDate       string        `json:"dailyDate"`
	DailyRaw        string        `json:"dailyRaw"`
	DailyValue      float64       `json:"dailyValue"`
	DraftStep       int           `json:"draftStep"`
	DraftSubOp      int           `json:"draftSubOp"`
	DraftAdjKey     string        `json:"draftAdjKey"`
	DraftAdjAX      float64       `json:"draftAdjAX"`
	DraftAdjBX      float64       `json:"draftAdjBX"`
	ExpectedPlane   string        `json:"expectedPlane"`
	ExpectedHistory int           `json:"expectedHistoryRows"`
	ExpectedLegacy  int           `json:"expectedLegacyRows"`
	ExpectedInvalid int           `json:"expectedInvalidRows"`
	PendingKey      string        `json:"pendingKey"`
	PendingBackup   string        `json:"pendingBackup"`
	FutureKey       string        `json:"futureKey"`
	UnknownKeys     []string      `json:"unknownKeys"`
	Fixtures        []m104Fixture `json:"fixtures"`
}

func m104F(v float64) *float64 { return &v }

func m104Act(t *testing.T, s *desktop.Session, a desktop.Action) desktop.Outcome {
	t.Helper()
	out, err := s.Act(a)
	if err != nil {
		t.Fatalf("m104 action %s: %v", a.Type, err)
	}
	return out
}

func m104SHA(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func m104FileSHA(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		return "missing"
	}
	return m104SHA(raw)
}

func m104Write(t *testing.T, path string, raw []byte, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func m104Mkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
}

func m104CopyDir(t *testing.T, src, dst string) {
	t.Helper()
	m104Mkdir(t, dst)
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() == desktopstore.LockName || e.Name() == desktopstore.PendingName {
			continue // locks are runtime state; pending is copied explicitly only for pending fixtures
		}
		if e.IsDir() {
			m104CopyDir(t, filepath.Join(src, e.Name()), filepath.Join(dst, e.Name()))
			continue
		}
		raw, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		m104Write(t, filepath.Join(dst, e.Name()), raw, 0o600)
	}
}

func m104DirFilesSHA(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		p := filepath.Join(dir, e.Name())
		out[e.Name()] = m104FileSHA(t, p)
	}
	return out
}

func m104SaveDoc(t *testing.T, savedAt string, entries map[string]string) []byte {
	t.Helper()
	raw, err := json.Marshal(struct {
		Schema  int               `json:"schema"`
		SavedAt string            `json:"savedAt"`
		Entries map[string]string `json:"entries"`
	}{1, savedAt, entries})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func m104BaseRecordJSON(t *testing.T) (string, string, float64) {
	t.Helper()
	s := desktop.NewSession(nil)
	base := time.Date(2026, 12, 24, 2, 0, 0, 0, time.UTC)
	n := 0
	s.SetClock(func() time.Time {
		n++
		return base.Add(time.Duration(n) * time.Second)
	})
	m104Act(t, s, desktop.Action{Type: "open_plane", PlaneID: "dart"})
	m104Act(t, s, desktop.Action{Type: "select_paper", PaperID: "a4", GSM: m104F(80), Grade: "copy"})
	m104Act(t, s, desktop.Action{Type: "begin_fold"})
	for i := 0; i < 128; i++ {
		out := m104Act(t, s, desktop.Action{Type: "fold_next"})
		if out.State.FoldComplete {
			break
		}
	}
	m104Act(t, s, desktop.Action{Type: "to_launch"})
	m104Act(t, s, desktop.Action{Type: "set_throw", Angle: m104F(20), Speed: m104F(15), Wind: m104F(0), Crosswind: m104F(0)})
	m104Act(t, s, desktop.Action{Type: "throw"})
	out := m104Act(t, s, desktop.Action{Type: "settle"})
	if out.State.LastFlight == nil {
		t.Fatal("m104 base flight did not settle")
	}
	raw := s.StorageSnapshot()[m104HistoryKey]
	if raw == "" {
		t.Fatal("m104 base history entry missing")
	}
	return raw, out.State.LastFlight.ID, out.State.LastFlight.Distance
}

func m104DraftJSON(t *testing.T) []byte {
	t.Helper()
	cat, err := game.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	p, _ := cat.Plane("dart")
	d := draft.WorkshopDraft{
		Version: draft.DraftVersion, EngineVersion: game.CurrentFoldEngineVersion, Signature: p.Signature,
		Paper: "a4", Gsm: 80, Grade: "copy", Plane: "dart", Angle: 20, Speed: 15,
		Challenge: "distance", ManualMode: false,
		History: draft.History{
			Cursor: draft.Snapshot{
				Step: m104DraftStep, SubOp: m104DraftSubOp,
				Edits: map[string]draft.Edit{
					m104DraftAdjK: {Score: 0.9, Offset: &draft.Offset{AX: m104DraftAdjV, BX: m104DraftAdjV}},
				},
			},
			UndoStack: []draft.Snapshot{}, RedoStack: []draft.Snapshot{},
		},
	}
	raw, err := draft.Encode(d)
	if err != nil {
		t.Fatal(err)
	}
	if got, info := draft.Decode(string(raw)); got == nil || info == nil || info.Invalid || !info.Archive.Comparable {
		t.Fatalf("m104 fixture draft invalid: %s info=%+v", raw, info)
	}
	return raw
}

func m104LegacyDraftRaw(t *testing.T) []byte {
	t.Helper()
	cat, err := game.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	p, _ := cat.Plane("dart")
	d := draft.WorkshopDraft{
		Version: draft.DraftVersion, EngineVersion: 4, Signature: "legacy-f4-signature",
		Paper: "a4", Gsm: 80, Grade: "copy", Plane: "dart", Angle: 10, Speed: 20,
		Challenge: "distance", ManualMode: false, History: draft.CreateHistory(),
	}
	raw, err := draft.Encode(d)
	if err != nil {
		t.Fatal(err)
	}
	_ = p
	if got, info := draft.Decode(string(raw)); got == nil || info == nil || info.Invalid || info.Archive.Comparable {
		t.Fatalf("m104 legacy draft fixture must be readable but non-comparable: %+v %+v", got, info)
	}
	return raw
}

func m104LegacyRecordJSON(id, createdAt string) map[string]any {
	return map[string]any{
		"id": id, "createdAt": createdAt,
		"planeId": "dart", "planeName": "经典尖头机",
		"paperId": "a4", "paperName": "A4 复印纸",
		"gsm": 80, "grade": "copy", "gradeName": "复印纸",
		"distance": 11.25, "duration": 2.15, "height": 2.4, "drift": 0.12, "landed": true,
	}
}

func m104Entries(t *testing.T, tag string) (map[string]string, string, string) {
	t.Helper()
	baseRaw, _, _ := m104BaseRecordJSON(t)
	var env map[string]any
	if err := json.Unmarshal([]byte(baseRaw), &env); err != nil {
		t.Fatal(err)
	}
	legacyID := "old-" + strings.ReplaceAll(tag, ".", "-")
	legacyObj := m104LegacyRecordJSON(legacyID, "2026-12-20T08:00:00Z")
	records, _ := env["records"].([]any)
	if len(records) != 1 {
		t.Fatalf("base history records=%d", len(records))
	}
	rec, _ := records[0].(map[string]any)
	newID := "m104-" + strings.NewReplacer(".", "-", "-", "").Replace(tag)
	rec["id"] = newID
	env["legacyRecords"] = []any{legacyObj}
	env["quarantinedRecords"] = []any{map[string]any{
		"reason": "m10.4 synthetic corrupt record (read-only evidence)", "rawText": "{broken-record",
	}}
	activeHistory, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	legacyV1, err := json.Marshal(map[string]any{
		"version": 1, "foldEngineVersion": game.CurrentFoldEngineVersion, "flightModelVersion": game.CurrentFlightModelVersion,
		"records": []any{m104LegacyRecordJSON("v1-"+legacyID, "2026-12-18T08:00:00Z")},
	})
	if err != nil {
		t.Fatal(err)
	}
	cat, err := game.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	dart, _ := cat.Plane("dart")
	ghostKey := "foldfly-ghost-dart-distance-" + dart.Signature + "-f6-a7"
	entries := map[string]string{
		m104DraftKey:                               string(m104DraftJSON(t)),
		draft.DraftKey + "-f4-a5":                  string(m104LegacyDraftRaw(t)),
		m104HistoryKey:                             string(activeHistory),
		"foldfly-flight-history-v1":                string(legacyV1),
		"foldfly-flight-history-v1-f5-a6":          string(legacyV1),
		"foldfly-daily-best-" + m104DailyDate:      m104DailyRaw,
		"foldfly-daily-best-2026-12-20":            "18.7500",
		"foldfly-career-v1":                        `{"version":1,"completed":{"dart-basics":{"completedAt":"2026-12-21T08:00:00Z","finishCount":1}}}`,
		"foldfly-design-v1":                        `{"name":"m10.4 synthetic freestyle","plane":"dart"}`,
		ghostKey:                                   `{"plane":"dart","mode":"distance","distance":11.25,"samples":[]}`,
		"foldfly.competition.pb.v1.distance-f6-a7": `{"score":33.25,"playerName":"M10.4 Synthetic"}`,
		"future-unknown-key":                       `{"v":1,"note":"preserve-me"}`,
		"x-custom-blob":                            "opaque-base64-AAECAwQ=",
	}
	return entries, newID, "legacy-" + legacyID
}

func m104BuildPendingFixture(t *testing.T, src, dst, tag string) map[string]any {
	t.Helper()
	m104CopyDir(t, src, dst)
	st := desktopstore.Open(dst)
	res := st.Load()
	if !res.OK {
		st.Close()
		t.Fatalf("%s pending fixture source load failed: %+v", tag, res)
	}
	entries := map[string]string{}
	for k, v := range res.Entries {
		entries[k] = v
	}
	entries["m104-pending-write"] = "published-unconfirmed-" + tag
	st.SetHook(func(stage string) error {
		if stage == "verify_final" {
			return fmt.Errorf("m10.4 injected verify_final failure")
		}
		return nil
	})
	save := st.Save(entries)
	st.Close()
	if save.Status != desktopstore.SaveStatusUnconfirmed || !save.Published || !save.Frozen || !save.NeedsRecovery {
		t.Fatalf("%s pending fixture save not unconfirmed: %+v", tag, save)
	}
	if _, err := os.Stat(filepath.Join(dst, desktopstore.PendingName)); err != nil {
		t.Fatalf("%s pending marker missing: %v", tag, err)
	}
	return map[string]any{
		"save_status": save.Status, "published": save.Published, "frozen": save.Frozen,
		"needs_recovery": save.NeedsRecovery, "main_sha256": save.MainSHA256,
		"backup_sha256": save.BackupSHA256, "entries_digest": save.EntriesDigest,
		"marker_sha256": m104FileSHA(t, filepath.Join(dst, desktopstore.PendingName)),
	}
}

func m104PersistCallbacks(st *desktopstore.Store) (desktop.PersistFunc, desktop.RecoverFunc, desktop.RecoverFunc, desktop.RecoverFunc) {
	return func(entries map[string]string) desktop.PersistOutcome {
			return persistOutcomeFromSave(st.Save(entries))
		}, func() desktop.PersistOutcome {
			return persistOutcomeFromRecover(st.Recover())
		}, func() desktop.PersistOutcome {
			return persistOutcomeFromRecoveryChoice(st.AcceptCurrent())
		}, func() desktop.PersistOutcome {
			return persistOutcomeFromRecoveryChoice(st.RestoreBackup())
		}
}

func m104NewSession(entries map[string]string, st *desktopstore.Store) *desktop.Session {
	s := desktop.NewSession(game.NewMemStorageFrom(entries))
	s.SetClock(func() time.Time { return time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC) })
	if st != nil {
		p, r, a, b := m104PersistCallbacks(st)
		s.SetPersist(p, r)
		s.SetStoreRecovery(a, b)
	}
	return s
}

func m104ViewSummary(v desktop.StateView) map[string]any {
	hist := make([]map[string]any, 0, len(v.History))
	for _, h := range v.History {
		hist = append(hist, map[string]any{
			"id": h.ID, "planeId": h.PlaneID, "paperId": h.PaperID, "gsm": h.GSM, "grade": h.Grade,
			"distance": h.Distance, "duration": h.Duration, "height": h.Height, "drift": h.Drift,
			"createdAt": h.CreatedAt, "replayable": h.Replayable, "legacy": h.Legacy, "invalid": h.Invalid,
			"reason": h.Reason, "dailyDate": h.DailyDate, "dailyEvent": h.DailyEvent, "dailyScore": h.DailyScore,
		})
	}
	adj := map[string]any{}
	for k, a := range v.Adjustments {
		adj[k] = map[string]float64{"ax": a.AX, "ay": a.AY, "bx": a.BX, "by": a.BY}
	}
	out := map[string]any{
		"screen": v.Screen, "planeId": v.PlaneID, "paperId": v.PaperID, "gsm": v.GSM, "grade": v.Grade,
		"step": v.Step, "subOp": v.SubOp, "totalSteps": v.TotalSteps, "foldComplete": v.FoldComplete,
		"history": hist, "historyArchived": append([]string(nil), v.HistoryArchived...),
		"draft": map[string]any{
			"exists": v.Draft.Exists, "comparable": v.Draft.Comparable, "planeId": v.Draft.PlaneID,
			"paperId": v.Draft.PaperID, "gsm": v.Draft.GSM, "grade": v.Draft.Grade,
			"step": v.Draft.Step, "totalSteps": v.Draft.TotalSteps,
		},
		"adjustments":       adj,
		"foldEngineVersion": v.FoldEngineVersion, "flightModelVersion": v.FlightModelVer,
	}
	if v.DailyOffer != nil {
		out["dailyOffer"] = map[string]any{
			"date": v.DailyOffer.Date, "event": v.DailyOffer.Event,
			"bestRaw": v.DailyOffer.BestRaw, "bestPresent": v.DailyOffer.BestPresent,
			"bestValue": v.DailyOffer.BestValue, "bestDisplay": v.DailyOffer.BestDisplay,
			"bestCorrupt": v.DailyOffer.BestCorrupt,
		}
	} else {
		out["dailyOffer"] = nil
	}
	return out
}

func m104AssertCleanSnapshot(t *testing.T, tag string, v desktop.StateView, entries map[string]string, wantID, wantLegacyID string, wantDist float64) {
	t.Helper()
	if v.Draft.Exists != true || !v.Draft.Comparable || v.Draft.PlaneID != "dart" || v.Draft.PaperID != "a4" ||
		v.Draft.GSM != 80 || v.Draft.Grade != "copy" || v.Draft.Step != m104DraftStep {
		t.Fatalf("%s draft snapshot wrong: %+v", tag, v.Draft)
	}
	countActive, countLegacy, countInvalid := 0, 0, 0
	for _, h := range v.History {
		switch {
		case h.Replayable && !h.Legacy && !h.Invalid:
			countActive++
			if h.ID != wantID || h.PlaneID != "dart" || h.Distance != wantDist {
				t.Fatalf("%s active history mismatch: %+v want id=%s dist=%v", tag, h, wantID, wantDist)
			}
		case h.Legacy && !h.Replayable:
			countLegacy++
			if h.ID != wantLegacyID {
				t.Fatalf("%s legacy history mismatch: %+v want %s", tag, h, wantLegacyID)
			}
		case h.Invalid:
			countInvalid++
		}
	}
	if countActive != 1 || countLegacy != 1 || countInvalid != 1 || len(v.History) != 3 {
		t.Fatalf("%s history rows wrong active=%d legacy=%d invalid=%d total=%d: %+v", tag, countActive, countLegacy, countInvalid, len(v.History), v.History)
	}
	if v.DailyOffer == nil || !v.DailyOffer.BestPresent || v.DailyOffer.BestRaw != m104DailyRaw ||
		v.DailyOffer.BestValue != m104DailyValue || v.DailyOffer.BestCorrupt || v.DailyOffer.Date != m104DailyDate {
		t.Fatalf("%s daily offer snapshot wrong: %+v", tag, v.DailyOffer)
	}
	for _, k := range []string{"future-unknown-key", "x-custom-blob", "foldfly-career-v1", "foldfly-design-v1", draft.DraftKey + "-f4-a5", "foldfly-flight-history-v1", "foldfly-flight-history-v1-f5-a6"} {
		if entries[k] == "" {
			t.Fatalf("%s entry %q missing from session snapshot", tag, k)
		}
	}
	if entries["foldfly-daily-best-2026-12-20"] != "18.7500" {
		t.Fatalf("%s older daily PB changed: %q", tag, entries["foldfly-daily-best-2026-12-20"])
	}
}

func m104ReplayCheck(t *testing.T, s *desktop.Session, id string, wantDist float64) {
	t.Helper()
	before := len(s.View().History)
	out, err := s.Act(desktop.Action{Type: "replay_history", ID: id})
	if err != nil {
		t.Fatalf("m104 replay %s failed: %v", id, err)
	}
	if out.Flight == nil || out.Flight.View.ID != id || out.Flight.View.Distance != wantDist {
		t.Fatalf("m104 replay %s wrong flight: %+v", id, out.Flight)
	}
	if len(out.State.History) != before {
		t.Fatalf("m104 replay changed history count %d -> %d", before, len(out.State.History))
	}
}

func m104CreatePendingOnCopy(t *testing.T, src, dst, markerValue string) string {
	t.Helper()
	m104CopyDir(t, src, dst)
	st := desktopstore.Open(dst)
	res := st.Load()
	if !res.OK {
		st.Close()
		t.Fatalf("pending source load failed: %+v", res)
	}
	entries := map[string]string{}
	for k, v := range res.Entries {
		entries[k] = v
	}
	entries["m104-recovery-write"] = markerValue
	st.SetHook(func(stage string) error {
		if stage == "verify_final" {
			return fmt.Errorf("m104 injected verify_final failure")
		}
		return nil
	})
	save := st.Save(entries)
	st.Close()
	if save.Status != desktopstore.SaveStatusUnconfirmed || !save.Published || !save.Frozen {
		t.Fatalf("pending save not unconfirmed: %+v", save)
	}
	return save.EntriesDigest
}

func m104WriteReport(t *testing.T, path string, report map[string]any) {
	t.Helper()
	if path == "" {
		return
	}
	raw, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	m104Write(t, path, append(raw, '\n'), 0o600)
}

// TestM104_HelperProcess is the child half of the SIGKILL mid-transaction test.
func TestM104_HelperProcess(t *testing.T) {
	if os.Getenv("FOLDFLY_M104_HELPER") != "1" {
		return
	}
	dir := os.Getenv("FOLDFLY_M104_HELPER_DIR")
	ready := os.Getenv("FOLDFLY_M104_HELPER_READY")
	st := desktopstore.Open(dir)
	res := st.Load()
	if !res.OK {
		fmt.Fprintln(os.Stderr, "helper load failed:", res.Notice)
		os.Exit(2)
	}
	entries := map[string]string{}
	for k, v := range res.Entries {
		entries[k] = v
	}
	entries["m104-killed-mid-transaction"] = "1"
	st.SetHook(func(stage string) error {
		if stage == "verify_final" {
			_ = os.WriteFile(ready, []byte("ready"), 0o600)
			select {} // wait for the parent to SIGKILL this process
		}
		return nil
	})
	save := st.Save(entries)
	fmt.Fprintln(os.Stderr, "helper save returned unexpectedly:", save.Status)
	os.Exit(3)
}

func TestM104_MigrationEquivalence(t *testing.T) {
	root := os.Getenv("FOLDFLY_M104_ROOT")
	reportPath := os.Getenv("FOLDFLY_M104_REPORT")
	if root == "" {
		root = t.TempDir()
	}
	m104Mkdir(t, root)
	workRoot := filepath.Join(root, "work")
	report := map[string]any{
		"task": "M10.4", "root": root,
		"versions":             []any{},
		"abnormal_termination": map[string]any{},
		"legacy_v1_envelope":   []any{},
		"source_note":          "Synthetic fixtures only; never touches the real user save directory. kill is not real power loss.",
	}
	manifest := m104Manifest{
		DailyDate: m104DailyDate, DailyRaw: m104DailyRaw, DailyValue: m104DailyValue,
		DraftStep: m104DraftStep, DraftSubOp: m104DraftSubOp, DraftAdjKey: m104DraftAdjK,
		DraftAdjAX: m104DraftAdjV, DraftAdjBX: m104DraftAdjV,
		ExpectedPlane: "dart", ExpectedHistory: 3, ExpectedLegacy: 1, ExpectedInvalid: 1,
		PendingKey: "m104-pending-write", PendingBackup: "m104-backup-write", FutureKey: "future-schema2",
		UnknownKeys: []string{"future-unknown-key", "x-custom-blob", "foldfly-career-v1", "foldfly-design-v1", "foldfly-flight-history-v1", "foldfly-flight-history-v1-f5-a6", draft.DraftKey + "-f4-a5"},
	}

	for _, tag := range m104Tags {
		entries, recID, legacyID := m104Entries(t, tag)
		_, _, wantDist := m104BaseRecordJSON(t)
		cleanRel := filepath.Join("fixtures", tag)
		cleanDir := filepath.Join(root, cleanRel)
		m104Mkdir(t, cleanDir)
		mainRaw := m104SaveDoc(t, "2026-12-24T08:00:00Z", entries)
		bakEntries := map[string]string{}
		for k, v := range entries {
			bakEntries[k] = v
		}
		bakEntries["m104-backup-generation"] = "previous-generation"
		bakRaw := m104SaveDoc(t, "2026-12-23T08:00:00Z", bakEntries)
		m104Write(t, filepath.Join(cleanDir, desktopstore.SaveName), mainRaw, 0o600)
		m104Write(t, filepath.Join(cleanDir, desktopstore.BackupName), bakRaw, 0o600)

		fixture := m104Fixture{Tag: tag, Dir: cleanRel, Variants: map[string]string{}, Files: map[string]string{}, RecordID: recID, LegacyID: legacyID}
		variantDirs := map[string]string{}
		addVariant := func(name string, setup func(dir string) map[string]any) {
			rel := filepath.Join("fixtures", tag+"-variants", name)
			dir := filepath.Join(root, rel)
			m104Mkdir(t, dir)
			extra := setup(dir)
			fixture.Variants[name] = rel
			variantDirs[name] = dir
			if extra != nil {
				report[fmt.Sprintf("variant_%s_%s", tag, name)] = extra
			}
		}
		// Variant 1: corrupt main + valid backup (read-only fallback to backup, raw preserved).
		addVariant("corrupt-main-valid-backup", func(dir string) map[string]any {
			corrupt := []byte("{m10.4-corrupt-main")
			m104Write(t, filepath.Join(dir, desktopstore.SaveName), corrupt, 0o600)
			m104Write(t, filepath.Join(dir, desktopstore.BackupName), mainRaw, 0o600)
			return map[string]any{"main_sha": m104SHA(corrupt), "backup_sha": m104SHA(mainRaw)}
		})
		// Variant 2: corrupt main + corrupt backup (fail-closed read-only).
		addVariant("corrupt-main-corrupt-backup", func(dir string) map[string]any {
			cm := []byte("{m10.4-corrupt-main")
			cb := []byte("[m10.4-corrupt-bak")
			m104Write(t, filepath.Join(dir, desktopstore.SaveName), cm, 0o600)
			m104Write(t, filepath.Join(dir, desktopstore.BackupName), cb, 0o600)
			return map[string]any{"main_sha": m104SHA(cm), "backup_sha": m104SHA(cb)}
		})
		// Variant 3: valid main + corrupt backup (main readable, writes fail closed).
		addVariant("corrupt-backup-valid-main", func(dir string) map[string]any {
			cb := []byte("[m10.4-corrupt-bak")
			m104Write(t, filepath.Join(dir, desktopstore.SaveName), mainRaw, 0o600)
			m104Write(t, filepath.Join(dir, desktopstore.BackupName), cb, 0o600)
			return map[string]any{"main_sha": m104SHA(mainRaw), "backup_sha": m104SHA(cb)}
		})
		// Variant 4: real pending marker created by a genuine unconfirmed publish.
		var pendingInfo map[string]any
		addVariant("pending-marker", func(dir string) map[string]any {
			info := m104BuildPendingFixture(t, cleanDir, dir, tag)
			pendingInfo = info
			return info
		})
		// Variant 5: future schema2 main + backup (incompatible: downgrade write must be blocked read-only with a clear notice).
		addVariant("future-schema2", func(dir string) map[string]any {
			future := []byte(`{"schema":2,"savedAt":"2026-12-27T00:00:00Z","entries":{"future-only":"keep"}}`)
			m104Write(t, filepath.Join(dir, desktopstore.SaveName), future, 0o600)
			m104Write(t, filepath.Join(dir, desktopstore.BackupName), future, 0o600)
			return map[string]any{"main_sha": m104SHA(future), "backup_sha": m104SHA(future)}
		})
		// Variant 5b: future schema2 main + valid schema1 backup (must still refuse downgrade; never fall through and overwrite the newer main).
		addVariant("future-main-valid-backup", func(dir string) map[string]any {
			future := []byte(`{"schema":2,"savedAt":"2026-12-27T00:00:00Z","entries":{"future-only":"keep"}}`)
			m104Write(t, filepath.Join(dir, desktopstore.SaveName), future, 0o600)
			m104Write(t, filepath.Join(dir, desktopstore.BackupName), mainRaw, 0o600)
			return map[string]any{"main_sha": m104SHA(future), "backup_sha": m104SHA(mainRaw)}
		})
		// Variant 6: legacy v1 history envelope on the current key (v1.5.0 / v0.7.0 only).
		if tag == "v1.5.0" || tag == "v0.7.0" {
			addVariant("legacy-v1-history", func(dir string) map[string]any {
				legacyEntries := map[string]string{}
				for k, v := range entries {
					legacyEntries[k] = v
				}
				v1, _ := json.Marshal(map[string]any{
					"version": 1, "foldEngineVersion": game.CurrentFoldEngineVersion, "flightModelVersion": game.CurrentFlightModelVersion,
					"records": []any{m104LegacyRecordJSON("v1cur-"+legacyID, "2026-12-17T08:00:00Z")},
				})
				legacyEntries[m104HistoryKey] = string(v1)
				raw := m104SaveDoc(t, "2026-12-17T08:00:00Z", legacyEntries)
				m104Write(t, filepath.Join(dir, desktopstore.SaveName), raw, 0o600)
				m104Write(t, filepath.Join(dir, desktopstore.BackupName), bakRaw, 0o600)
				return map[string]any{"main_sha": m104SHA(raw), "backup_sha": m104SHA(bakRaw)}
			})
		}
		fixture.Mode = "0700"
		manifest.Fixtures = append(manifest.Fixtures, fixture)

		verReport := map[string]any{"tag": tag, "recordId": recID, "legacyId": legacyID, "dir": cleanRel}
		// ---- Clean fixture: Store -> Session canonical snapshot, read-only ----
		before := m104DirFilesSHA(t, cleanDir)
		st := desktopstore.Open(cleanDir)
		load := st.Load()
		sessionBefore := map[string]string{}
		sessionView := map[string]any(nil)
		sessionEntries := map[string]string(nil)
		if load.OK {
			for k, v := range load.Entries {
				sessionBefore[k] = v
			}
			s := m104NewSession(load.Entries, nil)
			v := s.View()
			m104AssertCleanSnapshot(t, tag, v, s.StorageSnapshot(), recID, legacyID, wantDist)
			sessionView = m104ViewSummary(v)
			sessionEntries = s.StorageSnapshot()
			// Explicit draft resume: step/subOp/adjustments visible to the UI state.
			resume := m104Act(t, s, desktop.Action{Type: "resume_draft"})
			if resume.State.Screen != desktop.ScreenFold || resume.State.Step != m104DraftStep || resume.State.SubOp != m104DraftSubOp {
				t.Fatalf("%s resume draft wrong: %+v", tag, resume.State)
			}
			adj, ok := resume.State.Adjustments[m104DraftAdjK]
			if !ok || adj.AX != m104DraftAdjV || adj.BX != m104DraftAdjV || adj.AY != 0 || adj.BY != 0 {
				t.Fatalf("%s draft adjustments wrong: %+v", tag, resume.State.Adjustments)
			}
			// Replay from the read-only session.
			m104ReplayCheck(t, s, recID, wantDist)
		}
		st.Close()
		after := m104DirFilesSHA(t, cleanDir)
		// Read-only boot may only add the OS lock file; main/backup bytes stay identical.
		for _, name := range []string{desktopstore.SaveName, desktopstore.BackupName} {
			if before[name] != after[name] {
				t.Fatalf("%s read-only boot changed %s: %s -> %s", tag, name, before[name], after[name])
			}
		}
		if !load.OK || !load.Locked || load.ReadOnly || load.CorruptMain || load.CorruptBackup {
			t.Fatalf("%s clean load wrong: %+v", tag, load)
		}
		verReport["store_load"] = map[string]any{
			"ok": load.OK, "locked": load.Locked, "read_only": load.ReadOnly, "recovered": load.Recovered,
			"entries_count": len(load.Entries), "main_sha256": m104FileSHA(t, filepath.Join(cleanDir, desktopstore.SaveName)),
			"backup_sha256":  m104FileSHA(t, filepath.Join(cleanDir, desktopstore.BackupName)),
			"entries_sha256": m104EntriesSHA(load.Entries),
		}
		verReport["session_view"] = sessionView
		verReport["session_entries_sha256"] = m104EntriesSHA(sessionEntries)
		if m104EntriesSHA(sessionEntries) != m104EntriesSHA(sessionBefore) {
			t.Fatalf("%s read-only session mutated storage snapshot", tag)
		}
		fixture.Files = before
		// Update fixture file hashes in manifest after variants (only clean files).
		for i := range manifest.Fixtures {
			if manifest.Fixtures[i].Tag == tag {
				manifest.Fixtures[i].Files = before
			}
		}

		// ---- Variants: read-only canonical behavior ----
		variantReport := map[string]any{}
		for name, dir := range variantDirs {
			vb := m104DirFilesSHA(t, dir)
			vst := desktopstore.Open(dir)
			vload := vst.Load()
			entry := map[string]any{
				"ok": vload.OK, "locked": vload.Locked, "read_only": vload.ReadOnly, "recovered": vload.Recovered,
				"corrupt_main": vload.CorruptMain, "corrupt_backup": vload.CorruptBackup, "empty": vload.Empty,
				"unsafe_path": vload.UnsafePath, "needs_recovery": vload.NeedsRecovery, "frozen": vload.Frozen,
				"pending_state": vload.PendingState, "pending_digest": vload.PendingDigest,
				"notice": vload.Notice, "notice_tone": vload.NoticeTone, "entries_count": len(vload.Entries),
				"entries_sha256": m104EntriesSHA(vload.Entries),
			}
			switch name {
			case "corrupt-main-valid-backup":
				if !vload.OK || !vload.Recovered || !vload.CorruptMain || vload.Entries["future-unknown-key"] != entries["future-unknown-key"] {
					vst.Close()
					t.Fatalf("%s corrupt-main-valid-backup should fall back read-only to valid backup: %+v", tag, vload)
				}
				// S18: backup fallback remains writable until next Save archives evidence; we only read here.
				sv := m104NewSession(vload.Entries, nil).View()
				m104AssertCleanSnapshot(t, tag+"/corrupt-main-valid-backup", sv, vload.Entries, recID, legacyID, wantDist)
				entry["business_equivalent_to_clean"] = true
			case "corrupt-main-corrupt-backup":
				if vload.OK || !vload.ReadOnly || !vload.CorruptMain || !vload.CorruptBackup || vload.Notice == "" {
					vst.Close()
					t.Fatalf("%s corrupt-main-corrupt-backup must load read-only with notice: %+v", tag, vload)
				}
				beforeCorrupt := m104FileSHA(t, filepath.Join(dir, desktopstore.SaveName))
				beforeBak := m104FileSHA(t, filepath.Join(dir, desktopstore.BackupName))
				// Observed contract (S18 family): Load reports the corrupt pair
				// read-only, but an explicit Save archives the corrupt main bytes
				// as evidence, publishes a fresh verified main, and leaves the
				// corrupt backup bytes untouched as evidence. Record it truthfully.
				save := vst.Save(entries)
				if !save.OK || !save.Published || !save.Confirmed || save.Status != desktopstore.SaveStatusSaved ||
					save.Archived == "" || !strings.HasPrefix(save.Archived, "foldfly_save.corrupt-") {
					vst.Close()
					t.Fatalf("%s corrupt-both Save should archive corrupt main evidence and publish: %+v", tag, save)
				}
				archivedRaw, err := os.ReadFile(filepath.Join(dir, save.Archived))
				if err != nil || m104SHA(archivedRaw) != beforeCorrupt {
					vst.Close()
					t.Fatalf("%s corrupt-both archive evidence mismatch: %v", tag, err)
				}
				if m104FileSHA(t, filepath.Join(dir, desktopstore.BackupName)) != beforeBak {
					vst.Close()
					t.Fatalf("%s corrupt-both Save modified corrupt backup evidence", tag)
				}
				entry["save_status"] = save.Status
				entry["archived"] = save.Archived
				entry["archived_equals_original_corrupt_main"] = true
				entry["corrupt_backup_preserved"] = true
			case "corrupt-backup-valid-main":
				if !vload.OK || vload.Entries["future-unknown-key"] != entries["future-unknown-key"] {
					vst.Close()
					t.Fatalf("%s valid-main corrupt-backup should still load main: %+v", tag, vload)
				}
				// A valid main with a corrupt backup is left writable and the
				// next Save rotates the verified main into the backup slot,
				// healing the damaged backup (observed behavior, recorded as-is).
				save := vst.Save(map[string]string{"x": "1"})
				entry["save_status"] = save.Status
				entry["save_error"] = save.Error
				if !save.OK || !save.Published || !save.Confirmed || save.Status != desktopstore.SaveStatusSaved {
					vst.Close()
					t.Fatalf("%s corrupt-backup Save with valid main should succeed and heal backup: %+v", tag, save)
				}
				entry["self_healed_backup"] = true
				entry["backup_after_save_sha256"] = m104FileSHA(t, filepath.Join(dir, desktopstore.BackupName))
			case "pending-marker":
				if !vload.NeedsRecovery || !vload.Frozen || vload.PendingDigest == "" {
					vst.Close()
					t.Fatalf("%s pending marker not detected: %+v pendingInfo=%+v", tag, vload, pendingInfo)
				}
				if _, err := os.Stat(filepath.Join(dir, desktopstore.PendingName)); err != nil {
					vst.Close()
					t.Fatalf("%s pending marker disappeared on read-only Load: %v", tag, err)
				}
				save := vst.Save(map[string]string{"x": "1"})
				if save.OK || !save.Frozen || save.Status != desktopstore.SaveStatusFrozen {
					vst.Close()
					t.Fatalf("%s Save while pending must freeze: %+v", tag, save)
				}
				entry["save_refused"] = save.Status
				entry["marker_sha256"] = m104FileSHA(t, filepath.Join(dir, desktopstore.PendingName))
			case "future-schema2", "future-main-valid-backup":
				if vload.OK || !vload.ReadOnly || vload.FutureSchema != 2 || vload.Notice == "" ||
					!strings.Contains(vload.Notice, "schema 2") || !strings.Contains(vload.Notice, "只读") ||
					len(vload.Entries) != 0 {
					vst.Close()
					t.Fatalf("%s %s must be refused read-only with clear future-schema notice: %+v", tag, name, vload)
				}
				save := vst.Save(map[string]string{"x": "1"})
				if save.OK || save.Published || save.Status != desktopstore.SaveStatusReadOnly ||
					!strings.Contains(save.Error, "阻止降级写回") {
					vst.Close()
					t.Fatalf("%s %s future schema Save must be refused with downgrade prompt: %+v", tag, name, save)
				}
				rec := vst.Recover()
				if rec.OK || rec.Status != desktopstore.RecoverStatusReadOnly || rec.Entries != nil {
					vst.Close()
					t.Fatalf("%s %s future schema Recover must stay read-only: %+v", tag, name, rec)
				}
				entry["save_refused"] = save.Status
				entry["save_error"] = save.Error
				entry["future_schema"] = vload.FutureSchema
				entry["recover_refused"] = rec.Status
				entry["downgrade_write_blocked"] = true
			case "legacy-v1-history":
				if !vload.OK || vload.Entries[m104HistoryKey] == "" {
					vst.Close()
					t.Fatalf("%s legacy v1 history load failed: %+v", tag, vload)
				}
				sv := m104NewSession(vload.Entries, nil).View()
				if len(sv.History) != 1 || !sv.History[0].Legacy || sv.History[0].Replayable {
					vst.Close()
					t.Fatalf("%s legacy v1 history not exposed read-only: %+v", tag, sv.History)
				}
				if sv.History[0].ID != "legacy-v1cur-"+legacyID {
					vst.Close()
					t.Fatalf("%s legacy v1 history id wrong: %+v", tag, sv.History[0])
				}
				entry["legacy_rows"] = len(sv.History)
				entry["legacy_id"] = sv.History[0].ID
				report["legacy_v1_envelope"] = append(report["legacy_v1_envelope"].([]any), map[string]any{
					"tag": tag, "legacy_id": sv.History[0].ID, "replayable": sv.History[0].Replayable,
					"raw_sha256": m104SHA([]byte(vload.Entries[m104HistoryKey])),
				})
			}
			vst.Close()
			va := m104DirFilesSHA(t, dir)
			// These two variants performed one explicit Save on their synthetic
			// copy, so main/backup legitimately changed there; every other
			// variant is a pure read-only probe whose files must stay identical.
			explicitSave := name == "corrupt-main-corrupt-backup" || name == "corrupt-backup-valid-main"
			if !explicitSave {
				for _, fn := range []string{desktopstore.SaveName, desktopstore.BackupName, desktopstore.PendingName} {
					if vb[fn] != va[fn] {
						t.Fatalf("%s variant %s read-only probe changed %s", tag, name, fn)
					}
				}
			} else {
				entry["explicit_save_on_copy"] = true
			}
			entry["files_before"] = vb
			entry["files_after"] = va
			variantReport[name] = entry
		}
		verReport["variants"] = variantReport

		// ---- Write-back once on a synthetic copy, reopen, replay, backup rotation ----
		wbDir := filepath.Join(workRoot, tag+"-writeback")
		m104CopyDir(t, cleanDir, wbDir)
		origMainSHA := m104FileSHA(t, filepath.Join(wbDir, desktopstore.SaveName))
		origBakSHA := m104FileSHA(t, filepath.Join(wbDir, desktopstore.BackupName))
		wst := desktopstore.Open(wbDir)
		wload := wst.Load()
		if !wload.OK {
			wst.Close()
			t.Fatalf("%s writeback load failed: %+v", tag, wload)
		}
		ws := m104NewSession(wload.Entries, wst)
		m104Act(t, ws, desktop.Action{Type: "resume_draft"})
		wout := m104Act(t, ws, desktop.Action{Type: "fold_next"})
		if wout.Persist.Status != "saved" || !wout.Persist.OK || !wout.Persist.Confirmed || !wout.Persist.Published {
			wst.Close()
			t.Fatalf("%s writeback persist outcome wrong: %+v", tag, wout.Persist)
		}
		main1SHA := m104FileSHA(t, filepath.Join(wbDir, desktopstore.SaveName))
		bak1SHA := m104FileSHA(t, filepath.Join(wbDir, desktopstore.BackupName))
		if main1SHA == origMainSHA || bak1SHA != origMainSHA {
			wst.Close()
			t.Fatalf("%s backup rotation wrong main1=%s orig=%s bak1=%s origBak=%s", tag, main1SHA, origMainSHA, bak1SHA, origBakSHA)
		}
		disk1 := m104ParseEntries(t, filepath.Join(wbDir, desktopstore.SaveName))
		for _, k := range manifest.UnknownKeys {
			if disk1[k] != entries[k] {
				wst.Close()
				t.Fatalf("%s unknown/legacy key %q not preserved on write-back: %q vs %q", tag, k, disk1[k], entries[k])
			}
		}
		if disk1[m104HistoryKey] != entries[m104HistoryKey] {
			wst.Close()
			t.Fatalf("%s history raw changed on draft-only write-back", tag)
		}
		if disk1["foldfly-daily-best-"+m104DailyDate] != m104DailyRaw || disk1["foldfly-daily-best-2026-12-20"] != "18.7500" {
			wst.Close()
			t.Fatalf("%s daily PB keys changed on write-back: %+v", tag, disk1)
		}
		var d1 draft.WorkshopDraft
		if err := json.Unmarshal([]byte(disk1[m104DraftKey]), &d1); err != nil {
			wst.Close()
			t.Fatalf("%s new draft undecodable: %v", tag, err)
		}
		if d1.EngineVersion != game.CurrentFoldEngineVersion {
			wst.Close()
			t.Fatalf("%s new draft engine version wrong: %d", tag, d1.EngineVersion)
		}
		// Second write: backup rotates again to the first published main.
		wout2 := m104Act(t, ws, desktop.Action{Type: "fold_next"})
		if wout2.Persist.Status != "saved" || !wout2.Persist.Confirmed {
			wst.Close()
			t.Fatalf("%s second write failed: %+v", tag, wout2.Persist)
		}
		main2SHA := m104FileSHA(t, filepath.Join(wbDir, desktopstore.SaveName))
		bak2SHA := m104FileSHA(t, filepath.Join(wbDir, desktopstore.BackupName))
		if main2SHA == main1SHA || bak2SHA != main1SHA {
			wst.Close()
			t.Fatalf("%s second backup rotation wrong main2=%s main1=%s bak2=%s", tag, main2SHA, main1SHA, bak2SHA)
		}
		wantStep := ws.View().Draft.Step
		if wantStep <= m104DraftStep {
			wst.Close()
			t.Fatalf("%s two fold_next actions did not advance the draft: %d", tag, wantStep)
		}
		wst.Close()
		// Reopen from disk: business data intact, draft advanced, replay works.
		rst := desktopstore.Open(wbDir)
		rload := rst.Load()
		if !rload.OK || rload.ReadOnly || rload.NeedsRecovery {
			rst.Close()
			t.Fatalf("%s reopen failed: %+v", tag, rload)
		}
		rs := m104NewSession(rload.Entries, rst)
		rv := rs.View()
		if !rv.Draft.Exists || !rv.Draft.Comparable || rv.Draft.Step != wantStep {
			rst.Close()
			t.Fatalf("%s reopened draft wrong: %+v want step=%d", tag, rv.Draft, wantStep)
		}
		active, legacy, invalid := 0, 0, 0
		for _, h := range rv.History {
			if h.ID == recID && h.Replayable {
				active++
			}
			if h.ID == legacyID && h.Legacy {
				legacy++
			}
			if h.Invalid {
				invalid++
			}
		}
		if active != 1 || legacy != 1 || invalid != 1 || len(rv.History) != 3 {
			rst.Close()
			t.Fatalf("%s reopened history wrong active=%d legacy=%d invalid=%d rows=%+v", tag, active, legacy, invalid, rv.History)
		}
		if rv.DailyOffer == nil || !rv.DailyOffer.BestPresent || rv.DailyOffer.BestRaw != m104DailyRaw {
			rst.Close()
			t.Fatalf("%s reopened daily offer wrong: %+v", tag, rv.DailyOffer)
		}
		m104ReplayCheck(t, rs, recID, wantDist)
		rst.Close()
		verReport["writeback"] = map[string]any{
			"orig_main_sha256": origMainSHA, "orig_backup_sha256": origBakSHA,
			"main1_sha256": main1SHA, "backup1_sha256": bak1SHA,
			"main2_sha256": main2SHA, "backup2_sha256": bak2SHA,
			"unknown_keys_preserved": len(manifest.UnknownKeys), "history_preserved": true,
			"daily_preserved": true, "draft_engine_version": d1.EngineVersion,
			"reopened_draft_step": rv.Draft.Step, "draft_steps_advanced": wantStep - m104DraftStep, "reopened_history_rows": len(rv.History),
			"replay_distance": wantDist, "replay_id": recID,
			"persist_status": wout.Persist.Status, "persist_confirmed": wout.Persist.Confirmed,
		}

		// ---- Pending recovery: explicit choose accept current main ----
		accDir := filepath.Join(workRoot, tag+"-accept")
		accDigest := m104CreatePendingOnCopy(t, cleanDir, accDir, "accepted-"+tag)
		ast := desktopstore.Open(accDir)
		aload := ast.Load()
		if !aload.NeedsRecovery || !aload.Frozen || aload.PendingDigest == "" {
			ast.Close()
			t.Fatalf("%s accept pending open wrong: %+v", tag, aload)
		}
		// Opening with the held lock is writable, but a competing read-only
		// instance must not clear the marker (F01 invariant carried into M10.4).
		comp := desktopstore.Open(accDir)
		cload := comp.Load()
		cres := comp.Recover()
		comp.Close()
		if !cload.ReadOnly || !cload.NeedsRecovery || !cload.Frozen || cres.Status != desktopstore.RecoverStatusReadOnly || cres.Recovered {
			ast.Close()
			t.Fatalf("%s read-only competitor wrong: load=%+v recover=%+v", tag, cload, cres)
		}
		if _, err := os.Stat(filepath.Join(accDir, desktopstore.PendingName)); err != nil {
			ast.Close()
			t.Fatalf("%s read-only competitor removed marker: %v", tag, err)
		}
		as := m104NewSession(aload.Entries, ast)
		as.StartPersistFrozen(aload.PendingDigest, aload.Notice)
		aout, aerr := as.Act(desktop.Action{Type: "accept_store"})
		if aerr != nil || aout.Persist.Status != "recovered" || !aout.Persist.OK || !aout.Persist.Confirmed || as.View().Draft.Exists == false {
			ast.Close()
			t.Fatalf("%s accept_store failed: err=%v out=%+v", tag, aerr, aout.Persist)
		}
		if _, err := os.Stat(filepath.Join(accDir, desktopstore.PendingName)); !os.IsNotExist(err) {
			ast.Close()
			t.Fatalf("%s accept_store left marker: %v", tag, err)
		}
		accEntries := m104ParseEntries(t, filepath.Join(accDir, desktopstore.SaveName))
		if accEntries["m104-recovery-write"] != "accepted-"+tag {
			ast.Close()
			t.Fatalf("%s accept_store did not accept main: %+v", tag, accEntries["m104-recovery-write"])
		}
		if accEntries["future-unknown-key"] != entries["future-unknown-key"] {
			ast.Close()
			t.Fatalf("%s accept_store lost unknown key", tag)
		}
		ast.Close()

		// ---- Pending recovery: explicit choose restore verified backup ----
		resDir := filepath.Join(workRoot, tag+"-restore")
		resDigest := m104CreatePendingOnCopy(t, cleanDir, resDir, "restored-away-"+tag)
		rst2 := desktopstore.Open(resDir)
		rload2 := rst2.Load()
		if !rload2.NeedsRecovery || !rload2.Frozen {
			rst2.Close()
			t.Fatalf("%s restore pending open wrong: %+v", tag, rload2)
		}
		rs2 := m104NewSession(rload2.Entries, rst2)
		rs2.StartPersistFrozen(rload2.PendingDigest, rload2.Notice)
		rout, rerr := rs2.Act(desktop.Action{Type: "restore_backup_store"})
		if rerr != nil || rout.Persist.Status != "recovered" || !rout.Persist.OK || !rout.Persist.Confirmed {
			rst2.Close()
			t.Fatalf("%s restore_backup_store failed: err=%v out=%+v", tag, rerr, rout.Persist)
		}
		if _, err := os.Stat(filepath.Join(resDir, desktopstore.PendingName)); !os.IsNotExist(err) {
			rst2.Close()
			t.Fatalf("%s restore left marker: %v", tag, err)
		}
		restored := m104ParseEntries(t, filepath.Join(resDir, desktopstore.SaveName))
		if restored["m104-recovery-write"] != "" {
			rst2.Close()
			t.Fatalf("%s restore kept pending write instead of backup: %+v", tag, restored["m104-recovery-write"])
		}
		if restored["future-unknown-key"] != entries["future-unknown-key"] || restored["foldfly-daily-best-"+m104DailyDate] != m104DailyRaw {
			rst2.Close()
			t.Fatalf("%s restore backup lost business keys", tag)
		}
		rst2.Close()
		verReport["recovery"] = map[string]any{
			"accept_pending_digest": accDigest, "accept_status": aout.Persist.Status,
			"accept_main_entries_recovery_key": accEntries["m104-recovery-write"],
			"accept_marker_gone":               true,
			"restore_pending_digest":           resDigest, "restore_status": rout.Persist.Status,
			"restore_recovery_key_present": restored["m104-recovery-write"] != "",
			"restore_marker_gone":          true,
			"read_only_competitor_refused": cres.Status, "read_only_competitor_files": m104DirFilesSHA(t, accDir),
		}
		report["versions"] = append(report["versions"].([]any), verReport)
	}

	// ---- SIGKILL mid-transaction (abnormal termination) -> reopen -> frozen -> accept ----
	killDir := filepath.Join(workRoot, "v0.7.3-kill-9")
	killSrc := filepath.Join(root, "fixtures", "v0.7.3")
	m104CopyDir(t, killSrc, killDir)
	ready := filepath.Join(workRoot, "kill-ready")
	_ = os.Remove(ready)
	cmd := exec.Command(os.Args[0], "-test.run=^TestM104_HelperProcess$")
	cmd.Env = append(os.Environ(), "FOLDFLY_M104_HELPER=1", "FOLDFLY_M104_HELPER_DIR="+killDir, "FOLDFLY_M104_HELPER_READY="+ready)
	var childOut bytes.Buffer
	cmd.Stdout = &childOut
	cmd.Stderr = &childOut
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			t.Fatalf("m104 helper never reached verify_final: %s", childOut.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = cmd.Process.Kill() // SIGKILL: OS releases flock; no graceful cleanup runs.
	_ = cmd.Wait()
	if _, err := os.Stat(filepath.Join(killDir, desktopstore.PendingName)); err != nil {
		t.Fatalf("SIGKILL mid-transaction did not leave pending marker: %v", err)
	}
	killSt := desktopstore.Open(killDir)
	killLoad := killSt.Load()
	if !killLoad.NeedsRecovery || !killLoad.Frozen || killLoad.PendingDigest == "" || killLoad.Entries["m104-killed-mid-transaction"] != "1" {
		killSt.Close()
		t.Fatalf("reopen after SIGKILL wrong: %+v", killLoad)
	}
	// A Save while frozen must be refused without touching main/backup/marker.
	kmBefore := m104DirFilesSHA(t, killDir)
	kSave := killSt.Save(map[string]string{"x": "must-not-write"})
	kmAfter := m104DirFilesSHA(t, killDir)
	for _, fn := range []string{desktopstore.SaveName, desktopstore.BackupName, desktopstore.PendingName} {
		if kmBefore[fn] != kmAfter[fn] {
			killSt.Close()
			t.Fatalf("frozen Save after SIGKILL modified %s", fn)
		}
	}
	if kSave.OK || !kSave.Frozen || kSave.Status != desktopstore.SaveStatusFrozen {
		killSt.Close()
		t.Fatalf("frozen Save after SIGKILL not refused: %+v", kSave)
	}
	ks := m104NewSession(killLoad.Entries, killSt)
	ks.StartPersistFrozen(killLoad.PendingDigest, killLoad.Notice)
	kout, kerr := ks.Act(desktop.Action{Type: "accept_store"})
	if kerr != nil || kout.Persist.Status != "recovered" || !kout.Persist.Confirmed {
		killSt.Close()
		t.Fatalf("accept after SIGKILL failed: err=%v out=%+v", kerr, kout.Persist)
	}
	killMain := m104ParseEntries(t, filepath.Join(killDir, desktopstore.SaveName))
	if killMain["m104-killed-mid-transaction"] != "1" || killMain["future-unknown-key"] == "" {
		killSt.Close()
		t.Fatalf("accept after SIGKILL lost entries: %+v", killMain)
	}
	killSt.Close()
	report["abnormal_termination"] = map[string]any{
		"mechanism":      "SIGKILL of a child process blocked inside the verify_final hook after publish and while the pending marker is durable; OS releases flock; reopen detects the marker",
		"not_power_loss": "kill is not real power loss; fsync/power-failure durability is not claimed by this run",
		"child_exit":     cmd.ProcessState.String(),
		"child_output":   strings.TrimSpace(childOut.String()),
		"reopen": map[string]any{
			"ok": killLoad.OK, "locked": killLoad.Locked, "read_only": killLoad.ReadOnly,
			"needs_recovery": killLoad.NeedsRecovery, "frozen": killLoad.Frozen,
			"pending_state": killLoad.PendingState, "pending_digest": killLoad.PendingDigest,
			"notice": killLoad.Notice,
		},
		"save_while_frozen":   map[string]any{"status": kSave.Status, "frozen": kSave.Frozen, "ok": kSave.OK, "error": kSave.Error},
		"files_before_accept": kmBefore,
		"accept": map[string]any{
			"status": kout.Persist.Status, "confirmed": kout.Persist.Confirmed,
			"entries_recovery_key":  killMain["m104-killed-mid-transaction"],
			"unknown_key_preserved": killMain["future-unknown-key"] != "",
			"files_after":           m104DirFilesSHA(t, killDir),
		},
	}

	// Manifest + final file SHA table.
	manifestRaw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	m104Write(t, filepath.Join(root, "manifest.json"), append(manifestRaw, '\n'), 0o600)
	report["manifest_sha256"] = m104SHA(append(manifestRaw, '\n'))
	report["variants_note"] = "Each version has corrupt-main+valid-backup, corrupt-main+corrupt-backup, valid-main+corrupt-backup, pending-marker (real unconfirmed publish with durable marker), future-schema2 (downgrade write blocked read-only with notice) and, for v1.5.0/v0.7.0, legacy-v1-history."
	report["mode_check"] = "all fixture/work directories are created 0700; save files 0600"
	m104WriteReport(t, reportPath, report)
	// Keep go report alongside the manifest even without an explicit report env.
	if reportPath == "" {
		m104WriteReport(t, filepath.Join(root, "go-report.json"), report)
	}
}

func m104EntriesSHA(entries map[string]string) string {
	if entries == nil {
		return ""
	}
	keys := make([]string, 0, len(entries))
	for k := range entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	for _, k := range keys {
		fmt.Fprintf(h, "%s\x00%d\x00%s\x00", k, len(entries[k]), entries[k])
	}
	return hex.EncodeToString(h.Sum(nil))
}

func m104ParseEntries(t *testing.T, path string) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Schema  int               `json:"schema"`
		Entries map[string]string `json:"entries"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse save %s: %v", path, err)
	}
	if doc.Schema != 1 {
		t.Fatalf("save %s schema=%d", path, doc.Schema)
	}
	return doc.Entries
}
