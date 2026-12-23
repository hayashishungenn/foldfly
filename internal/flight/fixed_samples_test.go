package flight

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"foldfly/internal/aero"
	"foldfly/internal/fold"
	"foldfly/internal/model"
	"foldfly/internal/paper"
	"foldfly/internal/paperdata"
)

// These tests record the current fixed-sample behavior. They are a regression
// guard and cross-entry reference, not an independent physical oracle; the
// physical invariants live in the aero package tests.

type fixedOffset struct {
	AX float64 `json:"ax"`
	AY float64 `json:"ay"`
	BX float64 `json:"bx"`
	BY float64 `json:"by"`
}

type fixedSample struct {
	ID          string                 `json:"id"`
	Plane       string                 `json:"plane"`
	Paper       string                 `json:"paper"`
	GSM         float64                `json:"gsm"`
	Grade       string                 `json:"grade"`
	Adjustments map[string]fixedOffset `json:"adjustments"`
	Angle       float64                `json:"angle"`
	Speed       float64                `json:"speed"`
	Wind        float64                `json:"wind"`
	Crosswind   float64                `json:"crosswind"`
}

type fixedBaseline struct {
	ID            string           `json:"id"`
	OK            bool             `json:"ok"`
	Digest        string           `json:"digest"`
	Distance      float64          `json:"distance"`
	Duration      float64          `json:"duration"`
	Height        float64          `json:"height"`
	Drift         float64          `json:"drift"`
	Landed        bool             `json:"landed"`
	SampleCount   int              `json:"sampleCount"`
	SamplesDigest string           `json:"samplesDigest"`
	Samples       []baselineSample `json:"samples"`
}

