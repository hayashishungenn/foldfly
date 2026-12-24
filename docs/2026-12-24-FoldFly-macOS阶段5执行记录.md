# 一纸冲天 FoldFly · macOS 阶段 5 执行记录（Helium 审查整改：持久事务、安全回读、恢复 UI、每日校验与钩子隔离）

> 日期：2026-12-24（上海）。依据：`docs/2026-12-24-FoldFly-macOS阶段5-Helium审查整改任务书.md`（含 13:32 底层补审与 14:01 暂停快照复审追加）、两份阶段 4 Helium 报告与 14:00 暂停快照审查报告。
> 基线：main `a9a24b2ef4ec53f7269c93ac1825dc7135c85eec`（业务提交 `b54bfa8`）。本轮在既有未提交断点上继续，未新建分支/worktree、未启用 GitHub Actions、未前台/读屏、未抢其他项目、未改模型/凭据。
> 状态：**P0/P1 整改与本地门禁完成**（持久待确认 marker、重启保守冻结、接受当前主档/恢复已验证备份恢复 UI、安全读盘/字节确认、矛盾状态保守化、每日成绩一致性、测试钩子构建隔离、全门禁与 v1.3.0 DMG）；**cgo/Pinner exit 134 已真实复现并定位到 godot-go `Pinner.Pin(instPtr)`（cgo.Handle 0x33 被装箱进指针栈槽），已加本地补丁并在补丁后构建上完成测试/压力（§3；不把有界压力未复现当作绝对保证）**；**P2 生涯/机库/自定义/分享未做**。阶段 4 仅为有条件通过，本记录不宣称终极验收。

## 1. P0 整改与实测

### 1.1 持久待确认事务 marker（底层补审核心）
- `internal/platform/desktopstore/pending.go`（新增）与 `store.go`：
  - 常量 `PendingName="foldfly_save.pending.json"`、`PendingVersion=1`、`MaxMarkerBytes=64KiB`；marker 含 `version/entriesDigest/rawSha256/createdAt/prevMainSha256/prevBackupSha256`，严格 JSON 解码、摘要必须 64 位小写 hex。
  - **发布前**（临时存档已写入/校验后，备份轮换与主档替换前）原子写 marker：独占临时文件 → 写入 → `fsync` → 回读字节校验 → `marker_verify` → `marker_rename` → 原子替换 → 目录 `fsync`。marker 写失败为发布前失败：清理临时文件、主/备份字节不变、无 marker 残留。
  - 发布前任何失败（备份轮换/归档/替换失败）清理 marker 并回滚主/备份；确认成功（`bytes.Equal(finalRaw, raw)`）后清除 marker 并 `fsync` 目录；marker 清理失败降级为 `unconfirmed` 冻结并保留证据。
  - `Open` 在取得/失去 OS 锁后读取 marker：损坏/符号链接/超大/版本或摘要无效 → `pending` 标记为 `markerCorrupt`，fail-closed 冻结；合法 marker 恢复 `entriesDigest/rawSHA256`（`entries` 为 nil，按摘要+原始字节校验）。
  - `Load` 输出新增 `needs_recovery/frozen/pending_digest/pending_state`（`verified`=主档与待确认字节一致可核对解锁；`needs_decision`=主档不同/损坏需用户选择；`corrupt_marker`），并在通知中明确“写入已冻结，请选择接受经校验的当前主档或恢复已验证备份”。
  - `Recover`：marker 损坏、期望摘要或 `rawSHA256` 缺失/不匹配一律 fail-closed 拒绝解锁；仅 entries 摘要一致且原始字节哈希一致才清除 marker 解锁；清除失败保持冻结。
  - `AcceptCurrent`：显式接受可解析的当前主档；不修改主档/备份字节，把 marker 归档为 `foldfly_save.pending-resolved-<unix>.json` 后解除冻结；主档损坏/不可解析拒绝并保持冻结。
  - `RestoreBackup`：校验备份可解析；先把当前主档原始字节独占归档为 `foldfly_save.conflict-<unix>.json`，再把备份字节经独占临时文件+fsync+原子替换+目录同步恢复到主档并回读字节校验，归档 marker 为 `foldfly_save.pending-restored-<unix>.json`，解除冻结；备份本身不删除不改写。
  - 崩溃窗口覆盖（真实子进程 `os.Exit(99)` 注入，`process_test.go`）：写 marker 前/`marker_write`/`marker_sync`/`marker_verify`/`marker_rename`（无 marker、主/备份不变、重启不冻结）；marker 已装但主档未替换（`publish_rename`：重启冻结 `needs_decision`，`Recover` 拒绝，`AcceptCurrent` 归档 marker 后恢复写入）；主档已替换未回读（`post_publish`：重启冻结 `verified`，`Recover` 校验后解锁）；确认后清 marker 前（`marker_clear`：重启冻结 `verified`，`Recover` 解锁）。另测 marker 写失败各阶段、`marker_clear` 失败、损坏 marker、符号链接 marker、合法但内容不同的外部覆盖后 `RestoreBackup`（冲突主档归档字节一致）与 `AcceptCurrent`（主/备份字节不变、marker 归档）。
