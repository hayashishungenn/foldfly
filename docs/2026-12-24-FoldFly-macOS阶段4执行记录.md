# 一纸冲天 FoldFly · macOS 阶段 4 执行记录（事务发布真相修复 + 每日挑战/PB 闭环）

> 日期：2026-12-24（上海）。任务书：`docs/2026-12-24-FoldFly-macOS阶段4-事务修复与玩法闭环任务书.md`；基线 main `701099194697fa0caea0ddad1ec10b84de47a68b`。
> 执行：Mac 本机 main 原地、后台 CLI、无前台/读屏、未启动额外 Agent、未启用 GitHub Actions、未改模型/凭据（claude-mem 未登录按提示忽略）。14:00 峰时前完成本地门禁并停在提交推送后的安全断点。
> 结论：**P0 完成**（结构化持久化真相跨 Store→Session→桥→UI，含实际故障注入、真实磁盘字节/哈希/备份对比与回滚）；**P1 完成**（真实每日挑战与 PB 完整路径：主菜单→挑战卡→选纸→折纸→发射台锁定风场→试飞→结算成绩/最佳→返回/隔日刷新，Go 权威算法 + 确定性时钟测试）；**P2 未做**（生涯/机库/自定义/分享仅存在 Go 包，未接 UI，未放假按钮；正式安装与公证未做）。工作树中用户原有 `AGENTS.md` 改动未暂存、未提交。

## 1. P0：发布后回读异常的真实一致性

### 1.1 根因（主管复查确认）
- `Store.Save` 能返回 `Published=true, MainChanged=true, OK=false`（发布后 `verify_final` 回读失败），但桥 `persistEntries` 把所有 `!OK` 压成 `error`，`Session.Act` 见 `error` 即回滚整个内存快照并声称“操作已回滚”。结果：**内存旧、磁盘新、提示错误**，下一次动作可能覆盖新主档或重复结算。
- 修复不是改文案：新增结构化持久化结果贯穿四层。

### 1.2 实现
- **`internal/platform/desktopstore/store.go`**
  - `SaveResult` 增加 `status`（`saved` / `failed` / `read_only` / `unconfirmed` / `frozen`）、`confirmed`、`needs_recovery`、`frozen`、`entries_digest`；保留 `ok/published/main_changed/warning/error/main_sha256/backup_sha256`.
  - 提交结果分类：
    - 发布前任何失败（含只读锁缺失、校验临时文件、备份轮换、`publish_rename`、磁盘满/权限）：`status=failed`，`published=false`，主/备份保持原字节；
    - 发布后 `dir_sync` 失败但回读确认成功：`status=saved, ok=true, published=true, confirmed=true, warning=…`（采用新状态并提示持久性警告）；
    - 发布后 `verify_final` hook 失败、真实回读失败/解析失败/entries 不一致（新增 `post_publish` 测试钩子可在发布后真实改写/破坏主档以复现真实回读异常）：`status=unconfirmed, ok=false, published=true, main_changed=true, confirmed=false, needs_recovery=true, frozen=true`，记录 `pendingPublish{entries, digest}`，填充真实主/备份哈希与期望摘要；
    - 存在 `pendingPublish` 时再次 `Save`（含直接 `store_save`）：不触碰任何文件，返回 `status=frozen, frozen=true, needs_recovery=true` 与期望摘要。
  - 新增 `Recover()`/`store_recover` 路径：只读重载主档 → 严格解析 → 计算 entries 摘要与 `pending` 对比 → 仅当摘要与 entries 完全一致才清空 `pending` 返回 `ok=true, recovered=true, needs_recovery=false, frozen=false`；读取/解析失败或摘要不一致则保持冻结，保留主档、备份与旧损坏归档字节，不写任何文件。
