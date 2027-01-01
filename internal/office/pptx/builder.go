package pptx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"win7harness/internal/office/common"
)

// WriteDeck builds a high-standard 16:9 .pptx presentation and validates it.
func WriteDeck(outPath string, deck DeckSpec) (*BuildResult, error) {
	outPath = strings.TrimSpace(outPath)
	if outPath == "" {
		return nil, fmt.Errorf("输出路径为空")
	}
	if !strings.EqualFold(filepath.Ext(outPath), ".pptx") {
		return nil, fmt.Errorf("仅支持 .pptx 输出格式")
	}
	if len(deck.Slides) == 0 {
		if strings.TrimSpace(deck.Title) == "" {
			return nil, fmt.Errorf("至少需要提供一页幻灯片或标题")
		}
		deck.Slides = []SlideSpec{{Layout: "cover", Title: deck.Title, Subtitle: deck.Subtitle}}
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return nil, err
	}

	pal := resolveTheme(deck.Theme)
	var warnings []string
	chartFiles := map[string]string{}
	mediaFiles := map[string][]byte{}
	extSet := map[string]bool{}
	notesFiles := map[int]string{}
	chartSeq := 0
	mediaSeq := 0

	var slideParts []struct {
		idx     int
		xmlBody string
		relsXML string
	}

	for i, s := range deck.Slides {
		sc := &slideRenderContext{
			slideIdx:    i,
			totalSlides: len(deck.Slides),
			deck:        deck,
			pal:         pal,
			nextShapeID: 1,
			warnings:    &warnings,
			chartFiles:  chartFiles,
			mediaFiles:  mediaFiles,
			extSet:      extSet,
			chartSeq:    &chartSeq,
			mediaSeq:    &mediaSeq,
		}
		slideXML := sc.renderSlide(s)
		if strings.TrimSpace(s.Notes) != "" {
			nNum := i + 1
			notesFiles[nNum] = buildNotesSlideXML(s.Notes)
			sc.addRel("http://schemas.openxmlformats.org/officeDocument/2006/relationships/notesSlide", fmt.Sprintf("../notesSlides/notesSlide%d.xml", nNum))
		}
		slideParts = append(slideParts, struct {
			idx     int
			xmlBody string
			relsXML string
		}{
			idx:     i + 1,
			xmlBody: slideXML,
			relsXML: buildSlideRelsXML(sc.rels),
		})
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	writeFile := func(name string, data []byte) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}

	baseFiles := []struct {
		name string
		body string
	}{
		{"[Content_Types].xml", buildContentTypes(len(deck.Slides), chartSeq, notesFiles, extSet)},
		{"_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="ppt/presentation.xml"/></Relationships>`},
		{"ppt/presentation.xml", buildPresentationXML(len(deck.Slides), len(notesFiles) > 0)},
		{"ppt/_rels/presentation.xml.rels", buildPresentationRelsXML(len(deck.Slides), len(notesFiles) > 0)},
		{"ppt/slideMasters/slideMaster1.xml", pptxSlideMaster},
		{"ppt/slideMasters/_rels/slideMaster1.xml.rels", pptxSlideMasterRels},
		{"ppt/slideLayouts/slideLayout1.xml", pptxSlideLayout},
		{"ppt/slideLayouts/_rels/slideLayout1.xml.rels", pptxSlideLayoutRels},
		{"ppt/theme/theme1.xml", buildThemeXML(pal)},
	}
	if len(notesFiles) > 0 {
		baseFiles = append(baseFiles,
			struct{ name, body string }{"ppt/notesMasters/notesMaster1.xml", pptxNotesMaster},
			struct{ name, body string }{"ppt/notesMasters/_rels/notesMaster1.xml.rels", pptxNotesMasterRels},
			struct{ name, body string }{"ppt/theme/theme2.xml", buildThemeXML(pal)},
		)
	}
	for _, bf := range baseFiles {
		if err := writeFile(bf.name, []byte(bf.body)); err != nil {
			return nil, err
		}
	}
	for _, sp := range slideParts {
		if err := writeFile(fmt.Sprintf("ppt/slides/slide%d.xml", sp.idx), []byte(sp.xmlBody)); err != nil {
			return nil, err
		}
		if err := writeFile(fmt.Sprintf("ppt/slides/_rels/slide%d.xml.rels", sp.idx), []byte(sp.relsXML)); err != nil {
			return nil, err
		}
	}

	chartKeys := make([]string, 0, len(chartFiles))
	for k := range chartFiles {
		chartKeys = append(chartKeys, k)
	}
	sort.Strings(chartKeys)
	for _, k := range chartKeys {
		if err := writeFile(k, []byte(chartFiles[k])); err != nil {
			return nil, err
		}
	}

	mediaKeys := make([]string, 0, len(mediaFiles))
	for k := range mediaFiles {
		mediaKeys = append(mediaKeys, k)
	}
	sort.Strings(mediaKeys)
	for _, k := range mediaKeys {
		if err := writeFile(k, mediaFiles[k]); err != nil {
			return nil, err
		}
	}

	noteKeys := make([]int, 0, len(notesFiles))
	for k := range notesFiles {
		noteKeys = append(noteKeys, k)
	}
	sort.Ints(noteKeys)
	for _, nIdx := range noteKeys {
		if err := writeFile(fmt.Sprintf("ppt/notesSlides/notesSlide%d.xml", nIdx), []byte(notesFiles[nIdx])); err != nil {
			return nil, err
		}
		rels := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/notesMaster" Target="../notesMasters/notesMaster1.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="../slides/slide%d.xml"/></Relationships>`, nIdx)
		if err := writeFile(fmt.Sprintf("ppt/notesSlides/_rels/notesSlide%d.xml.rels", nIdx), []byte(rels)); err != nil {
			return nil, err
		}
	}

	if err := zw.Close(); err != nil {
		return nil, err
	}
	if err := os.WriteFile(outPath, buf.Bytes(), 0o644); err != nil {
		return nil, err
	}

	lint := common.LintOOXMLZip(outPath, []string{
		"[Content_Types].xml",
		"ppt/presentation.xml",
		"ppt/slides/slide1.xml",
		"ppt/theme/theme1.xml",
	})
	lint.Warnings = append(lint.Warnings, warnings...)
	lint.Warnings = append(lint.Warnings, common.LintPPTXGeometry(outPath)...)

	return &BuildResult{
		OutputPath: outPath,
		Slides:     len(deck.Slides),
		Charts:     chartSeq,
		Images:     mediaSeq,
		Lint:       lint,
	}, nil
}

func buildContentTypes(slides, charts int, notes map[int]string, exts map[string]bool) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">`)
	b.WriteString(`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/>`)
	if exts["png"] {
		b.WriteString(`<Default Extension="png" ContentType="image/png"/>`)
	}
	if exts["jpg"] {
		b.WriteString(`<Default Extension="jpg" ContentType="image/jpeg"/>`)
	}
	b.WriteString(`<Override PartName="/ppt/presentation.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml"/>`)
	b.WriteString(`<Override PartName="/ppt/slideMasters/slideMaster1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slideMaster+xml"/>`)
	b.WriteString(`<Override PartName="/ppt/slideLayouts/slideLayout1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slideLayout+xml"/>`)
	b.WriteString(`<Override PartName="/ppt/theme/theme1.xml" ContentType="application/vnd.openxmlformats-officedocument.theme+xml"/>`)
	for i := 1; i <= slides; i++ {
		b.WriteString(fmt.Sprintf(`<Override PartName="/ppt/slides/slide%d.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slide+xml"/>`, i))
	}
	for i := 1; i <= charts; i++ {
		b.WriteString(fmt.Sprintf(`<Override PartName="/ppt/charts/chart%d.xml" ContentType="application/vnd.openxmlformats-officedocument.drawingml.chart+xml"/>`, i))
	}
	if len(notes) > 0 {
		b.WriteString(`<Override PartName="/ppt/notesMasters/notesMaster1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.notesMaster+xml"/>`)
		b.WriteString(`<Override PartName="/ppt/theme/theme2.xml" ContentType="application/vnd.openxmlformats-officedocument.theme+xml"/>`)
		noteKeys := make([]int, 0, len(notes))
		for i := range notes {
			noteKeys = append(noteKeys, i)
		}
		sort.Ints(noteKeys)
		for _, i := range noteKeys {
			b.WriteString(fmt.Sprintf(`<Override PartName="/ppt/notesSlides/notesSlide%d.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.notesSlide+xml"/>`, i))
		}
	}
	b.WriteString(`</Types>`)
	return b.String()
}

func buildPresentationXML(slides int, hasNotes bool) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<p:presentation xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">`)
	b.WriteString(`<p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="rId1"/></p:sldMasterIdLst>`)
	if hasNotes {
		b.WriteString(fmt.Sprintf(`<p:notesMasterIdLst><p:notesMasterId r:id="rId%d"/></p:notesMasterIdLst>`, slides+2))
	}
	b.WriteString(`<p:sldIdLst>`)
	for i := 0; i < slides; i++ {
		b.WriteString(fmt.Sprintf(`<p:sldId id="%d" r:id="rId%d"/>`, 256+i, i+2))
	}
	b.WriteString(`</p:sldIdLst><p:sldSz cx="12192000" cy="6858000"/><p:notesSz cx="6858000" cy="9144000"/></p:presentation>`)
	return b.String()
}

