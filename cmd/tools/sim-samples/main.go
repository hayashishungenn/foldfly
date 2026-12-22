// Command sim-samples runs the fixed flight sample set through the unified
// internal/flight pipeline and prints JSON suitable for cross-entry comparison
// (native Go vs browser WASM vs the frozen TS baseline). It never writes
// records or changes fixtures.
package main

import (
	"flag"
	"fmt"
	"os"

	flightpkg "foldfly/internal/flight"
)

func main() {
	path := flag.String("samples", "tests/fixed-samples/samples.json", "fixed sample spec JSON")
	summary := flag.Bool("summary", false, "omit per-sample trajectory arrays")
	flag.Parse()

	raw, err := os.ReadFile(*path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read %s: %v\n", *path, err)
		os.Exit(1)
	}
	out, err := flightpkg.RunFixedSamplesJSON(raw, *summary)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
	fmt.Println(string(out))
}
