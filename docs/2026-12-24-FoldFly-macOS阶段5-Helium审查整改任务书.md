# 一纸冲天 macOS 阶段5：Helium Medium 独立审查整改

基线：`a9a24b2`，业务提交 `b54bfa8`；原阶段4报告与 `2026-12-24-FoldFly-阶段4-Helium-Medium审查报告.md` 为依据。阶段4已普通推送 main，现 DMG 1.2.0 52,270,745 bytes，SHA256 bfb1cd574e7dfe2e0e6225f0f374e06489eb218ce9d45cc1d3626c60d938c04f；根独立实查本地哈希、远端 SHA、920/0 场景日志及 hdiutil VALID。**不是无风险终极版**：阶段4报告记载 Go cgo/Pinner 致命崩溃一次且原日志覆盖；Helium 提出事务语义和每日成绩契约缺口。底层 Store 独立补审另有报告，收到后优先吸收。

## P0：cgo/GDExtension 致命崩溃及事务安全
- 重视 `runtime.(*Pinner).Pin`、`invalid pointer found on stack`、exit 134 的真实风险。检查 Go/Godot 边界的绑定库版本、调用及生命周期、内存所有权、指针 pin、cgo 导出/线程、资源释放；先基线复现、缩小测试，不猜原因也不以未复现声称修复。每轮日志独立文件，记录构建 SHA、GOOS/GOARCH/Go/Godot 版本及退出码，首次错误完整保留栈；针对变更进行有界（先10轮、再30轮）独立进程无头 playthrough/存储回归与正常导出应用启动压力，异常立即保存而不覆盖。必要时考虑支持并有证据的 ABI 诊断；不能放宽门禁或用重试吞错。16GB Mac 按轻重错峰，不抢其他项目，不前台打开。
- `internal/desktop/session.go:1686` 规范化 PersistOutcome 不得让 status=saved 无条件覆盖 OK=false/NeedsRecovery=true/Frozen=true/错误。明确合法状态组合、矛盾状态保守失败/冻结；`cmd/foldflygodot/main.go:587` Recover `OK=true, Recovered=false` 映射不可伪装已保存/已确认，明确定义无需恢复状态。`reloadStore` 当前只信布尔值（1797起），核验实际 `EntriesDigest` 与冻结时记录的期望摘要一致才解除冻结，拒绝空/错摘要且保留原证据。梳理返回字段和UI文案（实际仅核对摘要并解除冻结，不是任意磁盘重载），不改变兼容真实数据。
- 增加真实反例：回调矛盾状态、成功但错误/空摘要、已发布不确定后并发修改、二次保存、进程退出重启；Go测试与 Godot storage/playthrough 的 `post_publish` 真实回读损坏覆盖，验证保留冻结、备份及主档证据、不自动重试；桥/UI从实际状态生成，不假成功。补审要求更新到此处后再进行底层 Store 的定向整改。

## P1：每日挑战与正式包约束
- `internal/desktop/daily.go:364` 已检查规则、日期、风和有限非负分，但未对 Landed、Distance/Duration/Drift 与 `daily.ScoreFor` 的分数一致性校验。保持 Go 权威、不能重算并覆盖用户历史。无效/不一致日记录应保留原始证据并隔离；显式考虑浮点容差、跨平台和合法旧记录兼容；添加篡改分数、未着陆、错误规则/风、正常旧历史及合法 PB 测试，不能改冻结 golden 保证通过。
- 仅测试钩子（store_set_fault、session_set_clock）在正式构建中应不可触发，评估构建标签/隔离测试产物，防止环境变量误启；验收测试版可用、正式包清洁（保持调试证据，不破坏主功能）。
- 实际核验已有 P0/P1 测试报告与装包；`make gate-golden`, `make test-go`, `npm test`, `e2e-g2`, `e2e-g11`, `make godot-test-macos` 均本地重新跑，记录明确退出码和断言；必要时重建版本化 DMG，SHA、hdiutil、签名、只读挂载副本、无头 probe/launch。未经用户授权不打开前台和不声称实际 GPU/触控板/正式 Applications 安装或公证已完成。

