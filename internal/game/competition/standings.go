package competition

import (
	"encoding/json"
	"math"
	"sort"
	"strings"

	"foldfly/internal/game"
)

// PlayerStanding is one player's ranked outcome.
type PlayerStanding struct {
	Player            Player
	Rank              int
	Tied              bool
	BestScore         *float64
	SortedValidScores []float64
	Throws            []ThrowRecord
	BestThrow         *ThrowRecord
}

// StandingResult separates comparable records from archived generations.
type StandingResult struct {
	Standings []PlayerStanding
	Excluded  []ThrowRecord
	Notice    *game.Meta
}

// ComputeStandings ranks only records produced by activeModelVersion.
func ComputeStandings(match Match, activeModelVersion int) StandingResult {
	lowerBetter := IsLowerBetter(match.Event)
	usable := make([]ThrowRecord, 0, len(match.Records))
	result := StandingResult{Excluded: []ThrowRecord{}, Standings: []PlayerStanding{}}
	for _, r := range match.Records {
		if r.ModelVersion != activeModelVersion {
			result.Excluded = append(result.Excluded, r)
			continue
		}
		usable = append(usable, r)
	}
	if len(result.Excluded) > 0 {
		result.Notice = game.NewMeta(game.NoticeOtherVersionResult, nil)
	}
	type rawStanding struct {
		item PlayerStanding
	}
	raw := make([]rawStanding, 0, len(match.Players))
	for _, player := range match.Players {
		throws := []ThrowRecord{}
		for _, r := range usable {
			if r.PlayerID == player.ID {
				throws = append(throws, r)
			}
		}
		valid := []ThrowRecord{}
		for _, r := range throws {
			if r.Valid && r.Score != nil {
				valid = append(valid, r)
			}
		}
		// ES2019 Array.sort is stable; use SliceStable for identical keys.
		sort.SliceStable(valid, func(i, j int) bool {
			return rankScore(*valid[i].Score, lowerBetter) < rankScore(*valid[j].Score, lowerBetter)
		})
		item := PlayerStanding{Player: player, Throws: throws, SortedValidScores: []float64{}}
		if len(valid) > 0 {
			score := *valid[0].Score
			item.BestScore = &score
			best := valid[0]
			item.BestThrow = &best
			for _, r := range valid {
				item.SortedValidScores = append(item.SortedValidScores, *r.Score)
			}
		}
		raw = append(raw, rawStanding{item: item})
	}
	sort.SliceStable(raw, func(i, j int) bool {
		a, b := raw[i].item, raw[j].item
		if a.BestScore == nil && b.BestScore == nil {
			return false
		}
		if a.BestScore == nil {
			return false
		}
		if b.BestScore == nil {
			return true
		}
		return compareScoreArrays(a.SortedValidScores, b.SortedValidScores, lowerBetter) < 0
	})
	for i := range raw {
		item := raw[i].item
		if i > 0 {
			prev := &result.Standings[i-1]
			same := (item.BestScore == nil && prev.BestScore == nil) ||
				(item.BestScore != nil && prev.BestScore != nil &&
					compareScoreArrays(item.SortedValidScores, prev.SortedValidScores, lowerBetter) == 0)
			if same {
				item.Rank, item.Tied = prev.Rank, true
				prev.Tied = true
			} else {
				item.Rank = i + 1
			}
		} else {
			item.Rank = 1
		}
		result.Standings = append(result.Standings, item)
	}
	return result
}

// ComputeStandingsCurrent ranks against the G10 authoritative model version.
func ComputeStandingsCurrent(match Match) StandingResult {
	return ComputeStandings(match, game.CurrentFlightModelVersion)
}

// quantizeScore mimics Math.round(x*1000)/1000, including negative halves.
func quantizeScore(v float64) float64 {
	return math.Floor(v*1000+0.5) / 1000
}

func rankScore(v float64, lowerBetter bool) float64 {
	if lowerBetter {
		return v
	}
	return -v
}

func compareScoreArrays(a, b []float64, lowerBetter bool) int {
	missing := math.Inf(-1)
	if lowerBetter {
		missing = math.Inf(1)
	}
	maxLen := len(a)
	if len(b) > maxLen {
		maxLen = len(b)
	}
	for i := 0; i < maxLen; i++ {
		va, vb := missing, missing
		if i < len(a) {
			va = quantizeScore(rankScore(a[i], lowerBetter))
		}
		if i < len(b) {
			vb = quantizeScore(rankScore(b[i], lowerBetter))
		}
		if va != vb {
			if va < vb {
				return -1
			}
			return 1
		}
	}
	return 0
}

// PersonalBest is a local, per-event score snapshot.
type PersonalBest struct {
	Event        Event   `json:"event"`
	Score        float64 `json:"score"`
	PlayerName   string  `json:"playerName"`
	Plane        string  `json:"plane"`
	Paper        string  `json:"paper"`
	Gsm          float64 `json:"gsm"`
	Grade        *string `json:"grade,omitempty"`
	Seed         uint32  `json:"seed"`
	ModelVersion int     `json:"modelVersion"`
	RecordedAt   string  `json:"recordedAt"`
}

