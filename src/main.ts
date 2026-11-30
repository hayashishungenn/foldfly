import {DESIGN_COLORS} from './ui/theme';
import {t, tMeta, tWith} from './i18n';
import {encodeFlight, decodeFlight, matchesSharedResult, resultForShare, type SharedResult} from './game/share';
import {playback, airSpeedAt} from './game/playback';
import {
  createWorkshopHistory, decodeWorkshopDraft, encodeWorkshopDraft, foldDraftKey,
  snapshotAdjustments, snapshotAt, snapshotQuality, type FoldEdit, type WorkshopDraft,
} from './game/fold-draft';
import {Sound} from './audio/sound';
import {challengeRecordLabels, challengeResult, type Challenge} from './game/challenge';
import {bestFlight, decodeGhost, encodeGhost, ghostStorageKey, GHOST_VERSION} from './game/ghost';
import {mapDragToThrow, type CanvasPoint, type DragThrowResult} from './game/throw-control';
import {accuracyMiss, accuracyTargetFromSeed} from './game/accuracy';
import {
  careerChallenges,
  careerChallengeById,
  createCareerState,
  decodeCareer,
  encodeCareer,
  completeChallenge,
  isChallengeMet,
  isChallengeUnlocked,
  careerProgress,
  careerGoalI18n,
  careerStorageKey,
  migrateCareer,
  type CareerChallenge,
  type CareerState,
} from './game/career';
import {
  abortCompetitionMatch,
  competitionPbKey,
  computeStandings,
  createCompetitionMatch,
  isLowerBetter,
  currentTurn,
  decodeCompetitionPb,
  encodeCompetitionPb,
  generateRoundWinds,
  recordCompetitionThrow,
  type CompetitionEvent,
  type CompetitionMatch,
  type CompetitionPersonalBest,
  type CompetitionPlayer,
  type ThrowRecord,
} from './game/competition';
import {escapeHtml} from './ui/safe';
import {getLanguage, LANG_STORAGE_KEY, onLanguageChange, setLanguage, toggleLanguage} from './i18n';
import {slider, renderRecordsWall, renderAeroDeepHtml, formatSigned} from './ui/templates';
import {flightView, type FlightViewContext, type FlightViewResult} from './ui/flight-view';
import {populatePlaneDetail, renderWorkshop} from './ui/workshop';
import './style.css';
import {papers, weights} from './paper/papers';
import {grades, materialProfile, paperGrade, isPaperGradeId, type PaperGradeId} from './paper/material';
import {trimAero, DEFAULT_TRIM, TRIM_LIMITS, validateTrim, type TrimConfig} from './paper/trim';
import {adjustProgram, offsetFromMiss, type FoldAdjustments} from './fold/adjustments';
import {wingSideAnalysis} from './paper/analysis';
import {structuralStiffness} from './paper/stack';
import {foldStackStats} from './fold/crease-pattern';
import {planes, archives, type PlaneId} from './fold/planes';
import {replay, FOLD_ENGINE_VERSION} from './fold/engine';
import {
  buildDesign,
  decodeDesign,
  decodeDesignChecked,
  designStorageKey,
  designToSteps,
  encodeDesign,
  FREESTYLE_PLANE_ID,
  validateCrease,
  type FreestyleDesign,
} from './fold/freestyle';
import {
  evaluateDrag,
  foldAccuracy,
  isGrabHit,
  nextCursor,
  pushHistory,
  redoHistory,
  resolveInteractiveTarget,
  undoHistory,
  type DragStatus,
  type FoldCursor,
} from './fold/interact';
import {extract, aeroMetrics, type Aero} from './aero/extract';
import {snapPoint, guidedCrease, validateDrawCrease, DEFAULT_SNAP, type SnapTarget} from './fold/snap';
import {checkFlightReady} from './fold/flight-check';
import {makeInstance, checkFoldCompatibility} from './paper/instance';
import {createPlane, revisePlane, importPlane, exportPlane, currentVersion, type CustomPlane} from './game/custom-plane';
import {
  saveHangar, upsert, removePlane, toggleFavorite, markUsed,
  listHangar, compareVersions, decodeHangarDetailed, hangarStorageKey, legacyHangarStorageKey,
} from './game/hangar';
import {analyzeFlight} from './aero/diagnostics';
import {simulate, FLIGHT_MODEL_VERSION, type Flight, type SimulationOptions} from './aero/integrator';
import {foldViewport, renderFoldCanvas, type FoldViewMode} from './render/fold2d';
import {
  flightLaunchAnchor,
  renderComparisonCanvas,
  renderFlightCanvas,
  type ComparisonFlightEntry,
} from './render/flight2d';
type Flight3DModule = typeof import('./render/flight3d');
/** 三维视图模块按需加载(代码分割):three 只在首次开启三维视图时下载。 */
let flight3dModule: Flight3DModule | null = null;

const app = document.querySelector<HTMLDivElement>('#app')!;
document.documentElement.lang = getLanguage();
document.title = t('一纸冲天 FoldFly');
/** 动画中切语言只更新标题;rAF 完成出口统一补一次 render,避免取消唯一复位回调。 */
let deferredLanguageRender = false;
/** storage 事件在折叠动画中只置标志,由 completeFoldAnimation/gotoStage 统一补渲染。 */
let storageRenderPending = false;
onLanguageChange(() => {
  document.title = t('一纸冲天 FoldFly');
  if (animating) {
    deferredLanguageRender = true;
    return;
  }
  render();
});
const sound = new Sound();
let landingSoundPlayed = false;
let celebrated = false;
let paper = 0;
let gsm: (typeof weights)[number] = 80;
let grade: PaperGradeId = 'copy';
// Phase 04:调校与折痕误差(真实几何输入,非成绩乘数)
let trim: TrimConfig = {...DEFAULT_TRIM};
let creaseAdjustments: FoldAdjustments = {};
let step = 0;
let foldHistory = createWorkshopHistory();
let workshopDraft: WorkshopDraft | null = null;
let workshopDraftSaved = true;
try {
  workshopDraft = decodeWorkshopDraft(localStorage.getItem(foldDraftKey));
} catch {
  workshopDraftSaved = false;
}
let sharedFoldQuality: number | undefined;
let manualFoldMode = true;
let foldHint = false;
let dragStatus: DragStatus = 'idle';
let dragProgress = 0;
let stage: Stage = 'paper';
let foldViewMode: FoldViewMode = 'folded';
let auto = false;
let autoTimer: number | undefined;
let animating = false;
let flight: Flight | null = null;
let previousFlight: Flight | null = null;
/** 飞行页上下文由 render() 重建;动态量(paused/rate/frame)在调用 flightView 时传入。 */
let flightViewContext: FlightViewContext | null = null;
let careerResultNote = '';
let showForces = false;
let topView = false;
let use3D = false;
let view3d: {canvas: HTMLCanvasElement; ctrl: import('./render/flight3d').Flight3DController} | null = null;
/** 当前折叠完成态的 3D 观察面片(米制);仅渲染消费。 */
let lastViewFaces: {x: number; y: number; z: number}[][] | null = null;
/** 精准赛靶线距离(仅渲染展示);由飞行场渲染更新。 */
let accuracyTargetDisplay: number | undefined = undefined;

/**
 * 单次投掷配置快照(治理 1.4):预演、实际飞行、诊断、声音与成绩提交
 * 必须共享同一份不可变配置。构建器在调用时刻读取权威模块状态,
 * 而非渲染期的闭包常量(修复 C-02:滑块改变后仍用旧 activeWind)。
 */
type ThrowConfig = Readonly<{
  planeId: PlaneId | typeof FREESTYLE_PLANE_ID;
  paperId: string;
  gsm: number;
  grade: PaperGradeId;
  angle: number;
  speed: number;
  wind: number;
  crosswind: number;
  foldQuality: number;
  foldEngineVersion: number;
  flightModelVersion: number;
}>;
let showPolar = false;
let followCamera = true;
let flightPaused = false;
let pausedElapsed = 0;
let chargeState: {anchor: CanvasPoint; pointer: CanvasPoint; result: DragThrowResult} | null = null;
/** 回放倍率;e2e 可经 sessionStorage('fly-rate') 提速(1–50),正常用户恒为 1。 */
const E2E_PLAYBACK_RATE = (() => {
  try {
    const saved = Number(sessionStorage.getItem('fly-rate'));
    return Number.isFinite(saved) && saved >= 1 && saved <= 50 ? saved : 1;
  } catch {
    return 1;
  }
})();
let playbackRate = E2E_PLAYBACK_RATE;
let playStart = 0;
let animation = 0;
let angle = 20;
let speed = 15;
let wind = 0;
let crosswind = 0;
let challenge: Challenge = 'distance';
let plane: PlaneId = 'dart';

// 自由设计台(Phase 03):折痕画布状态与待试飞的自由设计
let design: FreestyleDesign | null = null;
let designPending: {x: number; y: number} | null = null;
let designSnap: SnapTarget | null = null;
let snapEnabled = true;
let paperWarning = '';

// 个人机库(新 Phase 07 / G3b)
let hangarPlanes: CustomPlane[] | null = null;
let hangarQuarantined: string[] = [];
let hangarCorrupt = false;
/** 删除标记:合并跨标签写入时避免复活刚被本标签删掉的机型。 */
const hangarDeletedIds = new Set<string>();
let hangarOpen = false;
let hangarSearch = '';
let hangarSelectedId: string | null = null;
let hangarMessage = '';
let hangarJsonDraft = '';
let designKind: 'valley' | 'mountain' = 'valley';
let designLayer: 'all' | 'top' = 'all';
let designOpen = false;
let designError = '';
let flightDesign: FreestyleDesign | null = null;
// 单人生涯(Phase 08):本地存档 + 进行中的关卡
let careerState: CareerState = createCareerState();
let careerActive: CareerChallenge | null = null;
let careerNeedsReset = false;
let careerEvaluated = false;
/** 治理 1.7:存档写入失败必须可见,不能让玩家误以为进度已持久化。 */
let careerSaveFailed = false;

// Official local competition state (independent from free experiment mode)
let flightMode: 'free' | 'competition' = 'free';
let compEvent: CompetitionEvent = 'distance';
let compPlayerCount: 1 | 2 | 3 | 4 = 1;
let compSeed = 20261126;
let compSetupPlayers: CompetitionPlayer[] = [
  {id: 'p1', name: t('选手 {index}', {index: 1}), plane: 'dart'},
  {id: 'p2', name: t('选手 {index}', {index: 2}), plane: 'suzanne'},
  {id: 'p3', name: t('选手 {index}', {index: 3}), plane: 'mach5'},
  {id: 'p4', name: t('选手 {index}', {index: 4}), plane: 'skyking'},
];
let activeMatch: CompetitionMatch | null = null;
let compLastRecord: ThrowRecord | null = null;
let compThrowRecorded = false;
let compThrowFlights = new Map<string, Flight>();
let compNewPb = false;

function loadCompetitionPb(event: CompetitionEvent): CompetitionPersonalBest | null {
  try {
    return decodeCompetitionPb(localStorage.getItem(competitionPbKey(event)), event);
  } catch {
    return null;
  }
}

function saveCompetitionPbIfBetter(match: CompetitionMatch): boolean {
  const standings = computeStandings(match);
  const top = standings[0];
  if (!top || top.bestScore === null || !top.bestThrow) return false;
  const existing = loadCompetitionPb(match.event);
  if (existing) {
    // 精准赛低分优,其余项目高分优;同分不刷新
    const better = isLowerBetter(match.event) ? top.bestScore < existing.score : top.bestScore > existing.score;
    if (!better) return false;
  }
  const pb: CompetitionPersonalBest = {
    event: match.event,
    score: top.bestScore,
    playerName: top.player.name,
    plane: top.player.plane,
    paper: match.paper,
    gsm: match.gsm,
    ...(match.grade !== undefined ? {grade: match.grade} : {}),
    seed: match.seed,
    modelVersion: FLIGHT_MODEL_VERSION,
    recordedAt: new Date().toISOString(),
  };
  try {
    localStorage.setItem(competitionPbKey(match.event), encodeCompetitionPb(pb));
    return true;
  } catch {
    return false;
  }
}

/**
 * 飞行会话统一出口:生涯/自由设计/正式赛共用这四个互斥标志。
 * `keepCompetitionMatch` 仅用于"中途退赛"——保留已中止的比赛对象让配置页继续显示。
 */
function clearFlightSession(options: {keepCompetitionMatch?: boolean} = {}) {
  careerActive = null;
  flightDesign = null;
  if (!options.keepCompetitionMatch) {
    activeMatch = null;
    flightMode = 'free';
  }
  flight = null;
  previousFlight = null;
  careerEvaluated = false;
  compThrowRecorded = false;
  compLastRecord = null;
  compThrowFlights.clear();
  landingSoundPlayed = false;
  celebrated = false;
  careerResultNote = '';
  flightViewContext = null;
}

/** 折叠动画完成出口:语言切换若发生在动画中,在此补渲染。 */
function completeFoldAnimation() {
  animating = false;
  deferredLanguageRender = false;
  storageRenderPending = false;
  render();
}

/** 游戏阶段(治理 1.8):进入条件与出口清理集中于此,禁止散落赋值。 */
type Stage = 'paper' | 'fold' | 'design' | 'career' | 'flight' | 'settlement';
function gotoStage(next: Stage) {
  // 结算页必须保留 activeMatch 与投掷缓存;其它阶段一律清空会话标志。
  if (next !== 'settlement') clearFlightSession();
  deferredLanguageRender = false;
  storageRenderPending = false;
  // 统一出口清理:终止动画链与风声,复位瞬态交互状态
  cancelAnimationFrame(animation);
  clearTimeout(autoTimer);
  auto = false;
  animating = false;
  flightPaused = false;
  pausedElapsed = 0;
  chargeState = null;
  designSnap = null;
  sound.wind(0);
  if (next !== 'flight') {
    view3d?.ctrl.dispose();
    view3d = null;
  }
  stage = next;
}

const currentPlane = () => planes[plane];
const currentFoldProgram = () => adjustProgram(currentPlane().steps, snapshotAdjustments(foldHistory.cursor));

function saveWorkshopProgress() {
  workshopDraft = {paper: papers[paper].id, gsm, grade, plane, angle, speed, challenge, manualMode: manualFoldMode, history: foldHistory};
  try {
    localStorage.setItem(foldDraftKey, encodeWorkshopDraft(workshopDraft));
    workshopDraftSaved = true;
  } catch {
    workshopDraftSaved = false;
  }
}

function commitWorkshopFold(next: FoldCursor, edit?: FoldEdit) {
  let snapshot = snapshotAt(foldHistory.cursor, next, edit);
  if (edit?.offset) {
    try {
      const program = adjustProgram(currentPlane().steps, snapshotAdjustments(snapshot));
      replay(papers[paper], program.length, program);
    } catch {
      // A valid drag can still produce an offset that conflicts with a later fold.
      snapshot = snapshotAt(foldHistory.cursor, next, {score: edit.score});
    }
  }
  foldHistory = pushHistory(foldHistory, snapshot);
  saveWorkshopProgress();
}

function enterFolding(draft?: WorkshopDraft) {
  // 纸张×机型兼容性在开始折叠前预检,而不是折完才发现几何无效。
  const compatSheet = draft ? papers.findIndex(sheet => sheet.id === draft.paper) : paper;
  const compat = checkFoldCompatibility(
    makeInstance(papers[Math.max(0, compatSheet)].id, draft?.grade ?? grade, draft?.gsm ?? gsm),
    planes[draft?.plane ?? plane].steps,
  );
  if (!compat.ok) {
    paperWarning = t(compat.reason ?? t('该纸张无法完成此折序'));
    gotoStage('paper');
    render();
    return;
  }
  paperWarning = '';
  gotoStage('fold');
  if (location.hash.startsWith('#flight=') || location.hash.startsWith('#design=')) {
    history.replaceState(null, '', location.pathname + location.search);
  }
  if (draft) {
    paper = papers.findIndex(sheet => sheet.id === draft.paper);
    ({gsm, grade, plane, angle, speed, challenge} = draft);
    manualFoldMode = draft.manualMode;
  }
  flightMode = 'free';
  flightDesign = null;
  flight = null;
  previousFlight = null;
  sharedResult = undefined;
  legacyMessage = '';
  sharedFoldQuality = undefined;
  creaseAdjustments = {};
  trim = {...DEFAULT_TRIM};
  foldHistory = draft?.history ?? createWorkshopHistory();
  foldHint = false;
  dragStatus = 'idle';
  dragProgress = 0;
  foldViewMode = 'folded';
  saveWorkshopProgress();
  render();
}
/** v4 模拟选项:材质定形通道 + 折痕质量通道(正式比赛用预设折序 = 完美折痕)。 */
function simOptions(gradeId: PaperGradeId, gsmValue: number, quality: number): SimulationOptions {
  return {material: materialProfile(gradeId, gsmValue), foldQuality: quality};
}

