package vsdx

import (
	"fmt"
	"math"
	"strings"
)

func renderGroupShapeXML(g LayoutGroup) string {
	w := g.X2 - g.X1
	h := g.Y2 - g.Y1
	pinX := (g.X1 + g.X2) / 2
	pinY := (g.Y1 + g.Y2) / 2
	var b strings.Builder
	b.WriteString(fmt.Sprintf(`<Shape ID="%d" NameU="%s" Name="%s" Type="Shape" LineStyle="0" FillStyle="0" TextStyle="0">`, g.ShapeID, xmlAttr(g.ID), xmlAttr(g.ID)))
	b.WriteString(fmt.Sprintf(`<Cell N="PinX" V="%.4f"/><Cell N="PinY" V="%.4f"/><Cell N="Width" V="%.4f"/><Cell N="Height" V="%.4f"/>`, pinX, pinY, w, h))
	b.WriteString(fmt.Sprintf(`<Cell N="LocPinX" V="%.4f"/><Cell N="LocPinY" V="%.4f"/><Cell N="Angle" V="0"/>`, w/2, h/2))
	b.WriteString(`<Cell N="FillForegnd" V="` + xmlAttr(g.Fill) + `"/><Cell N="LineColor" V="` + xmlAttr(g.Border) + `"/><Cell N="LineWeight" V="0.015"/>`)
	if !g.IsSwimlane {
		b.WriteString(`<Cell N="LinePattern" V="2"/>`)
	}
	b.WriteString(`<Cell N="VerticalAlign" V="0"/>`)
	b.WriteString(`<Section N="Character"><Row IX="0"><Cell N="Size" V="0.14"/><Cell N="Style" V="1"/><Cell N="Color" V="#334155"/></Row></Section>`)
	b.WriteString(`<Section N="Paragraph"><Row IX="0"><Cell N="HorzAlign" V="0"/></Row></Section>`)
	b.WriteString(rectGeometrySection(w, h))
	b.WriteString(`<Text>`)
	writeEscaped(&b, g.Label)
	b.WriteString(`</Text></Shape>`)
	return b.String()
}

func renderNodeShapeXML(n LayoutNode) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf(`<Shape ID="%d" NameU="%s" Name="%s" Type="Shape" LineStyle="0" FillStyle="0" TextStyle="0">`, n.ShapeID, xmlAttr(n.ID), xmlAttr(n.ID)))
	b.WriteString(fmt.Sprintf(`<Cell N="PinX" V="%.4f"/><Cell N="PinY" V="%.4f"/><Cell N="Width" V="%.4f"/><Cell N="Height" V="%.4f"/>`, n.PinX, n.PinY, n.Width, n.Height))
	b.WriteString(fmt.Sprintf(`<Cell N="LocPinX" V="%.4f"/><Cell N="LocPinY" V="%.4f"/><Cell N="Angle" V="0"/>`, n.Width/2, n.Height/2))
	b.WriteString(`<Cell N="FillForegnd" V="` + xmlAttr(n.Fill) + `"/><Cell N="LineColor" V="` + xmlAttr(n.Border) + `"/><Cell N="LineWeight" V="0.02"/>`)
	if n.Shape == "start" || n.Shape == "end" {
		b.WriteString(fmt.Sprintf(`<Cell N="Rounding" V="%.4f"/>`, n.Height/2))
	} else if n.Shape == "process" || n.Shape == "service" || n.Shape == "component" {
		b.WriteString(`<Cell N="Rounding" V="0.06"/>`)
	}
	b.WriteString(`<Section N="Character"><Row IX="0"><Cell N="Size" V="0.14"/><Cell N="Color" V="#1E293B"/></Row></Section>`)
	b.WriteString(`<Section N="Paragraph"><Row IX="0"><Cell N="HorzAlign" V="1"/></Row></Section>`)
	b.WriteString(shapeGeometryXML(n.Shape, n.Width, n.Height))
	b.WriteString(`<Text>`)
	writeEscaped(&b, n.Label)
	b.WriteString(`</Text></Shape>`)
	return b.String()
}

