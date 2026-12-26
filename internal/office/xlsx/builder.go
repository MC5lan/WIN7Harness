package xlsx

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"

	"win7harness/internal/office/common"
)

const streamRowThreshold = 5000

// WriteWorkbook builds a multi-sheet high-standard .xlsx workbook and validates it.
func WriteWorkbook(outPath string, spec WorkbookSpec) (*BuildResult, error) {
	outPath = strings.TrimSpace(outPath)
	if outPath == "" {
		return nil, fmt.Errorf("输出路径为空")
	}
	if !strings.EqualFold(filepath.Ext(outPath), ".xlsx") {
		return nil, fmt.Errorf("仅支持 .xlsx 输出格式")
	}
	if len(spec.Sheets) == 0 {
		return nil, fmt.Errorf("至少需要提供一个工作表")
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return nil, err
	}

	f := excelize.NewFile()
	defer func() { _ = f.Close() }()

	pal := resolveTheme(spec.Theme)
	sc, err := newStyleCache(f, pal)
	if err != nil {
		return nil, err
	}

	usedNames := map[string]bool{}
	sheetOrder := make([]string, 0, len(spec.Sheets))
	formulaCells := map[string][]string{}
	totalRows := 0
	anyStreamed := false
	var warnings []string

	for idx, s := range spec.Sheets {
		sName := sanitizeSheetName(s.Name, idx, usedNames)
		sheetOrder = append(sheetOrder, sName)
		if idx == 0 {
			if err := f.SetSheetName("Sheet1", sName); err != nil {
				return nil, err
			}
		} else {
			if _, err := f.NewSheet(sName); err != nil {
				return nil, err
			}
		}

		streamed := len(s.Rows) > streamRowThreshold && len(s.Merges) == 0
		if streamed {
			anyStreamed = true
			if dropped := droppedStreamFeatures(s); len(dropped) > 0 {
				warnings = append(warnings, fmt.Sprintf("工作表 %q 行数超过 %d 行，已启用低内存流式写入，以下高级特性已跳过：%s", sName, streamRowThreshold, strings.Join(dropped, "、")))
			}
			if err := writeSheetStreamed(f, sc, sName, s); err != nil {
				return nil, err
			}
		} else {
			fCells, err := writeSheetStandard(f, sc, sName, s)
			if err != nil {
				return nil, err
			}
			if len(fCells) > 0 {
				formulaCells[sName] = fCells
			}
		}
		totalRows += len(s.Rows)
	}

	cached := collectFormulaCaches(f, formulaCells)

	if err := f.SaveAs(outPath); err != nil {
		return nil, fmt.Errorf("保存 Excel 文件失败: %v", err)
	}
	if err := injectFormulaCaches(outPath, sheetOrder, cached); err != nil {
		return nil, fmt.Errorf("写入 Excel 公式缓存失败: %v", err)
	}

	lint := common.LintOOXMLZip(outPath, []string{
		"[Content_Types].xml",
		"xl/workbook.xml",
		"xl/styles.xml",
		"xl/worksheets/sheet1.xml",
	})
	lint.Warnings = append(lint.Warnings, warnings...)

	return &BuildResult{
		OutputPath: outPath,
		Sheets:     len(spec.Sheets),
		TotalRows:  totalRows,
		Streamed:   anyStreamed,
		Lint:       lint,
	}, nil
}