func buildPresentationRelsXML(slides int, hasNotes bool) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	b.WriteString(`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideMaster" Target="slideMasters/slideMaster1.xml"/>`)
	for i := 0; i < slides; i++ {
		b.WriteString(fmt.Sprintf(`<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/slide%d.xml"/>`, i+2, i+1))
	}
	if hasNotes {
		b.WriteString(fmt.Sprintf(`<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/notesMaster" Target="notesMasters/notesMaster1.xml"/>`, slides+2))
	}
	b.WriteString(`</Relationships>`)
	return b.String()
}

func buildSlideRelsXML(rels []slideRel) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	b.WriteString(`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideLayout" Target="../slideLayouts/slideLayout1.xml"/>`)
	for _, r := range rels {
		b.WriteString(fmt.Sprintf(`<Relationship Id="%s" Type="%s" Target="%s"/>`, r.id, r.relType, xmlAttr(r.target)))
	}
	b.WriteString(`</Relationships>`)
	return b.String()
}

func buildNotesSlideXML(notes string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><p:notes xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"><p:cSld><p:spTree><p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr>`)
	b.WriteString(`<p:sp><p:nvSpPr><p:cNvPr id="2" name="Slide Image"/><p:cNvSpPr><a:spLocks noGrp="1" noRot="1" noChangeAspect="1"/></p:cNvSpPr><p:nvPr><p:ph type="sldImg"/></p:nvPr></p:nvSpPr><p:spPr/></p:sp>`)
	b.WriteString(`<p:sp><p:nvSpPr><p:cNvPr id="3" name="Notes"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr><p:ph type="body" idx="1"/></p:nvPr></p:nvSpPr><p:spPr/><p:txBody><a:bodyPr/><a:lstStyle/>`)
	lines := strings.Split(strings.ReplaceAll(notes, "\r\n", "\n"), "\n")
	if len(lines) == 0 {
		lines = []string{""}
	}
	for _, ln := range lines {
		b.WriteString(`<a:p>`)
		if ln != "" {
			b.WriteString(`<a:r><a:rPr lang="zh-CN"/><a:t>`)
			writeEscaped(&b, ln)
			b.WriteString(`</a:t></a:r>`)
		}
		b.WriteString(`<a:endParaRPr lang="zh-CN"/></a:p>`)
	}
	b.WriteString(`</p:txBody></p:sp></p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:notes>`)
	return b.String()
}

