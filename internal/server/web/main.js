import * as THREE from './vendor/three.module.js';

const W = 5, D = 5, H = 12;
const COLORS = [0, 0x43c6e8, 0xf4c542, 0xb57bee, 0xf28b3c, 0x5fcf80, 0xef5b6e, 0x5b8def, 0xe879b9];
const $ = (id) => document.getElementById(id);

// --- Talking to the actor -------------------------------------------------

let state = null;
let paused = true;
let busy = false;
let tickTimer = 0;
const queue = [];
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// The router answers 503 while an actor is being restored and no worker is
// free yet. Retrying is safe because every action carries a revision.
async function call(path, body) {
  for (let wait = 250; ; wait = Math.min(wait * 2, 4000)) {
    try {
      const res = await fetch(path, body === undefined ? {} : {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      });
      if (res.ok) return await res.json();
      if (res.status < 500) throw Object.assign(new Error(await res.text()), { fatal: true });
    } catch (err) {
      if (err.fatal) throw err;
    }
    show('Reconnecting', 'The actor is not answering yet. Your game is safe.');
    await sleep(wait);
  }
}

async function pump() {
  if (busy) return;
  busy = true;
  try {
    while (queue.length) {
      const action = queue.shift();
      accept(await call('api/action', { rev: state.rev, action }));
      refreshPanel();
    }
  } finally {
    busy = false;
  }
}

function send(action) {
  if (paused || !state?.playing || queue.length > 6) return;
  queue.push(action);
  pump();
}

// Gravity is driven from here. When the player stops, requests stop, and an
// actor without requests can be suspended.
function scheduleTick() {
  clearTimeout(tickTimer);
  if (paused || !state?.playing) return;
  tickTimer = setTimeout(() => { send('tick'); scheduleTick(); }, state.tickMs);
}

function setPaused(value) {
  paused = value;
  if (paused) queue.length = 0;
  refreshPanel();
  scheduleTick();
}

function show(title, message, button) {
  $('panel').hidden = false;
  $('title').textContent = title;
  $('message').textContent = message;
  $('go').hidden = !button;
  if (button) $('go').textContent = button;
}

function refreshPanel() {
  if (!state) return;
  if (state.over) show('Game over', `You cleared ${state.layers} layers and scored ${state.score.toLocaleString()}.`, 'Play again');
  else if (!state.playing) show('Fill the layers', 'Turn and drop blocks to fill all 25 squares of a layer. Full layers disappear.', 'Start game');
  else if (paused) show('Paused', 'Nothing is running now. Suspend the actor if you like, and carry on from this exact move.', 'Continue');
  else $('panel').hidden = true;
}

function accept(next) {
  const samePiece = state && state.drawn === next.drawn && next.rev > state.rev;
  const cleared = state && next.layers > state.layers;
  state = next;
  $('score').textContent = next.score.toLocaleString();
  $('best').textContent = next.best.toLocaleString();
  $('level').textContent = next.level || 1;
  $('layers').textContent = next.layers;
  const s = next.session;
  $('session').textContent = `Actor ${s.actor} · process started ${new Date(s.started).toLocaleString()} · ${s.handled.toLocaleString()} moves in memory`;
  draw(samePiece);
  if (cleared) flash = 1;
}

$('go').addEventListener('click', async () => {
  if (!state) return;
  if (!state.playing) accept(await call('api/new', {}));
  $('go').blur();
  setPaused(false);
});

// --- Scene ----------------------------------------------------------------

const renderer = new THREE.WebGLRenderer({ canvas: $('view'), antialias: true });
renderer.setPixelRatio(Math.min(devicePixelRatio, 2));
renderer.autoClear = false;
const scene = new THREE.Scene();
scene.background = new THREE.Color(0x0c111c);
const camera = new THREE.PerspectiveCamera(38, 1, 0.1, 100);
scene.add(new THREE.HemisphereLight(0xdfe8ff, 0x26304a, 1.9));
const sun = new THREE.DirectionalLight(0xffffff, 2.4);
sun.position.set(6, 16, 9);
scene.add(sun);

