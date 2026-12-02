package aero

import (
	"math"

	"foldfly/internal/aero/flight3d"
	"foldfly/internal/fold"
	"foldfly/internal/model"
)

// CheckLevel mirrors CheckLevel in src/fold/flight-check.ts.
type CheckLevel string

const (
	CheckOK      CheckLevel = "ok"
	CheckCaution CheckLevel = "caution"
	CheckBlock   CheckLevel = "block"
)

// StructureIssue is one failed gate with its stable code.
type StructureIssue struct {
	Level   CheckLevel
	Code    string
	Message string
}

// StructureMetrics carries the measured values behind the verdict.
type StructureMetrics struct {
	MaterialAreaM2 float64
	WingAreaM2     float64
	MassKg         float64
	StaticMargin   float64
	WingLoading    float64
	InertiaValid   bool
}

// StructureCheck is the pre-flight structural verdict, mirroring
// StructureCheck: 'block' cannot be simulated, 'caution' flies poorly,
// anything else is clear to fly.
type StructureCheck struct {
	Level   CheckLevel
	Issues  []StructureIssue
	Metrics StructureMetrics
}

// CheckFlightReady ports checkFlightReady (src/fold/flight-check.ts): the
// same gates in the same order with the same codes. It lives in aero (not
// fold) because the verdict consumes the extracted Aero, and fold already
// feeds aero.
func CheckFlightReady(state fold.FoldState, sheet fold.Sheet, program []fold.FoldStep, a model.Aero, gsm float64) StructureCheck {
	_ = program
	check := StructureCheck{Level: CheckOK}
	add := func(level CheckLevel, code, message string) {
		check.Issues = append(check.Issues, StructureIssue{Level: level, Code: code, Message: message})
	}
	materialArea := 0.0
	for _, p := range state.Layers {
		materialArea += fold.Area(p)
	}
	expected := sheet.Width * sheet.Height
	if math.IsNaN(gsm) || math.IsInf(gsm, 0) || gsm <= 0 {
		add(CheckBlock, "GSM_INVALID", "纸张克重无效")
	}
	if !(materialArea > 0) || math.Abs(materialArea-expected) > expected*1e-3 {
		add(CheckBlock, "MATERIAL_AREA", "材料面积不守恒,无法计算质量")
	}
	if !(a.Mass > 0) || math.IsNaN(a.Mass) || math.IsInf(a.Mass, 0) {
		add(CheckBlock, "MASS_INVALID", "质量无效")
	}
	if !(a.WingArea > 1e-8) || math.IsNaN(a.WingArea) || math.IsInf(a.WingArea, 0) {
		add(CheckBlock, "NO_AERO_AREA", "无有效气动面积,无法飞行")
	}
	if !(a.Span > 0) || !(a.Chord > 0) {
		add(CheckBlock, "GEOMETRY_DEGENERATE", "翼展或弦长退化")
	}
	if math.IsNaN(a.CG.X) || math.IsInf(a.CG.X, 0) || math.IsNaN(a.CG.Y) || math.IsInf(a.CG.Y, 0) {
		add(CheckBlock, "CG_INVALID", "重心无法计算")
	}
	faces := state.ViewFaces3d
	if len(faces) == 0 {
		faces = state.MassFaces3d
	}
	inertiaValid := false
	if tensor, err := flight3d.InertiaFromFaces(faces, gsm); err == nil {
		finitePositive := func(v float64) bool {
			return !math.IsNaN(v) && !math.IsInf(v, 0) && v > 0
		}
		inertiaValid = tensor.Mass > 0 && finitePositive(tensor.Ixx) && finitePositive(tensor.Iyy) && finitePositive(tensor.Izz)
	}
	if !inertiaValid {
		add(CheckBlock, "INERTIA_INVALID", "惯性张量无效或不可逆")
	}
	if len(faces) > 4000 {
		add(CheckBlock, "COMPLEXITY", "几何复杂度超出已验证范围")
	}
	metrics := AeroMetrics(a)
	if math.IsNaN(metrics.StaticMargin) || math.IsInf(metrics.StaticMargin, 0) {
		add(CheckBlock, "SM_INVALID", "静稳定裕度无法计算")
	}
	if metrics.StaticMargin < 0 {
		add(CheckCaution, "UNSTABLE", "静稳定余量为负:飞机可能俯仰发散,但模型仍可计算其运动")
	}
	if a.AspectRatio < 0.5 {
		add(CheckCaution, "LOW_AR", "展弦比极低:升力效率差")
	}
	if metrics.WingLoading > 60 {
		add(CheckCaution, "HEAVY", "翼载荷过高:飞行表现会很差")
	}
	if len(check.Issues) > 0 {
		check.Level = CheckCaution
		for _, issue := range check.Issues {
			if issue.Level == CheckBlock {
				check.Level = CheckBlock
				break
			}
		}
	}
	check.Metrics = StructureMetrics{
		MaterialAreaM2: materialArea,
		WingAreaM2:     a.WingArea,
		MassKg:         a.Mass,
		StaticMargin:   metrics.StaticMargin,
		WingLoading:    metrics.WingLoading,
		InertiaValid:   inertiaValid,
	}
	return check
}
