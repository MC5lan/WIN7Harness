package xlsx

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/xuri/excelize/v2"

	"win7harness/internal/office/common"
)

// FillTemplate opens an existing .xlsx template, fills cell values, replaces {{placeholders}},
// optionally appends styled rows starting at StartRow, and saves to outPath.
func FillTemplate(templatePath, outPath string, spec TemplateSpec) (*BuildResult, error) {
	templatePath = strings.TrimSpace(templatePath)
	outPath = strings.TrimSpace(outPath)
	if templatePath == "" || outPath == "" {
		return nil, fmt.Errorf("模板路径与输出路径不能为空")
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return nil, err
	}

	f, err := excelize.OpenFile(templatePath)
	if err != nil {
		return nil, fmt.Errorf("打开 Excel 模板失败: %v", err)
	}
	defer func() { _ = f.Close() }()

	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, fmt.Errorf("模板中没有任何工作表")
	}
	targetSheet := strings.TrimSpace(spec.SheetName)
	if targetSheet == "" {
		targetSheet = sheets[0]
	}
	formulaCells := map[string][]string{}

	// 1. Replace {{placeholders}} across all sheets
	if len(spec.Replacements) > 0 {
		for _, sName := range sheets {
			rows, err := f.GetRows(sName)
			if err != nil {
				continue
			}
			for rIdx, row := range rows {
				for cIdx, val := range row {
					updated := val
					changed := false
					for k, v := range spec.Replacements {
						if k != "" && strings.Contains(updated, k) {
							updated = strings.ReplaceAll(updated, k, v)
							changed = true
						}
					}
					if changed {
						cell, _ := excelize.CoordinatesToCellName(cIdx+1, rIdx+1)
						parsed, _, isFormula := parseScalarValue(updated, "")
						if isFormula {
							_ = f.SetCellFormula(sName, cell, parsed.(string))
							formulaCells[sName] = append(formulaCells[sName], cell)
						} else {
							_ = f.SetCellValue(sName, cell, parsed)
						}
					}
				}
			}
		}
	}

	// 2. Explicit cell_values on targetSheet (supports "Sheet2!B3" or "B3")
	for ref, raw := range spec.CellValues {
		sh := targetSheet
		cellRef := strings.TrimSpace(ref)
		if idx := strings.IndexByte(cellRef, '!'); idx > 0 {
			sh = strings.TrimSpace(cellRef[:idx])
			cellRef = strings.TrimSpace(cellRef[idx+1:])
		}
		parsed, _, isFormula := parseScalarValue(raw, "")
		if isFormula {
			if err := f.SetCellFormula(sh, cellRef, parsed.(string)); err != nil {
				return nil, fmt.Errorf("写入公式 %s!%s 失败: %v", sh, cellRef, err)
			}
			formulaCells[sh] = append(formulaCells[sh], cellRef)
		} else {
			if err := f.SetCellValue(sh, cellRef, parsed); err != nil {
				return nil, fmt.Errorf("写入单元格 %s!%s 失败: %v", sh, cellRef, err)
			}
		}
	}

	// 3. Append rows starting at StartRow (inheriting template row styles if available)
	appended := 0
	if len(spec.AppendRows) > 0 {
		startRow := spec.StartRow
		if startRow <= 0 {
			existing, _ := f.GetRows(targetSheet)
			startRow = len(existing) + 1
		}
		var templateStyles []int
		if startRow > 1 && len(spec.AppendRows[0]) > 0 {
			for c := 0; c < len(spec.AppendRows[0]); c++ {
				ref, _ := excelize.CoordinatesToCellName(c+1, startRow-1)
				sid, _ := f.GetCellStyle(targetSheet, ref)
				templateStyles = append(templateStyles, sid)
			}
		}
		for rIdx, row := range spec.AppendRows {
			curRow := startRow + rIdx
			for cIdx, raw := range row {
				cell, _ := excelize.CoordinatesToCellName(cIdx+1, curRow)
				parsed, _, isFormula := parseScalarValue(raw, "")
				if isFormula {
					_ = f.SetCellFormula(targetSheet, cell, parsed.(string))
					formulaCells[targetSheet] = append(formulaCells[targetSheet], cell)
				} else {
					_ = f.SetCellValue(targetSheet, cell, parsed)
				}
				if cIdx < len(templateStyles) && templateStyles[cIdx] > 0 {
					_ = f.SetCellStyle(targetSheet, cell, cell, templateStyles[cIdx])
				}
			}
			appended++
		}
	}

	cached := collectFormulaCaches(f, formulaCells)
	if err := f.SaveAs(outPath); err != nil {
		return nil, fmt.Errorf("保存填充后的 Excel 文件失败: %v", err)
	}
	if err := injectFormulaCaches(outPath, sheets, cached); err != nil {
		return nil, fmt.Errorf("写入 Excel 公式缓存失败: %v", err)
	}

	lint := common.LintOOXMLZip(outPath, []string{
		"[Content_Types].xml",
		"xl/workbook.xml",
	}, true)

	return &BuildResult{
		OutputPath: outPath,
		Sheets:     len(sheets),
		TotalRows:  appended,
		Lint:       lint,
	}, nil
}
