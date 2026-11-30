package geomunion

import (
	"math"
	"sort"
)

// The arrangement is built in a local grid whose unit is 1e-9 m. Topology
// nodes are canonicalized onto that grid; emitted vertices keep the exact
// intersection coordinates (and the near-duplicate snapped endpoints that
// polygon-clipping preserves), which matters for frozen Aero area parity.
const (
	gridScale     = 1e9
	keyQuant      = 4096.0
	paramEPS      = 1e-11
	relativeCross = 1e-9
	probeEPS      = 4.0 // grid units, off-edge fill probe
)

type gpoint struct{ X, Y float64 }

type pkey struct{ X, Y int64 }

func (p gpoint) key() pkey {
	return pkey{X: int64(math.Round(p.X * keyQuant)), Y: int64(math.Round(p.Y * keyQuant))}
}

func keyLess(a, b pkey) bool {
	if a.X != b.X {
		return a.X < b.X
	}
	return a.Y < b.Y
}

func gridPoint(p gpoint) gpoint {
	return gpoint{X: math.Round(p.X), Y: math.Round(p.Y)}
}

type split struct {
	t     float64
	p     gpoint // canonical node, used for topology keys
	exact gpoint // unrounded point on the source segment, used for output
}

type segment struct {
	a, b   gpoint
	splits []split
}

func addSplit(s *segment, t float64, p, exact gpoint) {
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	p = gridPoint(p)
	for _, old := range s.splits {
		if math.Abs(old.t-t) <= paramEPS || old.p.key() == p.key() {
			return
		}
	}
	s.splits = append(s.splits, split{t: t, p: p, exact: exact})
}

// polygonG is a normalized polygon in grid coordinates: exterior CCW, holes CW.
type polygonG [][]gpoint

func containsRingG(r []gpoint, p gpoint) bool {
	inside := false
	for i, j := 0, len(r)-1; i < len(r); j, i = i, i+1 {
		a, b := r[j], r[i]
		if (a.Y > p.Y) != (b.Y > p.Y) {
			x := a.X + (p.Y-a.Y)*(b.X-a.X)/(b.Y-a.Y)
			if p.X < x {
				inside = !inside
			}
		}
	}
	return inside
}

func containsPolygonG(poly polygonG, p gpoint) bool {
	if len(poly) == 0 || !containsRingG(poly[0], p) {
		return false
	}
	for _, hole := range poly[1:] {
		if containsRingG(hole, p) {
			return false
		}
	}
	return true
}

// prepare normalizes ring orientation so every directed edge keeps its own
// polygon's interior on the left: exteriors CCW, holes CW.
func prepare(polys []Polygon) ([]segment, []polygonG, []gpoint) {
	var segs []segment
	normalized := make([]polygonG, 0, len(polys))
	var inputs []gpoint
	for _, poly := range polys {
		polyG := make(polygonG, 0, len(poly))
		for ri, ring := range poly {
			if n := len(ring); n > 1 && ring[0] == ring[n-1] {
				ring = ring[:n-1]
			}
			if len(ring) < 3 {
				continue
			}
			g := make([]gpoint, len(ring))
			for i, p := range ring {
				g[i] = gridPoint(gpoint{X: p.X * gridScale, Y: p.Y * gridScale})
				inputs = append(inputs, g[i])
			}
			area := signedAreaG(g)
			wantCCW := ri == 0
			if (area > 0) != wantCCW {
				for i, j := 0, len(g)-1; i < j; i, j = i+1, j-1 {
					g[i], g[j] = g[j], g[i]
				}
			}
			polyG = append(polyG, g)
			for i := range g {
				a, b := g[i], g[(i+1)%len(g)]
				if a.key() != b.key() {
					segs = append(segs, segment{a: a, b: b})
				}
			}
		}
		if len(polyG) > 0 {
			normalized = append(normalized, polyG)
		}
	}
	return segs, normalized, inputs
}

func signedAreaG(r []gpoint) float64 {
	if len(r) < 3 {
		return 0
	}
	ox, oy := r[0].X, r[0].Y
	sum := 0.0
	for i := range r {
		a, b := r[i], r[(i+1)%len(r)]
		sum += (a.X-ox)*(b.Y-oy) - (b.X-ox)*(a.Y-oy)
	}
	return sum / 2
}

