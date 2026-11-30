// Command flight3d-validation replays the frozen v2 3D golden matrix and
// prints per-run PASS/FAIL at the B-level telemetry tolerance (1e-8).
package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"foldfly/internal/aero/flight3d"
	"foldfly/internal/model"
)

const tolerance = 1e-8

type goldenBody struct {
	Trim    string                 `json:"trim"`
	Inertia flight3d.InertiaTensor `json:"inertia"`
	Faces   []flight3d.Face3D      `json:"faces"`
	Exposed []flight3d.Face3D      `json:"exposed"`
}

type goldenSummary struct {
	HorizontalDistance float64 `json:"horizontalDistance"`
	PathLength         float64 `json:"pathLength"`
	LateralDrift       float64 `json:"lateralDrift"`
	Duration           float64 `json:"duration"`
	MaxHeight          float64 `json:"maxHeight"`
	MaxSpeed           float64 `json:"maxSpeed"`
	Turns              float64 `json:"turns"`
}

type goldenRun struct {
	Name         string                  `json:"name"`
	ThrowInput   flight3d.Throw3D        `json:"throwInput"`
	Wind         flight3d.WindDescriptor `json:"wind"`
	Trim         string                  `json:"trim"`
	ModelVersion int                     `json:"modelVersion"`
	Samples      []flight3d.Sample3D     `json:"samples"`
	Contact      flight3d.Contact        `json:"contact"`
	Summary      goldenSummary           `json:"summary"`
}

type goldenMatrix struct {
	Version        int `json:"version"`
	Runs           []goldenRun
	Convergence480 struct {
		ModelVersion int `json:"modelVersion"`
		Summary      struct {
			HorizontalDistance float64 `json:"horizontalDistance"`
			Duration           float64 `json:"duration"`
			MaxHeight          float64 `json:"maxHeight"`
			Turns              float64 `json:"turns"`
		} `json:"summary"`
	} `json:"convergence480"`
}

type goldenAeroEntry struct {
	ID    string     `json:"id"`
	Paper string     `json:"paper"`
	GSM   int        `json:"gsm"`
	Aero  model.Aero `json:"aero"`
}

type diff struct {
	max   float64
	label string
	fails int
}

func (d *diff) check(label string, got, want float64) {
	delta := math.Abs(got - want)
	if math.IsNaN(delta) {
		delta = math.Inf(1)
	}
	if delta > d.max {
		d.max, d.label = delta, label
	}
	if delta > tolerance {
		d.fails++
		fmt.Printf("    FAIL %s: got %.17g want %.17g (Δ=%.3g)\n", label, got, want, delta)
	}
}

func (d *diff) vec(label string, got, want flight3d.Vec3) {
	d.check(label+".x", got.X, want.X)
	d.check(label+".y", got.Y, want.Y)
	d.check(label+".z", got.Z, want.Z)
}

func (d *diff) quat(label string, got, want flight3d.Quat) {
	for i := range want {
		d.check(fmt.Sprintf("%s[%d]", label, i), got[i], want[i])
	}
}

func (d *diff) summary(label string, got flight3d.Flight3D, want goldenSummary) {
	d.check(label+".horizontalDistance", got.HorizontalDistance, want.HorizontalDistance)
	d.check(label+".pathLength", got.PathLength, want.PathLength)
	d.check(label+".lateralDrift", got.LateralDrift, want.LateralDrift)
	d.check(label+".duration", got.Duration, want.Duration)
	d.check(label+".maxHeight", got.MaxHeight, want.MaxHeight)
	d.check(label+".maxSpeed", got.MaxSpeed, want.MaxSpeed)
	d.check(label+".turns", got.Turns, want.Turns)
}

func readJSON(path string, out any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("读取 %s: %w", path, err)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("解析 %s: %w", path, err)
	}
	return nil
}

// findGoldenRoot allows the tool to run from the repository root or a subdir.
func findGoldenRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		candidate := filepath.Join(dir, "tests", "golden", "v6")
		if _, err := os.Stat(filepath.Join(candidate, "flight3d", "matrix-14.json")); err == nil {
			return candidate, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("找不到 tests/golden/v6/flight3d/matrix-14.json")
		}
		dir = parent
	}
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "ERROR:", err)
		os.Exit(2)
	}
}

