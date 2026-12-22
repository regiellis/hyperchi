import * as THREE from './three/three.module.js';

const mount = document.getElementById('track-scene');
if (mount) initCircuit(mount);

function initCircuit(mount) {
  const tokens = getComputedStyle(document.documentElement);
  const color = name => tokens.getPropertyValue(name).trim();
  let renderer;
  try { renderer = new THREE.WebGLRenderer({antialias: true, alpha: true}); }
  catch { return; } // Keep the SVG and server-backed discipline links available.
  const scene = new THREE.Scene();
  const camera = new THREE.PerspectiveCamera(35, 1, 0.1, 100);
  const group = new THREE.Group();
  scene.add(group);
  const curve = new THREE.CatmullRomCurve3([
    [-6,0,2],[-7,0,-1],[-5,0,-3],[-1,0,-3],[3,0,-4],[6,0,-2],
    [6,0,2],[4,0,3],[2,0,1],[0,0,1],[-1,0,4],[-3,0,4],[-4,0,2]
  ].map(p => new THREE.Vector3(...p)), true, 'centripetal');
  const points = curve.getPoints(360);
  const materials = [], textures = [];
  // The same worn-paint mask the page lettering uses.
  const paint = new THREE.TextureLoader().load('/static/images/paint.webp', () => render());
  paint.wrapS = paint.wrapT = THREE.RepeatWrapping;
  textures.push(paint);
  const mat = (c, options = {}) => {
    const m = new THREE.MeshBasicMaterial({color: c, side: THREE.DoubleSide, ...options});
    materials.push(m);
    return m;
  };
  function ribbon(width, y, material, from = 0, to = 360) {
    const vertices = [], uvs = [], indices = [];
    for (let i = from; i <= to; i++) {
      const p = points[i], tangent = curve.getTangent(i / 360);
      const normal = new THREE.Vector3(-tangent.z, 0, tangent.x).normalize().multiplyScalar(width / 2);
      for (const side of [1, -1]) {
        const x = p.x + side * normal.x, z = p.z + side * normal.z;
        vertices.push(x, y, z);
        uvs.push(x / 5, z / 5);
      }
      if (i > from) { const n = (i - from) * 2; indices.push(n - 2, n - 1, n, n - 1, n + 1, n); }
    }
    const geometry = new THREE.BufferGeometry();
    geometry.setAttribute('position', new THREE.Float32BufferAttribute(vertices, 3));
    geometry.setAttribute('uv', new THREE.Float32BufferAttribute(uvs, 2));
    geometry.setIndex(indices);
    const mesh = new THREE.Mesh(geometry, material);
    group.add(mesh);
    return mesh;
  }
  const black = mat(color('--black')), yolk = mat(color('--yolk')), white = mat(color('--paint'));
  ribbon(1.02, 0, mat(color('--black'), {transparent: true, opacity: .45}));
  ribbon(.3, .02, mat(color('--paint'), {map: paint, transparent: true}));
  const sectorPaint = mat(color('--yolk'), {map: paint, transparent: true});
  const selected = ribbon(.32, .03, sectorPaint, 0, 120);

  // Start line: two rows of a chequer across the track.
  const start = new THREE.Group(), square = new THREE.PlaneGeometry(.17, .17);
  for (let row = 0; row < 2; row++) for (let column = 0; column < 6; column++) {
    const tile = new THREE.Mesh(square, (row + column) % 2 ? black : white);
    tile.rotation.x = -Math.PI / 2;
    tile.position.set((row - .5) * .17, .04, (column - 2.5) * .17);
    start.add(tile);
  }
  start.position.copy(curve.getPointAt(0));
  start.rotation.y = heading(curve.getTangentAt(0));
  group.add(start);

  // The car, flat and seen from above like the photograph on the home page. Nose along +x.
  const marker = new THREE.Group();
  function part(material, outline, y) {
    const mesh = new THREE.Mesh(new THREE.ShapeGeometry(new THREE.Shape(outline.map(p => new THREE.Vector2(...p)))), material);
    mesh.rotation.x = -Math.PI / 2;
    mesh.position.y = y;
    marker.add(mesh);
  }
  const box = (x, z, w, h) => [[x, z], [x + w, z], [x + w, z + h], [x, z + h]];
  part(mat(color('--black'), {transparent: true, opacity: .5}), box(-.72, -.52, 1.4, .8), .06);
  for (const [x, z] of [[-.62, .2], [-.62, -.38], [.3, .2], [.3, -.38]]) part(black, box(x, z, .28, .18), .1);
  part(black, box(.62, -.34, .14, .68), .1);
  part(black, box(-.82, -.28, .16, .56), .1);
  part(yolk, [[.74, .04], [.2, .09], [.05, .24], [-.3, .25], [-.7, .07], [-.7, -.07], [-.3, -.25], [.05, -.24], [.2, -.09], [.74, -.04]], .12);
  part(black, box(-.12, -.08, .24, .16), .13);
  marker.scale.setScalar(1.15);
  scene.add(marker);
  function heading(tangent) { return Math.atan2(-tangent.z, tangent.x); }
  renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1,1.5));
  renderer.domElement.setAttribute('aria-label','Illustrative racing circuit: a white line on tarmac with a small yellow car moving round it');
  renderer.domElement.setAttribute('role','img');
  mount.querySelector('.track-fallback').setAttribute('hidden','');
  mount.append(renderer.domElement);
  const controls=document.querySelector('.track-controls');controls.hidden=false;
  const play=document.getElementById('track-play'),view=document.getElementById('track-view');
  const progress=document.getElementById('track-progress');
  const reduced=matchMedia('(prefers-reduced-motion: reduce)');
  let playing=!reduced.matches,visible=false,top=false,frame=0,last=0,lap=0,disposed=false;
  function syncPlay(){play.textContent=playing?'Pause lap':'Play lap';play.setAttribute('aria-pressed',String(playing));}
  function positionCamera(){const far=Math.max(.8,1.24/camera.aspect);camera.position.set(0,(top?21:15)*far,(top?.01:15)*far);camera.lookAt(-.4,0,.3);}
  function render(){if(disposed)return;const p=curve.getPointAt(lap%1);marker.position.set(p.x,.05,p.z);marker.rotation.y=heading(curve.getTangentAt(lap%1));renderer.render(scene,camera);}
  function tick(now){frame=0;if(!playing||!visible||document.hidden||disposed)return;if(last)lap+=(now-last)/22000;last=now;progress.textContent=`Lap ${Math.floor(lap)+1}, ${Math.floor((lap%1)*100)}%`;render();frame=requestAnimationFrame(tick);}
  function resume(){cancelAnimationFrame(frame);last=0;if(playing&&visible&&!document.hidden&&!disposed)frame=requestAnimationFrame(tick);}
  function resize(){const r=mount.getBoundingClientRect();if(!r.width||!r.height)return;renderer.setSize(r.width,r.height,false);camera.aspect=r.width/r.height;camera.updateProjectionMatrix();positionCamera();render();}
  play.addEventListener('click',()=>{playing=!playing;syncPlay();resume();});
  view.addEventListener('click',()=>{top=!top;view.textContent=top?'Angled view':'Top view';view.setAttribute('aria-pressed',String(top));positionCamera();render();});
  const sectorNames=['engineering','race-team','manufacturing'];
  document.querySelectorAll('[data-sector]').forEach(link=>link.addEventListener('click',()=>{
    document.querySelectorAll('[data-sector]').forEach(el=>{el.classList.toggle('selected',el===link);el.setAttribute('aria-current',String(el===link));});
    const i=sectorNames.indexOf(link.dataset.sector);
    const next=ribbon(.32,.03,sectorPaint,i*120,(i+1)*120);
    selected.geometry.dispose();selected.geometry=next.geometry;group.remove(next);render();
  }));
  const observer=new IntersectionObserver(entries=>{visible=entries[0].isIntersecting;resume();},{threshold:.1});observer.observe(mount);
  const resizer=new ResizeObserver(resize);resizer.observe(mount);
  document.addEventListener('visibilitychange',resume);
  reduced.addEventListener('change',()=>{if(reduced.matches){playing=false;syncPlay();resume();}});
  // WebGL context loss keeps the static illustration available.
  renderer.domElement.addEventListener('webglcontextlost',event=>{event.preventDefault();playing=false;syncPlay();resume();renderer.domElement.hidden=true;mount.querySelector('.track-fallback').removeAttribute('hidden');controls.hidden=true;});
  window.addEventListener('pagehide',event=>{if(event.persisted){cancelAnimationFrame(frame);return;}disposed=true;cancelAnimationFrame(frame);observer.disconnect();resizer.disconnect();scene.traverse(o=>o.geometry?.dispose());[...materials,...textures].forEach(m=>m.dispose());renderer.dispose();});
  window.addEventListener('pageshow',resume);
  syncPlay();positionCamera();resize();
}
