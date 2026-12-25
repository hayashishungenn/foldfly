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

func _set_slider(name: String, v: float) -> void:
	var s := _slider(name)
	if s == null:
		_check(false, "slider missing: " + name)
		return
	s.value = v
	await process_frame
	await process_frame

func _fresh_main() -> void:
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

func _run() -> void:
	await process_frame
	print("FoldFly playthrough starting, save_dir=", save_dir)
	await _fresh_main()
	await _test_initial_home()
	await _test_dart_full_flow()
	await _test_replay_natural_end()
	await _test_reopen_history_and_clear()
	await _test_draft_lifecycle()
	await _test_classic_planes()
	await _test_all_planes_fold_and_mesh()
	await _test_keyboard_and_invalid_actions()
	await _test_flight_error_recovery_ui()
	await _test_history_mesh_identity_ui()
	await _test_fold_drag_undo_redo_ui()
	await _test_fold_animation_and_auto_cancel_ui()
	await _test_launch_trim_preview_charge_ui()
	await _test_accessibility_focus_contrast_layout()
	await _test_daily_ui()
	await _test_persistence_fault_ui()
	await _test_post_publish_corruption_ui()
	await _test_pending_marker_accept_ui()
	await _test_readonly_invalid_store_ui()
	await _test_persistence_fail_closed_ui()
	await _test_payload_validation_ui()
	await _test_hundred_rounds()
	await _test_corrupt_and_lock_main_level()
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
	print("HOME layout default+narrow ok, buttons checked")