func renderConnectorShapeXML(e LayoutEdge) string {
	if len(e.Waypoints) < 2 {
		return ""
	}
	p0 := e.Waypoints[0]
	pN := e.Waypoints[len(e.Waypoints)-1]

	minX, maxX := p0.X, p0.X
	minY, maxY := p0.Y, p0.Y
	for _, pt := range e.Waypoints[1:] {
		if pt.X < minX {
			minX = pt.X
		}
		if pt.X > maxX {
			maxX = pt.X
		}
		if pt.Y < minY {
			minY = pt.Y
		}
		if pt.Y > maxY {
			maxY = pt.Y
		}
	}
	w := math.Max(maxX-minX, 0.01)
	h := math.Max(maxY-minY, 0.01)
	pinX := (minX + maxX) / 2.0
	pinY := (minY + maxY) / 2.0

	var b strings.Builder
	b.WriteString(fmt.Sprintf(`<Shape ID="%d" NameU="Connector%d" Name="Connector%d" Type="Shape" LineStyle="0" FillStyle="0" TextStyle="0">`, e.ShapeID, e.ShapeID, e.ShapeID))
	b.WriteString(fmt.Sprintf(`<Cell N="PinX" V="%.4f"/><Cell N="PinY" V="%.4f"/><Cell N="Width" V="%.4f"/><Cell N="Height" V="%.4f"/>`, pinX, pinY, w, h))
	b.WriteString(fmt.Sprintf(`<Cell N="LocPinX" V="%.4f"/><Cell N="LocPinY" V="%.4f"/><Cell N="Angle" V="0"/>`, w/2.0, h/2.0))
	b.WriteString(`<Cell N="ObjType" V="2"/>`)
	b.WriteString(fmt.Sprintf(`<Cell N="BeginX" V="%.4f"/><Cell N="BeginY" V="%.4f"/>`, p0.X, p0.Y))
	b.WriteString(fmt.Sprintf(`<Cell N="EndX" V="%.4f"/><Cell N="EndY" V="%.4f"/>`, pN.X, pN.Y))
	b.WriteString(`<Cell N="LineColor" V="#475569"/><Cell N="LineWeight" V="0.016"/><Cell N="EndArrow" V="4"/>`)
	if e.Dashed {
		b.WriteString(`<Cell N="LinePattern" V="2"/>`)
	}
	if strings.TrimSpace(e.Label) != "" {
		b.WriteString(`<Cell N="TextBkgnd" V="#FFFFFF"/>`)
		b.WriteString(`<Section N="Character"><Row IX="0"><Cell N="Size" V="0.12"/><Cell N="Color" V="#334155"/></Row></Section>`)
	}

	// Geometry coordinates are relative to bounding box bottom-left (minX, minY)
	b.WriteString(`<Section N="Geometry" IX="0"><Cell N="NoFill" V="1"/><Cell N="NoLine" V="0"/><Cell N="NoShow" V="0"/>`)
	b.WriteString(fmt.Sprintf(`<Row T="MoveTo" IX="1"><Cell N="X" V="%.4f"/><Cell N="Y" V="%.4f"/></Row>`, p0.X-minX, p0.Y-minY))
	for i := 1; i < len(e.Waypoints); i++ {
		dx := e.Waypoints[i].X - minX
		dy := e.Waypoints[i].Y - minY
		b.WriteString(fmt.Sprintf(`<Row T="LineTo" IX="%d"><Cell N="X" V="%.4f"/><Cell N="Y" V="%.4f"/></Row>`, i+1, dx, dy))
	}
	b.WriteString(`</Section>`)
	if strings.TrimSpace(e.Label) != "" {
		b.WriteString(`<Text>`)
		writeEscaped(&b, e.Label)
		b.WriteString(`</Text>`)
	}
	b.WriteString(`</Shape>`)
	return b.String()
}

