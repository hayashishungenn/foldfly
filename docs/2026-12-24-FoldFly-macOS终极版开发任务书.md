---
title: 一纸冲天 FoldFly macOS 终极版开发任务书
date: 2026-12-24
status: ready
base: 072c2b1d2d369ac49635d2a88497d6d996a0936d
executor: Claude Code CLI / High / Mac local main
---

# 一纸冲天 FoldFly macOS 终极版开发任务书

## 0. 任务定位与不可逾越的边界

用户要求 Mac 与 Windows 同一项目双端协作、深度调研语言架构、持续开发至 09:00、最终可安装成品、自动本地验收。执行者为 Mac 的 Paseo Claude Code CLI，思考强度 High，项目根目录 `/Users/hayas/Projects/foldfly`，真实 Git main，不派其他 Agent，不创建新分支、worktree 或重复项目。优先 CLI，不启动前台应用、不抢占用户桌面、不读屏或截图整个桌面、不调用 CUA；使用无头引擎、项目自身输出的图像/数据、浏览器 headless Playwright、日志和本地文件作为验收。没有真实 GPU/交互条件时标注未验，不能以 headless 模拟冒充实机画面或动画流畅度。

当前 Windows 根目录 `D:\Projects\foldfly`，私有远端 `https://github.com/hayashishungenn/foldfly.git`，main `072c2b1d2d369ac49635d2a88497d6d996a0936d`。编制检查 Mac 原不存在 FoldFly，已通过用户原有 GitHub keyring、临时代理正常 clone 该 main 到上述路径，HEAD 与 Windows 同一提交、工作树原为 clean。Windows 本地另有未提交 AGENTS.md、CLAUDE.md、旧调研与执行证据、build/desktop 和 web/vendor，不能覆盖或清理；新 Mac clone 不代表这些未提交文件已同步，执行中如需只读参考请向主管取对应文档，不操作远端未提交内容。Mac 环境已核实 Go1.27.5 darwin/arm64、Node v26.15.1、Xcode27.3；编制时未有 Godot/FoldFly 应用或 CLI，主管负责安装与版本核验，正式导出模板要与实装引擎精确匹配。主管已启动官方 Godot 4.8 standard（非 Mono）安装与模板下载（官方 TPZ 经 SHA512 核验后只安装 macos.zip；安装日志 ~/Documents/Jarvis-FoldFly/godot-template-install.log）；当前仓库没有 C# 源码，因此 P0 固定优先 standard 4.8、验证实际 ABI/头/API 与模板，无需额外安装 Mono/.NET。Windows 过去所用 4.8.stable.mono 只是既有环境，并不构成本项目必须使用 Mono 的依据；若标准版无头 GDExtension 测试失败，先提供实际错误、最小复现、匹配头信息与上游问题证据，才评估 Mono（不得无证据强装）。禁止自行安装不明二进制、强行更改系统安全设置、开启云端CI、Actions、自动化发布/打标签、额外付费。只通过已有 main 的普通 commit/push；本地验收通过后先 `git fetch origin main`、复核 upstream/差异和工作树，快进或正常无冲突合并才提交本轮明确文件并普通推送 main，绝不 force push、reset --hard、git clean、覆盖未保存内容；遇并行 Win 同 repo 冲突暂停合并/推送，留完整本地成果并报告。代码、文档、测试小步提交；大型二进制、模型、不应共享的用户资料、依赖/vendor、缓存、个人存档、诊断中的敏感信息不纳入 Git。保留既有安装标识、用户模式、存档版本与回退，若本机此前没有安装正式版，称“首次安装”而非覆盖。

MacBook Air M5 16GB，另有开发任务；仅在自己项目下工作，编译/集成时避免占满内存和 CPU，现有进程不强停，默认串行自己工程，记录资源压力和重试。原始任务书 AGENTS 明确本轮主分支执行、保留未提交内容、真实验收。用户不希望 GitHub 自动化，因此最新 `072c2b1` 删除 Actions 是正确状态，不引用旧 W7 CI 成功/失败作为当前门禁。

## 1. 已核实的架构事实，不凭空改技术栈

