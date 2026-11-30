package fold

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
)

var (
	errInvalidCrease     = errors.New("折痕两端不能重合")
	errInvalidAngle      = errors.New("旋转角度无效")
	errInvalidWingRoot   = errors.New("无效的翼根")
	errWingCrossesCenter = errors.New("翼面跨过机身中线")
)

// Sheet is a physical paper rectangle in metres.
type Sheet struct {
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// AffinePoint is x = x0*width + x1*height + offsetX.
type AffinePoint struct {
	X      [2]float64 `json:"x"`
	Y      [2]float64 `json:"y"`
	Offset [2]float64 `json:"offset,omitempty"`
}

// BisectorPoint intersects an angle bisector with a horizontal line.
type BisectorPoint struct {
	Vertex  FoldPoint `json:"vertex"`
	Through FoldPoint `json:"through"`
	Other   FoldPoint `json:"other"`
	AtY     float64   `json:"atY"`
}

// FoldPoint covers tuple, affine and bisector forms from types.ts.
type FoldPoint struct {
	Tuple    []float64
	Affine   *AffinePoint
	Bisector *BisectorPoint
}

func (p *FoldPoint) UnmarshalJSON(data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("empty fold point")
	}
	if data[0] == '[' {
		var tuple []float64
		if err := json.Unmarshal(data, &tuple); err != nil {
			return err
		}
		p.Tuple = tuple
		return nil
	}
	var obj struct {
		X        json.RawMessage `json:"x"`
		Y        json.RawMessage `json:"y"`
		Offset   json.RawMessage `json:"offset,omitempty"`
		Bisector *struct {
			Vertex  json.RawMessage `json:"vertex"`
			Through json.RawMessage `json:"through"`
			Other   json.RawMessage `json:"other"`
			AtY     float64         `json:"atY"`
		} `json:"bisector,omitempty"`
	}
	if err := json.Unmarshal(data, &obj); err != nil {
		return err
	}
	if obj.Bisector != nil {
		bp := &BisectorPoint{AtY: obj.Bisector.AtY}
		for _, field := range []struct {
			raw json.RawMessage
			out *FoldPoint
		}{
			{obj.Bisector.Vertex, &bp.Vertex},
			{obj.Bisector.Through, &bp.Through},
			{obj.Bisector.Other, &bp.Other},
		} {
			if err := json.Unmarshal(field.raw, field.out); err != nil {
				return err
			}
		}
		p.Bisector = bp
		return nil
	}
	a := &AffinePoint{}
	for _, field := range []struct {
		raw json.RawMessage
		out *[2]float64
	}{
		{obj.X, &a.X}, {obj.Y, &a.Y},
	} {
		if len(field.raw) == 0 {
			return fmt.Errorf("affine fold point missing component")
		}
		if err := json.Unmarshal(field.raw, field.out); err != nil {
			return err
		}
	}
	if len(obj.Offset) > 0 {
		if err := json.Unmarshal(obj.Offset, &a.Offset); err != nil {
			return err
		}
	}
	p.Affine = a
	return nil
}

func (p FoldPoint) Eval(s Sheet, diagonal bool) (Point, error) {
	if p.Tuple != nil {
		if len(p.Tuple) != 2 {
			return Point{}, fmt.Errorf("fold tuple must have two components")
		}
		y := p.Tuple[1] * s.Height
		if diagonal && p.Tuple[1] > 0 {
			y = s.Width / 2
		}
		return Point{X: p.Tuple[0] * s.Width, Y: y}, nil
	}
	if p.Affine != nil {
		a := p.Affine
		return Point{
			X: a.X[0]*s.Width + a.X[1]*s.Height + a.Offset[0],
			Y: a.Y[0]*s.Width + a.Y[1]*s.Height + a.Offset[1],
		}, nil
	}
	if p.Bisector != nil {
		b := p.Bisector
		v, err := b.Vertex.Eval(s, diagonal)
		if err != nil {
			return Point{}, err
		}
		a, err := b.Through.Eval(s, diagonal)
		if err != nil {
			return Point{}, err
		}
		o, err := b.Other.Eval(s, diagonal)
		if err != nil {
			return Point{}, err
		}
		la := math.Sqrt((a.X-v.X)*(a.X-v.X) + (a.Y-v.Y)*(a.Y-v.Y))
		lb := math.Sqrt((o.X-v.X)*(o.X-v.X) + (o.Y-v.Y)*(o.Y-v.Y))
		if la < 1e-12 || lb < 1e-12 {
			return Point{}, fmt.Errorf("角平分线的射线长度不能为零")
		}
		dx := (a.X-v.X)/la + (o.X-v.X)/lb
		dy := (a.Y-v.Y)/la + (o.Y-v.Y)/lb
		if math.Abs(dy) < EPS_VECTOR {
			return Point{}, fmt.Errorf("角平分线无法与目标水平线相交")
		}
		y := b.AtY * s.Height
		return Point{X: v.X + dx*(y-v.Y)/dy, Y: y}, nil
	}
	return Point{}, fmt.Errorf("empty fold point")
}

