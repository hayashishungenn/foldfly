package fold

import "math"

// Point is a sheet coordinate in metres.
type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Polygon is a convex fragment; the first point is not repeated.
type Polygon []Point

// SignedArea shifts the origin to the first vertex to avoid cancellation.
func SignedArea(p Polygon) float64 {
	if len(p) < 3 {
		return 0
	}
	origin := p[0]
	sum := 0.0
	for i := range p {
		a, b := p[i], p[(i+1)%len(p)]
		sum += (a.X-origin.X)*(b.Y-origin.Y) - (b.X-origin.X)*(a.Y-origin.Y)
	}
	return sum / 2
}

func Area(p Polygon) float64 { return math.Abs(SignedArea(p)) }

func Centroid(p Polygon) Point {
	if len(p) < 3 {
		return Point{}
	}
	origin := p[0]
	sum, x, y := 0.0, 0.0, 0.0
	for i := range p {
		a, b := p[i], p[(i+1)%len(p)]
		ax, ay := a.X-origin.X, a.Y-origin.Y
		bx, by := b.X-origin.X, b.Y-origin.Y
		cross := ax*by - bx*ay
		sum += cross
		x += (ax + bx) * cross
		y += (ay + by) * cross
	}
	if math.Abs(sum) < EPS_AREA*2 {
		return Point{}
	}
	return Point{X: origin.X + x/(3*sum), Y: origin.Y + y/(3*sum)}
}

func Side(p, a, b Point) float64 {
	return (b.X-a.X)*(p.Y-a.Y) - (b.Y-a.Y)*(p.X-a.X)
}

func Reflect(p, a, b Point) Point {
	dx, dy := b.X-a.X, b.Y-a.Y
	t := ((p.X-a.X)*dx + (p.Y-a.Y)*dy) / (dx*dx + dy*dy)
	return Point{X: 2*(a.X+t*dx) - p.X, Y: 2*(a.Y+t*dy) - p.Y}
}

// Clip keeps the half-plane where Side(v,a,b)*sign >= -EPS_CLIP.
func Clip(p Polygon, a, b Point, sign float64) Polygon {
	out := make(Polygon, 0, len(p)+1)
	for i := range p {
		v := p[i]
		w := p[(i+1)%len(p)]
		d := Side(v, a, b) * sign
		e := Side(w, a, b) * sign
		if d >= -EPS_CLIP {
			out = append(out, v)
		}
		if (d > EPS_CLIP && e < -EPS_CLIP) || (d < -EPS_CLIP && e > EPS_CLIP) {
			t := d / (d - e)
			out = append(out, Point{X: v.X + t*(w.X-v.X), Y: v.Y + t*(w.Y-v.Y)})
		}
	}
	return out
}

func Valid(p Polygon) bool { return len(p) >= 3 && Area(p) > EPS_AREA }

func signFloat(x float64) float64 {
	if x > 0 {
		return 1
	}
	if x < 0 {
		return -1
	}
	return 0
}
