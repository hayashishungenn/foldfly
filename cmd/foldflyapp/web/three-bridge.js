// FoldFly production Three.js thin bridge (taskbook C05).
// Go owns geometry, physics and results; this module only renders what Go
// already computed (plane faces, trajectory samples, pose) into WebGL.
// Relative vendor import keeps GitHub Pages subpath deployments working;
// WebGL/context failures degrade to the 2D canvas by leaving the bridge
// unavailable (Go keeps rendering 2D and shows the notice).

async function loadThree() {
  return import('./vendor/three.module.js');
}

export async function createFlight3DBridge(canvas, onStatus) {
  const THREE = await loadThree();
  let renderer;
  try {
    renderer = new THREE.WebGLRenderer({canvas, antialias: true, alpha: false});
  } catch (error) {
    onStatus?.({available: false, reason: String(error)});
    return null;
  }
  const COLORS = {
    paper: 0xfaf6ee, ink: 0x1f3a5f, sky: 0x8fc7e8,
    gridLine: 0xc9dceb, grass: 0x7fa86b, pencil: 0x6b7280,
  };
  renderer.setClearColor(COLORS.sky);
  const scene = new THREE.Scene();
  scene.add(new THREE.HemisphereLight(COLORS.paper, COLORS.grass, 1.1));
  const sun = new THREE.DirectionalLight(COLORS.paper, 1.4);
  sun.position.set(8, 14, -6);
  scene.add(sun);
  const grid = new THREE.GridHelper(60, 60, COLORS.gridLine, COLORS.grass);
  scene.add(grid);

  const camera = new THREE.PerspectiveCamera(50, 1.6, 0.05, 400);
  const target = new THREE.Vector3(0, 1.5, 12);
  let azimuth = -0.9, polar = 1.15, radius = 26;
  const applyCamera = () => {
    camera.position.set(
      target.x + radius * Math.sin(polar) * Math.cos(azimuth),
      target.y + radius * Math.cos(polar),
      target.z + radius * Math.sin(polar) * Math.sin(azimuth),
    );
    camera.lookAt(target);
  };
  applyCamera();

  const planeGroup = new THREE.Group();
  scene.add(planeGroup);
  const marker = new THREE.Group();
  const markerMesh = new THREE.Mesh(
    new THREE.ConeGeometry(0.12, 0.5, 10),
    new THREE.MeshLambertMaterial({color: COLORS.ink}));
  markerMesh.rotation.x = Math.PI / 2;
  marker.add(markerMesh);
  marker.visible = false;
  scene.add(marker);

  const mkLine = (color, opacity, dashed) => {
    const mat = dashed
      ? new THREE.LineDashedMaterial({color, transparent: true, opacity, dashSize: 0.4, gapSize: 0.3})
      : new THREE.LineBasicMaterial({color, transparent: opacity < 1, opacity});
    const line = new THREE.Line(new THREE.BufferGeometry(), mat);
    scene.add(line);
    return line;
  };
  const previewLine = mkLine(COLORS.ink, 0.45, true);
  const ghostLine = mkLine(COLORS.pencil, 0.6, true);
  const actualLine = mkLine(COLORS.ink, 1, false);

  // Flight samples use COORDINATES.md SI (x downrange, y up, z lateral);
  // three space is (X=z, Y=y, Z=x), adapter-local conversion only.
  const toThree = (s) => [s.z ?? 0, s.y ?? 0, s.x ?? 0];
  const setLine = (line, samples) => {
    const pts = (samples || []).map((s) => new THREE.Vector3(...toThree(s)));
    line.geometry.dispose();
    line.geometry = new THREE.BufferGeometry().setFromPoints(pts);
    line.computeLineDistances();
    line.visible = pts.length >= 2;
  };
  const facesToGeometry = (faces) => {
    const positions = [];
    for (const face of faces || []) {
      if (!face || face.length < 3) continue;
      const [a, ...rest] = face;
      for (let i = 0; i + 1 < rest.length; i++) {
        for (const p of [a, rest[i], rest[i + 1]]) positions.push(...toThree(p));
      }
    }
    const geometry = new THREE.BufferGeometry();
    geometry.setAttribute('position', new THREE.Float32BufferAttribute(positions, 3));
    geometry.computeVertexNormals();
    return geometry;
  };

  let dragging = false, lastX = 0, lastY = 0;
  const render = () => renderer.render(scene, camera);
  const onDown = (e) => { dragging = true; lastX = e.clientX; lastY = e.clientY; canvas.setPointerCapture?.(e.pointerId); };
  const onMove = (e) => {
    if (!dragging) return;
    azimuth -= (e.clientX - lastX) * 0.008;
    polar = Math.min(1.52, Math.max(0.18, polar - (e.clientY - lastY) * 0.006));
    lastX = e.clientX; lastY = e.clientY;
    applyCamera(); render();
  };
  const onUp = () => { dragging = false; };
  const onWheel = (e) => {
    e.preventDefault();
    radius = Math.min(90, Math.max(4, radius * (1 + Math.sign(e.deltaY) * 0.12)));
    applyCamera(); render();
  };
  const onLost = () => { onStatus?.({available: false, reason: 'webgl-context-lost'}); };
  const onRestored = () => { onStatus?.({available: true, reason: ''}); resize(); };
  canvas.addEventListener('pointerdown', onDown);
  canvas.addEventListener('pointermove', onMove);
  canvas.addEventListener('pointerup', onUp);
  canvas.addEventListener('pointercancel', onUp);
  canvas.addEventListener('wheel', onWheel, {passive: false});
  canvas.addEventListener('webglcontextlost', onLost);
  canvas.addEventListener('webglcontextrestored', onRestored);
  const onWindowResize = () => resize();
  window.addEventListener('resize', onWindowResize);

  function resize() {
    const width = canvas.clientWidth || canvas.width || 960;
    const height = canvas.clientHeight || canvas.height || 600;
    renderer.setSize(width, height, false);
    camera.aspect = Math.max(0.2, width / Math.max(1, height));
    camera.updateProjectionMatrix();
    render();
  }
  resize();
  onStatus?.({available: true, reason: ''});

  return {
    setPlane(faces) {
      planeGroup.clear();
      const geometry = facesToGeometry(faces);
      const mesh = new THREE.Mesh(geometry,
        new THREE.MeshLambertMaterial({color: COLORS.paper, side: THREE.DoubleSide}));
      const edges = new THREE.LineSegments(
        new THREE.EdgesGeometry(geometry, 20),
        new THREE.LineBasicMaterial({color: COLORS.ink}));
      planeGroup.add(mesh, edges);
      planeGroup.position.set(0, 1.5, 0);
      render();
    },
    setTrajectory(actual, preview, ghost, elapsed) {
      if (!actual) {
        setLine(previewLine, preview?.samples || []);
        setLine(actualLine, []);
        marker.visible = !!preview?.samples?.length;
        if (preview?.samples?.length) {
          marker.position.set(...toThree(preview.samples[preview.samples.length - 1]));
        }
      } else {
        setLine(previewLine, []);
        const samples = actual.samples || [];
        setLine(actualLine, samples.filter((s) => s.t <= elapsed));
        const frame = [...samples].reverse().find((s) => s.t <= elapsed) ?? samples[0];
        if (frame) {
          marker.position.set(...toThree(frame));
          marker.rotation.order = 'YXZ';
          marker.rotation.set(-(frame.pitch ?? 0), frame.psi ?? 0, -(frame.phi ?? 0));
          marker.visible = true;
          target.set(marker.position.x * 0.35, Math.max(1.5, marker.position.y * 0.5), marker.position.z * 0.35 + 10);
          applyCamera();
        }
      }
      setLine(ghostLine, ghost?.samples || []);
      render();
    },
    resize,
    // Test hook (e2e): simulate the browser's context lifecycle so the
    // lost/restored paths can be exercised without a real GPU failure.
    _testContextLost() { onLost(); },
    _testContextRestored() { onRestored(); },
    dispose() {
      canvas.removeEventListener('pointerdown', onDown);
      canvas.removeEventListener('pointermove', onMove);
      canvas.removeEventListener('pointerup', onUp);
      canvas.removeEventListener('pointercancel', onUp);
      canvas.removeEventListener('wheel', onWheel);
      canvas.removeEventListener('webglcontextlost', onLost);
      canvas.removeEventListener('webglcontextrestored', onRestored);
      window.removeEventListener('resize', onWindowResize);
      scene.traverse((obj) => {
        if (obj.geometry) obj.geometry.dispose();
        const material = obj.material;
        if (Array.isArray(material)) material.forEach((m) => m.dispose());
        else material?.dispose();
      });
      renderer.dispose();
    },
  };
}
