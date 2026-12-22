//go:build js && wasm

package main

import (
	"fmt"
	"math"

	"foldfly/internal/aero"
	flightpkg "foldfly/internal/flight"
	"foldfly/internal/game"
	"foldfly/internal/i18n"
	"foldfly/internal/model"
	"foldfly/internal/render2d"
	"foldfly/internal/ui"
)

// Stage 5 wiring: the analysis layer (internal/aero/analysis.go) feeds the
// already-implemented render2d HUD/inset drawing. Everything here derives
// from the flight's own samples and the frozen Prepared geometry; nothing
// re-solves physics for display (TS diagnostics.ts parity).

func clampF(v, lo, hi float64) float64 { return math.Min(hi, math.Max(lo, v)) }

// flightTelemetryAt interpolates one telemetry snapshot at elapsed t from
// the recorded samples, exactly like diagnostics.ts telemetryAt: recorded
// velocity/alpha/coefficients win, finite-difference only as the legacy
// fallback for archives that predate recorded channels. The Go integrator
// always records them, so the fallback is defensive only.
func flightTelemetryAt(flight aero.Flight, a model.Aero, launch game.Throw, t float64, finished bool) *render2d.Telemetry {
	samples := flight.Samples
	if len(samples) == 0 {
		return nil
	}
	target := clampF(t, 0, flight.Duration)
	idx := 0
	for idx+1 < len(samples) && samples[idx+1].T < target {
		idx++
	}
	s0 := samples[idx]
	s1 := samples[min(len(samples)-1, idx+1)]
	span := math.Max(1e-6, s1.T-s0.T)
	f := 0.0
	if s1.T > s0.T {
		f = clampF((target-s0.T)/span, 0, 1)
	}
	lerp := func(a, b float64) float64 { return a + (b-a)*f }
	vx := lerp(s0.VX, s1.VX)
	vy := lerp(s0.VY, s1.VY)
	pitch := lerp(s0.Pitch, s1.Pitch)
	airSpeed := lerp(s0.AirSpeed, s1.AirSpeed)
	cl := lerp(s0.CL, s1.CL)
	cd := lerp(s0.CD, s1.CD)
	q := lerp(s0.Q, s1.Q)
	alpha := lerp(s0.Alpha, s1.Alpha)
	if airSpeed <= 0 {
		airSpeed = math.Hypot(vx-launch.Wind, vy)
	}
	if q <= 0 {
		q = 0.5 * aero.AIR_DENSITY * airSpeed * airSpeed * a.WingArea
	}
	groundSpeed := math.Hypot(vx, vy)
	// Relative-wind unit (2D projection; Go samples carry no 3D force
	// directions, matching the TS legacy-degraded fallback).
	wx, wy := math.Cos(pitch), math.Sin(pitch)
	if airSpeed > 1e-4 {
		wx = (vx - launch.Wind) / airSpeed
		wy = vy / airSpeed
	}
	liftSigned := cl * q
	liftSign := 1.0
	if liftSigned < 0 {
		liftSign = -1
	}
	liftMag := math.Abs(liftSigned)
	dragMag := cd * q
	weight := a.Mass * aero.GRAVITY
	loadFactor := 0.0
	if weight > 1e-6 {
		loadFactor = liftSigned / weight
	}
	ld := 0.0
	if cd > 1e-5 {
		ld = cl / cd
	}
	velDir := render2d.Point{X: math.Cos(pitch), Y: math.Sin(pitch)}
	if groundSpeed > 1e-4 {
		velDir = render2d.Point{X: vx / groundSpeed, Y: vy / groundSpeed}
	}
	return &render2d.Telemetry{
		T:                  target,
		AirSpeed:           airSpeed,
		AlphaDeg:           alpha * 180 / math.Pi,
		PitchDeg:           pitch * 180 / math.Pi,
		Reynolds:           aero.ComputeReynoldsNumber(airSpeed, a.Chord),
		LiftToDrag:         ld,
		LoadFactor:         loadFactor,
		VortexLiftSharePct: aero.ComputePolhamusBreakdown(alpha, a).VortexSharePct,
		CD:                 cd,
		CL:                 cl,
		Lift:               liftMag,
		Drag:               dragMag,
		Weight:             weight,
		Speed:              groundSpeed,
		LiftDir:            render2d.Point{X: -wy * liftSign, Y: wx * liftSign},
		DragDir:            render2d.Point{X: -wx, Y: -wy},
		VelocityDir:        velDir,
		Finished:           finished,
	}
}

