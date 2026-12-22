//go:build js && wasm

package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"syscall/js"

	"foldfly/internal/aero"
	flightpkg "foldfly/internal/flight"
	"foldfly/internal/fold"
	"foldfly/internal/game"
	"foldfly/internal/game/competition"
	"foldfly/internal/game/customplane"
	"foldfly/internal/game/draft"
	"foldfly/internal/game/share"
	"foldfly/internal/model"
	"foldfly/internal/paper"
	"foldfly/internal/paperdata"
	"foldfly/internal/render2d"
	"foldfly/internal/theme"
)

func (c *controller) paperWidthMeters() float64 {
	p, ok := paperdata.PaperByID(c.paper)
	if !ok {
		return 0.21
	}
	return p.Width
}

func (c *controller) sheet() fold.Sheet {
	// Match and career challenges fix the sheet (TS activeSheet parity);
	// free flight uses the selection. See activePaperID.
	p, ok := paperdata.PaperByID(c.activePaperID())
	if !ok {
		p = paperdata.Papers[0]
	}
	return fold.Sheet{Width: p.Width, Height: p.Height}
}

func designSteps(d share.Design) []fold.FoldStep {
	out := make([]fold.FoldStep, 0, len(d.Creases))
	for i, crease := range d.Creases {
		sign := 1
		layer := "all"
		if crease.Kind == "mountain" {
			sign = -1
		}
		if crease.Layer == "top" {
			layer = "top"
		}
		step := fold.FoldStep{FoldOperation: fold.FoldOperation{
			FoldBoundary: fold.FoldBoundary{
				A:    fold.FoldPoint{Tuple: []float64{crease.A[0], crease.A[1]}},
				B:    fold.FoldPoint{Tuple: []float64{crease.B[0], crease.B[1]}},
				Sign: sign,
			},
			Kind:  crease.Kind,
			Layer: layer,
		}}
		if crease.Open {
			openTo := i - 1
			if openTo < 0 {
				openTo = 0
			}
			step.OpenToStep = &openTo
		}
		out = append(out, step)
	}
	return out
}

func (c *controller) currentFoldState() (fold.FoldState, error) {
	// TS usesWorkshopFolds parity (main.ts:1349): official matches and
	// career challenges always fly the full preset program. In free flight
	// the committed crease offsets enter the true geometry through
	// AdjustProgram: a loaded hangar custom flies its own stored
	// adjustments, a preset program flies decoded share-link adjustments.
	// Design test-flights bypass this (TS: adjustments never apply to
	// designProgram).
	program, err := c.foldProgram()
	if err != nil {
		return fold.FoldState{}, err
	}
	// TS usesWorkshopFolds parity (main.ts:1349): official matches and career
	// challenges always fly the full preset program. A #flight= link likewise
	// replays the full linked program (TS main.ts:492: step = steps.length),
	// not the fresh workbench cursor. In free flight the committed cursor
	// offsets enter the true geometry through AdjustProgram.
	if c.comp != nil || c.activeChallenge != "" || c.flightDesign || c.shared {
		return fold.Replay(c.sheet(), len(program), program)
	}
	return fold.StateAtCursor(c.sheet(), program, c.foldCursor(len(program)))
}

// versionAdjustments converts a hangar version's stored crease offsets.
// Entries that no longer normalize are dropped by AdjustProgram itself.
func versionAdjustments(v customplane.Version) fold.Adjustments {
	out := make(fold.Adjustments, len(v.Adjustments))
	for key, adj := range v.Adjustments {
		out[key] = fold.CreaseOffset{AX: adj.AX, AY: adj.AY, BX: adj.BX, BY: adj.BY}
	}
	return out
}

func (c *controller) previewFold(raw string) {
	// TS fold-preview parity (main.ts:899-912): the slider scrubs the
	// current step's animation progress, not the timeline. Scrubbing never
	// touches the committed cursor; a full render would drop the slider
	// focus, so only the canvas and the readout update.
	percent, err := strconv.ParseFloat(raw, 64)
	if err != nil || c.stage != "fold" {
		return
	}
	if percent < 0 {
		percent = 0
	}
	if percent > 100 {
		percent = 100
	}
	c.foldProgress = percent / 100
	c.setText("#fold-preview-value", fmt.Sprintf("%.0f%%", percent))
	c.setAttr("#fold-preview", "aria-valuetext", fmt.Sprintf("%.0f%%", percent))
	c.syncFoldCanvasClass()
	c.draw()
}

func (c *controller) gotoFold() {
	// Fresh entry (TS #start/#continue-fold parity): the stored draft never
	// leaks into a new fold; only #resume-fold restores it.
	c.enterFold(nil)
}

