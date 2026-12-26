extends SceneTree
## FoldFly kernel bridge contract probe (schema 4).
##
## Run headlessly:
##   godot --headless --path godot --script res://tests/bridge_contract.gd
##
## Every value crossing the cgo / GDExtension boundary is checked against the
## pure Go contract: real folded mesh buffers, exact f64 trajectory bytes,
## authoritative flight summary, strict JSON validation, revision-token cache
## identity (stale token must never read newer bytes), validation errors,
## lifecycle reset/cancel, and 100 instantiate/free + fold/fly rounds. Exit
## code 0 only if every check passes. The probe never opens a window or reads
## the screen.

const BRIDGE_VERSION := "foldfly-bridge/v7"
const CONTRACT_SCHEMA := 4
const SAMPLE_FIELDS := "t,px,py,pz,pitch,psi,phi,vx,vy,vz,alpha,beta,cl,cd"
const ROW_WIDTH := 14
const PLANES := ["dart", "suzanne", "mach5", "skyking", "nakamura", "zerofighter", "blackburn"]

# Frozen Windows baseline for dart / a4 / 80 gsm / copy / 20° / 15 m/s
# (tests/fixed-samples/baseline-go.json) at the 1e-8 band the Go test uses.
const DART_DISTANCE := 14.005611015808642
const DART_DURATION := 2.405608508139446
const DART_HEIGHT := 3.237054191591182
const DART_SAMPLES := 76
const DART_REQ := '{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":15,"wind":0,"crosswind":0}'
const DART_MESH := '{"planeId":"dart","paperId":"a4"}'

var _fails: Array[String] = []
var _checks := 0

func _check(cond: bool, label: String) -> void:
	_checks += 1
	if not cond:
		_fails.append(label)
		print("FAIL ", label)

func _check_near(got: float, want: float, tol: float, label: String) -> void:
	_check(absf(got - want) <= tol, "%s (got %s want %s)" % [label, str(got), str(want)])

func _json(raw: String) -> Dictionary:
	var parsed = JSON.parse_string(raw)
	if typeof(parsed) != TYPE_DICTIONARY:
		_fails.append("invalid JSON response: " + raw.substr(0, 160))
		return {}
	return parsed

func _initialize() -> void:
	var t0 := Time.get_ticks_usec()
	print("FoldFly bridge contract probe schema=%d: engine=%s os=%s arch=%s" % [CONTRACT_SCHEMA, Engine.get_version_info().get("string", "?"), OS.get_name(), Engine.get_architecture_name()])
	if not ClassDB.class_exists("FoldFlyBridge"):
		print("FAIL FoldFlyBridge class not registered")
		quit(1)
		return
	_probe_static()
	_probe_legacy()
	_probe_fold_state()
	_probe_mesh()
	_probe_flight()
	_probe_strict_json()
	_probe_identity()
	_probe_validation()
	_probe_reset_cancel()
	_probe_stress()
	var elapsed_ms := float(Time.get_ticks_usec() - t0) / 1000.0
	if _fails.is_empty():
		print("RESULT ok schema=%d checks=%d failures=0 elapsed_ms=%.1f" % [CONTRACT_SCHEMA, _checks, elapsed_ms])
		quit(0)
	else:
		print("RESULT failed schema=%d checks=%d failures=%d elapsed_ms=%.1f" % [CONTRACT_SCHEMA, _checks, _fails.size(), elapsed_ms])
		quit(1)

func _new_bridge() -> Object:
	return ClassDB.instantiate("FoldFlyBridge")

func _probe_static() -> void:
	var b := _new_bridge()
	_check(b.ping() == BRIDGE_VERSION, "legacy ping tag")
	var info := _json(b.bridge_info())
	_check(info.get("ok", false) == true, "bridge_info ok")
	_check(info.get("bridgeVersion", "") == BRIDGE_VERSION, "bridge_info version")
	_check(int(info.get("contractSchema", 0)) == CONTRACT_SCHEMA, "bridge_info schema=4")
	_check(int(info.get("flightModelVersion", 0)) == 7, "bridge_info flight model v7")
	_check(int(info.get("foldEngineVersion", 0)) == 6, "bridge_info fold engine v6")
	_check(int(info.get("planeCount", 0)) == 7, "bridge_info planeCount=7")
	_check(int(info.get("paperCount", 0)) == 7, "bridge_info paperCount=7")
	_check(int(info.get("sampleRowWidth", 0)) == ROW_WIDTH, "bridge_info row width 14")
	_check(info.get("sampleFields", "") == SAMPLE_FIELDS, "bridge_info sample fields")
	var i18n := _json(b.i18n_catalog("zh"))
	_check(i18n.get("ok", false) == true and str(i18n.get("dictionary", {}).get("投掷角度", "")) == "投掷角度", "i18n zh dictionary shared with web")
	var i18n_en := _json(b.i18n_catalog("en"))
	_check(i18n_en.get("ok", false) == true and str(i18n_en.get("dictionary", {}).get("投掷角度", "")) != "", "i18n en dictionary present")
	_check(_json(b.i18n_catalog("xx")).get("ok", true) == false, "i18n rejects unknown language")

	var cat := _json(b.catalog())
	_check(cat.has("planes") and cat.has("papers") and cat.has("grades"), "catalog present")
	var planes: Array = cat.get("planes", [])
	_check(planes.size() == 7, "catalog has 7 planes")
	var dart_ok := false
	for p in planes:
		_check(int(p.get("stepCount", -1)) == p.get("steps", []).size(), "catalog %s steps==stepCount" % p.get("id", "?"))
		if p.get("id", "") == "dart":
			var steps: Array = p.get("steps", [])
			dart_ok = p.get("name", "") == "经典尖头机" and int(p.get("stepCount", 0)) == 6 and steps.size() > 0 and typeof(steps[0]) == TYPE_DICTIONARY and str(steps[0].get("title", "")) != ""
	_check(dart_ok, "catalog dart metadata + step titles")
	_check(cat.get("papers", []).size() == 7, "catalog papers=7")
	_check(cat.get("grades", []).size() == 8, "catalog grades=8")
	var weights: Array = cat.get("weights", [])
	_check(weights.size() == 3 and int(weights[0]) == 70 and int(weights[1]) == 80 and int(weights[2]) == 100, "catalog weights 70/80/100")
	var bounds: Dictionary = cat.get("bounds", {})
	_check(float(bounds.get("maxAngle", 0)) == 75.0 and float(bounds.get("minSpeed", 0)) == 6.0 and float(bounds.get("maxSpeed", 0)) == 28.0, "catalog bounds")
	_check(float(bounds.get("minGsm", 0)) == 70.0 and float(bounds.get("maxGsm", 0)) == 100.0, "catalog gsm bounds 70-100")
	b.free()

