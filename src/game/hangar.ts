/** 个人机库(Phase 06 / 6.18–6.19):用户机型的本地持久化、检索、分类与版本对比。 */
import {CUSTOM_PLANE_MAX_VERSIONS, currentVersion, validatePlane, type CustomPlane, type CustomPlaneVersion} from './custom-plane';

export const HANGAR_VERSION = 1;
export const hangarStorageKey = `foldfly-hangar-v${HANGAR_VERSION}`;

export type HangarFilter = {
  category?: 'all' | 'original' | 'derived' | 'favorite' | 'recent';
  search?: string;
  sort?: 'modified' | 'created' | 'name';
};

/** 严格消毒:任何非法条目被丢弃,不静默修复数据。 */
export function decodeHangar(raw: string | null): CustomPlane[] {
  if (!raw || raw.length > 4_000_000) return [];
  try {
    const data: unknown = JSON.parse(raw);
    if (!Array.isArray(data)) return [];
    return data.filter(validatePlane);
  } catch {
    return [];
  }
}

export function encodeHangar(planes: readonly CustomPlane[]): string {
  return JSON.stringify(planes.filter(validatePlane));
}

export function loadHangar(get: (key: string) => string | null = key => localStorage.getItem(key)): CustomPlane[] {
  return decodeHangar(get(hangarStorageKey));
}

export function saveHangar(planes: readonly CustomPlane[], set: (key: string, value: string) => void = (key, value) => localStorage.setItem(key, value)): boolean {
  try {
    set(hangarStorageKey, encodeHangar(planes));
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
  preview: {from?: string; to?: string};
};

/** 版本对比:只比较几何/材料事实,不声称性能提升。 */
export function compareVersions(plane: CustomPlane, fromId: string, toId: string): PlaneVersionDiff {
  const from = plane.versions.find(v => v.id === fromId);
  const to = plane.versions.find(v => v.id === toId);
  if (!from || !to) throw new Error('版本不存在');
  const fmt = (v: CustomPlaneVersion) => v.preview
    ? `质量 ${(v.preview.massKg * 1000).toFixed(2)}g · 翼展 ${(v.preview.spanM * 100).toFixed(1)}cm · SM ${(v.preview.staticMargin * 100).toFixed(1)}%`
    : '无预览数据';
  return {
    from: fromId,
    to: toId,
    paperChanged: from.paper !== to.paper,
    materialChanged: from.grade !== to.grade,
    gsmChanged: from.gsm !== to.gsm,
    creaseCountDelta: to.creases.length - from.creases.length,
    geometryVersionDelta: plane.geometryVersion - Math.max(1, plane.versions.indexOf(from) + 1),
    preview: {from: fmt(from), to: fmt(to)},
  };
}

/** 历史版本与当前版本成绩引用隔离验证:修改当前版本不改写历史 flightIds。 */
export function historicalFlightIds(plane: CustomPlane, versionId: string): string[] {
  const v = plane.versions.find(item => item.id === versionId);
  return v ? [...v.flightIds] : [];
}

export {currentVersion, CUSTOM_PLANE_MAX_VERSIONS};
