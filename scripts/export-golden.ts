/**
 * G1 黄金夹具导出器（TS/v6 基线，一次性）。
 * 用法：npx vite-node scripts/export-golden.ts
 * 产物写入 tests/golden/v6/，全部只读并由 MANIFEST.sha256 守护。
 */
import {createHash} from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import {execSync} from 'node:child_process';
import os from 'node:os';
import polygonClipping from 'polygon-clipping';
import {replay, FOLD_ENGINE_VERSION} from '../src/fold/engine';
import {planes} from '../src/fold/planes';
import {papers, weights} from '../src/paper/papers';
import {grades, materialProfile} from '../src/paper/material';
import {DEFAULT_TRIM} from '../src/paper/trim';
import {extract, aeroMetrics} from '../src/aero/extract';
import {area} from '../src/fold/geometry';
import {simulate, FLIGHT_MODEL_VERSION} from '../src/aero/integrator';
import {calibrationReport, convergenceGrid} from '../src/aero/calibrate';
import {prepareSolver, defaultEnvironment} from '../src/aero/solver';
import {coefficients} from '../src/aero/model';
import {empiricalCorrections} from '../src/aero/empirical';
import {buildRigidBody, defaultEnvironment3D, initialState3D, simulate3D} from '../src/aero/flight3d';
import {foldSignature, programSignature} from '../src/game/share';
import {buildDesign, designSignature, FREESTYLE_DESIGN_VERSION} from '../src/fold/freestyle';
import {traceTopology, TOPOLOGY_VERSION} from '../src/fold/topology';
import {GHOST_VERSION} from '../src/game/ghost';

const root = process.cwd();
// Frozen fixtures live in tests/golden/v6 and are read-only. Generation always
// goes to an isolated staging directory first; publishing back to the frozen
// directory requires --publish and byte-identical verification on the
// recording platform (win32 + node v26.13.1, see MANIFEST.toolchain).
const frozenDir = path.join(root, 'tests', 'golden', 'v6');
const outArg = process.argv.find((a) => a.startsWith('--out='));
const publish = process.argv.includes('--publish');
const out = path.resolve(outArg ? outArg.slice('--out='.length) : process.env.GOLDEN_OUT_DIR || path.join(os.tmpdir(), `foldfly-golden-stage-${process.pid}`));
const RECORDING_NODE = 'v26.13.1';
const isRecordingPlatform = process.platform === 'win32' && process.version === RECORDING_NODE;
const ids = Object.keys(planes) as any[];
const planeIds = ids;
const files: {path: string; bytes: number; sha256: string}[] = [];
const LEGACY_FIELDS = ['t', 'x', 'y', 'pitch', 'z', 'psi', 'phi', 'vx', 'vy', 'vz', 'alpha', 'beta', 'airSpeed', 'q', 'cl', 'cd', 'ax', 'ay', 'az'] as const;

