extends Node3D
## 一纸冲天 FoldFly — native macOS desktop entry (Godot 4.8 scene layer).
##
## The scene owns only presentation and input. Every fold layer, folded 3D
## mesh, flight trajectory, score, digest and persistence rule comes from the
## Go kernel through the FoldFlyBridge GDExtension (schema 4). Screen flow:
##   home (hangar) -> paper & material -> fold steps (2D layers) ->
##   complete real mesh -> launch params -> flight playback -> result -> history
## Playback interpolates authoritative samples for display only; pausing or
## frame rate cannot alter scores. Persistence goes through the Go
## desktopstore bridge (OS flock/LockFileEx lock, verified atomic commit,
## backup recovery) inside the session transaction (user:// by default,
## FOLDFLY_SAVE_DIR for isolated tests).

const Tokens = preload("res://scripts/theme_tokens.gd")
const PaperCanvas = preload("res://scripts/paper_canvas.gd")
const FlightView3D = preload("res://scripts/flight_view_3d.gd")
const Sketch = preload("res://scripts/plane_sketch.gd")
const ChargePad = preload("res://scripts/charge_pad.gd")
const StorePolicy = preload("res://scripts/store_policy.gd")
const UiRules = preload("res://scripts/ui_rules.gd")

const BRIDGE_VERSION := "foldfly-bridge/v7"
const PLAY_SPEEDS := [1.0, 2.0, 4.0]
const AUTO_STEP_SECONDS := 0.95
const FOLD_ANIM_SECONDS := 0.8

# Plane gallery copy (history/story from docs/REFERENCES.md; UI text only).
const PLANE_NOTES := {
	"dart": {"tag": "入门折序 · 6 步", "story": "最经典的尖头纸飞机：六步折出细长机头，投掷角度与力度直接决定滑翔距离。"},
	"suzanne": {"tag": "距离里程碑 69.14 m · 2012", "story": "John Collins 设计，Joe Ayoob 于 2012 年掷出 69.14 m；宽翼滑翔，100 gsm A4 更合适。"},
	"mach5": {"tag": "距离里程碑 88.31 m · 2022", "story": "Boeing 工程师团队耗时约 500 小时设计，灵感来自 NASA X-43A；A4 100 gsm、约 40° 大力投掷。"},
	"skyking": {"tag": "滞空里程碑 27.9 s · 2009", "story": "户田拓夫 Sky King：折法极简、极吃投掷技巧，80 gsm 轻抛爬升借上升气流。"},
	"nakamura": {"tag": "锁机头 · 8 步", "story": "Nakamura Lock：机头锁定结构增加前缘配重与整体刚性，折序紧凑。"},
	"zerofighter": {"tag": "滞空里程碑 29.2 s · 2010", "story": "户田拓夫 2010 年以 Zero Fighter 创造 29.2 s 滞空纪录（本作为工程近似折序）。"},
	"blackburn": {"tag": "滑翔机 · 8 步", "story": "Ken Blackburn 风格滑翔机：宽弦机身与平直机翼，追求稳定低速滑翔。"},
}

var bridge: Object
var catalog := {}
var state := {}
var _session_meta := {}
var _planes_by_id := {}
var _papers_by_id := {}
var _grades_by_id := {}

var _root: Control
var _panels := {}
var _current_screen := ""
var _error := ""
var _status_text := ""
var _status_tone := "info"
var _state_notice := ""
var _state_notice_tone := "info"
var _save_warning := ""
var _store_notice := ""
var _store_notice_tone := "info"
var _store_backend := ""

# geometry sync caches
var _fold_layers_report := {}
var _launch_mesh_key := ""
var _fold_mesh_key := ""

# playback
var _play_rows := PackedFloat64Array()
var _play_revision := ""
var _play_duration := 0.0
var _play_time := 0.0
var _playing := false
var _play_speed := 1.0
var _play_active := false
var _settling := false
var _updating_slider := false
var _flight_title := ""

# auto fold + fold animation + drag
var _auto_running := false
var _auto_timer: Timer
var _fold_anim_frames: Array = []
var _fold_anim_t := -1.0
var _fold_dragging := false
var _reduce_motion := false

# history clear confirmation + lock state
var _clear_history_armed := false
var _read_only := false
var _lock_warning := ""
var _save_count := 0
var _persist_frozen := false
var _persistence := {}
var _frozen_meta_key := ""
var _daily_plane_buttons: Array = []

# named node references
var _notice_label: Label
const Instruments = preload("res://scripts/flight_instruments.gd")
var _sheets: Instruments.Sheets
var _chart: Instruments.Altitude
var _wind_dial: Instruments.Wind
const Feedback = preload("res://scripts/ink_feedback.gd")
const Island = preload("res://scripts/ink_island.gd")
const Motion = preload("res://scripts/paper_motion.gd")
const Hangar = preload("res://scripts/hangar_view.gd")
var _island: Island
var _motion: Motion
var _hangar: Hangar
var _night := false
var _theme_button: Button
var _motion_button: Button
var _backdrop: ColorRect
var _readonly_badge: Label
var _frozen_badge: Label
var _reload_store_button: Button
var _accept_store_button: Button
var _restore_backup_button: Button
var _store_choice_armed := ""
var _home_button: Button
var _history_button: Button
var _fold_canvas
var _fold_mesh_view
var _launch_view
var _flight_view
var _fold_title: Label
var _fold_desc: Label
var _fold_progress: Label
var _fold_prev: Button
var _fold_next: Button
var _fold_undo: Button
var _fold_redo: Button
var _fold_motion: Button
var _fold_target_hint: Label
var _fold_auto: Button
var _fold_reset: Button
var _to_launch: Button
var _back_to_paper: Button
var _draft_banner: PanelContainer
var _draft_label: Label
var _draft_resume: Button
var _draft_discard: Button
var _plane_grid: GridContainer
var _paper_buttons := {}
var _weight_buttons := {}
var _grade_buttons := {}
var _paper_title: Label
var _weight_hint: Label
var _grade_hint: Label
var _material_label: Label
var _sheet_summary: Label
var _begin_fold: Button
var _back_from_paper: Button
var _launch_title: Label
var _launch_meta: Label
var _back_to_fold: Button
var _sliders := {}
var _slider_values := {}
var _throw_button: Button
var _charge_pad
var _preview_label: Label
var _trim_sliders := {}
var _trim_values := {}
var _charge_last := {}
var _flight_status: Label
var _flight_time: Label
var _flight_distance: Label
var _flight_height: Label
var _flight_speed: Label
var _pause_button: Button
var _replay_button: Button
var _speed_button: Button
var _playback_slider: HSlider
var _skip_button: Button
var _cancel_flight_button: Button
var _result_title: Label
var _result_meta: Label
var _result_distance: Label
var _result_duration: Label
var _result_height: Label
var _result_drift: Label
var _result_challenge_distance: Label
var _result_challenge_duration: Label
var _result_aero: Label
var _play_again_button: Button
var _replay_last_button: Button
var _home_from_result: Button
var _history_from_result: Button
var _history_list: VBoxContainer
var _history_empty: Label
var _history_count: Label
var _clear_history_button: Button
var _back_from_history: Button
var _daily_entry_card: PanelContainer
var _daily_entry_label: Label
var _daily_entry_button: Button
var _back_from_daily: Button
var _daily_refresh_button: Button
var _daily_date_label: Label
var _daily_event_label: Label
var _daily_rule_label: Label
var _daily_target_label: Label
var _daily_wind_label: Label
var _daily_best_label: Label
var _daily_corrupt_label: Label
var _daily_locked_note: Label
var _launch_daily_hint: Label
var _result_daily_box: VBoxContainer
var _result_daily_score: Label
var _result_daily_best: Label
var _result_daily_meta: Label
var _back_to_daily_button: Button

func _ready() -> void:
	get_window().title = "一纸冲天 FoldFly"
	get_window().min_size = Vector2i(960, 620)
	var ready_ok := ClassDB.class_exists("FoldFlyBridge")
	print("FoldFly desktop boot, bridge=", ready_ok, " field=outdoor")
	if not ready_ok:
		var fallback_layer := CanvasLayer.new()
		fallback_layer.name = "BridgeMissingFallback"
		add_child(fallback_layer)
		var fallback_lbl := Label.new()
		fallback_lbl.name = "BridgeMissingLabel"
		fallback_lbl.text = "FoldFly 无法加载 Go 内核桥（FoldFlyBridge 不可用）。请重新构建/安装完整应用。"
		fallback_lbl.set_anchors_and_offsets_preset(Control.PRESET_CENTER)
		fallback_layer.add_child(fallback_lbl)
		return
	_reduce_motion = OS.get_environment("FOLDFLY_REDUCE_MOTION") == "1"
	bridge = ClassDB.instantiate("FoldFlyBridge")
	if bridge == null or not bridge.has_method("ping") or not bridge.has_method("catalog") or not bridge.has_method("i18n_catalog") or not bridge.has_method("store_open") or not bridge.has_method("session_new"):
		var err_layer := CanvasLayer.new()
		err_layer.name = "BridgeMissingFallback"
		add_child(err_layer)
		var err_lbl := Label.new()
		err_lbl.name = "BridgeMissingLabel"
		err_lbl.text = "FoldFly 内核桥契约不完整或实例化失败，已拒绝启动。"
		err_lbl.set_anchors_and_offsets_preset(Control.PRESET_CENTER)
		err_layer.add_child(err_lbl)
		# 009-1 #1: never leak the instantiated bridge on a rejected startup.
		if bridge != null and is_instance_valid(bridge):
			bridge.free()
		bridge = null
		return
	var got_ver := str(bridge.ping())
	if got_ver != BRIDGE_VERSION:
		var ver_layer := CanvasLayer.new()
		ver_layer.name = "BridgeMissingFallback"
		add_child(ver_layer)
		var ver_lbl := Label.new()
		ver_lbl.name = "BridgeMissingLabel"
		ver_lbl.text = "FoldFly 内核桥版本不匹配（得到 %s，需要 %s），已拒绝加载存档。" % [got_ver, BRIDGE_VERSION]
		ver_lbl.set_anchors_and_offsets_preset(Control.PRESET_CENTER)
		ver_layer.add_child(ver_lbl)
		if bridge != null and is_instance_valid(bridge):
			bridge.free()
		bridge = null
		return
	bridge.name = "Bridge"
	add_child(bridge)
	_load_catalog()
	_build_ui()
	_init_session()
	_auto_timer = Timer.new()
	_auto_timer.wait_time = AUTO_STEP_SECONDS
	_auto_timer.one_shot = false
	_auto_timer.timeout.connect(_on_auto_tick)
	add_child(_auto_timer)
	if OS.get_environment("FOLDFLY_BRIDGE_PROBE") == "1":
		_probe_bridge()

func _notification(what: int) -> void:
	if what == NOTIFICATION_WM_WINDOW_FOCUS_OUT or what == NOTIFICATION_APPLICATION_FOCUS_OUT:
		# Cancel in-progress drags on focus loss so macOS never leaves stuck
		# pointer/charge states when switching windows or Mission Control (U01).
		_fold_dragging = false
		if _fold_canvas != null and _fold_canvas.has_method("cancel_drag"):
			_fold_canvas.cancel_drag()
		if _fold_mesh_view != null and _fold_mesh_view.has_method("cancel_drag"):
			_fold_mesh_view.cancel_drag()
		if _launch_view != null and _launch_view.has_method("cancel_drag"):
			_launch_view.cancel_drag()
		if _flight_view != null and _flight_view.has_method("cancel_drag"):
			_flight_view.cancel_drag()
		if _charge_pad != null and _charge_pad.has_method("reset_state"):
			_charge_pad.reset_state()

func _exit_tree() -> void:
	if _auto_timer != null:
		_auto_timer.stop()
	if bridge != null and bridge.has_method("store_close"):
		bridge.store_close()

func _load_catalog() -> void:
	catalog = _json(str(bridge.catalog()))
	if catalog.is_empty() or not catalog.has("planes") or typeof(catalog.get("planes", null)) != TYPE_ARRAY:
		# 009-1 #4: never blank _error when the catalog payload carries "" / null.
		var cat_err = catalog.get("error", null)
		_error = str(cat_err) if (typeof(cat_err) == TYPE_STRING and str(cat_err) != "") else "目录加载失败（格式无效或为空）"
	for key in ["planes", "papers", "grades"]:
		var arr = catalog.get(key, [])
		if typeof(arr) != TYPE_ARRAY:
			continue
		for item in arr:
			if typeof(item) != TYPE_DICTIONARY:
				continue
			var id := str(item.get("id", ""))
			if id == "":
				continue
			if key == "planes":
				_planes_by_id[id] = item
			elif key == "papers":
				_papers_by_id[id] = item
			else:
				_grades_by_id[id] = item

func _save_dir() -> String:
	var env_dir := OS.get_environment("FOLDFLY_SAVE_DIR")
	if env_dir != "":
		return env_dir
	return OS.get_user_data_dir()

func _init_session() -> void:
	_persist_frozen = false
	_persistence = {}
	_store_choice_armed = ""
	_frozen_meta_key = ""
	var opened := _json(str(bridge.store_open(_save_dir())))
	var raw_ok = opened.get("ok", null)
	var raw_locked = opened.get("locked", null)
	var raw_ro = opened.get("read_only", null)
	var opened_bool_ok: bool = typeof(raw_ok) == TYPE_BOOL and typeof(raw_locked) == TYPE_BOOL and (not opened.has("read_only") or typeof(raw_ro) == TYPE_BOOL)
	var opened_ok: bool = opened_bool_ok and raw_ok == true
	var locked: bool = opened_bool_ok and raw_locked == true
	var opened_ro: bool = (typeof(raw_ro) != TYPE_BOOL) or (raw_ro == true)
	_read_only = (not locked) or opened_ro or (not opened_ok)
	var open_lock_raw = opened.get("lock_error", null)
	_lock_warning = str(open_lock_raw) if typeof(open_lock_raw) == TYPE_STRING else ""
	if not opened_bool_ok:
		var type_why := "store_open 返回字段类型无效，已强制只读保护"
		_lock_warning = type_why if _lock_warning == "" else _lock_warning + "；" + type_why
	if not opened.has("read_only"):
		# 009-1 #2: a missing read_only key forces read-only; say so instead of
		# silently latching the fail-closed state with no warning entry.
		var ro_why := "store_open 未返回 read_only 字段，已按只读保护"
		_lock_warning = ro_why if _lock_warning == "" else _lock_warning + "；" + ro_why
	if not opened_ok:
		var why := "存档读取无效或路径异常，当前仅只读查看，禁止写入"
		var notice := str(opened.get("notice", ""))
		if notice != "":
			why += "（" + notice + "）"
		_lock_warning = why if _lock_warning == "" else _lock_warning + "；" + why
	_store_backend = str(opened.get("backend", ""))
	_store_notice = str(opened.get("notice", ""))
	_store_notice_tone = str(opened.get("notice_tone", "info"))
	var raw_entries = opened.get("entries", null)
	if opened_ok and typeof(raw_entries) != TYPE_DICTIONARY:
		opened_ok = false
		_read_only = true
		var bad_why := "store_open 返回了畸形 entries，已强制只读保护"
		_lock_warning = bad_why if _lock_warning == "" else _lock_warning + "；" + bad_why
	var entries: Dictionary = raw_entries if (opened_ok and typeof(raw_entries) == TYPE_DICTIONARY) else {}
	var res := _json(str(bridge.session_new(JSON.stringify(entries))))
	# U11: session_new ok/readOnly must be real JSON booleans; a string "false"
	# or numeric 0 must never bypass read-only/frozen protection (fail-closed).
	var raw_sn_ok = res.get("ok", null)
	var raw_sn_ro = res.get("readOnly", null)
	var sn_types_ok: bool = typeof(raw_sn_ok) == TYPE_BOOL and (not res.has("readOnly") or typeof(raw_sn_ro) == TYPE_BOOL)
	if not sn_types_ok:
		_error = "session_new 返回字段类型无效，已强制只读保护"
		_read_only = true
		_persist_frozen = true
		_frozen_meta_key = "invalid-session-new"
		_render_notice()
		return
	if not bool(raw_sn_ok) or typeof(res.get("state", null)) != TYPE_DICTIONARY:
		# 009-2 #3: the freeze path records the frozen meta key like the type
		# failure path; a blank/null error still yields a readable message.
		var sn_err = res.get("error", null)
		_error = str(sn_err) if (typeof(sn_err) == TYPE_STRING and str(sn_err) != "") else "会话初始化失败"
		_read_only = true
		_persist_frozen = true
		_frozen_meta_key = "session-new-failed"
		_render_notice()
		return
	state = res.get("state", {})
	_session_meta = res
	if res.has("readOnly"):
		# Combine fail-closed: never allow session_new to clear a store_open
		# read-only latch.
		_read_only = _read_only or bool(raw_sn_ro)
	# 009-2 #1/#2: lockError/storeBackend are consumed whenever present, even if
	# readOnly is omitted, and only as real strings (never str(null) -> "<null>").
	var res_lock_raw = res.get("lockError", null)
	if typeof(res_lock_raw) == TYPE_STRING and str(res_lock_raw) != "":
		_lock_warning = res_lock_raw if _lock_warning == "" else _lock_warning + "；" + str(res_lock_raw)
	var res_backend_raw = res.get("storeBackend", null)
	if typeof(res_backend_raw) == TYPE_STRING and str(res_backend_raw) != "":
		_store_backend = str(res_backend_raw)
	_apply_persistence(res)
	_apply_state(false)
	_render_notice()