- `internal/desktop/session.go` + `cmd/foldflygodot/main.go` + `godot/scripts/main.gd`：
  - `Session.StartPersistFrozen(expectedDigest, message)`：桥在 `SessionNew` 检测到 Store pending 时让新会话直接冻结；`SessionNew` 信封返回 `persistFrozen/needsRecovery/persistence/saveWarning/readOnly`，UI `_init_session` 应用持久化状态。
  - 新动作 `accept_store` / `restore_backup_store`（`SetStoreRecovery` 回调）：成功后用 Store 返回的 `RecoveredEntries` 替换会话内存存储并重新加载历史/草稿，清空 lastFlight/daily/token，回到 home，解除冻结并给出 good 通知；失败保持冻结与原证据。
  - UI 冻结时显示三个明确入口：`核对摘要并解除冻结`（仅严格核对摘要，不重载任意磁盘内容）、`接受当前主档`、`恢复已验证备份`；后两者需二次点击确认（首次仅进入待确认并改按钮文案，不改盘），离开冻结态自动复位。
  - 桥 `persistOutcomeFromRecover` 收紧：仅 `OK && Recovered && 无冻结/恢复/错误 && 期望摘要非空且等于实际摘要 && MainSHA256 非空` 才映射 `recovered`；`OK && !Recovered` 且干净映射 `no_recovery`（不伪装 saved/confirmed）；其余/矛盾/缺摘要缺哈希一律 `unconfirmed` + `NeedsRecovery/Frozen`。`persistOutcomeFromRecoveryChoice` 仅接受 `Accepted/Restored` 且字段完整的结果。
- 测试：Go `process_test.go`/`store_test.go` 新增上述崩溃窗口、外部覆盖二选一、marker 失败/损坏/符号链接测试；`session_test.go` 新增 `TestStartPersistFrozenAndExplicitRecoveryChoices`（干净态 `reload_store` 不冻结、未冻结时 accept/restore 为 no-op 不调回调、失败保持冻结、成功替换存储并恢复写入）；Godot `storage_test.gd` 新增/更新 `_test_post_publish_corruption_bridge`（重启冻结、三个动作、恢复备份、冲突与 marker 归档、恢复后保存）与 `_test_pending_marker_external_accept_bridge`（外部合法覆盖重启冻结、reload 拒绝、accept 接受并保持主/备份字节、归档 marker、后续保存）；`playthrough.gd` 更新 `_test_post_publish_corruption_ui`（重启后 UI 冻结、三按钮可见、二次确认、损坏主档拒绝接受、恢复备份解锁并归档证据、恢复后保存）并新增 `_test_pending_marker_accept_ui`（外部覆盖 UI 接受流程）。

