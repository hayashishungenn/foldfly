extends RefCounted
## Distant scenery is one shared, deterministic mesh, independent of physics.
static var _terrain: ArrayMesh
static var _field: ImageTexture
var _noise := FastNoiseLite.new()

static func surface(water := false) -> ShaderMaterial:
	var mat := ShaderMaterial.new()
	mat.shader = preload("res://scripts/landscape.gdshader")
	mat.set_shader_parameter("field", _field)
	mat.set_shader_parameter("water", water)
	return mat

static func set_night(world: Node3D, enabled: bool) -> void:
	world.get_node("Air").environment.sky.sky_material.set_shader_parameter("night", enabled)
	for child in world.get_children():
		if child is MeshInstance3D and child.material_override is ShaderMaterial:
			child.material_override.set_shader_parameter("night", enabled)

var _surface := SurfaceTool.new()
var _rng := RandomNumberGenerator.new()

static func install(world: Node3D, airfield := false) -> void:
	if not _terrain:
		_terrain = new()._build()
	var landscape := MeshInstance3D.new()
	landscape.mesh = _terrain
	landscape.material_override = surface()
	if airfield:
		landscape.scale.y = 0.76
	world.add_child(landscape)
	var env := Environment.new()
	env.background_mode = Environment.BG_SKY
	var sky := Sky.new()
	var paint := ShaderMaterial.new()
	paint.shader = preload("res://scripts/alpine_sky.gdshader")
	paint.set_shader_parameter("field", _field)
	sky.radiance_size = Sky.RADIANCE_SIZE_32
	sky.sky_material = paint
	env.sky = sky
	env.ambient_light_source = Environment.AMBIENT_SOURCE_COLOR
	env.ambient_light_color = Color("#C6DEFF")
	env.ambient_light_energy = 0.63
	var atmosphere := WorldEnvironment.new()
	atmosphere.name = "Air"
	atmosphere.environment = env
	world.add_child(atmosphere)

func _tri(a: Vector3, b: Vector3, c: Vector3, tint: Color) -> void:
	_surface.set_color(tint)
	for v in [a,b,c]:
		_surface.add_vertex(v)

func _pine(base: Vector3, height: float, tint: Color) -> void:
	# Layered, irregular crowns, with smaller, lighter new growth on top.
	for j in 4:
		var center := base + Vector3.UP * (0.12 + j * 0.195) * height
		var tip := center + Vector3.UP * height * (0.47 - j * 0.04)
		var radius := height * (0.245 - j * 0.039)
		for k in 10:
			var a := _branch(center, k, j, radius)
			var b := _branch(center, k + 1, j, radius)
			_tri(a, b, tip, tint.lightened(0.052 * j + 0.055 * maxf(0, sin(k))))

func _branch(center: Vector3, k: int, layer: int, radius: float) -> Vector3:
	var angle := k * TAU / 10 + layer * 0.52
	var dir := Vector3.RIGHT.rotated(Vector3.UP, angle)
	return center + (dir if k % 2 else dir * 0.64 + Vector3.UP * 0.22) * radius

# A broad pass opens the horizon along the flight direction.
func _point(i: int, j: int, flank: int) -> Vector3:
	var x := i * 2.5
	var row := absi(j)
	var width := 13.0 * (1.0 - smoothstep(110, 166, x))
	var z := (width + row * (1.9 + 0.025 * row)) * flank
	z += sin(x*0.095)*3.5 + cos(x*0.18+flank)*1.33 * (1.0 - smoothstep(100, 135, x))
	var hills := _noise.get_noise_2d(x, z)
	var pass_height := smoothstep(170, 242, x) * 21.0
	var height := -1.8 + (row * 0.33 + row * row * 0.006 + pass_height) * (0.97 + hills)
	return Vector3(x, height, z)

func _color(h: float) -> Color:
	var shade := Color("#B5DA73").lerp(Color("#23765B"),smoothstep(-1, 7, h))
	return shade.lerp(Color("#3D6594"),smoothstep(6, 25, h))

func _build() -> ArrayMesh:
	_rng.seed = 732
	_noise.seed = 235
	_noise.frequency = 0.016
	_noise.fractal_octaves = 5
	var image := _noise.get_seamless_image(512,512)
	image.generate_mipmaps()
	_field = ImageTexture.create_from_image(image)
	_surface.begin(Mesh.PRIMITIVE_TRIANGLES)
	for side in [-1,1]:
		for row in 54:
			var j: int = row * side
			for i in range(-46,104):
				var a := _point(i,j, side)
				var b := _point(i+1,j, side)
				var c := _point(i,j+side,side)
				var e := _point(i+1,j+side,side)
				_tri(a,b,c,_color((a.y+b.y+c.y)/3))
				_tri(c,b,e,_color((c.y+b.y+e.y)/3))
				if row < 17 and a.y > 0.0 and _rng.randf() < 0.52:
					var tree := a.lerp(b, _rng.randf()).lerp(c, _rng.randf() * 0.4)
					_pine(tree - Vector3.UP * 0.23, _rng.randf_range(0.9,2.65), Color("#16564C").lightened(_rng.randf_range(0.0,0.14)))
	return _surface.commit()
