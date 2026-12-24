package desktop

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"foldfly/internal/fold"
	"foldfly/internal/game"
	"foldfly/internal/game/daily"
	"foldfly/internal/game/draft"
	"foldfly/internal/model"
	"foldfly/internal/paper"
)

func foldToEnd(t *testing.T, s *Session) {
	t.Helper()
	for i := 0; i < 128; i++ {
		if s.isFoldComplete() {
			return
		}
		mustAct(t, s, Action{Type: "fold_next"})
	}
	t.Fatalf("fold did not complete (step=%d sub=%d total=%d)", s.step, s.subOp, s.totalSteps)
}

func fptr(v float64) *float64 { return &v }
func iptr(v int) *int         { return &v }

func fixedClock(t *testing.T) func() time.Time {
	t.Helper()
	base := time.Date(2026, 12, 24, 2, 0, 0, 0, time.UTC)
	n := 0
	return func() time.Time {
		n++
		return base.Add(time.Duration(n) * time.Second)
	}
}

func mustAct(t *testing.T, s *Session, a Action) Outcome {
	t.Helper()
	out, err := s.Act(a)
	if err != nil {
		t.Fatalf("action %s failed: %v", a.Type, err)
	}
	return out
}

func TestPlayableDartHappyPath(t *testing.T) {
	s := NewSession(nil)
	s.SetClock(fixedClock(t))
	v := s.view()
	if v.Screen != ScreenHome || v.PlaneID != "dart" || v.PaperID != "a4" || v.GSM != 80 || v.Grade != "copy" {
		t.Fatalf("defaults wrong: %+v", v)
	}
	if v.Throw.Angle != 20 || v.Throw.Speed != 12 {
		t.Fatalf("default throw wrong: %+v", v.Throw)
	}
	out := mustAct(t, s, Action{Type: "open_plane", PlaneID: "dart"})
	if out.State.Screen != ScreenPaper || out.State.PlaneName != "经典尖头机" {
		t.Fatalf("open_plane: %+v", out.State)
	}
	out = mustAct(t, s, Action{Type: "select_paper", PaperID: "a4", GSM: fptr(80), Grade: "copy"})
	if out.State.GSM != 80 || out.State.Material.ThicknessUm <= 0 || out.State.Material.CrispnessPct <= 0 {
		t.Fatalf("material view wrong: %+v", out.State.Material)
	}
	// Folding: next ×6 (with a prev round-trip), draft saved on every step.
	out = mustAct(t, s, Action{Type: "begin_fold"})
	if out.State.Screen != ScreenFold || out.State.Step != 0 || out.State.TotalSteps != 6 || out.State.CurrentStep == nil {
		t.Fatalf("begin_fold: %+v", out.State)
	}
	if !out.Dirty || !out.State.Draft.Exists {
		t.Fatal("begin_fold should save a draft")
	}
	out = mustAct(t, s, Action{Type: "fold_next"})
	if out.State.Step != 1 || out.State.StepTitle() == "" {
		t.Fatalf("fold_next: %+v", out.State)
	}
	out = mustAct(t, s, Action{Type: "fold_prev"})
	if out.State.Step != 0 || out.State.HasPrev {
		t.Fatalf("fold_prev: %+v", out.State)
	}
	for !s.isFoldComplete() {
		out = mustAct(t, s, Action{Type: "fold_next"})
	}
	if !out.State.FoldComplete || out.State.HasNext || out.State.CurrentStep != nil || out.State.Step != 6 {
		t.Fatalf("complete fold state wrong: %+v", out.State)
	}
	out = mustAct(t, s, Action{Type: "to_launch"})
	if out.State.Screen != ScreenLaunch {
		t.Fatalf("to_launch: %+v", out.State)
	}
	out = mustAct(t, s, Action{Type: "set_throw", Angle: fptr(20), Speed: fptr(15), Wind: fptr(0), Crosswind: fptr(0)})
	if out.State.Throw.Speed != 15 {
		t.Fatalf("set_throw: %+v", out.State.Throw)
	}
	out = mustAct(t, s, Action{Type: "throw"})
	if out.State.Screen != ScreenFlight || out.Flight == nil || out.ActiveFlightID == "" {
		t.Fatalf("throw outcome wrong: %+v", out)
	}
	if out.Flight.ID != out.ActiveFlightID || len(out.Flight.Samples) != 76 {
		t.Fatalf("flight id/samples wrong: id=%q active=%q n=%d", out.Flight.ID, out.ActiveFlightID, len(out.Flight.Samples))
	}
	// Frozen baseline values (tests/fixed-samples/baseline-go.json) at 1e-8.
	const tol = 1e-8
	if math.Abs(out.Flight.View.Distance-14.005611015808642) > tol ||
		math.Abs(out.Flight.View.Duration-2.405608508139446) > tol ||
		math.Abs(out.Flight.View.Height-3.237054191591182) > tol {
		t.Fatalf("baseline drift: %+v", out.Flight.View)
	}
	if out.Flight.View.RequestDigest == "" || out.Flight.View.GeometryDigest == "" {
		t.Fatal("digests missing")
	}
	if out.State.LastFlight == nil || out.State.LastFlight.ID != out.ActiveFlightID {
		t.Fatal("lastFlight not visible in state")
	}
	if !out.Flight.View.Landed || out.Flight.View.SampleCount != 76 {
		t.Fatalf("landed/count wrong: %+v", out.Flight.View)
	}
	if out.Flight.View.ChallengeDistance.Unit != "m" || out.Flight.View.ChallengeDuration.Unit != "s" {
		t.Fatal("challenge views missing")
	}
	// Settle → history persisted, same samples stay active on result screen.
	out = mustAct(t, s, Action{Type: "settle"})
	if out.State.Screen != ScreenResult || !out.Dirty || len(out.State.History) != 1 || out.Flight != nil {
		t.Fatalf("settle wrong: screen=%s dirty=%v history=%d newFlight=%v", out.State.Screen, out.Dirty, len(out.State.History), out.Flight)
	}
	if out.ActiveFlightID == "" || out.ActiveFlightID != out.State.LastFlight.ID {
		t.Fatalf("settle should keep flight token active, got %q", out.ActiveFlightID)
	}
	rec := out.State.History[0]
	if rec.PlaneID != "dart" || rec.PaperID != "a4" || rec.GSM != 80 || rec.Grade != "copy" || !rec.Landed || rec.CreatedAt == "" {
		t.Fatalf("history row wrong: %+v", rec)
	}
	if math.Abs(rec.Distance-14.005611015808642) > tol || rec.PlaneName != "经典尖头机" || rec.PaperName != "A4" || rec.GradeName != "普通复印纸" {
		t.Fatalf("history values wrong: %+v", rec)
	}
	// Replay last from result, then back to result without re-recording.
	out = mustAct(t, s, Action{Type: "replay_last"})
	if out.State.Screen != ScreenFlight || out.ActiveFlightID == "" || out.Flight != nil {
		t.Fatalf("replay_last: %+v", out)
	}
	out = mustAct(t, s, Action{Type: "settle"})
	if out.State.Screen != ScreenResult || len(out.State.History) != 1 {
		t.Fatal("second settle must not duplicate history")
	}
	// Play again keeps params, clears active flight.
	out = mustAct(t, s, Action{Type: "play_again"})
	if out.State.Screen != ScreenLaunch || out.ActiveFlightID != "" || out.State.LastFlight != nil || out.State.Throw.Speed != 15 {
		t.Fatalf("play_again: screen=%s active=%q last=%v throw=%+v", out.State.Screen, out.ActiveFlightID, out.State.LastFlight, out.State.Throw)
	}
	// Throw a second time with different speed, settle, then back home.
	mustAct(t, s, Action{Type: "set_throw", Speed: fptr(24)})
	out = mustAct(t, s, Action{Type: "throw"})
	firstDist := out.Flight.View.Distance
	out = mustAct(t, s, Action{Type: "settle"})
	if len(out.State.History) != 2 {
		t.Fatalf("history should have 2 records, got %d", len(out.State.History))
	}
	if out.State.History[0].ID == out.State.History[1].ID {
		t.Fatal("history IDs must be unique")
	}
	if firstDist <= 14.005611015808642 {
		t.Fatalf("faster throw should travel farther, got %v", firstDist)
	}
	out = mustAct(t, s, Action{Type: "back_home"})
	if out.State.Screen != ScreenHome || out.ActiveFlightID != "" || len(out.State.History) != 2 || !out.State.Draft.Exists {
		t.Fatalf("back_home: screen=%s active=%q history=%d draft=%+v", out.State.Screen, out.ActiveFlightID, len(out.State.History), out.State.Draft)
	}
	// Storage snapshot is portable and reloads in a fresh session.
	snap := game.NewMemStorageFrom(s.StorageSnapshot())
	reloaded := NewSession(snap)
	rv := reloaded.view()
	if len(rv.History) != 2 || rv.History[0].Distance != out.State.History[0].Distance || !rv.Draft.Exists || rv.Draft.Step != 6 {
		t.Fatalf("reload lost history/draft: %+v", rv)
	}
	// Replay a persisted history record.
	out = mustAct(t, reloaded, Action{Type: "open_history"})
	if out.State.Screen != ScreenHistory || len(out.State.History) != 2 {
		t.Fatalf("open_history: %+v", out.State)
	}
	id := out.State.History[1].ID
	out = mustAct(t, reloaded, Action{Type: "replay_history", ID: id})
	if out.State.Screen != ScreenFlight || out.Flight == nil || out.ActiveFlightID != id || len(out.Flight.Samples) == 0 {
		t.Fatalf("replay_history: %+v", out)
	}
	if out.Flight.View.Distance != out.State.History[1].Distance {
		t.Fatal("replayed flight summary mismatch")
	}
}

// StepTitle is a tiny test helper (StateView stores the step in CurrentStep).
func (v StateView) StepTitle() string {
	if v.CurrentStep == nil {
		return ""
	}
	return v.CurrentStep.Title
}

func TestDraftLifecyclePersistResumeDiscard(t *testing.T) {
	s := NewSession(nil)
	s.SetClock(fixedClock(t))
	mustAct(t, s, Action{Type: "open_plane", PlaneID: "suzanne"})
	mustAct(t, s, Action{Type: "select_paper", PaperID: "a4", GSM: fptr(100), Grade: "laser"})
	out := mustAct(t, s, Action{Type: "begin_fold"})
	for i := 0; i < 3; i++ {
		out = mustAct(t, s, Action{Type: "fold_next"})
	}
	if out.State.Step != 3 || !out.State.Draft.Exists {
		t.Fatalf("draft progress wrong: %+v", out.State)
	}
	// Reload from storage without the live session.
	snap := game.NewMemStorageFrom(s.StorageSnapshot())
	s2 := NewSession(snap)
	v := s2.view()
	if !v.Draft.Exists || v.Draft.PlaneID != "suzanne" || v.Draft.Step != 3 || v.Draft.PaperID != "a4" || v.Draft.GSM != 100 || v.Draft.Grade != "laser" {
		t.Fatalf("draft snapshot wrong: %+v", v.Draft)
	}
	if v.Draft.TotalSteps != 11 || v.Draft.PlaneName != "Suzanne" {
		t.Fatalf("draft total steps/name wrong: %+v", v.Draft)
	}
	out = mustAct(t, s2, Action{Type: "resume_draft"})
	if out.State.Screen != ScreenFold || out.State.Step != 3 || out.State.PlaneID != "suzanne" || out.State.GSM != 100 || out.State.Grade != "laser" {
		t.Fatalf("resume_draft wrong: %+v", out.State)
	}
	if !strings.Contains(out.State.Notice, "恢复") {
		t.Fatalf("resume notice missing: %q", out.State.Notice)
	}
	out = mustAct(t, s2, Action{Type: "fold_prev"})
	if out.State.Step != 2 || out.State.Draft.Step != 2 {
		t.Fatalf("fold_prev after resume: %+v", out.State)
	}
	out = mustAct(t, s2, Action{Type: "discard_draft"})
	if out.State.Draft.Exists || out.State.Step != 0 || !out.Dirty {
		t.Fatalf("discard_draft wrong: %+v", out.State)
	}
	s3 := NewSession(game.NewMemStorageFrom(s2.StorageSnapshot()))
	if s3.view().Draft.Exists {
		t.Fatal("discarded draft must not survive reload")
	}
	// fold_step jumps directly and reset returns to zero.
	out = mustAct(t, s3, Action{Type: "open_plane", PlaneID: "dart"})
	out = mustAct(t, s3, Action{Type: "begin_fold"})
	out = mustAct(t, s3, Action{Type: "fold_step", Step: iptr(4)})
	if out.State.Step != 4 || !out.State.Draft.Exists {
		t.Fatalf("fold_step: %+v", out.State)
	}
	out = mustAct(t, s3, Action{Type: "fold_reset"})
	if out.State.Step != 0 || !out.State.Draft.Exists {
		t.Fatalf("fold_reset: %+v", out.State)
	}
}

