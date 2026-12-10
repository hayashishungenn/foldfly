# 一纸冲天 FoldFly

目标技术栈:**Go 1.27.4 + WebAssembly(GOOS=js GOARCH=wasm)** 的网页纸飞机工坊与几何驱动气动模拟。

> 全量 Go 重写已于 2026-11-30 立项,路线见 [docs/GO-REWRITE-PLAN.md](docs/GO-REWRITE-PLAN.md)。当前工作树仍是 TS/v6 基线;下列 `npm` 命令是迁移期基线门禁,Go 门禁(G0a 已冻结基线、G0b 已修政策)随 G2–G12 逐步启用;分阶段 Go 验收项是迁移门禁,技术栈唯一门禁仍以 `go-cutover` 为准。

## 本地运行

```sh
npm install
npm run dev
```

## 验证和构建

```sh
npm test
npm run build
npm run calibrate
npm run calibrate -- --sweep
npm run calibrate -- --convergence
npm run aero-report
npm run perf-bench          # 串行引擎基准;可传基线 JSON 比较
npm run flight3d-validate
npx playwright test   # 浏览器端到端(需系统 Chrome)
```

以下为 TS/v6 基线现状（迁移期只读），Go 目标架构见 [docs/GO-REWRITE-PLAN.md](docs/GO-REWRITE-PLAN.md)。

## 纸张材料、折叠精度与调校

纸张采用三层模型:规格(A4/A3/A6/A5/B5/Letter/正方形 + 自定义)× 材料(8 种,含来源与可信度)× 克重;折叠兼容性在开始前预检。手工折痕偏差以真实折痕偏移进入几何(非成绩乘数,FLIGHT_MODEL_VERSION=6),材质定形与调校(左右上反/后缘/结构刚度估计)通过求解器生效;结构分析面板展示左右翼面积/对称度/折层/刚度区间。详见 [docs/MATERIALS.md](docs/MATERIALS.md);`npm run sensitivity` 输出材料敏感性对照。

## 折纸拓扑与三维几何

`src/fold/topology.ts` 提供面片级拓扑追踪(稳定 ID、来源链、层叠索引、折痕记录,与引擎同剖分原语、面积守恒);`src/fold/geometry-out.ts` 输出统一 3D 面片/法向/面积/三角网格供渲染与气动消费;统一几何容差在 `src/fold/geometry-constants.ts`;折叠会话可版本化序列化。展翼新增显式翼根 `openRoot`(支持倾斜翼根)。能力边界与不支持项见 [docs/FOLD-TOPOLOGY.md](docs/FOLD-TOPOLOGY.md)。

## 气动与科学验证

统一气动力求解器(`src/aero/solver.ts`,Phase 02):积分器、极曲线与遥测共用同一纯函数入口;公式审计见 [docs/AERO-FORMULAS.md](docs/AERO-FORMULAS.md),坐标/单位约定见 [docs/COORDINATES.md](docs/COORDINATES.md),校准与独立验证数据分层见 [docs/AERO-VALIDATION.md](docs/AERO-VALIDATION.md)。提供无经验门控的物理基准模型(`model:'baseline'`,不改变 gameplay 版本),结构化环境实验输入(垂直风/密度),实时遥测写入实际积分状态。`npm run convergence` 输出 120/240/480/960 Hz 收敛与计算成本报告。

## 界面语言与已知边界

界面由 `src/i18n/` 提供中文（默认）与英文；右上角语言按钮切换，`foldfly-lang-v1` 记住偏好，`#flight=`/`#design=` 分享链接与语言无关。机型名称、折序步骤、纸张与材质资料、图鉴史料、成就/生涯文案及画布提示均在数据消费点经 `t()`/`tWith()`/`tMeta()` 翻译；纯逻辑层只输出中文默认文案与 `key+vars` 元数据。字典键集合、占位符一致性、反向漏登记与 EN 渲染无中文由 `tests/i18n.test.ts`、`tests/i18n-data.test.ts` 守门。史实里程碑以 `src/game/challenge.ts` 的 `WORLD_RECORDS` 为 UI 唯一权威，与 `src/aero/calibrate.ts` 的物理校准锚点分离。

## 工程治理

