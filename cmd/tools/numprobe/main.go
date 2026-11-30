// Command numprobe emits deterministic JS↔Go transcendental probes as JSON lines.
package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
)

type row struct {
	Op     string  `json:"op"`
	A      float64 `json:"a"`
	B      float64 `json:"b"`
	Result float64 `json:"result"`
}

func main() {
	rows := make([]row, 0, 768)
	for i := 0; i < 256; i++ {
		x := -3 + float64(i)*0.025
		y := 0.5 + float64(i%17)*0.125
		base := 1.05 + float64(i%23)*0.07
		exp := -2 + float64(i%7)*0.5
		rows = append(rows,
			row{Op: "pow", A: base, B: exp, Result: math.Pow(base, exp)},
			row{Op: "tanh", A: x, B: 0, Result: math.Tanh(x)},
			row{Op: "hypot", A: x, B: y, Result: math.Hypot(x, y)},
		)
	}
	enc := json.NewEncoder(os.Stdout)
	for _, r := range rows {
		if err := enc.Encode(r); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}
