package docx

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

const (
	a4WidthTwips  = 11906
	a4HeightTwips = 16838
)

type mediaAsset struct {
	zipPath  string
	data     []byte
	ext      string
	widthPx  int
	heightPx int
	relID    string
	docPrID  int
}

type relEntry struct {
	id         string
	relType    string
	target     string
	targetMode string
}

type relCollector struct {
	nextID int
	rels   []relEntry
	media  []mediaAsset
	extSet map[string]bool
}

func newRelCollector() *relCollector {
	return &relCollector{
		nextID: 1,
		extSet: map[string]bool{},
		rels: []relEntry{
			{id: "rId1", relType: "http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles", target: "styles.xml"},
			{id: "rId2", relType: "http://schemas.openxmlformats.org/officeDocument/2006/relationships/numbering", target: "numbering.xml"},
			{id: "rId3", relType: "http://schemas.openxmlformats.org/officeDocument/2006/relationships/settings", target: "settings.xml"},
			{id: "rId4", relType: "http://schemas.openxmlformats.org/officeDocument/2006/relationships/header", target: "header1.xml"},
			{id: "rId5", relType: "http://schemas.openxmlformats.org/officeDocument/2006/relationships/footer", target: "footer1.xml"},
		},
	}
}

func (rc *relCollector) nextRelID() string {
	rc.nextID++
	return fmt.Sprintf("rId%d", rc.nextID+5)
}

func (rc *relCollector) addHyperlink(url string) string {
	id := rc.nextRelID()
	rc.rels = append(rc.rels, relEntry{
		id:         id,
		relType:    "http://schemas.openxmlformats.org/officeDocument/2006/relationships/hyperlink",
		target:     url,
		targetMode: "External",
	})
	return id
}

func (rc *relCollector) addImage(imgPath string) (*mediaAsset, error) {
	ext, w, h, data, err := common.ValidateImageFile(imgPath)
	if err != nil {
		return nil, err
	}
	id := rc.nextRelID()
	name := fmt.Sprintf("media/image%d.%s", len(rc.media)+1, ext)
	rc.extSet[ext] = true
	rc.rels = append(rc.rels, relEntry{
		id:      id,
		relType: "http://schemas.openxmlformats.org/officeDocument/2006/relationships/image",
		target:  name,
	})
	asset := mediaAsset{
		zipPath:  "word/" + name,
		data:     data,
		ext:      ext,
		widthPx:  w,
		heightPx: h,
		relID:    id,
		docPrID:  len(rc.media) + 10,
	}
	rc.media = append(rc.media, asset)
	return &asset, nil
}

