package fold

import (
	"encoding/json"
	"os"
	"testing"

	"foldfly/internal/compat/jsjson"
	"foldfly/internal/paperdata"
	"foldfly/internal/testutil"
)

func TestEmbeddedPlaneCatalogIsAuthoritative(t *testing.T) {
	index, err := LoadPlaneIndex()
	if err != nil {
		t.Fatal(err)
	}
	wantIDs := []string{"dart", "suzanne", "mach5", "skyking", "nakamura", "zerofighter", "blackburn"}
	if len(index.PlaneIDs) != len(wantIDs) {
		t.Fatalf("plane count %d", len(index.PlaneIDs))
	}
	for i, id := range wantIDs {
		if index.PlaneIDs[i] != id {
			t.Fatalf("plane order at %d: %s != %s", i, index.PlaneIDs[i], id)
		}
	}
	goldenSigs, err := jsjson.Parse(readGolden(t, "signatures.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, info := range index.Planes {
		steps, err := LoadPlaneSteps(info.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(steps) != info.StepCount {
			t.Fatalf("%s step count", info.ID)
		}
		entry, _ := goldenSigs.Get(info.ID)
		want, _ := entry.Get("programSignature")
		if want.String != info.ProgramSignature {
			t.Errorf("%s signature %s != golden %s", info.ID, info.ProgramSignature, want.String)
		}
		raw, err := os.ReadFile(testutil.GoldenFile("v6", "planes", info.ID+".steps.json"))
		if err != nil {
			t.Fatal(err)
		}
		var goldenSteps []FoldStep
		if err := json.Unmarshal(raw, &goldenSteps); err != nil {
			t.Fatal(err)
		}
		if len(goldenSteps) != len(steps) {
			t.Fatalf("%s golden step count mismatch", info.ID)
		}
	}
}

func TestEmbeddedPlanesReplayMatchesGolden(t *testing.T) {
	stepsByID, err := AllPlaneSteps()
	if err != nil {
		t.Fatal(err)
	}
	for id, steps := range stepsByID {
		for _, paper := range paperdata.Papers {
			state, err := Replay(Sheet{Width: paper.Width, Height: paper.Height}, len(steps), steps)
			if err != nil {
				t.Fatalf("%s/%s: %v", id, paper.ID, err)
			}
			total := 0.0
			for _, layer := range state.Layers {
				total += Area(layer)
			}
			if want := paper.Width * paper.Height; absDiff(total, want) > 1e-9 {
				t.Errorf("%s/%s area %v != %v", id, paper.ID, total, want)
			}
		}
	}
}

func absDiff(a, b float64) float64 {
	if a > b {
		return a - b
	}
	return b - a
}