- **`internal/desktop/session.go` + 新增 `daily.go`**
  - `PersistOutcome`（status/ok/published/main_changed/confirmed/needs_recovery/frozen/recovered/warning/notice/error/哈希/摘要）与 `PersistFunc`/`RecoverFunc`；`SetPersist(save, recover)`。
  - `Act` 事务：`failed/read_only/frozen` → 完整恢复快照（状态、内存存储、token、history、draft、daily 运行含 Result 深拷贝）；`saved` → 采用状态并保留 warning；`unconfirmed` → **采用已应用状态**（含结算/历史/草稿）、置 `persistFrozen=true`、携带结构化结果，返回成功但 `saved=false`，不自动重试、不回滚成旧内存。
  - 冻结期间任何 dirty 动作在写入前被拒（错误含“已冻结/已回滚”，`persistence.status=frozen` 带期望摘要），回调不再触发、状态完整回滚；非 dirty 动作（导航、replay_last 重发权威样本）允许并持续广播冻结状态。
  - 新增动作 `reload_store`：调用 `recoverFn`；摘要一致 → 解除冻结、通知“已重新加载主存档并核对摘要一致，写入已恢复”；不一致/读失败 → 保持冻结并返回错误+结构化 persistence。`clone()` 深拷贝 `daily` 运行，修复了回滚时 daily result 泄漏的事务缺陷（新增测试捕获）。
- **`cmd/foldflygodot/main.go`**
  - `persistEntries` 原样映射 `SaveResult → desktop.PersistOutcome`；新增 `recoverEntries` 映射 `Recover()`。
  - `sessionEnvelope` 增加 `persistence`、`persistFrozen`、`needsRecovery`；成功信封 `saved` 仅在 `status=saved && confirmed` 时为真，`saveWarning` 仅作人类文本；失败信封保留旧 `ok=false/invalidated=true` 兼容形状并附 `persistence/persistFrozen/needsRecovery`。`reload_store` 成功时保留 `ActiveFlightID`，UI 可重新进入回放。
  - 测试专用 `store_set_fault(stage)`（仅 `FOLDFLY_ALLOW_FAULT_INJECTION=1`，经 libc `getenv` 检查，测试进程内 `OS.set_environment` 可见）；未启用时拒绝。
- **`godot/scripts/main.gd`**
  - `_apply_persistence` 分支处理 `saved/unconfirmed/frozen/recovered/failed/read_only`，不再按 error 字符串判断；顶栏 `FrozenBadge`“写入冻结”、底部 `ReloadStoreButton`“重新加载并核对存档”（仅冻结时显示）、`_on_reload_store` → `reload_store`。
  - 冻结时错误/未确认状态明确显示；`persist_frozen/persistence/reload_button_visible/frozen_badge_visible` 进入调试快照供测试断言。
- **兼容性**：桥 schema 保持 4，无现有字段改名；新增信封字段可选；旧 Go/WASM 合同不变；无新 schema 升版。

### 1.3 故障注入实测（新增回归，证据 `out/mac-development/2026-12-24-stage4/`）
- Go Store (`store_test.go`)：
  - `TestConfirmedDurabilityWarningIsSaved`：`dir_sync` → saved+confirmed+warning，主档真实更新，后续保存可轮换。
  - `TestVerifyFinalUnconfirmedFreezesAndRecovers`：`verify_final` → unconfirmed，真实磁盘主档已是 v2、备份=v1；二次保存 frozen 且主/备份字节与临时文件零变化；`Recover()` 清除冻结；再保存 v3，备份变 v2。
  - `TestRealReadBackCorruptionStaysFrozenAndPreservesEvidence`：`post_publish` 钩子把主档真实改成损坏字节 → Save 真实回读失败 unconfirmed 并给出实际磁盘哈希；Recover 失败保持冻结；二次保存被拒；关闭并重开 Store（模拟重启）`Load()` 回退一代备份并提示“从备份恢复”，损坏主档与备份字节未改。
  - `TestReadBackMismatchAndDigestRecovery`：发布后外部写入合法但不同的文档 → entries 不一致 unconfirmed；Recover 报错并列出期望/实际摘要，冻结保持；恢复成匹配摘要后解锁并可继续保存。
- Go Desktop (`session_test.go` 新增 + 既有)：
  - `TestUnconfirmedPersistFreezesAndRecoversWithDigest`：未确认 settle 采用 result+history 恰好 1 条；重复 settle 失败不重复；冻结下新飞行 settle 被拒且完整回滚、persist 回调不增加；非 dirty 动作保留冻结状态；`reload_store` 摘要不匹配失败保冻结；匹配后解锁、历史仍 1 条，`clear_history` 保存一次且快照一致。
  - `TestConfirmedSaveDurabilityWarningAdoptsState`、`TestUnconfirmedFoldAdoptsCursorAndFreezes`、既有 `TestTransactionRollbackWithPersistFailure` 全部通过。
