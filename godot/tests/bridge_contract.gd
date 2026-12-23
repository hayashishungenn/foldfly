extends SceneTree
## FoldFly kernel bridge contract probe (schema 2).
##
## Run headlessly:
##   godot --headless --path godot --script res://tests/bridge_contract.gd
##
## Every value crossing the cgo / GDExtension boundary is checked against the
## pure Go contract: real folded mesh buffers, exact f64 trajectory bytes,
## authoritative flight summary, validation errors, lifecycle reset/cancel,
## and 100 instantiate/free + fly rounds. Exit code 0 only if every check
## passes. The probe never opens a window or reads the screen.

const BRIDGE_VERSION := "foldfly-bridge/v7"
const SAMPLE_FIELDS := "t,px,py,pz,pitch,psi,phi,vx,vy,vz,alpha,beta,cl,cd"
const ROW_WIDTH := 14

# Frozen Windows baseline for dart / a4 / 80 gsm / copy / 20° / 15 m/s
# (tests/fixed-samples/baseline-go.json) at the 1e-8 band the Go test uses.
const DART_DISTANCE := 14.005611015808642
const DART_DURATION := 2.405608508139446
const DART_HEIGHT := 3.237054191591182
const DART_SAMPLES := 76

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
	print("FoldFly bridge contract probe: engine=", Engine.get_version_info().get("string", "?"), " os=", OS.get_name(), " arch=", Engine.get_architecture_name())
	if not ClassDB.class_exists("FoldFlyBridge"):
		print("FAIL FoldFlyBridge class not registered")
		quit(1)
		return
	_probe_static()
	_probe_legacy()
	_probe_fold_state()
	_probe_mesh()
	_probe_flight()
	_probe_validation()
	_probe_reset_cancel()
	_probe_stress()
	var elapsed_ms := float(Time.get_ticks_usec() - t0) / 1000.0
	if _fails.is_empty():
		print("RESULT ok checks=%d failures=0 elapsed_ms=%.1f" % [_checks, elapsed_ms])
		quit(0)
	else:
		print("RESULT failed checks=%d failures=%d elapsed_ms=%.1f" % [_checks, _fails.size(), elapsed_ms])
		quit(1)

func _new_bridge() -> Object:
	return ClassDB.instantiate("FoldFlyBridge")

func _probe_static() -> void:
	var b := _new_bridge()
	_check(b.ping() == BRIDGE_VERSION, "legacy ping tag")
	var info := _json(b.bridge_info())
	_check(info.get("ok", false) == true, "bridge_info ok")
	_check(info.get("bridgeVersion", "") == BRIDGE_VERSION, "bridge_info version")
	_check(int(info.get("contractSchema", 0)) == 2, "bridge_info schema=2")
	_check(int(info.get("flightModelVersion", 0)) == 7, "bridge_info flight model v7")
	_check(int(info.get("foldEngineVersion", 0)) == 6, "bridge_info fold engine v6")
	_check(int(info.get("planeCount", 0)) == 7, "bridge_info planeCount=7")
	_check(int(info.get("paperCount", 0)) == 7, "bridge_info paperCount=7")
	_check(int(info.get("sampleRowWidth", 0)) == ROW_WIDTH, "bridge_info row width 14")
	_check(info.get("sampleFields", "") == SAMPLE_FIELDS, "bridge_info sample fields")

	var cat := _json(b.catalog())
	_check(cat.has("planes") and cat.has("papers") and cat.has("grades"), "catalog present")
	var planes: Array = cat.get("planes", [])
	_check(planes.size() == 7, "catalog has 7 planes")
	var dart_ok := false
	for p in planes:
		_check(int(p.get("stepCount", -1)) == p.get("steps", []).size(), "catalog %s steps==stepCount" % p.get("id", "?"))
		if p.get("id", "") == "dart":
			dart_ok = p.get("name", "") == "经典尖头机" and int(p.get("stepCount", 0)) == 6 and p.get("steps", [])[0].get("title", "") != ""
	_check(dart_ok, "catalog dart metadata + step titles")
	_check(cat.get("papers", []).size() == 7, "catalog papers=7")
	_check(cat.get("grades", []).size() == 8, "catalog grades=8")
	var weights: Array = cat.get("weights", [])
	_check(weights.size() == 3 and int(weights[0]) == 70 and int(weights[1]) == 80 and int(weights[2]) == 100, "catalog weights")
	var bounds: Dictionary = cat.get("bounds", {})
	_check(float(bounds.get("maxAngle", 0)) == 75.0 and float(bounds.get("minSpeed", 0)) == 6.0 and float(bounds.get("maxSpeed", 0)) == 28.0, "catalog bounds")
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
	# Adjustment changes the geometry digest at the same step count.
	var base := _json(b.fold_state('{"planeId":"dart","paperId":"a4","upToStep":3}'))
	var adj := _json(b.fold_state('{"planeId":"dart","paperId":"a4","upToStep":3,"adjustments":{"2:0":{"ax":0.008,"ay":0,"bx":0.008,"by":0}}}'))
	_check(adj.get("ok", false) == true and adj.get("digest", "") != base.get("digest", ""), "fold_state adjustment changes digest")
	# All seven planes resolve at full program.
	for id in ["dart", "suzanne", "mach5", "skyking", "nakamura", "zerofighter", "blackburn"]:
		var st := _json(b.fold_state('{"planeId":"%s","paperId":"a4"}' % id))
		_check(st.get("ok", false) == true and st.get("hasMesh", false) == true, "fold_state %s full hasMesh" % id)
	# Rejections never crash.
	var bad := _json(b.fold_state('{"planeId":"nope","paperId":"a4"}'))
	_check(bad.get("ok", true) == false and bad.get("error", "") != "", "fold_state rejects unknown plane")
	var bad2 := _json(b.fold_state('{"planeId":"dart","paperId":"a4","upToStep":99}'))
	_check(bad2.get("ok", true) == false, "fold_state rejects out-of-range step")
	var bad3 := _json(b.fold_state('{not json'))
	_check(bad3.get("ok", true) == false, "fold_state rejects malformed JSON")
	_check(b.ping() == BRIDGE_VERSION, "bridge alive after fold errors")
	b.free()

