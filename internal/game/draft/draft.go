// Package draft implements read-only workshop-draft loading with version
// validation. A draft from an older fold engine is kept with its original
// engineVersion/signature and marked incomparable, never re-tagged.
package draft

import (
	"encoding/json"
	"fmt"
	"regexp"

	"foldfly/internal/fold"
	"foldfly/internal/game"
)

const (
	DraftKey     = "foldfly-workshop-draft-v1"
	DraftVersion = 1
	HistoryLimit = 32
	MaxRawBytes  = 250000
)

// Offset is a crease adjustment (ax, ay, bx, by).
type Offset struct {
	AX float64 `json:"ax"`
	AY float64 `json:"ay"`
	BX float64 `json:"bx"`
	BY float64 `json:"by"`
}

// Edit is a fold-quality score with an optional crease offset.
type Edit struct {
	Score  float64 `json:"score"`
	Offset *Offset `json:"offset,omitempty"`
}

// Snapshot is an immutable fold cursor plus committed edits.
type Snapshot struct {
	Step  int             `json:"step"`
	SubOp int             `json:"subOp"`
	Edits map[string]Edit `json:"edits"`
}

// History is the undo/redo stack of snapshots.
type History struct {
	Cursor    Snapshot   `json:"cursor"`
	UndoStack []Snapshot `json:"undoStack"`
	RedoStack []Snapshot `json:"redoStack"`
}

// WorkshopDraft mirrors src/game/fold-draft.ts.
type WorkshopDraft struct {
	Version       int     `json:"version,omitempty"`
	EngineVersion int     `json:"engineVersion,omitempty"`
	Signature     string  `json:"signature,omitempty"`
	Paper         string  `json:"paper"`
	Gsm           float64 `json:"gsm"`
	Grade         string  `json:"grade"`
	Plane         string  `json:"plane"`
	Angle         float64 `json:"angle"`
	Speed         float64 `json:"speed"`
	Challenge     string  `json:"challenge"`
	ManualMode    bool    `json:"manualMode"`
	History       History `json:"history"`
}

// DecodeInfo describes the archived generation of a draft.
type DecodeInfo struct {
	Archive game.ArchiveInfo
	Invalid bool
	Reason  *game.Meta
}

func invalid(meta *game.Meta) *DecodeInfo {
	return &DecodeInfo{Invalid: true, Reason: meta}
}

// CreateHistory returns the initial empty history.
func CreateHistory() History {
	return History{Cursor: Snapshot{Step: 0, SubOp: 0, Edits: map[string]Edit{}}, UndoStack: []Snapshot{}, RedoStack: []Snapshot{}}
}

// CandidateKeys lists current, next-alias, retired f5-a6 and untagged draft
// paths. Since G11 the next alias duplicates the current key (de-duplicated
// by WriteCurrent/DeleteCurrent); the retired entry keeps pre-G11 drafts
// readable.
func CandidateKeys() []string {
	return []string{
		DraftKey, game.TaggedKey(DraftKey, game.NextTags()),
		game.TaggedKey(DraftKey, game.VersionTags{FoldEngine: 5, FlightModel: 6}),
		DraftKey + "-f4-a5",
	}
}

// ParseKey recognises untagged and generation-tagged draft keys.
func ParseKey(key string) (game.VersionTags, bool, bool) {
	base, tags, tagged := game.SplitTaggedKey(key)
	if base != DraftKey {
		return game.VersionTags{}, false, false
	}
	return tags, tagged, true
}

// Decode validates a draft without rewriting its engine version or signature.
func Decode(raw string) (*WorkshopDraft, *DecodeInfo) {
	if raw == "" || len(raw) > MaxRawBytes {
		return nil, invalid(game.NewMeta(game.NoticeInvalidRecord, nil))
	}
	var d WorkshopDraft
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		return nil, invalid(game.NewMeta(game.NoticeInvalidRecord, nil))
	}
	cat, err := game.LoadCatalog()
	if err != nil {
		return nil, invalid(game.NewMeta(game.NoticeInvalidRecord, nil))
	}
	plane, ok := cat.Plane(d.Plane)
	if d.Version != DraftVersion || !ok || !game.ValidPaper(d.Paper) || !game.ValidGSM(d.Gsm) ||
		!game.ValidGrade(d.Grade) || (d.Challenge != "distance" && d.Challenge != "duration") ||
		!game.FiniteFields(d.Angle, d.Speed) || d.Angle < 0 || d.Angle > 75 || d.Speed < 6 || d.Speed > 28 {
		return nil, invalid(game.NewMeta(game.NoticeInvalidRecord, nil))
	}
	steps, err := fold.LoadPlaneSteps(d.Plane)
	if err != nil {
		return nil, invalid(game.NewMeta(game.NoticeInvalidRecord, nil))
	}
	if d.Signature != "" && d.Signature != plane.Signature {
		// Old geometry cannot be validated against today's program; keep it
		// readable but never treat it as comparable.
		return &d, &DecodeInfo{
			Archive: game.ArchiveInfo{Readable: true, Legacy: true, Comparable: false,
				Notices: []*game.Meta{game.NewMeta(game.NoticeLegacyDraft, nil)}},
		}
	}
	if !validHistory(d.History, steps) {
		return nil, invalid(game.NewMeta(game.NoticeInvalidRecord, nil))
	}
	info := &DecodeInfo{Archive: game.ArchiveInfo{Readable: true, Comparable: true}}
	if d.EngineVersion == 0 || d.Signature == "" {
		info.Archive.Comparable = false
		info.Archive.Legacy = true
		info.Archive.AddNotice(game.NewMeta(game.NoticeLegacyDraft, nil))
	} else {
		info.Archive.HasTags = true
		info.Archive.Tags = game.VersionTags{FoldEngine: d.EngineVersion, FlightModel: game.CurrentFlightModelVersion}
		if d.EngineVersion != game.CurrentFoldEngineVersion {
			info.Archive.Comparable = false
			info.Archive.Legacy = true
			info.Archive.AddNotice(game.NewMeta(game.NoticeOtherFoldEngine, nil))
		}
	}
	return &d, info
}

