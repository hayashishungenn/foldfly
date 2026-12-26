extends Control
## Fold preview canvas: draws the real 2D layer polygons reported by the Go
## kernel (`fold_state` at the current cursor), the interactive drag target
## (`fold.ResolveInteractiveTarget`), the next crease guide and the real Go
## fold-animation frames (FoldAnimFrames) during the 800 ms transition.
## Presentation only: folding math, hit rules, scoring and committed geometry
## all live in Go; pointer coordinates are only converted to sheet fractions.

const Tokens = preload("res://scripts/theme_tokens.gd")

signal drag_started(norm: Vector2)
signal drag_ended(norm: Vector2)
signal drag_cancelled()

var layers: Array = []
var layer_groups: Array = []
var sheet_w := 0.21
var sheet_h := 0.297
var crease: Dictionary = {}
var step_label := ""
var target: Dictionary = {}
var drag_active := false
var drag_start_norm := Vector2.ZERO
var drag_norm := Vector2.ZERO
var anim_frames: Array = []
var anim_progress := -1.0
var _font: Font = null
var _mono: Font = null

func _init() -> void:
	_font = Tokens.ui_font()
	_mono = Tokens.mono_font()
	clip_contents = true
	mouse_filter = Control.MOUSE_FILTER_STOP

func _ready() -> void:
	resized.connect(queue_redraw)

func _notification(what: int) -> void:
	if what == NOTIFICATION_VISIBILITY_CHANGED and not is_visible_in_tree():
		if drag_active:
			drag_active = false
			drag_cancelled.emit()
			queue_redraw()

func set_fold_data(p_layers: Array, p_groups: Array, w: float, h: float, p_crease: Dictionary, p_step_label: String) -> void:
	layers = p_layers
	layer_groups = p_groups
	# 010-2 minor: reject NaN/INF dimensions (w > 0.0 alone accepts +INF).
	sheet_w = w if (not is_nan(w) and not is_inf(w) and w > 0.0) else 0.21
	sheet_h = h if (not is_nan(h) and not is_inf(h) and h > 0.0) else 0.297
	crease = p_crease if typeof(p_crease) == TYPE_DICTIONARY else {}
	step_label = p_step_label
	queue_redraw()

func set_target(t: Dictionary) -> void:
	# 010-1 #2: replacing the target interrupts an active drag through the
	# same cancel path as visibility loss, so listeners get drag_cancelled.
	cancel_drag()
	target = t if typeof(t) == TYPE_DICTIONARY else {}
	queue_redraw()

func cancel_drag() -> void:
	if drag_active:
		drag_active = false
		drag_cancelled.emit()
		queue_redraw()

func clear_data() -> void:
	cancel_drag()
	layers = []
	layer_groups = []
	crease = {}
	target = {}
	step_label = ""
	anim_frames = []
	anim_progress = -1.0
	queue_redraw()

func set_anim_frames(frames: Array) -> void:
	# U17: starting an animation cancels any active drag so drag state cannot
	# leak into the animated frames.
	cancel_drag()
	anim_frames = frames
	# 010-1 #4: an empty frame list is "not animating"; keep anim_progress at
	# -1 so set_anim_progress() stays inert instead of reviving a ghost bar.
	anim_progress = 0.0 if not frames.is_empty() else -1.0
	queue_redraw()

func set_anim_progress(p: float) -> void:
	if anim_progress < 0.0:
		return
	anim_progress = clampf(p, 0.0, 1.0)
	queue_redraw()

func clear_anim() -> void:
	anim_frames = []
	anim_progress = -1.0
	queue_redraw()

func is_animating() -> bool:
	return anim_progress >= 0.0 and not anim_frames.is_empty()

