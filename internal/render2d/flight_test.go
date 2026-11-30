package render2d

import (
	"bytes"
	"testing"

	"foldfly/internal/i18n"
	"foldfly/internal/theme"
)

func flightFixture(topView bool) FlightInput {
	return FlightInput{
		Preview: FlightPath{Samples: []FlightSample{
			{T: 0, X: 0, Y: 1.5, Z: 0},
			{T: 1, X: 7, Y: 4, Z: 0.5, Pitch: 0.1},
			{T: 2, X: 15, Y: 3, Z: 1, Psi: 0.2},
		}},
		Ghost: &FlightPath{Samples: []FlightSample{{T: 0, X: 0, Y: 1.5}, {T: 2, X: 12, Y: 2}}},
		Actual: &FlightPath{
			Samples: []FlightSample{{T: 0, X: 0, Y: 1.5}, {T: 1, X: 6, Y: 3}, {T: 2, X: 14, Y: 1, Z: 0.8}},
			Landed:  true, Distance: 14,
		},
		Elapsed: 1.5,
		Launch:  &Launch{Speed: 8, Wind: 2, Crosswind: 1, Angle: 20},
		Options: FlightOptions{
			TopView: topView, HidePreview: false, Paused: !topView,
			AccuracyTarget: 12, HasTarget: true,
		},
		Marks: []MarkLine{{Value: 15, Label: "Suzanne", Color: theme.Pencil}},
		Lang:  i18n.ZH,
	}
}

func TestFlightCommandsDeterministic(t *testing.T) {
	for _, top := range []bool{false, true} {
		a, err := BuildFlightCommands(flightFixture(top))
		if err != nil {
			t.Fatal(err)
		}
		b, err := BuildFlightCommands(flightFixture(top))
		if err != nil {
			t.Fatal(err)
		}
		ja, _ := a.JSON()
		jb, _ := b.JSON()
		if !bytes.Equal(ja, jb) {
			t.Fatalf("topView=%v: non-deterministic commands", top)
		}
		if a.Len() < 10 {
			t.Fatalf("topView=%v: too few commands %d", top, a.Len())
		}
	}
}

func TestFlightTargetLineAndPalette(t *testing.T) {
	side, err := BuildFlightCommands(flightFixture(false))
	if err != nil {
		t.Fatal(err)
	}
	var target, pause bool
	for _, c := range side.Commands() {
		for _, color := range []string{c.Color, c.Color2, c.Fill} {
			if color != "" && !isToken(color) {
				t.Fatalf("forbidden color %q", color)
			}
		}
		if c.Op == OpLine && c.Color == theme.MarkRed && len(c.Dash) == 4 {
			target = true
		}
		if c.Op == OpText && c.Text == "❚❚ 已暂停" {
			pause = true
		}
	}
	if !target || !pause {
		t.Fatalf("target=%v pause=%v", target, pause)
	}

	top, err := BuildFlightCommands(flightFixture(true))
	if err != nil {
		t.Fatal(err)
	}
	foundPaper := false
	for _, c := range top.Commands() {
		if c.Op == OpFillRect && c.Color == theme.Paper {
			foundPaper = true
		}
	}
	if !foundPaper {
		t.Fatal("top view must render on paper background")
	}
}

func TestFlightElapsedLimitsTrajectory(t *testing.T) {
	in := flightFixture(false)
	in.Elapsed = 0.5
	s, err := BuildFlightCommands(in)
	if err != nil {
		t.Fatal(err)
	}
	// Only the preview (three samples) can produce a polyline at t=0.5;
	// actual and ghost have a single sample within the elapsed window.
	for _, c := range s.Commands() {
		if c.Op == OpPolyline && len(c.Points) != 3 {
			t.Fatalf("elapsed filter leaked %d points into a trajectory", len(c.Points))
		}
	}
	var sprite bool
	for _, c := range s.Commands() {
		if c.Op == OpPolygon && c.Color == theme.Ink && len(c.Points) == 4 {
			sprite = true
		}
	}
	if !sprite {
		t.Fatal("missing plane sprite")
	}
}

