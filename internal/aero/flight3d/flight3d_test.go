package flight3d

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	"foldfly/internal/model"
)

// B-level frozen threshold from docs/GO-PARITY.md §3: per-frame telemetry.
const telemetryTolerance = 1e-8

type goldenBody struct {
	Trim    string        `json:"trim"`
	Inertia InertiaTensor `json:"inertia"`
	Faces   []Face3D      `json:"faces"`
	Exposed []Face3D      `json:"exposed"`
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
	Name         string         `json:"name"`
	ThrowInput   Throw3D        `json:"throwInput"`
	Wind         WindDescriptor `json:"wind"`
	Trim         string         `json:"trim"`
	ModelVersion int            `json:"modelVersion"`
	Samples      []Sample3D     `json:"samples"`
	Contact      Contact        `json:"contact"`
	Summary      goldenSummary  `json:"summary"`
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

func readJSON(t *testing.T, path string, out any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取夹具 %s 失败: %v", path, err)
	}
	if err := json.Unmarshal(data, out); err != nil {
		t.Fatalf("解析夹具 %s 失败: %v", path, err)
	}
}

func loadGolden(t *testing.T) (map[string]goldenBody, goldenMatrix, model.Aero) {
	t.Helper()
	root := filepath.Join("..", "..", "..", "tests", "golden", "v6")
	var bodies map[string]goldenBody
	readJSON(t, filepath.Join(root, "flight3d", "bodies.json"), &bodies)
	var matrix goldenMatrix
	readJSON(t, filepath.Join(root, "flight3d", "matrix-14.json"), &matrix)
	var aero21 []goldenAeroEntry
	readJSON(t, filepath.Join(root, "aero", "aero-21.json"), &aero21)
	for _, entry := range aero21 {
		if entry.ID == "suzanne" && entry.Paper == "a4" && entry.GSM == 100 {
			return bodies, matrix, entry.Aero
		}
	}
	t.Fatal("夹具缺少 suzanne/a4/100g Aero")
	return nil, goldenMatrix{}, model.Aero{}
}

type diffTracker struct {
	max  float64
	what string
}

func (d *diffTracker) check(t *testing.T, label string, got, want float64) {
	t.Helper()
	delta := math.Abs(got - want)
	if math.IsNaN(delta) {
		delta = math.Inf(1)
	}
	if delta > d.max {
		d.max = delta
		d.what = label
	}
	if delta > telemetryTolerance {
		t.Errorf("%s: got %.17g want %.17g (Δ=%.3g > %g)", label, got, want, delta, telemetryTolerance)
	}
}

func (d *diffTracker) vec(t *testing.T, label string, got, want Vec3) {
	t.Helper()
	d.check(t, label+".x", got.X, want.X)
	d.check(t, label+".y", got.Y, want.Y)
	d.check(t, label+".z", got.Z, want.Z)
}

func (d *diffTracker) quat(t *testing.T, label string, got, want Quat) {
	t.Helper()
	for i := range want {
		d.check(t, label+"["+string(rune('0'+i))+"]", got[i], want[i])
	}
}

func compareSummary(t *testing.T, d *diffTracker, label string, got Flight3D, want goldenSummary) {
	t.Helper()
	d.check(t, label+".horizontalDistance", got.HorizontalDistance, want.HorizontalDistance)
	d.check(t, label+".pathLength", got.PathLength, want.PathLength)
	d.check(t, label+".lateralDrift", got.LateralDrift, want.LateralDrift)
	d.check(t, label+".duration", got.Duration, want.Duration)
	d.check(t, label+".maxHeight", got.MaxHeight, want.MaxHeight)
	d.check(t, label+".maxSpeed", got.MaxSpeed, want.MaxSpeed)
	d.check(t, label+".turns", got.Turns, want.Turns)
}