func summary() -> Dictionary:
	return {
		"layers": layers.size(),
		"groups": layer_groups.size(),
		"sheet": [sheet_w, sheet_h],
		"canvas_size": [size.x, size.y],
		"has_crease": not crease.is_empty(),
		"step_label": step_label,
		"has_target": not target.is_empty(),
		"target_hint": str(target.get("hint", "")),
		"drag_active": drag_active,
		"animating": is_animating(),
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

## sheet_from_local maps a local pointer pixel to normalized sheet fractions
## (x/width, y/height); values may fall outside [0,1] during a drag.
func sheet_from_local(pos: Vector2) -> Vector2:
	var r := _sheet_rect()
	if r.size.x <= 0.0 or r.size.y <= 0.0:
		return Vector2(-1, -1)
	return Vector2((pos.x - r.position.x) / r.size.x, (pos.y - r.position.y) / r.size.y)

## sheet_px_from_frac is the inverse mapping used by tests.
func sheet_px_from_frac(frac: Vector2) -> Vector2:
	var r := _sheet_rect()
	return r.position + Vector2(frac.x * r.size.x, frac.y * r.size.y)

func _frac_to_px(r: Rect2, x_frac: float, y_frac: float) -> Vector2:
	return Vector2(r.position.x + x_frac * r.size.x, r.position.y + y_frac * r.size.y)

func _metres_to_px(r: Rect2, mx: float, my: float) -> Vector2:
	return _frac_to_px(r, mx / sheet_w, my / sheet_h)

func _point_in_moving(norm: Vector2) -> bool:
	var moving = target.get("moving", [])
	if typeof(moving) != TYPE_ARRAY:
		return false
	var pt := Vector2(norm.x * sheet_w, norm.y * sheet_h)
	for poly in moving:
		if typeof(poly) != TYPE_ARRAY or poly.size() < 3:
			continue
		var pts := PackedVector2Array()
		for v in poly:
			if typeof(v) == TYPE_DICTIONARY and _is_finite_number(v.get("x")) and _is_finite_number(v.get("y")):
				pts.append(Vector2(float(v.get("x")), float(v.get("y"))))
		if pts.size() >= 3 and Geometry2D.is_point_in_polygon(pt, pts):
			return true
	return false

func _is_finite_number(v) -> bool:
	if typeof(v) != TYPE_FLOAT and typeof(v) != TYPE_INT:
		return false
	var f := float(v)
	return not is_nan(f) and not is_inf(f)

## _safe_pair accepts a 2+ element Array of finite numbers only (no string
## coercion, no NaN/INF); returns [] when malformed.
func _safe_pair(arr) -> Array:
	if typeof(arr) != TYPE_ARRAY or arr.size() < 2:
		return []
	if not _is_finite_number(arr[0]) or not _is_finite_number(arr[1]):
		return []
	return [float(arr[0]), float(arr[1])]

func _safe_metric(key: String, fallback: float) -> float:
	var v = target.get(key, fallback)
	return float(v) if _is_finite_number(v) else fallback

func _target_point(key: String) -> Vector2:
	# U17 / 010-2 #5: coordinate arrays need at least 2 finite numeric entries;
	# malformed target data falls back to the origin instead of indexing out
	# of range or coercing strings to 0.
	var pair := _safe_pair(target.get(key, null))
	if pair.is_empty():
		return Vector2.ZERO
	return Vector2(float(pair[0]), float(pair[1]))

func _hits_target(norm: Vector2) -> bool:
	if target.is_empty():
		return false
	var pt := Vector2(norm.x * sheet_w, norm.y * sheet_h)
	var g := _target_point("grabPoint")
	if pt.distance_to(g) <= _safe_metric("grabRadius", 0.0):
		return true
	return _point_in_moving(norm)

func _gui_input(event: InputEvent) -> void:
	if is_animating():
		return
	if event is InputEventMouseButton:
		var mb := event as InputEventMouseButton
		if mb.button_index == MOUSE_BUTTON_LEFT:
			if mb.pressed:
				if target.is_empty():
					return
				var norm := sheet_from_local(mb.position)
				if norm.x < 0.0 or norm.x > 1.0 or norm.y < 0.0 or norm.y > 1.0:
					return
				if not _hits_target(norm):
					return
				drag_active = true
				drag_start_norm = norm
				drag_norm = norm
				drag_started.emit(norm)
				accept_event()
				queue_redraw()
			elif drag_active:
				drag_active = false
				var norm_end := sheet_from_local(mb.position)
				norm_end.x = clampf(norm_end.x, -0.05, 1.05)
				norm_end.y = clampf(norm_end.y, -0.05, 1.05)
				drag_norm = norm_end
				drag_ended.emit(norm_end)
				accept_event()
				queue_redraw()
	elif event is InputEventMouseMotion and drag_active:
		var mm := event as InputEventMouseMotion
		var norm := sheet_from_local(mm.position)
		norm.x = clampf(norm.x, -0.15, 1.15)
		norm.y = clampf(norm.y, -0.15, 1.15)
		drag_norm = norm
		accept_event()
		queue_redraw()

func _draw() -> void:
	var r := _sheet_rect()
	var shadow := StyleBoxFlat.new()
	shadow.bg_color = Color(0.12, 0.15, 0.2, 0.12)
	shadow.set_corner_radius_all(4)
	draw_style_box(shadow, Rect2(r.position + Vector2(4, 6), r.size))
	draw_rect(r, Tokens.PAPER_LIGHT, true)
	var grid := 14.0
	var gx := r.position.x
	while gx <= r.end.x:
		draw_line(Vector2(gx, r.position.y), Vector2(gx, r.end.y), Color(Tokens.GRID_LINE, 0.45), 1.0)
		gx += grid
	var gy := r.position.y
	while gy <= r.end.y:
		draw_line(Vector2(r.position.x, gy), Vector2(r.end.x, gy), Color(Tokens.GRID_LINE, 0.45), 1.0)
		gy += grid

	if is_animating():
		_draw_animation_frames(r)
		draw_rect(r, Tokens.INK, false, 2.0)
		_draw_step_chip()
		return

	if layers.is_empty():
		var msg := "正在准备纸面…"
		var ts := _font.get_string_size(msg, HORIZONTAL_ALIGNMENT_LEFT, -1, 15)
		draw_string(_font, r.get_center() - Vector2(ts.x * 0.5, -5), msg, HORIZONTAL_ALIGNMENT_LEFT, -1, 15, Tokens.PENCIL)
	else:
		_draw_layers(r)

	draw_rect(r, Tokens.INK, false, 2.0)
	_draw_target_overlay(r)

	# Next-step crease guide (international origami notation).
	var la: Array = _safe_pair(crease.get("lineA"))
	var lb: Array = _safe_pair(crease.get("lineB"))
	if not crease.is_empty() and bool(crease.get("hasLine", false)) and not la.is_empty() and not lb.is_empty():
		var a := _frac_to_px(r, float(la[0]), float(la[1]))
		var b := _frac_to_px(r, float(lb[0]), float(lb[1]))
		var kind: String = str(crease.get("kind", "valley"))
		var col: Color = Tokens.MARK_RED if kind == "mountain" else Tokens.INK
		_draw_pattern_line(a, b, col, kind == "mountain")
		var mid := (a + b) * 0.5
		var tag: String = "山折" if kind == "mountain" else "谷折"
		draw_string(_font, mid + Vector2(8, -6), tag, HORIZONTAL_ALIGNMENT_LEFT, -1, 13, col)
		draw_circle(a, 3.5, col)
		draw_circle(b, 3.5, col)

	_draw_step_chip()

func _draw_layers(r: Rect2) -> void:
	for i in range(layers.size()):
		var raw = layers[i]
		if typeof(raw) != TYPE_ARRAY or raw.size() < 3:
			continue
		var pts := PackedVector2Array()
		for p in raw:
			if typeof(p) != TYPE_DICTIONARY:
				continue
			if not _is_finite_number(p.get("x")) or not _is_finite_number(p.get("y")):
				continue
			pts.append(_frac_to_px(r, float(p.get("x")) / sheet_w, float(p.get("y")) / sheet_h))
		if pts.size() < 3:
			continue
		var base: Color = Tokens.PAPER if (i % 2 == 0) else Tokens.PAPER_BACK
		var shade := 1.0 - minf(0.16, float(i) * 0.014)
		var fill := Color(base.r * shade, base.g * shade, base.b * shade, 0.96)
		var offset := Vector2(float(i % 3) * 0.7, float(i % 3) * 0.7)
		var shifted := PackedVector2Array()
		for p in pts:
			shifted.append(p + offset)
		var tri: PackedInt32Array = Geometry2D.triangulate_polygon(shifted)
		# 010-1 #3: a degenerate (collinear/self-intersecting) polygon is not
		# filled; draw_colored_polygon would raise the same invalid-polygon error.
		if tri.size() >= 3:
			draw_polygon(shifted, PackedColorArray([fill]))
		var outline := shifted.duplicate()
		outline.append(shifted[0])
		draw_polyline(outline, Color(Tokens.INK, 0.62), 1.6, true)

func _draw_animation_frames(r: Rect2) -> void:
	if anim_frames.is_empty():
		return
	var idx := int(round(anim_progress * float(anim_frames.size() - 1)))
	idx = clampi(idx, 0, anim_frames.size() - 1)
	var frames = anim_frames[idx]
	if typeof(frames) != TYPE_ARRAY:
		return
	for f in frames:
		if typeof(f) != TYPE_DICTIONARY:
			continue
		var raw_pts = f.get("points", [])
		if typeof(raw_pts) != TYPE_ARRAY or raw_pts.size() < 3:
			continue
		var pts := PackedVector2Array()
		for p in raw_pts:
			if typeof(p) == TYPE_ARRAY and p.size() >= 2 and _is_finite_number(p[0]) and _is_finite_number(p[1]):
				pts.append(_metres_to_px(r, float(p[0]), float(p[1])))
		if pts.size() < 3:
			continue
		var base: Color = Tokens.PAPER_BACK if bool(f.get("back", false)) else Tokens.PAPER
		var alpha := clampf(float(f.get("opacity", 1.0)), 0.0, 1.0) if _is_finite_number(f.get("opacity", 1.0)) else 1.0
		var fill := Color(base.r, base.g, base.b, alpha * 0.96)
		var tri: PackedInt32Array = Geometry2D.triangulate_polygon(pts)
		if tri.size() >= 3:
			draw_polygon(pts, PackedColorArray([fill]))
		var outline := pts.duplicate()
		outline.append(pts[0])
		draw_polyline(outline, Color(Tokens.INK, 0.5 * alpha), 1.4, true)
	# progress bar
	var bar := Rect2(r.position.x, r.end.y + 8, r.size.x, 5)
	draw_rect(bar, Color(Tokens.LINE, 0.7), true)
	draw_rect(Rect2(bar.position, Vector2(bar.size.x * clampf(anim_progress, 0.0, 1.0), bar.size.y)), Tokens.INK, true)

func _draw_target_overlay(r: Rect2) -> void:
	if target.is_empty() or drag_active:
		if drag_active:
			_draw_drag_ghost(r)
		return
	var moving = target.get("moving", [])
	if typeof(moving) == TYPE_ARRAY:
		for poly in moving:
			if typeof(poly) != TYPE_ARRAY or poly.size() < 3:
				continue
			var pts := PackedVector2Array()
			for v in poly:
				if typeof(v) == TYPE_DICTIONARY and _is_finite_number(v.get("x")) and _is_finite_number(v.get("y")):
					pts.append(_metres_to_px(r, float(v.get("x")), float(v.get("y"))))
			if pts.size() < 3:
				continue
			if Geometry2D.triangulate_polygon(pts).size() >= 3:
				draw_colored_polygon(pts, Color(Tokens.GOLD, 0.20))
			var outline := pts.duplicate()
			outline.append(pts[0])
			draw_polyline(outline, Color(Tokens.GOLD, 0.95), 2.0, true)
	var grab := _target_point("grabPoint")
	var targ := _target_point("targetPoint")
	var g := _metres_to_px(r, grab.x, grab.y)
	var tg := _metres_to_px(r, targ.x, targ.y)
	var grad := _grab_radius_px(r)
	var snap := _snap_radius_px(r)
	# Grab handle (ink ring) and landing target (gold ring + cross).
	draw_arc(g, grad, 0.0, TAU, 28, Color(Tokens.INK, 0.85), 2.0, true)
	draw_circle(g, 4.0, Tokens.INK)
	draw_arc(tg, snap, 0.0, TAU, 28, Tokens.GOLD, 2.4, true)
	draw_line(tg + Vector2(-8, 0), tg + Vector2(8, 0), Tokens.GOLD, 2.0)
	draw_line(tg + Vector2(0, -8), tg + Vector2(0, 8), Tokens.GOLD, 2.0)
	if g.distance_to(tg) > 1.0:
		_draw_pattern_line(g, tg, Color(Tokens.PENCIL, 0.7), false)
	# Hint chip (top-left of the sheet).
	var hint: String = str(target.get("hint", ""))
	if hint != "":
		var ts := _font.get_string_size(hint, HORIZONTAL_ALIGNMENT_LEFT, -1, 13)
		var org := Vector2(r.position.x + 6, r.position.y - 8)
		draw_string(_font, org, hint, HORIZONTAL_ALIGNMENT_LEFT, -1, 13, Tokens.INK)
		var underline := maxf(0.0, minf(ts.x, r.size.x - 12.0))
		if underline > 0.0:
			draw_line(org + Vector2(0, 4), org + Vector2(underline, 4), Color(Tokens.GOLD, 0.8), 2.0)

## _grab_radius_px / _snap_radius_px are the single source for the drawn ring
## radii AND the green-hit predicate (010-2 #2: the ring floored at 4 px while
## the predicate did not). The 4 px floor only keeps the rings visible on tiny
## canvases; Go's authoritative snap radius is snapDistance in metres.
func _grab_radius_px(r: Rect2) -> float:
	return maxf(4.0, _safe_metric("grabRadius", 0.03) / sheet_w * r.size.x)

func _snap_radius_px(r: Rect2) -> float:
	return maxf(4.0, _safe_metric("snapDistance", 0.02) / sheet_w * r.size.x)

## _drag_eval mirrors fold.EvaluateDrag (internal/fold/interact.go) exactly,
## in sheet metres (fractions × sheet_w/sheet_h): travel = max(0.02, |target -
## grab|), raw progress along grab→target, direct progress 1 - dist/travel,
## wrong-direction veto, progress = clamp(max(raw, direct*0.92), 0, 1) and
## shouldCommit = progress >= 0.68 or dist <= snapDistance. The Go kernel stays
## authoritative on release; this only drives the drag ghost/bar feedback.
func _drag_eval() -> Dictionary:
	if target.is_empty() or not _is_finite_number(sheet_w) or not _is_finite_number(sheet_h) or sheet_w <= 0.0 or sheet_h <= 0.0:
		return {"progress": 0.0, "should": false, "wrong": false, "dist": INF}
	var grab := _target_point("grabPoint")
	var targ := _target_point("targetPoint")
	var start := Vector2(drag_start_norm.x * sheet_w, drag_start_norm.y * sheet_h)
	var cur := Vector2(drag_norm.x * sheet_w, drag_norm.y * sheet_h)
	if is_nan(start.x) or is_inf(start.x) or is_nan(start.y) or is_inf(start.y) or is_nan(cur.x) or is_inf(cur.x) or is_nan(cur.y) or is_inf(cur.y):
		return {"progress": 0.0, "should": false, "wrong": false, "dist": INF}
	var dx := targ.x - grab.x
	var dy := targ.y - grab.y
	var travel := maxf(0.02, sqrt(dx * dx + dy * dy))
	var ux := dx / travel
	var uy := dy / travel
	var mvx := cur.x - start.x
	var mvy := cur.y - start.y
	var along := mvx * ux + mvy * uy
	var perp := absf(-mvx * uy + mvy * ux)
	var raw := along / travel
	var dist := sqrt((cur.x - targ.x) * (cur.x - targ.x) + (cur.y - targ.y) * (cur.y - targ.y))
	var direct := 1.0 - dist / travel
	var snap_m := _safe_metric("snapDistance", 0.02)
	if raw < -0.14 or (along > 0.008 and perp > travel * 0.72 and dist > snap_m * 1.6):
		return {"progress": 0.0, "should": false, "wrong": true, "dist": dist}
	var progress := clampf(maxf(raw, direct * 0.92), 0.0, 1.0)
	return {"progress": progress, "should": progress >= 0.68 or dist <= snap_m, "wrong": false, "dist": dist}

## Direction-aware drag progress for display only (Go EvaluateDrag is
## authoritative). U17: mirrors the kernel formula; a perpendicular/reverse
## drag must not light up green via a distance fallback.
func drag_progress() -> float:
	return float(_drag_eval()["progress"])

func drag_wrong_direction() -> bool:
	return bool(_drag_eval()["wrong"])

func drag_should_snap() -> bool:
	var ev := _drag_eval()
	if bool(ev["wrong"]):
		return false
	var progress := float(ev["progress"])
	var r := _sheet_rect()
	var targ := _target_point("targetPoint")
	var tg := _metres_to_px(r, targ.x, targ.y)
	var cur_px := _frac_to_px(r, drag_norm.x, drag_norm.y)
	return progress >= 0.68 or cur_px.distance_to(tg) <= _snap_radius_px(r)

func _draw_drag_ghost(r: Rect2) -> void:
	var grab := _target_point("grabPoint")
	var targ := _target_point("targetPoint")
	var g := _metres_to_px(r, grab.x, grab.y)
	var tg := _metres_to_px(r, targ.x, targ.y)
	var start_px := _frac_to_px(r, drag_start_norm.x, drag_start_norm.y)
	var cur_px := _frac_to_px(r, drag_norm.x, drag_norm.y)
	var progress := drag_progress()
	var should := drag_should_snap()
	var col: Color = Tokens.GRASS.darkened(0.2) if should else Tokens.GOLD
	draw_arc(g, _grab_radius_px(r), 0.0, TAU, 24, Color(Tokens.INK, 0.4), 1.6, true)
	draw_arc(tg, _snap_radius_px(r), 0.0, TAU, 24, col, 2.6, true)
	draw_line(start_px, cur_px, col, 3.0, true)
	draw_circle(cur_px, 7.0, col)
	# Moving polygons ghost translated by pointer drag vector.
	var delta := cur_px - start_px
	var moving = target.get("moving", [])
	if typeof(moving) == TYPE_ARRAY:
		for poly in moving:
			if typeof(poly) != TYPE_ARRAY or poly.size() < 3:
				continue
			var pts := PackedVector2Array()
			for v in poly:
				if typeof(v) == TYPE_DICTIONARY and _is_finite_number(v.get("x")) and _is_finite_number(v.get("y")):
					pts.append(_metres_to_px(r, float(v.get("x")), float(v.get("y"))) + delta)
			if pts.size() < 3:
				continue
			if Geometry2D.triangulate_polygon(pts).size() >= 3:
				draw_colored_polygon(pts, Color(col, 0.20))
			var outline := pts.duplicate()
			outline.append(pts[0])
			draw_polyline(outline, Color(col, 0.9), 2.0, true)
	var bar := Rect2(r.position.x, r.end.y + 8, r.size.x, 6)
	draw_rect(bar, Color(Tokens.LINE, 0.7), true)
	draw_rect(Rect2(bar.position, Vector2(bar.size.x * progress, bar.size.y)), col, true)
	var label := "拉动进度 %d%%" % roundi(progress * 100.0)
	draw_string(_font, Vector2(r.position.x, r.position.y - 8), label, HORIZONTAL_ALIGNMENT_LEFT, -1, 13, col)

func _draw_step_chip() -> void:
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
