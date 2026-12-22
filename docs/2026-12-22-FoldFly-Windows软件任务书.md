---
title: FoldFly Windows 软件任务书（Godot 3D 场景 + Go 内核 + A4/A3 案例库 + 安装包交付）
type: taskbook
status: approved
version: 1.0.0
updated: 2026-12-22
tags: [FoldFly, Windows 软件, Godot, GDExtension, 3D 场景, 案例库, 安装包]
summary: 把 FoldFly 从网页形态升级为完整可用的 Windows 桌面软件：Go 经 godot-go GDExtension 绑定承载折叠/气动/6DOF/分析内核（物理数值不变），Godot 4.8 只做真实 3D 场景与展示；全部案例只用 A4/A3 纸（7 机型×2 纸种×3 克重基准矩阵 + 深度样本）；以气动+流体力学分项做深度分析；最终以安装包交付并完成原位覆盖升级验收。含架构、场景资产清单、案例矩阵、阶段里程碑与自动运行纪律。
---

# FoldFly Windows 软件任务书

> 一句话：Go 内核不变、Godot 只管场景与展示，用 A4/A3 案例库把气动与流体力学分析做深，最后以可安装、可覆盖升级的 Windows 软件交付。

## 0. 基线与纪律（2026-12-22 实测）

- 仓库：`D:\Projects\foldfly`，分支 main，HEAD `7ce88b5`（上一任务书阶段 0–8 与两轮审计已收尾）。本机工具链：Go 1.27.5 windows/amd64、Godot **4.8.stable.mono**（`godot.cmd` + `C:\Users\Hayas\Apps\Godot`）、gcc 16.2（MinGW-Builds）、clang-format 23.1.7、Node v26.15.0。CI 仍钉 Go 1.27.4/Node 26.13.1，本机版本漂移是已知项，预检 toolchain 拦截属预期，不绕过。
- 可复用资产（全部在册，数值已冻结）：折叠引擎 `internal/fold`（`FoldState.ViewFaces3d` 真实面片）、气动 `internal/aero`（v7 正式模型 + `analysis.go` 极曲线/模态/扫描 + `flight3d` 实验 6DOF 与 14 组验证矩阵）、门面 `internal/flight`（`Request→Prepare→Run`、SHA-256 Digest、固定样本三方对照）、规则 `internal/game/*`（含 Judge 与写入权限表）、纸张目录 `internal/paperdata/paperdata.go:14-20`（a4 0.21×0.297、**a3 0.297×0.42**、letter/square/a5/b5/a6，克重 70/80/100）。
- 机型库：`data/planes/` 7 架——dart 经典尖头机（6 步）、suzanne（11 步）、mach5（9 步）、skyking（19 步）、nakamura（8 步）、zerofighter（19 步）、blackburn（8 步）。
- 硬约束重申：六锚点 target `15/69.14/9/88/27.9/29.2` 与区间不变；`FLIGHT_MODEL_VERSION=7`、`FOLD_ENGINE_VERSION=6`、`FLIGHT_3D_MODEL_VERSION=2`、标签 `f6-a7` 不变；不改 `tests/golden/**`；旧 v6 成绩只读不重算不混榜；气动参数只从几何导出，禁止手调；正式成绩只经 Go 内核产出，Godot 物理只许用于场景碰撞展示，不得改判成绩。
- 执行纪律（沿用全局规则）：单线串行、每阶段一个原子提交检查点（门禁全绿才提交）、GitHub 持续检索（每阶段复核参照集 pushed_at 与许可证）、安装包构建后原位覆盖旧测试版验收（记录旧版→新版、路径、版本、哈希，保留回退版）。Codex 核对进度并写任务书 → Claude Code 按任务书执行自测 → Codex 独立验收的分工不变。

## 1. 架构与技术选型

### 1.1 分层（Go 内核 + Godot 场景，已确认）

```text
godot/                       Godot 4.8 工程（场景、相机、光照、植被/建筑/水、HUD、输入）
  ├─ 场景脚本（GDScript 或 C# 胶水）    只展示与交互，不算气动
  └─ GDExtension 桥（Go）              唯一跨界点，见 §1.2
internal/platform/godot/     桥兼容层（隔离 godot-go 实验 API，纯 Go 侧契约）
  ├─ internal/fold           折叠几何与面片（ViewFaces3d）
  ├─ internal/aero           v7 气动 + analysis + flight3d(6DOF)
  ├─ internal/flight         Request→Prepare→Run 门面 + Digest
  └─ internal/game/*         规则、存档、Judge（纯逻辑，不碰 Godot 节点）
```

