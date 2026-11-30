//go:build !js || !wasm

package main

import "fmt"

func main() {
	fmt.Println("foldfly: this binary is the GOOS=js GOARCH=wasm entry point; use `make build-wasm`")
}
