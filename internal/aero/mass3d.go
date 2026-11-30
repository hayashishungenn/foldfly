package aero

import (
	"fmt"
	"math"

	"foldfly/internal/fold"
	"foldfly/internal/model"
)

// SpatialMassInfo is uniform-density mass integration over 3D paper faces.
type SpatialMassInfo struct {
	Area         float64
	Mass         float64
	Centroid     fold.Point3
	PitchInertia float64
}

// SpatialMass integrates overlapping faces without de-duplicating mass.
func SpatialMass(faces [][]fold.Point3, gsm float64) (SpatialMassInfo, error) {
	if math.IsNaN(gsm) || math.IsInf(gsm, 0) || gsm <= 0 {
		return SpatialMassInfo{}, fmt.Errorf("纸张克重必须大于零")
	}
	origin := fold.Point3{}
	found := false
	for _, face := range faces {
		if len(face) >= 3 {
			origin = face[0]
			found = true
			break
		}
	}
	if !found {
		return SpatialMassInfo{}, fmt.Errorf("没有有效纸面")
	}
	total, mx, my, mz, second := 0.0, 0.0, 0.0, 0.0, 0.0
	for _, face := range faces {
		for _, p := range face {
			if math.IsNaN(p.X) || math.IsInf(p.X, 0) || math.IsNaN(p.Y) || math.IsInf(p.Y, 0) || math.IsNaN(p.Z) || math.IsInf(p.Z, 0) {
				return SpatialMassInfo{}, fmt.Errorf("纸面坐标无效")
			}
		}
		for i := 1; i+1 < len(face); i++ {
			tri := [3]fold.Point3{face[0], face[i], face[i+1]}
			a, b, c := tri[0], tri[1], tri[2]
			ux, uy, uz := b.X-a.X, b.Y-a.Y, b.Z-a.Z
			vx, vy, vz := c.X-a.X, c.Y-a.Y, c.Z-a.Z
			triangleArea := math.Hypot(math.Hypot(uy*vz-uz*vy, uz*vx-ux*vz), ux*vy-uy*vx) / 2
			if triangleArea == 0 {
				continue
			}
			xs := [3]float64{tri[0].X - origin.X, tri[1].X - origin.X, tri[2].X - origin.X}
			ys := [3]float64{tri[0].Y - origin.Y, tri[1].Y - origin.Y, tri[2].Y - origin.Y}
			zs := [3]float64{tri[0].Z - origin.Z, tri[1].Z - origin.Z, tri[2].Z - origin.Z}
			integralSquared := func(v [3]float64) float64 {
				return triangleArea * (v[0]*v[0] + v[1]*v[1] + v[2]*v[2] + v[0]*v[1] + v[1]*v[2] + v[2]*v[0]) / 6
			}
			total += triangleArea
			mx += triangleArea * (xs[0] + xs[1] + xs[2]) / 3
			my += triangleArea * (ys[0] + ys[1] + ys[2]) / 3
			mz += triangleArea * (zs[0] + zs[1] + zs[2]) / 3
			second += integralSquared(ys) + integralSquared(zs)
		}
	}
	if !(total > 0) {
		return SpatialMassInfo{}, fmt.Errorf("没有有效纸面")
	}
	x, y, z := mx/total, my/total, mz/total
	return SpatialMassInfo{
		Area: total, Mass: total * gsm / 1000,
		Centroid:     fold.Point3{X: origin.X + x, Y: origin.Y + y, Z: origin.Z + z},
		PitchInertia: (second - total*(y*y+z*z)) * gsm / 1000,
	}, nil
}

// AeroMetrics are derived presentation values, never calibration targets.
func AeroMetrics(a model.Aero) model.AeroMetrics {
	staticMargin := (a.AerodynamicCenter.Y - a.CG.Y) / math.Max(1e-6, a.Chord)
	wingLoading := (a.Mass * GRAVITY) / math.Max(1e-6, a.WingArea)
	fullness := a.WingArea / math.Max(1e-6, a.Span*a.Chord)
	slenderness := a.Chord / math.Max(1e-6, a.Span)
	keelRatio := a.BodySideArea / math.Max(1e-6, a.WingArea)
	keelDepth := 0.0
	if a.BodySideArea > 0 {
		keelDepth = (2 * a.BodySideArea) / math.Max(1e-6, a.Chord)
	} else {
		keelDepth = math.Max(0.015, a.CGDepth*2.5)
	}
	nominalGlideSpeed := math.Sqrt((2 * wingLoading) / (AIR_DENSITY * 0.6))
	return model.AeroMetrics{
		StaticMargin: staticMargin, WingLoading: wingLoading, Fullness: fullness,
		Slenderness: slenderness, KeelRatio: keelRatio, KeelDepth: keelDepth,
		NominalGlideSpeed: nominalGlideSpeed,
	}
}
