package render2d

import (
	"fmt"
	"math"
	"strconv"

	"foldfly/internal/i18n"
	"foldfly/internal/theme"
)

type FlightSample struct {
	T, X, Y, Z, Psi, Pitch float64
}

type FlightPath struct {
	Samples  []FlightSample
	Landed   bool
	Distance float64
}

type Launch struct {
	Speed, Wind, Crosswind, Angle float64
}

type FlightOptions struct {
	HidePreview    bool
	FollowCamera   bool
	TopView        bool
	Paused         bool
	AccuracyTarget float64
	HasTarget      bool
}

type MarkLine struct {
	Value float64
	Label string
	Color string
}

// ChargeState is the pure drag-to-throw presentation state. Speed/Angle are
// already resolved by the throw-control logic; render2d never derives them.
type ChargeState struct {
	Anchor, Pointer, PullVector Point
	Ready                       bool
	ChargeRatio                 float64
	Angle, Speed                float64
}

// Telemetry is the diagnostic snapshot drawn by the HUD and force arrows.
type Telemetry struct {
	T, AirSpeed, AlphaDeg, PitchDeg, Reynolds  float64
	LiftToDrag, LoadFactor, VortexLiftSharePct float64
	CD, CL                                     float64
	Lift, Drag, Weight, Speed                  float64
	LiftDir, DragDir, VelocityDir              Point
	Finished                                   bool
}

type PolarPoint struct{ AlphaDeg, CD, CL float64 }

type PolarCurve struct {
	Curve                       []PolarPoint
	BestGlide, MinSink          PolarPoint
	BestGlideLD, BestGlideSpeed float64
	MinSinkRate, CLMax          float64
	ShortPeriod, Phugoid        float64
}

type EnergyPoint struct{ T, X, Y, SpecificEnergy float64 }

type EnergyProfile struct {
	Points                                   []EnergyPoint
	InitialSpecificEnergy                    float64
	PotentialConversionPct, ClimbDragLossPct float64
	// Gravity scales height to potential energy for the area fill. The
	// caller supplies the physics value (aero.GRAVITY); zero falls back to
	// the sea-level constant so fixtures stay valid.
	Gravity float64
}

type GlideCallout struct{ X, Y, LD float64 }

// RecordOverlay carries historical display values only; it never feeds
// calibration or scoring. Values are supplied by the caller.
type RecordOverlay struct {
	Kind                              string // "distance" or "duration"
	DistanceMilestone, DistanceRecord float64
	DurationMilestone, DurationRecord float64
}

type FlightInput struct {
	Preview FlightPath
	Actual  *FlightPath
	Ghost   *FlightPath
	Elapsed float64
	Launch  *Launch
	Options FlightOptions
	Marks   []MarkLine
	Lang    i18n.Language

	Charge    *ChargeState
	Telemetry *Telemetry
	Polar     *PolarCurve
	Energy    *EnergyProfile
	Glide     *GlideCallout
	Records   *RecordOverlay
	Celebrate bool
}

func pointValues(in FlightInput) (maxX, maxY, maxZ float64) {
	maxX, maxY, maxZ = 10, 2, 0
	paths := []*FlightPath{&in.Preview}
	if in.Actual != nil {
		paths = append(paths, in.Actual)
	}
	if in.Ghost != nil {
		paths = append(paths, in.Ghost)
	}
	for _, p := range paths {
		for _, s := range p.Samples {
			maxX = math.Max(maxX, s.X)
			maxY = math.Max(maxY, s.Y)
			maxZ = math.Max(maxZ, math.Abs(s.Z))
		}
	}
	if in.Launch != nil {
		maxX = math.Max(maxX, math.Max(6, in.Launch.Speed*2))
		maxZ = math.Max(maxZ, math.Abs(in.Launch.Crosswind)*3)
	}
	return
}

func sampleAt(path FlightPath, elapsed float64) FlightSample {
	for i := len(path.Samples) - 1; i >= 0; i-- {
		if path.Samples[i].T <= elapsed {
			return path.Samples[i]
		}
	}
	if len(path.Samples) > 0 {
		return path.Samples[0]
	}
	return FlightSample{}
}

func limited(path FlightPath, elapsed float64, topView bool) []Point {
	out := make([]Point, 0, len(path.Samples))
	for _, s := range path.Samples {
		if s.T > elapsed {
			continue
		}
		if topView {
			out = append(out, Point{X: s.X, Y: s.Z})
		} else {
			out = append(out, Point{X: s.X, Y: s.Y})
		}
	}
	return out
}

