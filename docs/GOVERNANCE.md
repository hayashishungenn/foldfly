# 工程治理 — 基线、缺陷台账与审查记录(2026-11-26)

> 依据《Phase 01 — 工程基线、缺陷修复与架构治理》指令建立。基线先行,已确认缺陷与潜在风险分开记录;所有修复经全量回归与原子提交。

> **阅读提示**：§一–§八为 TS/v6 基线历史交付记录，不再是 Go 迁移门禁；目标栈与现行门禁见 §九及 [GO-REWRITE-PLAN.md](GO-REWRITE-PLAN.md)。`当前 = 6` 等版本串为历史记录原文，保留以维持版本一致性测试。
>
> **已迁移模块路径对照（§5 归属 G12 收口）**：`src/fold/{engine,geometry,geometry3d,topology}.ts` → `internal/fold/*.go`（机型折序 → `data/planes/*.steps.json` + `internal/fold/planes.go`）；`src/aero/*.ts` → `internal/aero/*.go`（并集 → `internal/geomunion`，3D → `internal/aero/flight3d`，校准 → `cmd/tools/calibrate`）；`src/paper/*.ts` → `internal/paper/*.go` + `internal/paperdata`；`src/game/*.ts` → `internal/game/*/*.go`；`src/i18n/*.ts` → `data/i18n/*.json` + `internal/i18n`；`src/ui/*.ts` → `internal/ui` + `internal/theme`；`src/render/*.ts` → `internal/render2d`；`src/audio/sound.ts` → `internal/audio`；`src/main.ts` → `internal/app` + `cmd/foldflyapp`。未迁移模块（展示型极曲线/诊断、自由设计/吸附/试飞检查、历史/动画等）与正文中的 TS 行号保留为历史记录。

## 一、工程基线(治理开始时,commit `7b75272`)

| 项 | 值 |
|---|---|
| 测试文件 / 用例 | 40 文件 / 338 用例,**全部通过**(vitest,约 5 s) |
| 当前基线（Phase 07 收口） | 57 文件 / 533 用例全部通过(vitest,约 15 s);e2e 20/20(约 47 s);主包 285.81 kB(gzip 103.90)、CSS 23.88 kB、3D 分包 530.87 kB |
| 构建 | tsc + vite,产物 JS 205.65 kB(gzip 72.64)+ 3D 视图分包 530.77 kB(gzip 132.21)+ CSS 14.94 kB;含 tsc 全量类型检查,约 2.0 s |
| 折纸引擎版本 | FOLD_ENGINE_VERSION = 5 |
| 飞行模型版本 | 治理基线（commit `7b75272`）= 5（v4 折痕质量/材质通道 + v5 侧向物理）；当前 = 6（v6 默认移除折痕质量乘数，旧乘数仅作 `legacyQualityChannel` 历史对照；幽灵存档 v4、生涯存档 v1、自由设计 v1，v5 幽灵/PB 按版本键归档） |
| 机型(7) | dart 6 步 / suzanne 11 步 / mach5 9 步 / skyking 19 步 / zerofighter 19 步(工程近似)/ nakamura 8 步 / blackburn 8 步 |
| 纸张 | 5 规格(A4/US Letter/正方形/A5/B5)× 3 克重(70/80/100)× 5 材质 |
| 校准锚点(A4,默认材质,完美折痕) | dart 11.68 m(0°/20 m/s)· suzanne 68.33 m/7.94 s(0°/28)· mach5 88.08 m(40°/28)· skyking 29.36 s(20°/8)· zerofighter 28.98 s(20°/8,对标 29.2 里程碑) |
| 积分收敛 | 几何模型 240 vs 960 Hz:五机型全部 0.000–0.001 m;经验模型对比支线最大 0.101 m(suzanne,仅对照用) |
| 全网格收敛(3780 组) | 最差 0.06 m(zerofighter a4 70g 20°/28 顺风 4);0.1 m 容差内 |
| 参数扫描 | 已执行(--sweep 16×12 网格,输出经验/几何双模型最优角) |

