extends RefCounted
## Private synthetic test workspace helper (M7 safety gate).
## Creates a uniquely named directory under the current user's private TMPDIR
## (verified absolute, owned by this uid, mode 0700, canonical realpath, not a
## symlink) and only ever deletes that exact marked directory, never following
## symlinks and never touching paths outside it. Tests must never pass a real
## user directory to remove_tree: it rejects root/home/arbitrary/non-marked
## paths, symlinks and path traversal before any filesystem mutation.

const MARKER_NAME := ".foldfly-test-root.json"
const PREFIX := "foldfly-test-"

static func _exec(cmd: String, args: Array) -> Dictionary:
	var out: Array = []
	var code: int = OS.execute(cmd, args, out, true)
	var text := ""
	if out.size() > 0:
		text = str(out[0]).strip_edges()
	return {"code": code, "text": text}

static func _uid() -> int:
	var r := _exec("/usr/bin/id", ["-u"])
	if int(r.code) != 0:
		return -1
	# 013-1: empty/non-numeric output must never coerce to uid 0 (root).
	var t := str(r.text)
	if t == "" or not t.is_valid_int():
		return -1
	return int(t)

static func _is_link(path: String) -> bool:
	if path == "":
		return false
	return int(_exec("/bin/test", ["-L", path]).code) == 0

static func _is_dir(path: String) -> bool:
	if path == "":
		return false
	return int(_exec("/bin/test", ["-d", path]).code) == 0

static func _realpath(path: String) -> String:
	if path == "":
		return ""
	var r := _exec("/bin/realpath", [path])
	if int(r.code) != 0:
		return ""
	return str(r.text)

static func _parse_octal(text: String) -> int:
	# 013-1: an empty mode field is unparsable, never mode 0.
	if text == "":
		return -1
	var v := 0
	for i in range(text.length()):
		var ch := text.substr(i, 1)
		if ch < "0" or ch > "7":
			return -1
		v = v * 8 + (ch.unicode_at(0) - 48)
	return v

static func _stat(path: String) -> Dictionary:
	var r := _exec("/usr/bin/stat", ["-f", "%u|%Lp|%HT", path])
	if int(r.code) != 0:
		return {"ok": false, "error": "stat failed: " + str(r.text)}
	var parts: PackedStringArray = str(r.text).split("|")
	if parts.size() < 3:
		return {"ok": false, "error": "stat format unexpected: " + str(r.text)}
	var mode := _parse_octal(parts[1])
	if mode < 0:
		return {"ok": false, "error": "stat mode unparsable: " + parts[1]}
	return {"ok": true, "uid": int(parts[0]), "mode": mode, "type": parts[2]}

static func _has_traversal(path: String) -> bool:
	if path == "" or not path.begins_with("/"):
		return true
	for seg in path.split("/", true):
		if seg == "..":
			return true
	return false

static func _basename(path: String) -> String:
	var trimmed := path.rstrip("/")
	var idx := trimmed.rfind("/")
	if idx < 0:
		return trimmed
	return trimmed.substr(idx + 1)

static func private_base() -> Dictionary:
	var base := OS.get_environment("TMPDIR").strip_edges()
	if base == "" or not base.begins_with("/") or _has_traversal(base):
		return {"ok": false, "error": "TMPDIR 未设置或路径不安全: " + base}
	var real := _realpath(base)
	if real == "" or _has_traversal(real):
		return {"ok": false, "error": "TMPDIR 无法解析真实路径"}
	var home := OS.get_environment("HOME").strip_edges()
	if home != "" and real == _realpath(home):
		return {"ok": false, "error": "TMPDIR 不能是用户主目录"}
	if real == "/" or real == "/tmp" or real == "/private/tmp":
		return {"ok": false, "error": "TMPDIR 不是进程专属受控目录: " + real}
	var st := _stat(real)
	if not bool(st.get("ok", false)):
		return {"ok": false, "error": "TMPDIR stat 失败: " + str(st.get("error", ""))}
	var uid := _uid()
	if uid < 0 or int(st.get("uid", -1)) != uid:
		return {"ok": false, "error": "TMPDIR 不属于当前用户"}
	if str(st.get("type", "")) != "Directory":
		return {"ok": false, "error": "TMPDIR 不是目录"}
	if (int(st.get("mode", 0)) & 0x3F) != 0:
		return {"ok": false, "error": "TMPDIR 权限过宽（需仅当前用户可访问）: %o" % int(st.get("mode", 0))}
	return {"ok": true, "base": real}

