package customplane_test

import (
	"encoding/json"
	"strings"
	"testing"

	"foldfly/internal/game"
	"foldfly/internal/game/customplane"
)

func makePlane(engineVersion int) customplane.Plane {
	open := true
	v := customplane.Version{
		ID: "v1", Paper: "a4", Gsm: 80, Grade: "copy",
		Creases: []customplane.Crease{{
			A: [2]float64{0.1, 0.2}, B: [2]float64{0.9, 0.8}, Kind: "valley", Layer: "all", Open: &open,
		}},
		FoldQuality: 1, Adjustments: map[string]customplane.Adjustment{},
		Trim:              customplane.Trim{DihedralLeft: 0, DihedralRight: 0, Winglet: 0, TrailingEdge: 0},
		FoldEngineVersion: engineVersion, DesignVersion: customplane.DesignVersion,
		CreatedAt: "2026-01-01T00:00:00Z", FlightIDs: []string{"f1"},
	}
	return customplane.Plane{
		ID: "cp-1", Name: "测试机", Description: "fixture", Origin: "original",
		CreatedAt: "2026-01-01T00:00:00Z", ModifiedAt: "2026-01-01T00:00:00Z",
		CurrentVersionID: "v1", Versions: []customplane.Version{v},
		Favorite: false, GeometryVersion: 1, FormatVersion: customplane.FormatVersion,
	}
}

func rawPlane(t *testing.T, p customplane.Plane) string {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestImportPlaneKeepsOldVersionsReadOnly(t *testing.T) {
	old := makePlane(4)
	p, info := customplane.ImportPlane(rawPlane(t, old))
	if p.ID == "" || info.Invalid || !info.Archive.Legacy || info.Archive.Comparable {
		t.Fatalf("f4 custom plane rejected or relabelled: %+v %+v", p, info)
	}
	if p.Versions[0].FoldEngineVersion != 4 || p.Versions[0].DesignVersion != 1 {
		t.Fatal("import silently migrated version tags")
	}
	if len(info.Archive.Notices) == 0 {
		t.Fatal("missing incomparable notice")
	}
	exported, err := customplane.ExportPlane(p)
	if err != nil || !strings.Contains(exported, `"foldEngineVersion": 4`) {
		t.Fatalf("export changed source version: %v", err)
	}
	if ids := customplane.HistoricalFlightIds(p, "v1"); len(ids) != 1 || ids[0] != "f1" {
		t.Fatalf("flight reference lost: %+v", ids)
	}
	current, info2 := customplane.ImportPlane(rawPlane(t, makePlane(game.CurrentFoldEngineVersion)))
	if current.ID == "" || !info2.Archive.Comparable {
		t.Fatalf("current plane not comparable: %+v", info2)
	}
}

func TestImportPlaneFormatVersionNotice(t *testing.T) {
	raw := rawPlane(t, makePlane(4))
	raw = strings.Replace(raw, `"formatVersion":1`, `"formatVersion":9`, 1)
	p, info := customplane.ImportPlane(raw)
	if p.ID != "" || !info.Invalid || info.Reason == nil || info.Reason.Key != game.NoticeFormatVersion ||
		info.Reason.Vars["version"] != "9" {
		t.Fatalf("format mismatch not reported: %+v %+v", p, info)
	}
}

func TestOldGenerationPlaneRejected(t *testing.T) {
	// The f5 generation is no longer a known version after G11: import
	// refuses it instead of silently re-labelling it (hangar quarantine
	// owns the read-only archive path).
	p, info := customplane.ImportPlane(rawPlane(t, makePlane(5)))
	if p.ID != "" || !info.Invalid {
		t.Fatalf("f5 custom plane accepted: %+v %+v", p, info)
	}
}
