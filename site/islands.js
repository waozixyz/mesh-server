import * as THREE from './assets/three-r180/three.module.min.js';

const canvas = document.querySelector('#islands');
const toggle = document.querySelector('#motion');
const renderer = new THREE.WebGLRenderer({ canvas, alpha: true, antialias: true });
const scene = new THREE.Scene();
const camera = new THREE.OrthographicCamera(-6, 6, 5, -5, 0.1, 60);
camera.position.set(0, 8, 19);
camera.lookAt(0, 0, 0);
scene.add(new THREE.HemisphereLight(0xfff9ef, 0x9ad9ed, 2));
const sun = new THREE.DirectionalLight(0xffedd2, 2.1);
sun.position.set(-6, 9, 4);
scene.add(sun);

const world = new THREE.Group();
scene.add(world);
const materials = new Map();
const pebble = new THREE.DodecahedronGeometry();
const box = new THREE.BoxGeometry();
const sphere = new THREE.SphereGeometry(1, 16, 12);

function shape(parent, geometry, color, x, y, z, width = 1, height = 1, depth = 1) {
  if (!materials.has(color)) {
    materials.set(color, new THREE.MeshStandardMaterial({ color, flatShading: true }));
  }
  const mesh = new THREE.Mesh(geometry, materials.get(color));
  mesh.position.set(x, y, z);
  mesh.scale.set(width, height, depth);
  parent.add(mesh);
  return mesh;
}

function island(x, y, z, scale, lighthouse) {
  const land = new THREE.Group();
  land.position.set(x, y, z);
  land.scale.setScalar(scale);
  world.add(land);
  shape(land, new THREE.CylinderGeometry(1.48, 0.55, 1.05, 11), 0x477585, 0, -0.72, 0);
  shape(land, new THREE.CylinderGeometry(1.42, 1.5, 0.24, 11), 0x89c978, 0, -0.1, 0);
  for (let i = 0; i < 11; i++) {
    const angle = i * Math.PI * 2 / 11;
    const length = 0.4 + (i * 7 % 5) * 0.14;
    shape(land, pebble, i % 2 ? 0x346578 : 0x548a91,
      Math.sin(angle), -0.65, Math.cos(angle), 0.46, length, 0.46);
  }
  for (const [tx, tz, size] of [[-0.95, 0, 1], [-0.68, 0.56, 0.6], [0.86, -0.38, 1.15], [1, 0.28, 0.7], [-0.58, -0.78, 0.85]]) {
    shape(land, box, 0x92573e, tx, 0.2, tz, 0.09, 0.4, 0.09);
    for (let level = 0; level < 2; level++) {
      const radius = (0.36 - level * 0.08) * size;
      shape(land, new THREE.ConeGeometry(radius, size * 0.85, 7), level ? 0x249586 : 0x126361,
        tx, size * (0.6 + level * 0.35), tz);
    }
  }
  const tower = new THREE.Group();
  tower.rotation.y = x > 0 ? -0.48 : 0.42;
  land.add(tower);
  if (lighthouse) {
    shape(tower, new THREE.CylinderGeometry(0.28, 0.46, 1.55, 12), 0xfff4d9, 0, 0.78, 0);
    shape(tower, new THREE.CylinderGeometry(0.33, 0.37, 0.34, 12), 0xe45c3c, 0, 1.04, 0);
    shape(tower, new THREE.CylinderGeometry(0.46, 0.42, 0.12, 12), 0x184557, 0, 1.58, 0);
    shape(tower, new THREE.CylinderGeometry(0.25, 0.25, 0.43, 8), 0xffcd54, 0, 1.84, 0);
  } else {
    shape(tower, box, 0xffebc7, 0, 0.39, 0, 0.93, 0.78, 0.94);
    shape(tower, box, 0x24768a, -0.26, 0.46, 0.48, 0.21, 0.23, 0.04);
  }
  shape(tower, box, 0x17455a, 0.12, 0.26, 0.44, 0.23, 0.51, 0.1);
  const roof = new THREE.ConeGeometry(lighthouse ? 0.44 : 0.91, 0.5, lighthouse ? 12 : 4);
  shape(tower, roof, 0xee613a, 0, lighthouse ? 2.29 : 1, 0).rotation.y = Math.PI / 4;
  const tip = lighthouse ? 2.85 : 1.65;
  shape(tower, box, 0x184557, 0, tip - 0.22, 0, 0.045, 0.45, 0.045);
  shape(tower, sphere, 0xffab23, 0, tip, 0, 0.12, 0.12, 0.12);
  return new THREE.Vector3(x, y + tip * scale, z);
}

