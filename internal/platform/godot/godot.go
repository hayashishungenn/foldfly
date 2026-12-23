// Package godot is the compatibility layer between the pure Go kernel
// (fold/aero/flight/game) and the Godot 4.8 scene layer, reached through
// the godot-go GDExtension binding. The binding's API is experimental
// (upstream README), so every crossing type lives here as plain data:
// scene code depends on these structs, never on binding types directly.
//
// Crossing rules (taskbook §1.1): the bridge carries folded face meshes,
// launch snapshots, trajectory samples and analysis views. It never
// computes aerodynamics. When the extension cannot load, callers fall
// back to the existing 2D presentation with the same data.
package godot

import (
	"fmt"
	"math"

	"foldfly/internal/fold"
	"foldfly/internal/model"
)

// Vec3 is one vertex/normal in bridge coordinates (metres, engine SI).
// Godot nodes convert (x right, y up, z toward viewer) at the scene edge;
// the kernel keeps its own convention everywhere else.
type Vec3 struct {
	X, Y, Z float64
}

// FaceMesh is one folded sheet face as uploaded to the scene: vertices in
// order, the outward normal, and the stable face ID the scene returns on
// selection (raycast hits map back through ID).
type FaceMesh struct {
	ID     int
	Points []Vec3
	Normal Vec3
	Group  string
}

// MeshFrame is one geometry revision upload. Rev must change exactly when
// Points content changes; the scene caches by Rev and skips re-uploads.
type MeshFrame struct {
	Rev   string
	Faces []FaceMesh
}

// SampleFrame is the trajectory projection the scene poses per frame:
// the same 19-field sample the golden hashes use, reordered for the pose
// consumer (position, attitude, velocities) plus the recorded channels
// the analysis views read.
type SampleFrame struct {
	T     float64
	Pos   Vec3
	Pitch float64
	Psi   float64
	Phi   float64
	Vel   Vec3
	Alpha float64
	Beta  float64
	CL    float64
	CD    float64
}

// LaunchSnapshot freezes one throw exactly as the kernel Flight consumed
// it. It mirrors app.ThrowSnapshot at the boundary so the scene layer can
// echo the launch readout without re-deriving it from sliders.
type LaunchSnapshot struct {
	AngleDeg float64    `json:"angleDeg"`
	SpeedMps float64    `json:"speedMps"`
	WindMps  float64    `json:"windMps"`
	CrossMps float64    `json:"crossMps"`
	ModelID  string     `json:"modelId"`
	Digest   string     `json:"digest"`
	TrimRaw  [4]float64 `json:"trimRaw"`
}

// MeshFromState converts a folded state's visible faces into a MeshFrame.
// Faces with non-finite coordinates are rejected (the kernel's own
// validation already guarantees finiteness; this is a boundary assertion,
// not a second physics check).
func MeshFromState(st fold.FoldState, group string) (MeshFrame, error) {
	faces := make([]FaceMesh, 0, len(st.ViewFaces3d))
	verts := 0
	for i, face := range st.ViewFaces3d {
		if len(face) < 3 {
			continue
		}
		pts := make([]Vec3, 0, len(face))
		for _, p := range face {
			if !finite3(p.X, p.Y, p.Z) {
				return MeshFrame{}, fmt.Errorf("godot mesh: non-finite vertex in face %d", i)
			}
			pts = append(pts, Vec3{X: p.X, Y: p.Y, Z: p.Z})
		}
		faces = append(faces, FaceMesh{ID: i, Points: pts, Normal: faceNormal(pts), Group: group})
		verts += len(pts)
	}
	rev := fmt.Sprintf("s%d|lay%d|face%d|v%d", st.Step, len(st.Layers), len(faces), verts)
	return MeshFrame{Rev: rev, Faces: faces}, nil
}

// SampleFrom converts one kernel sample into the pose frame.
func SampleFrom(s model.Sample) SampleFrame {
	return SampleFrame{
		T: s.T, Pos: Vec3{X: s.X, Y: s.Y, Z: s.Z},
		Pitch: s.Pitch, Psi: s.Psi, Phi: s.Phi,
		Vel:   Vec3{X: s.VX, Y: s.VY, Z: s.VZ},
		Alpha: s.Alpha, Beta: s.Beta, CL: s.CL, CD: s.CD,
	}
}

// SamplesFrom converts a whole flight's samples, preserving order.
func SamplesFrom(samples []model.Sample) []SampleFrame {
	out := make([]SampleFrame, 0, len(samples))
	for _, s := range samples {
		out = append(out, SampleFrom(s))
	}
	return out
}

func finite3(x, y, z float64) bool {
	return !math.IsNaN(x) && !math.IsInf(x, 0) &&
		!math.IsNaN(y) && !math.IsInf(y, 0) &&
		!math.IsNaN(z) && !math.IsInf(z, 0)
}

func faceNormal(pts []Vec3) Vec3 {
	if len(pts) < 3 {
		return Vec3{}
	}
	ax, ay, az := pts[1].X-pts[0].X, pts[1].Y-pts[0].Y, pts[1].Z-pts[0].Z
	bx, by, bz := pts[2].X-pts[0].X, pts[2].Y-pts[0].Y, pts[2].Z-pts[0].Z
	nx := ay*bz - az*by
	ny := az*bx - ax*bz
	nz := ax*by - ay*bx
	l := math.Hypot(nx, math.Hypot(ny, nz))
	if l < 1e-12 {
		return Vec3{}
	}
	return Vec3{X: nx / l, Y: ny / l, Z: nz / l}
}
