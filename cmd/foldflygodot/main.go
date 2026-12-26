// FoldFly kernel bridge: a GDExtension library exposing the pure Go
// kernel (fold/aero/flight/game) to the Godot 4.8 scene layer.
//
// The binding (github.com/godot-go/godot-go) is experimental upstream;
// this package is the only file that touches it. All crossing types and
// validation live in internal/platform/godot so the scene-facing contract
// stays testable without cgo, and a binding swap never reaches the kernel.
//
// Contract (schema 3):
//   - read-only catalog: catalog(), bridge_info(), i18n_catalog(lang)
//   - fold presentation (2D layers): fold_state(json)
//   - folded 3D mesh: fold_mesh(json) then mesh_vertices/normals/indices/face_ids(token)
//     returning exact IEEE-754 binary64 / int32 little-endian PackedByteArrays
//     (the binding's PackedFloat64Array accessors truncate to float32)
//   - authoritative flight: fly(json) then samples_chunk(offset,count,token)
//   - lifecycle: reset(), cancel(), runtime_stats()
//   - legacy W1 probe methods (set_launch/get_launch/...) remain for the
//     Windows shell probe; get_launch_exact() returns the exact f64 snapshot.
//
// Cache identity: every successful mesh upload and flight gets a fresh
// revision token (content revision + monotonic epoch). mesh_meta()/samples_meta()
// report the token and the geometry digest they belong to; every buffer read
// takes the token and returns an empty PackedByteArray on mismatch. Any failed
// mutating call invalidates all cached state, and a successful fold/flight
// clears caches that belong to different geometry, so an old mesh or old
// trajectory can never be presented as the result of a newer operation.
// Kernel calls are synchronous; cancel() drops cached samples and reports
// synchronous=true rather than pretending to interrupt a running computation.
//
// Scores, digests and trajectory samples are computed only by the pure Go
// kernel. Display-side conversions happen at the scene edge and never flow
// back into the kernel.
package main

/*
#cgo CFLAGS: -I${SRCDIR}/../../godot_headers_placeholder

// Godot releases the extension before process exit. Go runtime threads can
// still be executing inside it. Retain the already loaded image for the
// lifetime of the process, without loading another copy or skipping teardown.
#ifdef __APPLE__
#include <stddef.h>
#include <dlfcn.h>
static inline int retainBridgeImage(void) {
    Dl_info image;
    if (!dladdr((void *)&retainBridgeImage, &image)) return 0;
    return dlopen(image.dli_fname, RTLD_NOLOAD | RTLD_LAZY | RTLD_LOCAL) != NULL;
}
#else
static inline int retainBridgeImage(void) { return 1; }
#endif
*/
import "C"

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"runtime"
	"sync"
	"unsafe"

	"foldfly/internal/desktop"
	"foldfly/internal/game"
	"foldfly/internal/game/throwcontrol"
	"foldfly/internal/i18n"
	"foldfly/internal/platform/desktopstore"
	"foldfly/internal/platform/godot"
	"foldfly/internal/strictjson"
	"github.com/godot-go/godot-go/pkg/builtin"
	"github.com/godot-go/godot-go/pkg/core"
	"github.com/godot-go/godot-go/pkg/ffi"
	. "github.com/godot-go/godot-go/pkg/gdclassimpl"
	"github.com/godot-go/godot-go/pkg/log"
)

// globalKernelMu serializes Go kernel calls that use package-level scratch
// state (geomunion etc.) across ALL bridge instances in this process.
var globalKernelMu sync.Mutex

// FoldFlyBridge is the scene-side handle. It embeds NodeImpl so GDScript
// can parent it anywhere in the tree.
type FoldFlyBridge struct {
	NodeImpl

	mu sync.Mutex
	// legacy W1 probe state. C12: the mesh summary probe is isolated from the
	// formal mesh metadata (meshRev/meshFaces/meshVerts); SetMeshSummary only
	// writes these legacy fields and GetMeshSummary/GetMeshRevision prefer the
	// real mesh when a formal mesh is cached.
	launch          godot.LaunchSnapshot
	legacyMeshRev   string
	legacyMeshFaces int
	legacyMeshVerts int
	sampleCount     int

	// formal mesh metadata (FoldMesh / FlightMesh)
	meshRev   string
	meshFaces int
	meshVerts int

	// schema 3 contract state (all populated by the pure Go kernel)
	foldState       godot.FoldStateResult
	foldMesh        godot.FoldMeshResult
	meshVertsBuf    []byte
	meshNormalsBuf  []byte
	meshIndicesBuf  []byte
	meshFaceIDsBuf  []byte
	meshSet         bool
	meshToken       string
	meshStateDigest string
	meshEpoch       uint64

	samples              []godot.SampleFrame
	fly                  godot.FlyResult
	samplesToken         string
	flightGeometryDigest string
	flightEpoch          uint64

	resets int64

	// desktop session controller + OS-locked save store (schema 4+)
	session              *desktop.Session
	sessionFlightID      string
	sessionFlightMeshReq *desktop.MeshRequest
	store                *desktopstore.Store
	// Store/session identity boundary (M7): every open/close bumps
	// storeGeneration and drops the previous session + caches. A session is
	// authorized only for the exact store generation it was created with.
	storeGeneration uint64
	sessionStoreGen uint64
	// sessionSeq increments on every successful SessionNew so a SessionNew
	// failure or SessionAction that started against an older session instance
	// can never wipe or act on a newer one in the same store generation (C11).
	sessionSeq  uint64
	storeLoadOK bool
	requestSeq  uint64
}

// storeOpenEnvelope keeps the OpenResult JSON shape and adds bridge identity
// fields so callers can detect store switching / session invalidation.
type storeOpenEnvelope struct {
	desktopstore.OpenResult
	StoreGeneration    uint64 `json:"store_generation"`
	SessionInvalidated bool   `json:"session_invalidated,omitempty"`
}

// boundStore is the identity captured by one session's persistence callbacks.
type boundStore struct {
	st     *desktopstore.Store
	gen    uint64
	loadOK bool
}

func (b *FoldFlyBridge) newBoundStoreLocked() boundStore {
	return boundStore{st: b.store, gen: b.storeGeneration, loadOK: b.storeLoadOK}
}

func (b *FoldFlyBridge) checkBoundLocked(bs boundStore) error {
	if bs.gen == 0 || b.storeGeneration != bs.gen || b.store != bs.st {
		return fmt.Errorf("存档会话身份已失效：存储已切换或关闭，请重新创建会话并校验存档")
	}
	if bs.st == nil {
		return fmt.Errorf("存档存储尚未打开")
	}
	if !bs.loadOK {
		return fmt.Errorf("存档读取无效或路径异常，当前仅只读查看，禁止写入")
	}
	return nil
}

// Lock discipline: all bound* callbacks are invoked exclusively from
// SessionAction -> b.session.Act(...) while the caller holds b.mu.Lock().
// Re-locking b.mu inside these closures would self-deadlock. The explicit
// checkBoundLocked call verifies store identity/generation under that held lock.
func (b *FoldFlyBridge) boundPersist(bs boundStore) desktop.PersistFunc {
	return func(entries map[string]string) desktop.PersistOutcome {
		if err := b.checkBoundLocked(bs); err != nil {
			return desktop.PersistOutcome{Status: "failed", Error: err.Error()}
		}
		return persistOutcomeFromSave(bs.st.Save(entries))
	}
}

func (b *FoldFlyBridge) boundRecover(bs boundStore) desktop.RecoverFunc {
	return func() desktop.PersistOutcome {
		if err := b.checkBoundLocked(bs); err != nil {
			return desktop.PersistOutcome{Status: "unconfirmed", NeedsRecovery: true, Frozen: true, Error: err.Error()}
		}
		return persistOutcomeFromRecover(bs.st.Recover())
	}
}