func _probe_mesh() -> void:
	var b := _new_bridge()
	var meta := _json(b.fold_mesh('{"planeId":"dart","paperId":"a4"}'))
	_check(meta.get("ok", false) == true, "fold_mesh dart ok")
	var rev: String = meta.get("rev", "")
	_check(rev.begins_with("s6|lay16|face16|v58|h"), "dart mesh revision shape: " + rev)
	_check(int(meta.get("faces", 0)) == 16, "dart mesh faces=16")
	_check(int(meta.get("vertices", 0)) == 58, "dart mesh vertices=58 (kernel geometry)")
	_check(int(meta.get("triangles", 0)) > 0, "dart mesh triangles>0")
	_check(meta.get("stateDigest", "") != "", "dart mesh state digest")
	_check(b.get_mesh_revision() == rev, "legacy mesh revision mirrors mesh rev")
	var summary = b.get_mesh_summary()
	_check(int(summary[0]) == 16 and int(summary[1]) == 58, "legacy mesh summary after fold_mesh")

	var vbytes: PackedByteArray = b.mesh_vertices()
	var nbytes: PackedByteArray = b.mesh_normals()
	var ibytes: PackedByteArray = b.mesh_indices()
	var fbytes: PackedByteArray = b.mesh_face_ids()
	_check(vbytes.size() == 58 * 24, "vertex bytes = verts*3*8")
	_check(nbytes.size() == 58 * 24, "normal bytes = verts*3*8")
	_check(ibytes.size() == int(meta.get("triangles", 0)) * 3 * 4, "index bytes = tris*3*4")
	_check(fbytes.size() == 58 * 4, "face id bytes = verts*4")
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
		if absf(l - 1.0) > 1e-9:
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

	# Repeat fold_mesh gives the same rev (stable cache key) and same bytes.
	var meta2 := _json(b.fold_mesh('{"planeId":"dart","paperId":"a4"}'))
	_check(meta2.get("rev", "") == rev, "repeat fold_mesh same revision")
	_check(b.mesh_vertices() == vbytes, "repeat fold_mesh identical vertex bytes")

	# Adjustment changes real vertices and the revision.
	var adj := _json(b.fold_mesh('{"planeId":"dart","paperId":"a4","adjustments":{"2:0":{"ax":0.008,"ay":0,"bx":0.008,"by":0}}}'))
	_check(adj.get("ok", false) == true and adj.get("rev", "") != rev, "adjusted mesh has new revision")
	_check(b.mesh_vertices() != vbytes, "adjusted mesh vertices changed")

	# All seven planes produce real meshes with consistent buffers.
	for id in ["dart", "suzanne", "mach5", "skyking", "nakamura", "zerofighter", "blackburn"]:
		var m := _json(b.fold_mesh('{"planeId":"%s","paperId":"a4"}' % id))
		var ok: bool = m.get("ok", false) == true and int(m.get("faces", 0)) > 0 and int(m.get("vertices", 0)) > 0
		if ok:
			ok = b.mesh_vertices().size() == int(m.get("vertices", 0)) * 24 and b.mesh_normals().size() == int(m.get("vertices", 0)) * 24
			ok = ok and b.mesh_indices().size() == int(m.get("triangles", 0)) * 12
		_check(ok, "mesh buffers consistent for " + id)
	# fold_state invalidates the mesh cache.
	var _st = b.fold_state('{"planeId":"dart","paperId":"a4","upToStep":2}')
	_check(b.mesh_vertices().size() == 0, "fold_state clears cached mesh")
	var no_mesh := _json(b.mesh_meta())
	_check(no_mesh.get("ok", true) == false, "mesh_meta errors when no mesh cached")
	b.free()

