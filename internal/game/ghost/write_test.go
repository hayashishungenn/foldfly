package ghost_test

import (
	"testing"

	"foldfly/internal/game"
	"foldfly/internal/game/ghost"
)

func TestGhostWriteKeepsArchivedGeneration(t *testing.T) {
	cat, err := game.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	p, _ := cat.Plane("dart")
	oldTagged := ghost.GhostStorageKey("dart", ghost.ModeDistance, p.Signature, game.VersionTags{FoldEngine: 4, FlightModel: 5})
	oldF5 := ghost.GhostStorageKey("dart", ghost.ModeDistance, p.Signature, game.VersionTags{FoldEngine: 5, FlightModel: 6})
	archivedRaw := ghost.EncodeGhost(ghost.ModeDistance, settledFlight(99, 9))
	store := game.NewMemStorageFrom(map[string]string{oldTagged: archivedRaw, oldF5: archivedRaw})

	flight := settledFlight(21.5, 6)
	res := ghost.Save(store, "dart", ghost.ModeDistance, p.Signature, flight)
	if res.Err != nil || !res.Wrote || len(res.Archived) != 2 || res.Archived[0] != oldTagged || res.Archived[1] != oldF5 {
		t.Fatalf("ghost save failed: %+v", res)
	}
	current := ghost.CurrentKey("dart", ghost.ModeDistance, p.Signature)
	if store.Get(oldTagged) != archivedRaw || store.Get(oldF5) != archivedRaw || store.Get(current) == "" {
		t.Fatal("archived ghost changed or current ghost missing")
	}
	if _, info := ghost.DecodeGhost(store.Get(current), ghost.ModeDistance); info.Reason != nil {
		t.Fatal("saved ghost unreadable")
	}

	worse := settledFlight(10, 4)
	if res := ghost.UpdateBest(store, "dart", ghost.ModeDistance, p.Signature, worse); res.Err != nil || res.Wrote {
		t.Fatalf("worse ghost replaced PB: %+v", res)
	}
	if store.Get(current) == ghost.EncodeGhost(ghost.ModeDistance, worse) {
		t.Fatal("worse ghost was written")
	}
	better := settledFlight(30, 8)
	if res := ghost.UpdateBest(store, "dart", ghost.ModeDistance, p.Signature, better); res.Err != nil || !res.Wrote {
		t.Fatalf("better ghost not written: %+v", res)
	}
	if got, _ := ghost.DecodeGhost(store.Get(current), ghost.ModeDistance); got == nil || got.Distance != 30 {
		t.Fatalf("PB not updated: %+v", got)
	}
	if _, bad := ghost.DecodeGhost("not-json", ghost.ModeDistance); bad == nil {
		t.Fatal("invalid ghost accepted")
	}
	if blocked := ghost.Save(store, "dart", ghost.ModeDistance, "bad-signature", flight); blocked.Err != ghost.ErrUnknownPlane {
		t.Fatalf("stale signature accepted: %+v", blocked)
	}
	if del := ghost.Delete(store, "dart", ghost.ModeDistance, p.Signature); del.Err != nil || !del.Deleted {
		t.Fatalf("ghost delete failed: %+v", del)
	}
	if store.Get(oldTagged) != archivedRaw || store.Get(oldF5) != archivedRaw {
		t.Fatal("ghost delete removed archived generation")
	}
}
