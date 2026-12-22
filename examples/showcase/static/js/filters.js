import * as THREE from "./three/three.module.js";

// The names the server accepts (lensFilters in lens.go), in shader order.
export const FILTERS = ["none", "terminal", "halftone", "dither", "signal", "contour"];
const GLYPHS = " .:-~=+>x#%@";

function glyphAtlas() {
  const width = 40;
  const height = 68;
  const canvas = document.createElement("canvas");
  canvas.width = width * GLYPHS.length;
  canvas.height = height;
  const ink = canvas.getContext("2d");
  ink.fillStyle = "#000";
  ink.fillRect(0, 0, canvas.width, height);
  ink.fillStyle = "#fff";
  ink.font = "600 56px ui-monospace, SFMono-Regular, Consolas, monospace";
  ink.textAlign = "center";
  ink.textBaseline = "middle";
  [...GLYPHS].forEach((glyph, i) => ink.fillText(glyph, width * (i + 0.5), height / 2));
  const texture = new THREE.CanvasTexture(canvas);
  texture.minFilter = THREE.LinearFilter;
  texture.generateMipmaps = false;
  return texture;
}

// FilterPass redraws a finished frame through one of the filters. A change of
// filter opens as a circle from the scene's focus, so both run until it closes.
export class FilterPass {
  constructor() {
    this.target = new THREE.WebGLRenderTarget(1, 1, { depthBuffer: false });
    this.glyphs = glyphAtlas();
    this.uniforms = {
      frame: { value: this.target.texture },
      glyphs: { value: this.glyphs },
      glyphCount: { value: GLYPHS.length },
      size: { value: new THREE.Vector2(1, 1) },
      focus: { value: new THREE.Vector2(0.5, 0.5) },
      cell: { value: 9 },
      time: { value: 0 },
      reveal: { value: 1 },
      from: { value: 0 },
      to: { value: 0 },
    };
    this.material = new THREE.ShaderMaterial({
      uniforms: this.uniforms,
      vertexShader: `
        void main() { gl_Position = vec4(position.xy, 0., 1.); }
      `,
      fragmentShader: `
        uniform sampler2D frame, glyphs;
        uniform float glyphCount, cell, time, reveal;
        uniform vec2 size, focus;
        uniform int from, to;

        const vec3 GROUND = vec3(.05, .055, .054);
        const vec3 EMBER = vec3(.40, .17, .09);
        const vec3 ACCENT = vec3(.933, .584, .435);
        const vec3 CREAM = vec3(.933, .918, .89);

        float luma(vec3 c) { return dot(c, vec3(.36, .5, .14)); }
        vec3 at(vec2 px) { return texture2D(frame, px / size).rgb; }
        // Four taps stand in for the average of a cell.
        vec3 block(vec2 middle, vec2 extent) {
          vec2 d = extent * .25;
          return .25 * (at(middle + d) + at(middle - d)
            + at(middle + vec2(d.x, -d.y)) + at(middle + vec2(-d.x, d.y)));
        }
        float hash(float n) { return fract(sin(n * 91.17) * 43758.5453); }

        vec3 terminal(vec2 px) {
          vec2 box = vec2(cell, cell * 1.7);
          vec2 id = floor(px / box);
          vec3 c = block((id + .5) * box, box);
          float level = floor(min(pow(luma(c), .72) * glyphCount * 1.12, glyphCount - 1.));
          vec2 glyph = vec2((level + fract(px.x / box.x)) / glyphCount, fract(px.y / box.y));
          vec3 tint = c / max(max(c.r, max(c.g, c.b)), .001);
          return GROUND * .7 + texture2D(glyphs, glyph).r * tint * (.4 + .75 * luma(c));
        }

        vec3 halftone(vec2 px) {
          mat2 turn = mat2(.866, .5, -.5, .866);
          vec2 p = turn * px / cell;
          vec2 middle = (floor(p) + .5) * cell * turn;
          float light = luma(block(middle, vec2(cell)));
          float edge = 1.2 / cell;
          float dot_ = 1. - smoothstep(-edge, edge, length(fract(p) - .5) - .74 * sqrt(light));
          return mix(GROUND, mix(ACCENT, CREAM, smoothstep(.35, .9, light)), dot_);
        }

        // An 8 x 8 ordered threshold, built from the 2 x 2 pattern 0 2 / 3 1.
        float quad(vec2 p) {
          p = floor(mod(p, 2.));
          return mod(2. * p.x + 3. * p.y, 4.);
        }
        float bayer(vec2 p) {
          return (16. * quad(p) + 4. * quad(p / 2.) + quad(p / 4.) + .5) / 64.;
        }

        vec3 dither(vec2 px) {
          float grain = max(1., floor(cell / 3.));
          vec2 id = floor(px / grain);
          float light = pow(luma(at((id + .5) * grain)), .8);
          float level = floor(light * 4. + bayer(id));
          if (level < 1.) return GROUND;
          if (level < 2.) return EMBER;
          if (level < 3.) return ACCENT;
          return CREAM;
        }

        vec3 signal(vec2 px) {
          float row = floor(px.y / (cell * 2.));
          float beat = floor(time * 9.);
          float tear = step(.955, hash(row + beat * 7.)) * (hash(row * 3. + beat) - .5) * cell * 9.;
          vec2 p = px + vec2(tear + sin(px.y / cell * .35 + time * 3.) * cell * .1, 0.);
          float split = cell * (.35 + abs(tear) * .02);
          vec3 c = vec3(at(p + vec2(split, 0.)).r, at(p).g, at(p - vec2(split, 0.)).b);
          float scan = .74 + .26 * sin(px.y * 6.2832 / max(3., cell * .5));
          return c * scan * 1.15 + ACCENT * .025;
        }

        vec3 contour(vec2 px) {
          // Two rings of taps smooth the dust away, so the lines follow the gas.
          float light = 2. * luma(at(px));
          for (int i = 0; i < 12; i++) {
            float a = float(i) * .5236;
            vec2 d = vec2(cos(a), sin(a)) * cell;
            light += luma(at(px + d * .7)) + luma(at(px + d * 1.5));
          }
          light = sqrt(light / 26.) * 9.;
          float gap = min(fract(light), 1. - fract(light));
          float line = 1. - smoothstep(0., 1.5 * fwidth(light), gap);
          return mix(GROUND, mix(EMBER * 1.5, CREAM, light / 9.), line * smoothstep(2.2, 3.4, light));
        }

        vec3 through(int mode, vec2 px) {
          if (mode == 1) return terminal(px);
          if (mode == 2) return halftone(px);
          if (mode == 3) return dither(px);
          if (mode == 4) return signal(px);
          if (mode == 5) return contour(px);
          return at(px);
        }

        void main() {
          vec2 px = gl_FragCoord.xy;
          if (reveal >= 1.) {
            gl_FragColor = vec4(through(to, px), 1.);
            return;
          }
          float reach = length(max(focus, 1. - focus) * size);
          float ring = distance(px, focus * size) - reveal * reach;
          vec3 color = ring < 0. ? through(to, px) : through(from, px);
          color += ACCENT * exp(-abs(ring) / (cell * 1.5)) * (1. - reveal);
          gl_FragColor = vec4(color, 1.);
        }
      `,
    });
    this.plane = new THREE.PlaneGeometry(2, 2);
    this.scene = new THREE.Scene();
    this.scene.add(new THREE.Mesh(this.plane, this.material));
    this.camera = new THREE.Camera();
  }

  get active() {
    return this.uniforms.to.value !== 0 || this.uniforms.reveal.value < 1;
  }

  // set changes the filter. Without animation the new one covers the frame at once.
  set(name, animated) {
    const next = Math.max(0, FILTERS.indexOf(name));
    if (next === this.uniforms.to.value) return;
    this.uniforms.from.value = this.uniforms.to.value;
    this.uniforms.to.value = next;
    this.uniforms.reveal.value = animated ? 0 : 1;
  }

  resize(width, height) {
    this.target.setSize(width, height);
    this.uniforms.size.value.set(width, height);
  }

  update(delta) {
    this.uniforms.time.value += delta;
    this.uniforms.reveal.value = Math.min(1, this.uniforms.reveal.value + delta * 0.9);
  }

  dispose() {
    this.target.dispose();
    this.glyphs.dispose();
    this.material.dispose();
    this.plane.dispose();
  }
}
