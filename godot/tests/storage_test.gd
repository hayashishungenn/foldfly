extends SceneTree
## Isolated persistence + bridge-contract tests (stage 3 P0).
## Run: FOLDFLY_SAVE_DIR=<tmp> godot --headless --path godot --script res://tests/storage_test.gd
## Covers: Go OS lock (flock), verified atomic commit/backup, corrupt/empty/
## schema recovery, symlink/legacy-lock safety, real independent process lock
## contention + kill release, session transaction rollback on real disk
## failure, SessionNew invalid/oversized input cache invalidation.

const SAVE_NAME := "foldfly_save.json"
const BACKUP_NAME := "foldfly_save.json.bak"
const LOCK_NAME := "foldfly_save.flock"
const LEGACY_LOCK := "foldfly_save.lock"

var _fails: Array[String] = []
var _checks := 0
var _base := ""
var bridge: Object

func _check(cond: bool, label: String) -> void:
	_checks += 1
	if not cond:
		_fails.append(label)
		print("FAIL ", label)

func _json(raw: String) -> Dictionary:
	var p = JSON.parse_string(raw)
	return p if typeof(p) == TYPE_DICTIONARY else {}

func _rm_tree(path: String) -> void:
	if not DirAccess.dir_exists_absolute(path):
		if FileAccess.file_exists(path) or _is_link(path):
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
					_rm_tree(child)
				else:
					DirAccess.remove_absolute(child)
			n = d.get_next()
		d.list_dir_end()
	DirAccess.remove_absolute(path)

func _is_link(path: String) -> bool:
	var o: Array = []
	return OS.execute("/bin/test", ["-L", path], o, true) == 0

func _write(path: String, text: String) -> void:
	var f := FileAccess.open(path, FileAccess.WRITE)
	if f == null:
		_check(false, "cannot write " + path)
		return
	f.store_string(text)
	f.flush()
	f.close()

func _read(path: String) -> String:
	if not FileAccess.file_exists(path):
		return ""
	var f := FileAccess.open(path, FileAccess.READ)
	if f == null:
		return ""
	var t := f.get_as_text()
	f.close()
	return t

func _sha_of(path: String) -> String:
	var ctx := HashingContext.new()
	ctx.start(HashingContext.HASH_SHA256)
	ctx.update(FileAccess.get_file_as_bytes(path))
	return ctx.finish().hex_encode()

func _poll_file(path: String, timeout_ms: int) -> bool:
	var deadline := Time.get_ticks_msec() + timeout_ms
	while Time.get_ticks_msec() < deadline:
		if FileAccess.file_exists(path) and FileAccess.get_file_as_string(path) != "":
			return true
		OS.delay_msec(20)
	return false

func _pid_alive(pid: int) -> bool:
	var out: Array = []
	return OS.execute("/bin/ps", ["-p", str(pid), "-o", "pid="], out, true) == 0

func _initialize() -> void:
	var env := OS.get_environment("FOLDFLY_SAVE_DIR")
	_base = env if env != "" else "/tmp/foldfly-storage-test-%d" % OS.get_process_id()
	_rm_tree(_base)
	DirAccess.make_dir_recursive_absolute(_base)
	bridge = ClassDB.instantiate("FoldFlyBridge")
	_test_store_commit_and_backup(_base.path_join("commit"))
	_test_store_fault_and_corruption(_base.path_join("corrupt"))
	_test_store_symlink_and_legacy(_base.path_join("safety"))
	_test_real_process_locks(_base.path_join("locks"))
	_test_session_transaction(_base.path_join("txn"))
	_test_session_invalid_inputs()
	_test_session_flight_error_recovery(_base.path_join("recover"))
	bridge.free()
	if _fails.is_empty():
		print("RESULT ok checks=%d failures=0 storage_tests" % _checks)
		quit(0)
	else:
		print("RESULT failed checks=%d failures=%d storage_tests" % [_checks, _fails.size()])
		quit(1)

