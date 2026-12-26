extends SceneTree
## Headless 1800 s stress + sampling harness (v0.7.3 M10.3).
## Drives the real main.tscn UI loop (throw -> settle -> play again, periodic
## reopen) against a private synthetic workspace (SafeWorkspace) and records
## >=180 timestamped samples per 10 s window: memory (static/peak/RSS), object/
## node/orphan counts, open file descriptors, save-file hash, history size and
## anomaly flags. Writes JSONL to FOLDFLY_PERF_OUT (default: user://) and a
## summary JSON next to it. Headless only: no GPU/frame-time claim is made here
## (visible-window acceptance is a separate, explicitly authorised run).
## Usage: FOLDFLY_PERF_SECONDS=1800 FOLDFLY_PERF_OUT=/abs/out.jsonl \
##   godot --headless --path godot --script res://tests/perf_stress.gd

const MAIN_SCENE := "res://scenes/main.tscn"
const SafeWorkspace = preload("res://tests/safe_workspace.gd")

var save_dir := ""
var _ws_real := ""
var _ws_token := ""
var main: Node = null
var out_path := ""
var log_file: FileAccess = null
var sample_timer: Timer = null
var start_ms := 0
var target_ms := 1800000
var rounds := 0
var reopens := 0
var total_samples := 0
var window_samples := 0
var window_start_ms := 0
var window_mem_start := 0.0
var window_objects_start := 0.0
var window_nodes_start := 0.0
var window_orphans_max := 0
var window_rounds_start := 0
var window_min_count := 999999
var windows := 0
var short_windows := 0
var anomaly_count := 0
var dup_save_count := 0
var data_loss_count := 0
var history_max := 0
var round_durations: Array = []
var rss_first := -1
var rss_last := -1
var rss_max := -1
var fd_first := -1
var fd_last := -1
var fd_max := -1
var mem_first := 0.0
var mem_last := 0.0
var mem_max := 0.0
var obj_first := 0.0
var obj_last := 0.0
var obj_max := 0.0
var orphan_max := 0.0
var nodes_first := 0.0
var nodes_last := 0.0
var nodes_max := 0.0
var done := false
var driver_round_ms := 0
var last_round_start := 0

func _initialize() -> void:
	var ws: Dictionary = SafeWorkspace.create("perf")
	if not bool(ws.get("ok", false)):
		print("PERF RESULT failed safe_workspace_refused=", str(ws.get("error", "")))
		quit(1)
		return
	save_dir = str(ws.get("root", ""))
	_ws_real = str(ws.get("real", ""))
	_ws_token = str(ws.get("token", ""))
	OS.set_environment("FOLDFLY_SAVE_DIR", save_dir)
	out_path = OS.get_environment("FOLDFLY_PERF_OUT")
	if out_path == "":
		out_path = "user://perf_stress.jsonl"
	var secs := int(OS.get_environment("FOLDFLY_PERF_SECONDS"))
	if secs <= 0:
		secs = 1800
	target_ms = secs * 1000
	log_file = FileAccess.open(out_path, FileAccess.WRITE)
	if log_file == null:
		print("PERF RESULT failed cannot_open_out=", out_path)
		quit(1)
		return
	_run()

func _snap() -> Dictionary:
	return main.get_debug_snapshot()

func _st() -> Dictionary:
	return main.get_state()

func _btn(name: String) -> Button:
	return main.find_child(name, true, false) as Button

func _slider(name: String) -> HSlider:
	return main.find_child(name, true, false) as HSlider

func _press(name: String) -> bool:
	await process_frame
	var b := _btn(name)
	if b == null or not b.is_visible_in_tree() or b.disabled:
		_anomaly("press_failed", "button=" + name + " exists=" + str(b != null))
		return false
	b.emit_signal("pressed")
	await process_frame
	await process_frame
	return true

func _set_slider(name: String, v: float) -> void:
	var s := _slider(name)
	if s == null:
		_anomaly("slider_missing", name)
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

func _main_path() -> String:
	return save_dir.path_join("foldfly_save.json")

func _sha_main() -> String:
	if not FileAccess.file_exists(_main_path()):
		return ""
	return FileAccess.get_sha256(_main_path())

