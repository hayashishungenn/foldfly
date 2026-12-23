extends Node3D
## FoldFly desktop entry scene.
## W1: bridge probe. W2: procedural flight fields — an outdoor range
## (grass, runway strip, target line, lake, windsock) and an indoor
## endurance hall (explicit environment preset in the kernel, mirrored
## here visually). Physics stays in Go; this scene only presents.
## Set FOLDFLY_BRIDGE_PROBE=1 to run the W1 engine round-trip check.

var _bridge_ready := false
var _field := "outdoor"

func _ready() -> void:
	_build_outdoor()
	_bridge_ready = ClassDB.class_exists("FoldFlyBridge")
	if not _bridge_ready:
		for i in 30:
			await get_tree().process_frame
			if ClassDB.class_exists("FoldFlyBridge"):
				_bridge_ready = true
				break
	print("FoldFly desktop boot, bridge=", _bridge_ready, " field=", _field)
	if _bridge_ready and OS.get_environment("FOLDFLY_BRIDGE_PROBE") == "1":
		_probe_bridge()

func _probe_bridge() -> void:
	var bridge = ClassDB.instantiate("FoldFlyBridge")
	var ping: String = bridge.ping()
	bridge.set_launch(20.0, 12.0, 1.5, -0.5, 0.1, 0.2, 0.3, 0.4, "legacy-empirical-v7", "digest0")
	var packed: PackedFloat64Array = bridge.get_launch()
	print("FoldFly bridge ping=", ping, " launch=", packed)
	bridge.set_mesh_summary("s3|lay1|face2|v7", 2, 7)
	bridge.set_sample_count(239)
	print("FoldFly bridge mesh=", bridge.get_mesh_summary(), " samples=", bridge.get_sample_count())
	var exact = JSON.parse_string(bridge.get_launch_exact())
	if exact is Dictionary and exact.get("ok", false):
		print("FoldFly bridge launch_exact=", JSON.stringify(exact["launch"]))
	# Schema 2 contract: real folded mesh + authoritative flight from the Go kernel.
	if bridge.has_method("bridge_info"):
		var info = JSON.parse_string(bridge.bridge_info())
		var mesh = JSON.parse_string(bridge.fold_mesh('{"planeId":"dart","paperId":"a4"}'))
		var fly = JSON.parse_string(bridge.fly('{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":15,"wind":0,"crosswind":0}'))
		if info is Dictionary and mesh is Dictionary and fly is Dictionary:
			print("FoldFly bridge contract schema=", info.get("contractSchema", 0), " version=", info.get("bridgeVersion", ""),
				" flight_model=", info.get("flightModelVersion", 0), " fold_engine=", info.get("foldEngineVersion", 0),
				" planes=", info.get("planeCount", 0))
			print("FoldFly kernel dart mesh rev=", mesh.get("rev", ""), " faces=", mesh.get("faces", 0),
				" verts=", mesh.get("vertices", 0), " tris=", mesh.get("triangles", 0),
				" bytes=", bridge.mesh_vertices().size(), "/", bridge.mesh_indices().size())
			print("FoldFly kernel dart fly ok=", fly.get("ok", false), " distance=", fly.get("distance", 0.0),
				" duration=", fly.get("duration", 0.0), " height=", fly.get("height", 0.0),
				" samples=", fly.get("sampleCount", 0), " digest=", str(fly.get("requestDigest", "")).substr(0, 16),
				" chunks=", bridge.samples_chunk(0, int(fly.get("sampleCount", 0))).size())
	bridge.free()

# --- shared presentation helpers (display only) -------------------------

func _mat(color: Color, roughness := 0.9) -> StandardMaterial3D:
	var m := StandardMaterial3D.new()
	m.albedo_color = color
	m.roughness = roughness
	return m

func _box(parent: Node, size: Vector3, pos: Vector3, color: Color) -> MeshInstance3D:
	var mi := MeshInstance3D.new()
	var bm := BoxMesh.new()
	bm.size = size
	bm.material = _mat(color)
	mi.mesh = bm
	mi.position = pos
	parent.add_child(mi)
	return mi

