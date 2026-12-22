// FoldFly kernel bridge: a GDExtension library exposing the pure Go
// kernel (fold/aero/flight) to the Godot 4.8 scene layer.
//
// The binding (github.com/godot-go/godot-go) is experimental upstream;
// this package is the only file that touches it. All crossing types are
// defined in internal/platform/godot so the scene-facing contract stays
// testable without cgo, and a binding swap never reaches the kernel.
//
// Methods are intentionally thin in W1: health/echo plus the launch
// snapshot round-trip. Mesh and sample uploads land with their scene
// consumers (W2/W4) through the same compat-layer types.
package main

/*
#cgo CFLAGS: -I${SRCDIR}/../../godot_headers_placeholder
*/
import "C"

import (
	"unsafe"

	"foldfly/internal/platform/godot"
	"github.com/godot-go/godot-go/pkg/builtin"
	"github.com/godot-go/godot-go/pkg/core"
	"github.com/godot-go/godot-go/pkg/ffi"
	. "github.com/godot-go/godot-go/pkg/gdclassimpl"
	"github.com/godot-go/godot-go/pkg/log"
)

// FoldFlyBridge is the scene-side handle. It embeds NodeImpl so GDScript
// can parent it anywhere in the tree.
type FoldFlyBridge struct {
	NodeImpl
	launch      godot.LaunchSnapshot
	meshRev     string
	meshFaces   int
	meshVerts   int
	sampleCount int
}

// GetClassName/GetParentClassName are declared on the outer type: the
// registration path calls them on a zero-value instance, where the
// promoted NodeImpl methods fault (verified in-engine, W1).
func (b *FoldFlyBridge) GetClassName() string       { return "FoldFlyBridge" }
func (b *FoldFlyBridge) GetParentClassName() string { return "Node" }
func (b *FoldFlyBridge) Self() *FoldFlyBridge       { return b }

// Ping reports bridge liveness and returns the kernel model tag. The
// scene uses it to choose between the 3D path and the 2D degrade path.
func (b *FoldFlyBridge) Ping() string {
	return "foldfly-bridge/v7"
}

// SetLaunch stores the frozen launch snapshot (scene echo only; the
// kernel already consumed the same values for the flight). All values
// arrive as scalars: the binding's packed-array argument path does not
// round-trip reliably in W1 bring-up, scalars do.
func (b *FoldFlyBridge) SetLaunch(angleDeg, speedMps, windMps, crossMps, trim0, trim1, trim2, trim3 float64, modelID, digest string) {
	b.launch = godot.LaunchSnapshot{
		AngleDeg: angleDeg, SpeedMps: speedMps, WindMps: windMps, CrossMps: crossMps,
		ModelID: modelID, Digest: digest,
		TrimRaw: [4]float64{trim0, trim1, trim2, trim3},
	}
}

// GetLaunch returns the stored snapshot packed for the HUD: launch four
// plus trim four, in contract order.
func (b *FoldFlyBridge) GetLaunch() builtin.PackedFloat64Array {
	l := b.launch
	out := builtin.NewPackedFloat64Array()
	for _, v := range []float64{l.AngleDeg, l.SpeedMps, l.WindMps, l.CrossMps, l.TrimRaw[0], l.TrimRaw[1], l.TrimRaw[2], l.TrimRaw[3]} {
		out.PushBack(float32(v))
	}
	return out
}

// SetMeshSummary stores the uploaded mesh revision summary. The scene
// compares (rev, faceCount, vertexCount) against its local cache and
// only requests the full vertex stream when they differ.
func (b *FoldFlyBridge) SetMeshSummary(rev string, faceCount, vertexCount int64) {
	b.meshRev = rev
	b.meshFaces = int(faceCount)
	b.meshVerts = int(vertexCount)
}

// GetMeshSummary returns [faces, verts] of the last uploaded revision.
func (b *FoldFlyBridge) GetMeshSummary() builtin.PackedFloat64Array {
	out := builtin.NewPackedFloat64Array()
	out.PushBack(float32(b.meshFaces))
	out.PushBack(float32(b.meshVerts))
	return out
}

// SetSampleCount stores the trajectory length for the pose consumer.
func (b *FoldFlyBridge) SetSampleCount(count int64) {
	b.sampleCount = int(count)
}

// GetSampleCount returns the stored trajectory length.
func (b *FoldFlyBridge) GetSampleCount() int64 {
	return int64(b.sampleCount)
}

func NewFoldFlyBridgeFromOwnerObject(owner *builtin.GodotObject) builtin.GDClass {
	obj := &FoldFlyBridge{}
	obj.SetGodotObjectOwner(owner)
	return obj
}

func registerBridgeTypes() {
	log.Debug("registerBridgeTypes called")
	core.ClassDBRegisterClass(NewFoldFlyBridgeFromOwnerObject, nil, nil, func(t *FoldFlyBridge) {
		core.ClassDBBindMethod(t, "Ping", "ping", nil, nil)
		core.ClassDBBindMethod(t, "SetLaunch", "set_launch", []string{"angle_deg", "speed_mps", "wind_mps", "cross_mps", "trim0", "trim1", "trim2", "trim3", "model_id", "digest"}, nil)
		core.ClassDBBindMethod(t, "GetLaunch", "get_launch", nil, nil)
		core.ClassDBBindMethod(t, "SetMeshSummary", "set_mesh_summary", []string{"rev", "face_count", "vertex_count"}, nil)
		core.ClassDBBindMethod(t, "GetMeshSummary", "get_mesh_summary", nil, nil)
		core.ClassDBBindMethod(t, "SetSampleCount", "set_sample_count", []string{"count"}, nil)
		core.ClassDBBindMethod(t, "GetSampleCount", "get_sample_count", nil, nil)
	})
}

func unregisterBridgeTypes() {
	log.Debug("unregisterBridgeTypes called")
	core.ClassDBUnregisterClass[*FoldFlyBridge]()
	DestroyAllCachedClassNames()
}

//export FoldFlyInit
func FoldFlyInit(p_get_proc_address unsafe.Pointer, p_library unsafe.Pointer, r_initialization unsafe.Pointer) bool {
	initObj := core.NewInitObject(
		(ffi.GDExtensionInterfaceGetProcAddress)(p_get_proc_address),
		(ffi.GDExtensionClassLibraryPtr)(p_library),
		(*ffi.GDExtensionInitialization)(r_initialization),
	)
	initObj.RegisterSceneInitializer(registerBridgeTypes)
	initObj.RegisterSceneTerminator(unregisterBridgeTypes)
	return initObj.Init()
}

func main() {}