// BuildFlightCommands generates the side-view or top-view flight command
// stream. Camera mapping is presentation-only: it never feeds physics.
func BuildFlightCommands(in FlightInput) (Stream, error) {
	var s Stream
	lang := in.Lang
	if lang == "" {
		lang = i18n.ZH
	}
	s.Add(Clear())
	if in.Options.TopView {
		buildTopView(&s, in, lang)
	} else {
		buildSideView(&s, in, lang)
	}
	if in.Celebrate && in.Actual != nil && in.Actual.Landed {
		confetti, err := BuildConfettiCommands(ConfettiInput{
			Seed:    int64(in.Actual.Distance*1000 + in.Elapsed*100),
			Count:   48,
			Center:  Point{X: CanvasWidth / 2, Y: 180},
			SpreadX: 760,
			SpreadY: 320,
		})
		if err != nil {
			return Stream{}, err
		}
		for _, c := range confetti.Commands() {
			s.Add(c)
		}
	}
	if err := s.Validate(); err != nil {
		return Stream{}, err
	}
	return s, nil
}

// FlightLaunchAnchor returns the side-view canvas point where a drag throw
// starts, so the input bridge can map pointer coordinates consistently.
func FlightLaunchAnchor(in FlightInput) Point {
	in.Options.FollowCamera = false
	_, maxY, _ := pointValues(in)
	sy := (HorizonY - 40) / maxY
	return Point{X: 60, Y: HorizonY - 1.5*sy}
}

func trajectory(s *Stream, points []Point, mapPoint func(Point) Point, color string, width float64, dash []float64) {
	if len(points) < 2 {
		return
	}
	canvas := make([]Point, 0, len(points))
	for _, p := range points {
		canvas = append(canvas, mapPoint(p))
	}
	s.Add(Polyline(canvas, color, width, dash))
}

func planeSprite(center Point, angle float64) []Point {
	base := []Point{{X: 14, Y: 0}, {X: -9, Y: 7}, {X: -5, Y: 0}, {X: -9, Y: -7}}
	c, sn := math.Cos(angle), math.Sin(angle)
	out := make([]Point, 0, len(base))
	for _, p := range base {
		out = append(out, Point{X: center.X + p.X*c - p.Y*sn, Y: center.Y + p.X*sn + p.Y*c})
	}
	return out
}

