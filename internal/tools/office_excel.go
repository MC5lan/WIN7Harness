package tools

import (
	"fmt"
	"path/filepath"
	"strings"

	"win7harness/internal/coreutil"
)

func init() {
	register(Tool{
		Name: "excel_sheet",
		Desc: "读写 Microsoft Excel 工作簿（.xlsx）。纯 Go 直读，创建/覆盖不依赖本机 Excel；旧版 .xls 请先另存为 .xlsx。",
		Schema: `{
  "type":"object",
  "properties":{
    "action":{"type":"string","enum":["create","read"],"description":"create 生成/覆盖工作簿，read 读取工作表"},
    "path":{"type":"string","description":"文件路径（create 时可作 output_path 的别名）"},
    "output_path":{"type":"string","description":"输出 .xlsx 路径"},
    "sheet_name":{"type":"string","description":"工作表名，默认 Sheet1"},
    "headers":{"type":"array","items":{"type":"string"},"description":"表头（可选）"},
    "rows":{"type":"array","items":{"type":"array","items":{"type":"string"}},"description":"数据行（二维字符串数组）"}
  },
  "required":["action"]
}`,
		Run: runExcelSheet,
	})
}

func runExcelSheet(ctx *Context, args map[string]interface{}) (Result, error) {
	action := strings.ToLower(strings.TrimSpace(Get(args, "action")))
	switch action {
	case "read":
		p, err := prepareOfficeReadPath(ctx, firstNonBlank(Get(args, "path"), Get(args, "output_path")), "读取 Excel 工作簿")
		if err != nil {
			return Result{}, err
		}
		table, sheets, err := coreutil.LoadXLSXFile(p, Get(args, "sheet_name"))
		if err != nil {
			return Result{}, err
		}
		var b strings.Builder
		b.WriteString("工作表：" + strings.Join(sheets, " / ") + "\n")
		if table != nil {
			if len(table.Columns) > 0 {
				b.WriteString(strings.Join(table.Columns, "\t") + "\n")
			}
			for _, row := range table.Rows {
				b.WriteString(strings.Join(row, "\t") + "\n")
			}
			if table.Truncated {
				b.WriteString("\n[提示] 行数过多，已截断显示；请用 datatable 工具分页读取。")
			}
		}
		return Result{Output: b.String(), Display: true, Title: "读取 Excel：" + filepath.Base(p)}, nil

	case "create":
		rawOut := firstNonBlank(Get(args, "output_path"), Get(args, "path"))
		outPath, err := prepareOfficeWritePath(ctx, rawOut, ".xlsx", "生成 Excel 工作簿")
		if err != nil {
			return Result{}, err
		}
		rows := collectStringRows(args["rows"])
		if headers := stringList(args["headers"]); len(headers) > 0 {
			rows = append([][]string{headers}, rows...)
		}
		if len(rows) == 0 {
			return Result{}, fmt.Errorf("create 动作需要提供 rows 或 headers")
		}
		sheet := strings.TrimSpace(Get(args, "sheet_name"))
		if sheet == "" {
			sheet = "Sheet1"
		}
		if err := coreutil.WriteXLSX(outPath, []coreutil.XLSXSheet{{Name: sheet, Rows: rows}}); err != nil {
			return Result{}, err
		}
		return Result{
			Output:  fmt.Sprintf("已生成 Excel 工作簿：%s\n工作表：%s（%d 行）", outPath, sheet, len(rows)),
			Display: true,
			Title:   "已生成 Excel：" + filepath.Base(outPath),
		}, nil
	default:
		return Result{}, fmt.Errorf("不支持的 excel_sheet action=%q（支持 create/read）", action)
	}
}

func collectStringRows(raw interface{}) [][]string {
	arr, ok := raw.([]interface{})
	if !ok || len(arr) == 0 {
		return nil
	}
	out := make([][]string, 0, len(arr))
	for _, item := range arr {
		r, ok := item.([]interface{})
		if !ok {
			continue
		}
		row := make([]string, len(r))
		for i, c := range r {
			row[i] = fmt.Sprint(c)
		}
		out = append(out, row)
	}
	return out
}

func stringList(raw interface{}) []string {
	arr, ok := raw.([]interface{})
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, v := range arr {
		out = append(out, fmt.Sprint(v))
	}
	return out
}