func _test_store_commit_and_backup(dir: String) -> void:
	var o := _json(str(bridge.store_open(dir)))
	_check(o.get("ok", false) == true and o.get("locked", false) == true and o.get("read_only", true) == false, "store_open locks fresh dir")
	_check(o.get("backend", "") == "flock", "OS lock backend flock: " + str(o.get("backend", "")))
	_check(o.get("empty", false) == true and o.get("entries", {}).is_empty(), "empty dir loads empty entries")
	_check(o.get("locked", false) == true and not o.has("lock_error"), "no lock error when held")
	var r1 := _json(str(bridge.store_save('{"a":"1","b":"{x}"}')))
	_check(r1.get("ok", false) and r1.get("published", false) and r1.get("main_changed", false), "first save committed: " + str(r1))
	_check(r1.get("error", "") == "" and r1.get("warning", "") == "", "first save clean")
	_check(r1.get("main_sha256", "") == _sha_of(dir.path_join(SAVE_NAME)), "reported main sha matches file")
	_check(not FileAccess.file_exists(dir.path_join(BACKUP_NAME)), "no backup after first save")
	_check(LockNameLeftovers(dir).is_empty(), "no temp leftovers")
	var doc := _json(_read(dir.path_join(SAVE_NAME)))
	_check(int(doc.get("schema", 0)) == 1 and doc.get("entries", {}).get("a", "") == "1" and str(doc.get("savedAt", "")) != "", "saved doc schema/entries/savedAt")
	var r2 := _json(str(bridge.store_save('{"a":"2","c":"3"}')))
	_check(r2.get("ok", false) and r2.get("published", false), "second save committed")
	_check(r2.get("backup_sha256", "") == r1.get("main_sha256", ""), "backup sha equals previous main")
	_check(_json(_read(dir.path_join(BACKUP_NAME))).get("entries", {}).get("a", "") == "1", "backup keeps previous entries")
	_check(_json(_read(dir.path_join(SAVE_NAME))).get("entries", {}).get("a", "") == "2", "main has latest entries")
	# Invalid/oversized inputs rejected without touching files.
	var before := _sha_of(dir.path_join(SAVE_NAME))
	for raw in ['{"a":1}', '{"a":"x","a":"y"}', '{"a":null}', '[]', '{bad', '{"a":"' + "x".repeat(9 * 1024 * 1024) + '"}']:
		var bad := _json(str(bridge.store_save(raw)))
		_check(not bad.get("ok", true) and bad.get("error", "") != "", "store_save rejects malformed/oversized input: " + raw.substr(0, 20))
	_check(_sha_of(dir.path_join(SAVE_NAME)) == before, "rejected saves leave main unchanged")
	# Close releases lock but keeps lock file; reopen sees committed data.
	var c := _json(str(bridge.store_close()))
	_check(c.get("ok", false) == true, "store_close ok")
	_check(FileAccess.file_exists(dir.path_join(LOCK_NAME)), "lock file kept after close")
	var o2 := _json(str(bridge.store_open(dir)))
	_check(o2.get("ok", false) and o2.get("locked", false), "reopen acquires lock")
	_check(o2.get("entries", {}).get("a", "") == "2" and o2.get("empty", false) == false, "reopen loads latest entries")
	bridge.store_close()

func LockNameLeftovers(dir: String) -> Array:
	var out: Array = []
	for f in DirAccess.get_files_at(dir):
		if f.contains(".tmp-"):
			out.append(f)
	return out

