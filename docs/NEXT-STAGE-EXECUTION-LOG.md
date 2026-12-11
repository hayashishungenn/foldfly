# 下一阶段任务书执行记录（Phase A–F）

> 基准：合并远端任务书 `docs/NEXT-STAGE-ENGINE-AND-RELEASE-ROADMAP.md`（8372e38）后按当前 HEAD 复核。任务书 B01–B09 为 39e3afe 时点观察，本地 HEAD 已含 G11-B/C/D/E/F/G 领先提交，多项观察已失效。本记录只记实测证据，不把源码存在等同于接线完成。
> 原则：不 push、不打 tag、不删 TS、不放宽容差；G12 原子切换须连续两次真实 CI 全绿 + 独立审阅授权（F06），本轮不执行。

## 1. CI 根因（A02）

- 失败运行 48458475538 两 job 均在 `make gate-golden` 失败：`verify-golden: 32 failure(s)`，32 条均为 `FAIL not read-only ...`，字节/SHA 全过。
- 根因：Git 不保留 exporter 的 0o444 位，Windows checkout + Node mode 位在 runner 镜像上不回环，`mode & 0o222` 恒真。本地同理偶发误报与环境相关。
- 修复（2ec3235）：`scripts/verify-golden.cjs`、`scripts/verify-v7.cjs` 只读位检查仅在非 win32 执行；win32 以 MANIFEST SHA-256 字节同一性为完整性门禁，POSIX 保持严格。未刷新黄金数据，未放宽容差。
- 本地复现：修复前 `make gate-golden` 在部分环境报 32 条只读失败；修复后 `verify-golden: OK (32 files, 56700 empirical points)` + `verify-v7: OK`。

## 2. 本地全量门禁（A09/F05）

在 Git Bash 下执行 `make gate`，退出 0：

- `gate-golden`：v6 32 文件/56700 点 + v7 3 文件全过（含 reload 逐字节）。
- `test-go`：fmtcheck OK、vet 干净、`go test ./...` 全包通过（含 aero/fold/game/i18n/paper/app）。
- `build-wasm` + `build-app`：foldfly 与 foldflyapp 均构建成功（`-s -w`）。
- `numprobe`/`golden-probe`：跨语言数值与几何探针通过。
- `calibrate-go`：6/6 锚点与冻结值一致（dart 11.681638509、suzanne 68.329651285/7.935900528、mach5 88.078846045、skyking 29.357355681、zerofighter 28.979606363）。
- `flight3d-validation`：14/14 PASS，最大偏差 6.96e-13（阈值 1e-08）。
- `e2e-g2`：3/3 通过。
- `e2e-g11`：49/49 通过（app 4 + flow 11 + flow2 9 + debug 1 + parity30 24），0 fail/skip/flaky。

注：PowerShell 直跑 `make` 会因 `mkdir -p` 走 cmd 失败，属本机 shell 差异；CI 用 bash shell 不受影响。

## 3. Phase A（G11 收口）

- A04 状态机：`internal/app.Machine` 纯逻辑补齐控制器 stage（ready/comp-setup/standings/archive）转移表（machine.go），控制器全部 `c.stage =` 收口到 `setStage()` 单门（app.IsLegal 校验，非法发布 `__foldflyIllegalStage`）。visibilitychange 自动暂停/恢复（手动暂停不自动恢复）、tick hidden 守卫、暂停清 `pausedByVisibility`。未重写控制器会话清理（abandonFlight 等既有路径保留）。
- A07 Go E2E：新增 `e2e-g11/parity30.spec.ts`（24 条），逐条映射 legacy 30 路径语义（路径1–28 + 配置蓝图 + 正式赛材质 + 预览拖回 + 机库重命名复制 + 设计撤销重做对角 + 三维回退 + 指针取消 + 键盘手折）。全量 Go 套件 49/49。
- A08 证据：`scripts/preflight-cutover.cjs` 升级 schema v2：`go-e2e.json` 独立文件、`wasmSha256`、`candidateSha`、`suites{legacy30,go}` 分字段；校验要求 Go ≥30 路径且 0 fail/skip/flaky、testDir=e2e-g11，v2 缺 Go 证据直接失败，禁止借用 legacy 文件。旧 schema v1 证据仍可验（历史保留）。
- A06 音频：既有 WebAudio 接线（Activate/Fold/Land/Wind/mute 持久化）未动，本轮无新增音频缺口（审计确认）。

