extends SceneTree
## Isolated persistence + bridge-contract tests (stages 3-7).
## Creates its own private, uniquely marked synthetic workspace under the
## user's TMPDIR; ignores external save-directory overrides and never deletes
## anything outside its own verified test root.
## Run: godot --headless --path godot --script res://tests/storage_test.gd
## Covers: Go OS lock (flock), verified atomic commit/backup, corrupt/empty/
## schema recovery, symlink/legacy-lock safety, real independent process lock
## contention + kill release, session transaction rollback on real disk
## failure, SessionNew invalid/oversized input cache invalidation.

const SafeWorkspace = preload("res://tests/safe_workspace.gd")
const SAVE_NAME := "foldfly_save.json"
const BACKUP_NAME := "foldfly_save.json.bak"
const LOCK_NAME := "foldfly_save.flock"
const LEGACY_LOCK := "foldfly_save.lock"
const EMPTY_SHA := "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

var _fails: Array[String] = []
var _checks := 0
var _base := ""
var _base_real := ""
var _base_token := ""
var bridge: Object

func _check(cond: bool, label: String) -> void:
	_checks += 1
	if not cond:
		_fails.append(label)
		print("FAIL ", label)

func _json(raw: String) -> Dictionary:
	var p = JSON.parse_string(raw)
	return p if typeof(p) == TYPE_DICTIONARY else {}

# Safe deletion gate: only the marked synthetic workspace created by this
# process may be removed; arbitrary paths, root/home, traversal, symlinks and
# existing unmarked directories are refused before any filesystem mutation.
func _rm_tree(path: String) -> bool:
	var res: Dictionary = SafeWorkspace.remove_tree(path, _base_real, _base_token)
	if not bool(res.get("ok", false)):
		print("SAFE_REJECT ", path, " : ", str(res.get("error", "")))
		return false
	return true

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

func _is_hex64(s: String) -> bool:
	if s.length() != 64:
		return false
	for i in s.length():
		var c := s.unicode_at(i)
		if not ((c >= 48 and c <= 57) or (c >= 97 and c <= 102)):
			return false
	return true

# Distinguishes missing / symlink / non-regular / unreadable / present-zero /
# present-nonzero regular file WITHOUT opening FIFOs (test -f only true for a
# regular file, so a FIFO fixture can never block the test process).
func _file_state(path: String) -> Dictionary:
	var out: Array = []
	var exists_rc := OS.execute("/bin/test", ["-e", path], out, true)
	var link_rc := OS.execute("/bin/test", ["-L", path], out, true)
	var reg_rc := OS.execute("/bin/test", ["-f", path], out, true)
	# 014-1: a symlink is never "regular" here (test -f follows links), so
	# _sha_of() never hashes a symlink target and _file_state reports link=true.
	var st := {"exists": exists_rc == 0, "link": link_rc == 0, "regular": reg_rc == 0 and link_rc != 0, "size": -1, "open_ok": false, "empty": false}
	if link_rc == 0 or reg_rc != 0:
		return st
	var sz := OS.execute("/usr/bin/stat", ["-f", "%z", path], out, true)
	if sz == 0 and out.size() > 0:
		st["size"] = int(str(out[out.size() - 1]).strip_edges())
	var f := FileAccess.open(path, FileAccess.READ)
	if f != null:
		var flen := f.get_length()
		st["open_ok"] = flen >= 0
		# 014-1: if stat failed, fall back to the opened length so an empty
		# regular file still hashes to EMPTY_SHA instead of "" (missing).
		if int(st["size"]) < 0 and flen >= 0:
			st["size"] = flen
		f.close()
	st["empty"] = int(st["size"]) == 0
	return st

# Full SHA-256 of an existing readable regular file; "" if missing, symlink,
# FIFO/device or unreadable (never conflates a missing file with an empty one:
# an empty regular file hashes to EMPTY_SHA).
func _sha_of(path: String) -> String:
	var st := _file_state(path)
	if not bool(st.get("regular", false)) or not bool(st.get("open_ok", false)):
		return ""
	if int(st.get("size", -1)) == 0:
		return EMPTY_SHA
	var bytes := FileAccess.get_file_as_bytes(path)
	if bytes.size() == 0:
		return ""
	var ctx := HashingContext.new()
	ctx.start(HashingContext.HASH_SHA256)
	ctx.update(bytes)
	return ctx.finish().hex_encode()

func _mesh_buffers(token: String) -> Array:
	if token == "":
		return []
	return [bridge.mesh_vertices(token), bridge.mesh_normals(token), bridge.mesh_indices(token), bridge.mesh_face_ids(token)]

func _is_regular_nolink(path: String) -> bool:
	# 014-1: regular file only; never opens symlinks or FIFOs.
	if not FileAccess.file_exists(path) or _is_link(path):
		return false
	return OS.execute("/bin/test", ["-f", path], [], true) == 0

func _poll_file(path: String, timeout_ms: int) -> bool:
	var deadline := Time.get_ticks_msec() + timeout_ms
	while Time.get_ticks_msec() < deadline:
		if _is_regular_nolink(path):
			var text := FileAccess.get_file_as_string(path)
			if text != "":
				var parsed = JSON.parse_string(text)
				if typeof(parsed) == TYPE_DICTIONARY and not (parsed as Dictionary).is_empty():
					return true
		OS.delay_msec(20)
	return false

func _inode_of(path: String) -> String:
	var out: Array = []
	if OS.execute("/usr/bin/stat", ["-f", "%i", path], out, true) != 0:
		return ""
	return str(out[0]).strip_edges() if out.size() > 0 else ""

func _pid_alive(pid: int) -> bool:
	var out: Array = []
	return OS.execute("/bin/ps", ["-p", str(pid), "-o", "pid="], out, true) == 0

func _initialize() -> void:
	var ws: Dictionary = SafeWorkspace.create("storage")
	if not bool(ws.get("ok", false)):
		print("RESULT failed checks=1 failures=1 storage_tests safe_workspace_refused=", str(ws.get("error", "")))
		quit(1)
		return
	_base = str(ws.get("root", ""))
	_base_real = str(ws.get("real", ""))
	_base_token = str(ws.get("token", ""))
	_test_safe_workspace_gate(_base, _base_real, _base_token)
	bridge = ClassDB.instantiate("FoldFlyBridge")
	# 014-1: a null bridge must fail cleanly (and still clean the workspace)
	# instead of crashing every subsequent call.
	if bridge == null:
		_check(false, "FoldFlyBridge instantiate returned null")
		var c0: Dictionary = SafeWorkspace.remove_tree(_base, _base_real, _base_token)
		_check(bool(c0.get("ok", false)), "safe workspace cleanup after null bridge: " + str(c0.get("error", "")))
		print("RESULT failed checks=%d failures=%d storage_tests bridge_null" % [_checks, _fails.size()])
		quit(1)
		return
	# M7 P0 gate: cross-store session/cache identity isolation runs before any
	# ordinary persistence scenario.
	_test_cross_store_bridge(_base.path_join("crossstore"))
	_test_store_commit_and_backup(_base.path_join("commit"))
	_test_store_fault_and_corruption(_base.path_join("corrupt"))
	_test_store_symlink_and_legacy(_base.path_join("safety"))
	_test_real_process_locks(_base.path_join("locks"))
	_test_session_transaction(_base.path_join("txn"))
	_test_session_invalid_inputs()
	_test_session_flight_error_recovery(_base.path_join("recover"))
	_test_persistence_truth_and_recovery(_base.path_join("truth"))
	_test_daily_challenge_bridge(_base.path_join("daily"))
	_test_post_publish_corruption_bridge(_base.path_join("postpub"))
	_test_pending_marker_external_accept_bridge(_base.path_join("external"))
	_test_marker_dir_sync_bridge(_base.path_join("markersync"))
	bridge.free()
	var cleanup: Dictionary = SafeWorkspace.remove_tree(_base, _base_real, _base_token)
	_check(bool(cleanup.get("ok", false)), "safe workspace cleanup removed only own marked root: " + str(cleanup.get("error", "")))
	if _fails.is_empty():
		print("RESULT ok checks=%d failures=0 storage_tests" % _checks)
		quit(0)
	else:
		print("RESULT failed checks=%d failures=%d storage_tests" % [_checks, _fails.size()])
		quit(1)

# Synthetic sentinel/symlink gate test: proves removal refuses unsafe targets
# without deleting real files, and that symlinks inside the owned workspace are
# unlinked without following them.
func _test_safe_workspace_gate(root: String, root_real: String, token: String) -> void:
	var sentinel_dir := root.path_join("gate_sentinel")
	DirAccess.make_dir_absolute(sentinel_dir)
	_write(sentinel_dir.path_join("keep.txt"), "sentinel-keep")
	var outside_target := root.path_join("gate_outside")
	DirAccess.make_dir_absolute(outside_target)
	_write(outside_target.path_join("keep.txt"), "outside-keep")
	var link_path := root.path_join("gate_link")
	var ln_out: Array = []
	var ln_rc := OS.execute("/bin/ln", ["-s", outside_target, link_path], ln_out, true)
	_check(ln_rc == 0 and SafeWorkspace._is_link(link_path), "gate synthetic symlink created inside owned workspace")
	# Use the non-mutating validator for sensitive OS paths ('/' and HOME) so
	# a regression in remove_tree can never touch real user directories.
	for bad_path in ["/", OS.get_environment("HOME")]:
		var vr: Dictionary = SafeWorkspace.validate_for_removal(bad_path, root_real, token)
		_check(not bool(vr.get("ok", true)), "safe validator rejects sensitive path without deleting: " + bad_path)
	var reject_cases := [
		[root + "/../" + root.get_file(), root_real, token],
		[sentinel_dir, root_real, token],
		[link_path, root_real, token],
		[root, root_real, "wrong-token"],
		[root, "", token],
		[root, root_real, ""],
		[root.path_join("does_not_exist"), root_real, token],
	]
	for rc in reject_cases:
		var res: Dictionary = SafeWorkspace.remove_tree(str(rc[0]), str(rc[1]), str(rc[2]))
		_check(not bool(res.get("ok", true)), "safe gate rejects unsafe deletion target: " + str(rc[0]))
	_check(_read(sentinel_dir.path_join("keep.txt")) == "sentinel-keep" and _read(outside_target.path_join("keep.txt")) == "outside-keep", "rejected deletions left synthetic sentinels untouched")
	_check(SafeWorkspace._is_link(link_path) and not _is_link(sentinel_dir), "rejected symlink deletion left link + target untouched")
	# Exclusive no-follow marker creation must refuse a pre-existing symlink
	# without truncating or modifying its target.
	var m_victim := sentinel_dir.path_join("marker-victim.txt")
	_write(m_victim, "marker-victim-keep")
	var m_link := root.path_join("marker_link.json")
	var m_ln_rc := OS.execute("/bin/ln", ["-s", m_victim, m_link], [], true)
	_check(m_ln_rc == 0 and SafeWorkspace._is_link(m_link), "marker symlink created")
	var mw: Dictionary = SafeWorkspace._write_exclusive_nofollow(m_link, "{\"bad\":true}")
	_check(not bool(mw.get("ok", true)), "exclusive no-follow marker write refused symlink")
	_check(_read(m_victim) == "marker-victim-keep", "marker symlink target untouched")
	# A second owned workspace with a symlink child: cleanup must unlink the
	# symlink itself, never recurse into its target.
	var ws2: Dictionary = SafeWorkspace.create("symlink-clean")
	_check(bool(ws2.get("ok", false)), "second safe workspace created")
	if bool(ws2.get("ok", false)):
		var r2 := str(ws2.get("root", ""))
		var ln2_rc := OS.execute("/bin/ln", ["-s", outside_target, r2.path_join("inside_link")], [], true)
		_check(ln2_rc == 0 and SafeWorkspace._is_link(r2.path_join("inside_link")), "inside symlink created for cleanup test")
		var cr: Dictionary = SafeWorkspace.remove_tree(r2, str(ws2.get("real", "")), str(ws2.get("token", "")))
		_check(bool(cr.get("ok", false)), "owned workspace with symlink child cleaned safely: " + str(cr.get("error", "")))
		_check(not DirAccess.dir_exists_absolute(r2) and not SafeWorkspace._is_link(r2), "owned workspace root removed")
		_check(_read(outside_target.path_join("keep.txt")) == "outside-keep" and SafeWorkspace._is_dir(outside_target), "symlink target outside workspace untouched by cleanup")
	var sw_src := FileAccess.get_file_as_string("res://tests/safe_workspace.gd")
	_check(sw_src != "" and not sw_src.contains("func _remove_contents"), "T13 legacy path-based _remove_contents removed from safe_workspace")
	_check(_rm_tree(sentinel_dir) == false, "_rm_tree wrapper refuses existing unmarked subdirectory")
	_check(_read(sentinel_dir.path_join("keep.txt")) == "sentinel-keep", "refused _rm_tree left sentinel intact")
	# T14: FIFO marker fixture. Reading a FIFO without O_NONBLOCK would hang the
	# test process; validation must reject it boundedly and never open it.
	var ws_f: Dictionary = SafeWorkspace.create("fifo-marker")
	_check(bool(ws_f.get("ok", false)), "fifo-marker workspace created")
	if bool(ws_f.get("ok", false)):
		var rf := str(ws_f.get("real", ""))
		var mf := rf.path_join(SafeWorkspace.MARKER_NAME)
		var rm_rc := OS.execute("/bin/rm", ["-f", mf], [], true)
		var mk_rc := OS.execute("/usr/bin/mkfifo", [mf], [], true)
		var fifo_ok := OS.execute("/bin/test", ["-p", mf], [], true) == 0
		_check(rm_rc == 0 and mk_rc == 0 and fifo_ok, "synthetic FIFO marker fixture created")
		var t0 := Time.get_ticks_msec()
		var fv: Dictionary = SafeWorkspace.validate_for_removal(rf, rf, str(ws_f.get("token", "")))
		var elapsed := Time.get_ticks_msec() - t0
		_check(not bool(fv.get("ok", true)) and str(fv.get("error", "")).contains("标记"), "FIFO marker refused by validation: " + str(fv))
		_check(elapsed < 3000 and DirAccess.dir_exists_absolute(rf) and OS.execute("/bin/test", ["-p", mf], [], true) == 0, "FIFO marker refusal bounded (%d ms), FIFO + root left in place" % elapsed)
		OS.execute("/bin/rm", ["-f", mf], [], true)
		_write(mf, JSON.stringify({"version": 1, "tag": "fifo-marker", "pid": OS.get_process_id(), "token": str(ws_f.get("token", "")), "root": rf, "base": str(ws_f.get("base", "")), "uid": int(ws_f.get("uid", -1))}))
		var fclean: Dictionary = SafeWorkspace.remove_tree(rf, rf, str(ws_f.get("token", "")))
		_check(bool(fclean.get("ok", false)) and not DirAccess.dir_exists_absolute(rf), "fifo-marker workspace cleaned after fixture removal: " + str(fclean.get("error", "")))
	# T12: synchronous root replacement at the final lstat->rmdir window
	# (FOLDFLY_TEST_SAFE_WS_REPLACE_ROOT injects the swap right after lstat).
	# A non-empty substitute directory fails rmdir(2) with ENOTEMPTY and is
	# preserved untouched. POSIX documented boundary: rmdir(2) atomically only
	# rejects non-empty dirs; an EMPTY substitute renamed into leaf in this
	# window could still be removed by the kernel (no rmdir-by-fd with inode
	# check exists in POSIX), so the code keeps the check->rmdir window to one
	# syscall and reports the refusal truthfully.
	var ws_r: Dictionary = SafeWorkspace.create("replace-root")
	_check(bool(ws_r.get("ok", false)), "replace-root workspace created")
	if bool(ws_r.get("ok", false)):
		var rr := str(ws_r.get("real", ""))
		var rr_parent := rr.get_base_dir()
		var rr_leaf := rr.get_file()
		OS.set_environment("FOLDFLY_TEST_SAFE_WS_REPLACE_ROOT", "1")
		var race_res: Dictionary = SafeWorkspace.remove_tree(rr, rr, str(ws_r.get("token", "")))
		OS.set_environment("FOLDFLY_TEST_SAFE_WS_REPLACE_ROOT", "")
		_check(not bool(race_res.get("ok", true)) and str(race_res.get("error", "")).contains("final rmdir refused"), "T12 substitute non-empty directory refused at rmdir: " + str(race_res.get("error", "")))
		var sub_keep := rr.path_join("keep.txt")
		var old_dir := rr_parent.path_join(rr_leaf + ".old")
		_check(DirAccess.dir_exists_absolute(rr) and _read(sub_keep) == "keep", "T12 substitute directory and its file preserved untouched")
		_check(DirAccess.dir_exists_absolute(old_dir), "T12 original emptied root moved aside preserved")
		OS.execute("/bin/rm", ["-f", sub_keep], [], true)
		OS.execute("/bin/rmdir", [rr], [], true)
		OS.execute("/bin/rmdir", [old_dir], [], true)
		_check(not DirAccess.dir_exists_absolute(rr) and not DirAccess.dir_exists_absolute(old_dir), "T12 synthetic substitute fixture cleaned up")

