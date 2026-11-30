package hangar_test

import (
	"strings"
	"testing"

	"foldfly/internal/game"
	"foldfly/internal/game/customplane"
	"foldfly/internal/game/hangar"
)

func TestUpsertRemoveRenameFavoriteAndMarkUsed(t *testing.T) {
	plane := validPlane("cp-write")
	if _, err := hangar.Upsert(nil, customplane.Plane{}); err == nil {
		t.Fatal("invalid plane accepted by upsert")
	}
	list, err := hangar.Upsert(nil, plane)
	if err != nil || len(list) != 1 {
		t.Fatalf("upsert new failed: %d %v", len(list), err)
	}
	renamed := plane
	renamed.Name = "改名"
	list, err = hangar.Upsert(list, renamed)
	if err != nil || len(list) != 1 || list[0].Name != "改名" {
		t.Fatalf("upsert did not replace: %+v %v", list, err)
	}
	if plane.Name != "机库样本" {
		t.Fatal("upsert mutated its input")
	}

	updated, err := hangar.Rename(list[0], "  新名称  ", "2026-02-02T00:00:00Z")
	if err != nil || updated.Name != "新名称" || updated.ModifiedAt != "2026-02-02T00:00:00Z" {
		t.Fatalf("rename failed: %+v %v", updated, err)
	}
	if updated.Versions[0].ID != "v1" || updated.Versions[0].FlightIDs[0] != "f1" {
		t.Fatal("rename changed immutable version data")
	}
	if _, err := hangar.Rename(updated, "  ", "2026-02-02T00:00:00Z"); err == nil {
		t.Fatal("blank name accepted")
	}
	fav := hangar.ToggleFavorite(updated)
	if !fav.Favorite || hangar.ToggleFavorite(fav).Favorite || fav.ModifiedAt != updated.ModifiedAt {
		t.Fatalf("favorite toggle wrong: %+v", fav)
	}
	used := hangar.MarkUsed(fav, "2026-03-03T00:00:00Z")
	if used.LastUsedAt == nil || *used.LastUsedAt != "2026-03-03T00:00:00Z" || used.ModifiedAt != fav.ModifiedAt {
		t.Fatalf("mark used changed the wrong field: %+v", used)
	}
	if len(hangar.List([]customplane.Plane{used}, hangar.Filter{Category: "favorite"})) != 1 {
		t.Fatal("favorite filter missed the toggled plane")
	}
	if out := hangar.Remove([]customplane.Plane{used}, "cp-write"); len(out) != 0 {
		t.Fatalf("remove failed: %+v", out)
	}
	if out := hangar.Remove([]customplane.Plane{used}, "unknown"); len(out) != 1 {
		t.Fatal("remove deleted an unrelated plane")
	}
}

func TestHangarSaveAndDeleteIsolateOldGenerations(t *testing.T) {
	plane := validPlane("cp-save")
	legacyRaw := `[{"id":"cp-ancient"}]`
	nextKey := game.TaggedKey(hangar.StorageKey, game.NextTags())
	store := game.NewMemStorageFrom(map[string]string{
		hangar.LegacyKey: legacyRaw,
		nextKey:          `{"version":2,"planes":[],"quarantined":[]}`,
	})
	res := hangar.Save(store, []customplane.Plane{plane}, []string{"raw-invalid", "raw-invalid"})
	if res.Err != nil || !res.Wrote {
		t.Fatalf("hangar save failed: %+v", res)
	}
	if store.Get(hangar.LegacyKey) != legacyRaw {
		t.Fatal("legacy hangar bytes overwritten")
	}
	if len(res.Archived) != 2 {
		t.Fatalf("archived hangar keys wrong: %+v", res.Archived)
	}
	decoded := hangar.DecodeDetailed(store.Get(hangar.StorageKey))
	if len(decoded.Planes) != 1 || len(decoded.Rejected) != 1 || decoded.Rejected[0] != "raw-invalid" {
		t.Fatalf("quarantine lost on save: %+v", decoded)
	}
	if loaded := hangar.LoadHangar(store); !loaded.Found || loaded.Info.Class != game.TagCurrent || len(loaded.Result.Planes) != 1 {
		t.Fatalf("storage-backed load failed: %+v", loaded)
	}
	if len(hangar.RemovePlane([]customplane.Plane{plane}, "cp-save")) != 0 {
		t.Fatal("RemovePlane alias failed")
	}
	del := hangar.Delete(store)
	if del.Err != nil || !del.Deleted || store.Get(hangar.StorageKey) != "" {
		t.Fatalf("hangar delete failed: %+v", del)
	}
	if store.Get(hangar.LegacyKey) != legacyRaw {
		t.Fatal("hangar delete touched legacy key")
	}
}

func TestCompareVersionsUsesGeometryFactsOnly(t *testing.T) {
	plane := validPlane("cp-diff")
	second := plane.Versions[0]
	second.ID = "v2"
	second.Paper = "a3"
	second.Grade = "news"
	second.Gsm = 100
	plane.Versions = append(plane.Versions, second)
	plane.CurrentVersionID = "v2"
	diff, err := hangar.CompareVersions(plane, "v1", "v2")
	if err != nil || !diff.PaperChanged || !diff.MaterialChanged || !diff.GSMChanged || diff.GeometryVersionDelta != 1 {
		t.Fatalf("diff wrong: %+v %v", diff, err)
	}
	if diff.PreviewFrom == nil || diff.PreviewTo == nil || diff.PreviewTo.Key != "无预览数据" {
		t.Fatalf("preview metadata wrong: %+v %+v", diff.PreviewFrom, diff.PreviewTo)
	}
	if _, err := hangar.CompareVersions(plane, "v1", "missing"); err == nil {
		t.Fatal("missing version accepted")
	}
	if !strings.Contains(diff.PreviewTo.Key, "预览") {
		t.Fatal("preview key lost")
	}
}

func TestHangarSavePreservesCorruptWholeFile(t *testing.T) {
	raw := "{not-json"
	store := game.NewMemStorageFrom(map[string]string{hangar.StorageKey: raw})
	res := hangar.Save(store, []customplane.Plane{validPlane("cp-new")}, nil)
	if res.Err != hangar.ErrHangarCorrupt || res.Wrote || store.Get(hangar.StorageKey) != raw {
		t.Fatalf("corrupt hangar was overwritten: %+v", res)
	}
	if len(res.Archived) != 1 || res.Archived[0] != raw || len(res.Notices) == 0 ||
		res.Notices[0].Key != game.NoticeHangarCorrupt {
		t.Fatalf("corrupt archive metadata missing: %+v", res)
	}
}
