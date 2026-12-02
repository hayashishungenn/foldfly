package paper

import (
	"fmt"
	"math"

	"foldfly/internal/fold"
	"foldfly/internal/paperdata"
)

// PaperSizeID is a built-in sheet id or the custom size marker.
type PaperSizeID string

const CustomSize PaperSizeID = "custom"

// PaperSize is a sheet specification (dimensions in metres).
type PaperSize struct {
	ID     PaperSizeID `json:"id"`
	Name   string      `json:"name"`
	Width  float64     `json:"width"`
	Height float64     `json:"height"`
	Hint   string      `json:"hint"`
}

// paperHints mirrors src/paper/papers.ts in the same order as paperdata.Papers.
var paperHints = []string{
	"ISO √2 长宽比标准纸，距离与滞空世界纪录同款规格",
	"美式信纸，较 A4 略宽略短，折痕比例微变",
	"150 mm 折纸方纸，翼展紧凑、俯仰响应灵敏",
	"A4 对裁尺寸，适合轻巧快速短距试飞",
	"介于 A5 与 A4 之间的作业本常用规格",
	"A4 的两倍面积，翼面更大但折层更厚，适合大幅面滑翔实验",
	"A4 四分之一，轻巧紧凑，适合桌面短距试飞",
}

// BuiltinSizes returns the built-in sheets in paperdata order (never a map order).
func BuiltinSizes() []PaperSize {
	sizes := make([]PaperSize, 0, len(paperdata.Papers))
	for i, p := range paperdata.Papers {
		hint := ""
		if i < len(paperHints) {
			hint = paperHints[i]
		}
		sizes = append(sizes, PaperSize{ID: PaperSizeID(p.ID), Name: p.Name, Width: p.Width, Height: p.Height, Hint: hint})
	}
	return sizes
}

// BuiltinSize looks up a built-in sheet; unknown ids are rejected.
func BuiltinSize(id PaperSizeID) (PaperSize, error) {
	for _, p := range BuiltinSizes() {
		if p.ID == id {
			return p, nil
		}
	}
	return PaperSize{}, fmt.Errorf("未知的纸张规格:%s", string(id))
}

// PaperInstance is one sheet/material/grammage configuration snapshot.
type PaperInstance struct {
	Size     PaperSizeID `json:"size"`
	Width    float64     `json:"width"`
	Height   float64     `json:"height"`
	Material GradeID     `json:"material"`
	GSM      float64     `json:"gsm"`
}

// CustomSizeLimits bounds custom sheet dimensions and grammature.
type CustomSizeLimits struct {
	MinWidth  float64
	MaxWidth  float64
	MinHeight float64
	MaxHeight float64
	MinGSM    float64
	MaxGSM    float64
}

// CustomLimits covers A6–A3 with a margin, as in src/paper/instance.ts.
var CustomLimits = CustomSizeLimits{
	MinWidth: 0.08, MaxWidth: 0.45, MinHeight: 0.08, MaxHeight: 0.65, MinGSM: 50, MaxGSM: 160,
}

// ValidateInstance reproduces assertValid; grade gsmRange is informational only.
func ValidateInstance(inst PaperInstance) error {
	if math.IsNaN(inst.Width) || math.IsInf(inst.Width, 0) || math.IsNaN(inst.Height) || math.IsInf(inst.Height, 0) {
		return fmt.Errorf("纸张尺寸必须为有限数")
	}
	if inst.Width < CustomLimits.MinWidth || inst.Width > CustomLimits.MaxWidth {
		return fmt.Errorf("宽度必须在 %g–%g mm 之间", CustomLimits.MinWidth*1000, CustomLimits.MaxWidth*1000)
	}
	if inst.Height < CustomLimits.MinHeight || inst.Height > CustomLimits.MaxHeight {
		return fmt.Errorf("高度必须在 %g–%g mm 之间", CustomLimits.MinHeight*1000, CustomLimits.MaxHeight*1000)
	}
	if math.IsNaN(inst.GSM) || math.IsInf(inst.GSM, 0) || inst.GSM < CustomLimits.MinGSM || inst.GSM > CustomLimits.MaxGSM {
		return fmt.Errorf("克重必须在 %g–%g gsm 之间", CustomLimits.MinGSM, CustomLimits.MaxGSM)
	}
	_, err := PaperGrade(inst.Material)
	return err
}

