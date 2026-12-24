package desktop

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"foldfly/internal/game"
	"foldfly/internal/game/daily"
)

func fixedUTC(t *testing.T, rfc3339 string) func() time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339Nano, rfc3339)
	if err != nil {
		t.Fatal(err)
	}
	return func() time.Time { return at.UTC() }
}

func dailySettleOut(t *testing.T, s *Session, angle, speed float64) Outcome {
	t.Helper()
	mustAct(t, s, Action{Type: "set_throw", Angle: fptr(angle), Speed: fptr(speed)})
	mustAct(t, s, Action{Type: "throw"})
	return mustAct(t, s, Action{Type: "settle"})
}

func startDailySession(t *testing.T, now string) (*Session, *int, *[]map[string]string) {
	t.Helper()
	s := NewSession(nil)
	s.SetClock(fixedUTC(t, now))
	calls := 0
	var saved []map[string]string
	s.SetPersist(func(entries map[string]string) PersistOutcome {
		calls++
		cp := map[string]string{}
		for k, v := range entries {
			cp[k] = v
		}
		saved = append(saved, cp)
		return PersistOutcome{Status: "saved", OK: true, Published: true, MainChanged: true, Confirmed: true}
	}, nil)
	return s, &calls, &saved
}

func TestDailyFreezesWindAndScoresStartDateAcrossUTCMidnight(t *testing.T) {
	s := NewSession(nil)
	clock := fixedUTC(t, "2026-12-31T23:59:50Z")
	s.SetClock(clock)
	out := mustAct(t, s, Action{Type: "open_daily"})
	if out.State.Screen != ScreenDaily || out.State.DailyOffer == nil {
		t.Fatalf("open_daily failed: %+v", out.State)
	}
	offer := out.State.DailyOffer
	ch := daily.ForDate("2026-12-31")
	if offer.Date != "2026-12-31" || offer.Event != "accuracy" || offer.EventName != "落点精度赛" ||
		offer.Seed != ch.Seed || offer.RulesVersion != daily.RulesVersion ||
		offer.WindHead != ch.Wind.Head || offer.WindCross != ch.Wind.Cross ||
		offer.TargetLine != 11 || offer.Target != 11 || offer.Unit != "m" || !offer.LowerBetter {
		t.Fatalf("offer fields not from Go daily: %+v", offer)
	}
	if offer.WindText == "" || offer.RuleText == "" || offer.TargetText == "" || offer.BestDisplay != "暂无纪录" || offer.BestPresent {
		t.Fatalf("offer display strings missing: %+v", offer)
	}
	// Start the challenge: date/event/wind/target freeze now.
	out = mustAct(t, s, Action{Type: "start_daily", PlaneID: "dart"})
	if out.State.Screen != ScreenPaper || out.State.DailyRun == nil {
		t.Fatalf("start_daily failed: %+v", out.State)
	}
	run := out.State.DailyRun
	if run.Date != "2026-12-31" || run.Event != "accuracy" || run.TargetLine != 11 || run.WindHead != 2.0 || run.WindCross != -0.5 {
		t.Fatalf("frozen run wrong: %+v", run)
	}
	if out.State.Throw.Wind != 2.0 || out.State.Throw.Crosswind != -0.5 {
		t.Fatalf("throw wind not frozen at start: %+v", out.State.Throw)
	}
	mustAct(t, s, Action{Type: "begin_fold"})
	foldToEnd(t, s)
	mustAct(t, s, Action{Type: "to_launch"})
	// Wind and crosswind cannot be changed in a daily run; angle/speed still can.
	if _, err := s.Act(Action{Type: "set_throw", Wind: fptr(3.0)}); err == nil || !strings.Contains(err.Error(), "冻结") {
		t.Fatalf("changing daily wind must be rejected: %v", err)
	}
	if _, err := s.Act(Action{Type: "set_throw", Crosswind: fptr(0.0)}); err == nil || !strings.Contains(err.Error(), "冻结") {
		t.Fatalf("changing daily crosswind must be rejected: %v", err)
	}
	out = mustAct(t, s, Action{Type: "set_throw", Angle: fptr(20), Speed: fptr(15)})
	if out.State.Throw.Wind != 2.0 || out.State.Throw.Crosswind != -0.5 {
		t.Fatalf("allowed throw adjustment disturbed frozen wind: %+v", out.State.Throw)
	}
	out = mustAct(t, s, Action{Type: "throw"})
	if out.State.Screen != ScreenFlight || out.State.DailyRun == nil || !out.State.DailyRun.FlightPending {
		t.Fatalf("daily throw did not bind pending flight: %+v", out.State.DailyRun)
	}
	// Cross UTC midnight before settling: still credited to the start date.
	s.SetClock(fixedUTC(t, "2027-01-01T00:00:10Z"))
	out = mustAct(t, s, Action{Type: "settle"})
	res := out.State.DailyRun.Result
	if res == nil || !res.Scored || res.Date != "2026-12-31" || res.Event != "accuracy" || res.Unit != "m" {
		t.Fatalf("cross-midnight daily result wrong: %+v", res)
	}
	wantScore, err := daily.ScoreFor(ch, out.State.LastFlight.Landed, out.State.LastFlight.Distance, out.State.LastFlight.Duration, out.State.LastFlight.Drift)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(res.Score-wantScore) > 1e-12 || !res.NewBest || res.BestValue != math.Round(wantScore*1e4)/1e4 {
		t.Fatalf("daily score/best mismatch: got %+v want score %.6f", res, wantScore)
	}
	entries := s.StorageSnapshot()
	bestKey := daily.BestKey("2026-12-31")
	if entries[bestKey] == "" || entries[bestKey] != fmt.Sprintf("%.4f", math.Round(wantScore*1e4)/1e4) {
		t.Fatalf("best key %s not written correctly: %q", bestKey, entries[bestKey])
	}
	if entries[daily.BestKey("2027-01-01")] != "" {
		t.Fatalf("cross-midnight settle wrongly wrote next day's key")
	}
	if len(s.history) != 1 || s.history[0].DailyDate != "2026-12-31" || s.history[0].DailyEvent != "accuracy" || s.history[0].DailyRulesVersion != daily.RulesVersion || s.history[0].DailyScore != res.Score {
		t.Fatalf("daily history record metadata wrong: %+v", s.history)
	}
	if out.State.History[0].DailyDate != "2026-12-31" || out.State.History[0].DailyEvent != "accuracy" || out.State.History[0].DailyScore != res.Score {
		t.Fatalf("history summary missing daily metadata: %+v", out.State.History[0])
	}
	// Next-day switch: refresh/open now shows the new UTC day, old best preserved.
	out = mustAct(t, s, Action{Type: "open_daily"})
	if out.State.DailyOffer.Date != "2027-01-01" || out.State.DailyOffer.Event != "duration" || out.State.DailyOffer.BestPresent || out.State.DailyOffer.WindHead != 0.0 || out.State.DailyOffer.WindCross != -0.5 {
		t.Fatalf("next-day switch wrong: %+v", out.State.DailyOffer)
	}
	if s.StorageSnapshot()[bestKey] == "" {
		t.Fatal("next-day refresh lost previous day's best")
	}
}