func _probe_legacy() -> void:
	var b := _new_bridge()
	b.set_launch(20.0, 12.0, 1.5, -0.5, 0.1, 0.2, 0.3, 0.4, "legacy-empirical-v7", "digest0")
	var packed = b.get_launch()
	_check(packed.size() == 8, "legacy get_launch 8 values")
	if packed.size() == 8:
		_check_near(float(packed[0]), 20.0, 1e-6, "legacy launch angle")
		_check_near(float(packed[1]), 12.0, 1e-6, "legacy launch speed")
		_check_near(float(packed[2]), 1.5, 1e-6, "legacy launch wind")
		_check_near(float(packed[3]), -0.5, 1e-6, "legacy launch cross")
		_check_near(float(packed[4]), 0.1, 1e-6, "legacy launch trim0")
		_check_near(float(packed[7]), 0.4, 1e-6, "legacy launch trim3")
	var exact := _json(b.get_launch_exact())
	var launch: Dictionary = exact.get("launch", {})
	_check(exact.get("ok", false) == true, "get_launch_exact ok")
	_check(float(launch.get("angleDeg", 0)) == 20.0 and float(launch.get("speedMps", 0)) == 12.0, "exact launch angle/speed")
	_check(float(launch.get("windMps", 0)) == 1.5 and float(launch.get("crossMps", 0)) == -0.5, "exact launch wind/cross")
	var trim: Array = launch.get("trimRaw", [])
	_check(trim.size() == 4 and float(trim[0]) == 0.1 and float(trim[1]) == 0.2 and float(trim[2]) == 0.3 and float(trim[3]) == 0.4, "exact launch trim bits")
	_check(launch.get("modelId", "") == "legacy-empirical-v7" and launch.get("digest", "") == "digest0", "exact launch model/digest")
	b.set_mesh_summary("s3|lay1|face2|v7", 2, 7)
	b.set_sample_count(239)
	var summary = b.get_mesh_summary()
	_check(summary.size() == 2 and int(summary[0]) == 2 and int(summary[1]) == 7, "legacy mesh summary [2,7]")
	_check(b.get_mesh_revision() == "s3|lay1|face2|v7", "legacy mesh revision [s3|lay1|face2|v7]")
	_check(int(b.get_sample_count()) == 239, "legacy sample count 239")
	b.free()

func _probe_fold_state() -> void:
	var b := _new_bridge()
	var mid := _json(b.fold_state('{"planeId":"dart","paperId":"a4","upToStep":3}'))
	_check(mid.get("ok", false) == true, "fold_state step3 ok")
	_check(int(mid.get("step", -1)) == 3 and int(mid.get("totalSteps", -1)) == 6, "fold_state step 3/6")
	_check(mid.get("hasMesh", true) == false, "fold_state step3 hasMesh=false")
	_check(mid.get("layers", []).size() >= 2, "fold_state step3 layers present")
	_check(mid.get("digest", "") != "", "fold_state step3 digest")
	# Empty mesh must be rejected explicitly by fold_mesh.
	var early := _json(b.fold_mesh('{"planeId":"dart","paperId":"a4","upToStep":1}'))
	_check(early.get("ok", true) == false and early.get("error", "").contains("3D"), "fold_mesh rejects un-deployed step")
	_check(early.get("invalidated", false) == true, "failed fold_mesh reports invalidated")
	# Adjustment changes the geometry digest at the same step count.
	var base := _json(b.fold_state('{"planeId":"dart","paperId":"a4","upToStep":3}'))
	var adj := _json(b.fold_state('{"planeId":"dart","paperId":"a4","upToStep":3,"adjustments":{"2:0":{"ax":0.008,"ay":0,"bx":0.008,"by":0}}}'))
	_check(base.get("ok", false) == true and base.get("digest", "") != "", "fold_state base digest valid before adjustment")
	_check(adj.get("ok", false) == true and adj.get("digest", "") != "" and adj.get("digest", "") != base.get("digest", ""), "fold_state adjustment changes digest")
	# All seven planes resolve at full program.
	for id in PLANES:
		var st := _json(b.fold_state('{"planeId":"%s","paperId":"a4"}' % id))
		_check(st.get("ok", false) == true and st.get("hasMesh", false) == true, "fold_state %s full hasMesh" % id)
	var bad := _json(b.fold_state('{"planeId":"nope","paperId":"a4"}'))
	_check(bad.get("ok", true) == false and bad.get("error", "") != "" and bad.get("invalidated", false) == true, "fold_state rejects unknown plane + invalidates")
	var bad2 := _json(b.fold_state('{"planeId":"dart","paperId":"a4","upToStep":99}'))
	_check(bad2.get("ok", true) == false, "fold_state rejects out-of-range step")
	_check(b.ping() == BRIDGE_VERSION, "bridge alive after fold errors")
	b.free()

