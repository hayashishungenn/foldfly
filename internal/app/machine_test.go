package app

import (
	"errors"
	"testing"
)

func TestLegalAndIllegalTransitions(t *testing.T) {
	m := NewMachine()
	if m.Stage != StageWorkshop {
		t.Fatalf("initial stage = %q", m.Stage)
	}
	if err := m.Goto(StageFold); err != nil {
		t.Fatal(err)
	}
	if err := m.Goto(StageFlight); err != nil {
		t.Fatal(err)
	}
	m.SessionActive = true
	if err := m.Settle(); err != nil {
		t.Fatal(err)
	}
	if !m.SessionActive || m.Stage != StageResult {
		t.Fatalf("result stage must retain session: %+v", m)
	}
	if err := m.Goto(StageWorkshop); err != nil || m.SessionActive {
		t.Fatalf("leaving result must clear session: %v %+v", err, m)
	}

	if IsLegal(StageFold, StageSettlement) {
		t.Fatal("fold -> result must be illegal")
	}
	m = NewMachine()
	if err := m.Goto(StageSettlement); err == nil || !errors.Is(err, ErrIllegalTransition) {
		t.Fatalf("expected illegal transition, got %v", err)
	}
	if m.Stage != StagePaper {
		t.Fatal("illegal transition mutated stage")
	}
	if err := m.Pause(1000); err == nil || !errors.Is(err, ErrWrongStage) {
		t.Fatalf("pause outside flight: %v", err)
	}
	transitions := LegalTransitions()
	if len(transitions) < 20 || transitions[0].From > transitions[1].From {
		t.Fatalf("transition table not stable: %v", transitions)
	}
}

func TestStageQueueOrder(t *testing.T) {
	m := NewMachine()
	if err := m.StartFlight(0); err != nil {
		t.Fatal(err)
	}
	kinds := m.Queue.Kinds()
	want := []EventKind{EventStage, EventWind, EventRender, EventFrame}
	if len(kinds) != len(want) {
		t.Fatalf("queue = %v", kinds)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("queue = %v, want %v", kinds, want)
		}
	}
	for i, e := range m.Queue.Drain() {
		if e.Seq != uint64(i) {
			t.Fatalf("event seq %d = %d", i, e.Seq)
		}
	}
	if m.Queue.Len() != 0 {
		t.Fatal("queue not drained")
	}
}

func TestHiddenPauseAndResume(t *testing.T) {
	m := NewMachine()
	if err := m.StartFlight(1000); err != nil {
		t.Fatal(err)
	}
	if err := m.SetFlyRate(E2EFlyRate, 1000); err != nil {
		t.Fatal(err)
	}
	if got := m.Playback.Elapsed(2000); got != 10 {
		t.Fatalf("fly-rate=10 elapsed = %g", got)
	}
	if err := m.SetHidden(true, 2000); err != nil || !m.Paused {
		t.Fatalf("hide did not pause: %v", m.Paused)
	}
	if got := m.Playback.Elapsed(9000); got != 10 {
		t.Fatalf("hidden clock advanced: %g", got)
	}
	if err := m.SetHidden(false, 9000); err != nil || m.Paused {
		t.Fatalf("show did not resume: %v", m.Paused)
	}
	if got := m.Playback.Elapsed(9050); got != 10.5 {
		t.Fatalf("resumed elapsed = %g", got)
	}
	// A manual pause while hidden must not be auto-resumed on show.
	if err := m.Pause(9050); err != nil {
		t.Fatal(err)
	}
	if err := m.SetHidden(true, 9100); err != nil {
		t.Fatal(err)
	}
	if err := m.SetHidden(false, 9200); err != nil || !m.Paused {
		t.Fatalf("manual pause was auto-resumed: %v", m.Paused)
	}
	if err := m.Resume(9200); err != nil || m.Paused {
		t.Fatalf("explicit resume failed: %v", m.Paused)
	}
}

func TestSetHiddenOutsideFlight(t *testing.T) {
	m := NewMachine()
	if err := m.SetHidden(true, 100); err != nil {
		t.Fatal(err)
	}
	if m.Paused || m.Queue.Kinds()[0] != EventVisibility {
		t.Fatalf("unexpected hidden handling: %+v", m)
	}
}
