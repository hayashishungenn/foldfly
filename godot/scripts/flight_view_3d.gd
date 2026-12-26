extends SubViewportContainer
## Off-screen 3D presentation of the real folded mesh and authoritative flight
## samples. It only converts kernel coordinates/poses into Godot transforms:
##   kernel (x forward, y up, z lateral) -> Godot (x, y, z) directly
##   nose points along +X; display Euler = (roll φ about X, yaw -ψ about Y,
##   pitch about Z) so positive pitch lifts the nose; faces use real Newell
##   normals with culling disabled because paper is two-sided.
## A visual scale (4×) makes the ~0.3 m paper model readable in the field;
## it never feeds back into kernel calculations or scores.
## No physics runs here: planes collide with nothing and frame rate cannot
## change results.

const Tokens = preload("res://scripts/theme_tokens.gd")

const ROW_WIDTH := 14
const VISUAL_SCALE := 4.0
# Largest finite IEEE-754 binary32 value: Vector3 components are float32 in
# standard Godot builds, so a finite float64 beyond this narrows to ±INF.
const FLOAT32_MAX := 3.4028234663852886e38

var _vp: SubViewport
var _world: Node3D
var _cam: Camera3D
var _plane: MeshInstance3D
var _trail: MeshInstance3D
var _trail_mesh: ImmediateMesh
var _preview: MeshInstance3D
var _preview_mesh: ImmediateMesh
var _preview_count := 0
var _marker: MeshInstance3D
var _sun: DirectionalLight3D

var _mesh_token := ""
var _mesh_center := Vector3.ZERO
var _vertex_count := 0
var _tri_count := 0
var _bbox := AABB()

var _rows := PackedFloat64Array()
var _sample_count := 0
var _flight_revision := ""
var _duration := 0.0
var _pose := {}
var _trail_idx := -1
var _camera_mode := "showcase"
var _orbit_yaw := 0.0
var _orbit_pitch := 0.0
var _dragging := false
var _last_mouse := Vector2.ZERO

func _init() -> void:
	stretch = true
	custom_minimum_size = Vector2(480, 300)
	size_flags_horizontal = Control.SIZE_EXPAND_FILL
	size_flags_vertical = Control.SIZE_EXPAND_FILL
	mouse_filter = Control.MOUSE_FILTER_STOP

func _ready() -> void:
	_vp = SubViewport.new()
	_vp.name = "Viewport"
	_vp.own_world_3d = true
	_vp.transparent_bg = false
	_vp.render_target_update_mode = SubViewport.UPDATE_ALWAYS
	# SubViewportContainer(stretch=true) manages the SubViewport size from the
	# control rect; do not set _vp.size manually (Godot warns and ignores it).
	add_child(_vp)
	_build_world()

