// Package competition implements the three-event competition rules with
// version-isolated personal bests. Scores from other model generations are
// archived, never re-computed or mixed into the current ranking.
package competition

import (
	"encoding/json"
	"fmt"

	"foldfly/internal/game"
	"foldfly/internal/game/accuracy"
	"foldfly/internal/game/winds"
)

// Event is one of the three official competition events.
type Event string

const (
	EventDistance Event = "distance"
	EventDuration Event = "duration"
	EventAccuracy Event = "accuracy"
)

// Status is the lifecycle state of a match.
type Status string

const (
	StatusSetup      Status = "setup"
	StatusInProgress Status = "in-progress"
	StatusFinished   Status = "finished"
	StatusAborted    Status = "aborted"
)

// Player is one competition entrant.
type Player struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Plane string `json:"plane"`
}

// ThrowRecord is an immutable official throw. InvalidReason is metadata, not
// a localised string.
type ThrowRecord struct {
	ThrowID       string     `json:"throwId"`
	Round         int        `json:"round"`
	PlayerID      string     `json:"playerId"`
	Plane         string     `json:"plane"`
	Launch        game.Throw `json:"launch"`
	Distance      float64    `json:"distance"`
	Duration      float64    `json:"duration"`
	Height        float64    `json:"height"`
	Landed        bool       `json:"landed"`
	Valid         bool       `json:"valid"`
	InvalidReason *game.Meta `json:"invalidReason,omitempty"`
	Score         *float64   `json:"score"`
	ModelVersion  int        `json:"modelVersion"`
}

// Match is an immutable-by-convention competition state.
type Match struct {
	ID                 string            `json:"id"`
	Event              Event             `json:"event"`
	Paper              string            `json:"paper"`
	Gsm                float64           `json:"gsm"`
	Grade              *string           `json:"grade,omitempty"`
	AccuracyTarget     *float64          `json:"accuracyTarget,omitempty"`
	Seed               uint32            `json:"seed"`
	Rounds             int               `json:"rounds"`
	RoundWinds         []winds.RoundWind `json:"roundWinds"`
	Players            []Player          `json:"players"`
	Status             Status            `json:"status"`
	Locked             bool              `json:"locked"`
	CurrentRound       int               `json:"currentRound"`
	CurrentPlayerIndex int               `json:"currentPlayerIndex"`
	Records            []ThrowRecord     `json:"records"`
	ModelVersion       int               `json:"modelVersion"`
}

// Config is the input to CreateMatch.
type Config struct {
	Event   Event
	Paper   string
	Gsm     float64
	Grade   *string
	Seed    uint32
	Players []Player
	Rounds  int // 0 means the default of 3
}

// CreateMatch validates the config and creates a locked, in-progress match.
func CreateMatch(cfg Config) (Match, *game.Meta) {
	rounds := cfg.Rounds
	if rounds == 0 {
		rounds = 3
	}
	if len(cfg.Players) < 1 || len(cfg.Players) > 4 {
		return Match{}, reason(game.ReasonBadPlayers)
	}
	if cfg.Grade != nil && !game.ValidGrade(*cfg.Grade) {
		return Match{}, reason(game.ReasonBadGrade)
	}
	if rounds < 1 || rounds > 9 {
		return Match{}, reason(game.ReasonBadRounds)
	}
	if !game.ValidPaper(cfg.Paper) || !game.ValidGSM(cfg.Gsm) {
		return Match{}, reason(game.ReasonBadPaper)
	}
	cat, err := game.LoadCatalog()
	if err != nil {
		return Match{}, reason(game.ReasonBadPlane)
	}
	players := make([]Player, 0, len(cfg.Players))
	seen := map[string]bool{}
	for i, p := range cfg.Players {
		id := p.ID
		if id == "" {
			id = fmt.Sprintf("p%d", i+1)
		}
		if seen[id] {
			return Match{}, reason(game.ReasonDuplicateID)
		}
		seen[id] = true
		if _, ok := cat.Plane(p.Plane); !ok {
			return Match{}, reason(game.ReasonBadPlane)
		}
		name := p.Name
		if name == "" {
			name = fmt.Sprintf("选手 %d", i+1)
		}
		players = append(players, Player{ID: id, Name: name, Plane: p.Plane})
	}
	seed := cfg.Seed
	id := fmt.Sprintf("match-%d-%s", seed, cfg.Event)
	match := Match{
		ID: id, Event: cfg.Event, Paper: cfg.Paper, Gsm: cfg.Gsm, Grade: cfg.Grade,
		Seed: seed, Rounds: rounds, RoundWinds: winds.GenerateRoundWinds(seed, rounds),
		Players: players, Status: StatusInProgress, Locked: true,
		CurrentRound: 1, CurrentPlayerIndex: 0, Records: []ThrowRecord{},
		ModelVersion: game.CurrentFlightModelVersion,
	}
	if cfg.Event == EventAccuracy {
		target := accuracy.TargetFromSeed(seed)
		match.AccuracyTarget = &target
	}
	return match, nil
}

// Turn is the active player's locked wind for the current round.
type Turn struct {
	Player      Player
	PlayerIndex int
	Round       int
	Wind        float64
	Crosswind   float64
}

