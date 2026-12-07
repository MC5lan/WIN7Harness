---
name: ppt-authoring
description: 用 ppt_deck 读写 .pptx 演示文稿（纯 Go，无需安装 PowerPoint）
when: 生成汇报/方案演示文稿、提取 PPT 文字
category: 办公
tags: powerpoint, pptx, slides, report
version: 1
---

# PowerPoint 演示文稿读写规范

1. **读取**：用 `ppt_deck(action="read", path=...)` 提取每页文字，适合快速审阅或改写成 Markdown。
2. **新建**：用 `ppt_deck(action="create", output_path=..., title=..., slides=[{title:"页标题", bullets:["要点 1","要点 2"]}])`。内置引擎生成「标题 + 要点」基础版式。
3. **复杂版式**：母版、动画、图表请安装 PowerPoint 后手工调整；内置引擎只保证文字内容与基础版式可打开。
4. **环境**：纯 Go 生成，不依赖 PowerPoint COM；`low`（Low IL）沙箱下禁止写 Office 文件。