# =========================================================================
# UI construction
# =========================================================================

func _mk_lbl(node_name: String, text: String, size: int = 16, color: Color = Tokens.INK, mono: bool = false, wrap: bool = true) -> Label:
	var l: Label = Tokens.label(text, size, color, mono)
	l.name = node_name
	l.set_meta("day_color", color)
	if _night:
		l.add_theme_color_override("font_color", Tokens.night_text(color))
	if size >= 19 and not mono:
		l.add_theme_font_override("font", Tokens.bold_font())
	if not wrap:
		l.autowrap_mode = TextServer.AUTOWRAP_OFF
	return l

func _mk_btn(node_name: String, text: String, variation: String = "") -> Button:
	var b: Button = Tokens.button(text, variation)
	b.name = node_name
	var fx := Feedback.new()
	fx.name = "InkFeedback"
	fx.reduced = _reduce_motion
	b.add_child(fx)
	return b

func _vbox(node_name: String = "", sep: int = 10) -> VBoxContainer:
	var v := VBoxContainer.new()
	if node_name != "":
		v.name = node_name
	v.add_theme_constant_override("separation", sep)
	return v

func _hbox(node_name: String = "", sep: int = 10) -> HBoxContainer:
	var h := HBoxContainer.new()
	if node_name != "":
		h.name = node_name
	h.add_theme_constant_override("separation", sep)
	return h

func _spacer() -> Control:
	var c := Control.new()
	c.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	c.mouse_filter = Control.MOUSE_FILTER_IGNORE
	return c

func _panel(node_name: String, variation: String = "SoftCard") -> PanelContainer:
	var p := PanelContainer.new()
	p.name = node_name
	p.theme_type_variation = variation
	return p

func _build_ui() -> void:
	var layer := CanvasLayer.new()
	layer.name = "UI"
	add_child(layer)
	_root = Control.new()
	_root.name = "Root"
	_root.theme = Tokens.make_theme()
	_root.set_anchors_and_offsets_preset(Control.PRESET_FULL_RECT)
	layer.add_child(_root)
	_backdrop = ColorRect.new()
	_backdrop.color = Tokens.PAPER
	_backdrop.mouse_filter = Control.MOUSE_FILTER_IGNORE
	_backdrop.set_anchors_and_offsets_preset(Control.PRESET_FULL_RECT)
	_root.add_child(_backdrop)
	var margin := MarginContainer.new()
	margin.name = "PageMargin"
	margin.set_anchors_and_offsets_preset(Control.PRESET_FULL_RECT)
	margin.add_theme_constant_override("margin_left", 26)
	margin.add_theme_constant_override("margin_right", 26)
	margin.add_theme_constant_override("margin_top", 14)
	margin.add_theme_constant_override("margin_bottom", 10)
	_root.add_child(margin)
	var page := _vbox("Page", 10)
	margin.add_child(page)
	page.add_child(_build_topbar())
	var host := Control.new()
	host.name = "PanelHost"
	host.size_flags_vertical = Control.SIZE_EXPAND_FILL
	host.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	page.add_child(host)
	_panels["home"] = _build_home_panel()
	_panels["paper"] = _build_paper_panel()
	_panels["fold"] = _build_fold_panel()
	_panels["launch"] = _build_launch_panel()
	_panels["flight"] = _build_flight_panel()
	_panels["result"] = _build_result_panel()
	_panels["history"] = _build_history_panel()
	_panels["daily"] = _build_daily_panel()
	for key in _panels:
		var p: Control = _panels[key]
		host.add_child(p)
		p.set_anchors_and_offsets_preset(Control.PRESET_FULL_RECT)
		p.visible = false
	var notice_row := _hbox("NoticeRow", 10)
	_notice_label = _mk_lbl("NoticeLabel", "", 14, Tokens.PENCIL, false, false)
	_notice_label.custom_minimum_size = Vector2(0, 22)
	_notice_label.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	_notice_label.clip_text = true
	_notice_label.text_overrun_behavior = TextServer.OVERRUN_TRIM_ELLIPSIS
	notice_row.add_child(_notice_label)
	_reload_store_button = _mk_btn("ReloadStoreButton", "核对摘要并解除冻结")
	_reload_store_button.pressed.connect(_on_reload_store)
	_reload_store_button.visible = false
	notice_row.add_child(_reload_store_button)
	_accept_store_button = _mk_btn("AcceptCurrentStoreButton", "接受当前主档")
	_accept_store_button.pressed.connect(_on_accept_store)
	_accept_store_button.visible = false
	notice_row.add_child(_accept_store_button)
	_restore_backup_button = _mk_btn("RestoreBackupStoreButton", "恢复已验证备份")
	_restore_backup_button.pressed.connect(_on_restore_backup)
	_restore_backup_button.visible = false
	notice_row.add_child(_restore_backup_button)
	page.add_child(notice_row)
	_motion = Motion.new()
	_motion.reduced = _reduce_motion
	_root.add_child(_motion)

func _build_topbar() -> Control:
	var bar := _hbox("TopBar", 12)
	var brand := _mk_lbl("BrandTitle", "FoldFly", 29, Tokens.INK, false, false)
	brand.add_theme_font_override("font", Tokens.bold_font())
	bar.add_child(brand)
	bar.add_child(_mk_lbl("Stamp", "一纸冲天", 16, Tokens.PENCIL, false, false))
	bar.add_child(_spacer())
	_island = Island.new()
	bar.add_child(_island)
	bar.add_child(_spacer())
	_motion_button = _mk_btn("MotionButton", "动效：关" if _reduce_motion else "动效：开")
	_motion_button.tooltip_text = "切换界面动效和折纸动画"
	_motion_button.pressed.connect(_on_fold_motion)
	bar.add_child(_motion_button)
	_theme_button = _mk_btn("ThemeButton", "夜间")
	_theme_button.tooltip_text = "切换日间与夜间主题"
	_theme_button.pressed.connect(_switch_theme)
	bar.add_child(_theme_button)
	_readonly_badge = _mk_lbl("ReadOnlyBadge", "只读", 13, Tokens.MARK_RED, true, false)
	_readonly_badge.visible = false
	_readonly_badge.size_flags_vertical = Control.SIZE_SHRINK_CENTER
	bar.add_child(_readonly_badge)
	_frozen_badge = _mk_lbl("FrozenBadge", "写入冻结", 13, Tokens.MARK_RED, true, false)
	_frozen_badge.visible = false
	_frozen_badge.size_flags_vertical = Control.SIZE_SHRINK_CENTER
	bar.add_child(_frozen_badge)
	_history_button = _mk_btn("HistoryButton", "飞行记录")
	_history_button.pressed.connect(_on_top_history)
	bar.add_child(_history_button)
	_home_button = _mk_btn("HomeButton", "返回机库")
	_home_button.pressed.connect(_on_top_home)
	bar.add_child(_home_button)
	return bar

func _build_home_panel() -> Control:
	var v := _vbox("HomePanel", 10)
	var panorama := Control.new()
	panorama.name = "Panorama"
	panorama.size_flags_vertical = Control.SIZE_EXPAND_FILL
	panorama.custom_minimum_size.y = 202
	panorama.clip_contents = true
	v.add_child(panorama)
	_hangar = Hangar.new()
	_hangar.reduced = _reduce_motion
	panorama.add_child(_hangar)
	_hangar.set_anchors_and_offsets_preset(Control.PRESET_FULL_RECT)
	var welcome := _vbox("Welcome", 8)
	welcome.set_anchors_and_offsets_preset(Control.PRESET_CENTER_LEFT)
	welcome.position = Vector2(42, -83)
	panorama.add_child(welcome)
	var heading := Tokens.label("一纸冲天", 50, Tokens.INK)
	heading.add_theme_font_override("font", Tokens.bold_font())
	heading.autowrap_mode = TextServer.AUTOWRAP_OFF
	welcome.add_child(heading)
	var lead := Tokens.label("选一张纸，折出你的第一条航线。", 17, Tokens.INK)
	lead.autowrap_mode = TextServer.AUTOWRAP_OFF
	welcome.add_child(lead)
	var start := _mk_btn("FirstFlightButton", "开始试飞   →", "PrimaryButton")
	start.tooltip_text = "从经典尖头机开始，选择纸张并折叠"
	start.size_flags_horizontal = Control.SIZE_SHRINK_BEGIN
	start.pressed.connect(_on_plane_pressed.bind("dart"))
	welcome.add_child(start)
	_draft_banner = _panel("DraftBanner", "SoftCard")
	var dh := _hbox("DraftRow", 10)
	_draft_label = _mk_lbl("DraftLabel", "", 14, Tokens.INK, false, false)
	_draft_label.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	dh.add_child(_draft_label)
	_draft_resume = _mk_btn("ResumeDraftButton", "继续上次折叠", "PrimaryButton")
	_draft_resume.pressed.connect(_on_resume_draft)
	dh.add_child(_draft_resume)
	_draft_discard = _mk_btn("DiscardDraftButton", "丢弃草稿", "AccentButton")
	_draft_discard.pressed.connect(_on_discard_draft)
	dh.add_child(_draft_discard)
	_draft_banner.add_child(dh)
	v.add_child(_draft_banner)
	var head := _hbox("HomeHead", 12)
	head.add_child(_mk_lbl("HomeTitle", "选择机型", 20, Tokens.INK, false, false))
	head.add_child(_mk_lbl("HomeSub", "7 款经典折法", 14, Tokens.PENCIL, false, false))
	v.add_child(head)
	_plane_grid = GridContainer.new()
	_plane_grid.name = "PlaneGrid"
	_plane_grid.columns = 7
	_plane_grid.add_theme_constant_override("h_separation", 9)
	v.add_child(_plane_grid)
	for id in ["dart", "suzanne", "mach5", "skyking", "nakamura", "zerofighter", "blackburn"]:
		var info: Dictionary = _planes_by_id.get(id, {})
		var note: Dictionary = PLANE_NOTES[id]
		var btn := _mk_btn("PlaneButton_" + id, "")
		btn.custom_minimum_size = Vector2(108, 122)
		btn.size_flags_horizontal = Control.SIZE_EXPAND_FILL
		btn.disabled = info.is_empty()
		btn.accessibility_name = str(info.get("name", id)) + " · 选纸"
		btn.tooltip_text = str(note.story)
		btn.pressed.connect(_on_plane_pressed.bind(id))
		var cv := _vbox("CardBody_" + id, 3)
		cv.mouse_filter = Control.MOUSE_FILTER_IGNORE
		btn.add_child(cv)
		cv.set_anchors_and_offsets_preset(Control.PRESET_FULL_RECT)
		cv.alignment = BoxContainer.ALIGNMENT_CENTER
		var sketch := Sketch.new(id)
		sketch.size_flags_horizontal = Control.SIZE_SHRINK_CENTER
		cv.add_child(sketch)
		var title := str(info.get("name", id)).get_slice("（", 0)
		var caption := _mk_lbl("PlaneName_" + id, title, 15, Tokens.INK, false, false)
		caption.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
		cv.add_child(caption)
		var tag := str(note.tag).replace("里程碑 ", " ").get_slice(" · 20", 0)
		var detail := _mk_lbl("PlaneTag_" + id, tag, 12, Tokens.PENCIL, false, false)
		detail.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
		cv.add_child(detail)
		_plane_grid.add_child(btn)
	_daily_entry_card = _panel("DailyEntryCard")
	var der := _hbox("DailyEntryRow", 12)
	_daily_entry_label = _mk_lbl("DailyEntryLabel", "", 14, Tokens.INK)
	_daily_entry_label.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	der.add_child(_daily_entry_label)
	_daily_entry_button = _mk_btn("DailyChallengeButton", "每日挑战 →", "PrimaryButton")
	_daily_entry_button.pressed.connect(_on_open_daily)
	der.add_child(_daily_entry_button)
	_daily_entry_card.add_child(der)
	v.add_child(_daily_entry_card)
	return v

