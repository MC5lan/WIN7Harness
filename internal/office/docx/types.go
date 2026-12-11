// Package docx provides a pure-Go high-standard Microsoft Word (.docx)
// authoring and template-filling engine with themes (including GB/T 9704),
// cover pages, TOC fields, headers/footers, inline rich text, callout boxes,
// complex merged tables, embedded images, and fragmented-run template replacement.
package docx

import "win7harness/internal/office/common"

// DocumentSpec is the declarative specification for building a .docx document.
type DocumentSpec struct {
	Theme           string       `json:"theme,omitempty"` // business_blue | gov_gb9704 | tech_spec | executive_clean
	Title           string       `json:"title,omitempty"`
	Subtitle        string       `json:"subtitle,omitempty"`
	Cover           *CoverSpec   `json:"cover,omitempty"`
	TOC             bool         `json:"toc,omitempty"`
	HeaderText      string       `json:"header,omitempty"`
	FooterText      string       `json:"footer,omitempty"`
	ShowPageNumbers *bool        `json:"page_numbers,omitempty"`
	Blocks          []BlockSpec  `json:"blocks,omitempty"`
}

// CoverSpec defines a standalone cover page (or GB/T 9704 red-head banner).
type CoverSpec struct {
	Title          string `json:"title,omitempty"`
	Subtitle       string `json:"subtitle,omitempty"`
	Author         string `json:"author,omitempty"`
	Department     string `json:"department,omitempty"`
	Date           string `json:"date,omitempty"`
	Classification string `json:"classification,omitempty"`
	Issuer         string `json:"issuer,omitempty"` // GB/T 9704 红头发文机关
	DocNo          string `json:"doc_no,omitempty"` // GB/T 9704 发文字号
	LogoPath       string `json:"logo_path,omitempty"`
}

// BlockSpec represents one structural block in a Word document.
type BlockSpec struct {
	Type            string       `json:"type"` // heading | paragraph | callout | code | bullet | numbered | table | image | page_break | section_break | divider
	Level           int          `json:"level,omitempty"`
	Text            string       `json:"text,omitempty"`
	Title           string       `json:"title,omitempty"`
	Tone            string       `json:"tone,omitempty"` // info | tip | warn | summary
	Language        string       `json:"language,omitempty"`
	Items           []string     `json:"items,omitempty"`
	ItemLevels      []int        `json:"item_levels,omitempty"`
	Headers         []string     `json:"headers,omitempty"`
	Rows            [][]string   `json:"rows,omitempty"`
	ColWidths       []int        `json:"col_widths,omitempty"` // relative weights, e.g. [20, 50, 30]
	Aligns          []string     `json:"aligns,omitempty"`     // left | center | right
	Merges          []TableMerge `json:"merges,omitempty"`
	RepeatHeader    *bool        `json:"repeat_header,omitempty"`
	HighlightLast   bool         `json:"highlight_last_row,omitempty"`
	Path            string       `json:"path,omitempty"` // image path
	Caption         string       `json:"caption,omitempty"`
	WidthPct        int          `json:"width_pct,omitempty"`   // 10..100
	Orientation     string       `json:"orientation,omitempty"` // portrait | landscape
}

// TableMerge specifies a merged cell region (0-based row & col indices).
type TableMerge struct {
	Row     int `json:"row"`
	Col     int `json:"col"`
	Colspan int `json:"colspan,omitempty"`
	Rowspan int `json:"rowspan,omitempty"`
}

// BuildResult summarizes the generated or filled .docx file.
type BuildResult struct {
	OutputPath string            `json:"output_path"`
	Paragraphs int               `json:"paragraphs"`
	Tables     int               `json:"tables"`
	Images     int               `json:"images"`
	Lint       common.LintReport `json:"lint"`
}
