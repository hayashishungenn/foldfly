// Package audio describes procedural sound events as data. Web Audio is
// implemented by the wasm bridge; this package owns no audio context.
package audio

import "math"

type Kind string

const (
	Activate Kind = "activate"
	Fold     Kind = "fold"
	Land     Kind = "land"
	Wind     Kind = "wind"
	Mute     Kind = "mute"
	Unmute   Kind = "unmute"
)

const (
	MasterGain     = 0.14
	WindMaxGain    = 0.32
	WindSpeedScale = 28.0
	FoldDuration   = 0.18
	FoldFrequency  = 1600.0
	FoldGain       = 0.42
	LandDuration   = 0.12
	LandFrequency  = 350.0
	LandGain       = 0.38
	ToggleRamp     = 0.03
	WindRamp       = 0.08
)

// Event is a deterministic instruction for the audio bridge. Gain is the
// target value, Ramp the smoothing time in seconds.
type Event struct {
	Kind      Kind    `json:"kind"`
	Gain      float64 `json:"gain,omitempty"`
	Frequency float64 `json:"frequency,omitempty"`
	Duration  float64 `json:"duration,omitempty"`
	Ramp      float64 `json:"ramp,omitempty"`
	Speed     float64 `json:"speed,omitempty"`
}

// Controller mirrors src/audio/sound.ts's enabled semantics without holding
// an AudioContext. It returns only events; the bridge may ignore all of them.
type Controller struct {
	Enabled bool `json:"enabled"`
}

func New() Controller { return Controller{Enabled: true} }

func (c *Controller) Activate() []Event {
	if !c.Enabled {
		return nil
	}
	return []Event{{Kind: Activate, Gain: MasterGain}}
}

func (c *Controller) Toggle() []Event {
	c.Enabled = !c.Enabled
	if c.Enabled {
		return []Event{{Kind: Unmute, Gain: MasterGain, Ramp: ToggleRamp}, {Kind: Activate, Gain: MasterGain}}
	}
	return []Event{{Kind: Mute, Gain: 0, Ramp: ToggleRamp}, {Kind: Wind, Gain: 0, Ramp: WindRamp}}
}

// Fold emits a band-passed noise burst when a fold is committed.
func (c *Controller) Fold() []Event {
	if !c.Enabled {
		return nil
	}
	return []Event{{
		Kind: Fold, Duration: FoldDuration, Frequency: FoldFrequency, Gain: FoldGain,
		Ramp: 0.015,
	}}
}

// Land emits the shorter, lower-frequency landing noise burst.
func (c *Controller) Land() []Event {
	if !c.Enabled {
		return nil
	}
	return []Event{{
		Kind: Land, Duration: LandDuration, Frequency: LandFrequency, Gain: LandGain,
		Ramp: 0.015,
	}}
}

// Wind maps airspeed to wind-gain exactly as sound.wind(): clamped at 0 and
// capped at WindMaxGain.
func (c *Controller) Wind(speed float64) []Event {
	if !c.Enabled {
		return nil
	}
	gain := math.Min(WindMaxGain, math.Max(0, speed)/WindSpeedScale*WindMaxGain)
	return []Event{{Kind: Wind, Gain: gain, Speed: speed, Ramp: WindRamp}}
}

// WindGain exposes the same mapping for tests and for non-event callers.
func WindGain(speed float64) float64 {
	return math.Min(WindMaxGain, math.Max(0, speed)/WindSpeedScale*WindMaxGain)
}
