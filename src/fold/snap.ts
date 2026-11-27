/**
 * 折痕绘制的纯逻辑吸附(Phase 06 / 6.4–6.5)。
 *
 * 视图变换(缩放/平移)只改变观察,不改变纸面坐标;吸附距离以视图缩放归一化,
 * 保证屏幕像素手感一致。优先级明确:顶点 > 边中点 > 边 > 折痕交点 > 现有折痕
 * > 纸张中心 > 对称轴 > 网格;同一级多个候选取最近,可显式指定偏好类型切换。
 */
import {EPS_MATCH} from './geometry-constants';
import type {FoldStep} from './types';
import {replay, type Sheet} from './engine';
import type {Polygon} from './geometry';
import type {CreaseSegment} from './crease-pattern';
import {extractCreasePattern} from './crease-pattern';

export type SnapKind = 'vertex' | 'edge-midpoint' | 'edge' | 'crease-intersection' | 'crease' | 'center' | 'axis' | 'grid' | null;

export type SnapTarget = {
  point: {x: number; y: number};
  kind: Exclude<SnapKind, null>;
  /** 归一化到纸面宽度的距离 */
  distance: number;
};

export type SnapOptions = {
  enabled: boolean;
  /** 视图缩放:画布像素 / 米。吸附半径(米)= 像素 / scale */
  viewScale: number;
  pixelRadius: number;
  gridStep: number;
  /** 显式偏好可覆盖优先级(多个候选重叠时) */
  prefer?: Exclude<SnapKind, null>;
};

export const DEFAULT_SNAP: SnapOptions = {enabled: true, viewScale: 2000, pixelRadius: 14, gridStep: 0.01};

const dist = (a: {x: number; y: number}, b: {x: number; y: number}) => Math.hypot(a.x - b.x, a.y - b.y);

function projectToSegment(p: {x: number; y: number}, a: {x: number; y: number}, b: {x: number; y: number}) {
  const dx = b.x - a.x, dy = b.y - a.y;
  const l2 = dx * dx + dy * dy;
  if (l2 < 1e-18) return {x: a.x, y: a.y};
  const t = Math.max(0, Math.min(1, ((p.x - a.x) * dx + (p.y - a.y) * dy) / l2));
  return {x: a.x + dx * t, y: a.y + dy * t};
}

function creaseIntersections(segments: readonly CreaseSegment[]): {x: number; y: number}[] {
  const points: {x: number; y: number}[] = [];
  for (let i = 0; i < segments.length; i++) {
    for (let j = i + 1; j < segments.length; j++) {
      const a = segments[i], b = segments[j];
      const d1x = a.end.x - a.start.x, d1y = a.end.y - a.start.y;
      const d2x = b.end.x - b.start.x, d2y = b.end.y - b.start.y;
      const den = d1x * d2y - d1y * d2x;
      if (Math.abs(den) < 1e-12) continue;
      const dx = b.start.x - a.start.x, dy = b.start.y - a.start.y;
      const t = (dx * d2y - dy * d2x) / den, u = (dx * d1y - dy * d1x) / den;
      if (t < 0 || t > 1 || u < 0 || u > 1) continue;
      points.push({x: a.start.x + t * d1x, y: a.start.y + t * d1y});
    }
  }
  return points;
}

/** 返回最优先的吸附目标;无候选返回 null(调用方必须原样使用输入点)。 */
export function snapPoint(
  point: {x: number; y: number},
  sheet: Sheet,
  program: readonly FoldStep[],
  step: number,
  options: SnapOptions = DEFAULT_SNAP,
): SnapTarget | null {
  if (!options.enabled || options.viewScale <= 0) return null;
  const radius = options.pixelRadius / options.viewScale;
  const candidates: SnapTarget[] = [];
  const push = (p: {x: number; y: number}, kind: Exclude<SnapKind, null>) => {
    const d = dist(point, p);
    if (d <= radius) candidates.push({point: p, kind, distance: d});
  };

  // 顶点 / 边中点 / 边:当前步骤的可见面片
  const state = replaySafe(sheet, program, step);
  for (const poly of state.layers) {
    for (const v of poly) push(v, 'vertex');
    for (let i = 0; i < poly.length; i++) {
      const a = poly[i], b = poly[(i + 1) % poly.length];
      push({x: (a.x + b.x) / 2, y: (a.y + b.y) / 2}, 'edge-midpoint');
      push(projectToSegment(point, a, b), 'edge');
    }
  }
  // 折痕交点 / 现有折痕
  const segments = extractCreasePattern(sheet, program, step);
  for (const p of creaseIntersections(segments)) push(p, 'crease-intersection');
  for (const s of segments) {
    push(projectToSegment(point, s.start, s.end), 'crease');
  }
  // 中心 / 对称轴 / 网格
  push({x: sheet.width / 2, y: sheet.height / 2}, 'center');
  push({x: sheet.width / 2, y: point.y}, 'axis');
  push(projectToSegment(point, {x: 0, y: sheet.height / 2}, {x: sheet.width, y: sheet.height / 2}), 'axis');
  if (options.gridStep > 0) {
    push({x: Math.round(point.x / options.gridStep) * options.gridStep, y: Math.round(point.y / options.gridStep) * options.gridStep}, 'grid');
  }
  if (!candidates.length) return null;
  const priority: Exclude<SnapKind, null>[] = ['vertex', 'edge-midpoint', 'edge', 'crease-intersection', 'crease', 'center', 'axis', 'grid'];
  const order = (k: Exclude<SnapKind, null>) => options.prefer === k ? -1 : priority.indexOf(k);
  candidates.sort((a, b) => order(a.kind) - order(b.kind) || a.distance - b.distance || priority.indexOf(a.kind) - priority.indexOf(b.kind));
  const best = candidates[0];
  return {...best, distance: best.distance / Math.max(1e-9, sheet.width)};
}

function replaySafe(sheet: Sheet, program: readonly FoldStep[], step: number) {
  return replay(sheet, Math.max(0, Math.min(step, program.length)), program);
}

/** 折痕绘制约束(6.4):有限线段与实际折痕轴分离,无效折痕拒绝。 */
export function validateDrawCrease(a: {x: number; y: number}, b: {x: number; y: number}, sheet: Sheet): {ok: true} | {ok: false; reason: string} {
  if (![a.x, a.y, b.x, b.y].every(Number.isFinite)) return {ok: false, reason: '折痕端点必须为有限数'};
  if (dist(a, b) < EPS_MATCH) return {ok: false, reason: '折痕长度过短'};
  const inside = (p: {x: number; y: number}) => p.x >= -EPS_MATCH && p.x <= sheet.width + EPS_MATCH && p.y >= -EPS_MATCH && p.y <= sheet.height + EPS_MATCH;
  if (!inside(a) || !inside(b)) return {ok: false, reason: '折痕端点必须在纸面范围内'};
  return {ok: true};
}

/** 折痕类型工具:水平/垂直/中线/对角线,均返回有限线段端点(纸面坐标,m)。 */
export function guidedCrease(sheet: Sheet, kind: 'horizontal' | 'vertical' | 'center' | 'diagonal', y = sheet.height / 2): [PointLike, PointLike] {
  const p = (x: number, yy: number): PointLike => ({x, y: yy});
  if (kind === 'horizontal') return [p(0, y), p(sheet.width, y)];
  if (kind === 'vertical') return [p(y, 0), p(y, sheet.height)];
  if (kind === 'center') return [p(sheet.width / 2, 0), p(sheet.width / 2, sheet.height)];
  return [p(0, 0), p(sheet.width, sheet.height)];
}

type PointLike = {x: number; y: number};
