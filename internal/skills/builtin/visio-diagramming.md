---
name: visio-diagramming
description: 绘制流程图、架构图与泳道图，支持 Visio 与 SVG 预览
when: 画业务流程图、系统架构图、泳道图或读 Visio 图纸
category: 办公
tags: visio, vsdx, svg, diagram
version: 2
---

# Visio 绘图规范

1. **先定图型与方向**：选定 `diagram_type`（`flowchart` / `swimlane` / `architecture` / `org`）与 `direction`（`TB` / `LR`），泳道图配 `groups`。
2. **语义图元与精炼文本**：按节点职责选形状，单节点文字尽量 ≤ 18 字或换行，复杂体系可用 `pages` 建多页。
3. **预览与环境**：纯 Go 默认生成正交布线 `.vsdx` 与 `.svg` 预览；装有 Visio 时可导出 PNG/PDF 或读写 `.vsd`（`low` 沙箱禁用）。
