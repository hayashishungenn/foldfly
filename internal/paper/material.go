// Package paper implements the FoldFly paper/material model as pure logic (L1).
// It mirrors src/paper/*.ts using float64 arithmetic and deterministic slices;
// it never depends on syscall/js, rendering or the fold/aero engines.
package paper

import (
	"fmt"
	"math"
	"math/big"
)

// GradeID identifies one of the eight material grades in the TS baseline.
type GradeID string

const (
	GradeCopy    GradeID = "copy"
	GradeLaser   GradeID = "laser"
	GradeCoated  GradeID = "coated"
	GradeOrigami GradeID = "origami"
	GradeNews    GradeID = "news"
	GradeKraft   GradeID = "kraft"
	GradeWriting GradeID = "writing"
	GradeTissue  GradeID = "tissue"
)

// Confidence marks how well a grade's empirical parameters are supported.
type Confidence string

const (
	ConfidenceLiteratureRange Confidence = "literature-range"
	ConfidenceEstimated       Confidence = "estimated"
)

// Grade is one material entry; values are literature-range medians, not measurements.
type Grade struct {
	ID                GradeID    `json:"id"`
	Name              string     `json:"name"`
	Hint              string     `json:"hint"`
	CaliperFactor     float64    `json:"caliperFactor"`
	YoungModulusMD    float64    `json:"youngModulusMD"`
	YoungModulusCD    float64    `json:"youngModulusCD"`
	SurfaceSmoothness float64    `json:"surfaceSmoothness"`
	Usage             string     `json:"usage"`
	GSMRange          [2]float64 `json:"gsmRange"`
	Roughness         float64    `json:"roughness"`
	CreaseRetention   float64    `json:"creaseRetention"`
	Source            string     `json:"source"`
	Confidence        Confidence `json:"confidence"`
}

// Grades is ordered exactly like src/paper/material.ts and the v6 golden fixture.
var Grades = []Grade{
	{
		ID: GradeCopy, Name: "普通复印纸", Hint: "日常办公标准纸,厚度、挺度与折痕利落度均衡,默认材质",
		CaliperFactor: 1.25, YoungModulusMD: 4.2e9, YoungModulusCD: 2.4e9, SurfaceSmoothness: 1.0,
		Usage: "办公打印/复印", GSMRange: [2]float64{60, 120}, Roughness: 0.55, CreaseRetention: 0.62,
		Source: "造纸物理文献常见区间中值(复印纸 E_MD 3–5 GPa、紧度 750–850 kg/m³)", Confidence: ConfidenceLiteratureRange,
	},
	{
		ID: GradeLaser, Name: "高挺激光纸", Hint: "挺度最高的办公纸,机头配重不易变形,适合大力穿透机型",
		CaliperFactor: 1.18, YoungModulusMD: 5.2e9, YoungModulusCD: 3.0e9, SurfaceSmoothness: 1.0,
		Usage: "高挺度激光打印/正式文件", GSMRange: [2]float64{70, 120}, Roughness: 0.5, CreaseRetention: 0.7,
		Source: "文献区间上沿(高挺度办公纸 E_MD 4.5–6 GPa)", Confidence: ConfidenceLiteratureRange,
	},
	{
		ID: GradeCoated, Name: "铜版纸", Hint: "涂布表面光滑、空气动力面最平整,但厚折层回弹明显",
		CaliperFactor: 1.02, YoungModulusMD: 3.6e9, YoungModulusCD: 2.1e9, SurfaceSmoothness: 1.35,
		Usage: "画册/彩印铜版纸", GSMRange: [2]float64{70, 200}, Roughness: 0.35, CreaseRetention: 0.55,
		Source: "涂布纸文献区间中值(涂层提高表面光滑度、降低松厚度)", Confidence: ConfidenceLiteratureRange,
	},
	{
		ID: GradeOrigami, Name: "折纸专用纸", Hint: "薄而柔韧,复杂折序每一步都更服帖,适合多步机型",
		CaliperFactor: 1.42, YoungModulusMD: 2.6e9, YoungModulusCD: 1.7e9, SurfaceSmoothness: 0.95,
		Usage: "折纸/模型专用纸", GSMRange: [2]float64{50, 120}, Roughness: 0.6, CreaseRetention: 0.5,
		Source: "折纸纸文献区间中值(薄而柔韧、低挺度)", Confidence: ConfidenceLiteratureRange,
	},
	{
		ID: GradeNews, Name: "新闻纸", Hint: "松厚轻软、强度最低,微速轻抛滞空时折痕保持最弱",
		CaliperFactor: 1.65, YoungModulusMD: 1.9e9, YoungModulusCD: 1.2e9, SurfaceSmoothness: 0.9,
		Usage: "报纸/新闻纸", GSMRange: [2]float64{40, 60}, Roughness: 0.85, CreaseRetention: 0.25,
		Source: "新闻纸文献区间中值(低紧度、低强度、折痕保持差)", Confidence: ConfidenceLiteratureRange,
	},
	{
		ID: GradeKraft, Name: "牛皮纸", Hint: "高韧性包装纸，抗撕裂但表面粗糙、折痕回弹强",
		CaliperFactor: 1.35, YoungModulusMD: 3.2e9, YoungModulusCD: 2.2e9, SurfaceSmoothness: 0.7,
		Usage: "包装/信封/手工", GSMRange: [2]float64{80, 160}, Roughness: 0.9, CreaseRetention: 0.75,
		Source: "牛皮纸文献区间估计(高撕裂度、中高挺度);本作未实测", Confidence: ConfidenceEstimated,
	},
	{
		ID: GradeWriting, Name: "书写纸", Hint: "手写笔记本用纸，表面施胶、比复印纸更致密",
		CaliperFactor: 1.12, YoungModulusMD: 3.8e9, YoungModulusCD: 2.3e9, SurfaceSmoothness: 1.1,
		Usage: "笔记本/信笺", GSMRange: [2]float64{60, 100}, Roughness: 0.4, CreaseRetention: 0.66,
		Source: "书写纸文献区间估计(施胶、紧度略高于复印纸);本作未实测", Confidence: ConfidenceEstimated,
	},
	{
		ID: GradeTissue, Name: "轻质薄纸", Hint: "拷贝纸/薄页纸，极薄极轻，仅适合轻柔试飞",
		CaliperFactor: 1.9, YoungModulusMD: 1.5e9, YoungModulusCD: 0.9e9, SurfaceSmoothness: 0.8,
		Usage: "拷贝/薄页/轻包装", GSMRange: [2]float64{30, 60}, Roughness: 0.8, CreaseRetention: 0.2,
		Source: "薄页纸文献区间估计(低挺度、低定量);本场未实测", Confidence: ConfidenceEstimated,
	},
}

