# 一纸冲天 FoldFly — 全量 Go 重写迁移计划

> 状态：**Gate 0 已收口（2026-11-30）**。G0a 已打 `pre-go-baseline` 标签、生成回滚包并完成全新 checkout 重建实证；G0b 已完成规范与版本政策修订。**G1 ✅ / G2 ✅ / G3 ✅**：`tests/golden/v6/` 32 个只读夹具导出、重载自检通过、3D 版本裁决为保持 v2；wasm 尖刀、Three.js 桥探针、跨语言数值实测与 G3 冻结阈值完成。当前进度 **G0a ✅ → G0b ✅ → G1 ✅ → G2 ✅ → G3 ✅ → G4 ✅ → G5 ✅ → G6 ✅ → G7 ✅ → G8 ✅ / G9 ✅ / G10 逻辑层 ✅（e2e 覆盖未全）→ G11 进行中（UI/写入层/渲染/音频已落地，e2e-g11 约 25 用例：app 4 + flow 11 + flow2 10 + debug 1；距路线图 30/30 仍有差距）→ G12 未开始**。G8 通过忠实复刻 polygon-clipping sweep 的精确并集路径解决 Aero 21 标量偏差，最大偏差约 `5.55e-17`。G11 尚未达到 30/30：设计台、机库、比赛、生涯、成就、幽灵、完整 3D 与 Web Audio 接线仍在收口中，不得宣布 G11/G12 阶段通过。`make gate` 曾因 `test -z $(gofmt…)` 纯 sh 管道在 Windows PowerShell 下无法执行，已改走 `go run ./cmd/tools/fmtcheck`（stdlib.go/format，CRLF 宽容）；门禁语义不变。
> 本轮未修改业务代码与版本常量（仅新增 Go 骨架、工具与迁移治理文件）。所有工期均为**量级判断，不是承诺**；G1 通过前不写 Go 业务代码。
> 依据：用户指示「开始全量用go重做，先写计划」及 Gate 0 确认；四路盘点 + 四路方案设计 + 两轮对抗验证后的整合稿。

---

## 1. 现状与范围

### 1.1 现状事实（已核实，盘点时点 2026-11-30）

- 纯静态浏览器游戏，无后端：`AGENTS.md`、`BRIEF.md`、`PLAN.md`；TS 基线技术栈为 TypeScript + Vite + Canvas 2D + 可选 Three.js + vitest + Playwright。
- 代码规模：`src/aero` 13 文件 2819 行；`src/fold` 24 文件 2463 行；`src/game` 15 文件 1791 行；`src/paper` 6 文件 634 行；`src/render` 3 文件 2255 行；`src/ui` 5 文件 471 行；`src/i18n` 6 文件 873 行；`src/main.ts` 2448 行；`tests` 约 62 文件 561 用例；`e2e/smoke.spec.ts` 30 条用例，文件顶部有 **11 条** TS import。
- 版本常量：`FLIGHT_MODEL_VERSION=6`（`src/aero/integrator.ts:11`）、`FOLD_ENGINE_VERSION=5`（`src/fold/engine.ts:7`）、`FLIGHT_3D_MODEL_VERSION=2`、`GHOST_VERSION=4`、`HANGAR_VERSION=2`。
- 不可回避的既有事实：
  - `tests/empirical-equivalence.test.ts` 用 `Object.is` 锁定六条校准全精度值和 5 条 SHA-256 轨迹指纹；跨语言位级一致不能默认成立。
  - `polygon-clipping@0.15.7` 是唯一运行时几何依赖，仅用于 `src/aero/extract.ts`；Go 标准库**没有**多边形布尔运算。
  - `src/fold/planes/*.ts` 折序含 `Math.SQRT2`、`diagonal`、`bisector`、数组展开等表达式，不能直接当 JSON 消费。
  - `src/game/share.ts` 的 FNV-1a 依赖 `JSON.stringify` 键序与 UTF-16 `charCodeAt`；旧 `#flight=`/`#design=`/幽灵/PB/机库/草稿有版本键。
  - `tests/model-version.test.ts` 扫描 5 份文档的版本串；版本字面量在源码与断言中至少 10 处硬编码（含 `/-a6$/`、`-f5-` 等键后缀），翻转时必须全量枚举。
  - e2e 顶部直接 import 11 个 TS 模块；删掉 `src/` 后 Playwright 无法解析。
  - 工作区有 7 个根目录 `_tmp_*`（`_tmp_cycle_check.cjs`、`_tmp_fix_i18n.cjs`、`_tmp_gen_i18n.cjs`、`_tmp_i18n_entries.json`、`_tmp_main_i18n.cjs`、`_tmp_skeptic_bench.ts`、`_tmp_skeptic_dump.ts`）与 `e2e/_tmp_debug.spec.ts` 未跟踪文件，清理需单独确认。