func _probe_flight() -> void:
	var b := _new_bridge()
	# First fold mesh so both caches are populated, then fly.
	var _m := _json(b.fold_mesh('{"planeId":"dart","paperId":"a4"}'))
	var req := '{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":15,"wind":0,"crosswind":0}'
	var res := _json(b.fly(req))
	_check(res.get("ok", false) == true, "fly dart ok")
	_check(res.get("bridgeVersion", "") == BRIDGE_VERSION, "fly bridge version")
	_check(res.get("model", "") == "legacy-empirical-v7", "fly model id")
	_check(int(res.get("flightModelVersion", 0)) == 7, "fly flight model version 7")
	_check(int(res.get("foldEngineVersion", 0)) == 6, "fly fold engine version 6")
	_check(res.get("planeId", "") == "dart" and res.get("paperId", "") == "a4", "fly plane/paper echo")
	_check(res.get("planeName", "") == "经典尖头机", "fly plane name")
	_check(float(res.get("seed", -1)) == 0.0, "fly gust seed pinned to 0")
	_check(int(res.get("step", 0)) == 6 and int(res.get("totalSteps", 0)) == 6, "fly step 6/6")
	_check(res.get("landed", false) == true, "fly landed")
	_check(int(res.get("sampleCount", 0)) == DART_SAMPLES, "fly sampleCount=76")
	_check(int(res.get("sampleRowWidth", 0)) == ROW_WIDTH, "fly rowWidth=14")
	_check_near(float(res.get("distance", 0)), DART_DISTANCE, 1e-8, "fly distance vs frozen baseline")
	_check_near(float(res.get("duration", 0)), DART_DURATION, 1e-8, "fly duration vs frozen baseline")
	_check_near(float(res.get("height", 0)), DART_HEIGHT, 1e-8, "fly height vs frozen baseline")
	_check(absf(float(res.get("drift", 1))) <= 1e-12, "fly drift=0 without crosswind")
	var digest: String = res.get("requestDigest", "")
	_check(digest.length() == 64, "fly request digest sha256")
	var aero: Dictionary = res.get("aero", {})
	_check(float(aero.get("mass", 0)) > 0.001 and float(aero.get("span", 0)) > 0.02 and float(aero.get("wingArea", 0)) > 0.001, "fly extracted aero populated")
	var launch: Dictionary = res.get("launch", {})
	_check(float(launch.get("angleDeg", -1)) == 20.0 and float(launch.get("speedMps", -1)) == 15.0, "fly launch exact f64")
	_check(launch.get("modelId", "") == "legacy-empirical-v7" and launch.get("digest", "") == digest, "fly launch model+digest")
	var trim: Array = launch.get("trimRaw", [])
	_check(trim.size() == 4 and float(trim[0]) == 0.0, "fly launch trim zeros")
	_check(int(b.get_sample_count()) == DART_SAMPLES, "legacy sample count mirrors fly")
	var launch_exact := _json(b.get_launch_exact())
	_check(float(launch_exact.get("launch", {}).get("speedMps", 0)) == 15.0, "legacy launch mirrors fly")

	var smeta := _json(b.samples_meta())
	_check(smeta.get("ok", false) == true and int(smeta.get("count", 0)) == DART_SAMPLES, "samples_meta count")
	_check(smeta.get("fields", "") == SAMPLE_FIELDS and int(smeta.get("rowWidth", 0)) == ROW_WIDTH, "samples_meta layout")
	_check(smeta.get("requestDigest", "") == digest, "samples_meta digest")

	var full: PackedByteArray = b.samples_chunk(0, DART_SAMPLES)
	_check(full.size() == DART_SAMPLES * ROW_WIDTH * 8, "samples full byte length")
	var rows: PackedFloat64Array = full.to_float64_array()
	_check(rows.size() == DART_SAMPLES * ROW_WIDTH, "samples full float count")
	if rows.size() >= ROW_WIDTH:
		_check_near(rows[0], 0.0, 0.0, "sample[0].t=0")
		_check_near(rows[1], 0.0, 0.0, "sample[0].x=0")
		_check_near(rows[2], 1.5, 0.0, "sample[0].y=1.5m launch height")
		# pitch = 20° exactly as radians from kernel: varsin verifies nonzero attitude.
		_check_near(rows[4], deg_to_rad(20.0), 1e-12, "sample[0].pitch=20deg")
	var last := (DART_SAMPLES - 1) * ROW_WIDTH
	_check_near(rows[last + 2], 0.0, 1e-9, "last sample y=0 landed")
	_check_near(rows[last], float(res.get("duration", 0)), 1e-12, "last sample t=duration")
	_check_near(rows[last + 1], float(res.get("distance", 0)), 1e-9, "last sample x=distance")
	var chunk: PackedByteArray = b.samples_chunk(10, 5)
	_check(chunk.size() == 5 * ROW_WIDTH * 8, "samples chunk length")
	_check(chunk == full.slice(10 * ROW_WIDTH * 8, 15 * ROW_WIDTH * 8), "samples chunk matches full slice")
	_check(b.samples_chunk(DART_SAMPLES, 1).size() == 0, "out-of-range chunk empty")
	_check(b.samples_chunk(-1, 1).size() == 0, "negative offset chunk empty")
	_check(b.samples_chunk(0, 0).size() == 0, "zero count chunk empty")
	var finite := true
	for v in rows:
		if is_nan(v) or is_inf(v):
			finite = false
			break
	_check(finite, "all trajectory samples finite")

	# Determinism: repeat fly → identical summary, digest and sample bytes.
	var res2 := _json(b.fly(req))
	_check(res2.get("requestDigest", "") == digest and float(res2.get("distance", 0)) == float(res.get("distance", 0)), "repeat fly deterministic")
	_check(b.samples_chunk(0, DART_SAMPLES) == full, "repeat fly sample bytes identical")

	# Changing paper/grade/speed changes digest and real physics.
	var slow := _json(b.fly('{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":10}'))
	_check(slow.get("ok", false) == true and slow.get("requestDigest", "") != digest, "speed change changes digest")
	_check(float(slow.get("distance", 0)) < DART_DISTANCE, "slower throw travels shorter")
	var heavy := _json(b.fly('{"planeId":"dart","paperId":"a4","gsm":100,"grade":"copy","angle":20,"speed":15}'))
	_check(heavy.get("ok", false) == true and float(heavy.get("distance", 0)) != DART_DISTANCE, "gsm change changes flight")
	var letter := _json(b.fly('{"planeId":"dart","paperId":"letter","gsm":80,"grade":"copy","angle":20,"speed":15}'))
	_check(letter.get("ok", false) == true and letter.get("requestDigest", "") != digest, "paper spec change changes digest")

	# Crosswind triggers the lateral channel: non-zero drift and lateral state.
	var cross := _json(b.fly('{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":15,"crosswind":4}'))
	_check(cross.get("ok", false) == true and absf(float(cross.get("drift", 0))) > 1e-6, "crosswind produces lateral drift")
	var crows: PackedFloat64Array = b.samples_chunk(0, int(cross.get("sampleCount", 0))).to_float64_array()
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
	# Trim changes result through kernel ValidateTrim/ApplyTrim.
	var trimmed := _json(b.fly('{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":15,"trim":{"dihedralLeft":10,"dihedralRight":10,"winglet":0,"trailingEdge":0}}'))
	_check(trimmed.get("ok", false) == true and trimmed.get("requestDigest", "") != digest, "trim applies through kernel")
	var bad_trim := _json(b.fly('{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":15,"trim":{"dihedralLeft":25}}'))
	_check(bad_trim.get("ok", true) == false, "out-of-range trim rejected")
	# fold_state invalidation drops samples; flying again repopulates.
	var _s = b.fold_state('{"planeId":"dart","paperId":"a4"}')
	_check(_json(b.samples_meta()).get("ok", true) == false, "fold_state clears flight samples")
	_check(b.samples_chunk(0, 1).size() == 0, "cleared samples chunk empty")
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
		['{broken', "malformed JSON"],
	]
	for c in cases:
		var res := _json(b.fly(c[0]))
		_check(res.get("ok", true) == false and res.get("error", "") != "", "fly rejects " + c[1])
		_check(b.samples_chunk(0, 1).size() == 0, "failed fly leaves no stale samples (%s)" % c[1])
	# Boundary values are accepted (0°, 75°, 6 m/s, 28 m/s, ±4 wind).
	var bounds := [
		'{"planeId":"dart","paperId":"a4","gsm":80,"angle":0,"speed":6}',
		'{"planeId":"dart","paperId":"a4","gsm":80,"angle":75,"speed":28,"wind":4,"crosswind":4}',
		'{"planeId":"dart","paperId":"a4","gsm":80,"angle":20,"speed":15,"wind":-4,"crosswind":-4}',
	]
	for raw in bounds:
		var ok := _json(b.fly(raw))
		_check(ok.get("ok", false) == true and int(ok.get("sampleCount", 0)) > 0, "fly accepts boundary " + raw.substr(0, 60))
	_check(b.ping() == BRIDGE_VERSION, "bridge alive after validation errors")
	b.free()

