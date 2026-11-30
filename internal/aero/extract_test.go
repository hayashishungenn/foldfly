package aero

import (
	"encoding/json"
	"math"
	"testing"

	"foldfly/internal/compat/jsjson"
	"foldfly/internal/fold"
	"foldfly/internal/model"
	"foldfly/internal/paperdata"
)

func aeroScalars(a model.Aero) []float64 {
	return []float64{
		a.Mass, a.CG.X, a.CG.Y, a.Span, a.WingArea, a.AspectRatio, a.Chord, a.WettedArea,
		a.NoseY, a.AerodynamicCenter.X, a.AerodynamicCenter.Y, a.WingCentroid.X, a.WingCentroid.Y,
		a.CGDepth, a.PitchInertia, a.WingPitchSecondMoment, a.FrictionChord,
		a.BodySideArea, a.BodyFrictionChord, a.KeelAftArea, a.KeelAftLever,
	}
}

func TestExtractMatchesV6Aero21(t *testing.T) {
	value, err := jsjson.Parse(readV6(t, "aero", "aero-21.json"))
	if err != nil {
		t.Fatal(err)
	}
	programs, err := fold.AllPlaneSteps()
	if err != nil {
		t.Fatal(err)
	}
	sheet := paperdata.Papers[0]
	for _, row := range value.Array {
		idValue, _ := row.Get("id")
		gsmValue, _ := row.Get("gsm")
		id := idValue.String
		gsm := int(gsmValue.Number)
		state, err := fold.Replay(fold.Sheet{Width: sheet.Width, Height: sheet.Height}, len(programs[id]), programs[id])
		if err != nil {
			t.Fatalf("%s replay: %v", id, err)
		}
		got, err := Extract(state, float64(gsm))
		if err != nil {
			t.Fatalf("%s/%d extract: %v", id, gsm, err)
		}
		wantValue, _ := row.Get("aero")
		var want model.Aero
		if err := json.Unmarshal(jsjson.Marshal(wantValue), &want); err != nil {
			t.Fatal(err)
		}
		gotScalars, wantScalars := aeroScalars(got), aeroScalars(want)
		maxDiff := 0.0
		maxIndex := 0
		for i := range gotScalars {
			if d := math.Abs(gotScalars[i] - wantScalars[i]); d > maxDiff {
				maxDiff, maxIndex = d, i
			}
		}
		if maxDiff > 1e-12 {
			t.Errorf("%s/%d Aero field %d maxAbsDiff %.3g got %.17g want %.17g > frozen 1e-12; span %.17g/%.17g area %.17g/%.17g", id, gsm, maxIndex, maxDiff, gotScalars[maxIndex], wantScalars[maxIndex], got.Span, want.Span, got.WingArea, want.WingArea)
		}
	}
}
