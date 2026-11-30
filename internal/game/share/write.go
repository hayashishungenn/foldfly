package share

import (
	"foldfly/internal/game"
)

// EncodeInfo describes the generation actually written into a share hash.
type EncodeInfo struct {
	Archive game.ArchiveInfo
	Err     error
}

// EncodeFlightWithInfo is the explicit current-generation write path. It
// refuses any input carrying a foreign fold/flight generation, then reports
// the generation metadata of the produced link.
func EncodeFlightWithInfo(input SharedFlight) (string, *EncodeInfo) {
	hash, err := EncodeFlight(input)
	if err != nil {
		return "", &EncodeInfo{Err: err}
	}
	return hash, &EncodeInfo{Archive: game.ArchiveInfo{
		Readable: true, Comparable: true, HasTags: true, Tags: game.CurrentTags(),
	}}
}

// EncodeArchivedFlightWithInfo is the explicit archived write path: it keeps
// the record's own generation bytes instead of silently upgrading them.
func EncodeArchivedFlightWithInfo(input SharedFlight) (string, *EncodeInfo) {
	hash, err := EncodeArchivedFlight(input)
	if err != nil {
		return "", &EncodeInfo{Err: err}
	}
	info := &EncodeInfo{Archive: game.ArchiveInfo{Readable: true, Comparable: true}}
	fe, fm := game.CurrentFoldEngineVersion, game.CurrentFlightModelVersion
	if input.FoldEngineVersion != nil {
		fe = *input.FoldEngineVersion
	}
	if input.ModelVersion != nil {
		fm = *input.ModelVersion
	}
	info.Archive.Tags, info.Archive.HasTags = game.VersionTags{FoldEngine: fe, FlightModel: fm}, true
	class := game.ClassifyTags(info.Archive.Tags)
	if class != game.TagCurrent {
		info.Archive.Comparable = false
		info.Archive.Legacy = true
		info.Archive.Next = class == game.TagNext
		info.Archive.AddNotice(game.NewMeta(game.NoticeOtherVersionResult, nil))
	}
	return hash, info
}

// SaveHash stores a share payload through an injected Storage. When key is
// generation-tagged, sibling generations are reported and left untouched.
func SaveHash(store game.Storage, key, hash string) game.WriteResult {
	base, _, tagged := game.SplitTaggedKey(key)
	candidates := []string{
		base,
		game.TaggedKey(base, game.CurrentTags()),
		game.TaggedKey(base, game.NextTags()),
	}
	if tagged {
		candidates = append(candidates, key)
	}
	return game.WriteCurrent(store, key, candidates, hash)
}

// DeleteHash removes only the requested share storage key.
func DeleteHash(store game.Storage, key string) game.WriteResult {
	base, _, tagged := game.SplitTaggedKey(key)
	candidates := []string{
		base,
		game.TaggedKey(base, game.CurrentTags()),
		game.TaggedKey(base, game.NextTags()),
	}
	if tagged {
		candidates = append(candidates, key)
	}
	return game.DeleteCurrent(store, key, candidates)
}