**完整操作流程**(浏览器实测,见 §四 e2e):选纸(规格×克重×材质)→ 选机型/自由设计 → 手动拖拽折叠(可撤销/重做/跳步/自动演示/CP 视图)→ 飞行场(拖拽蓄力或滑块,预演虚线)→ 投掷(实时回放/暂停/慢放/受力矢量/极曲线/俯视/3D 视图)→ 落地结算(距离/滞空/最高/弹道/轨迹诊断)→ 自由挑战纪录(幽灵)或正式赛(距离/滞空/精准,1–4 人 3 轮)或生涯关卡;分享 `#flight=`/`#design=` 链接可复现。

## 二、缺陷台账(已确认)

| 编号 | 位置 | 严重度 | 问题 | 根因 | 修复 | 验收 |
|---|---|---|---|---|---|---|
| C-01 | main.ts 多处 | **P0** | 选手名/设计名未转义直插 innerHTML(排行榜、冠军横幅、PB、`value="…"` 属性)→ 可注入节点/属性 | 模板字符串拼接无转义 | `src/ui/safe.ts` escapeHtml(文本+属性双上下文)+ 全部 12 处插值套用 + 源码扫描守卫测试 | ✅ 测试 3 组(中文/日文/引号/尖括号/恶意串)+ e2e 注入回归 |
| C-02 | main.ts launchNow/滑块/拖动 | **P1** | 风速滑块改变后仍用渲染期闭包的旧 `activeWind` 模拟(预演与投掷不一致) | 闭包捕获渲染期 const | `buildThrowConfig()` 每次调用时从模块状态构建不可变投掷配置快照;预演/飞行/诊断/成绩共用 | ✅ e2e 路径2/3 + 类型层面杜绝 |
| C-03 | main.ts 飞行场 | **P1** | 比赛提交后界面立即切到下一位选手上下文,用下一架飞机的气动数据渲染上一投轨迹 | currentTurn 提交即推进 | `reviewing` 上下文优先级:查看期间锁定上一投的飞机/风况/参数,专用回看横幅 | ✅ 手动探针(上一投 18.28 m 以原机配置回放) |
| C-04 | competition.ts | **P1** | 选手 ID 不查重 → 重名 ID 成绩合并排名 | 无校验 | createCompetitionMatch 校验 ID 唯一/机型合法/纸张合法/克重合法/种子 0–2³²-1/轮数 1–9 | ✅ 8 组拒绝用例 |
| C-05 | competition.ts 排名 | **P1** | 1e-3 浮点容差并列比较不可传递(a≈b≈c 时排序依输入顺序) | 容差式比较 | 统一量化到 1e-3 网格后比较(量化规则明确、传递、确定) | ✅ 同格并列 1,2,2 + 跨输入顺序一致性测试 |
| C-06 | main.ts career 保存 | **P2** | localStorage 写失败静默,玩家误以为进度已持久化 | 空 catch | `careerSaveFailed` 标志 + 生涯主页可见警告(会话内仍有效,刷新将丢失) | ✅ 代码审查;注入失败模拟成本高,记录为已知限制 |
| C-07 | competition.ts 提交 | **P1** | 成绩提交无幂等防线(依赖 UI 标志);风况字段被静默覆盖"伪装一致" | 防线单层 | `throwId` 唯一标识 + 重复回合拒绝 + 风况与当轮锁定不一致时抛错 + 投掷参数/飞行结果有限性校验 + 模型版本一致性校验 | ✅ 5 组测试(竞态重放、损坏状态、NaN/Infinity) |
| C-08 | accuracy↔competition 循环导入 | **P1** | 循环导入致 TDZ 崩溃(`Cannot access … before initialization`),带 `#flight=` 链接打开即白屏 | templates 抽取改变模块求值顺序暴露既有环 | PRNG/风场生成迁至叶子模块 `src/game/winds.ts`,单向依赖 | ✅ e2e 路径5(分享重开复现) |
| C-09 | main.ts 比赛按钮 | **P1** | 回看横幅与操作行生成重复 `#comp-next-turn` ID,第二个无事件处理器(死按钮) | 复制横幅时未去重 | 回看按钮独立 `#comp-review-next` + 双按钮共享处理器 | ✅ e2e 路径6/8/7 全场完赛 |
| C-10 | main.ts launchNow | **P1** | `playbackRate = 1` 每投重置,覆盖 e2e 提速钩子(亦是慢放恢复正确性的隐患) | 硬编码重置 | `E2E_PLAYBACK_RATE` 常量与慢放 0.4 分离 | ✅ e2e 全套 36 s 跑完 |

