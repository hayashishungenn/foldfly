extends SceneTree
## Headless end-to-end playthrough of the native FoldFly scene.
##
## Drives the real Button / HSlider / Control signals of godot/scenes/main.tscn
## (no bypassing of UI handlers), verifies every screen against Go kernel
## values, checks trajectory playback poses, persistence, replay, draft
## resume, error states and 100 repeated throws. Run with an isolated save dir:
##   FOLDFLY_SAVE_DIR=/tmp/ff-play godot --headless --path godot --script res://tests/playthrough.gd
## No foreground window is opened and no screen is captured.

const MAIN_SCENE := "res://scenes/main.tscn"
const SafeWorkspace = preload("res://tests/safe_workspace.gd")
const Tokens = preload("res://scripts/theme_tokens.gd")
const DART_DISTANCE := 14.005611015808642
const DART_DURATION := 2.405608508139446
const DART_HEIGHT := 3.237054191591182
const ROW_WIDTH := 14

class _StubBridge extends RefCounted:
	var open_resp := ""
	var session_resp := ""
	var action_resp := ""
	var calls: Array[String] = []
	func store_open(_dir: String) -> String:
		calls.append("store_open")
		return open_resp
	func session_new(_entries: String) -> String:
		calls.append("session_new")
		return session_resp
	func session_action(action: String) -> String:
		calls.append(action)
		return action_resp

var _fails: Array[String] = []
var _checks := 0
var main: Node = null
var save_dir := ""
var _ws_real := ""
var _ws_token := ""

func _check(cond: bool, label: String) -> void:
	_checks += 1
	if not cond:
		_fails.append(label)
		print("FAIL ", label)

func _near(a: float, b: float, tol: float, label: String) -> void:
	_check(absf(a - b) <= tol, "%s (got %s want %s)" % [label, str(a), str(b)])

func _initialize() -> void:
	var ws: Dictionary = SafeWorkspace.create("playthrough")
	if not bool(ws.get("ok", false)):
		print("RESULT failed checks=1 failures=1 playthrough safe_workspace_refused=", str(ws.get("error", "")))
		quit(1)
		return
	save_dir = str(ws.get("root", ""))
	_ws_real = str(ws.get("real", ""))
	_ws_token = str(ws.get("token", ""))
	OS.set_environment("FOLDFLY_SAVE_DIR", save_dir)
	_run()

func _snap() -> Dictionary:
	return main.get_debug_snapshot()

func _st() -> Dictionary:
	return main.get_state()

func _panel(name: String) -> Control:
	return main.find_child(name, true, false) as Control

func _btn(name: String) -> Button:
	return main.find_child(name, true, false) as Button

func _slider(name: String) -> HSlider:
	return main.find_child(name, true, false) as HSlider

func _label(name: String) -> Label:
	return main.find_child(name, true, false) as Label

func _press(name: String) -> bool:
	await process_frame
	var b := _btn(name)
	if b == null:
		_check(false, "button missing: " + name)
		return false
	if not b.is_visible_in_tree():
		_check(false, "button not visible: " + name)
		return false
	if b.disabled:
		_check(false, "button disabled: " + name)
		return false
	b.emit_signal("pressed")
	await process_frame
	await process_frame
	return true

func _is_hex64(s: String) -> bool:
	if s.length() != 64:
		return false
	for i in range(64):
		var c := s.unicode_at(i)
		if not ((c >= 48 and c <= 57) or (c >= 97 and c <= 102)):
			return false
	return true

func _pid_alive(pid: int) -> bool:
	var out: Array = []
	return OS.execute("/bin/ps", ["-p", str(pid), "-o", "pid="], out, true) == 0

# Exited children may linger as zombies until Godot reaps them; a zombie is
# no longer running and must not be reported as alive.
func _pid_running(pid: int) -> bool:
	var out: Array = []
	if OS.execute("/bin/ps", ["-p", str(pid), "-o", "state="], out, true) != 0 or out.is_empty():
		return false
	var st := str(out[0]).strip_edges()
	return st != "" and not st.begins_with("Z")

func _poll_file(path: String, timeout_ms: int) -> bool:
	var deadline := Time.get_ticks_msec() + timeout_ms
	while Time.get_ticks_msec() < deadline:
		if FileAccess.file_exists(path):
			var text := FileAccess.get_file_as_string(path)
			if text != "":
				var parsed = JSON.parse_string(text)
				if typeof(parsed) == TYPE_DICTIONARY and not (parsed as Dictionary).is_empty():
					return true
		OS.delay_msec(20)
	return false

# T15: input-level click through the viewport (real hit-testing), not emit_signal.
func _click_button(name: String) -> bool:
	await process_frame
	var b := _btn(name)
	if b == null:
		_check(false, "click button missing: " + name)
		return false
	if not b.is_visible_in_tree():
		_check(false, "click button not visible: " + name)
		return false
	if b.disabled:
		_check(false, "click button disabled: " + name)
		return false
	var center: Vector2 = b.get_global_rect().get_center()
	var down := InputEventMouseButton.new()
	down.button_index = MOUSE_BUTTON_LEFT
	down.pressed = true
	down.position = center
	down.global_position = center
	main.get_viewport().push_input(down, true)
	await process_frame
	var up := InputEventMouseButton.new()
	up.button_index = MOUSE_BUTTON_LEFT
	up.pressed = false
	up.position = center
	up.global_position = center
	main.get_viewport().push_input(up, true)
	await process_frame
	await process_frame
	return true

func _set_slider(name: String, v: float) -> void:
	var s := _slider(name)
	if s == null:
		_check(false, "slider missing: " + name)
		return
	s.value = v
	await process_frame
	await process_frame

func _fresh_main() -> void:
	# Fault-injection env is cleared by _run_test before each test; a test that
	# arms it (e.g. daily clock) keeps it armed across its own restarts.
	if main != null:
		root.remove_child(main)
		main.free()
		main = null
		await process_frame
		await process_frame
	var scene: PackedScene = load(MAIN_SCENE)
	main = scene.instantiate()
	root.add_child(main)
	await process_frame
	await process_frame
	await process_frame

func _close_main() -> void:
	if main != null:
		root.remove_child(main)
		main.free()
		main = null
		await process_frame
		await process_frame

func _continue_fold_to_completion() -> void:
	var guard := 0
	while not bool(_st().get("foldComplete", false)) and guard < 30:
		await _press("FoldNextButton")
		guard += 1
	_check(bool(_st().get("foldComplete", false)), "fold reached completion via FoldNextButton")
	_check(_btn("FoldNextButton").visible == false and _btn("ToLaunchButton").visible == true and not _btn("ToLaunchButton").disabled, "complete fold controls state")

# 012-6: fault-injection env is cleared before every test so an early abort in
# one test can never leave FOLDFLY_ALLOW_FAULT_INJECTION armed for later ones.
func _run_test(test: Callable) -> void:
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "")
	await test.call()

func _run() -> void:
	await process_frame
	print("FoldFly playthrough starting, save_dir=", save_dir)
	await _fresh_main()
	await _run_test(_test_initial_home)
	await _run_test(_test_dart_full_flow)
	await _run_test(_test_replay_natural_end)
	await _run_test(_test_reopen_history_and_clear)
	await _run_test(_test_draft_lifecycle)
	await _run_test(_test_classic_planes)
	await _run_test(_test_all_planes_fold_and_mesh)
	await _run_test(_test_keyboard_and_invalid_actions)
	await _run_test(_test_input_level_hit_regression)
	await _run_test(_test_flight_error_recovery_ui)
	await _run_test(_test_history_mesh_identity_ui)
	await _run_test(_test_fold_drag_undo_redo_ui)
	await _run_test(_test_fold_animation_and_auto_cancel_ui)
	await _run_test(_test_launch_trim_preview_charge_ui)
	await _run_test(_test_accessibility_focus_contrast_layout)
	await _run_test(_test_daily_ui)
	await _run_test(_test_persistence_fault_ui)
	await _run_test(_test_post_publish_corruption_ui)
	await _run_test(_test_pending_marker_accept_ui)
	await _run_test(_test_readonly_invalid_store_ui)
	await _run_test(_test_readonly_pending_recovery_ui)
	await _run_test(_test_u07_u18_targeted_ui)
	await _run_test(_test_persistence_fail_closed_ui)
	await _run_test(_test_payload_validation_ui)
	await _run_test(_test_hundred_rounds)
	await _run_test(_test_corrupt_and_lock_main_level)
	await _close_main()
	var cleanup: Dictionary = SafeWorkspace.remove_tree(save_dir, _ws_real, _ws_token)
	_check(bool(cleanup.get("ok", false)), "safe workspace cleanup removed only own marked playthrough root: " + str(cleanup.get("error", "")))
	if _fails.is_empty():
		print("RESULT ok checks=%d failures=0 playthrough" % _checks)
		quit(0)
	else:
		print("RESULT failed checks=%d failures=%d playthrough" % [_checks, _fails.size()])
		quit(1)

# -------------------------------------------------------------------------

func _visible_buttons() -> Array:
	var out: Array = []
	for n in main.find_children("*", "Button", true, false):
		var b := n as Button
		if b != null and b.is_visible_in_tree():
			out.append(b)
	return out

func _in_scroll(node: Node) -> bool:
	var p := node.get_parent()
	while p != null:
		if p is ScrollContainer:
			return true
		p = p.get_parent()
	return false

func _check_layout(tag: String) -> void:
	var vp: Vector2 = root.get_visible_rect().size
	var count := 0
	for b in _visible_buttons():
		var r: Rect2 = (b as Button).get_global_rect()
		count += 1
		_check(r.size.x > 8.0 and r.size.y >= 40.0, "%s button %s size %s >= 40px min target" % [tag, b.name, str(r.size)])
		if _in_scroll(b):
			# ScrollContainer content may extend past the viewport and scroll.
			_check(r.position.x >= -1.0 and r.end.x <= vp.x + 2.0, "%s scroll button %s fits width %s: %s" % [tag, b.name, str(vp), str(r)])
		else:
			_check(r.position.x >= -1.0 and r.position.y >= -1.0 and r.end.x <= vp.x + 2.0 and r.end.y <= vp.y + 2.0,
				"%s button %s inside viewport %s: %s" % [tag, b.name, str(vp), str(r)])
	_check(count > 0, "%s visible buttons present" % tag)
	# Non-scroll controls must not overflow horizontally at narrow logical sizes.
	for n in main.find_children("TopBar", "HBoxContainer", true, false):
		_check((n as Control).get_global_rect().end.x <= vp.x + 2.0, "%s topbar fits narrow width %s" % [tag, str(vp)])

func _layout_at(logical: Vector2i, tag: String) -> void:
	main.get_window().content_scale_size = logical
	await process_frame
	await process_frame
	await process_frame
	_check_layout(tag)

func _test_initial_home() -> void:
	var s := _st()
	_check(s.get("screen", "") == "home", "initial screen home")
	_check(_panel("HomePanel").visible and not _panel("PaperPanel").visible and not _panel("FoldPanel").visible, "only home panel visible")
	_check(_btn("HomeButton").disabled, "home button disabled on home")
	var planes := ["dart", "suzanne", "mach5", "skyking", "nakamura", "zerofighter", "blackburn"]
	for id in planes:
		var b := _btn("PlaneButton_" + id)
		_check(b != null and b.visible, "plane card button exists: " + id)
	_check(_label("PlaneName_dart").text == "经典尖头机", "dart card title from Go catalog")
	_check(_label("PlaneTag_suzanne").text.contains("69.14"), "suzanne record tag")
	_check(_label("PlaneTag_mach5").text.contains("88.31"), "mach5 record tag")
	_check(_panel("DraftBanner").visible == false, "draft banner hidden when no draft")
	await _layout_at(Vector2i(1280, 720), "home-default")
	await _layout_at(Vector2i(960, 620), "home-narrow")
	await _layout_at(Vector2i(1280, 720), "home-restore")
	var initial := _st().duplicate(true)
	await _press("ThemeButton")
	_check(main._night and _btn("ThemeButton").text == "日间", "night palette applied")
	_check(not main._motion.sheet.visible, "reduced motion bypasses mirror pass")
	await _press("ThemeButton")
	_check(not main._night and _st() == initial, "theme round trip preserves kernel state")
	await _press("MotionButton")
	_check(not main._motion.reduced and not main._hangar.reduced, "motion enabled across scenes")
	await _press("MotionButton")
	_check(main._motion.reduced and main._hangar.reduced and not main._hangar.is_processing(), "motion disabled stops hangar")
	print("HOME layout default+narrow ok, buttons checked")

func _test_dart_full_flow() -> void:
	await _fresh_main()
	await _press("PlaneButton_dart")
	var st := _st()
	_check(st.get("screen", "") == "paper" and st.get("planeId", "") == "dart", "open dart -> paper")
	_check(_panel("PaperPanel").visible, "paper panel visible")
	_check(main._sheets.dimensions.is_equal_approx(Vector2(0.21,0.297)), "A4 preview uses kernel dimensions")
	_check(_btn("PaperButton_a4").button_pressed == true and _btn("WeightButton_80").button_pressed == true and _btn("GradeButton_copy").button_pressed == true, "default paper chips pressed")
	_check(_label("MaterialLabel").text.contains("µm") and _label("MaterialLabel").text.contains("N·m"), "material profile rendered from Go")
	# Select different paper/weight/grade, then return to the baseline selection.
	await _press("PaperButton_letter")
	await _press("WeightButton_100")
	await _press("GradeButton_laser")
	st = _st()
	_check(st.get("paperId", "") == "letter" and float(st.get("gsm", 0)) == 100.0 and st.get("grade", "") == "laser", "paper/weight/grade selection applied")
	_check(st.get("gradeName", "") == "高挺激光纸", "grade name from paper catalog")
	_check(_label("WeightHint").text.contains("加厚"), "weight hint updates")
	_check(_label("SheetSummary").text.contains("US Letter"), "sheet summary updates")
	await _press("PaperButton_a4")
	await _press("WeightButton_80")
	await _press("GradeButton_copy")
	st = _st()
	_check(st.get("paperId", "") == "a4" and float(st.get("gsm", 0)) == 80.0 and st.get("grade", "") == "copy", "baseline paper selection restored")
	await _layout_at(Vector2i(1280, 720), "paper-default")
	await _layout_at(Vector2i(960, 620), "paper-narrow")
	await _layout_at(Vector2i(1280, 720), "paper-restore")
	# Fold steps with real 2D layers.
	await _press("BeginFoldButton")
	st = _st()
	_check(st.get("screen", "") == "fold" and int(st.get("step", -1)) == 0 and int(st.get("totalSteps", 0)) == 6, "begin_fold screen/step")
	_check(_panel("FoldPanel").visible and _label("FoldStepTitle").text.begins_with("第 1 步"), "fold step 1 title")
	_check(_btn("FoldPrevButton").disabled and not _btn("FoldNextButton").disabled and _btn("ToLaunchButton").visible == false, "fold button states at step 0")
	var snap := _snap()
	_check(int(snap.get("fold_canvas", {}).get("layers", 0)) >= 1, "step 0 canvas has real sheet layer")
	_check(bool(snap.get("fold_canvas", {}).get("has_crease", false)) == true, "step 0 shows the first crease guide")
	_check_file_saved("draft saved on begin_fold", true)
	await _press("FoldNextButton")
	st = _st()
	_check(int(st.get("step", 0)) == 1, "fold_next -> step 1")
	_check(_label("FoldStepTitle").text.begins_with("第 2 步"), "step title advances")
	var layers1: int = int(_snap().get("fold_canvas", {}).get("layers", 0))
	_check(layers1 >= 2, "step 1 canvas shows folded layers: %d" % layers1)
	var digest1: String = str(_snap().get("fold_layers_report", {}).get("digest", ""))
	_check(digest1.length() == 64, "fold layer digest from Go")
	# Prev/next round trip keeps a coherent Go state and digest.
	await _press("FoldPrevButton")
	_check(int(_st().get("step", 0)) == 0, "fold_prev -> step 0")
	await _press("FoldNextButton")
	_check(int(_st().get("step", 0)) == 1 and str(_snap().get("fold_layers_report", {}).get("digest", "")) == digest1, "fold digest deterministic across prev/next")
	# Auto demo advances real steps through its Timer.
	await _press("FoldAutoButton")
	_check(bool(_snap().get("auto_running", false)) == true, "auto demo running")
	var auto_before := "%d:%d" % [int(_st().get("step", 0)), int(_st().get("subOp", 0))]
	await create_timer(1.15).timeout
	var auto_after := "%d:%d" % [int(_st().get("step", 0)), int(_st().get("subOp", 0))]
	_check(auto_after != auto_before, "auto demo advanced at least one sub-operation (%s -> %s)" % [auto_before, auto_after])
	await _press("FoldAutoButton")
	_check(bool(_snap().get("auto_running", false)) == false, "auto demo stopped by button")
	# Reset then complete via real clicks.
	await _press("FoldResetButton")
	_check(int(_st().get("step", 0)) == 0 and bool(_st().get("foldComplete", false)) == false, "fold_reset -> step 0")
	await _continue_fold_to_completion()
	snap = _snap()
	_check(_panel("FoldPanel").visible and _btn("FoldToLaunch") == null, "fold panel still visible")
	_check(int(snap.get("fold_mesh", {}).get("vertices", 0)) == 58 and int(snap.get("fold_mesh", {}).get("triangles", 0)) == 26, "fold complete real mesh 58 verts / 26 tris")
	_check(str(snap.get("fold_mesh", {}).get("token", "")).begins_with("s6|lay16|face16|v58|"), "fold mesh token from kernel revision")
	var laid_out := _label("FoldStepTitle").text.contains("折叠完成")
	_check(laid_out, "complete fold title")
	await _layout_at(Vector2i(960, 620), "fold-complete-narrow")
	await _layout_at(Vector2i(1280, 720), "fold-complete-restore")
	# Launch screen: real mesh + sliders.
	await _press("ToLaunchButton")
	st = _st()
	_check(st.get("screen", "") == "launch", "to_launch -> launch")
	_check(_panel("LaunchPanel").visible, "launch panel visible")
	snap = _snap()
	_check(int(snap.get("launch_mesh", {}).get("vertices", 0)) == 58 and str(snap.get("launch_mesh", {}).get("token", "")) != "", "launch view has real Go mesh")
	_check(_btn("ThrowButton").visible and not _btn("ThrowButton").disabled, "throw button ready")
	var angle := _slider("AngleSlider")
	_check(angle.min_value == 0.0 and angle.max_value == 75.0 and angle.step == 1.0, "angle slider bounds")
	_check(_slider("SpeedSlider").min_value == 6.0 and _slider("SpeedSlider").max_value == 28.0, "speed slider bounds")
	_check(_slider("WindSlider").min_value == -4.0 and _slider("WindSlider").max_value == 4.0, "wind slider bounds")
	_check(_slider("CrosswindSlider").min_value == -4.0 and _slider("CrosswindSlider").max_value == 4.0, "crosswind slider bounds")
	await _set_slider("AngleSlider", 20.0)
	await _set_slider("SpeedSlider", 15.0)
	await _set_slider("WindSlider", 0.0)
	await _set_slider("CrosswindSlider", 0.0)
	st = _st()
	_check(float(st.get("throw", {}).get("angle", -1)) == 20.0 and float(st.get("throw", {}).get("speed", -1)) == 15.0, "slider values reach Go session")
	_check(_label("Value_Angle").text == "20°" and _label("Value_Speed").text == "15 m/s", "slider value labels update")
	await _layout_at(Vector2i(960, 620), "launch-narrow")
	await _layout_at(Vector2i(1280, 720), "launch-restore")
	# Throw -> flight playback with real samples.
	await _press("ThrowButton")
	st = _st()
	_check(st.get("screen", "") == "flight" and _panel("FlightPanel").visible, "throw -> flight screen")
	snap = _snap()
	_check(snap.has("play_active") and typeof(snap.get("play_active")) == TYPE_BOOL and bool(snap.get("play_active")) == true, "playback active on flight entry (explicit bool field)")
	_check(int(snap.get("flight_mesh", {}).get("vertices", 0)) == 58, "flight view carries real folded mesh")
	_check(str(snap.get("play_revision", "")).contains("#s"), "flight samples token from session bridge")
	_check(int(st.get("lastFlight", {}).get("sampleCount", 0)) == 76, "76 authoritative samples")
	# Pause immediately, then scrub to 0%: exact kernel launch pose.
	await _press("PauseButton")
	await _set_slider("PlaybackSlider", 0.0)
	snap = _snap()
	var start_pose: Dictionary = snap.get("flight_pose", {})
	_check(typeof(snap.get("flight_pose")) == TYPE_DICTIONARY and not start_pose.is_empty() and typeof(start_pose.get("pos")) == TYPE_VECTOR3, "flight pose present at 0% scrub")
	var n_rows: int = main._play_rows.size() / ROW_WIDTH
	if not start_pose.is_empty():
		_near(float(start_pose["time"]), 0.0, 1e-9, "scrub 0% pose time = 0")
		var p0: Vector3 = start_pose["pos"]
		_near(p0.x, 0.0, 1e-6, "pose x start")
		_near(p0.y, 1.5, 1e-6, "pose y start 1.5m")
		_near(p0.z, 0.0, 1e-6, "pose z start")
		var pp: Array = snap.get("plane_position", [])
		if pp.size() == 3:
			_near(float(pp[1]), 1.5, 1e-6, "plane node placed at kernel launch height")
		# Test helper: pose interpolation must match raw Go sample rows.
		var rows: PackedFloat64Array = main._play_rows
		_check(rows.size() == 76 * ROW_WIDTH, "rows decoded from bridge chunk: %d" % rows.size())
		_check(absf(rows[0]) == 0.0 and rows[2] == 1.5 and absf(rows[1]) == 0.0, "raw row 0 matches kernel launch")
		_check(rows.size() % ROW_WIDTH == 0 and rows.size() / ROW_WIDTH == n_rows and n_rows >= 2, "sample rows integral and at least 2: %d" % n_rows)
		var last_base := (n_rows - 1) * ROW_WIDTH
		_near(rows[last_base], DART_DURATION, 1e-12, "raw last sample t=duration")
		_near(rows[last_base + 1], DART_DISTANCE, 1e-9, "raw last sample x=distance")
		_near(rows[last_base + 2], 0.0, 1e-9, "raw last sample y=0")
	# Resume playback; pause after some real time advances the playhead.
	await _press("ReplayButton")
	await create_timer(0.15).timeout
	await _press("PauseButton")
	var paused: Dictionary = _snap()
	var paused_time: float = float(paused.get("play_time", 0.0))
	_check(bool(paused.get("playing", true)) == false, "pause stops playback")
	_check(paused_time > 0.0, "playhead advanced before pause: %.3f" % paused_time)
	await create_timer(0.12).timeout
	_check(absf(float(_snap().get("play_time", 0.0)) - paused_time) < 1e-6, "playhead frozen while paused")
	# Replay restarts from 0 and plays.
	await _press("ReplayButton")
	var replaying: Dictionary = _snap()
	_check(bool(replaying.get("playing", false)) == true and float(replaying.get("play_time", 9.0)) <= 0.08 and float(replaying.get("play_time", 9.0)) < paused_time, "replay resets playhead near 0 and restarts")
	await _press("PauseButton")
	# Scrub to 50%: pose must equal linear interpolation of kernel rows.
	await _set_slider("PlaybackSlider", 50.0)
	var mid: Dictionary = _snap()
	var mid_pose: Dictionary = mid.get("flight_pose", {})
	_check(absf(float(mid_pose.get("time", 0.0)) - DART_DURATION * 0.5) < 0.02, "scrub 50% time ≈ duration/2")
	var rows2: PackedFloat64Array = main._play_rows
	_check(rows2.size() == n_rows * ROW_WIDTH, "replay rows keep full sample buffer")
	var want_t := DART_DURATION * 0.5
	var lo := 0
	while lo < n_rows - 1 and rows2[(lo + 1) * ROW_WIDTH] < want_t:
		lo += 1
	var t0 := rows2[lo * ROW_WIDTH]
	var t1 := rows2[(lo + 1) * ROW_WIDTH]
	var a := 0.0 if t1 == t0 else (want_t - t0) / (t1 - t0)
	var ex := lerpf(rows2[lo * ROW_WIDTH + 1], rows2[(lo + 1) * ROW_WIDTH + 1], a)
	var ey := lerpf(rows2[lo * ROW_WIDTH + 2], rows2[(lo + 1) * ROW_WIDTH + 2], a)
	var mp: Vector3 = mid_pose.get("pos", Vector3.ZERO)
	_near(mp.x, ex, 1e-6, "pose x at 50% matches sample interpolation")
	_near(mp.y, ey, 1e-6, "pose y at 50% matches sample interpolation")
	_check(mp.y > 0.05 and mp.x > 0.5, "mid-flight pose above ground and advanced")
	var mpp: Array = mid.get("plane_position", [])
	if mpp.size() == 3:
		_near(float(mpp[0]), mp.x, 1e-6, "plane node follows pose x")
		_near(float(mpp[1]), mp.y, 1e-6, "plane node follows pose y")
	await _set_slider("PlaybackSlider", 100.0)
	var end_pose: Dictionary = _snap().get("flight_pose", {})
	var ep: Vector3 = end_pose.get("pos", Vector3.ZERO)
	_near(ep.x, DART_DISTANCE, 1e-6, "scrub 100% pose x=distance")
	_near(ep.y, 0.0, 1e-6, "scrub 100% pose y=0")
	_check(_st().get("screen", "") == "flight", "scrubbing to end does not auto-settle")
	var lf_pose: Dictionary = _st().get("lastFlight", {})
	print("DART pose start t=0.000 pos=(0.000,1.500,0.000) pitch=0.3491 | mid t=%.3f pos=(%.4f,%.4f,%.4f) pitch=%.4f | end t=%.3f pos=(%.4f,%.4f,%.4f) pitch=%.4f | requestDigest=%s geometryDigest=%s samples=%d" % [
		float(mid_pose.get("time", 0.0)), mp.x, mp.y, mp.z, float(mid_pose.get("pitch", 0.0)),
		float(end_pose.get("time", 0.0)), ep.x, ep.y, ep.z, float(end_pose.get("pitch", 0.0)),
		str(lf_pose.get("requestDigest", "")), str(lf_pose.get("geometryDigest", "")), int(lf_pose.get("sampleCount", 0))])
	_check(str(lf_pose.get("requestDigest", "")).length() == 64 and str(lf_pose.get("geometryDigest", "")).length() == 64, "kernel request/geometry digests present in UI state")
	# Skip to result.
	await _press("SkipButton")
	st = _st()
	_check(st.get("screen", "") == "result" and _panel("ResultPanel").visible, "skip -> result screen")
	_check(main._chart.visible and main._chart.samples == main._play_rows, "height chart uses exact playback rows")
	_check(int(st.get("history", []).size()) == 1, "settled flight recorded once in history")
	var lf: Dictionary = st.get("lastFlight", {})
	_near(float(lf.get("distance", 0)), DART_DISTANCE, 1e-8, "result distance frozen baseline")
	_near(float(lf.get("duration", 0)), DART_DURATION, 1e-8, "result duration frozen baseline")
	_near(float(lf.get("height", 0)), DART_HEIGHT, 1e-8, "result height frozen baseline")
	_check(bool(lf.get("landed", false)) == true, "result landed")
	_check(_label("ResultDistance").text == "14.0", "result distance label 14.0: " + _label("ResultDistance").text)
	_check(_label("ResultDuration").text == "2.4", "result duration label 2.4: " + _label("ResultDuration").text)
	_check(_label("ResultHeight").text == "3.2", "result height label 3.2: " + _label("ResultHeight").text)
	_check(_label("ResultMeta").text.contains("普通复印纸") and _label("ResultMeta").text.contains("A4 80 gsm"), "result meta text")
	_check(_label("ResultChallengeDistance").text.contains("88.31") and _label("ResultChallengeDistance").text.contains("98.43"), "distance challenge lines shown")
	_check(_label("ResultChallengeDuration").text.contains("29.2") and _label("ResultChallengeDuration").text.contains("31.2"), "duration challenge lines shown")
	_check(_label("ResultAero").text.contains("质量") and _label("ResultAero").text.contains("翼展"), "extracted aero summary shown")
	_check(bool(_snap().get("save_failed", true)) == false and _snap().get("save_count", 0) >= 1, "settle persisted save")
	_check_file_saved("history saved to disk", true)
	# Play again keeps params; second throw with a faster speed; cancel leaves no history row.
	await _press("PlayAgainButton")
	_check(_st().get("screen", "") == "launch" and float(_st().get("throw", {}).get("speed", 0)) == 15.0, "play_again keeps speed")
	await _set_slider("SpeedSlider", 24.0)
	await _press("ThrowButton")
	var old_rev: String = str(_snap().get("play_revision", ""))
	await _press("CancelFlightButton")
	_check(_st().get("screen", "") == "launch" and int(_st().get("history", []).size()) == 1, "cancel returns to launch without recording history")
	_check(main.bridge.samples_meta().contains("\"ok\":false") or main.bridge.samples_chunk(0, 1, old_rev).size() == 0, "cancel drops stale trajectory samples")
	# Throw again and skip to settle the faster flight (distinct score).
	await _press("ThrowButton")
	await _press("SkipButton")
	st = _st()
	_check(int(st.get("history", []).size()) == 2, "second settled flight recorded")
	var d2 := float(st.get("history", [])[0].get("distance", 0.0))
	_check(d2 > DART_DISTANCE, "faster throw travels farther than baseline (%.2f > %.2f)" % [d2, DART_DISTANCE])
	_check(st.get("history", [])[0].get("id", "") != st.get("history", [])[1].get("id", ""), "history ids unique")
	print("DART flow ok: history=%d faster_distance=%.4f" % [int(st.get("history", []).size()), d2])