- Godot 存储/桥 (`storage_test.gd` 155→**318 断言**)：真实 Open 故障门禁；`dir_sync`（saved+confirmed+warning）；`verify_final` settle 后检查真实磁盘主档含 1 条已发布历史、备份=结算前主档哈希、返回值哈希与磁盘一致；`store_save` 冻结拒绝且磁盘不变；冻结下 replay_last 保留权威样本与状态；第二次飞行 settle 冻结拒绝并回滚（`session_storage` 仍 1 条）；把主档改成合法不同 JSON 后 `reload_store` 拒绝、保持冻结、篡改证据与备份哈希不变；恢复真实发布字节后 `reload_store` 解锁；随后 replay+settle 成功保存 2 条唯一 ID，备份轮换为未确认主档；重复 settle 不写；关闭重开 Store+Session 读取 2 条唯一记录、冻结的 `x` 键从未落盘；旧版/损坏历史保留不受影响。
- Godot UI (`playthrough.gd` 778→**920 断言**)：以上路径用真实按钮/提示/徽章/重载按钮完成（跳过按钮触发未确认结算 → 结果页显示 1 条 + 写入冻结徽章 + 提示 + 重载按钮；再次 PlayAgain/Throw/Skip 冻结错误并清除本地回放；篡改主档后点重载失败、恢复字节后点重载成功；ReplayButton 重新读取权威样本并结算成 2 条；重启主场景后历史 2 条唯一；`save_count` 未增加）。

## 2. P1：每日挑战与个人纪录（PB）

### 2.1 权威逻辑审查
- `internal/game/daily/daily.go`：`ForDate` 纯函数（UTC 日期 + 规则版本 → FNV-1a seed → `winds.GenerateRoundWinds` 第一轮风 → dayOfYear%3 轮换 distance/duration/accuracy；accuracy `TargetLine=8+seed%17`，2026 年实测 2026-12-24 duration/2026-12-25 accuracy(22)/2026-12-26 distance）。`BestKey`=`foldfly-daily-best-YYYY-MM-DD`（不改键、不迁移旧数据）；`ScoreFor`（accuracy 用 `accuracy.Miss(distance, drift, target)` 越小越好、距离/滞空越大越好、非着陆 `ErrNotLanded`、有限值校验）；`DecideBest` 四位小数、缺失/损坏替换、并列不覆盖、零成绩合法保存 `0.0000`。
- `internal/game/challenge`：历史里程碑/世界纪录（88.31/98.43 m，29.2/31.2 s）与 Web `src/game/challenge.ts` 一致；`internal/game/winds` 与 Web `src/game/winds.ts` Mulberry32 同种子结果一致（Node 参考值写入 Go 测试）。
- 前端不计算任何 seed、风场、目标、得分或纪录：全部由 Go 输出 `dailyOffer`/`dailyRun`/`dailyResult` 及显示字符串。

