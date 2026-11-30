package fold

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"foldfly/internal/compat/jsjson"
	"foldfly/internal/paperdata"
	"foldfly/internal/testutil"
)

func readGolden(t *testing.T, parts ...string) []byte {
	t.Helper()
	data, err := os.ReadFile(testutil.GoldenFile("v6", parts...))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func loadProgram(t *testing.T, id string) []FoldStep {
	t.Helper()
	var steps []FoldStep
	if err := json.Unmarshal(readGolden(t, "planes", id+".steps.json"), &steps); err != nil {
		t.Fatal(err)
	}
	return steps
}

func fixturePoints(v jsjson.Value) Polygon {
	out := make(Polygon, 0, len(v.Array))
	for _, item := range v.Array {
		if item.Kind == jsjson.Object {
			x, okX := item.Get("x")
			y, okY := item.Get("y")
			if okX && okY && x.Kind == jsjson.Number && y.Kind == jsjson.Number {
				out = append(out, Point{X: x.Number, Y: y.Number})
			}
			continue
		}
		if len(item.Array) != 2 {
			continue
		}
		out = append(out, Point{X: item.Array[0].Number, Y: item.Array[1].Number})
	}
	return out
}

func fixturePolygons(v jsjson.Value) []Polygon {
	out := make([]Polygon, 0, len(v.Array))
	for _, item := range v.Array {
		out = append(out, fixturePoints(item))
	}
	return out
}

func samePolygon(a, b Polygon) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if math.Abs(a[i].X-b[i].X) > 1e-12 || math.Abs(a[i].Y-b[i].Y) > 1e-12 {
			return false
		}
	}
	return true
}

func samePolygons(a, b []Polygon) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !samePolygon(a[i], b[i]) {
			return false
		}
	}
	return true
}

func describePolygons(a, b []Polygon) string {
	for i := range a {
		if i >= len(b) {
			return fmt.Sprintf("extra polygon %d", i)
		}
		if len(a[i]) != len(b[i]) {
			return fmt.Sprintf("polygon %d vertex count %d != %d", i, len(a[i]), len(b[i]))
		}
		for j := range a[i] {
			if a[i][j] != b[i][j] {
				return fmt.Sprintf("polygon %d vertex %d got %+v want %+v", i, j, a[i][j], b[i][j])
			}
		}
	}
	return "no numeric difference"
}

func TestReplayMatchesV6Layers(t *testing.T) {
	fixture, err := jsjson.Parse(readGolden(t, "replay", "layers-49.json"))
	if err != nil {
		t.Fatal(err)
	}
	programs := map[string][]FoldStep{}
	for _, id := range []string{"dart", "suzanne", "mach5", "skyking", "nakamura", "zerofighter", "blackburn"} {
		programs[id] = loadProgram(t, id)
	}
	for _, entry := range fixture.Array {
		idValue, _ := entry.Get("id")
		paperValue, _ := entry.Get("paper")
		id, paperID := idValue.String, paperValue.String
		paper, ok := paperdata.PaperByID(paperID)
		if !ok {
			t.Fatalf("unknown paper %s", paperID)
		}
		program := programs[id]
		state, err := Replay(Sheet{Width: paper.Width, Height: paper.Height}, len(program), program)
		if err != nil {
			t.Fatalf("%s/%s replay: %v", id, paperID, err)
		}
		wantLayers, _ := entry.Get("layers")
		if !samePolygons(state.Layers, fixturePolygons(wantLayers)) {
			t.Errorf("%s/%s layers mismatch: %s", id, paperID, describePolygons(state.Layers, fixturePolygons(wantLayers)))
		}
		wantGroups, _ := entry.Get("layerGroups")
		if len(wantGroups.Array) != len(state.LayerGroups) {
			t.Fatalf("%s/%s layerGroups count %d != %d", id, paperID, len(state.LayerGroups), len(wantGroups.Array))
		}
		for i, group := range wantGroups.Array {
			if int(group.Number) != state.LayerGroups[i] {
				t.Fatalf("%s/%s layerGroups[%d] %d != %d", id, paperID, i, state.LayerGroups[i], int(group.Number))
			}
		}
		for _, name := range []string{"flightLayers", "wingLayers", "bodySideLayers"} {
			want, present := entry.Get(name)
			if !present || want.Kind == jsjson.Null {
				continue
			}
			var got []Polygon
			switch name {
			case "flightLayers":
				got = state.FlightLayers
			case "wingLayers":
				got = state.WingLayers
			case "bodySideLayers":
				got = state.BodySideLayers
			}
			if !samePolygons(got, fixturePolygons(want)) {
				t.Errorf("%s/%s %s mismatch: got %d, want %d", id, paperID, name, len(got), len(want.Array))
			}
		}
		if wantAxis, present := entry.Get("bodyAxisX"); present && wantAxis.Kind == jsjson.Number {
			if state.BodyAxisX == nil || math.Abs(*state.BodyAxisX-wantAxis.Number) > 1e-12 {
				t.Errorf("%s/%s bodyAxisX mismatch", id, paperID)
			}
		}
	}
}