/** render() 重计算记忆化:键包含全部影响折叠/提取/诊断的输入,上限 16 条。 */
type RenderCompute = {
  foldState: ReturnType<typeof replay>;
  baseAero: Aero;
  aero: Aero;
  metrics: ReturnType<typeof aeroMetrics>;
  wingSides: ReturnType<typeof wingSideAnalysis>;
  stackInfo: ReturnType<typeof foldStackStats>;
  structural: ReturnType<typeof structuralStiffness>;
  foldQuality: number;
  options: SimulationOptions;
};
const renderComputeCache = new Map<string, RenderCompute>();
const ghosts: Record<string, Flight | null> = {};
let activeGhost: Flight | null = null;

function getGhost(mode: Challenge): Flight | null {
  const key = ghostStorageKey(plane, mode);
  if (!(key in ghosts)) {
    try {
      const saved = localStorage.getItem(key);
      ghosts[key] = saved ? decodeGhost(saved, mode) : null;
    } catch {
      ghosts[key] = null;
    }
  }
  return ghosts[key];
}

function bestLabel(): string {
  const record = getGhost(challenge);
  return record ? (challenge === 'distance' ? record.distance.toFixed(1) + ' m' : record.duration.toFixed(1) + ' s') : '—';
}

function careerGoalLabel(c: CareerChallenge): string {
  const meta = careerGoalI18n(c);
  return t(meta.key, meta.vars);
}

// 自由设计分享链接(#design=)优先于成绩分享链接解析
function readSharedDesign(hash: string): FreestyleDesign | null {
  if (!hash.startsWith('#design=')) return null;
  try {
    // decodeDesignChecked 在启动渲染前试重放,恶意/不兼容折序不会让 shell 变成死界面。
    return decodeDesignChecked(decodeURIComponent(hash.slice(8)));
  } catch {
    return null;
  }
}

const sharedDesign = readSharedDesign(location.hash);
const invalidDesign = location.hash.startsWith('#design=') && !sharedDesign;
if (sharedDesign) {
  design = sharedDesign;
  paper = Math.max(0, papers.findIndex(p => p.id === sharedDesign.sheet));
  stage = 'design'; // 启动初始化:gotoStage 的清理逻辑尚无意义且 render() 由底部统一调用
}

const shared = decodeFlight(location.hash);
const invalidShare = location.hash.startsWith('#flight=') && !shared;
let sharedResult: SharedResult | undefined = shared?.result;
if (shared) {
  paper = papers.findIndex(p => p.id === shared.paper);
  gsm = shared.gsm;
  if (shared.grade) grade = shared.grade;
  if (shared.trim) trim = {...shared.trim};
  if (shared.creases) creaseAdjustments = {...(shared.creases as FoldAdjustments)};
  angle = shared.angle;
  speed = shared.speed;
  wind = shared.wind;
  crosswind = shared.crosswind ?? 0;
  sharedFoldQuality = shared.foldQuality;
  plane = shared.plane;
  step = currentPlane().steps.length;
  stage = 'flight'; // 启动初始化:与 #design= 同理,直接赋值(此时 render 尚不可调用)
  challenge = shared.challenge ?? 'distance';
}

let legacyMessage = shared
  ? [
      !shared.foldSignature ? t('这是旧版分享链接，折序是否一致无法验证。') : '',
      shared.foldEngineVersion === undefined
        ? t('链接未记录折叠引擎版本，几何可能不同。')
        : shared.foldEngineVersion !== FOLD_ENGINE_VERSION
          ? t('链接使用其他折叠引擎版本，几何可能不同。')
          : '',
      shared.modelVersion === undefined
        ? t('链接未记录飞行模型版本，结果可能不同。')
        : shared.modelVersion !== FLIGHT_MODEL_VERSION
          ? t('链接使用其他飞行模型版本，结果可能不同。')
          : '',
    ]
      .filter(Boolean)
      .join(' ')
  : '';

const reduced = matchMedia('(prefers-reduced-motion: reduce)');

let renderedStage: Stage | undefined;
function shell(content: string) {
  const previousStage = renderedStage;
  renderedStage = stage;
  const focusId = document.activeElement?.id;
  const openDetails = Array.from(app.querySelectorAll<HTMLDetailsElement>('details[id][open]'), el => el.id);
  const phaseList = [
    {label: t('配置'), current: stage === 'paper' || stage === 'career'},
    {label: t('折纸'), current: stage === 'fold' || stage === 'design'},
    {label: stage === 'settlement' ? t('赛后结算') : t('试飞'), current: stage === 'flight' || stage === 'settlement'},
  ];
  app.innerHTML = `<main class="app-shell" data-stage="${stage}">
    <header class="masthead">
      <div class="brand">
        <svg viewBox="0 0 36 36" class="brand-icon" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M6 16 30 6l-8 24-6-10-10-4ZM16 20 30 6M16 20l-2 8 5-4"/></svg>
        <h1>${t('一纸冲天')} <small>FoldFly</small></h1>
      </div>
      <button class="sound-toggle" id="sound-toggle" type="button" aria-pressed="${sound.enabled}">${sound.enabled ? t('声音开启') : t('声音关闭')}</button>
      <button class="sound-toggle lang-toggle" id="lang-toggle" type="button" aria-label="Language">${getLanguage() === 'zh' ? 'EN' : '中文'}</button>
    </header>
    <nav class="progress-nav" aria-label="${t('游戏进度')}"><ol>${phaseList.map(({label, current}, i) => `<li${current ? ' aria-current="step"' : ''}><span class="progress-number">${i + 1}</span>${label}</li>`).join('')}</ol></nav>
    ${content}
  </main>`;
  const soundButton = document.querySelector<HTMLButtonElement>('#sound-toggle')!;
  soundButton.onclick = () => {
    const enabled = sound.toggle();
    soundButton.textContent = enabled ? t('声音开启') : t('声音关闭');
    soundButton.setAttribute('aria-pressed', String(enabled));
  };
  document.querySelector<HTMLButtonElement>('#lang-toggle')!.onclick = toggleLanguage;
  if (previousStage === stage) {
    for (const id of openDetails) {
      const details = document.getElementById(id) as HTMLDetailsElement | null;
      if (details) details.open = true;
    }
    if (focusId) document.getElementById(focusId)?.focus({preventScroll: true});
  } else if (previousStage !== undefined) {
    const title = app.querySelector('h2');
    if (title) {
      title.tabIndex = -1;
      title.focus({preventScroll: true});
      window.scrollTo(0, 0);
    }
  }
}

