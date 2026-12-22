package flight3d

import (
	"fmt"
	"math"

	"foldfly/internal/fold"
	"foldfly/internal/model"
)

// FLIGHT_3D_MODEL_VERSION is frozen at 2 by the G1 ruling (GO-PARITY §4).
const FLIGHT_3D_MODEL_VERSION = 2

// coefficientCacheVersion is part of every cache key so results from a
// different physical model can never be reused (G9: "缓存键含 v2").
const coefficientCacheVersion = "flight3d-v2"

// WindField returns local air velocity in m/s. Functions are never serialized
// into fixtures; WindDescriptor is the JSON-safe form.
type WindField func(position Vec3, t float64) Vec3

type WindDescriptor struct {
	Kind string  `json:"kind"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Z    float64 `json:"z"`
}

// ConstantWind builds the deterministic descriptor-backed wind field.
func ConstantWind(d WindDescriptor) WindField {
	if d.Kind != "" && d.Kind != "const" {
		return func(Vec3, float64) Vec3 { return Vec3{} }
	}
	return func(Vec3, float64) Vec3 { return Vec(d.X, d.Y, d.Z) }
}

type Bounds3D struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

type Environment3D struct {
	Density   float64   `json:"density"`
	Viscosity float64   `json:"viscosity"`
	Wind      WindField `json:"-"`
	// WindDescriptor is only a serialization aid; Wind is authoritative.
	WindDescriptor *WindDescriptor `json:"windDescriptor,omitempty"`
	Gravity        float64         `json:"gravity"`
	Bounds         Bounds3D        `json:"bounds"`
	Ceiling        float64         `json:"ceiling"`
}

// DefaultEnvironment3D matches defaultEnvironment3D(defaultEnvironment()).
// Density/viscosity/gravity come from internal/model, the zero-dependency
// home of the shared physical constants: importing the parent aero
// package would cycle (aero/check.go validates this package), and model
// is the one place both packages can reference.
func DefaultEnvironment3D() Environment3D {
	return Environment3D{
		Density:   model.AirDensity,
		Viscosity: model.AirKinematicViscosity,
		Wind:      ConstantWind(WindDescriptor{Kind: "const"}),
		Gravity:   model.Gravity,
		Bounds:    Bounds3D{X: 120, Y: 120, Z: 120},
		Ceiling:   40,
	}
}

// WithWind replaces only the wind field (a copy is returned).
func (e Environment3D) WithWind(wind WindField) Environment3D {
	e.Wind = wind
	return e
}

type Throw3D struct {
	Speed      float64 `json:"speed"`
	Heading    float64 `json:"heading"`
	Elevation  float64 `json:"elevation"`
	Roll       float64 `json:"roll"`
	OmegaPitch float64 `json:"omegaPitch"`
	OmegaYaw   float64 `json:"omegaYaw"`
	OmegaRoll  float64 `json:"omegaRoll"`
	Height     float64 `json:"height"`
}

// Face3D is one real folded paper polygon; vertices use fold.Point3.
type Face3D struct {
	Vertices      []fold.Point3 `json:"vertices"`
	Normal        Vec3          `json:"normal"`
	Area          float64       `json:"area"`
	Layer         int           `json:"layer"`
	SourcePatchID string        `json:"sourcePatchId"`
	Kind          string        `json:"kind"`
}

type TrimConfig struct {
	DihedralLeft  float64 `json:"dihedralLeft"`
	DihedralRight float64 `json:"dihedralRight"`
	Winglet       float64 `json:"winglet"`
}

// ApplyTrimToFaces rotates wing faces about the spanwise centre line, exactly
// as applyTrimToFaces in TS does; normals are recomputed from rotated vertices.
func ApplyTrimToFaces(faces []Face3D, trim TrimConfig) []Face3D {
	wingXs := make([]float64, 0)
	for _, f := range faces {
		if f.Kind != "wing" {
			continue
		}
		for _, v := range f.Vertices {
			wingXs = append(wingXs, v.X)
		}
	}
	if len(wingXs) == 0 || (trim.DihedralLeft == 0 && trim.DihedralRight == 0 && trim.Winglet == 0) {
		out := make([]Face3D, len(faces))
		copy(out, faces)
		return out
	}
	minX, maxX := wingXs[0], wingXs[0]
	for _, x := range wingXs[1:] {
		if x < minX {
			minX = x
		}
		if x > maxX {
			maxX = x
		}
	}
	center := (minX + maxX) / 2
	out := make([]Face3D, 0, len(faces))
	for _, f := range faces {
		if f.Kind != "wing" {
			out = append(out, f)
			continue
		}
		centroidX := 0.0
		for _, v := range f.Vertices {
			centroidX += v.X
		}
		centroidX /= float64(len(f.Vertices))
		angleDeg := trim.DihedralRight
		if centroidX < center {
			angleDeg = trim.DihedralLeft
		}
		angle := (angleDeg * math.Pi) / 180
		if angle == 0 && trim.Winglet == 0 {
			out = append(out, f)
			continue
		}
		q := QuatAxisAngle(Vec(1, 0, 0), angle)
		vertices := make([]fold.Point3, 0, len(f.Vertices))
		for _, v := range f.Vertices {
			rel := Vec(v.X-center, v.Y, v.Z)
			rot := Rotate(q, rel)
			vertices = append(vertices, fold.Point3{X: center + rot.X, Y: rot.Y, Z: rot.Z})
		}
		a := vertices[0]
		b := a
		c := a
		if len(vertices) > 1 {
			b = vertices[1]
		}
		if len(vertices) > 2 {
			c = vertices[2]
		}
		n := Cross(Sub(VecFromPoint(b), VecFromPoint(a)), Sub(VecFromPoint(c), VecFromPoint(a)))
		l := Length(n)
		if l > 1e-12 {
			f.Normal = Vec(n.X/l, n.Y/l, n.Z/l)
		}
		f.Vertices = vertices
		out = append(out, f)
	}
	return out
}

type Flight3DState struct {
	T        float64 `json:"t"`
	Position Vec3    `json:"position"`
	Velocity Vec3    `json:"velocity"`
	Q        Quat    `json:"q"`
	Omega    Vec3    `json:"omega"`
}

type Sample3D struct {
	T        float64 `json:"t"`
	Position Vec3    `json:"position"`
	Velocity Vec3    `json:"velocity"`
	Q        Quat    `json:"q"`
	Omega    Vec3    `json:"omega"`
	AirSpeed float64 `json:"airSpeed"`
	AlphaDeg float64 `json:"alphaDeg"`
	BetaDeg  float64 `json:"betaDeg"`
	Force    Vec3    `json:"force"`
	Moment   Vec3    `json:"moment"`
}

type Contact struct {
	Kind  string  `json:"kind"`
	Point Vec3    `json:"point"`
	T     float64 `json:"t"`
}

type Flight3D struct {
	Samples            []Sample3D `json:"samples"`
	Contact            Contact    `json:"contact"`
	HorizontalDistance float64    `json:"horizontalDistance"`
	PathLength         float64    `json:"pathLength"`
	LateralDrift       float64    `json:"lateralDrift"`
	Duration           float64    `json:"duration"`
	MaxHeight          float64    `json:"maxHeight"`
	MaxSpeed           float64    `json:"maxSpeed"`
	Turns              float64    `json:"turns"`
	ModelVersion       int        `json:"modelVersion"`
}

type Simulation3DOptions struct {
	HZ          int
	MaxTime     float64
	SampleEvery int
}

func finiteFloat(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func sign(v float64) float64 {
	if v > 0 {
		return 1
	}
	if v < 0 {
		return -1
	}
	return 0
}

// InitialState3D builds the deterministic launch state.
func InitialState3D(t Throw3D, inertia InertiaTensor, env Environment3D) (Flight3DState, error) {
	values := [...]float64{t.Speed, t.Heading, t.Elevation, t.Roll, t.OmegaPitch, t.OmegaYaw, t.OmegaRoll, t.Height}
	for _, v := range values {
		if !finiteFloat(v) {
			return Flight3DState{}, fmt.Errorf("投掷参数必须为有限数")
		}
	}
	if t.Speed <= 0 || t.Height < 0 {
		return Flight3DState{}, fmt.Errorf("初速必须为正且释放高度非负")
	}
	heading := (t.Heading * math.Pi) / 180
	elevation := (t.Elevation * math.Pi) / 180
	roll := (t.Roll * math.Pi) / 180
	horizontal := t.Speed * math.Cos(elevation)
	q := QuatMultiply(
		QuatMultiply(QuatAxisAngle(Vec(0, 1, 0), -heading), QuatAxisAngle(Vec(0, 0, 1), roll)),
		QuatAxisAngle(Vec(1, 0, 0), elevation),
	)
	omega := Vec(
		(t.OmegaPitch*math.Pi)/180,
		(t.OmegaYaw*math.Pi)/180,
		(t.OmegaRoll*math.Pi)/180,
	)
	_ = inertia
	_ = env
	return Flight3DState{
		T:        0,
		Position: Vec(0, t.Height, 0),
		Velocity: Vec(horizontal*math.Cos(heading), t.Speed*math.Sin(elevation), horizontal*math.Sin(heading)),
		Q:        q,
		Omega:    omega,
	}, nil
}

type coefficient struct {
	CL float64
	CD float64
}

type coefficientCacheKey struct {
	Version   string
	AlphaBits uint64
	SpeedBits uint64
	Aero      model.Aero
}

type coefficientCache map[coefficientCacheKey]coefficient

func (c coefficientCache) get(alpha float64, a model.Aero, speed float64) coefficient {
	if c == nil {
		return coefficients(alpha, a, speed)
	}
	key := coefficientCacheKey{
		Version:   coefficientCacheVersion,
		AlphaBits: math.Float64bits(alpha),
		SpeedBits: math.Float64bits(speed),
		Aero:      a,
	}
	if hit, ok := c[key]; ok {
		return hit
	}
	value := coefficients(alpha, a, speed)
	c[key] = value
	return value
}

// coefficients mirrors model.ts coefficients(alpha, aero, v) with the default
// 'empirical' drag model. Operation order is deliberately identical to TS.
func coefficients(alpha float64, a model.Aero, speed float64) coefficient {
	wrapped := math.Atan2(math.Sin(alpha), math.Cos(alpha))
	absolute := math.Abs(wrapped)
	back := absolute > math.Pi/2
	incidence := absolute
	if back {
		incidence = math.Pi - absolute
	}
	transition := (1 - math.Tanh((incidence-14*math.Pi/180)/(6*math.Pi/180))) / 2
	slope := 2 * math.Pi * a.AspectRatio / (a.AspectRatio + 2)
	separatedSlope := 2 * .95 * (slope / 5.2)
	transitionAtZero := (1 - math.Tanh((-14*math.Pi/180)/(6*math.Pi/180))) / 2
	attachedSlope := (slope - (1-transitionAtZero)*separatedSlope) / transitionAtZero
	attached := attachedSlope * math.Sin(incidence)
	separated := .95 * (slope / 5.2) * math.Sin(2*incidence)
	magnitude := transition*attached + (1-transition)*separated
	backSign := 1.0
	if back {
		backSign = -1
	}
	cl := sign(wrapped) * backSign * magnitude
	cd0 := .025 + .01*(a.Span*a.Chord/a.WingArea)
	induced := cl * cl / (math.Pi * a.AspectRatio * .8)
	form := (1 - transition) * 1.9 * math.Sin(incidence) * math.Sin(incidence)
	return coefficient{CL: cl, CD: cd0 + induced + form}
}

type ForceResult struct {
	Force    Vec3
	Moment   Vec3
	AirSpeed float64
	AlphaDeg float64
	BetaDeg  float64
}

// ForcesAt computes local aerodynamics on every exposed near-horizontal face
// and sums the resulting force and moment about the mass centre.
func ForcesAt(st Flight3DState, faces []Face3D, a model.Aero, inertia InertiaTensor, env Environment3D) (ForceResult, error) {
	return forcesAt(st, faces, a, inertia, env, nil)
}

func forcesAt(st Flight3DState, faces []Face3D, a model.Aero, inertia InertiaTensor, env Environment3D, cache coefficientCache) (ForceResult, error) {
	cgLocal := VecFromPoint(inertia.CG)
	axes := Axes(st.Q)
	r := axes.R
	up := axes.Up
	wind := env.Wind(st.Position, st.T)
	force := Vec(0, -inertia.Mass*env.Gravity, 0)
	moment := Vec3{}
	lifting := make([]Face3D, 0, len(faces))
	for _, f := range faces {
		if f.Area > 1e-8 && f.Normal.Y > 0.5 {
			lifting = append(lifting, f)
		}
	}
	totalLiftingArea := 0.0
	for _, f := range lifting {
		totalLiftingArea += f.Area
	}
	if totalLiftingArea < 1e-9 {
		totalLiftingArea = 1e-9
	}
	if !(a.WingArea > 0) || !finiteFloat(a.WingArea) {
		return ForceResult{}, fmt.Errorf("有效气动面积无效")
	}
	areaScale := a.WingArea / totalLiftingArea
	speedAccum := 0.0
	opacity := 0.0
	alphaAccum := 0.0
	betaAccum := 0.0
	for _, face := range lifting {
		if face.Area < 1e-9 {
			continue
		}
		centroid := Vec3{}
		for _, v := range face.Vertices {
			centroid = Add(centroid, VecFromPoint(v))
		}
		local := Scale(centroid, 1/float64(len(face.Vertices)))
		arm := Sub(local, cgLocal)
		armWorld := Rotate(st.Q, arm)
		rotational := Cross(st.Omega, arm)
		pointLocalVelocity := Add(st.Velocity, Rotate(st.Q, rotational))
		relative := Sub(pointLocalVelocity, wind)
		v := Length(relative)
		if v < 1e-6 {
			continue
		}
		flow := Scale(relative, 1/v)
		normal := Normalize(Rotate(st.Q, face.Normal))
		qDyn := 0.5 * env.Density * v * v
		cosA := Dot(normal, flow)
		alpha := math.Asin(clamp(-cosA))
		beta := math.Asin(clamp(Dot(flow, r)))
		c := cache.get(alpha, a, v)
		liftDir := Sub(normal, Scale(flow, Dot(normal, flow)))
		if Length(liftDir) < 1e-8 {
			liftDir = Rotate(st.Q, up)
		}
		liftDir = Normalize(liftDir)
		lift := c.CL * qDyn * face.Area * areaScale
		drag := c.CD * qDyn * face.Area * areaScale
		f := Add(Scale(liftDir, lift), Scale(flow, -drag))
		force = Add(force, f)
		moment = Add(moment, Cross(armWorld, f))
		speedAccum += v * face.Area
		alphaAccum += alpha * face.Area
		betaAccum += beta * face.Area
		opacity += face.Area
	}
	sideFlow := Dot(Sub(st.Velocity, wind), r)
	bodyDrag := sign(sideFlow) * 0.02 * a.BodySideArea * 0.5 * env.Density * sideFlow * sideFlow
	force = Add(force, Scale(r, bodyDrag))
	totalArea := 1e-9
	if opacity > totalArea {
		totalArea = opacity
	}
	return ForceResult{
		Force:    force,
		Moment:   moment,
		AirSpeed: speedAccum / totalArea,
		AlphaDeg: (alphaAccum / totalArea * 180) / math.Pi,
		BetaDeg:  (betaAccum / totalArea * 180) / math.Pi,
	}, nil
}

func clamp(v float64) float64 {
	if v > 1 {
		return 1
	}
	if v < -1 {
		return -1
	}
	return v
}

// lowestPointY checks real folded vertices, not the mass centre.
func lowestPointY(st Flight3DState, faces []Face3D, cg fold.Point3) float64 {
	min := math.Inf(1)
	cgVec := VecFromPoint(cg)
	for _, face := range faces {
		for _, v := range face.Vertices {
			y := Add(st.Position, Rotate(st.Q, Sub(VecFromPoint(v), cgVec))).Y
			if y < min {
				min = y
			}
		}
	}
	return min
}

type derivativeResult struct {
	DV     Vec3
	DOmega Vec3
	A      ForceResult
}

func derivative(st Flight3DState, faces []Face3D, a model.Aero, inertia InertiaTensor, env Environment3D, cache coefficientCache) (derivativeResult, error) {
	res, err := forcesAt(st, faces, a, inertia, env, cache)
	if err != nil {
		return derivativeResult{}, err
	}
	qConj := Quat{st.Q[0], -st.Q[1], -st.Q[2], -st.Q[3]}
	momentBody := Rotate(qConj, res.Moment)
	angular, err := AngularAcceleration(inertia, st.Omega, momentBody)
	if err != nil {
		return derivativeResult{}, err
	}
	return derivativeResult{DV: Scale(res.Force, 1/inertia.Mass), DOmega: angular, A: res}, nil
}

func copySample(s Flight3DState, a ForceResult) Sample3D {
	return Sample3D{
		T:        s.T,
		Position: s.Position,
		Velocity: s.Velocity,
		Q:        s.Q,
		Omega:    s.Omega,
		AirSpeed: a.AirSpeed,
		AlphaDeg: a.AlphaDeg,
		BetaDeg:  a.BetaDeg,
		Force:    a.Force,
		Moment:   a.Moment,
	}
}

// Simulate3D runs the deterministic RK2 midpoint integration and returns
// full telemetry plus the summary; no second solve is performed for the
// summary or diagnostics.
func Simulate3D(initial Flight3DState, faces []Face3D, a model.Aero, inertia InertiaTensor, env Environment3D, options *Simulation3DOptions) (Flight3D, error) {
	hz := 240
	maxTime := 60.0
	sampleEvery := 0
	if options != nil {
		if options.HZ != 0 {
			hz = options.HZ
		}
		if options.MaxTime != 0 {
			maxTime = options.MaxTime
		}
		sampleEvery = options.SampleEvery
	}
	if hz < 30 || hz > 1920 || math.Trunc(float64(hz)) != float64(hz) {
		return Flight3D{}, fmt.Errorf("积分频率必须 30–1920 Hz")
	}
	dt := 1 / float64(hz)
	if sampleEvery == 0 {
		sampleEvery = int(math.Round(float64(hz) / 30))
		if sampleEvery < 1 {
			sampleEvery = 1
		}
	}
	st := initial // all fields are values: Quat is [4]float64, no slice aliasing
	cache := make(coefficientCache)
	first, err := forcesAt(st, faces, a, inertia, env, cache)
	if err != nil {
		return Flight3D{}, err
	}
	samples := []Sample3D{copySample(st, first)}
	contact := Contact{}
	pathLength := 0.0
	maxHeight := st.Position.Y
	maxSpeed := Length(st.Velocity)
	turns := 0.0
	lastHeading := math.Atan2(st.Velocity.Z, st.Velocity.X)
	lastLowest := lowestPointY(st, faces, inertia.CG)
	steps := int(math.Floor(maxTime * float64(hz)))
	foundContact := false

	for i := 0; i < steps; i++ {
		start := st
		d0, err := derivative(start, faces, a, inertia, env, cache)
		if err != nil {
			return Flight3D{}, err
		}
		mid := Flight3DState{
			T:        start.T + dt/2,
			Position: Add(start.Position, Scale(start.Velocity, dt/2)),
			Velocity: Add(start.Velocity, Scale(d0.DV, dt/2)),
			Q:        IntegrateQuat(start.Q, start.Omega, dt/2),
			Omega:    Add(start.Omega, Scale(d0.DOmega, dt/2)),
		}
		d1, err := derivative(mid, faces, a, inertia, env, cache)
		if err != nil {
			return Flight3D{}, err
		}
		next := Flight3DState{
			T:        start.T + dt,
			Position: Add(start.Position, Scale(mid.Velocity, dt)),
			Velocity: Add(start.Velocity, Scale(d1.DV, dt)),
			Q:        IntegrateQuat(start.Q, mid.Omega, dt),
			Omega:    Add(start.Omega, Scale(d1.DOmega, dt)),
		}
		if !FiniteVec(next.Position) || !FiniteVec(next.Velocity) || !FiniteVec(next.Omega) || !finiteQuat(next.Q) {
			contact = Contact{Kind: "numeric", Point: start.Position, T: start.T}
			foundContact = true
			break
		}
		lowest := lowestPointY(next, faces, inertia.CG)
		outOfBounds := math.Abs(next.Position.X) > env.Bounds.X || math.Abs(next.Position.Z) > env.Bounds.Z
		if lowest <= 0 || next.Position.Y > env.Ceiling || outOfBounds {
			frac := 1.0
			if lowest < lastLowest {
				frac = math.Max(0, math.Min(1, lastLowest/math.Max(1e-9, lastLowest-lowest)))
			}
			point := Add(start.Position, Scale(Sub(next.Position, start.Position), frac))
			kind := "wall"
			if lowest <= 0 {
				kind = "ground"
			} else if next.Position.Y > env.Ceiling {
				kind = "ceiling"
			}
			contact = Contact{Kind: kind, Point: point, T: start.T + dt*frac}
			next.Position = point
			next.T = start.T + dt*frac
			samples = append(samples, copySample(next, d1.A))
			foundContact = true
			break
		}
		pathLength += Length(Sub(next.Position, start.Position))
		if next.Position.Y > maxHeight {
			maxHeight = next.Position.Y
		}
		speed := Length(next.Velocity)
		if speed > maxSpeed {
			maxSpeed = speed
		}
		heading := math.Atan2(next.Velocity.Z, next.Velocity.X)
		delta := heading - lastHeading
		for delta > math.Pi {
			delta -= 2 * math.Pi
		}
		for delta < -math.Pi {
			delta += 2 * math.Pi
		}
		turns += delta
		lastHeading = heading
		st = next
		lastLowest = lowest
		if i%sampleEvery == 0 {
			samples = append(samples, copySample(st, d1.A))
		}
	}
	if !foundContact {
		contact = Contact{Kind: "timeout", Point: st.Position, T: st.T}
		aEnd, err := forcesAt(st, faces, a, inertia, env, cache)
		if err != nil {
			return Flight3D{}, err
		}
		samples = append(samples, copySample(st, aEnd))
	}
	end := samples[len(samples)-1]
	startPt := samples[0].Position
	endPt := end.Position
	return Flight3D{
		Samples:            samples,
		Contact:            contact,
		HorizontalDistance: math.Hypot(endPt.X-startPt.X, endPt.Z-startPt.Z),
		PathLength:         pathLength,
		LateralDrift:       endPt.Z - startPt.Z,
		Duration:           end.T,
		MaxHeight:          maxHeight,
		MaxSpeed:           maxSpeed,
		Turns:              math.Abs(turns) / (2 * math.Pi),
		ModelVersion:       FLIGHT_3D_MODEL_VERSION,
	}, nil
}

// Playback3D interpolates telemetry with quaternion slerp for replay.
func Playback3D(flight Flight3D, t float64) Sample3D {
	s := flight.Samples
	if t <= 0 {
		return s[0]
	}
	if t >= flight.Duration {
		return s[len(s)-1]
	}
	i := 0
	for i+1 < len(s) && s[i+1].T < t {
		i++
	}
	a := s[i]
	b := s[i+1]
	if i+1 >= len(s) {
		b = s[len(s)-1]
	}
	f := (t - a.T) / math.Max(1e-9, b.T-a.T)
	lerp := func(x, y float64) float64 { return x + (y-x)*f }
	lerpV := func(x, y Vec3) Vec3 { return Vec(lerp(x.X, y.X), lerp(x.Y, y.Y), lerp(x.Z, y.Z)) }
	return Sample3D{
		T:        t,
		Position: lerpV(a.Position, b.Position),
		Velocity: lerpV(a.Velocity, b.Velocity),
		Q:        Slerp(a.Q, b.Q, f),
		Omega:    lerpV(a.Omega, b.Omega),
		AirSpeed: lerp(a.AirSpeed, b.AirSpeed),
		AlphaDeg: lerp(a.AlphaDeg, b.AlphaDeg),
		BetaDeg:  lerp(a.BetaDeg, b.BetaDeg),
		Force:    lerpV(a.Force, b.Force),
		Moment:   lerpV(a.Moment, b.Moment),
	}
}
