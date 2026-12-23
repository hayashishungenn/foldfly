extends RefCounted
## Atomic, multi-process safe persistence adapter for the Godot `user://` area.
##
## File layout (default `OS.get_user_data_dir()/foldfly_save.json`, overridable
## with the FOLDFLY_SAVE_DIR environment variable for isolated tests):
##   foldfly_save.json        current save: {"schema":1,"savedAt":...,"entries":{...}}
##   foldfly_save.json.bak    previous valid save (rotate on every successful save)
##   foldfly_save.corrupt-*.json  preserved corrupt/empty main files (never deleted)
##   foldfly_save.lock/       exclusive lock directory (owner.json holds pid/started)
##
## Rules:
##  - write to a temp file, flush/close, verify it parses, then rename over main
##    (POSIX atomic); the previous valid main is copied to .bak first
##  - a corrupt/empty main is never overwritten silently: it is archived and the
##    backup is loaded read-only with a warning until the next successful save
##  - another live process holding the lock makes this instance read-only; stale
##    locks from dead processes are recovered automatically
##  - entries are opaque string→string values owned by the Go session controller;
##    this adapter never interprets storage keys, so version isolation rules
##    stay in one place (internal/desktop + internal/game).

const SAVE_SCHEMA := 1
const SAVE_NAME := "foldfly_save.json"
const BACKUP_NAME := "foldfly_save.json.bak"
const LOCK_NAME := "foldfly_save.lock"

var base_dir := ""
var save_path := ""
var backup_path := ""
var lock_dir := ""
var lock_held := false
var read_only := false
var lock_error := ""

func _init(base_override: String = "") -> void:
	var env_dir := OS.get_environment("FOLDFLY_SAVE_DIR")
	if base_override != "":
		base_dir = base_override
	elif env_dir != "":
		base_dir = env_dir
	else:
		base_dir = OS.get_user_data_dir()
	save_path = base_dir.path_join(SAVE_NAME)
	backup_path = base_dir.path_join(BACKUP_NAME)
	lock_dir = base_dir.path_join(LOCK_NAME)

func _ensure_dir() -> bool:
	if DirAccess.dir_exists_absolute(base_dir):
		return true
	return DirAccess.make_dir_recursive_absolute(base_dir) == OK

func _read_text(path: String) -> String:
	if not FileAccess.file_exists(path):
		return ""
	var f := FileAccess.open(path, FileAccess.READ)
	if f == null:
		return ""
	var text := f.get_as_text()
	f.close()
	return text

func _write_text(path: String, text: String) -> bool:
	var f := FileAccess.open(path, FileAccess.WRITE)
	if f == null:
		return false
	f.store_string(text)
	f.flush()
	f.close()
	return true

func _parse_save(text: String) -> Dictionary:
	if text.strip_edges() == "":
		return {"valid": false, "error": "empty"}
	var parser := JSON.new()
	if parser.parse(text) != OK or typeof(parser.data) != TYPE_DICTIONARY:
		return {"valid": false, "error": "not a JSON object"}
	var doc: Dictionary = parser.data
	if int(doc.get("schema", -1)) != SAVE_SCHEMA:
		return {"valid": false, "error": "unsupported schema"}
	var raw_entries = doc.get("entries", null)
	if typeof(raw_entries) != TYPE_DICTIONARY:
		return {"valid": false, "error": "missing entries object"}
	var entries := {}
	for k in raw_entries.keys():
		if typeof(k) != TYPE_STRING and typeof(k) != TYPE_STRING_NAME:
			return {"valid": false, "error": "non-string storage key"}
		if typeof(raw_entries[k]) != TYPE_STRING:
			return {"valid": false, "error": "non-string storage value"}
		entries[str(k)] = str(raw_entries[k])
	return {"valid": true, "entries": entries}

func _lock_pid() -> int:
	var text := _read_text(lock_dir.path_join("owner.json"))
	if text == "":
		return 0
	var parser := JSON.new()
	if parser.parse(text) != OK or typeof(parser.data) != TYPE_DICTIONARY:
		return 0
	return int((parser.data as Dictionary).get("pid", 0))

