package game_test

import (
	"errors"
	"reflect"
	"testing"

	"foldfly/internal/game"
)

func TestMemStorageAndFuncStorage(t *testing.T) {
	store := game.NewMemStorageFrom(map[string]string{"z": "last", "a": "first"})
	if got := store.Keys(); !reflect.DeepEqual(got, []string{"a", "z"}) {
		t.Fatalf("keys not sorted: %+v", got)
	}
	if err := store.Set("m", "middle"); err != nil || store.Get("m") != "middle" {
		t.Fatalf("set failed: %v", err)
	}
	if err := store.Delete("a"); err != nil || store.Get("a") != "" {
		t.Fatalf("delete failed: %v", err)
	}

	adapter := game.FuncStorage{
		GetFunc:    func(k string) string { return "v:" + k },
		SetFunc:    func(k, v string) error { return errors.New("quota") },
		DeleteFunc: func(k string) error { return nil },
		KeysFunc:   func() []string { return []string{"only"} },
	}
	if adapter.Get("k") != "v:k" || adapter.Set("k", "v") == nil || adapter.Delete("k") != nil {
		t.Fatal("FuncStorage callbacks not wired")
	}
	if keys := adapter.Keys(); len(keys) != 1 || keys[0] != "only" {
		t.Fatalf("FuncStorage keys: %+v", keys)
	}
	bare := game.FuncStorage{}
	if bare.Get("k") != "" || bare.Set("k", "v") != game.ErrNoStorage || bare.Delete("k") != game.ErrNoStorage {
		t.Fatal("nil callbacks must not write")
	}
	if keys := game.StorageKeys(bare, nil); len(keys) != 0 {
		t.Fatalf("un-enumerable store returned keys: %+v", keys)
	}
}

func TestWriteCurrentReportsArchivedKeysAndLeavesThemUntouched(t *testing.T) {
	base := "foldfly-test-v1"
	current, legacy, next := base, "foldfly-test-v0", base+"-f6-a7"
	store := game.NewMemStorageFrom(map[string]string{
		current: "old-current", legacy: "old-legacy-bytes", next: "old-next-bytes",
	})
	res := game.WriteCurrent(store, current, []string{current, legacy, next}, "new-current")
	if res.Err != nil || !res.Wrote || res.Key != current {
		t.Fatalf("write failed: %+v", res)
	}
	if !reflect.DeepEqual(res.Archived, []string{legacy, next}) {
		t.Fatalf("archived keys wrong: %+v", res.Archived)
	}
	if len(res.Notices) == 0 || res.Notices[0].Key != game.NoticeOtherVersionResult {
		t.Fatalf("missing archive notice: %+v", res.Notices)
	}
	if store.Get(legacy) != "old-legacy-bytes" || store.Get(next) != "old-next-bytes" {
		t.Fatal("archived bytes were overwritten")
	}
	if store.Get(current) != "new-current" {
		t.Fatal("current bytes not written")
	}

	del := game.DeleteCurrent(store, current, []string{current, legacy, next})
	if del.Err != nil || !del.Deleted || store.Get(current) != "" {
		t.Fatalf("delete failed: %+v", del)
	}
	if store.Get(legacy) == "" || store.Get(next) == "" {
		t.Fatal("delete must not remove archived generations")
	}
	if nilRes := game.WriteCurrent(nil, current, nil, "x"); nilRes.Err != game.ErrNoStorage || nilRes.Wrote {
		t.Fatal("nil storage accepted")
	}
}