// WriteDocument builds a high-standard .docx document and validates it.
func WriteDocument(outPath string, spec DocumentSpec) (*BuildResult, error) {
	outPath = strings.TrimSpace(outPath)
	if outPath == "" {
		return nil, fmt.Errorf("输出路径为空")
	}
	if !strings.EqualFold(filepath.Ext(outPath), ".docx") {
		return nil, fmt.Errorf("仅支持 .docx 输出格式")
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return nil, err
	}

	t := resolveTheme(spec.Theme)
	rc := newRelCollector()
	stats := &BuildResult{OutputPath: outPath}

	docXML, err := buildDocXML(t, spec, rc, stats)
	if err != nil {
		return nil, err
	}

	showPageNum := true
	if spec.ShowPageNumbers != nil {
		showPageNum = *spec.ShowPageNumbers
	}
	headerTxt := strings.TrimSpace(spec.HeaderText)
	if headerTxt == "" && t.Name != "gov_gb9704" {
		headerTxt = strings.TrimSpace(spec.Title)
	}

	files := []struct {
		name string
		data []byte
	}{
		{"[Content_Types].xml", []byte(buildContentTypes(rc.extSet))},
		{"_rels/.rels", []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`)},
		{"word/document.xml", []byte(docXML)},
		{"word/_rels/document.xml.rels", []byte(buildDocRelsXML(rc.rels))},
		{"word/styles.xml", []byte(buildStylesXML(t))},
		{"word/numbering.xml", []byte(buildNumberingXML())},
		{"word/settings.xml", []byte(buildSettingsXML(spec.TOC))},
		{"word/header1.xml", []byte(buildHeaderXML(t, headerTxt))},
		{"word/footer1.xml", []byte(buildFooterXML(t, strings.TrimSpace(spec.FooterText), showPageNum))},
	}
	for _, m := range rc.media {
		files = append(files, struct {
			name string
			data []byte
		}{m.zipPath, m.data})
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		w, err := zw.Create(f.name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(f.data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	if err := os.WriteFile(outPath, buf.Bytes(), 0o644); err != nil {
		return nil, err
	}

	stats.Lint = common.LintOOXMLZip(outPath, []string{
		"[Content_Types].xml",
		"word/document.xml",
		"word/styles.xml",
	})
	return stats, nil
}

func buildDocXML(t themeConfig, spec DocumentSpec, rc *relCollector, stats *BuildResult) (string, error) {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture">`)
	b.WriteString(`<w:body>`)

	hasCover := spec.Cover != nil && (strings.TrimSpace(spec.Cover.Title) != "" || strings.TrimSpace(spec.Cover.Issuer) != "")
	availW := a4WidthTwips - t.MarginLeft - t.MarginRight

	// 1. Cover or Title Header
	if hasCover {
		if t.GovRedLine && strings.TrimSpace(spec.Cover.Issuer) != "" {
			writeGovRedHead(&b, t, spec.Cover)
		} else {
			writeCoverPage(&b, t, spec.Cover, availW, rc, stats)
		}
	} else {
		if strings.TrimSpace(spec.Title) != "" {
			writeTitleBanner(&b, t, strings.TrimSpace(spec.Title), strings.TrimSpace(spec.Subtitle))
			stats.Paragraphs++
		}
	}

	// 2. Optional TOC field
	if spec.TOC {
		writeTOCBlock(&b, t)
	}

	// 3. Body blocks
	imgSeq := 0
	landscape := false
	for _, blk := range spec.Blocks {
		curAvail := availW
		if landscape {
			curAvail = a4HeightTwips - t.MarginTop - t.MarginBottom
		}
		switch strings.ToLower(strings.TrimSpace(blk.Type)) {
		case "heading":
			lv := blk.Level
			if lv < 1 {
				lv = 1
			}
			if lv > 4 {
				lv = 4
			}
			writeHeading(&b, t, lv, blk.Text)
			stats.Paragraphs++
		case "paragraph", "":
			writeInlineParagraph(&b, t, blk.Text, "", t.BodySizeHalf, rc, 120)
			stats.Paragraphs++
		case "callout":
			writeCalloutBox(&b, t, blk, curAvail, rc)
			stats.Paragraphs++
		case "code":
			writeCodeBlock(&b, t, blk.Text, blk.Language)
			stats.Paragraphs++
		case "bullet":
			for idx, item := range blk.Items {
				ilvl := 0
				if idx < len(blk.ItemLevels) && blk.ItemLevels[idx] > 0 {
					ilvl = blk.ItemLevels[idx]
					if ilvl > 2 {
						ilvl = 2
					}
				}
				writeListParagraph(&b, t, 1, ilvl, item, rc)
				stats.Paragraphs++
			}
		case "numbered":
			for idx, item := range blk.Items {
				ilvl := 0
				if idx < len(blk.ItemLevels) && blk.ItemLevels[idx] > 0 {
					ilvl = blk.ItemLevels[idx]
					if ilvl > 2 {
						ilvl = 2
					}
				}
				writeListParagraph(&b, t, 2, ilvl, item, rc)
				stats.Paragraphs++
			}
		case "table":
			writeTableBlock(&b, t, blk, curAvail, rc)
			stats.Tables++
		case "image":
			imgSeq++
			if err := writeImageBlock(&b, t, blk, curAvail, imgSeq, rc); err != nil {
				writeCalloutBox(&b, t, BlockSpec{
					Tone:  "warn",
					Title: "图片未嵌入",
					Text:  fmt.Sprintf("%s（%v）", blk.Path, err),
				}, curAvail, rc)
			} else {
				stats.Images++
			}
		case "page_break":
			b.WriteString(`<w:p><w:r><w:br w:type="page"/></w:r></w:p>`)
		case "section_break":
			writeSectionBreakPara(&b, t, landscape, hasCover)
			landscape = strings.EqualFold(strings.TrimSpace(blk.Orientation), "landscape")
		case "divider":
			b.WriteString(fmt.Sprintf(`<w:p><w:pPr><w:pBdr><w:bottom w:val="single" w:sz="6" w:space="4" w:color="%s"/></w:pBdr><w:spacing w:before="80" w:after="120"/></w:pPr></w:p>`, t.TableBorder))
		default:
			if strings.TrimSpace(blk.Text) != "" {
				writeInlineParagraph(&b, t, blk.Text, "", t.BodySizeHalf, rc, 120)
				stats.Paragraphs++
			}
		}
	}

	writeSectPr(&b, t, landscape, hasCover)
	b.WriteString(`</w:body></w:document>`)
	return b.String(), nil
}

func writeCoverPage(b *strings.Builder, t themeConfig, c *CoverSpec, availW int, rc *relCollector, stats *BuildResult) {
	if strings.TrimSpace(c.Classification) != "" {
		writeSimplePara(b, t, c.Classification, "right", true, t.MutedColor, 20)
	}
	if strings.TrimSpace(c.LogoPath) != "" {
		if asset, err := rc.addImage(c.LogoPath); err == nil {
			writeRawImagePara(b, asset, availW, 35, "left")
			stats.Images++
		}
	}
	b.WriteString(`<w:p><w:pPr><w:spacing w:before="1400" w:after="200"/></w:pPr></w:p>`)
	// Top accent bar
	b.WriteString(fmt.Sprintf(`<w:p><w:pPr><w:pBdr><w:bottom w:val="single" w:sz="24" w:space="8" w:color="%s"/></w:pBdr><w:spacing w:after="240"/></w:pPr></w:p>`, t.AccentColor))
	writeSimplePara(b, t, c.Title, "left", true, t.PrimaryColor, 52)
	if strings.TrimSpace(c.Subtitle) != "" {
		writeSimplePara(b, t, c.Subtitle, "left", false, t.MutedColor, 28)
	}
	b.WriteString(`<w:p><w:pPr><w:spacing w:before="2200" w:after="120"/></w:pPr></w:p>`)
	metaLines := []string{}
	if strings.TrimSpace(c.Department) != "" {
		metaLines = append(metaLines, "编制部门："+c.Department)
	}
	if strings.TrimSpace(c.Author) != "" {
		metaLines = append(metaLines, "撰稿人："+c.Author)
	}
	if strings.TrimSpace(c.Date) != "" {
		metaLines = append(metaLines, "日期："+c.Date)
	}
	for _, ml := range metaLines {
		writeSimplePara(b, t, ml, "left", false, t.MutedColor, 22)
	}
	b.WriteString(`<w:p><w:r><w:br w:type="page"/></w:r></w:p>`)
}

func writeGovRedHead(b *strings.Builder, t themeConfig, c *CoverSpec) {
	if strings.TrimSpace(c.Issuer) != "" {
		b.WriteString(`<w:p><w:pPr><w:spacing w:before="120" w:after="120"/><w:jc w:val="center"/></w:pPr><w:r><w:rPr>`)
		b.WriteString(`<w:rFonts w:ascii="SimSun" w:eastAsia="SimSun" w:hAnsi="SimSun"/><w:b/><w:color w:val="C00000"/><w:sz w:val="64"/><w:szCs w:val="64"/></w:rPr><w:t>`)
		writeEscaped(b, c.Issuer)
		b.WriteString(`</w:t></w:r></w:p>`)
	}
	if strings.TrimSpace(c.DocNo) != "" {
		writeSimplePara(b, t, c.DocNo, "center", false, "1F2937", 32)
	}
	b.WriteString(`<w:p><w:pPr><w:pBdr><w:bottom w:val="single" w:sz="18" w:space="4" w:color="C00000"/></w:pBdr><w:spacing w:after="240"/></w:pPr></w:p>`)
	if strings.TrimSpace(c.Title) != "" {
		b.WriteString(`<w:p><w:pPr><w:spacing w:before="120" w:after="200"/><w:jc w:val="center"/></w:pPr><w:r><w:rPr>`)
		b.WriteString(`<w:rFonts w:ascii="SimSun" w:eastAsia="FZXiaoBiaoSong-B05S" w:hAnsi="SimSun"/><w:b/><w:color w:val="111827"/><w:sz w:val="44"/><w:szCs w:val="44"/></w:rPr><w:t>`)
		writeEscaped(b, c.Title)
		b.WriteString(`</w:t></w:r></w:p>`)
	}
}

func writeTitleBanner(b *strings.Builder, t themeConfig, title, subtitle string) {
	b.WriteString(`<w:p><w:pPr><w:spacing w:before="60" w:after="100"/><w:jc w:val="left"/></w:pPr><w:r><w:rPr>`)
	b.WriteString(fmt.Sprintf(`<w:rFonts w:ascii="%s" w:eastAsia="%s" w:hAnsi="%s"/>`, t.HeadingFont, t.HeadingFont, t.HeadingFont))
	b.WriteString(fmt.Sprintf(`<w:b/><w:color w:val="%s"/><w:sz w:val="44"/><w:szCs w:val="44"/></w:rPr><w:t>`, t.PrimaryColor))
	writeEscaped(b, title)
	b.WriteString(`</w:t></w:r></w:p>`)
	if subtitle != "" {
		writeSimplePara(b, t, subtitle, "left", false, t.MutedColor, 24)
	}
	b.WriteString(fmt.Sprintf(`<w:p><w:pPr><w:pBdr><w:bottom w:val="single" w:sz="12" w:space="4" w:color="%s"/></w:pBdr><w:spacing w:after="180"/></w:pPr></w:p>`, t.AccentColor))
}

func writeTOCBlock(b *strings.Builder, t themeConfig) {
	writeSimplePara(b, t, "目  录", "left", true, t.PrimaryColor, 30)
	b.WriteString(`<w:p><w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText xml:space="preserve"> TOC \o "1-3" \h \z \u </w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:rPr><w:color w:val="64748B"/></w:rPr><w:t>（在 Word 中右键“更新域”或导出 PDF 时自动生成页码目录）</w:t></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>`)
	b.WriteString(`<w:p><w:r><w:br w:type="page"/></w:r></w:p>`)
}

func writeHeading(b *strings.Builder, t themeConfig, level int, text string) {
	b.WriteString(fmt.Sprintf(`<w:p><w:pPr><w:pStyle w:val="Heading%d"/>`, level))
	if level == 1 && t.H1Bar {
		b.WriteString(fmt.Sprintf(`<w:pBdr><w:left w:val="single" w:sz="24" w:space="8" w:color="%s"/></w:pBdr>`, t.AccentColor))
	}
	b.WriteString(`</w:pPr><w:r><w:t xml:space="preserve">`)
	writeEscaped(b, text)
	b.WriteString(`</w:t></w:r></w:p>`)
}

func writeInlineParagraph(b *strings.Builder, t themeConfig, text, align string, sizeHalf int, rc *relCollector, afterTwips int) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if len(lines) == 0 {
		lines = []string{""}
	}
	for _, ln := range lines {
		b.WriteString(`<w:p><w:pPr>`)
		b.WriteString(fmt.Sprintf(`<w:spacing w:after="%d"/>`, afterTwips))
		if align != "" {
			b.WriteString(`<w:jc w:val="` + align + `"/>`)
		}
		b.WriteString(`</w:pPr>`)
		writeInlineSpans(b, t, ln, sizeHalf, rc)
		b.WriteString(`</w:p>`)
	}
}

