package pptx

import (
	"fmt"
	"strings"

	"win7harness/internal/office/common"
)

const (
	slideW   = 12192000 // 13.333 in (16:9)
	slideH   = 6858000  // 7.5 in
	marginX  = 640000
	contentW = slideW - 2*marginX
)

type slideRenderContext struct {
	slideIdx    int
	totalSlides int
	deck        DeckSpec
	pal         themePalette
	nextShapeID int
	warnings    *[]string
	rels        []slideRel
	chartFiles  map[string]string
	mediaFiles  map[string][]byte
	extSet      map[string]bool
	chartSeq    *int
	mediaSeq    *int
}

type slideRel struct {
	id      string
	relType string
	target  string
}

func (sc *slideRenderContext) allocID() int {
	sc.nextShapeID++
	return sc.nextShapeID
}

func (sc *slideRenderContext) addRel(relType, target string) string {
	id := fmt.Sprintf("rId%d", len(sc.rels)+2) // rId1 reserved for slideLayout
	sc.rels = append(sc.rels, slideRel{id: id, relType: relType, target: target})
	return id
}

func (sc *slideRenderContext) renderSlide(s SlideSpec) string {
	layout := strings.ToLower(strings.TrimSpace(s.Layout))
	if layout == "" {
		layout = inferLayout(s)
	}

	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<p:sld xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"><p:cSld>`)

	bgHex := sc.pal.CanvasBg
	if layout == "cover" || layout == "section" || layout == "closing" {
		bgHex = sc.pal.CoverBg
	}
	b.WriteString(fmt.Sprintf(`<p:bg><p:bgPr><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:effectLst/></p:bgPr></p:bg>`, bgHex))
	b.WriteString(`<p:spTree><p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr>`)

	switch layout {
	case "cover":
		sc.renderCover(&b, s)
	case "section":
		sc.renderSection(&b, s)
	case "closing":
		sc.renderClosing(&b, s)
	default:
		sc.renderHeaderChrome(&b, s)
		switch layout {
		case "two_column":
			sc.renderTwoColumn(&b, s)
		case "kpi_cards":
			sc.renderKPICards(&b, s)
		case "table":
			sc.renderTable(&b, s)
		case "chart":
			sc.renderChart(&b, s)
		case "timeline":
			sc.renderTimeline(&b, s)
		case "matrix":
			sc.renderMatrix(&b, s)
		case "image_text":
			sc.renderImageText(&b, s)
		default: // "bullets"
			sc.renderBullets(&b, s)
		}
		sc.renderFooterChrome(&b)
	}

	b.WriteString(`</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sld>`)
	return b.String()
}

func inferLayout(s SlideSpec) string {
	switch {
	case s.Chart != nil:
		return "chart"
	case s.Table != nil:
		return "table"
	case len(s.Cards) > 0:
		return "kpi_cards"
	case s.Left != nil || s.Right != nil:
		return "two_column"
	case len(s.Steps) > 0:
		return "timeline"
	case len(s.Cells) > 0:
		return "matrix"
	case strings.TrimSpace(s.ImagePath) != "":
		return "image_text"
	default:
		return "bullets"
	}
}

func (sc *slideRenderContext) renderCover(b *strings.Builder, s SlideSpec) {
	// Left vertical accent bar
	b.WriteString(rectShapeXML(sc.allocID(), "AccentBar", 0, 0, 220000, slideH, sc.pal.Accent, "", 0))
	b.WriteString(rectShapeXML(sc.allocID(), "AccentBar2", 220000, 0, 60000, slideH, sc.pal.Accent2, "", 0))

	title := strings.TrimSpace(s.Title)
	if title == "" {
		title = strings.TrimSpace(sc.deck.Title)
	}
	sub := strings.TrimSpace(s.Subtitle)
	if sub == "" {
		sub = strings.TrimSpace(sc.deck.Subtitle)
	}
	b.WriteString(plainTextBoxXML(sc.allocID(), "CoverTitle", 900000, 1950000, 10200000, 1400000, title, 4000, true, sc.pal.CoverText, "l"))
	if sub != "" {
		b.WriteString(plainTextBoxXML(sc.allocID(), "CoverSub", 900000, 3550000, 10200000, 800000, sub, 2000, false, sc.pal.Accent, "l"))
	}
	meta := ""
	if strings.TrimSpace(sc.deck.Author) != "" {
		meta += sc.deck.Author
	}
	if strings.TrimSpace(sc.deck.Date) != "" {
		if meta != "" {
			meta += "   |   "
		}
		meta += sc.deck.Date
	}
	if meta != "" {
		b.WriteString(plainTextBoxXML(sc.allocID(), "CoverMeta", 900000, 5600000, 10200000, 500000, meta, 1400, false, "CBD5E1", "l"))
	}
}

