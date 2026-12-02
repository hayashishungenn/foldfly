package aero

import (
	"testing"

	"foldfly/internal/fold"
	"foldfly/internal/model"
)

func checkCodes(check StructureCheck) map[string]CheckLevel {
	out := make(map[string]CheckLevel, len(check.Issues))
	for _, issue := range check.Issues {
		out[issue.Code] = issue.Level
	}
	return out
}

func dartFullState(t *testing.T) (fold.FoldState, model.Aero) {
	t.Helper()
	programs, err := fold.AllPlaneSteps()
	if err != nil {
		t.Fatal(err)
	}
	steps := programs["dart"]
	sheet := fold.Sheet{Width: 0.21, Height: 0.297}
	state, err := fold.Replay(sheet, len(steps), steps)
	if err != nil {
		t.Fatal(err)
	}
	a, err := Extract(state, 80)
	if err != nil {
		t.Fatal(err)
	}
	return state, a
}

func TestCheckFlightReadyValid(t *testing.T) {
	state, a := dartFullState(t)
	check := CheckFlightReady(state, fold.Sheet{Width: 0.21, Height: 0.297}, nil, a, 80)
	for _, issue := range check.Issues {
		if issue.Level == CheckBlock {
			t.Fatalf("valid dart blocked: %+v", issue)
		}
	}
	if check.Metrics.MassKg != a.Mass || check.Metrics.WingAreaM2 != a.WingArea {
		t.Fatalf("metrics not measured: %+v", check.Metrics)
	}
	if !check.Metrics.InertiaValid {
		t.Fatal("dart inertia must validate")
	}
}

func TestCheckFlightReadyBlocks(t *testing.T) {
	state, a := dartFullState(t)
	sheet := fold.Sheet{Width: 0.21, Height: 0.297}
	if got := CheckFlightReady(state, sheet, nil, a, 0); got.Level != CheckBlock || checkCodes(got)["GSM_INVALID"] != CheckBlock {
		t.Fatalf("bad gsm: %+v", got)
	}
	badMass := a
	badMass.Mass = 0
	if got := CheckFlightReady(state, sheet, nil, badMass, 80); checkCodes(got)["MASS_INVALID"] != CheckBlock {
		t.Fatalf("bad mass: %+v", got)
	}
	badArea := a
	badArea.WingArea = 0
	if got := CheckFlightReady(state, sheet, nil, badArea, 80); checkCodes(got)["NO_AERO_AREA"] != CheckBlock {
		t.Fatalf("bad area: %+v", got)
	}
	badSpan := a
	badSpan.Span = 0
	if got := CheckFlightReady(state, sheet, nil, badSpan, 80); checkCodes(got)["GEOMETRY_DEGENERATE"] != CheckBlock {
		t.Fatalf("bad span: %+v", got)
	}
	if got := CheckFlightReady(fold.FoldState{}, sheet, nil, a, 80); checkCodes(got)["MATERIAL_AREA"] != CheckBlock ||
		checkCodes(got)["INERTIA_INVALID"] != CheckBlock {
		t.Fatalf("empty state: %+v", got)
	}
}

func TestCheckFlightReadyCautions(t *testing.T) {
	state, a := dartFullState(t)
	sheet := fold.Sheet{Width: 0.21, Height: 0.297}
	unstable := a
	unstable.AerodynamicCenter = model.Point{X: a.CG.X, Y: a.CG.Y - a.Chord}
	if got := CheckFlightReady(state, sheet, nil, unstable, 80); checkCodes(got)["UNSTABLE"] != CheckCaution {
		t.Fatalf("negative margin: %+v", got)
	}
	flat := a
	flat.AspectRatio = 0.2
	if got := CheckFlightReady(state, sheet, nil, flat, 80); checkCodes(got)["LOW_AR"] != CheckCaution {
		t.Fatalf("low AR: %+v", got)
	}
	if got := CheckFlightReady(state, sheet, nil, a, 80); got.Level == CheckBlock {
		t.Fatalf("dart must not block, got %+v", got.Issues)
	}
}
