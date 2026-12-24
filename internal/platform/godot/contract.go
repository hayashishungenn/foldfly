package godot

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"regexp"

	"foldfly/internal/aero"
	"foldfly/internal/flight"
	"foldfly/internal/fold"
	"foldfly/internal/game"
	"foldfly/internal/model"
	"foldfly/internal/paper"
	"foldfly/internal/paperdata"
	"foldfly/internal/strictjson"
)

// Bridge contract version reported by the native adapters. The Godot scene
// probes the same tag through Ping, so a stale dylib/DLL is detected instead
// of silently degrading.
const (
	BridgeVersion   = "foldfly-bridge/v7"
	ContractSchema  = 4
	SampleRowWidth  = 14
	SampleFieldSpec = "t,px,py,pz,pitch,psi,phi,vx,vy,vz,alpha,beta,cl,cd"
)

// Throw input bounds are the gameplay contract shared with the web app
// (cmd/foldflyapp sliders and internal/game/throwcontrol).
const (
	MinAngle     = 0.0
	MaxAngle     = 75.0
	MinSpeed     = 6.0
	MaxSpeed     = 28.0
	MaxWind      = 4.0
	MaxCrosswind = 4.0
)

// OffsetInput is the JSON-facing crease offset (fractions of sheet width /
// height). Field names match the web controller's adjustment payload.
type OffsetInput struct {
	AX float64 `json:"ax"`
	AY float64 `json:"ay"`
	BX float64 `json:"bx"`
	BY float64 `json:"by"`
}

// FoldRequest resolves a preset plane program on a real paper sheet up to a
// number of program steps (nil/omitted = the whole program).
type FoldRequest struct {
	PlaneID     string                 `json:"planeId"`
	PaperID     string                 `json:"paperId"`
	UpToStep    *int                   `json:"upToStep,omitempty"`
	SubOp       *int                   `json:"subOp,omitempty"`
	Adjustments map[string]OffsetInput `json:"adjustments,omitempty"`
}

// FlyRequest is the complete immutable input of one scored flight. Geometry
// is resolved from the same embedded plane programs the web app uses; the
// bridge never accepts caller-supplied aero parameters.
type FlyRequest struct {
	PlaneID     string                 `json:"planeId"`
	PaperID     string                 `json:"paperId"`
	GSM         float64                `json:"gsm"`
	Grade       string                 `json:"grade"`
	UpToStep    *int                   `json:"upToStep,omitempty"`
	Adjustments map[string]OffsetInput `json:"adjustments,omitempty"`
	Trim        paper.TrimConfig       `json:"trim"`
	Angle       float64                `json:"angle"`
	Speed       float64                `json:"speed"`
	Wind        float64                `json:"wind"`
	Crosswind   float64                `json:"crosswind"`
	Model       string                 `json:"model,omitempty"`
}

// ResolvedFold is the kernel geometry produced from a FoldRequest.
type ResolvedFold struct {
	PlaneID    string
	PlaneName  string
	PaperID    string
	Sheet      fold.Sheet
	State      fold.FoldState
	Steps      []fold.FoldStep
	Step       int
	TotalSteps int
}

// RenderMesh is the GPU-ready presentation mesh built from one folded state.
// Vertices are per-face (fan triangulated, no shared indices), Normals are the
// unit face normals, Indices index Vertices, FaceIDs maps each vertex back to
// the kernel face index. All coordinates are kernel metres (x right, y up,
// z lateral); the scene converts to Godot axes at the edge.
type RenderMesh struct {
	Rev           string
	Group         string
	Vertices      []Vec3
	Normals       []Vec3
	Indices       []int32
	FaceIDs       []int32
	FaceCount     int
	TriangleCount int
}

// FoldMeshResult is the metadata returned to the scene after fold_mesh.
type FoldMeshResult struct {
	OK            bool           `json:"ok"`
	Rev           string         `json:"rev"`
	Token         string         `json:"token,omitempty"`
	Group         string         `json:"group"`
	PlaneID       string         `json:"planeId"`
	PaperID       string         `json:"paperId"`
	Step          int            `json:"step"`
	TotalSteps    int            `json:"totalSteps"`
	Layers        int            `json:"layers"`
	Faces         int            `json:"faces"`
	Triangles     int            `json:"triangles"`
	Vertices      int            `json:"vertices"`
	VertexBytes   int            `json:"vertexBytes"`
	NormalBytes   int            `json:"normalBytes"`
	IndexBytes    int            `json:"indexBytes"`
	FaceIDBytes   int            `json:"faceIdBytes"`
	StateDigest   string         `json:"stateDigest"`
	LayersPolygon []fold.Polygon `json:"layersPolygon"`
}

// FoldStateResult is the 2D fold presentation result for any step.
type FoldStateResult struct {
	OK         bool           `json:"ok"`
	PlaneID    string         `json:"planeId"`
	PlaneName  string         `json:"planeName"`
	PaperID    string         `json:"paperId"`
	Step       int            `json:"step"`
	TotalSteps int            `json:"totalSteps"`
	HasMesh    bool           `json:"hasMesh"`
	Layers     []fold.Polygon `json:"layers"`
	Groups     []int          `json:"groups"`
	StateStep  int            `json:"stateStep"`
	Digest     string         `json:"digest"`
}

