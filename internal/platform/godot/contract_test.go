package godot

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"foldfly/internal/fold"
)

func intPtr(v int) *int { return &v }

func decodeF64(t *testing.T, raw []byte) []float64 {
	t.Helper()
	if len(raw)%8 != 0 {
		t.Fatalf("f64 payload length %d not multiple of 8", len(raw))
	}
	out := make([]float64, len(raw)/8)
	for i := range out {
		out[i] = math.Float64frombits(binary.LittleEndian.Uint64(raw[i*8:]))
	}
	return out
}

func TestCatalogComesFromEmbeddedData(t *testing.T) {
	cat, err := BuildCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if cat.BridgeVersion != BridgeVersion || cat.FlightModelVer != 7 || cat.FoldEngineVersion != 6 {
		t.Fatalf("catalog versions wrong: %+v", cat)
	}
	if len(cat.Planes) != 7 || len(cat.Papers) != 7 || len(cat.Grades) != 8 {
		t.Fatalf("catalog counts planes=%d papers=%d grades=%d", len(cat.Planes), len(cat.Papers), len(cat.Grades))
	}
	for _, p := range cat.Planes {
		if len(p.Steps) != p.StepCount {
			t.Errorf("%s steps %d != stepCount %d", p.ID, len(p.Steps), p.StepCount)
		}
		for _, s := range p.Steps {
			if s.Title == "" || s.Description == "" {
				t.Errorf("%s step %d missing title/description", p.ID, s.Index)
			}
		}
	}
	// The catalog must marshal cleanly: the bridge returns it as JSON.
	if _, err := json.Marshal(cat); err != nil {
		t.Fatalf("catalog marshal: %v", err)
	}
}

func TestResolveFoldMatchesKernelReplayForEveryPlane(t *testing.T) {
	index, err := fold.LoadPlaneIndex()
	if err != nil {
		t.Fatal(err)
	}
	for _, info := range index.Planes {
		resolved, err := ResolveFold(FoldRequest{PlaneID: info.ID, PaperID: "a4"})
		if err != nil {
			t.Fatalf("%s resolve: %v", info.ID, err)
		}
		steps, _ := fold.LoadPlaneSteps(info.ID)
		want, err := fold.Replay(fold.Sheet{Width: 0.21, Height: 0.297}, len(steps), steps)
		if err != nil {
			t.Fatal(err)
		}
		if resolved.Step != info.StepCount || len(resolved.State.Layers) != len(want.Layers) {
			t.Fatalf("%s resolved step/layers %d/%d want %d/%d", info.ID, resolved.Step, len(resolved.State.Layers), info.StepCount, len(want.Layers))
		}
		if StateDigest(resolved.State) != StateDigest(want) {
			t.Fatalf("%s state digest differs from direct fold.Replay", info.ID)
		}
		// Intermediate steps are the fold-preview path: no 3D faces yet unless
		// the prefix itself closes the wing-opening step.
		mid, err := ResolveFold(FoldRequest{PlaneID: info.ID, PaperID: "a4", UpToStep: intPtr(1)})
		if err != nil {
			t.Fatalf("%s step1: %v", info.ID, err)
		}
		if mid.Step != 1 || len(mid.State.Layers) < 2 {
			t.Fatalf("%s step1 unexpected state: step=%d layers=%d", info.ID, mid.Step, len(mid.State.Layers))
		}
	}
}

func TestResolveFoldRejectsBadInputs(t *testing.T) {
	cases := []FoldRequest{
		{PlaneID: "nope", PaperID: "a4"},
		{PlaneID: "dart", PaperID: "nope"},
		{PlaneID: "dart", PaperID: "a4", UpToStep: intPtr(-1)},
		{PlaneID: "dart", PaperID: "a4", UpToStep: intPtr(999)},
	}
	for i, c := range cases {
		if _, err := ResolveFold(c); err == nil {
			t.Errorf("case %d: expected rejection for %+v", i, c)
		}
	}
}