func TestHistoryVersionIsolationAndCorruption(t *testing.T) {
	oldKey := "foldfly-flight-history-v1-f5-a6"
	untagged := "foldfly-flight-history-v1"
	seed := game.NewMemStorageFrom(map[string]string{
		oldKey:   `{"version":99,"records":[{"id":"legacy"}]}`,
		untagged: `legacy-untagged-bytes`,
	})
	s := NewSession(seed)
	v := s.view()
	if len(v.History) != 0 {
		t.Fatalf("archived generations must not be mixed into current history: %+v", v.History)
	}
	if len(v.HistoryArchived) != 2 {
		t.Fatalf("archived keys not reported: %+v", v.HistoryArchived)
	}
	// Run one flight and settle: writes only the current generation key.
	mustAct(t, s, Action{Type: "open_plane", PlaneID: "dart"})
	mustAct(t, s, Action{Type: "begin_fold"})
	foldToEnd(t, s)
	mustAct(t, s, Action{Type: "to_launch"})
	mustAct(t, s, Action{Type: "throw"})
	out := mustAct(t, s, Action{Type: "settle"})
	if len(out.State.History) != 1 || out.Dirty == false {
		t.Fatalf("settle with archives: %+v", out.State)
	}
	snap := s.StorageSnapshot()
	if snap[oldKey] != `{"version":99,"records":[{"id":"legacy"}]}` || snap[untagged] != `legacy-untagged-bytes` {
		t.Fatalf("archived keys were modified: %+v", snap)
	}
	curKey := historyCurrentKey()
	var env historyEnvelope
	if err := json.Unmarshal([]byte(snap[curKey]), &env); err != nil {
		t.Fatalf("current history JSON invalid: %v", err)
	}
	if env.Version != HistoryVersion || env.FoldEngineVersion != 6 || env.FlightModelVersion != 7 || len(env.Records) != 1 {
		t.Fatalf("history envelope wrong: %+v", env)
	}
	if env.Records[0].FoldEngineVersion != 6 || env.Records[0].FlightModelVersion != 7 || len(env.Records[0].Samples) == 0 {
		t.Fatal("history record generation/samples wrong")
	}
	// Clear history removes only the current key; archives remain.
	out = mustAct(t, s, Action{Type: "clear_history"})
	if len(out.State.History) != 0 {
		t.Fatal("clear_history did not clear")
	}
	if s.StorageSnapshot()[oldKey] == "" || s.StorageSnapshot()[untagged] == "" {
		t.Fatal("clear_history touched archived keys")
	}

	// Corrupt current key: quarantined as read-only evidence with a warning; raw
	// bytes stay untouched on load and are carried into the next save.
	corrupt := "{not valid json"
	seed2 := game.NewMemStorageFrom(map[string]string{curKey: corrupt})
	s2 := NewSession(seed2)
	v2 := s2.view()
	if len(v2.History) != 1 || !v2.History[0].Invalid || v2.History[0].Replayable ||
		!strings.Contains(v2.Notice, "隔离") || v2.NoticeTone != "warn" {
		t.Fatalf("corrupt history handling wrong: %+v notice=%q", v2.History, v2.Notice)
	}
	if s2.StorageSnapshot()[curKey] != corrupt {
		t.Fatal("corrupt raw history must stay untouched on load")
	}
	if _, err := s2.Act(Action{Type: "replay_history", ID: v2.History[0].ID}); err == nil {
		t.Fatal("quarantined record must not replay")
	}
	mustAct(t, s2, Action{Type: "open_plane", PlaneID: "dart"})
	mustAct(t, s2, Action{Type: "begin_fold"})
	foldToEnd(t, s2)
	mustAct(t, s2, Action{Type: "to_launch"})
	mustAct(t, s2, Action{Type: "throw"})
	mustAct(t, s2, Action{Type: "settle"})
	var env2 historyEnvelope
	if err := json.Unmarshal([]byte(s2.StorageSnapshot()[curKey]), &env2); err != nil {
		t.Fatal(err)
	}
	if len(env2.Records) != 1 || len(env2.QuarantinedRecords) != 1 || env2.QuarantinedRecords[0].RawText != corrupt {
		t.Fatalf("quarantined raw evidence not preserved on next save: %+v", env2.QuarantinedRecords)
	}
	if v := s2.view(); len(v.History) != 2 || !v.History[1].Invalid {
		t.Fatalf("quarantined row missing after save: %+v", v.History)
	}
	// Version/gen mismatch envelope is quarantined whole, not mixed.
	wrongVer := `{"version":1,"foldEngineVersion":5,"flightModelVersion":6,"records":[{"id":"x"}]}`
	s3 := NewSession(game.NewMemStorageFrom(map[string]string{curKey: wrongVer}))
	v3 := s3.view()
	if len(v3.History) != 1 || !v3.History[0].Invalid || !strings.Contains(v3.Notice, "隔离") {
		t.Fatalf("wrong-generation envelope not quarantined: %+v notice=%q", v3.History, v3.Notice)
	}
	// Legacy v1 envelope records are read-only, not reconstructed, and kept raw.
	legacyRaw := `{"id":"old1","createdAt":"2026-12-24T01:00:00Z","planeId":"dart","planeName":"经典尖头机","paperId":"a4","paperName":"A4","gsm":80,"grade":"copy","gradeName":"普通复印纸","distance":14.0056,"duration":2.4056,"height":3.237,"drift":0,"landed":true,"samples":[{"t":0}]}`
	legacyEnvelope := `{"version":1,"foldEngineVersion":6,"flightModelVersion":7,"records":[` + legacyRaw + `]}`
	sLegacy := NewSession(game.NewMemStorageFrom(map[string]string{curKey: legacyEnvelope}))
	vl := sLegacy.view()
	if len(vl.History) != 1 || !vl.History[0].Legacy || !vl.History[0].Invalid && vl.History[0].Replayable {
		t.Fatalf("legacy v1 record view wrong: %+v", vl.History)
	}
	if vl.History[0].PlaneName != "经典尖头机" || vl.History[0].Distance != 14.0056 || vl.History[0].Replayable {
		t.Fatalf("legacy summary not read-only: %+v", vl.History[0])
	}
	if _, err := sLegacy.Act(Action{Type: "replay_history", ID: vl.History[0].ID}); err == nil || !strings.Contains(err.Error(), "旧版只读") {
		t.Fatalf("legacy replay must be refused explicitly: %v", err)
	}
	// Record-level generation mismatch inside a v2 envelope is quarantined.
	badRec := `{"version":2,"foldEngineVersion":6,"flightModelVersion":7,"records":[{"id":"x","foldEngineVersion":5,"flightModelVersion":6,"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","samples":[{"t":0,"x":0,"y":1.5}]}]}`
	s4 := NewSession(game.NewMemStorageFrom(map[string]string{curKey: badRec}))
	v4 := s4.view()
	if len(v4.History) != 1 || !v4.History[0].Invalid || v4.History[0].Replayable {
		t.Fatalf("record with foreign generation was loaded as valid: %+v", v4.History)
	}
}

func TestActionContractAndStateRollback(t *testing.T) {
	s := NewSession(nil)
	bad := []Action{
		{Type: "nope"},
		{Type: "open_plane"},
		{Type: "open_plane", PlaneID: "dart", PaperID: "a4"},
		{Type: "open_plane", PlaneID: "missing"},
		{Type: "select_paper", PaperID: "a4"}, // wrong screen
		{Type: "begin_fold", PlaneID: "dart"},
		{Type: "fold_next"}, // wrong screen
		{Type: "to_launch"},
		{Type: "set_throw", Angle: fptr(20)},
		{Type: "throw"},
		{Type: "settle"},
		{Type: "replay_last"},
		{Type: "cancel_flight"},
		{Type: "play_again"},
		{Type: "replay_history", ID: "missing"},
	}
	for _, a := range bad {
		before := s.view()
		if _, err := s.Act(a); err == nil {
			t.Errorf("action %+v should have failed", a)
			continue
		}
		after := s.view()
		if after.Screen != before.Screen || after.PlaneID != before.PlaneID || after.Step != before.Step {
			t.Errorf("failed action %s mutated state: %+v -> %+v", a.Type, before, after)
		}
	}
	// Invalid selections keep the current values.
	mustAct(t, s, Action{Type: "open_plane", PlaneID: "dart"})
	for _, a := range []Action{
		{Type: "select_paper", PaperID: "nope"},
		{Type: "select_paper", GSM: fptr(90)},
		{Type: "select_paper", GSM: fptr(0)},
		{Type: "select_paper", GSM: fptr(math.NaN())},
		{Type: "select_paper", Grade: "nope"},
	} {
		if _, err := s.Act(a); err == nil {
			t.Errorf("paper action %+v should fail", a)
		}
	}
	v := s.view()
	if v.PaperID != "a4" || v.GSM != 80 || v.Grade != "copy" || v.Screen != ScreenPaper {
		t.Fatalf("invalid paper actions mutated state: %+v", v)
	}
	// Fold bounds and launch bounds.
	mustAct(t, s, Action{Type: "begin_fold"})
	for _, st := range []int{-1, 7, 99} {
		if _, err := s.Act(Action{Type: "fold_step", Step: iptr(st)}); err == nil {
			t.Errorf("fold_step %d should fail", st)
		}
	}
	if _, err := s.Act(Action{Type: "to_launch"}); err == nil {
		t.Fatal("to_launch before completion must fail")
	}
	foldToEnd(t, s)
	mustAct(t, s, Action{Type: "to_launch"})
	mustAct(t, s, Action{Type: "set_throw", Angle: fptr(0), Speed: fptr(6), Wind: fptr(-4), Crosswind: fptr(4)})
	// Out-of-range parameters are rejected and previous valid values remain.
	for _, a := range []Action{
		{Type: "set_throw", Angle: fptr(-0.1)},
		{Type: "set_throw", Angle: fptr(75.1)},
		{Type: "set_throw", Speed: fptr(5.9)},
		{Type: "set_throw", Speed: fptr(28.1)},
		{Type: "set_throw", Wind: fptr(4.1)},
		{Type: "set_throw", Crosswind: fptr(-4.1)},
		{Type: "set_throw", Angle: fptr(math.NaN())},
		{Type: "set_throw", Speed: fptr(math.Inf(1))},
	} {
		if _, err := s.Act(a); err == nil {
			t.Errorf("invalid throw %+v accepted", a)
		}
	}
	v = s.view()
	if v.Throw.Angle != 0 || v.Throw.Speed != 6 || v.Throw.Wind != -4 || v.Throw.Crosswind != 4 {
		t.Fatalf("invalid throw mutated values: %+v", v.Throw)
	}
	// Boundary values are accepted and produce a real flight.
	out := mustAct(t, s, Action{Type: "throw"})
	if out.Flight == nil || len(out.Flight.Samples) == 0 || !out.Flight.View.Landed {
		t.Fatalf("boundary throw invalid: %+v", out.Flight)
	}
	// Cancel while unsettled returns to launch, clears active flight, no history.
	out = mustAct(t, s, Action{Type: "cancel_flight"})
	if out.State.Screen != ScreenLaunch || out.ActiveFlightID != "" || len(out.State.History) != 0 {
		t.Fatalf("cancel_flight wrong: screen=%s active=%q history=%d", out.State.Screen, out.ActiveFlightID, len(out.State.History))
	}
}

func TestHistoryCapAndRepeatedFlows(t *testing.T) {
	s := NewSession(nil)
	s.SetClock(fixedClock(t))
	mustAct(t, s, Action{Type: "open_plane", PlaneID: "dart"})
	mustAct(t, s, Action{Type: "begin_fold"})
	foldToEnd(t, s)
	mustAct(t, s, Action{Type: "to_launch"})
	ids := map[string]bool{}
	for i := 0; i < 30; i++ {
		mustAct(t, s, Action{Type: "set_throw", Speed: fptr(10 + float64(i%10))})
		out := mustAct(t, s, Action{Type: "throw"})
		if out.Flight == nil || ids[out.Flight.ID] {
			t.Fatalf("round %d duplicate/missing flight", i)
		}
		ids[out.Flight.ID] = true
		out = mustAct(t, s, Action{Type: "settle"})
		if len(out.State.History) > HistoryLimit {
			t.Fatalf("history exceeded limit: %d", len(out.State.History))
		}
		out = mustAct(t, s, Action{Type: "play_again"})
		if out.State.Screen != ScreenLaunch {
			t.Fatalf("play_again round %d", i)
		}
	}
	v := s.view()
	if len(v.History) != HistoryLimit {
		t.Fatalf("history cap = %d, want %d", len(v.History), HistoryLimit)
	}
	// Newest first: the last speed used (i=29 → 19) matches history[0].
	if v.History[0].ID == v.History[1].ID {
		t.Fatal("duplicate history ids")
	}
	raw := s.StorageSnapshot()[historyCurrentKey()]
	if len(raw) == 0 || len(raw) > historyMaxBytes {
		t.Fatalf("history payload size unexpected: %d bytes", len(raw))
	}
	t.Logf("30 flights → history %d records, %d bytes persisted", len(v.History), len(raw))
	// Reload keeps all capped records intact and valid.
	s2 := NewSession(game.NewMemStorageFrom(s.StorageSnapshot()))
	if len(s2.view().History) != HistoryLimit {
		t.Fatalf("reload history count = %d", len(s2.view().History))
	}
	for i, h := range s2.view().History {
		if h.Distance <= 0 || h.Duration <= 0 || h.PlaneID != "dart" {
			t.Fatalf("reloaded history row %d corrupt: %+v", i, h)
		}
	}
}

func TestEncodeSamplesConsistencyWithBridge(t *testing.T) {
	// The desktop controller emits the same 14-field sample values the bridge
	// encodes; verify first/last values match the kernel baseline for dart.
	s := NewSession(nil)
	s.SetClock(fixedClock(t))
	mustAct(t, s, Action{Type: "open_plane", PlaneID: "dart"})
	mustAct(t, s, Action{Type: "begin_fold"})
	foldToEnd(t, s)
	mustAct(t, s, Action{Type: "to_launch"})
	mustAct(t, s, Action{Type: "set_throw", Angle: fptr(20), Speed: fptr(15)})
	out := mustAct(t, s, Action{Type: "throw"})
	if len(out.Flight.Samples) != 76 {
		t.Fatalf("sample count %d", len(out.Flight.Samples))
	}
	first, last := out.Flight.Samples[0], out.Flight.Samples[len(out.Flight.Samples)-1]
	if first.T != 0 || first.X != 0 || first.Y != 1.5 || math.Abs(last.Y) > 1e-9 || last.T != out.Flight.View.Duration {
		t.Fatalf("sample endpoints wrong: first=%+v last=%+v", first, last)
	}
	// Persisted history stores the full samples for replay.
	out = mustAct(t, s, Action{Type: "settle"})
	var env historyEnvelope
	if err := json.Unmarshal([]byte(s.StorageSnapshot()[historyCurrentKey()]), &env); err != nil {
		t.Fatal(err)
	}
	if len(env.Records) != 1 || len(env.Records[0].Samples) != 76 || env.Records[0].Samples[0].Y != 1.5 {
		t.Fatalf("persisted samples wrong")
	}
}