func _test_store_commit_and_backup(dir: String) -> void:
	var o := _json(str(bridge.store_open(dir)))
	_check(o.get("ok", false) == true and o.get("locked", false) == true and o.get("read_only", true) == false, "store_open locks fresh dir")
	_check(o.get("backend", "") == "flock", "OS lock backend flock: " + str(o.get("backend", "")))
	_check(o.get("empty", false) == true and o.get("entries", {}).is_empty(), "empty dir loads empty entries")
	_check(o.get("locked", false) == true and not o.has("lock_error"), "no lock error when held")
	var r1 := _json(str(bridge.store_save('{"a":"1","b":"{x}"}')))
	_check(r1.get("ok", false) and r1.get("published", false) and r1.get("main_changed", false), "first save committed: " + str(r1))
	_check(r1.get("error", "") == "" and r1.get("warning", "") == "", "first save clean")
	_check(_is_hex64(str(r1.get("main_sha256", ""))) and r1.get("main_sha256", "") == _sha_of(dir.path_join(SAVE_NAME)), "reported main sha is 64-hex and matches file")
	_check(not FileAccess.file_exists(dir.path_join(BACKUP_NAME)), "no backup after first save")
	_check(LockNameLeftovers(dir).is_empty(), "no temp leftovers")
	var doc := _json(_read(dir.path_join(SAVE_NAME)))
	_check(int(doc.get("schema", 0)) == 1 and doc.get("entries", {}).get("a", "") == "1" and str(doc.get("savedAt", "")) != "", "saved doc schema/entries/savedAt")
	var r2 := _json(str(bridge.store_save('{"a":"2","c":"3"}')))
	_check(r2.get("ok", false) and r2.get("published", false), "second save committed")
	_check(_is_hex64(str(r2.get("backup_sha256", ""))) and r2.get("backup_sha256", "") == r1.get("main_sha256", ""), "backup sha equals previous main (64-hex)")
	_check(_sha_of(dir.path_join(BACKUP_NAME)) == str(r2.get("backup_sha256", "")) and _sha_of(dir.path_join(SAVE_NAME)) == str(r2.get("main_sha256", "")), "reported main+backup SHAs match files on disk")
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

func _set_mode(path: String, mode: String) -> bool:
	return OS.execute("/bin/chmod", [mode, path], [], true) == 0

func _is_root() -> bool:
	return str(OS.get_environment("USER")) == "root" or str(OS.get_environment("EUID")) == "0"

