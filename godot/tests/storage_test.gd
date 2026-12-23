extends SceneTree
## Isolated persistence tests for godot/scripts/save_store.gd.
## Run: FOLDFLY_SAVE_DIR=<tmp> godot --headless --path godot --script res://tests/storage_test.gd

const SaveStore = preload("res://scripts/save_store.gd")

var _fails: Array[String] = []
var _checks := 0

func _check(cond: bool, label: String) -> void:
	_checks += 1
	if not cond:
		_fails.append(label)
		print("FAIL ", label)

func _json(v: String) -> Dictionary:
	var p = JSON.parse_string(v)
	return p if typeof(p) == TYPE_DICTIONARY else {}

func _remove_tree(path: String) -> void:
	if not DirAccess.dir_exists_absolute(path):
		if FileAccess.file_exists(path):
			DirAccess.remove_absolute(path)
		return
	var d := DirAccess.open(path)
	if d != null:
		d.list_dir_begin()
		var n := d.get_next()
		while n != "":
			if n != "." and n != "..":
				var child := path.path_join(n)
				if d.current_is_dir():
					_remove_tree(child)
				else:
					DirAccess.remove_absolute(child)
			n = d.get_next()
		d.list_dir_end()
	DirAccess.remove_absolute(path)

func _write(path: String, text: String) -> void:
	var f := FileAccess.open(path, FileAccess.WRITE)
	f.store_string(text)
	f.flush()
	f.close()

func _read(path: String) -> String:
	var f := FileAccess.open(path, FileAccess.READ)
	if f == null:
		return ""
	var t := f.get_as_text()
	f.close()
	return t

func _initialize() -> void:
	var base_env := OS.get_environment("FOLDFLY_SAVE_DIR")
	var base := base_env if base_env != "" else "/tmp/foldfly-storage-test-%d" % OS.get_process_id()
	_remove_tree(base)
	DirAccess.make_dir_recursive_absolute(base)
	_test_atomic_and_backup(base.path_join("atomic"))
	_test_lock_conflict_and_stale(base.path_join("locks"))
	_test_corruption_and_empty(base.path_join("corrupt"))
	if _fails.is_empty():
		print("RESULT ok checks=%d failures=0 storage_tests" % _checks)
		quit(0)
	else:
		print("RESULT failed checks=%d failures=%d storage_tests" % [_checks, _fails.size()])
		quit(1)

func _test_atomic_and_backup(dir: String) -> void:
	var st := SaveStore.new(dir)
	var empty := st.load_entries()
	_check(empty.get("ok", false) == true and empty.get("empty", false) == true and empty.get("entries", {}).is_empty(), "missing save loads as empty ok")
	_check(st.acquire_lock() == true, "acquire lock")
	_check(DirAccess.dir_exists_absolute(st.lock_dir), "lock dir created")
	var v1 := {"foldfly-workshop-draft-v1": '{"step":1}', "foldfly-flight-history-v1-f6-a7": '{"v":1}'}
	var s1 := st.save_entries(v1)
	_check(s1.get("ok", false) == true, "first save ok: " + str(s1.get("error", "")))
	_check(FileAccess.file_exists(st.save_path), "main save exists")
	_check(not FileAccess.file_exists(st.backup_path), "no backup before second save")
	var doc1 := _json(_read(st.save_path))
	_check(int(doc1.get("schema", 0)) == 1 and doc1.get("entries", {}) == v1 and str(doc1.get("savedAt", "")) != "", "saved JSON schema/entries/savedAt")
	var l1 := st.load_entries()
	_check(l1.get("ok", false) == true and l1.get("entries", {}) == v1 and not l1.get("recovered", false), "load returns saved entries")
	var v2 := {"foldfly-workshop-draft-v1": '{"step":4}', "extra": "x"}
	var s2 := st.save_entries(v2)
	_check(s2.get("ok", false) == true, "second save ok")
	var bak := _json(_read(st.backup_path))
	_check(bak.get("entries", {}) == v1, "backup holds previous valid entries")
	_check(_json(_read(st.save_path)).get("entries", {}) == v2, "main holds latest entries")
	# No temp files left behind.
	var leftovers := 0
	for f in DirAccess.get_files_at(dir):
		if f.contains(".tmp-"):
			leftovers += 1
	_check(leftovers == 0, "no temp files left after atomic saves")
	# Invalid entry types are refused without touching the main file.
	var before := _read(st.save_path)
	var bad := st.save_entries({"k": 123})
	_check(bad.get("ok", false) == false, "non-string value rejected")
	_check(_read(st.save_path) == before, "refused save leaves main untouched")
	st.release_lock()
	_check(not DirAccess.dir_exists_absolute(st.lock_dir), "release removes lock dir")
	# Save without lock is refused.
	var unlocked := SaveStore.new(dir)
	var refused := unlocked.save_entries(v2)
	_check(refused.get("ok", false) == false, "save without lock refused")
	_check(_read(st.save_path) == before, "unlocked save leaves main untouched")