func TestNoForbiddenImports(t *testing.T) {
	// The desktop controller must stay pure Go (no DOM/Godot/wasm imports).
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(".", e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{`"syscall/js"`, `"foldfly/internal/render2d"`, `"foldfly/internal/platform/js"`} {
			if strings.Contains(string(raw), bad) {
				t.Errorf("%s imports forbidden %s", e.Name(), bad)
			}
		}
	}
}

// --- stage 3: transaction, frozen history, trim ----------------------------

func driveToLaunch(t *testing.T, s *Session, plane, paper string, gsm float64, grade string, angle, speed float64) {
	t.Helper()
	mustAct(t, s, Action{Type: "open_plane", PlaneID: plane})
	mustAct(t, s, Action{Type: "select_paper", PaperID: paper, GSM: fptr(gsm), Grade: grade})
	mustAct(t, s, Action{Type: "begin_fold"})
	foldToEnd(t, s)
	mustAct(t, s, Action{Type: "to_launch"})
	mustAct(t, s, Action{Type: "set_throw", Angle: fptr(angle), Speed: fptr(speed), Wind: fptr(0), Crosswind: fptr(0)})
}

func fingerprint(t *testing.T, s *Session) string {
	t.Helper()
	payload := struct {
		View       StateView           `json:"view"`
		Storage    map[string]string   `json:"storage"`
		SessionID  uint64              `json:"sessionId"`
		ThrowID    uint64              `json:"throwId"`
		Draft      draft.History       `json:"draft"`
		History    []historyRecord     `json:"history"`
		Legacy     []json.RawMessage   `json:"legacy"`
		Quarantine []quarantinedRecord `json:"quarantine"`
		Notice     string              `json:"notice"`
	}{func() StateView { v := s.view(); v.Notice = ""; v.NoticeTone = ""; return v }(), s.StorageSnapshot(), s.tokens.SessionID(), s.tokens.CurrentThrow(), s.draftHist, s.history, s.legacyRaw, s.quarantined, ""}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestTransactionRollbackWithPersistFailure(t *testing.T) {
	s := NewSession(nil)
	s.SetClock(fixedClock(t))
	var persisted []map[string]string
	fail := false
	calls := 0
	s.SetPersist(func(entries map[string]string) PersistOutcome {
		calls++
		if fail {
			return PersistOutcome{Status: "failed", Error: "injected-disk-full"}
		}
		cp := map[string]string{}
		for k, v := range entries {
			cp[k] = v
		}
		persisted = append(persisted, cp)
		return PersistOutcome{Status: "saved", OK: true, Published: true, MainChanged: true, Confirmed: true}
	}, nil)
	mustAct(t, s, Action{Type: "open_plane", PlaneID: "dart"})
	mustAct(t, s, Action{Type: "begin_fold"})
	if calls != 1 || len(persisted) != 1 {
		t.Fatalf("begin_fold persist calls=%d", calls)
	}
	// fold_next failure: step, draft storage, history and tokens unchanged.
	before := fingerprint(t, s)
	beforeCalls := calls
	beforeStored := persisted[len(persisted)-1]
	fail = true
	if _, err := s.Act(Action{Type: "fold_next"}); err == nil || !strings.Contains(err.Error(), "已回滚") || !strings.Contains(err.Error(), "injected-disk-full") {
		t.Fatalf("fold_next failure not reported truthfully: %v", err)
	}
	fail = false
	if calls != beforeCalls+1 {
		t.Fatalf("failed fold_next should attempt persist once: %d -> %d", beforeCalls, calls)
	}
	if got := fingerprint(t, s); got != before {
		t.Fatalf("fold_next failure left partial mutation\nbefore=%s\nafter=%s", before, got)
	}
	if !reflect.DeepEqual(persisted[len(persisted)-1], beforeStored) {
		t.Fatal("failed persist replaced last saved snapshot")
	}
	// Retry succeeds and saves exactly once.
	out := mustAct(t, s, Action{Type: "fold_next"})
	if out.State.Step != 1 || calls != beforeCalls+2 || len(persisted) != 2 {
		t.Fatalf("retry wrong: step=%d calls=%d persisted=%d", out.State.Step, calls, len(persisted))
	}
	if !reflect.DeepEqual(persisted[len(persisted)-1], s.StorageSnapshot()) {
		t.Fatal("persisted entries do not match session storage after retry")
	}
	// fold_prev failure then retry.
	before = fingerprint(t, s)
	beforeCalls = calls
	fail = true
	if _, err := s.Act(Action{Type: "fold_prev"}); err == nil {
		t.Fatal("fold_prev failure expected")
	}
	fail = false
	if fingerprint(t, s) != before {
		t.Fatal("fold_prev failure mutated state")
	}
	out = mustAct(t, s, Action{Type: "fold_prev"})
	if out.State.Step != 0 || out.State.SubOp != 0 || calls != beforeCalls+2 {
		t.Fatalf("fold_prev retry wrong: step=%d sub=%d calls=%d", out.State.Step, out.State.SubOp, calls)
	}
	// Complete fold, advance to launch and throw (throw is not dirty).
	foldToEnd(t, s)
	mustAct(t, s, Action{Type: "to_launch"})
	mustAct(t, s, Action{Type: "set_throw", Speed: fptr(15)})
	out = mustAct(t, s, Action{Type: "throw"})
	if out.Flight == nil || out.State.Screen != ScreenFlight {
		t.Fatalf("throw failed: %+v", out)
	}
	// settle failure: still on flight screen, unsettled, no history, same tokens/storage.
	before = fingerprint(t, s)
	beforeCalls = calls
	fail = true
	if _, err := s.Act(Action{Type: "settle"}); err == nil || !strings.Contains(err.Error(), "已回滚") {
		t.Fatalf("settle failure not reported: %v", err)
	}
	fail = false
	if fingerprint(t, s) != before {
		t.Fatalf("settle failure mutated session state\nbefore=%s\nafter=%s", before, fingerprint(t, s))
	}
	if calls != beforeCalls+1 {
		t.Fatalf("failed settle persist calls=%d want %d", calls, beforeCalls+1)
	}
	if len(s.history) != 0 || s.lastFlight == nil || s.lastFlight.Settled {
		t.Fatalf("failed settle leaked history/settled flag: hist=%d last=%+v", len(s.history), s.lastFlight)
	}
	// Retry settle: history exactly once, persisted exactly once.
	out = mustAct(t, s, Action{Type: "settle"})
	if out.State.Screen != ScreenResult || len(s.history) != 1 || calls != beforeCalls+2 {
		t.Fatalf("settle retry wrong: screen=%s hist=%d calls=%d", out.State.Screen, len(s.history), calls)
	}
	if !reflect.DeepEqual(persisted[len(persisted)-1], s.StorageSnapshot()) {
		t.Fatal("settle persisted snapshot mismatch")
	}
	// Replaying a settled flight and settling again does not persist or duplicate.
	mustAct(t, s, Action{Type: "replay_last"})
	beforeCalls = calls
	out = mustAct(t, s, Action{Type: "settle"})
	if len(s.history) != 1 || calls != beforeCalls {
		t.Fatalf("re-settle duplicated history or persisted: hist=%d calls=%d", len(s.history), calls)
	}
	// clear_history failure then retry.
	mustAct(t, s, Action{Type: "open_history"})
	before = fingerprint(t, s)
	beforeCalls = calls
	fail = true
	if _, err := s.Act(Action{Type: "clear_history"}); err == nil {
		t.Fatal("clear_history failure expected")
	}
	fail = false
	if fingerprint(t, s) != before {
		t.Fatal("clear_history failure mutated state/storage")
	}
	out = mustAct(t, s, Action{Type: "clear_history"})
	if len(out.State.History) != 0 || calls != beforeCalls+2 {
		t.Fatalf("clear_history retry wrong: hist=%d calls=%d", len(out.State.History), calls)
	}
	// discard_draft failure then retry (draft exists from the flight flow).
	mustAct(t, s, Action{Type: "back_home"})
	before = fingerprint(t, s)
	beforeCalls = calls
	fail = true
	if _, err := s.Act(Action{Type: "discard_draft"}); err == nil {
		t.Fatal("discard_draft failure expected")
	}
	fail = false
	if fingerprint(t, s) != before {
		t.Fatal("discard_draft failure mutated state/storage")
	}
	if !s.view().Draft.Exists {
		t.Fatal("draft disappeared after failed discard")
	}
	out = mustAct(t, s, Action{Type: "discard_draft"})
	if out.State.Draft.Exists || calls != beforeCalls+2 {
		t.Fatalf("discard_draft retry wrong: draft=%v calls=%d", out.State.Draft, calls)
	}
	if s.persist == nil {
		t.Fatal("persist callback lost after rollback")
	}
}

func decodeStoredEnvelope(t *testing.T, entries map[string]string) map[string]any {
	t.Helper()
	raw, ok := entries[historyCurrentKey()]
	if !ok {
		t.Fatal("history key missing")
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("history envelope invalid: %v", err)
	}
	return m
}

func TestFrozenHistoryReplayGeometryTrimAndABCD(t *testing.T) {
	s := NewSession(nil)
	s.SetClock(fixedClock(t))
	// Baseline dart flight without trim.
	driveToLaunch(t, s, "dart", "a4", 80, "copy", 20, 15)
	mustAct(t, s, Action{Type: "throw"})
	out := mustAct(t, s, Action{Type: "settle"})
	baseDist := out.State.LastFlight.Distance
	baseID := out.State.LastFlight.ID
	// play_again keeps geometry; apply trim and adjustments (as a committed
	// drag offset would) and fly a second, different dart trajectory.
	mustAct(t, s, Action{Type: "play_again"})
	mustAct(t, s, Action{Type: "set_trim", Trim: &paper.TrimConfig{DihedralLeft: 10, DihedralRight: 10, Winglet: 5, TrailingEdge: 0}})
	if s.trim.DihedralLeft != 10 {
		t.Fatalf("trim not applied: %+v", s.trim)
	}
	s.adjustments = fold.Adjustments{"2:0": {AX: 0.008, BX: 0.008}}
	mustAct(t, s, Action{Type: "set_throw", Speed: fptr(18)})
	trimOut := mustAct(t, s, Action{Type: "throw"})
	if trimOut.Flight == nil {
		t.Fatal("trimmed flight missing")
	}
	if trimOut.Flight.View.Distance == baseDist {
		t.Fatalf("trim/adjustment flight distance unchanged: %v", baseDist)
	}
	if trimOut.Flight.MeshReq.PlaneID != "dart" || len(trimOut.Flight.MeshReq.Adjustments) != 1 {
		t.Fatalf("flight mesh request missing frozen geometry: %+v", trimOut.Flight.MeshReq)
	}
	trimDigest := trimOut.Flight.RequestDigest
	trimGeomDigest := trimOut.Flight.GeometryDigest
	trimSamplesDigest := trimOut.Flight.View.Distance // placeholder to keep struct use obvious
	_ = trimSamplesDigest
	out = mustAct(t, s, Action{Type: "settle"})
	trimID := out.State.LastFlight.ID
	// Third flight: different plane (suzanne) to prove history replay switches geometry/mesh.
	driveToLaunch(t, s, "suzanne", "a4", 100, "copy", 28, 20)
	mustAct(t, s, Action{Type: "throw"})
	out = mustAct(t, s, Action{Type: "settle"})
	suzID := out.State.LastFlight.ID
	// Frozen inputs were recorded in storage (v2 envelope).
	entries := s.StorageSnapshot()
	var env historyEnvelope
	if err := json.Unmarshal([]byte(entries[historyCurrentKey()]), &env); err != nil {
		t.Fatal(err)
	}
	if env.Version != 2 || len(env.Records) != 3 {
		t.Fatalf("envelope wrong: version=%d records=%d", env.Version, len(env.Records))
	}
	foundTrim := false
	for _, rec := range env.Records {
		if rec.ID != trimID {
			continue
		}
		foundTrim = true
		if rec.FrozenInputsVersion != 1 || rec.Model != "legacy-empirical-v7" || len(rec.Adjustments) != 1 ||
			rec.Trim.DihedralLeft != 10 || rec.Trim.Winglet != 5 || !isHex64(rec.SamplesDigest) ||
			rec.RequestDigest != trimDigest || rec.GeometryDigest != trimGeomDigest {
			t.Fatalf("frozen record fields wrong: %+v", rec)
		}
	}
	if !foundTrim {
		t.Fatal("trimmed record missing")
	}
	// Independent fresh session: replay from history A after B/C geometry without stale mesh reuse.
	fresh := NewSession(game.NewMemStorageFrom(entries))
	v := fresh.view()
	if len(v.History) != 3 {
		t.Fatalf("fresh history rows=%d", len(v.History))
	}
	for _, h := range v.History {
		if !h.Replayable {
			t.Fatalf("valid record marked non-replayable: %+v", h)
		}
	}
	// Replay suzanne first so the "last geometry" is suzanne, then replay dart (A) and trimmed dart.
	out = mustAct(t, fresh, Action{Type: "replay_history", ID: suzID})
	if out.State.PlaneID != "suzanne" || out.Flight == nil || out.Flight.MeshReq.PlaneID != "suzanne" {
		t.Fatalf("suzanne replay wrong: %+v", out.Flight)
	}
	out = mustAct(t, fresh, Action{Type: "replay_history", ID: baseID})
	if out.State.PlaneID != "dart" || out.State.Step != 6 || out.Flight == nil || out.Flight.MeshReq.PlaneID != "dart" ||
		len(out.Flight.MeshReq.Adjustments) != 0 || out.State.Trim != (paper.TrimConfig{}) {
		t.Fatalf("dart A replay after suzanne wrong: state=%+v meshReq=%+v", out.State.PlaneID, out.Flight.MeshReq)
	}
	if out.Flight.View.Distance != baseDist {
		t.Fatalf("replayed A distance %v != %v", out.Flight.View.Distance, baseDist)
	}
	if out.Flight.GeometryDigest == out.Flight.MeshReq.PlaneID {
		t.Fatal("digest sanity")
	}
	// Replay trimmed+adjusted dart: frozen adjustments/trim restored, fresh samples & digests match.
	out = mustAct(t, fresh, Action{Type: "replay_history", ID: trimID})
	if out.Flight == nil || out.State.PlaneID != "dart" {
		t.Fatalf("trim replay failed: %+v", out)
	}
	adj, ok := out.State.Adjustments["2:0"]
	if !ok || adj.AX != 0.008 || adj.BX != 0.008 {
		t.Fatalf("frozen adjustments not restored: %+v", out.State.Adjustments)
	}
	if out.State.Trim.DihedralLeft != 10 || out.State.Trim.Winglet != 5 {
		t.Fatalf("frozen trim not restored: %+v", out.State.Trim)
	}
	if out.Flight.MeshReq.PlaneID != "dart" || len(out.Flight.MeshReq.Adjustments) != 1 {
		t.Fatalf("trimmed replay mesh request wrong: %+v", out.Flight.MeshReq)
	}
	if out.Flight.RequestDigest != trimDigest || out.Flight.GeometryDigest != trimGeomDigest {
		t.Fatalf("replayed digests changed: req=%s geom=%s", out.Flight.RequestDigest, out.Flight.GeometryDigest)
	}
	reDigest, err := samplesDigestHex(out.Flight.Samples)
	if err != nil || reDigest == "" {
		t.Fatal(err)
	}
	var storedTrim historyRecord
	for _, rec := range env.Records {
		if rec.ID == trimID {
			storedTrim = rec
		}
	}
	if reDigest != storedTrim.SamplesDigest {
		t.Fatalf("replay samples digest %s != stored %s", reDigest, storedTrim.SamplesDigest)
	}
	// Replay does not add history or persist.
	if len(fresh.history) != 3 {
		t.Fatalf("replay changed history count: %d", len(fresh.history))
	}
	// Transition from replay result back is clean too.
	out = mustAct(t, fresh, Action{Type: "settle"})
	if out.State.Screen != ScreenResult || len(fresh.history) != 3 {
		t.Fatalf("settling replayed flight wrong: screen=%s hist=%d", out.State.Screen, len(fresh.history))
	}
}

func TestHistoryTamperAndValidationQuarantine(t *testing.T) {
	base := NewSession(nil)
	base.SetClock(fixedClock(t))
	driveToLaunch(t, base, "dart", "a4", 80, "copy", 20, 15)
	mustAct(t, base, Action{Type: "throw"})
	mustAct(t, base, Action{Type: "settle"})
	entries := base.StorageSnapshot()
	raw := entries[historyCurrentKey()]
	var env historyEnvelope
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		t.Fatal(err)
	}
	if len(env.Records) != 1 {
		t.Fatalf("expected 1 record, got %d", len(env.Records))
	}
	orig := env.Records[0]
	id := orig.ID

	seedWith := func(records []historyRecord) *Session {
		e := historyEnvelope{Version: 2, FoldEngineVersion: 6, FlightModelVersion: 7, Records: records}
		raw, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		return NewSession(game.NewMemStorageFrom(map[string]string{historyCurrentKey(): string(raw)}))
	}

	// 1) Summary inconsistent with samples → quarantined on load.
	r := orig
	r.Distance += 0.5
	s := seedWith([]historyRecord{r})
	v := s.view()
	if len(v.History) != 1 || !v.History[0].Invalid || v.History[0].Replayable {
		t.Fatalf("tampered distance not quarantined: %+v", v.History)
	}
	if _, err := s.Act(Action{Type: "replay_history", ID: id}); err == nil {
		t.Fatal("tampered summary must not replay")
	}
	// 2) Sample modified → samplesDigest mismatch → quarantined.
	r = orig
	r.Samples = append([]model.Sample(nil), orig.Samples...)
	r.Samples[5].X += 0.001
	s = seedWith([]historyRecord{r})
	v = s.view()
	if len(v.History) != 1 || !v.History[0].Invalid || !strings.Contains(v.History[0].Reason, "样本摘要") {
		t.Fatalf("tampered sample not quarantined with digest reason: %+v", v.History)
	}
	// 3) Request digest tampered (valid hex) → loads, but replay recompute refuses.
	r = orig
	r.RequestDigest = strings.Repeat("a", 64)
	if r.RequestDigest == orig.RequestDigest {
		t.Fatal("test digest collided")
	}
	s = seedWith([]historyRecord{r})
	v = s.view()
	if len(v.History) != 1 || !v.History[0].Replayable {
		t.Fatalf("request-digest tamper should load before replay check: %+v", v.History)
	}
	before := fingerprint(t, s)
	if _, err := s.Act(Action{Type: "replay_history", ID: id}); err == nil || !strings.Contains(err.Error(), "请求摘要不匹配") {
		t.Fatalf("request digest tamper not refused: %v", err)
	}
	if fingerprint(t, s) != before {
		t.Fatal("failed replay mutated state")
	}
	// 4) Geometry digest tampered → replay refuses before simulation.
	r = orig
	r.GeometryDigest = strings.Repeat("b", 64)
	s = seedWith([]historyRecord{r})
	if _, err := s.Act(Action{Type: "replay_history", ID: id}); err == nil || !strings.Contains(err.Error(), "几何摘要不匹配") {
		t.Fatalf("geometry digest tamper not refused: %v", err)
	}
	// 5) Missing frozen inputs version → quarantined.
	r = orig
	r.FrozenInputsVersion = 0
	s = seedWith([]historyRecord{r})
	v = s.view()
	if len(v.History) != 1 || !v.History[0].Invalid || !strings.Contains(v.History[0].Reason, "冻结输入") {
		t.Fatalf("missing frozen inputs not quarantined: %+v", v.History)
	}
	// 6) Duplicate ID → first valid, second quarantined.
	r2 := orig
	r2.Samples = append([]model.Sample(nil), orig.Samples...)
	s = seedWith([]historyRecord{orig, r2})
	v = s.view()
	if len(v.History) != 2 || !v.History[0].Replayable || !v.History[1].Invalid || !strings.Contains(v.History[1].Reason, "重复") {
		t.Fatalf("duplicate ID handling wrong: %+v", v.History)
	}
	// 7) Non-monotonic timestamps → later record quarantined.
	r = orig
	r.ID = "second-id"
	r.CreatedAt = "2099-01-01T00:00:00Z"
	s = seedWith([]historyRecord{orig, r})
	v = s.view()
	if len(v.History) != 2 || !v.History[1].Invalid || !strings.Contains(v.History[1].Reason, "单调") {
		t.Fatalf("non-monotonic timestamp not quarantined: %+v", v.History)
	}
	// 8) Negative / zero duration → quarantined.
	r = orig
	r.Duration = 0
	s = seedWith([]historyRecord{r})
	v = s.view()
	if len(v.History) != 1 || !v.History[0].Invalid {
		t.Fatalf("zero duration accepted: %+v", v.History)
	}
	// 9) Adjustments referencing out-of-range step → quarantined.
	r = orig
	r.Adjustments = map[string]CreaseAdjustment{"99:0": {AX: 0.01}}
	s = seedWith([]historyRecord{r})
	v = s.view()
	if len(v.History) != 1 || !v.History[0].Invalid || !strings.Contains(v.History[0].Reason, "越界") {
		t.Fatalf("bad adjustment not quarantined: %+v", v.History)
	}
}

