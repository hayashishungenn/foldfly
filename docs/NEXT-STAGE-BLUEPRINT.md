# 下一阶段任务书 — 新指令 Phase 08「运行时健壮性与状态收口」

> 2026-11-30。基于对 `phase07-closeout` 工作区的四路并行深度审查（架构边界、健壮性、规范/硬编码、GitHub 标杆）与二次代码核对。任务书既是审查结论，也是下一迭代的执行清单；本文件写完后立即从 P0-1 开始落地。
>
> **路径口径（§5 归属 G10/G11 随 UI/游戏迁移改写）**：已迁移模块对应 `internal/fold`（引擎/几何/拓扑）、`internal/aero` + `internal/aero/flight3d` + `cmd/tools/calibrate`、`internal/paper` + `internal/paperdata`、`internal/game/*`、`internal/i18n` + `data/i18n`、`internal/ui`/`internal/theme`、`internal/render2d`、`internal/audio`、`internal/app` + `cmd/foldflyapp`；机型折序在 `data/planes/*.steps.json` + `internal/fold/planes.go`。`polar.ts`/`diagnostics.ts`/`freestyle.ts`/`snap.ts`/`flight-check.ts`/`history-io.ts`/`animate.ts` 与设计台 UI 尚未迁移，保留 TS 基线路径；下文各 R 项的具体行号是 TS/v6 基线历史证据，不按 Go 行号重写。历史成绩、target 与区间不因路径改写变动。

## 一、深度代码审查结论

### 1.1 边界核查（保留项）

- `src/fold/`、`src/aero/`、`src/paper/` 仍无 DOM/Canvas/WebGL/localStorage 运行时依赖；`three` 只在 `src/render/flight3d.ts`，`tests/render-boundary.test.ts` 守门。
- 机型为数据文件（`src/fold/planes/*.ts`），气动力由几何 + 克重经 `extract.ts` 计算，没有 `planeId` 旁路。
- 全仓相对 import 图无环；`src/game/winds.ts` 已切断 `accuracy ↔ competition` 循环。
- 六锚点与 3D v2 矩阵仍逐位稳定，不能借本阶段重构重新拟合。

### 1.2 P0 缺陷（可复现，逐条核对）

**R-01 `#design=` 恶意/不兼容折序让启动期界面变“死壳”** — `src/main.ts:403-418`、`src/main.ts:647`、`src/fold/freestyle.ts:92-103`、`src/fold/engine.ts:126-137`
`decodeDesign()` 只验 JSON 形状与可选签名，不验证折序能否被引擎重放。带 `open:true` 的横向折痕会生成 `openToStep:0`，`replay()` 抛错；异常发生在模块顶层 `render()` 的 `shell()` 之后、事件绑定之前，外壳显示但所有按钮失效。

```ts
function readSharedDesign(hash: string): FreestyleDesign | null {
  if (!hash.startsWith('#design=')) return null;
  try {
    const design = decodeDesign(decodeURIComponent(hash.slice(8)));
    if (!design) return null;
    const sheet = papers.find(p => p.id === design.sheet);
    if (!sheet) return null;
    const steps = designToSteps(design);
    replay(sheet, steps.length, steps); // 启动前预检，异常在此被 catch
    return design;
  } catch {
    return null; // → invalidDesign 提示，不让异常穿透 render()
  }
}
```

**R-02 动画中切换语言造成永久软锁（本轮 i18n 接线引入）** — `src/main.ts:106-109`、`:506`、`:909-933`、`:1812-1841`
`onLanguageChange` 直接调用 `render()`，而 `render()` 无条件 `cancelAnimationFrame(animation)`；唯一负责把 `animating` 复位的 rAF 回调被取消，此后 `#back/#redo/#finish-fold/#next` 全部禁用或提前返回。只能刷新页面且丢失未提交折痕。

```ts
let deferredLanguageRender = false;
onLanguageChange(() => {
  document.title = t('一纸冲天 FoldFly');
  if (animating) { deferredLanguageRender = true; return; }
  render();
});
// 在 snapTick / advance().tick 完成分支的统一出口：
animating = false;
if (deferredLanguageRender) { deferredLanguageRender = false; render(); return; }
render();
```