func _test_store_fault_and_corruption(dir: String) -> void:
	DirAccess.make_dir_recursive_absolute(dir)
	var main_p := dir.path_join(SAVE_NAME)
	var bak_p := dir.path_join(BACKUP_NAME)
	_write(main_p, '{"schema":1,"savedAt":"t0","entries":{"v":"1"}}')
	_write(bak_p, '{"schema":1,"savedAt":"t-1","entries":{"v":"0"}}')
	# Corrupt main with valid backup: load recovers from backup without modifying files.
	_write(main_p, "{corrupt")
	var bak_before := _sha_of(bak_p)
	var o := _json(str(bridge.store_open(dir)))
	_check(o.get("ok", false) and o.get("recovered", false) and o.get("corrupt_main", false), "corrupt main recovered from backup: " + str(o))
	_check(o.get("entries", {}).get("v", "") == "0" and str(o.get("notice", "")).contains("备份"), "backup entries + notice shown")
	_check(_read(main_p) == "{corrupt", "load preserves corrupt main bytes")
	# Save: corrupt main archived, good backup preserved, new main written.
	_check(_sha_of(main_p) == _sha_text("{corrupt") and _sha_of(bak_p) == bak_before and _is_hex64(bak_before), "backup recovery left main+backup full SHA unchanged")
	var r := _json(str(bridge.store_save('{"v":"2"}')))
	_check(r.get("ok", false) and r.get("published", false) and str(r.get("archived", "")) != "", "save after corruption commits + archives: " + str(r))
	_check(_read(dir.path_join(str(r.get("archived", "")))) == "{corrupt" and _sha_of(dir.path_join(str(r.get("archived", "")))) == _sha_text("{corrupt"), "archived corrupt evidence preserved (full SHA)")
	_check(_sha_of(bak_p) == bak_before and _is_hex64(str(r.get("backup_sha256", ""))) and str(r.get("backup_sha256", "")) == bak_before, "valid backup untouched while archiving corrupt main, reported backup SHA matches disk")
	_check(_json(_read(main_p)).get("entries", {}).get("v", "") == "2", "new main written")
	# Empty main with valid backup: recovered with 空文件 notice; save archives empty evidence.
	bridge.store_close()
	_write(main_p, "")
	var o2 := _json(str(bridge.store_open(dir)))
	_check(o2.get("recovered", false) and str(o2.get("notice", "")).contains("备份"), "empty main recovered from backup")
	var empty_state := _file_state(main_p)
	_check(bool(empty_state.get("exists", false)) and bool(empty_state.get("regular", false)) and bool(empty_state.get("open_ok", false)) and int(empty_state.get("size", -1)) == 0 and bool(empty_state.get("empty", false)), "empty main state distinguished (exists/open/zero-length): " + str(empty_state))
	_check(_sha_of(main_p) == EMPTY_SHA, "empty main full SHA equals SHA-256 of zero bytes")
	var r_empty := _json(str(bridge.store_save('{"v":"3"}')))
	var arch_empty := dir.path_join(str(r_empty.get("archived", "")))
	var arch_state := _file_state(arch_empty)
	_check(r_empty.get("ok", false) and str(r_empty.get("archived", "")) != "", "save after empty main archives evidence")
	_check(bool(arch_state.get("regular", false)) and bool(arch_state.get("open_ok", false)) and int(arch_state.get("size", -1)) == 0 and _sha_of(arch_empty) == EMPTY_SHA, "archived empty evidence exists size=0 and SHA equals empty bytes")
	_check(_sha_of(bak_p) == bak_before, "empty-main recovery save kept valid backup untouched")
	_check(_json(_read(main_p)).get("entries", {}).get("v", "") == "3" and _sha_of(main_p) == str(r_empty.get("main_sha256", "")), "new main written after empty evidence archive with matching SHA")
	bridge.store_close()
	# Empty main without backup: explicit not-ok + warning, raw preserved; next save archives it.
	var d2 := dir.path_join("nobak")
	DirAccess.make_dir_recursive_absolute(d2)
	_write(d2.path_join(SAVE_NAME), "")
	var o3 := _json(str(bridge.store_open(d2)))
	_check(o3.get("ok", true) == false and o3.get("corrupt_main", false) and str(o3.get("notice", "")).contains("空文件") and o3.get("notice_tone", "") == "warn", "empty main without backup reported: " + str(o3))
	var e2_state := _file_state(d2.path_join(SAVE_NAME))
	_check(bool(e2_state.get("regular", false)) and bool(e2_state.get("open_ok", false)) and int(e2_state.get("size", -1)) == 0 and bool(e2_state.get("empty", false)) and _sha_of(d2.path_join(SAVE_NAME)) == EMPTY_SHA, "empty main without backup preserved as truly zero-length regular file: " + str(e2_state))
	var r3 := _json(str(bridge.store_save('{"v":"9"}')))
	var arch3 := d2.path_join(str(r3.get("archived", "")))
	var a3_state := _file_state(arch3)
	_check(r3.get("ok", false) and str(r3.get("archived", "")) != "" and bool(a3_state.get("regular", false)) and bool(a3_state.get("open_ok", false)) and int(a3_state.get("size", -1)) == 0 and _sha_of(arch3) == EMPTY_SHA, "save after empty-main archives zero-length evidence")
	_check(_is_hex64(str(r3.get("main_sha256", ""))) and _sha_of(d2.path_join(SAVE_NAME)) == str(r3.get("main_sha256", "")), "empty-main save reported main sha matches disk")
	bridge.store_close()
	# Duplicate keys / wrong entry types are rejected by strict save parsing (quarantine as corrupt).
	for bad in ['{"schema":1,"entries":{"a":"1","a":"2"}}', '{"schema":1,"entries":{"a":1}}', '{"schema":1,"entries":{}} trailing']:
		var d := dir.path_join("bad-" + str(_checks))
		DirAccess.make_dir_recursive_absolute(d)
		_write(d.path_join(SAVE_NAME), bad)
		var bad_sha := _sha_text(bad)
		var ob := _json(str(bridge.store_open(d)))
		_check(ob.get("ok", true) == false and ob.get("corrupt_main", false), "corrupt schema/duplicate rejected: " + bad.substr(0, 32))
		_check(_sha_of(d.path_join(SAVE_NAME)) == bad_sha and not FileAccess.file_exists(d.path_join(BACKUP_NAME)), "corrupt load preserved bytes and created no backup")
		bridge.store_close()
	# v0.7.3 M10.4: a newer-schema save is valid future data, not corruption. It
	# must open read-only with an explicit downgrade notice and refuse writes
	# without archiving or rewriting the original bytes.
	var df := dir.path_join("future-schema")
	DirAccess.make_dir_recursive_absolute(df)
	var future_text := '{"schema":2,"entries":{}}'
	_write(df.path_join(SAVE_NAME), future_text)
	var future_sha := _sha_text(future_text)
	var of := _json(str(bridge.store_open(df)))
	_check(of.get("ok", false) == false and of.get("read_only", false) == true and int(of.get("future_schema", 0)) == 2, "future schema opens read-only and reports future_schema: " + str(of))
	_check(str(of.get("notice", "")).contains("schema 2") and str(of.get("notice", "")).contains("只读") and str(of.get("notice", "")).contains("降级") and str(of.get("notice_tone", "")) == "warn", "future schema notice explains downgrade protection: " + str(of.get("notice", "")))
	var wf := _json(str(bridge.store_save('{"v":"future"}')))
	_check(wf.get("ok", true) == false and str(wf.get("status", "")) == "read_only" and str(wf.get("error", "")).contains("阻止降级写回"), "future schema write refused with downgrade error: " + str(wf))
	_check(_sha_of(df.path_join(SAVE_NAME)) == future_sha and not FileAccess.file_exists(df.path_join(BACKUP_NAME)) and not FileAccess.file_exists(df.path_join("foldfly_save.pending.json")), "future schema original bytes preserved, no backup/marker created")
	bridge.store_close()
	# Permission denied on real filesystem: save fails truthfully, main untouched.
	var d4 := dir.path_join("perm")
	DirAccess.make_dir_recursive_absolute(d4)
	var op := _json(str(bridge.store_open(d4)))
	_check(op.get("locked", false), "perm dir locked")
	var rr := _json(str(bridge.store_save('{"v":"1"}')))
	_check(rr.get("ok", false), "perm baseline save")
	var sha_before := _sha_of(d4.path_join(SAVE_NAME))
	_check(_set_mode(d4, "500"), "perm test chmod 500 succeeded")
	var rf := _json(str(bridge.store_save('{"v":"2"}')))
	_check(_set_mode(d4, "700"), "perm test chmod 700 restored")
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
	var lock_target_sha := _sha_of(target)
	OS.execute("/bin/ln", ["-s", target, d1.path_join(LOCK_NAME)], [], true)
	var o := _json(str(bridge.store_open(d1)))
	_check(o.get("locked", true) == false and o.get("read_only", false) == true and str(o.get("lock_error", "")) != "", "symlink lock refused read-only: " + str(o))
	_check(_read(target) == "keep" and _sha_of(target) == lock_target_sha and _is_hex64(lock_target_sha) and _is_link(d1.path_join(LOCK_NAME)), "symlink lock target full SHA and link preserved")
	bridge.store_close()
	# 2) Legacy directory lock (even with dead pid) refused conservatively, never removed; entries still viewable.
	for spec in [["legacy_dir", "dir_dead"], ["legacy_dir_unknown", "dir_unknown"], ["legacy_file", "file"]]:
		var ld := dir.path_join(str(spec[1]))
		DirAccess.make_dir_recursive_absolute(ld)
		_write(ld.path_join(SAVE_NAME), '{"schema":1,"savedAt":"t","entries":{"k":"v"}}')
		var ld_sha := _sha_of(ld.path_join(SAVE_NAME))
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
		_check(_json(_read(ld.path_join(SAVE_NAME))).get("entries", {}).get("k", "") == "v" and _sha_of(ld.path_join(SAVE_NAME)) == ld_sha and _is_hex64(ld_sha), "legacy-locked main unchanged (full SHA)")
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
	var mt_sha := _sha_of(mtarget)
	var mt_text := _read(mtarget)
	OS.execute("/bin/ln", ["-s", mtarget, d3.path_join(SAVE_NAME)], [], true)
	var om := _json(str(bridge.store_open(d3)))
	_check(om.get("ok", true) == false and om.get("unsafe_path", false) == true, "symlink main reported unsafe: " + str(om))
	var sm := _json(str(bridge.store_save('{"k":"new"}')))
	_check(sm.get("ok", true) == false and str(sm.get("error", "")).contains("符号链接"), "save over symlink main refused")
	_check(_is_hex64(mt_sha) and _sha_of(mtarget) == mt_sha and _read(mtarget) == mt_text and _is_link(d3.path_join(SAVE_NAME)), "symlink main target full SHA + content and link intact")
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
	if pid <= 0:
		return
	var ready_ok := _poll_file(ready, 8000)
	_check(ready_ok, "holder process ready")
	if not ready_ok:
		_check(OS.kill(pid) == OK, "granted kill of spawned holder after timeout returned OK")
		return
	var ready_info := _json(_read(ready))
	var holder_pid := int(ready_info.get("pid", -1))
	_check(holder_pid == pid, "holder pid matches spawned process: spawned=%d ready=%d" % [pid, holder_pid])
	if holder_pid != pid:
		_check(OS.kill(pid) == OK, "granted kill of spawned holder on pid mismatch returned OK")
		return
	_check(ready_info.get("locked", false) == true and ready_info.get("backend", "") == "flock", "holder acquired OS lock: " + str(ready_info))
	var lock_path := sdir.path_join(LOCK_NAME)
	var lock_ino := _inode_of(lock_path)
	_check(lock_ino != "" and FileAccess.file_exists(lock_path), "lock file exists while held (real inode)")
	# Main app (this process) tries to open while holder owns the OS lock → read-only, no writes.
	var opened := _json(str(bridge.store_open(sdir)))
	_check(opened.get("locked", true) == false and opened.get("read_only", false) == true, "second process read-only under active OS lock: " + str(opened))
	_check(str(opened.get("lock_error", "")).contains("OS 文件锁") or str(opened.get("lock_error", "")).contains("另一个"), "lock error explains active OS lock")
	_check(opened.get("entries", {}).get("seed", "") == "1", "read-only process can still view entries")
	var refused := _json(str(bridge.store_save('{"writer":"test"}')))
	_check(refused.get("ok", true) == false and refused.get("published", true) == false, "read-only process save refused")
	_check(_json(_read(sdir.path_join(SAVE_NAME))).get("entries", {}).get("seed", "") == "1", "holder main not modified by contender")
	_check(FileAccess.file_exists(lock_path), "active lock file not unlinked by contender")
	# Read-only session while another process holds the OS lock: dirty action
	# must be refused and rolled back with zero disk/marker changes.
	var ro_sess := _json(str(bridge.session_new(JSON.stringify(opened.get("entries", {})))))
	_check(ro_sess.get("ok", false) and bool(ro_sess.get("readOnly", false)), "contending process session is explicitly read-only")
	_check(_sact({"type": "open_plane", "planeId": "dart"}).get("ok", false), "read-only session navigation allowed")
	var ro_main_sha := _sha_of(sdir.path_join(SAVE_NAME))
	var ro_bak_sha := _sha_of(sdir.path_join(BACKUP_NAME))
	var ro_dirty := _sact({"type": "begin_fold"})
	_check(ro_dirty.get("ok", true) == false and bool(ro_dirty.get("invalidated", false)) and str(ro_dirty.get("error", "")).contains("只读"), "read-only session dirty action refused with rollback: " + str(ro_dirty.get("error", "")))
	_check(_sha_of(sdir.path_join(SAVE_NAME)) == ro_main_sha and _sha_of(sdir.path_join(BACKUP_NAME)) == ro_bak_sha and not FileAccess.file_exists(sdir.path_join("foldfly_save.pending.json")), "read-only dirty action rolled back with no disk/marker change")
	# Kill ONLY our verified spawned child PID (simulated crash): OS releases flock.
	var kill_rc := OS.kill(pid)
	_check(kill_rc == OK, "OS.kill(verified spawned holder pid) returned OK: " + str(kill_rc))
	var waited := 0
	while waited < 5000 and _pid_alive(pid):
		OS.delay_msec(20)
		waited += 20
	_check(not _pid_alive(pid), "holder process killed")
	_check(FileAccess.file_exists(lock_path) and _inode_of(lock_path) == lock_ino, "lock file remains after holder crash with same inode")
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
	# Wait boundedly for the holder process to exit and release the OS lock
	# (never rely on a fixed sleep; verify the same lock inode is re-acquired).
	var wait2 := 0
	while wait2 < 5000 and _pid_alive(pid2):
		OS.delay_msec(20)
		wait2 += 20
	var after2 := {}
	var lock_wait := 0
	while lock_wait < 5000:
		after2 = _json(str(bridge.store_open(sdir)))
		if after2.get("locked", false) == true:
			break
		bridge.store_close()
		OS.delay_msec(20)
		lock_wait += 20
	_check(_inode_of(lock_path) == lock_ino, "lock inode unchanged after holder clean exit")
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
	var entries_before := JSON.stringify(_json(str(bridge.session_storage())).get("entries", {}))
	_check(_is_hex64(disk_before) and entries_before != "{}" and state_before.contains("\"step\":1"), "txn baseline snapshot captured")
	# Real disk failure: make the directory read-only, then try a dirty action.
	_check(_set_mode(dir, "500"), "txn chmod 500 succeeded")
	var fail := _json(str(bridge.session_action('{"type":"fold_next"}')))
	_check(_set_mode(dir, "700"), "txn chmod 700 restored")
	_check(fail.get("ok", true) == false and fail.get("invalidated", false) == true, "dirty action fails + invalidates when save fails: " + str(fail))
	_check(str(fail.get("error", "")).contains("回滚"), "save failure error states rollback truthfully: " + str(fail.get("error", "")))
	_check(_sha_of(dir.path_join(SAVE_NAME)) == disk_before, "failed transaction left disk unchanged")
	var cur := _json(str(bridge.session_storage()))
	_check(cur.get("ok", false) == true, "session still readable after rollback")
	_check(JSON.stringify(cur.get("entries", {})) == entries_before, "failed transaction rolled back full session storage snapshot")
	# State restored: next successful action starts from the same step 1 state.
	var retry := _json(str(bridge.session_action('{"type":"fold_next"}')))
	var sb := _json(state_before)
	_check(retry.get("ok", false) and int(retry.get("state", {}).get("step", -1)) == int(sb.get("step", -1)) + 1 and str(retry.get("state", {}).get("planeId", "")) == str(sb.get("planeId", "")) and str(retry.get("state", {}).get("screen", "")) == str(sb.get("screen", "")), "retry after rollback applies from restored pre-failure state (step %d -> %d)" % [int(sb.get("step", -1)), int(retry.get("state", {}).get("step", -1))])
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
	var rev_before := str(thr.get("samplesRevision", ""))
	_check(rev_before != "", "throw revision captured")
	var settle := _json(str(bridge.session_action('{"type":"settle"}')))
	_check(settle.get("ok", false) and bool(settle.get("saved", false)) and int(settle.get("state", {}).get("history", []).size()) == 1, "settle saved history in same transaction")
	_check(rev_before != "" and settle.get("samplesRevision", "") == rev_before, "settle keeps same flight token for replay")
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
	# Alias case fields rejected IN A VALID SESSION CONTEXT with the specific
	# offending field named in the error (not a missing-session/no-context error).
	for spec in [['{"type":"open_plane","PlaneID":"dart"}', "PlaneID"], ['{"type":"set_throw","Angle":20}', "Angle"], ['{"type":"set_throw","trim":{"DihedralLeft":5}}', "DihedralLeft"]]:
		var vs := _json(str(bridge.session_new("{}")))
		_check(vs.get("ok", false) and vs.get("state", {}).get("screen", "") == "home", "fresh valid session context for alias rejection")
		var r := _json(str(bridge.session_action(str(spec[0]))))
		var err_text := str(r.get("error", ""))
		_check(r.get("ok", true) == false and bool(r.get("invalidated", false)) and err_text.contains("JSON 无效") and err_text.contains(str(spec[1])), "session action rejects alias field naming specific field (" + str(spec[1]) + "): " + err_text)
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
	var orig_bytes: PackedByteArray = bridge.samples_chunk(0, old_count, old_rev)
	var orig_mesh: Array = _mesh_buffers(str(fm.get("token", "")))
	_check(orig_bytes.size() == old_count * 14 * 8 and orig_mesh.size() == 4 and (orig_mesh[0] as PackedByteArray).size() == 58 * 24 and (orig_mesh[1] as PackedByteArray).size() == 58 * 24 and (orig_mesh[2] as PackedByteArray).size() > 0 and (orig_mesh[3] as PackedByteArray).size() > 0, "captured full original samples + flight mesh buffers")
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
	_check(bytes == orig_bytes, "replay_last re-emits byte-identical full sample buffer")
	var rows: PackedFloat64Array = bytes.to_float64_array()
	_check(rows.size() >= 14 and rows[0] == 0.0 and rows[2] == 1.5, "re-emitted sample row 0 real launch")
	var fm2 := _json(str(bridge.flight_mesh(new_rev)))
	_check(fm2.get("ok", false) and int(fm2.get("vertices", 0)) == 58 and bridge.mesh_vertices(str(fm2.get("token", ""))).size() == 58 * 24, "flight_mesh rebuilds exact mesh for re-emitted token")
	_check(_mesh_buffers(str(fm2.get("token", ""))) == orig_mesh, "flight_mesh rebuilds byte-identical vertices/normals/indices/faceIDs")
	# Settle after recovery records exactly one history row.
	var settle := _json(str(bridge.session_action('{"type":"settle"}')))
	_check(settle.get("ok", false) and int(settle.get("state", {}).get("history", []).size()) == 1, "settle after error recovery records once")
	bridge.store_close()

func _sha_text(t: String) -> String:
	var ctx := HashingContext.new()
	ctx.start(HashingContext.HASH_SHA256)
	ctx.update(t.to_utf8_buffer())
	return ctx.finish().hex_encode()

func _history_records(entries: Dictionary) -> Array:
	var raw := str(entries.get("foldfly-flight-history-v1-f6-a7", "{}"))
	var env := _json(raw)
	var recs = env.get("records", [])
	return recs if typeof(recs) == TYPE_ARRAY else []

