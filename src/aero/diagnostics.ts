import {AIR_DENSITY, GRAVITY} from './constants';
import {aeroMetrics, type Aero} from './extract';
import type {Flight, Sample, Throw} from './integrator';
import {
  computePolhamusBreakdown,
  computeReynoldsNumber,
  groundEffectDragFactor,
} from './polar';

export type ForceVectors = {
  /** Lift force magnitude (N) and unit direction (dx, dy in world coordinates: +x right, +y up). */
  lift: number;
  liftDir: {x: number; y: number};
  /** Drag force magnitude (N) and unit direction (opposite relative airflow). */
  drag: number;
  dragDir: {x: number; y: number};
  /** Weight mg (N), always pointing straight down (0, -1). */
  weight: number;
  /** Ground velocity magnitude (m/s) and unit direction. */
  speed: number;
  velocityDir: {x: number; y: number};
};

export type FlightTelemetry = {
  t: number;
  x: number;
  y: number;
  pitchDeg: number;
  gammaDeg: number;
  alphaDeg: number;
  airSpeed: number;
  groundSpeed: number;
  /** 与采样同源的升阻力系数(极曲线实时点直接消费,不再二次求解) */
  cl: number;
  cd: number;
  sinkRate: number;
  liftToDrag: number;
  loadFactor: number;
  reynoldsNumber: number;
  vortexLiftSharePct: number;
  groundEffectReductionPct: number;
  forces: ForceVectors;
};

export type FlightRegime = 'steady-glide' | 'climb-glide' | 'phugoid' | 'stall-recovery';

/** 纯逻辑文案元数据:UI 用 t(key, vars) 翻译;本模块不依赖 i18n 运行时。 */
export type TextMeta = {key: string; vars: Record<string, string | number>};

export type FlightEvent = {
  t: number;
  x: number;
  y: number;
  kind: 'apogee' | 'stall' | 'phugoid' | 'touchdown';
  label: string;
  detail: string;
  labelKey?: string;
  detailKey?: string;
  detailVars?: TextMeta['vars'];
};

export type FlightComparison = {
  distanceDelta: number;
  durationDelta: number;
  heightDelta: number;
  summary: string;
  summaryKey?: string;
  summaryVars?: TextMeta['vars'];
};

export type FlightAnalysis = {
  regime: FlightRegime;
  regimeLabel: string;
  regimeLabelKey?: string;
  maxAlphaDeg: number;
  avgGlideRatio: number;
  minSinkRate: number;
  oscillationPeaks: number;
  verdict: string;
  verdictKey?: string;
  verdictVars?: TextMeta['vars'];
  events: FlightEvent[];
  comparison: FlightComparison | null;
};

function clamp(v: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, v));
}

function velocityAtIndex(samples: readonly Sample[], idx: number, launch: Throw): {vx: number; vy: number} {
  if (samples.length < 2) {
    const rad = (launch.angle * Math.PI) / 180;
    return {vx: launch.speed * Math.cos(rad), vy: launch.speed * Math.sin(rad)};
  }
  const i0 = Math.max(0, Math.min(samples.length - 2, idx));
  const a = samples[i0];
  const b = samples[i0 + 1];
  const dt = Math.max(1e-5, b.t - a.t);
  return {vx: (b.x - a.x) / dt, vy: (b.y - a.y) / dt};
}

/**
 * Compute instantaneous aerodynamic telemetry and force vectors (Lift, Drag,
 * Weight, Velocity) at any elapsed time along a simulated flight.
 * Inspired by Sonville/suzanne-paper-plane-lab's live force vector HUD and
 * Robert F. Stengel's PaperPlane longitudinal flight mechanics equations.
 */
