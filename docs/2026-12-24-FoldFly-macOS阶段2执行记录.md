# 一纸冲天 FoldFly · macOS 终极版 · 阶段 2（可玩原生主流程 + 桥缓存身份 + 跨平台轨迹门禁）执行记录

> 日期：2026-12-24（北京时间 01:48–03:00）
> 执行：Claude Code CLI（Mac 本机，main 原地，单线，无额外 Agent；未开前台窗口、未读屏、未调用 CUA）
> 任务书：`docs/2026-12-24-FoldFly-macOS阶段2任务书.md`（阶段 1 基线 `4139a56d78cb50f8ed02c40f7c2b18a87a1d3417`）
> 状态：**阶段 2 完成，待 Jarvis 独立审核后派下一阶段。P0 原生主流程已在无头真场景测试中跑通；仍不是终极版：真实 GPU 画面/帧率、手动拖拽折叠、挑战/生涯/每日/分享/自定义机库、安装与公证等见第 11 节缺口。**

---

## 1. 本轮改动文件

| 文件 | 说明 |
|---|---|
| `internal/strictjson/strictjson.go`（新） | 共享严格请求 JSON 合同：仅单对象、拒绝未知字段/null/重复键/尾随内容 |
| `internal/platform/godot/contract.go` | schema 3：请求走 `strictjson`；GSM 限定 70/80/100；折痕偏移键/步/子操作/范围显式校验；`FlyResult.GeometryDigest`；`FoldMeshResult.Token` |
| `internal/platform/godot/contract_test.go` | 新增严格 JSON 21 例、GSM/几何摘要契约；原有 7 机型网格/编码/100 轮测试保留 |
| `internal/desktop/session.go`（新） | 纯 Go 桌面会话控制器：home/paper/fold/launch/flight/result/history 状态机、滑块边界、冻结投掷快照（`app.FreezeThrow`/token）、权威飞行、历史与草稿持久化、版本隔离、回放 |
| `internal/desktop/session_test.go`（新） | 全流程/草稿/版本隔离/损坏/回放/非法动作回滚/30 轮上限/无禁用 import 等单测 |
| `cmd/foldflygodot/main.go` | schema 3 桥：严格 JSON；mesh/flight 修订 token（内容 revision + 单调 epoch）；所有二进制读取必须带 token；失败调用全量失效；成功 fold 清理旧飞行；同几何飞行保留 mesh、异几何丢 mesh；`i18n_catalog`、`session_new/session_action/session_storage`；`cancel` 如实返回 synchronous |
| `godot/scripts/theme_tokens.gd`（新） | DESIGN.md 色板/字体 token；共享缓存 SystemFont（修掉每 Label 新 SystemFont 的 7 GB 内存缺陷） |
| `godot/scripts/save_store.gd`（新） | `user://` 原子存档/备份轮换/损坏归档/跨进程目录锁/陈旧锁恢复 |
| `godot/scripts/paper_canvas.gd`（新） | 折纸 2D 真实图层 + 下一步谷折/山折折痕指引绘制 |
| `godot/scripts/flight_view_3d.gd`（新） | SubViewport 3D 场地/真实 ArrayMesh 网格/权威样本插值回放/轨迹/跟随相机/拖拽旋转 |
| `godot/scripts/main.gd` | 重写为完整原生 UI 与输入绑定（7 屏、真实 Button/HSlider/键盘/拖拽、播放控制、自动折纸、历史清空确认、测试自观测接口）；保留 `FOLDFLY_BRIDGE_PROBE=1` 探针输出 |
| `godot/tests/bridge_contract.gd` | 升级 schema 3：345 断言，覆盖严格 JSON、缓存身份负例、失败失效、旧 token 拒绝、取消/重置、7 机型、100 轮 |
| `godot/tests/playthrough.gd`（新） | 真实场景无头端到端：526 断言（7 屏、真实信号、首/中/末姿态、3 经典机型、7 机型网格、历史/草稿/重开/损坏/锁、100 轮） |
| `godot/tests/storage_test.gd`（新） | 存档适配 45 断言 |
| `godot/README.md` | 更新 schema 3、命令、操作、持久化与已知限制 |
| `internal/flight/fixed_samples_test.go` | 保留 win32/amd64 精确样本 SHA；全平台新增冻结完整轨迹逐样本×19 字段 ≤1e-8 门禁与最差值报告 |
| `scripts/export-golden.ts` | 默认只写隔离临时目录；非记录平台轨迹 hash 漂移先过逐字段门禁；`--publish` 仅允许记录平台且 manifest 逐字节一致时发布；保留冻结元数据 |
| `scripts/verify-golden.cjs` | `--reload` 在临时目录重导出；记录平台逐字节/SHA；非记录平台逐文件数值/结构门禁（≤1e-8）+ 轨迹 ×19 字段门禁 + 平台哈希漂移清单；冻结夹具前后快照断言未变 |
| `tests/empirical-equivalence.test.ts` | 锚点/五轨迹：记录平台（win32 + node v26.13.1）逐位/精确哈希；其他平台对冻结完整字段 ≤1e-8；从未删除或跳过哈希断言 |
| `Makefile` | 新目标：`godot-storage-test-macos`、`godot-playthrough-macos`、`godot-test-macos`、`godot-fresh-import-repro-macos`、`godot-export-macos`、`godot-dmg-macos`；`godot-import-macos` 改用安全脚本；主探针使用隔离存档目录 |
| `scripts/godot-import-macos.sh`（新） | 备份/失败回滚导入入口；全新首次 134 如实报告为 KNOWN_F4，不伪装 clean |
| `scripts/repro-fresh-import-crash.sh`（新） | 隔离 temp 拷贝复现 F4（首次 134 + 二跑 0），行为变化时非零退出 |
| `docs/2026-12-24-FoldFly-macOS阶段2任务书.md` | 任务书原文入库 |

