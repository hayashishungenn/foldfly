package competition

import (
	"foldfly/internal/game"
)

// EffectiveThrow resolves the throw the next simulation must use (TS
// buildThrowConfig/currentTurn parity). While a match is in progress the
// competition turn winds override the free-flight sliders; otherwise the
// base configuration passes through untouched. Nil matches pass through.
func EffectiveThrow(base game.Throw, match *Match) game.Throw {
	if match == nil {
		return base
	}
	if turn := CurrentTurn(*match); turn != nil {
		base.Wind, base.Crosswind = turn.Wind, turn.Crosswind
	}
	return base
}

// LastRecord returns the most recently committed throw, if any. The UI shows
// this snapshot (TS C-03 "reviewing" parity) after a record is committed and
// before the next turn starts, so the banner always describes the trajectory
// on screen instead of the already-advanced turn.
func LastRecord(match *Match) (ThrowRecord, bool) {
	if match == nil || len(match.Records) == 0 {
		return ThrowRecord{}, false
	}
	return match.Records[len(match.Records)-1], true
}