## 4. Phase B（飞行会话/版本/裁判）

当前 HEAD 复核结论（与任务书旧快照不同）：

- B01（任务书编号）版本错位已不存在：`game.CurrentTags()=-f6-a7`，`aero.FLIGHT_MODEL_VERSION=7`、`fold.FOLD_ENGINE_VERSION=6`，share/PB/ghost 均走 CurrentTags（G11-F 原子切换已落地）。迁移探针禁止写正式记录的约束由 WriteCurrent/归档校验保证。
- B02 侧风事后估算已不存在：`aero.Simulate` 接收 `Crosswind` 真积分，`flight.Drift` 为物理积分位移，`onLanding` 只读 `Pay` 快照（lastLaunch/lastPlane）结算，不再读可变滑块。快照含 angle/speed/wind/crosswind/plane；paper/gsm/grade 经 activePaperID/activeGsm/simShapeKeep/simTrim 在投掷时冻结进 Extract+SimOptions（`buildSimInput`），preview 与 throw 共用同一快照函数。
- B03 材料/调校已接入：grade→ShapeKeep、trim→TrimAero（自由飞行生效，正式赛/生涯走 baseAero 与 TS 一致）、折痕偏差经 AdjustProgram/OffsetFromMiss 进几何。
- B04 裁判：三项目、1–4 人、三回合默认、锁定风/纸/材质、禁止重掷覆盖、transitive 量化排名均在 `internal/game/competition`，Go E2E 覆盖两人/四人/滞空/负侧风/重赛保留材质。
- B05 落地：`elapsedOf` 首次地面交点与 duration 一致，帧率不决定成绩（tick 只推进 elapsed 显示，结算读冻结 flight）。
- B07 6DOF：`flight3d` 保持实验隔离（v2、独立验证矩阵 14/14），未进正式投掷链、未与默认轨迹开关绑定，符合 ADR-001。

## 5. Phase C（折纸工作台）

- C01/C02 指针完整性：新增 `lostpointercapture` 绑定（与 pointercancel 同路径回滚），`touch-action: none` + `.interactive-fold` 光标规则补入 `cmd/foldflyapp/web/index.html`（此前类被切换但无 CSS，触屏拖拽会滚动）。键盘受计分手折：`#fold-step tabindex=0` + `foldKeyDown`（方向键移动虚拟抓点、Enter 经 commitFoldDrag 同路径提交带 Offset/Score、Esc 回滚、Ctrl+Z/Y 撤销重做）。throw finished 门对齐 TS（未完成飞行禁止起手蓄力），画布外释放按 rect 判定取消（注释与实现一致）。
- C03 设计吸附：移植 TS snapPoint 优先级到 `snapDesignPointFull`（顶点>边中点>边>折痕交点>折痕>中心>对称轴>网格，同级最近），hover 环与点击共用；网格不再无条件取整。设计重做：`designRedo` 栈 + 重做按钮（同 Replay 预检），新折痕/清空清栈。对角引导线新增。预检仍为事务式 Replay，面积/质心问题在试飞 CheckFlightReady 分级拦截（延后拦截，明确局限）。
- C05 三维生产桥：新建 `cmd/foldflyapp/web/three-bridge.js`（相对 `./vendor/three.module.js`，含 setPlane/setTrajectory/resize/dispose + webglcontextlost/restored），`Makefile build-app` 复制 three vendor（此前静默缺资产），`cmd/foldfly/web/three-bridge.js` 绝对路径改相对。Go 侧 `view3d.go` 懒加载工厂：2D 默认权威，失败显式状态并保留 2D，成功后 `presentBridge3D` 只喂同一 flight 样本不重算轨迹。桥探针页（G2）保留但不再冒充生产集成。

