//go:build js && wasm

package main

import (
	"strings"
	"syscall/js"

	"foldfly/internal/fold"
	"foldfly/internal/game/draft"
	"foldfly/internal/render2d"
)

// Fold hand-drag (TS main.ts:918-1012 parity): press the highlighted handle,
// pull toward the gold target, release to commit the sub-step. The landing
// miss enters the true geometry through OffsetFromMiss and the release
// accuracy feeds the crease score; flips and unfolds never score.

// foldDragTargetNow resolves the live drag target, or nil when no manual
// drag may start (wrong stage/mode, finished program, scrubbed preview,
// or an animation already running).
func (c *controller) foldDragTargetNow() (*fold.InteractiveTarget, []fold.FoldStep) {
	if c.stage != "fold" || c.foldAnimating || c.autoFold || c.foldDragOn || !c.manualMode || c.foldProgress > 0 {
		return nil, nil
	}
	program, err := c.foldProgram()
	if err != nil {
		return nil, nil
	}
	cursor := c.foldCursor(len(program))
	if cursor.Step >= len(program) {
		return nil, nil
	}
	target, err := fold.ResolveInteractiveTarget(c.sheet(), program, cursor)
	if err != nil || target == nil {
		return nil, nil
	}
	return target, program
}

// foldPointerSheet maps a pointer event onto sheet coordinates. Presses that
// did not land on the fold canvas are rejected, mirroring the TS canvas
// binding (with pointer capture the canvas stays the target mid-gesture).
func (c *controller) foldPointerSheet(e js.Value) (fold.Point, bool) {
	target, good := safe(func() js.Value { return e.Get("target") })
	if !good || !target.Truthy() {
		return fold.Point{}, false
	}
	hit, good := safe(func() js.Value { return target.Call("closest", "#fold-step") })
	if !good || !hit.Truthy() {
		return fold.Point{}, false
	}
	node, good := safe(func() js.Value { return c.bridge.Document().Call("getElementById", "fold-step") })
	if !good || !node.Truthy() {
		return fold.Point{}, false
	}
	rect, good := safe(func() js.Value { return node.Call("getBoundingClientRect") })
	if !good {
		return fold.Point{}, false
	}
	width, height := rect.Get("width").Float(), rect.Get("height").Float()
	if width <= 0 || height <= 0 {
		return fold.Point{}, false
	}
	clientX, clientY := e.Get("clientX").Float(), e.Get("clientY").Float()
	x := (clientX - rect.Get("left").Float()) * 960 / width
	y := (clientY - rect.Get("top").Float()) * 600 / height
	sheet := c.sheet()
	scale, ox, oy := render2d.FoldViewport(render2d.Sheet{Width: sheet.Width, Height: sheet.Height})
	if scale <= 0 {
		return fold.Point{}, false
	}
	return fold.Point{X: (x - ox) / scale, Y: (y - oy) / scale}, true
}

func foldPointerID(e js.Value) int {
	v, ok := safe(func() js.Value { return e.Get("pointerId") })
	if !ok || v.Type() != js.TypeNumber {
		return 0
	}
	return v.Int()
}

// reducedMotion mirrors the TS reduced media query: animations collapse to
// zero duration for users who asked for less motion.
func reducedMotion() bool {
	v, ok := safe(func() js.Value {
		return js.Global().Call("matchMedia", "(prefers-reduced-motion: reduce)").Get("matches")
	})
	return ok && v.Truthy()
}

// animateFoldProgress tweens the intra-step progress and runs done, mirroring
// the TS snap/revert rAF ticks (180ms snap, 150ms revert, zero under reduced
// motion). Frames render through draw; the caller commits in done.
func (c *controller) animateFoldProgress(from, to float64, durMs float64, done func()) {
	if reducedMotion() || durMs <= 0 {
		c.foldProgress = to
		c.draw()
		done()
		return
	}
	var raf js.Func
	start := -1.0
	raf = js.FuncOf(func(this js.Value, args []js.Value) any {
		defer func() { _ = recover() }()
		now := args[0].Float()
		if start < 0 {
			start = now
		}
		k := (now - start) / durMs
		if k >= 1 {
			c.foldProgress = to
			c.draw()
			raf.Release()
			done()
			return nil
		}
		c.foldProgress = from + (to-from)*k
		c.draw()
		js.Global().Call("requestAnimationFrame", raf)
		return nil
	})
	js.Global().Call("requestAnimationFrame", raf)
}

