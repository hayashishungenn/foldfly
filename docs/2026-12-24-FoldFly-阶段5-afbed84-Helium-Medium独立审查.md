> 说明：本次为只读独立 code review，未调用任何工具、未修改文件、未重跑任何构建或测试，因此**不宣称任何构建、测试、压力或打包项已实测通过**。以下结论仅基于所提供的冻结 diff 与验收报告文本。

---

## 总体结论

冻结 diff 整体方向收敛、严格，未发现 P0 阻塞问题、未发现测试弱化或假成功；**发现 1 个真实的 P1 事务一致性缺陷**（`writePendingMarkerLocked` 在 `replaceFile` 后 `syncDir` 失败时，标记已落盘但调用方未清理、未冻结内存状态）以及若干 P2 问题与文档/证据偏差。建议修复该 P1 并补齐对应单测后再视为闭环。

---

## P0

无。

---

## P1

### P1-1：待确认标记已替换落盘但 `syncDir` 失败时，返回普通失败且当前实例未冻结
- **路径与函数**：
  - `internal/platform/desktopstore/pending.go` — `(*Store).writePendingMarkerLocked`
  - `internal/platform/desktopstore/store.go` — `(*Store).saveWithPaths`
- **问题分析**：
  - `writePendingMarkerLocked` 中 `replaceFile(tmp, s.pendingPath())` 成功后，若 `syncDir(s.dir)` 返回错误，函数注释写明 *"Marker is in place; report failure so the caller aborts before any main/backup modification (it will try to remove its marker)."*
  - 但 `saveWithPaths` 调用 `writePendingMarkerLocked(marker)` 返回错误时，`markerWritten` 尚未置为 `true`，直接返回 `SaveStatusFailed`（`Frozen=false`、`NeedsRecovery=false`、`s.pending=nil`），**既没有尝试清理已落盘的 `foldfly_save.pending.json`，也没有将当前 `Store` 置为冻结态**。
  - 后果：当前进程以为“待确认标记写入失败、未修改、可继续写”，但磁盘上已经存在有效 pending marker；当前进程后续写入会与残留 marker 语义错位，而下一次重启会突然进入冻结状态。
- **可复现测试**：
  - 在 `writePendingMarkerLocked` 的 `replaceFile` 之后、`syncDir(s.dir)` 处注入错误（目前缺少 `marker_dir_sync` hook），调用 `s.Save(entries)`。
  - 预期：要么成功清理 marker 并确认 `os.IsNotExist(pendingPath)` 后返回普通 `failed`；要么在清理失败/无法确认时将 `s.pending` 置位并返回 `SaveStatusFrozen` / `NeedsRecovery=true` / `Frozen=true`。
  - 当前代码预期结果：返回 `Status: "failed", Frozen: false`，但磁盘上 `foldfly_save.pending.json` 已存在，重新 `Open` + `Load` 后反而变为 `Frozen: true`。

---

## P2

### P2-1：`normalizePersistOutcome` 的 `default` 分支错误信息被覆写，丢失原未知状态名
- **路径与函数**：`internal/desktop/session.go` — `normalizePersistOutcome`
- **问题分析**：`default:` 分支先将 `res.Status` 改写为 `"unconfirmed"` 或 `"frozen"`，再执行 `fmt.Sprintf("未知持久化状态 %q ...", res.Status)`，导致错误信息永远显示 `"unconfirmed"` 或 `"frozen"`，丢失了实际的未知状态值（例如 `"weird"`）。
- **可复现测试**：在 `TestPersistOutcomeContradictionsAreConservative` 中对 `unknown_status_frozen` 断言 `strings.Contains(got.Error, "weird")`，当前会失败（实际为 `"frozen"`）。

### P2-2：`persistOutcomeFromRecover` / `persistOutcomeFromRecoveryChoice` / `recoverByChoice` 的防御性不一致
- **路径与函数**：
  - `cmd/foldflygodot/main.go` — `persistOutcomeFromRecover`、`persistOutcomeFromRecoveryChoice`
  - `internal/desktop/session.go` — `(*Session).recoverByChoice`
