package audio

import (
	"testing"
)

func TestSoundEventSequence(t *testing.T) {
	c := New()
	if evs := c.Activate(); len(evs) != 1 || evs[0].Kind != Activate || evs[0].Gain != MasterGain {
		t.Fatalf("activate = %+v", evs)
	}
	fold := c.Fold()
	if len(fold) != 1 || fold[0].Kind != Fold || fold[0].Duration != FoldDuration || fold[0].Frequency != FoldFrequency {
		t.Fatalf("fold = %+v", fold)
	}
	land := c.Land()
	if len(land) != 1 || land[0].Kind != Land || land[0].Duration != LandDuration || land[0].Frequency != LandFrequency {
		t.Fatalf("land = %+v", land)
	}
	wind := c.Wind(14)
	if len(wind) != 1 || wind[0].Kind != Wind || wind[0].Gain != 0.16 || wind[0].Ramp != WindRamp {
		t.Fatalf("wind = %+v", wind)
	}
	mute := c.Toggle()
	if len(mute) != 2 || mute[0].Kind != Mute || mute[1].Kind != Wind || c.Enabled {
		t.Fatalf("mute = %+v", mute)
	}
	for _, events := range [][]Event{c.Fold(), c.Land(), c.Wind(20), c.Activate()} {
		if len(events) != 0 {
			t.Fatalf("muted controller emitted %+v", events)
		}
	}
	unmute := c.Toggle()
	if len(unmute) != 2 || unmute[0].Kind != Unmute || !c.Enabled {
		t.Fatalf("unmute = %+v", unmute)
	}
}

func TestWindGainClamp(t *testing.T) {
	cases := map[float64]float64{
		-5: 0, 0: 0, 14: 0.16, 28: WindMaxGain, 100: WindMaxGain,
	}
	for speed, want := range cases {
		if got := WindGain(speed); got != want {
			t.Errorf("WindGain(%v) = %g, want %g", speed, got, want)
		}
		if evs := c(speed); len(evs) != 1 || evs[0].Gain != want {
			t.Errorf("wind event(%v) = %+v", speed, evs)
		}
	}
}

func c(speed float64) []Event {
	controller := New()
	return controller.Wind(speed)
}