func writeSheetStandard(f *excelize.File, sc *styleCache, sName string, s SheetSpec) ([]string, error) {
	var formulaCells []string
	colCount := maxSheetCols(s)
	if colCount == 0 {
		colCount = 1
	}
	colWidths := make([]float64, colCount)
	for i := range colWidths {
		colWidths[i] = 10
	}

	curRow := 1
	if strings.TrimSpace(s.Title) != "" {
		endCol, _ := excelize.ColumnNumberToName(colCount)
		_ = f.SetCellValue(sName, fmt.Sprintf("A%d", curRow), strings.TrimSpace(s.Title))
		if colCount > 1 {
			_ = f.MergeCell(sName, fmt.Sprintf("A%d", curRow), fmt.Sprintf("%s%d", endCol, curRow))
		}
		_ = f.SetCellStyle(sName, fmt.Sprintf("A%d", curRow), fmt.Sprintf("%s%d", endCol, curRow), sc.banner)
		_ = f.SetRowHeight(sName, curRow, 28)
		curRow++
	}
	if strings.TrimSpace(s.Subtitle) != "" {
		endCol, _ := excelize.ColumnNumberToName(colCount)
		_ = f.SetCellValue(sName, fmt.Sprintf("A%d", curRow), strings.TrimSpace(s.Subtitle))
		if colCount > 1 {
			_ = f.MergeCell(sName, fmt.Sprintf("A%d", curRow), fmt.Sprintf("%s%d", endCol, curRow))
		}
		_ = f.SetCellStyle(sName, fmt.Sprintf("A%d", curRow), fmt.Sprintf("%s%d", endCol, curRow), sc.subtitle)
		_ = f.SetRowHeight(sName, curRow, 19)
		curRow++
	}

	headerRow := 0
	if len(s.Headers) > 0 {
		headerRow = curRow
		for c, h := range s.Headers {
			cell, _ := excelize.CoordinatesToCellName(c+1, curRow)
			_ = f.SetCellValue(sName, cell, h)
			_ = f.SetCellStyle(sName, cell, cell, sc.header)
			w := common.CJKDisplayWidth(h) + 4
			if w > colWidths[c] {
				colWidths[c] = w
			}
		}
		_ = f.SetRowHeight(sName, curRow, 24)
		curRow++
	}

	dataStartRow := curRow
	for rIdx, row := range s.Rows {
		zebra := rIdx%2 == 1
		maxLines := 1
		for c := 0; c < colCount; c++ {
			var raw interface{}
			if c < len(row) {
				raw = row[c]
			}
			colFmt := ""
			if c < len(s.ColumnFormats) {
				colFmt = s.ColumnFormats[c]
			}
			cell, _ := excelize.CoordinatesToCellName(c+1, curRow)
			dispStr, isNum, isF, err := writeTypedCell(f, sc, sName, cell, raw, colFmt, zebra, false)
			if err != nil {
				return nil, err
			}
			if isF {
				formulaCells = append(formulaCells, cell)
			}
			w := common.CJKDisplayWidth(dispStr) + 3
			if isNum && w < 12 {
				w = 12
			}
			if w > colWidths[c] {
				colWidths[c] = w
			}
			lines := strings.Count(dispStr, "\n") + 1
			if lines > maxLines {
				maxLines = lines
			}
		}
		if maxLines > 1 {
			_ = f.SetRowHeight(sName, curRow, float64(maxLines)*16+6)
		} else {
			_ = f.SetRowHeight(sName, curRow, 20)
		}
		curRow++
	}
	lastDataRow := curRow - 1

	if len(s.SummaryRow) > 0 {
		for c := 0; c < colCount; c++ {
			var raw interface{}
			if c < len(s.SummaryRow) {
				raw = s.SummaryRow[c]
			}
			colFmt := ""
			if c < len(s.ColumnFormats) {
				colFmt = s.ColumnFormats[c]
			}
			cell, _ := excelize.CoordinatesToCellName(c+1, curRow)
			dispStr, _, isF, err := writeTypedCell(f, sc, sName, cell, raw, colFmt, false, true)
			if err != nil {
				return nil, err
			}
			if isF {
				formulaCells = append(formulaCells, cell)
			}
			w := common.CJKDisplayWidth(dispStr) + 4
			if w > colWidths[c] {
				colWidths[c] = w
			}
		}
		_ = f.SetRowHeight(sName, curRow, 23)
		curRow++
	}

	// Custom merges
	for _, m := range s.Merges {
		parts := strings.Split(strings.TrimSpace(m), ":")
		if len(parts) == 2 {
			_ = f.MergeCell(sName, strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]))
		}
	}

	// Column widths
	for c, w := range colWidths {
		if c < len(s.ColumnWidths) && s.ColumnWidths[c] > 0 {
			w = s.ColumnWidths[c]
		}
		if w < 10 {
			w = 10
		}
		if w > 48 {
			w = 48
		}
		colName, _ := excelize.ColumnNumberToName(c + 1)
		_ = f.SetColWidth(sName, colName, colName, math.Round(w*10)/10)
	}

	// Freeze pane
	freeze := strings.TrimSpace(s.FreezePane)
	if strings.EqualFold(freeze, "auto") && headerRow > 0 {
		freeze = fmt.Sprintf("A%d", headerRow+1)
	}
	if freeze != "" {
		if col, row, err := excelize.CellNameToCoordinates(freeze); err == nil {
			_ = f.SetPanes(sName, &excelize.Panes{
				Freeze:      true,
				Split:       false,
				XSplit:      col - 1,
				YSplit:      row - 1,
				TopLeftCell: freeze,
				ActivePane:  "bottomLeft",
			})
		}
	}

	// AutoFilter
	if s.AutoFilter && headerRow > 0 && lastDataRow >= dataStartRow {
		endCol, _ := excelize.ColumnNumberToName(colCount)
		_ = f.AutoFilter(sName, fmt.Sprintf("A%d:%s%d", headerRow, endCol, lastDataRow), nil)
	}

	// Conditional formats
	if err := applyConditionalFormats(f, sc, sName, s.ConditionalFormats); err != nil {
		return nil, err
	}

	// Charts
	if len(s.Charts) > 0 {
		if err := addSheetCharts(f, sName, s.Charts, colCount, curRow); err != nil {
			return nil, err
		}
	}

	// Print/page setup
	landscape := colCount >= 6
	if s.Landscape != nil {
		landscape = *s.Landscape
	}
	fitWidth := true
	if s.FitToWidth != nil {
		fitWidth = *s.FitToWidth
	}
	orient := "portrait"
	if landscape {
		orient = "landscape"
	}
	var fitW, fitH int
	if fitWidth {
		fitW = 1
		fitH = 0
	}
	_ = f.SetPageLayout(sName, &excelize.PageLayoutOptions{
		Orientation: &orient,
		FitToWidth:  &fitW,
		FitToHeight: &fitH,
	})
	if fitWidth {
		b := true
		_ = f.SetSheetProps(sName, &excelize.SheetPropsOptions{FitToPage: &b})
	}
	return formulaCells, nil
}

