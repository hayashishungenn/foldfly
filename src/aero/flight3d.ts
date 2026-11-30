import {GAMEPLAY_STEPS_PER_SECOND, GRAVITY, TELEMETRY_SAMPLES_PER_SECOND} from './constants';
/**
 * 三维六自由度飞行引擎(Phase 05 / 5.3–5.16)。
 *
 * 纯逻辑:无 DOM/WebGL。复用 Phase 02 的统一气动力系数与 Phase 03 的真实折叠
 * 三维面片、Phase 04 的材料/调校配置。采用右手系与 [w,x,y,z] 四元数(见 vec3.ts)。
 * 本模块独立 opt-in,不改动已验证的二维 gameplay(5.17)。
 *
 * 气动力:对每个**暴露的**三维翼面三角形(层序最低的可见面,避免重叠纸层
 * 重复产生升力)按局部相对气流(含 ω×r 旋转诱导速度)计算升阻力,以力臂 r×F
 * 累加力矩;惯性张量来自真实面片积分;姿态用四元数积分并归一化。
 */
import type {Aero} from './extract';
import {coefficients} from './model';
import type {FoldState} from '../fold/engine';
import type {Sheet} from '../fold/engine';
import type {FoldStep} from '../fold/types';
import {foldedGeometry3D, type Face3D} from '../fold/geometry-out';
import {traceTopology} from '../fold/topology';
import {add, cross, dot, integrateQuat, length, normalize, quatAxisAngle, quatMultiply, rotate, scale, slerp, sub, vec, type Quat, type Vec3} from './vec3';
import {angularAcceleration, inertiaFromFaces, type InertiaTensor} from './inertia3d';
import type {Point3} from '../fold/geometry3d';
import type {Environment} from './solver';
import type {TrimConfig} from '../paper/trim';

export const FLIGHT_3D_MODEL_VERSION = 2;

/** 三维风场查询接口(5.5):由位置与时间返回局部空气速度 m/s。 */
export type WindField = (position: Vec3, t: number) => Vec3;

export type Environment3D = {
  density: number;
  viscosity: number;
  wind: WindField;
  gravity: number;
  /** 场景边界(m) */
  bounds: {x: number; y: number; z: number};
  ceiling: number;
};

export type Throw3D = {
  /** 初速 m/s */
  speed: number;
  /** 水平投掷方向角(度,0=+x,+z 为右) */
  heading: number;
  /** 仰角(度) */
  elevation: number;
  /** 初始横滚角(度) */
  roll: number;
  /** 初始俯仰/偏航/横滚角速度(度/s) */
  omegaPitch: number;
  omegaYaw: number;
  omegaRoll: number;
  /** 释放高度 m */
  height: number;
};

export type Sample3D = {
  t: number;
  position: Vec3;
  velocity: Vec3;
  q: Quat;
  omega: Vec3;
  /** 机体系相对气流(含风) */
  airSpeed: number;
  alphaDeg: number;
  betaDeg: number;
  force: Vec3;
  moment: Vec3;
};

export type Contact = {kind: 'ground' | 'wall' | 'ceiling' | 'timeout' | 'numeric'; point: Vec3; t: number};

export type Flight3D = {
  samples: Sample3D[];
  contact: Contact;
  /** 起点到终点的水平直线距离 m */
  horizontalDistance: number;
  /** 沿轨迹累计长度 m */
  pathLength: number;
  /** 侧向偏移 m */
  lateralDrift: number;
  duration: number;
  maxHeight: number;
  maxSpeed: number;
  turns: number;
  modelVersion: number;
};

export type Simulation3DOptions = {
  hz?: number;
  maxTime?: number;
  /** 每 N 步采样一次(默认按 1/30 s) */
  sampleEvery?: number;
};

export function defaultEnvironment3D(wind: Environment): Environment3D {
  return {
    density: wind.density,
    viscosity: wind.kinematicViscosity,
    gravity: GRAVITY,
    wind: p => vec(wind.wind, wind.verticalWind ?? 0, wind.crosswind),
    bounds: {x: 120, y: 120, z: 120},
    ceiling: 40,
  };
}

