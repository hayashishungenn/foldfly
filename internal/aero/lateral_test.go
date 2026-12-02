package aero

import (
	"math"
	"testing"

	"foldfly/internal/model"
)

// Lateral parity vectors generated from the frozen TS baseline
// (src/aero/integrator.ts via scripts/probe-lateral.ts, one-off probe):
// suzanne/a4?/100gsm angle 0 speed 28, dart/80 angle 20 speed 8,
// mach5/100 angle 40 speed 28. wind is 0 in all cases.
// Go must reproduce TS within the frozen B-level telemetry threshold
// (maxAbs <= 1e-8); summaries use 1e-9 (observed diffs are ~1e-13).
type lateralCase struct {
	id               string
	gsm              int
	angle, speed     float64
	crosswind        float64
	n                int
	distance         float64
	duration         float64
	height           float64
	landed           bool
	drift            float64
	midT, midX       float64
	midY, midZ       float64
	midPsi, midPhi   float64
	midVZ, midBeta   float64
	midAZ            float64
	lastT, lastX     float64
	lastZ            float64
	lastPsi, lastPhi float64
	lastVZ, lastBeta float64
}

func lateralCases() []lateralCase {
	return []lateralCase{
		{
			id: "suzanne", gsm: 100, angle: 0, speed: 28, crosswind: 3, n: 227,
			distance: 67.17397990052795, duration: 7.492252239296478, height: 1.9009570578787385,
			landed: true, drift: 18.11706880185486,
			midT: 3.7375000000000806, midX: 47.85394809017749, midY: 1.880140463508069, midZ: 8.010835575647919,
			midPsi: -0.06835045884448547, midPhi: 0.00016919825019390898,
			midVZ: 2.624818647316205, midBeta: 0.005969836260438308, midAZ: -0.49826038988117133,
			lastT: 7.492252239296478, lastX: 64.68473849143545, lastZ: 18.11706880185486,
			lastPsi: 0.008484573772775755, lastPhi: -0.00009358300460539593,
			lastVZ: 2.9793042567857277, lastBeta: -0.008235679099670409,
		},
		{
			id: "dart", gsm: 80, angle: 20, speed: 8, crosswind: 2, n: 82,
			distance: 7.953887278628044, duration: 2.6108747125304017, height: 2.6042152528366564,
			landed: true, drift: 4.2137418038327095,
			midT: 1.3041666666666634, midX: 5.2678019253580715, midY: 2.4461867770340855, midZ: 2.0176732484089093,
			midPsi: -0.09938908416077, midPhi: -0.00040832363552522824,
			midVZ: 1.7792984697037024, midBeta: 0.030513433476738315, midAZ: -0.272978883306285,
			lastT: 2.6108747125304017, lastX: 6.746013849063289, lastZ: 4.2137418038327095,
			lastPsi: -0.03948639781589899, lastPhi: 0.0027673210596408076,
			lastVZ: 2.0396619987852875, lastBeta: -0.010907566496666809,
		},
		{
			id: "mach5", gsm: 100, angle: 40, speed: 28, crosswind: 1, n: 186,
			distance: 51.689761657089555, duration: 6.085909661650412, height: 14.830340987381726,
			landed: true, drift: 4.355343019849846,
			midT: 3.037500000000046, midX: 27.445306550321, midY: 13.792912250971694, midZ: 2.190339879744506,
			midPsi: -0.07730200731098204, midPhi: 0.002040871931371873,
			midVZ: 0.8470720977934204, midBeta: -0.0002150205535382176, midAZ: -0.049324864077154265,
			lastT: 6.085909661650412, lastX: 51.50594574751706, lastZ: 4.355343019849846,
			lastPsi: -0.04826795443247947, lastPhi: 0.00021925415421143557,
			lastVZ: 0.6577260621005603, lastBeta: 0.0004555662242584816,
		},
	}
}