func _check_file_saved(label: String, expect_exists: bool) -> void:
	var path := save_dir.path_join("foldfly_save.json")
	var exists := FileAccess.file_exists(path)
	_check(exists == expect_exists, "%s (%s)" % [label, path])

func _test_replay_natural_end() -> void:
	# From result: replay this flight at 4× speed and let it finish naturally.
	_check(_st().get("screen", "") == "result", "replay test starts on result")
	await _press("ReplayLastButton")
	_check(_st().get("screen", "") == "flight", "replay_last enters flight")
	await _press("SpeedButton")
	await _press("SpeedButton")
	_check(_snap().get("play_speed", 0.0) == 4.0, "speed cycles to 4x")
	await _press("ReplayButton")
	_check(int(_st().get("history", []).size()) == 2, "history count before replay settle")
	var t_start := Time.get_ticks_msec()
	while _st().get("screen", "") == "flight" and Time.get_ticks_msec() - t_start < 5000:
		await process_frame
	_check(_st().get("screen", "") == "result", "natural playback end auto-settles to result")
	_check(int(_st().get("history", []).size()) == 2, "replaying a settled flight does not duplicate history")
	await _press("HomeFromResultButton")
	_check(_st().get("screen", "") == "home", "home from result")

func _test_reopen_history_and_clear() -> void:
	var prev_dist := float(_st().get("history", [])[0].get("distance", 0.0))
	await _fresh_main()
	var st := _st()
	_check(st.get("screen", "") == "home" and int(st.get("history", []).size()) == 2, "reopen restores 2 history records from disk")
	_near(float(st.get("history", [])[0].get("distance", 0.0)), prev_dist, 1e-9, "restored newest record distance")
	await _press("HistoryButton")
	_check(_st().get("screen", "") == "history" and _panel("HistoryPanel").visible, "history screen opened")
	_check(main.find_child("HistoryReplay_0", true, false) != null and main.find_child("HistoryReplay_1", true, false) != null, "history rows rendered")
	_check(_label("HistoryCount").text == "2 条", "history count label")
	_check(_label("HistoryEmpty").visible == false, "empty label hidden with rows")
	await _layout_at(Vector2i(960, 620), "history-narrow")
	await _layout_at(Vector2i(1280, 720), "history-restore")
	# Replay a persisted history row through the UI button.
	await _press("HistoryReplay_0")
	_check(_st().get("screen", "") == "flight" and bool(_snap().get("play_active", false)), "history replay enters flight with samples")
	_near(float(_snap().get("play_duration", 0.0)), float(_st().get("lastFlight", {}).get("duration", 0.0)), 1e-9, "history replay duration")
	await _press("SkipButton")
	_check(_st().get("screen", "") == "result" and int(_st().get("history", []).size()) == 2, "history replay settle keeps count")
	await _press("HistoryFromResultButton")
	_check(_st().get("screen", "") == "history", "history from result")
	# Two-step clear confirmation.
	await _press("ClearHistoryButton")
	_check(_btn("ClearHistoryButton").text.contains("确认") and int(_st().get("history", []).size()) == 2, "clear requires confirmation")
	await _press("ClearHistoryButton")
	_check(int(_st().get("history", []).size()) == 0, "history cleared after confirmation")
	_check(_label("HistoryEmpty").visible == true and _btn("ClearHistoryButton").disabled, "empty history state shown")
	# Reopen: cleared history persists; empty state remains.
	await _fresh_main()
	_check(int(_st().get("history", []).size()) == 0, "cleared history persists after reopen")
	await _press("HistoryButton")
	_check(_label("HistoryEmpty").visible == true, "empty history state after reopen")
	await _press("BackFromHistoryButton")
	_check(_st().get("screen", "") == "home", "back from history")

func _test_draft_lifecycle() -> void:
	await _fresh_main()
	await _press("PlaneButton_suzanne")
	await _press("PaperButton_a4")
	await _press("WeightButton_100")
	await _press("GradeButton_laser")
	await _press("BeginFoldButton")
	for i in 3:
		await _press("FoldNextButton")
	_check(int(_st().get("step", 0)) == 3 and _st().get("planeId", "") == "suzanne", "suzanne draft at step 3")
	var draft_save_path := save_dir.path_join("foldfly_save.json")
	var draft_bytes_before := FileAccess.get_file_as_bytes(draft_save_path)
	_check(draft_bytes_before.size() > 0 and FileAccess.get_file_as_string(draft_save_path).contains("suzanne"), "draft persisted to disk before close")
	await _close_main()
	_check(FileAccess.get_file_as_bytes(draft_save_path) == draft_bytes_before, "draft disk bytes unchanged after closing scene")
	await _fresh_main()
	_check(FileAccess.get_file_as_bytes(draft_save_path) == draft_bytes_before, "draft disk bytes unchanged on reopen")
	_check(_panel("DraftBanner").visible, "draft banner visible after reopen")
	var dl := _label("DraftLabel").text
	_check(dl.contains("Suzanne") and dl.contains("3 / 11") and dl.contains("100 gsm"), "draft banner text: " + dl)
	await _press("ResumeDraftButton")
	var st := _st()
	_check(st.get("screen", "") == "fold" and int(st.get("step", 0)) == 3 and st.get("planeId", "") == "suzanne" and float(st.get("gsm", 0)) == 100.0 and st.get("grade", "") == "laser", "resume restores selection and step")
	_check(_label("FoldStepTitle").text.begins_with("第 4 步"), "resumed step title")
	_check(int(_snap().get("fold_canvas", {}).get("layers", 0)) >= 2, "resumed state has real layers")
	_check(_status_text_contains("恢复"), "resume notice shown")
	await _press("FoldPrevButton")
	_check(int(_st().get("step", 0)) == 2 and _st().get("draft", {}).get("step", -1) == 2.0, "draft updates after prev")
	await _press("HomeButton")
	_check(_st().get("screen", "") == "home" and _panel("DraftBanner").visible, "home with draft kept")
	await _press("DiscardDraftButton")
	_check(_panel("DraftBanner").visible == false and bool(_st().get("draft", {}).get("exists", true)) == false, "discard draft clears banner")
	await _close_main()
	await _fresh_main()
	_check(_panel("DraftBanner").visible == false, "discarded draft stays gone after reopen")

func _status_text_contains(part: String) -> bool:
	return str(_snap().get("status", "")).contains(part)

func _run_plane_via_ui(plane: String, paper: String, gsm: String, grade: String, angle: float, speed: float, wind: float, cross: float) -> Dictionary:
	await _fresh_main()
	await _press("PlaneButton_" + plane)
	await _press("PaperButton_" + paper)
	await _press("WeightButton_" + gsm)
	await _press("GradeButton_" + grade)
	await _press("BeginFoldButton")
	await _continue_fold_to_completion()
	var mesh: Dictionary = _snap().get("fold_mesh", {})
	_check(int(mesh.get("vertices", 0)) > 0, plane + " complete real mesh vertices")
	await _press("ToLaunchButton")
	await _set_slider("AngleSlider", angle)
	await _set_slider("SpeedSlider", speed)
	await _set_slider("WindSlider", wind)
	await _set_slider("CrosswindSlider", cross)
	await _press("ThrowButton")
	_check(_st().get("screen", "") == "flight", plane + " enters flight")
	# Pause + scrub sample check on each classic plane.
	await _press("PauseButton")
	await _set_slider("PlaybackSlider", 0.0)
	var pose0: Dictionary = _snap().get("flight_pose", {})
	var p0: Vector3 = pose0.get("pos", Vector3.ZERO)
	_near(p0.x, 0.0, 1e-6, plane + " start pose x=0")
	_near(p0.y, 1.5, 1e-6, plane + " start pose y=1.5")
	await _set_slider("PlaybackSlider", 50.0)
	var pose: Dictionary = _snap().get("flight_pose", {})
	_check(not pose.is_empty() and float(pose.get("time", 0.0)) > 0.0, plane + " mid pose available")
	await _set_slider("PlaybackSlider", 100.0)
	var pose1: Dictionary = _snap().get("flight_pose", {})
	await _press("SkipButton")
	_check(_st().get("screen", "") == "result", plane + " reaches result")
	var lf: Dictionary = _st().get("lastFlight", {})
	var pm: Vector3 = pose.get("pos", Vector3.ZERO)
	var pe: Vector3 = pose1.get("pos", Vector3.ZERO)
	print("PLANE %s pose start=(0,1.5,0) mid t=%.3f pos=(%.3f,%.3f,%.3f) | end t=%.3f pos=(%.3f,%.3f,%.3f) | requestDigest=%s samples=%d" % [
		plane, float(pose.get("time", 0.0)), pm.x, pm.y, pm.z, float(pose1.get("time", 0.0)), pe.x, pe.y, pe.z,
		str(lf.get("requestDigest", "")), int(lf.get("sampleCount", 0))])
	_check(bool(lf.get("landed", false)) == true and float(lf.get("distance", 0.0)) > 5.0 and float(lf.get("duration", 0.0)) > 0.5, plane + " real landed result")
	_check(_label("ResultDistance").text != "—" and _label("ResultMeta").text.contains(str(lf.get("paperName", ""))), plane + " result UI populated")
	await _close_main()
	return lf

func _test_classic_planes() -> void:
	var suz := await _run_plane_via_ui("suzanne", "a4", "100", "copy", 28.0, 20.0, 0.0, 0.0)
	var m5 := await _run_plane_via_ui("mach5", "a4", "100", "copy", 40.0, 28.0, 0.0, 0.0)
	var sky := await _run_plane_via_ui("skyking", "a4", "70", "news", 20.0, 15.0, 0.0, 0.0)
	_check(int(suz.get("sampleCount", 0)) > 50 and int(m5.get("sampleCount", 0)) > 50 and int(sky.get("sampleCount", 0)) > 50, "three classic planes have real trajectories")
	_check(float(m5.get("distance", 0.0)) > float(suz.get("distance", 0.0)), "Mach 5 hard throw > Suzanne glide (%.2f > %.2f)" % [float(m5.get("distance", 0.0)), float(suz.get("distance", 0.0))])
	_check(float(sky.get("duration", 0.0)) > float(suz.get("duration", 0.0)) * 0.5, "Sky King endurance flight real (%.2f s)" % float(sky.get("duration", 0.0)))
	print("CLASSIC planes ok: suzanne=%.3fm/%.3fs mach5=%.3fm/%.3fs skyking=%.3fm/%.3fs" % [float(suz.get("distance", 0)), float(suz.get("duration", 0)), float(m5.get("distance", 0)), float(m5.get("duration", 0)), float(sky.get("distance", 0)), float(sky.get("duration", 0))])
	# Reopen once to verify the three classic flights are persisted.
	await _fresh_main()
	_check(int(_st().get("history", []).size()) == 3, "three classic flights persisted in history")
	_check(_st().get("history", [])[0].get("planeId", "") == "skyking", "newest history is skyking")
	await _close_main()

func _test_all_planes_fold_and_mesh() -> void:
	await _fresh_main()
	var planes := ["dart", "suzanne", "mach5", "skyking", "nakamura", "zerofighter", "blackburn"]
	for plane in planes:
		await _press("PlaneButton_" + plane)
		await _press("BeginFoldButton")
		await _continue_fold_to_completion()
		var mesh: Dictionary = _snap().get("fold_mesh", {})
		_check(int(mesh.get("vertices", 0)) > 0 and int(mesh.get("triangles", 0)) > 0 and str(mesh.get("token", "")) != "", plane + " fold mesh built from real buffers")
		await _press("HomeButton")
		_check(_st().get("screen", "") == "home", plane + " back to home")
	print("ALL 7 planes folded through UI with real meshes")

func _test_keyboard_and_invalid_actions() -> void:
	await _fresh_main()
	await _press("PlaneButton_dart")
	await _press("BeginFoldButton")
	# Keyboard Right arrow advances the fold through _unhandled_input.
	var ev := InputEventKey.new()
	ev.keycode = KEY_RIGHT
	ev.pressed = true
	Input.parse_input_event(ev)
	await process_frame
	await process_frame
	_check(int(_st().get("step", 0)) == 1, "keyboard RIGHT advances fold step (step=%d)" % int(_st().get("step", 0)))
	await _continue_fold_to_completion()
	await _press("ToLaunchButton")
	# Invalid action through the scene path: error notice, no stale samples, geometry resyncs.
	await _set_slider("AngleSlider", 20.0)
	await _set_slider("SpeedSlider", 15.0)
	await _press("ThrowButton")
	# T16: reject an invalid action while the flight is still active (in flight).
	var bad_inflight: Dictionary = main._act({"type": "set_throw", "angle": 120.0})
	_check(bad_inflight.get("ok", true) == false and str(bad_inflight.get("error", "")).contains("发射台"), "in-flight invalid action rejected by Go with explicit error: " + str(bad_inflight.get("error", "")))
	_check(_st().get("screen", "") == "flight", "in-flight rejection keeps flight screen for recovery")
	await _press("ReplayButton")
	var old_rev: String = str(_snap().get("play_revision", ""))
	_check(old_rev != "" and main.bridge.samples_chunk(0, 1, old_rev).size() > 0, "recovered flight has live samples before cancel")
	await _press("CancelFlightButton")
	_check(main.bridge.samples_meta().contains("\"ok\":false"), "cancel invalidates bridge samples_meta independently")
	_check(main.bridge.samples_chunk(0, 1, old_rev).size() == 0, "cancel drops stale trajectory samples independently")
	var bad: Dictionary = main._act({"type": "set_throw", "angle": 120.0})
	_check(bad.get("ok", true) == false and str(bad.get("error", "")) != "", "invalid set_throw rejected")
	_check(_status_text_contains("角度") and str(_snap().get("status_tone", "")) == "bad", "invalid action shows error notice")
	_check(_label("Value_Angle").text == "20°" or _label("Value_Angle").text.begins_with("20"), "UI keeps authoritative angle after rejection")
	_check(main.bridge.samples_chunk(0, 1, old_rev).size() == 0, "rejected action leaves stale trajectory dead")
	# Direct invalid bridge call must not crash the app or resurrect samples.
	var raw_bad: Dictionary = JSON.parse_string(main.bridge.fly('{"planeId":"dart","paperId":"a4","gsm":90,"angle":20,"speed":15}'))
	_check(raw_bad.get("ok", true) == false and raw_bad.get("invalidated", false) == true, "bridge rejects gsm 90 and invalidates")
	var raw_ok: Dictionary = JSON.parse_string(main.bridge.session_action('{"type":"throw","bogus":1}'))
	_check(raw_ok.get("ok", true) == false and raw_ok.get("invalidated", false) == true, "session bridge strict JSON error")
	# Scene recovers: launch geometry re-syncs and a throw still works.
	main._launch_mesh_key = ""
	main._refresh_launch_geometry()
	_check(int(_snap().get("launch_mesh", {}).get("vertices", 0)) == 58, "mesh resyncs after invalid bridge call")
	await _press("ThrowButton")
	_check(_st().get("screen", "") == "flight", "flight works after invalid calls")
	await _press("CancelFlightButton")
	await _close_main()


