package draft_test

import (
	"encoding/json"
	"strings"
	"testing"

	"foldfly/internal/game"
	"foldfly/internal/game/draft"
)

func makeDraft(engineVersion int, signature string) draft.WorkshopDraft {
	return draft.WorkshopDraft{
		Version: draft.DraftVersion, EngineVersion: engineVersion, Signature: signature,
		Paper: "a4", Gsm: 80, Grade: "copy", Plane: "dart", Angle: 10, Speed: 20,
		Challenge: "distance", ManualMode: false, History: draft.CreateHistory(),
	}
}

func TestDraftVersionValidationAndReadOnlyLoad(t *testing.T) {
	cat, err := game.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	p, _ := cat.Plane("dart")
	current := makeDraft(game.CurrentFoldEngineVersion, p.Signature)
	b, _ := json.Marshal(current)
	got, info := draft.Decode(string(b))
	if got == nil || info.Reason != nil || !info.Archive.Comparable {
		t.Fatalf("current draft rejected: %+v %+v", got, info)
	}
	old := makeDraft(4, p.Signature)
	b, _ = json.Marshal(old)
	gotOld, oldInfo := draft.Decode(string(b))
	if gotOld == nil || !oldInfo.Archive.Legacy || oldInfo.Archive.Comparable || gotOld.EngineVersion != 4 {
		t.Fatalf("f4 draft rejected or relabelled: %+v %+v", gotOld, oldInfo)
	}
	if len(oldInfo.Archive.Notices) == 0 {
		t.Fatal("old draft missing notice")
	}
	encoded, err := draft.Encode(*gotOld)
	if err != nil || !strings.Contains(string(encoded), `"engineVersion":4`) {
		t.Fatalf("encoding relabelled old draft: %s %v", encoded, err)
	}
	oldKey := draft.DraftKey + "-f4-a5"
	store := map[string]string{oldKey: string(b)}
	key, loaded, loadInfo, found := draft.Load(func(k string) string { return store[k] })
	if !found || key != oldKey || loaded.EngineVersion != 4 || loadInfo.Archive.Comparable {
		t.Fatalf("legacy draft key missed: %q %+v", key, loaded)
	}
}

func TestDraftNextKeyRecognised(t *testing.T) {
	next := game.TaggedKey(draft.DraftKey, game.NextTags())
	found := false
	for _, key := range draft.CandidateKeys() {
		if key == next {
			found = true
		}
	}
	if !found || !strings.HasSuffix(next, "-f6-a7") {
		t.Fatalf("new draft key not recognised: %s", next)
	}
	tags, tagged, ok := draft.ParseKey(next)
	if !ok || !tagged || tags != game.NextTags() {
		t.Fatalf("parse next draft key failed: %+v %v %v", tags, tagged, ok)
	}
}

func TestDraftRejectsTamperedSignature(t *testing.T) {
	d := makeDraft(game.CurrentFoldEngineVersion, "00000000")
	b, _ := json.Marshal(d)
	got, info := draft.Decode(string(b))
	if got == nil || info.Archive.Comparable || len(info.Archive.Notices) == 0 {
		t.Fatalf("tampered signature not archived: %+v %+v", got, info)
	}
}