func _build_paper_panel() -> Control:
	var v := _vbox("PaperPanel", 8)
	var head := _hbox("PaperHead", 12)
	_back_from_paper = _mk_btn("BackToHomeFromPaper", "← 返回机库")
	_back_from_paper.pressed.connect(_on_back_from_paper)
	head.add_child(_back_from_paper)
	_paper_title = _mk_lbl("PaperTitle", "选纸与材质", 24, Tokens.INK, false, false)
	_paper_title.clip_text = true
	_paper_title.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	head.add_child(_paper_title)
	head.add_child(_spacer())
	head.add_child(_mk_lbl("PaperStepHint", "① 选纸  →  ② 折纸  →  ③ 试飞", 13, Tokens.PENCIL, false, false))
	v.add_child(head)
	var body_scroll := ScrollContainer.new()
	body_scroll.name = "PaperScroll"
	body_scroll.size_flags_vertical = Control.SIZE_EXPAND_FILL
	body_scroll.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	body_scroll.horizontal_scroll_mode = ScrollContainer.SCROLL_MODE_DISABLED
	var body := _hbox("PaperBody", 16)
	body.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	body.size_flags_vertical = Control.SIZE_EXPAND_FILL
	body.add_child(body_scroll)
	var left := _vbox("PaperChoices", 6)
	left.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	left.add_child(_mk_lbl("PaperSpecLabel", "纸张规格", 16, Tokens.INK))
	var pgrid := GridContainer.new()
	pgrid.name = "PaperGrid"
	pgrid.columns = 4
	pgrid.add_theme_constant_override("h_separation", 8)
	pgrid.add_theme_constant_override("v_separation", 8)
	var paper_order := ["a4", "letter", "square", "a5", "b5", "a3", "a6"]
	for id in paper_order:
		var p: Dictionary = _papers_by_id.get(id, {})
		var mm := "%.0f × %.0f cm" % [float(p.get("width", 0.0)) * 100.0, float(p.get("height", 0.0)) * 100.0]
		var btn := _mk_btn("PaperButton_" + id, str(p.get("name", id)) + "  " + mm)
		btn.theme_type_variation = "ChipButton"
		btn.toggle_mode = true
		if p.is_empty():
			# 009-2 #4: a partial catalog never offers a selectable 0 × 0 cm paper.
			btn.text = "无可用纸张"
			btn.disabled = true
		btn.pressed.connect(_on_paper_pressed.bind(id))
		_paper_buttons[id] = btn
		pgrid.add_child(btn)
	left.add_child(pgrid)
	left.add_child(_mk_lbl("WeightLabel", "纸重（gsm）", 16, Tokens.INK))
	var wh := _hbox("WeightRow", 8)
	for w in [70, 80, 100]:
		var btn := _mk_btn("WeightButton_" + str(w), str(w) + " gsm")
		btn.theme_type_variation = "ChipButton"
		btn.toggle_mode = true
		btn.custom_minimum_size = Vector2(110, 44)
		btn.pressed.connect(_on_weight_pressed.bind(float(w)))
		_weight_buttons[w] = btn
		wh.add_child(btn)
	left.add_child(wh)
	_weight_hint = _mk_lbl("WeightHint", "", 13, Tokens.PENCIL)
	left.add_child(_weight_hint)
	left.add_child(_mk_lbl("GradeLabel", "纸材质", 16, Tokens.INK))
	var ggrid := GridContainer.new()
	ggrid.name = "GradeGrid"
	ggrid.columns = 4
	ggrid.add_theme_constant_override("h_separation", 8)
	ggrid.add_theme_constant_override("v_separation", 8)
	var grade_order := ["copy", "laser", "coated", "origami", "news", "kraft", "writing", "tissue"]
	for gid in grade_order:
		var g: Dictionary = _grades_by_id.get(gid, {})
		var btn := _mk_btn("GradeButton_" + gid, str(g.get("name", gid)))
		btn.theme_type_variation = "ChipButton"
		btn.toggle_mode = true
		if g.is_empty():
			btn.text = "无可用材质"
			btn.disabled = true
		btn.pressed.connect(_on_grade_pressed.bind(gid))
		_grade_buttons[gid] = btn
		ggrid.add_child(btn)
	left.add_child(ggrid)
	_grade_hint = _mk_lbl("GradeHint", "", 13, Tokens.PENCIL)
	left.add_child(_grade_hint)
	_material_label = _mk_lbl("MaterialLabel", "", 13, Tokens.INK, true)
	_material_label.custom_minimum_size = Vector2(0, 44)
	left.add_child(_material_label)
	left.add_child(_spacer())
	var actions := _hbox("PaperActions", 12)
	_begin_fold = _mk_btn("BeginFoldButton", "开始折纸 →", "PrimaryButton")
	_begin_fold.custom_minimum_size = Vector2(190, 46)
	_begin_fold.pressed.connect(_on_begin_fold)
	actions.add_child(_begin_fold)
	actions.add_child(_mk_lbl("PaperSaveHint", "折纸进度会自动保存为草稿", 12, Tokens.PENCIL, false, false))
	body_scroll.add_child(left)
	var side := _panel("PaperPreviewCard", "SoftCard")
	side.custom_minimum_size = Vector2(280, 0)
	var sv := _vbox("PaperPreviewBody", 8)
	sv.add_child(_mk_lbl("SheetPreviewLabel", "当前纸张", 15, Tokens.INK))
	_sheet_summary = _mk_lbl("SheetSummary", "", 26, Tokens.INK, true)
	sv.add_child(_sheet_summary)
	_sheets = Instruments.Sheets.new()
	_sheets.name = "SheetStack"
	_sheets.size_flags_vertical = Control.SIZE_EXPAND_FILL
	_sheets.custom_minimum_size.y = 164
	sv.add_child(_sheets)
	sv.add_child(_mk_lbl("SheetNote", "纸张尺寸和克重会影响机身重量与翼载荷。", 12, Tokens.PENCIL))
	sv.add_child(_mk_lbl("SheetLegend", "谷折：墨蓝虚线　山折：朱红点线", 12, Tokens.PENCIL))
	side.add_child(sv)
	body.add_child(side)
	v.add_child(body)
	v.add_child(actions)
	body_scroll.resized.connect(func():
		var compact := body_scroll.size.x < 710
		pgrid.columns = 3 if compact else 4
		ggrid.columns = 3 if compact else 4
	)
	return v

func _build_fold_panel() -> Control:
	var v := _vbox("FoldPanel", 8)
	var head := _hbox("FoldHead", 12)
	_back_to_paper = _mk_btn("BackToPaperButton", "← 返回选纸")
	_back_to_paper.pressed.connect(func(): _act({"type": "back_to_paper"}))
	head.add_child(_back_to_paper)
	var titles := _vbox("FoldTitles", 2)
	titles.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	_fold_title = _mk_lbl("FoldStepTitle", "", 22, Tokens.INK, false, false)
	_fold_title.clip_text = true
	_fold_desc = _mk_lbl("FoldStepDesc", "", 14, Tokens.PENCIL)
	titles.add_child(_fold_title)
	titles.add_child(_fold_desc)
	head.add_child(titles)
	_fold_progress = _mk_lbl("FoldProgress", "", 15, Tokens.INK, true, false)
	_fold_progress.size_flags_vertical = Control.SIZE_SHRINK_CENTER
	head.add_child(_fold_progress)
	v.add_child(head)
	var host := _panel("FoldStage", "SoftCard")
	host.size_flags_vertical = Control.SIZE_EXPAND_FILL
	var stack := Control.new()
	stack.name = "FoldStageStack"
	stack.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	stack.size_flags_vertical = Control.SIZE_EXPAND_FILL
	_fold_canvas = PaperCanvas.new()
	_fold_canvas.name = "FoldCanvas"
	stack.add_child(_fold_canvas)
	_fold_canvas.set_anchors_and_offsets_preset(Control.PRESET_FULL_RECT)
	_fold_mesh_view = FlightView3D.new()
	_fold_mesh_view.name = "FoldMeshPreview"
	# 009-3 #2: hidden until the fold completes, so it never covers or eats
	# pointer input meant for the 2D canvas before the first frame.
	_fold_mesh_view.visible = false
	_fold_mesh_view.mouse_filter = Control.MOUSE_FILTER_IGNORE
	stack.add_child(_fold_mesh_view)
	_fold_mesh_view.set_anchors_and_offsets_preset(Control.PRESET_FULL_RECT)
	_fold_canvas.drag_started.connect(_on_fold_drag_started)
	_fold_canvas.drag_ended.connect(_on_fold_drag_ended)
	_fold_canvas.drag_cancelled.connect(_on_fold_drag_cancelled)
	host.add_child(stack)
	v.add_child(host)
	_fold_target_hint = _mk_lbl("FoldTargetHint", "", 13, Tokens.GOLD.darkened(0.38), false, false)
	_fold_target_hint.clip_text = true
	v.add_child(_fold_target_hint)
	var controls := _hbox("FoldControls", 10)
	_fold_undo = _mk_btn("FoldUndoButton", "↶ 撤销")
	_fold_undo.pressed.connect(_on_fold_undo)
	controls.add_child(_fold_undo)
	_fold_redo = _mk_btn("FoldRedoButton", "↷ 重做")
	_fold_redo.pressed.connect(_on_fold_redo)
	controls.add_child(_fold_redo)
	_fold_prev = _mk_btn("FoldPrevButton", "← 上一步")
	_fold_prev.pressed.connect(_on_fold_prev)
	controls.add_child(_fold_prev)
	_fold_next = _mk_btn("FoldNextButton", "下一步 →", "PrimaryButton")
	_fold_next.pressed.connect(_on_fold_next)
	controls.add_child(_fold_next)
	_fold_auto = _mk_btn("FoldAutoButton", "自动演示")
	_fold_auto.pressed.connect(_on_fold_auto)
	controls.add_child(_fold_auto)
	_fold_reset = _mk_btn("FoldResetButton", "重置", "AccentButton")
	_fold_reset.pressed.connect(_on_fold_reset)
	controls.add_child(_fold_reset)
	_fold_motion = _mk_btn("FoldMotionButton", "动画：开")
	_fold_motion.pressed.connect(_on_fold_motion)
	controls.add_child(_fold_motion)
	controls.add_child(_spacer())
	_to_launch = _mk_btn("ToLaunchButton", "完成折纸 · 去发射台 →", "PrimaryButton")
	_to_launch.pressed.connect(_on_to_launch)
	controls.add_child(_to_launch)
	v.add_child(controls)
	v.add_child(_mk_lbl("FoldLegend", "将蓝圈拖到金色落点，偏差会影响折痕。也可用方向键逐步折叠，或按空格自动演示。", 12, Tokens.PENCIL))
	return v

func _build_launch_panel() -> Control:
	var v := _vbox("LaunchPanel", 8)
	var head := _hbox("LaunchHead", 12)
	_back_to_fold = _mk_btn("BackToFoldButton", "← 返回折纸")
	_back_to_fold.pressed.connect(func(): _act({"type": "back_to_fold"}))
	head.add_child(_back_to_fold)
	_launch_title = _mk_lbl("LaunchTitle", "", 22, Tokens.INK, false, false)
	_launch_title.clip_text = true
	# 009-3 #1: clip_text labels report 0 min width; the title takes the free
	# width and the meta label keeps a real minimum so neither collapses.
	_launch_title.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	head.add_child(_launch_title)
	_launch_meta = _mk_lbl("LaunchMeta", "", 13, Tokens.PENCIL, true, false)
	_launch_meta.clip_text = true
	_launch_meta.custom_minimum_size = Vector2(140, 0)
	_launch_meta.size_flags_horizontal = Control.SIZE_SHRINK_END
	head.add_child(_launch_meta)
	v.add_child(head)
	var body := _hbox("LaunchBody", 14)
	body.size_flags_vertical = Control.SIZE_EXPAND_FILL
	var left := _vbox("LaunchLeft", 6)
	left.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	left.size_flags_vertical = Control.SIZE_EXPAND_FILL
	var stage := _panel("LaunchStage", "SoftCard")
	stage.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	stage.size_flags_vertical = Control.SIZE_EXPAND_FILL
	_launch_view = FlightView3D.new()
	_launch_view.name = "LaunchView"
	stage.add_child(_launch_view)
	left.add_child(stage)
	_preview_label = _mk_lbl("PreviewLabel", "", 13, Tokens.PENCIL, true, false)
	_preview_label.clip_text = true
	left.add_child(_preview_label)
	_charge_pad = ChargePad.new()
	_charge_pad.name = "ChargePad"
	_charge_pad.drag_updated.connect(_on_charge_updated)
	_charge_pad.drag_released.connect(_on_charge_released)
	left.add_child(_charge_pad)
	body.add_child(left)
	var side_scroll := ScrollContainer.new()
	side_scroll.name = "LaunchSideScroll"
	side_scroll.custom_minimum_size = Vector2(356, 0)
	side_scroll.size_flags_vertical = Control.SIZE_EXPAND_FILL
	side_scroll.horizontal_scroll_mode = ScrollContainer.SCROLL_MODE_DISABLED
	var side := _vbox("LaunchSide", 4)
	side.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	side_scroll.add_child(side)
	side.add_child(_mk_lbl("ThrowParamsTitle", "投掷参数", 18, Tokens.INK))
	var specs := [
		{"id": "Angle", "label": "投掷角度", "min": 0.0, "max": 75.0, "step": 1.0, "unit": "°", "default": 20.0},
		{"id": "Speed", "label": "投掷力度", "min": 6.0, "max": 28.0, "step": 1.0, "unit": " m/s", "default": 12.0},
		{"id": "Wind", "label": "风（顺风为正）", "min": -4.0, "max": 4.0, "step": 1.0, "unit": " m/s", "default": 0.0},
		{"id": "Crosswind", "label": "侧风（右为正）", "min": -4.0, "max": 4.0, "step": 1.0, "unit": " m/s", "default": 0.0},
	]
	for spec in specs:
		var row := _hbox("Row_" + str(spec["id"]), 8)
		var lab := _mk_lbl("Label_" + str(spec["id"]), str(spec["label"]), 15, Tokens.INK, false, false)
		lab.custom_minimum_size = Vector2(116, 0)
		row.add_child(lab)
		var slider := HSlider.new()
		slider.name = str(spec["id"]) + "Slider"
		slider.min_value = float(spec["min"])
		slider.max_value = float(spec["max"])
		slider.step = float(spec["step"])
		slider.size_flags_horizontal = Control.SIZE_EXPAND_FILL
		slider.custom_minimum_size = Vector2(100, 44)
		slider.value_changed.connect(_on_slider_changed.bind(str(spec["id"])))
		row.add_child(slider)
		var val := _mk_lbl("Value_" + str(spec["id"]), "", 15, Tokens.INK, true, false)
		val.custom_minimum_size = Vector2(72, 0)
		val.horizontal_alignment = HORIZONTAL_ALIGNMENT_RIGHT
		row.add_child(val)
		_sliders[str(spec["id"])] = slider
		_slider_values[str(spec["id"])] = {"label": val, "unit": str(spec["unit"])}
		# U18: initialise the value label with the default and unit right away
		# so the slider never shows an empty readout before the first update.
		slider.set_value_no_signal(float(spec.get("default", spec["min"])))
		_update_slider_label(str(spec["id"]), float(spec.get("default", spec["min"])))
		side.add_child(row)
	side.add_child(_mk_lbl("ThrowRangeHint", "角度 0–75°   ·   速度 6–28 m/s   ·   风速 ±4 m/s", 12, Tokens.PENCIL))
	_launch_daily_hint = _mk_lbl("LaunchDailyHint", "", 13, Tokens.mark_red_text(), false, true)
	_launch_daily_hint.visible = false
	side.add_child(_launch_daily_hint)
	side.add_child(_mk_lbl("TrimTitle", "机翼微调", 16, Tokens.INK))
	var trim_specs := [
		{"id": "DihedralLeft", "label": "左上反角", "min": -20.0, "max": 20.0, "step": 0.5},
		{"id": "DihedralRight", "label": "右上反角", "min": -20.0, "max": 20.0, "step": 0.5},
		{"id": "Winglet", "label": "翼尖小翼角", "min": -90.0, "max": 90.0, "step": 5.0},
		{"id": "TrailingEdge", "label": "后缘角度", "min": -10.0, "max": 10.0, "step": 0.5},
	]
	for spec in trim_specs:
		var sid: String = str(spec["id"])
		var row := _hbox("TrimRow_" + sid, 8)
		var lab := _mk_lbl("TrimLabel_" + sid, str(spec["label"]), 15, Tokens.INK, false, false)
		lab.custom_minimum_size = Vector2(116, 0)
		row.add_child(lab)
		var slider := HSlider.new()
		slider.name = "Trim" + sid + "Slider"
		slider.min_value = float(spec["min"])
		slider.max_value = float(spec["max"])
		slider.step = float(spec["step"])
		slider.size_flags_horizontal = Control.SIZE_EXPAND_FILL
		slider.custom_minimum_size = Vector2(100, 44)
		slider.value_changed.connect(_on_trim_changed.bind(sid))
		row.add_child(slider)
		var val := _mk_lbl("TrimValue_" + sid, "", 15, Tokens.INK, true, false)
		val.custom_minimum_size = Vector2(72, 0)
		val.horizontal_alignment = HORIZONTAL_ALIGNMENT_RIGHT
		row.add_child(val)
		_trim_sliders[sid] = slider
		_trim_values[sid] = val
		slider.set_value_no_signal(0.0)
		_update_trim_label(sid, 0.0)
		side.add_child(row)
	_throw_button = _mk_btn("ThrowButton", "投掷纸飞机 →", "PrimaryButton")
	_throw_button.custom_minimum_size = Vector2(0, 52)
	_throw_button.pressed.connect(_on_throw)

	side.add_child(_mk_lbl("ThrowNote", "调整机翼后，预演轨迹会随之更新。", 12, Tokens.PENCIL))
	var rail := _vbox("LaunchRail", 8)
	side_scroll.size_flags_vertical = Control.SIZE_EXPAND_FILL
	rail.add_child(side_scroll)
	rail.add_child(_throw_button)
	body.add_child(rail)
	v.add_child(body)
	return v

