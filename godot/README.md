# Godot 工程目录说明

桌面版工程（Godot 4.8；macOS 使用官方 standard 版，Windows 既有 mono 环境保留，仓库无 C# 源码）。
Go 内核经 GDExtension 桥接入：兼容层在 `internal/platform/godot`（纯 Go 数据契约与校验），
Desktop 会话控制器在 `internal/desktop`（屏幕状态机、光标子操作、拖拽/撤销重做、冻结历史回放、事务回滚），
存档与跨进程锁在 `internal/platform/desktopstore`（Go 原生 `flock`/`LockFileEx`、验证式原子提交、备份/损坏归档），
严格 JSON 在 `internal/strictjson`（大小写敏感 tag、大小/深度/UTF-8 上限），
桥实现在 `cmd/foldflygodot`，场景只展示与接收输入，不计算折叠、气动或成绩。
构建与验证命令见仓库根 `Makefile` 的 `godot-*` 目标。

## 文件

- `project.godot` — 工程配置（GL Compatibility，1280×720，stretch `canvas_items`/`expand`）
- `scenes/main.tscn` — 主场景；`scripts/main.gd` 程序化构建原生 UI 并绑定真实 Control 信号
- `scripts/theme_tokens.gd` — DESIGN.md 色板/字体 token（共享缓存的 UI/mono SystemFont、对比度达标的文本色）
- `scripts/paper_canvas.gd` — 折纸 2D 画布：Go 内核图层、拖拽目标/幽灵面片/进度、Go 折叠动画帧、真实指针拖拽
- `scripts/flight_view_3d.gd` — SubViewport 3D：真实折叠网格（ArrayMesh，按冻结几何/geometryDigest 重建）、权威轨迹回放、Go 预演路径
- `scripts/charge_pad.gd` — 发射台蓄力拖拽垫（位移写回 trim 滑杆，角度/力度由 Go `throw_control` 计算）
- `tests/bridge_contract.gd` — 无头桥合约探针（schema 4，`make godot-probe-macos`）
- `tests/playthrough.gd` — 无头端到端场景流程（真实鼠标事件/Button/HSlider 信号，`make godot-playthrough-macos`）
- `tests/storage_test.gd` — 跨进程锁/原子存档/损坏恢复/回滚/严格输入测试（`make godot-storage-test-macos`）
- `tests/lock_holder.gd` — 存储测试的持锁辅助场景
- `extensions/` — GDExtension 桥（`*.dll` / `*.dylib` 与生成的 `foldfly.gdextension` 为构建产物，不进仓库）

## macOS arm64

```bash
make godot-bridge-macos          # 正式 clean 桥（无测试钩子 + godot-go pinner 本地补丁，二进制门禁断言）
make godot-go-patched            # 在临时目录生成带补丁的 godot-go v0.3.75 副本与 build/go.work
make godot-bridge-test-macos     # 测试桥（-tags foldfly_testhooks，仅测试目标使用）
make godot-import-macos          # 安全导入入口（已有缓存备份/失败回滚；全新首次 134 如实报告）
make godot-fresh-import-repro-macos  # 隔离 temp 目录复现 F4：首次 134、二次 0
make godot-probe-macos           # 桥合约（393 断言 / 100 轮 / 性能 / Go 堆）
make godot-probe-main-macos      # 主场景启动探针（FOLDFLY_BRIDGE_PROBE=1）
make godot-storage-test-macos    # 真实多进程/跨库会话身份/安全测试工作区/持久 marker 测试（545 断言）
make godot-playthrough-macos     # 无头场景全流程（1152 断言，FOLDFLY_REDUCE_MOTION=1）
make godot-test-macos            # 以上探针 + 场景测试
make godot-export-macos          # build/desktop-macos/FoldFly.app（ad-hoc 签名）
make godot-dmg-macos             # build/desktop-macos/FoldFly-macOS-arm64-v0.8.0.dmg（含 Applications 链接）
```

macOS 桥初始化时通过 `RTLD_NOLOAD` 为当前动态库保留一个进程级引用，避免 Godot 退出卸载扩展时 Go 后台线程仍执行库内代码。场景与存档资源仍按原流程释放。

## 桥契约（schema 4）与缓存身份

- 成绩、摘要与轨迹只由 Go 内核计算；网格顶点/法线/索引与样本以 Little-Endian
  binary64/int32 的 `PackedByteArray` 跨边界（避免 godot-go `PackedFloat64Array`
  元素的 float32 截断），场景侧 `to_float64_array()` 精确解码。