function render() {
  // 动画中的重渲染(如切语言)不能取消唯一负责复位 animating 的 rAF。
  if (!animating) cancelAnimationFrame(animation);
  if (stage === 'paper') {
    shell(renderWorkshop({paper, gsm, grade, plane, invalidShare, invalidDesign, draft: workshopDraft}));
    if (paperWarning) document.querySelector('.section-head p')?.insertAdjacentHTML('afterend', `<p class="invalid-score">${escapeHtml(paperWarning)}</p>`);
    const planeDetails = document.querySelector<HTMLDetailsElement>('#plane-detail')!;
    planeDetails.ontoggle = () => populatePlaneDetail(planeDetails, plane, grade);
    populatePlaneDetail(planeDetails, plane, grade);
    document.querySelectorAll<HTMLButtonElement>('[data-paper]').forEach(
      el =>
        (el.onclick = () => {
          paper = Number(el.dataset.paper);
          render();
          document.querySelector<HTMLButtonElement>(`[data-paper="${paper}"]`)?.focus();
        }),
    );
    document.querySelectorAll<HTMLButtonElement>('[data-weight]').forEach(
      el =>
        (el.onclick = () => {
          gsm = Number(el.dataset.weight) as (typeof weights)[number];
          render();
          document.querySelector<HTMLButtonElement>(`[data-weight="${gsm}"]`)?.focus();
        }),
    );
    const gradeSelect = document.querySelector<HTMLSelectElement>('#paper-grade')!;
    gradeSelect.onchange = () => {
      if (!isPaperGradeId(gradeSelect.value)) return;
      grade = gradeSelect.value;
      render();
    };
    document.querySelectorAll<HTMLButtonElement>('[data-plane]').forEach(
      el =>
        (el.onclick = () => {
          plane = el.dataset.plane as PlaneId;
          angle = planes[plane].recommendation.angle;
          speed = planes[plane].recommendation.speed;
          render();
          document.querySelector<HTMLButtonElement>(`[data-plane="${plane}"]`)?.focus();
        }),
    );
    document.querySelectorAll<HTMLButtonElement>('[data-preset]').forEach(
      el =>
        (el.onclick = () => {
          const item = archives.find(a => a.id === el.dataset.preset);
          if (!item) return;
          plane = item.preset.plane;
          paper = Math.max(0, papers.findIndex(p => p.id === item.preset.paper));
          gsm = item.preset.gsm;
          angle = item.preset.angle;
          speed = item.preset.speed;
          challenge = item.preset.challenge;
          render();
          document.querySelector<HTMLButtonElement>('#start')?.focus();
        }),
    );
    document.querySelector<HTMLButtonElement>('#start')!.onclick = () => enterFolding();
    document.querySelector<HTMLButtonElement>('#continue-fold')!.onclick = () => enterFolding();
    const resume = document.querySelector<HTMLButtonElement>('#resume-fold');
    if (resume) resume.onclick = () => { if (workshopDraft) enterFolding(workshopDraft); };
    document.querySelector<HTMLButtonElement>('#career-start')!.onclick = () => {
      gotoStage('career');
      render();
    };
    document.querySelector<HTMLButtonElement>('#design-start')!.onclick = () => {
      design = buildDesign(papers[paper].id, t('我的纸飞机'), []);
      designPending = null;
      designError = '';
      designKind = 'valley';
      designLayer = 'all';
      designOpen = false;
      gotoStage('design');
      render();
    };
    return;
  }

  if (stage === 'career') {
    const progress = careerProgress(careerState);
    const cards = careerChallenges
      .map((c, idx) => {
        const unlocked = isChallengeUnlocked(careerState, c.id);
        const done = careerState.completed[c.id];
        const unit = c.event === 'duration' ? ' s' : ' m';
        const goalMeta = careerGoalI18n(c);
        const targetText = t(goalMeta.key, goalMeta.vars);
        return `<div class="career-card ${!unlocked ? 'locked' : ''} ${done ? 'done' : ''}">
          <div class="career-head"><span class="mono career-no">${String(idx + 1).padStart(2, '0')}</span><strong>${t(c.title)}</strong>${done ? `<span class="badge mono">✓ ${t('已完成')}</span>` : unlocked ? `<span class="badge mono unlocked">${t('进行中')}</span>` : '<span class="badge mono">🔒</span>'}</div>
          <p>${t(c.description)}</p>
          <div class="career-meta mono">${t(planes[c.plane].name)} · ${t(papers.find(p => p.id === c.paper)!.name)} ${c.gsm}g${c.grade ? ` · ${t(paperGrade(c.grade).name)}` : ''} · ${c.event === 'accuracy' ? t('靶线 {targetLine} m', {targetLine: c.targetLine ?? '—'}) : c.event === 'distance' ? t('距离赛') : t('滞空赛')}${c.wind !== 0 ? ` · ${t('逆风 {wind} m/s', {wind: c.wind})}` : ''}${c.crosswind !== 0 ? ` · ${t('侧风 {crosswind} m/s', {crosswind: c.crosswind})}` : ''} · ${t('目标 {target}', {target: targetText})}</div>
          ${done ? `<div class="career-best mono">${t('生涯最佳 {score}{unit}', {score: done.score.toFixed(2), unit})}</div>` : ''}
          ${unlocked && !done ? `<button class="primary" data-career-play="${c.id}">${t('开始挑战 →')}</button>` : done ? `<button data-career-play="${c.id}">${t('再试一次')}</button>` : ''}
        </div>`;
      })
      .join('');
    shell(
      `<section><div class="section-head"><div><p class="eyebrow">${t('单人生涯')}</p><h2>${t('从童年回忆到纪录殿堂')}</h2><p>${t('按顺序挑战 {count} 个关卡;每关锁定纸张与风况,精准赛开放角度与力度供你调整。', {count: careerChallenges.length})}${progress.done > 0 ? t('已完成 {done}/{total}。', {done: progress.done, total: progress.total}) : ''}</p></div><div class="flight-head-tools"><button id="career-back">${t('← 返回选纸')}</button>${progress.done > 0 ? `<button id="career-reset">${t('重置生涯')}</button>` : ''}</div></div>${careerNeedsReset ? `<p role="status">${t('检测到不兼容的旧版生涯存档,已完成进度不可读;请重置后重新开始。')}</p>` : ''}${careerSaveFailed ? `<p role="alert">⚠ ${t('本次进度未能写入本地存储(隐私模式或空间不足)——当前会话内进度仍有效,但刷新后将丢失。')}</p>` : ''}<div class="career-grid">${cards}</div>${renderRecordsWall()}</section>`,
    );
    document.querySelector<HTMLButtonElement>('#career-back')!.onclick = () => {
      gotoStage('paper');
      render();
    };
    const resetBtn = document.querySelector<HTMLButtonElement>('#career-reset');
    if (resetBtn) {
      resetBtn.onclick = () => {
        careerState = createCareerState();
        careerNeedsReset = false;
        try {
          localStorage.removeItem(careerStorageKey);
        } catch {}
        render();
      };
    }
    document.querySelectorAll<HTMLButtonElement>('[data-career-play]').forEach(
      el =>
        (el.onclick = () => {
          const challenge = careerChallengeById(el.dataset.careerPlay ?? '');
          if (!challenge || !isChallengeUnlocked(careerState, challenge.id)) return;
          paper = Math.max(0, papers.findIndex(p => p.id === challenge.paper));
          gsm = challenge.gsm;
          grade = challenge.grade ?? 'copy';
          plane = challenge.plane;
          angle = challenge.angle ?? planes[challenge.plane].recommendation.angle;
          speed = challenge.speed ?? planes[challenge.plane].recommendation.speed;
          // gotoStage 统一清掉上一会话;会话标志在进入飞行阶段之后设置。
          gotoStage('flight');
          careerActive = challenge;
          careerEvaluated = false;
          render();
        }),
    );
    return;
  }

  if (stage === 'design' && design) {
    const sheet = papers[paper];
    const program = designToSteps(design);
    shell(
      `<section><div class="section-head"><div><p class="eyebrow">02 / ${t('自由设计台')} · ${t(paperGrade(grade).name)}</p><h2>${escapeHtml(design.name)}</h2><p>${t('{count} 道折痕', {count: design.creases.length})} · ${t(sheet.name)} ${gsm} gsm · ${t('在画布上点两点定一道折痕')}${designError ? `<span class="invalid-score"> · ${escapeHtml(designError)}</span>` : ''}</p></div><div class="fold-head-tools"><button type="button" id="design-kind" class="${designKind === 'mountain' ? 'selected' : ''}">${designKind === 'valley' ? t('谷折') : t('山折')}</button><button type="button" id="design-layer" class="${designLayer === 'top' ? 'selected' : ''}">${designLayer === 'all' ? t('全部纸层') : t('仅顶层')}</button><button type="button" id="design-open" class="${designOpen ? 'selected' : ''}" aria-pressed="${designOpen}">${t('折后展翼：{state}', {state: designOpen ? t('开') : t('关')})}</button><button type="button" id="design-snap" class="${snapEnabled ? 'selected' : ''}" aria-pressed="${snapEnabled}">${t('折痕吸附：{state}', {state: snapEnabled ? t('开') : t('关')})}</button><button type="button" id="design-guide-h">${t('水平引导')}</button><button type="button" id="design-guide-v">${t('垂直引导')}</button><button type="button" id="design-guide-center">${t('中线引导')}</button><button type="button" id="design-hangar">${t('个人机库')}</button></div></div><div class="canvas-wrap"><canvas id="fold" width="960" height="600" aria-label="${t('自由设计台')}"></canvas></div><p class="ghost-note">${t('第一点为折痕起点，第二点为终点；山折将标记侧向背面折。引擎无法表达的折序会被明确拒绝，不会被静默近似。')}</p><div class="actions"><button id="design-undo" ${design.creases.length ? '' : 'disabled'}>${t('撤销上一道')}</button><button id="design-clear" ${design.creases.length ? '' : 'disabled'}>${t('清空重折')}</button><button id="design-save">${t('保存到本地')}</button><button id="design-load">${t('载入本地')}</button><button id="design-share">${t('复制设计链接')}</button><button id="design-back">${t('← 换纸重选')}</button><span class="spacer"></span><button class="primary" id="design-fly" ${design.creases.length ? '' : 'disabled'}>${t('试飞这架 →')}</button></div></section>${hangarOpen ? hangarPanelHtml() : ''}`,
    );
    drawDesignCanvas();

    const commitCrease = (a: {x: number; y: number}, b: {x: number; y: number}) => {
      if (!design) return;
      try {
        const drawn = validateDrawCrease(a, b, sheet);
        if (!drawn.ok) throw new Error(t(drawn.reason));
        const crease = validateCrease({
          a: [a.x / sheet.width, a.y / sheet.height],
          b: [b.x / sheet.width, b.y / sheet.height],
          kind: designKind,
          layer: designLayer,
          ...(designOpen ? {open: true} : {}),
        });
        const candidate = buildDesign(design.sheet, design.name, [...design.creases, crease]);
        replay(sheet, candidate.creases.length, designToSteps(candidate));
        design = candidate;
        designError = '';
        designSnap = null;
        sound.fold();
      } catch (error) {
        designError = error instanceof Error ? t(error.message) : t('该折痕无法折叠');
      }
      render();
    };

    const canvas = document.querySelector<HTMLCanvasElement>('#fold')!;
    const vp = foldViewport(sheet);
    canvas.onpointerdown = e => {
      if (!design) return;
      const rect = canvas.getBoundingClientRect();
      const cx = ((e.clientX - rect.left) / Math.max(1, rect.width)) * 960;
      const cy = ((e.clientY - rect.top) / Math.max(1, rect.height)) * 600;
      const raw = vp.toSheet(cx, cy);
      const target = snapPoint(raw, sheet, program, program.length, {...DEFAULT_SNAP, enabled: snapEnabled, viewScale: vp.scale});
      designSnap = target;
      const pt = target ? target.point : raw;
      if (!designPending) {
        designPending = pt;
        designError = '';
        drawDesignCanvas();
        return;
      }
      const start = designPending;
      designPending = null;
      commitCrease(start, pt);
    };

    document.querySelector<HTMLButtonElement>('#design-kind')!.onclick = () => {
      designKind = designKind === 'valley' ? 'mountain' : 'valley';
      render();
    };
    document.querySelector<HTMLButtonElement>('#design-layer')!.onclick = () => {
      designLayer = designLayer === 'all' ? 'top' : 'all';
      render();
    };
    document.querySelector<HTMLButtonElement>('#design-open')!.onclick = () => {
      designOpen = !designOpen;
      render();
    };
    const guide = (kind: 'horizontal' | 'vertical' | 'center') => {
      const [a, b] = guidedCrease(sheet, kind);
      designPending = null;
      designSnap = null;
      commitCrease(a, b);
    };
    document.querySelector<HTMLButtonElement>('#design-guide-h')!.onclick = () => guide('horizontal');
    document.querySelector<HTMLButtonElement>('#design-guide-v')!.onclick = () => guide('vertical');
    document.querySelector<HTMLButtonElement>('#design-guide-center')!.onclick = () => guide('center');
    document.querySelector<HTMLButtonElement>('#design-snap')!.onclick = () => {
      snapEnabled = !snapEnabled;
      designSnap = null;
      render();
    };
    document.querySelector<HTMLButtonElement>('#design-undo')!.onclick = () => {
      if (!design?.creases.length) return;
      design = buildDesign(design.sheet, design.name, design.creases.slice(0, -1));
      designError = '';
      render();
    };
    document.querySelector<HTMLButtonElement>('#design-clear')!.onclick = () => {
      if (!design) return;
      design = buildDesign(design.sheet, design.name, []);
      designPending = null;
      designError = '';
      render();
    };
    document.querySelector<HTMLButtonElement>('#design-save')!.onclick = () => {
      if (!design) return;
      const button = document.querySelector<HTMLButtonElement>('#design-save')!;
      try {
        localStorage.setItem(designStorageKey, encodeDesign(design));
        button.textContent = t('已保存');
      } catch {
        button.textContent = t('保存失败');
      }
    };
    document.querySelector<HTMLButtonElement>('#design-load')!.onclick = () => {
      let loaded: FreestyleDesign | null = null;
      try {
        loaded = decodeDesign(localStorage.getItem(designStorageKey));
      } catch {
        designError = t('浏览器无法读取本地设计存档');
        render();
        return;
      }
      if (!loaded) {
        designError = t('本地没有有效设计存档');
      } else {
        design = loaded;
        paper = Math.max(0, papers.findIndex(p => p.id === loaded.sheet));
        designPending = null;
        designError = '';
      }
      render();
    };
    document.querySelector<HTMLButtonElement>('#design-share')!.onclick = () => {
      if (!design) return;
      const button = document.querySelector<HTMLButtonElement>('#design-share')!;
      history.replaceState(null, '', '#design=' + encodeURIComponent(encodeDesign(design)));
      (navigator.clipboard?.writeText(location.href) ?? Promise.reject()).then(
        () => (button.textContent = t('链接已复制')),
        () => (button.textContent = t('请复制地址栏链接')),
      );
    };
    document.querySelector<HTMLButtonElement>('#design-hangar')!.onclick = () => {
      hangarOpen = !hangarOpen;
      if (hangarOpen) {
        ensureHangar();
        if (!hangarCorrupt) hangarMessage = '';
      }
      render();
      if (hangarOpen) document.querySelector<HTMLButtonElement>('#hangar-save')?.focus();
    };
    document.querySelector<HTMLButtonElement>('#design-back')!.onclick = () => {
      gotoStage('paper');
      designPending = null;
      render();
    };
    document.querySelector<HTMLButtonElement>('#design-fly')!.onclick = () => {
      if (!design) return;
      const state = replay(sheet, program.length, program);
      const check = checkFlightReady(state, sheet, program, extract(state, gsm), gsm);
      if (check.level === 'block') {
        designError = t('无法试飞:{issues}', {issues: check.issues.map(i => t(i.message)).join('；')});
        render();
        return;
      }
      if (check.level === 'caution') designError = t('试飞提示:{issues}', {issues: check.issues.map(i => t(i.message)).join('；')});
      gotoStage('flight');
      flightDesign = design;
      trim = {...DEFAULT_TRIM};
      render();
    };
    bindHangarHandlers();
    return;
  }

  if (stage === 'fold') {
    const program = currentFoldProgram();
    const n = program.length;
    step = foldHistory.cursor.step;
    const subOp = foldHistory.cursor.subOp;
    const current = program[Math.min(step, n - 1)];
    const target = foldViewMode === 'folded' && step < n ? resolveInteractiveTarget(papers[paper], program, foldHistory.cursor) : null;
    const canUndo = foldHistory.undoStack.length > 0 || step > 0 || subOp > 0;
    const canRedo = foldHistory.redoStack.length > 0;
    const timelineHtml = Array.from({length: n + 1}, (_, idx) => {
      const label = idx === 0 ? t('展开') : idx === n ? t('完成') : `${idx}`;
      return `<button type="button" class="step-pill mono ${step === idx ? 'selected' : ''}" data-jump-step="${idx}"${step === idx ? ' aria-current="step"' : ''} ${animating ? 'disabled' : ''}>${label}</button>`;
    }).join('');
    const subBadge = target && target.subOpCount > 1 ? ` · ${t('第 {current}/{total} 侧', {current: subOp + 1, total: target.subOpCount})}` : '';
    const canPreview = foldViewMode === 'folded' && step < n;
    const previewOneSide = subOp > 0;

    shell(
      `<section class="play-panel fold-panel">
        <div class="section-head"><div><p class="eyebrow">${t(currentPlane().name)}</p><h2>${step === n ? t('折好了，准备试飞') : `${t('第 {step} 步', {step: step + 1})} · ${tMeta(current.i18n?.title, current.title)}${subBadge}`}</h2><p>${step === n ? t('轻轻压平折痕，让机翼保持对称；画布已标出重心 CG、气动焦点 AC 与龙骨剖面。') : tMeta(current.i18n?.description, current.description)}</p></div>
        <div class="fold-head-tools"><button type="button" id="fold-workshop" ${animating ? 'disabled' : ''}>${t('返回工坊')}</button><button type="button" id="toggle-fold-mode" class="${manualFoldMode ? 'selected' : ''}" aria-pressed="${manualFoldMode}" ${animating ? 'disabled' : ''}>${manualFoldMode ? t('手动折纸') : t('自动教学')}</button><button type="button" id="toggle-cp" class="${foldViewMode === 'cp' ? 'selected' : ''}" aria-pressed="${foldViewMode === 'cp'}" ${animating ? 'disabled' : ''}>${foldViewMode === 'cp' ? t('返回折叠态') : t('折痕图 CP')}</button><span class="step-count mono">${t('{step} / {total} 步', {step, total: n})}</span></div></div>
        <div class="canvas-wrap fold-canvas"><canvas id="fold" class="${manualFoldMode && foldViewMode === 'folded' && step < n ? 'interactive-fold' : ''}" width="960" height="600" aria-label="${t('折纸工作台')}"></canvas></div>
        ${canPreview ? `<div class="fold-preview">
          <label for="fold-preview">${t('当前动作预览')}</label>
          <input id="fold-preview" type="range" min="0" max="100" step="1" value="0" aria-valuetext="0%" ${auto || animating ? 'disabled' : ''}>
          <output class="mono" id="fold-preview-value" for="fold-preview" aria-live="off">0%</output>
        </div>` : ''}
        ${workshopDraftSaved ? '' : `<p class="workshop-notice" role="status">${t('浏览器无法保存折纸进度。')}</p>`}
        <div class="step-timeline" role="group" aria-label="${t('步骤时间轴')}">${timelineHtml}</div>
        <div class="legend"><span><i class="legend-valley" aria-hidden="true"></i>${t('谷折')}</span><span><i class="legend-mountain" aria-hidden="true"></i>${t('山折')}</span>${step === n ? `<span>${t('⊕ 重心 CG · ◎ 焦点 AC')}</span>` : `<span>${t('◎ 金圈吸附目标')}</span>`}</div>
        <div class="actions"><button id="back" ${!canUndo || animating ? 'disabled' : ''}>${t('← 上一步')}</button><button id="redo" ${!canRedo || animating ? 'disabled' : ''}>${t('重做 ↻')}</button>${step < n ? `<button id="fold-hint" class="${foldHint ? 'selected' : ''}" aria-pressed="${foldHint}" ${animating ? 'disabled' : ''}>${t('提示')}</button>` : ''}<button id="auto" ${step === n || (animating && !auto) ? 'disabled' : ''}>${auto ? t('停止演示') : t('自动演示')}</button>${step < n ? `<button id="finish-fold" ${animating ? 'disabled' : ''}>${t('跳过教学')}</button>` : ''}<span class="spacer"></span>${step === n ? `<button class="primary" id="next">${t('前往试飞 →')}</button>` : `<button class="primary" id="next" aria-disabled="${animating}">${t('完成这一步 →')}</button>`}</div>
        </section>`,
    );
    drawFold(dragProgress, false, program);

    const canvas = document.querySelector<HTMLCanvasElement>('#fold')!;
    const previewSlider = document.querySelector<HTMLInputElement>('#fold-preview');
    if (previewSlider) {
      const value = document.querySelector<HTMLOutputElement>('#fold-preview-value')!;
      previewSlider.oninput = () => {
        if (previewSlider.disabled) return;
        cancelAnimationFrame(animation);
        dragProgress = 0;
        dragStatus = 'idle';
        const percent = previewSlider.valueAsNumber;
        value.value = `${percent}%`;
        previewSlider.setAttribute('aria-valuetext', value.value);
        canvas.classList.toggle('interactive-fold', manualFoldMode && percent === 0);
        drawFold(percent / 100, percent > 0 && !previewOneSide, program);
      };
    }
    document.querySelector<HTMLButtonElement>('#fold-workshop')!.onclick = () => {
      gotoStage('paper');
      render();
    };

    if (manualFoldMode && foldViewMode === 'folded' && step < n && target && !animating) {
      let draggingId: number | null = null;
      let dragStart = target.grabPoint;
      const vp = foldViewport(papers[paper]);
      const toSheet = (e: PointerEvent) => {
        const rect = canvas.getBoundingClientRect();
        const cx = ((e.clientX - rect.left) / Math.max(1, rect.width)) * 960;
        const cy = ((e.clientY - rect.top) / Math.max(1, rect.height)) * 600;
        return vp.toSheet(cx, cy);
      };

      canvas.onpointerdown = e => {
        if (animating || auto || draggingId !== null || (previewSlider && previewSlider.valueAsNumber > 0)) return;
        const pt = toSheet(e);
        if (!isGrabHit(target, pt)) return;
        sound.activate();
        draggingId = e.pointerId;
        if (previewSlider) previewSlider.disabled = true;
        dragStart = pt;
        dragStatus = 'dragging';
        dragProgress = 0;
        canvas.classList.add('dragging');
        canvas.setPointerCapture?.(e.pointerId);
        drawFold(0, false, program);
      };

      canvas.onpointermove = e => {
        if (draggingId !== e.pointerId) return;
        const pt = toSheet(e);
        const ev = evaluateDrag(target, dragStart, pt);
        dragProgress = ev.progress;
        dragStatus = ev.status;
        drawFold(dragProgress, false, program);
      };

      const endDrag = (e: PointerEvent, cancelled: boolean) => {
        if (draggingId !== e.pointerId) return;
        draggingId = null;
        canvas.classList.remove('dragging');
        const pt = toSheet(e);
        const ev = cancelled ? {progress: 0, shouldCommit: false, status: 'idle' as DragStatus} : evaluateDrag(target, dragStart, pt);
        if (ev.shouldCommit) {
          // 4.6/4.7:记录落点相对目标的偏差,作为折痕平移偏移进入真实几何
          const miss = offsetFromMiss(
            {width: papers[paper].width, height: papers[paper].height},
            foldHistory.cursor.step, foldHistory.cursor.subOp,
            {ax: pt.x - target.targetPoint.x, ay: pt.y - target.targetPoint.y, bx: pt.x - target.targetPoint.x, by: pt.y - target.targetPoint.y},
          );
          animating = true;
          const startP = ev.progress;
          const t0 = performance.now();
          const dur = reduced.matches ? 0 : 180;
          const snapTick = (now: number) => {
            const k = dur ? Math.min(1, (now - t0) / dur) : 1;
            const p = startP + (1 - startP) * k;
            drawFold(p, false, program);
            if (k < 1) {
              animation = requestAnimationFrame(snapTick);
            } else {
              sound.fold();
              const edit = target.isFlip || target.isUnfold
                ? undefined
                : {score: foldAccuracy(target, dragStart, pt), offset: miss?.offset};
              commitWorkshopFold(nextCursor(foldHistory.cursor, program), edit);
              step = foldHistory.cursor.step;
              foldHint = false;
              dragStatus = 'idle';
              dragProgress = 0;
              completeFoldAnimation();
            }
          };
          animation = requestAnimationFrame(snapTick);
        } else {
          if (previewSlider) previewSlider.disabled = false;
          const startP = dragProgress;
          const finalStatus: DragStatus = ev.status === 'wrong-direction' ? 'wrong-direction' : 'idle';
          const t0 = performance.now();
          const dur = reduced.matches || startP < 0.02 ? 0 : 150;
          const revertTick = (now: number) => {
            const k = dur ? Math.min(1, (now - t0) / dur) : 1;
            dragProgress = startP * (1 - k);
            dragStatus = k < 1 ? 'dragging' : finalStatus;
            drawFold(dragProgress, false, program);
            if (k < 1) {
              animation = requestAnimationFrame(revertTick);
            } else {
              dragProgress = 0;
            }
          };
          animation = requestAnimationFrame(revertTick);
        }
      };

      canvas.onpointerup = e => endDrag(e, false);
      canvas.onpointercancel = e => endDrag(e, true);
    }

    document.querySelector<HTMLButtonElement>('#toggle-fold-mode')!.onclick = () => {
      auto = false;
      manualFoldMode = !manualFoldMode;
      saveWorkshopProgress();
      dragStatus = 'idle';
      dragProgress = 0;
      render();
    };
    document.querySelector<HTMLButtonElement>('#toggle-cp')!.onclick = () => {
      foldViewMode = foldViewMode === 'cp' ? 'folded' : 'cp';
      dragStatus = 'idle';
      dragProgress = 0;
      render();
    };
    document.querySelectorAll<HTMLButtonElement>('[data-jump-step]').forEach(
      el =>
        (el.onclick = () => {
          auto = false;
          const targetStep = Number(el.dataset.jumpStep);
          commitWorkshopFold({step: targetStep, subOp: 0});
          step = targetStep;
          foldHint = false;
          dragStatus = 'idle';
          dragProgress = 0;
          render();
        }),
    );
    document.querySelector<HTMLButtonElement>('#back')!.onclick = () => {
      auto = false;
      const previous = undoHistory(foldHistory);
      foldHistory = foldHistory.undoStack.length
        ? previous
        : {...previous, cursor: snapshotAt(foldHistory.cursor, previous.cursor)};
      saveWorkshopProgress();
      step = foldHistory.cursor.step;
      foldHint = false;
      dragStatus = 'idle';
      dragProgress = 0;
      render();
    };
    document.querySelector<HTMLButtonElement>('#redo')!.onclick = () => {
      auto = false;
      foldHistory = redoHistory(foldHistory);
      saveWorkshopProgress();
      step = foldHistory.cursor.step;
      foldHint = false;
      dragStatus = 'idle';
      dragProgress = 0;
      render();
    };
    const hintBtn = document.querySelector<HTMLButtonElement>('#fold-hint');
    if (hintBtn) {
      hintBtn.onclick = () => {
        foldHint = !foldHint;
        foldViewMode = 'folded';
        render();
      };
    }
    document.querySelector<HTMLButtonElement>('#auto')!.onclick = () => {
      auto = !auto;
      clearTimeout(autoTimer);
      foldViewMode = 'folded';
      if (auto) advance();
      else if (!animating) render();
      else document.querySelector<HTMLButtonElement>('#auto')!.textContent = t('自动演示');
    };
    const finishBtn = document.querySelector<HTMLButtonElement>('#finish-fold');
    if (finishBtn) {
      finishBtn.onclick = () => {
        auto = false;
        commitWorkshopFold({step: n, subOp: 0});
        step = n;
        foldHint = false;
        dragStatus = 'idle';
        dragProgress = 0;
        render();
      };
    }
    document.querySelector<HTMLButtonElement>('#next')!.onclick = () => {
      if (animating) return;
      if (step === n) {
        auto = false;
        creaseAdjustments = snapshotAdjustments(foldHistory.cursor);
        gotoStage('flight');
        render();
      } else {
        foldViewMode = 'folded';
        advance();
      }
    };
    return;
  }

  if (stage === 'settlement' && activeMatch && activeMatch.status === 'finished') {
    const standings = computeStandings(activeMatch);
    const unit = activeMatch.event === 'duration' ? 's' : 'm';
    const eventLabel = activeMatch.event === 'distance' ? t('距离赛') : activeMatch.event === 'accuracy' ? t('精准赛（距靶，越近越好）') : t('滞空赛');
    const matchPaper = papers.find(p => p.id === activeMatch!.paper) ?? papers[0];
    const champions = standings.filter(s => s.rank === 1 && s.bestScore !== null);
    const pb = loadCompetitionPb(activeMatch.event);
    const champTitle =
      champions.length === 0
        ? t('本场无有效成绩')
        : champions.length === 1
          ? t('冠军：{name}（{score} {unit}）', {name: escapeHtml(champions[0].player.name), score: champions[0].bestScore!.toFixed(2), unit})
          : t('并列冠军：{names}（{score} {unit}）', {names: champions.map(c => escapeHtml(c.player.name)).join(' / '), score: champions[0].bestScore!.toFixed(2), unit});

    const fmtRound = (r?: ThrowRecord) => {
      if (!r) return '—';
      if (!r.valid || r.score === null) return `<span class="invalid-score">${t('无效')}</span>`;
      return `${r.score.toFixed(1)} ${unit}`;
    };

    const rowsHtml = standings
      .map(s => {
        const r1 = s.throws.find(t => t.round === 1);
        const r2 = s.throws.find(t => t.round === 2);
        const r3 = s.throws.find(t => t.round === 3);
        const rankText = s.bestScore === null ? '—' : s.tied ? `T${s.rank}` : `#${s.rank}`;
        return `<tr class="${s.rank === 1 && s.bestScore !== null ? 'leader' : ''}"><td class="mono">${rankText}</td><td>${escapeHtml(s.player.name)}</td><td>${t(planes[s.player.plane].name)}</td><td class="mono">${fmtRound(r1)}</td><td class="mono">${fmtRound(r2)}</td><td class="mono">${fmtRound(r3)}</td><td class="mono"><b>${s.bestScore !== null ? `${s.bestScore.toFixed(2)} ${unit}` : t('无有效成绩')}</b></td></tr>`;
      })
      .join('');

    shell(
      `<section><div class="section-head"><div><p class="eyebrow">03 / ${t('比赛结算')} · ${eventLabel}</p><h2>${t('正式比赛排行榜')}</h2><p>${t(matchPaper.name)} · ${activeMatch.gsm} gsm · ${t(paperGrade(activeMatch.grade ?? 'copy').name)} · ${t('风场种子 #{seed} · 物理模型 v{version}', {seed: activeMatch.seed, version: activeMatch.modelVersion})}</p></div><div class="flight-head-tools"><button id="comp-rematch" class="primary">${t('再来一场 →')}</button><button id="comp-back-free">${t('返回自由实验')}</button></div></div><div class="champion-banner"><div><h3>${champTitle}</h3><p>${t('每轮锁定风场：{winds}', {winds: activeMatch.roundWinds.map((w, i) => `R${i + 1} ${formatSigned(w.head)}/${formatSigned(w.cross)}m/s`).join(' · ')})}</p></div>${compNewPb ? `<span class="pb-tag mono">★ ${t('刷新正式赛个人最佳！')}</span>` : pb ? `<span class="pb-tag mono">${t('正式赛个人最佳 {score} {unit} ({name})', {score: pb.score.toFixed(2), unit, name: escapeHtml(pb.playerName)})}</span>` : ''}</div><div class="canvas-wrap"><canvas id="comp-compare" width="960" height="600" aria-label="${t('选手最佳轨迹对比')}"></canvas></div><div class="comp-board"><h3>${t('三回合详细成绩')}</h3><table class="standings-table"><thead><tr><th>${t('排名')}</th><th>${t('选手')}</th><th>${t('机型')}</th><th>${t('第 {round} 投', {round: 1})}</th><th>${t('第 {round} 投', {round: 2})}</th><th>${t('第 {round} 投', {round: 3})}</th><th>${t('最佳有效成绩')}</th></tr></thead><tbody>${rowsHtml}</tbody></table></div><div class="actions"><button id="comp-reconfig">${t('重新配置赛制与选手')}</button><button id="comp-go-workshop">${t('返回折纸工坊')}</button><span class="spacer"></span><button class="primary" id="comp-rematch-bottom">${t('原班人马再来一场 →')}</button></div></section>`,
    );

    const compareCanvas = document.querySelector<HTMLCanvasElement>('#comp-compare')!;
    const entries: ComparisonFlightEntry[] = [];
    for (const s of standings) {
      if (!s.bestThrow || s.bestScore === null) continue;
      const key = `${s.player.id}-${s.bestThrow.round}`;
      let f = compThrowFlights.get(key);
      if (!f) {
        const pSheet = papers.find(p => p.id === activeMatch!.paper) ?? papers[0];
        const a = extract(replay(pSheet, planes[s.player.plane].steps.length, planes[s.player.plane].steps), activeMatch.gsm);
        f = simulate(a, s.bestThrow.launch, simOptions(activeMatch!.grade ?? 'copy', activeMatch!.gsm, 1));
      }
      entries.push({
        label: `#${s.rank} ${s.player.name} (${t(planes[s.player.plane].name)})`, /* canvas-text:fillText 按文本渲染,不转义 */
        flight: f,
        scoreText: `${s.bestScore.toFixed(2)} ${unit}`,
      });
    }
    renderComparisonCanvas(compareCanvas, entries);

    const startRematch = () => {
      const previous = activeMatch!;
      compSeed = (compSeed * 1664525 + 1013904223) >>> 0;
      gotoStage('flight');
      activeMatch = createCompetitionMatch({
        event: previous.event,
        paper: previous.paper,
        gsm: previous.gsm,
        grade: previous.grade,
        seed: compSeed,
        players: previous.players,
      });
      flightMode = 'competition';
      compNewPb = false;
      const firstPlane = planes[activeMatch.players[0].plane];
      angle = firstPlane.recommendation.angle;
      speed = firstPlane.recommendation.speed;
      render();
    };
    document.querySelector<HTMLButtonElement>('#comp-rematch')!.onclick = startRematch;
    document.querySelector<HTMLButtonElement>('#comp-rematch-bottom')!.onclick = startRematch;
    document.querySelector<HTMLButtonElement>('#comp-reconfig')!.onclick = () => {
      gotoStage('flight');
      flightMode = 'competition';
      render();
    };
    document.querySelector<HTMLButtonElement>('#comp-back-free')!.onclick = () => {
      gotoStage('flight');
      render();
    };
    document.querySelector<HTMLButtonElement>('#comp-go-workshop')!.onclick = () => {
      gotoStage('paper');
      render();
    };
    return;
  }

  // Stage: Flight Arena (supports both Free Experiment and Official Local Competition)
  const isOfficialActive =
    flightMode === 'competition' &&
    activeMatch !== null &&
    (activeMatch.status === 'in-progress' || (activeMatch.status === 'finished' && compThrowRecorded));
  const activeTurn = isOfficialActive ? currentTurn(activeMatch!) : null;
  const lastCompPlayer =
    isOfficialActive && !activeTurn && compLastRecord
      ? activeMatch!.players.find(p => p.id === compLastRecord!.playerId) ?? activeMatch!.players[0]
      : null;
  // 生涯挑战:锁定机型/纸张/风况,精准赛开放角度与力度
  const career = careerActive && !isOfficialActive ? careerActive : null;
  // 治理 1.5(C-03):成绩提交后、用户未进入下一位之前,赛场必须继续以
  // 上一投的飞机/风况/参数展示上一投的轨迹,而不是已指向下一位的 currentTurn。
  const reviewing = isOfficialActive && compThrowRecorded ? compLastRecord : null;
  const activeSheet = career ? papers.find(p => p.id === career.paper) ?? papers[paper] : isOfficialActive ? (papers.find(p => p.id === activeMatch!.paper) ?? papers[paper]) : papers[paper];
  const activeGsm = career ? career.gsm : isOfficialActive ? activeMatch!.gsm : gsm;
  const activeGrade: PaperGradeId = career ? career.grade ?? 'copy' : isOfficialActive ? activeMatch!.grade ?? 'copy' : grade;
  const activePlaneId: PlaneId = career ? career.plane : reviewing ? reviewing.plane : activeTurn ? activeTurn.player.plane : lastCompPlayer ? lastCompPlayer.plane : plane;
  const activeWind = career ? career.wind : reviewing ? reviewing.launch.wind : activeTurn ? activeTurn.wind : compLastRecord ? compLastRecord.launch.wind : wind;
  const activeCross = career ? career.crosswind : reviewing ? reviewing.launch.crosswind ?? 0 : activeTurn ? activeTurn.crosswind : compLastRecord ? compLastRecord.launch.crosswind ?? 0 : crosswind;
  // 闭包(投掷/滑块/拖动)在渲染之后运行,必须动态读取模块状态而非渲染时的 const
  const currentCross = () => (career ? career.crosswind : isOfficialActive ? activeCross : crosswind);
  const currentWind = () => (career ? career.wind : isOfficialActive ? activeWind : wind);
  const buildThrowConfig = (): ThrowConfig => ({
    planeId: designProgram ? FREESTYLE_PLANE_ID : activePlaneId,
    paperId: activeSheet.id,
    gsm: activeGsm,
    grade: activeGrade,
    angle,
    speed,
    wind: currentWind(),
    crosswind: currentCross(),
    foldQuality,
    foldEngineVersion: FOLD_ENGINE_VERSION,
    flightModelVersion: FLIGHT_MODEL_VERSION,
  });
  const activeChallenge: Challenge = isOfficialActive && activeMatch!.event !== 'accuracy' ? activeMatch!.event : challenge;
  accuracyTargetDisplay = career?.event === 'accuracy' ? career.targetLine : isOfficialActive && activeMatch?.event === 'accuracy' ? activeMatch.accuracyTarget : undefined;

  if (flightMode === 'competition' && !isOfficialActive) {
    compSetupPlayers[0].plane = compSetupPlayers[0].plane || plane;
    const previewWinds = generateRoundWinds(compSeed, 3);
    const pbDist = loadCompetitionPb('distance');
    const pbDur = loadCompetitionPb('duration');
    const pbAcc = loadCompetitionPb('accuracy');
    const planeOptions = (selected: PlaneId) =>
      Object.values(planes)
        .map(p => `<option value="${p.id}" ${p.id === selected ? 'selected' : ''}>${p.name}</option>`)
        .join('');
    const playersHtml = compSetupPlayers
      .slice(0, compPlayerCount)
      .map(
        (pl, idx) => `<div class="comp-player-card"><label class="mono">${t('选手 {index} 姓名', {index: idx + 1})}<input type="text" data-comp-name="${idx}" value="${escapeHtml(pl.name)}" maxlength="16"></label><label class="mono">${t('参赛机型')}<select data-comp-plane="${idx}">${planeOptions(pl.plane)}</select></label></div>`,
      )
      .join('');

    shell(
      `<section><div class="section-head"><div><p class="eyebrow">02 / ${t('飞行赛场')} · ${t('正式比赛')}</p><h2>${t('配置本地飞行锦标赛')}</h2><p>${t('同场比赛锁定纸张、克重、材质与确定性风场种子；每人 3 投取最佳有效成绩，隐藏落地预演。')}</p></div><div class="flight-head-tools"><button id="change">${t('返回折纸工坊')}</button></div></div><div class="mode-switch"><button type="button" id="mode-free">${t('自由实验模式')}</button><button type="button" id="mode-comp" class="selected" aria-pressed="true">${t('正式比赛模式')}</button></div><div class="comp-setup"><div class="comp-row"><span>${t('比赛项目：')}</span><button type="button" id="comp-ev-distance" class="${compEvent === 'distance' ? 'selected' : ''}">${t('距离赛（3 投最佳水平距离）')}</button><button type="button" id="comp-ev-duration" class="${compEvent === 'duration' ? 'selected' : ''}">${t('滞空赛（3 投最佳滞空时间）')}</button><button type="button" id="comp-ev-accuracy" class="${compEvent === 'accuracy' ? 'selected' : ''}">${t('精准赛（3 投最佳落靶偏差）')}</button></div><div class="comp-row"><span>${t('参赛人数：')}</span>${([1, 2, 3, 4] as const).map(n => `<button type="button" data-comp-count="${n}" class="${compPlayerCount === n ? 'selected' : ''}">${n === 1 ? t('单人挑战') : t('{count} 人轮流赛', {count: n})}</button>`).join('')}</div><div class="comp-row"><span>${t('本场锁定环境：')}</span><span class="mono">${t(papers[paper].name)} · ${gsm} gsm · ${t(paperGrade(grade).name)} · ${compEvent === 'accuracy' ? `${t('靶线 {target} m', {target: accuracyTargetFromSeed(compSeed).toFixed(1)})} · ` : ''}${t('风场种子 #{seed}（{winds} m/s）', {seed: compSeed, winds: previewWinds.map((w, i) => `R${i + 1}:${w.head >= 0 ? '+' : ''}${w.head.toFixed(1)}±${w.cross.toFixed(1)}`).join(' / ')})}</span><button type="button" id="comp-reroll-seed">${t('换一组风场')}</button></div><div class="comp-row"><span>${t('同场锁定材质：')}</span>${grades.map(g => `<button type="button" data-comp-grade="${g.id}" class="${grade === g.id ? 'selected' : ''}">${t(g.name)}</button>`).join('')}</div><div class="comp-row"><span>${t('正式赛个人最佳：')}</span><span class="mono">${t('距离 {value}', {value: pbDist ? `${pbDist.score.toFixed(1)} m (${escapeHtml(pbDist.playerName)})` : t('暂无')})} · ${t('滞空 {value}', {value: pbDur ? `${pbDur.score.toFixed(1)} s (${escapeHtml(pbDur.playerName)})` : t('暂无')})} · ${t('精准 {value}', {value: pbAcc ? t('距靶 {value}', {value: `${pbAcc.score.toFixed(2)} m (${escapeHtml(pbAcc.playerName)})`}) : t('暂无')})}</span></div><div class="comp-players">${playersHtml}</div><div class="actions"><span>${t('开赛后将锁定机型与风场环境')}</span><button class="primary" id="comp-start">${t('开始正式比赛 →')}</button></div></div></section>`,
    );

    document.querySelector<HTMLButtonElement>('#mode-free')!.onclick = () => {
      clearFlightSession();
      render();
    };
    document.querySelector<HTMLButtonElement>('#change')!.onclick = () => {
      gotoStage('paper');
      render();
    };
    document.querySelector<HTMLButtonElement>('#comp-ev-distance')!.onclick = () => {
      compEvent = 'distance';
      render();
    };
    document.querySelector<HTMLButtonElement>('#comp-ev-duration')!.onclick = () => {
      compEvent = 'duration';
      render();
    };
    document.querySelector<HTMLButtonElement>('#comp-ev-accuracy')!.onclick = () => {
      compEvent = 'accuracy';
      render();
    };
    document.querySelectorAll<HTMLButtonElement>('[data-comp-count]').forEach(
      el =>
        (el.onclick = () => {
          compPlayerCount = Number(el.dataset.compCount) as 1 | 2 | 3 | 4;
          render();
        }),
    );
    document.querySelector<HTMLButtonElement>('#comp-reroll-seed')!.onclick = () => {
      compSeed = Math.floor(100000 + Math.random() * 899999);
      render();
    };
    document.querySelectorAll<HTMLButtonElement>('[data-comp-grade]').forEach(
      el =>
        (el.onclick = () => {
          const id = el.dataset.compGrade;
          if (!isPaperGradeId(id)) return;
          grade = id;
          render();
        }),
    );
    document.querySelectorAll<HTMLInputElement>('[data-comp-name]').forEach(
      el =>
        (el.oninput = () => {
          const idx = Number(el.dataset.compName);
          compSetupPlayers[idx].name = el.value;
        }),
    );
    document.querySelectorAll<HTMLSelectElement>('[data-comp-plane]').forEach(
      el =>
        (el.onchange = () => {
          const idx = Number(el.dataset.compPlane);
          compSetupPlayers[idx].plane = el.value as PlaneId;
        }),
    );
    document.querySelector<HTMLButtonElement>('#comp-start')!.onclick = () => {
      clearFlightSession();
      activeMatch = createCompetitionMatch({
        event: compEvent,
        paper: papers[paper].id,
        gsm,
        grade,
        seed: compSeed,
        players: compSetupPlayers.slice(0, compPlayerCount).map((p, i) => ({
          id: `p${i + 1}`,
          name: p.name.trim() || t('选手 {index}', {index: i + 1}),
          plane: p.plane,
        })),
      });
      flightMode = 'competition';
      compNewPb = false;
      const firstPlane = planes[activeMatch.players[0].plane];
      angle = firstPlane.recommendation.angle;
      speed = firstPlane.recommendation.speed;
      render();
    };
    return;
  }

  // 自由设计机型:由设计台折序合成,仅限自由实验模式(正式比赛仍用预设机型)
  const designProgram = flightDesign ? designToSteps(flightDesign) : null;
  const activePlaneDef = designProgram
    ? {
        id: FREESTYLE_PLANE_ID as PlaneId,
        name: flightDesign!.name,
        steps: designProgram,
        description: '',
        recommendation: {angle: 20, speed: 15, note: t('自由设计机型：建议先以 15°–20° 仰角、中速试探，再按弹道微调。')},
      }
    : planes[activePlaneId];
  // Phase 04:手折误差以折痕偏移进入真实几何;调校以翼面投影进入气动
  const usesWorkshopFolds = !isOfficialActive && !career && !designProgram;
  const foldQualityForCache = usesWorkshopFolds ? sharedFoldQuality ?? snapshotQuality(activePlaneDef.steps, foldHistory.cursor) : 1;
  const computeKey = JSON.stringify([
    activeSheet.id, activeGsm, activeGrade, activePlaneId, flightDesign,
    usesWorkshopFolds, creaseAdjustments, trim, isOfficialActive, career?.id,
    foldQualityForCache, sharedFoldQuality, FOLD_ENGINE_VERSION, FLIGHT_MODEL_VERSION,
  ]);
  let heavy = renderComputeCache.get(computeKey);
  if (!heavy) {
    const adjustedSteps = usesWorkshopFolds ? adjustProgram(activePlaneDef.steps, creaseAdjustments) : activePlaneDef.steps;
    const foldState = replay(activeSheet, adjustedSteps.length, adjustedSteps);
    const baseAero = extract(foldState, activeGsm);
    const aero = isOfficialActive || career ? baseAero : trimAero(baseAero, trim);
    const stackInfo = foldStackStats(activeSheet, adjustedSteps, adjustedSteps.length);
    heavy = {
      foldState, baseAero, aero,
      metrics: aeroMetrics(aero),
      wingSides: wingSideAnalysis(foldState),
      stackInfo,
      structural: structuralStiffness(materialProfile(activeGrade, activeGsm), stackInfo.maxStackLayers),
      foldQuality: foldQualityForCache,
      options: simOptions(activeGrade, activeGsm, foldQualityForCache),
    };
    renderComputeCache.set(computeKey, heavy);
    if (renderComputeCache.size > 16) renderComputeCache.delete(renderComputeCache.keys().next().value!);
  }
  const {foldState, baseAero, aero, metrics, wingSides, stackInfo, structural, foldQuality, options} = heavy;
  lastViewFaces = foldState.viewFaces3d ?? foldState.massFaces3d ?? null;
  const launchConfig: ThrowConfig = buildThrowConfig();
  const lockedLaunch = career?.angle !== undefined || career?.speed !== undefined;
  let preview = simulate(aero, {angle: launchConfig.angle, speed: launchConfig.speed, wind: launchConfig.wind, crosswind: launchConfig.crosswind}, options);
  const analysis = analyzeFlight(flight ?? preview, aero, launchConfig, previousFlight);
  const officialResultNote = !isOfficialActive
    ? ''
    : compLastRecord
    ? compLastRecord.valid
      ? t('本投有效成绩：{score} {unit}{note}', {score: compLastRecord.score!.toFixed(2), unit: activeMatch!.event === 'duration' ? 's' : 'm', note: activeMatch!.event === 'accuracy' ? t('（距靶）') : ''})
      : t('本投无效：{reason}', {reason: t(String(compLastRecord.invalidReason))})
    : activeMatch!.event === 'accuracy'
      ? t('将落点投到朱红靶线（{target} m）附近，越近越好', {target: activeMatch!.accuracyTarget?.toFixed(1) ?? '?'})
      : t('请拖动蓄力或调整角度与力度后投掷');
  flightViewContext = {
    mode: isOfficialActive ? 'official' : career ? 'career' : 'free',
    challenge: activeChallenge,
    statusDetail: isOfficialActive
      ? activeTurn ? t('第 {round}/{total} 轮', {round: activeTurn.round, total: activeMatch!.rounds}) : t('全部 {rounds} 轮完成', {rounds: activeMatch!.rounds})
      : designProgram ? t('自由设计 · {name}', {name: escapeHtml(flightDesign!.name)}) : t('个人最佳 {best}', {best: bestLabel()}),
    noteText: isOfficialActive ? officialResultNote : career ? careerResultNote || t('落地后结算挑战') : '',
    locks: {
      angle: !isOfficialActive && career?.angle !== undefined,
      speed: !isOfficialActive && career?.speed !== undefined,
      wind: isOfficialActive || !!career,
      crosswind: !!career,
    },
    showShare: !isOfficialActive && !designProgram && !career,
    competitionRecorded: compThrowRecorded,
  };
  const flightViewState = flightView({
    ...flightViewContext,
    flight,
    frame: flight ? playback(flight, currentElapsed(flight)) : null,
    paused: flightPaused,
    slowMotion: playbackRate < 1,
  });
  const sharedMessage =
    !isOfficialActive && sharedResult
      ? t('分享的成绩：{distance} m · {duration} s · 最高 {height} m。', {distance: sharedResult.distance.toFixed(1), duration: sharedResult.duration.toFixed(1), height: sharedResult.height.toFixed(1)}) + (preview.landed && matchesSharedResult(sharedResult, preview) ? t('当前模型可复现。') : t('当前模型结果不同，可能来自其他版本。'))
      : '';

  const compBannerHtml = isOfficialActive
    ? reviewing
      ? `<div class="comp-banner"><div><strong>${t('上一投结果 · 第 {round} 轮 · {plane}', {round: reviewing.round, plane: escapeHtml(reviewing.plane ? t(planes[reviewing.plane].name) : '')})}</strong><br><span>${reviewing.valid ? t('有效成绩 {score} {unit}', {score: reviewing.score!.toFixed(2), unit: activeMatch!.event === 'duration' ? 's' : 'm'}) : t('无效:{reason}', {reason: t(String(reviewing.invalidReason))})} · ${t('风场 {wind} / 侧风 {cross} m/s', {wind: formatSigned(reviewing.launch.wind), cross: formatSigned(reviewing.launch.crosswind)})} · ${t('回放与诊断均使用该投掷的配置')}</span></div><button type="button" id="comp-review-next">${activeMatch!.status === 'finished' ? t('查看冠军结算 →') : t('下一位选手 →')}</button></div>`
      : activeTurn
      ? `<div class="comp-banner"><div><strong>${t('第 {round} / {total} 轮 · {name}（{plane}）', {round: activeTurn.round, total: activeMatch!.rounds, name: escapeHtml(activeTurn.player.name), plane: t(activePlaneDef.name)})}</strong><br><span>${activeMatch!.event === 'distance' ? t('距离赛') : activeMatch!.event === 'accuracy' ? t('精准赛 · 靶线 {target} m', {target: activeMatch!.accuracyTarget?.toFixed(1) ?? '?'}) : t('滞空赛')} · ${t('锁定环境 {paper} {gsm}g {grade}', {paper: activeSheet.name, gsm: activeGsm, grade: paperGrade(activeGrade).name})} · ${t('本轮风场 {wind} / 侧风 {cross} m/s · 种子 #{seed}', {wind: formatSigned(activeTurn.wind), cross: formatSigned(activeTurn.crosswind), seed: activeMatch!.seed})}</span></div><button type="button" id="comp-abort">${t('中途退赛')}</button></div>`
      : `<div class="comp-banner"><div><strong>${t('全部 {rounds} 轮投掷已完成！', {rounds: activeMatch!.rounds})}</strong><br><span>${t('点击下方「查看冠军结算 →」进入排行榜与轨迹对比')}</span></div><button type="button" id="comp-abort">${t('返回配置')}</button></div>`
    : '';

  const liveStandingsHtml = isOfficialActive
    ? `<div class="comp-board"><h3>${t('当前实时排名')}</h3><table class="standings-table"><thead><tr><th>${t('排名')}</th><th>${t('选手')}</th><th>${t('机型')}</th><th>${t('已投')}</th><th>${t('最佳有效成绩')}</th></tr></thead><tbody>${computeStandings(activeMatch!)
        .map(
          s =>
            `<tr class="${s.rank === 1 && s.bestScore !== null ? 'leader' : ''}"><td class="mono">${s.bestScore === null ? '—' : s.tied ? `T${s.rank}` : `#${s.rank}`}</td><td>${escapeHtml(s.player.name)}</td><td>${t(planes[s.player.plane].name)}</td><td class="mono">${s.throws.length} / ${activeMatch!.rounds}</td><td class="mono">${s.bestScore !== null ? `${s.bestScore.toFixed(2)} ${activeMatch!.event === 'duration' ? 's' : 'm'}` : '—'}</td></tr>`,
        )
        .join('')}</tbody></table></div>`
    : '';

  const nextTurnActionHtml =
    isOfficialActive && compThrowRecorded && activeMatch
      ? `<button class="primary" id="comp-next-turn">${activeMatch.status === 'finished' ? t('查看冠军结算 →') : t('下一位选手 / 下一投 →')}</button>`
      : `<button class="primary" id="throw"${flightViewState.buttons.throw.disabled ? ' disabled' : ''}>${flightViewState.buttons.throw.label}</button>`;

  shell(
    `<section class="play-panel flight-panel">
      <div class="section-head"><div><p class="eyebrow">${t('试飞场')}${isOfficialActive ? ' · ' + t('正式比赛') : career ? ' · ' + t('生涯挑战') : ''}</p><h2>${isOfficialActive ? (activeTurn ? `${escapeHtml(activeTurn.player.name)} ${t('上场投掷')}` : t('本场比赛投掷结束')) : career ? `${t('生涯挑战')} · ${t(career.title)}` : t('给它一次飞行')}</h2><p>${t(activeSheet.name)} · ${activeGsm} gsm · ${t(paperGrade(activeGrade).name)} · ${escapeHtml(t(activePlaneDef.name))}</p></div>
      <div class="flight-head-tools"><button type="button" id="toggle-topview" class="${topView ? 'selected' : ''}" aria-pressed="${topView}">${t('俯视：{state}', {state: topView ? t('开') : t('关')})}</button><button type="button" id="toggle-3d" class="${use3D ? 'selected' : ''}" aria-pressed="${use3D}">${t('三维视图：{state}', {state: use3D ? t('开') : t('关')})}</button><button type="button" id="toggle-camera" class="${followCamera ? 'selected' : ''}" aria-pressed="${followCamera}">${t('跟随相机：{state}', {state: followCamera ? t('开') : t('关')})}</button>${isOfficialActive ? '' : designProgram ? `<button id="design-return">${t('返回设计台')}</button>` : `<button id="change">${t('换纸重折')}</button>`}</div></div>
      ${!isOfficialActive && !designProgram && !career ? `<div class="mode-switch"><button type="button" id="mode-free" class="selected" aria-pressed="true">${t('自由实验模式')}</button><button type="button" id="mode-comp">${t('正式比赛模式（1–4 人）')}</button></div>` : ''}${career ? `<div class="comp-banner"><div><strong>${t(career.title)}</strong><br><span>${t(career.description)} ${t('目标：{goal}', {goal: careerGoalLabel(career)})} · ${t(planes[career.plane].name)} · ${career.wind !== 0 ? `${t('逆风 {wind} m/s', {wind: career.wind})} · ` : ''}${career.crosswind !== 0 ? `${t('侧风 {crosswind} m/s', {crosswind: career.crosswind})} · ` : ''}${career.event === 'accuracy' && career.angle === undefined ? t('角度与力度由你调整') : t('投掷 {angle}°/{speed} m/s', {angle: String(career.angle), speed: String(career.speed)})}</span></div></div>` : ''}
      ${compBannerHtml}${!isOfficialActive && legacyMessage ? `<p class="legacy-share" role="status">${legacyMessage}</p>` : ''}${sharedMessage ? `<p class="shared-result">${sharedMessage}</p>` : ''}
      <div class="flight-workbench">
      <div class="flight-scene">
      <div class="canvas-wrap flight-canvas"><canvas id="flight" class="${!flight ? 'interactive-fold' : ''} ${use3D ? 'hidden-canvas' : ''}" width="960" height="600" aria-label="${t('飞行轨迹与试飞场')}"></canvas><canvas id="flight3d" class="${use3D ? '' : 'hidden-canvas'}" aria-label="${t('三维飞行视图')}"></canvas><div class="confetti" aria-hidden="true">${Array.from({length: 24}, (_, i) => `<i style="--x:${(i * 41) % 100}%;--delay:${(i % 6) * 0.08}s;--colour:${['var(--paper)', 'var(--mark-red)', 'var(--ink)'][i % 3]}"></i>`).join('')}</div></div>
      <p class="ghost-note">${isOfficialActive ? t('正式比赛已隐藏落地预演虚线：在画布上向后下方拖动蓄力，松手即投掷。') : t('在画布上向后下方拖动蓄力，松手即投掷；也可以在投掷台调好角度和力度，再按投掷。')}</p>
      <div class="flight-status">${flightViewState.status} <span class="mono">${flightViewState.statusDetail}</span></div>
      <div class="results"><div><small>${t('飞行距离')}</small><strong>${flightViewState.results[0]} <em>m</em></strong></div><div><small>${t('滞空时间')}</small><strong>${flightViewState.results[1]} <em>s</em></strong></div><div><small>${t('最高高度')}</small><strong>${flightViewState.results[2]} <em>m</em></strong></div></div>
      <p class="sr-only" id="flight-announcement" role="status"></p>
      ${!isOfficialActive && !career ? `<div class="challenge"><span>${t('选择挑战')}</span><button id="distance-challenge" class="${challenge === 'distance' ? 'selected' : ''}" aria-pressed="${challenge === 'distance'}">${t('距离赛 · {milestone} m 里程碑 / {record} m WR', {milestone: challengeRecordLabels('distance').milestoneLabel, record: challengeRecordLabels('distance').worldRecordLabel})}</button><button id="duration-challenge" class="${challenge === 'duration' ? 'selected' : ''}" aria-pressed="${challenge === 'duration'}">${t('滞空赛 · {milestone} s 里程碑 / {record} s WR', {milestone: challengeRecordLabels('duration').milestoneLabel, record: challengeRecordLabels('duration').worldRecordLabel})}</button><p id="challenge-result">${flightViewState.challengeResult}</p></div>` : career ? `<p id="challenge-result" class="ghost-note">${flightViewState.challengeResult}</p>` : `<p id="challenge-result" class="ghost-note">${officialResultNote}</p>`}</div>
      <div class="launch-panel"><h3>${t('投掷台')}</h3>
      <div class="controls">${slider('angle', t('投掷角度'), 0, 75, angle, '°', flightViewState.inputs.angle)}${slider('speed', t('投掷力度'), 6, 28, speed, ' m/s', flightViewState.inputs.speed)}${isOfficialActive || career ? `<label><span>${t('锁定风速')} <b class="mono">${t('{wind} m/s · 侧风 {cross} m/s', {wind: formatSigned(activeWind), cross: formatSigned(activeCross)})}</b></span><input id="wind" type="range" min="-4" max="4" step="0.5" value="${activeWind}" disabled></label>` : `${slider('wind', t('风速（顺风为正）'), -4, 4, wind, ' m/s', flightViewState.inputs.wind)}${slider('crosswind', t('侧风（右为正）'), -4, 4, crosswind, ' m/s', flightViewState.inputs.crosswind)}`}</div>
      ${!isOfficialActive && !career ? `<div class="wind-presets"><span>${t('风场速设：')}</span>${[-3, 0, 3].map(w => `<button type="button" class="wind-preset ${wind === w ? 'selected' : ''}" data-wind="${w}">${w < 0 ? t('逆风 {wind}', {wind: w}) : w === 0 ? t('无风 0') : t('顺风 +{wind}', {wind: w})} m/s</button>`).join('')}</div><div class="recommendation"><p><b>${t('投掷起点：')}</b>${t(activePlaneDef.recommendation.note)}</p><button id="apply-recommendation">${t('采用建议角度与力度')}</button></div>` : ''}
      <div class="actions">${nextTurnActionHtml}
      ${!isOfficialActive && !designProgram && !career && flightViewState.showShare ? `<button id="share">${t('分享这次配置')}</button>` : ''}${career ? `<button id="career-exit">${t('退出挑战')}</button>` : ''}${flightViewState.buttons.pause.visible ? `<button id="pause-flight"${flightViewState.buttons.pause.disabled ? ' disabled' : ''}>${flightViewState.buttons.pause.label}</button><button id="slow-replay"${flightViewState.buttons.slow.disabled ? ' disabled' : ''}>${flightViewState.buttons.slow.label}</button>` : ''}</div></div></div>
      ${liveStandingsHtml}${!isOfficialActive && !career ? `<details class="physics" id="trim-panel"><summary>${t('机翼调校')}</summary><div class="controls trim-controls">
      ${slider('trim-left', t('左上反角'), -TRIM_LIMITS.dihedral, TRIM_LIMITS.dihedral, trim.dihedralLeft, '°', flightViewState.inputs['trim-left'])}
      ${slider('trim-right', t('右上反角'), -TRIM_LIMITS.dihedral, TRIM_LIMITS.dihedral, trim.dihedralRight, '°', flightViewState.inputs['trim-right'])}
      </div></details>` : ''}
      <details class="physics aero-deep-panel" id="aero-deep-panel"><summary>${t('高级分析：受力矢量、极曲线、轨迹诊断与几何参数')}</summary>
      <div class="flight-head-tools" style="margin:10px 0"><button type="button" id="toggle-forces" class="${showForces ? 'selected' : ''}" aria-pressed="${showForces}">${t('受力矢量：{state}', {state: showForces ? t('开') : t('关')})}</button><button type="button" id="toggle-polar" class="${showPolar ? 'selected' : ''}" aria-pressed="${showPolar}">${t('极曲线图：{state}', {state: showPolar ? t('开') : t('关')})}</button></div>
      <div class="flight-diagnostic" id="flight-diagnostic"><div class="diag-head"><span class="mono diag-regime">${t(analysis.regimeLabel)}</span>${analysis.comparison ? `<span class="mono diag-compare">${tWith(analysis.comparison.summaryKey, analysis.comparison.summary, analysis.comparison.summaryVars)}</span>` : ''}</div><p id="diag-verdict">${tWith(analysis.verdictKey, analysis.verdict, analysis.verdictVars)}</p></div>
      <div id="aero-deep-content"></div>
      <div class="physics-grid" style="margin-top:12px"><span>${t('材质')} <b class="mono">${t(paperGrade(activeGrade).name)}</b></span><span>${t('厚度')} <b class="mono">${(materialProfile(activeGrade, activeGsm).thickness * 1e6).toFixed(0)} µm</b></span><span>${t('折痕利落度')} <b class="mono">${(materialProfile(activeGrade, activeGsm).creaseCrispness * 100).toFixed(0)}%<small>${t('（经验代理）')}</small></b></span><span>${t('折痕质量')} <b class="mono">${(foldQuality * 100).toFixed(0)}%<small>${t('（诊断）')}</small></b></span><span>${t('左翼面积')} <b class="mono">${(wingSides.leftArea * 10000).toFixed(1)} cm²</b></span><span>${t('右翼面积')} <b class="mono">${(wingSides.rightArea * 10000).toFixed(1)} cm²</b></span><span>${t('对称度')} <b class="mono">${((1 - wingSides.asymmetry) * 100).toFixed(1)}%</b></span><span>${t('峰值折层')} <b class="mono">${stackInfo.maxStackLayers} ${t('层')}</b></span><span>${t('结构刚度')} <b class="mono">${(structural.nominal * 1e3).toFixed(2)} mN·m<small>${t('（估算 {low}–{high}）', {low: structural.slip.toExponential(1), high: structural.bonded.toExponential(1)})}</small></b></span><span>${t('质量')} <b class="mono">${(aero.mass * 1000).toFixed(2)} g</b></span><span>${t('翼展')} <b class="mono">${(aero.span * 100).toFixed(1)} cm</b></span><span>${t('翼面积')} <b class="mono">${(aero.wingArea * 10000).toFixed(0)} cm²</b></span><span>${t('展弦比')} <b class="mono">${aero.aspectRatio.toFixed(2)}</b></span><span>${t('重心（距机头）')} <b class="mono">${((aero.cg.y - aero.noseY) * 100).toFixed(1)} cm</b></span><span>${t('静稳定余量')} <b class="mono">${(metrics.staticMargin * 100).toFixed(1)}%</b></span><span>${t('翼载荷')} <b class="mono">${metrics.wingLoading.toFixed(2)} N/m²</b></span><span>${t('龙骨深度')} <b class="mono">${(metrics.keelDepth * 100).toFixed(1)} cm</b></span><span>${t('基准滑翔速')} <b class="mono">${metrics.nominalGlideSpeed.toFixed(1)} m/s</b></span></div></details>
      </section>`,
  );
  applyFlightView(flightViewState);
  const deepPanel = document.querySelector<HTMLDetailsElement>('#aero-deep-panel')!;
  const deepContent = document.querySelector('#aero-deep-content')!;
  const updateDeepAnalysis = () => {
    if (deepPanel.open) {
      deepContent.innerHTML = renderAeroDeepHtml(flight ?? preview, aero, buildThrowConfig(), designProgram ? FREESTYLE_PLANE_ID : activePlaneId);
    }
  };
  deepPanel.ontoggle = updateDeepAnalysis;
  updateDeepAnalysis();

  const launchNow = (launchAngle: number, launchSpeed: number) => {
    if (isOfficialActive && compThrowRecorded) return;
    cancelAnimationFrame(animation);
    sound.activate();
    angle = launchAngle;
    speed = launchSpeed;
    sharedResult = undefined;
    landingSoundPlayed = false;
    celebrated = false;
    careerEvaluated = false;
    flightPaused = false;
    pausedElapsed = 0;
    chargeState = null;
    playbackRate = E2E_PLAYBACK_RATE;
    if (flight) previousFlight = flight;
    activeGhost = isOfficialActive || flightDesign ? null : getGhost(challenge);
    const launchCfg = buildThrowConfig();
    preview = simulate(aero, {angle: launchCfg.angle, speed: launchCfg.speed, wind: launchCfg.wind, crosswind: launchCfg.crosswind}, options);
    flight = preview;
    playStart = performance.now();
    render();
  };

  // Drag-to-charge slingshot throw on the flight canvas (desktop mouse + mobile touch)
  const flightCanvas = document.querySelector<HTMLCanvasElement>('#flight')!;
  let chargePointerId: number | null = null;
  let chargeAnchor: CanvasPoint = {x: 120, y: 420};
  const toFlightCanvasPt = (e: PointerEvent): CanvasPoint => {
    const rect = flightCanvas.getBoundingClientRect();
    return {
      x: ((e.clientX - rect.left) / Math.max(1, rect.width)) * 960,
      y: ((e.clientY - rect.top) / Math.max(1, rect.height)) * 600,
    };
  };
  flightCanvas.onpointerdown = e => {
    // Allow drag-to-charge when ready (no flight) or after previous flight has finished (in free mode)
    if (lockedLaunch || (isOfficialActive && (flight !== null || compThrowRecorded))) return;
    const finished = !flight || reduced.matches || currentElapsed(flight) >= flight.duration;
    if (!finished || chargePointerId !== null) return;
    const pt = toFlightCanvasPt(e);
    if (pt.y > 530) return;
    sound.activate();
    chargePointerId = e.pointerId;
    chargeAnchor = flightLaunchAnchor(preview, null, isOfficialActive ? null : getGhost(challenge), isOfficialActive);
    const anchor = Math.hypot(pt.x - chargeAnchor.x, pt.y - chargeAnchor.y) <= 90 ? chargeAnchor : pt;
    chargeAnchor = anchor;
    const res = mapDragToThrow(chargeAnchor, pt);
    chargeState = {anchor: chargeAnchor, pointer: pt, result: res};
    flightCanvas.classList.add('dragging');
    flightCanvas.setPointerCapture?.(e.pointerId);
    drawFlight(preview, null, aero, currentWind(), activeChallenge, isOfficialActive, currentCross());
  };
  flightCanvas.onpointermove = e => {
    if (chargePointerId !== e.pointerId) return;
    const pt = toFlightCanvasPt(e);
    const res = mapDragToThrow(chargeAnchor, pt);
    chargeState = {anchor: chargeAnchor, pointer: pt, result: res};
    const chargePreview = res.ready && !isOfficialActive
      ? simulate(aero, {angle: res.angle, speed: res.speed, wind: currentWind(), crosswind: currentCross()}, options)
      : preview;
    drawFlight(chargePreview, null, aero, currentWind(), activeChallenge, isOfficialActive, currentCross());
  };
  const endCharge = (e: PointerEvent, cancelled: boolean) => {
    if (chargePointerId !== e.pointerId) return;
    chargePointerId = null;
    flightCanvas.classList.remove('dragging');
    const pt = toFlightCanvasPt(e);
    const res = mapDragToThrow(chargeAnchor, pt);
    chargeState = null;
    if (!cancelled && res.ready) {
      launchNow(res.angle, res.speed);
    } else {
      drawFlight(preview, flight, aero, currentWind(), activeChallenge, isOfficialActive, currentCross());
    }
  };
  flightCanvas.onpointerup = e => endCharge(e, false);
  flightCanvas.onpointercancel = e => endCharge(e, true);

  const modeCompBtn = document.querySelector<HTMLButtonElement>('#mode-comp');
  if (modeCompBtn) {
    modeCompBtn.onclick = () => {
      sound.wind(0);
      clearFlightSession();
      flightMode = 'competition';
      compSetupPlayers[0].plane = plane;
      render();
    };
  }
  const compAbortBtn = document.querySelector<HTMLButtonElement>('#comp-abort');
  if (compAbortBtn) {
    compAbortBtn.onclick = () => {
      sound.wind(0);
      // 中途退赛保留配置页与已中止的比赛对象,其余会话状态统一清理。
      if (activeMatch) activeMatch = abortCompetitionMatch(activeMatch);
      clearFlightSession({keepCompetitionMatch: true});
      render();
    };
  }
  // 回看横幅与操作行的“下一位”按钮共享同一处理器(治理 1.11:e2e 曾抓到重复 ID 死按钮)
  const nextTurnHandler = () => {
    sound.wind(0);
    if (!activeMatch) return;
    flight = null;
    compLastRecord = null;
    compThrowRecorded = false;
    if (activeMatch.status === 'finished') {
      gotoStage('settlement');
    } else {
      const nextT = currentTurn(activeMatch);
      if (nextT) {
        angle = planes[nextT.player.plane].recommendation.angle;
        speed = planes[nextT.player.plane].recommendation.speed;
      }
    }
    render();
  };
  document.querySelectorAll<HTMLButtonElement>('#comp-next-turn, #comp-review-next').forEach(btn => (btn.onclick = nextTurnHandler));

  const careerExitBtn = document.querySelector<HTMLButtonElement>('#career-exit');
  if (careerExitBtn) {
    careerExitBtn.onclick = () => {
      sound.wind(0);
      gotoStage('career');
      render();
    };
  }
  const designReturnBtn = document.querySelector<HTMLButtonElement>('#design-return');
  if (designReturnBtn) {
    designReturnBtn.onclick = () => {
      sound.wind(0);
      gotoStage('design');
      render();
    };
  }
  const toggle3dBtn = document.querySelector<HTMLButtonElement>('#toggle-3d');
  if (toggle3dBtn) {
    toggle3dBtn.onclick = () => {
      use3D = !use3D;
      if (!use3D) {
        view3d?.ctrl.dispose();
        view3d = null;
        render();
        return;
      }
      // 首次开启:按需加载三维模块(代码分割),加载完成前保持 2D
      if (!flight3dModule) {
        toggle3dBtn.textContent = t('三维视图：加载中…');
        import('./render/flight3d')
          .then(m => {
            flight3dModule = m;
            if (stage === 'flight' && use3D && document.querySelector('#flight3d')) render();
          })
          .catch(() => {
            use3D = false;
            if (stage === 'flight') render();
          });
      } else {
        render();
      }
    };
  }
  const topViewBtn = document.querySelector<HTMLButtonElement>('#toggle-topview');
  if (topViewBtn) {
    topViewBtn.onclick = () => {
      topView = !topView;
      topViewBtn.classList.toggle('selected', topView);
      topViewBtn.setAttribute('aria-pressed', String(topView));
      topViewBtn.textContent = t('俯视：{state}', {state: topView ? t('开') : t('关')});
      cancelAnimationFrame(animation);
      drawFlight(preview, flight, aero, currentWind(), activeChallenge, isOfficialActive, currentCross());
    };
  }
  const cameraBtn = document.querySelector<HTMLButtonElement>('#toggle-camera')!;
  cameraBtn.onclick = () => {
    followCamera = !followCamera;
    cameraBtn.classList.toggle('selected', followCamera);
    cameraBtn.setAttribute('aria-pressed', String(followCamera));
    cameraBtn.textContent = t('跟随相机：{state}', {state: followCamera ? t('开') : t('关')});
    cancelAnimationFrame(animation);
    drawFlight(preview, flight, aero, currentWind(), activeChallenge, isOfficialActive, currentCross());
  };
  const forcesBtn = document.querySelector<HTMLButtonElement>('#toggle-forces');
  if (forcesBtn) {
    forcesBtn.onclick = () => {
      showForces = !showForces;
      forcesBtn.classList.toggle('selected', showForces);
      forcesBtn.setAttribute('aria-pressed', String(showForces));
      forcesBtn.textContent = t('受力矢量：{state}', {state: showForces ? t('开') : t('关')});
      cancelAnimationFrame(animation);
      drawFlight(preview, flight, aero, currentWind(), activeChallenge, isOfficialActive, currentCross());
    };
  }
  const polarBtn = document.querySelector<HTMLButtonElement>('#toggle-polar');
  if (polarBtn) {
    polarBtn.onclick = () => {
      showPolar = !showPolar;
      polarBtn.classList.toggle('selected', showPolar);
      polarBtn.setAttribute('aria-pressed', String(showPolar));
      polarBtn.textContent = t('极曲线图：{state}', {state: showPolar ? t('开') : t('关')});
      cancelAnimationFrame(animation);
      drawFlight(preview, flight, aero, currentWind(), activeChallenge, isOfficialActive, currentCross());
    };
  }
  document.querySelectorAll<HTMLButtonElement>('[data-wind]').forEach(
    el =>
      (el.onclick = () => {
        if (isOfficialActive) return;
        wind = Number(el.dataset.wind);
        sharedResult = undefined;
        legacyMessage = '';
        flight = null;
        activeGhost = null;
        sound.wind(0);
        render();
      }),
  );
  const applyRecBtn = document.querySelector<HTMLButtonElement>('#apply-recommendation');
  if (applyRecBtn) {
    applyRecBtn.onclick = () => {
      angle = activePlaneDef.recommendation.angle;
      speed = activePlaneDef.recommendation.speed;
      sharedResult = undefined;
      legacyMessage = '';
      flight = null;
      activeGhost = null;
      render();
      document.querySelector<HTMLButtonElement>('#apply-recommendation')?.focus();
    };
  }
  for (const mode of ['distance', 'duration'] as const) {
    const modeBtn = document.querySelector<HTMLButtonElement>('#' + mode + '-challenge');
    if (modeBtn) {
      modeBtn.onclick = () => {
        challenge = mode;
        flight = null;
        activeGhost = null;
        sound.wind(0);
        render();
      };
    }
  }
  for (const id of ['angle', 'speed', 'wind', 'crosswind', 'trim-left', 'trim-right']) {
    const el = document.querySelector<HTMLInputElement>('#' + id);
    if (!el || el.disabled) continue;
    if (id === 'trim-left' || id === 'trim-right') {
      el.oninput = () => {
        const value = el.closest('label')?.querySelector('b');
        if (value) value.textContent = `${el.value}°`;
      };
      el.onchange = () => {
        const key = id === 'trim-left' ? 'dihedralLeft' : 'dihedralRight';
        trim = validateTrim({...trim, [key]: +el.value});
        flight = null;
        sharedResult = undefined;
        legacyMessage = '';
        render();
      };
      continue;
    }
    el.oninput = () => {
      if (id === 'angle') angle = +el.value;
      if (id === 'speed') speed = +el.value;
      if (id === 'wind') wind = +el.value;
      if (id === 'crosswind') crosswind = +el.value;
      sharedResult = undefined;
      legacyMessage = '';
      if (!isOfficialActive) {
        flight = null;
        activeGhost = null;
      }
      sound.wind(0);
      const value = el.closest('label')?.querySelector('b');
      if (value) value.textContent = el.value + (id === 'angle' ? '°' : ' m/s');
      document.querySelector('.shared-result')?.remove();
      document.querySelector('.legacy-share')?.remove();
      document.querySelector('#flight')?.parentElement?.classList.remove('celebrate');
      const cfg = buildThrowConfig();
      preview = simulate(aero, {angle: cfg.angle, speed: cfg.speed, wind: cfg.wind, crosswind: cfg.crosswind}, options);
      const liveAnalysis = analyzeFlight(preview, aero, cfg, previousFlight);
      const diagRegime = document.querySelector('.diag-regime');
      if (diagRegime) diagRegime.textContent = t(liveAnalysis.regimeLabel);
      const diagVerdict = document.querySelector('#diag-verdict');
      if (diagVerdict) diagVerdict.textContent = tWith(liveAnalysis.verdictKey, liveAnalysis.verdict, liveAnalysis.verdictVars);
      updateDeepAnalysis();
      applyFlightView(currentFlightView(isOfficialActive ? flight : null));
      drawFlight(preview, isOfficialActive ? flight : null, aero, currentWind(), activeChallenge, isOfficialActive, currentCross());
    };
  }
  const throwBtn = document.querySelector<HTMLButtonElement>('#throw');
  if (throwBtn) {
    throwBtn.onclick = () => {
      launchNow(angle, speed);
    };
  }
  const pauseBtn = document.querySelector<HTMLButtonElement>('#pause-flight');
  if (pauseBtn) {
    pauseBtn.onclick = () => {
      if (!flight) return;
      const cur = currentElapsed(flight);
      if (cur >= flight.duration) return;
      if (!flightPaused) {
        pausedElapsed = cur;
        flightPaused = true;
        cancelAnimationFrame(animation);
        sound.wind(0);
      } else {
        flightPaused = false;
        playStart = performance.now() - (pausedElapsed / playbackRate) * 1000;
      }
      applyFlightView(currentFlightView(flight));
      drawFlight(preview, flight, aero, currentWind(), activeChallenge, isOfficialActive, currentCross());
    };
  }
  const slowBtn = document.querySelector<HTMLButtonElement>('#slow-replay');
  if (slowBtn) {
    slowBtn.onclick = () => {
      if (!flight) return;
      cancelAnimationFrame(animation);
      sound.activate();
      landingSoundPlayed = false;
      flightPaused = false;
      pausedElapsed = 0;
      playbackRate = 0.4; // 慢动作回放显式半速以下,与 e2e 提速互斥
      playStart = performance.now();
      render();
    };
  }
  const shareBtn = document.querySelector<HTMLButtonElement>('#share');
  if (shareBtn) {
    shareBtn.onclick = () => {
      const score = resultForShare(
        flight,
        !!flight && (reduced.matches || currentElapsed(flight) >= flight.duration),
        sharedResult,
      );
      const hash = encodeFlight({
        version: 1,
        plane,
        paper: papers[paper].id,
        gsm: gsm as 70 | 80 | 100,
        grade,
        angle,
        speed,
        wind,
        ...(crosswind !== 0 ? {crosswind} : {}),
        ...(foldQuality !== 1 ? {foldQuality} : {}),
        ...(Object.keys(creaseAdjustments).length ? {creases: creaseAdjustments} : {}),
        ...(trim.dihedralLeft !== 0 || trim.dihedralRight !== 0 || trim.trailingEdge !== 0 || trim.winglet !== 0 ? {trim} : {}),
        step: currentPlane().steps.length,
        challenge,
        ...(score ? {result: score} : {}),
      });
      history.replaceState(null, '', hash);
      (navigator.clipboard?.writeText(location.href) ?? Promise.reject()).then(
        () => (shareBtn.textContent = t('链接已复制')),
        () => (shareBtn.textContent = t('请复制地址栏链接')),
      );
    };
  }
  const changeBtn = document.querySelector<HTMLButtonElement>('#change');
  if (changeBtn) {
    changeBtn.onclick = () => {
      sound.wind(0);
      sharedResult = undefined;
      legacyMessage = '';
      gotoStage('paper');
      render();
    };
  }
  drawFlight(preview, flight, aero, currentWind(), activeChallenge, isOfficialActive, currentCross());
  bindHangarHandlers();
}

