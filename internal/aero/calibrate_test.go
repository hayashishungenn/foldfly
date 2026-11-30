package aero

import (
	"encoding/json"
	"math"
	"os"
	"testing"

	"foldfly/internal/testutil"
)

type goldenAnchor struct {
	ID     string  `json:"id"`
	Metric string  `json:"metric"`
	Target float64 `json:"target"`
	GSM    int     `json:"gsm"`
	Result struct {
		Distance float64 `json:"distance"`
		Duration float64 `json:"duration"`
		Landed   bool    `json:"landed"`
	} `json:"result"`
}

// CalibrationReportAll must derive the same six anchors from folded geometry,
// without reading precomputed aero fixtures. Targets are historical constants.
func TestCalibrationReportDerivesGoldenAnchors(t *testing.T) {
	data, err := os.ReadFile(testutil.GoldenFile("v6", "anchors", "calibration-6.json"))
	if err != nil {
		t.Fatal(err)
	}
	var golden []goldenAnchor
	if err := json.Unmarshal(data, &golden); err != nil {
		t.Fatal(err)
	}
	rows, err := CalibrationReportAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(golden) {
		t.Fatalf("row count %d != golden %d", len(rows), len(golden))
	}
	for i, row := range rows {
		want := golden[i]
		if row.ID != want.ID || row.Metric != want.Metric || int(row.GSM) != want.GSM || row.Target != want.Target {
			t.Fatalf("scenario %d drifted: %+v", i, row)
		}
		if row.Result == nil {
			t.Fatalf("%s/%s has no derived result", row.ID, row.Metric)
		}
		got, expected := row.Result.Duration, want.Result.Duration
		if row.Metric == "distance" {
			got, expected = row.Result.Distance, want.Result.Distance
		}
		if math.Abs(got-expected) > 1e-8 {
			t.Errorf("%s/%s got %.17g want %.17g", row.ID, row.Metric, got, expected)
		}
		if !row.Result.Landed || !want.Result.Landed {
			t.Errorf("%s/%s landed mismatch", row.ID, row.Metric)
		}
	}
}
