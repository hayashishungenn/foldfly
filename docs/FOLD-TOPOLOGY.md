# 折纸拓扑与三维几何

[机型目录](../data/planes/index.json) 指定七款机型的折序。[加载器](../internal/fold/planes.go) 读取随 Go 内核嵌入的 JSON，折纸引擎版本为 6。

## 从折序到画面

1. [引擎](../internal/fold/engine.go) 按步骤和子操作执行裁剪、反射、层叠、翻面和展翼。[折痕偏移](../internal/fold/adjust.go) 在重放前应用。
2. [拓扑追踪](../internal/fold/topology.go) 保留面片来源及层序。重叠纸层的质量分别计算，翼面投影并集只计算一次。几何容差见[常量定义](../internal/fold/constants.go)。
3. [三维几何](../internal/fold/geometry3d.go) 生成展翼面片。质量计算使用物理面片，Godot 使用展示网格。视图旋转和[折叠动画](../internal/fold/animate.go)不改变计算结果。
4. [桌面会话](../internal/desktop/session.go) 管理折序游标、撤销、重做及草稿。回放使用已记录的几何身份和轨迹，避免混用不同投掷的数据。

## 修改折序时的检查

运行 `make test`，重点查看[机型重放](../internal/fold/planes_test.go)、[拓扑与签名](../internal/fold/engine_test.go)和[动画](../internal/fold/animate_test.go)。确保各步面积守恒、相同输入可重复重放、动画终态与提交几何一致。

模型采用线性层序与零厚度面片，复杂锁头的局部遮挡和倾斜翼根投影存在近似。不能据此判定任意曲面折叠或纸层碰撞是否可行。