func TestDailyThreeEventsBetterWorseAndZeroContract(t *testing.T) {
	cases := []struct {
		date    string
		event   string
		worse   [2]float64
		better  [2]float64
		first   [2]float64
		reverse bool // accuracy: lower is better
	}{
		{"2026-12-24", "duration", [2]float64{20, 10}, [2]float64{45, 25}, [2]float64{20, 15}, false},
		{"2026-12-25", "accuracy", [2]float64{20, 10}, [2]float64{20, 20}, [2]float64{20, 15}, true},
		{"2026-12-26", "distance", [2]float64{20, 10}, [2]float64{20, 20}, [2]float64{20, 15}, false},
	}
	for _, tc := range cases {
		t.Run(tc.date, func(t *testing.T) {
			s, calls, saved := startDailySession(t, tc.date+"T10:00:00Z")
			mustAct(t, s, Action{Type: "open_daily"})
			out := mustAct(t, s, Action{Type: "start_daily", PlaneID: "dart"})
			if out.State.DailyRun.Event != tc.event {
				t.Fatalf("event = %s, want %s", out.State.DailyRun.Event, tc.event)
			}
			if out.State.DailyRun.LowerBetter != tc.reverse {
				t.Fatalf("lowerBetter = %v, want %v", out.State.DailyRun.LowerBetter, tc.reverse)
			}
			// First attempt sets the best.
			mustAct(t, s, Action{Type: "begin_fold"})
			foldToEnd(t, s)
			mustAct(t, s, Action{Type: "to_launch"})
			out = dailySettleOut(t, s, tc.first[0], tc.first[1])
			r1 := out.State.DailyRun.Result
			if r1 == nil || !r1.Scored || !r1.NewBest || r1.BestValue != math.Round(r1.Score*1e4)/1e4 {
				t.Fatalf("first attempt result wrong: %+v", r1)
			}
			firstScore := r1.Score
			bestKey := daily.BestKey(tc.date)
			afterFirst := s.StorageSnapshot()[bestKey]
			if afterFirst != fmt.Sprintf("%.4f", math.Round(firstScore*1e4)/1e4) {
				t.Fatalf("stored best after first = %q", afterFirst)
			}
			callsAfterFirst := *calls
			// Second (worse) attempt: history grows, best and PB key stay, one atomic save.
			mustAct(t, s, Action{Type: "play_again"})
			out = dailySettleOut(t, s, tc.worse[0], tc.worse[1])
			r2 := out.State.DailyRun.Result
			firstRounded := math.Round(firstScore*1e4) / 1e4
			if r2 == nil || !r2.Scored || r2.NewBest || r2.BestValue != firstRounded || r2.BestRaw != afterFirst {
				t.Fatalf("worse attempt must not beat best: %+v first=%.4f", r2, firstScore)
			}
			if *calls != callsAfterFirst+1 {
				t.Fatalf("worse attempt persist calls=%d want %d (single atomic settle)", *calls, callsAfterFirst+1)
			}
			lastSaved := (*saved)[len(*saved)-1]
			if lastSaved[bestKey] != afterFirst {
				t.Fatalf("worse attempt changed persisted best: %q -> %q", afterFirst, lastSaved[bestKey])
			}
			if len(s.history) != 2 {
				t.Fatalf("history count after worse = %d", len(s.history))
			}
			if got := s.StorageSnapshot()[bestKey]; got != afterFirst {
				t.Fatalf("worse attempt overwrote best key: %q", got)
			}
			// Third (better) attempt updates best + PB and appends history in one save.
			mustAct(t, s, Action{Type: "play_again"})
			out = dailySettleOut(t, s, tc.better[0], tc.better[1])
			r3 := out.State.DailyRun.Result
			if r3 == nil || !r3.Scored || !r3.NewBest || !daily.IsBetter(tc.event, r3.Score, firstScore) || r3.BestValue != math.Round(r3.Score*1e4)/1e4 {
				t.Fatalf("better attempt did not update best: %+v first=%.4f", r3, r3.Score)
			}
			if *calls != callsAfterFirst+2 {
				t.Fatalf("better attempt persist calls=%d want %d", *calls, callsAfterFirst+2)
			}
			finalSaved := (*saved)[len(*saved)-1]
			if finalSaved[bestKey] != fmt.Sprintf("%.4f", r3.BestValue) || !strings.Contains(finalSaved[historyCurrentKey()], `"dailyDate":"`+tc.date+`"`) {
				t.Fatalf("final snapshot missing atomic history+PB: best=%q", finalSaved[bestKey])
			}
			if len(s.history) != 3 {
				t.Fatalf("history count after better = %d", len(s.history))
			}
		})
	}
}