// Cross-platform trajectory gate: compare every sample and every projected
// field to the frozen full projections at the same 1e-8 band used by the Go
// fixed-sample test. Used when the exact V8 hash differs on a non-recording
// platform; never replaces the exact hash on the recording platform.
function compareTrajectoryFold(frozen: any, staged: {spec: any; summary: any; projections: any[]}): {ok: boolean; maxDiff: number; sample: number; field: string; samples: number; fields: number; message: string} {
  const fail = (message: string) => ({ok: false, maxDiff: Infinity, sample: -1, field: '', samples: 0, fields: 0, message});
  if (!frozen || !Array.isArray(frozen.projections)) return fail('frozen trajectory has no projections');
  if (frozen.spec?.id !== staged.spec?.id || frozen.spec?.n !== staged.spec?.n || frozen.spec?.angle !== staged.spec?.angle ||
      frozen.spec?.speed !== staged.spec?.speed || frozen.spec?.gsm !== staged.spec?.gsm) return fail('trajectory spec differs');
  if (frozen.projections.length !== staged.projections.length || staged.projections.length !== staged.spec.n) {
    return fail(`sample count ${staged.projections.length} != frozen ${frozen.projections.length} (spec ${staged.spec.n})`);
  }
  let maxDiff = 0, worstSample = -1, worstField = '';
  for (let i = 0; i < frozen.projections.length; i++) {
    const a = frozen.projections[i], b = staged.projections[i];
    for (const field of LEGACY_FIELDS) {
      const va = a[field], vb = b[field];
      if (typeof va !== 'number' || typeof vb !== 'number' || !Number.isFinite(va) || !Number.isFinite(vb)) {
        return fail(`non-finite/missing field ${field} at sample ${i}`);
      }
      const d = Math.abs(va - vb);
      if (d > maxDiff) { maxDiff = d; worstSample = i; worstField = field; }
      if (d > 1e-8) return {...fail(`field ${field} sample ${i} diff ${d} > 1e-8`), maxDiff, sample: i, field};
    }
  }
  for (const key of ['distance', 'duration', 'height']) {
    const va = frozen.summary?.[key], vb = staged.summary?.[key];
    if (typeof va !== 'number' || typeof vb !== 'number' || !Number.isFinite(va) || !Number.isFinite(vb)) return fail(`missing summary ${key}`);
    const d = Math.abs(va - vb);
    if (d > maxDiff) { maxDiff = d; worstSample = -1; worstField = `summary.${key}`; }
    if (d > 1e-8) return fail(`summary.${key} diff ${d} > 1e-8`);
  }
  if (frozen.summary?.landed !== staged.summary?.landed) return fail('landed flag differs');
  const fa = frozen.summary?.drift, fb = staged.summary?.drift;
  if ((fa === null || fa === undefined) !== (fb === null || fb === undefined)) return fail('drift presence differs');
  if (typeof fa === 'number' && typeof fb === 'number') {
    if (!Number.isFinite(fb)) return fail('staged drift non-finite');
    const d = Math.abs(fa - fb);
    if (d > maxDiff) { maxDiff = d; worstSample = -1; worstField = 'summary.drift'; }
    if (d > 1e-8) return fail(`summary.drift diff ${d} > 1e-8`);
  }
  return {ok: true, maxDiff, sample: worstSample, field: worstField, samples: frozen.projections.length, fields: LEGACY_FIELDS.length, message: 'ok'};
}

function sha(text: string | Buffer): string {
  return createHash('sha256').update(text).digest('hex');
}

function prepare(rel: string): string {
  const file = path.join(out, rel);
  fs.mkdirSync(path.dirname(file), {recursive: true});
  if (fs.existsSync(file)) fs.chmodSync(file, 0o644);
  return file;
}

function writeText(rel: string, text: string): void {
  const file = prepare(rel);
  fs.writeFileSync(file, text, 'utf8');
  fs.chmodSync(file, 0o444);
  files.push({path: rel, bytes: Buffer.byteLength(text, 'utf8'), sha256: sha(text)});
}

function writeJson(rel: string, value: unknown): void {
  writeText(rel, JSON.stringify(value));
}