func _probe_mesh() -> void:
	var b := _new_bridge()
	var meta := _json(b.fold_mesh(DART_MESH))
	_check(meta.get("ok", false) == true, "fold_mesh dart ok")
	var rev: String = meta.get("rev", "")
	var token: String = meta.get("token", "")
	_check(rev.begins_with("s6|lay16|face16|v58|h"), "dart mesh revision shape: " + rev)
	_check(token.begins_with(rev + "#m"), "mesh token binds content rev + epoch: " + token)
	_check(int(meta.get("faces", 0)) == 16, "dart mesh faces=16")
	_check(int(meta.get("vertices", 0)) == 58, "dart mesh vertices=58 (kernel geometry)")
	_check(int(meta.get("triangles", 0)) > 0, "dart mesh triangles>0")
	_check(meta.get("stateDigest", "") != "", "dart mesh state digest")
	_check(b.get_mesh_revision() == rev, "legacy mesh revision mirrors mesh rev")
	var summary = b.get_mesh_summary()
	_check(summary.size() == 2 and int(summary[0]) == 16 and int(summary[1]) == 58, "legacy mesh summary after fold_mesh")
	# C12: a legacy W1 SetMeshSummary write must never corrupt the real cached
	# mesh metadata, revision, buffers or token.
	b.set_mesh_summary("s3|lay1|face2|v7", 2, 7)
	_check(b.get_mesh_revision() == rev, "C12 legacy set_mesh_summary keeps real mesh revision")
	var summary_c12 = b.get_mesh_summary()
	_check(summary_c12.size() == 2 and int(summary_c12[0]) == 16 and int(summary_c12[1]) == 58, "C12 legacy set_mesh_summary keeps real mesh summary")
	var mm_c12 := _json(b.mesh_meta())
	_check(mm_c12.get("ok", false) == true and mm_c12.get("token", "") == token and mm_c12.get("rev", "") == rev, "C12 legacy set_mesh_summary keeps real mesh_meta")
	_check(b.mesh_vertices(token).size() == 58 * 24, "C12 legacy set_mesh_summary keeps real mesh buffers")
	var mm := _json(b.mesh_meta())
	_check(mm.get("token", "") == token and mm.get("stateDigest", "") == meta.get("stateDigest", ""), "mesh_meta matches uploaded token/digest")

	var vbytes: PackedByteArray = b.mesh_vertices(token)
	var nbytes: PackedByteArray = b.mesh_normals(token)
	var ibytes: PackedByteArray = b.mesh_indices(token)
	var fbytes: PackedByteArray = b.mesh_face_ids(token)
	_check(vbytes.size() == 58 * 24, "vertex bytes = verts*3*8")
	_check(nbytes.size() == 58 * 24, "normal bytes = verts*3*8")
	_check(ibytes.size() == int(meta.get("triangles", 0)) * 3 * 4, "index bytes = tris*3*4")
	_check(fbytes.size() == 58 * 4, "face id bytes = verts*4")
	_check(b.mesh_vertices("").size() == 0, "empty token reads no mesh bytes")
	_check(b.mesh_vertices(rev).size() == 0, "content rev without epoch token rejected")
	_check(b.mesh_vertices(token + "x").size() == 0, "wrong mesh token reads no bytes")
	_check(b.mesh_normals("stale").size() == 0 and b.mesh_indices("stale").size() == 0 and b.mesh_face_ids("stale").size() == 0, "stale token rejected on all buffers")
	var verts: PackedFloat64Array = vbytes.to_float64_array()
	var normals: PackedFloat64Array = nbytes.to_float64_array()
	var indices: PackedInt32Array = ibytes.to_int32_array()
	var face_ids: PackedInt32Array = fbytes.to_int32_array()
	_check(verts.size() == 58 * 3, "decoded vertex floats")
	_check(normals.size() == 58 * 3, "decoded normal floats")
	_check(indices.size() == int(meta.get("triangles", 0)) * 3, "decoded indices")
	_check(face_ids.size() == 58, "decoded face ids")
	# Exact binary64: float32 truncation would move 0.10500000000000001 by ~6e-9.
	if verts.size() >= 3:
		_check_near(verts[0], 0.10500000000000001, 1e-15, "vertex f64 exactness (x)")
		_check_near(verts[1], 0.297, 1e-15, "vertex f64 exactness (y)")
		_check_near(verts[2], 0.0, 0.0, "vertex f64 exactness (z)")
	var finite := true
	var unit := true
	for i in range(0, verts.size()):
		if is_nan(verts[i]) or is_inf(verts[i]):
			finite = false
	for i in range(0, normals.size(), 3):
		var l := sqrt(normals[i] * normals[i] + normals[i + 1] * normals[i + 1] + normals[i + 2] * normals[i + 2])
		# K00209 #1: NaN comparisons are false, so test finiteness explicitly.
		if is_nan(l) or is_inf(l) or is_nan(normals[i]) or is_nan(normals[i + 1]) or is_nan(normals[i + 2]) or absf(l - 1.0) > 1e-9:
			unit = false
	_check(finite, "mesh vertices all finite")
	_check(unit, "mesh normals all unit length")
	var idx_ok := true
	for idx in indices:
		if idx < 0 or idx >= 58:
			idx_ok = false
	_check(idx_ok, "mesh indices in range")
	var fids_ok := true
	for fid in face_ids:
		if fid < 0 or fid >= 16:
			fids_ok = false
	_check(fids_ok, "face ids in range")

	# Repeat fold_mesh: same content rev, fresh epoch token, old token dead.
	var meta2 := _json(b.fold_mesh(DART_MESH))
	var token2: String = meta2.get("token", "")
	_check(meta2.get("rev", "") == rev, "repeat fold_mesh same content revision")
	_check(token2 != token and token2.begins_with(rev + "#m"), "repeat fold_mesh mints a fresh epoch token")
	_check(b.mesh_vertices(token).size() == 0, "old mesh token dead after re-upload")
	_check(b.mesh_vertices(token2) == vbytes, "new token returns identical vertex bytes")

	# Adjustment changes real vertices and the revision.
	var adj := _json(b.fold_mesh('{"planeId":"dart","paperId":"a4","adjustments":{"2:0":{"ax":0.008,"ay":0,"bx":0.008,"by":0}}}'))
	var adj_token: String = adj.get("token", "")
	_check(adj.get("ok", false) == true and adj.get("rev", "") != rev and adj_token != "", "adjusted mesh has new revision")
	_check(int(adj.get("vertices", 0)) > 0 and b.mesh_vertices(adj_token).size() == int(adj.get("vertices", 0)) * 24, "adjusted mesh token readable")
	_check(b.mesh_vertices(token2).size() == 0, "pre-adjust token dead after adjusted upload")
	_check(adj_token != token2 and b.mesh_vertices(adj_token) != vbytes, "adjusted mesh vertices changed")

	# All seven planes produce real meshes with consistent buffers.
	for id in PLANES:
		var m := _json(b.fold_mesh('{"planeId":"%s","paperId":"a4"}' % id))
		var mtok: String = m.get("token", "")
		var ok: bool = m.get("ok", false) == true and mtok != "" and int(m.get("faces", 0)) > 0 and int(m.get("vertices", 0)) > 0 and int(m.get("triangles", 0)) > 0 and m.get("stateDigest", "") != ""
		if ok:
			ok = b.mesh_vertices(mtok).size() == int(m.get("vertices", 0)) * 24 and b.mesh_normals(mtok).size() == int(m.get("vertices", 0)) * 24
			ok = ok and b.mesh_indices(mtok).size() == int(m.get("triangles", 0)) * 12 and b.mesh_face_ids(mtok).size() == int(m.get("vertices", 0)) * 4
		_check(ok, "mesh buffers consistent for " + id)
	# fold_state invalidates the mesh cache.
	var last_meta := _json(b.fold_mesh(DART_MESH))
	var last_token: String = last_meta.get("token", "")
	_check(last_meta.get("ok", false) == true and last_token != "" and b.mesh_vertices(last_token).size() == 58 * 24, "mesh setup readable before fold_state invalidation")
	var _st = _json(b.fold_state('{"planeId":"dart","paperId":"a4","upToStep":2}'))
	_check(_st.get("ok", false) == true, "fold_state step2 ok before cache invalidation")
	_check(b.mesh_vertices(last_token).size() == 0, "fold_state clears cached mesh")
	var no_mesh := _json(b.mesh_meta())
	_check(no_mesh.get("ok", true) == false, "mesh_meta errors when no mesh cached")
	b.free()

