---
name: excel-authoring
description: 生成与分析 Excel 工作簿，支持多表、公式、图表与模板
when: 做经营报表、数据台账、公式统计或填 Excel 模板
category: 办公
tags: excel, xlsx, formula, chart
version: 2
---

# Excel 工作簿制作规范

1. **多表与动态公式**：复杂报表拆为“汇总 + 明细”多工作表；合计、占比、毛利率等**必须**用动态公式（如 `=SUM(...)`）与 `summary_row`，禁止写死汇总值。
2. **格式与可视化**：按列指定 `column_formats`（货币/百分比/日期/文本防去零），开启冻结窗格、筛选、条件格式与原生图表。
3. **模板与性能**：`action="template"` 另存为新文件；超 5,000 行自动流式写入（32 位安全）；`low` 沙箱禁用。
