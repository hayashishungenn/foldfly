package app

import (
	"fmt"

	"foldfly/internal/model"
)

// Action is a pure description of an intent to change app state. The
// controller translates DOM events into Actions; the reducer decides the
// next state and the Effects the controller must execute. No clocks, no I/O.
type ActionKind string

const (
	ActionGoto          ActionKind = "goto"
	ActionEnterOfficial ActionKind = "enter-official"
	ActionEnterCareer   ActionKind = "enter-career"
	ActionEnterDaily    ActionKind = "enter-daily"
	ActionEnterShared   ActionKind = "enter-shared"
	ActionDesignTest    ActionKind = "design-test"
	ActionExitToFree    ActionKind = "exit-free"
	ActionStartFlight   ActionKind = "start-flight"
	ActionSettle        ActionKind = "settle"
	ActionPauseToggle   ActionKind = "pause-toggle"
)

// Action carries the payload for one intent. Only the fields relevant to the
// kind are read; unused fields must stay zero (keeps transitions auditable).
type Action struct {
	Kind ActionKind
	To   Stage
	// Mode payloads.
	CompID      string
	ChallengeID string
	DailyDate   string
}

// EffectKind enumerates the side effects the controller executes on behalf
// of the reducer. Effects are descriptions, never executed by the reducer.
type EffectKind string

const (
	EffectStageChanged   EffectKind = "stage-changed"
	EffectSessionChanged EffectKind = "session-changed"
	EffectRunFlight      EffectKind = "run-flight"
	EffectPersistRecord  EffectKind = "persist-record"
	EffectEmitAudio      EffectKind = "emit-audio"
	EffectRender         EffectKind = "render"
	EffectWindSilence    EffectKind = "wind-silence"
	EffectScheduleTick   EffectKind = "schedule-tick"
	EffectSetNotice      EffectKind = "set-notice"
	EffectSetHash        EffectKind = "set-hash"
	EffectThrowSettled   EffectKind = "throw-settled"
	EffectIllegalStage   EffectKind = "illegal-stage"
)

// Effect is one declarative side effect. SessionID/ThrowID carry the tokens
// the controller must present when the effect's async completion returns;
// stale completions are dropped (see ThrowSnapshot.Matches).
type Effect struct {
	Kind      EffectKind
	Stage     Stage
	Mode      Mode
	SessionID uint64
	ThrowID   uint64
	Text      string
}

// State is the pure app state the reducer owns: stage machine plus session
// ownership plus tokens. Playback clock state stays in Machine (timing is an
// effect input owned by the controller), Session ownership lives here.
type State struct {
	Machine  *Machine
	Session  Session
	Tokens   *TokenSource
	Throw    ThrowSnapshot
	HasThrow bool
}

// NewState builds the initial pure state at the paper stage in free flight.
func NewState() State {
	return State{
		Machine: NewMachine(),
		Session: NewSession(),
		Tokens:  NewTokenSource(),
	}
}

// Reduce applies one action and returns the effects the controller must run.
// Illegal stage jumps produce a single EffectIllegalStage and leave the
// state untouched (the controller surfaces the existing
// __foldflyIllegalStage marker from it).
func Reduce(s State, a Action) (State, []Effect) {
	switch a.Kind {
	case ActionGoto:
		return gotoStage(s, a.To)
	case ActionEnterOfficial:
		next := s
		next.Session = s.Session.EnterOfficial(a.CompID)
		next.Tokens = cloneTokens(s.Tokens)
		next.Tokens.NextSession()
		return next, []Effect{{Kind: EffectSessionChanged, Mode: ModeOfficial, SessionID: next.Tokens.SessionID()}}
	case ActionEnterCareer:
		next := s
		next.Session = s.Session.EnterCareer(a.ChallengeID)
		next.Tokens = cloneTokens(s.Tokens)
		next.Tokens.NextSession()
		return next, []Effect{{Kind: EffectSessionChanged, Mode: ModeCareer, SessionID: next.Tokens.SessionID()}}
	case ActionEnterDaily:
		next := s
		next.Session = s.Session.EnterDaily(a.DailyDate)
		next.Tokens = cloneTokens(s.Tokens)
		next.Tokens.NextSession()
		return next, []Effect{{Kind: EffectSessionChanged, Mode: ModeDaily, SessionID: next.Tokens.SessionID()}}
	case ActionEnterShared:
		next := s
		next.Session = s.Session.EnterSharedReplay()
		next.Tokens = cloneTokens(s.Tokens)
		next.Tokens.NextSession()
		return next, []Effect{{Kind: EffectSessionChanged, Mode: ModeSharedReplay, SessionID: next.Tokens.SessionID()}}
	case ActionDesignTest:
		next := s
		next.Session = s.Session.EnterDesignTest()
		return next, []Effect{{Kind: EffectSessionChanged, Mode: next.Session.Mode, SessionID: s.Tokens.SessionID()}}
	case ActionExitToFree:
		next := s
		next.Session = s.Session.ExitToFree()
		next.HasThrow = false
		next.Throw = ThrowSnapshot{}
		next.Tokens = cloneTokens(s.Tokens)
		next.Tokens.NextSession()
		return next, []Effect{{Kind: EffectSessionChanged, Mode: ModeFree, SessionID: next.Tokens.SessionID()}}
	case ActionStartFlight:
		return startFlight(s)
	case ActionSettle:
		return gotoStage(s, StageSettlement)
	case ActionPauseToggle:
		return s, []Effect{{Kind: EffectRender}}
	default:
		return s, []Effect{{Kind: EffectSetNotice, Text: fmt.Sprintf("unknown action: %s", a.Kind)}}
	}
}

