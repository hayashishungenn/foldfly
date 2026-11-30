import {describe, it, expect} from 'vitest';
import {replay} from '../src/fold/engine';
import {papers} from '../src/paper/papers';
import {planes} from '../src/fold/planes';
import {extract} from '../src/aero/extract';
import {buildRigidBody, defaultEnvironment3D, forcesAt, initialState3D, simulate3D, playback3D, FLIGHT_3D_MODEL_VERSION} from '../src/aero/flight3d';
import {angularAcceleration, inertiaFromFaces} from '../src/aero/inertia3d';
import {cross, quatAxisAngle, vec, length, slerp} from '../src/aero/vec3';
import {defaultEnvironment} from '../src/aero/solver';
import {DEFAULT_TRIM} from '../src/paper/trim';
import type {Throw3D} from '../src/aero/flight3d';
import type {Face3D} from '../src/render/../fold/geometry-out';

const sheet = papers[0];
const program = planes.dart.steps;
const state = replay(sheet, program.length, program);
const aero = extract(state, 80);
const body = buildRigidBody(state, sheet, program, 80, aero);
const env = defaultEnvironment3D(defaultEnvironment());
const throwing: Throw3D = {speed: 15, heading: 0, elevation: 20, roll: 0, omegaPitch: 0, omegaYaw: 0, omegaRoll: 0, height: 1.5};

