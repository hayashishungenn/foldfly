// FoldFly kernel bridge: a GDExtension library exposing the pure Go
// kernel (fold/aero/flight/game) to the Godot 4.8 scene layer.
//
// The binding (github.com/godot-go/godot-go) is experimental upstream;
// this package is the only file that touches it. All crossing types and
// validation live in internal/platform/godot so the scene-facing contract
// stays testable without cgo, and a binding swap never reaches the kernel.
//
// Contract (schema 2):
//   - read-only catalog: catalog(), bridge_info()
//   - fold presentation (2D layers): fold_state(json)
//   - folded 3D mesh: fold_mesh(json) then mesh_vertices/normals/indices/face_ids()
//     returning exact IEEE-754 binary64 / int32 little-endian PackedByteArrays
//     (the binding's PackedFloat64Array accessors truncate to float32)
//   - authoritative flight: fly(json) then samples_chunk(offset,count)
//   - lifecycle: reset(), cancel()
//   - legacy W1 probe methods (set_launch/get_launch/...) remain for the
//     Windows shell probe; get_launch_exact() returns the exact f64 snapshot.
//
// Scores, digests and trajectory samples are computed only by the pure Go
// kernel. Display-side conversions happen at the scene edge and never flow
// back into the kernel.
package main

/*
#cgo CFLAGS: -I${SRCDIR}/../../godot_headers_placeholder
*/
import "C"

import (
	"encoding/json"
	"fmt"
	"runtime"
	"sync"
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

	mu sync.Mutex
	// legacy W1 probe state
	launch      godot.LaunchSnapshot
	meshRev     string
	meshFaces   int
	meshVerts   int
	sampleCount int

	// schema 2 contract state (all populated by the pure Go kernel)
	foldState      godot.FoldStateResult
	foldMesh       godot.FoldMeshResult
	meshVertsBuf   []byte
	meshNormalsBuf []byte
	meshIndicesBuf []byte
	meshFaceIDsBuf []byte
	meshSet        bool
	samples        []godot.SampleFrame
	fly            godot.FlyResult
	resets         int64
}

// GetClassName/GetParentClassName are declared on the outer type: the
// registration path calls them on a zero-value instance, where the
// promoted NodeImpl methods fault (verified in-engine, W1).
func (b *FoldFlyBridge) GetClassName() string       { return "FoldFlyBridge" }
func (b *FoldFlyBridge) GetParentClassName() string { return "Node" }
func (b *FoldFlyBridge) Self() *FoldFlyBridge       { return b }

// --- JSON helpers ---------------------------------------------------------

type errorPayload struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
}

func jsonString(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf(`{"ok":false,"error":%q}`, "json encode: "+err.Error())
	}
	return string(raw)
}

func jsonError(err error) string {
	if err == nil {
		err = fmt.Errorf("unknown bridge error")
	}
	return jsonString(errorPayload{OK: false, Error: err.Error()})
}

// guard runs fn and converts any panic into a loud JSON error instead of
// taking the Godot process down across the cgo boundary.
func guard(fn func() string) (out string) {
	defer func() {
		if r := recover(); r != nil {
			out = jsonError(fmt.Errorf("bridge panic: %v", r))
		}
	}()
	return fn()
}

// --- health / catalog -----------------------------------------------------

// Ping reports bridge liveness and returns the kernel model tag. The
// scene uses it to choose between the 3D path and the 2D degrade path.
func (b *FoldFlyBridge) Ping() string {
	return godot.BridgeVersion
}

// BridgeInfo returns the contract/health JSON (versions, catalog counts).
func (b *FoldFlyBridge) BridgeInfo() string {
	return guard(func() string {
		return jsonString(godot.BuildInfo())
	})
}

// Catalog returns the embedded plane/paper/material catalog as JSON.
func (b *FoldFlyBridge) Catalog() string {
	return guard(func() string {
		cat, err := godot.BuildCatalog()
		if err != nil {
			return jsonError(err)
		}
		return jsonString(cat)
	})
}

// --- fold state / mesh ----------------------------------------------------

