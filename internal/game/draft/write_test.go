package draft_test

import (
	"strings"
	"testing"

	"foldfly/internal/game"
	"foldfly/internal/game/draft"
)

func TestDraftSaveWritesCurrentGeneration(t *testing.T) {
	cat, err := game.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	p, _ := cat.Plane("dart")
	store := game.NewMemStorage()
	res := draft.Save(store, makeDraft(game.CurrentFoldEngineVersion, ""))
	if res.Err != nil || !res.Wrote || res.Key != draft.DraftKey {
		t.Fatalf("draft save failed: %+v", res)
	}
	raw := store.Get(draft.DraftKey)
	if !strings.Contains(raw, `"engineVersion":6`) || !strings.Contains(raw, p.Signature) {
		t.Fatalf("current signature not stamped: %s", raw)
	}
	key, decoded, info, found := draft.LoadFrom(store)
	if !found || key != draft.DraftKey || decoded.EngineVersion != game.CurrentFoldEngineVersion || info == nil || !info.Archive.Comparable {
		t.Fatalf("saved draft not loadable: %q %+v", key, decoded)
	}
}

func TestDraftWriteIsolatesArchivedKeys(t *testing.T) {
	cat, err := game.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	p, _ := cat.Plane("dart")
	legacyKey := draft.DraftKey + "-f4-a5"
	legacyRaw, _ := draft.Encode(makeDraft(4, p.Signature))
	oldTaggedKey := game.TaggedKey(draft.DraftKey, game.VersionTags{FoldEngine: 5, FlightModel: 6})
	store := game.NewMemStorageFrom(map[string]string{
		legacyKey:    string(legacyRaw),
		oldTaggedKey: string(legacyRaw),
	})
	archived := makeDraft(4, p.Signature)
	if res := draft.Save(store, archived); res.Err == nil || res.Wrote || store.Get(draft.DraftKey) != "" {
		t.Fatalf("archived draft was re-labelled: %+v", res)
	}
	tampered := makeDraft(game.CurrentFoldEngineVersion, "00000000")
	if res := draft.Save(store, tampered); res.Err == nil || res.Wrote {
		t.Fatalf("tampered signature accepted: %+v", res)
	}
	res := draft.Save(store, makeDraft(game.CurrentFoldEngineVersion, p.Signature))
	// Since G11 the next alias duplicates the untagged current draft key; the
	// f4-a5 and retired f5-a6 siblings are reported and left untouched.
	if res.Err != nil || !res.Wrote || len(res.Archived) != 2 {
		t.Fatalf("save with archived siblings failed: %+v", res)
	}
	if store.Get(legacyKey) != string(legacyRaw) || store.Get(oldTaggedKey) != string(legacyRaw) {
		t.Fatal("archived draft bytes changed")
	}
	del := draft.Delete(store)
	if del.Err != nil || !del.Deleted || store.Get(draft.DraftKey) != "" {
		t.Fatalf("draft delete failed: %+v", del)
	}
	if store.Get(legacyKey) != string(legacyRaw) || store.Get(oldTaggedKey) != string(legacyRaw) {
		t.Fatal("draft delete touched archived keys")
	}
	if encoded, err := draft.EncodeArchived(archived); err != nil || !strings.Contains(string(encoded), `"engineVersion":4`) {
		t.Fatalf("archived encode relabelled: %s %v", encoded, err)
	}
}
