extends ColorRect
const T = preload("res://scripts/theme_tokens.gd")
var label: Label
var transition: Tween
var width_px := 48.0
var caption := ""

func _init() -> void:
	name = "StageIsland"
	mouse_filter = MOUSE_FILTER_IGNORE
	custom_minimum_size = Vector2(200, 44)
	material = ShaderMaterial.new()
	material.shader = preload("res://scripts/ink_island.gdshader")
	material.set_shader_parameter("ink", T.INK)
	material.set_shader_parameter("accent", T.MARK_RED)
	resized.connect(func(): material.set_shader_parameter("dimensions", size))
	label = T.label("", 15, T.PAPER)
	label.name = "ScreenTag"
	label.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
	label.vertical_alignment = VERTICAL_ALIGNMENT_CENTER
	label.set_anchors_and_offsets_preset(PRESET_FULL_RECT)
	add_child(label)

func show_stage(text: String, instant: bool) -> void:
	if caption == text and not instant:
		return
	caption = text
	if transition:
		transition.kill()
	var target := clampf(T.ui_font().get_string_size(text, HORIZONTAL_ALIGNMENT_LEFT, -1, 15).x + 46, 84, 146)
	if instant:
		_shape(1, target, target)
		return
	transition = create_tween()
	transition.tween_method(_shape.bind(width_px, target), 0.0, 1.0, 0.38)

func _shape(t: float, start: float, target: float) -> void:
	var pulse := sin(PI * t)
	width_px = lerpf(start, target, smoothstep(0, 0.8, t)) + 12 * pulse
	material.set_shader_parameter("width_px", width_px)
	material.set_shader_parameter("pulse", pulse)
	if t >= 0.27:
		label.text = caption
	label.modulate.a = clampf(absf(t - 0.27) * 3.8, 0, 1)