- `get_launch()` 仍是 W1 探针的 float32 展示值；精确值用 `get_launch_exact()` / `fly()` JSON。
- 请求 JSON 走 `internal/strictjson`：必须是单个对象；未知字段、大小写别名、`null`、重复键、尾随内容、
  非法 UTF-8、超大小/深度一律拒绝（map 内用户键 `adjustments`/存档 entries 不受大小写别名限制）。
- 每次成功 `fold_mesh` / `fold_anim_frames` / 飞行都会签发新 token（内容 revision/请求摘要 + 单调 epoch）；
  `mesh_meta()`/`samples_meta()`/`flight_mesh_meta()` 返回 token 与其对应的几何摘要，所有二进制读取方法都要求传入 token，
  不匹配返回空 `PackedByteArray`。任何失败的可变调用都会失效全部缓存；成功的折纸/飞行会清理几何不一致的旧缓存。
- `fold_request` 携带 `sub_op` 与光标 `(step, subOp)` 对应；`fold_anim_frames` 返回 Go 生成的展开/翻面/开翼帧；
  `preview` 是纯 Go 预演（不签发 token、不写历史）；`throw_control` 把蓄力拖拽位移映射为角度/力度。
- `cancel()` 只丢弃缓存的样本并如实返回 `synchronous=true`（Go 调用是同步的，不声称可中断）。
- 桌面会话（`session_new` / `session_action`）由 `internal/desktop` 驱动，
  屏幕流程：home → daily / paper → fold → launch → flight → result / history。
  存储/会话身份（M7）：每次 `store_open`/`store_close`（成功或失败）递增 `store_generation`、清空旧会话与全部
  mesh/sample/折叠缓存；会话持久化回调绑定创建时的 Store 指针与 generation，旧会话/令牌/异步结果不能落到新库或
  复用至新库；无效/损坏且无有效备份的库以只读会话启动（禁止会话写入，保留原损坏字节）；无打开存储的会话明确只读。
  UI 在 `store_open` 非 ok、`persistence` 缺失/畸形/矛盾时 fail-closed 保持只读/冻结；只有 `status=recovered` 且
  `ok/recovered/confirmed` 且无错误/冻结标志才解除冻结；飞行回放严格校验样本令牌/摘要/行宽/有限值/时间方向与
  末时刻、网格令牌/字节数/对齐/索引边界/几何摘要，任何失败不更新已应用标志且清除旧显示。
  `SessionNew` 非法/超限输入真正清空内存存储与全部缓存；会话动作内部经持久化回调保存，
  结构化的 `persistence` 结果（status/ok/published/main_changed/confirmed/needs_recovery/frozen/
  entries_digest）跨 Store → Session → 桥 JSON → UI：发布前失败整笔回滚；发布后确认成功
  （`dir_sync` 失败带 `warning`）采用状态并提示；发布后回读未确认（`unconfirmed`）采用状态、
  冻结写入并保留主档/备份，禁止自动重试覆盖；`reload_store` 动作重新读取主档，必须同时核对
  期望摘要、恢复内容重算摘要与会话快照摘要一致才解除冻结（`recovered`）。发布前先原子写入持久
  待确认标记 `foldfly_save.pending.json`（含 entriesDigest/rawSHA256/前代哈希），确认成功后清除；
  进程崩溃/重启后 `Load` 仍保守冻结，UI 显示“写入冻结”徽章与三个明确入口：`核对摘要并解除冻结`
  （仅核对摘要，不重载任意磁盘内容）、`接受当前主档`（二次点击确认，校验主档可解析后接受并归档标记）、
  `恢复已验证备份`（二次点击确认，归档当前冲突主档与标记后把备份原子恢复到主档并重新加载会话）。
  恢复失败/矛盾状态一律保持冻结，不自动重试覆盖。
- 每日挑战（`open_daily` / `start_daily`，状态 `dailyOffer` / `dailyRun` / 历史 `daily*` 字段）：
  仅调用 Go `internal/game/daily` + `challenge` + `winds`；开始挑战冻结 UTC 日期、规则版本、事件、
  seed、风场、目标线与单位，跨 UTC 午夜仍计入开始日期；`set_throw`/`throw` 强制冻结风场不可修改。
  有效着陆才写入带每日标记的历史记录与 `foldfly-daily-best-YYYY-MM-DD` 最佳（同一次 `Store.Save`
  原子提交）；取消、未着陆、历史回放与重复 settle 不写纪录；损坏的每日最佳原值在成功替换前只读
  展示，替换时另存到 `.corrupt[.N]` 旁键；旧日期键不迁移。