- 本机工具链：go1.27.4 windows/amd64、node v26.13.1、npm 11.20.0。G0a 前 tag 列表为空，现已有 `pre-go-baseline`。
- 性能基线 `docs/PERF-BASELINE.json`（桌面 Node 微基准，历史参考）：`simulateOneMs 0.8126`、`extractAllPlanesMs 9.3554`、`extractAndSimulateAllPlanesMs 18.1436`。

### 1.2 与现行硬约束的冲突（历史事实）

G0b 修订前，`AGENTS.md:14-20`、`BRIEF.md:58-65`、`PLAN.md:85-110`、`docs/PHASES.md:4/28` 明文规定 TypeScript + Vite + Canvas 2D、`fold/aero` 可被 vitest 单测、机型在 `src/fold/planes/*.ts`。全量 Go 重写会正面违反这些约束。上述条款**已由 G0b 替换为 Go/wasm 目标口径**，并明示迁移期 TS/v6 基线维护、黄金夹具导出脚本与 Playwright e2e 属合法豁免，不判返工。

---

## 2. 目标与非目标

### 目标

1. 目标态应用逻辑 **100% Go**：`fold/aero/paper/game/i18n/ui/render/audio/app` 全部迁移；运行时 stdlib-only、无 cgo、无实验性 SIMD。
2. 保留交付形态：静态部署、无后端；仅允许极薄 JS 胶水（`wasm_exec.js`、Three.js ESM 桥、Playwright 驱动）。
3. 保留五条实质红线：引擎/渲染分离；气动参数只由折叠几何 + 克重推导（质量 = 面积 × gsm/1000，厚度不进质量）；三锚点数量级吻合；机型是数据文件；引擎有单测。
4. 用黄金夹具 + 三层等价门禁证明跨语言语义等价；不追求 v6 轨迹位级一致，也**绝不借迁移重新拟合锚点或经验系数**。
5. 旧 v6 存档/分享/幽灵/PB/机库/草稿一律**只读归档**：可识别、给不可比提示、旧键不删、不重算、不混排进 v7 排名。
6. 保留用户可见契约：DOM id / data-* / aria、960×600 画布坐标映射、DESIGN 10 色 token 与两字体、约 774 条 i18n 键、30 条 e2e 路径。
7. 定义并执行 TS 删除条件；删除后以独立提交打 `go-cutover` 标签。`pre-go-baseline` 与回滚包任何时点不得删除。

### 非目标

- 不重新拟合六锚点或经验系数；校准 target `15/69.14/9/88/27.9/29.2` 与 `WORLD_RECORDS` 六史实值是红线。
- 不做 v6 位级双引擎兼容模式；v6 全精度值与 SHA-256 只进只读夹具。
- 不引入后端、多人排行榜、物理级 FEM 或任意折纸层序求解。
- 不依赖 go-app / Vugu 等第三方 UI 框架，不依赖 cgo/GEOS。
- 不逐 API 复刻 Three.js；只保留薄 ESM 桥或 2D 降级。
- 不把 Node 微基准数值或未实测的帧/包体阈值当 Go 硬门禁。
- 不在双跑验收前删除 TS 源码、`node_modules` 或 `pre-go-baseline`；长期双栈不超过一个发布窗口。
- 不迁移 7 个 `_tmp_*` 与 `e2e/_tmp_debug.spec.ts`。

---

## 3. Gate 0 — 冻结、规范修订与版本纪律（已完成）

### G0a 冻结基线 ✅

```bash
cd D:/foldfly
git tag pre-go-baseline
npm test -- --maxWorkers=2     # 62 文件 / 561 用例通过
npm run e2e                    # 30/30 通过
npm run calibrate              # 六锚点一致
```

