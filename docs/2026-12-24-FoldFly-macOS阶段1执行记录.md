# 一纸冲天 FoldFly · macOS 终极版 · 阶段 1（M0 基线 + M1 arm64 原生桥）执行记录

> 日期：2026-12-24（北京时间 00:35–01:40）
> 执行：Claude Code CLI（Mac 本机，main 原地，单线，无额外 Agent）
> 任务书：`docs/2026-12-24-FoldFly-macOS终极版开发任务书.md`（base `072c2b1d2d369ac49635d2a88497d6d996a0936d`）
> 状态：**阶段 1 完成，待 Jarvis 独立审核后派下一阶段。当前仍是「真实内核桥 + 启动壳」，不是终极版、不是完整可玩游戏。**

---

## 1. 环境与依赖接管（实际日志）

| 项 | 实测值 | 证据 |
|---|---|---|
| 主机 | macOS 27.3 (26C62) arm64；Xcode 27.3 / Apple clang 21.0.0 | `out/mac-development/2026-12-24-stage1/versions-and-hashes.txt` |
| Go | go1.27.5 darwin/arm64（CGO_ENABLED=1；仓库 go.mod 声明 1.27.4） | 同上 |
| Node / npm | v26.15.1 / 11.21.3（Windows 基线为 v26.13.1，见 F3） | 同上 |
| Chrome | Google Chrome 159.0.8154.113（Playwright `channel: chrome` headless） | 同上 |
| Godot | `/Applications/Godot.app` **4.8.stable.official.6b1d9928d**，arm64 thin Mach-O，官方签名 TeamIdentifier 6K46PWY5DM；CLI `/Users/hayas/homebrew/bin/godot` 同版本 | 同上 |
| 导出模板 | 经代理接管一次断点续传：`Godot_v4.8-stable_export_templates.tpz` 1,351,038,273 B，SHA512 与官方 `SHA512-SUMS.txt` 一致（`1a9f1180…69f7e307`）；官方脚本校验后仅提取 `macos.zip`（118,562,250 B）与 `version.txt`（`4.8.stable`） | `~/Documents/Jarvis-FoldFly/godot-template-install.log`、上表 |
| 代理 | `127.0.0.1:7897`（用户提供）；仅用于下载/依赖/gh，不改系统代理 | `~/Documents/Jarvis-FoldFly/godot-template-download.log`、`git fetch` 经代理成功 |
| 未安装 | 未装 Mono/.NET、未购买、未开启 Actions/CI、未改系统安全设置 | — |

模板安装脚本输出：`Verified official SHA512, installed macOS template /Users/hayas/Library/Application Support/Godot/export_templates/4.8.stable 118562250`。

## 2. 改动文件（本轮范围）

| 文件 | 说明 |
|---|---|
| `internal/platform/godot/contract.go`（新） | 纯 Go 桥契约 schema 2：目录、折叠解析、严格 3D 网格构建与二进制编码、权威飞行、输入校验；不 import js/DOM/Godot |
| `internal/platform/godot/contract_test.go`（新） | 契约单测：7 机型真实网格、退化/空/非有限拒绝、二进制精确往返、校验边界、冻结基线容差 1e-8、100 轮确定性 |
| `internal/platform/godot/godot.go` | `LaunchSnapshot` 补 JSON tag（字段名不变，旧测试兼容） |
| `cmd/foldflygodot/main.go` | GDExtension 桥：保留 W1 旧方法，新增 catalog/fold_state/fold_mesh/mesh_*/fly/samples_*/reset/cancel/runtime_stats/get_launch_exact；互斥锁 + panic 转 JSON 错误 |
| `godot/tests/bridge_contract.gd`（新） | 无头合约探针：198 项断言 + 100 轮生命周期/性能/Go 堆统计 |
| `godot/scripts/main.gd` | 启动探针追加 schema 2 输出（真实 dart 网格 + 权威飞行），保留 W1 原有输出 |
| `godot/extensions/foldfly.gdextension.tmpl` | 追加 `macos.debug/release` 及 `*.arm64` 条目；Windows 两条保留 |
| `godot/export_presets.cfg` | 追加 `[preset.1] macOS`（arm64、`com.foldfly.game`、1.0/1.0.0、ad-hoc）；`[preset.0] Windows Desktop` 未改 |
| `godot/README.md` | 更新为 4.8 现状 + macOS 命令与精度边界说明 |
| `Makefile` | 新增 `godot-bridge-macos` / `godot-import-macos` / `godot-probe-macos` / `godot-probe-main-macos`；Darwin-arm64 下 `test-go` 加 `KERNEL_GCFLAGS`（见 F1）；Windows 目标原样保留 |
| `.gitignore` | 忽略 `build/desktop-macos/`、`cmd/foldflyapp/web/vendor/`、`test-results/`、`out/` |
| `docs/2026-12-24-FoldFly-macOS终极版开发任务书.md` | 任务书原文纳入仓库（本轮新增） |