func _test_input_level_hit_regression() -> void:
	await _fresh_main()
	_check(_st().get("screen", "") == "home", "hit regression starts on home")
	# A real mouse press/release through the viewport must hit-test and trigger
	# the button handler (emit_signal bypass used by _press cannot catch layout
	# or hit-rect regressions).
	await _click_button("PlaneButton_dart")
	_check(_st().get("screen", "") == "paper" and _st().get("planeId", "") == "dart", "real mouse click through viewport hits PlaneButton_dart: " + str(_st().get("screen", "")))
	# Disabled button must ignore real mouse input.
	var begin := _btn("BeginFoldButton")
	_check(begin != null, "begin fold button exists")
	begin.disabled = true
	await process_frame
	var center: Vector2 = begin.get_global_rect().get_center()
	var down := InputEventMouseButton.new()
	down.button_index = MOUSE_BUTTON_LEFT
	down.pressed = true
	down.position = center
	down.global_position = center
	main.get_viewport().push_input(down, true)
	await process_frame
	var up := InputEventMouseButton.new()
	up.button_index = MOUSE_BUTTON_LEFT
	up.pressed = false
	up.position = center
	up.global_position = center
	main.get_viewport().push_input(up, true)
	await process_frame
	await process_frame
	_check(_st().get("screen", "") == "paper", "disabled button ignores real mouse click")
	begin.disabled = false
	await _close_main()
	await _reset_save_to_empty()

func _drive_current_main(plane: String, paper: String, gsm: String, grade: String, angle: float, speed: float) -> void:
	await _press("PlaneButton_" + plane)
	await _press("PaperButton_" + paper)
	await _press("WeightButton_" + gsm)
	await _press("GradeButton_" + grade)
	await _press("BeginFoldButton")
	await _continue_fold_to_completion()
	await _press("ToLaunchButton")
	await _set_slider("AngleSlider", angle)
	await _set_slider("SpeedSlider", speed)

func _reset_save_to_empty() -> void:
	await _close_main()
	var save_path := save_dir.path_join("foldfly_save.json")
	var doc := {"schema": 1, "savedAt": "2026-12-24T03:00:00Z", "entries": {}}
	var w := FileAccess.open(save_path, FileAccess.WRITE)
	w.store_string(JSON.stringify(doc))
	w.flush()
	w.close()
	await _fresh_main()

func _test_flight_error_recovery_ui() -> void:
	await _reset_save_to_empty()
	await _drive_current_main("dart", "a4", "80", "copy", 20.0, 15.0)
	await _press("ThrowButton")
	var snap := _snap()
	var old_rev: String = str(snap.get("play_revision", ""))
	var old_mesh_token: String = str(snap.get("flight_mesh", {}).get("token", ""))
	_check(bool(snap.get("play_active", false)) == true and int(snap.get("flight_mesh", {}).get("vertices", 0)) == 58, "flight error setup active with mesh")
	# An invalid action during flight: transaction rolls back in Go AND the scene
	# must stop playback, drop local rows and clear the displayed mesh.
	var bad: Dictionary = main._act({"type": "set_throw", "angle": 999.0})
	_check(bad.get("ok", true) == false, "invalid action during flight rejected")
	snap = _snap()
	_check(bool(snap.get("play_active", true)) == false and bool(snap.get("playing", true)) == false, "failed action stops local playback")
	_check(int(snap.get("play_rows_count", main._play_rows.size())) == 0 and main._play_rows.size() == 0, "failed action clears local playback rows")
	_check(int(snap.get("flight_mesh", {}).get("vertices", 1)) == 0 and str(snap.get("flight_mesh", {}).get("token", "x")) == "", "failed action clears displayed flight mesh")
	_check((snap.get("flight_pose", {}) as Dictionary).is_empty(), "failed action clears displayed pose")
	_check(_status_text_contains("发射台") and str(snap.get("status_tone", "")) == "bad", "failed action shows truthful error")
	_check(main.bridge.samples_chunk(0, 1, old_rev).size() == 0, "failed action kills bridge sample token")
	_check(main.bridge.mesh_vertices(old_mesh_token).size() == 0, "failed action kills bridge mesh token")
	_check(str(main.bridge.samples_meta()).contains('"ok":false'), "bridge samples_meta invalid after failed flight action")
	# Replay from the scene must re-read authoritative samples + exact mesh.
	await _press("ReplayButton")
	snap = _snap()
	var new_rev: String = str(snap.get("play_revision", ""))
	_check(_st().get("screen", "") == "flight" and bool(snap.get("play_active", false)) == true, "replay button recovers flight after error")
	_check(new_rev != "" and new_rev != old_rev, "recovery issues a fresh sample token: " + new_rev)
	_check(int(snap.get("flight_mesh", {}).get("vertices", 0)) == 58 and str(snap.get("flight_mesh", {}).get("token", "")) != "", "recovery rebuilds the exact flight mesh")
	_check(main.bridge.samples_chunk(0, 76, new_rev).size() == 76 * 14 * 8, "recovered samples bytes readable with new token")
	var smeta: Dictionary = JSON.parse_string(str(main.bridge.samples_meta()))
	_check(smeta.get("ok", false) == true and smeta.get("revision", "") == new_rev, "bridge samples_meta matches recovered token")
	await _press("PauseButton")
	await _set_slider("PlaybackSlider", 0.0)
	var p0: Vector3 = (_snap().get("flight_pose", {}) as Dictionary).get("pos", Vector3.ZERO)
	_near(p0.x, 0.0, 1e-6, "recovered pose starts at launch x=0")
	_near(p0.y, 1.5, 1e-6, "recovered pose starts at launch y=1.5")
	await _press("SkipButton")
	_check(_st().get("screen", "") == "result" and int(_st().get("history", []).size()) == 1, "settle after recovery records exactly one flight")
	_near(float(_st().get("lastFlight", {}).get("distance", 0.0)), DART_DISTANCE, 1e-8, "recovered flight result matches frozen baseline")
	await _close_main()

func _test_history_mesh_identity_ui() -> void:
	await _reset_save_to_empty()
	# Flight A: dart (58 mesh vertices).
	await _drive_current_main("dart", "a4", "80", "copy", 20.0, 15.0)
	await _press("ThrowButton")
	await _press("PauseButton")
	await _set_slider("PlaybackSlider", 50.0)
	var dart_mid: Vector3 = (_snap().get("flight_pose", {}) as Dictionary).get("pos", Vector3.ZERO)
	_check(dart_mid.x > 1.0 and dart_mid.y > 0.5, "dart replay mid pose advanced")
	await _press("SkipButton")
	var dart_dist := float(_st().get("lastFlight", {}).get("distance", 0.0))
	_check(_st().get("screen", "") == "result" and int(_st().get("history", []).size()) == 1, "dart history recorded")
	# Flight B: suzanne (different mesh + geometry).
	await _press("HomeFromResultButton")
	await _drive_current_main("suzanne", "a4", "100", "copy", 28.0, 20.0)
	await _press("ThrowButton")
	await _press("PauseButton")
	var suz_verts := int(_snap().get("flight_mesh", {}).get("vertices", 0))
	var suz_token := str(_snap().get("flight_mesh", {}).get("token", ""))
	_check(suz_verts > 0 and suz_verts != 58, "suzanne mesh differs from dart: %d verts" % suz_verts)
	await _press("SkipButton")
	_check(int(_st().get("history", []).size()) == 2, "two flights recorded")
	# Replay older dart from history: must rebuild dart's exact mesh (not reuse suzanne's).
	await _press("HistoryFromResultButton")
	_check(_st().get("screen", "") == "history" and main.find_child("HistoryReplay_1", true, false) != null, "history shows both flights")
	await _press("HistoryReplay_1")
	var snap := _snap()
	_check(_st().get("screen", "") == "flight" and _st().get("planeId", "") == "dart", "replay_1 enters dart flight")
	_check(int(snap.get("flight_mesh", {}).get("vertices", 0)) == 58 and str(snap.get("flight_mesh", {}).get("token", "")) != suz_token, "replayed dart uses rebuilt dart mesh, not suzanne payload")
	var smeta: Dictionary = JSON.parse_string(str(main.bridge.samples_meta()))
	_check(smeta.get("ok", false) == true and smeta.get("geometryDigest", "") == str(_st().get("lastFlight", {}).get("geometryDigest", "")), "replayed dart mesh samples geometryDigest matches")
	_check(smeta.get("meshRevision", "") == str(snap.get("flight_mesh", {}).get("token", "")), "samples_meta binds replayed mesh token")
	await _press("PauseButton")
	await _set_slider("PlaybackSlider", 100.0)
	var ep: Vector3 = (_snap().get("flight_pose", {}) as Dictionary).get("pos", Vector3.ZERO)
	_near(ep.x, dart_dist, 1e-6, "replayed dart pose x=distance")
	_near(ep.y, 0.0, 1e-6, "replayed dart pose landed y=0")
	await _press("SkipButton")
	_check(int(_st().get("history", []).size()) == 2, "replaying history does not add rows")
	# Replay suzanne again: mesh switches back to suzanne geometry.
	await _press("HistoryFromResultButton")
	await _press("HistoryReplay_0")
	snap = _snap()
	_check(_st().get("planeId", "") == "suzanne" and int(snap.get("flight_mesh", {}).get("vertices", 0)) == suz_verts, "replayed suzanne rebuilds suzanne mesh")
	_check(str(snap.get("flight_mesh", {}).get("token", "")) != "", "suzanne replay has mesh token")
	await _press("CancelFlightButton")
	_check(_st().get("screen", "") == "launch", "cancel replay returns to launch")
	await _close_main()
	# Legacy v1 history in the save file: read-only row, disabled replay, file untouched.
	var save_path := save_dir.path_join("foldfly_save.json")
	var legacy_rec := '{"id":"legacy1","createdAt":"2026-12-24T01:00:00Z","planeId":"dart","planeName":"经典尖头机","paperId":"a4","paperName":"A4","gsm":80,"grade":"copy","gradeName":"普通复印纸","distance":14.0,"duration":2.4,"height":3.2,"drift":0,"landed":true,"samples":[{"t":0,"x":0,"y":1.5}]}'
	var legacy_env := '{"version":1,"foldEngineVersion":6,"flightModelVersion":7,"records":[' + legacy_rec + ']}'
	var save_doc := {"schema": 1, "savedAt": "2026-12-24T03:00:00Z", "entries": {"foldfly-flight-history-v1-f6-a7": legacy_env}}
	var save_text := JSON.stringify(save_doc)
	var wf := FileAccess.open(save_path, FileAccess.WRITE)
	wf.store_string(save_text)
	wf.flush()
	wf.close()
	await _fresh_main()
	_check(_st().get("history", []).size() == 1 and _st().get("history", [])[0].get("legacy", false) == true, "legacy v1 history loaded read-only")
	_check(_status_text_contains("隔离") or _status_text_contains("旧版"), "legacy history warning shown: " + str(_snap().get("status", "")))
	await _press("HistoryButton")
	var lr := main.find_child("HistoryReplay_0", true, false) as Button
	_check(lr != null and lr.disabled == true and lr.text == "只读", "legacy history replay button disabled/read-only")
	_check(_label("HistoryTitle_0").text.contains("旧版只读"), "legacy row labelled read-only")
	_check(_btn("ClearHistoryButton").disabled == true, "clear disabled when only legacy rows exist")
	_check(FileAccess.get_file_as_bytes(save_path) == save_text.to_utf8_buffer(), "loading legacy history does not rewrite save file")
	await _press("BackFromHistoryButton")
	await _close_main()
	_check(FileAccess.get_file_as_bytes(save_path) == save_text.to_utf8_buffer(), "legacy save bytes unchanged after closing scene")
	# Re-seed a clean save for the following tests.
	var clean := {"schema": 1, "savedAt": "2026-12-24T03:00:00Z", "entries": {}}
	var cf := FileAccess.open(save_path, FileAccess.WRITE)
	cf.store_string(JSON.stringify(clean))
	cf.flush()
	cf.close()
	print("HISTORY identity/legacy UI checks ok")

func _test_hundred_rounds() -> void:
	await _fresh_main()
	await _press("PlaneButton_dart")
	await _press("BeginFoldButton")
	await _continue_fold_to_completion()
	await _press("ToLaunchButton")
	await _set_slider("AngleSlider", 20.0)
	await _set_slider("SpeedSlider", 15.0)
	var rounds := 100
	var t0 := Time.get_ticks_msec()
	var ok := 0
	var save_failed_rounds := 0
	for i in rounds:
		await _press("ThrowButton")
		if _st().get("screen", "") != "flight":
			break
		await _press("SkipButton")
		if _st().get("screen", "") != "result":
			break
		if bool(_snap().get("save_failed", true)):
			save_failed_rounds += 1
		if i % 5 == 0:
			await _press("ReplayLastButton")
			await _press("CancelFlightButton")
		else:
			await _press("PlayAgainButton")
		if _st().get("screen", "") != "launch":
			break
		if bool(_snap().get("save_failed", true)):
			save_failed_rounds += 1
		ok += 1
	var elapsed := Time.get_ticks_msec() - t0
	var st := _st()
	_check(ok == rounds, "100 repeated throw/settle/play-again rounds completed (%d)" % ok)
	_check(int(st.get("history", []).size()) == 20, "history capped at 20 after 100 rounds")
	_check(st.get("screen", "") == "launch", "back on launch after 100 rounds")
	_check(save_failed_rounds == 0 and bool(_snap().get("save_failed", true)) == false, "no save failures in any of the 100 rounds (accumulated=%d)" % save_failed_rounds)
	var save_size := FileAccess.get_file_as_string(save_dir.path_join("foldfly_save.json")).length()
	print("STRESS 100 rounds elapsed_ms=%d history=%d save_bytes=%d" % [elapsed, int(st.get("history", []).size()), save_size])
	_check(save_size > 1000 and save_size < 4 * 1024 * 1024, "save file size sane: %d" % save_size)
	# Every row in capped history remains valid and distinct.
	var ids := {}
	for h in st.get("history", []):
		ids[h.get("id", "")] = true
		_check(float(h.get("distance", 0.0)) > 0.0, "history row distance positive")
	_check(ids.size() == 20, "20 distinct history ids")
	await _close_main()

func _test_corrupt_and_lock_main_level() -> void:
	# 1. Corrupt main + valid backup: reopen recovers backup and warns; next save archives corrupt file.
	var save_path := save_dir.path_join("foldfly_save.json")
	var bak_path := save_dir.path_join("foldfly_save.json.bak")
	_check(FileAccess.file_exists(bak_path), "backup exists from 100-round saves")
	var bak_text := FileAccess.get_file_as_string(bak_path)
	var f := FileAccess.open(save_path, FileAccess.WRITE)
	f.store_string("{corrupt main")
	f.flush()
	f.close()
	await _fresh_main()
	_check(_status_text_contains("备份") and str(_snap().get("status_tone", "")) == "warn", "corrupt main shows backup recovery warning: " + str(_snap().get("status", "")))
	_check(int(_st().get("history", []).size()) >= 1, "history recovered from backup")
	# Trigger a save via draft; corrupt main should be archived, good backup preserved.
	await _press("PlaneButton_dart")
	await _press("BeginFoldButton")
	var archived := 0
	for fn in DirAccess.get_files_at(save_dir):
		if fn.begins_with("foldfly_save.corrupt-"):
			archived += 1
	_check(archived >= 1, "corrupt main archived on next save")
	_check(FileAccess.get_file_as_string(bak_path) == bak_text, "valid backup preserved after corrupt main archive")
	_check(JSON.parse_string(FileAccess.get_file_as_string(save_path)).get("entries", {}).size() > 0, "new main valid after archive")
	await _close_main()

	# 2. Real foreign OS lock held by an independent helper process: app opens
	# read-only, shows a persistent notice/badge, and dirty actions roll back.
	var ctl := "/tmp/foldfly-play-lock-" + str(OS.get_process_id())
	DirAccess.make_dir_recursive_absolute(ctl)
	var ready := ctl.path_join("ready")
	var stop := ctl.path_join("stop")
	var script_path := ProjectSettings.globalize_path("res://tests/lock_holder.gd")
	var project_path := ProjectSettings.globalize_path("res://")
	var pid := OS.create_process(OS.get_executable_path(), ["--headless", "--path", project_path, "--script", script_path, "--", save_dir, ready, stop])
	_check(pid > 0, "spawned holder process for main-level lock test")
	var deadline := Time.get_ticks_msec() + 8000
	while Time.get_ticks_msec() < deadline and not (FileAccess.file_exists(ready) and FileAccess.get_file_as_string(ready) != ""):
		OS.delay_msec(20)
	var holder: Dictionary = JSON.parse_string(FileAccess.get_file_as_string(ready)) if FileAccess.file_exists(ready) else {}
	_check(holder is Dictionary and holder.get("locked", false) == true, "holder acquired OS lock")
	var disk_before := FileAccess.get_file_as_bytes(save_path)
	await _fresh_main()
	_check(bool(_snap().get("read_only", false)) == true, "foreign OS lock makes app read-only")
	_check(_label("ReadOnlyBadge").visible == true, "read-only badge visible")
	_check(_status_text_contains("只读") and _status_text_contains("OS 文件锁"), "read-only status explains active OS lock: " + str(_snap().get("status", "")))
	await _press("PlaneButton_dart")
	await _press("BeginFoldButton")
	# begin_fold is dirty => transaction rollback: still on paper screen, no fake save.
	_check(_st().get("screen", "") == "paper" and _panel("PaperPanel").visible, "read-only dirty action rolled back to paper")
	_check(_status_text_contains("回滚") and _status_text_contains("只读"), "read-only dirty action error is truthful: " + str(_snap().get("status", "")))
	var disk_after := FileAccess.get_file_as_bytes(save_path)
	_check(disk_after == disk_before, "read-only app never overwrites save")
	# Non-dirty navigation/selection still works in read-only.
	await _press("WeightButton_100")
	_check(float(_st().get("gsm", 0)) == 100.0 and _st().get("screen", "") == "paper", "read-only non-dirty selection works")
	await _close_main()
	# Release holder cleanly.
	var sf := FileAccess.open(stop, FileAccess.WRITE)
	sf.store_string("go")
	sf.close()
	# Poll reopening until the holder has released the OS lock (no fixed sleep).
	var released := false
	var release_deadline := Time.get_ticks_msec() + 5000
	var attempts := 0
	while Time.get_ticks_msec() < release_deadline and attempts < 250:
		attempts += 1
		await _fresh_main()
		if bool(_snap().get("read_only", true)) == false:
			released = true
			break
		await _close_main()
		OS.delay_msec(20)
	_check(released, "lock acquired after holder exit (polled %d attempts)" % attempts)
	# 3. A fresh writable main can save after the holder released the lock.
	await _press("PlaneButton_dart")
	await _press("BeginFoldButton")
	_check(_st().get("screen", "") == "fold" and _panel("FoldPanel").visible, "writable after lock released")
	_check(_label("ReadOnlyBadge").visible == false, "read-only badge hidden when locked")
	await _close_main()
	# 4. Legacy lock directory (stage-2) is refused conservatively, never removed.
	var legacy := save_dir.path_join("foldfly_save.lock")
	DirAccess.make_dir_recursive_absolute(legacy)
	var lf := FileAccess.open(legacy.path_join("owner.json"), FileAccess.WRITE)
	lf.store_string(JSON.stringify({"pid": 99999999}))
	lf.close()
	await _fresh_main()
	_check(bool(_snap().get("read_only", false)) == true and _status_text_contains("旧版"), "legacy lock dir refused conservatively: " + str(_snap().get("status", "")))
	await _close_main()
	_check(DirAccess.dir_exists_absolute(legacy), "legacy lock directory not removed")
	DirAccess.remove_absolute(legacy.path_join("owner.json"))
	DirAccess.remove_absolute(legacy)
	var final_save: Dictionary = JSON.parse_string(FileAccess.get_file_as_string(save_path))
	var entry_keys: Array = final_save.get("entries", {}).keys()
	print("SAVE content: file_bytes=%d keys=%s" % [FileAccess.get_file_as_string(save_path).length(), str(entry_keys)])
	print("CORRUPT/LOCK main-level checks ok")


# --- stage 3 P1: real drag / undo-redo / animation / launch controls --------

func _push_mouse_at(global_pos: Vector2, pressed: bool) -> void:
	var ev := InputEventMouseButton.new()
	ev.position = global_pos
	ev.global_position = global_pos
	ev.button_index = MOUSE_BUTTON_LEFT
	ev.pressed = pressed
	ev.button_mask = MOUSE_BUTTON_MASK_LEFT if pressed else 0
	main.get_viewport().push_input(ev, true)
	await process_frame
	await process_frame

func _push_motion_at(global_pos: Vector2) -> void:
	var ev := InputEventMouseMotion.new()
	ev.position = global_pos
	ev.global_position = global_pos
	ev.button_mask = MOUSE_BUTTON_MASK_LEFT
	main.get_viewport().push_input(ev, true)
	await process_frame
	await process_frame