回滚包：`D:/foldfly-rollback/pre-go-baseline/`，含 `dist/` 快照、`package-lock.json`、`TOOLCHAIN.txt`、`COMMIT.txt` 与逐文件 `MANIFEST.sha256`。`package-lock.json` 随 tag 跟踪，`dist/` 因 gitignore 由回滚包归档。实证：`git worktree add … pre-go-baseline` → `npm ci` → 单测 62/561 → e2e 30/30 → 校准六锚点一致，全部通过。

### G0b 规范先行 ✅

已修订：`AGENTS.md`、`BRIEF.md`、`PLAN.md`、`docs/PHASES.md`、`README.md`、`docs/GOVERNANCE.md`、`docs/DESIGN.md` 的栈条款；新增 `docs/GO-REWRITE-PLAN.md`、`docs/GO-PARITY.md`、`docs/PERF-BASELINE-go.json`。**G0b 实际范围 = 7 份政策文档 + 3 份新文档**；气动/材料/拓扑/i18n 等技术文档中的 `src/*.ts` 路径在迁移期按现状保留（G1 仍需按 TS 现状导出夹具），路径改写降为 G1/G3 待办。代码版本常量未改。

### 版本纪律（Gate 0 确认，按对抗审查修正为两阶段）

- G0b 只写政策；**Go 侧权威常量在 G8 翻转**（Go CLI/测试/黄金向量口径），**对外可见键与运行时切换在 G11 同批翻到 `FLIGHT_MODEL_VERSION=7` / `FOLD_ENGINE_VERSION=6`**，禁止“v7 标签 + v6 物理”对外可见。这一修正取代早期“G8 一次性翻转全部”的表述，原因是仅翻 TS 常量会拒绝 f5 机型/旧草稿、并对旧 `modelVersion` 抛错。
- G8 同一原子提交必须包含旧数据只读识别与禁自动升标：`share`、`custom-plane`、`fold-draft`、`competition`、`achievements`、`ghost`、`hangar` 的旧键保留、旧成绩不混排、逐项旧数据单测；禁用 `migratePlane` 自动重标。G10 只做 Go 侧实现与 e2e 覆盖，不首次引入该保护层。
- `GHOST_VERSION=4`、`HANGAR_VERSION=2`、`TRIM_VERSION=1`、`TOPOLOGY_VERSION=1` 因 schema 未变保持，靠新键后缀 `-f6-a7` 隔离。
- `FLIGHT_3D_MODEL_VERSION` 在 **G1** 补齐 3D 全精度 golden 后书面裁决（未裁决不得进入 G2）；若升 3，与 G11 对外键翻转同批处理；G9 按裁决实现并验证，不二次裁决。
- v6 全精度值（dart 11.681638509348762、suzanne 68.32965128489099/7.935900527698984、mach5 88.07884604483073/12.19092204921499、skyking 59.22945713434566/29.357355680828917、zerofighter 59.673530684636525/28.979606362570728）与 5 条 SHA-256 只进 `tests/golden/v6/` 只读夹具。
- 锚点归属：Sky King 校准 target 为 27.9 s；29.2 s 是户田拓夫 2010 年里程碑，由 Zero Fighter 工程近似机型对标；只改措辞与归属，不改任何 target 数值或区间。

**Gate 0 出口 ✅**：规范已修订；`pre-go-baseline` 与回滚包存在且重建实证通过；TS 基线测试/e2e/校准全绿；未改任何代码版本常量。

---

## 4. 目标架构

### 4.1 技术决策（默认）

- Go 1.27.4 + `GOOS=js GOARCH=wasm` + `syscall/js`；目标态应用逻辑全 Go，运行时 stdlib-only。
- 极薄 JS 胶水：与 Go 同源的 `wasm_exec.js`、Three.js ESM 桥、Playwright 驱动；静态部署、无后端不变。
- HTML/CSS 资产保留：`cmd/foldfly/web/{index.html,style.css}`，DOM 结构、id/data-*/aria 与 token 不变，只把 module script 换成 wasm 引导。
- i18n / 机型 / 纸张 / 材质数据用 `go:embed` 从 `data/` 加载。
- Three.js 不逐 API 复刻：默认薄桥（`setPlane/setTrajectory/resize/dispose`）+ WebGL 失败回退 2D；G2 spike 若包体/帧预算不达标，切换“Go 生成绘制命令 + JS 极薄批量执行器”（绘制决策仍在 Go）或 Canvas 2D 投影并标 experimental。

