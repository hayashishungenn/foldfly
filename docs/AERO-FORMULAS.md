# 桌面飞行模型的几何与气动力

正式成绩使用 `legacy-empirical-v7`。[飞行入口](../internal/flight/flight.go) 在 `Prepare` 中提取几何并应用调校，`Run` 调用积分器。[求解器](../internal/aero/solver.go) 计算每一步的气动力和力矩。质量、重心、翼面积和展弦比从实际折叠结果计算，禁止按机型手调。


参考坐标与单位见 [COORDINATES.md](COORDINATES.md)。所有角度内部为弧度、长度 m、质量 kg、力 N、力矩 N·m、压强 Pa、密度 kg/m³、黏度 m²/s。

## 1. 几何与质量属性(extract.go, mass3d.go)

| 量 | 公式 / 方法 | 单位 | 分类 | 来源与适用条件 | 调用方 |
|---|---|---|---|---|---|
| 纸层总面积 | Σ area(polygon),层重叠按每层分别计 | m² | 【G】 | shoelace 面积,凸剖分后逐层累加 | extract→mass/inertia |
| 总质量 m | Σ(层面积) × gsm / 1000 | kg | 【G】 | gsm 为 g/m²,除以 1000 得 kg/m²;A4 80gsm=4.9896 g 可独立解析校验 | extract→integrator/solver |
| 重心 CG | 3D 面片路径:Σ(Aᵢ·centroidᵢ)/ΣAᵢ;2D 路径:翼层加质心 + 机身层投影替换 | m | 【G】/【C】 | 3D 路径由 massFaces3d 精确积分;2D 路径中机身竖直层 x 坐标以 bodyAxisX 代替,属等效投影近似 | extract→pitch moment/AC 余量 |
| 翼面投影面积 S | 翼层多边形并集(非负面积环差) | m² | 【G】 | `internal/geomunion` 计算投影并集;重叠纸层**不**重复计入受力面积 | extract→q/AR/CD |
| 翼展 b | max(x) − min(x) of wing layers | m | 【G】 | 平展投影宽度 | extract→AR/solver |
| 翼弦 c | max(y) − min(y) of wing layers | m | 【G】 | 纵向全长;平均气动弦以面积/展长替代时不另算 | extract→Re/静稳定余量 |
| 展弦比 AR | b² / S | — | 【G】 | 标准定义 | extract→CLα/CDi |
| 机身侧面积 | 中条机身层投影并集 | m² | 【G】/【C】 | 竖直机身按侧视投影,左右半幅可重合 | extract→bodyRatio/侧向稳定 |
| 湿润面积 S_wet | 2×(翼轮廓并集 + 机身侧面积) | m² | 【C】 | 双面近似,忽略折层间不可湿表面与机身厚度 | extract→skinFriction |
| 俯仰惯量 Iyy | Σ∫(y−CG_y)² dA × gsm/1000 + 竖直高度贡献 | kg·m² | 【G】/【C】 | 2 点高斯积分精确至三次;竖直贡献按 bodySide 二阶矩 | extract→pitchAcceleration |
| 翼面阻尼二阶矩 | ∫y_rel² dA / S | m² | 【G】 | 解析多边形二阶矩 | extract→pitch damping |
| 等效摩擦弦 | (Σchord / ∫√chord dx)² | m | 【C】 | 层流板等效弦,使 q·cf(S,S_wet) 与条带积分一致 | extract→skinFriction |
| 气动焦点 AC | 逐 x 条带前缘 1/4 弦加权 | m | 【C】 | 经典四分之一弦近似,非实测压力中心 | extract→staticMargin/solver |
| 静稳定余量 SM | (AC_y − CG_y) / c | — | 【C】 | 正=稳定 | extract→UI/诊断/门控 |
| 龙骨后舵臂 | ΣA_aft·(centroid_y−CG_y)/ΣA_aft | m | 【G】/【C】 | 竖直龙骨面积分布几何推导 | extract→风标稳定 |
| 3D 面片面积 | 扇形三角化叉积 | m² | 【G】 | 空间多边形三角积分 | mass3d→3D 质量/CG |

## 2. 基础气动力(model.go)

