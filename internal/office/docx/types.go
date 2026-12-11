// Package docx provides a pure-Go high-standard Microsoft Word (.docx)
// authoring and template-filling engine with themes (including GB/T 9704),
// cover pages, TOC fields, headers/footers, inline rich text, callout boxes,
// complex merged tables, embedded images, and fragmented-run template replacement.
package docx

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"win7harness/internal/office/common"
)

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

// UnmarshalJSON supports both 0-based object merges ({row, col, colspan, rowspan})
// and 1-based Excel-style range strings such as "A5:B5".
func (m *TableMerge) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		parsed, err := parseA1MergeRange(s)
		if err != nil {
			return err
		}
		*m = parsed
		return nil
	}
	type rawTableMerge struct {
		Row     int `json:"row"`
		Col     int `json:"col"`
		Colspan int `json:"colspan,omitempty"`
		Rowspan int `json:"rowspan,omitempty"`
	}
	var raw rawTableMerge
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return err
	}
	if raw.Row < 0 || raw.Col < 0 {
		return fmt.Errorf("merges 行列索引不能为负数: row=%d col=%d", raw.Row, raw.Col)
	}
	*m = TableMerge{
		Row:     raw.Row,
		Col:     raw.Col,
		Colspan: raw.Colspan,
		Rowspan: raw.Rowspan,
	}
	return nil
}

// UnmarshalJSON accepts either integer or floating-point relative weights in col_widths.
func (b *BlockSpec) UnmarshalJSON(data []byte) error {
	type blockSpecAlias BlockSpec
	type rawBlockSpec struct {
		*blockSpecAlias
		ColWidths []float64 `json:"col_widths,omitempty"`
	}
	var out BlockSpec
	raw := rawBlockSpec{blockSpecAlias: (*blockSpecAlias)(&out)}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if len(raw.ColWidths) > 0 {
		hasFraction := false
		for i, v := range raw.ColWidths {
			if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
				return fmt.Errorf("col_widths[%d] 必须为非负有限数字: %v", i, v)
			}
			if v > 0 && math.Trunc(v) != v {
				hasFraction = true
			}
		}
		out.ColWidths = make([]int, len(raw.ColWidths))
		for i, v := range raw.ColWidths {
			if hasFraction {
				w := int(math.Round(v * 100))
				if v > 0 && w < 1 {
					w = 1
				}
				out.ColWidths[i] = w
			} else {
				out.ColWidths[i] = int(v)
			}
		}
	}
	*b = out
	return nil
}

func parseA1MergeRange(s string) (TableMerge, error) {
	s = strings.TrimSpace(s)
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return TableMerge{}, fmt.Errorf("无效的单元格合并区域 %q（应为如 \"A5:B5\" 或 {\"row\":0,\"col\":0,\"colspan\":2}）", s)
	}
	r1, c1, err := parseA1CellRef(parts[0])
	if err != nil {
		return TableMerge{}, fmt.Errorf("无效的单元格合并区域 %q: %w", s, err)
	}
	r2, c2, err := parseA1CellRef(parts[1])
	if err != nil {
		return TableMerge{}, fmt.Errorf("无效的单元格合并区域 %q: %w", s, err)
	}
	if r2 < r1 || c2 < c1 {
		return TableMerge{}, fmt.Errorf("无效的单元格合并区域 %q: 结束单元格不能早于起始单元格", s)
	}
	return TableMerge{
		Row:     r1,
		Col:     c1,
		Colspan: c2 - c1 + 1,
		Rowspan: r2 - r1 + 1,
	}, nil
}

func parseA1CellRef(ref string) (row, col int, err error) {
	ref = strings.ToUpper(strings.TrimSpace(ref))
	i := 0
	for i < len(ref) && ref[i] >= 'A' && ref[i] <= 'Z' {
		col = col*26 + int(ref[i]-'A'+1)
		i++
	}
	if i == 0 || i >= len(ref) {
		return 0, 0, fmt.Errorf("无效单元格坐标 %q", ref)
	}
	r, err := strconv.Atoi(ref[i:])
	if err != nil || r < 1 {
		return 0, 0, fmt.Errorf("无效单元格行号 %q", ref)
	}
	return r - 1, col - 1, nil
}

// BuildResult summarizes the generated or filled .docx file.
type BuildResult struct {
	OutputPath string            `json:"output_path"`
	Paragraphs int               `json:"paragraphs"`
	Tables     int               `json:"tables"`
	Images     int               `json:"images"`
	Lint       common.LintReport `json:"lint"`
}