### 4.2 目录布局

```
go.mod                       # module foldfly, go 1.27.4, stdlib only
Makefile                     # dev/build/test/vet/fmt/calibrate/e2e/gate/gate-golden
cmd/foldfly/                 # js/wasm 入口；web/ 存 index.html/style.css/bridge.js/vendor
cmd/devserver/               # 静态服务，application/wasm + no-cache
cmd/tools/{calibrate,aero-report,convergence,perf-bench,sensitivity,
          flight3d-validation,height-moment}/main.go
data/planes/*.json           # go:embed，机型唯一权威
data/{papers,materials}.json
data/i18n/{zh,en}.json
internal/model/              # Point/Polygon/FoldStep/FoldPoint/Aero/Throw/Flight，零依赖
internal/paperdata/          # 纸张/材质常量数据
internal/theme/              # DESIGN 10 色的唯一 Go 来源
internal/compat/{jsjson,fnv}.go
internal/check/              # fold↔aero 之间拆环
internal/testutil/
internal/fold/               # geometry/engine/animate/interact/snap/.../freestyle
internal/geomunion/          # Martinez–Rueda–Feito 并集（保留 MIT 声明）
internal/aero/               # constants/model/empirical/solver/integrator/extract/.../flight3d
internal/paper/              # material/stack/instance/analysis/trim
internal/game/               # share/ghost/challenge/competition/career/.../flight-view
internal/i18n/               # t/tMeta/tWith
internal/ui/                 # templates/safe/workshop/flightview
internal/render2d/           # fold2d/flight2d
internal/audio/
internal/app/                # Stage 状态机、事件、rAF
internal/platform/js/        # 唯一允许 syscall/js 的库包：DOM/Canvas/Storage/RAF/Pointer/WebAudio
tests/golden/{v6,v7}/        # 只读夹具与 v7 新基线
.github/workflows/ci.yml
```

### 4.3 分层纪律

`L0 数据/契约` → `L1 fold/paper/geomunion` → `L2 aero/game` → `L3 ui/render/i18n/audio/app` → `L4 platform/js` → `L5 cmd`。依赖只能向下；纯逻辑包禁止 import `syscall/js` 或渲染包，`ImportDirection` 测试在 CI 持续阻断。

TS 文件级静态扫描未发现 import cycle，但目录级双向引用（`fold↔paper`、`fold↔aero`、`paper↔aero`）与 type import 在 Go 中会变成真实依赖，必须靠下沉 `model/paperdata/theme/check` 消解。Go map 迭代影响输出处（拓扑 patch、3D 面片来源、签名对象）一律改有序切片；`Quat` 用 `[4]float64` 防切片别名；`js.Value`/`js.FuncOf` 缓存并 `Release`。

---

## 5. 迁移映射（摘要）

