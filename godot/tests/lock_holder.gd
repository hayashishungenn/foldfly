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
	var b = ClassDB.instantiate("FoldFlyBridge")
	var opened: Dictionary = JSON.parse_string(str(b.store_open(dir)))
	var f := FileAccess.open(ready, FileAccess.WRITE)
	if f != null:
		f.store_string(JSON.stringify({"locked": opened.get("locked", false), "pid": OS.get_process_id(), "backend": opened.get("backend", "")}))
		f.close()
	var deadline := Time.get_ticks_msec() + 10000
	while not FileAccess.file_exists(stop) and Time.get_ticks_msec() < deadline:
		OS.delay_msec(10)
	var save_res: Dictionary = JSON.parse_string(str(b.store_save('{"writer":"holder"}')))
	var rf := FileAccess.open(stop + ".result", FileAccess.WRITE)
	if rf != null:
		rf.store_string(JSON.stringify(save_res))
		rf.close()
	b.store_close()
	b.free()
	quit(0)
