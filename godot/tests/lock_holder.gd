extends SceneTree
## Helper process for real cross-process OS-lock tests: opens the store in dir,
## signals readiness through the ready file, then holds the OS lock until the
## stop file appears (or the parent kills this process). Never used by the app.

func _initialize() -> void:
	var args := OS.get_cmdline_user_args()
	if args.size() < 3:
		quit(2)
		return
	var dir := args[0]
	var ready := args[1]
	var stop := args[2]
	var mode := str(args[3]) if args.size() > 3 else ""
	var b = ClassDB.instantiate("FoldFlyBridge")
	var opened: Dictionary = JSON.parse_string(str(b.store_open(dir)))
	var info := {"locked": opened.get("locked", false), "pid": OS.get_process_id(), "backend": opened.get("backend", "")}
	if mode == "pending":
		# v0.7.3 F01: seed a save, then fail verify_final so a real durable
		# pending marker is left while this process keeps holding the OS lock.
		OS.set_environment("FOLDFLY_ALLOW_FAULT_INJECTION", "1")
		var seed_res: Dictionary = JSON.parse_string(str(b.store_save('{"seed":"holder"}')))
		var armed: Dictionary = JSON.parse_string(str(b.store_set_fault("verify_final")))
		var pend_res: Dictionary = JSON.parse_string(str(b.store_save('{"seed":"pending-v2"}')))
		info["mode"] = "pending"
		info["seed_ok"] = seed_res.get("ok", false)
		info["hook_ok"] = armed.get("ok", false)
		info["pending_ok"] = pend_res.get("ok", true)
		info["pending_status"] = pend_res.get("status", "")
		info["pending_frozen"] = pend_res.get("frozen", false)
	var f := FileAccess.open(ready, FileAccess.WRITE)
	if f != null:
		f.store_string(JSON.stringify(info))
		f.close()
	var deadline := Time.get_ticks_msec() + 10000
	while not FileAccess.file_exists(stop) and Time.get_ticks_msec() < deadline:
		OS.delay_msec(10)
	var save_res: Dictionary = {}
	if mode == "pending":
		b.store_set_fault("")
		save_res = {"mode": "pending", "closed": true}
	else:
		save_res = JSON.parse_string(str(b.store_save('{"writer":"holder"}')))
	var rf := FileAccess.open(stop + ".result", FileAccess.WRITE)
	if rf != null:
		rf.store_string(JSON.stringify(save_res))
		rf.close()
	b.store_close()
	b.free()
	quit(0)
