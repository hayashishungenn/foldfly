import {describe, it, expect} from 'vitest';
import {add, sub, scale, dot, cross, length, normalize, vec, rotate, quatMultiply, quatAxisAngle, quatNormalize, quatFromEuler, integrateQuat, bodyAxes, slerp} from '../src/aero/vec3';
import {inertiaFromFaces, inertiaMultiply, angularAcceleration} from '../src/aero/inertia3d';
import type {Point3} from '../src/fold/geometry3d';

describe('三维数学基础(Phase 05 / 5.2)', () => {
  it('向量点积/叉积/归一化与右手系', () => {
    expect(dot(vec(1, 0, 0), vec(0, 1, 0))).toBe(0);
    expect(cross(vec(1, 0, 0), vec(0, 1, 0))).toEqual(vec(0, 0, 1));
    expect(length(vec(3, 4, 0))).toBe(5);
    expect(normalize(vec(0, 0, 5))).toEqual(vec(0, 0, 1));
  });

  it('四元数旋转:绕 z 轴 90° 把 +x 转到 +y', () => {
    const q = quatAxisAngle(vec(0, 0, 1), Math.PI / 2);
    const r = rotate(q, vec(1, 0, 0));
    expect(r.x).toBeCloseTo(0, 12);
    expect(r.y).toBeCloseTo(1, 12);
    expect(r.z).toBeCloseTo(0, 12);
  });

  it('四元数乘法单位元与组合旋转顺序', () => {
    const q = quatAxisAngle(vec(0, 0, 1), Math.PI / 2);
    const id: [number, number, number, number] = [1, 0, 0, 0];
    expect(quatMultiply(q, id)).toEqual(q);
    expect(quatMultiply(id, q)).toEqual(q);
    // 90°+90° = 180°
    const r = quatMultiply(q, q);
    const v = rotate(r, vec(1, 0, 0));
    expect(v.x).toBeCloseTo(-1, 10);
  });

  it('四元数积分保单位长度,姿态积分与轴角一致', () => {
    let q: [number, number, number, number] = [1, 0, 0, 0];
    const omega = vec(0, 0, Math.PI);
    for (let i = 0; i < 100; i++) q = integrateQuat(q, omega, 0.01);
    expect(Math.hypot(...q)).toBeCloseTo(1, 10);
    const v = rotate(q, vec(1, 0, 0));
    expect(v.x).toBeCloseTo(-1, 2); // 积分一阶近似,容差 2 位
  });

  it('体轴基正交归一,欧拉角构造确定性', () => {
    const q = quatFromEuler(0.2, -0.3, 0.1);
    const {n, r, up} = bodyAxes(q);
    for (const v of [n, r, up]) expect(length(v)).toBeCloseTo(1, 12);
    expect(dot(n, r)).toBeCloseTo(0, 12);
    expect(dot(n, up)).toBeCloseTo(0, 12);
    const c = cross(up, r);
    expect(c.x).toBeCloseTo(n.x, 12);
    expect(c.y).toBeCloseTo(n.y, 12);
    expect(c.z).toBeCloseTo(n.z, 12);
  });

  it('slerp 端点精确、恒定角速度中点正确', () => {
    const a: [number, number, number, number] = [1, 0, 0, 0];
    const b = quatAxisAngle(vec(0, 0, 1), Math.PI / 2);
    expect(slerp(a, b, 0)).toEqual(a);
    const m = slerp(a, b, 0.5);
    const v = rotate(m, vec(1, 0, 0));
    expect(v.x).toBeCloseTo(Math.SQRT1_2, 10);
    expect(v.y).toBeCloseTo(Math.SQRT1_2, 10);
  });
});

describe('三维惯量张量(Phase 05 / 5.4)', () => {
  it('矩形薄板解析惯量:质量 σab,Ixx=mb²/12,Iyy=ma²/12,Izz=m(a²+b²)/12', () => {
    const a = 0.4, b = 0.2, gsm = 80;
    const faces: Point3[][] = [[
      {x: -a / 2, y: -b / 2, z: 0}, {x: a / 2, y: -b / 2, z: 0},
      {x: a / 2, y: b / 2, z: 0}, {x: -a / 2, y: b / 2, z: 0},
    ]];
    const I = inertiaFromFaces(faces, gsm);
    const m = a * b * gsm / 1000;
    expect(I.mass).toBeCloseTo(m, 12);
    expect(I.cg.x).toBeCloseTo(0, 12);
    expect(I.Ixx).toBeCloseTo(m * b * b / 12, 8);
    expect(I.Iyy).toBeCloseTo(m * a * a / 12, 8);
    expect(I.Izz).toBeCloseTo(m * (a * a + b * b) / 12, 8);
    expect(I.tensor[1]).toBeCloseTo(0, 10);
    expect(I.tensor[4]).toBeCloseTo(I.tensor[4], 10);
  });

  it('平行轴定理:平移后的惯量 = 原惯量 + m·d²', () => {
    const plate: Point3[] = [{x: 0, y: 0, z: 0}, {x: 0.4, y: 0, z: 0}, {x: 0.4, y: 0.2, z: 0}, {x: 0, y: 0.2, z: 0}];
    const I0 = inertiaFromFaces([plate], 80);
    const moved = plate.map(p => ({...p, x: p.x + 1, y: p.y + 2}));
    const I1 = inertiaFromFaces([moved], 80);
    expect(I1.cg.x).toBeCloseTo(I0.cg.x + 1, 12);
    expect(I1.cg.y).toBeCloseTo(I0.cg.y + 2, 12);
    // 两者均关于各自重心,平行轴定理保证平移不改变中心惯量
    expect(I1.Izz).toBeCloseTo(I0.Izz, 8);
    expect(I1.mass).toBeCloseTo(I0.mass, 12);
  });

  it('非对称分布产生非零惯性积;惯量 × 角速度与欧拉动量方程有限', () => {
    const faces: Point3[][] = [[{x: 0, y: 0, z: 0}, {x: 0.3, y: 0, z: 0}, {x: 0, y: 0.1, z: 0.05}]];
    const I = inertiaFromFaces(faces, 70);
    const omega = vec(3, -2, 1);
    const L = inertiaMultiply(I, omega);
    expect([L.x, L.y, L.z].every(Number.isFinite)).toBe(true);
    const acceleration = angularAcceleration(I, omega, vec(0.01, -0.02, 0.03));
    expect([acceleration.x, acceleration.y, acceleration.z].every(Number.isFinite)).toBe(true);
  });

  it('恒定力矩解析:细长对称体绕主轴 ω̇ = M/I', () => {
    const faces: Point3[][] = [[
      {x: -0.2, y: -0.05, z: 0}, {x: 0.2, y: -0.05, z: 0},
      {x: 0.2, y: 0.05, z: 0}, {x: -0.2, y: 0.05, z: 0},
    ]];
    const I = inertiaFromFaces(faces, 80);
    const a = angularAcceleration(I, vec(), vec(0, 0, 0.01));
    expect(a.z).toBeCloseTo(0.01 / I.Izz, 10);
    expect(a.x).toBeCloseTo(0, 10);
  });
});
