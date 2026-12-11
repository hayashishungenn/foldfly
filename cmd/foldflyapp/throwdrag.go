//go:build js && wasm

package main

import (
	"math"
	"syscall/js"

	"foldfly/internal/aero"
	"foldfly/internal/game"
	"foldfly/internal/game/career"
	"foldfly/internal/game/competition"
	"foldfly/internal/game/throwcontrol"
	"foldfly/internal/model"
	"foldfly/internal/render2d"
)

// Drag-to-throw slingshot (TS main.ts:1480-1562 parity): pull back on the
// flight canvas to aim, release to throw. Angle/speed stay on the sliders
// until release (launchNow parity), and the charge rehearsal simulates the
// dragged values without touching the cached dashed preview.

func (c *controller) dragHitCanvas(e js.Value) (canvas js.Value, x, y float64, ok bool) {
	target, good := safe(func() js.Value { return e.Get("target") })
	if !good || !target.Truthy() {
		return js.Value{}, 0, 0, false
	}
	hit, good := safe(func() js.Value { return target.Call("closest", "#fold") })
	if !good || !hit.Truthy() {
		return js.Value{}, 0, 0, false
	}
	node, good := safe(func() js.Value { return c.bridge.Document().Call("getElementById", "fold") })
	if !good || !node.Truthy() {
		return js.Value{}, 0, 0, false
	}
	rect, good := safe(func() js.Value { return node.Call("getBoundingClientRect") })
	if !good {
		return js.Value{}, 0, 0, false
	}
	width, height := rect.Get("width").Float(), rect.Get("height").Float()
	if width <= 0 || height <= 0 {
		return js.Value{}, 0, 0, false
	}
	cx, cy := e.Get("clientX").Float(), e.Get("clientY").Float()
	return node, (cx - rect.Get("left").Float()) * 960 / width, (cy - rect.Get("top").Float()) * 600 / height, true
}

// dragAllowed mirrors the TS canvas gate (main.ts:1517-1519): no drag with a
// locked career launch, no drag mid-turn in an official match, and no drag
// while a flight is still playing (finished = no flight, reduced motion, or
// elapsed >= duration).
func (c *controller) dragAllowed() bool {
	if c.stage != "flight" {
		return false
	}
	if ch, active := career.ByID(c.activeChallenge); active && (ch.Angle != nil || ch.Speed != nil) {
		return false
	}
	if c.comp != nil && (c.flight.Duration > 0 || c.compRecorded) {
		return false
	}
	if c.flight.Duration > 0 && !reducedMotion() && c.flightElapsed < c.flight.Duration && !c.done {
		return false
	}
	return true
}

func (c *controller) dragAnchor() render2d.Point {
	input := render2d.FlightInput{}
	if pf := c.previewFlight(); pf != nil {
		input.Preview = flightPathOf(*pf)
	}
	if g := c.displayGhostPath(); g != nil {
		input.Ghost = g
	}
	return render2d.FlightLaunchAnchor(input)
}

func (c *controller) dragDown(e js.Value) {
	if !c.dragAllowed() || c.charging {
		return
	}
	// Pointer contact unlocks the audio context (TS canvas parity).
	c.sound.apply(c.sound.ctl.Activate())
	node, x, y, ok := c.dragHitCanvas(e)
	if !ok || y > 530 {
		return
	}
	anchor := c.dragAnchor()
	if math.Hypot(x-anchor.X, y-anchor.Y) <= 90 {
		x, y = anchor.X, anchor.Y
	} else {
		anchor = render2d.Point{X: x, Y: y}
	}
	c.charging = true
	c.chargeHasID = true
	c.chargePointerID = e.Get("pointerId").Int()
	c.chargeAnchor = anchor
	// Keep the gesture on the canvas like TS setPointerCapture, so a slide
	// off the edge still resolves against canvas coordinates.
	safe(func() js.Value {
		node.Call("setPointerCapture", c.chargePointerID)
		return js.Undefined()
	})
	c.updateCharge(x, y)
}

func (c *controller) dragMove(e js.Value) {
	if !c.charging || !c.chargeHasID || e.Get("pointerId").Int() != c.chargePointerID {
		return
	}
	_, x, y, ok := c.dragHitCanvas(e)
	if !ok {
		return
	}
	c.updateCharge(x, y)
}

