// Command calibrate compares Go simulations against the six frozen v6 anchors.
package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"

	"foldfly/internal/aero"
	"foldfly/internal/compat/jsjson"
	"foldfly/internal/model"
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

func goldens() ([]anchor, map[string]model.Aero) {
	var anchors []anchor
	if err := json.Unmarshal(read(testutil.GoldenFile("v6", "anchors", "calibration-6.json")), &anchors); err != nil {
		panic(err)
	}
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
	return anchors, aeros
}

func main() {
	anchors, aeros := goldens()
	failures := 0
	fmt.Printf("%-12s %-8s %8s %14s %14s %s\n", "plane", "metric", "target", "golden", "go", "status")
	for _, row := range anchors {
		a, ok := aeros[fmt.Sprintf("%s/%d", row.ID, row.GSM)]
		if !ok {
			fmt.Printf("%-12s missing aero fixture\n", row.ID)
			failures++
			continue
		}
		flight, err := aero.Simulate(a, model.Throw{Angle: row.Settings.Angle, Speed: row.Settings.Speed, Wind: row.Settings.Wind}, aero.DefaultSimOptions())
		if err != nil {
			fmt.Printf("%-12s simulate error: %v\n", row.ID, err)
			failures++
			continue
		}
		got, want := flight.Duration, row.Result.Duration
		if row.Metric == "distance" {
			got, want = flight.Distance, row.Result.Distance
		}
		parity := math.Abs(got-want) <= 1e-8
		magnitude := got >= row.Target/2 && got <= row.Target*2
		status := "OK"
		if !parity || !magnitude || !flight.Landed {
			status = "FAIL"
			failures++
		}
		fmt.Printf("%-12s %-8s %8.2f %14.9f %14.9f %s\n", row.ID, row.Metric, row.Target, want, got, status)
	}
	if failures > 0 {
		fmt.Printf("calibrate-go: %d failure(s)\n", failures)
		os.Exit(1)
	}
	fmt.Println("calibrate-go: 6/6 anchors match frozen values and target order of magnitude")
}