func TestDailyZeroScoreContractAndCorruptArchive(t *testing.T) {
	// Zero score handling follows daily.DecideBest: a valid zero is stored as
	// 0.0000 and wins once; a later zero tie does not overwrite.
	s := NewSession(nil)
	s.SetClock(fixedUTC(t, "2026-12-26T10:00:00Z"))
	key := daily.BestKey("2026-12-26")
	// Pre-existing corrupt value is surfaced read-only and preserved even when
	// an older corrupt archive already occupies the base side key.
	if err := s.store.Set(key, "not-a-number"); err != nil {
		t.Fatal(err)
	}
	if err := s.store.Set(key+".corrupt", "older-corrupt"); err != nil {
		t.Fatal(err)
	}
	out := mustAct(t, s, Action{Type: "open_daily"})
	offer := out.State.DailyOffer
	if !offer.BestCorrupt || offer.BestPresent || offer.BestCorruptRaw != "not-a-number" || !strings.Contains(offer.BestDisplay, "损坏") {
		t.Fatalf("corrupt best not surfaced read-only: %+v", offer)
	}
	if s.StorageSnapshot()[key] != "not-a-number" || s.StorageSnapshot()[key+".corrupt"] != "older-corrupt" {
		t.Fatal("open_daily modified corrupt raw/archive before a valid result")
	}
	// Valid score replaces the corrupt best, archives the exact raw value under
	// a free side key and keeps the older archive untouched.
	mustAct(t, s, Action{Type: "start_daily", PlaneID: "dart"})
	mustAct(t, s, Action{Type: "begin_fold"})
	foldToEnd(t, s)
	mustAct(t, s, Action{Type: "to_launch"})
	out = dailySettleOut(t, s, 20, 15)
	res := out.State.DailyRun.Result
	if res == nil || !res.Scored || !res.NewBest || res.CorruptArchivedKey != key+".corrupt.1" {
		t.Fatalf("corrupt archive result wrong: %+v", res)
	}
	snap := s.StorageSnapshot()
	if snap[key+".corrupt"] != "older-corrupt" || snap[key+".corrupt.1"] != "not-a-number" {
		t.Fatalf("corrupt archive not preserved byte-for-byte: %q %q", snap[key+".corrupt"], snap[key+".corrupt.1"])
	}
	if snap[key] != fmt.Sprintf("%.4f", res.BestValue) {
		t.Fatalf("valid best not stored after corrupt replacement: %q", snap[key])
	}
	if !strings.Contains(res.Message, "已另存") {
		t.Fatalf("result message must mention preserved corrupt raw: %q", res.Message)
	}
	// A zero score settled directly through the daily scoring contract is valid
	// and stored once as 0.0000; a zero tie never overwrites.
	s2 := NewSession(nil)
	s2.SetClock(fixedUTC(t, "2026-12-26T10:00:00Z"))
	run := &dailyRun{Challenge: daily.ForDate("2026-12-26")}
	rec := &flightRecord{ID: "zero-flight", Landed: true, Distance: 0, Duration: 0.5, Drift: 0}
	// daily.ScoreFor rejects duration<=0? distance event only checks >=0, so zero distance is valid.
	dirty, err := s2.settleDailyFlight(run, rec)
	if err != nil || !dirty || run.Result == nil || !run.Result.Scored || run.Result.Score != 0 || !run.Result.NewBest || run.Result.BestValue != 0 {
		t.Fatalf("zero daily score contract wrong: dirty=%v err=%v res=%+v", dirty, err, run.Result)
	}
	if s2.store.Get(daily.BestKey("2026-12-26")) != "0.0000" {
		t.Fatalf("zero best stored as %q", s2.store.Get(daily.BestKey("2026-12-26")))
	}
	// Tie at zero: a second synthetic zero flight is valid, remembered in
	// history, but does not count as a new best or change the stored value.
	run.Result = nil
	rec2 := &flightRecord{ID: "zero-flight-2", CreatedAt: time.Now().UTC().Format(time.RFC3339Nano), Landed: true, Distance: 0, Duration: 0.5}
	if _, err := s2.settleDailyFlight(run, rec2); err != nil || run.Result == nil || !run.Result.Scored || run.Result.NewBest || run.Result.BestValue != 0 {
		t.Fatalf("zero tie contract wrong: %+v err=%v", run.Result, err)
	}
}

