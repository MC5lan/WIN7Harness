package xlsx

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/xuri/excelize/v2"

	"win7harness/internal/coreutil"
)

func TestWriteHighStandardWorkbookAndTemplate(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "经营分析.xlsx")

	spec := WorkbookSpec{
		Theme: "corporate_blue",
		Sheets: []SheetSpec{
			{
				Name:          "区域汇总",
				Title:         "2026年第四季度经营分析",
				Subtitle:      "单位：人民币万元（含动态公式与原生图表）",
				Headers:       []string{"区域", "营收", "成本", "毛利率", "状态"},
				ColumnFormats: []string{"text", "currency_cny", "currency_cny", "percent", "text"},
				Rows: [][]interface{}{
					{"华东区", 1250.5, 780.2, "= (B4-C4)/B4", map[string]interface{}{"value": "达标", "style": "good", "align": "center"}},
					{"华南区", "980.0", "640.0", "=(B5-C5)/B5", map[string]interface{}{"value": "预警", "style": "warn", "align": "center"}},
					{"华北区", 860, 600, "=(B6-C6)/B6", map[string]interface{}{"value": "达标", "style": "good", "align": "center"}},
				},
				SummaryRow: []interface{}{"合计", "=SUM(B4:B6)", "=SUM(C4:C6)", "=(B7-C7)/B7", ""},
				FreezePane: "auto",
				AutoFilter: true,
				ConditionalFormats: []CondFormatSpec{
					{Range: "B4:B6", Type: "data_bar"},
					{Range: "D4:D6", Type: "lt", Values: []string{"0.35"}, Style: "bad"},
				},
				Charts: []ChartSpec{
					{
						Type:            "col",
						Title:           "各区域营收对比",
						CategoriesRange: "区域汇总!$A$4:$A$6",
						Series: []ChartSeries{
							{Name: "营收", Values: "区域汇总!$B$4:$B$6"},
							{Name: "成本", Values: "区域汇总!$C$4:$C$6"},
						},
						ShowDataLabels: true,
					},
				},
			},
			{
				Name:    "明细说明",
				Headers: []string{"编号", "备注"},
				Rows: [][]interface{}{
					{"00123", "保留前导零文本编号"},
				},
			},
		},
	}

	res, err := WriteWorkbook(out, spec)
	if err != nil {
		t.Fatalf("WriteWorkbook failed: %v", err)
	}
	if !res.Lint.Valid {
		t.Fatalf("Lint errors: %v", res.Lint.Errors)
	}
	if res.Sheets != 2 {
		t.Fatalf("expected 2 sheets, got %d", res.Sheets)
	}

	f, err := excelize.OpenFile(out)
	if err != nil {
		t.Fatalf("OpenFile failed: %v", err)
	}
	defer f.Close()

	// Verify numeric cell is not stored as string
	cellType, err := f.GetCellType("区域汇总", "B4")
	if err != nil || cellType == excelize.CellTypeInlineString || cellType == excelize.CellTypeSharedString {
		t.Fatalf("expected numeric cell type for B4, got %v (err=%v)", cellType, err)
	}
	// Verify formula is stored in D4 and B7
	formula, err := f.GetCellFormula("区域汇总", "B7")
	if err != nil || formula != "SUM(B4:B6)" {
		t.Fatalf("expected SUM(B4:B6) formula in B7, got %q (err=%v)", formula, err)
	}
	// Verify pure-Go formula cache (<v>) is populated so bare Win7 viewers & LoadXLSXFile see "3090.5"
	table, _, err := coreutil.LoadXLSXFile(out, "区域汇总")
	if err != nil {
		t.Fatalf("LoadXLSXFile failed: %v", err)
	}
	foundSum := false
	for _, r := range table.Rows {
		if len(r) >= 2 && r[0] == "合计" && r[1] == "3090.5" {
			foundSum = true
			break
		}
	}
	if !foundSum {
		t.Fatalf("expected cached formula value 3090.5 in 合计 row, got rows: %+v", table.Rows)
	}
	// Verify leading zero ID preserved as string
	idVal, err := f.GetCellValue("明细说明", "A2")
	if err != nil || idVal != "00123" {
		t.Fatalf("expected 00123 preserved, got %q", idVal)
	}

	// Test Template Filling
	filled := filepath.Join(dir, "模板填充结果.xlsx")
	tres, err := FillTemplate(out, filled, TemplateSpec{
		SheetName:    "明细说明",
		CellValues:   map[string]interface{}{"B2": "已更新备注", "C2": "=1+2"},
		StartRow:     3,
		AppendRows:   [][]interface{}{{"00124", "追加明细行"}},
		Replacements: map[string]string{"保留前导零": "前导零保留"},
	})
	if err != nil {
		t.Fatalf("FillTemplate failed: %v", err)
	}
	if !tres.Lint.Valid {
		t.Fatalf("template lint errors: %v", tres.Lint.Errors)
	}
}

func TestStreamWriterThreshold32BitSafe(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "大表流式.xlsx")

	rows := make([][]interface{}, 5100)
	for i := range rows {
		rows[i] = []interface{}{fmt.Sprintf("ID-%05d", i+1), float64(i) * 1.5, "=B2*2"}
	}
	res, err := WriteWorkbook(out, WorkbookSpec{
		Sheets: []SheetSpec{
			{
				Name:    "海量明细",
				Headers: []string{"编号", "金额", "双倍"},
				Rows:    rows,
			},
		},
	})
	if err != nil {
		t.Fatalf("stream WriteWorkbook failed: %v", err)
	}
	if !res.Streamed {
		t.Fatalf("expected Streamed=true for >5000 rows")
	}
	if !res.Lint.Valid {
		t.Fatalf("streamed lint errors: %v", res.Lint.Errors)
	}
}