| 来源 | 目标 | 要点 |
|---|---|---|
| `AGENTS.md` 等 7 份文档 | 同路径修订版 + 3 份新文档（✅ G0b） | 色板/字体 token 不动；版本两阶段翻转 |
| 气动/材料/拓扑/i18n 技术文档的 `*.ts` 路径 | Go/JSON 路径（G1/G3 待办） | 迁移期按 TS 现状保留，G1 仍需 TS 导出夹具 |
| `src/fold/geometry*.ts` | `internal/fold/{geometry,constants}.go` | 容差集中为常量；1e6 坐标偏移精度测试保留 |
| `src/fold/{engine,animate,interact,snap,adjustments,topology,geometry-out,geometry3d,deploy,crease-pattern,freestyle,history-io}.ts` | `internal/model` + `internal/fold/*.go` | line/initial/splitFold/apply/replay；map→有序切片 |
| `src/fold/planes/*.ts` | `data/planes/*.json` + `internal/fold/planes.go` | Node 运行时导出，展开表达式；`programSignature` 位级锁定 |
| `src/fold/flight-check.ts` | `internal/check/flightready.go` | 独立成包避免 Go 包粒度下新环 |
| `src/aero/extract.ts` + `polygon-clipping` | `internal/geomunion/martinez.go` + `internal/aero/extract.go` | 纯 Go 扫描线并集（吸附/洞/环方向/失败回退），保留 MIT 声明；黄金语料通过后才迁 extract |
| `src/aero/{constants,model,empirical,solver,integrator,mass3d,calibrate}.ts` | `internal/aero/*.go` + `cmd/tools/calibrate` | 全 float64，算式括号/乘除顺序照抄；`hypot2/hypot3/jsToFixed` |
| `src/aero/{polar,diagnostics,vec3,inertia3d,flight3d}.ts` | 同名 Go 包 + `cmd/tools/flight3d-validation` | 缓存键含 v7、诊断不二次 solve、Quat 无别名 |
| `src/paper/*.ts` | `data/*.json` + `internal/paperdata` + `internal/paper/*.go` | 质量严格 area×gsm/1000，厚度只用于挺度/摩擦 |
| `src/game/{share,ghost,competition,fold-draft,custom-plane,hangar,achievements}.ts` | `internal/compat` + `internal/game/*.go` | jsjson + UTF-16 FNV；`-f6-a7` 新键；G8 先补旧数据只读层；禁自动升标 |
| `src/game/{challenge,accuracy,career,achievements,playback,winds,throw-control,camera,flight-view}.ts` | `internal/game/*.go` | 排名量化 1e-3；WORLD_RECORDS 与校准 target 分离 |
| `src/i18n/*.ts` | `data/i18n/*.json` + `internal/i18n` | 约 774 键完整搬运；占位符一致性 Go 化 |
| `src/ui/*.ts`、`src/render/*.ts` | `internal/theme`、`internal/ui`、`internal/render2d`、薄桥 | 约 29k 字符 HTML 模板逐字搬运；Canvas 封装 |
| `src/audio/sound.ts` | `internal/audio` + `internal/platform/js` | 全局 try/catch，调用点全覆盖 |
| `src/main.ts` | `internal/app` + `cmd/foldfly` | Stage 状态机、事件、rAF、fly-rate=10、页面隐藏暂停；最后迁移 |
| `tests/*.test.ts` | `internal/**/*_test.go` + golden | Object.is/SHA256→v6 legacy + v7 容差；源码扫描改 `os.ReadFile`/不变量检查 |
| `scripts/*.ts` | `cmd/tools/*/main.go` | 输出格式冻结便于对比；`_debug-*.ts` 不迁 |
| `package.json` 等 | `Makefile`/`go.mod`；过渡期保留 playwright | e2e webServer 改预编译 devserver（显式任务，带退出条件） |
| `e2e/smoke.spec.ts` | 保留 30 路径 | **11 处 TS import 在 G5 交付、G7 前改为冻结 JSON/端点**；删除临时 debug spec |
| `docs/PERF-BASELINE.json` | `docs/PERF-BASELINE-go.json` | TS 历史值保留；Go native+wasm 双基线先测后定阈值 |

---

## 6. 等价性与版本策略

### 三层门禁

- **A 级（位级）**：数据保真与序列化——`jsjson` 原始字节向量、FNV 签名、17 位往返数值、原始字节 SHA-256。
- **B 级（容差）**：物理量（Aero 字段、经验网格、逐帧遥测、几何面积/质心）。强制流程：G2 完成跨语言函数实测、G3 用 v6 夹具跑通 Go 侧后，**先实测各类偏差、把阈值与理由写入 `docs/GO-PARITY.md` §3 并冻结**，G8 只与已冻结阈值逐一比对；阈值变更须独立评审，不得看到 Go 结果后反向放宽。
- **C 级（区间 + target）**：六锚点 `dart 11.68 m / suzanne 68.33 m·7.94 s / mach5 88.08 m / skyking 29.36 s / zerofighter 28.98 s` 落既有区间；target 常量不变；越界回滚实现，禁止调参或放宽区间。

### 黄金夹具（`tests/golden/v6/`，只读，G1 待导出）

G1 由 `scripts/export-golden.ts` 导出：7 机型 × 7 纸张重放层、21 组 Aero、6 锚点、5 轨迹（38/241/369/884/872 样本 × 19 字段 + 旧 SHA-256）、56,700 点经验网格（**目标规模，MANIFEST 实跑核验**）、`geomunion` 环、旧签名表、3D 全精度矩阵；同时保存 17 位往返数值 JSON 与 `JSON.stringify` 原始字节向量；`MANIFEST.json` 记 commit、Node 版本与逐文件 SHA-256。TS reload 自检通过后才可继续。

### 跨语言差异（待实测，不是既成事实）