## 三、潜在风险(记录,未认定为缺陷)

| 编号 | 位置 | 说明 | 处置 |
|---|---|---|---|
| P-01 | integrator-convergence 测试 | mach5 方形纸陡爬升工况贴近 0.1 m 收敛容差,并行负载下偶发超差(单跑稳定通过) | 已两次全量复跑通过;Phase 12 性能阶段复核积分器 |
| P-02 | 正式赛 PB | PB 按项目存档,未按材质分键(材质记录在档但不隔离排名) | 与"同场锁定环境"口径一致,保留 |
| P-03 | 分享链接旧版本 | 无签名旧链接按设计保持可读并显示版本警告 | 保留(向后兼容要求) |
| P-04 | 3D 视图 resize | 原无窗口 resize 监听 | **已修**:controller 挂载/卸载监听 |
| P-05 | e2e 环境怪癖 | 内嵌浏览器合成器挂起时 rAF 不触发(动画冻结、#throw 禁用)——环境行为非应用缺陷 | 已确认并记录;自动化走系统 Chrome |
| P-06 | 自由设计名 | ≤24 字符但可含 HTML 字符 | **已修**:展示处 escapeHtml |
| P-07 | localStorage 配额 | 幽灵/PB/生涯写入均有 try/catch,但仅生涯有失败可见化 | 幽灵/PB 失败影响小(下轮可重得),保留现状 |

## 四、浏览器集成测试(1.11)

- **工具评估**:chromium CDN 在本环境不可下载(191.9 MiB 三次尝试均断连,已记录);改用 `playwright(channel:'chrome')` 驱动系统 Chrome,零浏览器下载。开发依赖:`playwright` + `@playwright/test`。
- **覆盖**(e2e/smoke.spec.ts,`npx playwright test`,自动 build + vite preview):
  1. 选纸/选机型/跳过折叠/投掷/落地结算 ✅
  2. 改风滑块后投掷生效(C-02 回归)✅
  3. 暂停/恢复/重新投掷 ✅
  4. 分享链接生成、重开、成绩复现 ✅
  5. 恶意选手名注入回归 ✅
  6. 两人三回合完赛 + 中途退赛 + 重开再完赛 ✅
  7. 四人 12 投完赛与排名 ✅
  8. 个人最佳刷新后持久化 ✅
  9. 320px 窄屏基本流程 ✅
- **结果**:治理基线 9/9 通过(约 36 s)。撤销/重做/自动演示路径由 vitest 单测(fold-interact/operations)覆盖;Phase 07 后 E2E 扩至 20/20(约 47 s),撤销/重做、i18n、`#flight=`/`#design=` 重开、生涯存档、320px 触控目标均已覆盖。

## 五、状态机与架构(1.8/1.9)

- **阶段转换集中化**:`gotoStage(stage)` 统一出口清理(终止动画链、停风声、复位瞬态交互态);18 处散落赋值收敛;仅两处启动期直接赋值(带注释,render 尚不可用)。状态清单与生命周期:工坊(paper)/折叠会话(fold,含 foldHistory/foldScores)/设计台(design)/生涯(career)/飞行配置+回放(flight)/比赛结算(settlement);比赛状态独立于 free 流(.match/.records/.compThrowRecorded),用户偏好(声音/相机/视图)跨阶段保留。
- **main.ts 拆分**(有测试保护):纯 UI 模板与静态数据 → `src/ui/templates.ts`(调校手记/极曲线诊断渲染/滑块/材质信息/图鉴详情/纪录墙,138 行)+ `src/ui/safe.ts`(转义);6 组模板回归测试锁定。按职责继续拆分留待后续指令(不以行数为验收)。

## 六、遗留事项

1. 状态机进一步收敛(30+ 模块变量 → 结构化 store)为渐进任务,本轮完成转换集中化与文档化。
2. e2e 覆盖已补撤销/重做、重开链接、生涯存档与触控目标;Web Audio 内容断言仍未覆盖。
3. convergence 偶发贴边(P-01)留待积分器专项。

## 七、新指令 Phase 07 收口记录（2026-11-30）

> 本节采用新阶段编号；旧 Phase 10–12 已在本阶段合并交付。实测测试/构建数字与锚点见 `docs/PHASES.md` 文末交付记录。

| 编号 | 位置 | 问题 | 处置 | 验收 |
|---|---|---|---|---|
| V-01 | integrator/文档 | `FLIGHT_MODEL_VERSION` 与文档不一致，v6 物理变化未升版本 | 常量升 6；幽灵/PB/分享按版本隔离，v5 旧档归档；源码/文档一致性测试 | ✅ `tests/model-version.test.ts` + 全锚点零漂移 |
| C-01/C-02 | competition.ts | 精准赛排名方向反、缺项当最好、零偏差 PB 被拒 | 统一升序 rank 与最差哨兵、PB 允许 0 分 | ✅ `tests/accuracy.test.ts` 反例 + 零分往返 |
| C-03/C-04 | main.ts | 负侧风符号优先级错误、生涯读取异常导致白屏 | `formatSigned()` + 启动读取 try/catch | ✅ e2e 路径 11/12 |
| C-05 | main.ts | Phase 06 纯逻辑未接线 | 吸附/引导/预检/纸张兼容与机库 UI 全接入 | ✅ e2e 路径 13–15 |
| C-06 | custom-plane/hangar | 引擎升级后机库静默丢弃、版本裁剪悬空 | v2 信封、兼容矩阵迁移、隔离区、墓碑 | ✅ `tests/custom-plane.test.ts` |
| C-07 | fold/geometry-out | 面片来源按序号错配、`side` 无效、`clip` 容差硬编码 | 面积+包围盒匹配、有向面积定侧、统一 `EPS_CLIP` | ✅ 面片一一对应与面积守恒测试 |
| C-08 | solver/polar | 门控重复实现、缓存键漏配置 | `prepareSolver().gates` 单一来源；缓存按模型/阻力/材质/折痕/风等隔离 | ✅ 逐样本等价 + `tests/polar-cache.test.ts` |
| C-09 | aero/flight3d | 翼面积口径与 `extract.wingArea` 不闭合、触地插值偏移 | 统一缩放、质量交叉校验、几何最低点插值；版本升 v2 | ✅ `npm run flight3d-validate` 整表更新 |
| C-10 | README/文档 | 规格/材质数量、折痕乘数、Zero Fighter 几何描述陈旧 | 按实测代码事实改写并保留史实口径 | ✅ 文档一致性测试 |
| C-11 | playback/render | 每帧全数组扫描、render 全量重算、3D 色板越界 | 二分+WeakMap 前缀缓存、render 输入签名记忆化、色值改 DESIGN token | ✅ 逐位等价测试 + 色板扫描测试 + `npm run perf-bench` |

**P-01 复核**：当前最差收敛工况为 nakamura / A4 / 80 gsm / 75° / 28 m/s，240 vs 960 Hz 落点差 0.0111 m（阈值 0.1 m 未放宽）；已在 `tests/integrator-convergence.test.ts` 加固定工况守卫。性能基线见 `docs/PERF-BASELINE.json`（三次独立运行中位数，批量计时）；`npm run perf-bench -- docs/PERF-BASELINE.json` 输出趋势比值。本机无代码变动的连续运行波动可达 ±20%，比值仅作提示，发布门禁以锚点、全量测试与 P-01 固定工况为准。

**i18n 边界**：界面文案集中在 `src/i18n/`，中文默认、英文完整；`src/fold/`、`src/aero/`、`src/paper/` 中的机型名/纸张资料/图鉴史料是静态数据，英译界面保留原文，不翻译专有名词与出处。

## 八、新指令 Phase 08 运行时健壮性（2026-11-30，分支 `phase08-runtime-hardening`）

| 编号 | 位置 | 问题 | 处置 | 验收 |
|---|---|---|---|---|
| R-01 | main.ts / freestyle.ts | `#design=` 形状合法但引擎无法重放时异常穿透 `render()`，外壳按钮全失效 | `decodeDesignChecked()` 启动前 `decode → designToSteps → replay` 预检；`decodeURIComponent` 异常同样返回 null | ✅ e2e 路径19 + 单测 |
| R-02 | main.ts | 动画中切语言取消唯一复位 rAF，折叠会话永久软锁 | 动画中延迟渲染，`render()` 不取消活跃 rAF，两个完成分支统一 `completeFoldAnimation()` | ✅ e2e 路径20 |
| R-03 | main.ts | `careerActive/flightDesign/activeMatch/flightMode` 无统一出口，生涯可隐形接管自由飞行 | `clearFlightSession()` + `gotoStage()` 统一清理；入口先切阶段后设会话；中途退赛保留配置页 | ✅ e2e 路径21 |
| R-04 | main.ts | 生涯成绩写进自由幽灵/PB | 幽灵写入加 `!careerActive` 守卫 | ✅ e2e 路径23 |
| R-05 | ghost.ts | 可选遥测字段篡改后渲染器抛错 | 16 个可选字段必须为有限数字 | ✅ 单测 + e2e 路径22 |
| R-06 | hangar.ts | 整档 JSON 损坏被静默清空并覆写 | 解析/信封异常保留原文进隔离区 | ✅ 单测 |
| R-07 | custom-plane.ts | 机库 trim 自造 ±90 规则宽于物理层 | 改用权威 `validateTrim()` | ✅ 单测 |
| R-08 | achievements.ts | 成就正则漏掉 `mach5`，88 m 永不解锁 | 支持含数字 ID，用导出键常量反向校验 | ✅ 单测 |
| R-09 | main.ts | 渲染缓存键漏折痕质量与模型版本 | 键补入 `foldQuality`/`sharedFoldQuality`/折叠与飞行版本 | ✅ 构建 + 全量回归 |

**版本纪律**：P0-1/P0-2 均为 UI/数据边界修复，不升 `FLIGHT_MODEL_VERSION`；`npm run calibrate` 六锚点逐位不变。后续 P0-3 为等价重构，若锚点漂移一律回退，不调参。

| 编号 | 位置 | 问题 | 处置 | 验收 |
|---|---|---|---|---|
| R-10 | integrator/polar/diagnostics | 遥测二次求解、缓存键漏环境与材质 | 采样同源化 + `flightEnvironment()`/`simulationCacheKey()` 单一入口 | ✅ 哈希零漂移 + 单测 |
| R-11 | history-io/fold-draft | 折叠历史游标无统一校验，时间轴回写误判 | `validateFoldHistory()` 只校验位置合法性 | ✅ 单测 |
| R-12 | main.ts | 无隔离条目时 `#quarantine-drop` 为 null，机库按钮集体失效 | 可选查询 + 守卫 | ✅ e2e 路径 15 |
| R-13 | flight-view/main.ts | 落地后 PB/生涯结算未同步 patch context | 写回 context 后再 `applyFlightView()` | ✅ e2e 路径 9/23 |
| R-14 | i18n/* | 数据层中文在 EN 模式残留、10 个重复键 | `en-data.ts` + 去重 + 消费点 `t/tWith/tMeta` | ✅ i18n-data 反向测试 + e2e 27/28 |
| R-15 | challenge/achievements/career | 88.05 m 在判定与文案中口径不一 | `WORLD_RECORDS` 唯一权威，校准锚点分离 | ✅ world-records 边界测试 |

**Phase 08 最终门禁（2026-11-30）**：`npm test` 62 文件 / 561 用例；`npm run build`（index 346.79 kB / flight3d 531.39 kB）；`npm run e2e` 30/30；`npm run calibrate` 六锚点 dart 11.68 m、suzanne 68.33 m·7.94 s、mach5 88.08 m、skyking 29.36 s、zerofighter 28.98 s；`npm run flight3d-validate` v2 确定性一致；`npm run convergence` 最大落点差 0.1032 m；`npm run perf-bench` simulate 0.8613 ms、回放单帧 0.0001 ms。所有模型/存档版本常量未升级。

## 九、全量 Go 重写治理（2026-11-30 Gate 0 确认）

- **路线**：[GO-REWRITE-PLAN.md](GO-REWRITE-PLAN.md) 为唯一迁移基准；G0a 冻结 TS/v6 基线，G0b 修订政策，Go 侧版本常量在 G8 翻转、对外可见键在 G11 运行时切换时原子翻转，G12 双跑通过后删除 TS 运行时并打 `go-cutover`。迁移期 G0–`go-cutover` 内 TS 基线维护、黄金夹具导出脚本与 Playwright e2e 属明示豁免，不判返工。
- **G0a 实跑**：`pre-go-baseline` 标签已创建；`npm test -- --maxWorkers=2` 62 文件 / 561 用例通过；`npm run e2e` 30/30；`npm run calibrate` 六锚点 11.68 / 68.33·7.94 / 88.08 / 29.36 / 28.98 与基线一致。工具链 go1.27.4、node v26.13.1、npm 11.20.0；回滚包 `D:/foldfly-rollback/pre-go-baseline/` 含 `dist/` 快照、`package-lock.json`（随 tag 跟踪）、工具链说明与逐文件 SHA-256 MANIFEST；已用全新 worktree checkout + `npm ci` + 单测 + e2e + 校准重建实证。
- **版本纪律**：G0b 只写政策，不改代码常量与被测文档版本串；Go 侧版本常量在 G8 翻转（Go 测试/CLI 与黄金向量），对外可见键与运行时切换在 G11 同批翻到 `FLIGHT_MODEL_VERSION=7` / `FOLD_ENGINE_VERSION=6`；旧数据只读识别与禁自动升标必须在 G8 同批进入 TS 基线，避免仅翻常量就拒绝或重标旧档。
- **数据纪律**：v6 全精度值与 SHA-256 只进 `tests/golden/v6/` 只读夹具；三层门禁 A 位级（序列化/签名）、B 容差（物理量，先测后冻结）、C 区间+target（六锚点红线）；越界回滚实现，禁止调参或放宽锚点。`GHOST_VERSION`/`HANGAR_VERSION`/`TRIM_VERSION`/`TOPOLOGY_VERSION` 因 schema 未变保持，靠新键后缀隔离并新增显式只读层。
- **删除条件**：连续两次发布 CI 全绿 + e2e 30/30 + 六锚点与 FNV/签名对照通过 + 预算达标 + 无 P0，独立评审提交后删除 TS 资产；`pre-go-baseline` 与回滚包保留。