func (b *FoldFlyBridge) boundAccept(bs boundStore) desktop.RecoverFunc {
	return func() desktop.PersistOutcome {
		if err := b.checkBoundLocked(bs); err != nil {
			return desktop.PersistOutcome{Status: "unconfirmed", NeedsRecovery: true, Frozen: true, Error: err.Error()}
		}
		return persistOutcomeFromRecoveryChoice(bs.st.AcceptCurrent())
	}
}

func (b *FoldFlyBridge) boundRestore(bs boundStore) desktop.RecoverFunc {
	return func() desktop.PersistOutcome {
		if err := b.checkBoundLocked(bs); err != nil {
			return desktop.PersistOutcome{Status: "unconfirmed", NeedsRecovery: true, Frozen: true, Error: err.Error()}
		}
		return persistOutcomeFromRecoveryChoice(bs.st.RestoreBackup())
	}
}

// persistWarningText extracts only the human-facing warning for the envelope's
// legacy saveWarning field; structured consumers must use Persistence.
func persistWarningText(p desktop.PersistOutcome) string {
	switch p.Status {
	case "saved":
		return p.Warning
	case "unconfirmed", "frozen", "failed":
		if p.Error != "" {
			return p.Error
		}
		return p.Warning
	default:
		return ""
	}
}

// GetClassName/GetParentClassName are declared on the outer type: the
// registration path calls them on a zero-value instance, where the
// promoted NodeImpl methods fault (verified in-engine, W1).
func (b *FoldFlyBridge) GetClassName() string       { return "FoldFlyBridge" }
func (b *FoldFlyBridge) GetParentClassName() string { return "Node" }
func (b *FoldFlyBridge) Self() *FoldFlyBridge       { return b }

// --- JSON helpers ---------------------------------------------------------

type errorPayload struct {
	OK          bool   `json:"ok"`
	Error       string `json:"error"`
	Invalidated bool   `json:"invalidated,omitempty"`
}

func jsonString(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		// 004-1 #4: the fallback itself must be strict JSON (Go %q can emit
		// \xNN escapes that no JSON parser accepts).
		msg, merr := json.Marshal("json encode: " + err.Error())
		if merr != nil {
			msg = []byte(`"json encode failed"`)
		}
		return `{"ok":false,"error":` + string(msg) + `}`
	}
	return string(raw)
}

func jsonError(err error) string {
	if err == nil {
		err = fmt.Errorf("unknown bridge error")
	}
	return jsonString(errorPayload{OK: false, Error: err.Error()})
}

// jsonInvalidated reports a failed mutating call whose failure cleared every
// cached mesh/flight buffer. The scene must treat all previous tokens as stale.
func jsonInvalidated(err error) string {
	if err == nil {
		err = fmt.Errorf("unknown bridge error")
	}
	return jsonString(errorPayload{OK: false, Error: err.Error(), Invalidated: true})
}

// guard runs fn and converts any panic into a loud JSON error instead of
// taking the Godot process down across the cgo boundary. On panic all cached
// mesh/flight buffers are invalidated under the bridge mutex so the
// invalidated=true response is truthful (M7 F3).
func (b *FoldFlyBridge) guard(fn func() string) (out string) {
	// C09: guard takes its own request sequence. A panic only invalidates when
	// this request is still the newest; an older panicking call must not wipe
	// caches/tokens minted by a newer successful request.
	seq := b.nextRequestSeq()
	defer func() {
		if r := recover(); r != nil {
			out = b.failRequest(seq, fmt.Errorf("bridge panic: %v", r))
		}
	}()
	return fn()
}

// guardReadOnly converts a panic in a read-only call into an error JSON
// without destroying valid cached mesh/flight state.
func (b *FoldFlyBridge) guardReadOnly(fn func() string) (out string) {
	defer func() {
		if r := recover(); r != nil {
			out = jsonError(fmt.Errorf("bridge panic: %v", r))
		}
	}()
	return fn()
}

// guardSeq invalidates cached buffers on panic ONLY when seq is still the
// newest request, preventing a superseded request panic from wiping fresh state.
func (b *FoldFlyBridge) guardSeq(seq uint64, fn func() string) (out string) {
	defer func() {
		if r := recover(); r != nil {
			out = b.failRequest(seq, fmt.Errorf("bridge panic: %v", r))
		}
	}()
	return fn()
}

// nextRequestSeq starts a bridge request sequence so a slower/older FoldState,
// FoldMesh or Fly call can never overwrite or invalidate a newer result (M7 F4).
func (b *FoldFlyBridge) nextRequestSeq() uint64 {
	b.mu.Lock()
	b.requestSeq++
	seq := b.requestSeq
	b.mu.Unlock()
	return seq
}

// failRequest invalidates caches only when this request is still the newest;
// a stale failing request must not destroy a newer successful cache.
func (b *FoldFlyBridge) failRequest(seq uint64, err error) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.requestSeq != seq {
		return jsonError(fmt.Errorf("请求已被更新的调用取代: %w", err))
	}
	b.invalidateAllLocked()
	return jsonInvalidated(err)
}

// --- cache identity helpers ----------------------------------------------

func (b *FoldFlyBridge) clearMeshLocked() {
	b.meshSet = false
	b.meshVertsBuf = nil
	b.meshNormalsBuf = nil
	b.meshIndicesBuf = nil
	b.meshFaceIDsBuf = nil
	b.meshRev = ""
	b.meshFaces = 0
	b.meshVerts = 0
	b.meshToken = ""
	b.meshStateDigest = ""
	b.meshEpoch++
	b.foldMesh = godot.FoldMeshResult{}
}

func (b *FoldFlyBridge) clearSamplesLocked() {
	b.samples = nil
	b.sampleCount = 0
	b.samplesToken = ""
	b.flightGeometryDigest = ""
	b.flightEpoch++
	b.fly = godot.FlyResult{}
	b.launch = godot.LaunchSnapshot{}
	b.sessionFlightID = ""
	b.sessionFlightMeshReq = nil
}

// invalidateAllLocked drops every cached result (used on failed mutating
// calls and reset). Tokens minted before this point can never match again.
func (b *FoldFlyBridge) invalidateAllLocked() {
	b.requestSeq++
	b.clearMeshLocked()
	b.clearSamplesLocked()
	b.foldState = godot.FoldStateResult{}
}

// --- health / catalog -----------------------------------------------------

// Ping reports bridge liveness and returns the kernel model tag. The
// scene uses it to choose between the 3D path and the 2D degrade path.
func (b *FoldFlyBridge) Ping() string {
	return godot.BridgeVersion
}

// BridgeInfo returns the contract/health JSON (versions, catalog counts).
func (b *FoldFlyBridge) BridgeInfo() string {
	return b.guardReadOnly(func() string {
		return jsonString(godot.BuildInfo())
	})
}

// Catalog returns the embedded plane/paper/material catalog as JSON.
func (b *FoldFlyBridge) Catalog() string {
	return b.guardReadOnly(func() string {
		cat, err := godot.BuildCatalog()
		if err != nil {
			return jsonError(err)
		}
		return jsonString(cat)
	})
}

// I18nCatalog returns the embedded zh/en UI dictionary as JSON so the native
// scene and the web app share the same copy keys.
func (b *FoldFlyBridge) I18nCatalog(lang string) string {
	return b.guardReadOnly(func() string {
		l := i18n.Language(lang)
		switch l {
		case i18n.ZH, i18n.EN:
		default:
			return jsonError(fmt.Errorf("不支持的语言: %q", lang))
		}
		return jsonString(struct {
			OK         bool              `json:"ok"`
			Language   string            `json:"language"`
			Dictionary map[string]string `json:"dictionary"`
		}{OK: true, Language: string(l), Dictionary: i18n.Dictionary(l)})
	})
}

// --- fold state / mesh ----------------------------------------------------