func _build_world() -> void:
	_world = Node3D.new()
	_world.name = "Field"
	_vp.add_child(_world)

	var we := WorldEnvironment.new()
	var env := Environment.new()
	env.background_mode = Environment.BG_SKY
	var sky := Sky.new()
	var sky_mat := ProceduralSkyMaterial.new()
	sky_mat.sky_top_color = Tokens.SKY
	sky_mat.sky_horizon_color = Tokens.SKY_HI
	sky_mat.ground_bottom_color = Tokens.GRASS
	sky_mat.ground_horizon_color = Tokens.SKY_HI
	sky.sky_material = sky_mat
	env.sky = sky
	env.ambient_light_source = Environment.AMBIENT_SOURCE_SKY
	env.ambient_light_energy = 0.55
	env.tonemap_mode = Environment.TONE_MAPPER_FILMIC
	we.environment = env
	_world.add_child(we)

	_sun = DirectionalLight3D.new()
	_sun.rotation_degrees = Vector3(-48, -35, 0)
	_sun.light_energy = 1.15
	_sun.shadow_enabled = false
	_world.add_child(_sun)

	_cam = Camera3D.new()
	_cam.fov = 48.0
	_cam.near = 0.05
	_cam.far = 400.0
	_cam.current = true
	_world.add_child(_cam)

	# Grass range along +X (kernel forward = distance).
	var ground := MeshInstance3D.new()
	var gplane := PlaneMesh.new()
	gplane.size = Vector2(260, 140)
	var gmat := StandardMaterial3D.new()
	gmat.albedo_color = Tokens.GRASS
	gmat.roughness = 1.0
	gplane.material = gmat
	ground.mesh = gplane
	ground.position = Vector3(90, 0, 0)
	_world.add_child(ground)

	# Runway strip + centerline dashes (presentation only).
	var strip_mat := StandardMaterial3D.new()
	strip_mat.albedo_color = Color(Tokens.PAPER_BACK, 1.0)
	strip_mat.roughness = 0.95
	var strip := MeshInstance3D.new()
	var sbox := BoxMesh.new()
	sbox.size = Vector3(130, 0.03, 3.2)
	sbox.material = strip_mat
	strip.mesh = sbox
	strip.position = Vector3(55, 0.02, 0)
	_world.add_child(strip)
	for i in 14:
		var dash := MeshInstance3D.new()
		var db := BoxMesh.new()
		db.size = Vector3(2.4, 0.05, 0.22)
		db.material = _mat(Tokens.PAPER_LIGHT, 1.0)
		dash.mesh = db
		dash.position = Vector3(-4.0 + i * 9.0, 0.045, 0)
		_world.add_child(dash)

	# 10 m distance ticks + the Mach 5 milestone line (red annotation).
	for d in [10.0, 20.0, 30.0, 40.0, 50.0, 60.0, 70.0, 80.0]:
		var tick := MeshInstance3D.new()
		var tb := BoxMesh.new()
		tb.size = Vector3(0.22, 0.06, 5.0)
		tb.material = _mat(Tokens.INK, 1.0)
		tick.mesh = tb
		tick.position = Vector3(d, 0.04, 0)
		_world.add_child(tick)
	var rec := MeshInstance3D.new()
	var rb := BoxMesh.new()
	rb.size = Vector3(0.32, 0.07, 12.0)
	rb.material = _mat(Tokens.MARK_RED, 0.9)
	rec.mesh = rb
	rec.position = Vector3(88.31, 0.05, 0)
	_world.add_child(rec)

	# Windsock pole + red cone at the launch end.
	var pole := MeshInstance3D.new()
	var pb := BoxMesh.new()
	pb.size = Vector3(0.08, 3.2, 0.08)
	pb.material = _mat(Tokens.PENCIL, 0.9)
	pole.mesh = pb
	pole.position = Vector3(-1.2, 1.6, -2.4)
	_world.add_child(pole)
	var sock := MeshInstance3D.new()
	var cone := CylinderMesh.new()
	cone.top_radius = 0.07
	cone.bottom_radius = 0.28
	cone.height = 1.4
	cone.material = _mat(Tokens.MARK_RED, 0.9)
	sock.mesh = cone
	sock.position = Vector3(-0.6, 2.95, -2.4)
	sock.rotation_degrees = Vector3(0, 0, 90)
	_world.add_child(sock)

	# Plane node (real mesh inserted by apply_mesh).
	_plane = MeshInstance3D.new()
	_plane.name = "FoldedPlane"
	_world.add_child(_plane)

	# Trajectory trail (pale ink/sky line).
	_trail_mesh = ImmediateMesh.new()
	_trail = MeshInstance3D.new()
	_trail.name = "Trail"
	_trail.mesh = _trail_mesh
	var trail_mat := StandardMaterial3D.new()
	trail_mat.shading_mode = BaseMaterial3D.SHADING_MODE_UNSHADED
	trail_mat.albedo_color = Color(Tokens.INK, 0.55)
	trail_mat.transparency = BaseMaterial3D.TRANSPARENCY_ALPHA
	trail_mat.cull_mode = BaseMaterial3D.CULL_DISABLED
	_trail.material_override = trail_mat
	_world.add_child(_trail)

	# Launch-pad preview trajectory (real Go preview samples, non-committing).
	_preview_mesh = ImmediateMesh.new()
	_preview = MeshInstance3D.new()
	_preview.name = "PreviewPath"
	_preview.mesh = _preview_mesh
	var prev_mat := StandardMaterial3D.new()
	prev_mat.shading_mode = BaseMaterial3D.SHADING_MODE_UNSHADED
	prev_mat.albedo_color = Color(Tokens.GOLD, 0.9)
	prev_mat.cull_mode = BaseMaterial3D.CULL_DISABLED
	_preview.material_override = prev_mat
	_world.add_child(_preview)

	# Record/target marker near the current flight direction (hidden until flight).
	_marker = MeshInstance3D.new()
	var mb := BoxMesh.new()
	mb.size = Vector3(0.12, 2.2, 0.12)
	mb.material = _mat(Tokens.GOLD, 0.8)
	_marker.mesh = mb
	_marker.visible = false
	_world.add_child(_marker)

	showcase()