// FlyResult is the authoritative result of one flight. Samples stay in the
// bridge as an exact f64 binary payload (samples_chunk) so per-frame pose
// reads never re-run cgo or lose precision to float32.
type FlyResult struct {
	OK                bool             `json:"ok"`
	BridgeVersion     string           `json:"bridgeVersion"`
	Model             string           `json:"model"`
	FlightModelVer    int              `json:"flightModelVersion"`
	FoldEngineVersion int              `json:"foldEngineVersion"`
	PlaneID           string           `json:"planeId"`
	PlaneName         string           `json:"planeName"`
	PaperID           string           `json:"paperId"`
	GSM               float64          `json:"gsm"`
	Grade             string           `json:"grade"`
	Step              int              `json:"step"`
	TotalSteps        int              `json:"totalSteps"`
	Distance          float64          `json:"distance"`
	Duration          float64          `json:"duration"`
	Height            float64          `json:"height"`
	Drift             float64          `json:"drift"`
	Landed            bool             `json:"landed"`
	SampleCount       int              `json:"sampleCount"`
	SampleRowWidth    int              `json:"sampleRowWidth"`
	RequestDigest     string           `json:"requestDigest"`
	GeometryDigest    string           `json:"geometryDigest"`
	Aero              model.Aero       `json:"aero"`
	Launch            LaunchSnapshot   `json:"launch"`
	Trim              paper.TrimConfig `json:"trim"`
	ShapeKeep         float64          `json:"shapeKeep"`
	Seed              float64          `json:"seed"`
}

