package throwcontrol_test

import (
	"math"
	"testing"

	"foldfly/internal/game/throwcontrol"
)

func TestShortDragIsNotAThrow(t *testing.T) {
	res := throwcontrol.MapDragToThrow(
		throwcontrol.Point{X: 120, Y: 420}, throwcontrol.Point{X: 115, Y: 425})
	if res.Ready {
		t.Fatal("drag under 22px must not be ready")
	}
	if res.Angle != 0 || res.Speed != 6 || res.ChargeRatio != 0 {
		t.Fatalf("short drag must park at 0°/6m/s, got %+v", res)
	}
}

func TestStraightBackPullAimsLevelAndFast(t *testing.T) {
	// Pull straight back (-x): full charge, level flight.
	res := throwcontrol.MapDragToThrow(
		throwcontrol.Point{X: 300, Y: 400}, throwcontrol.Point{X: 300 - 210, Y: 400})
	if !res.Ready {
		t.Fatal("full back pull must be ready")
	}
	if res.Angle != 0 {
		t.Fatalf("level pull angle = %v, want 0", res.Angle)
	}
	if res.Speed != 28 {
		t.Fatalf("full charge speed = %v, want 28", res.Speed)
	}
	if res.ChargeRatio != 1 {
		t.Fatalf("charge ratio = %v, want 1", res.ChargeRatio)
	}
}

func TestDownPullRaisesAngle(t *testing.T) {
	// Pull back and down: 45° at equal legs.
	res := throwcontrol.MapDragToThrow(
		throwcontrol.Point{X: 300, Y: 300}, throwcontrol.Point{X: 200, Y: 400})
	if !res.Ready {
		t.Fatal("diagonal pull must be ready")
	}
	if res.Angle != 45 {
		t.Fatalf("angle = %v, want 45", res.Angle)
	}
}

func TestAngleClampedTo75(t *testing.T) {
	// Almost straight down: raw angle exceeds the 75° ceiling.
	res := throwcontrol.MapDragToThrow(
		throwcontrol.Point{X: 300, Y: 300}, throwcontrol.Point{X: 290, Y: 500})
	if res.Angle != 75 {
		t.Fatalf("angle = %v, want clamped 75", res.Angle)
	}
}

func TestForwardDragCancels(t *testing.T) {
	// Dragging right of the anchor (aiming backwards) never releases.
	res := throwcontrol.MapDragToThrow(
		throwcontrol.Point{X: 300, Y: 400}, throwcontrol.Point{X: 420, Y: 400})
	if res.Ready {
		t.Fatal("backward aim must not be ready")
	}
	if res.Angle != 0 {
		t.Fatalf("backward aim angle = %v, want 0", res.Angle)
	}
}

func TestReadyGateBoundary(t *testing.T) {
	anchor := throwcontrol.Point{X: 300, Y: 400}
	// Diagonal pulls keep dragDist above 22px while straddling aimX == 8:
	// aimX == 8 is not enough; anything beyond is.
	if res := throwcontrol.MapDragToThrow(anchor, throwcontrol.Point{X: 292, Y: 421}); res.Ready {
		t.Fatal("aimX == 8 must not be ready")
	}
	if res := throwcontrol.MapDragToThrow(anchor, throwcontrol.Point{X: 291, Y: 421}); !res.Ready {
		t.Fatal("aimX > 8 must be ready")
	}
}

func TestSpeedMappingIsLinear(t *testing.T) {
	anchor := throwcontrol.Point{X: 400, Y: 400}
	// Half charge: dragDist = 22 + (210-22)/2 = 116.
	res := throwcontrol.MapDragToThrow(anchor, throwcontrol.Point{X: 400 - 116, Y: 400})
	if math.Abs(res.ChargeRatio-0.5) > 1e-9 {
		t.Fatalf("charge ratio = %v, want 0.5", res.ChargeRatio)
	}
	if res.Speed != 17 {
		t.Fatalf("half charge speed = %v, want 17", res.Speed)
	}
}

func TestDeterministic(t *testing.T) {
	a, p := throwcontrol.Point{X: 120, Y: 420}, throwcontrol.Point{X: 40, Y: 480}
	first := throwcontrol.MapDragToThrow(a, p)
	for i := 0; i < 10; i++ {
		if second := throwcontrol.MapDragToThrow(a, p); second != first {
			t.Fatalf("non-deterministic mapping: %+v vs %+v", first, second)
		}
	}
}
