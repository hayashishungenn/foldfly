/**
 * 试飞前结构有效性检查(Phase 06 / 6.13)。
 * 明确区分三类结果:
 * - 'block' 无法进行物理计算(几何/质量/惯量/气动面积缺失);
 * - 'caution' 可以计算但飞行性能很差(不稳定/极窄翼/过重);
 * - 无问题则允许试飞(不稳定飞机只要模型能正确计算就允许)。
 */
import type {FoldState} from './engine';
import type {Aero} from '../aero/extract';
import {aeroMetrics} from '../aero/extract';
import {inertiaFromFaces} from '../aero/inertia3d';
import {foldedGeometry3D} from './geometry-out';
import type {FoldStep} from './types';
import type {Sheet} from './engine';
import {area} from './geometry';

export type CheckLevel = 'ok' | 'caution' | 'block';

export type StructureCheck = {
  level: CheckLevel;
  issues: {level: Exclude<CheckLevel, 'ok'>; code: string; message: string}[];
  metrics: {
    materialAreaM2: number;
    wingAreaM2: number;
    massKg: number;
    staticMargin: number;
    wingLoading: number;
    inertiaValid: boolean;
  };
};

export function checkFlightReady(
  state: FoldState,
  sheet: Sheet,
  program: readonly FoldStep[],
  aero: Aero,
  gsm: number,
): StructureCheck {
  const issues: StructureCheck['issues'] = [];
  const add = (level: 'caution' | 'block', code: string, message: string) => issues.push({level, code, message});
  const materialArea = state.layers.reduce((s, p) => s + area(p), 0);
  const expected = sheet.width * sheet.height;
  if (!Number.isFinite(gsm) || gsm <= 0) add('block', 'GSM_INVALID', '纸张克重无效');
  if (!(materialArea > 0) || Math.abs(materialArea - expected) > expected * 1e-3) add('block', 'MATERIAL_AREA', '材料面积不守恒,无法计算质量');
  if (!(aero.mass > 0) || !Number.isFinite(aero.mass)) add('block', 'MASS_INVALID', '质量无效');
  if (!(aero.wingArea > 1e-8) || !Number.isFinite(aero.wingArea)) add('block', 'NO_AERO_AREA', '无有效气动面积,无法飞行');
  if (!(aero.span > 0) || !(aero.chord > 0)) add('block', 'GEOMETRY_DEGENERATE', '翼展或弦长退化');
  if (!Number.isFinite(aero.cg.x) || !Number.isFinite(aero.cg.y)) add('block', 'CG_INVALID', '重心无法计算');
  const geo = foldedGeometry3D(state, sheet, program);
  let inertiaValid = false;
  try {
    const I = inertiaFromFaces(geo.faces.map(f => f.vertices), gsm);
    inertiaValid = I.mass > 0 && [I.Ixx, I.Iyy, I.Izz].every(v => Number.isFinite(v) && v > 0);
  } catch {
    inertiaValid = false;
  }
  if (!inertiaValid) add('block', 'INERTIA_INVALID', '惯性张量无效或不可逆');
  if (geo.faces.length > 4000) add('block', 'COMPLEXITY', '几何复杂度超出已验证范围');
  const metrics = aeroMetrics(aero);
  if (!Number.isFinite(metrics.staticMargin)) add('block', 'SM_INVALID', '静稳定裕度无法计算');
  if (metrics.staticMargin < 0) add('caution', 'UNSTABLE', '静稳定余量为负:飞机可能俯仰发散,但模型仍可计算其运动');
  if (aero.aspectRatio < 0.5) add('caution', 'LOW_AR', '展弦比极低:升力效率差');
  if (metrics.wingLoading > 60) add('caution', 'HEAVY', '翼载荷过高:飞行表现会很差');
  const level: CheckLevel = issues.some(i => i.level === 'block') ? 'block' : issues.length ? 'caution' : 'ok';
  return {
    level,
    issues,
    metrics: {
      materialAreaM2: materialArea,
      wingAreaM2: aero.wingArea,
      massKg: aero.mass,
      staticMargin: metrics.staticMargin,
      wingLoading: metrics.wingLoading,
      inertiaValid,
    },
  };
}