// resumeFold restores the last comparable draft (TS #resume-fold parity).
// Anything else — including a foreign-generation draft — starts fresh.
func (c *controller) resumeFold() {
	var restored *draft.WorkshopDraft
	if _, d, info, ok := draft.LoadFrom(c.jsStorage()); ok && info != nil && !info.Invalid && info.Archive.Comparable {
		restored = &d
	}
	c.enterFold(restored)
}

func (c *controller) enterFold(d *draft.WorkshopDraft) {
	// TS enterFolding parity (main.ts:375-414): a comparable saved draft
	// restores paper/grade/gsm/plane/launch/history/mode, otherwise the
	// stage starts fresh on the current selection. Sheet × program
	// compatibility is validated before folding, not after. Freestyle
	// customs gate at designFly time instead, so only the preset entry is
	// checked here. Entering the stage resets trim (TS 406) and clears any
	// finished flight session.
	paperID, gsm, grade, plane := c.paper, c.gsm, c.grade, c.plane
	history := draft.CreateHistory()
	// A fresh entry keeps the current mode, launch and challenge (TS only
	// assigns those inside `if (draft)`); customs never restore drafts.
	manual, challenge := c.manualMode, c.freeChallenge
	angle, speed := c.angle, c.speed
	if d != nil && c.custom == nil {
		paperID, gsm, grade, plane = d.Paper, int(d.Gsm), d.Grade, d.Plane
		history, manual, challenge = d.History, d.ManualMode, d.Challenge
		angle, speed = d.Angle, d.Speed
	}
	if c.custom == nil {
		programs, err := fold.AllPlaneSteps()
		if err != nil || len(programs[plane]) == 0 {
			c.notice = c.text("未知的参赛机型", "Unknown plane")
			c.setStage("paper")
			c.render()
			return
		}
		inst, err := paper.MakeInstance(paper.PaperSizeID(paperID), paper.GradeID(grade), float64(gsm))
		if err != nil {
			c.notice = err.Error()
			c.setStage("paper")
			c.render()
			return
		}
		if ok, reason := paper.CheckFoldCompatibility(inst, programs[plane]); !ok {
			c.notice = reason
			c.setStage("paper")
			c.render()
			return
		}
	}
	c.paper, c.gsm, c.grade, c.plane = paperID, gsm, grade, plane
	c.angle, c.speed = angle, speed
	c.foldHistory = history
	c.manualMode, c.freeChallenge = manual, challenge
	c.foldProgress, c.dragStatus = 0, fold.DragIdle
	c.foldHint, c.foldAnimating, c.autoFold = false, false, false
	c.clearAutoTimer()
	// A fresh fold is a fresh session (TS enterFolding 402-404 parity): the
	// opened link's score and quality stop shadowing the new program.
	c.sharedFoldQuality = nil
	c.trim = paper.TrimConfig{}
	c.shared = false
	c.abandonFlight()
	c.saveWorkshopProgress()
	st, err := c.currentFoldState()
	if err == nil {
		c.state = st
	}
	c.setStage("fold")
	c.render()
}

func (c *controller) layersOf(st fold.FoldState) []render2d.FoldLayer {
	layers := []render2d.FoldLayer{}
	for _, p := range st.Layers {
		pts := make([]render2d.Point, 0, len(p))
		for _, v := range p {
			pts = append(pts, render2d.Point{X: v.X, Y: v.Y})
		}
		layers = append(layers, render2d.FoldLayer{Points: pts})
	}
	return layers
}