func TestFoldMeshIsStrictAndReal(t *testing.T) {
	// All seven embedded planes reach a real, non-empty 3D folded mesh.
	index, _ := fold.LoadPlaneIndex()
	for _, info := range index.Planes {
		resolved, mesh, meta, err := FoldMeshFor(FoldRequest{PlaneID: info.ID, PaperID: "a4"})
		if err != nil {
			t.Fatalf("%s mesh: %v", info.ID, err)
		}
		if len(mesh.Vertices) == 0 || len(mesh.Indices) == 0 || mesh.TriangleCount == 0 {
			t.Fatalf("%s empty mesh", info.ID)
		}
		if meta.Rev != mesh.Rev || meta.Faces != len(resolved.State.ViewFaces3d) {
			t.Fatalf("%s meta mismatch: %+v", info.ID, meta)
		}
		if mesh.TriangleCount != len(mesh.Indices)/3 || len(mesh.Normals) != len(mesh.Vertices) {
			t.Fatalf("%s mesh buffer shape wrong", info.ID)
		}
		for _, n := range mesh.Normals {
			l := math.Hypot(n.X, math.Hypot(n.Y, n.Z))
			if math.Abs(l-1) > 1e-9 {
				t.Fatalf("%s normal not unit: %v", info.ID, l)
			}
		}
		for _, idx := range mesh.Indices {
			if idx < 0 || int(idx) >= len(mesh.Vertices) {
				t.Fatalf("%s index out of range: %d", info.ID, idx)
			}
		}
	}
	// Revision must change when the geometry content changes even with the
	// same step: a committed 2:0 crease offset on dart changes its outline.
	_, baseMesh, _, err := FoldMeshFor(FoldRequest{PlaneID: "dart", PaperID: "a4"})
	if err != nil {
		t.Fatal(err)
	}
	_, meshAdj, _, err := FoldMeshFor(FoldRequest{PlaneID: "dart", PaperID: "a4", Adjustments: map[string]OffsetInput{"2:0": {AX: 0.008, BX: 0.008}}})
	if err != nil {
		t.Fatalf("dart adjusted mesh: %v", err)
	}
	if meshAdj.Rev == baseMesh.Rev || len(meshAdj.Vertices) == 0 {
		t.Fatal("dart 2:0 adjustment did not change mesh rev/content")
	}
	// Same request twice → identical revision (cache key stability).
	_, again, _, err := FoldMeshFor(FoldRequest{PlaneID: "dart", PaperID: "a4"})
	if err != nil || again.Rev != baseMesh.Rev {
		t.Fatalf("mesh rev unstable: %v", err)
	}
}

func TestFoldMeshRejectsEmptyAndDegenerate(t *testing.T) {
	// Step 1 of dart has no deployed 3D faces yet.
	if _, _, _, err := FoldMeshFor(FoldRequest{PlaneID: "dart", PaperID: "a4", UpToStep: intPtr(1)}); err == nil {
		t.Fatal("mesh build for an un-deployed fold state must fail")
	}
	empty := fold.FoldState{Step: 1}
	if _, err := BuildRenderMesh(empty, "x"); err == nil || !strings.Contains(err.Error(), "没有 3D 面片") {
		t.Fatalf("empty state: %v", err)
	}
	short := fold.FoldState{Step: 1, ViewFaces3d: [][]fold.Point3{{{X: 0}, {X: 1}}}}
	if _, err := BuildRenderMesh(short, "x"); err == nil {
		t.Fatal("face with <3 vertices must be rejected")
	}
	degenerate := fold.FoldState{Step: 1, ViewFaces3d: [][]fold.Point3{{{X: 0}, {X: 1}, {X: 2}}}}
	if _, err := BuildRenderMesh(degenerate, "x"); err == nil {
		t.Fatal("collinear face must be rejected")
	}
	nonFinite := fold.FoldState{Step: 1, ViewFaces3d: [][]fold.Point3{{{X: 0}, {X: 1}, {X: math.NaN()}}}}
	if _, err := BuildRenderMesh(nonFinite, "x"); err == nil {
		t.Fatal("non-finite face must be rejected")
	}
}

