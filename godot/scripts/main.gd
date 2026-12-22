extends Node3D
## FoldFly desktop entry scene (W1 skeleton; W2 builds the flight field).
## The Go kernel reaches this scene through the GDExtension bridge
## (extensions/foldfly.gdextension, built from cmd/foldflygodot).
## Until the bridge library is present the scene runs stand-alone so the
## project always opens headlessly; physics stays in Go either way.

var _bridge_ready := false

func _ready() -> void:
	_build_field()
	_bridge_ready = ClassDB.class_exists("FoldFlyBridge")
	print("FoldFly desktop boot, bridge=", _bridge_ready)
	if not _bridge_ready:
		# GDExtension classes register after scene _ready on some builds;
		# re-check a few frames later before giving up to degrade mode.
		for i in 30:
			await get_tree().process_frame
			if ClassDB.class_exists("FoldFlyBridge"):
				_bridge_ready = true
				print("FoldFly bridge registered late, frame=", i)
				break
		print("FoldFly bridge final=", _bridge_ready)
	if _bridge_ready:
		var bridge = ClassDB.instantiate("FoldFlyBridge")
		var ping: String = bridge.ping()
		bridge.set_launch(20.0, 12.0, 1.5, -0.5, 0.1, 0.2, 0.3, 0.4, "legacy-empirical-v7", "digest0")
		var packed: PackedFloat64Array = bridge.get_launch()
		print("FoldFly bridge ping=", ping, " launch=", packed)
		bridge.free()

func _build_field() -> void:
	var sun := DirectionalLight3D.new()
	sun.rotation_degrees = Vector3(-50, -30, 0)
	sun.light_energy = 1.2
	sun.shadow_enabled = true
	add_child(sun)

	var cam := Camera3D.new()
	cam.look_at_from_position(Vector3(0, 6, 14), Vector3.ZERO, Vector3.UP)
	cam.fov = 55.0
	cam.current = true
	add_child(cam)

	var ground := MeshInstance3D.new()
	var plane := PlaneMesh.new()
	plane.size = Vector2(200, 200)
	var mat := StandardMaterial3D.new()
	mat.albedo_color = Color(0.35, 0.55, 0.30)
	plane.material = mat
	ground.mesh = plane
	add_child(ground)

	var we := WorldEnvironment.new()
	var env := Environment.new()
	env.background_mode = Environment.BG_SKY
	var sky := Sky.new()
	var pm := ProceduralSkyMaterial.new()
	sky.sky_material = pm
	env.sky = sky
	we.environment = env
	add_child(we)
