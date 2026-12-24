# 一纸冲天 FoldFly · macOS 终极版 · 阶段 3 执行记录（P0 存储/事务/严格输入 + P1 真实交互）

> 日期：2026-12-24（上海；阶段 3 任务书 `docs/2026-12-24-FoldFly-macOS阶段3任务书.md`，基线 main `9ae0df42ced508fa058ce80cf8314f8c493e6dc0`）
> 执行：Claude Code CLI，Mac 本机 main 原地，后台/无头，无前台窗口、无读屏、无额外 Agent、无 GitHub Actions。
> 状态：**P0 全部完成并有针对性实测；P1（真实拖拽/撤销重做/800ms Go 动画/Reduce Motion/trim/Go 预演/蓄力拖拽/布局与对比度）完成并实测；P2 仅完成版本化 arm64 DMG，共享每日/PB 入口未做（未放假按钮）；正式安装与公证未做。非终极版。**

## 1. 本轮改动范围（全部在 main 工作树，无新分支/工作树）

- **新增 `internal/platform/desktopstore`**（Go）：OS 原生跨进程锁 + 验证式原子提交。
  - `flock`（Darwin/Linux）与 `LockFileEx`（Windows，`go build GOOS=windows` 编译通过，本机未实测）；持久锁文件 `foldfly_save.flock` 永不 unlink；持有句柄覆盖 Store 生命周期；进程退出/`SIGKILL` 由 OS 自动释放；同进程不同句柄互斥；锁失败非阻塞转只读。
  - 旧 `foldfly_save.lock` 目录/未知文件、symlink/non-regular 锁路径、symlink 主存档一律保守拒绝（只读/拒绝写入），不删除、不改名、不读取未知目标；旧目录锁内文件保持原样。
  - 提交：同目录独占临时文件 → 写入 → `fsync` 文件 → 回读字节/解析/entries 深比较 → 旧有效主档经临时文件 `fsync` + 原子替换轮换 `.bak`（损坏主档先 rename 归档 `foldfly_save.corrupt-*`，归档失败即中止）→ 原子替换主档（Unix `rename`；Windows `MoveFileExW REPLACE_EXISTING|WRITE_THROUGH`，无删除主档 fallback）→ 目录 `fsync` → 回读最终校验。发布前失败主/备份逐字节保持原样（备份轮换/归档在发布失败时回滚）；发布后目录同步失败 `OK=true,Published=true,Warning=...`；发布后回读失败 `OK=false,Published=true,MainChanged=true` 如实报告，绝不说“原存档未覆盖”而实际丢失。
  - `Load` 只读：主档损坏/空/未知 schema/重复键/非字符串值/symlink → 尝试一代备份；原件保留直至下一次成功提交归档；坏条目原始 JSON 由上层 `quarantinedRecords` 携带。
- **`internal/desktop/session.go`**
  - `Act` 改为事务：开始深拷贝完整会话（状态、内存存储、token、history、draft history、flight、通知）；任何内部错误或 `SetPersist` 持久化回调失败（真实写盘在桥内调用 `desktopstore.Save`）都恢复完整快照；失败动作无副作用，重试一次恰好保存一次。真实磁盘只读目录故障经 Godot 桥验证回滚。
  - 历史 schema **v2**：记录冻结 `PlaneID/PaperID/GSM/Grade/Adjustments/Trim/Model/FrozenInputsVersion/RequestDigest/GeometryDigest/SamplesDigest/Samples`。加载校验 ID 唯一、时间非增、成绩合理范围、样本首末与 summary/峰值/漂移一致、样本摘要、调整量与 trim 合同、digest 格式；坏条目/旧 v1 记录放入 `quarantinedRecords`/`legacyRecords` 原样保留并跨保存携带，不静默丢弃、不重写冻结数据。`replay_history` 重新折叠、核对 `GeometryDigest` + `RequestDigest` + 重算 summary/样本摘要，全部一致才回放；旧 v1 只读展示、禁用重播并明示原因。`clear_history` 仅清当前有效记录，旧版/隔离证据保留。
  - 光标模型：折叠游标 `(step, subOp)` 与 `draft` history 一致；`fold_next/prev/step/reset/undo/redo/fold_drag`；`fold_drag` 调 Go `ResolveInteractiveTarget/IsGrabHit/EvaluateDrag/FoldAccuracy/OffsetFromMiss`，命中但未达 68%/吸附 → 拒绝并给提示；命中且吸附 → 提交子操作，偏差经预检后写入 `Adjustments`（`draft.Edit.Offset`），翻面/展开不计精度。
  - `set_trim`（`paper.ValidateTrim`）；`throw` 使用 trim 与冻结调整；`replayFrozenRecord` 对历史记录使用相同 pipeline。
  - `StateView` 增加 `SubOp/Target/CanUndo/CanRedo/Trim`；`Outcome` 增加拖拽结果字段。
