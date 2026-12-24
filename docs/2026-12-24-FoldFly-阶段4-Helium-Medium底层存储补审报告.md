### 审查范围与输入缺口说明

仅基于本次提供的 `diff`（基线 `7010991` → `HEAD a9a24b2`）做静态审查；未调用工具、未执行命令、未修改文件。先说明证据缺口：

- **缺失实际测试记录**：提示中提到“相关实际测试记录摘要”，但正文中**未粘贴任何 `go test` / 日志输出**，因此无法确认新增测试是否实际通过。
- **缺失关键实现文件与段落**：
  - `internal/desktop/session.go` 未出现在 diff 中，无法核验 `Session` 如何处理 `unconfirmed`、`frozen`、`reload_store` 及 `RecoverResult.Entries`。
  - `internal/platform/desktopstore/store.go` 仅包含改动片段，`Open` / `Load` / `Close`、OS 文件锁获取与释放、`saveWithPaths` 的第 1–4 步（预检、写临时文件、轮转备份、原子替换）不在 diff 中，无法闭环核验。

---

### 核心维度闭环核验

| 核验项 | 结论 | 代码证据 |
| --- | --- | --- |
| **Save / Recover 状态机（单进程正常路径）** | 部分闭环 | `Save()` 在 `pending != nil` 时返回 `SaveStatusFrozen` 且不触碰磁盘；`Recover()` 仅在解析成功且摘要+`entriesEqual` 一致时清空 `s.pending`。但主存档**真实损坏/被他写覆盖**时，进程内无受控退出路径（见 P1-3）。 |
| **pendingPublish** | **未闭环** | `pendingPublish` 仅为 `Store` 的内存字段（`pending *pendingPublish`），未落盘持久化。进程关闭或重启后直接归零（见 P0/P1-1）。 |
| **字节级故障回读** | **未闭环** | `saveWithPaths` 第 6 步和 `Recover()` 均未比对写入的原始字节 `raw`（只做 `parseSave` + `entriesEqual`），且 `os.ReadFile` 未走 `safeRead` 防符号链接/超大文件（见 P1-2）。 |
| **锁竞争** | **证据不足 / 未闭环** | diff 中无任何 OS 锁实现或锁竞争测试；`Store` 结构体可见字段中无并发互斥锁保护 `s.pending`（见 P1-4）。 |
| **重启恢复** | **未闭环** | `TestRealReadBackCorruptionStaysFrozenAndPreservesEvidence` 在 `s.Close()` 后新建 `s2`，`s2.Load()` 仅回退单代备份（`v=1`），`s2.pending` 为 `nil`，`v=2` 待确认状态与冻结保护完全丢失（见 P0/P1-1）。 |

---

### 可复现的 P0 / P1 缺陷

#### 1. [P0 / P1] `pendingPublish` 仅驻留内存，重启后冻结状态与待确认摘要完全丢失
- **位置**：`internal/platform/desktopstore/store.go`（`type pendingPublish`、`Store.pending`、`markUnconfirmed`、`Recover`）；`internal/platform/desktopstore/store_test.go`（`TestRealReadBackCorruptionStaysFrozenAndPreservesEvidence`）。
- **证据**：
  - `markUnconfirmed` 仅赋值 `s.pending = &pendingPublish{...}`，没有把 `entriesDigest`（或待确认元数据）持久化到磁盘。
  - `TestRealReadBackCorruptionStaysFrozenAndPreservesEvidence` 中，`s` 在 `post_publish` 写入损坏内容后进入冻结；执行 `s.Close()` → `s2 := newStore(t, dir)` → `s2.Load()` 后，返回 `OK: true, Recovered: true, CorruptMain: true, Entries: {"v": "1"}`，此时 `s2.pending == nil`。
- **可复现后果**：
  1. **损坏场景**：重启后用户看到旧版本 `v=1`，但“刚才有一次已替换但未确认的 `v=2`”这一状态彻底消失，且 `s2.Save()` 不再被冻结，可直接发起写入。
  2. **外部合法覆盖场景**：若发生 `TestReadBackMismatchAndDigestRecovery` 的情况（`main` 被外部进程写入合法的 `v=other`），重启后 `s2.Load()` 会把 `v=other` 当作正常最新存档静默接受，冻结保护被彻底绕过。