func _mat(color: Color, roughness: float) -> StandardMaterial3D:
	var m := StandardMaterial3D.new()
	m.albedo_color = color
	m.roughness = roughness
	return m

# --- mesh (from Go folded geometry) ---------------------------------------

## apply_mesh builds an ArrayMesh from the bridge's exact binary64/int32
## buffers. Passing the same token reuses the existing mesh (no rebuild).
func apply_mesh(vertices: PackedFloat64Array, normals: PackedFloat64Array, indices: PackedInt32Array, token: String) -> Dictionary:
	if token != "" and token == _mesh_token and _plane.mesh != null:
		# 008-1 P1-1: the reuse path returns the same shape as the rebuild path
		# (ok + flat 6-element bbox) so callers can treat both identically.
		return {"ok": true, "reused": true, "token": _mesh_token, "vertices": _vertex_count, "triangles": _tri_count, "bbox": _bbox_array()}
	# U09: validate lengths, index bounds and finiteness BEFORE touching any
	# cached mesh state; malformed buffers return ok=false and keep the old mesh.
	if vertices.size() == 0 or vertices.size() % 3 != 0 or indices.size() == 0 or indices.size() % 3 != 0:
		return {"ok": false, "error": "empty or misaligned mesh buffers"}
	if normals.size() != vertices.size():
		return {"ok": false, "error": "normals length must equal vertices length"}
	var vertex_count := vertices.size() / 3
	var tri_count := indices.size() / 3
	for i in vertices.size():
		if not _fits_float32(vertices[i]):
			return {"ok": false, "error": "mesh vertices contain non-finite or float32-overflow values"}
	for i in normals.size():
		if not _fits_float32(normals[i]):
			return {"ok": false, "error": "mesh normals contain non-finite or float32-overflow values"}
	for idx in indices:
		if idx < 0 or idx >= vertex_count:
			return {"ok": false, "error": "mesh index out of range: %d" % idx}
	_vertex_count = vertex_count
	_tri_count = tri_count
	var arr := []
	arr.resize(Mesh.ARRAY_MAX)
	var min_p := Vector3(INF, INF, INF)
	var max_p := Vector3(-INF, -INF, -INF)
	var raw := PackedVector3Array()
	raw.resize(_vertex_count)
	for i in _vertex_count:
		var p := Vector3(vertices[i * 3], vertices[i * 3 + 1], vertices[i * 3 + 2])
		raw[i] = p
		min_p = min_p.min(p)
		max_p = max_p.max(p)
	_mesh_center = (min_p + max_p) * 0.5
	_bbox = AABB(min_p, max_p - min_p)
	# Re-centre vertices on the geometry centre so plane.position equals the
	# kernel sample position exactly (display-only shift; normals unchanged).
	var v := PackedVector3Array()
	v.resize(_vertex_count)
	for i in _vertex_count:
		v[i] = raw[i] - _mesh_center
	var n := PackedVector3Array()
	n.resize(_vertex_count)
	for i in _vertex_count:
		n[i] = Vector3(normals[i * 3], normals[i * 3 + 1], normals[i * 3 + 2])
	arr[Mesh.ARRAY_VERTEX] = v
	arr[Mesh.ARRAY_NORMAL] = n
	arr[Mesh.ARRAY_INDEX] = indices
	var mesh := ArrayMesh.new()
	mesh.add_surface_from_arrays(Mesh.PRIMITIVE_TRIANGLES, arr)
	var mat := StandardMaterial3D.new()
	mat.albedo_color = Tokens.PAPER_LIGHT
	mat.roughness = 0.85
	mat.metallic = 0.0
	# Paper is a two-sided sheet: keep both sides visible; normals stay the
	# kernel's true Newell normals so lighting remains physically oriented.
	mat.cull_mode = BaseMaterial3D.CULL_DISABLED
	mat.rim_enabled = false
	mesh.surface_set_material(0, mat)
	_plane.mesh = mesh
	_mesh_token = token
	_apply_plane_transform(Vector3.ZERO, 0.0, 0.0, 0.0, true)
	return {"ok": true, "reused": false, "token": _mesh_token, "vertices": _vertex_count, "triangles": _tri_count, "bbox": _bbox_array()}