// FoldState resolves a fold program up to a step and returns its 2D layer
// snapshot (for fold previews). On success it clears cached mesh and samples;
// on failure it invalidates every cached result.
func (b *FoldFlyBridge) FoldState(requestJSON string) string {
	seq := b.nextRequestSeq()
	return b.guardSeq(seq, func() string {
		globalKernelMu.Lock()
		defer globalKernelMu.Unlock()
		req, err := godot.DecodeFoldRequest(requestJSON)
		if err != nil {
			return b.failRequest(seq, err)
		}
		res, err := godot.FoldStateFor(req)
		if err != nil {
			return b.failRequest(seq, err)
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.requestSeq != seq {
			return jsonError(fmt.Errorf("请求已被更新的调用取代"))
		}
		b.clearMeshLocked()
		b.clearSamplesLocked()
		b.foldState = res
		return jsonString(res)
	})
}

// FoldMesh resolves a fold program and uploads its real 3D folded mesh. Empty,
// degenerate or non-finite geometry is rejected with an error JSON. A fresh
// token is minted for the upload; buffers can only be read with that token.
func (b *FoldFlyBridge) FoldMesh(requestJSON string) string {
	seq := b.nextRequestSeq()
	return b.guardSeq(seq, func() string {
		globalKernelMu.Lock()
		defer globalKernelMu.Unlock()
		req, err := godot.DecodeFoldRequest(requestJSON)
		if err != nil {
			return b.failRequest(seq, err)
		}
		resolved, mesh, meta, err := godot.FoldMeshFor(req)
		if err != nil {
			return b.failRequest(seq, err)
		}
		verts, normals, indices, faceIDs, err := godot.EncodeRenderMesh(mesh)
		if err != nil {
			return b.failRequest(seq, err)
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.requestSeq != seq {
			return jsonError(fmt.Errorf("请求已被更新的调用取代"))
		}
		b.clearMeshLocked()
		b.clearSamplesLocked()
		b.meshVertsBuf = verts
		b.meshNormalsBuf = normals
		b.meshIndicesBuf = indices
		b.meshFaceIDsBuf = faceIDs
		b.meshSet = true
		b.meshRev = mesh.Rev
		b.meshFaces = mesh.FaceCount
		b.meshVerts = len(mesh.Vertices)
		b.meshStateDigest = meta.StateDigest
		b.meshToken = fmt.Sprintf("%s#m%d", mesh.Rev, b.meshEpoch)
		meta.Token = b.meshToken
		b.foldMesh = meta
		b.foldState = godot.FoldStateResult{
			OK: true, PlaneID: resolved.PlaneID, PlaneName: resolved.PlaneName, PaperID: resolved.PaperID,
			Step: resolved.Step, TotalSteps: resolved.TotalSteps, HasMesh: true,
			Layers: resolved.State.Layers, Groups: resolved.State.LayerGroups,
			StateStep: resolved.State.Step, Digest: meta.StateDigest,
		}
		// Keep the JSON response small: the polygon preview comes from
		// fold_state; the mesh buffers come from mesh_*() with the token.
		out := meta
		out.LayersPolygon = nil
		return jsonString(out)
	})
}

func finiteFloat(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func trimSpace(s string) string {
	start, end := 0, len(s)
	for start < end && (s[start] == ' ' || s[start] == '\n' || s[start] == '\r' || s[start] == '\t') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\n' || s[end-1] == '\r' || s[end-1] == '\t') {
		end--
	}
	return s[start:end]
}

func cloneBytes(in []byte) []byte {
	if len(in) == 0 {
		return []byte{}
	}
	out := make([]byte, len(in))
	copy(out, in)
	return out
}

func (b *FoldFlyBridge) matchingMeshTokenLocked() string {
	if b.meshSet && b.flightGeometryDigest != "" && b.meshStateDigest == b.flightGeometryDigest {
		return b.meshToken
	}
	return ""
}

func (b *FoldFlyBridge) meshBufferLocked(token string, pick func() []byte) []byte {
	if !b.meshSet || token == "" || token != b.meshToken {
		return []byte{}
	}
	return cloneBytes(pick())
}

// MeshVertices returns the exact f64 xyz vertex buffer for token (empty on a
// stale or missing token).
func (b *FoldFlyBridge) MeshVertices(revision string) []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.meshBufferLocked(revision, func() []byte { return b.meshVertsBuf })
}

// MeshNormals returns the exact f64 xyz unit-normal buffer for token.
func (b *FoldFlyBridge) MeshNormals(revision string) []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.meshBufferLocked(revision, func() []byte { return b.meshNormalsBuf })
}

// MeshIndices returns the int32 triangle index buffer for token.
func (b *FoldFlyBridge) MeshIndices(revision string) []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.meshBufferLocked(revision, func() []byte { return b.meshIndicesBuf })
}

// MeshFaceIDs returns the int32 per-vertex kernel face IDs for token.
func (b *FoldFlyBridge) MeshFaceIDs(revision string) []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.meshBufferLocked(revision, func() []byte { return b.meshFaceIDsBuf })
}

// MeshMeta returns the metadata JSON of the last uploaded mesh, including the
// revision token every buffer read must echo back.
func (b *FoldFlyBridge) MeshMeta() string {
	return b.guard(func() string {
		b.mu.Lock()
		defer b.mu.Unlock()
		if !b.meshSet {
			return jsonError(fmt.Errorf("尚无已上传的网格"))
		}
		out := b.foldMesh
		out.LayersPolygon = nil
		return jsonString(out)
	})
}

// --- authoritative flight -------------------------------------------------

// Fly runs the authoritative Go flight pipeline and stores the resulting
// samples under a fresh flight token. On success, a cached mesh belonging to
// different geometry is dropped; on failure every cached result is invalidated.
func (b *FoldFlyBridge) Fly(requestJSON string) string {
	seq := b.nextRequestSeq()
	return b.guardSeq(seq, func() string {
		globalKernelMu.Lock()
		defer globalKernelMu.Unlock()
		req, err := godot.DecodeFlyRequest(requestJSON)
		if err != nil {
			return b.failRequest(seq, err)
		}
		res, samples, err := godot.RunFly(req)
		if err != nil {
			return b.failRequest(seq, err)
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.requestSeq != seq {
			return jsonError(fmt.Errorf("请求已被更新的调用取代"))
		}
		// A mesh from a different folded geometry must not be presented next
		// to this flight; an identical non-empty geometry keeps its mesh token.
		// 004-2 #1: an empty mesh digest matches nothing, not even an empty
		// flight digest.
		if b.meshSet && (b.meshStateDigest == "" || b.meshStateDigest != res.GeometryDigest) {
			b.clearMeshLocked()
		}
		b.clearSamplesLocked()
		b.samples = samples
		b.fly = res
		b.sampleCount = len(samples)
		b.launch = res.Launch
		b.flightGeometryDigest = res.GeometryDigest
		b.samplesToken = fmt.Sprintf("%s#f%d", res.RequestDigest, b.flightEpoch)
		// C10: the sample token is returned atomically with the flight result
		// (SamplesMeta keeps the same revision for compatibility). Callers never
		// need a second round-trip that could observe a newer flight's token.
		return jsonString(struct {
			godot.FlyResult
			SamplesToken string `json:"samplesToken"`
		}{FlyResult: res, SamplesToken: b.samplesToken})
	})
}

// SamplesMeta returns the metadata and token of the last flight's sample buffer.
func (b *FoldFlyBridge) SamplesMeta() string {
	return b.guard(func() string {
		b.mu.Lock()
		defer b.mu.Unlock()
		if !b.fly.OK || len(b.samples) == 0 {
			return jsonError(fmt.Errorf("尚无飞行结果"))
		}
		return jsonString(struct {
			OK             bool   `json:"ok"`
			Count          int    `json:"count"`
			RowWidth       int    `json:"rowWidth"`
			Fields         string `json:"fields"`
			BridgeVersion  string `json:"bridgeVersion"`
			RequestDigest  string `json:"requestDigest"`
			GeometryDigest string `json:"geometryDigest"`
			Revision       string `json:"revision"`
			SampleCount    int    `json:"sampleCount"`
			MeshRevision   string `json:"meshRevision"`
		}{
			OK: true, Count: len(b.samples), RowWidth: godot.SampleRowWidth,
			Fields: godot.SampleFieldSpec, BridgeVersion: godot.BridgeVersion,
			RequestDigest: b.fly.RequestDigest, GeometryDigest: b.flightGeometryDigest,
			Revision: b.samplesToken, SampleCount: len(b.samples),
			MeshRevision: b.matchingMeshTokenLocked(),
		})
	})
}

// SamplesChunk returns samples[offset:offset+count] as exact f64 little-endian
// bytes (SampleRowWidth values per frame) for the current flight token. A
// stale/missing token or out-of-range request returns an empty PackedByteArray.
func (b *FoldFlyBridge) SamplesChunk(offset, count int64, revision string) []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	if revision == "" || revision != b.samplesToken {
		return []byte{}
	}
	if offset < 0 || count < 0 || offset > int64(len(b.samples)) || count > int64(len(b.samples))-offset {
		return []byte{}
	}
	out, err := godot.EncodeSampleRange(b.samples, int(offset), int(count))
	if err != nil {
		return []byte{}
	}
	return out
}

