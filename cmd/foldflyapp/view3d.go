//go:build js && wasm

package main

import (
	"syscall/js"

	"foldfly/internal/render2d"
)

// Optional Three.js presentation (taskbook C05): the bridge is a thin
// renderer over the same Go-computed samples the 2D canvas draws. Enabling
// lazily imports three-bridge.js (relative ./vendor path, subpath-safe);
// any failure leaves view3d off with an explicit status and the 2D canvas
// untouched. Disabling hides the WebGL canvas; the bridge instance is kept
// so re-enabling does not rebuild GPU resources.

func (c *controller) ensureBridge3D() {
	if c.bridge3dOK || c.bridge3dTried {
		if c.bridge3dOK {
			c.showBridge3D()
		}
		return
	}
	c.bridge3dTried = true
	mod, good := safe(func() js.Value { return js.Global().Get("__foldflyBridgeModule") })
	if !good || mod.Type() != js.TypeObject || !mod.Get("createFlight3DBridge").Truthy() {
		c.view3d = false
		c.view3dStatus = c.text("三维不可用：桥模块未加载，已保留二维视图", "3D unavailable: bridge module not loaded; 2D view kept")
		return
	}
	canvas, good := safe(func() js.Value { return c.bridge.Document().Call("getElementById", "flight3d") })
	if !good || !canvas.Truthy() {
		c.view3d = false
		c.view3dStatus = c.text("三维不可用：画布缺失，已保留二维视图", "3D unavailable: canvas missing; 2D view kept")
		return
	}
	safe(func() js.Value { canvas.Set("hidden", false); return js.Undefined() })
	onStatus := js.FuncOf(func(this js.Value, args []js.Value) any {
		defer func() { _ = recover() }()
		if len(args) > 0 && args[0].Get("available").Truthy() {
			c.view3dStatus = ""
		} else {
			c.view3d = false
			c.bridge3dOK = false
			c.view3dStatus = c.text("三维不可用：WebGL 上下文丢失，已保留二维视图", "3D unavailable: WebGL context lost; 2D view kept")
			c.setText("#view3d-status", c.view3dStatus)
			c.hideBridge3D()
		}
		return nil
	})
	p, good := safe(func() js.Value {
		return mod.Call("createFlight3DBridge", canvas, onStatus)
	})
	if !good || p.Type() != js.TypeObject || !p.Get("then").Truthy() {
		onStatus.Release()
		c.view3d = false
		c.view3dStatus = c.text("三维不可用：桥初始化失败，已保留二维视图", "3D unavailable: bridge init failed; 2D view kept")
		return
	}
	onOK := js.FuncOf(func(this js.Value, args []js.Value) any {
		defer func() { _ = recover() }()
		if len(args) > 0 && args[0].Truthy() && args[0].Type() == js.TypeObject {
			c.bridge3d, c.bridge3dOK = args[0], true
			onStatus.Release()
			c.uploadBridgePlane()
			c.render()
		}
		return nil
	})
	onErr := js.FuncOf(func(this js.Value, args []js.Value) any {
		defer func() { _ = recover() }()
		onStatus.Release()
		c.view3d, c.bridge3dOK = false, false
		c.view3dStatus = c.text("三维不可用：桥初始化失败，已保留二维视图", "3D unavailable: bridge init failed; 2D view kept")
		c.setText("#view3d-status", c.view3dStatus)
		c.render()
		return nil
	})
	safe(func() js.Value { p.Call("then", onOK, onErr); return js.Undefined() })
}

func (c *controller) showBridge3D() {
	safe(func() js.Value {
		if node, ok := c.query("#flight3d"); ok && node.Truthy() {
			node.Set("hidden", false)
		}
		return js.Undefined()
	})
	if c.bridge3dOK {
		safe(func() js.Value { c.bridge3d.Call("resize"); return js.Undefined() })
	}
}

func (c *controller) hideBridge3D() {
	safe(func() js.Value {
		if node, ok := c.query("#flight3d"); ok && node.Truthy() {
			node.Set("hidden", true)
		}
		return js.Undefined()
	})
}

func bridgeSamples(p *render2d.FlightPath) js.Value {
	if p == nil {
		return js.Null()
	}
	arr := js.Global().Get("Array").New(len(p.Samples))
	for i, s := range p.Samples {
		obj := js.Global().Get("Object").New()
		obj.Set("t", s.T)
		obj.Set("x", s.X)
		obj.Set("y", s.Y)
		obj.Set("z", s.Z)
		obj.Set("pitch", s.Pitch)
		obj.Set("psi", s.Psi)
		arr.SetIndex(i, obj)
	}
	out := js.Global().Get("Object").New()
	out.Set("samples", arr)
	return out
}

// presentBridge3D pushes one presentation frame into the bridge. Called
// only from the flight draw branch with the exact samples 2D just drew.
func (c *controller) presentBridge3D(actual render2d.FlightPath, preview render2d.FlightPath, ghost *render2d.FlightPath, elapsed float64) {
	if !c.bridge3dOK {
		return
	}
	safe(func() js.Value {
		c.bridge3d.Call("setTrajectory",
			bridgeSamples(&actual), bridgeSamples(&preview), bridgeSamples(ghost), elapsed)
		return js.Undefined()
	})
}

// uploadBridgePlane feeds the folded sheet outline as the display mesh.
// The bridge only draws it; area/mass/aero stay in Go (taskbook C04).
func (c *controller) uploadBridgePlane() {
	if !c.bridge3dOK {
		return
	}
	sheet := c.sheet()
	faces := js.Global().Get("Array").New(1)
	face := js.Global().Get("Array").New(4)
	for i, p := range [][3]float64{{0, 0, 0}, {sheet.Width, 0, 0}, {sheet.Width, 0, sheet.Height}, {0, 0, sheet.Height}} {
		v := js.Global().Get("Array").New(3)
		v.SetIndex(0, p[0])
		v.SetIndex(1, p[1])
		v.SetIndex(2, p[2])
		face.SetIndex(i, v)
	}
	faces.SetIndex(0, face)
	safe(func() js.Value { c.bridge3d.Call("setPlane", faces); return js.Undefined() })
}
