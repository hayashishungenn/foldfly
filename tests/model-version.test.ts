import {describe, it, expect} from 'vitest';
import {readFileSync} from 'node:fs';
import {FLIGHT_MODEL_VERSION} from '../src/aero/integrator';
import {ghostStorageKey} from '../src/game/ghost';
import {encodeFlight, decodeFlight} from '../src/game/share';
import {encodeCompetitionPb, decodeCompetitionPb} from '../src/game/competition';
import {collectAchievementContext} from '../src/game/achievements';

const doc = (name: string) => readFileSync(new URL(`../${name}`, import.meta.url), 'utf8');

describe('飞行模型版本纪律与文档一致性(新 Phase 07 / G0)', () => {
  it('版本常量已递增到 6', () => {
    expect(FLIGHT_MODEL_VERSION).toBe(6);
  });

  it('README 与阶段文档声明的版本与代码一致', () => {
    expect(doc('README.md')).toContain(`FLIGHT_MODEL_VERSION=${FLIGHT_MODEL_VERSION}`);
    expect(doc('docs/MATERIALS.md')).toContain(`\`FLIGHT_MODEL_VERSION\` 5→${FLIGHT_MODEL_VERSION}`);
    expect(doc('docs/FLIGHT3D-VALIDATION.md')).toContain(`FLIGHT_MODEL_VERSION = ${FLIGHT_MODEL_VERSION}`);
    expect(doc('docs/AERO-VALIDATION.md')).toContain(`当前 FLIGHT_MODEL_VERSION = ${FLIGHT_MODEL_VERSION}`);
    expect(doc('docs/GOVERNANCE.md')).toContain(`当前 = ${FLIGHT_MODEL_VERSION}`);
  });

  it('幽灵键/分享链接/PB 使用当前版本,旧分享仍可读但旧 PB 被归档', () => {
    expect(ghostStorageKey('dart', 'distance')).toMatch(/-a6$/);
    const hash = encodeFlight({version: 1, plane: 'dart', paper: 'a4', gsm: 80, angle: 20, speed: 15, wind: 0, step: 6});
    expect(decodeFlight(hash)?.modelVersion).toBe(FLIGHT_MODEL_VERSION);
    const base = {
      event: 'distance' as const, score: 10, playerName: '选手', plane: 'dart' as const,
      paper: 'a4' as const, gsm: 80 as const, seed: 1, recordedAt: '',
    };
    expect(decodeCompetitionPb(encodeCompetitionPb({...base, modelVersion: FLIGHT_MODEL_VERSION}), 'distance')?.score).toBe(10);
    expect(decodeCompetitionPb(encodeCompetitionPb({...base, modelVersion: 5}), 'distance')).toBeNull();
  });

  it('旧版本成绩不跨版本计入成就', () => {
    const oldKey = `foldfly-ghost-v4-dart-distance-sig-f5-a5`;
    const currentKey = `foldfly-ghost-v4-dart-distance-sig-f5-a${FLIGHT_MODEL_VERSION}`;
    const flight = {version: 4, mode: 'distance', flight: {samples: [], distance: 30, duration: 3, height: 2, landed: true}};
    const store: Record<string, string> = {
      [oldKey]: JSON.stringify({...flight, flight: {...flight.flight, distance: 90}}),
      [currentKey]: JSON.stringify(flight),
      'foldfly.competition.pb.v1.distance': JSON.stringify({event: 'distance', score: 50, playerName: '旧纪录', plane: 'dart', paper: 'a4', gsm: 80, seed: 1, modelVersion: 5, recordedAt: ''}),
    };
    const ctx = collectAchievementContext(key => store[key] ?? null, Object.keys(store));
    expect(ctx.ghosts.dart?.distance).toBe(30);
    expect(ctx.competitionPbs.distance).toBeUndefined();
  });
});
