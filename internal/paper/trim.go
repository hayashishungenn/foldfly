package paper

import (
	"fmt"
	"math"

	"foldfly/internal/model"
)

// TrimVersion is unchanged from the TS baseline (schema has not changed).
const TrimVersion = 1

// TrimConfig contains geometric trim settings, all in degrees.
type TrimConfig struct {
	DihedralLeft  float64 `json:"dihedralLeft"`
	DihedralRight float64 `json:"dihedralRight"`
	Winglet       float64 `json:"winglet"`
	TrailingEdge  float64 `json:"trailingEdge"`
}

// DefaultTrim is the zero trim used by every folding program.
var DefaultTrim = TrimConfig{}

// TrimLimits mirrors TRIM_LIMITS in src/paper/trim.ts.
type TrimLimits struct {
	Dihedral     float64
	Winglet      float64
	TrailingEdge float64
}

var TrimBounds = TrimLimits{Dihedral: 20, Winglet: 90, TrailingEdge: 10}

// ValidateTrim rejects non-finite values or values outside ±limits; no mutation.
func ValidateTrim(trim TrimConfig) (TrimConfig, error) {
	checks := []struct {
		value float64
		max   float64
		name  string
	}{
		{trim.DihedralLeft, TrimBounds.Dihedral, "左上反角"},
		{trim.DihedralRight, TrimBounds.Dihedral, "右上反角"},
		{trim.Winglet, TrimBounds.Winglet, "翼尖小翼角"},
		{trim.TrailingEdge, TrimBounds.TrailingEdge, "后缘角度"},
	}
	for _, c := range checks {
		if math.IsNaN(c.value) || math.IsInf(c.value, 0) || math.Abs(c.value) > c.max {
			return TrimConfig{}, fmt.Errorf("%s必须在 ±%g° 内", c.name, c.max)
		}
	}
	return trim, nil
}

// IsDefaultTrim reports whether all trim angles are exactly zero.
func IsDefaultTrim(trim TrimConfig) bool {
	return trim.DihedralLeft == 0 && trim.DihedralRight == 0 && trim.Winglet == 0 && trim.TrailingEdge == 0
}

// TrimEffect is the projected geometric effect of trim, never a score multiplier.
type TrimEffect struct {
	Span         float64
	WingArea     float64
	AspectRatio  float64
	Asymmetry    float64
	Alpha0Offset float64
	GeometryOnly struct {
		WingletAngleDeg float64
		Note            string
	}
}

func rad(deg float64) float64 {
	return deg * math.Pi / 180
}

// ApplyTrim projects dihedral into span/area and trailing edge into alpha0.
// Winglet is geometry-only and does not change lift.
func ApplyTrim(aero model.Aero, trim TrimConfig) (TrimEffect, error) {
	validated, err := ValidateTrim(trim)
	if err != nil {
		return TrimEffect{}, err
	}
	gl := rad(validated.DihedralLeft)
	gr := rad(validated.DihedralRight)
	halfSpan := aero.Span / 2
	leftSpan := halfSpan * math.Cos(gl)
	rightSpan := halfSpan * math.Cos(gr)
	span := leftSpan + rightSpan
	cosAvg := (math.Cos(gl) + math.Cos(gr)) / 2
	wingArea := aero.WingArea * cosAvg
	asymmetry := 0.0
	if aero.Span > 1e-9 {
		asymmetry = math.Abs(leftSpan-rightSpan) / (leftSpan + rightSpan)
	}
	alpha0Offset := rad(validated.TrailingEdge) * 0.5
	effect := TrimEffect{
		Span:         span,
		WingArea:     wingArea,
		Asymmetry:    asymmetry,
		Alpha0Offset: alpha0Offset,
	}
	effect.GeometryOnly.WingletAngleDeg = validated.Winglet
	effect.GeometryOnly.Note = "小翼角仅作几何展示,不参与升力计算"
	if wingArea > 1e-12 {
		effect.AspectRatio = (span * span) / wingArea
	} else {
		effect.AspectRatio = aero.AspectRatio
	}
	return effect, nil
}

// TrimAero returns a geometry-trimmed copy of the aero extraction. Zero trim
// returns the input unchanged.
func TrimAero(aero model.Aero, trim TrimConfig) (model.Aero, error) {
	if IsDefaultTrim(trim) {
		return aero, nil
	}
	effect, err := ApplyTrim(aero, trim)
	if err != nil {
		return model.Aero{}, err
	}
	aero.Span = effect.Span
	aero.WingArea = effect.WingArea
	aero.AspectRatio = effect.AspectRatio
	return aero, nil
}

// WingSpringBackDeg returns the empirical natural-angle spring-back in degrees.
func WingSpringBackDeg(profile MaterialProfile, layers float64) float64 {
	retention := profile.Grade.CreaseRetention
	n := math.Max(1, layers)
	return math.Max(0, math.Min(30, 20*(1-retention)*(1+0.05*(n-1))))
}

// NaturalOpenAngleDeg is the target 90° minus spring-back.
func NaturalOpenAngleDeg(profile MaterialProfile, layers float64) float64 {
	return 90 - WingSpringBackDeg(profile, layers)
}
