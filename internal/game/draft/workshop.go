package draft

import (
	"fmt"
	"strconv"
	"strings"

	"foldfly/internal/fold"
)

// This file ports the live workshop state machine (src/fold/interact.ts
// cursor/history plus src/game/fold-draft.ts snapshot helpers). The archive
// Decode path in draft.go stays read-only; these functions build new history.

// NextCursor advances a cursor by one sub-operation, mirroring nextCursor.
func NextCursor(step, subOp int, steps []fold.FoldStep) (int, int) {
	if step >= len(steps) {
		return len(steps), 0
	}
	if subOp+1 < stepOpCount(steps[step]) {
		return step, subOp + 1
	}
	return step + 1, 0
}

// PushHistory appends a snapshot, clearing the redo stack, mirroring
// pushHistory. An identical cursor (step/subOp) leaves history untouched.
func PushHistory(h History, next Snapshot) History {
	if h.Cursor.Step == next.Step && h.Cursor.SubOp == next.SubOp {
		return h
	}
	undo := append(append([]Snapshot{}, h.UndoStack...), h.Cursor)
	if next.Edits == nil {
		next.Edits = map[string]Edit{}
	}
	return History{Cursor: next, UndoStack: undo, RedoStack: []Snapshot{}}
}

// UndoHistory mirrors undoHistory, falling back to a cursor step-back when
// the undo stack is empty.
func UndoHistory(h History) History {
	if len(h.UndoStack) > 0 {
		prev := h.UndoStack[len(h.UndoStack)-1]
		return History{
			Cursor:    prev,
			UndoStack: append([]Snapshot{}, h.UndoStack[:len(h.UndoStack)-1]...),
			RedoStack: append(append([]Snapshot{}, h.RedoStack...), h.Cursor),
		}
	}
	if h.Cursor.SubOp > 0 {
		next := h.Cursor
		next.SubOp--
		return History{Cursor: next, UndoStack: []Snapshot{}, RedoStack: append(append([]Snapshot{}, h.RedoStack...), h.Cursor)}
	}
	if h.Cursor.Step > 0 {
		next := h.Cursor
		next.Step--
		next.SubOp = 0
		return History{Cursor: next, UndoStack: []Snapshot{}, RedoStack: append(append([]Snapshot{}, h.RedoStack...), h.Cursor)}
	}
	return h
}

// RedoHistory mirrors redoHistory.
func RedoHistory(h History) History {
	if len(h.RedoStack) == 0 {
		return h
	}
	next := h.RedoStack[len(h.RedoStack)-1]
	return History{
		Cursor:    next,
		UndoStack: append(append([]Snapshot{}, h.UndoStack...), h.Cursor),
		RedoStack: append([]Snapshot{}, h.RedoStack[:len(h.RedoStack)-1]...),
	}
}

func parseKey(key string) (int, int, bool) {
	if !editKey.MatchString(key) {
		return 0, 0, false
	}
	parts := strings.Split(key, ":")
	step, err1 := strconv.Atoi(parts[0])
	subOp, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || key != fmt.Sprintf("%d:%d", step, subOp) {
		return 0, 0, false
	}
	return step, subOp, true
}

// SnapshotAt moves the cursor, mirroring snapshotAt: folding forward keeps
// earlier edits (recording the just-folded sub-op when given), moving back
// drops edits at or after the destination.
func SnapshotAt(previous, next Snapshot, edit *Edit) Snapshot {
	if before(previous, next) {
		edits := make(map[string]Edit, len(previous.Edits)+1)
		for k, e := range previous.Edits {
			edits[k] = e
		}
		if edit != nil {
			edits[fmt.Sprintf("%d:%d", previous.Step, previous.SubOp)] = *edit
		}
		next.Edits = edits
		return next
	}
	edits := make(map[string]Edit, len(previous.Edits))
	for k, e := range previous.Edits {
		if step, subOp, ok := parseKey(k); ok && before(Snapshot{Step: step, SubOp: subOp}, next) {
			edits[k] = e
		}
	}
	next.Edits = edits
	return next
}

// SnapshotAdjustments extracts the committed crease offsets, mirroring
// snapshotAdjustments. Offsets that no longer normalize are dropped, exactly
// like adjustProgram skips invalid entries.
func SnapshotAdjustments(s Snapshot) fold.Adjustments {
	out := make(fold.Adjustments, len(s.Edits))
	for key, edit := range s.Edits {
		if edit.Offset == nil {
			continue
		}
		o := edit.Offset
		if offset, ok := fold.NormalizeOffset(fold.CreaseOffset{AX: o.AX, AY: o.AY, BX: o.BX, BY: o.BY}); ok {
			out[key] = offset
		}
	}
	return out
}

// SnapshotQuality averages the per-crease scores, mirroring
// programFoldQuality: unfold steps and flip ops are not creases and never
// count; sub-ops folded without a recorded score count as perfect.
func SnapshotQuality(steps []fold.FoldStep, s Snapshot) float64 {
	total, count := 0.0, 0
	scores := make(map[string]float64, len(s.Edits))
	for key, edit := range s.Edits {
		scores[key] = edit.Score
	}
	for step, def := range steps {
		if def.Unfold {
			continue
		}
		ops := def.Operations
		if len(ops) == 0 {
			ops = []fold.FoldOperation{def.FoldOperation}
		}
		for subOp, op := range ops {
			if op.Flip {
				continue
			}
			score, ok := scores[fmt.Sprintf("%d:%d", step, subOp)]
			if !ok {
				score = 1
			}
			if score < 0 {
				score = 0
			}
			if score > 1 {
				score = 1
			}
			total += score
			count++
		}
	}
	if count == 0 {
		return 1
	}
	return total / float64(count)
}