func _test_dart_full_flow() -> void:
	await _fresh_main()
	await _press("PlaneButton_dart")
	var st := _st()
	_check(st.get("screen", "") == "paper" and st.get("planeId", "") == "dart", "open dart -> paper")
	_check(_panel("PaperPanel").visible, "paper panel visible")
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
	_check(bool(snap.get("play_active", true)) == true, "playback active on flight entry")
	_check(int(snap.get("flight_mesh", {}).get("vertices", 0)) == 58, "flight view carries real folded mesh")
	_check(str(snap.get("play_revision", "")).contains("#s"), "flight samples token from session bridge")
	_check(int(st.get("lastFlight", {}).get("sampleCount", 0)) == 76, "76 authoritative samples")
	# Pause immediately, then scrub to 0%: exact kernel launch pose.
	await _press("PauseButton")
	await _set_slider("PlaybackSlider", 0.0)
	snap = _snap()
	var start_pose: Dictionary = snap.get("flight_pose", {})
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
		var last_base := 75 * ROW_WIDTH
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
	_check(bool(replaying.get("playing", false)) == true and float(replaying.get("play_time", 9.0)) < paused_time + 0.05, "replay restarts playhead")
	await _press("PauseButton")
	# Scrub to 50%: pose must equal linear interpolation of kernel rows.
	await _set_slider("PlaybackSlider", 50.0)
	var mid: Dictionary = _snap()
	var mid_pose: Dictionary = mid.get("flight_pose", {})
	_check(absf(float(mid_pose.get("time", 0.0)) - DART_DURATION * 0.5) < 0.02, "scrub 50% time ≈ duration/2")
	var rows2: PackedFloat64Array = main._play_rows
	var want_t := DART_DURATION * 0.5
	var lo := 0
	while lo < 75 and rows2[(lo + 1) * ROW_WIDTH] < want_t:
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
	await _close_main()
	await _fresh_main()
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
	var old_rev: String = str(_snap().get("play_revision", ""))
	await _press("CancelFlightButton")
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
	_check(FileAccess.get_file_as_string(save_path) == save_text, "loading legacy history does not rewrite save file")
	await _press("BackFromHistoryButton")
	await _close_main()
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
	for i in rounds:
		await _press("ThrowButton")
		if _st().get("screen", "") != "flight":
			break
		await _press("SkipButton")
		if _st().get("screen", "") != "result":
			break
		if i % 5 == 0:
			await _press("ReplayLastButton")
			await _press("CancelFlightButton")
		else:
			await _press("PlayAgainButton")
		if _st().get("screen", "") != "launch":
			break
		ok += 1
	var elapsed := Time.get_ticks_msec() - t0
	var st := _st()
	_check(ok == rounds, "100 repeated throw/settle/play-again rounds completed (%d)" % ok)
	_check(int(st.get("history", []).size()) == 20, "history capped at 20 after 100 rounds")
	_check(st.get("screen", "") == "launch", "back on launch after 100 rounds")
	_check(bool(_snap().get("save_failed", true)) == false, "no save failures during 100 rounds")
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
	OS.delay_msec(250)
	# 3. After holder releases, a fresh main acquires the lock and can save.
	await _fresh_main()
	_check(bool(_snap().get("read_only", true)) == false, "lock acquired after holder exit")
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
	_check(digest_with_adj.length() == 64, "digest available after adjusted fold")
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
	_check(_btn("FoldNextButton").disabled and _btn("FoldPrevButton").disabled, "fold controls disabled while animating")
	var t0 := Time.get_ticks_msec()
	await create_timer(0.32).timeout
	var mid_prog := float(_snap().get("fold_anim_progress", 0.0))
	_check(mid_prog > 0.15 and mid_prog < 0.85, "animation progress mid-way: %.2f" % mid_prog)
	var waited := 0
	while bool(_snap().get("fold_animating", false)) and waited < 1800:
		await process_frame
		waited += 10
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
	await _press("HistoryReplay_0")
	_check(float(_st().get("trim", {}).get("winglet", 0)) == 15.0, "history replay restores frozen trim")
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
	_check(str(p.get("main_sha256", "")) == _sha_file(main_path) and str(p.get("entries_digest", "")) != "", "postpub ui hashes/digest match real disk")
	var saves_before := int(snap.get("save_count", 0))
	await _press("FoldNextButton")
	snap = _snap()
	_check(_status_text_contains("冻结") and str(snap.get("status_tone", "")) == "bad" and int(_st().get("step", -1)) == 2, "postpub ui second dirty action rejected frozen and rolled back")
	_check(bool(snap.get("persist_frozen", false)) and int(snap.get("save_count", 0)) == saves_before, "postpub ui no retry/save counted")
	_check(_read_text(main_path) == corrupt_raw and _sha_file(bak_path) == pre_main_sha, "postpub ui frozen rejection left disk untouched")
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
	_check(_read_text(main_path) == corrupt_raw and bool(snap.get("persist_frozen", false)), "postpub ui first accept click changed nothing")
	await _press("AcceptCurrentStoreButton")
	snap = _snap()
	_check(_status_text_contains("解析") and bool(snap.get("persist_frozen", false)) and _read_text(main_path) == corrupt_raw, "postpub ui accept current refuses corrupt main and stays frozen")
	# Restore verified backup requires two clicks, then reloads session home.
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
		if fnm.begins_with("foldfly_save.conflict-") and _read_text(save_dir.path_join(fnm)) == corrupt_raw:
			conflict_ok = true
		if fnm.begins_with("foldfly_save.pending-restored-"):
			resolved_ok = true
		fnm = dd.get_next()
	dd.list_dir_end()
	_check(conflict_ok and resolved_ok, "postpub ui restore backup archived corrupt main + resolved marker evidence")
	await _press("PlaneButton_dart")
	await _press("BeginFoldButton")
	snap = _snap()
	_check(_st().get("screen", "") == "fold" and not bool(snap.get("persist_frozen", true)) and int(snap.get("save_count", 0)) >= 1, "postpub ui save works again after explicit restore backup")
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
	_check(_sha_file(main_path) == ext_sha and _sha_file(bak_path) == bak_sha, "accept ui kept external main + backup bytes unchanged")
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
	await _press("PlaneButton_dart")
	await _press("BeginFoldButton")
	_check(_st().get("screen", "") == "fold" and not bool(_snap().get("persist_frozen", true)), "accept ui save works after accept")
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
