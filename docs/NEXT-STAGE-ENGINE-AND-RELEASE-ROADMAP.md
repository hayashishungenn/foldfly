# FoldFly 下一阶段总任务书：Go 切换、三维折纸、真实飞行与竞赛发布

> 编制日期：2026-12-11；审查基准 main：39e3afe103282c945489007a8c98c1126eff81be。
> 本文是下一阶段实施规格，不是已完成记录。与 AGENTS.md、GO-REWRITE-PLAN.md 的现行门禁共同执行；冲突时先完成规范评审，不得绕过门禁。仅本文授权的功能范围内开发；不自动 push、不擅自打标签或删除历史。
> 目标用户：喜欢折纸飞机、研究折法、参加距离/滞空/精准赛的普通玩家。保持静态网页、无服务器、中文/英文，电脑和手机可玩。不要把游戏扩展为航空工程软件。

## 1. 基准与真实问题

### 1.1 已核实事实
- [AGENTS.md](../AGENTS.md) 明确 Go 1.27.4、GOOS=js GOARCH=wasm、stdlib-only 业务核心、Canvas 2D 默认与薄 Three.js 桥；[go.mod](../go.mod)、[package.json](../package.json) 固定迁移工具链，现有 three ^0.187.0、Node 26.13.1，实际安装版本以 lockfile 为准，不升级。
- [GO-REWRITE-PLAN.md](GO-REWRITE-PLAN.md) 记录 G0–G9 完成、G10 逻辑完成但 E2E 未全、G11 约 25 条业务用例、G12 未开始。README 仍主要描述 TS/v6。不能把 Go 源文件存在等同于功能接线完成。
- internal/fold、geomunion、paper、aero、aero/flight3d、game/*、render2d、app、audio 已有纯 Go 模块；data/planes 含七种机型（Dart、Suzanne、Mach 5、Sky King、Nakamura、Blackburn、Zero Fighter）。保留原有黄金夹具和模块成果。
- TS/v6 已有引导折纸、自由设计、材质、侧风、三项目比赛、生涯、成就、机库、分享、Three.js 可选视图；Go 应用必须逐项对齐。
- [历史 evidence](../build/cutover-evidence/e2e-30.json) stats 为 30 expected、0 unexpected/skipped/flaky，是旧 TS 套件；[v7 六锚点报告](../build/cutover-evidence/v7-calibrate.txt) 6/6 OK，是已提交历史产物，不能证明 HEAD 当前通过。负例目录不是通过证据。
- [最新 CI](https://github.com/hayashishungenn/foldfly/actions/runs/48458475538) conclusion=failure；[全量 gate job](https://github.com/hayashishungenn/foldfly/actions/runs/48458475538/job/148852537841) 在 Full migration gate 失败；[双基线 job](https://github.com/hayashishungenn/foldfly/actions/runs/48458475538/job/148852538147) 在 Verify frozen fixtures and data exports 失败，preflight skipped。前一运行 46854567533 亦失败。尚未定位具体失败日志根因，禁止猜测为 CRLF、权限或工具链。执行者必须获取日志定位。

### 1.2 代码证据与整改优先级
| ID | 位置（以基准提交为准） | 观察 | 级别 |
|---|---|---|---|
| B01 | internal/check/version_test.go、internal/game/game.go、cmd/foldflyapp/gameflow.go | 内核 f6/a7，业务 CurrentTags 仍 f5/a6，Go throw 使用 Go aero.Simulate，share/PB/ghost 使用旧标签。迁移期可以存在内部探针，但不得向正式用户写错代成绩 | P0 |
| B02 | cmd/foldflyapp/gameflow.go:42–116 | simulate 只传 angle/speed/wind；侧风以 crosswind×duration×0.25 事后估算；onLanding 再用可变 c.cross 计算。不能作为真实侧风轨迹/精准落点 | P0 |
| B03 | 同上；cmd/foldflyapp/ui.go:188–410 | UI 可修改 angle/speed/wind/crosswind/grade 等；throw 未显式冻结完整参赛构型，实际 simulate 只传克重给 Extract。须确认材料、调校、实际折痕进入物理而非仅 UI | P0 |
| B04 | cmd/foldflyapp/ui.go:188–410、render.go:248–355 | 当前 Canvas click 只处理 design；设计折痕固定 valley/all，吸附主要为中心及 0.01m 网格；sound、fold-auto 分支仅设 notice，fold-redo 直接 step++。迁移需真实行为而非测试按钮 | P0 |
| B05 | internal/app/machine.go、cmd/foldflyapp/ui.go | 存在纯状态机，但 controller 多处分散 c.stage 赋值；验证实际入口是否经过唯一转移和会话清理 | P0 |
| B06 | cmd/foldfly/web/three-bridge.js、Makefile | G2 仅 WebGLRenderer 构造与 dispose 探针；build-app 不复制 Three.js vendor，不能把探针当作实际 3D 场景 | P1 |
| B07 | scripts/preflight-cutover.cjs:156,250–262；.github/workflows/go-migration.yml | 30/30 预检当前明确验证 legacy suite；必须增加 Go 业务路径独立验证，防止 TS 报告替代 Go 验收 | P0 |
| B08 | docs/PERF-BASELINE-go.json | 79.3ms / 约 2MB / 3.33ms 属 G2 spike，native 指标未测、阈值 draft；正式应用预算不能引用尖刀冒充实测 | P1 |
| B09 | cmd/foldflyapp/render.go、gameflow.go、hangar.go | 自定义设计、机库、成绩保存已有接线，但须核对版本、纸材/调校快照、非法折形、失败提示与旧档隔离。按测试证明缺陷，不预设所有实现有错 | P0/P1 |

先处理 B01–B05、B07 与 CI，再做体验。禁止同时重写 Go、换引擎、改物理参数和 UI，导致问题无法归因。

## 2. ADR-001：唯一底层架构选择

选择 **Go 自研折纸几何/气动/竞赛核心 + Go WASM + DOM UI + Canvas 2D 权威降级渲染 + Three.js WebGL 三维表现**。
- Go 内核负责纸张、折痕、层序、几何、材料、质量/惯量、求解、碰地、裁判、持久化 schema、时间和 RNG；渲染没有决定成绩的权力。
- Three.js 只维护 mesh、相机、灯光、材质、插值后的姿态、选取 raycast；通过薄桥消费 Go 的数据，不在 JS 重写折叠、气动、比赛规则。
- 正式切换前遵守 Canvas 2D 默认约束；3D 经验证后作为用户可选模式，若要默认 3D 必须单独修订 AGENTS.md 并有实测依据。禁止新增 React、游戏引擎、生产物理依赖；沿用锁定版本。
- 现有纵向/侧向模型作为正式玩法基准，6DOF 作为实验模型单独版本化和成绩隔离。通过实测、收敛、独立验证后再决定正式采用；不把三维画面和六自由度物理绑定成同一个开关。

| 候选 | 决策 | 对本项目的理由 |
|---|---|---|
| [Three.js](https://github.com/mrdoob/three.js) MIT | 采用 | 动态 BufferGeometry、相机、WebGL2、场景图；现有 TS/Go 探针与 vendor，最小迁移 |
| Canvas 2D | 保留 | 无 WebGL 环境可用；基准轨迹与测试稳定；折纸空间感有限 |
| [Babylon.js](https://github.com/BabylonJS/Babylon.js) Apache-2.0 | 备选不引入 | 有完整渲染/交互/物理集成，但重做薄桥及现有渲染收益不足 |
| [Ebitengine](https://github.com/hajimehoshi/ebiten) | 不采用 | Go/WASM 兼容但主攻二维；会替换现有 DOM/Canvas 路线且新增运行依赖 |
| [Godot](https://github.com/godotengine/godot) | 不采用 | 适合独立游戏但网页 Compatibility/WebGL2、现有 Go 内核接入和迁移成本不合适。[Web 导出限制](https://docs.godotengine.org/en/stable/tutorials/export/exporting_for_web.html) |
| [Rapier](https://github.com/dimforge/rapier/tree/master/typescript) | 不采用 | 通用刚体碰撞不能直接求解折纸层序/低雷诺数升阻；另加 WASM 与双物理权威。旧 rapier.js 仓库已迁移；[确定性条件](https://www.rapier.rs/docs/user_guides/javascript/determinism/) |
| GPU/FEM 折纸求解 | 延期 | 多折痕耦合、碰撞、厚度和材料需独立验证；会破坏当下确定性与轻量目标 |

### 2.1 数据流与边界
输入 → app 状态机 → fold/replay + paper instance/trim → 唯一几何输出 → aero extract/solver → 不可变 Flight/ThrowSnapshot → competition/career/ghost → render adapter → Canvas/Three。所有模拟量用既有 COORDINATES.md 的 SI 及坐标约定；相机坐标转换只在 adapter；不要自行定义第二套符号。版本与单位写入接口文档。
建议新增的接口名仅为设计草案，执行者先找现有同类结构、复用，不强制新文件。RenderSnapshot 包含 frame/session ID、geometry revision、mesh vertices/indices/normals/facet IDs、pose/trajectory、环境与主题；不可变输入、批量跨 WASM 边界。允许 JS raycast 返回 facet ID 和局部坐标，由 Go 复核。不传可变内部引用、不逐顶点逐帧跨桥。轨迹每次投掷生成一次；只传增量帧姿态，按需重传网格。现有模型不支持的数据明确禁用并说明，禁止空对象或静默近似。

## 3. 外部项目参考与复用任务

下列项目为方法参考。工程师先读取 LICENSE、README、真实文件树、对应实现与测试，记录固定 commit SHA、许可证、复用方式、验证结果至 docs/ENGINE-REFERENCES-REVIEW.md（拟新增）。不得搬运未知授权素材、复制 GPL 代码到不兼容项目，不凭名称编造模块。只复用必要部分，独立实现优先。
| 项目 | 研究内容 | 本项目落点 |
|---|---|---|
| [Origamio](https://github.com/hannesgao/Origamio) | 角点到点折叠、任意直线、端点吸附、层序、3D 约束视图 | 手动折纸、吸附、折痕预览、可逆动作；不复制复杂自由形求解器 |
| [paperfold-lab](https://github.com/TaoweNlin/paperfold-lab) | 3D 工作台、面片/层组、单层折叠、铰链、存档与重演 | 交互操作及视图生命周期；不迁移 React |
| [OrigamiSimulator](https://github.com/amandaghassaei/OrigamiSimulator) | GPU 同时折痕求解、山谷折、应变可视化、FOLD 导入 | 折纸理论、调试对照；不引入 GPU 求解作为正式引擎 |
| [FOLD](https://github.com/edemaine/fold) | vertices_coords、edges_vertices、edges_assignment、faces_vertices 等交换结构，[规格](https://github.com/edemaine/fold/blob/main/doc/spec.md) | 后期可选导出折痕图；不替代当前分享/设计 schema |
| [Rabbit Ear](https://github.com/rabbit-ear/rabbit-ear) | 折纸计算、几何算法、FOLD 数据 | GPL-3.0 参考原理，禁止无审查移植 |
| [Paper Plane](https://github.com/pratyushshivam/paper-plane) | 拖拽投掷、每日确定性场景、三次取最好、跟随相机、结算回顾 | 比赛手感与回放；正式赛离手后不得操控，不照搬其空中控制 |
| [paper-toss](https://github.com/jmeguira/paper-toss) | Flick 手势、触屏反馈、投掷计分 | 输入采样、指针取消、蓄力 UI；不照搬解析假轨迹 |
| [suzanne-paper-plane-lab](https://github.com/Sonville/suzanne-paper-plane-lab) | 纸机三维视图、侧视/跟随/全景、慢动作 | 相机和 HUD；不照搬配重或侧风近似 |
| [PaperAirplaneSim](https://github.com/charlestytler/PaperAirplaneSim) | 纸飞机纵向动力学参考 | 独立对照模型、非授权代码不复制 |
| [Three.js](https://github.com/mrdoob/three.js) | 动态几何、Raycaster、相机、dispose、WebGL context lost | 薄渲染桥与可回收资源；查锁定版本 API |
| [JSBSim](https://github.com/JSBSim-Team/jsbsim) | 飞行动力学的坐标、力矩、仿真/输出分离 | 作为架构参考，不导入其固定翼数据库或 C++ 运行时 |

外部项目阅读并非全部已逐文件完成。本次已核实 Three.js、Babylon、Ebitengine、Godot、Rapier、Origamio、FOLD、OrigamiSimulator 的项目/文档；其余列为后续研究目标（此前已有 README 调研的项目仍须固定新版本）。不以 stars 数量代替可运行性。

## 4. Phase A：G11 收口与 CI 根因（P0，阻断后续）

A01 基线：git status --short、git branch --show-current、git log、git diff，阅读 AGENTS/BRIEF/PLAN/GO-PARITY/GO-REWRITE-PLAN/GOVERNANCE/坐标、材料和折纸/3D 验证文档。记录 HEAD、Go、Node、npm、Chrome、OS；使用 npm ci，不改 lockfile。核对实际版本及 Go wasm_exec.js 来源。
A02 从最近失败 Actions 日志与 artifact 定位最早非零命令，复现 make gate-golden、make gate-go，检查冻结夹具字节、权限、导出一致性、CRLF、跨平台 shell、工具链、退出码；每项是待排查假设。修根因，不能刷新黄金数据来掩盖差异。若基线确有问题，记录最小证据与审批；不得放宽容差。保留原失败报告。
A03 建立 TS 与 Go 功能对照矩阵：每一可见功能列原实现、Go 实现、缺失项、E2E 证据；以 e2e/smoke.spec.ts 和 e2e-g11 为起点，不依测试数量推断。逐项检查机型选纸/材质/纸张预检、手折拖回取消、自动/撤销/重做、草稿恢复、折痕偏差、自定义设计及吸附、机库导入导出/双标签、风场/侧风、三种比赛、PB、人生涯、成就、回放、分享、语言、键盘/移动、音效、3D/2D。
A04 执行状态机接线：internal/app.Machine 与 controller 选唯一权威；把分散 stage 赋值收口到合法转移；区分 workshop/design/ready/playing/paused/settled/match/career。每次开始、取消、切页、切语言、重赛、重放统一清理 RAF、计时器、指针捕获、临时预览、音效；visibilitychange 暂停，回来继续且不重复落地。会话 ID/throw ID 拒绝过期回调。动效与 reduced motion 不修改几何和成绩。
A05 迁移缺少的 TS 原语（先检查已有 Go 等价实现）：fold/interact、snap、adjustments、freestyle、flight-check、history-io、animate、geometry-out、diagnostics/polar、throw-control、camera。保留已实现的纯模块；不要重新创造平行系统。复杂折序明确能力边界；paper instance/grade/trim、标准折和自定义折走统一合法几何输出。
A06 完成音频接线：复用 internal/audio events/spec，用户手势解锁 WebAudio、mute 持久化、折叠/出手/风声/落地音、暂停停止；不能只有提示文字。设备拒绝音频时显示状态，游戏仍可用。补齐 i18n，禁止英文界面中文漏译，翻译不改业务签名。
A07 真实 Go E2E：在 e2e-g11 新增功能映射而非重复按钮测试。至少覆盖旧版 30 个语义路径（逐项映射，可增加）；0 skipped、0 flaky、0 failed。必须由 ./cmd/foldflyapp 构建的 WASM 页面跑，核验产物 hash/运行标识、版本、URL 和 testDir，禁止借用 legacy evidence。特别测试 320px、44px 触控、低帧率、系统 reduced motion、输入中切语种、storage 拒绝、损坏链接、双标签、WebGL 失败。
A08 独立发布证据：preflight schema 升级/分字段分别记录 legacy30 与 Go30、候选 SHA、构建 wasm SHA256、toolchain、golden manifest、CI run ID、时间、结果；负例：错误 testDir、旧 commit、缺一项、skip/flaky、伪造版本、篡改 hash 必须失败。旧 evidence 保留为历史。
A09 Gate：make gate-golden、make test-go、make build-app、make gate、旧版 npm test/build/e2e 迁移期保留；记录真实输出。先保证连续两次 CI 全绿且 Go 路径齐备，再进入正式切换评审。

## 5. Phase B：唯一飞行会话、版本与比赛公平（P0）

B01 投掷快照：采用现有 model/game 类型或补齐单一不可变结构，包含 sessionID、throwID、player/round、plane/自定义版本、foldProgram/signature、真实 folded geometry revision、paper size/gsm/material、trim/折痕偏差、环境种子、angle/speed/heading、wind/crosswind、target、solver version、fold version。生成后一次冻结；模拟、画面、落点、分享、ghost、比赛记录都消费快照。禁止 onLanding 从当前滑块重取参数。
B02 统一物理：复核 TS/v6 侧向求解与 Go internal/aero 的真实 API。把实际横向风、偏航、横滚、侧向位移接入求解（或明确该模式未对齐、阻止正式记分直到完成）；去除事后 crosswind×duration×0.25 作为正式成绩通道。姿态与轨迹、精准落点、遥测必须同一结果。覆盖 0 风、±侧风、顺逆风、种子阵风、不同纸张材质/调校；镜像、符号、单位正确。材料若尚未支持必须显式限制，不能 UI 可选但模拟忽略。
B03 版本：迁移探针禁止写正式 v6/v7 可比记录；正式候选 build 使用 f6/a7 专用命名空间验证，旧 f5/a6 只读归档；G11 正式入口翻转与 CurrentTags/签名/FNV、存档路径、写入测试、UI 标签同一原子提交；3D 保持既有独立版本政策，不用 3D 视图开关改变排名。禁止把旧成绩重贴新标签或静默覆盖。所有 archive 原文可导出，迁移失败提供理由。
B04 裁判：三项目沿用 internal/game/competition 和 accuracy 的统一规则。比赛默认三回合（保留既有合法可配置轮数）；1–4 本地玩家、同轮同环境及靶线，固定比赛纸张/材质、锁定参赛机型和实际折形；禁止中途更换或重掷覆盖本轮。距离/滞空取最大，精准取最小实际落点误差；使用既有量化/transitive 排名规则；非有限数、未落地、未过起飞线等按规则无效，重放不重复记分，退出/刷新明确策略。自由实验、正式赛、生涯、6DOF 实验 PB 完全隔离。
B05 落地：统一停止条件与首次有效地面交点插值；duration/position/height 与实际采样一致；超时明确无效；帧率与播放速度不能决定成绩。正式赛离手后不可控制机翼、方向、风。保持当前算法为基准；如改变落地定义或物理需独立审批、模型版本、记录隔离与回归。
B06 校准：六锚点 target/冻结值/容差严格遵守 GO-REWRITE-PLAN。历史目标与世界纪录不混为一谈；Mach 5/Zero Fighter 工程近似标注，当前纪录数据以官方核实为准。记录 P-01 和全网格收敛，现有 56,700 经验网格、3D 矩阵、折形/几何黄金夹具不删除。不得仅靠匹配纪录证明真实性。
B07 6DOF 实验：以 internal/aero/flight3d 为候选，核对四元数、惯量、分布力、重力、速度相对空气、坐标约定、固定 dt，复用 flight3d-validation。做无风对称、镜像侧风、静止/高速/失速、非有限输入、四元数范数、长时间数值稳定、120/240/480/960Hz 对照；对每个异常报告根因。先提供明确的实验模式与独立成绩，待有独立数据/验证后评审是否升为默认。不要为制造精彩飞行增加不守恒力。
B08 验收：Go native/WASM 同输入按现有 A/B/C 级容差通过；冻结快照后任意 UI 变化不能改变成绩；同种子可复现；从旧档只读恢复无污染；重复事件、回放、切页、重开都不重复记录。

## 6. Phase C：三维折纸工作台（P1，保持原内核）

C01 先完成 Go Canvas 2D 交互对齐。以 Dart 完整逐步折纸为最小垂直切片，再覆盖所有七种机型。使用 Pointer Events（down/move/up/cancel/lostcapture），区分纸面拖动、画折痕、镜头、滚轮、触屏双指，防止页面滚动冲突。坐标使用实际 rect/DPR 与原逻辑映射；键盘可完成每步。禁止仅按钮加一步冒充手折。
C02 引导：纸面高亮可动层、折痕、箭头、目标区域；拖纸角/边到目标，吸附可配置且与当前缩放/物理单位一致；过程只预览，合法 release 后提交，取消回到原状态；允许可验证的真实折痕偏移（保持旧版语义）。多折痕步骤拆可操作子步骤但最终折形与标准程序一致，支持山谷、翻面、顶层、塞入、展开；超能力步骤说明而非替换中间图片。
C03 自由设计：统一角点/边/中点/交点/折痕吸附、谷山折、顶层/全层选择、撤销重做、重新展翼。折痕长度、有限值、纸面范围、面片数量、层序、面积、拓扑连接、合法机翼、重心与惯量预检；不可飞时明确原因。任意折叠仅在当前引擎能力范围内，不承诺一般刚性可折性/无碰撞。非法动作事务性拒绝，不改变历史。
C04 几何权威：复用 internal/fold 的来源 ID、层叠顺序、几何原语与 paper trim。统一 mesh 生成（三角化、面法线、双面、稳定 ID、分组、坐标转换），几何应同时供气动与渲染；只允许视觉纸厚/层偏移，不反哺面积、质量、翼展。确保折叠面积守恒、非退化、镜像/坐标、选中层正确；保存可回放的 fold action，不保存 GPU 对象。
C05 三维薄桥：先审查 cmd/foldfly/web/three-bridge.js 和 src/render/flight3d.ts；在真实 foldflyapp 入口集成，不停在 G2 probe。按锁定 API 实现初始化、set geometry、更新 pose、相机/resize、hit test、dispose、context lost/restored；相对 URL 支持 GitHub Pages 子路径，不依赖 CDN、不要 /vendor 绝对路径导致部署失败。默认 2D，3D 按需加载，失败明确提示并保留同状态的 2D。
C06 动画：沿真实折痕轴旋转选中的几何面片，角度/进度由 Go 会话驱动；区分山谷折和正反面，层序遮挡、折痕阴影、可见层。预览 0%/100% 与真实提交前后网格匹配；检测明显穿插并明确局限，不能假称物理厚纸碰撞已解决。支持顶视/侧视/等轴测/轨道视角、一键归位、缩放限制。镜头操作不提交折叠。
C07 纸感：沿 DESIGN token 使用纸张色、细纹理、折痕线、合理粗糙度、双面材质、柔和桌面阴影；不同材料的视觉属性与物理参数来源分开。严禁把外部品牌/名机未经许可的图文作为默认素材。动态几何在 geometry revision 时更新；尽量复用 buffer/material，dispose 旧对象。
C08 验收：Dart 从空白纸开始鼠标和触屏手动完成、撤销/重做/中途刷新后恢复；标准操作最终几何与纯引擎重放等价；其他六机型完成逐步和自动流程；设计台折错不写存档；2D/3D 切换、WebGL loss、语言切换不丢草稿；在真实手机或明确记录的移动仿真下测试。

## 7. Phase D：三维飞行赛场与游戏手感（P1）

D01 投掷：复用 TS throw-control 行为并移植纯 Go 参数映射；拖拽蓄力、松手出手，力度/角度映射与滑块等价；触屏/鼠标/键盘可操作。设置合法范围、死区、拖出/多指/取消/意外 release、一次投掷 token；正式赛不显示完整落点预测，练习模式允许。不要将手势采样时间作为隐藏加成。
D02 赛场：一个室内标准场（无风、统一标尺），一个室外练习场（顺逆/侧风）。使用简洁地面、起飞线、距离/靶线标记、方向指示、纸飞机几何本体，视觉环境与模拟环境分离；无随机碰撞障碍影响比赛。先做好纸飞机和空间尺度，不做开放世界。
D03 镜头：侧视、跟随、全景、俯视；相机平滑跟随与预测构图，接近地面/落地拉远显示完整轨迹；比例尺真实一致。仅插值实际采样姿态和位置，不重算轨迹；Ghost 用兼容历史样本渲染，不做同屏碰撞。正式赛显示简洁实时距离/高度/时间/风/轮次，落地后显示实际成绩与有效状态、个人最佳、可回放慢动作。
D04 音效及反馈：折叠声音、出手、风声、落地、破纪录反馈；使用现有 WebAudio 事件。低性能/静音/减少动效适配；无付费、开箱、升级数值、可操控加速等脱离折纸比赛的机制。
D05 结算 UX：结果→看回放→调整折形/纸张或再投；支持同构型对比两个有效结果，解释变量变化（一次只改一项）、当前模型局限。高级物理分析默认折叠，保持现有资料可访问。正式比赛不能借返回练习入口绕过回合限制。
D06 验收：真实 Go 求解数据驱动 2D 与 3D 同一 flight ID；相同输入渲染开关/窗口/DPR/播放速率改变不影响样本与成绩。连续 20 次投掷/切模式不泄漏 RAF/监听器/WebGL 对象，录制 UI 交互证据。负侧风与精准靶线正确对齐，落地动画与首次落地时刻一致。

## 8. Phase E：比赛内容与长期玩法（P2，完成核心后）

E01 仅保留三条主入口：折纸工坊、自由试飞、正式竞赛（生涯/机库/纪录墙归入次级入口）。首次 3–5 分钟可完成 Dart 折叠与一轮试飞，熟练用户可跳过教学。现有玩法不得无授权删除。
E02 比赛组织：标准距离、滞空、精准；本机 1–4 人三回合默认配置；结果榜/回合记录/并列/无效/重新开赛，允许自由模式改折法。沿用现有生涯十关与成就十一项，先验证可达与版本隔离，不盲目增加关数。
E03 自定义机型参赛作为后续独立实验：冻结设计 hash/纸材/裁判版本，统一合法性预检、公平规则和同场比较；不允许无验证的自定义数据直接进入标准机型排行。未完成时保持现有自由实验限定。
E04 每日挑战可选：UTC 日期+规则版本生成确定性 seed，同日相同参赛条件；无需后端；分享为可复现配置，明确本地成绩非全球可信排行榜。共享链接经过重算和签名/版本检查，严禁信任输入的成绩字段；不同引擎版本仅历史展示。
E05 机库：纸张/折序/版本/调校及来源，保存多个方案、显式重命名/复制、预览、比较、导入导出；坏数据隔离、双标签合并、配额/拒绝写入明确反馈；保留旧档原文。可选 FOLD 导出先做只读折痕交换并测试合法 schema，不承诺通用 FOLD 导入或任意 3D 反求折序。

## 9. Phase F：性能、安全、发布和 G12（P0 发布门禁）

顺序要求：A/B 完成后执行 G12 切换预检，若 C/D 包含 G11 必要能力（旧版 3D、手折、音频等），这些子项必须提前完成后才能切换；额外增强可在切换后实施。不要以未来新增功能无限推迟最小等价发布，也不要为切换删功能。
F01 性能：重新测真实 foldflyapp native/WASM、冷/热加载、压缩与未压缩体积、首帧、交互 p50/p95、复杂机型/极限自定义折形、计算和渲染分别计时；基于 docs/PERF-BASELINE-go.json 的草案重新冻结候选阈值，不能将 300fps 尖刀当作真实游戏。建议目标（待基线确认，不自动变成硬门禁）桌面 60fps/移动 ≥30fps；在明确硬件/浏览器/DPR/场景及至少 5 次重复下报告，首帧和单次模拟量化。若 WASM 同步计算阻塞主线程，先缓存不变几何、避免重复求解、批量命令；只有测量仍不达标才评估 Worker 架构，保持纯 Go 权威。
F02 资源：仅一次 RAF；暂停/卸载取消；复用几何与材质；context loss 重建，旧 GPU 资源销毁；限制自定义输入字节/面片/折痕数/采样数，边界以现有规则和测量确定。无第三方 CDN 运行依赖；第三方许可和素材署名；不输出任何密钥。
F03 安全：URL/hash、机库、名字/导入 JSON 统一入口验证，有限数、范围、版本/签名、长度、嵌套、恶意 HTML、存储配额/禁用；DOM 使用安全转义/文本节点；异常不可吞，错误提示具体且不破坏原始数据。
F04 真正静态交付：一个明确生产入口，wasm 与 wasm_exec.js 同工具链；正确 MIME、相对路径、缓存版本与 404 提示；直接访问子目录、硬刷新、无 WebGL、Safari/Chrome/Edge/Firefox 实测（不能运行的列未验证）。提供最小离线加载说明，不额外引入 PWA 缓存复杂性。文档准确说明 Go 启动命令、TS 历史入口、构建产物位置，切换后更新 README/AGENTS。
F05 全量门禁：make gate-golden（冻结 manifest、字节与 v7 A 级）；make test-go（fmtcheck/vet/test）；make build-app；make gate；make calibrate-go；make flight3d-validation；旧版 npm test/build/e2e 在迁移期保持；Go E2E 独立 30/30 以上。按 GO-REWRITE-PLAN 原收敛与性能门禁、回滚包 SHA256、pre-go-baseline 标签与实证检查。Windows 和至少一个非 Windows CI/本地环境分别验证（若 CI 新增需单独最小改动）。
F06 G12 原子切换：确认连续两次真实 CI 全绿、双基线及 v7 签名/FNV、Go 业务路径、版本隔离、六锚点、性能、无 P0、回滚包与 tag 重建证据；独立审阅并获得切换授权后，才切生产入口、移除不再需要的 TS 运行资产、按现有计划打 go-cutover。Playwright 驱动和只读黄金夹具不因 TS 退役被误删。不得删除历史 tag/回滚包。历史证据与新发布证据区别标注；不得以提交文档等同发布。
F07 回滚：保留前一发布产物/入口和完整历史；任何门禁失败、档案污染、无法打开、物理不一致即停止发布。若已切换且需回退，明确版本隔离并经用户授权采用可审查 revert/重新部署旧产物，不 reset --hard 或重写历史，不覆盖新旧存档。

## 10. 测试矩阵与每阶段退出条件

| 类别 | 重点 | 通过标准 |
|---|---|---|
| 折叠几何 | 七机型×支持规格；手动/自动；面积守恒、层序、重放、撤销 | 既有黄金容差；合法操作等价，非法操作无副作用 |
| 纸材/调校 | 克重、厚度、材料、折痕偏移、左右翼 | 几何/参数真实进入模型；不为差异加任意得分乘数 |
| 飞行 | 六锚点、全网格、收敛、风场、失速、非有限数、6DOF 实验 | 按冻结阈值；同一输入可复现；异常显式拒绝 |
| 裁判 | 1–4 人、三项目、轮次、并列、重放、取消、换模式 | 单次记录、确定性排名、版本隔离 |
| E2E | 30 条旧语义路径+新增触控、三维、状态、材料及分享路径 | 真实 Go WASM 0 fail/skip/flaky；TS 历史测试独立 |
| 渲染 | 2D/3D 同样本、相机、DPR、resize、context loss | 成绩零变化、降级可用、无资源泄漏 |
| 存档 | f5/a6 与 f6/a7、未知版本、坏 JSON、双标签、权限拒绝 | 旧档只读、明确原因、新档不混排 |
| 发布 | CI、固定工具链、静态子路径、回滚重建 | 真实证据齐全、连续两次全绿、无 P0 |

## 11. 执行工作流（适配 ZCode / Codex / OpenCode）

主代理负责基线、架构决策、任务依赖、集成与审查。若使用子代理，仅按独立文件域派发：A CI/测试、B fold/paper、C aero/flight3d、D app/game/存档、E render/交互/音频；同一 controller 文件和版本常量不能多代理并行写，先设计接口后串行集成。审查代理只读 diff 与测试证据，发现问题返回责任代理修复；不允许以子代理声称通过代替实际运行。
每个原子阶段：读真实源码→列文件和不变量→最小变更→相关 unit test→全量门禁→review diff→只 stage 当前阶段文件→准确 commit→记录 hash、失败、未测环境、风险。完成一个阶段继续后续不阻塞的阶段，不因简单检查成功就宣布总任务完成。若需改变用户明确约束（引擎依赖、默认 3D、公开协议、存档、删除 TS/标签），先说明证据和方案并取得授权。默认当前分支，不创建/切换分支，不 push；用户明确要求才发布。
建议交付顺序及工作量（相对估算，非工期承诺）：A/B（最大，阻断）、C/D 最小 parity（较大）、F G12（中等）、C/D 三维增强（较大）、E（中等）。不要先做每日挑战、更多机型或高级特效。
文档：本任务书；拟新增 ENGINE-REFERENCES-REVIEW.md、GO-UI-PARITY-MATRIX.md、RELEASE-EVIDENCE.md（或复用现有同类文档，不重复）；更新既有 GO-REWRITE-PLAN/GOVERNANCE/README/PERF 文档必须匹配实际状态。最终交付一张阶段验收表，列实测命令/结果、commit、未验证事项。

## 12. 范围禁止项与完成定义

不重新迁移到 Rust/C++/Unity/Godot；不引入通用物理或 FEM 作为权威；不开发账号、联机、全球榜、商城、开放世界、无人机式空中控制；不大量加机型、硬编码成绩、修改黄金测试掩盖回归；不提前删除 TS，不隐瞒 CI 失败。
完成定义：玩家能在浏览器选择真实纸张和机型、通过实际手势折出飞机、投掷、观察可信且可复现的飞行、完成三项比赛并回看真实成绩；Go 内核为唯一正式物理/裁判来源；三维视图可选且可降级；所有旧档和版本政策正确，G11/G12 证据完整。科学真实性仍限于独立验证覆盖，不能宣称现实纪录可精确复现。

审查限制：本次通过 GitHub 读取最新远程文件、提交历史、CI job 状态及已提交报告；未检查用户本机未提交改动、未 clone/运行代码、未获取 CI 失败日志细节、未执行测试、未测实际设备。任务书给出的是基于代码证据的设计与实施要求；所有新增接口名、性能目标及后期玩法均为建议，须在现有架构内验证。
