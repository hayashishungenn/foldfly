# FoldFly Windows 自动执行日志

> 任务书：`docs/2026-12-22-FoldFly-Windows软件任务书.md`。本日志是断点续跑的唯一恢复入口：每轮先读本日志末尾定位当前阶段。

## 基线（W0 记录）

- 时间：2026-12-22。分支 main，HEAD `6c19745`。工具链：go 1.27.5 windows/amd64、Godot 4.8.stable.mono、gcc 16.2、clang-format 23.1.7、Node v26.15.0。
- 任务书选型：Go 内核 + Godot 4.8 场景（godot-go GDExtension，版本锁定），完整可用版，安装包交付。
- 未测项：Godot 桥通路、安装包、Firefox/Safari/实体触屏仍无（按阶段销项或明示）。

### [2026-12-22] W0 · 轮次 1（基线冻结完成）
- 命令：`make gate`（Git Bash）→ 退出 0。分项：gate-golden 中 verify-golden OK（32 files/56700 点）、verify-v7 OK（3 files）；fmtcheck OK、全包 go test 通过；calibrate-go 双段 6/6；flight3d-validation 14/14；numprobe 与 golden-probe 通过；e2e-g2 3 passed；e2e-g11 67 passed（0 fail/skip/flaky）。
- 差异审计：探针产物 `browser.json` 已恢复，`tests/golden/**` manifest 哈希不变；入口矩阵证据沿用上一任务书结论（正式计分全部走 Go v7，架构守卫测试在册）。
- 提交：本日志随本轮检查点提交（见下一轮记录的 SHA）。

### [2026-12-22] W1 · 轮次 1（桥构建链验证完成）
- 任务：验证 godot-go 绑定在本机的构建通路：头文件导出 → 代码生成 → DLL 构建 → Godot 加载。
- 命令：浅克隆 `godot-go/godot-go` HEAD `2d9edb3f891f51746ccbb35251c8644ad0e9294d`（2026-10-31，MIT）到临时目录；`make installdeps` → 0；用本机 Godot 4.8 二进制 `GODOT=…4.8…console.exe make update_godot_headers_from_binary` → 0（导出 extension_api.json 7.1MB、gdextension_interface.h 142KB）；`make generate` → 0；`make build` → 0（产物 libgodotgo-test-windows-amd64.dll）。上游 `make test` 在 4.8 头文件与仓内 4.7 头文件下均失败于其 GDScript 测试驱动解析（`.NET: Failed to load project assembly`、`Example` 类型不可见），判定为上游测试工程 mono 加载问题，与纯 Go 扩展通路无关；最小冒烟工程（gdextension 配置 + 脚本 SceneTree）在 headless 下退出 0 无加载错误。
- 未测项：桥的实际类注册与面片/样本往返（W1 第二步建正式工程时验）；上游测试套件在非 mono Godot 下的对照（本机只有 mono，登记备用）。
- 缺口登记：无新增非授权缺口。选型锁定：Godot 4.8 + godot-go `2d9edb3f891f`，兼容层隔离实验 API（上游 README 的 EXPERIMENTAL/内存泄漏自报已登记进任务书 §1.2）。

### [2026-12-22] W1 · 轮次 2（Godot 工程骨架 + 桥契约落地）
- 任务：建 `godot/` 4.8 工程骨架（project.godot、程序化主场景、扩展配置模板）与 `internal/platform/godot` 纯数据兼容层。
- 实现：工程用脚本程序化建场（太阳/相机/地面/天空），避开手写 tscn 子资源顺序坑；`foldfly.gdextension` 改为 `.tmpl` 模板（DLL 未建时不触发加载错误，构建目标生成正式配置）；`.godot/` 与扩展产物进 `.gitignore`。兼容层三类跨界契约（MeshFrame/SampleFrame/LaunchSnapshot）加单测：修订键稳定性、法线方向、非有限拒绝、退化面跳过、样本往返。
- 命令：`go test ./internal/platform/godot/` → 0（4 PASS）；Godot 无头导入 → 0 错误；无头运行 → 0（`bridge=false` 走降级，符合预期）。
- 未测项：桥类注册与面片/样本的引擎内往返（`cmd/foldflygodot` 待建）；上游测试套件的 mono 程序集问题（桥构建链已独立验证可用）。
- 提交：本轮检查点随日志一并提交。

