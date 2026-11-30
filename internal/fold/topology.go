package fold

import (
	"fmt"

	"foldfly/internal/compat/jsjson"
)

const TOPOLOGY_VERSION = 1
const TOPOLOGY_PATCH_LIMIT = 4000

// Box is a normalized source-region bounding box in sheet coordinates.
type Box struct {
	X0 float64 `json:"x0"`
	Y0 float64 `json:"y0"`
	X1 float64 `json:"x1"`
	Y1 float64 `json:"y1"`
}

// PaperPatch tracks provenance of one folded face.
type PaperPatch struct {
	ID            string   `json:"id"`
	Ancestry      []string `json:"ancestry"`
	SourceBox     Box      `json:"sourceBox"`
	Polygon       Polygon  `json:"polygon"`
	Side          int      `json:"side"`
	Layer         int      `json:"layer"`
	CreatedAtStep int      `json:"createdAtStep"`
	CreaseID      *string  `json:"creaseId"`
}

// Crease records one accumulated crease in sheet coordinates.
type Crease struct {
	ID   string `json:"id"`
	Step int    `json:"step"`
	A    Point  `json:"a"`
	B    Point  `json:"b"`
	Kind string `json:"kind"`
}

// Topology is the deterministic face-level fold trace.
type Topology struct {
	Version int          `json:"version"`
	Sheet   Sheet        `json:"sheet"`
	Step    int          `json:"step"`
	Patches []PaperPatch `json:"patches"`
	Creases []Crease     `json:"creases"`
}

func boxOf(p Polygon) Box {
	x0, y0 := p[0].X, p[0].Y
	x1, y1 := x0, y0
	for _, v := range p[1:] {
		if v.X < x0 {
			x0 = v.X
		}
		if v.Y < y0 {
			y0 = v.Y
		}
		if v.X > x1 {
			x1 = v.X
		}
		if v.Y > y1 {
			y1 = v.Y
		}
	}
	return Box{X0: x0, Y0: y0, X1: x1, Y1: y1}
}

func normPolygon(p Polygon) string {
	outer := jsjson.Value{Kind: jsjson.Array, Array: make([]jsjson.Value, 0, len(p))}
	for _, v := range p {
		outer.Array = append(outer.Array, jsjson.Value{Kind: jsjson.Array, Array: []jsjson.Value{
			{Kind: jsjson.Number, Number: v.X},
			{Kind: jsjson.Number, Number: v.Y},
		}})
	}
	return string(jsjson.Marshal(outer))
}

type topologySnapshot struct {
	layers  []Polygon
	groups  []int
	patches []PaperPatch
}

func clonePolygon(p Polygon) Polygon {
	out := make(Polygon, len(p))
	copy(out, p)
	return out
}

func clonePatches(patches []PaperPatch) []PaperPatch {
	out := make([]PaperPatch, len(patches))
	copy(out, patches)
	for i := range out {
		out[i].Ancestry = append([]string{}, patches[i].Ancestry...)
		out[i].Polygon = clonePolygon(patches[i].Polygon)
	}
	return out
}

