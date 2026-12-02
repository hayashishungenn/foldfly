package hangar_test

import (
	"encoding/json"
	"strings"
	"testing"

	"foldfly/internal/game"
	"foldfly/internal/game/customplane"
	"foldfly/internal/game/hangar"
)

func validPlane(id string) customplane.Plane {
	return customplane.Plane{
		ID: id, Name: "机库样本", Description: "fixture", Origin: "original",
		CreatedAt: "2026-01-01T00:00:00Z", ModifiedAt: "2026-01-01T00:00:00Z",
		CurrentVersionID: "v1", FormatVersion: customplane.FormatVersion, GeometryVersion: 1,
		Versions: []customplane.Version{{
			ID: "v1", Paper: "a4", Gsm: 80, Grade: "copy", Creases: []customplane.Crease{},
			FoldQuality: 1, Adjustments: map[string]customplane.Adjustment{},
			Trim: customplane.Trim{}, FoldEngineVersion: game.CurrentFoldEngineVersion,
			DesignVersion: customplane.DesignVersion, CreatedAt: "2026-01-01T00:00:00Z",
			FlightIDs: []string{"f1"},
		}},
	}
}

func TestHangarKeysLegacyCurrentNext(t *testing.T) {
	for _, tc := range []struct {
		key   string
		class game.TagClass
	}{
		{hangar.StorageKey, game.TagCurrent},
		{game.TaggedKey(hangar.StorageKey, game.NextTags()), game.TagCurrent},
		{hangar.LegacyKey, game.TagLegacy},
	} {
		info, ok := hangar.ParseKey(tc.key)
		if !ok || info.Class != tc.class || info.Key != tc.key {
			t.Fatalf("hangar key %s: %+v %v", tc.key, info, ok)
		}
	}
	if !strings.HasSuffix(game.TaggedKey(hangar.StorageKey, game.NextTags()), "-f6-a7") {
		t.Fatal("new hangar suffix missing")
	}
}

func TestHangarLoadLegacyKeyWithoutRelabel(t *testing.T) {
	p := validPlane("cp-legacy")
	b, _ := json.Marshal([]customplane.Plane{p})
	store := map[string]string{hangar.LegacyKey: string(b)}
	loaded := hangar.Load(func(k string) string { return store[k] })
	if !loaded.Found || loaded.Key != hangar.LegacyKey || loaded.Info.Class != game.TagLegacy {
		t.Fatalf("legacy hangar key missed: %+v", loaded)
	}
	if len(loaded.Result.Planes) != 1 || loaded.Result.Planes[0].ID != "cp-legacy" {
		t.Fatal("legacy hangar entries lost")
	}
	if len(loaded.Result.Notices) == 0 {
		t.Fatal("legacy hangar must report incomparable notice")
	}
}

func TestHangarQuarantineAndEncode(t *testing.T) {
	good := validPlane("cp-good")
	raw := `{"version":2,"planes":[` + mustJSON(t, good) + `,{"id":"bad"}],"quarantined":["already-bad"]}`
	result := hangar.DecodeDetailed(raw)
	if len(result.Planes) != 1 || len(result.Rejected) != 2 || len(result.Notices) == 0 {
		t.Fatalf("quarantine failed: %+v", result)
	}
	encoded, err := hangar.Encode(result.Planes, result.Rejected)
	if err != nil || !strings.Contains(encoded, `"version":2`) || !strings.Contains(encoded, "already-bad") {
		t.Fatalf("encode lost quarantine: %s %v", encoded, err)
	}
	if result := hangar.DecodeDetailed("not-json"); len(result.Rejected) != 1 || len(result.Planes) != 0 {
		t.Fatal("whole-file corruption not preserved")
	}
	if out := hangar.List([]customplane.Plane{good}, hangar.Filter{Category: "favorite"}); len(out) != 0 {
		t.Fatal("hangar filter failed")
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