### 1.2 事务语义、安全读盘与并发
- `normalizePersistOutcome`：`saved` 仅在 `OK && Confirmed && !Frozen && !NeedsRecovery && Error==""` 成立，矛盾按已发布/未发布分别降级 `unconfirmed` 冻结或 `failed` 回滚；`failed/read_only` 不再清除已有 `Frozen/NeedsRecovery`；`no_recovery` 必须 `OK && !Recovered && !NeedsRecovery && !Frozen && Error=="" && !Confirmed`，否则降级 `frozen`；未知状态按已发布/冻结/普通分别保守处理并给出原因。
- `reloadStore`：期望摘要独立保存在 `persistExpected`（失败不覆盖实际摘要）；解锁要求期望非空、`recovered/OK/Recovered` 且无冻结/错误、`res.EntriesDigest == expected`、`RecoveredEntries != nil` 且重算摘要等于 expected、会话当前 `StorageSnapshot()` 摘要等于 expected；失败保留期望摘要供后续重试。干净态调用直接返回“无需重新加载核对”，不会冻结。
- `safeRead`：Lstat 拒绝符号链接/非普通/超限 → Unix `O_RDONLY|O_NOFOLLOW|O_CLOEXEC|O_NONBLOCK` 打开 → `f.Stat` + `os.SameFile` 核对同一普通文件与大小 → 限量读取；最终回读、`fillHashes`、`Recover` 备份哈希全部走 safeRead；`read_unix_test.go` 真实 FIFO 测试验证 `openNoFollow` 不阻塞（O_NONBLOCK）且 safeRead 快速拒绝。
- 字节级确认：最终回读 `bytes.Equal(finalRaw, raw)`；`pendingPublish` 记录 `rawSHA256`，`Recover` 同时核对 entries 摘要与原始字节哈希；同 entries 不同元数据/尾随字节/符号链接/16MiB+ 超大文件反例全部 `unconfirmed` 冻结且不追随目标。
- 并发：`Store.mu` 保护 `Save/Recover/Load/Close/SetHook/AcceptCurrent/RestoreBackup`；`go test -race` 通过；`SetHook` 文档明确钩子在持锁下调用、禁止回调 Store 方法。

## 2. P1 整改与实测
- **每日成绩一致性**：`validateDailyRecordFields` 增加 `Landed==true` 与 `DailyScore` 对 `daily.ScoreFor(ForDate(date), Landed, Distance, Duration, Drift)` 的合同一致性校验（容差 `1e-9*max(1,|recomputed|)`，不重算覆盖历史）；新增 `TestDailyRecordTamperMatrixQuarantined`（篡改分数/未着陆/错规则/错风/错事件）与 `TestDailyRecordBoundaryToleranceCrosswindAndLegacyCompat`（容差内有效、容差外隔离、crosswind 篡改隔离、负分/`"NaN"`/`"Inf"`/`1e999` 隔离保留原值、正常旧自由飞行历史兼容、PB 不受影响）。
- **测试钩子正式构建隔离**：`hooks_enabled.go`（`//go:build foldfly_testhooks`，libc `getenv` 门控，`filepath.Join` 拼接）与 `hooks_disabled.go`（默认构建恒拒绝，含 ASCII 标记 `FOLDFLY_CLEAN_BRIDGE`）；`Makefile` 新增 `godot-bridge-test-macos`，`godot-bridge-macos` 构建后断言 clean 桥不含 `injected-%s` 且含 `FOLDFLY_CLEAN_BRIDGE`，测试桥断言含 `injected-%s`；`godot-export-macos` 依赖 clean 重建并再次断言拒绝测试钩子桥；`godot-storage-test-macos`/`godot-playthrough-macos` 依赖测试桥。导出 app 内 `Contents/Frameworks/libfoldfly-darwin-arm64.dylib` 实测 `FOLDFLY_CLEAN_BRIDGE=1`、`injected-%s=0`。