func _anomaly(kind: String, detail: String) -> void:
	anomaly_count += 1
	if log_file != null:
		log_file.store_line(JSON.stringify({"kind": "anomaly", "t": int(Time.get_unix_time_from_system() * 1000.0), "mono_ms": Time.get_ticks_msec(), "round": rounds, "anomaly": kind, "detail": detail}))
		log_file.flush()
	print("ANOMALY ", kind, " ", detail)

func _rss_kb() -> int:
	var out: Array = []
	var code := OS.execute("/bin/ps", ["-o", "rss=", "-p", str(OS.get_process_id())], out, true)
	if code == 0 and out.size() > 0:
		return int(str(out[0]).strip_edges())
	return -1

func _fd_count() -> int:
	var out: Array = []
	var code := OS.execute("/usr/sbin/lsof", ["-p", str(OS.get_process_id()), "-Fn"], out, true)
	if code == 0 and out.size() > 0:
		var n := 0
		for line in str(out[0]).split("\n"):
			if line.begins_with("f"):
				n += 1
		return n
	return -1

func _sample() -> void:
	if done or log_file == null:
		return
	var now := Time.get_ticks_msec()
	var st: Dictionary = _st() if main != null else {}
	var hist: Array = st.get("history", []) if typeof(st.get("history", [])) == TYPE_ARRAY else []
	var hsize := hist.size()
	if hsize > history_max:
		history_max = hsize
	var mem := Performance.get_monitor(Performance.MEMORY_STATIC)
	var objs := Performance.get_monitor(Performance.OBJECT_COUNT)
	var nodes := Performance.get_monitor(Performance.OBJECT_NODE_COUNT)
	var orphans := Performance.get_monitor(Performance.OBJECT_ORPHAN_NODE_COUNT)
	var rec := {
		"kind": "sample",
		"t": int(Time.get_unix_time_from_system() * 1000.0),
		"mono_ms": now,
		"mem_static": mem,
		"mem_peak": OS.get_static_memory_peak_usage(),
		"objects": objs,
		"resources": Performance.get_monitor(Performance.OBJECT_RESOURCE_COUNT),
		"nodes": nodes,
		"orphans": orphans,
		"screen": str(st.get("screen", "")),
		"round": rounds,
		"history": hsize,
		"save_sha8": _sha_main().substr(0, 8),
		"driver_round_ms": driver_round_ms,
	}
	log_file.store_line(JSON.stringify(rec))
	total_samples += 1
	window_samples += 1
	if mem > mem_max:
		mem_max = mem
	if objs > obj_max:
		obj_max = objs
	if nodes > nodes_max:
		nodes_max = nodes
	if orphans > orphan_max:
		orphan_max = orphans
	if now - window_start_ms >= 10000:
		var rss := _rss_kb()
		var fds := _fd_count()
		if rss_first < 0:
			rss_first = rss
		rss_last = rss
		if rss > rss_max:
			rss_max = rss
		if fd_first < 0:
			fd_first = fds
		fd_last = fds
		if fds > fd_max:
			fd_max = fds
		mem_last = mem
		obj_last = objs
		nodes_last = nodes
		if mem_first == 0.0:
			mem_first = window_mem_start
		if obj_first == 0.0:
			obj_first = window_objects_start
		if nodes_first == 0.0:
			nodes_first = window_nodes_start
		windows += 1
		if window_samples < window_min_count:
			window_min_count = window_samples
		var short := window_samples < 180
		if short:
			short_windows += 1
		log_file.store_line(JSON.stringify({
			"kind": "window", "index": windows, "t": int(Time.get_unix_time_from_system() * 1000.0), "mono_ms": now,
			"elapsed_ms": now - window_start_ms, "samples": window_samples, "min_required": 180, "short": short,
			"rss_kb": rss, "fds": fds, "mem_static_end": mem, "mem_static_start": window_mem_start,
			"objects_start": window_objects_start, "objects_end": objs, "orphans_max": window_orphans_max,
			"rounds_done": rounds - window_rounds_start,
		}))
		window_samples = 0
		window_start_ms = now
		window_mem_start = mem
		window_objects_start = objs
		window_nodes_start = nodes
		window_orphans_max = int(orphans)
		window_rounds_start = rounds
	if window_samples % 20 == 0:
		log_file.flush()

