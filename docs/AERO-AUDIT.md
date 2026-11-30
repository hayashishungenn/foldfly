# FoldFly 气动物理审查报告（P1 Audit）

> 审查范围（Go 实现路径）：`internal/aero/extract.go`、`internal/aero/model.go`、`internal/aero/integrator.go`、`internal/aero/calibrate.go`（校准 CLI 为 `cmd/tools/calibrate`）。
> Go 迁移映射（G3 启动，路径口径）：`extract.ts`→`internal/aero/extract.go`（翼面并集走 `internal/geomunion/exact.go`）、`model.ts`→`internal/aero/model.go`、`integrator.ts`→`internal/aero/integrator.go` + `internal/aero/empirical.go`、`calibrate.ts`→`internal/aero/calibrate.go` + `cmd/tools/calibrate`、`mass3d.ts`→`internal/aero/mass3d.go`、`polar.ts`→`internal/aero/polar.go`（目标路径，展示型极曲线尚未迁移，仍见 `src/aero/polar.ts`）。映射只表目标路径，实现与验证以 GO-REWRITE-PLAN.md 阶段门禁为准；未迁移模块在下文保留 TS 基线路径，不改历史结论。
> 审查原则：区分几何直接测量量与经验修正项，诚实标注近似与过拟合风险，不以降低测试要求换取表面吻合。

---

## 1. 参数来源分级：几何直接计算 vs 经验/半经验假设

| 类别 | 物理量 / 参数 | 单位 | 来源模块 | 性质说明 |
|---|---|---|---|---|
| **直接几何测量** | 总质量 $m$ | $\text{kg}$ | `extract.go` | $\sum A_i \cdot \text{gsm}/1000$，由折叠多边形面积精确积分 |
| **直接几何测量** | 重心 $\text{CG}(x,y)$、高度 $z_{\text{cg}}$ | $\text{m}$ | `extract.go` / `mass3d.go` | 多层面积/3D 面片加权质心 |
| **直接几何测量** | 翼展 $b$、展开翼面积 $S$、展弦比 $AR$ | $\text{m}, \text{m}^2, 1$ | `extract.go` | 展翼轮廓布尔并集（`internal/geomunion` 扫描线并集）精确测量 |
| **直接几何测量** | 弦长 $c$、浸润面积 $S_{\text{wet}}$、机身侧面积 | $\text{m}, \text{m}^2$ | `extract.go` | 翼面与竖直龙骨轮廓投影面积 |
| **直接几何测量** | 俯仰转动惯量 $I_{yy}$、翼面阻尼二阶矩 | $\text{kg}\cdot\text{m}^2, \text{m}^2$ | `extract.go` | 两点高斯积分 + 纵向二阶矩解析式 |
| **经典气动近似** | 气动焦点 $\text{AC}$ | $\text{m}$ | `extract.go` | 逐条带局部四分之一弦（$x/c = 0.25$）面积加权近似 |
| **经典气动近似** | 有限展弦比升力斜率 $C_{L\alpha}$ | $\text{rad}^{-1}$ | `model.go` | $2\pi AR/(AR+2)$（小展弦比修正近似） |
| **文献实验参数** | 失速过渡 $(14^\circ, 6^\circ)$、失速升力 $0.95$、正面阻力 $1.9$ | $\text{rad}, 1$ | `model.go` | 源自 JFM 2022 §5 平板滑翔机风洞实验（DOI: 10.1017/jfm.2022.89） |
| **经验代理修正** | `enduranceMode` / `penetratorMode` / `distanceGliderMode` 平滑门控 | $1$ | `integrator.go` / `src/aero/polar.ts`（待迁移） | 仅依赖无量纲几何比值（饱满度、$AR$、静稳定余量 $SM$、细长比），不按机型 ID 硬编码；但其中的 `slowEndurance` 高升低阻项（$C_{L,\text{camber}}$ 与有效 $e$）属于**室内微速滞空/上升气流等效代理项** |