未改：物理公式/常量、校准锚点、任何 `tests/golden`/`tests/fixed-samples` 冻结夹具内容、`internal/aero`、`internal/fold`、`internal/paper`、`internal/game`、Windows preset `[preset.0]`、Windows DLL 构建目标、`src/` TS 基线。未安装 Mono/.NET，未启用 Actions，未上传日志/存档/安装包。

---

## 2. P0 状态转移与功能对照矩阵

### 2.1 原生状态机（`internal/desktop`，Go 纯逻辑）

```
home ──open_plane──▶ paper ──begin_fold──▶ fold(step 0..N)
 ▲                    ▲   ▲                  │ fold_next/prev/step/reset（每步保存草稿）
 │                    │   └─back_to_paper─────┤
 │                    │                      ▼ 完成全部步骤
 │                    │                   launch ◀──play_again── result
 │                    │                      │ throw            ▲  │
 │                    │                      ▼                  │  ├─replay_last──▶ flight
 │                    └──back_home──────── flight ──settle──────┘  │
 │                                          │ cancel_flight ─▶ launch│
 ├──open_history──▶ history ──replay_history─▶ flight（历史样本）────┘
 └──resume_draft──▶ fold(草稿 cursor；旧世代/损坏草稿不可恢复)
```

- 投掷时 `app.FreezeThrow` 生成不可变 `ThrowSnapshot`（session/throw token、PlaneID、Launch）；`settle` 只结算冻结快照，重复 settle 不重复入库，取消/返回使未结算 token 失效。
- 所有动作字段严格限定；非法动作保持原状态并回滚（单测覆盖 30+ 非法组合）。
- 边界：角度 0–75°、力度 6–28 m/s、风/侧风 ±4 m/s、克重 70/80/100、折序步数 0..N、折痕偏移键/子操作/±0.04 上限。

### 2.2 功能对照（Web 既有 → 原生本轮 → 共享接口 → 状态/缺口）

| 功能 | Web（Go/WASM）现状 | Godot 本轮 | 共享逻辑接口 | 状态 / 缺口 |
|---|---|---|---|---|
| 选纸（7 规格）/克重(70/80/100)/8 材质与参数 | 完整 | 完整 UI + 真实材质参数 | `paperdata`、`paper.NewMaterialProfile`、`FoldFlyBridge.catalog` | 已完成（P0） |
| 7 机型图鉴（名称/步数/历史说明） | 完整 | 7 卡片 + 历史里程碑文案（REFERENCES） | `data/planes/index.json`、`fold.LoadPlaneSteps` | 已做基础档案；富图鉴/分享码/自定义缺 |
| 分步折纸预览 | 完整（含手折/撤销重做/动画） | 上一步/下一步/自动演示/重置 + 真实 2D 图层 + 折痕提示 | `fold.Replay`、`bridge.fold_state`、`desktop` | P0 完成；手动拖拽/折痕偏差 UI/撤销重做按钮/800ms 补间动画未做 |
| 完成态真实 3D 网格 | Three.js 视图 | ArrayMesh（真实顶点/法线/索引），折纸完成页与发射台/飞行共用 | `fold.FoldState.ViewFaces3d`、`bridge.fold_mesh` token | 已完成（P0）；真实 GPU 画面未验 |
| 发射参数 | 滑块 + 拖拽蓄力 + 实时虚线预演 + 全局 trim | 4 个滑块（真实边界）+ 3D 预览拖拽旋转 | `desktop.ValidateThrow`、`flight.Prepare/Run` | P0 完成；拖拽蓄力/虚线预演/trim UI 未做 |
| 权威飞行与轨迹回放 | 2D 画布 + Three 可选 | SubViewport 3D：真实样本插值、跟随相机、轨迹带、暂停/继续/重播/倍速 1-2-4×/进度拖动/跳过/取消 | `flight.Simulate` 结果经 `session_action` + `samples_chunk` token | 已完成（P0）；慢动作 0.4×/幽灵对比未做 |
| 结算 | 距离/滞空/高度/挑战/PB/成就/分享 | 距离/滞空/高度/漂移/历史里程碑 vs 世界纪录/提取气动摘要/保存 | `challenge.ChallengeResult`、`flight.Prepare.Aero` | P0 完成；PB/幽灵/成就/分享未做 |
| 历史记录 | LocalStorage 的 ghost/PB/记录墙 | 最近 20 条完整飞行（含样本）可重播；版本键 `-f6-a7`；清空需二次确认 | `desktop` + `game.WriteCurrent` | 已完成（P0）；筛选/PB/导出未做 |
| 折纸草稿 | LocalStorage 草稿 | 每步自动保存/首页恢复/丢弃；当前世代与签名校验 | `draft.Save/LoadFrom/Delete` | 已完成（P0）；手动编辑草稿（offset/edits）恢复已支持数据层，UI 未产出偏移 |
| 挑战/生涯/每日/正式赛 | 完整 | **未接 UI（不放假按钮）** | `internal/game/{challenge,career,daily,competition}` 可复用 | 下一阶段 |
| 自定义机库/版本/导入导出 | 完整 | **未接 UI** | `internal/game/{customplane,hangar}` | 下一阶段 |
| 分享/链接复现 | 完整 | **未接 UI** | `internal/game/share` | 下一阶段 |
| 语言切换 | zh/en 字典 | 字典经 `i18n_catalog` 载入，界面中文文案（Go 字典同源） | `internal/i18n` | 下一阶段接 en 切换 |
| 存档格式 | 浏览器 localStorage 键值 | 原生 `user://foldfly_save.json` 包装同一键值世代规则；原子/备份/锁 | `game.Storage`、`draft`、`game.WriteCurrent` | P0 完成；浏览器 localStorage 与原生存储独立、未自动迁移（未碰生产资料） |

