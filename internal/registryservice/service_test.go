package registryservice

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func uploadRequest(t *testing.T, url, token, zipPath string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("zip", filepath.Base(zipPath))
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := io.Copy(fw, f); err != nil {
		t.Fatal(err)
	}
	_ = mw.WriteField("notes", "test submission")
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, url, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return req
}

func TestUploadReviewAudit(t *testing.T) {
	publicDir := t.TempDir()
	svc, err := New(Options{
		DataDir: t.TempDir(), PublicDir: publicDir, PublicURL: "https://registry.example",
		AdminToken: "secret", Maintainers: []string{"maint"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	h := svc.Handler()
	zipPath := filepath.Join("..", "..", "registry", "plugins", "example-echo-1.0.0.zip")

	// 未授权。
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, uploadRequest(t, "/api/v1/submissions", "", zipPath))
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized status=%d body=%s", rr.Code, rr.Body.String())
	}

	// 上传。
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, uploadRequest(t, "/api/v1/submissions", "secret", zipPath))
	if rr.Code != http.StatusCreated {
		t.Fatalf("upload status=%d body=%s", rr.Code, rr.Body.String())
	}
	var sub Submission
	if err := json.Unmarshal(rr.Body.Bytes(), &sub); err != nil {
		t.Fatal(err)
	}
	if sub.ID == "" || sub.PluginID != "example-echo" || sub.Status != "pending" || !sub.Verified {
		t.Fatalf("submission=%+v", sub)
	}

	// 列表（维护者可见全部）。
	req := httptest.NewRequest(http.MethodGet, "/api/v1/submissions", nil)
	req.Header.Set("Authorization", "Bearer secret")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), sub.ID) {
		t.Fatalf("list status=%d body=%s", rr.Code, rr.Body.String())
	}

	// 审核通过。
	body := strings.NewReader(`{"decision":"approve","reason":"ok"}`)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/submissions/"+sub.ID+"/review", body)
	req.Header.Set("Authorization", "Bearer secret")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("review status=%d body=%s", rr.Code, rr.Body.String())
	}
	var reviewed Submission
	if err := json.Unmarshal(rr.Body.Bytes(), &reviewed); err != nil {
		t.Fatal(err)
	}
	if reviewed.Status != "approved" || reviewed.PublicPath == "" {
		t.Fatalf("reviewed=%+v", reviewed)
	}
	if _, err := os.Stat(reviewed.PublicPath); err != nil {
		t.Fatalf("public package missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(publicDir, "pending.json")); err != nil {
		t.Fatalf("pending.json missing: %v", err)
	}

	// 审计。
	req = httptest.NewRequest(http.MethodGet, "/api/v1/audit", nil)
	req.Header.Set("Authorization", "Bearer secret")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	var audit []AuditEntry
	if err := json.Unmarshal(rr.Body.Bytes(), &audit); err != nil {
		t.Fatal(err)
	}
	if len(audit) < 2 {
		t.Fatalf("audit=%+v", audit)
	}
}

func TestRateLimit(t *testing.T) {
	svc, err := New(Options{DataDir: t.TempDir(), PublicDir: t.TempDir(), RateLimit: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	h := svc.Handler()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("first status=%d", rr.Code)
	}
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/", nil))
	if rr.Code != http.StatusTooManyRequests || rr.Header().Get("Retry-After") == "" {
		t.Fatalf("second status=%d retry=%q", rr.Code, rr.Header().Get("Retry-After"))
	}
}

func TestDuplicateAndPublicIndex(t *testing.T) {
	publicDir := t.TempDir()
	raw, err := os.ReadFile(filepath.Join("..", "..", "registry", "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(publicDir, "index.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	svc, err := New(Options{DataDir: t.TempDir(), PublicDir: publicDir, AdminToken: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	h := svc.Handler()

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/index.json", nil))
	if rr.Code != http.StatusOK || !bytes.Equal(rr.Body.Bytes(), raw) {
		t.Fatalf("public index status=%d len=%d", rr.Code, rr.Body.Len())
	}

	zipPath := filepath.Join("..", "..", "registry", "plugins", "example-echo-1.0.0.zip")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, uploadRequest(t, "/api/v1/submissions", "secret", zipPath))
	if rr.Code != http.StatusConflict {
		t.Fatalf("duplicate status=%d body=%s", rr.Code, rr.Body.String())
	}
}