func buildSideView(s *Stream, in FlightInput, lang i18n.Language) {
	maxX, maxY, _ := pointValues(in)
	minX := 0.0
	if in.Options.FollowCamera && in.Actual != nil {
		minX = math.Max(0, sampleAt(*in.Actual, in.Elapsed).X-20)
		maxX = math.Max(maxX, minX+30)
	}
	sy := (HorizonY - 40) / maxY
	mapX := func(x float64) float64 { return 60 + (x-minX)*(820/(maxX-minX)) }
	mapY := func(y float64) float64 { return HorizonY - y*sy }
	mapPoint := func(p Point) Point { return Point{X: mapX(p.X), Y: mapY(p.Y)} }

	s.Add(GradientRect(0, 0, CanvasWidth, HorizonY, theme.Sky, theme.SkyHi))
	// Monochrome clouds with parallax while the follow camera is active.
	cloudShift := 0.0
	if in.Options.FollowCamera {
		cloudShift = math.Mod(minX*14, 960)
	}
	s.Add(Save())
	s.Add(Alpha(0.65))
	for _, cloud := range []Point{{X: 180, Y: 95}, {X: 520, Y: 72}, {X: 810, Y: 110}} {
		cx := math.Mod(cloud.X-cloudShift+1080, 960)
		s.Add(Circle(cx, cloud.Y, 24, theme.Paper, "", 0))
	}
	s.Add(Alpha(1))
	s.Add(Restore())

	// Altitude grid.
	step := 1.0
	if maxY > 35 {
		step = 10
	} else if maxY > 15 {
		step = 5
	} else if maxY > 6 {
		step = 2
	}
	for h := step; h < maxY*0.95; h += step {
		y := mapY(h)
		s.Add(Line(54, y, 920, y, theme.Paper, 1, []float64{4, 6}))
		s.Add(Text(16, y+4, strconv.FormatFloat(h, 'f', 0, 64)+" m", FontMono, 11, theme.Ink, "left"))
	}
	addWindStreamlines(s, in.Launch, lang)

	// Ground block and horizon.
	s.Add(FillRect(0, HorizonY, CanvasWidth, GroundHeight, theme.Grass))
	addGrassBlades(s, minX, maxX, mapX)
	s.Add(Line(0, HorizonY, CanvasWidth, HorizonY, theme.Ink, 1.5, nil))
	tickStep := 1.0
	if maxX-minX > 50 {
		tickStep = 5
	} else if maxX-minX > 20 {
		tickStep = 2
	}
	first := math.Ceil(minX/tickStep) * tickStep
	for m := first; m <= maxX; m += tickStep {
		tx := mapX(m)
		major := math.Mod(m, tickStep*5) == 0
		length := 5.0
		if major {
			length = 10
		}
		s.Add(Line(tx, HorizonY, tx, HorizonY+length, theme.Ink, 1, nil))
	}
	for i := 0; i <= 4; i++ {
		label := strconv.FormatFloat(minX+(maxX-minX)*float64(i)/4, 'f', 0, 64) + " m"
		s.Add(Text(60+840*float64(i)/4, 558, label, FontMono, 16, theme.Ink, "left"))
	}
	addMarks(s, in, lang, mapX, HorizonY)
	addRecords(s, in, lang, mapX)
	if in.Options.HasTarget {
		tx := mapX(in.Options.AccuracyTarget)
		s.Add(Line(tx, 90, tx, HorizonY, theme.MarkRed, 2, []float64{12, 6, 2, 6}))
		s.Add(Text(tx+5, 104, i18n.Translate(lang, "靶线 {target} m", i18n.Vars{
			"target": strconv.FormatFloat(in.Options.AccuracyTarget, 'f', 0, 64),
		}), FontMono, 12, theme.MarkRed, "left"))
	}

	if !in.Options.HidePreview {
		trajectory(s, limited(in.Preview, math.Inf(1), false), mapPoint, theme.Ink, 2.5, []float64{8, 8})
	}

	originX, originY := mapX(0), mapY(1.5)
	launch := in.Launch
	if in.Charge != nil && in.Charge.Ready && launch != nil {
		copyLaunch := *launch
		copyLaunch.Angle = in.Charge.Angle
		copyLaunch.Speed = in.Charge.Speed
		launch = &copyLaunch
	}
	addLaunchStand(s, originX, originY, launch, in.Actual == nil)
	if in.Actual == nil {
		if in.Charge != nil {
			addChargeSlingshot(s, originX, originY, *in.Charge, lang)
		} else {
			addThrowPrompt(s, originX, originY, lang)
		}
	}

	refFlight, refLimit := in.Preview, math.Inf(1)
	if in.Actual != nil {
		refFlight, refLimit = *in.Actual, in.Elapsed
	}
	if in.Actual != nil || !in.Options.HidePreview {
		addApogeeCallout(s, refFlight, refLimit, mapX, sy, lang)
	}
	if in.Glide != nil && in.Glide.X > 1.2 && in.Glide.Y > 0.35 && in.Elapsed >= 0 {
		gx, gy := mapX(in.Glide.X), mapY(in.Glide.Y)
		s.Add(Circle(gx, gy, 4, theme.Paper, theme.Gold, 1.5))
		s.Add(Text(math.Min(890, math.Max(64, gx)), math.Min(508, gy+16),
			i18n.Translate(lang, "滑翔切入 L/D {ld}", i18n.Vars{
				"ld": strconv.FormatFloat(in.Glide.LD, 'f', 1, 64),
			}), FontMono, 10, theme.Ink, "center"))
	}

	if in.Ghost != nil && !in.Options.HidePreview {
		trajectory(s, limited(*in.Ghost, in.Elapsed, false), mapPoint, theme.Pencil, 2.5, []float64{8, 8})
		ghostPos := sampleAt(*in.Ghost, math.Min(in.Elapsed, ghostDuration(*in.Ghost)))
		center := mapPoint(Point{X: ghostPos.X, Y: ghostPos.Y})
		s.Add(Polygon(planeSprite(center, -ghostPos.Pitch), theme.Pencil, theme.Pencil, 1, 0))
	}
	if in.Actual != nil {
		trajectory(s, limited(*in.Actual, in.Elapsed, false), mapPoint, theme.Ink, 2.5, nil)
		pos := sampleAt(*in.Actual, in.Elapsed)
		center := mapPoint(Point{X: pos.X, Y: pos.Y})
		if in.Telemetry == nil || !in.Telemetry.Finished {
			addForceVectors(s, center, in.Telemetry)
		}
		s.Add(Polygon(planeSprite(center, -pos.Pitch), theme.Ink, theme.Ink, 1, 0))
		if in.Actual.Landed {
			addLandingPin(s, mapX(in.Actual.Distance), HorizonY, in.Actual.Distance)
		}
	} else if in.Telemetry != nil {
		addForceVectors(s, Point{X: originX, Y: originY}, in.Telemetry)
	}
	if in.Telemetry != nil {
		addTelemetryHud(s, *in.Telemetry, lang)
	}
	if in.Telemetry != nil && (in.Polar != nil || in.Energy != nil) {
		addInsetCard(s, lang)
	}
	if in.Polar != nil && in.Telemetry != nil {
		addPolarInset(s, *in.Polar, *in.Telemetry, lang)
	}
	if in.Energy != nil && in.Telemetry != nil {
		addEnergyInset(s, *in.Energy, *in.Telemetry, lang)
	}
	if in.Options.Paused && in.Actual != nil {
		s.Add(FillRect(422, 16, 116, 30, theme.Paper))
		AddRectOutline(s, 422, 16, 116, 30, theme.Ink, 1.4, nil)
		s.Add(Text(480, 35, i18n.T(lang, "❚❚ 已暂停"), FontMono, 12, theme.Ink, "center"))
	}
}

func ghostDuration(path FlightPath) float64 {
	if len(path.Samples) == 0 {
		return 0
	}
	return path.Samples[len(path.Samples)-1].T
}

