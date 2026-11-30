package hangar

import (
	"errors"
	"fmt"
	"strings"

	"foldfly/internal/game"
	"foldfly/internal/game/customplane"
)

// ErrInvalidPlane mirrors the TS upsert guard; callers keep their own
// localised presentation rather than embedding UI copy in pure logic.
var ErrInvalidPlane = errors.New("invalid custom plane")

// Upsert replaces a plane with the same ID or appends a new one. The input
// slice is never mutated and quarantined entries outside it are unaffected.
func Upsert(planes []customplane.Plane, plane customplane.Plane) ([]customplane.Plane, error) {
	if !customplane.Validate(plane) {
		return nil, ErrInvalidPlane
	}
	out := make([]customplane.Plane, 0, len(planes)+1)
	found := false
	for _, existing := range planes {
		if existing.ID == plane.ID {
			if !found {
				out = append(out, plane)
				found = true
			}
			continue
		}
		out = append(out, existing)
	}
	if !found {
		out = append(out, plane)
	}
	return out, nil
}

// Remove deletes only the hangar index entry for id. Version IDs and score
// references inside other planes (and in retired tombstones) are untouched.
func Remove(planes []customplane.Plane, id string) []customplane.Plane {
	out := make([]customplane.Plane, 0, len(planes))
	for _, plane := range planes {
		if plane.ID != id {
			out = append(out, plane)
		}
	}
	return out
}

// Rename trims and replaces the display name, stamping only modifiedAt.
func Rename(plane customplane.Plane, name, now string) (customplane.Plane, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return plane, errors.New("empty plane name")
	}
	plane.Name = name
	plane.ModifiedAt = now
	if !customplane.Validate(plane) {
		return plane, ErrInvalidPlane
	}
	return plane, nil
}

// RemovePlane is the TS-named alias of Remove.
func RemovePlane(planes []customplane.Plane, id string) []customplane.Plane {
	return Remove(planes, id)
}

// RenamePlane is the TS-named alias of Rename.
func RenamePlane(plane customplane.Plane, name, now string) (customplane.Plane, error) {
	return Rename(plane, name, now)
}

// SaveHangar is the TS-named alias of Save.
func SaveHangar(store game.Storage, planes []customplane.Plane, quarantined []string) game.WriteResult {
	return Save(store, planes, quarantined)
}

// LoadHangar reads through an injected Storage without mutating any key.
func LoadHangar(store game.Storage) LoadResult {
	if store == nil {
		return LoadResult{}
	}
	return Load(store.Get)
}

// ToggleFavorite flips the favorite flag without changing any timestamp.
func ToggleFavorite(plane customplane.Plane) customplane.Plane {
	plane.Favorite = !plane.Favorite
	return plane
}

// MarkUsed records a use timestamp without rewriting geometry or scores.
func MarkUsed(plane customplane.Plane, now string) customplane.Plane {
	plane.LastUsedAt = &now
	return plane
}

// ErrHangarCorrupt guards a whole-file corruption at the current key: the
// original bytes must be quarantined, never silently replaced by a new save.
var ErrHangarCorrupt = errors.New("corrupt hangar archive must be preserved")

// Save encodes the current hangar generation and writes only StorageKey.
// Quarantined raw entries are re-encoded verbatim; legacy/next keys are
// reported as archived and stay untouched.
func Save(store game.Storage, planes []customplane.Plane, quarantined []string) game.WriteResult {
	if store == nil {
		return game.WriteResult{Key: StorageKey, Err: game.ErrNoStorage}
	}
	if raw := store.Get(StorageKey); raw != "" {
		existing := DecodeDetailed(raw)
		if len(existing.Planes) == 0 && len(existing.Rejected) == 1 && existing.Rejected[0] == raw {
			return game.WriteResult{
				Key: StorageKey, Archived: []string{raw}, Err: ErrHangarCorrupt,
				Notices: []*game.Meta{game.NewMeta(game.NoticeHangarCorrupt, nil)},
			}
		}
	}
	encoded, err := Encode(planes, quarantined)
	if err != nil {
		return game.WriteResult{Key: StorageKey, Err: err}
	}
	candidates := append(CandidateKeys(), LegacyKey)
	return game.WriteCurrent(store, StorageKey, candidates, encoded)
}

// Delete removes only the current hangar key. Archived generations remain
// readable and are reported in the result metadata.
func Delete(store game.Storage) game.WriteResult {
	return game.DeleteCurrent(store, StorageKey, append(CandidateKeys(), LegacyKey))
}

// PreviewMeta is the i18n-safe description of a geometry snapshot.
func PreviewMeta(p *customplane.Preview) *game.Meta {
	if p == nil {
		return game.NewMeta("无预览数据", nil)
	}
	return game.NewMeta("质量 {mass}g · 翼展 {span}cm · SM {sm}%", map[string]string{
		"mass": fmt.Sprintf("%.2f", p.MassKg*1000),
		"span": fmt.Sprintf("%.1f", p.SpanM*100),
		"sm":   fmt.Sprintf("%.1f", p.StaticMargin*100),
	})
}

// VersionDiff compares geometry/material facts only; it never claims a
// performance change and never mutates either version.
type VersionDiff struct {
	From                 string
	To                   string
	PaperChanged         bool
	MaterialChanged      bool
	GSMChanged           bool
	CreaseCountDelta     int
	GeometryVersionDelta int
	PreviewFrom          *game.Meta
	PreviewTo            *game.Meta
}

// CompareVersions returns the stable facts about two retained versions.
func CompareVersions(plane customplane.Plane, fromID, toID string) (VersionDiff, error) {
	var from, to *customplane.Version
	for i := range plane.Versions {
		if plane.Versions[i].ID == fromID {
			from = &plane.Versions[i]
		}
		if plane.Versions[i].ID == toID {
			to = &plane.Versions[i]
		}
	}
	if from == nil || to == nil {
		return VersionDiff{}, errors.New("version not found")
	}
	number := func(v *customplane.Version) int {
		for i := range plane.Versions {
			if &plane.Versions[i] == v {
				return plane.GeometryVersion - (len(plane.Versions) - 1 - i)
			}
		}
		return plane.GeometryVersion
	}
	return VersionDiff{
		From: fromID, To: toID,
		PaperChanged: from.Paper != to.Paper, MaterialChanged: from.Grade != to.Grade,
		GSMChanged: from.Gsm != to.Gsm, CreaseCountDelta: len(to.Creases) - len(from.Creases),
		GeometryVersionDelta: number(to) - number(from),
		PreviewFrom:          PreviewMeta(from.Preview), PreviewTo: PreviewMeta(to.Preview),
	}, nil
}