**R-03 四个飞行模式标志没有统一出口，`careerActive` 可隐形接管自由飞行** — `src/main.ts:213`、`:276-293`、`:622`、`:783`、`:1785-1795`、`:2214-2232`
`careerActive` / `flightDesign` / `activeMatch` / `flightMode` 共同决定会话，但只有 `#career-exit` 清除 `careerActive`。生涯 →「换纸重折」→ 自由设计 → 试飞，会显示自由设计机型却用生涯锁定参数求解，并把成绩写进生涯进度。

```ts
function clearFlightSession() {
  careerActive = null;
  flightDesign = null;
  activeMatch = null;
  flightMode = 'free';
  flight = null;
  previousFlight = null;
  careerEvaluated = false;
  compThrowRecorded = false;
  compLastRecord = null;
  compThrowFlights.clear();
}
// gotoStage() 首行、#change / #comp-go-workshop / #design-back 统一调用；
// #career-play / #design-fly / #comp-start 赋值前先调用。
```

**R-04 生涯成绩污染自由挑战幽灵** — `src/main.ts:2198-2211`、`:622-635`、`:384-395`
写入守卫只有 `!isOfficial && !flightDesign && done && actual.landed`，生涯关卡 `isOfficialActive=false` 且未设 `flightDesign`，于是用全局 `plane` + 上次自由挑战的 `challenge` 写入 `ghostStorageKey`。自由 PB、纪录墙、`challengeResult` 庆祝全部被污染。

```ts
if (!isOfficial && !careerActive && !flightDesign && done && actual.landed) {
  const old = getGhost(challenge);
  const updated = bestFlight(challenge, old, actual);
  if (updated && updated !== old) {
    ghosts[ghostStorageKey(plane, challenge)] = updated;
    try { localStorage.setItem(ghostStorageKey(plane, challenge), encodeGhost(challenge, updated)); } catch {}
  }
}
```

**R-05 幽灵存档可选遥测字段未校验，篡改后 render 抛 TypeError** — `src/game/ghost.ts:29-38`、`src/render/flight2d.ts:49-54,177`
`decodeGhost()` 只校验 `t/x/y/pitch`，`samples[i].z = "x"` 可通过；`renderFlightCanvas()` 对字符串调用 `toFixed()`，异常发生在事件绑定前形成死界面。

```ts
const optional = ['z','psi','phi','vx','vy','vz','alpha','beta','airSpeed','q','cl','cd','ax','ay','az'] as const;
for (const s of f.samples) {
  if (!s || ![s.t, s.x, s.y, s.pitch].every(Number.isFinite)) return null;
  for (const field of optional) {
    const v = (s as Record<string, unknown>)[field];
    if (v !== undefined && (typeof v !== 'number' || !Number.isFinite(v))) return null;
  }
}
```

**R-06 机库整档 JSON 损坏被静默清空并覆写** — `src/game/hangar.ts:18-37`、`src/main.ts:1861-1877`
`decodeHangarDetailed()` 的 `catch` 返回 `{planes: [], rejected: []}`，UI 显示“机库为空”，下一次保存用空数组覆盖原始字节。与设计声明的隔离区语义相反。

```ts
try { data = JSON.parse(raw); }
catch { return {planes: [], rejected: [raw]}; } // 保留原文，UI 提示且不静默抹掉
```

**R-07 机库导入的 trim 用 ±90 自造规则，载入后 physics 抛错** — `src/game/custom-plane.ts:109-114`、`src/paper/trim.ts:28-38`、`src/main.ts:1974-1989`
`validTrim()` 接受 `dihedralLeft=45`，权威 `validateTrim()` 限制 ±20°；载入后 `trimAero()` 抛错，整页无错误边界。

```ts
import {validateTrim, type TrimConfig} from '../paper/trim';
function validTrim(t: unknown): boolean {
  if (!t || typeof t !== 'object') return false;
  const v = t as Record<string, unknown>;
  try {
    validateTrim({
      dihedralLeft: v.dihedralLeft, dihedralRight: v.dihedralRight,
      winglet: v.winglet, trailingEdge: v.trailingEdge,
    } as TrimConfig);
    return true;
  } catch { return false; }
}
```