func TestAreaConservationAcrossBaseline(t *testing.T) {
	fixture, err := jsjson.Parse(readGolden(t, "replay", "layers-49.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range fixture.Array {
		id, _ := entry.Get("id")
		paperID, _ := entry.Get("paper")
		paper, ok := paperdata.PaperByID(paperID.String)
		if !ok {
			t.Fatalf("unknown paper %s", paperID.String)
		}
		program := loadProgram(t, id.String)
		state, err := Replay(Sheet{Width: paper.Width, Height: paper.Height}, len(program), program)
		if err != nil {
			t.Fatal(err)
		}
		total := 0.0
		for _, layer := range state.Layers {
			total += Area(layer)
		}
		want := paper.Width * paper.Height
		if math.Abs(total-want) > 1e-9 {
			t.Errorf("%s/%s area %v != %v", id.String, paperID.String, total, want)
		}
	}
}

func TestInvalidUnfoldAndTranslatedArea(t *testing.T) {
	step := FoldStep{}
	step.UnfoldToStep = intPtr(4)
	if _, err := Replay(Sheet{Width: 0.21, Height: 0.297}, 1, []FoldStep{step}); err == nil {
		t.Fatal("expected invalid unfold step error")
	}
	translated := Polygon{
		{X: 1e6, Y: 1e6}, {X: 1e6 + 2, Y: 1e6}, {X: 1e6 + 2, Y: 1e6 + 1}, {X: 1e6, Y: 1e6 + 1},
	}
	if got := Area(translated); math.Abs(got-2) > 1e-9 {
		t.Fatalf("translated area %v", got)
	}
}

func intPtr(v int) *int { return &v }

func TestProgramSignaturesMatchGolden(t *testing.T) {
	sigs, err := jsjson.Parse(readGolden(t, "signatures.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range sigs.Object {
		if m.Key == "__designSample" {
			continue
		}
		steps, err := jsjson.Parse(readGolden(t, "planes", m.Key+".steps.json"))
		if err != nil {
			t.Fatal(err)
		}
		got := jsjson.FNV1aString(string(jsjson.Marshal(jsjson.StripMembers(steps, "title", "description"))))
		want, _ := m.Value.Get("programSignature")
		if got != want.String {
			t.Errorf("%s signature %s != %s", m.Key, got, want.String)
		}
	}
}

func TestTopologyMatchesGolden(t *testing.T) {
	for _, id := range []string{"dart", "suzanne", "mach5", "skyking", "nakamura", "zerofighter", "blackburn"} {
		program := loadProgram(t, id)
		got, err := TraceTopology(Sheet{Width: 0.21, Height: 0.297}, program, len(program))
		if err != nil {
			t.Fatalf("%s topology: %v", id, err)
		}
		var want Topology
		if err := json.Unmarshal(readGolden(t, "topology", id+".json"), &want); err != nil {
			t.Fatal(err)
		}
		if len(got.Patches) != len(want.Patches) || len(got.Creases) != len(want.Creases) {
			t.Fatalf("%s topology counts %d/%d vs %d/%d", id, len(got.Patches), len(want.Patches), len(got.Creases), len(want.Creases))
		}
		for i := range got.Patches {
			g, w := got.Patches[i], want.Patches[i]
			if g.ID != w.ID || g.SourceBox != w.SourceBox || g.Side != w.Side ||
				g.Layer != w.Layer || g.CreatedAtStep != w.CreatedAtStep || !samePolygon(g.Polygon, w.Polygon) ||
				!sameStrings(g.Ancestry, w.Ancestry) || !sameStringPtr(g.CreaseID, w.CreaseID) {
				t.Fatalf("%s patch %d mismatch\n got %+v\nwant %+v", id, i, g, w)
			}
		}
		for i := range got.Creases {
			if got.Creases[i] != want.Creases[i] {
				t.Fatalf("%s crease %d mismatch: %+v vs %+v", id, i, got.Creases[i], want.Creases[i])
			}
		}
		if area := TopologyMaterialArea(got); math.Abs(area-0.21*0.297) > 1e-9 {
			t.Errorf("%s topology material area %v", id, area)
		}
	}
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func sameStringPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func TestGeometryPrimitives(t *testing.T) {
	square := Polygon{{X: 0, Y: 0}, {X: 2, Y: 0}, {X: 2, Y: 1}, {X: 0, Y: 1}}
	if got := Area(square); math.Abs(got-2) > 1e-15 {
		t.Fatalf("area %v", got)
	}
	c := Centroid(square)
	if math.Abs(c.X-1) > 1e-15 || math.Abs(c.Y-0.5) > 1e-15 {
		t.Fatalf("centroid %+v", c)
	}
	p := Point{X: 0, Y: 0}
	reflected := Reflect(p, Point{X: 0.5, Y: 0}, Point{X: 0.5, Y: 1})
	if math.Abs(reflected.X-1) > 1e-15 {
		t.Fatalf("reflect %+v", reflected)
	}
}

func TestTuckIndexContinuity(t *testing.T) {
	index, err := TuckIndex([]int{0, 1, 2, 1}, 2)
	if err != nil || index != 1 {
		t.Fatalf("index=%d err=%v", index, err)
	}
	if _, err := TuckIndex([]int{1, 0, 1, 2}, 2); err == nil {
		t.Fatal("expected discontinuous group error")
	}
}

func TestReplayEmptyAndOutOfRange(t *testing.T) {
	steps := loadProgram(t, "dart")
	state, err := Replay(Sheet{Width: 0.21, Height: 0.297}, 0, steps)
	if err != nil || state.Step != 0 || len(state.Layers) != 1 {
		t.Fatalf("empty replay %+v %v", state, err)
	}
	full, err := Replay(Sheet{Width: 0.21, Height: 0.297}, 999, steps)
	if err != nil || full.Step != len(steps) {
		t.Fatalf("clamped replay %+v %v", full, err)
	}
}

func TestGoldenDirectoryAccessible(t *testing.T) {
	if _, err := os.Stat(filepath.Join(testutil.GoldenDir("v6"), "MANIFEST.json")); err != nil {
		t.Fatal(err)
	}
}