function advance() {
  clearTimeout(autoTimer);
  if (animating) return;
  sound.activate();
  const program = currentFoldProgram();
  if (foldHistory.cursor.step >= program.length) {
    auto = false;
    render();
    return;
  }
  const animateSingleSubOp = foldHistory.cursor.subOp > 0;
  animating = true;
  render();
  const start = performance.now();
  const duration = reduced.matches ? 0 : animateSingleSubOp ? 500 : 800;
  function tick(now: number) {
    const p = duration ? Math.min(1, (now - start) / duration) : 1;
    drawFold(p, !animateSingleSubOp, program);
    if (p < 1) {
      animation = requestAnimationFrame(tick);
    } else {
      sound.fold();
      const targetCursor = animateSingleSubOp
        ? nextCursor(foldHistory.cursor, program)
        : {step: foldHistory.cursor.step + 1, subOp: 0};
      commitWorkshopFold(targetCursor);
      step = foldHistory.cursor.step;
      foldHint = false;
      dragStatus = 'idle';
      dragProgress = 0;
      if (step >= program.length) auto = false;
      completeFoldAnimation();
      if (auto && step < program.length) {
        autoTimer = window.setTimeout(() => {
          if (auto && stage === 'fold') advance();
        }, 250);
      }
    }
  }
  animation = requestAnimationFrame(tick);
}