### 2.2 实现
- **`internal/desktop/daily.go` + `session.go`**
  - 状态：`DailyOfferView`（今日 UTC 挑战：date/event/eventName/rulesVersion/seed/风头风侧/windText/目标线/里程碑参考/targetText/ruleText/unit/lowerBetter/今日最佳或损坏状态）、`DailyRunView`（开始挑战时冻结的同一结构 + startedAt/flightId/flightPending/result）。
  - 动作：`open_daily`（按会话时钟重算今日卡片、放弃未结算每日运行与旧冻结、清风场回自由飞行；不写纪录）、`start_daily{planeId}`（仅在 daily 屏；冻结日期/规则/事件/seed/风/目标/单位，重置折纸/trim/draft/投掷参数为 20°/15 m/s，进入选纸）。
  - 冻结约束：`set_throw` 拒绝修改风/侧风（错误含“每日挑战风场已冻结”）；`throw` 强制使用冻结风场并绑定 `daily.FlightID`；`play_again`/`cancel_flight`/`back_to_fold` 保留冻结运行；`back_home`/`open_history`/`open_plane` 退出每日并清风场。
  - 结算 `settle`：仅绑定当前冻结 `FlightID` 的未结算飞行计分。未着陆/无效成绩 → 不写历史、不写 PB、结果 `scored=false`；有效成绩 → 在同一 `Act` 事务内只调用一次 persist：更新 PB 键（仅更优或原值损坏/缺失时）+ 追加带 `dailyDate/dailyEvent/dailyRulesVersion/dailyScore/dailyNewBest` 标记的历史 v2 记录（仍受 20 条上限）；失败则整笔回滚。`replay_last`、历史 `replay_history`（`Settled=true`）、重复 `settle`、`cancel_flight`、未着陆均不写纪录。
  - 损坏每日最佳：`open_daily` 只读展示 `bestCorrupt/bestCorruptRaw` 且不改文件；有效成绩替换前把原值逐字节另存到 `foldfly-daily-best-<date>.corrupt`（占用则 `.corrupt.1`…，绝不覆盖旧归档），结果消息与 UI 明示归档键。
  - 历史校验：`validateDailyRecordFields` 校验日期/事件/规则版本/风场与 `ForDate` 一致、成绩有限非负；篡改的每日历史进入既有 `quarantinedRecords` 保留原始 JSON，不参与历史/回放/计分。
  - 跨 UTC 午夜：结算仍使用 `start_daily` 冻结的 `Challenge.Date`/事件/风场/目标，写开始日期 PB 键；之后 `open_daily` 以会话时钟显示新一天卡片与独立最佳。
  - 测试钩子：桥新增 `session_set_clock(rfc3339)`（仅 `FOLDFLY_ALLOW_FAULT_INJECTION=1`；空串恢复真实 UTC）；会话既有 `SetClock`。
- **`godot/scripts/main.gd`**
  - 主菜单新增每日挑战入口卡（`DailyEntryCard`/`DailyEntryLabel`/`DailyChallengeButton`），显示 UTC 日期、项目、目标参考、风场、今日最佳与损坏提示。
  - 新 `daily` 面板：`DailyDateLabel`（UTC 日期/规则/seed）、`DailyEventLabel`、`DailyRuleLabel`、`DailyTargetLabel`、`DailyWindLabel`、`DailyBestLabel`、`DailyCorruptLabel`、冻结说明、`DailyRefreshButton`“刷新今日”、7 个 `DailyPlaneButton_<id>` 开始按钮（3 列网格，960×620 通过布局检查）。
  - 选纸页标题与返回按钮在每日模式改为“每日挑战 · 选纸”“← 返回挑战卡”（返回卡片不写纪录）；发射台 WindSlider/CrosswindSlider `editable=false` 并显示“每日挑战 · 事件 · 风场已冻结…”提示，程序性改值会被 Go 拒绝并回弹；结果页 `ResultDailyBox` 显示本次成绩/项目/是否新最佳、今日最佳、冻结日期/规则/事件/风场及损坏归档键，隐藏游离挑战的通用里程碑行，显示 `BackToDailyButton`“返回挑战卡”；`PlayAgainButton` 保留同一冻结挑战；历史列表每日记录加“每日挑战 <日期>”前缀。
- **版本**：macOS 导出 1.2 / 1.2.0（bundle id 不变 `com.foldfly.game`）；`make godot-dmg-macos` 输出版本化 `FoldFly-macOS-arm64-v1.2.0.dmg`，阶段 3 `v1.1.0` 与更早包保留。

### 2.3 测试与实测
- Go 新回归 `TestDaily*`（15 项子/主测试全部 PASS，`final-new-regressions.log`）：
  - 跨午夜冻结/评分/隔日切换/风场拒绝；三事件（2026-12-26 距离、2026-12-25 落点精度、2026-12-24 滞空）首投设最佳、更差更新历史但不改 PB、更优更新 PB+历史且一次持久化调用；零成绩与并列合同；三处损坏归档（保留旧 `.corrupt` 与原始坏值到 `.corrupt.1`）；未着陆/取消/回放/重复 settle 不写；自由飞行不写每日键；持久化失败整笔回滚 + 重试一次；篡改每日历史隔离并跨保存保留原值；Go seed/风场与 Web Mulberry32 参考值一致。
