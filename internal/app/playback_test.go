package app

import (
	"math"
	"testing"
)

func TestPlaybackRateAndRange(t *testing.T) {
	p := NewPlayback(DefaultFlyRate)
	p.Start(0)
	if got := p.Elapsed(2500); got != 2.5 {
		t.Fatalf("default rate elapsed = %g", got)
	}
	if err := p.SetRate(E2EFlyRate, 2500); err != nil {
		t.Fatal(err)
	}
	if got := p.Elapsed(2600); got != 3.5 {
		t.Fatalf("rate change lost elapsed time: %g", got)
	}
	for _, bad := range []float64{0, 0.5, 51, math.NaN(), math.Inf(1)} {
		if _, err := NormalizeRate(bad); err == nil {
			t.Errorf("invalid rate accepted: %v", bad)
		}
	}
	if rate, err := NormalizeRate(SlowMotionRate); err != nil || rate != SlowMotionRate {
		t.Fatalf("slow motion rejected: %v %g", err, rate)
	}
}

func TestPlaybackPauseResumeAndDuration(t *testing.T) {
	p := NewPlayback(E2EFlyRate)
	p.Duration = 12
	p.Start(0)
	p.Pause(1000) // 10 s simulated
	if got := p.Elapsed(5000); got != 10 {
		t.Fatalf("paused elapsed = %g", got)
	}
	p.Resume(5000)
	if got := p.Elapsed(5100); got != 11 {
		t.Fatalf("resumed elapsed = %g", got)
	}
	if got := p.Elapsed(9000); got != 12 {
		t.Fatalf("duration clamp = %g", got)
	}
	p.Reset(false)
	if p.Started || p.Paused || p.Rate != E2EFlyRate || p.Elapsed(100) != 0 {
		t.Fatalf("reset failed: %+v", p)
	}
}

func TestPlaybackSlowMotion(t *testing.T) {
	p := NewPlayback(DefaultFlyRate)
	p.Start(0)
	p.SetSlowMotion(true, 1000)
	if p.Rate != SlowMotionRate || p.Elapsed(2000) != 1.4 {
		t.Fatalf("slow motion = %+v, elapsed %g", p, p.Elapsed(2000))
	}
	p.SetSlowMotion(false, 2000)
	if p.Rate != DefaultFlyRate {
		t.Fatalf("restore rate = %g", p.Rate)
	}
}