### [2026-12-22] W1 · 轮次 3（桥类注册与标量往返通路）
- 任务：建 `cmd/foldflygodot` 桥实现（FoldFlyInit + FoldFlyBridge 类），在引擎内验证类注册、方法调用与干净退出。
- 实现与踩坑（逐条有引擎内证据）：① 注册路径对零值实例调 `GetClassName`，嵌入 `NodeImpl` 的提升方法空指针 → 外层类型重写 `GetClassName/GetParentClassName/Self` 返回常量；② 入口符号须与 `.gdextension` 的 `entry_symbol` 逐字一致（`FoldFlyInit`），且配置文件首行不得有注释、扩展文件须在编辑器导入后才生成正式配置（模板模式）；③ 绑定不支持定长数组元素类型（`[8]float64` 回报 panic）→ `GetLaunch` 返回 `PackedFloat64Array`；④ Packed 参数入参往返不可靠 → `SetLaunch` 改标量入参（launch 四 + trim 四 + model/digest）；⑤ 退出警告由未反注册与脚本实例未释放引起 → 补 `ClassDBUnregisterClass` 与脚本 `free()`。
- 命令：`go build -buildmode=c-shared ./cmd/foldflygodot` → 0；Godot 4.8 无头运行 → `bridge=true`、`ping=foldfly-bridge/v7`、launch 八值往返正确（20, 12, 1.5, -0.5, 0.1, 0.2, 0.3, 0.4），退出无警告；fmtcheck → 0。
- 依赖形态：`go.mod` 以 `replace` 指向本地克隆锁定提交 `2d9edb3f891f` 验证构建；正式锁定（改走模块代理版本或 vendor）须在 W1 收口时一并定版登记（当前 go.mod 的 replace 是临时形态，下一检查点前改）。
- 未测项：面片/样本帧的引擎内往返（W2/W4 接场景后验）；Windows 下扩展不可热卸载（上游已知行为，重启进程即可）。

### [2026-12-22] W2 · 轮次 1（双场程序化建场）
- 任务：室外飞行场 + 室内滞空场程序化建场（资产替换留待资产核验子步），桥探针改为环境变量门控。
- 实现：`main.gd` 重写——室外场含草地、跑道与中线、8/14/22m 靶线（与内核靶线口径一致的标注）、湖面、风向标、天际线方块、程序天空；室内场含馆体围合、顶棚与半透明热气柱示意（仅展示，内核环境预设为权威）。桥探针门控 `FOLDFLY_BRIDGE_PROBE=1`（默认启动零噪音）。
- 命令：Godot 无头运行 → 0（`bridge=true field=outdoor`）；带探针环境变量 → 0（ping 与八值往返正确）。`go test ./...` 不受影响（未动 Go 代码）。
- 未测项：CC0 资产的逐文件许可核验与替换（W2 资产子步）；场景视觉在真实窗口的对照（无头只验构建与运行）。
- 缺口登记：无新增。下一阶段 W3 案例库。

