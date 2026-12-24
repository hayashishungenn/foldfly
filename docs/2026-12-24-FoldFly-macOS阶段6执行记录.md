# 一纸冲天 FoldFly · macOS 阶段 6 执行记录（待确认标记事务整改与 Helium 复审 P2 收口）

> 日期：2026-12-24（上海）。依据：`docs/2026-12-24-FoldFly-macOS阶段6-待确认标记事务整改任务书.md`（20:06，基线 `afbed84`）与 `docs/2026-12-24-FoldFly-阶段5-afbed84-Helium-Medium独立审查.md`。
> 基线：main `afbed84809b9f63fdc217831fccc6858224d6fa0`（业务提交 `892cbc8`）。在既有 main 原地整改，无新分支/worktree、无 GitHub Actions、后台测试未开前台，未覆盖未暂存 `AGENTS.md` 用户改动；未升级 godot-go 依赖，未新增武器相关功能，纸飞机玩法与 Go+Godot 架构保持不变。
> 状态：**P1 待确认标记事务缺陷与全部 P2 审查项已整改并本地实测**；跨平台编译、全量门禁、30 轮三类压力与本地重建 DMG 校验结果见下；P2 功能迭代（生涯/机库/自定义/分享）仍保留待做，正式安装/公证/真实 GPU/触控板未实测，不宣称终极验收。

## 1. P1：`marker_dir_sync` 事务一致性与真实故障注入

### 1.1 缺陷与修复
- 复审确认的缺陷：`writePendingMarkerLocked` 在 `replaceFile(tmp, pendingPath)` 成功后 `syncDir` 失败时已把 marker 落盘，但 `saveWithPaths` 因 `markerWritten` 尚未置位直接返回普通 `failed`（未清理 marker、未冻结 `Store`/`Session`），当前实例以为可继续写而磁盘已有有效 pending marker，重启后突然冻结。
- 修复（`internal/platform/desktopstore/pending.go` + `store.go`）：
  - `writePendingMarkerLocked(marker) (installed bool, raw []byte, err error)`：`replaceFile` 成功即返回 `installed=true`；新增 `marker_dir_sync` 故障注入点（`syncDir` 前），失败返回 `installed=true, err`。marker 安装前失败返回 `installed=false`。
  - `removePendingMarkerConfirmedLocked(markerRaw)`：执行 `marker_clear` hook → 删除 marker → `Lstat` 确认不存在 → `marker_clear_dir_sync` hook/`syncDir` → 再次 `Lstat` 确认不存在；仅这些全部成功才返回 `cleaned=true`。删除/同步/确认失败时调用 `reinstallPendingMarkerLocked(raw)`（`O_EXCL` 独占重写 marker 原字节，不覆盖已存在证据、不跟随符号链接），保留故障证据并报告原因。
  - `saveWithPaths` marker 写入失败分支：
    - `installed=false` 且 `markerAbsentLocked()` 为真 → 普通 `failed`（主/备份未修改）；
    - `installed=false` 但磁盘存在 marker → 不删除未知证据，转 `frozen`；
    - `installed=true` → 尝试已确认清理；**只有 `cleaned && markerAbsentLocked() && sameAsPreflight()`（主/备份字节与预检完全一致）才返回普通 `failed`**；否则保持/恢复 marker，置 `s.pending`（含 entries/digest/rawSHA），返回 `SaveStatusFrozen, Published=false, MainChanged=false, NeedsRecovery=true, Frozen=true` 及真实错误+清理详情。
  - `preFail`（发布前失败路径，含备份轮换/归档/替换/回滚）同样使用已确认清理 + `sameAsPreflight()`；清理或回滚无法确认时保留/恢复 marker 证据并冻结，只有确认 marker 不存在且主/备份字节原样才返回普通 `failed`。
  - `Session.Act` 的持久化失败回滚分支：若 `PersistOutcome` 带 `Frozen/NeedsRecovery`（如 marker 清理无法确认），虽然事务状态回滚到快照，仍将 Session 置为 `persistFrozen=true`（期望摘要沿用该结果），非 dirty 动作持续广播冻结，后续 dirty 动作被拒绝且不自动重试，可经显式 `accept_store`/`restore_backup_store` 恢复；与 Store/磁盘 marker 状态一致。
  - 重启语义：冻结时 marker 已在磁盘（清理成功时已删除）；`Open/Load` 读取同一 marker 进入冻结，`pending_digest` 与当前实例一致；`pending_state=needs_decision`（主档仍为旧版）；显式 `AcceptCurrent`/`RestoreBackup` 恢复并归档 marker。