func (c *controller) draw() {
	stream := render2d.Stream{}
	switch c.stage {
	case "design":
		sheet := c.sheet()
		creases := make([]render2d.Crease, 0, len(c.design.Creases))
		for _, cr := range c.design.Creases {
			creases = append(creases, render2d.Crease{
				A:    render2d.Point{X: cr.A[0] * sheet.Width, Y: cr.A[1] * sheet.Height},
				B:    render2d.Point{X: cr.B[0] * sheet.Width, Y: cr.B[1] * sheet.Height},
				Kind: cr.Kind,
			})
		}
		built, err := render2d.BuildFoldCommands(render2d.FoldInput{
			Sheet:   render2d.Sheet{Width: sheet.Width, Height: sheet.Height},
			Creases: creases, ViewMode: "cp", Step: len(creases), Total: len(creases), Progress: 1,
		})
		if err == nil {
			stream = built
			c.drawDesignOverlays(&stream, sheet)
		}
	case "fold":
		program, err := c.foldProgram()
		if err != nil {
			break
		}
		cursor := c.foldCursor(len(program))
		st, err := fold.StateAtCursor(c.sheet(), program, cursor)
		if err != nil {
			break
		}
		input := render2d.FoldInput{
			Sheet:  render2d.Sheet{Width: c.sheet().Width, Height: c.sheet().Height},
			Layers: c.layersOf(st), Step: cursor.Step, Total: len(program),
			Progress: c.foldProgress, Lang: c.lang,
			Frames:      c.foldAnimFrames(program, cursor),
			Interaction: c.foldInteraction(program, cursor),
		}
		built, e := render2d.BuildFoldCommands(input)
		if e == nil {
			stream = built
		}
	case "flight":
		elapsed := c.flightElapsed
		if c.done {
			elapsed = c.flight.Duration
		}
		path, finished := elapsedOf(c.flight, elapsed)
		// Official matches hide the landing rehearsal (TS hidePreview parity).
		hidePreview := c.comp != nil
		preview := render2d.FlightPath{}
		if !hidePreview {
			if pf := c.previewFlight(); pf != nil {
				preview = flightPathOf(*pf)
			}
			// While aiming, the dragged values rehearse instead of the
			// slider configuration (TS chargePreview parity).
			if c.charging && c.dragFlight != nil {
				preview = flightPathOf(*c.dragFlight)
			}
		}
		actual := flightPathOf(path)
		actual.Landed, actual.Distance = finished, path.Distance
		// C05: the optional 3D presentation consumes the same samples the
		// 2D canvas draws; it never recomputes a trajectory.
		if c.view3d && c.bridge3dOK {
			c.presentBridge3D(actual, preview, c.flightGhost(), elapsed)
		}
		// Wind follows airspeed every frame (TS drawFlight sound.wind parity).
		c.soundWind(finished, elapsed, path.Samples, c.lastLaunch.Wind)
		// The launch readout shows the effective throw (turn winds in
		// competition), never a slider value the throw will override.
		launch := competition.EffectiveThrow(game.Throw{Angle: c.angle, Speed: c.speed, Wind: c.wind, Crosswind: c.cross}, c.comp)
		// Stage 5 analysis wiring: telemetry interpolates the frozen
		// flight's own samples; polar/energy derive from the same prepared
		// geometry the solver used. Absent geometry (pre-first-throw
		// preview frames) leaves the fields nil and the HUD stays hidden.
		var telemetry *render2d.Telemetry
		var polar *render2d.PolarCurve
		var energy *render2d.EnergyProfile
		if c.hasLastPrep {
			telemetry = flightTelemetryAt(c.flight, c.lastPrepared.Aero, c.lastLaunch, elapsed, finished)
			polar = c.flightPolarOf(c.lastPrepared, launch.Wind)
			energy = flightEnergyOf(c.flight, c.lastLaunch)
		}
		built, err := render2d.BuildFlightCommands(render2d.FlightInput{
			Preview: preview, Actual: &actual, Elapsed: elapsed,
			Launch: &render2d.Launch{Speed: launch.Speed, Wind: launch.Wind, Crosswind: launch.Crosswind, Angle: launch.Angle},
			Options: render2d.FlightOptions{
				HidePreview:  hidePreview,
				FollowCamera: c.camMode == "follow",
				TopView:      c.camMode == "top",
			},
			Lang:  c.lang,
			Ghost: c.flightGhost(), Charge: c.chargeState(),
			Telemetry: telemetry, Polar: polar, Energy: energy,
			// E-5: the canvas confetti honors reduced motion exactly like
			// the TS .celebrate class gate (main.ts:2408/2439).
			Celebrate: c.celebrate && !reducedMotion(),
		})
		if err == nil {
			stream = built
		}
	case "standings":
		// Settlement overlay (TS renderComparisonCanvas parity): every best
		// throw is re-simulated through the locked match environment.
		if entries := c.comparisonEntries(); len(entries) > 0 {
			if built, err := render2d.BuildComparisonCommands(entries); err == nil {
				stream = built
			}
		} else {
			c.bridge.DrawFrame(0)
			c.present()
			return
		}
	default:
		c.bridge.DrawFrame(0)
		c.present()
		return
	}
	if len(stream.Commands()) > 0 {
		_ = c.bridge.RenderCommands(stream.Commands())
	}
	c.present()
}

// stageCanvasID resolves which visible canvas receives the frame: the fold
// stage owns #fold-step while design/flight share the bottom #fold canvas
// (TS parity: one canvas id per stage, never duplicated in the DOM).
func (c *controller) stageCanvasID() string {
	if c.stage == "fold" {
		return "fold-step"
	}
	return "fold"
}

