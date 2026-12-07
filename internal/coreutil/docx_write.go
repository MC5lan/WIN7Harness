package coreutil

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DocxBlock 是纯 Go DOCX 生成器的最小内容单元。
// 只覆盖 word_doc create 的常用块，复杂排版仍走本机 Word COM。
type DocxBlock struct {
	Type  string
	Level int
	Text  string
	Items []string
	Rows  [][]string
}

const docxNS = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"`

// WriteDocx 生成一个最小但合法的 .docx：不依赖 Word/COM，Win7 无 Office 也能创建文档。
func WriteDocx(path, title, subtitle string, blocks []DocxBlock) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("输出路径为空")
	}
	if !strings.EqualFold(filepath.Ext(path), ".docx") {
		return fmt.Errorf("内置 DOCX 引擎只支持 .docx 输出")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	doc, err := buildDocumentXML(title, subtitle, blocks)
	if err != nil {
		return err
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := []struct {
		name string
		body string
	}{
		{"[Content_Types].xml", contentTypesXML},
		{"_rels/.rels", rootRelsXML},
		{"word/document.xml", doc},
		{"word/_rels/document.xml.rels", documentRelsXML},
	}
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

const contentTypesXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>
</Types>`

const rootRelsXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>
</Relationships>`

const documentRelsXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"/>`

func buildDocumentXML(title, subtitle string, blocks []DocxBlock) (string, error) {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<w:document ` + docxNS + `><w:body>`)
	if strings.TrimSpace(title) != "" {
		writeDocxParagraph(&b, strings.TrimSpace(title), true, 36, "center")
	}
	if strings.TrimSpace(subtitle) != "" {
		writeDocxParagraph(&b, strings.TrimSpace(subtitle), false, 24, "center")
	}
	for _, blk := range blocks {
		switch strings.ToLower(strings.TrimSpace(blk.Type)) {
		case "heading":
			size := 32
			if blk.Level >= 3 {
				size = 26
			} else if blk.Level == 2 {
				size = 28
			}
			writeDocxParagraph(&b, blk.Text, true, size, "")
		case "paragraph", "quote", "":
			writeDocxParagraph(&b, blk.Text, false, 22, "")
		case "code":
			for _, line := range strings.Split(strings.ReplaceAll(blk.Text, "\r\n", "\n"), "\n") {
				writeDocxParagraphFont(&b, line, false, 18, "Consolas")
			}
		case "bullet":
			for _, item := range blk.Items {
				writeDocxParagraph(&b, "• "+item, false, 22, "")
			}
		case "numbered":
			for i, item := range blk.Items {
				writeDocxParagraph(&b, fmt.Sprintf("%d. %s", i+1, item), false, 22, "")
			}
		case "table":
			writeDocxTable(&b, blk.Rows)
		default:
			if strings.TrimSpace(blk.Text) != "" {
				writeDocxParagraph(&b, blk.Text, false, 22, "")
			}
		}
	}
	b.WriteString(`<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440"/></w:sectPr>`)
	b.WriteString(`</w:body></w:document>`)
	return b.String(), nil
}

func writeDocxParagraph(b *strings.Builder, text string, bold bool, size int, align string) {
	writeDocxParagraphFont(b, text, bold, size, "Microsoft YaHei", align)
}

func writeDocxParagraphFont(b *strings.Builder, text string, bold bool, size int, font string, align ...string) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if len(lines) == 0 {
		lines = []string{""}
	}
	for _, line := range lines {
		b.WriteString(`<w:p><w:pPr>`)
		if len(align) > 0 && align[0] != "" {
			b.WriteString(`<w:jc w:val="` + align[0] + `"/>`)
		}
		b.WriteString(`</w:pPr><w:r><w:rPr>`)
		b.WriteString(`<w:rFonts w:ascii="` + font + `" w:eastAsia="` + font + `" w:hAnsi="` + font + `"/>`)
		if bold {
			b.WriteString(`<w:b/>`)
		}
		b.WriteString(fmt.Sprintf(`<w:sz w:val="%d"/><w:szCs w:val="%d"/>`, size, size))
		b.WriteString(`</w:rPr><w:t xml:space="preserve">`)
		writeEscaped(b, line)
		b.WriteString(`</w:t></w:r></w:p>`)
	}
}

func writeDocxTable(b *strings.Builder, rows [][]string) {
	if len(rows) == 0 {
		return
	}
	cols := 0
	for _, r := range rows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	if cols == 0 {
		return
	}
	width := 9000 / cols
	b.WriteString(`<w:tbl><w:tblPr><w:tblW w:w="0" w:type="auto"/><w:tblBorders>`)
	for _, side := range []string{"top", "left", "bottom", "right", "insideH", "insideV"} {
		b.WriteString(`<w:` + side + ` w:val="single" w:sz="4" w:space="0" w:color="BFBFBF"/>`)
	}
	b.WriteString(`</w:tblBorders></w:tblPr><w:tblGrid>`)
	for i := 0; i < cols; i++ {
		b.WriteString(fmt.Sprintf(`<w:gridCol w:w="%d"/>`, width))
	}
	b.WriteString(`</w:tblGrid>`)
	for _, row := range rows {
		b.WriteString(`<w:tr>`)
		for i := 0; i < cols; i++ {
			cell := ""
			if i < len(row) {
				cell = row[i]
			}
			b.WriteString(fmt.Sprintf(`<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/></w:tcPr>`, width))
			writeDocxParagraph(b, cell, false, 20, "")
			b.WriteString(`</w:tc>`)
		}
		b.WriteString(`</w:tr>`)
	}
	b.WriteString(`</w:tbl>`)
	// 表格后补一个空段落，避免连续表格被 Word 合并。
	b.WriteString(`<w:p/>`)
}

func writeEscaped(b *strings.Builder, s string) {
	var buf bytes.Buffer
	if err := xml.EscapeText(&buf, []byte(s)); err != nil {
		b.WriteString(s)
		return
	}
	b.WriteString(buf.String())
}
