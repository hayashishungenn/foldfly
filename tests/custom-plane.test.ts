import {describe, it, expect} from 'vitest';
import {papers} from '../src/paper/papers';
import {DEFAULT_TRIM} from '../src/paper/trim';
import {FOLD_ENGINE_VERSION} from '../src/fold/engine';
import {
  createPlane, revisePlane, currentVersion, exportPlane, importPlane, validatePlane,
  attachFlightReference, allFlightIds, CUSTOM_PLANE_FORMAT_VERSION,
} from '../src/game/custom-plane';
import {
  decodeHangar, decodeHangarDetailed, encodeHangar, upsert, removePlane, renamePlane, toggleFavorite, markUsed,
  listHangar, compareVersions, historicalFlightIds, hangarStorageKey, legacyHangarStorageKey, saveHangar,
} from '../src/game/hangar';

const creases = [{a: [0.5, 0] as [number, number], b: [0.5, 1] as [number, number], kind: 'valley' as const, layer: 'all' as const}];
const base = () => createPlane({
  name: '我的滑翔机', description: '从 A4 开始',
  paper: 'a4', gsm: 80, grade: 'copy', creases, trim: DEFAULT_TRIM,
  now: '2026-11-27T00:00:00Z',
});

describe('自定义机型格式(6.16–6.17)', () => {
  it('包含全部必要字段,初版几何版本=1 且格式带版本', () => {
    const p = base();
    expect(validatePlane(p)).toBe(true);
    expect(p.formatVersion).toBe(CUSTOM_PLANE_FORMAT_VERSION);
    expect(p.geometryVersion).toBe(1);
    expect(p.versions).toHaveLength(1);
    expect(currentVersion(p).paper).toBe('a4');
    expect(p.createdAt).toBe('2026-11-27T00:00:00Z');
  });

  it('导出/导入往返一致;非法 JSON、版本不兼容、过大文件返回明确原因', () => {
    const p = base();
    expect(importPlane(exportPlane(p))).toEqual({ok: true, plane: p});
    expect(importPlane('not json').ok).toBe(false);
    expect(importPlane('{}')).toBeDefined();
    const wrong = JSON.stringify({...p, formatVersion: 99});
    const result = importPlane(wrong);
    expect(result.ok).toBe(false);
    if (!result.ok) expect(result.reason).toContain('版本不兼容');
    expect(importPlane('x'.repeat(200001)).ok).toBe(false);
  });

  it('导入拒绝非法折痕/材质/调校,且不会执行文件中的脚本字符串', () => {
    const p = base();
    const badVersion = (patch: Record<string, unknown>) => ({versions: [Object.assign({}, p.versions[0], patch)]});
    for (const patch of [
      badVersion({creases: [{a: [2, 0], b: [0, 1], kind: 'valley', layer: 'all'}]}),
      badVersion({grade: 'unobtainium'}),
      badVersion({trim: {...DEFAULT_TRIM, dihedralLeft: 500}}),
      {name: '<img src=x onerror=alert(1)>'}, // 名称本身合法字符串,由 UI 转义显示;JSON.parse 不执行
    ]) {
      const raw = JSON.stringify({...p, ...patch});
      if ('name' in patch) {
        expect(importPlane(raw).ok).toBe(true); // 数据合法,渲染层负责转义
        expect(exportPlane(base())).not.toContain('onerror');
      } else {
        expect(importPlane(raw).ok).toBe(false);
      }
    }
  });

  it('修改始终新增版本,不覆盖历史;成绩引用绑定当时版本', () => {
    const p0 = base();
    const p1 = revisePlane(p0, {grade: 'news', gsm: 70, creases: []}, '2026-11-27T01:00:00Z');
    expect(p1.versions).toHaveLength(2);
    expect(p1.geometryVersion).toBe(2);
    expect(p0.versions).toHaveLength(1); // 原对象不可变
    expect(currentVersion(p1).grade).toBe('news');
    const linked = attachFlightReference(p1, p0.currentVersionId, 'flight-old');
    expect(historicalFlightIds(linked, p0.currentVersionId)).toEqual(['flight-old']);
    expect(historicalFlightIds(linked, p1.currentVersionId)).toEqual([]);
    const p2 = revisePlane(linked, {grade: 'copy'});
    expect(historicalFlightIds(p2, p0.currentVersionId)).toEqual(['flight-old']);
  });
});