func TestBinaryEncodersAreExactAndBoundsChecked(t *testing.T) {
	resolved, mesh, meta, err := FoldMeshFor(FoldRequest{PlaneID: "dart", PaperID: "a4"})
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved.State.ViewFaces3d) != meta.Faces {
		t.Fatal("face count drift")
	}
	verts, normals, indices, faceIDs, err := EncodeRenderMesh(mesh)
	if err != nil {
		t.Fatal(err)
	}
	vf := decodeF64(t, verts)
	if len(vf) != len(mesh.Vertices)*3 || len(vf) != meta.VertexBytes/8 {
		t.Fatalf("vertex buffer wrong length: %d", len(vf))
	}
	// Bit-exact binary64 round trip (float32 truncation would fail here).
	for i, v := range mesh.Vertices {
		if math.Float64bits(vf[i*3]) != math.Float64bits(v.X) ||
			math.Float64bits(vf[i*3+1]) != math.Float64bits(v.Y) ||
			math.Float64bits(vf[i*3+2]) != math.Float64bits(v.Z) {
			t.Fatalf("vertex %d lost precision in encoding", i)
		}
	}
	if nf := decodeF64(t, normals); len(nf) != len(mesh.Normals)*3 {
		t.Fatalf("normal buffer length %d", len(nf))
	}
	if len(indices) != len(mesh.Indices)*4 || len(faceIDs) != len(mesh.FaceIDs)*4 {
		t.Fatalf("index buffers wrong size")
	}
	for i, idx := range mesh.Indices {
		if got := int32(binary.LittleEndian.Uint32(indices[i*4:])); got != idx {
			t.Fatalf("index %d decode mismatch: %d != %d", i, got, idx)
		}
	}
	// Encoding rejects malformed meshes rather than emitting corrupt buffers.
	bad := mesh
	bad.Indices = []int32{0, 1, 99999}
	if _, _, _, _, err := EncodeRenderMesh(bad); err == nil {
		t.Fatal("out-of-range index must be rejected")
	}
	bad = mesh
	bad.Vertices = append([]Vec3(nil), mesh.Vertices...)
	bad.Vertices[0].X = math.Inf(1)
	if _, _, _, _, err := EncodeRenderMesh(bad); err == nil {
		t.Fatal("non-finite vertex must be rejected")
	}
}

