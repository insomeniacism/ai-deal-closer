// Gradien bergerak untuk hero, fitur, platform, dan penutup.
export const vertex = `#version 300 es
in vec2 a_position;
out vec2 v_uv;
void main() { v_uv = a_position * 0.5 + 0.5; gl_Position = vec4(a_position, 0.0, 1.0); }`;

export const gradient = `#version 300 es
precision highp float;
in vec2 v_uv;
out vec4 fragColor;
uniform vec3 u_colors[3];
uniform float u_seed, u_time, u_pixelRatio;
uniform vec2 u_resolution;
uniform sampler2D u_push;
uniform float u_liquid;
uniform int u_count;
uniform vec4 u_drops[32]; // tiap klik: posisi, umur dalam detik, geseran fase

const float TAU = 6.28318530;
const float SPEED = 0.51, SCALE = 0.37, TURB = 0.49, WAVE = 5.0, DITHER = 0.06, EXPOSURE = 1.1, CONTRAST = 1.1;

uvec3 hash3(uvec3 v) {
  v = v * 1664525u + 1013904223u;
  v.x += v.y * v.z; v.y += v.z * v.x; v.z += v.x * v.y;
  v ^= v >> 16u;
  v.x += v.y * v.z; v.y += v.z * v.x; v.z += v.x * v.y;
  return v;
}
vec3 seedRandom(float s) {
  return vec3(hash3(uvec3(floatBitsToUint(s), floatBitsToUint(s * 1.5 + 7.31), floatBitsToUint(s * 2.7 + 13.37)))) / float(0xFFFFFFFFu);
}
vec3 toLinear(vec3 c) { return pow(c, vec3(2.2)); }
vec3 toSrgb(vec3 c) { return pow(clamp(c, 0.0, 1.0), vec3(0.4545)); }
vec3 toOklab(vec3 c) {
  float l = pow(max(0.4122214708 * c.r + 0.5363325363 * c.g + 0.0514459929 * c.b, 0.0), 1.0 / 3.0);
  float m = pow(max(0.2119034982 * c.r + 0.6806995451 * c.g + 0.1073969566 * c.b, 0.0), 1.0 / 3.0);
  float s = pow(max(0.0883024619 * c.r + 0.2817188376 * c.g + 0.6299787005 * c.b, 0.0), 1.0 / 3.0);
  return vec3(0.2104542553 * l + 0.7936177850 * m - 0.0040720468 * s, 1.9779984951 * l - 2.4285922050 * m + 0.4505937099 * s, 0.0259040371 * l + 0.7827717662 * m - 0.8086757660 * s);
}
vec3 fromOklab(vec3 c) {
  float l = c.x + 0.3963377774 * c.y + 0.2158037573 * c.z;
  float m = c.x - 0.1055613458 * c.y - 0.0638541728 * c.z;
  float s = c.x - 0.0894841775 * c.y - 1.2914855480 * c.z;
  l = l * l * l; m = m * m * m; s = s * s * s;
  return vec3(4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s, -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s, -0.0041960863 * l - 0.7034186147 * m + 1.7076147010 * s);
}
// Campur dua warna di ruang LCH supaya peralihannya tetap jenuh.
vec3 mixLch(vec3 a, vec3 b, float t) {
  vec3 p = vec3(a.x, length(a.yz), atan(a.z, a.y)), q = vec3(b.x, length(b.yz), atan(b.z, b.y));
  if (p.y < 0.05) p.z = q.z;
  if (q.y < 0.05) q.z = p.z;
  float dh = q.z - p.z;
  if (dh > 3.14159265) dh -= TAU;
  if (dh < -3.14159265) dh += TAU;
  float c = mix(p.y, q.y, t), h = p.z + dh * t;
  return vec3(mix(p.x, q.x, t), c * cos(h), c * sin(h));
}
vec3 palette(float t) {
  t = clamp(t, 0.0, 1.0) * 2.0;
  int i = min(int(floor(t)), 1);
  return fromOklab(mixLch(toOklab(toLinear(u_colors[i])), toOklab(toLinear(u_colors[i + 1])), clamp(t - float(i), 0.0, 1.0)));
}
vec3 gamut(vec3 c) {
  if (min(c.r, min(c.g, c.b)) >= 0.0 && max(c.r, max(c.g, c.b)) <= 1.0) return c;
  vec3 lab = toOklab(max(c, 0.0));
  float L = clamp(lab.x, 0.0, 1.0), C = length(lab.yz), h = atan(lab.z, lab.y);
  float top = 0.4 * (1.0 - pow(abs(2.0 * L - 1.0), 2.0)), knee = top * 0.7;
  if (C > knee) C = knee + (top - knee) * tanh(min((C - knee) / (top - knee + 0.001), 10.0));
  return clamp(fromOklab(vec3(L, C * cos(h), C * sin(h))), 0.0, 1.0);
}
// Riak klik dan arus kursor: xy menggeser pola, z terang-gelap permukaannya.
vec3 surface() {
  vec2 fix = vec2(u_resolution.x / u_resolution.y, 1.0), light = vec2(-0.6, 0.8), shift = vec2(0.0);
  vec2 px = vec2(2.0) / vec2(textureSize(u_push, 0));
  vec2 slope = vec2(
    length(texture(u_push, v_uv + vec2(px.x, 0.0)).xy) - length(texture(u_push, v_uv - vec2(px.x, 0.0)).xy),
    length(texture(u_push, v_uv + vec2(0.0, px.y)).xy) - length(texture(u_push, v_uv - vec2(0.0, px.y)).xy));
  float shade = -dot(slope, light) * 1.6;
  vec3 waves = vec3(0.0);
  float total = 0.0;
  for (int i = 0; i < u_count; i++) {
    vec4 drop = u_drops[i];
    vec2 to = (v_uv - drop.xy) * fix;
    float dist = length(to), off = dist - drop.z * 0.42, width = 0.07 + drop.z * 0.05;
    if (abs(off) > width * 2.6) continue;
    float power = exp(-off * off / (width * width)) * exp(-drop.z * 1.15) * smoothstep(0.0, 0.12, drop.z) * (1.0 - smoothstep(2.0, 2.8, drop.z));
    float wave = sin((off - drop.w) * 34.0) * power * smoothstep(0.0, 0.05, dist);
    vec2 dir = to / max(dist, 1e-3);
    waves += vec3(dir * 0.12, dot(dir, light) * 0.2) * wave;
    total += power;
  }
  // Makin banyak riak bertumpuk makin diredam, jadi klik beruntun mengalir dan tidak berkedip.
  waves /= 1.0 + 2.2 * max(total - 0.6, 0.0);
  shift = waves.xy;
  shade += waves.z;
  return vec3(shift, 0.16 * tanh(shade / 0.16));
}
void main() {
  vec2 frag = v_uv * u_resolution;
  vec2 p = (frag * 2.0 - u_resolution) / u_resolution.y;
  vec3 wet = u_liquid > 0.0 ? surface() : vec3(0.0);
  p -= wet.xy;
  float t = u_time * 0.3 * SPEED;
  vec3 o1 = seedRandom(u_seed), o2 = seedRandom(u_seed + 100.0);
  float ang = u_seed * 2.3999632;
  vec2 phase = (o2.xy - 0.5) * TAU;
  mat2 rot = mat2(cos(ang), -sin(ang), sin(ang), cos(ang));
  p = rot * p - rot * texture(u_push, v_uv).xy * 2.0;
  vec2 cell = floor(frag / u_pixelRatio);
  float grain = fract(sin(dot(cell, vec2(12.9898, 78.233))) * 43758.5453);

  float total = 0.0, weight = 0.0;
  for (float i = 1.0; i < 4.0; i++) {
    float e = i / 4.0;
    vec2 q = p * SCALE;
    q += TURB * sin(q.yx * 0.1 * 2.0 + t + phase + o1.xy * 2.0) / 2.0;
    float a = phase.x + cos(2.0 + phase.y * 1.2 + q.x * 2.0 - t + o2.z);
    float d = phase.y + sin(2.0 * q.y + a + o1.z + t + o2.y);
    float w = smoothstep(0.0, 0.5, e) * smoothstep(1.0, 0.5, e);
    total += (0.5 + 0.5 * sin(length(q.yx + vec2(a, d) * 0.2) * WAVE + i * i + o1.x)) * w;
    weight += w;
  }
  float v = clamp((total / weight - 0.3) / 0.4, 0.0, 1.0);
  vec3 col = palette(clamp(v + (grain - 0.5) * DITHER, 0.0, 1.0)) * EXPOSURE;
  vec3 lab = toOklab(col);
  lab.x = clamp((lab.x - 0.5) * CONTRAST + 0.5 + wet.z, 0.0, 1.0);
  fragColor = vec4(toSrgb(gamut(fromOklab(lab))), 1.0);
}`;