## P2：功能迭代（P0/P1通过后再做）
依据阶段4任务书继续生涯/成就、机库（hangar/customplane）、自定义、分享原生 UI，连接既有Go内核，保持真实状态和无假按钮。沿用图标规范、低负载/交互流畅。普通提交推现有 main，本地验收，不启 GitHub Actions、不新 worktree/分支、不强推；避免把含私密数据/路径/未验收的产物或记录推公开。完成后由 Mac Helium Medium 再独立审查，根依据实际日志和证据派下一阶段。暂停/恢复遵守 DeepSeek 峰谷（14:00–18:00停止Claude开发），保持原Paseo会话。

## 13:32 Helium Medium 底层补审新增门禁（优先）
底层补审全文见同日 `2026-12-24-FoldFly-阶段4-Helium-Medium底层存储补审报告.md`。独立源码复查确认 `Store.pending` 仅在内存，`markUnconfirmed` 未持久化；`Load` 重开退回旧备份却允许下一次 Save 覆盖，需明确合约。设计持久化待确认事务记录，**发布前**可靠记录预期摘要（考虑在写标记前、标记后主档未替换、替换后回读失败、成功后清标记各崩溃窗口），原子、持锁、限量、无符号链接追随；二次启动仍保守冻结，提供明确用户确认选择恢复已验证备份/接受经校验当前主档，保留故障证据，不静默覆盖。测试实际跨进程 kill/reopen 与合法但内容不同的外部覆盖。禁止真实用户数据测试。
- 根实查 `store.go:828/867/915`、`fillHashes` 直接 `os.ReadFile`；`safeRead` 只先Lstat再Open仍存在TOCTOU。所有读盘必须限制大小、安全识别普通文件、使用平台可行的 no-follow/句柄后验证与路径身份核对，有条件的状态变更须持锁，避免任意链接或大文件读取；明确“业务语义相等”与“字节相等”契约，真字节确认核对写入原始哈希，分别用合法同entries但额外元数据、尾随字节、符号链接、大文件测试。
- `store.go` 无进程内互斥，需确认桥实际并发路径并对 Save/Recover/Load/Close 状态加同步，避免自锁；原有 `process_test.go:183` 已有跨进程持锁/争用/kill测试，不应错误地声称没有此测试，增量验证相同实例并发触发与跨进程重启持久化 marker（`go test -race` 可用时实测）。`session_test.go:1385` 断言 `!Confirmed && !NeedsRecovery` 漏报错误，替换为 `Confirmed || !NeedsRecovery`，加入故障注入的反向断言。真实 Store→Session→桥→UI 集成，而非仅mock。P0/P1全部通过再推现有main。


## 14:01 暂停快照 Helium Medium 复审追加（18:00 续做）
报告见同目录阶段5-1400-Helium-Medium暂停快照审查报告。阶段未结项。先处理 Store.pending 持久化与重启冻结（不是内存标志）、崩溃四窗口、恢复 UI 二选一及真实多进程 kill/reopen 回归；恢复缺 rawSHA 时 fail-closed，校验原档/备份摘要，矛盾状态保守冻结。主管实查 Store.pending 仍仅内存；Makefile 正式与测试 bridge 使用同一 dylib 输出路径，必须分离或建立不可绕过的重建/符号验收门禁。核对 Unix nofollow/fstat/open 的 O_NONBLOCK 防 FIFO 阻塞，真实测试。cgo/Pinner exit134 有历史证据，保留每轮独立压力日志，在最终 hook 隔离和持久化整改构建后再做 10→30轮真实压力；不可删/覆盖此前失败日志。补齐 daily 边界、非有限值、真正的 bridge 集成测试，先安全性后产品优化；最终正式 DMG SHA、签名/验证与主分支同步。峰时不执行 Claude，18:00 原会话恢复。
