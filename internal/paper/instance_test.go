package paper

import (
	"encoding/json"
	"math"
	"os"
	"reflect"
	"testing"

	"foldfly/internal/fold"
	"foldfly/internal/paperdata"
	"foldfly/internal/testutil"
)

type paperFixture struct {
	Papers  []PaperSize `json:"papers"`
	Weights []int       `json:"weights"`
}

func loadPaperFixture(t *testing.T) paperFixture {
	t.Helper()
	path := testutil.GoldenFile("v6", "paper", "materials.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden fixture: %v", err)
	}
	var f paperFixture
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatalf("decode golden fixture: %v", err)
	}
	return f
}

// TestBuiltinSizesGolden uses the same read-only fixture that stores the TS
// papers/weights catalog; dimensions and weights originate in internal/paperdata.
func TestBuiltinSizesGolden(t *testing.T) {
	f := loadPaperFixture(t)
	got := BuiltinSizes()
	if len(got) != len(f.Papers) {
		t.Fatalf("got %d sheets, want %d", len(got), len(f.Papers))
	}
	for i := range f.Papers {
		if !reflect.DeepEqual(got[i], f.Papers[i]) {
			t.Errorf("sheet %d: got %+v, want %+v", i, got[i], f.Papers[i])
		}
	}
	if len(paperdata.Weights) != len(f.Weights) {
		t.Fatalf("got %d weights, want %d", len(paperdata.Weights), len(f.Weights))
	}
	for i, w := range paperdata.Weights {
		if float64(w) != float64(f.Weights[i]) {
			t.Errorf("weight %d: got %d, want %d", i, w, f.Weights[i])
		}
	}
	for _, p := range got {
		if _, err := BuiltinSize(p.ID); err != nil {
			t.Errorf("BuiltinSize(%q): %v", p.ID, err)
		}
	}
	if _, err := BuiltinSize(PaperSizeID("unknown")); err == nil {
		t.Error("unknown built-in size accepted")
	}
}

func TestInstanceMassFormula(t *testing.T) {
	total := 0
	for _, size := range BuiltinSizes() {
		for _, weight := range paperdata.Weights {
			for _, grade := range Grades {
				gsm := float64(weight)
				inst, err := MakeInstance(size.ID, grade.ID, gsm)
				if err != nil {
					t.Fatalf("%s/%s/%g: %v", size.ID, grade.ID, gsm, err)
				}
				res, err := ResolveInstance(inst)
				if err != nil {
					t.Fatal(err)
				}
				area := size.Width * size.Height
				wantMass := area * gsm / 1000
				assertSameBits(t, string(size.ID)+" area", res.AreaM2, area)
				assertSameBits(t, string(size.ID)+" mass", res.MassKg, wantMass)
				if res.Size.Width != size.Width || res.Size.Height != size.Height {
					t.Errorf("%s: resolved dimensions differ", size.ID)
				}
				p, _ := NewMaterialProfile(grade.ID, gsm)
				if !reflect.DeepEqual(res.Material, p) {
					t.Errorf("%s/%s/%g: resolved profile differs", size.ID, grade.ID, gsm)
				}
				total++
			}
		}
	}
	if total != 7*3*8 {
		t.Errorf("expected 168 instance combinations, got %d", total)
	}
}

func TestMassIgnoresThickness(t *testing.T) {
	a, err := MakeInstance("a4", GradeCopy, 80)
	if err != nil {
		t.Fatal(err)
	}
	b, err := MakeInstance("a4", GradeTissue, 80)
	if err != nil {
		t.Fatal(err)
	}
	ra, _ := ResolveInstance(a)
	rb, _ := ResolveInstance(b)
	assertSameBits(t, "mass independent of grade", ra.MassKg, rb.MassKg)
	if ra.Material.Thickness == rb.Material.Thickness {
		t.Error("test grades unexpectedly have identical thickness")
	}
}

