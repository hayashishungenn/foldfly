package fold

import (
	"fmt"
	"math"
)

// This file ports the pure interaction geometry of src/fold/interact.ts:
// cursor replay, drag-target resolution, grab testing, drag evaluation and
// crease scoring. It stays in the pure fold package (no syscall/js, no DOM)
// so `go test` covers it. Rendering consumes InteractiveTarget through
// internal/render2d; scoring feeds the workshop draft in internal/game/draft.

// Cursor is a position inside a fold program: the step index plus the
// sub-operation inside a multi-operation step.
type Cursor struct {
	Step  int
	SubOp int
}

// CursorsEqual mirrors cursorsEqual.
func CursorsEqual(a, b Cursor) bool { return a.Step == b.Step && a.SubOp == b.SubOp }

// interactStepOps mirrors stepOperations: an unfold step advances as one
// cursor unit even if it carries an operations array.
func interactStepOps(step FoldStep) []FoldOperation {
	if step.Unfold {
		return []FoldOperation{step.FoldOperation}
	}
	if len(step.Operations) > 0 {
		return step.Operations
	}
	return []FoldOperation{step.FoldOperation}
}

// StateAtCursor replays the program to an arbitrary (step, subOp) cursor,
// mirroring stateAtCursor: exact replay at every step boundary, sub-operations
// applied one at a time inside a step. Unfold cursors return the boundary
// state; out-of-range steps clamp.
func StateAtCursor(sheet Sheet, program []FoldStep, cursor Cursor) (FoldState, error) {
	step := cursor.Step
	if step < 0 {
		step = 0
	}
	if step > len(program) {
		step = len(program)
	}
	state, err := Replay(sheet, step, program)
	if err != nil {
		return FoldState{}, err
	}
	if step >= len(program) || cursor.SubOp <= 0 {
		return state, nil
	}
	stepDef := program[step]
	if stepDef.Unfold {
		return state, nil
	}
	ops := interactStepOps(stepDef)
	count := cursor.SubOp
	if count > len(ops) {
		count = len(ops)
	}
	for i := 0; i < count; i++ {
		single := stepDef
		single.FoldOperation = ops[i]
		single.Operations = nil
		if state, err = Apply(state, sheet, single); err != nil {
			return FoldState{}, err
		}
	}
	return state, nil
}

// DragStatus mirrors DragStatus: idle, dragging, snapping or wrong-direction.
type DragStatus string

const (
	DragIdle           DragStatus = "idle"
	DragDragging       DragStatus = "dragging"
	DragSnapping       DragStatus = "snapping"
	DragWrongDirection DragStatus = "wrong-direction"
)

// InteractiveTarget is the purely geometric drag contract for one cursor:
// where the finger starts, where it must land, and the hint naming the move.
// Hint strings are byte-identical to src/fold/interact.ts; translation (and
// the （第 n/N 侧） side-label split) happens at the render layer.
type InteractiveTarget struct {
	Step         int
	SubOp        int
	Op           FoldOperation
	Kind         string
	SubOpCount   int
	IsUnfold     bool
	IsFlip       bool
	IsWingOpen   bool
	CreaseA      Point
	CreaseB      Point
	Moving       []Polygon
	GrabPoint    Point
	TargetPoint  Point
	GrabRadius   float64
	SnapDistance float64
	Hint         string
}

func groupsOrIdentity(state FoldState) []int {
	if len(state.LayerGroups) == len(state.Layers) {
		return state.LayerGroups
	}
	groups := make([]int, len(state.Layers))
	for i := range groups {
		groups[i] = i
	}
	return groups
}

func pointInConvexPolygon(pt Point, poly Polygon) bool {
	if len(poly) < 3 {
		return false
	}
	pos, neg := false, false
	for i := range poly {
		a := poly[i]
		b := poly[(i+1)%len(poly)]
		cross := (b.X-a.X)*(pt.Y-a.Y) - (b.Y-a.Y)*(pt.X-a.X)
		if cross > 1e-7 {
			pos = true
		} else if cross < -1e-7 {
			neg = true
		}
		if pos && neg {
			return false
		}
	}
	return true
}

func distToLine(pt, a, b Point) float64 {
	dx, dy := b.X-a.X, b.Y-a.Y
	length := math.Hypot(dx, dy)
	if length < 1e-12 {
		return math.Hypot(pt.X-a.X, pt.Y-a.Y)
	}
	return math.Abs((pt.X-a.X)*dy-(pt.Y-a.Y)*dx) / length
}