func _build_flight_panel() -> Control:
	var v := _vbox("FlightPanel", 8)
	var head := _hbox("FlightHead", 12)
	_flight_status = _mk_lbl("FlightStatus", "飞行中 · 观察它的姿态与轨迹", 22, Tokens.INK, false, false)
	_flight_status.clip_text = true
	_flight_status.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	head.add_child(_flight_status)
	var metrics := _hbox("FlightMetrics", 16)
	_flight_time = _mk_lbl("FlightTimeLabel", "t 0.00 s", 15, Tokens.INK, true, false)
	_flight_distance = _mk_lbl("FlightDistanceLabel", "距离 0.0 m", 15, Tokens.INK, true, false)
	_flight_height = _mk_lbl("FlightHeightLabel", "高度 1.5 m", 15, Tokens.INK, true, false)
	_flight_speed = _mk_lbl("FlightSpeedLabel", "速度 0.0 m/s", 15, Tokens.INK, true, false)
	for m in [_flight_time, _flight_distance, _flight_height, _flight_speed]:
		metrics.add_child(m)
	head.add_child(metrics)
	v.add_child(head)
	var stage := _panel("FlightStage", "SoftCard")
	stage.size_flags_vertical = Control.SIZE_EXPAND_FILL
	_flight_view = FlightView3D.new()
	_flight_view.name = "FlightView"
	stage.add_child(_flight_view)
	v.add_child(stage)
	var controls := _hbox("FlightControls", 10)
	_pause_button = _mk_btn("PauseButton", "暂停")
	_pause_button.pressed.connect(_on_pause_pressed)
	controls.add_child(_pause_button)
	_replay_button = _mk_btn("ReplayButton", "重播")
	_replay_button.pressed.connect(_on_replay_pressed)
	controls.add_child(_replay_button)
	_speed_button = _mk_btn("SpeedButton", "倍速 1×")
	_speed_button.pressed.connect(_on_speed_pressed)
	controls.add_child(_speed_button)
	_playback_slider = HSlider.new()
	_playback_slider.name = "PlaybackSlider"
	_playback_slider.min_value = 0.0
	_playback_slider.max_value = 100.0
	_playback_slider.step = 0.1
	_playback_slider.value = 0.0
	_playback_slider.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	_playback_slider.custom_minimum_size = Vector2(120, 44)
	_playback_slider.value_changed.connect(_on_playback_slider_changed)
	controls.add_child(_playback_slider)
	_skip_button = _mk_btn("SkipButton", "跳过到结果 →", "PrimaryButton")
	_skip_button.pressed.connect(_on_skip_pressed)
	controls.add_child(_skip_button)
	_cancel_flight_button = _mk_btn("CancelFlightButton", "返回发射台", "AccentButton")
	_cancel_flight_button.pressed.connect(_on_cancel_flight)
	controls.add_child(_cancel_flight_button)
	v.add_child(controls)
	v.add_child(_mk_lbl("FlightHint", "暂停、倍速或拖动进度不会改变成绩。落地前取消试飞，不记入历史。", 12, Tokens.PENCIL))
	return v

func _build_result_panel() -> Control:
	var v := _vbox("ResultPanel", 10)
	_result_title = _mk_lbl("ResultTitle", "试飞完成", 26, Tokens.INK)
	v.add_child(_result_title)
	_result_meta = _mk_lbl("ResultMeta", "", 14, Tokens.PENCIL, true)
	v.add_child(_result_meta)
	var card := _panel("ResultCard", "Card")
	var cv := _vbox("ResultCardBody", 10)
	var metrics := _hbox("ResultMetrics", 24)
	for spec in [["距离", "ResultDistance", "m"], ["滞空", "ResultDuration", "s"], ["最高高度", "ResultHeight", "m"]]:
		var col := _vbox("Metric_" + str(spec[1]), 0)
		col.size_flags_horizontal = Control.SIZE_EXPAND_FILL
		col.add_child(_mk_lbl("MetricLabel_" + str(spec[1]), str(spec[0]), 14, Tokens.PENCIL, false, false))
		var row := _hbox("MetricRow_" + str(spec[1]), 6)
		var num := _mk_lbl(str(spec[1]), "—", 40, Tokens.INK, true, false)
		row.add_child(num)
		var unit := _mk_lbl("Unit_" + str(spec[1]), str(spec[2]), 16, Tokens.PENCIL, true, false)
		unit.size_flags_vertical = Control.SIZE_SHRINK_END
		row.add_child(unit)
		col.add_child(row)
		metrics.add_child(col)
		if spec[1] == "ResultDistance":
			_result_distance = num
		elif spec[1] == "ResultDuration":
			_result_duration = num
		else:
			_result_height = num
	cv.add_child(metrics)
	cv.add_child(_mk_lbl("ChartCaption", "飞行高度随时间变化   ·   橙点为最高点", 13, Tokens.PENCIL, false, false))
	_chart = Instruments.Altitude.new()
	_chart.name = "HeightOverTime"
	_chart.custom_minimum_size.y = 94
	_chart.tooltip_text = "飞行高度随时间变化，橙点标记最高点"
	cv.add_child(_chart)
	_result_drift = _mk_lbl("ResultDrift", "", 14, Tokens.PENCIL, true)
	cv.add_child(_result_drift)
	var rule := ColorRect.new()
	rule.color = Tokens.LINE
	rule.custom_minimum_size = Vector2(0, 2)
	cv.add_child(rule)
	_result_challenge_distance = _mk_lbl("ResultChallengeDistance", "", 15, Tokens.INK)
	cv.add_child(_result_challenge_distance)
	_result_challenge_duration = _mk_lbl("ResultChallengeDuration", "", 15, Tokens.INK)
	cv.add_child(_result_challenge_duration)
	_result_daily_box = _vbox("ResultDailyBox", 4)
	_result_daily_score = _mk_lbl("ResultDailyScore", "", 18, Tokens.INK, false, true)
	_result_daily_box.add_child(_result_daily_score)
	_result_daily_best = _mk_lbl("ResultDailyBest", "", 15, Tokens.INK, false, true)
	_result_daily_box.add_child(_result_daily_best)
	_result_daily_meta = _mk_lbl("ResultDailyMeta", "", 13, Tokens.PENCIL, true)
	_result_daily_box.add_child(_result_daily_meta)
	_result_daily_box.visible = false
	cv.add_child(_result_daily_box)
	_result_aero = _mk_lbl("ResultAero", "", 13, Tokens.PENCIL, true)
	cv.add_child(_result_aero)
	card.add_child(cv)
	v.add_child(card)
	var actions := _hbox("ResultActions", 10)
	_play_again_button = _mk_btn("PlayAgainButton", "再来一次 →", "PrimaryButton")
	_play_again_button.pressed.connect(_on_play_again)
	actions.add_child(_play_again_button)
	_replay_last_button = _mk_btn("ReplayLastButton", "重播本次")
	_replay_last_button.pressed.connect(_on_replay_last)
	actions.add_child(_replay_last_button)
	_home_from_result = _mk_btn("HomeFromResultButton", "返回机库")
	_home_from_result.pressed.connect(func(): _act({"type": "back_home"}))
	actions.add_child(_home_from_result)
	_history_from_result = _mk_btn("HistoryFromResultButton", "查看飞行记录")
	_history_from_result.pressed.connect(func(): _act({"type": "open_history"}))
	actions.add_child(_history_from_result)
	_back_to_daily_button = _mk_btn("BackToDailyButton", "返回挑战卡")
	_back_to_daily_button.pressed.connect(_on_open_daily)
	_back_to_daily_button.visible = false
	actions.add_child(_back_to_daily_button)
	v.add_child(actions)
	v.add_child(_spacer())
	return v

func _build_history_panel() -> Control:
	var v := _vbox("HistoryPanel", 10)
	var head := _hbox("HistoryHead", 12)
	_back_from_history = _mk_btn("BackFromHistoryButton", "← 返回机库")
	_back_from_history.pressed.connect(func(): _act({"type": "back_home"}))
	head.add_child(_back_from_history)
	head.add_child(_mk_lbl("HistoryTitle", "飞行记录", 24, Tokens.INK, false, false))
	_history_count = _mk_lbl("HistoryCount", "", 14, Tokens.PENCIL, true, false)
	head.add_child(_history_count)
	head.add_child(_spacer())
	_clear_history_button = _mk_btn("ClearHistoryButton", "清空历史", "AccentButton")
	_clear_history_button.pressed.connect(_on_clear_history)
	head.add_child(_clear_history_button)
	v.add_child(head)
	var scroll := ScrollContainer.new()
	scroll.name = "HistoryScroll"
	scroll.size_flags_vertical = Control.SIZE_EXPAND_FILL
	scroll.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	scroll.horizontal_scroll_mode = ScrollContainer.SCROLL_MODE_DISABLED
	_history_list = _vbox("HistoryList", 8)
	_history_list.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	scroll.add_child(_history_list)
	v.add_child(scroll)
	_history_empty = _mk_lbl("HistoryEmpty", "还没有飞行记录。完成一次试飞后，成绩与轨迹会保存在这里。", 16, Tokens.PENCIL)
	_history_empty.visible = false
	v.add_child(_history_empty)
	v.add_child(_mk_lbl("HistoryNote", "飞行记录保存在本机，旧版成绩只供查阅。", 12, Tokens.PENCIL))
	return v

# =========================================================================
# Session action plumbing
# =========================================================================

func _json(raw: String) -> Dictionary:
	var parsed = JSON.parse_string(raw)
	if typeof(parsed) != TYPE_DICTIONARY:
		return {"ok": false, "error": "无法解析内核返回数据"}
	return parsed

func _is_hex64(s: String) -> bool:
	return StorePolicy.is_hex64(s)

func _apply_persistence(res: Dictionary) -> void:
	var raw_p = res.get("persistence", null)
	var p: Dictionary = raw_p if typeof(raw_p) == TYPE_DICTIONARY else {}
	var res_frozen: bool = bool(res.get("persistFrozen", false)) or bool(res.get("needsRecovery", false))
	if p.is_empty():
		# Missing persistence fields must never clear an existing freeze.
		if res_frozen:
			_persist_frozen = true
			if _save_warning == "":
				_save_warning = "持久化状态缺失或异常，写入保持冻结"
		elif not _persist_frozen:
			_save_warning = ""
		if not _persist_frozen:
			_reset_store_choice()
		return
	var ev := StorePolicy.evaluate_persistence(res, p, res_frozen, _persist_frozen, _frozen_meta_key)
	var status := str(ev.get("status", ""))
	var perr := str(ev.get("perr", ""))
	var recovered_confirmed: bool = bool(ev.get("recovered_confirmed", false))
	_persist_frozen = bool(ev.get("persist_frozen", false))
	if bool(ev.get("reset_choice", false)):
		_reset_store_choice()
	_frozen_meta_key = str(ev.get("frozen_key", ""))
	_persistence = p.duplicate(true)
	match status:
		"saved":
			if _persist_frozen:
				if _save_warning == "":
					_save_warning = "保存结果状态不一致，写入保持冻结"
			else:
				_save_warning = str(p.get("warning", ""))
		"unconfirmed", "frozen":
			_save_warning = perr if perr != "" else str(p.get("warning", ""))
		"recovered":
			if recovered_confirmed:
				_save_warning = ""
			else:
				_save_warning = "恢复结果未通过确认校验，继续保持写入冻结"
		"failed", "read_only", "no_recovery":
			if _persist_frozen:
				_save_warning = perr if perr != "" else "持久化失败后写入保持冻结"
			else:
				_save_warning = perr if perr != "" else str(p.get("warning", ""))
		_:
			if _persist_frozen:
				_save_warning = "持久化状态异常（" + status + "），写入保持冻结"
			else:
				_save_warning = str(p.get("warning", ""))

func _reset_store_choice() -> void:
	_store_choice_armed = ""
	if _accept_store_button != null:
		_accept_store_button.text = "接受当前主档"
	if _restore_backup_button != null:
		_restore_backup_button.text = "恢复已验证备份"

func _on_reload_store() -> void:
	if _read_only:
		return
	_reset_store_choice()
	_act({"type": "reload_store"})

func _on_accept_store() -> void:
	if _read_only or not _persist_frozen or _accept_store_button == null or _restore_backup_button == null:
		return
	if _store_choice_armed != "accept":
		_store_choice_armed = "accept"
		_accept_store_button.text = "再次点击确认接受当前主档"
		_restore_backup_button.text = "恢复已验证备份"
		return
	_reset_store_choice()
	_act({"type": "accept_store"})

func _on_restore_backup() -> void:
	if _read_only or not _persist_frozen or _accept_store_button == null or _restore_backup_button == null:
		return
	if _store_choice_armed != "restore":
		_store_choice_armed = "restore"
		_restore_backup_button.text = "再次点击确认恢复备份"
		_accept_store_button.text = "接受当前主档"
		return
	_reset_store_choice()
	_act({"type": "restore_backup_store"})

func _act(action: Dictionary, from_playback: bool = false) -> Dictionary:
	if bridge == null:
		return {"ok": false, "error": "桥未就绪"}
	var res := _json(str(bridge.session_action(JSON.stringify(action))))
	if res.has("readOnly"):
		_read_only = bool(res.get("readOnly", _read_only))
		_lock_warning = str(res.get("lockError", _lock_warning))
		_store_backend = str(res.get("storeBackend", _store_backend))
	if not res.get("ok", false):
		_error = str(res.get("error", "操作失败"))
		_apply_persistence(res)
		_render_notice()
		# Bridge caches are invalidated on a failed action (state was rolled
		# back inside the Go session transaction). Rebuild visible geometry from
		# the unchanged session state; a failed action during flight stops local
		# playback immediately and clears scene-side trajectory/mesh data.
		if _current_screen == "flight" or state.get("screen", "") == "flight":
			_abort_flight_after_error()
		elif state.get("screen", "") == "fold":
			_fold_mesh_key = ""
			_refresh_fold_geometry()
		elif state.get("screen", "") == "launch":
			_launch_mesh_key = ""
			_refresh_launch_geometry()
		return res
	var raw_state = res.get("state", null)
	if typeof(raw_state) != TYPE_DICTIONARY:
		_error = "桥返回了无效状态（state 非对象）"
		_apply_persistence(res)
		_render_notice()
		if _current_screen == "flight" or state.get("screen", "") == "flight":
			_abort_flight_after_error()
		return {"ok": false, "error": _error}
	_error = ""
	_session_meta = res
	state = raw_state
	_apply_persistence(res)
	if bool(res.get("saved", false)):
		_save_count += 1
		_store_notice = ""
		_store_notice_tone = "info"
	_apply_state(true)
	_render_notice()
	return res

func _abort_flight_after_error() -> void:
	_playing = false
	_play_active = false
	_settling = false
	_play_rows = PackedFloat64Array()
	_chart.hide()
	_play_revision = ""
	_play_time = 0.0
	_play_duration = 0.0
	if _flight_view != null:
		_flight_view.clear_flight()
		_flight_view.clear_mesh()
	_pause_button.disabled = true
	_playback_slider.editable = false
	_replay_button.disabled = false
	_skip_button.disabled = false
	_cancel_flight_button.disabled = false
	_flight_status.text = "回放已停止 · 缓存已失效；点击“重播”从会话重新读取权威样本"
	_set_status("界面动作失败，状态已回滚；旧轨迹与网格已清除", "bad")

func _refuse_flight_display(message: String) -> void:
	_playing = false
	_play_active = false
	_settling = false
	_play_rows = PackedFloat64Array()
	_chart.hide()
	_play_revision = ""
	_play_time = 0.0
	_play_duration = 0.0
	if _flight_view != null:
		_flight_view.clear_flight()
		_flight_view.clear_mesh()
	_pause_button.disabled = true
	_playback_slider.editable = false
	_replay_button.disabled = false
	_skip_button.disabled = false
	_cancel_flight_button.disabled = false
	_flight_status.text = "3D 回放已拒绝 · 可重播重试或跳过到结果"
	_error = message
	_render_notice()

func _set_status(text: String, tone: String) -> void:
	_state_notice = text
	_state_notice_tone = tone
	_render_notice()

func _render_notice() -> void:
	if _notice_label == null:
		return
	var decision := StorePolicy.notice_for(_error, _save_warning, _persist_frozen, _read_only, _lock_warning, _state_notice, _state_notice_tone, _store_notice, _store_notice_tone)
	var text := str(decision.get("text", ""))
	var tone := str(decision.get("tone", "info"))
	_status_text = text
	_status_tone = tone
	_notice_label.text = text
	_notice_label.tooltip_text = text
	var color: Color = Tokens.PENCIL
	if tone == "bad" or tone == "warn":
		color = Tokens.mark_red_text()
	elif tone == "good":
		color = Tokens.GRASS.darkened(0.25)
	_notice_label.add_theme_color_override("font_color", Tokens.night_text(color) if _night else color)
	if _readonly_badge != null:
		_readonly_badge.visible = _read_only
	if _frozen_badge != null:
		_frozen_badge.visible = _persist_frozen
	if _reload_store_button != null:
		_reload_store_button.visible = _persist_frozen
		_reload_store_button.disabled = _read_only
	if _accept_store_button != null:
		_accept_store_button.visible = _persist_frozen
		_accept_store_button.disabled = _read_only
	if _restore_backup_button != null:
		_restore_backup_button.visible = _persist_frozen
		_restore_backup_button.disabled = _read_only
	if not _persist_frozen and _store_choice_armed != "":
		_reset_store_choice()