未改：`internal/fold`、`internal/aero`、`internal/flight`、`internal/game`、`internal/paper` 任何业务/物理代码与常量；任何 `tests/golden` / `tests/fixed-samples` 冻结夹具；`src/` TS 资产。

## 3. M0 基线复现（真实结果）

证据目录：`out/mac-development/2026-12-24-stage1/`（本机保留，已 gitignore）。

| 命令 | 退出码 | 结果 |
|---|---|---|
| `npm ci` | 0 | 依赖安装完成 |
| `make build-app` | 0 | `cmd/foldflyapp/web/main.wasm` 8,178,826 B |
| `make build-wasm` | 0 | 生成 `cmd/foldfly/web/main.wasm` 及 vendor three（vendor 已在仓库） |
| `make calibrate-go` | 0 | 6/6 anchors 与冻结值、量级一致；geometry recompute 6/6（delta 最大 1.279e-13） |
| `make flight3d-validation` | 0 | 14/14 PASS，最大偏差 maxAbs=2e-12 |
| `make numprobe` | 0 | native vs wasm 最大差 8.88e-16；native vs js maxUlp=0（注意：会覆盖 `tests/golden/g2-numeric/{native.jsonl,report.json}`，本轮已另存并 `git checkout` 还原） |
| `make golden-probe` | 0 | 生成 `tests/golden/g3-geometry/probe.json`（本轮已另存并还原） |
| `e2e-g2`（Playwright + 系统 Chrome headless） | 0 | 3 passed（首次因未先 `build-wasm` 缺 `cmd/foldfly/web/main.wasm` 超时；补构建后通过） |
| `e2e-g11` | 0 | 67 passed（1.5m） |
| `npm test`（vitest） | 1 | 559/561 通过；2 个失败均在 `tests/empirical-equivalence.test.ts`，原因同 F3（V8 平台差异） |
| `make test-go` | 2 | 27 个包 ok，仅 `internal/flight` 的 `TestFixedSamplesMatchRecordedBaseline` 失败（见 F2）；`internal/fold`、`internal/paper` 在 F1 修复后通过；`cmd/foldflygodot` 现在可编译并通过测试 |
| `node scripts/verify-golden.cjs` | 0 | OK（32 files，56700 empirical points；先将 v6/v7 夹具 `chmod a-w` 对齐 POSIX 只读要求） |
| `node scripts/verify-v7.cjs` | 0 | OK（3 files，v7/f6） |
| `make gate-golden`（带 `--reload`） | 2 | 见 F3：TS 重导出 `suzanne` trajectory hash 不匹配，且导出器在抛错前改写了 `tests/golden/v6/anchors/calibration-6.json`；已 `git checkout` 还原并复核 SHA |

未运行/未验证：Windows 端 `make gate`、Windows DLL/export presets 的实际构建（Mac 无法实跑，按任务书标记未实测）；本机真实 GPU 帧率与动画（本轮尚无完整 UI，且无前台窗口）。

## 4. 发现与根因（需主管/审核关注）

### F1（已修复）macOS arm64 Go 编译器的 FMA 收缩与冻结夹具不一致
- 现象：未加标志时 `internal/fold` 的 `TestTopologyMatchesGolden`（dart patch 末位差，如 `Y0=-1.1257e-16` vs `0`）与 `internal/paper` 的 `TestMaterialProfilesGolden`（`creaseCrispness` 差 1 ULP）失败。
- 根因证据：同代码 `GOOS=darwin GOARCH=amd64` 经 Rosetta 运行两个测试直接 PASS；Go 在 arm64 默认把 `a*b+c` 合成为 FMADD（`useFMA`），amd64 默认 `GOAMD64=v1` 不合成。
- 修复：`Makefile` 在 `Darwin-arm64` 下对内核包加 `-gcflags=foldfly/internal/...=-d=fmahash=n`（Go 1.27 自带的重定位/禁用 FMA 调试开关，仅对 `foldfly/internal/...`，只影响本机编译）。修复后 `internal/fold`、`internal/paper` 全部通过，`fixed-samples` 的 66/66 request digest 与 JSON 几何摘要与 Windows 基线逐位一致。
- 代价/风险：① 首次编译会向 stderr 输出数千行 `fmahash triggered [DISABLED]` 调试文本（约 250 KB，已缓存后静默，日志见 `godot-bridge-macos.log` / `test-go.log`）；② 该开关属于 Go 编译器内部调试接口，随 Go 版本固定（go.mod 1.27.x / 本机 1.27.5）可用，若未来升级 Go 需复核并补一条“无 FMA 几何摘要”回归。未改任何公式、常量或夹具。