func _verify_disk(label: String, prev_sha: String, prev_hist: int) -> void:
	var st := _st()
	var hist: Array = st.get("history", []) if typeof(st.get("history", [])) == TYPE_ARRAY else []
	var hsize := hist.size()
	if hsize != prev_hist + 1 and not (prev_hist >= 20 and hsize == 20):
		if hsize < prev_hist:
			data_loss_count += 1
			_anomaly("history_loss", "%s prev=%d now=%d" % [label, prev_hist, hsize])
		else:
			dup_save_count += 1
			_anomaly("history_duplicate_or_extra", "%s prev=%d now=%d" % [label, prev_hist, hsize])
	if prev_hist < 20 and hsize == prev_hist:
		dup_save_count += 1
		_anomaly("duplicate_save", "%s history unchanged at %d" % [label, hsize])
	var sha := _sha_main()
	if sha == "" or sha == prev_sha:
		dup_save_count += 1
		_anomaly("save_unchanged", "%s sha=%s" % [label, sha.substr(0, 8)])
	var raw := FileAccess.get_file_as_string(_main_path())
	var parsed = JSON.parse_string(raw)
	if typeof(parsed) != TYPE_DICTIONARY or int((parsed as Dictionary).get("schema", -1)) != 1 or typeof((parsed as Dictionary).get("entries", null)) != TYPE_DICTIONARY:
		data_loss_count += 1
		_anomaly("main_invalid", "%s bytes=%d" % [label, raw.length()])
	var bak := save_dir.path_join("foldfly_save.json.bak")
	if not FileAccess.file_exists(bak):
		_anomaly("backup_missing", label)
	else:
		var braw := FileAccess.get_file_as_string(bak)
		if typeof(JSON.parse_string(braw)) != TYPE_DICTIONARY:
			data_loss_count += 1
			_anomaly("backup_invalid", label)
	if FileAccess.file_exists(save_dir.path_join("foldfly_save.pending.json")):
		_anomaly("pending_marker_left", label)
	for f in DirAccess.get_files_at(save_dir):
		if f.ends_with(".tmp") or f.contains(".tmp."):
			_anomaly("tmp_leftover", label + " file=" + f)

func _enter_launch_from_home() -> bool:
	if not await _press("PlaneButton_dart"):
		return false
	if _st().get("screen", "") != "paper":
		_anomaly("screen_unexpected", "after PlaneButton_dart: " + str(_st().get("screen", "")))
		return false
	if not await _press("BeginFoldButton"):
		return false
	var guard := 0
	while not bool(_st().get("foldComplete", false)) and guard < 30:
		await _press("FoldNextButton")
		guard += 1
	if not bool(_st().get("foldComplete", false)):
		_anomaly("fold_incomplete", "guard=" + str(guard))
		return false
	if not await _press("ToLaunchButton"):
		return false
	if _st().get("screen", "") != "launch":
		_anomaly("screen_unexpected", "after ToLaunchButton: " + str(_st().get("screen", "")))
		return false
	await _set_slider("AngleSlider", 20.0)
	await _set_slider("SpeedSlider", 15.0)
	return true

func _round() -> void:
	last_round_start = Time.get_ticks_msec()
	if _st().get("screen", "") != "launch":
		_anomaly("round_start_screen", str(_st().get("screen", "")))
		return
	var prev_sha := _sha_main()
	var hist: Array = _st().get("history", [])
	var prev_hist := hist.size()
	if not await _press("ThrowButton"):
		return
	if _st().get("screen", "") != "flight":
		_anomaly("throw_no_flight", str(_st().get("screen", "")))
		return
	if not await _press("SkipButton"):
		return
	if _st().get("screen", "") != "result":
		_anomaly("settle_no_result", str(_st().get("screen", "")))
		return
	if bool(_snap().get("save_failed", true)):
		_anomaly("save_failed_flag", "round=" + str(rounds))
	_verify_disk("round=" + str(rounds), prev_sha, prev_hist)
	if rounds % 5 == 0:
		if not await _press("ReplayLastButton"):
			return
		if not await _press("CancelFlightButton"):
			return
	else:
		if not await _press("PlayAgainButton"):
			return
	if _st().get("screen", "") != "launch":
		_anomaly("playagain_no_launch", str(_st().get("screen", "")))
	if rounds % 25 == 24:
		var before_hist := (_st().get("history", []) as Array).size()
		if not await _press("HomeButton"):
			return
		await _close_main()
		await _fresh_main()
		var after_hist := (_st().get("history", []) as Array).size()
		if _st().get("screen", "") != "home" or after_hist != before_hist:
			_anomaly("reopen_mismatch", "screen=%s before=%d after=%d" % [str(_st().get("screen", "")), before_hist, after_hist])
			if after_hist < before_hist:
				data_loss_count += 1
		reopens += 1
		if not await _enter_launch_from_home():
			_anomaly("reenter_failed", "round=" + str(rounds))
	driver_round_ms = Time.get_ticks_msec() - last_round_start
	round_durations.append(driver_round_ms)