static func _tag_valid(tag: String) -> bool:
	# 013-1: restrict tags to a short safe ASCII alphabet (no control chars,
	# whitespace, path separators or excessive length).
	if tag == "" or tag.length() > 40:
		return false
	for i in range(tag.length()):
		var c := tag.unicode_at(i)
		var ok := (c >= 48 and c <= 57) or (c >= 65 and c <= 90) or (c >= 97 and c <= 122) or c == 95 or c == 45
		if not ok:
			return false
	return true

static func create(tag: String) -> Dictionary:
	if not _tag_valid(tag):
		return {"ok": false, "error": "非法测试标签"}
	var b := private_base()
	if not bool(b.get("ok", false)):
		return b
	var base := str(b.get("base", ""))
	var uid := _uid()
	var crypto := Crypto.new()
	for attempt in range(12):
		var tok := crypto.generate_random_bytes(16).hex_encode()
		var name := "%s%s-%d-%s" % [PREFIX, tag, OS.get_process_id(), tok.substr(0, 12)]
		var root := base.path_join(name)
		if _is_link(root) or _is_dir(root) or FileAccess.file_exists(root):
			continue
		if DirAccess.make_dir_absolute(root) != OK:
			continue
		if _is_link(root) or not _is_dir(root):
			return {"ok": false, "error": "创建的测试目录身份异常: " + root}
		var real := _realpath(root)
		if real == "" or real != root or not real.begins_with(base + "/"):
			return {"ok": false, "error": "测试目录真实路径不在受控 TMPDIR 内: " + real}
		_exec("/bin/chmod", ["700", real])
		var st := _stat(real)
		if not bool(st.get("ok", false)) or int(st.get("uid", -1)) != uid or str(st.get("type", "")) != "Directory" or (int(st.get("mode", 0)) & 0x3F) != 0:
			return {"ok": false, "error": "测试目录所有权/权限校验失败"}
		var marker := {
			"version": 1, "tag": tag, "pid": OS.get_process_id(),
			"token": tok, "root": real, "base": base, "uid": uid,
		}
		var marker_path := real.path_join(MARKER_NAME)
		var wr := _write_exclusive_nofollow(marker_path, JSON.stringify(marker))
		if not bool(wr.get("ok", false)):
			return {"ok": false, "error": "无法安全写入测试目录标记: " + str(wr.get("error", ""))}
		if _is_link(marker_path):
			return {"ok": false, "error": "测试目录标记是符号链接"}
		var chk := _read_json(marker_path)
		if str(chk.get("token", "")) != tok or str(chk.get("root", "")) != real or int(chk.get("pid", -1)) != OS.get_process_id():
			return {"ok": false, "error": "测试目录标记回读校验失败"}
		return {"ok": true, "root": real, "real": real, "base": base, "token": tok, "uid": uid}
	return {"ok": false, "error": "无法创建唯一测试目录"}

static func _write_exclusive_nofollow(path: String, content: String) -> Dictionary:
	# Exclusive, no-follow creation via parent dir_fd + O_CREAT|O_EXCL|O_NOFOLLOW
	# so a concurrent symlink or pre-existing file at marker_path (or swapped
	# parent directory) cannot be truncated or overwritten.
	var b64 := Marshalls.utf8_to_base64(content)
	var py := "import base64, os, sys\np, d = sys.argv[1], base64.b64decode(sys.argv[2])\nparent, name = os.path.split(p)\ndflags = os.O_RDONLY | getattr(os, 'O_DIRECTORY', 0) | getattr(os, 'O_NOFOLLOW', 0)\npfd = os.open(parent, dflags)\ntry:\n    flags = os.O_WRONLY | os.O_CREAT | os.O_EXCL | getattr(os, 'O_NOFOLLOW', 0)\n    fd = os.open(name, flags, 0o600, dir_fd=pfd)\n    try:\n        view = memoryview(d)\n        while view:\n            n = os.write(fd, view)\n            view = view[n:]\n        os.fsync(fd)\n    finally:\n        os.close(fd)\n    os.fsync(pfd)\nfinally:\n    os.close(pfd)\n"
	var r := _exec("/usr/bin/python3", ["-c", py, path, b64])
	if int(r.code) != 0:
		return {"ok": false, "error": str(r.text)}
	return {"ok": true}

static func validate_for_removal(path: String, expected_real: String, expected_token: String) -> Dictionary:
	# Non-mutating public validation entry so tests can verify rejection of
	# sensitive paths (e.g. '/' or HOME) without passing them to remove_tree.
	return _validate_for_removal(path, expected_real, expected_token)