func writeInlineSpans(b *strings.Builder, t themeConfig, text string, sizeHalf int, rc *relCollector) {
	spans := ParseInlineRichText(text)
	for _, sp := range spans {
		if sp.Link != "" && rc != nil {
			rid := rc.addHyperlink(sp.Link)
			b.WriteString(fmt.Sprintf(`<w:hyperlink r:id="%s"><w:r><w:rPr><w:rFonts w:ascii="%s" w:eastAsia="%s" w:hAnsi="%s"/><w:color w:val="%s"/><w:sz w:val="%d"/><w:szCs w:val="%d"/><w:u w:val="single"/></w:rPr><w:t xml:space="preserve">`, rid, t.BodyFont, t.BodyFont, t.BodyFont, t.AccentColor, sizeHalf, sizeHalf))
			writeEscaped(b, sp.Text)
			b.WriteString(`</w:t></w:r></w:hyperlink>`)
			continue
		}
		b.WriteString(`<w:r><w:rPr>`)
		font := t.BodyFont
		sz := sizeHalf
		if sp.Code {
			font = t.CodeFont
			if sz > 18 {
				sz -= 2
			}
		}
		b.WriteString(fmt.Sprintf(`<w:rFonts w:ascii="%s" w:eastAsia="%s" w:hAnsi="%s"/>`, font, font, font))
		if sp.Bold {
			b.WriteString(`<w:b/>`)
		}
		if sp.Italic {
			b.WriteString(`<w:i/>`)
		}
		if sp.Strike {
			b.WriteString(`<w:strike/>`)
		}
		if sp.Code {
			b.WriteString(`<w:color w:val="0F172A"/>`)
		}
		b.WriteString(fmt.Sprintf(`<w:sz w:val="%d"/><w:szCs w:val="%d"/>`, sz, sz))
		if sp.Code {
			b.WriteString(fmt.Sprintf(`<w:shd w:val="clear" w:color="auto" w:fill="%s"/>`, t.CodeBg))
		}
		b.WriteString(`</w:rPr><w:t xml:space="preserve">`)
		writeEscaped(b, sp.Text)
		b.WriteString(`</w:t></w:r>`)
	}
}