func buildThemeXML(pal themePalette) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<a:theme xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" name="WIN7Harness Theme"><a:themeElements>
<a:clrScheme name="%s"><a:dk1><a:srgbClr val="%s"/></a:dk1><a:lt1><a:srgbClr val="%s"/></a:lt1><a:dk2><a:srgbClr val="%s"/></a:dk2><a:lt2><a:srgbClr val="%s"/></a:lt2><a:accent1><a:srgbClr val="%s"/></a:accent1><a:accent2><a:srgbClr val="%s"/></a:accent2><a:accent3><a:srgbClr val="0D9488"/></a:accent3><a:accent4><a:srgbClr val="7C3AED"/></a:accent4><a:accent5><a:srgbClr val="16A34A"/></a:accent5><a:accent6><a:srgbClr val="64748B"/></a:accent6><a:hlink><a:srgbClr val="%s"/></a:hlink><a:folHlink><a:srgbClr val="7C3AED"/></a:folHlink></a:clrScheme>
<a:fontScheme name="Office"><a:majorFont><a:latin typeface="Microsoft YaHei"/><a:ea typeface="Microsoft YaHei"/><a:cs typeface=""/></a:majorFont><a:minorFont><a:latin typeface="Microsoft YaHei"/><a:ea typeface="Microsoft YaHei"/><a:cs typeface=""/></a:minorFont></a:fontScheme>
<a:fmtScheme name="Office"><a:fillStyleLst><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:fillStyleLst><a:lnStyleLst><a:ln w="6350"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln><a:ln w="12700"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln><a:ln w="19050"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln></a:lnStyleLst><a:effectStyleLst><a:effectStyle><a:effectLst/></a:effectStyle><a:effectStyle><a:effectLst/></a:effectStyle><a:effectStyle><a:effectLst/></a:effectStyle></a:effectStyleLst><a:bgFillStyleLst><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:bgFillStyleLst></a:fmtScheme>
</a:themeElements><a:objectDefaults/><a:extraClrSchemeLst/></a:theme>`,
		pal.Name, pal.TitleText, pal.CanvasBg, pal.Primary, pal.CardBg, pal.Accent, pal.Accent2, pal.Accent)
}

const pptxSlideMaster = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:sldMaster xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:cSld><p:bg><p:bgRef idx="1001"><a:schemeClr val="bg1"/></p:bgRef></p:bg><p:spTree><p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr></p:spTree></p:cSld>
  <p:clrMap bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2" accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" hlink="hlink" folHlink="folHlink"/>
  <p:sldLayoutIdLst><p:sldLayoutId id="2147483649" r:id="rId1"/></p:sldLayoutIdLst>
  <p:txStyles><p:titleStyle><a:lvl1pPr><a:defRPr/></a:lvl1pPr></p:titleStyle><p:bodyStyle><a:lvl1pPr><a:defRPr/></a:lvl1pPr></p:bodyStyle><p:otherStyle><a:lvl1pPr><a:defRPr/></a:lvl1pPr></p:otherStyle></p:txStyles>
</p:sldMaster>`