- Godot 存储/桥 `_test_daily_challenge_bridge`（含在 318 断言中）：真实 Store/Session 注入时钟 2026-12-26/25/24/31 与 2027-01-01；距离 22.3245→13.5078（不更新）→26.4596（更新），备份轮换与重复结算零写入；损坏 PB 归档 `.corrupt.1`；精度 2.4178→10.1932（不更新）→1.1624（更新）；滞空旧键 `2.0000` 保留并读取 → 真实 `chmod 500` 写失败 rollback（磁盘 SHA 不变、无半写入 PB、历史仍 6 条）→ 重试保存 3.0445 s 并历史 7 条 → 更差 2.7551 s 不更新 → 更优 3.9326 s 更新；12-31 23:59:50 开始、取消一次飞行零写入、00:00:10 结算仍记 `2026-12-31` 且不写 `2027-01-01` 键；`open_daily` 切到 2027-01-01 duration 卡片并保留旧键；重开 Store/Session 加载 10 条每日历史与全部 PB/损坏归档。
- Godot UI `_test_daily_ui`（含在 920 断言中）：主菜单入口文案→挑战卡各字段→960×620 布局→选机型→折纸→发射台滑杆锁定/回弹→真实飞行→结算页成绩 22.3245 m/新最佳/最佳纪录/元信息/返回卡按钮→PlayAgain 13.5078 m 未超过最佳→重启场景历史 2 条与 PB 持久→注入 2026-12-25 点刷新切到落点精度赛（目标线 22 m、风 2.0/-2.0、新日暂无纪录、旧日键保留）→选第二机型后返回挑战卡不写纪录→返回机库入口显示新日。
- 交叉门禁：`make gate-golden` 0（verify-golden 32 文件/56700 点；verify-v7 3 文件 v7/f6）；冻结基线未提交改动，`make numprobe`/`make golden-probe`/`e2e-g2` 产生的跟踪生成文件已保存到 `out/.../final-g2-numeric-*.arm64.json*` 并以 `git checkout --` 恢复基线（本轮 tanh jsVsNative maxUlp=2、maxAbsDiff=2.22e-16；hypot 2 ULP/8.88e-16；pow 1 ULP；native↔wasm tanh/pow 0 ULP，未改冻结值）；`npm test` 62 文件 561 通过；`make test-go` 31 包 ok（含 fmtcheck/vet）；`calibrate-go` 6/6；`flight3d-validation` 14/14；`build-wasm`/`build-app` 0；`e2e-g2` 3 passed；`e2e-g11` 67 passed；`make godot-test-macos` 桥 345 / 存储 318 / 场景 920 全部 0 失败；100 轮实测 `elapsed_ms=10222 history=20 save_bytes=651152`。

## 3. P2 状态（明确未完成）
- 未接原生 UI：生涯（career/achievements）、机库（hangar/customplane）、自定义、分享（share）；仅 Go 包存在，未放假按钮、未声称完成。
- 未做正式安装到 `/Applications` 或 `~/Applications`（按任务书本轮仅构建保留安装包，可见交互/安装留待授权阶段）；未做 Developer ID/公证（ad-hoc）；真实 GPU 画面/FPS/触控板未验证（无头 dummy 渲染）；Windows LockFileEx 未实机验证。
- 阶段 4 观察 1 次无头 playthrough 中 Go 运行时 `fatal error: invalid pointer found on stack`（`runtime.(*Pinner).Pin`，exit 134，cgo 跨边界瞬时异常）；该次输出随后被复跑日志覆盖未单独留存；同一二进制之后连续完整通过（含 `make godot-test-macos` 与导出应用 6 次运行），根因未定位，列为待排查风险。
- 残留偏差：arm64 `math.Hypot` 2 ULP（8.88e-16）与 `Pow` 1 ULP 属平台汇编末位差异，远低于非记录平台 1e-8 字段门禁；未放宽/重拟合。

