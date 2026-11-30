/**
 * 用户自定义飞机与机库(Phase 06 / 6.16–6.19)。
 *
 * 版本化数据格式,包含重建一架飞机所需全部信息;导入全程只做 JSON 结构校验,
 * 不执行任何脚本/表达式;外部文本由 UI 层 escapeHtml 后显示。
 * 历史版本保存每次修改的几何/材料摘要与成绩引用,比赛记录引用版本 ID。
 */
import {papers, weights, type Paper} from '../paper/papers';
import {grades, type PaperGradeId} from '../paper/material';
import {FOLD_ENGINE_VERSION} from '../fold/engine';
import {FREESTYLE_DESIGN_VERSION, type FreestyleCrease} from '../fold/freestyle';
import {validateTrim, type TrimConfig} from '../paper/trim';
import type {FoldAdjustments} from '../fold/adjustments';

export const CUSTOM_PLANE_FORMAT_VERSION = 1;
export const CUSTOM_PLANE_MAX_IMPORT_BYTES = 200000;
export const CUSTOM_PLANE_MAX_CREASES = 40;
export const CUSTOM_PLANE_MAX_VERSIONS = 30;

/**
 * 已知兼容的引擎/设计版本。旧版本不是"无条件改成当前版本":只在矩阵内迁移,
 * 并记录 migratedFrom 供 UI 提示重新校核;未知版本一律隔离,不静默修复。
 */
const KNOWN_FOLD_ENGINE_VERSIONS = new Set([4, FOLD_ENGINE_VERSION]);
const KNOWN_DESIGN_VERSIONS = new Set([FREESTYLE_DESIGN_VERSION]);

export type PlanePreview = {
  spanM: number;
  wingAreaM2: number;
  massKg: number;
  staticMargin: number;
};

export type CustomPlaneVersion = {
  id: string;
  /** 版本摘要(创建时的几何与材料快照) */
  paper: Paper['id'];
  gsm: number;
  grade: PaperGradeId;
  creases: FreestyleCrease[];
  foldQuality: number;
  adjustments: FoldAdjustments;
  trim: TrimConfig;
  foldEngineVersion: number;
  designVersion: number;
  /** 从已知旧版本迁移而来(未重新校核几何/成绩)。 */
  migratedFrom?: {foldEngineVersion?: number; designVersion?: number};
  createdAt: string;
  preview?: PlanePreview;
  /** 该版本的历史成绩引用(只读 ID,不随后续编辑改变) */
  flightIds: string[];
};

export type CustomPlane = {
  id: string;
  name: string;
  description: string;
  /** 来源:原创 / 经典衍生 */
  origin: 'original' | 'derived';
  derivedFrom?: string;
  createdAt: string;
  modifiedAt: string;
  currentVersionId: string;
  versions: CustomPlaneVersion[];
  /** 版本裁剪时的墓碑:保留被裁版本 ID 与其成绩引用,避免悬空。 */
  retiredVersions?: {id: string; flightIds: string[]}[];
  favorite: boolean;
  lastUsedAt?: string;
  geometryVersion: number;
  formatVersion: typeof CUSTOM_PLANE_FORMAT_VERSION;
};

export function newId(prefix = 'cp'): string {
  return `${prefix}-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 8)}`;
}

function validIso(s: unknown): boolean {
  return typeof s === 'string' && s.length > 0 && Number.isFinite(Date.parse(s));
}

function validPreview(p: unknown): boolean {
  if (p === undefined) return true;
  if (!p || typeof p !== 'object') return false;
  const q = p as Record<string, unknown>;
  return [q.spanM, q.wingAreaM2, q.massKg, q.staticMargin].every(v => typeof v === 'number' && Number.isFinite(v) && (v as number) >= 0);
}