仓库目前无 Go 代码或 spike 记录。`pow`/`tanh`/`hypot` 等跨语言差异**仅为待验证假设**；G2 spike 实测结果写入 `docs/GO-PARITY.md` 后才可冻结 B 级容差。实现时全 float64、保持算式顺序，并准备 `hypot2/hypot3/jsToFixed` 辅助。

---

## 7. 分阶段路线图

> 工期均为量级判断，不是承诺。每阶段末执行 `make gate` 的相应子集；任一子项失败不得进入下一阶段。

| 阶段 | 交付物 | 退出门禁 | 依赖 | 工期量级 |
|---|---|---|---|---|
| **G0a 冻结基线 ✅** | `pre-go-baseline` tag、回滚包（dist/ + lockfile + 工具链 + MANIFEST）、重建实证 | tag 与回滚包存在；全新 checkout 后 62/561、30/30、六锚点一致 | — | 0.5 人日 |
| **G0b 规范与版本纪律 ✅** | 7 份政策文档修订、3 份新文档、审查修正 | 政策确认；`npm test` 仍绿；零代码常量改动；回滚包实证通过 | G0a | 1 人日 |
| **G1 黄金基线导出 ✅** | `tests/golden/v6/` 全套夹具、3D 全精度 golden、**3D 版本书面裁决**；技术文档路径待办清单；**最小 Makefile（含 `gate-golden` 目标）** | `npx vite-node scripts/export-golden.ts` + reload 自检；`make gate-golden` 校验 SHA-256/只读；未裁决 3D 版本不得进 G2 | G0b | 1.5–2 人日 |
| **G2 Go 骨架 + M0 尖刀 ✅** | `go.mod`、**补全 Makefile 其余目标**、`cmd/devserver`、最小 wasm 页面、Three.js 桥探针、跨语言差异实测 | wasm 构建、浏览器画一帧、RAF/localStorage 往返、WebGL 失败回退；帧/包体与 pow/tanh/hypot 实测入档；**B 级容差实测与冻结草案写入 GO-PARITY.md** | G0b,G1 | 2–4 人日 |
| **G3 共享类型 + compat + 边界 ✅** | `internal/model/paperdata/theme/check/testutil`、`internal/compat`；**以 v6 夹具跑通 Go 侧后冻结 B 级阈值** | gofmt/vet/go test 全绿；jsjson/FNV 位级一致；纯逻辑包无 syscall/js；技术文档路径改写启动；**Aero 字段/56,700 网格/逐帧遥测/几何面积质心的实测偏差、冻结阈值与理由写入 GO-PARITY.md §3，阈值变更须独立评审** | G2 | 2 人日 |
| **G4 折叠内核 ✅** | `internal/fold` 全套 | 面积守恒、展翼拒绝、层序连续、FNV 签名、1e6 偏移精度、7×7 层比对 | G1,G3 | 6–10 人日 |
| **G5 机型数据唯一权威 ✅** | `data/planes/*.json` + `go:embed` + schema；**e2e 11 处 TS import 开始替换** | `programSignature` 位级一致、PlaneId 顺序与步数锁定 | G1,G4 | 2 人日 |
| **G6 纸张与材质库 ✅** | `data/papers.json`、`data/materials.json`、`internal/paper` | 质量严格 area×gsm/1000；经验区间与单调性断言保留 | G3 | 2 人日 |
| **G7 几何并集核心 ✅** | `internal/geomunion/martinez.go`；e2e 去 TS import 完成 | 环数/洞数逐案相等、面积与质心容差通过后才允许迁 extract | G1,G3,G5 | 5–8 人日（最大单点风险） |
| **G8 气动主链 + 旧数据隔离 ✅** | `internal/aero` 主链 + `cmd/tools/calibrate`；**Go 侧版本常量翻转**；**同批** TS 旧数据只读层与禁自动升标；**生成并冻结 `tests/golden/v7/` 权威 A 级向量（jsjson 原始字节/FNV/签名表，含 `-f6-a7` 键）与 v7 MANIFEST** | 21 组 Aero/56,700 网格/5 轨迹**与 G3 已冻结阈值逐一比对**；六锚点落区间、target 不变；旧 f4/f5 数据可读、不重算、不混排名；v7 夹具只读且哈希校验通过；若保留 TS，同批 npm test 全绿 | G4,G6,G7 | 8–12 人日 |
| **G9 诊断与实验 3D ✅** | `polar/diagnostics/vec3/inertia3d/flight3d` + 验证工具 | 按 G1 裁决实现与验证，不二次裁决；缓存键隔离；Quat 无别名 | G8 | 5–8 人日 |
| **G10 游戏规则、存档兼容与 i18n** | `internal/game/*`、`internal/i18n`、Go 侧旧档只读实现与 e2e 覆盖 | 旧键不删、不重算、不混排名；EN 无中文、键集/占位符一致；不再首次引入只读层 | G4,G8,G9 | 6–10 人日 |
| **G11 UI、渲染、音效、状态机** | `internal/app/ui/render2d/audio`、wasm 装配；**对外版本键与运行时切换原子翻转**；e2e 冻结辅助值按版本键参数化并重生成 | 30/30 e2e、960×600 映射、色板三向一致、帧预算达标；无“v7 标签 + v6 物理”窗口；幽灵键路径 22/23 必须命中新键 `-f6-a7` 而非旧键空值 | G2,G4,G8,G10 | 12–18 人日 |
| **G12 工具、CI、双跑与一刀切** | `cmd/tools/*`、`Makefile`、CI、双基线、TS 删除 | 连续两次 CI 全绿 + 30/30 + 六锚点 + **v7 A 级签名/FNV 对照**通过 + 预算达标 + 无 P0；**从 tag + 回滚包重建实证**；独立评审后删 TS 并打 `go-cutover` | G0–G11 | 4–6 人日 + 一个发布窗口 |