- 测试安全（M7）：`godot/tests/safe_workspace.gd` 在当前用户私有 TMPDIR 下创建唯一带标记（token/pid/root）的合成目录，
  校验绝对路径/父目录/所有权/0700 权限/realpath/符号链接；删除前核验标记与 token，只删除自己创建的根目录，目录内
  符号链接只 unlink 自身、绝不跟随；拒绝 `/`、HOME、任意既有目录、路径穿越、符号链接根与错误 token。`storage_test.gd`
  与 `playthrough.gd` 均使用该工作区并忽略外部 `FOLDFLY_SAVE_DIR` 覆盖；Makefile 测试目标不再对 `/tmp` 固定路径做删除。
  `scripts/prepare-godot-go-patched.sh` 使用用户私有 `~/Library/Caches/foldfly/...` 内容寻址缓存（上游 SHA+补丁 SHA+go 版本）、
  上游文件 SHA-256 校验、mkdir 锁与过期锁安全接管、staging 后整体 rename，绝不改写 GOMODCACHE 或使用共享 `/tmp`。
- 测试专用钩子（`store_set_fault(stage)`、`session_set_clock(rfc3339)`）仅在 `-tags foldfly_testhooks`
  的测试桥构建中存在（`hooks_enabled.go`，仍要求 `FOLDFLY_ALLOW_FAULT_INJECTION=1`）；正式/默认构建
  （`hooks_disabled.go`）同名方法恒拒绝，二进制门禁断言 clean 桥不含 `injected-%s` 且含
  `FOLDFLY_CLEAN_BRIDGE` 标记，导出/DMG 目标强制依赖 clean 桥重建。

## 存档（`internal/platform/desktopstore`）

- 默认 `OS.get_user_data_dir()/foldfly_save.json`（`user://`），测试用 `FOLDFLY_SAVE_DIR` 隔离；
  文件结构 `{"schema":1,"savedAt":...,"entries":{key:value}}`，键值语义由 Go 会话控制器拥有。
- 跨进程锁：OS 原生 `flock`（Darwin/Linux）与 `LockFileEx`（Windows），锁文件 `foldfly_save.flock` 持久存在、永不
  unlink；持有句柄覆盖 Store 生命周期，进程退出或被 `SIGKILL` 时由 OS 自动释放；同进程不同句柄互斥；
  锁被占用时本实例只读并如实提示，不做 PID 猜测。旧的 `foldfly_save.lock/` 目录锁与 symlink/非普通文件路径一律保守拒绝，
  不删除、不改名、不跟随。
- 原子提交：同目录独占临时文件 → 写入 → `fsync` 文件 → 回读字节/解析/entries 深比较 → **发布前原子写持久待确认标记**
  `foldfly_save.pending.json` → 旧有效主档经临时文件轮换 `.bak` → 原子替换主档 → 目录 `fsync` → 最终回读
  （`safeRead` 无符号链接跟随 + `O_NOFOLLOW|O_NONBLOCK` + fstat/SameFile 身份核对 + 大小上限；必须与写入原始字节
  `bytes.Equal` 相等）→ 清除标记。发布前任何失败主档/备份保持原样并清理标记（含备份轮换/归档的回滚）；
  发布后目录同步失败返回 `OK=true,Published=true` 并带警告；发布后回读/字节/标记清理失败返回
  `OK=false,Published=true,MainChanged=true,Status=unconfirmed,Frozen=true`，标记保留，重启后仍冻结。
  marker 替换后 `marker_dir_sync` 失败时，只有“已确认清理 marker（删除+目录同步+不存在确认）且主/备份字节与预检一致”
  才返回普通 `failed`；清理/同步失败会尝试恢复 marker 证据、冻结当前 Store/Session 并禁止后续写，重启读取同一 marker 保持冻结；
  `dir_sync + verify_final` 复合失败仍为 unconfirmed 冻结（Warning 与 Error 同时保留）。
  主档损坏/为空时从备份恢复并告警，下次成功保存把损坏主档归档为 `foldfly_save.corrupt-*`（归档失败中止保存、保留主档）。
- 持久待确认标记：`Open` 读取标记（损坏/符号链接/超大 fail-closed 冻结）；`Recover` 要求 entries 摘要与原始
  `rawSHA256` 均匹配才清除标记解锁；`AcceptCurrent` 接受可解析的当前主档并把标记归档为
  `foldfly_save.pending-resolved-*`；`RestoreBackup` 先把当前主档原字节归档为 `foldfly_save.conflict-*`，再把
  已验证备份原子恢复到主档并归档标记为 `foldfly_save.pending-restored-*`。`Store` 内 `Save/Recover/Load/Close/
  SetHook/AcceptCurrent/RestoreBackup` 由互斥锁串行化；故障钩子在持锁状态下调用，禁止回调 Store 方法。
