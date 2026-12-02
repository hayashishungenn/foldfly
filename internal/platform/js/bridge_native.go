//go:build !js || !wasm

// Package js provides native stubs so `go test ./...` can enumerate packages.
package js

type Bridge struct{}

func New() *Bridge                                             { return &Bridge{} }
func (b *Bridge) WebGLSupported() bool                         { return false }
func (b *Bridge) DrawFrame(t float64)                          {}
func (b *Bridge) StorageRoundtrip(k, v string) (string, error) { return v, nil }
func (b *Bridge) ScheduleRAF(callback any)                     {}
func (b *Bridge) Publish(key string, value any)                {}
func (b *Bridge) StorageGet(key string) (string, bool)         { return "", false }
func (b *Bridge) StorageSet(key, value string)                 {}
func (b *Bridge) StorageRemove(key string)                     {}
func (b *Bridge) SetText(id, value string)                     {}
func (b *Bridge) SetHTML(id, value string)                     {}
func (b *Bridge) SetAttribute(id, name, value string)          {}
func (b *Bridge) RemoveAttribute(id, name string)              {}
func (b *Bridge) Value(id string) string                       { return "" }

// Dispose mirrors the wasm bridge; the native stub holds no js.Func.
func (b *Bridge) Dispose() {}