func TestFlightThrowPromptAndChargeSlingshot(t *testing.T) {
	in := flightFixture(false)
	in.Actual = nil
	in.Launch = &Launch{}
	s, err := BuildFlightCommands(in)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(mustJSON(t, s), []byte("↖ 向后下方拖动蓄力，松手投掷")) {
		t.Fatal("missing throw prompt")
	}

	in.Charge = &ChargeState{
		Anchor:      Point{X: 60, Y: 430},
		Pointer:     Point{X: 40, Y: 460},
		PullVector:  Point{X: -20, Y: 30},
		Ready:       true,
		ChargeRatio: 0.75,
		Angle:       18,
		Speed:       9,
	}
	charged, err := BuildFlightCommands(in)
	if err != nil {
		t.Fatal(err)
	}
	data := mustJSON(t, charged)
	for _, want := range [][]byte{[]byte("蓄力 75%"), []byte("初速 9.0 m/s")} {
		if !bytes.Contains(data, want) {
			t.Fatalf("charge readout missing %q", want)
		}
	}
	if bytes.Contains(data, []byte("↖ 向后下方拖动蓄力")) {
		t.Fatal("throw prompt should be replaced while charging")
	}
	var gauge bool
	for _, c := range charged.Commands() {
		if c.Op == OpLine && c.Color == theme.Gold && c.Width == 3 {
			gauge = true
		}
	}
	if !gauge {
		t.Fatal("power gauge arc missing")
	}
}

func TestFlightTelemetryForcesGrassAndWind(t *testing.T) {
	in := flightFixture(false)
	in.Launch.Wind = 2
	in.Telemetry = &Telemetry{
		AirSpeed: 8, AlphaDeg: 5, PitchDeg: 3, Reynolds: 120,
		LiftToDrag: 6, LoadFactor: 1.2, VortexLiftSharePct: 20,
		CD: 0.02, CL: 0.5, Lift: 0.2, Drag: 0.03, Weight: 0.05, Speed: 8,
		LiftDir: Point{X: 0, Y: 1}, DragDir: Point{X: -1, Y: 0}, VelocityDir: Point{X: 1, Y: 0},
	}
	s, err := BuildFlightCommands(in)
	if err != nil {
		t.Fatal(err)
	}
	data := mustJSON(t, s)
	for _, want := range [][]byte{
		[]byte("空速 8.0 m/s"), []byte("L/D 6.0"), []byte("顺风 +2"),
		[]byte(`"text":"mg"`), []byte(`"text":"D"`), []byte(`"text":"L"`), []byte(`"text":"v"`),
	} {
		if !bytes.Contains(data, want) {
			t.Fatalf("flight stream missing %q", want)
		}
	}
	var alpha, grass bool
	for _, c := range s.Commands() {
		if c.Op == OpAlpha && c.Alpha == 0.24 {
			alpha = true
		}
		if alpha && c.Op == OpLine && c.Color == theme.Ink && c.Width == 1 {
			grass = true
		}
	}
	if !grass {
		t.Fatal("deterministic grass blades missing")
	}
	for _, c := range s.Commands() {
		for _, color := range []string{c.Color, c.Color2, c.Fill} {
			if color != "" && !isToken(color) {
				t.Fatalf("forbidden telemetry color %q", color)
			}
		}
	}
}