- **问题分析**：
  - `persistOutcomeFromRecover` 检查了 `EntriesDigest` 与 `ExpectedEntriesDigest` 相等以及 `MainSHA256 != ""`，但未同时校验 `res.MatchesPending` 与 `res.ExpectedMainSHA256 != ""`（依赖 Store 侧保证）。
  - `persistOutcomeFromRecoveryChoice` 未校验 `res.MainSHA256 != ""` 及 `!(res.Accepted && res.Restored)`。
  - `(*Session).recoverByChoice` 未校验 `res.EntriesDigest != ""` 且 `storageEntriesDigest(res.RecoveredEntries) == res.EntriesDigest`（当前 `TestStartPersistFrozenAndExplicitRecoveryChoices` 的 mock 也未填充 `EntriesDigest`）。
- **可复现测试**：构造 mock callback 返回 `Status: "recovered", OK: true, Recovered: true, RecoveredEntries: map[string]string{"a":"1"}, EntriesDigest: "wrong"`，当前 `recoverByChoice` 仍会解除冻结。

### P2-3：`validateDailyRecordFields` 未防御 `NaN`/`Inf` 重算值
- **路径与函数**：`internal/desktop/daily.go` — `validateDailyRecordFields`
- **问题分析**：`math.Abs(rec.DailyScore-recomputed) > tol` 在任一操作数为 `NaN` 时恒为 `false`。若上游或 `daily.ScoreFor` 返回 `(NaN, nil)`，会绕过一致性拦截。建议显式检查 `math.IsNaN` / `math.IsInf`。
- **可复现测试**：单测直接向 `validateDailyRecordFields` 传入 `DailyScore: math.NaN()`（若前置检查未拦截）或伪造返回 `NaN` 的用例，验证是否被拒绝。

### P2-4：`archivePendingMarkerLocked` 超过 999 次同秒碰撞时会覆盖旧归档文件
- **路径与函数**：`internal/platform/desktopstore/pending.go` — `(*Store).archivePendingMarkerLocked`
- **问题分析**：循环 `n := 1; n < 1000` 结束若仍冲突，会继续用最后一个候选名执行 `os.Rename(path, cand)`，在 Unix 上静默覆盖已有证据文件（同文件中的 `conflictArchiveName` 已有 `s.seq++` 的 `-u%d` 兜底，但此处没有）。
- **可复现测试**：固定 `s.Now` 到同一秒并预创建 `prefix-ts.json` 与 `prefix-ts-1.json`..`prefix-ts-999.json`，调用 `archivePendingMarkerLocked`，预期不应覆盖 `999` 号证据文件。

### P2-5：`RestoreBackup` 冲突证据写入后未先 `syncDir`，且失败后可能残留冗余冲突文件
- **路径与函数**：`internal/platform/desktopstore/pending.go` — `(*Store).RestoreBackup`
- **问题分析**：`writeExclusiveFile(conflictPath, mainRaw)` 做了文件 `fsync`，但替换 `mainPath` 前未对目录执行 `syncDir`；且若后续 `restore_rename` / `replaceFile` 失败，已创建的 `conflict-*` 副本会留在目录中（不丢数据，但会产生重复证据文件）。
- **可复现测试**：在 `restore_rename` 注入失败，检查目录是否多出一个与原 `mainPath` 字节完全相同的 `foldfly_save.conflict-*.json`。

### P2-6：`prepare-godot-go-patched.sh` 的版本硬编码与并发/完整性风险
- **路径与函数**：`scripts/prepare-godot-go-patched.sh`
- **问题分析**：
  - 生成的 `build/go.work` 硬编码 `go 1.27.4`，与报告中记录的运行环境 `go1.27.5 darwin/arm64` 不一致。
  - 使用固定目录 `$TMPBASE/foldfly-godot-go-patched-$HASH` 并先 `rm -rf "$DST"`，若并发执行构建或 `/tmp` 被系统清理会出现竞态/失效。
  - 覆盖 `method_bind_callback.go` 前未校验 `GOMODCACHE` 原始文件的 SHA-256，升级依赖时若只改版本号会失败，但若上游同版本变动则无校验。

### P2-7：代码卫生与文档细节偏差
- `internal/platform/desktopstore/store.go`：`SetHook` 注释实际为 `// SetHook installs or clears the test-only fault hook under the store mutex.`，**未包含**验收报告 §1.2 所称的 *"钩子在持锁下调用、禁止回调 Store 方法"* 说明。
- `internal/platform/desktopstore/process_test.go`：
  - `marker_installed_before_publish_needs_decision` 残留死代码 `if os.Getenv("ZZ") == "1" { t.Log("unreachable") }`。
  - `restore_backup_archives_conflict` 先对 `dir` 调用了 `AcceptCurrent()` 后又新建 `dir2` 做 `RestoreBackup`，留下无用的 `_ = extHash; _ = bakHash; _ = dir`。
  - `ctlDir(t)` 在 `os.TempDir()` 下创建 `foldfly-ctl-<pid>`，未注册 `t.Cleanup` 清理。
