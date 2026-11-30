package career

import (
	"errors"

	"foldfly/internal/game"
)

// ErrLegacyCareer is returned when a save would overwrite a foreign version
// at the same key. The caller must use Overwrite explicitly after a reset.
var ErrLegacyCareer = errors.New("legacy career save requires explicit reset")

// CandidateKeys lists the current save key and its recognised generation
// suffix. The unsuffixed key is also the historical v1 location.
func CandidateKeys() []string {
	return []string{StorageKey, game.TaggedKey(StorageKey, game.NextTags())}
}

// Sanitise copies a state while dropping unknown level IDs and non-finite
// scores. It never changes a retained score or its timestamp.
func Sanitise(state State) State {
	out := CreateState()
	for id, entry := range state.Completed {
		if _, ok := ByID(id); !ok || !game.Finite(entry.Score) {
			continue
		}
		out.Completed[id] = entry
	}
	return out
}

// Save writes a current-version career state. It refuses to overwrite a
// foreign generation sitting at the same key; archived tagged keys stay put.
func Save(store game.Storage, state State) game.WriteResult {
	if state.Version != SaveVersion {
		return game.WriteResult{Key: StorageKey, Err: ErrLegacyCareer}
	}
	if store == nil {
		return game.WriteResult{Key: StorageKey, Err: game.ErrNoStorage}
	}
	if raw := store.Get(StorageKey); raw != "" {
		decoded, info := Decode(raw)
		if decoded == nil || !info.Archive.Comparable {
			return game.WriteResult{Key: StorageKey, Err: ErrLegacyCareer}
		}
	}
	encoded, err := Encode(Sanitise(state))
	if err != nil {
		return game.WriteResult{Key: StorageKey, Err: err}
	}
	return game.WriteCurrent(store, StorageKey, CandidateKeys(), string(encoded))
}

// Overwrite is the explicit reset path: it replaces the current key even when
// it holds a foreign version, reporting the displaced raw bytes in Archived.
func Overwrite(store game.Storage, state State) game.WriteResult {
	if state.Version != SaveVersion {
		return game.WriteResult{Key: StorageKey, Err: ErrLegacyCareer}
	}
	encoded, err := Encode(Sanitise(state))
	if err != nil {
		return game.WriteResult{Key: StorageKey, Err: err}
	}
	displaced := ""
	if store != nil {
		displaced = store.Get(StorageKey)
	}
	result := game.WriteCurrent(store, StorageKey, CandidateKeys(), string(encoded))
	if displaced != "" {
		result.Archived = append(result.Archived, displaced)
		result.Notices = append(result.Notices, game.NewMeta(game.NoticeLegacyCareer, nil))
	}
	return result
}

// Delete removes only the current career key; neighbouring generations are
// left readable and reported as archived.
func Delete(store game.Storage) game.WriteResult {
	return game.DeleteCurrent(store, StorageKey, CandidateKeys())
}
