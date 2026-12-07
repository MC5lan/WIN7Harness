---
name: visio-diagramming
description: 用 visio_draw 读取 .vsdx/.vsd 并绘制流程图/架构图
when: 画 Visio 流程图、系统架构图、泳道图或读取/导出 Visio 图纸
category: 办公
tags: visio, vsdx, diagram, flowchart
version: 1
---

# Visio 绘图与读图规范

1. **读图**：读 `.vsdx` 可直接用 `read_file` 或 `visio_draw(action="read")` 提取页面节点与连接；旧版 `.vsd` 用 `visio_draw(action="read")`。
   - 本机没有 Visio 时，`create` 会自动降级到内置 VSDX 引擎（节点 + 连接线基础图）；复杂泳道/母版样式仍需安装 Visio。
2. **先规划结构再画图**：先确定 `direction`（`TB` 自上而下 / `LR` 自左而右）、简洁 `nodes`（`start`/`end`/`process`/`decision`/`database`/`note`）、`edges`（`from`/`to`/`label`/`dashed`）和可选 `groups` 分组。
3. **节点文字精炼**：单个节点尽量 ≤ 18 字或分两行，避免形状过宽；默认开启 `export_image=true` 同时导出 `.png` 方便用户预览效果。
4. **环境要求**：绘图依赖本机 Visio COM（支持 2013/2016 `.vsdx` 与旧版 `.vsd`），请勿在 `low`（Low IL）沙箱下执行。