func TestDailyNotLandedCancelReplayNoRecord(t *testing.T) {
	// Non-landed daily settlement never writes history or PB.
	s := NewSession(nil)
	s.SetClock(fixedUTC(t, "2026-12-26T10:00:00Z"))
	mustAct(t, s, Action{Type: "open_daily"})
	mustAct(t, s, Action{Type: "start_daily", PlaneID: "dart"})
	rec := &flightRecord{ID: "not-landed", Landed: false, Distance: 12, Duration: 5, Drift: 0}
	run2 := &dailyRun{Challenge: daily.ForDate("2026-12-26"), FlightID: rec.ID}
	s.daily = run2
	dirty, err := s.settleDailyFlight(run2, rec)
	if err != nil || dirty || run2.Result == nil || run2.Result.Scored || len(s.history) != 0 || s.store.Get(daily.BestKey("2026-12-26")) != "" {
		t.Fatalf("not-landed daily must not write: dirty=%v err=%v res=%+v hist=%d pb=%q", dirty, err, run2.Result, len(s.history), s.store.Get(daily.BestKey("2026-12-26")))
	}
	if !strings.Contains(run2.Result.Message, "不计入") {
		t.Fatalf("not-landed message missing: %+v", run2.Result)
	}

	// Full flow: cancel writes nothing; replay and duplicate settle write nothing.
	calls := 0
	s2 := NewSession(nil)
	s2.SetClock(fixedUTC(t, "2026-12-26T10:00:00Z"))
	s2.SetPersist(func(entries map[string]string) PersistOutcome {
		calls++
		return PersistOutcome{Status: "saved", OK: true, Published: true, Confirmed: true}
	}, nil)
	mustAct(t, s2, Action{Type: "open_daily"})
	mustAct(t, s2, Action{Type: "start_daily", PlaneID: "dart"})
	mustAct(t, s2, Action{Type: "begin_fold"})
	foldToEnd(t, s2)
	mustAct(t, s2, Action{Type: "to_launch"})
	// cancel before settle: no history/PB, daily run stays active for another attempt.
	mustAct(t, s2, Action{Type: "set_throw", Angle: fptr(20), Speed: fptr(15)})
	mustAct(t, s2, Action{Type: "throw"})
	beforeCalls := calls
	outCancel := mustAct(t, s2, Action{Type: "cancel_flight"})
	if outCancel.State.Screen != ScreenLaunch || len(s2.history) != 0 || s2.store.Get(daily.BestKey("2026-12-26")) != "" {
		t.Fatalf("cancel wrote daily record: %+v", outCancel.State.Screen)
	}
	if calls != beforeCalls {
		t.Fatalf("cancel caused persist calls=%d want %d", calls, beforeCalls)
	}
	// Now a real throw + settle: history 1, PB set, calls+1.
	out := dailySettleOut(t, s2, 20, 15)
	if out.State.DailyRun == nil || out.State.DailyRun.Result == nil || !out.State.DailyRun.Result.NewBest {
		t.Fatalf("daily settle after cancel failed: %+v", out.State.DailyRun)
	}
	callsAfterSettle := calls
	pbAfterSettle := s2.store.Get(daily.BestKey("2026-12-26"))
	histKey := historyCurrentKey()
	// Duplicate settle (replay_last of the settled flight, then settle) does nothing.
	mustAct(t, s2, Action{Type: "replay_last"})
	outDup := mustAct(t, s2, Action{Type: "settle"})
	if outDup.State.Screen != ScreenResult || len(s2.history) != 1 || calls != callsAfterSettle {
		t.Fatalf("duplicate settle changed history/persist: hist=%d calls=%d", len(s2.history), calls)
	}
	if s2.store.Get(daily.BestKey("2026-12-26")) != pbAfterSettle {
		t.Fatal("duplicate settle changed PB")
	}
	// Replay a history record from the history screen (daily run abandoned):
	// replay + settle adds nothing and writes no PB.
	mustAct(t, s2, Action{Type: "open_history"})
	if s2.daily != nil {
		t.Fatal("open_history must leave daily run")
	}
	id := s2.history[0].ID
	outRep := mustAct(t, s2, Action{Type: "replay_history", ID: id})
	if outRep.State.Screen != ScreenFlight || outRep.Flight == nil {
		t.Fatalf("daily history replay failed: %+v", outRep.State)
	}
	beforeReplayCalls := calls
	beforeSnap := s2.StorageSnapshot()
	mustAct(t, s2, Action{Type: "settle"})
	if calls != beforeReplayCalls || len(s2.history) != 1 || s2.store.Get(daily.BestKey("2026-12-26")) != pbAfterSettle {
		t.Fatalf("replay+settle changed records: hist=%d calls=%d", len(s2.history), calls)
	}
	afterSnap := s2.StorageSnapshot()
	if len(afterSnap[histKey]) == 0 || len(afterSnap[histKey]) != len(beforeSnap[histKey]) {
		t.Fatal("replay+settle changed persisted history bytes")
	}
	// Free flight (separate mode) never touches the daily PB key.
	s3, calls3, _ := startDailySession(t, "2026-12-26T12:00:00Z")
	mustAct(t, s3, Action{Type: "open_plane", PlaneID: "dart"})
	mustAct(t, s3, Action{Type: "begin_fold"})
	foldToEnd(t, s3)
	mustAct(t, s3, Action{Type: "to_launch"})
	mustAct(t, s3, Action{Type: "set_throw", Angle: fptr(20), Speed: fptr(15), Wind: fptr(0), Crosswind: fptr(0)})
	mustAct(t, s3, Action{Type: "throw"})
	mustAct(t, s3, Action{Type: "settle"})
	if len(s3.history) != 1 || s3.history[0].DailyDate != "" || s3.store.Get(daily.BestKey("2026-12-26")) != "" {
		t.Fatalf("free flight leaked into daily state: hist=%+v pb=%q calls=%d", s3.history, s3.store.Get(daily.BestKey("2026-12-26")), *calls3)
	}
}