func addGrassBlades(s *Stream, minX, maxX float64, mapX func(float64) float64) {
	startM := math.Floor(minX*2) / 2
	endM := math.Ceil(maxX * 2)
	s.Add(Save())
	s.Add(Alpha(0.24))
	for m := startM; m <= endM; m += 0.5 {
		hash := math.Mod(math.Abs(math.Sin(m*127.1)*43758.5453), 1)
		x := mapX(m + (hash-0.5)*0.35)
		if x < -10 || x > 970 {
			continue
		}
		y := 522 + hash*14
		s.Add(Line(x, y+4, x+(hash-0.5)*5, y-3, theme.Ink, 1, nil))
	}
	s.Add(Alpha(1))
	s.Add(Restore())
}

func addWindStreamlines(s *Stream, launch *Launch, lang i18n.Language) {
	if launch == nil || launch.Wind == 0 {
		return
	}
	dir := 1.0
	if launch.Wind < 0 {
		dir = -1
	}
	length := math.Min(120, 28+math.Abs(launch.Wind)*10)
	s.Add(Save())
	s.Add(Alpha(0.55))
	for _, pt := range []Point{{X: 460, Y: 40}, {X: 535, Y: 50}} {
		ex := pt.X + dir*length
		s.Add(Line(pt.X, pt.Y, ex, pt.Y, theme.Ink, 1.4, nil))
		s.Add(Line(ex, pt.Y, ex-dir*6, pt.Y-4, theme.Ink, 1.4, nil))
		s.Add(Line(ex, pt.Y, ex-dir*6, pt.Y+4, theme.Ink, 1.4, nil))
	}
	label := i18n.Translate(lang, "逆风 {wind} m/s", i18n.Vars{
		"wind": strconv.FormatFloat(launch.Wind, 'f', 0, 64),
	})
	if launch.Wind > 0 {
		label = i18n.Translate(lang, "顺风 +{wind}", i18n.Vars{
			"wind": strconv.FormatFloat(launch.Wind, 'f', 0, 64),
		})
	}
	s.Add(Text(458, 28, label, FontMono, 12, theme.Ink, "left"))
	s.Add(Alpha(1))
	s.Add(Restore())
}

func addThrowPrompt(s *Stream, ox, oy float64, lang i18n.Language) {
	s.Add(Save())
	s.Add(Alpha(0.32))
	AddArc(s, ox, oy, 26, 0, 2*math.Pi, theme.MarkRed, 1.4, []float64{4, 4})
	s.Add(Alpha(0.85))
	s.Add(Text(math.Max(16, ox-12), math.Min(508, oy+48),
		i18n.T(lang, "↖ 向后下方拖动蓄力，松手投掷"), FontMono, 11, theme.Ink, "left"))
	s.Add(Alpha(1))
	s.Add(Restore())
}

func addChargeSlingshot(s *Stream, ox, oy float64, charge ChargeState, lang i18n.Language) {
	pullX, pullY := ox+charge.PullVector.X, oy+charge.PullVector.Y
	color := theme.Pencil
	if charge.Ready {
		color = theme.MarkRed
	}
	dash := []float64{5, 4}
	s.Add(Line(ox, oy, pullX, pullY, color, boolWidth(charge.Ready, 1.4, 2.2), dash))
	s.Add(Circle(pullX, pullY, 6, color, "", 0))
	if charge.Ready {
		ratio := clamp01(charge.ChargeRatio)
		AddArc(s, ox, oy, 32, -math.Pi/2, -math.Pi/2+2*math.Pi*ratio, theme.Gold, 3, nil)
	}
	var label string
	if charge.Ready {
		label = i18n.Translate(lang, "蓄力 {charge}% · 仰角 {angle}° · 初速 {speed} m/s", i18n.Vars{
			"charge": strconv.Itoa(int(math.Round(clamp01(charge.ChargeRatio) * 100))),
			"angle":  strconv.FormatFloat(charge.Angle, 'f', 0, 64),
			"speed":  strconv.FormatFloat(charge.Speed, 'f', 1, 64),
		})
	} else {
		label = i18n.T(lang, "继续向后下方拉动以蓄力（松手取消）")
	}
	w := math.Min(340, ApproxTextWidth(label, 12)+20)
	bx := math.Max(14, math.Min(946-w, charge.Pointer.X-w/2))
	by := math.Max(68, math.Min(478, oy-58))
	s.Add(Save())
	s.Add(Alpha(0.94))
	s.Add(FillRect(bx, by, w, 26, theme.Paper))
	s.Add(Restore())
	AddRectOutline(s, bx, by, w, 26, color, 1.2, nil)
	s.Add(Text(bx+10, by+17, label, FontMono, 12, boolColor(charge.Ready, theme.Ink, theme.Pencil), "left"))
}

func boolWidth(ready bool, normal, active float64) float64 {
	if ready {
		return active
	}
	return normal
}

func boolColor(ready bool, readyColor, idleColor string) string {
	if ready {
		return readyColor
	}
	return idleColor
}