function validCrease(c: unknown): boolean {
  if (!c || typeof c !== 'object') return false;
  const x = c as Record<string, unknown>;
  if (!Array.isArray(x.a) || !Array.isArray(x.b) || x.a.length !== 2 || x.b.length !== 2) return false;
  if (![...x.a, ...x.b].every(v => typeof v === 'number' && Number.isFinite(v) && v >= 0 && v <= 1)) return false;
  if (x.a[0] === x.b[0] && x.a[1] === x.b[1]) return false;
  if (x.kind !== 'valley' && x.kind !== 'mountain') return false;
  if (x.layer !== 'all' && x.layer !== 'top') return false;
  if (x.open !== undefined && typeof x.open !== 'boolean') return false;
  return true;
}

function validAdjustments(a: unknown): boolean {
  if (!a || typeof a !== 'object' || Array.isArray(a)) return false;
  return Object.entries(a as Record<string, unknown>).every(([key, value]) => {
    if (!/^\d+:\d+$/.test(key) || !value || typeof value !== 'object') return false;
    const v = value as Record<string, unknown>;
    return [v.ax, v.ay, v.bx, v.by].every(n => typeof n === 'number' && Number.isFinite(n) && Math.abs(n) <= 0.04);
  });
}

function validTrim(t: unknown): boolean {
  if (!t || typeof t !== 'object' || Array.isArray(t)) return false;
  try {
    // 与物理层共用权威边界(左上反 ±20°、后缘 ±10°),不再用旧的 ±90 自造规则。
    validateTrim(t as TrimConfig);
    return true;
  } catch {
    return false;
  }
}

function validVersion(v: unknown): v is CustomPlaneVersion {
  if (!v || typeof v !== 'object') return false;
  const x = v as Record<string, unknown>;
  if (typeof x.id !== 'string' || !validIso(x.createdAt)) return false;
  if (!papers.some(p => p.id === x.paper)) return false;
  if (!weights.some(w => w === x.gsm)) return false;
  if (!grades.some(g => g.id === x.grade)) return false;
  if (!Array.isArray(x.creases) || x.creases.length > CUSTOM_PLANE_MAX_CREASES || !x.creases.every(validCrease)) return false;
  if (!validAdjustments(x.adjustments) || !validTrim(x.trim) || !validPreview(x.preview)) return false;
  if (typeof x.foldQuality !== 'number' || x.foldQuality < 0 || x.foldQuality > 1) return false;
  if (!KNOWN_DESIGN_VERSIONS.has(x.designVersion as number) || !KNOWN_FOLD_ENGINE_VERSIONS.has(x.foldEngineVersion as number)) return false;
  if (x.migratedFrom !== undefined) {
    if (!x.migratedFrom || typeof x.migratedFrom !== 'object' || Array.isArray(x.migratedFrom)) return false;
    const m = x.migratedFrom as Record<string, unknown>;
    if (!(m.foldEngineVersion === undefined || (Number.isSafeInteger(m.foldEngineVersion) && (m.foldEngineVersion as number) > 0))) return false;
    if (!(m.designVersion === undefined || (Number.isSafeInteger(m.designVersion) && (m.designVersion as number) > 0))) return false;
  }
  if (!Array.isArray(x.flightIds) || !x.flightIds.every(id => typeof id === 'string')) return false;
  return true;
}

export function validatePlane(p: unknown): p is CustomPlane {
  if (!p || typeof p !== 'object') return false;
  const x = p as Record<string, unknown>;
  if (x.formatVersion !== CUSTOM_PLANE_FORMAT_VERSION) return false;
  if (typeof x.id !== 'string' || !x.id || typeof x.name !== 'string' || !x.name.trim()) return false;
  if (typeof x.description !== 'string') return false;
  if (x.origin !== 'original' && x.origin !== 'derived') return false;
  if (x.derivedFrom !== undefined && typeof x.derivedFrom !== 'string') return false;
  if (!validIso(x.createdAt) || !validIso(x.modifiedAt)) return false;
  if (typeof x.favorite !== 'boolean') return false;
  if (x.lastUsedAt !== undefined && !validIso(x.lastUsedAt)) return false;
  if (typeof x.geometryVersion !== 'number' || !Number.isInteger(x.geometryVersion) || x.geometryVersion < 1) return false;
  if (typeof x.currentVersionId !== 'string' || !Array.isArray(x.versions)) return false;
  if (x.versions.length < 1 || x.versions.length > CUSTOM_PLANE_MAX_VERSIONS) return false;
  if (!x.versions.every(validVersion)) return false;
  if (x.retiredVersions !== undefined) {
    if (!Array.isArray(x.retiredVersions) || x.retiredVersions.length > CUSTOM_PLANE_MAX_VERSIONS) return false;
    if (!(x.retiredVersions as unknown[]).every((t: unknown) => {
      if (!t || typeof t !== 'object') return false;
      const q = t as Record<string, unknown>;
      return typeof q.id === 'string' && q.id.length > 0 && Array.isArray(q.flightIds) && q.flightIds.every((id: unknown) => typeof id === 'string');
    })) return false;
  }
  return (x.versions as CustomPlaneVersion[]).some(v => v.id === x.currentVersionId);
}

