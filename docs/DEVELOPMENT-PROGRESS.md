# FoldFly 持续开发进度（单代理串行执行）

> 路线复用 `docs/GO-REWRITE-PLAN.md`（G0–G12）与 `docs/GO-PARITY.md`（等价台账），
> 本文件只记录本轮持续开发的任务状态与恢复入口，不重复建设路线文档。
> 状态：TODO / IN_PROGRESS / REVIEW / VERIFY / DONE / BLOCKED。
> 自 `0218f7a`（2026-12-02，9 项收口修复已合入并推送）起算。

## 环境基线

- HEAD：`0218f7a` main（与 origin/main 同步）
- 工具链：go 1.27.4 windows/amd64 ✓ / node v26.14.0（与证据链 v26.13.1 漂移，cutover 预检阻断中）/ npm 11.21.3
- 基线门禁：`go test ./...` 24 包全绿 / `calibrate` 6/6 / 旧 e2e 30/30 证据有效
- 约束：本地提交、不 push；不建/切/合/删分支；不动 pre-go-baseline 与回滚包

## 任务清单

| 编号 | 阶段 | 任务 | 优先级 | 状态 | commit | 备注 |
|---|---|---|---|---|---|---|
| G11-A | G11 | Go/TS 功能等价矩阵 | P0 | IN_PROGRESS | – | 27 项逐项定级，输出即修复清单 |
| G11-B1 | G11 | 侧风漂移 `crosswind×duration×0.25` 应用层近似核查 | P0 | DONE | `11372d8` | 侧风通道按 TS 完整移植（横向 gates＋偏航/滚转力矩＋配平俯仰力矩＋中点积分＋±4 验证）；3 向量与 TS 差 ~1e-13；零侧风快路径逐位不变；应用层 ×0.25 近似已删，drift 取积分值 |
| G11-B2 | G11 | 材质/折痕偏差/上反角/翼尖/后缘调校是否参与模拟 | P0 | DONE | `c6d46ff` | grade→shapeKeep 已接线（非copy纸成绩变化，TS对等）；自由模式TrimAero接线（今日恒零，行为不变）；比赛用match.grade；winglet/trailingEdge/foldQuality/springback与TS一致无效应；adjustments缺引擎能力→记G11-C；官方赛纸/克重来源差异→记B3/B4 |
| G11-B3 | G11 | 预演与实际投掷配置快照一致性 | P1 | DONE | `df62fb3` | 预演已接线（与throw同一快照＋key缓存，官方赛隐藏）；reviewing快照（C-03）＋未点下一位禁再投；EffectiveThrow纯函数；被throw覆盖的滑块按TS锁定；Ghost对比记G11-E |
| G11-B4 | G11 | 结算参数来源（禁从可变 UI 状态重读） | P1 | DONE | `9e3cce1` | throw时快照lastLaunch/lastPlane，结算只读快照；官方赛/生涯环境进sim（建赛用当前纸，弃a4硬编码）；新会话抛弃旧轨迹；幽灵读快照机型；mid-flight切自定机型打挑战记B5；share缺grade/result记B5 |
| G11-B5 | G11 | 生涯失败显示成功 / 自定义机型污染经典纪录 / 模式间污染 / 写入失败提示 / 幽灵版本绑定 | P0 | DONE | `b928b62` | 生涯成功/失败分支、生涯官方 bypass custom、flightDesign 隔离＋快照预演、按改进写幽灵＋写失败提示、share 编码 grade/result/trim、shared-result 按 MatchesSharedResult 判定 |
| G11-C | G11 | 折纸工作台能力恢复 | P1 | DONE | – | 引擎 C-1..C-6 落地（adjustProgram/offset/workshop 状态机/试飞门禁/兼容预检＋单测）；接线：全局 trim（链接/机库播种＋sliders）、调校进真实几何、设计试飞门禁、折纸入口预检；残差记 G11-E：指针手折交互 C-7、自动演示 C-8、live 草稿存取 C-11 |
| G11-D | G11 | 自由设计与机库等价 | P1 | DONE | `6f0a9e8` | R0 7 项缺口关闭（种/层/展翼开关、提交预检、撤销/清空/存取、新建语义、试飞 trim 归零、机库修订/搜索/收藏/删除/隔离操作）；残差记 G11-E：设计分享回执 D-4、版本对比详情 D-10、画布视觉抛光 D-13 |
| G11-E | G11 | 试飞/渲染/音效完整接线 | P1 | IN_PROGRESS | – | 前置：G11-A；R0 矩阵已落盘（REVIEW-LOG）：P1×5 音频接线/拖拽蓄力/幽灵显示/对比画布/投掷锁定＋C-7 手折＋C-11 草稿；P2×6 庆祝/shared 展示/自动演示/D-4 回执/D-10 详情/D-13 抛光。R1 起串行修复 |
| G11-F | G11 | 存档世代原子切换（f5-a6→f6-a7） | P0 | TODO | – | 前置：G11-B…E 证据齐 |
| G11-G | G11 | E2E 等价与完整验收（30/30 对标） | P0 | TODO | – | 前置：G11-F |
| G12 | G12 | 双跑、预检与正式切换 | P0 | BLOCKED | – | 阻塞：回滚包缺失 + Node 漂移 + 缺独立审核能力 |

## 恢复入口

- 当前任务：G11-E（试飞/渲染/音频完整接线；前置：D 已合入 `6f0a9e8`，工作树待提交文档）
- 下一步：E 逐项审计（C-7 指针手折、C-8 自动演示、C-11 live 草稿、D-4 分享回执、D-10 版本对比详情、D-13 画布抛光＋幽灵显示/对比画布/拖拽蓄力/投掷按钮状态/ shared-result 抛光）→ 缺口修复 → 每任务 R0→R5 走完后原子提交