# Stage 4 P0: structured persistence truth across Store → Session → bridge.
# Covers dir_sync warning (saved+confirmed), verify_final unconfirmed (adopt
# state, freeze writes, hashes/digests vs real disk), refused second write,
# rollback of a frozen dirty action, reload mismatch (evidence preserved),
# reload digest match (unlock), post-recovery save + backup rotation, duplicate
# settle and restart consistency.
func _test_persistence_truth_and_recovery(dir: String) -> void:
	DirAccess.make_dir_recursive_absolute(dir)
	var main_path := dir.path_join(SAVE_NAME)
	var bak_path := dir.path_join(BACKUP_NAME)
	var history_key := "foldfly-flight-history-v1-f6-a7"
	# Fault injection is gated: refused unless explicitly enabled.
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "")
	var o := _json(str(bridge.store_open(dir)))
	_check(o.get("locked", false), "p4 store open locked")
	var denied := _json(str(bridge.store_set_fault("dir_sync")))
	_check(denied.get("ok", true) == false and str(denied.get("error", "")).contains("未启用"), "store_set_fault refused without env gate: " + str(denied))
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "1")
	var s := _json(str(bridge.session_new("{}")))
	_check(s.get("ok", false), "p4 session created")
	_check(_json(str(bridge.session_action('{"type":"open_plane","planeId":"dart"}'))).get("ok", false), "p4 open_plane")
	_check(_json(str(bridge.session_action('{"type":"begin_fold"}'))).get("ok", false), "p4 begin_fold")
	# 1) dir_sync failure after publish but with confirmed read-back: saved + warning, not frozen.
	var main_before := _sha_of(main_path)
	_check(_json(str(bridge.store_set_fault("dir_sync"))).get("ok", false), "p4 arm dir_sync")
	var step := _json(str(bridge.session_action('{"type":"fold_next"}')))
	var sp: Dictionary = step.get("persistence", {})
	_check(step.get("ok", false) and bool(step.get("saved", false)) and int(step.get("state", {}).get("step", -1)) == 1, "dir_sync action saved and adopted")
	_check(sp.get("status", "") == "saved" and sp.get("ok", false) and sp.get("published", false) and sp.get("confirmed", false) and not bool(sp.get("frozen", false)), "dir_sync structured saved+confirmed: " + str(sp))
	_check(str(sp.get("warning", "")).contains("目录同步失败") and str(step.get("saveWarning", "")).contains("目录同步失败"), "dir_sync warning surfaced structurally and in legacy field")
	_check(not bool(step.get("persistFrozen", false)) and not bool(step.get("needsRecovery", false)) and not bool(sp.get("needs_recovery", false)), "dir_sync does not freeze")
	_check(_sha_of(main_path) != main_before, "dir_sync main actually updated")
	_check(_json(str(bridge.store_set_fault(""))).get("ok", false), "p4 clear fault")
	# Finish folding + launch + throw (throw is not dirty).
	var guard := 0
	var completed := false
	while guard < 20 and not completed:
		var nx := _json(str(bridge.session_action('{"type":"fold_next"}')))
		if not nx.get("ok", false):
			break
		completed = bool(nx.get("state", {}).get("foldComplete", false))
		guard += 1
	_check(completed, "p4 fold complete")
	_check(_json(str(bridge.session_action('{"type":"to_launch"}'))).get("ok", false), "p4 to_launch")
	_check(_json(str(bridge.session_action('{"type":"set_throw","angle":20,"speed":15}'))).get("ok", false), "p4 set_throw")
	var thr := _json(str(bridge.session_action('{"type":"throw"}')))
	_check(thr.get("ok", false) and str(thr.get("samplesRevision", "")) != "", "p4 throw active")
	var thr_rev := str(thr.get("samplesRevision", ""))
	var thr_bytes: PackedByteArray = bridge.samples_chunk(0, 76, thr_rev)
	var orig_fm := _json(str(bridge.flight_mesh(thr_rev)))
	var thr_mesh: Array = _mesh_buffers(str(orig_fm.get("token", "")))
	_check(orig_fm.get("ok", false) and thr_bytes.size() == 76 * 14 * 8 and thr_mesh.size() == 4 and (thr_mesh[0] as PackedByteArray).size() == 58 * 24, "p4 throw captured full samples + flight mesh buffers")
	var pre_settle_sha := _sha_of(main_path)
	_check(FileAccess.file_exists(bak_path), "p4 backup exists before settle")

	# 2) verify_final failure: published but unconfirmed; adopt state, freeze writes.
	_check(_json(str(bridge.store_set_fault("verify_final"))).get("ok", false), "p4 arm verify_final")
	var settle := _json(str(bridge.session_action('{"type":"settle"}')))
	var p: Dictionary = settle.get("persistence", {})
	var digest := str(p.get("entries_digest", ""))
	_check(_is_hex64(digest), "unconfirmed entries_digest is non-empty 64-hex: " + digest)
	_check(settle.get("ok", false) and str(settle.get("error", "")) == "", "unconfirmed settle is not reported as rollback error")
	_check(str(settle.get("state", {}).get("screen", "")) == "result" and int(settle.get("state", {}).get("history", []).size()) == 1, "unconfirmed settle adopted result+history")
	_check(settle.get("saved", true) == false and bool(settle.get("persistFrozen", false)) and bool(settle.get("needsRecovery", false)), "unconfirmed settle marks saved=false, frozen, needsRecovery")
	_check(p.get("status", "") == "unconfirmed" and p.get("published", false) and p.get("main_changed", false) and not p.get("confirmed", true) and p.get("needs_recovery", false) and p.get("frozen", false), "unconfirmed structured result: " + str(p))
	_check(str(p.get("error", "")).contains("回读") and str(settle.get("saveWarning", "")).contains("回读"), "unconfirmed error truthful about read-back")
	var main_sha := _sha_of(main_path)
	var bak_sha := _sha_of(bak_path)
	_check(_is_hex64(main_sha) and _is_hex64(bak_sha) and _is_hex64(str(p.get("main_sha256", ""))) and _is_hex64(str(p.get("backup_sha256", ""))), "unconfirmed file hashes are 64-hex")
	_check(main_sha == str(p.get("main_sha256", "")) and bak_sha == str(p.get("backup_sha256", "")), "unconfirmed result hashes match real disk")
	_check(bak_sha == pre_settle_sha, "backup rotated to previous valid generation (pre-settle main)")
	var disk_doc := _json(_read(main_path))
	var disk_entries: Dictionary = disk_doc.get("entries", {})
	_check(_history_records(disk_entries).size() == 1, "real disk main holds the published history record")
	_check(_history_records(_json(str(bridge.session_storage())).get("entries", {})).size() == 1, "in-memory session storage holds the same single record")
	_check(_json(str(bridge.store_set_fault(""))).get("ok", false), "p4 clear fault hook")
	var storage_before_freeze := JSON.stringify(_json(str(bridge.session_storage())).get("entries", {}))

	# 3) Second write attempts are refused while frozen; no auto-retry.
	var direct := _json(str(bridge.store_save('{"x":"1"}')))
	_check(direct.get("status", "") == "frozen" and direct.get("frozen", false) and direct.get("needs_recovery", false) and not direct.get("ok", true) and not direct.get("published", true), "direct store_save frozen refusal: " + str(direct))
	_check(str(direct.get("entries_digest", "")) == digest and _is_hex64(str(direct.get("entries_digest", ""))), "frozen direct refusal carries expected digest")
	_check(_sha_of(main_path) == main_sha and _sha_of(bak_path) == bak_sha, "frozen direct refusal left main+backup bytes unchanged")
	# Duplicate settle via replay_last: same flight token re-emitted, no new record, no save.
	var replay1 := _json(str(bridge.session_action('{"type":"replay_last"}')))
	_check(replay1.get("ok", false) and str(replay1.get("samplesRevision", "")) != "" and int(replay1.get("sampleCount", 0)) > 0, "replay_last while frozen re-emits authoritative samples")
	var replay1_rev := str(replay1.get("samplesRevision", ""))
	_check(bridge.samples_chunk(0, 76, replay1_rev) == thr_bytes, "replay while frozen re-emits byte-identical full sample buffer")
	var replay1_fm := _json(str(bridge.flight_mesh(replay1_rev)))
	_check(replay1_fm.get("ok", false) and _mesh_buffers(str(replay1_fm.get("token", ""))) == thr_mesh, "replay while frozen re-builds byte-identical flight mesh buffers")
	_check(bool(replay1.get("persistFrozen", false)) and (replay1.get("persistence", {}) as Dictionary).get("status", "") == "unconfirmed", "replay while frozen keeps structured frozen state")
	var settle_dup := _json(str(bridge.session_action('{"type":"settle"}')))
	_check(settle_dup.get("ok", false) and settle_dup.get("saved", true) == false and int(settle_dup.get("state", {}).get("history", []).size()) == 1, "duplicate settle adds no record and does not save")
	_check(_sha_of(main_path) == main_sha and _sha_of(bak_path) == bak_sha, "duplicate settle left disk unchanged")
	_check(JSON.stringify(_json(str(bridge.session_storage())).get("entries", {})) == storage_before_freeze, "duplicate settle kept full session storage snapshot identical")
	# A new flight while frozen: throw is non-dirty and allowed; settle is dirty → rejected and rolled back.
	var pa := _json(str(bridge.session_action('{"type":"play_again"}')))
	_check(pa.get("ok", false) and bool(pa.get("persistFrozen", false)) and (pa.get("persistence", {}) as Dictionary).get("status", "") == "unconfirmed", "play_again while frozen stays frozen")
	var thr2 := _json(str(bridge.session_action('{"type":"throw"}')))
	_check(thr2.get("ok", false) and str(thr2.get("state", {}).get("screen", "")) == "flight", "second throw while frozen active (non-dirty)")
	var thr2_rev := str(thr2.get("samplesRevision", ""))
	var thr2_bytes: PackedByteArray = bridge.samples_chunk(0, 76, thr2_rev)
	var thr2_fm := _json(str(bridge.flight_mesh(thr2_rev)))
	var thr2_mesh: Array = _mesh_buffers(str(thr2_fm.get("token", "")))
	_check(thr2_bytes.size() == 76 * 14 * 8 and thr2_mesh.size() == 4 and (thr2_mesh[0] as PackedByteArray).size() == 58 * 24, "second throw captured full samples + flight mesh buffers")
	var frozen := _json(str(bridge.session_action('{"type":"settle"}')))
	var fp: Dictionary = frozen.get("persistence", {})
	_check(frozen.get("ok", true) == false and frozen.get("invalidated", false) and str(frozen.get("error", "")).contains("冻结") and str(frozen.get("error", "")).contains("回滚"), "dirty settle while frozen rejected+rollback: " + str(frozen))
	_check(bool(frozen.get("persistFrozen", false)) and bool(frozen.get("needsRecovery", false)) and fp.get("status", "") == "frozen" and fp.get("frozen", false) and fp.get("needs_recovery", false), "frozen error carries structured persistence: " + str(fp))
	_check(_sha_of(main_path) == main_sha and _sha_of(bak_path) == bak_sha, "frozen settle left main+backup untouched")
	_check(_history_records(_json(str(bridge.session_storage())).get("entries", {})).size() == 1, "frozen settle rolled back in-memory storage to 1 record")
	_check(JSON.stringify(_json(str(bridge.session_storage())).get("entries", {})) == storage_before_freeze, "frozen settle rolled back full session storage snapshot")

	# 4) Reload mismatch: tampered but valid main keeps the freeze and preserves evidence.
	var orig_bytes := FileAccess.get_file_as_bytes(main_path)
	var tamper := '{"schema":1,"savedAt":"tamper","entries":{"x":"1"}}'
	_write(main_path, tamper)
	var bad_reload := _json(str(bridge.session_action('{"type":"reload_store"}')))
	var brp: Dictionary = bad_reload.get("persistence", {})
	_check(bad_reload.get("ok", true) == false and str(bad_reload.get("error", "")).contains("不一致"), "reload mismatch fails truthfully")
	_check(bool(bad_reload.get("persistFrozen", false)) and brp.get("status", "") == "unconfirmed" and brp.get("needs_recovery", false) and brp.get("frozen", false), "reload mismatch keeps structured freeze")
	_check(str(brp.get("error", "")).contains(digest), "mismatch error names expected digest")
	_check(_sha_of(main_path) == _sha_text(tamper) and _sha_of(bak_path) == bak_sha, "tamper evidence and backup preserved byte-identically")
	_check(_json(str(bridge.store_save('{"x":"2"}'))).get("status", "") == "frozen", "store still frozen after failed reload")
	# Restore the actually published main bytes; reload compares digest and unlocks.
	var fw := FileAccess.open(main_path, FileAccess.WRITE)
	fw.store_buffer(orig_bytes)
	fw.flush()
	fw.close()
	_check(_sha_of(main_path) == main_sha, "restored published main bytes match original hash")
	var good_reload := _json(str(bridge.session_action('{"type":"reload_store"}')))
	var grp: Dictionary = good_reload.get("persistence", {})
	_check(good_reload.get("ok", false) and not bool(good_reload.get("persistFrozen", false)) and not bool(good_reload.get("needsRecovery", false)), "reload digest match clears frozen")
	_check(grp.get("status", "") == "recovered" and grp.get("recovered", false) and grp.get("ok", false) and not bool(grp.get("needs_recovery", false)) and grp.get("entries_digest", "") == digest, "recovered structured result matches pending digest: " + str(grp))
	_check(str(good_reload.get("state", {}).get("notice", "")).contains("核对摘要一致") and str(good_reload.get("state", {}).get("noticeTone", "")) == "good", "recovery notice good")

	# 5) After recovery: replay the second flight, settle it → confirmed save (history 2), backup rotates.
	var replay2 := _json(str(bridge.session_action('{"type":"replay_last"}')))
	_check(replay2.get("ok", false) and str(replay2.get("samplesRevision", "")) != "" and int(replay2.get("sampleCount", 0)) > 0, "replay after recovery re-emits real samples")
	var replay2_rev := str(replay2.get("samplesRevision", ""))
	_check(bridge.samples_chunk(0, 76, replay2_rev) == thr2_bytes, "replay after recovery re-emits byte-identical full sample buffer")
	var replay2_fm := _json(str(bridge.flight_mesh(replay2_rev)))
	_check(replay2_fm.get("ok", false) and _mesh_buffers(str(replay2_fm.get("token", ""))) == thr2_mesh, "replay after recovery rebuilds byte-identical flight mesh buffers")
	var settle2 := _json(str(bridge.session_action('{"type":"settle"}')))
	var sp2: Dictionary = settle2.get("persistence", {})
	_check(settle2.get("ok", false) and bool(settle2.get("saved", false)) and int(settle2.get("state", {}).get("history", []).size()) == 2, "post-recovery settle saved with 2 records")
	_check(sp2.get("status", "") == "saved" and sp2.get("ok", false) and sp2.get("published", false) and sp2.get("confirmed", false) and not bool(sp2.get("frozen", false)), "post-recovery save structured saved+confirmed: " + str(sp2))
	var main2_sha := _sha_of(main_path)
	_check(_is_hex64(str(sp2.get("entries_digest", ""))) and str(sp2.get("main_sha256", "")) == main2_sha and str(sp2.get("backup_sha256", "")) == main_sha and _is_hex64(main2_sha), "post-recovery save digest+hashes match disk")
	_check(main2_sha != main_sha and _sha_of(bak_path) == main_sha, "post-recovery save rotated unconfirmed main into backup")
	var storage_after_rec := JSON.stringify(_json(str(bridge.session_storage())).get("entries", {}))
	var disk2: Dictionary = _json(_read(main_path)).get("entries", {})
	var recs2 := _history_records(disk2)
	_check(recs2.size() == 2 and str(recs2[0].get("id", "")) != str(recs2[1].get("id", "")), "disk main has 2 unique record ids")
	# Duplicate settle of the settled flight again: no new record, no save, disk unchanged.
	_check(_json(str(bridge.session_action('{"type":"replay_last"}'))).get("ok", false), "replay settled flight again")
	var settle_dup2 := _json(str(bridge.session_action('{"type":"settle"}')))
	_check(settle_dup2.get("ok", false) and settle_dup2.get("saved", true) == false and int(settle_dup2.get("state", {}).get("history", []).size()) == 2, "duplicate settle after recovery no record/no save")
	_check(_sha_of(main_path) == main2_sha and _sha_of(bak_path) == main_sha, "duplicate settle after recovery left main+backup unchanged")
	_check(JSON.stringify(_json(str(bridge.session_storage())).get("entries", {})) == storage_after_rec, "duplicate settle after recovery kept full session storage snapshot identical")

	# 6) Restart consistency: fresh store + session see exactly the 2 persisted records.
	bridge.store_close()
	_check(_sha_of(main_path) == main2_sha and _sha_of(bak_path) == main_sha, "restart disk main+backup full SHA match last confirmed writes")
	var o2 := _json(str(bridge.store_open(dir)))
	var entries2: Dictionary = o2.get("entries", {})
	var recs_restart := _history_records(entries2)
	_check(o2.get("ok", false) and o2.get("locked", false) and recs_restart.size() == 2, "restart loads 2 records")
	_check(str(recs_restart[0].get("id", "")) != str(recs_restart[1].get("id", "")), "restart records unique")
	_check(not entries2.has("x"), "refused/frozen direct saves never reached disk")
	var s2 := _json(str(bridge.session_new(JSON.stringify(entries2))))
	_check(s2.get("ok", false) and int(s2.get("state", {}).get("history", []).size()) == 2 and not bool(s2.get("persistFrozen", false)), "restarted session sees 2 records, not frozen")
	bridge.store_close()
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "")

