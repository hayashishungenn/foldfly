export type Challenge = 'distance' | 'duration';

export const WORLD_RECORDS = {
  distanceCurrent: {value: 98.43, date: '2025-12-28', holder: '刘立文及团队'},
  distanceMach5Milestone: {value: 88.31, date: '2022-12', holder: 'Boeing Mach 5 团队'},
  distanceSuzanneMilestone: {value: 69.14, date: '2012-02', holder: 'John Collins / Joe Ayoob'},
  durationCurrent: {value: 31.2, date: '2026-02', holder: 'Rao Chongyi 等团队'},
  durationZeroFighter: {value: 29.2, date: '2010-12', holder: '户田拓夫（Zero Fighter）'},
  durationSkyKing: {value: 27.9, date: '2009-04', holder: '户田拓夫（Sky King）'},
} as const;

export type RecordKey = keyof typeof WORLD_RECORDS;

/** UI/成就/生涯共用的挑战里程碑与世界纪录口径;校准锚点在 aero/calibrate.ts 中另属物理拟合。 */
export const CHALLENGE_MILESTONE: Record<Challenge, RecordKey> = {
  distance: 'distanceMach5Milestone',
  duration: 'durationZeroFighter',
};
export const CHALLENGE_WORLD_RECORD: Record<Challenge, RecordKey> = {
  distance: 'distanceCurrent',
  duration: 'durationCurrent',
};

/** 去掉无意义的尾零:88.31 / 29.2 / 98.43 / 31.2。 */
export function formatRecord(v: number): string {
  return v.toFixed(2).replace(/\.?0+$/, '');
}

export function challengeRecordLabels(mode: Challenge) {
  const milestone = WORLD_RECORDS[CHALLENGE_MILESTONE[mode]].value;
  const worldRecord = WORLD_RECORDS[CHALLENGE_WORLD_RECORD[mode]].value;
  return {milestone, worldRecord, milestoneLabel: formatRecord(milestone), worldRecordLabel: formatRecord(worldRecord)};
}

export function challengeResult(mode: Challenge, flight: {distance: number; duration: number}) {
  const target = WORLD_RECORDS[CHALLENGE_MILESTONE[mode]].value;
  const worldRecord = WORLD_RECORDS[CHALLENGE_WORLD_RECORD[mode]].value;
  const value = mode === 'distance' ? flight.distance : flight.duration;
  return {
    target,
    worldRecord,
    value,
    beaten: value >= target,
    worldRecordBeaten: value >= worldRecord,
    unit: mode === 'distance' ? 'm' : 's',
  };
}