func addLaunchStand(s *Stream, ox, oy float64, launch *Launch, showReadyPlane bool) {
	s.Add(Line(ox, HorizonY, ox, oy, theme.Pencil, 1.2, []float64{3, 3}))
	s.Add(Circle(ox, oy, 3.5, theme.Ink, "", 0))
	if launch == nil {
		return
	}
	rad := launch.Angle * math.Pi / 180
	vecLen := 28 + (launch.Speed-6)*2.1
	vx, vy := ox+math.Cos(rad)*vecLen, oy-math.Sin(rad)*vecLen
	if launch.Angle > 0 {
		s.Add(Line(ox, oy, ox+26, oy, theme.Pencil, 1, nil))
		AddArc(s, ox, oy, 20, -rad, 0, theme.Pencil, 1, nil)
	}
	AddArrow(s, Point{X: ox, Y: oy}, Point{X: vx, Y: vy}, theme.MarkRed, 1.8, 7)
	if showReadyPlane {
		s.Add(Polygon(planeSprite(Point{X: ox, Y: oy}, -rad), theme.Ink, theme.Ink, 1, 0))
	}
}

func addApogeeCallout(s *Stream, path FlightPath, limit float64, mapX func(float64) float64, sy float64, lang i18n.Language) {
	if len(path.Samples) == 0 {
		return
	}
	peak := path.Samples[0]
	for _, sample := range path.Samples {
		if sample.T > limit {
			break
		}
		if sample.Y > peak.Y {
			peak = sample
		}
	}
	if peak.Y <= 1.65 {
		return
	}
	px, py := mapX(peak.X), HorizonY-peak.Y*sy
	s.Add(Circle(px, py, 3, theme.Ink, "", 0))
	s.Add(Text(math.Max(58, math.Min(900, px)), math.Max(22, py-8),
		i18n.Translate(lang, "最高 {height} m", i18n.Vars{
			"height": strconv.FormatFloat(peak.Y, 'f', 1, 64),
		}), FontMono, 11, theme.Ink, "center"))
}

func addLandingPin(s *Stream, lx, ly, distance float64) {
	x := math.Max(40, math.Min(920, lx))
	s.Add(Line(x, ly, x, ly-24, theme.MarkRed, 1.8, nil))
	s.Add(Polygon([]Point{{X: x, Y: ly - 24}, {X: x + 14, Y: ly - 19}, {X: x, Y: ly - 14}},
		theme.MarkRed, theme.MarkRed, 0, 0))
	s.Add(Text(x, ly-29, strconv.FormatFloat(distance, 'f', 1, 64)+" m", FontMono, 12, theme.MarkRed, "center"))
}

func addMarks(s *Stream, in FlightInput, lang i18n.Language, mapX func(float64) float64, bottom float64) {
	for _, mark := range in.Marks {
		x := mapX(mark.Value)
		if x < 0 || x > CanvasWidth || mark.Color == "" {
			continue
		}
		s.Add(Line(x, 120, x, bottom, mark.Color, 1.5, []float64{6, 6}))
		label := mark.Label
		if label == "" {
			label = strconv.FormatFloat(mark.Value, 'f', 0, 64) + " m"
		}
		s.Add(Text(x+6, 52, label, FontMono, 12, mark.Color, "left"))
	}
	_ = lang
}

func addRecords(s *Stream, in FlightInput, lang i18n.Language, mapX func(float64) float64) {
	r := in.Records
	if r == nil {
		return
	}
	if r.Kind != "distance" {
		s.Add(Text(705, 52, i18n.Translate(lang, "滞空赛 · {milestone} s 里程碑 / {record} s WR", i18n.Vars{
			"milestone": strconv.FormatFloat(r.DurationMilestone, 'f', 1, 64),
			"record":    strconv.FormatFloat(r.DurationRecord, 'f', 1, 64),
		}), FontMono, 15, theme.MarkRed, "left"))
		return
	}
	s.Add(Text(690, 52, i18n.Translate(lang, "距离赛 · {milestone} m 里程碑 / {record} m WR", i18n.Vars{
		"milestone": strconv.FormatFloat(r.DistanceMilestone, 'f', 2, 64),
		"record":    strconv.FormatFloat(r.DistanceRecord, 'f', 0, 64),
	}), FontMono, 15, theme.MarkRed, "left"))
	if r.DistanceMilestone > 0 {
		x := mapX(r.DistanceMilestone)
		if x >= 0 && x <= CanvasWidth {
			s.Add(Line(x, 35, x, HorizonY, theme.MarkRed, 1.5, []float64{6, 6}))
			s.Add(Text(math.Min(795, x+6), 70,
				strconv.FormatFloat(r.DistanceMilestone, 'f', 2, 64)+" m "+i18n.T(lang, "里程碑"),
				FontMono, 12, theme.MarkRed, "left"))
		}
	}
	if r.DistanceRecord > 0 {
		x := mapX(r.DistanceRecord)
		if x >= 0 && x <= CanvasWidth {
			s.Add(Line(x, 58, x, HorizonY, theme.Gold, 1.6, []float64{4, 4}))
			s.Add(Text(math.Min(845, x+6), 86,
				"WR "+strconv.FormatFloat(r.DistanceRecord, 'f', 0, 64)+"m",
				FontMono, 12, theme.Gold, "left"))
		}
	}
}

