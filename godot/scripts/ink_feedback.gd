extends ColorRect
## One short pass on hover or keyboard focus. No idle shader work.
const T = preload("res://scripts/theme_tokens.gd")
var sweep: Tween
var bounce: Tween
var button: Button
var reduced := false

func _ready() -> void:
	button = get_parent()
	mouse_filter = MOUSE_FILTER_IGNORE
	set_anchors_and_offsets_preset(PRESET_FULL_RECT)
	hide()
	button.mouse_entered.connect(shine)
	button.focus_entered.connect(shine)
	button.pressed.connect(press)
	button.visibility_changed.connect(reset)

func reset() -> void:
	if sweep:
		sweep.kill()
	if bounce:
		bounce.kill()
	button.scale = Vector2.ONE
	hide()

func shine() -> void:
	if reduced or button.disabled or not button.is_visible_in_tree():
		return
	if not material:
		material = ShaderMaterial.new()
		material.shader = preload("res://scripts/edge_light.gdshader")
		material.set_shader_parameter("accent", T.GOLD)
	material.set_shader_parameter("dimensions", button.size)
	material.set_shader_parameter("radius", 16.0 if button.theme_type_variation == &"ChipButton" else 7.0)
	material.set_shader_parameter("progress", 0.0)
	show()
	if sweep:
		sweep.kill()
	sweep = create_tween()
	sweep.tween_property(material, "shader_parameter/progress", 1.0, 0.52)
	sweep.tween_callback(hide)

func press() -> void:
	if reduced or button.disabled or not button.is_visible_in_tree():
		return
	if bounce:
		bounce.kill()
	button.pivot_offset = button.size * 0.5
	bounce = create_tween()
	bounce.tween_property(button, "scale", Vector2(0.987, 0.94), 0.066).set_trans(Tween.TRANS_QUAD)
	bounce.tween_property(button, "scale", Vector2.ONE, 0.24).set_trans(Tween.TRANS_BACK).set_ease(Tween.EASE_OUT)