func TestInstanceValidation(t *testing.T) {
	valid := []PaperInstance{
		{Size: CustomSize, Width: 0.08, Height: 0.08, Material: GradeCopy, GSM: 50},
		{Size: CustomSize, Width: 0.45, Height: 0.65, Material: GradeTissue, GSM: 160},
	}
	for _, inst := range valid {
		got, err := CustomInstance(inst.Width, inst.Height, inst.Material, inst.GSM)
		if err != nil || !reflect.DeepEqual(got, inst) {
			t.Errorf("CustomInstance(%+v) = %+v, %v", inst, got, err)
		}
	}
	invalid := []PaperInstance{
		{Size: CustomSize, Width: 0.079, Height: 0.2, Material: GradeCopy, GSM: 80},
		{Size: CustomSize, Width: 0.451, Height: 0.2, Material: GradeCopy, GSM: 80},
		{Size: CustomSize, Width: 0.2, Height: 0.079, Material: GradeCopy, GSM: 80},
		{Size: CustomSize, Width: 0.2, Height: 0.651, Material: GradeCopy, GSM: 80},
		{Size: CustomSize, Width: 0.2, Height: 0.2, Material: GradeCopy, GSM: 49},
		{Size: CustomSize, Width: 0.2, Height: 0.2, Material: GradeCopy, GSM: 161},
		{Size: CustomSize, Width: math.NaN(), Height: 0.2, Material: GradeCopy, GSM: 80},
		{Size: CustomSize, Width: 0.2, Height: math.Inf(1), Material: GradeCopy, GSM: 80},
		{Size: CustomSize, Width: 0.2, Height: 0.2, Material: GradeCopy, GSM: math.NaN()},
		{Size: CustomSize, Width: 0.2, Height: 0.2, Material: GradeID("bogus"), GSM: 80},
	}
	for _, inst := range invalid {
		if _, err := CustomInstance(inst.Width, inst.Height, inst.Material, inst.GSM); err == nil {
			t.Errorf("CustomInstance accepted %+v", inst)
		}
	}
	for _, id := range []PaperSizeID{"a6", "a3", "square"} {
		if _, err := MakeInstance(id, GradeCopy, 80); err != nil {
			t.Errorf("MakeInstance(%q): %v", id, err)
		}
	}
	if _, err := MakeInstance(PaperSizeID("bogus"), GradeCopy, 80); err == nil {
		t.Error("MakeInstance accepted unknown size")
	}
	if _, err := ResolveInstance(PaperInstance{Size: CustomSize, Width: 1, Height: 0.2, Material: GradeCopy, GSM: 80}); err == nil {
		t.Error("ResolveInstance accepted invalid instance")
	}
	// TS assertValid does not enforce grade.gsmRange: news is listed at 70 gsm
	// in the v6 fixture although its stated range is 40–60 gsm.
	if _, err := MakeInstance("a4", GradeNews, 70); err != nil {
		t.Errorf("news 70 gsm should remain legal in the TS baseline: %v", err)
	}
}

func TestAspectRatio(t *testing.T) {
	inst, err := MakeInstance("a4", GradeCopy, 80)
	if err != nil {
		t.Fatal(err)
	}
	hintW, hintH := 0.21, 0.297
	assertSameBits(t, "A4 aspect", AspectRatioOf(inst), hintH/hintW)
	square, _ := MakeInstance("square", GradeCopy, 80)
	assertSameBits(t, "square aspect", AspectRatioOf(square), 1)
}

func TestRecommendedAspect(t *testing.T) {
	if len(RecommendedAspects) != 7 {
		t.Fatalf("expected 7 aspect hints, got %d", len(RecommendedAspects))
	}
	for _, r := range RecommendedAspects {
		got, ok := RecommendedAspect(r.PlaneID)
		if !ok || !reflect.DeepEqual(got, r) {
			t.Errorf("RecommendedAspect(%q) = %+v, %v", r.PlaneID, got, ok)
		}
		if !(r.Min <= r.Max) || r.Note == "" {
			t.Errorf("invalid hint %+v", r)
		}
	}
	if _, ok := RecommendedAspect("unknown"); ok {
		t.Error("unknown plane accepted")
	}
}

func TestCheckFoldCompatibility(t *testing.T) {
	inst, err := MakeInstance("a4", GradeCopy, 80)
	if err != nil {
		t.Fatal(err)
	}
	programs, err := fold.AllPlaneSteps()
	if err != nil {
		t.Fatal(err)
	}
	if ok, reason := CheckFoldCompatibility(inst, programs["dart"]); !ok {
		t.Fatalf("a4 dart rejected: %s", reason)
	}
	// An empty program replays to the bare sheet: conserving, so compatible.
	if ok, reason := CheckFoldCompatibility(inst, nil); !ok {
		t.Fatalf("empty program rejected: %s", reason)
	}
	// A zero-size sheet cannot complete any fold.
	zero := PaperInstance{Size: CustomSize, Width: 0, Height: 0, Material: GradeCopy, GSM: 80}
	if ok, _ := CheckFoldCompatibility(zero, programs["dart"]); ok {
		t.Fatal("zero sheet accepted")
	}
}