function drawFold(progress: number, forceFullStepAnim: boolean, program: ReturnType<typeof currentFoldProgram>) {
  const canvas = document.querySelector<HTMLCanvasElement>('#fold');
  if (!canvas) return;
  const target =
    foldViewMode === 'folded' && foldHistory.cursor.step < program.length
      ? resolveInteractiveTarget(papers[paper], program, foldHistory.cursor)
      : null;
  renderFoldCanvas(canvas, papers[paper], program, foldHistory.cursor.step, progress, gsm, foldViewMode, {
    subOp: forceFullStepAnim ? 0 : foldHistory.cursor.subOp,
    manualMode: manualFoldMode && !forceFullStepAnim,
    showHint: foldHint,
    dragStatus,
    target,
  });
}

/** 自由设计台画布:完成态渲染 + 已画折痕叠加 + 待完成折痕的起点标记。 */
function ensureHangar() {
  if (hangarPlanes) return;
  try {
    const raw = localStorage.getItem(hangarStorageKey) ?? localStorage.getItem(legacyHangarStorageKey);
    const detailed = decodeHangarDetailed(raw);
    hangarPlanes = detailed.planes;
    hangarQuarantined = detailed.rejected;
    hangarCorrupt = Boolean(raw) && detailed.rejected.includes(raw ?? '');
  } catch {
    hangarPlanes = [];
    hangarQuarantined = [];
    hangarCorrupt = false;
    hangarMessage = t('浏览器无法读取机库存档');
  }
}