// FoldBoundary is an oriented crease; Sign picks the moving half-plane.
type FoldBoundary struct {
	A    FoldPoint `json:"a"`
	B    FoldPoint `json:"b"`
	Sign int       `json:"sign"`
}

// FoldOperation is a single fold inside a step.
type FoldOperation struct {
	FoldBoundary
	Kind      string         `json:"kind"`
	Diagonal  bool           `json:"diagonal,omitempty"`
	Region    []FoldBoundary `json:"region,omitempty"`
	Layer     string         `json:"layer,omitempty"`
	Flip      bool           `json:"flip,omitempty"`
	TuckUnder *int           `json:"tuckUnder,omitempty"`
}

// FoldStep is one instruction and may bundle several simultaneous operations.
type FoldStep struct {
	FoldOperation
	Title        string          `json:"title,omitempty"`
	Description  string          `json:"description,omitempty"`
	I18n         json.RawMessage `json:"i18n,omitempty"`
	Unfold       bool            `json:"unfold,omitempty"`
	UnfoldToStep *int            `json:"unfoldToStep,omitempty"`
	OpenToStep   *int            `json:"openToStep,omitempty"`
	OpenRoot     *FoldBoundary   `json:"openRoot,omitempty"`
	Operations   []FoldOperation `json:"operations,omitempty"`
}

// FoldState is the result of replaying a program to a given step.
type FoldState struct {
	Layers           []Polygon  `json:"layers"`
	LayerGroups      []int      `json:"layerGroups,omitempty"`
	Step             int        `json:"step"`
	FlightLayers     []Polygon  `json:"flightLayers,omitempty"`
	WingLayers       []Polygon  `json:"wingLayers,omitempty"`
	BodySideLayers   []Polygon  `json:"bodySideLayers,omitempty"`
	BodyLayerIndices []int      `json:"bodyLayerIndices,omitempty"`
	BodyAxisX        *float64   `json:"bodyAxisX,omitempty"`
	MassFaces3d      [][]Point3 `json:"massFaces3d,omitempty"`
	ViewFaces3d      [][]Point3 `json:"viewFaces3d,omitempty"`
}

// Line resolves a boundary's normalized endpoints in sheet coordinates.
func Line(step FoldBoundary, s Sheet) (Point, Point, error) {
	return lineBoundary(step, s)
}

// Diagonal is carried on FoldOperation; FoldBoundary alone has no diagonal marker.
func (b FoldBoundary) Diagonal() bool { return false }

func lineOp(step FoldOperation, s Sheet) (Point, Point, error) {
	a, err := step.A.Eval(s, step.Diagonal)
	if err != nil {
		return Point{}, Point{}, err
	}
	b, err := step.B.Eval(s, step.Diagonal)
	if err != nil {
		return Point{}, Point{}, err
	}
	return a, b, nil
}

func lineBoundary(step FoldBoundary, s Sheet) (Point, Point, error) {
	a, err := step.A.Eval(s, false)
	if err != nil {
		return Point{}, Point{}, err
	}
	b, err := step.B.Eval(s, false)
	if err != nil {
		return Point{}, Point{}, err
	}
	return a, b, nil
}

func Initial(s Sheet) FoldState {
	return FoldState{
		Layers:      []Polygon{{{X: 0, Y: 0}, {X: s.Width, Y: 0}, {X: s.Width, Y: s.Height}, {X: 0, Y: s.Height}}},
		LayerGroups: []int{0},
		Step:        0,
	}
}

type foldPart struct {
	polygon Polygon
	group   int
}