// polarCacheKey fingerprints the extracted geometry the polar derives
// from. Two flights of the same folded plane on the same paper share one
// polar; any geometry change re-keys.
func polarCacheKey(a model.Aero) string {
	return fmt.Sprintf("%.9g|%.9g|%.9g|%.9g|%.9g|%.9g|%.9g|%.9g",
		a.Mass, a.Span, a.Chord, a.WingArea, a.AspectRatio,
		a.AerodynamicCenter.Y, a.CG.Y, a.PitchInertia)
}

// flightPolarOf returns the polar curve for the current flight's prepared
// geometry, computed once per geometry fingerprint. The launch wind feeds
// the wind-corrected best glide only.
func (c *controller) flightPolarOf(prepared flightpkg.Prepared, wind float64) *render2d.PolarCurve {
	key := polarCacheKey(prepared.Aero) + "|" + fmt.Sprintf("%.6g", wind)
	if c.polarCacheKey == key && c.polarCache != nil {
		return c.polarCache
	}
	pol := aero.ComputeAeroPolar(prepared.Aero, wind, prepared.Options)
	pts := make([]render2d.PolarPoint, 0, len(pol.Curve))
	byAlpha := make(map[float64]render2d.PolarPoint, len(pol.Curve))
	for _, p := range pol.Curve {
		pt := render2d.PolarPoint{AlphaDeg: p.AlphaDeg, CD: p.CD, CL: p.CL}
		pts = append(pts, pt)
		byAlpha[p.AlphaDeg] = pt
	}
	curve := &render2d.PolarCurve{
		Curve:          pts,
		BestGlide:      byAlpha[pol.BestGlide.AlphaDeg],
		MinSink:        byAlpha[pol.MinSink.AlphaDeg],
		BestGlideLD:    pol.BestGlide.LD,
		BestGlideSpeed: pol.BestGlide.Speed,
		MinSinkRate:    pol.MinSink.SinkRate,
		CLMax:          pol.CLMax,
		ShortPeriod:    pol.Stability.ShortPeriodPeriod,
		Phugoid:        pol.Stability.PhugoidPeriod,
	}
	c.polarCacheKey = key
	c.polarCache = curve
	return curve
}