缺陷台账、基线数据与架构审查记录见 [docs/GOVERNANCE.md](docs/GOVERNANCE.md)(2026-11-26 治理阶段:DOM 注入修复、投掷配置快照、比赛校验与量化排名、状态机集中化、9 路浏览器端到端)。性能基准基线见 [docs/PERF-BASELINE.json](docs/PERF-BASELINE.json)，用 `npm run perf-bench -- docs/PERF-BASELINE.json` 输出趋势比值；本机连续运行波动可达 ±20%，该比值仅作提示，发布门禁以锚点与全量测试为准。

## 功能与架构概览

0. **自由折纸设计台（`src/fold/freestyle.ts`，Phase 03）**：在任意纸张上点两点画折痕（谷/山、全部层/仅顶层、折后展翼），引擎无法表达的折序会被明确拒绝；设计保存本地、`#design=` 链接分享，产物直接进入几何气动提取与模拟飞行（限自由实验模式）。
1. **真实纸张规格库（`src/paper/papers.ts`）**：
   - 支持 7 种规格：`A4`（210×297 mm）、`A3`、`A6`、`US Letter`（215.9×279.4 mm）、`正方形`（150×150 mm）、`A5`（148×210 mm）、`B5`（176×250 mm），另支持自定义矩形；
   - 支持 3 档克重：`70 gsm`、`80 gsm`、`100 gsm`，附带纪录适用说明。
   - **纸张材质库（`src/paper/material.ts`，Phase 01）**：8 种材质（复印纸/高挺激光纸/铜版纸/折纸专用纸/新闻纸/牛皮纸/书写纸/轻质薄纸）× 克重 → 厚度、紧度、MD/CD 抗弯刚度、各向异性、最小折痕半径、折痕利落度；全部为经验参数库估算（非实测），通过折痕定形保持通道作用于物理，材料差异只允许退化或持平。
2. **七款可交互折叠经典机型（`src/fold/planes/*.ts`）**：
   - **经典尖头机（Classic Dart）**：6 步对称入门折法；
   - **Suzanne（John Collins · 69.14 m 距离纪录）**：11 步宽翼面加厚前缘滑翔机折法；
   - **Mach 5（Dillon Ruble 团队 · 88.31 m 历史里程碑）**：9 步 X-43A 风格工程复刻折法（多折层机头配重、锁头、高机身窄翼展）；
   - **Sky King（户田拓夫 · 27.9 s 滞空纪录）**：19 步大展弦比室内滞空机型折法；
   - **Zero Fighter（户田拓夫 · 29.2 s 滞空历史里程碑，Phase 06）**：19 步工程近似折序（原机锁扣简化），浅机头带配重 + 宽弦机翼，校准 28.98 s；
   - 图鉴每张机型卡附「详情」面板：折序清单、纸张克重×成绩对照、本机个人最佳。
3. **纯逻辑折叠引擎与几何气动提取（`src/fold/`、`src/aero/`）**：
   - 严格无 DOM / Canvas 依赖，支持全栈谷折/山折、局部区域折（`region`）、仅顶层折（`layer: 'top'`）、塞入下层（`tuckUnder`）、翻面（`flip`）、多折痕组合与三维斜翼根展开；
   - `src/aero/extract.ts` 从折后纸层实时积分计算总质量 $m$、重心 $\text{CG}$、展开翼面积 $S$、翼展 $b$、展弦比 $\text{AR}$、四分之一弦气动焦点 $\text{AC}$、俯仰转动惯量 $I_{yy}$、机身侧视面积与浸润面积；
   - `src/aero/integrator.ts` 与 `src/aero/model.ts` 采用 240 Hz 二阶中点法（RK2）积分纵向平面三自由度运动，所有气动配平与阻力极曲线均由无量纲几何特征（翼面饱满度、细长比、展弦比、静稳定裕度）平滑驱动；
   - **折痕质量与材质定形（飞行模型 v6）**：手动折叠的落点偏差以真实折痕偏移进入几何（非成绩乘数），材质折痕利落度通过定形保持通道作用于升阻；完美折痕 + 缺省材质与校准基线逐位一致，折痕质量与材质只允许退化或持平（理想几何是上界）。旧 v4/v5 乘数通道仅保留为 `legacyQualityChannel` 历史对照；
   - **侧向物理（自 v5 起，当前 v6）**：侧滑/偏航/横滚五自由度，风标稳定由重心后龙骨面积×舵臂几何推导；风场升级为顺风+侧风（含确定性阵风），UI 提供侧风滑块与俯视图（弹道投影 + 机头朝向 + 风矢量）；无侧风时逐位复现 v4，校准锚点零漂移。
