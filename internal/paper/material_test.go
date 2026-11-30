package paper

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"
	"testing"

	"foldfly/internal/testutil"
)

type materialFixture struct {
	Grades   []Grade `json:"grades"`
	Profiles []struct {
		Grade   string          `json:"grade"`
		GSM     float64         `json:"gsm"`
		Profile MaterialProfile `json:"profile"`
	} `json:"profiles"`
}

func loadMaterialFixture(t *testing.T) materialFixture {
	t.Helper()
	path := testutil.GoldenFile("v6", "paper", "materials.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden fixture: %v", err)
	}
	var f materialFixture
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatalf("decode golden fixture: %v", err)
	}
	return f
}

func assertSameBits(t *testing.T, label string, got, want float64) {
	t.Helper()
	if math.Float64bits(got) != math.Float64bits(want) {
		t.Errorf("%s: got %.17g (%016x), want %.17g (%016x)", label, got, math.Float64bits(got), want, math.Float64bits(want))
	}
}

// TestMaterialProfilesGolden compares all 8 grades × 3 grammatures against the
// read-only v6 fixture. Bit equality is intentional: the fixture stores exact
// JS float64 results, including their last-ULP differences from Go's math.Pow
// and from compile-time constant folding.
func TestMaterialProfilesGolden(t *testing.T) {
	f := loadMaterialFixture(t)
	if len(f.Profiles) != 24 {
		t.Fatalf("expected 24 golden profiles, got %d", len(f.Profiles))
	}
	for _, entry := range f.Profiles {
		label := fmt.Sprintf("%s/%g", entry.Grade, entry.GSM)
		got, err := NewMaterialProfile(GradeID(entry.Grade), entry.GSM)
		if err != nil {
			t.Errorf("%s: MaterialProfile: %v", label, err)
			continue
		}
		if got.Grade.ID != GradeID(entry.Grade) || got.GSM != entry.GSM {
			t.Errorf("%s: fixture keys disagree with profile keys", label)
		}
		if !reflect.DeepEqual(got.Grade, entry.Profile.Grade) {
			t.Errorf("%s: grade metadata mismatch\n got: %+v\nwant: %+v", label, got.Grade, entry.Profile.Grade)
		}
		checks := []struct {
			name string
			got  float64
			want float64
		}{
			{"thickness", got.Thickness, entry.Profile.Thickness},
			{"bulkDensity", got.BulkDensity, entry.Profile.BulkDensity},
			{"bendingStiffnessMD", got.BendingStiffnessMD, entry.Profile.BendingStiffnessMD},
			{"bendingStiffnessCD", got.BendingStiffnessCD, entry.Profile.BendingStiffnessCD},
			{"anisotropy", got.Anisotropy, entry.Profile.Anisotropy},
			{"minFoldRadius", got.MinFoldRadius, entry.Profile.MinFoldRadius},
			{"creaseCrispness", got.CreaseCrispness, entry.Profile.CreaseCrispness},
		}
		for _, c := range checks {
			assertSameBits(t, label+" "+c.name, c.got, c.want)
		}
	}
}

func TestGradeCatalogGolden(t *testing.T) {
	f := loadMaterialFixture(t)
	if len(f.Grades) != 8 {
		t.Fatalf("expected 8 grades, got %d", len(f.Grades))
	}
	if !reflect.DeepEqual(Grades, f.Grades) {
		t.Errorf("grade catalog mismatch\n got: %+v\nwant: %+v", Grades, f.Grades)
	}
	for _, g := range Grades {
		if !IsGradeID(g.ID) {
			t.Errorf("IsGradeID(%q) = false", g.ID)
		}
		got, err := PaperGrade(g.ID)
		if err != nil || !reflect.DeepEqual(got, g) {
			t.Errorf("PaperGrade(%q) = %+v, %v", g.ID, got, err)
		}
	}
	if IsGradeID(GradeID("unknown")) {
		t.Error("unknown grade accepted")
	}
	if _, err := PaperGrade(GradeID("unknown")); err == nil {
		t.Error("unknown grade did not fail")
	}
}