// IsGradeID reports whether id names a known grade.
func IsGradeID(id GradeID) bool {
	for _, g := range Grades {
		if g.ID == id {
			return true
		}
	}
	return false
}

// PaperGrade looks up a grade; unknown ids are rejected instead of substituted.
func PaperGrade(id GradeID) (Grade, error) {
	for _, g := range Grades {
		if g.ID == id {
			return g, nil
		}
	}
	return Grade{}, fmt.Errorf("未知的纸张材质:%s", string(id))
}

// Direction selects the machine (MD) or cross (CD) paper direction.
type Direction string

const (
	MD Direction = "md"
	CD Direction = "cd"
)

// MaterialProfile is the full deterministic profile for one grade and grammature.
type MaterialProfile struct {
	Grade              Grade   `json:"grade"`
	GSM                float64 `json:"gsm"`
	Thickness          float64 `json:"thickness"`
	BulkDensity        float64 `json:"bulkDensity"`
	BendingStiffnessMD float64 `json:"bendingStiffnessMD"`
	BendingStiffnessCD float64 `json:"bendingStiffnessCD"`
	Anisotropy         float64 `json:"anisotropy"`
	MinFoldRadius      float64 `json:"minFoldRadius"`
	CreaseCrispness    float64 `json:"creaseCrispness"`
}

func checkGSM(gsm float64) error {
	if math.IsNaN(gsm) || math.IsInf(gsm, 0) || gsm <= 0 {
		return fmt.Errorf("纸张克重必须为正的有限数")
	}
	return nil
}

func thicknessOf(g Grade, gsm float64) float64 {
	// Keep the TS operation order: (caliperFactor * gsm) * 1e-6.
	return g.CaliperFactor * gsm * 1e-6
}

// Thickness returns the caliper thickness in metres (gsm * factor * 1e-6).
func Thickness(id GradeID, gsm float64) (float64, error) {
	if err := checkGSM(gsm); err != nil {
		return 0, err
	}
	g, err := PaperGrade(id)
	if err != nil {
		return 0, err
	}
	return thicknessOf(g, gsm), nil
}

// BulkDensity returns apparent density in kg/m³ (gsm / 1000 / thickness).
func BulkDensity(id GradeID, gsm float64) (float64, error) {
	t, err := Thickness(id, gsm)
	if err != nil {
		return 0, err
	}
	if t <= 0 {
		return 0, fmt.Errorf("纸张厚度必须大于零")
	}
	return gsm / 1000 / t, nil
}