static func _read_json(path: String) -> Dictionary:
	# Reject FIFO/socket/device BEFORE FileAccess.open: opening a FIFO for read
	# with blocking semantics would hang the test process. test -f is true only
	# for a regular file (and false for symlinks to files because of the link
	# check above / -L rejection).
	if _is_link(path) or not FileAccess.file_exists(path):
		return {}
	if int(_exec("/bin/test", ["-f", path]).code) != 0:
		return {}
	var f := FileAccess.open(path, FileAccess.READ)
	if f == null:
		return {}
	var text := f.get_as_text()
	f.close()
	var parsed = JSON.parse_string(text)
	return parsed if typeof(parsed) == TYPE_DICTIONARY else {}

static func _validate_for_removal(path: String, expected_real: String, expected_token: String) -> Dictionary:
	if expected_token == "" or expected_real == "":
		return {"ok": false, "error": "缺少清理授权 token/realpath"}
	if _has_traversal(path) or path == "/" or path == "":
		return {"ok": false, "error": "拒绝删除根目录/空路径/含 .. 的路径: " + path}
	var home := OS.get_environment("HOME").strip_edges()
	if home != "" and (path == home or path == _realpath(home)):
		return {"ok": false, "error": "拒绝删除用户主目录"}
	var base_info := private_base()
	if not bool(base_info.get("ok", false)):
		return {"ok": false, "error": "受控 TMPDIR 校验失败: " + str(base_info.get("error", ""))}
	var base := str(base_info.get("base", ""))
	if not _basename(path).begins_with(PREFIX):
		return {"ok": false, "error": "拒绝删除非测试前缀目录: " + _basename(path)}
	if _is_link(path):
		return {"ok": false, "error": "拒绝删除符号链接目录: " + path}
	if not _is_dir(path):
		return {"ok": false, "error": "目标不存在或不是目录: " + path}
	var real := _realpath(path)
	if real == "" or real != expected_real or real == base or not real.begins_with(base + "/"):
		return {"ok": false, "error": "目标真实路径与预期不一致: " + real}
	# 013-1: only direct children of the controlled private TMPDIR are deletable.
	if real.get_base_dir() != base or path != real:
		return {"ok": false, "error": "目标必须是受控 TMPDIR 的直接子目录（拒绝嵌套/非规范路径）: " + path}
	var uid := _uid()
	if uid < 0:
		return {"ok": false, "error": "无法确定当前用户 uid，拒绝删除"}
	var marker := _read_json(real.path_join(MARKER_NAME))
	if marker.is_empty():
		return {"ok": false, "error": "目标缺少测试目录标记（拒绝删除既有任意目录）"}
	if str(marker.get("token", "")) != expected_token or \
		str(marker.get("root", "")) != real or \
		int(marker.get("pid", -1)) != OS.get_process_id() or \
		str(marker.get("base", "")) != base or \
		int(marker.get("version", -1)) != 1 or \
		int(marker.get("uid", -1)) != uid:
		return {"ok": false, "error": "测试目录标记 token/pid/root/version/uid 不匹配当前进程"}
	var st := _stat(real)
	if not bool(st.get("ok", false)) or int(st.get("uid", -1)) != uid or str(st.get("type", "")) != "Directory" or (int(st.get("mode", 0)) & 0x3F) != 0:
		return {"ok": false, "error": "测试目录所有权/权限校验失败，拒绝删除"}
	return {"ok": true, "root": real, "base": base}

