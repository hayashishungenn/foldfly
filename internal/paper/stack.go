package paper

import "math"

// DefaultCompaction is the empirical crease compaction factor (0.85 in the TS baseline).
const DefaultCompaction = 0.85

// ThicknessModel gives single-sheet and compacted local thicknesses.
type ThicknessModel struct {
	SingleSheetM float64
	Compaction   float64
}

// NewThicknessModel builds the thickness model for a material profile.
func NewThicknessModel(profile MaterialProfile) ThicknessModel {
	return ThicknessModel{SingleSheetM: profile.Thickness, Compaction: DefaultCompaction}
}

// Stack returns the compacted thickness of n layers; layers < 1 count as 1.
// An optional compaction overrides the empirical default.
func (m ThicknessModel) Stack(layers float64, compaction ...float64) float64 {
	comp := m.Compaction
	if len(compaction) > 0 {
		comp = compaction[0]
	}
	return math.Max(1, layers) * m.SingleSheetM * comp
}

// Local returns the compacted local fold thickness of n layers (layers < 1 → 1).
func (m ThicknessModel) Local(layers float64) float64 {
	return math.Max(1, layers) * m.SingleSheetM * m.Compaction
}

// StructuralStiffness bounds the stiffness of a multilayer fold. Bonded is the
// fully glued upper bound, slip the fully sliding lower bound; nominal is the
// geometric mean. These are estimates, not measurements.
type StructuralStiffness struct {
	Bonded     float64
	Slip       float64
	Nominal    float64
	Ratio      float64
	Assumption string
}

const stiffnessAssumption = "层间完全黏合为刚度上界、完全滑移为下界;nominal 取几何中值,未考虑层间摩擦与折痕取向差异"

// StructuralStiffnessOf computes bonded/slip bounds for a layer count.
// Layers are rounded to the nearest integer (TS Math.round) and clamped to >= 1.
// As in the TS baseline, an omitted direction means MD.
func StructuralStiffnessOf(profile MaterialProfile, layers float64, dir ...Direction) StructuralStiffness {
	direction := MD
	if len(dir) > 0 {
		direction = dir[0]
	}
	n := math.Max(1, math.Round(layers))
	b := profile.BendingStiffnessMD
	if direction != MD {
		b = profile.BendingStiffnessCD
	}
	bonded := math.Pow(n, 3) * b
	slip := n * b
	return StructuralStiffness{
		Bonded:     bonded,
		Slip:       slip,
		Nominal:    math.Sqrt(bonded * slip),
		Ratio:      bonded / slip,
		Assumption: stiffnessAssumption,
	}
}

// CreaseThickness returns the sandwich approximation at a crease: compacted
// layer stack plus half of the rounded fold (capped at half a sheet).
func CreaseThickness(profile MaterialProfile, layers float64) float64 {
	t := profile.Thickness
	n := math.Max(1, layers)
	return n*t + math.Min(t, 2*profile.MinFoldRadius*0.5)*0.5
}
