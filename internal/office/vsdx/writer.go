package vsdx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"win7harness/internal/office/common"
)

// WriteDiagram builds a single- or multi-page high-standard .vsdx diagram,
// optionally writes an SVG preview alongside it, and validates the OOXML package.
func WriteDiagram(outPath, svgPath string, spec DiagramSpec) (*BuildResult, []LayoutPage, error) {
	outPath = strings.TrimSpace(outPath)
	if outPath == "" {
		return nil, nil, fmt.Errorf("输出路径为空")
	}
	if !strings.EqualFold(filepath.Ext(outPath), ".vsdx") {
		return nil, nil, fmt.Errorf("内置 VSDX 引擎只支持 .vsdx 输出")
	}
	pagesSpec := spec.Pages
	if len(pagesSpec) == 0 {
		if len(spec.Nodes) == 0 {
			return nil, nil, fmt.Errorf("至少需要提供一个节点")
		}
		pagesSpec = []PageSpec{{
			PageName:    spec.PageName,
			DiagramType: spec.DiagramType,
			Direction:   spec.Direction,
			Nodes:       spec.Nodes,
			Edges:       spec.Edges,
			Groups:      spec.Groups,
		}}
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return nil, nil, err
	}

	layouts := make([]LayoutPage, len(pagesSpec))
	totalNodes, totalEdges := 0, 0
	for i, ps := range pagesSpec {
		if strings.TrimSpace(ps.PageName) == "" {
			ps.PageName = fmt.Sprintf("Page-%d", i+1)
		}
		layouts[i] = LayoutPageSpec(ps)
		totalNodes += len(layouts[i].Nodes)
		totalEdges += len(layouts[i].Edges)
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeFile := func(name, body string) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write([]byte(body))
		return err
	}

	baseFiles := []struct{ name, body string }{
		{"[Content_Types].xml", buildVSDXContentTypes(len(layouts))},
		{"_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.microsoft.com/visio/2010/relationships/document" Target="visio/document.xml"/></Relationships>`},
		{"visio/document.xml", vsdxDocumentXML},
		{"visio/_rels/document.xml.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.microsoft.com/visio/2010/relationships/pages" Target="pages/pages.xml"/></Relationships>`},
		{"visio/pages/pages.xml", buildPagesXML(layouts)},
		{"visio/pages/_rels/pages.xml.rels", buildPagesRelsXML(len(layouts))},
	}
	for _, bf := range baseFiles {
		if err := writeFile(bf.name, bf.body); err != nil {
			return nil, nil, err
		}
	}
	for i, lp := range layouts {
		if err := writeFile(fmt.Sprintf("visio/pages/page%d.xml", i+1), buildPageXML(lp)); err != nil {
			return nil, nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, nil, err
	}
	if err := os.WriteFile(outPath, buf.Bytes(), 0o644); err != nil {
		return nil, nil, err
	}

	if strings.TrimSpace(svgPath) != "" && len(layouts) > 0 {
		_ = os.WriteFile(svgPath, []byte(RenderSVG(layouts[0])), 0o644)
	}

	lint := common.LintOOXMLZip(outPath, []string{
		"[Content_Types].xml",
		"visio/document.xml",
		"visio/pages/pages.xml",
		"visio/pages/page1.xml",
	})

	return &BuildResult{
		OutputPath: outPath,
		SVGPath:    svgPath,
		Pages:      len(layouts),
		Nodes:      totalNodes,
		Edges:      totalEdges,
		Lint:       lint,
	}, layouts, nil
}

func buildVSDXContentTypes(pageCount int) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">`)
	b.WriteString(`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>`)
	b.WriteString(`<Default Extension="xml" ContentType="application/xml"/>`)
	b.WriteString(`<Override PartName="/visio/document.xml" ContentType="application/vnd.ms-visio.drawing.main+xml"/>`)
	b.WriteString(`<Override PartName="/visio/pages/pages.xml" ContentType="application/vnd.ms-visio.pages+xml"/>`)
	for i := 1; i <= pageCount; i++ {
		b.WriteString(fmt.Sprintf(`<Override PartName="/visio/pages/page%d.xml" ContentType="application/vnd.ms-visio.page+xml"/>`, i))
	}
	b.WriteString(`</Types>`)
	return b.String()
}

const vsdxDocumentXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<VisioDocument xmlns="http://schemas.microsoft.com/office/visio/2012/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xml:space="preserve">
  <DocumentSettings TopPage="0" DefaultTextStyle="0" DefaultLineStyle="0" DefaultFillStyle="0" DefaultGuideStyle="0">
    <GlueSettings>9</GlueSettings><SnapSettings>65847</SnapSettings><SnapExtensions>34</SnapExtensions>
  </DocumentSettings>
  <Colors/><FaceNames/><StyleSheets><StyleSheet ID="0" NameU="No Style" Name="No Style"><Cell N="EnableLineProps" V="1"/><Cell N="EnableFillProps" V="1"/><Cell N="EnableTextProps" V="1"/><Cell N="HideForApply" V="0"/></StyleSheet></StyleSheets>
  <DocumentSheet NameU="TheDoc" IsCustomNameU="1" Name="TheDoc" IsCustomName="1"/>
</VisioDocument>`

func buildPagesXML(layouts []LayoutPage) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Pages xmlns="http://schemas.microsoft.com/office/visio/2012/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xml:space="preserve">`)
	for i, lp := range layouts {
		b.WriteString(fmt.Sprintf(`<Page ID="%d" NameU="%s" Name="%s" ViewScale="-1" ViewCenterX="%.2f" ViewCenterY="%.2f">`, i, xmlAttr(lp.Name), xmlAttr(lp.Name), lp.PageWidth/2, lp.PageHeight/2))
		b.WriteString(fmt.Sprintf(`<PageSheet LineStyle="0" FillStyle="0" TextStyle="0"><Cell N="PageWidth" V="%.2f"/><Cell N="PageHeight" V="%.2f"/><Cell N="PageScale" V="1"/><Cell N="DrawingScale" V="1"/><Cell N="DrawingSizeType" V="3"/><Cell N="DrawingScaleType" V="0"/></PageSheet>`, lp.PageWidth, lp.PageHeight))
		b.WriteString(fmt.Sprintf(`<Rel r:id="rId%d"/></Page>`, i+1))
	}
	b.WriteString(`</Pages>`)
	return b.String()
}

func buildPagesRelsXML(pageCount int) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	for i := 1; i <= pageCount; i++ {
		b.WriteString(fmt.Sprintf(`<Relationship Id="rId%d" Type="http://schemas.microsoft.com/visio/2010/relationships/page" Target="page%d.xml"/>`, i, i))
	}
	b.WriteString(`</Relationships>`)
	return b.String()
}

func buildPageXML(lp LayoutPage) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><PageContents xmlns="http://schemas.microsoft.com/office/visio/2012/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xml:space="preserve"><Shapes>`)
	for _, g := range lp.Groups {
		b.WriteString(renderGroupShapeXML(g))
	}
	for _, n := range lp.Nodes {
		b.WriteString(renderNodeShapeXML(n))
	}
	for _, e := range lp.Edges {
		b.WriteString(renderConnectorShapeXML(e))
	}
	b.WriteString(`</Shapes>`)
	if len(lp.Edges) > 0 {
		b.WriteString(`<Connects>`)
		for _, e := range lp.Edges {
			b.WriteString(fmt.Sprintf(`<Connect FromSheet="%d" FromCell="BeginX" FromPart="9" ToSheet="%d" ToCell="PinX" ToPart="3"/>`, e.ShapeID, e.FromID))
			b.WriteString(fmt.Sprintf(`<Connect FromSheet="%d" FromCell="EndX" FromPart="12" ToSheet="%d" ToCell="PinX" ToPart="3"/>`, e.ShapeID, e.ToID))
		}
		b.WriteString(`</Connects>`)
	}
	b.WriteString(`</PageContents>`)
	return b.String()
}

func writeEscaped(b *strings.Builder, s string) {
	var buf bytes.Buffer
	if err := xml.EscapeText(&buf, []byte(s)); err != nil {
		b.WriteString(s)
		return
	}
	b.WriteString(buf.String())
}

func xmlAttr(s string) string {
	var b strings.Builder
	writeEscaped(&b, s)
	return b.String()
}
