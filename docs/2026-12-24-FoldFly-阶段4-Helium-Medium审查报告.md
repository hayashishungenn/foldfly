# FoldFly 阶段 4 独立代码审查报告

- **审查角色**：独立代码审查员（Gemini Helium Medium）
- **审查对象**：FoldFly 阶段 4 变更 diff、阶段 4 任务书及执行记录（基线 `7010991`，执行记录称提交为 `b54bfa8`）
- **审查方式**：仅基于本次提供的完整差异文本与文档进行静态审查，未调用任何命令、未读取外部文件或日志。

---

## 一、总体结论

**结论：有条件通过（不建议作为“无风险正式版”放行；需先处理或单独追踪 P0 崩溃风险，并补齐被截断的 `desktopstore` 源码与原始日志复核）。**

本次可见代码在 **Session → GDExtension 桥 → Godot UI** 三层的结构化持久化语义（`PersistOutcome`、冻结写入、禁止自动重试、摘要核对解锁）以及 **每日挑战 / PB** 的 Go 权威闭环设计上是清晰、一致且有较完整回归测试支撑的；执行记录也如实披露了未完成项（P2 未做、无公证、无真实 GPU/正式安装实测）。

但基于本次可见材料，仍存在 **2 项 P0 级问题/阻塞**、**4 项 P1 级缺陷或契约隐患** 及 **3 项 P2 级建议**。

---

## 二、审查范围与证据边界（拒绝无依据推测）

本次输入在 `internal/desktop/session_test.go` 的 `TestUnconfirmedPersistFreezesAndRecoversWithDigest` 末尾被截断（`<truncated 33066 bytes>`），因此以下内容 **不在本次可见证据内，无法由本次审查独立背书**：

1. `internal/platform/desktopstore/store.go` 与 `internal/platform/desktopstore/store_test.go`（`Save`、`Recover`、`pendingPublish`、`post_publish`、`flock` 锁竞争、备份轮换与字节级写入实现）。
2. `internal/desktop/session_test.go` 截断位置之后的测试（如 `TestConfirmedSaveDurabilityWarningAdoptsState`、`TestUnconfirmedFoldAdoptsCursorAndFreezes`）。
3. `out/mac-development/2026-12-24-stage4/` 下的全部原始日志、`final-dmg-app-sha256.txt`、`final-hdiutil-verify.log`、探针/运行日志。

下文仅对可见代码和文档中可直接举证的事实下结论。

---

## 三、P0 发现（阻塞级 / 重大风险）

### P0-1：Go 运行时在无头 playthrough 中出现 `fatal error: invalid pointer found on stack`，且原始崩溃日志被覆盖
- **文件与证据**：
  - `docs/2026-12-24-FoldFly-macOS阶段4执行记录.md` §3
  - `godot/README.md` 新增末尾说明
  - 原文均明确记载：阶段 4 观察到 1 次无头 `playthrough` 中 Go 运行时 `fatal error: invalid pointer found on stack`（`runtime.(*Pinner).Pin`，exit 134），且该次输出随后被复跑日志覆盖、未单独留存，根因未定位。
- **风险**：这是 Go GC/栈指针层面的致命崩溃（内存安全/跨边界 ABI 风险），并非普通的测试抖动。此外本轮 `cmd/foldflygodot/main.go` 新增了 `#include <stdlib.h>` 与 `C.CString` / `C.getenv` / `C.free` 调用（虽未直接证明与 `Pinner` 崩溃相关，但属于同一 cgo 边界）。
- **结论**：在根因未定位、复现栈未留存前，不能将 `v1.2.0` 判定为“稳定性已收口”。后续必须保留首次 crash 的完整 stderr/stack 并单独排查。

### P0-2：底层存储与跨进程锁实现（`desktopstore`）缺失于可见 diff，P0 底层事务闭环暂无法独立签收
- **文件与证据**：本次 diff 在 `session_test.go` 处截断，`internal/platform/desktopstore/store.go` 与 `store_test.go` 未出现在审查材料中。
- **影响**：任务书 P0 要求核实 `SaveResult` 的 `Published`/`MainChanged`/`OK`、`verify_final`、`post_publish` 真实回读损坏、`pendingPublish` 冻结、以及 `Recover()` 只读核对与 `flock` 跨进程锁。尽管 `godot/tests/storage_test.gd` 和 `godot/tests/playthrough.gd` 从调用方角度验证了 `dir_sync`、`verify_final`、冻结拒写和摘要恢复，但在未见到 `store.go` 源码前，无法独立确认其内部边界（例如并发/重开后 `pendingPublish` 是否仅在内存、是否有其他路径绕过 `pendingPublish` 等）。

---

## 四、P1 发现（应修复缺陷 / 契约隐患）