func clear_mesh() -> void:
	_plane.mesh = null
	_mesh_token = ""
	_vertex_count = 0
	_tri_count = 0
	# 008-1 P1-3: never report a stale bounding box after the mesh is gone.
	_bbox = AABB()
	_mesh_center = Vector3.ZERO

func _bbox_array() -> Array:
	if _vertex_count == 0:
		return []
	return [_bbox.position.x, _bbox.position.y, _bbox.position.z, _bbox.end.x, _bbox.end.y, _bbox.end.z]

func _fits_float32(v: float) -> bool:
	return not is_nan(v) and not is_inf(v) and absf(v) <= FLOAT32_MAX

func mesh_token() -> String:
	return _mesh_token

func mesh_summary() -> Dictionary:
	return {"token": _mesh_token, "vertices": _vertex_count, "triangles": _tri_count, "bbox": _bbox_array()}

# --- flight samples (authoritative Go trajectory) --------------------------

func set_flight(samples: PackedFloat64Array, row_width: int, revision: String, duration: float) -> Dictionary:
	# U08: reading always uses ROW_WIDTH=14; reject a mismatched row width or a
	# partial trailing row without polluting the previously valid flight.
	if row_width != ROW_WIDTH:
		return {"ok": false, "error": "row_width mismatch: %d != %d" % [row_width, ROW_WIDTH]}
	if samples.size() % ROW_WIDTH != 0:
		return {"ok": false, "error": "samples length not a multiple of row width"}
	# 008-1 P1-5: reject non-finite duration/samples BEFORE touching cached
	# flight state, so a malformed payload never poisons the previous flight.
	if not _fits_float32(duration):
		return {"ok": false, "error": "duration must be finite"}
	for i in samples.size():
		if not _fits_float32(samples[i]):
			return {"ok": false, "error": "samples contain non-finite or float32-overflow values"}
	_rows = samples
	_sample_count = samples.size() / ROW_WIDTH
	_flight_revision = revision
	_duration = maxf(0.0, duration)
	_trail_idx = -1
	# 008-1 P1-2: a new flight never shows the previous trajectory trail.
	if _trail_mesh != null:
		_trail_mesh.clear_surfaces()
	# U10: entering flight mode drops any in-progress showcase drag.
	cancel_drag()
	_camera_mode = "flight"
	if _sample_count > 0:
		_marker.visible = true
		set_time(0.0)
	else:
		_marker.visible = false
		_pose = {}
	return {"ok": true, "rowWidth": ROW_WIDTH, "sampleCount": _sample_count, "revision": _flight_revision}

func clear_flight() -> void:
	_rows = PackedFloat64Array()
	_sample_count = 0
	_flight_revision = ""
	_duration = 0.0
	_pose = {}
	_trail_idx = -1
	_trail_mesh.clear_surfaces()
	_marker.visible = false
	showcase()

func flight_revision() -> String:
	return _flight_revision

func sample_count() -> int:
	return _sample_count

func duration() -> float:
	return _duration

