//go:build js && wasm

package main

import (
	"encoding/json"
	"syscall/js"

	flightpkg "foldfly/internal/flight"
)

// registerFixedSampleProbe exposes a read-only diagnostic bridge for browser
// fixed-sample verification. It runs the exact same internal/flight pipeline
// as the game and never overrides physics or writes records. The callback lives
// for the page lifetime, like the app's other global callbacks.
func registerFixedSampleProbe() {
	fn := js.FuncOf(func(this js.Value, args []js.Value) any {
		defer func() { _ = recover() }()
		if len(args) == 0 || args[0].Type() != js.TypeString {
			raw, _ := json.Marshal(map[string]string{"error": "expected fixed-sample spec JSON string"})
			return string(raw)
		}
		out, err := flightpkg.RunFixedSamplesJSON([]byte(args[0].String()), false)
		if err != nil {
			raw, _ := json.Marshal(map[string]string{"error": err.Error()})
			return string(raw)
		}
		return string(out)
	})
	js.Global().Set("__foldflyRunFixedSamples", fn)
}
