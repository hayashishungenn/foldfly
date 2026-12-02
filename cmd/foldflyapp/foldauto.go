//go:build js && wasm

package main

import (
	"syscall/js"

	"foldfly/internal/fold"
	"foldfly/internal/game/draft"
)

// Auto-demo loop (C-8, TS main.ts:1073/1093-1104/1854-1894 parity): the #auto
// button toggles a chain of animated single steps, each committing through
// the same replay-preflight path as a hand drag but without an edit (auto
// ticks never score). Whole-step ticks animate from sub-op 0 exactly like
// the TS forceFullStepAnim frames; mid-step ticks (subOp > 0) animate the
// remaining sub-op only.

// stopAutoFold drops the loop without disturbing a running animation,
// mirroring the TS back/redo/hint/mode/jump/finish handlers (main.ts:1015+
// all assign auto=false; the stale 250ms timer then no-ops on its
// auto&&stage guard, cleared here as well so no callback lingers).
func (c *controller) stopAutoFold() {
	c.autoFold = false
	c.clearAutoTimer()
}

// clearAutoTimer cancels the pending chain tick, if any.
func (c *controller) clearAutoTimer() {
	if !c.autoTimerOn {
		return
	}
	c.autoTimerOn = false
	id := c.autoTimerID
	safe(func() js.Value {
		js.Global().Call("clearTimeout", id)
		return js.Undefined()
	})
	c.autoTimerFn.Release()
}

// scheduleAutoAdvance chains the next loop tick 250ms out (TS 1887 parity).
// The callback holds the only reference to its js.Func until the next
// schedule/clear releases it, so a fired tick never releases itself.
func (c *controller) scheduleAutoAdvance() {
	c.clearAutoTimer()
	fn := js.FuncOf(func(this js.Value, args []js.Value) any {
		defer func() { _ = recover() }()
		c.autoTimerOn = false
		if c.autoFold && c.stage == "fold" {
			c.advanceFold()
		}
		return nil
	})
	v, ok := safe(func() js.Value { return js.Global().Call("setTimeout", fn, 250) })
	if !ok {
		fn.Release()
		return
	}
	c.autoTimerFn, c.autoTimerID, c.autoTimerOn = fn, v.Int(), true
}

// advanceFold plays one animated step and reschedules while the loop runs,
// mirroring TS advance (main.ts:1854): anything committed while it runs is
// locked by foldAnimating, so the live cursor cannot move mid-tick.
func (c *controller) advanceFold() {
	c.clearAutoTimer()
	if c.foldAnimating {
		return
	}
	c.sound.apply(c.sound.ctl.Activate())
	program, err := c.foldProgram()
	if err != nil {
		return
	}
	cursor := c.foldCursor(len(program))
	if cursor.Step >= len(program) {
		c.autoFold = false
		c.render()
		return
	}
	single := cursor.SubOp > 0
	c.foldForceFull = !single
	c.foldAnimating = true
	c.render()
	dur := 800.0
	if single {
		dur = 500.0
	}
	c.animateFoldProgress(0, 1, dur, func() {
		c.sound.apply(c.sound.ctl.Fold())
		live := c.foldHistory.Cursor
		var next draft.Snapshot
		if single {
			ns, no := draft.NextCursor(live.Step, live.SubOp, program)
			next = draft.Snapshot{Step: ns, SubOp: no}
		} else {
			next = draft.Snapshot{Step: live.Step + 1}
		}
		c.foldForceFull = false
		c.commitWorkshopFold(next, nil)
		if c.foldCursor(len(program)).Step >= len(program) {
			c.autoFold = false
		}
		c.foldProgress, c.foldHint, c.dragStatus = 0, false, fold.DragIdle
		c.foldAnimating = false
		c.render()
		if c.autoFold && c.stage == "fold" && c.foldCursor(len(program)).Step < len(program) {
			c.scheduleAutoAdvance()
		}
	})
}