## pose_at linearly interpolates the authoritative samples at time t. The
## returned pose is presentation data; kernel samples remain untouched.
func pose_at(t: float) -> Dictionary:
	if _sample_count == 0 or is_nan(t) or is_inf(t):
		return {}
	var last_t := _row_time(_sample_count - 1)
	var end_t := _duration if (_duration > 0.0 and not is_nan(_duration) and not is_inf(_duration)) else last_t
	var clamped := clampf(t, 0.0, end_t)
	if _row_time(0) >= clamped:
		return _pose_from_row(0)
	if _row_time(_sample_count - 1) <= clamped:
		return _pose_from_row(_sample_count - 1)
	var lo := 0
	var hi := _sample_count - 1
	while hi - lo > 1:
		var mid := (lo + hi) / 2
		if _row_time(mid) <= clamped:
			lo = mid
		else:
			hi = mid
	var t0 := _row_time(lo)
	var t1 := _row_time(hi)
	var alpha := 0.0 if t1 == t0 else (clamped - t0) / (t1 - t0)
	var a := _pose_from_row(lo)
	var b := _pose_from_row(hi)
	var pa: Vector3 = a["pos"]
	var pb: Vector3 = b["pos"]
	var va: Vector3 = a["vel"]
	var vb: Vector3 = b["vel"]
	var pos := pa.lerp(pb, alpha)
	var vel := va.lerp(vb, alpha)
	return {
		"time": clamped,
		"pos": pos,
		# 008-2 #5: Euler angles interpolate along the shortest arc so a pose
		# crossing ±π does not spin through 0.
		"pitch": _lerp_angle(float(a["pitch"]), float(b["pitch"]), alpha),
		"psi": _lerp_angle(float(a["psi"]), float(b["psi"]), alpha),
		"phi": _lerp_angle(float(a["phi"]), float(b["phi"]), alpha),
		"vel": vel,
		"speed": vel.length(),
		"row": lo,
		"alpha": alpha,
	}

func _lerp_angle(a: float, b: float, alpha: float) -> float:
	return wrapf(a + wrapf(b - a, -PI, PI) * alpha, -PI, PI)

func _row_time(i: int) -> float:
	return _rows[i * ROW_WIDTH]

func _pose_from_row(i: int) -> Dictionary:
	var base := i * ROW_WIDTH
	var pos := Vector3(_rows[base + 1], _rows[base + 2], _rows[base + 3])
	var vel := Vector3(_rows[base + 7], _rows[base + 8], _rows[base + 9])
	return {
		"time": _rows[base],
		"pos": pos,
		"pitch": _rows[base + 4],
		"psi": _rows[base + 5],
		"phi": _rows[base + 6],
		"vel": vel,
		"speed": vel.length(),
		"row": i,
		"alpha": 0.0,
	}

func set_time(t: float) -> Dictionary:
	var pose := pose_at(t)
	_pose = pose
	if pose.is_empty():
		return pose
	var pos: Vector3 = pose["pos"]
	_apply_plane_transform(pos, float(pose["pitch"]), float(pose["psi"]), float(pose["phi"]), false)
	_update_trail(clampf(float(pose["time"]), 0.0, _duration))
	# 008-2 #3: only flight mode moves the camera; calling _update_camera in
	# showcase mode re-entered showcase() and reset plane/trail behind the pose.
	if _camera_mode == "flight":
		_update_camera(pos)
	_marker.position = Vector3(pos.x, 1.1, pos.z)
	return pose

func current_pose() -> Dictionary:
	return _pose

func _apply_plane_transform(pos: Vector3, pitch: float, psi: float, phi: float, showcase_origin: bool) -> void:
	var target := pos
	if showcase_origin:
		target = Vector3(0, 1.35, 0)
	_plane.position = target
	# U07: set the basis FIRST and apply the 4× display scale to it. Assigning
	# _plane.scale before _plane.basis let the basis assignment reset scale to 1.
	_plane.basis = Basis.from_euler(Vector3(phi, -psi, pitch)).scaled(Vector3.ONE * VISUAL_SCALE)

func _update_trail(t: float) -> void:
	if _trail_mesh == null or _sample_count == 0:
		return
	var count := 0
	while count < _sample_count and _row_time(count) <= t + 1e-12:
		count += 1
	if count == _trail_idx:
		return
	_trail_idx = count
	_trail_mesh.clear_surfaces()
	# 008-2 #4: a LINE_STRIP needs at least two vertices; 0 or 1 samples draw
	# nothing and never index out of bounds.
	if count < 2:
		return
	_trail_mesh.surface_begin(Mesh.PRIMITIVE_LINE_STRIP)
	for i in count:
		_trail_mesh.surface_add_vertex(Vector3(_rows[i * ROW_WIDTH + 1], _rows[i * ROW_WIDTH + 2], _rows[i * ROW_WIDTH + 3]))
	_trail_mesh.surface_end()