function gridLines(points, color, opacity) {
  const g = new THREE.BufferGeometry().setAttribute('position', new THREE.Float32BufferAttribute(points, 3));
  return new THREE.LineSegments(g, new THREE.LineBasicMaterial({ color, transparent: true, opacity }));
}
{
  const floor = [], rim = [];
  for (let i = 0; i <= W; i++) floor.push(i, 0, 0, i, 0, D);
  for (let i = 0; i <= D; i++) floor.push(0, 0, i, W, 0, i);
  scene.add(gridLines(floor, 0x8ea3cc, 0.55));
  for (const [x, z] of [[0, 0], [W, 0], [W, D], [0, D]]) rim.push(x, 0, z, x, H, z);
  rim.push(0, H, 0, W, H, 0, W, H, 0, W, H, D, W, H, D, 0, H, D, 0, H, D, 0, H, 0);
  scene.add(gridLines(rim, 0x8ea3cc, 0.4));
}
// Four wall grids; only the ones behind the well are shown.
const walls = [[0, 0, 1], [0, 0, -1], [1, 0, 0], [-1, 0, 0]].map(([nx, , nz]) => {
  const p = [];
  const at = (u, y) => (nz ? [u, y, nz > 0 ? 0 : D] : [nx > 0 ? 0 : W, y, u]);
  for (let y = 0; y <= H; y++) p.push(...at(0, y), ...at(5, y));
  for (let u = 0; u <= 5; u++) p.push(...at(u, 0), ...at(u, H));
  const mesh = gridLines(p, 0x6b7fa8, 0.22);
  mesh.userData.normal = new THREE.Vector3(nx, 0, nz);
  scene.add(mesh);
  return mesh;
});

const box = new THREE.BoxGeometry(0.95, 0.95, 0.95);
const edges = new THREE.EdgesGeometry(box);
const solid = COLORS.map((c) => new THREE.MeshStandardMaterial({ color: c, roughness: 0.38, metalness: 0.05, emissive: c, emissiveIntensity: 0.12 }));
const edgeMat = new THREE.LineBasicMaterial({ color: 0xffffff, transparent: true, opacity: 0.35 });
const ghostMat = COLORS.map((c) => new THREE.LineBasicMaterial({ color: c, transparent: true, opacity: 0.9 }));
const ghostFill = COLORS.map((c) => new THREE.MeshBasicMaterial({ color: c, transparent: true, opacity: 0.13, depthWrite: false }));

function cube(color, ghost = false) {
  const m = new THREE.Mesh(box, (ghost ? ghostFill : solid)[color]);
  m.add(new THREE.LineSegments(edges, ghost ? ghostMat[color] : edgeMat));
  return m;
}
const place = (m, c) => m.position.set(c.x + 0.5, c.y + 0.5, c.z + 0.5);
const settled = new THREE.Group(), falling = new THREE.Group(), ghost = new THREE.Group();
scene.add(settled, falling, ghost);

const glow = new THREE.Mesh(new THREE.BoxGeometry(W, 0.3, D), new THREE.MeshBasicMaterial({ color: 0xffffff, transparent: true, opacity: 0, depthWrite: false }));
glow.position.set(W / 2, 0.15, D / 2);
scene.add(glow);
let flash = 0;

const nextScene = new THREE.Scene();
nextScene.add(new THREE.HemisphereLight(0xdfe8ff, 0x26304a, 1.9), sun.clone());
const nextCamera = new THREE.PerspectiveCamera(30, 1, 0.1, 50);
nextCamera.position.set(5, 6, 9);
nextCamera.lookAt(0, 0, 0);
const nextGroup = new THREE.Group();
nextScene.add(nextGroup);

function draw(samePiece) {
  settled.clear(); ghost.clear(); nextGroup.clear();
  for (const c of state.cells) { const m = cube(c.c); place(m, c); settled.add(m); }
  if (!samePiece) falling.clear();
  (state.piece ?? []).forEach((c, i) => {
    let m = falling.children[i];
    if (!m) { m = cube(state.kind); place(m, c); falling.add(m); }
    m.userData.to = new THREE.Vector3(c.x + 0.5, c.y + 0.5, c.z + 0.5);
  });
  if (!state.piece) falling.clear();
  for (const c of state.ghost ?? []) { const m = cube(state.kind, true); place(m, c); ghost.add(m); }
  const shape = state.nextShape ?? [];
  const mid = shape.reduce((v, c) => v.add(new THREE.Vector3(c.x, c.y, c.z)), new THREE.Vector3()).divideScalar(shape.length || 1);
  for (const c of shape) { const m = cube(state.next); m.position.set(c.x, c.y, c.z).sub(mid); nextGroup.add(m); }
}

