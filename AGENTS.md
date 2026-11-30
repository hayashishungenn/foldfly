# AGENTS.md — 给编码代理的工作说明

**一纸冲天 FoldFly** — 网页纸飞机模拟:选真实纸张 → 分步折出历史经典机型 → 投掷,用几何驱动的空气动力学计算飞行成绩。

## 必读文档(按顺序)

1. [BRIEF.md](BRIEF.md) — 任务书:需求清单(P0/P1/P2)、非目标、验收标准
2. [PLAN.md](PLAN.md) — 架构设计、技术选型、M0–M4 里程碑
3. [docs/REFERENCES.md](docs/REFERENCES.md) — 纪录史实(已核实)、技术文献、同类项目
4. [docs/DESIGN.md](docs/DESIGN.md) + [docs/ui-reference.html](docs/ui-reference.html) — 视觉规范(色板/字体/线框),UI 实现以它为准

## 硬性约束(违反即返工)

1. 技术栈(2026-11-30 修订):目标栈 Go 1.27.4 + `GOOS=js GOARCH=wasm` + `syscall/js`,目标态应用逻辑 100% Go、运行时 stdlib-only;仅允许极薄 JS 胶水(`wasm_exec.js`、Three.js ESM 桥、Playwright 驱动);静态部署、无后端形态不变;渲染用 Canvas 2D(默认),Three.js 走薄桥且失败回退 2D。迁移期旧 TS/Vite 资产保留至 `go-cutover`,路线见 `docs/GO-REWRITE-PLAN.md`;
2. 引擎与渲染彻底分离:`internal/fold/`、`internal/aero/` 是纯逻辑包,不 import `syscall/js`/DOM/Canvas/渲染包,必须可被 `go test` 单测;
3. **气动参数禁止手调**:质量/重心/翼面积/展弦比一律由 `internal/aero/extract.go` 从折叠几何 + 纸张克重计算(公式见 PLAN.md 第一节第 3 点);
4. 三个校准锚点必须数量级吻合:Suzanne 69.14 m / Mach 5 88 m / 滞空 27.9 s(Sky King;29.2 s 为户田拓夫 2010 年里程碑,本项目由 Zero Fighter 工程近似机型对标);六条校准 target 为 `15/69.14/9/88/27.9/29.2`,v7 用新基线,校准 target 与锚点区间不得因语言迁移放宽,更不得重新拟合;
5. 机型是数据文件(`data/planes/*.json`,由 TS 运行时一次性导出、Go 侧 `go:embed` 消费),不是硬编码逻辑;
6. 渲染/文案遵循 docs/DESIGN.md 的色板与字体 token,不引入规范外的颜色和字体;
7. 引擎逻辑必须有 `go test` 单测;每完成一个里程碑跑全量测试。

> 迁移纪律:Gate 0 已确认(2026-11-30)。G0b 只修订政策、不改代码版本常量;`FLIGHT_MODEL_VERSION` 6→7 与 `FOLD_ENGINE_VERSION` 5→6 按计划分两阶段原子落地(Go 侧在 G8、对外可见键在 G11 运行时切换时)。旧 v6 成绩、分享、幽灵、机库、草稿一律只读归档,不重算、不混排名。**迁移期豁免(G0–go-cutover)**:TS/v6 基线维护、`scripts/export-golden.ts` 等 TS 导出脚本、Playwright e2e 均为明示合法工作,不判返工;目标栈条款只在 `go-cutover` 后成为唯一门禁。详见 `docs/GO-REWRITE-PLAN.md`。

## 起步顺序

按 `docs/GO-REWRITE-PLAN.md` 的 G0–G12 迁移:冻结基线 → 规范修订 → 黄金夹具 → Go 骨架与 wasm 尖刀 → 共享类型 → 折叠内核 → 机型数据 → 纸张 → 几何并集 → 气动主链 → 游戏/存档/i18n → UI/渲染 → 双跑收口与删除 TS。
M0 参考原型(仅作路线验证,未完整测试,不要求沿用其代码):
`~/.zcode/v2/visualizations/0421763ec78d869cdc7f9d6e1b7c35d4326188ba39b9852a192c0ea3dd78467a/paper-plane-workshop.html`
