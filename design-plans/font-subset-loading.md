# 字体子集分包：让 DESIGN.md §3 的两款字体在生产面真正生效

Written against: `62a441958d4627ee74686f072d39262198688c0a`

## Design language

- Audited surface: FoldFly 生产应用面 —— `cmd/foldflyapp/web/index.html`（DOM/CSS）与经 `internal/render2d` 命令流绘制的 Canvas 960×600 文本（折叠页、飞行页、成绩/纪录墙等全部文字面）
- Design sources: `docs/DESIGN.md` §2 色板、§3 字体、§9 迁移期视觉纪律；`docs/ui-reference.html`（配套可视参考）；`internal/theme/theme.go`（Go 侧 token 唯一来源）；`internal/ui/tokens.go`（字体族常量与 `IsAllowedFont` 守卫）
- Documented decisions:
  - 标题/文案用霞鹜文楷 LXGW WenKai（OFL 开源），数字/参数用 IBM Plex Mono；回退链 PingFang SC / Noto Sans SC / monospace（DESIGN.md §3）
  - Web 字体「需子集化（约 2–5 MB → 按页面分包）」（DESIGN.md §3 标题行注记）——即全量字体文件不直引，按页面实际字符子集化分发
  - 不引入第三、第四种字体；标题不用粗体堆叠（DESIGN.md §3 末行）
  - 色板与字体 token 以 DESIGN.md §2/§3 为唯一来源，Go 模板/渲染代码不得内联规范外的颜色或字体；三向一致（theme ⇄ style ⇄ 文档）由测试强制（DESIGN.md §9）
  - 迁移不改变 DOM id/data-*/aria 与 960×600 画布坐标映射（DESIGN.md §9 第三条）
- Governing owners and consumers:
  - CSS 字体声明：`cmd/foldflyapp/web/index.html:26`（body `font-family: 'LXGW WenKai', 'PingFang SC', 'Noto Sans SC', sans-serif`）、`:57`（`.results` 用 IBM Plex Mono）、`:73`（`.mono`）、`:83`（`#boot-error .boot-detail`）
  - Go 侧字体族常量：`internal/ui/tokens.go:13-14`（`FontHandFamily`、`FontMonoFamily`）、`:19-20`（`HandFont`/`MonoFont` 构造器）
  - 字体守卫：`internal/ui/tokens.go:52-64`（`IsAllowedFont`），其测试 `internal/ui/tokens_test.go:37-50` 把含 `url(` 与 `@font-face` 的 CSS 判为不允许（`:43-44` 负例）
  - Canvas 文本键：`internal/render2d/commands.go:27-32`（`FontHand="hand"`、`FontMono="mono"`，注释声明由桥解析为 `ui.HandFont/ui.MonoFont`）；`:276` 校验文本命令字体键只能是这两者
  - 字体消费者：`internal/render2d/flight.go`、`fold.go`、`comparison.go` 全部 `Text(...)` 调用（均传 `FontHand`/`FontMono` 键）；`cmd/foldflyapp/web/index.html` 的 DOM 文本面
- Explicit exceptions: None documented

## Findings

| # | Problem | Evidence | Proposed change | Scope | Confidence |
| --- | --- | --- | --- | --- | --- |
| 1 | DESIGN.md §3 指定的 LXGW WenKai 与 IBM Plex Mono 在生产面从未加载：全仓无字体文件、无 `@font-face`，所有页面与 Canvas 文本实际渲染为系统回退字体（PingFang/Noto/monospace），「作业本」手写质感与等宽数字对齐均不生效；且现有守卫 `IsAllowedFont` 明文禁止 `url(` 与 `@font-face`，与 §3 的子集化分包要求直接冲突，按现状修法会被自己的测试拦下 | **Contract**：DESIGN.md §3 表格指定 LXGW WenKai 为标题/文案字体、IBM Plex Mono 为数字/参数字体，并要求「Web 需子集化（约 2–5 MB → 按页面分包）」；§9 要求 token 三向一致由测试强制。**Runtime**：生产面 `cmd/foldflyapp/web/index.html:26,57,73,83` 只有 `font-family` 声明；`internal/ui/tokens.go:10-11` 注释自述「No font file is loaded or referenced by these constants」；全仓字体文件搜索仅命中 `node_modules/playwright-core` 的 codicon（非产品资产）；Canvas 文本经 `internal/render2d/commands.go:27-32` 的键解析到同一组声明，同样无文件可加载。**Correction**：按 §3 执行子集化分包——引入 OFL 许可的 LXGW WenKai 与 IBM Plex Mono 子集 woff2，新增受控 `@font-face`（`font-display: swap` 保回退链行为），并把 `IsAllowedFont` 的守卫范围从「禁止一切 url/@font-face」收窄为「只允许指向本仓子集文件的受控 @font-face 与既有两款字体声明」 | 生产应用面（`cmd/foldflyapp/web/`）+ `internal/ui/tokens.go` 守卫及其测试；Canvas 文本渲染自动继承（同一字体族名） | High |

## Improve first

