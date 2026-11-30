/** 个人机库(Phase 06 / 6.18–6.19):用户机型的本地持久化、检索、分类与版本对比。 */
import {CUSTOM_PLANE_MAX_VERSIONS, currentVersion, validatePlane, type CustomPlane, type CustomPlaneVersion} from './custom-plane';

/** v2 存档信封:非法条目进入隔离区而不是被静默丢弃/覆盖。 */
export const HANGAR_VERSION = 2;
export const hangarStorageKey = `foldfly-hangar-v${HANGAR_VERSION}`;
export const legacyHangarStorageKey = 'foldfly-hangar-v1';

type HangarStore = {version: 2; planes: CustomPlane[]; quarantined: string[]};

export type HangarFilter = {
  category?: 'all' | 'original' | 'derived' | 'favorite' | 'recent';
  search?: string;
  sort?: 'modified' | 'created' | 'name';
};

/** 严格消毒:非法条目进隔离区并给出原因,不静默修复。 */
export function decodeHangarDetailed(raw: string | null): {planes: CustomPlane[]; rejected: string[]} {
  if (!raw) return {planes: [], rejected: []};
  if (raw.length > 4_000_000) return {planes: [], rejected: [raw]};
  let data: unknown;
  try {
    data = JSON.parse(raw);
  } catch {
    // 整档损坏必须保留原文:否则 UI 显示"机库为空"并在下次保存时覆盖原始字节。
    return {planes: [], rejected: [raw]};
  }
  const store =
    data && typeof data === 'object' && (data as HangarStore).version === HANGAR_VERSION && Array.isArray((data as HangarStore).planes)
      ? (data as HangarStore)
      : null;
  const quarantineValid = store === null || store.quarantined === undefined ||
    Array.isArray(store.quarantined) && store.quarantined.every(q => typeof q === 'string');
  if (!Array.isArray(data) && !store) return {planes: [], rejected: [raw]};
  if (!quarantineValid) return {planes: [], rejected: [raw]};
  const entries: unknown[] = Array.isArray(data)
    ? data // v1 兼容:裸数组
    : [...store!.planes, ...(store!.quarantined ?? [])];
  const planes: CustomPlane[] = [];
  const rejected: string[] = [];
  for (const entry of entries) {
    if (validatePlane(entry)) planes.push(entry);
    else rejected.push(typeof entry === 'string' ? entry : JSON.stringify(entry));
  }
  return {planes, rejected};
}

export function decodeHangar(raw: string | null): CustomPlane[] {
  return decodeHangarDetailed(raw).planes;
}

export function encodeHangar(planes: readonly CustomPlane[], quarantined: readonly string[] = []): string {
  const kept: CustomPlane[] = [];
  const rejected: string[] = [...new Set(quarantined)];
  for (const plane of planes) {
    if (validatePlane(plane)) kept.push(plane);
    else rejected.push(JSON.stringify(plane));
  }
  const store: HangarStore = {version: HANGAR_VERSION, planes: kept, quarantined: rejected};
  return JSON.stringify(store);
}

export function loadHangar(get: (key: string) => string | null = key => localStorage.getItem(key)): CustomPlane[] {
  const current = get(hangarStorageKey);
  return decodeHangar(current ?? get(legacyHangarStorageKey));
}

export function saveHangar(planes: readonly CustomPlane[], set: (key: string, value: string) => void = (key, value) => localStorage.setItem(key, value), quarantined: readonly string[]): boolean {
  try {
    set(hangarStorageKey, encodeHangar(planes, quarantined));
    return true;
  } catch {
    return false;
  }
}

export function upsert(planes: readonly CustomPlane[], plane: CustomPlane): CustomPlane[] {
  if (!validatePlane(plane)) throw new Error('机型数据非法');
  const exists = planes.some(p => p.id === plane.id);
  return exists ? planes.map(p => (p.id === plane.id ? plane : p)) : [...planes, plane];
}

/** 删除仅影响机库索引,不触碰历史飞行记录(成绩引用的是版本 ID)。 */
export function removePlane(planes: readonly CustomPlane[], id: string): CustomPlane[] {
  return planes.filter(p => p.id !== id);
}

export function renamePlane(plane: CustomPlane, name: string, now = new Date().toISOString()): CustomPlane {
  if (!name.trim()) throw new Error('机型名称不能为空');
  return {...plane, name: name.trim(), modifiedAt: now};
}

