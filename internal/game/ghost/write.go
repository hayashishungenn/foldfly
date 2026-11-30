package ghost

import (
	"errors"

	"foldfly/internal/game"
)

// ErrUnknownPlane is returned when a ghost write cannot verify the plane and
// program signature against the authoritative catalog.
var ErrUnknownPlane = errors.New("unknown plane or stale program signature")

func verify(plane, signature string) error {
	cat, err := game.LoadCatalog()
	if err != nil {
		return err
	}
	meta, ok := cat.Plane(plane)
	if !ok || meta.Signature != signature {
		return ErrUnknownPlane
	}
	return nil
}

// Save encodes a settled flight and writes only the current-generation key.
// Legacy/next keys are reported but never overwritten or renamed.
func Save(store game.Storage, plane string, mode Mode, signature string, flight game.Flight) game.WriteResult {
	key := CurrentKey(plane, mode, signature)
	if err := verify(plane, signature); err != nil {
		return game.WriteResult{Key: key, Err: err}
	}
	encoded := EncodeGhost(mode, flight)
	decoded, info := DecodeGhost(encoded, mode)
	if decoded == nil || info.Reason != nil {
		return game.WriteResult{Key: key, Err: ErrInvalidFlight}
	}
	return game.WriteCurrent(store, key, CandidateKeys(plane, mode, signature), encoded)
}

// ErrInvalidFlight reports a flight rejected by the ghost schema guard.
var ErrInvalidFlight = errors.New("invalid ghost flight")

// UpdateBest replaces the current ghost only when the settled candidate beats
// the incumbent. Archived generations are ignored rather than promoted.
func UpdateBest(store game.Storage, plane string, mode Mode, signature string, candidate game.Flight) game.WriteResult {
	key := CurrentKey(plane, mode, signature)
	if store == nil {
		return game.WriteResult{Key: key, Err: game.ErrNoStorage}
	}
	if err := verify(plane, signature); err != nil {
		return game.WriteResult{Key: key, Err: err}
	}
	var incumbent *game.Flight
	if raw := store.Get(key); raw != "" {
		decoded, info := DecodeGhost(raw, mode)
		if decoded != nil && info.Reason == nil {
			incumbent = decoded
		}
	}
	best := BestFlight(mode, incumbent, &candidate)
	if best != &candidate {
		return game.WriteResult{Key: key, Archived: []string{}}
	}
	return Save(store, plane, mode, signature, candidate)
}

// Delete removes only the current-generation ghost key.
func Delete(store game.Storage, plane string, mode Mode, signature string) game.WriteResult {
	return game.DeleteCurrent(store, CurrentKey(plane, mode, signature), CandidateKeys(plane, mode, signature))
}
