shader_type spatial;
render_mode cull_disabled, unshaded;
uniform float chord;
varying vec3 local;
varying vec3 plane_normal;
void vertex() {
	local = VERTEX;
	plane_normal = NORMAL;
}
void fragment() {
	float along = local.x / max(chord, 0.0001) + 0.5;
	float wing = smoothstep(0.55, 0.85, abs(plane_normal.y));
	float ridge = exp(-abs(local.z) * 260.0);
	vec3 paper = mix(vec3(0.73, 0.85, 0.97), vec3(1.0), smoothstep(-0.03, 0.0, -local.z));
	paper = mix(paper, vec3(0.35,0.54,0.74), 0.48 * ridge);
	float stripe = 1.0 - smoothstep(0.016,0.022,abs(along - 0.14));
	paper = mix(paper, vec3(1.0,0.32,0.13), stripe);
	ALBEDO = mix(vec3(0.28,0.46,0.65), paper, wing);
}
