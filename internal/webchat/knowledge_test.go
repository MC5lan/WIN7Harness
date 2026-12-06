//go:build windows

package webchat

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

func TestKnowledgeStoreAddGetSearch(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	s := newKnowledgeStore()
	doc, added, err := s.add("说明.md", []byte("# 项目说明\n\n这是资料库里的知识内容。"))
	if err != nil || !added {
		t.Fatalf("add failed: %v added=%v", err, added)
	}
	if doc.ID == "" || doc.Chars == 0 || doc.Preview == "" {
		t.Fatalf("doc metadata missing: %+v", doc)
	}
	if _, _, ok := s.get("说明.md"); !ok {
		t.Fatal("get by name failed")
	}
	if _, _, ok := s.get(doc.ID); !ok {
		t.Fatal("get by id failed")
	}
	hits := s.search("知识内容", 10)
	if len(hits) != 1 || !strings.Contains(hits[0]["snippet"].(string), "知识内容") {
		t.Fatalf("search failed: %+v", hits)
	}
	block := s.contextBlock(doc.ID)
	if !strings.Contains(block, "资料库") || !strings.Contains(block, "知识内容") {
		t.Fatalf("context block wrong: %q", block)
	}
	if !s.remove(doc.ID) {
		t.Fatal("remove failed")
	}
	if len(s.list()) != 0 {
		t.Fatal("doc still listed after remove")
	}
}

func TestKnowledgeDedupAndGBK(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	s := newKnowledgeStore()
	if _, added, err := s.add("a.txt", []byte("same content")); err != nil || !added {
		t.Fatalf("first add: %v", err)
	}
	if _, added, err := s.add("b.txt", []byte("same content")); err != nil || added {
		t.Fatalf("duplicate should reuse existing: added=%v err=%v", added, err)
	}
	gbk, _, err := transform.Bytes(simplifiedchinese.GBK.NewEncoder(), []byte("国标编码的中文"))
	if err != nil {
		t.Fatal(err)
	}
	doc, added, err := s.add("gbk.txt", gbk)
	if err != nil || !added {
		t.Fatalf("GBK add failed: %v", err)
	}
	_, text, ok := s.get(doc.ID)
	if !ok || !strings.Contains(text, "国标编码") {
		t.Fatalf("GBK decode failed: %q", text)
	}
}

func TestImportKnowledgeBinding(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	b := &Backend{store: &sessionStore{dir: t.TempDir()}}
	data := base64.StdEncoding.EncodeToString([]byte("探针资料库内容"))
	payload := `[{"name":"probe.txt","data":"` + data + `"}]`
	view, err := b.importKnowledge(payload)
	if err != nil {
		t.Fatal(err)
	}
	if view["added"] != 1 {
		t.Fatalf("import did not add: %+v", view)
	}
	docs := view["docs"].([]map[string]interface{})
	if len(docs) != 1 {
		t.Fatalf("view docs wrong: %+v", docs)
	}
	if items := b.knowledge().items(); len(items) != 1 {
		t.Fatalf("context items wrong: %+v", items)
	}
}

func TestSafeKnowledgeName(t *testing.T) {
	got := safeKnowledgeName(`..\bad:name?.txt`)
	if strings.ContainsAny(got, `\/:*?"<>|`) || strings.HasPrefix(got, "..") {
		t.Fatalf("unsafe name: %q", got)
	}
}

func TestKnowledgeXLSXImport(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"xl/workbook.xml":               `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="周报" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels":    `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml":      `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>任务</t></is></c><c r="B1" t="inlineStr"><is><t>状态</t></is></c></row><row r="2"><c r="A2" t="inlineStr"><is><t>OA抓取</t></is></c><c r="B2" t="inlineStr"><is><t>完成</t></is></c></row></sheetData></worksheet>`,
	} {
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
	s := newKnowledgeStore()
	doc, added, err := s.add("weekly.xlsx", buf.Bytes())
	if err != nil || !added {
		t.Fatalf("xlsx add failed: %v added=%v", err, added)
	}
	_, text, ok := s.get(doc.ID)
	if !ok || !strings.Contains(text, "OA抓取") || !strings.Contains(text, "工作表：周报") {
		t.Fatalf("xlsx markdown unexpected: %q", text)
	}
}