# =========================================================================
# State -> UI
# =========================================================================

func _apply_state(animate_enter: bool) -> void:
	if state.is_empty():
		return
	var screen: String = str(state.get("screen", "home"))
	var notice: String = str(state.get("notice", ""))
	_state_notice = notice
	_state_notice_tone = str(state.get("noticeTone", "info"))
	_render_notice()
	var changed: bool = screen != _current_screen
	if changed and _current_screen == "flight" and screen != "flight":
		_stop_playback()
	if changed and _store_choice_armed != "":
		_reset_store_choice()
	_current_screen = screen
	if screen != "fold":
		_stop_auto()
		_cancel_fold_anim()
		_fold_dragging = false
	if screen != "launch" and _charge_pad != null:
		_charge_pad.reset_state()
	for key in _panels:
		_panels[key].visible = (key == screen)
	var stage: String = {
		"home": "机库", "paper": "选纸", "fold": "折纸",
		"launch": "发射台", "flight": "试飞", "result": "结算", "history": "飞行记录",
		"daily": "每日挑战",
	}.get(screen, "")
	if screen == "fold":
		stage += "  %d / %d" % [int(state.get("step", 0)), int(state.get("totalSteps", 0))]
	if screen != "flight":
		_island.show_stage(stage, _reduce_motion)
	_home_button.disabled = (screen == "home")
	_home_button.visible = screen not in ["flight", "home"]
	_history_button.disabled = (screen == "history")
	_history_button.visible = screen != "flight" and screen != "history"
	match screen:
		"home":
			_update_home()
		"paper":
			_update_paper()
		"fold":
			if changed:
				_clear_history_armed = false
			_update_fold()
			_refresh_fold_geometry()
		"launch":
			_update_launch()
			_refresh_launch_geometry()
		"flight":
			_update_flight_header()
			_enter_flight_playback(changed)
		"result":
			_stop_playback()
			_update_result()
		"history":
			_clear_history_armed = false
			_update_history()
		"daily":
			_update_daily()
		_:
			_set_status("未知页面状态：" + str(screen), "bad")
			if _panels.has("home") and _panels["home"] != null:
				_panels["home"].visible = true

	if changed and _panels.has(screen):
		_motion.stop()
		if animate_enter:
			_motion.unfold(_panels[screen], screen in ["home", "history"])
		match screen:
			"home": _motion.fan(_plane_grid)
			"history": _motion.fan(_history_list)
			"daily": _motion.fan(_panels.daily.find_child("DailyPlaneGrid", true, false))
			"result": _motion.fan(_panels.result.find_child("ResultMetrics", true, false))
		if screen in ["result", "flight"]:
			_scatter_at_stage.call_deferred(screen)

func _scatter_at_stage(screen: String) -> void:
	if is_inside_tree() and _current_screen == screen:
		_motion.scatter(_island.get_global_rect().get_center() + Vector2.DOWN * 18)

func _switch_theme() -> void:
	var old: Texture2D
	if not _reduce_motion and DisplayServer.get_name() != "headless":
		old = ImageTexture.create_from_image(get_viewport().get_texture().get_image())
	_night = not _night
	_charge_pad.night = _night
	_charge_pad.queue_redraw()
	_hangar.set_night(_night)
	for view in [_flight_view, _launch_view, _fold_mesh_view]:
		view.set_night(_night)
	for child in _panels.home.find_child("Welcome", true, false).get_children():
		if child is Label:
			child.add_theme_color_override("font_color", Tokens.NIGHT_TEXT if _night else Tokens.INK)
	_theme_button.text = "日间" if _night else "夜间"
	_root.theme = Tokens.night_theme() if _night else Tokens.make_theme()
	_backdrop.color = Tokens.NIGHT if _night else Tokens.PAPER
	for label in _root.find_children("*", "Label", true, false):
		if label.has_meta("day_color"):
			var base: Color = label.get_meta("day_color")
			label.add_theme_color_override("font_color", Tokens.night_text(base) if _night else base)
	_render_notice()
	if old:
		_motion.unfold(_root, not _night, old)

func _update_home() -> void:
	var raw_offer = state.get("dailyOffer", null)
	var offer: Dictionary = raw_offer if typeof(raw_offer) == TYPE_DICTIONARY else {}
	if not offer.is_empty():
		_daily_entry_label.text = "每日挑战 · UTC %s · %s · %s\n风场：%s · 今日最佳 %s" % [
			str(offer.get("date", "")), str(offer.get("eventName", "")), str(offer.get("targetText", "")),
			str(offer.get("windText", "")), str(offer.get("bestDisplay", "")),
		]
		if bool(offer.get("bestCorrupt", false)):
			_daily_entry_label.text += " · 原纪录损坏（保留）"
	else:
		# U13: clear stale date/target/best text when the offer is missing/empty.
		_daily_entry_label.text = ""
	if _daily_entry_button != null:
		_daily_entry_button.disabled = offer.is_empty()
	var draft: Dictionary = state.get("draft", {})
	var has_draft: bool = bool(draft.get("exists", false))
	_draft_banner.visible = has_draft
	if has_draft:
		_draft_label.text = "上次折到：%s · %s %d gsm · 第 %d / %d 步" % [
			str(draft.get("planeName", draft.get("planeId", ""))),
			str(draft.get("paperId", "")).to_upper(), int(draft.get("gsm", 0)),
			int(draft.get("step", 0)), int(draft.get("totalSteps", 0)),
		]

func _update_paper() -> void:
	var paper_daily: Dictionary = state.get("dailyRun", {})
	var in_daily: bool = not paper_daily.is_empty()
	_back_from_paper.text = "← 返回挑战卡" if in_daily else "← 返回机库"
	if in_daily:
		_paper_title.text = "每日挑战 · 选纸 · " + str(state.get("planeName", ""))
	else:
		_paper_title.text = "选纸与材质 · " + str(state.get("planeName", ""))
	for id in _paper_buttons:
		(_paper_buttons[id] as Button).set_pressed_no_signal(id == str(state.get("paperId", "")))
	for w in _weight_buttons:
		(_weight_buttons[w] as Button).set_pressed_no_signal(float(w) == float(state.get("gsm", 0)))
	for gid in _grade_buttons:
		(_grade_buttons[gid] as Button).set_pressed_no_signal(gid == str(state.get("grade", "")))
	var gsm := int(round(float(state.get("gsm", 0))))
	var weight_hints := {
		70: "轻薄草稿纸 · 翼载荷低，适合微速轻抛",
		80: "日常打印纸 · 户田拓夫 Sky King 滞空纪录同款克重",
		100: "加厚铜版/激光纸 · 挺括抗弯，Suzanne 与 Mach 5 距离纪录同款克重",
	}
	_weight_hint.text = str(weight_hints.get(gsm, ""))
	_grade_hint.text = str(state.get("gradeHint", ""))
	var mat: Dictionary = state.get("material", {})
	_material_label.text = "厚度 %.0f µm · 挺度 MD %.2f / CD %.2f mN·m · 各向异性 %.2f\n最小折痕半径 %.2f mm · 折痕利落度 %.0f%% · 紧度 %.0f kg/m³（经验参数库估算）" % [
		float(mat.get("thicknessUm", 0)), float(mat.get("bendingMdMnM", 0)), float(mat.get("bendingCdMnM", 0)),
		float(mat.get("anisotropy", 0)), float(mat.get("minRadiusMm", 0)), float(mat.get("crispnessPct", 0)), float(mat.get("bulkDensity", 0)),
	]
	_sheets.select(Vector2(state.get("paperWidth", 0.0), state.get("paperHeight", 0.0)), str(state.get("grade", "")), _reduce_motion)
	_sheet_summary.text = "%s\n%.1f × %.1f cm" % [str(state.get("paperName", "")), float(state.get("paperWidth", 0.0)) * 100.0, float(state.get("paperHeight", 0.0)) * 100.0]
	_begin_fold.disabled = false

func _is_fold_animating() -> bool:
	return _fold_anim_t >= 0.0 and not _fold_anim_frames.is_empty()

func _cancel_fold_anim() -> void:
	_fold_anim_t = -1.0
	_fold_anim_frames = []
	if _fold_canvas != null:
		_fold_canvas.clear_anim()

func _update_fold() -> void:
	var total := int(state.get("totalSteps", 0))
	var step := int(state.get("step", 0))
	var sub := int(state.get("subOp", 0))
	var complete: bool = bool(state.get("foldComplete", false))
	var cs = state.get("currentStep", null)
	var animating := _is_fold_animating()
	_fold_canvas.visible = animating or not complete
	var show_fold_mesh: bool = complete and not animating
	_fold_mesh_view.visible = show_fold_mesh
	_fold_mesh_view.mouse_filter = Control.MOUSE_FILTER_STOP if show_fold_mesh else Control.MOUSE_FILTER_IGNORE
	var hint := ""
	if complete and not animating:
		_fold_title.text = "折叠完成"
		_fold_desc.text = "已完成全部 %d 步。拖动查看机翼和机腹，准备好后前往发射台。" % total
		_fold_progress.text = "已完成 %d / %d 步" % [step, total]
	else:
		if typeof(cs) == TYPE_DICTIONARY:
			var title := "第 %d 步 · %s" % [int(cs.get("index", step)) + 1, str(cs.get("title", ""))]
			if int(cs.get("opCount", 1)) > 1:
				title += "（第 %d/%d 侧）" % [int(cs.get("subOp", 0)) + 1, int(cs.get("opCount", 1))]
			_fold_title.text = title
			_fold_desc.text = str(cs.get("description", ""))
			var tgt = state.get("target", null)
			if typeof(tgt) == TYPE_DICTIONARY:
				hint = str(tgt.get("hint", ""))
		else:
			_fold_title.text = "准备折纸"
			_fold_desc.text = ""
		if int(cs.get("opCount", 1)) > 1 if typeof(cs) == TYPE_DICTIONARY else false:
			_fold_progress.text = "已折 %d / %d 步 · 子操作 %d/%d" % [step, total, sub + 1, int(cs.get("opCount", 1))]
		else:
			_fold_progress.text = "已折 %d / %d 步" % [step, total]
	_fold_target_hint.text = ("拖拽提示：" + hint) if hint != "" else ("动画播放中…" if animating else "")
	_fold_prev.disabled = animating or not bool(state.get("hasPrev", false))
	_fold_next.disabled = animating or not bool(state.get("hasNext", false))
	_fold_next.visible = not complete
	_fold_undo.disabled = animating or not bool(state.get("canUndo", false))
	_fold_redo.disabled = animating or not bool(state.get("canRedo", false))
	_fold_auto.disabled = not _auto_running and (animating or complete or not bool(state.get("hasNext", false)))
	_fold_auto.text = "停止演示" if _auto_running else "自动演示"
	_fold_motion.text = "动画：关" if _reduce_motion else "动画：开"
	_fold_motion.disabled = animating
	_fold_reset.disabled = animating or (step == 0 and sub == 0 and complete == false)
	_to_launch.visible = complete
	_to_launch.disabled = (not complete) or animating

func _fold_request_json() -> Dictionary:
	var complete: bool = bool(state.get("foldComplete", false))
	var req := {"planeId": str(state.get("planeId", "")), "paperId": str(state.get("paperId", "")), "upToStep": int(state.get("step", 0))}
	if not complete:
		req["subOp"] = int(state.get("subOp", 0))
	var adj = state.get("adjustments", null)
	if typeof(adj) == TYPE_DICTIONARY and adj.size() > 0:
		req["adjustments"] = adj
	return req

func _refresh_fold_geometry() -> void:
	if bridge == null or state.is_empty():
		return
	if _is_fold_animating():
		return
	var step := int(state.get("step", 0))
	var sub := int(state.get("subOp", 0))
	var complete: bool = bool(state.get("foldComplete", false))
	var cs = state.get("currentStep", null)
	var tgt = state.get("target", null)
	if step < int(state.get("totalSteps", 0)):
		var res := _json(str(bridge.fold_state(JSON.stringify(_fold_request_json()))))
		if not res.get("ok", false):
			_fold_canvas.clear_data()
			_fold_layers_report = {}
		if res.get("ok", false):
			var crease := {}
			if typeof(cs) == TYPE_DICTIONARY and bool(cs.get("hasLine", false)):
				crease = {"hasLine": true, "lineA": cs.get("lineA", [0.5, 0.0]), "lineB": cs.get("lineB", [0.5, 1.0]), "kind": str(cs.get("kind", "valley"))}
			var caption := "第 %d/%d 步 · 已折 %d 步" % [step + 1, int(state.get("totalSteps", 0)), step]
			if sub > 0:
				caption += " · 子操作 %d" % (sub + 1)
			_fold_canvas.set_fold_data(res.get("layers", []), res.get("groups", []), float(state.get("paperWidth", 0.21)), float(state.get("paperHeight", 0.297)), crease, caption)
			_fold_canvas.set_target(tgt if typeof(tgt) == TYPE_DICTIONARY else {})
			_fold_layers_report = _fold_canvas.summary()
			_fold_layers_report["digest"] = str(res.get("digest", ""))
			_fold_layers_report["subOp"] = sub
			_fold_layers_report["targetHint"] = str(tgt.get("hint", "")) if typeof(tgt) == TYPE_DICTIONARY else ""
		else:
			_set_status("折序图层加载失败：" + str(res.get("error", "")), "bad")
	elif not complete:
		_fold_canvas.clear_data()
		_fold_layers_report = {}
	if complete:
		_fold_canvas.clear_data()
		_fold_layers_report = {}
		_sync_mesh_view(_fold_mesh_view, true)

func _fly_request_dict() -> Dictionary:
	var t: Dictionary = state.get("throw", {})
	var req := {
		"planeId": str(state.get("planeId", "")), "paperId": str(state.get("paperId", "")),
		"gsm": float(state.get("gsm", 80.0)), "grade": str(state.get("grade", "copy")),
		"angle": float(t.get("angle", 20.0)), "speed": float(t.get("speed", 12.0)),
		"wind": float(t.get("wind", 0.0)), "crosswind": float(t.get("crosswind", 0.0)),
		"trim": state.get("trim", {}),
	}
	var adj = state.get("adjustments", null)
	if typeof(adj) == TYPE_DICTIONARY and adj.size() > 0:
		req["adjustments"] = adj
	return req

func _refresh_preview() -> void:
	if bridge == null or state.is_empty() or _launch_view == null:
		return
	var prev := _json(str(bridge.preview(JSON.stringify(_fly_request_dict()))))
	if typeof(prev.get("ok", null)) == TYPE_BOOL and prev.get("ok") == true:
		_launch_view.set_preview_path(prev.get("path", []))
		_preview_label.text = "预演（Go 样本，不写入历史）：预计 %.1f m · %.1f s · 最高 %.1f m · 摘要 %s" % [
			float(prev.get("distance", 0.0)), float(prev.get("duration", 0.0)), float(prev.get("height", 0.0)), str(prev.get("requestDigest", "")).substr(0, 12)]
	else:
		_launch_view.clear_preview()
		_preview_label.text = "预演不可用：" + str(prev.get("error", ""))

func _refresh_launch_geometry() -> void:
	if bridge == null or state.is_empty():
		return
	_launch_view.clear_flight()
	_sync_mesh_view(_launch_view, false)
	_launch_view.showcase()
	_refresh_preview()

func _finite_num(v: float) -> bool:
	return UiRules.finite_num(v)