---

## 3. 桥 schema 3：严格输入与缓存身份

### 3.1 严格 JSON 合同（`internal/strictjson`）
- 必须是单个 JSON 对象；数组/标量/`null`/空串拒绝；未知字段（顶层及 `trim`/`adjustments` 嵌套）拒绝；`null` 值拒绝（可选字段须省略）；任意深度重复键拒绝；尾随内容/第二个对象拒绝；类型错误由 `encoding/json` 拒绝。
- 折痕偏移：键必须 `step:subOp`，步/子操作在机型折序内，四分量有限且 ≤ `fold.MaxCreaseOffset(0.04)`；不再依赖 `fold.AdjustProgram` 静默丢弃非法项。
- GSM 显式限定 `game.ValidGSM`（70/80/100），与 Web 滑块/草稿/分享合同一致；`catalog.bounds` 同步 70–100。
- 全部 21 个畸形 fold 请求 + 8 个畸形 fly 请求在 Go 单测与 GDScript 探针中验证拒绝；拒绝后若为可变动作，缓存失效并返回 `invalidated:true`。

### 3.2 缓存身份（`cmd/foldflygodot/main.go`）
- `fold_mesh` 成功：内容 revision（步骤/层/面/顶点/顶点坐标哈希）→ `token = <rev>#m<epoch>`；所有 `mesh_vertices/normals/indices/face_ids(token)` 必须携带当前 token，否则返回空 `PackedByteArray`；`mesh_meta()` 返回同一 token + `stateDigest`。
- 飞行成功：`token = <requestDigest>#f<epoch>`（`fly` 方法）或 `<flightId>#s<epoch>`（会话飞行）；`samples_meta()` 返回 `revision`、`requestDigest`、`geometryDigest`、`meshRevision`；`samples_chunk(offset,count,token)` 校验 token。
- 清理规则：成功 `fold_state`/`fold_mesh` 清理旧网格与旧飞行；成功飞行若几何摘要与已上传网格不同则丢网格，相同则保留；`cancel()` 只丢样本并保留网格；`reset()` 全部失效并推进 epoch。
- 失败规则：任何失败的 `fold_state/fold_mesh/fly/session_action` 都使全部缓存失效并返回 `invalidated:true`，旧 token 读取为空，绝不会把旧轨迹/旧网格当作失败步骤的结果。
- 同步事实：Go 内核调用同步；`cancel()` 返回 `synchronous:true, inFlight:false, samplesInvalidated:true, meshKept`，不宣称可中断正在运行的 Go 计算（本轮无需异步；若未来异步必须引入 generation token 与取消竞态测试）。

### 3.3 GDScript 负例与实测（`godot-probe-macos`，345 断言 0 失败）
- 旧 mesh token（重传后/调整折痕后/`fold_state` 后/失败调用后）全部读空；错 token、空 token、仅内容 rev 均拒绝。
- 旧 sample token（重飞/切纸/成功 `fold_mesh` 后/取消后/失败调用后）读空；`samples_meta` 与 `mesh_meta` 在无有效状态时报错；同几何飞行保留 mesh token，异几何飞行立即丢弃 mesh。
- 19 类严格 JSON 负例（含重复键、null、尾随、未知字段、坏偏移、GSM 75/90）逐一验证拒绝、清理旧 token、桥保持存活，随后合法操作仍成功。
- 100 轮 × 7 机型轮换 + 周期 reset/cancel + 每轮实例化/释放：0 错；Go heap 1,306,904 → 1,374,368 B（+67 KB），goroutines 1→1；fly p50 1.241 ms / p95 3.652 ms / max 4.296 ms；mesh p50 0.220 / p95 0.451 ms；chunk p50 0.014 / p95 0.074 ms（无头引擎，非画面帧率）。

---

## 4. 跨平台轨迹门禁（不放宽、不清除精确断言）

### 4.1 Go `fixed-samples`（66 例，冻结 `baseline-go.json` 含全部 19 字段完整样本）
- 记录平台（`GOOS=windows && GOARCH=amd64`）：**原精确 `samplesDigest` SHA-256 断言原样保留**，同时跑逐字段门禁。
- 非记录平台（本机 darwin/arm64）：逐例比较冻结完整轨迹：样本数、每样本 19 字段（t/x/y/pitch/z/psi/phi/vx/vy/vz/alpha/beta/airSpeed/q/cl/cd/ax/ay/az）有限性、`≤1e-8`、landed、request digest 精确；输出最坏项。
- 实测（`final-fixed-samples.log`）：`field gate=12172 samples × 19 fields maxDiff=1.54e-12 (≤1e-8) worst=w3deep-blackburn-crosswind.samples[64].az`；`exactHashMatches=1/66`（平台固定差异，仅记录）；request digest 66/66 与冻结值逐位一致；summary 1e-8 全过；landed/count 全过。
- 根因（阶段 1 已核实）：arm64 `math` 汇编 vs amd64（含 FMA 分叉）导致末位差异，基线由 go1.27.4 win/amd64 录制。未修改基线、未跳过、未放宽。

