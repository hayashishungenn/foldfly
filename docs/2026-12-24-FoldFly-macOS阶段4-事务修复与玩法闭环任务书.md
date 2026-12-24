# 一纸冲天 FoldFly · 阶段4：事务故障修复与原生玩法闭环

日期：2026-12-24；基线 main 701099194697fa0caea0ddad1ec10b84de47a68b（阶段3记录）；代码 d9502a5。
执行：Mac 本机原 Paseo Claude Code High。先读 AGENTS.md 与阶段3执行记录；仅现有 main、普通提交推送，不创建 worktree/分支，不启用 GitHub Actions，不调用屏幕监视；重编译和其他两项目错峰。14:00 峰时停在安全断点，保留日志。注意 claude-mem 未登录只是可选记忆插件提示，不需要为了它改变 Magpie 模型、Claude CLI 默认模型或账号凭据。

## 现状及主管复查
阶段3场景交互、Go桥、存储锁和真实折叠已有实现。仓库本地 HEAD=7010991，DMG 52,203,905 B，SHA256 0b702dd87e95a8859744b95f38717096be9135f3c41363881a1c503223d9d46e；与记录一致。阶段3测试产物保存在 out/mac-development/2026-12-24-stage3；不能将无头测试等同于真实GPU画面。现有 UI 未接 daily/PB、career、hangar、自定义、分享。复查发现下述真实跨层事务语义漏洞，先解决再加功能。

## P0 — 发表后回读异常的真实一致性
- internal/platform/desktopstore/store.go SaveResult 已区分 Published/MainChanged/OK；verify_final 失败时主档可能已经替换。
- cmd/foldflygodot/main.go persistEntries（约618–635行）却把所有 !OK 压成 error；internal/desktop/session.go Act（约1615–1631）任何 error 回滚内存并声明“操作已回滚”。这会造成内存旧、磁盘新且误报，下一次动作可能覆盖新主档/重复结算。必须用可注入故障测试证实并修复，不能仅修改文案。
- 结构化持久化结果必须跨 Go Store → Session → GDExtension → UI 传递。发布前失败完全回滚，发布后可靠确认主档即采用已发布状态 + 明确持久性警告；发布后无法可靠确认，冻结写入/只读明确提示，原备份保留，重新加载、比对摘要后才能解除，禁止自动重试覆盖。不要仅依靠 error 字符串；幂等结算、记录ID、token、样本缓存和预览保持一致。
- 对比实际磁盘 bytes/hash、会话状态、重启后状态、唯一记录数、备份、UI提示。至少覆盖正常发布、dir_sync、verify_final、真实回读异常、发布前故障、二次写入尝试、重启、锁竞争、历史回放和旧版状态保留。现有冻结 golden 不改；保留源文件，裸退出模拟用临时存档，不碰用户真实档案。
- GO/WASM 和 Godot 桥原合同保持兼容；若须升 schema，明确版本及向后兼容路径。
- 本地门禁：go test ./internal/platform/desktopstore ./internal/desktop ./internal/platform/godot ./internal/strictjson；单独复跑新增回归，godot bridge/storage/playthrough。所有重现前后日志保存，P0未过停止后续玩法。

## P1 — 每日挑战与个人纪录（先打一条真实完整路径）
- 审查 internal/game/daily/daily.go、challenge、winds 及 Web 对应逻辑；仅复用 Go 权威算法，避免 GDScript 重算 seed、风场、分数或纪录。ForDate UTC、规则版本、冻结日期和挑战参数；BestKey 当前兼容语义不能随意重键（日期 key，旧数据不迁移），如版本隔离需要新 key 须保存旧数据并测试。
- 日常自由飞行与 daily 分开；挑战开始冻结日期、event、seed、风、目标和评分单位；跨午夜完成仍计入开始日期；失败、取消、未着陆、回放及重复 settle 不写纪录；accuracy 越小越好，distance/duration 越大越好，0 成绩处理按 Go 合同；全链路原子结算，历史和 PB 在一次提交写入；损坏记录可审计且不吞掉原值。
- 原生主菜单入口、挑战卡显示规则/目标/风向、真实折纸/投掷/飞行、结算成绩与最佳纪录、隔日切换和返回；未实现模式不要放假按钮。用户看重操作空间、流畅度和视觉克制，沿用现有界面、清晰返回及键盘焦点。
- 测试注入确定时钟，三个事件、跨 UTC 日期、优劣成绩、损坏存档、持久化错误、重复结算和重启；验证同输入跨平台 Go/WASM 原始数值门禁。所有证据时间、断言、结果写出，不允许将模拟数据当真实成绩。

## P2 — 生涯/机库/自定义/分享逐一接入
- P1验收后循序复用 internal/game/career、achievements、hangar、customplane、share 等已有包；一条竖切闭环一个提交，不并行修改同一 Session。
- 生涯：真实目标、解锁、完成度，使用冻结成绩；不把历史回放作新成绩。
- 机库：真实自定义机体、保存、加载、改名、过滤、重开；验证同一内容的摘要，旧/隔离数据不删除，大小/输入限制、损坏和重复名称处理。分享仅本地生成、验证可移植内容；未经授权不发送给外部任何服务。
- 如果时间只够 P0/P1，请明确列未完成项和断点，而非伪造所有功能或另建任务。

## UI、性能和交付门禁
- Go权威内核 + Godot原生 UI；不另引 Flutter、Electron 或网络服务。遵循 AGENTS 新菜单图标规则，软件功能本身优先；操作态、空态、警告/只读态、键盘/触控输入及禁用态一致。
- 后台 CLI 真实事件注入验证折叠→launch→flight→settle→record/return，动效 800ms 与 Reduce Motion、取消后无残余计时器、960×620 可读性、长文本及窗口缩放。分别记载无头测试与真实GPU/触控板；未经用户要求不抢前台、不声称GPU实测。
- 监测 100 次实际飞行后记录数、内存和响应时间；检查 Go 严格 JSON、摘要、极端输入和跨平台固定 golden。不用 GitHub CI；make test-go、godot-test-macos、npm test、e2e-g2/e2e-g11、build/app、gate-golden，证据保存于 out/mac-development/2026-12-24-stage4；比较冻结夹具原始摘要，禁止变更验收基线。
- 本地构建新的版本化 arm64 DMG，保留阶段3包；hdiutil verify、codesign、挂载复制→真实 probe/普通无头启动各3次。仅有 ad-hoc 签名不得称公证。正式安装/真实GPU放到可见交互授权阶段。
- 最终审查中报告各 P0/P1/P2 实际完成项、源码文件、测试数量/原始日志、未解决事项及下一阶段。仅在本地门禁通过后正常 commit/push main；保留用户 AGENTS 改动，不提交真实数据/产物/日志/密钥。不强推；遇远端竞争先确认并停。禁止伪造测试和提交。
