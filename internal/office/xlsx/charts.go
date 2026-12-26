package xlsx

import (
	"fmt"
	"strings"

	"github.com/xuri/excelize/v2"
)

func addSheetCharts(f *excelize.File, sheetName string, charts []ChartSpec, dataCols, lastDataRow int) error {
	for idx, cs := range charts {
		chartType := mapChartType(cs.Type)
		anchor := strings.TrimSpace(cs.AnchorCell)
		if anchor == "" {
			if dataCols > 0 && dataCols <= 8 {
				colName, _ := excelize.ColumnNumberToName(dataCols + 2)
				anchor = fmt.Sprintf("%s%d", colName, 2+idx*16)
			} else {
				anchor = fmt.Sprintf("A%d", lastDataRow+3+idx*16)
			}
		}

		w := cs.Width
		if w <= 0 {
			w = 560
		}
		h := cs.Height
		if h <= 0 {
			h = 320
		}

		var series []excelize.ChartSeries
		for _, s := range cs.Series {
			cat := strings.TrimSpace(s.Categories)
			if cat == "" {
				cat = strings.TrimSpace(cs.CategoriesRange)
			}
			name := strings.TrimSpace(s.Name)
			if name != "" && !strings.Contains(name, "!") && !(strings.HasPrefix(name, `"`) && strings.HasSuffix(name, `"`)) {
				name = `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
			}
			series = append(series, excelize.ChartSeries{
				Name:       name,
				Categories: cat,
				Values:     s.Values,
			})
		}
		if len(series) == 0 {
			continue
		}

		showLegend := true
		if cs.ShowLegend != nil {
			showLegend = *cs.ShowLegend
		}
		legendPos := "bottom"
		if !showLegend {
			legendPos = "none"
		}

		chart := &excelize.Chart{
			Type:   chartType,
			Series: series,
			Dimension: excelize.ChartDimension{
				Width:  uint(w),
				Height: uint(h),
			},
			Legend: excelize.ChartLegend{
				Position: legendPos,
			},
			PlotArea: excelize.ChartPlotArea{
				ShowVal: cs.ShowDataLabels,
			},
		}
		if strings.TrimSpace(cs.Title) != "" {
			chart.Title = []excelize.RichTextRun{{Text: cs.Title}}
		}
		if err := f.AddChart(sheetName, anchor, chart); err != nil {
			return fmt.Errorf("添加图表 %q 失败: %v", cs.Title, err)
		}
	}
	return nil
}

func mapChartType(t string) excelize.ChartType {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "bar":
		return excelize.Bar
	case "line":
		return excelize.Line
	case "pie":
		return excelize.Pie
	case "doughnut", "donut":
		return excelize.Doughnut
	case "area":
		return excelize.Area
	default:
		return excelize.Col
	}
}