### 4.2 JS/TS v6 轨迹与锚点（记录工具链：win32 + node v26.13.1，见 MANIFEST）
- `scripts/export-golden.ts`：默认输出到隔离临时目录（`os.tmpdir()/foldfly-golden-stage-<pid>`），不再直接写冻结目录；`--publish` 只在记录平台且 staged manifest 与冻结逐字节一致时允许发布，否则拒绝并保留 staged 供诊断；冻结元数据（git/toolchain）从冻结 manifest 读取，避免污染。
- 轨迹 hash 策略：记录平台 hash 不一致即抛错；非记录平台先对冻结 `projections` 执行全样本×19 字段 ≤1e-8 门禁（含 summary/landed/drift/样本数/spec），通过后打印 `[v8-platform-drift]` 并写入临时输出，绝不写冻结目录。
- `scripts/verify-golden.cjs --reload`：快照冻结夹具（SHA/只读）→ 临时目录重导出 → 再快照确认冻结未变；记录平台要求逐字节/SHA/manifest 一致；非记录平台逐文件结构 + 数值门禁（含 56,700 行 JSONL），仅允许 `*.sha256`/`*.actualSha256` 与 `rawbytes` 字节表示漂移。
- 实测（`final-gate-golden.log`）：`files differing=11/32 (numeric drift ≤1e-8) maxDiff=2.69295697e-12 worst=flight3d/matrix-14.json.runs[6].samples[62].alphaDeg`；`trajectory gate: 2404 samples × 19 fields maxDiff=3.28626015e-14 worst=mach5[34].ay over=0`；empirical 56,700 行通过；哈希字符串漂移 12 处（4 轨迹 sha256 + 4 index actualSha256 + 4 roundtrip actualSha256）；`PASS (field-wise cross-platform gate; exact hashes remain enforced on the recording platform)`；`verify-golden: OK (32 files, 56700 empirical points)`；`verify-v7: OK (3 files, v7/f6)`（`--reload` 精确通过）。
- `tests/empirical-equivalence.test.ts`：56,700 网格内部逐位等价保持；六锚点与五轨迹在记录平台逐位/精确哈希（原断言保留），非记录平台对冻结完整字段 ≤1e-8，输出最大差与最坏样本：`anchors maxDiff=2.84217094e-14 worst=zerofighter.duration.distance`；`trajectories exactHashMatches=1/5; 2404 samples × 19 fields maxDiff=3.28626015e-14 worst=mach5[34].ay`。`npm test` 561/561 通过（62 文件）。
- 未测：Windows 记录平台的精确路径本机无法执行（代码路径保留，需 Win 端复核）；`--publish` 仅记录平台路径未实跑。

---

## 5. 全新 `.godot` 首次导入崩溃（F4）根因定位

### 5.1 最小复现实验（全部无头、隔离 temp 拷贝；日志 `fresh-import-*.log`）

| 实验 | 库/项目 | 首次 `--headless --import` 退出码 | 崩溃标记 |
|---|---|---|---|
| A | 最小 C 共享库（仅导出 `FoldFlyInit` 返回 true） | 0 | 无 |
| B | 最小 Go c-shared（Go runtime + 仅导出 `FoldFlyInit` 返回 true） | 0 | 无 |
| C | godot-go Init + 空 scene initializer/terminator（不注册类） | 0 | 无 |
| D | godot-go Init + **仅注册一个最小类（一个 Ping 方法）** | **134** | handle_crash signal 11 |
| E | 真实完整桥 | **134** | handle_crash signal 11 |
| F | 真实桥但省略 `RegisterSceneTerminator` | **134** | handle_crash signal 11 |
| G | 删除 `.godot` 后二次/三次导入；正常运行；导出 app | 0 / 0 / 0 | 无 |
| H | `lldb` 附加取栈 | 被系统拒绝（attach failed，未改系统权限/安全设置） | — |

- 结论：与通用 Go c-shared/dlclose 无关（B 通过），与 Godot 4.8 headless 编辑器 + 任意 GDExtension 一般无关（A/C 通过），与我们的方法数量/终止回调无关（D 仅一个类一个方法即复现，F 去掉终止仍复现）。触发条件精确收敛为：**godot-go v0.3.75 的 `ClassDBRegisterClass` 注册的类 + Godot 4.8 headless 编辑器在全新工程首次导入退出的生命周期交互**（godot-go 上游 headers 面向 4.7，引擎 4.8；真实运行/导出应用不触发）。属上游问题候选，本机不做安全降级或换 Mono；后续阶段可附最小 Go 复现给上游。
- 影响：仅全新 `.godot` 首次编辑器 `--import` 的退出码；导入产物已生成且有效；运行、探针、导出 `.app` 全部稳定退出 0。

### 5.2 入口与回退
- `scripts/repro-fresh-import-crash.sh`：隔离 temp 拷贝复现（断言首次 134+crash、二次 0）；若行为改变则非零退出提醒重新评估。实测 `REPRO_CONFIRMED`（`fresh-import-repro.log`）。
- `scripts/godot-import-macos.sh`：若已有 `.godot` 先备份，失败时回滚恢复；全新首次 134 明确打印 `IMPORT_FRESH_KNOWN_F4 ... (NOT a clean import; artifacts kept; run again for exit=0)` 并以 134 退出，不自动重试伪装通过。已有缓存时实测 `IMPORT_CLEAN exit=0 cache_before=yes`。
- Makefile 保留 `godot-import-macos` 调安全脚本；新增 `godot-fresh-import-repro-macos`。