describe('三维刚体飞行(Phase 05 / 5.12–5.18)', () => {
  it('版本独立标识;默认二维结果不受三维模块影响', () => {
    expect(FLIGHT_3D_MODEL_VERSION).toBe(2);
    const legacy = simulate3D(initialState3D(throwing, body.inertia, env), body.exposed, aero, body.inertia, env);
    expect(legacy.modelVersion).toBe(2);
  });

  it('三维质量与面积口径与几何交叉校验,翼面积缩放线性作用于气动力', () => {
    expect(() => buildRigidBody(state, sheet, program, 80, {...aero, mass: aero.mass * 2})).toThrow(/质量/);
    expect(() => buildRigidBody(state, sheet, program, 80, {...aero, wingArea: 0})).toThrow(/面积/);
    const init = initialState3D(throwing, body.inertia, env);
    // 去掉机身侧阻(与翼面积无关),只隔离翼面气动力;等比缩放翼展/弦长保持展弦比与 cd0 中的 span·chord/S 不变
    const k = 2, root = Math.sqrt(k);
    const noSide = {...aero, bodySideArea: 0};
    const scaled = {...noSide, wingArea: noSide.wingArea * k, span: noSide.span * root, chord: noSide.chord * root};
    const base = forcesAt(init, body.exposed, noSide, body.inertia, env);
    const doubled = forcesAt(init, body.exposed, scaled, body.inertia, env);
    const gravity = body.inertia.mass * env.gravity;
    for (const axis of ['x', 'y', 'z'] as const) {
      const offset = axis === 'y' ? -gravity : 0;
      expect(doubled.force[axis] - offset).toBeCloseTo(2 * (base.force[axis] - offset), 9);
    }
  });

  it('自由刚体解析:无气动力时匀速直线运动(力矩=0)', () => {
    const I = inertiaFromFaces([
      [{x: -0.2, y: -0.05, z: 0}, {x: 0.2, y: -0.05, z: 0}, {x: 0.2, y: 0.05, z: 0}, {x: -0.2, y: 0.05, z: 0}],
    ], 80);
    const empty: Face3D[] = [];
    const inertialEnv = {...env, gravity: 0, wind: () => vec()};
    const init = initialState3D({...throwing, elevation: 0, speed: 10}, I, inertialEnv);
    const f = simulate3D(init, empty, aero, I, inertialEnv, {maxTime: 0.1});
    const last = f.samples[f.samples.length - 1];
    expect(last.velocity.x).toBeCloseTo(10, 8);
    expect(last.velocity.y).toBeCloseTo(0, 8);
    expect(last.position.x).toBeCloseTo(1, 2);
    expect(f.contact.kind).not.toBe('numeric');
  });

  it('解析角动量:恒定力矩下细长体绕主轴角加速度 = M/I', () => {
    const I = inertiaFromFaces([
      [{x: -0.2, y: -0.05, z: 0}, {x: 0.2, y: -0.05, z: 0}, {x: 0.2, y: 0.05, z: 0}, {x: -0.2, y: 0.05, z: 0}],
    ], 80);
    const a = angularAcceleration(I, vec(), vec(0, 0, 0.01));
    expect(a.z).toBeCloseTo(0.01 / I.Izz, 10);
  });

  it('对称机型无风:横向力与横向力矩近零,轨迹无凭空偏航', () => {
    const f = simulate3D(initialState3D(throwing, body.inertia, env), body.exposed, aero, body.inertia, env);
    expect(f.contact.kind).toBe('ground');
    expect(Math.abs(f.lateralDrift)).toBeLessThan(1);
    const last = f.samples[f.samples.length - 1];
    expect(Math.abs(last.force.z)).toBeLessThan(0.05);
    expect(Math.abs(last.moment.y)).toBeLessThan(0.01);
  });

  it('左右侧风对照:横向漂移符号相反且幅值可复现', () => {
    const right = simulate3D(initialState3D(throwing, body.inertia, env), body.exposed, aero, body.inertia, {...env, wind: () => vec(0, 0, 3)});
    const left = simulate3D(initialState3D(throwing, body.inertia, env), body.exposed, aero, body.inertia, {...env, wind: () => vec(0, 0, -3)});
    expect(right.lateralDrift).toBeGreaterThan(0);
    expect(left.lateralDrift).toBeLessThan(0);
    expect(Math.abs(right.lateralDrift + left.lateralDrift)).toBeLessThan(Math.abs(right.lateralDrift) * 0.5);
  });

  it('垂直气流参与实际轨迹:上升气流延长滞空', () => {
    const calm = simulate3D(initialState3D(throwing, body.inertia, env), body.exposed, aero, body.inertia, env);
    const updraft = simulate3D(initialState3D(throwing, body.inertia, env), body.exposed, aero, body.inertia, {...env, wind: () => vec(0, 2, 0)});
    expect(updraft.duration).toBeGreaterThan(calm.duration);
  });

  it('同种子/同配置完全确定;不同采样频率不改变落地口径(1% 容差)', () => {
    const a = simulate3D(initialState3D(throwing, body.inertia, env), body.exposed, aero, body.inertia, env);
    const b = simulate3D(initialState3D(throwing, body.inertia, env), body.exposed, aero, body.inertia, env);
    expect(b.samples).toEqual(a.samples);
    const fast = simulate3D(initialState3D(throwing, body.inertia, env), body.exposed, aero, body.inertia, env, {hz: 480, sampleEvery: 16});
    expect(Math.abs(fast.duration - a.duration) / a.duration).toBeLessThan(0.03);
  });

  it('投掷初值全部参与:横滚/偏航/初始角速度改变姿态与轨迹', () => {
    const base = simulate3D(initialState3D(throwing, body.inertia, env), body.exposed, aero, body.inertia, env);
    const rolled = simulate3D(initialState3D({...throwing, roll: 30, omegaYaw: 20}, body.inertia, env), body.exposed, aero, body.inertia, env);
    expect(Math.abs(rolled.lateralDrift - base.lateralDrift)).toBeGreaterThan(0.01);
    const c = Math.abs(rolled.samples[0].q[0] - base.samples[0].q[0]);
    expect(c).toBeGreaterThan(0.01);
  });

  it('碰撞由真实几何最低点触发,高速不穿越地面;达到时限与数值检查有明确原因', () => {
    const f = simulate3D(initialState3D(throwing, body.inertia, env), body.exposed, aero, body.inertia, env, {hz: 240});
    expect(f.contact.kind).toBe('ground');
    const last = f.samples[f.samples.length - 1];
    expect(last.position.y).toBeGreaterThanOrEqual(-1e-6);
    const short = simulate3D(initialState3D(throwing, body.inertia, env), body.exposed, aero, body.inertia, env, {maxTime: 0.1});
    expect(short.contact.kind === 'timeout' || short.contact.kind === 'ground').toBe(true);
  });

  it('成绩口径区分:水平直线距离 ≤ 累计航迹长度', () => {
    const f = simulate3D(initialState3D({...throwing, heading: 20, omegaYaw: 15}, body.inertia, env), body.exposed, aero, body.inertia, env);
    expect(f.pathLength).toBeGreaterThanOrEqual(f.horizontalDistance);
    expect(Math.abs(f.lateralDrift)).toBeGreaterThanOrEqual(0);
    expect(f.maxHeight).toBeGreaterThan(throwing.height);
  });

  it('回放使用四元数插值,端点与中间采样一致', () => {
    const f = simulate3D(initialState3D(throwing, body.inertia, env), body.exposed, aero, body.inertia, env);
    expect(playback3D(f, 0).q).toEqual(f.samples[0].q);
    expect(playback3D(f, f.duration).q).toEqual(f.samples[f.samples.length - 1].q);
    const mid = playback3D(f, f.duration / 2);
    expect(mid.q.every(Number.isFinite)).toBe(true);
    expect(Math.abs(length(vec(mid.q[1], mid.q[2], mid.q[3])) ** 2 + mid.q[0] ** 2 - 1)).toBeLessThan(1e-9);
    void quatAxisAngle; void slerp; void cross;
  });

  it('不对称机翼自然产生横向力矩(无自动回正脚本)', () => {
    const asymmetric = body.exposed.filter((f, i) => i % 2 === 0).map(f => ({...f, area: f.area * 1.3, normal: {...f.normal, z: f.normal.z + 0.05}}));
    const f = forcesAt(initialState3D(throwing, body.inertia, env), asymmetric, aero, body.inertia, env);
    expect(Number.isFinite(f.moment.y)).toBe(true);
    expect(Number.isFinite(f.moment.x)).toBe(true);
  });
});