func _update_camera(pos: Vector3) -> void:
	if _camera_mode == "flight":
		var target := pos + Vector3(0.35, 0.05, 0.0)
		var cam_pos := pos + Vector3(-1.65, 0.75, 2.35)
		_cam.position = cam_pos
		_cam.look_at(target, Vector3.UP)
	else:
		showcase()

func showcase() -> void:
	_camera_mode = "showcase"
	_trail_idx = -1
	_trail_mesh.clear_surfaces()
	_apply_plane_transform(Vector3.ZERO, 0.0, 0.0, 0.0, true)
	var base_yaw := 0.55 + _orbit_yaw
	var base_pitch := 0.34 + _orbit_pitch
	var dist := 3.4
	var target := Vector3(0.25, 1.25, 0)
	var offset := Vector3(-cos(base_pitch) * cos(base_yaw), sin(base_pitch), cos(base_pitch) * sin(base_yaw)) * dist
	_cam.position = target + offset
	_cam.look_at(target, Vector3.UP)

# Trackpad / mouse drag orbits the showcase camera (launch preview only).
func _gui_input(event: InputEvent) -> void:
	if _camera_mode != "showcase":
		# U10: never leave a stale drag held across a mode switch.
		_dragging = false
		return
	if event is InputEventMouseButton:
		var mb := event as InputEventMouseButton
		if mb.button_index == MOUSE_BUTTON_LEFT:
			_dragging = mb.pressed
			_last_mouse = mb.position
	elif event is InputEventMouseMotion and _dragging:
		var mm := event as InputEventMouseMotion
		var d := mm.position - _last_mouse
		_last_mouse = mm.position
		_orbit_yaw = clampf(_orbit_yaw + d.x * 0.006, -1.8, 1.8)
		_orbit_pitch = clampf(_orbit_pitch + d.y * 0.004, -0.15, 0.9)
		showcase()

func cancel_drag() -> void:
	_dragging = false

# --- launch preview (non-committing Go samples) ---------------------------
func set_preview_path(points: Array) -> void:
	# U10 contract: preview_point_count() is the number of valid finite numeric
	# points; fewer than 2 valid points builds no surface. (008-2 #1: the earlier
	# comment claimed a 1-point input reported 0, which the count never did.)
	var valid: Array[Vector3] = []
	for p in points:
		if typeof(p) != TYPE_ARRAY or p.size() < 3:
			continue
		if not _is_finite_number(p[0]) or not _is_finite_number(p[1]) or not _is_finite_number(p[2]):
			continue
		valid.append(Vector3(float(p[0]), float(p[1]), float(p[2])))
	_preview_count = valid.size()
	_preview_mesh.clear_surfaces()
	if valid.size() < 2:
		return
	_preview_mesh.surface_begin(Mesh.PRIMITIVE_LINE_STRIP)
	for v in valid:
		_preview_mesh.surface_add_vertex(v)
	_preview_mesh.surface_end()

func clear_preview() -> void:
	_preview_count = 0
	if _preview_mesh != null:
		_preview_mesh.clear_surfaces()

func preview_point_count() -> int:
	return _preview_count

# --- test/introspection helpers -------------------------------------------
func plane_world_position() -> Vector3:
	return _plane.position if _plane != null else Vector3.ZERO

func _is_finite_number(v) -> bool:
	if typeof(v) != TYPE_FLOAT and typeof(v) != TYPE_INT:
		return false
	var f := float(v)
	return not is_nan(f) and not is_inf(f)

## plane_forward / plane_up return unit direction vectors in world space
## (008-2 #2). The 4× display scale lives on the basis axes, not on direction.
func plane_forward() -> Vector3:
	if _plane == null:
		return Vector3.RIGHT
	var v := _plane.basis.x
	return v.normalized() if v.length() > 0.0 else Vector3.RIGHT

func plane_up() -> Vector3:
	if _plane == null:
		return Vector3.UP
	var v := _plane.basis.y
	return v.normalized() if v.length() > 0.0 else Vector3.UP

func camera_position() -> Vector3:
	return _cam.position if _cam != null else Vector3.ZERO