/** 由折叠状态构建三维物理体:几何面片、惯量、质量、重心。 */
export function buildRigidBody(
  state: FoldState,
  sheet: Sheet,
  program: readonly FoldStep[],
  gsm: number,
  aero: Aero,
  trim?: TrimConfig,
): {faces: Face3D[]; inertia: InertiaTensor; exposed: Face3D[]} {
  const topo = traceTopology(sheet, program, state.step);
  const geo = foldedGeometry3D(state, sheet, program, topo.patches);
  // 折叠面片坐标 (x=翼展, y=纵向, z=高度) → 机体世界轴 (前=−y, 上=z, 右=−x)。
  // 该映射行列式 +1(纯旋转),法向随之正确变换;若用 det=−1 的反射会使升力朝下。
  const toBody = (v: Point3): Vec3 => vec(-v.y, v.z, -v.x);
  const original = geo.faces.map(f => {
    const vertices = f.vertices.map(toBody);
    let normal = toBody(f.normal);
    // 翼面取朝上的外法向:顶点绕序可能与"正面"定义相反,统一后升力才指向机体上方
    if (f.kind === 'wing' && normal.y < 0) {
      normal = scale(normal, -1);
      vertices.reverse();
    }
    return {...f, vertices, normal};
  });
  // 5.9/4.10:调校旋转真实翼面(左右独立),法向随之改变,惯量按新几何重算
  const faces = trim ? applyTrimToFaces(original, trim) : original;
  const facePoints = faces.map(f => f.vertices);
  const inertia = inertiaFromFaces(facePoints, gsm);
  // 暴露面:层序最低的可见面(其余为被覆盖层,不重复产生升力)
  const exposed = faces.filter(f => f.kind !== 'body' ? f.layer === 0 : true);
  // 质量/面积交叉校验:3D 面片积分必须与二维几何+克重推导值闭合,不靠机型 ID 补齐
  if (!(aero.mass > 0) || !Number.isFinite(aero.mass) || Math.abs(inertia.mass - aero.mass) / aero.mass > 1e-6) {
    throw new Error(`三维质量与几何/克重不一致:${inertia.mass} vs ${aero.mass}`);
  }
  if (!(aero.wingArea > 0) || !Number.isFinite(aero.wingArea)) throw new Error('有效气动面积无效');
  return {faces, inertia, exposed};
}

/** 上反角旋转翼面:绕机身纵向轴(+x)旋转,左翼为负侧、右翼为正侧。 */
export function applyTrimToFaces(faces: readonly Face3D[], trim: TrimConfig): Face3D[] {
  const wingXs = faces.filter(f => f.kind === 'wing').flatMap(f => f.vertices.map(v => v.x));
  if (!wingXs.length || (!trim.dihedralLeft && !trim.dihedralRight && !trim.winglet)) return faces.map(f => ({...f}));
  const center = (Math.min(...wingXs) + Math.max(...wingXs)) / 2;
  return faces.map(f => {
    if (f.kind !== 'wing') return {...f};
    const centroidX = f.vertices.reduce((s, v) => s + v.x, 0) / f.vertices.length;
    const angleDeg = centroidX < center ? trim.dihedralLeft : trim.dihedralRight;
    const angle = (angleDeg * Math.PI) / 180;
    if (!angle && !trim.winglet) return {...f};
    const q = quatAxisAngle(vec(1, 0, 0), angle);
    const vertices = f.vertices.map(v => {
      const rel = {x: v.x - center, y: v.y, z: v.z};
      const rot = rotate(q, rel);
      return {x: center + rot.x, y: rot.y, z: rot.z};
    });
    // 由旋转后的顶点重算法向(面片姿态随之改变)
    const a = vertices[0], b = vertices[1] ?? a, c = vertices[2] ?? a;
    const n = cross(sub(b, a), sub(c, a));
    const len = length(n);
    return {...f, vertices, normal: len > 1e-12 ? {x: n.x / len, y: n.y / len, z: n.z / len} : f.normal};
  });
}