func TestFlight3DGoldenMatrix(t *testing.T) {
	bodies, matrix, aero := loadGolden(t)
	if matrix.Version != 2 || matrix.Convergence480.ModelVersion != FLIGHT_3D_MODEL_VERSION {
		t.Fatalf("夹具版本不是 v2: matrix=%d convergence=%d", matrix.Version, matrix.Convergence480.ModelVersion)
	}
	if len(matrix.Runs) != 14 {
		t.Fatalf("run 数应为 14，实际 %d", len(matrix.Runs))
	}
	var worst diffTracker
	for _, run := range matrix.Runs {
		t.Run(run.Name, func(t *testing.T) {
			body, ok := bodies[run.Trim]
			if !ok {
				t.Fatalf("夹具缺少刚体 %s", run.Trim)
			}
			if run.ModelVersion != FLIGHT_3D_MODEL_VERSION {
				t.Errorf("run 版本 %d != %d", run.ModelVersion, FLIGHT_3D_MODEL_VERSION)
			}
			env := DefaultEnvironment3D().WithWind(ConstantWind(run.Wind))
			initial, err := InitialState3D(run.ThrowInput, body.Inertia, env)
			if err != nil {
				t.Fatal(err)
			}
			flight, err := Simulate3D(initial, body.Exposed, aero, body.Inertia, env, nil)
			if err != nil {
				t.Fatal(err)
			}
			prefix := run.Name
			d := diffTracker{}
			if len(flight.Samples) != len(run.Samples) {
				t.Errorf("%s: 样本数 got %d want %d", prefix, len(flight.Samples), len(run.Samples))
			}
			for i := 0; i < len(flight.Samples) && i < len(run.Samples); i++ {
				got, want := flight.Samples[i], run.Samples[i]
				label := prefix + ".samples[" + itoa(i) + "]"
				d.check(t, label+".t", got.T, want.T)
				d.vec(t, label+".position", got.Position, want.Position)
				d.vec(t, label+".velocity", got.Velocity, want.Velocity)
				d.quat(t, label+".q", got.Q, want.Q)
				d.vec(t, label+".omega", got.Omega, want.Omega)
				d.check(t, label+".airSpeed", got.AirSpeed, want.AirSpeed)
				d.check(t, label+".alphaDeg", got.AlphaDeg, want.AlphaDeg)
				d.check(t, label+".betaDeg", got.BetaDeg, want.BetaDeg)
				d.vec(t, label+".force", got.Force, want.Force)
				d.vec(t, label+".moment", got.Moment, want.Moment)
			}
			if flight.Contact.Kind != run.Contact.Kind {
				t.Errorf("%s: contact.kind got %q want %q", prefix, flight.Contact.Kind, run.Contact.Kind)
			}
			d.check(t, prefix+".contact.t", flight.Contact.T, run.Contact.T)
			d.vec(t, prefix+".contact.point", flight.Contact.Point, run.Contact.Point)
			compareSummary(t, &d, prefix+".summary", flight, run.Summary)
			if flight.ModelVersion != FLIGHT_3D_MODEL_VERSION {
				t.Errorf("%s: modelVersion=%d", prefix, flight.ModelVersion)
			}
			if d.max > worst.max {
				worst = d
			}
			t.Logf("%s: maxAbs=%.3g (%s) samples=%d/%d", prefix, d.max, d.what, len(flight.Samples), len(run.Samples))
		})
	}
	t.Logf("14 runs 最大偏差 maxAbs=%.3g (%s)", worst.max, worst.what)
}

func TestFlight3DConvergence480(t *testing.T) {
	bodies, matrix, aero := loadGolden(t)
	body := bodies["default"]
	run := matrix.Runs[0]
	env := DefaultEnvironment3D().WithWind(ConstantWind(run.Wind))
	initial, err := InitialState3D(run.ThrowInput, body.Inertia, env)
	if err != nil {
		t.Fatal(err)
	}
	flight, err := Simulate3D(initial, body.Exposed, aero, body.Inertia, env, &Simulation3DOptions{HZ: 480, SampleEvery: 16})
	if err != nil {
		t.Fatal(err)
	}
	d := diffTracker{}
	d.check(t, "convergence480.horizontalDistance", flight.HorizontalDistance, matrix.Convergence480.Summary.HorizontalDistance)
	d.check(t, "convergence480.duration", flight.Duration, matrix.Convergence480.Summary.Duration)
	d.check(t, "convergence480.maxHeight", flight.MaxHeight, matrix.Convergence480.Summary.MaxHeight)
	d.check(t, "convergence480.turns", flight.Turns, matrix.Convergence480.Summary.Turns)
	if flight.ModelVersion != matrix.Convergence480.ModelVersion {
		t.Errorf("modelVersion=%d want %d", flight.ModelVersion, matrix.Convergence480.ModelVersion)
	}
	t.Logf("480Hz 收敛摘要 maxAbs=%.3g (%s)", d.max, d.what)
}

func TestInertiaFromGoldenFaces(t *testing.T) {
	bodies, _, _ := loadGolden(t)
	for name, body := range bodies {
		got, err := InertiaFromFace3Ds(body.Faces, 100)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		d := diffTracker{}
		for i := range body.Inertia.Tensor {
			d.check(t, name+".tensor["+itoa(i)+"]", got.Tensor[i], body.Inertia.Tensor[i])
		}
		d.check(t, name+".mass", got.Mass, body.Inertia.Mass)
		d.check(t, name+".cg.x", got.CG.X, body.Inertia.CG.X)
		d.check(t, name+".cg.y", got.CG.Y, body.Inertia.CG.Y)
		d.check(t, name+".cg.z", got.CG.Z, body.Inertia.CG.Z)
		if d.max > 1e-12 {
			t.Errorf("%s: 惯量重建 maxAbs=%.3g (%s)", name, d.max, d.what)
		}
	}
}

// itoa avoids strconv noise in very short labels.
func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var buf [20]byte
	pos := len(buf)
	for i > 0 {
		pos--
		buf[pos] = byte('0' + i%10)
		i /= 10
	}
	return string(buf[pos:])
}