func TestSimulateCrosswindMatchesTS(t *testing.T) {
	for _, tc := range lateralCases() {
		a := goldenAero(t, tc.id, tc.gsm)
		f, err := Simulate(a, model.Throw{Angle: tc.angle, Speed: tc.speed, Crosswind: tc.crosswind}, DefaultSimOptions())
		if err != nil {
			t.Fatalf("%s cw=%v: %v", tc.id, tc.crosswind, err)
		}
		if len(f.Samples) != tc.n {
			t.Errorf("%s cw=%v samples %d != TS %d", tc.id, tc.crosswind, len(f.Samples), tc.n)
		}
		for name, pair := range map[string][2]float64{
			"distance": {f.Distance, tc.distance},
			"duration": {f.Duration, tc.duration},
			"height":   {f.Height, tc.height},
			"drift":    {f.Drift, tc.drift},
		} {
			if d := math.Abs(pair[0] - pair[1]); d > 1e-9 {
				t.Errorf("%s cw=%v %s diff %.3g (got %.17g want %.17g)", tc.id, tc.crosswind, name, d, pair[0], pair[1])
			}
		}
		if f.Landed != tc.landed {
			t.Errorf("%s cw=%v landed %v != %v", tc.id, tc.crosswind, f.Landed, tc.landed)
		}
		mid := f.Samples[len(f.Samples)/2]
		last := f.Samples[len(f.Samples)-1]
		check := func(name string, got, want float64) {
			if d := math.Abs(got - want); d > 1e-8 {
				t.Errorf("%s cw=%v %s diff %.3g (got %.17g want %.17g)", tc.id, tc.crosswind, name, d, got, want)
			}
		}
		check("mid.t", mid.T, tc.midT)
		check("mid.x", mid.X, tc.midX)
		check("mid.y", mid.Y, tc.midY)
		check("mid.z", mid.Z, tc.midZ)
		check("mid.psi", mid.Psi, tc.midPsi)
		check("mid.phi", mid.Phi, tc.midPhi)
		check("mid.vz", mid.VZ, tc.midVZ)
		check("mid.beta", mid.Beta, tc.midBeta)
		check("mid.az", mid.AZ, tc.midAZ)
		check("last.t", last.T, tc.lastT)
		check("last.x", last.X, tc.lastX)
		check("last.z", last.Z, tc.lastZ)
		check("last.psi", last.Psi, tc.lastPsi)
		check("last.phi", last.Phi, tc.lastPhi)
		check("last.vz", last.VZ, tc.lastVZ)
		check("last.beta", last.Beta, tc.lastBeta)
	}
}

func TestSimulateCrosswindValidation(t *testing.T) {
	a := goldenAero(t, "dart", 80)
	for _, cw := range []float64{-4, -3, 0, 1, 4} {
		if _, err := Simulate(a, model.Throw{Angle: 20, Speed: 8, Crosswind: cw}, DefaultSimOptions()); err != nil {
			t.Errorf("crosswind %v must simulate, got %v", cw, err)
		}
	}
	for _, cw := range []float64{-4.1, 4.0001, math.NaN(), math.Inf(1), math.Inf(-1)} {
		if _, err := Simulate(a, model.Throw{Angle: 20, Speed: 8, Crosswind: cw}, DefaultSimOptions()); err == nil {
			t.Errorf("crosswind %v must be rejected", cw)
		}
	}
}

func TestSimulateCrosswindSymmetric(t *testing.T) {
	a := goldenAero(t, "suzanne", 100)
	pos, err := Simulate(a, model.Throw{Angle: 0, Speed: 28, Crosswind: 3}, DefaultSimOptions())
	if err != nil {
		t.Fatal(err)
	}
	neg, err := Simulate(a, model.Throw{Angle: 0, Speed: 28, Crosswind: -3}, DefaultSimOptions())
	if err != nil {
		t.Fatal(err)
	}
	if len(pos.Samples) != len(neg.Samples) {
		t.Fatalf("sample counts %d != %d", len(pos.Samples), len(neg.Samples))
	}
	for _, tc := range [][3]float64{
		{pos.Distance, neg.Distance, 1e-12},
		{pos.Duration, neg.Duration, 1e-12},
		{pos.Height, neg.Height, 1e-12},
	} {
		if d := math.Abs(tc[0] - tc[1]); d > tc[2] {
			t.Errorf("symmetric summary diff %.3g", d)
		}
	}
	for i := range pos.Samples {
		p, n := pos.Samples[i], neg.Samples[i]
		if d := math.Abs(p.X-n.X) + math.Abs(p.Y-n.Y) + math.Abs(p.VX-n.VX) + math.Abs(p.VY-n.VY); d > 1e-9 {
			t.Fatalf("sample %d longitudinal not mirrored: %.3g", i, d)
		}
		if d := math.Abs(p.Z+n.Z) + math.Abs(p.Psi+n.Psi) + math.Abs(p.Phi+n.Phi) + math.Abs(p.VZ+n.VZ); d > 1e-9 {
			t.Fatalf("sample %d lateral not antisymmetric: %.3g", i, d)
		}
	}
}

func TestSimulateCrosswindDeterministic(t *testing.T) {
	a := goldenAero(t, "mach5", 100)
	in := model.Throw{Angle: 40, Speed: 28, Wind: 1, Crosswind: -2}
	f1, err := Simulate(a, in, DefaultSimOptions())
	if err != nil {
		t.Fatal(err)
	}
	f2, err := Simulate(a, in, DefaultSimOptions())
	if err != nil {
		t.Fatal(err)
	}
	if f1.Distance != f2.Distance || f1.Duration != f2.Duration || f1.Drift != f2.Drift || len(f1.Samples) != len(f2.Samples) {
		t.Fatal("same input must give bit-identical flight")
	}
	for i := range f1.Samples {
		p, q := f1.Samples[i], f2.Samples[i]
		if p != q {
			t.Fatalf("sample %d not bit-identical", i)
		}
	}
}