// trajectoryPhases ports polar.ts analyzeTrajectoryPhases segmentation to
// Go: climb → transition → glide (or flat-release transition → glide). The
// energy profile uses the recorded velocity channels; TS recomputes them by
// finite difference because its samples predate recorded channels. Phase
// boundaries, share math and loss percentages mirror the TS formulas.
func trajectoryPhases(flight aero.Flight, launch game.Throw) []ui.TrajectoryPhaseView {
	samples := flight.Samples
	if len(samples) < 3 {
		return nil
	}
	g := aero.GRAVITY
	v0 := launch.Speed
	y0 := samples[0].Y
	initial := g*y0 + 0.5*v0*v0
	type pt struct {
		t, x, y, airSpeed, specE float64
	}
	profile := make([]pt, 0, len(samples))
	peakIdx := 0
	for i, s := range samples {
		air := math.Hypot(s.VX-launch.Wind, s.VY)
		es := g*math.Max(0, s.Y) + 0.5*(s.VX*s.VX+s.VY*s.VY)
		profile = append(profile, pt{t: s.T, x: s.X, y: s.Y, airSpeed: air, specE: es})
		if s.Y > samples[peakIdx].Y {
			peakIdx = i
		}
	}
	peak := profile[peakIdx]
	initialKinetic := 0.5 * v0 * v0
	potentialConversion := 0.0
	if initialKinetic > 1e-4 {
		potentialConversion = math.Min(100, math.Max(0, g*(peak.y-y0))/initialKinetic*100)
	}
	climbLoss := 0.0
	if initial > 1e-4 {
		climbLoss = math.Max(0, (initial-peak.specE)/initial*100)
	}
	totalDist := math.Max(0.01, flight.Distance)
	f1 := func(v float64) string { return fmt.Sprintf("%.1f", v) }
	f0 := func(v float64) string { return fmt.Sprintf("%.0f", v) }
	if peakIdx > 1 && peak.y > y0+0.15 {
		transEnd := min(len(profile)-1, peakIdx+max(2, int(math.Round(float64(len(profile)-peakIdx)*0.16))))
		trans := profile[transEnd]
		last := profile[len(profile)-1]
		flat := launch.Angle <= 8 && peak.y-y0 < 1.2 && peak.x > totalDist*0.45
		climbLabel, climbKey := "① 高速爬升转换段", "① 高速爬升转换段"
		climbSummary := fmt.Sprintf("初速 %s m/s 冲高至 %s m，约 %s%% 初始动能转化为重力势能，爬升耗散 %s%%。", f1(v0), f1(peak.y), f0(potentialConversion), f0(climbLoss))
		climbSummaryKey := "初速 {speed} m/s 冲高至 {height} m，约 {conversion}% 初始动能转化为重力势能，爬升耗散 {loss}%。"
		var climbVars i18n.Vars
		if flat {
			climbLabel, climbKey = "① 高速平射穿刺段", "① 高速平射穿刺段"
			climbSummary = fmt.Sprintf("初速 %s m/s 近水平低阻穿刺 %s m 并微升至 %s m，高动压动能直接转化为水平巡航航程（占 %s%%）。", f1(v0), f1(peak.x), f1(peak.y), f0(peak.x/totalDist*100))
			climbSummaryKey = "初速 {speed} m/s 近水平低阻穿刺 {distance} m 并微升至 {height} m，高动压动能直接转化为水平巡航航程（占 {share}%）。"
			climbVars = i18n.Vars{"speed": f1(v0), "distance": f1(peak.x), "height": f1(peak.y), "share": f0(peak.x / totalDist * 100)}
		} else {
			climbVars = i18n.Vars{"speed": f1(v0), "height": f1(peak.y), "conversion": f0(potentialConversion), "loss": f0(climbLoss)}
		}
		return []ui.TrajectoryPhaseView{
			{Label: climbLabel, LabelKey: climbKey, StartTime: 0, EndTime: peak.t, StartX: 0, EndX: peak.x,
				DistanceShare: peak.x / totalDist * 100, Summary: climbSummary, SummaryKey: climbSummaryKey, SummaryVars: climbVars},
			{Label: "② 顶点俯仰配平段", LabelKey: "② 顶点俯仰配平段", StartTime: peak.t, EndTime: trans.t, StartX: peak.x, EndX: trans.x,
				DistanceShare: (trans.x - peak.x) / totalDist * 100,
				Summary:       fmt.Sprintf("顶点空速降至 %s m/s，焦点后置静稳定力矩压低机头，捕获配平滑翔角。", f1(peak.airSpeed)),
				SummaryKey:    "顶点空速降至 {speed} m/s，焦点后置静稳定力矩压低机头，捕获配平滑翔角。",
				SummaryVars:   i18n.Vars{"speed": f1(peak.airSpeed)}},
			{Label: "③ 稳态滑翔巡航段", LabelKey: "③ 稳态滑翔巡航段", StartTime: trans.t, EndTime: last.t, StartX: trans.x, EndX: last.x,
				DistanceShare: (last.x - trans.x) / totalDist * 100,
				Summary:       fmt.Sprintf("利用 %s m 势能储备滑翔 %s m（占总航程 %s%%）。", f1(peak.y), f1(last.x-trans.x), f0((last.x-trans.x)/totalDist*100)),
				SummaryKey:    "利用 {height} m 势能储备滑翔 {distance} m（占总航程 {share}%）。",
				SummaryVars:   i18n.Vars{"height": f1(peak.y), "distance": f1(last.x - trans.x), "share": f0((last.x - trans.x) / totalDist * 100)}},
		}
	}
	transIdx := min(len(profile)-1, max(1, int(math.Round(float64(len(profile))*0.2))))
	trans := profile[transIdx]
	last := profile[len(profile)-1]
	return []ui.TrajectoryPhaseView{
		{Label: "① 平飞释放过渡段", LabelKey: "① 平飞释放过渡段", StartTime: 0, EndTime: trans.t, StartX: 0, EndX: trans.x,
			DistanceShare: trans.x / totalDist * 100,
			Summary:       fmt.Sprintf("近水平高速释放（%s°），动压迅速建立升力并进入浅下滑角配平。", f1(launch.Angle)),
			SummaryKey:    "近水平高速释放（{angle}°），动压迅速建立升力并进入浅下滑角配平。",
			SummaryVars:   i18n.Vars{"angle": f1(launch.Angle)}},
		{Label: "② 稳态低阻滑翔段", LabelKey: "② 稳态低阻滑翔段", StartTime: trans.t, EndTime: last.t, StartX: trans.x, EndX: last.x,
			DistanceShare: (last.x - trans.x) / totalDist * 100,
			Summary:       fmt.Sprintf("保持低零升阻力姿态滑翔 %s m（占总航程 %s%%）。", f1(last.x-trans.x), f0((last.x-trans.x)/totalDist*100)),
			SummaryKey:    "保持低零升阻力姿态滑翔 {distance} m（占总航程 {share}%）。",
			SummaryVars:   i18n.Vars{"distance": f1(last.x - trans.x), "share": f0((last.x - trans.x) / totalDist * 100)}},
	}
}