### F2（未改夹具，需审核决定）`fixed-samples` 样本逐位 digest 是记录平台相关的
- 现象：加 F1 后 `TestFixedSamplesMatchRecordedBaseline` 仍失败：65/66 子例仅 `sample digest drifted`；同一日志中 `request digest changed` 0 次、`summary drifted` 0 次、`landed/sample count` 全对（`fixed-samples-detail.log`）。
- 根因证据：① 差异从**第一个样本**（t=0，未积分）就出现：`alpha` 为 `-2.12e-17` vs `-0`、`cl` 末位不同，来自 Go `math` 超越函数实现差异；② 同一 `Go 1.27.5` 在 macOS amd64（Rosetta）上默认跑也失败 51/66；③ Go 的 `math` 在 arm64 用 `exp_arm64.s` 等汇编、amd64 用 `exp_amd64.s`，且 amd64 纯 Go 路径按 CPU FMA 特性分叉；冻结基线由 `go1.27.4 windows/amd64` 录制（`docs/GO-REWRITE-PLAN.md:24`）。因此该 SHA-256 只在录制平台+工具链成立。
- 现状与原则：物理输出在既有 1e-8 容差内一致、request 几何摘要逐位一致；**未修改 `baseline-go.json`、未放宽断言、未 skip**。`make gate` 因此在 Mac 上不能全绿。
- 需要审核决定（下一阶段前）：
  - 方案 A（推荐，最小改动）：保留 Windows/amd64 上精确 digest；在非记录平台仍强制 request digest + 1e-8 摘要 + landed/count，并将“样本逐位 digest”断言限定到 `GOOS=windows && GOARCH=amd64`，同时在测试注释与 README 记录根因；不改任何冻结值。
  - 方案 B：在 `internal/kmath` 提供跨平台确定性超越函数并让内核全面改用——会改变 amd64 现有数值（与 Windows 冻结样本摘要不再逐位一致），工作量大，收益仅限“跨平台逐位”。
  - 方案 C：保持红灯，作为已知 Mac 差异写入门禁说明（不影响桥/玩法开发，但 `make gate` 无法宣称全绿）。
- 在此之前，Mac 侧可执行门禁为：`node scripts/verify-golden.cjs`、`node scripts/verify-v7.cjs`、`make test-go`（除该 1 项外全绿）、`calibrate-go`、`flight3d-validation`、`numprobe`、`golden-probe`、`e2e-g2`、`e2e-g11`。

### F3（未改夹具，需审核决定）TS/v6 在 macOS Node 26.15.1 上的 V8 末位差异
- `make gate-golden`（`--reload`）报 `Error: trajectory hash mismatch: suzanne 08de116bafe3a8aabd25f164d722d265d23920d7ff004cd64ae92e49f9c66f35`；`npm test` 的 2 个失败同样给出 `08de116b…` vs 期望 `47646e51…`（`tests/empirical-equivalence.test.ts`）。
- 同一 TS 源码在 Windows Node v26.13.1 下逐位一致；属 V8 版本/平台数学差异，与 F2 同类。**不要**在 Mac 上直接跑 `make gate-golden`：导出器先写文件后校验，会在失败前改写 `calibration-6.json`（本轮已还原并验证 `verify-golden` 32 文件 SHA 全对）。
- 待审核决定：是否同样把精确 hash 测试限定到记录平台，或等 Windows 端复核；本轮未改。

