import {describe, it, expect} from 'vitest';
import {readFileSync} from 'node:fs';
import {createHash} from 'node:crypto';
import {
  empiricalCorrections,
  type EmpiricalCorrections,
  type EmpiricalGates,
  type EmpiricalInput,
} from '../src/aero/empirical';
import {FLIGHT_MODEL_VERSION, simulate} from '../src/aero/integrator';
import {prepareSolver} from '../src/aero/solver';
import {coefficients} from '../src/aero/model';
import {extract} from '../src/aero/extract';
import {replay} from '../src/fold/engine';
import {planes} from '../src/fold/planes';
import {papers} from '../src/paper/papers';
import {calibrationReport} from '../src/aero/calibrate';

const doc = (name: string) => readFileSync(new URL(`../${name}`, import.meta.url), 'utf8');
const frozenJson = (name: string) => JSON.parse(readFileSync(new URL(`../tests/golden/v6/${name}`, import.meta.url), 'utf8'));

// The v6 fixtures were recorded on win32 + node v26.13.1 (MANIFEST.toolchain).
// On that recording platform the exact serialized SHA-256 hashes and anchor
// bits are enforced. On other V8 builds transcendental last-bit drift changes
// the serialized hash, so the same data is gated field by field against the
// frozen full projections at the project's 1e-8 band instead — never skipped.
const RECORDING_NODE = 'v26.13.1';
const isRecordingPlatform = process.platform === 'win32' && process.version === RECORDING_NODE;
const LEGACY_FIELDS = ['t', 'x', 'y', 'pitch', 'z', 'psi', 'phi', 'vx', 'vy', 'vz', 'alpha', 'beta', 'airSpeed', 'q', 'cl', 'cd', 'ax', 'ay', 'az'] as const;
const FIELD_TOL = 1e-8;

/** 冻结的 v6 公式参照(仅测试使用)：抽取前的 integrator/solver 公共块逐式拷贝。 */
function legacyEmpirical(input: EmpiricalInput): EmpiricalCorrections {
  const {mass, gates, forceScale, alpha, gamma, v, alt, q, rate, vx, vy, baseCl, baseCd} = input;
  const {
    cambered, enduranceMode, penetratorMode, distanceGliderMode,
    shapeKeep, clSlope, ar, slenderness, bodyRatio,
  } = gates;
  const smoothstep = (edge0: number, edge1: number, x: number) => {
    const s = Math.max(0, Math.min(1, (x - edge0) / (edge1 - edge0)));
    return s * s * (3 - 2 * s);
  };
  const speedGate = (v * v) / (v * v + 0.08);
  const attached = Math.exp(-((alpha / 0.24) ** 2)) * speedGate;
  const climbUnload = smoothstep(0.24, -0.02, gamma);
  const shallowGlide = smoothstep(-1.0, -0.30, vy) * smoothstep(3.4, 2.5, alt);
  const activeEndurance = enduranceMode * smoothstep(0.08, -0.02, gamma) * shallowGlide;
  const slowEndurance = activeEndurance * Math.exp(-((v / 3.4) ** 2)) * attached * shapeKeep;
  const clCamber = 1.92 * slowEndurance;
  const cl = (baseCl + clCamber) * forceScale.lift;
  const steepClimbPenalty =
    (1 - penetratorMode) * (1 - enduranceMode) * smoothstep(0.016, 0.22, gamma) * 0.024;
  const weightSupport = 0.76 + 0.0512 * distanceGliderMode - 0.0285 * penetratorMode + 0.224 * slowEndurance;
  const neededCl = Math.max(0, (mass * 9.81 * Math.max(0.2, Math.cos(gamma)) * weightSupport) / Math.max(1e-4, q) - clCamber);
  const alphaEq = neededCl / clSlope;
  const maxTrim = 0.10 + 0.12 * slowEndurance;
  const glideTrim = Math.min(maxTrim, alphaEq);
  const trim = cambered * speedGate * (climbUnload * glideTrim + steepClimbPenalty);
  const highSpeedEnduranceBrake =
    enduranceMode * (smoothstep(2.0, 3.8, v) * 0.035 + smoothstep(0.35, 0.50, gamma) * 0.55);
  const overSteepPenetrator = penetratorMode * smoothstep(0.70, 0.92, gamma) * 0.12;
  const finenessPenalty = 1 + 0.45 * Math.max(0, 1.05 - slenderness) + 0.25 * bodyRatio;
  const cd0Clean =
    (0.0165 - 0.0031 * distanceGliderMode + 0.00090 * penetratorMode - 0.0138 * slowEndurance) *
      finenessPenalty * (1 + 0.2 * (1 - shapeKeep)) +
    highSpeedEnduranceBrake + overSteepPenetrator;
  const eOswald =
    (0.80 + 0.15 * distanceGliderMode + 0.05 * penetratorMode + 7.20 * slowEndurance) * (1 - 0.15 * (1 - shapeKeep));
  const cdInduced = (cl * cl) / (Math.PI * ar * eOswald);
  const cdClean = (cd0Clean + cdInduced) * forceScale.drag;
  const climbDragOpen =
    (1 - penetratorMode) * (1 - enduranceMode) * smoothstep(0.016, 0.22, gamma) * 0.62;
  const cdBlend = cambered * attached * (1 - climbDragOpen);
  const cd = baseCd * (1 - cdBlend) + cdClean * cdBlend;
  const ayApprox = (v ? (((-cd * vy + cl * vx) / v) * q) / mass : 0) - 9.81;
  const axApprox = v ? (((-cd * vx - cl * vy) / v) * q) / mass : 0;
  const gammaDot = (vx * ayApprox - vy * axApprox) / (v * v + 2.5);
  const effectiveRate = rate - cambered * climbUnload * 0.85 * gammaDot;
  return {cl, cd, clCamber, trim, cd0Clean, cdInduced, cdSeparated: 0, eOswald, cdBlend, effectiveRate};
}