func TestDailySettlePersistenceFailureRollsBackAtomically(t *testing.T) {
	s := NewSession(nil)
	s.SetClock(fixedUTC(t, "2026-12-26T10:00:00Z"))
	fail := false
	calls := 0
	var saved []map[string]string
	s.SetPersist(func(entries map[string]string) PersistOutcome {
		calls++
		if fail {
			return PersistOutcome{Status: "failed", Error: "injected-daily-disk-full"}
		}
		cp := map[string]string{}
		for k, v := range entries {
			cp[k] = v
		}
		saved = append(saved, cp)
		return PersistOutcome{Status: "saved", OK: true, Published: true, Confirmed: true}
	}, nil)
	mustAct(t, s, Action{Type: "open_daily"})
	mustAct(t, s, Action{Type: "start_daily", PlaneID: "dart"})
	mustAct(t, s, Action{Type: "begin_fold"})
	foldToEnd(t, s)
	mustAct(t, s, Action{Type: "to_launch"})
	mustAct(t, s, Action{Type: "set_throw", Angle: fptr(20), Speed: fptr(15)})
	mustAct(t, s, Action{Type: "throw"})
	before := fingerprint(t, s)
	beforeCalls := calls
	fail = true
	_, err := s.Act(Action{Type: "settle"})
	if err == nil || !strings.Contains(err.Error(), "已回滚") || !strings.Contains(err.Error(), "injected-daily-disk-full") {
		t.Fatalf("daily settle persistence failure not truthful: %v", err)
	}
	fail = false
	if calls != beforeCalls+1 {
		t.Fatalf("failed daily settle persist calls=%d want %d", calls, beforeCalls+1)
	}
	if fingerprint(t, s) != before {
		t.Fatalf("failed daily settle did not roll back atomically:\nbefore=%s\nafter=%s", before, fingerprint(t, s))
	}
	key := daily.BestKey("2026-12-26")
	if s.store.Get(key) != "" || len(s.history) != 0 || s.lastFlight == nil || s.lastFlight.Settled {
		t.Fatalf("failed daily settle leaked PB/history/settled: pb=%q hist=%d", s.store.Get(key), len(s.history))
	}
	if len(saved) != beforeCalls {
		t.Fatalf("failed daily settle called persist with side effects: saved=%d", len(saved))
	}
	// Retry succeeds exactly once with history + PB in one snapshot.
	out, err := s.Act(Action{Type: "settle"})
	if err != nil || out.State.Screen != ScreenResult || len(s.history) != 1 || calls != beforeCalls+2 {
		t.Fatalf("daily settle retry wrong: err=%v calls=%d hist=%d", err, calls, len(s.history))
	}
	if len(saved) != beforeCalls+1 {
		t.Fatalf("retry saved %d snapshots", len(saved))
	}
	snap := saved[len(saved)-1]
	if snap[key] == "" || !reflect.DeepEqual(snap, s.StorageSnapshot()) {
		t.Fatalf("persisted daily snapshot missing PB/history match: key=%q", snap[key])
	}
}

func TestDailyCorruptHistoryQuarantined(t *testing.T) {
	// Build one valid daily record, then tamper its frozen wind so it no longer
	// matches the date's challenge. Loading must quarantine it as evidence
	// instead of trusting or re-scoring it, and a later save must carry the
	// original raw record forward untouched.
	s := NewSession(nil)
	s.SetClock(fixedUTC(t, "2026-12-26T10:00:00Z"))
	mustAct(t, s, Action{Type: "open_daily"})
	mustAct(t, s, Action{Type: "start_daily", PlaneID: "dart"})
	mustAct(t, s, Action{Type: "begin_fold"})
	foldToEnd(t, s)
	mustAct(t, s, Action{Type: "to_launch"})
	dailySettleOut(t, s, 20, 15)
	entries := s.StorageSnapshot()
	histKey := historyCurrentKey()
	var env map[string]json.RawMessage
	if err := json.Unmarshal([]byte(entries[histKey]), &env); err != nil {
		t.Fatal(err)
	}
	var recs []map[string]any
	if err := json.Unmarshal(env["records"], &recs); err != nil || len(recs) != 1 {
		t.Fatalf("history records invalid: %v len=%d", err, len(recs))
	}
	recs[0]["wind"] = -2.5 // date 2026-12-26 freezes wind 3.0
	tampered, err := json.Marshal(recs)
	if err != nil {
		t.Fatal(err)
	}
	env["records"] = tampered
	rawEnv, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	entries[histKey] = string(rawEnv)
	// The daily PB remains intact and separate from the quarantined history.
	loaded := NewSession(game.NewMemStorageFrom(entries))
	outView := loaded.View()
	if len(loaded.history) != 0 {
		t.Fatalf("tampered daily record must not remain active history: %+v", loaded.history)
	}
	if len(outView.History) != 1 || !outView.History[0].Invalid || !strings.Contains(outView.History[0].Reason, "风场") {
		t.Fatalf("tampered daily record must appear as read-only quarantined row: %+v", outView.History)
	}
	if !loaded.historyCorrupt {
		t.Fatalf("tampered daily record was not flagged corrupt")
	}
	if !strings.Contains(outView.Notice, "隔离") {
		t.Fatalf("corrupt history notice missing: %q", outView.Notice)
	}
	if len(loaded.quarantined) != 1 || !strings.Contains(string(loaded.quarantined[0].Raw), `"wind":-2.5`) || !strings.Contains(loaded.quarantined[0].Reason, "风场") {
		t.Fatalf("quarantined evidence does not preserve raw tampered record/reason: %+v", loaded.quarantined)
	}
	if loaded.StorageSnapshot()[histKey] != string(rawEnv) {
		t.Fatal("loading modified the tampered history bytes")
	}
	// Next save carries quarantined evidence forward unchanged; no PB re-score.
	var persisted map[string]string
	loaded.SetClock(fixedUTC(t, "2026-12-27T10:00:00Z"))
	loaded.SetPersist(func(e map[string]string) PersistOutcome {
		persisted = map[string]string{}
		for k, v := range e {
			persisted[k] = v
		}
		return PersistOutcome{Status: "saved", OK: true, Published: true, Confirmed: true}
	}, nil)
	mustAct(t, loaded, Action{Type: "clear_history"})
	if persisted[histKey] == "" || !strings.Contains(persisted[histKey], `"wind":-2.5`) || !strings.Contains(persisted[histKey], `"quarantinedRecords"`) || !strings.Contains(persisted[histKey], `"records":null`) {
		t.Fatalf("quarantined raw evidence not carried forward on save: %.400s", persisted[histKey])
	}
	if persisted[daily.BestKey("2026-12-26")] == "" {
		t.Fatal("quarantine load dropped the valid daily PB key")
	}
}