// TraceTopology traces the full program using the engine's clipping primitives.
func TraceTopology(sheet Sheet, program []FoldStep, upTo int) (Topology, error) {
	limit := upTo
	if limit < 0 {
		limit = 0
	}
	if limit > len(program) {
		limit = len(program)
	}
	initialState := Initial(sheet)
	layers := initialState.Layers
	groups := append([]int{}, initialState.LayerGroups...)
	rootBox := boxOf(layers[0])
	patches := []PaperPatch{{
		ID: "root", Ancestry: []string{"root"}, SourceBox: rootBox,
		Polygon: clonePolygon(layers[0]), Side: 1, Layer: 0, CreatedAtStep: -1, CreaseID: nil,
	}}
	creases := []Crease{}
	snapshots := []topologySnapshot{{layers: clonePolygons(layers), groups: append([]int{}, groups...), patches: clonePatches(patches)}}

	for step := 0; step < limit; step++ {
		def := program[step]
		if def.Unfold || def.UnfoldToStep != nil {
			target := 0
			if def.UnfoldToStep != nil {
				target = *def.UnfoldToStep
			}
			if target < 0 {
				target = 0
			}
			if target >= len(snapshots) {
				target = len(snapshots) - 1
			}
			snap := snapshots[target]
			layers = clonePolygons(snap.layers)
			groups = append([]int{}, snap.groups...)
			patches = clonePatches(snap.patches)
			snapshots = append(snapshots, topologySnapshot{
				layers: clonePolygons(layers), groups: append([]int{}, groups...), patches: clonePatches(patches),
			})
			continue
		}
		ops := def.Operations
		if len(ops) == 0 {
			ops = []FoldOperation{def.FoldOperation}
		}
		for oi, op := range ops {
			creaseID := fmt.Sprintf("c%d.%d", step, oi)
			a, b, err := lineOp(op, sheet)
			if err != nil {
				return Topology{}, err
			}
			if op.Flip {
				flippedLayers := make([]Polygon, 0, len(layers))
				for i := len(layers) - 1; i >= 0; i-- {
					flipped := make(Polygon, 0, len(layers[i]))
					for _, v := range layers[i] {
						flipped = append(flipped, Point{X: sheet.Width - v.X, Y: v.Y})
					}
					flippedLayers = append(flippedLayers, flipped)
				}
				layers = flippedLayers
				groups = reverseInts(groups)
				reversed := make([]PaperPatch, 0, len(patches))
				for i := len(patches) - 1; i >= 0; i-- {
					p := patches[i]
					flipped := make(Polygon, 0, len(p.Polygon))
					for _, v := range p.Polygon {
						flipped = append(flipped, Point{X: sheet.Width - v.X, Y: v.Y})
					}
					p.Polygon = flipped
					if p.Side == 1 {
						p.Side = -1
					} else {
						p.Side = 1
					}
					reversed = append(reversed, p)
				}
				patches = reversed
				continue
			}
			creases = append(creases, Crease{ID: creaseID, Step: step, A: a, B: b, Kind: op.Kind})
			before := map[string][]PaperPatch{}
			for _, p := range patches {
				key := normPolygon(p.Polygon)
				before[key] = append(before[key], p)
			}
			still, moving, err := SplitFold(layers, groups, sheet, op)
			if err != nil {
				return Topology{}, err
			}
			for i := range moving {
				moving[i].polygon = reflectPolygon(moving[i].polygon, a, b)
			}
			inserted := append([]foldPart{}, moving...)
			reverseParts(inserted)
			insertAt := len(still)
			if op.TuckUnder != nil {
				stillGroups := make([]int, 0, len(still))
				for _, part := range still {
					stillGroups = append(stillGroups, part.group)
				}
				insertAt, err = TuckIndex(stillGroups, *op.TuckUnder)
				if err != nil {
					return Topology{}, err
				}
			} else if op.Kind == "mountain" {
				insertAt = 0
			}
			type orderedPart struct {
				part   foldPart
				moving bool
			}
			ordered := make([]orderedPart, 0, len(still)+len(inserted))
			for _, part := range still[:insertAt] {
				ordered = append(ordered, orderedPart{part: part})
			}
			for _, part := range inserted {
				ordered = append(ordered, orderedPart{part: part, moving: true})
			}
			for _, part := range still[insertAt:] {
				ordered = append(ordered, orderedPart{part: part})
			}
			nextPatches := make([]PaperPatch, 0, len(ordered))
			used := map[string]int{}
			for _, out := range ordered {
				parentList := before[normPolygon(out.part.polygon)]
				var parent *PaperPatch
				if len(parentList) > 0 {
					parent = &parentList[0]
				}
				var base *PaperPatch
				if parent != nil {
					base = parent
				} else {
					outBox := boxOf(out.part.polygon)
					for i := range patches {
						pb := patches[i].SourceBox
						if outBox.X0 >= pb.X0-1e-9 && outBox.X1 <= pb.X1+1e-9 && outBox.Y0 >= pb.Y0-1e-9 && outBox.Y1 <= pb.Y1+1e-9 {
							base = &patches[i]
							break
						}
					}
				}
				if base == nil && len(patches) > 0 {
					base = &patches[0]
				}
				baseID := "root"
				ancestry := []string{"root"}
				var sourceBox Box
				createdAt := -1
				var creaseIDValue *string
				if base != nil {
					baseID = base.ID
					ancestry = append([]string{}, base.Ancestry...)
					if out.moving {
						sourceBox = base.SourceBox
					} else {
						sourceBox = boxOf(out.part.polygon)
					}
					createdAt = base.CreatedAtStep
					creaseIDValue = base.CreaseID
				} else {
					sourceBox = boxOf(out.part.polygon)
				}
				idx := used[baseID]
				used[baseID] = idx + 1
				id := fmt.Sprintf("%s@%d.%d.%d", baseID, step, oi, idx)
				ancestry = append(ancestry, fmt.Sprintf("%d.%d.%d", step, oi, idx))
				side := 1
				if SignedArea(out.part.polygon) < 0 {
					side = -1
				}
				if out.moving {
					createdAt = step
					cid := creaseID
					creaseIDValue = &cid
					sourceBox = boxOf(out.part.polygon)
					if base != nil {
						sourceBox = base.SourceBox
					}
				}
				nextPatches = append(nextPatches, PaperPatch{
					ID: id, Ancestry: ancestry, SourceBox: sourceBox,
					Polygon: clonePolygon(out.part.polygon), Side: side, Layer: 0,
					CreatedAtStep: createdAt, CreaseID: creaseIDValue,
				})
			}
			patches = nextPatches
			if len(patches) > TOPOLOGY_PATCH_LIMIT {
				return Topology{}, fmt.Errorf("折叠复杂度超出已验证范围(面片 %d > %d)", len(patches), TOPOLOGY_PATCH_LIMIT)
			}
			layers = make([]Polygon, 0, len(ordered))
			groups = make([]int, 0, len(ordered))
			for _, out := range ordered {
				layers = append(layers, out.part.polygon)
				groups = append(groups, out.part.group)
			}
		}
		unique := []int{}
		for _, group := range groups {
			found := false
			for _, existing := range unique {
				if existing == group {
					found = true
					break
				}
			}
			if !found {
				unique = append(unique, group)
			}
		}
		for i, group := range groups {
			for layer, existing := range unique {
				if existing == group {
					patches[i].Layer = layer
					break
				}
			}
		}
		snapshots = append(snapshots, topologySnapshot{
			layers: clonePolygons(layers), groups: append([]int{}, groups...), patches: clonePatches(patches),
		})
	}
	return Topology{Version: TOPOLOGY_VERSION, Sheet: sheet, Step: limit, Patches: patches, Creases: creases}, nil
}

func clonePolygons(polygons []Polygon) []Polygon {
	out := make([]Polygon, len(polygons))
	for i := range polygons {
		out[i] = clonePolygon(polygons[i])
	}
	return out
}

func reverseInts(in []int) []int {
	out := append([]int{}, in...)
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

func reverseParts(in []foldPart) {
	for i, j := 0, len(in)-1; i < j; i, j = i+1, j-1 {
		in[i], in[j] = in[j], in[i]
	}
}

// TopologyMaterialArea is the sum of all face areas regardless of projection.
func TopologyMaterialArea(topology Topology) float64 {
	total := 0.0
	for _, patch := range topology.Patches {
		total += Area(patch.Polygon)
	}
	return total
}
