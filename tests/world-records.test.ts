import {describe, it, expect} from 'vitest';
import {readFileSync} from 'node:fs';
import {
  WORLD_RECORDS,
  challengeResult,
  challengeRecordLabels,
  formatRecord,
} from '../src/game/challenge';
import {achievements} from '../src/game/achievements';
import {careerChallengeById, careerGoalText} from '../src/game/career';

const read = (path: string) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8');

describe('里程碑常量统一', () => {
  it('冻结六个史实数值', () => {
    expect(Object.fromEntries(Object.entries(WORLD_RECORDS).map(([k, v]) => [k, v.value]))).toEqual({
      distanceCurrent: 98.43,
      distanceMach5Milestone: 88.31,
      distanceSuzanneMilestone: 69.14,
      durationCurrent: 31.2,
      durationZeroFighter: 29.2,
      durationSkyKing: 27.9,
    });
  });

  it('88.05 m 在挑战结算与成就判定中一致地未达标', () => {
    const milestone = WORLD_RECORDS.distanceMach5Milestone.value;
    expect(challengeResult('distance', {distance: 88.05, duration: 1}).beaten).toBe(false);
    expect(challengeResult('distance', {distance: milestone - 0.01, duration: 1}).beaten).toBe(false);
    expect(challengeResult('distance', {distance: milestone, duration: 1}).beaten).toBe(true);
    expect(challengeResult('distance', {distance: WORLD_RECORDS.distanceCurrent.value, duration: 1}).worldRecordBeaten).toBe(true);
    const durationCheck = achievements.find(a => a.id === 'duration-29')!.check;
    const check = achievements.find(a => a.id === 'distance-88')!.check;
    const ghosts = (distance: number, duration: number) => ({
      ghosts: {mach5: {distance, duration}}, competitionPbs: {}, career: null, hasDesign: false,
    });
    expect(check(ghosts(88.05, 1))).toBe(false);
    expect(check(ghosts(milestone, 1))).toBe(true);
    expect(durationCheck(ghosts(0, WORLD_RECORDS.durationZeroFighter.value - 0.1))).toBe(false);
    expect(durationCheck(ghosts(0, WORLD_RECORDS.durationZeroFighter.value))).toBe(true);
  });

  it('生涯目标文案引用 WORLD_RECORDS,不改变训练目标', () => {
    const c = careerChallengeById('mach5-penetration')!;
    expect(c.target).toBe(75);
    expect(careerGoalText(c)).toContain(formatRecord(WORLD_RECORDS.distanceMach5Milestone.value));
    expect(careerGoalText(c)).toContain('≥ 75');
    expect(careerGoalText(careerChallengeById('accuracy-warmup')!)).toBe('≤ 3 m(距靶)');
  });

  it('判定/展示源码中不再硬编码史实数值', () => {
    for (const path of ['src/main.ts', 'src/render/flight2d.ts', 'src/game/achievements.ts', 'src/game/career.ts']) {
      const code = read(path)
        .replace(/\/\*[\s\S]*?\*\//g, '')
        .replace(/\/\/.*/g, '')
        .replace(/'[^'\n]*'|`[^`\n]*`/g, '');
      expect(code.match(/(?<![\d.])(88(?:\.3|\.05|\.31)?|98\.4|69\.14|29\.2|31\.2|27\.9)(?![\d])/g) ?? [], path).toEqual([]);
    }
    expect(challengeRecordLabels('distance').worldRecordLabel).toBe('98.43');
  });
});