// TuckIndex finds the insertion point beneath count top layer groups.
func TuckIndex(groups []int, count int) (int, error) {
	if count < 1 {
		return 0, fmt.Errorf("塞入层数必须为正整数")
	}
	top := map[int]bool{}
	for i := len(groups) - 1; i >= 0; i-- {
		top[groups[i]] = true
		if len(top) == count {
			index := -1
			for j, group := range groups {
				if top[group] {
					index = j
					break
				}
			}
			for _, group := range groups[index:] {
				if !top[group] {
					return 0, fmt.Errorf("塞入目标的纸层顺序不连续")
				}
			}
			return index, nil
		}
	}
	return 0, fmt.Errorf("塞入层数超出可用纸层")
}

// SplitFold partitions layers into stationary and moving fragments for one operation.
func SplitFold(layers []Polygon, groups []int, s Sheet, op FoldOperation) ([]foldPart, []foldPart, error) {
	boundaries := append([]FoldBoundary{op.FoldBoundary}, op.Region...)
	type prepared struct {
		a, b Point
		sign int
	}
	lines := make([]prepared, 0, len(boundaries))
	for _, boundary := range boundaries {
		a, b, err := lineOp(FoldOperation{FoldBoundary: boundary, Diagonal: op.Diagonal}, s)
		if err != nil {
			return nil, nil, err
		}
		if math.Sqrt((b.X-a.X)*(b.X-a.X)+(b.Y-a.Y)*(b.Y-a.Y)) < EPS_VECTOR {
			return nil, nil, errInvalidCrease
		}
		lines = append(lines, prepared{a: a, b: b, sign: boundary.Sign})
	}
	still := []foldPart{}
	moving := []foldPart{}
	for index, polygon := range layers {
		group := groups[index]
		selected := polygon
		for _, boundary := range lines {
			outside := Clip(selected, boundary.a, boundary.b, -float64(boundary.sign))
			if Valid(outside) {
				still = append(still, foldPart{polygon: outside, group: group})
			}
			selected = Clip(selected, boundary.a, boundary.b, float64(boundary.sign))
			if !Valid(selected) {
				break
			}
		}
		if !Valid(selected) {
			continue
		}
		visible := []Polygon{selected}
		if op.Layer == "top" {
			for above := index + 1; above < len(layers); above++ {
				if groups[above] == group {
					continue
				}
				cover := layers[above]
				orientation := signFloat(SignedArea(cover))
				if orientation == 0 {
					continue
				}
				exposed := []Polygon{}
				for _, fragment := range visible {
					inside := fragment
					for edge := 0; edge < len(cover) && Valid(inside); edge++ {
						a, b := cover[edge], cover[(edge+1)%len(cover)]
						if math.Sqrt((b.X-a.X)*(b.X-a.X)+(b.Y-a.Y)*(b.Y-a.Y)) < EPS_VECTOR {
							continue
						}
						outside := Clip(inside, a, b, -orientation)
						if Valid(outside) {
							exposed = append(exposed, outside)
						}
						inside = Clip(inside, a, b, orientation)
					}
					if Valid(inside) {
						still = append(still, foldPart{polygon: inside, group: group})
					}
				}
				visible = exposed
			}
		}
		for _, fragment := range visible {
			moving = append(moving, foldPart{polygon: fragment, group: group})
		}
	}
	return still, moving, nil
}

func foldLayers(layers []Polygon, groups []int, s Sheet, op FoldOperation) ([]Polygon, []int, error) {
	if op.Flip {
		outLayers := make([]Polygon, 0, len(layers))
		outGroups := make([]int, 0, len(groups))
		for i := len(layers) - 1; i >= 0; i-- {
			flipped := make(Polygon, 0, len(layers[i]))
			for _, v := range layers[i] {
				flipped = append(flipped, Point{X: s.Width - v.X, Y: v.Y})
			}
			outLayers = append(outLayers, flipped)
			outGroups = append(outGroups, groups[i])
		}
		return outLayers, outGroups, nil
	}
	still, moving, err := SplitFold(layers, groups, s, op)
	if err != nil {
		return nil, nil, err
	}
	a, b, err := lineOp(op, s)
	if err != nil {
		return nil, nil, err
	}
	nextGroup := -1
	for _, group := range groups {
		if group > nextGroup {
			nextGroup = group
		}
	}
	nextGroup++
	movedGroups := map[int]int{}
	for i := range moving {
		group := moving[i].group
		if _, ok := movedGroups[group]; !ok {
			movedGroups[group] = nextGroup
			nextGroup++
		}
		moving[i].group = movedGroups[group]
		moving[i].polygon = reflectPolygon(moving[i].polygon, a, b)
	}
	slices.Reverse(moving)
	index := len(still)
	if op.TuckUnder != nil {
		stillGroups := make([]int, 0, len(still))
		for _, part := range still {
			stillGroups = append(stillGroups, part.group)
		}
		index, err = TuckIndex(stillGroups, *op.TuckUnder)
		if err != nil {
			return nil, nil, err
		}
	} else if op.Kind == "mountain" {
		index = 0
	}
	parts := append(append([]foldPart{}, still[:index]...), moving...)
	parts = append(parts, still[index:]...)
	outLayers := make([]Polygon, 0, len(parts))
	outGroups := make([]int, 0, len(parts))
	for _, part := range parts {
		outLayers = append(outLayers, part.polygon)
		outGroups = append(outGroups, part.group)
	}
	return outLayers, outGroups, nil
}