## 3. 崩溃 P0（cgo/Pinner exit 134）根因、补丁与压力证据
### 3.1 根因（真实复现栈 + 依赖源码核对）
- **预补丁最终构建压力在 30 轮阶段第 14 轮复现崩溃**（`play30 14 exit=134 2026-12-24T10:46:23Z`），完整栈首次被保留：`out/.../stress-final/crash-first-play30-14.log`（同内容副本 `crash-before-patch-play30-14.log`），不再覆盖。
- 栈关键帧：`runtime.adjustpointers` → `throw("invalid pointer found on stack")`；`runtime: bad pointer in frame runtime.(*Pinner).Pin at 0x...: 0x33`；`runtime.setPinned(0x33, 0x1)`；`runtime.(*Pinner).Pin(0x..., {0x11cf6c450, 0x33})`；调用方 `github.com/godot-go/godot-go@v0.3.75/pkg/core/method_bind_callback.go:48`（`pinner.Pin(instPtr)`）← `_cgoexp_..._GoCallback_MethodBindMethodCall` ← `runtime.cgocallbackg`。
- 依赖源码核对：
  - `pkg/builtin/wrapped_gdclass.go:72/125`：`instHandle := cgo.NewHandle(inst)`，随后把该 handle 直接作为 `GDExtensionClassInstancePtr` 传给 `CallFunc_GDExtensionInterfaceObjectSetInstance/SetInstanceBinding`；cgo.Handle 是小整数（本崩溃为 0x33=51）。
  - `pkg/core/method_bind_callback.go:46-48`：Godot 回调以 `instPtr` 传回该 handle，godot-go 执行 `pinner.Pin(instPtr)`；`instPtr` 被装箱为 `any`（interface data=0x33）进入指针栈槽。
  - Go 1.27.5 `runtime/stack.go:adjustpointers`：栈复制/收缩时对指针槽 `0 < p < minLegalPointer` 抛 `invalid pointer found on stack`；`pinner.go:setPinned` 对非 Go 指针本应忽略，但该小整数已进入指针栈槽，栈收缩扫描先触发致命错误。
- **修复**：新增本地补丁 `third_party/godot-go-patch/method_bind_callback.go.txt`（基于 v0.3.75 原文件仅移除第 48 行对 `instPtr` 的 `pinner.Pin`，加入 `FOLDFLY_GODOTGO_PINNER_PATCH` 标记与说明；`instPtr` 在该调用中不保留到 C 侧，`Pin` 对非 Go 指针本来就是 no-op）；`scripts/prepare-godot-go-patched.sh` 把模块缓存中的 v0.3.75 复制到临时目录并覆盖补丁文件，生成 `build/go.work`（`replace github.com/godot-go/godot-go v0.3.75 => <tmp>`，不污染仓库、避免 Go overlay 禁止替换 GOMODCACHE 的限制）；`Makefile` 的 `godot-bridge-macos`/`godot-bridge-test-macos` 以 `GOWORK=build/go.work` 构建并断言二进制含补丁标记（同时保留 clean/test hooks 标记断言）。
### 3.2 补丁后验证
- 补丁后重新构建 clean/test 桥并复跑：`make test-go` exit 0、`make godot-test-macos` 345/377/963 全部 0 失败、v1.3.0 DMG 重新构建并完成哈希/签名/hdiutil/挂载复制/probe×3/run×3 校验（§4）。
- 补丁后最终构建有界压力（`out/.../stress-patched/`，每轮独立 `FOLDFLY_SAVE_DIR` 与独立日志，非零退出立即复制 `crash-first-*.log` 并停止；2026-12-24T11:05:55Z→11:35:26Z）：**10/10 轮 playthrough + 10/10 轮 storage + 10/10 轮导出 app 启动全部 exit 0，随后 30/30 轮 playthrough + 30/30 轮 storage + 30/30 轮导出 app 启动全部 exit 0**（`summary.log` 120 条 `exit=0`、`done fail=0`、无 `crash-first-*`）。运行环境 Go `go1.27.5 darwin/arm64`，Godot `4.8.stable.official.6b1d9928d`；playthrough/storage 用测试 tag 桥（含补丁），导出 app 用 clean 桥（含补丁，来自 v1.3.0 DMG 只读挂载副本）。
- 说明：以上为真实复现 + 直接栈/源码证据下的修复与有界压力验证；不把“未复现”当作无风险终极保证，后续仍保留每轮独立崩溃日志。