// CurrentTurn returns nil when the match is not in progress.
func CurrentTurn(match Match) *Turn {
	if match.Status != StatusInProgress || match.CurrentPlayerIndex < 0 || match.CurrentPlayerIndex >= len(match.Players) {
		return nil
	}
	head, cross := 0.0, 0.0
	if match.CurrentRound >= 1 && match.CurrentRound <= len(match.RoundWinds) {
		head = match.RoundWinds[match.CurrentRound-1].Head
		cross = match.RoundWinds[match.CurrentRound-1].Cross
	}
	return &Turn{
		Player: match.Players[match.CurrentPlayerIndex], PlayerIndex: match.CurrentPlayerIndex,
		Round: match.CurrentRound, Wind: head, Crosswind: cross,
	}
}

// Eval is the validity/scoring outcome of one throw.
type Eval struct {
	Valid  bool
	Score  *float64
	Reason *game.Meta
}

// EvaluateThrow scores one flight using the injected flight result only.
func EvaluateThrow(event Event, flight game.Flight, accuracyTarget *float64) Eval {
	if !flight.Landed {
		return Eval{Reason: reason(game.ReasonNotLanded)}
	}
	if event == EventDistance {
		if !game.Finite(flight.Distance) || flight.Distance <= 0 {
			return Eval{Reason: reason(game.ReasonNoDistance)}
		}
		s := flight.Distance
		return Eval{Valid: true, Score: &s}
	}
	if event == EventAccuracy {
		if accuracyTarget == nil || !game.Finite(*accuracyTarget) {
			return Eval{Reason: reason(game.ReasonNoTarget)}
		}
		s := accuracy.Miss(flight.Distance, flight.Drift, *accuracyTarget)
		return Eval{Valid: true, Score: &s}
	}
	if !game.Finite(flight.Duration) || flight.Duration <= 0 {
		return Eval{Reason: reason(game.ReasonNoDuration)}
	}
	s := flight.Duration
	return Eval{Valid: true, Score: &s}
}

// IsLowerBetter is true only for accuracy (distance to target line).
func IsLowerBetter(event Event) bool { return event == EventAccuracy }

// RecordResult is the immutable next match plus the committed record.
type RecordResult struct {
	Match  Match
	Record ThrowRecord
	Reason *game.Meta
}

// RecordThrow commits the active player's throw and advances the turn.
func RecordThrow(match Match, launch game.Throw, flight game.Flight) RecordResult {
	turn := CurrentTurn(match)
	if turn == nil {
		return RecordResult{Reason: reason("当前比赛未在进行中，无法记录成绩")}
	}
	if match.ModelVersion != game.CurrentFlightModelVersion {
		return RecordResult{Reason: game.NewMeta(game.ReasonOtherModel, map[string]string{
			"version": game.Int(match.ModelVersion), "current": game.Int(game.CurrentFlightModelVersion),
		})}
	}
	for _, r := range match.Records {
		if r.PlayerID == turn.Player.ID && r.Round == turn.Round {
			return RecordResult{Reason: reason(game.ReasonDuplicate)}
		}
	}
	if launch.Wind != turn.Wind || launch.Crosswind != turn.Crosswind {
		return RecordResult{Reason: reason(game.ReasonWindMismatch)}
	}
	if !game.FiniteFields(launch.Angle, launch.Speed, launch.Wind, launch.Crosswind) ||
		!game.FiniteFields(flight.Distance, flight.Duration, flight.Height) {
		return RecordResult{Reason: reason(game.ReasonWindMismatch)}
	}
	eval := EvaluateThrow(match.Event, flight, match.AccuracyTarget)
	count := 0
	for _, r := range match.Records {
		if r.PlayerID == turn.Player.ID {
			count++
		}
	}
	record := ThrowRecord{
		ThrowID: fmt.Sprintf("%s-r%d-%s-%d", match.ID, turn.Round, turn.Player.ID, count+1),
		Round:   turn.Round, PlayerID: turn.Player.ID, Plane: turn.Player.Plane,
		Launch: launch, Distance: flight.Distance, Duration: flight.Duration, Height: flight.Height,
		Landed: flight.Landed, Valid: eval.Valid, InvalidReason: eval.Reason, Score: eval.Score,
		ModelVersion: game.CurrentFlightModelVersion,
	}
	records := append(append([]ThrowRecord{}, match.Records...), record)
	nextIdx := match.CurrentPlayerIndex + 1
	wrapped := nextIdx >= len(match.Players)
	nextRound := match.CurrentRound
	if wrapped {
		nextRound++
	}
	finished := nextRound > match.Rounds
	next := match
	next.Records = records
	next.RoundWinds = append([]winds.RoundWind{}, match.RoundWinds...)
	next.Players = append([]Player{}, match.Players...)
	if finished {
		next.CurrentPlayerIndex = len(match.Players) - 1
		next.CurrentRound = match.Rounds
		next.Status = StatusFinished
	} else if wrapped {
		next.CurrentPlayerIndex, next.CurrentRound = 0, nextRound
	} else {
		next.CurrentPlayerIndex, next.CurrentRound = nextIdx, nextRound
	}
	return RecordResult{Match: next, Record: record}
}

// AbortMatch ends an in-progress match without discarding its records.
func AbortMatch(match Match) Match {
	if match.Status == StatusFinished {
		return match
	}
	match.Status = StatusAborted
	return match
}

func reason(key string) *game.Meta { return &game.Meta{Key: key} }

// MarshalMatch serialises a match with stable field order.
func MarshalMatch(match Match) ([]byte, error) {
	return json.Marshal(match)
}
