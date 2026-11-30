package app

import (
	"fmt"
	"math"
)

const (
	DefaultFlyRate = 1.0
	// E2EFlyRate is the fly-rate=10 browser gate override (TS sessionStorage).
	E2EFlyRate     = 10.0
	MinFlyRate     = 1.0
	MaxFlyRate     = 50.0
	SlowMotionRate = 0.4
)

// Playback is a pure clock: nowMs is injected by the bridge, never read from
// the system. Rate converts real milliseconds to simulation seconds.
type Playback struct {
	Rate          float64
	NormalRate    float64
	Duration      float64
	StartedAt     float64
	PausedElapsed float64
	Paused        bool
	Started       bool
	HiddenPause   bool
}

func NewPlayback(rate float64) *Playback {
	normalized, err := NormalizeRate(rate)
	if err != nil {
		normalized = DefaultFlyRate
	}
	return &Playback{Rate: normalized, NormalRate: normalized}
}

// NormalizeRate mirrors the TS fly-rate guard: 1..50, plus the explicit
// 0.4x slow-motion replay rate.
func NormalizeRate(rate float64) (float64, error) {
	if rate == SlowMotionRate {
		return SlowMotionRate, nil
	}
	if math.IsNaN(rate) || math.IsInf(rate, 0) || rate < MinFlyRate || rate > MaxFlyRate {
		return 0, fmt.Errorf("fly-rate out of range: %g", rate)
	}
	return rate, nil
}

func (p *Playback) Reset(keepRate bool) {
	if !keepRate {
		p.Rate = p.NormalRate
	}
	p.Started = false
	p.StartedAt = 0
	p.PausedElapsed = 0
	p.Paused = false
	p.HiddenPause = false
}

func (p *Playback) Start(nowMs float64) {
	p.Started = true
	p.StartedAt = nowMs
	p.PausedElapsed = 0
	p.Paused = false
	p.HiddenPause = false
	if p.Rate != SlowMotionRate {
		p.NormalRate = p.Rate
	}
}

// Elapsed returns simulation seconds, clamped to Duration when set.
func (p *Playback) Elapsed(nowMs float64) float64 {
	if !p.Started {
		return 0
	}
	if p.Paused {
		return clampDuration(p.PausedElapsed, p.Duration)
	}
	elapsed := p.PausedElapsed + (nowMs-p.StartedAt)/1000*p.Rate
	if elapsed < 0 {
		elapsed = 0
	}
	return clampDuration(elapsed, p.Duration)
}

func clampDuration(v, duration float64) float64 {
	if duration > 0 && v > duration {
		return duration
	}
	return v
}

func (p *Playback) Pause(nowMs float64) {
	p.PausedElapsed = p.Elapsed(nowMs)
	p.Paused = true
	p.HiddenPause = false
}

func (p *Playback) Resume(nowMs float64) {
	if !p.Paused {
		return
	}
	p.StartedAt = nowMs
	p.Paused = false
	p.HiddenPause = false
}

// SetRate keeps the elapsed time continuous when the rate changes mid-flight.
func (p *Playback) SetRate(rate, nowMs float64) error {
	normalized, err := NormalizeRate(rate)
	if err != nil {
		return err
	}
	if p.Started && !p.Paused {
		p.PausedElapsed = p.Elapsed(nowMs)
		p.StartedAt = nowMs
	}
	p.Rate = normalized
	if normalized != SlowMotionRate {
		p.NormalRate = normalized
	}
	return nil
}

func (p *Playback) SetSlowMotion(on bool, nowMs float64) {
	rate := p.NormalRate
	if on {
		rate = SlowMotionRate
	}
	_ = p.SetRate(rate, nowMs)
}

// SetHidden pauses an active flight when the page is hidden and resumes only
// a pause that was caused by the hide. It reports whether anything changed.
func (p *Playback) SetHidden(hidden bool, nowMs float64) bool {
	if !p.Started {
		return false
	}
	if hidden {
		if p.Paused {
			return false
		}
		p.Pause(nowMs)
		p.HiddenPause = true
		return true
	}
	if !p.HiddenPause {
		return false
	}
	p.Resume(nowMs)
	return true
}
