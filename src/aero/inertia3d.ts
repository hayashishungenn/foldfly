/**
 * 完整三维惯性张量(Phase 05 / 5.4)。
 * 从折叠几何的真实三维面片积分,面密度 σ=gsm/1000 kg/m²,重叠纸层各自贡献质量。
 * 三角面片绕自身顶点原点的一阶/二阶解析积分,再用平行轴定理移到总质心。
 * 禁止按机型 ID 指定固定惯量。
 */
import type {Point3} from '../fold/geometry3d';
import {add, cross, dot, scale, sub, vec, type Vec3} from './vec3';

export type InertiaTensor = {
  /** 3×3 行主序,单位 kg·m²,关于重心 */
  tensor: readonly [number, number, number, number, number, number, number, number, number];
  mass: number;
  cg: Vec3;
  /** 主惯量(近似:张量对角元素) */
  Ixx: number;
  Iyy: number;
  Izz: number;
};

/** 三角面片关于原点的面积与一阶矩、二阶积分。 */
function triangleIntegrals(a: Point3, b: Point3, c: Point3): {area: number; first: Vec3; secondJ: number[]} {
  const u = sub(b, a), v = sub(c, a);
  const n = cross(u, v);
  const area = length(n) / 2;
  if (area < 1e-15) return {area: 0, first: vec(), secondJ: [0, 0, 0, 0, 0, 0]};
  // 质心 = (a+b+c)/3;一阶矩 = area · centroid
  const centroid = scale(add(add(a, b), c), 1 / 3);
  // 标准三角形二阶矩:∫ over triangle of x_i x_j dA = A/12 · (Σ vertices_i·vertices_j + Σv_i · Σv_j)
  const sum = add(add(a, b), c);
  const p = [a, b, c];
  const coords = (v: Vec3 | Point3, k: number) => k === 0 ? v.x : k === 1 ? v.y : v.z;
  const keys = [0, 1, 2];
  const secondJ = [0, 0, 0, 0, 0, 0]; // [xx, xy, xz, yy, yz, zz] of ∫r rᵀ dA
  for (const i of keys) {
    for (const j of keys) {
      if (j < i) continue;
      const val = (area / 12) * (p[0] && coords(p[0], i) * coords(p[0], j)) +
        (area / 12) * (coords(p[1], i) * coords(p[1], j) + coords(p[2], i) * coords(p[2], j) + coords(sum, i) * coords(sum, j));
      const idx = i === j ? [0, 3, 5][i] : (i === 0 ? [1, 2][j - i - 1] : 4);
      secondJ[idx] = val;
    }
  }
  return {area, first: scale(centroid, area), secondJ};
}

const length = (v: Vec3) => Math.hypot(v.x, v.y, v.z);

/** 从 3D 面片列表计算关于总重心的完整惯量张量。 */
export function inertiaFromFaces(faces: readonly (readonly Point3[])[], gsm: number): InertiaTensor {
  if (!Number.isFinite(gsm) || gsm <= 0) throw new Error('克重必须为正的有限数');
  const sigma = gsm / 1000;
  let mass = 0;
  let moment = vec();
  const rawJ = [0, 0, 0, 0, 0, 0, 0, 0, 0]; // 行主序 ∫r rᵀ dV
  for (const face of faces) {
    if (face.length < 3) continue;
    for (let i = 1; i + 1 < face.length; i++) {
      const t = triangleIntegrals(face[0], face[i], face[i + 1]);
      mass += t.area * sigma;
      moment = add(moment, scale(t.first, sigma));
      const [xx, xy, xz, yy, yz, zz] = t.secondJ;
      rawJ[0] += xx * sigma; rawJ[1] += xy * sigma; rawJ[2] += xz * sigma;
      rawJ[3] += xy * sigma; rawJ[4] += yy * sigma; rawJ[5] += yz * sigma;
      rawJ[6] += xz * sigma; rawJ[7] += yz * sigma; rawJ[8] += zz * sigma;
    }
  }
  if (!(mass > 0)) throw new Error('折叠几何无有效质量');
  const cg = scale(moment, 1 / mass);
  // 平行轴:J_CG = J_O − m·(r_CG r_CGᵀ)
  const c = [cg.x, cg.y, cg.z];
  for (let i = 0; i < 3; i++) for (let j = 0; j < 3; j++) rawJ[i * 3 + j] -= mass * c[i] * c[j];
  // I = trace(J)·I₃ − J
  const tr = rawJ[0] + rawJ[4] + rawJ[8];
  const I = [
    tr - rawJ[0], -rawJ[1], -rawJ[2],
    -rawJ[3], tr - rawJ[4], -rawJ[5],
    -rawJ[6], -rawJ[7], tr - rawJ[8],
  ] as const;
  return {tensor: I, mass, cg, Ixx: I[0], Iyy: I[4], Izz: I[8]};
}

/** 惯性张量 × 角速度 → 角动量 (kg·m²/s) */
export function inertiaMultiply(I: InertiaTensor, omega: Vec3): Vec3 {
  const t = I.tensor;
  return vec(
    t[0] * omega.x + t[1] * omega.y + t[2] * omega.z,
    t[3] * omega.x + t[4] * omega.y + t[5] * omega.z,
    t[6] * omega.x + t[7] * omega.y + t[8] * omega.z,
  );
}

/** 欧拉动量方程:ω̇ = I⁻¹ (M − ω × (Iω))。用张量标量三元组求解。 */
export function angularAcceleration(I: InertiaTensor, omega: Vec3, moment: Vec3): Vec3 {
  const L = inertiaMultiply(I, omega);
  const rhs = sub(moment, cross(omega, L));
  const t = I.tensor;
  // 3×3 线性求解(Gauss 消元,张量正定时稳定)
  const a = [t[0], t[1], t[2], rhs.x];
  const b = [t[3], t[4], t[5], rhs.y];
  const c = [t[6], t[7], t[8], rhs.z];
  const pivot = (rows: number[][], col: number) => {
    let best = col;
    for (let r = col + 1; r < 3; r++) if (Math.abs(rows[r][col]) > Math.abs(rows[best][col])) best = r;
    [rows[col], rows[best]] = [rows[best], rows[col]];
  };
  const rows = [a, b, c];
  for (let col = 0; col < 3; col++) {
    pivot(rows, col);
    const d = rows[col][col];
    if (Math.abs(d) < 1e-15) throw new Error('惯性张量不可逆');
    for (let k = col; k < 4; k++) rows[col][k] /= d;
    for (let r = 0; r < 3; r++) {
      if (r === col) continue;
      const f = rows[r][col];
      for (let k = col; k < 4; k++) rows[r][k] -= f * rows[col][k];
    }
  }
  return vec(rows[0][3], rows[1][3], rows[2][3]);
}