依赖规则：`godot/` 不得计算升力/阻力/力矩；桥只传四类数据——折叠面片（顶点/法线/面片 ID/分组）、投掷参数与冻结快照、轨迹样本（`model.Sample` 19 字段投影）、分析结果（极曲线/遥测/阶段/扫描视图）。正式成绩、PB、幽灵、每日最佳的写入路径与现行 WASM 链同构（Judge + 写入权限表），键与编码不变。

### 1.2 Go × Godot 绑定选型（实测结论）

- 路线：**GDExtension + `godot-go/godot-go`**（767★、MIT、2026-10-31 更新，Windows CI 在册）。README 明示：需 Godot ≥4.7、本机已装 4.8 满足；Go 1.27.x（本机 1.27.5）满足；需 gcc 与 clang-format（均在册）。构建要点：`make installdeps` → 用本机 Godot 二进制导出 `gdextension_interface.h`/`extension_api.json` → `make generate` → `make build` 生成扩展 DLL。
- 风险登记（任务书内显式处理）：绑定自报「API EXPERIMENTAL、可能内存泄漏、variant 未全测」。对策：①兼容层单独成包（`internal/platform/godot`），上层只依赖自有契约类型，绑定升级只改一处；②每个跨界类型（面片帧、样本帧、分析视图）写往返单测（Go 构造→Godot 读回→逐字段比对）；③节点与回调生命周期复用已验证语义（保活到 dispose、阶段退出销毁桥、aria 隐藏）；④桥不可用时降级纯 2D 呈现（现有 `render2d` 路径保留），程序不黑屏。
- 版本锁定：Godot 锁定 **4.8**（与本机二进制逐字一致），`godot-go` 锁定到任务书引用时刻的提交（附录 B 登记 SHA），不跟随上游 main；升级须单独走 W1 兼容验证（§7 阶段 W1 退出条件含绑定矩阵复跑）。

### 1.3 与现有资产的复用映射

| 现有能力 | 在新架构中的位置 |
|---|---|
| `internal/fold` 引擎 + `ViewFaces3d` | 桥的面片数据源；折叠步进动画同引擎 |
| `internal/aero` v7 + `analysis.go` | 正式积分与深度分析（极曲线/模态/扫描/阶段） |
| `internal/aero/flight3d`（四元数 6DOF） | 3D 姿态飞行模式内核，独立验证矩阵复跑 |
| `internal/flight` 门面 + 固定样本 | 案例执行与三方对照的唯一通道 |
| `internal/game/*` + Judge | 结算、存档、每日/生涯规则原样 |
| `internal/ui/aero_report.go` | 深层分析面板数值格式层 |
| `cmd/foldflyapp`（WASM） | 保留为回归对照链，不退役（G12 前） |

## 2. 3D 场景建模与资产清单

### 2.1 场景构成（真实 3D，程序化 + CC0 资产组装）

- **室外飞行场（主场景）**：起伏草地地形、跑道与靶线区、水面（河/湖面线）、树木带、远处建筑群、天空与云、风向标与旗帜。相机沿用已验证的四镜头语义（侧视/跟随/俯视/全景），只改呈现不改物理。地形由 `mohsenph69/Godot-MTerrain-plugin`（1028★ MIT）或程序化高度图生成，选一并登记理由。
- **室内滞空场（副场景）**：体育馆尺度空间，显式环境预设（垂直风廓线、顶棚边界），与 Sky King/Zero Fighter 滞空锚点口径在分析面板中明示，不靠调参回填。
- **纸飞机本体**：`ViewFaces3d` 实时网格（顶点/法线/面片 ID/层序），双面纸材质 + 折痕法线阴影（程序化），逐帧只更新姿态；选中面片回传 facet ID 由 Go 校验序号。

### 2.2 资产来源与许可纪律（逐项登记，全部利用或登记不采用）

