package flight

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"foldfly/internal/aero"
	"foldfly/internal/fold"
	"foldfly/internal/model"
	"foldfly/internal/paper"
	"foldfly/internal/paperdata"
)

// FixedSampleSpec is one entry in tests/fixed-samples/samples.json.
type FixedSampleSpec struct {
	ID          string                       `json:"id"`
	Note        string                       `json:"note"`
	Plane       string                       `json:"plane"`
	Paper       string                       `json:"paper"`
	GSM         float64                      `json:"gsm"`
	Grade       string                       `json:"grade"`
	Adjustments map[string]FixedCreaseOffset `json:"adjustments"`
	Angle       float64                      `json:"angle"`
	Speed       float64                      `json:"speed"`
	Wind        float64                      `json:"wind"`
	Crosswind   float64                      `json:"crosswind"`
}

// FixedCreaseOffset mirrors the JSON offset shape of fold.CreaseOffset.
type FixedCreaseOffset struct {
	AX float64 `json:"ax"`
	AY float64 `json:"ay"`
	BX float64 `json:"bx"`
	BY float64 `json:"by"`
}

// FixedSampleResult is the comparable output of one fixed sample.
type FixedSampleResult struct {
	ID          string  `json:"id"`
	OK          bool    `json:"ok"`
	Error       string  `json:"error,omitempty"`
	Digest      string  `json:"digest,omitempty"`
	Distance    float64 `json:"distance"`
	Duration    float64 `json:"duration"`
	Height      float64 `json:"height"`
	Drift       float64 `json:"drift"`
	Landed      bool    `json:"landed"`
	SampleCount int     `json:"sampleCount"`
	// SamplesDigest is SHA-256 over the canonical JSON of Samples; entries in
	// different runtimes can compare it without shipping every sample.
	SamplesDigest string         `json:"samplesDigest,omitempty"`
	Samples       []model.Sample `json:"samples,omitempty"`
}

// FixedSamplesOutput is the JSON written by cmd/tools/sim-samples and the
// browser WASM diagnostic probe.
type FixedSamplesOutput struct {
	Schema  int                 `json:"schema"`
	Model   aero.ModelID        `json:"model"`
	Samples []FixedSampleResult `json:"samples"`
}

func runFixedSample(s FixedSampleSpec, programs map[string][]fold.FoldStep, summary bool) (FixedSampleResult, error) {
	res := FixedSampleResult{ID: s.ID}
	steps, ok := programs[s.Plane]
	if !ok || len(steps) == 0 {
		return res, fmt.Errorf("unknown plane %q", s.Plane)
	}
	sheetPaper, ok := paperdata.PaperByID(s.Paper)
	if !ok {
		return res, fmt.Errorf("unknown paper %q", s.Paper)
	}
	program := steps
	if len(s.Adjustments) > 0 {
		adj := make(fold.Adjustments, len(s.Adjustments))
		for key, off := range s.Adjustments {
			adj[key] = fold.CreaseOffset{AX: off.AX, AY: off.AY, BX: off.BX, BY: off.BY}
		}
		program = fold.AdjustProgram(program, adj)
	}
	state, err := fold.Replay(fold.Sheet{Width: sheetPaper.Width, Height: sheetPaper.Height}, len(program), program)
	if err != nil {
		return res, err
	}
	grade := s.Grade
	if grade == "" {
		grade = string(paper.GradeCopy)
	}
	shapeKeep, err := paper.ShapeKeepForGrade(paper.GradeID(grade))
	if err != nil {
		return res, err
	}
	req := Request{
		Geometry:  state,
		GSM:       s.GSM,
		ShapeKeep: shapeKeep,
		Throw:     model.Throw{Angle: s.Angle, Speed: s.Speed, Wind: s.Wind, Crosswind: s.Crosswind},
		Model:     aero.ModelLegacyV7,
	}
	res.Digest = req.Digest()
	flight, err := Simulate(req)
	if err != nil {
		return res, err
	}
	res.OK = true
	res.Distance = flight.Distance
	res.Duration = flight.Duration
	res.Height = flight.Height
	res.Drift = flight.Drift
	res.Landed = flight.Landed
	res.SampleCount = len(flight.Samples)
	rawSamples, err := json.Marshal(flight.Samples)
	if err != nil {
		return res, err
	}
	sum := sha256.Sum256(rawSamples)
	res.SamplesDigest = hex.EncodeToString(sum[:])
	if !summary {
		res.Samples = flight.Samples
	}
	return res, nil
}

// RunFixedSamplesJSON parses a fixed-sample spec, runs every sample through
// the unified pipeline and returns the comparison JSON. Per-sample failures
// are recorded in the output (ok=false, error=...) and do not abort the rest.
func RunFixedSamplesJSON(raw []byte, summary bool) ([]byte, error) {
	var spec struct {
		Schema  int               `json:"schema"`
		Samples []FixedSampleSpec `json:"samples"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		return nil, fmt.Errorf("parse fixed sample spec: %w", err)
	}
	programs, err := fold.AllPlaneSteps()
	if err != nil {
		return nil, fmt.Errorf("load plane programs: %w", err)
	}
	out := FixedSamplesOutput{Schema: 1, Model: aero.ModelLegacyV7}
	for _, s := range spec.Samples {
		result, err := runFixedSample(s, programs, summary)
		if err != nil {
			result.OK = false
			result.Error = err.Error()
		}
		out.Samples = append(out.Samples, result)
	}
	return json.MarshalIndent(out, "", "  ")
}