func _test_store_fault_and_corruption(dir: String) -> void:
	DirAccess.make_dir_recursive_absolute(dir)
	var main_p := dir.path_join(SAVE_NAME)
	var bak_p := dir.path_join(BACKUP_NAME)
	_write(main_p, '{"schema":1,"savedAt":"t0","entries":{"v":"1"}}')
	_write(bak_p, '{"schema":1,"savedAt":"t-1","entries":{"v":"0"}}')
	# Corrupt main with valid backup: load recovers from backup without modifying files.
	_write(main_p, "{corrupt")
	var o := _json(str(bridge.store_open(dir)))
	_check(o.get("ok", false) and o.get("recovered", false) and o.get("corrupt_main", false), "corrupt main recovered from backup: " + str(o))
	_check(o.get("entries", {}).get("v", "") == "0" and str(o.get("notice", "")).contains("备份"), "backup entries + notice shown")
	_check(_read(main_p) == "{corrupt", "load preserves corrupt main bytes")
	# Save: corrupt main archived, good backup preserved, new main written.
	var bak_before := _sha_of(bak_p)
	var r := _json(str(bridge.store_save('{"v":"2"}')))
	_check(r.get("ok", false) and r.get("published", false) and str(r.get("archived", "")) != "", "save after corruption commits + archives: " + str(r))
	_check(_read(dir.path_join(str(r.get("archived", "")))) == "{corrupt", "archived corrupt evidence preserved")
	_check(_sha_of(bak_p) == bak_before, "valid backup untouched while archiving corrupt main")
	_check(_json(_read(main_p)).get("entries", {}).get("v", "") == "2", "new main written")
	# Empty main with valid backup: recovered with 空文件 notice; save archives empty evidence.
	bridge.store_close()
	_write(main_p, "")
	var o2 := _json(str(bridge.store_open(dir)))
	_check(o2.get("recovered", false) and str(o2.get("notice", "")).contains("备份"), "empty main recovered from backup")
	bridge.store_close()
	# Empty main without backup: explicit not-ok + warning, raw preserved; next save archives it.
	var d2 := dir.path_join("nobak")
	DirAccess.make_dir_recursive_absolute(d2)
	_write(d2.path_join(SAVE_NAME), "")
	var o3 := _json(str(bridge.store_open(d2)))
	_check(o3.get("ok", true) == false and o3.get("corrupt_main", false) and str(o3.get("notice", "")).contains("空文件") and o3.get("notice_tone", "") == "warn", "empty main without backup reported: " + str(o3))
	_check(_read(d2.path_join(SAVE_NAME)) == "", "empty main preserved on load")
	var r3 := _json(str(bridge.store_save('{"v":"9"}')))
	_check(r3.get("ok", false) and r3.get("archived", "") != "", "save after empty-main archives evidence")
	bridge.store_close()
	# Duplicate keys / wrong entry types are rejected by strict save parsing (quarantine as corrupt).
	for bad in ['{"schema":1,"entries":{"a":"1","a":"2"}}', '{"schema":1,"entries":{"a":1}}', '{"schema":2,"entries":{}}', '{"schema":1,"entries":{}} trailing']:
		var d := dir.path_join("bad-" + str(_checks))
		DirAccess.make_dir_recursive_absolute(d)
		_write(d.path_join(SAVE_NAME), bad)
		var ob := _json(str(bridge.store_open(d)))
		_check(ob.get("ok", true) == false and ob.get("corrupt_main", false), "corrupt schema/duplicate rejected: " + bad.substr(0, 32))
		bridge.store_close()
	# Permission denied on real filesystem: save fails truthfully, main untouched.
	var d4 := dir.path_join("perm")
	DirAccess.make_dir_recursive_absolute(d4)
	var op := _json(str(bridge.store_open(d4)))
	_check(op.get("locked", false), "perm dir locked")
	var rr := _json(str(bridge.store_save('{"v":"1"}')))
	_check(rr.get("ok", false), "perm baseline save")
	var sha_before := _sha_of(d4.path_join(SAVE_NAME))
	OS.execute("/bin/chmod", ["500", d4], [], true)
	var rf := _json(str(bridge.store_save('{"v":"2"}')))
	OS.execute("/bin/chmod", ["700", d4], [], true)
	_check(rf.get("ok", true) == false and rf.get("published", true) == false, "permission-denied save failed: " + str(rf))
	_check(rf.get("error", "") != "" and _sha_of(d4.path_join(SAVE_NAME)) == sha_before, "permission failure kept main and reported error")
	var retry := _json(str(bridge.store_save('{"v":"2"}')))
	_check(retry.get("ok", false) and _json(_read(d4.path_join(SAVE_NAME))).get("entries", {}).get("v", "") == "2", "retry after permission restored succeeds")
	bridge.store_close()