func TestFlightRecordsApogeeLandingAndGlide(t *testing.T) {
	in := flightFixture(false)
	in.Preview.Samples = append(in.Preview.Samples, FlightSample{T: 3, X: 100, Y: 1})
	in.Records = &RecordOverlay{Kind: "distance", DistanceMilestone: 69.14, DistanceRecord: 88}
	in.Glide = &GlideCallout{X: 8, Y: 3, LD: 7}
	s, err := BuildFlightCommands(in)
	if err != nil {
		t.Fatal(err)
	}
	data := mustJSON(t, s)
	for _, want := range [][]byte{
		[]byte("69.14 m 里程碑"), []byte("WR 88m"), []byte("最高 3.0 m"),
		[]byte("滑翔切入 L/D 7.0"), []byte("14.0 m"),
	} {
		if !bytes.Contains(data, want) {
			t.Fatalf("flight annotation missing %q", want)
		}
	}
	var pin bool
	for _, c := range s.Commands() {
		if c.Op == OpPolygon && c.Color == theme.MarkRed && len(c.Points) == 3 {
			pin = true
		}
	}
	if !pin {
		t.Fatal("landing pin flag missing")
	}
	in.Records.Kind = "duration"
	in.Records.DurationMilestone, in.Records.DurationRecord = 27.9, 29.2
	duration, err := BuildFlightCommands(in)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(mustJSON(t, duration), []byte("滞空赛")) {
		t.Fatal("duration record banner missing")
	}
}

func TestFlightPolarAndEnergyInset(t *testing.T) {
	in := flightFixture(false)
	in.Telemetry = &Telemetry{T: 1, CD: 0.03, CL: 0.7}
	in.Polar = &PolarCurve{
		Curve: []PolarPoint{{AlphaDeg: -2, CD: 0.02, CL: 0.1}, {AlphaDeg: 4, CD: 0.03, CL: 0.7},
			{AlphaDeg: 12, CD: 0.06, CL: 0.8}, {AlphaDeg: 20, CD: 0.12, CL: 0.6}},
		BestGlide: PolarPoint{AlphaDeg: 4, CD: 0.03, CL: 0.7}, MinSink: PolarPoint{AlphaDeg: 8, CD: 0.04, CL: 0.75},
		BestGlideLD: 23.3, BestGlideSpeed: 7.5, MinSinkRate: 0.3, CLMax: 0.9, ShortPeriod: 1.2, Phugoid: 12,
	}
	in.Energy = &EnergyProfile{
		Points: []EnergyPoint{{T: 0, X: 0, Y: 1.5, SpecificEnergy: 20}, {T: 1, X: 8, Y: 4, SpecificEnergy: 30},
			{T: 2, X: 14, Y: 1, SpecificEnergy: 12}},
		InitialSpecificEnergy: 30, PotentialConversionPct: 42, ClimbDragLossPct: 8,
	}
	s, err := BuildFlightCommands(in)
	if err != nil {
		t.Fatal(err)
	}
	data := mustJSON(t, s)
	for _, want := range [][]byte{
		[]byte("升阻极曲线 CL(CD)"), []byte("比机械能 Es(x)"),
		[]byte("(L/D)max 23.3"), []byte("势能转化 42%"),
	} {
		if !bytes.Contains(data, want) {
			t.Fatalf("inset missing %q", want)
		}
	}
	var skyArea bool
	for _, c := range s.Commands() {
		if c.Op == OpPolygon && c.Fill == theme.Sky && len(c.Points) >= 3 {
			skyArea = true
		}
	}
	if !skyArea {
		t.Fatal("energy potential area missing")
	}
}

func TestFlightCelebrationAndLaunchAnchor(t *testing.T) {
	in := flightFixture(false)
	plain, err := BuildFlightCommands(in)
	if err != nil {
		t.Fatal(err)
	}
	in.Celebrate = true
	party, err := BuildFlightCommands(in)
	if err != nil {
		t.Fatal(err)
	}
	if party.Len() <= plain.Len() {
		t.Fatal("celebration did not add commands")
	}
	again, err := BuildFlightCommands(in)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(mustJSON(t, party), mustJSON(t, again)) {
		t.Fatal("confetti celebration is not deterministic")
	}
	anchor := FlightLaunchAnchor(in)
	if anchor.X != 60 || anchor.Y <= 0 || anchor.Y >= HorizonY {
		t.Fatalf("launch anchor = %+v", anchor)
	}
}