func _pid_alive(pid: int) -> bool:
	if pid <= 0:
		return false
	if pid == OS.get_process_id():
		return true
	if OS.get_name() == "Windows":
		# Godot's is_process_running only sees child processes on some hosts;
		# conservatively treat unknown foreign owners as alive on Windows.
		if OS.has_method("is_process_running"):
			return bool(OS.is_process_running(pid))
		return true
	# POSIX: kill(0) fails with EPERM for live processes owned by other users,
	# so ask ps instead (exit 0 ⇔ the pid exists in the process table).
	var output: Array = []
	var code := OS.execute("/bin/ps", ["-p", str(pid), "-o", "pid="], output, true)
	return code == 0

## acquire_lock creates the exclusive lock directory. Returns true when this
## process owns the lock; false means another live instance owns it (read_only).
func acquire_lock() -> bool:
	if lock_held:
		return true
	if not _ensure_dir():
		lock_error = "无法创建存档目录: " + base_dir
		read_only = true
		return false
	for attempt in 3:
		var err := DirAccess.make_dir_absolute(lock_dir)
		if err == OK:
			var owner := {"pid": OS.get_process_id(), "startedAt": Time.get_datetime_string_from_system(true)}
			_write_text(lock_dir.path_join("owner.json"), JSON.stringify(owner))
			lock_held = true
			read_only = false
			lock_error = ""
			return true
		# Lock exists: inspect owner.
		var pid := _lock_pid()
		if pid == OS.get_process_id():
			lock_held = true
			read_only = false
			return true
		if pid > 0 and _pid_alive(pid):
			read_only = true
			lock_error = "另一个 FoldFly 实例（PID %d）正持有存档锁" % pid
			return false
		# Stale lock (dead owner or missing owner.json after a crash): recover.
		var stale_name := lock_dir + ".stale-" + str(Time.get_ticks_usec())
		if DirAccess.rename_absolute(lock_dir, stale_name) == OK:
			_remove_dir_best_effort(stale_name)
		else:
			# Some platforms refuse renaming non-empty dirs; try direct cleanup.
			_remove_dir_best_effort(lock_dir)
	read_only = true
	lock_error = "无法获取存档锁（目录: %s）" % lock_dir
	return false

func _remove_dir_best_effort(path: String) -> void:
	if not DirAccess.dir_exists_absolute(path):
		return
	var d := DirAccess.open(path)
	if d != null:
		d.list_dir_begin()
		var name := d.get_next()
		while name != "":
			if name != "." and name != "..":
				var child := path.path_join(name)
				if d.current_is_dir():
					_remove_dir_best_effort(child)
				else:
					DirAccess.remove_absolute(child)
			name = d.get_next()
		d.list_dir_end()
	DirAccess.remove_absolute(path)

func release_lock() -> void:
	if not lock_held:
		return
	DirAccess.remove_absolute(lock_dir.path_join("owner.json"))
	DirAccess.remove_absolute(lock_dir)
	lock_held = false

## load_entries reads the save without mutating any file. Returns:
##   {ok, entries, notice, notice_tone, recovered, corrupt_main, empty}
func load_entries() -> Dictionary:
	var main_exists := FileAccess.file_exists(save_path)
	var bak_exists := FileAccess.file_exists(backup_path)
	var main_raw := _read_text(save_path) if main_exists else ""
	var main_parsed := _parse_save(main_raw) if main_exists else {"valid": false, "error": "missing"}
	if main_exists and bool(main_parsed.get("valid", false)):
		return {"ok": true, "entries": main_parsed["entries"], "notice": "", "notice_tone": "info", "recovered": false, "corrupt_main": false, "empty": false}
	if bak_exists:
		var bak_parsed := _parse_save(_read_text(backup_path))
		if bool(bak_parsed.get("valid", false)):
			var detail := "主存档缺失"
			if main_exists:
				detail = "主存档为空文件" if main_raw.strip_edges() == "" else "主存档损坏"
			return {
				"ok": true, "entries": bak_parsed["entries"],
				"notice": detail + "，已从备份恢复（原文件保留，不会自动覆盖）", "notice_tone": "warn",
				"recovered": true, "corrupt_main": main_exists, "empty": false,
			}
	if main_exists:
		var reason := "空文件" if main_raw.strip_edges() == "" else "内容损坏"
		return {
			"ok": false, "entries": {}, "notice": "存档" + reason + "且无可用备份，已按空存档启动（原文件保留）",
			"notice_tone": "warn", "recovered": false, "corrupt_main": true, "empty": false,
		}
	return {"ok": true, "entries": {}, "notice": "", "notice_tone": "info", "recovered": false, "corrupt_main": false, "empty": true}

