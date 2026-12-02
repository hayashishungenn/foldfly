// Package ghost implements ghost storage keys and record decoding. Old keys
// (f4/f5, -f5-a6) remain readable and read-only; the -f6-a7 generation is
// authoritative since the G11 atomic switch. No key is renamed or re-labelled.
package ghost

import (
	"encoding/json"
	"fmt"
	"strings"

	"foldfly/internal/game"
)

// GhostVersion is unchanged because the schema has not changed.
const GhostVersion = 4

// Mode is one of the two free-challenge events.
type Mode string

const (
	ModeDistance Mode = "distance"
	ModeDuration Mode = "duration"
)

// KeyInfo is the parsed, unmodified storage key.
type KeyInfo struct {
	Key       string
	Plane     string
	Mode      Mode
	Signature string
	Tags      game.VersionTags
	HasTags   bool
	Class     game.TagClass
	Readable  bool
	Notices   []*game.Meta
}

// GhostStorageKey builds the canonical key for a given generation. The
// program signature is supplied by the caller from the authoritative catalog.
func GhostStorageKey(plane string, mode Mode, signature string, tags game.VersionTags) string {
	return fmt.Sprintf("foldfly-ghost-v%d-%s-%s-%s%s", GhostVersion, plane, mode, signature, tags.Suffix())
}

// CurrentKey returns the authoritative ghost key (f6-a7 since G11).
func CurrentKey(plane string, mode Mode, signature string) string {
	return GhostStorageKey(plane, mode, signature, game.CurrentTags())
}

// NextKey returns the -f6-a7 ghost key (alias of the current key since G11).
func NextKey(plane string, mode Mode, signature string) string {
	return GhostStorageKey(plane, mode, signature, game.NextTags())
}

// ParseKey recognises both tagged and untagged legacy ghost keys.
func ParseKey(key string) (KeyInfo, bool) {
	prefix := fmt.Sprintf("foldfly-ghost-v%d-", GhostVersion)
	if !strings.HasPrefix(key, prefix) {
		return KeyInfo{}, false
	}
	rest := strings.TrimPrefix(key, prefix)
	base, tags, tagged := game.SplitTaggedKey(rest)
	parts := strings.Split(base, "-")
	if len(parts) < 3 {
		return KeyInfo{}, false
	}
	sig := parts[len(parts)-1]
	mode := Mode(parts[len(parts)-2])
	plane := strings.Join(parts[:len(parts)-2], "-")
	if mode != ModeDistance && mode != ModeDuration || plane == "" || sig == "" {
		return KeyInfo{}, false
	}
	info := KeyInfo{
		Key: key, Plane: plane, Mode: mode, Signature: sig,
		Tags: tags, HasTags: tagged, Readable: true,
	}
	if tagged {
		info.Class = game.ClassifyTags(tags)
	} else {
		info.Class = game.TagLegacy
	}
	if !tags.Comparable() {
		info.Notices = append(info.Notices, game.NewMeta(game.NoticeOtherVersionResult, nil))
	}
	return info, true
}

// Verify checks the plane/signature pair against the authoritative catalog.
// A mismatch marks the key as old geometry rather than deleting it.
func (i *KeyInfo) Verify(cat game.Catalog) bool {
	p, ok := cat.Plane(i.Plane)
	if !ok || p.Signature != i.Signature {
		i.Readable = false
		return false
	}
	return true
}

// CandidateKeys lists lookup candidates in priority order: current, the
// next alias, the retired f5-a6 generation, older tagged generations, then
// an untagged legacy key. The f5-a6 entry keeps pre-G11 ghosts readable;
// the current key always wins, so old records never outrank new ones.
func CandidateKeys(plane string, mode Mode, signature string) []string {
	base := fmt.Sprintf("foldfly-ghost-v%d-%s-%s-%s", GhostVersion, plane, mode, signature)
	return []string{
		base + game.CurrentTags().Suffix(),
		base + game.NextTags().Suffix(),
		base + game.VersionTags{FoldEngine: 5, FlightModel: 6}.Suffix(),
		base + game.VersionTags{FoldEngine: 4, FlightModel: 5}.Suffix(),
		base,
	}
}