func writeSheetStreamed(f *excelize.File, sc *styleCache, sName string, s SheetSpec) error {
	sw, err := f.NewStreamWriter(sName)
	if err != nil {
		return err
	}
	colCount := maxSheetCols(s)
	if colCount == 0 {
		colCount = 1
	}
	for c := 0; c < colCount; c++ {
		w := 16.0
		if c < len(s.ColumnWidths) && s.ColumnWidths[c] > 0 {
			w = s.ColumnWidths[c]
		}
		_ = sw.SetColWidth(c+1, c+1, w)
	}
	curRow := 1
	if len(s.Headers) > 0 {
		vals := make([]interface{}, len(s.Headers))
		for i, h := range s.Headers {
			vals[i] = excelize.Cell{StyleID: sc.header, Value: h}
		}
		cell, _ := excelize.CoordinatesToCellName(1, curRow)
		if err := sw.SetRow(cell, vals); err != nil {
			return err
		}
		curRow++
	}
	normalStyle, _ := sc.dataStyle(false, "left", "", false, "", "")
	for _, row := range s.Rows {
		vals := make([]interface{}, colCount)
		for c := 0; c < colCount; c++ {
			var raw interface{}
			if c < len(row) {
				raw = row[c]
			}
			parsed, _, isFormula := parseScalarValue(raw, "")
			if isFormula {
				vals[c] = excelize.Cell{StyleID: normalStyle, Formula: parsed.(string)}
			} else {
				vals[c] = excelize.Cell{StyleID: normalStyle, Value: parsed}
			}
		}
		cell, _ := excelize.CoordinatesToCellName(1, curRow)
		if err := sw.SetRow(cell, vals); err != nil {
			return err
		}
		curRow++
	}
	return sw.Flush()
}

