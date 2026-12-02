package competition_test

import (
	"testing"

	"foldfly/internal/game"
	"foldfly/internal/game/competition"
)

// TS parity: buildThrowConfig/currentTurn — turn winds override free sliders
// while a match is in progress, everything else passes through.
func TestEffectiveThrow(t *testing.T) {
	base := game.Throw{Angle: 20, Speed: 12, Wind: 1.5, Crosswind: -1}
	if got := competition.EffectiveThrow(base, nil); got != base {
		t.Fatalf("nil match must pass through: %+v", got)
	}
	m := testMatch(t, competition.EventDistance, 2)
	turn := competition.CurrentTurn(m)
	if turn == nil {
		t.Fatal("expected an active turn")
	}
	got := competition.EffectiveThrow(base, &m)
	if got.Angle != base.Angle || got.Speed != base.Speed {
		t.Errorf("angle/speed must pass through: %+v", got)
	}
	if got.Wind != turn.Wind || got.Crosswind != turn.Crosswind {
		t.Errorf("turn winds not applied: got %+v, turn %+v", got, turn)
	}
	// A finished match has no current turn: pass-through again.
	for len(m.Records) < 4 {
		turn := competition.CurrentTurn(m)
		if turn == nil {
			t.Fatal("match stalled before finishing")
		}
		res := competition.RecordThrow(m,
			game.Throw{Angle: 10, Speed: 20, Wind: turn.Wind, Crosswind: turn.Crosswind},
			game.Flight{Distance: 12, Duration: 4, Height: 2, Landed: true})
		if res.Reason != nil {
			t.Fatalf("record failed: %+v", res.Reason)
		}
		m = res.Match
	}
	if got := competition.EffectiveThrow(base, &m); got != base {
		t.Errorf("finished match must pass through: %+v", got)
	}
}

func TestLastRecord(t *testing.T) {
	m := testMatch(t, competition.EventDistance, 1)
	if _, ok := competition.LastRecord(&m); ok {
		t.Fatal("empty records must report none")
	}
	if _, ok := competition.LastRecord(nil); ok {
		t.Fatal("nil match must report none")
	}
	turn := competition.CurrentTurn(m)
	res := competition.RecordThrow(m,
		game.Throw{Angle: 10, Speed: 20, Wind: turn.Wind, Crosswind: turn.Crosswind},
		game.Flight{Distance: 12, Duration: 4, Height: 2, Landed: true})
	if res.Reason != nil {
		t.Fatalf("record failed: %+v", res.Reason)
	}
	last, ok := competition.LastRecord(&res.Match)
	if !ok || last.ThrowID != res.Record.ThrowID {
		t.Fatalf("last record mismatch: %+v %v", last, ok)
	}
}
