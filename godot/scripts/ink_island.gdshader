shader_type canvas_item;
render_mode unshaded;
uniform vec2 dimensions;
uniform float width_px;
uniform float pulse;
uniform vec4 ink : source_color;
uniform vec4 accent : source_color;

void fragment() {
	vec2 p = (UV - vec2(0.5)) * dimensions;
	float half_line = width_px * 0.5 - 17.0;
	float pill = length(vec2(max(abs(p.x) - half_line, 0.0), p.y)) - 17.0;
	vec2 dot_pos = vec2(abs(p.x) - half_line - 29.0 * pulse, p.y);
	float drop = length(dot_pos) - 7.0 * pulse;
	// Smooth union forms a liquid neck as the drops rejoin the capsule.
	float h = max(11.0 - abs(pill - drop), 0.0) / 11.0;
	float distance_to_ink = min(pill, drop) - 2.75 * h * h;
	COLOR = mix(ink, accent, smoothstep(0.0, 11.0, pill) * pulse);
	COLOR.a *= 1.0 - smoothstep(-0.8, 0.8, distance_to_ink);
}
