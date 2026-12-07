---
name: word-authoring
description: 用 word_doc 读写 .docx/.doc、套模板与导出 PDF
when: 读写 Word 文档、套用周报/方案模板或导出 PDF
category: 办公
tags: word, docx, pdf, template
version: 1
---

# Word 文档读写与生成规范

1. **先读后改**：读 `.docx` 可直接用 `read_file` 或 `word_doc(action="read")`（零进程直解，速度快）；旧版 `.doc` 用 `word_doc(action="read")` 调用本机 Word COM 读取。
2. **新建文档**：用 `word_doc(action="create", output_path=..., title=..., markdown=...)`，传入清晰 Markdown（标题/表格/列表/代码块会自动排版）；需要 PDF 附带设置 `export_pdf=true`。
3. **套用现有模板**：用 `word_doc(action="template", template_path=..., output_path=..., replacements={...}, table_index=1, append_rows=[...])`；**必须**另存为新 `output_path`，不要覆盖原模板。
4. **无 Word 也能建**：本机未安装/未激活 Word 时，`create` 会自动降级到内置 DOCX 引擎（标题/段落/列表/表格/代码块），返回里会注明「内置引擎」；PDF 仍需安装 Word。
5. **安全与环境**：确认权限模式不是 `low`（Low IL 沙箱无法写 Office 文件）；每次生成前先给用户看路径与内容摘要。