### 1.1 真实产品与当前缺口
这是「网页纸飞机工坊+确定性几何驱动纸飞机飞行模拟」，不是通用App，也不是任意全物理实时空气模拟。既有 Go 1.27.4 权威内核、Go/WASM 应用与 TS/v6 历史基线：
- `internal/fold`、`internal/paper`、`internal/aero`、`internal/aero/flight3d`、`internal/model`、`internal/flight`、`internal/geomunion` 负责拓扑、材料、几何驱动和正式计分路径。版本、坐标、单位、seed、几何digest、固定数值校准与正式成绩由 Go 内核统一。
- `internal/game/{accuracy,achievements,career,challenge,competition,customplane,daily,draft,ghost,hangar,playback,share,throwcontrol,winds}` 与 `internal/app`、`internal/ui`、`internal/i18n` 是共享玩法/状态/文案与共通接口，`internal/platform/js` 和 `internal/render2d` 是呈现与平台层。不能把物理或正式得分重写在 UI 运行时。
- `cmd/foldfly` 为 Go/WASM 桥；`cmd/foldflyapp` 为已有完整网页产品：`ui.go` mount/bind/action/render/页面状态、`foldworkshop.go` 草稿/手动折叠、`gameflow.go` simulate/prepareFlightFor/throw/onLanding/比赛/生涯/分享、`hangar.go` 自制机型与版本、`throwdrag.go` 手势、`view3d.go` 3D视图、`flightanalysis.go` 分析、`daily.go` 等已有实现。Three.js只渲染，Canvas默认/回退；旧 `src/` TS/Vite 是历史双跑与夹具参考，不是第二份正式引擎。
- `godot/` 的 Windows 现有是**原生壳而非完整游戏**：`godot/scripts/main.gd` 只有 `_ready()`、`_probe_bridge()`、`_mat/_box`、`_build_outdoor/_build_indoor`，程序化草地/跑道/靶线/湖/风向袋及室内场景。没有完整选纸、手动折叠、发射、真实轨迹消费和赛后归档等产品路径。
- `internal/platform/godot/godot.go` 纯 Go 跨界 MeshFrame/SampleFrame/LaunchSnapshot 已有测试；`cmd/foldflygodot/main.go` 通过 cgo/GDExtension 绑定，目前实际仅 Ping、Set/GetLaunch 标量往返、Set/GetMeshSummary、Set/GetSampleCount，不返回真实面片/飞行样本，也不调用权威飞行计算。GetLaunch 把值推入 `float32` 元素，这是 UI 展示/ABI 边界，不能把其截断值重新作为正式计分/摘要/分享的输入。只凭 `bridge=true` 或导出成功不能判定产品完成。
- Windows W7 最新记录：`make gate` 本地全绿，golden 32文件/56700点、verify-v7 3文件、6/6校准、flight3d-validation 14/14、Playwright G2 3条/G11 67条；solver-unify 已由逐字段大量 expect 改成聚合断言、仍检查每样本digest/landed/ok，报告最大标量差4.263e-14、样本差1.616e-13。Windows最终存在 `build/desktop/FoldFly.exe` 104,685,568B、FoldFly.pck 10,972B、libfoldfly-windows-amd64.dll 179,645,766B，per-user 安装脚本已有首装无头验收；**这些只证明壳与桥，不证明完整功能或正式安装器。** 正式Windows安装器/签名、真实GPU/实体触控等仍未测，Mac改造不得冒称已有。
- `Makefile` 真实 `godot-bridge` 永远输出 Windows DLL；`godot-export` 只支持 Windows Desktop；`godot/extensions/foldfly.gdextension.tmpl` 仅 windows.debug/release.x86_64，entry_symbol FoldFlyInit、compatibility_minimum=4.3、reloadable=false；`godot/export_presets.cfg` 仅 Windows preset。Mac必须显式加 arm64 构建/配置/导出，不把 Windows dll 重命名，也不替换Windows路径。