func addForceVectors(s *Stream, center Point, tm *Telemetry) {
	if tm == nil {
		return
	}
	weight := math.Max(1e-4, tm.Weight)
	clampLen := func(v, min, max float64) float64 {
		return math.Min(max, math.Max(min, v))
	}
	vectors := []struct {
		dir   Point
		len   float64
		color string
		label string
	}{
		{Point{X: 0, Y: -1}, 26, theme.Pencil, "mg"},
		{tm.DragDir, clampLen(tm.Drag/weight*32, 8, 48), theme.MarkRed, "D"},
		{tm.LiftDir, clampLen(tm.Lift/weight*26, 10, 56), theme.Ink, "L"},
		{tm.VelocityDir, clampLen(12+tm.Speed*1.4, 14, 52), theme.Gold, "v"},
	}
	for _, v := range vectors {
		end := Point{X: center.X + v.dir.X*v.len, Y: center.Y - v.dir.Y*v.len}
		AddArrow(s, center, end, v.color, 1.8, 6)
		dx, dy := end.X-center.X, end.Y-center.Y
		s.Add(Text(end.X+dx/math.Max(1, math.Hypot(dx, dy))*8-4,
			end.Y+dy/math.Max(1, math.Hypot(dx, dy))*8+3, v.label, FontMono, 10, v.color, "left"))
	}
}

func addTelemetryHud(s *Stream, tm Telemetry, lang i18n.Language) {
	x, y, w, h := 62.0, 16.0, 398.0, 48.0
	s.Add(Save())
	s.Add(Alpha(0.88))
	s.Add(FillRect(x, y, w, h, theme.Paper))
	s.Add(Restore())
	AddRectOutline(s, x, y, w, h, theme.Ink, 1, nil)
	s.Add(Text(x+10, y+19, i18n.Translate(lang, "空速 {airSpeed} m/s · 攻角 α {angle}° · 俯仰 θ {pitch}° · Re {reynolds}k", i18n.Vars{
		"airSpeed": strconv.FormatFloat(tm.AirSpeed, 'f', 1, 64),
		"angle":    strconv.FormatFloat(tm.AlphaDeg, 'f', 1, 64),
		"pitch":    strconv.FormatFloat(tm.PitchDeg, 'f', 1, 64),
		"reynolds": strconv.FormatFloat(tm.Reynolds/1000, 'f', 0, 64),
	}), FontMono, 11, theme.Ink, "left"))
	s.Add(Text(x+10, y+37, i18n.Translate(lang, "L/D {ld} · 载荷 {load}g · 涡升 {vortex}% · [L / D / mg / v]", i18n.Vars{
		"ld":     strconv.FormatFloat(tm.LiftToDrag, 'f', 1, 64),
		"load":   strconv.FormatFloat(tm.LoadFactor, 'f', 2, 64),
		"vortex": strconv.FormatFloat(tm.VortexLiftSharePct, 'f', 0, 64),
	}), FontMono, 11, theme.Pencil, "left"))
}

// addInsetCard draws the shared blueprint card frame for the polar and
// specific-energy subplots.
func addInsetCard(s *Stream, lang i18n.Language) {
	cardX, cardY := 656.0, 66.0
	s.Add(Save())
	s.Add(Alpha(0.9))
	s.Add(FillRect(cardX, cardY, 288, 152, theme.Paper))
	s.Add(Restore())
	AddRectOutline(s, cardX, cardY, 288, 152, theme.Ink, 1, nil)
	s.Add(Text(cardX+12, cardY+14, i18n.T(lang, "升阻极曲线 CL(CD)"), FontMono, 10, theme.Ink, "left"))
	AddRectOutline(s, cardX+12, cardY+22, 122, 98, theme.GridLine, 0.8, nil)
	s.Add(Text(cardX+152, cardY+14, i18n.T(lang, "比机械能 Es(x)"), FontMono, 10, theme.Ink, "left"))
	AddRectOutline(s, cardX+152, cardY+22, 124, 98, theme.GridLine, 0.8, nil)
}