func (c *controller) foldDown(e js.Value) {
	target, program := c.foldDragTargetNow()
	if target == nil {
		return
	}
	pt, ok := c.foldPointerSheet(e)
	if !ok || !fold.IsGrabHit(target, pt) {
		return
	}
	// Pointer contact unlocks the audio context (TS canvas parity).
	c.sound.apply(c.sound.ctl.Activate())
	id := foldPointerID(e)
	c.foldDragOn, c.foldDragID = true, id
	c.foldDragStart, c.foldDragTarget, c.foldDragProgram = pt, target, program
	c.setDisabled("#fold-preview", true)
	c.dragStatus, c.foldProgress = fold.DragDragging, 0
	safe(func() js.Value {
		if node, ok := c.query("#fold-step"); ok && node.Truthy() {
			node.Call("setPointerCapture", id)
		}
		return js.Undefined()
	})
	c.syncFoldCanvasClass()
	c.draw()
}

func (c *controller) foldMove(e js.Value) {
	if !c.foldDragOn || c.foldDragTarget == nil || foldPointerID(e) != c.foldDragID {
		return
	}
	pt, ok := c.foldPointerSheet(e)
	if !ok {
		return
	}
	ev := fold.EvaluateDrag(c.foldDragTarget, c.foldDragStart, pt)
	c.foldProgress, c.dragStatus = ev.Progress, ev.Status
	c.draw()
}

func (c *controller) foldUp(e js.Value, cancelled bool) {
	if !c.foldDragOn || c.foldDragTarget == nil || foldPointerID(e) != c.foldDragID {
		return
	}
	target := c.foldDragTarget
	c.foldDragOn, c.foldDragTarget = false, nil
	c.setDisabled("#fold-preview", false)
	// An off-canvas release has no landing point: evaluate at the press so
	// the gesture reverts instead of throwing a phantom commit.
	pt, ok := c.foldPointerSheet(e)
	if !ok {
		pt = c.foldDragStart
	}
	var ev fold.DragEvaluation
	if !cancelled {
		ev = fold.EvaluateDrag(target, c.foldDragStart, pt)
	}
	if !cancelled && ev.ShouldCommit {
		c.commitFoldDrag(target, pt, ev.Progress)
		return
	}
	status := fold.DragIdle
	if ev.Status == fold.DragWrongDirection {
		status = fold.DragWrongDirection
	}
	from := c.foldProgress
	dur := 150.0
	// TS revert parity: an untouched press snaps back instantly.
	if reducedMotion() || from < 0.02 {
		dur = 0
	}
	c.animateFoldProgress(from, 0, dur, func() {
		c.dragStatus, c.foldProgress = status, 0
		c.draw()
	})
}