// present mirrors the hidden render canvas onto the visible stage canvas, so
// the fold/flight canvas is available to e2e and to pointer hit-testing.
func (c *controller) present() {
	safe(func() js.Value {
		doc := c.bridge.Document()
		src := doc.Call("getElementById", "frame")
		dst := doc.Call("getElementById", c.stageCanvasID())
		if !src.Truthy() || !dst.Truthy() {
			return js.Undefined()
		}
		ctx := dst.Call("getContext", "2d")
		ctx.Call("clearRect", 0, 0, 960, 600)
		ctx.Call("drawImage", src, 0, 0)
		return js.Undefined()
	})
}

func flightPathOf(flight aero.Flight) render2d.FlightPath {
	samples := make([]render2d.FlightSample, 0, len(flight.Samples))
	for _, s := range flight.Samples {
		samples = append(samples, render2d.FlightSample{T: s.T, X: s.X, Y: s.Y, Z: s.Z, Psi: s.Psi, Pitch: s.Pitch})
	}
	return render2d.FlightPath{Samples: samples, Landed: flight.Landed, Distance: flight.Distance}
}

func elapsedOf(flight aero.Flight, elapsed float64) (aero.Flight, bool) {
	limited := aero.Flight{Samples: []model.Sample{}, Landed: false, Distance: 0, Duration: elapsed, Height: 0}
	for _, s := range flight.Samples {
		if s.T > elapsed {
			break
		}
		limited.Samples = append(limited.Samples, s)
	}
	if elapsed >= flight.Duration {
		limited.Landed, limited.Distance, limited.Height = flight.Landed, flight.Distance, flight.Height
		return limited, true
	}
	if len(limited.Samples) > 0 {
		last := limited.Samples[len(limited.Samples)-1]
		limited.Distance, limited.Height = last.X, last.Y
	}
	return limited, false
}

// canvasSheetPoint maps a pointer event onto sheet coordinates through the
// #fold canvas box, shared by the click commit path and the hover ring.
func (c *controller) canvasSheetPoint(e, canvas js.Value) (float64, float64, bool) {
	rect, ok := safe(func() js.Value { return canvas.Call("getBoundingClientRect") })
	if !ok {
		return 0, 0, false
	}
	width, height := rect.Get("width").Float(), rect.Get("height").Float()
	if width <= 0 || height <= 0 {
		return 0, 0, false
	}
	x := (e.Get("clientX").Float() - rect.Get("left").Float()) * 960 / width
	y := (e.Get("clientY").Float() - rect.Get("top").Float()) * 600 / height
	sheet := c.sheet()
	scale, ox, oy := render2d.FoldViewport(render2d.Sheet{Width: sheet.Width, Height: sheet.Height})
	if scale <= 0 {
		return 0, 0, false
	}
	return (x - ox) / scale, (y - oy) / scale, true
}

// designHoverMark is the magnet-snapped hover point on the design canvas
// (D-13): the ring names the winning magnet from the same snap candidate
// table the click path honors (C03).
type designHoverMark struct {
	X, Y float64 // sheet coordinates, snapped
	Kind string  // vertex|edge-midpoint|edge|crease-intersection|crease|center|axis|grid
}

// snapPriority is the TS snapPoint kind order (snap.ts:104): vertex >
// edge-midpoint > edge > crease-intersection > crease > center > axis > grid.
var snapPriority = map[string]int{
	"vertex": 0, "edge-midpoint": 1, "edge": 2, "crease-intersection": 3,
	"crease": 4, "center": 5, "axis": 6, "grid": 7,
}

type snapCandidate struct {
	x, y float64
	kind string
	dist float64
}

