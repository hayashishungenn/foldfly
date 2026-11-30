/**
 * 成就系统与纪录墙数据聚合(Phase 09)。
 *
 * 设计约定:
 * - 成就是**纯函数**:给定可观察状态快照(AchievementContext)判定解锁,
 *   幂等且与时间无关;不维护独立的事件流存档;
 * - 状态快照来自既有持久化:自由挑战幽灵(每机型×模式)、正式赛 PB(三项目)、
 *   生涯进度;IO 只发生在 collectAchievementContext(UI 层调用);
 * - 所有阈值与历史里程碑口径一致(AERO-AUDIT §3):88.31 m / 29.2 s 为里程碑
 *   参照,98.43 m / 31.2 s 为现役世界纪录,都不作为强制拟合目标。
 */

import {WORLD_RECORDS, formatRecord} from './challenge';
import {careerChallenges, careerProgress, careerStorageKey, type CareerState} from './career';
import {GHOST_VERSION, ghostStorageKey} from './ghost';
import {competitionPbKey} from './competition';
import {designStorageKey} from '../fold/freestyle';
import type {CompetitionEvent} from './competition';
import type {PlaneId} from '../fold/planes';
import {FLIGHT_MODEL_VERSION} from '../aero/integrator';

export type GhostSummary = {distance: number | null; duration: number | null};

export type AchievementContext = {
  /** 每机型最佳(自由挑战,两模式)。 */
  ghosts: Partial<Record<PlaneId, GhostSummary>>;
  competitionPbs: Partial<Record<CompetitionEvent, {score: number; playerName: string}>>;
  career: CareerState | null;
  /** 自由设计台是否保存过设计。 */
  hasDesign: boolean;
};

export type Achievement = {
  id: string;
  title: string;
  description: string;
  /** 动态文案的翻译元数据;key 中的值由 vars 插值,纯逻辑不依赖 i18n。 */
  i18n?: {
    title?: {key: string; vars: Record<string, string | number>};
    description?: {key: string; vars: Record<string, string | number>};
  };
  check: (ctx: AchievementContext) => boolean;
};

const anyGhostDistance = (ctx: AchievementContext, min: number): boolean =>
  Object.values(ctx.ghosts).some(g => (g?.distance ?? 0) >= min);
const anyGhostDuration = (ctx: AchievementContext, min: number): boolean =>
  Object.values(ctx.ghosts).some(g => (g?.duration ?? 0) >= min);

/** 成就定义(全部为纯判定)。 */
export const achievements: readonly Achievement[] = [
  {id: 'first-flight', title: '第一次试飞', description: '完成一次落地并留下个人纪录。', check: ctx => Object.keys(ctx.ghosts).length > 0},
  {id: 'distance-50', title: '五十大关', description: '任一机型飞出 50 m 以上。', check: ctx => anyGhostDistance(ctx, 50)},
  {id: 'distance-69', title: 'Suzanne 之壁', description: `任一机型飞越 ${formatRecord(WORLD_RECORDS.distanceSuzanneMilestone.value)} m——${WORLD_RECORDS.distanceSuzanneMilestone.date.slice(0, 4)} 年距离纪录线。`, i18n: {description: {key: '任一机型飞越 {value} m——{year} 年距离纪录线。', vars: {value: formatRecord(WORLD_RECORDS.distanceSuzanneMilestone.value), year: WORLD_RECORDS.distanceSuzanneMilestone.date.slice(0, 4)}}}, check: ctx => anyGhostDistance(ctx, WORLD_RECORDS.distanceSuzanneMilestone.value)},
  {id: 'distance-88', title: `里程碑 ${formatRecord(WORLD_RECORDS.distanceMach5Milestone.value)} m`, description: `任一机型飞越 ${formatRecord(WORLD_RECORDS.distanceMach5Milestone.value)} m——${WORLD_RECORDS.distanceMach5Milestone.date.slice(0, 4)} 年 Boeing 团队历史里程碑。`, i18n: {title: {key: '里程碑 {value} m', vars: {value: formatRecord(WORLD_RECORDS.distanceMach5Milestone.value)}}, description: {key: '任一机型飞越 {value} m——{year} 年 Boeing 团队历史里程碑。', vars: {value: formatRecord(WORLD_RECORDS.distanceMach5Milestone.value), year: WORLD_RECORDS.distanceMach5Milestone.date.slice(0, 4)}}}, check: ctx => anyGhostDistance(ctx, WORLD_RECORDS.distanceMach5Milestone.value)},
  {id: 'duration-20', title: '廿秒滞空', description: '任一机型滞空 20 s 以上。', check: ctx => anyGhostDuration(ctx, 20)},
  {id: 'duration-29', title: `${formatRecord(WORLD_RECORDS.durationZeroFighter.value)} 秒里程碑`, description: `任一机型滞空 ${formatRecord(WORLD_RECORDS.durationZeroFighter.value)} s 以上——${WORLD_RECORDS.durationZeroFighter.date.slice(0, 4)} 年历史里程碑线。`, i18n: {title: {key: '{value} 秒里程碑', vars: {value: formatRecord(WORLD_RECORDS.durationZeroFighter.value)}}, description: {key: '任一机型滞空 {value} s 以上——{year} 年历史里程碑线。', vars: {value: formatRecord(WORLD_RECORDS.durationZeroFighter.value), year: WORLD_RECORDS.durationZeroFighter.date.slice(0, 4)}}}, check: ctx => anyGhostDuration(ctx, WORLD_RECORDS.durationZeroFighter.value)},
  {id: 'accuracy-heart', title: '靶心之友', description: '正式赛精准赛留下个人最佳(距靶 3 m 内)。', check: ctx => (ctx.competitionPbs.accuracy?.score ?? Infinity) <= 3},
  {id: 'competition-all', title: '三项目全能', description: '距离、滞空、精准三个正式赛项目都有个人最佳。', check: ctx => ['distance', 'duration', 'accuracy'].every(e => Boolean(ctx.competitionPbs[e as CompetitionEvent]))},
  {id: 'career-three', title: '生涯三级跳', description: '完成任意 3 个生涯关卡。', check: ctx => (ctx.career ? careerProgress(ctx.career).done : 0) >= 3},
  {id: 'career-all', title: '殿堂殿堂', description: '完成全部生涯关卡。', check: ctx => (ctx.career ? careerProgress(ctx.career).done : 0) >= careerChallenges.length},
  {id: 'freestyle-designer', title: '自由设计师', description: '在自由设计台保存过一架自己的纸飞机。', check: ctx => ctx.hasDesign},
];

