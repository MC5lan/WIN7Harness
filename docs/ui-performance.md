> **历史文档**：本文描述 v3.0.0 之前的 GDI/Canvas 自绘界面；该界面和相关脚本已移除。

# UI 大 transcript 性能测量

目标：不改 GDI 架构，先量出「长会话滚动/绘制」的真实耗时，再决定是否值得动 UI 层。

## 工作负载

`scripts/ui_regression.ps1` 会构造一个临时数据目录：

- 60 个短会话，用于会话列表/懒加载；
- 1 个 400 条消息的长会话，包含多段 Markdown 代码块和 400 个工具卡片；
- 启动真实 exe，设置 `WIN7H_PROFILE=1`；
- 在 chat 页连续滚轮 12 次（每次 6 格），等待 `flushPerf` 的 5 秒聚合；
- 继续跑原有的页面导航、懒加载、返回按钮检查。

应用内的 `[perf]` 聚合由 `internal/app/perf.go` 输出：

```text
[perf] page=chat frames=... paint(avg=... max=...) timer(avg=... max=...) wheel(n=... avg=... max=...) wheelpaint(n=... avg=... max=...)
```

## 运行

在仓库根目录，先准备 `dist\WIN7Harness-amd64.exe`，然后：

```powershell
powershell -ExecutionPolicy Bypass -File scripts\ui_regression.ps1 `
  -OutDir D:\ui-perf\amd64 `
  -MaxPaintMs 33 `
  -MaxWheelMs 100
```

- `-MaxPaintMs`：单次 `[perf]` 聚合里的最大 paint 超过即失败；`0` 关闭门禁。
- `-MaxWheelMs`：滚轮处理最大值门禁；`0` 关闭。
- 默认 0，避免不同 Win7 机器/VM 的绝对数字把普通 UI 回归变成假失败。

报告：

```text
D:\ui-perf\amd64\
  report.json        # checks + perf 字段
  shots\             # 截图
  home\harness.log   # 原始 [perf] 行
```

`report.json` 的 `perf` 字段：

| 字段 | 含义 |
|---|---|
| `chat_lines` | chat 页的 5 秒聚合行数 |
| `frames` | 聚合覆盖的帧数 |
| `paint_avg_max_ms` | 各聚合窗口平均 paint 的最大值 |
| `paint_max_ms` | 所有帧里的最大 paint |
| `wheel_handler_max_ms` | `MouseWheel` 函数本身的最大耗时（通常 <1ms） |
| `wheel_paint_max_ms` | 滚轮输入到下一帧 paint 的最大端到端延迟；`-MaxWheelMs` 优先卡这个值 |

## 判定口径

- `paint_max_ms` 看最坏帧；`paint_avg_max_ms` 看持续卡顿。
- 60fps 的预算是 16.7ms/帧；Win7 + GDI + 机械盘上可先接受 33ms（约 30fps），再按目标机器收紧。
- 滚轮 100ms 是“滚轮输入到下一帧”的交互可感知阈值；超过后用户会觉得“滚一下卡一下”。`MouseWheel` 函数自身耗时通常很小，不要拿它代替。
- `no-ui-stall` 仍是硬检查：超过 3 秒无心跳会写 `ui-stall` 报告。
- 这些数字是**机器相关**的。要形成 Win7 基线，需固定一台参考机/VM（CPU、内存、DPI、杀软、电源模式），连续跑 3 次取稳定值，并把 `report.json` 存档；不要用 Windows 10/11 的数字替代 Win7。

## 当前状态

- 长会话绘制已做视口裁剪（`drawSession` 二分定位首段）+ 分段复用（`laySeg` signature），400 条消息不要求每帧全量布局。
- 本次只增加测量与门禁，没有改 GDI 绘制实现；先拿到 Win7 参考机数据，再决定是否优化文本测量/缓存或滚动重绘。
- 开发机烟雾结果（Windows 11、1280×720、400 条消息，**不是 Win7 证据**）：`paint avg_max≈10ms / max≈27ms`，`wheel_paint max≈12ms`，25 项 UI 检查全过。
- 不在本测量范围：真实用户输入法、混合 DPI、低色深/远程桌面、GPU 缺失下的极端重绘。那些需要单独的 Win7 真机矩阵。