### F4（已知限制，已复现）全新 `.godot` 的首次无头 `--import` 编辑器退出崩溃
- 现象：删除 `.godot` 后首次 `godot --headless --path godot --import` 在完成导入、加载编辑器布局与主场景后退出码 134，`handle_crash: Program crashed with signal 11`，回溯仅 `main` + Go `runtime.sigfwd.abi0/sigfwdgo`（信号被 Go runtime 转发）；同一工程第二次及之后 `--import` 退出 0（连续 3 次）。
- 复现：`/tmp` 全新拷贝去掉 `.godot` 两次均 134（`godot-first-import-crash.log`、`godot-fresh-import1.log`、`godot-fresh-import-verbose.log`）；实验性省略 `RegisterSceneTerminator` 后仍 134（说明不是注销回调本身；疑似编辑器退出卸载 Go c-shared 库 / 信号转发交互，未改仓库代码）。
- 影响面：仅“编辑器首次导入退出码”；导入产物正常生成；正常运行时（`--quit-after` 3 次）、合约探针（4 次）、导出后的 `.app` 启动探针全部退出 0、无崩溃。
- 缓解：`--import` 跑两次或接受首次 134 后校验 `.godot/extension_list.cfg` 存在；后续阶段考虑以最小 C 扩展/上游问题证据评估或避免编辑器卸载路径（不擅自换 Mono）。

## 5. M1 arm64 原生桥（实现与实测）

### 5.1 构建与 ABI
- `make godot-bridge-macos`（CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 `-buildmode=c-shared`）→ `godot/extensions/libfoldfly-darwin-arm64.dylib` 106,694,562 B，SHA-256 `cddbba402a1dba14e12b13c9cd204dd6319b06e16f1a0b46be83dcd57b21bdbc`。
- `file`：Mach-O 64-bit dynamically linked shared library arm64；`nm -gU`：`_FoldFlyInit` 存在；`otool -L` 仅 `libresolv`、CoreFoundation、Security、libSystem（系统允许位置）。
- 绑定：`github.com/godot-go/godot-go v0.3.75`（go.sum `h1:sG4aCqWApqdQUfI/VgRlmYklGZ2K7UWmTWWYpdXFuUM=`；`go version -m` 显示 `-gcflags=foldfly/internal/...=-d=fmahash=n`、`CGO_ENABLED=1`、base `072c2b1`+dirty）。该模块头/接口上游面向 Godot 4.7（README），实际引擎 4.8.stable 实测可加载、注册、调用；`compatibility_minimum = 4.3`、`reloadable = false`、`entry_symbol = FoldFlyInit`。**头文件/引擎差一个 minor 是已知风险**，后续每阶段继续用真实引擎回归；若出现 API 崩溃再按任务书收集最小复现与上游证据。
- `.gdextension` 由模板生成（`godot/extensions/foldfly.gdextension` 已 gitignore）：Windows 条目原样保留，新增 `macos.debug/release` 与 `macos.*.arm64`。

### 5.2 契约 schema 2（Go 计算、场景只展示）
| 方法 | 返回 | 说明 |
|---|---|---|
| `ping()` / `bridge_info()` | String | `foldfly-bridge/v7`；schema=2、flight model 7、fold engine 6、7 机型/7 纸规/8 材质、样本行宽 14 |
| `catalog()` | String(JSON) | 来自 `data/planes`（go:embed）、`paperdata`、`paper`；含每步标题/说明/类型与输入边界 |
| `fold_state(json)` | String(JSON) | 任意步的 2D 层多边形快照 + digest；清空缓存 |
| `fold_mesh(json)` | String(JSON) | 严格构建真实 3D 面片（`ViewFaces3d`）→ rev（含坐标 SHA 前缀，调整折痕也换 rev）、面/三角/顶点数、缓冲字节数 |
| `mesh_vertices/normals/indices/face_ids()` | PackedByteArray | binary64 xyz / binary64 法线 / int32 索引 / int32 面 ID（小端）；测试断言精确位往返 |
| `mesh_meta()` / `get_mesh_revision()` | JSON / String | 缓存元数据 |
| `fly(json)` | String(JSON) | 权威链路：`ResolveFold → flight.Prepare → flight.Run`；返回 distance/duration/height/drift/landed、`requestDigest`、模型 7、fold 6、seed=0、提取的 Aero、精确 launch 快照 |
| `samples_meta()` / `samples_chunk(offset,count)` | JSON / PackedByteArray | 14 列/样本（`t,px,py,pz,pitch,psi,phi,vx,vy,vz,alpha,beta,cl,cd`）binary64；按需分块，不在每帧/每次读样本重算或传整 JSON |
| `reset()` / `cancel()` | JSON | 清空网格/样本/launch，可重复；取消后不残留旧轨迹 |
| `runtime_stats()` | JSON | 强制 GC 后 Go heap/sys/goroutines（生命周期探针） |
| 旧 W1：`set_launch/get_launch/set_mesh_summary/get_mesh_summary/set_sample_count/get_sample_count` | 原样 | Windows 启动探针兼容；`get_launch` 仍为 float32 展示值（绑定元素截断），新增 `get_launch_exact()` 返回精确 f64 |
- 精度边界：绑定 `PackedFloat64Array.PushBack/Set` 上游接受 `float32`；因此所有 f64 网格/轨迹改走 `PackedByteArray` + 场景 `to_float64_array()`/`to_int32_array()`，探针用 `0.10500000000000001`（float32 截断会偏 ~6e-9）验证精确到 1e-15。成绩/摘要/分享/存档唯一来源是 Go Float64 JSON 值；场景插值与转换不回写内核。
- 输入校验：机型/纸规/材质存在、GSM 正有限、角度 0–75°、速度 6–28 m/s、风/侧风 ±4 m/s、trim 按 `paper.ValidateTrim`、模型仅 `legacy-empirical-v7`、步数 0..N；错误以 `{"ok":false,"error":…}` 返回，绝不 panic 跨 cgo。
- 拒绝项：空 3D 状态（如未到展翼步）、顶点 <3、共线退化、NaN/Inf、越界索引、越界样本区间、非法 JSON。

