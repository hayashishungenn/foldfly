// Package hangar reads personal hangar storage with strict quarantine. Old
// v1/v2 keys and the -f6-a7 key stay readable; no entry is re-labelled and no
// quarantined bytes are silently overwritten.
package hangar

import (
	"encoding/json"
	"sort"
	"strings"

	"foldfly/internal/game"
	"foldfly/internal/game/customplane"
)

const (
	Version     = 2
	StorageKey  = "foldfly-hangar-v2"
	LegacyKey   = "foldfly-hangar-v1"
	MaxRawBytes = 4000000
)

// KeyInfo describes a recognised hangar key without changing it.
type KeyInfo struct {
	Key   string
	Base  string
	Class game.TagClass
}

// ParseKey recognises v1/v2 keys and their generation suffixes.
func ParseKey(key string) (KeyInfo, bool) {
	base, tags, tagged := game.SplitTaggedKey(key)
	if base != StorageKey && base != LegacyKey {
		return KeyInfo{}, false
	}
	class := game.TagLegacy
	if base == StorageKey && !tagged {
		class = game.TagCurrent
	}
	if tagged {
		// The comparable check comes first: since G11 the next alias
		// equals the current generation and must classify as current.
		if tags.Comparable() {
			class = game.TagCurrent
		} else if tags == game.NextTags() {
			class = game.TagNext
		} else {
			class = game.ClassifyTags(tags)
		}
	}
	return KeyInfo{Key: key, Base: base, Class: class}, true
}

// CandidateKeys lists current, next and legacy hangar paths.
func CandidateKeys() []string {
	return []string{StorageKey, game.TaggedKey(StorageKey, game.NextTags()), LegacyKey}
}

// DecodeResult separates valid planes from quarantined raw entries.
type DecodeResult struct {
	Planes   []customplane.Plane
	Rejected []string
	Notices  []*game.Meta
}

// DecodeDetailed validates a hangar payload. Whole-file corruption is
// quarantined as raw text so an overwrite cannot destroy the original bytes.
func DecodeDetailed(raw string) DecodeResult {
	out := DecodeResult{Planes: []customplane.Plane{}, Rejected: []string{}, Notices: []*game.Meta{}}
	if raw == "" {
		return out
	}
	if len(raw) > MaxRawBytes {
		out.Rejected = append(out.Rejected, raw)
		out.Notices = append(out.Notices, game.NewMeta(game.NoticeHangarCorrupt, nil))
		return out
	}
	var data any
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		out.Rejected = append(out.Rejected, raw)
		out.Notices = append(out.Notices, game.NewMeta(game.NoticeHangarCorrupt, nil))
		return out
	}
	var entries []any
	if arr, ok := data.([]any); ok {
		// v1 compatibility: a bare array is still readable as an archive.
		entries = arr
		out.Notices = append(out.Notices, game.NewMeta(game.NoticeOtherVersionResult, nil))
	} else if obj, ok := data.(map[string]any); ok {
		version, ok := obj["version"].(float64)
		if !ok || int(version) != Version {
			out.Rejected = append(out.Rejected, raw)
			if ok {
				out.Notices = append(out.Notices, game.FormatVersionMeta(int(version)))
			} else {
				out.Notices = append(out.Notices, game.NewMeta(game.NoticeHangarCorrupt, nil))
			}
			return out
		}
		planes, ok := obj["planes"].([]any)
		if !ok {
			out.Rejected = append(out.Rejected, raw)
			out.Notices = append(out.Notices, game.NewMeta(game.NoticeHangarCorrupt, nil))
			return out
		}
		entries = append(entries, planes...)
		if q, ok := obj["quarantined"].([]any); ok {
			for _, item := range q {
				if s, ok := item.(string); ok {
					entries = append(entries, s)
				}
			}
		}
	} else {
		out.Rejected = append(out.Rejected, raw)
		out.Notices = append(out.Notices, game.NewMeta(game.NoticeHangarCorrupt, nil))
		return out
	}
	for _, entry := range entries {
		if s, ok := entry.(string); ok {
			if customplane.Validate(mustParsePlane(s)) {
				out.Planes = append(out.Planes, mustParsePlane(s))
			} else {
				out.Rejected = append(out.Rejected, s)
			}
			continue
		}
		b, err := json.Marshal(entry)
		if err != nil {
			out.Rejected = append(out.Rejected, "")
			continue
		}
		var p customplane.Plane
		if err := json.Unmarshal(b, &p); err == nil && customplane.Validate(p) {
			out.Planes = append(out.Planes, p)
		} else {
			out.Rejected = append(out.Rejected, string(b))
		}
	}
	if len(out.Rejected) > 0 {
		out.Notices = append(out.Notices, game.NewMeta(game.NoticeQuarantined, map[string]string{
			"count": game.Int(len(out.Rejected)),
		}))
	}
	return out
}