- 真实故障注入测试（`store_test.go` `TestMarkerDirSyncFailureTruthAndCompositeFailures`，使用 Store `Hook` 同一故障机制）：
  1. `marker_dir_sync` 失败 + 清理成功：普通 `failed`、含“已确认清理标记”、marker 不存在、主/备份哈希不变、无临时残留；当前实例与重开 `Load` 均不冻结；随后保存成功。
  2. `marker_dir_sync` + `marker_clear_dir_sync` 失败（清理同步失败）：返回 `frozen`、Published/MainChanged=false、Frozen/NeedsRecovery=true、错误含“写入已冻结”“标记证据”；marker 文件保留在磁盘、主/备份不变、`PendingInfo` 与磁盘 marker 摘要一致、后续 Save 拒绝、`Close/Open` 重启 `Load` 冻结且 `PendingDigest` 相同、`pending_state=needs_decision`；`AcceptCurrent` 可显式恢复。
  3. `marker_dir_sync` + `marker_clear` 失败（清理删除失败）：返回 `frozen`，marker 保留、主/备份不变、重启仍冻结。
  4. `dir_sync` + `verify_final` 复合失败：返回 `unconfirmed` 冻结，同时保留目录同步 `Warning` 与 `verify_final` `Error`，marker 存在，主档已为新内容/备份为前代；后续 Save 拒绝；`Recover` 校验解锁后可继续保存。
- 清理/目录同步失败延伸加固（同一原则用于确认发布与恢复解锁）：`saveWithPaths` 最终确认成功后改用 `removePendingMarkerConfirmedLocked(markerRaw)` 清理 marker；清理同步失败时恢复 marker 证据并通过 `markUnconfirmed` 返回 `unconfirmed/frozen`（主档新内容、备份前代、重启 `Load` 冻结且 `pending_state=verified`、`Recover` 可解锁）。`Recover` 清理 marker 同样要求已确认删除；失败时恢复 marker 证据、保持冻结与原 pending，后续 `Recover` 重试成功。新增 `TestMarkerClearDirSyncFailureKeepsEvidenceAndFreeze` 两个子测试（确认发布后清理同步失败 / 恢复时清理同步失败）全部通过。
- 桥/会话补充测试：
  - `internal/desktop/session_test.go` `TestFailedPersistWithFrozenOutcomeFreezesSession`：持久化结果 frozen 时事务状态回滚但 Session 保持冻结；非 dirty 动作仍带 `PersistFrozen`；下一次写入被拒且不重试回调；`accept_store` 解锁并替换存储。
  - `godot/tests/storage_test.gd` `_test_marker_dir_sync_bridge`（真实 Store+Session 桥）：`store_set_fault("marker_dir_sync")` 清理成功 → 错误信封 `failed`、不冻结、无 marker、盘不变、重试保存成功；`store_set_fault("marker_dir_sync+marker_clear_dir_sync")`（测试桥支持 `+` 多阶段故障）→ 冻结、marker 存在、主/备份不变、非 dirty 保持冻结、dirty 拒绝、旧状态 `reload_store` 因摘要不匹配保冻结；关闭重开 `Load/SessionNew` 冻结且 pending 摘要一致；`accept_store` 解锁并归档 resolved marker、主/备份字节保持、之后保存成功。