func writeTypedCell(f *excelize.File, sc *styleCache, sheet, cell string, raw interface{}, colFmt string, zebra, isSummary bool) (disp string, isNumeric bool, isFormula bool, err error) {
	var cs CellSpec
	hasCellObj := false
	if m, ok := raw.(map[string]interface{}); ok {
		hasCellObj = true
		cs = cellSpecFromMap(m)
	} else if c, ok := raw.(CellSpec); ok {
		hasCellObj = true
		cs = c
	}

	fmtSpec := colFmt
	if hasCellObj && cs.Format != "" {
		fmtSpec = cs.Format
	}

	var val interface{}
	var formula string
	if hasCellObj {
		if strings.TrimSpace(cs.Formula) != "" {
			formula = strings.TrimPrefix(strings.TrimSpace(cs.Formula), "=")
			isFormula = true
			disp = "=" + formula
		} else {
			val, isNumeric, isFormula = parseScalarValue(cs.Value, fmtSpec)
			if isFormula {
				formula = val.(string)
				disp = "=" + formula
			} else {
				disp = fmt.Sprint(val)
			}
		}
	} else {
		val, isNumeric, isFormula = parseScalarValue(raw, fmtSpec)
		if isFormula {
			formula = val.(string)
			disp = "=" + formula
		} else if val != nil {
			disp = fmt.Sprint(val)
		}
	}

	if isFormula {
		if err := f.SetCellFormula(sheet, cell, formula); err != nil {
			return "", false, false, err
		}
		isNumeric = true
	} else if val != nil {
		if err := f.SetCellValue(sheet, cell, val); err != nil {
			return "", false, false, err
		}
	}

	align := "left"
	if isNumeric {
		align = "right"
	}
	if hasCellObj && cs.Align != "" {
		align = cs.Align
	}

	var stID int
	if isSummary {
		stID, err = sc.summaryStyle(align, fmtSpec)
	} else {
		fillHex, fontHex := "", ""
		if hasCellObj {
			if cs.Style != "" {
				fillHex, fontHex = sc.badgeColors(cs.Style)
			}
			if cs.Fill != "" {
				fillHex = common.NormalizeHexColor(cs.Fill, "")
			}
			if cs.Color != "" {
				fontHex = common.NormalizeHexColor(cs.Color, "")
			}
		}
		stID, err = sc.dataStyle(zebra, align, fmtSpec, hasCellObj && cs.Bold, fillHex, fontHex)
	}
	if err != nil {
		return "", false, false, err
	}
	_ = f.SetCellStyle(sheet, cell, cell, stID)
	return disp, isNumeric, isFormula, nil
}

func cellSpecFromMap(m map[string]interface{}) CellSpec {
	cs := CellSpec{
		Value:   m["value"],
		Formula: strVal(m["formula"]),
		Format:  strVal(m["format"]),
		Style:   strVal(m["style"]),
		Align:   strVal(m["align"]),
		Fill:    strVal(m["fill"]),
		Color:   strVal(m["color"]),
	}
	if b, ok := m["bold"].(bool); ok {
		cs.Bold = b
	}
	return cs
}

func strVal(v interface{}) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

// parseScalarValue converts raw values into proper Excel numeric, boolean, formula, or string values.
func parseScalarValue(raw interface{}, fmtSpec string) (val interface{}, isNumeric bool, isFormula bool) {
	if raw == nil {
		return nil, false, false
	}
	switch v := raw.(type) {
	case bool:
		return v, false, false
	case int:
		return v, true, false
	case int64:
		return v, true, false
	case float64:
		return v, true, false
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return i, true, false
		}
		if f, err := v.Float64(); err == nil {
			return f, true, false
		}
		return v.String(), false, false
	}

	s := strings.TrimSpace(fmt.Sprint(raw))
	if s == "" || s == "<nil>" {
		return "", false, false
	}
	if strings.HasPrefix(s, "=") && len(s) > 1 {
		return strings.TrimPrefix(s, "="), true, true
	}
	// Preserve leading-zero IDs (like "00123") or explicit text format as strings.
	if strings.EqualFold(fmtSpec, "text") {
		return s, false, false
	}
	if len(s) > 1 && s[0] == '0' && s[1] >= '0' && s[1] <= '9' && !strings.Contains(s, ".") {
		return s, false, false
	}
	// Parse numeric strings (including commas or trailing %)
	clean := strings.ReplaceAll(s, ",", "")
	if strings.HasSuffix(clean, "%") && len(clean) > 1 {
		if f, err := strconv.ParseFloat(strings.TrimSuffix(clean, "%"), 64); err == nil {
			return f / 100.0, true, false
		}
	}
	if i, err := strconv.ParseInt(clean, 10, 64); err == nil {
		return i, true, false
	}
	if f, err := strconv.ParseFloat(clean, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
		return f, true, false
	}
	return s, false, false
}