---

## 6. 原生界面实现、缓存与坐标约定

- **布局**：作业本方格纸背景（`--paper` + 28px `--grid-line`）；顶部印章「一纸冲天」+ FoldFly 标题 + 屏幕标签 + 飞行记录/返回机库；7 屏面板互斥显示；无渐变/玻璃/无意义卡片堆叠；档案卡仅用于机型/记录/结算分区；正文层级用字号/颜色/间距；数字用等宽字体。
- **UI 节点/信号**：全部为真实 `Button`/`HSlider`/`ScrollContainer`/`PanelContainer`/自定义 `Control`；测试通过 `emit_signal("pressed")`、修改 `HSlider.value`（触发 `value_changed`）、`InputEventKey` 驱动。按钮/滑杆最小高度 44px；窄逻辑宽度 960×620 下经 `content_scale_size` 实测无溢出（纸张选择区在矮窗可滚动；首页棋盘在 ScrollContainer 内）。
- **字体**：真正使用 DESIGN token；系统字体回退链 LXGW WenKai → Kaiti/STKaiti → PingFang → Hiragino → Noto → Songti；等宽 IBM Plex Mono → SF Mono/Menlo。本机无 LXGW/PingFang 独立文件时由系统回退实际渲染（无头不验字形像素）。**缺陷修复**：初版每 Label 新建 SystemFont，单次主场景启动 RSS 达 7.0 GB；改为共享缓存 UI/mono 字体后，主场景启动 RSS 389 MB（0.24s），全流程 100 轮测试峰值 465 MB（16.1s），内存问题已消除。
- **折纸 2D**：`fold_state` 每步真实图层 → 按层交替纸面/纸背色、微偏移、墨线描边；下一步折痕线由 Go `fold.Line` 解析为归一化端点，谷折墨蓝虚线/山折朱红点线；步骤 0 显示首步折痕提示。完成态切换为真实 3D 网格预览。
- **3D 呈现与坐标**：内核坐标 `(x 前向距离, y 向上, z 侧向)` 直接映射 Godot `(x,y,z)`；纸飞机机头沿 +X，显示欧拉 `(roll φ 绕 X, yaw -ψ 绕 Y, pitch 绕 Z)`（正俯仰抬头）；顶点/法线/索引直接来自 Go `ViewFaces3d`（Newell 法线、扇形三角化），材质 `cull_mode=DISABLED` 因纸双面；网格以包围盒中心重定原点使 `plane.position == 内核样本位置`，视觉缩放 4× 仅为可读性，不回写内核。轨迹为样本位置折线（按时间增量重建）；相机逐帧插值跟随；发射台预览可拖拽旋转。
- **缓存**：网格按 token 只在变化时重建（`FlightView3D.apply_mesh` 同 token 复用）；样本每航班经 token 分块读一次并保存在场景；回放插值纯展示，`_process(delta)` 只推进播放头；帧率/暂停/倍速/拖动不可能改变 Go 成绩与摘要。自动折纸使用 0.65s Timer 推进真实 `fold_next`。
- **状态/错误/空态**：非法桥/动作错误红色提示并重建几何；空历史文案；无草稿隐藏草稿条；禁用按钮（首步上一步、完成下一步、末条重播等）；取消飞行清除样本并回到发射台；历史清空二次确认。
- **键盘/触控板**：←/→ 折纸步进、空格下一步/投掷/暂停、Esc 返回上级；鼠标/触控板点击拖动滑杆与进度条、滚轮滚动、3D 预览拖拽旋转；Cmd+Q 由系统处理。
- **未测（诚实限制）**：无头 dummy 渲染器不产生真实像素——**真实 GPU 画面、60fps 帧率、动画流畅度、截图/人工视觉验收、物理触控板手势与全屏行为未测**（不开前台窗口/不读屏）。逻辑耗时不计为 FPS。

---

## 7. 存档与复用（`scripts/save_store.gd` + `internal/desktop`）

- 路径：默认 `OS.get_user_data_dir()/foldfly_save.json`（Godot `user://`；本机为 `~/Library/Application Support/Godot/app_userdata/FoldFly`；实际测试全部用 `FOLDFLY_SAVE_DIR` 隔离的临时目录，未写入用户存档）。记录结构：`{"schema":1,"savedAt":...,"entries":{key:string→value:string}}`。
- 键语义由 Go 拥有：草稿 `foldfly-workshop-draft-v1`（`draft.Save` 写入当前 f6-a7 世代与程序签名；旧 `-f4-a5`/`-f5-a6` 归档只读）；历史 `foldfly-flight-history-v1-f6-a7`（`game.WriteCurrent`，20 条上限，含完整 19 字段样本用于重播，`FoldEngineVersion=6/FlightModelVersion=7` 校验；旧/未标版本键不读入、不改写）。损坏/代际不符当前键 → 忽略并告警，不覆盖原件。
- 原子写：临时文件 → 回读解析校验 → 旧有效主档复制到 `.bak`（临时+rename）→ 临时 rename 覆盖主档 → 再校验；拒绝非字符串条目/未持锁写入。
- 损坏处理：主档损坏/为空/未知 schema/主档缺失 → 若有有效备份先恢复并提供告警（原件保留、不立即覆盖）；下一次成功保存把损坏主档改名为 `foldfly_save.corrupt-<ts>.json` 并保留良好备份；无备份时按空存档启动并告警，原件保留。
- 多进程：`foldfly_save.lock/` 目录原子创建 + `owner.json`（PID/时间）；外部存活进程（实测 PID 1 与 `ps -p`）持锁 → 本实例只读，所有保存拒绝且主档不变；死 PID / 缺失 owner 的陈旧锁自动回收；同进程重入允许（单实例应用语义）；退出释放锁。
- 测试：`storage_test.gd` 45 断言全过（空/原子/备份轮换/无临时残留/非法条目/无锁拒绝/外部锁冲突/陈旧锁/缺失 owner/损坏恢复/空文件/无备份失败/未知 schema/缺失主档恢复）；主场景层再验损坏恢复告警+归档、外部锁只读不覆盖、陈旧锁恢复（`playthrough.log`）。

