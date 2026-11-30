import {describe, it, expect} from 'vitest';
import {setLanguage} from '../src/i18n';
import {flightView, type FlightViewContext, sampleAtRatio} from '../src/ui/flight-view';
import {WORLD_RECORDS} from '../src/game/challenge';
import type {Flight, Sample} from '../src/aero/integrator';

const ctx: FlightViewContext = {
  mode: 'free',
  challenge: 'distance',
  statusDetail: '<span>个人最佳</span>',
  noteText: '',
  locks: {angle: false, speed: false, wind: false, crosswind: false},
  showShare: true,
  competitionRecorded: false,
};
const sample: Sample = {t: 1, x: 12, y: 3, pitch: 0.1, z: 1};
const flight: Flight = {
  samples: [{t: 0, x: 0, y: 1.5, pitch: 0}, sample],
  distance: 42, duration: 4, height: 5, landed: true,
};
const base = {challenge: 'distance' as const, statusDetail: 'PB', noteText: '', showShare: true};

describe('飞行页展示状态单一来源(P1-3)', () => {
  it('未投掷:初始文案、占位成绩、按钮与辅助控件未禁用,锁定规则生效', () => {
    const view = flightView({...ctx, ...base, flight: null, frame: null, paused: false, slowMotion: false});
    expect(view.status).toBe('准备起飞 · 拖动蓄力或调整滑块，查看虚线预演');
    expect(view.results).toEqual(['—', '—', '—']);
    expect(view.buttons.throw.disabled).toBe(false);
    expect(view.buttons.auxDisabled).toBe(false);
    expect(view.inputs.angle).toBe(false);
    const locked = flightView({...ctx, ...base, locks: {angle: true, speed: true, wind: true, crosswind: true}, flight: null, frame: null, paused: false, slowMotion: false});
    expect(locked.inputs.angle).toBe(true);
    expect(locked.inputs.crosswind).toBe(true);
  });

  it('飞行中:投掷/辅助/慢动作禁用,实时读数来自 frame', () => {
    const view = flightView({...ctx, ...base, flight, frame: {sample: sampleAtRatio({t: 0, x: 0, y: 1.5, pitch: 0}, sample, 0.5), finished: false, height: 4.2}, paused: false, slowMotion: false});
    expect(view.status).toBe('飞行中 · 观察它的姿态与轨迹');
    expect(view.results[0]).toBe(Math.hypot(6, 0.5).toFixed(1));
    expect(view.results[1]).toBe('0.5');
    expect(view.results[2]).toBe('4.2');
    expect(view.buttons.throw.disabled).toBe(true);
    expect(view.buttons.pause.label).toBe('暂停');
    expect(view.buttons.slow.disabled).toBe(true);
    expect(view.buttons.auxDisabled).toBe(true);
    expect(view.inputs['trim-left']).toBe(true);
    expect(view.inputs.wind).toBe(true);
    const slow = flightView({...ctx, ...base, flight, frame: {sample, finished: false, height: 4}, paused: false, slowMotion: true});
    expect(slow.status).toContain('慢动作回放中');
  });

  it('暂停与落地:暂停按钮切换、落地结算文案与破纪录/差距/超时分支', () => {
    const paused = flightView({...ctx, ...base, flight, frame: {sample, finished: false, height: 4}, paused: true, slowMotion: false});
    expect(paused.buttons.pause.label).toBe('继续飞行');
    const doneFlight = {...flight, distance: 95};
    const done = flightView({...ctx, ...base, flight: doneFlight, frame: {sample, finished: true, height: 5}, paused: false, slowMotion: false});
    expect(done.status).toBe('试飞完成 · 调整参数，再挑战一次');
    expect(done.results).toEqual(['95.0', '4.0', '5.0']);
    expect(done.buttons.throw.label).toBe('再次投掷 →');
    expect(done.buttons.throw.disabled).toBe(false);
    expect(done.buttons.pause.disabled).toBe(true);
    expect(done.buttons.slow.disabled).toBe(false);
    expect(done.challengeResult).toBe('超过历史目标！');
    expect(done.announcement).toContain('试飞完成，距离 95.0 米');
    const behind = flightView({...ctx, ...base, flight: {...flight, distance: 70}, frame: {sample, finished: true, height: 5}, paused: false, slowMotion: false});
    expect(behind.challengeResult).toBe(`距离历史目标还差 ${(WORLD_RECORDS.distanceMach5Milestone.value - 70).toFixed(1)} m`);
    const timeout = flightView({...ctx, ...base, flight: {...flight, landed: false}, frame: {sample, finished: true, height: 5}, paused: false, slowMotion: false});
    expect(timeout.challengeResult).toBe('模拟达到时限，未计入纪录');
    expect(timeout.announcement).toBe('模拟达到时限，未计入纪录。');
  });

  it('正式赛/生涯:专属结果区透传、已计分隐藏投掷、动态状态不覆盖 detail', () => {
    const official = flightView({...ctx, ...base, mode: 'official', noteText: '本投有效', competitionRecorded: true,
      flight, frame: {sample, finished: true, height: 5}, paused: false, slowMotion: false});
    expect(official.challengeResult).toBe('本投有效');
    expect(official.buttons.throw.visible).toBe(false);
    expect(official.buttons.throw.label).toBe('已计分');
    expect(official.inputs.wind).toBe(true);
    const career = flightView({...ctx, ...base, mode: 'career', noteText: '关卡完成', locks: {angle: true, speed: true, wind: true, crosswind: true},
      flight, frame: {sample, finished: true, height: 5}, paused: false, slowMotion: false});
    expect(career.statusDetail).toBe('PB');
    expect(career.challengeResult).toBe('关卡完成');
    expect(career.inputs.angle).toBe(true);
  });

  it('同一时刻的 render 与逐帧调用完全同构;英文模式即时翻译', () => {
    const input = {...ctx, ...base, flight, frame: {sample, finished: true, height: 5}, paused: false, slowMotion: false};
    expect(flightView(input)).toEqual(flightView({...input}));
    setLanguage('en');
    try {
      const en = flightView(input);
      expect(en.status).toBe('Test flight complete · adjust parameters and try again');
      expect(en.buttons.throw.label).toBe('Throw again →');
    } finally {
      setLanguage('zh');
    }
  });
});