Finding 1：它是唯一未守住的硬纪律（色板、动效规格、320px/44px、reduced-motion 均已对齐），且合同、运行时路径、修法三证齐全。修好它之后，DESIGN.md §3 的字体表从「声明」变为「生效」，后续所有 UI 工作才有稳定的排版基线。

## Evidence chain

- Surface: `cmd/foldflyapp/web/index.html`（生产入口，Go WASM app 页面）与经其 Canvas 绘制的全部文字面（`internal/render2d` 命令流 → 桥 → Canvas 2D）
- Problem: 指定字体从未加载，生产渲染回退系统字体；守卫禁止 `@font-face`，与 DESIGN.md §3 子集化要求冲突
- Design evidence: `docs/DESIGN.md` §3（字体表 + 子集化注记）、§9（token 唯一来源、测试强制、DOM/画布映射不变）；`internal/theme/theme.go`（色板 Go 唯一来源，已三向一致，不在本次改动范围）
- Owner: `cmd/foldflyapp/web/index.html:26,57,73,83`（CSS 声明）；`internal/ui/tokens.go:13-20,52-64`（字体族常量与守卫）
- Scope and affected surfaces: `cmd/foldflyapp/web/`（新增字体资产 + @font-face）、`internal/ui/tokens.go` 与 `internal/ui/tokens_test.go`（守卫收窄）；`internal/check/architecture_test.go` 确认纯逻辑包是否需加字体资产存在性断言（按需）；文档侧 DESIGN.md §3 在验收后回写实际分包口径（见 Design documentation）
- Uncertainty: 无合同层不确定性。执行层有两点须验证（不阻塞计划）：子集字符集须覆盖 `data/i18n/zh.json` 与 `en.json` 全部文案字符 + 机型名/历史卡片文本，漏字会回退为系统字体（视觉局部不一致但不坏页面）；LXGW WenKai 与 IBM Plex Mono 的上游分发文件体积须在引入时实测（DESIGN.md 预估全量 2–5 MB，子集后目标 ≤1 MB 合计）

## Design decision

执行 DESIGN.md §3 原意：用子集化分包让两款指定字体在生产面真实生效，而不是修订文档降低要求。理由：§3 是现行治理文档（非草案），合同明确；色板与动效两项纪律均已按同类方式守住，字体是唯一欠账；回退链已经完整在声明里，加载失败时页面行为不变（`font-display: swap` + 既有回退链），风险面小。

守卫收窄原则：`IsAllowedFont` 不再禁止一切 `@font-face`/`url(`，而是只允许「指向本仓子集字体文件的受控声明」。具体规则须写成可测断言（见 Changes 第 3 项），防止任意外部字体 URL 混入——保持 §9「不得内联规范外的颜色或字体」的约束力不变。

## Reuse

- `FontHandFamily` / `FontMonoFamily`（`internal/ui/tokens.go:13-14`）：不变，两款字体子集的 `font-family` 名必须与之完全一致（`'LXGW WenKai'`、`'IBM Plex Mono'`），Canvas 与 DOM 共用同一命名
- `internal/theme/theme.go`：10 色 token 唯一 Go 来源，与本次无关、不动
- Exemplar: `cmd/foldflyapp/web/index.html:26` 的 body 回退链（`'LXGW WenKai', 'PingFang SC', 'Noto Sans SC', sans-serif`）——@font-face 只负责把链首字体变成可加载项，回退顺序不变

不需要新抽象：字体资产是静态文件 + 一段 CSS 声明，不引入构建期字体管线框架。执行者用一次性子集化脚本生成 woff2 并把脚本与字符集清单留仓（路径见 Changes），此后增字重跑脚本即可，无需常驻依赖。

## Changes

1. `cmd/foldflyapp/web/fonts/`（新建目录）
   - Change: 放入子集化后的 `lxgw-wenkai-subset.woff2` 与 `ibm-plex-mono-subset.woff2`；OFL 许可随附同目录 `OFL.txt`（LXGW) 与 IBM Plex Mono 的 OFL 文本；字符集清单与生成脚本留在 `cmd/foldflyapp/web/fonts/subset-chars.txt` 与 `scripts/subset-fonts.ps1`（仓库根 `scripts/`，与现有导出脚本同级），字符集来源为 `data/i18n/zh.json`、`data/i18n/en.json` 全部字符串 + `data/planes/index.json` 机型名与历史卡片文本 + ASCII 可见字符全集
   - Preserve: 不引入第三种字体；文件命名带 subset 后缀与全量字体区分
   - Verify: 两文件存在且可被浏览器正常加载（无 404）；OFL 文本文件在仓；字符集清单可由脚本从 i18n 数据重-derived（重跑幂等）
2. `cmd/foldflyapp/web/index.html`
   - Change: 在 `<style>` 开头、`:root` 之后加入两段受控 `@font-face`，`src: url('fonts/lxgw-wenkai-subset.woff2') format('woff2')`、`font-display: swap`，`font-family` 名与既有声明逐字一致（`LXGW WenKai` / `IBM Plex Mono`）；相对路径与 `three-bridge.js` 的 `./vendor/` 同口径，子路径部署安全。既有四处 `font-family` 声明（`:26,57,73,83`）一字不动
   - Preserve: 回退链顺序与字体名不变；无第三方 CDN 引用
   - Verify: 浏览器实测 `document.fonts.check("16px 'LXGW WenKai'")` 与 IBM Plex Mono 均为 true；阻断字体请求时页面回退系统字体且布局不跳动（swap 行为）；e2e-g11 全量仍绿
