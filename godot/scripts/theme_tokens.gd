extends RefCounted
## FoldFly visual tokens — single source for the native scene, matching
## docs/DESIGN.md (山谷试飞场).
## Scene shaders own the sky, lake and landscape lighting.
## System fonts follow the DESIGN fallback chain; LXGW WenKai is used when the
## user has it installed, otherwise Songti/Hiragino/PingFang/Noto fallbacks.

const PAPER := Color("#EFF6FC")
const PAPER_LIGHT := Color("#FFFFFF")
const GRID_LINE := Color("#C9DCEB")
const INK := Color("#123253")
const PENCIL := Color("#546479")
const SKY := Color("#8FC7E8")
const SKY_HI := Color("#DCEFF9")
const GRASS := Color("#7FA86B")
const MARK_RED := Color("#E25431")
const GOLD := Color("#C9A227")
const PAPER_BACK := Color("#D8EBFC")
const LINE := Color("#D5E4EF")

# Accessibility shade of mark-red for text on paper (WCAG AA >= 4.5:1);
# the border/decoration token stays MARK_RED.
static func mark_red_text() -> Color:
	return MARK_RED.darkened(0.22)

const FONT_UI_NAMES := ["LXGW WenKai", "PingFang SC", "Kaiti SC", "STKaiti", "Hiragino Sans GB", "Noto Sans SC", "Songti SC", "Arial Unicode MS"]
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
	th.set_stylebox("normal", "Button", flat(PAPER_LIGHT, GRID_LINE, 1, 8))
	th.set_stylebox("hover", "Button", flat(Color("#DBEFFB"), SKY, 1, 8))
	th.set_stylebox("pressed", "Button", flat(Color("#C6E2F5"), SKY, 1, 8))
	th.set_stylebox("focus", "Button", flat(Color(0, 0, 0, 0), GOLD, 2, 6))
	th.set_stylebox("disabled", "Button", flat(Color("#E8F0F6"), Color("#D6E3EF"), 2, 6))
	th.set_color("font_color", "Button", INK)
	th.set_color("font_hover_color", "Button", INK)
	th.set_color("font_pressed_color", "Button", INK)
	th.set_color("font_focus_color", "Button", INK)
	th.set_color("font_disabled_color", "Button", Color("#9AA0A6"))
	# Primary variation.
	th.set_type_variation("PrimaryButton", "Button")
	th.set_stylebox("normal", "PrimaryButton", flat(Color("#1166C4"), Color("#1166C4"), 1, 12))
	th.set_stylebox("hover", "PrimaryButton", flat(Color("#0A53AC"), Color("#0A53AC"), 1, 12))
	th.set_stylebox("pressed", "PrimaryButton", flat(Color("#133D76"), INK, 1, 12))
	th.set_stylebox("focus", "PrimaryButton", flat(Color.TRANSPARENT, GOLD, 2, 12))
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
	th.set_stylebox("hover", "ChipButton", flat(Color("#DBEFFB"), INK, 2, 16, 14, 7))
	th.set_stylebox("pressed", "ChipButton", flat(Color("#C6E2F5"), INK, 2, 16, 14, 7))
	th.set_stylebox("focus", "ChipButton", flat(Color.TRANSPARENT, GOLD, 2, 16, 14, 7))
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
	track.bg_color = Color("#C9DCEB")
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
	var card := flat(PAPER_LIGHT, GRID_LINE, 1, 10, 16, 12)
	card.shadow_offset = Vector2(0, 3)
	card.shadow_size = 1
	card.shadow_color = Color(INK, 0.12)
	th.set_stylebox("panel", "Card", card)
	th.set_type_variation("SoftCard", "PanelContainer")
	th.set_stylebox("panel", "SoftCard", flat(PAPER_LIGHT, LINE, 1, 9, 14, 10))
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
	b.mouse_default_cursor_shape = Control.CURSOR_POINTING_HAND
	b.custom_minimum_size = Vector2(0, min_height)
	if variation != "":
		b.theme_type_variation = variation
	return b

# Night paper keeps the physical sheet, ink diagrams and flight markings legible.
const NIGHT := Color("#111F33")
const NIGHT_CARD := Color("#1D324C")
const NIGHT_RULE := Color("#39526C")
const NIGHT_TEXT := Color("#EFF5FA")
const NIGHT_NOTE := Color("#B6C9DA")

static func night_text(c: Color) -> Color:
	if c == PENCIL:
		return NIGHT_NOTE
	if c == GOLD.darkened(0.38):
		return Color("#FFD773")
	if c == GRASS.darkened(0.25):
		return Color("#A5D99B")
	if c.r > c.b:
		return Color("#FF9C81")
	return NIGHT_TEXT

static func night_theme() -> Theme:
	var th := make_theme()
	th.set_color("font_color", "Label", NIGHT_TEXT)
	for type in ["Button", "ChipButton", "PrimaryButton", "AccentButton", "Card", "SoftCard", "HSlider"]:
		var primary: bool = type == "PrimaryButton"
		for key in th.get_stylebox_list(type):
			var box := th.get_stylebox(key, type) as StyleBoxFlat
			if type == "HSlider":
				box.bg_color = NIGHT_RULE if key == "slider" else SKY
				continue
			box.bg_color = NIGHT_CARD
			box.border_color = NIGHT_RULE
			box.shadow_color = Color(NIGHT, 0.75)
			if key == "hover" or key == "pressed":
				box.bg_color = NIGHT_RULE
			if primary or (type == "ChipButton" and key == "pressed"):
				box.bg_color = SKY_HI if key == "hover" else SKY
				box.border_color = box.bg_color
			if key == "disabled":
				box.bg_color = NIGHT
			if type == "AccentButton":
				box.border_color = MARK_RED
			if key == "focus":
				box.bg_color = Color.TRANSPARENT
				box.border_color = GOLD
		for key in th.get_color_list(type):
			var fg := NIGHT if primary else NIGHT_TEXT
			if type == "AccentButton":
				fg = night_text(MARK_RED)
			if type == "ChipButton" and "pressed" in key:
				fg = NIGHT
			if "disabled" in key:
				fg = NIGHT_NOTE
			th.set_color(key, type, fg)
	return th

static var _bold: Font

static func bold_font() -> Font:
	if not _bold:
		var f := SystemFont.new()
		f.font_names = PackedStringArray(["PingFang SC", "Helvetica Neue", "Microsoft YaHei", "Noto Sans SC"])
		f.font_weight = 650
		_bold = f
	return _bold
