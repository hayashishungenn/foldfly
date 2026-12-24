# FoldFly 阶段 5（14:01 峰时暂停快照）独立只读代码审查报告

- **基线**：`a9a24b2`（业务提交 `b54bfa8`）
- **快照**：`334216826720`
- **阶段状态**：**未结项、未提交、未推送**。本报告仅基于本次提供的 diff、未跟踪文件全文与两份 Markdown 文档；**未提供任何原始运行日志、构建产物哈希、`out/mac-development/2026-12-24-stage5/*`、完整源文件上下文**，因此所有涉及测试通过、压力未复现、二进制符号检查的陈述均视为**待独立复核的文档自述（证据不足，不作已验收认定）**。

---

## 一、总体结论与阶段断点判断

相比阶段 4，本快照在**内存态事务规范化、摘要校验解除冻结、字节级回读确认、进程内互斥、每日成绩一致性校验、测试钩子构建标签隔离**上做出了实质整改；但仍存在 **3 个核心 P0 断点**未闭合，当前**不具备提交/推送/发版或结项条件**：

1. **持久化待确认 marker 未实现**：`Store.pending` 仅驻留内存，重启后写冻结丢失。
2. **cgo/GDExtension 致命崩溃（exit 134 / `runtime.(*Pinner).Pin`）根因未定位**，且已有 10 轮压力是在 `hooks_*` 拆分**之前**的桥构建上运行。
3. **测试桥与正式桥共用同一个输出 dylib 路径**，当前工作区残留的是测试 tag 产物，存在测试钩子泄漏进正式导出/DMG 的风险。

---

## 二、P0 发现（阻断结项与发版）

### P0-1：`Store.pending` 未持久化，进程退出/重启后冻结丢失，无法阻止后续覆盖
- **位置**：`internal/platform/desktopstore/store.go`（`pendingPublish`、`Close()`、`Load()`、`Save()`）、`godot/tests/storage_test.gd`（`_test_post_publish_corruption_bridge`）。
- **事实与风险**：
  - `pendingPublish`（含 `entries`、`entriesDigest`、`rawSHA256`）仅在内存中；`Close()` 直接置 `s.pending = nil`。
  - 未见“发布前原子写持久 marker / 成功后清 marker / 启动读取 marker 并保守冻结”的任何实现。
  - 重启后 `Load` 回退到备份并保留损坏主档，但没有恢复冻结状态，也无用户明确确认的“接受经校验当前主档 / 恢复已验证备份”恢复原语。
- **复现路径**：
  1. 正常保存 2 次形成有效 `main` 与 `bak`。
  2. 触发 `post_publish_corrupt` 损坏主档，当前进程内进入 `unconfirmed` + `frozen`。
  3. 执行 `store_close()` 后重新 `store_open(dir)`（或进程崩溃后重启）。
  4. `o2` 返回 `ok=true, corrupt_main=true, recovered=true`；此时 `s.pending == nil`，后续调用 `Save` 不会被冻结拦截，可直接轮换/覆盖。
- **备注**：`storage_test.gd` 虽如实测到了重启回退备份，但**未断言重启后写入是否被冻结**（文档已标为未完成项）。

### P0-2：cgo/GDExtension 致命崩溃（exit 134）未定位，压力证据与当前源码不一致
- **位置**：阶段 5 任务书与执行记录第 2、3 节；`cmd/foldflygodot/`（完整源码未提供）。
- **事实与风险**：
  - 阶段 4 曾发生 `runtime.(*Pinner).Pin` / `invalid pointer found on stack` / exit 134 崩溃；本轮仅查阅了 `godot-go@v0.3.75` 的历史 pin 泄漏记录，未形成根因证据或修复。
  - 执行记录称 10/10 轮 playthrough + 10/10 轮导出 app 无头启动 `done fail=0`，但**明确标注该压力跑在 `hooks_*` 拆分之前的桥构建上**，且未跑任务书要求的 30 轮扩展压力。
  - 本次审查未见 `stress/summary.log`、`play-*.log`、`app-*.log`，**证据不足**。