// TestDailyNumbersMatchWebWindReference verifies the Go daily seed/wind
// numbers against the JS Mulberry32 reference from src/game/winds.ts for the
// same seeds (generated by Node on 2026-12-24). The flight trajectory itself
// stays gated by the cross-platform golden/fixed-sample gates.
func TestDailyNumbersMatchWebWindReference(t *testing.T) {
	ref := map[string]struct {
		seed  uint32
		head  float64
		cross float64
	}{
		"2026-12-24": {316868977, 1.0, -2.5},
		"2026-12-25": {300091358, 2.0, -2.0},
		"2026-12-26": {283313739, 3.0, -2.0},
		"2026-12-31": {299944263, 2.0, -0.5},
		"2027-01-01": {2471458019, 0.0, -0.5},
	}
	for date, want := range ref {
		ch := daily.ForDate(date)
		if ch.Seed != want.seed || ch.Wind.Head != want.head || ch.Wind.Cross != want.cross {
			t.Fatalf("%s Go daily = seed %d wind %v/%v, want JS reference %+v", date, ch.Seed, ch.Wind.Head, ch.Wind.Cross, want)
		}
	}
}

// Stage 5 P1: tampered daily history fields must be quarantined with raw
// evidence preserved; score consistency is checked against the frozen
// challenge + flight summary, without re-scoring or overwriting PB.
func TestDailyRecordTamperMatrixQuarantined(t *testing.T) {
	s := NewSession(nil)
	s.SetClock(fixedUTC(t, "2026-12-26T10:00:00Z"))
	mustAct(t, s, Action{Type: "open_daily"})
	mustAct(t, s, Action{Type: "start_daily", PlaneID: "dart"})
	mustAct(t, s, Action{Type: "begin_fold"})
	foldToEnd(t, s)
	mustAct(t, s, Action{Type: "to_launch"})
	dailySettleOut(t, s, 20, 15)
	baseEntries := s.StorageSnapshot()
	histKey := historyCurrentKey()
	bestKey := daily.BestKey("2026-12-26")
	basePB := baseEntries[bestKey]
	if basePB == "" {
		t.Fatal("valid daily PB missing in fixture")
	}
	mutate := func(t *testing.T, fn func(rec map[string]any)) map[string]string {
		t.Helper()
		entries := map[string]string{}
		for k, v := range baseEntries {
			entries[k] = v
		}
		var env map[string]json.RawMessage
		if err := json.Unmarshal([]byte(entries[histKey]), &env); err != nil {
			t.Fatal(err)
		}
		var recs []map[string]any
		if err := json.Unmarshal(env["records"], &recs); err != nil || len(recs) != 1 {
			t.Fatalf("bad fixture history: %v len=%d", err, len(recs))
		}
		fn(recs[0])
		recRaw, err := json.Marshal(recs)
		if err != nil {
			t.Fatal(err)
		}
		env["records"] = recRaw
		rawEnv, err := json.Marshal(env)
		if err != nil {
			t.Fatal(err)
		}
		entries[histKey] = string(rawEnv)
		return entries
	}
	cases := []struct {
		name   string
		mutate func(rec map[string]any)
		reason string
	}{
		{"tampered_score", func(rec map[string]any) { rec["dailyScore"] = rec["dailyScore"].(float64) + 1.0 }, "分数与原始飞行不一致"},
		{"not_landed", func(rec map[string]any) { rec["landed"] = false }, "未着陆"},
		{"wrong_rules_version", func(rec map[string]any) { rec["dailyRulesVersion"] = 2 }, "规则版本不受支持"},
		{"wrong_wind", func(rec map[string]any) { rec["wind"] = -2.5 }, "风场与冻结日期不符"},
		{"wrong_event", func(rec map[string]any) { rec["dailyEvent"] = "duration" }, "事件与冻结日期不符"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			entries := mutate(t, tc.mutate)
			rawBefore := entries[histKey]
			loaded := NewSession(game.NewMemStorageFrom(entries))
			if len(loaded.history) != 0 {
				t.Fatalf("tampered daily record %s remained active: %+v", tc.name, loaded.history)
			}
			if len(loaded.quarantined) != 1 || !strings.Contains(loaded.quarantined[0].Reason, tc.reason) {
				t.Fatalf("quarantine reason missing %q: %+v", tc.reason, loaded.quarantined)
			}
			if len(loaded.quarantined[0].Raw) == 0 || !json.Valid(loaded.quarantined[0].Raw) {
				t.Fatalf("raw evidence not preserved as JSON: %+v", loaded.quarantined[0])
			}
			if loaded.StorageSnapshot()[histKey] != rawBefore {
				t.Fatal("loading tampered record rewrote raw history bytes")
			}
			if loaded.StorageSnapshot()[bestKey] != basePB {
				t.Fatal("quarantining history changed independent daily PB")
			}
			view := loaded.View()
			if len(view.History) != 1 || !view.History[0].Invalid || !strings.Contains(view.History[0].Reason, tc.reason) {
				t.Fatalf("view does not expose quarantined row: %+v", view.History)
			}
		})
	}
	// Sanity: unmodified fixture still loads as one valid replayable record.
	clean := NewSession(game.NewMemStorageFrom(baseEntries))
	if len(clean.history) != 1 || len(clean.quarantined) != 0 || clean.history[0].DailyScore == 0 {
		t.Fatalf("unmodified daily record should load cleanly: hist=%d quar=%d", len(clean.history), len(clean.quarantined))
	}
}

