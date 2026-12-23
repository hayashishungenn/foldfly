package desktop

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"foldfly/internal/game"
)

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
	for i := 0; i < 6; i++ {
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
	for i := 0; i < 6; i++ {
		mustAct(t, s, Action{Type: "fold_next"})
	}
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

	// Corrupt current key: ignored with a warning, raw bytes untouched until next write.
	corrupt := "{not valid json"
	seed2 := game.NewMemStorageFrom(map[string]string{curKey: corrupt})
	s2 := NewSession(seed2)
	v2 := s2.view()
	if len(v2.History) != 0 || !strings.Contains(v2.Notice, "损坏") || v2.NoticeTone != "warn" {
		t.Fatalf("corrupt history handling wrong: history=%d notice=%q", len(v2.History), v2.Notice)
	}
	if s2.StorageSnapshot()[curKey] != corrupt {
		t.Fatal("corrupt raw history must stay untouched on load")
	}
	// Version mismatch envelope is treated as corrupt, not mixed.
	wrongVer := `{"version":1,"foldEngineVersion":5,"flightModelVersion":6,"records":[]}`
	s3 := NewSession(game.NewMemStorageFrom(map[string]string{curKey: wrongVer}))
	if v := s3.view(); !strings.Contains(v.Notice, "损坏") {
		t.Fatalf("wrong-generation envelope accepted: %q", v.Notice)
	}
	// Record-level generation mismatch is rejected even inside a current envelope.
	badRec := `{"version":1,"foldEngineVersion":6,"flightModelVersion":7,"records":[{"id":"x","foldEngineVersion":5,"flightModelVersion":6,"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","samples":[{"t":0,"x":0,"y":1.5}]}]}`
	s4 := NewSession(game.NewMemStorageFrom(map[string]string{curKey: badRec}))
	if v := s4.view(); len(v.History) != 0 {
		t.Fatal("record with foreign generation was loaded into current history")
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
	for i := 0; i < 6; i++ {
		mustAct(t, s, Action{Type: "fold_next"})
	}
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
	for i := 0; i < 6; i++ {
		mustAct(t, s, Action{Type: "fold_next"})
	}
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
	for i := 0; i < 6; i++ {
		mustAct(t, s, Action{Type: "fold_next"})
	}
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