func _test_store_symlink_and_legacy(dir: String) -> void:
	DirAccess.make_dir_recursive_absolute(dir)
	# 1) Symlink lock path refused conservatively; target untouched.
	var d1 := dir.path_join("symlock")
	DirAccess.make_dir_recursive_absolute(d1)
	var target := dir.path_join("flock-target")
	_write(target, "keep")
	OS.execute("/bin/ln", ["-s", target, d1.path_join(LOCK_NAME)], [], true)
	var o := _json(str(bridge.store_open(d1)))
	_check(o.get("locked", true) == false and o.get("read_only", false) == true and str(o.get("lock_error", "")) != "", "symlink lock refused read-only: " + str(o))
	_check(_read(target) == "keep" and _is_link(d1.path_join(LOCK_NAME)), "symlink lock target and link preserved")
	bridge.store_close()
	# 2) Legacy directory lock (even with dead pid) refused conservatively, never removed; entries still viewable.
	for spec in [["legacy_dir", "dir_dead"], ["legacy_dir_unknown", "dir_unknown"], ["legacy_file", "file"]]:
		var ld := dir.path_join(str(spec[1]))
		DirAccess.make_dir_recursive_absolute(ld)
		_write(ld.path_join(SAVE_NAME), '{"schema":1,"savedAt":"t","entries":{"k":"v"}}')
		var lp := ld.path_join(LEGACY_LOCK)
		if str(spec[0]) == "legacy_dir":
			DirAccess.make_dir_recursive_absolute(lp)
			_write(lp.path_join("owner.json"), '{"pid":99999999}')
		elif str(spec[0]) == "legacy_dir_unknown":
			DirAccess.make_dir_recursive_absolute(lp)
			_write(lp.path_join("note.txt"), "do-not-touch")
		else:
			_write(lp, "unknown-legacy")
		var ol := _json(str(bridge.store_open(ld)))
		_check(ol.get("locked", true) == false and ol.get("read_only", false) == true and ol.get("legacy_lock", false) == true, "legacy lock read-only (%s)" % spec[1])
		_check(str(ol.get("lock_error", "")).contains("旧版"), "legacy lock message")
		_check(ol.get("entries", {}).get("k", "") == "v", "legacy-locked entries still viewable read-only")
		var sr := _json(str(bridge.store_save('{"k":"changed"}')))
		_check(sr.get("ok", true) == false and sr.get("published", true) == false, "legacy-locked save refused")
		_check(_json(_read(ld.path_join(SAVE_NAME))).get("entries", {}).get("k", "") == "v", "legacy-locked main unchanged")
		_check(FileAccess.file_exists(lp) or DirAccess.dir_exists_absolute(lp), "legacy lock path not removed")
		if str(spec[0]) == "legacy_dir_unknown":
			_check(_read(lp.path_join("note.txt")) == "do-not-touch", "unknown legacy lock contents untouched")
		_check(not FileAccess.file_exists(ld.path_join(LOCK_NAME)), "no OS lock file created over legacy lock")
		bridge.store_close()
	# 3) Symlink main file: unsafe path refused; target untouched.
	var d3 := dir.path_join("symmain")
	DirAccess.make_dir_recursive_absolute(d3)
	var mtarget := dir.path_join("secret.json")
	_write(mtarget, '{"schema":1,"savedAt":"t","entries":{"k":"secret"}}')
	OS.execute("/bin/ln", ["-s", mtarget, d3.path_join(SAVE_NAME)], [], true)
	var om := _json(str(bridge.store_open(d3)))
	_check(om.get("ok", true) == false and om.get("unsafe_path", false) == true, "symlink main reported unsafe: " + str(om))
	var sm := _json(str(bridge.store_save('{"k":"new"}')))
	_check(sm.get("ok", true) == false and str(sm.get("error", "")).contains("符号链接"), "save over symlink main refused")
	_check(_read(mtarget).contains("secret") and _is_link(d3.path_join(SAVE_NAME)), "symlink main target/link intact")
	bridge.store_close()

