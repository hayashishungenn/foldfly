package aero

import (
	"fmt"
	"math"
	"slices"

	"foldfly/internal/fold"
	"foldfly/internal/geomunion"
	"foldfly/internal/model"
)

func toRing(p fold.Polygon) geomunion.Ring {
	out := make(geomunion.Ring, 0, len(p))
	for _, v := range p {
		out = append(out, geomunion.Point{X: v.X, Y: v.Y})
	}
	return out
}

func fromRing(r geomunion.Ring) fold.Polygon {
	out := make(fold.Polygon, 0, len(r))
	for _, v := range r {
		out = append(out, fold.Point{X: v.X, Y: v.Y})
	}
	return out
}

func mergeWings(polys []fold.Polygon) (geomunion.MultiPolygon, error) {
	rings := make([]geomunion.Ring, 0, len(polys))
	for _, p := range polys {
		rings = append(rings, toRing(p))
	}
	return geomunion.Merge(rings)
}

func unionArea(shape geomunion.MultiPolygon) float64 {
	sum := 0.0
	for _, poly := range shape {
		for i, ring := range poly {
			sign := 1.0
			if i > 0 {
				sign = -1
			}
			sum += sign * fold.Area(fromRing(ring))
		}
	}
	return sum
}

func longitudinalSecondMoment(p fold.Polygon, cgY float64) float64 {
	sum := 0.0
	for i := range p {
		a, b := p[i], p[(i+1)%len(p)]
		ay, by := a.Y-cgY, b.Y-cgY
		sum += ((a.X-p[0].X)*by - (b.X-p[0].X)*ay) * (ay*ay + ay*by + by*by)
	}
	return math.Abs(sum) / 12
}

func uniqueXs(shape geomunion.MultiPolygon) []float64 {
	values := []float64{}
	for _, poly := range shape {
		for _, ring := range poly {
			for _, p := range ring {
				values = append(values, p.X)
			}
		}
	}
	slices.Sort(values)
	if len(values) == 0 {
		return values
	}
	out := []float64{values[0]}
	for _, v := range values[1:] {
		if v != out[len(out)-1] {
			out = append(out, v)
		}
	}
	return out
}

func crossingsAt(poly geomunion.Polygon, x float64) []float64 {
	crossings := []float64{}
	for _, ring := range poly {
		for i := 0; i+1 < len(ring); i++ {
			x0, y0 := ring[i].X, ring[i].Y
			x1, y1 := ring[i+1].X, ring[i+1].Y
			if (x0 <= x && x1 > x) || (x1 <= x && x0 > x) {
				crossings = append(crossings, y0+(y1-y0)*(x-x0)/(x1-x0))
			}
		}
	}
	slices.Sort(crossings)
	return crossings
}

func chordLengths(poly geomunion.Polygon, x float64) []float64 {
	crossings := crossingsAt(poly, x)
	out := make([]float64, 0, len(crossings)/2)
	for j := 0; j+1 < len(crossings); j += 2 {
		out = append(out, crossings[j+1]-crossings[j])
	}
	return out
}

func rootChordContribution(a, b, half float64) float64 {
	center := (a + b) / 2
	slope := (b - a) * math.Sqrt(3) / 2
	start := center - slope
	if start < 0 {
		start = 0
	}
	end := center + slope
	if end < 0 {
		end = 0
	}
	u, v := math.Sqrt(start), math.Sqrt(end)
	if u+v == 0 {
		return 0
	}
	return 2 * half * (2.0 / 3.0) * (start + u*v + end) / (u + v)
}