func _build_outdoor() -> void:
	var sun := DirectionalLight3D.new()
	sun.rotation_degrees = Vector3(-50, -30, 0)
	sun.light_energy = 1.2
	sun.shadow_enabled = true
	add_child(sun)

	var cam := Camera3D.new()
	cam.look_at_from_position(Vector3(-6, 5, 16), Vector3(14, 1.5, 0), Vector3.UP)
	cam.fov = 55.0
	cam.current = true
	add_child(cam)

	var field := Node3D.new()
	field.name = "OutdoorField"
	add_child(field)

	# Grass ground (200m range lane along +X matches LAUNCH +x convention).
	var ground := MeshInstance3D.new()
	var gplane := PlaneMesh.new()
	gplane.size = Vector2(240, 120)
	gplane.material = _mat(Color(0.35, 0.55, 0.30))
	ground.mesh = gplane
	ground.position = Vector3(100, 0, 0)
	field.add_child(ground)

	# Runway strip with centerline dashes.
	_box(field, Vector3(120, 0.03, 4), Vector3(50, 0.02, 0), Color(0.42, 0.42, 0.44))
	for i in range(0, 12):
		_box(field, Vector3(4, 0.05, 0.35), Vector3(-2.0 + i * 10.0, 0.04, 0), Color(0.95, 0.95, 0.92))

	# Target lines at 8..22 m kernel convention (annotation only).
	for d in [8.0, 14.0, 22.0]:
		_box(field, Vector3(0.3, 0.06, 6), Vector3(d, 0.03, 0), Color(0.85, 0.25, 0.18))

	# Lake to the side (+Z per kernel lateral convention).
	var lake := MeshInstance3D.new()
	var lplane := PlaneMesh.new()
	lplane.size = Vector2(120, 30)
	var lmat := _mat(Color(0.25, 0.45, 0.65), 0.15)
	lplane.material = lmat
	lake.mesh = lplane
	lake.position = Vector3(70, 0.01, 45)
	field.add_child(lake)

	# Windsock pole + cone at the launch end.
	_box(field, Vector3(0.15, 5, 0.15), Vector3(2, 2.5, -4), Color(0.8, 0.8, 0.8))
	var sock := MeshInstance3D.new()
	var cone := CylinderMesh.new()
	cone.top_radius = 0.08
	cone.bottom_radius = 0.35
	cone.height = 2.2
	cone.material = _mat(Color(0.95, 0.45, 0.15))
	sock.mesh = cone
	sock.position = Vector3(3.2, 4.8, -4)
	sock.rotation_degrees = Vector3(0, 0, 90)
	field.add_child(sock)

	# Simple distant blocks (skyline; replaced by CC0 assets in W2 asset pass).
	for i in 8:
		var h := 4.0 + float(i % 3) * 2.5
		_box(field, Vector3(6, h, 6), Vector3(30.0 + i * 16.0, h * 0.5, -38), Color(0.55, 0.58, 0.62))

	var we := WorldEnvironment.new()
	var env := Environment.new()
	env.background_mode = Environment.BG_SKY
	var sky := Sky.new()
	sky.sky_material = ProceduralSkyMaterial.new()
	env.sky = sky
	we.environment = env
	add_child(we)

func _build_indoor() -> Node3D:
	# Indoor endurance hall: floor, walls, ceiling, and a visible thermal
	# column marker. The rising-air profile itself lives in the kernel
	# environment preset; this is presentation only.
	var hall := Node3D.new()
	hall.name = "IndoorHall"
	add_child(hall)
	_box(hall, Vector3(80, 0.1, 40), Vector3(30, 0, 0), Color(0.62, 0.55, 0.42))
	_box(hall, Vector3(0.3, 10, 40), Vector3(-9, 5, 0), Color(0.75, 0.72, 0.68))
	_box(hall, Vector3(0.3, 10, 40), Vector3(69, 5, 0), Color(0.75, 0.72, 0.68))
	_box(hall, Vector3(80, 0.3, 40), Vector3(30, 10, 0), Color(0.85, 0.83, 0.80))
	for i in 4:
		_box(hall, Vector3(0.4, 10, 0.4), Vector3(6.0 + i * 18.0, 5, -19), Color(0.6, 0.6, 0.62))
		_box(hall, Vector3(0.4, 10, 0.4), Vector3(6.0 + i * 18.0, 5, 19), Color(0.6, 0.6, 0.62))
	# Thermal column marker (translucent cylinder, display only).
	var col := MeshInstance3D.new()
	var cm := CylinderMesh.new()
	cm.top_radius = 4.0
	cm.bottom_radius = 5.0
	cm.height = 10.0
	var cmat := StandardMaterial3D.new()
	cmat.albedo_color = Color(1.0, 0.8, 0.4, 0.25)
	cmat.transparency = BaseMaterial3D.TRANSPARENCY_ALPHA
	cm.material = cmat
	col.mesh = cm
	col.position = Vector3(35, 5, 0)
	hall.add_child(col)
	var lamp := OmniLight3D.new()
	lamp.position = Vector3(30, 9, 0)
	lamp.light_energy = 0.6
	hall.add_child(lamp)
	return hall
