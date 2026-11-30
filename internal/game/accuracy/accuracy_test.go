package accuracy_test

import (
	"math"
	"testing"

	"foldfly/internal/game/accuracy"
	"foldfly/internal/game/winds"
)

func TestSeededWindsAndTargetDeterministic(t *testing.T) {
	a := winds.GenerateRoundWinds(7, 3)
	b := winds.GenerateRoundWinds(7, 3)
	if len(a) != 3 || a[0] != b[0] || a[2] != b[2] {
		t.Fatalf("winds not deterministic: %+v vs %+v", a, b)
	}
	for _, w := range a {
		if math.Abs(w.Head) > 3 || math.Abs(w.Cross) > 3 || math.Mod(w.Head*2, 1) != 0 {
			t.Fatalf("wind out of range/step: %+v", w)
		}
	}
	target := accuracy.TargetFromSeed(7)
	if target != accuracy.TargetFromSeed(7) || target < accuracy.TargetMin || target > accuracy.TargetMax || math.Mod(target*2, 1) != 0 {
		t.Fatalf("target invalid: %v", target)
	}
	if r := winds.SeededRandom(7)(); r != winds.SeededRandom(7)() || r < 0 || r >= 1 {
		t.Fatalf("PRNG not deterministic: %v", r)
	}
}

func TestAccuracyMiss(t *testing.T) {
	if got := accuracy.Miss(20, 0, 14); got != 6 {
		t.Fatalf("miss = %v", got)
	}
	// 3-4-5 triangle: drift 3 leaves 4 m downrange.
	if got := accuracy.Miss(5, 3, 4); got != 0 {
		t.Fatalf("drift-adjusted miss = %v", got)
	}
}
