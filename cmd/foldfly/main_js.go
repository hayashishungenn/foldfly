//go:build js && wasm

package main

import (
	"syscall/js"

	foldjs "foldfly/internal/platform/js"
)

func main() {
	bridge := foldjs.New()
	storage, err := bridge.StorageRoundtrip("foldfly-g2-spike", "roundtrip-ok")
	storageErr := ""
	if err != nil {
		storageErr = err.Error()
	}
	state := map[string]any{
		"module":       "wasm",
		"webgl":        bridge.WebGLSupported(),
		"storage":      storage,
		"storageError": storageErr,
		"frames":       0,
		"ready":        false,
		"firstFrameAt": nil,
		"lastFrameAt":  nil,
	}
	bridge.Publish("__foldflySpike", state)
	frames := 0
	var raf js.Func
	raf = js.FuncOf(func(this js.Value, args []js.Value) any {
		bridge.DrawFrame(args[0].Float())
		frames++
		state["frames"] = frames
		now := js.Global().Get("performance").Call("now").Float()
		state["lastFrameAt"] = now
		if frames == 1 {
			state["firstFrameAt"] = now
		}
		if frames >= 2 {
			state["ready"] = true
		}
		bridge.Publish("__foldflySpike", state)
		if frames < 600 {
			bridge.ScheduleRAF(raf)
		}
		return nil
	})
	defer raf.Release()
	bridge.ScheduleRAF(raf)
	<-make(chan struct{})
}
