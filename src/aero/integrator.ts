import type {Aero} from './extract';
import {coefficients, pitchAcceleration} from './model';
import {empiricalCorrections} from './empirical';
import {defaultEnvironment, prepareSolver, solveAero, type Environment, type SolverContext, type AeroSolution} from './solver';
import type {MaterialProfile} from '../paper/material';
import {GRAVITY, LAUNCH_HEIGHT_M, GAMEPLAY_STEPS_PER_SECOND, HEIGHT_MOMENT_STEPS_PER_SECOND, MIN_STEPS_PER_SECOND, MAX_STEPS_PER_SECOND, TELEMETRY_SAMPLES_PER_SECOND, MAX_FLIGHT_SECONDS} from './constants';

/** Increment when gameplay physics changes enough to alter shared trajectories.
 * v6: default 2D gameplay no longer applies the v4/v5 crease-quality lift/drag
 * multiplier (legacyQualityChannel keeps it for historical comparison only). */
export const FLIGHT_MODEL_VERSION = 6;
export type Throw = {angle: number; speed: number; wind: number; crosswind?: number};
export type Sample = {
  t: number; x: number; y: number; pitch: number;
  z?: number; psi?: number; phi?: number;
  /** 统一遥测(2.10):实际参与积分的状态与气动力,避免低频位置差分反推 */
  vx?: number; vy?: number; vz?: number;
  /** 与 cl/cd/q 同一次 solveAero 的相对风与力方向,供遥测同源插值 */
  rvx?: number; rvy?: number; rvz?: number;
  liftDirX?: number; liftDirY?: number;
  dragDirX?: number; dragDirY?: number;
  alpha?: number; beta?: number; airSpeed?: number;
  q?: number; cl?: number; cd?: number;
  ax?: number; ay?: number; az?: number;
};
/** Alternate rates are for numerical verification; gameplay uses GAMEPLAY_STEPS_PER_SECOND Hz. */
export type SimulationOptions = {
  pitchModel?: 'empirical' | 'geometry';
  dragModel?: 'empirical' | 'skin-friction';
  stepsPerSecond?: number;
  experimentalHeightMoment?: boolean;
  /** 折痕质量 ∈ [0,1](v4)。默认 1 = 完美折痕。 */
  foldQuality?: number;
  /** 纸张材质(v4)。缺省按普通复印纸处理,即理想定形保持。 */
  material?: MaterialProfile;
  /** 侧风阵风相位种子(v5)。缺省 0,同一输入完全可复现。 */
  windSeed?: number;
  /** 2.12:结构化环境覆盖(垂直风/密度/黏度的实验输入),参与实际求解。 */
  environment?: Partial<Environment>;
  /** 仅历史对照:恢复 v4/v5 折痕质量力乘数通道(默认关闭,Phase 04 / 4.7)。 */
  legacyQualityChannel?: boolean;
};
export type Flight = {
  samples: Sample[];
  distance: number;
  duration: number;
  height: number;
  landed: boolean;
  /** v5:落点横向偏移(右侧为正);无侧风时为 0。 */
  drift?: number;
};

/** 采样点写入实际积分状态与统一求解器输出(2.10)。 */
function makeSample(
  t: number, x: number, y: number, pitch: number, z: number, psi: number, phi: number,
  velocity: {x: number; y: number; z: number},
  ctx: SolverContext, env: Environment, time: number,
): Sample {
  const sol = solveAero(ctx, {
    position: {x, y, z}, velocity,
    attitude: {pitch, yaw: psi, roll: phi},
    angularVelocity: {pitch: 0, yaw: 0, roll: 0},
    time,
  }, env);
  const f = sol.totalAerodynamicForce;
  return {
    t, x, y, pitch, z, psi, phi,
    vx: velocity.x, vy: velocity.y, vz: velocity.z,
    rvx: sol.relativeVelocity.x, rvy: sol.relativeVelocity.y, rvz: sol.relativeVelocity.z,
    liftDirX: sol.liftDirection.x, liftDirY: sol.liftDirection.y,
    dragDirX: sol.dragDirection.x, dragDirY: sol.dragDirection.y,
    alpha: sol.alpha, beta: sol.beta, airSpeed: sol.relativeSpeed,
    q: sol.dynamicPressure, cl: sol.cl, cd: sol.cd,
    ax: f.x / ctx.aero.mass, ay: f.y / ctx.aero.mass - GRAVITY, az: f.z / ctx.aero.mass,
  };
}