// FoldState resolves a fold program up to a step and returns its 2D layer
// snapshot (for fold previews). It invalidates any cached mesh/samples.
func (b *FoldFlyBridge) FoldState(requestJSON string) string {
	return guard(func() string {
		req, err := godot.DecodeFoldRequest(requestJSON)
		if err != nil {
			return jsonError(err)
		}
		res, err := godot.FoldStateFor(req)
		if err != nil {
			return jsonError(err)
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		b.foldState = res
		b.clearMeshLocked()
		b.clearSamplesLocked()
		return jsonString(res)
	})
}

// FoldMesh resolves a fold program and uploads its real 3D folded mesh. Empty,
// degenerate or non-finite geometry is rejected with an error JSON.
func (b *FoldFlyBridge) FoldMesh(requestJSON string) string {
	return guard(func() string {
		req, err := godot.DecodeFoldRequest(requestJSON)
		if err != nil {
			return jsonError(err)
		}
		resolved, mesh, meta, err := godot.FoldMeshFor(req)
		if err != nil {
			return jsonError(err)
		}
		verts, normals, indices, faceIDs, err := godot.EncodeRenderMesh(mesh)
		if err != nil {
			return jsonError(err)
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		b.foldMesh = meta
		b.meshVertsBuf = verts
		b.meshNormalsBuf = normals
		b.meshIndicesBuf = indices
		b.meshFaceIDsBuf = faceIDs
		b.meshSet = true
		b.meshRev = mesh.Rev
		b.meshFaces = mesh.FaceCount
		b.meshVerts = len(mesh.Vertices)
		b.foldState = godot.FoldStateResult{
			OK: true, PlaneID: resolved.PlaneID, PlaneName: resolved.PlaneName, PaperID: resolved.PaperID,
			Step: resolved.Step, TotalSteps: resolved.TotalSteps, HasMesh: true,
			Layers: resolved.State.Layers, Groups: resolved.State.LayerGroups,
			StateStep: resolved.State.Step, Digest: meta.StateDigest,
		}
		// Keep the JSON response small: the polygon preview comes from
		// fold_state; the mesh buffers come from mesh_*().
		out := meta
		out.LayersPolygon = nil
		return jsonString(out)
	})
}

func cloneBytes(in []byte) []byte {
	if len(in) == 0 {
		return []byte{}
	}
	out := make([]byte, len(in))
	copy(out, in)
	return out
}

// MeshVertices returns the exact f64 xyz vertex buffer built by fold_mesh.
func (b *FoldFlyBridge) MeshVertices() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return cloneBytes(b.meshVertsBuf)
}

// MeshNormals returns the exact f64 xyz unit-normal buffer.
func (b *FoldFlyBridge) MeshNormals() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return cloneBytes(b.meshNormalsBuf)
}

// MeshIndices returns the int32 triangle index buffer.
func (b *FoldFlyBridge) MeshIndices() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return cloneBytes(b.meshIndicesBuf)
}

// MeshFaceIDs returns the int32 per-vertex kernel face IDs.
func (b *FoldFlyBridge) MeshFaceIDs() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return cloneBytes(b.meshFaceIDsBuf)
}

// MeshMeta returns the metadata JSON of the last uploaded mesh.
func (b *FoldFlyBridge) MeshMeta() string {
	return guard(func() string {
		b.mu.Lock()
		defer b.mu.Unlock()
		if !b.meshSet {
			return jsonError(fmt.Errorf("尚无已上传的网格"))
		}
		return jsonString(b.foldMesh)
	})
}

// --- authoritative flight -------------------------------------------------

// Fly runs the authoritative Go flight pipeline and stores the resulting
// samples for chunked display reads. It returns the summary/digest JSON.
func (b *FoldFlyBridge) Fly(requestJSON string) string {
	return guard(func() string {
		req, err := godot.DecodeFlyRequest(requestJSON)
		if err != nil {
			b.clearAfterFailedFly()
			return jsonError(err)
		}
		res, samples, err := godot.RunFly(req)
		if err != nil {
			b.clearAfterFailedFly()
			return jsonError(err)
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		b.samples = samples
		b.fly = res
		b.sampleCount = len(samples)
		b.launch = res.Launch
		return jsonString(res)
	})
}

func (b *FoldFlyBridge) clearAfterFailedFly() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.clearSamplesLocked()
}

// SamplesMeta returns the metadata of the last flight's sample buffer.
func (b *FoldFlyBridge) SamplesMeta() string {
	return guard(func() string {
		b.mu.Lock()
		defer b.mu.Unlock()
		if !b.fly.OK || len(b.samples) == 0 {
			return jsonError(fmt.Errorf("尚无飞行结果"))
		}
		return jsonString(struct {
			OK            bool   `json:"ok"`
			Count         int    `json:"count"`
			RowWidth      int    `json:"rowWidth"`
			Fields        string `json:"fields"`
			BridgeVersion string `json:"bridgeVersion"`
			RequestDigest string `json:"requestDigest"`
			SampleCount   int    `json:"sampleCount"`
		}{
			OK: true, Count: len(b.samples), RowWidth: godot.SampleRowWidth,
			Fields: godot.SampleFieldSpec, BridgeVersion: godot.BridgeVersion,
			RequestDigest: b.fly.RequestDigest, SampleCount: len(b.samples),
		})
	})
}