## 2. P2 审查项逐项整改
- **P2-1 unknown_status 原值丢失**：`normalizePersistOutcome` 保存 `originalStatus` 后再改状态，默认分支全部错误信息保留原未知状态名；`TestPersistOutcomeContradictionsAreConservative` 断言 `unknown_status_frozen/plain` 错误含 `weird`。
- **P2-2 两种 recover outcome 映射防御一致性**：
  - `cmd/foldflygodot/main.go` 新增 `digestOfEntries`（JSON 规范化 map → SHA-256 hex）：`persistOutcomeFromRecover` 仅当 `OK && Recovered && !Frozen && !NeedsRecovery && Error=="" && EntriesDigest==""?` 否，要求 `Entries != nil`、`digestOfEntries(Entries)==EntriesDigest`、`MainSHA256 != ""`、`MatchesPending && ExpectedMainSHA256 != ""`、`EntriesDigest==ExpectedEntriesDigest` 才映射 `recovered`；`no_recovery` 额外要求 `!MatchesPending && ExpectedEntriesDigest=="" && ExpectedMainSHA256==""`（不再把带待确认期望的结果伪装成干净无需恢复）；其余/矛盾一律 `unconfirmed` 冻结。
  - `persistOutcomeFromRecoveryChoice` 要求 `Accepted != Restored` 且恰有一个为真、`MainSHA256 != ""`、`Entries != nil`、`digestOfEntries(Entries)==EntriesDigest`、无冻结/错误；否则 `unconfirmed` 冻结。
  - `Session.recoverByChoice` 在解除冻结前校验 `EntriesDigest != ""`、`storageEntriesDigest(RecoveredEntries)==EntriesDigest`、`MainSHA256 != ""`；否则保持冻结并报错。
  - 新增 `cmd/foldflygodot/main_test.go` 覆盖两种映射的 22 组缺失/矛盾/内容不一致反例与合法 recovered/no_recovery 正例；`session_test.go` 新增 `TestRecoverByChoiceDigestDefense`（错/空/异内容摘要、空 MainSHA、nil entries、OK/Recovered 标志缺失均拒绝并保持冻结）并更新恢复 mock 带真实摘要与 MainSHA。
- **P2-3 每日校验 NaN/Inf**：`validateDailyRecordFields` 增加 `math.IsNaN/IsInf` 显式检查（分数与合同重算值）；新增 `TestValidateDailyRecordFieldsRejectsNonFinite`（NaN/±Inf 分数、负分、NaN 距离、Inf 滞空、NaN 漂移均拒绝）。
- **P2-4 marker 归档 >999 冲突覆盖**：`archivePendingMarkerLocked` 改为仅采用确认不存在的候选名，999 个同秒候选全部占用时使用 `-u%d` 递增序列号且循环检查不存在；新增测试预创建 1000 个同秒归档文件，验证 `-u` 归档成功且 999 号证据未被覆盖、marker 原字节保留。
- **P2-5 RestoreBackup 冲突证据同步与失败清理**：冲突文件写入后先 `syncDir`，同步失败拒绝恢复；`restore_rename`/替换失败（主档未改变）时删除刚创建的冗余冲突副本并保持冻结与 marker；主档替换后失败保留证据。新增 `restore_backup_failure_removes_redundant_conflict_copy` 测试。
- **P2-6 godot-go 补丁脚本**：`scripts/prepare-godot-go-patched.sh` 固定并校验上游 `pkg/core/method_bind_callback.go` SHA-256（`19a4c2e3…`），不匹配即失败中止；`go` 版本从 `go.mod` 动态读取（不再硬编码 1.27.4）；稳定临时目录按项目路径哈希+上游校验和命名，staging 后原子 rename，`mkdir` 锁串行化并发准备，`build/go.work` 原子写入，复用 Go 构建缓存；补丁仍仅移除 `Pinner.Pin(instPtr)` 一处并保留 `FOLDFLY_GODOTGO_PINNER_PATCH` 二进制门禁；未升级依赖。并发准备实测：同时启动两个 `prepare-godot-go-patched.sh` 均 exit 0，生成的 `build/go.work`、已应用补丁文件与 `.foldfly-patched-<sha>` 就绪标记完整（`prepare-a/b.log`）。
- **P2-7 卫生**：`SetHook` 注释明确“钩子在 Store 互斥锁持有期间调用，禁止回调同一 Store 方法（不可重入会自锁）”；`process_test.go` 删除残留死代码、`ctlDir` 改用 `t.TempDir()` 自动清理、简化 `restore_backup_archives_conflict` 去除冗余 `AcceptCurrent`/未用变量；`storage_test.gd` 删除未使用 `pre_bak_sha`；`main.gd` 在 `read_only` 时禁用三个冻结恢复按钮（后端仍双重拒绝），并在屏幕切换时复位 `_store_choice_armed` 与按钮文案。