/** 环境装配的唯一入口:simulate 与极曲线/扫描缓存键共用同一覆盖优先级。 */
export function flightEnvironment(input: Throw, options: SimulationOptions = {}): Environment {
  return {
    ...defaultEnvironment(),
    wind: input.wind,
    crosswind: input.crosswind ?? 0,
    seed: options.windSeed ?? 0,
    ...options.environment,
  };
}

/**
 * Wind is horizontal ground-relative velocity: `wind` along +x (downrange),
 * `crosswind` along +z (to the right of the throw direction). Positions are
 * measured from release.
 *
 * v5 侧向扩展(披露见 docs/AERO-AUDIT.md):
 * - 状态在纵向之外增加侧向位置 z、偏航 ψ、偏航率 r、横滚 φ、滚转率 p;
 * - 风标稳定 Cnβ 由重心之后的龙骨面积 × 舵臂(extract 的 keelAftArea/Lever)
 *   以平板尾鳍斜率 π 推出;偏航阻尼 = 尾鳍附加侧滑项 + 翼面展向侧力阻尼
 *   (俯仰阻尼 wingPitchSecondMoment 的侧向类比);
 * - 上反/钟摆恢复 Clβ 由龙骨面积 × 重心低于翼面的深度推出;横滚阻尼 Clp 为
 *   平板机翼工程估计;滚转惯性 Ixx ≈ m(b/4)²、偏航惯性 Izz ≈ Iyy + m(b/4)²
 *   为几何代理;
 * - 侧力/风标力矩按 sin(β) 全圆周形式:小 β 与线性一致,倒飞(β→π)处连续
 *   归零,避免顺风大于空速时的非物理甩转;
 * - **纵向快速路径**:侧向状态恒为零(无侧风)时走与 v4 逐位一致的标量路径,
 *   校准锚点零漂移;任一侧向量被激发后才进入 3D 机体坐标向量化路径。
 */
