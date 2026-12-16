// Package pptx provides a pure-Go high-standard 16:9 PowerPoint (.pptx)
// authoring and template-filling engine with 5 consulting themes, 11 slide
// archetypes, native OOXML tables and charts, speaker notes, embedded images,
// and CJK text density/overflow linting.
package pptx

import "win7harness/internal/office/common"

// DeckSpec is the declarative specification for a presentation deck.
type DeckSpec struct {
	Theme            string      `json:"theme,omitempty"` // executive_navy | consulting_slate | tech_dark | editorial_warm | gov_formal
	Title            string      `json:"title,omitempty"`
	Subtitle         string      `json:"subtitle,omitempty"`
	Author           string      `json:"author,omitempty"`
	Date             string      `json:"date,omitempty"`
	Footer           string      `json:"footer,omitempty"`
	ShowSlideNumbers *bool       `json:"slide_numbers,omitempty"`
	Slides           []SlideSpec `json:"slides"`
}

// SlideSpec defines one slide using one of 11 layout archetypes.
type SlideSpec struct {
	Layout       string           `json:"layout,omitempty"` // cover | section | bullets | two_column | kpi_cards | table | chart | timeline | matrix | image_text | closing
	Title        string           `json:"title"`
	Subtitle     string           `json:"subtitle,omitempty"`
	SectionNum   string           `json:"section_num,omitempty"`
	Bullets      []string         `json:"bullets,omitempty"`
	Left         *ColumnSpec      `json:"left,omitempty"`
	Right        *ColumnSpec      `json:"right,omitempty"`
	Cards        []KPICardSpec    `json:"cards,omitempty"`
	Table        *TableSpec       `json:"table,omitempty"`
	Chart        *ChartSpec       `json:"chart,omitempty"`
	Steps        []StepSpec       `json:"steps,omitempty"`
	Cells        []MatrixCellSpec `json:"cells,omitempty"`
	ImagePath    string           `json:"image_path,omitempty"`
	ImageCaption string           `json:"image_caption,omitempty"`
	Notes        string           `json:"notes,omitempty"`
}

// ColumnSpec defines one column in a two_column slide.
type ColumnSpec struct {
	Heading string   `json:"heading"`
	Bullets []string `json:"bullets"`
	Accent  string   `json:"accent,omitempty"`
}

// KPICardSpec defines a metric card in a kpi_cards slide.
type KPICardSpec struct {
	Label   string `json:"label"`
	Value   string `json:"value"`
	Delta   string `json:"delta,omitempty"`
	Trend   string `json:"trend,omitempty"` // up | down | flat
	Caption string `json:"caption,omitempty"`
}

// TableSpec defines a native styled PowerPoint table.
type TableSpec struct {
	Headers      []string   `json:"headers"`
	Rows         [][]string `json:"rows"`
	HighlightCol int        `json:"highlight_col,omitempty"` // 1-based column to accent
}

// ChartSpec defines a native editable PowerPoint chart with optional insight panel.
type ChartSpec struct {
	Type           string        `json:"type"` // col | bar | line | pie | doughnut
	Title          string        `json:"title,omitempty"`
	Categories     []string      `json:"categories"`
	Series         []ChartSeries `json:"series"`
	InsightHeading string        `json:"insight_heading,omitempty"`
	Insights       []string      `json:"insights,omitempty"`
}

// ChartSeries defines one data series in a PowerPoint chart.
type ChartSeries struct {
	Name   string    `json:"name"`
	Values []float64 `json:"values"`
}

// StepSpec defines a milestone step in a timeline slide.
type StepSpec struct {
	Label string `json:"label"`
	Title string `json:"title"`
	Desc  string `json:"desc,omitempty"`
}

// MatrixCellSpec defines a cell in a 2x2 or 2x3 matrix/grid slide.
type MatrixCellSpec struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Badge string `json:"badge,omitempty"`
}

// BuildResult summarizes the generated .pptx file.
type BuildResult struct {
	OutputPath string            `json:"output_path"`
	Slides     int               `json:"slides"`
	Charts     int               `json:"charts"`
	Images     int               `json:"images"`
	Lint       common.LintReport `json:"lint"`
}