| 来源 | 许可证（实测） | 用途 | 打包 |
|---|---|---|---|
| `kirbycope/godot-quaternius`（CC0） | CC0-1.0 | 树木/自然道具 | 是 |
| `3dassets-dev/3dassets`（CC0 GLB 包） | NOASSERTION 个别条目需逐文件核 | 草地/建筑小件候选 | 逐文件核验后打包 |
| `Touhid-HZ/shooter-asset-library`（CC0 声明） | NOASSERTION 需逐文件核 | 建筑/车辆候选 | 逐文件核验后打包 |
| `astagename/kenney-dl`（MIT 下载器） | 资产本体 CC0（Kenney） | 下载通道 | 是（资产 CC0） |
| Poly Haven / ambientCG（经 `ikonnow/Assets2Godot`，GPL-2.0 插件） | 资产本体 CC0 | 天空 HDRI、PBR 地面 | 是（插件不打包） |
| `godotengine/godot-demo-projects` 的 `3d/` | MIT | 施工参照（地形/植被/水体示例） | 学做法，不拷资产 |
| `mohsenph69/Godot-MTerrain-plugin` | MIT | 地形插件 | 是（随工程） |
| `Calinou/awesome-godot` | CC-BY-4.0 | 插件总索引（检索入口） | 否（只作索引） |

纪律：**GPL 与 NOASSERTION 未逐文件核验的资产一律不进安装包**；每项资产登记仓库、HEAD 提交（短 SHA）、许可证 SPDX、文件清单与用途，写入附录 B 资产表，执行阶段每轮复核 pushed_at。

### 2.3 场景与物理的边界

场景碰撞（地面、建筑）只影响镜头停靠与落点贴地显示；成绩判定只认 Go 内核的 `LandingPoint`/首次触地语义（现有 `elapsedOf` 口径）。室内场景的上升气流以显式环境预设表达并在结果里标注环境类型，不藏进经验效率。

## 3. 案例库（只用 A4 / A3，全覆盖矩阵）

### 3.1 基准矩阵（42 例）

7 架机型 × {A4（0.21×0.297）、A3（0.297×0.42）} × {70, 80, 100 gsm}。每例固定：机型折序、纸种规格、克重、材质 grade、投掷角度/速度、顺逆风/侧风、种子；输出：几何指纹、Aero 21 标量、距离/滞空/最高/漂移、轨迹样本（30Hz）、极曲线关键点（最佳滑翔/最小沉降/失速）、阶段三分（climb/transition/glide 的时间区间、距离占比、能量损耗）。

### 3.2 深度样本（≥14 例，逐机型至少 2 例）

不对称折痕偏移（左右单侧，如 `2:0` ax=bx=0.008 口径）、边界投掷（0°/75°、最大速度）、侧风 ±4 m/s 与种子扰动、临界失速角附近投掷、大后掠三角类（Polhamus 涡升适用域标注）。样本格式沿用 `FixedSampleSpec`（`internal/flight/samples.go:17-29`）扩容 `tests/fixed-samples/samples.json`，只增不改既有 10 例与期望。

### 3.3 判据

- 方向性：同机型 A4→A3 面积与质量同比例放大、翼载近似不变，滑翔速度与沉降率的变化方向须与解析预期一致；80→100gsm 翼载单调上升、最速与最小沉降速度单调上升。
- 锚点不漂移：dart/suzanne/mach5/skyking/zerofighter 在 A4 80gsm 基准例的距离/滞空与冻结值（dart 11.681638509、suzanne 68.329651285/7.935900528、mach5 88.078846045、skyking 29.357355681、zerofighter 28.979606363）逐位或冻结容差内一致。
- 跨入口：每例在 Go 原生、Godot 内嵌运行、WASM 对照链三处运行，标量差 ≤1e-8（既有口径），样本摘要 SHA-256 登记。

## 4. 模拟与深度分析（气动 + 流体力学）

### 4.1 积分与不变量（回归护栏，每阶段必绿）

固定步长无墙钟、随机只来自种子、同请求重复逐位一致；静止空气能量不增、阻力反向相对风、升力垂直相对风、镜像对称（左右侧风）、伽利略不变、零空速零气动、质量/面积单调性、步长 240→480→960 收敛、非有限输入拒绝。240Hz RK2 正式链与快路径逐位不变（阶段 5 已冻结），本任务书不改数值路径。

### 4.2 流体力学分项（本任务新增深度的落点）