func reflectPolygon(p Polygon, a, b Point) Polygon {
	out := make(Polygon, 0, len(p))
	for _, v := range p {
		out = append(out, Reflect(v, a, b))
	}
	return out
}

// Apply advances one step; multiple operations are applied in order.
func Apply(state FoldState, s Sheet, step FoldStep) (FoldState, error) {
	if step.Unfold {
		initial := Initial(s)
		initial.Step = state.Step + 1
		return initial, nil
	}
	layers := state.Layers
	groups := state.LayerGroups
	if len(groups) == 0 {
		groups = make([]int, len(layers))
		for i := range groups {
			groups[i] = i
		}
	}
	if len(layers) != len(groups) {
		return FoldState{}, fmt.Errorf("纸层分组与几何片段数量不一致")
	}
	operations := step.Operations
	if len(operations) == 0 {
		operations = []FoldOperation{step.FoldOperation}
	}
	for _, op := range operations {
		var err error
		layers, groups, err = foldLayers(layers, groups, s, op)
		if err != nil {
			return FoldState{}, err
		}
	}
	return FoldState{Layers: layers, LayerGroups: groups, Step: state.Step + 1}, nil
}

func sameLayersGroups(a, b FoldState) bool {
	if len(a.Layers) != len(b.Layers) || len(a.LayerGroups) != len(b.LayerGroups) {
		return false
	}
	for i := range a.Layers {
		if len(a.Layers[i]) != len(b.Layers[i]) {
			return false
		}
		for j := range a.Layers[i] {
			if a.Layers[i][j] != b.Layers[i][j] {
				return false
			}
		}
	}
	return slices.Equal(a.LayerGroups, b.LayerGroups)
}