func _test_real_process_locks(dir: String) -> void:
	DirAccess.make_dir_recursive_absolute(dir)
	var ctl := dir.path_join("ctl")
	DirAccess.make_dir_recursive_absolute(ctl)
	# Seed one save through the bridge.
	var seed_open := _json(str(bridge.store_open(dir.path_join("store"))))
	_check(seed_open.get("locked", false), "seed store locked")
	var seed_res := _json(str(bridge.store_save('{"seed":"1"}')))
	_check(seed_res.get("ok", false), "seed save ok")
	bridge.store_close()
	var sdir := dir.path_join("store")
	var script_path := ProjectSettings.globalize_path("res://tests/lock_holder.gd")
	var project_path := ProjectSettings.globalize_path("res://")
	var ready := ctl.path_join("ready")
	var stop := ctl.path_join("stop")
	var pid := OS.create_process(OS.get_executable_path(), ["--headless", "--path", project_path, "--script", script_path, "--", sdir, ready, stop])
	_check(pid > 0, "spawned lock holder process")
	_check(_poll_file(ready, 8000), "holder process ready")
	var ready_info := _json(_read(ready))
	_check(ready_info.get("locked", false) == true and ready_info.get("backend", "") == "flock", "holder acquired OS lock: " + str(ready_info))
	var lock_path := sdir.path_join(LOCK_NAME)
	var lock_ino := FileAccess.get_modified_time(lock_path)
	_check(FileAccess.file_exists(lock_path), "lock file exists while held")
	# Main app (this process) tries to open while holder owns the OS lock → read-only, no writes.
	var opened := _json(str(bridge.store_open(sdir)))
	_check(opened.get("locked", true) == false and opened.get("read_only", false) == true, "second process read-only under active OS lock: " + str(opened))
	_check(str(opened.get("lock_error", "")).contains("OS 文件锁") or str(opened.get("lock_error", "")).contains("另一个"), "lock error explains active OS lock")
	_check(opened.get("entries", {}).get("seed", "") == "1", "read-only process can still view entries")
	var refused := _json(str(bridge.store_save('{"writer":"test"}')))
	_check(refused.get("ok", true) == false and refused.get("published", true) == false, "read-only process save refused")
	_check(_json(_read(sdir.path_join(SAVE_NAME))).get("entries", {}).get("seed", "") == "1", "holder main not modified by contender")
	_check(FileAccess.file_exists(lock_path), "active lock file not unlinked by contender")
	# Kill the holder process with SIGKILL (simulated crash): OS releases flock.
	OS.kill(int(ready_info.get("pid", pid)))
	var waited := 0
	while waited < 5000 and _pid_alive(int(ready_info.get("pid", pid))):
		OS.delay_msec(20)
		waited += 20
	_check(not _pid_alive(int(ready_info.get("pid", pid))), "holder process killed")
	_check(FileAccess.file_exists(lock_path), "lock file remains after holder crash")
	var after := _json(str(bridge.store_open(sdir)))
	_check(after.get("locked", false) == true, "new process acquires lock after holder crash: " + str(after))
	var saved := _json(str(bridge.store_save('{"writer":"after-kill"}')))
	_check(saved.get("ok", false) and _json(_read(sdir.path_join(SAVE_NAME))).get("entries", {}).get("writer", "") == "after-kill", "save succeeds after crash-released lock")
	bridge.store_close()
	# Normal holder exit releases the lock through Close.
	var ready2 := ctl.path_join("ready2")
	var stop2 := ctl.path_join("stop2")
	var pid2 := OS.create_process(OS.get_executable_path(), ["--headless", "--path", project_path, "--script", script_path, "--", sdir, ready2, stop2])
	_check(pid2 > 0 and _poll_file(ready2, 8000), "second holder ready")
	var opened2 := _json(str(bridge.store_open(sdir)))
	_check(opened2.get("locked", true) == false and opened2.get("read_only", false) == true, "contention with second holder read-only: " + str(opened2))
	bridge.store_close()
	_write(stop2, "go")
	_check(_poll_file(stop2 + ".result", 6000), "second holder finished cleanly (result file)")
	var holder_result := _json(_read(stop2 + ".result"))
	_check(holder_result.get("ok", false) == true and holder_result.get("published", false) == true, "holder save succeeded: " + str(holder_result))
	# Give the holder a moment to Close() its handle and exit; the OS lock
	# releases on close/exit and the file stays in place (never unlinked).
	OS.delay_msec(150)
	var after2 := _json(str(bridge.store_open(sdir)))
	_check(after2.get("locked", false) == true, "lock released after holder clean exit: " + str(after2))
	_check(after2.get("entries", {}).get("writer", "") == "holder", "holder save visible after clean exit")
	bridge.store_close()

func _drive_to_launch() -> void:
	pass