func run() error {
	root, err := findGoldenRoot()
	if err != nil {
		return err
	}
	var bodies map[string]goldenBody
	if err := readJSON(filepath.Join(root, "flight3d", "bodies.json"), &bodies); err != nil {
		return err
	}
	var matrix goldenMatrix
	if err := readJSON(filepath.Join(root, "flight3d", "matrix-14.json"), &matrix); err != nil {
		return err
	}
	var aero21 []goldenAeroEntry
	if err := readJSON(filepath.Join(root, "aero", "aero-21.json"), &aero21); err != nil {
		return err
	}
	var aero model.Aero
	found := false
	for _, e := range aero21 {
		if e.ID == "suzanne" && e.Paper == "a4" && e.GSM == 100 {
			aero, found = e.Aero, true
			break
		}
	}
	if !found {
		return fmt.Errorf("夹具缺少 suzanne/a4/100g Aero")
	}
	if matrix.Version != flight3d.FLIGHT_3D_MODEL_VERSION || matrix.Convergence480.ModelVersion != flight3d.FLIGHT_3D_MODEL_VERSION {
		return fmt.Errorf("夹具版本不是 v2: matrix=%d convergence=%d", matrix.Version, matrix.Convergence480.ModelVersion)
	}

	fmt.Printf("=== FoldFly Go 三维飞行验证矩阵(模型 v%d,实验性,非纪录成绩,阈值 maxAbs ≤ %g) ===\n", flight3d.FLIGHT_3D_MODEL_VERSION, tolerance)
	total := 0
	failed := 0
	globalMax := 0.0
	globalLabel := ""
	totalFails := 0
	for _, r := range matrix.Runs {
		total++
		body, ok := bodies[r.Trim]
		if !ok {
			fmt.Printf("%-32s FAIL 缺少刚体 %s\n", r.Name, r.Trim)
			failed++
			continue
		}
		env := flight3d.DefaultEnvironment3D().WithWind(flight3d.ConstantWind(r.Wind))
		initial, err := flight3d.InitialState3D(r.ThrowInput, body.Inertia, env)
		if err != nil {
			fmt.Printf("%-32s FAIL %v\n", r.Name, err)
			failed++
			continue
		}
		flight, err := flight3d.Simulate3D(initial, body.Exposed, aero, body.Inertia, env, nil)
		if err != nil {
			fmt.Printf("%-32s FAIL %v\n", r.Name, err)
			failed++
			continue
		}
		d := diff{}
		if r.ModelVersion != flight3d.FLIGHT_3D_MODEL_VERSION || flight.ModelVersion != flight3d.FLIGHT_3D_MODEL_VERSION {
			d.fails++
		}
		if len(flight.Samples) != len(r.Samples) {
			d.fails++
			fmt.Printf("    FAIL %s: 样本数 got %d want %d\n", r.Name, len(flight.Samples), len(r.Samples))
		}
		for i := 0; i < len(flight.Samples) && i < len(r.Samples); i++ {
			got, want := flight.Samples[i], r.Samples[i]
			label := fmt.Sprintf("%s.samples[%d]", r.Name, i)
			d.check(label+".t", got.T, want.T)
			d.vec(label+".position", got.Position, want.Position)
			d.vec(label+".velocity", got.Velocity, want.Velocity)
			d.quat(label+".q", got.Q, want.Q)
			d.vec(label+".omega", got.Omega, want.Omega)
			d.check(label+".airSpeed", got.AirSpeed, want.AirSpeed)
			d.check(label+".alphaDeg", got.AlphaDeg, want.AlphaDeg)
			d.check(label+".betaDeg", got.BetaDeg, want.BetaDeg)
			d.vec(label+".force", got.Force, want.Force)
			d.vec(label+".moment", got.Moment, want.Moment)
		}
		if flight.Contact.Kind != r.Contact.Kind {
			d.fails++
			fmt.Printf("    FAIL %s.contact.kind: got %q want %q\n", r.Name, flight.Contact.Kind, r.Contact.Kind)
		}
		d.check(r.Name+".contact.t", flight.Contact.T, r.Contact.T)
		d.vec(r.Name+".contact.point", flight.Contact.Point, r.Contact.Point)
		d.summary(r.Name+".summary", flight, r.Summary)
		totalFails += d.fails
		if d.max > globalMax {
			globalMax, globalLabel = d.max, d.label
		}
		status := "PASS"
		if d.fails > 0 {
			status = "FAIL"
			failed++
		}
		fmt.Printf("%-32s %s 距离=%.3fm 侧偏=%.3fm 滞空=%.3fs 峰高=%.3fm 盘旋=%.4f圈 触地=%s maxAbs=%.3g\n",
			r.Name, status, flight.HorizontalDistance, flight.LateralDrift, flight.Duration,
			flight.MaxHeight, flight.Turns, flight.Contact.Kind, d.max)
	}

	body := bodies["default"]
	env := flight3d.DefaultEnvironment3D().WithWind(flight3d.ConstantWind(matrix.Runs[0].Wind))
	initial, err := flight3d.InitialState3D(matrix.Runs[0].ThrowInput, body.Inertia, env)
	if err != nil {
		return err
	}
	fast, err := flight3d.Simulate3D(initial, body.Exposed, aero, body.Inertia, env, &flight3d.Simulation3DOptions{HZ: 480, SampleEvery: 16})
	if err != nil {
		return err
	}
	d := diff{}
	d.check("convergence480.horizontalDistance", fast.HorizontalDistance, matrix.Convergence480.Summary.HorizontalDistance)
	d.check("convergence480.duration", fast.Duration, matrix.Convergence480.Summary.Duration)
	d.check("convergence480.maxHeight", fast.MaxHeight, matrix.Convergence480.Summary.MaxHeight)
	d.check("convergence480.turns", fast.Turns, matrix.Convergence480.Summary.Turns)
	if fast.ModelVersion != matrix.Convergence480.ModelVersion {
		d.fails++
	}
	totalFails += d.fails
	if d.max > globalMax {
		globalMax, globalLabel = d.max, d.label
	}
	status := "PASS"
	if d.fails > 0 {
		status = "FAIL"
		failed++
	}
	fmt.Printf("%-32s %s 距离=%.3fm 滞空=%.3fs 峰高=%.3fm 盘旋=%.4f圈 maxAbs=%.3g\n",
		"convergence480", status, fast.HorizontalDistance, fast.Duration, fast.MaxHeight, fast.Turns, d.max)
	fmt.Printf("结果: %d/%d run PASS, %d FAIL; 失败项 %d, 最大偏差 maxAbs=%.3g (%s)\n",
		total-failed, total, failed, totalFails, globalMax, globalLabel)
	if failed > 0 {
		os.Exit(1)
	}
	return nil
}