export function simulate(a: Aero, input: Throw, options: SimulationOptions = {}): Flight {
  if (!Number.isFinite(input.angle) || !Number.isFinite(input.speed) || !Number.isFinite(input.wind) || input.speed <= 0) {
    throw new Error('无效的投掷参数');
  }
  const crosswind = input.crosswind ?? 0;
  if (!Number.isFinite(crosswind) || Math.abs(crosswind) > 4) throw new Error('侧风必须在 ±4 m/s 内');
  const windSeed = options.windSeed ?? 0;
  if (!Number.isFinite(windSeed)) throw new Error('风场种子必须为有限数');
  // The optional height-moment approximation needs finer steps near its
  // high-angle transition; the validated gameplay model remains at GAMEPLAY_STEPS_PER_SECOND Hz.
  const hz = options.stepsPerSecond ?? (options.experimentalHeightMoment ? HEIGHT_MOMENT_STEPS_PER_SECOND : GAMEPLAY_STEPS_PER_SECOND);
  if (!Number.isInteger(hz) || hz < MIN_STEPS_PER_SECOND || hz > MAX_STEPS_PER_SECOND || hz % TELEMETRY_SAMPLES_PER_SECOND !== 0) {
    throw new Error('积分频率必须是 MIN_STEPS_PER_SECOND–MAX_STEPS_PER_SECOND 内的 TELEMETRY_SAMPLES_PER_SECOND 的倍数');
  }
  const solverCtx: SolverContext = prepareSolver(a, {
    dragModel: options.dragModel,
    experimentalHeightMoment: options.experimentalHeightMoment,
    foldQuality: options.foldQuality,
    legacyQualityChannel: options.legacyQualityChannel,
    ...(options.material ? {material: options.material} : {}),
  });
  const env: Environment = flightEnvironment(input, options);
  const dt = 1 / hz;
  const launchHeight = LAUNCH_HEIGHT_M;
  const rad = (input.angle * Math.PI) / 180;
  let x = 0;
  let y = launchHeight;
  let z = 0;
  let vx = input.speed * Math.cos(rad);
  let vy = input.speed * Math.sin(rad);
  let vz = 0;
  let pitch = rad;
  let omega = 0;
  let psi = 0;
  let yawRate = 0;
  let phi = 0;
  let rollRate = 0;
  let t = 0;
  let height = y;
  let landed = false;

  // Dimensionless geometry ratios (all translation-invariant)
  const ar = a.aspectRatio;
  const slenderness = a.chord / Math.max(1e-6, a.span);
  const bodyRatio = (a.bodySideArea ?? 0) / Math.max(1e-6, a.wingArea);

  // G5a:门控单一来源。运算顺序保持 solver.prepareSolver 的原公式,
  // 纵向快速路径与 solveAero 遥测不再各算一套(同输入逐位一致)。
  const gates = solverCtx.gates;
  const {cambered, enduranceMode, penetratorMode, distanceGliderMode, shapeKeep, clSlope} = gates;
  const forceScale = {lift: gates.forceLift, drag: gates.forceDrag};
  const samples: Sample[] = [makeSample(t, x, y, pitch, z, psi, phi, {x: vx, y: vy, z: vz}, solverCtx, env, t)];
  for (let i = 0; i < hz * MAX_FLIGHT_SECONDS; i++) {
    const oldX = x;
    const oldY = y;
    const oldZ = z;
    const oldT = t;
    const oldPitch = pitch;
    const oldPsi = psi;
    const oldPhi = phi;
    if ((options.pitchModel ?? 'geometry') === 'geometry') {
      // Midpoint integration evaluates coupled forces and torques at the same
      // intermediate state, avoiding a first-order phase error in rotation.
      // 统一气动力入口(Phase 02 / 2.5):积分器不再内嵌升阻力公式
      const derivative = (dvx: number, dvy: number, dvz: number, theta: number, rate: number, dPsi: number, dYawRate: number, dPhi: number, dRollRate: number, alt: number, time: number) => {
        // 侧风阵风:确定性正弦,仅在侧风非零时启用
        const gustPhase = 2 * Math.PI * 0.4 * time + windSeed * 0.7;
        const wz = crosswind === 0 ? 0 : crosswind * (1 + 0.3 * Math.sin(gustPhase));
        const vax = dvx - input.wind;
        const vaz = dvz - wz;
        const vw = dvy - (env.verticalWind ?? 0);
        // 纵向快速路径:侧向量全部恒为零时复现 v4 标量公式(逐位一致)
        const lateralActive = dvz !== 0 || dPsi !== 0 || dPhi !== 0 || dYawRate !== 0 || dRollRate !== 0 || vaz !== 0;
        if (!lateralActive) {
          const v = Math.hypot(vax, vw);
          const gamma = Math.atan2(vw, vax);
          const alpha = Math.atan2(Math.sin(theta - gamma), Math.cos(theta - gamma));
          const base = coefficients(alpha, a, v, options.dragModel);
          const q = 0.5 * env.density * v * v * a.wingArea;
          if (cambered === 0 || v < 1e-4) {
            const cl = base.cl * forceScale.lift;
            const cd = base.cd * forceScale.drag;
            return {
              ax: v ? (((-cd * vax - cl * vw) / v) * q) / a.mass : 0,
              ay: (v ? (((-cd * vw + cl * vax) / v) * q) / a.mass : 0) - GRAVITY,
              az: 0,
              angular: pitchAcceleration(alpha, rate, v, a, options.dragModel, options.experimentalHeightMoment, forceScale),
              yawAcc: 0,
              rollAcc: 0,
            };
          }
          const corr = empiricalCorrections({
            mass: a.mass,
            gates: {cambered, enduranceMode, penetratorMode, distanceGliderMode, shapeKeep, clSlope, ar, slenderness, bodyRatio},
            forceScale,
            alpha, gamma, v, alt, q, rate,
            vx: vax, vy: vw,
            baseCl: base.cl, baseCd: base.cd,
          });
          const {cl, cd, trim, effectiveRate} = corr;
          return {
            ax: v ? (((-cd * vax - cl * vw) / v) * q) / a.mass : 0,
            ay: (v ? (((-cd * vw + cl * vax) / v) * q) / a.mass : 0) - GRAVITY,
            az: 0,
            angular: pitchAcceleration(alpha - trim, effectiveRate, v, a, options.dragModel, options.experimentalHeightMoment, forceScale),
            yawAcc: 0,
            rollAcc: 0,
          };
        }

        const solution = solveAero(solverCtx, {
          position: {x, y: alt, z},
          velocity: {x: dvx, y: dvy, z: dvz},
          attitude: {pitch: theta, yaw: dPsi, roll: dPhi},
          angularVelocity: {pitch: rate, yaw: dYawRate, roll: dRollRate},
          time,
        }, env);
        const f = solution.totalAerodynamicForce;
        return {
          ax: f.x / a.mass,
          ay: f.y / a.mass - GRAVITY,
          az: f.z / a.mass,
          angular: solution.pitchMoment / a.pitchInertia,
          yawAcc: solution.yawMoment / solverCtx.gates.yawInertia,
          rollAcc: solution.rollMoment / solverCtx.gates.rollInertia,
          solution,
        };
      };
      const start = derivative(vx, vy, vz, pitch, omega, psi, yawRate, phi, rollRate, y, t);
      const midVx = vx + (start.ax * dt) / 2;
      const midVy = vy + (start.ay * dt) / 2;
      const midVz = vz + (start.az * dt) / 2;
      const midOmega = omega + (start.angular * dt) / 2;
      const midYawRate = yawRate + (start.yawAcc * dt) / 2;
      const midRollRate = rollRate + (start.rollAcc * dt) / 2;
      const mid = derivative(
        midVx,
        midVy,
        midVz,
        pitch + (omega * dt) / 2,
        midOmega,
        psi + (yawRate * dt) / 2,
        midYawRate,
        phi + (rollRate * dt) / 2,
        midRollRate,
        y + (vy * dt) / 2,
        t + dt / 2,
      );
      x += midVx * dt;
      y += midVy * dt;
      z += midVz * dt;
      pitch += midOmega * dt;
      psi += midYawRate * dt;
      phi += midRollRate * dt;
      vx += mid.ax * dt;
      vy += mid.ay * dt;
      vz += mid.az * dt;
      omega += mid.angular * dt;
      yawRate += mid.yawAcc * dt;
      rollRate += mid.rollAcc * dt;
    } else {
      // Legacy empirical 2D trim remains available for comparison only.
      const ux = vx - input.wind;
      const uy = vy;
      const v = Math.hypot(ux, uy);
      const gamma = Math.atan2(uy, ux);
      let alpha = pitch - gamma;
      while (alpha > Math.PI) alpha -= 2 * Math.PI;
      while (alpha < -Math.PI) alpha += 2 * Math.PI;
      const {cl, cd} = coefficients(alpha, a, v, options.dragModel);
      const clE = cl * solverCtx.gates.forceLift;
      const cdE = cd * solverCtx.gates.forceDrag;
      const q = 0.5 * env.density * v * v * a.wingArea;
      const fx = v ? ((-cdE * ux - clE * uy) / v) * q : 0;
      const fy = v ? ((-cdE * uy + clE * ux) / v) * q : 0;
      vx += (fx / a.mass) * dt;
      vy += (fy / a.mass - GRAVITY) * dt;
      x += vx * dt;
      y += vy * dt;
      const cgFraction = (a.cg.y - a.noseY) / a.chord;
      const equilibrium = Math.max(-0.1, Math.min(0.25, (0.5 - cgFraction) * 0.5 + 0.09));
      const angularAcceleration = -12 * (alpha - equilibrium) - 3 * omega;
      omega += angularAcceleration * dt;
      pitch += omega * dt;
    }
    t += dt;
    // Preserve a local maximum even when it falls between 30 Hz display
    // samples, so playback can show the same peak used by the result.
    if (oldY >= height && y < oldY && oldT > samples[samples.length - 1].t) {
      samples.push(makeSample(oldT, oldX, oldY, oldPitch, oldZ, oldPsi, oldPhi, {x: vx, y: vy, z: vz}, solverCtx, env, oldT));
    }
    height = Math.max(height, y);
    if (y <= 0) {
      const fraction = oldY / (oldY - y);
      x = oldX + (x - oldX) * fraction;
      z = oldZ + (z - oldZ) * fraction;
      t = oldT + dt * fraction;
      pitch = oldPitch + (pitch - oldPitch) * fraction;
      psi = oldPsi + (psi - oldPsi) * fraction;
      phi = oldPhi + (phi - oldPhi) * fraction;
      y = 0;
      landed = true;
      samples.push(makeSample(t, x, y, pitch, z, psi, phi, {x: vx, y: vy, z: vz}, solverCtx, env, t));
      break;
    }
    if (i % (hz / TELEMETRY_SAMPLES_PER_SECOND) === 0) samples.push(makeSample(t, x, y, pitch, z, psi, phi, {x: vx, y: vy, z: vz}, solverCtx, env, t));
  }
  return {samples, distance: Math.hypot(x, z), duration: t, height, landed, drift: z};
}