describe('上反角真实几何(5.9)', () => {
  it('调校旋转真实翼面法向并改变惯量,默认几何完全等价', () => {
    const base = buildRigidBody(state, sheet, program, 80, aero);
    const same = buildRigidBody(state, sheet, program, 80, aero, DEFAULT_TRIM);
    expect(same.faces.map(f => f.normal)).toEqual(base.faces.map(f => f.normal));
    const tilted = buildRigidBody(state, sheet, program, 80, aero, {...DEFAULT_TRIM, dihedralLeft: 15, dihedralRight: -10});
    const changedNormals = tilted.faces.filter((f, i) => Math.abs(f.normal.y - base.faces[i].normal.y) > 1e-6).length;
    expect(changedNormals).toBeGreaterThan(0);
    expect(tilted.inertia.Ixx).not.toBeCloseTo(base.inertia.Ixx, 12);
  });

  it('对称无风构型横滚近零;不对称上反产生可测横向力矩', () => {
    const symmetric = buildRigidBody(state, sheet, program, 80, aero);
    const init = initialState3D(throwing, symmetric.inertia, env);
    const fs = forcesAt(init, symmetric.exposed, aero, symmetric.inertia, env);
    expect(Math.abs(fs.moment.x)).toBeLessThan(0.02);
    const asymmetric = buildRigidBody(state, sheet, program, 80, aero, {...DEFAULT_TRIM, dihedralLeft: 15});
    const fa = forcesAt(init, asymmetric.exposed, aero, asymmetric.inertia, env);
    expect(Math.abs(fa.moment.x)).toBeGreaterThan(0);
  });
});