func (sc *slideRenderContext) renderSection(b *strings.Builder, s SlideSpec) {
	b.WriteString(rectShapeXML(sc.allocID(), "SectionLine", 900000, 2400000, 1400000, 70000, sc.pal.Accent, "", 0))
	if strings.TrimSpace(s.SectionNum) != "" {
		b.WriteString(plainTextBoxXML(sc.allocID(), "SecNum", 900000, 1700000, 4000000, 650000, s.SectionNum, 2800, true, sc.pal.Accent, "l"))
	}
	b.WriteString(plainTextBoxXML(sc.allocID(), "SecTitle", 900000, 2650000, 10200000, 1200000, s.Title, 3600, true, sc.pal.CoverText, "l"))
	if strings.TrimSpace(s.Subtitle) != "" {
		b.WriteString(plainTextBoxXML(sc.allocID(), "SecSub", 900000, 3950000, 10200000, 700000, s.Subtitle, 1800, false, "CBD5E1", "l"))
	}
}

func (sc *slideRenderContext) renderClosing(b *strings.Builder, s SlideSpec) {
	title := strings.TrimSpace(s.Title)
	if title == "" {
		title = "谢谢聆听 · Q&A"
	}
	b.WriteString(plainTextBoxXML(sc.allocID(), "CloseTitle", 900000, 2300000, 10392000, 1100000, title, 4000, true, sc.pal.CoverText, "ctr"))
	if strings.TrimSpace(s.Subtitle) != "" {
		b.WriteString(plainTextBoxXML(sc.allocID(), "CloseSub", 1200000, 3550000, 9792000, 750000, s.Subtitle, 1800, false, "CBD5E1", "ctr"))
	}
	if len(s.Bullets) > 0 {
		b.WriteString(plainTextBoxXML(sc.allocID(), "ClosePts", 1600000, 4450000, 8992000, 1200000, strings.Join(s.Bullets, "\n"), 1500, false, sc.pal.Accent, "ctr"))
	}
}

func (sc *slideRenderContext) renderHeaderChrome(b *strings.Builder, s SlideSpec) {
	// Top thin theme bar
	b.WriteString(rectShapeXML(sc.allocID(), "TopBar", 0, 0, slideW, 75000, sc.pal.Primary, "", 0))
	// Action title (NO bullet!)
	b.WriteString(plainTextBoxXML(sc.allocID(), "Title", marginX, 260000, contentW, 620000, s.Title, 2400, true, sc.pal.TitleText, "l"))
	// Subtitle takeaway
	if strings.TrimSpace(s.Subtitle) != "" {
		b.WriteString(plainTextBoxXML(sc.allocID(), "Subtitle", marginX, 860000, contentW, 380000, s.Subtitle, 1350, false, sc.pal.MutedText, "l"))
		b.WriteString(rectShapeXML(sc.allocID(), "HeaderRule", marginX, 1270000, contentW, 20000, sc.pal.CardBorder, "", 0))
	} else {
		b.WriteString(rectShapeXML(sc.allocID(), "HeaderRule", marginX, 940000, contentW, 20000, sc.pal.CardBorder, "", 0))
	}
}

func (sc *slideRenderContext) bodyTop(s SlideSpec) int {
	if strings.TrimSpace(s.Subtitle) != "" {
		return 1420000
	}
	return 1120000
}