- 阻力账：摩擦（Blasius `Cf=1.328/√Re_c`，Re<5×10⁵，湿面积与形状因子）+ 诱导（`C_Di=C_L²/(πAR·e)`，`e≤1` 由平面形状给出）+ 分离（法向力投影）+ 机身/龙骨项；分项和与 `q·CD` 守恒断言（容差 1e-12）。
- 压力中心与俯仰：Li et al. 2022 动态压力中心结构（`α0=14°、δ=6°`、质心位置决定飞行模式）；俯仰阻尼由展向弦长二阶矩 `∫(x−x_CG)²dA` 推导，替代常量代理（`WingPitchSecondMoment` 的几何出处在分析输出中注明）。
- 雷诺数：全程记录 Re（`ComputeReynoldsNumber`，既有），工作区间约 2×10⁴–3×10⁵，与 JFM 实验 Re（2×10³–4×10³）的适用差在面板与文档中明示。
- 环境：ISA 1976 一致大气（海平面 `rho=1.225`、`nu≈1.4607e-5`）仅供 `baseline-v1` 实验模型；现行混用口径（`1.511e-5`）冻结不动。Dryden 湍流（MIL-HDBK-1797 低空段）只在实验模型启用，固定种子可复现。
- 分类纪律：每项系数标【G】几何导出/【C】经典闭合/【E】经验代理/【P】项目拟合/【U】未定/【X】文档外推，沿用 `AERO-FORMULAS.md` 口径；经验门控（eOswald、clCamber 等）不得在 UI 表述为几何精算。

### 4.3 6DOF 模式定位

`internal/aero/flight3d` 保持 v2 独立版本与实验定位，作为 Godot 3D 姿态飞行的内核候选；晋升默认成绩链的条件（无风对称/侧风镜像/失速/四元数范数/长时稳定/120–960Hz 收敛/独立数据验证/性能预算）逐项验收前不参与正式成绩。

## 5. 开发与测试流程（自动化与持续拓展）

- **自动提交与推送**：每阶段一个原子提交检查点，门禁全绿才提交；只暂存本轮文件（不用 `git add -A`），普通推送前核对仓库、分支 `main`、远端可见性与待推提交清单；提交信息带阶段编号与归因行。Codex 独立验收通过后统一提交（执行者不重复操作）。
- **GitHub 持续检索**：每阶段对附录 B 参照集（旧 19 项 + Godot 侧：`godot-go/godot-go`、`godot-demo-projects`、`MTerrain`、CC0 资产仓、`awesome-godot` 索引）用 `gh api` 复核 HEAD/许可证/pushed_at 与关键文件增量；新发现按「可吸收/不采用+理由」登记，许可证不明或 copyleft 只作线索、源码零复用。
- **测试矩阵**：Go 单测（65+ 文件）→ 固定样本三方对照（原生/内嵌/WASM，1e-8）→ 黄金夹具 `gate-golden` → 校准双段 → flight3d 14 组矩阵 → e2e-g11 回归（67 条）→ Godot 桥往返单测 → 安装包实测（干净安装、覆盖升级、卸载、存档保留、离线冷启动）。每项记录命令、退出码、关键数值与 SHA，写入执行日志。
- **断点续跑**：沿用上一任务书的执行日志与 `/loop` 自驱机制（日志即恢复入口；授权点暂停并标注，继续其他阶段）。

## 6. 阶段里程碑（排满依据，工作量估排非墙钟）

| 阶段 | 内容 | 退出条件 |
|---|---|---|
| W0 基线冻结 | 复跑现行全量门禁；资产与入口矩阵落证；Godot 工程目录与锁定口径定版 | gate 全绿日志在册；附录 B 初版提交 |
| W1 桥最小通路 | `godot/` 工程骨架 + `godot-go` 构建（本机 Godot 4.8 头文件导出）+ 兼容层；面片上传与轨迹回放通路 | 桥往返单测全绿；实验 API 隔离层可被上层单测替换 |
| W2 飞行场场景 | 室外主场景 + 室内滞空场组装；CC0 资产逐项登记打包；地形/天空/水面/植被/建筑就位 | 场景截图对照设计稿；资产表每项有许可与提交证据 |
| W3 案例库 | 42 基准例 + ≥14 深度样本（只增既有夹具） | 三方对照 ≤1e-8；锚点机型数值不变；方向性判据全过 |
| W4 交互全流程 | 选纸（A4/A3）→折叠教学→投掷→3D 飞行→结算→分析面板，在候选安装物上走通 | 一轮完整流程实测记录（帧间隔、结算、面板数值） |
| W5 深度分析 | 流体分项账、压力中心、Re、步频收敛与不变量测试补齐；6DOF 模式验收 | 分项守恒断言全过；不变量矩阵全绿 |
| W6 安装包 | Windows 安装包构建（官方安装版、当前用户、原位覆盖）；旧测试版覆盖升级验收 | 旧版→新版本、路径、哈希、存档保留与回退证据齐 |
| W7 循环完善 | 自我审计轮次（门禁/未测项/异味/文档/GitHub），连续两轮零新增才停 | 审计报告 + 授权点清单（发布、删 TS、G12） |

