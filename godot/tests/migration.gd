extends SceneTree
## M10.4 save migration equivalence — UI half (Store -> Session -> UI).
##
## Reads the synthetic manifest produced by the Go half
## (cmd/foldflygodot/v073_migration_test.go, TestM104_MigrationEquivalence),
## boots the real main.tscn scene against copies of each release fixture and
## verifies the canonical business snapshot visible in the UI:
##   - read-only boot: draft step/subOp/adjustments, 3 history rows (active
##     replayable + legacy read-only + quarantined read-only), daily PB
##     date/value, legacy and unknown keys preserved byte-for-byte;
##   - history replay through the real HistoryReplay_i button;
##   - real-button write-back (resume draft -> fold_next twice), reopen,
##     replay, backup rotation;
##   - pending marker: frozen refusal, then explicit two-click accept current
##     and explicit two-click restore backup on separate copies;
##   - future schema2: read-only downgrade prompt, writes blocked and refused.
##
## Run (testhooks bridge must be installed):
##   FOLDFLY_M104_ROOT=/tmp/foldfly-m104 FOLDFLY_M104_UI_REPORT=.../ui-report.json \
##     godot --headless --path godot --script res://tests/migration.gd
## Never touches any real user save; only synthetic copies under the root.

const MAIN_SCENE := "res://scenes/main.tscn"
const SAVE_NAME := "foldfly_save.json"
const BACKUP_NAME := "foldfly_save.json.bak"
const PENDING_NAME := "foldfly_save.pending.json"
const DRAFT_KEY := "foldfly-workshop-draft-v1"
const HISTORY_KEY := "foldfly-flight-history-v1-f6-a7"
const DAILY_KEY := "foldfly-daily-best-2026-12-26"
const CLOCK := "2026-12-26T10:00:00Z"

var _root := ""
var _fails: Array[String] = []
var _checks := 0
var main: Node = null
var report := {"task": "M10.4-ui", "versions": [], "pending": {}, "future": {}}

func _check(cond: bool, label: String) -> void:
	_checks += 1
	if not cond:
		_fails.append(label)
		print("FAIL ", label)

func _near(a: float, b: float, tol: float, label: String) -> void:
	_check(absf(a - b) <= tol, "%s (got %s want %s)" % [label, str(a), str(b)])

func _initialize() -> void:
	_root = OS.get_environment("FOLDFLY_M104_ROOT")
	if _root == "":
		print("RESULT failed checks=1 failures=1 m10.4_ui reason=FOLDFLY_M104_ROOT_not_set")
		quit(1)
		return
	OS.set_environment("FOLDFLY_REDUCE_MOTION", "1")
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "1")
	_run()

func _frames(n: int = 1) -> void:
	for i in range(n):
		await process_frame

func _json(raw: String) -> Dictionary:
	var p = JSON.parse_string(raw)
	return p if typeof(p) == TYPE_DICTIONARY else {}

func _label(name: String) -> Label:
	return main.find_child(name, true, false) as Label

func _btn(name: String) -> Button:
	return main.find_child(name, true, false) as Button

func _panel(name: String) -> Control:
	return main.find_child(name, true, false) as Control

func _sha_file(path: String) -> String:
	if not FileAccess.file_exists(path):
		return "missing"
	var bytes := FileAccess.get_file_as_bytes(path)
	if bytes.is_empty():
		return "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	var ctx := HashingContext.new()
	ctx.start(HashingContext.HASH_SHA256)
	ctx.update(bytes)
	return ctx.finish().hex_encode()

func _read_text(path: String) -> String:
	if not FileAccess.file_exists(path):
		return ""
	var f := FileAccess.open(path, FileAccess.READ)
	if f == null:
		return ""
	var t := f.get_as_text()
	f.close()
	return t

func _dir_files_sha(dir: String) -> Dictionary:
	var out := {}
	var d := DirAccess.open(dir)
	if d == null:
		return out
	d.list_dir_begin()
	var name := d.get_next()
	while name != "":
		if not d.current_is_dir():
			out[name] = _sha_file(dir.path_join(name))
		name = d.get_next()
	d.list_dir_end()
	return out

func _rm_work_dir(path: String) -> void:
	var work := _root.path_join("work")
	if _root == "" or (path != work and not path.begins_with(work + "/")):
		_check(false, "refused to remove non-work path: " + path)
		return
	if DirAccess.dir_exists_absolute(path) or FileAccess.file_exists(path):
		OS.execute("/bin/rm", ["-rf", path])

func _copy_dir(src: String, dst: String) -> void:
	DirAccess.make_dir_recursive_absolute(dst)
	var d := DirAccess.open(src)
	if d == null:
		_check(false, "cannot open src dir " + src)
		return
	d.list_dir_begin()
	var name := d.get_next()
	while name != "":
		var sp := src.path_join(name)
		var dp := dst.path_join(name)
		if d.current_is_dir():
			_copy_dir(sp, dp)
		else:
			var raw := FileAccess.get_file_as_bytes(sp)
			var f := FileAccess.open(dp, FileAccess.WRITE)
			if f == null:
				_check(false, "cannot copy " + sp)
			else:
				f.store_buffer(raw)
				f.flush()
				f.close()
		name = d.get_next()
	d.list_dir_end()

func _copy_fixture(src: String, dst: String) -> void:
	_rm_work_dir(dst)
	_copy_dir(src, dst)

func _close_main() -> void:
	if main != null:
		root.remove_child(main)
		main.free()
		main = null
		await _frames(2)

