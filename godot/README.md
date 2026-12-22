# Godot 工程目录说明

桌面版工程（Godot 4.8 mono 锁定）。Go 内核经 GDExtension 桥接入：
兼容层在 `internal/platform/godot`（纯数据契约），桥实现在 `cmd/foldflygodot`（待建），
场景只展示不算气动。构建与验证命令见仓库根 `Makefile` 的 `godot-*` 目标（W1 补齐中）。

- `project.godot` — 工程配置（GL Compatibility，1280×720）
- `scenes/main.tscn` — 入口场景（地面/光照/相机占位，W2 换飞行场）
- `scripts/` — 场景胶水脚本（不含物理）
- `extensions/` — GDExtension 桥（DLL 为构建产物，不进仓库）