/** 由投掷参数构造确定性初值。 */
export function initialState3D(throwInput: Throw3D, inertia: InertiaTensor, env: Environment3D): Flight3DState {
  if (![throwInput.speed, throwInput.heading, throwInput.elevation, throwInput.roll, throwInput.omegaPitch, throwInput.omegaYaw, throwInput.omegaRoll, throwInput.height].every(Number.isFinite)) throw new Error('投掷参数必须为有限数');
  if (throwInput.speed <= 0 || throwInput.height < 0) throw new Error('初速必须为正且释放高度非负');
  const heading = (throwInput.heading * Math.PI) / 180;
  const elevation = (throwInput.elevation * Math.PI) / 180;
  const roll = (throwInput.roll * Math.PI) / 180;
  const horizontal = throwInput.speed * Math.cos(elevation);
  const q = quatMultiply(
    quatMultiply(quatAxisAngle(vec(0, 1, 0), -heading), quatAxisAngle(vec(0, 0, 1), roll)),
    quatAxisAngle(vec(1, 0, 0), elevation),
  );
  const omega = vec(
    (throwInput.omegaPitch * Math.PI) / 180,
    (throwInput.omegaYaw * Math.PI) / 180,
    (throwInput.omegaRoll * Math.PI) / 180,
  );
  void inertia;
  void env;
  return {
    t: 0,
    position: vec(0, throwInput.height, 0),
    velocity: vec(horizontal * Math.cos(heading), throwInput.speed * Math.sin(elevation), horizontal * Math.sin(heading)),
    q,
    omega,
  };
}

export type Flight3DState = {t: number; position: Vec3; velocity: Vec3; q: Quat; omega: Vec3};

/** 局部翼面气动力 + 全机力矩(5.6–5.8)。 */
export function forcesAt(
  st: Flight3DState,
  faces: readonly Face3D[],
  aero: Aero,
  inertia: InertiaTensor,
  env: Environment3D,
): {force: Vec3; moment: Vec3; airSpeed: number; alphaDeg: number; betaDeg: number} {
  const cgLocal = inertia.cg;
  const {n, r, up} = bodyAxesFor(st.q);
  void n; void up;
  const wind = env.wind(st.position, st.t);
  let force = vec(0, -inertia.mass * env.gravity, 0);
  let moment = vec();
  // 只有近似水平的翼面产生升力;机身竖直纸面只提供侧面阻力(避免把折层重复当机翼)
  const lifting = faces.filter(f => f.area > 1e-8 && f.normal.y > 0.5);
  const totalLiftingArea = Math.max(1e-9, lifting.reduce((s, f) => s + f.area, 0));
  if (!(aero.wingArea > 0) || !Number.isFinite(aero.wingArea)) throw new Error('有效气动面积无效');
  // 全机统一按 extract 的翼面积缩放,ΣF_lift = q·S_ref·CL,不再按 ΣAᵢ²/ΣAᵢ 缩小。
  const areaScale = aero.wingArea / totalLiftingArea;
  let speedAccum = 0;
  let opacity = 0;
  let alphaAccum = 0;
  let betaAccum = 0;
  for (const face of lifting) {
    if (face.area < 1e-9) continue;
    const centroid = face.vertices.reduce((s, v) => add(s, vec(v.x, v.y, v.z)), vec());
    const local = scale(centroid, 1 / face.vertices.length);
    const arm = sub(local, cgLocal); // 体坐标下相对重心的位置
    const armWorld = rotate(st.q, arm);
    const rotational = cross(st.omega, arm); // 体坐标下旋转诱导速度
    const pointLocalVelocity = add(st.velocity, rotate(st.q, rotational));
    const relative = sub(pointLocalVelocity, wind);
    const v = length(relative);
    if (v < 1e-6) continue;
    const flow = scale(relative, 1 / v);
    const normal = normalize(rotate(st.q, face.normal));
    const qDyn = 0.5 * env.density * v * v;
    const cosA = dot(normal, flow);
    const alpha = Math.asin(Math.max(-1, Math.min(1, -cosA))); // 来流自下而上为正迎角
    const beta = Math.asin(Math.max(-1, Math.min(1, dot(flow, r))));
    const c = coefficients(alpha, aero, v);
    let liftDir = sub(normal, scale(flow, dot(normal, flow)));
    if (length(liftDir) < 1e-8) liftDir = rotate(st.q, up);
    liftDir = normalize(liftDir);
    const lift = c.cl * qDyn * face.area * areaScale;
    const drag = c.cd * qDyn * face.area * areaScale;
    const f = add(scale(liftDir, lift), scale(flow, -drag));
    force = add(force, f);
    moment = add(moment, cross(armWorld, f));
    speedAccum += v * face.area;
    alphaAccum += alpha * face.area;
    betaAccum += beta * face.area;
    opacity += face.area;
  }
  // 机身侧视面积产生的侧面阻力:与来流侧滑相关,零侧滑时≈0,经验系数 0.02
  const sideFlow = dot(sub(st.velocity, wind), r);
  const bodyDrag = Math.sign(sideFlow) * 0.02 * aero.bodySideArea * 0.5 * env.density * sideFlow * sideFlow;
  force = add(force, scale(r, bodyDrag));
  const totalArea = Math.max(1e-9, opacity);
  return {
    force, moment,
    airSpeed: speedAccum / totalArea,
    alphaDeg: (alphaAccum / totalArea * 180) / Math.PI,
    betaDeg: (betaAccum / totalArea * 180) / Math.PI,
  };
}