// subdivide finds all segment intersections (proper crossings, T junctions and
// collinear overlaps) and splits the segments at every shared point. Segments
// are swept in endpoint order; active-pair intersection tests replace the
// status-structure bookkeeping of the original algorithm with an equivalent
// quadratic pass, which is exact enough for the small fold fragments.
func subdivide(segs []segment) {
	for i := range segs {
		d1x := segs[i].b.X - segs[i].a.X
		d1y := segs[i].b.Y - segs[i].a.Y
		len1 := math.Hypot(d1x, d1y)
		if len1 == 0 {
			continue
		}
		for j := i + 1; j < len(segs); j++ {
			d2x := segs[j].b.X - segs[j].a.X
			d2y := segs[j].b.Y - segs[j].a.Y
			len2 := math.Hypot(d2x, d2y)
			if len2 == 0 {
				continue
			}
			wx := segs[j].a.X - segs[i].a.X
			wy := segs[j].a.Y - segs[i].a.Y
			denom := d1x*d2y - d1y*d2x
			if math.Abs(denom) > relativeCross*len1*len2 {
				t := (wx*d2y - wy*d2x) / denom
				u := (wx*d1y - wy*d1x) / denom
				if t < -paramEPS || t > 1+paramEPS || u < -paramEPS || u > 1+paramEPS {
					continue
				}
				if t < 0 {
					t = 0
				} else if t > 1 {
					t = 1
				}
				if u < 0 {
					u = 0
				} else if u > 1 {
					u = 1
				}
				p := gpoint{X: segs[i].a.X + t*d1x, Y: segs[i].a.Y + t*d1y}
				addSplit(&segs[i], t, p, p)
				addSplit(&segs[j], u, p, p)
				continue
			}
			// Parallel: overlap only when the offsets lie on the same line.
			crossOffset := wx*d2y - wy*d2x
			if math.Abs(crossOffset) > 1e-6*len2 {
				continue
			}
			d1sq := d1x*d1x + d1y*d1y
			d2sq := d2x*d2x + d2y*d2y
			u1 := (wx*d1x + wy*d1y) / d1sq
			u2 := ((segs[j].b.X-segs[i].a.X)*d1x + (segs[j].b.Y-segs[i].a.Y)*d1y) / d1sq
			lo := math.Max(0, math.Min(u1, u2))
			hi := math.Min(1, math.Max(u1, u2))
			if hi-lo <= paramEPS {
				continue
			}
			pl := gpoint{X: segs[i].a.X + lo*d1x, Y: segs[i].a.Y + lo*d1y}
			ph := gpoint{X: segs[i].a.X + hi*d1x, Y: segs[i].a.Y + hi*d1y}
			addSplit(&segs[i], lo, pl, pl)
			addSplit(&segs[i], hi, ph, ph)
			t1 := ((pl.X-segs[j].a.X)*d2x + (pl.Y-segs[j].a.Y)*d2y) / d2sq
			t2 := ((ph.X-segs[j].a.X)*d2x + (ph.Y-segs[j].a.Y)*d2y) / d2sq
			addSplit(&segs[j], t1, pl, pl)
			addSplit(&segs[j], t2, ph, ph)
		}
	}
	for i := range segs {
		if len(segs[i].splits) == 0 {
			segs[i].splits = []split{{t: 0, p: segs[i].a, exact: segs[i].a}, {t: 1, p: segs[i].b, exact: segs[i].b}}
			continue
		}
		sort.Slice(segs[i].splits, func(a, b int) bool { return segs[i].splits[a].t < segs[i].splits[b].t })
		clean := segs[i].splits[:0]
		for _, s := range segs[i].splits {
			if len(clean) == 0 || clean[len(clean)-1].p.key() != s.p.key() {
				clean = append(clean, s)
			}
		}
		segs[i].splits = clean
	}
}

type uedge struct {
	a, b        gpoint
	ka, kb      pkey
	left, right bool
}

type edgeKey struct{ a, b pkey }