// Lookup finds the first non-empty ghost record, preserving its original key.
func Lookup(read func(string) string, plane string, mode Mode, signature string) (string, string, KeyInfo, bool) {
	if read == nil {
		return "", "", KeyInfo{}, false
	}
	for _, key := range CandidateKeys(plane, mode, signature) {
		raw := read(key)
		if raw == "" {
			continue
		}
		info, ok := ParseKey(key)
		if !ok {
			continue
		}
		return key, raw, info, true
	}
	return "", "", KeyInfo{}, false
}

// EncodeGhost serialises a settled flight with the unchanged schema version.
func EncodeGhost(mode Mode, flight game.Flight) string {
	b, _ := json.Marshal(struct {
		Version int         `json:"version"`
		Mode    Mode        `json:"mode"`
		Flight  game.Flight `json:"flight"`
	}{GhostVersion, mode, flight})
	return string(b)
}

// DecodeInfo carries read-only generation metadata for a ghost record.
type DecodeInfo struct {
	Archive game.ArchiveInfo
	Reason  *game.Meta
}

func invalid(reason string) *DecodeInfo {
	return &DecodeInfo{Reason: &game.Meta{Key: reason}}
}

// DecodeGhost validates a ghost payload without recomputing or re-labelling it.
func DecodeGhost(serialized string, mode Mode) (*game.Flight, *DecodeInfo) {
	if len(serialized) > 400000 {
		return nil, invalid(game.NoticeOtherVersionResult)
	}
	var data struct {
		Version int         `json:"version"`
		Mode    Mode        `json:"mode"`
		Flight  game.Flight `json:"flight"`
	}
	if err := json.Unmarshal([]byte(serialized), &data); err != nil {
		return nil, invalid(game.NoticeOtherVersionResult)
	}
	if data.Version != GhostVersion || data.Mode != mode || !data.Flight.Landed {
		return nil, invalid(game.NoticeOtherVersionResult)
	}
	f := data.Flight
	if !game.FiniteFields(f.Distance, f.Duration, f.Height) || f.Duration <= 0 || f.Duration > 60 || f.Height < 0 {
		return nil, invalid(game.NoticeOtherVersionResult)
	}
	if len(f.Samples) < 2 || len(f.Samples) > 2000 {
		return nil, invalid(game.NoticeOtherVersionResult)
	}
	prev := -1.0
	for _, s := range f.Samples {
		if !game.FiniteFields(s.T, s.X, s.Y, s.Pitch) || s.T <= prev || s.T > f.Duration+1e-6 || s.Y < -1e-6 {
			return nil, invalid(game.NoticeOtherVersionResult)
		}
		prev = s.T
	}
	first, last := f.Samples[0], f.Samples[len(f.Samples)-1]
	if first.T != 0 || abs(last.T-f.Duration) > 1e-6 || abs(last.X-f.Distance) > 1e-6 || abs(last.Y) > 1e-6 {
		return nil, invalid(game.NoticeOtherVersionResult)
	}
	return &f, &DecodeInfo{Archive: game.ArchiveInfo{Readable: true}}
}

// BestFlight keeps the better personal result; a non-landed candidate never
// replaces an existing record. A personal ghost is not a world record.
func BestFlight(mode Mode, current, candidate *game.Flight) *game.Flight {
	if candidate == nil || !candidate.Landed {
		return current
	}
	if current == nil {
		return candidate
	}
	if mode == ModeDistance {
		if candidate.Distance > current.Distance {
			return candidate
		}
	} else if candidate.Duration > current.Duration {
		return candidate
	}
	return current
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
