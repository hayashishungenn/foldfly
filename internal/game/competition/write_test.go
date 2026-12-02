package competition_test

import (
	"strings"
	"testing"

	"foldfly/internal/game"
	"foldfly/internal/game/competition"
)

func currentPb(score float64) competition.PersonalBest {
	return competition.PersonalBest{
		Event: competition.EventDistance, Score: score, PlayerName: "A", Plane: "dart",
		Paper: "a4", Gsm: 80, Seed: 1, ModelVersion: game.CurrentFlightModelVersion,
		RecordedAt: "2026-05-01T00:00:00Z",
	}
}

func TestSavePbIsolatesLegacyAndNextKeys(t *testing.T) {
	legacyRaw := `{"event":"distance","score":99,"playerName":"old","plane":"dart","paper":"a4","gsm":80,"seed":1,"modelVersion":5,"recordedAt":"2025-01-01T00:00:00Z"}`
	oldTaggedKey := competition.PbKey(competition.EventDistance, game.VersionTags{FoldEngine: 5, FlightModel: 6})
	store := game.NewMemStorageFrom(map[string]string{
		competition.LegacyPbKey(competition.EventDistance): legacyRaw,
		oldTaggedKey: legacyRaw,
	})
	res := competition.SavePb(store, currentPb(88))
	// Since G11 the next alias duplicates the current key; the legacy and
	// retired f5-a6 siblings are reported and left untouched.
	if res.Err != nil || !res.Wrote || len(res.Archived) != 2 {
		t.Fatalf("PB save failed: %+v", res)
	}
	if store.Get(competition.LegacyPbKey(competition.EventDistance)) != legacyRaw || store.Get(oldTaggedKey) != legacyRaw {
		t.Fatal("archived PB keys were overwritten")
	}
	archived := currentPb(70)
	archived.ModelVersion = 5
	if blocked := competition.SavePb(store, archived); blocked.Err == nil || blocked.Wrote {
		t.Fatalf("archived PB re-labelled: %+v", blocked)
	}
	if del := competition.DeletePb(store, competition.EventDistance); del.Err != nil || !del.Deleted {
		t.Fatalf("PB delete failed: %+v", del)
	}
	if store.Get(competition.LegacyPbKey(competition.EventDistance)) != legacyRaw || store.Get(oldTaggedKey) != legacyRaw {
		t.Fatal("PB delete touched archived keys")
	}
}

func TestRecordPersonalBestOnlyImproves(t *testing.T) {
	store := game.NewMemStorage()
	match := competition.Match{
		Event: competition.EventDistance, ModelVersion: game.CurrentFlightModelVersion,
		Players: []competition.Player{{ID: "p1", Name: "A", Plane: "dart"}},
	}
	score := 70.0
	match.Records = []competition.ThrowRecord{{
		PlayerID: "p1", Valid: true, Score: &score, ModelVersion: game.CurrentFlightModelVersion,
	}}
	res, improved := competition.RecordPersonalBest(store, match, "2026-05-01T00:00:00Z")
	if !improved || res.Err != nil || !res.Wrote {
		t.Fatalf("first PB not recorded: %+v %v", res, improved)
	}
	first := store.Get(competition.PbKey(competition.EventDistance, game.CurrentTags()))
	if !strings.Contains(first, `"score":70`) {
		t.Fatalf("PB payload wrong: %s", first)
	}
	if _, again := competition.RecordPersonalBest(store, match, "2026-05-02T00:00:00Z"); again {
		t.Fatal("equal score must not refresh PB")
	}
	if store.Get(competition.PbKey(competition.EventDistance, game.CurrentTags())) != first {
		t.Fatal("PB bytes changed on equal score")
	}
	lower := 60.0
	match.Records[0].Score = &lower
	if _, worse := competition.RecordPersonalBest(store, match, "2026-05-03T00:00:00Z"); worse {
		t.Fatal("worse score must not refresh PB")
	}
	better := 88.0
	match.Records[0].Score = &better
	if res, improved := competition.RecordPersonalBest(store, match, "2026-05-04T00:00:00Z"); !improved || res.Err != nil {
		t.Fatalf("better score not recorded: %+v", res)
	}
	if info := competition.MatchWriteInfo(match); info == nil || info.Err != nil || !strings.HasPrefix(info.Key, "match-") {
		t.Fatalf("match write metadata wrong: %+v", info)
	}
	archivedMatch := match
	archivedMatch.ModelVersion = 5
	if info := competition.MatchWriteInfo(archivedMatch); info.Err == nil {
		t.Fatal("archived match metadata missing reason")
	}
}
