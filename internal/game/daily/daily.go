// Package daily derives the deterministic daily challenge from the UTC
// date plus the rules version (taskbook E04). It is pure logic: no clock
// reads, no storage, no network. The same UTC date always yields the same
// seed, winds, target and event; local scores are never a global board.
package daily

import (
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"strconv"
	"strings"
	"time"

	"foldfly/internal/game/winds"
)

// RulesVersion stamps the daily rules; bumping it changes every day's
// conditions so stale shares never collide with a new ruleset.
const RulesVersion = 1

// ErrNotLanded marks a flight that did not touch down; it is not a score.
var ErrNotLanded = errors.New("daily flight did not land")

// Challenge is one day's frozen conditions.
type Challenge struct {
	Date         string          `json:"date"` // UTC YYYY-MM-DD
	Seed         uint32          `json:"seed"`
	RulesVersion int             `json:"rulesVersion"`
	Event        string          `json:"event"` // distance|duration|accuracy
	Wind         winds.RoundWind `json:"wind"`
	TargetLine   float64         `json:"targetLine,omitempty"` // accuracy only
}

// SeedFor derives the daily seed from the UTC date string and the rules
// version (FNV-1a 32 over "foldfly-daily/v<rules>/<date>").
func SeedFor(date string, rules int) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte("foldfly-daily/v"))
	_, _ = h.Write([]byte(itoa(rules)))
	_, _ = h.Write([]byte("/"))
	_, _ = h.Write([]byte(date))
	return h.Sum32()
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [12]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

var dailyEvents = []string{"distance", "duration", "accuracy"}

// ForDate builds the frozen challenge for a UTC date (YYYY-MM-DD).
// Event rotates by day-of-year; winds come from the seeded generator so
// the yard can show identical conditions to every local player that day.
func ForDate(date string) Challenge {
	seed := SeedFor(date, RulesVersion)
	rounds := winds.GenerateRoundWinds(seed, 1)
	dayNum := dayOfYear(date)
	event := dailyEvents[dayNum%len(dailyEvents)]
	ch := Challenge{
		Date:         date,
		Seed:         seed,
		RulesVersion: RulesVersion,
		Event:        event,
	}
	if len(rounds) > 0 {
		ch.Wind = rounds[0]
	}
	if event == "accuracy" {
		ch.TargetLine = 8 + float64(seed%17)
	}
	return ch
}

// TodayUTC returns the challenge for the current UTC date.
func TodayUTC() Challenge {
	return ForDate(time.Now().UTC().Format("2006-01-02"))
}

func dayOfYear(date string) int {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return 0
	}
	return t.YearDay()
}

// BestKey is the storage key for a daily best, anchored to the challenge's
// frozen UTC date. Historical values are never migrated or re-keyed.
func BestKey(date string) string {
	return "foldfly-daily-best-" + date
}

// Unit returns the scoring unit for a daily event: seconds for duration,
// metres for distance and accuracy.
func Unit(event string) string {
	if event == "duration" {
		return "s"
	}
	return "m"
}

// ScoreFor scores one daily flight against the frozen challenge. Distance
// and duration score higher-is-better; accuracy scores the absolute miss
// from the target line, lower-is-better, with the same x2<=0 guard as the
// career accuracy helper. Non-finite values and non-landed flights are not
// scores and return an error.
func ScoreFor(ch Challenge, landed bool, distance, duration, drift float64) (float64, error) {
	if !landed {
		return 0, ErrNotLanded
	}
	if !finite(distance) || !finite(duration) || !finite(drift) {
		return 0, fmt.Errorf("daily score must be finite")
	}
	switch ch.Event {
	case "distance":
		if distance < 0 {
			return 0, fmt.Errorf("daily distance must not be negative")
		}
		return distance, nil
	case "duration":
		if duration < 0 {
			return 0, fmt.Errorf("daily duration must not be negative")
		}
		return duration, nil
	case "accuracy":
		if !finite(ch.TargetLine) || ch.TargetLine <= 0 {
			return 0, fmt.Errorf("daily accuracy needs a positive target line")
		}
		x2 := distance*distance - drift*drift
		x := 0.0
		if x2 > 0 {
			x = math.Sqrt(x2)
		}
		return math.Abs(x - ch.TargetLine), nil
	default:
		return 0, fmt.Errorf("unknown daily event %q", ch.Event)
	}
}

// IsLowerBetter reports the scoring direction of a daily event, matching
// competition.IsLowerBetter: only accuracy prefers the lower miss.
func IsLowerBetter(event string) bool {
	return event == "accuracy"
}

// IsBetter reports whether candidate beats current for event. Callers pass
// values already quantized to the stored precision when comparing records.
func IsBetter(event string, candidate, current float64) bool {
	if IsLowerBetter(event) {
		return candidate < current
	}
	return candidate > current
}

// ParseStored decodes a stored four-decimal best. A blank value is missing
// (present=false, no error); a valid zero ("0.0000" or "-0.0000", normalized
// to +0) is present; malformed, non-finite or negative historical text
// returns an error and is never treated as a comparable record, so the next
// valid result replaces it.
func ParseStored(raw string) (value float64, present bool, err error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return 0, false, nil
	}
	v, err := strconv.ParseFloat(text, 64)
	if err != nil || !finite(v) {
		return 0, false, fmt.Errorf("invalid stored daily best %q", raw)
	}
	if v < 0 {
		return 0, false, fmt.Errorf("negative stored daily best %q", raw)
	}
	if v == 0 {
		v = 0
	}
	return v, true, nil
}

// DecideBest compares a candidate against the previously stored raw value
// at the same four-decimal precision used for storage. A missing or
// unparseable record is replaced; a tie or a worse candidate never
// overwrites. It returns the formatted value to store (only when update is
// true) and the effective retained best value.
func DecideBest(raw, event string, candidate float64) (stored string, best float64, update bool, err error) {
	if !finite(candidate) {
		return "", 0, false, fmt.Errorf("daily score must be finite")
	}
	if candidate < 0 {
		return "", 0, false, fmt.Errorf("daily score must not be negative")
	}
	if candidate == 0 {
		candidate = 0
	}
	stored = fmt.Sprintf("%.4f", candidate)
	rounded, perr := strconv.ParseFloat(stored, 64)
	if perr != nil || !finite(rounded) {
		return "", 0, false, fmt.Errorf("daily score cannot be stored")
	}
	previous, present, parseErr := ParseStored(raw)
	if parseErr != nil || !present {
		return stored, rounded, true, nil
	}
	if IsBetter(event, rounded, previous) {
		return stored, rounded, true, nil
	}
	return "", previous, false, nil
}

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}