---

## 8. 无头功能测试证据（真实场景）

`make godot-test-macos`（`final-godot-test-macos.log`）一次运行：合约探针 345 断言 + 主探针 + 存档 45 断言 + 场景 526 断言，全部 0 失败，无 SCRIPT ERROR/WARNING。

### 8.1 场景流程（`godot/tests/playthrough.gd`，526 断言）
- **首页/布局**：7 机型卡与 Go 目录一致（经典尖头机/69.14/88.31 文案）；默认与窄逻辑尺寸（960×620）所有可见按钮尺寸 ≥40（目标 44）且非滚动控件在视口内；草稿条隐藏。
- **dart 全流程（真实按钮/滑杆）**：选纸切换 letter/100/laser 后回 a4/80/copy → 材质/重量提示/纸张摘要更新 → 开始折纸 → 步骤 0 图层与折痕提示 → 下一步真实图层数 ↑、摘要 64 位 → 上一步/下一步摘要一致 → 自动演示 Timer 推进 → 重置 → 6 步完成 → 真实 3D 网格 58 顶点/26 三角、token=`s6|lay16|face16|v58|…` → 发射台网格复用、4 滑块边界检查、值回写 Go 会话 → 投掷 → 飞行页 76 样本、真实 mesh 挂在飞行视图、token 含 `#s`。
- **首/中/末姿态与 Go 对照**：0% 姿态 `t=0 pos=(0,1.5,0) pitch=0.3491`；50% 与 Go 样本行独立线性插值误差 <1e-6（`mid t=1.203 pos=(8.7454,3.0979,0)`）；100% `t=2.406 pos=(14.0056,0,0)` 与冻结基线距离一致；飞机节点位置随姿态同步；request digest=`aeeef62c…cdf33d`、geometry digest=`1c82c850…98df7c`。
- **播放控制**：暂停冻结播放头（0.12s 内不变）→ 重播归零 → 50% 拖动 → 100% 不自动结算 → 跳过到结果；自然播放到 4× 结束自动结算且不重复记历史；取消飞行回到发射台、旧样本 token 读空、不记历史；再飞（24 m/s）距离 18.73 m > 基线 14.01 m；历史 2 条唯一。
- **结算 UI**：距离 14.0 / 滞空 2.4 / 最高 3.2、机型/纸/材质/投掷参数、距离与滞空挑战（88.31/98.43 m、29.2/31.2 s）、提取气动摘要（质量/翼展/翼面积/展弦比/重心）均来自 Go；落盘成功。
- **重开/历史/清空**：关闭重建主场景恢复 2 条历史与距离；历史屏 2 行可重播（进入 flight、时长一致、结算不增记录）；二次确认清空后空态显示并持久到重开。
- **草稿**：Suzanne a4/100/laser 折到第 3 步（草稿已落盘）→ 重开首页草稿条 `Suzanne · 3 / 11 · 100 gsm` → 继续恢复第 3 步与真实图层 → 上一步更新草稿到 2 → 回首页丢弃 → 重开仍无草稿。
- **三经典机型端到端**（真实 UI，各含 pause/0%/50%/100% 姿态与 digest）：
  - Suzanne a4/100/copy 28°/20：24.877 m / 4.059 s，125 样本，digest `c739af69…`；
  - Mach 5 a4/100/copy 40°/28：88.079 m / 12.191 s，369 样本，digest `60b1893c…`（显著大于 Suzanne）；
  - Sky King a4/70/news 20°/15：18.707 m / 3.947 s，121 样本，digest `bdc2ff46…`；
  - 重开后 3 条记录持久，最新为 Sky King。
- **七机型逐一**：dart/suzanne/mach5/skyking/nakamura/zerofighter/blackburn 均从机库→折序→完成，真实网格顶点/三角/token 非空，回首页。
- **键盘/非法输入/恢复**：真实 `InputEventKey KEY_RIGHT` 推进折纸步；非法 `set_throw 120°` 报错提示且保留权威角度、旧轨迹 token 读空；桥直接 `fly` gsm 90/`session_action` 未知字段均拒绝并 `invalidated:true`；重新同步后正常投掷/取消。
- **100 轮重复流程**：throw→settle→（每 5 轮 replay_last→cancel→否则 play_again），全部完成；历史封顶 20 条唯一；无保存失败；`elapsed_ms=7914`（约 79 ms/轮含落盘），存档 646,329 B（历史+草稿键），全流程峰值 RSS 465,649,664 B（约 466 MB），总耗时 16.1s。
- **主场景资源**：单次启动/退出 `--quit-after 5`：0.24s real，峰值 RSS 389,169,152 B（约 389 MB，含 3 个 3D 预览 SubViewport 与完整 UI）。