func _open_main(dir: String) -> void:
	await _close_main()
	OS.set_environment("FOLDFLY_SAVE_DIR", dir)
	var scene: PackedScene = load(MAIN_SCENE)
	main = scene.instantiate()
	root.add_child(main)
	await _frames(3)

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
	await _frames(2)
	return true

func _clock_and_refresh() -> bool:
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "1")
	var res := _json(str(main.bridge.session_set_clock(CLOCK)))
	main._act({"type": "open_daily"})
	await _frames(1)
	main._act({"type": "back_home"})
	await _frames(2)
	return bool(res.get("ok", false))

func _history_rows() -> Array:
	var out := []
	var st: Dictionary = main.get_state()
	var hist: Array = []
	if typeof(st.get("history", null)) == TYPE_ARRAY:
		hist = st.get("history", [])
	for i in range(hist.size()):
		var h: Dictionary = hist[i]
		var t := _label("HistoryTitle_%d" % i)
		var s := _label("HistoryStats_%d" % i)
		var m := _label("HistoryTime_%d" % i)
		var b := _btn("HistoryReplay_%d" % i)
		out.append({
			"index": i, "id": str(h.get("id", "")),
			"planeId": str(h.get("planeId", "")), "paperId": str(h.get("paperId", "")),
			"gsm": float(h.get("gsm", 0.0)), "grade": str(h.get("grade", "")),
			"distance": float(h.get("distance", 0.0)), "duration": float(h.get("duration", 0.0)),
			"height": float(h.get("height", 0.0)), "drift": float(h.get("drift", 0.0)),
			"createdAt": str(h.get("createdAt", "")),
			"replayable": bool(h.get("replayable", false)),
			"legacy": bool(h.get("legacy", false)),
			"invalid": bool(h.get("invalid", false)),
			"title": t.text if t != null else "MISSING",
			"stats": s.text if s != null else "MISSING",
			"time": m.text if m != null else "MISSING",
			"button_text": b.text if b != null else "MISSING",
			"button_disabled": b.disabled if b != null else true,
		})
	return out

func _rows_summary(rows: Array) -> Dictionary:
	var active := 0
	var legacy := 0
	var invalid := 0
	var active_id := ""
	var legacy_id := ""
	var active_dist := 0.0
	for r in rows:
		if bool(r.get("invalid", false)):
			invalid += 1
		elif bool(r.get("legacy", false)):
			legacy += 1
			legacy_id = str(r.get("id", ""))
		elif bool(r.get("replayable", false)):
			active += 1
			active_id = str(r.get("id", ""))
			active_dist = float(r.get("distance", 0.0))
	return {"rows": rows.size(), "active": active, "legacy": legacy, "invalid": invalid,
		"active_id": active_id, "legacy_id": legacy_id, "active_distance": active_dist}

func _entries_equal(a: Dictionary, b: Dictionary) -> bool:
	if a.size() != b.size():
		return false
	for k in b.keys():
		if not a.has(k) or typeof(a[k]) != typeof(b[k]) or str(a[k]) != str(b[k]):
			return false
	return true

func _check_common_snapshot(tag: String, st: Dictionary, snap: Dictionary, draft_text: String) -> void:
	var draft: Dictionary = st.get("draft", {}) if typeof(st.get("draft", null)) == TYPE_DICTIONARY else {}
	_check(str(st.get("screen", "")) == "home", tag + " ui screen home")
	_check(not bool(snap.get("read_only", true)) and str(snap.get("error", "")) == "", tag + " ui clean boot readable/writable")
	_check(bool(draft.get("exists", false)) and bool(draft.get("comparable", false)), tag + " ui draft exists comparable")
	_check(str(draft.get("planeId", "")) == "dart" and str(draft.get("paperId", "")) == "a4" and
		int(round(float(draft.get("gsm", 0.0)))) == 80 and str(draft.get("grade", "")) == "copy",
		tag + " ui draft selection dart/a4/80/copy")
	_check(int(round(float(draft.get("step", -1)))) == 3, tag + " ui draft step=3")
	_check(draft_text.contains("第 3 /") and draft_text.contains("A4") and draft_text.contains("80 gsm") and
		draft_text.contains("经典尖头机"), tag + " ui DraftLabel: " + draft_text)
	var banner := _panel("DraftBanner")
	_check(banner != null and banner.visible, tag + " ui draft banner visible")
	var resume := _btn("ResumeDraftButton")
	_check(resume != null and resume.visible and not resume.disabled, tag + " ui resume draft button available")

func _check_offer(tag: String, st: Dictionary, snap: Dictionary, daily_text: String) -> void:
	var offer: Dictionary = {}
	if typeof(st.get("dailyOffer", null)) == TYPE_DICTIONARY:
		offer = st.get("dailyOffer", {})
	_check(not offer.is_empty(), tag + " ui dailyOffer present")
	_check(str(offer.get("date", "")) == "2026-12-26" and bool(offer.get("bestPresent", false)) and
		str(offer.get("bestRaw", "")) == "12.3456", tag + " ui daily best date/raw")
	_near(float(offer.get("bestValue", 0.0)), 12.3456, 1e-9, tag + " ui daily best value")
	_check(not bool(offer.get("bestCorrupt", false)), tag + " ui daily best not corrupt")
	var dbest := str(offer.get("bestDisplay", ""))
	_check(daily_text.contains("2026-12-26") and daily_text.contains("最佳") and daily_text.contains(dbest) and
		not daily_text.contains("暂无纪录"), tag + " ui DailyEntryLabel: " + daily_text)
	var snap_offer: Dictionary = snap.get("daily_offer", {}) if typeof(snap.get("daily_offer", null)) == TYPE_DICTIONARY else {}
	_check(str(snap_offer.get("bestRaw", "")) == "12.3456" and str(snap.get("daily_entry_text", "")) == daily_text,
		tag + " ui debug snapshot daily mirror")

