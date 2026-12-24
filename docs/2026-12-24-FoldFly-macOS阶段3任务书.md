# 一纸冲天 FoldFly · macOS 阶段3：存档与回放安全、真实交互深化
日期：2026-12-24 03:04（上海）。基线 main 9ae0df42ced508fa058ce80cf8314f8c493e6dc0，Windows/Mac 各自独立目录，普通 Git 同步，不建分支/工作树，不启用 GitHub Actions。Claude Code CLI High，后台执行，不使用前台窗口或桌面读屏。按 P0→P1→P2 完成，未做项明确标记；真实证据优先，不为了数量伪造结果。

## 审核证据
Jarvis 独立：远端 main=9ae0df42…；冻结 tests/golden、tests/fixed-samples 与阶段1无 diff；DMG sha256=1b86a1e74aaf7cf86a0b12992959ed4ac532299902f539874993ed6694db37a4，hdiutil verify VALID；独立 Go desktop / platform/godot通过；make godot-test-macos 345 桥、45存档、526实际场景断言全部通过，100轮7907ms，历史20条、646329B。当前只有 headless 几何/事件，不是真实像素帧率；DMG arm64 adhoc、未公证。代码审查发现以下确定风险，优先修复并新增有针对性的失败复现。
## P0：可靠存储与会话正确性
1. godot/scripts/save_store.gd acquire_lock: mkdir 成功而 owner.json 未创建的间隙，其他进程会当作陈旧锁并 rename/delete；两进程接续争抢 stale 时也可能删掉第三者新锁。_write_text 返回值被忽略，同 PID 多实例共享锁，release_lock 无身份确认。优先 Go 内核原生跨进程 OS 锁（macOS flock、Windows LockFileEx），文件句柄实际持有周期，绝不 unlink 活锁或按 PID 猜测，锁失败真正只读。避免阻塞 UI。旧目录锁兼容必须保守，不擅删未知任何文件。明确控制进程崩溃后解锁。测试真实独立进程 barriers：A在取得锁但未写元信息，B进入，C竞争；kill A 后新锁；同进程不同句柄；活动锁不删除、不允许双写；锁目录/文件是 symlink 等异常路径；Windows 仅有真实 Windows 才记实测，否则说明编译。
2. save_entries 在任何 rename 失败都删除主存档再替换，Windows fallback 非原子且可能丢主文件；备份也会删；_archive_corrupt 忽略失败；flush/close 不等于持久化；只校验 JSON 成功不比对 entries。用经过验证的原子提交策略（Go 同目录独占临时文件，fsync 文件/目录；Windows 适用原子替换，失败保留原始字节；不能确保时明确拒绝），不删除主/历史，不允许实际成功却报失败；异步结果仍对应原票据。故障注入：写失败、校验失败、rename失败、磁盘满、权限拒绝、崩溃点、损坏归档失败、已发布后sync失败。逐项记录主/备份SHA与重新读入；错误提示必须符合真相，不说“原存档未覆盖”而实际丢失。只在隔离临时库测试，勿接触真实用户存档，不开启额外备份政策（仅现有一代恢复机制）。
3. internal/desktop/session.go Act 注释声称回滚，但错误仅恢复 screen/lastFlight 指针；settle 会先标记 Settled 和改历史再 saveHistory；advanceFold 后 saveDraft 失败也留变化。将状态、存储、token、history 作为事务，注入存储写失败，验证先后完整快照一致、重试一次恰好保存一次。审查 _persist_save 的保存失败反馈曾被 _apply_state 覆盖，修复持久状态“未保存”、可重试，禁止假成功。只读实例明确显示状态。
4. StrictJSON：Go encoding/json 对结构字段大小写不敏感，scan 仅按精确字符串查重复；例如 angle 和 Angle 可同时被读入，同字段后者覆盖。按声明 JSON tags 严格区分大小写（map用户键不误判），双层结构与数组对象同样验证；增加 body大小/深度合理限制，非UTF8等负例。测试拒绝 alias/unknown/null/duplicate/尾部，合法完整请求不回归。
5. 历史/回放：historyRecord 只保留几何摘要、无调整量/trim；replay_history 清空 adjustments，而 _enter_flight_playback 无条件复用 _launch_mesh_payload，即便桥已因几何不匹配清空，也可能展示上一次不同飞机的网格。单独储存冻结输入（纸型、克重、材质、真实折痕调整/trim、请求版本、geometryDigest），回放重新生成并核对几何，不匹配时拒绝3D显示、绝不复用旧 payload。无历史输入可重建的旧记录按旧只读格式兼容并明确不可可信重建，不伪造。验证独立新启动从历史进入、A机→B机→回放A、调整后回放、失败token后恢复，不只检查非空而核对实际摘要、顶点和轨迹对应。校验 history ID 唯一、时间序列单调、非负合理 duration/distance/height、sample首末与summary、有限值/边界、请求摘要；坏条目保留原始证据，不能静默丢弃并在下一次保存覆盖。
6. SessionNew 无效 JSON 返回 invalidated 但未真的清缓存；SessionAction 失败清样本，UI flight中错误仍可能用局部旧数据。修正桥契约真实失效+前端取消/恢复状态，从合法 active flight 重发真实样本，不把旧 bytes 作为成功。测试故意损坏存档JSON/过大输入、飞行中无效动作再 replay/settle、离开/返回各界面。
## P1：原生工作台真实交互（P0通过后）
7. 修真实折纸拖拽 fold.InteractiveTarget/EvaluateDrag，同一Go内核处理折痕偏差；实际鼠标/触控事件注入、坐标变换、无效区域不改变；撤销/重做及草稿恢复，800ms动画可Reduce Motion/自动演示取消，防止切屏旧Timer发动作。真实拖拽接受与拒绝、多步骤、撤销重做/保存回放匹配，对照Web基线。
8. 发射台复用 throwcontrol：蓄力拖拽、Go预演样本、trim（paper.ValidateTrim）与实际投掷一致；预演不添加历史，取消/反复以及输入边界测试；几何与请求摘要必须对应。暂停、倍速、进度、历史网格实际只显示正确角色。不要实现假按钮。
9. 参考现有 DESIGN.md、docs/ui-reference.html，Mac原生视觉需简洁、清楚；布局覆盖960×620、1280×800、Retina缩放、全屏尺寸（无头测布局）；中文长标题、键盘通达、焦点、动态文字对比。实际GPU画面/FPS留待用户允许前台时，不得使用桌面读屏或假称像素确认。可用真正离屏渲染但标明渲染方式。
## P2：功能及安装打包
10. 完成上述后再接共享 challenge/PB/每日模式，优先一条完整真实路径，存档键版本及旧资料保护。生涯/机库/自定义/分享未做必须列清，不承诺全完。保持纯 Go 权威飞行；TS/Web参考，不复制物理算法。
11. 记录平台冻结SHA保留、非记录平台完整19字段门禁≤1e-8，任何真实偏差须报告；不得弱化。测试不修改冻结档案，重新生成都在隔离目录。F4首次导入134继续原样诊断，不外发 issue（需另行授权）。Windows preset 不动且记录本机未测。
12. 出新的版本化 arm64 DMG（不能模糊覆盖上一轮验收件），sha256、hdiutil verify、codesign、隔离存档启动3次/完整真实场景测试。正式安装用户未要求本轮强制覆盖，保留本地安装包；不跳过系统安全，不伪造公证/真机测试。
13. 验收：gofmt/vet/Go实测、make gate-golden、npm test、make godot-test-macos，保存本地证据，测试新加负例范围、失败/重试原因、性能，git status清洁，无私密数据/日志/安装包/真实存档进公开 repo，无 GitHub workflow。完成本地验收后正常提交 main 并 push，读取远端 SHA，写阶段3执行记录，待 Jarvis 审核。禁止 force。若任何测试红，不以删除用例、变更基线或伪造通过绕过。

