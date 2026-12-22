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
