// G2 Three.js 薄桥探针：仅 import + WebGLRenderer 构造，失败时给出原因并回退 2D。
const status = {available: false, reason: ''};
try {
  const THREE = await import('./vendor/three.module.js');
  const canvas = document.createElement('canvas');
  const renderer = new THREE.WebGLRenderer({canvas, antialias: false});
  status.available = true;
  renderer.dispose();
} catch (error) {
  status.reason = String(error);
}
window.__foldflyThreeProbe = status;