/** 把已知旧版本的数据搬到当前常量,保留迁移来源供 UI 提示重新校核。 */
function migratePlane(plane: CustomPlane): CustomPlane {
  const versions = plane.versions.map(v => {
    const next = {...v};
    const migratedFrom: {foldEngineVersion?: number; designVersion?: number} = {...v.migratedFrom};
    if (v.foldEngineVersion !== FOLD_ENGINE_VERSION) {
      migratedFrom.foldEngineVersion = v.foldEngineVersion;
      next.foldEngineVersion = FOLD_ENGINE_VERSION;
    }
    if (v.designVersion !== FREESTYLE_DESIGN_VERSION) {
      migratedFrom.designVersion = v.designVersion;
      next.designVersion = FREESTYLE_DESIGN_VERSION;
    }
    if (Object.keys(migratedFrom).length > 0 || v.migratedFrom) next.migratedFrom = migratedFrom;
    return next;
  });
  return {...plane, versions};
}

/** 导入:仅 JSON 结构校验,不执行内容;不兼容时返回明确原因。 */
export function importPlane(raw: string): {ok: true; plane: CustomPlane} | {ok: false; reason: string; reasonKey?: string; reasonVars?: Record<string, string | number>} {
  if (!raw || raw.length > CUSTOM_PLANE_MAX_IMPORT_BYTES) return {ok: false, reason: '文件为空或超过 200 KB 上限'};
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return {ok: false, reason: '不是有效的 JSON 文件'};
  }
  if (!parsed || typeof parsed !== 'object') return {ok: false, reason: '文件结构无效'};
  const record = parsed as Record<string, unknown>;
  if (record.formatVersion !== CUSTOM_PLANE_FORMAT_VERSION) return {ok: false, reason: `格式版本不兼容(需要 v${CUSTOM_PLANE_FORMAT_VERSION})`, reasonKey: '格式版本不兼容(需要 v{version})', reasonVars: {version: CUSTOM_PLANE_FORMAT_VERSION}};
  if (!validatePlane(parsed)) return {ok: false, reason: '机型数据字段缺失或非法(纸张/材质/折痕/调校/版本)'};
  const migrated = migratePlane(structuredClone(parsed) as CustomPlane);
  if (!validatePlane(migrated)) return {ok: false, reason: '机型版本迁移失败'};
  return {ok: true, plane: migrated};
}

export function exportPlane(plane: CustomPlane): string {
  if (!validatePlane(plane)) throw new Error('无法导出非法机型');
  return JSON.stringify(plane, null, 2);
}

