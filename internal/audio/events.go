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

// Baseline parameters mirrored from src/audio/sound.ts.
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

// Noise envelope, source and routing constants mirrored from sound.ts.
const (
	NoiseFloor         = 0.001
	NoiseAttack        = 0.015
	NoiseStopPad       = 0.01
	NoiseBufferSeconds = 2.0
	WindLowpass        = 700.0

	BusMaster = "master"
	BusWind   = "wind"
)

// Event is a deterministic instruction for the audio bridge. Gain is the
// target value, Ramp the smoothing time in seconds. Ramps carries the same
// automation as an explicit, context-time-independent schedule; Noise carries
// the source configuration when an event needs (or configures) a noise source.
type Event struct {
	Kind       Kind       `json:"kind"`
	Gain       float64    `json:"gain,omitempty"`
	Frequency  float64    `json:"frequency,omitempty"`
	Duration   float64    `json:"duration,omitempty"`
	Ramp       float64    `json:"ramp,omitempty"`
	Speed      float64    `json:"speed,omitempty"`
	Bus        string     `json:"bus,omitempty"`
	Stop       float64    `json:"stop,omitempty"`
	ResumeOnly bool       `json:"resumeOnly,omitempty"`
	Ramps      []Ramp     `json:"ramps,omitempty"`
	Noise      *NoiseSpec `json:"noise,omitempty"`
}

// Valid checks that the bridge can apply every field without producing an
// invalid Web Audio automation call.
func (e Event) Valid() bool {
	if !knownKind(e.Kind) || !finite(e.Gain) || !finite(e.Frequency) ||
		!finite(e.Duration) || !finite(e.Ramp) || !finite(e.Speed) ||
		!finite(e.Stop) || e.Duration < 0 || e.Ramp < 0 || e.Stop < 0 {
		return false
	}
	switch e.Bus {
	case "", BusMaster, BusWind:
	default:
		return false
	}
	if e.Noise != nil && !e.Noise.Valid() {
		return false
	}
	for _, r := range e.Ramps {
		if !r.Valid() {
			return false
		}
	}
	return true
}

func knownKind(k Kind) bool {
	switch k {
	case Activate, Fold, Land, Wind, Mute, Unmute:
		return true
	default:
		return false
	}
}

func activateEvent(resumeOnly bool) Event {
	e := Event{Kind: Activate, Bus: BusMaster, ResumeOnly: resumeOnly}
	if resumeOnly {
		// No gain target: the preceding Unmute ramp owns the master gain.
		return e
	}
	// First activation builds the shared looping wind bed and sets master.
	noise := WindNoiseSpec()
	e.Gain = MasterGain
	e.Ramps = InitialGainRamps(MasterGain)
	e.Noise = &noise
	return e
}

func burstEvent(kind Kind, frequency, duration, gain float64) Event {
	noise := BurstNoiseSpec(frequency)
	return Event{
		Kind: kind, Gain: gain, Frequency: frequency, Duration: duration,
		Ramp: NoiseAttack, Stop: duration + NoiseStopPad, Bus: BusMaster,
		Ramps: BurstRamps(gain, duration), Noise: &noise,
	}
}

func windEvent(gain, speed float64) Event {
	noise := WindNoiseSpec()
	return Event{
		Kind: Wind, Gain: gain, Speed: speed, Ramp: WindRamp, Bus: BusWind,
		Ramps: TargetRamps(gain, WindRamp), Noise: &noise,
	}
}

// Controller mirrors src/audio/sound.ts's enabled semantics without holding
// an AudioContext. It returns only events; the bridge may ignore all of them.
type Controller struct {
	Enabled bool `json:"enabled"`
}

func New() Controller { return Controller{Enabled: true} }

// Activate asks the bridge to create/resume the context. The first call also
// describes the master gain and the shared low-pass wind noise source.
func (c *Controller) Activate() []Event {
	if !c.Enabled {
		return nil
	}
	return []Event{activateEvent(false)}
}

// Toggle smoothly ramps the master and wind gains to zero when muting, and
// ramps the master back before asking the bridge to resume on unmute. The
// Activate emitted after unmute is resume-only: it must not re-apply the
// master gain and short-circuit the ramp.
func (c *Controller) Toggle() []Event {
	c.Enabled = !c.Enabled
	if c.Enabled {
		return []Event{
			{Kind: Unmute, Gain: MasterGain, Ramp: ToggleRamp, Bus: BusMaster, Ramps: TargetRamps(MasterGain, ToggleRamp)},
			activateEvent(true),
		}
	}
	return []Event{
		{Kind: Mute, Gain: 0, Ramp: ToggleRamp, Bus: BusMaster, Ramps: TargetRamps(0, ToggleRamp)},
		windEvent(0, 0),
	}
}

// Fold emits a band-passed noise burst when a fold is committed.
func (c *Controller) Fold() []Event {
	if !c.Enabled {
		return nil
	}
	return []Event{burstEvent(Fold, FoldFrequency, FoldDuration, FoldGain)}
}

// Land emits the shorter, lower-frequency landing noise burst.
func (c *Controller) Land() []Event {
	if !c.Enabled {
		return nil
	}
	return []Event{burstEvent(Land, LandFrequency, LandDuration, LandGain)}
}

// Wind maps airspeed to wind-gain exactly as sound.wind(): clamped at 0 and
// capped at WindMaxGain. Non-finite speeds are treated as zero so the bridge
// never receives an invalid AudioParam value.
func (c *Controller) Wind(speed float64) []Event {
	if !c.Enabled {
		return nil
	}
	if !finite(speed) {
		speed = 0
	}
	return []Event{windEvent(WindGain(speed), speed)}
}

// WindGain exposes the same mapping for tests and for non-event callers.
func WindGain(speed float64) float64 {
	if !finite(speed) {
		return 0
	}
	return math.Min(WindMaxGain, math.Max(0, speed)/WindSpeedScale*WindMaxGain)
}