// SamplesChunk returns samples[offset:offset+count] as exact f64 little-endian
// bytes (SampleRowWidth values per frame). Out-of-range requests return an
// empty PackedByteArray; callers validate against samples_meta().count.
func (b *FoldFlyBridge) SamplesChunk(offset, count int64) []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	if offset < 0 || count < 0 || offset > int64(len(b.samples)) || count > int64(len(b.samples))-offset {
		return []byte{}
	}
	out, err := godot.EncodeSampleRange(b.samples, int(offset), int(count))
	if err != nil {
		return []byte{}
	}
	return out
}

// Reset clears all cached fold/flight state. Safe to call repeatedly and
// between throws; the kernel itself is stateless.
func (b *FoldFlyBridge) Reset() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.clearMeshLocked()
	b.clearSamplesLocked()
	b.launch = godot.LaunchSnapshot{}
	b.foldState = godot.FoldStateResult{}
	b.fly = godot.FlyResult{}
	b.resets++
	return jsonString(struct {
		OK      bool  `json:"ok"`
		Resets  int64 `json:"resets"`
		Samples int   `json:"samples"`
		Faces   int   `json:"faces"`
	}{OK: true, Resets: b.resets, Samples: len(b.samples), Faces: b.meshFaces})
}

// Cancel aborts any pending presentation work. Kernel calls are synchronous,
// so nothing is in flight; cached samples are dropped so a stale trajectory
// can never be played after cancellation.
func (b *FoldFlyBridge) Cancel() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.clearSamplesLocked()
	return jsonString(struct {
		OK       bool `json:"ok"`
		Canceled bool `json:"cancelled"`
		InFlight bool `json:"inFlight"`
	}{OK: true, Canceled: true, InFlight: false})
}

func (b *FoldFlyBridge) clearMeshLocked() {
	b.meshSet = false
	b.meshVertsBuf = nil
	b.meshNormalsBuf = nil
	b.meshIndicesBuf = nil
	b.meshFaceIDsBuf = nil
	b.meshRev = ""
	b.meshFaces = 0
	b.meshVerts = 0
}

func (b *FoldFlyBridge) clearSamplesLocked() {
	b.samples = nil
	b.sampleCount = 0
}

// RuntimeStats reports Go runtime memory after a forced GC so lifecycle
// probes can verify repeated instantiate/fold/fly rounds do not grow the heap.
func (b *FoldFlyBridge) RuntimeStats() string {
	return guard(func() string {
		runtime.GC()
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		b.mu.Lock()
		resets := b.resets
		b.mu.Unlock()
		return jsonString(struct {
			OK         bool   `json:"ok"`
			GoVersion  string `json:"goVersion"`
			HeapAlloc  uint64 `json:"heapAlloc"`
			HeapSys    uint64 `json:"heapSys"`
			HeapInuse  uint64 `json:"heapInuse"`
			TotalAlloc uint64 `json:"totalAlloc"`
			NumGC      uint32 `json:"numGC"`
			Goroutines int    `json:"goroutines"`
			Resets     int64  `json:"resets"`
		}{
			OK: true, GoVersion: runtime.Version(),
			HeapAlloc: ms.HeapAlloc, HeapSys: ms.HeapSys, HeapInuse: ms.HeapInuse,
			TotalAlloc: ms.TotalAlloc, NumGC: ms.NumGC, Goroutines: runtime.NumGoroutine(),
			Resets: resets,
		})
	})
}

// --- legacy W1 probe / Windows shell compatibility ------------------------

// SetLaunch stores the frozen launch snapshot (scene echo only; the
// kernel already consumed the same values for the flight). All values
// arrive as scalars: the binding's packed-array argument path does not
// round-trip reliably in W1 bring-up, scalars do.
func (b *FoldFlyBridge) SetLaunch(angleDeg, speedMps, windMps, crossMps, trim0, trim1, trim2, trim3 float64, modelID, digest string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.launch = godot.LaunchSnapshot{
		AngleDeg: angleDeg, SpeedMps: speedMps, WindMps: windMps, CrossMps: crossMps,
		ModelID: modelID, Digest: digest,
		TrimRaw: [4]float64{trim0, trim1, trim2, trim3},
	}
}

// GetLaunch returns the stored snapshot packed for the HUD display. The
// binding's PackedFloat64Array accessors are typed float32 upstream, so these
// values are display-only and truncated to float32 precision; exact f64
// values come from GetLaunchExact()/Fly(). Never feed this back into scoring.
func (b *FoldFlyBridge) GetLaunch() builtin.PackedFloat64Array {
	b.mu.Lock()
	l := b.launch
	b.mu.Unlock()
	out := builtin.NewPackedFloat64Array()
	for _, v := range []float64{l.AngleDeg, l.SpeedMps, l.WindMps, l.CrossMps, l.TrimRaw[0], l.TrimRaw[1], l.TrimRaw[2], l.TrimRaw[3]} {
		out.PushBack(float32(v))
	}
	return out
}