# Decode and validate a FoldMeshResult payload from the Go bridge: opaque token,
# optional geometry digest match, declared byte counts, IEEE alignment,
# vertex/normal/index counts and index bounds. Any mismatch fails closed.
func _decode_mesh_payload(meta: Dictionary, expected_digest: String = "") -> Dictionary:
	# U16: require a real boolean ok=true before reading any mesh buffers.
	if typeof(meta.get("ok", null)) != TYPE_BOOL or meta.get("ok") != true:
		return {"ok": false, "error": "真实网格不可用：" + str(meta.get("error", "几何不匹配"))}
	var token: String = str(meta.get("token", ""))
	if token == "":
		return {"ok": false, "error": "网格令牌为空"}
	if expected_digest != "" and str(meta.get("stateDigest", "")) != expected_digest:
		return {"ok": false, "error": "网格几何摘要与权威飞行不一致"}
	var vcount := int(meta.get("vertices", 0))
	var tris := int(meta.get("triangles", 0))
	var vbytes := int(meta.get("vertexBytes", 0))
	var nbytes := int(meta.get("normalBytes", 0))
	var ibytes := int(meta.get("indexBytes", 0))
	if vcount <= 0 or tris <= 0 or vcount > 200000 or tris > 200000 or vbytes <= 0 or nbytes != vbytes or ibytes <= 0:
		return {"ok": false, "error": "网格元数据无效或超出安全上限"}
	if vbytes != vcount * 3 * 8 or nbytes != vcount * 3 * 8 or ibytes != tris * 3 * 4:
		return {"ok": false, "error": "网格字节数与顶点/三角形数量不一致"}
	var verts: PackedByteArray = bridge.mesh_vertices(token)
	var normals: PackedByteArray = bridge.mesh_normals(token)
	var indices: PackedByteArray = bridge.mesh_indices(token)
	if verts.size() != vbytes or normals.size() != nbytes or indices.size() != ibytes:
		return {"ok": false, "error": "网格缓冲令牌失效或字节数不符"}
	if verts.size() % 8 != 0 or normals.size() % 8 != 0 or indices.size() % 4 != 0:
		return {"ok": false, "error": "网格缓冲对齐异常"}
	var vf: PackedFloat64Array = verts.to_float64_array()
	var nf: PackedFloat64Array = normals.to_float64_array()
	var idx: PackedInt32Array = indices.to_int32_array()
	if vf.size() != vcount * 3 or nf.size() != vcount * 3 or idx.size() != tris * 3:
		return {"ok": false, "error": "网格解码数量不符"}
	for v in vf:
		if not _finite_num(v):
			return {"ok": false, "error": "网格顶点含非有限值"}
	for v in nf:
		if not _finite_num(v):
			return {"ok": false, "error": "网格法线含非有限值"}
	for i in idx:
		if i < 0 or i >= vcount:
			return {"ok": false, "error": "网格索引越界"}
	return {"ok": true, "token": token, "verts": vf, "normals": nf, "indices": idx}

func _validate_sample_rows(rows: PackedFloat64Array, count: int, width: int, duration: float) -> String:
	return UiRules.validate_sample_rows(rows, count, width, duration)

func _sync_mesh_view(view, is_fold: bool) -> void:
	if view == null:
		return
	var key := "%s|%s|%d|%s" % [str(state.get("planeId", "")), str(state.get("paperId", "")), int(state.get("step", 0)), JSON.stringify(state.get("adjustments", {}))]
	if is_fold and key == _fold_mesh_key and view.mesh_token() != "":
		return
	if not is_fold and key == _launch_mesh_key and view.mesh_token() != "":
		return
	var req := {"planeId": str(state.get("planeId", "")), "paperId": str(state.get("paperId", ""))}
	var adj = state.get("adjustments", null)
	if typeof(adj) == TYPE_DICTIONARY and adj.size() > 0:
		req["adjustments"] = adj
	var meta := _json(str(bridge.fold_mesh(JSON.stringify(req))))
	var mp := _decode_mesh_payload(meta)
	if not bool(mp.get("ok", false)):
		view.clear_mesh()
		if is_fold:
			_fold_mesh_key = ""
		else:
			_launch_mesh_key = ""
		_set_status("真实网格加载失败：" + str(mp.get("error", "")), "bad")
		return
	var res = view.apply_mesh(mp.verts, mp.normals, mp.indices, str(mp.token))
	if typeof(res) != TYPE_DICTIONARY or not bool(res.get("ok", false)):
		view.clear_mesh()
		if is_fold:
			_fold_mesh_key = ""
		else:
			_launch_mesh_key = ""
		_set_status("网格构建失败：" + str(res.get("error", "无效返回") if typeof(res) == TYPE_DICTIONARY else "无效返回"), "bad")
		return
	if is_fold:
		_fold_mesh_key = key
	else:
		_launch_mesh_key = key

func _update_launch() -> void:
	_launch_title.text = "发射台 · " + str(state.get("planeName", ""))
	_launch_meta.text = "%s · %d gsm · %s" % [str(state.get("paperName", "")), int(round(float(state.get("gsm", 0)))), str(state.get("gradeName", ""))]
	var t: Dictionary = state.get("throw", {})
	var values := {
		"Angle": float(t.get("angle", 20.0)), "Speed": float(t.get("speed", 12.0)),
		"Wind": float(t.get("wind", 0.0)), "Crosswind": float(t.get("crosswind", 0.0)),
	}
	for k in _sliders:
		_updating_slider = true
		(_sliders[k] as HSlider).set_value_no_signal(values[k])
		_updating_slider = false
		_update_slider_label(k, values[k])
	var launch_daily: Dictionary = state.get("dailyRun", {})
	var daily_locked: bool = not launch_daily.is_empty()
	for k in ["Wind", "Crosswind"]:
		var wsl: HSlider = _sliders.get(k, null)
		if wsl != null:
			wsl.editable = not daily_locked
	if _launch_daily_hint != null:
		_launch_daily_hint.visible = daily_locked
		if daily_locked:
			_launch_daily_hint.text = "每日挑战 · %s · 风场已冻结：%s；风与侧风不可修改（开始日期 %s，规则 v%d）" % [
				str(launch_daily.get("eventName", "")), str(launch_daily.get("windText", "")),
				str(launch_daily.get("date", "")), int(launch_daily.get("rulesVersion", 0)),
			]
	var tr: Dictionary = state.get("trim", {})
	var tr_values := {
		"DihedralLeft": float(tr.get("dihedralLeft", 0.0)), "DihedralRight": float(tr.get("dihedralRight", 0.0)),
		"Winglet": float(tr.get("winglet", 0.0)), "TrailingEdge": float(tr.get("trailingEdge", 0.0)),
	}
	for k in _trim_sliders:
		_updating_slider = true
		(_trim_sliders[k] as HSlider).set_value_no_signal(tr_values[k])
		_updating_slider = false
		_update_trim_label(k, tr_values[k])
	_throw_button.disabled = false

func _update_trim_label(k: String, v: float) -> void:
	var lab: Label = _trim_values.get(k, null)
	if lab == null:
		return
	if k == "Winglet":
		lab.text = "%+.0f°" % v if v != 0.0 else "0°"
	else:
		lab.text = "%+.1f°" % v if v != 0.0 else "0°"

func _update_slider_label(k: String, v: float) -> void:
	var info: Dictionary = _slider_values.get(k, {})
	var lab: Label = info.get("label", null)
	if lab == null:
		return
	var unit: String = str(info.get("unit", ""))
	if k == "Angle":
		lab.text = "%d%s" % [int(round(v)), unit]
	elif k == "Speed":
		lab.text = "%.0f%s" % [v, unit]
	else:
		lab.text = ("%+.0f%s" % [v, unit]) if v != 0.0 else ("0" + unit)

func _update_flight_header() -> void:
	var lf = state.get("lastFlight", null)
	if typeof(lf) == TYPE_DICTIONARY:
		_flight_title = "%s · %s %d gsm" % [str(lf.get("planeName", "")), str(lf.get("paperName", "")), int(round(float(lf.get("gsm", 0))))]
		_flight_status.text = "飞行中 · " + _flight_title

func _update_result() -> void:
	var lf = state.get("lastFlight", null)
	if typeof(lf) != TYPE_DICTIONARY:
		return
	var landed: bool = bool(lf.get("landed", false))
	var daily_run: Dictionary = state.get("dailyRun", {})
	var daily_res: Dictionary = daily_run.get("result", {}) if not daily_run.is_empty() else {}
	var in_daily: bool = not daily_run.is_empty()
	_result_title.text = "试飞完成 · 调整参数，再挑战一次" if landed else "模拟达到时限 · 未计入纪录"
	if in_daily:
		if not daily_res.is_empty() and bool(daily_res.get("scored", false)):
			_result_title.text = "每日挑战完成 · %s" % str(daily_res.get("eventName", daily_run.get("eventName", "")))
		elif not daily_res.is_empty():
			_result_title.text = "每日挑战 · 未计入纪录"
		else:
			_result_title.text = "每日挑战 · 已投掷"
	_result_daily_box.visible = in_daily
	_back_to_daily_button.visible = in_daily
	if in_daily:
		_result_challenge_distance.visible = false
		_result_challenge_duration.visible = false
		if daily_res.is_empty():
			_result_daily_score.text = "每日挑战进行中"
			_result_daily_best.text = "今日最佳：%s" % str(daily_run.get("bestDisplay", ""))
			_result_daily_meta.text = "UTC %s · %s · 风场 %s" % [str(daily_run.get("date", "")), str(daily_run.get("eventName", "")), str(daily_run.get("windText", ""))]
		elif bool(daily_res.get("scored", false)):
			var tag := "新最佳纪录" if bool(daily_res.get("newBest", false)) else "未超过最佳"
			_result_daily_score.text = "本次成绩 %s（%s） · %s" % [str(daily_res.get("scoreDisplay", "")), str(daily_res.get("eventName", "")), tag]
			_result_daily_best.text = "今日最佳（%s）：%s · %s" % [str(daily_res.get("date", "")), str(daily_res.get("bestDisplay", "")), str(daily_res.get("message", ""))]
			var meta := "UTC %s · 规则 v%d · %s · 风场 %s" % [str(daily_run.get("date", "")), int(daily_run.get("rulesVersion", 0)), str(daily_run.get("eventName", "")), str(daily_run.get("windText", ""))]
			if str(daily_res.get("corruptArchivedKey", "")) != "":
				meta += " · 原损坏纪录已另存 " + str(daily_res.get("corruptArchivedKey", ""))
			_result_daily_meta.text = meta
		else:
			_result_daily_score.text = "未得分：%s" % str(daily_res.get("message", ""))
			_result_daily_best.text = "今日最佳（%s）：%s" % [str(daily_run.get("date", "")), str(daily_res.get("bestDisplay", ""))]
			_result_daily_meta.text = "UTC %s · %s · 风场 %s" % [str(daily_run.get("date", "")), str(daily_run.get("eventName", "")), str(daily_run.get("windText", ""))]
	else:
		_result_challenge_distance.visible = true
		_result_challenge_duration.visible = true
	_result_meta.text = "%s · %s %d gsm · %s · 角度 %.0f° · 力度 %.0f m/s · 风 %+.0f · 侧风 %+.0f" % [
		str(lf.get("planeName", "")), str(lf.get("paperName", "")), int(round(float(lf.get("gsm", 0)))),
		str(lf.get("gradeName", "")), float(lf.get("angle", 0)), float(lf.get("speed", 0)),
		float(lf.get("wind", 0)), float(lf.get("crosswind", 0)),
	]
	_result_distance.text = "%.1f" % float(lf.get("distance", 0.0))
	_result_duration.text = "%.1f" % float(lf.get("duration", 0.0))
	_result_height.text = "%.1f" % float(lf.get("height", 0.0))
	_result_drift.text = "侧向漂移 %.2f m · 样本 %d · 请求摘要 %s" % [
		float(lf.get("drift", 0.0)), int(lf.get("sampleCount", 0)), str(lf.get("requestDigest", "")).substr(0, 16),
	]
	_result_challenge_distance.text = _challenge_text("距离", lf.get("challengeDistance", {}))
	_result_challenge_duration.text = _challenge_text("滞空", lf.get("challengeDuration", {}))
	var aero: Dictionary = lf.get("aero", {})
	var cg: Dictionary = aero.get("cg", {})
	_result_aero.text = "提取气动：质量 %.2f g · 翼展 %.1f cm · 翼面积 %.1f cm² · 展弦比 %.2f · 重心 %.1f cm" % [
		float(aero.get("mass", 0.0)) * 1000.0, float(aero.get("span", 0.0)) * 100.0,
		float(aero.get("wingArea", 0.0)) * 10000.0, float(aero.get("aspectRatio", 0.0)),
		float(cg.get("x", 0.0)) * 100.0,
	]
	_replay_last_button.disabled = int(lf.get("sampleCount", 0)) == 0

func _challenge_text(label: String, ch: Dictionary) -> String:
	return UiRules.challenge_text(label, ch)

func _update_history() -> void:
	for child in _history_list.get_children():
		child.queue_free()
	var raw_hist = state.get("history", null)
	var hist: Array = raw_hist if typeof(raw_hist) == TYPE_ARRAY else []
	_history_count.text = "%d 条" % hist.size()
	_history_empty.visible = hist.is_empty()
	var replayable_count := 0
	for i in range(hist.size()):
		if typeof(hist[i]) != TYPE_DICTIONARY:
			continue
		var h: Dictionary = hist[i]
		var legacy: bool = bool(h.get("legacy", false))
		var invalid: bool = bool(h.get("invalid", false))
		var replayable: bool = bool(h.get("replayable", false)) and not invalid and not legacy
		if replayable:
			replayable_count += 1
		var row := _panel("HistoryRow_%d" % i, "SoftCard")
		var hb := _hbox("HistoryRowBox_%d" % i, 12)
		var info := _vbox("HistoryInfo_%d" % i, 2)
		info.size_flags_horizontal = Control.SIZE_EXPAND_FILL
		if invalid:
			var isz := _mk_lbl("HistoryTitle_%d" % i, "隔离记录（只读保留原始数据，不可回放）", 17, Tokens.INK, false, false)
			info.add_child(isz)
			info.add_child(_mk_lbl("HistoryStats_%d" % i, "原因：" + str(h.get("reason", "")), 14, Tokens.MARK_RED))
			info.add_child(_mk_lbl("HistoryTime_%d" % i, "ID " + str(h.get("id", "")), 12, Tokens.PENCIL, true, false))
		else:
			var title := "%s · %s %d gsm · %s" % [
				str(h.get("planeName", "")), str(h.get("paperName", "")), int(round(float(h.get("gsm", 0)))), str(h.get("gradeName", "")),
			]
			if str(h.get("dailyDate", "")) != "":
				title = "每日挑战 %s · %s" % [str(h.get("dailyDate", "")), title]
			if legacy:
				title = "旧版只读 · " + title
			info.add_child(_mk_lbl("HistoryTitle_%d" % i, title, 17, Tokens.INK, false, false))
			var stats := "距离 %.1f m · 滞空 %.1f s · 最高 %.1f m · 漂移 %.2f m" % [
				float(h.get("distance", 0.0)), float(h.get("duration", 0.0)), float(h.get("height", 0.0)), float(h.get("drift", 0.0)),
			]
			if legacy:
				stats = "仅摘要只读（缺少冻结折痕/调校输入） · " + stats
			info.add_child(_mk_lbl("HistoryStats_%d" % i, stats, 15, Tokens.INK, true, false))
			var meta := str(h.get("createdAt", ""))
			if legacy:
				meta = "旧版记录不可可信重建 · " + meta
			info.add_child(_mk_lbl("HistoryTime_%d" % i, meta, 12, Tokens.PENCIL, true, false))
		var plane_id := str(h.get("planeId", ""))
		if not invalid and Sketch.OUTLINES.has(plane_id):
			hb.add_child(Sketch.new(plane_id))
		hb.add_child(info)
		var replay := _mk_btn("HistoryReplay_%d" % i, "重播" if replayable else "只读", "" if replayable else "AccentButton")
		if replayable:
			replay.pressed.connect(_on_history_replay.bind(str(h.get("id", ""))))
		else:
			replay.disabled = true
		hb.add_child(replay)
		row.add_child(hb)
		_history_list.add_child(row)
	if replayable_count == 0:
		_clear_history_armed = false
	_clear_history_button.text = "再次点击确认清空" if _clear_history_armed else "清空当前记录"
	_clear_history_button.disabled = replayable_count == 0

# =========================================================================
# Input handlers (bound to real Controls)
# =========================================================================

func _on_top_home() -> void:
	_stop_auto()
	_act({"type": "back_home"})

func _on_top_history() -> void:
	_stop_auto()
	_act({"type": "open_history"})

