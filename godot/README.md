# Godot 工程目录说明

桌面版工程（Godot 4.8；macOS 使用官方 standard 版，Windows 既有 mono 环境保留，仓库无 C# 源码）。
Go 内核经 GDExtension 桥接入：兼容层在 `internal/platform/godot`（纯 Go 数据契约与校验），
Desktop 会话控制器在 `internal/desktop`（屏幕状态机、飞行快照、历史/草稿规则），
桥实现在 `cmd/foldflygodot`，场景只展示与接收输入，不计算折叠、气动或成绩。
构建与验证命令见仓库根 `Makefile` 的 `godot-*` 目标。

## 文件

- `project.godot` — 工程配置（GL Compatibility，1280×720，stretch `canvas_items`/`expand`）
- `scenes/main.tscn` — 主场景；`scripts/main.gd` 程序化构建原生 UI 并绑定真实 Control 信号
- `scripts/theme_tokens.gd` — DESIGN.md 色板/字体 token（共享缓存的 UI/mono SystemFont）
- `scripts/paper_canvas.gd` — 折纸 2D 预览：绘制 Go `fold_state` 的真实图层与下一步折痕提示
- `scripts/flight_view_3d.gd` — SubViewport 3D：真实折叠网格（ArrayMesh）、权威轨迹回放、相机跟随
- `scripts/save_store.gd` — `user://` 原子存档 / 备份轮换 / 损坏归档 / 跨进程锁
- `tests/bridge_contract.gd` — 无头桥合约探针（schema 3，`make godot-probe-macos`）
- `tests/playthrough.gd` — 无头端到端场景流程（真实 Button/HSlider 信号，`make godot-playthrough-macos`）
- `tests/storage_test.gd` — 原子写入/备份/损坏/锁测试（`make godot-storage-test-macos`）
- `extensions/` — GDExtension 桥（`*.dll` / `*.dylib` 与生成的 `foldfly.gdextension` 为构建产物，不进仓库）

## macOS arm64（2026-12-24 阶段 1–2）

```bash
make godot-bridge-macos          # 生成 libfoldfly-darwin-arm64.dylib + foldfly.gdextension
make godot-import-macos          # 安全导入入口（已有缓存备份/失败回滚；全新首次 134 如实报告）
make godot-fresh-import-repro-macos  # 隔离 temp 目录复现 F4：首次 134、二次 0
make godot-probe-macos           # 桥合约（345 断言 / 100 轮 / 性能 / Go 堆）
make godot-probe-main-macos      # 主场景启动探针（FOLDFLY_BRIDGE_PROBE=1）
make godot-storage-test-macos    # 存档适配测试（45 断言）
make godot-playthrough-macos     # 无头场景全流程（526 断言，含 100 轮投掷）
make godot-test-macos            # 以上探针 + 场景测试
make godot-export-macos          # build/desktop-macos/FoldFly.app（ad-hoc 签名）
make godot-dmg-macos             # FoldFly-macOS-arm64.dmg（含 Applications 链接）
```

## 桥契约（schema 3）与缓存身份

- 成绩、摘要与轨迹只由 Go 内核计算；网格顶点/法线/索引与样本以 Little-Endian
  binary64/int32 的 `PackedByteArray` 跨边界（避免 godot-go `PackedFloat64Array`
  元素的 float32 截断），场景侧 `to_float64_array()` 精确解码。
- `get_launch()` 仍是 W1 探针的 float32 展示值；精确值用 `get_launch_exact()` / `fly()` JSON。
- 请求 JSON 走 `internal/strictjson`：必须是单个对象；未知字段、`null`、重复键、尾随内容一律拒绝。
- 每次成功 `fold_mesh` / 飞行都会签发新 token（内容 revision/请求摘要 + 单调 epoch）；
  `mesh_meta()`/`samples_meta()` 返回 token 与其对应的几何摘要，所有二进制读取方法都要求传入 token，
  不匹配返回空 `PackedByteArray`。任何失败的可变调用都会失效全部缓存；成功的折纸/飞行会清理几何不一致的旧缓存。
- `cancel()` 只丢弃缓存的样本并如实返回 `synchronous=true`（Go 调用是同步的，不声称可中断）。
- 桌面会话（`session_new` / `session_action` / `session_storage`）由 `internal/desktop` 驱动，
  屏幕流程：home → paper → fold → launch → flight → result / history。

## 存档（`scripts/save_store.gd`）

- 默认 `OS.get_user_data_dir()/foldfly_save.json`（`user://`），测试用 `FOLDFLY_SAVE_DIR` 隔离；
  文件结构 `{"schema":1,"savedAt":...,"entries":{key:value}}`，键值语义由 Go 会话控制器拥有。
- 原子写入：临时文件 → 回读校验 → 旧有效主档轮换为 `.bak` → rename 覆盖；主档损坏/为空时不静默覆盖，
  先备份恢复并告警，下一次保存把损坏主档归档为 `foldfly_save.corrupt-*.json`。
- 多进程：`foldfly_save.lock/` 原子目录锁（owner.json 记录 PID）；其他存活进程持锁时本实例只读，
  死进程/缺失 owner 的陈旧锁自动恢复。
- 当前版本键：草稿 `foldfly-workshop-draft-v1`（`draft.Save` 写入当前 v6/f7 世代与签名；旧世代键只读保留），
  飞行历史 `foldfly-flight-history-v1-f6-a7`（`game.WriteCurrent`，最多 20 条，仅当前世代；旧键归档不混入）。
  浏览器 localStorage 与原生 `user://` 相互独立，未做自动迁移。

## 操作与已知限制

- 鼠标/触控板：点击按钮、拖动滑杆、滚动列表；发射台 3D 预览可拖动旋转；按钮/滑杆高度 ≥44px。
- 键盘：折纸页 ←/→ 步进、空格下一步；发射台空格投掷；飞行页空格暂停/继续；Esc 返回上级。
- 无头测试环境使用 dummy 渲染器：布局/信号/姿态/数据全部真实执行，但**真实 GPU 画面、帧率与截图未验证**（需前台窗口，按约束未测）。
- 已知 F4：全新 `.godot` 的首次无头 `--import` 在编辑器退出时信号 11（exit 134），最小复现指向
  godot-go v0.3.75 `ClassDBRegisterClass` 与 Godot 4.8 headless 编辑器退出交互；导入产物有效，第二次导入退出 0，
  运行与导出应用稳定。详见 `docs/2026-12-24-FoldFly-macOS阶段2执行记录.md`。
