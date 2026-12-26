package pptx

import (
	"fmt"
	"math"
	"strings"
)

var chartColors = []string{"2563EB", "D97706", "0D9488", "7C3AED", "DC2626", "475569"}

func buildChartXML(cs *ChartSpec, pal themePalette) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<c:chartSpace xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">`)
	b.WriteString(`<c:lang val="zh-CN"/><c:roundedCorners val="0"/><c:chart>`)
	if strings.TrimSpace(cs.Title) != "" {
		b.WriteString(`<c:title><c:tx><c:rich><a:bodyPr/><a:lstStyle/><a:p><a:pPr algn="ctr"/><a:r><a:rPr lang="zh-CN" sz="1400" b="1"><a:solidFill><a:srgbClr val="` + pal.TitleText + `"/></a:solidFill><a:latin typeface="Microsoft YaHei"/><a:ea typeface="Microsoft YaHei"/></a:rPr><a:t>`)
		writeEscaped(&b, cs.Title)
		b.WriteString(`</a:t></a:r></a:p></c:rich></c:tx><c:overlay val="0"/></c:title>`)
	} else {
		b.WriteString(`<c:autoTitleDeleted val="1"/>`)
	}

	b.WriteString(`<c:plotArea><c:layout/>`)
	ct := strings.ToLower(strings.TrimSpace(cs.Type))
	isPie := ct == "pie" || ct == "doughnut"

	switch ct {
	case "line":
		b.WriteString(`<c:lineChart><c:grouping val="standard"/>`)
	case "pie":
		b.WriteString(`<c:pieChart><c:varyColors val="1"/>`)
	case "doughnut":
		b.WriteString(`<c:doughnutChart><c:varyColors val="1"/>`)
	case "bar":
		b.WriteString(`<c:barChart><c:barDir val="bar"/><c:grouping val="clustered"/>`)
	default:
		b.WriteString(`<c:barChart><c:barDir val="col"/><c:grouping val="clustered"/>`)
	}

	for idx, ser := range cs.Series {
		col := chartColors[idx%len(chartColors)]
		b.WriteString(fmt.Sprintf(`<c:ser><c:idx val="%d"/><c:order val="%d"/>`, idx, idx))
		b.WriteString(`<c:tx><c:v>` + xmlAttr(ser.Name) + `</c:v></c:tx>`)
		if !isPie {
			b.WriteString(`<c:spPr><a:solidFill><a:srgbClr val="` + col + `"/></a:solidFill>`)
			if ct == "line" {
				b.WriteString(`<a:ln w="28575"><a:solidFill><a:srgbClr val="` + col + `"/></a:solidFill></a:ln>`)
			}
			b.WriteString(`</c:spPr>`)
		}
		b.WriteString(`<c:cat><c:strLit>`)
		b.WriteString(fmt.Sprintf(`<c:ptCount val="%d"/>`, len(cs.Categories)))
		for ci, cat := range cs.Categories {
			b.WriteString(fmt.Sprintf(`<c:pt idx="%d"><c:v>`, ci))
			writeEscaped(&b, cat)
			b.WriteString(`</c:v></c:pt>`)
		}
		b.WriteString(`</c:strLit></c:cat>`)

		b.WriteString(`<c:val><c:numLit><c:formatCode>General</c:formatCode>`)
		b.WriteString(fmt.Sprintf(`<c:ptCount val="%d"/>`, len(ser.Values)))
		for vi, val := range ser.Values {
			if math.IsNaN(val) || math.IsInf(val, 0) {
				val = 0
			}
			b.WriteString(fmt.Sprintf(`<c:pt idx="%d"><c:v>%g</c:v></c:pt>`, vi, val))
		}
		b.WriteString(`</c:numLit></c:val></c:ser>`)
	}

	if ct == "doughnut" {
		b.WriteString(`<c:holeSize val="55"/>`)
	}
	if !isPie {
		b.WriteString(`<c:axId val="1001"/><c:axId val="1002"/>`)
	}
	switch ct {
	case "line":
		b.WriteString(`</c:lineChart>`)
	case "pie":
		b.WriteString(`</c:pieChart>`)
	case "doughnut":
		b.WriteString(`</c:doughnutChart>`)
	default:
		b.WriteString(`</c:barChart>`)
	}

	if !isPie {
		catPos, valPos := "b", "l"
		if ct == "bar" {
			catPos, valPos = "l", "b"
		}
		b.WriteString(fmt.Sprintf(`<c:catAx><c:axId val="1001"/><c:scaling><c:orientation val="minMax"/></c:scaling><c:delete val="0"/><c:axPos val="%s"/><c:tickLblPos val="nextTo"/><c:txPr><a:bodyPr/><a:lstStyle/><a:p><a:pPr><a:defRPr sz="1000"><a:solidFill><a:srgbClr val="%s"/></a:solidFill></a:defRPr></a:pPr></a:p></c:txPr><c:crossAx val="1002"/></c:catAx>`, catPos, pal.MutedText))
		b.WriteString(fmt.Sprintf(`<c:valAx><c:axId val="1002"/><c:scaling><c:orientation val="minMax"/></c:scaling><c:delete val="0"/><c:axPos val="%s"/><c:majorGridlines><c:spPr><a:ln w="6350"><a:solidFill><a:srgbClr val="%s"/></a:solidFill></a:ln></c:spPr></c:majorGridlines><c:tickLblPos val="nextTo"/><c:txPr><a:bodyPr/><a:lstStyle/><a:p><a:pPr><a:defRPr sz="1000"><a:solidFill><a:srgbClr val="%s"/></a:solidFill></a:defRPr></a:pPr></a:p></c:txPr><c:crossAx val="1001"/><c:crossBetween val="between"/></c:valAx>`, valPos, pal.CardBorder, pal.MutedText))
	}

	b.WriteString(`</c:plotArea>`)
	b.WriteString(fmt.Sprintf(`<c:legend><c:legendPos val="b"/><c:overlay val="0"/><c:txPr><a:bodyPr/><a:lstStyle/><a:p><a:pPr><a:defRPr sz="1000"><a:solidFill><a:srgbClr val="%s"/></a:solidFill></a:defRPr></a:pPr></a:p></c:txPr></c:legend>`, pal.BodyText))
	b.WriteString(`<c:plotVisOnly val="1"/></c:chart></c:chartSpace>`)
	return b.String()
}

func chartGraphicFrameXML(id int, relID string, x, y, cx, cy int) string {
	return fmt.Sprintf(`<p:graphicFrame><p:nvGraphicFramePr><p:cNvPr id="%d" name="Chart%d"/><p:cNvGraphicFramePr/><p:nvPr/></p:nvGraphicFramePr><p:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></p:xfrm><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/chart"><c:chart xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" r:id="%s"/></a:graphicData></a:graphic></p:graphicFrame>`,
		id, id, x, y, cx, cy, relID)
}