func addPolarInset(s *Stream, polar PolarCurve, tm Telemetry, lang i18n.Language) {
	cardX, cardY := 656.0, 66.0
	pX, pY, pW, pH := cardX+12, cardY+22, 122.0, 98.0
	visible := make([]PolarPoint, 0, len(polar.Curve))
	for _, pt := range polar.Curve {
		if pt.AlphaDeg >= -4 && pt.AlphaDeg <= 24 {
			visible = append(visible, pt)
		}
	}
	maxCd, maxCl, minCl := 0.28, math.Max(0.45, polar.CLMax)*1.12, -0.08
	for _, pt := range visible {
		maxCd = math.Max(maxCd, pt.CD*1.08)
	}
	clamp := func(v float64) float64 { return math.Min(1, math.Max(0, v)) }
	mapCd := func(cd float64) float64 { return pX + clamp(cd/maxCd)*pW }
	mapCl := func(cl float64) float64 { return pY + pH - clamp((cl-minCl)/(maxCl-minCl))*pH }
	s.Add(Line(mapCd(0), mapCl(0), mapCd(polar.BestGlide.CD), mapCl(polar.BestGlide.CL),
		theme.Gold, 1, []float64{3, 3}))
	curve := make([]Point, 0, len(visible))
	for _, pt := range visible {
		curve = append(curve, Point{X: mapCd(pt.CD), Y: mapCl(pt.CL)})
	}
	trajectory(s, curve, func(p Point) Point { return p }, theme.Ink, 1.5, nil)
	s.Add(Circle(mapCd(polar.BestGlide.CD), mapCl(polar.BestGlide.CL), 3, theme.Gold, "", 0))
	s.Add(Circle(mapCd(polar.MinSink.CD), mapCl(polar.MinSink.CL), 2.8, theme.Grass, "", 0))
	lx, ly := mapCd(tm.CD), mapCl(tm.CL)
	s.Add(Circle(lx, ly, 4.5, "", theme.MarkRed, 1.2))
	s.Add(Circle(lx, ly, 2, theme.MarkRed, "", 0))
	s.Add(Text(pX, cardY+134, "(L/D)max "+strconv.FormatFloat(polar.BestGlideLD, 'f', 1, 64)+" @"+
		strconv.FormatFloat(polar.BestGlide.AlphaDeg, 'f', 1, 64)+"°", FontMono, 10, theme.Pencil, "left"))
	s.Add(Text(pX, cardY+146, "w_min "+strconv.FormatFloat(polar.MinSinkRate, 'f', 2, 64)+"m/s · V_eq "+
		strconv.FormatFloat(polar.BestGlideSpeed, 'f', 1, 64), FontMono, 10, theme.Pencil, "left"))
}

func addEnergyInset(s *Stream, energy EnergyProfile, tm Telemetry, lang i18n.Language) {
	cardX, cardY := 656.0, 66.0
	eX, eY, eW, eH := cardX+152, cardY+22, 124.0, 98.0
	if len(energy.Points) == 0 {
		return
	}
	maxDist, maxEs := 1.0, math.Max(20, energy.InitialSpecificEnergy*1.05)
	for _, pt := range energy.Points {
		maxDist = math.Max(maxDist, pt.X)
		maxEs = math.Max(maxEs, pt.SpecificEnergy)
	}
	clamp := func(v float64) float64 { return math.Min(1, math.Max(0, v)) }
	mapEx := func(x float64) float64 { return eX + clamp(x/maxDist)*eW }
	mapEy := func(es float64) float64 { return eY + eH - clamp(es/maxEs)*eH }
	if len(energy.Points) >= 3 {
		g := energy.Gravity
		if g <= 0 {
			g = 9.81
		}
		area := []Point{{X: eX, Y: eY + eH}}
		for _, pt := range energy.Points {
			area = append(area, Point{X: mapEx(pt.X), Y: mapEy(g * math.Max(0, pt.Y))})
		}
		last := energy.Points[len(energy.Points)-1]
		area = append(area, Point{X: mapEx(last.X), Y: eY + eH})
		s.Add(Save())
		s.Add(Alpha(0.45))
		s.Add(Polygon(area, theme.Sky, "", 0, 0))
		s.Add(Restore())
	}
	curve := make([]Point, 0, len(energy.Points))
	for _, pt := range energy.Points {
		curve = append(curve, Point{X: mapEx(pt.X), Y: mapEy(pt.SpecificEnergy)})
	}
	trajectory(s, curve, func(p Point) Point { return p }, theme.Ink, 1.4, nil)
	current := energy.Points[len(energy.Points)-1]
	for _, pt := range energy.Points {
		if pt.T >= tm.T {
			current = pt
			break
		}
	}
	cx := mapEx(current.X)
	s.Add(Line(cx, eY, cx, eY+eH, theme.MarkRed, 1, nil))
	s.Add(Circle(cx, mapEy(current.SpecificEnergy), 2.8, theme.MarkRed, "", 0))
	s.Add(Text(eX, cardY+134, i18n.Translate(lang, "势能转化 {conversion}% · 阻耗 {loss}%", i18n.Vars{
		"conversion": strconv.FormatFloat(energy.PotentialConversionPct, 'f', 0, 64),
		"loss":       strconv.FormatFloat(energy.ClimbDragLossPct, 'f', 0, 64),
	}), FontMono, 10, theme.Pencil, "left"))
}