static func remove_tree(path: String, expected_real: String, expected_token: String) -> Dictionary:
	var v := _validate_for_removal(path, expected_real, expected_token)
	if not bool(v.get("ok", false)):
		return v
	var root := str(v.get("root", ""))
	# Descriptor-relative, no-follow recursive deletion: reopen root with
	# O_DIRECTORY|O_NOFOLLOW and re-verify marker token/pid/root/ownership/mode
	# through that EXACT opened dir_fd BEFORE deleting any child entry, closing
	# the pathname-reopen root-replacement race.
	var py_src := "import json, os, stat, sys\nroot, tok, exp_pid, exp_base, exp_uid = sys.argv[2], sys.argv[3], int(sys.argv[4]), sys.argv[5], int(sys.argv[6])\ndef rm_dir_fd(dir_fd, depth):\n    if depth > 64:\n        raise RuntimeError('depth limit exceeded')\n    for name in os.listdir(dir_fd):\n        if name in ('.', '..'):\n            continue\n        if '/' in name or name == '':\n            raise RuntimeError('invalid dir entry: ' + name)\n        st = os.lstat(name, dir_fd=dir_fd)\n        if stat.S_ISLNK(st.st_mode):\n            os.unlink(name, dir_fd=dir_fd)\n        elif stat.S_ISDIR(st.st_mode):\n            sub_fd = os.open(name, os.O_RDONLY | getattr(os, 'O_DIRECTORY', 0) | getattr(os, 'O_NOFOLLOW', 0), dir_fd=dir_fd)\n            try:\n                rm_dir_fd(sub_fd, depth + 1)\n            finally:\n                os.close(sub_fd)\n            os.rmdir(name, dir_fd=dir_fd)\n        else:\n            os.unlink(name, dir_fd=dir_fd)\ndflags = os.O_RDONLY | getattr(os, 'O_DIRECTORY', 0) | getattr(os, 'O_NOFOLLOW', 0)\nparent, leaf = os.path.split(root)\npfd = os.open(parent, dflags)\ntry:\n    dir_fd = os.open(leaf, dflags, dir_fd=pfd)\n    try:\n        dst = os.fstat(dir_fd)\n        if dst.st_uid != exp_uid or (dst.st_mode & 0o077) != 0:\n            raise RuntimeError('root fd ownership/mode mismatch')\n        mfd = os.open('.foldfly-test-root.json', os.O_RDONLY | getattr(os, 'O_NONBLOCK', 0) | getattr(os, 'O_NOFOLLOW', 0), dir_fd=dir_fd)\n        try:\n            mst = os.fstat(mfd)\n            if not stat.S_ISREG(mst.st_mode):\n                raise RuntimeError('marker not regular file')\n            raw = os.read(mfd, 65536)\n        finally:\n            os.close(mfd)\n        m = json.loads(raw.decode('utf-8'))\n        if m.get('token') != tok or m.get('root') != root or int(m.get('pid', -1)) != exp_pid or m.get('base') != exp_base:\n            raise RuntimeError('marker identity mismatch on opened fd')\n        rm_dir_fd(dir_fd, 0)\n        lst = os.lstat(leaf, dir_fd=pfd)\n        if lst.st_dev != dst.st_dev or lst.st_ino != dst.st_ino:\n            raise RuntimeError('root replaced before final rmdir')\n        # T12 POSIX boundary (documented): rmdir(2) is atomic only w.r.t. emptiness.\n        # The lstat immediately above keeps the check->rmdir window to one syscall;\n        # holding dir_fd open cannot make lstat+rmdir atomic (POSIX has no rmdir-by-fd\n        # with inode verification). A non-empty substitute directory renamed into\n        # leaf in that window fails with ENOTEMPTY and is preserved untouched; an\n        # EMPTY substitute could still be removed by the kernel (POSIX limit).\n        if os.environ.get('FOLDFLY_TEST_SAFE_WS_REPLACE_ROOT') == '1':\n            sub = leaf + '.sub'\n            os.mkdir(sub, 0o700, dir_fd=pfd)\n            sfd = os.open(sub, dflags, dir_fd=pfd)\n            try:\n                wfd = os.open('keep.txt', os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600, dir_fd=sfd)\n                os.write(wfd, b'keep')\n                os.close(wfd)\n            finally:\n                os.close(sfd)\n            os.rename(leaf, leaf + '.old', src_dir_fd=pfd, dst_dir_fd=pfd)\n            os.rename(sub, leaf, src_dir_fd=pfd, dst_dir_fd=pfd)\n        try:\n            os.rmdir(leaf, dir_fd=pfd)\n        except OSError as e:\n            raise RuntimeError('final rmdir refused (substitute directory preserved): ' + str(e))\n    finally:\n        os.close(dir_fd)\nfinally:\n    os.close(pfd)\n"
	var b64 := Marshalls.utf8_to_base64(py_src)
	var r := _exec("/usr/bin/python3", ["-c", "import base64,sys;exec(base64.b64decode(sys.argv[1]).decode('utf-8'))", b64, root, expected_token, str(OS.get_process_id()), str(v.get("base", "")), str(_uid())])
	if int(r.code) != 0:
		return {"ok": false, "error": "安全清理失败: " + str(r.text)}
	if _is_dir(root) or _is_link(root):
		return {"ok": false, "error": "测试根目录清理后仍存在: " + root}
	return {"ok": true, "removed": root}
