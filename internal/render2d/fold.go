package render2d

import (
	"fmt"
	"math"
	"regexp"
	"strconv"

	"foldfly/internal/i18n"
	"foldfly/internal/theme"
)

type Sheet struct {
	Width  float64
	Height float64
}

type FoldLayer struct {
	Points []Point
	Back   bool
	Depth  int
}

// FoldFrame is one paper polygon of an animation frame. Frames are produced by
// pure fold logic; render2d only turns them into ordered draw commands.
type FoldFrame struct {
	Points  []Point
	Back    bool
	Depth   int
	Opacity float64
}

type Crease struct {
	A, B       Point
	Kind       string // "valley" or "mountain"
	Sign       float64
	Historical bool
	StepIndex  int
	Precrease  bool
}

// FoldInteractionTarget carries the purely geometric drag contract: where the
// finger starts, where it must land, and which i18n key names the hint.
type FoldInteractionTarget struct {
	Kind        string // "valley" or "mountain"
	GrabPoint   Point  // sheet coordinates
	TargetPoint Point  // sheet coordinates
	HintText    string // i18n key (may end in （第 n/N 侧）)
	Moving      []FoldLayer
}

type FoldInteraction struct {
	Manual     bool
	ShowHint   bool
	DragStatus string // "idle", "snapping" or "wrong-direction"
	Target     *FoldInteractionTarget
}

type FoldStats struct {
	MaxStackLayers int
	NoseLayers     int
	CreaseCount    int
	ValleyCount    int
	MountainCount  int
}

// CPView is the crease-pattern inspection data from the pure fold engine.
type CPView struct {
	InteriorVertices    []Point
	ActiveValleyCount   int
	ActiveMountainCount int
	PrecreaseCount      int
	InteriorVertexCount int
	TotalLengthM        float64
	MirrorSymmetric     bool
}

// FoldBlueprint holds extracted (never hand-tuned) geometry for the completed
// fold's engineering annotation overlay. All coordinates are sheet-space.
type FoldBlueprint struct {
	Span              float64
	Chord             float64
	AspectRatio       float64
	CGY, ACY          float64
	NoseY             float64
	CGDepth           float64
	StaticMargin      float64
	Mass              float64
	WingLoading       float64
	NominalGlideSpeed float64
	KeelDepth         float64
	BodyAxisX         float64
	SideLayers        [][]Point
}

type FoldInput struct {
	Sheet     Sheet
	Layers    []FoldLayer
	Creases   []Crease
	Step      int
	Total     int
	Progress  float64
	ViewMode  string // "folded" (default) or "cp"
	CG, AC    *Point
	BodyAxisX float64

	// Presentation-only animation/interaction inputs. Geometry is always
	// supplied by the fold engine; nothing here feeds the physics model.
	Frames      []FoldFrame
	FromLayers  []FoldLayer // generic morph source when Frames is empty
	Unfold      bool
	Interaction *FoldInteraction
	HintRegions []FoldLayer
	Stats       *FoldStats
	CP          *CPView
	Blueprint   *FoldBlueprint
	Flip        bool
	Lang        i18n.Language
}

// FoldViewport mirrors src/render/fold2d.ts foldViewport: 960x600 canvas
// coordinates, sheet centered horizontally with a 62px top offset.
func FoldViewport(sheet Sheet) (scale, ox, oy float64) {
	if sheet.Width <= 0 || sheet.Height <= 0 {
		return 0, 0, 0
	}
	scale = math.Min(440/sheet.Height, 480/sheet.Width)
	ox = 480 - sheet.Width*scale/2
	oy = 62
	return
}

func sheetToCanvas(p Point, scale, ox, oy float64) Point {
	return Point{X: ox + p.X*scale, Y: oy + p.Y*scale}
}

func canvasPoints(points []Point, scale, ox, oy float64) []Point {
	out := make([]Point, 0, len(points))
	for _, p := range points {
		out = append(out, sheetToCanvas(p, scale, ox, oy))
	}
	return out
}