func (sc *slideRenderContext) renderFooterChrome(b *strings.Builder) {
	showNum := true
	if sc.deck.ShowSlideNumbers != nil {
		showNum = *sc.deck.ShowSlideNumbers
	}
	footer := strings.TrimSpace(sc.deck.Footer)
	if footer == "" {
		footer = strings.TrimSpace(sc.deck.Title)
	}
	if footer != "" {
		b.WriteString(plainTextBoxXML(sc.allocID(), "Footer", marginX, 6420000, 8000000, 300000, footer, 1000, false, sc.pal.MutedText, "l"))
	}
	if showNum {
		numTxt := fmt.Sprintf("%02d / %02d", sc.slideIdx+1, sc.totalSlides)
		b.WriteString(plainTextBoxXML(sc.allocID(), "SlideNum", slideW-marginX-1500000, 6420000, 1500000, 300000, numTxt, 1000, true, sc.pal.MutedText, "r"))
	}
}

func (sc *slideRenderContext) renderBullets(b *strings.Builder, s SlideSpec) {
	top := sc.bodyTop(s)
	h := 6250000 - top
	fontSz := sc.guardTextDensity(s.Bullets, contentW, h, 1700)
	b.WriteString(bulletTextBoxXML(sc.allocID(), "Bullets", marginX, top, contentW, h, s.Bullets, fontSz, sc.pal.BodyText, sc.pal.Accent))
}

func (sc *slideRenderContext) renderTwoColumn(b *strings.Builder, s SlideSpec) {
	top := sc.bodyTop(s)
	h := 6250000 - top
	gap := 360000
	colW := (contentW - gap) / 2
	cols := []struct {
		x   int
		col *ColumnSpec
		def string
	}{
		{marginX, s.Left, sc.pal.Accent},
		{marginX + colW + gap, s.Right, sc.pal.Accent2},
	}
	for idx, c := range cols {
		if c.col == nil {
			continue
		}
		accent := common.NormalizeHexColor(c.col.Accent, c.def)
		b.WriteString(roundRectShapeXML(sc.allocID(), fmt.Sprintf("ColCard%d", idx), c.x, top, colW, h, sc.pal.CardBg, sc.pal.CardBorder, 12700))
		b.WriteString(rectShapeXML(sc.allocID(), fmt.Sprintf("ColBar%d", idx), c.x, top, colW, 70000, accent, "", 0))
		b.WriteString(plainTextBoxXML(sc.allocID(), fmt.Sprintf("ColHead%d", idx), c.x+240000, top+180000, colW-480000, 480000, c.col.Heading, 1700, true, sc.pal.TitleText, "l"))
		fontSz := sc.guardTextDensity(c.col.Bullets, colW-480000, h-820000, 1500)
		b.WriteString(bulletTextBoxXML(sc.allocID(), fmt.Sprintf("ColBody%d", idx), c.x+240000, top+720000, colW-480000, h-840000, c.col.Bullets, fontSz, sc.pal.BodyText, accent))
	}
}

func (sc *slideRenderContext) renderKPICards(b *strings.Builder, s SlideSpec) {
	n := len(s.Cards)
	if n == 0 {
		return
	}
	if n > 4 {
		n = 4
	}
	top := sc.bodyTop(s) + 250000
	h := 3600000
	gap := 280000
	cardW := (contentW - gap*(n-1)) / n
	for i := 0; i < n; i++ {
		c := s.Cards[i]
		x := marginX + i*(cardW+gap)
		b.WriteString(roundRectShapeXML(sc.allocID(), fmt.Sprintf("KPI%d", i), x, top, cardW, h, sc.pal.CardBg, sc.pal.CardBorder, 12700))
		b.WriteString(rectShapeXML(sc.allocID(), fmt.Sprintf("KPIBar%d", i), x, top, cardW, 85000, sc.pal.Accent, "", 0))
		b.WriteString(plainTextBoxXML(sc.allocID(), fmt.Sprintf("KPILbl%d", i), x+200000, top+260000, cardW-400000, 440000, c.Label, 1400, true, sc.pal.MutedText, "l"))
		b.WriteString(plainTextBoxXML(sc.allocID(), fmt.Sprintf("KPIVal%d", i), x+200000, top+900000, cardW-400000, 950000, c.Value, 3200, true, sc.pal.Primary, "l"))
		if strings.TrimSpace(c.Delta) != "" {
			dCol := sc.pal.Accent
			if strings.EqualFold(c.Trend, "up") {
				dCol = sc.pal.GoodColor
			} else if strings.EqualFold(c.Trend, "down") {
				dCol = sc.pal.BadColor
			}
			b.WriteString(plainTextBoxXML(sc.allocID(), fmt.Sprintf("KPIDelta%d", i), x+200000, top+1950000, cardW-400000, 440000, c.Delta, 1500, true, dCol, "l"))
		}
		if strings.TrimSpace(c.Caption) != "" {
			b.WriteString(plainTextBoxXML(sc.allocID(), fmt.Sprintf("KPICap%d", i), x+200000, top+2550000, cardW-400000, 850000, c.Caption, 1200, false, sc.pal.BodyText, "l"))
		}
	}
}