- **复现/验证路径**：须在最终源码（含 `hooks_*` 拆分与后续 marker 改动）上重新执行 10 轮→30 轮独立进程压力，保留独立日志与首次非零退出完整栈。

### P0-3：用户交互缺口——恢复入口 UI 仍缺失，且“重新加载并核对”不能处理重启/真实损坏后的二选一决策
- **位置**：`godot/tests/playthrough.gd`（`_test_post_publish_corruption_ui`）、执行记录第 4.2 节。
- **事实与风险**：
  - 当前 UI 仅有 `ReloadStoreButton`（语义已收紧为严格核对 `EntriesDigest` 并解除冻结，而非把磁盘任意内容重载进会话）。
  - 面对主档已真实损坏或外部写入合法但不同内容时，玩家既无法“恢复已验证备份”，也无法“明确确认接受经校验当前主档”，只能持续卡在冻结态，或在重启后静默回退备份并失去冻结保护。
- **复现路径**：触发 `_test_post_publish_corruption_ui` 损坏主档后点击 `ReloadStoreButton` → 核对失败且保持冻结；UI 无其他恢复/确认/归档操作入口。

---

## 三、P1 发现（数据安全、并发、错误语义与发布风险）

### P1-1：`read_unix.go` 注释声称“不阻塞 FIFO”，实际缺少 `syscall.O_NONBLOCK`
- **位置**：`internal/platform/desktopstore/read_unix.go`（`openNoFollow`）。
- **事实**：
  ```go
  // openNoFollow opens path read-only without following a final symlink and
  // without blocking on FIFOs...
  return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
  ```
  未传入 `syscall.O_NONBLOCK`。
- **复现路径**：
  1. `safeRead` 完成 `os.Lstat(path)` 确认为普通文件。
  2. 在 `Lstat` 与 `openNoFollow(path)` 的时间窗内，外部进程将 `path` 替换为命名管道（FIFO）。
  3. `os.OpenFile` 在无写端时会阻塞，`f.Stat()` 的普通文件与 `os.SameFile` 检查永远没有机会执行。
- **建议**：在 Unix `openNoFollow` 中补充 `syscall.O_NONBLOCK`（并在确认普通文件后保持只读读取语义）。

### P1-2：正式桥与测试桥共用同一输出路径，存在测试钩子泄漏进正式包的风险
- **位置**：`Makefile`（`godot-bridge-test-macos`）、执行记录第 5 节。
- **事实**：
  - `godot-bridge-test-macos` 将带 `-tags foldfly_testhooks` 的库直接输出到 `godot/extensions/libfoldfly-darwin-arm64.dylib`，覆盖正式构建产物。
  - 执行记录明确承认：当前工作区 `godot/extensions/libfoldfly-darwin-arm64.dylib` 就是测试 tag 构建产物。
  - 未提供 `godot-export-macos` / `godot-dmg-macos` 的完整 Makefile 依赖，**证据不足**以确认打包前是否强制重编 `godot-bridge-macos`。
- **复现路径**：执行 `make godot-storage-test-macos` → 不执行 `make godot-bridge-macos` → 若后续导出直接打包 `godot/extensions/libfoldfly-darwin-arm64.dylib`，则正式 DMG 会包含测试故障/时钟钩子（只需 `FOLDFLY_ALLOW_FAULT_INJECTION=1` 即可激活）。
- **建议**：测试桥与正式桥隔离输出目录/文件名，或在导出/DMG 目标中强制依赖 clean 构建并做二进制门禁断言（不得包含 `injected-%s`）。