function bodyAxesFor(q: Quat) {
  return {n: rotate(q, vec(1, 0, 0)), r: rotate(q, vec(0, 0, 1)), up: rotate(q, vec(0, 1, 0))};
}

/** 姿态与时间无关:按真实折叠顶点求当前最低点高度(而非重心高度)。 */
function lowestPointY(st: Flight3DState, faces: readonly Face3D[], cg: Vec3): number {
  return faces.reduce(
    (min, face) => face.vertices.reduce(
      (m, v) => Math.min(m, add(st.position, rotate(st.q, sub(v, cg))).y),
      min,
    ),
    Infinity,
  );
}

/** RK2 中点积分的导数(5.12)。 */
function derivative(st: Flight3DState, faces: readonly Face3D[], aero: Aero, inertia: InertiaTensor, env: Environment3D) {
  const a = forcesAt(st, faces, aero, inertia, env);
  const qConj: Quat = [st.q[0], -st.q[1], -st.q[2], -st.q[3]];
  const momentBody = rotate(qConj, a.moment);
  const angular = angularAcceleration(inertia, st.omega, momentBody);
  return {dV: scale(a.force, 1 / inertia.mass), dOmega: angular, a};
}

/** 三维刚体飞行模拟(确定性)。 */
export function simulate3D(
  initial: Flight3DState,
  faces: readonly Face3D[],
  aero: Aero,
  inertia: InertiaTensor,
  env: Environment3D,
  options: Simulation3DOptions = {},
): Flight3D {
  const hz = options.hz ?? GAMEPLAY_STEPS_PER_SECOND;
  if (!Number.isInteger(hz) || hz < 30 || hz > 1920) throw new Error('积分频率必须 30–1920 Hz');
  const dt = 1 / hz;
  const maxTime = options.maxTime ?? 60;
  const sampleEvery = options.sampleEvery ?? Math.max(1, Math.round(hz / TELEMETRY_SAMPLES_PER_SECOND));
  let st: Flight3DState = {...initial, q: [...initial.q] as Quat, omega: {...initial.omega}};
  const sample = (s: Flight3DState, a: ReturnType<typeof forcesAt>): Sample3D => ({
    t: s.t,
    position: {...s.position},
    velocity: {...s.velocity},
    q: [...s.q] as Quat,
    omega: {...s.omega},
    airSpeed: a.airSpeed,
    alphaDeg: a.alphaDeg,
    betaDeg: a.betaDeg,
    force: {...a.force},
    moment: {...a.moment},
  });
  let first = forcesAt(st, faces, aero, inertia, env);
  const samples: Sample3D[] = [sample(st, first)];
  let contact: Contact | null = null;
  let pathLength = 0;
  let maxHeight = st.position.y;
  let maxSpeed = length(st.velocity);
  let turns = 0;
  let lastHeading = Math.atan2(st.velocity.z, st.velocity.x);
  let lastLowest = lowestPointY(st, faces, inertia.cg);
  const steps = Math.floor(maxTime * hz);

  for (let i = 0; i < steps; i++) {
    const start = st;
    const d0 = derivative(start, faces, aero, inertia, env);
    const mid: Flight3DState = {
      t: start.t + dt / 2,
      position: add(start.position, scale(start.velocity, dt / 2)),
      velocity: add(start.velocity, scale(d0.dV, dt / 2)),
      q: integrateQuat(start.q, start.omega, dt / 2),
      omega: add(start.omega, scale(d0.dOmega, dt / 2)),
    };
    const d1 = derivative(mid, faces, aero, inertia, env);
    const next: Flight3DState = {
      t: start.t + dt,
      position: add(start.position, scale(mid.velocity, dt)),
      velocity: add(start.velocity, scale(d1.dV, dt)),
      q: integrateQuat(start.q, mid.omega, dt),
      omega: add(start.omega, scale(d1.dOmega, dt)),
    };
    // 数值有限性检查(不静默裁剪速度/姿态)
    if (![next.position, next.velocity, next.omega].every(v => [v.x, v.y, v.z].every(Number.isFinite)) || !next.q.every(Number.isFinite)) {
      contact = {kind: 'numeric', point: {...start.position}, t: start.t};
      break;
    }
    // 几何最低点接触(5.14):起止两端都用实际折叠顶点,插值按最低点过零比例
    const lowest = lowestPointY(next, faces, inertia.cg);
    const outOfBounds = Math.abs(next.position.x) > env.bounds.x || Math.abs(next.position.z) > env.bounds.z;
    if (lowest <= 0 || next.position.y > env.ceiling || outOfBounds) {
      const frac = lowest < lastLowest ? Math.max(0, Math.min(1, lastLowest / Math.max(1e-9, lastLowest - lowest))) : 1;
      const point = add(start.position, scale(sub(next.position, start.position), frac));
      contact = {
        kind: lowest <= 0 ? 'ground' : next.position.y > env.ceiling ? 'ceiling' : 'wall',
        point,
        t: start.t + dt * frac,
      };
      next.position = point;
      next.t = start.t + dt * frac;
      samples.push(sample(next, d1.a));
      break;
    }
    pathLength += length(sub(next.position, start.position));
    maxHeight = Math.max(maxHeight, next.position.y);
    maxSpeed = Math.max(maxSpeed, length(next.velocity));
    const heading = Math.atan2(next.velocity.z, next.velocity.x);
    let delta = heading - lastHeading;
    while (delta > Math.PI) delta -= 2 * Math.PI;
    while (delta < -Math.PI) delta += 2 * Math.PI;
    turns += delta;
    lastHeading = heading;
    st = next;
    lastLowest = lowest;
    if (i % sampleEvery === 0) samples.push(sample(st, d1.a));
  }
  if (!contact) {
    contact = {kind: 'timeout', point: {...st.position}, t: st.t};
    samples.push(sample(st, forcesAt(st, faces, aero, inertia, env)));
  }
  const end = samples[samples.length - 1];
  const startPt = samples[0].position;
  const endPt = end.position;
  return {
    samples,
    contact,
    horizontalDistance: Math.hypot(endPt.x - startPt.x, endPt.z - startPt.z),
    pathLength,
    lateralDrift: endPt.z - startPt.z,
    duration: end.t,
    maxHeight,
    maxSpeed,
    turns: Math.abs(turns) / (2 * Math.PI),
    modelVersion: FLIGHT_3D_MODEL_VERSION,
  };
}

