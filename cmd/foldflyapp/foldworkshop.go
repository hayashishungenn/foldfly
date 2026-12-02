//go:build js && wasm

package main

import (
	"fmt"
	"syscall/js"

	"foldfly/internal/fold"
	"foldfly/internal/game"
	"foldfly/internal/game/draft"
	"foldfly/internal/render2d"
)

// This file owns the fold-workshop live state (C-7/C-8/C-11): draft
// persistence, the commit path with replay preflight, the adjusted program,
// animation frames and the manual-drag interaction input. Geometry stays in
// the pure fold/draft packages; this file only coordinates storage and state.

// jsStorage adapts localStorage to the DOM-free game.Storage contract.
func (c *controller) jsStorage() game.Storage {
	return game.FuncStorage{
		GetFunc: func(key string) string { return c.storageGet(key) },
		SetFunc: func(key, value string) error {
			if !c.storageSet(key, value) {
				return game.ErrNoStorage
			}
			return nil
		},
		DeleteFunc: func(key string) error {
			_, ok := safe(func() js.Value {
				c.bridge.Global().Get("localStorage").Call("removeItem", key)
				return js.Undefined()
			})
			if !ok {
				return game.ErrNoStorage
			}
			return nil
		},
	}
}

// loadWorkshopDraft restores the last comparable draft at startup. Drafts
// from another engine generation stay readable in storage but never drive
// the stage (TS decodeWorkshopDraft null parity).
func (c *controller) loadWorkshopDraft() {
	_, d, info, ok := draft.LoadFrom(c.jsStorage())
	if !ok || info == nil || info.Invalid || !info.Archive.Comparable {
		return
	}
	cp := d
	c.savedDraft = &cp
}

// saveWorkshopProgress persists the live history, mirroring
// saveWorkshopProgress (TS main.ts:350). The flag feeds the paper-stage
// "browser cannot save" notice.
func (c *controller) saveWorkshopProgress() {
	d := draft.WorkshopDraft{
		Paper: c.paper, Gsm: float64(c.gsm), Grade: c.grade, Plane: c.plane,
		Angle: c.angle, Speed: c.speed, Challenge: c.freeChallenge,
		ManualMode: c.manualMode, History: c.foldHistory,
	}
	res := draft.Save(c.jsStorage(), d)
	c.workshopDraftSaved = res.Err == nil && res.Wrote
	if c.workshopDraftSaved {
		cp := d
		c.savedDraft = &cp
	}
}

// commitWorkshopFold advances the cursor, mirroring commitWorkshopFold (TS
// main.ts:360): the new cursor keeps earlier edits (recording the just-folded
// sub-op when given), and a drag offset that conflicts with a later fold is
// retried as score-only after a full-program replay preflight.
func (c *controller) commitWorkshopFold(next draft.Snapshot, edit *draft.Edit) {
	snapshot := draft.SnapshotAt(c.foldHistory.Cursor, next, edit)
	if edit != nil && edit.Offset != nil {
		program, err := c.foldProgramWith(mergeAdjustments(c.linkAdjustments, draft.SnapshotAdjustments(snapshot)))
		if err == nil {
			if _, err := fold.Replay(c.sheet(), len(program), program); err != nil {
				snapshot = draft.SnapshotAt(c.foldHistory.Cursor, next, &draft.Edit{Score: edit.Score})
			}
		} else {
			snapshot = draft.SnapshotAt(c.foldHistory.Cursor, next, &draft.Edit{Score: edit.Score})
		}
	}
	c.foldHistory = draft.PushHistory(c.foldHistory, snapshot)
	c.saveWorkshopProgress()
}

// mergeAdjustments layers committed cursor offsets over the share-link base:
// the hand-fold wins on key conflicts, the link survives everywhere else.
func mergeAdjustments(base, over fold.Adjustments) fold.Adjustments {
	if len(base) == 0 && len(over) == 0 {
		return nil
	}
	out := make(fold.Adjustments, len(base)+len(over))
	for key, offset := range base {
		out[key] = offset
	}
	for key, offset := range over {
		out[key] = offset
	}
	return out
}

// foldProgramWith builds the program folded in the fold stage. A loaded
// hangar custom in free flight flies its own stored adjustments; every other
// entry folds the preset program with the given adjustments (official matches
// and career challenges pass nil: untouched presets).
func (c *controller) foldProgramWith(adjustments fold.Adjustments) ([]fold.FoldStep, error) {
	if c.custom != nil && c.comp == nil && c.activeChallenge == "" {
		version, ok := customVersion(*c.custom)
		if !ok {
			return nil, fmt.Errorf("invalid custom plane version")
		}
		steps := designSteps(customDesign(*c.custom))
		if len(steps) == 0 {
			return nil, fmt.Errorf("unknown plane %s", c.plane)
		}
		return fold.AdjustProgram(steps, versionAdjustments(version)), nil
	}
	programs, err := fold.AllPlaneSteps()
	if err != nil || len(programs[c.plane]) == 0 {
		return nil, fmt.Errorf("unknown plane %s", c.plane)
	}
	return fold.AdjustProgram(programs[c.plane], adjustments), nil
}

// foldProgram is the live program: preset steps with the share-link base plus
// the cursor's committed offsets, customs with their stored adjustments,
// official/career untouched. It mirrors TS usesWorkshopFolds/currentFoldProgram
// while keeping Go's link base.
func (c *controller) foldProgram() ([]fold.FoldStep, error) {
	var adjustments fold.Adjustments
	if c.comp == nil && c.activeChallenge == "" && c.custom == nil {
		adjustments = mergeAdjustments(c.linkAdjustments, draft.SnapshotAdjustments(c.foldHistory.Cursor))
	}
	return c.foldProgramWith(adjustments)
}

