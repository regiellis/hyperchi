import * as THREE from "./three/three.module.js";
import { mountStage } from "./stage.js";

const LANES = 34;
const STEPS = 90;
const POOL = 240;

// The path every request takes: lanes narrow into the ring and open again.
const PATH = `
  uniform vec2 size;
  uniform float time, radius;
  vec2 path(float u, float lane) {
    float away = smoothstep(0., 1., abs(u));
    float spread = mix(radius * .62, size.y * .47, pow(away, 1.35));
    float drift = sin(time * .5 + lane * 7. + u * 5.) * 9. * away * (1. - abs(u) * .4);
    return vec2(u * size.x * .5, lane * spread + drift);
  }
  vec4 place(vec2 p) { return vec4(p / (size * .5), 0., 1.); }
`;

function create() {
  const uniforms = {
    size: { value: new THREE.Vector2(1, 1) },
    time: { value: 0 },
    clock: { value: 0 },
    radius: { value: 60 },
    flash: { value: 0 },
    ratio: { value: 1 },
    ink: { value: new THREE.Color() },
    accent: { value: new THREE.Color() },
  };
  function colors() {
    const css = getComputedStyle(document.documentElement);
    for (const [name, token] of [["ink", "--ink"], ["accent", "--accent"]]) {
      // The shaders write display values straight out, so skip color management.
      uniforms[name].value.setStyle(css.getPropertyValue(token).trim(), THREE.LinearSRGBColorSpace);
    }
  }
  colors();

  const scene = new THREE.Scene();
  const blend = { uniforms, transparent: true, depthTest: false, depthWrite: false };

  const guide = [];
  for (let lane = 0; lane < LANES; lane++) {
    const y = (lane / (LANES - 1)) * 2 - 1;
    for (let step = 0; step < STEPS; step++) {
      guide.push((step / STEPS) * 2 - 1, y, 0, ((step + 1) / STEPS) * 2 - 1, y, 0);
    }
  }
  const guideShape = new THREE.BufferGeometry();
  guideShape.setAttribute("position", new THREE.Float32BufferAttribute(guide, 3));
  const guideInk = new THREE.ShaderMaterial({
    ...blend,
    vertexShader: `
      ${PATH}
      varying float u;
      void main() { u = position.x; gl_Position = place(path(position.x, position.y)); }
    `,
    fragmentShader: `
      uniform vec3 ink, accent;
      varying float u;
      void main() {
        float ends = 1. - smoothstep(.72, 1., abs(u));
        gl_FragColor = vec4(mix(ink, accent, smoothstep(-.04, .04, u)), ends * mix(.2, .42, step(0., u)));
      }
    `,
  });
  const guides = new THREE.LineSegments(guideShape, guideInk);
  guides.frustumCulled = false;

  // One point per request: lane, start time, and direction-independent size.
  const births = new Float32Array(POOL * 3).fill(-100);
  const pulseShape = new THREE.BufferGeometry();
  const birthAttribute = new THREE.BufferAttribute(births, 3).setUsage(THREE.DynamicDrawUsage);
  pulseShape.setAttribute("position", birthAttribute);
  const pulseInk = new THREE.ShaderMaterial({
    ...blend,
    vertexShader: `
      ${PATH}
      uniform float clock, ratio;
      varying float u, live;
      void main() {
        float age = (clock - position.y) / 2.6;
        live = step(0., age) * step(age, 1.);
        // Slow at the ring, where the handler runs.
        float x = age * 2. - 1.;
        u = sign(x) * pow(abs(x), 1.35);
        gl_Position = live > 0. ? place(path(u, position.x)) : vec4(2., 2., 0., 1.);
        gl_PointSize = position.z * ratio;
      }
    `,
    fragmentShader: `
      uniform vec3 ink, accent;
      varying float u, live;
      void main() {
        float d = length(gl_PointCoord - .5) * 2.;
        float a = smoothstep(1., .0, d) * .45 + smoothstep(.42, .3, d);
        gl_FragColor = vec4(mix(ink, accent, step(0., u)), a * live);
      }
    `,
  });
  const pulses = new THREE.Points(pulseShape, pulseInk);
  pulses.frustumCulled = false;

  const plane = new THREE.PlaneGeometry(2, 2);
  const ringInk = new THREE.ShaderMaterial({
    ...blend,
    vertexShader: `
      ${PATH}
      varying vec2 p;
      void main() { p = position.xy * 2.4; gl_Position = place(p * radius); }
    `,
    fragmentShader: `
      uniform vec3 accent;
      uniform float flash;
      varying vec2 p;
      void main() {
        float d = abs(length(p) - 1.);
        float rim = exp(-d * 42.) + (.16 + flash * .5) * exp(-d * 5.);
        gl_FragColor = vec4(accent, rim * (1. - smoothstep(1.9, 2.4, length(p))));
      }
    `,
  });
  const ring = new THREE.Mesh(plane, ringInk);
  ring.frustumCulled = false;
  scene.add(guides, pulses, ring);

  let next = 0;
  const arrivals = [];
  return {
    scene,
    camera: new THREE.Camera(),
    colors,
    // send puts count requests on the line across the next stretch of seconds.
    send(count, over) {
      for (let i = 0; i < count; i++) {
        const start = uniforms.clock.value + (count > 1 ? (over * i) / count : 0);
        births.set([Math.random() * 1.7 - 0.85, start, 13 + Math.random() * 7], next * 3);
        arrivals.push(start + 1.3);
        next = (next + 1) % POOL;
      }
      birthAttribute.needsUpdate = true;
    },
    resize(width, height, ratio) {
      uniforms.size.value.set(width, height);
      uniforms.radius.value = Math.min(height * 0.2, width * 0.09);
      uniforms.ratio.value = ratio;
    },
    update(delta) {
      uniforms.time.value += delta;
      uniforms.clock.value += delta;
      uniforms.flash.value = Math.max(0, uniforms.flash.value - delta * 1.8);
      while (arrivals.length && arrivals[0] <= uniforms.clock.value) {
        arrivals.shift();
        uniforms.flash.value = Math.min(1, uniforms.flash.value + 0.5);
      }
    },
    dispose() {
      for (const part of [guideShape, guideInk, pulseShape, pulseInk, plane, ringInk]) part.dispose();
    },
  };
}

export default function mount(host) {
  const stage = mountStage(host, create, { alpha: true, interval: 15, pixels: 2400 * 900 });
  if (!stage) return null;
  document.addEventListener("hyperchi:request-complete", () => stage.part.send(1, 0));

  // The live strip carries this server's own count of requests in the last
  // second. Each one becomes a dot, up to a bound the eye can follow.
  const strip = document.querySelector("[data-stream]");
  if (strip) {
    new MutationObserver(() => {
      const count = Number.parseInt(strip.querySelector(".val")?.textContent ?? "", 10);
      if (count > 0) stage.part.send(Math.min(count, 40), 1);
    }).observe(strip, { childList: true });
  }
  const repaint = () => {
    stage.part.colors();
    stage.redraw();
  };
  new MutationObserver(repaint).observe(document.documentElement, { attributeFilter: ["data-theme"] });
  matchMedia("(prefers-color-scheme: dark)").addEventListener("change", repaint);
  return stage;
}
