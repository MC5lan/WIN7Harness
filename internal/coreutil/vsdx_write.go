package coreutil

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// VSDXNode / VSDXEdge 是纯 Go 生成基础 Visio 图纸的输入。
type VSDXNode struct {
	ID    string
	Label string
	X     float64 // 英寸
	Y     float64
	W     float64
	H     float64
	Color string
}

type VSDXEdge struct {
	From string
	To   string
}

// WriteVSDX 生成最小可用的 .vsdx（节点 + 连接），不依赖 Visio/COM。
// 复杂泳道/母版样式仍建议用本机 Visio。
func WriteVSDX(path, pageName string, nodes []VSDXNode, edges []VSDXEdge) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("输出路径为空")
	}
	if !strings.EqualFold(filepath.Ext(path), ".vsdx") {
		return fmt.Errorf("内置 VSDX 引擎只支持 .vsdx 输出")
	}
	if len(nodes) == 0 {
		return fmt.Errorf("至少需要一个节点")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if strings.TrimSpace(pageName) == "" {
		pageName = "Page-1"
	}
	idToShape := map[string]int{}
	for i := range nodes {
		idToShape[nodes[i].ID] = i + 1
	}

	files := []struct{ name, body string }{
		{"[Content_Types].xml", vsdxContentTypes},
		{"_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.microsoft.com/visio/2010/relationships/document" Target="visio/document.xml"/></Relationships>`},
		{"visio/document.xml", vsdxDocumentXML},
		{"visio/_rels/document.xml.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.microsoft.com/visio/2010/relationships/pages" Target="pages/pages.xml"/></Relationships>`},
		{"visio/pages/pages.xml", vsdxPagesXML(pageName)},
		{"visio/pages/_rels/pages.xml.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.microsoft.com/visio/2010/relationships/page" Target="page1.xml"/></Relationships>`},
		{"visio/pages/page1.xml", buildVSDXPage(nodes, edges, idToShape)},
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		w, err := zw.Create(f.name)
		if err != nil {
			return err
		}
		if _, err := w.Write([]byte(f.body)); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

const vsdxContentTypes = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/visio/document.xml" ContentType="application/vnd.ms-visio.drawing.main+xml"/>
  <Override PartName="/visio/pages/pages.xml" ContentType="application/vnd.ms-visio.pages+xml"/>
  <Override PartName="/visio/pages/page1.xml" ContentType="application/vnd.ms-visio.page+xml"/>
</Types>`

const vsdxDocumentXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<VisioDocument xmlns="http://schemas.microsoft.com/office/visio/2012/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xml:space="preserve">
  <DocumentSettings TopPage="0" DefaultTextStyle="0" DefaultLineStyle="0" DefaultFillStyle="0" DefaultGuideStyle="0">
    <GlueSettings>9</GlueSettings><SnapSettings>65847</SnapSettings><SnapExtensions>34</SnapExtensions>
  </DocumentSettings>
  <Colors/><FaceNames/><StyleSheets/>
  <DocumentSheet NameU="TheDoc" IsCustomNameU="1" Name="TheDoc" IsCustomName="1"/>
</VisioDocument>`

func vsdxPagesXML(pageName string) string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Pages xmlns="http://schemas.microsoft.com/office/visio/2012/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xml:space="preserve">
  <Page ID="0" NameU="` + xmlAttr(pageName) + `" Name="` + xmlAttr(pageName) + `" ViewScale="-1" ViewCenterX="4.25" ViewCenterY="5.5">
    <PageSheet LineStyle="0" FillStyle="0" TextStyle="0">
      <Cell N="PageWidth" V="8.5"/><Cell N="PageHeight" V="11"/>
      <Cell N="PageScale" V="1"/><Cell N="DrawingScale" V="1"/>
      <Cell N="DrawingSizeType" V="3"/><Cell N="DrawingScaleType" V="0"/>
    </PageSheet>
    <Rel r:id="rId1"/>
  </Page>
</Pages>`
}

func buildVSDXPage(nodes []VSDXNode, edges []VSDXEdge, idToShape map[string]int) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<PageContents xmlns="http://schemas.microsoft.com/office/visio/2012/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xml:space="preserve"><Shapes>`)
	for i, n := range nodes {
		w, h := n.W, n.H
		if w <= 0 {
			w = 1.5
		}
		if h <= 0 {
			h = 0.6
		}
		fill := n.Color
		if strings.TrimSpace(fill) == "" {
			fill = "#EAF2FF"
		}
		b.WriteString(fmt.Sprintf(`<Shape ID="%d" Type="Shape" LineStyle="0" FillStyle="0" TextStyle="0">`, i+1))
		b.WriteString(fmt.Sprintf(`<Cell N="PinX" V="%.4f"/><Cell N="PinY" V="%.4f"/><Cell N="Width" V="%.4f"/><Cell N="Height" V="%.4f"/>`, n.X, n.Y, w, h))
		b.WriteString(fmt.Sprintf(`<Cell N="LocPinX" V="%.4f"/><Cell N="LocPinY" V="%.4f"/><Cell N="Angle" V="0"/>`, w/2, h/2))
		b.WriteString(`<Cell N="FillForegnd" V="` + xmlAttr(fill) + `"/><Cell N="LineColor" V="#4472C4"/><Cell N="LineWeight" V="0.02"/>`)
		b.WriteString(`<Section N="Character"><Row IX="0"><Cell N="Size" V="0.16"/><Cell N="Color" V="#1F2937"/></Row></Section>`)
		b.WriteString(`<Text>`)
		writeEscaped(&b, n.Label)
		b.WriteString(`</Text></Shape>`)
	}
	b.WriteString(`</Shapes>`)
	if len(edges) > 0 {
		b.WriteString(`<Connects>`)
		for _, e := range edges {
			from, ok1 := idToShape[e.From]
			to, ok2 := idToShape[e.To]
			if !ok1 || !ok2 {
				continue
			}
			b.WriteString(fmt.Sprintf(`<Connect FromSheet="%d" FromCell="PinX" ToSheet="%d" ToCell="PinX"/>`, from, to))
		}
		b.WriteString(`</Connects>`)
	}
	b.WriteString(`</PageContents>`)
	return b.String()
}
