# FoldFly 持续开发审查日志

> 记录每轮 R2/R3/R4 审查发现与处理结果。格式：日期 - 任务编号 - 发现/结论。

- 2026-12-02 · 启动检查 · 多子代理/Workflow 通道在本环境不可用（模型配额 400），本轮全程单代理串行，不声称独立审核。
- 2026-12-02 · 启动检查 · Node v26.14.0 与证据链 v26.13.1 漂移，`preflight-cutover` 阻断为符合设计的正确行为，已在 `.nvmrc` 钉选版本。
- 2026-12-02 · 启动检查 · `D:/foldfly-rollback/pre-go-baseline` 本地缺失，G12 切流阻塞（见 DEVELOPMENT-PROGRESS.md）。
- 2026-12-02 · G11-B1/R1 · 曾误读 TS `src/aero/integrator.ts:229` 俯仰通道除数，初版用 `PitchAcceleration` 重标定导致轨迹 1 s 内下潜；改为在 `SolveAero` 内捕获 trim/effectiveRate 并重算配平俯仰力矩后，与 TS 单步逐位一致。教训：移植以 TS 源码为准，不凭记忆重构公式。
- 2026-12-02 · G11-B1/R1 · 曾出现 0.8% 残差，经逐拍 TS/Go 对拍定位到俯仰步首拍发散，`angular_TS/angular_Go = 1.648 = yawInertia/pitchInertia`，证实除数误读；修正后轨迹差 ~1e-13。
- 2026-12-02 · G11-B1/R2 · `solver.go:181` 注释声称俯仰力矩“按 yawInertia 归一”，与代码（`a.PitchInertia`）及 TS:229 矛盾，已修正；`Solution`/`GateValues` 全具名构造，新增字段无位置初始化风险；`crosswind` 全链路（app→game→Simulate→gust/env）一致，无死通道。
- 2026-12-02 · G11-B1/R3-R4 · `fmtcheck` OK / `go vet` 干净 / `go test ./...` 24 包全绿 / `calibrate` 6/6 / wasm 构建 OK；删除已过时 `TestSimulateRejectsLateralPath`（拒测契约由 `TestSimulateCrosswindValidation` 承接）。结论：VERIFY 通过，原子提交 `11372d8`。
