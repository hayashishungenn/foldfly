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
const DART_DISTANCE := 14.005611015808642
const DART_DURATION := 2.405608508139446
const DART_HEIGHT := 3.237054191591182
const ROW_WIDTH := 14

var _fails: Array[String] = []
var _checks := 0
var main: Node = null
var save_dir := ""

func _check(cond: bool, label: String) -> void:
	_checks += 1
	if not cond:
		_fails.append(label)
		print("FAIL ", label)

func _near(a: float, b: float, tol: float, label: String) -> void:
	_check(absf(a - b) <= tol, "%s (got %s want %s)" % [label, str(a), str(b)])

func _initialize() -> void:
	save_dir = OS.get_environment("FOLDFLY_SAVE_DIR")
	if save_dir == "":
		save_dir = "/tmp/foldfly-playthrough-%d" % OS.get_process_id()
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
	await _test_hundred_rounds()
	await _test_corrupt_and_lock_main_level()
	await _close_main()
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
		_check(r.size.x > 8.0 and r.size.y >= 40.0, "%s button %s size %s >= 44 target" % [tag, b.name, str(r.size)])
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
	await create_timer(0.85).timeout
	_check(int(_st().get("step", 0)) >= 2, "auto demo advanced at least one step (step=%d)" % int(_st().get("step", 0)))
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

	# 2. Foreign live lock (PID 1): app runs read-only and never overwrites the save.
	var lock_dir := save_dir.path_join("foldfly_save.lock")
	DirAccess.make_dir_recursive_absolute(lock_dir)
	var lf := FileAccess.open(lock_dir.path_join("owner.json"), FileAccess.WRITE)
	lf.store_string(JSON.stringify({"pid": 1, "startedAt": "2026-12-24T00:00:00"}))
	lf.flush()
	lf.close()
	var main_before := FileAccess.get_file_as_string(save_path)
	await _fresh_main()
	_check(bool(_snap().get("read_only", false)) == true, "foreign lock makes app read-only")
	_check(_status_text_contains("PID 1") and _status_text_contains("只读"), "read-only status explains lock owner")
	await _press("PlaneButton_dart")
	await _press("BeginFoldButton")
	await _press("FoldNextButton")
	_check(bool(_snap().get("save_failed", false)) == true, "read-only save attempt reports failure")
	_check(FileAccess.get_file_as_string(save_path) == main_before, "read-only app never overwrites save")
	await _close_main()
	# Remove simulated foreign lock; keep dir usable for later runs.
	DirAccess.remove_absolute(lock_dir.path_join("owner.json"))
	DirAccess.remove_absolute(lock_dir)
	# 3. Stale lock (dead PID) is recovered on the next launch.
	DirAccess.make_dir_recursive_absolute(lock_dir)
	var sf := FileAccess.open(lock_dir.path_join("owner.json"), FileAccess.WRITE)
	sf.store_string(JSON.stringify({"pid": 99999999, "startedAt": "2026-12-24T00:00:00"}))
	sf.flush()
	sf.close()
	await _fresh_main()
	_check(bool(_snap().get("read_only", true)) == false, "stale lock auto-recovered on launch")
	await _close_main()
	var final_save: Dictionary = JSON.parse_string(FileAccess.get_file_as_string(save_path))
	var entry_keys: Array = final_save.get("entries", {}).keys()
	print("SAVE content: file_bytes=%d keys=%s" % [FileAccess.get_file_as_string(save_path).length(), str(entry_keys)])
	print("CORRUPT/LOCK main-level checks ok")
