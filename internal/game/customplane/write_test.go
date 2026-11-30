package customplane_test

import (
	"encoding/json"
	"strings"
	"testing"

	"foldfly/internal/game"
	"foldfly/internal/game/customplane"
)

func TestCreateReviseAndAttachFlightReference(t *testing.T) {
	now := "2026-04-01T00:00:00Z"
	quality := 0.9
	base := makePlane(game.CurrentFoldEngineVersion)
	plane, err := customplane.Create(customplane.CreateInput{
		Name: "  自建机  ", Description: "fixture", Origin: "original",
		Paper: "a4", Gsm: 80, Grade: "copy", Creases: base.Versions[0].Creases,
		FoldQuality: &quality, Trim: customplane.Trim{},
	}, now)
	if err != nil || !customplane.Validate(plane) || plane.Name != "自建机" {
		t.Fatalf("create failed: %+v %v", plane, err)
	}
	if plane.Versions[0].FoldEngineVersion != game.CurrentFoldEngineVersion || plane.Versions[0].DesignVersion != customplane.DesignVersion {
		t.Fatal("create wrote foreign generation tags")
	}
	if aliased, err := customplane.CreatePlane(customplane.CreateInput{
		Name: "别名", Description: "fixture", Paper: "a4", Gsm: 80, Grade: "copy",
		Creases: base.Versions[0].Creases, Trim: customplane.Trim{},
	}, now); err != nil || !customplane.Validate(aliased) {
		t.Fatalf("CreatePlane alias failed: %v", err)
	}
	firstID := plane.CurrentVersionID
	grade := "news"
	revised, err := customplane.Revise(plane, customplane.Patch{Grade: &grade}, "2026-04-02T00:00:00Z")
	if err != nil || revised.GeometryVersion != 2 || revised.CurrentVersionID == firstID || len(revised.Versions) != 2 {
		t.Fatalf("revise failed: %+v %v", revised, err)
	}
	if revised.Versions[0].Grade != "copy" || revised.Versions[1].Grade != "news" {
		t.Fatal("revise overwrote a historical version")
	}
	if plane.CurrentVersionID != firstID || len(plane.Versions) != 1 {
		t.Fatal("revise mutated its input")
	}
	attached, err := customplane.AttachFlightReference(revised, firstID, "flight-1")
	if err != nil || customplane.HistoricalFlightIds(attached, firstID)[0] != "flight-1" {
		t.Fatalf("attach failed: %+v %v", attached, err)
	}
	if len(customplane.HistoricalFlightIds(attached, revised.CurrentVersionID)) != 0 {
		t.Fatal("attach touched the current version")
	}
	if _, err := customplane.AttachFlightReference(attached, "missing", "flight-2"); err == nil {
		t.Fatal("unknown version accepted")
	}
	if _, err := customplane.Revise(plane, customplane.Patch{Gsm: func() *float64 { v := 999.0; return &v }()}, now); err == nil {
		t.Fatal("invalid patch accepted")
	}
}

func TestReviseKeepsRetiredFlightReferences(t *testing.T) {
	base := makePlane(game.CurrentFoldEngineVersion)
	plane := base
	plane.Versions = []customplane.Version{}
	for i := 0; i < customplane.MaxVersions; i++ {
		v := base.Versions[0]
		v.ID = "v" + string(rune('a'+i))
		v.FlightIDs = []string{"f-" + v.ID}
		plane.Versions = append(plane.Versions, v)
	}
	plane.CurrentVersionID = plane.Versions[len(plane.Versions)-1].ID
	if !customplane.Validate(plane) {
		t.Fatal("fixture plane invalid")
	}
	revised, err := customplane.Revise(plane, customplane.Patch{}, "2026-04-02T00:00:00Z")
	if err != nil || len(revised.Versions) != customplane.MaxVersions || len(revised.RetiredVersions) != 1 {
		t.Fatalf("retire failed: %d %d %v", len(revised.Versions), len(revised.RetiredVersions), err)
	}
	if ids := customplane.HistoricalFlightIds(revised, "va"); len(ids) != 1 || ids[0] != "f-va" {
		t.Fatalf("retired flight reference lost: %+v", ids)
	}
}

func TestExplicitExportKeepsArchivedTags(t *testing.T) {
	old := makePlane(4)
	raw, info := customplane.ExportPlaneDetailed(old)
	if info.Err != nil || !info.Archive.Legacy || info.Archive.Comparable || !strings.Contains(raw, `"foldEngineVersion": 4`) {
		t.Fatalf("archived export relabelled: %s %+v", raw, info)
	}
	imported, importInfo := customplane.ImportPlane(raw)
	if importInfo.Invalid || imported.Versions[0].FoldEngineVersion != 4 {
		t.Fatalf("round trip changed tags: %+v %+v", imported, importInfo)
	}
	current := makePlane(game.CurrentFoldEngineVersion)
	_, currentInfo := customplane.ExportPlaneDetailed(current)
	if currentInfo.Err != nil || !currentInfo.Archive.Comparable || currentInfo.Archive.Legacy {
		t.Fatalf("current export metadata wrong: %+v", currentInfo)
	}
	unknown := makePlane(9)
	if _, bad := customplane.ImportPlane(mustRawPlane(t, unknown)); !bad.Invalid {
		t.Fatal("unknown generation imported")
	}
	b, _ := json.Marshal(unknown)
	if _, err := customplane.ExportPlaneDetailed(unknown); err == nil {
		t.Fatal("invalid plane exported: " + string(b))
	}
}

func mustRawPlane(t *testing.T, p customplane.Plane) string {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