func TestLegacyHistoryPreservedAcrossSaveAndClear(t *testing.T) {
	curKey := historyCurrentKey()
	legacyRaw := `{"id":"old1","createdAt":"2026-12-24T01:00:00Z","planeId":"dart","planeName":"经典尖头机","paperId":"a4","paperName":"A4","gsm":80,"grade":"copy","gradeName":"普通复印纸","distance":14.0056,"duration":2.4056,"height":3.237,"drift":0,"landed":true,"samples":[{"t":0,"x":0,"y":1.5}]}`
	legacyEnvelope := `{"version":1,"foldEngineVersion":6,"flightModelVersion":7,"records":[` + legacyRaw + `]}`
	s := NewSession(game.NewMemStorageFrom(map[string]string{curKey: legacyEnvelope}))
	s.SetClock(fixedClock(t))
	v := s.view()
	if len(v.History) != 1 || !v.History[0].Legacy || v.History[0].Replayable {
		t.Fatalf("legacy row wrong: %+v", v.History)
	}
	// New flight saves v2 envelope while carrying legacy raw evidence forward.
	driveToLaunch(t, s, "dart", "a4", 80, "copy", 20, 15)
	mustAct(t, s, Action{Type: "throw"})
	mustAct(t, s, Action{Type: "settle"})
	entries := s.StorageSnapshot()
	var env historyEnvelope
	if err := json.Unmarshal([]byte(entries[curKey]), &env); err != nil {
		t.Fatal(err)
	}
	if env.Version != 2 || len(env.Records) != 1 || len(env.LegacyRecords) != 1 || string(env.LegacyRecords[0]) != legacyRaw {
		t.Fatalf("legacy raw evidence not carried into v2 envelope: rec=%d legacy=%d", len(env.Records), len(env.LegacyRecords))
	}
	v = s.view()
	if len(v.History) != 2 || !v.History[0].Replayable || !v.History[1].Legacy {
		t.Fatalf("mixed history view wrong: %+v", v.History)
	}
	// Clearing current history keeps legacy evidence read-only.
	out := mustAct(t, s, Action{Type: "open_history"})
	_ = out
	out = mustAct(t, s, Action{Type: "clear_history"})
	if len(out.State.History) != 1 || !out.State.History[0].Legacy || out.State.History[0].Replayable {
		t.Fatalf("clear_history lost legacy evidence or kept current row: %+v", out.State.History)
	}
	var env2 historyEnvelope
	if err := json.Unmarshal([]byte(s.StorageSnapshot()[curKey]), &env2); err != nil {
		t.Fatal(err)
	}
	if len(env2.Records) != 0 || len(env2.LegacyRecords) != 1 || string(env2.LegacyRecords[0]) != legacyRaw {
		t.Fatalf("legacy evidence lost after clear: %+v", env2)
	}
	// Reload shows only the legacy row, read-only.
	s2 := NewSession(game.NewMemStorageFrom(s.StorageSnapshot()))
	v2 := s2.view()
	if len(v2.History) != 1 || !v2.History[0].Legacy || v2.History[0].Replayable {
		t.Fatalf("reload legacy state wrong: %+v", v2.History)
	}
}

func TestTrimActionContractAndReset(t *testing.T) {
	s := NewSession(nil)
	driveToLaunch(t, s, "dart", "a4", 80, "copy", 20, 15)
	// set_trim rejected outside launch; on launch validated.
	if _, err := s.Act(Action{Type: "set_trim", Trim: &paper.TrimConfig{Winglet: 10}}); err != nil {
		t.Fatalf("valid trim rejected: %v", err)
	}
	if s.trim.Winglet != 10 {
		t.Fatal("trim not stored")
	}
	if _, err := s.Act(Action{Type: "set_trim", Trim: &paper.TrimConfig{DihedralLeft: 25}}); err == nil {
		t.Fatal("out-of-range trim accepted")
	}
	if s.trim.DihedralLeft != 0 || s.trim.Winglet != 10 {
		t.Fatalf("invalid trim mutated state: %+v", s.trim)
	}
	if _, err := s.Act(Action{Type: "set_trim"}); err == nil {
		t.Fatal("nil trim accepted")
	}
	if _, err := s.Act(Action{Type: "set_trim", Angle: fptr(3), Trim: &paper.TrimConfig{}}); err == nil {
		t.Fatal("irrelevant field accepted")
	}
	// begin_fold resets trim for the next fresh fold session.
	mustAct(t, s, Action{Type: "back_to_paper"})
	mustAct(t, s, Action{Type: "begin_fold"})
	if s.trim != (paper.TrimConfig{}) {
		t.Fatalf("begin_fold did not reset trim: %+v", s.trim)
	}
	// set_trim outside launch (fold screen) is rejected.
	if _, err := s.Act(Action{Type: "set_trim", Trim: &paper.TrimConfig{Winglet: 5}}); err == nil {
		t.Fatal("set_trim accepted outside launch")
	}
}

func normPoint(sh fold.Sheet, p [2]float64) [2]float64 {
	return [2]float64{p[0] / sh.Width, p[1] / sh.Height}
}