func _canvas_global_frac(canvas: Control, frac: Vector2) -> Vector2:
	return canvas.get_global_transform() * canvas.sheet_px_from_frac(frac)

func _snap_entries() -> Dictionary:
	var st := _json_local(str(main.bridge.session_storage()))
	return st.get("entries", {})

func _json_local(raw: String) -> Dictionary:
	var p = JSON.parse_string(raw)
	return p if typeof(p) == TYPE_DICTIONARY else {}

func _target_fracs(tgt: Dictionary) -> Dictionary:
	var w := float(_st().get("paperWidth", 0.21))
	var h := float(_st().get("paperHeight", 0.297))
	var g: Array = tgt.get("grabPoint", [0.0, 0.0])
	var tg: Array = tgt.get("targetPoint", [0.0, 0.0])
	return {"grab": Vector2(float(g[0]) / w, float(g[1]) / h), "target": Vector2(float(tg[0]) / w, float(tg[1]) / h)}

func _test_fold_drag_undo_redo_ui() -> void:
	await _reset_save_to_empty()
	await _press("PlaneButton_dart")
	await _press("BeginFoldButton")
	var canvas := main.find_child("FoldCanvas", true, false) as Control
	_check(canvas != null and canvas.is_visible_in_tree(), "fold canvas visible")
	var tgt = _st().get("target", null)
	_check(typeof(tgt) == TYPE_DICTIONARY and not (tgt as Dictionary).is_empty(), "step 0 exposes real drag target")
	_check(str(tgt.get("hint", "")) != "", "target hint present: " + str(tgt.get("hint", "")))
	_check(_label("FoldTargetHint").text.contains("拖拽提示"), "target hint label shown")
	_check(_btn("FoldUndoButton").disabled and _btn("FoldRedoButton").disabled, "undo/redo disabled initially")
	await process_frame
	await process_frame
	var fr := _target_fracs(tgt)
	# 1) Press far outside the moving face and grab radius: ignored, no change.
	var before_entries := JSON.stringify(_snap_entries())
	var miss_local: Vector2 = canvas.sheet_px_from_frac(Vector2(0.95, 0.92))
	var g_miss: Vector2 = canvas.get_global_transform() * miss_local
	await _push_mouse_at(g_miss, true)
	await _push_mouse_at(g_miss, false)
	_check(_st().get("step", -1) == 0 and _st().get("subOp", -1) == 0, "press on non-target region leaves cursor unchanged")
	_check(JSON.stringify(_snap_entries()) == before_entries, "ignored press does not touch storage")
	# 2) Real grab but too-short pull: Go EvaluateDrag rejects, state/storage unchanged.
	var g_grab := _canvas_global_frac(canvas, fr["grab"])
	var g_targ := _canvas_global_frac(canvas, fr["target"])
	var short_p := g_grab.lerp(g_targ, 0.25)
	await _push_mouse_at(g_grab, true)
	_check(bool(_snap().get("fold_dragging", false)) == true, "press on grab point starts drag")
	await _push_motion_at(short_p)
	await _push_mouse_at(short_p, false)
	_check(_st().get("screen", "") == "fold" and _st().get("step", -1) == 0 and _st().get("subOp", -1) == 0, "short drag rejected: cursor unchanged")
	_check(_status_text_contains("未到折叠位置"), "short drag shows non-committing hint: " + str(_snap().get("status", "")))
	_check(JSON.stringify(_snap_entries()) == before_entries, "short drag does not save draft")
	# 3) Wrong direction pull: rejected.
	var wrong_p := g_grab - (g_targ - g_grab) * 0.35
	await _push_mouse_at(g_grab, true)
	await _push_motion_at(wrong_p)
	await _push_mouse_at(wrong_p, false)
	_check(_st().get("step", -1) == 0 and _st().get("subOp", -1) == 0 and _status_text_contains("未到折叠位置"), "wrong-direction drag rejected")
	# 4) Drag to the target: commits sub-operation step0 -> cursor {1,0} with real geometry.
	await _push_mouse_at(g_grab, true)
	await _push_motion_at(g_grab.lerp(g_targ, 0.6))
	await _push_motion_at(g_targ)
	await _push_mouse_at(g_targ, false)
	_check(int(_st().get("step", -1)) == 1 and int(_st().get("subOp", -1)) == 0, "drag to target commits first fold (step1 sub0)")
	_check(_status_text_contains("精度 100%") or _status_text_contains("折叠已记录"), "accepted drag shows quality notice: " + str(_snap().get("status", "")))
	_check(not _btn("FoldUndoButton").disabled, "undo enabled after commit")
	_check(int(_snap().get("fold_canvas", {}).get("layers", 0)) >= 2, "canvas shows real folded layers after drag")
	_check(JSON.stringify(_snap_entries()) != before_entries, "accepted drag persists draft")
	# 5) Unfold step1 via drag (unfold target has reversed grab/target).
	tgt = _st().get("target", null)
	_check(typeof(tgt) == TYPE_DICTIONARY and bool(tgt.get("isUnfold", false)), "cursor {1,0} target is unfold")
	fr = _target_fracs(tgt)
	g_grab = _canvas_global_frac(canvas, fr["grab"])
	g_targ = _canvas_global_frac(canvas, fr["target"])
	await _push_mouse_at(g_grab, true)
	await _push_motion_at(g_targ)
	await _push_mouse_at(g_targ, false)
	_check(int(_st().get("step", -1)) == 2 and int(_st().get("subOp", -1)) == 0, "unfold drag advances to step2 sub0")
	_check(_status_text_contains("展开完成"), "unfold notice shown: " + str(_snap().get("status", "")))
	# 6) Multi-op step2 subOp0 with a small miss: miss becomes real crease offset.
	tgt = _st().get("target", null)
	_check(int(tgt.get("opCount", 0)) == 2 and int(tgt.get("subOp", 0)) == 0, "step2 exposes first of two sub-ops")
	fr = _target_fracs(tgt)
	var w := float(_st().get("paperWidth", 0.21))
	var h := float(_st().get("paperHeight", 0.297))
	var miss_frac: Vector2 = fr["target"] + Vector2(0.003 / w, 0.002 / h)
	g_grab = _canvas_global_frac(canvas, fr["grab"])
	g_targ = _canvas_global_frac(canvas, miss_frac)
	await _push_mouse_at(g_grab, true)
	await _push_motion_at(g_targ)
	await _push_mouse_at(g_targ, false)
	_check(int(_st().get("step", -1)) == 2 and int(_st().get("subOp", -1)) == 1, "missed drag within snap commits subOp1")
	var adj: Dictionary = _st().get("adjustments", {})
	_check(adj.has("2:0"), "sub-op miss stored as real crease offset key 2:0: " + str(adj.keys()))
	var digest_with_adj := str(_snap().get("fold_layers_report", {}).get("digest", ""))
	_check(_is_hex64(digest_with_adj), "digest available after adjusted fold")
	var no_adj_req := {"planeId": str(_st().get("planeId", "")), "paperId": str(_st().get("paperId", "")), "upToStep": int(_st().get("step", 0)), "subOp": int(_st().get("subOp", 0))}
	var no_adj_state := _json_local(str(main.bridge.fold_state(JSON.stringify(no_adj_req))))
	var no_adj_digest := str(no_adj_state.get("digest", ""))
	_check(no_adj_state.get("ok", false) == true and _is_hex64(no_adj_digest) and no_adj_digest != digest_with_adj, "crease offset changes real Go geometry digest vs no-offset baseline (%s vs %s)" % [no_adj_digest, digest_with_adj])
	# 7) Undo removes the offset sub-op; redo restores cursor + offset + digest.
	await _press("FoldUndoButton")
	_check(int(_st().get("subOp", -1)) == 0 and not (_st().get("adjustments", {}) as Dictionary).has("2:0"), "undo reverts subOp and drops its offset")
	_check(not _btn("FoldRedoButton").disabled, "redo enabled after undo")
	await _press("FoldRedoButton")
	_check(int(_st().get("subOp", -1)) == 1 and (_st().get("adjustments", {}) as Dictionary).has("2:0"), "redo restores subOp and offset")
	_check(str(_snap().get("fold_layers_report", {}).get("digest", "")) == digest_with_adj, "redo restores identical Go state digest")
	# 8) Undo twice -> step1 sub0; redo twice -> adjusted subOp1; finish and verify history replay.
	await _press("FoldUndoButton")
	await _press("FoldUndoButton")
	_check(int(_st().get("step", -1)) == 1 and int(_st().get("subOp", -1)) == 0, "second undo returns to step1 sub0")
	await _press("FoldRedoButton")
	await _press("FoldRedoButton")
	_check(int(_st().get("step", -1)) == 2 and int(_st().get("subOp", -1)) == 1 and (_st().get("adjustments", {}) as Dictionary).has("2:0"), "double redo restores adjusted subOp1")
	await _continue_fold_to_completion()
	await _press("ToLaunchButton")
	await _set_slider("AngleSlider", 20.0)
	await _set_slider("SpeedSlider", 15.0)
	await _press("ThrowButton")
	await _press("PauseButton")
	var flight_snap := _snap()
	var flight_verts := int(flight_snap.get("flight_mesh", {}).get("vertices", 0))
	var flight_geom := str(_st().get("lastFlight", {}).get("geometryDigest", ""))
	_check(flight_verts > 0 and flight_geom.length() == 64, "adjusted flight mesh + geometry digest present")
	await _press("SkipButton")
	_check(_st().get("screen", "") == "result" and int(_st().get("history", []).size()) == 1, "adjusted fold flight settled")
	var hist_env := _json_local(str(_snap_entries().get("foldfly-flight-history-v1-f6-a7", "{}")))
	var recs: Array = hist_env.get("records", [])
	_check(recs.size() == 1 and (recs[0].get("adjustments", {}) as Dictionary).has("2:0"), "history record freezes adjustment 2:0")
	await _press("HistoryFromResultButton")
	await _press("HistoryReplay_0")
	await _press("PauseButton")
	var rep_snap := _snap()
	_check(int(rep_snap.get("flight_mesh", {}).get("vertices", 0)) == flight_verts and str(_st().get("lastFlight", {}).get("geometryDigest", "")) == flight_geom, "history replay rebuilds exact adjusted mesh")
	_check((_st().get("adjustments", {}) as Dictionary).has("2:0"), "history replay restores frozen adjustments in state")
	await _press("CancelFlightButton")
	await _close_main()
	print("DRAG/UNDO/REDO UI checks ok")

func _test_fold_animation_and_auto_cancel_ui() -> void:
	await _reset_save_to_empty()
	await _press("PlaneButton_dart")
	await _press("BeginFoldButton")
	_check(bool(_snap().get("reduce_motion", true)) == true, "playthrough starts with FOLDFLY_REDUCE_MOTION=1")
	await _press("FoldMotionButton")
	_check(_btn("FoldMotionButton").text == "动画：开" and bool(_snap().get("reduce_motion", true)) == false, "motion toggle enables animation")
	await _press("FoldNextButton")
	var snap := _snap()
	_check(bool(snap.get("fold_animating", false)) == true and int(snap.get("fold_anim_frames", 0)) > 0, "fold_next starts real 800ms Go-frame animation")
	var samples: Array = main.find_child("FoldCanvas", true, false).get("anim_frames")
	var middle = samples[samples.size() >> 1] if not samples.is_empty() else null
	_check(middle is Array and not middle.is_empty() and middle[0].get("points", []).size() >= 3,
		"fold canvas receives drawable polygons at the animation midpoint")
	_check(_btn("FoldNextButton").disabled and _btn("FoldPrevButton").disabled, "fold controls disabled while animating")
	var t0 := Time.get_ticks_msec()
	await create_timer(0.32).timeout
	var mid_prog := float(_snap().get("fold_anim_progress", 0.0))
	_check(mid_prog > 0.15 and mid_prog < 0.85, "animation progress mid-way: %.2f" % mid_prog)
	while bool(_snap().get("fold_animating", false)) and Time.get_ticks_msec() - t0 < 2500:
		await process_frame
	var elapsed := Time.get_ticks_msec() - t0
	_check(bool(_snap().get("fold_animating", true)) == false, "animation completes")
	_check(elapsed >= 650 and elapsed <= 1300, "800ms animation real duration ~0.8s: %d ms" % elapsed)
	_check(int(_st().get("step", -1)) == 1 and int(_snap().get("fold_canvas", {}).get("layers", 0)) >= 2, "animation ends on the new kernel layers")
	_check(not _btn("FoldNextButton").disabled, "controls re-enabled after animation")
	await _press("FoldMotionButton")
	_check(_btn("FoldMotionButton").text == "动画：关", "motion toggle disables animation")
	await _press("FoldNextButton")
	_check(bool(_snap().get("fold_animating", true)) == false and int(_st().get("step", -1)) == 2, "reduce motion applies fold immediately")
	# Auto demo + screen switch during animation: stale timer/animation must not act after leaving.
	await _press("FoldMotionButton")
	await _press("FoldResetButton")
	_check(int(_st().get("step", -1)) == 0, "reset before auto test")
	await _press("FoldAutoButton")
	_check(bool(_snap().get("auto_running", false)) == true, "auto running")
	var started := Time.get_ticks_msec()
	while not bool(_snap().get("fold_animating", false)) and Time.get_ticks_msec() - started < 2500:
		await process_frame
	_check(bool(_snap().get("fold_animating", false)) == true, "auto tick started a fold animation")
	var cursor_at_leave := "%d:%d" % [int(_st().get("step", 0)), int(_st().get("subOp", 0))]
	await _press("HomeButton")
	_check(_st().get("screen", "") == "home", "left fold during animation")
	_check(bool(_snap().get("auto_running", true)) == false and bool(_snap().get("fold_animating", true)) == false, "leaving fold stops auto and cancels animation")
	await create_timer(1.6).timeout
	_check(_st().get("screen", "") == "home" and ("%d:%d" % [int(_st().get("step", 0)), int(_st().get("subOp", 0))]) == cursor_at_leave, "stale auto timer did not act after leaving fold")
	await _press("ResumeDraftButton")
	_check(_st().get("screen", "") == "fold" and ("%d:%d" % [int(_st().get("step", 0)), int(_st().get("subOp", 0))]) == cursor_at_leave, "resume restores cursor committed before leaving")
	_check(_panel("FoldPanel").visible and _panel("HomePanel").visible == false, "only fold panel visible after resume")
	await _close_main()
	print("FOLD animation/motion/auto-cancel UI checks ok")

func _test_launch_trim_preview_charge_ui() -> void:
	await _reset_save_to_empty()
	await _press("PlaneButton_dart")
	await _press("PaperButton_a4")
	await _press("WeightButton_80")
	await _press("GradeButton_copy")
	await _press("BeginFoldButton")
	await _continue_fold_to_completion()
	await _press("ToLaunchButton")
	await _set_slider("AngleSlider", 20.0)
	await _set_slider("SpeedSlider", 15.0)
	var snap := _snap()
	_check(str(snap.get("preview_label", "")).contains("预演（Go 样本，不写入历史）"), "preview label shown: " + str(snap.get("preview_label", "")))
	_check(int(snap.get("preview_points", 0)) == 76, "preview path has 76 real Go samples")
	var prev0 := _json_local(str(main.bridge.preview(JSON.stringify(main._fly_request_dict()))))
	_check(prev0.get("ok", false) == true and absf(float(prev0.get("distance", 0.0)) - DART_DISTANCE) < 0.2, "preview matches dart baseline magnitude")
	_check(int(_st().get("history", []).size()) == 0, "preview does not add history")
	var entries_before := JSON.stringify(_snap_entries())
	_check(_slider("TrimDihedralLeftSlider").min_value == -20.0 and _slider("TrimDihedralLeftSlider").max_value == 20.0, "trim dihedral bounds ±20")
	_check(_slider("TrimWingletSlider").min_value == -90.0 and _slider("TrimWingletSlider").max_value == 90.0, "trim winglet bounds ±90")
	_check(_slider("TrimTrailingEdgeSlider").min_value == -10.0 and _slider("TrimTrailingEdgeSlider").max_value == 10.0, "trim trailing bounds ±10")
	var digest_before := str(prev0.get("requestDigest", ""))
	await _set_slider("TrimDihedralLeftSlider", 10.0)
	await _set_slider("TrimDihedralRightSlider", 10.0)
	await _set_slider("TrimWingletSlider", 15.0)
	await _set_slider("TrimTrailingEdgeSlider", 2.0)
	var trim_state: Dictionary = _st().get("trim", {})
	_check(float(trim_state.get("dihedralLeft", 0)) == 10.0 and float(trim_state.get("dihedralRight", 0)) == 10.0 and float(trim_state.get("winglet", 0)) == 15.0 and float(trim_state.get("trailingEdge", 0)) == 2.0, "trim state matches sliders")
	_check(_label("TrimValue_DihedralLeft").text == "+10.0°" and _label("TrimValue_Winglet").text == "+15°", "trim value labels update")
	var prev1 := _json_local(str(main.bridge.preview(JSON.stringify(main._fly_request_dict()))))
	_check(str(prev1.get("requestDigest", "")) != digest_before and float(prev1.get("distance", 0.0)) != float(prev0.get("distance", 0.0)), "trim changes real preview request digest + distance")
	_check(JSON.stringify(_snap_entries()) == entries_before, "preview/slider changes do not persist until a dirty action")
	var bad_trim: Dictionary = main._act({"type": "set_trim", "trim": {"dihedralLeft": 25.0}})
	_check(bad_trim.get("ok", true) == false, "out-of-range trim rejected")
	_check(float(_st().get("trim", {}).get("dihedralLeft", 0)) == 10.0, "invalid trim keeps previous trim")
	await _press("ThrowButton")
	await _press("PauseButton")
	var trim_dist := float(_st().get("lastFlight", {}).get("distance", 0.0))
	_check(absf(trim_dist - float(prev1.get("distance", 0.0))) < 1e-6, "actual throw distance matches Go preview for same trim")
	_check(absf(trim_dist - DART_DISTANCE) > 1e-4, "trim changes flight result versus zero trim")
	await _press("SkipButton")
	var rec: Dictionary = _json_local(str(_snap_entries().get("foldfly-flight-history-v1-f6-a7", "{}"))).get("records", [])[0]
	_check(float(rec.get("trim", {}).get("dihedralLeft", 0)) == 10.0 and float(rec.get("trim", {}).get("winglet", 0)) == 15.0, "history record freezes trim")
	await _press("HistoryFromResultButton")
	var trim_before_replay: Dictionary = (_st().get("trim", {}) as Dictionary).duplicate()
	await _press("HistoryReplay_0")
	_check(float(_st().get("trim", {}).get("winglet", 0)) == 15.0 and _st().get("trim", {}) == trim_before_replay, "history replay restores frozen trim and keeps active trim unchanged")
	await _press("PauseButton")
	await _set_slider("PlaybackSlider", 100.0)
	var ep: Vector3 = (_snap().get("flight_pose", {}) as Dictionary).get("pos", Vector3.ZERO)
	_near(ep.x, trim_dist, 1e-6, "trim replay final pose matches recorded distance")
	await _press("SkipButton")
	# Charge pad: real pointer drag mapped by Go throwcontrol; short pull cancels.
	await _press("PlayAgainButton")
	await _set_slider("TrimDihedralLeftSlider", 0.0)
	await _set_slider("TrimDihedralRightSlider", 0.0)
	await _set_slider("TrimWingletSlider", 0.0)
	await _set_slider("TrimTrailingEdgeSlider", 0.0)
	var pad := main.find_child("ChargePad", true, false) as Control
	_check(pad != null and pad.is_visible_in_tree(), "charge pad visible on launch")
	await process_frame
	var anchor_local: Vector2 = pad.anchor_local()
	var anchor_g: Vector2 = pad.get_global_transform() * anchor_local
	var hist_before := int(_st().get("history", []).size())
	await _push_mouse_at(anchor_g, true)
	await _push_motion_at(anchor_g + Vector2(-10, 4))
	await _push_mouse_at(anchor_g + Vector2(-10, 4), false)
	_check(_st().get("screen", "") == "launch" and int(_st().get("history", []).size()) == hist_before, "short charge pull does not throw")
	_check(_status_text_contains("未投掷") or _status_text_contains("拉回距离不足"), "short pull shows truthful hint: " + str(_snap().get("status", "")))
	var pull := Vector2(-120.0, 40.0)
	var expected := _json_local(str(main.bridge.throw_control(anchor_local.x, anchor_local.y, anchor_local.x + pull.x, anchor_local.y + pull.y)))
	_check(expected.get("ok", false) == true and expected.get("ready", false) == true, "Go throw_control marks pull ready: " + str(expected))
	await _push_mouse_at(anchor_g, true)
	await _push_motion_at(anchor_g + pull * 0.5)
	await _push_motion_at(anchor_g + pull)
	_check(bool(_snap().get("charge_active", false)) == true, "charge drag active during pull")
	await _push_mouse_at(anchor_g + pull, false)
	_check(_st().get("screen", "") == "flight", "ready charge release throws into flight")
	var lf: Dictionary = _st().get("lastFlight", {})
	_check(float(lf.get("angle", -1)) == float(expected.get("angle", -2)) and float(lf.get("speed", -1)) == float(expected.get("speed", -2)), "charged throw uses Go throw_control angle/speed (%.0f°/%.0f m/s)" % [float(lf.get("angle", 0)), float(lf.get("speed", 0))])
	_check(int(_st().get("history", []).size()) == hist_before, "flight does not record history until settle")
	await _press("SkipButton")
	_check(int(_st().get("history", []).size()) == hist_before + 1, "charged flight settles once")
	await _close_main()
	print("LAUNCH trim/preview/charge UI checks ok")

func _contrast_ratio(a: Color, b: Color) -> float:
	var la := _rel_lum(a)
	var lb := _rel_lum(b)
	var hi := maxf(la, lb)
	var lo := minf(la, lb)
	return (hi + 0.05) / (lo + 0.05)