func _test_lock_conflict_and_stale(dir: String) -> void:
	DirAccess.make_dir_recursive_absolute(dir)
	var a := SaveStore.new(dir)
	_check(a.acquire_lock() == true, "lock owner acquires")
	# Simulate another live process owning the lock (PID 1 is always alive on macOS).
	a.release_lock()
	DirAccess.make_dir_recursive_absolute(a.lock_dir)
	_write(a.lock_dir.path_join("owner.json"), JSON.stringify({"pid": 1, "startedAt": "2026-12-24T00:00:00"}))
	var b := SaveStore.new(dir)
	_check(b.acquire_lock() == false, "live foreign lock blocks acquire")
	_check(b.read_only == true and b.lock_error.contains("PID 1"), "conflict reports owner pid: " + b.lock_error)
	DirAccess.make_dir_recursive_absolute(dir)
	var seed := {"k": "seed"}
	var before_text := _read(a.save_path)
	var res := b.save_entries({"k": "blocked"})
	_check(res.get("ok", false) == false and _read(a.save_path) == before_text, "conflicted save refused and file untouched")
	# Stale lock from a dead process is recovered automatically.
	DirAccess.remove_absolute(a.lock_dir.path_join("owner.json"))
	DirAccess.remove_absolute(a.lock_dir)
	DirAccess.make_dir_recursive_absolute(a.lock_dir)
	_write(a.lock_dir.path_join("owner.json"), JSON.stringify({"pid": 99999999, "startedAt": "2026-12-24T00:00:00"}))
	var c := SaveStore.new(dir)
	_check(c.acquire_lock() == true, "stale dead-pid lock recovered")
	_check(c.lock_held == true, "stale recovery holds lock")
	var okc := c.save_entries(seed)
	_check(okc.get("ok", false) == true and _json(_read(c.save_path)).get("entries", {}) == seed, "save works after stale recovery")
	c.release_lock()
	# Missing owner.json lock dir is stale and recovered.
	DirAccess.make_dir_recursive_absolute(a.lock_dir)
	var d := SaveStore.new(dir)
	_check(d.acquire_lock() == true, "lock dir without owner.json treated as stale")
	d.release_lock()
	# Same-pid lock (reentrant owner) is allowed.
	var e := SaveStore.new(dir)
	_check(e.acquire_lock() == true, "same-pid acquire")
	var f := SaveStore.new(dir)
	_check(f.acquire_lock() == true, "same-pid reentrant acquire (single-process app semantics)")
	f.release_lock()
	e.release_lock()