func _suite_clean(tag: String, fx: Dictionary) -> void:
	var dir: String = _root.path_join(str(fx.get("dir", "")))
	var files: Dictionary = fx.get("files", {})
	var main0 := _sha_file(dir.path_join(SAVE_NAME))
	var bak0 := _sha_file(dir.path_join(BACKUP_NAME))
	_check(main0 == str(files.get(SAVE_NAME, "")), tag + " clean main sha matches manifest")
	_check(bak0 == str(files.get(BACKUP_NAME, "")), tag + " clean backup sha matches manifest")
	var orig_doc := _json(_read_text(dir.path_join(SAVE_NAME)))
	var orig_entries: Dictionary = orig_doc.get("entries", {}) if typeof(orig_doc.get("entries", null)) == TYPE_DICTIONARY else {}
	var before := _dir_files_sha(dir)
	await _open_main(dir)
	var clock_ok: bool = await _clock_and_refresh()
	_check(clock_ok, tag + " ui clock hook ok")
	await _frames(1)
	var snap: Dictionary = main.get_debug_snapshot()
	var st: Dictionary = main.get_state()
	var storage := _json(str(main.bridge.session_storage()))
	var entries: Dictionary = storage.get("entries", {}) if typeof(storage.get("entries", null)) == TYPE_DICTIONARY else {}
	var dl := _label("DraftLabel")
	var de := _label("DailyEntryLabel")
	var draft_text := dl.text if dl != null else "MISSING"
	var daily_text := de.text if de != null else "MISSING"
	_check_common_snapshot(tag, st, snap, draft_text)
	_check_offer(tag, st, snap, daily_text)
	_check(_entries_equal(entries, orig_entries), tag + " ui session storage snapshot equals fixture entries (unknown/legacy keys preserved)")
	# History screen and rows.
	await _press("HistoryButton")
	await _frames(2)
	_check(str(main.get_state().get("screen", "")) == "history", tag + " ui history screen opened")
	var rows := _history_rows()
	var rs := _rows_summary(rows)
	_check(int(rs["rows"]) == 3 and int(rs["active"]) == 1 and int(rs["legacy"]) == 1 and int(rs["invalid"]) == 1,
		tag + " ui history rows active/legacy/invalid = 1/1/1")
	_check(str(rs["active_id"]) == str(fx.get("recordId", "")), tag + " ui active history id")
	_check(str(rs["legacy_id"]) == str(fx.get("legacyId", "")), tag + " ui legacy history id")
	for r in rows:
		if bool(r.get("replayable", false)) and not bool(r.get("legacy", false)) and not bool(r.get("invalid", false)):
			_check(str(r["button_text"]) == "重播" and not bool(r["button_disabled"]), tag + " ui replayable row button active")
			_check(str(r["title"]).contains("经典尖头机") and str(r["title"]).contains("A4 80 gsm"), tag + " ui replayable row title: " + str(r["title"]))
			_check(str(r["stats"]).contains("距离"), tag + " ui replayable row stats: " + str(r["stats"]))
		elif bool(r.get("legacy", false)):
			_check(str(r["button_text"]) == "只读" and bool(r["button_disabled"]), tag + " ui legacy row read-only")
			_check(str(r["title"]).begins_with("旧版只读") and str(r["stats"]).contains("仅摘要只读"), tag + " ui legacy row labels")
		else:
			_check(str(r["button_text"]) == "只读" and bool(r["button_disabled"]), tag + " ui invalid row read-only")
			_check(str(r["title"]).begins_with("隔离记录") and str(r["stats"]).contains("原因"), tag + " ui invalid row labels")
	# Replay through the real replayable row button.
	var active_index := -1
	for r in rows:
		if bool(r.get("replayable", false)) and not bool(r.get("legacy", false)) and not bool(r.get("invalid", false)):
			active_index = int(r["index"])
	_check(active_index >= 0, tag + " ui has replayable row index")
	if active_index >= 0:
		var pressed_ok: bool = await _press("HistoryReplay_%d" % active_index)
		_check(pressed_ok, tag + " ui replay button pressed")
		await _frames(3)
		var fst: Dictionary = main.get_state()
		var fsnap: Dictionary = main.get_debug_snapshot()
		var lf: Dictionary = fst.get("lastFlight", {}) if typeof(fst.get("lastFlight", null)) == TYPE_DICTIONARY else {}
		_check(str(fst.get("screen", "")) == "flight" and str(lf.get("id", "")) == str(fx.get("recordId", "")),
			tag + " ui replay enters flight with active record id (screen=%s lf=%s err=%s status=%s)" % [str(fst.get("screen", "")), str(lf.get("id", "")), str(fsnap.get("error", "")), str(fsnap.get("status", ""))])
		_near(float(lf.get("distance", 0.0)), float(rs["active_distance"]), 1e-9, tag + " ui replay distance matches history")
		_check(int((fst.get("history", []) as Array).size()) == 3, tag + " ui replay keeps history count=3")
		_check(bool(fsnap.get("play_active", false)), tag + " ui replay has playback samples")
	await _close_main()
	# Read-only boot: only the OS lock file may be added; main/backup bytes stay identical.
	var after := _dir_files_sha(dir)
	_check(str(after.get(SAVE_NAME, "")) == main0, tag + " ui read-only boot left main bytes identical")
	_check(str(after.get(BACKUP_NAME, "")) == bak0, tag + " ui read-only boot left backup bytes identical")
	# Reopen and resume the draft through the real button; verify step/subOp/adjustments.
	await _open_main(dir)
	await _clock_and_refresh()
	await _press("ResumeDraftButton")
	await _frames(2)
	var fstate: Dictionary = main.get_state()
	_check(str(fstate.get("screen", "")) == "fold" and int(fstate.get("step", -1)) == 3,
		tag + " ui resume draft enters fold at step 3")
	var adj: Dictionary = fstate.get("adjustments", {}) if typeof(fstate.get("adjustments", null)) == TYPE_DICTIONARY else {}
	_check(adj.has("2:0"), tag + " ui resumed draft exposes adjustment 2:0")
	if adj.has("2:0"):
		var a: Dictionary = adj["2:0"]
		_near(float(a.get("ax", 0.0)), 0.008, 1e-9, tag + " ui adjustment 2:0 ax")
		_near(float(a.get("ay", 0.0)), 0.0, 1e-12, tag + " ui adjustment 2:0 ay")
		_near(float(a.get("bx", 0.0)), 0.008, 1e-9, tag + " ui adjustment 2:0 bx")
		_near(float(a.get("by", 0.0)), 0.0, 1e-12, tag + " ui adjustment 2:0 by")
	_check(str(main.get_debug_snapshot().get("error", "")) == "", tag + " ui resume draft has no error")
	await _close_main()
	var after2 := _dir_files_sha(dir)
	_check(str(after2.get(SAVE_NAME, "")) == main0, tag + " ui resume draft did not write main")
	_check(str(after2.get(BACKUP_NAME, "")) == bak0, tag + " ui resume draft did not write backup")
	report["versions"].append({
		"tag": tag, "dir": str(fx.get("dir", "")),
		"files_before": before, "files_after": after2,
		"store_session_canonical": {
			"screen": str(st.get("screen", "")), "draft": st.get("draft", {}),
			"history_rows": rs, "history_raw_rows": rows,
			"daily_offer": st.get("dailyOffer", {}), "daily_entry_text": daily_text,
			"draft_label": draft_text,
			"history_archived": st.get("historyArchived", []),
			"read_only": bool(snap.get("read_only", true)),
			"entries_sha_keys": entries.keys().size(),
			"entries_equal_fixture": _entries_equal(entries, orig_entries),
			"resume": {"screen": str(fstate.get("screen", "")), "step": int(fstate.get("step", -1)),
				"subOp": int(fstate.get("subOp", -1)), "adjustments": adj},
		},
	})