// buildEdges determines the union fill on both sides of each undirected edge
// by sampling just off its midpoint. Edge multiplicity alone is not enough:
// one polygon's boundary may cut through the interior of another, and only a
// containment test sees the fill on the far side of that edge.
func buildEdges(segs []segment, polys []polygonG) map[edgeKey]*uedge {
	edges := make(map[edgeKey]*uedge)
	for _, s := range segs {
		for k := 0; k+1 < len(s.splits); k++ {
			p, q := s.splits[k].p, s.splits[k+1].p
			ep, eq := s.splits[k].exact, s.splits[k+1].exact
			kp, kq := p.key(), q.key()
			if kp == kq {
				continue
			}
			dx, dy := q.X-p.X, q.Y-p.Y
			length := math.Hypot(dx, dy)
			eps := math.Min(probeEPS, length*0.02)
			nx, ny := -dy/length*eps, dx/length*eps
			mid := gpoint{X: (p.X + q.X) / 2, Y: (p.Y + q.Y) / 2}
			leftFilled, rightFilled := false, false
			for _, poly := range polys {
				if !leftFilled && containsPolygonG(poly, gpoint{X: mid.X + nx, Y: mid.Y + ny}) {
					leftFilled = true
				}
				if !rightFilled && containsPolygonG(poly, gpoint{X: mid.X - nx, Y: mid.Y - ny}) {
					rightFilled = true
				}
				if leftFilled && rightFilled {
					break
				}
			}
			ka, kb, rev := kp, kq, false
			if keyLess(kb, ka) {
				ka, kb, rev = kb, ka, true
			}
			key := edgeKey{a: ka, b: kb}
			e := edges[key]
			if e == nil {
				if rev {
					e = &uedge{a: eq, b: ep, ka: ka, kb: kb}
				} else {
					e = &uedge{a: ep, b: eq, ka: ka, kb: kb}
				}
				edges[key] = e
			}
			if rev {
				e.left = e.left || rightFilled
				e.right = e.right || leftFilled
			} else {
				e.left = e.left || leftFilled
				e.right = e.right || rightFilled
			}
		}
	}
	return edges
}

type dedge struct {
	from, to       gpoint
	fromKey, toKey pkey
}

// boundary keeps only edges with fill on exactly one side, oriented so the
// union interior lies on the left.
func boundary(edges map[edgeKey]*uedge) []dedge {
	var ds []dedge
	for _, e := range edges {
		switch {
		case e.left && !e.right:
			ds = append(ds, dedge{from: e.a, to: e.b, fromKey: e.ka, toKey: e.kb})
		case e.right && !e.left:
			ds = append(ds, dedge{from: e.b, to: e.a, fromKey: e.kb, toKey: e.ka})
		}
	}
	sort.Slice(ds, func(i, j int) bool {
		if ds[i].fromKey != ds[j].fromKey {
			return keyLess(ds[i].fromKey, ds[j].fromKey)
		}
		return keyLess(ds[i].toKey, ds[j].toKey)
	})
	return ds
}

// nextEdge picks the outgoing edge obtained by rotating clockwise from the
// twin of the incoming edge; this keeps the filled face on the left.
func nextEdge(ds []dedge, outgoing map[pkey][]int, cur int) int {
	d := ds[cur]
	twin := math.Atan2(d.from.Y-d.to.Y, d.from.X-d.to.X)
	best, bestCW := -1, math.Inf(1)
	for _, j := range outgoing[d.toKey] {
		if j == cur || ds[j].toKey == d.fromKey {
			continue
		}
		ang := math.Atan2(ds[j].to.Y-d.to.Y, ds[j].to.X-d.to.X)
		cw := twin - ang
		for cw <= 0 {
			cw += 2 * math.Pi
		}
		for cw >= 2*math.Pi {
			cw -= 2 * math.Pi
		}
		if cw < bestCW {
			bestCW, best = cw, j
		}
	}
	return best
}

// removeCollinear mirrors polygon-clipping's ring cleanup: a vertex whose
// neighbours are exactly collinear with it is superfluous and is dropped.
func removeCollinear(r []gpoint) []gpoint {
	if len(r) < 3 {
		return r
	}
	prev := r[len(r)-1]
	out := make([]gpoint, 0, len(r))
	for i, p := range r {
		next := r[(i+1)%len(r)]
		cross := (p.X-prev.X)*(next.Y-p.Y) - (p.Y-prev.Y)*(next.X-p.X)
		if cross != 0 {
			out = append(out, p)
			prev = p
		}
	}
	return out
}

// rotateToMin starts a ring at its lexicographically smallest vertex, the
// convention polygon-clipping uses for emitted rings.
func rotateToMin(r []gpoint) []gpoint {
	best := 0
	for i := 1; i < len(r); i++ {
		if r[i].X < r[best].X || (r[i].X == r[best].X && r[i].Y < r[best].Y) {
			best = i
		}
	}
	if best == 0 {
		return r
	}
	out := make([]gpoint, 0, len(r))
	out = append(out, r[best:]...)
	return append(out, r[:best]...)
}