- `godot/tests/storage_test.gd`：`_test_pending_marker_external_accept_bridge` 中 `pre_bak_sha` 声明后未使用。
- `godot/scripts/main.gd`：当同时处于 `read_only` 且 `_persist_frozen` 时，三个恢复按钮均会显示并可点击（后端会安全拒绝，不会改盘，仅影响提示清晰度）；另外 `_store_choice_armed` 在用户切换页面但保持冻结态时不会自动复位。

---

## 测试弱化 / 假成功核查

经逐 hunk 对照，**未发现测试弱化或假成功**：
- `internal/desktop/session_test.go`（`TestUnconfirmedPersistFreezesAndRecoversWithDigest`、`TestUnconfirmedFoldAdoptsCursorAndFreezes`）：原先的 `digest-v2` 假字符串和反转布尔断言（`!out.Persist.Confirmed && !out.Persist.NeedsRecovery`）已改为真实 `storageEntriesDigest` 与 `out.Persist.Confirmed || !out.Persist.NeedsRecovery`，并补强了错误/空摘要拒绝解锁测试。
- `internal/platform/desktopstore/store_test.go`（`TestReadBackMismatchAndDigestRecovery`）：将原先“只改 metadata 仍可解锁”的旧行为升级为断言字节级严格拒绝，仅精确 `publishedBytes` 才能解锁。
- `internal/platform/desktopstore/process_test.go`（`TestCrashBeforePublishLeavesValidMainAndReleasesLock`）：从原先“崩溃后直接可写”改为验证持久 marker 冻结重启实例、拒绝写入、显式 `AcceptCurrent()` 后才恢复可写。
- `godot/tests/storage_test.gd`、`godot/tests/playthrough.gd`：均为新增用例，未删改或放宽既有断言。
- `internal/desktop/store_integration_test.go`：正如报告 §5 所述，仍复制了一份桥映射逻辑，未直接复用 `cmd/foldflygodot/main.go`。

---

## 未验证证据

以下内容不在冻结 diff 内或因禁止调用工具而无法独立核验：
1. **`Makefile` 改动未包含在冻结 diff 中**：无法直接核验 `godot-bridge-test-macos`、`godot-bridge-macos` 的 clean/test/pinner 标记断言、`GOWORK=build/go.work` 传递及 `godot-export-macos` 依赖关系。
2. **上游 `github.com/godot-go/godot-go@v0.3.75/pkg/core/method_bind_callback.go` 原文件未提供**：无法独立核验 `third_party/godot-go-patch/method_bind_callback.go.txt` 相对于上游是否**仅**移除了 `pinner.Pin(instPtr)` 一处行为。
3. **跨文件上下文未在 diff 中完整展示**：
   - `hooks_enabled.go` 调用的 `b.store.Dir()`；
   - `validateDailyRecordFields` 前半段对负分/`NaN`/`Inf` 的拦截逻辑；
   - `reloadStore()` 顶部对 `!s.persistFrozen` 的无操作早退分支。
4. **所有运行/构建/打包/Git 证据均未独立复核**：包括 `test-go-patched.log`、`race-marker.log`、`godot-test-patched.log`、`stress-final/crash-first-play30-14.log`、`stress-patched/summary.log`、`v1.3.0` DMG SHA-256（`7414b0bc...`）、`codesign`/`hdiutil`/dylib 标记检查、`gate-golden`/`npm test`/`e2e-g2`/`e2e-g11`、`git ls-remote origin refs/heads/main`（`892cbc8bcda617e9db8ade586022abe37a3fe0e7`）。
5. **报告自身已标注未测项**：`/Applications` 安装、Developer ID/公证、真实 GPU 画面/FPS/触控板、Windows 实机、`dir_sync + verify_final` 复合失败、生涯/成就/机库/自定义/分享原生 UI、Windows/Linux 目标的 godot-go 补丁覆盖。
REVIEW_EXIT=0
