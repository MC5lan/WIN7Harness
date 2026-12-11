package docx

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteHighStandardDocxAllThemesAndFeatures(t *testing.T) {
	dir := t.TempDir()

	// Create sample PNG image
	imgPath := filepath.Join(dir, "chart.png")
	im := image.NewRGBA(image.Rect(0, 0, 240, 120))
	im.Set(10, 10, color.RGBA{R: 30, G: 100, B: 200, A: 255})
	var imgBuf bytes.Buffer
	if err := png.Encode(&imgBuf, im); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imgPath, imgBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. business_blue with Cover, TOC, Callout, Merged Table, Landscape section, Image, Rich Text
	out := filepath.Join(dir, "年度报告.docx")
	spec := DocumentSpec{
		Theme:      "business_blue",
		Title:      "2026 年度技术架构白皮书",
		HeaderText: "WIN7Harness 技术白皮书",
		FooterText: "内部资料",
		TOC:        true,
		Cover: &CoverSpec{
			Title:          "2026 年度技术架构白皮书",
			Subtitle:       "Windows 7 离线智能体工程实践",
			Department:     "基础架构部",
			Author:         "张工",
			Date:           "2026-12-11",
			Classification: "内部公开",
		},
		Blocks: []BlockSpec{
			{Type: "heading", Level: 1, Text: "一、核心结论"},
			{Type: "paragraph", Text: "本系统支持 **加粗**、*斜体*、`行内代码`、~~废弃项~~ 以及 [参考链接](https://example.com)。"},
			{Type: "callout", Tone: "summary", Title: "执行摘要", Text: "纯 Go 引擎可在 **50ms** 内生成完整 OOXML 文档。"},
			{Type: "bullet", Items: []string{"一级条目", "子级条目"}, ItemLevels: []int{0, 1}},
			{Type: "numbered", Items: []string{"步骤一", "步骤二"}},
			{Type: "code", Language: "go", Text: "fmt.Println(\"hello win7\")"},
			{Type: "section_break", Orientation: "landscape"},
			{
				Type:          "table",
				Headers:       []string{"模块", "指标", "数值"},
				Rows:          [][]string{{"引擎", "耗时", "32ms"}, {"引擎", "内存", "18MB"}, {"合计", "-", "达标"}},
				ColWidths:     []int{25, 45, 30},
				Merges:        []TableMerge{{Row: 1, Col: 0, Rowspan: 2}},
				HighlightLast: true,
			},
			{Type: "section_break", Orientation: "portrait"},
			{Type: "image", Path: imgPath, Caption: "系统架构示意图", WidthPct: 75},
		},
	}

	res, err := WriteDocument(out, spec)
	if err != nil {
		t.Fatalf("WriteDocument failed: %v", err)
	}
	if !res.Lint.Valid {
		t.Fatalf("Lint errors: %v", res.Lint.Errors)
	}
	if res.Images != 1 || res.Tables != 1 {
		t.Fatalf("unexpected stats: %+v", res)
	}

	// Verify key OOXML XML fragments
	docXML := readZipEntry(t, out, "word/document.xml")
	for _, want := range []string{`w:tblHeader`, `w:cantSplit`, `w:vMerge`, `w:orient="landscape"`, `TOC \o "1-3"`, `wp:inline`} {
		if !strings.Contains(docXML, want) {
			t.Fatalf("word/document.xml missing %q", want)
		}
	}

	// 2. gov_gb9704 red-head theme
	govOut := filepath.Join(dir, "公文通知.docx")
	govRes, err := WriteDocument(govOut, DocumentSpec{
		Theme: "gov_gb9704",
		Cover: &CoverSpec{
			Issuer: "某市信息化办公室文件",
			DocNo:  "信办发〔2026〕18 号",
			Title:  "关于开展内网终端安全加固的通知",
		},
		Blocks: []BlockSpec{
			{Type: "heading", Level: 1, Text: "一、工作目标"},
			{Type: "paragraph", Text: "各单位应于年底前完成 Windows 7 SP1 终端的全面基线核查。"},
		},
	})
	if err != nil || !govRes.Lint.Valid {
		t.Fatalf("gov_gb9704 failed: err=%v lint=%+v", err, govRes)
	}
	stylesXML := readZipEntry(t, govOut, "word/styles.xml")
	if !strings.Contains(stylesXML, "FangSong_GB2312") || !strings.Contains(stylesXML, `w:line="560"`) {
		t.Fatalf("gov_gb9704 styles missing FangSong_GB2312 or 28pt exact line spacing")
	}
}

func TestFillTemplateFragmentedRunsAndRowCloning(t *testing.T) {
	dir := t.TempDir()
	tplPath := filepath.Join(dir, "tpl.docx")
	outPath := filepath.Join(dir, "filled.docx")

	// Craft a template where {{week}} is split across 3 runs by Word!
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	entries := map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		"_rels/.rels":          `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/document.xml": `<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>
<w:p><w:r><w:rPr><w:b/></w:rPr><w:t>{{we</w:t></w:r><w:r><w:t>ek</w:t></w:r><w:r><w:t>}}</w:t></w:r></w:p>
<w:tbl><w:tr><w:tc><w:p><w:r><w:t>任务</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>状态</w:t></w:r></w:p></w:tc></w:tr></w:tbl>
</w:body></w:document>`,
	}
	for k, v := range entries {
		w, _ := zw.Create(k)
		_, _ = w.Write([]byte(v))
	}
	_ = zw.Close()
	if err := os.WriteFile(tplPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := FillTemplate(tplPath, outPath, TemplateSpec{
		Replacements: map[string]string{"{{week}}": "第50周"},
		TableIndex:   1,
		AppendRows:   [][]string{{"Word 引擎", "已完成"}},
	})
	if err != nil {
		t.Fatalf("FillTemplate failed: %v", err)
	}
	if !res.Lint.Valid {
		t.Fatalf("Lint errors: %v", res.Lint.Errors)
	}
	if res.Replacements != 1 || res.AppendedRows != 1 {
		t.Fatalf("unexpected fill counts: %+v", res)
	}
	docXML := readZipEntry(t, outPath, "word/document.xml")
	if !strings.Contains(docXML, "第50周") || !strings.Contains(docXML, "Word 引擎") {
		t.Fatalf("template output missing expected text: %s", docXML)
	}
}

func readZipEntry(t *testing.T, zipPath, name string) string {
	t.Helper()
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name == name {
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			rc.Close()
			return string(b)
		}
	}
	t.Fatalf("%s not found in %s", name, zipPath)
	return ""
}