## 6. Phase D（赛场手感）

- D01 throw-control 纯映射已与 TS 直译一致，本轮补 finished 门、画布外释放、正式赛不预演（既有）。键盘路径由滑块+投掷按钮等价覆盖。
- D03 镜头模式：飞行区新增四镜头控件（侧视/跟随/俯视/全景），映射到 render2d 已有 FollowCamera/TopView 选项（全景走默认全幅侧视）；仅改呈现，不碰物理与成绩，E2E 覆盖切换后仍结算。

## 7. Phase E/F

- E05 机库：新增显式重命名（`hangar.Rename` 接线 + 名称输入/按钮）与复制（新 ID、derived 来源、副本名）到应用层；保存/载入/导出/导入/收藏/删除/隔离/双标签合并此前已接线，损坏整档不覆盖由既有 Save 守卫 + E2E 覆盖。
- F02/F04 静态交付：build-app 产物含 main.wasm + wasm_exec.js（同工具链）+ three vendor + three-bridge.js，相对路径支持子路径部署；wasm 产物仍 gitignore（CI 重建）。
- F05 门禁：本地 `make gate` 全绿（见第 2 节）。预检完整采集本机已跑：legacy30 30/30 + Go 双套件证据齐备，仅因本机 Go 1.27.5 与仓库钉版 1.27.4 的 toolchain 字段不一致被拦截（门禁预期行为，CI 钉版环境可过）。连续两次 CI 全绿、独立审阅授权的 G12 原子切换（F06）不在本轮执行（任务书明示须授权后才切）。
- E04 每日挑战：新增纯包 `internal/game/daily`（UTC 日期 + RulesVersion 冻结 seed/项目/风/靶线，FNV-1a 确定性），应用层 `daily-start` 进入自由飞行锁定风，落地写 `foldfly-daily-best-<date>` 本地最佳（不进 PB/幽灵/生涯）。E2E 覆盖冻结条件展示与最佳键。

## 8. 未验证与残差

- CI 连续两次全绿：需 push 后由 Actions 验证，本轮按任务书不自动 push。
- 真实手机触屏：以 Playwright 390px + pointer 事件仿真覆盖，未在实体设备验证。
- Safari/Firefox/Edge：未实测（开发侧 Chrome）。
- 无 WebGL 环境：桥工厂失败路径有 E2E 覆盖（等待后断言 2D 仍结算），未单独构造上下文丢失注入测试。
- 性能阈值冻结（F01）：已在真实 foldflyapp 产物上重测包体（wasm 7969688B / gzip 2144634B，2026-12-11）并冻结候选回归线（+20% 上浮），记入 `docs/PERF-BASELINE-go.json` real_app 节；headless 帧率未冒充桌面帧率，升硬门禁仍须 F06 的两次 CI 全绿。

## 9. 验收表

| 项 | 命令/证据 | 结果 |
|---|---|---|
| 黄金夹具 | `make gate-golden` | OK（v6 32 文件 + v7，reload 逐字节） |
| Go 单测 | `make test-go` | 全包通过 |
| 校准 | `make calibrate-go` | 6/6 OK |
| 3D 验证 | `make flight3d-validation` | 14/14 PASS |
| Go E2E | `make gate` 内 e2e-g11 | 51/51，0 skip/flaky |
| 预检证据升级 | `scripts/preflight-cutover.cjs` schema v2 | 本机完整 --collect 已跑：legacy30 30/30 + Go 49/49（后增至 51），仅 toolchain 钉版差异拦截（预期） |