/** 正确四元数姿态插值的三维回放采样(5.15)。 */
export function playback3D(flight: Flight3D, t: number): Sample3D {
  const s = flight.samples;
  if (t <= 0) return s[0];
  if (t >= flight.duration) return s[s.length - 1];
  let i = 0;
  while (i + 1 < s.length && s[i + 1].t < t) i++;
  const a = s[i], b = s[Math.min(s.length - 1, i + 1)];
  const f = (t - a.t) / Math.max(1e-9, b.t - a.t);
  const lerp = (x: number, y: number) => x + (y - x) * f;
  const lerpV = (x: Vec3, y: Vec3): Vec3 => vec(lerp(x.x, y.x), lerp(x.y, y.y), lerp(x.z, y.z));
  return {
    t,
    position: lerpV(a.position, b.position),
    velocity: lerpV(a.velocity, b.velocity),
    q: slerp(a.q, b.q, f),
    omega: lerpV(a.omega, b.omega),
    airSpeed: lerp(a.airSpeed, b.airSpeed),
    alphaDeg: lerp(a.alphaDeg, b.alphaDeg),
    betaDeg: lerp(a.betaDeg, b.betaDeg),
    force: lerpV(a.force, b.force),
    moment: lerpV(a.moment, b.moment),
  };
}
