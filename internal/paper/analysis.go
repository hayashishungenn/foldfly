package paper

import (
	"math"

	"foldfly/internal/model"
)

const (
	epsClip = 1e-10
	epsArea = 1e-12
	axisY   = 1e6
)

// FoldedShape is the geometry input used for structural analysis. WingLayers
// takes precedence when present, matching TS `state.wingLayers ?? state.layers`.
type FoldedShape struct {
	Layers     []model.Polygon
	WingLayers []model.Polygon
}

// WingSideAnalysisResult splits wing area and span at the sheet centreline.
type WingSideAnalysisResult struct {
	LeftArea  float64
	RightArea float64
	Asymmetry float64
	LeftSpan  float64
	RightSpan float64
}

// signedArea shifts the origin to the first vertex before integrating (as in
// src/fold/geometry.ts) to avoid cancellation on translated sheets.
func signedArea(poly model.Polygon) float64 {
	if len(poly) < 3 {
		return 0
	}
	origin := poly[0]
	sum := 0.0
	for i, a := range poly {
		b := poly[(i+1)%len(poly)]
		sum += (a.X-origin.X)*(b.Y-origin.Y) - (b.X-origin.X)*(a.Y-origin.Y)
	}
	return sum / 2
}

func polygonArea(poly model.Polygon) float64 {
	return math.Abs(signedArea(poly))
}

func side(p, a, b model.Point) float64 {
	return (b.X-a.X)*(p.Y-a.Y) - (b.Y-a.Y)*(p.X-a.X)
}

// clipHalfPlane mirrors TS clip: keeps vertices with side*sign >= -epsClip and
// inserts the exact crossing for sign changes.
func clipHalfPlane(poly model.Polygon, a, b model.Point, sign float64) model.Polygon {
	out := make(model.Polygon, 0, len(poly))
	for i, v := range poly {
		w := poly[(i+1)%len(poly)]
		d := side(v, a, b) * sign
		e := side(w, a, b) * sign
		if d >= -epsClip {
			out = append(out, v)
		}
		if (d > epsClip && e < -epsClip) || (d < -epsClip && e > epsClip) {
			t := d / (d - e)
			out = append(out, model.Point{
				X: v.X + t*(w.X-v.X),
				Y: v.Y + t*(w.Y-v.Y),
			})
		}
	}
	return out
}

// WingSideAnalysis splits every wing polygon against the vertical centreline.
// An empty wing set reproduces the TS bbox result: zero areas/asymmetry and
// NaN spans (Math.min of an empty list is Infinity, so the centre is NaN).
func WingSideAnalysis(shape FoldedShape) WingSideAnalysisResult {
	wings := shape.WingLayers
	if wings == nil {
		wings = shape.Layers
	}
	empty := WingSideAnalysisResult{LeftSpan: math.NaN(), RightSpan: math.NaN()}
	if len(wings) == 0 {
		return empty
	}
	var minX, maxX float64
	found := false
	for _, poly := range wings {
		for _, v := range poly {
			if !found {
				minX, maxX, found = v.X, v.X, true
				continue
			}
			if v.X < minX {
				minX = v.X
			}
			if v.X > maxX {
				maxX = v.X
			}
		}
	}
	if !found {
		return empty
	}
	center := (minX + maxX) / 2
	axisA := model.Point{X: center, Y: -axisY}
	axisB := model.Point{X: center, Y: axisY}
	var leftArea, rightArea float64
	leftMax, rightMin := minX, maxX
	for _, poly := range wings {
		left := clipHalfPlane(poly, axisA, axisB, -1)
		if len(left) >= 3 {
			leftArea += polygonArea(left)
			for _, v := range left {
				if v.X > leftMax {
					leftMax = v.X
				}
			}
		}
		right := clipHalfPlane(poly, axisA, axisB, 1)
		if len(right) >= 3 {
			rightArea += polygonArea(right)
			for _, v := range right {
				if v.X < rightMin {
					rightMin = v.X
				}
			}
		}
	}
	total := leftArea + rightArea
	asymmetry := 0.0
	if total > epsArea {
		asymmetry = math.Abs(leftArea-rightArea) / total
	}
	return WingSideAnalysisResult{
		LeftArea:  leftArea,
		RightArea: rightArea,
		Asymmetry: asymmetry,
		LeftSpan:  math.Max(0, center-minX),
		RightSpan: math.Max(0, maxX-center),
	}
}

// StructuralStiffnessEstimate is a stiffness bound with an explicit confidence note.
type StructuralStiffnessEstimate struct {
	StructuralStiffness
	Confidence string
}

// StiffnessEstimate returns the MD stiffness bounds with the standard
// "empirical estimate" confidence label.
func StiffnessEstimate(profile MaterialProfile, layers float64) StructuralStiffnessEstimate {
	return StructuralStiffnessEstimate{
		StructuralStiffness: StructuralStiffnessOf(profile, layers, MD),
		Confidence:          "经验估算:层间黏合/滑移界之间,未实测",
	}
}