// pickDragHandle mirrors pickDragHandle: the furthest vertex of the moving
// polygons from the crease, with the upper-edge tie-break quirk (averaging
// into the running best when within 1e-6 and strictly higher).
func pickDragHandle(polys []Polygon, a, b Point) Point {
	var best *Point
	bestDist := -1.0
	for _, poly := range polys {
		for _, v := range poly {
			v := v
			d := distToLine(v, a, b)
			if d > bestDist+1e-6 {
				bestDist = d
				cp := v
				best = &cp
			} else if math.Abs(d-bestDist) <= 1e-6 && best != nil && v.Y < best.Y {
				mid := Point{X: (best.X + v.X) / 2, Y: (best.Y + v.Y) / 2}
				best = &mid
			}
		}
	}
	if best != nil {
		return *best
	}
	return Point{X: (a.X + b.X) / 2, Y: (a.Y + b.Y) / 2}
}

// ResolveInteractiveTarget derives the drag target for a cursor, mirroring
// resolveInteractiveTarget. Out-of-range cursors yield (nil, nil): there is
// nothing left to fold.
func ResolveInteractiveTarget(sheet Sheet, program []FoldStep, cursor Cursor) (*InteractiveTarget, error) {
	if cursor.Step < 0 || cursor.Step >= len(program) {
		return nil, nil
	}
	stepDef := program[cursor.Step]
	ops := interactStepOps(stepDef)
	subOp := cursor.SubOp
	if subOp < 0 {
		subOp = 0
	}
	if subOp > len(ops)-1 {
		subOp = len(ops) - 1
	}
	op := ops[subOp]
	grabRadius := math.Max(0.032, math.Min(sheet.Width, sheet.Height)*0.17)

	if op.Flip {
		grab := Point{X: sheet.Width * 0.82, Y: sheet.Height * 0.5}
		target := Point{X: sheet.Width * 0.18, Y: sheet.Height * 0.5}
		current, err := StateAtCursor(sheet, program, cursor)
		if err != nil {
			return nil, err
		}
		return &InteractiveTarget{
			Step: cursor.Step, SubOp: subOp, Op: op, Kind: op.Kind,
			SubOpCount: len(ops), IsFlip: true,
			CreaseA:   Point{X: sheet.Width / 2, Y: 0},
			CreaseB:   Point{X: sheet.Width / 2, Y: sheet.Height},
			Moving:    current.Layers,
			GrabPoint: grab, TargetPoint: target,
			GrabRadius: grabRadius * 1.4, SnapDistance: sheet.Width * 0.2,
			Hint: "水平拖动纸面将整张纸翻面",
		}, nil
	}

	if stepDef.Unfold && cursor.Step > 0 {
		beforePrev, err := Replay(sheet, cursor.Step-1, program)
		if err != nil {
			return nil, err
		}
		prevStep := program[cursor.Step-1]
		prevOps := interactStepOps(prevStep)
		prevOp := prevOps[len(prevOps)-1]
		a, b, err := lineOp(prevOp, sheet)
		if err != nil {
			return nil, err
		}
		still, moving, err := SplitFold(beforePrev.Layers, groupsOrIdentity(beforePrev), sheet, prevOp)
		if err != nil {
			return nil, err
		}
		_ = still
		origPolys := make([]Polygon, 0, len(moving))
		for _, m := range moving {
			origPolys = append(origPolys, m.polygon)
		}
		origHandle := pickDragHandle(origPolys, a, b)
		foldedPolys := make([]Polygon, 0, len(origPolys))
		for _, p := range origPolys {
			fp := make(Polygon, 0, len(p))
			for _, v := range p {
				fp = append(fp, Reflect(v, a, b))
			}
			foldedPolys = append(foldedPolys, fp)
		}
		grab := Reflect(origHandle, a, b)
		travel := math.Max(0.03, math.Hypot(origHandle.X-grab.X, origHandle.Y-grab.Y))
		return &InteractiveTarget{
			Step: cursor.Step, SubOp: 0, Op: prevOp, Kind: prevOp.Kind,
			SubOpCount: 1, IsUnfold: true,
			CreaseA: a, CreaseB: b, Moving: foldedPolys,
			GrabPoint: grab, TargetPoint: origHandle,
			GrabRadius: grabRadius, SnapDistance: travel * 0.25,
			Hint: "拖动折好的纸边向反方向展开",
		}, nil
	}

	current, err := StateAtCursor(sheet, program, Cursor{Step: cursor.Step, SubOp: subOp})
	if err != nil {
		return nil, err
	}
	still, moving, err := SplitFold(current.Layers, groupsOrIdentity(current), sheet, op)
	if err != nil {
		return nil, err
	}
	_ = still
	movingPolys := make([]Polygon, 0, len(moving))
	for _, m := range moving {
		// TS parity (interact.ts:259): keep fragments with at least 3
		// vertices and area above 1e-12 (= EPS_AREA).
		if len(m.polygon) >= 3 && Area(m.polygon) > EPS_AREA {
			movingPolys = append(movingPolys, m.polygon)
		}
	}
	a, b, err := lineOp(op, sheet)
	if err != nil {
		return nil, err
	}
	grab := pickDragHandle(movingPolys, a, b)
	target := Reflect(grab, a, b)
	travel := math.Max(0.03, math.Hypot(target.X-grab.X, target.Y-grab.Y))
	subLabel := ""
	if len(ops) > 1 {
		subLabel = fmt.Sprintf("（第 %d/%d 侧）", subOp+1, len(ops))
	}
	var hint string
	switch {
	case stepDef.OpenToStep != nil && subOp == len(ops)-1:
		hint = "拖动机翼外缘沿折痕折下并展开双翼" + subLabel
	case op.Kind == "mountain":
		hint = "拖动高亮纸边向背面山折对折" + subLabel
	default:
		hint = "拖动高亮纸角/纸边至金色目标点" + subLabel
	}
	return &InteractiveTarget{
		Step: cursor.Step, SubOp: subOp, Op: op, Kind: op.Kind,
		SubOpCount: len(ops), IsWingOpen: stepDef.OpenToStep != nil && subOp == len(ops)-1,
		CreaseA: a, CreaseB: b, Moving: movingPolys,
		GrabPoint: grab, TargetPoint: target,
		GrabRadius: grabRadius, SnapDistance: travel * 0.25,
		Hint: hint,
	}, nil
}