### 1.2 技术选择结论和成熟官方参考
结论：**保留 Go 权威业务/几何/数值核心，Godot 原生负责3D呈现、交互/桌面，Go/WASM完整Web作为平台对照及阶段保底；不做 Flutter、Rust、C++ 的全盘重写。** 现有 Go 内核已有大量成熟黄金夹具、回归与双端一致性资产，切换语言会重复移植全部数据、几何、校准、版本和游戏业务。只有可复现的桥ABI不稳定、泄漏或达不到性能预算才评估最小替代，不改正式计分真值。
- [Go 官方 Darwin/arm64 支持](https://go.dev/doc/go1.16)：Apple Silicon支持 cgo、c-shared 和 race 检测；因此在本机用 CGO_ENABLED=1、GOOS=darwin、GOARCH=arm64 构建 dylib 有技术可行性，但不等于当前 godot-go 必定可靠。优先实测。
- [Go 官方 WebAssembly](https://go.dev/wiki/WebAssembly)：js/wasm 及与同版本 wasm_exec.js 的配套方式；保留现有 make build-wasm/build-app 与 headless JS/浏览器回归，不能用另一版 wasm_exec.js 或默认 TS 取代 Go 真值。
- [godot-go 官方仓库](https://github.com/godot-go/godot-go/): upstream 当前 README 自述 API 实验性，可能有内存泄漏、Variant 覆盖不全面，Godot header 必须和实际 binary 匹配。仓内 go.mod 固定 v0.3.75，Win 既有日志上游参考 HEAD 2d9edb3f891f51746ccbb35251c8644ad0e9294d；不以最新版冒充匹配，不盲升依赖。独立生成头/API 与最小 probe，保留原来 W1 的零值类方法、标量路径、注销和 free 等已验证规避手段。出现 crash/泄漏要复现和测量后处理，不能吞错误。
- [Godot GDExtension 配置官方文档](https://docs.godotengine.org/en/latest/engine_details/engine_api/gdextension/gdextension_file.html)：按平台和架构 feature tags 声明真实共享库；Mac 导出共享库放入 .app/Contents/Frameworks。当前最新文档可能比安装版领先，执行必须按 Godot 实际 stable 版本核对。
- [Godot 官方 macOS 导出](https://docs.godotengine.org/en/stable/tutorials/export/exporting_for_macos.html)：支持 arm64/universal .app、Mac本机可导DMG；区分ad-hoc/Developer ID签名与公证。仅要求本机Apple Silicon可安装，别为未要求的Intel兼容强迫 universal；如声称 universal 必须 dylib 所有架构齐全。
- [Godot 官方 CLI](https://docs.godotengine.org/en/stable/tutorials/editor/command_line_tutorial.html)：`--headless --path ... --import`、`--export-release <preset> <path>`、真实可重复本地验收。用实际 `--help` 确认版本支持的命令，严禁抢占前台。
- [Godot 官方示例库](https://github.com/godotengine/godot-demo-projects) 取与实际引擎相配的稳定标签，参考 3D场景、Control UI、键盘/触控/手柄输入、储存序列化、程序化场景；引用实际许可证/路径。不是复制其 CharacterBody/RigidBody物理去驱动本项目飞行成绩。
- [Godot ArrayMesh 示例](https://docs.godotengine.org/en/stable/tutorials/3d/procedural_geometry/arraymesh.html)：从纯Go几何导出的顶点/索引/法线生成呈现网格，按几何revision缓存，禁止每帧重建；[SurfaceTool](https://docs.godotengine.org/en/stable/tutorials/3d/procedural_geometry/surfacetool.html) 作为复杂生成/法线参考，禁止假面片占位作为最终成品。
- [Godot 官方 C++ GDExtension](https://github.com/godotengine/godot-cpp) 是在 godot-go 硬阻塞时可调研的**薄桥候选**，不迁移求解器，不同时改语言与算法；冻结 Go ABI/数据契约，借助稳定 C 接口或独立 Go 核心调用，只有有可重复故障与清晰验收才替换适配层。Rust 并非必要，Flutter 官方 [Casual Games Toolkit](https://docs.flutter.dev/resources/games-toolkit) 适于移动2D/轻休闲；对于已具Go/WASM+Godot 3D呈现且大量现成逻辑的项目，从 Flutter/Rust 重写会产生更多重复代码、失去既有迁移价值。可保留 Web 版跨端能力，不以“5个平台统一”强行扩大本轮范围。

## 2. 先恢复实际基线（M0，P0）

读完整 AGENTS.md/BRIEF.md/PLAN.md、`docs/{DESIGN.md,ui-reference.html,GO-REWRITE-PLAN.md,GO-PARITY.md,AERO-VALIDATION.md,FLIGHT3D-VALIDATION.md,COORDINATES.md,FOLD-TOPOLOGY.md,REFERENCES.md}` 以及 2026-12-22 Windows软件任务书/执行日志、12小时自动执行任务书与记录；未同步的Win本地文档“不存在”应注明，不伪造。对照 actual code 重新列出完整/仅Web/仅壳/未实现入口矩阵。确认 Mac clone 无既有用户数据，且工作树未被另一任务修改。执行：
```bash
cd ~/Projects/foldfly
git status -sb
git rev-parse HEAD
git remote -v
git ls-files .github/workflows
uname -sm; sw_vers; xcodebuild -version
go version; go env GOOS GOARCH CGO_ENABLED; node --version; npm --version
command -v godot clang make
# 使用正式已安装 Godot 的实际 CLI
"$GODOT_BIN" --version
"$GODOT_BIN" --help
```
若工具不在PATH，用主管安装后的正式路径，例如 Godot app 内部 executable，禁止猜版本/路径。核对官方模板目录和版本、磁盘余量，不重新安装全局Go/Node/系统配置。根项目 clean 除本任务书及本轮文件，git fetch 后若 upstream新增Win共享改动先看diff，不跨设备覆写. Mac机内的可验证工具版本为准，不声称所有 Win测试已经在Mac通过。优先复现现有 Go/native+WASM+web 基线：
```bash
npm ci
make gate
make build-app
```
现有 `make gate` = gate-golden、gate-go、test-go(fmtcheck/vet/go test)、build-wasm、numprobe、golden-probe、calibrate-go、flight3d-validation、e2e-g2、e2e-g11；用相同冻结夹具比较而不更新黄金基线来迎合差异。测试需要 browser runtime 时优先本机已存在Chrome或Playwright明确有授权的headless；真实版本记下。若本机 GDExtension package导致 cgo/toolchain失败，单独隔离记录，先跑不含该包的纯Go回归再修，不把部分成功宣称为全门禁。保存开始前与完成后 golden manifest SHA，若探针临时生成可重复文件应还原本轮生成的差异，不篡改历史数据，不清用户文件。

## 3. macOS ARM64 原生桥与健壮性（M1，P0）

在现有 `Makefile` 追加 Mac 专用平台目标和可移植的公共目标，保留 Windows 目标和 export preset；明确 `GOOS=darwin GOARCH=arm64 CGO_ENABLED=1 go build -buildmode=c-shared` 输出本项目 `godot/extensions/<正确Mac arm64 dylib文件名>`。实际 Godot binary 与模板版本匹配，头/API版本、godot-go 锁定模块 SHA、C 编译器/Xcode SDK 写入报告。补 Mac debug/release arm64 feature tags，entry_symbol 仍准确 FoldFlyInit，reloadable=false；模板生成可重复，避免 import 前加载不存在动态库；生成物 gitignore。检查 `file`、`otool -L`、`nm` 是否真实 arm64 Mach-O、入口符号存在、所有依赖在允许位置，禁止通过链接到Windows DLL伪装适配。
复用 Window W1 ping/launch八标量/mesh摘要/sample count最小probe，增强真实往返与生命周期：用隔离测试场景 `--headless --path godot --import`，再设置 `FOLDFLY_BRIDGE_PROBE=1` 无头启动并检查 `bridge=true`、ping v7、八值一致、mesh摘要、轨迹数量；如果 class 未注册/duplicate/invalid Variant/parse error/崩溃立即排查，不让静默fallback成为正式产品。对 Go类型与 Godot打包精度区别设显式界限：UI浮点转换只为显示；内核固定Go Float64事实为成绩和分享/存档唯一输入。所有输入限制/缺省值/错误方式以现有业务合同为准，不加入第二套气动模型。
建立 headless bridge contract 测试覆盖：真实面片数组与索引、法线、坐标、revision、空/退化/非有限拒绝；真实Go生成的样本序列而非只有count；输入模型ID和校准版本、seed/digest固定；取消/重置/关闭/重复实例化/异常销毁，重复运行至少100轮，记录崩溃、Go heap、RSS/峰值、稳定后趋势、平均/p95耗时。避免频繁 cgo/Variant 转换、每帧分配大数组或传整JSON，分批获取/不可变缓存只在 revision 变更时刷新。出现内存漏/崩溃必须能重复、给出最小修补和测试。Go与Godot的ABI不确定性无法修复时，保留原有纯Go内核与已验证Web，报告替代薄桥方案及根因，禁止把低质静态壳称完成。

## 4. 真正原生游戏与Web体验一致（M2–M4，P0）

### 4.1 公共状态/数据，不另写一份游戏
把 `cmd/foldflyapp` 的 syscall/js/DOM 专属组件和共享 `internal/app, internal/game, internal/ui` 的行为明确区分；逐个对照路由/状态结构，缺少的共享 controller 抽离为不依赖 DOM、Godot 或 renderer 的Go代码，再让两个前端使用。先写合约和小测试，避免一次性重构整个应用。严格依照 `BRIEF`、`DESIGN` 和现有网页成品，不直接把 Web UI CSS 抄为原生，也不引入全新主题。
- 入口/机库：首页到折纸工坊、纸张规格/纸重材质、历史机型图鉴、预览（图片及数据从 data/planes JSON）、自定义机型/机库版本。加载、空、错误、禁用、返回、切换语言均有明确信息。
- 折纸：选纸、步骤/折痕提示、手动拖动/撤销重做/翻面/恢复草稿/取消、参数验证与已有自动/手动折叠要求一致。实际折叠之后调用 Go 已有几何与状态，保存版本及 revision；不让GDScript重写折叠数学、不单纯演动画冒充折纸完成。草稿断点、保存语义与原 `internal/game/draft` 一致。实测多个经典机型完整流程、误操作纠正、窄窗下不遮挡。
- 发射/飞行：参照现有游戏产品的发射操作、参数界面与已有状态冻结流程 `prepareFlightFor/freezeSnap/throw/onLanding`，真实计算由同一 Go 内核返回固定样本，Godot 姿态/位置插值仅为展示。3D相机轨道/缩放、室内/室外切换、靶线/风标、一键重置、暂停/快进/重放/ghost按照既有逻辑；Godot自身物理碰撞/帧率不能影响官方计分。3D桥不稳定时提供诚实且可用的现有2D/WASM fallback（显式提示，不冒充3D）。
- 赛后：距离、滞空、精准赛事和挑战、生涯、daily、个人纪录、成就、分析面板、分享、飞行重放以存在于Go产品的功能为基准。逐入口实现到达、结算、历史保存和恢复，已有的冻结版数据/格式不改。每个正式成绩来自同一权威Go路径，原有 42例/14深度样本和已有 web golden 的判据保留；不要修改公式或调参“调好看”。若以前的Web仍停在某功能灰态/计划态，标识“已有/计划/本轮实现/挂账”并给证据，不凭空声称 parity。
- 存档：平台存储适配使用 Godot 既有 `user://` 安全持久化，不写 repo/PCK/安装目录；新文件可原子写入、断电保留旧记录。测试迁移/损坏/重复打开/导入导出，隔离测试用户目录；旧v6与v7成绩、分享、ghost、机库、草稿只读归档，版本隔离，不混榜，也不清历史。对已有网页 JSON snapshot 的兼容性读实际 schema，不擅自迁移生产资料。用户只需要 Mac 本机版，跨设备源代码同步通过私有Git；不要把实际聊天/存档拉上GitHub，不引入云端账号/后端。
- UI视觉：遵循作业本×航空图鉴和现有色板、字体token、版式与可访问性。Mac trackpad、快捷键（原生合理Cmd+Q/W/Escape等，仅适用实际窗口），滚动、窄屏/最小宽、全屏、标题/按钮、深浅及禁用/空/错误/加载状态以实测为准。禁止无意义渐变、额外卡片、字号缩小掩盖溢出，不要求无关平台重构。

### 4.2 动画与性能必须实际测
在用户不允许前台GUI/读屏前提下，用 Godot无头可调度场景测试、项目自己可输出的渲染/性能数据、headless Playwright（已有Web版）验证动画。折叠展开/步骤切换、纸飞机可视飞行轨迹、进度/结算、场景切换、UI回退/暂停重放至少提供首/中/尾状态、实际时间戳、重入与中断、取消恢复、重复启动、逻辑与动画帧独立、关闭/降低动态效果的断言。从项目允许的离屏渲染方式输出本项目证据；无GPU或无法获取真实帧时标记“真实帧率未测”，不要把无头速度当实际画面。记录 RSS/Go heap、CPU、载入、bridge耗时p50/p95、构建产物体积。目标常规交互响应p95≤100ms，纯呈现稳定60fps对应16.7ms预算（真实显示性能必须标明实测前提）；内核结果无帧率依赖、内存无随重复场景切换无界增长。先以Mac实测基线对比，再定位热路径；仅优化展示缓存、批处理、GC压力、资源生命周期，禁止改真值精度/固定夹具。Web已有演示/截图只作为对照，不代表Native验收。

## 5. 全套验收与正式Mac安装包（M5，P0）

### 5.1 强制本地回归
每次跨层变更先相关 single tests，再全量 `make gate`；最终在真实工作树一次完整通过：(a) go fmt/vet/test 及所有固定 golden/v7 校准与历史帧样本；(b) Go/wasm/JS数值探针既有容差、原有G2 3条/G11 67条及本轮新增用例；(c) native bridge合约和场景 headless 探针、各产品入口 end-to-end 非模拟断言。测试快照固定种子和已有版本，表明哪些来自Win历史、哪些本机跑。保留输入/出参小样、时间、退出码、实际环境和无法完成项。任何新增失败先追根因，不能通过删除/skip/放宽夹具解决。Mac-only构建不可破坏Windows preset、DLL模板、Go/WASM target，若无法在Mac实跑Win则标记未实测并由Win端后续验收。
### 5.2 真实发行包
新增平台专用 Mac export preset 与目标，按实装Godot版本准确配置 arm64、bundle ID/图标/版本、保存标识及正确GDExtension共享库。版本/文件名以已有正式项目配置及用户名称为准，保留 `FoldFly` 产品英文名和「一纸冲天」界面；选定唯一 bundle id、后续不得随意变更。没有既有Mac ID则先记录设计决策，不能冒称原App升级。实际安装版推荐 `FoldFly.app` + `FoldFly-macOS-arm64.dmg`，DMG内 Applications 链接；避免把Windows exe/pck/dll、依赖缓存、无关项目资源、debug/full symbols放进正式包。
```bash
# 以新增的实际 Makefile 目标/模板替代这里的示意值
"$GODOT_BIN" --headless --path godot --import
"$GODOT_BIN" --headless --path godot --export-release "macOS" "$PWD/build/desktop-macos/FoldFly.app"
# 按实际正式导出或明确可重复的 hdiutil create 获取 DMG
```
使用 `file`、`otool -L`、`plutil`、`codesign --verify --deep --strict`、`codesign -dv`、`spctl --assess`、`hdiutil verify`、只读挂载核验 .app 内容、Mach-O arm64、GDExtension依赖、BundleID、版本、图标、可执行、资源和 Applications链接以及 SHA256。Developer ID/Notarization必须真实存在才称“已公证”；没有证书仅本地ad-hoc签名（如工具支持），不降级系统安全、不关 Gatekeeper、不删除系统隔离属性、不要求额外全局署名。记录真实签名、校验与限制。从确认的实际安装位置用项目CLI/无头smoke跑自己的应用及本地隔离验证流程，不打开任何前台窗口。正式首装若无旧版仅落到用户目录或主管批准位置，覆盖时仅处理本项目停止的旧实例与已验证同包ID版本，保留资料，不用新目录模拟覆盖。没有真实安装/实测则据实报告，不把文件存在当安装成功。
### 5.3 交付
`out/mac-development/<timestamp>/` 下保留本轮真实日志、测试报告、项目自身截图/动画帧/指标、缺陷清单、记录点。正式构建物置于明确稳定的 `build/desktop-macos/`，不要产生海量重复副本。最终报告至少包括：
1) 技术架构选型及对应官方来源、两端基线SHA与共享/平台特异边界；2) 既有功能/本轮修复/尚未完成的入口矩阵；3) 真实Mac arm64 bridge与引擎、输入/数值/布局/交互/动画/CPU/内存实测结果；4) 全部命令退出码与版本、原始证据链接和明确未测项；5) DMG/app准确路径、大小、SHA256、签名/公证/安装验证；6) 兼容性、用户数据保留情况；7) Git本轮提交与普通推送结果、远端核验SHA，若阻塞写明未推送。
截止北京时间09:00继续推进至可验收，而非仅到点停工：先P0桥及完整业务最短流、P0回归和安装包；P1全部玩法/视觉/性能；P2额外设备和低优调研，不随意开启付费、系统危险操作、扩大支持平台。每阶段失败可复现并记录，工作量过大须交真实阶段可用产物及缺口，明确“非终极版/未完成”，不能交壳伪称终极版。若09:00前全套目标未完成则保持明确续跑断点和优先级。最终产品需以现有Web中的真实玩法完成用户可用Mac版本，不能只有印证启动/桥probe的空壳。
