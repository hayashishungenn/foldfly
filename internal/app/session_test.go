package app

import (
	"testing"

	"foldfly/internal/model"
)

func mustEffects(t *testing.T, s State, a Action) (State, []Effect) {
	t.Helper()
	next, fx := Reduce(s, a)
	if err := next.Session.Validate(); err != nil {
		t.Fatalf("session invalid after %+v: %v", a, err)
	}
	return next, fx
}

func TestSessionModesAreMutuallyExclusive(t *testing.T) {
	s := NewSession()
	if !s.Owns(ModeFree) || s.Owns(ModeOfficial) {
		t.Fatalf("initial session not free: %+v", s)
	}
	s = s.EnterOfficial("match-1")
	if !s.Owns(ModeOfficial) || s.CompID != "match-1" {
		t.Fatalf("official ownership wrong: %+v", s)
	}
	if s.ChallengeID != "" || s.DailyDate != "" || s.Shared {
		t.Fatalf("official session leaked foreign owners: %+v", s)
	}
	// Entering a new mode discards the previous mode's frozen conditions.
	s = s.EnterDaily("2026-12-22")
	if s.CompID != "" || !s.Owns(ModeDaily) || s.DailyDate != "2026-12-22" {
		t.Fatalf("daily entry kept match owner: %+v", s)
	}
	s = s.EnterCareer("career-2-3")
	if s.DailyDate != "" || !s.Owns(ModeCareer) {
		t.Fatalf("career entry kept daily owner: %+v", s)
	}
	s = s.ExitToFree()
	if !s.Owns(ModeFree) || s.ChallengeID != "" {
		t.Fatalf("exit to free kept owners: %+v", s)
	}
}

func TestSessionDesignTestComposesWithSettlingOwner(t *testing.T) {
	s := NewSession().EnterOfficial("m1").EnterDesignTest()
	if s.Mode != ModeOfficial || !s.DesignTestFlight || s.CompID != "m1" {
		t.Fatalf("design test must keep settling owner: %+v", s)
	}
	free := NewSession().EnterDesignTest()
	if free.Mode != ModeDesignTest || !free.DesignTestFlight {
		t.Fatalf("free design test mode wrong: %+v", free)
	}
	if err := (Session{Mode: ModeOfficial}).Validate(); err == nil {
		t.Fatal("official session without comp id must be invalid")
	}
	if err := (Session{Mode: ModeDaily, CompID: "x", DailyDate: "2026-12-22"}).Validate(); err == nil {
		t.Fatal("daily session carrying match owner must be invalid")
	}
}

func TestReducerLegalAndIllegalStages(t *testing.T) {
	s := NewState()
	// paper -> fold is legal.
	next, fx := mustEffects(t, s, Action{Kind: ActionGoto, To: StageFold})
	if next.Machine.Stage != StageFold {
		t.Fatalf("stage = %s, want fold", next.Machine.Stage)
	}
	if len(fx) == 0 || fx[0].Kind != EffectStageChanged {
		t.Fatalf("expected stage-changed effect, got %+v", fx)
	}
	// fold -> settlement is illegal: state untouched, single illegal effect.
	same, fx := Reduce(next, Action{Kind: ActionGoto, To: StageSettlement})
	if same.Machine.Stage != StageFold {
		t.Fatalf("illegal jump moved stage to %s", same.Machine.Stage)
	}
	if len(fx) != 1 || fx[0].Kind != EffectIllegalStage {
		t.Fatalf("expected single illegal-stage effect, got %+v", fx)
	}
}

func TestReducerStartFlightMintsThrowToken(t *testing.T) {
	s := NewState()
	s, _ = Reduce(s, Action{Kind: ActionGoto, To: StageReady})
	next, fx := mustEffects(t, s, Action{Kind: ActionStartFlight})
	found := false
	for _, e := range fx {
		if e.Kind == EffectRunFlight && e.ThrowID == 1 && e.SessionID == 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("run-flight effect with token 1/1 missing: %+v", fx)
	}
	if next.HasThrow {
		t.Fatal("start-flight must not freeze a throw before launch resolution")
	}
}

func TestFreezeThrowAndTokenInvalidation(t *testing.T) {
	s := NewState()
	s2, snap := FreezeThrow(s, model.Throw{Angle: 20, Speed: 12, Wind: 1, Crosswind: -0.5}, "dart", true)
	if !s2.HasThrow || !snap.Matches(1, 1) {
		t.Fatalf("snapshot tokens wrong: %+v has=%v", snap, s2.HasThrow)
	}
	if snap.Launch.Angle != 20 || snap.Launch.Crosswind != -0.5 || !snap.TrimApplied || snap.PlaneID != "dart" {
		t.Fatalf("snapshot payload wrong: %+v", snap)
	}
	// A new session invalidates outstanding throw tokens.
	s3, _ := Reduce(s2, Action{Kind: ActionEnterDaily, DailyDate: "2026-12-22"})
	if snap.Matches(s3.Tokens.SessionID(), snap.ThrowID) {
		t.Fatal("stale snapshot matched new session")
	}
	// FreezeThrow returns a fresh state; the input state is untouched.
	if s.HasThrow || s.Tokens.CurrentThrow() != 0 {
		t.Fatal("FreezeThrow mutated its input state")
	}
}

func TestTokenSourceMonotonicAndSessionInvalidation(t *testing.T) {
	ts := NewTokenSource()
	if ts.SessionID() != 1 {
		t.Fatalf("initial session = %d, want 1", ts.SessionID())
	}
	if ts.NextThrow() != 1 || ts.NextThrow() != 2 {
		t.Fatal("throw tokens must increase monotonically")
	}
	if ts.NextSession() != 2 || ts.CurrentThrow() != 0 {
		t.Fatal("new session must reset throw tokens")
	}
	if ts.NextThrow() != 1 {
		t.Fatal("first throw in a new session must be token 1")
	}
}
