// Package daily derives the deterministic daily challenge from the UTC
// date plus the rules version (taskbook E04). It is pure logic: no clock
// reads, no storage, no network. The same UTC date always yields the same
// seed, winds, target and event; local scores are never a global board.
package daily

import (
	"hash/fnv"
	"time"

	"foldfly/internal/game/winds"
)

// RulesVersion stamps the daily rules; bumping it changes every day's
// conditions so stale shares never collide with a new ruleset.
const RulesVersion = 1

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