// Stage 5 P1 boundaries: score tolerance inside/outside, crosswind tamper,
// non-finite/negative score tampering, and normal old free-flight history
// compatibility (no daily fields).
func TestDailyRecordBoundaryToleranceCrosswindAndLegacyCompat(t *testing.T) {
	s := NewSession(nil)
	s.SetClock(fixedUTC(t, "2026-12-26T10:00:00Z"))
	mustAct(t, s, Action{Type: "open_daily"})
	mustAct(t, s, Action{Type: "start_daily", PlaneID: "dart"})
	mustAct(t, s, Action{Type: "begin_fold"})
	foldToEnd(t, s)
	mustAct(t, s, Action{Type: "to_launch"})
	dailySettleOut(t, s, 20, 15)
	baseEntries := s.StorageSnapshot()
	histKey := historyCurrentKey()
	bestKey := daily.BestKey("2026-12-26")
	basePB := baseEntries[bestKey]
	baseScore := s.history[0].DailyScore
	if baseScore <= 0 || basePB == "" {
		t.Fatalf("bad fixture score=%v pb=%q", baseScore, basePB)
	}
	mutate := func(t *testing.T, fn func(rec map[string]any)) map[string]string {
		t.Helper()
		entries := map[string]string{}
		for k, v := range baseEntries {
			entries[k] = v
		}
		var env map[string]json.RawMessage
		if err := json.Unmarshal([]byte(entries[histKey]), &env); err != nil {
			t.Fatal(err)
		}
		var recs []map[string]any
		if err := json.Unmarshal(env["records"], &recs); err != nil || len(recs) != 1 {
			t.Fatalf("bad fixture: %v len=%d", err, len(recs))
		}
		fn(recs[0])
		recRaw, err := json.Marshal(recs)
		if err != nil {
			t.Fatal(err)
		}
		env["records"] = recRaw
		rawEnv, err := json.Marshal(env)
		if err != nil {
			t.Fatal(err)
		}
		entries[histKey] = string(rawEnv)
		return entries
	}
	// Inside tolerance: loads cleanly as valid record; PB untouched.
	tol := 1e-9 * math.Max(1, math.Abs(baseScore))
	inside := mutate(t, func(rec map[string]any) { rec["dailyScore"] = baseScore + 0.5*tol })
	loadedIn := NewSession(game.NewMemStorageFrom(inside))
	if len(loadedIn.history) != 1 || len(loadedIn.quarantined) != 0 {
		t.Fatalf("score drift inside tolerance should stay valid: hist=%d quar=%d", len(loadedIn.history), len(loadedIn.quarantined))
	}
	if loadedIn.StorageSnapshot()[bestKey] != basePB {
		t.Fatal("loading within-tolerance record changed PB")
	}
	// Outside tolerance: quarantined with raw evidence preserved.
	outside := mutate(t, func(rec map[string]any) { rec["dailyScore"] = baseScore + 2*tol })
	loadedOut := NewSession(game.NewMemStorageFrom(outside))
	if len(loadedOut.history) != 0 || len(loadedOut.quarantined) != 1 || !strings.Contains(loadedOut.quarantined[0].Reason, "分数与原始飞行不一致") {
		t.Fatalf("score drift outside tolerance must quarantine: hist=%d quar=%+v", len(loadedOut.history), loadedOut.quarantined)
	}
	if loadedOut.StorageSnapshot()[histKey] != outside[histKey] || loadedOut.StorageSnapshot()[bestKey] != basePB {
		t.Fatal("outside-tolerance quarantine modified raw history or PB")
	}
	// Crosswind tamper (wind matches but crosswind differs) is quarantined.
	cross := mutate(t, func(rec map[string]any) { rec["crosswind"] = rec["crosswind"].(float64) + 0.5 })
	loadedCross := NewSession(game.NewMemStorageFrom(cross))
	if len(loadedCross.history) != 0 || len(loadedCross.quarantined) != 1 || !strings.Contains(loadedCross.quarantined[0].Reason, "风场与冻结日期不符") {
		t.Fatalf("crosswind tamper must quarantine: hist=%d quar=%+v", len(loadedCross.history), loadedCross.quarantined)
	}
	// Negative score is rejected by the finite/non-negative guard.
	neg := mutate(t, func(rec map[string]any) { rec["dailyScore"] = -0.0001 })
	loadedNeg := NewSession(game.NewMemStorageFrom(neg))
	if len(loadedNeg.history) != 0 || len(loadedNeg.quarantined) != 1 || !strings.Contains(loadedNeg.quarantined[0].Reason, "成绩无效") {
		t.Fatalf("negative daily score must quarantine: hist=%d quar=%+v", len(loadedNeg.history), loadedNeg.quarantined)
	}
	// Non-finite/typed-wrong raw JSON values (NaN/Inf cannot be marshaled as
	// JSON numbers) are rejected at decode and quarantined with raw preserved.
	for _, rawVal := range []string{`"NaN"`, `"Inf"`, `1e999`} {
		entries := map[string]string{}
		for k, v := range baseEntries {
			entries[k] = v
		}
		raw := entries[histKey]
		// Replace the numeric dailyScore value with the raw token.
		idx := strings.Index(raw, `"dailyScore":`)
		if idx < 0 {
			t.Fatal("dailyScore missing in fixture")
		}
		rest := raw[idx+len(`"dailyScore":`):]
		end := strings.IndexAny(rest, ",}")
		if end < 0 {
			t.Fatal("cannot locate dailyScore end")
		}
		entries[histKey] = raw[:idx+len(`"dailyScore":`)] + rawVal + rest[end:]
		loaded := NewSession(game.NewMemStorageFrom(entries))
		if len(loaded.history) != 0 || len(loaded.quarantined) != 1 {
			t.Fatalf("non-finite dailyScore %s must quarantine: hist=%d quar=%d", rawVal, len(loaded.history), len(loaded.quarantined))
		}
		if loaded.StorageSnapshot()[histKey] != entries[histKey] || loaded.StorageSnapshot()[bestKey] != basePB {
			t.Fatalf("non-finite %s quarantine modified raw history or PB", rawVal)
		}
	}
	// Normal old free-flight history (no daily fields) remains compatible.
	free := NewSession(nil)
	free.SetClock(fixedUTC(t, "2026-12-26T11:00:00Z"))
	free.SetPersist(func(entries map[string]string) PersistOutcome {
		return PersistOutcome{Status: "saved", OK: true, Published: true, Confirmed: true}
	}, nil)
	mustAct(t, free, Action{Type: "open_plane", PlaneID: "dart"})
	mustAct(t, free, Action{Type: "begin_fold"})
	foldToEnd(t, free)
	mustAct(t, free, Action{Type: "to_launch"})
	mustAct(t, free, Action{Type: "set_throw", Angle: fptr(20), Speed: fptr(15), Wind: fptr(0), Crosswind: fptr(0)})
	mustAct(t, free, Action{Type: "throw"})
	mustAct(t, free, Action{Type: "settle"})
	freeEntries := free.StorageSnapshot()
	loadedFree := NewSession(game.NewMemStorageFrom(freeEntries))
	if len(loadedFree.history) != 1 || len(loadedFree.quarantined) != 0 || loadedFree.history[0].DailyDate != "" || loadedFree.history[0].DailyScore != 0 {
		t.Fatalf("old free-flight history must stay compatible: hist=%d quar=%d", len(loadedFree.history), len(loadedFree.quarantined))
	}
	if loadedFree.StorageSnapshot()[bestKey] != "" {
		t.Fatal("free-flight history load created a daily PB")
	}
}

