package geomunion

// This file is an original Go implementation of the Martinez–Rueda–Feiro
// sweep-line boolean union, following the behaviour of polygon-clipping
// (MIT licensed) closely enough to reproduce its floating-point output.
// The existing grid arrangement in arrange.go stays as a fallback only.

import (
	"math"
	"math/big"
	"slices"
)

// ---------------------------------------------------------------------------
// Floating point helpers mirroring JavaScript semantics
// ---------------------------------------------------------------------------

const jsEpsilon = 2.220446049250313e-16 // Number.EPSILON
const jsEpsilonSq = jsEpsilon * jsEpsilon

// jsCmp is the "FLP comparator" used by polygon-clipping's coordinate rounder.
func jsCmp(a, b float64) int {
	if -jsEpsilon < a && a < jsEpsilon && -jsEpsilon < b && b < jsEpsilon {
		return 0
	}
	ab := a - b
	if ab*ab < jsEpsilonSq*a*b {
		return 0
	}
	if a < b {
		return -1
	}
	return 1
}

type coordRounder struct {
	vals []float64
}

func (r *coordRounder) reset() { r.vals = r.vals[:0] }

// add mirrors SplayTree.add: it returns the index of the (possibly already
// present) node for coord. Equal-by-comparator values are not duplicated.
func (r *coordRounder) add(coord float64) int {
	i := sortSearchFloat(r.vals, coord)
	if i < len(r.vals) && jsCmp(coord, r.vals[i]) == 0 {
		return i
	}
	r.vals = slices.Insert(r.vals, i, coord)
	return i
}

