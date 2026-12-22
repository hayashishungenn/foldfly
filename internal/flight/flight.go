// Package flight is the single pure-Go entry point for preparing and running
// FoldFly flight simulations. It owns the ordered pipeline
//
//	folded geometry -> geometry-derived aero -> trim/material options -> solver
//
// so application and tooling code cannot bypass extraction or diverge on
// inputs. It has no DOM, storage, clock or rendering dependencies.
package flight

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"

	"foldfly/internal/aero"
	"foldfly/internal/fold"
	"foldfly/internal/model"
	"foldfly/internal/paper"
)

// Request is the complete immutable input of one simulation. Geometry is the
// already-resolved folded state; callers own how it was folded (preset replay,
// workshop cursor, crease adjustments or freestyle design).
type Request struct {
	Geometry  fold.FoldState
	GSM       float64
	Trim      paper.TrimConfig
	ShapeKeep float64
	Throw     model.Throw
	// Model selects the physics model. The empty value means ModelLegacyV7.
	Model aero.ModelID
}

// Prepared is the validated, extracted and option-resolved form of a Request.
type Prepared struct {
	Request Request
	Aero    model.Aero
	Options aero.SimOptions
}

func (r Request) modelID() aero.ModelID {
	if r.Model == "" {
		return aero.ModelLegacyV7
	}
	return r.Model
}

// effectiveShapeKeep mirrors aero.SimOptions.shapeKeep so the digest and the
// solver both see the same value: non-finite or non-positive values mean the
// gameplay baseline 1, and values above 1 are clamped.
func effectiveShapeKeep(v float64) float64 {
	if math.IsNaN(v) || v <= 0 {
		return 1
	}
	return math.Min(1, v)
}

// Digest returns a deterministic SHA-256 of every field that can affect the
// simulation. It is suitable as a cache key and as a record fingerprint.
func (r Request) Digest() string {
	canonical := struct {
		Schema    int              `json:"schema"`
		Model     aero.ModelID     `json:"model"`
		Geometry  fold.FoldState   `json:"geometry"`
		GSM       float64          `json:"gsm"`
		Trim      paper.TrimConfig `json:"trim"`
		ShapeKeep float64          `json:"shapeKeep"`
		Throw     model.Throw      `json:"throw"`
	}{
		Schema:    1,
		Model:     r.modelID(),
		Geometry:  r.Geometry,
		GSM:       r.GSM,
		Trim:      r.Trim,
		ShapeKeep: effectiveShapeKeep(r.ShapeKeep),
		Throw:     r.Throw,
	}
	raw, err := json.Marshal(canonical)
	if err != nil {
		return "invalid:" + err.Error()
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Prepare validates the request, derives all aero parameters from the folded
// geometry and paper grammage, applies the trim policy and resolves solver
// options. It never reads global state.
func Prepare(r Request) (Prepared, error) {
	if id := r.modelID(); id != aero.ModelLegacyV7 {
		return Prepared{}, fmt.Errorf("不支持的飞行模型: %s", id)
	}
	a, err := aero.Extract(r.Geometry, r.GSM)
	if err != nil {
		return Prepared{}, err
	}
	a, err = paper.TrimAero(a, r.Trim)
	if err != nil {
		return Prepared{}, err
	}
	opts := aero.SimOptions{ShapeKeep: effectiveShapeKeep(r.ShapeKeep)}
	return Prepared{Request: r, Aero: a, Options: opts}, nil
}

// Run integrates one prepared flight. The result is deterministic for a given
// Prepared value.
func Run(p Prepared) (aero.Flight, error) {
	if id := p.Request.modelID(); id != aero.ModelLegacyV7 {
		return aero.Flight{}, fmt.Errorf("不支持的飞行模型: %s", id)
	}
	return aero.Simulate(p.Aero, p.Request.Throw, p.Options)
}

// RunAero runs an already-extracted Aero through the solver without
// re-extracting geometry. It exists for frozen-fixture replay and parity
// tooling; gameplay always goes through Prepare and Run.
func RunAero(a model.Aero, thr model.Throw, opts aero.SimOptions) (aero.Flight, error) {
	return aero.Simulate(a, thr, opts)
}

// Simulate prepares and runs a request in one step.
func Simulate(r Request) (aero.Flight, error) {
	p, err := Prepare(r)
	if err != nil {
		return aero.Flight{}, err
	}
	return Run(p)
}