// Reset clears all cached fold/flight state and mints invalidating epochs.
// Safe to call repeatedly and between throws; the kernel itself is stateless.
func (b *FoldFlyBridge) Reset() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.invalidateAllLocked()
	b.resets++
	return jsonString(struct {
		OK      bool  `json:"ok"`
		Resets  int64 `json:"resets"`
		Samples int   `json:"samples"`
		Faces   int   `json:"faces"`
	}{OK: true, Resets: b.resets, Samples: len(b.samples), Faces: b.meshFaces})
}

// Cancel aborts any pending presentation work. Kernel calls are synchronous,
// so nothing is in flight; cached samples are dropped and the response says
// so explicitly instead of claiming to interrupt Go computation.
func (b *FoldFlyBridge) Cancel() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.requestSeq++
	b.clearSamplesLocked()
	return jsonString(struct {
		OK                 bool `json:"ok"`
		Canceled           bool `json:"cancelled"`
		Synchronous        bool `json:"synchronous"`
		InFlight           bool `json:"inFlight"`
		SamplesInvalidated bool `json:"samplesInvalidated"`
		MeshKept           bool `json:"meshKept"`
	}{OK: true, Canceled: true, Synchronous: true, InFlight: false, SamplesInvalidated: true, MeshKept: b.meshSet})
}

// --- desktop session controller + OS-locked store (schema 4) --------------

type sessionEnvelope struct {
	OK              bool                    `json:"ok"`
	State           desktop.StateView       `json:"state"`
	SaveDirty       bool                    `json:"saveDirty"`
	Saved           bool                    `json:"saved"`
	SaveWarning     string                  `json:"saveWarning,omitempty"`
	Persistence     *desktop.PersistOutcome `json:"persistence,omitempty"`
	PersistFrozen   bool                    `json:"persistFrozen,omitempty"`
	NeedsRecovery   bool                    `json:"needsRecovery,omitempty"`
	FlightID        string                  `json:"flightId"`
	SamplesRevision string                  `json:"samplesRevision"`
	SampleCount     int                     `json:"sampleCount"`
	GeometryDigest  string                  `json:"samplesGeometryDigest,omitempty"`
	ReadOnly        bool                    `json:"readOnly"`
	LockError       string                  `json:"lockError,omitempty"`
	StoreBackend    string                  `json:"storeBackend,omitempty"`
	StoreGeneration uint64                  `json:"storeGeneration,omitempty"`
}

// sessionErrorEnvelope keeps the legacy ok=false/invalidated shape while also
// carrying the structured persistence result, so the UI can distinguish a
// clean rollback (nothing written) from a frozen/unconfirmed publish without
// parsing error text.
type sessionErrorEnvelope struct {
	OK            bool                    `json:"ok"`
	Error         string                  `json:"error"`
	Invalidated   bool                    `json:"invalidated,omitempty"`
	Persistence   *desktop.PersistOutcome `json:"persistence,omitempty"`
	PersistFrozen bool                    `json:"persistFrozen,omitempty"`
	NeedsRecovery bool                    `json:"needsRecovery,omitempty"`
}

func persistOutcomeFromSave(res desktopstore.SaveResult) desktop.PersistOutcome {
	out := desktop.PersistOutcome{
		Status:        res.Status,
		OK:            res.OK,
		Published:     res.Published,
		MainChanged:   res.MainChanged,
		Confirmed:     res.Confirmed,
		NeedsRecovery: res.NeedsRecovery,
		Frozen:        res.Frozen,
		Warning:       res.Warning,
		Error:         res.Error,
		MainSHA256:    res.MainSHA256,
		BackupSHA256:  res.BackupSHA256,
		EntriesDigest: res.EntriesDigest,
	}
	return out
}