func _suite_writeback(tag: String, fx: Dictionary) -> void:
	var src: String = _root.path_join(str(fx.get("dir", "")))
	var dir: String = _root.path_join("work").path_join("ui-" + tag + "-writeback")
	_copy_fixture(src, dir)
	var orig_main_doc := _json(_read_text(dir.path_join(SAVE_NAME)))
	var orig_entries: Dictionary = orig_main_doc.get("entries", {})
	var orig_main := _sha_file(dir.path_join(SAVE_NAME))
	var orig_bak := _sha_file(dir.path_join(BACKUP_NAME))
	_check(orig_main == str(fx.get("files", {}).get(SAVE_NAME, "")), tag + " wb copy main sha matches manifest")
	_check(orig_bak == str(fx.get("files", {}).get(BACKUP_NAME, "")), tag + " wb copy backup sha matches manifest")
	await _open_main(dir)
	await _clock_and_refresh()
	var saves0 := int(main.get_debug_snapshot().get("save_count", 0))
	await _press("ResumeDraftButton")
	await _frames(2)
	_check(str(main.get_state().get("screen", "")) == "fold" and int(main.get_state().get("step", -1)) == 3,
		tag + " wb resume draft at step 3")
	await _press("FoldNextButton")
	await _frames(2)
	var snap1: Dictionary = main.get_debug_snapshot()
	var st1: Dictionary = main.get_state()
	_check(str(snap1.get("error", "")) == "" and int(snap1.get("save_count", 0)) > saves0,
		tag + " wb first fold_next saved through UI: " + str(snap1.get("error", "")))
	_check(not bool(snap1.get("read_only", true)) and not bool(snap1.get("persist_frozen", true)),
		tag + " wb first save writable/unfrozen")
	var main1 := _sha_file(dir.path_join(SAVE_NAME))
	var bak1 := _sha_file(dir.path_join(BACKUP_NAME))
	_check(main1 != orig_main, tag + " wb first save changed main")
	_check(bak1 == orig_main, tag + " wb first save rotated original main into backup")
	var disk1_doc := _json(_read_text(dir.path_join(SAVE_NAME)))
	var disk1: Dictionary = disk1_doc.get("entries", {})
	_check(int(round(float(disk1_doc.get("schema", 0)))) == 1, tag + " wb disk schema 1")
	_check(str(disk1.get(HISTORY_KEY, "")) == str(orig_entries.get(HISTORY_KEY, "")), tag + " wb history raw preserved")
	_check(str(disk1.get(DAILY_KEY, "")) == "12.3456" and str(disk1.get("foldfly-daily-best-2026-12-20", "")) == "18.7500",
		tag + " wb daily PB keys preserved")
	var unknown_ok := true
	for k in ["future-unknown-key", "x-custom-blob", "foldfly-career-v1", "foldfly-design-v1",
			"foldfly-flight-history-v1", "foldfly-flight-history-v1-f5-a6", DRAFT_KEY + "-f4-a5"]:
		if str(disk1.get(k, "")) != str(orig_entries.get(k, "")):
			unknown_ok = false
			_check(false, tag + " wb key changed: " + k)
	_check(unknown_ok, tag + " wb all legacy/unknown keys preserved byte-for-byte")
	var draft1 := _json(str(disk1.get(DRAFT_KEY, "{}")))
	_check(int(round(float(draft1.get("engineVersion", 0)))) == 6, tag + " wb new draft engineVersion 6")
	_check(str(draft1.get(DRAFT_KEY, "")) == "", tag + " wb draft raw valid")
	var step_after_1 := int(main.get_state().get("draft", {}).get("step", -1))
	var disk_draft1: Dictionary = _json(str(disk1.get(DRAFT_KEY, "{}")))
	var disk_hist1: Dictionary = _json(str(disk_draft1.get("history", "{}"))) if typeof(disk_draft1.get("history", null)) == TYPE_DICTIONARY else {}
	_check(not disk_draft1.is_empty() and int(round(float(disk_draft1.get("engineVersion", 0)))) == 6,
		tag + " wb first save persisted current-engine draft")
	# Second real fold_next: backup rotates again to the first published main.
	await _press("FoldNextButton")
	await _frames(2)
	var snap2: Dictionary = main.get_debug_snapshot()
	_check(str(snap2.get("error", "")) == "" and int(snap2.get("save_count", 0)) > int(snap1.get("save_count", 0)),
		tag + " wb second fold_next saved")
	var main2 := _sha_file(dir.path_join(SAVE_NAME))
	var bak2 := _sha_file(dir.path_join(BACKUP_NAME))
	_check(main2 != main1, tag + " wb second save changed main")
	_check(bak2 == main1, tag + " wb second save rotated first main into backup")
	var step_after_2 := int(main.get_state().get("draft", {}).get("step", -1))
	_check(step_after_2 > 3, tag + " wb draft advanced after 2 folds: %d" % step_after_2)
	await _close_main()
	# Reopen from disk: business data intact, replay works, no writes during replay.
	await _open_main(dir)
	await _clock_and_refresh()
	var rsnap: Dictionary = main.get_debug_snapshot()
	var rst: Dictionary = main.get_state()
	var rdraft: Dictionary = rst.get("draft", {})
	_check(str(rst.get("screen", "")) == "home" and str(rsnap.get("error", "")) == "", tag + " wb reopen home clean")
	_check(bool(rdraft.get("exists", false)) and bool(rdraft.get("comparable", false)),
		tag + " wb reopened draft exists comparable")
	_check(int(round(float(rdraft.get("step", -1)))) == step_after_2,
		tag + " wb reopened draft step=%d (got %s)" % [step_after_2, str(rdraft.get("step", -1))])
	_check_offer(tag + " wb", rst, rsnap, str(rsnap.get("daily_entry_text", "")))
	var rstorage := _json(str(main.bridge.session_storage()))
	var rentries: Dictionary = rstorage.get("entries", {})
	var r_unknown_ok := true
	for k in ["future-unknown-key", "x-custom-blob", "foldfly-career-v1", "foldfly-design-v1"]:
		if str(rentries.get(k, "")) != str(orig_entries.get(k, "")):
			r_unknown_ok = false
	_check(r_unknown_ok, tag + " wb reopened entries keep unknown/legacy keys")
	await _press("HistoryButton")
	await _frames(2)
	var rrows := _history_rows()
	var rsum := _rows_summary(rrows)
	_check(int(rsum["rows"]) == 3 and int(rsum["active"]) == 1 and int(rsum["legacy"]) == 1 and int(rsum["invalid"]) == 1,
		tag + " wb reopened history 1/1/1")
	var aidx := -1
	for r in rrows:
		if bool(r.get("replayable", false)) and not bool(r.get("legacy", false)) and not bool(r.get("invalid", false)):
			aidx = int(r["index"])
	_check(aidx >= 0 and str(rsum["active_id"]) == str(fx.get("recordId", "")), tag + " wb reopened active record id")
	if aidx >= 0:
		await _press("HistoryReplay_%d" % aidx)
		await _frames(2)
		var fst: Dictionary = main.get_state()
		var fsnap: Dictionary = main.get_debug_snapshot()
		var lf: Dictionary = fst.get("lastFlight", {}) if typeof(fst.get("lastFlight", null)) == TYPE_DICTIONARY else {}
		_check(str(fst.get("screen", "")) == "flight" and str(lf.get("id", "")) == str(fx.get("recordId", "")),
			tag + " wb reopened replay enters flight with record id (screen=%s lf=%s err=%s status=%s)" % [str(fst.get("screen", "")), str(lf.get("id", "")), str(fsnap.get("error", "")), str(fsnap.get("status", ""))])
		_near(float(lf.get("distance", 0.0)), float(rsum["active_distance"]), 1e-9, tag + " wb replay distance")
		_check(int((fst.get("history", []) as Array).size()) == 3, tag + " wb replay keeps history 3")
		_check(bool(fsnap.get("play_active", false)), tag + " wb replay active playback")
	await _close_main()
	_check(_sha_file(dir.path_join(SAVE_NAME)) == main2, tag + " wb reopen+replay left main unchanged")
	_check(_sha_file(dir.path_join(BACKUP_NAME)) == bak2, tag + " wb reopen+replay left backup unchanged")
	report["versions"].append({
		"tag": tag + "-writeback", "dir": str(dir),
		"orig_main_sha256": orig_main, "orig_backup_sha256": orig_bak,
		"main1_sha256": main1, "backup1_sha256": bak1,
		"main2_sha256": main2, "backup2_sha256": bak2,
		"draft_step_after_1": step_after_1, "draft_step_after_2": step_after_2,
		"reopened_draft_step": int(round(float(rdraft.get("step", -1)))),
		"reopened_history": rsum, "unknown_keys_preserved": unknown_ok and r_unknown_ok,
		"history_preserved": true, "daily_preserved": true,
		"save_count": int(snap2.get("save_count", 0)),
		"replay_id": str(fx.get("recordId", "")),
	})

