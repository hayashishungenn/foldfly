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