func mustParsePlane(raw string) customplane.Plane {
	var p customplane.Plane
	_ = json.Unmarshal([]byte(raw), &p)
	return p
}

// Encode builds a v2 store with quarantined entries preserved as-is.
func Encode(planes []customplane.Plane, quarantined []string) (string, error) {
	seen := map[string]bool{}
	q := []string{}
	for _, s := range quarantined {
		if !seen[s] {
			seen[s] = true
			q = append(q, s)
		}
	}
	kept := []customplane.Plane{}
	for _, p := range planes {
		if customplane.Validate(p) {
			kept = append(kept, p)
		} else {
			b, _ := json.Marshal(p)
			s := string(b)
			if !seen[s] {
				seen[s] = true
				q = append(q, s)
			}
		}
	}
	store := struct {
		Version     int                 `json:"version"`
		Planes      []customplane.Plane `json:"planes"`
		Quarantined []string            `json:"quarantined"`
	}{Version, kept, q}
	b, err := json.Marshal(store)
	return string(b), err
}

// LoadResult is the key-aware read outcome.
type LoadResult struct {
	Key    string
	Info   KeyInfo
	Result DecodeResult
	Found  bool
}

// Load reads current, next and legacy keys in priority order without creating
// or rewriting a key.
func Load(get func(string) string) LoadResult {
	out := LoadResult{Result: DecodeResult{Planes: []customplane.Plane{}, Rejected: []string{}, Notices: []*game.Meta{}}}
	if get == nil {
		return out
	}
	for _, key := range CandidateKeys() {
		raw := get(key)
		if raw == "" {
			continue
		}
		info, ok := ParseKey(key)
		if !ok {
			continue
		}
		out.Key, out.Info, out.Found, out.Result = key, info, true, DecodeDetailed(raw)
		return out
	}
	return out
}

// Filter is the read-only hangar listing query.
type Filter struct {
	Category string // all | original | derived | favorite | recent
	Search   string
	Sort     string // modified | created | name
}

// List filters and sorts valid planes without changing their stored bytes.
func List(planes []customplane.Plane, filter Filter) []customplane.Plane {
	search := strings.ToLower(strings.TrimSpace(filter.Search))
	out := []customplane.Plane{}
	for _, p := range planes {
		if !customplane.Validate(p) {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(p.Name), search) && !strings.Contains(strings.ToLower(p.Description), search) {
			continue
		}
		switch filter.Category {
		case "original":
			if p.Origin != "original" {
				continue
			}
		case "derived":
			if p.Origin != "derived" {
				continue
			}
		case "favorite":
			if !p.Favorite {
				continue
			}
		case "recent":
			if p.LastUsedAt == nil {
				continue
			}
		}
		out = append(out, p)
	}
	sortBy := filter.Sort
	if sortBy == "" {
		sortBy = "modified"
	}
	sortFn := func(i, j int) bool { return out[i].ModifiedAt > out[j].ModifiedAt }
	if sortBy == "created" {
		sortFn = func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt }
	} else if sortBy == "name" {
		sortFn = func(i, j int) bool { return out[i].Name < out[j].Name }
	} else if sortBy == "recent" {
		sortFn = func(i, j int) bool {
			li, lj := "", ""
			if out[i].LastUsedAt != nil {
				li = *out[i].LastUsedAt
			}
			if out[j].LastUsedAt != nil {
				lj = *out[j].LastUsedAt
			}
			return li > lj
		}
	}
	sort.SliceStable(out, sortFn)
	if filter.Category == "recent" && len(out) > 8 {
		out = out[:8]
	}
	return out
}
