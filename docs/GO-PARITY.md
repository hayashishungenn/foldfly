# Go 迁移等价性台账（GO-PARITY）

> 用途：记录 FoldFly 全量 Go 重写的黄金夹具、三层等价门禁、版本与兼容口径。路线见 [GO-REWRITE-PLAN.md](GO-REWRITE-PLAN.md)。
> 状态：G0a/G0b/G1/G2/G3 已完成；G4 折叠内核待开始。本文件随阶段推进更新，不回溯改写历史记录。

## 1. G0a 冻结基线（2026-11-30 实跑）

| 项 | 结果 |
|---|---|
| tag | `pre-go-baseline`（G0a 前 tag 列表为空；现已创建，commit `9e14dde`） |
| 单测 | `npm test -- --maxWorkers=2`：62 文件 / 561 用例全部通过 |
| e2e | `npm run e2e`：30/30 通过（系统 Chrome，自动 build + vite preview） |
| 校准 | `npm run calibrate`：dart 11.68 m、suzanne 68.33 m·7.94 s、mach5 88.08 m、skyking 29.36 s、zerofighter 28.98 s，与基线一致 |
| 工具链 | go1.27.4 windows/amd64；node v26.13.1；npm 11.20.0 |
| 回滚包 | `D:/foldfly-rollback/pre-go-baseline/`：`dist/` 快照、`package-lock.json`、`TOOLCHAIN.txt`、`COMMIT.txt`、`MANIFEST.sha256`（7 个文件逐文件 SHA-256） |
| 标签内容 | `package-lock.json` 已被 git 跟踪并随 tag 纳入；`dist/` 因 `.gitignore` 未入 tag，必须由回滚包另行归档 |
| 重建实证 | `git worktree add … pre-go-baseline` → `npm ci` → `npm test -- --maxWorkers=2`（62/561）→ `npm run e2e`（30/30）→ `npm run calibrate`（六锚点一致）全部通过；验证 worktree 已移除 |
| 构建告警 | e2e 期间 Vite 提示部分 chunk >500 kB（迁移前既有告警，非失败） |
| 纪律 | `pre-go-baseline` 与回滚包任何时点不得删除；TS 删除前须再次从 tag + 回滚包重建实证 |

## 2. 黄金夹具（G1 已导出）

`tests/golden/v6/` 由 `scripts/export-golden.ts` 一次性导出，共 **32 个只读文件（49 MB）**，由 `MANIFEST.json` + `MANIFEST.sha256` 守护；重写导出会先解除只读再写入。实测内容：

| 夹具 | 实测结果 |
|---|---|
| `replay/layers-49.json` | 7 机型 × 7 纸张，全折序，含层叠/分组/3D 来源 |
| `aero/aero-21.json` | 7 机型 × 70/80/100 gsm，Aero 全字段 + metrics |
| `anchors/calibration-6.json` | 六锚点全精度值与 target/settings |
| `trajectories/` | 5 条轨迹（38/241/369/884/872 样本 × 19 投影字段），SHA-256 与 `empirical-equivalence.test.ts` 逐条一致 |
| `empirical/grid-56700.jsonl` | 56,700 点，7×3×6×5×5×3×3×2，顺序为 `Object.keys(planes)` |
| `geomunion/cases.json` | 各机型 wings/bodySide 环 + 7 个合成退化用例（含洞环、1e6 平移、1e-10 近重合、空输入） |
| `planes/*.steps.json`、`signatures.json` | 7 份原始折序 JSON、旧 FNV、fold/program/design 签名与旧键样例 |
| `topology/`、`paper/materials.json` | 拓扑 patch/crease、8 材质 × 3 克重 profile |
| `flight3d/` | v2 三套刚体 + 14 组全精度样本（风以 descriptor 保存）+ 真实 480 Hz 收敛摘要 |
| `roundtrip17.json`、`rawbytes.json` | 17 位往返数值与 `JSON.stringify` 原始字节 SHA-256/hex |
| `convergence/grid-meta.json` | 收敛网格元数据（不冻结完整 Flight 样本） |

门禁：`make gate-golden` = `node scripts/verify-golden.cjs --reload`，校验 manifest 自哈希、逐文件字节数/SHA-256/只读权限，再重跑导出器并逐文件比对哈希。2026-11-30 实跑：**OK（32 files / 56,700 points）**，manifest SHA-256 `b7c3d2ce…991380a`。合并到 main 后导出器保留首次捕获的 git/toolchain 元数据，避免因 HEAD 或工作树状态变化改写夹具字节。

## 3. 三层等价门禁

| 级别 | 适用范围 | 判据 |
|---|---|---|
| A 位级 | 数据保真与序列化（jsjson、FNV、17 位往返、原始字节 SHA-256、签名） | 逐字节 / 位级一致 |
| B 容差 | 物理量（Aero 字段、经验网格、逐帧遥测、几何面积/质心） | 先实测 JS↔Go 偏差再冻结阈值 |
| C 区间 + target | 六锚点 | 落既有区间；target `15/69.14/9/88/27.9/29.2` 不变；越界回滚实现，禁止调参或放宽 |