### P1-3：`normalizePersistOutcome` 对部分矛盾状态并非“保守冻结”
- **位置**：`internal/desktop/session.go`（`normalizePersistOutcome`）。
- **事实**：
  1. `case "failed", "read_only":` 当 `!Published && !MainChanged` 时，会**强制把 `res.Frozen = false`、并在 `failed` 下把 `res.NeedsRecovery = false`**。如果回调返回矛盾状态 `{Status: "failed", Frozen: true, NeedsRecovery: true}`，规范化结果反而解除了冻结标记。
  2. `case "recovered", "no_recovery":` 仅校验了 `recovered`，对 `no_recovery` 完全未检查（如 `no_recovery` 附带 `OK=false`、`Recovered=true`、`Frozen=true`、`NeedsRecovery=true` 或 `Error!=""` 会原样透传）。
  3. 缺少 `default:` 分支，未知 `Status` 字符串会原样透传。
- **复现路径**：向 `normalizePersistOutcome` 传入 `PersistOutcome{Status: "failed", Frozen: true, NeedsRecovery: true}` → 输出 `Frozen=false, NeedsRecovery=false`；传入 `PersistOutcome{Status: "no_recovery", Frozen: true, Error: "x"}` → 原样返回。
- **补充**：`Session.reloadStore()` 当前仅接受 `res.Status == "recovered"`，因此 `no_recovery` 矛盾暂时不会误解锁 `reloadStore`；但若其他调用方直接依赖 `normalizePersistOutcome`，风险存在。

### P1-4：`reloadStore()` 对干净态（未冻结）调用的保护未在 diff 中可见
- **位置**：`internal/desktop/session.go`（`reloadStore()` 1887 行附近；前文未提供）。
- **事实**：
  - `reloadStore()` 开头读取 `expected := s.persistInfo.EntriesDigest`；若 `expected == ""`，会直接走进 `mismatchReason = "冻结时未记录期望摘要，无法安全解除写入冻结"` 并**写入 `s.persistInfo` 置 `Frozen=true, NeedsRecovery=true`**。
  - 由于 `session.go` lines 1887 之前的调用入口未在 diff 中出现，**证据不足**以确认 `reload_store` 在未冻结状态下是否已被拦截。若未拦截，干净态误调 `reload_store` 会把会话意外冻结。

### P1-5：并发与锁约束风险
- **位置**：`internal/platform/desktopstore/store.go`（`Save`/`Recover`/`Load`/`Close`/`SetHook`）。
- **事实**：
  - `Store.mu` 已为 `Save`/`Recover`/`Load`/`Close`/`SetHook` 加锁，方向正确；但 `s.hook(stage)` 在持锁状态下调用，因 Go `sync.Mutex` 不可重入，任何回调 Store 方法的 hook 都会直接死锁（属已知契约约束，须保持约束或文档化断言）。
  - **证据不足**：未见 `store.go` 其余方法（如 `Locked()`、`ReadOnly()`、`Dir()`、`LockError()`）是否全部同步或仅读写不可变字段。
  - 本次未提供 `p0-go-race.log`，`go test -race` 结果无法独立核验。

---

## 四、P2 发现（错误语义、测试设计、契约一致性）

### P2-1：`saveWithPaths` 中 `parseSave` 回读错误分支被 `bytes.Equal` 遮蔽
- **位置**：`internal/platform/desktopstore/store.go`（Lines 877–885）。
- **事实**：`!bytes.Equal(finalRaw, raw)` 在 `parseSave(finalRaw)` 之前执行。当主档在发布后被写成损坏 JSON（如 `post_publish_corrupt`）时，`Save` 返回的是“回读字节与写入内容不一致（可能被外部改写或附加元数据）”，而非更直接的“解析失败”；直到执行 `Recover()` 才报“解析失败”。
- **测试关联**：`godot/tests/storage_test.gd` 使用 `contains("解析") or contains("字节")` 放宽了断言，掩盖了 `Save` 与 `Recover` 错误语义差异。

