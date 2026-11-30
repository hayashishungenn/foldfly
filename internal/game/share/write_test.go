package share_test

import (
	"testing"

	"foldfly/internal/game"
	"foldfly/internal/game/share"
)

func TestExplicitShareWriteMetadataAndIsolation(t *testing.T) {
	p := planeInfo(t)
	in := share.SharedFlight{
		Version: 1, Plane: "dart", Paper: "a4", Gsm: 80, Angle: 20, Speed: 15,
		Wind: 0, Step: p.Steps, FoldSignature: p.Signature,
	}
	hash, info := share.EncodeFlightWithInfo(in)
	if info.Err != nil || !info.Archive.Comparable || !info.Archive.HasTags || info.Archive.Tags != game.CurrentTags() {
		t.Fatalf("current link metadata wrong: %+v", info)
	}
	decoded, decodedInfo := share.DecodeFlight(hash)
	if decoded == nil || !decodedInfo.Archive.Comparable {
		t.Fatalf("current link not readable: %+v", decodedInfo)
	}

	fe, fm := 4, 5
	archived := in
	archived.FoldSignature = "00000000"
	archived.FoldEngineVersion = &fe
	archived.ModelVersion = &fm
	oldHash, oldInfo := share.EncodeArchivedFlightWithInfo(archived)
	if oldInfo.Err != nil || oldInfo.Archive.Comparable || !oldInfo.Archive.Legacy ||
		oldInfo.Archive.Tags != (game.VersionTags{FoldEngine: 4, FlightModel: 5}) {
		t.Fatalf("archived link metadata wrong: %+v", oldInfo)
	}
	if _, blocked := share.EncodeFlightWithInfo(archived); blocked.Err == nil {
		t.Fatal("archived link re-labelled by current encoder")
	}
	if _, bad := share.DecodeFlight(oldHash); bad == nil || bad.Archive.Comparable {
		t.Fatal("archived link counted as current")
	}

	key := "foldfly-last-share"
	nextKey := game.TaggedKey(key, game.NextTags())
	store := game.NewMemStorageFrom(map[string]string{nextKey: "old-share"})
	res := share.SaveHash(store, key, hash)
	if res.Err != nil || !res.Wrote || len(res.Archived) != 1 || res.Archived[0] != nextKey {
		t.Fatalf("share save failed: %+v", res)
	}
	if store.Get(nextKey) != "old-share" || store.Get(key) != hash {
		t.Fatal("share save changed archived bytes")
	}
	if del := share.DeleteHash(store, key); del.Err != nil || !del.Deleted || store.Get(nextKey) != "old-share" {
		t.Fatalf("share delete failed: %+v", del)
	}
}