// snapDesignPointFull ports TS snapPoint (snap.ts:65-109) to the design
// workbench inputs available here: the sheet corners/edges (vertex,
// edge-midpoint, edge), the existing design creases (crease + their
// intersections), the sheet center, both symmetry axes, and the 0.01 grid.
// Candidates within the 14px/scale radius compete by TS kind priority, then
// distance. It returns ok=false when nothing is in range, so callers keep
// the raw point exactly like TS.
func snapDesignPointFull(sheet fold.Sheet, segments [][2]fold.Point, sx, sy float64) (float64, float64, string, bool) {
	scale, _, _ := render2d.FoldViewport(render2d.Sheet{Width: sheet.Width, Height: sheet.Height})
	if scale <= 0 {
		return sx, sy, "", false
	}
	radius := 14 / scale
	var cands []snapCandidate
	push := func(x, y float64, kind string) {
		d := math.Hypot(sx-x, sy-y)
		if d <= radius {
			cands = append(cands, snapCandidate{x, y, kind, d})
		}
	}
	pushSeg := func(ax, ay, bx, by float64, kind string) {
		dx, dy := bx-ax, by-ay
		l2 := dx*dx + dy*dy
		var px, py float64
		if l2 < 1e-18 {
			px, py = ax, ay
		} else {
			t := ((sx-ax)*dx + (sy-ay)*dy) / l2
			if t < 0 {
				t = 0
			} else if t > 1 {
				t = 1
			}
			px, py = ax+dx*t, ay+dy*t
		}
		push(px, py, kind)
	}
	// Sheet boundary: corners, edge midpoints, edges.
	for _, p := range [][2]float64{{0, 0}, {sheet.Width, 0}, {sheet.Width, sheet.Height}, {0, sheet.Height}} {
		push(p[0], p[1], "vertex")
	}
	edges := [][4]float64{
		{0, 0, sheet.Width, 0}, {sheet.Width, 0, sheet.Width, sheet.Height},
		{sheet.Width, sheet.Height, 0, sheet.Height}, {0, sheet.Height, 0, 0},
	}
	for _, e := range edges {
		push((e[0]+e[2])/2, (e[1]+e[3])/2, "edge-midpoint")
		pushSeg(e[0], e[1], e[2], e[3], "edge")
	}
	// Existing design creases and their pairwise intersections.
	for _, s := range segments {
		push(s[0].X, s[0].Y, "vertex")
		push(s[1].X, s[1].Y, "vertex")
		push((s[0].X+s[1].X)/2, (s[0].Y+s[1].Y)/2, "edge-midpoint")
		pushSeg(s[0].X, s[0].Y, s[1].X, s[1].Y, "crease")
	}
	for i := 0; i < len(segments); i++ {
		for j := i + 1; j < len(segments); j++ {
			a, b := segments[i], segments[j]
			d1x, d1y := b[0].X-a[0].X, b[0].Y-a[0].Y
			d2x, d2y := b[1].X-a[1].X, b[1].Y-a[1].Y
			den := d1x*d2y - d1y*d2x
			if math.Abs(den) < 1e-12 {
				continue
			}
			dx, dy := b[0].X-a[0].X, b[0].Y-a[0].Y
			t := (dx*d2y - dy*d2x) / den
			u := (dx*d1y - dy*d1x) / den
			if t < 0 || t > 1 || u < 0 || u > 1 {
				continue
			}
			push(a[0].X+t*d1x, a[0].Y+t*d1y, "crease-intersection")
		}
	}
	push(sheet.Width/2, sheet.Height/2, "center")
	push(sheet.Width/2, sy, "axis")
	pushSeg(0, sheet.Height/2, sheet.Width, sheet.Height/2, "axis")
	push(math.Round(sx/0.01)*0.01, math.Round(sy/0.01)*0.01, "grid")
	if len(cands) == 0 {
		return sx, sy, "", false
	}
	best := cands[0]
	for _, cand := range cands[1:] {
		bp, cp := snapPriority[best.kind], snapPriority[cand.kind]
		if cp < bp || (cp == bp && cand.dist < best.dist) {
			best = cand
		}
	}
	return best.x, best.y, best.kind, true
}

// snapDesignPoint keeps the legacy two-magnet signature for callers without
// a crease table; the design workbench uses snapDesignPointFull.
func snapDesignPoint(sheet fold.Sheet, sx, sy float64) (float64, float64, string) {
	x, y, kind, ok := snapDesignPointFull(sheet, nil, sx, sy)
	if !ok {
		return math.Round(sx/0.01) * 0.01, math.Round(sy/0.01) * 0.01, "grid"
	}
	return x, y, kind
}

// designSegments returns the committed design creases in sheet coordinates.
func (c *controller) designSegments() [][2]fold.Point {
	sheet := c.sheet()
	out := make([][2]fold.Point, 0, len(c.design.Creases))
	for _, cr := range c.design.Creases {
		out = append(out, [2]fold.Point{
			{X: cr.A[0] * sheet.Width, Y: cr.A[1] * sheet.Height},
			{X: cr.B[0] * sheet.Width, Y: cr.B[1] * sheet.Height},
		})
	}
	return out
}

// designSnapLabel names the winning magnet (TS snapLabels parity).
func (c *controller) designSnapLabel(kind string) string {
	switch kind {
	case "vertex":
		return c.text("吸附：顶点", "Snapped: vertex")
	case "edge-midpoint":
		return c.text("吸附：边中点", "Snapped: edge midpoint")
	case "edge":
		return c.text("吸附：边", "Snapped: edge")
	case "crease-intersection":
		return c.text("吸附：折痕交点", "Snapped: crease intersection")
	case "crease":
		return c.text("吸附：折痕", "Snapped: crease")
	case "center":
		return c.text("吸附：中心", "Snapped: center")
	case "axis":
		return c.text("吸附：对称轴", "Snapped: axis")
	}
	return c.text("吸附：网格", "Snapped: grid")
}