func _suite_pending_accept(dir_src: String, fish: Dictionary) -> void:
	var dir: String = _root.path_join("work").path_join("ui-v0.7.3-pending-accept")
	_copy_fixture(dir_src, dir)
	_check(FileAccess.file_exists(dir.path_join(PENDING_NAME)), "pending-accept marker copied")
	var marker0 := _sha_file(dir.path_join(PENDING_NAME))
	var main0 := _sha_file(dir.path_join(SAVE_NAME))
	var bak0 := _sha_file(dir.path_join(BACKUP_NAME))
	var pub_doc := _json(_read_text(dir.path_join(SAVE_NAME)))
	var pub_entries: Dictionary = pub_doc.get("entries", {})
	await _open_main(dir)
	var snap: Dictionary = main.get_debug_snapshot()
	var st: Dictionary = main.get_state()
	_check(not bool(snap.get("read_only", true)), "pending-accept ui writable lock held")
	var snap_p0: Dictionary = snap.get("persistence", {}) if typeof(snap.get("persistence", null)) == TYPE_DICTIONARY else {}
	_check(bool(snap.get("persist_frozen", false)) and bool(snap_p0.get("needs_recovery", false)),
		"pending-accept ui frozen at open")
	_check(bool(snap.get("frozen_badge_visible", false)) and bool(snap.get("accept_button_visible", false)) and
		bool(snap.get("restore_button_visible", false)) and bool(snap.get("reload_button_visible", false)),
		"pending-accept ui shows frozen badge + three explicit choices")
	var status_open := str(snap.get("status", ""))
	_check(status_open.contains("冻结") and (status_open.contains("接受") or status_open.contains("恢复")),
		"pending-accept ui status explains recovery choices: " + status_open)
	var p0: Dictionary = snap.get("persistence", {}) if typeof(snap.get("persistence", null)) == TYPE_DICTIONARY else {}
	_check(str(p0.get("status", "")) == "frozen" and bool(p0.get("frozen", false)) and bool(p0.get("needs_recovery", false)),
		"pending-accept ui structured frozen persistence")
	# Dirty action while frozen must be refused and leave disk untouched.
	await _press("ResumeDraftButton")
	await _frames(2)
	await _press("FoldNextButton")
	await _frames(2)
	var snap_f: Dictionary = main.get_debug_snapshot()
	_check(str(snap_f.get("error", "")) != "" and bool(snap_f.get("persist_frozen", false)),
		"pending-accept ui dirty fold refused while frozen")
	_check(_sha_file(dir.path_join(SAVE_NAME)) == main0 and _sha_file(dir.path_join(BACKUP_NAME)) == bak0 and
		_sha_file(dir.path_join(PENDING_NAME)) == marker0,
		"pending-accept ui frozen refusal left main/backup/marker unchanged")
	# Return home via HomeButton (non-dirty navigation remains allowed).
	await _press("HomeButton")
	await _frames(2)
	# First click only arms; no files change.
	var a0 := _btn("AcceptCurrentStoreButton")
	_check(a0 != null and a0.visible and not a0.disabled, "pending-accept ui accept button enabled")
	await _press("AcceptCurrentStoreButton")
	var armed_snap: Dictionary = main.get_debug_snapshot()
	_check(str(armed_snap.get("store_choice_armed", "")) == "accept" and a0.text.contains("再次点击确认"),
		"pending-accept ui first accept click arms explicit confirmation")
	_check(_sha_file(dir.path_join(SAVE_NAME)) == main0 and _sha_file(dir.path_join(PENDING_NAME)) == marker0,
		"pending-accept ui first click changed no files")
	await _press("AcceptCurrentStoreButton")
	await _frames(2)
	var snap_a: Dictionary = main.get_debug_snapshot()
	var st_a: Dictionary = main.get_state()
	var pa: Dictionary = snap_a.get("persistence", {}) if typeof(snap_a.get("persistence", null)) == TYPE_DICTIONARY else {}
	_check(str(pa.get("status", "")) == "recovered" and bool(pa.get("ok", false)) and bool(pa.get("confirmed", false)),
		"pending-accept ui second click recovered accepted main: " + str(pa))
	_check(not bool(snap_a.get("persist_frozen", true)) and not bool(snap_a.get("frozen_badge_visible", true)) and
		not bool(snap_a.get("accept_button_visible", true)) and str(snap_a.get("error", "")) == "",
		"pending-accept ui frozen cleared and controls hidden")
	_check(not FileAccess.file_exists(dir.path_join(PENDING_NAME)), "pending-accept ui accept cleared durable marker")
	_check(str(st_a.get("screen", "")) == "home", "pending-accept ui accept reloads to home")
	_check(_sha_file(dir.path_join(SAVE_NAME)) == main0, "pending-accept ui accept kept accepted main bytes")
	var acc_entries: Dictionary = _json(_read_text(dir.path_join(SAVE_NAME))).get("entries", {})
	_check(str(acc_entries.get("m104-pending-write", "")) == str(pub_entries.get("m104-pending-write", "")) and
		str(acc_entries.get("future-unknown-key", "")) == str(pub_entries.get("future-unknown-key", "")),
		"pending-accept ui accepted main keeps pending write + unknown key")
	_check(str(acc_entries.get(DAILY_KEY, "")) == "12.3456" and str(acc_entries.get(HISTORY_KEY, "")) != "",
		"pending-accept ui accepted main keeps daily/history")
	# After accept, real writes resume and rotate backup (backup was the pre-pending generation).
	await _press("ResumeDraftButton")
	await _frames(2)
	await _press("FoldNextButton")
	await _frames(2)
	var snap_w: Dictionary = main.get_debug_snapshot()
	_check(str(snap_w.get("error", "")) == "" and not bool(snap_w.get("persist_frozen", true)),
		"pending-accept ui writes resume after accept")
	var main_w := _sha_file(dir.path_join(SAVE_NAME))
	var bak_w := _sha_file(dir.path_join(BACKUP_NAME))
	_check(main_w != main0, "pending-accept ui post-accept write changed main")
	_check(bak_w == main0, "pending-accept ui post-accept write rotated accepted main into backup")
	await _close_main()
	_check(not FileAccess.file_exists(dir.path_join(PENDING_NAME)), "pending-accept ui marker stays gone after close")
	report["pending"]["accept"] = {
		"dir": str(dir), "status_at_open": status_open, "persistence_at_open": p0,
		"main_before": main0, "backup_before": bak0, "marker_before": marker0,
		"frozen_refusal": {"error": str(snap_f.get("error", "")), "persistence": snap_f.get("persistence", {})},
		"accept_persistence": pa, "accept_main_same": main_w != main0,
		"main_after_accept": main0, "backup_after_accept": bak0,
		"post_accept_main": main_w, "post_accept_backup": bak_w,
		"marker_after_accept": _sha_file(dir.path_join(PENDING_NAME)),
		"accepted_pending_key": str(acc_entries.get("m104-pending-write", "")),
		"files_after": _dir_files_sha(dir),
	}