// baselineSample is one frozen trajectory frame from baseline-go.json (the 19
// legacy projected fields recorded on win32/amd64 + go1.27.4).
type baselineSample struct {
	T        float64 `json:"t"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Pitch    float64 `json:"pitch"`
	Z        float64 `json:"z"`
	Psi      float64 `json:"psi"`
	Phi      float64 `json:"phi"`
	VX       float64 `json:"vx"`
	VY       float64 `json:"vy"`
	VZ       float64 `json:"vz"`
	Alpha    float64 `json:"alpha"`
	Beta     float64 `json:"beta"`
	AirSpeed float64 `json:"airSpeed"`
	Q        float64 `json:"q"`
	CL       float64 `json:"cl"`
	CD       float64 `json:"cd"`
	AX       float64 `json:"ax"`
	AY       float64 `json:"ay"`
	AZ       float64 `json:"az"`
}

// SampleFieldTolerance is the project's frozen cross-implementation band. The
// recording-platform exact sample SHA digest is only reproducible with the
// exact V8/Go/math assembly combination that generated baseline-go.json
// (go1.27.4 windows/amd64). On every other platform the same frozen full
// trajectories are gated field by field at this band instead.
const SampleFieldTolerance = 1e-8

// isRecordingPlatform reports whether this build matches the platform that
// recorded tests/fixed-samples/baseline-go.json (docs/GO-REWRITE-PLAN.md).
func isRecordingPlatform() bool {
	return runtime.GOOS == "windows" && runtime.GOARCH == "amd64"
}

func sampleDiffs(a model.Sample, b baselineSample) [19][3]interface{} {
	return [19][3]interface{}{
		{"t", a.T, b.T}, {"x", a.X, b.X}, {"y", a.Y, b.Y}, {"pitch", a.Pitch, b.Pitch},
		{"z", a.Z, b.Z}, {"psi", a.Psi, b.Psi}, {"phi", a.Phi, b.Phi},
		{"vx", a.VX, b.VX}, {"vy", a.VY, b.VY}, {"vz", a.VZ, b.VZ},
		{"alpha", a.Alpha, b.Alpha}, {"beta", a.Beta, b.Beta}, {"airSpeed", a.AirSpeed, b.AirSpeed},
		{"q", a.Q, b.Q}, {"cl", a.CL, b.CL}, {"cd", a.CD, b.CD},
		{"ax", a.AX, b.AX}, {"ay", a.AY, b.AY}, {"az", a.AZ, b.AZ},
	}
}

func loadJSON(t *testing.T, name string, target any) {
	t.Helper()
	path := filepath.Join("..", "..", "tests", "fixed-samples", name)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if err := json.Unmarshal(raw, target); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
}

func TestFixedSamplesMatchRecordedBaseline(t *testing.T) {
	var spec struct {
		Samples []fixedSample `json:"samples"`
	}
	loadJSON(t, "samples.json", &spec)
	var baseline struct {
		Samples []fixedBaseline `json:"samples"`
	}
	loadJSON(t, "baseline-go.json", &baseline)
	byID := make(map[string]fixedBaseline, len(baseline.Samples))
	for _, b := range baseline.Samples {
		byID[b.ID] = b
	}
	programs, err := fold.AllPlaneSteps()
	if err != nil {
		t.Fatal(err)
	}
	// Cross-platform gate accumulators (all cases share the frozen 1e-8 band).
	fieldSamples := 0
	fieldMax := 0.0
	fieldWorst := ""
	exactHashMatches := 0
	for _, s := range spec.Samples {
		t.Run(s.ID, func(t *testing.T) {
			want, ok := byID[s.ID]
			if !ok {
				t.Fatalf("no recorded baseline for %s", s.ID)
			}
			steps, ok := programs[s.Plane]
			if !ok || len(steps) == 0 {
				t.Fatalf("unknown plane %q", s.Plane)
			}
			if len(s.Adjustments) > 0 {
				adj := make(fold.Adjustments, len(s.Adjustments))
				for key, off := range s.Adjustments {
					adj[key] = fold.CreaseOffset{AX: off.AX, AY: off.AY, BX: off.BX, BY: off.BY}
				}
				steps = fold.AdjustProgram(steps, adj)
			}
			sheetPaper, ok := paperdata.PaperByID(s.Paper)
			if !ok {
				t.Fatalf("unknown paper %q", s.Paper)
			}
			state, err := fold.Replay(fold.Sheet{Width: sheetPaper.Width, Height: sheetPaper.Height}, len(steps), steps)
			if err != nil {
				t.Fatal(err)
			}
			grade := s.Grade
			if grade == "" {
				grade = string(paper.GradeCopy)
			}
			shapeKeep, err := paper.ShapeKeepForGrade(paper.GradeID(grade))
			if err != nil {
				t.Fatal(err)
			}
			req := Request{
				Geometry: state, GSM: s.GSM, ShapeKeep: shapeKeep,
				Throw: model.Throw{Angle: s.Angle, Speed: s.Speed, Wind: s.Wind, Crosswind: s.Crosswind},
				Model: aero.ModelLegacyV7,
			}
			if got := req.Digest(); got != want.Digest {
				t.Fatalf("request digest changed: got %s want %s", got, want.Digest)
			}
			got, err := Simulate(req)
			if err != nil {
				t.Fatal(err)
			}
			const tol = 1e-8
			if math.Abs(got.Distance-want.Distance) > tol ||
				math.Abs(got.Duration-want.Duration) > tol ||
				math.Abs(got.Height-want.Height) > tol ||
				math.Abs(got.Drift-want.Drift) > tol {
				t.Fatalf("summary drifted: got %+v want %+v", got, want)
			}
			if got.Landed != want.Landed || len(got.Samples) != want.SampleCount {
				t.Fatalf("landed/sample count drifted: landed=%v samples=%d want landed=%v samples=%d",
					got.Landed, len(got.Samples), want.Landed, want.SampleCount)
			}
			// Frozen full trajectories (all 66 cases carry 19-field samples):
			// every sample, every field, finite, within the frozen 1e-8 band.
			// This gate runs on every platform, so a real physics regression
			// cannot hide behind the platform-pinned serialized hash.
			if len(want.Samples) == 0 {
				t.Fatalf("frozen baseline lacks full trajectory samples for %s", s.ID)
			}
			if len(got.Samples) != len(want.Samples) {
				t.Fatalf("sample count %d != frozen %d", len(got.Samples), len(want.Samples))
			}
			for i, gs := range got.Samples {
				ws := want.Samples[i]
				for _, triple := range sampleDiffs(gs, ws) {
					name := triple[0].(string)
					gv, wv := triple[1].(float64), triple[2].(float64)
					if math.IsNaN(gv) || math.IsInf(gv, 0) {
						t.Fatalf("sample %d field %s non-finite: %v", i, name, gv)
					}
					if math.IsNaN(wv) || math.IsInf(wv, 0) {
						t.Fatalf("frozen sample %d field %s non-finite: %v", i, name, wv)
					}
					d := math.Abs(gv - wv)
					if d > fieldMax {
						fieldMax = d
						fieldWorst = fmt.Sprintf("%s.samples[%d].%s", s.ID, i, name)
					}
					if d > SampleFieldTolerance {
						t.Fatalf("sample %d field %s diff %.6g > %g (got %.17g want %.17g)", i, name, d, SampleFieldTolerance, gv, wv)
					}
				}
				fieldSamples++
			}
			rawSamples, err := json.Marshal(got.Samples)
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(rawSamples)
			gotDigest := hex.EncodeToString(sum[:])
			if gotDigest == want.SamplesDigest {
				exactHashMatches++
			}
			if isRecordingPlatform() {
				// Recording platform (win32/amd64 + go1.27.4): keep the original
				// exact serialized trajectory digest requirement untouched.
				if gotDigest != want.SamplesDigest {
					t.Fatalf("sample digest drifted: got %s want %s", gotDigest, want.SamplesDigest)
				}
			}
		})
	}
	if fieldSamples == 0 || fieldMax > SampleFieldTolerance {
		t.Fatalf("cross-platform field gate incomplete or exceeded: samples=%d maxDiff=%.6g worst=%s", fieldSamples, fieldMax, fieldWorst)
	}
	if isRecordingPlatform() {
		t.Logf("fixed samples: recording platform %s/%s exactDigest=%d/%d fieldGate=%d samples x 19 fields maxDiff=%.3g worst=%s",
			runtime.GOOS, runtime.GOARCH, exactHashMatches, len(spec.Samples), fieldSamples, fieldMax, fieldWorst)
	} else {
		t.Logf("fixed samples: non-recording platform %s/%s exactHashMatches=%d/%d (platform-pinned); field gate=%d samples x 19 fields maxDiff=%.3g (<= %g) worst=%s",
			runtime.GOOS, runtime.GOARCH, exactHashMatches, len(spec.Samples), fieldSamples, fieldMax, SampleFieldTolerance, fieldWorst)
	}
}
