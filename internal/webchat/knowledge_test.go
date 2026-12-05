//go:build windows

package webchat

import (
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