### 5.3 实测（证据日志均在 `out/mac-development/2026-12-24-stage1/`）
- `go test ./internal/platform/godot -count=1`：PASS（含 7 机型真实网格、`dart 2:0` 折痕偏移改 rev、二进制精确往返、dart 20°/15 m/s 对冻结基线 1e-8 通过、跨风侧向通道、15 项非法输入、100 轮确定性）。
- `make godot-probe-macos`（`godot/tests/bridge_contract.gd`）：**198 项断言 0 失败**，`RESULT ok checks=198 failures=0 elapsed_ms=199.8`（`godot-probe-macos.log`）。
  - 真实性：dart mesh `rev=s6|lay16|face16|v58|…`、faces 16 / tris 26 / verts 58、缓冲 1392/312/… B；7 机型均产出非空网格；dart 20°/15 m/s 结果 distance=14.0056110158086 m、duration=2.40560850813945 s、height=3.23705419159118 m、samples=76，`requestDigest=aeeef62cbec4abbd…` 与冻结 `baseline-go.json` 的 digest 完全一致；Mach 5 大力投掷 > Suzanne 滑翔（物理方向）；Sky King 滞空真实；侧风 4 m/s 产生非零 drift 与 z/psi 样本。
  - 校验/生命周期：14 类非法 fly + 3 类 fold_state 错误 + 未展翼网格均拒绝且后续调用正常；reset/cancel 清空且可重复；100 轮 × 7 机型轮换（fold_mesh + fly + chunk + 10 轮插入 reset/cancel + 每轮 instantiate/free）：0 错。
  - 性能（无头引擎，Arm 本机，非真实画面帧率）：fly p50 1.225 ms / p95 3.547 ms / max 3.674 ms；mesh p50 0.190 / p95 0.501 ms；samples_chunk p50 0.012 / p95 0.062 ms；instantiate p50 0.004 / p95 0.008 ms — 远低于常规交互 p95 ≤100 ms 预算（本轮尚未测 UI 交互/真实 GPU 帧率）。
  - 内存：Go heap（forced GC）before `1,111,184 B` → after `1,118,232 B`（+7,048 B），goroutines 1 → 1，totalAlloc 157,780,528 B / 97 次 GC（`GOHEAP … go=go1.27.5`）；RSS 峰值 166,821,888 B（约 167 MB，含 Godot 本体），另两次 167,198,720 / 167,133,184 B（`godot-probe-run1..3.time`）。
  - 主场景探针 `make godot-probe-main-macos`：`bridge=true`、`ping=foldfly-bridge/v7`、旧 8 标量/网格摘要/样本数原输出保留；新增输出 `schema=2`、`dart mesh rev=s6|lay16|face16|v58|hefc171022add`、`dart fly ok=true distance=14.0056110158086 duration=2.40560850813945 height=3.23705419159118 samples=76 digest=aeeef62cbec4abbd chunks=8512`。
  - 导出试用：`godot --headless --path godot --export-release "macOS" /tmp/foldfly-export-trial/FoldFly.app` 退出 0；`FoldFly.app` 170 MB，arm64 thin，Identifier `com.foldfly.game`，ad-hoc 签名（`codesign --verify --deep --strict` 通过，entitlement `com.apple.security.cs.disable-library-validation=true`），dylib 位于 `Contents/Frameworks/`，`icon.icns`、`FoldFly.pck` 存在；导出 `.app` 以 `FOLDFLY_BRIDGE_PROBE=1 --headless --quit-after 3` 启动退出 0 并打印同一真实 dart 网格/飞行结果（`exported-app-probe-trial.log`）。**这是试用导出，不是 M5 正式包/DMG/安装**；本轮未生成 DMG、未覆盖安装、未做 Developer ID/公证（无证书，仅 ad-hoc）。
