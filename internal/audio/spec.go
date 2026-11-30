package audio

import "math"

// RampMode names the Web Audio automation method a bridge should use. The
// strings are stable JSON tokens; this package never touches Web Audio itself.
type RampMode string

const (
	// RampSet is an immediate setValueAtTime.
	RampSet RampMode = "set"
	// RampExponential is an exponentialRampToValueAtTime; targets must be > 0.
	RampExponential RampMode = "exponential"
	// RampTarget is a setTargetAtTime with a time constant (Tau).
	RampTarget RampMode = "target"
)

// Ramp is one scheduled gain change. Time is seconds relative to the start of
// the owning event, so the whole schedule is independent of AudioContext time.
type Ramp struct {
	Mode  RampMode `json:"mode"`
	Value float64  `json:"value"`
	Time  float64  `json:"time"`
	Tau   float64  `json:"tau,omitempty"`
}

// SetRamp schedules an immediate value change at t.
func SetRamp(value, t float64) Ramp {
	return Ramp{Mode: RampSet, Value: value, Time: t}
}

// ExpRamp schedules an exponential approach to a strictly positive value.
func ExpRamp(value, t float64) Ramp {
	return Ramp{Mode: RampExponential, Value: value, Time: t}
}

// TargetRamp schedules a smooth approach with Web Audio's setTargetAtTime time
// constant tau. A target ramp never overshoots and never quite reaches its
// target; that is what makes mute/unmute click-free.
func TargetRamp(value, t, tau float64) Ramp {
	return Ramp{Mode: RampTarget, Value: value, Time: t, Tau: tau}
}

// Valid rejects values Web Audio would refuse (NaN/Inf, negative times, a
// zero-tau setTargetAtTime, or a non-positive exponential target).
func (r Ramp) Valid() bool {
	if !finite(r.Value) || !finite(r.Time) || r.Time < 0 {
		return false
	}
	switch r.Mode {
	case RampSet:
		return r.Tau == 0
	case RampExponential:
		return r.Tau == 0 && r.Value > 0
	case RampTarget:
		return r.Tau > 0 && finite(r.Tau)
	default:
		return false
	}
}

// FilterKind names the BiquadFilter type used by a noise source.
type FilterKind string

const (
	FilterLowpass  FilterKind = "lowpass"
	FilterBandpass FilterKind = "bandpass"
)

// NoiseSpec is the complete, deterministic description of a procedural noise
// source. The bridge allocates the buffer; this package only describes its
// shape, filter, envelope floor and source stop padding.
type NoiseSpec struct {
	BufferSeconds float64    `json:"bufferSeconds"`
	Loop          bool       `json:"loop"`
	Filter        FilterKind `json:"filter"`
	Frequency     float64    `json:"frequency"`
	InitialGain   float64    `json:"initialGain,omitempty"`
	Floor         float64    `json:"floor,omitempty"`
	StopPad       float64    `json:"stopPad,omitempty"`
}

// Valid checks that a spec can be turned into an audible, finite source.
func (n NoiseSpec) Valid() bool {
	if !finite(n.BufferSeconds) || n.BufferSeconds <= 0 || !finite(n.Frequency) || n.Frequency <= 0 {
		return false
	}
	if n.Filter != FilterLowpass && n.Filter != FilterBandpass {
		return false
	}
	if !finite(n.InitialGain) || n.InitialGain < 0 || !finite(n.Floor) || n.Floor < 0 {
		return false
	}
	return finite(n.StopPad) && n.StopPad >= 0
}

// WindNoiseSpec describes the looping low-pass noise bed created on activate
// and shared by every wind update. It starts silent and is ramped by Wind.
func WindNoiseSpec() NoiseSpec {
	return NoiseSpec{
		BufferSeconds: NoiseBufferSeconds,
		Loop:          true,
		Filter:        FilterLowpass,
		Frequency:     WindLowpass,
		InitialGain:   0,
	}
}

// BurstNoiseSpec describes the band-passed noise used by fold and land. The
// source loops over the shared buffer and is stopped after the envelope plus
// a small pad so the final sample is not clipped.
func BurstNoiseSpec(frequency float64) NoiseSpec {
	return NoiseSpec{
		BufferSeconds: NoiseBufferSeconds,
		Loop:          true,
		Filter:        FilterBandpass,
		Frequency:     frequency,
		InitialGain:   NoiseFloor,
		Floor:         NoiseFloor,
		StopPad:       NoiseStopPad,
	}
}

// BurstRamps is the attack/decay envelope of fold and land bursts: start at
// the noise floor, rise exponentially to volume, then fall back to the floor.
// Exponential automation cannot target zero, hence the floor.
func BurstRamps(volume, duration float64) []Ramp {
	return []Ramp{
		SetRamp(NoiseFloor, 0),
		ExpRamp(volume, NoiseAttack),
		ExpRamp(NoiseFloor, duration),
	}
}

// InitialGainRamps is the immediate master-gain set performed on first
// activation.
func InitialGainRamps(value float64) []Ramp {
	return []Ramp{SetRamp(value, 0)}
}

// TargetRamps is the smoothing schedule used for wind, mute and unmute.
func TargetRamps(value, tau float64) []Ramp {
	return []Ramp{TargetRamp(value, 0, tau)}
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
