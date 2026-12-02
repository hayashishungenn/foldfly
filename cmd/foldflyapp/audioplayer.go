//go:build js && wasm

package main

import (
	"math"
	"math/rand"
	"syscall/js"
	"unsafe"

	"foldfly/internal/audio"
	"foldfly/internal/model"
)

// audioPlayer realizes audio.Controller events through the Web Audio API.
// It owns no physics: events are pure data from internal/audio, and every
// call is exception-guarded because sound must never prevent play.
type audioPlayer struct {
	ctl      audio.Controller
	ctx      js.Value
	master   js.Value
	windGain js.Value
	noiseBuf js.Value
	ready    bool
	rand     *rand.Rand
}

func newAudioPlayer() audioPlayer {
	return audioPlayer{ctl: audio.New(), rand: rand.New(rand.NewSource(1))}
}

func (p *audioPlayer) enabled() bool { return p.ctl.Enabled }

func (p *audioPlayer) apply(evs []audio.Event) {
	for _, ev := range evs {
		if !ev.Valid() {
			continue
		}
		p.applyOne(ev)
	}
}

func (p *audioPlayer) now() float64 {
	if !p.ready {
		return 0
	}
	v, ok := safeFloat(func() js.Value { return p.ctx.Get("currentTime") })
	if !ok {
		return 0
	}
	return v
}

func safeFloat(fn func() js.Value) (float64, bool) {
	v, ok := safe(fn)
	if !ok {
		return 0, false
	}
	if v.Type() != js.TypeNumber {
		return 0, false
	}
	return v.Float(), true
}

func applyRamps(param js.Value, now float64, ramps []audio.Ramp) {
	for _, r := range ramps {
		t := now + r.Time
		switch r.Mode {
		case audio.RampSet:
			param.Call("setValueAtTime", r.Value, t)
		case audio.RampExponential:
			param.Call("exponentialRampToValueAtTime", r.Value, t)
		case audio.RampTarget:
			param.Call("setTargetAtTime", r.Value, t, r.Tau)
		}
	}
}

func (p *audioPlayer) applyOne(ev audio.Event) {
	safe(func() js.Value {
		switch ev.Kind {
		case audio.Activate:
			p.activate(ev)
		case audio.Unmute:
			if !p.ready {
				p.build()
			}
			if p.ready {
				p.resume()
				applyRamps(p.master.Get("gain"), p.now(), ev.Ramps)
			}
		case audio.Mute:
			if p.ready {
				applyRamps(p.master.Get("gain"), p.now(), ev.Ramps)
			}
		case audio.Wind:
			if p.ready {
				applyRamps(p.windGain.Get("gain"), p.now(), ev.Ramps)
			}
		case audio.Fold, audio.Land:
			p.burst(ev)
		}
		return js.Undefined()
	})
}

// activate creates the shared context on first use and resumes a suspended
// one afterwards, mirroring sound.activate(). A resume-only event with no
// context yet is a no-op: there is nothing to resume.
func (p *audioPlayer) activate(ev audio.Event) {
	if !p.ready {
		if ev.ResumeOnly {
			return
		}
		p.build()
		if p.ready {
			applyRamps(p.master.Get("gain"), p.now(), ev.Ramps)
		}
		return
	}
	p.resume()
}

func (p *audioPlayer) resume() {
	if state := p.ctx.Get("state"); state.Type() == js.TypeString && state.String() == "suspended" {
		p.ctx.Call("resume")
	}
}

// build creates the context, the master bus and the shared looping wind
// bed. Any failure leaves ready false and the game stays silent.
func (p *audioPlayer) build() {
	ctor := js.Global().Get("AudioContext")
	if !ctor.Truthy() {
		ctor = js.Global().Get("webkitAudioContext")
	}
	if !ctor.Truthy() {
		return
	}
	ctx := ctor.New()
	rate := ctx.Get("sampleRate").Float()
	if rate <= 0 {
		return
	}
	master := ctx.Call("createGain")
	master.Get("gain").Set("value", 0)
	n := int(rate * audio.NoiseBufferSeconds)
	buf := ctx.Call("createBuffer", 1, n, rate)
	data := buf.Call("getChannelData", 0)
	noise := make([]float32, n)
	for i := range noise {
		noise[i] = p.rand.Float32()*2 - 1
	}
	raw := unsafe.Slice((*byte)(unsafe.Pointer(&noise[0])), len(noise)*4)
	view := js.Global().Get("Uint8Array").New(data.Get("buffer"))
	if js.CopyBytesToJS(view, raw) != len(raw) {
		return
	}
	src := ctx.Call("createBufferSource")
	src.Set("buffer", buf)
	src.Set("loop", true)
	filter := ctx.Call("createBiquadFilter")
	filter.Set("type", "lowpass")
	filter.Get("frequency").Set("value", audio.WindLowpass)
	wind := ctx.Call("createGain")
	wind.Get("gain").Set("value", 0)
	src.Call("connect", filter).Call("connect", wind).Call("connect", master).Call("connect", ctx.Get("destination"))
	src.Call("start")
	p.ctx, p.master, p.windGain, p.noiseBuf = ctx, master, wind, buf
	p.ready = true
}

// burst plays a band-passed noise envelope over the shared buffer,
// mirroring sound.noise(). Without a context it stays silent.
func (p *audioPlayer) burst(ev audio.Event) {
	if !p.ready || ev.Noise == nil {
		return
	}
	now := p.now()
	filter := p.ctx.Call("createBiquadFilter")
	filter.Set("type", "bandpass")
	filter.Get("frequency").Set("value", ev.Frequency)
	gain := p.ctx.Call("createGain")
	applyRamps(gain.Get("gain"), now, ev.Ramps)
	src := p.ctx.Call("createBufferSource")
	src.Set("buffer", p.noiseBuf)
	src.Set("loop", true)
	src.Call("connect", filter).Call("connect", gain).Call("connect", p.master)
	src.Call("start", now)
	src.Call("stop", now+ev.Duration+ev.Noise.StopPad)
}

// soundWind feeds airspeed into the wind bed every rendered frame (TS
// drawFlight sound.wind parity); a finished flight silences it.
func (c *controller) soundWind(finished bool, elapsed float64, samples []model.Sample, wind float64) {
	if finished {
		c.sound.apply(c.sound.ctl.Wind(0))
		return
	}
	c.sound.apply(c.sound.ctl.Wind(airSpeedAt(samples, elapsed, wind)))
}

// airSpeedAt mirrors playback.airSpeedAt over solver samples: the ground
// speed minus the headwind component. It duplicates the game/playback
// helper against model.Sample so the wasm app needs no conversion.
func airSpeedAt(samples []model.Sample, elapsed, wind float64) float64 {
	if len(samples) < 2 {
		return 0
	}
	end := 1
	for end < len(samples)-1 && samples[end].T <= elapsed {
		end++
	}
	a, b := samples[end-1], samples[end]
	dt := b.T - a.T
	if dt <= 0 {
		return 0
	}
	return math.Hypot((b.X-a.X)/dt-wind, (b.Y-a.Y)/dt)
}
