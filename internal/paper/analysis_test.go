package paper

import (
	"math"
	"testing"

	"foldfly/internal/model"
)

func rect(minX, maxX, minY, maxY float64) model.Polygon {
	return model.Polygon{
		{X: minX, Y: minY},
		{X: maxX, Y: minY},
		{X: maxX, Y: maxY},
		{X: minX, Y: maxY},
	}
}

func closeTo(t *testing.T, label string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-12*math.Max(1, math.Abs(want)) {
		t.Errorf("%s: got %g, want %g", label, got, want)
	}
}

func TestWingSideAnalysisSymmetric(t *testing.T) {
	shape := FoldedShape{Layers: []model.Polygon{rect(-2, 2, 0, 1)}}
	got := WingSideAnalysis(shape)
	closeTo(t, "left area", got.LeftArea, 2)
	closeTo(t, "right area", got.RightArea, 2)
	closeTo(t, "asymmetry", got.Asymmetry, 0)
	closeTo(t, "left span", got.LeftSpan, 2)
	closeTo(t, "right span", got.RightSpan, 2)
}

func TestWingSideAnalysisAsymmetric(t *testing.T) {
	// The bbox centre is x=0; the strips cover 1 m² (left) and 2 m² (right).
	// TS clips the upward axis with sign -1 into its `left` field, so the
	// reported fields are swapped relative to sheet coordinates; keep that.
	asymmetric := []model.Polygon{rect(-2, -1, 0, 1), rect(0, 2, 0, 1)}
	shape := FoldedShape{Layers: asymmetric}
	got := WingSideAnalysis(shape)
	closeTo(t, "left area", got.LeftArea, 2)
	closeTo(t, "right area", got.RightArea, 1)
	closeTo(t, "asymmetry", got.Asymmetry, 1.0/3.0)
	closeTo(t, "left span", got.LeftSpan, 2)
	closeTo(t, "right span", got.RightSpan, 2)

	// WingLayers takes precedence over Layers (TS `wingLayers ?? layers`).
	shape.Layers = []model.Polygon{rect(-2, 2, 0, 1)}
	shape.WingLayers = asymmetric
	got = WingSideAnalysis(shape)
	closeTo(t, "wingLayers precedence", got.LeftArea, 2)
}

func TestWingSideAnalysisDegenerate(t *testing.T) {
	// TS Math.min of an empty point list is Infinity, so its centre and spans
	// are NaN; keep that degenerate signature for parity.
	for _, shape := range []FoldedShape{{}, {Layers: []model.Polygon{nil, {}}}} {
		got := WingSideAnalysis(shape)
		if got.LeftArea != 0 || got.RightArea != 0 || got.Asymmetry != 0 || !math.IsNaN(got.LeftSpan) || !math.IsNaN(got.RightSpan) {
			t.Errorf("empty wings: got %+v", got)
		}
	}
	// A degenerate line contributes no area but still defines the bbox.
	line := model.Polygon{{X: -1, Y: 0}, {X: 1, Y: 0}}
	got := WingSideAnalysis(FoldedShape{Layers: []model.Polygon{line}})
	closeTo(t, "line asymmetry", got.Asymmetry, 0)
	closeTo(t, "line span", got.LeftSpan, 1)
}

func TestWingSideAnalysisTranslationInvariant(t *testing.T) {
	base := WingSideAnalysis(FoldedShape{Layers: []model.Polygon{rect(-2, 2, 0, 1)}})
	shifted := WingSideAnalysis(FoldedShape{Layers: []model.Polygon{rect(9998, 10002, 0, 1)}})
	closeTo(t, "translated left area", shifted.LeftArea, base.LeftArea)
	closeTo(t, "translated right area", shifted.RightArea, base.RightArea)
	closeTo(t, "translated asymmetry", shifted.Asymmetry, base.Asymmetry)
}

func TestStiffnessEstimate(t *testing.T) {
	p := testProfile(t)
	got := StiffnessEstimate(p, 3)
	want := StructuralStiffnessOf(p, 3, MD)
	if !reflectDeepEqualStiffness(got.StructuralStiffness, want) {
		t.Errorf("stiffness estimate differs: %+v vs %+v", got.StructuralStiffness, want)
	}
	if got.Confidence != "经验估算:层间黏合/滑移界之间,未实测" {
		t.Errorf("unexpected confidence: %q", got.Confidence)
	}
}

func reflectDeepEqualStiffness(a, b StructuralStiffness) bool {
	return math.Float64bits(a.Bonded) == math.Float64bits(b.Bonded) &&
		math.Float64bits(a.Slip) == math.Float64bits(b.Slip) &&
		math.Float64bits(a.Nominal) == math.Float64bits(b.Nominal) &&
		math.Float64bits(a.Ratio) == math.Float64bits(b.Ratio) &&
		a.Assumption == b.Assumption
}
