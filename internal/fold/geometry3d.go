package fold

import "math"

// Point3 is a spatial coordinate in metres, independent of any renderer.
type Point3 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

// RotateAroundAxis applies Rodrigues' formula about the oriented 3D segment.
func RotateAroundAxis(point, a, b Point3, angle float64) (Point3, error) {
	dx, dy, dz := b.X-a.X, b.Y-a.Y, b.Z-a.Z
	length := math.Sqrt(dx*dx + dy*dy + dz*dz)
	if length < EPS_VECTOR || math.IsInf(length, 0) || math.IsNaN(length) {
		return Point3{}, errInvalidCrease
	}
	if math.IsNaN(angle) || math.IsInf(angle, 0) {
		return Point3{}, errInvalidAngle
	}
	ux, uy, uz := dx/length, dy/length, dz/length
	x, y, z := point.X-a.X, point.Y-a.Y, point.Z-a.Z
	c, s := math.Cos(angle), math.Sin(angle)
	dot := ux*x + uy*y + uz*z
	return Point3{
		X: a.X + x*c + (uy*z-uz*y)*s + ux*dot*(1-c),
		Y: a.Y + y*c + (uz*x-ux*z)*s + uy*dot*(1-c),
		Z: a.Z + z*c + (ux*y-uy*x)*s + uz*dot*(1-c),
	}, nil
}

// DeployWing rotates a clipped face 90 degrees about its actual sloped root.
func DeployWing(face Polygon, center float64, rootA, rootB Point, side string) ([]Point3, error) {
	if rootA.X < center-EPS_VECTOR || rootB.X < center-EPS_VECTOR {
		return nil, errInvalidWingRoot
	}
	axis := func(p Point) Point3 {
		return Point3{X: center, Y: p.Y, Z: -(p.X - center)}
	}
	if math.Abs(rootA.Y-rootB.Y) < EPS_VECTOR {
		return nil, errInvalidWingRoot
	}
	lo, hi := rootA, rootB
	if lo.Y > hi.Y {
		lo, hi = hi, lo
	}
	a, b := axis(lo), axis(hi)
	angle := -math.Pi / 2
	if side == "left" {
		angle = math.Pi / 2
	} else if side != "right" {
		return nil, errInvalidWingRoot
	}
	out := make([]Point3, 0, len(face))
	for _, p := range face {
		distance := p.X - center
		if side == "left" {
			distance = center - p.X
		}
		if distance < -EPS_CLIP {
			return nil, errWingCrossesCenter
		}
		point := Point3{X: center, Y: p.Y, Z: -math.Abs(p.X - center)}
		rotated, err := RotateAroundAxis(point, a, b, angle)
		if err != nil {
			return nil, err
		}
		out = append(out, rotated)
	}
	return out, nil
}
