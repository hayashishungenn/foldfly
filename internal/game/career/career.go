// Package career implements the 10-level single-player chain. Seeds are fixed
// data, so wind/gust fields are reproducible; a foreign save version is read
// as an archived snapshot with an incomparable notice, never silently migrated.
package career

import (
	"encoding/json"

	"foldfly/internal/game"
	"foldfly/internal/game/challenge"
	"foldfly/internal/game/competition"
)

const (
	SaveVersion = 1
	StorageKey  = "foldfly-career-v1"
)

// Challenge is one locked training level.
type Challenge struct {
	ID          string
	Title       string
	Description string
	Plane       string
	Paper       string
	Gsm         int
	Grade       *string
	Angle       *float64
	Speed       *float64
	Wind        float64
	Crosswind   float64
	Seed        uint32
	Event       competition.Event
	Target      float64
	Milestone   *challenge.RecordKey
	TargetLine  *float64
}

func ptr(v float64) *float64                               { return &v }
func grade(v string) *string                               { return &v }
func milestone(v challenge.RecordKey) *challenge.RecordKey { return &v }

// CareerChallenges is ordered by unlock order and mirrors career.ts exactly.
var CareerChallenges = []Challenge{
	{ID: "dart-basics", Title: "第一架 · 童年回忆", Description: "用经典尖头机水平掷出 10 m 以上。", Plane: "dart", Paper: "a4", Gsm: 80, Angle: ptr(0), Speed: ptr(20), Wind: 0, Crosswind: 0, Seed: 1, Event: competition.EventDistance, Target: 10},
	{ID: "dart-crosswind", Title: "逆风飞行", Description: "尖头机在 3 m/s 逆风中飞越 10 m。", Plane: "dart", Paper: "a4", Gsm: 80, Angle: ptr(20), Speed: ptr(20), Wind: -3, Crosswind: 0, Seed: 2, Event: competition.EventDistance, Target: 10},
	{ID: "suzanne-glide", Title: "滑翔教材 · Suzanne", Description: "A4 100g 的 Suzanne 平射 55 m 以上。", Plane: "suzanne", Paper: "a4", Gsm: 100, Angle: ptr(0), Speed: ptr(28), Wind: 0, Crosswind: 0, Seed: 3, Event: competition.EventDistance, Target: 55, Milestone: milestone(challenge.DistanceSuzanneMilestone)},
	{ID: "skyking-hover", Title: "室内滞空 · Sky King", Description: "A4 80g 的 Sky King 轻抛滞空 20 s 以上。", Plane: "skyking", Paper: "a4", Gsm: 80, Angle: ptr(20), Speed: ptr(8), Wind: 0, Crosswind: 0, Seed: 4, Event: competition.EventDuration, Target: 20, Milestone: milestone(challenge.DurationSkyKing)},
	{ID: "accuracy-warmup", Title: "落靶热身", Description: "尖头机落点投到 14 m 靶线 3 m 以内(角度与力度自行调整)。", Plane: "dart", Paper: "a4", Gsm: 80, Wind: 0, Crosswind: 0, Seed: 21, Event: competition.EventAccuracy, Target: 3, TargetLine: ptr(14)},
	{ID: "mach5-penetration", Title: "穿透爬升 · Mach 5", Description: "A4 100g 的 Mach 5 以 40° 全力投出 75 m 以上。", Plane: "mach5", Paper: "a4", Gsm: 100, Angle: ptr(40), Speed: ptr(28), Wind: 0, Crosswind: 0, Seed: 6, Event: competition.EventDistance, Target: 75, Milestone: milestone(challenge.DistanceMach5Milestone)},
	{ID: "zerofighter-endurance", Title: "零战长夜", Description: "Zero Fighter(工程近似)轻抛滞空 22 s 以上。", Plane: "zerofighter", Paper: "a4", Gsm: 80, Angle: ptr(20), Speed: ptr(8), Wind: 0, Crosswind: 0, Seed: 7, Event: competition.EventDuration, Target: 22, Milestone: milestone(challenge.DurationZeroFighter)},
	{ID: "crosswind-drift", Title: "侧风之壁", Description: "Suzanne 在 3 m/s 侧风中仍滑出 45 m 以上。", Plane: "suzanne", Paper: "a4", Gsm: 100, Angle: ptr(0), Speed: ptr(28), Wind: 0, Crosswind: 3, Seed: 8, Event: competition.EventDistance, Target: 45},
	{ID: "accuracy-blade", Title: "刀锋落靶", Description: "给配重沉重的 Mach 5 收着劲,落点距 17.5 m 靶线 1.5 m 以内。", Plane: "mach5", Paper: "a4", Gsm: 100, Wind: 0, Crosswind: 0, Seed: 5, Event: competition.EventAccuracy, Target: 1.5, TargetLine: ptr(17.5)},
	{ID: "news-endurance", Title: "新闻纸的倔强", Description: "用最松软的新闻纸折叠 Sky King,滞空 15 s 以上。", Plane: "skyking", Paper: "a4", Gsm: 70, Grade: grade("news"), Angle: ptr(20), Speed: ptr(8), Wind: 0, Crosswind: 0, Seed: 10, Event: competition.EventDuration, Target: 15},
}

