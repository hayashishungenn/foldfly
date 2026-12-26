# 一纸冲天 FoldFly

中文 | [English](README.en.md)

FoldFly 是“选真实纸张 → 按经典机型折序折纸 → 投掷 → 由几何驱动的空气动力学计算飞行成绩”的纸飞机工坊与飞行模拟项目。

## 独立桌面版 · 0.9.0（构建 13）

双击 FoldFly.app 即可离线使用。Godot 4.8 负责工作台和飞行场景，应用内置的 Go 动态库负责折纸、飞行计算和本地存档。玩家无需安装开发工具或启动服务器。

在机库直接选择机型，或点「开始试飞」从经典尖头机开始。顶栏可以切换昼夜或关闭动效。试飞结束后可查看高度曲线，橙点标出最高点。

## 真实能力

- **真实纸张与材料**：7 种规格（A4 / A3 / A6 / A5 / B5 / Letter / 正方形）；克重与 8 种材质资料，折叠兼容性预检，材料差异进入折痕定形与气动提取。
- **七款经典机型与折序**：经典尖头机、Suzanne、Mach 5、Sky King、Zero Fighter 等由 `data/planes/*.json` 数据驱动；支持分步折叠、撤销/重做、自动演示、折痕拖拽、折痕偏移进入几何。
- **几何驱动的气动与飞行**：`internal/aero` 从折叠几何 + 纸张克重计算质量、重心、翼面积、展弦比等（不手调气动参数）；飞行模型 v7、折纸引擎 v6；侧风/顺风、阵风、投掷角度/速度/调校（上反、翼梢、后缘）与三维飞行视图（Godot SubViewport）。
- **玩法与记录**：自由挑战、每日挑战（距离/精准/滞空，确定性种子与风况）、历史纪录、图鉴。
- **本地持久化与安全**：`internal/platform/desktopstore` 使用 OS `flock` 独占锁、临时文件→`fsync`→校验→原子替换→目录同步→回读确认、确认屏障前后核对主/备/标记身份与字节、备份轮转、损坏证据归档、待确认标记与显式 `Accept current` / `Restore backup` 两种恢复选择；更新版本写入的存档以只读方式打开并阻止降级写回。测试仅使用独立 `0700` 合成工作区（`FOLDFLY_SAVE_DIR` / 受控 `TMPDIR`），不触碰真实用户存档。
- **三个校准锚点数量级吻合**：Suzanne 69.14 m、Mach 5 88 m（历史里程碑 88.31 m）、滞空 27.9 s / 29.2 s（Sky King / Zero Fighter 工程近似，分别对应用户记录的 2009 / 2010 里程碑）；Go 校准见下方 `make calibrate-go`。公式、坐标与审计见 [docs/AERO-FORMULAS.md](docs/AERO-FORMULAS.md)、[docs/COORDINATES.md](docs/COORDINATES.md)、[docs/AERO-VALIDATION.md](docs/AERO-VALIDATION.md)、[docs/MATERIALS.md](docs/MATERIALS.md)、[docs/FOLD-TOPOLOGY.md](docs/FOLD-TOPOLOGY.md)、[docs/DESIGN.md](docs/DESIGN.md)。

## 本地构建与测试

Apple 芯片 Mac 构建需要 Go 1.27.4 或以上、Xcode 命令行工具、Godot 4.8 和对应导出模板。桥接脚本使用带补丁的 godot-go 私有副本。首次导入排错和 Windows 构建见 [桌面工程说明](godot/README.md)。

```sh
make godot-bridge-macos
make godot-import-macos
make gate
make godot-dmg-macos
```

`make test` 执行 Go 检查和单测，`make gate-go` 加跑几何探针、校准和三维验证。Apple 芯片 Mac 上的 `make gate` 还会验证原生桥、存档和场景流程。应用与 `FoldFly-macOS-arm64-v0.9.0.dmg` 位于 `build/desktop-macos/`，仅本地临时签名，未做 Developer ID 签名和公证。

## 存储锁、恢复与迁移说明

- **事务与锁**：同一存档目录仅允许一个写持有者；写者经 OS `flock` 独占并执行临时文件写入 → `fsync` → `rename` 原子替换 → 目录同步 → 回读确认。读/竞争失败者只读打开，不删除、不安装事务标记、不归档、不修改主档或备份。
- **确认屏障**：`Save` / `AcceptCurrent` / `RestoreBackup` / `Recover` 在清标、归档、发布与回滚前后核对主档、备份、事务标记的存在性、身份和字节；任何不一致进入冻结并保留外部字节与可追踪归档，不报告 `saved` / `recovered`，不自动覆盖后继续。对不遵守锁的外部程序不能保证任意竞态的完全原子性。
- **待确认恢复**：检测到未确认事务标记时保持冻结；用户须显式选择 `Accept current`（核对当前主档摘要后接受）或 `Restore backup`（恢复已验证备份并归档冲突主档），两者均保留事务证据；只读实例不能执行恢复。
- **更新版本存档**：主档 `schema` 高于当前支持版本（当前为 schema 1）时以只读方式打开并提示，不写入、不归档原存档；写入请求被明确拒绝（“阻止降级写回”）。注意：`v0.7.3` 之前的旧包在“主档为未来 schema 且存在合法备份”场景可能回退备份并把未来主档归档为 `.corrupt-*`；这是旧包限制，`0.7.3` 已阻止该路径。
- **迁移实证范围**：仅在 `/tmp` 下 `0700` 合成独立目录验证 `v1.5.0`/`0.7.0`/`0.7.1`/`0.7.2`/`0.7.3` 的业务快照等价、未知键逐字节保留、写回/重开/replay/备份轮转/pending 两显式选择/future schema 阻断；用 `SIGKILL` 模拟异常终止并重开，**不等于真实掉电**，真实掉电/文件系统损坏未实测。真实用户存档的导入与覆盖安装需另行授权，不在本轮范围。

## 许可证

**当前仓库根目录没有 `LICENSE` 文件**，本项目尚未随仓附带任何开源许可证；在仓库所有者明确决定并补充许可证文件之前，不授予任何开源许可（不要按 MIT、Apache-2.0 或其他协议使用/分发）。本 README 不虚构任何协议。
