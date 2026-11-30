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

type FlightInput struct {
	Preview FlightPath
	Actual  *FlightPath
	Ghost   *FlightPath
	Elapsed float64
	Launch  *Launch
	Options FlightOptions
	Marks   []MarkLine
	Lang    i18n.Language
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
	if err := s.Validate(); err != nil {
		return Stream{}, err
	}
	return s, nil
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
	// Monochrome clouds.
	for _, cloud := range []Point{{X: 180, Y: 95}, {X: 520, Y: 72}, {X: 810, Y: 110}} {
		s.Add(Circle(cloud.X, cloud.Y, 24, theme.Paper, "", 0))
	}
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
	// Ground block and horizon.
	s.Add(FillRect(0, HorizonY, CanvasWidth, GroundHeight, theme.Grass))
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
		s.Add(Line(tx, HorizonY, tx, HorizonY+map[bool]float64{true: 10, false: 5}[major], theme.Ink, 1, nil))
	}
	for i := 0; i <= 4; i++ {
		label := strconv.FormatFloat(minX+(maxX-minX)*float64(i)/4, 'f', 0, 64) + " m"
		s.Add(Text(60+840*float64(i)/4, 558, label, FontMono, 16, theme.Ink, "left"))
	}
	addMarks(s, in, lang, mapX, HorizonY)
	if in.Options.HasTarget {
		tx := mapX(in.Options.AccuracyTarget)
		s.Add(Line(tx, 90, tx, HorizonY, theme.MarkRed, 2, []float64{12, 6, 2, 6}))
		s.Add(Text(tx+5, 104, i18n.Translate(lang, "靶线 {target}m", i18n.Vars{
			"target": strconv.FormatFloat(in.Options.AccuracyTarget, 'f', 0, 64),
		}), FontMono, 12, theme.MarkRed, "left"))
	}

	if !in.Options.HidePreview {
		trajectory(s, limited(in.Preview, math.Inf(1), false), mapPoint, theme.Ink, 2.5, []float64{8, 8})
	}
	if in.Ghost != nil && !in.Options.HidePreview {
		trajectory(s, limited(*in.Ghost, in.Elapsed, false), mapPoint, theme.Pencil, 2.5, []float64{8, 8})
	}
	if in.Actual != nil {
		trajectory(s, limited(*in.Actual, in.Elapsed, false), mapPoint, theme.Ink, 2.5, nil)
		pos := sampleAt(*in.Actual, in.Elapsed)
		center := mapPoint(Point{X: pos.X, Y: pos.Y})
		s.Add(Polygon(planeSprite(center, -pos.Pitch), theme.Ink, theme.Ink, 1, 0))
		if in.Actual.Landed {
			s.Add(Circle(mapX(in.Actual.Distance), HorizonY, 5, theme.MarkRed, "", 0))
		}
	}
	if in.Options.Paused && in.Actual != nil {
		s.Add(FillRect(422, 16, 116, 30, theme.Paper))
		s.Add(Line(422, 16, 538, 16, theme.Ink, 1.4, nil))
		s.Add(Text(480, 35, i18n.T(lang, "❚❚ 已暂停"), FontMono, 12, theme.Ink, "center"))
	}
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
		s.Add(Text(tx+4, 44, i18n.Translate(lang, "靶线 {target}m", i18n.Vars{
			"target": strconv.FormatFloat(in.Options.AccuracyTarget, 'f', 0, 64),
		}), FontMono, 12, theme.MarkRed, "left"))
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
	s.Add(Text(30, 48, fmt.Sprintf("x %.1fm · z %.1fm · ψ %.0f°", current.X, current.Z, current.Psi*180/math.Pi), FontMono, 12, theme.Pencil, "left"))
}
