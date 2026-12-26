shader_type canvas_item;
render_mode unshaded;
uniform sampler2D page : hint_screen_texture, repeat_disable, filter_linear;
uniform sampler2D previous : source_color, repeat_disable, filter_linear;
uniform float progress : hint_range(0., 1.);
uniform bool mirror;
uniform bool reverse;

void fragment() {
	vec2 uv = SCREEN_UV;
	float x = reverse ? 1.0 - uv.x : uv.x;
	float direction = reverse ? -1.0 : 1.0;
	vec3 color = textureLod(page, uv, 0.0).rgb;
	if (mirror) {
		// Tilt the moving edge. Only the thin bevel reflects the new sheet.
		float edge = mix(-0.15, 1.15, progress) + 0.12 * (uv.y - 0.5);
		float d = edge - x;
		vec3 old = texture(previous, uv).rgb;
		if (d < 0.0) {
			color = old * (1.0 - 0.17 * exp(48.0 * d));
		} else if (d < 0.075) {
			vec2 reflected = uv + vec2(direction * d * 2.0, 0.0);
			vec3 reflection = texture(previous, reflected).rgb;
			color = mix(color, reflection, 0.64 * (1.0 - smoothstep(0.0, 0.075, d)));
			color += vec3(0.32) * exp(-115.0 * d);
		}
	} else {
		// Project each of four pleats around its hinge. No node transform
		// or pointer coordinate changes while the sheet unfolds.
		float q = x * 4.0;
		float side = mod(floor(q), 2.0);
		float u = mix(fract(q), 1.0 - fract(q), side);
		float depth = 0.11 * (1.0 - progress);
		float z = u * depth;
		vec2 projected = uv + vec2(direction * (1.0 - 2.0 * side) * u * (1.0-u) * depth, (uv.y - 0.5) * z);
		color = textureLod(page, projected, 0.0).rgb;
		color = color * (1.0 - z * (1.0 + side)) + vec3(0.48, 0.43, 0.34) * depth * (1.0-u);
	}
	COLOR = vec4(color, 1.0);
}
