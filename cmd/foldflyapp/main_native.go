//go:build !js || !wasm

package main

func main() {
	// The browser application is built with GOOS=js GOARCH=wasm; this stub only
	// keeps `go test ./...` able to enumerate the package on native platforms.
}