func traceRings(ds []dedge) [][]gpoint {
	outgoing := make(map[pkey][]int)
	for i, d := range ds {
		outgoing[d.fromKey] = append(outgoing[d.fromKey], i)
	}
	visited := make([]bool, len(ds))
	var rings [][]gpoint
	for i := range ds {
		if visited[i] {
			continue
		}
		var ring []gpoint
		cur := i
		for steps := 0; !visited[cur] && steps <= len(ds); steps++ {
			visited[cur] = true
			ring = append(ring, ds[cur].from)
			next := nextEdge(ds, outgoing, cur)
			if next < 0 {
				break
			}
			cur = next
		}
		if len(ring) < 3 {
			continue
		}
		clean := make([]gpoint, 0, len(ring))
		for _, p := range ring {
			if len(clean) == 0 || clean[len(clean)-1].key() != p.key() {
				clean = append(clean, p)
			}
		}
		if len(clean) > 1 && clean[0].key() == clean[len(clean)-1].key() {
			clean = clean[:len(clean)-1]
		}
		if len(clean) >= 3 {
			rings = append(rings, rotateToMin(removeCollinear(clean)))
		}
	}
	return rings
}

// restoreNearDuplicates re-inserts snapped input endpoints that lie within
// one grid unit of an intersection vertex. polygon-clipping keeps both
// points; dropping either shifts ring area by ~1e-11 m².
func restoreNearDuplicates(points []gpoint, inputs []gpoint) []gpoint {
	if len(inputs) == 0 {
		return points
	}
	out := make([]gpoint, 0, len(points))
	n := len(points)
	for i, p := range points {
		best, bestD := -1, math.Inf(1)
		for k, q := range inputs {
			d := math.Hypot(q.X-p.X, q.Y-p.Y)
			if d > 0 && d <= 1 && d < bestD {
				best, bestD = k, d
			}
		}
		q := gpoint{}
		if best >= 0 {
			q = inputs[best]
		}
		prev := points[(i-1+n)%n]
		before := best >= 0 && (q.X-p.X)*(p.X-prev.X)+(q.Y-p.Y)*(p.Y-prev.Y) > 0
		if before {
			out = append(out, q)
		}
		out = append(out, p)
		if best >= 0 && !before {
			next := points[(i+1)%n]
			if math.Hypot(q.X-next.X, q.Y-next.Y) > 0 {
				out = append(out, q)
			}
		}
	}
	return out
}

// union is the core: sweep/subdivide, classify boundary edges, trace rings and
// attach holes to their smallest containing exterior.
func union(polys []Polygon, ox, oy float64) (MultiPolygon, error) {
	// Primary path: faithful port of the polygon-clipping sweep. Its output
	// preserves the library's exact floating point vertices, which the frozen
	// Aero fixtures depend on. The grid arrangement below stays as a fallback.
	if shape, err := exactUnionInputs(polygonsToInputs(polys)); err == nil {
		translateShape(shape, ox, oy)
		return shape, nil
	}
	segs, normalized, inputs := prepare(polys)
	if len(segs) == 0 {
		return nil, ErrNoValidRing
	}
	subdivide(segs)
	ds := boundary(buildEdges(segs, normalized))
	if len(ds) == 0 {
		return nil, ErrUnionFailed
	}
	rings := traceRings(ds)
	for i := range rings {
		rings[i] = restoreNearDuplicates(rings[i], inputs)
	}
	type candidate struct {
		points []gpoint
		area   float64
	}
	var outers, holes []candidate
	for _, r := range rings {
		a := signedAreaG(r)
		if math.Abs(a) < 1e-18 {
			continue
		}
		if a > 0 {
			outers = append(outers, candidate{points: r, area: a})
		} else {
			holes = append(holes, candidate{points: r, area: -a})
		}
	}
	if len(outers) == 0 {
		return nil, ErrUnionFailed
	}
	shape := make(MultiPolygon, len(outers))
	for i, o := range outers {
		shape[i] = Polygon{toRing(o.points, ox, oy)}
	}
	for _, h := range holes {
		best := -1
		for i, o := range outers {
			if containsRingG(o.points, h.points[0]) && (best < 0 || o.area < outers[best].area) {
				best = i
			}
		}
		if best >= 0 {
			shape[best] = append(shape[best], toRing(h.points, ox, oy))
		}
	}
	return shape, nil
}

func toRing(points []gpoint, ox, oy float64) Ring {
	r := make(Ring, 0, len(points)+1)
	for _, p := range points {
		r = append(r, Point{X: p.X/gridScale + ox, Y: p.Y/gridScale + oy})
	}
	return append(r, r[0])
}
