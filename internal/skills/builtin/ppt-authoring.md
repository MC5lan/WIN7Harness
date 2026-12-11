---
name: ppt-authoring
description: 生成 16:9 多版式 PPT，支持主题、原生图表与视觉自检
when: 做项目汇报、方案宣讲或套用 PPT 模板
category: 办公
tags: powerpoint, pptx, slides, chart
version: 2
---

# PowerPoint 制作规范

1. **结论式标题**：每页 `title` 写完整结论，用 `subtitle` 补核心论据，避免空洞目录式标题。
2. **版式多样化**：交替使用封面、章节、KPI 卡片、双栏、原生表格、原生图表、时间轴、矩阵与图文页，**禁止连续 3 页以上使用纯要点 `bullets`**。
3. **质检与视觉复核**：若返回 `LINT_WARN`（过密/越界/重叠）须先拆页或精简；本机有 PowerPoint/WPS 时可用 `export_preview=true` + `read_image` 抽检后再交付（`low` 沙箱禁用）。