## 4. 本地门禁与版本化 DMG（2026-12-24 18:2x CST）
- `make test-go` exit 0（补丁后复跑 `test-go-patched.log`；此前 `test-go-marker.log`，均 fmtcheck/vet/全包 `-count=1`）；`go test -race ./internal/platform/desktopstore ./internal/desktop -count=1` exit 0（`race-marker.log`，12.2s / 4.9s）。
- `make godot-test-macos` exit 0（补丁后复跑 `godot-test-patched.log`）：桥合约 **345 断言 0 失败**；存储/桥 **377 断言 0 失败**；场景 UI **963 断言 0 失败**。
- `make gate-golden` exit 0（verify-golden 32 文件/56700 点；verify-v7 3 文件 v7/f6）；`npm test` 62 文件 561 通过；`calibrate-go` 6/6；`flight3d-validation` 14/14；`build-wasm`/`build-app` exit 0；`numprobe`/`golden-probe` exit 0；`e2e-g2` 3 passed；`e2e-g11` 67 passed。门禁生成的跟踪文件（`tests/golden/g2-numeric/{browser.json,native.jsonl,report.json}`）已保存到 `out/.../final-g2-numeric-*.arm64.json*` 并以 `git checkout --` 恢复基线，`git status tests/golden` 干净，`verify-golden.cjs` OK。
- 版本化 DMG（最终源码重建，clean 桥）：
  - `build/desktop-macos/FoldFly-macOS-arm64-v1.3.0.dmg`（补丁后最终重建）：**52,278,571 B**，SHA-256 **`7414b0bc5e89c5a5e33cbe6e56601469764b5c907e865ce2e83f2749df6bb58b`**（`final-dmg-app-sha256.txt`；补丁前首次构建 52,276,432 B / `b65be54b…` 已被覆盖，以最终值为准）。
  - `FoldFly.app`：187 MiB arm64 thin，`CFBundleShortVersionString=1.3`、`CFBundleVersion=1.3.0`、`com.foldfly.game`，ad-hoc 签名（`codesign --verify --deep --strict` 通过，不代表公证）；主二进制 SHA-256 `61f675c8b786ccf963340dc4a9167b5d88c9dcdee60fdec7a3ba63b326f935fb`，`FoldFly.pck` SHA-256 `7e684423cd65609539af3362e2ae4e19151283c52fa8cec74ba800ee19ba891f`，内嵌 dylib SHA-256 `cad15d4a72bac78336d752c302fafb4225fb900be8ccbafba03e42bac511d886`（clean 标记=1、injected=0、pinner 补丁标记=1）。
  - `hdiutil verify` checksum VALID；只读挂载→复制 `/tmp/foldfly-dmg-verify5/FoldFly.app`：`FOLDFLY_BRIDGE_PROBE=1 --headless --quit-after 3` 连续 3 次 exit 0/0 error（schema 4、dart 14.0056110158086 m/76 样本/digest `aeeef62cbec4abbd`）；普通 `--headless --quit-after 30` 连续 3 次 exit 0/0 error。工作区最终 `godot/extensions/libfoldfly-darwin-arm64.dylib` 已重建为 clean 桥（`FOLDFLY_CLEAN_BRIDGE=1`、`injected-%s=0`、`FOLDFLY_GODOTGO_PINNER_PATCH=1`）。
  - 保留阶段 4 `v1.2.0`（52,270,745 B）、阶段 3 `v1.1.0`（52,203,905 B）与阶段 2 包未被覆盖。