const fields = ['cl', 'cd', 'clCamber', 'trim', 'cd0Clean', 'cdInduced', 'cdSeparated', 'eOswald', 'cdBlend', 'effectiveRate'] as const;

describe('经验公式单一来源(P0-3 等价重构)', () => {
  it('确定性网格上逐位复现抽取前的经验修正', () => {
    const ids = Object.keys(planes) as (keyof typeof planes)[];
    let points = 0;
    for (const id of ids) {
      const gsm = id === 'suzanne' || id === 'mach5' ? 100 : 80;
      const program = planes[id].steps;
      const aero = extract(replay(papers[0], program.length, program), gsm);
      const baseGates = prepareSolver(aero).gates;
      const variants: EmpiricalGates[] = [
        {
          cambered: baseGates.cambered, enduranceMode: baseGates.enduranceMode,
          penetratorMode: baseGates.penetratorMode, distanceGliderMode: baseGates.distanceGliderMode,
          shapeKeep: baseGates.shapeKeep, clSlope: baseGates.clSlope, ar: baseGates.ar,
          slenderness: baseGates.slenderness, bodyRatio: baseGates.bodyRatio,
        },
        {
          cambered: baseGates.cambered, enduranceMode: 0.7, penetratorMode: 0.2,
          distanceGliderMode: 0.1, shapeKeep: 0.85, clSlope: baseGates.clSlope,
          ar: baseGates.ar, slenderness: baseGates.slenderness, bodyRatio: baseGates.bodyRatio,
        },
        {
          cambered: 1, enduranceMode: 0, penetratorMode: 0, distanceGliderMode: 0.8,
          shapeKeep: 0.6, clSlope: baseGates.clSlope, ar: baseGates.ar,
          slenderness: baseGates.slenderness, bodyRatio: baseGates.bodyRatio,
        },
      ];
      for (const gates of variants) {
        for (const alpha of [-1.1, -0.2, 0, 0.07, 0.3, 1.0]) {
          for (const gamma of [-0.9, -0.1, 0, 0.2, 0.8]) {
            for (const v of [0.5, 2.5, 3.4, 8, 28]) {
              for (const alt of [0.2, 1.5, 4]) {
                for (const rate of [-0.5, 0, 0.4]) {
                  for (const forceScale of [{lift: 1, drag: 1}, {lift: 0.9, drag: 1.25}]) {
                    const base = coefficients(alpha, aero, v, 'empirical');
                    const input: EmpiricalInput = {
                      mass: aero.mass, gates, forceScale, alpha, gamma, v, alt,
                      q: 0.5 * 1.225 * v * v * aero.wingArea, rate,
                      vx: v * Math.cos(gamma), vy: v * Math.sin(gamma),
                      baseCl: base.cl, baseCd: base.cd,
                    };
                    const actual = empiricalCorrections(input);
                    const oracle = legacyEmpirical(input);
                    for (const field of fields) {
                      expect(Object.is(actual[field], oracle[field]), `${id}.${field}`).toBe(true);
                      expect(Number.isFinite(actual[field]), `${id}.${field} finite`).toBe(true);
                    }
                    points++;
                  }
                }
              }
            }
          }
        }
      }
    }
    expect(points).toBe(7 * 3 * 6 * 5 * 5 * 3 * 3 * 2);
  }, 30000);

  it('六锚点结果与冻结基线一致（记录平台逐位相同，其他平台逐字段 ≤1e-8）', () => {
    const expected: Record<string, [number, number]> = {
      dart: [11.681638509348762, 1.1828534935061574],
      suzanne: [68.32965128489099, 7.935900527698984],
      mach5: [88.07884604483073, 12.19092204921499],
      skyking: [59.22945713434566, 29.357355680828917],
      zerofighter: [59.673530684636525, 28.979606362570728],
    };
    const rows = calibrationReport();
    const frozen = frozenJson('anchors/calibration-6.json') as {id: string; metric: string; result: {distance: number; duration: number; landed: boolean}}[];
    expect(rows).toHaveLength(frozen.length);
    let maxDiff = 0, worst = '';
    for (let i = 0; i < frozen.length; i++) {
      const row = rows[i], f = frozen[i];
      expect(row.id).toBe(f.id);
      expect(row.metric).toBe(f.metric);
      expect(Number.isFinite(row.result!.distance)).toBe(true);
      expect(Number.isFinite(row.result!.duration)).toBe(true);
      expect(row.result!.landed).toBe(f.result.landed);
      const dd = Math.abs(row.result!.distance - f.result.distance);
      const du = Math.abs(row.result!.duration - f.result.duration);
      if (dd > maxDiff) { maxDiff = dd; worst = `${f.id}.${f.metric}.distance`; }
      if (du > maxDiff) { maxDiff = du; worst = `${f.id}.${f.metric}.duration`; }
      expect(row.result!.distance.toFixed(2)).toBe(f.result.distance.toFixed(2));
      expect(row.result!.duration.toFixed(2)).toBe(f.result.duration.toFixed(2));
      if (isRecordingPlatform) {
        expect(Object.is(row.result!.distance, f.result.distance), `${f.id}.distance exact`).toBe(true);
        expect(Object.is(row.result!.duration, f.result.duration), `${f.id}.duration exact`).toBe(true);
      } else {
        expect(dd, `${f.id}.distance vs frozen`).toBeLessThanOrEqual(FIELD_TOL);
        expect(du, `${f.id}.duration vs frozen`).toBeLessThanOrEqual(FIELD_TOL);
      }
    }
    for (const [id, values] of Object.entries(expected)) {
      const row = rows.find(r => r.id === id)!;
      expect(row.result!.distance.toFixed(2)).toBe(values[0].toFixed(2));
      expect(row.result!.duration.toFixed(2)).toBe(values[1].toFixed(2));
      if (isRecordingPlatform) {
        expect(Object.is(row.result!.distance, values[0])).toBe(true);
        expect(Object.is(row.result!.duration, values[1])).toBe(true);
      } else {
        expect(Math.abs(row.result!.distance - values[0])).toBeLessThanOrEqual(FIELD_TOL);
        expect(Math.abs(row.result!.duration - values[1])).toBeLessThanOrEqual(FIELD_TOL);
      }
    }
    console.log(`[anchors] platform=${process.platform}+${process.version} exact=${isRecordingPlatform} maxDiff=${maxDiff} worst=${worst}`);
  });

  it('五场景轨迹与冻结基线一致（记录平台精确哈希，其他平台逐样本 × 19 字段 ≤1e-8）', () => {
    const cases = [
      {id: 'dart' as const, angle: 0, speed: 20, gsm: 80, n: 38, hash: '53e8f69a99c579fb3f6bb32aa867dc366bcb3739c9f9e1194c3803672feee67a'},
      {id: 'suzanne' as const, angle: 0, speed: 28, gsm: 100, n: 241, hash: '47646e5126330f90c2997deae18d1ccd675437f3573ec5e0e7a42772834c81d5'},
      {id: 'mach5' as const, angle: 40, speed: 28, gsm: 100, n: 369, hash: '20e53436c8cd6f1ac56147fb1940ca92d1d3a4972054c4b792e28c0f5d7c02f4'},
      {id: 'skyking' as const, angle: 20, speed: 8, gsm: 80, n: 884, hash: '26efcccc346b573bdc87df961adbefc0eb4a50b31a1cf7ed35cf742f34826c73'},
      {id: 'zerofighter' as const, angle: 20, speed: 8, gsm: 80, n: 872, hash: '0017ca339b4652bea289f8c993de29b5d86dbfe2f3376bc09ede424af6334269'},
    ];
    let fieldMax = 0, fieldWorst = '', samplesChecked = 0, exactMatches = 0;
    for (const c of cases) {
      const program = planes[c.id].steps;
      const aero = extract(replay(papers[0], program.length, program), c.gsm);
      const flight = simulate(aero, {angle: c.angle, speed: c.speed, wind: 0});
      expect(flight.samples).toHaveLength(c.n);
      // 只投影 P1-1 之前的遥测字段:采样新增的相对风/方向字段不得改变已冻结的轨迹指纹。
      const projected = flight.samples.map(s => Object.fromEntries(LEGACY_FIELDS.map(key => [key, s[key]])));
      const hash = createHash('sha256').update(JSON.stringify(projected)).digest('hex');
      if (isRecordingPlatform) {
        expect(hash, `${c.id} recording-platform exact hash`).toBe(c.hash);
      } else {
        // 非记录平台：冻结完整 projections 逐样本逐字段门禁（不得仅比较摘要）。
        const frozen = frozenJson(`trajectories/${c.id}.json`) as {
          spec: {id: string; angle: number; speed: number; gsm: number; n: number; hash: string};
          summary: {distance: number; duration: number; height: number; landed: boolean; drift: number | null};
          projections: Record<string, number>[];
        };
        expect(frozen.spec.id).toBe(c.id);
        expect(frozen.spec.angle).toBe(c.angle);
        expect(frozen.spec.speed).toBe(c.speed);
        expect(frozen.spec.gsm).toBe(c.gsm);
        expect(frozen.spec.n).toBe(c.n);
        expect(frozen.projections).toHaveLength(c.n);
        for (let i = 0; i < c.n; i++) {
          for (const field of LEGACY_FIELDS) {
            const want = frozen.projections[i][field], got = projected[i][field] as number;
            expect(Number.isFinite(want) && Number.isFinite(got), `${c.id}[${i}].${field} finite`).toBe(true);
            const d = Math.abs(want - got);
            if (d > fieldMax) { fieldMax = d; fieldWorst = `${c.id}[${i}].${field}`; }
            if (d > FIELD_TOL) throw new Error(`${c.id}[${i}].${field} diff ${d} > ${FIELD_TOL}`);
          }
          samplesChecked++;
        }
        for (const key of ['distance', 'duration', 'height'] as const) {
          const d = Math.abs(frozen.summary[key] - flight[key]);
          expect(Number.isFinite(flight[key])).toBe(true);
          expect(d, `${c.id}.summary.${key}`).toBeLessThanOrEqual(FIELD_TOL);
          if (d > fieldMax) { fieldMax = d; fieldWorst = `${c.id}.summary.${key}`; }
        }
        expect(flight.landed).toBe(frozen.summary.landed);
        if (frozen.summary.drift !== null) expect(Math.abs((flight.drift ?? 0) - frozen.summary.drift)).toBeLessThanOrEqual(FIELD_TOL);
        if (hash === c.hash) exactMatches++;
      }
    }
    if (isRecordingPlatform) {
      console.log(`[trajectories] recording platform ${process.platform}+${process.version}: exact hashes enforced for 5/5 trajectories`);
    } else {
      console.log(`[trajectories] platform=${process.platform}+${process.version} exactHashMatches=${exactMatches}/5 frozenSummaryUsed; field gate: ${samplesChecked} samples x ${LEGACY_FIELDS.length} fields maxDiff=${fieldMax} worst=${fieldWorst}`);
    }
  });

  it('保持纯逻辑边界与版本纪律', () => {
    const empirical = doc('src/aero/empirical.ts').replace(/\/\*[\s\S]*?\*\//g, '').replace(/\/\/.*/g, '');
    for (const forbidden of ['window', 'document', 'localStorage', 'three', 'Math.hypot', 'Math.atan2', 'coefficients(']) {
      expect(empirical).not.toContain(forbidden);
    }
    expect(doc('src/aero/integrator.ts')).toContain('empiricalCorrections(');
    expect(doc('src/aero/solver.ts')).toContain('empiricalCorrections(');
    expect(doc('src/aero/integrator.ts')).not.toContain('function smoothstep(');
    expect(FLIGHT_MODEL_VERSION).toBe(6);
  });
});