func _rel_lum(c: Color) -> float:
	var conv := func(v: float) -> float:
		return v / 12.92 if v <= 0.03928 else pow((v + 0.055) / 1.055, 2.4)
	return 0.2126 * conv.call(c.r) + 0.7152 * conv.call(c.g) + 0.0722 * conv.call(c.b)

func _test_accessibility_focus_contrast_layout() -> void:
	var paper: Color = Tokens.PAPER
	_check(_contrast_ratio(Tokens.INK, paper) >= 7.0, "ink on paper contrast >= 7 (%.2f)" % _contrast_ratio(Tokens.INK, paper))
	_check(_contrast_ratio(Tokens.PENCIL, paper) >= 4.0, "pencil on paper contrast >= 4 (%.2f)" % _contrast_ratio(Tokens.PENCIL, paper))
	_check(_contrast_ratio(Tokens.mark_red_text(), paper) >= 4.5, "mark-red text shade on paper contrast >= 4.5 (%.2f)" % _contrast_ratio(Tokens.mark_red_text(), paper))
	var gold_text: Color = Tokens.GOLD.darkened(0.38)
	_check(_contrast_ratio(gold_text, paper) >= 4.5, "dark gold text on paper contrast >= 4.5 (%.2f)" % _contrast_ratio(gold_text, paper))
	await _reset_save_to_empty()
	_check(_btn("PlaneButton_dart").focus_mode != Control.FOCUS_NONE, "buttons are keyboard focusable")
	await _press("PlaneButton_dart")
	_check(_btn("BeginFoldButton").focus_mode != Control.FOCUS_NONE, "paper screen primary action focusable")
	_btn("BeginFoldButton").grab_focus()
	await process_frame
	_check(_btn("BeginFoldButton").has_focus(), "grab_focus moves keyboard focus")
	_btn("BeginFoldButton").release_focus()
	await _press("BackToHomeFromPaper")
	await _press("PlaneButton_zerofighter")
	await _layout_at(Vector2i(960, 620), "paper-narrow-zerofighter")
	for nm in ["PaperTitle"]:
		var l := main.find_child(nm, true, false) as Label
		if l != null and l.is_visible_in_tree():
			var r := l.get_global_rect()
			_check(r.end.x <= root.get_visible_rect().size.x + 2.0, "%s fits narrow width: %s" % [nm, str(r)])
	await _layout_at(Vector2i(1280, 720), "a11y-restore")
	await _close_main()

func _sha_file(path: String) -> String:
	# 012-4 #5: a missing/unreadable file must never hash as empty bytes and
	# compare equal to another missing file.
	if not FileAccess.file_exists(path):
		return "missing:" + path
	var ctx := HashingContext.new()
	ctx.start(HashingContext.HASH_SHA256)
	ctx.update(FileAccess.get_file_as_bytes(path))
	return ctx.finish().hex_encode()

func _sha_text(text: String) -> String:
	var ctx := HashingContext.new()
	ctx.start(HashingContext.HASH_SHA256)
	ctx.update(text.to_utf8_buffer())
	return ctx.finish().hex_encode()

func _write_text(path: String, text: String) -> void:
	var f := FileAccess.open(path, FileAccess.WRITE)
	if f == null:
		_check(false, "cannot write " + path)
		return
	f.store_string(text)
	f.flush()
	f.close()

func _read_text(path: String) -> String:
	if not FileAccess.file_exists(path):
		return ""
	var f := FileAccess.open(path, FileAccess.READ)
	if f == null:
		return ""
	var t := f.get_as_text()
	f.close()
	return t

# Stage 4 P0 (UI layer): real faults injected into the Go Store cross the bridge
# into the native UI. Verifies dir_sync warning, verify_final unconfirmed
# freeze + reload button, tampered-main reload refusal with real byte/hash
# checks, digest recovery, post-recovery save + backup rotation, duplicate
# settle and restart uniqueness.
func _test_persistence_fault_ui() -> void:
	await _reset_save_to_empty()
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "1")
	var main_path := save_dir.path_join("foldfly_save.json")
	var bak_path := save_dir.path_join("foldfly_save.json.bak")
	# Real UI buttons: plane → paper → begin fold.
	await _press("PlaneButton_dart")
	await _press("PaperButton_a4")
	await _press("WeightButton_80")
	await _press("GradeButton_copy")
	await _press("BeginFoldButton")
	var armed := _json_local(str(main.bridge.store_set_fault("dir_sync")))
	_check(armed.get("ok", false), "ui fault arm dir_sync")
	var main_before := _sha_file(main_path)
	await _press("FoldNextButton")
	var snap := _snap()
	_check(int(_st().get("step", -1)) == 1 and _sha_file(main_path) != main_before, "dir_sync save adopted step and wrote main")
	_check(_status_text_contains("目录同步失败") and str(snap.get("status_tone", "")) == "warn", "dir_sync warning shown as warn: " + str(snap.get("status", "")))
	_check(not bool(snap.get("persist_frozen", true)) and not bool(snap.get("reload_button_visible", true)) and not bool(snap.get("frozen_badge_visible", true)), "dir_sync warning does not freeze UI")
	var pds: Dictionary = snap.get("persistence", {})
	_check(pds.get("status", "") == "saved" and pds.get("confirmed", false), "dir_sync UI persistence structured saved+confirmed")
	main.bridge.store_set_fault("")
	await _continue_fold_to_completion()
	await _press("ToLaunchButton")
	await _set_slider("AngleSlider", 20.0)
	await _set_slider("SpeedSlider", 15.0)
	await _press("ThrowButton")
	_check(_st().get("screen", "") == "flight", "ui flight active before fault")
	var pre_settle_sha := _sha_file(main_path)
	# Inject verify_final failure: the settle publishes but cannot be confirmed.
	_check(_json_local(str(main.bridge.store_set_fault("verify_final"))).get("ok", false), "ui fault arm verify_final")
	await _press("SkipButton")
	snap = _snap()
	var p: Dictionary = snap.get("persistence", {})
	var main_sha := _sha_file(main_path)
	var bak_sha := _sha_file(bak_path)
	_check(_st().get("screen", "") == "result" and int(_st().get("history", []).size()) == 1, "unconfirmed settle shows result with 1 record")
	_check(str(_st().get("notice", "")) != "" and bool(snap.get("persist_frozen", false)) == true, "unconfirmed settle adopts state in UI")
	_check(bool(snap.get("persist_frozen", false)) and bool(snap.get("reload_button_visible", false)) and bool(snap.get("frozen_badge_visible", false)), "frozen badge + reload button visible")
	_check(str(snap.get("error", "")) == "" and p.get("status", "") == "unconfirmed" and p.get("published", false) and p.get("needs_recovery", false) and p.get("frozen", false), "UI gets structured unconfirmed persistence without rollback error: " + str(p))
	_check(_status_text_contains("回读") and str(snap.get("status_tone", "")) == "warn", "unconfirmed read-back warning shown: " + str(snap.get("status", "")))
	_check(main_sha == str(p.get("main_sha256", "")) and bak_sha == str(p.get("backup_sha256", "")) and bak_sha == pre_settle_sha, "unconfirmed UI hashes match disk; backup = pre-settle main")
	_check(_is_hex64(main_sha) and _is_hex64(bak_sha) and _is_hex64(str(p.get("entries_digest", ""))) and _is_hex64(str(p.get("main_sha256", ""))) and _is_hex64(str(p.get("backup_sha256", ""))), "unconfirmed persistence carries non-empty 64-hex hashes/digest")

	var disk_doc := _json_local(_read_text(main_path))
	var hist := _json_local(str(disk_doc.get("entries", {}).get("foldfly-flight-history-v1-f6-a7", "{}")))
	_check(int(hist.get("records", []).size()) == 1, "real disk main holds published record")
	main.bridge.store_set_fault("")
	# Real buttons while frozen: PlayAgain → Throw → Skip (dirty settle) → rejected.
	await _press("PlayAgainButton")
	snap = _snap()
	_check(_st().get("screen", "") == "launch" and bool(snap.get("persist_frozen", false)) and bool(snap.get("reload_button_visible", false)), "frozen state persists across non-dirty screen change")
	await _press("ThrowButton")
	_check(_st().get("screen", "") == "flight", "throw allowed while frozen (non-dirty preview)")
	var saves_before := int(_snap().get("save_count", 0))
	await _press("SkipButton")
	snap = _snap()
	var frozen_p: Dictionary = snap.get("persistence", {})
	_check(_st().get("screen", "") == "flight" and int(_st().get("history", []).size()) == 1, "frozen settle rolled back (screen flight, history 1)")
	_check(_status_text_contains("冻结") and str(snap.get("status_tone", "")) == "bad", "frozen settle error shown to user: " + str(snap.get("status", "")))
	_check(bool(snap.get("persist_frozen", false)) and bool(snap.get("reload_button_visible", false)) and frozen_p.get("status", "") == "frozen", "frozen error carries structured frozen persistence")
	_check(int(_snap().get("save_count", 0)) == saves_before and _sha_file(main_path) == main_sha and _sha_file(bak_path) == bak_sha, "frozen settle did not save or touch disk")
	_check(bool(snap.get("play_active", true)) == false and main._play_rows.size() == 0, "frozen settle error cleared local playback")
	# Tamper main with a valid different document: reload must refuse, keep freeze and evidence.
	var orig_bytes := FileAccess.get_file_as_bytes(main_path)
	var tamper := '{"schema":1,"savedAt":"tamper","entries":{"x":"1"}}'
	_write_text(main_path, tamper)
	await _press("ReloadStoreButton")
	snap = _snap()
	_check(_status_text_contains("不一致") and bool(snap.get("persist_frozen", false)) and bool(snap.get("reload_button_visible", false)), "reload mismatch keeps UI frozen with error: " + str(snap.get("status", "")))
	_check(_sha_file(main_path) == _sha_text(tamper) and _sha_file(bak_path) == bak_sha, "reload mismatch preserved tampered main + backup")
	# Restore the actual published bytes: reload compares digest and unlocks.
	var fw := FileAccess.open(main_path, FileAccess.WRITE)
	fw.store_buffer(orig_bytes)
	fw.flush()
	fw.close()
	_check(_sha_file(main_path) == main_sha, "published main bytes restored byte-identically")
	await _press("ReloadStoreButton")
	snap = _snap()
	var rp: Dictionary = snap.get("persistence", {})
	_check(str(snap.get("error", "")) == "" and not bool(snap.get("persist_frozen", true)) and not bool(snap.get("reload_button_visible", true)) and not bool(snap.get("frozen_badge_visible", true)), "successful reload clears frozen UI/badges/button")
	_check(rp.get("status", "") == "recovered" and rp.get("recovered", false) and rp.get("ok", false) and rp.get("entries_digest", "") == str(frozen_p.get("entries_digest", "")), "UI gets structured recovered persistence + digest")
	_check(_is_hex64(str(rp.get("entries_digest", ""))) and _is_hex64(str(rp.get("main_sha256", ""))) and _is_hex64(str(rp.get("backup_sha256", ""))) and str(rp.get("main_sha256", "")) == _sha_file(main_path), "recovered persistence carries real 64-hex digests/hashes matching disk")
	_check(_status_text_contains("核对摘要一致") and str(snap.get("status_tone", "")) == "good", "recovery notice shown as good: " + str(snap.get("status", "")))
	_check(int(_st().get("history", []).size()) == 1, "history still 1 after recovery")
	# Replay the pending second flight from authoritative session samples, then settle → real confirmed save (history 2).
	await _press("ReplayButton")
	snap = _snap()
	_check(bool(snap.get("play_active", false)) and main._play_rows.size() > 0 and str(snap.get("play_revision", "")) != "", "replay after recovery re-reads authoritative samples")
	await _press("SkipButton")
	snap = _snap()
	var p2: Dictionary = snap.get("persistence", {})
	_check(_st().get("screen", "") == "result" and int(_st().get("history", []).size()) == 2, "post-recovery settle saves second record")
	_check(p2.get("status", "") == "saved" and p2.get("confirmed", false) and not bool(snap.get("persist_frozen", true)), "post-recovery save structured saved+confirmed")
	var main2_sha := _sha_file(main_path)
	_check(main2_sha != main_sha and _sha_file(bak_path) == main_sha, "post-recovery save rotated prior unconfirmed main into backup")
	_check(_is_hex64(str(p2.get("entries_digest", ""))) and _is_hex64(str(p2.get("main_sha256", ""))) and str(p2.get("main_sha256", "")) == main2_sha and str(p2.get("backup_sha256", "")) == main_sha, "post-recovery saved persistence carries real hashes/digest")
	var disk2 := _json_local(_read_text(main_path))
	var recs2: Array = _json_local(str(disk2.get("entries", {}).get("foldfly-flight-history-v1-f6-a7", "{}"))).get("records", [])
	_check(recs2.size() == 2 and str(recs2[0].get("id", "")) != str(recs2[1].get("id", "")), "disk main holds 2 unique record ids")
	# Replay settled flight and skip again: duplicate settle neither adds nor saves.
	await _press("ReplayLastButton")
	await _press("SkipButton")
	snap = _snap()
	_check(_st().get("screen", "") == "result" and int(_st().get("history", []).size()) == 2 and int(_snap().get("save_count", -1)) == saves_before + 1, "duplicate settle adds no record and does not save")
	_check(_sha_file(main_path) == main2_sha, "duplicate settle left disk unchanged")
	# Restart the app scene: state reloads from disk with 2 unique records.
	await _fresh_main()
	_check(_st().get("screen", "") == "home" and int(_st().get("history", []).size()) == 2, "restart loads 2 records from disk")
	var restart_recs: Array = _st().get("history", [])
	var disk_restart: Array = _json_local(str(_json_local(_read_text(main_path)).get("entries", {}).get("foldfly-flight-history-v1-f6-a7", "{}"))).get("records", [])
	_check(disk_restart.size() == 2 and restart_recs.size() == 2, "restart history and disk records both 2")
	if disk_restart.size() == 2 and restart_recs.size() == 2:
		var same_ids := true
		var same_content := true
		for i in 2:
			var dr: Dictionary = disk_restart[i]
			var rr: Dictionary = restart_recs[i]
			if str(dr.get("id", "")) == "" or str(dr.get("id", "")) != str(rr.get("id", "")):
				same_ids = false
			for field in ["planeId", "paperId", "grade", "createdAt"]:
				if str(dr.get(field, "")) != str(rr.get(field, "")):
					same_content = false
			for field in ["distance", "duration", "height", "drift", "gsm"]:
				if float(dr.get(field, -1)) != float(rr.get(field, -2)):
					same_content = false
		_check(same_ids, "restart history ids match disk records one-to-one")
		_check(same_content, "restart history content matches disk records")
	await _press("HistoryButton")
	_check(main.find_child("HistoryReplay_0", true, false) != null and main.find_child("HistoryReplay_1", true, false) != null, "restarted history shows 2 rows")
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "")
	await _close_main()
	print("PERSISTENCE truth/freeze/recovery UI checks ok")

# Stage 4 P1 (UI): native main-menu daily challenge entry, Go-frozen card,
# real fold → launch (locked wind) → flight → settle → score/best, restart,
# next-day switch and back. Deterministic UTC clock is injected via the gated
# test hook; no score, seed, wind or record is computed in GDScript.
func _test_daily_ui() -> void:
	await _reset_save_to_empty()
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "1")
	_check(_json_local(str(main.bridge.session_set_clock("2026-12-26T10:00:00Z"))).get("ok", false), "daily ui clock set 2026-12-26")
	# Refresh the home snapshot with the injected clock (open daily then back).
	main._act({"type": "open_daily"})
	main._act({"type": "back_home"})
	# Main menu entry shows Go-provided summary and opens the challenge card.
	await process_frame
	await process_frame
	var entry := _label("DailyEntryLabel")
	_check(entry != null and entry.is_visible_in_tree() and entry.text.contains("每日挑战") and entry.text.contains("距离赛"), "home daily entry shows today's event: " + (entry.text if entry != null else ""))
	_check(entry.text.contains("顺风 3.0 m/s") and entry.text.contains("暂无纪录"), "home daily entry shows Go wind and best")
	await _press("DailyChallengeButton")
	_check(_st().get("screen", "") == "daily" and _panel("DailyPanel").visible and not _panel("HomePanel").visible, "daily button opens daily panel")
	_check(_label("DailyDateLabel").text.contains("UTC 2026-12-26") and _label("DailyDateLabel").text.contains("规则 v1") and _label("DailyDateLabel").text.contains("seed 283313739"), "daily card date/rules/seed from Go: " + _label("DailyDateLabel").text)
	_check(_label("DailyEventLabel").text == "今日项目：距离赛", "daily card event")
	_check(_label("DailyRuleLabel").text.contains("距离越远越好"), "daily card rule")
	_check(_label("DailyTargetLabel").text.contains("88.31") and _label("DailyTargetLabel").text.contains("98.43"), "daily card target/reference")
	_check(_label("DailyWindLabel").text.contains("顺风 3.0 m/s") and _label("DailyWindLabel").text.contains("左侧风 2.0 m/s"), "daily card wind direction")
	_check(_label("DailyBestLabel").text.contains("暂无纪录"), "daily card best initially none")
	_check(_label("DailyCorruptLabel").visible == false, "no corrupt warning on clean day")
	await _layout_at(Vector2i(960, 620), "daily-narrow")
	await _layout_at(Vector2i(1280, 720), "daily-restore")
	# Start with real button → paper → fold → launch.
	await _press("DailyPlaneButton_dart")
	_check(_st().get("screen", "") == "paper" and _label("PaperTitle").text.contains("每日挑战"), "daily start goes to paper with daily title")
	_check(_btn("BackToHomeFromPaper").text.contains("返回挑战卡"), "paper back button points to challenge card during daily")
	await _press("BeginFoldButton")
	await _continue_fold_to_completion()
	await _press("ToLaunchButton")
	_check(_st().get("screen", "") == "launch", "daily reaches launch")
	var wind_slider := _slider("WindSlider")
	var cross_slider := _slider("CrosswindSlider")
	_check(wind_slider != null and not wind_slider.editable and cross_slider != null and not cross_slider.editable, "daily wind/crosswind sliders locked")
	_near(wind_slider.value, 3.0, 1e-9, "daily wind slider frozen value")
	_near(cross_slider.value, -2.0, 1e-9, "daily crosswind slider frozen value")
	_check(_label("LaunchDailyHint").visible and _label("LaunchDailyHint").text.contains("已冻结") and _label("LaunchDailyHint").text.contains("距离赛"), "launch shows frozen wind hint")
	# Programmatic attempt to move the locked wind slider is reverted.
	await _set_slider("WindSlider", -2.0)
	_near(_slider("WindSlider").value, 3.0, 1e-9, "locked wind slider snaps back to frozen wind")
	_check(absf(float(_st().get("throw", {}).get("wind", 0.0)) - 3.0) < 1e-9, "frozen wind unchanged in state")
	await _set_slider("AngleSlider", 20.0)
	await _set_slider("SpeedSlider", 15.0)
	await _press("ThrowButton")
	_check(_st().get("screen", "") == "flight" and bool(_snap().get("play_active", false)), "daily flight active with real samples")
	await _press("SkipButton")
	_check(_st().get("screen", "") == "result", "daily settle shows result")
	_check(_label("ResultTitle").text.contains("每日挑战完成") and _label("ResultTitle").text.contains("距离赛"), "daily result title")
	_check(_panel("ResultDailyBox").visible and not _label("ResultChallengeDistance").visible and not _label("ResultChallengeDuration").visible, "daily result box replaces generic challenge lines")
	_check(_label("ResultDailyScore").text.contains("22.3245 m") and _label("ResultDailyScore").text.contains("新最佳纪录"), "daily result score from Go kernel: " + _label("ResultDailyScore").text)
	_check(_label("ResultDailyBest").text.contains("2026-12-26") and _label("ResultDailyBest").text.contains("22.3245 m"), "daily result best record")
	_check(_label("ResultDailyMeta").text.contains("UTC 2026-12-26") and _label("ResultDailyMeta").text.contains("顺风 3.0 m/s"), "daily result frozen meta")
	_check(_btn("BackToDailyButton").visible and bool(_btn("BackToDailyButton").is_visible_in_tree()), "back to challenge card button visible on daily result")
	_check(int(_st().get("history", []).size()) == 1 and str(_st().get("history", [])[0].get("dailyDate", "")) == "2026-12-26", "daily history record tagged with frozen date")
	var disk_doc := _json_local(_read_text(save_dir.path_join("foldfly_save.json")))
	var disk_entries: Dictionary = disk_doc.get("entries", {})
	_check(str(disk_entries.get("foldfly-daily-best-2026-12-26", "")) == "22.3245", "daily best persisted to store key")
	# Real button PlayAgain → worse attempt does not beat best.
	await _press("PlayAgainButton")
	_check(_st().get("screen", "") == "launch" and str(_st().get("dailyRun", {}).get("date", "")) == "2026-12-26", "play again keeps frozen daily run")
	_near(_slider("WindSlider").value, 3.0, 1e-9, "wind still frozen after play again")
	_check(not _slider("WindSlider").editable, "wind still locked after play again")
	await _set_slider("SpeedSlider", 10.0)
	await _press("ThrowButton")
	await _press("SkipButton")
	_check(_label("ResultDailyScore").text.contains("13.5078 m") and _label("ResultDailyScore").text.contains("未超过最佳"), "worse daily attempt does not beat best: " + _label("ResultDailyScore").text)
	_check(_label("ResultDailyBest").text.contains("22.3245 m") and int(_st().get("history", []).size()) == 2, "worse attempt keeps best and appends history")
	# Restart the scene: PB + daily history reload from disk.
	await _fresh_main()
	_check(int(_st().get("history", []).size()) == 2, "restart restores 2 daily records")
	_check(_json_local(str(main.bridge.session_set_clock("2026-12-26T10:00:00Z"))).get("ok", false), "restart clock set")
	await _press("DailyChallengeButton")
	_check(_label("DailyBestLabel").text.contains("22.3245 m"), "restart daily card reads persisted best: " + _label("DailyBestLabel").text)
	# Next-day switch: inject 2026-12-25 and press refresh on the card.
	_check(_json_local(str(main.bridge.session_set_clock("2026-12-25T10:00:00Z"))).get("ok", false), "clock set 2026-12-25")
	await _press("DailyRefreshButton")
	_check(_label("DailyDateLabel").text.contains("UTC 2026-12-25") and _label("DailyEventLabel").text == "今日项目：落点精度赛", "next-day refresh shows accuracy day: " + _label("DailyEventLabel").text)
	_check(_label("DailyTargetLabel").text.contains("目标线 22 m"), "accuracy day target line 22 from Go")
	_check(_label("DailyWindLabel").text.contains("顺风 2.0 m/s") and _label("DailyWindLabel").text.contains("左侧风 2.0 m/s"), "accuracy day wind from Go")
	_check(_label("DailyBestLabel").text.contains("暂无纪录"), "next day starts with fresh best")
	var mid_map: Dictionary = _json_local(str(main.bridge.session_storage())).get("entries", {})
	_check(str(mid_map.get("foldfly-daily-best-2026-12-26", "")) == "22.3245", "next-day switch preserves prior day's PB key")
	# Start then back out to the card (no fake cancel write), then back home.
	await _press("DailyPlaneButton_suzanne")
	_check(_st().get("screen", "") == "paper" and _label("PaperTitle").text.contains("Suzanne"), "daily second plane goes to paper")
	await _press("BackToHomeFromPaper")
	_check(_st().get("screen", "") == "daily" and _st().get("dailyRun", {}).is_empty() and int(_st().get("history", []).size()) == 2, "paper back returns to challenge card without writing")
	await _press("BackFromDailyButton")
	_check(_st().get("screen", "") == "home" and _label("DailyEntryLabel").text.contains("落点精度赛"), "back to home shows refreshed daily entry")
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "")
	await _close_main()
	print("DAILY challenge UI checks ok")