3. `internal/ui/tokens.go`（`IsAllowedFont`，:52-64) 与 `internal/ui/tokens_test.go`
   - Change: 把守卫从「含 `url(`/`@font-face` 即拒」收窄为受控允许：仅当 CSS 仅含本仓子集路径（`fonts/lxgw-wenkai-subset.woff2`、`fonts/ibm-plex-mono-subset.woff2`) 的 `@font-face` 且字体族名属于两款指定字体时放行；任意其他 `url(`、外部协议（http/https//)、未指定字体名仍拒。同步更新 `tokens_test.go:43-44` 负例语义（evil.woff2 与裸 `@font-face { font-family: x }` 继续被拒），新增受控 @font-face 正例
   - Preserve: §9 纪律不放松——规范外的字体与外部资源依旧被测试拦下；`tokens.go:10-11` 注释「No font file is loaded」须改写为如实口径（子集文件由 web/fonts 提供）
   - Verify: `go test ./internal/ui/` 全过；负例（外部 url、未知字体、`@font-face` 指向仓外文件）被拒、受控正例放行
4. 构建产物连带项：`cmd/foldflyapp/web/fonts/` 须被静态交付路径包含
   - Change: 核对 Makefile `build-app` 与静态站点组装路径无白名单过滤；若有逐文件复制清单则补上 `fonts/` 目录，避免「源码在、产物丢」
   - Preserve: 既有 wasm/three/vendor 复制行为不变
   - Verify: 隔离构建产物目录含 `fonts/*.woff2`，devserver 以 `font/woff2` 正常返回

## Scope

- Inherit: 生产应用全部 DOM 文本面与 Canvas 文本（同一字体族名，自动继承）；英文模式（IBM Plex Mono 覆盖拉丁数字）与中文模式（LXGW WenKai 覆盖中文）均在同一子集内
- Verify: `internal/check/architecture_test.go` 纯逻辑包清单是否需新增「字体资产存在且被 HTML 引用」的断言（建议加一条轻量存在性断言）；`docs/ui-reference.html` 仅作参考页，不改、不加载子集（它不在生产路径）
- Exclude: TS 基线 `src/` 与根 `index.html` 的样式（迁移期对照资产，不动）；`cmd/foldfly/web/` G2 探针页；任何规范外字体与图标字体方案；字体全量直引

## Validation

- Product: 本地起 devserver 打开生产页，标题/文案呈手写楷体、成绩数字等宽对齐；断网/阻断 woff2 时回退系统字体且无布局跳动；核心流程（选纸→折叠→投掷→结算）文字可读无缺字（豆腐块）——以中文文案全量字符集做缺字检查（`document.fonts.check` 逐模式抽样 + 截图抽查图鉴/纪录墙/hangar 面板）
- Interface: 中英文双切（LXGW 子集覆盖中文、英文走 IBM Plex Mono 与回退）、320px 窄屏（字体切换不改变控件尺寸，44px 目标不被行高变化破坏）、`prefers-reduced-motion`（与字体无关，不受影响）
- System: `IsAllowedFont` 负例仍拒外部/未知字体；字体族名与 `FontHandFamily`/`FontMonoFamily` 逐字一致由测试锁定；无新增并行字体声明点（HTML 与 tokens.go 与子集文件三者同名）
- Repository: `go test ./internal/ui/ ./internal/check/` → 全过；`node node_modules/@playwright/test/cli.js test --config=playwright.g11.config.ts --workers=1 --retries=0`（经仓库 `make e2e-g11` 或隔离配置）→ 全部通过；`git diff --check` → 无输出

## Stop conditions

- Stop if 子集生成后实测发现 i18n 文案字符无法全覆盖（非 OFL 字体的字符集缺口），或两款子集 woff2 合计体积超过 2 MB 仍压不下来——此时回到决策点重新选「修订 DESIGN.md §3 为纯声明回退」或分更细的子集包，不得直接引入全量字体绕过
- Stop if `IsAllowedFont` 收窄后出现无法用单一规则区分「受控 @font-face」与「任意 @font-face」的情形，导致守卫被迫全放开
- Stop if 字体加载改变任何 DOM id/data-*/aria 或 960×600 画布映射（DESIGN.md §9 第三条）

## Design documentation

- After acceptance and validation: 在 `docs/DESIGN.md` §3 的 LXGW 行注记后补一条落地口径：「子集 woff2 由 `scripts/subset-fonts.ps1` 从 i18n 数据生成，置于 `cmd/foldflyapp/web/fonts/`，受控 `@font-face` 由 `internal/ui/tokens.go:IsAllowedFont` 守卫（只允许此二文件）」；`internal/ui/tokens.go:10-11` 注释同步改写。文档改动由执行者在验收后同批提交，本计划不先改文档。