func writeListParagraph(b *strings.Builder, t themeConfig, numID, ilvl int, text string, rc *relCollector) {
	b.WriteString(fmt.Sprintf(`<w:p><w:pPr><w:numPr><w:ilvl w:val="%d"/><w:numId w:val="%d"/></w:numPr><w:spacing w:after="60"/></w:pPr>`, ilvl, numID))
	writeInlineSpans(b, t, text, t.BodySizeHalf, rc)
	b.WriteString(`</w:p>`)
}

func writeCalloutBox(b *strings.Builder, t themeConfig, blk BlockSpec, availW int, rc *relCollector) {
	barColor, bgColor := t.AccentColor, t.CalloutBg
	switch strings.ToLower(strings.TrimSpace(blk.Tone)) {
	case "warn", "warning":
		barColor, bgColor = "D97706", "FEF3C7"
	case "tip":
		barColor, bgColor = "16A34A", "F0FDF4"
	case "summary":
		barColor, bgColor = t.PrimaryColor, t.CalloutBg
	}
	b.WriteString(fmt.Sprintf(`<w:tbl><w:tblPr><w:tblW w:w="%d" w:type="dxa"/><w:tblBorders>`, availW))
	b.WriteString(`<w:top w:val="none"/>`)
	b.WriteString(fmt.Sprintf(`<w:left w:val="single" w:sz="24" w:space="0" w:color="%s"/>`, barColor))
	b.WriteString(`<w:bottom w:val="none"/><w:right w:val="none"/><w:insideH w:val="none"/><w:insideV w:val="none"/>`)
	b.WriteString(`</w:tblBorders><w:tblCellMar><w:top w:w="120" w:type="dxa"/><w:left w:w="180" w:type="dxa"/><w:bottom w:w="120" w:type="dxa"/><w:right w:w="160" w:type="dxa"/></w:tblCellMar></w:tblPr>`)
	b.WriteString(fmt.Sprintf(`<w:tblGrid><w:gridCol w:w="%d"/></w:tblGrid><w:tr><w:trPr><w:cantSplit/></w:trPr><w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/><w:shd w:val="clear" w:color="auto" w:fill="%s"/></w:tcPr>`, availW, availW, bgColor))
	if strings.TrimSpace(blk.Title) != "" {
		writeSimplePara(b, t, blk.Title, "left", true, barColor, t.BodySizeHalf)
	}
	writeInlineParagraph(b, t, blk.Text, "left", t.BodySizeHalf-1, rc, 40)
	b.WriteString(`</w:tc></w:tr></w:tbl><w:p><w:pPr><w:spacing w:after="100"/></w:pPr></w:p>`)
}

