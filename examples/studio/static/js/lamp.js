// The visitor's lamp. Each [data-lamp] scene holds one painting; this draws it
// with WebGL in near darkness and lights it around the pointer, so the brush
// strokes catch the light. Until a pointer moves, and on touch screens, the
// lamp drifts along a slow path. Without WebGL, or with reduced motion, the
// scene keeps the lit still that site.css draws.
const reduced = matchMedia("(prefers-reduced-motion: reduce)");

const VERTEX = `
attribute vec2 corner;
varying vec2 at;
void main() {
  at = vec2(corner.x, 1.0 - corner.y);
  gl_Position = vec4(corner * 2.0 - 1.0, 0.0, 1.0);
}`;

const FRAGMENT = `
#ifdef GL_FRAGMENT_PRECISION_HIGH
precision highp float;
#else
precision mediump float;
#endif
varying vec2 at;
uniform sampler2D painting;
uniform vec4 crop;    // picture = at * crop.xy + crop.zw
uniform vec2 size;    // canvas size in CSS pixels
uniform vec2 texel;   // one CSS pixel, in the picture
uniform vec2 flame;   // CSS pixels
uniform float reach;  // CSS pixels
uniform float glow;   // flicker, around 1
uniform float time;
uniform vec4 sea;     // horizon, hull left, hull right, hull waterline

const vec3 LUMA = vec3(0.30, 0.59, 0.11);
const vec3 LAMP = vec3(1.30, 0.88, 0.48);

vec3 paint(vec2 p) { vec3 c = texture2D(painting, p).rgb; return c * c; }
float height(vec2 p) { return dot(texture2D(painting, p).rgb, LUMA); }

float chance(vec2 p) { return fract(sin(dot(p, vec2(127.1, 311.7))) * 43758.5453); }
float noise(vec2 p) {
  vec2 i = floor(p), f = fract(p);
  f = f * f * (3.0 - 2.0 * f);
  return mix(mix(chance(i), chance(i + vec2(1.0, 0.0)), f.x),
             mix(chance(i + vec2(0.0, 1.0)), chance(i + vec2(1.0, 1.0)), f.x), f.y);
}

float water(vec2 p) {
  if (sea.w == 0.0) return 0.0;
  float hull = smoothstep(sea.y - 0.03, sea.y, p.x) * smoothstep(sea.z + 0.05, sea.z, p.x);
  float line = mix(sea.x, sea.w, hull);
  return smoothstep(line, line + 0.05, p.y);
}

void main() {
  vec2 p = at * crop.xy + crop.zw;
  float wet = water(p);
  p.x += wet * (sin(p.y * 240.0 - time * 1.5 + 1.6 * sin(p.x * 21.0 + time * 0.5)) * 0.0011
              + sin(p.y * 83.0 + time * 0.8 + p.x * 27.0) * 0.0014);
  vec3 c = paint(p);

  // The night: cool and close to black, except paint that is itself alight.
  float grey = dot(c, LUMA);
  float burning = smoothstep(0.10, 0.42, c.r - c.b * 1.3);
  vec3 night = mix(vec3(grey), c, 0.5) * vec3(0.052, 0.086, 0.150) + c * burning * vec3(0.66, 0.74, 0.8);

  // The lamp: soft falloff, raking across the strokes.
  vec2 away = at * size - flame;
  float r = length(away) / reach;
  float fall = smoothstep(1.55, 0.0, r) / (1.0 + 2.6 * r * r) * glow;
  vec2 slope = vec2(height(p + vec2(texel.x * 1.6, 0.0)) - height(p - vec2(texel.x * 1.6, 0.0)),
                    height(p + vec2(0.0, texel.y * 1.6)) - height(p - vec2(0.0, texel.y * 1.6)));
  vec3 stroke = normalize(vec3(-slope * 3.2, 1.0));
  vec3 toLamp = normalize(vec3(-away / reach, 0.62));
  float rake = 0.35 + 0.75 * max(dot(stroke, toLamp), 0.0) / max(toLamp.z, 0.45);
  vec3 tint = mix(LAMP, vec3(1.12, 0.98, 0.80), smoothstep(0.10, 0.95, r));
  // Paint that already glows keeps its own yellow and only brightens a little.
  vec3 warmed = mix(c, grey * vec3(1.35, 0.92, 0.50), 0.55 * smoothstep(0.75, 0.0, r));
  vec3 lit = warmed * mix(tint * 1.95, vec3(0.55, 0.62, 0.70), burning) * rake * fall;

  // Its reflection: short strokes that open and close on the painted waves.
  float below = away.y / reach;
  float spread = away.x / (reach * (0.07 + 0.13 * max(below, 0.0)));
  float waves = noise(vec2(p.x * 26.0 + time * 0.22, p.y * 150.0 - time * 0.9)) * 0.62
              + noise(vec2(p.x * 70.0 - time * 0.30, p.y * 340.0 + time * 0.5)) * 0.38;
  float ripple = smoothstep(0.52, 0.66, waves + 0.35 * (height(p) - 0.2));
  float streak = wet * exp(-spread * spread) * smoothstep(0.0, 0.25, below) * exp(-1.6 * max(below, 0.0));
  vec3 mirror = vec3(1.0, 0.56, 0.17) * streak * ripple * 0.34 * glow;

  vec3 air = vec3(1.0, 0.60, 0.24) * 0.035 * exp(-5.0 * r * r) * glow;
  vec3 light = night + lit + mirror + air;
  light = light / (1.0 + max(max(light.r, max(light.g, light.b)) - 0.75, 0.0));
  float grain = chance(gl_FragCoord.xy) - 0.5;
  gl_FragColor = vec4(sqrt(light) + grain / 160.0, 1.0);
}`;