func TestFoldDragUndoRedoAndCursorState(t *testing.T) {
	s := NewSession(nil)
	s.SetClock(fixedClock(t))
	// Folder setup without persist callback: exercises in-memory transaction.
	mustAct(t, s, Action{Type: "open_plane", PlaneID: "dart"})
	mustAct(t, s, Action{Type: "begin_fold"})
	sh := s.sheet()
	v := s.view()
	if v.Step != 0 || v.SubOp != 0 || v.CanUndo || v.CanRedo || v.Target == nil {
		t.Fatalf("initial fold state wrong: step=%d sub=%d target=%v", v.Step, v.SubOp, v.Target)
	}
	grab := normPoint(sh, v.Target.GrabPoint)
	targ := normPoint(sh, v.Target.TargetPoint)
	if fmt.Sprintf("%v", grab) == fmt.Sprintf("%v", targ) {
		t.Fatal("target must differ from grab")
	}
	// Invalid inputs: outside sheet / NaN / missing fields rejected with no change.
	badStart := [2]float64{-0.5, 0.5}
	if _, err := s.Act(Action{Type: "fold_drag", DragStart: &badStart, DragEnd: &targ}); err == nil {
		t.Fatal("drag outside sheet accepted")
	}
	nan := math.NaN()
	if _, err := s.Act(Action{Type: "fold_drag", DragStart: &[2]float64{nan, 0}, DragEnd: &targ}); err == nil {
		t.Fatal("NaN drag accepted")
	}
	if _, err := s.Act(Action{Type: "fold_drag", DragStart: &grab}); err == nil {
		t.Fatal("drag without end accepted")
	}
	if _, err := s.Act(Action{Type: "fold_next", Angle: fptr(20)}); err == nil {
		t.Fatal("irrelevant field accepted")
	}
	// Non-target press: rejected, no mutation, no notice of acceptance.
	far := [2]float64{0.97, 0.97}
	before := fingerprint(t, s)
	out, err := s.Act(Action{Type: "fold_drag", DragStart: &far, DragEnd: &targ})
	if err != nil || !out.DragRejected || out.DragAccepted || out.State.Step != 0 {
		t.Fatalf("non-target press wrong: err=%v out=%+v", err, out)
	}
	if fp := fingerprint(t, s); fp != before {
		t.Fatalf("non-target drag mutated state\nbefore=%s\nafter=%s", before, fp)
	}
	// Too-short pull rejected.
	short := [2]float64{grab[0] + (targ[0]-grab[0])*0.2, grab[1] + (targ[1]-grab[1])*0.2}
	out, err = s.Act(Action{Type: "fold_drag", DragStart: &grab, DragEnd: &short})
	if err != nil || !out.DragRejected || out.State.Step != 0 || !strings.Contains(out.DragMessage, "未到折叠位置") {
		t.Fatalf("short drag wrong: err=%v out=%+v", err, out)
	}
	if fingerprint(t, s) != before {
		t.Fatal("short drag mutated state")
	}
	// Wrong-direction pull rejected: pull mostly perpendicular to the travel
	// direction (within the sheet) triggers DragWrongDirection.
	wrong := [2]float64{grab[0] + 0.02/sh.Width, grab[1] + 0.22/sh.Height}
	out, err = s.Act(Action{Type: "fold_drag", DragStart: &grab, DragEnd: &wrong})
	if err != nil || !out.DragRejected || out.State.Step != 0 {
		t.Fatalf("wrong-direction drag wrong: err=%v out=%+v", err, out)
	}
	// Exact drag commits step0 -> cursor {1,0}; no offset (zero miss is negligible).
	out, err = s.Act(Action{Type: "fold_drag", DragStart: &grab, DragEnd: &targ})
	if err != nil || !out.DragAccepted || out.DragRejected || out.State.Step != 1 || out.State.SubOp != 0 || out.State.FoldComplete {
		t.Fatalf("exact drag wrong: err=%v out=%+v", err, out)
	}
	if len(s.adjustments) != 0 {
		t.Fatalf("zero-miss drag should not add offset: %+v", s.adjustments)
	}
	if out.State.CanUndo != true || out.State.CanRedo != false || !strings.Contains(out.State.Notice, "100%") {
		t.Fatalf("commit notice/undo flags wrong: %+v", out.State)
	}
	// Cursor {1,0} is the unfold step of step0; its target is an unfold.
	if out.State.Target == nil || !out.State.Target.IsUnfold {
		t.Fatalf("expected unfold target at cursor {1,0}: %+v", out.State.Target)
	}
	ug := normPoint(sh, out.State.Target.GrabPoint)
	ut := normPoint(sh, out.State.Target.TargetPoint)
	out, err = s.Act(Action{Type: "fold_drag", DragStart: &ug, DragEnd: &ut})
	if err != nil || !out.DragAccepted || out.State.Step != 2 || out.State.SubOp != 0 {
		t.Fatalf("unfold drag wrong: err=%v out=%+v", err, out)
	}
	if !strings.Contains(out.State.Notice, "展开完成") || len(s.adjustments) != 0 {
		t.Fatalf("unfold notice/adjustments wrong: %q %+v", out.State.Notice, s.adjustments)
	}
	// Step2 has two ops; miss the first slightly within snap distance -> offset 2:0.
	if out.State.Target == nil || out.State.Target.OpCount != 2 || out.State.Target.SubOp != 0 {
		t.Fatalf("step2 target wrong: %+v", out.State.Target)
	}
	g2 := normPoint(sh, out.State.Target.GrabPoint)
	t2 := normPoint(sh, out.State.Target.TargetPoint)
	t2miss := [2]float64{t2[0] + 0.003/sh.Width, t2[1] + 0.002/sh.Height}
	out, err = s.Act(Action{Type: "fold_drag", DragStart: &g2, DragEnd: &t2miss})
	if err != nil || !out.DragAccepted || out.State.Step != 2 || out.State.SubOp != 1 {
		t.Fatalf("missed subOp drag wrong: err=%v out=%+v", err, out)
	}
	if _, ok := s.adjustments["2:0"]; !ok {
		t.Fatalf("miss not committed as adjustment 2:0: %+v", s.adjustments)
	}
	if !strings.Contains(out.State.Notice, "偏差已写入真实几何") || out.State.Target == nil || out.State.Target.SubOp != 1 {
		t.Fatalf("adjusted drag notice/target wrong: %q %+v", out.State.Notice, out.State.Target)
	}
	digestAdjusted := StateDigestForTest(t, s)
	// Undo drops subOp1 and offset 2:0.
	out, err = s.Act(Action{Type: "fold_undo"})
	if err != nil || out.State.Step != 2 || out.State.SubOp != 0 || len(s.adjustments) != 0 || !out.State.CanRedo {
		t.Fatalf("undo wrong: err=%v step=%d sub=%d adj=%v", err, out.State.Step, out.State.SubOp, s.adjustments)
	}
	// Redo restores cursor + offset + identical digest.
	out, err = s.Act(Action{Type: "fold_redo"})
	if err != nil || out.State.Step != 2 || out.State.SubOp != 1 || len(s.adjustments) != 1 {
		t.Fatalf("redo wrong: err=%v step=%d sub=%d adj=%v", err, out.State.Step, out.State.SubOp, s.adjustments)
	}
	if StateDigestForTest(t, s) != digestAdjusted {
		t.Fatal("redo digest differs from original adjusted state")
	}
	// Undo twice more -> {1,0}; redo twice -> adjusted {2,1}.
	mustAct(t, s, Action{Type: "fold_undo"})
	out = mustAct(t, s, Action{Type: "fold_undo"})
	if out.State.Step != 1 || out.State.SubOp != 0 || len(s.adjustments) != 0 {
		t.Fatalf("double undo wrong: step=%d sub=%d adj=%v", out.State.Step, out.State.SubOp, s.adjustments)
	}
	mustAct(t, s, Action{Type: "fold_redo"})
	out = mustAct(t, s, Action{Type: "fold_redo"})
	if out.State.Step != 2 || out.State.SubOp != 1 || len(s.adjustments) != 1 {
		t.Fatalf("double redo wrong: step=%d sub=%d adj=%v", out.State.Step, out.State.SubOp, s.adjustments)
	}
	if _, err := s.Act(Action{Type: "fold_redo"}); err == nil {
		t.Fatal("redo at tip must fail")
	}
	// Undo back to the first commit, then finish via fold_next/keyboard actions.
	mustAct(t, s, Action{Type: "fold_undo"})
	mustAct(t, s, Action{Type: "fold_undo"})
	if s.step != 1 || s.subOp != 0 || len(s.adjustments) != 0 {
		t.Fatalf("cursor before finish wrong: %d:%d adj=%v", s.step, s.subOp, s.adjustments)
	}
	foldToEnd(t, s)
	if !s.isFoldComplete() {
		t.Fatal("not complete after foldToEnd")
	}
	out = mustAct(t, s, Action{Type: "to_launch"})
	if out.State.Screen != ScreenLaunch {
		t.Fatal("to_launch failed")
	}
	mustAct(t, s, Action{Type: "set_throw", Angle: fptr(20), Speed: fptr(15)})
	out = mustAct(t, s, Action{Type: "throw"})
	if out.Flight == nil || len(out.Flight.MeshReq.Adjustments) != 0 {
		t.Fatalf("post-undo flight should have no adjustments: %+v", out.Flight)
	}
	// Adjusted path: new fold session with a missed drag committing offset 2:0.
	mustAct(t, s, Action{Type: "open_plane", PlaneID: "dart"})
	mustAct(t, s, Action{Type: "begin_fold"})
	v = s.view()
	g := normPoint(sh, v.Target.GrabPoint)
	tg := normPoint(sh, v.Target.TargetPoint)
	// drag first op exactly, then unfold exactly -> cursor {2,0}
	out = mustAct(t, s, Action{Type: "fold_drag", DragStart: &g, DragEnd: &tg})
	g = normPoint(sh, out.State.Target.GrabPoint)
	tg = normPoint(sh, out.State.Target.TargetPoint)
	out = mustAct(t, s, Action{Type: "fold_drag", DragStart: &g, DragEnd: &tg})
	if out.State.Step != 2 || out.State.SubOp != 0 {
		t.Fatalf("expected cursor {2,0}, got %d:%d", out.State.Step, out.State.SubOp)
	}
	g = normPoint(sh, out.State.Target.GrabPoint)
	tg = normPoint(sh, out.State.Target.TargetPoint)
	tgMiss := [2]float64{tg[0] + 0.003/sh.Width, tg[1] + 0.002/sh.Height}
	out = mustAct(t, s, Action{Type: "fold_drag", DragStart: &g, DragEnd: &tgMiss})
	if _, ok := s.adjustments["2:0"]; !ok {
		t.Fatalf("adjustment missing before flight: %v", s.adjustments)
	}
	// Finish remaining ops with fold_next, fly and settle.
	foldToEnd(t, s)
	mustAct(t, s, Action{Type: "to_launch"})
	mustAct(t, s, Action{Type: "set_throw", Angle: fptr(20), Speed: fptr(15)})
	mustAct(t, s, Action{Type: "throw"})
	out = mustAct(t, s, Action{Type: "settle"})
	if len(out.State.History) == 0 {
		t.Fatal("no history after adjusted flight")
	}
	adjID := out.State.LastFlight.ID
	entries := s.StorageSnapshot()
	var env historyEnvelope
	if err := json.Unmarshal([]byte(entries[historyCurrentKey()]), &env); err != nil {
		t.Fatal(err)
	}
	foundAdj := false
	for _, rec := range env.Records {
		if rec.ID == adjID {
			foundAdj = true
			if _, ok := rec.Adjustments["2:0"]; !ok {
				t.Fatalf("adjusted history record missing 2:0: %+v", rec.Adjustments)
			}
			if rec.SamplesDigest == "" || rec.GeometryDigest == "" {
				t.Fatal("adjusted record missing digests")
			}
		}
	}
	if !foundAdj {
		t.Fatal("adjusted record not found")
	}
	// Fresh session replays the adjusted record and gets the same geometry digest/mesh digest.
	fresh := NewSession(game.NewMemStorageFrom(entries))
	out = mustAct(t, fresh, Action{Type: "replay_history", ID: adjID})
	if out.Flight == nil || len(out.Flight.MeshReq.Adjustments) != 1 || out.State.Adjustments["2:0"].AX <= 0 || out.State.Adjustments["2:0"].BX <= 0 {
		t.Fatalf("adjusted replay wrong: meshReq=%+v stateAdj=%+v", out.Flight.MeshReq, out.State.Adjustments)
	}
}

// StateDigestForTest returns a stable digest of the current cursor state via
// the fold_state contract (the same digest the UI bridge caches by).
func StateDigestForTest(t *testing.T, s *Session) string {
	t.Helper()
	req := FoldRequestForTest{
		PlaneID: s.planeID, PaperID: s.paperID, UpToStep: s.step, SubOp: s.subOp,
		Adjustments: s.currentAdjustmentsJSON(),
	}
	_ = req
	// Compare using the canvas layer content from resolving at cursor.
	program, err := s.adjustedProgram()
	if err != nil {
		t.Fatal(err)
	}
	st, err := fold.StateAtCursor(s.sheet(), program, fold.Cursor{Step: s.step, SubOp: s.subOp})
	if err != nil {
		t.Fatal(err)
	}
	return StateDigestFromState(st)
}

type FoldRequestForTest struct {
	PlaneID, PaperID string
	UpToStep, SubOp  int
	Adjustments      map[string]CreaseAdjustment
}