func writeCodeBlock(b *strings.Builder, t themeConfig, text, _ string) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for _, ln := range lines {
		b.WriteString(fmt.Sprintf(`<w:p><w:pPr><w:pBdr><w:left w:val="single" w:sz="12" w:space="8" w:color="%s"/></w:pBdr><w:shd w:val="clear" w:color="auto" w:fill="%s"/><w:spacing w:before="20" w:after="20" w:line="240" w:lineRule="auto"/></w:pPr>`, t.TableBorder, t.CodeBg))
		b.WriteString(fmt.Sprintf(`<w:r><w:rPr><w:rFonts w:ascii="%s" w:eastAsia="%s" w:hAnsi="%s"/><w:sz w:val="18"/><w:szCs w:val="18"/></w:rPr><w:t xml:space="preserve">`, t.CodeFont, t.CodeFont, t.CodeFont))
		writeEscaped(b, ln)
		b.WriteString(`</w:t></w:r></w:p>`)
	}
}

func writeImageBlock(b *strings.Builder, t themeConfig, blk BlockSpec, availW, seq int, rc *relCollector) error {
	asset, err := rc.addImage(blk.Path)
	if err != nil {
		return err
	}
	pct := blk.WidthPct
	if pct <= 0 || pct > 100 {
		pct = 82
	}
	writeRawImagePara(b, asset, availW, pct, "center")
	if strings.TrimSpace(blk.Caption) != "" {
		writeSimplePara(b, t, fmt.Sprintf("图 %d：%s", seq, strings.TrimSpace(blk.Caption)), "center", false, t.MutedColor, 18)
	}
	return nil
}

