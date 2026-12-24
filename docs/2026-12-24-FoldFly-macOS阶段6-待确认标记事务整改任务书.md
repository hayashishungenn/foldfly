# 阶段6 待确认标记事务整改（20:06，afbed84）

本项目为离线纸飞机游戏；本阶段只修本地存档事务、UI恢复与测试，保持已有Go+Godot架构与纸飞机玩法，不开展任何武器相关功能。参考阶段5-afbed84 Helium Medium独立审查全文。主管实际确认 pending.go:139–147 replaceFile 后 syncDir 失败标记已存在，store.go:835–839 在 markerWritten 置位前直接返回，冻结语义错位。
1. 先写真实故障注入 marker_dir_sync，覆盖 replace成功+目录同步失败、清理成功及清理/同步失败，磁盘 marker 和当前实例状态一致；普通失败只在确认 marker 不存在且主存档/备份字节原样时返回；无法确认即冻结、保留恢复证据、禁后续写，重启语义一致。所有故障分支要真实不伪成功；测试 dir_sync+verify_final 复合失败，保住现有事务与 recovery UI。
2. 修复 normalizePersistOutcome unknown_status 错误信息中的原值丢失，以及两种 recover outcome 映射防御一致性，按P2审查证据逐项；不可放松 strictjson 或改变保存/golden 预期。对真实 Godot-Go Pinner 依赖补丁边界明确记录，不擅自升级依赖。
3. 本地 go test、现有门禁、跨平台编译、原阶段5 patched stress至少重复相同三类30轮（不跳过有失败记录），记录真实完整日志。现有 macOS DMG 仅本地重新构建、哈希/架构/签名/挂载验证；不覆盖安装或发布。真实GPU/FPS、触控板未经实测必须明确，所有测试后台，不开前台。其他大型玩法先保留待做，不添假按钮。
4. 保持现有 main、无新 worktree、无 GitHub Actions、普通 commit/push；现有未提交 AGENTS 修改不可覆盖或暂存，私有存档、构建大文件不提交。完成后交主管与 Helium Medium 独立复审。
