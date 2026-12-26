shader_type canvas_item;
render_mode unshaded;
uniform vec2 dimensions;
uniform float progress;
uniform float radius;
uniform vec4 accent : source_color;
void fragment() {
	vec2 p = (UV - 0.5) * dimensions;
	vec2 q = abs(p) - dimensions * 0.5 + radius + 1.0;
	float d = abs(length(max(q, vec2(0.0))) + min(max(q.x, q.y), 0.0) - radius);
	float sweep = UV.x + 0.12 * UV.y - mix(-0.22, 1.34, progress);
	float intensity = exp(-sweep * sweep * 34.0);
	COLOR = vec4(accent.rgb, intensity * (1.0 - smoothstep(0.55, 1.8, d)));
}
