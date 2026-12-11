package app

import (
	"fmt"
	"sort"
)

// Queue events are typed and deterministic; no maps or wall-clock reads here.
type EventKind string

const (
	EventStage      EventKind = "stage"
	EventWind       EventKind = "wind"
	EventPause      EventKind = "pause"
	EventResume     EventKind = "resume"
	EventFrame      EventKind = "frame"
	EventRender     EventKind = "render"
	EventVisibility EventKind = "visibility"
	EventFold       EventKind = "fold"
	EventLand       EventKind = "land"
)

type Event struct {
	Seq   uint64    `json:"seq"`
	Kind  EventKind `json:"kind"`
	Stage Stage     `json:"stage,omitempty"`
	Gain  float64   `json:"gain,omitempty"`
	Value float64   `json:"value,omitempty"`
	Text  string    `json:"text,omitempty"`
}

type Queue struct {
	events []Event
	next   uint64
}

func NewQueue() *Queue { return &Queue{} }

// Push appends an event and stamps a monotonically increasing sequence.
func (q *Queue) Push(kind EventKind) Event {
	e := Event{Seq: q.next, Kind: kind}
	q.next++
	q.events = append(q.events, e)
	return e
}

func (q *Queue) PushEvent(e Event) Event {
	e.Seq = q.next
	q.next++
	q.events = append(q.events, e)
	return e
}

func (q *Queue) Pop() (Event, bool) {
	if len(q.events) == 0 {
		return Event{}, false
	}
	e := q.events[0]
	q.events[0] = Event{}
	q.events = q.events[1:]
	return e, true
}

func (q *Queue) Drain() []Event {
	out := append([]Event(nil), q.events...)
	q.events = nil
	return out
}

func (q *Queue) Len() int { return len(q.events) }

func (q *Queue) Clear() { q.events = nil }

// Kinds returns the queued kinds in order; useful for a thin wasm bridge.
func (q *Queue) Kinds() []EventKind {
	out := make([]EventKind, 0, len(q.events))
	for _, e := range q.events {
		out = append(out, e.Kind)
	}
	return out
}

// Stage is the TS baseline stage set. Workshop aliases paper and result
// aliases settlement for callers using the migration vocabulary.
type Stage string

const (
	StagePaper      Stage = "paper"
	StageFold       Stage = "fold"
	StageDesign     Stage = "design"
	StageCareer     Stage = "career"
	StageFlight     Stage = "flight"
	StageSettlement Stage = "settlement"
	// Controller-only stages carried by the wasm shell (ui.go stage set):
	// ready (aim), comp-setup, standings, archive. They share the flight
	// session graph so the controller can validate every c.stage write
	// against the same table instead of scattering unchecked assignments.
	StageReady     Stage = "ready"
	StageCompSetup Stage = "comp-setup"
	StageStandings Stage = "standings"
	StageArchive   Stage = "archive"

	StageWorkshop = StagePaper
	StageResult   = StageSettlement
)

type Transition struct{ From, To Stage }

var legalTransitions = []Transition{
	{StagePaper, StagePaper}, {StagePaper, StageFold}, {StagePaper, StageDesign},
	{StagePaper, StageCareer}, {StagePaper, StageFlight}, {StagePaper, StageReady},
	{StagePaper, StageCompSetup}, {StagePaper, StageArchive},
	{StageFold, StageFold}, {StageFold, StagePaper}, {StageFold, StageFlight},
	{StageFold, StageReady}, {StageFold, StageDesign},
	{StageDesign, StageDesign}, {StageDesign, StagePaper}, {StageDesign, StageFold}, {StageDesign, StageFlight},
	{StageDesign, StageReady}, {StageDesign, StageCompSetup}, {StageDesign, StageCareer},
	{StageCareer, StageCareer}, {StageCareer, StagePaper}, {StageCareer, StageDesign},
	{StageCareer, StageFlight}, {StageCareer, StageSettlement},
	{StageFlight, StageFlight}, {StageFlight, StagePaper}, {StageFlight, StageDesign},
	{StageFlight, StageCareer}, {StageFlight, StageSettlement},
	{StageFlight, StageReady}, {StageFlight, StageCompSetup}, {StageFlight, StageStandings},
	{StageReady, StageReady}, {StageReady, StageFlight}, {StageReady, StagePaper},
	{StageReady, StageDesign}, {StageReady, StageCompSetup}, {StageReady, StageCareer},
	{StageReady, StageArchive},
	{StageCompSetup, StageCompSetup}, {StageCompSetup, StageFlight}, {StageCompSetup, StagePaper},
	{StageCompSetup, StageDesign}, {StageCompSetup, StageCareer}, {StageCompSetup, StageReady},
	{StageStandings, StageStandings}, {StageStandings, StageCompSetup}, {StageStandings, StagePaper},
	{StageStandings, StageDesign}, {StageStandings, StageFlight}, {StageStandings, StageReady},
	{StageArchive, StageArchive}, {StageArchive, StagePaper}, {StageArchive, StageCareer},
	{StageArchive, StageDesign}, {StageArchive, StageReady},
	{StageSettlement, StageSettlement}, {StageSettlement, StagePaper},
	{StageSettlement, StageDesign}, {StageSettlement, StageCareer},
	{StageSettlement, StageFlight}, {StageSettlement, StageReady}, {StageSettlement, StageCompSetup},
}