## 3. 本地验证与门禁（日志 `out/mac-development/2026-12-24-stage6/`）
- `make test-go` exit 0（`test-go-final.log`，fmtcheck/vet/全包 `-count=1`，含新增 `cmd/foldflygodot` 映射单测）；`go test -race ./internal/platform/desktopstore ./internal/desktop ./cmd/foldflygodot -count=1` exit 0（`race-final.log`，12.4s/10.1s/2.2s）。
- `make godot-test-macos` exit 0（`godot-test-final.log`）：桥合约 **345 断言 0 失败**；存储/桥 **411 断言 0 失败**（377→411，新增 marker_dir_sync 桥测试与 P2 变化）；场景 UI **963 断言 0 失败**。
- 门禁：`make gate-golden` exit 0（verify-golden 32 文件/56700 点；verify-v7 v7/f6）；`npm test` 62 文件 561 通过；`calibrate-go` 6/6；`flight3d-validation` 14/14；`build-wasm`/`build-app`/`numprobe`/`golden-probe` exit 0；`e2e-g2` 3 passed；`e2e-g11` 67 passed。门禁生成的 `tests/golden/g2-numeric/{browser.json,native.jsonl,report.json}` 已保存至 `out/.../final-g2-numeric-*.arm64.json*` 并以 `git checkout --` 恢复基线，`git status tests/golden` 干净，`verify-golden.cjs` OK。
- 跨平台编译：`GOOS=windows GOARCH=amd64 go build ./internal/platform/desktopstore ./internal/desktop ./internal/strictjson ./internal/platform/godot` exit 0；`GOOS=linux GOARCH=amd64` 同集合 exit 0（`cross-windows.log`/`cross-linux.log`）。清理同步失败加固后已复跑 `make test-go` exit 0、`go test -race` 三包 exit 0、`make godot-test-macos` 345/411/963 全部 0 失败。Windows CGO 桥未在本机交叉编译/实机运行；godot-go 本地补丁仅接入 macOS 桥构建目标（`godot-bridge-macos`/`godot-bridge-test-macos`），既有 Windows `godot-bridge` 目标未改，升级/Windows 使用时须复查同一 Pinner 风险。
- 压力（`out/.../stage6/stress30/`，每轮独立 `FOLDFLY_SAVE_DIR` 与独立日志，非零退出立即复制 `crash-first-*.log` 并停止；30 轮 playthrough + 30 轮 storage + 30 轮导出 app 启动）：结果见 §6（提交前核对 `summary.log`）。
  - 说明：① 首次压力误在 DMG 构建后的 clean 桥上运行测试脚本，`play30-1` 因测试钩子被正式门禁禁用而 exit=1（`FAIL daily ui clock set`，99 失败）——属测试桥选错而非产品回归；该完整失败日志保留在 `out/.../stress30-misrun-cleanbridge/`（含 `crash-first-play30-1.log`）。② 之后重建测试桥并启动的第二轮压力在完成 4 轮（play/storage/app 各 4 轮全部 exit 0）后因追加清理/同步失败加固而主动停止，日志保留在 `out/.../stress30-aborted-before-clearsync-hardening/`，未跳过或删除。③ 最终压力在完成全部加固、重建测试桥（`make godot-bridge-test-macos`，确认 `injected-%s=1`）与最终 DMG 重建后进行，结果见 §6。