// --- Camera and input -----------------------------------------------------

let yaw = 0.5, pitch = 0.62, zoom = 1;
const canvas = $('view');
canvas.addEventListener('pointerdown', (e) => canvas.setPointerCapture(e.pointerId));
canvas.addEventListener('pointermove', (e) => {
  if (!canvas.hasPointerCapture(e.pointerId)) return;
  yaw -= e.movementX * 0.008;
  pitch = Math.min(1.45, Math.max(0.1, pitch + e.movementY * 0.006));
});
canvas.addEventListener('wheel', (e) => {
  e.preventDefault();
  zoom = Math.min(1.6, Math.max(0.6, zoom * (1 + e.deltaY * 0.001)));
}, { passive: false });

// Arrow keys follow the camera, so left is always left on screen.
const COMPASS = ['z-', 'x-', 'z+', 'x+'];
const ARROWS = { ArrowUp: 0, ArrowLeft: 1, ArrowDown: 2, ArrowRight: 3 };
const KEYS = { KeyQ: 'rx', KeyW: 'ry', KeyE: 'rz', KeyS: 'tick', Space: 'drop' };

function press(code) {
  if (code === 'KeyP' || code === 'Escape') { if (state?.playing) setPaused(!paused); return true; }
  if (paused) return false;
  if (code in ARROWS) send(COMPASS[(ARROWS[code] + ((Math.round(yaw / (Math.PI / 2)) % 4) + 4)) % 4]);
  else if (code in KEYS) send(KEYS[code]);
  else return false;
  return true;
}
addEventListener('keydown', (e) => {
  if (e.ctrlKey || e.metaKey || e.altKey) return;
  if (e.repeat && (e.code === 'Space' || e.code === 'KeyP')) return;
  if (press(e.code)) e.preventDefault();
});
$('pad').addEventListener('click', (e) => { if (e.target.dataset.key) press(e.target.dataset.key); });
document.addEventListener('visibilitychange', () => { if (document.hidden && state?.playing) setPaused(true); });

let last = performance.now();
function frame(now) {
  const dt = Math.min(0.1, (now - last) / 1000);
  last = now;
  const w = innerWidth, h = innerHeight;
  const size = renderer.getSize(new THREE.Vector2());
  if (size.x !== w || size.y !== h) renderer.setSize(w, h, false);
  camera.aspect = w / h;
  camera.updateProjectionMatrix();
  const dist = 25 * zoom * Math.max(1, 0.62 / camera.aspect);
  const target = new THREE.Vector3(W / 2, H / 2 - 0.4, D / 2);
  camera.position.set(Math.sin(yaw) * Math.cos(pitch), Math.sin(pitch), Math.cos(yaw) * Math.cos(pitch)).multiplyScalar(dist).add(target);
  camera.lookAt(target);
  const view = camera.position.clone().sub(target);
  for (const m of walls) m.visible = m.userData.normal.dot(view) > 0;

  const k = 1 - Math.exp(-22 * dt);
  for (const m of falling.children) m.position.lerp(m.userData.to, k);
  flash = Math.max(0, flash - dt * 2.2);
  glow.material.opacity = flash * 0.8;
  nextGroup.rotation.y += dt * 0.5;

  renderer.setScissorTest(false);
  renderer.setViewport(0, 0, w, h);
  renderer.clear();
  renderer.render(scene, camera);
  const box = w <= 700 ? 96 : 150, right = w <= 700 ? 8 : 32, top = w <= 700 ? 108 : 50;
  renderer.setScissorTest(true);
  renderer.setScissor(w - right - box, h - top - box, box, box);
  renderer.setViewport(w - right - box, h - top - box, box, box);
  renderer.clearDepth();
  renderer.render(nextScene, nextCamera);
  requestAnimationFrame(frame);
}
requestAnimationFrame(frame);

accept(await call('api/state'));
refreshPanel();
