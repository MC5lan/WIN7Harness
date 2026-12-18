package tools

import (
	"strings"
	"testing"
)

func TestParseSerperJSON(t *testing.T) {
	data := []byte(`{"organic":[
		{"title":"Go <b>docs</b>","link":"https://go.dev/doc/","snippet":"The Go &amp; docs"},
		{"title":"no link","link":"","snippet":"skip"},
		{"title":"Second","link":"https://example.com/b","snippet":"B"}
	]}`)
	hits, err := parseSerperJSON(data, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 || hits[0].URL != "https://go.dev/doc/" || hits[0].Title != "Go docs" || hits[0].Snippet != "The Go & docs" || hits[1].URL != "https://example.com/b" {
		t.Fatalf("hits=%+v", hits)
	}
	hits, err = parseSerperJSON(data, 1)
	if err != nil || len(hits) != 1 {
		t.Fatalf("limit=1 hits=%+v err=%v", hits, err)
	}
	if _, err := parseSerperJSON([]byte("not json"), 5); err == nil || !strings.Contains(err.Error(), "serper") {
		t.Fatalf("bad json err=%v", err)
	}
}

func TestParseSearXNGJSON(t *testing.T) {
	data := []byte(`{"results":[
		{"title":"Tool","url":"https://example.com/tool","content":"Tool description"},
		{"title":"Empty","url":"","content":"skip"}
	]}`)
	hits, err := parseSearXNGJSON(data, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Title != "Tool" || hits[0].URL != "https://example.com/tool" || hits[0].Snippet != "Tool description" {
		t.Fatalf("hits=%+v", hits)
	}
	if _, err := parseSearXNGJSON([]byte("[]"), 5); err == nil || !strings.Contains(err.Error(), "searxng") {
		t.Fatalf("bad json err=%v", err)
	}
}

func TestConfiguredSearchAPIsEnvSelection(t *testing.T) {
	for _, k := range []string{
		"WIN7HARNESS_SEARCH_PROVIDER", "WIN7HARNESS_SERPER_API_KEY", "SERPER_API_KEY",
		"WIN7HARNESS_SEARXNG_URL", "SEARXNG_URL",
	} {
		t.Setenv(k, "")
	}
	names := func() []string {
		var out []string
		for _, e := range configuredSearchAPIs() {
			out = append(out, e.name)
		}
		return out
	}
	if got := names(); len(got) != 0 {
		t.Fatalf("no env should configure nothing: %v", got)
	}
	t.Setenv("SERPER_API_KEY", "k1")
	if got := names(); len(got) != 1 || got[0] != "serper" {
		t.Fatalf("serper env: %v", got)
	}
	t.Setenv("SEARXNG_URL", "http://127.0.0.1:8080")
	if got := names(); len(got) != 2 || got[0] != "serper" || got[1] != "searxng" {
		t.Fatalf("both env: %v", got)
	}
	t.Setenv("WIN7HARNESS_SEARCH_PROVIDER", "searxng")
	if got := names(); len(got) != 1 || got[0] != "searxng" {
		t.Fatalf("provider=searxng: %v", got)
	}
	t.Setenv("WIN7HARNESS_SEARCH_PROVIDER", "html")
	if got := names(); len(got) != 0 {
		t.Fatalf("provider=html should disable APIs: %v", got)
	}
}
