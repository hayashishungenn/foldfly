package career_test

import (
	"strings"
	"testing"

	"foldfly/internal/game"
	"foldfly/internal/game/career"
)

func TestCareerSaveRefusesForeignVersionAtSameKey(t *testing.T) {
	legacyRaw := `{"version":2,"completed":{"dart-basics":{"score":12,"finishedAt":"2025-01-01T00:00:00Z"}}}`
	store := game.NewMemStorageFrom(map[string]string{career.StorageKey: legacyRaw})
	res := career.Save(store, career.CreateState())
	if res.Err == nil || res.Wrote || store.Get(career.StorageKey) != legacyRaw {
		t.Fatalf("foreign career save overwritten: %+v", res)
	}
	if res := career.Save(store, career.State{Version: 2}); res.Err == nil {
		t.Fatal("foreign state accepted for write")
	}
	over := career.Overwrite(store, career.CreateState())
	if over.Err != nil || !over.Wrote || len(over.Archived) != 1 || over.Archived[0] != legacyRaw {
		t.Fatalf("explicit reset failed: %+v", over)
	}
	if len(over.Notices) == 0 || over.Notices[0].Key != game.NoticeLegacyCareer {
		t.Fatalf("reset notice missing: %+v", over.Notices)
	}
}

func TestCareerSaveAndDeleteIsolateNextKey(t *testing.T) {
	nextKey := game.TaggedKey(career.StorageKey, game.NextTags())
	store := game.NewMemStorageFrom(map[string]string{nextKey: `{"version":1,"completed":{}}`})
	state := career.CreateState()
	updated, changed := career.Complete(state, career.CareerChallenges[0], 12, "2026-06-01T00:00:00Z")
	if !changed {
		t.Fatal("completion failed")
	}
	res := career.Save(store, updated)
	if res.Err != nil || !res.Wrote || len(res.Archived) != 1 || res.Archived[0] != nextKey {
		t.Fatalf("career save failed: %+v", res)
	}
	if store.Get(nextKey) != `{"version":1,"completed":{}}` {
		t.Fatal("next-generation career key overwritten")
	}
	got, info := career.Decode(store.Get(career.StorageKey))
	if got == nil || !info.Archive.Comparable || got.Completed["dart-basics"].Score != 12 {
		t.Fatalf("saved career unreadable: %+v %+v", got, info)
	}
	if del := career.Delete(store); del.Err != nil || !del.Deleted {
		t.Fatalf("career delete failed: %+v", del)
	}
	if store.Get(nextKey) == "" {
		t.Fatal("career delete touched archived key")
	}
}

func TestCareerSanitiseDropsUnknownLevelsAndNonFiniteScores(t *testing.T) {
	state := career.State{Version: career.SaveVersion, Completed: map[string]career.Completion{
		"dart-basics": {Score: 12, FinishedAt: "2026-01-01T00:00:00Z"},
		"not-a-level": {Score: 99, FinishedAt: "2026-01-01T00:00:00Z"},
	}}
	clean := career.Sanitise(state)
	if len(clean.Completed) != 1 || clean.Completed["dart-basics"].Score != 12 {
		t.Fatalf("sanitise wrong: %+v", clean)
	}
	if state.Version != career.SaveVersion || !strings.Contains(career.StorageKey, "career") {
		t.Fatal("storage contract drift")
	}
}