// designHoverMove tracks the hover magnet ring (TS designSnap parity); only
// a changed mark redraws, and the update stays draw-only like the preview
// scrub so no input loses focus.
func (c *controller) designHoverMove(e js.Value) {
	if c.stage != "design" || !c.designSnap {
		if c.designHover != nil {
			c.designHover = nil
			c.draw()
		}
		return
	}
	target, good := safe(func() js.Value { return e.Get("target") })
	if !good || !target.Truthy() {
		return
	}
	hit, good := safe(func() js.Value { return target.Call("closest", "#fold") })
	if !good || !hit.Truthy() {
		if c.designHover != nil {
			c.designHover = nil
			c.draw()
		}
		return
	}
	node, good := safe(func() js.Value { return c.bridge.Document().Call("getElementById", "fold") })
	if !good || !node.Truthy() {
		return
	}
	sx, sy, ok := c.canvasSheetPoint(e, node)
	sheet := c.sheet()
	if !ok || sx < 0 || sy < 0 || sx > sheet.Width || sy > sheet.Height {
		if c.designHover != nil {
			c.designHover = nil
			c.draw()
		}
		return
	}
	nx, ny, kind, snapped := snapDesignPointFull(sheet, c.designSegments(), sx, sy)
	if !snapped {
		nx, ny, kind = sx, sy, "grid"
	}
	if c.designHover != nil && c.designHover.X == nx && c.designHover.Y == ny {
		return
	}
	c.designHover = &designHoverMark{X: nx, Y: ny, Kind: kind}
	c.draw()
}

// drawDesignOverlays appends the pending-point marker and the hover magnet
// ring (TS drawDesignCanvas 2139-2166 parity) after the base crease-pattern
// view. Coordinates are sheet-space throughout; the stream stays in canvas
// space like every other overlay.
func (c *controller) drawDesignOverlays(stream *render2d.Stream, sheet fold.Sheet) {
	if c.designFirst == nil && c.designHover == nil {
		return
	}
	scale, ox, oy := render2d.FoldViewport(render2d.Sheet{Width: sheet.Width, Height: sheet.Height})
	if scale <= 0 {
		return
	}
	toCanvas := func(x, y float64) (float64, float64) { return ox + x*scale, oy + y*scale }
	if c.designFirst != nil {
		px, py := toCanvas((*c.designFirst)[0]*sheet.Width, (*c.designFirst)[1]*sheet.Height)
		stream.Add(render2d.Circle(px, py, 9, "", theme.Gold, 2.5))
		stream.Add(render2d.Circle(px, py, 3, theme.Gold, "", 0))
	}
	if h := c.designHover; h != nil {
		hx, hy := toCanvas(h.X, h.Y)
		stream.Add(render2d.Circle(hx, hy, 11, "", theme.Gold, 2.5))
		stream.Add(render2d.Text(hx+14, hy-12, c.designSnapLabel(h.Kind), render2d.FontMono, 13, theme.Gold, "left"))
	}
}

func (c *controller) onCanvasClick(e js.Value, canvas js.Value) {
	if c.stage != "design" {
		return
	}
	// Pointer contact unlocks the audio context (TS canvas parity).
	c.sound.apply(c.sound.ctl.Activate())
	sx, sy, ok := c.canvasSheetPoint(e, canvas)
	if !ok {
		return
	}
	sheet := c.sheet()
	if sx < -1e-6 || sy < -1e-6 || sx > sheet.Width+1e-6 || sy > sheet.Height+1e-6 ||
		math.IsNaN(sx) || math.IsNaN(sy) {
		c.designNotice = c.text("折痕端点必须在纸面范围内", "Crease endpoints must lie on the sheet")
		c.designFirst = nil
		c.designHover = nil
		c.render()
		return
	}
	if c.designSnap {
		if nx, ny, _, snapped := snapDesignPointFull(sheet, c.designSegments(), sx, sy); snapped {
			sx, sy = nx, ny
		}
	}
	p := [2]float64{sx / sheet.Width, sy / sheet.Height}
	if c.designFirst == nil {
		first := p
		c.designFirst = &first
		c.designHover = nil
		c.render()
		return
	}
	a := *c.designFirst
	c.designFirst = nil
	c.designHover = nil
	if math.Hypot((a[0]-p[0])*sheet.Width, (a[1]-p[1])*sheet.Height) < 1e-4 {
		c.designNotice = c.t("折痕两端不能重合")
		c.render()
		return
	}
	// TS commitCrease parity (main.ts:706-728): kind/layer/unfold enter the
	// crease, and the candidate replays before it is committed — a sequence
	// the engine cannot express is refused with a notice, never approximated.
	kind := "valley"
	if c.designKind == "mountain" {
		kind = "mountain"
	}
	layer := "all"
	if c.designLayer == "top" {
		layer = "top"
	}
	candidate := append(append([]share.Crease{}, c.design.Creases...), share.Crease{
		A: a, B: p, Kind: kind, Layer: layer, Open: c.designOpen,
	})
	steps := designSteps(share.Design{Version: 1, Sheet: c.design.Sheet, Creases: candidate})
	if _, err := fold.Replay(c.sheet(), len(steps), steps); err != nil {
		c.designNotice = c.meta(game.NewMeta(err.Error(), nil), "该折痕无法折叠")
		c.render()
		return
	}
	c.design.Creases = candidate
	c.designRedo = nil
	c.saveDesign()
	c.sound.apply(c.sound.ctl.Fold())
	c.designNotice = ""
	c.render()
}

