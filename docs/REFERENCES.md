# 机型与物理模型参考资料

[桌面机型卡片](../godot/scripts/main.gd) 使用历史成绩介绍机型。校准输入和目标见[校准说明](AERO-VALIDATION.md)。历史成绩、模拟成绩和校准目标应分别标注。

## 机型与历史成绩

| 年份 | 机型 | 纪录 | 设计者 / 掷手 | 报道出处 |
|---|---|---|---|---|
| 2012 | **Suzanne** | 距离 69.14 m(226 ft 10 in),保持十年 | John Collins 设计,橄榄球手 Joe Ayoob 掷出 | [Paper Ace 专文](https://paperace.com/john-collins-and-joe-ayoob-paper-airplane-pioneers)、[Make: 教程](https://makezine.com/projects/worlds-best-paper-airplane) |
| 1970s | **Nakamura Lock** | 红牛世界纸飞机锦标赛常客、世界五大经典之一 | 中村英二（Eiji Nakamura，日本折纸大师） | [Red Bull Paper Wings 官方](https://www.redbull.com/int-en/events/red-bull-paper-wings)、[Fold 'N Fly 教程](https://www.foldnfly.com/1.html) |
| 2022.4 | 韩国三人组机型 | 距离 77 m | 韩国团队 | [CNN 报道中提及](https://www.cnn.com/2023/04/14/world/paper-airplane-boeing-engineers-world-record-scn) |
| 2022.12 | **Mach 5** | 当时距离纪录 **88.31 m**(289 ft 9 in) | Boeing 工程师 Dillon Ruble、Garrett Jensen、Nathaniel Erickson | [CNN](https://www.cnn.com/2023/04/14/world/paper-airplane-boeing-engineers-world-record-scn)、[AIAA 公告](https://aiaa.org/2023/04/17/boeing-engineers-break-world-record-for-longest-paper-airplane-flight) |
| 2009–2010 | **Sky King** 与 **Zero Fighter** | 当时滞空纪录 27.9 s → **29.2 s** | 户田拓夫(Takuo Toda,日本) | [Paper Ace 专文](https://paperace.com/takuo-toda)、[折法教程](https://www.instructables.com/Fold-Your-Own-Sky-King-Paper-Airplane-World-record) |
| 1998 | **Blackburn Glider** | 滞空 **27.6 s**,保持 13 年 | 航空工程师 Ken Blackburn | [paperplane.org 官方](http://www.paperplane.org/)、[Guinness 纪录](https://www.guinnessworldrecords.com/) |
| 2025.12 | 中国团队机型 | 距离 **98.43 m** | 刘立文及团队 | [吉尼斯纪录](https://www.guinnessworldrecords.com/world-records/farthest-flight-by-a-paper-aircraft) |
| 2026.2 | 中国团队机型 | 滞空 **31.2 s** | Rao Chongyi 等团队成员 | [吉尼斯纪录](https://www.guinnessworldrecords.com/world-records/longest-time-flying-a-paper-aircraft) |

## 校准目标的出处

- Sky King 的 2009 年成绩为 27.9 秒；户田拓夫 2010 年创造的 29.2 秒成绩使用的是 Zero Fighter，不能直接作为 Sky King 的实测成绩。参见 [户田拓夫作品出版商 Tuttle 2026 产品目录](https://tuttlepublishing.com/content/docs/TuttlePublishing_TradeCatalog_Spring2026.pdf) 与 [WIRED 对 2009 年纪录的报道](https://www.wired.com/2009/08/st-alphageek-2/)。29.2 秒可继续作为滞空挑战的历史目标，但不能充当 Sky King 几何模型的实测校准值。
- Guinness 对 Mach 5 距离的公制报道为 88.31 m；程序使用的 88 m 是近似挑战目标。参见 [Guinness World Records](https://www.guinnessworldrecords.com/news/2026/5/evolution-of-the-paper-plane-flight-and-how-far-its-actually-possible-to-throw-one)。
- Mach 5 团队的 Garrett Jensen 表示纪录使用 A4、100 gsm；[General Aviation News 转载的团队采访](https://generalaviationnews.com/2023/03/21/paper-airplane-sets-world-record/)有原话。校准报告的投掷速度仍是示例，不能当作该次实测速度。

- 关于 Mach 5 的折序：纸飞机资料站 [Fold ’N Fly 的纪录报道](https://www.foldnfly.com/lounge/paper-plane-distance-world-record.php)称原始设计未公开；[一篇日本纸飞机作者的分析](https://ameblo.jp/kamihikouki-creator/entry-12805318880.html)也指出网上类似折图属于推测。这些是二手资料，不能证明其现今法律或保密状态，但足以说明不能将未经证实的教程当作原机。

## 折叠几何与层序

- Demaine(MIT):[厚纸折叠与层序偏移算法](https://erikdemaine.org/papers/ThickFolding_JMR/paper.pdf) —— 层序问题的权威处理。
- [Flat origami is Turing complete (arXiv 2309.07932)](https://arxiv.org/html/2309.07932v4) —— 说明为何自由折叠不能低估。
- [从折痕图自动生成分步折序(ACM SRC)](https://src.acm.org/binaries/content/assets/src/src/2013/hugoakitaya.pdf) —— 折序数据结构的参考。
- [折痕图数据结构入门](https://jpcasabianca.com/journal/origami-crease-patterns)。

## 空气动力学

- 升阻曲线参考 [Journal of Fluid Mechanics: Centre of mass location, flight modes, stability and dynamic modelling of gliders](https://doi.org/10.1017/jfm.2022.89) 第 5 节的平板实验模型：采用失速过渡和正面迎风阻力，并结合本项目由翼面计算的有限展弦比升力斜率。其参数来自平板实验，不等于对具体折纸飞机的实测校准。

- 几何、惯量和经验系数的适用条件见[气动公式](AERO-FORMULAS.md)。
- 实验性刚体模型的坐标、力矩与验证范围见[六自由度验证](FLIGHT3D-VALIDATION.md)。