- **`internal/strictjson`**：UTF-8 合法性、大小上限（默认 1 MiB、存储 8 MiB/16 MiB）与深度（32 层）；单对象、拒 null/尾随/重复键；按声明 JSON tag **大小写敏感**匹配 struct 字段（大小写别名如 `Angle`/`PlaneID`/`DihedralLeft` 明确报错），递归校验嵌套 struct、数组内对象；map 用户键（`adjustments`/存储 entries）大小写不同不误判；数字/整型/布尔/字符串类型严格匹配。`internal/platform/desktopstore.parseSave` 复用该合同拒绝重复 key/未知字段/别名/null。
- **`internal/platform/godot/contract.go` + `cmd/foldflygodot/main.go`（schema 4）**：`FoldRequest.SubOp` + `StateAtCursor`；`FoldAnimFrames`（真实 Go `FoldFrameAnim/UnfoldFrameAnim/WingOpeningFrameAnim`）；`Preview`（纯 Go 预演，不产生 token/history/save）；`FoldAnimFrames/Preview/ThrowControl` 桥方法；`StoreOpen/StoreClose/StoreStatus/StoreSave`（OS 锁 + 原子存储）；会话动作内持久化；失败后 `replay_last/settle/replay_history` 从会话权威状态重新发出真实样本；`FlightMesh(revision)` 按冻结几何重建并核对 geometryDigest，不匹配清网格拒显；清除 `save_store.gd`（旧 GDScript 目录锁/PID 猜测实现），`SessionNew` 非法/过大输入真正清缓存与 session。
- **Godot 前端**：`paper_canvas.gd` 真实拖拽目标/移动面片/目标环/进度/Go 动画帧绘制 + 鼠标/触控（emulate mouse）事件；`main.gd` 真实拖拽→`fold_drag`、撤销/重做、800ms Go 帧动画、Reduce Motion（`FOLDFLY_REDUCE_MOTION=1` 与「动画：开/关」按钮）、自动演示切屏取消/旧 Timer 不动作、trim 4 滑块、Go 预演轨迹+文案、`charge_pad.gd` 蓄力拖拽经 Go `throwcontrol.MapDragToThrow`、历史旧版/隔离只读行、只读徽章与持久提示、错误时清除局部轨迹/网格并可从会话重播恢复；标题截断、色彩对比度修正（`mark_red_text`/深金文本）、专注可达。
- **`scripts/export-golden.ts` / `verify-golden.cjs` / `tests/empirical-equivalence.test.ts` / `internal/flight/fixed_samples_test.go`**：沿用阶段 2 门禁（记录平台精确断言保留；非记录平台逐字段 ≤1e-8）。
- **Makefile**：`godot-dmg-macos` 输出版本化 `build/desktop-macos/FoldFly-macOS-arm64-v1.1.0.dmg`（保留旧验收件 `FoldFly-macOS-arm64.dmg`）；`TOOLS_GCFLAGS=-gcflags=foldfly/...=-d=fmahash=n` 仅用于 numprobe/golden-probe/calibrate/flight3d 工具（`KERNEL_GCFLAGS` 仍仅 `internal/...`，与 DMG 内 dylib 构建一致）；playthrough 目标带 `FOLDFLY_REDUCE_MOTION=1`（动画测试内用按钮开启真实动画）。
- **应用版本**：`godot/export_presets.cfg` macOS preset 版本 1.1 / 1.1.0（bundle id 保持 `com.foldfly.game`）。

## 2. P0 实测证据（`out/mac-development/2026-12-24-stage3/`）