---

## 2. 隐式构型门控与过拟合风险评估

1. **无机型 ID 硬编码**：`extract.go`、`model.go` 与 `integrator.go` 均不接收 `planeId`，全部由折叠后的几何特征驱动，换纸张规格（A4 / Letter / A5 / B5 / 正方形）或克重（70 / 80 / 100 gsm）均实时重算。
2. **已知的代理项局限（诚实披露）**：
   - 真实室内滞空纪录（Sky King 27.9 s / Zero Fighter 29.2 s / 现役 31.2 s）高度依赖三维螺旋盘旋轨迹、机翼拱度定型与场馆微弱上升气流；在纯纵向 2D 无热气流平面内，`integrator.go` 通过 `slowEndurance` 的有效拱度升力与低诱导阻力代理项等效体现极低沉降率（$w_{\min} \approx 0.09\text{ m/s}$）。
   - 该代理项虽保持了 C¹ 连续与全网格 240 Hz 步长收敛（960 组用例误差 $<0.05\text{ m}$），但其有效展弦比效率因子远高于经典三维升力线理论上限（$e \le 1$），属于**为了在 2D 平面复现室内滞空时间量级所做的工程等效**。
   - **最小修正策略（本阶段）**：本阶段不破坏已验证的 `FLIGHT_MODEL_VERSION = 2` 与现有分享链接/幽灵机兼容性；通过 `tests/aero-audit.test.ts` 锁定质量、翼载荷、速度、风速、极端攻角与步长收敛的物理单调性，并将上述近似假设在文档与 UI 中明确告知用户。后续若升级至真 3D 盘旋与室内微气流模型，再递增 `FLIGHT_MODEL_VERSION` 替换该代理项。

3. **v4 折痕质量与材质定形通道（2026-11-26，Phase 02，`FLIGHT_MODEL_VERSION = 4`）**：
   - **输入**：`foldQuality ∈ [0,1]` 来自手动折叠落点偏差的归一化评分均值（纯逻辑 `src/fold/interact.ts` 的 `foldAccuracy` / `programFoldQuality`，该模块尚未迁移，保留 TS 基线路径；自动演示与跳过教学的子操作按设计完成计 1；翻面/展开步骤不计分）；`material` 为 Phase 01 材质库的 `MaterialProfile`。
   - **通道（全部为退化方向的工程代理，非实测）**：折痕不齐 → 升力 $\times[1-0.10(1-q)]$、阻力 $\times[1+0.25(1-q)]$，作用于全部机型；材质折痕利落度 × 质量 → 定形保持 `shapeKeep = min(1, q·crispness/crispness_copy)`，缩放 `slowEndurance` 拱度代理、 Oswald 效率（$-15\%$ 满偏）与清洁阻力（$+20\%$ 满偏）。
   - **上界原则**：更挺括的纸不产生超理想增益（`shapeKeep` 封顶 1，激光纸与复印纸在完美折痕下等效）；理想几何是成绩上界，符合「气动参数由几何驱动」约束。
   - **恒等性**：`foldQuality=1` + 缺省材质时全部因子为 1，v3 与 v4 轨迹**逐位一致**；四锚点零漂移（`tests/fold-quality.test.ts` 锁定等价性，`npm run calibrate` 复核）。旧 ghost/分享键内嵌版本号自动归档，不与新成绩混合排名。
   - **边界**：极曲线分析（`computeAeroPolar`）仍按理想几何计算，不携带折痕质量——分析面板展示设计上限；正式比赛使用预设折序（完美折痕）并锁定材质。

