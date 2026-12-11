---
name: word-authoring
description: 生成与排版 Word 文档，支持商务/公文红头、模板与导 PDF
when: 写方案、白皮书、公文通知或套用 Word 模板
category: 办公
tags: word, docx, pdf, template
version: 2
---

# Word 文档编写规范

1. **选型与大纲**：先确定结构再动笔；按场景选主题（商务 `business_blue`、公文红头 `gov_gb9704`、技术 `tech_spec`、极简 `executive_clean`），长文档配封面、目录、页码与 Callout 框。
2. **模板套用**：`action="template"` 支持安全替换拆碎占位符与克隆表格行；务必另存为新 `output_path`。
3. **读写与环境**：读 `.docx` 直接用 `read_file` 或 `word_doc(action="read")`；纯 Go 主写零依赖，需刷新目录域、导 PDF 或读写 `.doc` 时联动本机 Word/WPS（`low` 沙箱禁用）。
