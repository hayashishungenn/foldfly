# FoldFly 持续开发审查日志

> 记录每轮 R2/R3/R4 审查发现与处理结果。格式：日期 - 任务编号 - 发现/结论。

- 2026-12-02 · 启动检查 · 多子代理/Workflow 通道在本环境不可用（模型配额 400），本轮全程单代理串行，不声称独立审核。
- 2026-12-02 · 启动检查 · Node v26.14.0 与证据链 v26.13.1 漂移，`preflight-cutover` 阻断为符合设计的正确行为，已在 `.nvmrc` 钉选版本。
- 2026-12-02 · 启动检查 · `D:/foldfly-rollback/pre-go-baseline` 本地缺失，G12 切流阻塞（见 DEVELOPMENT-PROGRESS.md）。
- 2026-12-02 · G11-B1/R1 · 曾误读 TS `src/aero/integrator.ts:229` 俯仰通道除数，初版用 `PitchAcceleration` 重标定导致轨迹 1 s 内下潜；改为在 `SolveAero` 内捕获 trim/effectiveRate 并重算配平俯仰力矩后，与 TS 单步逐位一致。教训：移植以 TS 源码为准，不凭记忆重构公式。
- 2026-12-02 · G11-B1/R1 · 曾出现 0.8% 残差，经逐拍 TS/Go 对拍定位到俯仰步首拍发散，`angular_TS/angular_Go = 1.648 = yawInertia/pitchInertia`，证实除数误读；修正后轨迹差 ~1e-13。
- 2026-12-02 · G11-B1/R2 · `solver.go:181` 注释声称俯仰力矩“按 yawInertia 归一”，与代码（`a.PitchInertia`）及 TS:229 矛盾，已修正；`Solution`/`GateValues` 全具名构造，新增字段无位置初始化风险；`crosswind` 全链路（app→game→Simulate→gust/env）一致，无死通道。
- 2026-12-02 · G11-B1/R3-R4 · `fmtcheck` OK / `go vet` 干净 / `go test ./...` 24 包全绿 / `calibrate` 6/6 / wasm 构建 OK；删除已过时 `TestSimulateRejectsLateralPath`（拒测契约由 `TestSimulateCrosswindValidation` 承接）。结论：VERIFY 通过，原子提交 `11372d8`。
- 2026-12-02 · G11-B2/R0 · 七旋钮等价矩阵：grade→shapeKeep 缺口 P0（Go 硬编码 1，换纸无差异）；dihedral 接线缺失 P1（`TrimAero`/`ApplyTrimToFaces` 零调用）；winglet/trailingEdge/foldQuality/springback 与 TS 一致无 sim 效应（TS 亦然：trailingEdge 的 alpha0Offset 被 trimAero 丢弃、qualityForModel 恒 1）；adjustments 缺引擎能力（无 adjustProgram、无编辑 UI）→ 记 G11-C。
- 2026-12-02 · G11-B2/R1 · 初版测试假设两处错：一是臆测 kraft 脆度高于 copy（实测 0.64<0.784，仅 laser 钳位 1），已按实测脆度表修正分组；二是 skyking/news 成绩收缩 3.75× 触发自设 2× 界——核查为 TS 同式必然（耐力构型吃 shapeKeep），公式字符一致且物理合理，改断言为 differs+finite+landed，另加 `ShapeKeep: 2` 钳位单测覆盖 min(1,·) 分支。教训：断言先查数据，不凭材质直觉。
- 2026-12-02 · G11-B2/R2 · 捕获接线后新缺口：比赛选纸 `c.compGrade` 进 match 配置，但初版 `simShapeKeep` 读 `c.grade`——ShapeKeep 恒 1 时代无影响，材质生效后比赛选纸即失效；已修为按 TS `activeGrade` 语义取（官方赛 match.grade、生涯挑战 c.grade、自由 c.grade）。另记 B3/B4：官方赛纸张/克重 TS 取 match.paper/match.gsm，Go 取 c.paper/c.gsm（match 创建快照，可漂移），本任务不修。
- 2026-12-02 · G11-B2/R3-R4 · `fmtcheck` OK / `go vet` 干净 / `go test ./...` 24 包全绿（含新增 shapekeep/simoptions）/ `calibrate` 6/6（默认路径逐位不变）/ wasm 构建 OK。结论：VERIFY 通过，原子提交 `c6d46ff`。
- 2026-12-02 · G11-B3/R0 · 预演快照矩阵：Go 传空 Preview 却承诺虚线预演（P0，主修）；官方赛隐藏预演 render2d 已支持 HidePreview；turn 立即推进致 banner/轨迹错位且可未点下一位再投（TS C-03 类，P0，主修）；Ghost 对比记 G11-E；官方赛纸/克重来源已记 B4。
- 2026-12-02 · G11-B3/R1 · designFly 初版复用 buildSimInput 会仿真错误几何（design steps vs currentFoldState），已改为传参式 `buildSimInput(st)`；render.go 一次误删错误处理已即时恢复（教训：大段替换后必读回确认）。
- 2026-12-02 · G11-B3/R2 · 补两处 TS 对等：designFly/Launch 读数走 EffectiveThrow（比赛中测试设计机也用轮次风）；被 throw 覆盖的滑块按 locks 语义锁定（官方赛风、生涯固定项），禁静默覆盖。纵深：即使投掷门控失效，`RecordThrow` 的同选手同轮重复检测仍是后备。
- 2026-12-02 · G11-B3/R3-R4 · `fmtcheck` OK（一次 gofmt 对齐已修）/ `go vet` 干净 / `go test ./...` 24 包全绿（含新增 snapshot）/ `calibrate` 6/6（B3 未动引擎，仅构造确认）/ wasm 构建 OK。结论：VERIFY 通过，原子提交 `df62fb3`。
