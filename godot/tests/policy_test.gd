extends SceneTree
## v0.7.3 M10.5 unit coverage for the pure policy modules split out of main.gd
## (store_policy.gd / ui_rules.gd). No scene, bridge or disk access.

const StorePolicy = preload("res://scripts/store_policy.gd")
const UiRules = preload("res://scripts/ui_rules.gd")

var _checks := 0
var _fails: Array[String] = []

func _check(cond: bool, label: String) -> void:
	_checks += 1
	if not cond:
		_fails.append(label)
		print("FAIL ", label)

func _initialize() -> void:
	var d64 := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	_check(StorePolicy.is_hex64(d64), "hex64 accepts lowercase 64 hex")
	_check(not StorePolicy.is_hex64(d64.substr(0, 63)), "hex64 rejects short")
	_check(not StorePolicy.is_hex64(d64.substr(0, 63) + "G"), "hex64 rejects non-hex")
	_check(not StorePolicy.is_hex64(d64.to_upper()), "hex64 rejects uppercase")

	# saved: valid state + confirmed + digest unfreezes
	var saved_ok := {"status": "saved", "ok": true, "confirmed": true, "entries_digest": d64, "warning": ""}
	var e := StorePolicy.evaluate_persistence({"state": {}}, saved_ok, false, false, "")
	_check(not bool(e["persist_frozen"]) and bool(e["reset_choice"]) and str(e["frozen_key"]) == "", "saved valid unfreezes and clears meta")
	# saved without state dict freezes
	e = StorePolicy.evaluate_persistence({}, saved_ok, false, false, "")
	_check(bool(e["persist_frozen"]), "saved without state freezes")
	# saved without valid digest freezes
	var saved_bad_digest := saved_ok.duplicate(true)
	saved_bad_digest["entries_digest"] = "xyz"
	e = StorePolicy.evaluate_persistence({"state": {}}, saved_bad_digest, false, false, "")
	_check(bool(e["persist_frozen"]), "saved without valid digest freezes")
	# recovered valid unfreezes
	var rec_ok := {"status": "recovered", "ok": true, "confirmed": true, "recovered": true, "entries_digest": d64}
	e = StorePolicy.evaluate_persistence({}, rec_ok, false, true, "old")
	_check(not bool(e["persist_frozen"]) and bool(e["reset_choice"]), "recovered valid unfreezes")
	# recovered invalid keeps frozen
	var rec_bad := {"status": "recovered", "ok": true, "confirmed": false, "recovered": true, "entries_digest": d64}
	e = StorePolicy.evaluate_persistence({}, rec_bad, false, true, "old")
	_check(bool(e["persist_frozen"]), "recovered unconfirmed keeps frozen")
	# unconfirmed freezes and key change resets choice
	var unc := {"status": "unconfirmed", "ok": false, "confirmed": false, "entries_digest": d64, "main_sha256": "bbb", "error": "x"}
	e = StorePolicy.evaluate_persistence({}, unc, false, false, "aaa|111|old")
	_check(bool(e["persist_frozen"]) and bool(e["reset_choice"]) and str(e["frozen_key"]) == d64 + "|bbb|unconfirmed", "unconfirmed freezes and key change resets choice")
	e = StorePolicy.evaluate_persistence({}, unc, false, true, d64 + "|bbb|unconfirmed")
	_check(bool(e["persist_frozen"]) and not bool(e["reset_choice"]), "same frozen key keeps armed choice")
	# failed keeps previous freeze state
	var failed := {"status": "failed", "ok": false, "error": "io"}
	e = StorePolicy.evaluate_persistence({}, failed, false, false, "")
	_check(not bool(e["persist_frozen"]) and bool(e["reset_choice"]), "failed does not create freeze from clear")
	e = StorePolicy.evaluate_persistence({}, failed, false, true, "k")
	_check(bool(e["persist_frozen"]) and str(e["frozen_key"]) == "||failed", "failed keeps existing freeze")
	# res_frozen upgrades clear state on readonly outcome
	var ro := {"status": "read_only", "ok": false}
	e = StorePolicy.evaluate_persistence({}, ro, true, false, "")
	_check(bool(e["persist_frozen"]), "read_only with res_frozen stays frozen")
	# unknown status carries freeze flag
	e = StorePolicy.evaluate_persistence({}, {"status": "weird", "frozen": true}, false, false, "")
	_check(bool(e["persist_frozen"]), "unknown status with frozen flag freezes")

	# notice precedence
	var n := StorePolicy.notice_for("err", "warn", true, true, "lock", "state", "good", "store", "info")
	_check(str(n["text"]) == "err" and str(n["tone"]) == "bad", "notice error first")
	n = StorePolicy.notice_for("", "warn", true, true, "lock", "state", "good", "store", "info")
	_check(str(n["text"]) == StorePolicy.RO_FROZEN_TEXT and str(n["tone"]) == "warn", "notice read-only frozen warning")
	n = StorePolicy.notice_for("", "", true, false, "", "state", "good", "store", "info")
	_check(str(n["text"]) == StorePolicy.FROZEN_PROMPT_TEXT and str(n["tone"]) == "bad", "notice frozen prompt")
	n = StorePolicy.notice_for("", "", false, false, "", "hello", "good", "store", "info")
	_check(str(n["text"]) == "hello" and str(n["tone"]) == "good", "notice state notice")
	n = StorePolicy.notice_for("", "", false, true, "", "", "info", "store", "info")
	_check(str(n["text"]) == "只读模式；只读状态下不会写入存档" and str(n["tone"]) == "warn", "notice read-only fallback")
	n = StorePolicy.notice_for("", "", false, false, "", "", "info", "store-notice", "good")
	_check(str(n["text"]) == "store-notice" and str(n["tone"]) == "good", "notice store notice")
	n = StorePolicy.notice_for("", "", true, false, "", "", "info", "", "info")
	_check(str(n["tone"]) == "bad", "notice frozen bad tone")

	# ui rules
	_check(UiRules.finite_num(1.0) and not UiRules.finite_num(NAN) and not UiRules.finite_num(INF), "finite_num")
	var rows := PackedFloat64Array()
	for i in range(2):
		for j in range(14):
			rows.append(float(i) if j == 0 else 0.0)
	rows[14] = 2.0
	_check(UiRules.validate_sample_rows(rows, 2, 14, 2.0) == "", "sample rows valid")
	_check(UiRules.validate_sample_rows(rows, 2, 14, 5.0) == "样本末时刻与摘要时长不一致", "sample rows duration mismatch")
	_check(UiRules.validate_sample_rows(rows, 0, 14, 2.0) == "样本数量无效", "sample rows zero count")
	_check(UiRules.validate_sample_rows(rows, 2, 13, 2.0) == "样本行宽不受支持", "sample rows bad width")
	var bad_rows := rows.duplicate()
	bad_rows[14] = -1.0
	_check(UiRules.validate_sample_rows(bad_rows, 2, 14, 1.0) == "样本时间倒序", "sample rows time order")
	_check(UiRules.challenge_text("距离", {}) == "", "challenge empty")
	var ct := UiRules.challenge_text("距离", {"unit": "m", "value": 70.0, "target": 69.14, "worldRecord": 88.31, "beaten": true})
	_check(ct.contains("距离：本次 70.0 m") and ct.contains("超过历史里程碑"), "challenge beaten text")
	var ct2 := UiRules.challenge_text("距离", {"unit": "m", "value": 60.0, "target": 69.14, "worldRecord": 88.31})
	_check(ct2.contains("距历史里程碑还差 9.1 m"), "challenge remaining text")

	print("RESULT policy checks=%d failures=%d" % [_checks, _fails.size()])
	quit(1 if _fails.size() > 0 else 0)
