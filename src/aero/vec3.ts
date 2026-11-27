/**
 * 三维向量与四元数基础(Phase 05 / 5.2)。
 * 右手系:世界 +x 顺风下程,+y 向上,+z 投掷者右侧。
 * 四元数分量顺序 [w, x, y, z],规范四元数表示体→世界旋转,
 * 乘法 q1*q2 表示先施加 q2 再施加 q1(与 THREE.Quaternion 一致)。
 * 禁止在别处重复实现不同约定的3D数学。
 */
export type Vec3 = {x: number; y: number; z: number};
export type Quat = [number, number, number, number];

export const vec = (x = 0, y = 0, z = 0): Vec3 => ({x, y, z});
export const add = (a: Vec3, b: Vec3): Vec3 => ({x: a.x + b.x, y: a.y + b.y, z: a.z + b.z});
export const sub = (a: Vec3, b: Vec3): Vec3 => ({x: a.x - b.x, y: a.y - b.y, z: a.z - b.z});
export const scale = (a: Vec3, s: number): Vec3 => ({x: a.x * s, y: a.y * s, z: a.z * s});
export const dot = (a: Vec3, b: Vec3): number => a.x * b.x + a.y * b.y + a.z * b.z;
export const cross = (a: Vec3, b: Vec3): Vec3 => ({
  x: a.y * b.z - a.z * b.y,
  y: a.z * b.x - a.x * b.z,
  z: a.x * b.y - a.y * b.x,
});
export const length = (a: Vec3): number => Math.hypot(a.x, a.y, a.z);
export const normalize = (a: Vec3): Vec3 => {
  const l = length(a);
  return l > 1e-12 ? scale(a, 1 / l) : vec();
};
export const finiteVec = (a: Vec3): boolean => [a.x, a.y, a.z].every(Number.isFinite);

/** q * v * q⁻¹(四元数旋转向量) */
export function rotate(q: Quat, v: Vec3): Vec3 {
  const [w, x, y, z] = q;
  const uv = cross({x, y, z}, v);
  const uuv = cross({x, y, z}, uv);
  return add(add(v, scale(uv, 2 * w)), scale(uuv, 2));
}

/** 四元数乘法:q1*q2 */
export function quatMultiply(a: Quat, b: Quat): Quat {
  const [aw, ax, ay, az] = a;
  const [bw, bx, by, bz] = b;
  return [
    aw * bw - ax * bx - ay * by - az * bz,
    aw * bx + ax * bw + ay * bz - az * by,
    aw * by - ax * bz + ay * bw + az * bx,
    aw * bz + ax * by - ay * bx + az * bw,
  ];
}

export function quatNormalize(q: Quat): Quat {
  const n = Math.hypot(q[0], q[1], q[2], q[3]);
  return n > 1e-12 ? [q[0] / n, q[1] / n, q[2] / n, q[3] / n] : [1, 0, 0, 0];
}

/** 绕单位轴旋转 angle 弧度的四元数 */
export function quatAxisAngle(axis: Vec3, angle: number): Quat {
  const u = normalize(axis);
  const h = angle / 2;
  const s = Math.sin(h);
  return [Math.cos(h), u.x * s, u.y * s, u.z * s];
}

/** 由体坐标系轴角(俯仰/偏航/横滚)构造姿态;主要用于界面初值 */
export function quatFromEuler(pitch: number, yaw: number, roll: number): Quat {
  // 与 aero/solver 的偏航约定一致:ψ>0 机头向 +z(右),对应绕世界 +y 的负角旋转
  const qy = quatAxisAngle(vec(0, 1, 0), -yaw);
  const qx = quatAxisAngle(vec(1, 0, 0), pitch);
  const qz = quatAxisAngle(vec(0, 0, 1), roll);
  return quatNormalize(quatMultiply(quatMultiply(qy, qx), qz));
}

/** 姿态四元数积分:ω 为体坐标系角速度(rad/s),一阶体坐标系增量 */
export function integrateQuat(q: Quat, omega: Vec3, dt: number): Quat {
  const norm = quatNormalize(q);
  const wq: Quat = [0, omega.x, omega.y, omega.z];
  const increment = quatMultiply(norm, wq);
  const next: Quat = [
    norm[0] + (increment[0] * dt) / 2,
    norm[1] + (increment[1] * dt) / 2,
    norm[2] + (increment[2] * dt) / 2,
    norm[3] + (increment[3] * dt) / 2,
  ];
  return quatNormalize(next);
}

/** 体轴基向量(世界坐标):前 n、右 r、上 u,由 q 旋转对应单位轴得到 */
export function bodyAxes(q: Quat): {n: Vec3; r: Vec3; up: Vec3} {
  return {n: rotate(q, vec(1, 0, 0)), r: rotate(q, vec(0, 0, 1)), up: rotate(q, vec(0, 1, 0))};
}

/** 球面线性插值(轨迹回放用) */
export function slerp(a: Quat, b: Quat, t: number): Quat {
  const qa = quatNormalize(a);
  let qb = quatNormalize(b);
  let d = qa[0] * qb[0] + qa[1] * qb[1] + qa[2] * qb[2] + qa[3] * qb[3];
  if (d < 0) {
    qb = [-qb[0], -qb[1], -qb[2], -qb[3]];
    d = -d;
  }
  if (d > 0.9995) {
    return quatNormalize([
      qa[0] + (qb[0] - qa[0]) * t,
      qa[1] + (qb[1] - qa[1]) * t,
      qa[2] + (qb[2] - qa[2]) * t,
      qa[3] + (qb[3] - qa[3]) * t,
    ]);
  }
  const theta = Math.acos(Math.max(-1, Math.min(1, d)));
  const s = Math.sin(theta);
  const wa = Math.sin((1 - t) * theta) / s;
  const wb = Math.sin(t * theta) / s;
  return quatNormalize([
    qa[0] * wa + qb[0] * wb,
    qa[1] * wa + qb[1] * wb,
    qa[2] * wa + qb[2] * wb,
    qa[3] * wa + qb[3] * wb,
  ]);
}