func _test_session_transaction(dir: String) -> void:
	DirAccess.make_dir_recursive_absolute(dir)
	var o := _json(str(bridge.store_open(dir)))
	_check(o.get("locked", false), "txn store open locked")
	var s := _json(str(bridge.session_new("{}")))
	_check(s.get("ok", false) and s.get("state", {}).get("screen", "") == "home", "txn session created")
	var acts := [
		'{"type":"open_plane","planeId":"dart"}',
		'{"type":"begin_fold"}',
		'{"type":"fold_next"}',
	]
	var last := {}
	for raw in acts:
		last = _json(str(bridge.session_action(raw)))
		_check(last.get("ok", false), "txn action ok " + raw)
	_check(int(last.get("state", {}).get("step", -1)) == 1 and bool(last.get("saved", false)), "fold_next saved inside transaction")
	_check(FileAccess.file_exists(dir.path_join(SAVE_NAME)), "save file created by transaction")
	var disk_before := _sha_of(dir.path_join(SAVE_NAME))
	var state_before := JSON.stringify(last.get("state", {}))
	var rev_before := str(last.get("samplesRevision", ""))
	# Real disk failure: make the directory read-only, then try a dirty action.
	OS.execute("/bin/chmod", ["500", dir], [], true)
	var fail := _json(str(bridge.session_action('{"type":"fold_next"}')))
	OS.execute("/bin/chmod", ["700", dir], [], true)
	_check(fail.get("ok", true) == false and fail.get("invalidated", false) == true, "dirty action fails + invalidates when save fails: " + str(fail))
	_check(str(fail.get("error", "")).contains("回滚"), "save failure error states rollback truthfully: " + str(fail.get("error", "")))
	_check(_sha_of(dir.path_join(SAVE_NAME)) == disk_before, "failed transaction left disk unchanged")
	var cur := _json(str(bridge.session_storage()))
	_check(cur.get("ok", false) == true, "session still readable after rollback")
	# State restored: next successful action starts from the same step 1 state.
	var retry := _json(str(bridge.session_action('{"type":"fold_next"}')))
	_check(retry.get("ok", false) and int(retry.get("state", {}).get("step", -1)) == 2, "retry after rollback applies from restored state (step 2)")
	_check(bool(retry.get("saved", false)) and _sha_of(dir.path_join(SAVE_NAME)) != disk_before, "retry persisted once")
	var disk2 := _sha_of(dir.path_join(SAVE_NAME))
	var completed := false
	for i in 20:
		var nx := _json(str(bridge.session_action('{"type":"fold_next"}')))
		if not bool(nx.get("ok", false)):
			break
		completed = bool(nx.get("state", {}).get("foldComplete", false))
		if completed:
			break
	_check(completed, "fold_next sub-operations reach completion after recovery")
	var retry_again := _json(str(bridge.session_action('{"type":"to_launch"}')))
	_check(retry_again.get("ok", false), "to_launch after recovery")
	# Successful flow writes and reloads through a fresh store/session.
	var throw_req := '{"type":"set_throw","angle":20,"speed":15}'
	_check(_json(str(bridge.session_action(throw_req))).get("ok", false), "set_throw")
	var thr := _json(str(bridge.session_action('{"type":"throw"}')))
	_check(thr.get("ok", false) and str(thr.get("samplesRevision", "")) != "", "throw active with samples revision")
	var stale_rev := str(thr.get("samplesRevision", ""))
	var settle := _json(str(bridge.session_action('{"type":"settle"}')))
	_check(settle.get("ok", false) and bool(settle.get("saved", false)) and int(settle.get("state", {}).get("history", []).size()) == 1, "settle saved history in same transaction")
	_check(settle.get("samplesRevision", "") == stale_rev, "settle keeps same flight token for replay")
	_check(_sha_of(dir.path_join(SAVE_NAME)) != disk2, "settle persisted new history")
	# Unrelated read-only action failure must not modify disk.
	var sha_after_bad_action := _sha_of(dir.path_join(SAVE_NAME))
	var badact := _json(str(bridge.session_action('{"type":"set_throw","angle":999}')))
	_check(badact.get("ok", true) == false and badact.get("invalidated", false) == true, "invalid action rejected + invalidated")
	_check(_sha_of(dir.path_join(SAVE_NAME)) == sha_after_bad_action, "invalid action did not touch disk")
	bridge.store_close()
	# Reload from disk into a brand new session: history and draft present.
	var o2 := _json(str(bridge.store_open(dir)))
	var entries: Dictionary = o2.get("entries", {})
	_check(entries.has("foldfly-workshop-draft-v1") and entries.has("foldfly-flight-history-v1-f6-a7"), "persisted keys present after reload")
	var s2 := _json(str(bridge.session_new(JSON.stringify(entries))))
	_check(s2.get("ok", false) and int(s2.get("state", {}).get("history", []).size()) == 1, "reloaded session sees persisted history")
	bridge.store_close()

