# Godot 桌面视觉规范

机库以蓝天、山谷、湖面和纸飞机为主景，七款机型可直接选纸，悬停查看机型故事。工作台用浅蓝底和墨蓝文字，橙色翼带帮助辨认机翼朝向。折纸和飞行时，画布与轨迹优先，装饰不能遮挡操作目标。

## 色板

[主题常量](../godot/scripts/theme_tokens.gd) 统一提供颜色和字体。正文、边框与背景分别使用对应常量，朱红文字使用 `mark_red_text()` 提高浅色背景上的对比度。

| Token | Hex | 用途 |
|---|---|---|
| `PAPER` | `#EFF6FC` | 全局纸面底色 |
| `GRID_LINE` | `#C9DCEB` | 方格纸纹理线(极低对比) |
| `INK` | `#123253` | 正文/笔迹/主按钮,墨水蓝 |
| `PENCIL` | `#546479` | 次级文字、标注,铅笔灰 |
| `SKY` / `SKY_HI` | `#8FC7E8` / `#DCEFF9` | 纸面插图、风向和高度曲线 |
| `GRASS` | `#7FA86B` | 成功状态提示 |
| `MARK_RED` | `#E25431` | 朱红批注:强调、纪录线、山折记号 |
| `GOLD` | `#C9A227` | 纪录徽章、图鉴荣誉层 |
| `PAPER_BACK` | `#D8EBFC` | 纸张翻面后的背面色 |
| `PAPER_LIGHT` | `#FFFFFF` | 浅色纸面 |
| `LINE` | `#D5E4EF` | 分隔线 |
| `NIGHT` | `#111F33` | 夜间背景 |
| `NIGHT_CARD` | `#1D324C` | 夜间面板 |
| `NIGHT_TEXT` | `#EFF5FA` | 夜间正文 |

## 场景和动效

- [山谷](../godot/scripts/valley.gd) 使用独立的固定随机种子，网格由各视图共享。天空、地表和湖水通过着色器绘制，场景光照不参与物理计算。
- 机库的纸飞机为示意模型。折纸完成、发射台和试飞使用真实折叠面片，参见[坐标约定](COORDINATES.md)。追踪镜头按样本时间前后取点，回放拖动时保持地平线稳定。
- 顶栏状态岛显示阶段、折纸进度或回放状态。切页短暂展开纸面，主题切换使用镜面过渡。焦点流光、按压回弹和纸屑仅响应操作。装饰层不拦截输入。
- 顶栏动效开关与折纸动画开关联动。`FOLDFLY_REDUCE_MOTION=1` 让程序以关闭动效的状态启动。主题和动效设置仅在本次运行有效。试飞和回放继续按照实际轨迹播放。

## 字体和布局

- 正文优先使用霞鹜文楷，数值优先使用 IBM Plex Mono。缺少字体时使用主题中的系统字体回退顺序，复用缓存的字体资源。
- [主场景](../godot/scenes/main.tscn) 以 1280 × 720 为布局基准。窄窗口检查机型列表滚动、滑杆、底部按钮和存档恢复提示。交互目标高度至少 44 像素。
- [纸面画布](../godot/scripts/paper_canvas.gd) 应区分目标折痕、拖拽反馈与已提交几何。关闭动画后直接显示终态。
- [飞行视图](../godot/scripts/flight_view_3d.gd) 使用内核提供的网格和轨迹。暂停、回放和相机操作只改变展示状态。

## 验收

运行 `make godot-test-macos` 检查布局、焦点和输入信号。文字裁切、字体回退和实际渲染效果还需在原生窗口核对。

## 场景实现参考

| 参考源码 | FoldFly 的实现取舍 |
|---|---|
| [GDQuest 天空](https://github.com/gdquest-demos/godot-4-stylized-sky/blob/8b7168395a3b09aa11e36394467cf627b5fd521d/sky/stylized_sky.gdshader) 与 [Clay John 体积云](https://github.com/clayjohn/godot-volumetric-cloud-demo/blob/6f5ecab924fa1493d5e9eeea6dc7ae5b684eb184/clouds.gdshader) | 天空使用本地生成的二维噪声纹理，沿视线分层采样，控制云底和云顶的明暗。 |
| [Terrain3D 地表](https://github.com/TokisanGames/Terrain3D/blob/ea9067bfcecf8f91d2db0cf96697b4ff7010f5a7/src/shaders/auto_shader.glsl) | 以坡度、高度和距离决定岩石、积雪和远处雾色，试飞场无需载入外部地形插件。 |
| [Malidos 水面](https://github.com/Malidos/Stylized-Water-Shader/blob/81e2fbcb182ee5e8a56f1979ac658d90b318eef8/ocean.gdshader) | 湖面根据视角和两层不同频率的波纹着色，关闭动效即停止更新。 |
| [OpenRCsimulator 追踪镜头](https://github.com/bultodepapas/OpenRCsimulator/blob/18002b9905ab0b646d05a515b92b6a9bb1bf12bb/app/render/camera/chase_view.gd) | 保持世界上方向，取相邻轨迹样本确定前视量，避免相机响应依赖上一帧。 |
