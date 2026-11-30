/**
 * 经验构型修正的单一来源(P0-3 / R-10)。
 *
 * 纯逻辑模块：不 import DOM/Canvas/localStorage/three，也不从 solver 反向导入。
 * 这里只搬运 cambered ≠ 0 且 v ≥ 1e-4 时两处历史兼容公式的公共部分；
 * v / gamma / alpha / q / 基础系数仍由调用点按原顺序算好后传入，避免
 * Math.hypot 参数个数或速度分量定义差异改变浮点结果。
 * 等价重构：字面量、括号与乘除顺序必须与 v6 基线一致，不升 FLIGHT_MODEL_VERSION。
 */
export type EmpiricalGates = {
  cambered: number;
  enduranceMode: number;
  penetratorMode: number;
  distanceGliderMode: number;
  shapeKeep: number;
  clSlope: number;
  ar: number;
  slenderness: number;
  bodyRatio: number;
};

export type EmpiricalInput = {
  mass: number;
  gates: EmpiricalGates;
  forceScale: {lift: number; drag: number};
  alpha: number;
  gamma: number;
  v: number;
  alt: number;
  q: number;
  rate: number;
  vx: number;
  vy: number;
  baseCl: number;
  baseCd: number;
};

export type EmpiricalCorrections = {
  cl: number;
  cd: number;
  clCamber: number;
  trim: number;
  cd0Clean: number;
  cdInduced: number;
  cdSeparated: number;
  eOswald: number;
  cdBlend: number;
  effectiveRate: number;
};

function smoothstep(edge0: number, edge1: number, x: number): number {
  const t = Math.max(0, Math.min(1, (x - edge0) / (edge1 - edge0)));
  return t * t * (3 - 2 * t);
}

/** 与 solver.ts 的 smoothstep 逐字同源；仅在经验分支内部使用。 */
export function empiricalCorrections(input: EmpiricalInput): EmpiricalCorrections {
  const {mass, gates, forceScale, alpha, gamma, v, alt, q, rate, vx, vy, baseCl, baseCd} = input;
  const {
    cambered, enduranceMode, penetratorMode, distanceGliderMode,
    shapeKeep, clSlope, ar, slenderness, bodyRatio,
  } = gates;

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
      finenessPenalty *
      (1 + 0.2 * (1 - shapeKeep)) +
    highSpeedEnduranceBrake +
    overSteepPenetrator;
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
  const cdSeparated = 0; // 已并入 cdClean 的分离/零升部分,不重复累加

  return {cl, cd, clCamber, trim, cd0Clean, cdInduced, cdSeparated, eOswald, cdBlend, effectiveRate};
}