// MakeInstance builds an instance for a built-in sheet size.
func MakeInstance(size PaperSizeID, material GradeID, gsm float64) (PaperInstance, error) {
	p, err := BuiltinSize(size)
	if err != nil {
		return PaperInstance{}, err
	}
	inst := PaperInstance{Size: size, Width: p.Width, Height: p.Height, Material: material, GSM: gsm}
	if err := ValidateInstance(inst); err != nil {
		return PaperInstance{}, err
	}
	return inst, nil
}

// CustomInstance builds an instance for an explicit sheet size.
func CustomInstance(width, height float64, material GradeID, gsm float64) (PaperInstance, error) {
	inst := PaperInstance{Size: CustomSize, Width: width, Height: height, Material: material, GSM: gsm}
	if err := ValidateInstance(inst); err != nil {
		return PaperInstance{}, err
	}
	return inst, nil
}

// CheckFoldCompatibility pre-validates sheet × program before folding starts,
// mirroring checkFoldCompatibility: a replay failure or a non-conserving
// result is reported with its reason instead of surfacing mid-fold.
func CheckFoldCompatibility(inst PaperInstance, program []fold.FoldStep) (bool, string) {
	state, err := fold.Replay(fold.Sheet{Width: inst.Width, Height: inst.Height}, len(program), program)
	if err != nil {
		return false, err.Error()
	}
	total := 0.0
	for _, p := range state.Layers {
		total += fold.Area(p)
	}
	area := inst.Width * inst.Height
	if !(total > 0) {
		return false, "折叠结果无有效纸面"
	}
	if math.Abs(total-area) > area*1e-6 {
		return false, "折叠过程面积不守恒"
	}
	return true, ""
}

// ResolvedInstance is the geometry/mass/material snapshot of an instance.
type ResolvedInstance struct {
	Size struct {
		Width  float64
		Height float64
	}
	AreaM2   float64
	MassKg   float64
	Material MaterialProfile
}

// ResolveInstance validates and resolves an instance. Mass is strictly
// area * gsm / 1000; thickness never enters the mass calculation.
func ResolveInstance(inst PaperInstance) (ResolvedInstance, error) {
	if err := ValidateInstance(inst); err != nil {
		return ResolvedInstance{}, err
	}
	profile, err := NewMaterialProfile(inst.Material, inst.GSM)
	if err != nil {
		return ResolvedInstance{}, err
	}
	var result ResolvedInstance
	result.Size.Width = inst.Width
	result.Size.Height = inst.Height
	result.AreaM2 = inst.Width * inst.Height
	result.MassKg = result.AreaM2 * inst.GSM / 1000
	result.Material = profile
	return result, nil
}

// AspectRatioOf returns sheet height / width; no validation (as in the TS baseline).
func AspectRatioOf(inst PaperInstance) float64 {
	return inst.Height / inst.Width
}

// AspectRecommendation is a teaching hint (never a hard fold rejection).
type AspectRecommendation struct {
	PlaneID string
	Min     float64
	Max     float64
	Note    string
}

// RecommendedAspects is ordered exactly like TS recommendedAspect.
var RecommendedAspects = []AspectRecommendation{
	{PlaneID: "dart", Min: 1.2, Max: 1.6, Note: "尖头机依赖较长的纸张形成尖前缘"},
	{PlaneID: "suzanne", Min: 1.25, Max: 1.5, Note: "Suzanne 使用 A4 比例最优"},
	{PlaneID: "mach5", Min: 1.25, Max: 1.5, Note: "Mach 5 团队实测 A4 优于 Letter"},
	{PlaneID: "skyking", Min: 1.25, Max: 1.5, Note: "Sky King 依赖标准 A4 比例"},
	{PlaneID: "zerofighter", Min: 1.25, Max: 1.5, Note: "工程近似机型推荐 A4"},
	{PlaneID: "nakamura", Min: 1.2, Max: 1.6, Note: "锁头结构对长宽比不敏感"},
	{PlaneID: "blackburn", Min: 1.2, Max: 1.6, Note: "宽翼面机型比例容忍度较高"},
}

// RecommendedAspect looks up a plane's teaching hint; ok is false if unknown.
func RecommendedAspect(planeID string) (AspectRecommendation, bool) {
	for _, r := range RecommendedAspects {
		if r.PlaneID == planeID {
			return r, true
		}
	}
	return AspectRecommendation{}, false
}