export function telemetryAt(
  flight: Flight,
  aero: Aero,
  launch: Throw,
  elapsed: number,
): FlightTelemetry {
  const samples = flight.samples;
  const targetT = clamp(elapsed, 0, flight.duration);
  let idx = 0;
  while (idx + 1 < samples.length && samples[idx + 1].t < targetT) {
    idx++;
  }
  const s0 = samples[idx];
  const s1 = samples[Math.min(samples.length - 1, idx + 1)];
  const span = Math.max(1e-6, s1.t - s0.t);
  const f = s1.t > s0.t ? clamp((targetT - s0.t) / span, 0, 1) : 0;

  const x = s0.x + (s1.x - s0.x) * f;
  const y = s0.y + (s1.y - s0.y) * f;
  const pitch = s0.pitch + (s1.pitch - s0.pitch) * f;
  const rad = (launch.angle * Math.PI) / 180;
  // 2.10:优先使用采样时写入的真实积分状态;旧存档/外部 Flight 回退到差分反推
  const recorded = s0.vx !== undefined && s1.vx !== undefined && s0.vy !== undefined && s1.vy !== undefined;
  const vx = recorded ? s0.vx! + (s1.vx! - s0.vx!) * f : targetT <= 1e-6 ? launch.speed * Math.cos(rad) : velocityAtIndex(samples, idx, launch).vx;
  const vy = recorded ? s0.vy! + (s1.vy! - s0.vy!) * f : targetT <= 1e-6 ? launch.speed * Math.sin(rad) : velocityAtIndex(samples, idx, launch).vy;

  // 新采样直接记录同一次 solveAero 的相对风;旧存档退化为 2D 风重建(legacy-degraded)。
  const hasRelative = recorded && s0.rvx !== undefined && s1.rvx !== undefined && s0.rvy !== undefined && s1.rvy !== undefined;
  const ux = hasRelative ? s0.rvx! + (s1.rvx! - s0.rvx!) * f : vx - launch.wind;
  const uy = hasRelative ? s0.rvy! + (s1.rvy! - s0.rvy!) * f : vy;
  const uz = hasRelative ? (s0.rvz ?? 0) + ((s1.rvz ?? 0) - (s0.rvz ?? 0)) * f : 0;
  const airSpeed = recorded && s0.airSpeed !== undefined ? s0.airSpeed + ((s1.airSpeed ?? s0.airSpeed) - s0.airSpeed) * f : Math.hypot(ux, uy, uz);
  const groundSpeed = Math.hypot(vx, vy);
  // 与 solveAero 的 gamma = atan2(y, hypot(x, z)) 同口径。
  const gamma = airSpeed > 1e-4
    ? (hasRelative ? Math.atan2(uy, Math.hypot(ux, uz)) : Math.atan2(uy, ux))
    : pitch;
  const interpolatedAlpha = recorded && s0.alpha !== undefined ? s0.alpha + ((s1.alpha ?? s0.alpha) - s0.alpha) * f : null;
  const alpha = interpolatedAlpha ?? Math.atan2(Math.sin(pitch - gamma), Math.cos(pitch - gamma));

  const lerpRecorded = (a: number | undefined, b: number | undefined): number =>
    a !== undefined ? a + ((b ?? a) - a) * f : 0;
  // cl/cd/q 一律来自采样时的求解结果;旧存档缺字段时退化为零系数(不再二次求解)。
  const cl = lerpRecorded(s0.cl, s1.cl);
  const cd = lerpRecorded(s0.cd, s1.cd);
  const q = recorded && s0.q !== undefined ? s0.q + ((s1.q ?? s0.q) - s0.q) * f : 0.5 * AIR_DENSITY * airSpeed * airSpeed * aero.wingArea;
  const liftSigned = cl * q;
  const drag = cd * q;
  const weight = aero.mass * GRAVITY;

  // Relative wind unit vector (ux/airSpeed, uy/airSpeed)
  const wx = airSpeed > 1e-4 ? ux / airSpeed : Math.cos(pitch);
  const wy = airSpeed > 1e-4 ? uy / airSpeed : Math.sin(pitch);

  // 新采样携带 solver 的三维力方向在 x–y 平面的投影;旧存档退化为 2D 正交方向。
  const hasDirs = recorded && s0.liftDirX !== undefined && s0.liftDirY !== undefined;
  const lx = hasDirs ? lerpRecorded(s0.liftDirX, s1.liftDirX) : -wy;
  const ly = hasDirs ? lerpRecorded(s0.liftDirY, s1.liftDirY) : wx;
  const ln = Math.hypot(lx, ly) || 1;
  // Drag acts opposite to relative airflow (-wx, -wy);lift 方向按 cl 符号取反。
  const liftSign = liftSigned >= 0 ? 1 : -1;
  const liftDir = {x: (lx / ln) * liftSign, y: (ly / ln) * liftSign};
  const dx = recorded && s0.dragDirX !== undefined ? lerpRecorded(s0.dragDirX, s1.dragDirX) : -wx;
  const dy = recorded && s0.dragDirY !== undefined ? lerpRecorded(s0.dragDirY, s1.dragDirY) : -wy;
  const dn = Math.hypot(dx, dy) || 1;
  const dragDir = {x: dx / dn, y: dy / dn};
  const velocityDir = groundSpeed > 1e-4 ? {x: vx / groundSpeed, y: vy / groundSpeed} : {x: Math.cos(pitch), y: Math.sin(pitch)};

  const reynoldsNumber = computeReynoldsNumber(airSpeed, aero.chord);
  const vortexLiftSharePct = computePolhamusBreakdown(alpha, aero).vortexSharePct;
  const groundEffectReductionPct = Math.max(0, (1 - groundEffectDragFactor(y, aero.span)) * 100);

  return {
    t: targetT,
    x,
    y,
    pitchDeg: (pitch * 180) / Math.PI,
    gammaDeg: (gamma * 180) / Math.PI,
    alphaDeg: (alpha * 180) / Math.PI,
    airSpeed,
    groundSpeed,
    cl,
    cd,
    sinkRate: -vy,
    liftToDrag: cd > 1e-5 ? cl / cd : 0,
    loadFactor: weight > 1e-6 ? liftSigned / weight : 0,
    reynoldsNumber,
    vortexLiftSharePct,
    groundEffectReductionPct,
    forces: {
      lift: Math.abs(liftSigned),
      liftDir,
      drag,
      dragDir,
      weight,
      speed: groundSpeed,
      velocityDir,
    },
  };
}

