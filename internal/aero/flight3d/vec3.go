// Package flight3d is the pure-Go port of the experimental six-DOF rigid-body
// flight model (src/aero/flight3d.ts, vec3.ts, inertia3d.ts).
//
// The model version is frozen at 2 (GO-PARITY §4, G1 ruling); the golden matrix
// tests/golden/v6/flight3d/matrix-14.json was exported from that version.
// No renderer, DOM, syscall/js or aero root-package solver is used here.
package flight3d

import (
	"math"

	"foldfly/internal/fold"
)

// Vec3 is a right-handed world-space vector: +x downrange, +y up, +z right.
type Vec3 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

// Quat is [w,x,y,z] and is an array (not a slice) so copies never alias.
type Quat [4]float64

func Vec(x, y, z float64) Vec3 { return Vec3{X: x, Y: y, Z: z} }

// VecFromPoint converts a fold.Point3 without changing its coordinates.
func VecFromPoint(p fold.Point3) Vec3 { return Vec3{X: p.X, Y: p.Y, Z: p.Z} }

// Point3 converts back to the shared geometry type.
func (a Vec3) Point3() fold.Point3 { return fold.Point3{X: a.X, Y: a.Y, Z: a.Z} }

func Add(a, b Vec3) Vec3 { return Vec3{X: a.X + b.X, Y: a.Y + b.Y, Z: a.Z + b.Z} }
func Sub(a, b Vec3) Vec3 { return Vec3{X: a.X - b.X, Y: a.Y - b.Y, Z: a.Z - b.Z} }
func Scale(a Vec3, s float64) Vec3 {
	return Vec3{X: a.X * s, Y: a.Y * s, Z: a.Z * s}
}
func Dot(a, b Vec3) float64 { return a.X*b.X + a.Y*b.Y + a.Z*b.Z }
func Cross(a, b Vec3) Vec3 {
	return Vec3{
		X: a.Y*b.Z - a.Z*b.Y,
		Y: a.Z*b.X - a.X*b.Z,
		Z: a.X*b.Y - a.Y*b.X,
	}
}

// Go's math.Hypot is binary; these compositions mirror the variadic
// Math.hypot calls in vec3.ts (and the existing aero/hypot3 port).
func hypot3(x, y, z float64) float64 { return math.Hypot(math.Hypot(x, y), z) }
func hypot4(w, x, y, z float64) float64 {
	return math.Hypot(math.Hypot(math.Hypot(w, x), y), z)
}

func Length(a Vec3) float64 { return hypot3(a.X, a.Y, a.Z) }
func Normalize(a Vec3) Vec3 {
	l := Length(a)
	if l > 1e-12 {
		return Scale(a, 1/l)
	}
	return Vec3{}
}
func FiniteVec(a Vec3) bool {
	return !math.IsNaN(a.X) && !math.IsInf(a.X, 0) &&
		!math.IsNaN(a.Y) && !math.IsInf(a.Y, 0) &&
		!math.IsNaN(a.Z) && !math.IsInf(a.Z, 0)
}

// Rotate applies q * v * q⁻¹ (body to world).
func Rotate(q Quat, v Vec3) Vec3 {
	u := Vec3{X: q[1], Y: q[2], Z: q[3]}
	uv := Cross(u, v)
	uuv := Cross(u, uv)
	return Add(Add(v, Scale(uv, 2*q[0])), Scale(uuv, 2))
}

// QuatMultiply computes q1*q2 (apply q2 first), in TS component order.
func QuatMultiply(a, b Quat) Quat {
	aw, ax, ay, az := a[0], a[1], a[2], a[3]
	bw, bx, by, bz := b[0], b[1], b[2], b[3]
	return Quat{
		aw*bw - ax*bx - ay*by - az*bz,
		aw*bx + ax*bw + ay*bz - az*by,
		aw*by - ax*bz + ay*bw + az*bx,
		aw*bz + ax*by - ay*bx + az*bw,
	}
}

func QuatNormalize(q Quat) Quat {
	n := hypot4(q[0], q[1], q[2], q[3])
	if n > 1e-12 {
		return Quat{q[0] / n, q[1] / n, q[2] / n, q[3] / n}
	}
	return Quat{1, 0, 0, 0}
}

func QuatAxisAngle(axis Vec3, angle float64) Quat {
	u := Normalize(axis)
	h := angle / 2
	s := math.Sin(h)
	return Quat{math.Cos(h), u.X * s, u.Y * s, u.Z * s}
}

// QuatFromEuler mirrors the world-yaw / body-pitch / body-roll convention.
func QuatFromEuler(pitch, yaw, roll float64) Quat {
	qy := QuatAxisAngle(Vec(0, 1, 0), -yaw)
	qx := QuatAxisAngle(Vec(1, 0, 0), pitch)
	qz := QuatAxisAngle(Vec(0, 0, 1), roll)
	return QuatNormalize(QuatMultiply(QuatMultiply(qy, qx), qz))
}

// IntegrateQuat uses the first-order body-frame increment of vec3.ts.
func IntegrateQuat(q Quat, omega Vec3, dt float64) Quat {
	norm := QuatNormalize(q)
	wq := Quat{0, omega.X, omega.Y, omega.Z}
	increment := QuatMultiply(norm, wq)
	next := Quat{
		norm[0] + (increment[0]*dt)/2,
		norm[1] + (increment[1]*dt)/2,
		norm[2] + (increment[2]*dt)/2,
		norm[3] + (increment[3]*dt)/2,
	}
	return QuatNormalize(next)
}

type BodyAxes struct {
	N  Vec3
	R  Vec3
	Up Vec3
}

func Axes(q Quat) BodyAxes {
	return BodyAxes{
		N:  Rotate(q, Vec(1, 0, 0)),
		R:  Rotate(q, Vec(0, 0, 1)),
		Up: Rotate(q, Vec(0, 1, 0)),
	}
}

// Slerp is used by playback only, never by the integrator.
func Slerp(a, b Quat, t float64) Quat {
	qa := QuatNormalize(a)
	qb := QuatNormalize(b)
	d := qa[0]*qb[0] + qa[1]*qb[1] + qa[2]*qb[2] + qa[3]*qb[3]
	if d < 0 {
		qb = Quat{-qb[0], -qb[1], -qb[2], -qb[3]}
		d = -d
	}
	if d > 0.9995 {
		return QuatNormalize(Quat{
			qa[0] + (qb[0]-qa[0])*t,
			qa[1] + (qb[1]-qa[1])*t,
			qa[2] + (qb[2]-qa[2])*t,
			qa[3] + (qb[3]-qa[3])*t,
		})
	}
	clamped := d
	if clamped > 1 {
		clamped = 1
	} else if clamped < -1 {
		clamped = -1
	}
	theta := math.Acos(clamped)
	s := math.Sin(theta)
	wa := math.Sin((1-t)*theta) / s
	wb := math.Sin(t*theta) / s
	return QuatNormalize(Quat{
		qa[0]*wa + qb[0]*wb,
		qa[1]*wa + qb[1]*wb,
		qa[2]*wa + qb[2]*wb,
		qa[3]*wa + qb[3]*wb,
	})
}

func finiteQuat(q Quat) bool {
	for _, v := range q {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}