func TestRunFlyUsesAuthoritativeKernelAndMatchesBaseline(t *testing.T) {
	req := FlyRequest{PlaneID: "dart", PaperID: "a4", GSM: 80, Grade: "copy", Angle: 20, Speed: 15, Wind: 0, Crosswind: 0}
	res, samples, err := RunFly(req)
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || res.BridgeVersion != BridgeVersion || res.Model != "legacy-empirical-v7" || res.FlightModelVer != 7 || res.Seed != 0 || res.FoldEngineVersion != 6 {
		t.Fatalf("result header wrong: %+v", res)
	}
	if !res.Landed || res.SampleCount != len(samples) || res.SampleCount == 0 {
		t.Fatalf("landing/sample count wrong: landed=%v count=%d len=%d", res.Landed, res.SampleCount, len(samples))
	}
	if res.Launch.AngleDeg != 20 || res.Launch.SpeedMps != 15 || res.Launch.ModelID != "legacy-empirical-v7" {
		t.Fatalf("launch snapshot wrong: %+v", res.Launch)
	}
	if res.Aero.Mass <= 0 || res.Aero.Span <= 0 || res.Aero.WingArea <= 0 {
		t.Fatalf("extracted aero not populated: %+v", res.Aero)
	}
	// Frozen Windows baseline (tests/fixed-samples/baseline-go.json) — summary
	// compared at the same 1e-8 band the Go fixed-sample test uses.
	tol := 1e-8
	if math.Abs(res.Distance-14.005611015808642) > tol ||
		math.Abs(res.Duration-2.405608508139446) > tol ||
		math.Abs(res.Height-3.237054191591182) > tol {
		t.Fatalf("summary drifted from frozen baseline: dist=%.12f dur=%.12f h=%.12f", res.Distance, res.Duration, res.Height)
	}
	if res.SampleCount != 76 {
		t.Fatalf("sample count = %d, want 76", res.SampleCount)
	}
	// First sample must be the launch condition computed by the kernel.
	if samples[0].T != 0 || samples[0].Pos.X != 0 || samples[0].Pos.Y != 1.5 {
		t.Fatalf("first sample wrong: %+v", samples[0])
	}
	// Determinism: same request → bit-identical summary, digest and samples.
	res2, samples2, err := RunFly(req)
	if err != nil {
		t.Fatal(err)
	}
	if res2.Distance != res.Distance || res2.Duration != res.Duration || res2.RequestDigest != res.RequestDigest {
		t.Fatal("repeat run changed deterministic summary/digest")
	}
	b1, _ := EncodeSamples(samples)
	b2, _ := EncodeSamples(samples2)
	if string(b1) != string(b2) {
		t.Fatal("repeat run changed sample bytes")
	}
	// A changed input must change the geometry/trim digest.
	changed := req
	changed.Speed = 24
	res3, _, err := RunFly(changed)
	if err != nil {
		t.Fatal(err)
	}
	if res3.RequestDigest == res.RequestDigest || res3.Distance == res.Distance {
		t.Fatal("changed speed did not change digest/distance")
	}
	// Crosswind activates the lateral channel; drift must become non-zero.
	cross := req
	cross.Crosswind = 4
	res4, samples4, err := RunFly(cross)
	if err != nil {
		t.Fatal(err)
	}
	if res4.Drift == 0 {
		t.Fatal("crosswind=4 produced zero drift")
	}
	sawLateral := false
	for _, s := range samples4 {
		if s.Pos.Z != 0 || s.Psi != 0 {
			sawLateral = true
			break
		}
	}
	if !sawLateral {
		t.Fatal("crosswind samples carry no lateral state")
	}
}

func TestRunFlyValidation(t *testing.T) {
	base := FlyRequest{PlaneID: "dart", PaperID: "a4", GSM: 80, Grade: "copy", Angle: 20, Speed: 15}
	mutate := []func(*FlyRequest){
		func(r *FlyRequest) { r.PlaneID = "nope" },
		func(r *FlyRequest) { r.PaperID = "nope" },
		func(r *FlyRequest) { r.GSM = -1 },
		func(r *FlyRequest) { r.GSM = math.NaN() },
		func(r *FlyRequest) { r.Grade = "nope" },
		func(r *FlyRequest) { r.Angle = -1 },
		func(r *FlyRequest) { r.Angle = 76 },
		func(r *FlyRequest) { r.Angle = math.Inf(1) },
		func(r *FlyRequest) { r.Speed = 5 },
		func(r *FlyRequest) { r.Speed = 29 },
		func(r *FlyRequest) { r.Wind = 4.1 },
		func(r *FlyRequest) { r.Crosswind = -4.1 },
		func(r *FlyRequest) { r.Trim.DihedralLeft = 21 },
		func(r *FlyRequest) { r.Model = "other" },
		func(r *FlyRequest) { r.UpToStep = intPtr(-1) },
	}
	for i, fn := range mutate {
		r := base
		fn(&r)
		if _, _, err := RunFly(r); err == nil {
			t.Errorf("mutation %d accepted: %+v", i, r)
		}
	}
	// JSON decode errors surface as errors, never panics.
	if _, err := DecodeFlyRequest(`{"angle":`); err == nil {
		t.Fatal("malformed JSON accepted")
	}
	got, err := DecodeFlyRequest(`{"planeId":"dart","paperId":"a4","gsm":80,"angle":20,"speed":15}`)
	if err != nil || got.PlaneID != "dart" || got.Grade != "" {
		t.Fatalf("valid decode failed: %+v %v", got, err)
	}
}

