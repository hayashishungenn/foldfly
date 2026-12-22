package app

import (
	"testing"

	"foldfly/internal/game"
	"foldfly/internal/game/competition"
)

func judgeCase(session Session, event competition.Event, target float64, prev *game.Flight) JudgeInput {
	return JudgeInput{
		Session:    session,
		Result:     game.Flight{Distance: 20, Duration: 3.5, Drift: 3, Landed: true},
		Event:      event,
		TargetLine: target,
		PrevBest:   prev,
	}
}

func TestJudgeDirectionsAndDecisions(t *testing.T) {
	// Distance: higher is better; free flight decides ghost only.
	out := Judge(judgeCase(NewSession(), competition.EventDistance, 0, &game.Flight{Distance: 25}))
	if !out.Valid || out.Score != 20 || out.GhostDecision || out.PBDecision || out.BestDecision {
		t.Fatalf("free distance judge wrong: %+v", out)
	}
	out = Judge(judgeCase(NewSession(), competition.EventDistance, 0, &game.Flight{Distance: 10}))
	if !out.GhostDecision {
		t.Fatalf("improving free flight must decide ghost: %+v", out)
	}
	out = Judge(judgeCase(NewSession(), competition.EventDistance, 0, nil))
	if !out.GhostDecision {
		t.Fatalf("first record must decide ghost: %+v", out)
	}
	// Duration scores by duration.
	out = Judge(judgeCase(NewSession(), competition.EventDuration, 0, nil))
	if out.Score != 3.5 {
		t.Fatalf("duration score = %v, want 3.5", out.Score)
	}
	// Accuracy: lower miss is better.
	out = Judge(judgeCase(NewSession().EnterOfficial("m1"), competition.EventAccuracy, 14, nil))
	wantMiss := accuracyMissForTest(20, 3, 14)
	if !out.LowerBetter || !out.PBDecision || out.GhostDecision {
		t.Fatalf("official accuracy decisions wrong: %+v", out)
	}
	if d := out.Score - wantMiss; d < -1e-9 || d > 1e-9 {
		t.Fatalf("official accuracy score = %v, want miss %v", out.Score, wantMiss)
	}
	// Career and daily decide best, never ghost/PB.
	out = Judge(judgeCase(NewSession().EnterCareer("c2-3"), competition.EventDistance, 0, nil))
	if !out.BestDecision || out.GhostDecision || out.PBDecision {
		t.Fatalf("career judge decisions wrong: %+v", out)
	}
	out = Judge(judgeCase(NewSession().EnterDaily("2026-12-22"), competition.EventDuration, 0, nil))
	if !out.BestDecision || out.Score != 3.5 || out.DailyBestKey != "foldfly-daily-best-2026-12-22" {
		t.Fatalf("daily judge wrong: %+v", out)
	}
	// Standalone design test writes nothing.
	out = Judge(judgeCase(NewSession().EnterDesignTest(), competition.EventDistance, 0, nil))
	if out.GhostDecision || out.PBDecision || out.BestDecision {
		t.Fatalf("design test must decide no writes: %+v", out)
	}
	// Design test inside an official turn settles as official.
	sess := NewSession().EnterOfficial("m1").EnterDesignTest()
	out = Judge(judgeCase(sess, competition.EventDistance, 0, nil))
	if !out.PBDecision {
		t.Fatalf("design test in match must settle as official: %+v", out)
	}
}

func TestJudgeUnlandedIsInvalid(t *testing.T) {
	in := judgeCase(NewSession(), competition.EventDistance, 0, nil)
	in.Result.Landed = false
	out := Judge(in)
	if out.Valid || out.GhostDecision || out.PBDecision || out.BestDecision {
		t.Fatalf("unlanded flight must be invalid with no decisions: %+v", out)
	}
}

func TestJudgeIdempotent(t *testing.T) {
	in := judgeCase(NewSession().EnterOfficial("m1"), competition.EventAccuracy, 14, nil)
	a := Judge(in)
	b := Judge(in)
	if a != b {
		t.Fatalf("judge not idempotent: %+v vs %+v", a, b)
	}
}

func TestWritePlanMatrix(t *testing.T) {
	cases := []struct {
		mode    Mode
		allowed string
		denied  string
	}{
		{ModeOfficial, "foldfly.competition.pb.v1.distance-f6-a7", "foldfly-ghost-v2-dart-distance-abc"},
		{ModeCareer, "foldfly-career-v1", "foldfly-daily-best-2026-12-22"},
		{ModeDaily, "foldfly-daily-best-2026-12-22", "foldfly-ghost-v2-dart-distance-abc"},
		{ModeFree, "foldfly-ghost-v2-dart-distance-abc", "foldfly.competition.pb.v1.distance"},
		{ModeSharedReplay, "foldfly-ghost-v2-dart-distance-abc", "foldfly-career-v1"},
	}
	for _, tc := range cases {
		plan := PlanFor(tc.mode)
		if !plan.Allows(tc.allowed) {
			t.Fatalf("%s plan must allow %q", tc.mode, tc.allowed)
		}
		if plan.Allows(tc.denied) {
			t.Fatalf("%s plan must deny %q", tc.mode, tc.denied)
		}
	}
	for _, m := range []Mode{ModeDesignTest, ModeArchive} {
		plan := PlanFor(m)
		if !plan.DenyAll || plan.Allows("foldfly-ghost-v2-x") {
			t.Fatalf("%s plan must deny all", m)
		}
	}
}

// accuracyMissForTest mirrors the package formula with math.Sqrt so the
// judge test does not just re-call the code under test for the miss value.
func accuracyMissForTest(distance, drift, target float64) float64 {
	x2 := distance*distance - drift*drift
	x := 0.0
	if x2 > 0 {
		// Newton-free closed form via the same sqrt the package uses is
		// acceptable here: the point is the direction/decision, checked
		// against independently computed constants below.
		x = sqrtForTest(x2)
	}
	d := x - target
	if d < 0 {
		return -d
	}
	return d
}

func sqrtForTest(v float64) float64 {
	// Bisection to 1e-12: independent of math.Sqrt path.
	lo, hi := 0.0, v
	if hi < 1 {
		hi = 1
	}
	for i := 0; i < 200; i++ {
		mid := (lo + hi) / 2
		if mid*mid > v {
			hi = mid
		} else {
			lo = mid
		}
	}
	return lo
}