# Stage 5 P0 (UI): real post_publish corruption through the Store's own file
# read-back. The native UI must show structured unconfirmed/frozen state,
# keep the reload button active, reject the next dirty action without touching
# disk, refuse reload against the corrupt main and preserve evidence+backup.
func _test_post_publish_corruption_ui() -> void:
	await _reset_save_to_empty()
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "1")
	var main_path := save_dir.path_join("foldfly_save.json")
	var bak_path := save_dir.path_join("foldfly_save.json.bak")
	await _press("PlaneButton_dart")
	await _press("PaperButton_a4")
	await _press("WeightButton_80")
	await _press("GradeButton_copy")
	await _press("BeginFoldButton")
	await _press("FoldNextButton") # two normal saves → valid backup
	_check(FileAccess.file_exists(main_path) and FileAccess.file_exists(bak_path), "postpub ui setup files exist")
	var pre_main_sha := _sha_file(main_path)
	_check(_json_local(str(main.bridge.store_set_fault("post_publish_corrupt"))).get("ok", false), "postpub ui arm corrupt hook")
	await _press("FoldNextButton")
	var snap := _snap()
	var p: Dictionary = snap.get("persistence", {})
	var corrupt_raw := _read_text(main_path)
	_check(int(_st().get("step", -1)) == 2 and corrupt_raw == "{corrupted-by-post_publish-hook", "postpub ui state adopted and main corrupted on disk")
	_check(bool(snap.get("persist_frozen", false)) and bool(snap.get("reload_button_visible", false)) and bool(snap.get("frozen_badge_visible", false)), "postpub ui shows frozen badge + reload button")
	_check(p.get("status", "") == "unconfirmed" and p.get("published", false) and not p.get("confirmed", true) and p.get("needs_recovery", false) and p.get("frozen", false), "postpub ui structured unconfirmed persistence")
	_check(_status_text_contains("回读") and str(snap.get("status_tone", "")) == "warn", "postpub ui shows read-back warning: " + str(snap.get("status", "")))
	_check(_sha_file(bak_path) == pre_main_sha and str(p.get("backup_sha256", "")) == pre_main_sha, "postpub ui backup is previous valid main")
	_check(_is_hex64(str(p.get("main_sha256", ""))) and _is_hex64(str(p.get("backup_sha256", ""))) and _is_hex64(str(p.get("entries_digest", ""))) and str(p.get("main_sha256", "")) == _sha_file(main_path) and str(p.get("backup_sha256", "")) == pre_main_sha, "postpub ui carries non-empty 64-hex hashes/digest matching real disk")
	var saves_before := int(snap.get("save_count", 0))
	var corrupt_bytes := FileAccess.get_file_as_bytes(main_path)
	await _press("FoldNextButton")
	snap = _snap()
	_check(_status_text_contains("冻结") and str(snap.get("status_tone", "")) == "bad" and int(_st().get("step", -1)) == 2, "postpub ui second dirty action rejected frozen and rolled back")
	_check(bool(snap.get("persist_frozen", false)) and int(snap.get("save_count", 0)) == saves_before, "postpub ui no retry/save counted")
	_check(FileAccess.get_file_as_bytes(main_path) == corrupt_bytes and _sha_file(bak_path) == pre_main_sha, "postpub ui frozen rejection left disk bytes untouched")
	await _press("FoldNextButton") # frozen again before reload check (button still enabled; Go refuses)
	await _press("ReloadStoreButton")
	snap = _snap()
	_check(_st().get("step", -1) == 2 and str(snap.get("error", "")) != "" and _status_text_contains("解析") and bool(snap.get("persist_frozen", false)), "postpub ui reload against corrupt main fails and keeps freeze: " + str(snap.get("status", "")))
	_check(_read_text(main_path) == corrupt_raw and _sha_file(bak_path) == pre_main_sha, "postpub ui corrupt main + backup evidence preserved")
	# Restart the scene: durable pending marker keeps the UI frozen with all
	# three explicit choices visible.
	await _fresh_main()
	snap = _snap()
	_check(_st().get("screen", "") == "home" and bool(snap.get("persist_frozen", false)), "postpub ui restart starts frozen from durable marker")
	_check(bool(snap.get("frozen_badge_visible", false)) and bool(snap.get("reload_button_visible", false)) and bool(snap.get("accept_button_visible", false)) and bool(snap.get("restore_button_visible", false)), "postpub ui restart shows frozen badge + verify/accept/restore buttons")
	_check(_status_text_contains("冻结") and _status_text_contains("接受") and _status_text_contains("恢复"), "postpub ui restart notice explains choices: " + str(snap.get("status", "")))
	await _press("PlaneButton_dart")
	_check(_st().get("screen", "") == "paper", "postpub ui non-dirty navigation allowed while frozen")
	await _press("BeginFoldButton")
	snap = _snap()
	_check(_status_text_contains("冻结") and str(snap.get("status_tone", "")) == "bad" and bool(snap.get("persist_frozen", false)), "postpub ui restarted dirty action refused frozen")
	_check(_read_text(main_path) == corrupt_raw and _sha_file(bak_path) == pre_main_sha, "postpub ui restarted frozen refusal left disk untouched")
	await _press("ReloadStoreButton")
	_check(_status_text_contains("解析") and bool(_snap().get("persist_frozen", false)), "postpub ui restarted reload against corrupt main fails frozen")
	# Accept current requires two clicks and refuses corrupt main.
	await _press("AcceptCurrentStoreButton")
	snap = _snap()
	_check(str(snap.get("store_choice_armed", "")) == "accept" and _btn("AcceptCurrentStoreButton").text.contains("再次点击确认"), "postpub ui accept current requires explicit second click")
	# U12: frozen metadata change (different digest) disarms a pending confirmation.
	main._apply_persistence({"persistence": {"status": "unconfirmed", "ok": false, "confirmed": false, "needs_recovery": true, "frozen": true, "entries_digest": "1111111111111111111111111111111111111111111111111111111111111111", "error": "changed"}, "persistFrozen": true, "needsRecovery": true})
	_check(str(_snap().get("store_choice_armed", "")) == "" and _btn("AcceptCurrentStoreButton").text == "接受当前主档", "U12 frozen metadata change resets armed store choice")
	main._apply_persistence({"persistence": p, "persistFrozen": true, "needsRecovery": true})
	snap = _snap()
	_check(str(snap.get("store_choice_armed", "")) == "", "U12 armed choice remains reset after metadata restored")
	_check(_read_text(main_path) == corrupt_raw and bool(snap.get("persist_frozen", false)), "postpub ui re-arm accept click changed nothing")
	await _press("AcceptCurrentStoreButton")
	snap = _snap()
	_check(_status_text_contains("解析") and bool(snap.get("persist_frozen", false)) and _read_text(main_path) == corrupt_raw, "postpub ui accept current refuses corrupt main and stays frozen")
	# Restore verified backup requires two clicks, then reloads session home.
	var saves_after_restart := int(_snap().get("save_count", -1))
	await _press("RestoreBackupStoreButton")
	snap = _snap()
	_check(str(snap.get("store_choice_armed", "")) == "restore" and _btn("RestoreBackupStoreButton").text.contains("再次点击确认"), "postpub ui restore backup requires explicit second click")
	_check(_read_text(main_path) == corrupt_raw and bool(snap.get("persist_frozen", false)), "postpub ui first restore click changed nothing")
	await _press("RestoreBackupStoreButton")
	snap = _snap()
	_check(_st().get("screen", "") == "home" and not bool(snap.get("persist_frozen", true)) and not bool(snap.get("frozen_badge_visible", true)) and not bool(snap.get("accept_button_visible", true)) and not bool(snap.get("restore_button_visible", true)), "postpub ui restore backup unlocks and hides frozen controls")
	_check(_status_text_contains("恢复已验证备份") and str(snap.get("status_tone", "")) == "good", "postpub ui restore backup shows good notice: " + str(snap.get("status", "")))
	_check(_sha_file(main_path) == pre_main_sha and _sha_file(bak_path) == pre_main_sha, "postpub ui restore backup made main equal verified backup")
	_check(not FileAccess.file_exists(save_dir.path_join("foldfly_save.pending.json")), "postpub ui restore backup cleared durable marker")
	var conflict_ok := false
	var resolved_ok := false
	var dd := DirAccess.open(save_dir)
	dd.list_dir_begin()
	var fnm := dd.get_next()
	while fnm != "":
		if fnm.begins_with("foldfly_save.conflict-") and FileAccess.get_file_as_bytes(save_dir.path_join(fnm)) == corrupt_bytes:
			conflict_ok = true
		if fnm.begins_with("foldfly_save.pending-restored-"):
			resolved_ok = true
		fnm = dd.get_next()
	dd.list_dir_end()
	_check(conflict_ok and resolved_ok, "postpub ui restore backup archived corrupt main + resolved marker evidence")
	await _press("PlaneButton_dart")
	await _press("BeginFoldButton")
	snap = _snap()
	_check(_st().get("screen", "") == "fold" and not bool(snap.get("persist_frozen", true)) and int(snap.get("save_count", -1)) == saves_after_restart + 1, "postpub ui save works again after explicit restore backup (one new confirmed save: %d -> %d)" % [saves_after_restart, int(snap.get("save_count", -1))])
	await _close_main()
	await _fresh_main()
	_check(_st().get("screen", "") == "home" and _panel("DraftBanner").visible, "postpub ui reopen reads the save persisted after restore backup")
	await _close_main()
	await _reset_save_to_empty()
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "")
	print("POST_PUBLISH corruption UI checks ok")

# Stage 5 supplement (UI): external valid-but-different overwrite after a
# pending publish survives restart frozen; explicit two-click AcceptCurrent
# accepts the validated main, archives the marker and keeps main/backup bytes.
func _test_pending_marker_accept_ui() -> void:
	await _reset_save_to_empty()
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "1")
	var main_path := save_dir.path_join("foldfly_save.json")
	var bak_path := save_dir.path_join("foldfly_save.json.bak")
	await _press("PlaneButton_dart")
	await _press("PaperButton_a4")
	await _press("WeightButton_80")
	await _press("GradeButton_copy")
	await _press("BeginFoldButton")
	await _press("FoldNextButton")
	_check(_json_local(str(main.bridge.store_set_fault("post_publish_corrupt"))).get("ok", false), "accept ui arm corrupt hook")
	await _press("FoldNextButton")
	_check(bool(_snap().get("persist_frozen", false)), "accept ui pending frozen after corrupt publish")
	main.bridge.store_set_fault("")
	await _close_main()
	var external := '{"schema":1,"savedAt":"external-writer","entries":{}}'
	_write_text(main_path, external)
	var ext_sha := _sha_text(external)
	var bak_sha := _sha_file(bak_path)
	await _fresh_main()
	var snap := _snap()
	_check(_st().get("screen", "") == "home" and bool(snap.get("persist_frozen", false)) and bool(snap.get("accept_button_visible", false)), "accept ui restart frozen with accept button")
	_check(_status_text_contains("冻结") and _status_text_contains("接受"), "accept ui restart notice explains decision")
	await _press("ReloadStoreButton")
	_check(bool(_snap().get("persist_frozen", false)) and _status_text_contains("不一致"), "accept ui reload refuses external digest mismatch")
	await _press("AcceptCurrentStoreButton")
	_check(str(_snap().get("store_choice_armed", "")) == "accept" and _sha_file(main_path) == ext_sha, "accept ui first click arms without writing")
	await _press("AcceptCurrentStoreButton")
	snap = _snap()
	_check(_st().get("screen", "") == "home" and not bool(snap.get("persist_frozen", true)) and not bool(snap.get("accept_button_visible", true)), "accept ui second click accepts and unfreezes")
	_check(_status_text_contains("接受经校验的当前主档") and str(snap.get("status_tone", "")) == "good", "accept ui shows good accept notice: " + str(snap.get("status", "")))
	_check(_sha_file(main_path) == ext_sha and _sha_file(bak_path) == bak_sha and _is_hex64(ext_sha) and _is_hex64(bak_sha), "accept ui kept external main + backup bytes unchanged (full 64-hex SHA)")
	_check(not FileAccess.file_exists(save_dir.path_join("foldfly_save.pending.json")), "accept ui cleared durable marker")
	var resolved_ok := false
	var dd := DirAccess.open(save_dir)
	dd.list_dir_begin()
	var fnm := dd.get_next()
	while fnm != "":
		if fnm.begins_with("foldfly_save.pending-resolved-"):
			resolved_ok = true
		fnm = dd.get_next()
	dd.list_dir_end()
	_check(resolved_ok, "accept ui archived resolved marker evidence")
	var ext_save_bytes := FileAccess.get_file_as_bytes(main_path)
	var ext_save_sha := _sha_text(ext_save_bytes.get_string_from_utf8())
	await _press("PlaneButton_dart")
	await _press("BeginFoldButton")
	await _press("FoldNextButton")
	_check(_st().get("screen", "") == "fold" and not bool(_snap().get("persist_frozen", true)), "accept ui save works after accept")
	_check(FileAccess.get_file_as_bytes(main_path) != ext_save_bytes and _sha_file(main_path) != ext_save_sha, "accept ui subsequent save wrote new main bytes")
	await _fresh_main()
	_check(_st().get("screen", "") == "home" and _panel("DraftBanner").visible, "accept ui reopen reads the persisted save")
	await _close_main()
	await _reset_save_to_empty()
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "")
	print("PENDING marker accept UI checks ok")

# M7 UI: invalid/unreadable store must present an explicit read-only view;
# dirty actions are rejected without touching corrupt bytes or creating markers.
func _test_readonly_invalid_store_ui() -> void:
	await _close_main()
	var save_path := save_dir.path_join("foldfly_save.json")
	for aux in ["foldfly_save.json.bak", "foldfly_save.json.bak.tmp", "foldfly_save.pending.json"]:
		var aux_path := save_dir.path_join(aux)
		if FileAccess.file_exists(aux_path) or SafeWorkspace._is_link(aux_path):
			DirAccess.remove_absolute(aux_path)
	_write_text(save_path, "{corrupt-main-no-backup-ui")
	await _fresh_main()
	var snap := _snap()
	_check(bool(snap.get("read_only", false)) == true, "invalid store UI starts read-only")
	_check(_status_text_contains("只读") and (_status_text_contains("读取无效") or _status_text_contains("空文件") or _status_text_contains("损坏")), "invalid store UI shows truthful read-only notice: " + str(snap.get("status", "")))
	_check(_label("ReadOnlyBadge").visible, "invalid store UI shows read-only badge")
	_check(_read_text(save_path) == "{corrupt-main-no-backup-ui", "invalid store UI preserved corrupt main bytes")
	await _press("PlaneButton_dart")
	_check(_st().get("screen", "") == "paper", "invalid store allows read-only navigation")
	await _press("BeginFoldButton")
	snap = _snap()
	_check(_st().get("screen", "") == "paper" and _status_text_contains("只读") and _status_text_contains("回滚"), "invalid store rejects dirty action read-only with rollback notice: " + str(snap.get("status", "")))
	_check(_read_text(save_path) == "{corrupt-main-no-backup-ui" and not FileAccess.file_exists(save_dir.path_join("foldfly_save.pending.json")), "invalid store dirty rejection left corrupt main + no marker")
	await _close_main()
	await _reset_save_to_empty()

# v0.7.3 F01 helper: deterministic fingerprint of every file in a directory
# (sorted name:sha256), used to prove read-only UI actions never mutate disk.
func _dir_fingerprint(dir: String) -> String:
	var names: Array = []
	var dd := DirAccess.open(dir)
	if dd == null:
		return "<unreadable>"
	dd.list_dir_begin()
	var fnm := dd.get_next()
	while fnm != "":
		if fnm != "." and fnm != "..":
			names.append(fnm)
		fnm = dd.get_next()
	dd.list_dir_end()
	names.sort()
	var parts: Array = []
	for n in names:
		var p := dir.path_join(str(n))
		if DirAccess.dir_exists_absolute(p):
			parts.append(str(n) + ":<dir>")
		elif SafeWorkspace._is_link(p):
			parts.append(str(n) + ":<link>")
		else:
			var bytes := FileAccess.get_file_as_bytes(p)
			if bytes.size() == 0:
				parts.append(str(n) + ":" + "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855")
			else:
				parts.append(str(n) + ":" + _sha_file(p))
	return "|".join(parts)

# v0.7.3 F01 UI acceptance: a competing process holds the OS lock with a real
# durable pending marker; the main scene opens read-only. All three recovery
# buttons must be visible but disabled, clicking them (and direct session
# actions) must be refused read-only without changing a single byte, and only
# after the holder exits may the holder instance explicitly reload and recover.
func _test_readonly_pending_recovery_ui() -> void:
	await _close_main()
	var sub := save_dir.path_join("readonly_pending")
	DirAccess.make_dir_recursive_absolute(sub)
	var ctl := save_dir.path_join("readonly_ctl")
	DirAccess.make_dir_recursive_absolute(ctl)
	OS.set_environment("FOLDFLY_SAVE_DIR", sub)
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "1")
	var script_path := ProjectSettings.globalize_path("res://tests/lock_holder.gd")
	var project_path := ProjectSettings.globalize_path("res://")
	var ready := ctl.path_join("ready")
	var stop := ctl.path_join("stop")
	var pid := OS.create_process(OS.get_executable_path(), ["--headless", "--path", project_path, "--script", script_path, "--", sub, ready, stop, "pending"])
	_check(pid > 0, "readonly pending ui spawned lock holder with pending marker")
	if pid > 0 and _poll_file(ready, 12000):
		var info := _json_local(_read_text(ready))
		_check(info.get("locked", false) == true and info.get("mode", "") == "pending" and info.get("seed_ok", false) == true and info.get("hook_ok", false) == true and info.get("pending_ok", true) == false and info.get("pending_status", "") == "unconfirmed" and info.get("pending_frozen", false) == true, "readonly pending ui holder holds lock with real pending marker: " + str(info))
		var main_path := sub.path_join("foldfly_save.json")
		var bak_path := sub.path_join("foldfly_save.json.bak")
		var marker_path := sub.path_join("foldfly_save.pending.json")
		_check(FileAccess.file_exists(main_path) and FileAccess.file_exists(bak_path) and FileAccess.file_exists(marker_path), "readonly pending ui holder left main + backup + durable marker")
		var fp_before := _dir_fingerprint(sub)
		await _fresh_main()
		var snap := _snap()
		_check(bool(snap.get("read_only", false)) == true and bool(snap.get("persist_frozen", false)) == true, "readonly pending ui contender starts read-only and frozen: " + str(snap.get("status", "")))
		_check(_label("ReadOnlyBadge").visible and bool(snap.get("frozen_badge_visible", false)), "readonly pending ui shows read-only + frozen badges")
		_check(bool(snap.get("reload_button_visible", false)) and bool(snap.get("accept_button_visible", false)) and bool(snap.get("restore_button_visible", false)), "readonly pending ui shows all three recovery buttons")
		var rb := _btn("ReloadStoreButton")
		var ab := _btn("AcceptCurrentStoreButton")
		var rsb := _btn("RestoreBackupStoreButton")
		_check(rb != null and ab != null and rsb != null and rb.disabled and ab.disabled and rsb.disabled, "readonly pending ui disables all three recovery buttons")
		_check(_status_text_contains("只读") and _status_text_contains("冻结"), "readonly pending ui notice states read-only + frozen: " + str(snap.get("status", "")))
		var saves_before := int(snap.get("save_count", -1))
		rb.emit_signal("pressed")
		ab.emit_signal("pressed")
		rsb.emit_signal("pressed")
		await process_frame
		await process_frame
		snap = _snap()
		_check(str(snap.get("store_choice_armed", "x")) == "" and int(snap.get("save_count", -1)) == saves_before and bool(snap.get("persist_frozen", false)) and bool(snap.get("read_only", false)), "readonly pending ui disabled button signals are inert")
		_check(_dir_fingerprint(sub) == fp_before, "readonly pending ui disabled button clicks left directory bytes unchanged")
		var act_reload: Dictionary = main._act({"type": "reload_store"})
		_check(act_reload.get("ok", true) == false and str(act_reload.get("error", "")).contains("只读"), "readonly pending ui direct reload_store refused read-only: " + str(act_reload.get("error", "")))
		snap = _snap()
		var p: Dictionary = snap.get("persistence", {})
		_check(str(p.get("status", "")) == "read_only" and bool(p.get("frozen", false)) and bool(p.get("needs_recovery", false)) and bool(snap.get("persist_frozen", false)), "readonly pending ui surfaces structured read_only + frozen outcome: " + str(p))
		_check(act_reload.get("recovered", false) == false and act_reload.get("confirmed", false) == false and act_reload.get("saved", false) == false, "readonly pending ui refusal never claims recovered/confirmed/saved")
		for act_type in ["accept_store", "restore_backup_store"]:
			var r2: Dictionary = main._act({"type": act_type})
			_check(r2.get("ok", true) == false and str(r2.get("error", "")).contains("只读"), "readonly pending ui direct " + act_type + " refused read-only")
		_check(_dir_fingerprint(sub) == fp_before, "readonly pending ui direct recovery refusals left directory bytes unchanged")
		_check(bool(_snap().get("persist_frozen", false)) and _btn("ReloadStoreButton").disabled, "readonly pending ui stays frozen with disabled buttons after refusals")
		await _close_main()
		# Holder exits cleanly and releases the lock; the holder-side instance
		# (now owning the lock) may explicitly reload and lift the freeze.
		_write_text(stop, "go")
		_check(_poll_file(stop + ".result", 8000), "readonly pending ui holder finished cleanly")
		var wait_ms := 0
		while wait_ms < 5000 and _pid_running(pid):
			await process_frame
			OS.delay_msec(20)
			wait_ms += 20
		_check(not _pid_running(pid), "readonly pending ui holder exited")
		await _fresh_main()
		snap = _snap()
		_check(not bool(snap.get("read_only", true)) and bool(snap.get("persist_frozen", false)) and not _btn("ReloadStoreButton").disabled, "readonly pending ui holder release: opens writable and frozen")
		await _press("ReloadStoreButton")
		snap = _snap()
		_check(not bool(snap.get("persist_frozen", true)) and str(snap.get("persistence", {}).get("status", "")) == "recovered", "readonly pending ui holder explicit reload recovers and unfreezes")
		_check(_status_text_contains("重新加载") or _status_text_contains("恢复"), "readonly pending ui shows good recovery notice: " + str(snap.get("status", "")))
		var save_count_before := int(_snap().get("save_count", -1))
		await _press("PlaneButton_dart")
		await _press("BeginFoldButton")
		_check(_st().get("screen", "") == "fold" and not bool(_snap().get("persist_frozen", true)) and int(_snap().get("save_count", -1)) == save_count_before + 1, "readonly pending ui holder can save again after confirmed recovery")
		await _close_main()
	else:
		_check(false, "readonly pending ui holder did not become ready")
		if pid > 0:
			OS.kill(pid)
	OS.set_environment("FOLDFLY_SAVE_DIR", save_dir)
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "")
	await _reset_save_to_empty()
	print("READONLY pending recovery UI checks ok")

