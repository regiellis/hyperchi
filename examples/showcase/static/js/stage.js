import * as THREE from "./three/three.module.js";
import { FilterPass } from "./filters.js";

const reduce = matchMedia("(prefers-reduced-motion: reduce)");

// mountStage gives a scene a canvas and runs it. The loop stops when the host is
// off screen, the tab is hidden, the visitor pauses motion, or reduced motion is
// on; the scene still draws a still frame when something changes.
//
// create(renderer) returns { scene, camera, resize(width, height), update(delta),
// focus, dispose() }. update may return false when the frame has not changed.
export function mountStage(host, create, { interval = 32, pixels = 1440 * 1440, alpha = false } = {}) {
  let renderer;
  try {
    renderer = new THREE.WebGLRenderer({ alpha, depth: false, antialias: alpha, powerPreference: "low-power" });
  } catch {
    return null;
  }
  const canvas = renderer.domElement;
  canvas.setAttribute("aria-hidden", "true");
  host.appendChild(canvas);
  const part = create(renderer);
  const filter = alpha ? null : new FilterPass();
  let visible = false;
  let lost = false;
  let paused = document.documentElement.dataset.motion === "paused";
  let last = null;

  function draw() {
    if (lost) return;
    if (filter?.active) {
      if (part.focus) filter.uniforms.focus.value.copy(part.focus);
      renderer.setRenderTarget(filter.target);
      renderer.render(part.scene, part.camera);
      renderer.setRenderTarget(null);
      renderer.render(filter.scene, filter.camera);
      return;
    }
    renderer.render(part.scene, part.camera);
  }
  const running = () => visible && !lost && !document.hidden && !paused && !reduce.matches;
  function frame(time) {
    if (last !== null && time - last < interval) return;
    const delta = last === null ? 0 : Math.min((time - last) / 1000, 0.06);
    last = time;
    filter?.update(delta);
    if (part.update(delta) !== false || filter?.active) draw();
  }
  function loop() {
    last = null;
    renderer.setAnimationLoop(running() ? frame : null);
  }

  const sizes = new ResizeObserver(([entry]) => {
    const { width, height } = entry.contentRect;
    if (!width || !height || lost) return;
    const ratio = Math.min(devicePixelRatio, alpha ? 2 : 1.5, Math.sqrt(pixels / (width * height)));
    renderer.setPixelRatio(ratio);
    renderer.setSize(width, height, false);
    filter?.resize(canvas.width, canvas.height);
    part.resize(width, height, ratio);
    draw();
    host.classList.add("ready");
  });
  const sight = new IntersectionObserver(([entry]) => {
    visible = entry.isIntersecting;
    // A scene that only draws on change needs a fresh frame when it returns.
    if (visible) draw();
    loop();
  });

  document.addEventListener("hyperchi:motion", (event) => {
    paused = event.detail.paused;
    loop();
  });
  reduce.addEventListener("change", loop);
  document.addEventListener("visibilitychange", loop);
  canvas.addEventListener("webglcontextlost", (event) => {
    event.preventDefault();
    lost = true;
    loop();
    host.classList.remove("ready");
  });
  canvas.addEventListener("webglcontextrestored", () => {
    lost = false;
    sizes.unobserve(host);
    sizes.observe(host);
    loop();
  });
  window.addEventListener("pagehide", (event) => {
    renderer.setAnimationLoop(null);
    if (event.persisted) return;
    sizes.disconnect();
    sight.disconnect();
    part.dispose();
    filter?.dispose();
    renderer.dispose();
  });
  window.addEventListener("pageshow", (event) => {
    if (event.persisted) loop();
  });
  sizes.observe(host);
  sight.observe(host);

  return {
    part,
    // Draws now, running or not: a running scene skips frames its update calls
    // unchanged, so a new texture would otherwise never appear.
    redraw: draw,
    setFilter(name, animated = true) {
      filter?.set(name, animated && running());
      draw();
    },
    setCell(pixels) {
      if (filter) filter.uniforms.cell.value = pixels * renderer.getPixelRatio();
      draw();
    },
  };
}