func sortSearchFloat(vals []float64, v float64) int {
	lo, hi := 0, len(vals)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if jsCmp(vals[mid], v) >= 0 {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	return lo
}

func (r *coordRounder) round(coord float64) float64 {
	idx := r.add(coord)
	if idx > 0 && jsCmp(r.vals[idx], r.vals[idx-1]) == 0 {
		prev := r.vals[idx-1]
		r.vals = slices.Delete(r.vals, idx, idx+1)
		return prev
	}
	if idx+1 < len(r.vals) && jsCmp(r.vals[idx], r.vals[idx+1]) == 0 {
		next := r.vals[idx+1]
		r.vals = slices.Delete(r.vals, idx, idx+1)
		return next
	}
	return coord
}

type ptRounder struct {
	x, y coordRounder
}

func (r *ptRounder) reset() {
	r.x.reset()
	r.y.reset()
	r.x.round(0) // preseed with zero
	r.y.round(0)
}

func (r *ptRounder) round(x, y float64) eventPoint {
	return eventPoint{X: r.x.round(x), Y: r.y.round(y)}
}

// exact orientation sign of the determinant; equivalent to orient2d()'s sign.
func orientSign(ax, ay, bx, by, cx, cy float64) int {
	acx, bcx := ax-cx, bx-cx
	acy, bcy := ay-cy, by-cy
	var a, b, c, d big.Rat
	a.SetFloat64(acx)
	b.SetFloat64(bcy)
	c.SetFloat64(acy)
	d.SetFloat64(bcx)
	det := new(big.Rat).Sub(new(big.Rat).Mul(&a, &b), new(big.Rat).Mul(&c, &d))
	return det.Sign()
}

func compareVectorAngles(base, e1, e2 eventPoint) int {
	switch orientSign(base.X, base.Y, e1.X, e1.Y, e2.X, e2.Y) {
	case 1:
		return -1
	case -1:
		return 1
	}
	return 0
}

func crossProduct(ax, ay, bx, by float64) float64 { return ax*by - ay*bx }

// ---------------------------------------------------------------------------
// Sweep primitives
// ---------------------------------------------------------------------------

type eventPoint struct {
	X, Y   float64
	events []*sweepEvent
}

type sweepEvent struct {
	point      *eventPoint
	isLeft     bool
	exSegment  *exSegment
	otherSE    *sweepEvent
	consumedBy *sweepEvent
}

func newSweepEvent(point *eventPoint, isLeft bool) *sweepEvent {
	e := &sweepEvent{point: point, isLeft: isLeft}
	if point.events == nil {
		point.events = []*sweepEvent{e}
	} else {
		point.events = append(point.events, e)
	}
	return e
}

func comparePoints(a, b *eventPoint) int {
	if a.X < b.X {
		return -1
	}
	if a.X > b.X {
		return 1
	}
	if a.Y < b.Y {
		return -1
	}
	if a.Y > b.Y {
		return 1
	}
	return 0
}

func (e *sweepEvent) link(other *sweepEvent) {
	otherEvents := other.point.events
	for _, evt := range otherEvents {
		e.point.events = append(e.point.events, evt)
		evt.point = e.point
	}
	e.checkForConsuming()
}

func (e *sweepEvent) checkForConsuming() {
	numEvents := len(e.point.events)
	for i := 0; i < numEvents; i++ {
		evt1 := e.point.events[i]
		if evt1.exSegment.consumedBy != nil {
			continue
		}
		for j := i + 1; j < numEvents; j++ {
			evt2 := e.point.events[j]
			if evt2.consumedBy != nil {
				continue
			}
			if evt1.otherSE.point != evt2.otherSE.point {
				continue
			}
			evt1.exSegment.consume(evt2.exSegment)
		}
	}
}

func (e *sweepEvent) getAvailableLinkedEvents() []*sweepEvent {
	var out []*sweepEvent
	for _, evt := range e.point.events {
		if evt != e && evt.exSegment.ringOut == nil && evt.exSegment.isInResult() {
			out = append(out, evt)
		}
	}
	return out
}

type sineCosine struct{ sine, cosine float64 }

func (e *sweepEvent) leftmostComparator(baseEvent *sweepEvent) func(*sweepEvent, *sweepEvent) bool {
	cache := map[*sweepEvent]sineCosine{}
	fill := func(evt *sweepEvent) sineCosine {
		next := evt.otherSE.point
		vbx, vby := baseEvent.point.X-e.point.X, baseEvent.point.Y-e.point.Y
		vx, vy := next.X-e.point.X, next.Y-e.point.Y
		l := math.Sqrt(vx*vx+vy*vy) * math.Sqrt(vbx*vbx+vby*vby)
		v := sineCosine{sine: crossProduct(vx, vy, vbx, vby) / l, cosine: (vx*vbx + vy*vby) / l}
		cache[evt] = v
		return v
	}
	return func(a, b *sweepEvent) bool {
		av, ok := cache[a]
		if !ok {
			av = fill(a)
		}
		bv, ok := cache[b]
		if !ok {
			bv = fill(b)
		}
		if av.sine >= 0 && bv.sine >= 0 {
			return av.cosine > bv.cosine
		}
		if av.sine < 0 && bv.sine < 0 {
			return av.cosine < bv.cosine
		}
		return bv.sine < av.sine
	}
}

func compareEvents(a, b *sweepEvent) int {
	ptCmp := comparePoints(a.point, b.point)
	if ptCmp != 0 {
		return ptCmp
	}
	if a.point != b.point {
		a.link(b)
	}
	if a.isLeft != b.isLeft {
		if a.isLeft {
			return 1
		}
		return -1
	}
	return compareSegments(a.exSegment, b.exSegment)
}

// ---------------------------------------------------------------------------
// Segments, rings and state
// ---------------------------------------------------------------------------

type ringIn struct {
	poly       *polyIn
	isExterior bool
}

type polyIn struct {
	exteriorRing  *ringIn
	interiorRings []*ringIn
	multiPoly     *multiPolyIn
}

type multiPolyIn struct {
	isSubject bool
}

type state struct {
	rings      []*ringIn
	windings   []int
	multiPolys []*multiPolyIn
}

type exSegment struct {
	id                   int
	leftSE, rightSE      *sweepEvent
	rings                []*ringIn
	windings             []int
	consumedBy           *exSegment
	ringOut              *ringOut
	prev                 *exSegment
	prevInResultCacheSet bool
	prevInResultCache    *exSegment
	beforeSet            bool
	beforeStateCache     *state
	afterSet             bool
	afterStateCache      *state
	isInResultSet        bool
	isInResultCache      bool
}

var segmentSequence int

func newSegment(leftSE, rightSE *sweepEvent, rings []*ringIn, windings []int) *exSegment {
	segmentSequence++
	s := &exSegment{id: segmentSequence, leftSE: leftSE, rightSE: rightSE, rings: rings, windings: windings}
	leftSE.exSegment = s
	leftSE.otherSE = rightSE
	rightSE.exSegment = s
	rightSE.otherSE = leftSE
	return s
}

func segmentFromRing(p1, p2 *eventPoint, ring *ringIn) *exSegment {
	cmp := comparePoints(p1, p2)
	var leftPt, rightPt *eventPoint
	winding := 0
	if cmp < 0 {
		leftPt, rightPt, winding = p1, p2, 1
	} else if cmp > 0 {
		leftPt, rightPt, winding = p2, p1, -1
	} else {
		return nil // degenerate; RingIn skips repeated points
	}
	return newSegment(newSweepEvent(leftPt, true), newSweepEvent(rightPt, false), []*ringIn{ring}, []int{winding})
}

func compareSegments(a, b *exSegment) int {
	alx, blx := a.leftSE.point.X, b.leftSE.point.X
	arx, brx := a.rightSE.point.X, b.rightSE.point.X
	if brx < alx {
		return 1
	}
	if arx < blx {
		return -1
	}
	aly, bly := a.leftSE.point.Y, b.leftSE.point.Y
	ary, bry := a.rightSE.point.Y, b.rightSE.point.Y
	if alx < blx {
		if bly < aly && bly < ary {
			return 1
		}
		if bly > aly && bly > ary {
			return -1
		}
		c := a.comparePoint(b.leftSE.point)
		if c < 0 {
			return 1
		}
		if c > 0 {
			return -1
		}
		c = b.comparePoint(a.rightSE.point)
		if c != 0 {
			return c
		}
		return -1
	}
	if alx > blx {
		if aly < bly && aly < bry {
			return -1
		}
		if aly > bly && aly > bry {
			return 1
		}
		c := b.comparePoint(a.leftSE.point)
		if c != 0 {
			return c
		}
		c = a.comparePoint(b.rightSE.point)
		if c < 0 {
			return 1
		}
		if c > 0 {
			return -1
		}
		return 1
	}
	if aly < bly {
		return -1
	}
	if aly > bly {
		return 1
	}
	if arx < brx {
		c := b.comparePoint(a.rightSE.point)
		if c != 0 {
			return c
		}
	}
	if arx > brx {
		c := a.comparePoint(b.rightSE.point)
		if c < 0 {
			return 1
		}
		if c > 0 {
			return -1
		}
	}
	if arx != brx {
		ay, ax := ary-aly, arx-alx
		by, bx := bry-bly, brx-blx
		if ay > ax && by < bx {
			return 1
		}
		if ay < ax && by > bx {
			return -1
		}
	}
	if arx > brx {
		return 1
	}
	if arx < brx {
		return -1
	}
	if ary < bry {
		return -1
	}
	if ary > bry {
		return 1
	}
	if a.id < b.id {
		return -1
	}
	if a.id > b.id {
		return 1
	}
	return 0
}

func (s *exSegment) replaceRightSE(newRightSE *sweepEvent) {
	s.rightSE = newRightSE
	newRightSE.exSegment = s
	newRightSE.otherSE = s.leftSE
	s.leftSE.otherSE = newRightSE
}

func (s *exSegment) bbox() (llx, lly, urx, ury float64) {
	y1, y2 := s.leftSE.point.Y, s.rightSE.point.Y
	return s.leftSE.point.X, math.Min(y1, y2), s.rightSE.point.X, math.Max(y1, y2)
}

func (s *exSegment) vector() (float64, float64) {
	return s.rightSE.point.X - s.leftSE.point.X, s.rightSE.point.Y - s.leftSE.point.Y
}

func (s *exSegment) isAnEndpoint(p *eventPoint) bool {
	return (p.X == s.leftSE.point.X && p.Y == s.leftSE.point.Y) ||
		(p.X == s.rightSE.point.X && p.Y == s.rightSE.point.Y)
}

func (s *exSegment) comparePoint(p *eventPoint) int {
	if s.isAnEndpoint(p) {
		return 0
	}
	lPt, rPt := s.leftSE.point, s.rightSE.point
	vx, vy := s.vector()
	if lPt.X == rPt.X {
		if p.X == lPt.X {
			return 0
		}
		if p.X < lPt.X {
			return 1
		}
		return -1
	}
	yDist := (p.Y - lPt.Y) / vy
	xFromYDist := lPt.X + yDist*vx
	if p.X == xFromYDist {
		return 0
	}
	xDist := (p.X - lPt.X) / vx
	yFromXDist := lPt.Y + xDist*vy
	if p.Y == yFromXDist {
		return 0
	}
	if p.Y < yFromXDist {
		return -1
	}
	return 1
}

func isInBbox(llx, lly, urx, ury float64, p *eventPoint) bool {
	return llx <= p.X && p.X <= urx && lly <= p.Y && p.Y <= ury
}

func bboxOverlap(b1llx, b1lly, b1urx, b1ury, b2llx, b2lly, b2urx, b2ury float64) (float64, float64, float64, float64, bool) {
	if b2urx < b1llx || b1urx < b2llx || b2ury < b1lly || b1ury < b2lly {
		return 0, 0, 0, 0, false
	}
	return math.Max(b1llx, b2llx), math.Max(b1lly, b2lly), math.Min(b1urx, b2urx), math.Min(b1ury, b2ury), true
}

// intersectionLines mirrors the Schneider/Eberly intersection, including its
// shortcuts for vertical/horizontal segments.
func intersectionLines(p1x, p1y, v1x, v1y, p2x, p2y, v2x, v2y float64) (float64, float64, bool) {
	if v1x == 0 {
		if v2x == 0 {
			return 0, 0, false
		}
		return p2x, p2y + v2y/v2x*(p1x-p2x), true
	}
	if v2x == 0 {
		return p1x, p1y + v1y/v1x*(p2x-p1x), true
	}
	if v1y == 0 {
		if v2y == 0 {
			return 0, 0, false
		}
		return p2x + v2x/v2y*(p1y-p2y), p1y, true
	}
	if v2y == 0 {
		return p1x + v1x/v1y*(p2y-p1y), p2y, true
	}
	kross := crossProduct(v1x, v1y, v2x, v2y)
	if kross == 0 {
		return 0, 0, false
	}
	vex, vey := p2x-p1x, p2y-p1y
	d1 := crossProduct(vex, vey, v1x, v1y) / kross
	d2 := crossProduct(vex, vey, v2x, v2y) / kross
	x1, x2 := p1x+d2*v1x, p2x+d1*v2x
	y1, y2 := p1y+d2*v1y, p2y+d1*v2y
	return (x1 + x2) / 2, (y1 + y2) / 2, true
}

func (s *exSegment) getIntersection(other *exSegment, r *ptRounder) *eventPoint {
	tlx, tly, trx, try := s.bbox()
	olx, oly, orx, ory := other.bbox()
	llx, lly, urx, ury, ok := bboxOverlap(tlx, tly, trx, try, olx, oly, orx, ory)
	if !ok {
		return nil
	}
	tlp, trp := s.leftSE.point, s.rightSE.point
	olp, orp := other.leftSE.point, other.rightSE.point
	touchesOtherLSE := isInBbox(tlx, tly, trx, try, olp) && s.comparePoint(olp) == 0
	touchesThisLSE := isInBbox(olx, oly, orx, ory, tlp) && other.comparePoint(tlp) == 0
	touchesOtherRSE := isInBbox(tlx, tly, trx, try, orp) && s.comparePoint(orp) == 0
	touchesThisRSE := isInBbox(olx, oly, orx, ory, trp) && other.comparePoint(trp) == 0
	if touchesThisLSE && touchesOtherLSE {
		if touchesThisRSE && !touchesOtherRSE {
			return trp
		}
		if !touchesThisRSE && touchesOtherRSE {
			return orp
		}
		return nil
	}
	if touchesThisLSE {
		if touchesOtherRSE && tlp.X == orp.X && tlp.Y == orp.Y {
			return nil
		}
		return tlp
	}
	if touchesOtherLSE {
		if touchesThisRSE && trp.X == olp.X && trp.Y == olp.Y {
			return nil
		}
		return olp
	}
	if touchesThisRSE && touchesOtherRSE {
		return nil
	}
	if touchesThisRSE {
		return trp
	}
	if touchesOtherRSE {
		return orp
	}
	vx, vy := s.vector()
	ovx, ovy := other.vector()
	x, y, found := intersectionLines(tlp.X, tlp.Y, vx, vy, olp.X, olp.Y, ovx, ovy)
	if !found || !isInBbox(llx, lly, urx, ury, &eventPoint{X: x, Y: y}) {
		return nil
	}
	pt := r.round(x, y)
	return &pt
}

func (s *exSegment) split(point *eventPoint) []*sweepEvent {
	var newEvents []*sweepEvent
	alreadyLinked := point.events != nil
	newLeftSE := newSweepEvent(point, true)
	newRightSE := newSweepEvent(point, false)
	oldRightSE := s.rightSE
	s.replaceRightSE(newRightSE)
	newEvents = append(newEvents, newRightSE, newLeftSE)
	newSeg := newSegment(newLeftSE, oldRightSE, append([]*ringIn(nil), s.rings...), append([]int(nil), s.windings...))
	if comparePoints(newSeg.leftSE.point, newSeg.rightSE.point) > 0 {
		newSeg.swapEvents()
	}
	if comparePoints(s.leftSE.point, s.rightSE.point) > 0 {
		s.swapEvents()
	}
	if alreadyLinked {
		newLeftSE.checkForConsuming()
		newRightSE.checkForConsuming()
	}
	return newEvents
}

func (s *exSegment) swapEvents() {
	s.rightSE, s.leftSE = s.leftSE, s.rightSE
	s.leftSE.isLeft = true
	s.rightSE.isLeft = false
	for i := range s.windings {
		s.windings[i] = -s.windings[i]
	}
}

func (s *exSegment) consume(other *exSegment) {
	consumer, consumee := s, other
	for consumer.consumedBy != nil {
		consumer = consumer.consumedBy
	}
	for consumee.consumedBy != nil {
		consumee = consumee.consumedBy
	}
	cmp := compareSegments(consumer, consumee)
	if cmp == 0 {
		return
	}
	if cmp > 0 {
		consumer, consumee = consumee, consumer
	}
	if consumer.prev == consumee {
		consumer, consumee = consumee, consumer
	}
	for _, ring := range consumee.rings {
		idx := -1
		for i, r := range consumer.rings {
			if r == ring {
				idx = i
				break
			}
		}
		if idx == -1 {
			consumer.rings = append(consumer.rings, ring)
			idx = len(consumer.rings) - 1
			consumer.windings = append(consumer.windings, 0)
		}
		for i, r := range consumee.rings {
			if r == ring {
				consumer.windings[idx] += consumee.windings[i]
				break
			}
		}
	}
	consumee.rings = nil
	consumee.windings = nil
	consumee.consumedBy = consumer
	consumee.leftSE.consumedBy = consumer.leftSE
	consumee.rightSE.consumedBy = consumer.rightSE
}

func (s *exSegment) prevInResult() *exSegment {
	if s.prevInResultCacheSet {
		return s.prevInResultCache
	}
	s.prevInResultCacheSet = true
	if s.prev == nil {
		s.prevInResultCache = nil
	} else if s.prev.isInResult() {
		s.prevInResultCache = s.prev
	} else {
		s.prevInResultCache = s.prev.prevInResult()
	}
	return s.prevInResultCache
}

func (s *exSegment) beforeState() *state {
	if s.beforeSet {
		return s.beforeStateCache
	}
	s.beforeSet = true
	if s.prev == nil {
		s.beforeStateCache = &state{}
	} else {
		seg := s.prev
		if seg.consumedBy != nil {
			seg = seg.consumedBy
		}
		s.beforeStateCache = seg.afterState()
	}
	return s.beforeStateCache
}

func (s *exSegment) afterState() *state {
	if s.afterSet {
		return s.afterStateCache
	}
	s.afterSet = true
	before := s.beforeState()
	after := &state{
		rings:      append([]*ringIn(nil), before.rings...),
		windings:   append([]int(nil), before.windings...),
		multiPolys: []*multiPolyIn{},
	}
	for i, ring := range s.rings {
		idx := -1
		for j, r := range after.rings {
			if r == ring {
				idx = j
				break
			}
		}
		if idx == -1 {
			after.rings = append(after.rings, ring)
			after.windings = append(after.windings, s.windings[i])
		} else {
			after.windings[idx] += s.windings[i]
		}
	}
	var polysAfter, polysExclude []*polyIn
	for i, w := range after.windings {
		if w == 0 {
			continue
		}
		ring := after.rings[i]
		poly := ring.poly
		if slices.Contains(polysExclude, poly) {
			continue
		}
		if ring.isExterior {
			polysAfter = append(polysAfter, poly)
		} else {
			polysExclude = append(polysExclude, poly)
			idx := slices.Index(polysAfter, poly)
			if idx >= 0 {
				polysAfter = slices.Delete(polysAfter, idx, idx+1)
			}
		}
	}
	for _, poly := range polysAfter {
		if !slices.Contains(after.multiPolys, poly.multiPoly) {
			after.multiPolys = append(after.multiPolys, poly.multiPoly)
		}
	}
	s.afterStateCache = after
	return after
}

var currentOperation string

func (s *exSegment) isInResult() bool {
	if s.consumedBy != nil {
		return false
	}
	if s.isInResultSet {
		return s.isInResultCache
	}
	s.isInResultSet = true
	mpsBefore := s.beforeState().multiPolys
	mpsAfter := s.afterState().multiPolys
	switch currentOperation {
	case "intersection":
		least, most := len(mpsBefore), len(mpsAfter)
		if most < least {
			least, most = most, least
		}
		s.isInResultCache = most == 1 && least < most
	case "xor":
		s.isInResultCache = (len(mpsBefore)-len(mpsAfter))%2 != 0
	case "difference":
		isJustSubject := func(mps []*multiPolyIn) bool {
			return len(mps) == 1 && mps[0].isSubject
		}
		s.isInResultCache = isJustSubject(mpsBefore) != isJustSubject(mpsAfter)
	default: // union
		s.isInResultCache = (len(mpsBefore) == 0) != (len(mpsAfter) == 0)
	}
	return s.isInResultCache
}

// ---------------------------------------------------------------------------
// Input construction
// ---------------------------------------------------------------------------

type exactInput struct {
	polygons [][][][]float64
}

func buildRingIn(coords [][]float64, poly *polyIn, isExterior bool, r *ptRounder) []*exSegment {
	if len(coords) == 0 {
		return nil
	}
	ring := &ringIn{poly: poly, isExterior: isExterior}
	if isExterior {
		poly.exteriorRing = ring
	} else {
		poly.interiorRings = append(poly.interiorRings, ring)
	}
	first := r.round(coords[0][0], coords[0][1])
	prev := &first
	var segs []*exSegment
	for i := 1; i < len(coords); i++ {
		p := r.round(coords[i][0], coords[i][1])
		if p.X == prev.X && p.Y == prev.Y {
			continue
		}
		if seg := segmentFromRing(prev, &p, ring); seg != nil {
			segs = append(segs, seg)
		}
		prev = &p
	}
	if first.X != prev.X || first.Y != prev.Y {
		if seg := segmentFromRing(prev, &first, ring); seg != nil {
			segs = append(segs, seg)
		}
	}
	return segs
}

func buildInput(in exactInput, isSubject bool, r *ptRounder) []*exSegment {
	mp := &multiPolyIn{isSubject: isSubject}
	var segs []*exSegment
	for _, geomPoly := range in.polygons {
		if len(geomPoly) == 0 {
			continue
		}
		poly := &polyIn{multiPoly: mp}
		segs = append(segs, buildRingIn(geomPoly[0], poly, true, r)...)
		for i := 1; i < len(geomPoly); i++ {
			segs = append(segs, buildRingIn(geomPoly[i], poly, false, r)...)
		}
	}
	return segs
}

// ---------------------------------------------------------------------------
// Queue and status tree (sorted slices with the JS comparison semantics)
// ---------------------------------------------------------------------------

type eventQueue struct{ items []*sweepEvent }

func (q *eventQueue) insert(e *sweepEvent) {
	pos := len(q.items)
	for i, item := range q.items {
		if compareEvents(e, item) < 0 {
			pos = i
			break
		}
	}
	q.items = slices.Insert(q.items, pos, e)
}

func (q *eventQueue) remove(e *sweepEvent) {
	for i, item := range q.items {
		if compareEvents(e, item) == 0 {
			q.items = slices.Delete(q.items, i, i+1)
			return
		}
	}
}

func (q *eventQueue) pop() *sweepEvent {
	if len(q.items) == 0 {
		return nil
	}
	e := q.items[0]
	q.items = q.items[1:]
	return e
}

type statusTree struct{ items []*exSegment }

func (t *statusTree) find(s *exSegment) int {
	for i, item := range t.items {
		if compareSegments(s, item) == 0 {
			return i
		}
	}
	return -1
}

func (t *statusTree) add(s *exSegment) int {
	if i := t.find(s); i >= 0 {
		return i
	}
	pos := len(t.items)
	for i, item := range t.items {
		if compareSegments(s, item) < 0 {
			pos = i
			break
		}
	}
	t.items = slices.Insert(t.items, pos, s)
	return pos
}

func (t *statusTree) remove(s *exSegment) {
	if i := t.find(s); i >= 0 {
		t.items = slices.Delete(t.items, i, i+1)
	}
}

// ---------------------------------------------------------------------------
// Sweep line
// ---------------------------------------------------------------------------

type sweepLine struct {
	queue    *eventQueue
	tree     *statusTree
	segments []*exSegment
	rounder  *ptRounder
}

func (sl *sweepLine) splitSafely(seg *exSegment, pt *eventPoint) []*sweepEvent {
	var newEvents []*sweepEvent
	sl.tree.remove(seg)
	rightSE := seg.rightSE
	sl.queue.remove(rightSE)
	newEvents = append(newEvents, seg.split(pt)...)
	newEvents = append(newEvents, rightSE)
	if seg.consumedBy == nil {
		sl.tree.add(seg)
	}
	return newEvents
}

func (sl *sweepLine) process(event *sweepEvent) []*sweepEvent {
	var newEvents []*sweepEvent
	seg := event.exSegment
	if event.consumedBy != nil {
		if event.isLeft {
			sl.queue.remove(event.otherSE)
		} else {
			sl.tree.remove(seg)
		}
		return newEvents
	}
	node := -1
	if event.isLeft {
		node = sl.tree.add(seg)
	} else {
		node = sl.tree.find(seg)
	}
	if node < 0 {
		return newEvents // JS throws; treat as failure and fall back
	}
	var prevSeg, nextSeg *exSegment
	for i := node - 1; i >= 0; i-- {
		if sl.tree.items[i].consumedBy == nil {
			prevSeg = sl.tree.items[i]
			break
		}
	}
	for i := node + 1; i < len(sl.tree.items); i++ {
		if sl.tree.items[i].consumedBy == nil {
			nextSeg = sl.tree.items[i]
			break
		}
	}
	if event.isLeft {
		var prevMySplitter, nextMySplitter *eventPoint
		if prevSeg != nil {
			if inter := prevSeg.getIntersection(seg, sl.rounder); inter != nil {
				if !seg.isAnEndpoint(inter) {
					prevMySplitter = inter
				}
				if !prevSeg.isAnEndpoint(inter) {
					newEvents = append(newEvents, sl.splitSafely(prevSeg, inter)...)
				}
			}
		}
		if nextSeg != nil {
			if inter := nextSeg.getIntersection(seg, sl.rounder); inter != nil {
				if !seg.isAnEndpoint(inter) {
					nextMySplitter = inter
				}
				if !nextSeg.isAnEndpoint(inter) {
					newEvents = append(newEvents, sl.splitSafely(nextSeg, inter)...)
				}
			}
		}
		if prevMySplitter != nil || nextMySplitter != nil {
			var splitter *eventPoint
			if prevMySplitter == nil {
				splitter = nextMySplitter
			} else if nextMySplitter == nil {
				splitter = prevMySplitter
			} else if comparePoints(prevMySplitter, nextMySplitter) <= 0 {
				splitter = prevMySplitter
			} else {
				splitter = nextMySplitter
			}
			sl.queue.remove(seg.rightSE)
			newEvents = append(newEvents, seg.rightSE)
			newEvents = append(newEvents, seg.split(splitter)...)
		}
		if len(newEvents) > 0 {
			sl.tree.remove(seg)
			newEvents = append(newEvents, event)
		} else {
			sl.segments = append(sl.segments, seg)
			seg.prev = prevSeg
		}
	} else {
		if prevSeg != nil && nextSeg != nil {
			if inter := prevSeg.getIntersection(nextSeg, sl.rounder); inter != nil {
				if !prevSeg.isAnEndpoint(inter) {
					newEvents = append(newEvents, sl.splitSafely(prevSeg, inter)...)
				}
				if !nextSeg.isAnEndpoint(inter) {
					newEvents = append(newEvents, sl.splitSafely(nextSeg, inter)...)
				}
			}
		}
		sl.tree.remove(seg)
	}
	return newEvents
}

// ---------------------------------------------------------------------------
// Output assembly
// ---------------------------------------------------------------------------

type ringOut struct {
	events          []*sweepEvent
	poly            *polyOut
	isExteriorSet   bool
	isExteriorCache bool
	enclosingSet    bool
	enclosingCache  *ringOut
}

func newRingOut(events []*sweepEvent) *ringOut {
	r := &ringOut{events: events}
	for _, evt := range events {
		evt.exSegment.ringOut = r
	}
	return r
}

func ringOutFactory(allSegments []*exSegment) ([]*ringOut, error) {
	var ringsOut []*ringOut
	for _, seg := range allSegments {
		if !seg.isInResult() || seg.ringOut != nil {
			continue
		}
		event := seg.leftSE
		nextEvent := seg.rightSE
		events := []*sweepEvent{event}
		startingPoint := event.point
		type intersectionLE struct {
			index int
			point *eventPoint
		}
		var intersectionLEs []intersectionLE
		for {
			prevEvent := event
			event = nextEvent
			events = append(events, event)
			if event.point == startingPoint {
				break
			}
			for {
				availableLEs := event.getAvailableLinkedEvents()
				if len(availableLEs) == 0 {
					return nil, ErrUnionFailed
				}
				if len(availableLEs) == 1 {
					nextEvent = availableLEs[0].otherSE
					break
				}
				indexLE := -1
				for j := range intersectionLEs {
					if intersectionLEs[j].point == event.point {
						indexLE = j
						break
					}
				}
				if indexLE >= 0 {
					cut := intersectionLEs[indexLE]
					intersectionLEs = intersectionLEs[indexLE:]
					ringEvents := events[cut.index:]
					events = events[:cut.index]
					ringEvents = append([]*sweepEvent{ringEvents[0].otherSE}, ringEvents...)
					slices.Reverse(ringEvents)
					ringsOut = append(ringsOut, newRingOut(ringEvents))
					continue
				}
				intersectionLEs = append(intersectionLEs, intersectionLE{index: len(events), point: event.point})
				availableLEs = slices.Clone(availableLEs)
				slices.SortStableFunc(availableLEs, func(a, b *sweepEvent) int {
					less := event.leftmostComparator(prevEvent)
					switch {
					case less(a, b):
						return -1
					case less(b, a):
						return 1
					}
					return 0
				})
				nextEvent = availableLEs[0].otherSE
				break
			}
		}
		ringsOut = append(ringsOut, newRingOut(events))
	}
	return ringsOut, nil
}

func (r *ringOut) getGeom() [][]float64 {
	prevPt := r.events[0].point
	points := []*eventPoint{prevPt}
	for i := 1; i < len(r.events)-1; i++ {
		pt := r.events[i].point
		nextPt := r.events[i+1].point
		if compareVectorAngles(*pt, *prevPt, *nextPt) == 0 {
			continue
		}
		points = append(points, pt)
		prevPt = pt
	}
	if len(points) == 1 {
		return nil
	}
	pt := points[0]
	nextPt := points[1]
	if compareVectorAngles(*pt, *prevPt, *nextPt) == 0 {
		points = points[1:]
	}
	points = append(points, points[0])
	ordered := make([][]float64, 0, len(points))
	if r.isExteriorRing() {
		for _, p := range points {
			ordered = append(ordered, []float64{p.X, p.Y})
		}
	} else {
		for i := len(points) - 1; i >= 0; i-- {
			p := points[i]
			ordered = append(ordered, []float64{p.X, p.Y})
		}
	}
	return ordered
}

func (r *ringOut) enclosingRing() *ringOut {
	if !r.enclosingSet {
		r.enclosingSet = true
		r.enclosingCache = r.calcEnclosingRing()
	}
	return r.enclosingCache
}

func (r *ringOut) calcEnclosingRing() *ringOut {
	leftMostEvt := r.events[0]
	for _, evt := range r.events[1:] {
		if compareEvents(leftMostEvt, evt) > 0 {
			leftMostEvt = evt
		}
	}
	prevSeg := leftMostEvt.exSegment.prevInResult()
	var prevPrevSeg *exSegment
	if prevSeg != nil {
		prevPrevSeg = prevSeg.prevInResult()
	}
	for {
		if prevSeg == nil {
			return nil
		}
		if prevPrevSeg == nil {
			return prevSeg.ringOut
		}
		if prevPrevSeg.ringOut != prevSeg.ringOut {
			if prevPrevSeg.ringOut.enclosingRing() != prevSeg.ringOut {
				return prevSeg.ringOut
			}
			return prevSeg.ringOut.enclosingRing()
		}
		prevSeg = prevPrevSeg.prevInResult()
		if prevSeg != nil {
			prevPrevSeg = prevSeg.prevInResult()
		} else {
			prevPrevSeg = nil
		}
	}
}

func (r *ringOut) isExteriorRing() bool {
	if !r.isExteriorSet {
		r.isExteriorSet = true
		enclosing := r.enclosingRing()
		r.isExteriorCache = enclosing == nil || !enclosing.isExteriorRing()
	}
	return r.isExteriorCache
}

type polyOut struct {
	exteriorRing  *ringOut
	interiorRings []*ringOut
}

func (p *polyOut) getGeom() [][][]float64 {
	ext := p.exteriorRing.getGeom()
	if ext == nil {
		return nil
	}
	geom := [][][]float64{ext}
	for _, ring := range p.interiorRings {
		if g := ring.getGeom(); g != nil {
			geom = append(geom, g)
		}
	}
	return geom
}

func composePolys(rings []*ringOut) []*polyOut {
	var polys []*polyOut
	for _, ring := range rings {
		if ring.poly != nil {
			continue
		}
		if ring.isExteriorRing() {
			polys = append(polys, &polyOut{exteriorRing: ring})
			ring.poly = polys[len(polys)-1]
		} else {
			enclosing := ring.enclosingRing()
			if enclosing == nil {
				continue
			}
			if enclosing.poly == nil {
				p := &polyOut{exteriorRing: enclosing}
				enclosing.poly = p
				polys = append(polys, p)
			}
			enclosing.poly.interiorRings = append(enclosing.poly.interiorRings, ring)
			ring.poly = enclosing.poly
		}
	}
	return polys
}

// exactUnion performs one polygon-clipping style union operation. Each input
// is a polygon or multipolygon (rings with their holes).
func exactUnion(inputs []exactInput) (MultiPolygon, error) {
	currentOperation = "union"
	r := &ptRounder{}
	r.reset()
	var segs []*exSegment
	for i, in := range inputs {
		segs = append(segs, buildInput(in, i == 0, r)...)
	}
	queue := &eventQueue{}
	for _, seg := range segs {
		queue.insert(seg.leftSE)
		queue.insert(seg.rightSE)
	}
	sl := &sweepLine{queue: queue, tree: &statusTree{}, rounder: r}
	for {
		evt := queue.pop()
		if evt == nil {
			break
		}
		newEvents := sl.process(evt)
		for _, ne := range newEvents {
			if ne.consumedBy == nil {
				queue.insert(ne)
			}
		}
	}
	r.reset()
	rings, err := ringOutFactory(sl.segments)
	if err != nil {
		return nil, err
	}
	polys := composePolys(rings)
	out := make(MultiPolygon, 0, len(polys))
	for _, poly := range polys {
		geom := poly.getGeom()
		if geom == nil {
			continue
		}
		p := make(Polygon, 0, len(geom))
		for _, ring := range geom {
			r := make(Ring, 0, len(ring))
			for _, pt := range ring {
				r = append(r, Point{X: pt[0], Y: pt[1]})
			}
			p = append(p, r)
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, ErrUnionFailed
	}
	return out, nil
}

func shapeToInputs(shape MultiPolygon) []exactInput {
	inputs := make([]exactInput, 0, len(shape))
	for _, poly := range shape {
		coords := make([][][]float64, 0, len(poly))
		for _, ring := range poly {
			r := make([][]float64, 0, len(ring))
			for _, p := range ring {
				r = append(r, []float64{p.X, p.Y})
			}
			coords = append(coords, r)
		}
		inputs = append(inputs, exactInput{polygons: [][][][]float64{coords}})
	}
	return inputs
}

func polygonsToInputs(polys []Polygon) []exactInput {
	inputs := make([]exactInput, 0, len(polys))
	for _, poly := range polys {
		coords := make([][][]float64, 0, len(poly))
		for _, ring := range poly {
			r := make([][]float64, 0, len(ring))
			for _, p := range ring {
				r = append(r, []float64{p.X, p.Y})
			}
			coords = append(coords, r)
		}
		inputs = append(inputs, exactInput{polygons: [][][][]float64{coords}})
	}
	return inputs
}

// exactUnionInputs first tries one batch union and then the sequential
// accumulation used by the v6 capture helper when the batch fails.
func exactUnionInputs(inputs []exactInput) (MultiPolygon, error) {
	if len(inputs) == 0 {
		return nil, ErrEmpty
	}
	shape, err := exactUnion(inputs)
	if err == nil {
		return shape, nil
	}
	acc := inputs[:1]
	for _, next := range inputs[1:] {
		combined := append(append([]exactInput(nil), acc...), next)
		accShape, e := exactUnion(combined)
		if e != nil {
			return nil, e
		}
		acc = shapeToInputs(accShape)
	}
	return exactUnion(acc)
}

func translateShape(shape MultiPolygon, ox, oy float64) {
	for i := range shape {
		for j := range shape[i] {
			for k := range shape[i][j] {
				shape[i][j][k].X += ox
				shape[i][j][k].Y += oy
			}
		}
	}
}
