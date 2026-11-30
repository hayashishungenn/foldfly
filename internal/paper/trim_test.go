package paper

import (
	"math"
	"reflect"
	"testing"

	"foldfly/internal/model"
)

func sampleAero() model.Aero {
	return model.Aero{
		Mass: 0.0049, Span: 0.2, WingArea: 0.01, AspectRatio: 4,
		Chord: 0.05, WettedArea: 0.04, NoseY: 0.297,
	}
}

func TestDefaultTrim(t *testing.T) {
	if TrimVersion != 1 {
		t.Errorf("TrimVersion = %d, want 1", TrimVersion)
	}
	if !IsDefaultTrim(DefaultTrim) {
		t.Errorf("DefaultTrim is not default: %+v", DefaultTrim)
	}
	validated, err := ValidateTrim(DefaultTrim)
	if err != nil || validated != DefaultTrim {
		t.Errorf("ValidateTrim(DefaultTrim) = %+v, %v", validated, err)
	}
	aero := sampleAero()
	got, err := TrimAero(aero, DefaultTrim)
	if err != nil || !reflect.DeepEqual(got, aero) {
		t.Errorf("TrimAero(default) = %+v, %v", got, err)
	}
	if IsDefaultTrim(TrimConfig{TrailingEdge: 1e-12}) {
		t.Error("non-zero trim treated as default")
	}
}

func TestValidateTrimBoundaries(t *testing.T) {
	valid := []TrimConfig{
		{DihedralLeft: -20, DihedralRight: 20, Winglet: -90, TrailingEdge: -10},
		{DihedralLeft: 20, DihedralRight: -20, Winglet: 90, TrailingEdge: 10},
		{},
	}
	for _, trim := range valid {
		if _, err := ValidateTrim(trim); err != nil {
			t.Errorf("ValidateTrim(%+v) rejected: %v", trim, err)
		}
	}
	invalid := []TrimConfig{
		{DihedralLeft: 20.0001},
		{DihedralRight: -20.0001},
		{Winglet: 90.0001},
		{TrailingEdge: 10.0001},
		{TrailingEdge: -10.0001},
		{DihedralLeft: math.NaN()},
		{DihedralRight: math.Inf(1)},
		{Winglet: math.Inf(-1)},
		{TrailingEdge: math.NaN()},
	}
	for _, trim := range invalid {
		if _, err := ValidateTrim(trim); err == nil {
			t.Errorf("ValidateTrim(%+v) accepted invalid value", trim)
		}
	}
}

func TestApplyTrim(t *testing.T) {
	aero := sampleAero()
	trim := TrimConfig{DihedralLeft: 10, DihedralRight: 20, Winglet: 30, TrailingEdge: 5}
	effect, err := ApplyTrim(aero, trim)
	if err != nil {
		t.Fatal(err)
	}
	gl := 10 * math.Pi / 180
	gr := 20 * math.Pi / 180
	left := 0.1 * math.Cos(gl)
	right := 0.1 * math.Cos(gr)
	closeTo(t, "span", effect.Span, left+right)
	closeTo(t, "wingArea", effect.WingArea, aero.WingArea*(math.Cos(gl)+math.Cos(gr))/2)
	closeTo(t, "aspectRatio", effect.AspectRatio, effect.Span*effect.Span/effect.WingArea)
	closeTo(t, "asymmetry", effect.Asymmetry, math.Abs(left-right)/(left+right))
	closeTo(t, "alpha0Offset", effect.Alpha0Offset, 5*math.Pi/180*0.5)
	if effect.GeometryOnly.WingletAngleDeg != 30 || effect.GeometryOnly.Note == "" {
		t.Errorf("unexpected geometryOnly: %+v", effect.GeometryOnly)
	}

	// Symmetric dihedral shrinks span/area but leaves asymmetry at zero.
	symmetric, err := ApplyTrim(aero, TrimConfig{DihedralLeft: 15, DihedralRight: 15})
	if err != nil {
		t.Fatal(err)
	}
	closeTo(t, "symmetric asymmetry", symmetric.Asymmetry, 0)
	closeTo(t, "symmetric span", symmetric.Span, aero.Span*math.Cos(15*math.Pi/180))
	if symmetric.WingArea >= aero.WingArea || symmetric.AspectRatio <= 0 {
		t.Error("dihedral projection did not shrink the wing as expected")
	}
}

func TestApplyTrimDegenerate(t *testing.T) {
	effect, err := ApplyTrim(model.Aero{AspectRatio: 7}, TrimConfig{DihedralLeft: 5})
	if err != nil {
		t.Fatal(err)
	}
	closeTo(t, "zero-span asymmetry", effect.Asymmetry, 0)
	closeTo(t, "zero-area aspect fallback", effect.AspectRatio, 7)
	if _, err := ApplyTrim(sampleAero(), TrimConfig{Winglet: 91}); err == nil {
		t.Error("ApplyTrim accepted invalid trim")
	}
}

func TestTrimAero(t *testing.T) {
	aero := sampleAero()
	trim := TrimConfig{TrailingEdge: -5}
	got, err := TrimAero(aero, trim)
	if err != nil {
		t.Fatal(err)
	}
	effect, _ := ApplyTrim(aero, trim)
	closeTo(t, "trimmed span", got.Span, effect.Span)
	closeTo(t, "trimmed area", got.WingArea, effect.WingArea)
	closeTo(t, "trimmed aspect", got.AspectRatio, effect.AspectRatio)
	closeTo(t, "mass unchanged", got.Mass, aero.Mass)
	closeTo(t, "nose unchanged", got.NoseY, aero.NoseY)
	if got.Chord != aero.Chord || got.WettedArea != aero.WettedArea {
		t.Error("TrimAero changed non-geometric fields")
	}
}

func TestSpringBack(t *testing.T) {
	p, err := NewMaterialProfile(GradeCopy, 80)
	if err != nil {
		t.Fatal(err)
	}
	want := 20 * (1 - p.Grade.CreaseRetention)
	closeTo(t, "copy layers=1 spring-back", WingSpringBackDeg(p, 1), want)
	closeTo(t, "natural open angle", NaturalOpenAngleDeg(p, 1), 90-want)
	previous := -1.0
	for _, layers := range []float64{1, 2, 4, 8} {
		value := WingSpringBackDeg(p, layers)
		if value <= previous {
			t.Errorf("spring-back not increasing at %g layers", layers)
		}
		if value < 0 || value > 30 {
			t.Errorf("spring-back outside [0,30]: %g", value)
		}
		previous = value
	}
	closeTo(t, "negative layers clamp", WingSpringBackDeg(p, -5), want)

	high := p
	high.Grade.CreaseRetention = -5
	closeTo(t, "upper clamp", WingSpringBackDeg(high, 8), 30)
	low := p
	low.Grade.CreaseRetention = 5
	closeTo(t, "lower clamp", WingSpringBackDeg(low, 8), 0)

	for _, grade := range Grades {
		profile, err := NewMaterialProfile(grade.ID, 80)
		if err != nil {
			t.Fatal(err)
		}
		angle := NaturalOpenAngleDeg(profile, 4)
		if !(angle >= 60 && angle <= 90) {
			t.Errorf("%s: natural open angle out of range: %g", grade.ID, angle)
		}
	}
}