func buildTopView(s *Stream, in FlightInput, lang i18n.Language) {
	maxX, _, maxZ := pointValues(in)
	scale := math.Min((CanvasWidth-120)/maxX, (CanvasHeight-120)/(2*maxZ+4))
	mapX := func(x float64) float64 { return 60 + x*scale }
	mapZ := func(z float64) float64 { return 300 + z*scale }
	mapPoint := func(p Point) Point { return Point{X: mapX(p.X), Y: mapZ(p.Y)} }

	s.Add(FillRect(0, 0, CanvasWidth, CanvasHeight, theme.Paper))
	for gx := 0.0; gx <= maxX; gx += 5 {
		s.Add(Line(mapX(gx), 30, mapX(gx), CanvasHeight-30, theme.GridLine, 0.8, nil))
	}
	for gz := -math.Ceil(maxZ/5) * 5; gz <= math.Ceil(maxZ/5)*5; gz += 5 {
		s.Add(Line(30, mapZ(gz), CanvasWidth-30, mapZ(gz), theme.GridLine, 1.2, nil))
	}
	s.Add(Line(mapX(0), 30, mapX(0), CanvasHeight-30, theme.Ink, 2, nil))
	for gx := 0.0; gx <= maxX; gx += 10 {
		s.Add(Text(mapX(gx)+4, CanvasHeight-14, strconv.FormatFloat(gx, 'f', 0, 64)+"m", FontMono, 12, theme.Pencil, "left"))
	}
	if in.Options.HasTarget {
		tx := mapX(in.Options.AccuracyTarget)
		s.Add(Line(tx, 30, tx, CanvasHeight-30, theme.MarkRed, 2, []float64{12, 6, 2, 6}))
		s.Add(Text(tx+4, 44, i18n.Translate(lang, "靶线 {target} m", i18n.Vars{
			"target": strconv.FormatFloat(in.Options.AccuracyTarget, 'f', 0, 64),
		}), FontMono, 12, theme.MarkRed, "left"))
	}
	if in.Records != nil && in.Records.Kind == "distance" && in.Records.DistanceRecord > 0 {
		tx := mapX(in.Records.DistanceRecord)
		s.Add(Line(tx, 30, tx, CanvasHeight-30, theme.Gold, 1.6, []float64{4, 4}))
		s.Add(Text(tx+4, 64, "WR "+strconv.FormatFloat(in.Records.DistanceRecord, 'f', 0, 64)+"m",
			FontMono, 11, theme.Gold, "left"))
	}
	if in.Launch != nil && (in.Launch.Wind != 0 || in.Launch.Crosswind != 0) {
		ox, oy := CanvasWidth-90.0, 70.0
		wx, wz := in.Launch.Wind*10, in.Launch.Crosswind*10
		s.Add(Line(ox, oy, ox+wx, oy+wz, theme.MarkRed, 2.5, nil))
		ang := math.Atan2(wz, wx)
		head := []Point{
			{X: ox + wx, Y: oy + wz},
			{X: ox + wx - 9*math.Cos(ang-0.45), Y: oy + wz - 9*math.Sin(ang-0.45)},
			{X: ox + wx - 9*math.Cos(ang+0.45), Y: oy + wz - 9*math.Sin(ang+0.45)},
		}
		s.Add(Polygon(head, theme.MarkRed, theme.MarkRed, 1, 0))
		s.Add(Text(ox-16, oy+4, i18n.T(lang, "风"), FontMono, 11, theme.Pencil, "left"))
	}

	if !in.Options.HidePreview && in.Actual == nil {
		trajectory(s, limited(in.Preview, math.Inf(1), true), mapPoint, theme.Ink, 1.5, []float64{6, 6})
	}
	if in.Ghost != nil {
		trajectory(s, limited(*in.Ghost, math.Inf(1), true), mapPoint, theme.Pencil, 1.5, []float64{3, 5})
	}
	if in.Actual != nil {
		trajectory(s, limited(*in.Actual, in.Elapsed, true), mapPoint, theme.Ink, 2, nil)
		if in.Actual.Landed {
			s.Add(Circle(mapX(in.Actual.Distance), mapZ(sampleAt(*in.Actual, math.Inf(1)).Z), 5,
				theme.MarkRed, "", 0))
		}
	}
	current := sampleAt(in.Preview, math.Inf(1))
	color := theme.Ink
	if in.Actual != nil {
		current = sampleAt(*in.Actual, in.Elapsed)
		color = theme.MarkRed
	}
	center := mapPoint(Point{X: current.X, Y: current.Z})
	s.Add(Polygon(planeSprite(center, -current.Psi), theme.Ink, theme.Ink, 1, 0))
	s.Add(Circle(center.X, center.Y, 3.5, color, "", 0))
	s.Add(Text(30, 28, i18n.T(lang, "俯视 · 侧风漂移与机头朝向"), FontHand, 13, theme.Ink, "left"))
	s.Add(Text(30, 48, fmt.Sprintf("x %.1fm · z %.1fm · ψ %.0f°", current.X, current.Z, current.Psi*180/math.Pi),
		FontMono, 12, theme.Pencil, "left"))
}
