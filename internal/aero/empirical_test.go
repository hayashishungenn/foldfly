package aero

import (
	"bufio"
	"encoding/json"
	"math"
	"os"
	"testing"

	"foldfly/internal/compat/jsjson"
	"foldfly/internal/testutil"
)

func TestEmpiricalGridMatchesFrozenTolerance(t *testing.T) {
	file, err := os.Open(testutil.GoldenFile("v6", "empirical", "grid-56700.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1024*128), 1024*128)
	count, maxDiff := 0, 0.0
	for scanner.Scan() {
		line := scanner.Bytes()
		value, err := jsjson.Parse(line)
		if err != nil {
			t.Fatal(err)
		}
		inputValue, _ := value.Get("input")
		outValue, _ := value.Get("out")
		var in EmpiricalInput
		if err := json.Unmarshal(jsjson.Marshal(inputValue), &in); err != nil {
			t.Fatal(err)
		}
		var want EmpiricalCorrections
		if err := json.Unmarshal(jsjson.Marshal(outValue), &want); err != nil {
			t.Fatal(err)
		}
		got := EmpiricalCorrectionsOf(in)
		for _, d := range []float64{
			math.Abs(got.CL - want.CL), math.Abs(got.CD - want.CD),
			math.Abs(got.CLCamber - want.CLCamber), math.Abs(got.Trim - want.Trim),
			math.Abs(got.CD0Clean - want.CD0Clean), math.Abs(got.CDInduced - want.CDInduced),
			math.Abs(got.EOswald - want.EOswald), math.Abs(got.CDBlend - want.CDBlend),
			math.Abs(got.EffectiveRate - want.EffectiveRate),
		} {
			maxDiff = math.Max(maxDiff, d)
		}
		count++
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if count != 56700 {
		t.Fatalf("grid rows %d", count)
	}
	if maxDiff > 1e-10 {
		t.Errorf("empirical grid maxAbsDiff %.3g > frozen 1e-10", maxDiff)
	}
}
