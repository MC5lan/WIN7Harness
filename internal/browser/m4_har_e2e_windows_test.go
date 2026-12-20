//go:build windows

package browser

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/browser/page"
)

// TestM4HARSmoke 是 SPEC-051 的最小真机冒烟：start → 访问含 fetch 与跨域 iframe 的
// fixture → stop → 导出 → 自研 HAR 1.2 校验器通过。完整 M4 端到端回归归 SPEC-056。
func TestM4HARSmoke(t *testing.T) {
	srv := fixtureServer(t)
	requireChromium109(t)
	m := e2eManager(t)
	exportRoot := normalizeExistingPathTreeBrowser(t.TempDir())
	cfg := e2eConfig()
	cfg.Mode = "interactive"
	cfg.AllowedLocalPaths = []string{exportRoot}

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	eng, err := m.CoreEngine(ctx, cfg)
	if err != nil {
		t.Fatalf("CoreEngine: %v", err)
	}
	c, err := eng.NewContext(ctx, pwcore.ContextOptions{Isolated: true})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	defer c.Close(context.Background())
	cp, err := c.NewPage(ctx, pwcore.PageOptions{})
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	p, ok := cp.(*page.Page)
	if !ok {
		t.Fatalf("CorePage 未返回 *page.Page：%T", cp)
	}

	if err := p.StartHAR(ctx, pwcore.HAROptions{}); err != nil {
		t.Fatalf("StartHAR: %v", err)
	}
	if err := p.Goto(ctx, srv.URL+"/api.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatalf("Goto: %v", err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		var state string
		_ = p.EvalJS(ctx, "window.__apiState", &state)
		if state == "done" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("api.html 的 fetch 未在期限内完成（__apiState=%q）", state)
		}
		time.Sleep(50 * time.Millisecond)
	}

	summary, err := p.StopHAR(ctx)
	if err != nil {
		t.Fatalf("StopHAR: %v", err)
	}
	if summary.Entries < 3 {
		t.Fatalf("真机录制条目过少：%+v", summary)
	}
	res, err := p.ExportHAR(ctx, pwcore.HARExportOptions{Path: "m4-smoke.har"})
	if err != nil {
		t.Fatalf("ExportHAR: %v", err)
	}
	if err := res.Validate(); err != nil {
		t.Fatalf("HARResult.Validate: %v", err)
	}
	raw, err := os.ReadFile(res.Path)
	if err != nil {
		t.Fatalf("读取导出 HAR: %v", err)
	}
	if res.Size != int64(len(raw)) {
		t.Fatalf("产物大小 %d 与磁盘 %d 不一致", res.Size, len(raw))
	}
	if err := pwcore.ValidateHAR(raw, res.Summary); err != nil {
		t.Fatalf("导出 HAR 未通过 1.2 校验器：%v", err)
	}
	if !filepath.IsAbs(res.Path) || res.Artifact.Kind != pwcore.ArtifactHAR {
		t.Fatalf("HAR 产物记录异常：%+v", res.Artifact)
	}

	var doc pwcore.HAR
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("解析导出 HAR: %v", err)
	}
	seen := map[string]bool{}
	for _, e := range doc.Log.Entries {
		seen[e.Request.URL] = true
		if e.PageRef != doc.Log.Pages[0].ID {
			t.Fatalf("条目 pageref 不一致：%+v", e)
		}
	}
	foundAPI, foundFetch := false, false
	for u := range seen {
		if strings.HasSuffix(u, "/api.html") {
			foundAPI = true
		}
		if strings.HasSuffix(u, "/auth/check") || strings.HasSuffix(u, "/sw.js") || strings.Contains(u, "/download/big.bin") {
			foundFetch = true
		}
	}
	if !foundAPI || !foundFetch {
		t.Fatalf("真机 HAR 缺少预期条目（api=%v fetch=%v）：%v", foundAPI, foundFetch, seen)
	}
}