- **修复方向**：将 `pending` 状态（至少包含期望 `entriesDigest`、`main_sha256`、`backup_sha256`、时间戳）落盘为独立 sidecar 文件（如 `.pending`），或在 `Open`/`Load` 时识别并恢复 `pending` 冻结态。

---

#### 2. [P1] 回读校验不是真正的字节级校验，且存在 `safeRead` 绕过隐患
- **位置**：`internal/platform/desktopstore/store.go`（`saveWithPaths` 第 6 步、`Recover()`、`fillHashes`）。
- **证据**：
  - `saveWithPaths` 第 6 步使用：
    ```go
    finalRaw, ferr := os.ReadFile(mainPath)
    ...
    finalParsed, perr := parseSave(finalRaw)
    ...
    if !entriesEqual(finalParsed.Entries, entries) { ... }
    ```
    未与刚写入的 `raw` 执行字节级比对（如 `bytes.Equal(finalRaw, raw)`），也未比较 `schema` / `savedAt` / 顶层多余字段或尾随字节。只要 `parseSave` 容错通过且 `entries` 相等，就会误判为 `SaveStatusSaved`（`Confirmed: true`）。
  - `saveWithPaths` 步骤 1 和 `Recover()` 对 `mainPath` 使用了 `safeRead(..., MaxLoadBytes)`（注释表明其带 `Lstat` 不跟随符号链接与上限校验），但步骤 6 回读 `mainPath` 以及 `Recover()` 读取 `backupPath` 均直接调用了 `os.ReadFile(...)`。
- **可复现后果**：
  1. 若 `post_publish` 与回读之间 `mainPath` 被改写为相同 `entries` 但不同 `schema`/元数据/尾随噪声的文件，会被错误标记为 `Confirmed: true`。
  2. 若发布后 `mainPath` 或 `backupPath` 被外部替换为符号链接或超大文件，`os.ReadFile` 会绕过 `safeRead` 的安全边界。
- **修复方向**：
  - `saveWithPaths` 第 6 步与 `fillHashes`、`Recover()` 中所有读盘操作统一走 `safeRead(..., MaxLoadBytes)`。
  - 在 `saveWithPaths` 第 6 步增加原始字节对比（或在确认仅比较业务语义时明确修改对外文档/测试名称，避免宣称“字节级校验”）。

---

#### 3. [P1] 主存档真实损坏或被他写覆盖时，进程内永久冻结死锁
- **位置**：`internal/platform/desktopstore/store.go`（`Save()`、`Recover()`）；`internal/platform/desktopstore/store_test.go`（`TestReadBackMismatchAndDigestRecovery`）。
- **证据**：
  - `Recover()` 唯一能清除 `s.pending` 的条件是磁盘 `mainPath` 可解析且 `entriesDigest` 与 `entriesEqual` 均匹配 `s.pending`。
  - 在 `TestReadBackMismatchAndDigestRecovery` 中，测试为了解除冻结，不得不**人工把正确 JSON 写回 `mainPath`**（`writeFile(t, mainPath, intended)`）。
  - 没有提供诸如“从 backup 明确恢复并解除冻结”或“用户确认接受当前磁盘版本并解除冻结”的显式恢复接口。
- **可复现后果**：一旦在真实运行中出现 `mainPath` 损坏或被外部篡改，用户在当前进程内调用 `Save` 永远返回 `frozen`，调用 `Recover` 永远失败，只能强行杀进程重启（而重启又触发 P0/P1-1 直接绕过冻结）。
- **修复方向**：设计显式、需用户确认的恢复原语（如 `RestoreFromBackup()` 或带策略参数的 `Recover(mode)`），在保留故障证据（归档损坏/冲突主文件）后再解除冻结。

---

#### 4. [P1] `Store.pending` 无并发保护，且缺乏锁竞争与失锁场景验证
- **位置**：`internal/platform/desktopstore/store.go`（`Store`、`Save`、`Recover`）；`internal/platform/desktopstore/store_test.go`。
- **证据**：
  - `Save()` 入口读取 `s.pending`，`markUnconfirmed()` 和 `Recover()` 写入 `s.pending`，可见代码中没有任何 `sync.Mutex` 保护。
  - 全部新增测试均为单 goroutine + 单 `Store` 实例串行执行，未覆盖双实例抢锁、并发 `Save`/`Recover`、持有锁时失锁/降级为只读等锁竞争场景。