func _probe_flight() -> void:
	var b := _new_bridge()
	var mesh := _json(b.fold_mesh(DART_MESH))
	var mesh_token: String = mesh.get("token", "")
	var mesh_digest: String = mesh.get("stateDigest", "")
	var res := _json(b.fly(DART_REQ))
	_check(res.get("ok", false) == true, "fly dart ok")
	_check(res.get("bridgeVersion", "") == BRIDGE_VERSION, "fly bridge version")
	_check(res.get("model", "") == "legacy-empirical-v7", "fly model id")
	_check(int(res.get("flightModelVersion", 0)) == 7, "fly flight model version 7")
	_check(int(res.get("foldEngineVersion", 0)) == 6, "fly fold engine version 6")
	_check(res.get("planeName", "") == "经典尖头机", "fly plane name")
	_check(int(res.get("step", 0)) == 6 and int(res.get("totalSteps", 0)) == 6, "fly step 6/6")
	_check(res.get("landed", false) == true, "fly landed")
	_check(int(res.get("sampleCount", 0)) == DART_SAMPLES, "fly sampleCount=76")
	_check(int(res.get("sampleRowWidth", 0)) == ROW_WIDTH, "fly rowWidth=14")
	_check((typeof(res.get("seed", null)) == TYPE_INT or typeof(res.get("seed", null)) == TYPE_FLOAT) and float(res.get("seed", -1)) == 0.0, "fly gust seed pinned to 0")
	_check_near(float(res.get("distance", 0)), DART_DISTANCE, 1e-8, "fly distance vs frozen baseline")
	_check_near(float(res.get("duration", 0)), DART_DURATION, 1e-8, "fly duration vs frozen baseline")
	_check_near(float(res.get("height", 0)), DART_HEIGHT, 1e-8, "fly height vs frozen baseline")
	_check(absf(float(res.get("drift", 1))) <= 1e-12, "fly drift=0 without crosswind")
	var digest: String = res.get("requestDigest", "")
	var geom_digest: String = res.get("geometryDigest", "")
	_check(digest.length() == 64, "fly request digest sha256")
	_check(geom_digest != "" and geom_digest == mesh_digest, "fly geometryDigest matches mesh stateDigest")
	# Same geometry: the cached mesh token survives and is reported by samples_meta.
	var smeta := _json(b.samples_meta())
	var srev: String = smeta.get("revision", "")
	_check(smeta.get("ok", false) == true and int(smeta.get("count", 0)) == DART_SAMPLES, "samples_meta count")
	_check(smeta.get("fields", "") == SAMPLE_FIELDS and int(smeta.get("rowWidth", 0)) == ROW_WIDTH, "samples_meta layout")
	_check(smeta.get("requestDigest", "") == digest and smeta.get("geometryDigest", "") == geom_digest, "samples_meta digest identity")
	_check(srev.begins_with(digest + "#f"), "samples token binds request digest + epoch: " + srev)
	_check(smeta.get("meshRevision", "") == mesh_token, "same-geometry flight keeps mesh token")
	_check(b.mesh_vertices(mesh_token).size() == 58 * 24, "mesh still readable after same-geometry flight")
	_check(b.samples_chunk(0, DART_SAMPLES, "").size() == 0, "empty sample token reads nothing")

	var full: PackedByteArray = b.samples_chunk(0, DART_SAMPLES, srev)
	_check(full.size() == DART_SAMPLES * ROW_WIDTH * 8, "samples full byte length")
	var rows: PackedFloat64Array = full.to_float64_array()
	_check(rows.size() == DART_SAMPLES * ROW_WIDTH, "samples full float count")
	if rows.size() >= ROW_WIDTH:
		_check_near(rows[0], 0.0, 0.0, "sample[0].t=0")
		_check_near(rows[1], 0.0, 0.0, "sample[0].x=0")
		_check_near(rows[2], 1.5, 0.0, "sample[0].y=1.5m launch height")
		_check_near(rows[4], deg_to_rad(20.0), 1e-12, "sample[0].pitch=20deg")
	var last := (DART_SAMPLES - 1) * ROW_WIDTH
	_check_near(rows[last + 2], 0.0, 1e-9, "last sample y=0 landed")
	_check_near(rows[last], float(res.get("duration", 0)), 1e-12, "last sample t=duration")
	_check_near(rows[last + 1], float(res.get("distance", 0)), 1e-9, "last sample x=distance")
	var chunk: PackedByteArray = b.samples_chunk(10, 5, srev)
	_check(chunk.size() == 5 * ROW_WIDTH * 8, "samples chunk length")
	_check(chunk == full.slice(10 * ROW_WIDTH * 8, 15 * ROW_WIDTH * 8), "samples chunk matches full slice")
	_check(b.samples_chunk(DART_SAMPLES, 1, srev).size() == 0, "out-of-range chunk empty")
	_check(b.samples_chunk(-1, 1, srev).size() == 0, "negative offset chunk empty")
	_check(b.samples_chunk(0, 0, srev).size() == 0, "zero count chunk empty")
	_check(b.samples_chunk(0, 1, "stale").size() == 0, "wrong sample token reads nothing")
	var finite := true
	for v in rows:
		if is_nan(v) or is_inf(v):
			finite = false
			break
	_check(finite, "all trajectory samples finite")

	# Repeat fly: new epoch/token, old token dead, identical payload.
	var res2 := _json(b.fly(DART_REQ))
	var srev2: String = _json(b.samples_meta()).get("revision", "")
	_check(res2.get("requestDigest", "") == digest and float(res2.get("distance", 0)) == float(res.get("distance", 0)), "repeat fly deterministic")
	_check(srev2 != srev and srev2.begins_with(digest + "#f"), "repeat fly mints a fresh sample token")
	_check(b.samples_chunk(0, DART_SAMPLES, srev).size() == 0, "old sample token dead after re-flight")
	_check(b.samples_chunk(0, DART_SAMPLES, srev2) == full, "repeat fly sample bytes identical")

	# Changing speed/paper/gsm changes digest and real physics.
	var slow := _json(b.fly('{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":10}'))
	_check(slow.get("ok", false) == true and slow.get("requestDigest", "") != digest, "speed change changes digest")
	_check(float(slow.get("distance", 0)) < DART_DISTANCE, "slower throw travels shorter")
	var heavy := _json(b.fly('{"planeId":"dart","paperId":"a4","gsm":100,"grade":"copy","angle":20,"speed":15}'))
	_check(heavy.get("ok", false) == true and float(heavy.get("distance", 0)) != DART_DISTANCE, "gsm change changes flight")
	# Different paper → different folded geometry → cached dart-a4 mesh is dropped.
	var letter := _json(b.fly('{"planeId":"dart","paperId":"letter","gsm":80,"grade":"copy","angle":20,"speed":15}'))
	_check(letter.get("ok", false) == true and letter.get("requestDigest", "") != digest, "paper spec change changes digest")
	_check(letter.get("geometryDigest", "") != mesh_digest, "paper spec change alters geometry digest")
	_check(b.mesh_vertices(mesh_token).size() == 0 and _json(b.mesh_meta()).get("ok", true) == false, "flight on different geometry drops stale mesh")

	# Crosswind triggers the lateral channel: non-zero drift and lateral state.
	var cross := _json(b.fly('{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":15,"crosswind":4}'))
	_check(cross.get("ok", false) == true and absf(float(cross.get("drift", 0))) > 1e-6, "crosswind produces lateral drift")
	var csrev: String = _json(b.samples_meta()).get("revision", "")
	var crows: PackedFloat64Array = b.samples_chunk(0, int(cross.get("sampleCount", 0)), csrev).to_float64_array()
	var lateral := false
	for i in range(0, crows.size(), ROW_WIDTH):
		if crows[i + 3] != 0.0 or crows[i + 5] != 0.0:
			lateral = true
			break
	_check(lateral, "crosswind samples carry z/psi lateral state")

	# Different planes give distinct real results (no placeholder numbers).
	var suz := _json(b.fly('{"planeId":"suzanne","paperId":"a4","gsm":80,"grade":"copy","angle":28,"speed":20}'))
	var m5 := _json(b.fly('{"planeId":"mach5","paperId":"a4","gsm":100,"grade":"copy","angle":40,"speed":28}'))
	_check(suz.get("ok", false) == true and m5.get("ok", false) == true, "suzanne/mach5 fly ok")
	_check(float(m5.get("distance", 0)) > float(suz.get("distance", 0)), "mach5 hard throw beats suzanne glide (physics direction)")
	var sky := _json(b.fly('{"planeId":"skyking","paperId":"a4","gsm":70,"grade":"news","angle":20,"speed":15}'))
	_check(sky.get("ok", false) == true and float(sky.get("duration", 0)) > float(suz.get("duration", 0)) * 0.5, "skyking endurance flight real")
	var trimmed := _json(b.fly('{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":15,"trim":{"dihedralLeft":10,"dihedralRight":10,"winglet":0,"trailingEdge":0}}'))
	_check(trimmed.get("ok", false) == true and trimmed.get("requestDigest", "") != digest, "trim applies through kernel")
	var bad_trim := _json(b.fly('{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":15,"trim":{"dihedralLeft":25}}'))
	_check(bad_trim.get("ok", true) == false and bad_trim.get("invalidated", false) == true, "out-of-range trim rejected + invalidates")
	_check(_json(b.samples_meta()).get("ok", true) == false, "failed trim leaves no flight metadata")
	# fold_state invalidation drops samples and mesh.
	var _s = b.fold_state('{"planeId":"dart","paperId":"a4"}')
	_check(_json(b.samples_meta()).get("ok", true) == false, "fold_state clears flight samples")
	_check(b.samples_chunk(0, 1, csrev).size() == 0, "cleared samples chunk empty")
	b.free()

