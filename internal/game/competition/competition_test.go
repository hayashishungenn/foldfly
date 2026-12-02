package competition_test

import (
	"fmt"
	"strings"
	"testing"

	"foldfly/internal/game"
	"foldfly/internal/game/accuracy"
	"foldfly/internal/game/competition"
	"foldfly/internal/game/winds"
)

func testMatch(t *testing.T, event competition.Event, rounds int) competition.Match {
	t.Helper()
	m, reason := competition.CreateMatch(competition.Config{
		Event: event, Paper: "a4", Gsm: 80, Seed: 42, Rounds: rounds,
		Players: []competition.Player{
			{ID: "p1", Name: "A", Plane: "dart"},
			{ID: "p2", Name: "B", Plane: "suzanne"},
		},
	})
	if reason != nil {
		t.Fatalf("create failed: %+v", reason)
	}
	return m
}

func TestDeterministicMatchSetup(t *testing.T) {
	a := testMatch(t, competition.EventDistance, 3)
	b := testMatch(t, competition.EventDistance, 3)
	if fmt.Sprint(a.RoundWinds) != fmt.Sprint(b.RoundWinds) || a.ID != b.ID {
		t.Fatal("same seed must produce identical wind and id")
	}
	if len(a.RoundWinds) != 3 || a.AccuracyTarget != nil {
		t.Fatal("wind rounds or accuracy target wrong")
	}
	acc := testMatch(t, competition.EventAccuracy, 2)
	if acc.AccuracyTarget == nil || *acc.AccuracyTarget != accuracy.TargetFromSeed(42) {
		t.Fatal("accuracy target must come from seed")
	}
	if got := winds.GenerateRoundWinds(42, 2); len(got) != 2 || got[0] != a.RoundWinds[0] {
		t.Fatal("wind generator mismatch")
	}
}

func TestRecordThrowAdvancesTurns(t *testing.T) {
	m := testMatch(t, competition.EventDistance, 2)
	for round := 1; round <= 2; round++ {
		for idx := 0; idx < 2; idx++ {
			turn := competition.CurrentTurn(m)
			if turn == nil || turn.Round != round || turn.PlayerIndex != idx {
				t.Fatalf("bad turn at round %d idx %d: %+v", round, idx, turn)
			}
			launch := game.Throw{Angle: 10, Speed: 20, Wind: turn.Wind, Crosswind: turn.Crosswind}
			flight := game.Flight{Distance: float64(10 + round), Duration: 4, Height: 2, Landed: true}
			res := competition.RecordThrow(m, launch, flight)
			if res.Reason != nil {
				t.Fatalf("record throw failed: %+v", res.Reason)
			}
			if !res.Record.Valid || res.Record.ModelVersion != game.CurrentFlightModelVersion {
				t.Fatalf("bad record: %+v", res.Record)
			}
			m = res.Match
		}
	}
	if m.Status != competition.StatusFinished || len(m.Records) != 4 {
		t.Fatalf("match not finished: %+v", m)
	}
	if competition.CurrentTurn(m) != nil {
		t.Fatal("finished match has no current turn")
	}
	if competition.AbortMatch(m).Status != competition.StatusFinished {
		t.Fatal("abort must not alter a finished match")
	}
}

func TestQuantizedStandingsAndTies(t *testing.T) {
	m := competition.Match{
		Event: competition.EventDistance,
		Players: []competition.Player{
			{ID: "p1", Plane: "dart"}, {ID: "p2", Plane: "dart"},
			{ID: "p3", Plane: "dart"}, {ID: "p4", Plane: "dart"},
		},
	}
	scores := []float64{10.0001, 10.0004, 10.0010, 10.0009}
	for i, score := range scores {
		s := score
		m.Records = append(m.Records, competition.ThrowRecord{
			ThrowID: fmt.Sprintf("t%d", i), Round: 1, PlayerID: fmt.Sprintf("p%d", i+1),
			Plane: "dart", Valid: true, Score: &s, ModelVersion: game.CurrentFlightModelVersion,
		})
	}
	// One archived record must not enter the ranking.
	archived := 99.0
	m.Records = append(m.Records, competition.ThrowRecord{
		ThrowID: "old", Round: 1, PlayerID: "p1", Plane: "dart", Valid: true,
		Score: &archived, ModelVersion: 5,
	})
	result := competition.ComputeStandingsCurrent(m)
	if len(result.Excluded) != 1 || result.Notice == nil {
		t.Fatal("legacy record not excluded")
	}
	if len(result.Standings) != 4 {
		t.Fatalf("standings length %d", len(result.Standings))
	}
	// 10.0010 and 10.0009 quantize to the same 10.001 grid and tie; 10.0001
	// and 10.0004 quantize to 10.000 and tie for the next rank.
	if result.Standings[0].Player.ID != "p3" || result.Standings[0].Rank != 1 || !result.Standings[0].Tied {
		t.Fatalf("first standing wrong: %+v", result.Standings[0])
	}
	if result.Standings[1].Player.ID != "p4" || result.Standings[1].Rank != 1 {
		t.Fatalf("tie handling wrong: %+v", result.Standings[1])
	}
	if result.Standings[2].Rank != 3 || !result.Standings[2].Tied {
		t.Fatalf("third standing wrong: %+v", result.Standings[2])
	}
	if result.Standings[3].Rank != 3 || !result.Standings[3].Tied {
		t.Fatalf("fourth standing wrong: %+v", result.Standings[3])
	}
}