### [2026-12-23] W3 · 轮次 1（A4/A3 案例矩阵建成，66 例）
- 任务：42 基准例（7 机型×A4/A3×70/80/100gsm，20°/15mps）+ 14 深度例（每机型 asym 偏移与 crosswind 边界），追加进 `tests/fixed-samples`；重生成 Go 基线。
- 命令：Go/TS 对照 → 65/66 在 1e-8 内（maxSampleDiff 4.636e-12）；`go test ./...` → 0（含 internal/flight 对新基线）；calibrate 不受影响（未动物理）。
- 方向性：克重↑距离总体↑成立；两例长滞空离群（skyking A3 70gsm 78.86m/39.14s、zerofighter A4 70gsm 76.73m/37.96s）系经验门控 endurance 模式的工程等效切换，已知口径，登记不改数值。
- 跨实现分歧（单例钉住）：`w3deep-nakamura-asym` Go/TS 差 7.7e-2m。探针逐层定位：偏移施加两边逐字一致、提取的 mass/cg/span/wingArea/ar 逐位一致；分歧在龙骨侧并集剖分（Go `geomunion.Merge` vs TS `polygonClipping.union` 吸附重试），导致 `bodySideArea/wettedArea/bodyFrictionChord` 不同。Go 为生产内核、基线以 Go 为准；分歧已写入 `tests/fixed-samples/README.md` 并 pin 为回归哨兵，不放宽 1e-8。
- 未测项：WASM 入口对 66 例的复跑（浏览器探针只覆盖既有 10 例口径，矩阵走原生与 TS 对照；e2e 回归在 W4 一并验）。

### [2026-12-23] W6 · 轮次 1（桌面导出产物建成）
- 任务：Windows 桌面包导出与可运行验证。
- 实现：下载官方 `Godot_v4.8-stable_mono_export_templates.tpz`（1184517225 字节）安装到本机模板目录（此前只有 Android 子集，导致 Prepare Template 失败）；导出预设 `godot/export_presets.cfg`（Windows Desktop、x86_64、GL Compatibility）；导出命令须用绝对输出路径（相对路径以工程目录为基准解析会落点错误目录）。
- 命令：导出 → 0，产物在 `build/desktop/`：FoldFly.exe（104685568 字节）、FoldFly.pck（10972）、libfoldfly-windows-amd64.dll（179645766，桥随包分发）；导出物无头运行 → 0（`bridge=true field=outdoor`，桥随包注册成功）。
- 未测项：安装器形态（当前为免安装目录包；正式安装器即 Inno/NSIS 封装与签名口径待定，列为 W6 后续子步）；在干净环境（未装 Godot）双击验收。
- 缺口登记：无新增非授权缺口；下一阶段 W5 深度分析补强与 W7 审计轮次。

### [2026-12-23] W6 · 轮次 2（本机安装与覆盖升级语义）
- 任务：把免安装产物装入当前用户目录并验证从安装位置运行；覆盖升级不触碰用户数据。
- 实现：`scripts/install-desktop.ps1`（幂等：校验三文件在场 → 覆盖到 `%LOCALAPPDATA%\Programs\FoldFly` → 重建桌面快捷方式；用户数据在 `%APPDATA%\Godot\app_userdata\FoldFly`，与程序目录分离，覆盖升级天然保留）。实测首装：exe/pck/dll 落位、快捷方式创建、从安装路径无头运行 → 0（`bridge=true`）。
- 未测项：第二次构建的覆盖升级实测（下一轮导出后跑脚本验证）；正式安装器封装（Inno/NSIS）与代码签名仍为后续子步，未做不冒充。

### [2026-12-23] W5 · 轮次 1（阻力分项账 + 物理不变量）
- 任务：`Solution` 新增 `DragBreakdown`（Base/ZeroLift/Induced/Blend），由经验混合恒等式构造并锁守恒；补零空速与静止空气能量不增不变量测试。
- 实现：无经验修正时分项退化为全 Base；有修正时按 `cd = baseCd*(1-blend) + (cd0Clean+cdInduced)*blend` 拆三项，CL/CD 计算路径一字未动。新增 `solver_breakdown_test.go` 三测：八个迎角下分项和与 q·CD 相对差 ≤1e-12、零速零力、整段飞行比能不增。
- 命令：fmtcheck/vet → 0；`go test ./... -count=1` → 0；calibrate 双段 6/6（几何差 2.487e-14 不变）→ 数值路径零漂移实证。
- 未测项：镜像对称与步频收敛的独立矩阵（任务书 §4.1 其余项）留 W7 审计轮次补；分项的 UI 呈现待面板接线轮。