func TestMaterialIndividualFormulae(t *testing.T) {
	p, err := NewMaterialProfile(GradeCopy, 80)
	if err != nil {
		t.Fatal(err)
	}
	thickness, err := Thickness(GradeCopy, 80)
	if err != nil {
		t.Fatal(err)
	}
	density, err := BulkDensity(GradeCopy, 80)
	if err != nil {
		t.Fatal(err)
	}
	bMD, err := BendingStiffness(GradeCopy, 80, MD)
	if err != nil {
		t.Fatal(err)
	}
	bCD, err := BendingStiffness(GradeCopy, 80, CD)
	if err != nil {
		t.Fatal(err)
	}
	anisotropy, err := StiffnessAnisotropy(GradeCopy)
	if err != nil {
		t.Fatal(err)
	}
	radius, err := MinFoldRadius(GradeCopy, 80)
	if err != nil {
		t.Fatal(err)
	}
	crispness, err := CreaseCrispness(GradeCopy)
	if err != nil {
		t.Fatal(err)
	}
	got := []struct {
		name string
		got  float64
		want float64
	}{
		{"Thickness", thickness, p.Thickness},
		{"BulkDensity", density, p.BulkDensity},
		{"BendingStiffness MD", bMD, p.BendingStiffnessMD},
		{"BendingStiffness CD", bCD, p.BendingStiffnessCD},
		{"StiffnessAnisotropy", anisotropy, p.Anisotropy},
		{"MinFoldRadius", radius, p.MinFoldRadius},
		{"CreaseCrispness", crispness, p.CreaseCrispness},
	}
	for _, c := range got {
		assertSameBits(t, c.name, c.got, c.want)
	}
	// TS `t ** 3` is correctly rounded; Go's math.Pow/stepwise multiply is 1 ULP
	// low here (6.699218749999999e-13 instead of 6.69921875e-13).
	gsm70 := 70.0
	t70 := 1.25 * gsm70 * 1e-6
	assertSameBits(t, "cube3(copy 70)", cube3(t70), 6.69921875e-13)
}

func TestMaterialRejectsInvalidInputs(t *testing.T) {
	for _, gsm := range []float64{0, -1, math.NaN(), math.Inf(1), math.Inf(-1)} {
		if _, err := NewMaterialProfile(GradeCopy, gsm); err == nil {
			t.Errorf("MaterialProfile accepted gsm=%v", gsm)
		}
		if _, err := Thickness(GradeCopy, gsm); err == nil {
			t.Errorf("Thickness accepted gsm=%v", gsm)
		}
	}
	if _, err := NewMaterialProfile(GradeID("bogus"), 80); err == nil {
		t.Error("MaterialProfile accepted unknown grade")
	}
	if _, err := BendingStiffness(GradeID("bogus"), 80, MD); err == nil {
		t.Error("BendingStiffness accepted unknown grade")
	}
}

// TestMaterialMonotonicity holds across every grade for the three supported
// grammatures; these are empirical interval invariants, not fitted parameters.
func TestMaterialMonotonicity(t *testing.T) {
	for _, g := range Grades {
		p70, err := NewMaterialProfile(g.ID, 70)
		if err != nil {
			t.Fatal(err)
		}
		p80, err := NewMaterialProfile(g.ID, 80)
		if err != nil {
			t.Fatal(err)
		}
		p100, err := NewMaterialProfile(g.ID, 100)
		if err != nil {
			t.Fatal(err)
		}
		profiles := []MaterialProfile{p70, p80, p100}
		for i := 1; i < len(profiles); i++ {
			prev, cur := profiles[i-1], profiles[i]
			if !(cur.Thickness > prev.Thickness) || !(cur.BendingStiffnessMD > prev.BendingStiffnessMD) || !(cur.BendingStiffnessCD > prev.BendingStiffnessCD) {
				t.Errorf("%s: thickness/stiffness not increasing at %d", g.ID, i)
			}
			if math.Abs(cur.BulkDensity-prev.BulkDensity) > 1e-9*math.Max(1, prev.BulkDensity) {
				t.Errorf("%s: bulk density changed with grammature", g.ID)
			}
			assertSameBits(t, string(g.ID)+" minFoldRadius=6t", cur.MinFoldRadius, 6*cur.Thickness)
		}
		if !(p80.Anisotropy > 1) || !(p80.BendingStiffnessMD > p80.BendingStiffnessCD) {
			t.Errorf("%s: anisotropy invariants failed", g.ID)
		}
		if p80.CreaseCrispness < 0 || p80.CreaseCrispness > 1 {
			t.Errorf("%s: crispness outside [0,1]", g.ID)
		}
	}
	// TS documented ordering for the main office grades.
	order := []GradeID{GradeLaser, GradeCopy, GradeCoated, GradeOrigami, GradeNews}
	for i := 1; i < len(order); i++ {
		a, _ := CreaseCrispness(order[i-1])
		b, _ := CreaseCrispness(order[i])
		if !(a > b) {
			t.Errorf("crispness ordering violated: %s=%g <= %s=%g", order[i-1], a, order[i], b)
		}
	}
}
