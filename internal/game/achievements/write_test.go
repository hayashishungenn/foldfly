package achievements_test

import (
	"testing"

	"foldfly/internal/game"
	"foldfly/internal/game/achievements"
	"foldfly/internal/game/career"
	"foldfly/internal/game/competition"
	"foldfly/internal/game/ghost"
)

func TestCollectFromUsesInjectedStorageKeys(t *testing.T) {
	cat, err := game.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	p, _ := cat.Plane("dart")
	currentGhost := ghost.CurrentKey("dart", ghost.ModeDuration, p.Signature)
	archivedGhost := ghost.GhostStorageKey("dart", ghost.ModeDuration, p.Signature, game.VersionTags{FoldEngine: 5, FlightModel: 6})
	currentPb := competition.PbKey(competition.EventAccuracy, game.CurrentTags())
	archivedPb := competition.LegacyPbKey(competition.EventDistance)
	store := game.NewMemStorageFrom(map[string]string{
		currentGhost:      `{"version":4,"mode":"duration","flight":{"distance":30,"duration":25,"height":0,"landed":true,"samples":[{"t":0,"x":0,"y":0,"pitch":0},{"t":25,"x":30,"y":0,"pitch":0}]}}`,
		archivedGhost:     `{"version":4,"mode":"duration","flight":{"distance":300,"duration":250,"height":0,"landed":true,"samples":[{"t":0,"x":0,"y":0,"pitch":0},{"t":250,"x":300,"y":0,"pitch":0}]}}`,
		currentPb:         `{"event":"accuracy","score":2,"playerName":"A","plane":"dart","paper":"a4","gsm":80,"seed":1,"modelVersion":7,"recordedAt":"2026-01-01T00:00:00Z"}`,
		archivedPb:        `{"event":"distance","score":99,"playerName":"old","plane":"dart","paper":"a4","gsm":80,"seed":1,"modelVersion":5,"recordedAt":"2025-01-01T00:00:00Z"}`,
		career.StorageKey: `{"version":1,"completed":{}}`,
		"unrelated-key":   "ignored",
	})

	ctx, info := achievements.CollectFrom(store, nil)
	if len(info.Archived) != 2 || len(info.Notices) == 0 {
		t.Fatalf("archived keys not isolated: %+v", info)
	}
	if len(ctx.Ghosts) != 1 || ctx.Ghosts["dart"].Duration == nil || *ctx.Ghosts["dart"].Duration != 25 {
		t.Fatalf("archived ghost counted: %+v", ctx.Ghosts)
	}
	if _, ok := ctx.CompetitionPbs[competition.EventAccuracy]; !ok {
		t.Fatal("current PB not collected")
	}
	if _, ok := ctx.CompetitionPbs[competition.EventDistance]; ok {
		t.Fatal("archived PB counted")
	}
	if ctx.Career == nil || ctx.HasDesign {
		t.Fatalf("career/design state wrong: %+v", ctx)
	}

	explicit, explicitInfo := achievements.CollectFrom(store, []string{currentGhost, archivedGhost})
	if len(explicitInfo.Archived) != 1 || len(explicit.Ghosts) != 1 {
		t.Fatalf("explicit key list failed: %+v %+v", explicit, explicitInfo)
	}
	empty, emptyInfo := achievements.CollectFrom(nil, []string{currentGhost})
	if len(empty.Ghosts) != 0 || len(emptyInfo.Archived) != 0 {
		t.Fatalf("nil storage not handled: %+v %+v", empty, emptyInfo)
	}
}