func _suite_pending_restore(dir_src: String) -> void:
	var dir: String = _root.path_join("work").path_join("ui-v0.7.3-pending-restore")
	_copy_fixture(dir_src, dir)
	var marker0 := _sha_file(dir.path_join(PENDING_NAME))
	var main0 := _sha_file(dir.path_join(SAVE_NAME))
	var bak0 := _sha_file(dir.path_join(BACKUP_NAME))
	var bak_doc := _json(_read_text(dir.path_join(BACKUP_NAME)))
	var bak_entries: Dictionary = bak_doc.get("entries", {})
	await _open_main(dir)
	var snap: Dictionary = main.get_debug_snapshot()
	_check(bool(snap.get("persist_frozen", false)) and bool(snap.get("restore_button_visible", false)),
		"pending-restore ui frozen at open with restore choice")
	var b0 := _btn("RestoreBackupStoreButton")
	_check(b0 != null and b0.visible and not b0.disabled, "pending-restore ui restore button enabled")
	await _press("RestoreBackupStoreButton")
	var snap_armed: Dictionary = main.get_debug_snapshot()
	_check(str(snap_armed.get("store_choice_armed", "")) == "restore" and b0.text.contains("再次点击确认"),
		"pending-restore ui first restore click arms explicit confirmation")
	_check(_sha_file(dir.path_join(SAVE_NAME)) == main0 and _sha_file(dir.path_join(BACKUP_NAME)) == bak0 and
		_sha_file(dir.path_join(PENDING_NAME)) == marker0,
		"pending-restore ui first click changed no files")
	await _press("RestoreBackupStoreButton")
	await _frames(2)
	var snap_r: Dictionary = main.get_debug_snapshot()
	var st_r: Dictionary = main.get_state()
	var pr: Dictionary = snap_r.get("persistence", {}) if typeof(snap_r.get("persistence", null)) == TYPE_DICTIONARY else {}
	_check(str(pr.get("status", "")) == "recovered" and bool(pr.get("ok", false)) and bool(pr.get("confirmed", false)),
		"pending-restore ui second click recovered restored backup: " + str(pr))
	_check(not bool(snap_r.get("persist_frozen", true)) and not bool(snap_r.get("frozen_badge_visible", true)) and
		str(snap_r.get("error", "")) == "", "pending-restore ui frozen cleared after restore")
	_check(not FileAccess.file_exists(dir.path_join(PENDING_NAME)), "pending-restore ui restore cleared durable marker")
	_check(str(st_r.get("screen", "")) == "home" and bool(st_r.get("draft", {}).get("exists", false)),
		"pending-restore ui restore reloads home with draft")
	_check(int(round(float(st_r.get("draft", {}).get("step", -1)))) == 3, "pending-restore ui restored draft step 3")
	var rest_entries: Dictionary = _json(_read_text(dir.path_join(SAVE_NAME))).get("entries", {})
	_check(str(rest_entries.get("m104-pending-write", "")) == "",
		"pending-restore ui restored backup dropped pending write")
	_check(str(rest_entries.get("future-unknown-key", "")) == str(bak_entries.get("future-unknown-key", "")) and
		str(rest_entries.get("foldfly-career-v1", "")) == str(bak_entries.get("foldfly-career-v1", "")),
		"pending-restore ui restored backup keeps unknown/legacy keys")
	_check(str(rest_entries.get(HISTORY_KEY, "")) == str(bak_entries.get(HISTORY_KEY, "")),
		"pending-restore ui restored backup keeps history")
	_check(str(rest_entries.get(DAILY_KEY, "")) == str(bak_entries.get(DAILY_KEY, "")),
		"pending-restore ui restored backup keeps daily PB")
	# Restored main now equals the verified backup; post-restore write works and rotates.
	await _press("ResumeDraftButton")
	await _frames(2)
	await _press("FoldNextButton")
	await _frames(2)
	var snap_w: Dictionary = main.get_debug_snapshot()
	_check(str(snap_w.get("error", "")) == "" and not bool(snap_w.get("persist_frozen", true)),
		"pending-restore ui writes resume after restore")
	var main_w := _sha_file(dir.path_join(SAVE_NAME))
	var bak_w := _sha_file(dir.path_join(BACKUP_NAME))
	_check(main_w != bak0 and bak_w == bak0, "pending-restore ui post-restore write rotates restored main")
	await _close_main()
	report["pending"]["restore"] = {
		"dir": str(dir), "main_before": main0, "backup_before": bak0, "marker_before": marker0,
		"restore_persistence": pr, "main_after_restore": _sha_file(dir.path_join(SAVE_NAME)),
		"backup_after_restore": bak0, "marker_after_restore": _sha_file(dir.path_join(PENDING_NAME)),
		"restored_lacks_pending_key": str(rest_entries.get("m104-pending-write", "")) == "",
		"post_restore_main": main_w, "post_restore_backup": bak_w,
		"files_after": _dir_files_sha(dir),
	}

