package main

import "testing"

// C12 legacy-isolation test references the new isolated fields, so against the
// baseline bccfa34 it fails at compile time (undefined legacyMeshRev/Faces/Verts).
// C12: SetMeshSummary stays isolated from formal mesh metadata (legacy W1
// probe contract preserved), and real mesh metadata wins when a mesh is cached.
// (GetMeshSummary/GetMeshRevision allocate Godot builtin arrays, so the Go unit
// test asserts the backing fields; the GDScript bridge_contract probe asserts
// the returned values end-to-end.)
func TestV072_C12_LegacyMeshSummaryIsolatedFromRealMesh(t *testing.T) {
	// Fresh bridge: legacy probe only writes the isolated fields.
	b := testBridge()
	b.SetMeshSummary("s3|lay1|face2|v7", 2, 7)
	b.mu.Lock()
	legacyOK := b.legacyMeshRev == "s3|lay1|face2|v7" && b.legacyMeshFaces == 2 && b.legacyMeshVerts == 7
	realUntouched := b.meshRev == "" && b.meshFaces == 0 && b.meshVerts == 0 && !b.meshSet && b.meshVertsBuf == nil
	b.mu.Unlock()
	if !legacyOK {
		t.Fatalf("legacy probe fields not recorded")
	}
	if !realUntouched {
		t.Fatalf("SetMeshSummary wrote formal mesh metadata (C12 isolation broken)")
	}
	b2 := testBridge()
	mesh := jsonMap(t, b2.FoldMesh(`{"planeId":"dart","paperId":"a4"}`))
	tok, _ := mesh["token"].(string)
	rev, _ := mesh["rev"].(string)
	if mesh["ok"] != true || tok == "" || rev == "" {
		t.Fatalf("FoldMesh setup failed: %+v", mesh)
	}
	// A legacy probe write while a real mesh is cached must not corrupt real meta.
	b2.SetMeshSummary("s3|lay1|face2|v7", 2, 7)
	b2.mu.Lock()
	realOK := b2.meshSet && b2.meshRev == rev && b2.meshFaces == 16 && b2.meshVerts == 58 && b2.meshToken == tok
	legacySet := b2.legacyMeshRev == "s3|lay1|face2|v7" && b2.legacyMeshFaces == 2 && b2.legacyMeshVerts == 7
	b2.mu.Unlock()
	if !realOK {
		t.Fatalf("SetMeshSummary corrupted real mesh metadata (meshSet=%v rev=%q faces=%d verts=%d)", b2.meshSet, b2.meshRev, b2.meshFaces, b2.meshVerts)
	}
	if !legacySet {
		t.Fatalf("SetMeshSummary must still update isolated legacy fields")
	}
	if len(b2.MeshVertices(tok)) == 0 {
		t.Fatalf("SetMeshSummary corrupted real mesh buffers")
	}
	mm := jsonMap(t, b2.MeshMeta())
	if mm["ok"] != true || mm["token"] != tok || mm["rev"] != rev {
		t.Fatalf("SetMeshSummary corrupted mesh meta: %+v", mm)
	}
}