const pptxSlideMasterRels = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideLayout" Target="../slideLayouts/slideLayout1.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/theme" Target="../theme/theme1.xml"/></Relationships>`
const pptxSlideLayout = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><p:sldLayout xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" type="blank" preserve="1"><p:cSld name="Blank"><p:spTree><p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr></p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sldLayout>`
const pptxSlideLayoutRels = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideMaster" Target="../slideMasters/slideMaster1.xml"/></Relationships>`
const pptxNotesMaster = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:notesMaster xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:cSld><p:bg><p:bgRef idx="1001"><a:schemeClr val="bg1"/></p:bgRef></p:bg><p:spTree><p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr><p:sp><p:nvSpPr><p:cNvPr id="2" name="Slide Image Placeholder 1"/><p:cNvSpPr><a:spLocks noGrp="1" noRot="1" noChangeAspect="1"/></p:cNvSpPr><p:nvPr><p:ph type="sldImg"/></p:nvPr></p:nvSpPr><p:spPr><a:xfrm><a:off x="685800" y="1143000"/><a:ext cx="5486400" cy="3086100"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr></p:sp><p:sp><p:nvSpPr><p:cNvPr id="3" name="Notes Placeholder 2"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr><p:ph type="body" idx="1"/></p:nvPr></p:nvSpPr><p:spPr><a:xfrm><a:off x="685800" y="4400550"/><a:ext cx="5486400" cy="4114800"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr><p:txBody><a:bodyPr/><a:lstStyle/><a:p><a:endParaRPr lang="zh-CN"/></a:p></p:txBody></p:sp></p:spTree></p:cSld>
  <p:clrMap bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2" accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" hlink="hlink" folHlink="folHlink"/>
  <p:notesStyle><a:lvl1pPr><a:defRPr/></a:lvl1pPr></p:notesStyle>
</p:notesMaster>`
const pptxNotesMasterRels = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/theme" Target="../theme/theme2.xml"/></Relationships>`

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