func _suite_future(dir_src: String) -> void:
	var dir: String = _root.path_join("work").path_join("ui-v0.7.3-future-schema2")
	_copy_fixture(dir_src, dir)
	var main0 := _sha_file(dir.path_join(SAVE_NAME))
	var bak0 := _sha_file(dir.path_join(BACKUP_NAME))
	var files0 := _dir_files_sha(dir)
	await _open_main(dir)
	var snap: Dictionary = main.get_debug_snapshot()
	var st: Dictionary = main.get_state()
	var status := str(snap.get("status", ""))
	_check(bool(snap.get("read_only", true)), "future ui read_only latched at open")
	_check(str(snap.get("error", "")) == "", "future ui no fatal error at open")
	_check(str(st.get("screen", "")) == "home", "future ui opens empty home read-only")
	var draft: Dictionary = st.get("draft", {})
	_check(not bool(draft.get("exists", false)), "future ui does not expose draft from newer save")
	var hist: Array = st.get("history", []) if typeof(st.get("history", null)) == TYPE_ARRAY else []
	_check(hist.is_empty(), "future ui does not expose history from newer save")
	_check(status.contains("schema 2") and status.contains("只读") and status.contains("降级"),
		"future ui status explains newer schema + downgrade block: " + status)
	var lock_warning := str(snap.get("lock_warning", ""))
	_check(lock_warning.contains("schema 2") and lock_warning.contains("只读"), "future ui lock_warning carries prompt")
	# Navigation is allowed, but a write action must be refused without touching the newer save.
	await _press("PlaneButton_dart")
	_check(str(main.get_state().get("screen", "")) == "paper", "future ui non-dirty navigation allowed")
	await _press("BeginFoldButton")
	await _frames(2)
	var snap_w: Dictionary = main.get_debug_snapshot()
	var err := str(snap_w.get("error", ""))
	_check(err != "" and (err.contains("降级") or err.contains("schema 2") or err.contains("只读")),
		"future ui write refused with downgrade/readonly prompt: " + err)
	_check(_sha_file(dir.path_join(SAVE_NAME)) == main0 and _sha_file(dir.path_join(BACKUP_NAME)) == bak0,
		"future ui refused write left newer main/backup byte-identical")
	_check(_dir_files_sha(dir) == files0, "future ui produced no new archives/temp/marker files")
	await _close_main()
	report["future"] = {
		"dir": str(dir), "status": status, "lock_warning": lock_warning,
		"read_only": bool(snap.get("read_only", true)),
		"state_screen": str(st.get("screen", "")), "draft": draft, "history_rows": hist.size(),
		"write_error": err, "write_persistence": snap_w.get("persistence", {}),
		"main_before": main0, "backup_before": bak0,
		"files_before": files0, "files_after": _dir_files_sha(dir),
	}