// IsGrabHit mirrors isGrabHit: a press grabs the fold when it lands inside
// the grab radius or anywhere on a moving face.
func IsGrabHit(target *InteractiveTarget, pointer Point) bool {
	if target == nil {
		return false
	}
	if math.Hypot(pointer.X-target.GrabPoint.X, pointer.Y-target.GrabPoint.Y) <= target.GrabRadius {
		return true
	}
	for _, poly := range target.Moving {
		if pointInConvexPolygon(pointer, poly) {
			return true
		}
	}
	return false
}

// DragEvaluation mirrors DragEvaluation.
type DragEvaluation struct {
	Progress     float64
	ShouldCommit bool
	Status       DragStatus
}

// EvaluateDrag maps a pointer drag into normalized progress, snap eligibility
// and wrong-direction feedback, mirroring evaluateDrag exactly.
func EvaluateDrag(target *InteractiveTarget, dragStart, pointer Point) DragEvaluation {
	dx := target.TargetPoint.X - target.GrabPoint.X
	dy := target.TargetPoint.Y - target.GrabPoint.Y
	travel := math.Max(0.02, math.Hypot(dx, dy))
	ux, uy := dx/travel, dy/travel

	mvx := pointer.X - dragStart.X
	mvy := pointer.Y - dragStart.Y
	along := mvx*ux + mvy*uy
	perp := math.Abs(-mvx*uy + mvy*ux)

	rawProgress := along / travel
	distToTarget := math.Hypot(pointer.X-target.TargetPoint.X, pointer.Y-target.TargetPoint.Y)
	directProgress := 1 - distToTarget/travel

	if rawProgress < -0.14 || (along > 0.008 && perp > travel*0.72 && distToTarget > target.SnapDistance*1.6) {
		return DragEvaluation{Progress: 0, ShouldCommit: false, Status: DragWrongDirection}
	}
	progress := math.Max(0, math.Min(1, math.Max(rawProgress, directProgress*0.92)))
	shouldCommit := progress >= 0.68 || distToTarget <= target.SnapDistance
	status := DragDragging
	if shouldCommit {
		status = DragSnapping
	}
	return DragEvaluation{Progress: progress, ShouldCommit: shouldCommit, Status: status}
}

// FoldAccuracy scores one committed drag in [0, 1], mirroring foldAccuracy:
// the release miss normalized by the full travel. Flips and unfolds are not
// creases and never score.
func FoldAccuracy(target *InteractiveTarget, dragStart, pointer Point) float64 {
	ev := EvaluateDrag(target, dragStart, pointer)
	if !ev.ShouldCommit || target.IsFlip || target.IsUnfold {
		return 0
	}
	miss := math.Hypot(pointer.X-target.TargetPoint.X, pointer.Y-target.TargetPoint.Y)
	travel := math.Max(0.02, math.Hypot(target.TargetPoint.X-target.GrabPoint.X, target.TargetPoint.Y-target.GrabPoint.Y))
	return math.Max(0, math.Min(1, 1-miss/travel))
}

// ProgramFoldQuality averages per-crease scores, mirroring
// programFoldQuality: unfold steps and flip ops are not creases and never
// count; sub-ops folded without a recorded score count as perfect. A program
// with no creases scores 1.
func ProgramFoldQuality(program []FoldStep, scores map[string]float64) float64 {
	total, count := 0.0, 0
	for step, def := range program {
		if def.Unfold {
			continue
		}
		for subOp, op := range interactStepOps(def) {
			if op.Flip {
				continue
			}
			score, ok := scores[fmt.Sprintf("%d:%d", step, subOp)]
			if !ok {
				score = 1
			}
			score = math.Max(0, math.Min(1, score))
			total += score
			count++
		}
	}
	if count == 0 {
		return 1
	}
	return total / float64(count)
}