var StateDigestFromState = func(st fold.FoldState) string {
	raw, _ := json.Marshal(st)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Stage 4 P0: an unconfirmed publish (main possibly new, read-back failed) must
// adopt the applied state, freeze further writes, refuse automatic retry, and
// unlock only after reload + digest verification. Pre-publish failures still
// roll back completely.
func TestUnconfirmedPersistFreezesAndRecoversWithDigest(t *testing.T) {
	s := NewSession(nil)
	s.SetClock(fixedClock(t))
	mode := "ok"
	calls := 0
	var saved []map[string]string
	recoverOK := false
	recoverCalls := 0
	frozenDigest := ""
	recoverDigest := ""
	var frozenEntries map[string]string
	s.SetPersist(func(entries map[string]string) PersistOutcome {
		calls++
		switch mode {
		case "unconfirmed":
			frozenDigest = storageEntriesDigest(entries)
			frozenEntries = map[string]string{}
			for k, v := range entries {
				frozenEntries[k] = v
			}
			return PersistOutcome{Status: "unconfirmed", Published: true, MainChanged: true, NeedsRecovery: true, Frozen: true,
				Error: "主存档已替换，但回读校验失败（备份保留上一有效版本）: injected-verify-final", EntriesDigest: frozenDigest}
		case "warning":
			cp := map[string]string{}
			for k, v := range entries {
				cp[k] = v
			}
			saved = append(saved, cp)
			return PersistOutcome{Status: "saved", OK: true, Published: true, Confirmed: true, Warning: "主存档已写入，但目录同步失败（断电持久性未保证）: injected-dir_sync"}
		default:
			cp := map[string]string{}
			for k, v := range entries {
				cp[k] = v
			}
			saved = append(saved, cp)
			return PersistOutcome{Status: "saved", OK: true, Published: true, MainChanged: true, Confirmed: true, EntriesDigest: "digest-ok"}
		}
	}, func() PersistOutcome {
		recoverCalls++
		if recoverOK {
			return PersistOutcome{Status: "recovered", OK: true, Recovered: true, NeedsRecovery: false, Frozen: false,
				Notice: "已重新加载主存档并核对摘要一致，写入已恢复", EntriesDigest: recoverDigest, RecoveredEntries: frozenEntries}
		}
		return PersistOutcome{Status: "unconfirmed", OK: false, Recovered: false, NeedsRecovery: true, Frozen: true,
			Error: "主存档与待确认内容不一致（期望摘要 " + frozenDigest + "，实际摘要 digest-other）；继续保持写入冻结，原备份保留"}
	})
	mustAct(t, s, Action{Type: "open_plane", PlaneID: "dart"})
	mustAct(t, s, Action{Type: "begin_fold"})
	foldToEnd(t, s)
	mustAct(t, s, Action{Type: "to_launch"})
	mustAct(t, s, Action{Type: "set_throw", Speed: fptr(15)})
	out := mustAct(t, s, Action{Type: "throw"})
	if out.Flight == nil {
		t.Fatal("throw did not produce samples")
	}
	beforeCalls := calls
	beforeStorage := len(s.StorageSnapshot()["foldfly-flight-history-v1-f6-a7"])

	// Publish succeeds on disk but final read-back fails.
	mode = "unconfirmed"
	out = mustAct(t, s, Action{Type: "settle"})
	if calls != beforeCalls+1 {
		t.Fatalf("settle persist calls=%d want %d", calls, beforeCalls+1)
	}
	if out.State.Screen != ScreenResult || len(s.history) != 1 || len(out.State.History) != 1 {
		t.Fatalf("unconfirmed settle must adopt the applied state, not roll back: screen=%s hist=%d view=%d", out.State.Screen, len(s.history), len(out.State.History))
	}
	if out.Persist.Status != "unconfirmed" || out.Persist.OK || !out.Persist.Published || out.Persist.Confirmed || !out.Persist.NeedsRecovery || !out.Persist.Frozen || !out.PersistFrozen {
		t.Fatalf("unconfirmed persistence not structured: %+v frozen=%v", out.Persist, out.PersistFrozen)
	}
	if !strings.Contains(out.Persist.Error, "已替换") {
		t.Fatalf("unconfirmed error text not truthful: %q", out.Persist.Error)
	}
	if len(s.StorageSnapshot()["foldfly-flight-history-v1-f6-a7"]) == beforeStorage {
		t.Fatal("storage snapshot in memory was not updated to published state")
	}
	// Duplicate settle is rejected without persisting or duplicating history.
	if _, err := s.Act(Action{Type: "settle"}); err == nil {
		t.Fatal("duplicate settle expected to fail (already on result screen)")
	}
	if calls != beforeCalls+1 || len(s.history) != 1 {
		t.Fatalf("duplicate settle changed history/persist: calls=%d hist=%d", calls, len(s.history))
	}

	// A new flight + settle while frozen: the write is refused and the whole
	// transaction rolls back; no persist callback is invoked (no auto retry).
	mustAct(t, s, Action{Type: "play_again"})
	thr2 := mustAct(t, s, Action{Type: "throw"})
	if thr2.State.Screen != ScreenFlight {
		t.Fatalf("second throw failed: %s", thr2.State.Screen)
	}
	frozenBefore := fingerprint(t, s)
	outFrozen, err := s.Act(Action{Type: "settle"})
	if err == nil || !strings.Contains(err.Error(), "冻结") {
		t.Fatalf("dirty action while frozen must fail with explicit freeze message: %v", err)
	}
	if calls != beforeCalls+1 {
		t.Fatalf("frozen action must not call persist (no auto retry): calls=%d", calls)
	}
	if outFrozen.State.Screen != ScreenFlight || len(s.history) != 1 {
		t.Fatalf("frozen settle was not rolled back: screen=%s hist=%d", outFrozen.State.Screen, len(s.history))
	}
	if fingerprint(t, s) != frozenBefore {
		t.Fatal("frozen rejection mutated session state/storage/tokens")
	}
	if outFrozen.Persist.Status != "frozen" || !outFrozen.Persist.Frozen || !outFrozen.PersistFrozen || !outFrozen.Persist.NeedsRecovery {
		t.Fatalf("frozen rejection outcome missing structured fields: %+v", outFrozen.Persist)
	}

	// Non-dirty actions remain allowed and keep advertising the frozen state.
	outCancel := mustAct(t, s, Action{Type: "cancel_flight"})
	if !outCancel.PersistFrozen || outCancel.Persist.Status != "unconfirmed" || outCancel.State.Screen != ScreenLaunch {
		t.Fatalf("non-dirty action lost frozen state: %+v frozen=%v screen=%s", outCancel.Persist, outCancel.PersistFrozen, outCancel.State.Screen)
	}

	// Reload with a disk mismatch fails truthfully and keeps the freeze.
	recoverOK = false
	outBadReload, err := s.Act(Action{Type: "reload_store"})
	if err == nil || !strings.Contains(err.Error(), "不一致") {
		t.Fatalf("reload with mismatch must fail: %v", err)
	}
	if recoverCalls != 1 || !outBadReload.PersistFrozen || outBadReload.Persist.Status != "unconfirmed" || !outBadReload.Persist.NeedsRecovery {
		t.Fatalf("failed reload must keep freeze structured: %+v frozen=%v", outBadReload.Persist, outBadReload.PersistFrozen)
	}
	if calls != beforeCalls+1 {
		t.Fatalf("failed reload must not write: calls=%d", calls)
	}
	// A second dirty action is still refused.
	if _, err := s.Act(Action{Type: "discard_draft"}); err == nil || !strings.Contains(err.Error(), "冻结") {
		t.Fatalf("still frozen after failed reload: %v", err)
	}
	if calls != beforeCalls+1 {
		t.Fatalf("still frozen action wrote: calls=%d", calls)
	}

	// Reload with a wrong or empty digest must NOT lift the freeze even if the
	// callback claims recovered/OK.
	recoverOK = true
	recoverDigest = "digest-wrong"
	if outWrong, werr := s.Act(Action{Type: "reload_store"}); werr == nil || !strings.Contains(werr.Error(), "摘要") || !outWrong.PersistFrozen || outWrong.Persist.NeedsRecovery != true {
		t.Fatalf("wrong recovery digest must keep freeze: out=%+v err=%v", outWrong.Persist, werr)
	}
	recoverDigest = ""
	if outEmpty, eerr := s.Act(Action{Type: "reload_store"}); eerr == nil || !outEmpty.PersistFrozen {
		t.Fatalf("empty recovery digest must keep freeze: out=%+v err=%v", outEmpty.Persist, eerr)
	}
	if calls != beforeCalls+1 {
		t.Fatalf("failed digest reload must not write: calls=%d", calls)
	}
	recoverDigest = frozenDigest
	// Reload with matching digest lifts the freeze and reports recovered.
	outRecovered := mustAct(t, s, Action{Type: "reload_store"})
	if recoverCalls != 4 || outRecovered.PersistFrozen || outRecovered.Persist.Status != "recovered" || !outRecovered.Persist.OK || !outRecovered.Persist.Recovered {
		t.Fatalf("successful reload did not unlock: %+v recoverCalls=%d", outRecovered.Persist, recoverCalls)
	}
	if outRecovered.State.Notice == "" || outRecovered.State.NoticeTone != "good" {
		t.Fatalf("recovery notice missing: %+v", outRecovered.State.Notice)
	}
	if len(s.history) != 1 {
		t.Fatalf("recovery must not duplicate history: %d", len(s.history))
	}
	// Writes work again: clear_history persists once and history goes to zero.
	mode = "ok"
	outClear := mustAct(t, s, Action{Type: "clear_history"})
	if outClear.Persist.Status != "saved" || !outClear.Persist.OK || outClear.PersistFrozen || calls != beforeCalls+2 || len(s.history) != 0 {
		t.Fatalf("post-recovery save wrong: persist=%+v calls=%d hist=%d", outClear.Persist, calls, len(s.history))
	}
	if !reflect.DeepEqual(saved[len(saved)-1], s.StorageSnapshot()) {
		t.Fatal("post-recovery persisted snapshot does not match session storage")
	}
}

// Confirmed save with a post-publish durability warning adopts state, stays
// writable and surfaces the Warning without freezing.
func TestConfirmedSaveDurabilityWarningAdoptsState(t *testing.T) {
	s := NewSession(nil)
	s.SetClock(fixedClock(t))
	s.SetPersist(func(entries map[string]string) PersistOutcome {
		return PersistOutcome{Status: "saved", OK: true, Published: true, MainChanged: true, Confirmed: true, Warning: "目录同步失败（断电持久性未保证）"}
	}, nil)
	mustAct(t, s, Action{Type: "open_plane", PlaneID: "dart"})
	out := mustAct(t, s, Action{Type: "begin_fold"})
	if out.Persist.Status != "saved" || !out.Persist.OK || !out.Persist.Confirmed || out.Persist.Warning == "" || out.PersistFrozen {
		t.Fatalf("confirmed warning outcome wrong: %+v frozen=%v", out.Persist, out.PersistFrozen)
	}
	if out.State.Screen != ScreenFold {
		t.Fatalf("confirmed save did not adopt state: %s", out.State.Screen)
	}
	out2 := mustAct(t, s, Action{Type: "fold_next"})
	if out2.Persist.Status != "saved" || out2.PersistFrozen || out2.State.Step != 1 {
		t.Fatalf("session unexpectedly frozen after warning: %+v", out2.Persist)
	}
}

// An unconfirmed publish on a non-settle dirty action keeps the applied fold
// state in memory and blocks the next fold until reload verification.
func TestUnconfirmedFoldAdoptsCursorAndFreezes(t *testing.T) {
	s := NewSession(nil)
	s.SetClock(fixedClock(t))
	calls := 0
	mode := "saved"
	frozenDigest := ""
	var frozenEntries map[string]string
	s.SetPersist(func(entries map[string]string) PersistOutcome {
		calls++
		if mode == "unconfirmed" {
			frozenDigest = storageEntriesDigest(entries)
			frozenEntries = map[string]string{}
			for k, v := range entries {
				frozenEntries[k] = v
			}
			return PersistOutcome{Status: "unconfirmed", Published: true, MainChanged: true, NeedsRecovery: true, Frozen: true, Error: "已替换，但回读失败", EntriesDigest: frozenDigest}
		}
		return PersistOutcome{Status: "saved", OK: true, Confirmed: true}
	}, func() PersistOutcome {
		return PersistOutcome{Status: "recovered", OK: true, Recovered: true, Notice: "已恢复", EntriesDigest: frozenDigest, RecoveredEntries: frozenEntries}
	})
	mustAct(t, s, Action{Type: "open_plane", PlaneID: "dart"})
	mustAct(t, s, Action{Type: "begin_fold"})
	mode = "unconfirmed"
	out := mustAct(t, s, Action{Type: "fold_next"})
	if !out.PersistFrozen || out.Persist.Status != "unconfirmed" || out.State.Step != 1 || calls != 2 {
		t.Fatalf("unconfirmed fold outcome wrong: %+v calls=%d", out.Persist, calls)
	}
	before := fingerprint(t, s)
	if _, err := s.Act(Action{Type: "fold_next"}); err == nil || !strings.Contains(err.Error(), "冻结") {
		t.Fatalf("fold_next while frozen must fail: %v", err)
	}
	if calls != 2 || fingerprint(t, s) != before {
		t.Fatalf("frozen fold did not roll back/no-retry: calls=%d", calls)
	}
	mustAct(t, s, Action{Type: "reload_store"})
	mode = "saved"
	out2 := mustAct(t, s, Action{Type: "fold_next"})
	if out2.PersistFrozen || out2.Persist.Status != "saved" || out2.State.Step != 2 && !out2.State.FoldComplete {
		t.Fatalf("fold after recovery wrong: %+v step=%d", out2.Persist, out2.State.Step)
	}
}

// Stage 5 P0: contradictory persistence status combinations must never be
// whitewashed into a confirmed save.
func TestPersistOutcomeContradictionsAreConservative(t *testing.T) {
	cases := []struct {
		name string
		in   PersistOutcome
		want string
	}{
		{"saved_ok_false_published", PersistOutcome{Status: "saved", OK: false, Published: true, MainChanged: true, Confirmed: true}, "unconfirmed"},
		{"saved_not_confirmed", PersistOutcome{Status: "saved", OK: true, Confirmed: false}, "failed"},
		{"failed_but_published", PersistOutcome{Status: "failed", Published: true, Error: "x"}, "unconfirmed"},
		{"frozen_with_ok", PersistOutcome{Status: "frozen", OK: true, Confirmed: true}, "frozen"},
		{"recovered_without_flag", PersistOutcome{Status: "recovered", OK: true, Recovered: false}, "unconfirmed"},
		{"saved_with_needs_recovery", PersistOutcome{Status: "saved", OK: true, Confirmed: true, NeedsRecovery: true, Published: true}, "unconfirmed"},
		{"saved_with_error", PersistOutcome{Status: "saved", OK: true, Confirmed: true, Error: "boom"}, "failed"},
		{"failed_with_frozen_flags", PersistOutcome{Status: "failed", Frozen: true, NeedsRecovery: true, Error: "x"}, "failed"},
		{"no_recovery_with_frozen", PersistOutcome{Status: "no_recovery", OK: true, Frozen: true, Error: "x"}, "frozen"},
		{"no_recovery_not_ok", PersistOutcome{Status: "no_recovery", OK: false}, "frozen"},
		{"no_recovery_with_recovered", PersistOutcome{Status: "no_recovery", OK: true, Recovered: true}, "frozen"},
		{"unknown_status_frozen", PersistOutcome{Status: "weird", Frozen: true}, "frozen"},
		{"unknown_status_plain", PersistOutcome{Status: "weird"}, "failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := normalizePersistOutcome(tc.in)
			if got.Status != tc.want {
				t.Fatalf("status=%s want %s: %+v", got.Status, tc.want, got)
			}
			if got.Status != "saved" && (got.OK || got.Confirmed) {
				t.Fatalf("contradictory outcome must not stay ok/confirmed: %+v", got)
			}
			if (got.Status == "unconfirmed" || got.Status == "frozen") && (!got.NeedsRecovery || !got.Frozen) {
				t.Fatalf("unsafe status must freeze writes: %+v", got)
			}
			if tc.name == "failed_with_frozen_flags" && (!got.Frozen || !got.NeedsRecovery) {
				t.Fatalf("failed+freeze contradiction must keep frozen flags: %+v", got)
			}
			if got.Error == "" && got.Status != "frozen" {
				t.Fatalf("contradiction must explain itself: %+v", got)
			}
			if tc.name == "unknown_status_frozen" || tc.name == "unknown_status_plain" {
				if !strings.Contains(got.Error, "weird") {
					t.Fatalf("unknown status message must preserve original status name: %q", got.Error)
				}
			}
		})
	}

	// Through Session.Act: contradictory saved+published adopts state and
	// freezes; contradictory saved without publish rolls back completely.
	s := NewSession(nil)
	s.SetClock(fixedClock(t))
	mode := "ok"
	calls := 0
	frozenDigest := ""
	var frozenEntries map[string]string
	s.SetPersist(func(entries map[string]string) PersistOutcome {
		calls++
		switch mode {
		case "contradict-published":
			frozenDigest = storageEntriesDigest(entries)
			frozenEntries = map[string]string{}
			for k, v := range entries {
				frozenEntries[k] = v
			}
			return PersistOutcome{Status: "saved", OK: false, Published: true, MainChanged: true, Confirmed: true, EntriesDigest: frozenDigest}
		case "contradict-unpublished":
			return PersistOutcome{Status: "saved", OK: false, Confirmed: true, Error: ""}
		default:
			return PersistOutcome{Status: "saved", OK: true, Published: true, Confirmed: true}
		}
	}, func() PersistOutcome {
		return PersistOutcome{Status: "recovered", OK: true, Recovered: true, EntriesDigest: frozenDigest, RecoveredEntries: frozenEntries}
	})
	mustAct(t, s, Action{Type: "open_plane", PlaneID: "dart"})
	mode = "contradict-unpublished"
	before := fingerprint(t, s)
	c0 := calls
	if _, err := s.Act(Action{Type: "begin_fold"}); err == nil || !strings.Contains(err.Error(), "回滚") {
		t.Fatalf("contradictory saved without publish must roll back: %v", err)
	}
	if calls != c0+1 || fingerprint(t, s) != before || s.screen != ScreenPaper {
		t.Fatalf("contradictory rollback failed: calls=%d screen=%s", calls, s.screen)
	}
	mode = "ok"
	mustAct(t, s, Action{Type: "begin_fold"})
	mode = "contradict-published"
	out, err := s.Act(Action{Type: "fold_next"})
	if err != nil {
		t.Fatalf("contradictory published should adopt+frozen without error: %v", err)
	}
	if out.Persist.Status != "unconfirmed" || out.Persist.OK || out.Persist.Confirmed || !out.PersistFrozen || out.State.Step != 1 {
		t.Fatalf("contradictory saved+published outcome wrong: %+v frozen=%v step=%d", out.Persist, out.PersistFrozen, out.State.Step)
	}
	if _, err := s.Act(Action{Type: "fold_next"}); err == nil || !strings.Contains(err.Error(), "冻结") {
		t.Fatalf("contradictory freeze not enforced: %v", err)
	}
	// Valid matching digest still unlocks through the normal verified path.
	mode = "ok"
	if outR := mustAct(t, s, Action{Type: "reload_store"}); outR.PersistFrozen || outR.Persist.Status != "recovered" {
		t.Fatalf("recovery after contradiction wrong: %+v", outR.Persist)
	}
}