- **可复现后果**：若上层存在并发调用（UI/GDExtension 回调/退出保存），`s.pending` 存在数据竞争（`go test -race` 风险），并可能出现两笔 `Save` 同时越过 `if s.pending != nil` 守卫的 TOCTOU 竞争。
- **修复方向**：在 `Store` 内部对 `Save`/`Recover`/`Load`/`Close` 涉及 `s.pending` 和文件状态的路径加互斥锁，并补齐多实例锁竞争与 `-race` 测试。

---

#### 5. [P1] `session_test.go` 断言存在运算符优先级错误，且未覆盖真实 `Store` 集成闭环
- **位置**：`internal/desktop/session_test.go`（`TestUnconfirmedPersistFreezesAndRecoversWithDigest`、`TestUnconfirmedFoldAdoptsCursorAndFreezes`）。
- **证据**：
  1. **优先级 bug（必改）**：
     ```go
     if out.Persist.Status != "unconfirmed" || out.Persist.OK || !out.Persist.Published || !out.Persist.Confirmed && !out.Persist.NeedsRecovery || !out.Persist.Frozen || !out.PersistFrozen {
     ```
     Go 中 `&&` 优先级高于 `||`。若实现错误地同时返回 `Confirmed: true` 且 `NeedsRecovery: false`，`!Confirmed && !NeedsRecovery` 为 `false`，该断言**不会报错**。应改为 `out.Persist.Confirmed || !out.Persist.NeedsRecovery`。
  2. **Mock 替代真实集成**：`session_test.go` 中三组新增测试全部使用内存闭包 mock `SetPersist`，未接入真实 `desktopstore.Store`。特别是假 `recoverFn` 没有返回/核对 `Entries`，无法验证 `reload_store` 后 `Session` 内存与磁盘主存档是否一致。
  3. `TestUnconfirmedFoldAdoptsCursorAndFreezes` 第 `step != 2 && !out2.State.FoldComplete` 建议显式加括号提高可读性。

---

### 次要 / P2 观察

1. **`entriesDigest` 吞错误与无效 UTF-8 折叠风险**：`json.Marshal(entries)` 失败时返回空串 `""`；此外 Go 的 `encoding/json` 会把不同的非法 UTF-8 字节统一替换为 `\uFFFD`，可能导致摘要碰撞（虽有 `entriesEqual` 兜底不误放行，但对外报告的摘要失真）。
2. **`Save()` 返回 `SaveStatusFrozen` 时未填充磁盘哈希**：`res.MainSHA256`、`res.BackupSHA256` 为空，与 `markUnconfirmed` / `Recover` 的字段完整度不一致。
3. **`dir_sync` 失败 + `verify_final` 失败组合未测**：代码路径中 `markUnconfirmed` 会保留 `res.Warning`，但没有测试验证该复合状态。
4. **`TestReadBackMismatchAndDigestRecovery` 的 `rec.Error` 断言存在自指风险**：`strings.Contains(rec.Error, rec.EntriesDigest)` 在前序校验之外属于弱断言，建议同时校验期望摘要与 `entriesDigest` 实际计算值（`entriesDigest(map[string]string{"v": "other"})`）。

---

### 审查结论

**当前 diff 不满足“Save/Recover、pendingPublish、字节级故障回读、锁竞争与重启恢复真实闭环”的验收标准，建议暂不放行收口。**

最小闭环修复顺序：
1. 修复 `session_test.go` 布尔优先级断言，并补齐真实 `go test -race` 与测试输出日志。
2. 补交 `internal/desktop/session.go`、`saveWithPaths` 前半段及 OS 锁实现的完整审查上下文，并补充锁竞争与 `Store`↔`Session` 集成测试。
3. 明确 `pendingPublish` 是否落盘持久化（解决重启绕过冻结）及受控恢复出口（解决损坏/外部覆盖死锁）。
4. 将回读/哈希读盘统一改为 `safeRead`，并决定是否执行 `bytes.Equal(finalRaw, raw)` 字节级比对。

