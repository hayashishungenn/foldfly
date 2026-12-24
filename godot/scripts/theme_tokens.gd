extends RefCounted
## FoldFly visual tokens — single source for the native scene, matching
## docs/DESIGN.md and docs/ui-reference.html (作业本 × 航空图鉴).
## No colours or fonts outside this token set are introduced here.
## System fonts follow the DESIGN fallback chain; LXGW WenKai is used when the
## user has it installed, otherwise Songti/Hiragino/PingFang/Noto fallbacks.

const PAPER := Color("#FAF6EE")
const PAPER_LIGHT := Color("#FFFDF8")
const GRID_LINE := Color("#C9DCEB")
const INK := Color("#1F3A5F")
const PENCIL := Color("#6B7280")
const SKY := Color("#8FC7E8")
const SKY_HI := Color("#DCEFF9")
const GRASS := Color("#7FA86B")
const MARK_RED := Color("#D9482B")
const GOLD := Color("#C9A227")
const PAPER_BACK := Color("#E8E2D4")
const LINE := Color("#D8D2C4")

# Accessibility shade of mark-red for text on paper (WCAG AA >= 4.5:1);
# the border/decoration token stays MARK_RED.
static func mark_red_text() -> Color:
	return MARK_RED.darkened(0.22)

const FONT_UI_NAMES := ["LXGW WenKai", "Kaiti SC", "STKaiti", "PingFang SC", "Hiragino Sans GB", "Noto Sans SC", "Songti SC", "Arial Unicode MS"]
const FONT_MONO_NAMES := ["IBM Plex Mono", "SF Mono", "Menlo", "Monaco"]

# SystemFont instances each load/cache system font faces; creating one per
# Label cost ~180 MB RSS per label in Godot 4.8. Cache two shared Font
# resources so the whole scene reuses the same UI/mono faces.
static var _cached_ui: Font = null
static var _cached_mono: Font = null

static func ui_font() -> Font:
	if _cached_ui == null:
		var f := SystemFont.new()
		f.font_names = PackedStringArray(FONT_UI_NAMES)
		f.allow_system_fallback = true
		f.antialiasing = TextServer.FONT_ANTIALIASING_GRAY
		_cached_ui = f
	return _cached_ui

static func mono_font() -> Font:
	if _cached_mono == null:
		var f := SystemFont.new()
		f.font_names = PackedStringArray(FONT_MONO_NAMES)
		f.allow_system_fallback = true
		_cached_mono = f
	return _cached_mono

static func flat(bg: Color, border: Color, border_width: int = 2, radius: int = 6, pad_h: int = 16, pad_v: int = 10) -> StyleBoxFlat:
	var sb := StyleBoxFlat.new()
	sb.bg_color = bg
	sb.border_color = border
	sb.set_border_width_all(border_width)
	sb.set_corner_radius_all(radius)
	sb.content_margin_left = pad_h
	sb.content_margin_right = pad_h
	sb.content_margin_top = pad_v
	sb.content_margin_bottom = pad_v
	return sb