function persistHangar() {
  ensureHangar();
  let merged = [...(hangarPlanes ?? [])];
  const quarantine = new Set(hangarQuarantined);
  try {
    const raw = localStorage.getItem(hangarStorageKey) ?? localStorage.getItem(legacyHangarStorageKey);
    const remote = decodeHangarDetailed(raw);
    for (const q of remote.rejected) quarantine.add(q);
    for (const plane of remote.planes) {
      if (hangarDeletedIds.has(plane.id)) continue;
      if (merged.some(p => p.id === plane.id)) continue;
      merged = [...merged, plane];
    }
  } catch {
    // 读盘失败不得清空本地隔离区;保留内存快照继续尝试写入。
  }
  const ok = saveHangar(merged, (key, value) => localStorage.setItem(key, value), [...quarantine]);
  if (!ok) hangarMessage = t('机库保存失败：浏览器存储不可用');
  else {
    hangarPlanes = merged;
    hangarQuarantined = [...quarantine];
    hangarDeletedIds.clear();
  }
}

function selectedHangarPlane(): CustomPlane | null {
  return hangarPlanes?.find(p => p.id === hangarSelectedId) ?? null;
}

function saveCurrentDesignToHangar() {
  if (!design) return;
  ensureHangar();
  const selected = selectedHangarPlane();
  const patch = {
    paper: design.sheet,
    gsm,
    grade,
    creases: structuredClone(design.creases),
    trim: structuredClone(trim),
  };
  try {
    const next = selected
      ? revisePlane(selected, patch)
      : createPlane({name: design.name, description: t('由 {paper} 自由设计保存', {paper: t(papers[paper].name)}), ...patch});
    hangarPlanes = upsert(hangarPlanes ?? [], next);
    hangarSelectedId = next.id;
    hangarMessage = selected ? t('已保存为当前机型的新版本') : t('已保存到个人机库');
    persistHangar();
  } catch (error) {
    hangarMessage = error instanceof Error ? t(error.message) : t('保存失败');
  }
}