// cube3 returns the correctly rounded value of t³. V8's `t ** 3` is correctly
// rounded, while Go's math.Pow and stepwise t*t*t differ by one ULP for some
// golden inputs (copy 70/80/100, laser 80, news 80). A 256-bit intermediate
// reproduces the fixture bit-for-bit without any fitted constant.
func cube3(t float64) float64 {
	if math.IsNaN(t) || math.IsInf(t, 0) {
		return t
	}
	x := new(big.Float).SetPrec(256).SetFloat64(t)
	c := new(big.Float).SetPrec(256).Mul(x, x)
	c.Mul(c, x)
	r, _ := c.Float64()
	return r
}

// bendingOf computes B = E·t³/12 for one direction, in N·m per unit width.
func bendingOf(g Grade, gsm float64, dir Direction) (float64, error) {
	t := thicknessOf(g, gsm)
	if t <= 0 {
		return 0, fmt.Errorf("纸张厚度必须大于零")
	}
	modulus := g.YoungModulusMD
	if dir != MD {
		modulus = g.YoungModulusCD
	}
	return (modulus * cube3(t)) / 12, nil
}

// BendingStiffness returns the bending stiffness in the requested direction.
// As in the TS baseline, anything other than MD selects CD.
func BendingStiffness(id GradeID, gsm float64, dir Direction) (float64, error) {
	if err := checkGSM(gsm); err != nil {
		return 0, err
	}
	g, err := PaperGrade(id)
	if err != nil {
		return 0, err
	}
	return bendingOf(g, gsm, dir)
}

// StiffnessAnisotropy returns E_MD/E_CD.
func StiffnessAnisotropy(id GradeID) (float64, error) {
	g, err := PaperGrade(id)
	if err != nil {
		return 0, err
	}
	return g.YoungModulusMD / g.YoungModulusCD, nil
}

// MinFoldRadius returns the empirical minimum fold radius (six thicknesses).
func MinFoldRadius(id GradeID, gsm float64) (float64, error) {
	t, err := Thickness(id, gsm)
	if err != nil {
		return 0, err
	}
	return 6 * t, nil
}

// CreaseCrispness returns the [0,1] empirical crease crispness proxy.
func CreaseCrispness(id GradeID) (float64, error) {
	g, err := PaperGrade(id)
	if err != nil {
		return 0, err
	}
	// Preserve the TS summation order; constant folding changes the last bit.
	raw := 0.2 + 0.12*(g.YoungModulusMD/1e9) + 0.08*g.SurfaceSmoothness
	return math.Min(1, math.Max(0, raw)), nil
}

// NewMaterialProfile computes every derived material value at once.
func NewMaterialProfile(id GradeID, gsm float64) (MaterialProfile, error) {
	if err := checkGSM(gsm); err != nil {
		return MaterialProfile{}, err
	}
	g, err := PaperGrade(id)
	if err != nil {
		return MaterialProfile{}, err
	}
	t := thicknessOf(g, gsm)
	if t <= 0 {
		return MaterialProfile{}, fmt.Errorf("纸张厚度必须大于零")
	}
	anisotropy := g.YoungModulusMD / g.YoungModulusCD
	raw := 0.2 + 0.12*(g.YoungModulusMD/1e9) + 0.08*g.SurfaceSmoothness
	crispness := math.Min(1, math.Max(0, raw))
	return MaterialProfile{
		Grade:              g,
		GSM:                gsm,
		Thickness:          t,
		BulkDensity:        gsm / 1000 / t,
		BendingStiffnessMD: (g.YoungModulusMD * cube3(t)) / 12,
		BendingStiffnessCD: (g.YoungModulusCD * cube3(t)) / 12,
		Anisotropy:         anisotropy,
		MinFoldRadius:      6 * t,
		CreaseCrispness:    crispness,
	}, nil
}

// ShapeKeepForGrade maps a paper grade to the solver shapeKeep gate, exactly
// like the TS simOptions material channel: min(1, crispness/crispness(copy)).
// Unknown grades are an error (TS paperGrade throws); callers must surface it,
// never silently fall back to copy.
func ShapeKeepForGrade(id GradeID) (float64, error) {
	crisp, err := CreaseCrispness(id)
	if err != nil {
		return 0, err
	}
	base, err := CreaseCrispness(GradeCopy)
	if err != nil {
		return 0, err
	}
	if base <= 0 {
		return 0, fmt.Errorf("复印纸定形基准异常")
	}
	return math.Min(1, crisp/base), nil
}
