extends RefCounted
const T = preload("res://scripts/theme_tokens.gd")

class Sheets extends Control:
	var dimensions := Vector2.ZERO
	var grade := ""
	var progress := 1.0
	var fan: Tween

	func select(value: Vector2, material_id: String, reduced: bool) -> void:
		if not reduced and dimensions == value and grade == material_id:
			return
		grade = material_id
		dimensions = value
		if fan:
			fan.kill()
		progress = 1
		queue_redraw()
		if not reduced:
			fan = create_tween().set_trans(Tween.TRANS_QUAD).set_ease(Tween.EASE_OUT)
			fan.tween_method(_open, 0.0, 1.0, 0.32)

	func _open(t: float) -> void:
		progress = t
		queue_redraw()

	func _draw() -> void:
		if dimensions.x <= 0 or dimensions.y <= 0:
			return
		var extent := dimensions * minf(size.x / 0.36, size.y / 0.51)
		var paper: Color = {"kraft": Color("#EAC08D"), "origami": T.SKY_HI, "news": T.PAPER_BACK}.get(grade, Color.WHITE)
		for i in range(2,-1,-1):
			draw_set_transform(size * 0.5 + Vector2(-6, 2) * i, (0.08 - 0.16 * i) * progress)
			var r := Rect2(-extent * 0.5, extent)
			draw_rect(Rect2(r.position + Vector2(1,5), extent), Color(T.INK, 0.14))
			draw_rect(r, paper.lerp(T.SKY, i * 0.23))
			draw_rect(r, T.GRID_LINE, false, 1.3, true)
		draw_dashed_line(Vector2(0,-extent.y/2),Vector2(0,extent.y/2),T.GRID_LINE,1,5)

class Wind extends Control:
	var vector := Vector2.ZERO
	func _draw() -> void:
		var center := size * 0.5
		draw_circle(center, 65, Color(T.SKY,0.14))
		for i in 36:
			var v := Vector2.UP.rotated(TAU * i / 36)
			draw_line(center + v * (55 if i % 9 == 0 else 60), center + v * 65, T.SKY, 2,true)
		draw_string(T.ui_font(),center - Vector2(42,76),"机头方向",HORIZONTAL_ALIGNMENT_CENTER,84,13,get_theme_color("font_color","Label"))
		if vector.length() > 0:
			var f := vector.normalized()
			var n := f.orthogonal()
			draw_colored_polygon([center + f*51,center - n*10,center + n*10], T.MARK_RED)
			draw_colored_polygon([center - f*43,center - n*10,center + n*10], T.SKY)
		draw_circle(center, 4, T.PAPER_LIGHT)

class Altitude extends Control:
	var samples := PackedFloat64Array()
	var stride := 0
	var peak := 0
	func display(rows: PackedFloat64Array, width: int) -> void:
		samples = rows
		stride = width
		visible = width >= 3 and rows.size() >= 2 * width and rows.size() % width == 0
		if not visible:
			return
		peak = 0
		for i in range(0, rows.size(), width):
			if rows[i+2] > rows[peak+2]:
				peak = i
		queue_redraw()

	func _draw() -> void:
		var duration := samples[samples.size()-stride]
		if duration <= 0:
			return
		var chart := Rect2(8, 18, size.x-16, size.y-28)
		var path := PackedVector2Array()
		var max_height := maxf(samples[peak+2],0.01)
		for i in range(0, samples.size(), stride):
			var fraction := samples[i] / duration
			var y := clampf(samples[i+2] / max_height,0,1)
			path.append(Vector2(chart.position.x + chart.size.x * fraction, chart.end.y - y * chart.size.y))
		for i in 3:
			var y := chart.end.y - i * chart.size.y / 2
			draw_dashed_line(Vector2(8,y),Vector2(chart.end.x,y),Color(T.SKY,0.52),1.0,5)
		draw_polyline(path, Color("#3696E7"), 2.6, true)
		draw_circle(path[peak / stride],5,T.MARK_RED)
		draw_circle(path[-1],4,T.SKY)