func _probe_strict_json() -> void:
	var b := _new_bridge()
	var fold_bad := [
		['{not json', "malformed fold JSON"],
		['null', "null fold payload"],
		['[]', "array fold payload"],
		['{"planeId":"dart","paperId":"a4","bogus":1}', "unknown fold field"],
		['{"planeId":"dart","paperId":"a4","upToStep":null}', "null upToStep"],
		['{"planeId":null,"paperId":"a4"}', "null planeId"],
		['{"planeId":"dart","planeId":"suzanne","paperId":"a4"}', "duplicate fold key"],
		['{"planeId":"dart","paperId":"a4"} trailing', "trailing fold content"],
		['{"planeId":"dart","paperId":"a4"}{"planeId":"dart"}', "second fold object"],
		['{"planeId":"dart","paperId":"a4","adjustments":{"2:0":{"ax":0.01,"ax":0.02}}}', "duplicate nested key"],
		['{"planeId":"dart","paperId":"a4","adjustments":{"bad":{"ax":0.01}}}', "bad adjustment key"],
		['{"planeId":"dart","paperId":"a4","adjustments":{"9:0":{"ax":0.01}}}', "adjustment step out of range"],
		['{"planeId":"dart","paperId":"a4","adjustments":{"2:5":{"ax":0.01}}}', "adjustment subOp out of range"],
		['{"planeId":"dart","paperId":"a4","adjustments":{"2:0":{"ax":0.5}}}', "adjustment over limit"],
		['{"planeId":"dart","paperId":"a4","adjustments":{"2:0":{"nope":0.01}}}', "unknown adjustment field"],
		['{"planeId":"dart","paperId":"a4","upToStep":"2"}', "string step"],
	]
	for c in fold_bad:
		var m := _json(b.fold_mesh(DART_MESH))
		var tok: String = m.get("token", "")
		_check(m.get("ok", false) == true and tok != "" and b.mesh_vertices(tok).size() == 58 * 24, "fold_mesh setup token valid before " + c[1])
		var r := _json(b.fold_mesh(c[0]))
		_check(r.get("ok", true) == false and r.get("error", "") != "", "fold_mesh rejects " + c[1])
		_check(r.get("invalidated", false) == true, "fold_mesh rejection invalidates (%s)" % c[1])
		_check(b.mesh_vertices(tok).size() == 0 and _json(b.mesh_meta()).get("ok", true) == false, "fold_mesh rejection clears prior mesh (%s)" % c[1])
	var fly_bad := [
		['{broken', "malformed fly JSON"],
		['null', "null fly payload"],
		['{"planeId":"dart","paperId":"a4","gsm":80,"angle":20,"speed":15,"extra":true}', "unknown fly field"],
		['{"planeId":"dart","paperId":"a4","gsm":80,"angle":20,"speed":15,"wind":null}', "null wind"],
		['{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","grade":"laser","angle":20,"speed":15}', "duplicate fly key"],
		['{"planeId":"dart","paperId":"a4","gsm":80,"angle":20,"speed":15} {}', "second fly object"],
		['{"planeId":"dart","paperId":"a4","gsm":80,"angle":20,"speed":15,"trim":{"dihedralLeft":5,"bogus":1}}', "unknown trim field"],
		['{"planeId":"dart","paperId":"a4","gsm":80,"angle":20,"speed":15,"trim":null}', "null trim"],
		['{"planeId":"dart","paperId":"a4","gsm":90,"angle":20,"speed":15}', "unsupported gsm 90"],
		['{"planeId":"dart","paperId":"a4","gsm":75,"angle":20,"speed":15}', "unsupported gsm 75"],
	]
	for c in fly_bad:
		var m_setup := _json(b.fold_mesh(DART_MESH))
		var m_setup_tok: String = m_setup.get("token", "")
		var ok_res := _json(b.fly(DART_REQ))
		var srev: String = _json(b.samples_meta()).get("revision", "")
		_check(m_setup.get("ok", false) == true and m_setup_tok != "" and b.mesh_vertices(m_setup_tok).size() == 58 * 24, "setup mesh readable before bad fly case")
		_check(ok_res.get("ok", false) == true and srev != "" and b.samples_chunk(0, 1, srev).size() == ROW_WIDTH * 8, "setup flight before bad case")
		_check(_json(b.mesh_meta()).get("ok", false) == true, "setup mesh_meta ok before bad fly case")
		var r := _json(b.fly(c[0]))
		_check(r.get("ok", true) == false and r.get("error", "") != "", "fly rejects " + c[1])
		_check(r.get("invalidated", false) == true, "fly rejection invalidates (%s)" % c[1])
		_check(_json(b.samples_meta()).get("ok", true) == false, "fly rejection clears samples_meta (%s)" % c[1])
		_check(b.samples_chunk(0, 1, srev).size() == 0, "fly rejection kills old sample token (%s)" % c[1])
		_check(_json(b.mesh_meta()).get("ok", true) == false, "fly rejection clears mesh_meta (%s)" % c[1])
	# After all the rejections, valid operations still work.
	var good := _json(b.fold_mesh(DART_MESH))
	var gtok: String = good.get("token", "")
	_check(good.get("ok", false) == true and b.mesh_vertices(gtok).size() == 58 * 24, "valid mesh works after strict JSON errors")
	var gfly := _json(b.fly(DART_REQ))
	_check(gfly.get("ok", false) == true and int(gfly.get("sampleCount", 0)) == DART_SAMPLES, "valid fly works after strict JSON errors")
	_check(b.ping() == BRIDGE_VERSION, "bridge alive after strict JSON errors")
	b.free()