func _run() -> void:
	var manifest_raw := _read_text(_root.path_join("manifest.json"))
	var manifest := _json(manifest_raw)
	if manifest.is_empty() or typeof(manifest.get("fixtures", null)) != TYPE_ARRAY:
		_check(false, "manifest.json missing or invalid under " + _root)
		_finish()
		return
	var pending_src := ""
	var future_src := ""
	for fx in manifest.get("fixtures", []):
		var tag := str(fx.get("tag", ""))
		print("M10.4 UI version ", tag)
		await _suite_clean(tag, fx)
		await _suite_writeback(tag, fx)
		var variants: Dictionary = fx.get("variants", {})
		if tag == "v0.7.3":
			pending_src = _root.path_join(str(variants.get("pending-marker", "")))
			future_src = _root.path_join(str(variants.get("future-schema2", "")))
	_finish(pending_src, future_src)

func _finish(pending_src: String = "", future_src: String = "") -> void:
	if pending_src != "" and DirAccess.dir_exists_absolute(pending_src):
		print("M10.4 UI pending accept")
		await _suite_pending_accept(pending_src, {})
		print("M10.4 UI pending restore")
		await _suite_pending_restore(pending_src)
	if future_src != "" and DirAccess.dir_exists_absolute(future_src):
		print("M10.4 UI future schema2")
		await _suite_future(future_src)
	report["checks"] = _checks
	report["failures"] = _fails
	var raw := JSON.stringify(report, "  ")
	var outp := OS.get_environment("FOLDFLY_M104_UI_REPORT")
	if outp != "":
		var f := FileAccess.open(outp, FileAccess.WRITE)
		if f != null:
			f.store_string(raw + "\n")
			f.flush()
			f.close()
	print("RESULT m10.4_ui checks=%d failures=%d" % [_checks, _fails.size()])
	for fail in _fails:
		print("RESULT_FAIL ", fail)
	quit(1 if not _fails.is_empty() else 0)