---

## 8. 全局验收门禁（`make gate`）

```bash
cd D:/foldfly
make gate-golden                  # G1 后：按 MANIFEST 校验夹具 SHA-256 与只读权限
gofmt -l .                        # 输出为空
go vet ./...
go test ./... -count=1
go run ./cmd/tools/calibrate
GOOS=js GOARCH=wasm go build -trimpath -ldflags='-s -w' -o dist/main.wasm ./cmd/foldfly
npx playwright test               # 30/30
# 记录 native + wasm 性能与包体到 docs/PERF-BASELINE-go.json
```

分阶段补充门禁：

- **Gate 0 ✅**：规范已改、v7 归档策略确认、`pre-go-baseline` 与回滚包存在且重建实证通过、TS 基线全绿。
- **黄金夹具**：`tests/golden/v6/` 完整，`MANIFEST.json` 齐全且逐文件校验通过；56,700 网格为 G1 目标规模、实跑核验；夹具只读。
- **几何**：`go test ./internal/fold/... -run 'TestFoldGolden|TestPlaneGolden'`；`go test ./internal/geomunion/... -run TestGoldenUnion`。
- **气动**：`go test ./internal/aero/... -run 'TestAeroGolden|TestEmpiricalGrid|TestTrajectories'`；`go run ./cmd/tools/calibrate -sweep -convergence -convergence-grid`。
- **收窄口径**：P-01 固定工况 `|240Hz−960Hz| ≤ 0.0111 m`、全网格 `0.06 m`（容差 0.1 m）；`0.1032 m` 是 120/240/480 与 960 Hz 对照中的诊断值，不得混作全网格现状。
- **A 级夹具**：`make gate-golden` 校验 `tests/golden/v6/` 与 `tests/golden/v7/` 的 MANIFEST SHA-256 与只读权限；v7 权威向量在 G8 冻结，G12 签名对照指向 v7。
- **兼容**：`go test ./internal/game/... ./internal/compat/... -run 'TestLegacyArchive|TestJSJson|TestFNV'`；G8 同批旧数据单测必须覆盖 `custom-plane`/`fold-draft`/`competition`/`ghost`/`share`。
- **浏览器**：`cmd/devserver` 提供 `application/wasm` 与 no-cache；30 条路径覆盖 DOM id/data-*/aria、960×600 映射、fly-rate=10、双标签 storage、320px/44px、EN 无中文、注入回归、WebGL 失败回退 2D。
- **渲染/版本**：裸 hex 禁令、10 个 token 在 Go/`style.css`/`DESIGN.md` 三向一致、渲染不反哺物理、诊断不二次 solve。
- **性能/包体**：native + wasm 双基线；阈值以 G2 spike 实测为基准写成相对回归门禁；Node 旧值仅历史趋势。
- **工程**：CI 固定 Go 1.27.4 与同源 `wasm_exec.js`；PR 至少含 native+wasm+锚点+关键 e2e，nightly 全量。

