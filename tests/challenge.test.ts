import {describe, it, expect} from 'vitest';
import {challengeResult, WORLD_RECORDS, challengeRecordLabels, formatRecord} from '../src/game/challenge';

describe('挑战赛', () => {
  it('距离和滞空分别以 WORLD_RECORDS 里程碑为目标', () => {
    const distanceMilestone = WORLD_RECORDS.distanceMach5Milestone.value;
    const durationMilestone = WORLD_RECORDS.durationZeroFighter.value;
    expect(challengeResult('distance', {distance: distanceMilestone - 0.01, duration: 3}).beaten).toBe(false);
    expect(challengeResult('distance', {distance: 88.05, duration: 3}).beaten).toBe(false);
    expect(challengeResult('distance', {distance: distanceMilestone, duration: 3}).beaten).toBe(true);
    expect(challengeResult('distance', {distance: distanceMilestone, duration: 3}).target).toBe(distanceMilestone);
    expect(challengeResult('duration', {distance: 100, duration: durationMilestone - 0.1}).beaten).toBe(false);
    expect(challengeResult('duration', {distance: 10, duration: durationMilestone}).target).toBe(durationMilestone);
  });

  it('现役世界纪录与里程碑文案同源', () => {
    expect(formatRecord(WORLD_RECORDS.distanceCurrent.value)).toBe('98.43');
    expect(formatRecord(WORLD_RECORDS.durationCurrent.value)).toBe('31.2');
    expect(challengeRecordLabels('distance')).toEqual({
      milestone: WORLD_RECORDS.distanceMach5Milestone.value,
      worldRecord: WORLD_RECORDS.distanceCurrent.value,
      milestoneLabel: '88.31',
      worldRecordLabel: '98.43',
    });
    expect(challengeRecordLabels('duration').milestoneLabel).toBe('29.2');
  });
});
