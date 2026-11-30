package achievements_test

import (
	"testing"

	"foldfly/internal/game"
	"foldfly/internal/game/achievements"
	"foldfly/internal/game/career"
	"foldfly/internal/game/competition"
	"foldfly/internal/game/ghost"
	"foldfly/internal/i18n"
)

func TestElevenAchievementsIdempotent(t *testing.T) {
	ids := achievements.IDs()
	if len(ids) != 11 || len(achievements.Achievements) != 11 {
		t.Fatalf("achievement count %d", len(ids))
	}
	seen := map[string]bool{}
	for _, a := range achievements.Achievements {
		if seen[a.ID] {
			t.Fatalf("duplicate id %s", a.ID)
		}
		seen[a.ID] = true
		if a.Title == nil || a.Description == nil || i18n.T(i18n.EN, a.Title.Key) == "" {
			t.Fatalf("missing metadata for %s", a.ID)
		}
	}
	empty := achievements.Evaluate(achievements.AchievementContext{
		Ghosts: map[string]achievements.GhostSummary{}, CompetitionPbs: map[competition.Event]achievements.PBSummary{},
	})
	for id, unlocked := range empty {
		if unlocked {
			t.Errorf("empty context unlocked %s", id)
		}
	}
	if len(empty) != 11 {
		t.Fatalf("evaluated %d achievements", len(empty))
	}
	first := 88.31
	second := 29.2
	state := career.CreateState()
	for _, c := range career.CareerChallenges {
		state, _ = career.Complete(state, c, c.Target+1, "2026-01-01T00:00:00Z")
	}
	ctx := achievements.AchievementContext{
		Ghosts: map[string]achievements.GhostSummary{"dart": {Distance: &first, Duration: &second}},
		CompetitionPbs: map[competition.Event]achievements.PBSummary{
			competition.EventDistance: {Score: 90, PlayerName: "A"},
			competition.EventDuration: {Score: 20, PlayerName: "A"},
			competition.EventAccuracy: {Score: 2, PlayerName: "A"},
		},
		Career: &state, HasDesign: true,
	}
	got := achievements.Evaluate(ctx)
	again := achievements.Evaluate(ctx)
	for id, want := range got {
		if !want || again[id] != want {
			t.Errorf("achievement %s = %v (repeat %v), want true", id, want, again[id])
		}
	}
}

func TestCollectIgnoresArchivedGenerations(t *testing.T) {
	cat, err := game.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	p, _ := cat.Plane("dart")
	oldGhost := "foldfly-ghost-v4-dart-distance-" + p.Signature + "-f6-a7"
	newGhost := ghost.CurrentKey("dart", ghost.ModeDuration, p.Signature)
	oldPb := competition.LegacyPbKey(competition.EventDistance)
	newPb := competition.PbKey(competition.EventAccuracy, game.CurrentTags())
	legacyRaw := `{"event":"distance","score":99,"playerName":"A","plane":"dart","paper":"a4","gsm":80,"seed":1,"modelVersion":5,"recordedAt":"2025-01-01T00:00:00Z"}`
	currentPb := `{"event":"accuracy","score":2,"playerName":"A","plane":"dart","paper":"a4","gsm":80,"seed":1,"modelVersion":6,"recordedAt":"2026-01-01T00:00:00Z"}`
	store := map[string]string{
		oldGhost:                      `{"version":4,"mode":"distance","flight":{"distance":100,"duration":10,"height":0,"landed":true,"samples":[{"t":0,"x":0,"y":0,"pitch":0},{"t":10,"x":100,"y":0,"pitch":0}]}}`,
		newGhost:                      `{"version":4,"mode":"duration","flight":{"distance":30,"duration":25,"height":0,"landed":true,"samples":[{"t":0,"x":0,"y":0,"pitch":0},{"t":25,"x":30,"y":0,"pitch":0}]}}`,
		oldPb:                         legacyRaw,
		newPb:                         currentPb,
		career.StorageKey:             `{"version":2,"completed":{}}`,
		achievements.DesignStorageKey: `{"version":1}`,
	}
	keys := []string{oldGhost, newGhost, oldPb, newPb, career.StorageKey, achievements.DesignStorageKey}
	ctx, info := achievements.Collect(func(k string) string { return store[k] }, keys)
	if len(info.Archived) != 3 || len(info.Notices) == 0 {
		t.Fatalf("archived entries not reported: %+v", info)
	}
	if len(ctx.Ghosts) != 1 || ctx.Ghosts["dart"].Duration == nil || *ctx.Ghosts["dart"].Duration != 25 {
		t.Fatalf("archived ghost counted: %+v", ctx.Ghosts)
	}
	if _, ok := ctx.CompetitionPbs[competition.EventDistance]; ok {
		t.Fatal("archived PB counted")
	}
	if ctx.Career != nil || !ctx.HasDesign {
		t.Fatalf("career/design collection failed: %+v", ctx)
	}
	eval := achievements.Evaluate(ctx)
	if eval["first-flight"] != true || eval["competition-all"] != false || eval["career-three"] != false {
		t.Fatalf("unexpected achievement evaluation: %+v", eval)
	}
}