---

## 9. 主要风险与缓解

| 风险 | 缓解 |
|---|---|
| 未先改规范就动工；文档升版而代码仍 6 会让测试转红 | Gate 0 已完成：原样打 tag、回滚包实证、只改政策；两阶段翻转，任何时点 npm test 全绿 |
| G8 仅翻常量会拒绝/重标 v6 数据 | 旧数据只读识别、禁自动升标、旧键保留与逐项单测纳入 G8 同一原子提交；对外键到 G11 才翻 |
| 夹具二次舍入导致 SHA-256/FNV 不可复现 | 同时冻结 17 位往返数值 JSON 与原始字节向量；MANIFEST 逐文件校验；只读 |
| `polygon-clipping` 纯 Go 移植失败 | G1 补合成退化用例；G7 环数/洞数/面积/质心门禁；通过前禁止迁 extract；保留 MIT 声明 |
| 跨语言浮点差异在 240Hz 长轨迹累积 | 全 float64、照抄算式顺序；hypot2/hypot3/jsToFixed；G2 实测后冻结容差；锚点区间红线，偏差回滚实现而非调参 |
| 分享/存档签名不兼容（UTF-16 FNV、键序、`-0`） | `internal/compat/jsjson` 用原始字节向量位级锁定；`jsToFixed` 归一化负零；旧链接只读提示 |
| 升后缀不自动隔离，旧数据被自动升标或混排 | G8 显式只读识别层与隔离区；禁用 `migratePlane` 自动升标；逐项测试 |
| 3D 版本悬而未决 | G1 补 3D 全精度 golden 并书面裁决，未裁决不得进 G2；G9 按裁决实现 |
| wasm 单线程、逐调用开销与包体/冷启动 | G2 先做尖刀与微基准；阈值按 spike 写相对门禁；不达标切换绘制命令批量执行器 |
| UI 面大：29k 字符模板、大量 `t()` 调用、774 键 | 模板逐字搬运 + DOM 快照测试；`internal/theme` 提前到 G3；i18n 键集/占位符测试 |
| e2e 直接 import 11 个 TS 模块 | G5 交付、G7 前改为冻结 JSON/端点；webServer 用预编译 devserver；CI 回退系统 Chrome |
| 源码扫描型测试集体失效 | G3 起用 `os.ReadFile`/不变量检查重建 Go 门禁；改写 RE2 不支持的负向后顾正则 |
| 长期双栈维护与回滚不可复现 | 双跑仅一个发布窗口；`pre-go-baseline` 与回滚包任何时点不得删除；删除前从 tag 重建实证 |
| 临时文件清理需确认 | 7 个 `_tmp_*` 与 `e2e/_tmp_debug.spec.ts` 列出清单，删除时另行确认，不误删基线资产 |

---

## 10. Gate 0 确认结果与必要修正

用户已确认按推荐默认值执行：G0b 政策修订、版本翻转放 G8、旧数据只读归档、3D 版本 G1 后裁决（修正为 G1 出口强制裁决）、容差先测后冻结、Three.js 薄桥 + 2D 回退、e2e 过渡期保留 Playwright、性能阈值 spike 后冻结、TS 删除条件量化、计划落盘为本文件。其中**“对外可见键在 G11 翻转”是为避免 G8 仅翻常量破坏旧档而新增的执行细化**：原确认只覆盖 Go 侧常量在 G8 翻转；若要改回 G8 单次翻转，须先重新评审旧数据兼容方案。

审查发现的 Gate 0 缺口已修正：回滚包与重建实证、G0b 台账范围、旧数据隔离与版本两阶段、迁移期豁免、3D 裁决时点、锚点归属、版本断言全量枚举、e2e import 数、临时文件计数、跨语言“实测”措辞、`cmd/foldfly/web/` 目录统一、章节编号。

## 11. 下一步

G1：新增 `scripts/export-golden.ts`，导出 `tests/golden/v6/` 全部只读夹具并做 reload 自检与 `make gate-golden` 校验；补齐 3D 全精度 golden 并**书面裁决 `FLIGHT_3D_MODEL_VERSION`**；启动技术文档 TS 路径待办。G1 通过后才进入 G2 的 Go 骨架与 wasm 尖刀。
