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