**R-08 成就正则排除 `mach5`，88 m 成就永不解锁** — `src/game/achievements.ts:86`
`/-v\d+-([a-z]+)-(distance|duration)-/` 不匹配含数字的机型 ID；同时键名 `'foldfly-career-v1'`、`'foldfly.competition.pb.v1.'` 等与导出常量重复。

```ts
const GHOST_PREFIX = `foldfly-ghost-v${GHOST_VERSION}-`;
if (key.startsWith(GHOST_PREFIX)) {
  if (!key.endsWith(`-a${FLIGHT_MODEL_VERSION}`)) continue;
  const m = key.slice(GHOST_PREFIX.length).match(/^([a-z0-9]+)-(distance|duration)-/);
  if (!m || key !== ghostStorageKey(m[1] as PlaneId, m[2] as 'distance' | 'duration')) continue;
  // 再按 data.mode / data.flight 聚合
}
```

**R-09 渲染重算缓存键漏掉折痕质量** — `src/main.ts:1309-1332`
键含 `creaseAdjustments`（仅端点偏移）但不含 `snapshotQuality()` / `sharedFoldQuality`；`edit` 常只有 `{score}` 而无 `offset`，同机型同纸张折两次质量不同却命中同一缓存，预演/成绩按旧质量计算。

```ts
const foldQuality = usesWorkshopFolds
  ? sharedFoldQuality ?? snapshotQuality(activePlaneDef.steps, foldHistory.cursor)
  : 1;
const computeKey = JSON.stringify([
  activeSheet.id, activeGsm, activeGrade, activePlaneId, flightDesign,
  usesWorkshopFolds, creaseAdjustments, trim, isOfficialActive, career?.id,
  foldQuality, sharedFoldQuality, FOLD_ENGINE_VERSION, FLIGHT_MODEL_VERSION,
]);
```

**R-10 气动经验公式双写** — `src/aero/integrator.ts:189-233` 与 `src/aero/solver.ts:246-280`
20+ 个经验系数与整段公式逐行复制。G5a 只统一了门控；改任一份会让积分轨迹与遥测/极曲线/受力矢量静默分叉，而模型版本只升一次。

```ts
// src/aero/empirical.ts（新）：原样搬运一份，保持浮点运算顺序
export function empiricalCorrections(input: {
  v: number; alpha: number; gamma: number; alt: number; q: number; rate: number;
  vx: number; vy: number; aero: Aero; gates: SolverGates; mass: number;
}) { /* 返回 {clCamber, trim, cd0Clean, eOswald, cdBlend, effectiveRate} */ }
// integrator 快速路径与 solveAero 都只调用它，不再各自展开公式
```

### 1.3 P1 / P2 摘要

- **P1**：`sweepLaunchAngles` 缓存键漏 `pitchModel`/`environment`/步频（`src/aero/polar.ts:551-565`）；`telemetryAt` 用 2D 风而不用 `crosswind`/`verticalWind`（`src/aero/diagnostics.ts:120-130`）；`fold/history-io.ts:21-29` 漏校验 `redoStack`；飞行 UI 在 `render()` 与 `updateFlightFeedback()` 各写一套状态/文案；`foldfly-hangar-v2` 多标签页后写覆盖。
- **P2**：物理常数 `g=9.81`、`rho=1.225`、`nu=1.511e-5` 与采样率 240/960 散落 15+ 处且 `model.ts` 的黏度口径不一致；Canvas/WebGL 直接写 hex 而非 TS token；机型 ID/版本/键名在测试里重复硬编码；i18n 静态游戏数据（成就/生涯/图鉴故事）仍为中文；`WORLD_RECORDS` 与 UI/成就阈值三套口径。

## 二、GitHub 标杆对齐

> 以下仓库均为本次实际检索/读取的公开项目；映射列给出可迁移到本项目的具体位置，而非泛泛“参考最佳实践”。