// Encode serialises a draft without changing engineVersion or signature.
// Live saves go through EncodeCurrent (which stamps the current generation
// with archive guards, mirroring encodeWorkshopDraft); EncodeArchived keeps
// already-decoded records byte-for-byte.
func Encode(d WorkshopDraft) ([]byte, error) {
	d.Version = DraftVersion
	return json.Marshal(d)
}

// Load finds the first non-empty draft key, preserving its generation.
func Load(read func(string) string) (string, WorkshopDraft, *DecodeInfo, bool) {
	if read == nil {
		return "", WorkshopDraft{}, nil, false
	}
	for _, key := range CandidateKeys() {
		raw := read(key)
		if raw == "" {
			continue
		}
		d, info := Decode(raw)
		if d == nil {
			continue
		}
		return key, *d, info, true
	}
	return "", WorkshopDraft{}, nil, false
}

var editKey = regexp.MustCompile(`^\d+:\d+$`)

func stepOpCount(step fold.FoldStep) int {
	// TS stepOperations parity: an unfold step advances as one cursor unit,
	// even if it carries an operations array.
	if step.Unfold {
		return 1
	}
	if len(step.Operations) > 0 {
		return len(step.Operations)
	}
	return 1
}

func stepForbidden(step fold.FoldStep, subOp int) bool {
	if step.Unfold {
		return true
	}
	if len(step.Operations) > 0 {
		return subOp >= 0 && subOp < len(step.Operations) && step.Operations[subOp].Flip
	}
	return step.Flip
}

func validPosition(s Snapshot, steps []fold.FoldStep) bool {
	if s.Step < 0 || s.Step > len(steps) || s.SubOp < 0 {
		return false
	}
	if s.Step == len(steps) {
		return s.SubOp == 0
	}
	return s.SubOp < stepOpCount(steps[s.Step])
}

func before(a Snapshot, b Snapshot) bool {
	return a.Step < b.Step || (a.Step == b.Step && a.SubOp < b.SubOp)
}

func validSnapshot(s Snapshot, steps []fold.FoldStep) bool {
	if !validPosition(s, steps) || s.Edits == nil {
		return false
	}
	for key, edit := range s.Edits {
		if !editKey.MatchString(key) {
			return false
		}
		var step, subOp int
		if _, err := fmt.Sscanf(key, "%d:%d", &step, &subOp); err != nil || key != fmt.Sprintf("%d:%d", step, subOp) {
			return false
		}
		pos := Snapshot{Step: step, SubOp: subOp}
		if !validPosition(pos, steps) || !before(pos, s) || stepForbidden(steps[step], subOp) {
			return false
		}
		if !game.Finite(edit.Score) || edit.Score < 0 || edit.Score > 1 {
			return false
		}
		if edit.Offset != nil {
			o := edit.Offset
			// TS validSnapshot parity: workshop offsets must pass
			// normalizeOffset (non-finite, over-limit and all-negligible
			// entries are invalid here; share links validate laxer).
			if _, ok := fold.NormalizeOffset(fold.CreaseOffset{AX: o.AX, AY: o.AY, BX: o.BX, BY: o.BY}); !ok {
				return false
			}
		}
	}
	return true
}

func validHistory(h History, steps []fold.FoldStep) bool {
	if len(h.UndoStack) > HistoryLimit || len(h.RedoStack) > HistoryLimit {
		return false
	}
	all := append([]Snapshot{h.Cursor}, h.UndoStack...)
	all = append(all, h.RedoStack...)
	for _, s := range all {
		if !validSnapshot(s, steps) {
			return false
		}
	}
	return true
}