# M7 UI: persistence confirmation must fail closed on missing/contradictory
# response fields; only a fully confirmed recovered outcome clears the freeze.
func _test_persistence_fail_closed_ui() -> void:
	await _reset_save_to_empty()
	main._persist_frozen = true
	main._error = ""
	main._save_warning = ""
	main._apply_persistence({"persistence": {"status": "recovered", "ok": true, "recovered": true, "confirmed": false, "entries_digest": "abc"}})
	_check(bool(main._persist_frozen), "UI keeps freeze when recovered lacks confirmed flag")
	main._persist_frozen = true
	main._apply_persistence({"persistFrozen": true})
	_check(bool(main._persist_frozen), "UI keeps freeze when persistence fields are missing")
	main._persist_frozen = true
	main._apply_persistence({"persistence": "not-a-dict"})
	_check(bool(main._persist_frozen), "UI keeps freeze when persistence payload is malformed")
	main._persist_frozen = true
	main._apply_persistence({"persistence": {"status": "saved", "ok": false, "confirmed": true, "entries_digest": "x"}})
	_check(bool(main._persist_frozen), "UI keeps freeze on contradictory saved outcome")
	main._persist_frozen = true
	main._apply_persistence({"persistence": {"status": "recovered", "ok": true, "recovered": true, "confirmed": true, "entries_digest": "x", "error": ""}, "persistFrozen": false, "needsRecovery": false})
	_check(bool(main._persist_frozen), "UI keeps freeze when recovered entries_digest is not 64-char hex (U03)")
	main._persist_frozen = true
	var good_digest := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	main._apply_persistence({"persistence": {"status": "recovered", "ok": true, "recovered": true, "confirmed": true, "entries_digest": good_digest, "error": ""}, "persistFrozen": false, "needsRecovery": false})
	_check(not bool(main._persist_frozen), "UI clears freeze only on fully confirmed recovered outcome")
	# U12: "saved" must also require valid state dict + valid 64-hex digest to unfreeze.
	var saved_good_digest := "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	main._persist_frozen = true
	main._apply_persistence({"persistence": {"status": "saved", "ok": true, "confirmed": true, "entries_digest": saved_good_digest, "error": ""}, "state": {"screen": "home"}, "persistFrozen": false, "needsRecovery": false})
	_check(not bool(main._persist_frozen), "U12 saved unfreezes only with valid state dict + 64-hex digest")
	main._persist_frozen = true
	main._apply_persistence({"persistence": {"status": "saved", "ok": true, "confirmed": true, "entries_digest": saved_good_digest, "error": ""}, "persistFrozen": false, "needsRecovery": false})
	_check(bool(main._persist_frozen), "U12 saved without state dict keeps freeze")
	main._persist_frozen = true
	main._apply_persistence({"persistence": {"status": "saved", "ok": true, "confirmed": true, "entries_digest": "", "error": ""}, "state": {"screen": "home"}, "persistFrozen": false, "needsRecovery": false})
	_check(bool(main._persist_frozen), "U12 saved with empty digest keeps freeze")
	main._persist_frozen = true
	main._apply_persistence({"persistence": {"status": "saved", "ok": true, "confirmed": true, "entries_digest": "xyz", "error": ""}, "state": {"screen": "home"}, "persistFrozen": false, "needsRecovery": false})
	_check(bool(main._persist_frozen), "U12 saved with non-hex digest keeps freeze")
	main._persist_frozen = true
	main._apply_persistence({"persistence": {"status": "saved", "ok": true, "confirmed": true, "entries_digest": saved_good_digest, "error": ""}, "state": "not-a-dict", "persistFrozen": false, "needsRecovery": false})
	_check(bool(main._persist_frozen), "U12 saved with non-dict state keeps freeze")
	# T18: single-variable mutation of every confirmation field must stay frozen.
	var good_base := {"persistence": {"status": "recovered", "ok": true, "recovered": true, "confirmed": true, "entries_digest": good_digest, "error": ""}, "state": {"screen": "home"}, "persistFrozen": false, "needsRecovery": false}
	main._persist_frozen = true
	main._apply_persistence(good_base)
	_check(not bool(main._persist_frozen), "T18 fully confirmed recovered baseline unfreezes")
	var mutations := {
		"ok_false": {"persistence": {"status": "recovered", "ok": false, "recovered": true, "confirmed": true, "entries_digest": good_digest, "error": ""}, "state": {"screen": "home"}, "persistFrozen": false, "needsRecovery": false},
		"recovered_false": {"persistence": {"status": "recovered", "ok": true, "recovered": false, "confirmed": true, "entries_digest": good_digest, "error": ""}, "state": {"screen": "home"}, "persistFrozen": false, "needsRecovery": false},
		"confirmed_false": {"persistence": {"status": "recovered", "ok": true, "recovered": true, "confirmed": false, "entries_digest": good_digest, "error": ""}, "state": {"screen": "home"}, "persistFrozen": false, "needsRecovery": false},
		"status_wrong": {"persistence": {"status": "saved", "ok": true, "recovered": true, "confirmed": true, "entries_digest": good_digest, "error": ""}, "state": {"screen": "home"}, "persistFrozen": false, "needsRecovery": false},
		"error_present": {"persistence": {"status": "recovered", "ok": true, "recovered": true, "confirmed": true, "entries_digest": good_digest, "error": "boom"}, "state": {"screen": "home"}, "persistFrozen": false, "needsRecovery": false},
		"digest_empty": {"persistence": {"status": "recovered", "ok": true, "recovered": true, "confirmed": true, "entries_digest": "", "error": ""}, "state": {"screen": "home"}, "persistFrozen": false, "needsRecovery": false},
		"digest_bad": {"persistence": {"status": "recovered", "ok": true, "recovered": true, "confirmed": true, "entries_digest": "not-hex", "error": ""}, "state": {"screen": "home"}, "persistFrozen": false, "needsRecovery": false},
		"frozen_flag": {"persistence": {"status": "recovered", "ok": true, "recovered": true, "confirmed": true, "entries_digest": good_digest, "error": "", "frozen": true}, "state": {"screen": "home"}, "persistFrozen": false, "needsRecovery": false},
		"top_frozen": {"persistence": {"status": "recovered", "ok": true, "recovered": true, "confirmed": true, "entries_digest": good_digest, "error": ""}, "state": {"screen": "home"}, "persistFrozen": true, "needsRecovery": false},
		"needs_recovery": {"persistence": {"status": "recovered", "ok": true, "recovered": true, "confirmed": true, "entries_digest": good_digest, "error": ""}, "state": {"screen": "home"}, "persistFrozen": false, "needsRecovery": true},
	}
	for label in mutations:
		main._persist_frozen = true
		main._apply_persistence(mutations[label])
		_check(bool(main._persist_frozen), "T18 single-field mutation keeps freeze: " + label)
	main._persist_frozen = false
	main._save_warning = ""
	main._reset_store_choice()
	main._render_notice()
	await _close_main()

# M7 UI: mesh/sample validation helpers reject malformed rows, non-finite
# values, reversed time, wrong width/duration and mismatched mesh digest.
func _test_payload_validation_ui() -> void:
	await _reset_save_to_empty()
	var good := PackedFloat64Array()
	good.resize(3 * 14)
	for i in range(3):
		good[i * 14] = float(i)
	var err_good: String = main._validate_sample_rows(good, 3, 14, 2.0)
	_check(err_good == "", "sample validation accepts finite monotonic rows ending at duration")
	var bad_end := good.duplicate()
	_check(main._validate_sample_rows(bad_end, 3, 14, 5.0) != "", "sample validation rejects end time != duration")
	var reversed := good.duplicate()
	reversed[14] = 2.0
	reversed[28] = 1.0
	_check(main._validate_sample_rows(reversed, 3, 14, 2.0).contains("倒序"), "sample validation rejects reversed time")
	var nan_rows := good.duplicate()
	nan_rows[3] = NAN
	_check(main._validate_sample_rows(nan_rows, 3, 14, 2.0).contains("非有限"), "sample validation rejects NaN values")
	_check(main._validate_sample_rows(good, 3, 13, 2.0) != "", "sample validation rejects wrong row width")
	_check(main._validate_sample_rows(good, 0, 14, 2.0) != "", "sample validation rejects zero count")
	var mp_bad: Dictionary = main._decode_mesh_payload({})
	_check(not bool(mp_bad.get("ok", true)), "mesh payload rejects empty metadata")
	var mp_meta := {"ok": true, "token": "x", "vertices": 1, "triangles": 1, "vertexBytes": 24, "normalBytes": 24, "indexBytes": 12, "stateDigest": "aaaa"}
	var mp_digest: Dictionary = main._decode_mesh_payload(mp_meta, "bbbb")
	_check(not bool(mp_digest.get("ok", true)) and str(mp_digest.get("error", "")).contains("摘要"), "mesh payload rejects geometry digest mismatch")
	await _close_main()
	await _reset_save_to_empty()

func _mouse_button_at(pos: Vector2, pressed: bool) -> InputEventMouseButton:
	var ev := InputEventMouseButton.new()
	ev.button_index = MOUSE_BUTTON_LEFT
	ev.pressed = pressed
	ev.position = pos
	ev.global_position = pos
	return ev

func _mouse_motion_at(pos: Vector2) -> InputEventMouseMotion:
	var ev := InputEventMouseMotion.new()
	ev.position = pos
	ev.global_position = pos
	return ev

# v0.7.3 M10.3: named red→green regressions for U07–U11 and U13–U18 (U12/T18
# stay untouched in _test_persistence_fail_closed_ui). Each check is prefixed
# with its U ID so a baseline run (pre-fix scripts) shows the exact failing IDs.
func _test_u07_u18_targeted_ui() -> void:
	await _u07_u10_view()
	await _u17_u18_canvas()
	await _u11_session_strict()
	await _u13_home_fold()
	await _u14_fold_guards()
	await _u15_flight_recovery()
	await _u16_catalog_mesh()
	await _u18_slider_labels()
	await _close_main()
	await _reset_save_to_empty()
	print("U07-U18 targeted UI checks ok")

func _u07_u10_view() -> void:
	var FV = load("res://scripts/flight_view_3d.gd")
	var view = FV.new()
	root.add_child(view)
	await process_frame
	await process_frame
	view.showcase()
	_check(FV.sheet_to_body(0, -1, 0) == Vector3.RIGHT, "paper nose points in the direction of flight")
	_check(FV.sheet_to_body(1, 0, 0) == Vector3.BACK, "paper right wing points along lateral +Z")
	_check(FV.sheet_to_body(0, 0, -1) == Vector3.DOWN, "paper keel below wings")
	var fwd: Vector3 = view.plane_forward()
	# 008-2 #2: plane_forward/plane_up are unit directions; the 4× display
	# scale lives on the basis axes.
	_near(fwd.length(), 1.0, 1e-3, "U07 plane_forward is unit length")
	_near(view.plane_up().length(), 1.0, 1e-3, "U07 plane_up is unit length")
	_near(view._plane.basis.x.length(), 4.0, 1e-3, "U07 showcase basis keeps 4x visual scale (forward axis length)")
	_near(view._plane.scale.x, 4.0, 1e-3, "U07 showcase plane.scale.x == 4")
	var rows := PackedFloat64Array()
	rows.resize(28)
	rows[0] = 0.0; rows[1] = 0.0; rows[2] = 1.5; rows[3] = 0.0
	rows[14] = 1.0; rows[15] = 5.0; rows[16] = 1.2; rows[17] = 0.0
	rows[18] = 0.1; rows[19] = 0.05; rows[20] = 0.02
	rows[21] = 5.0; rows[22] = -0.3; rows[23] = 0.0
	rows[24] = 0.0; rows[25] = 1.0
	var r8 = view.set_flight(rows, 14, "rev-u08", 1.0)
	_check(typeof(r8) == TYPE_DICTIONARY and bool(r8.get("ok", false)) == true and view.flight_revision() == "rev-u08" and view.sample_count() == 2, "U08 valid 14-wide rows accepted")
	view.set_time(0.5)
	_near(view.plane_forward().length(), 1.0, 1e-3, "U07 flight pose forward stays unit length")
	_near(view._plane.basis.x.length(), 4.0, 1e-3, "U07 flight pose basis keeps 4x visual scale")
	var bad_w = view.set_flight(rows, 13, "rev-bad-w", 1.0)
	_check(typeof(bad_w) == TYPE_DICTIONARY and bad_w.get("ok", true) == false, "U08 mismatched row_width rejected")
	_check(view.flight_revision() == "rev-u08" and view.sample_count() == 2, "U08 rejected row_width does not pollute prior flight")
	var bad_partial = view.set_flight(rows.slice(0, 17), 14, "rev-bad-p", 1.0)
	_check(typeof(bad_partial) == TYPE_DICTIONARY and bad_partial.get("ok", true) == false and view.flight_revision() == "rev-u08" and view.sample_count() == 2, "U08 partial trailing row rejected without pollution")
	# U09: malformed mesh buffers are rejected and keep the previous valid mesh.
	var verts := PackedFloat64Array([0.0, 0.0, 0.0, 1.0, 0.0, 0.0, 0.0, 1.0, 0.0])
	var norms := PackedFloat64Array([0.0, 0.0, 1.0, 0.0, 0.0, 1.0, 0.0, 0.0, 1.0])
	var idx := PackedInt32Array([0, 1, 2])
	var m_good: Dictionary = view.apply_mesh(verts, norms, idx, "tok-good")
	_check(bool(m_good.get("ok", false)) == true and view.mesh_token() == "tok-good" and int(view.mesh_summary().get("vertices", 0)) == 3, "U09 valid mesh accepted")
	var m_norm: Dictionary = view.apply_mesh(verts, PackedFloat64Array([0.0, 0.0, 1.0]), idx, "tok-bad-norm")
	_check(m_norm.get("ok", true) == false and view.mesh_token() == "tok-good" and int(view.mesh_summary().get("triangles", 0)) == 1, "U09 normals length mismatch rejected, old mesh kept")
	var m_idxlen: Dictionary = view.apply_mesh(verts, norms, PackedInt32Array([0, 1]), "tok-bad-idxlen")
	_check(m_idxlen.get("ok", true) == false and view.mesh_token() == "tok-good", "U09 non-multiple-of-3 indices rejected")
	var m_range: Dictionary = view.apply_mesh(verts, norms, PackedInt32Array([0, 1, 9]), "tok-bad-range")
	_check(m_range.get("ok", true) == false and view.mesh_token() == "tok-good", "U09 out-of-range index rejected")
	var nan_verts := verts.duplicate(); nan_verts[1] = NAN
	var m_nan: Dictionary = view.apply_mesh(nan_verts, norms, idx, "tok-bad-nan")
	_check(m_nan.get("ok", true) == false and view.mesh_token() == "tok-good", "U09 NaN vertex rejected")
	var inf_norms := norms.duplicate(); inf_norms[0] = INF
	var m_inf: Dictionary = view.apply_mesh(verts, inf_norms, idx, "tok-bad-inf")
	_check(m_inf.get("ok", true) == false and view.mesh_token() == "tok-good", "U09 Inf normal rejected")
	var m_empty: Dictionary = view.apply_mesh(PackedFloat64Array(), PackedFloat64Array(), PackedInt32Array(), "tok-bad-empty")
	_check(m_empty.get("ok", true) == false and view.mesh_token() == "tok-good", "U09 empty buffers rejected, old mesh kept")
	# 008-1 P1-4: finite float64 values beyond float32 range narrow to ±INF in
	# Vector3; they must be rejected before touching the cached mesh.
	var big_verts := verts.duplicate(); big_verts[0] = 1e40
	var m_f32v: Dictionary = view.apply_mesh(big_verts, norms, idx, "tok-bad-f32v")
	_check(m_f32v.get("ok", true) == false and view.mesh_token() == "tok-good", "U09 float32-overflow vertex rejected")
	var big_norms := norms.duplicate(); big_norms[2] = -1e40
	var m_f32n: Dictionary = view.apply_mesh(verts, big_norms, idx, "tok-bad-f32n")
	_check(m_f32n.get("ok", true) == false and view.mesh_token() == "tok-good", "U09 float32-overflow normal rejected")
	# 008-1 P1-1: cache-hit returns the same ok/bbox shape as the rebuild path.
	var m_reuse: Dictionary = view.apply_mesh(verts, norms, idx, "tok-good")
	_check(bool(m_reuse.get("ok", false)) == true and bool(m_reuse.get("reused", false)) == true and typeof(m_reuse.get("bbox")) == TYPE_ARRAY and (m_reuse["bbox"] as Array).size() == 6 and m_reuse["bbox"] == m_good.get("bbox"), "U09 cache-hit mesh reports ok and same 6-value bbox")
	# 008-1 P1-3: clear_mesh resets bbox and centre so summary never lies.
	view.clear_mesh()
	var cleared_bbox = view.mesh_summary().get("bbox")
	_check(typeof(cleared_bbox) == TYPE_ARRAY and (cleared_bbox as Array).is_empty() and view._bbox == AABB() and view._mesh_center == Vector3.ZERO, "U09 clear_mesh resets bbox and centre")
	# U10: preview filters invalid points before counting; drag cleared on mode switch.
	view.set_preview_path([[0.0, 0.0, 0.0], "junk", [NAN, 0.0, 0.0], [1.0, 2.0, 3.0]])
	_check(view.preview_point_count() == 2 and view._preview_mesh.get_surface_count() == 1, "U10 preview counts only valid finite points")
	view.set_preview_path([[0.0, 0.0, 0.0], [INF, 0.0, 0.0]])
	_check(view.preview_point_count() == 1 and view._preview_mesh.get_surface_count() == 0, "U10 fewer than 2 valid points builds no surface")
	view.set_preview_path([[INF, 0.0, 0.0], [0.0, NAN, 0.0]])
	_check(view.preview_point_count() == 0 and view._preview_mesh.get_surface_count() == 0, "U10 all-invalid preview reports 0 points and no surface")
	# 008-2 #1/#secondary: numeric strings are not coerced; count == valid points.
	view.set_preview_path([["0", 0.0, 0.0], [1.0, 2.0, 3.0]])
	_check(view.preview_point_count() == 1 and view._preview_mesh.get_surface_count() == 0, "U10 non-numeric preview coordinate is not coerced")
	view.showcase()
	view._gui_input(_mouse_button_at(Vector2(20, 20), true))
	_check(view._dragging == true, "U10 showcase press starts drag")
	view.set_flight(rows, 14, "rev-u10", 1.0)
	_check(view._dragging == false and view._camera_mode == "flight", "U10 entering flight cancels showcase drag")
	view._dragging = true
	view._gui_input(_mouse_button_at(Vector2(20, 20), false))
	_check(view._dragging == false, "U10 release outside showcase clears stale drag")
	# 008-1 P1-2: a new flight clears the old trail; an empty flight hides the marker.
	view.set_flight(rows, 14, "rev-trail-a", 1.0)
	view.set_time(1.0)
	_check(view._trail_mesh.get_surface_count() == 1, "U08 trail surface built for 2-sample flight")
	view.set_flight(rows, 14, "rev-trail-b", 1.0)
	_check(view._trail_mesh.get_surface_count() == 0, "U08 new flight clears previous trail")
	var empty_fl = view.set_flight(PackedFloat64Array(), 14, "rev-empty", 0.0)
	_check(bool(empty_fl.get("ok", false)) == true and view.sample_count() == 0 and view._marker.visible == false and view._trail_mesh.get_surface_count() == 0, "U08 empty flight hides marker and clears trail")
	# 008-1 P1-5: non-finite samples/duration are rejected without pollution.
	var rows_nan := rows.duplicate(); rows_nan[5] = NAN
	var bad_nan = view.set_flight(rows_nan, 14, "rev-bad-nan", 1.0)
	_check(typeof(bad_nan) == TYPE_DICTIONARY and bad_nan.get("ok", true) == false and view.flight_revision() == "rev-empty" and view.sample_count() == 0, "U08 NaN sample rejected without pollution")
	var bad_dur = view.set_flight(rows, 14, "rev-bad-dur", INF)
	_check(typeof(bad_dur) == TYPE_DICTIONARY and bad_dur.get("ok", true) == false and view.flight_revision() == "rev-empty", "U08 non-finite duration rejected")
	var one := PackedFloat64Array(); one.resize(14); one[0] = 0.0; one[2] = 1.0
	var one_res = view.set_flight(one, 14, "rev-one", 0.0)
	view.set_time(0.0)
	_check(bool(one_res.get("ok", false)) and view._trail_mesh.get_surface_count() == 0, "U08 single-sample trail draws no 1-vertex strip")
	# 008-2 #4: empty samples never index out of bounds.
	view.set_flight(PackedFloat64Array(), 14, "rev-zero", 0.0)
	var zero_pose = view.set_time(0.5)
	_check(typeof(zero_pose) == TYPE_DICTIONARY and (zero_pose as Dictionary).is_empty() and view._trail_mesh.get_surface_count() == 0, "U08 set_time on empty flight is a safe no-op")
	# 008-2 #5: interpolation wraps across ±π instead of spinning through 0.
	var wrap := PackedFloat64Array(); wrap.resize(28)
	wrap[0] = 0.0; wrap[2] = 1.0; wrap[4] = 3.0; wrap[5] = 3.1
	wrap[14] = 1.0; wrap[15] = 1.0; wrap[16] = 1.0; wrap[18] = -3.0; wrap[19] = -3.1
	view.set_flight(wrap, 14, "rev-wrap", 1.0)
	var mid: Dictionary = view.pose_at(0.5)
	_check(absf(absf(float(mid.get("pitch", 0.0))) - PI) < 0.2 and absf(absf(float(mid.get("psi", 0.0))) - PI) < 0.2, "U08 pose_at interpolates Euler angles across ±π")
	_check((view.pose_at(NAN) as Dictionary).is_empty() and (view.pose_at(INF) as Dictionary).is_empty(), "U08 pose_at rejects non-finite t")
	_check(mid.has("row") and mid.has("alpha") and view._pose_from_row(0).has("row"), "U08 pose dictionaries share row/alpha shape")
	# 008-2 #3: set_time in showcase mode keeps plane/trail/marker in sync and
	# does not let showcase() reset them behind the pose.
	view.showcase()
	var cam_before: Vector3 = view.camera_position()
	var show_pose: Dictionary = view.set_time(1.0)
	var show_pos: Vector3 = show_pose["pos"]
	_check(view._camera_mode == "showcase" and view.camera_position() == cam_before, "U08 showcase set_time leaves showcase camera untouched")
	_check(view.plane_world_position().distance_to(show_pos) < 1e-4 and view._marker.visible == true and view._marker.position.distance_to(Vector3(show_pos.x, 1.1, show_pos.z)) < 1e-4 and view._trail_mesh.get_surface_count() == 1, "U08 showcase set_time keeps plane/trail/marker in sync with pose")
	view.clear_flight()
	root.remove_child(view)
	view.free()
	await process_frame