| 项目 | 读到的设计 | 映射到 FoldFly |
|---|---|---|
| [CreaseTeam/Crease](https://github.com/CreaseTeam/Crease) | README 明确 `Loadout system ties plane type to flight settings, fold instructions, and abilities`；机型差异是数据装配而非硬编码分支 | 强化 `src/fold/planes/*.ts` + `recommendation` 的数据边界；把 `main.ts` 里按机型/项目分支的阈值迁到关卡数据 |
| [TaoweNlin/paperfold-lab](https://github.com/TaoweNlin/paperfold-lab/blob/main/README.en.md) | `Face and layer-stack folding model` + `Persistent hinge constraint graph`；单层/整叠模式防误折；明确非 FEM、只支持直线折痕 | `src/fold/topology.ts` 的 provenance/`sourcePatchId` 已接近；下一步把折痕合法性预检（R-01）作为“约束图入口校验”，并显式记录非目标 |
| [spsanps/kami](https://github.com/spsanps/kami) | GPU creasing simulator，把弯曲刚度、不可伸长与保折痕作为求解约束 | 对照 `src/paper/*` 三层材料模型：材料只经求解器退化，物理常数与黏度需单一来源（P2-1） |
| [1mystic/Origami_Simulator](https://github.com/1mystic/Origami_Simulator) | React/Three.js 分步折叠 + 折痕图编辑器 + 风/重力/空气密度控制 | 验证我们“分步折序 + CP 视图 + 参数面板”方向；其分步状态可对照 R-02 的动画/状态解耦 |
| [thesupersupersigma/plane](https://github.com/thesupersupersigma/plane/blob/master/README.md) | 多边形堆叠折纸 + 质量分布/平衡点推导，几何驱动气动解释 | 与 `aero/extract.ts` 同路线；提示所有模式/UI 不得覆盖几何推导结果（R-03/R-04） |
| [liabru/matter-js](https://github.com/liabru/matter-js) | README 将引擎与渲染分离，wiki 明确 “use your own game and rendering loops”；实读 `src/core/Runner.js`：`delta=1000/60` + `timeBuffer` 累加、钳制与 `maxUpdates` 预算，事件按物理步触发 | 印证 `fold/aero/paper` 纯逻辑边界；`src/game/playback.ts` 的插值与 rAF 回放应显式区分仿真步与屏幕帧 |
| [erincatto/box2d](https://github.com/erincatto/box2d) | `docs/hello.md` 明言“不要把时间步绑到帧率”，示例 60 Hz × 4 子步 = 240 Hz | 把 `integrator.ts` 的 240 Hz 定为物理步常量，`main.ts` 回放只做插值，掉帧/变速不改结果 |
| [piqnt/planck.js](https://github.com/piqnt/planck.js) | `World.step()` JSDoc 把“timeStep 不应变化”写进 API 契约；`subStepping` 是显式开关 | 把步长/种子/落地插值纳入确定性契约；高精度需求走显式选项而非帧率自适应 |
| [edemaine/fold](https://github.com/edemaine/fold) | `doc/spec.md`：FOLD 用并行数组 `vertices_coords`/`edges_vertices`/`edges_assignment`/`faces_vertices` 与双向邻接；`faceOrders` 用成对关系记录层序，元数据含版本与物理单位 | `src/fold/topology.ts`/`geometry-out.ts` 的面片来源与层序可逐步改为显式邻接；`history-io.ts` 信封写清版本/单位 |
| [amandaghassaei/OrigamiSimulator](https://github.com/amandaghassaei/OrigamiSimulator) | README 明言 FOLD 是内部数据结构；`js/pattern.js` 的清洗→建邻接→成面→三角化是纯函数管道；折痕记录含目标角与相邻面 | `src/fold/{snap,topology,geometry-out,crease-pattern}.ts` 可借鉴“清洗管道 + 折痕元数据”，容差集中在 `geometry-constants.ts` |
| [excalidraw/excalidraw](https://github.com/excalidraw/excalidraw) | `history.ts` 用 `StoreDelta + inverse` 增量撤销，区分几何变更与纯 UI 变更；`LocalData.ts` 对写入防抖、捕获 `QuotaExceededError` | `src/fold/interact.ts` 的 `pushHistory` 不应因 UI 游标清空 redo；`src/game/hangar.ts` 写入失败需可见而非静默 |
| [tldraw/tldraw](https://github.com/tldraw/tldraw) | 历史文档用 mark/squash/bail 把复杂交互合成一条 undo；持久化拆 `document` 与 `session` 并带 validator/migrations，跨标签同步 | `src/game/fold-draft.ts` 把可分享飞机数据与本地会话状态拆开；`src/main.ts` 加 `storage` 事件刷新缓存 |

**可引入的具体设计**：① 数据驱动的场景/关卡装配（Crease 的 loadout）；② 约束图入口预检而非渲染期抛错（paperfold-lab）；③ 引擎/渲染循环彻底解耦与固定步（matter-js / box2d / planck.js）；④ 单一物理常数、单一经验公式与显式拓扑 schema（kami / edemaine-fold / OrigamiSimulator）；⑤ 增量历史与持久化分层（excalidraw / tldraw）；⑥ 静态数据也走翻译层（i18n 完整性守门）。

## 三、下一阶段蓝图

### 🎯 核心目标（1–3 个）

1. **启动与渲染不再产生死界面**：所有外部输入（URL、存档、导入 JSON）在入口校验，渲染重入不破坏状态机。
2. **成绩归属与模式语义唯一**：生涯、正式赛、自由设计、自由挑战互不污染；缓存键覆盖全部影响物理的输入。
3. **气动真相单一**：经验公式、常数、遥测、极曲线与积分共用同一实现，诊断不再展示另一套物理。

### 📋 任务拆解

| 编号 | 优先级 | 任务 | 文件 | 验收 |
|---|---|---|---|---|
| **P0-1** | **P0（首个执行）** | 会话与渲染生命周期收口：R-01 `#design=` 预检、R-02 动画中语言切换、R-03 `clearFlightSession()`、`decodeGhost`/机库/trim 入口校验 | `src/main.ts`、`src/game/{ghost,hangar,custom-plane}.ts` | 恶意/不兼容 URL 不死界面；动画中切语言可继续折叠；生涯→换纸→试飞不串模式；篡改存档不死界面 |
| P0-2 | P0 | 成绩归属正确：R-04 生涯不写幽灵、R-08 mach5 成就、R-09 缓存键含质量与版本 | `src/main.ts`、`src/game/achievements.ts` | 生涯飞行后自由 PB 不变；Mach 5 破 88 m 解锁成就；质量不同不复用缓存 |
| P0-3 | P0 | 气动公式单一来源：R-10 抽 `empirical.ts`，solver/integrator 共用 | `src/aero/empirical.ts`（新）、`solver.ts`、`integrator.ts` | 六锚点逐位不变；逐点力/系数等价测试；版本不因重构升级 |
| P1-1 | P1 | 缓存键与遥测同源：`polar.sweepLaunchAngles`、`telemetryAt` 覆盖全部 `SimulationOptions`/环境 | `src/aero/{polar,diagnostics}.ts` | 不同 environment/步频/侧风结果隔离；HUD 与采样同口径 |
| P1-2 | P1 | 存档不变量收口：`history-io` 校验 redoStack、整档隔离区可见、多标签 `storage` 事件刷新 | `src/fold/history-io.ts`、`src/game/hangar.ts`、`src/main.ts` | 损坏 redo 被拒；整档损坏显示提示且不被覆盖；双标签不丢机型 |
| P1-3 | P1 | 飞行 UI 单一真相：抽 `flightView()` 纯函数，`render()` 与逐帧更新共用 | `src/ui/flight-view.ts`（新）、`src/main.ts` | 切英文后滑块/状态即时英文；禁用规则不冲突 |
| P2-1 | P2 | 常数与 token 集中：`aero/constants.ts`、`ui/theme.ts`，删除散落魔法数 | `src/aero/*`、`src/render/*`、`src/ui/*` | 六锚点不变；色板测试改为“禁止裸 hex” |
| P2-2 | P2 | i18n 完整性：成就/生涯/图鉴静态数据在消费点走 `t()`，测试反向覆盖 | `src/i18n/*`、`src/ui/templates.ts`、`src/main.ts` | EN 模式无中文关卡/成就文案；漏登记即测试失败 |
| P2-3 | P2 | 里程碑常量统一：`WORLD_RECORDS` 成为 UI/挑战/成就唯一来源 | `src/game/{challenge,achievements}.ts`、`src/main.ts` | 88.05 m 的达标/文案/成就判定一致 |

### 📐 技术规范与验收标准

- **纯逻辑边界不变**：`src/aero/empirical.ts`、`src/aero/constants.ts` 属于 `src/aero/`，不得 import DOM/Canvas/localStorage；`three` 仍只在 `src/render/flight3d.ts`。
- **版本纪律**：P0-3 是等价重构，不得升 `FLIGHT_MODEL_VERSION`；若锚点漂移必须回退实现，不得调参。P0-1/P0-2 仅修 UI/数据边界，不升版本。
- **错误边界**：所有外部输入入口（hash 解码、localStorage 解析、导入 JSON）必须返回 `null`/隔离区，绝不把异常抛进 `render()`；写入失败必须可见或可恢复。
- **会话不变量**：任一时刻 `careerActive`、`flightDesign`、`activeMatch`、`flightMode` 至多一个为活跃；模式切换必须经过统一清理函数。
- **缓存不变量**：缓存键必须包含所有影响结果的输入（模型/公式版本、材质、折痕质量、风、环境、步频）。
- **验收命令**：`npm test` 全绿；`npm run build`；`npm run calibrate` 六锚点逐位不变；`npm run e2e` 既有 20 条 + 本阶段新增回归；`npm run flight3d-validate` v2 矩阵不变。
- **提交粒度**：P0-1、P0-2、P0-3 各自独立 commit，先测试后提交；不在 `main` 上直接提交。

## 四、执行记录

### P0-1 会话与渲染生命周期收口（已完成，待提交）

- `src/fold/freestyle.ts` 新增 `decodeDesignChecked()`：分享链接在 `render()` 之前完成 `decode → designToSteps → replay` 预检；`src/main.ts` 的 `readSharedDesign()` 同时兜住 `decodeURIComponent` 异常。恶意/不兼容 URL 只会显示无效提示，工坊按钮保持可用。
- `src/main.ts`：`render()` 在 `animating` 时不再取消 rAF；语言切换只置 `deferredLanguageRender`，折叠动画两个完成分支统一走 `completeFoldAnimation()` 复位并补渲染，消除永久软锁。
- `src/main.ts`：新增 `clearFlightSession({keepCompetitionMatch?})`，`gotoStage()` 除结算页统一清理 `careerActive/flightDesign/activeMatch/flightMode/flight` 及比赛/生涯瞬态；生涯、自由设计、正式赛入口改为“先切换阶段、后设置会话标志”，中途退赛保留配置页。
- `src/game/ghost.ts` 校验 16 个可选遥测字段必须为有限数字；`src/game/hangar.ts` 整档 JSON/信封损坏保留原文进隔离区；`src/game/custom-plane.ts` 的 `validTrim()` 改用权威 `validateTrim()`。
- 回归：新增单测 3 组（freestyle/ghost/custom-plane）与 e2e 路径 19–22；`npm test` 57 文件 / 536 用例通过，`npm run build` 通过，`npm run e2e` 24/24，`npm run calibrate` 六锚点逐位不变。未升任何模型版本。

### P0-2 成绩归属正确（已完成，待提交）

- `src/main.ts`：自由幽灵写入增加 `!careerActive` 守卫，生涯成绩只进 `careerState`；渲染重算缓存键补入折痕质量、分享质量与 `FOLD_ENGINE_VERSION`/`FLIGHT_MODEL_VERSION`。
- `src/game/achievements.ts`：幽灵键前缀/模型版本标签/比赛 PB 前缀/生涯与本地设计键全部改用导出常量；机型正则支持 `mach5` 等含数字 ID，并用 `ghostStorageKey()` 反向校验键合法性。
- 回归：`tests/achievements.test.ts` 用真实键构造并断言 mach5 88 m 成就；e2e 路径 23 断言生涯飞行后自由幽灵仍为空。

### P1-1 同源遥测与缓存键（已完成）

- `src/aero/integrator.ts`：`Sample` 记录同一步 `solveAero()` 的相对风与升/阻力方向；新增 `flightEnvironment()` 作为环境装配唯一入口。
- `src/aero/polar.ts`：`simulationCacheKey()` 覆盖模型版本、步频、pitch/drag 模型、完整材质、折痕质量与生效环境；`solverContextKey()`、`sweepLaunchAngles()`、`analyzeTrajectoryPhases()` 共用。
- `src/aero/diagnostics.ts` 与 `src/render/flight2d.ts` 不再二次求解；旧存档缺可选字段时保留 2D 退化回退。`tests/empirical-equivalence.test.ts` 把样本投影回旧字段后哈希不变，证明零轨迹漂移。

### P1-2 存档输入校验与隔离（已完成）

- `src/fold/history-io.ts`：`validateFoldHistory()`/`decodeFoldSession()` 统一校验游标与 subOp 边界，时间轴回写旧游标仍合法。
- `src/game/hangar.ts`：非法整档进隔离区，`encodeHangar()` 去重；`src/main.ts` 显示隔离原文、查看/丢弃按钮，跨标签 `storage` 事件合并写盘。
- 修复 `bindHangarHandlers()` 无隔离条目时查询 `#quarantine-drop` 抛错导致机库按钮全体失效的缺陷（e2e 路径 15 回归）。

### P1-3 飞行页状态单一来源（已完成）

- 新增纯函数 `src/ui/flight-view.ts`，`flightView()` 产出状态/文案/禁用规则，`applyFlightView()` 仅做 DOM patch。
- 落地后 PB/生涯结算写回同一 context 再 patch，避免状态详情停留在旧值（e2e 路径 9、23 回归）。

### P2-1 常数与色板 token（已完成）

- 新增 `src/aero/constants.ts`（只导出数字）与 `src/ui/theme.ts`（唯一允许裸 hex 的文件）；`SKIN_FRICTION_VISCOSITY` 与 `AIR_KINEMATIC_VISCOSITY` 并存且注明口径差异。
- `render-boundary` 测试双向校验 DESIGN.md/style.css token，六锚点与经验等价哈希逐位不变。

### P2-2 i18n 完整性（已完成）

- 新增 `src/i18n/en-data.ts`（约 400 条数据文案），`en.ts` 合并 `enUi/enMain/enData` 并清除 10 个重复键。
- 成就/生涯/图鉴/机型/折序/纸张材质/逻辑 reason/诊断动态文案/画布文案统一在消费点 `t()`/`tWith()`/`tMeta()` 翻译；纯逻辑层只输出 key+vars，不 import i18n。
- 新增 `tests/i18n-data.test.ts`：反向检查所有 UI 可达中文数据已登记、三字典无重叠、EN 渲染无中文；e2e 路径 27–28。

### P2-3 里程碑常量统一（已完成）

- `src/game/challenge.ts` 以 `WORLD_RECORDS` 为唯一权威：88.05 m 在挑战结算、成就、画布文案三处一致判为未达 88.31 m 里程碑；校准锚点 88 m 不改。
- `careerGoalI18n()`/`careerGoalText()` 统一生涯目标口径；`tests/world-records.test.ts` 冻结六个史实值并做源码硬编码扫描。

### 最终门禁（2026-11-30）

`npm test` 62 文件 / 561 用例全绿；`npm run build` 通过（index 346.79 kB、flight3d 531.39 kB）；`npm run e2e` 30/30；`npm run calibrate` 六锚点逐位不变；`npm run flight3d-validate` v2 矩阵确定性一致；`npm run convergence` 最大落点差 0.1032 m；`npm run sensitivity` 无 NaN；`npm run perf-bench` 单次 simulate 0.8613 ms、回放单帧 0.0001 ms。所有版本常量保持不变：`FLIGHT_MODEL_VERSION=6`、`GHOST_VERSION=4`、`HANGAR_VERSION=2`、`FLIGHT_3D_MODEL_VERSION=2`。
