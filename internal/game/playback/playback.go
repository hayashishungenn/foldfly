// Package playback interpolates injected flight telemetry; it never imports
// or recomputes the aero engine.
package playback

import (
	"math"

	"foldfly/internal/game"
)

// Frame is the interpolated sample returned for a playback time.
type Frame struct {
	Sample   game.Sample
	Finished bool
	Height   float64
}

// upperIndex returns the index of the last sample with t <= time, or -1.
func upperIndex(samples []game.Sample, t float64) int {
	lo, hi := 0, len(samples)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if samples[mid].T <= t {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo - 1
}

func lowerIndex(samples []game.Sample, t float64) int {
	lo, hi := 0, len(samples)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if samples[mid].T < t {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo
}

// Playback interpolates one frame and reports the highest altitude so far.
func Playback(flight game.Flight, time float64) Frame {
	if len(flight.Samples) == 0 {
		return Frame{Finished: true, Height: flight.Height}
	}
	t := math.Max(0, math.Min(time, flight.Duration))
	last := upperIndex(flight.Samples, t)
	end := len(flight.Samples) - 1
	if last+1 > 0 && last+1 < end {
		end = last + 1
	}
	if end < 0 {
		end = 0
	}
	aIdx := last
	if aIdx < 0 {
		aIdx = 0
	}
	a, b := flight.Samples[aIdx], flight.Samples[end]
	u := 0.0
	if b.T != a.T {
		u = (t - a.T) / (b.T - a.T)
	}
	sample := game.Sample{
		T: t, X: a.X + (b.X-a.X)*u, Y: a.Y + (b.Y-a.Y)*u,
		Pitch: a.Pitch + (b.Pitch-a.Pitch)*u,
	}
	if a.Z != nil || b.Z != nil {
		start, finish := 0.0, 0.0
		if a.Z != nil {
			start = *a.Z
		}
		if b.Z != nil {
			finish = *b.Z
		}
		z := start + (finish-start)*u
		sample.Z = &z
	}
	finished := t >= flight.Duration
	height := flight.Height
	if !finished {
		maxY := -math.Inf(1)
		for i := 0; i <= last && i < len(flight.Samples); i++ {
			if flight.Samples[i].Y > maxY {
				maxY = flight.Samples[i].Y
			}
		}
		if sample.Y > maxY {
			maxY = sample.Y
		}
		height = maxY
	}
	return Frame{Sample: sample, Finished: finished, Height: height}
}

// AirSpeedAt estimates air-relative speed from neighbouring samples.
func AirSpeedAt(samples []game.Sample, time float64, wind float64) float64 {
	if len(samples) < 2 {
		return 0
	}
	end := lowerIndex(samples, time)
	if end < 1 {
		end = 1
	}
	if end > len(samples)-1 {
		end = len(samples) - 1
	}
	a, b := samples[end-1], samples[end]
	dt := b.T - a.T
	if dt <= 0 {
		return 0
	}
	return math.Hypot((b.X-a.X)/dt-wind, (b.Y-a.Y)/dt)
}