func (sc *slideRenderContext) renderTable(b *strings.Builder, s SlideSpec) {
	if s.Table == nil {
		return
	}
	top := sc.bodyTop(s)
	h := 6200000 - top
	b.WriteString(buildNativeTableXML(sc.allocID(), s.Table, sc.pal, marginX, top, contentW, h))
}

func (sc *slideRenderContext) renderChart(b *strings.Builder, s SlideSpec) {
	if s.Chart == nil {
		return
	}
	top := sc.bodyTop(s)
	h := 6200000 - top
	if len(s.Chart.Series) == 0 {
		*sc.warnings = append(*sc.warnings, fmt.Sprintf("第 %d 页（%s）图表缺少数据系列（series 为空），已渲染占位提示", sc.slideIdx+1, sc.deck.Slides[sc.slideIdx].Title))
		b.WriteString(roundRectShapeXML(sc.allocID(), "ChartEmpty", marginX, top, contentW, h, sc.pal.CardBg, sc.pal.CardBorder, 12700))
		b.WriteString(plainTextBoxXML(sc.allocID(), "ChartEmptyMsg", marginX+200000, top+h/2-300000, contentW-400000, 600000, "图表暂无数据系列", 1500, false, sc.pal.MutedText, "ctr"))
		return
	}
	*sc.chartSeq++
	cNum := *sc.chartSeq
	cName := fmt.Sprintf("ppt/charts/chart%d.xml", cNum)
	sc.chartFiles[cName] = buildChartXML(s.Chart, sc.pal)
	relID := sc.addRel("http://schemas.openxmlformats.org/officeDocument/2006/relationships/chart", fmt.Sprintf("../charts/chart%d.xml", cNum))

	if len(s.Chart.Insights) > 0 {
		chartW := contentW * 63 / 100
		panelX := marginX + chartW + 280000
		panelW := contentW - chartW - 280000
		b.WriteString(chartGraphicFrameXML(sc.allocID(), relID, marginX, top, chartW, h))
		b.WriteString(roundRectShapeXML(sc.allocID(), "InsightCard", panelX, top, panelW, h, sc.pal.CardBg, sc.pal.CardBorder, 12700))
		b.WriteString(rectShapeXML(sc.allocID(), "InsightBar", panelX, top, 75000, h, sc.pal.Accent, "", 0))
		heading := strings.TrimSpace(s.Chart.InsightHeading)
		if heading == "" {
			heading = "核心洞察"
		}
		b.WriteString(plainTextBoxXML(sc.allocID(), "InsightHead", panelX+220000, top+200000, panelW-360000, 440000, heading, 1600, true, sc.pal.TitleText, "l"))
		fontSz := sc.guardTextDensity(s.Chart.Insights, panelW-360000, h-820000, 1400)
		b.WriteString(bulletTextBoxXML(sc.allocID(), "InsightBody", panelX+220000, top+740000, panelW-360000, h-900000, s.Chart.Insights, fontSz, sc.pal.BodyText, sc.pal.Accent))
	} else {
		b.WriteString(chartGraphicFrameXML(sc.allocID(), relID, marginX, top, contentW, h))
	}
}

