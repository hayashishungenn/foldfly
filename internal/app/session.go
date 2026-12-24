package app

import (
	"fmt"

	"foldfly/internal/model"
)

// Mode is the single ownership of the current flight session. Exactly one
// mode owns the session at a time; entering a mode discards the previous
// mode's frozen conditions instead of layering flags (comp/daily/design).
type Mode string

const (
	ModeFree         Mode = "free"
	ModeOfficial     Mode = "official"
	ModeCareer       Mode = "career"
	ModeDaily        Mode = "daily"
	ModeDesignTest   Mode = "design-test"
	ModeSharedReplay Mode = "shared-replay"
	ModeArchive      Mode = "archive"
)

// Session owns the frozen conditions of the active mode. It is a pure value:
// no DOM, storage, clock or rendering. The zero Session is ModeFree with no
// owners; callers must not read fields of non-owning modes.
type Session struct {
	Mode Mode

	// Official competition ownership (ModeOfficial only).
	CompID string

	// Career challenge ownership (ModeCareer only).
	ChallengeID string

	// Design test-flight ownership (ModeDesignTest only). A design test fly
	// may still settle inside an official/career turn (TS parity), so the
	// design flag composes with the match/challenge owners above instead of
	// replacing them: DesignTestFlight marks that the current throw is a
	// test fly, while CompID/ChallengeID keep the settling owner.
	DesignTestFlight bool

	// Daily challenge ownership (ModeDaily only).
	DailyDate string

	// Shared replay ownership (ModeSharedReplay only).
	Shared bool
}

// NewSession returns the free-flight session.
func NewSession() Session { return Session{Mode: ModeFree} }

// Owns reports whether the session governs the given mode.
func (s Session) Owns(m Mode) bool { return s.Mode == m }

// EnterOfficial switches ownership to an official match. Any previous mode's
// frozen conditions are discarded.
func (s Session) EnterOfficial(compID string) Session {
	return Session{Mode: ModeOfficial, CompID: compID}
}

// EnterCareer switches ownership to a career challenge.
func (s Session) EnterCareer(challengeID string) Session {
	return Session{Mode: ModeCareer, ChallengeID: challengeID}
}

// EnterDaily switches ownership to the daily challenge for date (UTC YYYY-MM-DD).
func (s Session) EnterDaily(date string) Session {
	return Session{Mode: ModeDaily, DailyDate: date}
}

// EnterSharedReplay switches ownership to an opened share link replay.
func (s Session) EnterSharedReplay() Session {
	return Session{Mode: ModeSharedReplay, Shared: true}
}

// EnterDesignTest marks the current throw as a freestyle design test fly,
// keeping the settling owner (official/career) intact. Entering a design
// test from free flight yields ModeDesignTest with no settling owner.
func (s Session) EnterDesignTest() Session {
	out := s
	out.DesignTestFlight = true
	if out.Mode == ModeFree {
		out.Mode = ModeDesignTest
	}
	return out
}

// ExitToFree clears all ownership back to free flight.
func (s Session) ExitToFree() Session { return Session{Mode: ModeFree} }

// Validate reports inconsistent ownership combinations. A session with a
// settling owner (official/career) and DesignTestFlight set is legal; a
// daily/design/shared session must not carry a match or challenge owner.
func (s Session) Validate() error {
	switch s.Mode {
	case ModeOfficial:
		if s.CompID == "" {
			return fmt.Errorf("official session without comp id")
		}
		if s.ChallengeID != "" || s.DailyDate != "" || s.Shared {
			return fmt.Errorf("official session carries foreign owners")
		}
	case ModeCareer:
		if s.ChallengeID == "" {
			return fmt.Errorf("career session without challenge id")
		}
		if s.CompID != "" || s.DailyDate != "" || s.Shared {
			return fmt.Errorf("career session carries foreign owners")
		}
	case ModeDaily:
		if s.DailyDate == "" {
			return fmt.Errorf("daily session without date")
		}
		if s.CompID != "" || s.ChallengeID != "" || s.Shared {
			return fmt.Errorf("daily session carries foreign owners")
		}
	case ModeDesignTest:
		if s.CompID != "" || s.ChallengeID != "" || s.DailyDate != "" || s.Shared {
			return fmt.Errorf("design-test session carries foreign owners")
		}
		if !s.DesignTestFlight {
			return fmt.Errorf("design-test session without test-flight mark")
		}
	case ModeSharedReplay:
		if !s.Shared {
			return fmt.Errorf("shared-replay session without shared mark")
		}
		if s.CompID != "" || s.ChallengeID != "" || s.DailyDate != "" {
			return fmt.Errorf("shared-replay session carries foreign owners")
		}
	case ModeFree, ModeArchive:
		if s.CompID != "" || s.ChallengeID != "" || s.DailyDate != "" || s.Shared || s.DesignTestFlight {
			return fmt.Errorf("%s session carries owners", s.Mode)
		}
	default:
		return fmt.Errorf("unknown session mode: %q", s.Mode)
	}
	return nil
}

// ThrowSnapshot is the immutable record of one throw's resolved launch and
// owning session, frozen before the flight is simulated. Settlement reads
// only this snapshot, never mutable UI state.
type ThrowSnapshot struct {
	SessionID uint64
	ThrowID   uint64
	Mode      Mode
	Launch    model.Throw
	// TrimApplied reports whether a free-flight trim was folded into the
	// simulation (official/career fly the base aero).
	TrimApplied bool
	// FrozenByMode carries the mode-frozen launch overrides at throw time:
	// EffectiveWind/EffectiveCrosswind already include competition/daily
	// anchoring, so Launch is the single source for settlement.
	PlaneID string
}

// Matches reports whether the snapshot belongs to the given session/throw
// tokens. Stale async callbacks (RAF, timers, storage) carry old tokens and
// must be discarded when this returns false.
func (t ThrowSnapshot) Matches(sessionID, throwID uint64) bool {
	return t.SessionID == sessionID && t.ThrowID == throwID
}

// TokenSource mints monotonically increasing session and throw tokens.
// Zero is never issued (tokens start at 1), so a zero snapshot never matches.
type TokenSource struct {
	session uint64
	throw   uint64
}

// NewTokenSource starts at session 1 / throw 0 (first throw is token 1).
func NewTokenSource() *TokenSource { return &TokenSource{session: 1} }

// NextSession invalidates all outstanding throw tokens.
func (t *TokenSource) NextSession() uint64 {
	t.session++
	t.throw = 0
	return t.session
}

// NextThrow mints the next throw token within the current session.
func (t *TokenSource) NextThrow() uint64 {
	t.throw++
	return t.throw
}

// CurrentThrow is the latest throw token in the current session (0 if none).
func (t *TokenSource) CurrentThrow() uint64 { return t.throw }

// SessionID is the current session token.
func (t *TokenSource) SessionID() uint64 { return t.session }

// Clone returns an independent copy of the token source. It is used by
// transactional controllers that roll back state (including tokens) when a
// persistent action fails.
func (t *TokenSource) Clone() *TokenSource {
	if t == nil {
		return nil
	}
	cp := *t
	return &cp
}