func (c *controller) guideCrease(kind string) {
	var a, b [2]float64
	switch kind {
	case "horizontal":
		a, b = [2]float64{0, 0.5}, [2]float64{1, 0.5}
	case "vertical":
		// TS guidedCrease parity: the vertical guide sits at sheet height/2
		// in sheet units (x = h/2), i.e. normalized x = h/2/w, not the
		// centerline (only square sheets coincide).
		sheet := c.sheet()
		nx := 0.5
		if sheet.Width > 0 {
			nx = sheet.Height / 2 / sheet.Width
		}
		a, b = [2]float64{nx, 0}, [2]float64{nx, 1}
	case "diagonal":
		// TS guidedCrease diagonal parity: main diagonal corner to corner.
		a, b = [2]float64{0, 0}, [2]float64{1, 1}
	default:
		a, b = [2]float64{0.5, 0}, [2]float64{0.5, 1}
	}
	c.designFirst = nil
	// Guided creases commit through the same engine preflight as hand-drawn
	// ones (D-2): an inexpressible sequence is refused, never approximated.
	// Like TS guide(), the current kind/layer/unfold toggles apply.
	gkind, glayer := "valley", "all"
	if c.designKind == "mountain" {
		gkind = "mountain"
	}
	if c.designLayer == "top" {
		glayer = "top"
	}
	candidate := append(append([]share.Crease{}, c.design.Creases...), share.Crease{
		A: a, B: b, Kind: gkind, Layer: glayer, Open: c.designOpen,
	})
	steps := designSteps(share.Design{Version: 1, Sheet: c.design.Sheet, Creases: candidate})
	if _, err := fold.Replay(c.sheet(), len(steps), steps); err != nil {
		c.designNotice = c.meta(game.NewMeta(err.Error(), nil), "该折痕无法折叠")
		c.render()
		return
	}
	c.design.Creases = candidate
	c.designRedo = nil
	c.designNotice = ""
	c.saveDesign()
	c.sound.apply(c.sound.ctl.Fold())
	c.render()
}

func (c *controller) saveDesign() {
	b, err := share.EncodeDesign(c.design)
	if err != nil {
		return
	}
	if !c.storageSet("foldfly-design-v1", b) {
		c.designNotice = c.text("设计保存失败：浏览器存储不可用", "Design save failed: browser storage unavailable")
	}
	c.loadAchievements()
}

func (c *controller) shareDesign() {
	b, err := share.EncodeDesign(c.design)
	if err != nil {
		return
	}
	safe(func() js.Value {
		js.Global().Get("location").Set("hash", b)
		return js.Undefined()
	})
	c.render()
	c.clipboardShareFeedback("#design-share")
}

// designUndo drops the last crease (TS design-undo parity); storage follows
// memory so a reload never resurrects an undone stroke. The dropped crease
// goes onto the redo stack (C03); any new crease clears it.
func (c *controller) designUndo() {
	if len(c.design.Creases) == 0 {
		return
	}
	last := c.design.Creases[len(c.design.Creases)-1]
	c.design.Creases = c.design.Creases[:len(c.design.Creases)-1]
	c.designRedo = append(c.designRedo, last)
	c.designFirst = nil
	c.designHover = nil
	c.designNotice = ""
	c.saveDesign()
	c.render()
}

// designRedoAction re-applies the last undone crease through the same
// engine-replay preflight as a hand-drawn commit (C03): a sequence the
// engine cannot express is refused with a notice, never approximated.
func (c *controller) designRedoAction() {
	if len(c.designRedo) == 0 {
		return
	}
	crease := c.designRedo[len(c.designRedo)-1]
	candidate := append(append([]share.Crease{}, c.design.Creases...), crease)
	steps := designSteps(share.Design{Version: 1, Sheet: c.design.Sheet, Creases: candidate})
	if _, err := fold.Replay(c.sheet(), len(steps), steps); err != nil {
		c.designNotice = c.meta(game.NewMeta(err.Error(), nil), "该折痕无法折叠")
		c.render()
		return
	}
	c.designRedo = c.designRedo[:len(c.designRedo)-1]
	c.design.Creases = candidate
	c.designFirst = nil
	c.designHover = nil
	c.designNotice = ""
	c.saveDesign()
	c.sound.apply(c.sound.ctl.Fold())
	c.render()
}