func _pct(arr: Array, p: float) -> int:
	if arr.is_empty():
		return 0
	var sorted := arr.duplicate()
	sorted.sort()
	var idx := int(clampf(ceil(p * sorted.size()) - 1.0, 0.0, float(sorted.size() - 1)))
	return int(sorted[idx])

func _run() -> void:
	await process_frame
	await process_frame
	await _fresh_main()
	start_ms = Time.get_ticks_msec()
	window_start_ms = start_ms
	window_mem_start = Performance.get_monitor(Performance.MEMORY_STATIC)
	window_objects_start = Performance.get_monitor(Performance.OBJECT_COUNT)
	window_nodes_start = Performance.get_monitor(Performance.OBJECT_NODE_COUNT)
	window_orphans_max = int(Performance.get_monitor(Performance.OBJECT_ORPHAN_NODE_COUNT))
	sample_timer = Timer.new()
	sample_timer.wait_time = 0.04
	sample_timer.one_shot = false
	sample_timer.timeout.connect(_sample)
	root.add_child(sample_timer)
	sample_timer.start()
	print("PERF start seconds=", target_ms / 1000, " out=", out_path, " save_dir=", save_dir)
	var entered := await _enter_launch_from_home()
	if not entered:
		_anomaly("initial_enter_failed", "could not reach launch")
	var guard_loops := 0
	while Time.get_ticks_msec() - start_ms < target_ms and guard_loops < 2000000:
		guard_loops += 1
		await _round()
		rounds += 1
		await create_timer(0.12).timeout
	done = true
	sample_timer.stop()
	await _press("HomeButton")
	await _close_main()
	var cleanup: Dictionary = SafeWorkspace.remove_tree(save_dir, _ws_real, _ws_token)
	var elapsed_ms := Time.get_ticks_msec() - start_ms
	var summary := {
		"kind": "summary", "result": "ok" if (anomaly_count == 0 and short_windows == 0 and bool(cleanup.get("ok", false))) else "failed",
		"target_sec": target_ms / 1000, "elapsed_sec": elapsed_ms / 1000.0,
		"rounds": rounds, "reopens": reopens, "total_samples": total_samples, "windows": windows,
		"min_samples_per_window": window_min_count if windows > 0 else 0, "short_windows": short_windows,
		"anomaly_count": anomaly_count, "duplicate_save_count": dup_save_count, "data_loss_count": data_loss_count,
		"history_max": history_max, "round_ms_p50": _pct(round_durations, 0.50), "round_ms_p95": _pct(round_durations, 0.95), "round_ms_p99": _pct(round_durations, 0.99),
		"rss_kb_first": rss_first, "rss_kb_last": rss_last, "rss_kb_max": rss_max,
		"fds_first": fd_first, "fds_last": fd_last, "fds_max": fd_max,
		"mem_static_first": mem_first, "mem_static_last": mem_last, "mem_static_max": mem_max,
		"objects_first": obj_first, "objects_last": obj_last, "objects_max": obj_max,
		"nodes_first": nodes_first, "nodes_last": nodes_last, "nodes_max": nodes_max, "orphans_max": orphan_max,
		"cleanup_ok": bool(cleanup.get("ok", false)), "cleanup_error": str(cleanup.get("error", "")),
	}
	log_file.store_line(JSON.stringify(summary))
	log_file.flush()
	log_file.close()
	var sum_path := out_path.get_basename() + "-summary.json"
	var sf := FileAccess.open(sum_path, FileAccess.WRITE)
	if sf != null:
		sf.store_string(JSON.stringify(summary, "  ") + "\n")
		sf.close()
	print("PERF RESULT ", summary["result"], " elapsed_sec=", summary["elapsed_sec"], " rounds=", rounds, " samples=", total_samples, " windows=", windows, " min_samples_per_window=", summary["min_samples_per_window"], " short_windows=", short_windows, " anomalies=", anomaly_count, " dup_save=", dup_save_count, " data_loss=", data_loss_count)
	quit(0 if summary["result"] == "ok" else 1)
