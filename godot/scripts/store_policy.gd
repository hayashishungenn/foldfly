extends RefCounted
## Pure persistence/notice policy extracted from main.gd (v0.7.3 M10.5).
## No scene or bridge access: deterministic input -> decision so the UI state
## machine can be tested and reasoned about independently of widget code.

const RO_FROZEN_TEXT := "只读模式：未持有独占存档锁，无法核对或解除待确认保存；写入保持冻结，主存档、备份与待确认标记均未修改"
const FROZEN_PROMPT_TEXT := "存档写入已冻结：上次保存结果尚未确认；可核对摘要解除冻结，或明确选择接受当前主档 / 恢复已验证备份"
const READ_ONLY_SUFFIX := "；只读状态下不会写入存档"

static func is_hex64(s: String) -> bool:
	if s.length() != 64:
		return false
	for i in range(64):
		var c := s.unicode_at(i)
		if not ((c >= 48 and c <= 57) or (c >= 97 and c <= 102)):
			return false
	return true

## Decide whether a persistence outcome freezes writes, keeps/clears the
## frozen metadata key and must discard an armed accept/restore choice.
## `p` must be a non-empty persistence dictionary (empty is handled by the UI).
static func evaluate_persistence(res: Dictionary, p: Dictionary, res_frozen: bool, prev_frozen: bool, prev_meta_key: String) -> Dictionary:
	var status := str(p.get("status", ""))
	var ok := bool(p.get("ok", false))
	var confirmed := bool(p.get("confirmed", false))
	var recovered := bool(p.get("recovered", false))
	var perr := str(p.get("error", ""))
	var frozen_flag: bool = bool(p.get("frozen", false)) or bool(p.get("needs_recovery", false)) or res_frozen
	var raw_digest = p.get("entries_digest", null)
	var valid_digest: bool = typeof(raw_digest) == TYPE_STRING and is_hex64(str(raw_digest))
	var recovered_confirmed: bool = status == "recovered" and ok and recovered and confirmed and perr == "" and not frozen_flag and valid_digest
	var saved_state_ok: bool = typeof(res.get("state", null)) == TYPE_DICTIONARY
	var frozen := prev_frozen
	if recovered_confirmed:
		frozen = false
	elif status == "saved":
		# U12: unfreezing from "saved" requires a valid state dict and a valid
		# 64-hex entries digest, exactly like the recovered confirmation.
		if ok and confirmed and not frozen_flag and perr == "" and valid_digest and saved_state_ok and not recovered:
			frozen = false
		else:
			frozen = true
	elif status == "recovered":
		frozen = true
	elif status == "unconfirmed" or status == "frozen" or frozen_flag:
		frozen = true
	elif status == "failed" or status == "read_only" or status == "no_recovery":
		# Explicit failure/read-only results never upgrade a clear state to a
		# freeze; an existing freeze stays latched.
		frozen = prev_frozen
	else:
		frozen = prev_frozen or frozen_flag
	var reset_choice := false
	var frozen_key := ""
	if frozen:
		# U12: when frozen metadata changes (digest/status/target), a previously
		# armed accept/restore confirmation must be discarded.
		frozen_key = str(p.get("entries_digest", "")) + "|" + str(p.get("main_sha256", "")) + "|" + status
		reset_choice = prev_meta_key != "" and frozen_key != prev_meta_key
	else:
		reset_choice = true
	return {
		"persist_frozen": frozen,
		"frozen_key": frozen_key,
		"reset_choice": reset_choice,
		"status": status,
		"perr": perr,
		"recovered_confirmed": recovered_confirmed,
	}

## Choose the single notice line and tone shown in the status bar.
static func notice_for(error_text: String, save_warning: String, persist_frozen: bool, read_only: bool, lock_warning: String, state_notice: String, state_notice_tone: String, store_notice: String, store_notice_tone: String) -> Dictionary:
	var text := ""
	var tone := "info"
	if error_text != "":
		text = error_text
		tone = "bad"
	elif save_warning != "":
		# v0.7.3 F01: a read-only contender with a pending marker must not
		# offer recovery choices as if it could act; state the read-only lock
		# refusal explicitly while keeping the frozen warning tone.
		if read_only and persist_frozen:
			text = RO_FROZEN_TEXT
		else:
			text = save_warning
		tone = "warn"
	elif persist_frozen:
		if read_only:
			text = RO_FROZEN_TEXT
		else:
			text = FROZEN_PROMPT_TEXT
		tone = "bad"
	elif state_notice != "":
		text = state_notice
		tone = state_notice_tone
	elif read_only:
		text = (lock_warning if lock_warning != "" else "只读模式") + READ_ONLY_SUFFIX
		tone = "warn"
	elif store_notice != "":
		text = store_notice
		tone = store_notice_tone
	if persist_frozen and tone == "info":
		tone = "warn"
	return {"text": text, "tone": tone}