func f2(f []float64) float64 { return f[2] }

func TestSampleChunkEncoding(t *testing.T) {
	_, samples, err := RunFly(FlyRequest{PlaneID: "dart", PaperID: "a4", GSM: 80, Angle: 20, Speed: 15})
	if err != nil {
		t.Fatal(err)
	}
	full, err := EncodeSamples(samples)
	if err != nil {
		t.Fatal(err)
	}
	if len(full) != len(samples)*SampleRowWidth*8 {
		t.Fatalf("row width mismatch: %d vs %d", len(full), len(samples)*SampleRowWidth*8)
	}
	chunk, err := EncodeSampleRange(samples, 10, 5)
	if err != nil {
		t.Fatal(err)
	}
	if string(chunk) != string(full[10*SampleRowWidth*8:15*SampleRowWidth*8]) {
		t.Fatal("chunk bytes differ from full payload slice")
	}
	if _, err := EncodeSampleRange(samples, len(samples), 1); err == nil {
		t.Fatal("out-of-range chunk accepted")
	}
	if _, err := EncodeSampleRange(samples, -1, 1); err == nil {
		t.Fatal("negative offset accepted")
	}
	// Field order check: row 10 starts with its own t and position.
	want := samples[10]
	f := decodeF64(t, chunk[:SampleRowWidth*8])
	if f[0] != want.T || f[1] != want.Pos.X || f2(f) != want.Pos.Y || f[13] != want.CD {
		t.Fatalf("row layout unexpected: %v want t=%v x=%v y=%v cd=%v", f[:4], want.T, want.Pos.X, want.Pos.Y, want.CD)
	}
}

func TestContractStressRepeatedRuns(t *testing.T) {
	req := FlyRequest{PlaneID: "suzanne", PaperID: "a4", GSM: 80, Angle: 28, Speed: 20}
	var first FlyResult
	for i := 0; i < 100; i++ {
		res, samples, err := RunFly(req)
		if err != nil {
			t.Fatalf("round %d: %v", i, err)
		}
		if i == 0 {
			first = res
			continue
		}
		if res.Distance != first.Distance || res.SampleCount != len(samples) || res.RequestDigest != first.RequestDigest {
			t.Fatalf("round %d drifted from first run", i)
		}
	}
	// Reset is stateless in the pure layer: folding and flying again yields the
	// same result as a fresh process.
	res, _, err := RunFly(req)
	if err != nil || res.Distance != first.Distance {
		t.Fatalf("post-stress run drifted: %v", err)
	}
}