// foldCursor clamps the live cursor onto the program. StateAtCursor tolerates
// the rest (sub-op overflow folds what exists, negatives hold the boundary).
func (c *controller) foldCursor(n int) fold.Cursor {
	step := c.foldHistory.Cursor.Step
	if step < 0 {
		step = 0
	}
	if step > n {
		step = n
	}
	sub := c.foldHistory.Cursor.SubOp
	if step == n || sub < 0 {
		sub = 0
	}
	return fold.Cursor{Step: step, SubOp: sub}
}

// foldAnimFrames renders the intra-step animation at the live progress,
// mirroring TS interactiveFoldFrame: unfold steps reverse the preceding fold,
// wing-opening steps crossfade to the opened projection, plain steps rotate
// the moving faces. Progress 0 (or a finished program) needs no frames.
func (c *controller) foldAnimFrames(program []fold.FoldStep, cursor fold.Cursor) []render2d.FoldFrame {
	if c.foldProgress <= 0 || cursor.Step >= len(program) {
		return nil
	}
	stepDef := program[cursor.Step]
	toFrames := func(frames []fold.AnimFrame) []render2d.FoldFrame {
		out := make([]render2d.FoldFrame, 0, len(frames))
		for _, f := range frames {
			pts := make([]render2d.Point, 0, len(f.Polygon))
			for _, v := range f.Polygon {
				pts = append(pts, render2d.Point{X: v.X, Y: v.Y})
			}
			out = append(out, render2d.FoldFrame{Points: pts, Back: f.Back, Opacity: f.Opacity})
		}
		return out
	}
	if stepDef.Unfold && cursor.Step > 0 {
		before, err := fold.Replay(c.sheet(), cursor.Step-1, program)
		if err != nil {
			return nil
		}
		frames, err := fold.UnfoldFrameAnim(before, c.sheet(), program[cursor.Step-1], c.foldProgress)
		if err != nil {
			return nil
		}
		return toFrames(frames)
	}
	state, err := fold.StateAtCursor(c.sheet(), program, cursor)
	if err != nil {
		return nil
	}
	ops := stepDef.Operations
	if len(ops) == 0 {
		ops = []fold.FoldOperation{stepDef.FoldOperation}
	}
	sub := cursor.SubOp
	if c.foldForceFull {
		sub = 0
	}
	if sub < 0 {
		sub = 0
	}
	if sub > len(ops)-1 {
		sub = len(ops) - 1
	}
	single := stepDef
	single.FoldOperation = ops[sub]
	single.Operations = nil
	if stepDef.OpenToStep != nil && sub == len(ops)-1 {
		if opened, err := fold.Replay(c.sheet(), cursor.Step+1, program); err == nil && len(opened.WingLayers) > 0 {
			if frames, err := fold.WingOpeningFrameAnim(state, c.sheet(), single, opened.WingLayers, c.foldProgress); err == nil {
				return toFrames(frames)
			}
		}
	}
	frames, err := fold.FoldFrameAnim(state, c.sheet(), single, c.foldProgress)
	if err != nil {
		return nil
	}
	return toFrames(frames)
}

// syncFoldCanvasClass mirrors the TS canvas class wiring: the fold canvas
// carries .interactive-fold (grab cursor + touch-action) exactly while a
// manual drag can start, and .dragging while one is in flight.
func (c *controller) syncFoldCanvasClass() {
	node, ok := c.query("#fold-step")
	if !ok || !node.Truthy() {
		return
	}
	n := 0
	manual := c.manualMode
	if program, err := c.foldProgram(); err == nil {
		n = len(program)
		manual = manual && c.foldCursor(n).Step < n
	}
	dragging := c.dragStatus == fold.DragDragging
	safe(func() js.Value {
		classes := node.Get("classList")
		classes.Call("toggle", "interactive-fold", manual)
		classes.Call("toggle", "dragging", dragging)
		return js.Undefined()
	})
}
func (c *controller) foldInteraction(program []fold.FoldStep, cursor fold.Cursor) *render2d.FoldInteraction {
	// TS drawFold parity (main.ts:1896): the target resolves whenever the
	// folded view is mid-program, independent of the manual mode; the mode
	// (plus the auto full-step flag) only flips the Manual marker.
	if cursor.Step >= len(program) {
		return nil
	}
	target, err := fold.ResolveInteractiveTarget(c.sheet(), program, fold.Cursor{Step: cursor.Step, SubOp: cursor.SubOp})
	if err != nil || target == nil {
		return nil
	}
	moving := make([]render2d.FoldLayer, 0, len(target.Moving))
	for _, poly := range target.Moving {
		pts := make([]render2d.Point, 0, len(poly))
		for _, v := range poly {
			pts = append(pts, render2d.Point{X: v.X, Y: v.Y})
		}
		moving = append(moving, render2d.FoldLayer{Points: pts})
	}
	return &render2d.FoldInteraction{
		Manual: c.manualMode && !c.foldForceFull, ShowHint: c.foldHint, DragStatus: string(c.dragStatus),
		Target: &render2d.FoldInteractionTarget{
			Kind:        target.Kind,
			GrabPoint:   render2d.Point{X: target.GrabPoint.X, Y: target.GrabPoint.Y},
			TargetPoint: render2d.Point{X: target.TargetPoint.X, Y: target.TargetPoint.Y},
			HintText:    target.Hint,
			Moving:      moving,
		},
	}
}