// Extract derives every aero parameter from folded geometry and grammature.
func Extract(state fold.FoldState, gsm float64) (model.Aero, error) {
	layers := state.Layers
	if len(state.FlightLayers) > 0 {
		layers = state.FlightLayers
	}
	total := 0.0
	for _, p := range layers {
		total += fold.Area(p)
	}
	if math.IsNaN(total) || math.IsInf(total, 0) || math.IsNaN(gsm) || math.IsInf(gsm, 0) || total <= 0 || gsm <= 0 {
		return model.Aero{}, fmt.Errorf("纸张面积和克重必须大于零")
	}
	vertical := map[int]bool{}
	if len(state.FlightLayers) > 0 {
		for _, index := range state.BodyLayerIndices {
			vertical[index] = true
		}
		if len(vertical) > 0 && (state.BodyAxisX == nil || math.IsNaN(*state.BodyAxisX) || math.IsInf(*state.BodyAxisX, 0)) {
			return model.Aero{}, fmt.Errorf("机身中心线无效")
		}
	}
	var spatial *SpatialMassInfo
	if state.MassFaces3d != nil {
		info, err := SpatialMass(state.MassFaces3d, gsm)
		if err != nil {
			return model.Aero{}, err
		}
		spatial = &info
	}
	cg := model.Point{X: 0, Y: 0}
	if spatial != nil {
		cg = model.Point{X: spatial.Centroid.X, Y: spatial.Centroid.Y}
	} else {
		for i, p := range layers {
			area := fold.Area(p)
			c := fold.Centroid(p)
			x := c.X
			if vertical[i] {
				x = *state.BodyAxisX
			}
			cg.X += x * area / total
			cg.Y += c.Y * area / total
		}
	}
	wings := state.WingLayers
	if len(wings) == 0 {
		wings = layers
	}
	points := []fold.Point{}
	for _, p := range wings {
		points = append(points, p...)
	}
	if len(points) < 3 {
		return model.Aero{}, fmt.Errorf("折叠几何无有效翼面")
	}
	minX, maxX := points[0].X, points[0].X
	minY, maxY := points[0].Y, points[0].Y
	for _, p := range points {
		minX = math.Min(minX, p.X)
		maxX = math.Max(maxX, p.X)
		minY = math.Min(minY, p.Y)
		maxY = math.Max(maxY, p.Y)
	}
	width, chord := maxX-minX, maxY-minY
	merged, err := mergeWings(wings)
	if err != nil {
		return model.Aero{}, err
	}
	silhouette := unionArea(merged)
	var bodyOutline geomunion.MultiPolygon
	bodySideArea := 0.0
	if len(state.BodySideLayers) > 0 {
		bodyOutline, err = mergeWings(state.BodySideLayers)
		if err != nil {
			return model.Aero{}, err
		}
		bodySideArea = unionArea(bodyOutline)
	}
	wettedArea := 0.0
	if state.BodySideLayers != nil {
		wettedArea = 2 * (silhouette + bodySideArea)
	} else {
		wettedArea = 2 * unionArea(merged)
	}
	span, wingArea := width, silhouette
	if math.IsNaN(wingArea) || math.IsInf(wingArea, 0) || wingArea <= 0 || span <= 0 || chord <= 0 {
		return model.Aero{}, fmt.Errorf("折叠几何无有效翼面")
	}
	weightedX, weightedY, weightedMidY := 0.0, 0.0, 0.0
	wingSecondMoment, rootChordIntegral, stripArea := 0.0, 0.0, 0.0
	breaks := uniqueXs(merged)
	for i := 0; i+1 < len(breaks); i++ {
		mid := (breaks[i] + breaks[i+1]) / 2
		half := (breaks[i+1] - breaks[i]) / 2
		if half <= 0 {
			continue
		}
		for _, poly := range merged {
			gaussX := [2]float64{mid - half/math.Sqrt(3), mid + half/math.Sqrt(3)}
			chords := [2][]float64{chordLengths(poly, gaussX[0]), chordLengths(poly, gaussX[1])}
			for _, x := range gaussX {
				crossings := crossingsAt(poly, x)
				for j := 0; j+1 < len(crossings); j += 2 {
					leading := crossings[j]
					length := crossings[j+1] - leading
					weight := length * half
					stripArea += weight
					weightedX += x * weight
					weightedY += (leading + length/4) * weight
					weightedMidY += (leading + length/2) * weight
					near, far := leading-cg.Y, leading+length-cg.Y
					wingSecondMoment += (far*far*far - near*near*near) * half / 3
				}
			}
			for j := 0; j < len(chords[0]) && j < len(chords[1]); j++ {
				rootChordIntegral += rootChordContribution(chords[0][j], chords[1][j], half)
			}
		}
	}
	if stripArea <= 0 {
		return model.Aero{}, fmt.Errorf("无法计算翼面焦点")
	}
	aerodynamicCenter := model.Point{X: weightedX / stripArea, Y: weightedY / stripArea}
	wingCentroid := model.Point{X: weightedX / stripArea, Y: weightedMidY / stripArea}
	bodyMassArea := 0.0
	for _, p := range state.BodySideLayers {
		bodyMassArea += fold.Area(p)
	}
	centerHeight := 0.0
	if spatial != nil {
		centerHeight = -spatial.Centroid.Z
	} else {
		for _, p := range state.BodySideLayers {
			centerHeight += fold.Area(p) * fold.Centroid(p).X
		}
		centerHeight /= total
	}
	verticalMoment := 0.0
	if spatial == nil {
		base := total - bodyMassArea
		if base < 0 {
			base = 0
		}
		verticalMoment = base * centerHeight * centerHeight
		for _, p := range state.BodySideLayers {
			rotated := make(fold.Polygon, 0, len(p))
			for _, v := range p {
				rotated = append(rotated, fold.Point{X: v.Y, Y: v.X})
			}
			verticalMoment += longitudinalSecondMoment(rotated, centerHeight)
		}
	}
	pitchInertia := 0.0
	if spatial != nil {
		pitchInertia = spatial.PitchInertia
	} else {
		for _, p := range layers {
			pitchInertia += longitudinalSecondMoment(p, cg.Y)
		}
		pitchInertia = (pitchInertia + verticalMoment) * gsm / 1000
	}
	if math.IsNaN(pitchInertia) || math.IsInf(pitchInertia, 0) || pitchInertia <= 0 {
		return model.Aero{}, fmt.Errorf("无法计算俯仰转动惯量")
	}
	frictionChord := math.Pow(stripArea/rootChordIntegral, 2)
	bodyRootIntegral := 0.0
	if bodyOutline != nil {
		xs := uniqueXs(bodyOutline)
		for i := 0; i+1 < len(xs); i++ {
			mid := (xs[i] + xs[i+1]) / 2
			half := (xs[i+1] - xs[i]) / 2
			if half <= 0 {
				continue
			}
			for _, poly := range bodyOutline {
				chords := [2][]float64{
					chordLengths(poly, mid-half/math.Sqrt(3)),
					chordLengths(poly, mid+half/math.Sqrt(3)),
				}
				for j := 0; j < len(chords[0]) && j < len(chords[1]); j++ {
					bodyRootIntegral += rootChordContribution(chords[0][j], chords[1][j], half)
				}
			}
		}
	}
	bodyFrictionChord := 0.0
	if bodyRootIntegral > 0 {
		bodyFrictionChord = math.Pow(bodySideArea/bodyRootIntegral, 2)
	}
	bodyMaxX := 0.0
	for _, poly := range state.BodySideLayers {
		for _, p := range poly {
			bodyMaxX = math.Max(bodyMaxX, p.X)
		}
	}
	keelAftArea, keelAftMoment := 0.0, 0.0
	for _, poly := range state.BodySideLayers {
		if len(poly) < 3 {
			continue
		}
		aft := fold.Clip(poly, fold.Point{X: 0, Y: cg.Y}, fold.Point{X: math.Max(bodyMaxX, 1) + 1, Y: cg.Y}, 1)
		if len(aft) >= 3 {
			a := fold.Area(aft)
			keelAftArea += a
			keelAftMoment += a * fold.Centroid(aft).Y
		}
	}
	keelAftLever := 0.0
	if keelAftArea > 1e-12 {
		keelAftLever = math.Max(0, keelAftMoment/keelAftArea-cg.Y)
	}
	mass := total * gsm / 1000
	if spatial != nil {
		mass = spatial.Mass
	}
	noseY := minY
	return model.Aero{
		Mass: mass, CG: cg, Span: span, WingArea: wingArea,
		AspectRatio: span * span / wingArea, Chord: chord, WettedArea: wettedArea,
		NoseY: noseY, AerodynamicCenter: aerodynamicCenter, WingCentroid: wingCentroid,
		CGDepth: centerHeight, PitchInertia: pitchInertia,
		WingPitchSecondMoment: wingSecondMoment / stripArea, FrictionChord: frictionChord,
		BodySideArea: bodySideArea, BodyFrictionChord: bodyFrictionChord,
		KeelAftArea: keelAftArea, KeelAftLever: keelAftLever,
	}, nil
}
