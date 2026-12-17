package daily

import (
	"errors"
	"math"
	"testing"
)

func TestDailyDeterministic(t *testing.T) {
	a := ForDate("2026-12-11")
	b := ForDate("2026-12-11")
	if a != b {
		t.Fatalf("same date must freeze identical challenge: %+v vs %+v", a, b)
	}
	if a.RulesVersion != RulesVersion || a.Seed != SeedFor("2026-12-11", RulesVersion) {
		t.Fatalf("seed/version mismatch: %+v", a)
	}
	if a.Event != "distance" && a.Event != "duration" && a.Event != "accuracy" {
		t.Fatalf("unknown daily event %q", a.Event)
	}
	if SeedFor("2026-12-11", RulesVersion) == SeedFor("2026-12-12", RulesVersion) {
		t.Fatal("adjacent dates must not collide")
	}
	if SeedFor("2026-12-11", 1) == SeedFor("2026-12-11", 2) {
		t.Fatal("rules version must change the seed")
	}
	if a.Event == "accuracy" && a.TargetLine <= 0 {
		t.Fatalf("accuracy day needs a target line: %+v", a)
	}
}

func TestDailyScoreFor(t *testing.T) {
	acc := Challenge{Date: "2026-12-31", Event: "accuracy", TargetLine: 11}
	dist := Challenge{Date: "2026-12-11", Event: "distance"}
	dur := Challenge{Date: "2027-01-01", Event: "duration"}

	cases := []struct {
		name     string
		ch       Challenge
		landed   bool
		distance float64
		duration float64
		drift    float64
		want     float64
		wantErr  bool
		isNotLnd bool
	}{
		{"distance higher value", dist, true, 12.345, 3, 0, 12.345, false, false},
		{"distance valid zero", dist, true, 0, 1, 0, 0, false, false},
		{"duration seconds", dur, true, 4, 27.912, 0, 27.912, false, false},
		{"duration valid zero", dur, true, 1, 0, 0, 0, false, false},
		{"accuracy exact hit", acc, true, 11, 2, 0, 0, false, false},
		{"accuracy overshoot", acc, true, 14.5, 2, 0, 3.5, false, false},
		{"accuracy undershoot", acc, true, 8.25, 2, 0, 2.75, false, false},
		{"accuracy lateral drift", acc, true, 15, 2, 9, 1, false, false},
		{"not landed", acc, false, 11, 2, 0, 0, true, true},
		{"distance NaN", dist, true, math.NaN(), 1, 0, 0, true, false},
		{"duration Inf", dur, true, 1, math.Inf(1), 0, 0, true, false},
		{"drift Inf", acc, true, 11, 1, math.Inf(-1), 0, true, false},
		{"negative distance", dist, true, -1, 1, 0, 0, true, false},
		{"negative duration", dur, true, 1, -0.5, 0, 0, true, false},
		{"accuracy without target", Challenge{Event: "accuracy", TargetLine: 0}, true, 11, 1, 0, 0, true, false},
		{"unknown event", Challenge{Event: "freestyle"}, true, 1, 1, 0, 0, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ScoreFor(tc.ch, tc.landed, tc.distance, tc.duration, tc.drift)
			if tc.isNotLnd {
				if !errors.Is(err, ErrNotLanded) {
					t.Fatalf("ScoreFor error = %v, want ErrNotLanded", err)
				}
				return
			}
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ScoreFor = %v, want error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ScoreFor error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("ScoreFor = %.17g, want %.17g", got, tc.want)
			}
		})
	}
}

func TestDailyUnitsKeysAndDirection(t *testing.T) {
	if BestKey("2026-12-31") != "foldfly-daily-best-2026-12-31" {
		t.Fatalf("BestKey = %q", BestKey("2026-12-31"))
	}
	if Unit("distance") != "m" || Unit("accuracy") != "m" || Unit("duration") != "s" {
		t.Fatalf("Unit mapping wrong: %s/%s/%s", Unit("distance"), Unit("accuracy"), Unit("duration"))
	}
	if !IsLowerBetter("accuracy") || IsLowerBetter("distance") || IsLowerBetter("duration") {
		t.Fatal("only accuracy is lower-better")
	}
}

func TestDailyParseStoredDistinguishesStates(t *testing.T) {
	if v, present, err := ParseStored(""); err != nil || present || v != 0 {
		t.Fatalf("blank = %v/%v/%v, want missing", v, present, err)
	}
	if v, present, err := ParseStored("   "); err != nil || present || v != 0 {
		t.Fatalf("spaces = %v/%v/%v, want missing", v, present, err)
	}
	if v, present, err := ParseStored("0.0000"); err != nil || !present || v != 0 {
		t.Fatalf("zero = %v/%v/%v, want valid zero", v, present, err)
	}
	if v, present, err := ParseStored("-0.0000"); err != nil || !present || v != 0 || math.Signbit(v) {
		t.Fatalf("negative zero = %v/%v/%v, want normalized valid zero", v, present, err)
	}
	for _, raw := range []string{"abc", "1.0x", "NaN", "Inf", "+Inf", "-Inf", "1e999", "-0.5000", "-1.0000", "-0.0001"} {
		if _, present, err := ParseStored(raw); err == nil || present {
			t.Fatalf("ParseStored(%q) = %v/%v, want error", raw, present, err)
		}
	}
}