// designClear empties the workbench (TS design-clear parity).
func (c *controller) designClear() {
	c.design.Creases = []share.Crease{}
	c.designRedo = nil
	c.designFirst = nil
	c.designHover = nil
	c.designNotice = ""
	c.saveDesign()
	c.render()
}

// loadDesign restores the locally saved workbench (TS design-load parity):
// a missing or invalid archive reports "no valid archive", and a loaded
// sheet switches the active paper.
func (c *controller) loadDesign() {
	raw := c.storageGet("foldfly-design-v1")
	if raw == "" {
		c.designNotice = c.t("本地没有有效设计存档")
		c.render()
		return
	}
	design, info := share.DecodeDesign(raw)
	if design == nil || (info != nil && info.Invalid) {
		c.designNotice = c.t("本地没有有效设计存档")
		c.render()
		return
	}
	c.design = *design
	if _, ok := paperdata.PaperByID(design.Sheet); ok {
		c.paper = design.Sheet
	}
	c.designFirst = nil
	c.designNotice = ""
	c.render()
}

func (c *controller) designFly() {
	steps := designSteps(c.design)
	st, err := fold.Replay(c.sheet(), len(steps), steps)
	if err != nil {
		c.designNotice = c.meta(game.NewMeta(err.Error(), nil), "该折痕无法折叠")
		c.render()
		return
	}
	// Design flights honor the effective launch too (TS parity: official turn
	// winds apply even when test-flying a freestyle design mid-match).
	launch := competition.EffectiveThrow(game.Throw{Angle: c.angle, Speed: c.speed, Wind: c.wind, Crosswind: c.cross}, c.comp)
	prepared, err := c.prepareFlightFor(st, launch)
	if err != nil {
		c.designNotice = c.t("纸张/克重/材质配置无效")
		c.render()
		return
	}
	// TS flight-check parity (main.ts:844-856): a design that cannot fly is
	// refused with its reasons; a questionable one flies with a warning.
	ready := aero.CheckFlightReady(st, c.sheet(), steps, prepared.Aero, c.activeGsm())
	if ready.Level == aero.CheckBlock {
		msgs := make([]string, 0, len(ready.Issues))
		for _, issue := range ready.Issues {
			msgs = append(msgs, issue.Message)
		}
		c.designNotice = c.text("无法试飞：", "Cannot test-fly: ") + strings.Join(msgs, "；")
		c.render()
		return
	}
	if ready.Level == aero.CheckCaution {
		msgs := make([]string, 0, len(ready.Issues))
		for _, issue := range ready.Issues {
			msgs = append(msgs, issue.Message)
		}
		c.designNotice = c.text("试飞提示：", "Test-flight note: ") + strings.Join(msgs, "；")
	} else {
		c.designNotice = ""
	}
	result, err := flightpkg.Run(prepared)
	if err != nil {
		c.designNotice = c.t("无效的投掷参数")
		c.render()
		return
	}
	// Stage 5: analysis reads the exact prepared geometry of this flight.
	c.lastPrepared, c.hasLastPrep = prepared, true
	c.flight, c.flightElapsed, c.last = result, 0, 0
	c.done, c.paused = false, false
	// A design test-flight is its own session: drop any aim or celebration
	// carried over from free flight.
	c.clearCharge()
	c.celebrate = false
	// TS design-fly parity (main.ts:855): a test-flight always starts from
	// zero tuning; the workbench tuning (if any) stays on the free-flight
	// sliders instead of leaking into the design's flight.
	c.trim = paper.TrimConfig{}
	// Settlement snapshot (G11-B4), same as throw(). This is a design
	// test-flight: it never writes the classic ghost (checked in onLanding),
	// but an in-progress official turn still records it (TS main.ts:2390 has
	// no flightDesign exclusion), as does an active career challenge.
	// Stage 2: sync the pure session first so the design-test mark composes
	// with the settling owner, then freeze the same launch into the snapshot.
	c.flightDesign = true
	c.syncSession()
	c.freezeSnap(launch)
	c.designSnapshot = &st
	if c.comp != nil && !c.compRecorded {
		c.recordCompetitionThrow(toGameFlight(result))
	}
	c.setStage("flight")
	c.render()
}