func applyConditionalFormats(f *excelize.File, sc *styleCache, sheet string, cfs []CondFormatSpec) error {
	for _, cf := range cfs {
		rng := strings.TrimSpace(cf.Range)
		if rng == "" {
			continue
		}
		var opts []excelize.ConditionalFormatOptions
		switch strings.ToLower(strings.TrimSpace(cf.Type)) {
		case "data_bar":
			col := common.NormalizeHexColor(cf.Color, sc.pal.AccentColor)
			opts = append(opts, excelize.ConditionalFormatOptions{
				Type:     "data_bar",
				Criteria: "=",
				MinType:  "min",
				MaxType:  "max",
				BarColor: "#" + col,
			})
		case "color_scale":
			opts = append(opts, excelize.ConditionalFormatOptions{
				Type:     "3_color_scale",
				Criteria: "=",
				MinType:  "min",
				MidType:  "percentile",
				MidValue: "50",
				MaxType:  "max",
				MinColor: "#F8696B",
				MidColor: "#FFEB84",
				MaxColor: "#63BE7B",
			})
		default:
			crit := cf.Criteria
			if crit == "" {
				switch strings.ToLower(cf.Type) {
				case "gt":
					crit = ">"
				case "lt":
					crit = "<"
				case "between":
					crit = "between"
				default:
					crit = ">"
				}
			}
			fill, font := sc.badgeColors(cf.Style)
			if fill == "" {
				fill = "FEE2E2"
				font = "991B1B"
			}
			fmtID, err := f.NewConditionalStyle(&excelize.Style{
				Font: &excelize.Font{Color: font, Bold: true},
				Fill: excelize.Fill{Type: "pattern", Color: []string{fill}, Pattern: 1},
			})
			if err != nil {
				return err
			}
			opt := excelize.ConditionalFormatOptions{
				Type:     "cell",
				Criteria: crit,
				Format:   &fmtID,
			}
			if len(cf.Values) >= 1 {
				opt.Value = cf.Values[0]
			}
			if len(cf.Values) >= 2 {
				opt.MinValue = cf.Values[0]
				opt.MaxValue = cf.Values[1]
			}
			opts = append(opts, opt)
		}
		if err := f.SetConditionalFormat(sheet, rng, opts); err != nil {
			return fmt.Errorf("设置条件格式 (%s) 失败: %v", rng, err)
		}
	}
	return nil
}

func droppedStreamFeatures(s SheetSpec) []string {
	var dropped []string
	if strings.TrimSpace(s.Title) != "" {
		dropped = append(dropped, "标题横幅")
	}
	if strings.TrimSpace(s.Subtitle) != "" {
		dropped = append(dropped, "副标题")
	}
	if len(s.SummaryRow) > 0 {
		dropped = append(dropped, "合计行")
	}
	for _, cf := range s.ColumnFormats {
		if strings.TrimSpace(cf) != "" {
			dropped = append(dropped, "列数字格式")
			break
		}
	}
	if strings.TrimSpace(s.FreezePane) != "" {
		dropped = append(dropped, "冻结窗格")
	}
	if s.AutoFilter {
		dropped = append(dropped, "表头筛选")
	}
	if len(s.ConditionalFormats) > 0 {
		dropped = append(dropped, "条件格式")
	}
	if len(s.Charts) > 0 {
		dropped = append(dropped, "原生图表")
	}
	return dropped
}

func maxSheetCols(s SheetSpec) int {
	cols := len(s.Headers)
	if len(s.SummaryRow) > cols {
		cols = len(s.SummaryRow)
	}
	for _, r := range s.Rows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	return cols
}

func sanitizeSheetName(name string, idx int, used map[string]bool) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = fmt.Sprintf("Sheet%d", idx+1)
	}
	name = strings.Map(func(ch rune) rune {
		switch ch {
		case '[', ']', ':', '*', '?', '/', '\\':
			return '_'
		}
		return ch
	}, name)
	r := []rune(name)
	if len(r) > 31 {
		r = r[:31]
	}
	base := string(r)
	cand := base
	n := 2
	for used[strings.ToLower(cand)] {
		suffix := fmt.Sprintf("_%d", n)
		br := []rune(base)
		if len(br)+len(suffix) > 31 {
			br = br[:31-len(suffix)]
		}
		cand = string(br) + suffix
		n++
	}
	used[strings.ToLower(cand)] = true
	return cand
}
