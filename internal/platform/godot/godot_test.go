package godot

import (
	"math"
	"testing"

	"foldfly/internal/fold"
	"foldfly/internal/model"
)

func testState() fold.FoldState {
	return fold.FoldState{
		Step:   3,
		Layers: []fold.Polygon{{{X: 0, Y: 0}, {X: 1, Y: 0}, {X: 1, Y: 1}, {X: 0, Y: 1}}},
		ViewFaces3d: [][]fold.Point3{
			{{X: 0, Y: 0, Z: 0}, {X: 1, Y: 0, Z: 0}, {X: 1, Y: 1, Z: 0}, {X: 0, Y: 1, Z: 0}},
			{{X: 0, Y: 2, Z: 0}, {X: 1, Y: 2, Z: 1}, {X: 1, Y: 3, Z: 1}},
		},
	}
}

func TestMeshFromStateRevisionAndNormal(t *testing.T) {
	frame, err := MeshFromState(testState(), "wing")
	if err != nil {
		t.Fatal(err)
	}
	if frame.Rev != "s3|lay1|face2|v7" {
		t.Fatalf("rev = %q, want s3|lay1|face2|v7", frame.Rev)
	}
	if len(frame.Faces) != 2 || frame.Faces[0].ID != 0 || frame.Faces[1].ID != 1 {
		t.Fatalf("faces wrong: %+v", frame.Faces)
	}
	// First face lies in z=0 plane traversed CCW: normal +Z.
	n := frame.Faces[0].Normal
	if math.Abs(n.Z-1) > 1e-9 || math.Abs(n.X) > 1e-9 || math.Abs(n.Y) > 1e-9 {
		t.Fatalf("normal = %+v, want (0,0,1)", n)
	}
	// Same state → same revision (cache key stability).
	again, _ := MeshFromState(testState(), "wing")
	if again.Rev != frame.Rev {
		t.Fatalf("revision unstable: %q vs %q", again.Rev, frame.Rev)
	}
	// A step change must re-key.
	moved := testState()
	moved.Step++
	third, _ := MeshFromState(moved, "wing")
	if third.Rev == frame.Rev {
		t.Fatal("revision must change with step")
	}
}

func TestMeshFromStateRejectsNonFinite(t *testing.T) {
	st := testState()
	st.ViewFaces3d[0][1].X = math.Inf(1)
	if _, err := MeshFromState(st, "wing"); err == nil {
		t.Fatal("non-finite vertex must be rejected")
	}
	st = testState()
	st.ViewFaces3d[1][0].Y = math.NaN()
	if _, err := MeshFromState(st, "wing"); err == nil {
		t.Fatal("NaN vertex must be rejected")
	}
}

func TestMeshSkipsDegenerateFaces(t *testing.T) {
	st := testState()
	st.ViewFaces3d = append(st.ViewFaces3d, []fold.Point3{{X: 0}, {X: 1}})
	frame, err := MeshFromState(st, "wing")
	if err != nil {
		t.Fatal(err)
	}
	if len(frame.Faces) != 2 {
		t.Fatalf("degenerate face kept: %+v", frame.Faces)
	}
}

func TestSampleRoundTrip(t *testing.T) {
	s := model.Sample{T: 1.25, X: 3, Y: 2, Z: -1, Pitch: 0.1, Psi: 0.2, Phi: -0.3,
		VX: 4, VY: 5, VZ: 6, Alpha: 0.07, Beta: -0.02, CL: 0.8, CD: 0.03}
	f := SampleFrom(s)
	if f.T != 1.25 || f.Pos != (Vec3{X: 3, Y: 2, Z: -1}) || f.Vel != (Vec3{X: 4, Y: 5, Z: 6}) {
		t.Fatalf("sample conversion wrong: %+v", f)
	}
	if f.Pitch != 0.1 || f.Psi != 0.2 || f.Phi != -0.3 || f.Alpha != 0.07 || f.Beta != -0.02 || f.CL != 0.8 || f.CD != 0.03 {
		t.Fatalf("attitude/coeff conversion wrong: %+v", f)
	}
	frames := SamplesFrom([]model.Sample{s, s})
	if len(frames) != 2 {
		t.Fatalf("SamplesFrom len = %d, want 2", len(frames))
	}
}
