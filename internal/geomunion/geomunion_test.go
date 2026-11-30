package geomunion

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	goldenPath = "../../tests/golden/v6/geomunion/cases.json"
	areaTol    = 1e-9
	coordTol   = 1e-7
)

var vertexRepresentationDiffs []string

type goldXY struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type goldPoint [2]float64

type goldenCase struct {
	Case     string          `json:"case"`
	Kind     string          `json:"kind"`
	Inputs   [][]goldXY      `json:"inputs"`
	Shape    [][][]goldPoint `json:"shape"`
	Outputs  [][][]goldPoint `json:"outputs"`
	Scales   []float64       `json:"scales"`
	Attempts int             `json:"attempts"`
	Error    string          `json:"error"`
}

func loadGolden(t *testing.T) []goldenCase {
	t.Helper()
	data, err := os.ReadFile(filepath.FromSlash(goldenPath))
	if err != nil {
		t.Fatalf("read golden fixture: %v", err)
	}
	var cases []goldenCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatalf("decode golden fixture: %v", err)
	}
	if len(cases) != 21 {
		t.Fatalf("golden fixture has %d cases, want 21", len(cases))
	}
	return cases
}

func shapeOf(g [][][]goldPoint) MultiPolygon {
	out := make(MultiPolygon, len(g))
	for i, poly := range g {
		out[i] = make(Polygon, len(poly))
		for j, ring := range poly {
			out[i][j] = make(Ring, len(ring))
			for k, p := range ring {
				out[i][j][k] = Point{X: p[0], Y: p[1]}
			}
		}
	}
	return out
}

func ringsOf(g [][]goldXY) []Ring {
	out := make([]Ring, len(g))
	for i, ring := range g {
		out[i] = make(Ring, len(ring))
		for j, p := range ring {
			out[i][j] = Point{X: p.X, Y: p.Y}
		}
	}
	return out
}

func rect(x0, y0, x1, y1 float64) Ring {
	return Ring{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}
}

// syntheticInputs mirrors scripts/export-golden.ts captureMerge inputs for
// cases whose JSON records inputs: null.
func syntheticInputs(name string) (rings []Ring, direct Polygon) {
	switch name {
	case "synthetic/identical-overlap":
		return []Ring{rect(0, 0, 1, 1), rect(0, 0, 1, 1)}, nil
	case "synthetic/duplicate-vertices":
		return []Ring{{{0, 0}, {0, 0}, {2, 0}, {2, 1}, {0, 1}, {0, 0}}}, nil
	case "synthetic/near-coincident-1e-10":
		return []Ring{rect(0, 0, 1, 1), rect(1e-10, 0, 2, 1)}, nil
	case "synthetic/translated-1e6":
		return []Ring{rect(1e6, 1e6, 1e6+1, 1e6+1), rect(1e6+0.5, 1e6, 1e6+1.5, 1e6+1)}, nil
	case "synthetic/degenerate-area-filtered":
		return []Ring{rect(0, 0, 1e-7, 1e-6)}, nil
	case "synthetic/empty":
		return nil, nil
	case "synthetic/hole-rings":
		return nil, Polygon{
			{{0, 0}, {4, 0}, {4, 4}, {0, 4}, {0, 0}},
			{{1, 1}, {1, 3}, {3, 3}, {3, 1}, {1, 1}},
		}
	}
	return nil, nil
}

func dist(a, b Point) float64 { return math.Hypot(a.X-b.X, a.Y-b.Y) }

func dedupe(r Ring, tol float64) Ring {
	out := make(Ring, 0, len(r))
	for _, p := range r {
		if len(out) == 0 || dist(out[len(out)-1], p) > tol {
			out = append(out, p)
		}
	}
	if len(out) > 1 && dist(out[0], out[len(out)-1]) <= tol {
		out = out[:len(out)-1]
	}
	return out
}

// verticesMatch allows a different starting vertex (polygon-clipping and this
// sweep may close a ring at a different endpoint) and ignores near-coincident
// duplicate vertices introduced by the JS snapping pipeline.
func verticesMatch(got, want Ring) (bool, string) {
	g, w := dedupe(got, coordTol), dedupe(want, coordTol)
	if len(g) != len(w) {
		return false, "vertex count"
	}
	for shift := 0; shift < len(w); shift++ {
		ok := true
		for i := range g {
			if dist(g[i], w[(i+shift)%len(w)]) > coordTol {
				ok = false
				break
			}
		}
		if ok {
			return true, ""
		}
	}
	for shift := 0; shift < len(w); shift++ {
		start := len(w) - 1 - shift
		ok := true
		for i := range g {
			if dist(g[i], w[(start-i+len(w))%len(w)]) > coordTol {
				ok = false
				break
			}
		}
		if ok {
			return true, ""
		}
	}
	return false, "vertex coordinates"
}

