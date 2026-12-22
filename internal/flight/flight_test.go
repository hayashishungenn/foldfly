package flight

import (
	"math"
	"reflect"
	"testing"

	"foldfly/internal/aero"
	"foldfly/internal/fold"
	"foldfly/internal/model"
	"foldfly/internal/paper"
	"foldfly/internal/paperdata"
)

func replayPlane(t *testing.T, id string) fold.FoldState {
	t.Helper()
	programs, err := fold.AllPlaneSteps()
	if err != nil {
		t.Fatal(err)
	}
	steps, ok := programs[id]
	if !ok {
		t.Fatalf("missing plane %q", id)
	}
	sheet := paperdata.Papers[0]
	state, err := fold.Replay(fold.Sheet{Width: sheet.Width, Height: sheet.Height}, len(steps), steps)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func TestSimulateMatchesDirectPipeline(t *testing.T) {
	state := replayPlane(t, "dart")
	cases := []struct {
		name      string
		trim      paper.TrimConfig
		shapeKeep float64
		thr       model.Throw
	}{
		{name: "level", shapeKeep: 1, thr: model.Throw{Angle: 0, Speed: 20}},
		{name: "crosswind", shapeKeep: 1, thr: model.Throw{Angle: 20, Speed: 15, Wind: -2, Crosswind: 1.5}},
		{name: "trim-and-material", trim: paper.TrimConfig{DihedralLeft: 5, DihedralRight: 5}, shapeKeep: 0.8, thr: model.Throw{Angle: 20, Speed: 12}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := Request{
				Geometry: state, GSM: 80, Trim: tc.trim, ShapeKeep: tc.shapeKeep,
				Throw: tc.thr, Model: aero.ModelLegacyV7,
			}
			prepared, err := Prepare(req)
			if err != nil {
				t.Fatalf("Prepare: %v", err)
			}
			got, err := Run(prepared)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			directAero, err := aero.Extract(state, 80)
			if err != nil {
				t.Fatal(err)
			}
			directAero, err = paper.TrimAero(directAero, tc.trim)
			if err != nil {
				t.Fatal(err)
			}
			want, err := aero.Simulate(directAero, tc.thr, aero.SimOptions{ShapeKeep: tc.shapeKeep})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("flight pipeline diverged from direct Extract/Trim/Simulate\n got: %+v\nwant: %+v", got, want)
			}
		})
	}
}

func TestSimulateDefaultModelIsLegacyV7(t *testing.T) {
	state := replayPlane(t, "suzanne")
	req := Request{Geometry: state, GSM: 100, ShapeKeep: 1, Throw: model.Throw{Angle: 0, Speed: 28}}
	empty, err := Simulate(req)
	if err != nil {
		t.Fatal(err)
	}
	req.Model = aero.ModelLegacyV7
	explicit, err := Simulate(req)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(empty, explicit) {
		t.Fatal("empty Model must behave as ModelLegacyV7")
	}
	if empty.Distance < 60 || empty.Distance > 80 {
		t.Fatalf("Suzanne anchor magnitude drifted: %.3f m", empty.Distance)
	}
}

func TestDigestCoversPhysicsInputs(t *testing.T) {
	state := replayPlane(t, "dart")
	base := Request{
		Geometry: state, GSM: 80, ShapeKeep: 1,
		Throw: model.Throw{Angle: 20, Speed: 15}, Model: aero.ModelLegacyV7,
	}
	d0 := base.Digest()
	if d0 == "" || len(d0) != 64 {
		t.Fatalf("unexpected digest %q", d0)
	}
	if again := base.Digest(); again != d0 {
		t.Fatalf("digest not deterministic: %s vs %s", d0, again)
	}
	if normalized := (Request{Geometry: state, GSM: 80, ShapeKeep: 0, Throw: base.Throw, Model: ""}).Digest(); normalized != d0 {
		t.Fatal("shapeKeep 0 and empty model must normalize to the gameplay baseline")
	}

	variants := map[string]Request{}
	v := base
	v.GSM = 100
	variants["gsm"] = v
	v = base
	v.Trim.DihedralLeft = 3
	variants["trim"] = v
	v = base
	v.ShapeKeep = 0.5
	variants["shapeKeep"] = v
	v = base
	v.Throw.Speed = 16
	variants["throw"] = v
	v = base
	v.Geometry = replayPlane(t, "suzanne")
	variants["geometry"] = v
	for name, variant := range variants {
		if variant.Digest() == d0 {
			t.Errorf("digest did not change for %s", name)
		}
	}
}

func TestUnsupportedModelRejected(t *testing.T) {
	state := replayPlane(t, "dart")
	if _, err := Prepare(Request{Geometry: state, GSM: 80, Model: "baseline-v1"}); err == nil {
		t.Fatal("Prepare accepted an experimental model")
	}
	if _, err := Run(Prepared{Request: Request{Model: "baseline-v1"}}); err == nil {
		t.Fatal("Run accepted an experimental model")
	}
}

func TestBoundaryInputsRejected(t *testing.T) {
	state := replayPlane(t, "dart")
	bad := []model.Throw{
		{Angle: 20, Speed: 0},
		{Angle: 20, Speed: -1},
		{Angle: 20, Speed: 15, Crosswind: 4.5},
		{Angle: 20, Speed: 15, Crosswind: -4.01},
		{Angle: math.NaN(), Speed: 15},
		{Angle: math.Inf(1), Speed: 15},
		{Angle: 20, Speed: math.NaN()},
		{Angle: 20, Speed: math.Inf(-1)},
		{Angle: 20, Speed: 15, Wind: math.NaN()},
		{Angle: 20, Speed: 15, Wind: math.Inf(1)},
		{Angle: 20, Speed: 15, Crosswind: math.NaN()},
		{Angle: 20, Speed: 15, Crosswind: math.Inf(1)},
	}
	for i, thr := range bad {
		if _, err := Simulate(Request{Geometry: state, GSM: 80, ShapeKeep: 1, Throw: thr}); err == nil {
			t.Errorf("case %d: invalid throw accepted: %+v", i, thr)
		}
	}
}
