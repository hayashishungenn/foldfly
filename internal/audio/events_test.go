package audio

import (
	"encoding/json"
	"math"
	"os"
	"reflect"
	"strings"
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

func TestEventDescriptors(t *testing.T) {
	controller := New()

	activate := controller.Activate()[0]
	if activate.Kind != Activate || activate.Bus != BusMaster || activate.ResumeOnly || !activate.Valid() {
		t.Fatalf("activate descriptor = %+v", activate)
	}
	if activate.Noise == nil || *activate.Noise != WindNoiseSpec() {
		t.Fatalf("activate noise = %+v", activate.Noise)
	}
	if len(activate.Ramps) != 1 || activate.Ramps[0] != (Ramp{Mode: RampSet, Value: MasterGain, Time: 0}) {
		t.Fatalf("activate ramps = %+v", activate.Ramps)
	}

	for _, tc := range []struct {
		kind      Kind
		frequency float64
		duration  float64
		gain      float64
	}{
		{Fold, FoldFrequency, FoldDuration, FoldGain},
		{Land, LandFrequency, LandDuration, LandGain},
	} {
		events := map[Kind][]Event{Fold: controller.Fold(), Land: controller.Land()}[tc.kind]
		if len(events) != 1 {
			t.Fatalf("%s events = %+v", tc.kind, events)
		}
		ev := events[0]
		if ev.Kind != tc.kind || ev.Frequency != tc.frequency || ev.Duration != tc.duration ||
			ev.Gain != tc.gain || ev.Ramp != NoiseAttack || ev.Bus != BusMaster ||
			ev.Stop != tc.duration+NoiseStopPad || !ev.Valid() {
			t.Fatalf("%s descriptor = %+v", tc.kind, ev)
		}
		if ev.Noise == nil || *ev.Noise != BurstNoiseSpec(tc.frequency) {
			t.Fatalf("%s noise = %+v", tc.kind, ev.Noise)
		}
		if !reflect.DeepEqual(ev.Ramps, BurstRamps(tc.gain, tc.duration)) {
			t.Fatalf("%s ramps = %+v", tc.kind, ev.Ramps)
		}
	}

	wind := controller.Wind(14)[0]
	if wind.Kind != Wind || wind.Speed != 14 || wind.Bus != BusWind || wind.Ramp != WindRamp || !wind.Valid() {
		t.Fatalf("wind descriptor = %+v", wind)
	}
	if wind.Noise == nil || *wind.Noise != WindNoiseSpec() {
		t.Fatalf("wind noise = %+v", wind.Noise)
	}
	if !reflect.DeepEqual(wind.Ramps, TargetRamps(0.16, WindRamp)) {
		t.Fatalf("wind ramps = %+v", wind.Ramps)
	}
}

func TestSmoothMuteSwitch(t *testing.T) {
	controller := New()
	controller.Activate()

	mute := controller.Toggle()
	if len(mute) != 2 || !mute[0].Valid() || !mute[1].Valid() {
		t.Fatalf("mute = %+v", mute)
	}
	if mute[0].Kind != Mute || mute[0].Bus != BusMaster || mute[0].Gain != 0 ||
		!reflect.DeepEqual(mute[0].Ramps, TargetRamps(0, ToggleRamp)) {
		t.Fatalf("mute master = %+v", mute[0])
	}
	if mute[1].Kind != Wind || mute[1].Gain != 0 || mute[1].Ramp != WindRamp ||
		!reflect.DeepEqual(mute[1].Ramps, TargetRamps(0, WindRamp)) {
		t.Fatalf("mute wind = %+v", mute[1])
	}

	unmute := controller.Toggle()
	if len(unmute) != 2 || !unmute[0].Valid() || !unmute[1].Valid() {
		t.Fatalf("unmute = %+v", unmute)
	}
	if unmute[0].Kind != Unmute || !reflect.DeepEqual(unmute[0].Ramps, TargetRamps(MasterGain, ToggleRamp)) {
		t.Fatalf("unmute master = %+v", unmute[0])
	}
	// Resuming must not re-apply master gain and cut short the unmute ramp.
	if unmute[1].Kind != Activate || !unmute[1].ResumeOnly || unmute[1].Gain != 0 ||
		unmute[1].Noise != nil || len(unmute[1].Ramps) != 0 {
		t.Fatalf("unmute resume = %+v", unmute[1])
	}
}

func TestWindNonFiniteSpeed(t *testing.T) {
	for _, speed := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		controller := New()
		events := controller.Wind(speed)
		if len(events) != 1 || events[0].Gain != 0 || events[0].Speed != 0 || !events[0].Valid() {
			t.Fatalf("Wind(%v) = %+v", speed, events)
		}
	}
}

func TestEventJSONRoundTrip(t *testing.T) {
	controller := New()
	groups := [][]Event{
		controller.Activate(), controller.Fold(), controller.Land(),
		controller.Wind(20), controller.Wind(-4),
		controller.Toggle(), controller.Toggle(),
	}
	for _, events := range groups {
		for _, ev := range events {
			if !ev.Valid() {
				t.Fatalf("invalid event: %+v", ev)
			}
			encoded, err := json.Marshal(ev)
			if err != nil {
				t.Fatalf("marshal %+v: %v", ev, err)
			}
			var decoded Event
			if err := json.Unmarshal(encoded, &decoded); err != nil {
				t.Fatalf("unmarshal %s: %v", encoded, err)
			}
			if !reflect.DeepEqual(decoded, ev) {
				t.Fatalf("round trip mismatch: %s -> %+v", encoded, decoded)
			}
		}
	}
}

func TestAudioPackageHasNoWebAudioImports(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	forbidden := []string{`"syscall/js"`, `"foldfly/internal/platform/js"`, `"foldfly/internal/render2d"`, "js.Value"}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		body, err := os.ReadFile(entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, token := range forbidden {
			if strings.Contains(string(body), token) {
				t.Errorf("%s contains forbidden %s", entry.Name(), token)
			}
		}
	}
}