4. **v5 侧向物理（2026-11-26，Phase 04，`FLIGHT_MODEL_VERSION = 5`）**：
   - **状态扩展**：纵向之外增加侧向位置 $z$、偏航 $\psi$、偏航率 $r$、横滚 $\phi$、滚转率 $p$ 与侧滑 $\beta$；风成为水平二维矢量（顺风 + 侧风），侧风含确定性正弦阵风（种子相位，仅侧风非零时启用）。
   - **几何推导项**：风标稳定 $C_{n\beta} = \pi \cdot S_{\text{keel,aft}} \cdot l_t / (S \cdot b)$（重心后龙骨面积 × 舵臂，平板尾鳍低展弦比斜率 $2\pi \cdot 2/(2+2) = \pi$）；上反/钟摆恢复 $C_{l\beta} = -1.1 \cdot S_{\text{keel}} \cdot h_{\text{CG}} / (S \cdot b)$（龙骨在重心上方）。
   - **工程估计项（诚实标注）**：偏航阻尼 = 尾鳍附加侧滑项 $-2 C_{n\beta} (l_t/b)$ + 翼面展向侧力阻尼 $-C_{Y\beta}/3$（俯仰阻尼的侧向类比）；滚转阻尼 $C_{lp} = -2.2 \, AR/(AR+1.5)$；侧力系数 $C_{Y\beta} = 1.1(1 + 0.5 \cdot \text{keelRatio})$；惯性代理 $I_{xx} \approx m(b/4)^2$、$I_{zz} \approx I_{yy} + m(b/4)^2$。
   - **全圆周形式**：侧力/风标力矩/滚转激励按 $\sin(\beta)$ 而非线性 $\beta$——小 $\beta$ 与线性一致，倒飞（$\beta \to \pi$，顺风大于空速）处连续归零，消除 atan2 在水平空速趋零时的 ±π 跳变甩转。
   - **3D 机体坐标分解**：攻角/侧滑由空速在机体坐标系（前向/右侧/上方单位向量）中的分解给出，全工况连续；升力方向为机体上方在垂直于空速平面内的分量；横滚使升力按 $\cos\phi$ 竖直、$\sin\phi$ 侧倾。
   - **纵向快速路径**：侧向状态恒为零（无侧风）时走与 v4 **逐位一致**的标量路径——校准锚点零漂移（`npm run calibrate` 复核）；任一侧向量被激发后进入 3D 路径。退化等价由 `tests/lateral.test.ts` 锁定。
   - **审查中修复的缺陷（记录供以后审查参考）**：① 机体右轴偏航分量符号写反导致侧滑恢复变正反馈自旋（测试曾因只断言漂移方向而漏检，已补「风标有界 + 滑翔保留」回归测试）；② 水平空速趋零时侧滑角奇点；③ 渲染时 `activeCross` 常量被投掷闭包捕获导致滑块侧风失效（改动态读取）。
   - **已知限制**：无 measured 上反角（折叠几何展开为平面投影，横滚恢复由龙骨×重心深度代理）；侧向导数无风洞标定；阵风为确定性正弦而非湍流谱；$I_{xx}/I_{zz}$ 为分布代理。

---

## 3. 世界纪录与机型史实口径统一（2026-11 核实）

- **距离世界纪录（现役）**：**98.43 m**（2025-12-28，刘立文及团队，吉尼斯世界纪录）。
- **Mach 5（历史里程碑）**：**88.31 m**（2022-12，Boeing 工程师 Dillon Ruble / Garrett Jensen / Nathaniel Erickson）。由于原机折图未公开，本作中的 `mach5` 明确标注为**X-43A 风格工程近似机型**，而非原机精确复刻。
- **Suzanne（历史里程碑）**：**69.14 m**（2012，John Collins 设计 / Joe Ayoob 投掷，约 9 s）。
- **滞空纪录沿革（明确区分三者）**：
  - **Sky King**：**27.9 s**（2009，户田拓夫）；
  - **Zero Fighter（历史挑战里程碑）**：**29.2 s**（2010，户田拓夫；本作 `data/planes/zerofighter.steps.json` 为工程近似折序（由 `scripts/export-planes.ts` 从 TS 折序导出），原机锁扣未公开完整折图）；
  - **现役滞空世界纪录**：**31.2 s**（2026-02，Rao Chongyi 等团队成员）。