## 4. 版本化 DMG（最终源码重建）
- `build/desktop-macos/FoldFly-macOS-arm64-v1.2.0.dmg`：**52,270,745 B**，SHA-256 **`bfb1cd574e7dfe2e0e6225f0f374e06489eb218ce9d45cc1d3626c60d938c04f`**（最终重建，`final-dmg-app-sha256.txt`；此前一次构建 52,270,724 B / `522f03b6…` 被本次覆盖，以最终值为准）。
- `FoldFly.app`：171 MiB arm64 thin，`CFBundleShortVersionString=1.2`、`CFBundleVersion=1.2.0`、`com.foldfly.game`，ad-hoc 签名（`codesign --verify --deep --strict` 通过，不代表公证）；主二进制 SHA-256 `71ce33b2e6311cea556a8778716cad9bd3c4a3c9d2ba124283344d15b27df0b7`，`FoldFly.pck` SHA-256 `936a6b1d4b0017a19277e7057ba53e3647fa7dd14b52e6dedff0aadbc2facdc8`。
- `hdiutil verify` checksum VALID；只读挂载→复制 `/tmp/foldfly-dmg-verify4/FoldFly.app`：`FOLDFLY_BRIDGE_PROBE=1 --headless --quit-after 3` 连续 3 次 exit 0/0 error（schema 4、foldfly-bridge/v7、dart 14.0056110158086 m/76 样本/digest `aeeef62cbec4abbd`）；普通 `--headless --quit-after 30` 连续 3 次 exit 0/0 error。
- 保留阶段 3 `FoldFly-macOS-arm64-v1.1.0.dmg`（52,203,905 B，08:56）与阶段 2 `FoldFly-macOS-arm64.dmg`（52,036,123 B）未被覆盖。

## 5. 源码文件与证据索引
- 主要源码：`internal/platform/desktopstore/store.go`、`internal/desktop/session.go`、`internal/desktop/daily.go`、`cmd/foldflygodot/main.go`、`godot/scripts/main.gd`、`godot/README.md`、`godot/export_presets.cfg`、`Makefile`；测试：`internal/platform/desktopstore/store_test.go`、`internal/desktop/session_test.go`、`internal/desktop/daily_test.go`、`godot/tests/storage_test.gd`、`godot/tests/playthrough.gd`。
- 证据目录 `out/mac-development/2026-12-24-stage4/`：`final-godot-test-macos.log`（345/318/920）、`final-test-go.log`、`final-p0-go-gate.log`、`final-new-regressions.log`、`final-gate-golden.log`、`final-npm-test.log`、`final-calibrate-go.log`、`final-flight3d.log`、`final-build-wasm.log`、`final-build-app.log`、`final-numprobe.log`、`final-golden-probe.log`、`final-e2e-g2.log`、`final-e2e-g11.log`、`final-g2-numeric-*.arm64.json*`、`final-godot-dmg-macos.log`、`final-dmg-app-sha256.txt`、`final-hdiutil-verify.log`、`final-dmg-mount.log`、`final-dmg-probe-{1,2,3}.log`、`final-dmg-run-{1,2,3}.log`。

## 6. 提交与推送
- 源码/测试/文档/DMG 版本提交：**`b54bfa8582621b9f02d8761c0037b92ca0c81c09`**（父 `701099194697fa0caea0ddad1ec10b84de47a68b`），普通推送 `7010991..b54bfa8 main -> main` 至 `origin`（`https://github.com/hayashishungenn/foldfly.git`，实际公开仓库）；`git ls-remote origin refs/heads/main` 核对为 `b54bfa8582621b9f02d8761c0037b92ca0c81c09`，未 force。
- 工作树中 `AGENTS.md` 为用户既有未提交改动（非本轮），保留未暂存、未提交。
- 提交不含 `tests/golden` 改动（门禁生成的跟踪文件已另存 `out/.../final-g2-numeric-*.arm64.json*` 并恢复基线）、无 `out/`/`build/`/DMG/根目录 `foldflygodot` 二进制/日志/真实存档/私密数据，仓库无 `.github/workflows`。
- 本节 SHA 记录提交随后普通推送，最终远端 main 以 `git ls-remote` 为准。