func _on_open_daily() -> void:
	_stop_auto()
	_stop_playback()
	_act({"type": "open_daily"})

func _on_daily_start(plane_id: String) -> void:
	# U16: pre-response guard: never dispatch start_daily for an empty offer or
	# an unknown/empty catalog plane.
	var raw_offer = state.get("dailyOffer", null)
	var offer: Dictionary = raw_offer if typeof(raw_offer) == TYPE_DICTIONARY else {}
	if offer.is_empty() or _planes_by_id.get(plane_id, {}).is_empty():
		_set_status("每日挑战暂不可用：缺少可用机型或挑战信息", "bad")
		_update_daily()
		return
	_stop_auto()
	_act({"type": "start_daily", "planeId": plane_id})

func _on_back_from_paper() -> void:
	var paper_daily: Dictionary = state.get("dailyRun", {})
	if not paper_daily.is_empty():
		_act({"type": "open_daily"})
	else:
		_act({"type": "back_home"})

func _on_plane_pressed(id: String) -> void:
	# U16: empty catalog entry -> refuse before dispatching.
	if _planes_by_id.get(id, {}).is_empty():
		_set_status("机型目录为空，无法选择该机型", "bad")
		return
	_stop_auto()
	_act({"type": "open_plane", "planeId": id})

func _on_paper_pressed(id: String) -> void:
	_act({"type": "select_paper", "paperId": id})

func _on_weight_pressed(w: float) -> void:
	_act({"type": "select_paper", "gsm": w})

func _on_grade_pressed(gid: String) -> void:
	_act({"type": "select_paper", "grade": gid})

func _on_begin_fold() -> void:
	_stop_auto()
	_act({"type": "begin_fold"})

func _on_resume_draft() -> void:
	_stop_auto()
	_act({"type": "resume_draft"})

func _on_discard_draft() -> void:
	_stop_auto()
	_act({"type": "discard_draft"})

func _fetch_fold_frames_at(step: int, sub: int, adj) -> Array:
	var req := {"planeId": str(state.get("planeId", "")), "paperId": str(state.get("paperId", "")), "upToStep": step, "subOp": sub}
	if typeof(adj) == TYPE_DICTIONARY and adj.size() > 0:
		req["adjustments"] = adj
	var res := _json(str(bridge.fold_anim_frames(JSON.stringify(req))))
	# Go sends uniform samples as {progress, frames}. The canvas indexes polygon lists.
	var samples = res.get("frames")
	if not res.get("ok", false) or not samples is Array:
		return []
	var polygons := []
	for sample in samples:
		if not sample is Dictionary or not sample.get("frames") is Array or sample.frames.is_empty():
			return []
		polygons.append(sample.frames)
	return polygons

func _perform_fold_action(action: Dictionary, animate: bool, keep_auto: bool = false) -> Dictionary:
	if _is_fold_animating():
		return {"ok": false, "error": "折叠动画播放中"}
	if not keep_auto:
		_stop_auto()
	_cancel_fold_anim()
	var prev_step := int(state.get("step", 0))
	var prev_sub := int(state.get("subOp", 0))
	var was_fold := _current_screen == "fold"
	var res := _act(action)
	if not bool(res.get("ok", false)):
		if _current_screen == "fold":
			_refresh_fold_geometry()
			_update_fold()
		return res
	if animate and was_fold and _current_screen == "fold":
		var cur_step := int(state.get("step", 0))
		var cur_sub := int(state.get("subOp", 0))
		if (cur_step != prev_step or cur_sub != prev_sub) and prev_step < int(state.get("totalSteps", 0)) and not _reduce_motion:
			var frames := _fetch_fold_frames_at(prev_step, prev_sub, state.get("adjustments", {}))
			if not frames.is_empty():
				_fold_anim_frames = frames
				_fold_anim_t = 0.0
				_fold_canvas.set_anim_frames(frames)
				_update_fold()
				return res
		# _act already refreshed geometry for an immediate step.
	return res

func _on_fold_prev() -> void:
	_perform_fold_action({"type": "fold_prev"}, false)

func _on_fold_next() -> void:
	_perform_fold_action({"type": "fold_next"}, true)

func _on_fold_undo() -> void:
	_perform_fold_action({"type": "fold_undo"}, false)

func _on_fold_redo() -> void:
	_perform_fold_action({"type": "fold_redo"}, true)

func _on_fold_reset() -> void:
	_perform_fold_action({"type": "fold_reset"}, false)

func _on_fold_motion() -> void:
	_reduce_motion = not _reduce_motion
	_motion_button.text = "动效：关" if _reduce_motion else "动效：开"
	if _current_screen == "paper":
		_update_paper()
	_motion.reduced = _reduce_motion
	_hangar.reduced = _reduce_motion
	_hangar.sync_motion()
	_motion.stop()
	_island.show_stage(_island.caption, true)
	for fx in _root.find_children("InkFeedback", "", true, false):
		fx.reduced = _reduce_motion
		fx.reset()
	if _current_screen != "fold":
		return
	if _reduce_motion and _is_fold_animating():
		_cancel_fold_anim()
		_refresh_fold_geometry()
	_update_fold()

func _on_fold_drag_started(_norm: Vector2) -> void:
	_fold_dragging = true
	_stop_auto()
	_cancel_fold_anim()
	_fold_target_hint.text = "向金色落点拖动，指示线变绿时松手"

func _on_fold_drag_cancelled() -> void:
	_fold_dragging = false
	if _current_screen == "fold":
		_refresh_fold_geometry()
		_update_fold()

func _on_fold_drag_ended(norm_end: Vector2) -> void:
	if not _fold_dragging:
		return
	_fold_dragging = false
	# U14: a mouse release after leaving the fold screen must not dispatch fold_drag.
	if _current_screen != "fold":
		return
	var start: Vector2 = _fold_canvas.drag_start_norm
	start.x = clampf(start.x, 0.0, 1.0)
	start.y = clampf(start.y, 0.0, 1.0)
	var end_n := Vector2(clampf(norm_end.x, 0.0, 1.0), clampf(norm_end.y, 0.0, 1.0))
	var res := _perform_fold_action({
		"type": "fold_drag", "dragStart": [start.x, start.y], "dragEnd": [end_n.x, end_n.y],
	}, true)
	if not bool(res.get("ok", false)):
		return
	if not _is_fold_animating():
		_refresh_fold_geometry()
		_update_fold()

func _on_fold_auto() -> void:
	if _auto_running:
		_stop_auto()
		return
	# U14: auto demo must not start or advance while a fold drag is active.
	if _fold_dragging:
		return
	if _current_screen != "fold" or bool(state.get("foldComplete", false)) or _is_fold_animating() or _auto_timer == null:
		return
	_auto_running = true
	_fold_auto.text = "停止演示"
	_auto_timer.start(AUTO_STEP_SECONDS)

func _stop_auto() -> void:
	if _auto_timer != null:
		_auto_timer.stop()
	if _auto_running:
		_auto_running = false
		if _fold_auto != null:
			_fold_auto.text = "自动演示"

func _on_auto_tick() -> void:
	if not _auto_running or _current_screen != "fold":
		_stop_auto()
		return
	if _fold_dragging:
		return
	if bool(state.get("foldComplete", false)):
		_stop_auto()
		return
	# Skip ticks while the 800 ms animation is playing; stale timers after a
	# screen change are stopped by _apply_state/_on_auto_tick guards above.
	if _is_fold_animating():
		return
	var step_res := _perform_fold_action({"type": "fold_next"}, true, true)
	if not bool(step_res.get("ok", false)):
		_stop_auto()
		return
	if bool(state.get("foldComplete", false)) and not _is_fold_animating():
		_stop_auto()

func _on_to_launch() -> void:
	_stop_auto()
	_cancel_fold_anim()
	_act({"type": "to_launch"})

func _on_trim_changed(value: float, key: String) -> void:
	if _updating_slider:
		return
	_update_trim_label(key, value)
	var field := key.substr(0, 1).to_lower() + key.substr(1)
	var trim: Dictionary = (state.get("trim", {}) as Dictionary).duplicate()
	trim[field] = value
	var res := _act({"type": "set_trim", "trim": trim})
	if not bool(res.get("ok", false)):
		_update_launch()

func _on_charge_updated(anchor: Vector2, pointer: Vector2) -> void:
	if _current_screen != "launch":
		return
	var r := _json(str(bridge.throw_control(anchor.x, anchor.y, pointer.x, pointer.y)))
	if not bool(r.get("ok", false)):
		return
	_charge_last = r
	_charge_pad.set_feedback(pointer, float(r.get("chargeRatio", 0.0)), bool(r.get("ready", false)), float(r.get("angle", 0.0)), float(r.get("speed", 6.0)))

func _on_charge_released(anchor: Vector2, pointer: Vector2) -> void:
	if _current_screen != "launch":
		return
	var r := _json(str(bridge.throw_control(anchor.x, anchor.y, pointer.x, pointer.y)))
	_charge_pad.reset_state()
	if not bool(r.get("ok", false)):
		_set_status("蓄力控制计算失败：" + str(r.get("error", "未知错误")) + "；未投掷", "bad")
		return
	if not bool(r.get("ready", false)):
		_set_status("拉回距离不足或方向不对，未投掷；参数保持不变", "info")
		return
	var a := float(r.get("angle", 20.0))
	var sp := float(r.get("speed", 12.0))
	var res := _act({"type": "set_throw", "angle": a, "speed": sp})
	if not bool(res.get("ok", false)):
		return
	_on_throw()

func _on_slider_changed(value: float, which: String) -> void:
	if _updating_slider:
		return
	if (which == "Wind" or which == "Crosswind") and not (state.get("dailyRun", {}) as Dictionary).is_empty():
		_update_launch()
		return
	_update_slider_label(which, value)
	var field := which.to_lower()
	var action := {"type": "set_throw"}
	action[field] = value
	var res := _act(action)
	if not res.get("ok", false):
		var t: Dictionary = state.get("throw", {})
		var current := float(t.get(field, value))
		_updating_slider = true
		(_sliders[which] as HSlider).set_value_no_signal(current)
		_updating_slider = false
		_update_slider_label(which, current)

func _on_throw() -> void:
	_stop_auto()
	_act({"type": "throw"})

func _on_pause_pressed() -> void:
	if not _play_active:
		return
	if _play_time >= _play_duration - 1e-9:
		_play_time = 0.0
		_playing = true
	else:
		_playing = not _playing
	_pause_button.text = "暂停" if _playing else "继续"
	_refresh_flight_pose()

func _on_replay_pressed() -> void:
	if not _play_active:
		# After a failed action invalidated caches, replay from authoritative
		# session state (re-emits real samples + mesh); never reuse scene bytes.
		_act({"type": "replay_last"})
		return
	_play_time = 0.0
	_playing = true
	_pause_button.text = "暂停"
	_refresh_flight_pose()

func _on_speed_pressed() -> void:
	var idx := PLAY_SPEEDS.find(_play_speed)
	idx = (idx + 1) % PLAY_SPEEDS.size()
	_play_speed = float(PLAY_SPEEDS[idx])
	var sp_text := "%d" % int(_play_speed) if is_equal_approx(_play_speed, round(_play_speed)) else "%.1f" % _play_speed
	_speed_button.text = "倍速 %s×" % sp_text
	_refresh_flight_pose()

func _on_playback_slider_changed(value: float) -> void:
	if _updating_slider or _current_screen != "flight" or not _play_active:
		return
	_playing = false
	_play_time = clampf(value / 100.0, 0.0, 1.0) * _play_duration
	_pause_button.text = "继续"
	_refresh_flight_pose()

func _ensure_flight_recovery_controls() -> void:
	# U15: after a failed settle/cancel while still on the flight screen keep the
	# recoverable controls available (replay from authoritative session, skip,
	# cancel) instead of leaving a dead playback panel.
	if _current_screen != "flight":
		return
	_playing = false
	_play_active = false
	_settling = false
	if _pause_button != null:
		_pause_button.disabled = true
		_pause_button.text = "继续"
	if _playback_slider != null:
		_playback_slider.editable = false
	if _replay_button != null:
		_replay_button.disabled = false
	if _skip_button != null:
		_skip_button.disabled = false
	if _cancel_flight_button != null:
		_cancel_flight_button.disabled = false
	if _flight_status != null:
		_flight_status.text = "操作失败 · 可点击“重播”从权威会话恢复，或返回发射台"

func _on_skip_pressed() -> void:
	_stop_playback()
	var res := _act({"type": "settle"})
	if not bool(res.get("ok", false)) and _current_screen == "flight":
		_ensure_flight_recovery_controls()

func _on_cancel_flight() -> void:
	_stop_playback()
	var res := _act({"type": "cancel_flight"})
	if not bool(res.get("ok", false)) and _current_screen == "flight":
		_ensure_flight_recovery_controls()

func _on_play_again() -> void:
	_stop_playback()
	_act({"type": "play_again"})

func _on_replay_last() -> void:
	_stop_playback()
	_act({"type": "replay_last"})

func _on_history_replay(id: String) -> void:
	_stop_playback()
	_act({"type": "replay_history", "id": id})

func _on_clear_history() -> void:
	if not _clear_history_armed:
		_clear_history_armed = true
		_clear_history_button.text = "再次点击确认清空"
		return
	_clear_history_armed = false
	_act({"type": "clear_history"})

func _unhandled_input(event: InputEvent) -> void:
	if not (event is InputEventKey):
		return
	var key := event as InputEventKey
	if not key.pressed or key.echo:
		return
	match key.keycode:
		KEY_ESCAPE:
			match _current_screen:
				"paper": _on_back_from_paper()
				"daily": _act({"type": "back_home"})
				"fold": _on_top_home()
				"launch": _act({"type": "back_to_fold"})
				"flight": _on_cancel_flight()
				"history": _act({"type": "back_home"})
				"result": _on_top_home()
		KEY_LEFT:
			if _current_screen == "fold" and not _fold_prev.disabled:
				_on_fold_prev()
		KEY_RIGHT:
			if _current_screen == "fold" and not _fold_next.disabled:
				_on_fold_next()
		KEY_SPACE:
			match _current_screen:
				"fold":
					if not _fold_next.disabled:
						_on_fold_next()
				"launch":
					_on_throw()
				"flight":
					_on_pause_pressed()

# =========================================================================
# Playback
# =========================================================================

func _enter_flight_playback(_screen_changed: bool) -> void:
	_settling = false
	var lf = state.get("lastFlight", null)
	var rev: String = str(_session_meta.get("samplesRevision", ""))
	if typeof(lf) != TYPE_DICTIONARY or rev == "":
		_refuse_flight_display("没有可回放的权威飞行样本")
		return
	var smeta := _json(str(bridge.samples_meta()))
	if not bool(smeta.get("ok", false)) or str(smeta.get("revision", "")) != rev:
		_refuse_flight_display("飞行样本令牌不匹配，已拒绝回放旧轨迹")
		return
	var count := int(smeta.get("count", 0))
	var width := int(smeta.get("rowWidth", 0))
	if count <= 0 or count > 20000 or width != 14:
		_refuse_flight_display("飞行样本元数据无效，已拒绝回放")
		return
	var sm_req_d := str(smeta.get("requestDigest", ""))
	var sm_geo_d := str(smeta.get("geometryDigest", ""))
	var lf_req_d := str(lf.get("requestDigest", ""))
	var lf_geo_d := str(lf.get("geometryDigest", ""))
	if sm_req_d == "" or sm_geo_d == "" or lf_req_d == "" or lf_geo_d == "" or sm_req_d != lf_req_d or sm_geo_d != lf_geo_d:
		_refuse_flight_display("飞行样本摘要缺失或与权威飞行不一致，已拒绝回放")
		return
	# Read and validate authoritative samples BEFORE mutating the 3D view.
	var bytes: PackedByteArray = bridge.samples_chunk(0, count, rev)
	if bytes.size() != count * width * 8:
		_refuse_flight_display("飞行样本读取失败（字节数不符）")
		return
	var rows: PackedFloat64Array = bytes.to_float64_array()
	var duration := float(lf.get("duration", 0.0))
	var err := _validate_sample_rows(rows, count, width, duration)
	if err != "":
		_refuse_flight_display("飞行样本校验失败：" + err)
		return
	# Build the mesh for THIS flight geometry from the frozen request in the
	# session (never reuse a cached payload from another plane/paper/adjustment).
	var mesh_meta := _json(str(bridge.flight_mesh(rev)))
	var mp := _decode_mesh_payload(mesh_meta, str(lf.get("geometryDigest", "")))
	if not bool(mp.get("ok", false)):
		_refuse_flight_display(str(mp.get("error", "真实网格不可用")))
		return
	if _flight_view == null:
		_refuse_flight_display("3D 飞行视图不可用，已拒绝回放")
		return
	var mesh_res = _flight_view.apply_mesh(mp.verts, mp.normals, mp.indices, str(mp.token))
	if typeof(mesh_res) != TYPE_DICTIONARY or not bool(mesh_res.get("ok", false)):
		_refuse_flight_display("真实网格构建失败：" + str(mesh_res.get("error", "无效返回") if typeof(mesh_res) == TYPE_DICTIONARY else "无效返回"))
		return
	_play_rows = rows
	_chart.display(rows, width)
	_play_revision = rev
	_play_duration = maxf(0.01, duration)
	_flight_view.set_flight(_play_rows, width, rev, _play_duration)
	_play_time = 0.0
	_playing = true
	_play_active = true
	_pause_button.text = "暂停"
	_pause_button.disabled = false
	_playback_slider.editable = true
	_replay_button.disabled = false
	_skip_button.disabled = false
	_cancel_flight_button.disabled = false
	_refresh_flight_pose()