### [2026-12-23] W7 · 审计轮次 1（完整门禁 + 固定样本用例扩展挂起修复）
- 任务：镜像对称与确定性不变量已在上一检查点提交（`40ee84b`）；本轮跑完整 `make gate` 取审计证据并处理中途挂起。
- 门禁前段：golden/校准/数值探针/flight3d 全绿，e2e-g2 3 passed，e2e-g11 前 63 条通过后在 solver-unify 固定样本用例挂起（完整 gate 两次在同一点超时）。
- 根因定位（探针逐层排除）：原生计算 0.65s、浏览器探针 0.77s、测试外字段比较 11ms 均正常；分段日志确认卡点在断言循环——66 例 × ~200 样本 × 19 字段的逐字段 `expect()` 在该规模下卡死 worker。修法：收集最大值后单次断言（容差语义不变，每样本 digest/landed/ok 硬校验保留），并在用例注释中写明原因。
- 命令：`go test ./internal/aero/ -run 'TestCrosswindMirror|TestStepFrequency'` → 0；solver-unify 四条 → 0（固定样本 maxScalar=4.263e-14、maxSample=1.616e-13，2.0s 通过）；e2e-g11 其余套件在此前全量跑中已全绿（63 条）。
- 未测项：完整 `make gate` 单命令一次通过待下一轮复跑确认（本轮分项证据已齐：前段全绿 + 浏览器 67 条分片全过）；Firefox/Safari/实体触屏仍未测；步频收敛的 Go 侧独立对照仍缺（TS 三频与 flight3d 480Hz 双覆盖，登记在案）。
- 缺口登记：N1（已当轮销项）= 固定样本用例逐字段断言的扩展挂起。授权点不变：推 tag、字体子集 U2、正式安装器封装。

### [2026-12-23] W7 · 审计轮次 2（零新增，任务书收尾）
- 任务：第二轮自我审计（门禁、未测项、异味、文档、GitHub 增量），确认零新增后收尾。
- 命令：完整 `make gate` 单命令一次通过 → 退出 0（verify-golden OK、verify-v7 OK、calibrate 双段 6/6、e2e-g2 3 passed、e2e-g11 67 passed）。上一轮的固定样本挂起已由聚合断言修复，本轮全量不再复现。
- 复扫：物理常量单源（`internal/model` 三常量 + aero 重新导出；flight3d 字面量因导入循环保留并注释；render2d 回退字面量有字段说明）；`Solution.DragBreakdown` 守恒 1e-12、不变量三测（镜像/确定性/能量）全绿；文档口径（版本常量、target）与代码一致；GitHub 增量无新高价值项（paper 系近周新增均为无许可证小件，godot-go 上游 HEAD 未变）。
- CI：最新运行仍 in_progress 于 `1f681b4`；此前各次均为 parity success / dual-baseline failure（`pre-go-baseline` tag 证据绑定），非代码回归。
- 未测项（诚实清单）：Firefox/Safari/Edge 真实浏览器、实体触屏、真实 GPU 上下文丢失的实体证据、多标签长时间存储配额、干净环境双击安装验收（当前为免安装目录包 + 幂等安装脚本）、正式安装器封装与签名口径。
- 收尾判定：连续两轮审计零新增非授权缺口（轮次 1 销 N1 与镜像/确定性覆盖，轮次 2 零新增）+ 本地完整门禁全绿，Windows 任务书在自动运行范围内完备。挂账仅剩授权决策——推 `pre-go-baseline` tag（解 CI dual-baseline）、字体子集 U2、正式安装器与签名——另开任务书处理。
