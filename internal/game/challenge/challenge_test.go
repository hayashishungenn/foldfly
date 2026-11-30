package challenge_test

import (
	"testing"

	"foldfly/internal/game/challenge"
)

func TestWorldRecordsSeparateFromCalibrationTargets(t *testing.T) {
	type want struct {
		key   challenge.RecordKey
		value float64
		date  string
	}
	for _, w := range []want{
		{challenge.DistanceCurrent, 98.43, "2025-12-28"},
		{challenge.DistanceMach5Milestone, 88.31, "2022-12"},
		{challenge.DistanceSuzanneMilestone, 69.14, "2012-02"},
		{challenge.DurationCurrent, 31.2, "2026-02"},
		{challenge.DurationZeroFighter, 29.2, "2010-12"},
		{challenge.DurationSkyKing, 27.9, "2009-04"},
	} {
		got := challenge.WorldRecords[w.key]
		if got.Value != w.value || got.Date != w.date || got.Meta == nil {
			t.Fatalf("record %s changed: %+v", w.key, got)
		}
	}
	if challenge.FormatRecord(88.31) != "88.31" || challenge.FormatRecord(29.2) != "29.2" ||
		challenge.FormatRecord(98.43) != "98.43" || challenge.FormatRecord(31.2) != "31.2" {
		t.Fatal("formatRecord mismatch")
	}
	m, wr, ml, wl := challenge.Labels(challenge.ModeDistance)
	if m != 88.31 || wr != 98.43 || ml != "88.31" || wl != "98.43" {
		t.Fatalf("distance labels: %v %v %s %s", m, wr, ml, wl)
	}
	res := challenge.ChallengeResult(challenge.ModeDuration, 0, 29.2)
	if res.Target != 29.2 || res.WorldRecord != 31.2 || !res.Beaten || res.WorldRecordBeaten || res.Unit != "s" {
		t.Fatalf("duration result: %+v", res)
	}
	// Calibration target 88 m is a physics fit, not the 88.31 m milestone.
	if challenge.WorldRecords[challenge.DistanceMach5Milestone].Value != 88.31 {
		t.Fatal("milestone conflated with calibration target")
	}
}