// Stage 6 P2-3: validateDailyRecordFields explicitly rejects non-finite scores
// (NaN/Inf), even when called directly without the strict-JSON decode layer.
func TestValidateDailyRecordFieldsRejectsNonFinite(t *testing.T) {
	ch := daily.ForDate("2026-12-26")
	base := historyRecord{
		DailyDate: "2026-12-26", DailyEvent: "distance", DailyRulesVersion: daily.RulesVersion,
		Wind: ch.Wind.Head, Crosswind: ch.Wind.Cross, Landed: true,
		Distance: 22.324483488496742, Duration: 2.9891840696575267, Drift: -5.201225486238768,
		DailyScore: 22.324483488496742, DailyNewBest: true,
	}
	if err := validateDailyRecordFields(base); err != nil {
		t.Fatalf("valid base record rejected: %v", err)
	}
	cases := []struct {
		name string
		mod  func(r *historyRecord)
	}{
		{"nan_score", func(r *historyRecord) { r.DailyScore = math.NaN() }},
		{"pos_inf_score", func(r *historyRecord) { r.DailyScore = math.Inf(1) }},
		{"neg_inf_score", func(r *historyRecord) { r.DailyScore = math.Inf(-1) }},
		{"neg_score", func(r *historyRecord) { r.DailyScore = -0.0001 }},
		{"nan_distance", func(r *historyRecord) { r.Distance = math.NaN() }},
		{"inf_duration", func(r *historyRecord) { r.Duration = math.Inf(1) }},
		{"nan_drift", func(r *historyRecord) { r.Drift = math.NaN() }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := base
			tc.mod(&rec)
			if err := validateDailyRecordFields(rec); err == nil {
				t.Fatalf("%s must be rejected", tc.name)
			}
		})
	}
}