// PbBaseKey is the unsuffixed v1 key preserved for old archives.
const PbBaseKey = "foldfly.competition.pb.v1."

// PbKey returns the generation-tagged PB storage key.
func PbKey(event Event, tags game.VersionTags) string {
	return game.TaggedKey(PbBaseKey+string(event), tags)
}

// LegacyPbKey is the historical unsuffixed key.
func LegacyPbKey(event Event) string { return PbBaseKey + string(event) }

// PbKeyInfo describes a recognised PB key without modifying it.
type PbKeyInfo struct {
	Key   string
	Event Event
	Tags  game.VersionTags
	Class game.TagClass
}

// ParsePbKey recognises both tagged and unsuffixed PB keys.
func ParsePbKey(key string) (PbKeyInfo, bool) {
	if !strings.HasPrefix(key, PbBaseKey) {
		return PbKeyInfo{}, false
	}
	base, tags, tagged := game.SplitTaggedKey(strings.TrimPrefix(key, PbBaseKey))
	event := Event(base)
	if event != EventDistance && event != EventDuration && event != EventAccuracy {
		return PbKeyInfo{}, false
	}
	class := game.TagLegacy
	if tagged {
		class = game.ClassifyTags(tags)
	}
	return PbKeyInfo{Key: key, Event: event, Tags: tags, Class: class}, true
}

// CandidatePbKeys lists current, next-alias, retired f5-a6 and unsuffixed
// legacy key paths. The retired entry keeps pre-G11 records readable; the
// current key always wins, so old records never outrank new ones.
func CandidatePbKeys(event Event) []string {
	return []string{
		PbKey(event, game.CurrentTags()), PbKey(event, game.NextTags()),
		PbKey(event, game.VersionTags{FoldEngine: 5, FlightModel: 6}), LegacyPbKey(event),
	}
}

// LookupPb returns the first non-empty PB record with its original key.
func LookupPb(read func(string) string, event Event) (string, string, PbKeyInfo, bool) {
	if read == nil {
		return "", "", PbKeyInfo{}, false
	}
	for _, key := range CandidatePbKeys(event) {
		raw := read(key)
		if raw == "" {
			continue
		}
		info, ok := ParsePbKey(key)
		if !ok {
			continue
		}
		return key, raw, info, true
	}
	return "", "", PbKeyInfo{}, false
}

// PbDecodeInfo carries read-only generation metadata.
type PbDecodeInfo struct {
	Archive game.ArchiveInfo
	Invalid bool
	Reason  *game.Meta
}

// DecodePb validates a PB value. A foreign model version is archived with a
// notice; it is never re-labelled to the current model.
func DecodePb(raw string, event Event) (*PersonalBest, *PbDecodeInfo) {
	if raw == "" || len(raw) > 100000 {
		return nil, &PbDecodeInfo{Invalid: true, Reason: reason(game.NoticeInvalidRecord)}
	}
	var pb PersonalBest
	if err := json.Unmarshal([]byte(raw), &pb); err != nil {
		return nil, &PbDecodeInfo{Invalid: true, Reason: reason(game.NoticeInvalidRecord)}
	}
	if pb.Event != event || !game.Finite(pb.Score) || pb.ModelVersion < 1 ||
		pb.Plane == "" || pb.PlayerName == "" {
		return nil, &PbDecodeInfo{Invalid: true, Reason: reason(game.NoticeInvalidRecord)}
	}
	if event == EventAccuracy {
		if pb.Score < 0 {
			return nil, &PbDecodeInfo{Invalid: true, Reason: reason(game.NoticeInvalidRecord)}
		}
	} else if pb.Score <= 0 {
		return nil, &PbDecodeInfo{Invalid: true, Reason: reason(game.NoticeInvalidRecord)}
	}
	if pb.Grade != nil && !game.ValidGrade(*pb.Grade) {
		return nil, &PbDecodeInfo{Invalid: true, Reason: reason(game.NoticeInvalidRecord)}
	}
	info := &PbDecodeInfo{Archive: game.ArchiveInfo{Readable: true, Comparable: pb.ModelVersion == game.CurrentFlightModelVersion}}
	tags := game.VersionTags{FoldEngine: game.CurrentFoldEngineVersion, FlightModel: pb.ModelVersion}
	if pb.ModelVersion == game.NextFlightModelVersion {
		tags = game.NextTags()
	}
	info.Archive.Tags, info.Archive.HasTags = tags, true
	if !tags.Comparable() {
		info.Archive.Notices = append(info.Archive.Notices, game.NewMeta(game.NoticeOtherVersionResult, nil))
		switch game.ClassifyTags(tags) {
		case game.TagLegacy:
			info.Archive.Legacy = true
		case game.TagNext:
			info.Archive.Next = true
			info.Archive.Legacy = true
		default:
			info.Archive.Legacy = true
		}
	}
	return &pb, info
}

// EncodePb serialises a PB without changing its recorded model version.
func EncodePb(pb PersonalBest) (string, error) {
	b, err := json.Marshal(pb)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
