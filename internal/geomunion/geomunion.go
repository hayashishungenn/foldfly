// Package geomunion provides a pure-Go, stdlib-only polygon boolean union.
//
// Algorithm provenance: the sweep-line/arrangement design follows the
// Martinez–Rueda–Feiro polygon boolean algorithm, as popularised by the
// polygon-clipping library (https://github.com/mfogel/polygon-clipping),
// which is distributed under the MIT license. This is original Go code
// written for this project; no copyright ownership over the upstream
// algorithm or its authors is asserted here, and each upstream project keeps
// its own notices.
//
// Permission is hereby granted, free of charge, to any person obtaining a
// copy of this software and associated documentation files (the "Software"),
// to deal in the Software without restriction, including without limitation
// the rights to use, copy, modify, merge, publish, distribute, sublicense,
// and/or sell copies of the Software, and to permit persons to whom the
// Software is furnished to do so, subject to the following conditions:
//
// The above copyright notice (where applicable) and this permission notice
// shall be included in all copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING
// FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS
// IN THE SOFTWARE.
package geomunion

import (
	"errors"
	"math"
)

// Point is a coordinate in sheet/local metres.
type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Ring is a polygon boundary. The closing point may be present or omitted.
type Ring []Point

// Polygon is an exterior ring followed by zero or more hole rings.
type Polygon []Ring

// MultiPolygon is the union result. Each ring repeats its first point at the
// end, matching the shape returned by polygon-clipping.
type MultiPolygon []Polygon

var (
	// ErrEmpty mirrors the "empty" error of the TS captureMerge helper.
	ErrEmpty = errors.New("empty")
	// ErrNoValidRing mirrors "no valid ring" when every ring is filtered.
	ErrNoValidRing = errors.New("no valid ring")
	// ErrUnionFailed is returned when no snap grid can produce a topology.
	ErrUnionFailed = errors.New("union failed")
)

// snapScales are the sub-micrometre grids used by the TS baseline.
var snapScales = [...]float64{1e9, 1e8, 1e7}

const minRingArea = 1e-12

// Merge unions independent rings with the TS merge() pipeline: translate to a
// local frame, snap at successively coarser grids, drop rings whose area is
// <= 1e-12, try a batch union and fall back to sequential pairwise unions,
// then translate back. Errors use the same text as the v6 TS baseline.
func Merge(rings []Ring) (MultiPolygon, error) {
	if len(rings) == 0 {
		return nil, ErrEmpty
	}
	ox, oy := math.Inf(1), math.Inf(1)
	for _, r := range rings {
		for _, p := range r {
			if p.X < ox {
				ox = p.X
			}
			if p.Y < oy {
				oy = p.Y
			}
		}
	}
	if math.IsInf(ox, 1) || math.IsInf(oy, 1) {
		return nil, ErrEmpty
	}
	var failure error = ErrUnionFailed
	for _, scale := range snapScales {
		polys := make([]Polygon, 0, len(rings))
		for _, r := range rings {
			snapped := make(Ring, 0, len(r))
			for _, p := range r {
				q := Point{X: math.Round((p.X-ox)*scale) / scale, Y: math.Round((p.Y-oy)*scale) / scale}
				if n := len(snapped); n > 0 && snapped[n-1] == q {
					continue
				}
				snapped = append(snapped, q)
			}
			if n := len(snapped); n > 1 && snapped[0] == snapped[n-1] {
				snapped = snapped[:n-1]
			}
			if len(snapped) < 3 || math.Abs(signedArea(snapped)) <= minRingArea {
				continue
			}
			polys = append(polys, Polygon{snapped})
		}
		if len(polys) == 0 {
			failure = ErrNoValidRing
			continue
		}
		shape, err := union(polys, ox, oy)
		if err == nil {
			return shape, nil
		}
		failure = err
		// Batch union can fail on near-coincident edges; the baseline retries
		// one input at a time. Our arrangement is deterministic, but keep the
		// same recovery path so callers see identical success/failure class.
		if len(polys) > 1 {
			shape, err = union(polys[:1], ox, oy)
			for _, poly := range polys[1:] {
				if err != nil {
					break
				}
				var next MultiPolygon
				next, err = union(append(append(MultiPolygon{}, shape...), poly), ox, oy)
				shape = next
			}
			if err == nil {
				return shape, nil
			}
			failure = err
		}
	}
	return nil, failure
}

// Union computes the boolean union of whole polygons (first ring exterior,
// remaining rings holes). Coordinates are used as-is, without snapping.
func Union(polys ...Polygon) (MultiPolygon, error) {
	if len(polys) == 0 {
		return nil, ErrEmpty
	}
	return union(polys, 0, 0)
}

// SignedArea is the translation-stable shoelace area used for ring filtering.
func SignedArea(r Ring) float64 { return signedArea(r) }

func signedArea(r Ring) float64 {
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

// Area returns the total signed area of a shape (holes subtract).
func Area(m MultiPolygon) float64 {
	sum := 0.0
	for _, poly := range m {
		for i, r := range poly {
			if i == 0 {
				sum += SignedArea(r)
			} else {
				// polygon-clipping keeps hole rings clockwise, so their signed
				// area is negative and the sign must not be applied twice.
				sum -= math.Abs(SignedArea(r))
			}
		}
	}
	return sum
}

// Centroid returns the area-weighted centroid of a shape.
func Centroid(m MultiPolygon) Point {
	var sum, x, y float64
	for _, poly := range m {
		for i, r := range poly {
			if n := len(r); n > 1 && r[0] == r[n-1] {
				r = r[:n-1]
			}
			if len(r) < 3 {
				continue
			}
			a := math.Abs(SignedArea(r))
			if a <= 0 {
				continue
			}
			c := ringCentroid(r)
			sign := 1.0
			if i > 0 {
				sign = -1
			}
			w := sign * a
			sum += w
			x += w * c.X
			y += w * c.Y
		}
	}
	if math.Abs(sum) < minRingArea {
		return Point{}
	}
	return Point{X: x / sum, Y: y / sum}
}

func ringCentroid(r Ring) Point {
	if n := len(r); n > 1 && r[0] == r[n-1] {
		r = r[:n-1]
	}
	ox, oy := r[0].X, r[0].Y
	var sum, x, y float64
	for i := range r {
		a, b := r[i], r[(i+1)%len(r)]
		cross := (a.X-ox)*(b.Y-oy) - (b.X-ox)*(a.Y-oy)
		sum += cross
		x += (a.X + b.X - 2*ox) * cross
		y += (a.Y + b.Y - 2*oy) * cross
	}
	if math.Abs(sum) < minRingArea {
		return Point{X: ox, Y: oy}
	}
	return Point{X: ox + x/(3*sum), Y: oy + y/(3*sum)}
}
