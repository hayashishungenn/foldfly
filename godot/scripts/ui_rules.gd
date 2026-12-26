extends RefCounted
## Pure numeric/input validation rules extracted from main.gd (v0.7.3 M10.5).

static func finite_num(v: float) -> bool:
	return not is_nan(v) and not is_inf(v)

static func validate_sample_rows(rows: PackedFloat64Array, count: int, width: int, duration: float) -> String:
	if count <= 0 or count > 20000:
		return "样本数量无效"
	if width != 14:
		return "样本行宽不受支持"
	if rows.size() != count * width:
		return "样本解码长度不符"
	if not finite_num(duration) or duration <= 0.0:
		return "飞行时长无效"
	var prev_t := -1.0
	for i in range(count):
		var base := i * width
		for j in range(width):
			if not finite_num(rows[base + j]):
				return "样本 %d 含非有限值" % i
		var t := rows[base]
		if i == 0 and absf(t) > 1e-9:
			return "样本起始时刻不为 0"
		if i > 0 and t < prev_t:
			return "样本时间倒序"
		prev_t = t
	if absf(prev_t - duration) > maxf(1e-4, absf(duration) * 1e-4):
		return "样本末时刻与摘要时长不一致"
	return ""

static func challenge_text(label: String, ch: Dictionary) -> String:
	if ch.is_empty():
		return ""
	var unit := str(ch.get("unit", ""))
	var value := float(ch.get("value", 0.0))
	var target := float(ch.get("target", 0.0))
	var world := float(ch.get("worldRecord", 0.0))
	var verdict := ""
	if bool(ch.get("worldRecordBeaten", false)):
		verdict = "  ★ 超过世界纪录！"
	elif bool(ch.get("beaten", false)):
		verdict = "  ★ 超过历史里程碑！"
	else:
		verdict = "  距历史里程碑还差 %.1f %s" % [maxf(0.0, target - value), unit]
	return "%s：本次 %.1f %s · 历史里程碑 %.2f %s · 世界纪录 %.2f %s%s" % [label, value, unit, target, unit, world, unit, verdict]