// Replay runs steps[0:count] and applies the final wing-opening projection.
func Replay(s Sheet, count int, program []FoldStep) (FoldState, error) {
	if count < 0 {
		count = 0
	}
	if count > len(program) {
		count = len(program)
	}
	states := []FoldState{Initial(s)}
	for _, step := range program[:count] {
		if step.UnfoldToStep != nil {
			idx := *step.UnfoldToStep
			if idx < 0 || idx >= len(states)-1 {
				return FoldState{}, fmt.Errorf("无效的展开步骤")
			}
			restored := states[idx]
			restored.Step = len(states)
			states = append(states, restored)
			continue
		}
		next, err := Apply(states[len(states)-1], s, step)
		if err != nil {
			return FoldState{}, err
		}
		states = append(states, next)
	}
	state := states[len(states)-1]
	if count == 0 {
		return state, nil
	}
	opening := program[count-1]
	if opening.OpenToStep == nil {
		return state, nil
	}
	openToStep := *opening.OpenToStep
	if openToStep < 0 || openToStep >= len(states)-1 {
		return FoldState{}, fmt.Errorf("无效的展翼基准步骤")
	}
	afterBody := states[openToStep+1]
	beforeOpening := states[len(states)-2]
	projectedSource := states[openToStep]
	if !sameLayersGroups(afterBody, beforeOpening) {
		bodyOps := program[openToStep].Operations
		if len(bodyOps) == 0 {
			bodyOps = []FoldOperation{program[openToStep].FoldOperation}
		}
		body := bodyOps[len(bodyOps)-1]
		bodyA, bodyB, err := lineOp(body, s)
		if err != nil {
			return FoldState{}, err
		}
		if body.Flip || len(body.Region) > 0 || body.Layer == "top" || body.TuckUnder != nil ||
			math.Abs(bodyA.X-s.Width/2) > 1e-10 || math.Abs(bodyB.X-s.Width/2) > 1e-10 {
			return FoldState{}, fmt.Errorf("展翼投影尚不支持此机身折序")
		}
		for _, op := range bodyOps[:len(bodyOps)-1] {
			if !op.Flip {
				return FoldState{}, fmt.Errorf("展翼投影尚不支持此机身折序")
			}
		}
		if len(bodyOps) > 1 {
			copied := program[openToStep]
			copied.Operations = bodyOps[:len(bodyOps)-1]
			projectedSource, err = Apply(projectedSource, s, copied)
			if err != nil {
				return FoldState{}, err
			}
		}
		histories := map[int][]int{openToStep + 1: {}}
		for i := openToStep + 1; i < count-1; i++ {
			step := program[i]
			if step.UnfoldToStep != nil {
				restored, ok := histories[*step.UnfoldToStep]
				if !ok {
					return FoldState{}, fmt.Errorf("展翼投影尚不支持此展开步骤")
				}
				histories[i+1] = restored
				continue
			}
			history := append([]int{}, histories[i]...)
			histories[i+1] = append(history, i)
		}
		for _, i := range histories[count-1] {
			step := program[i]
			ops := step.Operations
			if len(ops) == 0 {
				ops = []FoldOperation{step.FoldOperation}
			}
			for _, op := range ops {
				a, b, err := lineOp(op, s)
				if err != nil {
					return FoldState{}, err
				}
				if op.Flip || len(op.Region) > 0 || op.Layer == "top" || op.TuckUnder != nil || math.Abs(a.Y-b.Y) > 1e-10 {
					return FoldState{}, fmt.Errorf("展翼投影尚不支持机身对折后的局部或非横向折叠")
				}
			}
			projectedSource, err = Apply(projectedSource, s, step)
			if err != nil {
				return FoldState{}, err
			}
		}
	}
	root := opening.OpenRoot
	var rootA, rootB Point
	var err error
	if root != nil {
		rootA, rootB, err = lineBoundary(*root, s)
	} else {
		rootA, rootB, err = lineOp(opening.FoldOperation, s)
	}
	if err != nil {
		return FoldState{}, err
	}
	if math.Abs(rootA.Y-rootB.Y) < 1e-12 {
		return FoldState{}, fmt.Errorf("展翼折痕必须有纵向长度")
	}
	if math.Abs(rootA.X-rootB.X) > 1e-10 {
		if rootA.X > s.Width+1e-10 || rootB.X > s.Width+1e-10 {
			return FoldState{}, fmt.Errorf("翼根必须位于纸张内")
		}
		return projectSlopedWings(state, projectedSource, s, rootA, rootB)
	}
	return projectVerticalWings(state, projectedSource, s, rootA)
}

func projectVerticalWings(state FoldState, source FoldState, s Sheet, rootA Point) (FoldState, error) {
	center := s.Width / 2
	offset := math.Abs(rootA.X - center)
	if offset >= center {
		return FoldState{}, fmt.Errorf("展翼折痕必须位于纸张内")
	}
	flightLayers := []Polygon{}
	wingLayers := []Polygon{}
	bodySideLayers := []Polygon{}
	bodyLayerIndices := []int{}
	for _, poly := range source.Layers {
		left := Clip(poly, Point{X: center - offset, Y: 0}, Point{X: center - offset, Y: s.Height}, 1)
		right := Clip(poly, Point{X: center + offset, Y: 0}, Point{X: center + offset, Y: s.Height}, -1)
		middle := Clip(Clip(poly, Point{X: center - offset, Y: 0}, Point{X: center - offset, Y: s.Height}, -1),
			Point{X: center + offset, Y: 0}, Point{X: center + offset, Y: s.Height}, 1)
		wings := []Polygon{}
		for _, side := range []Polygon{translateX(left, offset), translateX(right, -offset)} {
			if Valid(side) {
				wings = append(wings, side)
			}
		}
		wingLayers = append(wingLayers, wings...)
		flightLayers = append(flightLayers, wings...)
		if Valid(middle) {
			bodyLayerIndices = append(bodyLayerIndices, len(flightLayers))
			flightLayers = append(flightLayers, middle)
			for _, sign := range []float64{1, -1} {
				half := Clip(middle, Point{X: center, Y: 0}, Point{X: center, Y: s.Height}, sign)
				projected := make(Polygon, 0, len(half))
				for _, v := range half {
					projected = append(projected, Point{X: math.Abs(v.X - center), Y: v.Y})
				}
				if Valid(projected) {
					bodySideLayers = append(bodySideLayers, projected)
				}
			}
		}
	}
	bodySet := map[int]bool{}
	for _, index := range bodyLayerIndices {
		bodySet[index] = true
	}
	viewFaces := [][]Point3{}
	for i, poly := range flightLayers {
		if bodySet[i] {
			for _, sign := range []float64{-1, 1} {
				half := Clip(poly, Point{X: center, Y: 0}, Point{X: center, Y: 1}, sign)
				if !Valid(half) {
					continue
				}
				face := make([]Point3, 0, len(half))
				for _, v := range half {
					face = append(face, Point3{X: center, Y: v.Y, Z: -math.Abs(v.X - center)})
				}
				viewFaces = append(viewFaces, face)
			}
			continue
		}
		face := make([]Point3, 0, len(poly))
		for _, v := range poly {
			face = append(face, Point3{X: v.X, Y: v.Y, Z: 0})
		}
		viewFaces = append(viewFaces, face)
	}
	axis := center
	state.FlightLayers = flightLayers
	state.WingLayers = wingLayers
	state.BodySideLayers = bodySideLayers
	state.BodyLayerIndices = bodyLayerIndices
	state.BodyAxisX = &axis
	state.ViewFaces3d = viewFaces
	return state, nil
}

