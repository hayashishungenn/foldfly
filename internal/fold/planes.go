package fold

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"foldfly/data"
	"foldfly/internal/compat/jsjson"
)

// PlaneInfo is one entry of data/planes/index.json.
type PlaneInfo struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	StepCount        int    `json:"stepCount"`
	ProgramSignature string `json:"programSignature"`
	StepsFile        string `json:"stepsFile"`
	FixtureSha256    string `json:"fixtureSha256"`
}

// PlaneIndex locks the plane order and per-plane signatures.
type PlaneIndex struct {
	Version  int         `json:"version"`
	Source   string      `json:"source"`
	PlaneIDs []string    `json:"planeIds"`
	Planes   []PlaneInfo `json:"planes"`
}

// LoadPlaneIndex reads the embedded authoritative plane catalog.
func LoadPlaneIndex() (PlaneIndex, error) {
	raw, err := data.FS.ReadFile("planes/index.json")
	if err != nil {
		return PlaneIndex{}, err
	}
	var index PlaneIndex
	if err := json.Unmarshal(raw, &index); err != nil {
		return PlaneIndex{}, err
	}
	return index, nil
}

// LoadPlaneSteps loads and verifies one embedded plane program.
func LoadPlaneSteps(id string) ([]FoldStep, error) {
	index, err := LoadPlaneIndex()
	if err != nil {
		return nil, err
	}
	for _, info := range index.Planes {
		if info.ID != id {
			continue
		}
		raw, err := data.FS.ReadFile("planes/" + info.StepsFile)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(raw)
		if got := hex.EncodeToString(sum[:]); got != info.FixtureSha256 {
			return nil, fmt.Errorf("%s steps sha256 %s != index %s", id, got, info.FixtureSha256)
		}
		parsed, err := jsjson.Parse(raw)
		if err != nil {
			return nil, err
		}
		signature := jsjson.FNV1aString(string(jsjson.Marshal(jsjson.StripMembers(parsed, "title", "description"))))
		if signature != info.ProgramSignature {
			return nil, fmt.Errorf("%s programSignature %s != index %s", id, signature, info.ProgramSignature)
		}
		var steps []FoldStep
		if err := json.Unmarshal(raw, &steps); err != nil {
			return nil, err
		}
		if len(steps) != info.StepCount {
			return nil, fmt.Errorf("%s stepCount %d != index %d", id, len(steps), info.StepCount)
		}
		return steps, nil
	}
	return nil, fmt.Errorf("unknown plane %s", id)
}

// AllPlaneSteps loads every plane in locked order.
func AllPlaneSteps() (map[string][]FoldStep, error) {
	index, err := LoadPlaneIndex()
	if err != nil {
		return nil, err
	}
	out := make(map[string][]FoldStep, len(index.Planes))
	for _, id := range index.PlaneIDs {
		steps, err := LoadPlaneSteps(id)
		if err != nil {
			return nil, err
		}
		out[id] = steps
	}
	return out, nil
}
