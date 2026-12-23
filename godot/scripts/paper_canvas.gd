extends Control
## Fold preview canvas: draws the real 2D layer polygons reported by the Go
## kernel (`fold_state`) on a sheet of the selected paper spec, plus the next
## step's crease line (valley = dashed ink, mountain = dotted red).
## Presentation only: no folding math lives here.

const Tokens = preload("res://scripts/theme_tokens.gd")

var layers: Array = []
var layer_groups: Array = []
var sheet_w := 0.21
var sheet_h := 0.297
var crease: Dictionary = {}
var step_label := ""
var _font: Font = null
var _mono: Font = null

func _init() -> void:
	_font = Tokens.ui_font()
	_mono = Tokens.mono_font()
	clip_contents = true
	mouse_filter = Control.MOUSE_FILTER_IGNORE

func _ready() -> void:
	resized.connect(queue_redraw)

func set_fold_data(p_layers: Array, p_groups: Array, w: float, h: float, p_crease: Dictionary, p_step_label: String) -> void:
	layers = p_layers
	layer_groups = p_groups
	sheet_w = w if w > 0.0 else 0.21
	sheet_h = h if h > 0.0 else 0.297
	crease = p_crease
	step_label = p_step_label
	queue_redraw()

func clear_data() -> void:
	layers = []
	layer_groups = []
	crease = {}
	step_label = ""
	queue_redraw()

func summary() -> Dictionary:
	return {
		"layers": layers.size(),
		"groups": layer_groups.size(),
		"sheet": [sheet_w, sheet_h],
		"canvas_size": [size.x, size.y],
		"has_crease": not crease.is_empty(),
		"step_label": step_label,
	}

func _sheet_rect() -> Rect2:
	var margin_x := 28.0
	var margin_y := 22.0
	var avail_w := maxf(40.0, size.x - margin_x * 2.0)
	var avail_h := maxf(40.0, size.y - margin_y * 2.0)
	var aspect := sheet_w / sheet_h
	var w := avail_w
	var h := w / aspect
	if h > avail_h:
		h = avail_h
		w = h * aspect
	return Rect2((size.x - w) * 0.5, (size.y - h) * 0.5, w, h)

func _draw() -> void:
	# Soft shadow + paper sheet.
	var r := _sheet_rect()
	var shadow := StyleBoxFlat.new()
	shadow.bg_color = Color(0.12, 0.15, 0.2, 0.12)
	shadow.set_corner_radius_all(4)
	draw_style_box(shadow, Rect2(r.position + Vector2(4, 6), r.size))
	draw_rect(r, Tokens.PAPER_LIGHT, true)
	# Subtle square-grid texture inside the sheet.
	var grid := 14.0
	var gx := r.position.x
	while gx <= r.end.x:
		draw_line(Vector2(gx, r.position.y), Vector2(gx, r.end.y), Color(Tokens.GRID_LINE, 0.45), 1.0)
		gx += grid
	var gy := r.position.y
	while gy <= r.end.y:
		draw_line(Vector2(r.position.x, gy), Vector2(r.end.x, gy), Color(Tokens.GRID_LINE, 0.45), 1.0)
		gy += grid

	if layers.is_empty():
		var msg := "正在准备纸面…"
		var ts := _font.get_string_size(msg, HORIZONTAL_ALIGNMENT_LEFT, -1, 15)
		draw_string(_font, r.get_center() - Vector2(ts.x * 0.5, -5), msg, HORIZONTAL_ALIGNMENT_LEFT, -1, 15, Tokens.PENCIL)
	else:
		for i in range(layers.size()):
			var raw = layers[i]
			if typeof(raw) != TYPE_ARRAY or raw.size() < 3:
				continue
			var pts := PackedVector2Array()
			for p in raw:
				if typeof(p) != TYPE_DICTIONARY:
					continue
				var nx := float(p.get("x", 0.0)) / sheet_w
				var ny := float(p.get("y", 0.0)) / sheet_h
				pts.append(Vector2(r.position.x + nx * r.size.x, r.position.y + ny * r.size.y))
			if pts.size() < 3:
				continue
			# Alternating front/back paper tint; deeper layers slightly darker.
			var base: Color = Tokens.PAPER if (i % 2 == 0) else Tokens.PAPER_BACK
			var shade := 1.0 - minf(0.16, float(i) * 0.014)
			var fill := Color(base.r * shade, base.g * shade, base.b * shade, 0.96)
			var offset := Vector2(float(i % 3) * 0.7, float(i % 3) * 0.7)
			var shifted := PackedVector2Array()
			for p in pts:
				shifted.append(p + offset)
			var tri: PackedInt32Array = Geometry2D.triangulate_polygon(shifted)
			if tri.size() >= 3:
				draw_polygon(shifted, PackedColorArray([fill]))
			else:
				draw_colored_polygon(shifted, fill)
			var outline := shifted.duplicate()
			outline.append(shifted[0])
			draw_polyline(outline, Color(Tokens.INK, 0.62), 1.6, true)

	draw_rect(r, Tokens.INK, false, 2.0)

	# Next-step crease guide (international origami notation).
	if not crease.is_empty() and bool(crease.get("hasLine", false)):
		var la: Array = crease.get("lineA", [0.5, 0.0])
		var lb: Array = crease.get("lineB", [0.5, 1.0])
		var a := Vector2(r.position.x + float(la[0]) * r.size.x, r.position.y + float(la[1]) * r.size.y)
		var b := Vector2(r.position.x + float(lb[0]) * r.size.x, r.position.y + float(lb[1]) * r.size.y)
		var kind: String = str(crease.get("kind", "valley"))
		var col: Color = Tokens.MARK_RED if kind == "mountain" else Tokens.INK
		_draw_pattern_line(a, b, col, kind == "mountain")
		var mid := (a + b) * 0.5
		var tag: String = "山折" if kind == "mountain" else "谷折"
		var ts := _font.get_string_size(tag, HORIZONTAL_ALIGNMENT_LEFT, -1, 13)
		draw_string(_font, mid + Vector2(8, -6), tag, HORIZONTAL_ALIGNMENT_LEFT, -1, 13, col)
		draw_circle(a, 3.5, col)
		draw_circle(b, 3.5, col)

	# Step caption chip (bottom-left) — editorial annotation, not a card grid.
	if step_label != "":
		var ts := _font.get_string_size(step_label, HORIZONTAL_ALIGNMENT_LEFT, -1, 13)
		var origin := Vector2(18, size.y - 16)
		draw_string(_font, origin, step_label, HORIZONTAL_ALIGNMENT_LEFT, -1, 13, Tokens.PENCIL)
		draw_line(origin + Vector2(0, 4), origin + Vector2(ts.x, 4), Color(Tokens.PENCIL, 0.35), 1.0)

func _draw_pattern_line(a: Vector2, b: Vector2, col: Color, dotted: bool) -> void:
	var length := a.distance_to(b)
	if length < 1.0:
		return
	var dir := (b - a) / length
	var pos := 0.0
	var dash := 5.0 if dotted else 10.0
	var gap := 5.0 if dotted else 6.0
	while pos < length:
		var seg_end := minf(pos + dash, length)
		draw_line(a + dir * pos, a + dir * seg_end, col, 2.2, true)
		pos = seg_end + gap