static func make_theme() -> Theme:
	var th := Theme.new()
	th.default_font = ui_font()
	th.default_font_size = 16
	# Buttons: ink-outline secondary, ink-filled primary, red-outline accent.
	th.set_stylebox("normal", "Button", flat(PAPER_LIGHT, INK, 2, 6))
	th.set_stylebox("hover", "Button", flat(Color("#F2ECDD"), INK, 2, 6))
	th.set_stylebox("pressed", "Button", flat(Color("#E3DCCB"), INK, 2, 6))
	th.set_stylebox("focus", "Button", flat(Color(0, 0, 0, 0), GOLD, 2, 6))
	th.set_stylebox("disabled", "Button", flat(Color("#F1EDE3"), Color("#B9B4A8"), 2, 6))
	th.set_color("font_color", "Button", INK)
	th.set_color("font_hover_color", "Button", INK)
	th.set_color("font_pressed_color", "Button", INK)
	th.set_color("font_focus_color", "Button", INK)
	th.set_color("font_disabled_color", "Button", Color("#9AA0A6"))
	# Primary variation.
	th.set_type_variation("PrimaryButton", "Button")
	th.set_stylebox("normal", "PrimaryButton", flat(INK, INK, 2, 6))
	th.set_stylebox("hover", "PrimaryButton", flat(Color("#2C5080"), INK, 2, 6))
	th.set_stylebox("pressed", "PrimaryButton", flat(Color("#172E4C"), INK, 2, 6))
	th.set_stylebox("focus", "PrimaryButton", flat(INK, GOLD, 2, 6))
	th.set_stylebox("disabled", "PrimaryButton", flat(Color("#8C98A6"), Color("#8C98A6"), 2, 6))
	th.set_color("font_color", "PrimaryButton", PAPER)
	th.set_color("font_hover_color", "PrimaryButton", PAPER)
	th.set_color("font_pressed_color", "PrimaryButton", PAPER)
	th.set_color("font_focus_color", "PrimaryButton", PAPER)
	th.set_color("font_disabled_color", "PrimaryButton", Color("#E6E2D8"))
	# Accent variation (record / destructive-ish actions).
	th.set_type_variation("AccentButton", "Button")
	th.set_stylebox("normal", "AccentButton", flat(Color(0, 0, 0, 0), MARK_RED, 2, 6))
	th.set_stylebox("hover", "AccentButton", flat(Color("#FBEDE8"), MARK_RED, 2, 6))
	th.set_stylebox("pressed", "AccentButton", flat(Color("#F4D9D2"), MARK_RED, 2, 6))
	th.set_stylebox("focus", "AccentButton", flat(Color(0, 0, 0, 0), GOLD, 2, 6))
	th.set_color("font_color", "AccentButton", mark_red_text())
	th.set_color("font_hover_color", "AccentButton", mark_red_text())
	th.set_color("font_pressed_color", "AccentButton", mark_red_text())
	th.set_color("font_focus_color", "AccentButton", mark_red_text())
	th.set_color("font_disabled_color", "AccentButton", Color("#C9A9A0"))
	# Compact filter buttons used for plane/paper/weight/grade selection.
	th.set_type_variation("ChipButton", "Button")
	th.set_stylebox("normal", "ChipButton", flat(PAPER_LIGHT, LINE, 2, 16, 14, 7))
	th.set_stylebox("hover", "ChipButton", flat(Color("#F2ECDD"), INK, 2, 16, 14, 7))
	th.set_stylebox("pressed", "ChipButton", flat(Color("#E3DCCB"), INK, 2, 16, 14, 7))
	th.set_stylebox("focus", "ChipButton", flat(PAPER_LIGHT, GOLD, 2, 16, 14, 7))
	th.set_color("font_color", "ChipButton", INK)
	th.set_color("font_hover_color", "ChipButton", INK)
	th.set_color("font_pressed_color", "ChipButton", INK)
	th.set_color("font_hover_pressed_color", "ChipButton", INK)
	th.set_color("font_focus_color", "ChipButton", INK)
	# Active chip state uses the button's pressed look via toggle_mode + button_pressed.
	th.set_stylebox("pressed", "ChipButton", flat(INK, INK, 2, 16, 14, 7))
	th.set_color("font_pressed_color", "ChipButton", PAPER)
	th.set_color("font_hover_pressed_color", "ChipButton", PAPER)
	# Sliders: thin ink track, red grabber accent.
	var track := StyleBoxFlat.new()
	track.bg_color = Color("#D9D2C3")
	track.set_corner_radius_all(2)
	track.content_margin_top = 3
	track.content_margin_bottom = 3
	th.set_stylebox("slider", "HSlider", track)
	var fill := StyleBoxFlat.new()
	fill.bg_color = INK
	fill.set_corner_radius_all(2)
	fill.content_margin_top = 3
	fill.content_margin_bottom = 3
	th.set_stylebox("grabber_area", "HSlider", fill)
	th.set_stylebox("grabber_area_highlight", "HSlider", fill)
	# Panels: transparent default; explicit bordered card style for archive rows.
	th.set_stylebox("panel", "PanelContainer", flat(Color(0, 0, 0, 0), Color(0, 0, 0, 0), 0, 0, 0, 0))
	th.set_type_variation("Card", "PanelContainer")
	th.set_stylebox("panel", "Card", flat(PAPER_LIGHT, INK, 2, 8, 16, 12))
	th.set_type_variation("SoftCard", "PanelContainer")
	th.set_stylebox("panel", "SoftCard", flat(PAPER_LIGHT, LINE, 2, 8, 14, 10))
	# Line edits / scroll bars fall back to the font colours.
	th.set_color("font_color", "Label", INK)
	return th

static func label(text: String, size: int = 16, color: Color = INK, mono: bool = false) -> Label:
	var l := Label.new()
	l.text = text
	l.add_theme_font_size_override("font_size", size)
	l.add_theme_color_override("font_color", color)
	l.add_theme_font_override("font", mono_font() if mono else ui_font())
	l.autowrap_mode = TextServer.AUTOWRAP_WORD_SMART
	return l

static func button(text: String, variation: String = "", min_height: int = 44) -> Button:
	var b := Button.new()
	b.text = text
	b.custom_minimum_size = Vector2(0, min_height)
	if variation != "":
		b.theme_type_variation = variation
	return b
