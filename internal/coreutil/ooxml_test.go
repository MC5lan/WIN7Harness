package coreutil

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func buildZipBytes(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtractDOCXText(t *testing.T) {
	raw := buildZipBytes(t, map[string]string{
		"word/document.xml": `<?xml version="1.0" encoding="UTF-8"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p><w:r><w:t>周报需求文档</w:t></w:r></w:p>
    <w:tbl>
      <w:tr><w:tc><w:p><w:r><w:t>模块</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>状态</w:t></w:r></w:p></w:tc></w:tr>
      <w:tr><w:tc><w:p><w:r><w:t>OA</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>完成</w:t></w:r></w:p></w:tc></w:tr>
    </w:tbl>
  </w:body>
</w:document>`,
	})
	got, err := ExtractDOCXText(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"周报需求文档", "| 模块 | 状态 |", "| OA | 完成 |"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
}

func TestExtractPPTXText(t *testing.T) {
	raw := buildZipBytes(t, map[string]string{
		"ppt/slides/slide2.xml": `<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>第二页总结</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:sld>`,
		"ppt/slides/slide1.xml": `<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>第一页标题</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:sld>`,
	})
	got, err := ExtractPPTXText(raw)
	if err != nil {
		t.Fatal(err)
	}
	i1 := strings.Index(got, "## 第 1 页")
	i2 := strings.Index(got, "## 第 2 页")
	if i1 < 0 || i2 < 0 || i1 >= i2 || !strings.Contains(got, "第一页标题") || !strings.Contains(got, "第二页总结") {
		t.Fatalf("unexpected slide order or content:\n%s", got)
	}
}

func TestExtractVSDXText(t *testing.T) {
	raw := buildZipBytes(t, map[string]string{
		"visio/pages/pages.xml": `<?xml version="1.0" encoding="UTF-8"?>
<Pages xmlns="http://schemas.microsoft.com/office/visio/2012/main">
  <Page ID="0" Name="登录流程" NameU="FlowPage"/>
</Pages>`,
		"visio/pages/page1.xml": `<?xml version="1.0" encoding="UTF-8"?>
<PageContents xmlns="http://schemas.microsoft.com/office/visio/2012/main">
  <Shapes>
    <Shape ID="1" Name="Start"><Text>开始</Text></Shape>
    <Shape ID="2" Name="Process"><Text>校验账号</Text></Shape>
    <Shape ID="3" Name="Dynamic connector"><Text>提交</Text></Shape>
  </Shapes>
  <Connects>
    <Connect FromSheet="3" FromCell="BeginX" ToSheet="1" ToCell="PinX"/>
    <Connect FromSheet="3" FromCell="EndX" ToSheet="2" ToCell="PinX"/>
  </Connects>
</PageContents>`,
	})
	got, err := ExtractVSDXText(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"## 页面：登录流程", "- #1: 开始", "- #2: 校验账号", "开始 --(提交)--> 校验账号"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	if _, err := ExtractVSDXText([]byte("not-a-zip")); err == nil {
		t.Fatal("expected error for non-zip .vsdx")
	}
}