B 级强制流程：G2 完成跨语言函数实测；G3 用 v6 夹具跑通 Go 侧后，把 Aero 字段、56,700 经验网格、逐帧遥测、几何面积/质心的实测偏差、冻结阈值与理由写入本文件 §3；G8 只与已冻结阈值逐一比对，阈值变更须独立评审。

跨语言 `pow`/`tanh`/`hypot` 在 G2 已实测（`cmd/tools/numprobe` ↔ `scripts/numprobe.ts`，每函数 256 点，原始 JSONL 与汇总在 `tests/golden/g2-numeric/`）：

| 函数 | JS↔Go native maxAbs / maxUlp | JS↔Go wasm maxAbs / maxUlp | Go native↔wasm maxAbs |
|---|---:|---:|---:|
| `pow` | 1.1102230246251565e-16 / 2 | 1.1102230246251565e-16 / 1 | 1.1102230246251565e-16 |
| `tanh` | 2.220446049250313e-16 / 2 | 2.220446049250313e-16 / 2 | 1.1102230246251565e-16 |
| `hypot` | 0 / 0 | 0 / 0 | 0 |

**G3 冻结（2026-11-30，依据 `tests/golden/g3-geometry/probe.json`）**：Go 侧 `cmd/tools/golden-probe` 已用 `internal/compat/jsjson` 读取并复编码全部相关 v6 夹具，实测 Aero 21 组 × 21 标量、56,700 行经验网格、2,404 条遥测样本、21 例几何面积/质心的字节不一致数与 `maxAbsDiff` **全部为 0**。`make golden-probe` 可复算；`internal/check` 架构测试阻断纯逻辑包导入 `syscall/js`。

| B 级类别 | **冻结阈值**（不得反向放宽） | 冻结理由 |
|---|---|---|
| 超越函数（G2 实测） | `maxAbs ≤ 5e-16 && maxUlp ≤ 4` | pow/tanh 实测 ≤2.22e-16 / 2 ulp，留约 2 倍余量 |
| Aero 21 标量字段 | `maxAbs ≤ 1e-12` | 单值复现为 0；21 次乘法链按 ~50 操作累计仍远低于此值 |
| 56,700 经验网格输出 | `maxAbs ≤ 1e-10` | 单值复现为 0；门控含 tanh/pow，留约 6 个数量级余量 |
| 逐帧遥测（19 投影字段） | `maxAbs ≤ 1e-8` | 单值复现为 0；240 Hz × 最长 872 帧积分误差按 1e-8 上界约束 |
| 几何面积 / 质心 | `maxAbs ≤ 1e-9` | 1e7 吸附步长约 1e-7 m；21 例复算为 0，阈值低于半个吸附格 |

阈值变更须独立评审。G8 物理公式实现必须直接与 v6 夹具逐项比对；超阈值即回滚实现，禁止调参或放宽区间。Aero 字段/网格/遥测/面积质心的**物理公式**误差在 G8 才首次出现，本表是先于 Go 实现结果冻结的上界，不得事后按 Go 结果反向改写。

## 4. 版本与兼容口径（Gate 0 已确认，按审查修正为两阶段）

- G0b 只改政策；Go 侧权威常量在 G8 翻转（Go CLI/测试/黄金向量口径）；**对外可见版本键与运行时切换在 G11 同批翻到 `FLIGHT_MODEL_VERSION=7` / `FOLD_ENGINE_VERSION=6`**，禁止出现“v7 标签 + v6 物理”的对外状态。
- G8 同一原子提交必须包含旧数据只读识别层：`share`、`custom-plane`、`fold-draft`、`competition`、`achievements`、`ghost`、`hangar` 的旧键保留、禁自动升标（禁用 `migratePlane` 自动重标）、旧成绩不混排，以及逐项旧数据单测（旧 f4/f5 数据可读）；否则仅翻常量会拒绝 f5 机型/旧草稿或对旧 `modelVersion` 抛错。G10 只做 Go 侧实现与 e2e 覆盖，不首次引入该保护层。
- G8 同时用 Go 生成并冻结 `tests/golden/v7/`：jsjson 原始字节、FNV、签名表（含 `-f6-a7` 键）与 v7 MANIFEST，只读且校验 SHA-256；G12 的签名/FNV 对照指向 v7 夹具，不以 v6 夹具代替。
- `GHOST_VERSION=4`、`HANGAR_VERSION=2`、`TRIM_VERSION=1`、`TOPOLOGY_VERSION=1` 因容器 schema 未变保持，靠新键后缀 `-f6-a7` 隔离并新增显式只读层。
- **G1 书面裁决（2026-11-30）**：`FLIGHT_3D_MODEL_VERSION` **保持 2**，不升 3。理由：`src/aero/flight3d.ts` 当前权威常量为 2，G1 已按该版本导出 `flight3d/matrix-14.json` 全精度 golden；Go 侧 G9 可按同一版本做 A/B 级对照，无需引入第二个版本号。3D 属于可选展示/诊断，不进入 G11 对外成绩键，故不与 `FLIGHT_MODEL_VERSION=7`/`FOLD_ENGINE_VERSION=6` 同批翻转。预置失败路径（非二次裁决）：若 G9 与 v2 夹具超出 §3 冻结阈值且无法证明为环境差异，则在 G9 实现 PR 中升 3 并同步重冻 3D 夹具，G11 对外键不受影响。
- 锚点归属：Sky King 校准 target 为 27.9 s；29.2 s 是户田拓夫 2010 年里程碑，由 Zero Fighter 工程近似机型对标；只改措辞与归属，不改任何 target 数值或区间。
- 旧 `#flight=`/`#design=`、幽灵、PB、机库、草稿：可识别、给不可比提示、旧键不删、不重算、不混进 v7 排名。