## 5. 未完成项
- **P0 崩溃**：已真实复现并依据完整栈与 godot-go 源码定位（cgo.Handle 0x33 被 `Pinner.Pin(instPtr)` 装箱进指针栈槽触发 Go 1.27.5 栈扫描致命错），已用本地 godot-go 补丁移除无效 pin 并重建/复测；仍保留为已知依赖补丁项（升级 godot-go 时须复查上游是否修复，且补丁只覆盖 macOS 桥构建目标）。
- **P2 未做**：生涯/成就、机库（hangar/customplane）、自定义、分享原生 UI 未接入（未放假按钮）。
- 未做正式 `/Applications` 安装、Developer ID/公证、真实 GPU 画面/FPS/触控板实测、Windows 实机验证（仅交叉编译/Go 测试）。
- 残余平台数值差异（hypot 2 ULP/8.88e-16、pow 1 ULP）未放宽门禁；未改冻结 golden。
- 其他次要：`entriesDigest` 对非法 UTF-8 的 Go JSON 替换风险（strictjson 已拒非法 UTF-8 输入，仍可后续改为字节级规范摘要）；`dir_sync + verify_final` 复合失败用例可再补；`store_integration_test.go` 仍复制桥映射逻辑（已补 default/no_recovery 对齐，未抽公共包）。

## 6. 证据索引（`out/mac-development/2026-12-24-stage5/`）
- `test-go-marker.log`、`race-marker.log`、`godot-test-marker.log`、`final-gate-golden.log`、`final-npm-test.log`、`final-calibrate-go.log`、`final-flight3d.log`、`final-build-wasm.log`、`final-build-app.log`、`final-numprobe.log`、`final-golden-probe.log`、`final-e2e-g2.log`、`final-e2e-g11.log`、`final-g2-numeric-*.arm64.json*`。
- `final-godot-dmg-macos.log`、`final-dmg-app-sha256.txt`、`final-hdiutil-verify.log`、`final-dmg-mount.log`、`final-dmg-probe-{1,2,3}.log`、`final-dmg-run-{1,2,3}.log`。
- `stress-final/`：补丁前最终构建压力（10 轮三项全过；30 轮 play30-14 exit=134 崩溃，完整栈 `crash-first-play30-14.log` 与副本 `crash-before-patch-play30-14.log`）；`stress-patched/`：补丁后最终构建压力 10→30 轮三项 120/120 exit 0（`summary.log` 与每轮独立日志）；`bridge-clean-build.log`/`bridge-test-build.log`、`pinner-repro.log`（简化普通 goroutine 复现未触发，仅记录）。

## 7. 提交与推送
- 阶段 5 源码/测试/文档/DMG 版本提交：**`892cbc8bcda617e9db8ade586022abe37a3fe0e7`**（父 `a9a24b2ef4ec53f7269c93ac1825dc7135c85eec`），普通推送 `a9a24b2..892cbc8 main -> main` 至 `origin`（`https://github.com/hayashishungenn/foldfly.git`，实际公开仓库）；`git ls-remote origin refs/heads/main` 核对为 `892cbc8bcda617e9db8ade586022abe37a3fe0e7`，未 force。29 个文件，+3720/−204。
- 工作树中 `AGENTS.md` 为用户既有未提交改动（非本轮），保留未暂存、未提交；仓库无 `.github/workflows`；提交不含 `tests/golden` 改动（门禁生成文件已另存 `out/.../final-g2-numeric-*.arm64.json*` 并恢复基线）、`out/`、`build/`、DMG、根目录 `foldflygodot` 二进制、日志、真实存档或私密数据。
- 本节 SHA 记录提交随后普通推送，最终远端 main 以 `git ls-remote` 为准。
