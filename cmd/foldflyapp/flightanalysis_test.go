//go:build js && wasm

package main

import (
	"math"
	"testing"

	"foldfly/internal/aero"
	"foldfly/internal/game"
	"foldfly/internal/model"
)

// syntheticFlight builds a climb-glide profile: rise to a peak mid-flight,
// then descend. Samples carry recorded velocity channels like the Go
// integrator produces.
func syntheticFlight(peakY, angle float64) (aero.Flight, game.Throw) {
	n := 41
	samples := make([]model.Sample, n)
	for i := 0; i < n; i++ {
		f := float64(i) / float64(n-1)
		y := 1.5 + (peakY-1.5)*math.Sin(math.Pi*f)
		if f > 0.5 {
			y = peakY - (peakY-0.2)*(f-0.5)*2
		}
		x := f * 20
		vy := 0.0
		if i > 0 {
			vy = (y - samples[i-1].Y) / (2 / float64(n-1))
		}
		samples[i] = model.Sample{T: f * 2, X: x, Y: y, VX: 10, VY: vy}
	}
	return aero.Flight{Samples: samples, Distance: 20, Duration: 2, Landed: true},
		game.Throw{Angle: angle, Speed: 12, Wind: 0}
}

func TestTrajectoryPhasesClimbShape(t *testing.T) {
	flight, launch := syntheticFlight(8, 30)
	phases := trajectoryPhases(flight, launch)
	if len(phases) != 3 {
		t.Fatalf("climb flight phases = %d, want 3", len(phases))
	}
	if phases[0].LabelKey == "" || phases[0].SummaryKey == "" {
		t.Fatalf("climb phase missing keys: %+v", phases[0])
	}
	if phases[1].StartTime != phases[0].EndTime || phases[2].StartTime != phases[1].EndTime {
		t.Fatalf("phase boundaries must chain: %+v", phases)
	}
	total := phases[0].DistanceShare + phases[1].DistanceShare + phases[2].DistanceShare
	if math.Abs(total-100) > 35 {
		t.Fatalf("distance shares sum = %v, want ~100 (climb startX=0 baseline)", total)
	}
}

func TestTrajectoryPhasesFlatShape(t *testing.T) {
	flight, launch := syntheticFlight(1.8, 5)
	phases := trajectoryPhases(flight, launch)
	if len(phases) != 2 {
		t.Fatalf("flat flight phases = %d, want 2", len(phases))
	}
	if phases[0].LabelKey != "① 平飞释放过渡段" {
		t.Fatalf("flat first label = %q", phases[0].LabelKey)
	}
}

func TestTrajectoryPhasesShortFlight(t *testing.T) {
	if got := trajectoryPhases(aero.Flight{}, game.Throw{}); got != nil {
		t.Fatalf("empty flight phases = %v, want nil", got)
	}
}