func _test_session_invalid_inputs() -> void:
	# Populate caches with a valid session + mesh + flight.
	var s := _json(str(bridge.session_new("{}")))
	_check(s.get("ok", false), "invalid-input setup session")
	var mesh := _json(str(bridge.fold_mesh('{"planeId":"dart","paperId":"a4"}')))
	var mtok := str(mesh.get("token", ""))
	var fly := _json(str(bridge.fly('{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":15}')))
	var smeta := _json(str(bridge.samples_meta()))
	var srev := str(smeta.get("revision", ""))
	_check(mesh.get("ok", false) and fly.get("ok", false) and mtok != "" and srev != "", "invalid-input setup caches")
	# Invalid SessionNew JSON must actually invalidate caches and drop the session.
	var bad := _json(str(bridge.session_new("{not json")))
	_check(bad.get("ok", true) == false and bad.get("invalidated", false) == true, "session_new invalid JSON rejected+invalidated")
	_check(_json(str(bridge.mesh_meta())).get("ok", true) == false and _json(str(bridge.samples_meta())).get("ok", true) == false, "session_new invalid cleared mesh+sample metas")
	_check(bridge.mesh_vertices(mtok).size() == 0 and bridge.samples_chunk(0, 1, srev).size() == 0, "session_new invalid killed old tokens")
	var act := _json(str(bridge.session_action('{"type":"open_plane","planeId":"dart"}')))
	_check(act.get("ok", true) == false and act.get("invalidated", false) == true, "session_action after dropped session fails")
	# Oversized storage snapshot (>8 MiB) rejected + invalidated.
	var huge_entries := '{"k":"' + "x".repeat(9 * 1024 * 1024) + '"}'
	var huge := _json(str(bridge.session_new(huge_entries)))
	_check(huge.get("ok", true) == false and huge.get("invalidated", false) == true and str(huge.get("error", "")).contains("过大"), "oversized session_new rejected+invalidated")
	# Null/non-string/duplicate-exact keys rejected; map user keys differing in
	# case are legitimate storage keys (not struct field aliases).
	for raw in ['{"a":null}', '{"a":1}', '{"a":"1","a":"2"}']:
		var r := _json(str(bridge.session_new(raw)))
		_check(r.get("ok", true) == false, "session_new rejects invalid storage entry doc: " + raw)
	var case_ok := _json(str(bridge.session_new('{"A":"1","a":"2"}')))
	_check(case_ok.get("ok", false), "session_new accepts map user keys differing only in case")
	# Oversized action payload (>1 MiB) rejected + invalidated; valid session restored next.
	var ok_s := _json(str(bridge.session_new("{}")))
	_check(ok_s.get("ok", false), "session restore after invalid inputs")
	var m2 := _json(str(bridge.fold_mesh('{"planeId":"dart","paperId":"a4"}')))
	var mtok2 := str(m2.get("token", ""))
	var big_act := '{"type":"open_plane","planeId":"' + "x".repeat(2 * 1024 * 1024) + '"}'
	var big := _json(str(bridge.session_action(big_act)))
	_check(big.get("ok", true) == false and big.get("invalidated", false) == true and str(big.get("error", "")).contains("过大"), "oversized action rejected+invalidated")
	_check(bridge.mesh_vertices(mtok2).size() == 0 and _json(str(bridge.mesh_meta())).get("ok", true) == false, "oversized action invalidated cached mesh")
	# Alias case fields rejected on session actions.
	for raw in ['{"type":"open_plane","PlaneID":"dart"}', '{"type":"set_throw","Angle":20}', '{"type":"set_throw","trim":{"DihedralLeft":5}}']:
		var r := _json(str(bridge.session_action(raw)))
		_check(r.get("ok", true) == false, "session action rejects alias/unknown field: " + raw)
	# Valid request still works fully after all rejections.
	var good := _json(str(bridge.session_action('{"type":"open_plane","planeId":"dart"}')))
	_check(good.get("ok", false) and good.get("state", {}).get("screen", "") == "paper", "valid action works after invalid inputs")
	var m3 := _json(str(bridge.fold_mesh('{"planeId":"dart","paperId":"a4"}')))
	_check(m3.get("ok", false) and bridge.mesh_vertices(str(m3.get("token", ""))).size() == 58 * 24, "valid mesh rebuilds after invalidation")