// LegalTransitions returns a sorted copy, so tests and bridges see a stable
// transition table. G11 keeps the TS stage graph: the result stage retains the
// flight session; direct fold -> result jumps are illegal.
func LegalTransitions() []Transition {
	out := append([]Transition(nil), legalTransitions...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].From != out[j].From {
			return out[i].From < out[j].From
		}
		return out[i].To < out[j].To
	})
	return out
}

func IsLegal(from, to Stage) bool {
	for _, t := range legalTransitions {
		if t.From == from && t.To == to {
			return true
		}
	}
	return false
}

var ErrIllegalTransition = fmt.Errorf("illegal stage transition")
var ErrWrongStage = fmt.Errorf("operation requires the flight stage")

// Machine is the pure Stage state machine plus its event queue.
type Machine struct {
	Stage         Stage
	SessionActive bool
	Paused        bool
	Playback      *Playback
	Queue         *Queue
}

func NewMachine() *Machine {
	return &Machine{
		Stage:    StagePaper,
		Playback: NewPlayback(DefaultFlyRate),
		Queue:    NewQueue(),
	}
}

// Goto mirrors gotoStage(): clear session flags and transient interaction
// state on every entry except the result stage, then emit render and wind-0.
func (m *Machine) Goto(next Stage) error {
	if !IsLegal(m.Stage, next) {
		return fmt.Errorf("%w: %s -> %s", ErrIllegalTransition, m.Stage, next)
	}
	if next != StageSettlement {
		m.SessionActive = false
	}
	m.Paused = false
	m.Playback.Reset(false)
	m.Stage = next
	m.Queue.PushEvent(Event{Kind: EventStage, Stage: next})
	m.Queue.PushEvent(Event{Kind: EventWind, Gain: 0})
	m.Queue.Push(EventRender)
	return nil
}

// StartFlight enters flight and starts the playback clock at nowMs.
func (m *Machine) StartFlight(nowMs float64) error {
	if err := m.Goto(StageFlight); err != nil {
		return err
	}
	m.SessionActive = true
	m.Playback.Start(nowMs)
	m.Queue.PushEvent(Event{Kind: EventFrame, Value: 0})
	return nil
}

func (m *Machine) Settle() error { return m.Goto(StageSettlement) }

func (m *Machine) Pause(nowMs float64) error {
	if m.Stage != StageFlight {
		return ErrWrongStage
	}
	if m.Paused {
		return nil
	}
	m.Playback.Pause(nowMs)
	m.Paused = true
	m.Queue.PushEvent(Event{Kind: EventPause, Value: m.Playback.Elapsed(nowMs)})
	m.Queue.PushEvent(Event{Kind: EventWind, Gain: 0})
	return nil
}

func (m *Machine) Resume(nowMs float64) error {
	if m.Stage != StageFlight {
		return ErrWrongStage
	}
	if !m.Paused {
		return nil
	}
	m.Playback.Resume(nowMs)
	m.Paused = false
	m.Queue.PushEvent(Event{Kind: EventResume, Value: m.Playback.Elapsed(nowMs)})
	return nil
}

// SetHidden implements the visibilitychange pause: only an active, unpaused
// flight is auto-paused, and only that auto-pause is auto-resumed.
func (m *Machine) SetHidden(hidden bool, nowMs float64) error {
	if hidden {
		m.Queue.PushEvent(Event{Kind: EventVisibility, Text: "hidden"})
	} else {
		m.Queue.PushEvent(Event{Kind: EventVisibility, Text: "visible"})
	}
	if m.Stage != StageFlight {
		return nil
	}
	changed := m.Playback.SetHidden(hidden, nowMs)
	if !changed {
		return nil
	}
	m.Paused = m.Playback.Paused
	if hidden {
		m.Queue.PushEvent(Event{Kind: EventPause, Value: m.Playback.Elapsed(nowMs)})
		m.Queue.PushEvent(Event{Kind: EventWind, Gain: 0})
	} else {
		m.Queue.PushEvent(Event{Kind: EventResume, Value: m.Playback.Elapsed(nowMs)})
	}
	return nil
}

// SetFlyRate accepts the e2e fly-rate override (1..50) or slow motion.
func (m *Machine) SetFlyRate(rate float64, nowMs float64) error {
	return m.Playback.SetRate(rate, nowMs)
}
