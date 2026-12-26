# 坐标、方向与单位

| 空间 | 约定 | 对应实现 |
|---|---|---|
| 纸面 | 左上角为原点，x 向右，y 向机尾，机头朝 −y | [折叠引擎](../internal/fold/engine.go) |
| 折叠网格 → 机体 | 纸面 x 向右、y 向尾、z 向上。三维显示将局部顶点和法线映射为 (−y, z, x)，再应用飞行姿态。世界轨迹不重复转换 | [sheet_to_body](../godot/scripts/flight_view_3d.gd) |
| 飞行世界 | x 向前，y 向上，z 向投掷者右侧。释放高度 1.5 m | [积分器](../internal/aero/integrator.go) |
| 机体 | n̂ 为前向，r̂ 为右翼方向，û 为上方 | [求解器](../internal/aero/solver.go) |
| Godot 视图 | 纸面像素和三维相机仅用于展示，飞行结果取自 Go 轨迹 | [折纸画布](../godot/scripts/paper_canvas.gd)、[飞行视图](../godot/scripts/flight_view_3d.gd) |

输入角度用度，求解器用弧度。长度用米，时间用秒，质量用千克，力用牛顿，力矩用牛米。克重从 g/m² 转换为 kg/m² 时除以 1000。动压 q = ρV²/2，升力 L = qS·CL，阻力 D = qS·CD。

## 角度与风向

- 俯仰 θ:绕机体右轴 r̂;θ>0 = 机头上仰;发射时 θ=angle·π/180。
- 偏航 ψ:绕世界 +y;ψ>0 = 机头转向 +z(右);机体右轴 r̂=(−sinψ, 0, cosψ)。
- 横滚 φ:绕机体前向 n̂;实现中 φ>0 时升力侧倾分量取 +sinφ·r̂,横滚恢复项按 φ 与 β 的符号约定计算(见[侧向稳定](AERO-FORMULAS.md))。
- 迎角 α:`atan2(−vbU, vbF)`,其中 vbF=空速·n̂、vbU=空速·û;α>0 = 来流从机翼下方来。
- 侧滑 β:`atan2(vbR, vbF)`;β>0 = 来流来自机体右侧。
- 力矩:俯仰力矩绕 r̂(+ 抬头),偏航绕 +y(+ 右转),横滚绕 n̂;力矩单位 N·m,角加速度 rad/s²。
- 重心 CG:纸层面积加质心(m);气动焦点 AC:四分之一弦面积加权(m);**阻力方向**与相对空速相反,升力垂直于相对空速。
- 相对空速 u = v_ground − v_wind;风速 `wind>0` = 顺风(沿 +x),`crosswind>0` = 吹向 +z。

## 机体轴分解

```
n̂ = ( cosθ·cosψ,  sinθ,  cosθ·sinψ )
r̂ = (−sinψ,       0,     cosψ       )
û = (−sinθ·cosψ,  cosθ, −sinθ·sinψ )
vbF = u·n̂,  vbR = u·r̂,  vbU = u·û
α = atan2(−vbU, vbF);  β = atan2(vbR, vbF)
升力方向 l̂ = normalize(û − (û·û̂_air)·û̂_air)   // 机体上方在垂直于空速平面内的投影
合力 F = L·(cosφ·l̂ + sinφ·r̂) − D·û̂_air − S_side·r̂
```