### P1-1：`reloadStore()` 未在 `Session` 层二次校验 `EntriesDigest`，且 `persistOutcomeFromRecover` 的 `status` 映射存在不一致
- **文件与证据**：
  - `internal/desktop/session.go` `reloadStore()`（`s.recoverFn()` 返回后仅判断 `res.Recovered && res.OK && !res.NeedsRecovery` 即解除 `s.persistFrozen = false`）
  - `cmd/foldflygodot/main.go` `persistOutcomeFromRecover()`：
    ```go
    case res.OK:
        status = "saved"
    ...
    OK:        res.OK && res.Recovered,
    Confirmed: res.OK && res.Recovered,
    ```
  - `internal/desktop/session.go` `normalizePersistOutcome()`：
    ```go
    if res.Status == "saved" {
        res.OK = true
        res.Confirmed = true
        res.NeedsRecovery = false
        res.Frozen = false
    }
    ```
- **问题**：
  1. 若 `store.Recover()` 在非冻结状态下返回 `OK: true, Recovered: false`，`persistOutcomeFromRecover` 会产出 `status="saved"` 但 `OK=false, Confirmed=false`；随后 `normalizePersistOutcome` 又会把它强行改成 `OK=true, Confirmed=true`（虽然 `reloadStore()` 在 `!s.persistFrozen` 时提前返回，避免了实际误解锁，但桥层映射契约自相矛盾）。
  2. `reloadStore()` 并未把 `res.EntriesDigest` 与 `s.persistInfo.EntriesDigest` 做交叉比对，完全信任 `recoverFn()` 的布尔值。
  3. 从语义上，`reload_store` 只是核对主档摘要后解除冻结，并**没有**真正从磁盘重新加载 `Session` 的 `s.store` / `s.history` / `s.daily`。在“发布时 `Session` 已采用新状态、磁盘恰好匹配该摘要”的前提下行为正确，但按钮文案“重新加载并核对存档”易让人误以为会把磁盘最新内容重载进内存。

### P1-2：`normalizePersistOutcome()` 在 `Status == "saved"` 时无条件覆写错误/冻结字段
- **文件与证据**：`internal/desktop/session.go` `normalizePersistOutcome()`。
- **问题**：只要 `res.Status == "saved"`，该函数无条件将 `OK=true, Confirmed=true, NeedsRecovery=false, Frozen=false`。若任何上游回调/测试替身误返 `{Status: "saved", OK: false, NeedsRecovery: true}`，故障会被静默吞没为“已确认保存”。建议改为保守判定（发现字段矛盾时降级为 `unconfirmed` 或 `failed`）。

### P1-3：`validateDailyRecordFields()` 未校验 `DailyScore` 与飞行原始字段（`Landed`/`Distance`/`Duration`/`Drift`）的一致性
- **文件与证据**：`internal/desktop/daily.go` `validateDailyRecordFields()`。
- **问题**：函数校验了 `DailyDate`、`DailyEvent`、`DailyRulesVersion`、`Wind`、`Crosswind` 以及 `DailyScore >= 0 && Finite`，但**未校验**：
  - `rec.Landed` 是否为 `true`（未着陆记录理论上不应带每日挑战得分）；
  - `rec.DailyScore` 是否与该记录自身的 `Distance`/`Duration`/`Drift` 经 `daily.ScoreFor` 算出的值吻合。
- **影响**：若磁盘历史 JSON 中的 `dailyScore` 被篡改而 `wind`/`dailyEvent` 未变，该记录不会被隔离，会作为有效历史条目显示错误成绩（虽然不影响独立的 PB 键）。

### P1-4：Godot 层（`storage_test.gd` / `playthrough.gd`）未覆盖 `post_publish` 真实回读损坏场景
- **文件与证据**：
  - `godot/tests/storage_test.gd` `_test_persistence_truth_and_recovery()`
  - `godot/tests/playthrough.gd` `_test_persistence_fault_ui()`
- **问题**：两套 Godot 测试均通过 `store_set_fault("dir_sync")` 与 `store_set_fault("verify_final")` 覆盖了目录同步警告与最终回读 hook 失败，但未在桥/UI 层复测执行记录 §1.3 所称的 `post_publish` 真实字节损坏场景（主档被损坏后 `reload_store` 失败保冻结 + 重启回退备份）。仅靠文档声称的 Go `store_test.go` 覆盖，且该文件本次未在 diff 中可见。

---

## 五、P2 发现（改进建议 / 可维护性）

### P2-1：正式 DMG 二进制中保留了通过环境变量开关的测试钩子
- **文件与证据**：`cmd/foldflygodot/main.go` `StoreSetFault`、`SessionSetClock` 及 `registerBridgeTypes()` 中的 `ClassDBBindMethod`。
- **说明**：两个钩子均通过 libc `C.getenv("FOLDFLY_ALLOW_FAULT_INJECTION") == "1"` 保护，且 `storage_test.gd` 验证了未设置环境变量时被拒绝。但在正式发布的 DMG 中暴露 `store_set_fault` / `session_set_clock` 到 ClassDB 仍有被外部环境误用或滥用的面，建议后续版本用 Go build tag 在正式构建中剔除。

### P2-2：每日挑战 `settle` 与 `reload_store` 失败后的体验与语义细节
- **文件与证据**：`cmd/foldflygodot/main.go` `SessionAction` 错误分支（调用 `b.invalidateAllLocked()`）。
- **说明**：在冻结期间点击 `SkipButton` 或 `reload_store` 失败时，桥层会清空样本缓存，UI 在恢复冻结后需通过 `ReplayButton`（触发 `replay_last`）重新拉取权威样本才能再次 `settle`。`playthrough.gd` 已验证这条恢复路径可走通，但对普通玩家而言缺乏“为何回放被清空”的简短引导。