### P2-2：`persistOutcomeFromRecover` 默认分支与 `recovered` 分支防御深度不足
- **位置**：`cmd/foldflygodot/main.go`（Lines 594–627）。
- **事实**：
  - `default:` 分支设置 `Status = "failed"`、`OK = false`、错误文案含“继续保持写入冻结”，但**未设置 `Frozen = true`、`NeedsRecovery = true`**，字段与文案自相矛盾。
  - `case res.OK && res.Recovered:` 优先于 `case res.Frozen || res.NeedsRecovery || res.Error != ""`，若底层返回矛盾的 `{OK: true, Recovered: true, Frozen: true, Error: "x"}`，桥层会先映射为 `recovered/OK=true/Confirmed=true` 再靠 `Session` 的 `normalizePersistOutcome` 兜底降级。

### P2-3：`reloadStore()` 中 `RecoveredEntries == nil` 会跳过重哈希，且失败时覆盖实际摘要
- **位置**：`internal/desktop/session.go`（Lines 1901–1940）。
- **事实**：
  - `case res.RecoveredEntries != nil && storageEntriesDigest(res.RecoveredEntries) != expected:` 允许回调省略 `RecoveredEntries` 而仅靠自报的 `EntriesDigest` 字符串通过校验（利于 mock 测试，但弱化了对真实桥必须回传内容的约束）。
  - 失败分支将 `res.EntriesDigest = expected`，覆盖了本次实际读到的摘要，调用方只能从错误字符串文本中看到“实际摘要”。

### P2-4：`store_integration_test.go` 复制了桥映射逻辑且前置快照读取脆弱
- **位置**：`internal/desktop/store_integration_test.go`。
- **事实**：
  - 文件内重写了 `bridgeSaveOutcome` / `bridgeRecoverOutcome`，未复用 `cmd/foldflygodot` 的真实转换函数，且 `bridgeRecoverOutcome` 相比 `main.go` 少了 `default: failed` 分支与 `no_recovery` 默认文案，存在漂移风险。
  - Lines 67–74 先尝试 `os.ReadFile(bakPath)`，失败才读 `mainPath`。若前置动作将来变为产生 2 次保存（`bakPath` 已存在），`preMain` 会误抓上一代备份而非 `fold_next` 即将轮换进去的 `mainPath`，导致测试误失败。

### P2-5：`Recover()` 中 `s.pending.rawSHA256 != ""` 为条件跳过而非 fail-closed
- **位置**：`internal/platform/desktopstore/store.go`（Line 953）。
- **事实**：`if s.pending.rawSHA256 != "" && res.MainSHA256 != s.pending.rawSHA256`。当前内存构造都会填入 `sha256Hex(raw)`，但后续引入持久化 marker 时，若旧/损坏 marker 缺失 `rawSHA256`，该判断会静默跳过字节级核对。建议改为缺哈希即拒绝解锁。

### P2-6：`daily.go` 边界测试缺口与 `hooks_enabled.go` 路径拼接
- **位置**：`internal/desktop/daily.go`、`internal/desktop/daily_test.go`、`cmd/foldflygodot/hooks_enabled.go`。
- **事实**：
  - `TestDailyRecordTamperMatrixQuarantined` 覆盖了 5 类篡改，但任务书要求的**正常旧历史兼容性测试、容差边界（容差内/外）测试、`crosswind` 篡改测试**尚未出现在 diff 中。
  - `validateDailyRecordFields` 未展示前置 `NaN`/`Inf`/负分检查代码，**证据不足**以确认 `math.Abs(NaN - recomputed) > tol`（恒为 `false`）已在进入本函数前被拦截。
  - `hooks_enabled.go` 使用 `dir + "/" + desktopstore.SaveName` 字符串拼接而非 `filepath.Join`（测试文件、macOS 下暂不报错，属轻微规范问题）。

---

## 五、与前一阶段整改（任务书）对照表

