package docx

import (
	"fmt"
	"strconv"
	"strings"
)

func writeTableBlock(b *strings.Builder, t themeConfig, blk BlockSpec, availWidthTwips int, rels *relCollector) {
	allRows := make([][]string, 0, len(blk.Rows)+1)
	hasHeader := len(blk.Headers) > 0
	if hasHeader {
		allRows = append(allRows, blk.Headers)
	}
	allRows = append(allRows, blk.Rows...)
	if len(allRows) == 0 {
		return
	}

	cols := 0
	for _, r := range allRows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	if cols == 0 {
		return
	}

	colWidths := computeColWidths(cols, blk.ColWidths, availWidthTwips)
	mergeMap, skipMap := buildMergeMaps(len(allRows), cols, blk.Merges)
	repeatHeader := true
	if blk.RepeatHeader != nil {
		repeatHeader = *blk.RepeatHeader
	}

	b.WriteString(`<w:tbl><w:tblPr>`)
	b.WriteString(fmt.Sprintf(`<w:tblW w:w="%d" w:type="dxa"/>`, availWidthTwips))
	b.WriteString(`<w:tblBorders>`)
	b.WriteString(fmt.Sprintf(`<w:top w:val="single" w:sz="8" w:space="0" w:color="%s"/>`, t.TableHeadFill))
	b.WriteString(`<w:left w:val="none"/>`)
	b.WriteString(fmt.Sprintf(`<w:bottom w:val="single" w:sz="8" w:space="0" w:color="%s"/>`, t.TableHeadFill))
	b.WriteString(`<w:right w:val="none"/>`)
	b.WriteString(fmt.Sprintf(`<w:insideH w:val="single" w:sz="4" w:space="0" w:color="%s"/>`, t.TableBorder))
	b.WriteString(fmt.Sprintf(`<w:insideV w:val="single" w:sz="4" w:space="0" w:color="%s"/>`, t.TableBorder))
	b.WriteString(`</w:tblBorders>`)
	b.WriteString(`<w:tblCellMar><w:top w:w="90" w:type="dxa"/><w:left w:w="130" w:type="dxa"/><w:bottom w:w="90" w:type="dxa"/><w:right w:w="130" w:type="dxa"/></w:tblCellMar>`)
	b.WriteString(`</w:tblPr><w:tblGrid>`)
	for _, w := range colWidths {
		b.WriteString(fmt.Sprintf(`<w:gridCol w:w="%d"/>`, w))
	}
	b.WriteString(`</w:tblGrid>`)

	for rIdx, row := range allRows {
		isHeader := (hasHeader && rIdx == 0) || (!hasHeader && rIdx == 0)
		isLast := blk.HighlightLast && rIdx == len(allRows)-1 && len(allRows) > 1
		b.WriteString(`<w:tr><w:trPr><w:cantSplit/>`)
		if isHeader && repeatHeader {
			b.WriteString(`<w:tblHeader/>`)
		}
		b.WriteString(`</w:trPr>`)

		for cIdx := 0; cIdx < cols; cIdx++ {
			key := [2]int{rIdx, cIdx}
			if skipMap[key] {
				continue
			}
			mInfo := mergeMap[key]
			span := mInfo.colspan
			if span < 1 {
				span = 1
			}
			cellW := 0
			for k := 0; k < span && cIdx+k < cols; k++ {
				cellW += colWidths[cIdx+k]
			}
			cellText := ""
			if cIdx < len(row) {
				cellText = row[cIdx]
			}
			align := "left"
			if cIdx < len(blk.Aligns) && blk.Aligns[cIdx] != "" {
				align = blk.Aligns[cIdx]
			} else if !isHeader && looksNumeric(cellText) {
				align = "right"
			}
			if isHeader {
				align = "center"
			}

			b.WriteString(`<w:tc><w:tcPr>`)
			b.WriteString(fmt.Sprintf(`<w:tcW w:w="%d" w:type="dxa"/>`, cellW))
			if span > 1 {
				b.WriteString(fmt.Sprintf(`<w:gridSpan w:val="%d"/>`, span))
			}
			if mInfo.vMerge != "" {
				if mInfo.vMerge == "restart" {
					b.WriteString(`<w:vMerge w:val="restart"/>`)
				} else {
					b.WriteString(`<w:vMerge/>`)
				}
			}
			if isHeader {
				b.WriteString(fmt.Sprintf(`<w:shd w:val="clear" w:color="auto" w:fill="%s"/>`, t.TableHeadFill))
			} else if isLast {
				b.WriteString(fmt.Sprintf(`<w:shd w:val="clear" w:color="auto" w:fill="%s"/>`, t.CalloutBg))
			} else if rIdx%2 == 0 {
				b.WriteString(fmt.Sprintf(`<w:shd w:val="clear" w:color="auto" w:fill="%s"/>`, t.TableZebra))
			}
			b.WriteString(`<w:vAlign w:val="center"/></w:tcPr>`)

			if mInfo.vMerge == "continue" {
				b.WriteString(`<w:p/>`)
			} else if isHeader {
				writeSimplePara(b, t, cellText, align, true, "FFFFFF", t.BodySizeHalf-2)
			} else if isLast {
				writeSimplePara(b, t, cellText, align, true, "0F172A", t.BodySizeHalf-2)
			} else {
				writeInlineParagraph(b, t, cellText, align, t.BodySizeHalf-2, rels, 40)
			}
			b.WriteString(`</w:tc>`)
		}
		b.WriteString(`</w:tr>`)
	}
	b.WriteString(`</w:tbl><w:p><w:pPr><w:spacing w:after="100"/></w:pPr></w:p>`)
}