/** 幂等纯判定:同一上下文永远得到同一解锁集合。 */
export function evaluateAchievements(ctx: AchievementContext): Record<string, boolean> {
  const out: Record<string, boolean> = {};
  for (const a of achievements) out[a.id] = a.check(ctx);
  return out;
}

const GHOST_KEY_PREFIX = `foldfly-ghost-v${GHOST_VERSION}-`;
/** 旧飞行模型版本的成绩按设计归档,不跨版本参与成就判定。 */
const CURRENT_AERO_TAG = `-a${FLIGHT_MODEL_VERSION}`;
const COMPETITION_PB_PREFIX = 'foldfly.competition.pb.v1.';

/** 从 localStorage 聚合可观察状态(容错:任何损坏条目跳过)。UI 层调用。 */
export function collectAchievementContext(read: (key: string) => string | null = key => localStorage.getItem(key), keys?: string[]): AchievementContext {
  const ctx: AchievementContext = {ghosts: {}, competitionPbs: {}, career: null, hasDesign: false};
  let keyList: string[] = [];
  if (keys) keyList = keys;
  else {
    try {
      keyList = Object.keys(localStorage);
    } catch {
      keyList = [];
    }
  }
  for (const key of keyList) {
    try {
      const raw = read(key);
      if (!raw) continue;
      if (key.startsWith(GHOST_KEY_PREFIX)) {
        if (!key.endsWith(CURRENT_AERO_TAG)) continue;
        const data = JSON.parse(raw) as {mode?: string; flight?: {distance?: number; duration?: number}};
        if (data.mode !== 'distance' && data.mode !== 'duration') continue;
        // 机型 ID 可含数字(mach5);用导出的键构造校验,避免正则漏配或误配旧签名。
        const planeMatch = key.slice(GHOST_KEY_PREFIX.length).match(/^([a-z0-9]+)-(distance|duration)-/);
        if (!planeMatch || key !== ghostStorageKey(planeMatch[1] as PlaneId, planeMatch[2] as 'distance' | 'duration')) continue;
        if (typeof data.flight?.distance !== 'number' || typeof data.flight?.duration !== 'number') continue;
        const planeId = planeMatch[1] as PlaneId;
        const existing = ctx.ghosts[planeId] ?? {distance: null, duration: null};
        if (data.mode === 'distance') existing.distance = Math.max(existing.distance ?? 0, data.flight.distance);
        else existing.duration = Math.max(existing.duration ?? 0, data.flight.duration);
        ctx.ghosts[planeId] = existing;
      } else if (key.startsWith(COMPETITION_PB_PREFIX)) {
        const event = key.slice(COMPETITION_PB_PREFIX.length) as CompetitionEvent;
        if (competitionPbKey(event) !== key) continue;
        const data = JSON.parse(raw) as {score?: number; playerName?: string; modelVersion?: number};
        if (data.modelVersion === FLIGHT_MODEL_VERSION && typeof data.score === 'number' && Number.isFinite(data.score) && typeof data.playerName === 'string') {
          ctx.competitionPbs[event] = {score: data.score, playerName: data.playerName};
        }
      } else if (key === careerStorageKey) {
        const data = JSON.parse(raw) as CareerState;
        if (data.version === 1 && data.completed && typeof data.completed === 'object') ctx.career = data;
      } else if (key === designStorageKey) {
        ctx.hasDesign = true;
      }
    } catch {
      // 损坏条目跳过
    }
  }
  return ctx;
}
