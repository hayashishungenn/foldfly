package aero

import (
	"encoding/json"
	"math"
	"os"
	"testing"

	"foldfly/internal/compat/jsjson"
	"foldfly/internal/model"
	"foldfly/internal/testutil"
)

type goldenFlight struct {
	Spec struct {
		ID    string  `json:"id"`
		Angle float64 `json:"angle"`
		Speed float64 `json:"speed"`
		GSM   int     `json:"gsm"`
		N     int     `json:"n"`
	} `json:"spec"`
	Summary struct {
		Distance float64 `json:"distance"`
		Duration float64 `json:"duration"`
		Height   float64 `json:"height"`
		Landed   bool    `json:"landed"`
		Drift    float64 `json:"drift"`
	} `json:"summary"`
	Projections []model.Sample `json:"projections"`
}

func readV6(t *testing.T, parts ...string) []byte {
	t.Helper()
	data, err := os.ReadFile(testutil.GoldenFile("v6", parts...))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func goldenAero(t *testing.T, id string, gsm int) model.Aero {
	t.Helper()
	raw := readV6(t, "aero", "aero-21.json")
	value, err := jsjson.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range value.Array {
		idValue, _ := row.Get("id")
		gsmValue, _ := row.Get("gsm")
		if idValue.String != id || int(gsmValue.Number) != gsm {
			continue
		}
		aeroValue, _ := row.Get("aero")
		var a model.Aero
		if err := json.Unmarshal(jsjson.Marshal(aeroValue), &a); err != nil {
			t.Fatal(err)
		}
		return a
	}
	t.Fatalf("no aero fixture for %s/%d", id, gsm)
	return model.Aero{}
}

func TestTrajectoriesMatchFrozenTolerance(t *testing.T) {
	cases := []struct {
		id  string
		gsm int
		n   int
	}{
		{"dart", 80, 38}, {"suzanne", 100, 241}, {"mach5", 100, 369},
		{"skyking", 80, 884}, {"zerofighter", 80, 872},
	}
	for _, tc := range cases {
		var want goldenFlight
		if err := json.Unmarshal(readV6(t, "trajectories", tc.id+".json"), &want); err != nil {
			t.Fatal(err)
		}
		if len(want.Projections) != tc.n {
			t.Fatalf("%s sample count %d != %d", tc.id, len(want.Projections), tc.n)
		}
		a := goldenAero(t, tc.id, tc.gsm)
		flight, err := Simulate(a, model.Throw{Angle: want.Spec.Angle, Speed: want.Spec.Speed}, DefaultSimOptions())
		if err != nil {
			t.Fatalf("%s simulate: %v", tc.id, err)
		}
		if len(flight.Samples) != len(want.Projections) {
			t.Fatalf("%s Go samples %d != golden %d", tc.id, len(flight.Samples), len(want.Projections))
		}
		maxDiff := 0.0
		for i := range flight.Samples {
			g, w := flight.Samples[i], want.Projections[i]
			for _, d := range []float64{
				math.Abs(g.T - w.T), math.Abs(g.X - w.X), math.Abs(g.Y - w.Y), math.Abs(g.Pitch - w.Pitch),
				math.Abs(g.Alpha - w.Alpha), math.Abs(g.Beta - w.Beta), math.Abs(g.AirSpeed - w.AirSpeed),
				math.Abs(g.Q - w.Q), math.Abs(g.CL - w.CL), math.Abs(g.CD - w.CD),
				math.Abs(g.AX - w.AX), math.Abs(g.AY - w.AY), math.Abs(g.AZ - w.AZ),
			} {
				maxDiff = math.Max(maxDiff, d)
			}
		}
		if maxDiff > 1e-8 {
			t.Errorf("%s telemetry maxAbsDiff %.3g > frozen 1e-8", tc.id, maxDiff)
		}
		if math.Abs(flight.Distance-want.Summary.Distance) > 1e-8 || math.Abs(flight.Duration-want.Summary.Duration) > 1e-8 {
			t.Errorf("%s summary distance %.12g/%.12g duration %.12g/%.12g", tc.id,
				flight.Distance, want.Summary.Distance, flight.Duration, want.Summary.Duration)
		}
	}
}

func TestPrepareSolverUsesGeometryOnly(t *testing.T) {
	a := goldenAero(t, "suzanne", 100)
	ctx := PrepareSolver(a, "empirical", false, DefaultSimOptions())
	for _, gate := range []float64{ctx.Gates.Cambered, ctx.Gates.EnduranceMode, ctx.Gates.PenetratorMode, ctx.Gates.DistanceGliderMode, ctx.Gates.ShapeKeep} {
		if math.IsNaN(gate) || gate < 0 || gate > 1 {
			t.Fatalf("invalid gate %v", ctx.Gates)
		}
	}
	if ctx.Gates.AR != a.AspectRatio {
		t.Fatalf("AR gate mismatch")
	}
}

// TestSimulateRejectsLateralPath was removed in G11-B1: the lateral path is
// no longer rejected but simulated (TS parity, see lateral_test.go).
// Out-of-envelope crosswind is still rejected; that contract now lives in
// TestSimulateCrosswindValidation.
