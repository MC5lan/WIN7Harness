---
name: excel-authoring
description: 用 excel_sheet 读写 .xlsx 工作簿（纯 Go，无需安装 Excel）
when: 生成报表、周报数据表、读取或覆盖 Excel 工作簿
category: 办公
tags: excel, xlsx, table, report
version: 1
---

# Excel 工作簿读写规范

1. **读取**：用 `excel_sheet(action="read", path=..., sheet_name=...)`；返回工作表列表与制表符分隔的表格。旧版 `.xls` 请先另存为 `.xlsx` 或 `.csv`。
2. **新建**：用 `excel_sheet(action="create", output_path=..., sheet_name=..., headers=[...], rows=[[...],...])`。表头与数据行都按字符串传，数字也建议传字符串以免精度丢失。
3. **覆盖前确认**：覆盖已有文件会触发权限/快照流程；确认路径和内容摘要后再写。
4. **环境**：纯 Go 生成，不依赖本机 Excel COM；`low`（Low IL）沙箱下禁止写 Office 文件，请切换到 `restricted` 或 `off`。
