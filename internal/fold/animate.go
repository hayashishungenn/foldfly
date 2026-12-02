package fold

import (
	"fmt"
	"math"
)

// This file ports src/fold/animate.ts: the isometric rotation frames for one
// fold sub-operation, unfold reversal and wing-opening crossfade. Pure
// geometry only; the render layer turns AnimFrames into draw commands.

// AnimFrame is one paper polygon of an animation frame.
type AnimFrame struct {
	Polygon Polygon
	Back    bool
	Opacity float64
}

// ProjectFold rotates a face around a crease with a small isometric depth
// cue, mirroring projectFold. Progress 0 is the identity; progress 1 is the
// mirror image across the crease.
func ProjectFold(point, a, b Point, progress float64, kind string, unfold bool) (Point, error) {
	dx, dy := b.X-a.X, b.Y-a.Y
	length := math.Hypot(dx, dy)
	if length <= 1e-12 {
		return Point{}, fmt.Errorf("折痕两端不能重合")
	}
	ux, uy := dx/length, dy/length
	clamped := math.Max(0, math.Min(1, progress))
	var eased float64
	if clamped < 0.5 {
		eased = 2 * clamped * clamped
	} else {
		eased = 1 - math.Pow(-2*clamped+2, 2)/2
	}
	ease := eased
	if unfold {
		ease = 1 - eased
	}
	theta := math.Pi * ease
	direction := -1.0
	if kind == "valley" {
		direction = 1
	}
	t := (point.X-a.X)*ux + (point.Y-a.Y)*uy
	n := -(point.X-a.X)*uy + (point.Y-a.Y)*ux
	z := n * math.Sin(theta) * direction
	return Point{
		X: a.X + t*ux - n*uy*math.Cos(theta) + z*0.32,
		Y: a.Y + t*uy + n*ux*math.Cos(theta) - z*0.18,
	}, nil
}