func TestAccuracyLowerBetterQuantization(t *testing.T) {
	m := competition.Match{Event: competition.EventAccuracy, Players: []competition.Player{{ID: "p1"}, {ID: "p2"}}}
	scores := []float64{3.0001, 3.0004}
	for i, s := range scores {
		v := s
		m.Records = append(m.Records, competition.ThrowRecord{PlayerID: fmt.Sprintf("p%d", i+1), Valid: true, Score: &v, ModelVersion: 6})
	}
	result := competition.ComputeStandingsCurrent(m)
	if !result.Standings[0].Tied || result.Standings[1].Rank != 1 {
		t.Fatalf("accuracy tie failed: %+v", result.Standings)
	}
}

func TestLegacyAndCurrentPBKeys(t *testing.T) {
	oldKey := competition.LegacyPbKey(competition.EventDistance)
	currentKey := competition.PbKey(competition.EventDistance, game.CurrentTags())
	if oldKey != "foldfly.competition.pb.v1.distance" || currentKey != oldKey+"-f6-a7" {
		t.Fatalf("pb keys: %s %s", oldKey, currentKey)
	}
	oldInfo, ok := competition.ParsePbKey(oldKey)
	if !ok || oldInfo.Class != game.TagLegacy {
		t.Fatalf("legacy pb key missed: %+v", oldInfo)
	}
	currentInfo, ok := competition.ParsePbKey(currentKey)
	if !ok || currentInfo.Class != game.TagCurrent {
		t.Fatalf("current pb key missed: %+v", currentInfo)
	}
	oldTagged := competition.PbKey(competition.EventDistance, game.VersionTags{FoldEngine: 5, FlightModel: 6})
	taggedInfo, ok := competition.ParsePbKey(oldTagged)
	if !ok || taggedInfo.Class != game.TagLegacy {
		t.Fatalf("old-generation pb key missed: %+v", taggedInfo)
	}
	raw := fmt.Sprintf(`{"event":"distance","score":88,"playerName":"A","plane":"dart","paper":"a4","gsm":80,"seed":1,"modelVersion":5,"recordedAt":"2026-01-01T00:00:00Z"}`)
	pb, info := competition.DecodePb(raw, competition.EventDistance)
	if pb == nil || !info.Archive.Legacy || info.Archive.Comparable || pb.ModelVersion != 5 {
		t.Fatalf("old PB rejected or relabelled: %+v %+v", pb, info)
	}
	if !hasNotice(info.Archive.Notices, game.NoticeOtherVersionResult) {
		t.Fatal("old PB missing incomparable notice")
	}
	currentRaw := strings.Replace(raw, `"modelVersion":5`, `"modelVersion":7`, 1)
	store := map[string]string{currentKey: currentRaw}
	key, foundRaw, keyInfo, found := competition.LookupPb(func(k string) string { return store[k] }, competition.EventDistance)
	if !found || key != currentKey || foundRaw != currentRaw || keyInfo.Class != game.TagCurrent {
		t.Fatalf("pb lookup failed: %q %+v", key, keyInfo)
	}
	futureRaw := strings.Replace(raw, `"modelVersion":5`, `"modelVersion":8`, 1)
	future, futureInfo := competition.DecodePb(futureRaw, competition.EventDistance)
	if future == nil || futureInfo.Archive.Next || !futureInfo.Archive.Legacy || futureInfo.Archive.Comparable || future.ModelVersion != 8 {
		t.Fatalf("unknown-generation PB not archived: %+v %+v", future, futureInfo)
	}
}

func hasNotice(notices []*game.Meta, key string) bool {
	for _, n := range notices {
		if n != nil && n.Key == key {
			return true
		}
	}
	return false
}