### P2-3：执行记录披露透明度良好，但建议补齐可核验引用
- **文件与证据**：`docs/2026-12-24-FoldFly-macOS阶段4执行记录.md` §1.3、§3、§4、§6。
- **说明**：执行记录如实列出了 P2 未完成、无公证/无正式安装、无真实 GPU 实测、崩溃日志被覆盖以及 `AGENTS.md` 用户未提交改动保留未动，态度严谨。但本报告仅基于 diff，未能验证 `out/mac-development/2026-12-24-stage4/` 内各日志与 `v1.2.0` DMG 的真实哈希。

---

## 六、分项核查汇总

| 核查维度 | 结论 | 依据（仅限本次可见材料） |
| --- | --- | --- |
| P0 事务发布失败状态（Session→桥→UI） | **通过（含 P1-2 加固项）** | `internal/desktop/session.go` `Act()` 正确区分 `unconfirmed`（采用状态+冻结+不自动重试）、`saved`（保留 warning）、`failed/read_only/frozen`（完整快照回滚，`clone()` 已深拷贝 `daily` 及其 `Result`）；`cmd/foldflygodot/main.go` `sessionEnvelope.Saved` 仅在 `status=="saved" && OK` 时为真；`godot/scripts/main.gd` `_apply_persistence` 按结构化字段分支，不再依赖 error 文案。 |
| 底层存储与跨进程一致性 | **待补证（P0-2）** | `internal/platform/desktopstore/store.go` / `store_test.go` 在 diff 截断范围内不可见，无法独立核查 `flock`、备份轮换与 `pendingPublish` 内部实现。 |
| 冻结及重启行为 | **部分通过** | `storage_test.gd` 和 `playthrough.gd` 实测了 `verify_final` 后冻结、拒写、篡改主档后 `reload_store` 拒解锁、恢复原字节后解锁、再次保存轮换备份、重复 `settle` 零写入及场景重启读回 2 条唯一记录；但缺乏 `post_publish` 损坏主档的 Godot 端验证（P1-4）。 |
| 日挑战 / PB | **通过（含 P1-3 加固项）** | `internal/desktop/daily.go` 与 `session.go` 实现完整：Go 权威生成 `dailyOffer`/`dailyRun`/`dailyResult`，UTC 日期与风场在 `start_daily` 冻结，`set_throw` 拒绝改风，跨午夜结算归属开始日期，`BestKey` 未改键不迁移，损坏 PB 另存 `.corrupt[.N]` 不覆盖旧归档，未着陆/取消/回放/重复 `settle` 不写纪录，持久化失败整笔回滚；`daily_test.go` 含 Web Mulberry32 参考值比对。 |
| 真实测试覆盖 | **可见部分扎实** | `daily_test.go`、`session_test.go`（可见段）、`storage_test.gd`、`playthrough.gd` 断言具体，均核对了磁盘 SHA-256、记录数、唯一 ID、冻结与回滚语义；未见的 `store_test.go` 与 `out/` 原始日志需另行复核。 |
| Godot 运行稳定性 | **存在 P0 风险（P0-1）** | 执行记录与 `godot/README.md` 记载出现 1 次 `fatal error: invalid pointer found on stack`（`runtime.(*Pinner).Pin`，exit 134）且日志被覆盖、根因未查清。 |
| 正式 DMG 证据 | **配置一致，产物未核验** | `Makefile` 与 `godot/export_presets.cfg` 已同步升至 `1.2` / `1.2.0`；DMG 大小、SHA-256、`hdiutil verify`、`codesign` ad-hoc 校验与 3×probe/3×run 仅来自执行记录文字声明，本次审查无法运行命令复核。同时明确无公证、无 `/Applications` 安装、无真实 GPU 实测。 |

---

## 七、建议后续动作（按优先级）

1. **优先（P0）**：保留并补跑压力/复现场景，定位 `runtime.(*Pinner).Pin` 的 `invalid pointer found on stack` 根因，在未定位前不要覆盖旧日志。
2. **优先（P0）**：单独补交 `internal/platform/desktopstore/store.go` 与 `store_test.go` 的完整 diff（以及 `out/mac-development/2026-12-24-stage4/` 关键日志摘要）完成底层事务与跨进程锁复核。
3. **本轮/下轮收口（P1）**：修复 `normalizePersistOutcome()` 的矛盾状态覆写、`persistOutcomeFromRecover()` 的 `status` 映射、`reloadStore()` 的摘要交叉比对，并在 `validateDailyRecordFields()` 中补齐 `Landed` 与 `DailyScore` 一致性校验；在 `storage_test.gd` 中补一条 `post_publish` 真实损坏回读用例。
4. **后续迭代（P2）**：考虑用 build tag 隔离 `StoreSetFault` / `SessionSetClock`，并按任务书顺序推进 P2（生涯/机库/自定义/分享）及授权后的正式安装/真实 GPU 实测。