/**
 * Analyze a completed or preview trajectory to classify its longitudinal flight
 * regime (Stengel: Steady Glide, Climb-to-Glide, Phugoid Oscillation, Stall Recovery),
 * detect key trajectory events, and produce an actionable diagnostic verdict.
 */
export function analyzeFlight(
  flight: Flight,
  aero: Aero,
  launch: Throw,
  previous?: Flight | null,
): FlightAnalysis {
  const samples = flight.samples;
  const metrics = aeroMetrics(aero);

  let peakSample = samples[0];
  let maxAlphaDeg = 0;
  let stallSample: Sample | null = null;
  let peakCount = 0;
  let glideLdSum = 0;
  let glideSinkSum = 0;
  let glideCount = 0;

  for (let i = 0; i < samples.length; i++) {
    const s = samples[i];
    if (s.y > peakSample.y) peakSample = s;

    if (i > 0 && i + 1 < samples.length) {
      if (samples[i].y > samples[i - 1].y + 0.04 && samples[i].y >= samples[i + 1].y) {
        peakCount++;
      }
    }

    const recordedV = s.vx !== undefined && s.vy !== undefined;
    const {vx, vy} = velocityAtIndex(samples, i, launch);
    const gvx = recordedV ? s.vx! : vx;
    const gvy = recordedV ? s.vy! : vy;
    const rvx = s.rvx ?? gvx - launch.wind;
    const rvy = s.rvy ?? gvy;
    const rvz = s.rvz ?? 0;
    const airSpeed = s.airSpeed ?? Math.hypot(rvx, rvy, rvz);
    if (airSpeed < 0.2) continue;
    const gamma = Math.atan2(rvy, Math.hypot(rvx, rvz));
    const alpha = Number.isFinite(s.alpha)
      ? s.alpha!
      : Math.atan2(Math.sin(s.pitch - gamma), Math.cos(s.pitch - gamma));
    const alphaDeg = Math.abs((alpha * 180) / Math.PI);
    if (alphaDeg > maxAlphaDeg) {
      maxAlphaDeg = alphaDeg;
      if (alphaDeg > 15.5 && !stallSample) {
        stallSample = s;
      }
    }

    if (gvy < 0 && s.t > flight.duration * 0.3) {
      // 使用采样时求解的 cl/cd;不再对同一攻角发起第二套 effectiveCoefficients 求解。
      const cl = s.cl ?? 0;
      const cd = s.cd ?? 0;
      if (cd > 1e-5 && cl > 0) {
        glideLdSum += cl / cd;
        glideSinkSum += -gvy;
        glideCount++;
      }
    }
  }

  const avgGlideRatio = glideCount > 0 ? glideLdSum / glideCount : flight.distance / Math.max(0.5, 1.5);
  const minSinkRate = glideCount > 0 ? glideSinkSum / glideCount : 1.5 / Math.max(0.2, flight.duration);

  let regime: FlightRegime = 'steady-glide';
  let regimeLabel = '平稳滑翔 (Equilibrium Glide)';
  if (peakCount >= 2) {
    regime = 'phugoid';
    regimeLabel = '长周期波状振荡 (Phugoid Mode)';
  } else if (maxAlphaDeg > 18) {
    regime = 'stall-recovery';
    regimeLabel = '大攻角失速改出 (Stall Recovery)';
  } else if (peakSample.y > 2.3) {
    regime = 'climb-glide';
    regimeLabel = '高速爬升转滑翔 (Climb-to-Glide)';
  }

  const events: FlightEvent[] = [];
  if (peakSample && peakSample.y > 1.55) {
    events.push({
      t: peakSample.t,
      x: peakSample.x,
      y: peakSample.y,
      kind: 'apogee',
      label: '弹道最高点',
      detail: `${peakSample.y.toFixed(1)} m @ ${peakSample.t.toFixed(1)} s`,
      detailKey: '{height} m @ {time} s',
      detailVars: {height: peakSample.y.toFixed(1), time: peakSample.t.toFixed(1)},
    });
  }
  if (stallSample && maxAlphaDeg > 16) {
    events.push({
      t: stallSample.t,
      x: stallSample.x,
      y: stallSample.y,
      kind: 'stall',
      label: '大攻角失速区',
      detail: `最大攻角 ${maxAlphaDeg.toFixed(0)}°`,
      detailKey: '最大攻角 {angle}°',
      detailVars: {angle: maxAlphaDeg.toFixed(0)},
    });
  }
  if (peakCount >= 2) {
    events.push({
      t: peakSample.t,
      x: peakSample.x,
      y: peakSample.y,
      kind: 'phugoid',
      label: '动能-势能交换',
      detail: `${peakCount} 次波峰起伏`,
      detailKey: '{count} 次波峰起伏',
      detailVars: {count: peakCount},
    });
  }
  const last = samples[samples.length - 1];
  if (last && flight.landed) {
    events.push({
      t: last.t,
      x: last.x,
      y: 0,
      kind: 'touchdown',
      label: '着陆触地',
      detail: `${flight.distance.toFixed(1)} m · ${flight.duration.toFixed(1)} s`,
      detailKey: '{distance} m · {duration} s',
      detailVars: {distance: flight.distance.toFixed(1), duration: flight.duration.toFixed(1)},
    });
  }

  // Physics-based diagnostic verdict inspired by Sonville/suzanne-paper-plane-lab
  let verdict: string;
  let verdictKey: string | undefined;
  let verdictVars: TextMeta['vars'] | undefined;
  if (regime === 'phugoid') {
    verdict = `出现 ${peakCount} 次波状起伏（Phugoid 模态）：出手速度与配平攻角不匹配，动能与重力势能反复交替；适度降低仰角或匹配滑翔速（~${metrics.nominalGlideSpeed.toFixed(1)} m/s）可平抑振荡。`;
    verdictKey = '出现 {count} 次波状起伏（Phugoid 模态）：出手速度与配平攻角不匹配，动能与重力势能反复交替；适度降低仰角或匹配滑翔速（~{speed} m/s）可平抑振荡。';
    verdictVars = {count: peakCount, speed: metrics.nominalGlideSpeed.toFixed(1)};
  } else if (regime === 'stall-recovery') {
    verdict = `爬升段最大攻角达 ${maxAlphaDeg.toFixed(0)}°（超过 14° 分离阈值），诱导阻力陡增导致失速低头；减小投掷仰角或选用静稳定裕度更高的构型可改善穿透。`;
    verdictKey = '爬升段最大攻角达 {angle}°（超过 14° 分离阈值），诱导阻力陡增导致失速低头；减小投掷仰角或选用静稳定裕度更高的构型可改善穿透。';
    verdictVars = {angle: maxAlphaDeg.toFixed(0)};
  } else if (regime === 'climb-glide') {
    verdict = `高初速冲高至 ${peakSample.y.toFixed(1)} m 顶点后顺滑改平，将初始动能转化为势能储备，滑翔段平均升阻比 L/D ≈ ${avgGlideRatio.toFixed(1)}。`;
    verdictKey = '高初速冲高至 {height} m 顶点后顺滑改平，将初始动能转化为势能储备，滑翔段平均升阻比 L/D ≈ {ld}。';
    verdictVars = {height: peakSample.y.toFixed(1), ld: avgGlideRatio.toFixed(1)};
  } else {
    verdict = `出手姿态接近配平滑翔角，全程附着流平稳滑翔（平均升阻比 L/D ≈ ${avgGlideRatio.toFixed(1)}，沉降率 ${minSinkRate.toFixed(2)} m/s）。`;
    verdictKey = '出手姿态接近配平滑翔角，全程附着流平稳滑翔（平均升阻比 L/D ≈ {ld}，沉降率 {sink} m/s）。';
    verdictVars = {ld: avgGlideRatio.toFixed(1), sink: minSinkRate.toFixed(2)};
  }

  let comparison: FlightComparison | null = null;
  if (previous && previous !== flight) {
    const distanceDelta = flight.distance - previous.distance;
    const durationDelta = flight.duration - previous.duration;
    const heightDelta = flight.height - previous.height;
    const fmt = (n: number, u: string) => `${n >= 0 ? '+' : ''}${n.toFixed(1)} ${u}`;
    comparison = {
      distanceDelta,
      durationDelta,
      heightDelta,
      summary: `与上一投相比：距离 ${fmt(distanceDelta, 'm')} · 滞空 ${fmt(durationDelta, 's')} · 最高 ${fmt(heightDelta, 'm')}`,
      summaryKey: '与上一投相比：距离 {distanceDelta} · 滞空 {durationDelta} · 最高 {heightDelta}',
      summaryVars: {
        distanceDelta: fmt(distanceDelta, 'm'),
        durationDelta: fmt(durationDelta, 's'),
        heightDelta: fmt(heightDelta, 'm'),
      },
    };
  }

  return {
    regime,
    regimeLabel,
    maxAlphaDeg,
    avgGlideRatio,
    minSinkRate,
    oscillationPeaks: peakCount,
    verdict,
    verdictKey,
    verdictVars,
    events,
    comparison,
  };
}