# ---------------------------------------------------------------------------
# Stage 4 P1: daily challenge + PB through the Go session/bridge with a
# deterministic injected UTC clock.
# ---------------------------------------------------------------------------

func _sact(action: Dictionary) -> Dictionary:
	return _json(str(bridge.session_action(JSON.stringify(action))))

func _daily_set_clock(rfc: String) -> Dictionary:
	return _json(str(bridge.session_set_clock(rfc)))

func _daily_fold_to_launch(plane: String) -> void:
	var st := _sact({"type": "start_daily", "planeId": plane})
	_check(st.get("ok", false) and str(st.get("state", {}).get("screen", "")) == "paper", "daily start " + plane)
	_check(_sact({"type": "begin_fold"}).get("ok", false), "daily begin_fold")
	var done := false
	for i in 30:
		var nx := _sact({"type": "fold_next"})
		if not nx.get("ok", false):
			break
		if bool(nx.get("state", {}).get("foldComplete", false)):
			done = true
			break
	_check(done, "daily fold complete")
	var tl := _sact({"type": "to_launch"})
	_check(tl.get("ok", false) and str(tl.get("state", {}).get("screen", "")) == "launch", "daily to_launch")

func _daily_throw_settle(angle: float, speed: float) -> Dictionary:
	var st := _sact({"type": "set_throw", "angle": angle, "speed": speed})
	_check(st.get("ok", false), "daily set_throw %.0f/%.0f" % [angle, speed])
	var th := _sact({"type": "throw"})
	_check(th.get("ok", false) and str(th.get("state", {}).get("screen", "")) == "flight", "daily throw")
	return _sact({"type": "settle"})

func _daily_pb_keys(entries: Dictionary, date: String) -> Dictionary:
	return {
		"key": "foldfly-daily-best-" + date,
		"value": str(entries.get("foldfly-daily-best-" + date, "")),
	}