- 当前版本键：草稿 `foldfly-workshop-draft-v1`，飞行历史 `foldfly-flight-history-v1-f6-a7`（最多 20 条，仅当前世代）。
  历史记录 schema v2 冻结机型/纸张/调整量/trim/模型/样本与摘要，可离线重放核对；旧 v1 与损坏条目只读展示/隔离保留，
  不重写、不混入当前排名。

## 操作与已知限制

- 鼠标/触控板：折纸页在目标上按住拖拽完成折叠（未到位置松手不改状态）、按钮撤销/重做、800ms 动画可开关
  「动画：开/关」或 `FOLDFLY_REDUCE_MOTION=1`；折叠页步骤/精度可用；发射台调 trim 滑杆、蓄力垫按住后拉回投掷
  （拉距 <22px 不投掷）；3D 预览可拖动旋转；按钮/滑杆高度 ≥44px。
- 键盘：折纸页 ←/→ 步进、空格下一步；发射台空格投掷；飞行页空格暂停/继续；Esc 返回上级。
- 已接入每日挑战/PB：主菜单入口、挑战卡（日期/规则/事件/seed/风场/目标/今日最佳）、真实选纸→折纸→
  发射台（风场锁定）→试飞→结算成绩与最佳纪录、返回挑战卡/机库、刷新隔日挑战、损坏纪录提示。
- 未接入：生涯、机库、自定义（仅 Go 包实现，UI 未放假按钮）。
- 无头测试环境使用 dummy 渲染器：布局/信号/姿态/数据全部真实执行，但**真实 GPU 画面、帧率与截图未验证**（需前台窗口，按约束未测）。
- 正式安装到 `/Applications`、Developer ID 与公证未做（ad-hoc 签名）；Windows 锁运行时未在实机验证（仅 GOOS=windows 交叉编译）。
- cgo/Pinner 崩溃根因与本地补丁（阶段 5）：godot-go v0.3.75 用 `cgo.NewHandle(inst)`（小整数，如 0x33）
  作为 `GDExtensionClassInstancePtr`；`pkg/core/method_bind_callback.go` 对它调用 `runtime.Pinner.Pin(instPtr)`
  时把该小整数装箱进指针栈槽，Go 1.27.5 栈复制/收缩（`adjustpointers`）对 `0 < p < minLegalPointer` 抛
  `fatal error: invalid pointer found on stack`。本地补丁移除该无效 pin（`third_party/godot-go-patch/method_bind_callback.go.txt`，
  由 `scripts/prepare-godot-go-patched.sh` 在临时目录复制模块并写入 `build/go.work`，桥构建以 `GOWORK` 使用），
  二进制门禁断言 `FOLDFLY_GODOTGO_PINNER_PATCH` 存在；预补丁压力在 30 轮阶段第 14 轮复现 exit 134 并保留完整栈，
  补丁后压力结果见阶段 5 执行记录。
- 已知 F4：全新 `.godot` 的首次无头 `--import` 在编辑器退出时信号 11（exit 134），最小复现指向
  godot-go v0.3.75 `ClassDBRegisterClass` 与 Godot 4.8 headless 编辑器退出交互；导入产物有效，第二次导入退出 0，
  运行与导出应用稳定。详见 `docs/2026-12-24-FoldFly-macOS阶段2执行记录.md`。
- 阶段 6（待确认标记事务整改）详情见 `docs/2026-12-24-FoldFly-macOS阶段6执行记录.md`；
  阶段 7（存档身份隔离、安全测试工作区与原生游戏验收）见 `docs/2026-12-25-FoldFly-M7-存档身份隔离与原生游戏安全验收执行记录.md`。
- 阶段 3 详情与证据见 `docs/2026-12-24-FoldFly-macOS阶段3执行记录.md`；
  阶段 4（事务真相修复 + 每日挑战）见 `docs/2026-12-24-FoldFly-macOS阶段4执行记录.md`。
- 阶段 4 观察到 1 次无头 playthrough 中 Go 运行时 `fatal error: invalid pointer found on stack`
  （`runtime.(*Pinner).Pin`，exit 134，cgo 跨边界偶发）；该次输出随后被复跑日志覆盖未单独留存，
  相同二进制之后连续完整通过；原因未定位，列为已知风险。阶段 5 在最终构建上重跑有界压力并保留每轮独立日志，
  详见 `docs/2026-12-24-FoldFly-macOS阶段5执行记录.md`。
