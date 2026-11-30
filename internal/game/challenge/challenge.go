// Package challenge holds the historical milestone / world-record data used by
// UI, achievements and career. These numbers are historical records, not
// aerodynamic calibration targets (which live in the aero package).
package challenge

import (
	"strconv"
	"strings"

	"foldfly/internal/game"
)

// Mode is a free-challenge event.
type Mode string

const (
	ModeDistance Mode = "distance"
	ModeDuration Mode = "duration"
)

// RecordKey names one historical datum.
type RecordKey string

const (
	DistanceCurrent          RecordKey = "distanceCurrent"
	DistanceMach5Milestone   RecordKey = "distanceMach5Milestone"
	DistanceSuzanneMilestone RecordKey = "distanceSuzanneMilestone"
	DurationCurrent          RecordKey = "durationCurrent"
	DurationZeroFighter      RecordKey = "durationZeroFighter"
	DurationSkyKing          RecordKey = "durationSkyKing"
)

// Record is one immutable historical datum. HolderKey is a zh source string
// usable with i18n.TWith as a fallback.
type Record struct {
	Value     float64
	Date      string
	Holder    string
	HolderKey string
	Meta      *game.Meta
}

func record(value float64, date, holder string) Record {
	return Record{
		Value: value, Date: date, Holder: holder, HolderKey: holder,
		Meta: game.NewMeta(holder, nil),
	}
}

// WorldRecords mirrors src/game/challenge.ts exactly; targets are not fitted.
var WorldRecords = map[RecordKey]Record{
	DistanceCurrent:          record(98.43, "2025-12-28", "刘立文及团队"),
	DistanceMach5Milestone:   record(88.31, "2022-12", "Boeing Mach 5 团队"),
	DistanceSuzanneMilestone: record(69.14, "2012-02", "John Collins / Joe Ayoob"),
	DurationCurrent:          record(31.2, "2026-02", "Rao Chongyi 等团队"),
	DurationZeroFighter:      record(29.2, "2010-12", "户田拓夫（Zero Fighter）"),
	DurationSkyKing:          record(27.9, "2009-04", "户田拓夫（Sky King）"),
}

// RecordKeys is the locked iteration order.
var RecordKeys = []RecordKey{
	DistanceCurrent, DistanceMach5Milestone, DistanceSuzanneMilestone,
	DurationCurrent, DurationZeroFighter, DurationSkyKing,
}

// ChallengeMilestone maps an event to its historical milestone reference.
var ChallengeMilestone = map[Mode]RecordKey{
	ModeDistance: DistanceMach5Milestone,
	ModeDuration: DurationZeroFighter,
}

// ChallengeWorldRecord maps an event to the current world record.
var ChallengeWorldRecord = map[Mode]RecordKey{
	ModeDistance: DistanceCurrent,
	ModeDuration: DurationCurrent,
}

// FormatRecord drops meaningless trailing zeros: 88.31 / 29.2 / 98.43 / 31.2.
func FormatRecord(v float64) string {
	s := strconv.FormatFloat(v, 'f', 2, 64)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}

// Labels returns display strings for an event's milestone and world record.
func Labels(mode Mode) (milestone, worldRecord float64, milestoneLabel, worldRecordLabel string) {
	milestone = WorldRecords[ChallengeMilestone[mode]].Value
	worldRecord = WorldRecords[ChallengeWorldRecord[mode]].Value
	return milestone, worldRecord, FormatRecord(milestone), FormatRecord(worldRecord)
}

// Result compares a flight with the historical reference lines.
type Result struct {
	Target            float64
	WorldRecord       float64
	Value             float64
	Beaten            bool
	WorldRecordBeaten bool
	Unit              string
}

// ChallengeResult reports whether a score beats the milestone / world record.
func ChallengeResult(mode Mode, distance, duration float64) Result {
	target := WorldRecords[ChallengeMilestone[mode]].Value
	worldRecord := WorldRecords[ChallengeWorldRecord[mode]].Value
	value := distance
	unit := "m"
	if mode == ModeDuration {
		value = duration
		unit = "s"
	}
	return Result{
		Target: target, WorldRecord: worldRecord, Value: value,
		Beaten: value >= target, WorldRecordBeaten: value >= worldRecord, Unit: unit,
	}
}
