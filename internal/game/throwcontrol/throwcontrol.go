// Package throwcontrol maps a slingshot pull-back drag into launch
// parameters. It is a pure port of src/game/throw-control.ts
// (mapDragToThrow): canvas geometry in, clamped angle/speed out. It never
// touches the DOM, so it stays unit-testable; the wasm bridge feeds it
// pointer coordinates and renders the returned charge state.
package throwcontrol

import "math"

// Bounds mirrors THROW_BOUNDS: canvas pixels for the drag, degrees and m/s
// for the launch. Values are frozen by TS parity, not tuned.
const (
	MinAngle = 0.0
	MaxAngle = 75.0
	MinSpeed = 6.0
	MaxSpeed = 28.0

	MinDragPx = 22.0
	MaxDragPx = 210.0
)

// Point is a 960x600 canvas coordinate (+x right, +y down).
type Point struct {
	X, Y float64
}

// Result is the drag resolution for one pointer position.
type Result struct {
	Angle       float64
	Speed       float64
	ChargeRatio float64
	Ready       bool
	DragDist    float64
	PullVector  Point
}

func clamp(v, min, max float64) float64 {
	return math.Min(max, math.Max(min, v))
}

// MapDragToThrow resolves a drag from anchor to pointer. Pull back (-x) and
// down (+y) to aim forward and upward; a drag shorter than MinDragPx is not
// a throw. Only forward-aiming pulls release; anything else parks at 0°.
func MapDragToThrow(anchor, pointer Point) Result {
	pullX := pointer.X - anchor.X
	pullY := pointer.Y - anchor.Y
	// Aim forward (+x) and upward (+y in world space).
	aimX := -pullX
	aimY := pullY
	dragDist := math.Hypot(aimX, aimY)

	if dragDist < MinDragPx {
		return Result{
			Angle: 0, Speed: MinSpeed, ChargeRatio: 0,
			Ready: false, DragDist: dragDist, PullVector: Point{X: pullX, Y: pullY},
		}
	}

	// Only forward-aiming pulls count: dragging right of the anchor clamps
	// to horizontal or cancels the throw.
	forwardAimX := math.Max(1e-3, aimX)
	rawAngle := 0.0
	if aimX > -12 {
		rawAngle = math.Atan2(math.Max(0, aimY), forwardAimX) * 180 / math.Pi
	}
	angle := math.Round(clamp(rawAngle, MinAngle, MaxAngle))

	chargeRatio := clamp((dragDist-MinDragPx)/(MaxDragPx-MinDragPx), 0, 1)
	speed := math.Round(clamp(MinSpeed+chargeRatio*(MaxSpeed-MinSpeed), MinSpeed, MaxSpeed))

	return Result{
		Angle: angle, Speed: speed, ChargeRatio: chargeRatio,
		Ready: aimX > 8, DragDist: dragDist, PullVector: Point{X: pullX, Y: pullY},
	}
}