func TestStrictJSONContractRejectsMalformedPayloads(t *testing.T) {
	goodFold := `{"planeId":"dart","paperId":"a4"}`
	if _, err := DecodeFoldRequest(goodFold); err != nil {
		t.Fatalf("valid fold request rejected: %v", err)
	}
	if _, err := DecodeFlyRequest(`{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":15}`); err != nil {
		t.Fatalf("valid fly request rejected: %v", err)
	}
	badFolds := []struct {
		raw, why string
	}{
		{``, "empty"},
		{`   `, "blank"},
		{`null`, "null object"},
		{`[]`, "array"},
		{`"dart"`, "scalar"},
		{`{"planeId":"dart","paperId":"a4"} trailing`, "trailing garbage"},
		{`{"planeId":"dart","paperId":"a4"}{"planeId":"dart"}`, "second object"},
		{`{"planeId":"dart","paperId":"a4","unknown":1}`, "unknown field"},
		{`{"planeId":"dart","paperId":"a4","upToStep":null}`, "null optional field"},
		{`{"planeId":null,"paperId":"a4"}`, "null required field"},
		{`{"planeId":"dart","paperId":"a4","adjustments":null}`, "null adjustments"},
		{`{"planeId":"dart","paperId":"a4","planeId":"suzanne"}`, "duplicate top-level key"},
		{`{"planeId":"dart","paperId":"a4","adjustments":{"2:0":{"ax":0.01,"ax":0.02}}}`, "duplicate nested key"},
		{`{"planeId":"dart","paperId":"a4","upToStep":", "}`, "invalid"},
		{`{"planeId":123,"paperId":"a4"}`, "wrong type"},
		{`{"planeId":"dart","paperId":"a4","upToStep":2.5}`, "non-integer step"},
		{`{"planeId":"dart","paperId":"a4","adjustments":{"bad":{"ax":0.01}}}`, "bad adjustment key"},
		{`{"planeId":"dart","paperId":"a4","adjustments":{"9:0":{"ax":0.01}}}`, "adjustment step out of range"},
		{`{"planeId":"dart","paperId":"a4","adjustments":{"2:5":{"ax":0.01}}}`, "adjustment subOp out of range"},
		{`{"planeId":"dart","paperId":"a4","adjustments":{"2:0":{"ax":0.5}}}`, "adjustment over limit"},
		{`{"planeId":"dart","paperId":"a4","adjustments":{"2:0":{"alpha":0.01}}}`, "unknown adjustment field"},
	}
	for _, c := range badFolds {
		req, err := DecodeFoldRequest(c.raw)
		if err == nil {
			_, err = ResolveFold(req)
		}
		if err == nil {
			t.Errorf("fold request accepted %s: %s", c.why, c.raw)
		}
	}
	badFlies := []struct {
		raw, why string
	}{
		{`null`, "null"},
		{`{"planeId":"dart","paperId":"a4","gsm":80,"angle":20,"speed":15,"extra":true}`, "unknown field"},
		{`{"planeId":"dart","paperId":"a4","gsm":80,"angle":20,"speed":15,"trim":{"dihedralLeft":5,"bogus":1}}`, "unknown trim field"},
		{`{"planeId":"dart","paperId":"a4","gsm":80,"angle":20,"speed":15,"trim":null}`, "null trim"},
		{`{"planeId":"dart","paperId":"a4","gsm":80,"angle":20,"speed":15,"wind":null}`, "null wind"},
		{`{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","grade":"laser","angle":20,"speed":15}`, "duplicate grade"},
		{`{"planeId":"dart","paperId":"a4","gsm":80,"angle":20,"speed":15,}`, "trailing comma"},
		{`{"planeId":"dart","paperId":"a4","gsm":80,"angle":20,"speed":15} {}`, "second object"},
	}
	for _, c := range badFlies {
		if _, err := DecodeFlyRequest(c.raw); err == nil {
			t.Errorf("fly decode accepted %s: %s", c.why, c.raw)
		}
	}
	// Valid adjustments still decode and apply.
	req, err := DecodeFoldRequest(`{"planeId":"dart","paperId":"a4","adjustments":{"2:0":{"ax":0.008,"ay":0,"bx":0.008,"by":0}}}`)
	if err != nil {
		t.Fatalf("valid adjustment rejected: %v", err)
	}
	if _, _, _, err := FoldMeshFor(req); err != nil {
		t.Fatalf("valid adjustment mesh failed: %v", err)
	}
}