const beacon = island(0, 0.24, -1.35, 1.22, true);
const west = island(-3.22, -1.35, 1.5, 0.99, false);
const east = island(3.27, -0.76, 0.92, 1.08, false);
function connect(start, end, lift) {
  const middle = start.clone().lerp(end, 0.5);
  middle.y += lift;
  const curve = new THREE.QuadraticBezierCurve3(start, middle, end);
  const line = new THREE.BufferGeometry().setFromPoints(curve.getPoints(80));
  const thread = new THREE.Line(line, new THREE.LineDashedMaterial({ color: 0x207981, dashSize: 0.1, gapSize: 0.07 }));
  thread.computeLineDistances();
  world.add(thread);
  const signal = shape(world, sphere, 0xff792b, 0, 0, 0, 0.115, 0.115, 0.115);
  signal.add(new THREE.Mesh(sphere, new THREE.MeshBasicMaterial({ color: 0xffba43, transparent: true, opacity: 0.32 })));
  signal.children[0].scale.setScalar(2.2);
  return { curve, signal };
}
const routes = [connect(west, beacon, 2.4), connect(beacon, east, 2.2), connect(east, west, -1.1)];
const clouds = [[-4, 1.9], [3.7, 2.65], [1.1, -4.7], [-2.4, -5.1]].map(([x, y]) => {
  const cloud = new THREE.Group();
  cloud.position.set(x, y, -3);
  world.add(cloud);
  shape(cloud, pebble, 0xffffff, 0, 0, 0, 1.12, 0.23, 0.48);
  shape(cloud, pebble, 0xffffff, -0.2, 0.18, 0, 0.51, 0.45, 0.44);
  shape(cloud, pebble, 0xffffff, 0.35, 0.12, 0, 0.39, 0.31, 0.34);
  return { cloud, x };
});

const reduced = matchMedia('(prefers-reduced-motion: reduce)');
let paused = reduced.matches;
let visible = false;
let elapsed = 0;
let lastFrame = 0;
let turn = 0;
function draw() {
  world.rotation.y += (turn - world.rotation.y) * 0.055;
  world.position.y = Math.sin(elapsed * 0.9) * 0.09;
  clouds.forEach(({ cloud, x }, i) => {
    cloud.position.x = x + Math.sin(elapsed * 0.32 + i) * 0.45;
  });
  routes.forEach(({ curve, signal }, i) => {
    curve.getPointAt((elapsed / 4 + 0.21 * i + 0.32) % 1, signal.position);
  });
  renderer.render(scene, camera);
}
function animate(now) {
  if (now - lastFrame < 32) {
    return;
  }
  elapsed += Math.min(now - lastFrame, 60) / 1000;
  lastFrame = now;
  draw();
}
function updateMotion() {
  toggle.textContent = paused ? '▶  Play motion' : 'Ⅱ  Pause motion';
  renderer.setAnimationLoop(visible && !paused && !document.hidden ? animate : null);
}
new ResizeObserver(() => {
  renderer.setPixelRatio(Math.min(devicePixelRatio, 2));
  renderer.setSize(canvas.clientWidth, canvas.clientHeight, false);
  draw();
}).observe(canvas);
new IntersectionObserver(([entry]) => {
  visible = entry.isIntersecting;
  updateMotion();
}).observe(canvas);
canvas.addEventListener('pointermove', event => {
  turn = (event.offsetX / canvas.clientWidth - 0.5) * 0.48;
});
canvas.addEventListener('pointerleave', () => {
  turn = 0;
});
toggle.addEventListener('click', () => {
  paused = !paused;
  updateMotion();
});
reduced.addEventListener('change', () => {
  paused = reduced.matches;
  updateMotion();
});
document.addEventListener('visibilitychange', updateMotion);
updateMotion();
toggle.hidden = false;