// ByID finds a challenge by its locked id.
func ByID(id string) (Challenge, bool) {
	for _, c := range CareerChallenges {
		if c.ID == id {
			return c, true
		}
	}
	return Challenge{}, false
}

// GoalMeta returns the unique dynamic text contract for a level goal. The
// training target remains c.Target; a historical milestone is only an aside.
func GoalMeta(c Challenge) *game.Meta {
	if c.Event == competition.EventAccuracy {
		return game.NewMeta("≤ {target} m(距靶)", map[string]string{"target": game.Num(c.Target)})
	}
	unit := "m"
	if c.Event == competition.EventDuration {
		unit = "s"
	}
	vars := map[string]string{"target": game.Num(c.Target), "unit": unit}
	if c.Milestone == nil {
		return game.NewMeta("≥ {target} {unit}", vars)
	}
	vars["milestone"] = challenge.FormatRecord(challenge.WorldRecords[*c.Milestone].Value)
	return game.NewMeta("≥ {target} {unit}（历史里程碑 {milestone} {unit}）", vars)
}

// Completion is one level's best score and the time it was recorded.
type Completion struct {
	Score      float64 `json:"score"`
	FinishedAt string  `json:"finishedAt"`
}

// State is the career save envelope.
type State struct {
	Version   int                   `json:"version"`
	Completed map[string]Completion `json:"completed"`
}

// DecodeInfo describes an archived save without mutating it.
type DecodeInfo struct {
	Archive    game.ArchiveInfo
	NeedsReset bool
	Reason     *game.Meta
}

// CreateState returns an empty current-version save.
func CreateState() State {
	return State{Version: SaveVersion, Completed: map[string]Completion{}}
}

// IsUnlocked reports sequential unlock: level N needs N-1 completed.
func IsUnlocked(state State, id string) bool {
	for i, c := range CareerChallenges {
		if c.ID != id {
			continue
		}
		if i == 0 {
			return true
		}
		_, done := state.Completed[CareerChallenges[i-1].ID]
		return done
	}
	return false
}

// IsMet checks the level threshold. Accuracy is an upper bound; unfinished
// flights never qualify.
func IsMet(c Challenge, landed bool, score float64) bool {
	if !landed || !game.Finite(score) {
		return false
	}
	if c.Event == competition.EventAccuracy {
		return score <= c.Target
	}
	return score >= c.Target
}

// Complete updates a level only with a better score, returning the unchanged
// state when the incumbent is better.
func Complete(state State, c Challenge, score float64, now string) (State, bool) {
	prev, ok := state.Completed[c.ID]
	if ok {
		if c.Event == competition.EventAccuracy {
			if score >= prev.Score {
				return state, false
			}
		} else if score <= prev.Score {
			return state, false
		}
	}
	completed := make(map[string]Completion, len(state.Completed)+1)
	for k, v := range state.Completed {
		completed[k] = v
	}
	completed[c.ID] = Completion{Score: score, FinishedAt: now}
	state.Completed = completed
	state.Version = SaveVersion
	return state, true
}

// Progress counts completed levels in the locked chain.
func Progress(state State) (done, total int) {
	for _, c := range CareerChallenges {
		if _, ok := state.Completed[c.ID]; ok {
			done++
		}
	}
	return done, len(CareerChallenges)
}

// Encode serialises a save with stable field order.
func Encode(state State) ([]byte, error) { return json.Marshal(state) }

// Decode validates a career save. A foreign version is readable as an archive
// (with an incomparable notice and needsReset), never auto-migrated.
func Decode(raw string) (*State, *DecodeInfo) {
	if raw == "" || len(raw) > 100000 {
		return nil, &DecodeInfo{Reason: &game.Meta{Key: game.NoticeLegacyCareer}}
	}
	var parsed State
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil, &DecodeInfo{Reason: &game.Meta{Key: game.NoticeLegacyCareer}}
	}
	if parsed.Completed == nil {
		parsed.Completed = map[string]Completion{}
	}
	info := &DecodeInfo{Archive: game.ArchiveInfo{Readable: true, Comparable: parsed.Version == SaveVersion}}
	if parsed.Version != SaveVersion {
		info.Archive.Legacy = true
		info.Archive.Comparable = false
		info.NeedsReset = true
		info.Reason = game.NewMeta(game.NoticeLegacyCareer, nil)
		info.Archive.Notices = append(info.Archive.Notices, info.Reason)
		// Keep the original version and any parseable entries; do not relabel.
		return &parsed, info
	}
	cleaned := map[string]Completion{}
	for id, entry := range parsed.Completed {
		if _, ok := ByID(id); !ok || !game.Finite(entry.Score) {
			continue
		}
		cleaned[id] = entry
	}
	parsed.Completed = cleaned
	return &parsed, info
}
