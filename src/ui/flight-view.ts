/** 飞行页展示状态的唯一真相(P1-3):纯函数,不触碰 DOM/Canvas/localStorage。 */
import {t} from '../i18n';
import type {Flight, Sample} from '../aero/integrator';
import {challengeResult, type Challenge} from '../game/challenge';

export type FlightViewMode = 'free' | 'career' | 'official';
export type FlightFrame = {sample: Sample; finished: boolean; height: number};

export type FlightViewContext = {
  mode: FlightViewMode;
  challenge: Challenge;
  /** 已翻译并 escapeHtml 的状态后缀(轮次 / 设计名 / PB)。 */
  statusDetail: string;
  /** 正式赛投掷记录或生涯结算文案,已翻译。 */
  noteText: string;
  locks: {angle: boolean; speed: boolean; wind: boolean; crosswind: boolean};
  showShare: boolean;
  competitionRecorded: boolean;
};

export type FlightViewInput = FlightViewContext & {
  flight: Flight | null;
  frame: FlightFrame | null;
  paused: boolean;
  slowMotion: boolean;
};

export type FlightViewResult = {
  status: string;
  statusDetail: string;
  results: readonly [string, string, string];
  challengeResult: string;
  announcement: string;
  buttons: {
    throw: {label: string; disabled: boolean; visible: boolean};
    pause: {label: string; disabled: boolean; visible: boolean};
    slow: {label: string; disabled: boolean; visible: boolean};
    auxDisabled: boolean;
  };
  inputs: Record<'angle' | 'speed' | 'wind' | 'crosswind' | 'trim-left' | 'trim-right', boolean>;
  showShare: boolean;
};

function lerpSample(a: number | undefined, b: number | undefined, ratio: number, fallback: number): number {
  if (a === undefined && b === undefined) return fallback;
  const start = a ?? b!;
  const end = b ?? a!;
  return start + (end - start) * ratio;
}

/**
 * 由一次飞行状态推导整页文案/禁用规则。render() 与逐帧反馈共用此函数,
 * 避免同一状态在两条路径得到不同文案或不同 disabled。
 */
export function flightView(input: FlightViewInput): FlightViewResult {
  const {flight, frame, mode, challenge, statusDetail, noteText, locks, paused, slowMotion, competitionRecorded} = input;
  const hasFlight = flight !== null;
  const done = frame?.finished ?? false;
  const landed = flight?.landed ?? false;
  const blocked = hasFlight && (!done || competitionRecorded);

  const status = !hasFlight
    ? t('准备起飞 · 拖动蓄力或调整滑块，查看虚线预演')
    : !done
      ? slowMotion
        ? t('慢动作回放中 (0.4×) · 观察升阻矢量与迎角变化')
        : t('飞行中 · 观察它的姿态与轨迹')
      : landed
        ? t('试飞完成 · 调整参数，再挑战一次')
        : t('模拟达到时限 · 重新调整参数');

  const results: readonly [string, string, string] = !hasFlight || !frame
    ? ['—', '—', '—']
    : done
      ? [flight.distance.toFixed(1), flight.duration.toFixed(1), flight.height.toFixed(1)]
      : [
          Math.hypot(frame.sample.x, frame.sample.z ?? 0).toFixed(1),
          frame.sample.t.toFixed(1),
          frame.height.toFixed(1),
        ];

  let challengeResultText: string;
  if (mode === 'official') {
    challengeResultText = noteText;
  } else if (!hasFlight) {
    challengeResultText = noteText || t('调整投掷，挑战历史里程碑与世界纪录');
  } else if (!done) {
    challengeResultText = t('飞行中 · 落地后结算挑战');
  } else if (!landed) {
    challengeResultText = t('模拟达到时限，未计入纪录');
  } else if (mode === 'career') {
    challengeResultText = noteText || t('落地后结算挑战');
  } else {
    const c = challengeResult(challenge, flight);
    challengeResultText = c.beaten
      ? t('超过历史目标！')
      : t('距离历史目标还差 {gap} {unit}', {gap: Math.max(0, c.target - c.value).toFixed(1), unit: c.unit});
  }

  const announcement = !hasFlight || !done
    ? ''
    : landed
      ? t('试飞完成，距离 {distance} 米，滞空 {duration} 秒，最高 {height} 米。', {
          distance: flight.distance.toFixed(1), duration: flight.duration.toFixed(1), height: flight.height.toFixed(1),
        })
      : t('模拟达到时限，未计入纪录。');

  const throwLabel = !hasFlight
    ? t('投掷纸飞机 →')
    : done
      ? mode === 'official' ? t('已计分') : t('再次投掷 →')
      : t('飞行中…');

  return {
    status,
    statusDetail,
    results,
    challengeResult: challengeResultText,
    announcement,
    buttons: {
      throw: {label: throwLabel, disabled: blocked, visible: !(mode === 'official' && competitionRecorded)},
      pause: {label: paused ? t('继续飞行') : t('暂停'), disabled: hasFlight && done, visible: hasFlight},
      slow: {label: t('慢动作回放 0.4×'), disabled: hasFlight && !done, visible: hasFlight},
      auxDisabled: hasFlight && !done,
    },
    inputs: {
      angle: locks.angle || blocked,
      speed: locks.speed || blocked,
      wind: locks.wind || blocked,
      crosswind: locks.crosswind || blocked,
      'trim-left': blocked,
      'trim-right': blocked,
    },
    showShare: input.showShare,
  };
}

/** 测试辅助:供不提供 frame 的调用点构造完整帧。 */
export function sampleAtRatio(a: Sample, b: Sample, ratio: number): Sample {
  return {
    t: lerpSample(a.t, b.t, ratio, a.t),
    x: lerpSample(a.x, b.x, ratio, a.x),
    y: lerpSample(a.y, b.y, ratio, a.y),
    pitch: lerpSample(a.pitch, b.pitch, ratio, a.pitch),
  };
}