describe('个人机库(6.18–6.19)', () => {
  it('保存/检索/收藏/最近使用/排序/删除,非法条目被丢弃', () => {
    let hangar: ReturnType<typeof base>[] = [];
    const p1 = base();
    const p2 = revisePlane(p1, {creases: []}, '2026-11-27T02:00:00Z');
    hangar = upsert(hangar, p1);
    hangar = upsert(hangar, p2);
    expect(hangar).toHaveLength(1); // 同一 ID 更新
    expect(hangar[0].versions).toHaveLength(2);
    hangar = upsert(hangar, {...p1, id: 'cp-other', name: '另一架', favorite: true});
    expect(listHangar(hangar, {search: '另一'})).toHaveLength(1);
    expect(listHangar(hangar, {category: 'favorite'})).toHaveLength(1);
    expect(listHangar(hangar, {sort: 'name'}).map(p => p.name)).toEqual(['另一架', '我的滑翔机']);
    expect(listHangar(hangar, {category: 'recent'})).toHaveLength(0);
    hangar = hangar.map(p => markUsed(p));
    expect(listHangar(hangar, {category: 'recent'})).toHaveLength(2);
    expect(removePlane(hangar, 'cp-other')).toHaveLength(1);
    const raw = encodeHangar([...hangar, {id: 'bad'} as never]);
    expect(decodeHangar(raw)).toHaveLength(2);
    expect(decodeHangar('bad json')).toEqual([]);
    expect(hangarStorageKey).toContain('v2');
  });

  it('版本对比显示事实差异,不宣称成绩提升', () => {
    const p0 = base();
    const p1 = revisePlane(p0, {gsm: 100, grade: 'news', creases: []});
    const diff = compareVersions(p1, p0.currentVersionId, p1.currentVersionId);
    expect(diff.gsmChanged).toBe(true);
    expect(diff.materialChanged).toBe(true);
    expect(diff.creaseCountDelta).toBe(-1);
    expect(diff.preview.from).toContain('无预览数据');
    expect(() => compareVersions(p1, 'nope', p1.currentVersionId)).toThrow();
  });

  it('重命名与收藏不改变历史版本', () => {
    const p = base();
    const renamed = renamePlane(p, '新名字');
    expect(renamed.name).toBe('新名字');
    expect(renamed.versions).toEqual(p.versions);
    expect(toggleFavorite(renamed).favorite).toBe(true);
    expect(() => renamePlane(p, '  ')).toThrow();
  });
});

describe('机库版本迁移与数据安全(新 Phase 07 / G2)', () => {
  it('已知旧引擎版本导入后迁移并记录来源,未知版本被拒绝', () => {
    const p = base();
    const legacy = {...p, versions: [{...p.versions[0], foldEngineVersion: 4}]};
    const res = importPlane(JSON.stringify(legacy));
    expect(res.ok).toBe(true);
    if (res.ok) {
      expect(res.plane.versions[0].foldEngineVersion).toBe(FOLD_ENGINE_VERSION);
      expect(res.plane.versions[0].migratedFrom?.foldEngineVersion).toBe(4);
      expect(validatePlane(res.plane)).toBe(true);
    }
    const future = {...p, versions: [{...p.versions[0], foldEngineVersion: 99}]};
    expect(importPlane(JSON.stringify(future)).ok).toBe(false);
  });

  it('超出 30 版本裁剪时保留墓碑,历史成绩引用仍可查', () => {
    let p = base();
    const firstId = p.currentVersionId;
    p = attachFlightReference(p, firstId, 'flight-old');
    for (let i = 0; i < 30; i++) {
      p = revisePlane(p, {gsm: i % 2 ? 70 : 80}, new Date(Date.UTC(2026, 0, 1 + i)).toISOString());
    }
    expect(p.versions).toHaveLength(30);
    expect(p.versions.some(v => v.id === firstId)).toBe(false);
    expect(historicalFlightIds(p, firstId)).toEqual(['flight-old']);
    expect(allFlightIds(p)).toContain('flight-old');
    const diff = compareVersions(p, p.versions[0].id, p.currentVersionId);
    expect(diff.geometryVersionDelta).toBe(29);
  });

  it('非法条目进入隔离区而不被静默覆盖,旧 v1 裸数组存档仍可读', () => {
    const p = base();
    const raw = encodeHangar([p, {id: 'bad'} as never], ['unparseable']);
    const detailed = decodeHangarDetailed(raw);
    expect(detailed.planes).toHaveLength(1);
    expect(detailed.rejected).toContain('unparseable');
    expect(detailed.rejected.some(s => s.includes('bad'))).toBe(true);
    expect(decodeHangar(JSON.stringify([p, {id: 'bad'}]))).toHaveLength(1);
    expect(decodeHangarDetailed('{').rejected).toContain('{');
    expect(decodeHangarDetailed('{"version":9,"planes":[]}').rejected).toContain('{"version":9,"planes":[]}');
    expect(decodeHangarDetailed('x'.repeat(4_000_001)).rejected[0]).toHaveLength(4_000_001);
    const badQuarantine = '{"version":2,"planes":[],"quarantined":"bad"}';
    expect(decodeHangarDetailed(badQuarantine).rejected).toContain(badQuarantine);
    const quarantineRaw = JSON.stringify({version: 2, planes: [], quarantined: ['broken']});
    const roundTrip = decodeHangarDetailed(encodeHangar([], decodeHangarDetailed(quarantineRaw).rejected));
    expect(roundTrip.rejected).toContain('broken');
    const store = new Map<string, string>();
    expect(saveHangar([], (key, value) => { store.set(key, value); }, ['kept'])).toBe(true);
    expect(decodeHangarDetailed(store.get(hangarStorageKey) ?? null).rejected).toContain('kept');
    expect(legacyHangarStorageKey).toContain('v1');
  });

  it('机库 trim 使用权威边界,不接受物理层会抛错的数值', () => {
    const p = base();
    for (const trim of [
      {...DEFAULT_TRIM, dihedralLeft: 45},
      {...DEFAULT_TRIM, trailingEdge: 45},
      {...DEFAULT_TRIM, winglet: Number.NaN},
    ]) {
      const raw = JSON.stringify({...p, versions: [{...p.versions[0], trim}]});
      expect(importPlane(raw).ok).toBe(false);
    }
    expect(importPlane(JSON.stringify({...p, versions: [{...p.versions[0], trim: {...DEFAULT_TRIM, winglet: 90}}]}))).toMatchObject({ok: true});
  });
});
