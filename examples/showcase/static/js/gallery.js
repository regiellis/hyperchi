import * as THREE from "./three/three.module.js";
import { mountStage } from "./stage.js";

// Screenshots change through a lens: a ring opens from the pointer and bends
// both images where it passes. The <img> under the canvas stays current, so
// the section reads the same with motion off or without WebGL.
function create() {
  const blank = new THREE.DataTexture(new Uint8Array([23, 25, 25, 255]), 1, 1);
  blank.needsUpdate = true;
  const uniforms = {
    before: { value: blank },
    after: { value: blank },
    progress: { value: 1 },
    aspect: { value: 1.6 },
    focus: { value: new THREE.Vector2(0.5, 0.5) },
  };
  const material = new THREE.ShaderMaterial({
    uniforms,
    vertexShader: `
      varying vec2 at;
      void main() { at = uv; gl_Position = vec4(position.xy, 0., 1.); }
    `,
    fragmentShader: `
      uniform sampler2D before, after;
      uniform float progress, aspect;
      uniform vec2 focus;
      varying vec2 at;
      void main() {
        vec2 stretch = vec2(aspect, 1.);
        vec2 from = (at - focus) * stretch;
        float far = length(max(focus, 1. - focus) * stretch) + .3;
        float reach = length(from) - progress * far;
        float bend = exp(-abs(reach) * 9.) * (1. - progress);
        vec2 shift = normalize(from + .0001) / stretch * bend * .16 * sign(reach);
        vec2 p = clamp(at + shift, 0., 1.);
        float split = bend * .012;
        vec3 color;
        if (reach < 0.) {
          color = vec3(texture2D(after, p + vec2(split, 0.)).r, texture2D(after, p).g, texture2D(after, p - vec2(split, 0.)).b);
        } else {
          color = vec3(texture2D(before, p + vec2(split, 0.)).r, texture2D(before, p).g, texture2D(before, p - vec2(split, 0.)).b);
        }
        color += vec3(.93, .5, .3) * exp(-abs(reach) * 60.) * (1. - progress) * 1.4;
        gl_FragColor = vec4(color, 1.);
      }
    `,
  });
  const plane = new THREE.PlaneGeometry(2, 2);
  const scene = new THREE.Scene();
  scene.add(new THREE.Mesh(plane, material));
  return {
    scene,
    uniforms,
    camera: new THREE.Camera(),
    resize(width, height) {
      uniforms.aspect.value = width / height;
    },
    update(delta) {
      if (uniforms.progress.value >= 1) return false;
      uniforms.progress.value = Math.min(1, uniforms.progress.value + delta * 1.15);
      return true;
    },
    dispose() {
      material.dispose();
      plane.dispose();
      blank.dispose();
    },
  };
}

export default function mount(host) {
  const stage = mountStage(host, create, { interval: 15 });
  if (!stage) return null;
  const { uniforms } = stage.part;
  const loader = new THREE.TextureLoader();
  const textures = new Map();
  const load = (src) => {
    if (!textures.has(src)) {
      textures.set(src, loader.loadAsync(src).then((texture) => {
        texture.minFilter = THREE.LinearFilter;
        texture.generateMipmaps = false;
        return texture;
      }));
    }
    return textures.get(src);
  };
  let wanted = "";
  async function show(src, focus) {
    if (src === wanted) return;
    const first = wanted === "";
    wanted = src;
    let texture;
    try {
      texture = await load(src);
    } catch {
      return; // the <img> still shows it
    }
    if (src !== wanted) return;
    uniforms.before.value = first ? texture : uniforms.after.value;
    uniforms.after.value = texture;
    uniforms.progress.value = first || document.documentElement.dataset.motion === "paused" ? 1 : 0;
    if (focus) uniforms.focus.value.copy(focus);
    stage.redraw();
    host.classList.add("loaded");
  }
  show(host.querySelector("img").src);
  document.addEventListener("hyperchi:showcase", (event) => {
    const { src, y } = event.detail;
    show(src, new THREE.Vector2(0, 1 - Math.min(1, Math.max(0, y))));
  });
  return stage;
}