func _test_daily_challenge_bridge(dir: String) -> void:
	DirAccess.make_dir_recursive_absolute(dir)
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "1")
	var main_path := dir.path_join(SAVE_NAME)
	var hist_key := "foldfly-flight-history-v1-f6-a7"
	# Gate: clock injection refused without the test env; enabled via libc getenv.
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "")
	var s0 := _json(str(bridge.store_open(dir)))
	_check(s0.get("locked", false), "daily store open locked")
	# Seed corrupt daily PB + an older corrupt archive + old daily best for another day.
	var seed_entries := '{"foldfly-daily-best-2026-12-26":"bad-record!","foldfly-daily-best-2026-12-26.corrupt":"older-corrupt","foldfly-daily-best-2026-12-24":"2.0000"}'
	var s := _json(str(bridge.session_new(seed_entries)))
	_check(s.get("ok", false), "daily seeded session")
	var denied := _json(str(bridge.session_set_clock("2026-12-26T10:00:00Z")))
	_check(denied.get("ok", true) == false and str(denied.get("error", "")).contains("未启用"), "session clock injection refused without gate: " + str(denied))
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "1")
	_check(_daily_set_clock("2026-12-26T10:00:00Z").get("ok", false), "daily clock set 2026-12-26")

	# --- Event 1: distance, higher is better, corrupt PB archived. ---
	var od := _sact({"type": "open_daily"})
	var offer: Dictionary = od.get("state", {}).get("dailyOffer", {})
	_check(od.get("ok", false) and str(od.get("state", {}).get("screen", "")) == "daily", "open_daily shows daily screen")
	_check(str(offer.get("date", "")) == "2026-12-26" and str(offer.get("event", "")) == "distance" and str(offer.get("eventName", "")) == "距离赛", "distance day offer from Go: " + str(offer.get("event", "")))
	_check(int(offer.get("seed", 0)) == 283313739 and float(offer.get("windHead", 0.0)) == 3.0 and float(offer.get("windCross", 0.0)) == -2.0, "distance day seed/wind frozen from Go")
	_check(str(offer.get("windText", "")) == "顺风 3.0 m/s · 左侧风 2.0 m/s" and str(offer.get("unit", "")) == "m" and not bool(offer.get("lowerBetter", true)), "distance day Go display/unit/direction")
	_check(str(offer.get("targetText", "")).contains("88.31") and str(offer.get("ruleText", "")).contains("距离越远越好"), "distance day target/rule text from Go")
	_check(bool(offer.get("bestCorrupt", false)) and not bool(offer.get("bestPresent", true)) and str(offer.get("bestCorruptRaw", "")) == "bad-record!" and str(offer.get("bestDisplay", "")).contains("损坏"), "corrupt daily best surfaced read-only: " + str(offer.get("bestDisplay", "")))
	_daily_fold_to_launch("dart")
	var la := _sact({"type": "set_throw", "wind": 1.0})
	_check(la.get("ok", true) == false and str(la.get("error", "")).contains("冻结"), "daily wind change rejected by Go")
	var lc := _sact({"type": "set_throw", "crosswind": 0.0})
	_check(lc.get("ok", true) == false and str(lc.get("error", "")).contains("冻结"), "daily crosswind change rejected by Go")
	# throw/angle/speed allowed with frozen wind.
	var r1 := _daily_throw_settle(20.0, 15.0)
	var d1: Dictionary = r1.get("state", {}).get("dailyRun", {})
	var res1: Dictionary = d1.get("result", {})
	_check(r1.get("ok", false) and bool(r1.get("saved", false)) and bool(res1.get("scored", false)) and bool(res1.get("newBest", false)), "distance first flight scored as new best")
	_check(str(res1.get("date", "")) == "2026-12-26" and str(res1.get("event", "")) == "distance" and str(res1.get("unit", "")) == "m", "distance result metadata from Go")
	_check(str(res1.get("scoreDisplay", "")) == "22.3245 m" and str(res1.get("bestDisplay", "")) == "22.3245 m", "distance score matches Go kernel: " + str(res1.get("scoreDisplay", "")))
	_check(str(res1.get("corruptArchivedKey", "")) == "foldfly-daily-best-2026-12-26.corrupt.1" and str(res1.get("message", "")).contains("已另存"), "corrupt PB archived to free side key")
	var entries: Dictionary = _json(str(bridge.session_storage())).get("entries", {})
	_check(str(entries.get("foldfly-daily-best-2026-12-26", "")) == "22.3245", "distance PB stored four decimals")
	_check(str(entries.get("foldfly-daily-best-2026-12-26.corrupt", "")) == "older-corrupt" and str(entries.get("foldfly-daily-best-2026-12-26.corrupt.1", "")) == "bad-record!", "corrupt raw + older archive preserved byte-for-byte")
	_check(str(entries.get("foldfly-daily-best-2026-12-24", "")) == "2.0000", "unrelated old daily best untouched")
	_check(int(r1.get("state", {}).get("history", []).size()) == 1 and str(r1.get("state", {}).get("history", [])[0].get("dailyDate", "")) == "2026-12-26", "daily history metadata saved")
	# Worse attempt: lower speed → less distance; no PB update, history grows, one save.
	var pa := _sact({"type": "play_again"})
	_check(pa.get("ok", false) and str(pa.get("state", {}).get("screen", "")) == "launch" and str(pa.get("state", {}).get("dailyRun", {}).get("date", "")) == "2026-12-26", "play_again keeps frozen daily run")
	var r2 := _daily_throw_settle(20.0, 10.0)
	var res2: Dictionary = r2.get("state", {}).get("dailyRun", {}).get("result", {})
	_check(r2.get("ok", false) and bool(res2.get("scored", false)) and not bool(res2.get("newBest", true)) and str(res2.get("scoreDisplay", "")) == "13.5078 m" and float(res2.get("bestValue", 0.0)) == 22.3245, "worse distance flight does not beat best")
	_check(int(r2.get("state", {}).get("history", []).size()) == 2 and str(r2.get("persistence", {}).get("status", "")) == "saved", "worse attempt appends history with atomic saved persistence")
	_check(_json(str(bridge.session_storage())).get("entries", {}).get("foldfly-daily-best-2026-12-26", "") == "22.3245", "worse attempt kept PB raw")
	# Better attempt: higher speed → farther; PB updates, history appended in same save, backup rotates.
	var sha_before_better := _sha_of(main_path)
	_sact({"type": "play_again"})
	var r3 := _daily_throw_settle(20.0, 20.0)
	var res3: Dictionary = r3.get("state", {}).get("dailyRun", {}).get("result", {})
	_check(r3.get("ok", false) and bool(res3.get("scored", false)) and bool(res3.get("newBest", false)) and str(res3.get("scoreDisplay", "")) == "26.4596 m" and str(res3.get("bestDisplay", "")) == "26.4596 m", "better distance flight updates best")
	_check(int(r3.get("state", {}).get("history", []).size()) == 3 and bool(r3.get("saved", false)) and _sha_of(main_path) != sha_before_better, "better attempt saved")
	_check(_json(str(bridge.session_storage())).get("entries", {}).get("foldfly-daily-best-2026-12-26", "") == "26.4596", "PB updated to better distance")
	_check(_sha_of(bak_path_for(main_path)) == sha_before_better, "backup holds previous confirmed generation")
	# Duplicate settle: replay_last + settle → no new record, no save, disk unchanged.
	var sha_after_better := _sha_of(main_path)
	var rp := _sact({"type": "replay_last"})
	_check(rp.get("ok", false) and str(rp.get("samplesRevision", "")) != "", "replay last daily flight re-emits samples")
	var bak_after_better := _sha_of(bak_path_for(main_path))
	_check(_is_hex64(sha_after_better) and _is_hex64(bak_after_better), "daily better-save disk hashes are 64-hex")
	var snap_after_better := JSON.stringify(_json(str(bridge.session_storage())).get("entries", {}))
	var rdu := _sact({"type": "settle"})
	_check(rdu.get("ok", false) and rdu.get("saved", true) == false and int(rdu.get("state", {}).get("history", []).size()) == 3 and _sha_of(main_path) == sha_after_better, "duplicate daily settle writes nothing")
	_check(_sha_of(bak_path_for(main_path)) == bak_after_better and JSON.stringify(_json(str(bridge.session_storage())).get("entries", {})) == snap_after_better, "duplicate daily settle left backup SHA + full snapshot unchanged")
	# --- Event 2: accuracy (lower is better), 2026-12-25. ---
	_check(_daily_set_clock("2026-12-25T10:00:00Z").get("ok", false), "daily clock set 2026-12-25")
	var od2 := _sact({"type": "open_daily"})
	var offer2: Dictionary = od2.get("state", {}).get("dailyOffer", {})
	_check(str(offer2.get("date", "")) == "2026-12-25" and str(offer2.get("event", "")) == "accuracy" and float(offer2.get("targetLine", 0.0)) == 22.0 and bool(offer2.get("lowerBetter", false)), "accuracy day offer: target 22, lower better")
	_check(str(offer2.get("windText", "")) == "顺风 2.0 m/s · 左侧风 2.0 m/s" and str(offer2.get("targetText", "")).contains("目标线 22 m"), "accuracy day wind/target text")
	_check(str(offer2.get("bestDisplay", "")) == "暂无纪录" and (od2.get("state", {}) as Dictionary).get("dailyRun", {}).is_empty(), "accuracy day has fresh PB and no active old run")
	_daily_fold_to_launch("dart")
	var a1 := _daily_throw_settle(20.0, 15.0)
	var ares1: Dictionary = a1.get("state", {}).get("dailyRun", {}).get("result", {})
	_check(a1.get("ok", false) and bool(ares1.get("newBest", false)) and str(ares1.get("scoreDisplay", "")) == "2.4178 m", "accuracy first flight best (lower): " + str(ares1.get("scoreDisplay", "")))
	_sact({"type": "play_again"})
	var a2 := _daily_throw_settle(20.0, 10.0)
	var ares2: Dictionary = a2.get("state", {}).get("dailyRun", {}).get("result", {})
	_check(a2.get("ok", false) and bool(ares2.get("scored", false)) and not bool(ares2.get("newBest", true)) and str(ares2.get("scoreDisplay", "")) == "10.1932 m" and float(ares2.get("bestValue", 0.0)) == 2.4178, "accuracy larger miss does not beat best")
	_sact({"type": "play_again"})
	var a3 := _daily_throw_settle(20.0, 20.0)
	var ares3: Dictionary = a3.get("state", {}).get("dailyRun", {}).get("result", {})
	_check(a3.get("ok", false) and bool(ares3.get("newBest", false)) and str(ares3.get("scoreDisplay", "")) == "1.1624 m" and str(ares3.get("bestDisplay", "")) == "1.1624 m", "accuracy smaller miss updates best")
	_check(_json(str(bridge.session_storage())).get("entries", {}).get("foldfly-daily-best-2026-12-25", "") == "1.1624", "accuracy PB stored lower value")
	# --- Event 3: duration (higher is better), 2026-12-24, with real persistence failure rollback. ---
	_check(_daily_set_clock("2026-12-24T10:00:00Z").get("ok", false), "daily clock set 2026-12-24")
	var od3 := _sact({"type": "open_daily"})
	var offer3: Dictionary = od3.get("state", {}).get("dailyOffer", {})
	_check(str(offer3.get("event", "")) == "duration" and str(offer3.get("unit", "")) == "s", "duration day offer")
	_check(str(offer3.get("bestDisplay", "")) == "2.0000 s" and str(offer3.get("bestRaw", "")) == "2.0000", "pre-existing old daily best loaded without migration")
	_daily_fold_to_launch("dart")
	_check(_sact({"type": "set_throw", "angle": 20.0, "speed": 15.0}).get("ok", false), "duration throw params")
	_check(_sact({"type": "throw"}).get("ok", false), "duration throw active")
	var disk_before_fail := _sha_of(main_path)
	var bak_before_fail := _sha_of(bak_path_for(main_path))
	var entries_before_fail := JSON.stringify(_json(str(bridge.session_storage())).get("entries", {}))
	_check(_is_hex64(disk_before_fail) and _is_hex64(bak_before_fail), "daily pre-failure main+backup hashes are 64-hex")
	_check(_set_mode(dir, "500"), "daily chmod 500 succeeded")
	var settle_fail := _sact({"type": "settle"})
	_check(_set_mode(dir, "700"), "daily chmod 700 restored")
	_check(settle_fail.get("ok", true) == false and settle_fail.get("invalidated", false) and str(settle_fail.get("error", "")).contains("回滚") and str(settle_fail.get("persistence", {}).get("status", "")) == "failed", "daily settle disk failure rolled back with structured failed persistence")
	_check(_sha_of(main_path) == disk_before_fail and _sha_of(bak_path_for(main_path)) == bak_before_fail, "failed daily settle left main+backup unchanged (full SHA)")
	var snap_fail: Dictionary = _json(str(bridge.session_storage())).get("entries", {})
	_check(int(_history_records(snap_fail).size()) == 6 and str(snap_fail.get("foldfly-daily-best-2026-12-24", "")) == "2.0000", "failed daily settle rolled back PB + history atomically (old PB intact)")
	_check(JSON.stringify(snap_fail) == entries_before_fail, "failed daily settle rolled back full session storage snapshot")
	var retry := _json(str(bridge.session_action('{"type":"settle"}')))
	var retry_res: Dictionary = retry.get("state", {}).get("dailyRun", {}).get("result", {})
	_check(retry.get("ok", false) and bool(retry.get("saved", false)) and bool(retry_res.get("newBest", false)) and str(retry_res.get("scoreDisplay", "")) == "3.0445 s", "daily settle retry succeeds after disk restored and beats old PB")
	var entries_after: Dictionary = _json(str(bridge.session_storage())).get("entries", {})
	_check(_history_records(entries_after).size() == 7 and str(entries_after.get("foldfly-daily-best-2026-12-24", "")) == "3.0445", "retry saved history + PB together")
	var retryp: Dictionary = retry.get("persistence", {})
	var retry_main_sha := _sha_of(main_path)
	var retry_bak_sha := _sha_of(bak_path_for(main_path))
	_check(_is_hex64(str(retryp.get("entries_digest", ""))) and str(retryp.get("main_sha256", "")) == retry_main_sha and str(retryp.get("backup_sha256", "")) == disk_before_fail and retry_main_sha != disk_before_fail and retry_bak_sha == disk_before_fail, "daily retry persistence digest+main/backup SHA match disk and rotated backup")
	_check(_json(_read(main_path)).get("entries", {}).get("foldfly-daily-best-2026-12-24", "") == "3.0445" and int(_history_records(_json(_read(main_path)).get("entries", {})).size()) == 7, "daily retry disk main holds PB + 7 history records")
	# Worse duration flight (2.7551 s) does not beat 3.0445 s; better (3.9326 s) updates PB.
	_sact({"type": "play_again"})
	var dw := _daily_throw_settle(20.0, 10.0)
	var dw_res: Dictionary = dw.get("state", {}).get("dailyRun", {}).get("result", {})
	_check(dw.get("ok", false) and bool(dw_res.get("scored", false)) and not bool(dw_res.get("newBest", true)) and str(dw_res.get("scoreDisplay", "")) == "2.7551 s" and _json(str(bridge.session_storage())).get("entries", {}).get("foldfly-daily-best-2026-12-24", "") == "3.0445", "worse duration flight keeps best")
	_sact({"type": "play_again"})
	var db := _daily_throw_settle(45.0, 25.0)
	var db_res: Dictionary = db.get("state", {}).get("dailyRun", {}).get("result", {})
	_check(db.get("ok", false) and bool(db_res.get("newBest", false)) and str(db_res.get("scoreDisplay", "")) == "3.9326 s" and _json(str(bridge.session_storage())).get("entries", {}).get("foldfly-daily-best-2026-12-24", "") == "3.9326", "better duration flight updates best")
	_check(int(db.get("state", {}).get("history", []).size()) == 9, "nine daily history records after duration attempts")
	# --- Cross-midnight run: 2026-12-31 23:59:50 → settle 2027-01-01 00:00:10 ---
	_check(_daily_set_clock("2026-12-31T23:59:50Z").get("ok", false), "daily clock set 2026-12-31 23:59:50")
	var od4 := _sact({"type": "open_daily"})
	var offer4: Dictionary = od4.get("state", {}).get("dailyOffer", {})
	_check(str(offer4.get("date", "")) == "2026-12-31" and str(offer4.get("event", "")) == "accuracy" and float(offer4.get("targetLine", 0.0)) == 11.0, "cross-midnight offer accuracy target 11")
	_daily_fold_to_launch("dart")
	_check(_sact({"type": "set_throw", "angle": 20.0, "speed": 15.0}).get("ok", false) and _sact({"type": "throw"}).get("ok", false), "cross-midnight throw active")
	# Cancel a flight before settle: writes nothing, daily run stays active.
	var hist_before_cancel := _history_records(_json(str(bridge.session_storage())).get("entries", {})).size()
	var disk_before_cancel := _sha_of(main_path)
	_check(_sact({"type": "cancel_flight"}).get("ok", false), "cancel daily flight")
	_check(_history_records(_json(str(bridge.session_storage())).get("entries", {})).size() == hist_before_cancel and _sha_of(main_path) == disk_before_cancel and str(_json(str(bridge.session_storage())).get("entries", {}).get("foldfly-daily-best-2026-12-31", "")) == "", "cancelled daily flight wrote nothing")
	_check(_sact({"type": "throw"}).get("ok", false), "re-throw after cancel")
	_check(_daily_set_clock("2027-01-01T00:00:10Z").get("ok", false), "clock crosses UTC midnight")
	var cm := _sact({"type": "settle"})
	var cmres: Dictionary = cm.get("state", {}).get("dailyRun", {}).get("result", {})
	_check(cm.get("ok", false) and bool(cmres.get("scored", false)) and str(cmres.get("date", "")) == "2026-12-31" and str(cmres.get("event", "")) == "accuracy", "cross-midnight settle credited to start date 2026-12-31")
	_check(str(cm.get("state", {}).get("dailyRun", {}).get("date", "")) == "2026-12-31", "frozen daily run date stays 2026-12-31 after midnight")
	var entries_cm: Dictionary = _json(str(bridge.session_storage())).get("entries", {})
	_check(str(entries_cm.get("foldfly-daily-best-2026-12-31", "")) != "" and not entries_cm.has("foldfly-daily-best-2027-01-01"), "cross-midnight PB written under start-date key only")
	_check(str(cm.get("state", {}).get("history", [])[0].get("dailyDate", "")) == "2026-12-31", "cross-midnight history tagged with start date")
	# Next-day switch: open_daily shows 2027-01-01 duration, old best preserved.
	var od5 := _sact({"type": "open_daily"})
	var offer5: Dictionary = od5.get("state", {}).get("dailyOffer", {})
	_check(str(offer5.get("date", "")) == "2027-01-01" and str(offer5.get("event", "")) == "duration" and not bool(offer5.get("bestPresent", true)) and str(offer5.get("windText", "")) == "无顺逆风 · 左侧风 0.5 m/s", "next-day switch offer: " + str(offer5.get("date", "")) + " " + str(offer5.get("windText", "")))
	_check(_json(str(bridge.session_storage())).get("entries", {}).get("foldfly-daily-best-2026-12-31", "") != "", "next-day switch kept prior day's PB")
	# --- Restart: close store, reopen from disk; PB keys + daily history preserved. ---
	var final_main_sha := _sha_of(main_path)
	var final_bak_sha := _sha_of(bak_path_for(main_path))
	_check(_is_hex64(final_main_sha) and _is_hex64(final_bak_sha) and final_main_sha != final_bak_sha, "daily final main+backup disk hashes are distinct 64-hex")
	bridge.store_close()
	var o2 := _json(str(bridge.store_open(dir)))
	_check(_sha_of(main_path) == final_main_sha and _sha_of(bak_path_for(main_path)) == final_bak_sha, "daily reopen left disk main+backup bytes unchanged")
	var disk_entries: Dictionary = o2.get("entries", {})
	_check(str(disk_entries.get("foldfly-daily-best-2026-12-26", "")) == "26.4596" and str(disk_entries.get("foldfly-daily-best-2026-12-25", "")) == "1.1624" and str(disk_entries.get("foldfly-daily-best-2026-12-24", "")) == "3.9326" and str(disk_entries.get("foldfly-daily-best-2026-12-31", "")) != "" and str(disk_entries.get("foldfly-daily-best-2026-12-26.corrupt.1", "")) == "bad-record!", "restart disk preserves daily PBs + corrupt archive")
	var recs_disk := _history_records(disk_entries)
	_check(recs_disk.size() == 10 and str(recs_disk[0].get("dailyDate", "")) == "2026-12-31" and str(recs_disk[9].get("dailyDate", "")) == "2026-12-26", "restart disk preserves 10 daily-tagged history records")
	var s2 := _json(str(bridge.session_new(JSON.stringify(disk_entries))))
	_check(s2.get("ok", false) and int(s2.get("state", {}).get("history", []).size()) == 10, "restarted session loads 10 daily history records")
	_check(_daily_set_clock("2026-12-26T12:00:00Z").get("ok", false), "restart clock set")
	var od6 := _sact({"type": "open_daily"})
	var offer6: Dictionary = od6.get("state", {}).get("dailyOffer", {})
	_check(str(offer6.get("bestDisplay", "")) == "26.4596 m" and str(offer6.get("date", "")) == "2026-12-26", "restarted daily card reads persisted PB")
	bridge.store_close()
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "")

func bak_path_for(main_path: String) -> String:
	return main_path + ".bak"

