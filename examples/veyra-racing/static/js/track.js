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
  function ribbon(width, y, material, from=0, to=360) {
    const vertices = [], indices = [];
    for (let i=from; i<=to; i++) {
      const p=points[i], tangent=curve.getTangent(i/360);
      const normal=new THREE.Vector3(-tangent.z,0,tangent.x).multiplyScalar(width/2);
      vertices.push(p.x+normal.x,y,p.z+normal.z,p.x-normal.x,y,p.z-normal.z);
      if(i>from){const n=(i-from)*2;indices.push(n-2,n-1,n,n-1,n+1,n);}
    }
    const geometry=new THREE.BufferGeometry();
    geometry.setAttribute('position',new THREE.Float32BufferAttribute(vertices,3));
    geometry.setIndex(indices);geometry.computeVertexNormals();
    const mesh=new THREE.Mesh(geometry,material);group.add(mesh);return mesh;
  }
  const materials=[];
  const mat=c=>{const m=new THREE.MeshBasicMaterial({color:c,side:THREE.DoubleSide});materials.push(m);return m;};
  ribbon(.65,0,mat(color('--hairline-strong')));
  ribbon(.48,.01,mat(color('--surface-dark')));
  const sectors=[mat(color('--primary')),mat(color('--m-blue-light')),mat(color('--m-red'))];
  const selected=ribbon(.49,.025,sectors[0],0,120);
  const marker=new THREE.Mesh(new THREE.SphereGeometry(.12,16,12),mat(color('--primary')));
  scene.add(marker);
  const start = new THREE.Mesh(new THREE.BoxGeometry(.08,.035,.65),mat(color('--canvas')));
  start.position.copy(curve.getPoint(0));start.position.y=.04;group.add(start);
  const grid=new THREE.GridHelper(18,18,color('--hairline'),color('--hairline'));
  grid.position.y=-.08;scene.add(grid);
  renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1,1.5));
  renderer.domElement.setAttribute('aria-label','Three-dimensional illustrative racing circuit with a moving lap marker');
  renderer.domElement.setAttribute('role','img');
  mount.querySelector('.track-fallback').setAttribute('hidden','');
  mount.append(renderer.domElement);
  const controls=document.querySelector('.track-controls');controls.hidden=false;
  const play=document.getElementById('track-play'),view=document.getElementById('track-view');
  const progress=document.getElementById('track-progress');
  const reduced=matchMedia('(prefers-reduced-motion: reduce)');
  let playing=!reduced.matches,visible=false,top=false,frame=0,last=0,lap=0,disposed=false;
  function syncPlay(){play.textContent=playing?'Pause lap':'Play lap';play.setAttribute('aria-pressed',String(playing));}
  function positionCamera(){camera.position.set(top?0:10,top?23:16,top?.01:16);camera.lookAt(0,0,0);}
  function render(){if(disposed)return;const p=curve.getPointAt(lap%1);marker.position.set(p.x,.18,p.z);renderer.render(scene,camera);}
  function tick(now){frame=0;if(!playing||!visible||document.hidden||disposed)return;if(last)lap+=(now-last)/22000;last=now;progress.textContent=`LAP ${String(Math.floor(lap)+1).padStart(2,'0')} / ${Math.floor((lap%1)*100)}%`;render();frame=requestAnimationFrame(tick);}
  function resume(){cancelAnimationFrame(frame);last=0;if(playing&&visible&&!document.hidden&&!disposed)frame=requestAnimationFrame(tick);}
  function resize(){const r=mount.getBoundingClientRect();if(!r.width||!r.height)return;renderer.setSize(r.width,r.height,false);camera.aspect=r.width/r.height;camera.updateProjectionMatrix();render();}
  play.addEventListener('click',()=>{playing=!playing;syncPlay();resume();});
  view.addEventListener('click',()=>{top=!top;view.textContent=top?'Perspective view':'Top view';view.setAttribute('aria-pressed',String(top));positionCamera();render();});
  const sectorNames=['engineering','race-team','manufacturing'];
  document.querySelectorAll('[data-sector]').forEach(link=>link.addEventListener('click',()=>{
    document.querySelectorAll('[data-sector]').forEach(el=>el.classList.toggle('selected',el===link));
    const i=sectorNames.indexOf(link.dataset.sector);
    const next=ribbon(.49,.025,sectors[i],i*120,(i+1)*120);
    selected.geometry.dispose();selected.geometry=next.geometry;selected.material=next.material;group.remove(next);render();
  }));
  const observer=new IntersectionObserver(entries=>{visible=entries[0].isIntersecting;resume();},{threshold:.1});observer.observe(mount);
  const resizer=new ResizeObserver(resize);resizer.observe(mount);
  document.addEventListener('visibilitychange',resume);
  reduced.addEventListener('change',()=>{if(reduced.matches){playing=false;syncPlay();resume();}});
  // WebGL context loss keeps the static illustration available.
  renderer.domElement.addEventListener('webglcontextlost',event=>{event.preventDefault();playing=false;syncPlay();resume();renderer.domElement.hidden=true;mount.querySelector('.track-fallback').removeAttribute('hidden');controls.hidden=true;});
  window.addEventListener('pagehide',event=>{if(event.persisted){cancelAnimationFrame(frame);return;}disposed=true;cancelAnimationFrame(frame);observer.disconnect();resizer.disconnect();scene.traverse(o=>o.geometry?.dispose());materials.forEach(m=>m.dispose());renderer.dispose();});
  window.addEventListener('pageshow',resume);
  syncPlay();positionCamera();resize();
}