// FoldFrameAnim renders one interactive sub-operation at progress in [0, 1],
// mirroring foldFrame: sequential operations share the step's duration, flip
// steps squeeze horizontally, tucks preserve the original stack until the
// flap crosses the crease.
func FoldFrameAnim(state FoldState, sheet Sheet, step FoldStep, progress float64) ([]AnimFrame, error) {
	operations := step.Operations
	if len(operations) == 0 {
		operations = []FoldOperation{step.FoldOperation}
	}
	position := math.Max(0, math.Min(1, progress)) * float64(len(operations))
	index := int(math.Floor(position))
	if index > len(operations)-1 {
		index = len(operations) - 1
	}
	local := position - float64(index)
	current := state
	for i := 0; i < index; i++ {
		single := step
		single.FoldOperation = operations[i]
		single.Operations = nil
		var err error
		if current, err = Apply(current, sheet, single); err != nil {
			return nil, err
		}
	}
	op := operations[index]
	if op.Flip {
		factor := math.Cos(math.Pi * local)
		layers := current.Layers
		if local >= 0.5 {
			reversed := make([]Polygon, len(layers))
			for i, l := range layers {
				reversed[len(layers)-1-i] = l
			}
			layers = reversed
		}
		out := make([]AnimFrame, 0, len(layers))
		for _, p := range layers {
			fp := make(Polygon, 0, len(p))
			for _, v := range p {
				fp = append(fp, Point{X: sheet.Width/2 + (v.X-sheet.Width/2)*factor, Y: v.Y})
			}
			out = append(out, AnimFrame{Polygon: fp, Back: local >= 0.5, Opacity: 1})
		}
		return out, nil
	}
	still, moving, err := SplitFold(current.Layers, groupsOrIdentity(current), sheet, op)
	if err != nil {
		return nil, err
	}
	a, b, err := lineOp(op, sheet)
	if err != nil {
		return nil, err
	}
	fixed := make([]AnimFrame, 0, len(still))
	for _, part := range still {
		fixed = append(fixed, AnimFrame{Polygon: part.polygon, Back: false, Opacity: 1})
	}
	turned := make([]AnimFrame, 0, len(moving))
	for i := len(moving) - 1; i >= 0; i-- {
		fp := make(Polygon, 0, len(moving[i].polygon))
		for _, v := range moving[i].polygon {
			pv, err := ProjectFold(v, a, b, local, op.Kind, false)
			if err != nil {
				return nil, err
			}
			fp = append(fp, pv)
		}
		turned = append(turned, AnimFrame{Polygon: fp, Back: local >= 0.5, Opacity: 1})
	}
	var insertion int
	if op.TuckUnder == nil {
		if op.Kind == "mountain" {
			insertion = 0
		} else {
			insertion = len(fixed)
		}
	} else {
		stillGroups := make([]int, 0, len(still))
		for _, part := range still {
			stillGroups = append(stillGroups, part.group)
		}
		insertion, err = TuckIndex(stillGroups, *op.TuckUnder)
		if err != nil {
			return nil, err
		}
	}
	// Until the flap passes the crease, preserve the original stack.
	// Otherwise a tuck would disappear under its destination before it
	// starts moving.
	if op.TuckUnder != nil && local < 0.5 {
		order := map[int]int{}
		for _, g := range groupsOrIdentity(current) {
			if _, ok := order[g]; !ok {
				order[g] = len(order)
			}
		}
		type ordered struct {
			group int
			frame AnimFrame
		}
		combined := make([]ordered, 0, len(still)+len(moving))
		for _, part := range still {
			combined = append(combined, ordered{part.group, AnimFrame{Polygon: part.polygon, Back: false, Opacity: 1}})
		}
		for _, part := range moving {
			fp := make(Polygon, 0, len(part.polygon))
			for _, v := range part.polygon {
				pv, err := ProjectFold(v, a, b, local, op.Kind, false)
				if err != nil {
					return nil, err
				}
				fp = append(fp, pv)
			}
			combined = append(combined, ordered{part.group, AnimFrame{Polygon: fp, Back: false, Opacity: 1}})
		}
		for i := 1; i < len(combined); i++ {
			for j := i; j > 0; j-- {
				oi, oj := order[combined[j].group], order[combined[j-1].group]
				if oi >= oj {
					break
				}
				combined[j], combined[j-1] = combined[j-1], combined[j]
			}
		}
		out := make([]AnimFrame, 0, len(combined))
		for _, item := range combined {
			out = append(out, item.frame)
		}
		return out, nil
	}
	out := make([]AnimFrame, 0, len(fixed)+len(turned))
	out = append(out, fixed[:insertion]...)
	out = append(out, turned...)
	out = append(out, fixed[insertion:]...)
	return out, nil
}

// UnfoldFrameAnim reverses the actual preceding fold, mirroring unfoldFrame.
func UnfoldFrameAnim(beforeFold FoldState, sheet Sheet, step FoldStep, progress float64) ([]AnimFrame, error) {
	return FoldFrameAnim(beforeFold, sheet, step, 1-math.Max(0, math.Min(1, progress)))
}

// WingOpeningFrameAnim crossfades to the opened-wing projection after the
// crease animation, mirroring wingOpeningFrame. Opened is the replay's
// wingLayers projection; opacity filters (opacity > 0) match the TS filter.
func WingOpeningFrameAnim(state FoldState, sheet Sheet, step FoldStep, opened []Polygon, progress float64) ([]AnimFrame, error) {
	p := math.Max(0, math.Min(1, progress))
	const foldEnd = 0.65
	if p <= foldEnd {
		return FoldFrameAnim(state, sheet, step, p/foldEnd)
	}
	t := (p - foldEnd) / (1 - foldEnd)
	ease := t * t * (3 - 2*t)
	folded, err := FoldFrameAnim(state, sheet, step, 1)
	if err != nil {
		return nil, err
	}
	out := make([]AnimFrame, 0, len(folded)+len(opened))
	for _, f := range folded {
		f.Opacity = 1 - ease
		if f.Opacity > 0 {
			out = append(out, f)
		}
	}
	for i, poly := range opened {
		if ease > 0 {
			out = append(out, AnimFrame{Polygon: poly, Back: i%2 == 1, Opacity: ease})
		}
	}
	return out, nil
}