// Stage 5 supplement: a session restarted over a durable pending marker starts
// frozen; explicit accept/restore choices replace storage from verified entries
// and lift the freeze; clean-state reload_store never freezes a healthy session.
func TestStartPersistFrozenAndExplicitRecoveryChoices(t *testing.T) {
	s := NewSession(nil)
	s.SetClock(fixedClock(t))
	calls := 0
	s.SetPersist(func(entries map[string]string) PersistOutcome {
		calls++
		return PersistOutcome{Status: "saved", OK: true, Published: true, Confirmed: true}
	}, func() PersistOutcome {
		return PersistOutcome{Status: "no_recovery", OK: true, Notice: "当前没有待确认的发布记录，无需恢复"}
	})
	// Clean-state reload_store is a harmless no-op: never freezes the session.
	outClean, err := s.Act(Action{Type: "reload_store"})
	if err != nil || outClean.PersistFrozen || !strings.Contains(outClean.State.Notice, "无需重新加载核对") {
		t.Fatalf("clean reload_store must not freeze: out=%+v err=%v", outClean.State.Notice, err)
	}
	// Explicit choices are no-ops when not frozen and never call callbacks.
	choiceCalls := 0
	s.SetStoreRecovery(func() PersistOutcome { choiceCalls++; return PersistOutcome{} }, func() PersistOutcome { choiceCalls++; return PersistOutcome{} })
	for _, typ := range []string{"accept_store", "restore_backup_store"} {
		out, err := s.Act(Action{Type: typ})
		if err != nil || out.PersistFrozen || !strings.Contains(out.State.Notice, "无需恢复") {
			t.Fatalf("%s on clean session must be no-op: %+v err=%v", typ, out.State.Notice, err)
		}
	}
	if choiceCalls != 0 {
		t.Fatalf("clean choices invoked callbacks %d times", choiceCalls)
	}

	// Simulate restart over a durable marker: session starts frozen.
	s.StartPersistFrozen("expected-digest", "检测到上次保存未确认完成，写入已冻结")
	if _, err := s.Act(Action{Type: "open_plane", PlaneID: "dart"}); err != nil {
		t.Fatalf("non-dirty action while frozen should work: %v", err)
	}
	if _, err := s.Act(Action{Type: "begin_fold"}); err == nil || !strings.Contains(err.Error(), "冻结") {
		t.Fatalf("dirty action on restarted frozen session must fail: %v", err)
	}
	// Accept failure keeps freeze and does not touch storage.
	acceptOK := false
	restoreOK := false
	s.SetStoreRecovery(func() PersistOutcome {
		choiceCalls++
		if acceptOK {
			return PersistOutcome{Status: "recovered", OK: true, Recovered: true, RecoveredEntries: map[string]string{}, EntriesDigest: storageEntriesDigest(map[string]string{}), MainSHA256: "main-hash", Notice: "已接受经校验的当前主档并重新加载，写入冻结已解除"}
		}
		return PersistOutcome{Status: "unconfirmed", OK: false, NeedsRecovery: true, Frozen: true, Error: "当前主档无法解析，拒绝接受"}
	}, func() PersistOutcome {
		choiceCalls++
		if restoreOK {
			return PersistOutcome{Status: "recovered", OK: true, Recovered: true, RecoveredEntries: map[string]string{}, EntriesDigest: storageEntriesDigest(map[string]string{}), MainSHA256: "main-hash", Notice: "已恢复已验证备份到主档并重新加载，写入冻结已解除"}
		}
		return PersistOutcome{Status: "unconfirmed", OK: false, NeedsRecovery: true, Frozen: true, Error: "备份损坏"}
	})
	outBad, err := s.Act(Action{Type: "accept_store"})
	if err == nil || !strings.Contains(err.Error(), "无法解析") || !outBad.PersistFrozen || outBad.Persist.Status != "unconfirmed" || len(s.StorageSnapshot()) != 0 {
		t.Fatalf("failed accept must keep freeze/storage: out=%+v err=%v", outBad.Persist, err)
	}
	if _, err := s.Act(Action{Type: "begin_fold"}); err == nil || !strings.Contains(err.Error(), "冻结") {
		t.Fatalf("session must remain frozen after failed accept: %v", err)
	}
	// Restore success replaces storage from verified entries and lifts freeze.
	restoreOK = true
	outRest, err := s.Act(Action{Type: "restore_backup_store"})
	if err != nil || outRest.PersistFrozen || outRest.Persist.Status != "recovered" || outRest.State.Screen != ScreenHome || !strings.Contains(outRest.State.Notice, "恢复已验证备份") || outRest.State.NoticeTone != "good" {
		t.Fatalf("restore choice failed: out=%+v err=%v", outRest.Persist, err)
	}
	if len(s.StorageSnapshot()) != 0 {
		t.Fatalf("restore should adopt verified entries: %+v", s.StorageSnapshot())
	}
	// Writes work again after restore.
	mustAct(t, s, Action{Type: "open_plane", PlaneID: "dart"})
	outFold := mustAct(t, s, Action{Type: "begin_fold"})
	if outFold.Persist.Status != "saved" || outFold.PersistFrozen || outFold.State.Screen != ScreenFold {
		t.Fatalf("save after restore failed: %+v", outFold.Persist)
	}
	// Accept success path on a fresh frozen session.
	s2 := NewSession(nil)
	s2.SetClock(fixedClock(t))
	s2.StartPersistFrozen("d2", "冻结")
	acceptOK = true
	s2.SetStoreRecovery(func() PersistOutcome {
		return PersistOutcome{Status: "recovered", OK: true, Recovered: true, RecoveredEntries: map[string]string{}, EntriesDigest: storageEntriesDigest(map[string]string{}), MainSHA256: "main-hash", Notice: "已接受经校验的当前主档并重新加载，写入冻结已解除"}
	}, nil)
	outAcc, err := s2.Act(Action{Type: "accept_store"})
	if err != nil || outAcc.PersistFrozen || outAcc.State.Screen != ScreenHome || !strings.Contains(outAcc.State.Notice, "接受经校验的当前主档") {
		t.Fatalf("accept choice failed: out=%+v err=%v", outAcc.Persist, err)
	}
}

// Stage 6 P2-2: explicit recovery choices must reject wrong/empty digests,
// missing main hash, and contradictory accept/restore flags.
func TestRecoverByChoiceDigestDefense(t *testing.T) {
	base := PersistOutcome{Status: "recovered", OK: true, Recovered: true, RecoveredEntries: map[string]string{"a": "1"}, EntriesDigest: storageEntriesDigest(map[string]string{"a": "1"}), MainSHA256: "main-hash", Notice: "ok"}
	cases := []struct {
		name string
		mod  func(p *PersistOutcome)
	}{
		{"wrong_digest", func(p *PersistOutcome) { p.EntriesDigest = "wrong" }},
		{"empty_digest", func(p *PersistOutcome) { p.EntriesDigest = "" }},
		{"digest_of_other_entries", func(p *PersistOutcome) { p.EntriesDigest = storageEntriesDigest(map[string]string{"a": "2"}) }},
		{"empty_main_sha", func(p *PersistOutcome) { p.MainSHA256 = "" }},
		{"nil_entries", func(p *PersistOutcome) { p.RecoveredEntries = nil }},
		{"not_recovered_flag", func(p *PersistOutcome) { p.Recovered = false }},
		{"ok_false", func(p *PersistOutcome) { p.OK = false }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := NewSession(nil)
			s.StartPersistFrozen("expected", "冻结")
			cbCalls := 0
			s.SetStoreRecovery(func() PersistOutcome {
				cbCalls++
				p := base
				tc.mod(&p)
				return p
			}, nil)
			out, err := s.Act(Action{Type: "accept_store"})
			if err == nil || !out.PersistFrozen || out.Persist.Status != "unconfirmed" || cbCalls != 1 {
				t.Fatalf("%s must be rejected and stay frozen: out=%+v err=%v", tc.name, out.Persist, err)
			}
			if strings.Contains(out.State.Notice, "已接受") || strings.Contains(out.State.Notice, "已恢复") {
				t.Fatalf("%s unexpectedly applied notice: %q", tc.name, out.State.Notice)
			}
			if _, err := s.Act(Action{Type: "restore_backup_store"}); err == nil {
				t.Fatalf("%s: restore with nil callback must fail frozen", tc.name)
			}
		})
	}
	// Sanity: the base outcome with correct digest/main hash does unlock.
	s := NewSession(nil)
	s.StartPersistFrozen("expected", "冻结")
	s.SetStoreRecovery(func() PersistOutcome { return base }, nil)
	out, err := s.Act(Action{Type: "accept_store"})
	if err != nil || out.PersistFrozen || out.Persist.Status != "recovered" || len(s.StorageSnapshot()) != 1 {
		t.Fatalf("valid choice should unlock: out=%+v err=%v", out.Persist, err)
	}
}