func TestFlyGSMContractMatchesGameplayWeights(t *testing.T) {
	base := FlyRequest{PlaneID: "dart", PaperID: "a4", GSM: 80, Grade: "copy", Angle: 20, Speed: 15}
	for _, gsm := range []float64{70, 80, 100} {
		r := base
		r.GSM = gsm
		if _, _, err := RunFly(r); err != nil {
			t.Errorf("gsm %v rejected: %v", gsm, err)
		}
	}
	for _, gsm := range []float64{0, -1, 60, 75, 90, 120, math.NaN(), math.Inf(1)} {
		r := base
		r.GSM = gsm
		if _, _, err := RunFly(r); err == nil {
			t.Errorf("gsm %v accepted; gameplay contract allows 70/80/100 only", gsm)
		}
	}
	// FlyResult carries the geometry digest the bridge uses to bind mesh ↔ flight.
	res, _, err := RunFly(base)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := ResolveFold(FoldRequest{PlaneID: "dart", PaperID: "a4"})
	if err != nil {
		t.Fatal(err)
	}
	if res.GeometryDigest == "" || res.GeometryDigest != StateDigest(resolved.State) {
		t.Fatalf("geometry digest mismatch: %q vs %q", res.GeometryDigest, StateDigest(resolved.State))
	}
	if info := BuildInfo(); info.ContractSchema != ContractSchema || info.BridgeVersion != BridgeVersion {
		t.Fatalf("bridge info schema wrong: %+v", info)
	}
}

func TestFoldAnimFramesUseGoGeometry(t *testing.T) {
	frames, err := FoldAnimFrames(FoldRequest{PlaneID: "dart", PaperID: "a4", UpToStep: intPtr(0), SubOp: intPtr(0)}, 8)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 9 {
		t.Fatalf("expected 9 frame sets, got %d", len(frames))
	}
	if frames[0].Progress != 0 || frames[8].Progress != 1 {
		t.Fatalf("progress endpoints wrong: %v..%v", frames[0].Progress, frames[8].Progress)
	}
	polyCount := 0
	for i, fs := range frames {
		if len(fs.Frames) == 0 {
			t.Fatalf("frame %d has no polygons", i)
		}
		for _, poly := range fs.Frames {
			if len(poly.Points) < 3 {
				t.Fatalf("frame %d polygon has %d points", i, len(poly.Points))
			}
			for _, p := range poly.Points {
				if math.IsNaN(p[0]) || math.IsNaN(p[1]) || math.IsInf(p[0], 0) || math.IsInf(p[1], 0) {
					t.Fatalf("frame %d non-finite point", i)
				}
			}
			polyCount++
		}
	}
	if polyCount < 9 {
		t.Fatalf("too few animated polygons: %d", polyCount)
	}
	// Distinct progress should actually move the paper geometry (nonzero rotation).
	b0, _ := json.Marshal(frames[0].Frames)
	b4, _ := json.Marshal(frames[4].Frames)
	if string(b0) == string(b4) {
		t.Fatal("mid-animation frame equals initial frame")
	}
	// Unfold and multi-op steps resolve their own frames.
	if _, err := FoldAnimFrames(FoldRequest{PlaneID: "dart", PaperID: "a4", UpToStep: intPtr(1), SubOp: intPtr(0)}, 4); err != nil {
		t.Fatalf("unfold frames: %v", err)
	}
	if _, err := FoldAnimFrames(FoldRequest{PlaneID: "dart", PaperID: "a4", UpToStep: intPtr(2), SubOp: intPtr(1)}, 4); err != nil {
		t.Fatalf("multi-op frames: %v", err)
	}
	if _, err := FoldAnimFrames(FoldRequest{PlaneID: "dart", PaperID: "a4", UpToStep: intPtr(6), SubOp: intPtr(0)}, 4); err == nil {
		t.Fatal("completed program must not animate")
	}
	if _, err := FoldAnimFrames(FoldRequest{PlaneID: "dart", PaperID: "a4", UpToStep: intPtr(2), SubOp: intPtr(5)}, 4); err == nil {
		t.Fatal("out-of-range subOp must be rejected")
	}
}

