extends Control
## Slingshot charge pad: pointer drag coordinates are forwarded to the Go
## internal/game/throwcontrol rules (via the bridge) by main.gd; this control
## only draws the pull vector/power bar and emits raw local coordinates.
## Coordinates are in control-local pixels; MapDragToThrow depends only on the
## anchor→pointer pull vector.

const Tokens = preload("res://scripts/theme_tokens.gd")

signal drag_updated(anchor: Vector2, pointer: Vector2)
signal drag_released(anchor: Vector2, pointer: Vector2)

var night := false
var dragging := false
var anchor := Vector2.ZERO
var pointer := Vector2.ZERO
var ratio := 0.0
var is_ready_to_throw := false
var angle := 0.0
var speed := 6.0
var _font: Font

func _init() -> void:
	_font = Tokens.ui_font()
	custom_minimum_size = Vector2(280, 104)
	size_flags_horizontal = Control.SIZE_EXPAND_FILL
	mouse_filter = Control.MOUSE_FILTER_STOP

func _ready() -> void:
	resized.connect(_recenter)
	_recenter()

func _recenter() -> void:
	dragging = false
	anchor = Vector2(size.x * 0.78, size.y * 0.48)
	queue_redraw()

func anchor_local() -> Vector2:
	if anchor == Vector2.ZERO:
		anchor = Vector2(size.x * 0.78, size.y * 0.48)
	return anchor

func reset_state() -> void:
	dragging = false
	ratio = 0.0
	is_ready_to_throw = false
	queue_redraw()

func set_feedback(p_pointer: Vector2, p_ratio: float, p_ready: bool, p_angle: float, p_speed: float) -> void:
	pointer = p_pointer
	ratio = clampf(p_ratio, 0.0, 1.0)
	is_ready_to_throw = p_ready
	angle = p_angle
	speed = p_speed
	queue_redraw()

func _gui_input(event: InputEvent) -> void:
	if event is InputEventMouseButton:
		var mb := event as InputEventMouseButton
		if mb.button_index == MOUSE_BUTTON_LEFT:
			if mb.pressed:
				dragging = true
				pointer = mb.position
				anchor = anchor_local()
				drag_updated.emit(anchor, pointer)
				accept_event()
			elif dragging:
				dragging = false
				drag_released.emit(anchor, mb.position)
				accept_event()
	elif event is InputEventMouseMotion and dragging:
		var mm := event as InputEventMouseMotion
		pointer = mm.position
		drag_updated.emit(anchor, pointer)
		accept_event()

func _draw() -> void:
	var r := Rect2(Vector2.ZERO, size)
	var ink := Tokens.NIGHT_TEXT if night else Tokens.INK
	var hint := Tokens.NIGHT_NOTE if night else Tokens.PENCIL
	var rule := Tokens.NIGHT_RULE if night else Tokens.GRID_LINE
	var sb := StyleBoxFlat.new()
	sb.bg_color = Tokens.NIGHT_CARD if night else Tokens.PAPER_LIGHT
	sb.border_color = rule
	sb.set_border_width_all(1)
	sb.set_corner_radius_all(8)
	draw_style_box(sb, r)
	var a := anchor_local()
	# subtle guide
	draw_line(Vector2(14, a.y), Vector2(size.x - 14, a.y), Color(rule, 0.9), 1.0)
	draw_string(_font, Vector2(14, 22), "拖拽蓄力：向左下方拉回，松手投掷", HORIZONTAL_ALIGNMENT_LEFT, -1, 13, hint)
	if dragging:
		var col: Color = Tokens.GRASS.darkened(0.24) if is_ready_to_throw else Tokens.GOLD.darkened(0.38)
		if night:
			col = Tokens.GRASS.lightened(0.36) if is_ready_to_throw else Tokens.GOLD.lightened(0.36)
		draw_line(a, pointer, col, 3.0, true)
		draw_circle(pointer, 7.0, col)
		# power bar
		var bar := Rect2(14, size.y - 22, size.x - 28, 6)
		draw_rect(bar, Color(Tokens.LINE, 0.8), true)
		draw_rect(Rect2(bar.position, Vector2(bar.size.x * ratio, bar.size.y)), col, true)
		var msg := "角度 %d° · 力度 %.0f m/s · %s" % [int(round(angle)), speed, "松手投掷" if is_ready_to_throw else ("继续拉回 %d%%" % int(ratio * 100))]
		draw_string(_font, Vector2(14, size.y - 30), msg, HORIZONTAL_ALIGNMENT_LEFT, -1, 14, col)
	else:
		draw_string(_font, Vector2(14, size.y - 30), "也可以调节参数后直接投掷", HORIZONTAL_ALIGNMENT_LEFT, -1, 13, hint)
	draw_arc(a, 10.0, 0.0, TAU, 20, ink, 2.0, true)
	draw_circle(a, 16.0, Color(Tokens.SKY, 0.26))
	draw_circle(a, 5.0, ink)
	draw_string(_font, a + Vector2(-18, 30), "锚点", HORIZONTAL_ALIGNMENT_LEFT, -1, 12, hint)