| 量 | 公式 | 分类 | 来源与适用范围 |
|---|---|---|---|
| 有限翼升力斜率 CLα | 2π·AR/(AR+2) | 【C】 | 小展弦比修正的经典有限翼公式;与 Polhamus Kp 中斜率(2πAR/(AR+2√(1+(AR/2)²)))来源不同,**不可混用** |
| 失速过渡 | (1−tanh((abs(α)−14°)/6°))/2 | 【E】 | JFM 2022 §5 平板失速实验拟合(14°/6°) |
| 分离流升力 | 0.95·(CLα/5.2)·sin(2abs(α)) | 【E】 | JFM 平板实验 0.95 与二维斜率 5.2 归一 |
| 低迎角升力 | attachedSlope·sin(abs(α)),系数由过渡连续条件求得 | 【C】 | 连续拼接,非实测 |
| 零升阻力 CD0 | 0.025 + 0.01·(b·c/S) | 【P】 | 经验拟合值,非几何精算 |
| 诱导阻力 CDi | CL²/(π·AR·0.8) | 【C】/【P】 | 诱导阻力经典式,0.8 奥斯瓦尔德效率为经验取值 |
| 分离流/背向阻力 | (1−过渡)·1.9·sin²abs(α) | 【E】 | JFM 平板背流系数 1.9 |
| skinFrictionCoefficient | 1.328/√(V·c_eq/ν),翼+机身分别算后归一到 S | 【C】/【X】 | 层流平板公式,**实验对照选项** dragModel='skin-friction',不含形状/干扰阻力 |
| pitchAcceleration | q·S·(−normal·lever − slope·ω·dampingArm/V [+ axial·cgDepth]) / Iyy | 【C】/【X】 | 四分之一弦压力中心 + 分布阻尼近似;高度力矩为实验选项 |

## 3. 经验构型门控与代理(`internal/aero/empirical.go`)

| 参数 | 公式 | 分类 | 物理含义 |
|---|---|---|---|
| fullness | S/(b·c) | 【G】 | 几何比值,但用作“钝头折痕”门控输入是经验映射 |
| cambered | smoothstep(0.61,0.655,fullness) | 【P】 | 无实测拱度;用饱满度代理“折叠机头是否形成弯度” |
| enduranceMode | cambered·smoothstep(1.45,1.68,AR)·smoothstep(0.062,0.042,SM) | 【P】 | 为 Sky King 量级拟合的高 AR/低 SM 门控,非可测物理属性 |
| penetratorMode | cambered·smoothstep(0.095,0.12,SM)·smoothstep(1.08,1.4,c/S) | 【P】 | 为 Mach 5 拟合的高 SM 穿透门控 |
| distanceGliderMode | cambered·(1−endurance)(1−penetrator)·smoothstep(0.92,1.04,c/b)·smoothstep(0.088,0.068,SM) | 【P】 | 为 Suzanne 拟合的宽弦门控 |
| clCamber | 1.92·slowEndurance | 【P】/【U】 | 拱度升力增益系数 1.92 无实测来源,门控产物 |
| eOswald | 0.8+0.15·distanceGlider+0.05·penetrator+7.2·slowEndurance | 【P】/【U】 | **最高约 8.2,远超经典 e≤1**;是为 2D 复现室内滞空的工程等效,非真实 Oswald 效率 |
| weightSupport | 0.76+0.0512·distanceGlider−0.0285·penetrator+0.224·slowEndurance | 【P】 | 配平升力占重量比例的经验拟合 |
| finenessPenalty | 1+0.45·max(0,1.05−c/b)+0.25·bodyRatio | 【P】 | 机身/折层附加 CD0 经验惩罚 |
| climbUnload / steepClimbPenalty / climbDragOpen / highSpeedEnduranceBrake | smoothstep 组合,系数 0.024/0.62/0.035/0.55 等 | 【P】 | 爬升姿态修正,无独立实验来源 |
| ShapeKeep | 最大值为 1 | 【P】 | 材质定形参数，影响经验升力与阻力计算 |

**这些系数全部不是几何精确推导的结果,不得在 UI/文档中描述为几何计算值。**

## 4. 侧向稳定

| 量 | 公式 | 分类 | 来源 |
|---|---|---|---|
| cyBeta | 1.1·(1+0.5·min(1,bodyRatio)) | 【P】 | 平板侧力系数工程估计 |
| cnBeta | π·(A_keel_aft·l_t)/(S·b) | 【C】 | 低 AR 尾鳍斜率 2π·2/(2+2)=π × 尾鳍体积 |
| cnrNorm | −2·cnBeta·(l_t/b) − cyBeta/3 | 【C】/【P】 | 尾鳍阻尼经典式 + 翼面展向阻尼类比(1/3 为展向二阶矩归一) |
| clBeta | −1.1·(bodySideArea·cgDepth)/(S·b) | 【P】 | 龙骨/钟摆横滚恢复代理 |
| clpNorm | −2.2·AR/(AR+1.5) | 【P】 | 滚转阻尼工程估计 |
| Ixx/Izz | m(b/4)² / Iyy+m(b/4)² | 【C】/【P】 | 翼质量分布代理 |

## 5. 分析指标

[气动分析](../internal/aero/analysis.go) 提供极曲线、雷诺数、发射角扫描和稳定性估计。前缘涡升分解和近地减阻估计供分析使用，不可作为额外修正重复加到飞行轨迹上。

## 6. 时间步与落地

[积分器](../internal/aero/integrator.go) 默认以 240 Hz 推进，轨迹以 30 Hz 采样。落地时在相邻计算步之间插值。显示帧率不参与成绩计算。实验性高度力矩和摩擦阻力模型只用于对照，参数见 [常量表](../internal/aero/constants.go)。

修改公式后按[校准与回归检查](AERO-VALIDATION.md)复核。