func translateX(p Polygon, dx float64) Polygon {
	out := make(Polygon, 0, len(p))
	for _, v := range p {
		out = append(out, Point{X: v.X + dx, Y: v.Y})
	}
	return out
}

func projectSlopedWings(state FoldState, source FoldState, s Sheet, rootA, rootB Point) (FoldState, error) {
	if rootA.Y > rootB.Y {
		rootA, rootB = rootB, rootA
	}
	center := s.Width / 2
	if rootA.X < center-1e-10 || rootB.X < center-1e-10 || rootB.Y-rootA.Y < 1e-12 {
		return FoldState{}, errInvalidWingRoot
	}
	mirror := func(p Point) Point { return Point{X: 2*center - p.X, Y: p.Y} }
	leftA, leftB := mirror(rootA), mirror(rootB)
	massFaces := [][]Point3{}
	wingLayers := []Polygon{}
	flightLayers := []Polygon{}
	bodySideLayers := []Polygon{}
	bodyLayerIndices := []int{}
	for _, poly := range source.Layers {
		left := Clip(poly, leftA, leftB, 1)
		right := Clip(poly, rootA, rootB, -1)
		for _, entry := range []struct {
			part Polygon
			side string
		}{{left, "left"}, {right, "right"}} {
			if !Valid(entry.part) {
				continue
			}
			face, err := DeployWing(entry.part, center, rootA, rootB, entry.side)
			if err != nil {
				return FoldState{}, err
			}
			massFaces = append(massFaces, face)
			projected := make(Polygon, 0, len(face))
			for _, v := range face {
				projected = append(projected, Point{X: v.X, Y: v.Y})
			}
			wingLayers = append(wingLayers, projected)
			flightLayers = append(flightLayers, projected)
		}
		middle := Clip(Clip(poly, leftA, leftB, -1), rootA, rootB, 1)
		for _, sign := range []float64{1, -1} {
			half := Clip(middle, Point{X: center, Y: 0}, Point{X: center, Y: 1}, sign)
			if !Valid(half) {
				continue
			}
			bodyLayerIndices = append(bodyLayerIndices, len(flightLayers))
			flightLayers = append(flightLayers, half)
			side := make(Polygon, 0, len(half))
			for _, v := range half {
				side = append(side, Point{X: math.Abs(v.X - center), Y: v.Y})
			}
			bodySideLayers = append(bodySideLayers, side)
			vertical := make([]Point3, 0, len(side))
			for _, v := range side {
				vertical = append(vertical, Point3{X: center, Y: v.Y, Z: -v.X})
			}
			massFaces = append(massFaces, vertical)
		}
	}
	axis := center
	state.MassFaces3d = massFaces
	state.WingLayers = wingLayers
	state.FlightLayers = flightLayers
	state.BodySideLayers = bodySideLayers
	state.BodyLayerIndices = bodyLayerIndices
	state.BodyAxisX = &axis
	return state, nil
}