func TestResolveFoldSubOpCursorMatchesStateAtCursor(t *testing.T) {
	// Cursor {2,1}: step 2 completed partially (first of two ops).
	resolved, err := ResolveFold(FoldRequest{PlaneID: "dart", PaperID: "a4", UpToStep: intPtr(2), SubOp: intPtr(1)})
	if err != nil {
		t.Fatal(err)
	}
	steps, _ := fold.LoadPlaneSteps("dart")
	want, err := fold.StateAtCursor(fold.Sheet{Width: 0.21, Height: 0.297}, steps, fold.Cursor{Step: 2, SubOp: 1})
	if err != nil {
		t.Fatal(err)
	}
	if StateDigest(resolved.State) != StateDigest(want) {
		t.Fatal("subOp cursor state differs from fold.StateAtCursor")
	}
	// Partial step differs from boundary {3,0} and {2,0}.
	at2, _ := ResolveFold(FoldRequest{PlaneID: "dart", PaperID: "a4", UpToStep: intPtr(2), SubOp: intPtr(0)})
	at3, _ := ResolveFold(FoldRequest{PlaneID: "dart", PaperID: "a4", UpToStep: intPtr(3), SubOp: intPtr(0)})
	if StateDigest(resolved.State) == StateDigest(at2.State) || StateDigest(resolved.State) == StateDigest(at3.State) {
		t.Fatal("partial subOp state unexpectedly equals step boundary")
	}
	// Completed cursor must use subOp 0 only.
	if _, err := ResolveFold(FoldRequest{PlaneID: "dart", PaperID: "a4", UpToStep: intPtr(6), SubOp: intPtr(1)}); err == nil {
		t.Fatal("completed cursor with subOp>0 accepted")
	}
	if _, err := ResolveFold(FoldRequest{PlaneID: "dart", PaperID: "a4", UpToStep: intPtr(2), SubOp: intPtr(2)}); err == nil {
		t.Fatal("subOp out of range accepted")
	}
}

func TestPreviewIsPureAndMatchesFlight(t *testing.T) {
	req := FlyRequest{PlaneID: "dart", PaperID: "a4", GSM: 80, Grade: "copy", Angle: 20, Speed: 15}
	prev, err := Preview(req)
	if err != nil {
		t.Fatal(err)
	}
	if !prev.OK || prev.SampleCount != 76 || len(prev.Path) != 76 {
		t.Fatalf("preview shape wrong: n=%d path=%d", prev.SampleCount, len(prev.Path))
	}
	res, samples, err := RunFly(req)
	if err != nil {
		t.Fatal(err)
	}
	if prev.Distance != res.Distance || prev.Duration != res.Duration || prev.Height != res.Height ||
		prev.RequestDigest != res.RequestDigest || prev.GeometryDigest != res.GeometryDigest {
		t.Fatalf("preview differs from authoritative flight: %+v vs %+v", prev, res)
	}
	for i, sm := range samples {
		if prev.Path[i][0] != sm.Pos.X || prev.Path[i][1] != sm.Pos.Y || prev.Path[i][2] != sm.Pos.Z {
			t.Fatalf("preview path sample %d differs from kernel sample", i)
		}
	}
	if prev.Path[0] != [3]float64{0, 1.5, 0} {
		t.Fatalf("preview launch point wrong: %v", prev.Path[0])
	}
	// Trim changes preview through the same kernel policy.
	trimReq := req
	trimReq.Trim.DihedralLeft = 10
	trimReq.Trim.DihedralRight = 10
	pt, err := Preview(trimReq)
	if err != nil {
		t.Fatal(err)
	}
	if pt.RequestDigest == prev.RequestDigest || pt.Distance == prev.Distance {
		t.Fatal("trim did not change preview")
	}
	// Invalid requests rejected.
	bad := req
	bad.Speed = 99
	if _, err := Preview(bad); err == nil {
		t.Fatal("invalid preview accepted")
	}
}