// foldKeyDown implements keyboard scored folding (taskbook C01): Tab-focus
// the fold canvas, arrow keys move the virtual grab point by one snap step
// toward the target, Enter commits through the same offset/score path as a
// pointer release, Escape reverts. Ctrl+Z / Ctrl+Shift+Z (and Ctrl+Y) drive
// the workshop undo/redo stacks from the keyboard.
func (c *controller) foldKeyDown(e js.Value) {
	key := c.docString(func() js.Value { return e.Get("key") })
	if key == "" {
		return
	}
	ctrl := e.Get("ctrlKey")
	meta := e.Get("metaKey")
	modifier := ctrl.Truthy() || meta.Truthy()
	if modifier && (key == "z" || key == "Z" || key == "y" || key == "Y") {
		if c.stage != "fold" {
			return
		}
		safe(func() js.Value { return e.Call("preventDefault") })
		redo := key == "y" || key == "Y" || strings.EqualFold(key, "z") && e.Get("shiftKey").Truthy()
		if redo {
			c.action("fold-redo", e)
		} else {
			c.action("fold-back", e)
		}
		return
	}
	if c.stage != "fold" || c.foldAnimating || c.autoFold {
		return
	}
	// Start a keyboard drag on first arrow/Enter when the canvas (or the
	// keyboard grip) is the focus owner; otherwise keys belong to the page.
	target := c.foldKeyTarget
	if !c.foldKeyOn {
		hit, good := c.closest(e.Get("target"), "#fold-step")
		if !good || !hit.Truthy() {
			active, good := safe(func() js.Value { return c.bridge.Document().Get("activeElement") })
			if !good || !active.Truthy() || active.Get("id").String() != "fold-step" {
				return
			}
		}
		t, program := c.foldDragTargetNow()
		if t == nil {
			return
		}
		target, program = t, program
		c.foldKeyOn, c.foldKeyTarget, c.foldKeyProgram = true, t, program
		c.foldKeyPoint = t.GrabPoint
		c.foldDragStart, c.foldDragTarget, c.foldDragProgram = t.GrabPoint, t, program
		c.foldDragOn = true
		c.dragStatus, c.foldProgress = fold.DragDragging, 0
	}
	step := target.SnapDistance
	if step <= 0 {
		step = 0.02
	}
	move := func(dx, dy float64) {
		c.foldKeyPoint = fold.Point{X: c.foldKeyPoint.X + dx, Y: c.foldKeyPoint.Y + dy}
		ev := fold.EvaluateDrag(target, target.GrabPoint, c.foldKeyPoint)
		c.foldProgress, c.dragStatus = ev.Progress, ev.Status
		c.draw()
	}
	switch key {
	case "ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown":
		safe(func() js.Value { return e.Call("preventDefault") })
		dx, dy := 0.0, 0.0
		switch key {
		case "ArrowLeft":
			dx = -step
		case "ArrowRight":
			dx = step
		case "ArrowUp":
			dy = -step
		case "ArrowDown":
			dy = step
		}
		move(dx, dy)
	case "Enter":
		safe(func() js.Value { return e.Call("preventDefault") })
		pt := c.foldKeyPoint
		c.foldKeyOn, c.foldKeyTarget, c.foldKeyProgram = false, nil, nil
		c.foldDragTarget, c.foldDragProgram = target, c.foldKeyProgram
		c.foldDragStart = target.GrabPoint
		c.foldDragOn = true
		ev := fold.EvaluateDrag(target, target.GrabPoint, pt)
		_ = ev
		c.commitFoldDrag(target, pt, ev.Progress)
	case "Escape":
		safe(func() js.Value { return e.Call("preventDefault") })
		c.foldKeyOn, c.foldKeyTarget, c.foldKeyProgram = false, nil, nil
		c.foldDragOn, c.foldDragTarget, c.foldDragProgram = false, nil, nil
		from := c.foldProgress
		c.animateFoldProgress(from, 0, 150, func() {
			c.dragStatus, c.foldProgress = fold.DragIdle, 0
			c.draw()
		})
	}
}

// commitFoldDrag snaps the gesture home and records it, mirroring the TS
// endDrag commit (main.ts:959-989): the miss becomes a crease offset through
// OffsetFromMiss, the score comes from FoldAccuracy, and a conflicting offset
// retries score-only inside commitWorkshopFold's replay preflight.
func (c *controller) commitFoldDrag(target *fold.InteractiveTarget, pt fold.Point, progress float64) {
	c.foldAnimating = true
	c.render()
	c.animateFoldProgress(progress, 1, 180, func() {
		c.sound.apply(c.sound.ctl.Fold())
		var edit *draft.Edit
		if !target.IsFlip && !target.IsUnfold {
			edit = &draft.Edit{Score: fold.FoldAccuracy(target, c.foldDragStart, pt)}
			dx, dy := pt.X-target.TargetPoint.X, pt.Y-target.TargetPoint.Y
			if _, offset, ok := fold.OffsetFromMiss(c.sheet(), target.Step, target.SubOp,
				fold.CreaseOffset{AX: dx, AY: dy, BX: dx, BY: dy}); ok {
				edit.Offset = &draft.Offset{AX: offset.AX, AY: offset.AY, BX: offset.BX, BY: offset.BY}
			}
		}
		// TS advances from the live cursor; it cannot move mid-drag (every
		// commit path is locked by foldAnimating), so this equals the drag
		// cursor by construction.
		live := c.foldHistory.Cursor
		next := draft.Snapshot{Step: live.Step + 1}
		if c.foldDragProgram != nil {
			ns, no := draft.NextCursor(live.Step, live.SubOp, c.foldDragProgram)
			next = draft.Snapshot{Step: ns, SubOp: no}
		}
		c.foldDragProgram = nil
		c.commitWorkshopFold(next, edit)
		c.foldProgress, c.foldHint, c.dragStatus = 0, false, fold.DragIdle
		c.foldAnimating = false
		c.render()
	})
}
