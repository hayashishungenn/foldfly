package flight3d

import (
	"fmt"
	"math"

	"foldfly/internal/fold"
)

// InertiaTensor is the full 3x3 inertia about the centre of mass (row-major).
type InertiaTensor struct {
	Tensor [9]float64  `json:"tensor"`
	Mass   float64     `json:"mass"`
	CG     fold.Point3 `json:"cg"`
	Ixx    float64     `json:"Ixx"`
	Iyy    float64     `json:"Iyy"`
	Izz    float64     `json:"Izz"`
}

type triangleIntegral struct {
	area    float64
	first   Vec3
	secondJ [6]float64 // [xx, xy, xz, yy, yz, zz] of ∫ r rᵀ dA
}

// triangleIntegrals reproduces the analytic integrals of inertia3d.ts,
// including the exact order of operations.
func triangleIntegrals(a, b, c fold.Point3) triangleIntegral {
	u := Sub(VecFromPoint(b), VecFromPoint(a))
	v := Sub(VecFromPoint(c), VecFromPoint(a))
	n := Cross(u, v)
	area := Length(n) / 2
	if area < 1e-15 {
		return triangleIntegral{secondJ: [6]float64{}}
	}
	centroid := Scale(Add(Add(VecFromPoint(a), VecFromPoint(b)), VecFromPoint(c)), 1.0/3)
	sum := Add(Add(VecFromPoint(a), VecFromPoint(b)), VecFromPoint(c))
	sumPoint := fold.Point3{X: sum.X, Y: sum.Y, Z: sum.Z}
	p := [3]fold.Point3{a, b, c}
	coords := func(v fold.Point3, k int) float64 {
		if k == 0 {
			return v.X
		}
		if k == 1 {
			return v.Y
		}
		return v.Z
	}
	var secondJ [6]float64
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			if j < i {
				continue
			}
			val := (area/12)*(coords(p[0], i)*coords(p[0], j)) +
				(area/12)*(coords(p[1], i)*coords(p[1], j)+coords(p[2], i)*coords(p[2], j)+coords(sumPoint, i)*coords(sumPoint, j))
			idx := 4
			if i == j {
				idx = [3]int{0, 3, 5}[i]
			} else if i == 0 {
				idx = [2]int{1, 2}[j-i-1]
			}
			secondJ[idx] = val
		}
	}
	return triangleIntegral{area: area, first: Scale(centroid, area), secondJ: secondJ}
}

// InertiaFromFaces integrates the real folded 3D face vertices (gsm → σ).
func InertiaFromFaces(faces [][]fold.Point3, gsm float64) (InertiaTensor, error) {
	if math.IsNaN(gsm) || math.IsInf(gsm, 0) || gsm <= 0 {
		return InertiaTensor{}, fmt.Errorf("克重必须为正的有限数")
	}
	sigma := gsm / 1000
	mass := 0.0
	moment := Vec3{}
	var rawJ [9]float64
	for _, face := range faces {
		if len(face) < 3 {
			continue
		}
		for i := 1; i+1 < len(face); i++ {
			t := triangleIntegrals(face[0], face[i], face[i+1])
			mass += t.area * sigma
			moment = Add(moment, Scale(t.first, sigma))
			xx, xy, xz, yy, yz, zz := t.secondJ[0], t.secondJ[1], t.secondJ[2], t.secondJ[3], t.secondJ[4], t.secondJ[5]
			rawJ[0] += xx * sigma
			rawJ[1] += xy * sigma
			rawJ[2] += xz * sigma
			rawJ[3] += xy * sigma
			rawJ[4] += yy * sigma
			rawJ[5] += yz * sigma
			rawJ[6] += xz * sigma
			rawJ[7] += yz * sigma
			rawJ[8] += zz * sigma
		}
	}
	if !(mass > 0) {
		return InertiaTensor{}, fmt.Errorf("折叠几何无有效质量")
	}
	cg := Scale(moment, 1/mass)
	c := [3]float64{cg.X, cg.Y, cg.Z}
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			rawJ[i*3+j] -= mass * c[i] * c[j]
		}
	}
	tr := rawJ[0] + rawJ[4] + rawJ[8]
	return InertiaTensor{
		Tensor: [9]float64{
			tr - rawJ[0], -rawJ[1], -rawJ[2],
			-rawJ[3], tr - rawJ[4], -rawJ[5],
			-rawJ[6], -rawJ[7], tr - rawJ[8],
		},
		Mass: mass,
		CG:   cg.Point3(),
		Ixx:  tr - rawJ[0],
		Iyy:  tr - rawJ[4],
		Izz:  tr - rawJ[8],
	}, nil
}

// InertiaFromFace3Ds is the Face3D convenience form of InertiaFromFaces.
func InertiaFromFace3Ds(faces []Face3D, gsm float64) (InertiaTensor, error) {
	points := make([][]fold.Point3, 0, len(faces))
	for _, f := range faces {
		points = append(points, f.Vertices)
	}
	return InertiaFromFaces(points, gsm)
}

func InertiaMultiply(I InertiaTensor, omega Vec3) Vec3 {
	t := I.Tensor
	return Vec(
		t[0]*omega.X+t[1]*omega.Y+t[2]*omega.Z,
		t[3]*omega.X+t[4]*omega.Y+t[5]*omega.Z,
		t[6]*omega.X+t[7]*omega.Y+t[8]*omega.Z,
	)
}

// AngularAcceleration solves the Euler equation I⁻¹(M − ω×(Iω)) by the same
// partial-pivot Gauss elimination as inertia3d.ts (no second solve in callers).
func AngularAcceleration(I InertiaTensor, omega, moment Vec3) (Vec3, error) {
	L := InertiaMultiply(I, omega)
	rhs := Sub(moment, Cross(omega, L))
	t := I.Tensor
	rows := [3][4]float64{
		{t[0], t[1], t[2], rhs.X},
		{t[3], t[4], t[5], rhs.Y},
		{t[6], t[7], t[8], rhs.Z},
	}
	for col := 0; col < 3; col++ {
		best := col
		for r := col + 1; r < 3; r++ {
			if math.Abs(rows[r][col]) > math.Abs(rows[best][col]) {
				best = r
			}
		}
		rows[col], rows[best] = rows[best], rows[col]
		d := rows[col][col]
		if math.Abs(d) < 1e-15 {
			return Vec3{}, fmt.Errorf("惯性张量不可逆")
		}
		for k := col; k < 4; k++ {
			rows[col][k] /= d
		}
		for r := 0; r < 3; r++ {
			if r == col {
				continue
			}
			f := rows[r][col]
			for k := col; k < 4; k++ {
				rows[r][k] -= f * rows[col][k]
			}
		}
	}
	return Vec(rows[0][3], rows[1][3], rows[2][3]), nil
}