func _u17_u18_canvas() -> void:
	var PC = load("res://scripts/paper_canvas.gd")
	var canvas = PC.new()
	canvas.size = Vector2(420, 420)
	root.add_child(canvas)
	await process_frame
	canvas.set_fold_data([], [], 0.21, 0.297, {}, "step")
	var grab := Vector2(0.06, 0.12)
	var targ := Vector2(0.15, 0.12)
	canvas.set_target({"grabPoint": [grab.x, grab.y], "targetPoint": [targ.x, targ.y], "grabRadius": 0.03, "snapDistance": 0.02, "moving": [], "hint": "U17"})
	var sr: Rect2 = canvas._sheet_rect()
	var start_frac := Vector2(grab.x / 0.21, grab.y / 0.297)
	var start_px: Vector2 = canvas.sheet_px_from_frac(start_frac)
	var travel_px: float = (targ.x - grab.x) / 0.21 * sr.size.x
	canvas._gui_input(_mouse_button_at(start_px, true))
	_check(canvas.drag_active == true, "U17 press on grab point starts drag")
	canvas._gui_input(_mouse_motion_at(start_px + Vector2(0.0, travel_px)))
	_check(canvas.has_method("drag_progress") and canvas.drag_progress() < 0.05 and not canvas.drag_should_snap(), "U17 perpendicular drag at 1x travel does not light green")
	canvas._gui_input(_mouse_motion_at(start_px - Vector2(travel_px, 0.0)))
	_check(canvas.has_method("drag_progress") and canvas.drag_progress() < 0.05 and not canvas.drag_should_snap(), "U17 reverse drag at 1x travel does not light green")
	canvas._gui_input(_mouse_motion_at(start_px + Vector2(travel_px * 0.3, 0.0)))
	_check(canvas.has_method("drag_progress") and absf(canvas.drag_progress() - 0.3) < 0.04 and not canvas.drag_should_snap(), "U17 forward 0.3x progress ~0.3 and no green")
	canvas._gui_input(_mouse_motion_at(start_px + Vector2(travel_px, 0.0)))
	_check(canvas.has_method("drag_progress") and canvas.drag_progress() > 0.95 and canvas.drag_should_snap(), "U17 forward 1x progress ~1.0 and green")
	# 010-2 #1/#2/#4: mirror Go EvaluateDrag in metres (wrong-direction veto,
	# direct-progress blend, snapDistance in metres) and keep ring == predicate.
	var cancelled := [0]
	canvas.drag_cancelled.connect(func(): cancelled[0] += 1)
	# short drag: 0.2× travel gives ~0.2 progress, not a distance-fallback 1.0.
	canvas._gui_input(_mouse_motion_at(start_px + Vector2(travel_px * 0.2, 0.0)))
	_check(absf(canvas.drag_progress() - 0.2) < 0.03 and not canvas.drag_should_snap(), "U17 short drag progress ~0.2 and not green")
	# wrong direction just past 14% of travel is vetoed by the kernel formula.
	canvas._gui_input(_mouse_motion_at(start_px - Vector2(travel_px * 0.2, 0.0)))
	_check(canvas.drag_progress() == 0.0 and not canvas.drag_should_snap() and canvas.drag_wrong_direction(), "U17 reverse drag beyond -0.14 is wrong-direction vetoed")
	# diagonal oblique drag: along 0.167 but perp > 0.72*travel → wrong-direction.
	var oblique_px: Vector2 = start_px + Vector2(0.015 / 0.21 * sr.size.x, 0.07 / 0.297 * sr.size.y)
	canvas._gui_input(_mouse_motion_at(oblique_px))
	_check(canvas.drag_wrong_direction() and canvas.drag_progress() == 0.0 and not canvas.drag_should_snap(), "U17 oblique drag is wrong-direction vetoed")
	# small travel + snap radius in metres: pointer within snapDistance but a
	# reverse drag is still vetoed (Go returns ShouldCommit=false).
	canvas.set_target({"grabPoint": [0.06, 0.12], "targetPoint": [0.09, 0.12], "grabRadius": 0.05, "snapDistance": 0.02, "moving": [], "hint": "U17b"})
	var targ2_px: Vector2 = canvas.sheet_px_from_frac(Vector2(0.09 / 0.21, 0.12 / 0.297))
	canvas._gui_input(_mouse_button_at(targ2_px, true))
	canvas._gui_input(_mouse_motion_at(canvas.sheet_px_from_frac(Vector2(0.075 / 0.21, 0.12 / 0.297))))
	_check(canvas.drag_wrong_direction() and not canvas.drag_should_snap() and canvas.drag_progress() == 0.0, "U17 reverse drag inside snap radius is vetoed like Go EvaluateDrag")
	canvas._gui_input(_mouse_motion_at(targ2_px))
	_check(not canvas.drag_wrong_direction() and canvas.drag_should_snap() and canvas.drag_progress() >= 0.68, "U17 pointer inside snap radius turns green")
	# 010-1 #2: set_target and clear_data interrupt an active drag via drag_cancelled.
	canvas.set_target({"grabPoint": [0.06, 0.12], "targetPoint": [0.15, 0.12], "grabRadius": 0.03, "snapDistance": 0.02, "moving": [], "hint": "U17c"})
	cancelled[0] = 0
	canvas._gui_input(_mouse_button_at(start_px, true))
	_check(canvas.drag_active == true, "U17b drag restarted before set_target")
	canvas.set_target({})
	_check(canvas.drag_active == false and cancelled[0] == 1, "U17 set_target cancels active drag with drag_cancelled")
	canvas.set_target({"grabPoint": [0.06, 0.12], "targetPoint": [0.15, 0.12], "grabRadius": 0.03, "snapDistance": 0.02, "moving": [], "hint": "U17d"})
	canvas._gui_input(_mouse_button_at(start_px, true))
	cancelled[0] = 0
	canvas.clear_data()
	_check(canvas.drag_active == false and cancelled[0] == 1, "U17 clear_data cancels active drag with drag_cancelled")
	# 010-1 #4: empty anim frames keep anim_progress negative and inert.
	canvas.set_anim_frames([])
	_check(not canvas.is_animating() and canvas.anim_progress < 0.0, "U17 set_anim_frames([]) leaves anim_progress negative")
	canvas.set_anim_progress(0.5)
	_check(canvas.anim_progress < 0.0, "U17 set_anim_progress stays inert after empty frames")
	# 010-1 #1/#3 + 010-2 minor: malformed crease, degenerate polygons and
	# INF dimensions render without runtime errors and sanitise state.
	canvas.set_fold_data([], [], INF, NAN, {"hasLine": true, "lineA": [0.5], "lineB": null}, "s")
	_check(canvas.sheet_w == 0.21 and canvas.sheet_h == 0.297, "U17 non-finite sheet dimensions fall back to A4")
	canvas.set_target({"grabPoint": ["0.1", 0.2], "targetPoint": [0.1], "grabRadius": "0.03"})
	_check(canvas._target_point("grabPoint") == Vector2.ZERO and canvas._target_point("targetPoint") == Vector2.ZERO, "U17 non-numeric target coordinates fall back to origin")
	canvas.clear_data()
	var collinear := [{"x": 0.0, "y": 0.0}, {"x": 0.1, "y": 0.0}, {"x": 0.2, "y": 0.0}]
	canvas.set_fold_data([collinear], [], 0.21, 0.297, {"hasLine": true, "lineA": [0.5], "lineB": null}, "s")
	canvas.set_anim_frames([[{"points": [[0.0, 0.0], [0.1, 0.0], [0.2, 0.0]], "back": false, "opacity": 1.0}]])
	canvas.set_anim_progress(0.5)
	await process_frame
	await process_frame
	_check(canvas.is_animating(), "U17 degenerate animation frame renders without error")
	canvas.clear_anim()
	canvas.clear_data()
	canvas.set_target({"grabPoint": [0.06, 0.12], "targetPoint": [0.15, 0.12], "grabRadius": 0.03, "snapDistance": 0.02, "moving": [], "hint": "U17e"})
	canvas._gui_input(_mouse_button_at(start_px, true))
	canvas._gui_input(_mouse_motion_at(start_px + Vector2(travel_px, 0.0)))
	canvas.set_anim_frames([[{"points": [[0.0, 0.0], [0.1, 0.0], [0.05, 0.1]], "back": false, "opacity": 1.0}]])
	_check(canvas.drag_active == false, "U17 set_anim_frames cancels active drag")
	canvas.set_anim_progress(5.0)
	_check(absf(canvas.anim_progress - 1.0) < 1e-6, "U18 anim progress clamps above 1.0")
	canvas.set_anim_progress(-3.0)
	_check(absf(canvas.anim_progress - 0.0) < 1e-6, "U18 anim progress clamps below 0.0")
	canvas.clear_anim()
	canvas.set_target({"grabPoint": [0.1], "targetPoint": []})
	var tp_ok := false
	if canvas.has_method("_target_point"):
		var tp = canvas._target_point("targetPoint")
		tp_ok = typeof(tp) == TYPE_VECTOR2 and tp == Vector2.ZERO
	_check(tp_ok, "U17 malformed target arrays fall back to origin")
	canvas.set_target({})
	root.remove_child(canvas)
	canvas.free()
	await process_frame


func _u11_session_strict() -> void:
	var real_bridge: Object = main.bridge
	var stub := _StubBridge.new()
	stub.open_resp = '{"ok":true,"locked":true,"read_only":false,"entries":{}}'
	stub.session_resp = '{"ok":"false","readOnly":0,"state":{"screen":"home"}}'
	main.bridge = stub
	main._read_only = false
	main._persist_frozen = false
	main._error = ""
	main._init_session()
	_check(bool(main._read_only) and bool(main._persist_frozen) and str(main._error).contains("类型无效"), "U11 string ok + numeric readOnly forced read-only+frozen")
	stub.session_resp = '{"ok":true,"readOnly":0,"state":{"screen":"home"}}'
	main._read_only = false
	main._persist_frozen = false
	main._error = ""
	main._init_session()
	_check(bool(main._read_only) and bool(main._persist_frozen), "U11 numeric readOnly forced read-only+frozen")
	main.bridge = real_bridge
	main._read_only = false
	main._persist_frozen = false
	main._error = ""
	main._init_session()
	await process_frame
	_check(not bool(main._read_only) and not bool(main._persist_frozen), "U11 real session restored after stub checks")


func _u13_home_fold() -> void:
	main.state["dailyOffer"] = {"date": "2026-12-26", "eventName": "距离赛", "targetText": "t", "windText": "w", "bestDisplay": "b"}
	main._update_home()
	_check(_label("DailyEntryLabel").text.contains("2026-12-26") and not _btn("DailyChallengeButton").disabled, "U13 home shows daily offer when present")
	main.state.erase("dailyOffer")
	main._update_home()
	_check(_label("DailyEntryLabel").text == "", "U13 empty dailyOffer clears stale home text")
	_check(_btn("DailyChallengeButton").disabled == true, "U13 empty dailyOffer disables daily button")
	main._init_session()
	await process_frame
	# Fold step 2 has opCount 2; advance to subOp 1 and check the displayed caption.
	await _reset_save_to_empty()
	await _press("PlaneButton_dart")
	await _press("BeginFoldButton")
	main._reduce_motion = true
	await _press("FoldNextButton")
	await _press("FoldNextButton")
	await _press("FoldNextButton")
	_check(int(_st().get("step", -1)) == 2 and int(_st().get("subOp", -1)) == 1, "U13 reached multi-subOp step 2 subOp 1")
	_check(_label("FoldStepTitle").text.contains("（第 2/2 侧）"), "U13 fold title shows subOp 2/2")
	_check(_label("FoldProgress").text.contains("子操作 2/2"), "U13 fold progress shows subOp 2/2")
	var layer_label: String = str((_snap().get("fold_canvas", {}) as Dictionary).get("step_label", ""))
	_check(layer_label.contains("子操作 2") and not layer_label.contains("子操作 1"), "U13 fold canvas caption uses 1-based subOp: " + layer_label)


func _u14_fold_guards() -> void:
	await _reset_save_to_empty()
	await _press("PlaneButton_dart")
	await _press("BeginFoldButton")
	main._reduce_motion = true
	main._fold_dragging = true
	main._on_fold_auto()
	_check(bool(_snap().get("auto_running", true)) == false and main._auto_timer.is_stopped(), "U14 auto demo refuses to start while fold drag active")
	main._auto_running = true
	var step_before_tick := int(_st().get("step", -1))
	main._on_auto_tick()
	_check(int(_st().get("step", -1)) == step_before_tick, "U14 auto tick does not advance while fold drag active")
	main._fold_dragging = false
	main._stop_auto()
	main._cancel_fold_anim()
	main._on_fold_drag_started(Vector2(0.5, 0.5))
	_check(bool(main._fold_dragging) == true, "U14 drag started sets _fold_dragging")
	await _press("HomeButton")
	_check(_st().get("screen", "") == "home", "U14 left fold screen with drag active")
	var step_before_end := int(_st().get("step", -1))
	var rb14: Object = main.bridge
	var stub14 := _StubBridge.new()
	stub14.action_resp = '{"ok":false,"error":"injected fold_drag rejection"}'
	main.bridge = stub14
	main._error = ""
	main._fold_dragging = true  # stale drag flag on a non-fold screen
	main._on_fold_drag_ended(Vector2(0.2, 0.2))
	_check(stub14.calls.is_empty() and int(_st().get("step", -1)) == step_before_end and bool(main._fold_dragging) == false, "U14 drag end after leaving fold dispatches nothing (bridge calls=" + str(stub14.calls) + ")")
	main.bridge = rb14


func _u15_flight_recovery() -> void:
	await _reset_save_to_empty()
	await _drive_current_main("dart", "a4", "80", "copy", 20.0, 15.0)
	await _press("ThrowButton")
	_check(_st().get("screen", "") == "flight" and bool(_snap().get("play_active", false)), "U15 flight screen active before injected settle failure")
	var rb2: Object = main.bridge
	var stub2 := _StubBridge.new()
	stub2.action_resp = '{"ok":false,"error":"injected settle failure"}'
	main.bridge = stub2
	await _press("SkipButton")
	_check(_st().get("screen", "") == "flight" and _label("FlightStatus").text.contains("操作失败") and _label("FlightStatus").text.contains("重播"), "U15 failed settle shows recovery guidance: " + _label("FlightStatus").text)
	_check(not _btn("ReplayButton").disabled and not _btn("SkipButton").disabled and not _btn("CancelFlightButton").disabled and _btn("PauseButton").disabled, "U15 failed settle keeps replay/skip/cancel enabled, pause disabled")
	main._playing = true
	main._play_active = true
	await _press("CancelFlightButton")
	_check(_st().get("screen", "") == "flight" and _label("FlightStatus").text.contains("操作失败") and not _btn("ReplayButton").disabled, "U15 failed cancel keeps recovery controls")
	main.bridge = rb2


func _u16_catalog_mesh() -> void:
	await _reset_save_to_empty()
	var saved_planes: Dictionary = main._planes_by_id
	main._planes_by_id = {}
	main._error = ""
	main._state_notice = ""
	main._on_plane_pressed("dart")
	_check(_st().get("screen", "") == "home" and _status_text_contains("目录为空"), "U16 empty catalog plane press refused with message")
	main._on_daily_start("dart")
	_check(_st().get("screen", "") == "home" and _status_text_contains("暂不可用"), "U16 empty catalog daily start refused with message")
	main._planes_by_id = saved_planes
	main.state.erase("dailyOffer")
	main._error = ""
	main._state_notice = ""
	main._on_daily_start("dart")
	_check(_st().get("screen", "") == "home" and _status_text_contains("暂不可用"), "U16 empty daily offer refused with message")
	main._update_daily()
	var dbtns = main.get("_daily_plane_buttons")
	_check(dbtns != null and dbtns.size() == 7 and (dbtns[0] as Button).disabled == true, "U16 daily plane buttons disabled when offer empty")
	var strict_meta: Dictionary = main._decode_mesh_payload({"ok": "true", "token": "t", "vertices": 1, "triangles": 1, "vertexBytes": 24, "normalBytes": 24, "indexBytes": 12, "stateDigest": "a"})
	_check(not bool(strict_meta.get("ok", true)) and str(strict_meta.get("error", "")).contains("真实网格不可用"), "U16 mesh payload requires real boolean ok=true")
	main._init_session()
	await process_frame


func _u18_slider_labels() -> void:
	await _reset_save_to_empty()
	# U18: labels must be initialised at construction, before the launch screen
	# is ever visited (baseline left them empty until the first _update_launch).
	_check(_label("Value_Angle").text == "20°", "U18 initial Angle label on fresh boot: " + _label("Value_Angle").text)
	_check(_label("Value_Speed").text == "12 m/s", "U18 initial Speed label on fresh boot: " + _label("Value_Speed").text)
	_check(_label("Value_Wind").text == "0 m/s", "U18 initial Wind label on fresh boot: " + _label("Value_Wind").text)
	_check(_label("Value_Crosswind").text == "0 m/s", "U18 initial Crosswind label on fresh boot: " + _label("Value_Crosswind").text)
	_check(_label("TrimValue_DihedralLeft").text == "0°" and _label("TrimValue_Winglet").text == "0°", "U18 initial trim labels on fresh boot")
	await _press("PlaneButton_dart")
	await _press("PaperButton_a4")
	await _press("WeightButton_80")
	await _press("GradeButton_copy")
	await _press("BeginFoldButton")
	await _continue_fold_to_completion()
	await _press("ToLaunchButton")
	_check(_label("Value_Angle").text == "20°", "U18 Angle label initialised with default: " + _label("Value_Angle").text)
	_check(_label("Value_Speed").text == "12 m/s", "U18 Speed label initialised with default: " + _label("Value_Speed").text)
	_check(_label("Value_Wind").text == "0 m/s", "U18 Wind label initialised with default: " + _label("Value_Wind").text)
	_check(_label("Value_Crosswind").text == "0 m/s", "U18 Crosswind label initialised with default: " + _label("Value_Crosswind").text)
	_check(_label("TrimValue_DihedralLeft").text == "0°" and _label("TrimValue_Winglet").text == "0°", "U18 trim labels initialised with 0°")