# Stage 5 P0: real post_publish corruption at bridge/Store level (not just a
# verify_final error). The Store must detect the actual corrupt bytes, adopt
# the applied state, freeze writes, preserve main evidence + previous backup,
# never auto-retry, and refuse reload until exact bytes are restored.
func _test_post_publish_corruption_bridge(dir: String) -> void:
	DirAccess.make_dir_recursive_absolute(dir)
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "1")
	var main_path := dir.path_join(SAVE_NAME)
	var bak_path := dir.path_join(BACKUP_NAME)
	var o := _json(str(bridge.store_open(dir)))
	_check(o.get("locked", false), "post_publish store open locked")
	var s := _json(str(bridge.session_new("{}")))
	_check(s.get("ok", false), "post_publish session created")
	# Two normal saves so both main and a valid one-generation backup exist.
	_check(_sact({"type": "open_plane", "planeId": "dart"}).get("ok", false), "post_publish open_plane")
	_check(_sact({"type": "begin_fold"}).get("ok", false), "post_publish begin_fold")
	var step1 := _sact({"type": "fold_next"})
	_check(step1.get("ok", false) and bool(step1.get("saved", false)), "post_publish setup save")
	var pre_main_sha := _sha_of(main_path)
	var pre_bak_sha := _sha_of(bak_path)
	_check(FileAccess.file_exists(main_path) and FileAccess.file_exists(bak_path), "post_publish setup files exist")
	_check(_json(str(bridge.store_set_fault("post_publish_corrupt"))).get("ok", false), "post_publish arm corrupt hook")
	var out := _sact({"type": "fold_next"})
	var p: Dictionary = out.get("persistence", {})
	var corrupt_raw := _read(main_path)
	_check(out.get("ok", false) and out.get("saved", true) == false and bool(out.get("persistFrozen", false)) and bool(out.get("needsRecovery", false)), "post_publish corrupt publish adopts state and freezes")
	_check(int(out.get("state", {}).get("step", -1)) == 2 and bool(out.get("state", {}).get("hasNext", false)), "post_publish corrupt state adopted step 2")
	_check(p.get("status", "") == "unconfirmed" and p.get("published", false) and p.get("main_changed", false) and not p.get("confirmed", true) and p.get("needs_recovery", false) and p.get("frozen", false), "post_publish structured unconfirmed: " + str(p))
	_check(str(p.get("error", "")).contains("回读") and (str(p.get("error", "")).contains("解析") or str(p.get("error", "")).contains("字节")), "post_publish error reflects real corrupted read-back: " + str(p.get("error", "")))
	_check(corrupt_raw == "{corrupted-by-post_publish-hook", "post_publish main really corrupted on disk: " + corrupt_raw)
	_check(str(p.get("main_sha256", "")) == _sha_of(main_path) and str(p.get("backup_sha256", "")) == pre_main_sha, "post_publish hashes match real disk")
	_check(_sha_of(bak_path) == pre_main_sha and pre_bak_sha != pre_main_sha, "post_publish backup rotated to previous valid main")
	_check(str(p.get("entries_digest", "")) != "", "post_publish expected entries digest present")
	# Second dirty write is refused without touching main/backup or retrying.
	_check(_json(str(bridge.store_set_fault(""))).get("ok", false), "post_publish clear hook")
	var frozen := _sact({"type": "fold_next"})
	_check(frozen.get("ok", true) == false and str(frozen.get("error", "")).contains("冻结") and bool(frozen.get("persistFrozen", false)), "post_publish frozen dirty action rejected: " + str(frozen.get("error", "")))
	_check(str(frozen.get("persistence", {}).get("status", "")) == "frozen", "post_publish frozen rejection structured")
	_check(_read(main_path) == corrupt_raw and _sha_of(bak_path) == pre_main_sha, "post_publish frozen rejection left evidence+backup untouched")
	var direct := _json(str(bridge.store_save('{"x":"1"}')))
	_check(direct.get("status", "") == "frozen" and direct.get("frozen", false), "post_publish direct store_save frozen")
	# Reload against corrupt main fails and preserves evidence.
	var bad := _sact({"type": "reload_store"})
	_check(bad.get("ok", true) == false and bool(bad.get("persistFrozen", false)) and str(bad.get("persistence", {}).get("status", "")) == "unconfirmed", "post_publish reload with corrupt main keeps freeze")
	_check(_read(main_path) == corrupt_raw and _sha_of(bak_path) == pre_main_sha, "post_publish failed reload preserved corrupt main + backup")
	# Restart: the durable pending marker survives Close/reopen, so the next
	# process stays conservatively frozen (no silent overwrite of evidence).
	bridge.store_close()
	_check(FileAccess.file_exists(dir.path_join("foldfly_save.pending.json")), "post_publish durable pending marker exists on disk")
	var o2 := _json(str(bridge.store_open(dir)))
	var entries2: Dictionary = o2.get("entries", {})
	_check(o2.get("ok", false) and bool(o2.get("corrupt_main", false)) and bool(o2.get("recovered", false)), "post_publish restart falls back to backup with corrupt_main flag: " + str(o2.get("notice", "")))
	_check(bool(o2.get("frozen", false)) and bool(o2.get("needs_recovery", false)) and str(o2.get("pending_state", "")) == "needs_decision" and str(o2.get("pending_digest", "")) != "", "post_publish restart Load reports frozen pending needs_decision: " + str(o2))
	_check(str(entries2.get("foldfly-workshop-draft-v1", "")) != "" and _read(main_path) == corrupt_raw and _sha_of(bak_path) == pre_main_sha, "post_publish restart preserved corrupt main raw bytes + backup")
	var s2 := _json(str(bridge.session_new(JSON.stringify(entries2))))
	_check(s2.get("ok", false) and bool(s2.get("persistFrozen", false)) and bool(s2.get("needsRecovery", false)) and str(s2.get("persistence", {}).get("status", "")) == "frozen" and str(s2.get("saveWarning", "")).contains("冻结"), "restarted session starts write-frozen from durable marker: " + str(s2.get("persistence", {})))
	var nav2 := _sact({"type": "open_plane", "planeId": "dart"})
	_check(nav2.get("ok", false) and bool(nav2.get("persistFrozen", false)), "restarted frozen session allows read-only navigation to paper screen")
	var frozen2 := _sact({"type": "begin_fold"})
	_check(frozen2.get("ok", true) == false and str(frozen2.get("error", "")).contains("冻结") and bool(frozen2.get("persistFrozen", false)), "restarted frozen session refuses dirty action")
	_check(_read(main_path) == corrupt_raw and _sha_of(bak_path) == pre_main_sha, "restarted frozen refusal left evidence+backup untouched")
	var reload2 := _sact({"type": "reload_store"})
	_check(reload2.get("ok", true) == false and bool(reload2.get("persistFrozen", false)) and str(reload2.get("persistence", {}).get("status", "")) == "unconfirmed", "restarted reload against corrupt main keeps freeze")
	var acc2 := _sact({"type": "accept_store"})
	_check(acc2.get("ok", true) == false and str(acc2.get("error", "")).contains("解析") and bool(acc2.get("persistFrozen", false)), "accept current refuses corrupt main and stays frozen: " + str(acc2.get("error", "")))
	_check(_read(main_path) == corrupt_raw and FileAccess.file_exists(dir.path_join("foldfly_save.pending.json")), "refused accept kept corrupt main + marker")
	var rest := _sact({"type": "restore_backup_store"})
	var restp: Dictionary = rest.get("persistence", {})
	_check(rest.get("ok", false) and not bool(rest.get("persistFrozen", false)) and restp.get("status", "") == "recovered" and restp.get("recovered", false), "restore backup unlocks frozen session: " + str(restp))
	_check(str(rest.get("state", {}).get("screen", "")) == "home" and str(rest.get("state", {}).get("notice", "")).contains("恢复已验证备份"), "restore backup reloads session to home with notice")
	_check(_sha_of(main_path) == pre_main_sha and _sha_of(bak_path) == pre_main_sha, "restore backup made main equal verified backup, backup unchanged")
	_check(not FileAccess.file_exists(dir.path_join("foldfly_save.pending.json")), "restore backup cleared durable marker")
	var conflict_found := false
	var resolved_found := false
	var d2 := DirAccess.open(dir)
	d2.list_dir_begin()
	var fn := d2.get_next()
	while fn != "":
		if fn.begins_with("foldfly_save.conflict-"):
			if _read(dir.path_join(fn)) == corrupt_raw:
				conflict_found = true
		if fn.begins_with("foldfly_save.pending-restored-"):
			resolved_found = true
		fn = d2.get_next()
	d2.list_dir_end()
	_check(conflict_found and resolved_found, "restore backup archived corrupt main conflict + resolved marker evidence")
	_check(_sact({"type": "open_plane", "planeId": "dart"}).get("ok", false), "open plane after restore")
	var after_restore := _sact({"type": "begin_fold"})
	_check(after_restore.get("ok", false) and bool(after_restore.get("saved", false)) and not bool(after_restore.get("persistFrozen", false)), "save works again after explicit restore backup")
	_check(_sha_of(main_path) != pre_main_sha and _sha_of(bak_path) == pre_main_sha, "post-restore save rotated restored main into backup")
	bridge.store_close()
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "")


# Stage 5 supplement (bridge): external valid-but-different overwrite after a
# pending publish survives restart frozen; explicit AcceptCurrent accepts the
# validated external main, archives the marker, and keeps main/backup bytes.
func _test_pending_marker_external_accept_bridge(dir: String) -> void:
	DirAccess.make_dir_recursive_absolute(dir)
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "1")
	var main_path := dir.path_join(SAVE_NAME)
	var bak_path := dir.path_join(BACKUP_NAME)
	var o := _json(str(bridge.store_open(dir)))
	_check(o.get("locked", false), "external accept store open")
	var s := _json(str(bridge.session_new("{}")))
	_check(s.get("ok", false), "external accept session")
	_check(_sact({"type": "open_plane", "planeId": "dart"}).get("ok", false), "external accept open_plane")
	_check(_sact({"type": "begin_fold"}).get("ok", false), "external accept begin_fold")
	_check(_sact({"type": "fold_next"}).get("ok", false), "external accept setup save")
	_check(_json(str(bridge.store_set_fault("post_publish_corrupt"))).get("ok", false), "external accept arm corrupt")
	var un := _sact({"type": "fold_next"})
	_check(un.get("ok", false) and bool(un.get("persistFrozen", false)), "external accept unconfirmed frozen")
	var bak_after_corrupt := _sha_of(bak_path)
	_check(_json(str(bridge.store_set_fault(""))).get("ok", false), "external accept clear hook")
	bridge.store_close()
	var external := '{"schema":1,"savedAt":"external-writer","entries":{"external":"payload"}}'
	_write(main_path, external)
	var ext_sha := _sha_text(external)
	var o2 := _json(str(bridge.store_open(dir)))
	_check(o2.get("ok", false) and bool(o2.get("frozen", false)) and bool(o2.get("needs_recovery", false)) and str(o2.get("pending_state", "")) == "needs_decision", "external overwrite restart stays frozen needs_decision: " + str(o2))
	var entries2: Dictionary = o2.get("entries", {})
	_check(str(entries2.get("external", "")) == "payload", "external overwrite loaded as current main for decision")
	var s2 := _json(str(bridge.session_new(JSON.stringify(entries2))))
	_check(s2.get("ok", false) and bool(s2.get("persistFrozen", false)), "external overwrite session starts frozen")
	var bad := _sact({"type": "reload_store"})
	_check(bad.get("ok", true) == false and bool(bad.get("persistFrozen", false)), "external overwrite reload_store refuses digest mismatch")
	var acc := _sact({"type": "accept_store"})
	var accp: Dictionary = acc.get("persistence", {})
	_check(acc.get("ok", false) and not bool(acc.get("persistFrozen", false)) and accp.get("status", "") == "recovered" and accp.get("recovered", false), "accept_store accepts validated external main: " + str(accp))
	_check(str(acc.get("state", {}).get("screen", "")) == "home" and str(acc.get("state", {}).get("notice", "")).contains("接受经校验的当前主档"), "accept_store reloads session with notice")
	_check(_sha_of(main_path) == ext_sha and _sha_of(bak_path) == bak_after_corrupt, "accept_store kept external main and backup bytes unchanged")
	_check(not FileAccess.file_exists(dir.path_join("foldfly_save.pending.json")), "accept_store cleared durable marker")
	var resolved_found := false
	var d := DirAccess.open(dir)
	d.list_dir_begin()
	var fn := d.get_next()
	while fn != "":
		if fn.begins_with("foldfly_save.pending-resolved-"):
			resolved_found = true
		fn = d.get_next()
	d.list_dir_end()
	_check(resolved_found, "accept_store archived resolved marker evidence")
	_check(_sact({"type": "open_plane", "planeId": "dart"}).get("ok", false), "open plane after accept")
	var after := _sact({"type": "begin_fold"})
	_check(after.get("ok", false) and bool(after.get("saved", false)) and not bool(after.get("persistFrozen", false)), "save works after accept_store")
	var after_p: Dictionary = after.get("persistence", {})
	var after_disk: Dictionary = _json(_read(main_path)).get("entries", {})
	_check(str(after_disk.get("external", "")) == "payload" and str(after_disk.get("foldfly-workshop-draft-v1", "")) != "", "post-accept save preserved external payload and wrote draft")
	_check(_is_hex64(str(after_p.get("entries_digest", ""))) and str(after_p.get("main_sha256", "")) == _sha_of(main_path) and str(after_p.get("backup_sha256", "")) == ext_sha and _sha_of(bak_path) == ext_sha, "post-accept save digest+hashes match disk, external main rotated into backup")
	bridge.store_close()
	var o3 := _json(str(bridge.store_open(dir)))
	var e3: Dictionary = o3.get("entries", {})
	_check(o3.get("ok", false) and not bool(o3.get("frozen", false)) and str(e3.get("external", "")) == "payload" and str(e3.get("foldfly-workshop-draft-v1", "")) != "", "reopen after accept+save preserves external payload and draft")
	bridge.store_close()
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "")