func cloneTokens(t *TokenSource) *TokenSource {
	if t == nil {
		return NewTokenSource()
	}
	cp := *t
	return &cp
}

func gotoStage(s State, to Stage) (State, []Effect) {
	m := cloneMachine(s.Machine)
	if err := m.Goto(to); err != nil {
		return s, []Effect{{Kind: EffectIllegalStage, Stage: to, Text: err.Error()}}
	}
	next := s
	next.Machine = m
	effects := []Effect{
		{Kind: EffectStageChanged, Stage: to, Mode: s.Session.Mode, SessionID: s.Tokens.SessionID()},
		{Kind: EffectWindSilence, SessionID: s.Tokens.SessionID()},
		{Kind: EffectRender, SessionID: s.Tokens.SessionID()},
	}
	// Leaving the flight stage discards an unsettled throw (controller parity:
	// abandonFlight on flight exit), except settlement which consumes it.
	if to != StageFlight && to != StageSettlement && s.HasThrow {
		next.HasThrow = false
		next.Throw = ThrowSnapshot{}
	}
	return next, effects
}

func startFlight(s State) (State, []Effect) {
	m := cloneMachine(s.Machine)
	// Playback start needs a wall-clock reading owned by the controller; the
	// reducer only validates the transition here by probing legality.
	if !IsLegal(m.Stage, StageFlight) {
		return s, []Effect{{Kind: EffectIllegalStage, Stage: StageFlight, Text: "illegal flight entry"}}
	}
	next := s
	next.Machine = m
	next.HasThrow = false
	next.Throw = ThrowSnapshot{}
	next.Tokens = cloneTokens(s.Tokens)
	throwID := next.Tokens.NextThrow()
	effects := []Effect{
		{Kind: EffectStageChanged, Stage: StageFlight, Mode: s.Session.Mode, SessionID: next.Tokens.SessionID(), ThrowID: throwID},
		{Kind: EffectRunFlight, SessionID: next.Tokens.SessionID(), ThrowID: throwID},
		{Kind: EffectScheduleTick, SessionID: next.Tokens.SessionID(), ThrowID: throwID},
	}
	return next, effects
}

func cloneMachine(m *Machine) *Machine {
	if m == nil {
		return NewMachine()
	}
	cp := *m
	cp.Playback = clonePlayback(m.Playback)
	cp.Queue = cloneQueue(m.Queue)
	return &cp
}

func clonePlayback(p *Playback) *Playback {
	if p == nil {
		return nil
	}
	cp := *p
	return &cp
}

func cloneQueue(q *Queue) *Queue {
	if q == nil {
		return nil
	}
	cp := *q
	cp.events = append([]Event(nil), q.events...)
	return &cp
}

// FreezeThrow records the resolved launch into the state as the immutable
// snapshot settlement will read. It returns the snapshot and its tokens for
// async staleness checks. Callers build flight.Request from this snapshot
// only. The receiver is a value copy: the caller stores the returned state
// (with HasThrow set) as the authoritative one.
func FreezeThrow(s State, launch model.Throw, planeID string, trimApplied bool) (State, ThrowSnapshot) {
	next := s
	next.Tokens = cloneTokens(s.Tokens)
	snap := ThrowSnapshot{
		SessionID:   next.Tokens.SessionID(),
		ThrowID:     next.Tokens.NextThrow(),
		Mode:        s.Session.Mode,
		Launch:      launch,
		TrimApplied: trimApplied,
		PlaneID:     planeID,
	}
	next.Throw = snap
	next.HasThrow = true
	return next, snap
}
