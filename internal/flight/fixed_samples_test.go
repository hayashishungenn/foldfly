package flight

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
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
	ID            string  `json:"id"`
	OK            bool    `json:"ok"`
	Digest        string  `json:"digest"`
	Distance      float64 `json:"distance"`
	Duration      float64 `json:"duration"`
	Height        float64 `json:"height"`
	Drift         float64 `json:"drift"`
	Landed        bool    `json:"landed"`
	SampleCount   int     `json:"sampleCount"`
	SamplesDigest string  `json:"samplesDigest"`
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
			rawSamples, err := json.Marshal(got.Samples)
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(rawSamples)
			if gotDigest := hex.EncodeToString(sum[:]); gotDigest != want.SamplesDigest {
				t.Fatalf("sample digest drifted: got %s want %s", gotDigest, want.SamplesDigest)
			}
		})
	}
}
