# Cockpit Sphere — Swift 3D 驾驶舱原型

V1: macOS + RealityKit 八面体球体 + 实时数据

## 要求

- macOS 14+ (Sonoma) 或更高
- Swift 5.9+ (Xcode 15+ 或 Swift toolchain)

## 运行

### 命令行

```bash
cd tools/cockpit-sphere
swift run
```

首次会编译依赖（~30s），之后启动很快。

### Xcode

```bash
cd tools/cockpit-sphere
open Package.swift
```

然后在 Xcode 里 Cmd+R 运行。

## 首次配置

启动后填：

- **API 地址**：`https://matrix-os-test.fly.dev`
- **JWT Token**：从 `POST /api/auth/login` 拿到的 bearer token
- **Area ID**：`area-3ddc7cfbc5fa73691b3ef271`（测试环境 smart_data area）

配置存 `UserDefaults`，下次启动自动加载。

## 交互

- **球体中央** = 系统整体
- **6 个彩色球** = 6 个实体 (Area/Room/Flow/Task/Seat/MCP)
  - 位置：八面体顶点（上 Area, 下 MCP, 四周 Room/Flow/Task/Seat）
  - 颜色：🟢🟡🔴 由诊断引擎决定
  - 连线：表明都是同一系统的一部分
- **点击球** → 右侧 panel 显示该实体详情 + issues
- **拖动球体** → 旋转视角
- **底部 chip** → 实体快捷切换（和点击球等效）
- **30s 自动刷新**

## 架构

```
Sources/CockpitSphere/
├── CockpitSphereApp.swift   # @main 入口
├── ContentView.swift        # 主界面 (球 + panel 分屏)
├── SphereScene.swift        # RealityKit 3D 球体
├── CockpitAPI.swift         # HTTP 客户端 + 状态
├── Models.swift             # JSON decode + Entity 映射
└── EntityPanel.swift        # 右侧实体详情 panel
```

## v0.1 范围

- ✅ 球体 + 6 实体 marker + 健康色
- ✅ 点击选中 + 右侧 panel
- ✅ 每个实体的数据视图 (Area/Room/Flow/Task/Seat/MCP)
- ✅ 诊断 issues 按实体过滤显示
- ✅ 拖动旋转
- ✅ 30s 自动刷新

## v0.2 待做

- 缩放手势（Z 意图切换）
- 上下拖动（Y 深度切换）
- Issue 粒子动画（红点从有问题的区域飞出）
- Z=行 轨道按钮（拉近时显示）
- Evolution 字段（趋势箭头 + pattern 标记）
- visionOS 版本