### 8.2 仍为逻辑级验证的项
- 无头下 SubViewport 使用 dummy 渲染，测试验证的是节点/网格/姿态/控件布局几何与状态，不是像素输出或真实帧率；真实画面需后续在允许前台的环境人工/自动截图验收。
- 自动演示只验证 Timer 至少推进 1 步与停止；800ms 折叠补间动画本轮未实现（步骤直接刷新内核状态）。

---

## 9. 构建产物：测试 App 与 DMG

- 命令：`make godot-dmg-macos`（内部 `godot-bridge-macos` → `--export-release "macOS"` → `codesign --verify` → `hdiutil create -format UDZO` → `hdiutil verify`）；退出 0。
- 产物（`build/desktop-macos/`，已 gitignore，未入 Git）：
  - `FoldFly.app`：170 MB；`Contents/MacOS/FoldFly` 70,730,464 B arm64 thin；`Contents/Frameworks/libfoldfly-darwin-arm64.dylib` 107,469,104 B arm64；`FoldFly.pck` 146,256 B；`icon.icns`、`PrivacyInfo.xcprivacy`、`Info.plist`（`com.foldfly.game`，短版本 1.0，版本 1.0.0，最低 macOS 11.0）。
  - `FoldFly-macOS-arm64.dmg`：52,036,123 B；内含 `FoldFly.app` 与 `Applications -> /Applications` 链接；`hdiutil verify` checksum VALID。
  - SHA-256：DMG `1b86a1e74aaf7cf86a0b12992959ed4ac532299902f539874993ed6694db37a4`；主可执行 `6876c3ad…2e2374`；PCK `af3752ad…cda66c`；Frameworks dylib `9acdd77a…b4ed07`（完整见 `final-dmg-app-sha256.txt`）。
- 签名：`codesign --verify --deep --strict` 通过；`codesign -dv`：`Identifier=com.foldfly.game`、`Format=app bundle with Mach-O thin (arm64)`、`Signature=adhoc`、`TeamIdentifier=not set`；entitlement `com.apple.security.cs.disable-library-validation=true`（ad-hoc 加载 GDExtension 动态库所需）。**无 Developer ID 证书，未公证**；`spctl --assess --type execute` 结果 `rejected`（exit 3，ad-hoc/未公证的预期行为，未关闭 Gatekeeper、未改系统安全、未去除隔离属性）。
- 实测：
  - 导出 `.app` 以 `FOLDFLY_SAVE_DIR` 隔离目录运行 `FOLDFLY_BRIDGE_PROBE=1 --headless --quit-after 3` 连续 3 次：全部 exit 0、0 错误；输出 `bridge=true`、schema 3、真实 dart 网格/飞行（14.0056 m、76 样本、digest `aeeef62c…`、chunks 8512、stale_read=0）。
  - 无探针 `--headless --quit-after 30` 连续 3 次：全部 exit 0、0 错误（完整 UI 启动、存档锁获取/释放、退出）。
  - DMG 只读挂载（`-nobrowse` 无 Finder 窗口）核验内容与 `codesign`；复制到 `/tmp/ff-final-install-sim/` 后运行探针 exit 0 同样输出真实内核结果；已 detach。
- **安装**：未向 `/Applications` 或 `~/Applications` 正式安装（本阶段为可启动测试 App + 可重复 DMG；正式首装/覆盖流程留待下一阶段，届时无需旧版数据迁移）。此前本机不存在 FoldFly 应用，故不存在可覆盖旧版。

---

## 10. 最终门禁（真实工作树一次跑完；日志均在 `out/mac-development/2026-12-24-stage2/`）

| 命令 | 退出码 | 结果 |
|---|---|---|
| `make gate-golden`（含 `--reload`，已安全化） | 0 | verify-golden 32 文件/56700 点 + 逐字段门禁 PASS；verify-v7 `--reload` OK（3 文件，v7/f6）；冻结夹具未被改写 |
| `make test-go`（gofmt/vet + go test，Darwin-arm64 内核 `-d=fmahash=n`） | 0 | 29 个包 ok（含新增 `internal/desktop`、`internal/strictjson`、`internal/platform/godot`、`internal/flight` 全过） |
| `npm test -- --maxWorkers=2` | 0 | 62 文件 / 561 测试全部通过 |
| `make calibrate-go` | 0 | 6/6 anchors 与几何重算 6/6；最大 delta 1.279e-13 |
| `make flight3d-validation` | 0 | 14/14 PASS，最大偏差 2e-12 |
| `make build-wasm` / `make build-app` | 0 / 0 | Go/WASM 应用可构建 |
| `make numprobe` | 0 | native↔wasm maxAbs 8.88e-16；js↔wasm maxUlp 0；native↔js maxUlp 2 |
| `make golden-probe` | 0 | G3 几何探针生成成功 |
| `npx playwright test --config=playwright.g2.config.ts`（系统 Chrome 159 headless） | 0 | 3 passed |
| `npx playwright test --config=playwright.g11.config.ts` | 0 | 67 passed（1.4m） |
| `make godot-test-macos`（probe/main/storage/playthrough） | 0 | 345 + 45 + 526 断言 0 失败；主探针真实网格/飞行 |
| `make godot-fresh-import-repro-macos` | 0 | `REPRO_CONFIRMED`（首次 134、二跑 0） |
| `make godot-dmg-macos` | 0 | app + DMG 导出、签名校验、hdiutil verify 全通过 |

夹具保护：`numprobe`、`golden-probe`、`e2e-g2` 仍会写 `tests/golden/g2-numeric/{native.jsonl,report.json,browser.json}` 与 `g3-geometry/probe.json`（既有行为）；本轮已把 arm64 产物另存为 `final-*.arm64.*` 并 `git checkout` 还原为 HEAD 内容，`git status tests/golden` 干净；`test-results/.last-run.json` 亦已还原。Windows 端门禁本机未运行（据实未测）。