type cellMergeInfo struct {
	colspan int
	vMerge  string // "restart" | "continue" | ""
}

func buildMergeMaps(rows, cols int, merges []TableMerge) (map[[2]int]cellMergeInfo, map[[2]int]bool) {
	info := map[[2]int]cellMergeInfo{}
	skip := map[[2]int]bool{}
	for _, m := range merges {
		cs := m.Colspan
		if cs < 1 {
			cs = 1
		}
		rs := m.Rowspan
		if rs < 1 {
			rs = 1
		}
		if m.Row < 0 || m.Row >= rows || m.Col < 0 || m.Col >= cols {
			continue
		}
		for r := m.Row; r < m.Row+rs && r < rows; r++ {
			for c := m.Col; c < m.Col+cs && c < cols; c++ {
				if r == m.Row && c == m.Col {
					vm := ""
					if rs > 1 {
						vm = "restart"
					}
					info[[2]int{r, c}] = cellMergeInfo{colspan: cs, vMerge: vm}
				} else if c == m.Col && rs > 1 {
					info[[2]int{r, c}] = cellMergeInfo{colspan: cs, vMerge: "continue"}
				} else {
					skip[[2]int{r, c}] = true
				}
			}
		}
	}
	return info, skip
}

func computeColWidths(cols int, weights []int, total int) []int {
	out := make([]int, cols)
	sum := 0
	for i := 0; i < cols; i++ {
		w := 1
		if i < len(weights) && weights[i] > 0 {
			w = weights[i]
		}
		out[i] = w
		sum += w
	}
	if sum <= 0 {
		sum = cols
	}
	for i := range out {
		out[i] = total * out[i] / sum
	}
	return out
}

func looksNumeric(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	s = strings.TrimPrefix(strings.TrimPrefix(s, "¥"), "$")
	s = strings.TrimSuffix(s, "%")
	s = strings.ReplaceAll(s, ",", "")
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

func writeSimplePara(b *strings.Builder, t themeConfig, text, align string, bold bool, color string, sizeHalf int) {
	b.WriteString(`<w:p><w:pPr><w:spacing w:before="20" w:after="20"/>`)
	if align != "" {
		b.WriteString(`<w:jc w:val="` + align + `"/>`)
	}
	b.WriteString(`</w:pPr><w:r><w:rPr>`)
	b.WriteString(fmt.Sprintf(`<w:rFonts w:ascii="%s" w:eastAsia="%s" w:hAnsi="%s"/>`, t.BodyFont, t.BodyFont, t.BodyFont))
	if bold {
		b.WriteString(`<w:b/>`)
	}
	if color != "" {
		b.WriteString(`<w:color w:val="` + color + `"/>`)
	}
	b.WriteString(fmt.Sprintf(`<w:sz w:val="%d"/><w:szCs w:val="%d"/></w:rPr><w:t xml:space="preserve">`, sizeHalf, sizeHalf))
	writeEscaped(b, text)
	b.WriteString(`</w:t></w:r></w:p>`)
}