回退：每阶段按子步提交独立 `git revert`；Godot 桥故障时降级纯 2D 呈现（现行 WASM 链不退役）；安装包验收失败保留上一版可回退。

## 7. 允许修改范围与非目标

- 新增：`godot/`（Godot 4.8 工程）、`internal/platform/godot/`（桥兼容层）、`tests/fixed-samples/` 扩容数据（只增）、本任务书与执行日志、附录资产登记。
- 修改（最小面）：`internal/aero/flight3d`（仅经兼容层调用，不改 v2 数值）、`internal/paperdata`（仅补 A3 克重档位若缺）、`Makefile`（新增桌面构建/打包目标，不动既有 gate 语义）。
- 只读：`tests/golden/**`、六锚点与版本常量、`data/planes/*.json`、现有 WASM 链行为、CI 工作流（改 CI 另行授权）。
- 非目标：不删 TS 与 `pre-go-baseline`、不升版本/不改标签、不放宽容差、不承诺移动端与多平台、安装包不自动对外发布（发布是授权点）。

## 8. 附录

- **附录 A 代码分析结论**：沿用 `docs/2026-12-21-FoldFly-统一气动与分层架构设计.md` 与最新执行记录（P1–P3 已落地项逐条标注），本任务新增的桥接面与场景边界在此定版。
- **附录 B GitHub 参照与资产全表**：旧 19 项（提交/许可证/可吸收性，沿用上一任务书复核口径、每阶段复核）+ Godot 侧新增（`godot-go/godot-go` 767★ MIT、`godot-demo-projects/3d`、`MTerrain` 1028★ MIT、`kirbycope/godot-quaternius` CC0、`3dassets-dev/3dassets` NOASSERTION 逐文件核、`Touhid-HZ/shooter-asset-library` NOASSERTION 逐文件核、`463` 的 CC0 声明与 Kenney 通道、`awesome-godot` CC-BY-4.0 索引），每行附 `gh api` 复核命令与时间戳。
- **附录 C 文献与公式依据**：JFM 2022 §5、NASA TN D-3767（Polhamus Kp/Kv 复核）、Helmbold 斜率、Dryden 低空段、ISA 1976 一致性、Blasius 摩擦、Stengel 纸飞机方程，逐项标适用 Re 域与【G/C/E/P/U/X】。
- **附录 D 自动运行操作手册**：`/loop` 提示词、执行日志格式（阶段/命令/退出码/数值/SHA/未测项/缺口/授权点）、安装验收清单（干净安装、覆盖升级、卸载、存档保留、离线启动）、回退方式。

## 9. 风险与待决

- `godot-go` 实验 API 风险（上游明示）：兼容层隔离 + 往返单测 + 版本锁定；绑定不可用时的纯 2D 降级路径必须在 W1 就验证，不留到 W4。
- Godot 4.8 与绑定头文件必须同源（用本机二进制导出头文件再生成绑定），版本漂移即构建失败，任务书把该步写成 W1 的首个子步。
- NOASSERTION 资产仓的「CC0」是声明不是许可证逐项证据：逐文件核验前不得打包，这会延长 W2 的资产核验工时，已在阶段估时中预留。
- 室内滞空与物理基准的口径冲突（e>1 工程等效 vs e≤1 约束）不因本任务而解：新场景的室内场只作环境预设与展示，锚点口径另行评审。
- CI 的 dual-baseline 失败（tag 未推远端）是既有授权点，不在本任务书内顺手处理；Windows 安装包的 CI 集成（若需）另行授权。
