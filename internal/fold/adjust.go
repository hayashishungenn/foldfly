package fold

import (
	"fmt"
	"math"
)

// CreaseOffset is a normalized crease-endpoint shift (fractions of the sheet
// width/height), mirroring CreaseOffset in src/fold/adjustments.ts. Hand-fold
// landing deviations enter the true geometry through these offsets, never as
// a score multiplier.
type CreaseOffset struct {
	AX float64
	AY float64
	BX float64
	BY float64
}

// Adjustments maps "step:subOp" to a crease offset, mirroring FoldAdjustments.
type Adjustments map[string]CreaseOffset

// MaxCreaseOffset mirrors MAX_CREASE_OFFSET: about 4% of the paper width.
// Anything larger is rejected, never silently applied.
const MaxCreaseOffset = 0.04

// AdjustmentKey builds the "step:subOp" map key.
func AdjustmentKey(step, subOp int) string {
	return fmt.Sprintf("%d:%d", step, subOp)
}

// NormalizeOffset validates an offset, mirroring normalizeOffset: non-finite
// or over-limit entries are dropped, all-negligible entries are no-ops.
func NormalizeOffset(o CreaseOffset) (CreaseOffset, bool) {
	values := []float64{o.AX, o.AY, o.BX, o.BY}
	for _, v := range values {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return CreaseOffset{}, false
		}
		if math.Abs(v) > MaxCreaseOffset+EPS_MATCH {
			return CreaseOffset{}, false
		}
	}
	negligible := true
	for _, v := range values {
		if math.Abs(v) >= EPS_MATCH {
			negligible = false
			break
		}
	}
	if negligible {
		return CreaseOffset{}, false
	}
	return o, true
}

func shiftPoint(p FoldPoint, dx, dy float64) FoldPoint {
	if p.Tuple != nil {
		out := make([]float64, len(p.Tuple))
		copy(out, p.Tuple)
		if len(out) > 0 {
			out[0] += dx
		}
		if len(out) > 1 {
			out[1] += dy
		}
		p.Tuple = out
		return p
	}
	if p.Bisector != nil {
		b := *p.Bisector
		b.Vertex = shiftPoint(b.Vertex, dx, dy)
		b.Through = shiftPoint(b.Through, dx, dy)
		b.Other = shiftPoint(b.Other, dx, dy)
		p.Bisector = &b
		return p
	}
	if p.Affine != nil {
		a := *p.Affine
		// TS parity (adjustments.ts shiftPoint): the affine form shifts the
		// width coefficient only; dy is dropped and the offset is preserved.
		a.X[0] += dx
		p.Affine = &a
		return p
	}
	return p
}

func shiftOp(op FoldOperation, o CreaseOffset) FoldOperation {
	op.A = shiftPoint(op.A, o.AX, o.AY)
	op.B = shiftPoint(op.B, o.BX, o.BY)
	return op
}

func stepOps(step FoldStep) []FoldOperation {
	if len(step.Operations) > 0 {
		return step.Operations
	}
	return []FoldOperation{step.FoldOperation}
}

// AdjustProgram returns a copy of the program with committed offsets applied,
// mirroring adjustProgram: steps without a valid offset keep their exact
// value, and a program with no applicable offset is returned as-is.
func AdjustProgram(program []FoldStep, adjustments Adjustments) []FoldStep {
	if len(adjustments) == 0 {
		return program
	}
	anyApplied := false
	out := make([]FoldStep, len(program))
	for index, step := range program {
		ops := stepOps(step)
		changed := false
		nextOps := make([]FoldOperation, len(ops))
		for subOp, op := range ops {
			raw, ok := adjustments[AdjustmentKey(index, subOp)]
			offset, valid := NormalizeOffset(raw)
			if !ok || !valid {
				nextOps[subOp] = op
				continue
			}
			changed = true
			nextOps[subOp] = shiftOp(op, offset)
		}
		if !changed {
			out[index] = step
			continue
		}
		anyApplied = true
		next := step
		if len(step.Operations) > 0 {
			next.Operations = nextOps
		} else {
			next.FoldOperation = nextOps[0]
		}
		out[index] = next
	}
	if !anyApplied {
		return program
	}
	return out
}

// OffsetFromMiss converts a landing miss (metres on the sheet) into a
// normalized offset, mirroring offsetFromMiss: overshoot is clamped to the
// limit (still true geometry, never a score penalty).
func OffsetFromMiss(sheet Sheet, step, subOp int, miss CreaseOffset) (string, CreaseOffset, bool) {
	clamp := func(v, span float64) float64 {
		// TS parity: no zero-span guard. v/0 overflows to ±Inf (clamped to
		// the limit) and 0/0 is NaN (rejected by NormalizeOffset), exactly
		// like Math.max(-MAX, Math.min(MAX, v / span)).
		return math.Max(-MaxCreaseOffset, math.Min(MaxCreaseOffset, v/span))
	}
	offset, ok := NormalizeOffset(CreaseOffset{
		AX: clamp(miss.AX, sheet.Width), AY: clamp(miss.AY, sheet.Height),
		BX: clamp(miss.BX, sheet.Width), BY: clamp(miss.BY, sheet.Height),
	})
	if !ok {
		return "", CreaseOffset{}, false
	}
	return AdjustmentKey(step, subOp), offset, true
}