- 稳定性：`--import` 连续 3 次退出 0（首次全新 `.godot` 的 F4 除外）；主场景无探针启动 3 次退出 0；合约探针 4 次退出 0。

## 6. 明确未完成 / 下一阶段（M2–M5，不在本轮范围）
- **M2–M4 未开始**：Godot 内尚无纸规/材质/机型选择 UI、分步折叠动画与手动折痕、发射台/轨迹/3D 姿态演示、结算/挑战/生涯/每日/比赛/自定义机库/分享/记录/存档写入、键盘触控交互、i18n、设计 token 主题与真实画面截图。本轮只交付可被这些 UI 消费的权威内核桥与启动壳。
- 当前 `godot/scripts/main.gd` 仍是程序化室外场地壳 + 启动探针；**不代表终极版**。
- 存档接口（Godot `user://` 原子写入）、旧 v6/v7 只读归档、Web JSON snapshot 兼容均未实现。
- 正式 `FoldFly.app` + `FoldFly-macOS-arm64.dmg`（Applications 链接）、安装、签名/公证评估未做（试用导出已证明 4.8.stable 模板与 arm64 preset 可用）。
- 真实 GPU 画面/动画帧率、触控板手势、可访问性未测（按约束未开前台窗口/未读屏）。
- F2/F3 的门禁策略待 Jarvis 审核；F4 的编辑器首次导入退出崩溃待后续定位/缓解。
- 仓库可见性提醒：任务书称“私有远端”，实际 `gh repo view hayashishungenn/foldfly` 返回 `visibility: PUBLIC`（`viewerPermission: ADMIN`）；本轮推送按用户明确指示走普通 main，已确认不带日志/存档/二进制。

## 7. 复现命令（阶段 1）
```bash
cd ~/Projects/foldfly
export GODOT_BIN=/Applications/Godot.app/Contents/MacOS/Godot
make godot-bridge-macos          # 106 MB arm64 dylib + 生成 .gdextension
make godot-probe-main-macos      # bridge=true + schema 2 真实网格/飞行输出
make godot-probe-macos           # 198 checks / 100 rounds / PERF / GOHEAP
go test ./internal/platform/godot -count=1
node scripts/verify-golden.cjs && node scripts/verify-v7.cjs
make calibrate-go && make flight3d-validation
```
证据索引：`out/mac-development/2026-12-24-stage1/`
- 环境/哈希：`versions-and-hashes.txt`
- 基线：`calibrate-go.log`、`flight3d-validation.log`、`numprobe.log`、`golden-probe.log`、`e2e-g2.log`、`e2e-g11.log`、`npm-test.log`、`test-go.log`、`fixed-samples-detail.log`、`gate-golden.log`
- 桥：`godot-bridge-macos.log`、`godot-probe-macos.log`、`godot-probe-main-macos.log`、`godot-probe-run1..3.{log,time}`、`godot-import-run1..3.{log,time}`、`godot-boot-run1..3.log`
- 问题：`godot-first-import-crash.log`、`godot-fresh-import1.log`、`godot-fresh-import-verbose.log`
- 导出试用：`godot-export-trial.log`、`exported-app-probe-trial.log`
- 夹具还原留档：`numprobe-native.arm64.jsonl`、`numprobe-report.arm64.json`、`golden-probe.arm64.json`、`e2e-g2-browser.arm64.json`（冻结文件已恢复为 HEAD 内容）

## 8. Git 提交与推送
- 提交：`52bab8e63a03c9a50116b612f9fcafd8237bab7b`（main，14 files，+2470/−31；本轮明确文件，无日志/二进制/存档）。
- 推送：`git push origin main` 成功（`072c2b1..52bab8e  main -> main`），`git ls-remote origin refs/heads/main` 回报 `52bab8e63a03c9a50116b612f9fcafd8237bab7b`；工作树 clean（除已 gitignore 的本地证据 `out/`、构建产物）。
- 远端可见性实测为 PUBLIC（与任务书“私有远端”描述不一致，见第 6 节提醒）；未开启 Actions/CI，仅普通 fast-forward push，未 force。