func _test_session_flight_error_recovery(dir: String) -> void:
	DirAccess.make_dir_recursive_absolute(dir)
	var o := _json(str(bridge.store_open(dir)))
	_check(o.get("locked", false), "recover store locked")
	var _s := _json(str(bridge.session_new("{}")))
	for raw in ['{"type":"open_plane","planeId":"dart"}', '{"type":"begin_fold"}']:
		var r0 := _json(str(bridge.session_action(raw)))
		_check(r0.get("ok", false), "recover setup action " + raw)
	var rec_done := false
	for i in 20:
		var rn := _json(str(bridge.session_action('{"type":"fold_next"}')))
		if not bool(rn.get("ok", false)):
			break
		rec_done = bool(rn.get("state", {}).get("foldComplete", false))
		if rec_done:
			break
	_check(rec_done, "recover setup fold reaches completion")
	for raw in ['{"type":"to_launch"}', '{"type":"set_throw","angle":20,"speed":15}', '{"type":"throw"}']:
		var r := _json(str(bridge.session_action(raw)))
		_check(r.get("ok", false), "recover setup action " + raw)
	# While a flight is active, an invalid action must invalidate caches; calling
	# replay_last must re-emit REAL authoritative samples and flight_mesh the
	# exact mesh for that flight token (not stale bytes).
	var fmeta := _json(str(bridge.samples_meta()))
	var old_rev := str(fmeta.get("revision", ""))
	var old_count := int(fmeta.get("count", 0))
	_check(old_rev != "" and old_count == 76, "active flight before error")
	var fm := _json(str(bridge.flight_mesh(old_rev)))
	_check(fm.get("ok", false) and int(fm.get("vertices", 0)) == 58, "flight_mesh for active flight")
	var bad := _json(str(bridge.session_action('{"type":"set_throw","angle":999}')))
	_check(bad.get("ok", true) == false and bad.get("invalidated", false) == true, "action error during flight invalidates")
	_check(bridge.samples_chunk(0, 1, old_rev).size() == 0 and _json(str(bridge.samples_meta())).get("ok", true) == false, "old sample token dead after failed action")
	_check(_json(str(bridge.flight_mesh(old_rev))).get("ok", true) == false, "flight_mesh with stale revision refused")
	# replay_last re-emits fresh token + real samples from session state.
	var replay := _json(str(bridge.session_action('{"type":"replay_last"}')))
	_check(replay.get("ok", false) and str(replay.get("state", {}).get("screen", "")) == "flight", "replay_last after error succeeds")
	var new_rev := str(replay.get("samplesRevision", ""))
	_check(new_rev != "" and new_rev != old_rev and int(replay.get("sampleCount", 0)) == old_count, "replay_last re-emitted samples with fresh token: " + new_rev)
	var bytes: PackedByteArray = bridge.samples_chunk(0, old_count, new_rev)
	_check(bytes.size() == old_count * 14 * 8, "re-emitted samples byte length")
	var rows: PackedFloat64Array = bytes.to_float64_array()
	_check(rows.size() >= 14 and rows[0] == 0.0 and rows[2] == 1.5, "re-emitted sample row 0 real launch")
	var fm2 := _json(str(bridge.flight_mesh(new_rev)))
	_check(fm2.get("ok", false) and int(fm2.get("vertices", 0)) == 58 and bridge.mesh_vertices(str(fm2.get("token", ""))).size() == 58 * 24, "flight_mesh rebuilds exact mesh for re-emitted token")
	# Settle after recovery records exactly one history row.
	var settle := _json(str(bridge.session_action('{"type":"settle"}')))
	_check(settle.get("ok", false) and int(settle.get("state", {}).get("history", []).size()) == 1, "settle after error recovery records once")
	bridge.store_close()