func _probe_identity() -> void:
	var b := _new_bridge()
	# 1. dart a4 mesh + same-geometry flight.
	var m1 := _json(b.fold_mesh(DART_MESH))
	var m1t: String = m1.get("token", "")
	var m1d: String = m1.get("stateDigest", "")
	var f1 := _json(b.fly(DART_REQ))
	var sm1 := _json(b.samples_meta())
	var s1t: String = sm1.get("revision", "")
	_check(m1.get("ok", false) == true and f1.get("ok", false) == true and m1d != "" and m1t != "" and s1t != "", "identity setup mesh+fly with non-empty digest/tokens")
	_check(sm1.get("geometryDigest", "") != "" and sm1.get("geometryDigest", "") == m1d and sm1.get("meshRevision", "") == m1t, "identity: same geometry binds mesh+flight")
	_check(b.mesh_vertices(m1t).size() == 58 * 24 and b.samples_chunk(0, 5, s1t).size() == 5 * ROW_WIDTH * 8, "identity: both tokens readable")
	# 2. New mesh (suzanne) kills both old mesh and old flight tokens.
	var m2 := _json(b.fold_mesh('{"planeId":"suzanne","paperId":"a4"}'))
	var m2t: String = m2.get("token", "")
	_check(m2.get("ok", false) == true and m2t != "" and m2.get("stateDigest", "") != "" and m2t != m1t, "identity: suzanne mesh has new token")
	_check(b.mesh_vertices(m1t).size() == 0, "identity: old mesh token dead after new mesh")
	_check(b.samples_chunk(0, 5, s1t).size() == 0 and _json(b.samples_meta()).get("ok", true) == false, "identity: successful fold_mesh clears old flight")
	_check(b.mesh_vertices(m2t).size() == int(m2.get("vertices", 0)) * 24, "identity: new mesh token readable")
	# 3. Fly suzanne; mesh kept (same geometry) and new sample token.
	var f2 := _json(b.fly('{"planeId":"suzanne","paperId":"a4","gsm":80,"grade":"copy","angle":28,"speed":20}'))
	var sm2 := _json(b.samples_meta())
	var s2t: String = sm2.get("revision", "")
	_check(f2.get("ok", false) == true and sm2.get("geometryDigest", "") != "" and sm2.get("geometryDigest", "") == m2.get("stateDigest", ""), "identity: suzanne flight matches mesh digest")
	_check(sm2.get("meshRevision", "") == m2t and b.mesh_vertices(m2t).size() > 0, "identity: suzanne mesh kept for same geometry")
	_check(s2t != s1t and b.samples_chunk(0, 5, s2t).size() == 5 * ROW_WIDTH * 8, "identity: new flight token readable")
	# 4. Fly dart again (different geometry from cached suzanne mesh): mesh dropped, flight token valid.
	var f3 := _json(b.fly(DART_REQ))
	var sm3 := _json(b.samples_meta())
	var s3t: String = sm3.get("revision", "")
	_check(f3.get("ok", false) == true and sm3.get("geometryDigest", "") != "" and sm3.get("geometryDigest", "") == m1d, "identity: dart flight geometry digest returns")
	_check(m2.get("stateDigest", "") != "" and sm3.get("geometryDigest", "") != m2.get("stateDigest", ""), "identity: suzanne vs dart geometry differ")
	_check(b.mesh_vertices(m2t).size() == 0 and _json(b.mesh_meta()).get("ok", true) == false, "identity: mismatched mesh dropped by flight")
	_check(b.samples_chunk(0, 5, s2t).size() == 0 and b.samples_chunk(0, 5, s3t).size() == 5 * ROW_WIDTH * 8, "identity: old flight token dead, new token readable")
	# 5. Metadata/bytes coherence: meta token is the only token that reads bytes.
	var m4 := _json(b.fold_mesh(DART_MESH))
	var m4t: String = m4.get("token", "")
	var mm := _json(b.mesh_meta())
	_check(mm.get("token", "") == m4t and b.mesh_vertices(mm.get("token", "")).size() == 58 * 24, "identity: mesh_meta token reads mesh bytes")
	var f4 := _json(b.fly(DART_REQ))
	var sm4 := _json(b.samples_meta())
	_check(sm4.get("requestDigest", "") == f4.get("requestDigest", "") and b.samples_chunk(0, 1, sm4.get("revision", "")).size() == ROW_WIDTH * 8, "identity: samples_meta token reads sample bytes")
	_check(b.mesh_vertices(m4t).size() == 58 * 24 and sm4.get("meshRevision", "") == m4t, "identity: same-geometry mesh remains coherent")
	b.free()