func _stop_playback() -> void:
	_playing = false
	_play_active = false
	_settling = false

func _refresh_flight_pose() -> void:
	if not _play_active:
		return
	var pose: Dictionary = _flight_view.set_time(_play_time)
	if pose.is_empty():
		return
	_island.show_stage(("试飞  %d×" % int(_play_speed)) if _playing else "已暂停", _reduce_motion)
	_flight_time.text = "t %.2f s" % _play_time
	_flight_distance.text = "距离 %.1f m" % float(pose["pos"].x)
	_flight_height.text = "高度 %.1f m" % float(pose["pos"].y)
	_flight_speed.text = "速度 %.1f m/s" % float(pose["speed"])
	_updating_slider = true
	_playback_slider.set_value_no_signal(0.0 if _play_duration <= 0.0 else clampf(_play_time / _play_duration, 0.0, 1.0) * 100.0)
	_updating_slider = false
	if _play_time >= _play_duration - 1e-6 and not _playing:
		_flight_status.text = "回放结束 · 点击“跳过到结果”查看结算"
	else:
		_flight_status.text = ("飞行中 · " if _playing else "已暂停 · ") + _flight_title

func _process(delta: float) -> void:
	if _current_screen == "fold" and _is_fold_animating():
		_fold_anim_t += delta / FOLD_ANIM_SECONDS
		if _fold_anim_t >= 1.0:
			_fold_anim_t = -1.0
			_fold_anim_frames = []
			if _fold_canvas != null:
				_fold_canvas.clear_anim()
			if bool(state.get("foldComplete", false)) and _auto_running:
				_stop_auto()
			_refresh_fold_geometry()
			_update_fold()
		else:
			if _fold_canvas != null:
				_fold_canvas.set_anim_progress(_fold_anim_t)
		return
	if _current_screen != "flight" or not _play_active or not _playing or _settling:
		return
	_play_time = minf(_play_duration, _play_time + delta * _play_speed)
	_refresh_flight_pose()
	if _play_time >= _play_duration - 1e-6:
		var settling_rev := _play_revision
		_playing = false
		_pause_button.text = "继续"
		_settling = true
		var res := _act({"type": "settle"}, true)
		_settling = false
		if res.get("ok", false):
			# Only stop playback if we haven't synchronously entered a new flight.
			if _play_revision == settling_rev:
				_stop_playback()
		else:
			# Failed auto-settle: keep playback stopped but refresh the status
			# text (not "飞行中") so the UI matches actual state.
			if _current_screen == "flight":
				_ensure_flight_recovery_controls()
			_refresh_flight_pose()

# =========================================================================
# Debug / test introspection
# =========================================================================

func get_state() -> Dictionary:
	return state.duplicate(true)

func get_debug_snapshot() -> Dictionary:
	var fold_summary := {}
	if _fold_canvas != null:
		fold_summary = _fold_canvas.summary()
	var launch_mesh := {}
	if _launch_view != null:
		launch_mesh = _launch_view.mesh_summary()
	var fold_mesh := {}
	if _fold_mesh_view != null:
		fold_mesh = _fold_mesh_view.mesh_summary()
	var flight_mesh := {}
	if _flight_view != null:
		flight_mesh = _flight_view.mesh_summary()
	var pose := {}
	if _flight_view != null:
		pose = _flight_view.current_pose()
	var plane_pos := Vector3.ZERO
	var plane_fwd := Vector3.RIGHT
	if _flight_view != null:
		plane_pos = _flight_view.plane_world_position()
		plane_fwd = _flight_view.plane_forward()
	var visible_panels: Array = []
	for k in _panels:
		if _panels[k].visible:
			visible_panels.append(k)
	return {
		"screen": _current_screen,
		"error": _error,
		"status": _status_text,
		"status_tone": _status_tone,
		"read_only": _read_only,
		"lock_warning": _lock_warning,
		"save_count": _save_count,
		"save_failed": _error != "" and _read_only,
		"save_warning": _save_warning,
		"persist_frozen": _persist_frozen,
		"persistence": _persistence.duplicate(true),
		"daily_entry_text": _daily_entry_label.text if _daily_entry_label != null else "",
		"daily_offer": state.get("dailyOffer", {}).duplicate(true) if typeof(state.get("dailyOffer", null)) == TYPE_DICTIONARY else {},
		"daily_run": state.get("dailyRun", {}).duplicate(true) if typeof(state.get("dailyRun", null)) == TYPE_DICTIONARY else {},
		"reload_button_visible": _reload_store_button != null and _reload_store_button.visible,
		"accept_button_visible": _accept_store_button != null and _accept_store_button.visible,
		"restore_button_visible": _restore_backup_button != null and _restore_backup_button.visible,
		"store_choice_armed": _store_choice_armed,
		"frozen_badge_visible": _frozen_badge != null and _frozen_badge.visible,
		"store_backend": _store_backend,
		"visible_panels": visible_panels,
		"fold_canvas": fold_summary,
		"fold_layers_report": _fold_layers_report,
		"fold_mesh": fold_mesh,
		"launch_mesh": launch_mesh,
		"flight_mesh": flight_mesh,
		"flight_pose": pose,
		"plane_position": [plane_pos.x, plane_pos.y, plane_pos.z],
		"plane_forward": [plane_fwd.x, plane_fwd.y, plane_fwd.z],
		"play_active": _play_active,
		"playing": _playing,
		"play_time": _play_time,
		"play_duration": _play_duration,
		"play_revision": _play_revision,
		"play_speed": _play_speed,
		"auto_running": _auto_running,
		"fold_animating": _is_fold_animating(),
		"fold_anim_progress": _fold_anim_t,
		"fold_anim_frames": _fold_anim_frames.size(),
		"fold_dragging": _fold_dragging,
		"reduce_motion": _reduce_motion,
		"preview_label": _preview_label.text if _preview_label != null else "",
		"preview_points": _launch_view.preview_point_count() if _launch_view != null else 0,
		"charge_active": _charge_pad.dragging if _charge_pad != null else false,
		"state": state.duplicate(true),
	}

# =========================================================================
# Paper background (作业本方格纸)
# =========================================================================
# =========================================================================
# Legacy W1 boot probe (also exercised by exported bundle smoke tests)
# =========================================================================
func _probe_bridge() -> void:
	var probe = ClassDB.instantiate("FoldFlyBridge")
	if probe == null:
		printerr("FoldFly probe failed: FoldFlyBridge instantiation returned null")
		return
	var ping: String = probe.ping()
	probe.set_launch(20.0, 12.0, 1.5, -0.5, 0.1, 0.2, 0.3, 0.4, "legacy-empirical-v7", "digest0")
	var packed: PackedFloat64Array = probe.get_launch()
	print("FoldFly bridge ping=", ping, " launch=", packed)
	probe.set_mesh_summary("s3|lay1|face2|v7", 2, 7)
	probe.set_sample_count(239)
	print("FoldFly bridge mesh=", probe.get_mesh_summary(), " samples=", probe.get_sample_count())
	var exact = JSON.parse_string(probe.get_launch_exact())
	if exact is Dictionary and exact.get("ok", false):
		print("FoldFly bridge launch_exact=", JSON.stringify(exact["launch"]))
	if probe.has_method("bridge_info"):
		var info = JSON.parse_string(probe.bridge_info())
		var mesh = JSON.parse_string(probe.fold_mesh('{"planeId":"dart","paperId":"a4"}'))
		var fly = JSON.parse_string(probe.fly('{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":15,"wind":0,"crosswind":0}'))
		if info is Dictionary and mesh is Dictionary and fly is Dictionary:
			print("FoldFly bridge contract schema=", info.get("contractSchema", 0), " version=", info.get("bridgeVersion", ""),
				" flight_model=", info.get("flightModelVersion", 0), " fold_engine=", info.get("foldEngineVersion", 0),
				" planes=", info.get("planeCount", 0))
			var mtok: String = mesh.get("token", "")
			print("FoldFly kernel dart mesh rev=", mesh.get("rev", ""), " token=", mtok, " faces=", mesh.get("faces", 0),
				" verts=", mesh.get("vertices", 0), " tris=", mesh.get("triangles", 0),
				" bytes=", probe.mesh_vertices(mtok).size(), "/", probe.mesh_indices(mtok).size())
			var smeta = JSON.parse_string(probe.samples_meta())
			var srev: String = ""
			if smeta is Dictionary and smeta.get("ok", false):
				srev = smeta.get("revision", "")
			print("FoldFly kernel dart fly ok=", fly.get("ok", false), " distance=", fly.get("distance", 0.0),
				" duration=", fly.get("duration", 0.0), " height=", fly.get("height", 0.0),
				"samples=", fly.get("sampleCount", 0), " digest=", str(fly.get("requestDigest", "")).substr(0, 16),
				" chunks=", probe.samples_chunk(0, int(fly.get("sampleCount", 0)), srev).size(),
				" stale_read=", probe.samples_chunk(0, 1, "stale").size())
	probe.free()


# =========================================================================
# Daily challenge (stage 4 P1): Go owns seed, wind, target, score and best.
# =========================================================================

func _build_daily_panel() -> Control:
	var v := _vbox("DailyPanel", 8)
	var head := _hbox("DailyHead", 12)
	_back_from_daily = _mk_btn("BackFromDailyButton", "← 返回机库")
	_back_from_daily.pressed.connect(func(): _act({"type": "back_home"}))
	head.add_child(_back_from_daily)
	head.add_child(_mk_lbl("DailyTitle", "每日挑战", 24, Tokens.INK, false, false))
	head.add_child(_spacer())
	_daily_refresh_button = _mk_btn("DailyRefreshButton", "刷新今日")
	_daily_refresh_button.pressed.connect(_on_open_daily)
	head.add_child(_daily_refresh_button)
	v.add_child(head)
	var scroll := ScrollContainer.new()
	scroll.name = "DailyScroll"
	scroll.size_flags_vertical = Control.SIZE_EXPAND_FILL
	scroll.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	scroll.horizontal_scroll_mode = ScrollContainer.SCROLL_MODE_DISABLED
	var body := _vbox("DailyBody", 10)
	body.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	scroll.add_child(body)
	var card := _panel("DailyCard", "Card")
	var cv := _vbox("DailyCardBody", 6)
	_daily_date_label = _mk_lbl("DailyDateLabel", "", 14, Tokens.PENCIL, true, false)
	cv.add_child(_daily_date_label)
	_daily_event_label = _mk_lbl("DailyEventLabel", "", 24, Tokens.INK)
	cv.add_child(_daily_event_label)
	_daily_rule_label = _mk_lbl("DailyRuleLabel", "", 15, Tokens.INK)
	cv.add_child(_daily_rule_label)
	_daily_target_label = _mk_lbl("DailyTargetLabel", "", 15, Tokens.INK)
	cv.add_child(_daily_target_label)
	_daily_wind_label = _mk_lbl("DailyWindLabel", "", 15, Tokens.INK)
	cv.add_child(_daily_wind_label)
	_daily_best_label = _mk_lbl("DailyBestLabel", "", 15, Tokens.INK, false, true)
	cv.add_child(_daily_best_label)
	_daily_corrupt_label = _mk_lbl("DailyCorruptLabel", "", 13, Tokens.mark_red_text(), false, true)
	_daily_corrupt_label.visible = false
	cv.add_child(_daily_corrupt_label)
	_daily_locked_note = _mk_lbl("DailyLockedNote", "挑战开始后，日期、风场和评分规则锁定。跨过 UTC 午夜完成，成绩仍计入开始当天。", 13, Tokens.PENCIL)
	cv.add_child(_daily_locked_note)
	var row := _hbox("DailyConditions")
	cv.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	row.add_child(cv)
	_wind_dial = Instruments.Wind.new()
	_wind_dial.custom_minimum_size = Vector2(190, 184)
	row.add_child(_wind_dial)
	card.add_child(row)
	body.add_child(card)
	body.add_child(_mk_lbl("DailyPlaneHint", "选择挑战机型，下一步挑选纸张。挑战成绩与自由飞行分开记录。", 14, Tokens.INK))
	var grid := GridContainer.new()
	grid.name = "DailyPlaneGrid"
	grid.columns = 3
	grid.add_theme_constant_override("h_separation", 8)
	grid.add_theme_constant_override("v_separation", 8)
	var order := ["dart", "suzanne", "mach5", "skyking", "nakamura", "zerofighter", "blackburn"]
	_daily_plane_buttons = []
	for id in order:
		var info: Dictionary = _planes_by_id.get(id, {})
		var btn := _mk_btn("DailyPlaneButton_" + id, str(info.get("name", id)))
		btn.size_flags_horizontal = Control.SIZE_EXPAND_FILL
		if info.is_empty():
			# U16: empty catalog -> button disabled, never dispatch an action.
			btn.text = "无可用机型"
			btn.disabled = true
		btn.pressed.connect(_on_daily_start.bind(id))
		grid.add_child(btn)
		_daily_plane_buttons.append(btn)
	body.add_child(grid)
	v.add_child(scroll)
	return v

func _update_daily() -> void:
	var raw_offer = state.get("dailyOffer", null)
	var offer: Dictionary = raw_offer if typeof(raw_offer) == TYPE_DICTIONARY else {}
	_wind_dial.visible = not offer.is_empty()
	_wind_dial.vector = Vector2(offer.get("windCross", 0), -float(offer.get("windHead", 0)))
	_wind_dial.queue_redraw()
	for btn in _daily_plane_buttons:
		if btn != null:
			btn.disabled = offer.is_empty() or (btn.disabled and btn.text == "无可用机型")
	if offer.is_empty():
		_daily_date_label.text = ""
		_daily_event_label.text = ""
		_daily_rule_label.text = ""
		_daily_target_label.text = ""
		_daily_wind_label.text = ""
		_daily_best_label.text = ""
		_daily_corrupt_label.visible = false
		return
	_daily_date_label.text = "UTC %s · 规则 v%d · seed %d" % [str(offer.get("date", "")), int(offer.get("rulesVersion", 0)), int(offer.get("seed", 0))]
	_daily_event_label.text = "今日项目：%s" % str(offer.get("eventName", ""))
	_daily_rule_label.text = "规则：" + str(offer.get("ruleText", ""))
	_daily_target_label.text = "目标 / 参考：" + str(offer.get("targetText", ""))
	_daily_wind_label.text = "冻结风场：" + str(offer.get("windText", ""))
	_daily_best_label.text = "今日最佳（%s）：%s" % [str(offer.get("date", "")), str(offer.get("bestDisplay", ""))]
	var corrupt: bool = bool(offer.get("bestCorrupt", false))
	_daily_corrupt_label.visible = corrupt
	if corrupt:
		_daily_corrupt_label.text = "今日最佳纪录损坏，原值保留未覆盖；下一次有效成绩会另存原值后重建最佳。原值：" + str(offer.get("bestCorruptRaw", ""))