func pointSegDistance(p, a, b Point) float64 {
	dx, dy := b.X-a.X, b.Y-a.Y
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return dist(p, a)
	}
	t := ((p.X-a.X)*dx + (p.Y-a.Y)*dy) / l2
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return dist(p, Point{X: a.X + t*dx, Y: a.Y + t*dy})
}

// ringHausdorff checks that both polylines trace the same geometry even when
// one carries extra collinear subdivision vertices or a different start point.
func ringHausdorff(a, b Ring) float64 {
	maximum := 0.0
	for _, pair := range [][2]Ring{{a, b}, {b, a}} {
		src, dst := pair[0], pair[1]
		n := len(dst)
		if n > 1 && dst[0] == dst[n-1] {
			n--
		}
		if n < 2 {
			return math.Inf(1)
		}
		for _, p := range src {
			best := math.Inf(1)
			for i := 0; i < n; i++ {
				d := pointSegDistance(p, dst[i], dst[(i+1)%n])
				if d < best {
					best = d
				}
			}
			maximum = math.Max(maximum, best)
		}
	}
	return maximum
}

func ringMetric(r Ring) (float64, Point) {
	r = dedupe(r, coordTol)
	return math.Abs(SignedArea(r)), Centroid(MultiPolygon{Polygon{r}})
}

func compareShapes(got, want MultiPolygon) (hard, soft []string) {
	if len(got) != len(want) {
		return []string{"polygon count"}, nil
	}
	used := make([]bool, len(got))
	for _, wp := range want {
		best, bestDist := -1, math.Inf(1)
		wc := Centroid(MultiPolygon{wp})
		for j, gp := range got {
			if used[j] {
				continue
			}
			d := dist(Centroid(MultiPolygon{gp}), wc)
			if d < bestDist {
				best, bestDist = j, d
			}
		}
		if best < 0 || bestDist > coordTol {
			hard = append(hard, "polygon topology/centroid")
			continue
		}
		used[best] = true
		gp := got[best]
		if len(gp) != len(wp) {
			hard = append(hard, "ring/hole count")
			continue
		}
		for j := range wp {
			wa, wc := ringMetric(wp[j])
			ga, gc := ringMetric(gp[j])
			if math.Abs(wa-ga) > areaTol {
				hard = append(hard, "ring area")
			}
			if dist(wc, gc) > areaTol {
				hard = append(hard, "ring centroid")
			}
			if ok, why := verticesMatch(gp[j], wp[j]); !ok {
				if ringHausdorff(gp[j], wp[j]) <= coordTol {
					soft = append(soft, why+" (geometry-equivalent)")
				} else {
					hard = append(hard, why)
				}
			}
		}
	}
	wa, wc := math.Abs(Area(want)), Centroid(want)
	ga, gc := math.Abs(Area(got)), Centroid(got)
	if math.Abs(wa-ga) > areaTol {
		hard = append(hard, "total area")
	}
	if dist(wc, gc) > areaTol {
		hard = append(hard, "total centroid")
	}
	return hard, soft
}