func _probe_validation() -> void:
	var b := _new_bridge()
	var cases := [
		['{"planeId":"nope","paperId":"a4","gsm":80,"angle":20,"speed":15}', "unknown plane"],
		['{"planeId":"dart","paperId":"nope","gsm":80,"angle":20,"speed":15}', "unknown paper"],
		['{"planeId":"dart","paperId":"a4","gsm":-1,"angle":20,"speed":15}', "negative gsm"],
		['{"planeId":"dart","paperId":"a4","gsm":80,"grade":"nope","angle":20,"speed":15}', "unknown grade"],
		['{"planeId":"dart","paperId":"a4","gsm":80,"angle":-1,"speed":15}', "angle < 0"],
		['{"planeId":"dart","paperId":"a4","gsm":80,"angle":75.1,"speed":15}', "angle > 75"],
		['{"planeId":"dart","paperId":"a4","gsm":80,"angle":20,"speed":5.9}', "speed < 6"],
		['{"planeId":"dart","paperId":"a4","gsm":80,"angle":20,"speed":28.1}', "speed > 28"],
		['{"planeId":"dart","paperId":"a4","gsm":80,"angle":20,"speed":15,"wind":4.1}', "wind > 4"],
		['{"planeId":"dart","paperId":"a4","gsm":80,"angle":20,"speed":15,"crosswind":-4.1}', "crosswind < -4"],
		['{"planeId":"dart","paperId":"a4","gsm":80,"angle":20,"speed":15,"model":"other"}', "unknown model"],
		['{"planeId":"dart","paperId":"a4","gsm":80,"angle":20,"speed":15,"upToStep":-1}', "negative step"],
		['{"planeId":"dart","paperId":"a4","gsm":80,"angle":20,"speed":15,"upToStep":99}', "step > total"],
	]
	for c in cases:
		var res := _json(b.fly(c[0]))
		_check(res.get("ok", true) == false and res.get("error", "") != "", "fly rejects " + c[1])
		_check(b.samples_chunk(0, 1, "stale-token").size() == 0, "failed fly leaves no samples (%s)" % c[1])
	var bounds := [
		'{"planeId":"dart","paperId":"a4","gsm":70,"angle":0,"speed":6}',
		'{"planeId":"dart","paperId":"a4","gsm":100,"angle":75,"speed":28,"wind":4,"crosswind":4}',
		'{"planeId":"dart","paperId":"a4","gsm":80,"angle":20,"speed":15,"wind":-4,"crosswind":-4}',
	]
	for raw in bounds:
		var ok := _json(b.fly(raw))
		_check(ok.get("ok", false) == true and int(ok.get("sampleCount", 0)) > 0, "fly accepts boundary " + raw.substr(0, 60))
	_check(b.ping() == BRIDGE_VERSION, "bridge alive after validation errors")
	b.free()

func _probe_reset_cancel() -> void:
	var b := _new_bridge()
	var m := _json(b.fold_mesh(DART_MESH))
	var mtok: String = m.get("token", "")
	var f := _json(b.fly(DART_REQ))
	var srev: String = _json(b.samples_meta()).get("revision", "")
	_check(m.get("ok", false) == true and mtok != "" and b.mesh_vertices(mtok).size() == 58 * 24, "reset/cancel setup mesh readable")
	_check(f.get("ok", false) == true and srev != "" and b.samples_chunk(0, 1, srev).size() == ROW_WIDTH * 8, "reset/cancel setup flight readable")
	var c := _json(b.cancel())
	_check(c.get("ok", false) == true and c.get("cancelled", false) == true, "cancel ok")
	_check(c.get("synchronous", false) == true and c.get("inFlight", true) == false, "cancel reports synchronous (Go calls are not interruptible)")
	_check(c.get("samplesInvalidated", false) == true and c.get("meshKept", false) == true, "cancel invalidates samples, keeps mesh")
	_check(b.samples_chunk(0, 1, srev).size() == 0, "cancel drops samples")
	_check(_json(b.samples_meta()).get("ok", true) == false, "cancel clears samples_meta")
	_check(b.mesh_vertices(mtok).size() == 58 * 24, "cancel keeps mesh readable with its token")
	var r := _json(b.reset())
	_check(r.get("ok", false) == true and int(r.get("resets", 0)) >= 1, "reset ok")
	_check(b.mesh_vertices(mtok).size() == 0, "reset kills mesh token")
	_check(b.get_launch().size() == 8 and float(b.get_launch()[0]) == 0.0, "reset clears launch")
	var exact := _json(b.get_launch_exact())
	_check(float(exact.get("launch", {}).get("angleDeg", -1)) == 0.0, "reset clears exact launch")
	for i in 5:
		_check(_json(b.reset()).get("ok", false) == true, "repeated reset %d" % i)
	var again := _json(b.fly(DART_REQ))
	var arev: String = _json(b.samples_meta()).get("revision", "")
	_check(again.get("ok", false) == true and int(again.get("sampleCount", 0)) == DART_SAMPLES, "fly works after resets")
	_check(b.samples_chunk(0, DART_SAMPLES, arev).size() == DART_SAMPLES * ROW_WIDTH * 8, "samples intact after reset cycle")
	b.free()

func _mean(values: Array) -> float:
	if values.is_empty():
		return 0.0
	var total := 0.0
	for v in values:
		total += float(v)
	return total / float(values.size())