---

## 11. 缺口与下一阶段建议（不附假按钮）

**P0 后续（下一阶段优先）**
1. 真实图形验收：在允许前台窗口的环境人工/自动截图对照 `docs/ui-reference.html`，测量真实 GPU 帧率、动画流畅度、深色/高对比/最小窗口与全屏；本轮仅逻辑/布局几何验证。
2. 折纸工作台补全：指针拖拽折痕（`fold.InteractiveTarget/EvaluateDrag`）、折痕偏差偏移（`draft.Edit.Offset` 已能存取与参与折叠/飞行，本轮自动折序未产生偏移）、撤销/重做按钮、步骤补间动画（800ms，可关闭/Reduce Motion）。
3. 发射台补全：拖拽蓄力（`internal/game/throwcontrol`）、虚线预演（Go 预演样本）、机翼 trim 滑块（`paper.ValidateTrim/TrimAero`）。
4. 挑战/生涯/每日/正式赛入口：复用 `internal/game/{challenge,career,daily,competition}` 与 `internal/app`；刷新 PB/幽灵/成就读写；当前原生历史仅本地新键，PB/幽灵键尚未接入写路径。
5. 自定义机库/版本/导入导出（`customplane`、`hangar`）、分享链接（`share`，含折序/成绩编码）与语言切换（en 字典已在桥中可读）。
6. 正式安装包流程：首装到用户目录/批准位置、升级保留数据、安装后真实交互验收；Developer ID/公证需主管提供证书（当前 ad-hoc，Gatekeeper `spctl` 拒绝是预期限制）。
7. F4 上游跟进：向 godot-go/Godot 提交最小复现（最小类注册 + Godot 4.8 headless 首次导入退出）；若未来 godot-go 升级或换薄桥，需复跑 345 合约断言与全部场景测试。
8. 跨平台精确哈希策略（F2/F3）请主管确认：本机已将记录平台精确断言完整保留、非记录平台以完整字段 ≤1e-8 门禁替代，并在 `verify-golden --reload`/vitest 中明确区分；Windows 端复跑以确认记录平台路径未被破坏。

**P1/P2（非本轮）**：幽灵叠加、慢动作 0.4×、音频（纸张/风声）、排行榜/奖杯展示、窄屏/移动端、Intel/universal 构建（当前只 arm64 thin）、签名发布自动化（用户禁止 Actions，保持本地脚本）。

---

## 12. 复现命令与证据索引

```bash
cd ~/Projects/foldfly
export GODOT_BIN=/Applications/Godot.app/Contents/MacOS/Godot
make godot-bridge-macos
make godot-test-macos              # 345 合约 + 45 存档 + 526 场景断言 + 主探针
make godot-fresh-import-repro-macos
make godot-dmg-macos
make gate-golden && make test-go && npm test -- --maxWorkers=2
```

证据目录 `out/mac-development/2026-12-24-stage2/`（本地保留、gitignore）：
- 门禁：`final-gate-golden.log`、`final-test-go.log`、`final-npm-test.log`、`final-calibrate-go.log`、`final-flight3d.log`、`final-numprobe.log`、`final-golden-probe.log`、`final-e2e-g2.log`、`final-e2e-g11.log`、`final-fixed-samples.log`
- Godot/场景：`final-godot-test-macos.log`、`playthrough.log`、`playthrough.time`、`storage-test.log`、`godot-probe-macos.log`、`godot-probe-main-macos.log`、`godot-import-safe.out`、`godot-import-safe.log`
- F4：`fresh-import-repro.log`、`fresh-import-repro-first.log`、`fresh-import-repro-second.log`、`fresh-import-c.log`、`fresh-import-go.log`、`fresh-import-real.log`、`fresh-import-godotgo-initonly.log`、`fresh-import-godotgo-emptyinit.log`、`fresh-import-godotgo-minclass.log`、`fresh-import-lldb.log`、`godot-first-import-crash.log`
- 打包：`final-godot-dmg-macos.log`、`godot-export-macos.log`、`final-dmg-app-sha256.txt`、`final-app-probe-1..3.log`、`final-app-run-1..3.log`、`final-copied-app-probe.log`、`final-spctl-assess.log`、`final-hdiutil-attach.log`、`final-hdiutil-detach.log`
- 夹具还原留档：`final-numprobe-native.arm64.jsonl`、`final-numprobe-report.arm64.json`、`final-golden-probe.arm64.json`、`final-e2e-g2-browser.arm64.json`

## 13. Git 提交与推送
- 提交：`23ea23bf162f17a9c3108559fd59cf52327a03c8`（main，30 files，+7236/−419；仅本轮源码/文档/脚本，无日志、二进制、安装包、存档或个人数据）。
- 推送：`git push origin main` 普通 fast-forward 成功（`4139a56..23ea23b  main -> main`）；`git ls-remote origin refs/heads/main` 核验 `23ea23bf162f17a9c3108559fd59cf52327a03c8`；未 force，未触发 Actions。
- 推送前 `git fetch origin main` 无远端新提交；仓库实际可见性仍为 PUBLIC（与任务书早期“私有”描述不一致，仅推公开项目源码与必要技术说明）；冻结夹具已还原并在提交前核对 `git status tests/golden` 干净。
- 后续文档补充（本节）以小提交推送，并以 `git ls-remote` 复核最终 SHA。
