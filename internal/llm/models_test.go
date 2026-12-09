package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestListModelsParsesOpenAIShape(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/models" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer sk-test" {
			t.Fatalf("Authorization = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"model-a"},{"id":"model-b"},{"id":"model-a"}]}`))
	}))
	defer srv.Close()

	c := New(srv.URL+"/v1", "sk-test", "", 10*time.Second)
	got, err := c.ListModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "model-a" || got[1] != "model-b" {
		t.Fatalf("models = %v", got)
	}
}

func TestListModelsReportsHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"message":"no models endpoint"}}`, http.StatusNotFound)
	}))
	defer srv.Close()

	c := New(srv.URL+"/v1", "", "", 10*time.Second)
	if _, err := c.ListModels(context.Background()); err == nil {
		t.Fatal("404 应返回错误")
	}
}

func TestListModelsWithMetaParsesContextAndOutput(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"object":"list",
			"data":[
				{"id":"anthropic/claude-sonnet-4","context_length":200000,"top_provider":{"context_length":200000,"max_completion_tokens":16384}},
				{"id":"local-vllm","max_model_len":65536,"max_output_tokens":4096},
				{"id":"plain-model"}
			]
		}`))
	}))
	defer srv.Close()

	c := New(srv.URL+"/v1", "sk-test", "", 10*time.Second)
	got, err := c.ListModelsWithMeta(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3", len(got))
	}
	if got[0].ID != "anthropic/claude-sonnet-4" || got[0].ContextWindow != 200000 || got[0].MaxOutput != 16384 {
		t.Fatalf("got[0] = %+v", got[0])
	}
	if got[1].ID != "local-vllm" || got[1].ContextWindow != 65536 || got[1].MaxOutput != 4096 {
		t.Fatalf("got[1] = %+v", got[1])
	}
	if got[2].ID != "plain-model" || got[2].ContextWindow != 0 || got[2].MaxOutput != 0 {
		t.Fatalf("got[2] = %+v", got[2])
	}
}