func writeRawImagePara(b *strings.Builder, asset *mediaAsset, availTwips, widthPct int, align string) {
	// 1 twip = 635 EMU
	targetTwips := availTwips * widthPct / 100
	cx := int64(targetTwips) * 635
	cy := cx * int64(asset.heightPx) / int64(asset.widthPx)
	docPrID := asset.docPrID
	b.WriteString(fmt.Sprintf(`<w:p><w:pPr><w:jc w:val="%s"/><w:spacing w:before="120" w:after="60"/></w:pPr><w:r><w:drawing><wp:inline distT="0" distB="0" distL="0" distR="0"><wp:extent cx="%d" cy="%d"/><wp:docPr id="%d" name="Image%d"/><a:graphic xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:nvPicPr><pic:cNvPr id="%d" name="img"/><pic:cNvPicPr/></pic:nvPicPr><pic:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill><pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p>`,
		align, cx, cy, docPrID, docPrID, docPrID, asset.relID, cx, cy))
}

func writeSectionBreakPara(b *strings.Builder, t themeConfig, landscape, titlePg bool) {
	b.WriteString(`<w:p><w:pPr>`)
	writeSectPr(b, t, landscape, titlePg)
	b.WriteString(`</w:pPr></w:p>`)
}

func writeSectPr(b *strings.Builder, t themeConfig, landscape, titlePg bool) {
	w, h := a4WidthTwips, a4HeightTwips
	orientAttr := ""
	if landscape {
		w, h = a4HeightTwips, a4WidthTwips
		orientAttr = ` w:orient="landscape"`
	}
	b.WriteString(`<w:sectPr>`)
	b.WriteString(`<w:headerReference w:type="default" r:id="rId4"/>`)
	b.WriteString(`<w:footerReference w:type="default" r:id="rId5"/>`)
	b.WriteString(fmt.Sprintf(`<w:pgSz w:w="%d" w:h="%d"%s/>`, w, h, orientAttr))
	b.WriteString(fmt.Sprintf(`<w:pgMar w:top="%d" w:right="%d" w:bottom="%d" w:left="%d" w:header="720" w:footer="720"/>`, t.MarginTop, t.MarginRight, t.MarginBottom, t.MarginLeft))
	if titlePg {
		b.WriteString(`<w:titlePg/>`)
	}
	b.WriteString(`</w:sectPr>`)
}

