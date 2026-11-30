// Command golden-probe reads v6 fixtures with the Go side and reports measured deltas.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"foldfly/internal/compat/jsjson"
	"foldfly/internal/model"
	"foldfly/internal/testutil"
)

type report struct {
	Aero struct {
		Objects        int     `json:"objects"`
		ScalarFields   int     `json:"scalarFields"`
		ByteMismatches int     `json:"byteMismatches"`
		MaxAbsDiff     float64 `json:"maxAbsDiff"`
	} `json:"aero"`
	Grid struct {
		Rows           int     `json:"rows"`
		ByteMismatches int     `json:"byteMismatches"`
		MaxAbsDiff     float64 `json:"maxAbsDiff"`
	} `json:"grid"`
	Telemetry struct {
		Samples        int     `json:"samples"`
		ByteMismatches int     `json:"byteMismatches"`
		MaxAbsDiff     float64 `json:"maxAbsDiff"`
	} `json:"telemetry"`
	Geometry struct {
		Cases           int     `json:"cases"`
		MaxAreaDiff     float64 `json:"maxAreaDiff"`
		MaxCentroidDiff float64 `json:"maxCentroidDiff"`
	} `json:"geometry"`
}

func read(path string) []byte {
	data, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	return data
}

func parse(path string) jsjson.Value {
	v, err := jsjson.Parse(read(path))
	if err != nil {
		panic(err)
	}
	return v
}

func max(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func absDiff(a, b float64) float64 { return math.Abs(a - b) }

func signedArea(p []model.Point) float64 {
	if len(p) < 3 {
		return 0
	}
	origin := p[0]
	sum := 0.0
	for i := range p {
		a, b := p[i], p[(i+1)%len(p)]
		sum += (a.X-origin.X)*(b.Y-origin.Y) - (b.X-origin.X)*(a.Y-origin.Y)
	}
	return sum / 2
}

func centroid(p []model.Point) model.Point {
	if len(p) < 3 {
		return model.Point{}
	}
	origin := p[0]
	sum, x, y := 0.0, 0.0, 0.0
	for i := range p {
		a, b := p[i], p[(i+1)%len(p)]
		ax, ay := a.X-origin.X, a.Y-origin.Y
		bx, by := b.X-origin.X, b.Y-origin.Y
		cross := ax*by - bx*ay
		sum += cross
		x += (ax + bx) * cross
		y += (ay + by) * cross
	}
	if math.Abs(sum) < 1e-12*2 {
		return model.Point{}
	}
	return model.Point{X: origin.X + x/(3*sum), Y: origin.Y + y/(3*sum)}
}

func ringPoints(v jsjson.Value) []model.Point {
	out := make([]model.Point, 0, len(v.Array))
	for _, pair := range v.Array {
		if len(pair.Array) != 2 {
			continue
		}
		out = append(out, model.Point{X: pair.Array[0].Number, Y: pair.Array[1].Number})
	}
	return out
}

// polySigned mirrors geomarea.ts: outer ring signed, holes subtracted by absolute area.
func polySigned(rings jsjson.Value) float64 {
	if len(rings.Array) == 0 {
		return 0
	}
	outer := ringPoints(rings.Array[0])
	if len(outer) > 0 && len(outer) > 1 && outer[0] == outer[len(outer)-1] {
		outer = outer[:len(outer)-1]
	}
	a := signedArea(outer)
	for _, hole := range rings.Array[1:] {
		p := ringPoints(hole)
		if len(p) > 1 && p[0] == p[len(p)-1] {
			p = p[:len(p)-1]
		}
		a -= math.Abs(signedArea(p))
	}
	return a
}

func main() {
	v6 := testutil.GoldenDir("v6")
	g3 := testutil.GoldenDir("g3-geometry")
	var rep report

	aero := parse(filepath.Join(v6, "aero", "aero-21.json"))
	for _, row := range aero.Array {
		a, _ := row.Get("aero")
		rep.Aero.Objects++
		for _, m := range a.Object {
			switch m.Value.Kind {
			case jsjson.Number:
				rep.Aero.ScalarFields++
			case jsjson.Object:
				for _, child := range m.Value.Object {
					if child.Value.Kind == jsjson.Number {
						rep.Aero.ScalarFields++
					}
				}
			}
		}
		original := jsjson.Marshal(a)
		reparsed := parseBytes(original)
		if string(original) != string(jsjson.Marshal(reparsed)) {
			rep.Aero.ByteMismatches++
		}
	}

	file, err := os.Open(filepath.Join(v6, "empirical", "grid-56700.jsonl"))
	if err != nil {
		panic(err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1024*128), 1024*128)
	for scanner.Scan() {
		line := scanner.Bytes()
		rep.Grid.Rows++
		if string(line) != string(jsjson.Marshal(parseBytes(line))) {
			rep.Grid.ByteMismatches++
		}
	}
	if err := scanner.Err(); err != nil {
		panic(err)
	}

	for _, id := range []string{"dart", "suzanne", "mach5", "skyking", "zerofighter"} {
		flight := parse(filepath.Join(v6, "trajectories", id+".json"))
		projections, _ := flight.Get("projections")
		for _, sample := range projections.Array {
			rep.Telemetry.Samples++
			if string(jsjson.Marshal(sample)) != string(jsjson.Marshal(parseBytes(jsjson.Marshal(sample)))) {
				rep.Telemetry.ByteMismatches++
			}
		}
	}

	cases := parse(filepath.Join(v6, "geomunion", "cases.json"))
	refs := parse(filepath.Join(g3, "areas.json"))
	for i, entry := range cases.Array {
		shapeValue, ok := entry.Get("outputs")
		if !ok {
			shapeValue, _ = entry.Get("shape")
		}
		signed := make([]float64, 0, len(shapeValue.Array))
		centers := make([]model.Point, 0, len(shapeValue.Array))
		for _, poly := range shapeValue.Array {
			signed = append(signed, polySigned(poly))
			if len(poly.Array) > 0 {
				ring := ringPoints(poly.Array[0])
				if len(ring) > 1 && ring[0] == ring[len(ring)-1] {
					ring = ring[:len(ring)-1]
				}
				centers = append(centers, centroid(ring))
			} else {
				centers = append(centers, model.Point{})
			}
		}
		total := 0.0
		cx, cy := 0.0, 0.0
		for j, a := range signed {
			total += a
			cx += centers[j].X * a
			cy += centers[j].Y * a
		}
		if total != 0 {
			cx /= total
			cy /= total
		}
		ref := refs.Array[i]
		refArea, _ := ref.Get("area")
		refCentroid, _ := ref.Get("centroid")
		refX, _ := refCentroid.Get("x")
		refY, _ := refCentroid.Get("y")
		rep.Geometry.Cases++
		rep.Geometry.MaxAreaDiff = max(rep.Geometry.MaxAreaDiff, absDiff(math.Abs(total), refArea.Number))
		rep.Geometry.MaxCentroidDiff = max(max(rep.Geometry.MaxCentroidDiff, absDiff(cx, refX.Number)), absDiff(cy, refY.Number))
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(rep); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func parseBytes(data []byte) jsjson.Value {
	v, err := jsjson.Parse(data)
	if err != nil {
		panic(err)
	}
	return v
}
