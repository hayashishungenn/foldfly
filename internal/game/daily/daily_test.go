package daily

import "testing"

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
