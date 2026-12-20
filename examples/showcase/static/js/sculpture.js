import * as THREE from "./three/three.module.js";

const host = document.getElementById("sculpture");
const control = document.querySelector(".motion-control");
const reduce = matchMedia("(prefers-reduced-motion: reduce)");
let renderer;
try {
  renderer = new THREE.WebGLRenderer({
    depth: false,
    powerPreference: "low-power",
  });
} catch {
  control.hidden = true;
}

if (renderer) {
  const canvas = renderer.domElement;
  const compact = matchMedia("(max-width: 767px)");
  canvas.setAttribute("aria-hidden", "true");
  host.appendChild(canvas);

  // A repeatable noise field keeps the first frame aligned with the poster.
  const noise = new THREE.DataTexture(
    Uint8Array.from({ length: 256 * 256 }, (_, i) =>
      Math.floor(256 * THREE.MathUtils.seededRandom(i + 1)),
    ),
    256,
    256,
    THREE.RedFormat,
  );
  noise.wrapS = noise.wrapT = THREE.RepeatWrapping;
  noise.magFilter = THREE.LinearFilter;
  noise.minFilter = THREE.LinearMipmapLinearFilter;
  noise.generateMipmaps = true;
  noise.needsUpdate = true;

  const uniforms = {
    grain: { value: noise },
    time: { value: 0 },
    flare: { value: 0 },
    pointer: { value: new THREE.Vector2() },
    center: { value: new THREE.Vector2() },
    span: { value: new THREE.Vector2() },
  };
  const material = new THREE.ShaderMaterial({
    uniforms,
    vertexShader: `
      varying vec2 screen;
      void main() {
        screen = uv;
        gl_Position = vec4(position.xy, 0., 1.);
      }
    `,
    fragmentShader: `
      varying vec2 screen;
      uniform sampler2D grain;
      uniform float time, flare;
      uniform vec2 pointer;
      uniform vec2 center, span;

      float field(vec2 p) {
        return texture2D(grain, p / 256.).r;
      }

      mat2 rotate(float a) {
        return mat2(cos(a), sin(a), -sin(a), cos(a));
      }

      float stars(vec2 p, float density) {
        vec2 cell = floor(p);
        float seed = field(cell + .5);
        vec2 d = fract(p) - .15 - .7 * vec2(field(cell + 41.5), field(cell + 77.5));
        float r = length(d);
        float core = exp(-r * r * density);
        float glint = exp(-min(abs(d.x), abs(d.y)) * 86. - r * 7.);
        return pow(seed, 9.) * (core + step(.985, seed) * (1.1 * glint + .4 * exp(-13. * r)));
      }

      // Sample the gas along an orbit, with finer streaks across the disk.
      float disk(float radius, vec2 orbit) {
        float edge = smoothstep(1.89, 2.18, radius);
        if (edge == 0. || radius > 21.) return 0.;
        // Bound the shear so the texture stays sharp after a long visit.
        float spin = time * .68 + .32 * sin(time + radius * 1.3);
        vec2 flow = rotate(spin + radius * .6) * orbit;
        float r = radius + .07 * field(flow * 3. + radius * 4. + vec2(time, 0.));
        vec2 p = vec2(0., r * 23.) + flow * 4.;
        float gas = field(p * vec2(1., .16)) * .45 + field(p) * .32
                  + field(p * 2.4) * .15 + field(p * 5.) * .08;
        float dust = field(p * vec2(11., 1.8));
        float bands = field(vec2(r * 17., 12.)) + field(vec2(r * 54., 4.));
        float intensity = exp(5.2 * (gas - .5) + 1.25 * (bands - 1.) + dust * .65);
        float falloff = exp(-.93 * (radius - 2.)) + .14 * exp(-.24 * (radius - 2.));
        return edge * intensity * falloff * (1. + flare * .45);
      }

      void main() {
        vec2 p = (screen - center) * span - pointer * .08;
        float r = max(length(p), .001);
        // Deflect the star field most strongly near the ring.
        vec2 sky = p * (1. - .84 / (r * r + .2)) + pointer * .12;
        vec2 cloud = rotate(-.49) * sky * vec2(1.4, 3.);
        float mist = .48 * field(cloud) + .28 * field(cloud * 2.6)
                   + .15 * field(cloud * 7.) + .09 * field(cloud * 22.);
        float dust = field(sky * 95.);
        float haze = pow(mist, 4.) * exp(-.06 * cloud.y * cloud.y) * (.5 + dust);
        float sparks = stars(sky * 5., 520.) + .82 * stars(sky * 13., 145.)
                     + .56 * stars(sky * 34., 45.);
        vec3 space = vec3(.022, .024, .046) + haze * vec3(.87, .56, .56)
                   + sparks * (1. + mist) * vec3(1., .91, .82);

        vec2 q = rotate(-.195 + pointer.x * .04) * p;
        float tilt = .115 + pointer.y * .045;
        vec2 ray = vec2(q.x, q.y / tilt);
        float projected = max(length(ray), .001);
        vec2 orbit = ray / projected;
        // Invert the apparent radius of the far side to bend it over the shadow.
        // The near side crosses in front and hides part of the photon ring.
        float farRadius = r * r / (r * r / projected + .51 * orbit.y * orbit.y);
        float gas = disk(q.y > 0. ? farRadius : projected, orbit);
        float ring = abs(r - 1.);
        float rim = .024 / (ring + .008) + 2.8 * exp(-ring * 210.);
        float shadow = smoothstep(.975, 1., r);
        float light = rim + shadow * .18 * exp(-abs(r - 1.22) * 2.8);
        light += .34 * exp(-abs(q.y) * 5. - abs(q.x) * .3);
        light *= .92 - .46 * q.x / r;
        light *= smoothstep(.85, 1., r);
        float belt = exp(-abs(q.y + .31) * 8. - abs(q.x) * .55);
        float front = 1. - smoothstep(-.16, .12, q.y);
        light += gas * mix(.89 - .42 * q.x / r, 1.78 - .65 * orbit.x, front);
        light += belt * .66;
        vec3 glow = 1. - exp(-light * vec3(1.45, .57, .255));
        vec3 color = space * shadow + glow;
        color += (dust - .5) * .024;
        gl_FragColor = vec4(color, 1.);
      }
    `,
  });
  const scene = new THREE.Scene();
  const camera = new THREE.Camera();
  const plane = new THREE.PlaneGeometry(2, 2);
  scene.add(new THREE.Mesh(plane, material));

  const target = new THREE.Vector2();
  let visible = false;
  let lost = false;
  let paused = host.dataset.paused === "true";
  let lastFrame = null;
  function draw() {
    renderer.render(scene, camera);
  }
  function frame(time) {
    if (lastFrame !== null && time - lastFrame < 32) return;
    const delta =
      lastFrame === null ? 0 : Math.min((time - lastFrame) / 1000, 0.06);
    lastFrame = time;
    uniforms.time.value += delta * (0.32 + uniforms.flare.value * 0.25);
    uniforms.flare.value = Math.max(0, uniforms.flare.value - delta * 0.5);
    uniforms.pointer.value.lerp(target, 1 - Math.exp(-4 * delta));
    draw();
  }
  function updateLoop() {
    lastFrame = null;
    renderer.setAnimationLoop(
      visible && !lost && !document.hidden && !paused && !reduce.matches
        ? frame
        : null,
    );
  }
  const resize = new ResizeObserver(([entry]) => {
    const { width, height } = entry.contentRect;
    if (!width || !height || lost) return;
    // The frame spans the whole hero. Measure both axes in units of the
    // shadow radius so wide and tall viewports keep the ring circular.
    const mobile = compact.matches;
    const radius = mobile ? width / 5.6 : Math.min(width / 9.8, height / 4.3);
    uniforms.span.value.set(width / radius, height / radius);
    uniforms.center.value.set(mobile ? 0.5 : 0.735, mobile ? 0.34 : 0.56);
    renderer.setPixelRatio(
      Math.min(
        devicePixelRatio,
        1.5,
        Math.sqrt((1440 * 1440) / (width * height)),
      ),
    );
    renderer.setSize(width, height, false);
    draw();
    host.classList.add("ready");
  });
  const intersection = new IntersectionObserver(([entry]) => {
    visible = entry.isIntersecting;
    updateLoop();
  });
  const hero = host.closest(".hero");
  hero.addEventListener("pointermove", (event) => {
    const rect = hero.getBoundingClientRect();
    target.set(
      (event.clientX - rect.left) / rect.width - 0.5,
      (event.clientY - rect.top) / rect.height - 0.5,
    );
  });
  hero.addEventListener("pointerleave", () => target.set(0, 0));
  document.addEventListener("hyperchi:motion", (event) => {
    paused = event.detail.paused;
    updateLoop();
  });
  document.addEventListener("hyperchi:request-complete", () => {
    if (!paused && !reduce.matches) uniforms.flare.value = 1;
  });
  document.addEventListener("visibilitychange", updateLoop);
  canvas.addEventListener("webglcontextlost", (event) => {
    event.preventDefault();
    lost = true;
    renderer.setAnimationLoop(null);
    resize.disconnect();
    host.classList.remove("ready");
    control.hidden = true;
  });
  canvas.addEventListener("webglcontextrestored", () => {
    lost = false;
    resize.observe(host);
    control.hidden = false;
    updateLoop();
  });
  window.addEventListener("pagehide", (event) => {
    renderer.setAnimationLoop(null);
    if (!event.persisted) {
      resize.disconnect();
      intersection.disconnect();
      plane.dispose();
      material.dispose();
      noise.dispose();
      renderer.dispose();
    }
  });
  window.addEventListener("pageshow", (event) => {
    if (event.persisted) updateLoop();
  });
  resize.observe(host);
  intersection.observe(host);
}