func _probe_reset_cancel() -> void:
	var b := _new_bridge()
	var _m := _json(b.fold_mesh('{"planeId":"dart","paperId":"a4"}'))
	var _f := _json(b.fly('{"planeId":"dart","paperId":"a4","gsm":80,"angle":20,"speed":15}'))
	var c := _json(b.cancel())
	_check(c.get("ok", false) == true and c.get("cancelled", false) == true, "cancel ok")
	_check(b.samples_chunk(0, 1).size() == 0, "cancel drops samples")
	var r := _json(b.reset())
	_check(r.get("ok", false) == true and int(r.get("resets", 0)) >= 1, "reset ok")
	_check(b.samples_chunk(0, 1).size() == 0 and b.mesh_vertices().size() == 0, "reset clears buffers")
	_check(int(b.get_sample_count()) == 0 and b.get_mesh_revision() == "", "reset clears legacy fields")
	_check(b.get_launch().size() == 8 and float(b.get_launch()[0]) == 0.0, "reset clears launch")
	# Reset is idempotent and the bridge remains fully usable.
	for i in 5:
		_check(_json(b.reset()).get("ok", false) == true, "repeated reset %d" % i)
	var again := _json(b.fly('{"planeId":"dart","paperId":"a4","gsm":80,"angle":20,"speed":15}'))
	_check(again.get("ok", false) == true and int(again.get("sampleCount", 0)) == DART_SAMPLES, "fly works after resets")
	_check(b.samples_chunk(0, DART_SAMPLES).size() == DART_SAMPLES * ROW_WIDTH * 8, "samples intact after reset cycle")
	b.free()