func (c *controller) dragUp(e js.Value, cancelled bool) {
	if !c.charging || !c.chargeHasID || e.Get("pointerId").Int() != c.chargePointerID {
		return
	}
	// A release outside the canvas rect cancels the aim. Pointer capture
	// keeps the canvas as target, so hit-testing the client coordinates
	// against the rect is what decides (the TS canvas-bound pointerup has
	// the same observable effect).
	_, x, y, ok := c.dragHitCanvas(e)
	if ok && (x < 0 || y < 0 || x > 960 || y > 600) {
		ok = false
	}
	if !ok {
		c.clearCharge()
		c.draw()
		return
	}
	res := throwcontrol.MapDragToThrow(
		throwcontrol.Point{X: c.chargeAnchor.X, Y: c.chargeAnchor.Y},
		throwcontrol.Point{X: x, Y: y})
	c.clearCharge()
	if !cancelled && res.Ready {
		c.angle, c.speed = res.Angle, res.Speed
		c.saveConfig()
		c.throw()
		return
	}
	c.draw()
}

func (c *controller) updateCharge(x, y float64) {
	res := throwcontrol.MapDragToThrow(
		throwcontrol.Point{X: c.chargeAnchor.X, Y: c.chargeAnchor.Y},
		throwcontrol.Point{X: x, Y: y})
	c.dragAngle, c.dragSpeed, c.dragReady, c.dragRatio = res.Angle, res.Speed, res.Ready, res.ChargeRatio
	c.dragPointer = render2d.Point{X: x, Y: y}
	c.dragPull = render2d.Point{X: res.PullVector.X, Y: res.PullVector.Y}
	// TS parity: the charge rehearsal simulates the dragged values in free
	// flight only; official turns show no extra rehearsal while aiming.
	c.dragFlight = nil
	if res.Ready && c.comp == nil {
		c.dragFlight = c.flightForParams(res.Angle, res.Speed)
	}
	c.draw()
}

func (c *controller) clearCharge() {
	c.charging, c.chargeHasID = false, false
	c.dragFlight = nil
}

// flightForParams simulates an explicit angle/speed through the same
// geometry and options as the cached preview, without touching the cache.
func (c *controller) flightForParams(angle, speed float64) *aero.Flight {
	st := c.designSnapshot
	if st == nil {
		current, err := c.currentFoldState()
		if err != nil {
			return nil
		}
		st = &current
	}
	a, opts, err := c.buildSimInput(*st)
	if err != nil {
		return nil
	}
	launch := competition.EffectiveThrow(game.Throw{Angle: angle, Speed: speed, Wind: c.wind, Crosswind: c.cross}, c.comp)
	flight, err := aero.Simulate(a, model.Throw{Angle: launch.Angle, Speed: launch.Speed, Wind: launch.Wind, Crosswind: launch.Crosswind}, opts)
	if err != nil {
		return nil
	}
	return &flight
}

// displayGhostPath is the trajectory overlay for the current plane (TS
// drawFlight ghost parity): hidden in official matches and design
// test-flights, frozen to the throw-time snapshot once flying. Free flight
// defaults to the distance ghost until the G11-A challenge selector lands.
func (c *controller) displayGhostPath() *render2d.FlightPath {
	if c.comp != nil || c.flightDesign {
		return nil
	}
	mode := "distance"
	if ch, ok := career.ByID(c.activeChallenge); ok && ch.Event == competition.EventDuration {
		mode = "duration"
	}
	g, ok := c.ghosts[c.plane+"/"+mode]
	if !ok || g == nil {
		return nil
	}
	path := gameFlightPath(g)
	return &path
}

// flightGhost selects the overlay for this frame: the throw-time snapshot
// while a trajectory is on screen, the live lookup before the throw.
func (c *controller) flightGhost() *render2d.FlightPath {
	if c.comp != nil || c.flightDesign {
		return nil
	}
	if c.flight.Duration > 0 {
		return c.activeGhostPath
	}
	return c.displayGhostPath()
}

// chargeState renders the slingshot band while aiming, nothing otherwise.
func (c *controller) chargeState() *render2d.ChargeState {
	if !c.charging {
		return nil
	}
	return &render2d.ChargeState{
		Anchor: c.chargeAnchor, Pointer: c.dragPointer, PullVector: c.dragPull,
		Ready: c.dragReady, ChargeRatio: c.dragRatio,
		Angle: c.dragAngle, Speed: c.dragSpeed,
	}
}

func gameFlightPath(g *game.Flight) render2d.FlightPath {
	samples := make([]render2d.FlightSample, 0, len(g.Samples))
	for _, s := range g.Samples {
		z, psi := 0.0, 0.0
		if s.Z != nil {
			z = *s.Z
		}
		if s.Psi != nil {
			psi = *s.Psi
		}
		samples = append(samples, render2d.FlightSample{T: s.T, X: s.X, Y: s.Y, Z: z, Psi: psi, Pitch: s.Pitch})
	}
	return render2d.FlightPath{Samples: samples, Landed: g.Landed, Distance: g.Distance}
}