func (sc *slideRenderContext) renderTimeline(b *strings.Builder, s SlideSpec) {
	n := len(s.Steps)
	if n == 0 {
		return
	}
	if n > 6 {
		n = 6
	}
	top := sc.bodyTop(s) + 500000
	gap := 200000
	stepW := (contentW - gap*(n-1)) / n
	// Horizontal connecting line
	b.WriteString(rectShapeXML(sc.allocID(), "TimelineAxis", marginX+stepW/2, top+260000, contentW-stepW, 35000, sc.pal.Accent, "", 0))
	for i := 0; i < n; i++ {
		st := s.Steps[i]
		x := marginX + i*(stepW+gap)
		cx := x + stepW/2 - 260000
		b.WriteString(ellipseShapeXML(sc.allocID(), fmt.Sprintf("StepDot%d", i), cx, top, 520000, 520000, sc.pal.Accent, st.Label))
		b.WriteString(roundRectShapeXML(sc.allocID(), fmt.Sprintf("StepCard%d", i), x, top+750000, stepW, 3100000, sc.pal.CardBg, sc.pal.CardBorder, 12700))
		b.WriteString(plainTextBoxXML(sc.allocID(), fmt.Sprintf("StepTitle%d", i), x+140000, top+920000, stepW-280000, 620000, st.Title, 1500, true, sc.pal.TitleText, "ctr"))
		b.WriteString(plainTextBoxXML(sc.allocID(), fmt.Sprintf("StepDesc%d", i), x+140000, top+1600000, stepW-280000, 2100000, st.Desc, 1250, false, sc.pal.BodyText, "l"))
	}
}

func (sc *slideRenderContext) renderMatrix(b *strings.Builder, s SlideSpec) {
	n := len(s.Cells)
	if n == 0 {
		return
	}
	cols := 2
	if n > 4 {
		cols = 3
	}
	rows := (n + cols - 1) / cols
	if rows > 2 {
		rows = 2
	}
	top := sc.bodyTop(s)
	h := 6200000 - top
	gapX, gapY := 240000, 240000
	cellW := (contentW - gapX*(cols-1)) / cols
	cellH := (h - gapY*(rows-1)) / rows
	for i := 0; i < n && i < cols*rows; i++ {
		r := i / cols
		c := i % cols
		x := marginX + c*(cellW+gapX)
		y := top + r*(cellH+gapY)
		cell := s.Cells[i]
		b.WriteString(roundRectShapeXML(sc.allocID(), fmt.Sprintf("Mat%d", i), x, y, cellW, cellH, sc.pal.CardBg, sc.pal.CardBorder, 12700))
		b.WriteString(rectShapeXML(sc.allocID(), fmt.Sprintf("MatBar%d", i), x, y, 70000, cellH, sc.pal.Accent, "", 0))
		title := cell.Title
		if strings.TrimSpace(cell.Badge) != "" {
			title = "[" + cell.Badge + "] " + title
		}
		b.WriteString(plainTextBoxXML(sc.allocID(), fmt.Sprintf("MatT%d", i), x+200000, y+160000, cellW-340000, 440000, title, 1500, true, sc.pal.TitleText, "l"))
		b.WriteString(plainTextBoxXML(sc.allocID(), fmt.Sprintf("MatB%d", i), x+200000, y+650000, cellW-340000, cellH-800000, cell.Body, 1300, false, sc.pal.BodyText, "l"))
	}
}