func _percentile(sorted: Array, p: float) -> float:
	if sorted.is_empty():
		return 0.0
	var idx := int(clamp(ceil(p * sorted.size()) - 1.0, 0.0, float(sorted.size() - 1)))
	return float(sorted[idx])

func _mean(values: Array) -> float:
	if values.is_empty():
		return 0.0
	var total := 0.0
	for v in values:
		total += float(v)
	return total / float(values.size())

var _stats_pre := ""
var _stats_post := ""

func b2_stats_pre() -> String:
	return _stats_pre

func b2_stats_post() -> String:
	return _stats_post

func _probe_stress() -> void:
	var s0 := _new_bridge()
	_stats_pre = s0.runtime_stats()
	s0.free()
	var fly_req := '{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":15}'
	var mesh_req := '{"planeId":"dart","paperId":"a4"}'
	var rounds := 100
	var fly_ms: Array[float] = []
	var chunk_ms: Array[float] = []
	var mesh_ms: Array[float] = []
	var inst_ms: Array[float] = []
	var bad := 0
	for i in rounds:
		var t_inst := Time.get_ticks_usec()
		var b := _new_bridge()
		inst_ms.append(float(Time.get_ticks_usec() - t_inst) / 1000.0)
		if b.ping() != BRIDGE_VERSION:
			bad += 1
		# Rotate planes to exercise every program through the real kernel.
		var planes := ["dart", "suzanne", "mach5", "skyking", "nakamura", "zerofighter", "blackburn"]
		var plane: String = planes[i % planes.size()]
		var t_mesh := Time.get_ticks_usec()
		var m := _json(b.fold_mesh('{"planeId":"%s","paperId":"a4"}' % plane))
		mesh_ms.append(float(Time.get_ticks_usec() - t_mesh) / 1000.0)
		var t_fly := Time.get_ticks_usec()
		var f := _json(b.fly('{"planeId":"%s","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":15}' % plane))
		fly_ms.append(float(Time.get_ticks_usec() - t_fly) / 1000.0)
		if m.get("ok", false) != true or f.get("ok", false) != true:
			bad += 1
		else:
			var n := int(f.get("sampleCount", 0))
			var t_chunk := Time.get_ticks_usec()
			var bytes: PackedByteArray = b.samples_chunk(0, n)
			chunk_ms.append(float(Time.get_ticks_usec() - t_chunk) / 1000.0)
			if bytes.size() != n * ROW_WIDTH * 8 or b.mesh_vertices().size() != int(m.get("vertices", 0)) * 24:
				bad += 1
		# Occasionally interleave reset/cancel without leaking state across rounds.
		if i % 10 == 0:
			b.reset()
			b.cancel()
		b.free()
	fly_ms.sort()
	chunk_ms.sort()
	mesh_ms.sort()
	inst_ms.sort()
	_check(bad == 0, "stress %d rounds with zero bridge errors (bad=%d)" % [rounds, bad])
	# A final fresh instance still computes the frozen baseline exactly.
	var b2 := _new_bridge()
	var final := _json(b2.fly(fly_req))
	_check(final.get("ok", false) == true and absf(float(final.get("distance", 0)) - DART_DISTANCE) <= 1e-8, "post-stress fresh bridge baseline distance")
	_stats_post = b2.runtime_stats()
	b2.free()
	var pre_stats := _json(b2_stats_pre())
	var post_stats := _json(b2_stats_post())
	var heap_delta := int(post_stats.get("heapAlloc", 0)) - int(pre_stats.get("heapAlloc", 0))
	_check(pre_stats.get("ok", false) == true and post_stats.get("ok", false) == true, "runtime_stats ok before/after")
	_check(heap_delta < 64 * 1024 * 1024, "Go heap bounded across 100 rounds (delta=%d bytes)" % heap_delta)
	_check(int(post_stats.get("goroutines", 999)) <= int(pre_stats.get("goroutines", 0)) + 8, "Go goroutines bounded across 100 rounds")
	print("GOHEAP before_alloc=%d before_sys=%d before_goroutines=%d after_alloc=%d after_sys=%d after_goroutines=%d total_alloc=%d num_gc=%d go=%s" % [
		int(pre_stats.get("heapAlloc", 0)), int(pre_stats.get("heapSys", 0)), int(pre_stats.get("goroutines", 0)),
		int(post_stats.get("heapAlloc", 0)), int(post_stats.get("heapSys", 0)), int(post_stats.get("goroutines", 0)),
		int(post_stats.get("totalAlloc", 0)), int(post_stats.get("numGC", 0)), str(post_stats.get("goVersion", "?"))])
	print("PERF rounds=%d fly_avg_ms=%.3f fly_p50_ms=%.3f fly_p95_ms=%.3f fly_max_ms=%.3f chunk_avg_ms=%.3f chunk_p50_ms=%.3f chunk_p95_ms=%.3f mesh_avg_ms=%.3f mesh_p50_ms=%.3f mesh_p95_ms=%.3f instantiate_avg_ms=%.3f instantiate_p50_ms=%.3f instantiate_p95_ms=%.3f" % [
		rounds,
		_mean(fly_ms), _percentile(fly_ms, 0.50), _percentile(fly_ms, 0.95), fly_ms[fly_ms.size() - 1],
		_mean(chunk_ms), _percentile(chunk_ms, 0.50), _percentile(chunk_ms, 0.95),
		_mean(mesh_ms), _percentile(mesh_ms, 0.50), _percentile(mesh_ms, 0.95),
		_mean(inst_ms), _percentile(inst_ms, 0.50), _percentile(inst_ms, 0.95),
	])
