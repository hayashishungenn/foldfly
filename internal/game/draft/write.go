package draft

import (
	"errors"
	"fmt"

	"foldfly/internal/game"
)

// ErrInvalidDraft reports a draft that cannot be written as the current
// generation; archived drafts stay readable through Decode and Load.
var ErrInvalidDraft = errors.New("invalid workshop draft")

// EncodeCurrent stamps the current fold engine and authoritative program
// signature before serialising. It never accepts a foreign engine/signature
// pair: doing so would re-label an archived geometry as current.
func EncodeCurrent(d WorkshopDraft) ([]byte, error) {
	cat, err := game.LoadCatalog()
	if err != nil {
		return nil, err
	}
	plane, ok := cat.Plane(d.Plane)
	if !ok {
		return nil, ErrInvalidDraft
	}
	if d.EngineVersion != 0 && d.EngineVersion != game.CurrentFoldEngineVersion {
		return nil, ErrInvalidDraft
	}
	if d.Signature != "" && d.Signature != plane.Signature {
		return nil, ErrInvalidDraft
	}
	d.EngineVersion = game.CurrentFoldEngineVersion
	d.Signature = plane.Signature
	d.Version = DraftVersion
	// Keeping only the most recent history entries matches the TS encoder.
	if len(d.History.UndoStack) > HistoryLimit {
		d.History.UndoStack = append([]Snapshot{}, d.History.UndoStack[len(d.History.UndoStack)-HistoryLimit:]...)
	}
	if len(d.History.RedoStack) > HistoryLimit {
		d.History.RedoStack = append([]Snapshot{}, d.History.RedoStack[len(d.History.RedoStack)-HistoryLimit:]...)
	}
	return Encode(d)
}

// EncodeArchived serialises an already-decoded draft without rewriting its
// engine version or program signature.
func EncodeArchived(d WorkshopDraft) ([]byte, error) { return Encode(d) }

// Save validates and writes only the current draft key. Legacy (-f4-a5) and
// next-generation keys are reported and left untouched.
func Save(store game.Storage, d WorkshopDraft) game.WriteResult {
	encoded, err := EncodeCurrent(d)
	if err != nil {
		return game.WriteResult{Key: DraftKey, Err: err}
	}
	decoded, info := Decode(string(encoded))
	if decoded == nil || info.Invalid || !info.Archive.Comparable {
		return game.WriteResult{Key: DraftKey, Err: fmt.Errorf("%w: %v", ErrInvalidDraft, info)}
	}
	return game.WriteCurrent(store, DraftKey, CandidateKeys(), string(encoded))
}

// Delete removes only the current draft key; archived drafts remain readable.
func Delete(store game.Storage) game.WriteResult {
	return game.DeleteCurrent(store, DraftKey, CandidateKeys())
}

// LoadFrom reads a draft through an injected Storage without mutating keys.
func LoadFrom(store game.Storage) (string, WorkshopDraft, *DecodeInfo, bool) {
	if store == nil {
		return "", WorkshopDraft{}, nil, false
	}
	return Load(store.Get)
}