// Jejak kursor: gerakan mouse mendorong pola gradien lalu perlahan memudar.
export const push = `#version 300 es
precision highp float;
in vec2 v_uv;
out vec4 fragColor;
uniform sampler2D u_push;
uniform vec2 u_resolution;
uniform vec4 u_mouse;
uniform float u_dt, u_hover, u_liquid, u_tap;
void main() {
  vec2 fix = vec2(u_resolution.x / u_resolution.y, 1.0), px = 1.0 / u_resolution;
  vec4 prev = texture(u_push, v_uv);
  // Mode cair: arus ikut membawa dirinya sendiri, jadi jejaknya mengalir dan tidak hanya memudar.
  prev.xy = mix(prev.xy, texture(u_push, v_uv - prev.xy / fix * u_dt * 1.6).xy, u_liquid);
  vec2 near = (texture(u_push, v_uv - vec2(px.x, 0.0)).xy + texture(u_push, v_uv + vec2(px.x, 0.0)).xy + texture(u_push, v_uv - vec2(0.0, px.y)).xy + texture(u_push, v_uv + vec2(0.0, px.y)).xy) * 0.25;
  float r = clamp(u_dt * 60.0, 0.0, 3.0);
  vec2 field = mix(prev.xy, near, 0.12) * pow(mix(0.95875, 0.977, u_liquid), r);
  vec2 vel = mix(prev.zw, u_mouse.zw * fix * u_hover, 1.0 - pow(0.75, r));
  float speed = length(vel), moving = 1.0 - exp(-speed / max(u_dt, 1e-4) * 0.5);
  vec2 dir = speed > 1e-5 ? vel / speed : vec2(1.0, 0.0), to = (v_uv - u_mouse.xy) * fix;
  float size = mix(0.07, 0.13, u_liquid);
  float along = dot(to, dir) / (size * (1.0 + 0.5 * moving)), across = dot(to, vec2(-dir.y, dir.x)) / size;
  field += vel * exp(-(along * along + across * across)) * mix(0.05, 1.1, u_liquid) * u_hover;
  field += to * exp(-dot(to, to) / 0.02) * u_tap * (1.0 - smoothstep(0.02, 0.08, length(field)));
  fragColor = vec4(clamp(field, -1.0, 1.0), vel);
}`;