| 整改项 | 本快照状态 | 证据 / 缺口说明 |
| :--- | :--- | :--- |
| P0 崩溃 `Pinner.Pin` / exit 134 定位与 10/30 轮压力 | **未完成** | 根因未定；10 轮在 `hooks_*` 拆分前运行；30 轮未跑；无原始日志 |
| P0 `normalizePersistOutcome` / `persistOutcomeFromRecover` / `reloadStore` 摘要核对 | **主体完成，有边缘缺陷** | 见 P1-3、P1-4、P2-2、P2-3 |
| P0 底层补审：持久 marker + 重启冻结 + 确认恢复原语 | **未实现** | 见 P0-1、P0-3 |
| P0 底层补审：安全读盘 / TOCTOU / 字节级确认 / 进程内并发 | **主体完成，1 处缺陷** | `read_unix.go` 缺 `O_NONBLOCK`（P1-1）；缺 `store.go` 全量锁检查 |
| P0 真实反例测试（Go / `storage_test` / `playthrough`） | **已补代码，待独立核验** | 未见运行日志；缺重启冻结与恢复 UI 用例 |
| P1 每日成绩 `Landed` 与 `ScoreFor` 一致性 | **主体完成，缺边界用例** | 见 P2-6；`NaN`/`Inf` 前置检查不在 diff 中 |
| P1 测试钩子正式构建隔离 | **代码已隔离，构建路径未隔离** | `Makefile` 共用 dylib 路径（P1-2） |
| P1 全门禁（`gate-golden`/`test-go`/`npm test`/`e2e-g2`/`e2e-g11`）与新 DMG | **未完成** | 执行记录明示未重跑、未重建 DMG、未提交推送 |
| P2 原生功能迭代（生涯/机库/自定义/分享） | **未开始** | 符合“P0/P1 通过后再做”顺序 |

---

## 六、证据不足项汇总（不可视作已验收）

1. 未提供任何运行日志：`test-go-final.log`、`p0-go-gate.log`、`p0-go-race.log`、`bridge-*.log`、`storage-final.log`、`playthrough-final.log`、`stress/summary.log`。
2. 未提供 `internal/platform/desktopstore/store.go` 未改动部分（`entriesDigest` 编码与错误行为、`dir_sync` 失败路径、`Recover()` 在 `s.pending == nil` 时的完整逻辑、`Locked()`/`ReadOnly()`/`Dir()` 等并发安全性）。
3. 未提供 `internal/desktop/session.go` 1887 行之前的 `reload_store` 入口与 `StorageSnapshot()` 实现，无法确认干净态调用保护与摘要一致性细节。
4. 未提供 `internal/desktop/daily.go` 387 行之前的校验逻辑，无法确认 `NaN`/`Inf`/负分拦截位置。
5. 未提供完整 `Makefile` 的 `godot-export-macos` / `godot-dmg-macos` 依赖，无法确认打包前是否强制重编无测试标签的 clean 桥。

---

## 七、建议 18:00 续跑顺序

1. **先补 P1-1 / P1-2 / P1-3 / P2-2**：`openNoFollow` 加 `O_NONBLOCK`；拆分测试桥与正式桥输出路径（或导出前强制 clean 重建 + 二进制断言）；收紧 `normalizePersistOutcome`（`failed`/`read_only` 不清除已有冻结、`no_recovery` 与未知状态保守处理）与 `persistOutcomeFromRecover` 默认/矛盾分支。
2. **集中完成 P0-1 & P0-3**：设计并实现原子持久化待确认 marker（覆盖 4 个崩溃窗口）、重启保守冻结、用户明确确认的“接受经校验当前主档 / 恢复已验证备份”恢复原语及原生 UI + 跨进程 kill/reopen 测试；将 `Recover()` 缺失 `rawSHA256` 改为 fail-closed。
3. **完成 P0-2**：在包含上述全部改动的最终构建上，独立跑 10 轮→30 轮无头 playthrough 与导出 app 启动压力，完整留存独立日志与崩溃栈。
4. **补齐测试与文档核验**：补充 `daily` 旧记录/容差边界/`crosswind` 测试、核实 `reload_store` 干净态保护与 `NaN`/`Inf` 拦截；重跑全门禁与版本化 DMG 校验后再推进提交、推送与下一轮独立复审。
REVIEW_EXIT=0
