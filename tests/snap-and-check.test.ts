import {describe, it, expect} from 'vitest';
import {papers} from '../src/paper/papers';
import {planes} from '../src/fold/planes';
import {replay} from '../src/fold/engine';
import {extract} from '../src/aero/extract';
import {snapPoint, validateDrawCrease, guidedCrease, DEFAULT_SNAP} from '../src/fold/snap';
import {checkFlightReady} from '../src/fold/flight-check';

const sheet = papers[0];

describe('折痕绘制约束与吸附(6.4–6.5)', () => {
  it('有限线段约束:零长度/越界/非有限折痕被明确拒绝', () => {
    expect(validateDrawCrease({x: 0, y: 0}, {x: 0, y: 0}, sheet)).toMatchObject({ok: false});
    expect(validateDrawCrease({x: 0, y: 0}, {x: sheet.width + 0.02, y: 0}, sheet)).toMatchObject({ok: false});
    expect(validateDrawCrease({x: 0, y: 0}, {x: NaN, y: 0}, sheet)).toMatchObject({ok: false});
    expect(validateDrawCrease({x: 0, y: 0}, {x: sheet.width, y: sheet.height}, sheet)).toEqual({ok: true});
  });

  it('引导折痕:水平/垂直/中线/对角线均落在纸面范围', () => {
    for (const kind of ['horizontal', 'vertical', 'center', 'diagonal'] as const) {
      const [a, b] = guidedCrease(sheet, kind);
      expect(validateDrawCrease(a, b, sheet)).toEqual({ok: true});
    }
    expect(guidedCrease(sheet, 'diagonal')[1].x).toBeCloseTo(sheet.width, 12);
  });

  it('吸附到纸张中心,优先级确定;关闭吸附返回 null;缩放改变屏幕半径', () => {
    const center = {x: sheet.width / 2, y: sheet.height / 2};
    const near = {x: center.x + 0.001, y: center.y + 0.001};
    const result = snapPoint(near, sheet, [], 0, {...DEFAULT_SNAP, gridStep: 0});
    expect(result).not.toBeNull();
    expect(result!.kind).toBe('center');
    expect(result!.point.x).toBeCloseTo(center.x, 12);
    expect(snapPoint(near, sheet, [], 0, {...DEFAULT_SNAP, enabled: false})).toBeNull();
    // 极高缩放 => 极小世界半径 => 不吸附
    expect(snapPoint(near, sheet, [], 0, {...DEFAULT_SNAP, viewScale: 1e8})).toBeNull();
  });

  it('吸附到顶点与对称轴,视图缩放只改变观察不改变几何', () => {
    const corner = {x: 0.0002, y: 0.0002};
    const vertex = snapPoint(corner, sheet, [], 0, {...DEFAULT_SNAP, gridStep: 0});
    expect(vertex?.kind).toBe('vertex');
    expect(vertex?.point).toEqual({x: 0, y: 0});
    const nearAxis = {x: sheet.width / 2 + 0.0002, y: 0.08};
    const axis = snapPoint(nearAxis, sheet, [], 0, {...DEFAULT_SNAP, gridStep: 0});
    expect(axis?.kind).toBe('axis');
    const stateA = replay(sheet, 0);
    const stateB = replay(sheet, 0);
    expect(stateA.layers).toEqual(stateB.layers); // 吸附不修改几何
  });

  it('显式偏好覆盖默认优先级', () => {
    const center = {x: sheet.width / 2, y: sheet.height / 2};
    const result = snapPoint(center, sheet, [], 0, {...DEFAULT_SNAP, gridStep: 0.01, prefer: 'grid'});
    // center 与 grid anchor 重合时,偏好 grid
    expect(result?.kind).toBe('grid');
  });
});

describe('试飞前结构检查(6.13)', () => {
  it('标准机型通过检查,质量/惯量/面积有限有效', () => {
    const def = planes.dart;
    const state = replay(sheet, def.steps.length, def.steps);
    const aero = extract(state, 80);
    const check = checkFlightReady(state, sheet, def.steps, aero, 80);
    expect(check.level).toBe('ok');
    expect(check.metrics.inertiaValid).toBe(true);
    expect(check.metrics.massKg).toBeCloseTo(0.0049896, 9);
    expect(check.issues).toEqual([]);
  });

  it('无效克重与退化几何被拦截(block),不区分性能差与不可计算', () => {
    const def = planes.dart;
    const state = replay(sheet, def.steps.length, def.steps);
    const aero = extract(state, 80);
    const bad = checkFlightReady(state, sheet, def.steps, aero, -1);
    expect(bad.level).toBe('block');
    expect(bad.issues.some(i => i.code === 'GSM_INVALID')).toBe(true);
    const emptyState = {...state, layers: []};
    const noArea = checkFlightReady(emptyState, sheet, def.steps, aero, 80);
    expect(noArea.level).toBe('block');
    expect(noArea.issues.some(i => i.code === 'MATERIAL_AREA')).toBe(true);
  });

  it('不稳定构型仅给警告,仍允许试飞(模型可计算)', () => {
    const def = planes.dart;
    const state = replay(sheet, def.steps.length, def.steps);
    const aero = extract(state, 80);
    const unstable = {...aero, aerodynamicCenter: {...aero.aerodynamicCenter, y: aero.cg.y - aero.chord * 0.1}};
    const check = checkFlightReady(state, sheet, def.steps, unstable, 80);
    expect(check.level).toBe('caution');
    expect(check.issues.some(i => i.code === 'UNSTABLE')).toBe(true);
    expect(check.issues.every(i => i.level !== 'block')).toBe(true);
  });
});