func (sc *slideRenderContext) renderImageText(b *strings.Builder, s SlideSpec) {
	top := sc.bodyTop(s)
	h := 6200000 - top
	imgZoneW := contentW * 56 / 100
	txtX := marginX + imgZoneW + 300000
	txtW := contentW - imgZoneW - 300000

	ext, wPx, hPx, data, err := common.ValidateImageFile(s.ImagePath)
	if err != nil {
		b.WriteString(roundRectShapeXML(sc.allocID(), "ImgMissing", marginX, top, imgZoneW, h, sc.pal.CardBg, sc.pal.CardBorder, 12700))
		b.WriteString(plainTextBoxXML(sc.allocID(), "ImgErr", marginX+200000, top+h/2-300000, imgZoneW-400000, 600000, "图片加载失败："+err.Error(), 1300, false, sc.pal.BadColor, "ctr"))
	} else {
		*sc.mediaSeq++
		mName := fmt.Sprintf("image%d.%s", *sc.mediaSeq, ext)
		sc.extSet[ext] = true
		sc.mediaFiles["ppt/media/"+mName] = data
		relID := sc.addRel("http://schemas.openxmlformats.org/officeDocument/2006/relationships/image", "../media/"+mName)

		boxH := h - 420000
		drawW := int64(imgZoneW)
		drawH := drawW * int64(hPx) / int64(wPx)
		if drawH > int64(boxH) {
			drawH = int64(boxH)
			drawW = drawH * int64(wPx) / int64(hPx)
		}
		if drawW < 1 {
			drawW = 1
		}
		if drawH < 1 {
			drawH = 1
		}
		imgX := marginX + (imgZoneW-int(drawW))/2
		imgY := top + (boxH-int(drawH))/2
		b.WriteString(pictureShapeXML(sc.allocID(), relID, imgX, imgY, int(drawW), int(drawH)))
		if strings.TrimSpace(s.ImageCaption) != "" {
			b.WriteString(plainTextBoxXML(sc.allocID(), "ImgCap", marginX, top+boxH+60000, imgZoneW, 340000, s.ImageCaption, 1100, false, sc.pal.MutedText, "ctr"))
		}
	}
	fontSz := sc.guardTextDensity(s.Bullets, txtW, h, 1500)
	b.WriteString(bulletTextBoxXML(sc.allocID(), "ImgBullets", txtX, top, txtW, h, s.Bullets, fontSz, sc.pal.BodyText, sc.pal.Accent))
}

func (sc *slideRenderContext) guardTextDensity(lines []string, boxW, boxH, defaultSz int) int {
	if len(lines) == 0 {
		return defaultSz
	}
	charsPerLine := float64(boxW) / 170000.0
	if charsPerLine < 12 {
		charsPerLine = 12
	}
	estLines := 0.0
	totalUnits := 0.0
	for _, ln := range lines {
		w := common.CJKDisplayWidth(ln)
		totalUnits += w
		n := w/charsPerLine + 0.5
		if n < 1 {
			n = 1
		}
		estLines += n
	}
	maxLines := float64(boxH) / 480000.0
	if estLines > maxLines*1.15 || totalUnits > 500 {
		*sc.warnings = append(*sc.warnings, fmt.Sprintf("第 %d 页（%s）文本过密（约 %.0f 字符宽），建议拆分为两页或改用双栏/表格版式", sc.slideIdx+1, sc.deck.Slides[sc.slideIdx].Title, totalUnits))
		if defaultSz > 1200 {
			return 1200
		}
	} else if estLines > maxLines && defaultSz > 1300 {
		return defaultSz - 200
	}
	return defaultSz
}

func plainTextBoxXML(id int, name string, x, y, cx, cy int, text string, sz int, bold bool, color, align string) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf(`<p:sp><p:nvSpPr><p:cNvPr id="%d" name="%s"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr>`, id, xmlAttr(name)))
	b.WriteString(fmt.Sprintf(`<p:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:noFill/></p:spPr>`, x, y, cx, cy))
	b.WriteString(`<p:txBody><a:bodyPr wrap="square" anchor="t"><a:normAutofit/></a:bodyPr><a:lstStyle/>`)
	for _, ln := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		b.WriteString(fmt.Sprintf(`<a:p><a:pPr algn="%s"><a:buNone/></a:pPr><a:r><a:rPr lang="zh-CN" sz="%d"`, align, sz))
		if bold {
			b.WriteString(` b="1"`)
		}
		b.WriteString(fmt.Sprintf(`><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:latin typeface="Microsoft YaHei"/><a:ea typeface="Microsoft YaHei"/></a:rPr><a:t>`, color))
		writeEscaped(&b, ln)
		b.WriteString(`</a:t></a:r></a:p>`)
	}
	b.WriteString(`</p:txBody></p:sp>`)
	return b.String()
}