- Go 单测 `make test-go` exit 0（30 包 ok；含 desktopstore 故障注入/真实子进程锁/回滚、desktop 事务/冻结历史/篡改隔离/拖拽撤销重做、strictjson、godot 合约）。
- Go `desktopstore`：`TestCrossProcessLockHoldContendKill`（子进程 A 持锁且锁文件 0 字节无元信息 → 本进程 B 与子进程 C 均只读、写被拒、主档/sha 未变、锁 inode 未变 → `SIGKILL` A 后新 Store 立即获锁并保存）；`TestCrossProcessRaceTwoWriters` 5 轮双进程 barrier 竞争恰好一写一拒、无临时残留；`TestCrashBeforePublishLeavesValidMainAndReleasesLock`（子进程在 publish 前 `os.Exit(99)`：主档仍 v2、临时残留不影响新进程、OS 自动释放锁、后续保存成功）；`TestSaveTruthfulFaultStages` 覆盖 write/file_sync/verify_tmp/read_main/backup_*/publish_rename/archive_rename/dir_sync/verify_final/ENOSPC；`TestSymlinkAndLegacyLockSafety`；`TestPermissionDeniedKeepsMain`。
- Godot 桥/存储/场景 `make godot-test-macos` exit 0（`final-godot-test-macos.log`）：桥合约 **345 断言 0 失败**；存储 **155 断言 0 失败**（真实独立 Godot 进程持锁/杀进程释放/冲突只读/损坏与空档恢复/symlink 与旧锁保守拒绝/只读目录真实保存失败回滚/`SessionNew` 非法与 8MB+ 输入真失效/飞行中失败后 `replay_last` 重新发出真实样本 76 帧 8512B 并重建网格/损坏存档 JSON/别名 action 拒绝）；场景端到端 **778 断言 0 失败**（`playthrough.log`）：
  - 既有 7 屏全流程、3 经典机型、7 机型真实网格、历史身份/旧版只读/损坏隔离、100 轮（`elapsed_ms=9688`，历史 20 条、646–651 KB）、RSS ~465 MB。
  - 真实鼠标事件注入拖拽（`Viewport.push_input(event, true)`）：非目标区/短拉/方向不对 → 不改状态不存草稿（提示“未到折叠位置”）；精确拖拽=精度 100%；展开拖拽；多操作步偏差落入吸附 → `adjustments["2:0"]` 入草稿与历史记录 → 历史回放重建完全一致的带偏移网格与 geometryDigest；撤销丢弃偏移、重做恢复相同 Go 状态 digest；双击撤销/重做边界正确；拖拽/动画期间按钮禁用。
  - 800ms Go 帧动画实测约 0.8s（650–1300ms 断言通过）、中途进度 0.2–0.8、结束落在新内核图层；Reduce Motion 开关即时生效；自动演示启动动画后切回首页 → `auto_running=false/fold_animating=false`，1.6s 后游标未变，恢复草稿回到离开时精确游标。
  - trim：4 滑块边界（±20/±90/±10）；状态/预览 requestDigest 与距离随 trim 变化；非法 trim 25° 被拒绝且保持原值；预览不写历史/草稿；实际飞行距离与同参数 Go 预演一致（<1e-6）且与零 trim 不同；历史冻结 trim，回放恢复 trim 且末帧姿态距离一致。
  - 蓄力拖拽：短拉（<22px）不投掷、状态不变并给真实提示；有效拉回经 Go `throwcontrol` 角度/力度 与桥直接计算完全一致并进入飞行，结算恰好一条历史；预览 76 个真实 Go 样本点。
  - 可访问性/布局：ink/pencil/mark-red 文本/深金文本对比度达标（`mark_red_text` 以同色相加深满足 ≥4.5）；按钮可聚焦、`grab_focus` 生效；960×620 窄逻辑尺寸下长机型名标题不溢出；按钮尺寸 ≥44。
- 主场景启动与导出 app 均 0 错误；真实 GPU 像素帧率/截图仍未测（无头 dummy 渲染，未开前台）。

## 3. 跨平台冻结夹具与 `make gate-golden` 巡查项

- `make gate-golden` exit 0：verify-golden 32 文件/56700 点；verify-v7 `--reload` 精确通过；冻结目录在提交前 `git status tests/golden` 干净。
- **巡查发现复现与根因**（`make gate-golden` 后 `g2-numeric/{browser.json,native.jsonl,report.json}`、`g3-geometry/probe.json` 被重写）：
  - `tanh` 近零巨大 ULP（4.37e18）根因已定位：**不是 tanh 数学误差**，而是 `cmd/tools/numprobe` 生成输入 `x = -3 + i*0.025` 时，arm64 编译器将 `-3 + float64(i)*0.025` 收缩为 FMA，`i=120` 得 `1.665e-16`（JS/严格 IEEE 为 `0`），`tanh(0)=0` 与 `tanh(1.66e-16)≈1.66e-16` 相减使 ULP 爆炸。Makefile 新增 `TOOLS_GCFLAGS=-gcflags=foldfly/...=-d=fmahash=n` 仅用于工具后，`tanh` jsVsNative maxUlp 回到 **2**、maxAbsDiff 2.22e-16；`g3-geometry/probe.json` 与冻结完全一致（不再改写）。
  - 剩余 native 差异：`pow` jsVsNative maxUlp 2→1、hypot maxUlp 0→2（maxAbsDiff 8.88e-16），native↔wasm 为 0（pow/tanh）；原因为 arm64 `math.Hypot` 汇编实现末位与 JS/x86 不同，绝对误差远低于门禁 1e-8 / 1e-12 且 `make numprobe` exit 0。未修改冻结 `native.jsonl`/`report.json`。
  - `browser.json` 由 e2e-g2（Chrome headless）重写；为真实产物。
  - 已把本次真实输出保存到 `out/.../final-numprobe-*.arm64.json*`、`final-numprobe-*-withflag.arm64.*`、`final-golden-probe.arm64.json`、`final-e2e-g2-browser.arm64.json`，并以 `git checkout --` 仅恢复上述已确认生成的跟踪文件到基线；**未提交、未更新任何冻结 golden**。
