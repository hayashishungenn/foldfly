// Package paperdata holds the paper catalog as immutable data (mirrors src/paper/papers.ts).
package paperdata

// Paper is a physical sheet specification.
type Paper struct {
	ID     string
	Name   string
	Width  float64
	Height float64
}

// Papers are ordered exactly as the TS baseline (Object.keys order matters for goldens).
var Papers = []Paper{
	{ID: "a4", Name: "A4", Width: 0.21, Height: 0.297},
	{ID: "letter", Name: "US Letter", Width: 0.2159, Height: 0.2794},
	{ID: "square", Name: "正方形", Width: 0.15, Height: 0.15},
	{ID: "a5", Name: "A5", Width: 0.148, Height: 0.21},
	{ID: "b5", Name: "B5", Width: 0.176, Height: 0.25},
	{ID: "a3", Name: "A3", Width: 0.297, Height: 0.42},
	{ID: "a6", Name: "A6", Width: 0.105, Height: 0.148},
}

// Weights are the three supported grammatures in grams per square metre.
var Weights = [3]int{70, 80, 100}

// PaperByID returns the sheet and whether the ID is known.
func PaperByID(id string) (Paper, bool) {
	for _, p := range Papers {
		if p.ID == id {
			return p, true
		}
	}
	return Paper{}, false
}