func TestDailyBestDegenerateInputs(t *testing.T) {
	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -0.0001} {
		if _, _, update, err := DecideBest("", "distance", bad); err == nil || update {
			t.Fatalf("DecideBest(%v) accepted invalid candidate", bad)
		}
	}
	// A malformed stored record is not mistaken for a valid zero; the new
	// valid candidate replaces it.
	if stored, best, update, err := DecideBest("bad", "distance", 12.34567); err != nil || !update || stored != "12.3457" || best != 12.3457 {
		t.Fatalf("malformed stored = %q/%v/%v/%v", stored, best, update, err)
	}
	if stored, best, update, err := DecideBest("NaN", "accuracy", 0.5); err != nil || !update || stored != "0.5000" || best != 0.5 {
		t.Fatalf("non-finite stored = %q/%v/%v/%v", stored, best, update, err)
	}
	// Negative historical records are invalid for every event and must be
	// replaced by a finite non-negative result; a valid zero still wins.
	for _, raw := range []string{"-0.5000", "-1.0000", "-0.0001"} {
		if stored, best, update, err := DecideBest(raw, "accuracy", 4.02); err != nil || !update || stored != "4.0200" || best != 4.02 {
			t.Fatalf("negative stored %q = %q/%v/%v/%v, want replacement", raw, stored, best, update, err)
		}
	}
	if stored, best, update, err := DecideBest("0.0000", "accuracy", 0.5); err != nil || update || stored != "" || best != 0 {
		t.Fatalf("valid zero must keep winning: %q/%v/%v/%v", stored, best, update, err)
	}
}

func TestDailyBestAccuracySequence(t *testing.T) {
	raw := ""
	steps := []struct {
		candidate float64
		wantRaw   string
		wantBest  float64
		wantUpd   bool
	}{
		{1.5, "1.5000", 1.5, true},
		{0.8, "0.8000", 0.8, true},
		{0.0, "0.0000", 0.0, true},
		{1.0, "", 0.0, false},
		{0.00004, "0.0000", 0.0, false},
		{0.00006, "", 0.0, false},
	}
	for i, step := range steps {
		stored, best, update, err := DecideBest(raw, "accuracy", step.candidate)
		if err != nil {
			t.Fatalf("step %d candidate %v: %v", i, step.candidate, err)
		}
		if update != step.wantUpd || best != step.wantBest {
			t.Fatalf("step %d candidate %v = update %v best %v, want %v/%v", i, step.candidate, update, best, step.wantUpd, step.wantBest)
		}
		if update {
			if stored != step.wantRaw {
				t.Fatalf("step %d stored %q, want %q", i, stored, step.wantRaw)
			}
			raw = stored
		} else if stored != "" {
			t.Fatalf("step %d non-update stored %q, want empty", i, stored)
		}
	}
	if stored, best, update, err := DecideBest("1.0000", "accuracy", 0.5); err != nil || !update || stored != "0.5000" || best != 0.5 {
		t.Fatalf("tie/improve from 1.0: %q/%v/%v/%v", stored, best, update, err)
	}
	if stored, best, update, err := DecideBest("0.5000", "accuracy", 0.5); err != nil || update || stored != "" || best != 0.5 {
		t.Fatalf("tie at 0.5 must not overwrite: %q/%v/%v/%v", stored, best, update, err)
	}
}

func TestDailyBestHigherIsBetter(t *testing.T) {
	cases := []struct {
		event   string
		steps   []float64
		upd     []bool
		raws    []string
		initial string
	}{
		{"distance", []float64{0, 10.5, 10.50004, 10.50006, 10.4}, []bool{true, true, false, true, false}, []string{"0.0000", "10.5000", "", "10.5001", ""}, ""},
		{"duration", []float64{9.2, 9.2, 12.0}, []bool{true, false, true}, []string{"9.2000", "", "12.0000"}, ""},
		{"distance", []float64{5.0}, []bool{true}, []string{"5.0000"}, "0.0000"},
	}
	for _, tc := range cases {
		raw := tc.initial
		for i, cand := range tc.steps {
			stored, _, update, err := DecideBest(raw, tc.event, cand)
			if err != nil {
				t.Fatalf("%s[%d]: %v", tc.event, i, err)
			}
			if update != tc.upd[i] || (update && stored != tc.raws[i]) {
				t.Fatalf("%s[%d] cand %v: stored %q update %v, want %q/%v", tc.event, i, cand, stored, update, tc.raws[i], tc.upd[i])
			}
			if update {
				raw = stored
			}
		}
	}
}
