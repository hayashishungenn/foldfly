// Command calibrate compares Go simulations against the six frozen v6 anchors.
// It reports two sections: replaying the frozen Aero fixtures through the
// solver, and recomputing the full geometry -> Extract -> flight pipeline from
// the embedded plane data. Both must match the frozen values within 1e-8 and
// keep the target order of magnitude; targets and tolerances are never changed.
package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"

	"foldfly/internal/aero"
	"foldfly/internal/compat/jsjson"
	flightpkg "foldfly/internal/flight"
	"foldfly/internal/fold"
	"foldfly/internal/model"
	"foldfly/internal/paperdata"
	"foldfly/internal/testutil"
)

type anchor struct {
	ID       string  `json:"id"`
	Metric   string  `json:"metric"`
	Target   float64 `json:"target"`
	Settings struct {
		Angle float64 `json:"angle"`
		Speed float64 `json:"speed"`
		Wind  float64 `json:"wind"`
	} `json:"settings"`
	GSM    int `json:"gsm"`
	Result struct {
		Distance float64 `json:"distance"`
		Duration float64 `json:"duration"`
		Landed   bool    `json:"landed"`
	} `json:"result"`
}

func read(path string) []byte {
	data, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	return data
}

func goldens() []anchor {
	var anchors []anchor
	if err := json.Unmarshal(read(testutil.GoldenFile("v6", "anchors", "calibration-6.json")), &anchors); err != nil {
		panic(err)
	}
	return anchors
}

func fixtureAeros() map[string]model.Aero {
	value, err := jsjson.Parse(read(testutil.GoldenFile("v6", "aero", "aero-21.json")))
	if err != nil {
		panic(err)
	}
	aeros := map[string]model.Aero{}
	for _, row := range value.Array {
		id, _ := row.Get("id")
		gsm, _ := row.Get("gsm")
		aeroValue, _ := row.Get("aero")
		var a model.Aero
		if err := json.Unmarshal(jsjson.Marshal(aeroValue), &a); err != nil {
			panic(err)
		}
		aeros[fmt.Sprintf("%s/%d", id.String, int(gsm.Number))] = a
	}
	return aeros
}

func main() {
	anchors := goldens()
	aeros := fixtureAeros()
	failures := 0

	fmt.Println("== frozen Aero fixture replay ==")
	fmt.Printf("%-12s %-8s %8s %14s %14s %s\n", "plane", "metric", "target", "golden", "go", "status")
	frozenValues := map[string]float64{}
	for _, row := range anchors {
		a, ok := aeros[fmt.Sprintf("%s/%d", row.ID, row.GSM)]
		if !ok {
			fmt.Printf("%-12s missing aero fixture\n", row.ID)
			failures++
			continue
		}
		res, err := flightpkg.RunAero(a, model.Throw{Angle: row.Settings.Angle, Speed: row.Settings.Speed, Wind: row.Settings.Wind}, aero.DefaultSimOptions())
		if err != nil {
			fmt.Printf("%-12s simulate error: %v\n", row.ID, err)
			failures++
			continue
		}
		got, want := res.Duration, row.Result.Duration
		if row.Metric == "distance" {
			got, want = res.Distance, row.Result.Distance
		}
		key := row.ID + "/" + row.Metric
		frozenValues[key] = want
		parity := math.Abs(got-want) <= 1e-8
		magnitude := got >= row.Target/2 && got <= row.Target*2
		status := "OK"
		if !parity || !magnitude || !res.Landed {
			status = "FAIL"
			failures++
		}
		fmt.Printf("%-12s %-8s %8.2f %14.9f %14.9f %s\n", row.ID, row.Metric, row.Target, want, got, status)
	}
	if failures == 0 {
		fmt.Println("calibrate-go: 6/6 anchors match frozen values and target order of magnitude")
	}

	fmt.Println("== geometry recompute (data/planes -> fold.Replay -> flight.Prepare -> flight.Run) ==")
	fmt.Printf("%-12s %-8s %8s %14s %14s %14s %s\n", "plane", "metric", "target", "golden", "go", "delta", "status")
	programs, err := fold.AllPlaneSteps()
	if err != nil {
		fmt.Printf("load plane programs: %v\n", err)
		os.Exit(1)
	}
	sheetPaper := paperdata.Papers[0]
	sheet := fold.Sheet{Width: sheetPaper.Width, Height: sheetPaper.Height}
	geometryFailures := 0
	for _, row := range aero.CalibrationScenarios() {
		program, ok := programs[row.ID]
		if !ok || len(program) == 0 {
			fmt.Printf("%-12s missing plane program\n", row.ID)
			geometryFailures++
			continue
		}
		state, err := fold.Replay(sheet, len(program), program)
		if err != nil {
			fmt.Printf("%-12s replay error: %v\n", row.ID, err)
			geometryFailures++
			continue
		}
		prepared, err := flightpkg.Prepare(flightpkg.Request{
			Geometry: state, GSM: row.GSM, ShapeKeep: 1,
			Throw: row.Settings, Model: aero.ModelLegacyV7,
		})
		if err != nil {
			fmt.Printf("%-12s prepare error: %v\n", row.ID, err)
			geometryFailures++
			continue
		}
		res, err := flightpkg.Run(prepared)
		if err != nil {
			fmt.Printf("%-12s run error: %v\n", row.ID, err)
			geometryFailures++
			continue
		}
		got, want := res.Duration, frozenValues[row.ID+"/"+row.Metric]
		if row.Metric == "distance" {
			got = res.Distance
		}
		if _, ok := frozenValues[row.ID+"/"+row.Metric]; !ok {
			fmt.Printf("%-12s missing frozen anchor value\n", row.ID)
			geometryFailures++
			continue
		}
		delta := math.Abs(got - want)
		parity := delta <= 1e-8
		magnitude := got >= row.Target/2 && got <= row.Target*2
		status := "OK"
		if !parity || !magnitude || !res.Landed {
			status = "FAIL"
			geometryFailures++
		}
		fmt.Printf("%-12s %-8s %8.2f %14.9f %14.9f %14.3e %s\n", row.ID, row.Metric, row.Target, want, got, delta, status)
	}
	failures += geometryFailures
	if geometryFailures == 0 {
		fmt.Println("calibrate-go: geometry recompute 6/6 anchors match frozen values and target order of magnitude")
	}
	if failures > 0 {
		fmt.Printf("calibrate-go: %d failure(s)\n", failures)
		os.Exit(1)
	}
}