// fillDeepPanel renders the deep-analysis panel body when a prepared
// geometry exists. Called from render() and from the panel's native toggle
// event (bound in bind()). Filling while closed is harmless (the details
// element hides it), so the open check is intentionally not repeated here:
// a render racing the toggle must not leave the panel empty.
func (c *controller) fillDeepPanel() {
	if !c.hasLastPrep {
		return
	}
	if panel, ok := c.query("#aero-deep-panel"); ok && panel.Truthy() {
		html := ui.RenderAeroDeepHtml(aeroDeepView(c.lastPrepared, c.flight, c.lastLaunch, c.plane), c.lang)
		if node, ok2 := c.query("#aero-deep-content"); ok2 && node.Truthy() {
			node.Set("innerHTML", html)
		}
	}
}

// aeroDeepView assembles the deep-analysis view model from the frozen
// prepared geometry and the flown trajectory. Phases come from the recorded
// samples; the sweep replays launch angles through the same Simulate the
// integrator uses (13 fixed-step flights of the prepared Aero).
func aeroDeepView(prepared flightpkg.Prepared, flight aero.Flight, launch game.Throw, planeID string) ui.AeroDeepInput {
	pol := aero.ComputeAeroPolar(prepared.Aero, launch.Wind, prepared.Options)
	sweep := aero.SweepLaunchAngles(prepared.Aero, launch.Speed, launch.Wind, launch.Crosswind, prepared.Options)
	op := func(p aero.PolarOperatingPoint) ui.PolarOperatingPoint {
		cd := 0.0
		for _, cp := range pol.Curve {
			if cp.AlphaDeg == p.AlphaDeg {
				cd = cp.CD
				break
			}
		}
		return ui.PolarOperatingPoint{AlphaDeg: p.AlphaDeg, CL: p.CL, CD: cd, LD: p.LD, Speed: p.Speed, SinkRate: p.SinkRate}
	}
	return ui.AeroDeepInput{
		Polar: ui.AeroPolarView{
			BestGlide:           op(pol.BestGlide),
			MinSink:             op(pol.MinSink),
			StallAngleDeg:       pol.StallAngleDeg,
			ClMax:               pol.CLMax,
			StallSpeed:          pol.StallSpeed,
			ReynoldsAtBestGlide: pol.ReynoldsAtBestGlide,
			VortexLiftSharePct:  pol.VortexLiftSharePct,
			Stability: ui.StabilityModes{
				ShortPeriodPeriod:  pol.Stability.ShortPeriodPeriod,
				ShortPeriodDamping: pol.Stability.ShortPeriodDamping,
				PhugoidPeriod:      pol.Stability.PhugoidPeriod,
				PhugoidDamping:     pol.Stability.PhugoidDamping,
			},
			Span: prepared.Aero.Span,
		},
		Phases: trajectoryPhases(flight, launch),
		Sweep: ui.LaunchSweepView{
			BestDistance: ui.LaunchSweepPoint{Angle: sweep.BestDistance.Angle, Distance: sweep.BestDistance.Distance, Duration: sweep.BestDistance.Duration},
			BestDuration: ui.LaunchSweepPoint{Angle: sweep.BestDuration.Angle, Distance: sweep.BestDuration.Distance, Duration: sweep.BestDuration.Duration},
		},
		PlaneID: planeID,
	}
}

// flightEnergyOf builds the specific-energy profile from the recorded
// samples (TS polar.ts analyzeTrajectoryPhases first half).
func flightEnergyOf(flight aero.Flight, launch game.Throw) *render2d.EnergyProfile {
	samples := flight.Samples
	if len(samples) == 0 {
		return nil
	}
	y0 := samples[0].Y
	initial := aero.GRAVITY*y0 + 0.5*(launch.Speed*launch.Speed)
	points := make([]render2d.EnergyPoint, 0, len(samples))
	peakIdx := 0
	for i, s := range samples {
		es := aero.GRAVITY*math.Max(0, s.Y) + 0.5*(s.VX*s.VX+s.VY*s.VY)
		points = append(points, render2d.EnergyPoint{T: s.T, X: s.X, Y: s.Y, SpecificEnergy: es})
		if s.Y > samples[peakIdx].Y {
			peakIdx = i
		}
	}
	peak := points[peakIdx]
	potentialConversion := 0.0
	initialKinetic := 0.5 * launch.Speed * launch.Speed
	if initialKinetic > 1e-4 {
		potentialConversion = math.Min(100, math.Max(0, aero.GRAVITY*(peak.Y-y0))/initialKinetic*100)
	}
	climbLoss := 0.0
	if initial > 1e-4 {
		climbLoss = math.Max(0, (initial-peak.SpecificEnergy)/initial*100)
	}
	return &render2d.EnergyProfile{
		Points: points, InitialSpecificEnergy: initial,
		PotentialConversionPct: potentialConversion, ClimbDragLossPct: climbLoss,
		Gravity: aero.GRAVITY,
	}
}