function fnv(value: unknown): string {
  let h = 2166136261;
  const s = JSON.stringify(value);
  for (let i = 0; i < s.length; i++) {
    h ^= s.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return (h >>> 0).toString(16).padStart(8, '0');
}

function strippedSteps(steps: readonly any[]): any[] {
  return steps.map((step) => {
    const {title, description, ...rest} = step;
    void title; void description;
    return rest;
  });
}

function rt17(value: any): any {
  if (typeof value === 'number') {
    if (Object.is(value, -0)) return {__negZero: true};
    if (!Number.isFinite(value)) return null;
    return value.toPrecision(17);
  }
  if (Array.isArray(value)) return value.map(rt17);
  if (value && typeof value === 'object') {
    const outObj: Record<string, any> = {};
    for (const key of Object.keys(value)) outObj[key] = rt17(value[key]);
    return outObj;
  }
  return value;
}

function bytesRecord(value: unknown): {bytes: number; hex: string; sha256: string} {
  const buf = Buffer.from(JSON.stringify(value), 'utf8');
  return {bytes: buf.length, hex: buf.toString('hex'), sha256: sha(buf)};
}

// Copy of extract.ts merge() (v6). Captures snapping / ring topology for Go parity.
type P2 = {x: number; y: number};
function polyArea(ring: P2[]): number {
  let s = 0;
  for (let i = 0; i < ring.length; i++) {
    const a = ring[i], b = ring[(i + 1) % ring.length];
    s += a.x * b.y - b.x * a.y;
  }
  return Math.abs(s) / 2;
}
function captureMerge(polys: P2[][]): {shape: any; scales: number[]; attempts: number} {
  if (!polys.length) throw new Error('empty');
  const vertices = polys.flat();
  const ox = Math.min(...vertices.map((v) => v.x));
  const oy = Math.min(...vertices.map((v) => v.y));
  let failure: unknown;
  const scales: number[] = [];
  for (const scale of [1e9, 1e8, 1e7]) {
    scales.push(scale);
    try {
      const snap = (n: number) => Math.round(n * scale) / scale;
      const rings = polys.map((p) => {
        const ring: [number, number][] = [];
        for (const v of p) {
          const point: [number, number] = [snap(v.x - ox), snap(v.y - oy)];
          const last = ring.at(-1);
          if (!last || last[0] !== point[0] || last[1] !== point[1]) ring.push(point);
        }
        if (ring.length > 1 && ring[0][0] === ring.at(-1)![0] && ring[0][1] === ring.at(-1)![1]) ring.pop();
        return ring;
      }).filter((r) => r.length >= 3 && area(r.map(([x, y]) => ({x, y}))) > 1e-12).map((r) => [r]);
      if (!rings.length) throw new Error('no valid ring');
      let shape: any;
      let attempts = 1;
      try {
        shape = polygonClipping.union(rings[0], ...rings.slice(1) as any);
      } catch {
        attempts = 1 + rings.length - 1;
        shape = polygonClipping.union(rings[0]);
        for (const ring of rings.slice(1)) shape = polygonClipping.union(shape, ring);
      }
      return {shape: shape.map((poly: any) => poly.map((ring: any) => ring.map(([x, y]: [number, number]) => [x + ox, y + oy]))), scales, attempts};
    } catch (error) { failure = error; }
  }
  throw failure;
}

function main(): void {
  fs.mkdirSync(out, {recursive: true});
  const scenario: Record<string, unknown> = {};
  const roundtrip: Record<string, unknown> = {};
  const rawbytes: Record<string, unknown> = {};

  // 1. 7 planes × 7 papers replay layers (49 cases).
  const replayLayers: any[] = [];
  for (const id of planeIds) {
    for (const paper of papers as any[]) {
      const state: any = replay(paper, planes[id].steps.length, planes[id].steps);
      replayLayers.push({
        id, paper: paper.id, gsm: 80, step: state.step,
        layers: state.layers, layerGroups: state.layerGroups,
        flightLayers: state.flightLayers ?? null, wingLayers: state.wingLayers ?? null,
        bodySideLayers: state.bodySideLayers ?? null, bodyLayerIndices: state.bodyLayerIndices ?? null,
        bodyAxisX: state.bodyAxisX ?? null,
        viewFaces3d: state.viewFaces3d ?? null, massFaces3d: state.massFaces3d ?? null,
        geometry3dSource: state.massFaces3d ? 'massFaces3d' : state.viewFaces3d ? 'viewFaces3d' : 'none',
      });
    }
  }
  writeJson('replay/layers-49.json', replayLayers);
  scenario.replayLayers = '7 planes × 7 papers, full program length, gsm=80 for metadata only';

  // 2. 21 Aero sets: 7 planes × weights[70,80,100], paper a4.
  const aero21: any[] = [];
  for (const id of planeIds) {
    for (const gsm of weights) {
      const state = replay(papers[0], planes[id].steps.length, planes[id].steps);
      const aero: any = extract(state, gsm);
      aero21.push({id, paper: 'a4', gsm, stepCount: planes[id].steps.length, aero, metrics: aeroMetrics(aero)});
    }
  }
  writeJson('aero/aero-21.json', aero21);
  roundtrip.aero21 = rt17(aero21);
  rawbytes.aero21 = bytesRecord(aero21);
  scenario.aero21 = 'Object.keys(planes) × weights=[70,80,100], paper=a4, replay full steps, extract';

  // 3. Plane fold programs (raw JSON, key order intact) + signatures.
  const sigs: Record<string, any> = {};
  for (const id of planeIds) {
    writeJson(`planes/${id}.steps.json`, planes[id].steps);
    sigs[id] = {
      foldSignature: foldSignature(id),
      programSignature: programSignature(planes[id].steps),
      legacyFullSteps: fnv(planes[id].steps),
      noSignatureLegacyCompatible: true,
      ghostKey: `foldfly-ghost-v4-${id}-distance-${foldSignature(id)}-f5-a6`,
    };
  }
  const design = buildDesign('a4', '对称滑翔机', [
    {a: [0.5, 0], b: [0.5, 1], kind: 'valley', layer: 'all'},
    {a: [0.75, 0], b: [0.75, 1], kind: 'valley', layer: 'all', open: true},
  ]);
  sigs.__designSample = {design, designSignature: designSignature(design), designVersion: FREESTYLE_DESIGN_VERSION};
  writeJson('signatures.json', sigs);
  roundtrip.signatures = rt17(sigs);
  rawbytes.signatures = bytesRecord(sigs);

  // 4. Six calibration anchors (full precision) from the single source.
  const anchors = calibrationReport().map((row) => ({
    id: row.id, metric: row.metric, target: row.target, settings: row.settings,
    gsm: row.gsm, note: row.note, result: row.result, empiricalResult: row.empiricalResult,
  }));
  writeJson('anchors/calibration-6.json', anchors);
  roundtrip.anchors = rt17(anchors);
  rawbytes.anchors = bytesRecord(anchors);
  scenario.anchors = 'calibrationReport(): dart 15/80, suzanne distance+duration 69.14/9/100, mach5 88/100, skyking 27.9/80, zerofighter 29.2/80';

  // 5. Five full trajectories + projected SHA-256 (legacy 19 fields).
  const trajSpecs = [
    {id: 'dart', angle: 0, speed: 20, gsm: 80, n: 38, hash: '53e8f69a99c579fb3f6bb32aa867dc366bcb3739c9f9e1194c3803672feee67a'},
    {id: 'suzanne', angle: 0, speed: 28, gsm: 100, n: 241, hash: '47646e5126330f90c2997deae18d1ccd675437f3573ec5e0e7a42772834c81d5'},
    {id: 'mach5', angle: 40, speed: 28, gsm: 100, n: 369, hash: '20e53436c8cd6f1ac56147fb1940ca92d1d3a4972054c4b792e28c0f5d7c02f4'},
    {id: 'skyking', angle: 20, speed: 8, gsm: 80, n: 884, hash: '26efcccc346b573bdc87df961adbefc0eb4a50b31a1cf7ed35cf742f34826c73'},
    {id: 'zerofighter', angle: 20, speed: 8, gsm: 80, n: 872, hash: '0017ca339b4652bea289f8c993de29b5d86dbfe2f3376bc09ede424af6334269'},
  ] as const;
  const trajIndex: any[] = [];
  for (const spec of trajSpecs) {
    const state = replay(papers[0], planes[spec.id].steps.length, planes[spec.id].steps);
    const flight: any = simulate(extract(state, spec.gsm), {angle: spec.angle, speed: spec.speed, wind: 0});
    if (flight.samples.length !== spec.n) throw new Error(`trajectory sample count mismatch: ${spec.id}`);
    const projected = flight.samples.map((s: any) => Object.fromEntries(LEGACY_FIELDS.map((key) => [key, s[key]])));
    const summary = {distance: flight.distance, duration: flight.duration, height: flight.height, landed: flight.landed, drift: flight.drift ?? null};
    const hash = sha(JSON.stringify(projected));
    if (hash !== spec.hash) {
      if (isRecordingPlatform) throw new Error(`trajectory hash mismatch: ${spec.id} ${hash}`);
      // Non-recording V8: the exact serialized hash is platform-pinned, but the
      // trajectory physics must still match the frozen full projections field
      // by field at 1e-8 before this staged output can be accepted.
      const frozenFile = path.join(frozenDir, 'trajectories', `${spec.id}.json`);
      if (!fs.existsSync(frozenFile)) throw new Error(`trajectory hash mismatch without frozen projections: ${spec.id} ${hash}`);
      const frozen = JSON.parse(fs.readFileSync(frozenFile, 'utf8'));
      const gate = compareTrajectoryFold(frozen, {spec, summary, projections: projected});
      if (!gate.ok) throw new Error(`trajectory field gate failed: ${spec.id}: ${gate.message}`);
      console.log(`[v8-platform-drift] ${spec.id}: exact sha ${hash} != frozen ${spec.hash}; field gate PASS maxDiff=${gate.maxDiff} worst=${gate.sample}.${gate.field} (${gate.fields} fields x ${gate.samples} samples)`);
    }
    writeJson(`trajectories/${spec.id}.json`, {spec, summary, projections: projected, sha256: hash});
    trajIndex.push({...spec, actualSha256: hash, verified: true});
  }
  writeJson('trajectories/index.json', trajIndex);
  roundtrip.trajectoryProjections = rt17(trajIndex);
  rawbytes.trajectoryProjections = bytesRecord(trajIndex);

  // 6. 56,700-point empirical grid (JSONL streamed as one file).
  const lines: string[] = [];
  let points = 0;
  for (const id of planeIds) {
    const gsm = id === 'suzanne' || id === 'mach5' ? 100 : 80;
    const state = replay(papers[0], planes[id].steps.length, planes[id].steps);
    const aero: any = extract(state, gsm);
    const baseGates: any = prepareSolver(aero).gates;
    const variants: any[] = [
      {cambered: baseGates.cambered, enduranceMode: baseGates.enduranceMode, penetratorMode: baseGates.penetratorMode, distanceGliderMode: baseGates.distanceGliderMode, shapeKeep: baseGates.shapeKeep, clSlope: baseGates.clSlope, ar: baseGates.ar, slenderness: baseGates.slenderness, bodyRatio: baseGates.bodyRatio},
      {cambered: baseGates.cambered, enduranceMode: 0.7, penetratorMode: 0.2, distanceGliderMode: 0.1, shapeKeep: 0.85, clSlope: baseGates.clSlope, ar: baseGates.ar, slenderness: baseGates.slenderness, bodyRatio: baseGates.bodyRatio},
      {cambered: 1, enduranceMode: 0, penetratorMode: 0, distanceGliderMode: 0.8, shapeKeep: 0.6, clSlope: baseGates.clSlope, ar: baseGates.ar, slenderness: baseGates.slenderness, bodyRatio: baseGates.bodyRatio},
    ];
    for (let vi = 0; vi < variants.length; vi++) {
      const gates = variants[vi];
      for (const alpha of [-1.1, -0.2, 0, 0.07, 0.3, 1.0]) {
        for (const gamma of [-0.9, -0.1, 0, 0.2, 0.8]) {
          for (const v of [0.5, 2.5, 3.4, 8, 28]) {
            for (const alt of [0.2, 1.5, 4]) {
              for (const rate of [-0.5, 0, 0.4]) {
                for (const forceScale of [{lift: 1, drag: 1}, {lift: 0.9, drag: 1.25}]) {
                  const base = coefficients(alpha, aero, v, 'empirical');
                  const input = {mass: aero.mass, gates, forceScale, alpha, gamma, v, alt, q: 0.5 * 1.225 * v * v * aero.wingArea, rate, vx: v * Math.cos(gamma), vy: v * Math.sin(gamma), baseCl: base.cl, baseCd: base.cd};
                  const out = empiricalCorrections(input as any);
                  lines.push(JSON.stringify({id, gsm, variant: vi, alpha, gamma, v, alt, rate, forceScale, input, out}));
                  if (points === 0) roundtrip.gridSample = rt17({input, out});
                  points++;
                }
              }
            }
          }
        }
      }
    }
  }
  if (points !== 56700) throw new Error(`empirical grid count ${points}`);
  writeText('empirical/grid-56700.jsonl', lines.join('\n') + '\n');
  scenario.empiricalGrid = '7 planes × 3 gate variants × 6 alpha × 5 gamma × 5 v × 3 alt × 3 rate × 2 forceScale = 56,700, order = Object.keys(planes)';

  // 7. geomunion rings: wings/bodySide per plane + synthetic degenerate cases.
  const unionCases: any[] = [];
  for (const id of planeIds) {
    const state: any = replay(papers[0], planes[id].steps.length, planes[id].steps);
    for (const [kind, polys] of [['wings', state.wingLayers ?? state.flightLayers ?? state.layers], ['bodySide', state.bodySideLayers ?? []]] as const) {
      if (!polys.length) continue;
      const cap = captureMerge(polys);
      unionCases.push({case: `${id}/${kind}`, kind, inputs: polys, outputs: cap.shape, scales: cap.scales, attempts: cap.attempts});
    }
  }
  const rect = (x0: number, y0: number, x1: number, y1: number): P2[] => [{x: x0, y: y0}, {x: x1, y: y0}, {x: x1, y: y1}, {x: x0, y: y1}];
  const synth: {name: string; run: () => any}[] = [
    {name: 'identical-overlap', run: () => captureMerge([rect(0, 0, 1, 1), rect(0, 0, 1, 1)])},
    {name: 'duplicate-vertices', run: () => captureMerge([[{x: 0, y: 0}, {x: 0, y: 0}, {x: 2, y: 0}, {x: 2, y: 1}, {x: 0, y: 1}, {x: 0, y: 0}]])},
    {name: 'near-coincident-1e-10', run: () => captureMerge([rect(0, 0, 1, 1), rect(1e-10, 0, 2, 1)])},
    {name: 'translated-1e6', run: () => captureMerge([rect(1e6, 1e6, 1e6 + 1, 1e6 + 1), rect(1e6 + 0.5, 1e6, 1e6 + 1.5, 1e6 + 1)])},
    {name: 'degenerate-area-filtered', run: () => ({error: (() => { try { captureMerge([rect(0, 0, 1e-7, 1e-6)]); return null; } catch (e) { return String(e); } })()})},
    {name: 'hole-rings', run: () => {
      const outer: [number, number][] = [[0, 0], [4, 0], [4, 4], [0, 4], [0, 0]];
      const hole: [number, number][] = [[1, 1], [1, 3], [3, 3], [3, 1], [1, 1]];
      const shape = polygonClipping.union([[outer, hole]] as any);
      return {shape};
    }},
    {name: 'empty', run: () => ({error: (() => { try { captureMerge([]); return null; } catch (e) { return String(e); } })()})},
  ];
  for (const s of synth) unionCases.push({case: `synthetic/${s.name}`, kind: 'synthetic', inputs: null, ...s.run()});
  writeJson('geomunion/cases.json', unionCases);
  scenario.geomunion = 'per-plane wings/bodySide rings + 7 synthetic cases (identical overlap, duplicate vertices, near-coincident 1e-10, translated 1e6, degenerate filter, hole rings, empty)';

  // 8. Topology patches/creases for Face3D source tracking.
  for (const id of planeIds) {
    const state: any = replay(papers[0], planes[id].steps.length, planes[id].steps);
    const trace: any = traceTopology(papers[0], planes[id].steps as any, state.step);
    writeJson(`topology/${id}.json`, {version: TOPOLOGY_VERSION, patches: trace.patches, creases: trace.creases ?? null});
  }

  // 9. Papers / materials data for G6 parity.
  const materialRows: any[] = [];
  for (const grade of grades as any[]) {
    for (const gsm of weights) materialRows.push({grade: grade.id, gsm, profile: materialProfile(grade.id, gsm)});
  }
  writeJson('paper/materials.json', {papers, weights, grades, profiles: materialRows});
  scenario.materials = '8 grades × 3 gsm materialProfile; included to avoid a second export in G6';

  // 10. 3D full-precision matrix (v2), with wind descriptors instead of functions.
  const sheet = papers[0];
  const program = planes.suzanne.steps;
  const st: any = replay(sheet, program.length, program);
  const aero: any = extract(st, 100);
  const env: any = defaultEnvironment3D(defaultEnvironment());
  const windConst = (x: number, y: number, z: number) => ({kind: 'const', x, y, z});
  const baseThrow = {speed: 28, heading: 0, elevation: 5, roll: 0, omegaPitch: 0, omegaYaw: 0, omegaRoll: 0, height: 1.5};
  const trims: Record<string, any> = {
    default: DEFAULT_TRIM,
    left15: {...DEFAULT_TRIM, dihedralLeft: 15},
    both15: {...DEFAULT_TRIM, dihedralLeft: 15, dihedralRight: 15},
  };
  const bodies: Record<string, any> = {};
  for (const key of Object.keys(trims)) {
    const body: any = buildRigidBody(st, sheet, program, 100, aero, trims[key]);
    bodies[key] = {trim: key, inertia: body.inertia, faces: body.faces, exposed: body.exposed};
  }
  writeJson('flight3d/bodies.json', bodies);
  const runs = [
    {name: 'symmetric-no-wind', throwInput: baseThrow, wind: windConst(0, 0, 0), trim: 'default'},
    {name: 'right-wind-3', throwInput: baseThrow, wind: windConst(0, 0, 3), trim: 'default'},
    {name: 'left-wind-3', throwInput: baseThrow, wind: windConst(0, 0, -3), trim: 'default'},
    {name: 'updraft-2', throwInput: baseThrow, wind: windConst(0, 2, 0), trim: 'default'},
    {name: 'downdraft-2', throwInput: baseThrow, wind: windConst(0, -2, 0), trim: 'default'},
    {name: 'dihedral-left-15', throwInput: baseThrow, wind: windConst(0, 0, 0), trim: 'left15'},
    {name: 'dihedral-both-15', throwInput: baseThrow, wind: windConst(0, 0, 0), trim: 'both15'},
    {name: 'roll-30', throwInput: {...baseThrow, roll: 30}, wind: windConst(0, 0, 0), trim: 'default'},
    {name: 'yaw-20', throwInput: {...baseThrow, heading: 20}, wind: windConst(0, 0, 0), trim: 'default'},
    {name: 'yaw-rate-20', throwInput: {...baseThrow, omegaYaw: 20}, wind: windConst(0, 0, 0), trim: 'default'},
    {name: 'speed-8', throwInput: {...baseThrow, speed: 8}, wind: windConst(0, 0, 0), trim: 'default'},
    {name: 'elevation-60', throwInput: {...baseThrow, elevation: 60}, wind: windConst(0, 0, 0), trim: 'default'},
    {name: 'high-step-480hz-legacy-duplicate', throwInput: baseThrow, wind: windConst(0, 0, 0), trim: 'default'},
    {name: 'determinism-replay', throwInput: baseThrow, wind: windConst(0, 0, 0), trim: 'default'},
  ];
  const threeD: any[] = [];
  for (const run of runs) {
    const body = bodies[run.trim];
    const runEnv = {...env, wind: (_p: any) => ({x: run.wind.x, y: run.wind.y, z: run.wind.z})};
    const flight: any = simulate3D(initialState3D(run.throwInput as any, body.inertia, runEnv), body.exposed, aero, body.inertia, runEnv);
    threeD.push({name: run.name, throwInput: run.throwInput, wind: run.wind, trim: run.trim, modelVersion: flight.modelVersion, samples: flight.samples, contact: flight.contact, summary: {horizontalDistance: flight.horizontalDistance, pathLength: flight.pathLength, lateralDrift: flight.lateralDrift, duration: flight.duration, maxHeight: flight.maxHeight, maxSpeed: flight.maxSpeed, turns: flight.turns}});
  }
  const fastBody = buildRigidBody(st, sheet, program, 100, aero);
  const fast = simulate3D(initialState3D(baseThrow as any, fastBody.inertia, env), fastBody.exposed, aero, fastBody.inertia, env, {hz: 480, sampleEvery: 16});
  writeJson('flight3d/matrix-14.json', {version: 2, runs: threeD, convergence480: {modelVersion: fast.modelVersion, summary: {horizontalDistance: fast.horizontalDistance, duration: fast.duration, maxHeight: fast.maxHeight, turns: fast.turns}}});
  scenario.flight3d = 'suzanne/a4/100g, 14 runs mirroring scripts/flight3d-validation.ts, high-step label is a base duplicate; real 480Hz convergence uses no trim; wind stored as descriptors';

  // 11. Convergence grid metadata (B-level supplementary fixture).
  const grid = convergenceGrid();
  writeJson('convergence/grid-meta.json', grid.map((c: any) => ({id: c.id, paper: c.paper, gsm: c.gsm, angle: c.angle, speed: c.speed, wind: c.wind, distanceDifference: c.distanceDifference, durationDifference: c.durationDifference ?? null})));
  scenario.convergenceGrid = 'inputs [0,20,45,75]×[6,15,28], weights=[80], sorted by distanceDifference; metadata only, full Flight samples not frozen';

  rawbytes.materials = bytesRecord({papers, weights, grades});
  writeJson('roundtrip17.json', roundtrip);
  writeJson('rawbytes.json', rawbytes);

  let git: {head: string; tag: string; dirty: boolean; worktree: string};
  let toolchain: {node: string; npm: string; go: string};
  const manifestFile = path.join(out, 'MANIFEST.json');
  // Golden bytes must not depend on the current branch, HEAD or worktree dirt.
  // Once captured, preserve the original capture metadata across reloads by
  // reading it from the frozen fixture (staging output never has a manifest yet).
  const previousManifest = fs.existsSync(path.join(frozenDir, 'MANIFEST.json')) ? path.join(frozenDir, 'MANIFEST.json') : manifestFile;
  if (fs.existsSync(previousManifest)) {
    try {
      const previous = JSON.parse(fs.readFileSync(previousManifest, 'utf8'));
      if (previous.git) git = previous.git;
      if (previous.toolchain) toolchain = previous.toolchain;
    } catch { /* fall through to fresh capture metadata */ }
  }
  if (!git!) {
    const gitHead = execSync('git rev-parse HEAD', {cwd: root, encoding: 'utf8'}).trim();
    let tag = '';
    try { tag = execSync('git describe --tags --exact-match', {cwd: root, encoding: 'utf8'}).trim(); } catch { tag = '(none)'; }
    const dirty = execSync('git status --porcelain --untracked-files=all', {cwd: root, encoding: 'utf8'}).trim().length > 0;
    git = {head: gitHead, tag, dirty, worktree: root};
  }
  if (!toolchain!) toolchain = {node: process.version, npm: '11.20.0', go: 'go1.27.4 windows/amd64'};
  const manifest = {
    kind: 'foldfly-golden-v6',
    capturedNote: 'TS/v6 baseline; generated 2026-11-30 Gate 0/G1; src and tests were unchanged relative to pre-go-baseline',
    git,
    toolchain,
    versions: {FLIGHT_MODEL_VERSION: 6, FOLD_ENGINE_VERSION: FOLD_ENGINE_VERSION, FLIGHT_3D_MODEL_VERSION: 2, GHOST_VERSION, HANGAR_VERSION: 2, TRIM_VERSION: 1, TOPOLOGY_VERSION, FREESTYLE_DESIGN_VERSION, CUSTOM_PLANE_FORMAT_VERSION: 1, FOLD_SESSION_VERSION: 1},
    counts: {replayLayers: replayLayers.length, aero: aero21.length, anchors: anchors.length, trajectories: trajIndex.length, empiricalGridPoints: points, geomunionCases: unionCases.length, threeDRuns: threeD.length, convergenceGridRows: grid.length, fixtureFiles: files.length},
    scenarios: scenario,
    scopeNote: 'One-shot v6 export. v7 authoritative A-level vectors are generated in G8, not here.',
    files,
    selfHashNote: 'MANIFEST.sha256 contains sha256 of this MANIFEST.json; MANIFEST itself is excluded from files[]',
  };
  const manifestText = JSON.stringify(manifest);
  const manifestShaFile = path.join(out, 'MANIFEST.sha256');
  for (const file of [manifestFile, manifestShaFile]) if (fs.existsSync(file)) fs.chmodSync(file, 0o644);
  fs.writeFileSync(manifestFile, manifestText, 'utf8');
  fs.chmodSync(manifestFile, 0o444);
  fs.writeFileSync(manifestShaFile, sha(manifestText) + '  MANIFEST.json\n', 'utf8');
  fs.chmodSync(manifestShaFile, 0o444);
  // Publish only after every check above passed AND the staged output is
  // byte-identical to the frozen fixture on the recording platform. Never
  // overwrite the frozen fixture from a drifted/other platform implicitly.
  if (publish) {
    if (!isRecordingPlatform) {
      throw new Error(`--publish refused: recording platform is win32 + node ${RECORDING_NODE}, this is ${process.platform} + ${process.version}; staged output kept at ${out}`);
    }
    const frozenManifestPath = path.join(frozenDir, 'MANIFEST.json');
    if (!fs.existsSync(frozenManifestPath) || fs.readFileSync(frozenManifestPath, 'utf8') !== manifestText) {
      throw new Error(`--publish refused: staged manifest differs from frozen; staged output kept at ${out}`);
    }
    for (const file of files) {
      const src = path.join(out, file.path);
      const dst = path.join(frozenDir, file.path);
      if (fs.existsSync(dst)) {
        if (fs.readFileSync(dst).equals(fs.readFileSync(src))) continue;
        fs.chmodSync(dst, 0o644);
      }
      fs.mkdirSync(path.dirname(dst), {recursive: true});
      fs.copyFileSync(src, dst);
      fs.chmodSync(dst, 0o444);
    }
    console.log(`G1 golden publish: staged output verified byte-identical and published to ${frozenDir}`);
  }
  console.log(`G1 golden export complete: ${files.length} files, ${points} empirical points, manifest sha256 ${sha(manifestText)}`);
  console.log(`GOLDEN_OUT=${out}`);
}

main();