func digestOfEntries(entries map[string]string) string {
	if entries == nil {
		return ""
	}
	raw, err := json.Marshal(entries)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func persistOutcomeFromRecover(res desktopstore.RecoverResult) desktop.PersistOutcome {
	out := desktop.PersistOutcome{
		RecoveredEntries: res.Entries,
		Notice:           res.Notice,
		Warning:          res.Warning,
		Error:            res.Error,
		MainSHA256:       res.MainSHA256,
		BackupSHA256:     res.BackupSHA256,
		EntriesDigest:    res.EntriesDigest,
	}
	// F01 structured contract: a store opened without the OS lock reports
	// Status=read_only. A pending transaction is refused read-only (stays
	// frozen); a plain reload without pending is a read-only no_recovery.
	if res.Status == desktopstore.RecoverStatusReadOnly {
		if res.OK && !res.Recovered && !res.Frozen && !res.NeedsRecovery && res.Error == "" &&
			res.EntriesDigest != "" && res.ExpectedEntriesDigest == "" && res.ExpectedMainSHA256 == "" {
			out.Status = "no_recovery"
			out.OK = true
			out.RecoveredEntries = nil
			if out.Notice == "" {
				out.Notice = "当前没有待确认的发布记录，无需恢复"
			}
			return out
		}
		out.Status = "read_only"
		out.OK = false
		out.Confirmed = false
		out.Recovered = false
		out.NeedsRecovery = true
		out.Frozen = true
		out.RecoveredEntries = nil
		if out.Error == "" {
			out.Error = "只读模式：未持有独占存档锁，无法核对或解除待确认保存，写入保持冻结"
		}
		return out
	}
	contradiction := res.Frozen || res.NeedsRecovery || res.Error != "" || res.EntriesDigest == "" || res.MainSHA256 == "" || res.ExpectedMainSHA256 == "" || res.MainSHA256 != res.ExpectedMainSHA256 || res.Entries == nil || digestOfEntries(res.Entries) != res.EntriesDigest
	switch {
	case res.OK && res.Recovered && !contradiction && res.MatchesPending && res.ExpectedEntriesDigest != "" && res.EntriesDigest == res.ExpectedEntriesDigest:
		out.Status = "recovered"
		out.OK = true
		out.Recovered = true
		out.Confirmed = true
	case res.OK && !res.Recovered && !res.Frozen && !res.NeedsRecovery && res.Error == "" && res.EntriesDigest != "" &&
		!res.MatchesPending && res.ExpectedEntriesDigest == "" && res.ExpectedMainSHA256 == "":
		// A clean reload with no pending publish: explicitly "no_recovery",
		// never disguised as saved/confirmed, never able to lift a freeze, and
		// never carrying unverified RecoveredEntries.
		out.Status = "no_recovery"
		out.OK = true
		out.RecoveredEntries = nil
		if out.Notice == "" {
			out.Notice = "当前没有待确认的发布记录，无需恢复"
		}
	case res.Frozen || res.NeedsRecovery || res.Error != "":
		out.Status = "unconfirmed"
		out.OK = false
		out.Confirmed = false
		out.Recovered = false
		out.NeedsRecovery = true
		out.Frozen = true
		out.RecoveredEntries = nil
		if out.Error == "" {
			out.Error = "重新加载主存档未确认，继续保持写入冻结"
		}
	default:
		// Any other answer (including OK+Recovered with missing digest/hash or
		// contradictory flags) is not a confirmed recovery: stay frozen.
		out.Status = "unconfirmed"
		out.OK = false
		out.Confirmed = false
		out.Recovered = false
		out.NeedsRecovery = true
		out.Frozen = true
		out.RecoveredEntries = nil
		if out.Error == "" {
			out.Error = "恢复核对结果不完整或存在矛盾，继续保持写入冻结"
		}
	}
	return out
}

func persistOutcomeFromRecoveryChoice(res desktopstore.RecoverResult) desktop.PersistOutcome {
	out := desktop.PersistOutcome{
		RecoveredEntries: res.Entries,
		Notice:           res.Notice,
		Warning:          res.Warning,
		Error:            res.Error,
		MainSHA256:       res.MainSHA256,
		BackupSHA256:     res.BackupSHA256,
		EntriesDigest:    res.EntriesDigest,
	}
	// F01 structured contract: a read-only store must never accept/restore.
	if res.Status == desktopstore.RecoverStatusReadOnly {
		out.Status = "read_only"
		out.OK = false
		out.Confirmed = false
		out.Recovered = false
		out.NeedsRecovery = true
		out.Frozen = true
		out.RecoveredEntries = nil
		if out.Error == "" {
			out.Error = "只读模式：未持有独占存档锁，无法接受当前主档或恢复备份，写入保持冻结"
		}
		return out
	}
	if res.OK && res.Recovered && (res.Accepted != res.Restored) && (res.Accepted || res.Restored) &&
		!res.Frozen && !res.NeedsRecovery && res.Error == "" && res.EntriesDigest != "" && res.MainSHA256 != "" &&
		res.Entries != nil && digestOfEntries(res.Entries) == res.EntriesDigest {
		out.Status = "recovered"
		out.OK = true
		out.Recovered = true
		out.Confirmed = true
		return out
	}
	out.Status = "unconfirmed"
	out.OK = false
	out.Confirmed = false
	out.Recovered = false
	out.NeedsRecovery = true
	out.Frozen = true
	out.RecoveredEntries = nil
	if out.Error == "" {
		out.Error = "恢复选择未确认，继续保持写入冻结"
	}
	return out
}

// StoreOpen opens the native save directory with an OS-level exclusive lock
// (flock / LockFileEx) and a one-generation backup. Lock contention never
// blocks: the result is read-only with a clear lock_error. Legacy lock paths
// and symlinks are refused conservatively and never modified.
func (b *FoldFlyBridge) StoreOpen(dir string) string {
	return b.guard(func() string {
		b.mu.Lock()
		defer b.mu.Unlock()
		hadSession := b.session != nil
		// Any store switch (success or failure) closes the previous store
		// handle, drops the previous session and invalidates every mesh/sample
		// cache: an old session can never persist into the new store.
		b.invalidateAllLocked()
		if b.store != nil {
			b.store.Close()
			b.store = nil
		}
		b.storeGeneration++
		b.session = nil
		b.sessionStoreGen = 0
		b.storeLoadOK = false
		st := desktopstore.Open(dir)
		loaded := st.Load()
		b.store = st
		b.storeLoadOK = loaded.OK
		return jsonString(storeOpenEnvelope{
			OpenResult: loaded, StoreGeneration: b.storeGeneration,
			SessionInvalidated: hadSession,
		})
	})
}

// StoreClose releases the OS lock, drops the session binding and invalidates
// all caches so no token or persistence callback survives the closed store.
func (b *FoldFlyBridge) StoreClose() string {
	return b.guard(func() string {
		b.mu.Lock()
		defer b.mu.Unlock()
		hadSession := b.session != nil
		b.invalidateAllLocked()
		if b.store != nil {
			b.store.Close()
			b.store = nil
		}
		b.storeGeneration++
		b.storeLoadOK = false
		b.session = nil
		b.sessionStoreGen = 0
		return jsonString(struct {
			OK                 bool   `json:"ok"`
			StoreGeneration    uint64 `json:"store_generation"`
			SessionInvalidated bool   `json:"session_invalidated,omitempty"`
		}{OK: true, StoreGeneration: b.storeGeneration, SessionInvalidated: hadSession})
	})
}

// StoreStatus reports lock/read-only state of the open store.
func (b *FoldFlyBridge) StoreStatus() string {
	return b.guard(func() string {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.store == nil {
			return jsonString(struct {
				OK       bool   `json:"ok"`
				Open     bool   `json:"open"`
				Locked   bool   `json:"locked"`
				ReadOnly bool   `json:"read_only"`
				LockErr  string `json:"lock_error,omitempty"`
				Backend  string `json:"backend,omitempty"`
			}{OK: true, Open: false, Locked: false, ReadOnly: true, LockErr: "存档存储尚未打开"})
		}
		return jsonString(struct {
			OK       bool   `json:"ok"`
			Open     bool   `json:"open"`
			Locked   bool   `json:"locked"`
			ReadOnly bool   `json:"read_only"`
			LockErr  string `json:"lock_error,omitempty"`
			Backend  string `json:"backend,omitempty"`
		}{OK: true, Open: true, Locked: b.store.Locked(), ReadOnly: b.store.ReadOnly() || !b.storeLoadOK, LockErr: b.store.LockError(), Backend: b.store.Backend()})
	})
}

// StoreSave commits entries directly under the held OS lock (strict JSON
// object of string→string, bounded size). Session actions persist through the
// same store inside their transaction; this direct entry is used by storage
// adapter tests and tooling.
func (b *FoldFlyBridge) StoreSave(entriesJSON string) string {
	return b.guard(func() string {
		b.mu.Lock()
		startGen := b.storeGeneration
		b.mu.Unlock()
		entries := map[string]string{}
		if err := strictjson.DecodeWithLimits(trimSpace(entriesJSON), &entries, desktopstore.MaxSaveBytes, 32); err != nil {
			return jsonString(desktopstore.SaveResult{OK: false, Error: "存档 entries JSON 无效: " + err.Error()})
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.store == nil {
			return jsonString(desktopstore.SaveResult{OK: false, Error: "存档存储尚未打开"})
		}
		if b.storeGeneration != startGen {
			return jsonString(desktopstore.SaveResult{OK: false, Error: "存档库已切换或关闭，拒绝迟到的直接保存请求"})
		}
		// 004-3 P1 (false positive): desktopstore.Store.Save independently
		// enforces the sticky load-failure state: unsafe paths, unknown backup
		// state, corrupt backup and lock/identity failures latch s.readOnly
		// and Save refuses them as read_only. Corrupt/empty main WITHOUT a
		// backup is intentionally left writable (S18) so the next Save
		// archives the original bytes as evidence before publishing; that
		// contract is pinned by storage_test.gd and must not be tightened here.
		return jsonString(b.store.Save(entries))
	})
}

// Test-only interleaving seams (nil in production; same-package tests set a
// hook and restore it via t.Cleanup) so C11's late-request checks can be
// exercised deterministically.
var (
	sessionNewBeforeDecodeHook    func(storageJSON string)
	sessionActionBeforeDecodeHook func(actionJSON string)
)

// SessionNew creates the native desktop session over a persisted key/value
// snapshot (JSON object of string→string; empty means fresh storage). Invalid
// input invalidates all caches and drops the session (no stale buffers).
func (b *FoldFlyBridge) SessionNew(storageJSON string) string {
	return b.guard(func() string {
		b.mu.Lock()
		startGen := b.storeGeneration
		startSessionSeq := b.sessionSeq
		b.mu.Unlock()
		if h := sessionNewBeforeDecodeHook; h != nil {
			h(storageJSON)
		}
		entries := map[string]string{}
		if trimmed := trimSpace(storageJSON); trimmed != "" && trimmed != "{}" {
			if err := strictjson.DecodeWithLimits(trimmed, &entries, desktopstore.MaxSaveBytes, 32); err != nil {
				b.mu.Lock()
				// C11: only drop the session if no newer SessionNew has succeeded
				// in this store generation since we started; a late malformed
				// init must not wipe a newer valid session.
				if b.storeGeneration == startGen && b.sessionSeq == startSessionSeq {
					b.invalidateAllLocked()
					b.session = nil
					b.sessionStoreGen = 0
				}
				b.mu.Unlock()
				return jsonInvalidated(fmt.Errorf("存档快照 JSON 无效: %w", err))
			}
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.storeGeneration != startGen {
			return jsonInvalidated(fmt.Errorf("存档库已切换或关闭，拒绝迟到的会话初始化请求"))
		}
		if b.sessionSeq != startSessionSeq {
			return jsonInvalidated(fmt.Errorf("会话已被更新的初始化取代，拒绝迟到请求"))
		}
		b.invalidateAllLocked()
		b.sessionSeq++
		b.session = desktop.NewSession(game.NewMemStorageFrom(entries))
		b.sessionStoreGen = b.storeGeneration
		bs := b.newBoundStoreLocked()
		b.session.SetPersist(b.boundPersist(bs), b.boundRecover(bs))
		b.session.SetStoreRecovery(b.boundAccept(bs), b.boundRestore(bs))
		env := sessionEnvelope{OK: true, State: b.session.View(), StoreGeneration: b.storeGeneration}
		if b.store != nil {
			env.ReadOnly = b.store.ReadOnly() || !b.storeLoadOK
			env.LockError = b.store.LockError()
			env.StoreBackend = b.store.Backend()
			if !b.storeLoadOK {
				msg := "存档读取无效或路径异常，当前仅只读查看，禁止写入"
				if env.LockError != "" {
					msg += "（" + env.LockError + "）"
				}
				env.LockError = msg
			}
			if pending, digest := b.store.PendingInfo(); pending {
				msg := "检测到上次保存未确认完成，写入已冻结；请选择接受经校验的当前主档或恢复已验证备份"
				if digest == "" {
					msg = "检测到损坏/异常的待确认保存标记，写入已冻结；请选择接受当前主档或恢复已验证备份"
				}
				b.session.StartPersistFrozen(digest, msg)
				env.State = b.session.View()
				env.PersistFrozen = true
				env.NeedsRecovery = true
				env.SaveWarning = msg
				p := desktop.PersistOutcome{Status: "frozen", NeedsRecovery: true, Frozen: true, EntriesDigest: digest, Error: msg}
				env.Persistence = &p
			}
		} else {
			env.ReadOnly = true
			env.LockError = "存档存储尚未打开"
		}
		return jsonString(env)
	})
}

// setFlightSamplesLocked stores a newly active/re-emitted flight outcome and
// binds its sample token, metadata and mesh request identity.
func (b *FoldFlyBridge) setFlightSamplesLocked(f *desktop.FlightOutcome, state desktop.StateView) {
	if f == nil {
		return
	}
	fv := f.View
	samples := godot.SamplesFrom(f.Samples)
	// A mesh from a different folded geometry must not survive next to this
	// flight; the same non-empty geometry keeps its mesh token until
	// flight_mesh runs (004-2 #1: empty digest never matches).
	if b.meshSet && (b.meshStateDigest == "" || b.meshStateDigest != f.GeometryDigest) {
		b.clearMeshLocked()
	}
	b.clearSamplesLocked()
	b.flightEpoch++
	b.samples = samples
	b.sampleCount = len(samples)
	b.flightGeometryDigest = f.GeometryDigest
	b.samplesToken = fmt.Sprintf("%s#s%d", f.ID, b.flightEpoch)
	b.sessionFlightID = f.ID
	reqCopy := desktop.MeshRequest{PlaneID: f.MeshReq.PlaneID, PaperID: f.MeshReq.PaperID}
	if len(f.MeshReq.Adjustments) > 0 {
		reqCopy.Adjustments = make(map[string]desktop.CreaseAdjustment, len(f.MeshReq.Adjustments))
		for k, v := range f.MeshReq.Adjustments {
			reqCopy.Adjustments[k] = v
		}
	}
	b.sessionFlightMeshReq = &reqCopy
	b.launch = godot.LaunchSnapshot{
		AngleDeg: fv.Angle, SpeedMps: fv.Speed, WindMps: fv.Wind, CrossMps: fv.Crosswind,
		ModelID: "legacy-empirical-v7", Digest: f.RequestDigest,
	}
	b.fly = godot.FlyResult{
		OK: true, BridgeVersion: godot.BridgeVersion, Model: "legacy-empirical-v7",
		FlightModelVer: 7, FoldEngineVersion: 6,
		PlaneID: fv.PlaneID, PlaneName: fv.PlaneName, PaperID: fv.PaperID,
		GSM: fv.GSM, Grade: fv.Grade, Step: state.Step, TotalSteps: state.TotalSteps,
		Distance: fv.Distance, Duration: fv.Duration, Height: fv.Height, Drift: fv.Drift, Landed: fv.Landed,
		SampleCount: len(samples), SampleRowWidth: godot.SampleRowWidth,
		RequestDigest: f.RequestDigest, GeometryDigest: f.GeometryDigest,
		Aero: fv.Aero,
	}
}

// SessionAction applies one strict JSON scene action inside the session
// transaction. Dirty actions persist through the OS-locked store BEFORE the
// new state is exposed; a persistence failure rolls back the entire session
// and invalidates bridge caches, so the UI state and disk never diverge. After
// a failed action the active flight can be re-emitted only from authoritative
// session state (real samples), never from stale scene bytes.
func (b *FoldFlyBridge) SessionAction(actionJSON string) string {
	return b.guard(func() string {
		b.mu.Lock()
		startSessionSeq := b.sessionSeq
		startStoreGen := b.storeGeneration
		b.mu.Unlock()
		if h := sessionActionBeforeDecodeHook; h != nil {
			h(actionJSON)
		}
		var act desktop.Action
		if err := strictjson.Decode(actionJSON, &act); err != nil {
			b.mu.Lock()
			// C11: invalid JSON only invalidates when it belongs to the current
			// session instance/store generation.
			if b.sessionSeq == startSessionSeq && b.storeGeneration == startStoreGen {
				b.invalidateAllLocked()
				b.mu.Unlock()
				return jsonInvalidated(fmt.Errorf("界面动作 JSON 无效: %w", err))
			}
			b.mu.Unlock()
			// 004-4 P1: a late malformed action from an older session/store
			// generation invalidated nothing; do not report invalidated=true.
			return jsonError(fmt.Errorf("界面动作 JSON 无效且属于已切换的旧会话: %w", err))
		}
		globalKernelMu.Lock()
		defer globalKernelMu.Unlock()
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.session == nil {
			return jsonInvalidated(fmt.Errorf("尚未创建桌面会话"))
		}
		if b.sessionSeq != startSessionSeq {
			// A newer session instance exists: never act on it with a stale
			// action, and do not invalidate the newer session's caches.
			return jsonError(fmt.Errorf("桌面会话已切换，拒绝迟到的界面动作（动作发起时会话序号 %d，当前 %d）", startSessionSeq, b.sessionSeq))
		}
		if b.sessionStoreGen != b.storeGeneration {
			b.invalidateAllLocked()
			b.session = nil
			b.sessionStoreGen = 0
			return jsonInvalidated(fmt.Errorf("桌面会话已失效：存档库已切换或关闭，请重新创建会话并校验存档"))
		}
		out, err := b.session.Act(act)
		if err != nil {
			b.invalidateAllLocked()
			env := sessionErrorEnvelope{OK: false, Error: err.Error(), Invalidated: true, PersistFrozen: out.PersistFrozen}
			if out.Persist.Status != "" {
				p := out.Persist
				env.Persistence = &p
				env.NeedsRecovery = p.NeedsRecovery || p.Frozen
				env.PersistFrozen = env.PersistFrozen || p.Frozen
			}
			return jsonString(env)
		}
		if out.Flight != nil {
			b.setFlightSamplesLocked(out.Flight, out.State)
		} else if out.ActiveFlightID == "" {
			if b.sessionFlightID != "" || b.samplesToken != "" {
				b.clearSamplesLocked()
			}
		} else if out.ActiveFlightID != b.sessionFlightID || b.samplesToken == "" || len(b.samples) == 0 {
			// Re-emit authoritative samples from the session (e.g. replay_last
			// or settle after an earlier failed action cleared bridge caches).
			if active := b.session.ActiveFlightOutcome(); active != nil {
				b.setFlightSamplesLocked(active, out.State)
			} else {
				b.invalidateAllLocked()
				return jsonInvalidated(fmt.Errorf("当前飞行无法从会话恢复真实样本"))
			}
		}
		env := sessionEnvelope{
			OK: true, State: out.State, SaveDirty: out.Dirty, PersistFrozen: out.PersistFrozen,
			Saved:       out.Dirty && b.store != nil && b.storeLoadOK && out.Persist.OK && out.Persist.Status == "saved",
			SaveWarning: persistWarningText(out.Persist),
			FlightID:    out.ActiveFlightID, SamplesRevision: b.samplesToken,
			SampleCount: len(b.samples), GeometryDigest: b.flightGeometryDigest,
			StoreGeneration: b.storeGeneration,
		}
		if out.Persist.Status != "" {
			p := out.Persist
			env.Persistence = &p
			env.NeedsRecovery = p.NeedsRecovery || p.Frozen
			env.PersistFrozen = env.PersistFrozen || p.Frozen
		}
		if b.store != nil {
			env.ReadOnly = b.store.ReadOnly() || !b.storeLoadOK
			env.LockError = b.store.LockError()
			env.StoreBackend = b.store.Backend()
			if !b.storeLoadOK {
				msg := "存档读取无效或路径异常，当前仅只读查看，禁止写入"
				if env.LockError != "" {
					msg += "（" + env.LockError + "）"
				}
				env.LockError = msg
			}
		} else {
			env.ReadOnly = true
			env.LockError = "存档存储尚未打开"
		}
		return jsonString(env)
	})
}

// FoldAnimFrames returns the real Go fold-animation frames for the current
// cursor (the operation about to be performed) at N+1 progress samples.
func (b *FoldFlyBridge) FoldAnimFrames(requestJSON string) string {
	return b.guard(func() string {
		globalKernelMu.Lock()
		defer globalKernelMu.Unlock()
		req, err := godot.DecodeFoldRequest(requestJSON)
		if err != nil {
			return jsonError(err)
		}
		frames, err := godot.FoldAnimFrames(req, 24)
		if err != nil {
			return jsonError(err)
		}
		return jsonString(struct {
			OK     bool                 `json:"ok"`
			Frames []godot.AnimFrameSet `json:"frames"`
		}{OK: true, Frames: frames})
	})
}

// Preview runs the authoritative launch prediction without committing a
// flight, token, history entry or save.
func (b *FoldFlyBridge) Preview(requestJSON string) string {
	return b.guard(func() string {
		globalKernelMu.Lock()
		defer globalKernelMu.Unlock()
		req, err := godot.DecodeFlyRequest(requestJSON)
		if err != nil {
			return jsonError(err)
		}
		res, err := godot.Preview(req)
		if err != nil {
			return jsonError(err)
		}
		return jsonString(res)
	})
}

// ThrowControl maps a slingshot pull to launch parameters using the shared
// internal/game/throwcontrol rules (anchor/pointer in any consistent pixel
// coordinate space; only the pull vector matters).
func (b *FoldFlyBridge) ThrowControl(anchorX, anchorY, pointerX, pointerY float64) string {
	return b.guard(func() string {
		if !finiteFloat(anchorX) || !finiteFloat(anchorY) || !finiteFloat(pointerX) || !finiteFloat(pointerY) {
			return jsonError(fmt.Errorf("拖拽坐标必须为有限数"))
		}
		r := throwcontrol.MapDragToThrow(throwcontrol.Point{X: anchorX, Y: anchorY}, throwcontrol.Point{X: pointerX, Y: pointerY})
		return jsonString(struct {
			OK          bool    `json:"ok"`
			Angle       float64 `json:"angle"`
			Speed       float64 `json:"speed"`
			ChargeRatio float64 `json:"chargeRatio"`
			Ready       bool    `json:"ready"`
			DragDist    float64 `json:"dragDist"`
			PullX       float64 `json:"pullX"`
			PullY       float64 `json:"pullY"`
		}{
			OK: true, Angle: r.Angle, Speed: r.Speed, ChargeRatio: r.ChargeRatio,
			Ready: r.Ready, DragDist: r.DragDist, PullX: r.PullVector.X, PullY: r.PullVector.Y,
		})
	})
}

// FlightMesh builds the exact folded mesh for the active flight token without
// touching its samples. It refuses stale revisions and geometry-digest
// mismatches (clearing any cached mesh) so a replayed flight can never show a
// mesh from another plane/paper/adjustment set.
func (b *FoldFlyBridge) FlightMesh(revision string) string {
	return b.guard(func() string {
		globalKernelMu.Lock()
		defer globalKernelMu.Unlock()
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.session == nil || b.samplesToken == "" || revision == "" || revision != b.samplesToken {
			return jsonError(fmt.Errorf("飞行样本令牌无效或已过期，拒绝构建历史网格"))
		}
		if b.sessionFlightMeshReq == nil || b.flightGeometryDigest == "" {
			// C12: a flight without a frozen mesh request must not leave a stale
			// mesh from another flight/geometry readable under its old token.
			b.clearMeshLocked()
			return jsonError(fmt.Errorf("当前飞行缺少冻结几何请求"))
		}
		req := godot.FoldRequest{PlaneID: b.sessionFlightMeshReq.PlaneID, PaperID: b.sessionFlightMeshReq.PaperID}
		if len(b.sessionFlightMeshReq.Adjustments) > 0 {
			req.Adjustments = make(map[string]godot.OffsetInput, len(b.sessionFlightMeshReq.Adjustments))
			for k, o := range b.sessionFlightMeshReq.Adjustments {
				req.Adjustments[k] = godot.OffsetInput{AX: o.AX, AY: o.AY, BX: o.BX, BY: o.BY}
			}
		}
		resolved, mesh, meta, err := godot.FoldMeshFor(req)
		if err != nil {
			b.clearMeshLocked()
			return jsonError(err)
		}
		if meta.StateDigest != b.flightGeometryDigest {
			b.clearMeshLocked()
			return jsonError(fmt.Errorf("飞行网格几何摘要不匹配（记录 %s，重算 %s），已拒绝显示", b.flightGeometryDigest, meta.StateDigest))
		}
		verts, normals, indices, faceIDs, err := godot.EncodeRenderMesh(mesh)
		if err != nil {
			b.clearMeshLocked()
			return jsonError(err)
		}
		b.clearMeshLocked()
		b.meshEpoch++
		b.meshVertsBuf = verts
		b.meshNormalsBuf = normals
		b.meshIndicesBuf = indices
		b.meshFaceIDsBuf = faceIDs
		b.meshSet = true
		b.meshRev = mesh.Rev
		b.meshFaces = mesh.FaceCount
		b.meshVerts = len(mesh.Vertices)
		b.meshStateDigest = meta.StateDigest
		b.meshToken = fmt.Sprintf("%s#m%d", mesh.Rev, b.meshEpoch)
		meta.Token = b.meshToken
		b.foldMesh = meta
		b.foldState = godot.FoldStateResult{
			OK: true, PlaneID: resolved.PlaneID, PlaneName: resolved.PlaneName, PaperID: resolved.PaperID,
			Step: resolved.Step, TotalSteps: resolved.TotalSteps, HasMesh: true,
			Layers: resolved.State.Layers, Groups: resolved.State.LayerGroups,
			StateStep: resolved.State.Step, Digest: meta.StateDigest,
		}
		out := meta
		out.LayersPolygon = nil
		return jsonString(out)
	})
}

// SessionStorage returns the session's current storage key/value snapshot as
// JSON (diagnostics; persistence now happens inside SessionAction).
func (b *FoldFlyBridge) SessionStorage() string {
	return b.guardReadOnly(func() string {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.session == nil {
			return jsonError(fmt.Errorf("尚未创建桌面会话"))
		}
		if b.sessionStoreGen != b.storeGeneration {
			return jsonError(fmt.Errorf("桌面会话已失效：存储已切换或关闭"))
		}
		return jsonString(struct {
			OK      bool              `json:"ok"`
			Entries map[string]string `json:"entries"`
		}{OK: true, Entries: b.session.StorageSnapshot()})
	})
}

// RuntimeStats reports Go runtime memory after a forced GC so lifecycle
// probes can verify repeated instantiate/fold/fly rounds do not grow the heap.
func (b *FoldFlyBridge) RuntimeStats() string {
	return b.guard(func() string {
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
func finiteOrZero(v float64) float64 {
	// 004-5 #1: legacy probe setters must never store NaN/Inf, which would
	// poison GetLaunch and make GetLaunchExact's JSON encoding fail.
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func (b *FoldFlyBridge) SetLaunch(angleDeg, speedMps, windMps, crossMps, trim0, trim1, trim2, trim3 float64, modelID, digest string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.launch = godot.LaunchSnapshot{
		AngleDeg: finiteOrZero(angleDeg), SpeedMps: finiteOrZero(speedMps), WindMps: finiteOrZero(windMps), CrossMps: finiteOrZero(crossMps),
		ModelID: modelID, Digest: digest,
		TrimRaw: [4]float64{finiteOrZero(trim0), finiteOrZero(trim1), finiteOrZero(trim2), finiteOrZero(trim3)},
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
	return b.guard(func() string {
		b.mu.Lock()
		defer b.mu.Unlock()
		return jsonString(struct {
			OK     bool                 `json:"ok"`
			Launch godot.LaunchSnapshot `json:"launch"`
		}{OK: true, Launch: b.launch})
	})
}

// SetMeshSummary stores the uploaded mesh revision summary for the legacy W1
// probe ONLY (C12). It is isolated from the formal mesh metadata: it never
// writes meshRev/meshFaces/meshVerts and never disturbs the real mesh buffers
// or token, so the probe cannot desynchronise metadata from real geometry.
func (b *FoldFlyBridge) SetMeshSummary(rev string, faceCount, vertexCount int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.legacyMeshRev = rev
	b.legacyMeshFaces = clampNonNegative(faceCount)
	b.legacyMeshVerts = clampNonNegative(vertexCount)
}

// GetMeshSummary returns [faces, verts] of the last uploaded mesh: the formal
// mesh metadata when a real mesh is cached, otherwise the isolated legacy probe
// values (C12 keeps the old contract for the W1 probe).
func (b *FoldFlyBridge) GetMeshSummary() builtin.PackedFloat64Array {
	b.mu.Lock()
	faces, verts := b.legacyMeshFaces, b.legacyMeshVerts
	if b.meshSet {
		faces, verts = b.meshFaces, b.meshVerts
	}
	b.mu.Unlock()
	out := builtin.NewPackedFloat64Array()
	out.PushBack(float32(faces))
	out.PushBack(float32(verts))
	return out
}

// GetMeshRevision returns the content revision string of the last uploaded
// mesh (formal mesh when cached, otherwise the isolated legacy probe value).
func (b *FoldFlyBridge) GetMeshRevision() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.meshSet {
		return b.meshRev
	}
	return b.legacyMeshRev
}

// SetSampleCount stores the trajectory length for the legacy pose consumer.
func clampNonNegative(v int64) int {
	// 004-5 #2: legacy probe counts are non-negative; negative input clamps to 0.
	if v < 0 {
		return 0
	}
	return int(v)
}

func (b *FoldFlyBridge) SetSampleCount(count int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.sampleCount = clampNonNegative(count)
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
		core.ClassDBBindMethod(t, "I18nCatalog", "i18n_catalog", []string{"lang"}, nil)
		// fold + mesh
		core.ClassDBBindMethod(t, "FoldState", "fold_state", []string{"request_json"}, nil)
		core.ClassDBBindMethod(t, "FoldMesh", "fold_mesh", []string{"request_json"}, nil)
		core.ClassDBBindMethod(t, "MeshVertices", "mesh_vertices", []string{"revision"}, nil)
		core.ClassDBBindMethod(t, "MeshNormals", "mesh_normals", []string{"revision"}, nil)
		core.ClassDBBindMethod(t, "MeshIndices", "mesh_indices", []string{"revision"}, nil)
		core.ClassDBBindMethod(t, "MeshFaceIDs", "mesh_face_ids", []string{"revision"}, nil)
		core.ClassDBBindMethod(t, "MeshMeta", "mesh_meta", nil, nil)
		core.ClassDBBindMethod(t, "GetMeshRevision", "get_mesh_revision", nil, nil)
		// flight + samples
		core.ClassDBBindMethod(t, "Fly", "fly", []string{"request_json"}, nil)
		core.ClassDBBindMethod(t, "SamplesMeta", "samples_meta", nil, nil)
		core.ClassDBBindMethod(t, "SamplesChunk", "samples_chunk", []string{"offset", "count", "revision"}, nil)
		// lifecycle
		core.ClassDBBindMethod(t, "Reset", "reset", nil, nil)
		core.ClassDBBindMethod(t, "Cancel", "cancel", nil, nil)
		core.ClassDBBindMethod(t, "RuntimeStats", "runtime_stats", nil, nil)
		// desktop session controller
		core.ClassDBBindMethod(t, "SessionNew", "session_new", []string{"storage_json"}, nil)
		core.ClassDBBindMethod(t, "SessionAction", "session_action", []string{"action_json"}, nil)
		core.ClassDBBindMethod(t, "SessionStorage", "session_storage", nil, nil)
		core.ClassDBBindMethod(t, "FlightMesh", "flight_mesh", []string{"revision"}, nil)
		// OS-locked store (flock / LockFileEx + atomic commit)
		core.ClassDBBindMethod(t, "StoreOpen", "store_open", []string{"dir"}, nil)
		core.ClassDBBindMethod(t, "StoreClose", "store_close", nil, nil)
		core.ClassDBBindMethod(t, "StoreStatus", "store_status", nil, nil)
		core.ClassDBBindMethod(t, "StoreSave", "store_save", []string{"entries_json"}, nil)
		core.ClassDBBindMethod(t, "StoreSetFault", "store_set_fault", []string{"stage"}, nil)
		core.ClassDBBindMethod(t, "SessionSetClock", "session_set_clock", []string{"rfc3339"}, nil)
		// fold animation frames, launch preview and slingshot control
		core.ClassDBBindMethod(t, "FoldAnimFrames", "fold_anim_frames", []string{"request_json"}, nil)
		core.ClassDBBindMethod(t, "Preview", "preview", []string{"request_json"}, nil)
		core.ClassDBBindMethod(t, "ThrowControl", "throw_control", []string{"anchor_x", "anchor_y", "pointer_x", "pointer_y"}, nil)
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
	if C.retainBridgeImage() == 0 {
		fmt.Println("FoldFly: unable to retain the Go bridge for process lifetime")
		return false
	}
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
