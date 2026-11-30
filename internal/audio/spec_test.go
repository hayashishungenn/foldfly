package audio

import (
	"math"
	"testing"
)

func TestNoiseSpecsMatchSoundBaseline(t *testing.T) {
	wind := WindNoiseSpec()
	if wind.BufferSeconds != 2 || !wind.Loop || wind.Filter != FilterLowpass ||
		wind.Frequency != 700 || wind.InitialGain != 0 || !wind.Valid() {
		t.Fatalf("wind noise spec = %+v", wind)
	}
	fold := BurstNoiseSpec(FoldFrequency)
	if fold.BufferSeconds != 2 || !fold.Loop || fold.Filter != FilterBandpass ||
		fold.Frequency != 1600 || fold.InitialGain != NoiseFloor ||
		fold.Floor != NoiseFloor || fold.StopPad != NoiseStopPad || !fold.Valid() {
		t.Fatalf("fold noise spec = %+v", fold)
	}
	land := BurstNoiseSpec(LandFrequency)
	if land.Frequency != 350 || land.Filter != FilterBandpass || !land.Valid() {
		t.Fatalf("land noise spec = %+v", land)
	}
	if BurstNoiseSpec(-1).Valid() || BurstNoiseSpec(math.NaN()).Valid() {
		t.Fatal("invalid burst frequency accepted")
	}
}

func TestBurstRampSchedule(t *testing.T) {
	ramps := BurstRamps(FoldGain, FoldDuration)
	want := []Ramp{
		{Mode: RampSet, Value: NoiseFloor, Time: 0},
		{Mode: RampExponential, Value: FoldGain, Time: NoiseAttack},
		{Mode: RampExponential, Value: NoiseFloor, Time: FoldDuration},
	}
	if len(ramps) != len(want) {
		t.Fatalf("burst ramps = %+v", ramps)
	}
	for i := range want {
		if ramps[i] != want[i] || !ramps[i].Valid() {
			t.Errorf("ramp[%d] = %+v, want %+v", i, ramps[i], want[i])
		}
	}
	// The exponential envelope can never reach zero, hence the floor.
	if NoiseFloor <= 0 || NoiseAttack <= 0 || NoiseAttack >= FoldDuration {
		t.Fatalf("invalid envelope constants: floor=%g attack=%g duration=%g", NoiseFloor, NoiseAttack, FoldDuration)
	}
}

func TestTargetAndInitialRamps(t *testing.T) {
	initial := InitialGainRamps(MasterGain)
	if len(initial) != 1 || initial[0] != (Ramp{Mode: RampSet, Value: MasterGain, Time: 0}) {
		t.Fatalf("initial ramps = %+v", initial)
	}
	for _, tc := range []struct {
		value, tau float64
	}{
		{MasterGain, ToggleRamp},
		{0, ToggleRamp},
		{WindMaxGain, WindRamp},
		{0, WindRamp},
	} {
		ramps := TargetRamps(tc.value, tc.tau)
		want := Ramp{Mode: RampTarget, Value: tc.value, Time: 0, Tau: tc.tau}
		if len(ramps) != 1 || ramps[0] != want || !ramps[0].Valid() {
			t.Errorf("TargetRamps(%g, %g) = %+v, want %+v", tc.value, tc.tau, ramps, want)
		}
	}
}

func TestRampValidity(t *testing.T) {
	valid := []Ramp{
		{Mode: RampSet, Value: 0, Time: 0},
		{Mode: RampExponential, Value: 0.001, Time: 0.015},
		{Mode: RampTarget, Value: 0, Time: 0, Tau: 0.03},
	}
	for _, r := range valid {
		if !r.Valid() {
			t.Errorf("valid ramp rejected: %+v", r)
		}
	}
	invalid := []Ramp{
		{},
		{Mode: "unknown", Value: 1},
		{Mode: RampSet, Value: math.NaN()},
		{Mode: RampSet, Value: math.Inf(1)},
		{Mode: RampSet, Value: 1, Time: -1},
		{Mode: RampExponential, Value: 0},
		{Mode: RampExponential, Value: -0.1},
		{Mode: RampTarget, Value: 1, Tau: 0},
		{Mode: RampTarget, Value: 1, Tau: math.NaN()},
		{Mode: RampSet, Value: 1, Tau: 0.03},
	}
	for _, r := range invalid {
		if r.Valid() {
			t.Errorf("invalid ramp accepted: %+v", r)
		}
	}
}

func TestNoiseSpecValidity(t *testing.T) {
	invalid := []NoiseSpec{
		{},
		{BufferSeconds: 0, Loop: true, Filter: FilterLowpass, Frequency: 700},
		{BufferSeconds: 2, Loop: true, Filter: FilterLowpass, Frequency: -1},
		{BufferSeconds: 2, Loop: true, Filter: FilterLowpass, Frequency: math.NaN()},
		{BufferSeconds: 2, Loop: true, Filter: "highpass", Frequency: 700},
		{BufferSeconds: 2, Loop: true, Filter: FilterLowpass, Frequency: 700, InitialGain: -1},
		{BufferSeconds: 2, Loop: true, Filter: FilterLowpass, Frequency: 700, Floor: -1},
		{BufferSeconds: 2, Loop: true, Filter: FilterLowpass, Frequency: 700, StopPad: -1},
		{BufferSeconds: 2, Loop: true, Filter: FilterLowpass, Frequency: 700, StopPad: math.Inf(1)},
	}
	for _, n := range invalid {
		if n.Valid() {
			t.Errorf("invalid noise spec accepted: %+v", n)
		}
	}
}