function program(gl) {
  const linked = gl.createProgram();
  for (const [type, source] of [[gl.VERTEX_SHADER, VERTEX], [gl.FRAGMENT_SHADER, FRAGMENT]]) {
    const shader = gl.createShader(type);
    gl.shaderSource(shader, source);
    gl.compileShader(shader);
    gl.attachShader(linked, shader);
  }
  gl.bindAttribLocation(linked, 0, "corner");
  gl.linkProgram(linked);
  if (!gl.getProgramParameter(linked, gl.LINK_STATUS)) {
    throw new Error("lamp shader: " + gl.getProgramInfoLog(linked));
  }
  return linked;
}

// The picture's crop is the img element's own object-fit: cover, read from CSS.
function cropOf(image, width, height) {
  const [fx, fy] = getComputedStyle(image).objectPosition.split(" ").map((v) => parseFloat(v) / 100);
  const scale = Math.max(width / image.naturalWidth, height / image.naturalHeight);
  const w = width / (image.naturalWidth * scale);
  const h = height / (image.naturalHeight * scale);
  return [w, h, (1 - w) * fx, (1 - h) * fy];
}

function light(scene) {
  const image = scene.querySelector("img");
  const lettering = scene.querySelector("[data-lit]");
  const canvas = document.createElement("canvas");
  canvas.className = "scene-canvas";
  canvas.setAttribute("aria-hidden", "true");
  const gl = canvas.getContext("webgl", { alpha: false, antialias: false, powerPreference: "low-power" });
  if (!gl) return;

  const linked = program(gl);
  gl.useProgram(linked);
  gl.bindBuffer(gl.ARRAY_BUFFER, gl.createBuffer());
  gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([0, 0, 1, 0, 0, 1, 1, 1]), gl.STATIC_DRAW);
  gl.enableVertexAttribArray(0);
  gl.vertexAttribPointer(0, 2, gl.FLOAT, false, 0, 0);
  gl.bindTexture(gl.TEXTURE_2D, gl.createTexture());
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
  gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGB, gl.RGB, gl.UNSIGNED_BYTE, image);
  const at = Object.fromEntries(["crop", "size", "texel", "flame", "reach", "glow", "time", "sea"]
    .map((name) => [name, gl.getUniformLocation(linked, name)]));
  gl.uniform4fv(at.sea, (scene.dataset.sea || "0 0 0 0").split(" ").map(Number));

  const lantern = document.createElement("span");
  lantern.className = "carried-lantern";
  lantern.setAttribute("aria-hidden", "true");
  image.after(canvas, lantern);

  let width = 0, height = 0, reach = 0, letters = { x: 0, y: 0 };
  function measure() {
    width = canvas.clientWidth;
    height = canvas.clientHeight;
    const density = Math.min(devicePixelRatio, 1.5);
    canvas.width = Math.round(width * density);
    canvas.height = Math.round(height * density);
    gl.viewport(0, 0, canvas.width, canvas.height);
    reach = Math.max(300, Math.min(620, 0.36 * Math.max(width, height * 0.9)));
    const crop = cropOf(image, width, height);
    gl.uniform4fv(at.crop, crop);
    gl.uniform2f(at.size, width, height);
    gl.uniform2f(at.texel, crop[0] / width, crop[1] / height);
    gl.uniform1f(at.reach, reach);
    if (lettering) {
      const box = lettering.getBoundingClientRect();
      const frame = scene.getBoundingClientRect();
      letters = { x: box.left - frame.left, y: box.top - frame.top };
    }
  }

  // carried: a mouse or pen holds the lantern by its ring. touched: a finger
  // calls the light over for a moment. Otherwise it drifts.
  let carried = false, touchedUntil = 0;
  const hand = { x: 0, y: 0 };
  const hold = { x: 0, y: 0, vx: 0 };
  const swing = { angle: 0, speed: 0 };
  const flame = { x: 0, y: 0 };
  const drop = 98; // ring to flame, in the lantern's CSS size

  function point(event) {
    const frame = scene.getBoundingClientRect();
    hand.x = event.clientX - frame.left;
    hand.y = event.clientY - frame.top;
    if (event.pointerType === "touch") {
      touchedUntil = performance.now() + 4000;
      return;
    }
    if (!carried) {
      carried = true;
      hold.x = hand.x;
      hold.y = hand.y;
      hold.vx = 0;
      scene.classList.add("is-carrying");
    }
  }
  scene.addEventListener("pointermove", point, { passive: true });
  scene.addEventListener("pointerdown", point, { passive: true });
  scene.addEventListener("pointerleave", () => {
    carried = false;
    scene.classList.remove("is-carrying");
  });

  function driftAt(t) {
    return {
      x: width * (0.55 + 0.33 * Math.cos(t * 0.19)),
      y: height * (0.42 + 0.17 * Math.sin(t * 0.31)),
    };
  }

  let frame = 0, last = 0, clock = 0, visible = false;
  function draw(now) {
    frame = requestAnimationFrame(draw);
    const dt = Math.min(0.05, (now - last) / 1000 || 0.016);
    last = now;
    clock += dt;
    let ease = 1 - Math.exp(-dt * 1.6);
    let goal = now < touchedUntil ? hand : driftAt(clock);
    if (carried) {
      const before = hold.vx;
      const follow = 1 - Math.exp(-dt * 22);
      const step = (hand.x - hold.x) * follow;
      hold.vx = step / dt;
      hold.x += step;
      hold.y += (hand.y - hold.y) * follow;
      const push = Math.max(-9000, Math.min(9000, (hold.vx - before) / dt));
      swing.speed += (-52 * Math.sin(swing.angle) - 2.6 * swing.speed - push * 0.0042) * dt;
      swing.angle = Math.max(-1, Math.min(1, swing.angle + swing.speed * dt));
      lantern.style.transform = `translate(${hold.x}px, ${hold.y}px) rotate(${swing.angle}rad)`;
      goal = { x: hold.x - Math.sin(swing.angle) * drop, y: hold.y + Math.cos(swing.angle) * drop };
      ease = 1 - Math.exp(-dt * 18);
    }
    flame.x += (goal.x - flame.x) * ease;
    flame.y += (goal.y - flame.y) * ease;
    const glow = 1 + 0.045 * Math.sin(clock * 7.3) + 0.03 * Math.sin(clock * 12.7 + 1.3) + 0.03 * Math.sin(clock * 3.1);
    gl.uniform2f(at.flame, flame.x, flame.y);
    gl.uniform1f(at.glow, glow);
    gl.uniform1f(at.time, clock);
    gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
    if (lettering) {
      lettering.style.setProperty("--lamp-x", `${flame.x - letters.x}px`);
      lettering.style.setProperty("--lamp-y", `${flame.y - letters.y}px`);
    }
  }

  function run() {
    const go = visible && !document.hidden && !reduced.matches && !gl.isContextLost();
    scene.classList.toggle("is-lit", !reduced.matches && !gl.isContextLost());
    if (go && !frame) {
      last = performance.now();
      frame = requestAnimationFrame(draw);
    } else if (!go && frame) {
      cancelAnimationFrame(frame);
      frame = 0;
    }
    if (reduced.matches && lettering) {
      lettering.style.removeProperty("--lamp-x");
      lettering.style.removeProperty("--lamp-y");
    }
  }

  measure();
  Object.assign(flame, driftAt(0));
  new ResizeObserver(measure).observe(scene);
  document.fonts.ready.then(measure);
  new IntersectionObserver(([entry]) => {
    visible = entry.isIntersecting;
    run();
  }).observe(scene);
  document.addEventListener("visibilitychange", run);
  reduced.addEventListener("change", run);
  canvas.addEventListener("webglcontextlost", run); // the still shows again
}

for (const scene of document.querySelectorAll("[data-lamp]")) {
  const image = scene.querySelector("img");
  // A painting that fails to load or decode leaves the still, or its alt text.
  image.decode().then(() => light(scene)).catch((error) => console.warn("lamp:", error));
}