func buildHeaderXML(t themeConfig, text string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:hdr xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">`)
	if text != "" {
		b.WriteString(fmt.Sprintf(`<w:p><w:pPr><w:pBdr><w:bottom w:val="single" w:sz="4" w:space="4" w:color="%s"/></w:pBdr><w:jc w:val="right"/></w:pPr><w:r><w:rPr><w:rFonts w:ascii="%s" w:eastAsia="%s" w:hAnsi="%s"/><w:color w:val="%s"/><w:sz w:val="18"/><w:szCs w:val="18"/></w:rPr><w:t>`, t.TableBorder, t.BodyFont, t.BodyFont, t.BodyFont, t.MutedColor))
		writeEscaped(&b, text)
		b.WriteString(`</w:t></w:r></w:p>`)
	} else {
		b.WriteString(`<w:p/>`)
	}
	b.WriteString(`</w:hdr>`)
	return b.String()
}

func buildFooterXML(t themeConfig, text string, showPageNum bool) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:ftr xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">`)
	b.WriteString(`<w:p><w:pPr><w:jc w:val="center"/></w:pPr>`)
	if text != "" {
		b.WriteString(fmt.Sprintf(`<w:r><w:rPr><w:rFonts w:ascii="%s" w:eastAsia="%s" w:hAnsi="%s"/><w:color w:val="%s"/><w:sz w:val="18"/><w:szCs w:val="18"/></w:rPr><w:t xml:space="preserve">`, t.BodyFont, t.BodyFont, t.BodyFont, t.MutedColor))
		writeEscaped(&b, text+"    ")
		b.WriteString(`</w:t></w:r>`)
	}
	if showPageNum {
		if t.Name == "gov_gb9704" {
			b.WriteString(`<w:r><w:rPr><w:sz w:val="28"/><w:szCs w:val="28"/></w:rPr><w:t xml:space="preserve">— </w:t></w:r><w:fldSimple w:instr="PAGE"/><w:r><w:rPr><w:sz w:val="28"/><w:szCs w:val="28"/></w:rPr><w:t xml:space="preserve"> —</w:t></w:r>`)
		} else {
			b.WriteString(fmt.Sprintf(`<w:r><w:rPr><w:color w:val="%s"/><w:sz w:val="18"/><w:szCs w:val="18"/></w:rPr><w:t xml:space="preserve">第 </w:t></w:r><w:fldSimple w:instr="PAGE"/><w:r><w:rPr><w:color w:val="%s"/><w:sz w:val="18"/><w:szCs w:val="18"/></w:rPr><w:t xml:space="preserve"> 页 / 共 </w:t></w:r><w:fldSimple w:instr="NUMPAGES"/><w:r><w:rPr><w:color w:val="%s"/><w:sz w:val="18"/><w:szCs w:val="18"/></w:rPr><w:t xml:space="preserve"> 页</w:t></w:r>`, t.MutedColor, t.MutedColor, t.MutedColor))
		}
	}
	b.WriteString(`</w:p></w:ftr>`)
	return b.String()
}

func buildContentTypes(exts map[string]bool) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">`)
	b.WriteString(`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>`)
	b.WriteString(`<Default Extension="xml" ContentType="application/xml"/>`)
	if exts["png"] {
		b.WriteString(`<Default Extension="png" ContentType="image/png"/>`)
	}
	if exts["jpg"] {
		b.WriteString(`<Default Extension="jpg" ContentType="image/jpeg"/>`)
	}
	b.WriteString(`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>`)
	b.WriteString(`<Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>`)
	b.WriteString(`<Override PartName="/word/numbering.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.numbering+xml"/>`)
	b.WriteString(`<Override PartName="/word/settings.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.settings+xml"/>`)
	b.WriteString(`<Override PartName="/word/header1.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.header+xml"/>`)
	b.WriteString(`<Override PartName="/word/footer1.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footer+xml"/>`)
	b.WriteString(`</Types>`)
	return b.String()
}

func buildDocRelsXML(rels []relEntry) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	for _, r := range rels {
		mode := ""
		if r.targetMode != "" {
			mode = fmt.Sprintf(` TargetMode="%s"`, r.targetMode)
		}
		b.WriteString(fmt.Sprintf(`<Relationship Id="%s" Type="%s" Target="%s"%s/>`, r.id, r.relType, xmlAttr(r.target), mode))
	}
	b.WriteString(`</Relationships>`)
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