func shapeGeometryXML(shape string, w, h float64) string {
	switch strings.ToLower(strings.TrimSpace(shape)) {
	case "decision":
		return fmt.Sprintf(`<Section N="Geometry" IX="0"><Cell N="NoFill" V="0"/><Cell N="NoLine" V="0"/>`+
			`<Row T="MoveTo" IX="1"><Cell N="X" V="%.4f"/><Cell N="Y" V="%.4f"/></Row>`+
			`<Row T="LineTo" IX="2"><Cell N="X" V="%.4f"/><Cell N="Y" V="%.4f"/></Row>`+
			`<Row T="LineTo" IX="3"><Cell N="X" V="%.4f"/><Cell N="Y" V="0"/></Row>`+
			`<Row T="LineTo" IX="4"><Cell N="X" V="0"/><Cell N="Y" V="%.4f"/></Row>`+
			`<Row T="LineTo" IX="5"><Cell N="X" V="%.4f"/><Cell N="Y" V="%.4f"/></Row></Section>`,
			w/2, h, w, h/2, w/2, h/2, w/2, h)
	case "data":
		skew := w * 0.14
		return fmt.Sprintf(`<Section N="Geometry" IX="0"><Cell N="NoFill" V="0"/><Cell N="NoLine" V="0"/>`+
			`<Row T="MoveTo" IX="1"><Cell N="X" V="%.4f"/><Cell N="Y" V="%.4f"/></Row>`+
			`<Row T="LineTo" IX="2"><Cell N="X" V="%.4f"/><Cell N="Y" V="%.4f"/></Row>`+
			`<Row T="LineTo" IX="3"><Cell N="X" V="%.4f"/><Cell N="Y" V="0"/></Row>`+
			`<Row T="LineTo" IX="4"><Cell N="X" V="0"/><Cell N="Y" V="0"/></Row>`+
			`<Row T="LineTo" IX="5"><Cell N="X" V="%.4f"/><Cell N="Y" V="%.4f"/></Row></Section>`,
			skew, h, w, h, w-skew, skew, h)
	case "database":
		capH := h * 0.16
		return fmt.Sprintf(`<Section N="Geometry" IX="0"><Cell N="NoFill" V="0"/><Cell N="NoLine" V="0"/>`+
			`<Row T="MoveTo" IX="1"><Cell N="X" V="0"/><Cell N="Y" V="%.4f"/></Row>`+
			`<Row T="EllipticalArcTo" IX="2"><Cell N="X" V="%.4f"/><Cell N="Y" V="%.4f"/><Cell N="A" V="%.4f"/><Cell N="B" V="%.4f"/><Cell N="C" V="0"/><Cell N="D" V="2"/></Row>`+
			`<Row T="LineTo" IX="3"><Cell N="X" V="%.4f"/><Cell N="Y" V="%.4f"/></Row>`+
			`<Row T="EllipticalArcTo" IX="4"><Cell N="X" V="0"/><Cell N="Y" V="%.4f"/><Cell N="A" V="%.4f"/><Cell N="B" V="0"/><Cell N="C" V="0"/><Cell N="D" V="2"/></Row>`+
			`<Row T="LineTo" IX="5"><Cell N="X" V="0"/><Cell N="Y" V="%.4f"/></Row></Section>`,
			h-capH, w, h-capH, w/2, h, w, capH, capH, w/2, h-capH)
	case "document":
		wave := h * 0.12
		return fmt.Sprintf(`<Section N="Geometry" IX="0"><Cell N="NoFill" V="0"/><Cell N="NoLine" V="0"/>`+
			`<Row T="MoveTo" IX="1"><Cell N="X" V="0"/><Cell N="Y" V="%.4f"/></Row>`+
			`<Row T="LineTo" IX="2"><Cell N="X" V="%.4f"/><Cell N="Y" V="%.4f"/></Row>`+
			`<Row T="LineTo" IX="3"><Cell N="X" V="%.4f"/><Cell N="Y" V="%.4f"/></Row>`+
			`<Row T="LineTo" IX="4"><Cell N="X" V="%.4f"/><Cell N="Y" V="0"/></Row>`+
			`<Row T="LineTo" IX="5"><Cell N="X" V="0"/><Cell N="Y" V="%.4f"/></Row>`+
			`<Row T="LineTo" IX="6"><Cell N="X" V="0"/><Cell N="Y" V="%.4f"/></Row></Section>`,
			h, w, h, w, wave, w/2, wave, h)
	case "note":
		fold := 0.22
		return fmt.Sprintf(`<Section N="Geometry" IX="0"><Cell N="NoFill" V="0"/><Cell N="NoLine" V="0"/>`+
			`<Row T="MoveTo" IX="1"><Cell N="X" V="0"/><Cell N="Y" V="%.4f"/></Row>`+
			`<Row T="LineTo" IX="2"><Cell N="X" V="%.4f"/><Cell N="Y" V="%.4f"/></Row>`+
			`<Row T="LineTo" IX="3"><Cell N="X" V="%.4f"/><Cell N="Y" V="%.4f"/></Row>`+
			`<Row T="LineTo" IX="4"><Cell N="X" V="%.4f"/><Cell N="Y" V="0"/></Row>`+
			`<Row T="LineTo" IX="5"><Cell N="X" V="0"/><Cell N="Y" V="0"/></Row>`+
			`<Row T="LineTo" IX="6"><Cell N="X" V="0"/><Cell N="Y" V="%.4f"/></Row></Section>`,
			h, w-fold, h, w, h-fold, w, h)
	default:
		// start, end, process, service, component
		return rectGeometrySection(w, h)
	}
}

func rectGeometrySection(w, h float64) string {
	return fmt.Sprintf(`<Section N="Geometry" IX="0"><Cell N="NoFill" V="0"/><Cell N="NoLine" V="0"/><Cell N="NoShow" V="0"/>`+
		`<Row T="MoveTo" IX="1"><Cell N="X" V="0"/><Cell N="Y" V="0"/></Row>`+
		`<Row T="LineTo" IX="2"><Cell N="X" V="%.4f"/><Cell N="Y" V="0"/></Row>`+
		`<Row T="LineTo" IX="3"><Cell N="X" V="%.4f"/><Cell N="Y" V="%.4f"/></Row>`+
		`<Row T="LineTo" IX="4"><Cell N="X" V="0"/><Cell N="Y" V="%.4f"/></Row>`+
		`<Row T="LineTo" IX="5"><Cell N="X" V="0"/><Cell N="Y" V="0"/></Row></Section>`,
		w, w, h, h)
}
