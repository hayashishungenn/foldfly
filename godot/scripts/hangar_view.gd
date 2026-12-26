extends SubViewportContainer
## Catalogue illustration. Actual flights always use the folded kernel mesh.
const Valley = preload("res://scripts/valley.gd")
var plane := MeshInstance3D.new()
var world := Node3D.new()
var lake := MeshInstance3D.new()
var haze := TextureRect.new()
var camera := Camera3D.new()
var elapsed := 0.0
var reduced := false
var _viewport := SubViewport.new()

func _ready() -> void:
	stretch = true
	mouse_filter = MOUSE_FILTER_IGNORE
	_viewport.own_world_3d = true
	_viewport.msaa_3d = Viewport.MSAA_4X
	add_child(_viewport)
	_viewport.add_child(world)
	Valley.install(world)
	world.add_child(camera)
	camera.fov = 39
	camera.position = Vector3(-5, 13, 0)
	camera.look_at(Vector3(0, 13.24, 0))
	world.add_child(plane)
	plane.mesh = _glider()
	var water := PlaneMesh.new()
	water.size = Vector2(530, 180)
	lake.material_override = Valley.surface(true)
	lake.mesh = water
	lake.position.y = -0.7
	world.add_child(lake)
	haze.mouse_filter = MOUSE_FILTER_IGNORE
	var wash := GradientTexture2D.new()
	wash.gradient = Gradient.new()
	wash.gradient.offsets = PackedFloat32Array([0.0, 0.21, 0.53])
	wash.gradient.colors = PackedColorArray([Color("e8f7ffed"), Color("e8f7ffbe"), Color("e8f7ff00")])
	haze.texture = wash
	add_child(haze)
	haze.set_anchors_and_offsets_preset(PRESET_FULL_RECT)
	visibility_changed.connect(sync_motion)
	resized.connect(sync_motion)
	sync_motion()

func set_night(enabled: bool) -> void:
	Valley.set_night(world, enabled)
	haze.modulate = Color("#18315B") if enabled else Color.WHITE
	if reduced:
		_viewport.render_target_update_mode = SubViewport.UPDATE_ONCE

func sync_motion() -> void:
	set_process(is_visible_in_tree() and not reduced)
	_viewport.render_target_update_mode = SubViewport.UPDATE_WHEN_VISIBLE if not reduced else SubViewport.UPDATE_ONCE
	_pose()

func _process(delta: float) -> void:
	elapsed += delta
	lake.material_override.set_shader_parameter("wind_time", elapsed)
	_pose()

func _pose() -> void:
	var intro := 0.0 if reduced else pow(maxf(0, 1 - elapsed / 0.84), 3)
	var aspect := size.x / maxf(size.y,1)
	var span := clampf(aspect * 0.39, 0.8, 1.36)
	plane.scale = Vector3.ONE * span
	plane.position = Vector3(0,13.47 + 0.07 * sin(elapsed * 1.5) - intro, 0.61 * aspect - intro * 2)
	plane.rotation = Vector3(0.22 + 0.055 * sin(elapsed * 1.3) + intro * 0.55, -1.08, 0.26)

func _glider() -> ArrayMesh:
	var mesh := SurfaceTool.new()
	mesh.begin(Mesh.PRIMITIVE_TRIANGLES)
	var nose := Vector3(1.54,0,0)
	var keel := Vector3(-0.97,-0.45,0)
	for side in [-1,1]:
		var tip := Vector3(-1.35,0.06,side * 1.10)
		var root := Vector3(-0.97,0.0,side * 0.105)
		var hinge := Vector3(-0.97,-0.04,0)
		_face(mesh,nose,hinge,root,Color("#6487AF"))
		_face(mesh,nose,root,keel,Color("#91B6DA") if side == 1 else Color("#527699"))
		var stripe_a := tip.lerp(nose,0.12)
		var stripe_b := root.lerp(nose,0.12)
		var edge_a := tip.lerp(nose,0.165)
		var edge_b := root.lerp(nose,0.165)
		var wing := Color.WHITE if side < 0 else Color("#D5EBFF")
		_face(mesh,nose,edge_a,edge_b,wing)
		_face(mesh,edge_a,edge_b,stripe_b,Color("#FF673D"))
		_face(mesh,edge_a,stripe_a,stripe_b,Color("#FF673D"))
		_face(mesh,stripe_a,stripe_b,root,wing)
		_face(mesh,stripe_a,root,tip,wing)
	var mat := StandardMaterial3D.new()
	mat.shading_mode = BaseMaterial3D.SHADING_MODE_UNSHADED
	mat.cull_mode = BaseMaterial3D.CULL_DISABLED
	mat.vertex_color_use_as_albedo = true
	mat.vertex_color_is_srgb = true
	mesh.set_material(mat)
	return mesh.commit()

func _face(mesh: SurfaceTool,a: Vector3,b: Vector3,c: Vector3,tint: Color) -> void:
	mesh.set_color(tint)
	for p in [a,b,c]:
		mesh.add_vertex(p)
