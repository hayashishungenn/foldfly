shader_type spatial;
render_mode unshaded, cull_disabled;
uniform sampler2D field : repeat_enable, filter_linear_mipmap;
uniform bool night;
uniform bool water;
uniform bool meadow;
uniform float wind_time;
varying vec3 world;
varying vec3 paint;

void vertex() {
	world = (MODEL_MATRIX * vec4(VERTEX,1.0)).xyz;
	paint = COLOR.rgb;
}

void fragment() {
	vec2 p = world.xz;
	float range_m = length(world - CAMERA_POSITION_WORLD);
	float clouds = texture(field,p * 0.013).r;
	vec3 tint = paint;
	if (water) {
		vec2 ripple = p * vec2(0.21,0.021);
		float ripple1 = texture(field,ripple + wind_time * 0.022).r;
		float ripple2 = texture(field,ripple * 1.7 - wind_time * 0.03).r;
		float fresnel = pow(1.0 - abs(normalize(world - CAMERA_POSITION_WORLD).y), 3.0);
		tint = mix(vec3(0.03,0.63,0.73),vec3(0.62,0.88,0.99),fresnel);
		tint += (ripple1 - 0.5) * 0.12 + smoothstep(1.25,1.55,ripple1+ripple2)*0.61;
	} else {
		float grain = texture(field,p * 0.43).r;
		if (meadow) {
			float grass = texture(field,p * vec2(0.5,1.56)).r;
			float mowing = smoothstep(-0.12,0.12,sin(world.x*0.68));
			tint = mix(vec3(0.27,0.59,0.31),vec3(0.81,0.91,0.44),grass*0.36+clouds*0.45+mowing*0.07);
		}
		vec3 n = normalize(cross(dFdx(world),dFdy(world)));
		if (n.y < 0.0) { n = -n; }
		float rock = smoothstep(0.22,0.74,1.0 - n.y) * smoothstep(5.0,22.0,world.y);
		tint = mix(tint, vec3(0.32,0.43,0.58),rock);
		float snow = smoothstep(39.0,48.0, world.y + 10.0*clouds + grain*4.0 + n.y*4.0);
		tint = mix(tint,vec3(0.95,0.98,1.0),snow);
		float sun = 0.80 + 0.24 * dot(n,normalize(vec3(-0.31,0.75,-0.58)));
		tint *= sun + (clouds - 0.5)*0.26 + (grain-0.5)*0.12;
	}
	float fog = 1.0-exp(-range_m * 0.0065);
	tint = mix(tint,vec3(0.79,0.91,1.0),fog);
	if (night) { tint = tint * vec3(0.30,0.39,0.57) + vec3(0.00,0.01,0.065); }
	ALBEDO = tint;
}
