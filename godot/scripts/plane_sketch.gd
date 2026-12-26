extends Control
## Small ink studies for the catalogue. Coordinates are purely illustrative.
const T = preload("res://scripts/theme_tokens.gd")
# Nose, far wing, far root, keel, near root and near wing.
const OUTLINES := {
	"dart": [111, 6, 12, 14, 39, 27, 44, 41, 48, 31, 67, 50],
	"suzanne": [103, 13, 15, 4, 25, 24, 30, 37, 37, 31, 53, 52],
	"mach5": [115, 4, 26, 10, 43, 25, 50, 39, 54, 32, 79, 47],
	"skyking": [93, 15, 20, 2, 17, 21, 28, 38, 34, 29, 48, 54],
	"nakamura": [101, 11, 8, 10, 28, 24, 35, 39, 42, 31, 61, 53],
	"zerofighter": [105, 11, 19, 4, 40, 24, 25, 41, 53, 31, 62, 53],
	"blackburn": [82, 17, 21, 3, 11, 22, 18, 32, 29, 30, 43, 54],
}

var plane: String

func _init(id: String) -> void:
	plane = id
	mouse_filter = MOUSE_FILTER_IGNORE
	custom_minimum_size = Vector2(104, 52)
	size_flags_vertical = SIZE_SHRINK_CENTER

func _face(points: PackedVector2Array, tint: Color) -> void:
	draw_colored_polygon(points, tint)
	points.append(points[0])
	draw_polyline(points, T.INK, 1.35, true)

func _draw() -> void:
	draw_set_transform(Vector2.ZERO, 0, Vector2.ONE * 0.89)
	var p: Array[Vector2] = []
	var coords: Array = OUTLINES[plane]
	for i in range(0, coords.size(), 2):
		p.append(Vector2(coords[i], coords[i + 1]))
	draw_dashed_line(Vector2(0, 41), p[2], T.LINE, 1.2, 4)
	_face([p[0], p[1], p[2]], T.SKY_HI)
	_face([p[0], p[2], p[3]], T.INK)
	_face([p[0], p[3], p[4]], T.SKY)
	_face([p[0], p[4], p[5]], T.PAPER_LIGHT)
	draw_line(p[5].lerp(p[0], 0.18), p[4].lerp(p[0], 0.18), T.MARK_RED, 3, true)
	draw_line(p[1].lerp(p[0], 0.18), p[2].lerp(p[0], 0.18), T.MARK_RED, 2, true)