/** 新建/另存:从设计数据生成不可变版本快照。 */
export function createPlane(input: {
  name: string;
  description?: string;
  origin?: 'original' | 'derived';
  derivedFrom?: string;
  paper: Paper['id'];
  gsm: number;
  grade: PaperGradeId;
  creases: FreestyleCrease[];
  foldQuality?: number;
  adjustments?: FoldAdjustments;
  trim: TrimConfig;
  preview?: PlanePreview;
  now?: string;
}): CustomPlane {
  if (!papers.some(p => p.id === input.paper) || !weights.some(w => w === input.gsm) || !grades.some(g => g.id === input.grade)) throw new Error('纸张/克重/材质配置无效');
  if (!input.creases.every(validCrease)) throw new Error('折痕数据非法');
  const now = input.now ?? new Date().toISOString();
  const version: CustomPlaneVersion = {
    id: newId('v'),
    paper: input.paper,
    gsm: input.gsm,
    grade: input.grade,
    creases: structuredClone(input.creases),
    foldQuality: input.foldQuality ?? 1,
    adjustments: structuredClone(input.adjustments ?? {}),
    trim: structuredClone(input.trim),
    foldEngineVersion: FOLD_ENGINE_VERSION,
    designVersion: FREESTYLE_DESIGN_VERSION,
    createdAt: now,
    ...(input.preview ? {preview: input.preview} : {}),
    flightIds: [],
  };
  return {
    id: newId(),
    name: input.name.trim(),
    description: input.description ?? '',
    origin: input.origin ?? 'original',
    ...(input.derivedFrom ? {derivedFrom: input.derivedFrom} : {}),
    createdAt: now,
    modifiedAt: now,
    currentVersionId: version.id,
    versions: [version],
    favorite: false,
    geometryVersion: 1,
    formatVersion: CUSTOM_PLANE_FORMAT_VERSION,
  };
}

/** 修改:始终新增版本,不覆盖历史几何。 */
export function revisePlane(
  plane: CustomPlane,
  patch: Partial<Pick<CustomPlaneVersion, 'paper' | 'gsm' | 'grade' | 'creases' | 'foldQuality' | 'adjustments' | 'trim' | 'preview'>>,
  now = new Date().toISOString(),
): CustomPlane {
  if (!validatePlane(plane)) throw new Error('原机型数据非法');
  const current = plane.versions.find(v => v.id === plane.currentVersionId)!;
  const next: CustomPlaneVersion = {
    ...structuredClone(current),
    ...structuredClone(patch),
    id: newId('v'),
    createdAt: now,
  };
  if (!validVersion(next)) throw new Error('修改后机型数据非法');
  const all = [...plane.versions, next];
  const overflow = Math.max(0, all.length - CUSTOM_PLANE_MAX_VERSIONS);
  const dropped = all.slice(0, overflow);
  const versions = all.slice(overflow);
  // 裁剪前给被删版本留墓碑:成绩引用仍可按版本 ID 查询,不静默悬空。
  const retiredVersions = dropped.length
    ? [...(plane.retiredVersions ?? []), ...dropped.map(v => ({id: v.id, flightIds: [...v.flightIds]}))].slice(-CUSTOM_PLANE_MAX_VERSIONS)
    : plane.retiredVersions;
  return {
    ...plane,
    modifiedAt: now,
    currentVersionId: next.id,
    versions,
    ...(retiredVersions ? {retiredVersions} : {}),
    geometryVersion: plane.geometryVersion + 1,
  };
}

export function currentVersion(plane: CustomPlane): CustomPlaneVersion {
  const v = plane.versions.find(item => item.id === plane.currentVersionId);
  if (!v) throw new Error('当前版本不存在');
  return v;
}

/** 给指定版本登记一次历史成绩引用(不影响当前配置)。 */
export function attachFlightReference(plane: CustomPlane, versionId: string, flightId: string): CustomPlane {
  const versions = plane.versions.map(v => v.id === versionId ? {...v, flightIds: [...v.flightIds, flightId]} : v);
  const retiredVersions = plane.retiredVersions?.map(t => t.id === versionId ? {...t, flightIds: [...t.flightIds, flightId]} : t);
  return {...plane, versions, ...(retiredVersions ? {retiredVersions} : {})};
}

/** 所有版本(含墓碑)的成绩引用,供机库展示历史成绩。 */
export function allFlightIds(plane: CustomPlane): string[] {
  return [
    ...plane.versions.flatMap(v => v.flightIds),
    ...(plane.retiredVersions ?? []).flatMap(t => t.flightIds),
  ];
}