func clamp01(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// BuildFoldCommands generates the fold preview command stream. It performs
// no folding itself: layers, animation frames and creases come from the pure
// fold engine.
func BuildFoldCommands(in FoldInput) (Stream, error) {
	var s Stream
	if in.Sheet.Width <= 0 || in.Sheet.Height <= 0 {
		return s, fmt.Errorf("invalid sheet size")
	}
	scale, ox, oy := FoldViewport(in.Sheet)
	lang := in.Lang
	if lang == "" {
		lang = i18n.ZH
	}
	s.Add(Clear())
	s.Add(FillRect(0, 0, CanvasWidth, CanvasHeight, theme.Paper))
	// Workbench grid and centerline reference.
	for x := 0.0; x <= CanvasWidth; x += 40 {
		s.Add(Line(x, 0, x, CanvasHeight, theme.GridLine, 0.6, nil))
	}
	for y := 0.0; y <= CanvasHeight; y += 40 {
		s.Add(Line(0, y, CanvasWidth, y, theme.GridLine, 0.6, nil))
	}
	s.Add(Line(CanvasWidth/2, 0, CanvasWidth/2, CanvasHeight, theme.Ink, 0.8, []float64{5, 5}))

	sheetPts := []Point{
		sheetToCanvas(Point{}, scale, ox, oy),
		sheetToCanvas(Point{X: in.Sheet.Width}, scale, ox, oy),
		sheetToCanvas(Point{X: in.Sheet.Width, Y: in.Sheet.Height}, scale, ox, oy),
		sheetToCanvas(Point{Y: in.Sheet.Height}, scale, ox, oy),
	}
	s.Add(Polygon(sheetPts, theme.Paper, theme.Ink, 1.5, 0))
	addSheetRulers(&s, in, scale, ox, oy, lang)

	if in.ViewMode == "cp" {
		addCreasePatternView(&s, in, scale, ox, oy, sheetPts, lang)
	} else {
		faces := drawPaperStack(&s, in, scale, ox, oy)
		addHintRegions(&s, in, scale, ox, oy)
		addClippedGrainAndHistory(&s, in, faces, scale, ox, oy)
		for _, crease := range in.Creases {
			if !crease.Historical {
				addCrease(&s, crease, scale, ox, oy)
			}
		}
		addFoldInteraction(&s, in, scale, ox, oy, lang)
		if in.Flip {
			s.Add(FillRect(28, 42, 162, 26, theme.Paper))
			AddRectOutline(&s, 28, 42, 162, 26, theme.MarkRed, 1.5, nil)
			s.Add(Text(40, 59, i18n.T(lang, "↻ 本步含翻面操作"), FontMono, 12, theme.MarkRed, "left"))
		}
		if in.Step >= in.Total && in.Total > 0 {
			addCompletedFoldBlueprint(&s, in, scale, ox, oy, lang)
		}
	}
	if err := s.Validate(); err != nil {
		return Stream{}, err
	}
	return s, nil
}

// drawPaperStack renders the animated frame stack (or the static layer stack)
// and returns the canvas-space visible faces used for clipped paper grain.
func drawPaperStack(s *Stream, in FoldInput, scale, ox, oy float64) [][]Point {
	frames := animationFrames(in)
	faces := make([][]Point, 0, len(frames))
	for _, f := range frames {
		if len(f.Points) >= 3 {
			faces = append(faces, canvasPoints(f.Points, scale, ox, oy))
		}
	}
	order := make([]int, len(frames))
	for i := range order {
		if in.Unfold {
			order[i] = len(frames) - 1 - i
		} else {
			order[i] = i
		}
	}
	// Soft shadow beneath the whole stack, in canvas space so it is
	// independent of paper size.
	for _, pts := range faces {
		shifted := make([]Point, len(pts))
		for i, p := range pts {
			shifted[i] = Point{X: p.X + 3, Y: p.Y + 4}
		}
		s.Add(Save())
		s.Add(Alpha(0.08))
		s.Add(Polygon(shifted, theme.Ink, "", 0, 0))
		s.Add(Restore())
	}
	for _, idx := range order {
		f := frames[idx]
		if len(f.Points) < 3 {
			continue
		}
		pts := canvasPoints(f.Points, scale, ox, oy)
		fill := theme.Paper
		if f.Back {
			fill = theme.PaperBack
		}
		shade := math.Min(0.24, math.Max(0, float64(f.Depth)*0.08))
		opacity := f.Opacity
		if opacity <= 0 {
			continue
		}
		if opacity < 1 {
			s.Add(Save())
			s.Add(Alpha(opacity))
		}
		s.Add(Polygon(pts, fill, theme.Ink, 1.5, shade))
		if opacity < 1 {
			s.Add(Restore())
		}
	}
	return faces
}

// animationFrames picks precomputed frames first, then a deterministic
// linear morph between FromLayers and Layers, then the static layers.
func animationFrames(in FoldInput) []FoldFrame {
	if len(in.Frames) > 0 {
		return in.Frames
	}
	p := clamp01(in.Progress)
	if len(in.FromLayers) > 0 && p > 0 && p < 1 {
		count := len(in.FromLayers)
		if len(in.Layers) > count {
			count = len(in.Layers)
		}
		out := make([]FoldFrame, 0, count)
		for i := 0; i < count; i++ {
			from, to := FoldLayer{}, FoldLayer{}
			if i < len(in.FromLayers) {
				from = in.FromLayers[i]
			}
			if i < len(in.Layers) {
				to = in.Layers[i]
			}
			n := len(from.Points)
			if len(to.Points) < n {
				n = len(to.Points)
			}
			pts := make([]Point, 0, n)
			for j := 0; j < n; j++ {
				a, b := from.Points[j], to.Points[j]
				pts = append(pts, Point{
					X: a.X + (b.X-a.X)*p,
					Y: a.Y + (b.Y-a.Y)*p,
				})
			}
			out = append(out, FoldFrame{Points: pts, Back: to.Back, Depth: to.Depth, Opacity: 1})
		}
		return out
	}
	out := make([]FoldFrame, 0, len(in.Layers))
	for _, l := range in.Layers {
		out = append(out, FoldFrame{Points: l.Points, Back: l.Back, Depth: l.Depth, Opacity: 1})
	}
	return out
}

// addFiberGrain emits deterministic procedural paper fibers. The bridge uses
// Save/Restore for the alpha wash, so this is safe inside a clip block.
func addFiberGrain(s *Stream, sheet Sheet, scale, ox, oy float64) {
	seed := int64(sheet.Width*10000 + sheet.Height*1000)
	next := func() float64 {
		seed = (seed*1664525 + 1013904223) % 4294967296
		return float64(seed) / 4294967296
	}
	s.Add(Save())
	s.Add(Alpha(0.45))
	for i := 0; i < 42; i++ {
		x, y := next()*sheet.Width, next()*sheet.Height
		dx, dy := (next()-0.5)*18/scale, (next()-0.5)*8/scale
		a := sheetToCanvas(Point{X: x, Y: y}, scale, ox, oy)
		b := sheetToCanvas(Point{X: x + dx, Y: y + dy}, scale, ox, oy)
		s.Add(Line(a.X, a.Y, b.X, b.Y, theme.GridLine, 0.9, nil))
	}
	s.Add(Alpha(1))
	s.Add(Restore())
}

func addClippedGrainAndHistory(s *Stream, in FoldInput, faces [][]Point, scale, ox, oy float64) {
	if in.Progress > 0 {
		return
	}
	for _, face := range faces {
		AddClipped(s, face, func(clipped *Stream) {
			addFiberGrain(clipped, in.Sheet, scale, ox, oy)
			for _, crease := range in.Creases {
				if !crease.Historical || crease.StepIndex >= in.Step {
					continue
				}
				a := sheetToCanvas(crease.A, scale, ox, oy)
				b := sheetToCanvas(crease.B, scale, ox, oy)
				clipped.Add(Line(a.X, a.Y, b.X, b.Y, theme.GridLine, 1.2, []float64{5, 5}))
			}
		})
	}
}

func addHintRegions(s *Stream, in FoldInput, scale, ox, oy float64) {
	it := in.Interaction
	if it == nil || !it.Manual || it.Target == nil || in.Progress != 0 {
		return
	}
	regions := it.Target.Moving
	if len(regions) == 0 {
		regions = in.HintRegions
	}
	color := theme.Sky
	if it.DragStatus == "wrong-direction" {
		color = theme.MarkRed
	} else if it.DragStatus == "snapping" {
		color = theme.Gold
	}
	for _, region := range regions {
		if len(region.Points) < 3 {
			continue
		}
		s.Add(Save())
		s.Add(Alpha(0.24))
		s.Add(Polygon(canvasPoints(region.Points, scale, ox, oy), color, "", 0, 0))
		s.Add(Restore())
	}
}

var sideLabelPattern = regexp.MustCompile(`（第 (\d+)/(\d+) 侧）$`)

func interactionMessage(lang i18n.Language, target FoldInteractionTarget, status string) string {
	if status == "wrong-direction" {
		return i18n.T(lang, "方向偏了，请沿虚线指向拖动至金色目标点（松手可取消重试）")
	}
	if status == "snapping" {
		return i18n.T(lang, "✓ 已进入吸附区，松手即完成本步折叠")
	}
	hint := target.HintText
	if m := sideLabelPattern.FindStringSubmatch(hint); m != nil {
		base := hint[:len(hint)-len(m[0])]
		side := i18n.Translate(lang, "（第 {step}/{total} 侧）", i18n.Vars{"step": m[1], "total": m[2]})
		hint = i18n.Translate(lang, base, i18n.Vars{"subLabel": side})
	} else {
		hint = i18n.T(lang, hint)
	}
	return i18n.Translate(lang, "手动折纸：{hint}", i18n.Vars{"hint": hint})
}

func addFoldInteraction(s *Stream, in FoldInput, scale, ox, oy float64, lang i18n.Language) {
	it := in.Interaction
	if it == nil || !it.Manual || it.Target == nil || in.Step >= in.Total {
		return
	}
	t := it.Target
	grab := sheetToCanvas(t.GrabPoint, scale, ox, oy)
	target := sheetToCanvas(t.TargetPoint, scale, ox, oy)
	accent := theme.Ink
	if t.Kind == "mountain" {
		accent = theme.MarkRed
	}
	wrong, snapping := it.DragStatus == "wrong-direction", it.DragStatus == "snapping"
	guide := accent
	switch {
	case wrong:
		guide = theme.MarkRed
	case snapping:
		guide = theme.Gold
	}
	width := 1.6
	if it.ShowHint {
		width = 2.4
	}
	s.Add(Line(grab.X, grab.Y, target.X, target.Y, guide, width, []float64{6, 5}))

	ringR := 10.0
	if snapping {
		ringR = 13
	}
	ringFill := theme.Paper
	if wrong {
		ringFill = theme.MarkRed
	} else if snapping {
		ringFill = theme.Gold
	}
	s.Add(Save())
	s.Add(Alpha(0.25))
	s.Add(Circle(target.X, target.Y, ringR, ringFill, guide, snappingWidth(snapping, 1.8, 2.4)))
	s.Add(Restore())
	dot := theme.Gold
	if wrong {
		dot = theme.MarkRed
	}
	s.Add(Circle(target.X, target.Y, 3.2, dot, "", 0))

	if in.Progress < 0.98 {
		p := clamp01(in.Progress)
		gx := grab.X + (target.X-grab.X)*p
		gy := grab.Y + (target.Y-grab.Y)*p
		s.Add(Save())
		s.Add(Alpha(0.18))
		handleR := 14.0
		if it.ShowHint {
			handleR = 18
		}
		s.Add(Circle(gx, gy, handleR, theme.Ink, "", 0))
		s.Add(Restore())
		s.Add(Circle(gx, gy, 8, theme.Paper, accentOrRed(wrong, accent), 2.2))
		s.Add(Circle(gx, gy, 3, accentOrRed(wrong, accent), "", 0))
	}

	msg := interactionMessage(lang, *t, it.DragStatus)
	textW := math.Min(680, ApproxTextWidth(msg, 12)+28)
	bx, by := 480-textW/2, 554.0
	s.Add(FillRect(bx, by, textW, 28, theme.Paper))
	AddRectOutline(s, bx, by, textW, 28, accentOrRed(wrong, accent), 1.2, nil)
	s.Add(Text(480, by+18, msg, FontMono, 12, accentOrRed(wrong, theme.Ink), "center"))
}

func snappingWidth(snapping bool, normal, active float64) float64 {
	if snapping {
		return active
	}
	return normal
}

func accentOrRed(wrong bool, color string) string {
	if wrong {
		return theme.MarkRed
	}
	return color
}

func addSheetRulers(s *Stream, in FoldInput, scale, ox, oy float64, lang i18n.Language) {
	pw, ph := in.Sheet.Width*scale, in.Sheet.Height*scale
	widthMm := int(math.Round(in.Sheet.Width * 1000))
	heightMm := int(math.Round(in.Sheet.Height * 1000))
	AddRectOutline(s, ox, oy, pw, ph, theme.GridLine, 1, []float64{4, 4})
	midX := ox + pw/2
	s.Add(Line(midX, oy-10, midX, oy+ph+10, theme.Pencil, 1, nil))
	for mm := 0; mm <= widthMm; mm += 10 {
		x := ox + float64(mm)/1000*scale
		major := mm%50 == 0
		length := 10.0
		if major {
			length = 14
		}
		s.Add(Line(x, oy-6, x, oy-length, theme.Pencil, 1, nil))
		if major && mm <= widthMm-15 {
			s.Add(Text(x, oy-18, strconv.Itoa(mm), FontMono, 11, theme.Pencil, "center"))
		}
	}
	s.Add(Text(ox+pw, oy-18, strconv.Itoa(widthMm)+" mm", FontMono, 11, theme.Pencil, "right"))
	for mm := 0; mm <= heightMm; mm += 10 {
		y := oy + float64(mm)/1000*scale
		major := mm%50 == 0
		length := 10.0
		if major {
			length = 14
		}
		s.Add(Line(ox-6, y, ox-length, y, theme.Pencil, 1, nil))
		if major && mm > 0 && mm <= heightMm-15 {
			s.Add(Text(ox-18, y+4, strconv.Itoa(mm), FontMono, 11, theme.Pencil, "right"))
		}
	}
	s.Add(Text(ox-18, oy+ph+4, strconv.Itoa(heightMm)+" mm", FontMono, 11, theme.Pencil, "right"))
	if in.Stats != nil {
		st := in.Stats
		s.Add(Text(28, 28, i18n.Translate(lang, "叠层峰值 {maxStack} 层 · 机头 {nose} 层 · 折痕 {creases} 道 (谷 {valley} / 山 {mountain})", i18n.Vars{
			"maxStack": strconv.Itoa(st.MaxStackLayers), "nose": strconv.Itoa(st.NoseLayers),
			"creases": strconv.Itoa(st.CreaseCount), "valley": strconv.Itoa(st.ValleyCount),
			"mountain": strconv.Itoa(st.MountainCount),
		}), FontMono, 11, theme.Pencil, "left"))
	}
	s.Add(Text(932, 28, i18n.Translate(lang, "展开尺寸 {width} × {height} mm", i18n.Vars{
		"width": strconv.Itoa(widthMm), "height": strconv.Itoa(heightMm),
	}), FontMono, 11, theme.Pencil, "right"))
}

func addCreasePatternView(s *Stream, in FoldInput, scale, ox, oy float64, sheetPts []Point, lang i18n.Language) {
	AddClipped(s, sheetPts, func(clipped *Stream) {
		addFiberGrain(clipped, in.Sheet, scale, ox, oy)
	})
	cp := in.CP
	if cp == nil {
		cp = &CPView{}
	}
	for _, crease := range in.Creases {
		a := sheetToCanvas(crease.A, scale, ox, oy)
		b := sheetToCanvas(crease.B, scale, ox, oy)
		color, dash, width := theme.Ink, []float64{7, 5}, 1.8
		if crease.Precrease {
			color, dash, width = theme.GridLine, []float64{4, 4}, 1.4
		} else if crease.Kind == "mountain" {
			color, dash = theme.MarkRed, []float64{9, 4, 2, 4}
		}
		s.Add(Line(a.X, a.Y, b.X, b.Y, color, width, dash))
		node := theme.Ink
		if crease.Kind == "mountain" {
			node = theme.MarkRed
		}
		s.Add(Circle(a.X, a.Y, 2.6, node, "", 0))
		s.Add(Circle(b.X, b.Y, 2.6, node, "", 0))
	}
	for _, v := range cp.InteriorVertices {
		p := sheetToCanvas(v, scale, ox, oy)
		s.Add(Circle(p.X, p.Y, 3.6, theme.Paper, theme.Gold, 1.6))
	}
	for i, crease := range in.Creases {
		a := sheetToCanvas(crease.A, scale, ox, oy)
		b := sheetToCanvas(crease.B, scale, ox, oy)
		t := 0.35 + float64(i%3-1)*0.14
		mx, my := a.X+(b.X-a.X)*t, a.Y+(b.Y-a.Y)*t
		color := theme.Ink
		if crease.Kind == "mountain" {
			color = theme.MarkRed
		}
		s.Add(Circle(mx, my, 9, theme.Paper, color, 1))
		s.Add(Text(mx, my+3.5, strconv.Itoa(crease.StepIndex+1), FontMono, 11, color, "center"))
	}
	valley, mountain, pre := cp.ActiveValleyCount, cp.ActiveMountainCount, cp.PrecreaseCount
	vertices := cp.InteriorVertexCount
	length := strconv.FormatFloat(cp.TotalLengthM*100, 'f', 0, 64)
	symmetry := i18n.T(lang, "左右镜像对称")
	if !cp.MirrorSymmetric {
		symmetry = i18n.T(lang, "非对称")
	}
	s.Add(Text(28, 578, i18n.Translate(lang, "折痕图 (CP) · 永久谷折 V={valley} / 山折 M={mountain} / 预折 P={precrease} · 内交点 {vertices} 个 · 总长 {length} cm · {symmetry}", i18n.Vars{
		"valley": strconv.Itoa(valley), "mountain": strconv.Itoa(mountain), "precrease": strconv.Itoa(pre),
		"vertices": strconv.Itoa(vertices), "length": length, "symmetry": symmetry,
	}), FontMono, 11, theme.Pencil, "left"))
}

func addCompletedFoldBlueprint(s *Stream, in FoldInput, scale, ox, oy float64, lang i18n.Language) {
	bp := in.Blueprint
	if bp == nil {
		// Legacy minimal markers for callers without extracted metrics.
		cx := in.BodyAxisX
		if cx == 0 {
			cx = in.Sheet.Width / 2
		}
		if in.CG != nil {
			p := sheetToCanvas(Point{X: cx, Y: in.CG.Y}, scale, ox, oy)
			s.Add(Circle(p.X, p.Y, 5, theme.MarkRed, "", 0))
		}
		if in.AC != nil {
			p := sheetToCanvas(Point{X: cx, Y: in.AC.Y}, scale, ox, oy)
			s.Add(Circle(p.X, p.Y, 5, "", theme.Ink, 2))
		}
		return
	}
	cx := bp.BodyAxisX
	if cx == 0 {
		cx = in.BodyAxisX
	}
	if cx == 0 {
		cx = in.Sheet.Width / 2
	}
	mapY := func(v float64) float64 { return sheetToCanvas(Point{X: cx, Y: v}, scale, ox, oy).Y }
	axisX := sheetToCanvas(Point{X: cx}, scale, ox, oy).X
	cgY, acY := mapY(bp.CGY), mapY(bp.ACY)
	tailY := mapY(bp.NoseY + bp.Chord)

	s.Add(Line(axisX, mapY(bp.NoseY)-12, axisX, tailY+12, theme.Ink, 1.2, []float64{6, 4}))
	s.Add(Circle(axisX, cgY, 6, theme.MarkRed, theme.Paper, 1.5))
	s.Add(Text(axisX+12, cgY-3, i18n.Translate(lang, "⊕ CG 重心 ({offset} cm)", i18n.Vars{
		"offset": strconv.FormatFloat((bp.CGY-bp.NoseY)*100, 'f', 1, 64),
	}), FontMono, 12, theme.MarkRed, "left"))
	s.Add(Circle(axisX, acY, 5.5, theme.Paper, theme.Ink, 2))
	s.Add(Text(axisX+12, acY+13, i18n.Translate(lang, "◎ AC 焦点 (SM {margin}%)", i18n.Vars{
		"margin": strconv.FormatFloat(bp.StaticMargin*100, 'f', 1, 64),
	}), FontMono, 12, theme.Ink, "left"))

	halfSpan := bp.Span / 2 * scale
	dimY := math.Min(578, tailY+26)
	s.Add(Line(axisX-halfSpan, dimY-5, axisX-halfSpan, dimY+5, theme.Ink, 1.2, nil))
	s.Add(Line(axisX+halfSpan, dimY-5, axisX+halfSpan, dimY+5, theme.Ink, 1.2, nil))
	s.Add(Line(axisX-halfSpan, dimY, axisX+halfSpan, dimY, theme.Ink, 1.2, nil))
	s.Add(Text(axisX, dimY+15, i18n.Translate(lang, "翼展 b = {span} cm · AR {aspectRatio}", i18n.Vars{
		"span":        strconv.FormatFloat(bp.Span*100, 'f', 1, 64),
		"aspectRatio": strconv.FormatFloat(bp.AspectRatio, 'f', 2, 64),
	}), FontMono, 12, theme.Ink, "center"))

	if len(bp.SideLayers) > 0 {
		boxX, boxY, boxW, boxH := 684.0, 416.0, 252.0, 160.0
		s.Add(FillRect(boxX, boxY, boxW, boxH, theme.Paper))
		AddRectOutline(s, boxX, boxY, boxW, boxH, theme.Ink, 1.2, nil)
		s.Add(Text(boxX+10, boxY+18, i18n.T(lang, "侧视龙骨剖面 (机头 ← → 机尾)"), FontMono, 11, theme.Pencil, "left"))
		maxKeel := math.Max(0.02, bp.KeelDepth)
		for _, poly := range bp.SideLayers {
			maxKeel = math.Max(maxKeel, maxXOfPoints(poly))
		}
		sideScale := math.Min((boxW-36)/math.Max(0.08, bp.Chord), (boxH-64)/maxKeel)
		sideOx, sideOy := boxX+18, boxY+40
		for i, poly := range bp.SideLayers {
			if len(poly) < 3 {
				continue
			}
			pts := make([]Point, 0, len(poly))
			for _, p := range poly {
				pts = append(pts, Point{X: sideOx + (p.Y-bp.NoseY)*sideScale, Y: sideOy + p.X*sideScale})
			}
			fill := theme.Paper
			if i%2 == 1 {
				fill = theme.PaperBack
			}
			s.Add(Polygon(pts, fill, theme.Ink, 1, 0))
		}
		sideCgX := sideOx + (bp.CGY-bp.NoseY)*sideScale
		sideCgY := sideOy + bp.CGDepth*sideScale
		s.Add(Circle(sideCgX, sideCgY, 3.5, theme.MarkRed, "", 0))
		s.Add(Text(boxX+10, boxY+boxH-10, i18n.Translate(lang, "龙骨高 {height} cm · 层数 {layers}", i18n.Vars{
			"height": strconv.FormatFloat(maxKeel*100, 'f', 1, 64),
			"layers": strconv.Itoa(len(bp.SideLayers)),
		}), FontMono, 11, theme.Pencil, "left"))
	}

	boxX, boxY, boxW, boxH := 24.0, 416.0, 244.0, 160.0
	s.Add(FillRect(boxX, boxY, boxW, boxH, theme.Paper))
	AddRectOutline(s, boxX, boxY, boxW, boxH, theme.Ink, 1.2, nil)
	s.Add(Text(boxX+10, boxY+18, i18n.T(lang, "正视剖面与气动快览"), FontMono, 11, theme.Pencil, "left"))
	crossX, topY := boxX+boxW/2, boxY+50
	crossScale := math.Min((boxW-48)/math.Max(0.08, bp.Span), 52/math.Max(0.02, bp.KeelDepth))
	halfW := bp.Span / 2 * crossScale
	keelH := math.Max(8, bp.KeelDepth*crossScale)
	s.Add(Line(crossX-halfW, topY-4, crossX, topY, theme.Ink, 2.2, nil))
	s.Add(Line(crossX, topY, crossX+halfW, topY-4, theme.Ink, 2.2, nil))
	s.Add(Line(crossX, topY, crossX, topY+keelH, theme.Ink, 2.2, nil))
	s.Add(Text(boxX+10, boxY+124, i18n.Translate(lang, "质量 {mass} g · 翼载 {loading} N/m²", i18n.Vars{
		"mass":    strconv.FormatFloat(bp.Mass*1000, 'f', 2, 64),
		"loading": strconv.FormatFloat(bp.WingLoading, 'f', 2, 64),
	}), FontMono, 11, theme.Ink, "left"))
	s.Add(Text(boxX+10, boxY+144, i18n.Translate(lang, "基准滑翔速 ~{speed} m/s", i18n.Vars{
		"speed": strconv.FormatFloat(bp.NominalGlideSpeed, 'f', 1, 64),
	}), FontMono, 11, theme.Ink, "left"))
}

func maxXOfPoints(points []Point) float64 {
	max := 0.0
	for _, p := range points {
		max = math.Max(max, p.X)
	}
	return max
}

// addCrease draws the international fold notation: valley is a dashed ink
// line with a hollow arrow; mountain is a dash-dot red line with a solid arrow.
func addCrease(s *Stream, crease Crease, scale, ox, oy float64) {
	a := sheetToCanvas(crease.A, scale, ox, oy)
	b := sheetToCanvas(crease.B, scale, ox, oy)
	dx, dy := b.X-a.X, b.Y-a.Y
	length := math.Hypot(dx, dy)
	if length == 0 {
		return
	}
	color, dash := theme.Ink, []float64{8, 6}
	if crease.Kind == "mountain" {
		color, dash = theme.MarkRed, []float64{10, 4, 2, 4}
	}
	s.Add(Line(a.X, a.Y, b.X, b.Y, color, 2, dash))
	sign := crease.Sign
	if sign == 0 {
		sign = 1
	}
	nx, ny := -dy/length*sign, dx/length*sign
	mx, my := (a.X+b.X)/2, (a.Y+b.Y)/2
	from := Point{X: mx + nx*35, Y: my + ny*35}
	to := Point{X: mx - nx*18, Y: my - ny*18}
	left := Point{X: to.X + nx*12 - dx/length*7, Y: to.Y + ny*12 - dy/length*7}
	right := Point{X: to.X + nx*12 + dx/length*7, Y: to.Y + ny*12 + dy/length*7}
	s.Add(Line(from.X, from.Y, to.X, to.Y, color, 2, nil))
	if crease.Kind == "mountain" {
		s.Add(Polygon([]Point{to, left, right}, color, color, 1, 0))
	} else {
		s.Add(Polygon([]Point{to, left, right}, theme.Paper, color, 1, 0))
	}
}