// CatalogStep is one presentation row of a plane's fold program.
type CatalogStep struct {
	Index       int    `json:"index"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Kind        string `json:"kind"`
	Unfold      bool   `json:"unfold"`
	OpCount     int    `json:"opCount"`
	OpenToStep  *int   `json:"openToStep,omitempty"`
}

// CatalogPaper is one sheet spec mirrored from paperdata.
type CatalogPaper struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// CatalogPlane is one embedded plane program.
type CatalogPlane struct {
	ID               string        `json:"id"`
	Name             string        `json:"name"`
	StepCount        int           `json:"stepCount"`
	ProgramSignature string        `json:"programSignature"`
	Steps            []CatalogStep `json:"steps"`
}

// Catalog is the read-only kernel catalog the scene renders.
type Catalog struct {
	Schema            int            `json:"schema"`
	BridgeVersion     string         `json:"bridgeVersion"`
	FlightModelVer    int            `json:"flightModelVersion"`
	FoldEngineVersion int            `json:"foldEngineVersion"`
	Model             string         `json:"model"`
	Planes            []CatalogPlane `json:"planes"`
	Papers            []CatalogPaper `json:"papers"`
	Weights           [3]int         `json:"weights"`
	Grades            []paper.Grade  `json:"grades"`
	Bounds            CatalogBounds  `json:"bounds"`
}

// CatalogBounds are the gameplay input limits shared by both front ends.
type CatalogBounds struct {
	MinAngle     float64 `json:"minAngle"`
	MaxAngle     float64 `json:"maxAngle"`
	MinSpeed     float64 `json:"minSpeed"`
	MaxSpeed     float64 `json:"maxSpeed"`
	MaxWind      float64 `json:"maxWind"`
	MaxCrosswind float64 `json:"maxCrosswind"`
	MinGSM       float64 `json:"minGsm"`
	MaxGSM       float64 `json:"maxGsm"`
}

// BridgeInfo is the health/liveness report used by probes and support logs.
type BridgeInfo struct {
	OK                bool   `json:"ok"`
	BridgeVersion     string `json:"bridgeVersion"`
	ContractSchema    int    `json:"contractSchema"`
	FlightModelVer    int    `json:"flightModelVersion"`
	FoldEngineVersion int    `json:"foldEngineVersion"`
	Model             string `json:"model"`
	PlaneCount        int    `json:"planeCount"`
	PaperCount        int    `json:"paperCount"`
	SampleRowWidth    int    `json:"sampleRowWidth"`
	SampleFields      string `json:"sampleFields"`
	CoordinateNote    string `json:"coordinateNote"`
}

// BuildCatalog assembles the embedded plane/paper/material catalog. All data
// comes from the same packages the web app serves (data/planes, paperdata,
// paper), so the two front ends cannot drift.
func BuildCatalog() (Catalog, error) {
	index, err := fold.LoadPlaneIndex()
	if err != nil {
		return Catalog{}, err
	}
	out := Catalog{
		Schema:            ContractSchema,
		BridgeVersion:     BridgeVersion,
		FlightModelVer:    aero.FLIGHT_MODEL_VERSION,
		FoldEngineVersion: game.CurrentFoldEngineVersion,
		Model:             string(aero.ModelLegacyV7),
		Planes:            make([]CatalogPlane, 0, len(index.Planes)),
		Papers:            make([]CatalogPaper, 0, len(paperdata.Papers)),
		Weights:           paperdata.Weights,
		Grades:            paper.Grades,
		Bounds: CatalogBounds{
			MinAngle: MinAngle, MaxAngle: MaxAngle,
			MinSpeed: MinSpeed, MaxSpeed: MaxSpeed,
			MaxWind: MaxWind, MaxCrosswind: MaxCrosswind,
			MinGSM: 70, MaxGSM: 100,
		},
	}
	for _, info := range index.Planes {
		steps, err := fold.LoadPlaneSteps(info.ID)
		if err != nil {
			return Catalog{}, err
		}
		cp := CatalogPlane{
			ID: info.ID, Name: info.Name, StepCount: info.StepCount,
			ProgramSignature: info.ProgramSignature,
			Steps:            make([]CatalogStep, 0, len(steps)),
		}
		for i, st := range steps {
			ops := 1
			kind := st.Kind
			if len(st.Operations) > 0 {
				ops = len(st.Operations)
				if kind == "" {
					kind = st.Operations[0].Kind
				}
			}
			cp.Steps = append(cp.Steps, CatalogStep{
				Index: i, Title: st.Title, Description: st.Description,
				Kind: kind, Unfold: st.Unfold, OpCount: ops, OpenToStep: st.OpenToStep,
			})
		}
		out.Planes = append(out.Planes, cp)
	}
	for _, p := range paperdata.Papers {
		out.Papers = append(out.Papers, CatalogPaper{ID: p.ID, Name: p.Name, Width: p.Width, Height: p.Height})
	}
	return out, nil
}

// ResolveFold validates a FoldRequest and replays the embedded program on the
// chosen sheet. It never invents geometry: every layer comes from fold.Replay.
func ResolveFold(req FoldRequest) (ResolvedFold, error) {
	index, err := fold.LoadPlaneIndex()
	if err != nil {
		return ResolvedFold{}, err
	}
	var info *fold.PlaneInfo
	for i := range index.Planes {
		if index.Planes[i].ID == req.PlaneID {
			info = &index.Planes[i]
			break
		}
	}
	if info == nil {
		return ResolvedFold{}, fmt.Errorf("未知机型: %q", req.PlaneID)
	}
	sheet, ok := paperdata.PaperByID(req.PaperID)
	if !ok {
		return ResolvedFold{}, fmt.Errorf("未知纸张规格: %q", req.PaperID)
	}
	steps, err := fold.LoadPlaneSteps(req.PlaneID)
	if err != nil {
		return ResolvedFold{}, err
	}
	if len(steps) != info.StepCount {
		return ResolvedFold{}, fmt.Errorf("%s 折序步数 %d 与索引 %d 不一致", req.PlaneID, len(steps), info.StepCount)
	}
	if err := validateAdjustments(req.PlaneID, req.Adjustments); err != nil {
		return ResolvedFold{}, err
	}
	if len(req.Adjustments) > 0 {
		adj := make(fold.Adjustments, len(req.Adjustments))
		for key, o := range req.Adjustments {
			adj[key] = fold.CreaseOffset{AX: o.AX, AY: o.AY, BX: o.BX, BY: o.BY}
		}
		steps = fold.AdjustProgram(steps, adj)
	}
	count := len(steps)
	if req.UpToStep != nil {
		if *req.UpToStep < 0 || *req.UpToStep > len(steps) {
			return ResolvedFold{}, fmt.Errorf("折序步数越界: %d（范围 0–%d）", *req.UpToStep, len(steps))
		}
		count = *req.UpToStep
	}
	subOp := 0
	if req.SubOp != nil {
		subOp = *req.SubOp
	}
	if subOp < 0 {
		return ResolvedFold{}, fmt.Errorf("折序子操作越界: %d", subOp)
	}
	if count < len(steps) {
		opCount := 1
		if !steps[count].Unfold && len(steps[count].Operations) > 0 {
			opCount = len(steps[count].Operations)
		}
		if subOp >= opCount {
			return ResolvedFold{}, fmt.Errorf("折序子操作越界: %d（范围 0–%d）", subOp, opCount-1)
		}
	} else if subOp != 0 {
		return ResolvedFold{}, fmt.Errorf("折序已完成，subOp 必须为 0")
	}
	program := steps[:count]
	var state fold.FoldState
	if subOp > 0 {
		state, err = fold.StateAtCursor(fold.Sheet{Width: sheet.Width, Height: sheet.Height}, steps, fold.Cursor{Step: count, SubOp: subOp})
	} else {
		state, err = fold.Replay(fold.Sheet{Width: sheet.Width, Height: sheet.Height}, count, program)
	}
	if err != nil {
		return ResolvedFold{}, err
	}
	return ResolvedFold{
		PlaneID: req.PlaneID, PlaneName: info.Name,
		PaperID: req.PaperID,
		Sheet:   fold.Sheet{Width: sheet.Width, Height: sheet.Height},
		State:   state,
		Steps:   program,
		Step:    count, TotalSteps: len(steps),
	}, nil
}

// StateDigest fingerprints the visible geometry (layer polygons and 3D faces)
// so the scene can prove a cached revision really corresponds to the state.
func StateDigest(st fold.FoldState) string {
	type digestState struct {
		Step        int
		Layers      []fold.Polygon
		Groups      []int
		ViewFaces3d [][]fold.Point3
	}
	raw, err := json.Marshal(digestState{Step: st.Step, Layers: st.Layers, Groups: st.LayerGroups, ViewFaces3d: st.ViewFaces3d})
	if err != nil {
		return "invalid:" + err.Error()
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// faceArea3 returns the Newell area of a 3D polygon (robust for non-planar
// quads emitted by the fold engine).
func faceArea3(pts []fold.Point3) float64 {
	var nx, ny, nz float64
	for i := range pts {
		a, b := pts[i], pts[(i+1)%len(pts)]
		nx += a.Y*b.Z - a.Z*b.Y
		ny += a.Z*b.X - a.X*b.Z
		nz += a.X*b.Y - a.Y*b.X
	}
	return 0.5 * math.Sqrt(nx*nx+ny*ny+nz*nz)
}

// faceNormal3 returns the unit Newell normal of a 3D polygon.
func faceNormal3(pts []fold.Point3) (Vec3, bool) {
	var nx, ny, nz float64
	for i := range pts {
		a, b := pts[i], pts[(i+1)%len(pts)]
		nx += a.Y*b.Z - a.Z*b.Y
		ny += a.Z*b.X - a.X*b.Z
		nz += a.X*b.Y - a.Y*b.X
	}
	l := math.Hypot(nx, math.Hypot(ny, nz))
	if l < 1e-15 || math.IsNaN(l) || math.IsInf(l, 0) {
		return Vec3{}, false
	}
	return Vec3{X: nx / l, Y: ny / l, Z: nz / l}, true
}

// BuildRenderMesh converts ViewFaces3d into a fan-triangulated presentation
// mesh. Empty states, faces with fewer than three vertices, degenerate faces
// and non-finite coordinates are rejected: a placeholder or fake mesh must
// never be presented as the folded paper.
func BuildRenderMesh(st fold.FoldState, group string) (RenderMesh, error) {
	if len(st.ViewFaces3d) == 0 {
		return RenderMesh{}, fmt.Errorf("折叠状态没有 3D 面片（可能尚未完成展翼步骤）")
	}
	mesh := RenderMesh{Group: group}
	hash := sha256.New()
	var scratch [8]byte
	for i, face := range st.ViewFaces3d {
		if len(face) < 3 {
			return RenderMesh{}, fmt.Errorf("第 %d 个面片顶点数不足 3", i)
		}
		for _, p := range face {
			if !finite3(p.X, p.Y, p.Z) {
				return RenderMesh{}, fmt.Errorf("第 %d 个面片含非有限坐标", i)
			}
		}
		if faceArea3(face) < 1e-12 {
			return RenderMesh{}, fmt.Errorf("第 %d 个面片退化（面积为零）", i)
		}
		n, ok := faceNormal3(face)
		if !ok {
			return RenderMesh{}, fmt.Errorf("第 %d 个面片法线退化", i)
		}
		base := int32(len(mesh.Vertices))
		for _, p := range face {
			mesh.Vertices = append(mesh.Vertices, Vec3{X: p.X, Y: p.Y, Z: p.Z})
			mesh.Normals = append(mesh.Normals, n)
			mesh.FaceIDs = append(mesh.FaceIDs, int32(i))
			binary.LittleEndian.PutUint64(scratch[:], math.Float64bits(p.X))
			hash.Write(scratch[:])
			binary.LittleEndian.PutUint64(scratch[:], math.Float64bits(p.Y))
			hash.Write(scratch[:])
			binary.LittleEndian.PutUint64(scratch[:], math.Float64bits(p.Z))
			hash.Write(scratch[:])
		}
		for k := 1; k+1 < len(face); k++ {
			mesh.Indices = append(mesh.Indices, base, base+int32(k), base+int32(k+1))
		}
	}
	if len(mesh.Indices) == 0 {
		return RenderMesh{}, fmt.Errorf("网格没有三角面")
	}
	mesh.FaceCount = len(st.ViewFaces3d)
	mesh.TriangleCount = len(mesh.Indices) / 3
	mesh.Rev = fmt.Sprintf("s%d|lay%d|face%d|v%d|h%s", st.Step, len(st.Layers), mesh.FaceCount, len(mesh.Vertices), hex.EncodeToString(hash.Sum(nil))[:12])
	return mesh, nil
}

// EncodeFloat64s packs values little-endian (IEEE-754 binary64). Godot decodes
// them with PackedByteArray.to_float64_array(), which avoids the binding's
// float32 truncation on PackedFloat64Array element accessors.
func EncodeFloat64s(values []float64) []byte {
	out := make([]byte, len(values)*8)
	for i, v := range values {
		binary.LittleEndian.PutUint64(out[i*8:], math.Float64bits(v))
	}
	return out
}

// EncodeInt32s packs indices little-endian.
func EncodeInt32s(values []int32) []byte {
	out := make([]byte, len(values)*4)
	for i, v := range values {
		binary.LittleEndian.PutUint32(out[i*4:], uint32(v))
	}
	return out
}

// EncodeRenderMesh serializes a RenderMesh into exact binary buffers.
func EncodeRenderMesh(mesh RenderMesh) (verts, normals, indices, faceIDs []byte, err error) {
	for i, v := range mesh.Vertices {
		if !finite3(v.X, v.Y, v.Z) {
			return nil, nil, nil, nil, fmt.Errorf("网格顶点 %d 非有限", i)
		}
	}
	for i, n := range mesh.Normals {
		if !finite3(n.X, n.Y, n.Z) {
			return nil, nil, nil, nil, fmt.Errorf("网格法线 %d 非有限", i)
		}
	}
	if len(mesh.Normals) != len(mesh.Vertices) || len(mesh.FaceIDs) != len(mesh.Vertices) {
		return nil, nil, nil, nil, fmt.Errorf("网格缓冲区长度不一致")
	}
	for i, idx := range mesh.Indices {
		if idx < 0 || int(idx) >= len(mesh.Vertices) {
			return nil, nil, nil, nil, fmt.Errorf("网格索引 %d 越界: %d", i, idx)
		}
	}
	vf := make([]float64, 0, len(mesh.Vertices)*3)
	nf := make([]float64, 0, len(mesh.Normals)*3)
	for i := range mesh.Vertices {
		vf = append(vf, mesh.Vertices[i].X, mesh.Vertices[i].Y, mesh.Vertices[i].Z)
		nf = append(nf, mesh.Normals[i].X, mesh.Normals[i].Y, mesh.Normals[i].Z)
	}
	return EncodeFloat64s(vf), EncodeFloat64s(nf), EncodeInt32s(mesh.Indices), EncodeInt32s(mesh.FaceIDs), nil
}

// EncodeSamples packs trajectory frames row-major:
// t,px,py,pz,pitch,psi,phi,vx,vy,vz,alpha,beta,cl,cd (SampleRowWidth f64 each).
// Non-finite values are rejected so corrupt trajectories never reach a HUD.
func EncodeSamples(samples []SampleFrame) ([]byte, error) {
	out := make([]float64, 0, len(samples)*SampleRowWidth)
	for i, s := range samples {
		row := [SampleRowWidth]float64{
			s.T, s.Pos.X, s.Pos.Y, s.Pos.Z, s.Pitch, s.Psi, s.Phi,
			s.Vel.X, s.Vel.Y, s.Vel.Z, s.Alpha, s.Beta, s.CL, s.CD,
		}
		for j, v := range row {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return nil, fmt.Errorf("样本 %d 字段 %d 非有限", i, j)
			}
		}
		out = append(out, row[:]...)
	}
	return EncodeFloat64s(out), nil
}

// EncodeSampleRange packs samples[offset:offset+count] for chunked reads.
func EncodeSampleRange(samples []SampleFrame, offset, count int) ([]byte, error) {
	if offset < 0 || count < 0 || offset > len(samples) || offset+count > len(samples) {
		return nil, fmt.Errorf("样本区间越界: offset=%d count=%d len=%d", offset, count, len(samples))
	}
	return EncodeSamples(samples[offset : offset+count])
}

// FoldStateFor returns the 2D presentation snapshot for any step.
func FoldStateFor(req FoldRequest) (FoldStateResult, error) {
	resolved, err := ResolveFold(req)
	if err != nil {
		return FoldStateResult{}, err
	}
	return FoldStateResult{
		OK:         true,
		PlaneID:    resolved.PlaneID,
		PlaneName:  resolved.PlaneName,
		PaperID:    resolved.PaperID,
		Step:       resolved.Step,
		TotalSteps: resolved.TotalSteps,
		HasMesh:    len(resolved.State.ViewFaces3d) > 0,
		Layers:     resolved.State.Layers,
		Groups:     resolved.State.LayerGroups,
		StateStep:  resolved.State.Step,
		Digest:     StateDigest(resolved.State),
	}, nil
}

// FoldMeshFor resolves the requested fold state and builds its strict
// presentation mesh.
func FoldMeshFor(req FoldRequest) (ResolvedFold, RenderMesh, FoldMeshResult, error) {
	resolved, err := ResolveFold(req)
	if err != nil {
		return ResolvedFold{}, RenderMesh{}, FoldMeshResult{}, err
	}
	mesh, err := BuildRenderMesh(resolved.State, "folded")
	if err != nil {
		return ResolvedFold{}, RenderMesh{}, FoldMeshResult{}, err
	}
	verts, normals, indices, faceIDs, err := EncodeRenderMesh(mesh)
	if err != nil {
		return ResolvedFold{}, RenderMesh{}, FoldMeshResult{}, err
	}
	meta := FoldMeshResult{
		OK:            true,
		Rev:           mesh.Rev,
		Group:         mesh.Group,
		PlaneID:       resolved.PlaneID,
		PaperID:       resolved.PaperID,
		Step:          resolved.Step,
		TotalSteps:    resolved.TotalSteps,
		Layers:        len(resolved.State.Layers),
		Faces:         mesh.FaceCount,
		Triangles:     mesh.TriangleCount,
		Vertices:      len(mesh.Vertices),
		VertexBytes:   len(verts),
		NormalBytes:   len(normals),
		IndexBytes:    len(indices),
		FaceIDBytes:   len(faceIDs),
		StateDigest:   StateDigest(resolved.State),
		LayersPolygon: resolved.State.Layers,
	}
	return resolved, mesh, meta, nil
}

// ValidateFlyRequest enforces the gameplay input contract before the kernel
// runs. Bounds mirror throwcontrol / the web sliders and paper/material rules.
func ValidateFlyRequest(req FlyRequest) error {
	if _, ok := paperdata.PaperByID(req.PaperID); !ok {
		return fmt.Errorf("未知纸张规格: %q", req.PaperID)
	}
	grade := req.Grade
	if grade == "" {
		grade = string(paper.GradeCopy)
	}
	if !paper.IsGradeID(paper.GradeID(grade)) {
		return fmt.Errorf("未知纸张材质: %q", grade)
	}
	if !game.ValidGSM(req.GSM) {
		return fmt.Errorf("纸张克重仅支持 70/80/100 gsm: %v", req.GSM)
	}
	if _, err := paper.NewMaterialProfile(paper.GradeID(grade), req.GSM); err != nil {
		return err
	}
	if _, err := fold.LoadPlaneIndex(); err != nil {
		return err
	}
	if err := validateAdjustments(req.PlaneID, req.Adjustments); err != nil {
		return err
	}
	for name, v := range map[string]float64{
		"angle": req.Angle, "speed": req.Speed, "wind": req.Wind, "crosswind": req.Crosswind,
	} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("%s 必须是有限数", name)
		}
	}
	if req.Angle < MinAngle || req.Angle > MaxAngle {
		return fmt.Errorf("投掷角度必须在 %g–%g° 内", MinAngle, MaxAngle)
	}
	if req.Speed < MinSpeed || req.Speed > MaxSpeed {
		return fmt.Errorf("投掷力度必须在 %g–%g m/s 内", MinSpeed, MaxSpeed)
	}
	if req.Wind < -MaxWind || req.Wind > MaxWind {
		return fmt.Errorf("风速必须在 ±%g m/s 内", MaxWind)
	}
	if req.Crosswind < -MaxCrosswind || req.Crosswind > MaxCrosswind {
		return fmt.Errorf("侧风必须在 ±%g m/s 内", MaxCrosswind)
	}
	if _, err := paper.ValidateTrim(req.Trim); err != nil {
		return err
	}
	if req.Model != "" && aero.ModelID(req.Model) != aero.ModelLegacyV7 {
		return fmt.Errorf("不支持的飞行模型: %s", req.Model)
	}
	if req.UpToStep != nil {
		steps, err := fold.LoadPlaneSteps(req.PlaneID)
		if err != nil {
			return err
		}
		if *req.UpToStep < 0 || *req.UpToStep > len(steps) {
			return fmt.Errorf("折序步数越界: %d（范围 0–%d）", *req.UpToStep, len(steps))
		}
	}
	return nil
}

// RunFly resolves geometry through the embedded plane program and runs the
// authoritative flight pipeline (aero.Extract -> paper trim/options ->
// aero.Simulate). The returned samples and summary are the only source of
// official scores; the scene only displays them.
func RunFly(req FlyRequest) (FlyResult, []SampleFrame, error) {
	if err := ValidateFlyRequest(req); err != nil {
		return FlyResult{}, nil, err
	}
	planReq := FoldRequest{PlaneID: req.PlaneID, PaperID: req.PaperID, UpToStep: req.UpToStep, Adjustments: req.Adjustments}
	resolved, err := ResolveFold(planReq)
	if err != nil {
		return FlyResult{}, nil, err
	}
	grade := req.Grade
	if grade == "" {
		grade = string(paper.GradeCopy)
	}
	shapeKeep, err := paper.ShapeKeepForGrade(paper.GradeID(grade))
	if err != nil {
		return FlyResult{}, nil, err
	}
	modelID := aero.ModelLegacyV7
	if req.Model != "" {
		modelID = aero.ModelID(req.Model)
	}
	throw := model.Throw{Angle: req.Angle, Speed: req.Speed, Wind: req.Wind, Crosswind: req.Crosswind}
	freq := flight.Request{
		Geometry:  resolved.State,
		GSM:       req.GSM,
		Trim:      req.Trim,
		ShapeKeep: shapeKeep,
		Throw:     throw,
		Model:     modelID,
	}
	prepared, err := flight.Prepare(freq)
	if err != nil {
		return FlyResult{}, nil, err
	}
	out, err := flight.Run(prepared)
	if err != nil {
		return FlyResult{}, nil, err
	}
	samples := SamplesFrom(out.Samples)
	if _, err := EncodeSamples(samples); err != nil {
		return FlyResult{}, nil, err
	}
	digest := freq.Digest()
	res := FlyResult{
		OK:                true,
		BridgeVersion:     BridgeVersion,
		Model:             string(modelID),
		FlightModelVer:    aero.FLIGHT_MODEL_VERSION,
		FoldEngineVersion: game.CurrentFoldEngineVersion,
		PlaneID:           resolved.PlaneID,
		PlaneName:         resolved.PlaneName,
		PaperID:           resolved.PaperID,
		GSM:               req.GSM,
		Grade:             grade,
		Step:              resolved.Step,
		TotalSteps:        resolved.TotalSteps,
		Distance:          out.Distance,
		Duration:          out.Duration,
		Height:            out.Height,
		Drift:             out.Drift,
		Landed:            out.Landed,
		SampleCount:       len(samples),
		SampleRowWidth:    SampleRowWidth,
		RequestDigest:     digest,
		GeometryDigest:    StateDigest(resolved.State),
		Aero:              prepared.Aero,
		Launch: LaunchSnapshot{
			AngleDeg: req.Angle, SpeedMps: req.Speed, WindMps: req.Wind, CrossMps: req.Crosswind,
			ModelID: string(modelID), Digest: digest,
			TrimRaw: [4]float64{req.Trim.DihedralLeft, req.Trim.DihedralRight, req.Trim.Winglet, req.Trim.TrailingEdge},
		},
		Trim:      req.Trim,
		ShapeKeep: shapeKeep,
		// The v7 gameplay environment pins the gust seed to zero (aero.Environment
		// default); it is reported here so recordings can assert it.
		Seed: 0,
	}
	return res, samples, nil
}

// BuildInfo returns the static bridge health report.
func BuildInfo() BridgeInfo {
	planes := 0
	if index, err := fold.LoadPlaneIndex(); err == nil {
		planes = len(index.Planes)
	}
	return BridgeInfo{
		OK:                true,
		BridgeVersion:     BridgeVersion,
		ContractSchema:    ContractSchema,
		FlightModelVer:    aero.FLIGHT_MODEL_VERSION,
		FoldEngineVersion: game.CurrentFoldEngineVersion,
		Model:             string(aero.ModelLegacyV7),
		PlaneCount:        planes,
		PaperCount:        len(paperdata.Papers),
		SampleRowWidth:    SampleRowWidth,
		SampleFields:      SampleFieldSpec,
		CoordinateNote:    "kernel: x right, y up, z lateral; scene converts to Godot axes at the edge",
	}
}

// AnimPoly is one animated paper polygon in sheet metres.
type AnimPoly struct {
	Points  [][2]float64 `json:"points"`
	Back    bool         `json:"back"`
	Opacity float64      `json:"opacity"`
}

// AnimFrameSet is one animation frame set at a normalized progress value.
type AnimFrameSet struct {
	Progress float64    `json:"progress"`
	Frames   []AnimPoly `json:"frames"`
}

// FoldAnimFrames renders the real Go fold-animation frames for the current
// cursor (the operation about to be performed) at frames+1 progress values in
// [0,1]. The scene plays these frames over 800 ms instead of inventing motion.
func FoldAnimFrames(req FoldRequest, frames int) ([]AnimFrameSet, error) {
	if frames < 1 {
		frames = 1
	}
	if frames > 64 {
		frames = 64
	}
	if req.UpToStep == nil {
		return nil, fmt.Errorf("动画请求必须指定当前 cursor 步")
	}
	if req.SubOp != nil && *req.SubOp < 0 {
		return nil, fmt.Errorf("折序子操作越界")
	}
	resolved, err := ResolveFold(req)
	if err != nil {
		return nil, err
	}
	sh := resolved.Sheet
	steps, err := fold.LoadPlaneSteps(req.PlaneID)
	if err != nil {
		return nil, err
	}
	if len(req.Adjustments) > 0 {
		adj := make(fold.Adjustments, len(req.Adjustments))
		for k, o := range req.Adjustments {
			adj[k] = fold.CreaseOffset{AX: o.AX, AY: o.AY, BX: o.BX, BY: o.BY}
		}
		steps = fold.AdjustProgram(steps, adj)
	}
	cursor := fold.Cursor{Step: *req.UpToStep}
	if req.SubOp != nil {
		cursor.SubOp = *req.SubOp
	}
	if cursor.Step >= len(steps) {
		return nil, fmt.Errorf("折序已完成，没有可播放的折叠动画")
	}
	stepDef := steps[cursor.Step]
	state, err := fold.StateAtCursor(sh, steps, cursor)
	if err != nil {
		return nil, err
	}
	ops := stepDef.Operations
	if len(ops) == 0 {
		ops = []fold.FoldOperation{stepDef.FoldOperation}
	}
	sub := cursor.SubOp
	if sub > len(ops)-1 {
		sub = len(ops) - 1
	}
	single := stepDef
	single.FoldOperation = ops[sub]
	single.Operations = nil
	toPolys := func(in []fold.AnimFrame) []AnimPoly {
		out := make([]AnimPoly, 0, len(in))
		for _, f := range in {
			pts := make([][2]float64, 0, len(f.Polygon))
			for _, v := range f.Polygon {
				if !finite3(v.X, v.Y, 0) {
					continue
				}
				pts = append(pts, [2]float64{v.X, v.Y})
			}
			out = append(out, AnimPoly{Points: pts, Back: f.Back, Opacity: f.Opacity})
		}
		return out
	}
	out := make([]AnimFrameSet, 0, frames+1)
	for i := 0; i <= frames; i++ {
		p := float64(i) / float64(frames)
		var af []fold.AnimFrame
		switch {
		case stepDef.Unfold && cursor.Step > 0:
			before, rerr := fold.Replay(sh, cursor.Step-1, steps)
			if rerr != nil {
				return nil, rerr
			}
			af, err = fold.UnfoldFrameAnim(before, sh, steps[cursor.Step-1], p)
		case stepDef.OpenToStep != nil && sub == len(ops)-1:
			opened, rerr := fold.Replay(sh, cursor.Step+1, steps)
			if rerr == nil && len(opened.WingLayers) > 0 {
				af, err = fold.WingOpeningFrameAnim(state, sh, single, opened.WingLayers, p)
				if err != nil {
					af, err = fold.FoldFrameAnim(state, sh, single, p)
				}
			} else {
				af, err = fold.FoldFrameAnim(state, sh, single, p)
			}
		default:
			af, err = fold.FoldFrameAnim(state, sh, single, p)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, AnimFrameSet{Progress: p, Frames: toPolys(af)})
	}
	return out, nil
}

// PreviewResult is a non-committing Go preview trajectory for the launch pad.
type PreviewResult struct {
	OK             bool         `json:"ok"`
	Distance       float64      `json:"distance"`
	Duration       float64      `json:"duration"`
	Height         float64      `json:"height"`
	Drift          float64      `json:"drift"`
	Landed         bool         `json:"landed"`
	SampleCount    int          `json:"sampleCount"`
	RequestDigest  string       `json:"requestDigest"`
	GeometryDigest string       `json:"geometryDigest"`
	Path           [][3]float64 `json:"path"`
}

// Preview runs the authoritative pipeline for the current launch parameters
// without touching caches, history or records. The path is presentation data
// from the real simulated samples.
func Preview(req FlyRequest) (PreviewResult, error) {
	res, samples, err := RunFly(req)
	if err != nil {
		return PreviewResult{}, err
	}
	path := make([][3]float64, 0, len(samples))
	for _, sm := range samples {
		path = append(path, [3]float64{sm.Pos.X, sm.Pos.Y, sm.Pos.Z})
	}
	return PreviewResult{
		OK: true, Distance: res.Distance, Duration: res.Duration, Height: res.Height,
		Drift: res.Drift, Landed: res.Landed, SampleCount: res.SampleCount,
		RequestDigest: res.RequestDigest, GeometryDigest: res.GeometryDigest, Path: path,
	}, nil
}

// DecodeFoldRequest parses a JSON FoldRequest with the strict bridge contract
// (internal/strictjson): exactly one JSON object, unknown fields rejected,
// null rejected (omit optional fields), duplicate keys rejected, trailing
// content rejected. Malformed scene calls fail loudly instead of silently
// falling back to defaults.
func DecodeFoldRequest(raw string) (FoldRequest, error) {
	var req FoldRequest
	if err := strictjson.Decode(raw, &req); err != nil {
		return FoldRequest{}, fmt.Errorf("折序请求 JSON 无效: %w", err)
	}
	return req, nil
}

// DecodeFlyRequest parses a JSON FlyRequest under the same strict contract as
// DecodeFoldRequest.
func DecodeFlyRequest(raw string) (FlyRequest, error) {
	var req FlyRequest
	if err := strictjson.Decode(raw, &req); err != nil {
		return FlyRequest{}, fmt.Errorf("飞行请求 JSON 无效: %w", err)
	}
	return req, nil
}

var adjustmentKeyRe = regexp.MustCompile(`^([0-9]+):([0-9]+)$`)

// validateAdjustments enforces the crease-adjustment contract instead of
// letting fold.AdjustProgram silently drop malformed entries: keys must name
// an existing step/sub-operation in the plane program, offsets must be finite
// and within fold.MaxCreaseOffset.
func validateAdjustments(planeID string, adj map[string]OffsetInput) error {
	if len(adj) == 0 {
		return nil
	}
	steps, err := fold.LoadPlaneSteps(planeID)
	if err != nil {
		return err
	}
	for key, o := range adj {
		m := adjustmentKeyRe.FindStringSubmatch(key)
		if m == nil {
			return fmt.Errorf("折痕偏移键 %q 必须形如 step:subOp", key)
		}
		stepIdx, subOp := 0, 0
		if _, err := fmt.Sscanf(key, "%d:%d", &stepIdx, &subOp); err != nil {
			return fmt.Errorf("折痕偏移键 %q 无效", key)
		}
		if stepIdx < 0 || stepIdx >= len(steps) {
			return fmt.Errorf("折痕偏移 %q 步数越界（0–%d）", key, len(steps)-1)
		}
		st := steps[stepIdx]
		opCount := 1
		if !st.Unfold && len(st.Operations) > 0 {
			opCount = len(st.Operations)
		}
		if subOp < 0 || subOp >= opCount {
			return fmt.Errorf("折痕偏移 %q 子操作越界（0–%d）", key, opCount-1)
		}
		for _, v := range []float64{o.AX, o.AY, o.BX, o.BY} {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return fmt.Errorf("折痕偏移 %q 含非有限值", key)
			}
			if math.Abs(v) > fold.MaxCreaseOffset+1e-12 {
				return fmt.Errorf("折痕偏移 %q 超出 ±%g 上限", key, fold.MaxCreaseOffset)
			}
		}
	}
	return nil
}