## 4. 本地重建 macOS DMG（v1.3.0，仅本地重建校验，不覆盖安装/发布）
- `build/desktop-macos/FoldFly-macOS-arm64-v1.3.0.dmg`（最终重建）：**52,282,774 B**，SHA-256 **`007eb4b7ec0c2a42ccce71fe106937c235fbaa4e0c9a0ebf51344659aaa6b8dd`**（`final-dmg-app-sha256.txt`；覆盖本阶段前本地同名产物与更早的 `5435962e…` 中间构建，旧 v1.2.0/v1.1.0/阶段 2 包保留）。
- `FoldFly.app`：187 MiB arm64 thin，`CFBundleShortVersionString=1.3`、`CFBundleVersion=1.3.0`、`com.foldfly.game`，ad-hoc 签名（`codesign --verify --deep --strict` 通过，不代表公证）；主二进制 SHA-256 `d648c64771dbe59f54fcb7e4c513ae330b6ff4fa9992b90f66814ab0f9ab87b4`，`FoldFly.pck` SHA-256 `f3f280b2f46139712f6d8e43ba9684d9ca8b3562fbc46061f116cb0cd70409ea`，内嵌 dylib SHA-256 `9e5b7548e59e0da27292f3bf0611ad6d69c3e6f8b954bf40944ac004f691e4bf`（`FOLDFLY_CLEAN_BRIDGE=1`、`injected-%s=0`、`FOLDFLY_GODOTGO_PINNER_PATCH=1`）。
- `hdiutil verify` checksum VALID；只读挂载→复制 `/tmp/foldfly-dmg-verify6/FoldFly.app`：`FOLDFLY_BRIDGE_PROBE=1 --headless --quit-after 3` 连续 3 次 exit 0/0 error（schema 4、dart 14.0056110158086 m/76 样本/digest `aeeef62cbec4abbd`）；普通 `--headless --quit-after 30` 连续 3 次 exit 0/0 error。

## 5. 未完成/边界
- P2 功能迭代（生涯/成就、机库/customplane、自定义、分享）仍保留待做，未添加假按钮。
- 未正式安装 `/Applications`、未做 Developer ID/公证、未发布；真实 GPU 画面/FPS/触控板未经实测；Windows 实机与 Windows CGO 桥未测。
- 本地 godot-go v0.3.75 补丁仅针对已验证的 Pinner 崩溃根因，未升级依赖；升级时须复查上游并更新补丁/校验和。
- 工作树保留既有 `AGENTS.md` 用户未提交改动，未覆盖未暂存。

## 6. 压力、提交与推送
- **最终 30 轮三类压力（`stress30/`）**：2026-12-24T13:05:38Z→13:29:14Z，使用最终加固后的测试 tag 桥与最终 DMG 只读挂载副本导出的 clean 桥 app；**30/30 轮 playthrough + 30/30 轮 storage + 30/30 轮导出 app 启动全部 exit 0**（`summary.log` 90 条 `exit=0`，`done fail=0`，无 `crash-first-*`）。三次压力尝试（clean 桥误跑、加固前主动停止的 4 轮部分、最终 30 轮）日志均保留在 `out/.../stage6/`，未删除或跳过失败记录。
- 最终工作区 `godot/extensions/libfoldfly-darwin-arm64.dylib` 已重建为 clean 桥（`FOLDFLY_CLEAN_BRIDGE=1`、`injected-%s=0`、`FOLDFLY_GODOTGO_PINNER_PATCH=1`）；`make gate-golden` 在压力后再次复跑 exit 0（`final-gate-golden2.log`），`tests/golden` 干净。
- 阶段 6 源码/测试/文档提交：**`703f700deaf67353c0e3e5b763cfd51ab503d157`**（父 `afbed84809b9f63fdc217831fccc6858224d6fa0`），普通推送 `afbed84..703f700 main -> main` 至 `origin`（`https://github.com/hayashishungenn/foldfly.git`，实际公开仓库）；`git ls-remote origin refs/heads/main` 核对为 `703f700deaf67353c0e3e5b763cfd51ab503d157`，未 force，18 个文件 +1292/−116。工作树中 `AGENTS.md` 为用户既有未提交改动，保留未暂存未提交；提交不含 `tests/golden` 改动、`out/`、`build/`、DMG、根目录二进制、真实存档或私密数据，无 `.github/workflows`。本节 SHA 记录提交随后普通推送，最终远端 main 以 `git ls-remote` 为准。
