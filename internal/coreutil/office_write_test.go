package coreutil

import (
	"archive/zip"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteOfficePackages(t *testing.T) {
	dir := t.TempDir()
	docx := filepath.Join(dir, "审计报告.docx")
	if err := WriteDocx(docx, "中文标题", "副标题", []DocxBlock{
		{Type: "heading", Level: 1, Text: "一、结论"},
		{Type: "paragraph", Text: "中文正文 & <特殊字符>"},
		{Type: "table", Rows: [][]string{{"项目", "结果"}, {"字体", "正常"}}},
	}); err != nil {
		t.Fatalf("WriteDocx: %v", err)
	}
	assertZipXML(t, docx, []string{"[Content_Types].xml", "_rels/.rels", "word/document.xml"})

	xlsx := filepath.Join(dir, "数据.xlsx")
	if err := WriteXLSX(xlsx, []XLSXSheet{{Name: "周报", Rows: [][]string{{"日期", "数量"}, {"周一", "12"}}}}); err != nil {
		t.Fatalf("WriteXLSX: %v", err)
	}
	assertZipXML(t, xlsx, []string{"[Content_Types].xml", "xl/workbook.xml", "xl/worksheets/sheet1.xml"})

	pptx := filepath.Join(dir, "汇报.pptx")
	if err := WritePPTX(pptx, "项目汇报", []PPTXSlide{
		{Title: "进展", Bullets: []string{"完成 A", "完成 B"}},
		{Title: "下一步", Bullets: []string{"上线"}},
	}); err != nil {
		t.Fatalf("WritePPTX: %v", err)
	}
	assertZipXML(t, pptx, []string{"[Content_Types].xml", "ppt/presentation.xml", "ppt/slides/slide1.xml", "ppt/theme/theme1.xml"})

	vsdx := filepath.Join(dir, "流程.vsdx")
	if err := WriteVSDX(vsdx, "流程", []VSDXNode{
		{ID: "a", Label: "开始", X: 2, Y: 9},
		{ID: "b", Label: "结束", X: 5, Y: 9},
	}, []VSDXEdge{{From: "a", To: "b"}}); err != nil {
		t.Fatalf("WriteVSDX: %v", err)
	}
	assertZipXML(t, vsdx, []string{"[Content_Types].xml", "visio/document.xml", "visio/pages/page1.xml"})
}

func assertZipXML(t *testing.T, path string, required []string) {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatalf("%s 不是有效 zip: %v", path, err)
	}
	defer zr.Close()
	found := map[string]bool{}
	for _, f := range zr.File {
		found[f.Name] = true
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("打开 %s: %v", f.Name, err)
		}
		dec := xml.NewDecoder(rc)
		for {
			if _, err := dec.Token(); err != nil {
				if err == io.EOF {
					break
				}
				t.Fatalf("%s 中 %s XML 不合法: %v", filepath.Base(path), f.Name, err)
			}
		}
		rc.Close()
	}
	for _, name := range required {
		if !found[name] {
			t.Fatalf("%s 缺少 %s", filepath.Base(path), name)
		}
	}
	if st, err := os.Stat(path); err != nil || st.Size() == 0 {
		t.Fatalf("%s 为空或不存在", path)
	}
}