func _test_corruption_and_empty(dir: String) -> void:
	DirAccess.make_dir_recursive_absolute(dir)
	var st := SaveStore.new(dir)
	st.acquire_lock()
	var good := {"foldfly-workshop-draft-v1": '{"good":1}'}
	st.save_entries(good)
	var newer := {"foldfly-workshop-draft-v1": '{"good":2}'}
	st.save_entries(newer)
	st.release_lock()
	# Corrupt main, keep valid backup: load recovers from backup without touching files.
	var main_before := _read(st.save_path)
	_write(st.save_path, "{definitely-not-json")
	var rstore := SaveStore.new(dir)
	var loaded := rstore.load_entries()
	_check(loaded.get("ok", false) == true and loaded.get("recovered", false) == true, "corrupt main recovered from backup")
	_check(loaded.get("entries", {}) == good, "recovered entries equal backup")
	_check(loaded.get("notice", "").contains("备份"), "recovery notice mentions backup")
	_check(_read(st.save_path) == "{definitely-not-json", "corrupt main preserved on load")
	_check(main_before != _read(st.save_path), "test setup sanity")
	# Next save archives the corrupt main and writes new main; backup remains valid.
	rstore.acquire_lock()
	var saved := rstore.save_entries({"foldfly-workshop-draft-v1": '{"good":3}'})
	_check(saved.get("ok", false) == true, "save after corrupt recovery ok")
	var corrupt_files := 0
	for fn in DirAccess.get_files_at(dir):
		if fn.begins_with("foldfly_save.corrupt-"):
			corrupt_files += 1
	_check(corrupt_files == 1, "corrupt main archived once")
	_check(_json(_read(st.backup_path)).get("entries", {}) == good, "good backup not overwritten by corrupt main")
	_check(_json(_read(st.save_path)).get("entries", {}) == {"foldfly-workshop-draft-v1": '{"good":3}'}, "new main written after archive")
	rstore.release_lock()
	# Empty main with valid backup: recovered with warning.
	_write(st.save_path, "")
	var e2 := SaveStore.new(dir).load_entries()
	_check(e2.get("recovered", false) == true and e2.get("entries", {}) == good, "empty main recovered from backup")
	_check(e2.get("notice", "").contains("空文件"), "empty main notice: " + str(e2.get("notice", "")))
	# Empty main without backup: explicit failure, empty entries, file preserved.
	var d2 := dir.path_join("nobak")
	DirAccess.make_dir_recursive_absolute(d2)
	var st2 := SaveStore.new(d2)
	_write(st2.save_path, "")
	var e3 := st2.load_entries()
	_check(e3.get("ok", false) == false and e3.get("entries", {}).is_empty(), "empty main without backup starts empty")
	_check(e3.get("notice", "").contains("空文件") and e3.get("notice_tone", "") == "warn", "empty main warning")
	_check(_read(st2.save_path) == "", "empty main preserved on load")
	# Unknown schema / wrong entries type treated as corrupt.
	var d3 := dir.path_join("schema")
	DirAccess.make_dir_recursive_absolute(d3)
	var st3 := SaveStore.new(d3)
	_write(st3.save_path, JSON.stringify({"schema": 99, "entries": {}}))
	var e4 := st3.load_entries()
	_check(e4.get("ok", false) == false and e4.get("notice", "").contains("损坏"), "unsupported schema rejected as corrupt")
	_write(st3.save_path, JSON.stringify({"schema": 1, "entries": {"k": null}}))
	var e5 := st3.load_entries()
	_check(e5.get("ok", false) == false, "non-string entry value rejected as corrupt")
	# Missing main with backup recovers.
	var d4 := dir.path_join("missingmain")
	DirAccess.make_dir_recursive_absolute(d4)
	var st4 := SaveStore.new(d4)
	_write(st4.backup_path, JSON.stringify({"schema": 1, "entries": {"k": "v"}}))
	var e6 := st4.load_entries()
	_check(e6.get("ok", false) == true and e6.get("recovered", false) == true and e6.get("entries", {}) == {"k": "v"}, "missing main recovered from backup")
	_check(e6.get("notice", "").contains("缺失"), "missing main notice")