func _percentile(sorted: Array, p: float) -> float:
	if sorted.is_empty():
		return 0.0
	var idx := int(clamp(ceil(p * sorted.size()) - 1.0, 0.0, float(sorted.size() - 1)))
	return float(sorted[idx])

var _stats_pre := ""
var _stats_post := ""

func _probe_stress() -> void:
	var s0 := _new_bridge()
	_stats_pre = s0.runtime_stats()
	s0.free()
	var fly_ms: Array[float] = []
	var chunk_ms: Array[float] = []
	var mesh_ms: Array[float] = []
	var inst_ms: Array[float] = []
	var bad := 0
	var rounds := 100
	for i in rounds:
		var t_inst := Time.get_ticks_usec()
		var b := _new_bridge()
		inst_ms.append(float(Time.get_ticks_usec() - t_inst) / 1000.0)
		if b.ping() != BRIDGE_VERSION:
			bad += 1
		var plane: String = PLANES[i % PLANES.size()]
		var t_mesh := Time.get_ticks_usec()
		var m := _json(b.fold_mesh('{"planeId":"%s","paperId":"a4"}' % plane))
		mesh_ms.append(float(Time.get_ticks_usec() - t_mesh) / 1000.0)
		var mtok: String = m.get("token", "")
		var t_fly := Time.get_ticks_usec()
		var f := _json(b.fly('{"planeId":"%s","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":15}' % plane))
		fly_ms.append(float(Time.get_ticks_usec() - t_fly) / 1000.0)
		if m.get("ok", false) != true or f.get("ok", false) != true:
			bad += 1
		else:
			var sm := _json(b.samples_meta())
			var n := int(f.get("sampleCount", 0))
			var rev: String = sm.get("revision", "")
			var t_chunk := Time.get_ticks_usec()
			var bytes: PackedByteArray = b.samples_chunk(0, n, rev)
			chunk_ms.append(float(Time.get_ticks_usec() - t_chunk) / 1000.0)
			# V00583 #1: missing/zero fields must fail, never compare 0 == 0.
			if n <= 0 or int(m.get("vertices", 0)) <= 0 or mtok == "" or m.get("stateDigest", "") == "":
				bad += 1
			if sm.get("ok", false) != true or rev == "" or sm.get("geometryDigest", "") == "" or sm.get("geometryDigest", "") != m.get("stateDigest", ""):
				bad += 1
			if bytes.size() != n * ROW_WIDTH * 8 or b.mesh_vertices(mtok).size() != int(m.get("vertices", 0)) * 24:
				bad += 1
			if b.samples_chunk(0, n, "stale").size() != 0:
				bad += 1
		if i % 10 == 0:
			# V00583 #4: reset/cancel are asserted, not fire-and-forget.
			var rr := _json(b.reset())
			if rr.get("ok", false) != true or int(rr.get("resets", 0)) < 1:
				bad += 1
			var cc := _json(b.cancel())
			if cc.get("ok", false) != true or b.mesh_vertices(mtok).size() != 0 or b.get_launch().size() != 8:
				bad += 1
		b.free()
	fly_ms.sort()
	chunk_ms.sort()
	mesh_ms.sort()
	inst_ms.sort()
	_check(bad == 0, "stress %d rounds with zero bridge errors (bad=%d)" % [rounds, bad])
	_check(fly_ms.size() == rounds and chunk_ms.size() == rounds and mesh_ms.size() == rounds and inst_ms.size() == rounds, "stress timing arrays complete (fly=%d chunk=%d)" % [fly_ms.size(), chunk_ms.size()])
	var b2 := _new_bridge()
	var final := _json(b2.fly(DART_REQ))
	_check(final.get("ok", false) == true and absf(float(final.get("distance", 0)) - DART_DISTANCE) <= 1e-8, "post-stress fresh bridge baseline distance")
	_stats_post = b2.runtime_stats()
	b2.free()
	var pre_stats := _json(_stats_pre)
	var post_stats := _json(_stats_post)
	# V00583 #2: validate stats payloads BEFORE deriving deltas from defaults.
	var stats_ok: bool = pre_stats.get("ok", false) == true and post_stats.get("ok", false) == true and pre_stats.has("heapAlloc") and post_stats.has("heapAlloc") and pre_stats.has("goroutines") and post_stats.has("goroutines")
	_check(stats_ok, "runtime_stats ok before/after with heapAlloc and goroutines present")
	var heap_delta := int(post_stats.get("heapAlloc", 0)) - int(pre_stats.get("heapAlloc", 0))
	if stats_ok:
		_check(heap_delta < 64 * 1024 * 1024, "Go heap bounded across 100 rounds (delta=%d bytes)" % heap_delta)
		_check(int(post_stats.get("goroutines", 999)) <= int(pre_stats.get("goroutines", 0)) + 8, "Go goroutines bounded across 100 rounds")
	print("GOHEAP before_alloc=%d before_sys=%d before_goroutines=%d after_alloc=%d after_sys=%d after_goroutines=%d total_alloc=%d num_gc=%d go=%s" % [
		int(pre_stats.get("heapAlloc", 0)), int(pre_stats.get("heapSys", 0)), int(pre_stats.get("goroutines", 0)),
		int(post_stats.get("heapAlloc", 0)), int(post_stats.get("heapSys", 0)), int(post_stats.get("goroutines", 0)),
		int(post_stats.get("totalAlloc", 0)), int(post_stats.get("numGC", 0)), str(post_stats.get("goVersion", "?"))])
	print("PERF rounds=%d fly_avg_ms=%.3f fly_p50_ms=%.3f fly_p95_ms=%.3f fly_max_ms=%.3f chunk_avg_ms=%.3f chunk_p50_ms=%.3f chunk_p95_ms=%.3f mesh_avg_ms=%.3f mesh_p50_ms=%.3f mesh_p95_ms=%.3f instantiate_avg_ms=%.3f instantiate_p50_ms=%.3f instantiate_p95_ms=%.3f" % [
		rounds,
		_mean(fly_ms), _percentile(fly_ms, 0.50), _percentile(fly_ms, 0.95), (fly_ms[fly_ms.size() - 1] if not fly_ms.is_empty() else 0.0),
		_mean(chunk_ms), _percentile(chunk_ms, 0.50), _percentile(chunk_ms, 0.95),
		_mean(mesh_ms), _percentile(mesh_ms, 0.50), _percentile(mesh_ms, 0.95),
		_mean(inst_ms), _percentile(inst_ms, 0.50), _percentile(inst_ms, 0.95),
	])
