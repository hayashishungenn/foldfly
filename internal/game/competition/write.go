package competition

import (
	"errors"
	"fmt"

	"foldfly/internal/game"
)

// ErrArchivedPB is returned when a caller tries to write a personal best
// recorded by a different model generation as if it were current.
var ErrArchivedPB = errors.New("archived personal best cannot be re-labelled")

// SavePb writes only the current-generation PB key. Legacy and next-generation
// keys are reported as archived and are never overwritten or removed.
func SavePb(store game.Storage, pb PersonalBest) game.WriteResult {
	if pb.ModelVersion != game.CurrentFlightModelVersion {
		return game.WriteResult{Key: PbKey(pb.Event, game.CurrentTags()), Err: ErrArchivedPB}
	}
	raw, err := EncodePb(pb)
	if err != nil {
		return game.WriteResult{Key: PbKey(pb.Event, game.CurrentTags()), Err: err}
	}
	decoded, info := DecodePb(raw, pb.Event)
	if decoded == nil || info.Invalid || !info.Archive.Comparable {
		return game.WriteResult{Key: PbKey(pb.Event, game.CurrentTags()), Err: ErrArchivedPB}
	}
	return game.WriteCurrent(store, PbKey(pb.Event, game.CurrentTags()), CandidatePbKeys(pb.Event), raw)
}

// DeletePb removes only the current PB key for event.
func DeletePb(store game.Storage, event Event) game.WriteResult {
	return game.DeleteCurrent(store, PbKey(event, game.CurrentTags()), CandidatePbKeys(event))
}

// RecordPersonalBest commits a finished match's top valid score only when it
// beats the comparable personal best. Archived PBs are read but never changed.
func RecordPersonalBest(store game.Storage, match Match, now string) (game.WriteResult, bool) {
	key := PbKey(match.Event, game.CurrentTags())
	if store == nil {
		return game.WriteResult{Key: key, Err: game.ErrNoStorage}, false
	}
	standings := ComputeStandingsCurrent(match)
	if len(standings.Standings) == 0 || standings.Standings[0].BestScore == nil {
		return game.WriteResult{Key: key}, false
	}
	top := standings.Standings[0]
	score := *top.BestScore
	if _, raw, info, found := LookupPb(store.Get, match.Event); found {
		if pb, decoded := DecodePb(raw, info.Event); pb != nil && !decoded.Invalid && decoded.Archive.Comparable {
			if IsLowerBetter(match.Event) {
				if score >= pb.Score {
					return game.WriteResult{Key: key}, false
				}
			} else if score <= pb.Score {
				return game.WriteResult{Key: key}, false
			}
		}
	}
	pb := PersonalBest{
		Event: match.Event, Score: score, PlayerName: top.Player.Name,
		Plane: top.Player.Plane, Paper: match.Paper, Gsm: match.Gsm, Grade: match.Grade,
		Seed: match.Seed, ModelVersion: game.CurrentFlightModelVersion, RecordedAt: now,
	}
	return SavePb(store, pb), true
}

// MatchWriteInfo reports a read-only match snapshot's generation; matches
// themselves are session state and are not persisted as archived scores.
func MatchWriteInfo(match Match) *game.WriteResult {
	key := fmt.Sprintf("match-%d-%s", match.Seed, match.Event)
	out := &game.WriteResult{Key: key}
	if match.ModelVersion != game.CurrentFlightModelVersion {
		out.Err = fmt.Errorf("%w: v%d", ErrArchivedPB, match.ModelVersion)
	}
	return out
}
