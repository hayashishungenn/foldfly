shader_type sky;
uniform sampler2D field : repeat_enable, filter_linear_mipmap;
uniform bool night;

void sky() {
	vec3 ray = EYEDIR;
	float h = max(ray.y, 0.0);
	vec3 horizon = night ? vec3(0.32,0.41,0.64) : vec3(0.91,0.97,1.0);
	vec3 zenith = night ? vec3(0.028,0.066,0.2) : vec3(0.105,0.47,0.90);
	vec3 air = mix(horizon, zenith, 1.0 - exp(-h * 4.6));
	float light = max(dot(ray,normalize(vec3(0.84,0.43,-0.52))),0.0);
	air += pow(light, 16.0) * (night ? 0.065 : 0.18);
	if (h > 0.015) {
		vec2 uv = ray.xz / (h + 0.13);
		// Look through a shallow layer, from its grey base to its bright crown.
		float opacity = 0.0;
		float illumination = 0.0;
		for (int i = 0; i < 9; i++) {
			float f = float(i) / 8.0;
			vec2 p = uv * (0.128 + f * 0.012);
			float density = textureLod(field,p,0.55).r;
			density += (textureLod(field,p*3.15,1.2).r - 0.5) * 0.16;
			float cover = smoothstep(0.55,0.72,density - 0.45 * (f - 0.33) * (f - 0.33));
			float portion = (1.0-opacity) * cover * 0.74;
			illumination += portion * (0.36 + f * 1.18);
			opacity += portion;
		}
		vec3 base = night ? vec3(0.15,0.21,0.39) : vec3(0.65,0.80,0.96);
		vec3 sunlit = night ? vec3(0.42,0.55,0.76) : vec3(1.15,1.12,1.06);
		vec3 clouds = mix(base, sunlit, min(1.0, illumination / max(opacity,0.001)));
		air = mix(air, clouds, opacity * smoothstep(0.02,0.11,h));
	}
	COLOR = air;
}