func _archive_corrupt(path: String) -> void:
	var stamp := str(int(Time.get_unix_time_from_system()))
	var target := base_dir.path_join("foldfly_save.corrupt-" + stamp + ".json")
	var n := 0
	while FileAccess.file_exists(target):
		n += 1
		target = base_dir.path_join("foldfly_save.corrupt-" + stamp + "-" + str(n) + ".json")
	DirAccess.rename_absolute(path, target)

## save_entries atomically writes the full storage snapshot. Refuses when the
## lock is not held (read-only/conflict) or entries are invalid. Returns
## {ok, error}.
func save_entries(entries: Dictionary) -> Dictionary:
	if not lock_held:
		return {"ok": false, "error": lock_error if lock_error != "" else "未持有存档锁（只读模式）"}
	if not _ensure_dir():
		return {"ok": false, "error": "无法创建存档目录"}
	for k in entries.keys():
		if typeof(k) != TYPE_STRING and typeof(k) != TYPE_STRING_NAME:
			return {"ok": false, "error": "storage key must be string"}
		if typeof(entries[k]) != TYPE_STRING:
			return {"ok": false, "error": "storage value must be string"}
	var doc := {"schema": SAVE_SCHEMA, "savedAt": Time.get_datetime_string_from_system(true), "entries": entries}
	var text := JSON.stringify(doc)
	var tmp_path := save_path + ".tmp-" + str(OS.get_process_id())
	if not _write_text(tmp_path, text):
		return {"ok": false, "error": "无法写入临时存档"}
	# Verify the temp file round-trips before touching the main file.
	var verify := _parse_save(_read_text(tmp_path))
	if not bool(verify.get("valid", false)):
		DirAccess.remove_absolute(tmp_path)
		return {"ok": false, "error": "临时存档校验失败: " + str(verify.get("error", "?"))}
	# Rotate: valid main → backup; corrupt main → archive (never overwrite a good backup).
	if FileAccess.file_exists(save_path):
		var current_raw := _read_text(save_path)
		if bool(_parse_save(current_raw).get("valid", false)):
			var bak_tmp := backup_path + ".tmp-" + str(OS.get_process_id())
			if _write_text(bak_tmp, current_raw):
				if DirAccess.rename_absolute(bak_tmp, backup_path) != OK:
					DirAccess.remove_absolute(backup_path)
					if DirAccess.rename_absolute(bak_tmp, backup_path) != OK:
						DirAccess.remove_absolute(bak_tmp)
			# Backup failure does not block the new save, but old main remains until rename.
		else:
			_archive_corrupt(save_path)
	var err := DirAccess.rename_absolute(tmp_path, save_path)
	if err != OK:
		# Windows cannot rename over an existing file: fall back to replace.
		DirAccess.remove_absolute(save_path)
		err = DirAccess.rename_absolute(tmp_path, save_path)
	if err != OK:
		DirAccess.remove_absolute(tmp_path)
		return {"ok": false, "error": "无法原子替换存档文件（错误码 %d）" % err}
	var check := _parse_save(_read_text(save_path))
	if not bool(check.get("valid", false)):
		return {"ok": false, "error": "写入后校验失败"}
	return {"ok": true, "error": ""}
