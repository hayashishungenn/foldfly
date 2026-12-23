# Godot 工程目录说明

桌面版工程（Godot 4.8；macOS 使用官方 standard 版，Windows 既有 mono 环境保留，仓库无 C# 源码）。
Go 内核经 GDExtension 桥接入：兼容层在 `internal/platform/godot`（纯 Go 数据契约与校验），
桥实现在 `cmd/foldflygodot`，场景只展示不算气动。构建与验证命令见仓库根 `Makefile` 的 `godot-*` 目标。

- `project.godot` — 工程配置（GL Compatibility，1280×720）
- `scenes/main.tscn` — 入口场景（当前为启动壳 + 程序化场地；完整玩法 UI 在后续阶段接入）
- `scripts/` — 场景胶水脚本（不含物理）
- `tests/bridge_contract.gd` — 无头桥合约探针（schema 2，`make godot-probe-macos`）
- `extensions/` — GDExtension 桥（`*.dll` / `*.dylib` 与生成的 `foldfly.gdextension` 为构建产物，不进仓库）

## macOS arm64（2026-12-24 阶段 1）

```bash
make godot-bridge-macos     # 生成 godot/extensions/libfoldfly-darwin-arm64.dylib + foldfly.gdextension
make godot-import-macos     # 无头导入（首次无 .godot 时编辑器退出可能 134，重跑即可）
make godot-probe-macos      # 合约探针：网格/轨迹/权威飞行/校验/生命周期/100 轮
make godot-probe-main-macos # 主场景启动探针（FOLDFLY_BRIDGE_PROBE=1）
```

契约（schema 2）要点：成绩、摘要与轨迹只由 Go 内核计算；网格顶点/法线/索引与样本以
Little-Endian binary64/int32 的 `PackedByteArray` 跨边界（避免 godot-go `PackedFloat64Array`
元素的 float32 截断），场景侧 `to_float64_array()` 精确解码。`get_launch()` 仍是 W1 探针的
float32 展示值，精确值用 `get_launch_exact()` 或 `fly()` 返回的 JSON。