## 5. 技术文档 `*.ts` 路径待办（G1 启动，G3/G11/G12 分批消化）

迁移期技术文档保留 TS 现状路径（见 AGENTS.md 豁免）。G1 盘点的唯一路径计数（不含本文件与路线图）：

| 文档 | 唯一 `src/**/*.ts` 路径数 | 归属阶段 |
|---|---:|---|
| `docs/NEXT-STAGE-BLUEPRINT.md` | 27 | G10/G11 随 UI/游戏迁移改写 |
| `docs/PHASES.md` | 19 | G12 收口统一改写（历史阶段记录先保留） |
| `docs/AERO-AUDIT.md` | 6 | G7 气动主链后改写 |
| `docs/USER-PLANES.md` | 5 | G10 存档兼容后改写 |
| `docs/MATERIALS.md` | 5 | G6 纸张后改写 |
| `docs/FOLD-TOPOLOGY.md` | 4 | G4/G9 后改写 |
| `docs/GOVERNANCE.md` | 3 | G12 收口 |
| `docs/REFERENCES.md` | 2 | G12 收口 |
| `docs/FLIGHT3D-VALIDATION.md` | 1 | G9 后改写 |

纪律：路径改写只动文档表述，不改任何历史成绩、target 或区间；未到归属阶段不得提前批量替换以免掩盖实现缺口。**G3 已启动**：`docs/AERO-AUDIT.md` 顶部加入 `src/aero/*.ts` → `internal/aero/*.go` / `cmd/tools/calibrate` 的迁移映射，其余文档按上表阶段执行。

## 6. 实现进度快照（2026-11-30，G4–G11 进行中）

已落盘且已有 Go 单测通过的部分：`internal/fold`（7 机型 × 7 纸张重放层、拓扑、FNV、面积守恒、1e6 平移）、`data/planes` + `data/i18n` 唯一权威数据、`internal/paper`（8×3 材质 profile 逐值一致）、`internal/i18n`（774/774 键与占位符一致）、`internal/aero` 数值主链（56,700 经验网格、5 条轨迹遥测、6 条校准锚点均按 §3 冻结阈值通过）、`internal/aero/flight3d`（14/14 组 v2 全精度样本 + 480 Hz 收敛，逐帧 maxAbs 6.96e-13，未升 `FLIGHT_3D_MODEL_VERSION`）、`internal/game/**`（存档世代识别、旧档只读与禁自动升标，13 个包全部通过）、`internal/ui`/`render2d`/`audio`/`app` 纯逻辑骨架（4 包通过）、`cmd/foldflyapp` Go wasm 应用主链（选纸/选机型/折叠预览/投掷/暂停/结算/分享/语言切换；`make e2e-g11` 4/4 通过）。G11 尚未达到路线图要求的 30/30：设计台、机库、比赛、生涯、成就、幽灵、完整 3D 与 Web Audio 接线仍未迁移；e2e-g11 只覆盖核心路径，不能宣称 G11 阶段通过。

G8 已通过门禁：`internal/geomunion` 新增忠实复刻 polygon-clipping sweep 的精确路径（`exact.go`），在原有 1e-9 网格 arrangement 兜底之前优先运行；golden 的近重合切分点、进程级 rounder 与 RingOut 结果均可复现。`go test ./internal/aero/... -count=1` 全绿，21 组 Aero 最大标量偏差降到约 `5.55e-17`，远低于冻结的 `1e-12`；21/21 几何门禁不变。`make gate` 已全绿：Go 全量单测、wasm 构建、跨语言数值探针、黄金夹具重载、六锚点、3D 14/14、G2 e2e 3/3、G11 核心 e2e 4/4。未改夹具、阈值、target 或测试期望。

`tests/golden/v7/` 已由 `cmd/tools/export-v7` + `scripts/verify-v7.cjs --reload` 冻结并自检：3 个只读数据文件（7 机型的 UTF-16 FNV、签名表与有序 JSON 原始字节，含 `-f6-a7` 幽灵键与 v7 分享键），MANIFEST SHA-256 `5b09dcb5…ebd5e9de`。G8 已翻 Go 侧权威常量为 `FLIGHT_MODEL_VERSION=7` / `FOLD_ENGINE_VERSION=6`，v7 导出器用 `FOLDFLY_ASSERT_V7_CONSTANTS=1` 强制断言；`internal/game` 的存储世代仍为 f5-a6，G11 才原子切换对外键。
