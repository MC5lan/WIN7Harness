// Package xlsx provides a high-standard Excel (.xlsx) generation and template
// filling engine backed by excelize/v2, with 32-bit streaming protection,
// CJK-aware auto column sizing, business themes, formulas, conditional formats,
// and native OOXML charts.
package xlsx

import "win7harness/internal/office/common"

// WorkbookSpec is the declarative specification for building a multi-sheet .xlsx workbook.
type WorkbookSpec struct {
	Theme  string      `json:"theme,omitempty"` // corporate_blue | finance_green | slate_minimal
	Sheets []SheetSpec `json:"sheets"`
}

// SheetSpec defines one worksheet in a workbook.
type SheetSpec struct {
	Name               string           `json:"name"`
	Title              string           `json:"title,omitempty"`
	Subtitle           string           `json:"subtitle,omitempty"`
	Headers            []string         `json:"headers,omitempty"`
	ColumnFormats      []string         `json:"column_formats,omitempty"` // text|integer|decimal|currency_cny|currency_usd|percent|date|raw
	ColumnWidths       []float64        `json:"column_widths,omitempty"`
	Rows               [][]interface{}  `json:"rows,omitempty"`
	SummaryRow         []interface{}    `json:"summary_row,omitempty"`
	Merges             []string         `json:"merges,omitempty"`
	FreezePane         string           `json:"freeze_pane,omitempty"` // cell ref like "A3" or "auto"
	AutoFilter         bool             `json:"auto_filter,omitempty"`
	ConditionalFormats []CondFormatSpec `json:"conditional_formats,omitempty"`
	Charts             []ChartSpec      `json:"charts,omitempty"`
	Landscape          *bool            `json:"landscape,omitempty"`
	FitToWidth         *bool            `json:"fit_to_width,omitempty"`
}

// CellSpec allows explicit cell-level overrides inside Rows.
type CellSpec struct {
	Value   interface{} `json:"value,omitempty"`
	Formula string      `json:"formula,omitempty"`
	Format  string      `json:"format,omitempty"`
	Style   string      `json:"style,omitempty"` // good | warn | bad | accent | muted
	Bold    bool        `json:"bold,omitempty"`
	Align   string      `json:"align,omitempty"` // left | center | right
	Fill    string      `json:"fill,omitempty"`
	Color   string      `json:"color,omitempty"`
}

// CondFormatSpec defines conditional formatting on a range.
type CondFormatSpec struct {
	Range    string   `json:"range"`
	Type     string   `json:"type"` // gt | lt | between | data_bar | color_scale
	Criteria string   `json:"criteria,omitempty"`
	Values   []string `json:"values,omitempty"`
	Style    string   `json:"style,omitempty"` // good | warn | bad
	Color    string   `json:"color,omitempty"`
}

// ChartSpec defines a native Excel chart anchored on the worksheet.
type ChartSpec struct {
	Type            string        `json:"type"` // col | bar | line | pie | doughnut | area
	Title           string        `json:"title,omitempty"`
	AnchorCell      string        `json:"anchor_cell,omitempty"`
	CategoriesRange string        `json:"categories_range,omitempty"`
	Series          []ChartSeries `json:"series"`
	Width           int           `json:"width,omitempty"`
	Height          int           `json:"height,omitempty"`
	ShowLegend      *bool         `json:"show_legend,omitempty"`
	ShowDataLabels  bool          `json:"show_data_labels,omitempty"`
}

// ChartSeries defines one data series in a native Excel chart.
type ChartSeries struct {
	Name       string `json:"name"`
	Values     string `json:"values"`               // e.g. "Sheet1!$B$3:$B$10"
	Categories string `json:"categories,omitempty"` // optional override
}

// TemplateSpec defines inputs for filling an existing .xlsx template.
type TemplateSpec struct {
	SheetName    string                 `json:"sheet_name,omitempty"`
	CellValues   map[string]interface{} `json:"cell_values,omitempty"`
	Replacements map[string]string      `json:"replacements,omitempty"`
	StartRow     int                    `json:"start_row,omitempty"`
	AppendRows   [][]interface{}        `json:"append_rows,omitempty"`
}

// BuildResult summarizes the generated or filled workbook.
type BuildResult struct {
	OutputPath string            `json:"output_path"`
	Sheets     int               `json:"sheets"`
	TotalRows  int               `json:"total_rows"`
	Streamed   bool              `json:"streamed"`
	Lint       common.LintReport `json:"lint"`
}