func TestGoldenGeomUnion(t *testing.T) {
	cases := loadGolden(t)
	failures := 0
	for _, tc := range cases {
		t.Run(tc.Case, func(t *testing.T) {
			var got MultiPolygon
			var err error
			if strings.HasPrefix(tc.Case, "synthetic/") {
				rings, direct := syntheticInputs(tc.Case)
				if direct != nil {
					got, err = Union(direct)
				} else {
					got, err = Merge(rings)
				}
			} else {
				got, err = Merge(ringsOf(tc.Inputs))
			}
			want := shapeOf(tc.Outputs)
			if len(want) == 0 {
				want = shapeOf(tc.Shape)
			}
			if tc.Error != "" {
				msg := strings.TrimPrefix(tc.Error, "Error: ")
				if err == nil {
					t.Errorf("expected error %q, got shape %v", msg, got)
					failures++
					return
				}
				if err.Error() != msg {
					t.Errorf("error = %q, want %q", err.Error(), msg)
					failures++
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			hard, soft := compareShapes(got, want)
			if len(soft) > 0 {
				t.Logf("known vertex representation difference: %s", strings.Join(soft, ", "))
				vertexRepresentationDiffs = append(vertexRepresentationDiffs, tc.Case)
			}
			if len(hard) > 0 {
				t.Errorf("golden mismatch: %s", strings.Join(hard, ", "))
				t.Logf("got:  %s", formatShape(got))
				t.Logf("want: %s", formatShape(want))
				failures++
			}
		})
	}
	if len(vertexRepresentationDiffs) > 0 {
		t.Logf("geometry-equivalent vertex differences in %d cases: %s",
			len(vertexRepresentationDiffs), strings.Join(vertexRepresentationDiffs, ", "))
	}
	if failures > 0 {
		t.Errorf("%d/%d golden cases failed", failures, len(cases))
	}
}

func formatShape(s MultiPolygon) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, p := range s {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteByte('[')
		for j, r := range p {
			if j > 0 {
				b.WriteByte('/')
			}
			b.WriteString("[")
			for k, pt := range r {
				if k > 0 {
					b.WriteByte(' ')
				}
				b.WriteString(fmtPoint(pt))
			}
			b.WriteString("]")
		}
		b.WriteByte(']')
	}
	b.WriteByte(']')
	return b.String()
}

func fmtPoint(p Point) string {
	return fmt.Sprintf("(%.9f,%.9f)", p.X, p.Y)
}

func TestWingAreaVsGoldenStrict(t *testing.T) {
	const strictTol = 1e-12
	for _, tc := range loadGolden(t) {
		switch tc.Case {
		case "dart/wings", "mach5/wings", "nakamura/wings":
		default:
			continue
		}
		t.Run(tc.Case, func(t *testing.T) {
			got, err := Merge(ringsOf(tc.Inputs))
			if err != nil {
				t.Fatal(err)
			}
			want := shapeOf(tc.Outputs)
			d := Area(got) - Area(want)
			t.Logf("got %.18g want %.18g delta %.3g", Area(got), Area(want), d)
			if math.Abs(d) > strictTol {
				t.Errorf("wing area delta %.3g exceeds %.3g", d, strictTol)
			}
		})
	}
}

func TestFocusedCases(t *testing.T) {
	t.Run("translated-1e6", func(t *testing.T) {
		rings, _ := syntheticInputs("synthetic/translated-1e6")
		got, err := Merge(rings)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || len(got[0]) != 1 {
			t.Fatalf("shape = %s", formatShape(got))
		}
		if a := Area(got); math.Abs(a-1.5) > areaTol {
			t.Errorf("area = %.15g, want 1.5", a)
		}
	})
	t.Run("hole-preserved", func(t *testing.T) {
		_, poly := syntheticInputs("synthetic/hole-rings")
		got, err := Union(poly)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || len(got[0]) != 2 {
			t.Fatalf("want one polygon with exterior and hole, got %s", formatShape(got))
		}
		if a := Area(got); math.Abs(a-12) > areaTol {
			t.Errorf("area = %.15g, want 12", a)
		}
		if SignedArea(got[0][0]) <= 0 || SignedArea(got[0][1]) >= 0 {
			t.Errorf("orientation not preserved: %s", formatShape(got))
		}
	})
	t.Run("empty", func(t *testing.T) {
		if _, err := Merge(nil); err != ErrEmpty {
			t.Errorf("Merge(nil) error = %v, want ErrEmpty", err)
		}
		if _, err := Union(); err != ErrEmpty {
			t.Errorf("Union() error = %v, want ErrEmpty", err)
		}
	})
	t.Run("degenerate-filtered", func(t *testing.T) {
		rings, _ := syntheticInputs("synthetic/degenerate-area-filtered")
		if _, err := Merge(rings); err != ErrNoValidRing {
			t.Errorf("error = %v, want ErrNoValidRing", err)
		}
	})
	t.Run("overlap-and-disjoint", func(t *testing.T) {
		got, err := Merge([]Ring{
			rect(0, 0, 2, 2), rect(1, 1, 3, 3), rect(5, 0, 6, 1),
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || math.Abs(Area(got)-8) > areaTol {
			t.Errorf("shape = %s, area = %.15g want 8", formatShape(got), Area(got))
		}
	})
}