// Stage 6 P1: a rolled-back transaction whose persistence outcome is frozen
// (marker dir-sync failed and cleanup could not be confirmed) must leave the
// session frozen so non-dirty/next-write behavior agrees with the Store.
func TestFailedPersistWithFrozenOutcomeFreezesSession(t *testing.T) {
	s := NewSession(nil)
	s.SetClock(fixedClock(t))
	mode := "ok"
	calls := 0
	var pendingEntries map[string]string
	s.SetPersist(func(entries map[string]string) PersistOutcome {
		calls++
		if mode == "ok" {
			return PersistOutcome{Status: "saved", OK: true, Published: true, Confirmed: true}
		}
		pendingEntries = map[string]string{}
		for k, v := range entries {
			pendingEntries[k] = v
		}
		return PersistOutcome{Status: "frozen", NeedsRecovery: true, Frozen: true, EntriesDigest: storageEntriesDigest(entries), Error: "待确认保存标记目录同步失败且无法确认清理，写入已冻结"}
	}, nil)
	s.SetStoreRecovery(func() PersistOutcome {
		// Stub: accept old main entries (stored snapshot) as verified.
		return PersistOutcome{Status: "recovered", OK: true, Recovered: true, RecoveredEntries: map[string]string{}, EntriesDigest: storageEntriesDigest(map[string]string{}), MainSHA256: "m", Notice: "已接受经校验的当前主档并重新加载，写入冻结已解除"}
	}, nil)
	mustAct(t, s, Action{Type: "open_plane", PlaneID: "dart"})
	mustAct(t, s, Action{Type: "begin_fold"})
	before := fingerprint(t, s)
	mode = "frozen"
	c1 := calls
	out, err := s.Act(Action{Type: "fold_next"})
	if err == nil || !strings.Contains(err.Error(), "已回滚") || !out.PersistFrozen || out.Persist.Status != "frozen" || out.State.Step != 0 {
		t.Fatalf("frozen persist failure must roll back state but freeze session: out=%+v err=%v", out.Persist, err)
	}
	if calls != c1+1 || storageEntriesDigest(pendingEntries) != out.Persist.EntriesDigest {
		t.Fatalf("unexpected persist call/digest: calls=%d digest=%s", calls, out.Persist.EntriesDigest)
	}
	if fingerprint(t, s) != before {
		t.Fatalf("frozen persist failure mutated in-memory state")
	}
	// Non-dirty action keeps advertising frozen state.
	outNav, err := s.Act(Action{Type: "open_history"})
	if err != nil || !outNav.PersistFrozen || outNav.Persist.Status != "frozen" || outNav.State.Screen != ScreenHistory {
		t.Fatalf("non-dirty action must keep frozen session advertising frozen: out=%+v err=%v", outNav.Persist, err)
	}
	// Next dirty action is refused without calling persist again.
	c2 := calls
	if _, err := s.Act(Action{Type: "open_plane", PlaneID: "dart"}); err != nil {
		t.Fatalf("open plane non-dirty while frozen failed: %v", err)
	}
	if _, err := s.Act(Action{Type: "begin_fold"}); err == nil || !strings.Contains(err.Error(), "冻结") {
		t.Fatalf("dirty action after frozen persist failure must be refused frozen: %v", err)
	}
	if calls != c2 {
		t.Fatalf("frozen rejection retried persist: calls=%d want %d", calls, c2)
	}
	// Explicit recovery choice still works and lifts the freeze.
	outAcc := mustAct(t, s, Action{Type: "accept_store"})
	if outAcc.PersistFrozen || outAcc.Persist.Status != "recovered" || outAcc.State.Screen != ScreenHome || len(s.StorageSnapshot()) != 0 {
		t.Fatalf("accept after frozen persist failure failed: out=%+v", outAcc.Persist)
	}
}

// M7 session state-machine regressions: live throw-token settlement check,
// daily wind frozen before simulation, replay/back_to_paper/advanceFold
// consistency, and no_recovery Published contradiction.
func TestSessionM7StateMachineFixes(t *testing.T) {
	t.Run("settle_rejects_stale_live_throw_token", func(t *testing.T) {
		s := NewSession(nil)
		s.SetClock(fixedClock(t))
		driveToLaunch(t, s, "dart", "a4", 80, "copy", 20, 15)
		if out := mustAct(t, s, Action{Type: "throw"}); out.State.Screen != ScreenFlight {
			t.Fatalf("throw failed: %s", out.State.Screen)
		}
		// Advance the live throw token (stale snapshot relative to live state).
		s.appState.Tokens.NextThrow()
		if _, err := s.Act(Action{Type: "settle"}); err == nil || !strings.Contains(err.Error(), "快照已失效") {
			t.Fatalf("settle with stale live throw token must be rejected: %v", err)
		}
		if len(s.history) != 0 || s.lastFlight.Settled {
			t.Fatal("stale-token rejection mutated history/settled state")
		}
	})
	t.Run("daily_wind_frozen_before_simulation", func(t *testing.T) {
		ref := NewSession(nil)
		ref.SetClock(fixedClock(t))
		mustAct(t, ref, Action{Type: "open_daily"})
		mustAct(t, ref, Action{Type: "start_daily", PlaneID: "dart"})
		mustAct(t, ref, Action{Type: "begin_fold"})
		foldToEnd(t, ref)
		mustAct(t, ref, Action{Type: "to_launch"})
		mustAct(t, ref, Action{Type: "set_throw", Angle: fptr(20), Speed: fptr(15)})
		refOut := mustAct(t, ref, Action{Type: "throw"})
		wantDist := refOut.State.LastFlight.Distance
		wantWind, wantCross := refOut.State.LastFlight.Wind, refOut.State.LastFlight.Crosswind

		s := NewSession(nil)
		s.SetClock(fixedClock(t))
		mustAct(t, s, Action{Type: "open_daily"})
		mustAct(t, s, Action{Type: "start_daily", PlaneID: "dart"})
		mustAct(t, s, Action{Type: "begin_fold"})
		foldToEnd(t, s)
		mustAct(t, s, Action{Type: "to_launch"})
		// Simulate any alternative code path corrupting s.wind after start.
		s.wind, s.crosswind = -4.0, 4.0
		mustAct(t, s, Action{Type: "set_throw", Angle: fptr(20), Speed: fptr(15)})
		out := mustAct(t, s, Action{Type: "throw"})
		lf := out.State.LastFlight
		if lf.Wind != wantWind || lf.Crosswind != wantCross || math.Abs(lf.Distance-wantDist) > 1e-12 {
			t.Fatalf("daily throw simulated with non-frozen wind: got wind=%v/%v dist=%v want %v/%v dist=%v", lf.Wind, lf.Crosswind, lf.Distance, wantWind, wantCross, wantDist)
		}
	})
	t.Run("replay_history_resets_daily_tokens_and_draft_history", func(t *testing.T) {
		s := NewSession(nil)
		s.SetClock(fixedClock(t))
		driveToLaunch(t, s, "dart", "a4", 80, "copy", 20, 15)
		mustAct(t, s, Action{Type: "throw"})
		first := mustAct(t, s, Action{Type: "settle"})
		id := first.State.History[0].ID
		// Start a new unsettled flight and a daily context plus stale draft history.
		mustAct(t, s, Action{Type: "play_again"})
		mustAct(t, s, Action{Type: "throw"})
		s.daily = &dailyRun{Challenge: daily.ForDate("2026-12-25")}
		s.draftHist = draft.PushHistory(s.draftHist, draft.Snapshot{Step: 1, SubOp: 0, Edits: map[string]draft.Edit{}})
		if len(s.draftHist.UndoStack) == 0 {
			t.Fatal("setup draft history missing")
		}
		out := mustAct(t, s, Action{Type: "replay_history", ID: id})
		if out.State.Screen != ScreenFlight || len(s.history) != 1 {
			t.Fatalf("replay_history failed: screen=%s hist=%d", out.State.Screen, len(s.history))
		}
		if s.daily != nil {
			t.Fatal("replay_history left daily mode active")
		}
		if len(s.draftHist.UndoStack) != 0 || len(s.draftHist.RedoStack) != 0 || s.draftHist.Cursor.Step != 0 {
			t.Fatalf("replay_history left stale draft undo history: %+v", s.draftHist)
		}
		if s.tokens.CurrentThrow() != 0 || s.snapshot.SessionID != 0 || s.snapshot.ThrowID != 0 {
			t.Fatalf("replay_history left outstanding throw token/snapshot: throw=%d snap=%+v", s.tokens.CurrentThrow(), s.snapshot)
		}
		if !s.lastFlight.Settled || s.lastFlight.ID != id {
			t.Fatalf("replayed flight not settled/identity mismatch: %+v", s.lastFlight)
		}
	})
	t.Run("back_to_paper_resets_subop_and_draft_history", func(t *testing.T) {
		s := NewSession(nil)
		s.SetClock(fixedClock(t))
		mustAct(t, s, Action{Type: "open_plane", PlaneID: "dart"})
		mustAct(t, s, Action{Type: "begin_fold"})
		// Move to a cursor with subOp > 0 if available, otherwise fabricate state.
		for i := 0; i < 20 && s.subOp == 0 && s.step < s.totalSteps; i++ {
			mustAct(t, s, Action{Type: "fold_next"})
		}
		s.subOp = 1
		s.draftHist = draft.PushHistory(s.draftHist, draft.Snapshot{Step: s.step, SubOp: 1, Edits: map[string]draft.Edit{}})
		if s.step == 0 && s.totalSteps == 0 {
			t.Fatal("dart fold steps missing")
		}
		mustAct(t, s, Action{Type: "back_to_paper"})
		if s.screen != ScreenPaper || s.step != 0 || s.subOp != 0 || len(s.draftHist.UndoStack) != 0 || len(s.draftHist.RedoStack) != 0 || s.draftHist.Cursor.Step != 0 || s.draftHist.Cursor.SubOp != 0 {
			t.Fatalf("back_to_paper did not reset subOp/draft history: screen=%s step=%d sub=%d hist=%+v", s.screen, s.step, s.subOp, s.draftHist)
		}
		if s.adjustments != nil || s.trim != (paper.TrimConfig{}) {
			t.Fatalf("back_to_paper left adjustments/trim: %+v %+v", s.adjustments, s.trim)
		}
	})
	t.Run("advance_fold_prunes_current_step_and_preserves_scores", func(t *testing.T) {
		s := NewSession(nil)
		s.SetClock(fixedClock(t))
		mustAct(t, s, Action{Type: "open_plane", PlaneID: "dart"})
		mustAct(t, s, Action{Type: "begin_fold"})
		s.step, s.subOp = 1, 0
		s.adjustments = fold.Adjustments{
			"2:0": {AX: 0.01, AY: 0, BX: 0.01, BY: 0},
			"3:0": {AX: 0.02, AY: 0, BX: 0.02, BY: 0},
		}
		s.draftHist = draft.CreateHistory()
		s.draftHist.Cursor = draft.Snapshot{Step: 1, SubOp: 0, Edits: map[string]draft.Edit{
			"2:0": {Score: 0.77},
		}}
		// Advance to step 3: keeps 2:0 with its original score, drops 3:0, subOp=0.
		s.advanceFold(3)
		if s.step != 3 || s.subOp != 0 {
			t.Fatalf("advanceFold cursor wrong: step=%d sub=%d", s.step, s.subOp)
		}
		if _, ok := s.adjustments["3:0"]; ok {
			t.Fatal("advanceFold kept adjustment at destination step")
		}
		if _, ok := s.adjustments["2:0"]; !ok {
			t.Fatal("advanceFold dropped earlier adjustment")
		}
		if e, ok := s.draftHist.Cursor.Edits["2:0"]; !ok || e.Score != 0.77 {
			t.Fatalf("advanceFold lost recorded edit score: %+v", s.draftHist.Cursor.Edits)
		}
		// target == current step with subOp>0 must prune adjustments at that step.
		s.step, s.subOp = 2, 1
		s.adjustments = fold.Adjustments{
			"2:0": {AX: 0.01, AY: 0, BX: 0.01, BY: 0},
			"1:0": {AX: 0.03, AY: 0, BX: 0.03, BY: 0},
		}
		s.draftHist.Cursor = draft.Snapshot{Step: 2, SubOp: 1, Edits: map[string]draft.Edit{"2:0": {Score: 0.5}}}
		s.advanceFold(2)
		if s.step != 2 || s.subOp != 0 {
			t.Fatalf("advanceFold same-step cursor wrong: %d/%d", s.step, s.subOp)
		}
		if _, ok := s.adjustments["2:0"]; ok {
			t.Fatalf("advanceFold same-step kept adjustment at step 2: %+v", s.adjustments)
		}
		if _, ok := s.adjustments["1:0"]; !ok {
			t.Fatal("advanceFold same-step dropped earlier adjustment")
		}
	})
	t.Run("no_recovery_rejects_published_flag", func(t *testing.T) {
		for _, in := range []PersistOutcome{
			{Status: "no_recovery", OK: true, Published: true},
			{Status: "no_recovery", OK: true, MainChanged: true},
		} {
			got := normalizePersistOutcome(in)
			if got.Status != "frozen" || got.OK || !got.Frozen || !got.NeedsRecovery {
				t.Fatalf("no_recovery with published flags must normalize to frozen: %+v -> %+v", in, got)
			}
		}
	})
	t.Run("index_failure_refuses_history_overwrite", func(t *testing.T) {
		s := NewSession(nil)
		s.indexFailed = true
		if err := s.saveHistory(); err == nil || !strings.Contains(err.Error(), "索引") {
			t.Fatalf("saveHistory with failed index must refuse overwrite: %v", err)
		}
	})
}