4. **五组历史标定锚点对照（`npm run calibrate`）**：
   - **经典尖头机**（A4 80g，0° / 20 m/s）：`11.68 m`（参考区间 10–20 m）；
   - **Suzanne**（A4 100g，0° / 28 m/s）：`68.33 m` / `7.94 s`（历史纪录 69.14 m / ~9 s）；
   - **Mach 5**（A4 100g，40° / 28 m/s）：`88.08 m`（历史里程碑 88.31 m，现役 WR 98.43 m）；
   - **Sky King**（A4 80g，20° / 8 m/s）：`29.36 s`（2009 年 Sky King 27.9 s；29.2 s 属 2010 年 Zero Fighter 历史里程碑）；
   - **Zero Fighter**（A4 80g，20° / 8 m/s）：`28.98 s`（工程近似折序，对标 29.2 s 历史里程碑）。
5. **本地锦标赛三项目（`src/game/competition.ts`、`src/game/accuracy.ts`，Phase 07）**：距离赛 / 滞空赛 / **精准着陆赛**（靶线距离由种子确定性生成、同场同靶、距靶偏差低分优排名），Canvas 侧视与俯视均绘制朱红靶线；个人最佳按项目方向（高/低分优）分别保存。
6. **单人生涯模式（`src/game/career.ts`，Phase 08）**：10 关顺序解锁挑战链（距离/滞空/精准/逆风/侧风/材质关），每关锁定纸张与风况、精准关开放角度与力度；关卡种子固定可复现，达标成绩写入本地存档（版本化 + 迁移/重置提示）；全部目标经当前物理校验可达。
7. **成就与纪录墙（`src/game/achievements.ts`，Phase 09）**：11 项成就为幂等纯判定（状态快照 → 解锁集合），数据聚合自自由挑战幽灵/正式赛 PB/生涯存档；生涯主页内置纪录墙（分机型纪录、三项目 PB、成就墙）；里程碑阈值与史实口径一致（69.14 m / 88 m / 20 s / 29.2 s）。
8. **渲染、音效、挑战赛与分享（`src/render/`、`src/game/`、`src/audio/`）**：
   - **三维视图（`src/render/flight3d.ts`，Phase 05，可选）**：Three.js WebGL 展示折叠完成态纸面网格、3D 弹道与姿态（拖拽轨道 + 滚轮缩放）；按需动态加载代码分包，WebGL 不可用自动回退 Canvas 2D；渲染层只消费纯数据，不反哺物理。
   - 遵循 `docs/DESIGN.md`「作业本 × 航空图鉴」视觉规范；
   - 支持距离挑战（88 m）与滞空挑战（29.2 s）、本机最佳幽灵机同屏重放、破纪录纸屑雨动效、URL `#flight=` 确定性配置分享及 Web Audio 程序化折纸/风声/落地音效。

---

## English

FoldFly is a browser-based paper-airplane workshop with a geometry-driven aerodynamic simulation. The current working tree is the TypeScript/v6 baseline; a full Go 1.27 + WebAssembly rewrite is in progress (`docs/GO-REWRITE-PLAN.md`).

Highlights:

- Paper library: 7 sizes (A4, A3, A5, A6, B5, Letter, square) plus custom rectangles, 3 weights and 8 material profiles.
- Fold topology: valley/mountain folds, region folds, top-layer folds, tuck-under, flip, explicit wing roots and 3D facet output.
- Aerodynamics: one solver drives integration, polar curves and telemetry; 240 Hz RK2 longitudinal flight plus lateral wind/yaw/roll channels.
- Seven interactive classic models, a free-form design bench, and Chinese/English UI.

```bash
npm install
npm run dev
npm test
npm run build
```