// GetLaunchExact returns the stored launch snapshot as exact JSON floats.
func (b *FoldFlyBridge) GetLaunchExact() string {
	return guard(func() string {
		b.mu.Lock()
		defer b.mu.Unlock()
		return jsonString(struct {
			OK     bool                 `json:"ok"`
			Launch godot.LaunchSnapshot `json:"launch"`
		}{OK: true, Launch: b.launch})
	})
}

// SetMeshSummary stores the uploaded mesh revision summary (legacy probe).
func (b *FoldFlyBridge) SetMeshSummary(rev string, faceCount, vertexCount int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.meshRev = rev
	b.meshFaces = int(faceCount)
	b.meshVerts = int(vertexCount)
}

// GetMeshSummary returns [faces, verts] of the last uploaded revision.
func (b *FoldFlyBridge) GetMeshSummary() builtin.PackedFloat64Array {
	b.mu.Lock()
	faces, verts := b.meshFaces, b.meshVerts
	b.mu.Unlock()
	out := builtin.NewPackedFloat64Array()
	out.PushBack(float32(faces))
	out.PushBack(float32(verts))
	return out
}

// SetMeshRevision returns the revision string of the last uploaded mesh.
func (b *FoldFlyBridge) GetMeshRevision() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.meshRev
}

// SetSampleCount stores the trajectory length for the legacy pose consumer.
func (b *FoldFlyBridge) SetSampleCount(count int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.sampleCount = int(count)
}

// GetSampleCount returns the stored trajectory length.
func (b *FoldFlyBridge) GetSampleCount() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return int64(b.sampleCount)
}

// --- GDExtension registration --------------------------------------------

func NewFoldFlyBridgeFromOwnerObject(owner *builtin.GodotObject) builtin.GDClass {
	obj := &FoldFlyBridge{}
	obj.SetGodotObjectOwner(owner)
	return obj
}

func registerBridgeTypes() {
	log.Debug("registerBridgeTypes called")
	core.ClassDBRegisterClass(NewFoldFlyBridgeFromOwnerObject, nil, nil, func(t *FoldFlyBridge) {
		// health / catalog
		core.ClassDBBindMethod(t, "Ping", "ping", nil, nil)
		core.ClassDBBindMethod(t, "BridgeInfo", "bridge_info", nil, nil)
		core.ClassDBBindMethod(t, "Catalog", "catalog", nil, nil)
		// fold + mesh
		core.ClassDBBindMethod(t, "FoldState", "fold_state", []string{"request_json"}, nil)
		core.ClassDBBindMethod(t, "FoldMesh", "fold_mesh", []string{"request_json"}, nil)
		core.ClassDBBindMethod(t, "MeshVertices", "mesh_vertices", nil, nil)
		core.ClassDBBindMethod(t, "MeshNormals", "mesh_normals", nil, nil)
		core.ClassDBBindMethod(t, "MeshIndices", "mesh_indices", nil, nil)
		core.ClassDBBindMethod(t, "MeshFaceIDs", "mesh_face_ids", nil, nil)
		core.ClassDBBindMethod(t, "MeshMeta", "mesh_meta", nil, nil)
		core.ClassDBBindMethod(t, "GetMeshRevision", "get_mesh_revision", nil, nil)
		// flight + samples
		core.ClassDBBindMethod(t, "Fly", "fly", []string{"request_json"}, nil)
		core.ClassDBBindMethod(t, "SamplesMeta", "samples_meta", nil, nil)
		core.ClassDBBindMethod(t, "SamplesChunk", "samples_chunk", []string{"offset", "count"}, nil)
		// lifecycle
		core.ClassDBBindMethod(t, "Reset", "reset", nil, nil)
		core.ClassDBBindMethod(t, "Cancel", "cancel", nil, nil)
		core.ClassDBBindMethod(t, "RuntimeStats", "runtime_stats", nil, nil)
		// legacy W1 probe / Windows shell
		core.ClassDBBindMethod(t, "SetLaunch", "set_launch", []string{"angle_deg", "speed_mps", "wind_mps", "cross_mps", "trim0", "trim1", "trim2", "trim3", "model_id", "digest"}, nil)
		core.ClassDBBindMethod(t, "GetLaunch", "get_launch", nil, nil)
		core.ClassDBBindMethod(t, "GetLaunchExact", "get_launch_exact", nil, nil)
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