function hangarPanelHtml(): string {
  ensureHangar();
  const planes = listHangar(hangarPlanes ?? [], {search: hangarSearch});
  const cards = planes.map(p => {
    const v = currentVersion(p);
    return `<button type="button" data-hangar-id="${escapeHtml(p.id)}" class="hangar-card ${p.id === hangarSelectedId ? 'selected' : ''}"><b>${escapeHtml(p.name)}</b><span class="mono">${escapeHtml(t(papers.find(s => s.id === v.paper)?.name ?? v.paper))} · ${v.gsm}g · ${t('{count} 折痕', {count: v.creases.length})}${p.favorite ? ' ★' : ''}</span></button>`;
  }).join('') || `<p>${t('机库为空：把当前设计保存为新机型。')}</p>`;
  const current = selectedHangarPlane();
  let detail = `<p>${t('选择一架机型查看版本历史与事实对比。')}</p>`;
  if (current) {
    const versions = current.versions.map((v, i) =>
      `<li>${t('版本 {index}{current}：{paper} {gsm} g · {creases} 道折痕 · 几何 #{geometry}{migrated}', {index: i + 1, current: v.id === current.currentVersionId ? t('（当前）') : '', paper: escapeHtml(t(papers.find(s => s.id === v.paper)?.name ?? v.paper)), gsm: v.gsm, creases: v.creases.length, geometry: current.geometryVersion - (current.versions.length - 1 - i), migrated: v.migratedFrom ? t(' · 已迁移待校核') : ''})}</li>`).join('');
    const first = current.versions[0];
    const latest = currentVersion(current);
    const diff = first.id !== latest.id ? compareVersions(current, first.id, latest.id) : null;
    detail = `<div class="hangar-detail"><h4>${escapeHtml(current.name)}</h4><p>${escapeHtml(t(current.description))}</p><ol>${versions}</ol>${diff ? `<p class="mono">${t('版本对比：纸张{paper} · 材质{material} · 克重{gsm} · 折痕{creases} · 几何版本 Δ{geometry}', {paper: diff.paperChanged ? t('变') : t('不变'), material: diff.materialChanged ? t('变') : t('不变'), gsm: diff.gsmChanged ? t('变') : t('不变'), creases: `${diff.creaseCountDelta > 0 ? '+' : ''}${diff.creaseCountDelta}`, geometry: diff.geometryVersionDelta})}</p><p class="mono">${escapeHtml(tWith(diff.preview.fromKey, diff.preview.from ?? '', diff.preview.fromVars))} → ${escapeHtml(tWith(diff.preview.toKey, diff.preview.to ?? '', diff.preview.toVars))}</p>` : ''}<div class="actions"><button id="hangar-load">${t('载入当前版本到设计台')}</button><button id="hangar-revise">${t('以当前设计新增版本')}</button><button id="hangar-favorite">${current.favorite ? t('取消收藏') : t('收藏')}</button><button id="hangar-export">${t('导出 JSON')}</button><button id="hangar-delete">${t('删除')}</button></div></div>`;
  }
  const corruptAlert = hangarCorrupt
    ? `<p role="alert">${t('整档机库存档已损坏，原文已隔离；保存新机型不会覆盖它。')}</p>` : '';
  const quarantineHtml = hangarQuarantined.length
    ? `<div class="hangar-quarantine" role="status"><p>${t('隔离存档（未参与飞行，保存时原样保留）')}</p>${hangarQuarantined.map((raw, i) =>
        `<div class="quarantine-row"><code class="mono">${escapeHtml(raw.slice(0, 160))}</code><button type="button" data-quarantine-view="${i}">${t('查看原文')}</button></div>`,
      ).join('')}<button type="button" id="quarantine-drop">${t('丢弃隔离存档')}</button></div>`
    : '';
  return `<section class="hangar-panel"><div class="section-head"><div><p class="eyebrow">${t('个人机库')} · ${t('版本历史')}</p><h3>${t('我的纸飞机')}</h3>${corruptAlert}<p>${t('{count} 架机型', {count: hangarPlanes?.length ?? 0})}${hangarQuarantined.length ? ` · ${t('{count} 条隔离存档未参与飞行', {count: hangarQuarantined.length})}` : ''}${hangarMessage ? ` · ${escapeHtml(hangarMessage)}` : ''}</p></div><div class="fold-head-tools"><button id="hangar-close">${t('关闭机库')}</button></div></div><div class="comp-row"><input id="hangar-search" placeholder="${t('搜索机型')}" value="${escapeHtml(hangarSearch)}"><button id="hangar-save">${t('从当前设计保存/新增版本')}</button></div><div class="hangar-list">${cards}</div><textarea id="hangar-json" rows="3" placeholder="${t('粘贴机型 JSON 后导入，或点导出查看')}">${escapeHtml(hangarJsonDraft)}</textarea><div class="actions"><button id="hangar-import">${t('导入 JSON')}</button><button id="hangar-import-file">${t('导入隔离存档')}</button></div>${quarantineHtml}${detail}</section>`;
}

function bindHangarHandlers() {
  if (!hangarOpen) return;
  document.querySelector<HTMLButtonElement>('#hangar-close')!.onclick = () => { hangarOpen = false; render(); };
  const search = document.querySelector<HTMLInputElement>('#hangar-search')!;
  search.onchange = () => { hangarSearch = search.value; render(); };
  document.querySelector<HTMLButtonElement>('#hangar-save')!.onclick = () => { saveCurrentDesignToHangar(); render(); };
  document.querySelectorAll<HTMLButtonElement>('[data-hangar-id]').forEach(el => el.onclick = () => {
    hangarSelectedId = el.dataset.hangarId ?? null;
    const selected = selectedHangarPlane();
    if (selected) {
      hangarPlanes = upsert(hangarPlanes ?? [], markUsed(selected));
      persistHangar();
    }
    hangarMessage = '';
    render();
  });
  document.querySelector<HTMLButtonElement>('#hangar-import')!.onclick = () => {
    const raw = document.querySelector<HTMLTextAreaElement>('#hangar-json')!.value;
    hangarJsonDraft = raw;
    const result = importPlane(raw);
    if (!result.ok) { hangarMessage = tWith(result.reasonKey, result.reason, result.reasonVars); render(); return; }
    ensureHangar();
    hangarPlanes = upsert(hangarPlanes ?? [], result.plane);
    hangarSelectedId = result.plane.id;
    hangarMessage = t('已导入机型：{name}', {name: result.plane.name});
    persistHangar();
    render();
  };
  document.querySelector<HTMLButtonElement>('#hangar-import-file')!.onclick = () => {
    const raw = document.querySelector<HTMLTextAreaElement>('#hangar-json')!.value;
    if (!raw.trim()) { hangarMessage = t('请先粘贴隔离存档内容'); render(); return; }
    ensureHangar();
    hangarQuarantined = [...hangarQuarantined, raw];
    hangarJsonDraft = '';
    hangarMessage = t('已保留隔离存档（不会参与飞行）');
    persistHangar();
    render();
  };
  document.querySelectorAll<HTMLButtonElement>('[data-quarantine-view]').forEach(el => el.onclick = () => {
    const idx = Number(el.dataset.quarantineView);
    if (!Number.isInteger(idx) || idx < 0 || idx >= hangarQuarantined.length) return;
    hangarJsonDraft = hangarQuarantined[idx];
    hangarMessage = t('已把隔离原文放入文本框；导入前不会参与飞行');
    render();
  });
  const quarantineDrop = document.querySelector<HTMLButtonElement>('#quarantine-drop');
  if (quarantineDrop) {
    quarantineDrop.onclick = () => {
      hangarQuarantined = [];
      hangarCorrupt = false;
      hangarMessage = t('已丢弃隔离存档');
      persistHangar();
      render();
    };
  }
  document.querySelector<HTMLButtonElement>('#hangar-export')!.onclick = () => {
    const current = selectedHangarPlane();
    if (!current) { hangarMessage = t('请先选择机型'); render(); return; }
    hangarJsonDraft = exportPlane(current);
    hangarMessage = t('已导出到文本框');
    render();
  };
  const current = selectedHangarPlane();
  if (!current) return;
  document.querySelector<HTMLButtonElement>('#hangar-load')!.onclick = () => {
    try {
      const v = currentVersion(current);
      design = buildDesign(v.paper, current.name, v.creases);
      paper = Math.max(0, papers.findIndex(s => s.id === v.paper));
      gsm = v.gsm as (typeof weights)[number];
      grade = v.grade;
      trim = {...v.trim};
      designPending = null;
      designError = '';
      hangarOpen = false;
      gotoStage('design');
    } catch (error) {
      hangarMessage = error instanceof Error ? t(error.message) : t('载入失败');
    }
    render();
  };
  document.querySelector<HTMLButtonElement>('#hangar-revise')!.onclick = () => { saveCurrentDesignToHangar(); render(); };
  document.querySelector<HTMLButtonElement>('#hangar-favorite')!.onclick = () => {
    hangarPlanes = upsert(hangarPlanes ?? [], toggleFavorite(current));
    persistHangar();
    render();
  };
  document.querySelector<HTMLButtonElement>('#hangar-delete')!.onclick = () => {
    hangarDeletedIds.add(current.id);
    hangarPlanes = removePlane(hangarPlanes ?? [], current.id);
    hangarSelectedId = null;
    hangarMessage = t('机型已从机库移除');
    persistHangar();
    render();
  };
}