- 其他门禁（batch）：`test-go` 0；`npm test` 62 文件/561 通过；`calibrate-go` 6/6；`flight3d-validation` 14/14；`build-wasm`/`build-app` 0；`e2e-g2` 3 passed；`e2e-g11` 67 passed。

## 4. P2 / 版本化产物

- `godot/export_presets.cfg` macOS 1.1.0；`make godot-dmg-macos` exit 0（最终源码一致重建于 2026-12-24 08:56，`out/.../final-godot-dmg-macos.log`；重建后 `find godot internal cmd -newer <dmg>` 无更新源文件）：
  - `build/desktop-macos/FoldFly.app`（171 MiB，arm64 thin，ad-hoc，`com.foldfly.game`，CFBundleShortVersionString 1.1 / CFBundleVersion 1.1.0，entitlement disable-library-validation；主二进制 SHA-256 `c3ab7c9a4600f2bff65319ba5dabc39080d6adec47ad46fd53eeb641fecfc03c`，`FoldFly.pck` SHA-256 `7187c612d2fa19bdd0a9d5d1da779bb804711ca04d7653fec44a90537187148a`）
  - `build/desktop-macos/FoldFly-macOS-arm64-v1.1.0.dmg`：**52,203,905 B**，SHA-256 **`0b702dd87e95a8859744b95f38717096be9135f3c41363881a1c503223d9d46e`**（`final-dmg-app-sha256.txt`）；`hdiutil verify` checksum VALID；`codesign --verify --deep --strict` 通过；含 `Applications -> /Applications` 链接；旧 `FoldFly-macOS-arm64.dmg`（阶段 2 验收件，52,036,123 B，mtime 02:54）保留未覆盖。
  - 07:xx 初始版本化 DMG SHA-256 `30caf37edb0b76dafe19d8a30504c97213df07918e0443f19fb9db2d130480ae`（52,172,707 B）被上述最终重建覆盖，以最终值为准。
  - 最终 DMG 只读挂载（`-nobrowse`）→ 复制 app 到 `/tmp/foldfly-dmg-verify/` → 探针 `FOLDFLY_BRIDGE_PROBE=1 --headless --quit-after 3` 连续 3 次 exit 0/0 error（schema 4、foldfly-bridge/v7、真实 dart mesh rev 16 faces/58 verts/26 tris、飞行 14.0056110158086 m / 76 样本 / digest `aeeef62cbec4abbd` / 8512 B / stale_read=0）；无探针 `--headless --quit-after 30` 连续 3 次 exit 0/0 error（`final-dmg-probe-{1,2,3}.log`、`final-dmg-run-{1,2,3}.log`）。`hdiutil verify` 对挂载来源 DMG 再次 VALID。
- **未做（如实列出，不放假按钮）**：共享每日挑战/PB 入口（`internal/game/daily` 等仍仅 Go 包可用，未接原生 UI）；生涯/机库/自定义/分享入口；正式安装到 `/Applications` 或 `~/Applications`；Developer ID/公证（ad-hoc，`spctl` 会拒绝）；真实 GPU 画面/FPS/截图；Windows 实机；F4 上游报告未外发。

## 5. 已知限制 / 下一阶段建议
1. 接 daily/PB 一条完整真实路径（版本键 + 旧资料保护），再做生涯/机库/分享；2) 用户允许前台时做真实截图/帧率/触控板验收并处理视觉细缝；3) 正式安装与（若提供证书）公证；4) F4 最小复现提交上游；5) 若要求严格跨平台 `math.Hypot`/`Pow` 末位一致，评估内核自备确定性数学函数（会改变现有数值，需主管决定）。

## 6. 提交与推送
- 源码/测试/Makefile/任务书/本记录提交：**`d9502a5b62ddae3f551899474d657306fcc7c144`**（父 `9ae0df42ced508fa058ce80cf8314f8c493e6dc0`），普通推送 `9ae0df4..d9502a5 main -> main` 到 `origin`（`https://github.com/hayashishungenn/foldfly.git`，实际公开仓库）；`git ls-remote origin refs/heads/main` 核对为 `d9502a5b62ddae3f551899474d657306fcc7c144`，未使用 force。
- 工作树中 `AGENTS.md` 为暂停期间用户新增的 UI 规则改动（非本轮），保留未暂存、未提交。
- 本次提交不含 `tests/golden` 任何改动、无 `out/`/`build/`/DMG/根目录 `foldflygodot` 二进制/日志/真实存档/私密数据，仓库无 `.github/workflows`。
- 验收后仅补充本节 SHA 的记录提交随后普通推送，最终远端 main 以 `git ls-remote` 为准。
