package pptx

import (
	"fmt"
	"strings"
)

func buildNativeTableXML(id int, tbl *TableSpec, pal themePalette, x, y, cx, cy int) string {
	allRows := make([][]string, 0, len(tbl.Rows)+1)
	hasHeader := len(tbl.Headers) > 0
	if hasHeader {
		allRows = append(allRows, tbl.Headers)
	}
	allRows = append(allRows, tbl.Rows...)
	if len(allRows) == 0 {
		return ""
	}
	cols := 0
	for _, r := range allRows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	if cols == 0 {
		return ""
	}
	colW := cx / cols
	rowH := cy / len(allRows)
	if rowH > 550000 {
		rowH = 550000
	}
	if rowH < 320000 {
		rowH = 320000
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf(`<p:graphicFrame><p:nvGraphicFramePr><p:cNvPr id="%d" name="Table%d"/><p:cNvGraphicFramePr><a:graphicFrameLocks noGrp="1"/></p:cNvGraphicFramePr><p:nvPr/></p:nvGraphicFramePr>`, id, id))
	b.WriteString(fmt.Sprintf(`<p:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></p:xfrm>`, x, y, cx, rowH*len(allRows)))
	b.WriteString(`<a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/table"><a:tbl><a:tblPr firstRow="1" bandRow="1"/><a:tblGrid>`)
	for i := 0; i < cols; i++ {
		b.WriteString(fmt.Sprintf(`<a:gridCol w="%d"/>`, colW))
	}
	b.WriteString(`</a:tblGrid>`)

	for rIdx, row := range allRows {
		isHeader := hasHeader && rIdx == 0
		b.WriteString(fmt.Sprintf(`<a:tr h="%d">`, rowH))
		for cIdx := 0; cIdx < cols; cIdx++ {
			val := ""
			if cIdx < len(row) {
				val = row[cIdx]
			}
			fill := pal.CanvasBg
			textColor := pal.BodyText
			bold := false
			align := "l"
			if isHeader {
				fill = pal.TableHead
				textColor = "FFFFFF"
				bold = true
				align = "ctr"
			} else {
				if rIdx%2 == 0 {
					fill = pal.TableZebra
				}
				if tbl.HighlightCol > 0 && cIdx+1 == tbl.HighlightCol {
					bold = true
					textColor = pal.Accent
				}
			}

			b.WriteString(`<a:tc><a:txBody><a:bodyPr/><a:lstStyle/><a:p><a:pPr algn="` + align + `"><a:buNone/></a:pPr><a:r><a:rPr lang="zh-CN" sz="1300"`)
			if bold {
				b.WriteString(` b="1"`)
			}
			b.WriteString(`><a:solidFill><a:srgbClr val="` + textColor + `"/></a:solidFill><a:latin typeface="Microsoft YaHei"/><a:ea typeface="Microsoft YaHei"/></a:rPr><a:t>`)
			writeEscaped(&b, val)
			b.WriteString(`</a:t></a:r></a:p></a:txBody><a:tcPr marL="91440" marR="91440" marT="45720" marB="45720" anchor="ctr">`)
			for _, side := range []string{"lnL", "lnR", "lnT", "lnB"} {
				b.WriteString(fmt.Sprintf(`<a:%s w="6350"><a:solidFill><a:srgbClr val="%s"/></a:solidFill></a:%s>`, side, pal.CardBorder, side))
			}
			b.WriteString(`<a:solidFill><a:srgbClr val="` + fill + `"/></a:solidFill></a:tcPr></a:tc>`)
		}
		b.WriteString(`</a:tr>`)
	}
	b.WriteString(`</a:tbl></a:graphicData></a:graphic></p:graphicFrame>`)
	return b.String()
}
