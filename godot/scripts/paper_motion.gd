extends Control
## A single, input-transparent layer shared by all eight panels.
const T = preload("res://scripts/theme_tokens.gd")
var sheet := ColorRect.new()
var turn: Tween
var burst: Tween
var cards: Tween
var stacked: Array[Control] = []
var origin: Vector2
var age := 1.0
var reduced := false

func _ready() -> void:
	name = "PaperMotion"
	mouse_filter = MOUSE_FILTER_IGNORE
	set_anchors_and_offsets_preset(PRESET_FULL_RECT)
	add_child(sheet)
	sheet.mouse_filter = MOUSE_FILTER_IGNORE
	sheet.material = ShaderMaterial.new()
	sheet.material.shader = preload("res://scripts/paper_transition.gdshader")
	sheet.hide()

func _reset_cards() -> void:
	if cards:
		cards.kill()
	for item in stacked:
		if is_instance_valid(item):
			item.scale = Vector2.ONE
			item.modulate.a = 1
			item.rotation = 0
	stacked.clear()

func _end_turn() -> void:
	sheet.hide()
	sheet.material.set_shader_parameter("previous", null)

func stop() -> void:
	if turn:
		turn.kill()
	if burst:
		burst.kill()
	_reset_cards()
	_end_turn()
	age = 1
	queue_redraw()

func unfold(panel: Control, backwards: bool, old_page: Texture2D = null) -> void:
	if reduced or DisplayServer.get_name() == "headless":
		return
	if turn:
		turn.kill()
	sheet.set_anchors_and_offsets_preset(PRESET_FULL_RECT)
	if not old_page:
		sheet.offset_top = panel.global_position.y
	sheet.material.set_shader_parameter("previous", old_page)
	sheet.material.set_shader_parameter("mirror", old_page != null)
	sheet.material.set_shader_parameter("reverse", backwards)
	sheet.material.set_shader_parameter("progress", 0.0)
	sheet.show()
	turn = create_tween()
	turn.set_trans(Tween.TRANS_CUBIC if not old_page else Tween.TRANS_SINE)
	turn.set_ease(Tween.EASE_OUT if not old_page else Tween.EASE_IN_OUT)
	turn.tween_property(sheet.material, "shader_parameter/progress", 1.0, 0.24 if not old_page else 0.44)
	turn.tween_callback(_end_turn)

func fan(group: Control) -> void:
	_reset_cards()
	if reduced:
		return
	cards = create_tween().set_parallel()
	for item in group.get_children():
		if not item is Control or item.is_queued_for_deletion() or not item.visible:
			continue
		var i := stacked.size()
		if i == 7:
			break
		stacked.append(item)
		item.pivot_offset = Vector2(12, 10)
		item.scale = Vector2(0.95, 0.93)
		item.rotation = -0.017
		item.modulate.a = 0.35
		var delay := i * 0.034
		cards.tween_property(item, "modulate:a", 1.0, 0.16).set_delay(delay)
		cards.tween_property(item, "scale", Vector2.ONE, 0.31).set_delay(delay).set_trans(Tween.TRANS_BACK).set_ease(Tween.EASE_OUT)
		cards.tween_property(item, "rotation", 0.0, 0.25).set_delay(delay).set_trans(Tween.TRANS_QUAD)
	if stacked.is_empty():
		cards.kill()

func scatter(point: Vector2) -> void:
	if reduced:
		return
	if burst:
		burst.kill()
	origin = point
	burst = create_tween()
	burst.tween_method(_advance, 0.0, 1.0, 0.63)

func _advance(value: float) -> void:
	age = value
	queue_redraw()

func _draw() -> void:
	if age >= 1:
		return
	# Deterministic paper flecks never consume the simulation's random stream.
	for i in 22:
		var a := i * 2.4
		var reach := 36 + i * 3
		var p := origin + Vector2(cos(a), sin(a) * 0.64) * reach * (1 - pow(1 - age, 3))
		p.y += 48 * age * age - 22 * age
		var tint: Color = [T.GOLD, T.MARK_RED, T.SKY][i % 3]
		draw_set_transform(p, a + age * 5)
		draw_rect(Rect2(-3, -1.4, 6, 2.8), Color(tint, 1 - smoothstep(0.2, 1, age)))