# Stage 6 P1: real marker_dir_sync fault at bridge level. Cleanup success must
# return a truthful plain failure with no marker/disk changes; unconfirmed
# cleanup must freeze the session/UI and survive restart with the marker as
# evidence, then unlock only via explicit recovery.
func _test_marker_dir_sync_bridge(dir: String) -> void:
	DirAccess.make_dir_recursive_absolute(dir)
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "1")
	var main_path := dir.path_join(SAVE_NAME)
	var bak_path := dir.path_join(BACKUP_NAME)
	var marker_path := dir.path_join("foldfly_save.pending.json")
	var o := _json(str(bridge.store_open(dir)))
	_check(o.get("locked", false), "markersync store open locked")
	var s := _json(str(bridge.session_new("{}")))
	_check(s.get("ok", false), "markersync session")
	_check(_sact({"type": "open_plane", "planeId": "dart"}).get("ok", false), "markersync open_plane")
	_check(_sact({"type": "begin_fold"}).get("ok", false), "markersync begin_fold")
	_check(_sact({"type": "fold_next"}).get("ok", false), "markersync setup fold")
	_check(not FileAccess.file_exists(marker_path), "markersync setup marker absent")
	var main_sha := _sha_of(main_path)
	var bak_sha := _sha_of(bak_path)
	_check(_is_hex64(main_sha) and _is_hex64(bak_sha) and main_sha != bak_sha, "markersync baseline main+backup are distinct 64-hex SHAs")
	# 1) marker_dir_sync fails after replace, cleanup succeeds -> plain failure.
	_check(_json(str(bridge.store_set_fault("marker_dir_sync"))).get("ok", false), "markersync arm dir sync")
	var fail1 := _sact({"type": "fold_next"})
	_check(fail1.get("ok", true) == false and fail1.get("invalidated", false) and str(fail1.get("error", "")).contains("已确认清理标记") and str(fail1.get("error", "")).contains("回滚"), "markersync cleanup success is truthful rollback failure: " + str(fail1.get("error", "")))
	_check(str(fail1.get("persistence", {}).get("status", "")) == "failed" and not bool(fail1.get("persistFrozen", false)) and not bool(fail1.get("persistence", {}).get("frozen", false)), "markersync cleanup success does not freeze")
	_check(not FileAccess.file_exists(marker_path), "markersync cleanup success leaves no marker")
	_check(_sha_of(main_path) == main_sha and _sha_of(bak_path) == bak_sha, "markersync cleanup success left main+backup unchanged")
	var cur1: Dictionary = _json(str(bridge.session_storage())).get("entries", {})
	_check(str(cur1.get("foldfly-workshop-draft-v1", "")) != "", "markersync session storage preserved after rollback")
	_check(_json(str(bridge.store_set_fault(""))).get("ok", false), "markersync clear hook")
	var retry := _sact({"type": "fold_next"})
	_check(retry.get("ok", false) and bool(retry.get("saved", false)) and int(retry.get("state", {}).get("step", -1)) == 2, "markersync retry after cleanup success saves")
	_check(_sha_of(main_path) != main_sha and not FileAccess.file_exists(marker_path), "markersync retry wrote main without marker")
	# 2) marker_dir_sync + cleanup dir sync failure -> frozen with marker evidence.
	var main2_sha := _sha_of(main_path)
	var bak2_sha := _sha_of(bak_path)
	_check(_is_hex64(main2_sha) and _is_hex64(bak2_sha), "markersync post-retry main+backup hashes are 64-hex")
	_check(_json(str(bridge.store_set_fault("marker_dir_sync+marker_clear_dir_sync"))).get("ok", false), "markersync arm combo fault")
	var fail2 := _sact({"type": "fold_next"})
	var fp2: Dictionary = fail2.get("persistence", {})
	_check(fail2.get("ok", true) == false and fail2.get("invalidated", false) and str(fail2.get("error", "")).contains("回滚"), "markersync cleanup sync failure reports rollback error")
	_check(bool(fail2.get("persistFrozen", false)) and bool(fail2.get("needsRecovery", false)) and fp2.get("status", "") == "frozen" and fp2.get("frozen", false) and fp2.get("needs_recovery", false), "markersync cleanup sync failure freezes session: " + str(fp2))
	_check(str(fp2.get("error", "")).contains("标记证据"), "markersync freeze error explains evidence retention")
	_check(FileAccess.file_exists(marker_path) and bool(_file_state(marker_path).get("regular", false)) and _is_hex64(_sha_of(marker_path)), "markersync cleanup sync failure leaves readable marker file on disk (full SHA)")
	_check(_sha_of(main_path) == main2_sha and _sha_of(bak_path) == bak2_sha, "markersync cleanup sync failure left main+backup unchanged")
	var frozen_digest := str(fp2.get("entries_digest", ""))
	_check(_is_hex64(frozen_digest), "markersync frozen result carries 64-hex pending digest")
	_check(_json(str(bridge.store_set_fault(""))).get("ok", false), "markersync clear combo fault")
	# Non-dirty action keeps advertising frozen; dirty action refused without write.
	var nav := _sact({"type": "open_history"})
	_check(nav.get("ok", false) and bool(nav.get("persistFrozen", false)) and str(nav.get("persistence", {}).get("status", "")) == "frozen", "markersync non-dirty action keeps session frozen")
	_check(_sact({"type": "open_plane", "planeId": "dart"}).get("ok", false), "markersync open plane while frozen")
	var dirty := _sact({"type": "begin_fold"})
	_check(dirty.get("ok", true) == false and str(dirty.get("error", "")).contains("冻结") and bool(dirty.get("persistFrozen", false)), "markersync dirty action refused while frozen")
	_check(_sha_of(main_path) == main2_sha and _sha_of(bak_path) == bak2_sha and FileAccess.file_exists(marker_path), "markersync frozen refusal left evidence untouched")
	var bad_reload := _sact({"type": "reload_store"})
	_check(bad_reload.get("ok", true) == false and bool(bad_reload.get("persistFrozen", false)) and str(bad_reload.get("error", "")).contains("摘要"), "markersync reload while old state mismatches pending digest keeps frozen")
	# Restart semantics agree: durable marker freezes the next process.
	bridge.store_close()
	var o2 := _json(str(bridge.store_open(dir)))
	_check(o2.get("ok", false) and bool(o2.get("frozen", false)) and bool(o2.get("needs_recovery", false)) and str(o2.get("pending_state", "")) == "needs_decision" and str(o2.get("pending_digest", "")) == frozen_digest, "markersync restart Load frozen with same pending digest: " + str(o2))
	var entries2: Dictionary = o2.get("entries", {})
	var s2 := _json(str(bridge.session_new(JSON.stringify(entries2))))
	_check(s2.get("ok", false) and bool(s2.get("persistFrozen", false)), "markersync restarted session frozen")
	var acc := _sact({"type": "accept_store"})
	_check(acc.get("ok", false) and not bool(acc.get("persistFrozen", false)) and str(acc.get("persistence", {}).get("status", "")) == "recovered" and str(acc.get("state", {}).get("screen", "")) == "home", "markersync explicit accept unlocks after restart")
	_check(not FileAccess.file_exists(marker_path) and _sha_of(main_path) == main2_sha and _sha_of(bak_path) == bak2_sha, "markersync accept cleared marker and kept main/backup bytes")
	var resolved_ok := false
	var d := DirAccess.open(dir)
	d.list_dir_begin()
	var fn := d.get_next()
	while fn != "":
		if fn.begins_with("foldfly_save.pending-resolved-"):
			resolved_ok = true
		fn = d.get_next()
	d.list_dir_end()
	_check(resolved_ok, "markersync accept archived resolved marker evidence")
	_check(_sact({"type": "open_plane", "planeId": "dart"}).get("ok", false) and _sact({"type": "begin_fold"}).get("ok", false), "markersync save works after explicit accept")
	bridge.store_close()
	OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "")

# M7 P0: two synthetic stores A/B. A session/cache/token from A must never
# persist into B or survive switching/closing/failed open; a new session over
# B must be created and identity-checked. Read-only invalid stores reject writes.
func _test_cross_store_bridge(dir: String) -> void:
	DirAccess.make_dir_recursive_absolute(dir)
	var dir_a := dir.path_join("store_a")
	var dir_b := dir.path_join("store_b")
	var dir_bad := dir.path_join("store_bad")
	DirAccess.make_dir_recursive_absolute(dir_a)
	DirAccess.make_dir_recursive_absolute(dir_b)
	DirAccess.make_dir_recursive_absolute(dir_bad)
	# Seed B with a real save; corrupt bad store with no backup.
	var ob := _json(str(bridge.store_open(dir_b)))
	_check(ob.get("ok", false) and ob.get("locked", false) and int(ob.get("store_generation", 0)) > 0, "crossstore seed B opened with generation")
	_check(_json(str(bridge.store_save('{"seed":"B"}'))).get("ok", false), "crossstore seed B saved")
	bridge.store_close()
	var b_main := dir_b.path_join(SAVE_NAME)
	var b_before := _sha_of(b_main)
	_write(dir_bad.path_join(SAVE_NAME), "{corrupt-no-backup")
	var bad_before := _sha_of(dir_bad.path_join(SAVE_NAME))
	# Open A and build a session with active state, mesh token and sample token.
	var oa := _json(str(bridge.store_open(dir_a)))
	_check(oa.get("ok", false) and oa.get("locked", false) and int(oa.get("store_generation", 0)) > 0, "crossstore A opened")
	var gen_a := int(oa.get("store_generation", 0))
	var sa := _json(str(bridge.session_new("{}")))
	_check(sa.get("ok", false) and int(sa.get("storeGeneration", 0)) == gen_a, "crossstore A session bound to generation")
	_check(_sact({"type": "open_plane", "planeId": "dart"}).get("ok", false), "crossstore A open_plane")
	var af := _sact({"type": "begin_fold"})
	_check(af.get("ok", false) and bool(af.get("saved", false)) and int(af.get("state", {}).get("step", -1)) == 0, "crossstore A begin_fold persisted draft")
	var a_main := dir_a.path_join(SAVE_NAME)
	var a_before := _sha_of(a_main)
	var am := _json(str(bridge.fold_mesh('{"planeId":"dart","paperId":"a4"}')))
	var a_mesh_tok := str(am.get("token", ""))
	_check(am.get("ok", false) and a_mesh_tok != "" and bridge.mesh_vertices(a_mesh_tok).size() > 0, "crossstore A cached real mesh token")
	var afl := _json(str(bridge.fly('{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":15}')))
	var asm := _json(str(bridge.samples_meta()))
	var a_sample_rev := str(asm.get("revision", ""))
	_check(afl.get("ok", false) and a_sample_rev != "" and bridge.samples_chunk(0, 1, a_sample_rev).size() > 0, "crossstore A cached real samples token")
	# Switch to B without SessionNew: A session/cache/tokens die immediately.
	var ob2 := _json(str(bridge.store_open(dir_b)))
	var gen_b := int(ob2.get("store_generation", 0))
	_check(ob2.get("ok", false) and ob2.get("locked", false) and bool(ob2.get("session_invalidated", false)) and gen_b > gen_a, "crossstore StoreOpen(B) advances generation + reports invalidated A session")
	var stale_act := _sact({"type": "fold_next"})
	_check(stale_act.get("ok", true) == false and bool(stale_act.get("invalidated", false)) and str(stale_act.get("error", "")).contains("尚未创建桌面会话"), "crossstore old A session action rejected after switching to B: " + str(stale_act.get("error", "")))
	_check(str(bridge.mesh_meta()).contains('"ok":false') and bridge.mesh_vertices(a_mesh_tok).size() == 0, "crossstore old mesh meta/token invalid after switch")
	_check(str(bridge.samples_meta()).contains('"ok":false') and bridge.samples_chunk(0, 1, a_sample_rev).size() == 0, "crossstore old sample meta/token invalid after switch")
	_check(_sha_of(b_main) == b_before, "crossstore B bytes untouched by stale A session")
	_check(_sha_of(a_main) == a_before, "crossstore A bytes untouched by switch")
	var b_status := _json(str(bridge.store_status()))
	_check(bool(b_status.get("locked", false)) and str(b_status.get("backend", "")) == "flock", "crossstore B lock held after switch")
	# New session over B, identity-checked and writable to B only.
	var sb := _json(str(bridge.session_new(JSON.stringify(ob2.get("entries", {})))))
	_check(sb.get("ok", false) and int(sb.get("storeGeneration", 0)) == gen_b, "crossstore new B session bound to B generation")
	_check(_sact({"type": "open_plane", "planeId": "dart"}).get("ok", false), "crossstore B open_plane")
	var bf := _sact({"type": "begin_fold"})
	_check(bf.get("ok", false) and bool(bf.get("saved", false)), "crossstore new B session saves to B")
	_check(_sha_of(b_main) != b_before and _sha_of(a_main) == a_before, "crossstore B changed, A untouched")
	var b_after_save := _sha_of(b_main)
	var bm := _json(str(bridge.fold_mesh('{"planeId":"dart","paperId":"a4"}')))
	var b_mesh_tok := str(bm.get("token", ""))
	_check(bm.get("ok", false) and b_mesh_tok != "" and bridge.mesh_vertices(b_mesh_tok).size() > 0, "crossstore B cached mesh")
	var bfl := _json(str(bridge.fly('{"planeId":"dart","paperId":"a4","gsm":80,"grade":"copy","angle":20,"speed":15}')))
	var b_sample_tok := str(bfl.get("samplesToken", ""))
	_check(bfl.get("ok", false) and b_sample_tok != "" and bridge.samples_chunk(0, 1, b_sample_tok).size() > 0, "crossstore B filled its own flight samples cache")
	_check(bridge.mesh_vertices(a_mesh_tok).size() == 0 and bridge.samples_chunk(0, 1, a_sample_rev).size() == 0 and bridge.samples_chunk(0, 1, b_sample_tok).size() > 0, "crossstore B cache fill never revives A old mesh/sample tokens")
	# Close store: session + caches gone; direct/action writes rejected.
	var cl := _json(str(bridge.store_close()))
	_check(cl.get("ok", false) and bool(cl.get("session_invalidated", false)) and int(cl.get("store_generation", 0)) > gen_b, "crossstore StoreClose invalidates session + advances generation")
	var after_close := _sact({"type": "fold_next"})
	_check(after_close.get("ok", true) == false and bool(after_close.get("invalidated", false)), "crossstore action after close rejected/invalidated")
	_check(str(bridge.mesh_meta()).contains('"ok":false') and bridge.mesh_vertices(b_mesh_tok).size() == 0, "crossstore mesh cache cleared on close")
	var direct_closed := _json(str(bridge.store_save('{"x":"1"}')))
	_check(direct_closed.get("ok", true) == false, "crossstore direct store_save after close rejected")
	_check(_sha_of(b_main) == b_after_save, "crossstore B bytes untouched after close")
	# Session without any opened store is explicitly read-only; dirty action rolls back.
	var sn_none := _json(str(bridge.session_new("{}")))
	_check(sn_none.get("ok", false) and bool(sn_none.get("readOnly", false)), "crossstore session without store is read-only")
	# Failed load (corrupt main, no backup) is read-only and never writes.
	var obad := _json(str(bridge.store_open(dir_bad)))
	_check(obad.get("ok", true) == false and bool(obad.get("corrupt_main", false)) and bool(obad.get("locked", false)), "crossstore corrupt no-backup load reports not-ok but holds lock")
	var sb2 := _json(str(bridge.session_new(JSON.stringify(obad.get("entries", {})))))
	_check(sb2.get("ok", false) and bool(sb2.get("readOnly", false)) and str(sb2.get("lockError", "")).contains("只读"), "crossstore invalid-load session is explicitly read-only")
	_check(_sact({"type": "open_plane", "planeId": "dart"}).get("ok", false), "crossstore read-only navigation allowed")
	var bad_dirty := _sact({"type": "begin_fold"})
	_check(bad_dirty.get("ok", true) == false and bool(bad_dirty.get("invalidated", false)) and str(bad_dirty.get("error", "")).contains("只读"), "crossstore invalid-load dirty action rejected read-only: " + str(bad_dirty.get("error", "")))
	_check(_sha_of(dir_bad.path_join(SAVE_NAME)) == bad_before and not FileAccess.file_exists(dir_bad.path_join("foldfly_save.pending.json")), "crossstore invalid-load dirty action left corrupt main + no marker")
	bridge.store_close()
	# Reopen A: its original draft/bytes are intact and readable.
	var oa2 := _json(str(bridge.store_open(dir_a)))
	_check(oa2.get("ok", false) and oa2.get("locked", false) and _sha_of(a_main) == a_before and str(oa2.get("entries", {}).get("foldfly-workshop-draft-v1", "")) != "", "crossstore reopen A sees original bytes/draft")
	_check(bridge.mesh_vertices(b_mesh_tok).size() == 0 and bridge.samples_chunk(0, 1, b_sample_tok).size() == 0, "crossstore B mesh/sample tokens dead after reopening A")
	var sa2 := _json(str(bridge.session_new(JSON.stringify(oa2.get("entries", {})))))
	_check(sa2.get("ok", false) and str(sa2.get("state", {}).get("planeId", "")) == "dart", "crossstore reopened A session valid")
	bridge.store_close()