export function toggleFavorite(plane: CustomPlane): CustomPlane {
  return {...plane, favorite: !plane.favorite};
}

export function markUsed(plane: CustomPlane, now = new Date().toISOString()): CustomPlane {
  return {...plane, lastUsedAt: now};
}

export function listHangar(planes: readonly CustomPlane[], filter: HangarFilter = {}): CustomPlane[] {
  let result = planes.filter(validatePlane);
  const search = filter.search?.trim().toLowerCase();
  if (search) result = result.filter(p => p.name.toLowerCase().includes(search) || p.description.toLowerCase().includes(search));
  switch (filter.category) {
    case 'original': result = result.filter(p => p.origin === 'original'); break;
    case 'derived': result = result.filter(p => p.origin === 'derived'); break;
    case 'favorite': result = result.filter(p => p.favorite); break;
    case 'recent': result = result.filter(p => p.lastUsedAt).sort((a, b) => (b.lastUsedAt ?? '').localeCompare(a.lastUsedAt ?? '')).slice(0, 8); break;
  }
  const sort = filter.sort ?? 'modified';
  return [...result].sort((a, b) => {
    if (sort === 'name') return a.name.localeCompare(b.name, 'zh');
    if (sort === 'created') return b.createdAt.localeCompare(a.createdAt);
    return b.modifiedAt.localeCompare(a.modifiedAt);
  });
}

export type PlaneVersionDiff = {
  from: string;
  to: string;
  paperChanged: boolean;
  materialChanged: boolean;
  gsmChanged: boolean;
  creaseCountDelta: number;
  geometryVersionDelta: number;
  preview: {
    from?: string;
    to?: string;
    fromKey?: string;
    toKey?: string;
    fromVars?: Record<string, string | number>;
    toVars?: Record<string, string | number>;
  };
};

/** 版本序号:由 geometryVersion 与当前保留版本数反推,裁剪后仍稳定。 */
function versionNumber(plane: CustomPlane, version: CustomPlaneVersion): number {
  const index = plane.versions.indexOf(version);
  return plane.geometryVersion - (plane.versions.length - 1 - index);
}

/** 版本对比:只比较几何/材料事实,不声称性能提升。 */
export function compareVersions(plane: CustomPlane, fromId: string, toId: string): PlaneVersionDiff {
  const from = plane.versions.find(v => v.id === fromId);
  const to = plane.versions.find(v => v.id === toId);
  if (!from || !to) throw new Error('版本不存在');
  const fmt = (v: CustomPlaneVersion): {text: string; key?: string; vars?: Record<string, string | number>} => v.preview
    ? {
        text: `质量 ${(v.preview.massKg * 1000).toFixed(2)}g · 翼展 ${(v.preview.spanM * 100).toFixed(1)}cm · SM ${(v.preview.staticMargin * 100).toFixed(1)}%`,
        key: '质量 {mass}g · 翼展 {span}cm · SM {sm}%',
        vars: {
          mass: (v.preview.massKg * 1000).toFixed(2),
          span: (v.preview.spanM * 100).toFixed(1),
          sm: (v.preview.staticMargin * 100).toFixed(1),
        },
      }
    : {text: '无预览数据'};
  const fromPreview = fmt(from), toPreview = fmt(to);
  return {
    from: fromId,
    to: toId,
    paperChanged: from.paper !== to.paper,
    materialChanged: from.grade !== to.grade,
    gsmChanged: from.gsm !== to.gsm,
    creaseCountDelta: to.creases.length - from.creases.length,
    geometryVersionDelta: versionNumber(plane, to) - versionNumber(plane, from),
    preview: {
      from: fromPreview.text,
      to: toPreview.text,
      ...(fromPreview.vars ? {fromKey: fromPreview.key, fromVars: fromPreview.vars} : {}),
      ...(toPreview.vars ? {toKey: toPreview.key, toVars: toPreview.vars} : {}),
    },
  };
}

/** 历史版本与当前版本成绩引用隔离验证:修改当前版本不改写历史 flightIds。 */
export function historicalFlightIds(plane: CustomPlane, versionId: string): string[] {
  const v = plane.versions.find(item => item.id === versionId);
  if (v) return [...v.flightIds];
  const retired = plane.retiredVersions?.find(t => t.id === versionId);
  return retired ? [...retired.flightIds] : [];
}

export {currentVersion, CUSTOM_PLANE_MAX_VERSIONS};
