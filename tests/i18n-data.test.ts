import {afterEach, describe, expect, it} from 'vitest';
import {en} from '../src/i18n/en';
import {enUi} from '../src/i18n/en-ui';
import {enMain} from '../src/i18n/en-main';
import {enData} from '../src/i18n/en-data';
import {setLanguage} from '../src/i18n';
import {achievements} from '../src/game/achievements';
import {careerChallenges} from '../src/game/career';
import {WORLD_RECORDS} from '../src/game/challenge';
import {planes, archives} from '../src/fold/planes';
import {dart} from '../src/fold/planes/dart';
import {suzanne} from '../src/fold/planes/suzanne';
import {mach5} from '../src/fold/planes/mach5';
import {skyKing} from '../src/fold/planes/skyking';
import {zeroFighter} from '../src/fold/planes/zerofighter';
import {nakamura} from '../src/fold/planes/nakamura';
import {blackburn} from '../src/fold/planes/blackburn';
import {DESIGNER_TRIM_NOTES, renderAeroDeepHtml, renderMaterialInfo, renderPlaneDetail, renderRecordsWall} from '../src/ui/templates';
import {renderWorkshop} from '../src/ui/workshop';
import {papers, weightHints} from '../src/paper/papers';
import {grades, GRADE_NOTES} from '../src/paper/material';
import {extract} from '../src/aero/extract';
import {replay} from '../src/fold/engine';
import {simulate} from '../src/aero/integrator';
import {analyzeFlight} from '../src/aero/diagnostics';
import {analyzeTrajectoryPhases} from '../src/aero/polar';

const cjk = /[一-鿿]/;
const sourceStrings: string[] = [];
const collect = (value: unknown): void => {
  if (typeof value === 'string') {
    if (cjk.test(value)) sourceStrings.push(value);
  } else if (Array.isArray(value)) {
    value.forEach(collect);
  } else if (value && typeof value === 'object') {
    Object.values(value).forEach(collect);
  }
};

afterEach(() => setLanguage('zh'));

describe('i18n 数据层完整性', () => {
  it('三份字典无重叠键,英文文案无残留中文且占位符一致', () => {
    const keysOf = (d: Record<string, string>) => new Set(Object.keys(d));
    const ui = keysOf(enUi), main = keysOf(enMain), data = keysOf(enData);
    expect([...ui].filter(k => main.has(k))).toEqual([]);
    expect([...ui].filter(k => data.has(k))).toEqual([]);
    expect([...main].filter(k => data.has(k))).toEqual([]);
    for (const [key, value] of Object.entries(en)) {
      expect(value.trim(), key).not.toBe('');
      expect(cjk.test(value), key).toBe(false);
      expect([...value.matchAll(/\{(\w+)\}/g)].map(m => m[1]).sort(), key)
        .toEqual([...key.matchAll(/\{(\w+)\}/g)].map(m => m[1]).sort());
    }
  });

  it('所有 UI 可达的中文数据文案都已登记英文', () => {
    sourceStrings.length = 0;
    collect(achievements.map(a => [a.i18n?.title?.key ?? a.title, a.i18n?.description?.key ?? a.description]));
    collect(careerChallenges.map(c => [c.title, c.description]));
    collect(Object.values(WORLD_RECORDS).map(r => r.holder));
    collect(Object.values(planes).map(p => [p.name, p.description, p.recommendation.note]));
    collect(archives);
    collect(DESIGNER_TRIM_NOTES);
    collect(papers.map(p => [p.name, p.hint]));
    collect(Object.values(weightHints));
    collect(grades.map(g => [g.name, g.hint, g.usage, g.source]));
    collect(Object.values(GRADE_NOTES));
    for (const program of [dart, suzanne, mach5, skyKing, zeroFighter, nakamura, blackburn]) {
      collect(program.map((s: {title: string; description: string}) => [s.title, s.description]));
    }
    expect(sourceStrings.length).toBeGreaterThan(300);
    const missing = [...new Set(sourceStrings)].filter(s => !(s in en));
    expect(missing, `漏登记 ${missing.length} 条，首条：${missing[0] ?? ''}`).toEqual([]);
  });

  it('诊断/阶段动态文案 key 全部登记', () => {
    const aero = extract(replay(papers[0], mach5.length, mach5), 100);
    const flight = simulate(aero, {angle: 40, speed: 28, wind: 0});
    const diag = analyzeFlight(flight, aero, {angle: 40, speed: 28, wind: 0});
    const phases = analyzeTrajectoryPhases(flight, aero, {angle: 40, speed: 28, wind: 0});
    const keys = [
      diag.verdictKey, diag.comparison?.summaryKey,
      ...diag.events.flatMap(e => [e.detailKey]),
      ...phases.phases.flatMap(p => [p.labelKey, p.summaryKey]),
    ].filter((k): k is string => Boolean(k));
    expect(keys.length).toBeGreaterThan(0);
    for (const key of keys) expect(en[key], key).toBeTruthy();
  });

  it('英文模式下纪录墙/机型/图鉴/纸张/深度分析无中文', () => {
    setLanguage('en');
    const sheet = papers[0];
    const aero = extract(replay(sheet, dart.length, dart), 80);
    const flight = simulate(aero, {angle: 20, speed: 15, wind: 0});
    const html = [
      renderRecordsWall(),
      renderPlaneDetail('dart', 'copy'),
      renderAeroDeepHtml(flight, aero, {angle: 20, speed: 15, wind: 0}, 'dart'),
      renderWorkshop({paper: 0, gsm: 80, grade: 'copy', plane: 'dart', invalidShare: false, invalidDesign: false, draft: null}),
      renderMaterialInfo('copy', 80),
    ].join('\n');
    expect(html).not.toMatch(cjk);
    expect(html).not.toContain('{milestone}');
    expect(html).toContain(en['折出中线']);
  });
});