func bulletTextBoxXML(id int, name string, x, y, cx, cy int, items []string, sz int, color, bulletColor string) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf(`<p:sp><p:nvSpPr><p:cNvPr id="%d" name="%s"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr>`, id, xmlAttr(name)))
	b.WriteString(fmt.Sprintf(`<p:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:noFill/></p:spPr>`, x, y, cx, cy))
	b.WriteString(`<p:txBody><a:bodyPr wrap="square"><a:normAutofit/></a:bodyPr><a:lstStyle/>`)
	if len(items) == 0 {
		b.WriteString(`<a:p><a:endParaRPr lang="zh-CN"/></a:p>`)
	}
	for _, item := range items {
		b.WriteString(fmt.Sprintf(`<a:p><a:pPr marL="285750" indent="-285750"><a:spcAft><a:spcPts val="800"/></a:spcAft><a:buClr><a:srgbClr val="%s"/></a:buClr><a:buChar char="▸"/></a:pPr><a:r><a:rPr lang="zh-CN" sz="%d"><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:latin typeface="Microsoft YaHei"/><a:ea typeface="Microsoft YaHei"/></a:rPr><a:t>`, bulletColor, sz, color))
		writeEscaped(&b, item)
		b.WriteString(`</a:t></a:r></a:p>`)
	}
	b.WriteString(`</p:txBody></p:sp>`)
	return b.String()
}

func rectShapeXML(id int, name string, x, y, cx, cy int, fill, border string, borderW int) string {
	return geomShapeXML(id, name, "rect", x, y, cx, cy, fill, border, borderW, "", 0, "")
}

func roundRectShapeXML(id int, name string, x, y, cx, cy int, fill, border string, borderW int) string {
	return geomShapeXML(id, name, "roundRect", x, y, cx, cy, fill, border, borderW, "", 0, "")
}

func ellipseShapeXML(id int, name string, x, y, cx, cy int, fill, label string) string {
	return geomShapeXML(id, name, "ellipse", x, y, cx, cy, fill, "", 0, label, 1300, "FFFFFF")
}

func geomShapeXML(id int, name, prst string, x, y, cx, cy int, fill, border string, borderW int, label string, lblSz int, lblColor string) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf(`<p:sp><p:nvSpPr><p:cNvPr id="%d" name="%s"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr>`, id, xmlAttr(name)))
	b.WriteString(fmt.Sprintf(`<p:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="%s"><a:avLst/></a:prstGeom>`, x, y, cx, cy, prst))
	if fill != "" {
		b.WriteString(`<a:solidFill><a:srgbClr val="` + fill + `"/></a:solidFill>`)
	} else {
		b.WriteString(`<a:noFill/>`)
	}
	if border != "" && borderW > 0 {
		b.WriteString(fmt.Sprintf(`<a:ln w="%d"><a:solidFill><a:srgbClr val="%s"/></a:solidFill></a:ln>`, borderW, border))
	} else {
		b.WriteString(`<a:ln><a:noFill/></a:ln>`)
	}
	b.WriteString(`</p:spPr>`)
	if label != "" {
		b.WriteString(fmt.Sprintf(`<p:txBody><a:bodyPr anchor="ctr"/><a:lstStyle/><a:p><a:pPr algn="ctr"><a:buNone/></a:pPr><a:r><a:rPr lang="zh-CN" sz="%d" b="1"><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:latin typeface="Microsoft YaHei"/><a:ea typeface="Microsoft YaHei"/></a:rPr><a:t>`, lblSz, lblColor))
		writeEscaped(&b, label)
		b.WriteString(`</a:t></a:r></a:p></p:txBody>`)
	}
	b.WriteString(`</p:sp>`)
	return b.String()
}

func pictureShapeXML(id int, relID string, x, y, cx, cy int) string {
	return fmt.Sprintf(`<p:pic><p:nvPicPr><p:cNvPr id="%d" name="Image%d"/><p:cNvPicPr><a:picLocks noChangeAspect="1"/></p:cNvPicPr><p:nvPr/></p:nvPicPr><p:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></p:blipFill><p:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr></p:pic>`,
		id, id, relID, x, y, cx, cy)
}
