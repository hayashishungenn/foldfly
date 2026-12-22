package app

import (
	"foldfly/internal/game"
	"foldfly/internal/game/accuracy"
	"foldfly/internal/game/competition"
	"foldfly/internal/game/daily"
)

// JudgeInput is the frozen material of one settlement: the throw snapshot,
// the owning session, and the engine-agnostic flight result. The judge
// reads nothing mutable.
type JudgeInput struct {
	Snap    ThrowSnapshot
	Session Session
	Result  game.Flight
	// Event is the settling owner's event (official/career/daily). Free
	// flight may leave it empty; the judge then scores by distance.
	Event competition.Event
	// TargetLine is the accuracy target frozen for this throw (settling
	// owner only). Zero means no accuracy target applies.
	TargetLine float64
	// PrevBest carries the stored best the judge compares against for the
	// ghost decision, already decoded by the controller. Nil = no stored
	// record.
	PrevBest *game.Flight
}

// SettledThrow is the judge's output: validity, the score in the owning
// event's direction, and the write decisions (ghost/PB/best) the write
// coordinator may execute. The judge never writes.
type SettledThrow struct {
	Valid  bool
	Event  competition.Event
	Score  float64
	Miss   float64
	Landed bool
	// Decisions (all false for an unlanded or invalid throw).
	GhostDecision bool
	PBDecision    bool
	BestDecision  bool
	// LowerBetter reports whether Score prefers the lower value (accuracy).
	LowerBetter bool
	// DailyBestKey, when non-empty, is the only key the daily mode may
	// write for this throw.
	DailyBestKey string
}

// Judge settles one throw. Scoring direction stays with
// competition/accuracy/daily semantics (distance/duration higher-better,
// accuracy lower-better); the judge only composes score + write decisions
// into one immutable outcome. Pure: same input, same output, every time.
func Judge(in JudgeInput) SettledThrow {
	s := SettledThrow{
		Landed:      in.Result.Landed,
		Event:       in.Event,
		LowerBetter: in.Event == competition.EventAccuracy,
	}
	if !in.Result.Landed {
		return s
	}
	s.Valid = true
	s.Score = scoreFor(in)
	s.Miss = missFor(in)
	switch in.Session.Mode {
	case ModeOfficial:
		s.PBDecision = true
	case ModeCareer:
		s.BestDecision = true
	case ModeDaily:
		s.BestDecision = true
		if in.Session.DailyDate != "" {
			s.DailyBestKey = daily.BestKey(in.Session.DailyDate)
		}
	case ModeDesignTest:
		// Standalone design tests write nothing; settling inside an
		// official turn is handled by ModeOfficial above because design
		// test composes with the match owner, which SyncSession keeps.
	case ModeFree, ModeSharedReplay:
		s.GhostDecision = improves(in.PrevBest, in.Result)
	}
	return s
}

// scoreFor resolves the numeric score in the owning event's direction.
func scoreFor(in JudgeInput) float64 {
	switch in.Event {
	case competition.EventDuration:
		return in.Result.Duration
	case competition.EventAccuracy:
		return accuracy.Miss(in.Result.Distance, in.Result.Drift, in.TargetLine)
	default: // distance and free flight
		return in.Result.Distance
	}
}

// missFor reports the accuracy miss when an accuracy target applies.
func missFor(in JudgeInput) float64 {
	if in.Event == competition.EventAccuracy {
		return accuracy.Miss(in.Result.Distance, in.Result.Drift, in.TargetLine)
	}
	return 0
}

// improves reports whether candidate beats current on distance (the
// free-flight ghost direction). A non-positive distance never improves; an
// absent record is beaten by any positive landing.
func improves(current *game.Flight, candidate game.Flight) bool {
	if candidate.Distance <= 0 {
		return false
	}
	if current == nil {
		return true
	}
	return candidate.Distance > current.Distance
}

// WritePlan is the mode × key permission table, expressed as data. The
// write coordinator executes a plan only; it never invents policy.
type WritePlan struct {
	// AllowedKeyPrefixes lists key prefixes/globs this mode may write,
	// e.g. the ghost plane key prefix or the daily best key.
	AllowedKeyPrefixes []string
	// DenyAll forbids every write (design test standalone, archive).
	DenyAll bool
}

// PlanFor returns the write permissions for a session mode. The table is
// the single source of truth the storage coordinator enforces; controllers
// ask instead of hard-coding key checks at each call site.
func PlanFor(mode Mode) WritePlan {
	switch mode {
	case ModeOfficial:
		return WritePlan{AllowedKeyPrefixes: []string{"foldfly.competition.pb.v1."}}
	case ModeCareer:
		return WritePlan{AllowedKeyPrefixes: []string{"foldfly-career-v1"}}
	case ModeDaily:
		return WritePlan{AllowedKeyPrefixes: []string{"foldfly-daily-best-"}}
	case ModeFree, ModeSharedReplay:
		return WritePlan{AllowedKeyPrefixes: []string{"foldfly-ghost-v"}}
	default: // design-test standalone, archive
		return WritePlan{DenyAll: true}
	}
}

// Allows reports whether keyPrefix is permitted under this plan.
func (p WritePlan) Allows(keyPrefix string) bool {
	if p.DenyAll {
		return false
	}
	for _, pre := range p.AllowedKeyPrefixes {
		if len(keyPrefix) >= len(pre) && keyPrefix[:len(pre)] == pre {
			return true
		}
	}
	return false
}