function drawDesignCanvas() {
  const canvas = document.querySelector<HTMLCanvasElement>('#fold');
  if (!canvas || !design) return;
  const sheet = papers[paper];
  const program = designToSteps(design);
  renderFoldCanvas(canvas, sheet, program, program.length, 0, gsm, 'folded', {
    subOp: 0,
    manualMode: false,
    showHint: false,
    dragStatus: 'idle',
    target: null,
  });
  const c = canvas.getContext('2d')!;
  const vp = foldViewport(sheet);
  const toCanvas = (x: number, y: number) => vp.toCanvas(x, y);
  for (const crease of design.creases) {
    const [ax, ay] = crease.a;
    const p1 = toCanvas(ax * sheet.width, ay * sheet.height);
    const p2 = toCanvas(crease.b[0] * sheet.width, crease.b[1] * sheet.height);
    c.save();
    c.strokeStyle = crease.kind === 'valley' ? DESIGN_COLORS.ink : DESIGN_COLORS.markRed;
    c.setLineDash(crease.kind === 'valley' ? [7, 6] : [10, 4, 2, 4]);
    c.lineWidth = 2;
    c.beginPath();
    c.moveTo(p1.x, p1.y);
    c.lineTo(p2.x, p2.y);
    c.stroke();
    c.restore();
  }
  const snapLabels: Record<string, string> = {
    vertex: t('顶点'), 'edge-midpoint': t('边中点'), edge: t('边'), 'crease-intersection': t('折痕交点'),
    crease: t('折痕'), center: t('中心'), axis: t('对称轴'), grid: t('网格'),
  };
  if (designSnap) {
    const p = toCanvas(designSnap.point.x, designSnap.point.y);
    c.save();
    c.strokeStyle = DESIGN_COLORS.gold;
    c.lineWidth = 2.5;
    c.beginPath();
    c.arc(p.x, p.y, 11, 0, Math.PI * 2);
    c.stroke();
    c.fillStyle = DESIGN_COLORS.gold;
    c.font = '13px "LXGW WenKai", sans-serif';
    c.fillText(t('吸附：{label}', {label: snapLabels[designSnap.kind] ?? designSnap.kind}), p.x + 14, p.y - 12);
    c.restore();
  }
  if (designPending) {
    const p = toCanvas(designPending.x, designPending.y);
    c.save();
    c.strokeStyle = DESIGN_COLORS.gold;
    c.lineWidth = 2.5;
    c.beginPath();
    c.arc(p.x, p.y, 9, 0, Math.PI * 2);
    c.stroke();
    c.fillStyle = DESIGN_COLORS.gold;
    c.beginPath();
    c.arc(p.x, p.y, 3, 0, Math.PI * 2);
    c.fill();
    c.restore();
  }
}



function currentElapsed(actual: Flight): number {
  if (reduced.matches) return actual.duration;
  if (flightPaused) return Math.min(actual.duration, pausedElapsed);
  return Math.min(actual.duration, ((performance.now() - playStart) / 1000) * playbackRate);
}

function drawFlight(
  preview: Flight,
  actual: Flight | null,
  aero?: Aero,
  activeWind = wind,
  activeChallenge: Challenge = challenge,
  hidePreview = false,
  activeCross = crosswind,
) {
  const canvas = document.querySelector<HTMLCanvasElement>('#flight');
  if (!canvas) return;
  const ghost = hidePreview || flightDesign ? null : actual ? activeGhost : getGhost(activeChallenge);
  const elapsed = actual ? currentElapsed(actual) : 0;
  let showing3d = false;
  if (use3D) {
    // 三维视图:独立 canvas,WebGL 不可用时回退 2D
    const canvas3d = document.querySelector<HTMLCanvasElement>('#flight3d');
    if (canvas3d) {
      if (flight3dModule && view3d?.canvas !== canvas3d) {
        view3d?.ctrl.dispose();
        const ctrl = flight3dModule?.createFlight3DView(canvas3d) ?? null;
        view3d = ctrl ? {canvas: canvas3d, ctrl} : null;
        if (ctrl) {
          ctrl.resize();
          ctrl.setPlane(lastViewFaces ?? []);
        }
        if (!ctrl) {
          use3D = false;
          const toggle = document.querySelector<HTMLButtonElement>('#toggle-3d');
          if (toggle) {
            toggle.textContent = t('此浏览器无法开启三维视图');
            toggle.classList.remove('selected');
            toggle.setAttribute('aria-pressed', 'false');
          }
        }
      }
      if (view3d) {
        showing3d = true;
        view3d.ctrl.setTrajectory(actual, hidePreview ? null : preview, ghost, elapsed);
      }
      canvas3d.classList.toggle('hidden-canvas', !showing3d);
      canvas.classList.toggle('hidden-canvas', showing3d);
    }
  }
  if (!showing3d) {
    renderFlightCanvas(
      canvas,
      preview,
      actual,
      ghost,
      activeChallenge,
      elapsed,
      {angle, speed, wind: activeWind, crosswind: activeCross},
      aero,
      showForces,
      showPolar,
      {followCamera, chargeState, paused: flightPaused, hidePreview, topView, accuracyTarget: accuracyTargetDisplay},
    );
  }
  if (actual) {
    updateFlightFeedback(actual, elapsed, activeWind, hidePreview);
    if (elapsed < actual.duration && !flightPaused) {
      animation = requestAnimationFrame(() =>
        drawFlight(preview, actual, aero, activeWind, activeChallenge, hidePreview, activeCross),
      );
    }
  }
}

// 治理 1.10:页面转入后台时暂停飞行回放并停风声;恢复后保持暂停由玩家继续
document.addEventListener('visibilitychange', () => {
  if (document.hidden && stage === 'flight' && flight && !flightPaused && !reduced.matches) {
    pausedElapsed = currentElapsed(flight);
    flightPaused = true;
    cancelAnimationFrame(animation);
    sound.wind(0);
    applyFlightView(currentFlightView(flight));
  }
});

function isTypingTarget(): boolean {
  const el = document.activeElement;
  return !!el && (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || (el as HTMLElement).isContentEditable);
}

/** 跨标签页缓存刷新:localStorage 的 storage 事件不会在写入标签自身触发。 */
function onStorageChanged(event: StorageEvent) {
  try {
    if (event.storageArea !== localStorage) return;
    const key = event.key;
    if (key === null) {
      workshopDraft = null;
      workshopDraftSaved = false;
      hangarPlanes = null;
      hangarQuarantined = [];
      hangarCorrupt = false;
      for (const ghostKey of Object.keys(ghosts)) delete ghosts[ghostKey];
      activeGhost = null;
      careerState = createCareerState();
      careerNeedsReset = false;
    } else if (key === foldDraftKey) {
      workshopDraft = decodeWorkshopDraft(event.newValue);
      workshopDraftSaved = workshopDraft !== null;
    } else if (key === hangarStorageKey || key === legacyHangarStorageKey) {
      hangarPlanes = null;
      hangarQuarantined = [];
      hangarCorrupt = false;
      if (hangarOpen) ensureHangar();
    } else if (key === careerStorageKey) {
      // 进行中的关卡不覆盖内存进度;未开局时才允许另一标签的存档生效。
      if (!careerActive) {
        const migrated = migrateCareer(event.newValue);
        if (migrated.state) careerState = migrated.state;
        careerNeedsReset = migrated.needsReset;
      }
    } else if (key.startsWith(`foldfly-ghost-v${GHOST_VERSION}-`)) {
      delete ghosts[key];
      activeGhost = null;
    } else if (key === LANG_STORAGE_KEY) {
      if (event.newValue === 'en' || event.newValue === 'zh') setLanguage(event.newValue);
      return;
    } else {
      return;
    }
  } catch {
    return;
  }
  if (animating) { storageRenderPending = true; return; }
  if (stage === 'flight' || isTypingTarget()) return;
  render();
}
window.addEventListener('storage', onStorageChanged);

// 启动时读取生涯存档(未知版本提示重置,不静默改档;存储不可用时降级为空状态)
{
  let rawCareer: string | null = null;
  try {
    rawCareer = localStorage.getItem(careerStorageKey);
  } catch {
    careerNeedsReset = true;
  }
  const migrated = migrateCareer(rawCareer);
  if (migrated.state) careerState = migrated.state;
  careerNeedsReset = careerNeedsReset || migrated.needsReset;
}

render();

/** 动态调用点复用同一上下文与同一纯函数。 */
function currentFlightView(activeFlight: Flight | null): FlightViewResult {
  const fallback: FlightViewContext = {
    mode: 'free', challenge, statusDetail: t('个人最佳 {best}', {best: bestLabel()}), noteText: '',
    locks: {angle: false, speed: false, wind: false, crosswind: false}, showShare: true, competitionRecorded: false,
  };
  return flightView({
    ...(flightViewContext ?? fallback),
    flight: activeFlight,
    frame: activeFlight ? playback(activeFlight, currentElapsed(activeFlight)) : null,
    paused: flightPaused,
    slowMotion: playbackRate < 1,
  });
}

/** 只做 DOM patch:所有状态/文案/禁用规则由 flightView() 决定。 */
function applyFlightView(view: FlightViewResult) {
  const setButton = (selector: string, spec: {label: string; disabled: boolean; visible: boolean}) => {
    const el = document.querySelector<HTMLButtonElement>(selector);
    if (!el) return;
    el.textContent = spec.label;
    el.disabled = spec.disabled;
    el.hidden = !spec.visible;
  };
  setButton('#throw', view.buttons.throw);
  setButton('#pause-flight', view.buttons.pause);
  setButton('#slow-replay', view.buttons.slow);
  for (const [id, disabled] of Object.entries(view.inputs)) {
    const el = document.querySelector<HTMLInputElement>(`#${id}`);
    if (el) el.disabled = disabled;
  }
  document.querySelectorAll<HTMLButtonElement>('.challenge button, .recommendation button, .wind-presets button, #share')
    .forEach(el => (el.disabled = view.buttons.auxDisabled));
  const status = document.querySelector('.flight-status');
  if (status) {
    const first = status.firstChild;
    const text = document.createTextNode(`${view.status} `);
    if (first && first.nodeType === Node.TEXT_NODE) status.replaceChild(text, first);
    else status.insertBefore(text, status.firstChild);
    const detail = status.querySelector('span.mono');
    if (detail && detail.innerHTML !== view.statusDetail) detail.innerHTML = view.statusDetail;
  }
  const numbers = document.querySelectorAll('.results strong');
  const units = ['m', 's', 'm'];
  view.results.forEach((value, i) => {
    const node = numbers[i];
    if (!node) return;
    const html = `${value} <em>${units[i]}</em>`;
    if (node.innerHTML !== html) node.innerHTML = html;
  });
  const result = document.querySelector('#challenge-result');
  if (result && result.textContent !== view.challengeResult) result.textContent = view.challengeResult;
  const announcement = document.querySelector('#flight-announcement');
  if (announcement && announcement.textContent !== view.announcement) announcement.textContent = view.announcement;
}

function updateFlightFeedback(actual: Flight, elapsed: number, activeWind = wind, isOfficial = false) {
  const frame = playback(actual, elapsed);
  const done = frame.finished;
  sound.wind(done ? 0 : airSpeedAt(actual.samples, elapsed, activeWind));
  if (done && actual.landed && !landingSoundPlayed) {
    sound.land();
    landingSoundPlayed = true;
  }

  // Commit official competition throw once upon landing
  if (done && isOfficial && activeMatch && activeMatch.status === 'in-progress' && !compThrowRecorded) {
    const turn = currentTurn(activeMatch);
    if (turn) {
      const committed = recordCompetitionThrow(activeMatch, {angle, speed, wind: turn.wind, crosswind: turn.crosswind}, actual);
      activeMatch = committed.match;
      compLastRecord = committed.record;
      compThrowRecorded = true;
      compThrowFlights.set(`${turn.player.id}-${turn.round}`, actual);
      if (activeMatch.status === 'finished') {
        compNewPb = saveCompetitionPbIfBetter(activeMatch);
      }
      render();
      return;
    }
  }

  if (!isOfficial && done && actual.landed && !celebrated && challengeResult(challenge, actual).beaten) {
    celebrated = true;
    if (!reduced.matches) document.querySelector('#flight')?.parentElement?.classList.add('celebrate');
  }
  // 生涯关卡不是自由挑战:其成绩只写 careerState,不能污染全局自由幽灵/PB。
  if (!isOfficial && !careerActive && !flightDesign && done && actual.landed) {
    const key = ghostStorageKey(plane, challenge);
    const old = getGhost(challenge);
    const updated = bestFlight(challenge, old, actual);
    if (updated && updated !== old) {
      ghosts[key] = updated;
      try {
        localStorage.setItem(key, encodeGhost(challenge, updated));
      } catch {}
    }
    // PB 在本次落地后变化:同步状态详情再交给 applyFlightView 做 DOM patch。
    if (flightViewContext) flightViewContext.statusDetail = t('个人最佳 {best}', {best: bestLabel()});
  }
  // 生涯结算:达标写入存档并庆祝,未达标给出差距提示
  if (done && careerActive && actual.landed && !careerEvaluated) {
    careerEvaluated = true;
    const c = careerActive;
    const score = c.event === 'distance' ? actual.distance : c.event === 'duration' ? actual.duration : accuracyMiss(actual.distance, actual.drift, c.targetLine ?? 0);
    const unit = c.event === 'duration' ? ' s' : ' m';
    const goal = careerGoalLabel(c);
    if (isChallengeMet(c, actual.landed, score)) {
      careerState = completeChallenge(careerState, c, score);
      try {
        localStorage.setItem(careerStorageKey, encodeCareer(careerState));
        careerSaveFailed = false;
      } catch {
        careerSaveFailed = true;
      }
      if (!reduced.matches) document.querySelector('#flight')?.parentElement?.classList.add('celebrate');
      careerResultNote = t('关卡完成!本次 {score}{unit}{accuracy},目标 {goal} · 已写入生涯进度,回生涯页继续下一关', {score: score.toFixed(2), unit, accuracy: c.event === 'accuracy' ? t('(距靶)') : '', goal});
    } else {
      careerResultNote = t('未达标:本次 {score}{unit}{accuracy},目标 {goal} · 调整后再试', {score: score.toFixed(2), unit, accuracy: c.event === 'accuracy' ? t('(距靶)') : '', goal});
    }
    if (flightViewContext) flightViewContext.noteText = careerResultNote || t('落地后结算挑战');
  }
  // 所有展示与禁用规则统一由 flightView() 推导;音效/存档/结算副作用已在上方完成。
  if (flightViewContext) applyFlightView(flightView({...flightViewContext, flight: actual, frame, paused: flightPaused, slowMotion: playbackRate < 1}));
}
