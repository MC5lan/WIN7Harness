//go:build windows

package browser

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/browser/page"
)

func m3DownloadFixtureServer(t *testing.T) *httptest.Server {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "testdata", "browsersite"))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/download.html", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, filepath.Join(root, "download.html"))
	})
	mux.HandleFunc("/download/big.bin", func(w http.ResponseWriter, r *http.Request) {
		size := int64(2 << 20)
		if raw := r.URL.Query().Get("size"); raw != "" {
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || n < 0 || n > 64<<20 {
				http.Error(w, "invalid size", http.StatusBadRequest)
				return
			}
			size = n
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="big.bin"`)
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodHead {
			return
		}
		flusher, _ := w.(http.Flusher)
		const chunkSize = 64 << 10
		chunk := make([]byte, chunkSize)
		for i := range chunk {
			chunk[i] = byte(('a' + i%26))
		}
		for remaining := size; remaining > 0; {
			n := int64(len(chunk))
			if remaining < n {
				n = remaining
			}
			if _, err := w.Write(chunk[:n]); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
			remaining -= n
			select {
			case <-r.Context().Done():
				return
			case <-time.After(8 * time.Millisecond):
			}
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// SPEC-044 AC-8：真实 Chromium 109 上完成多事件下载、等待落稳、SHA256 校验和同名防覆盖。
func TestM3E2EDownload(t *testing.T) {
	srv := m3DownloadFixtureServer(t)
	requireChromium109(t)
	m := e2eManager(t)
	cfg := e2eConfig()
	cfg.Mode = "interactive"
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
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
	cp, err := c.NewPage(ctx, pwcore.PageOptions{URL: srv.URL + "/download.html", WaitUntil: pwcore.WaitUntilLoad})
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	p := cp.(*page.Page)
	if err := p.ConfigureDownload(ctx, pwcore.DownloadOptions{}); err != nil {
		t.Fatalf("ConfigureDownload: %v", err)
	}

	var eventsMu sync.Mutex
	var events []pwcore.DownloadEvent
	unsub := p.OnDownload(func(ev pwcore.DownloadEvent) {
		eventsMu.Lock()
		events = append(events, ev)
		eventsMu.Unlock()
	})
	defer unsub()

	const firstSize = int64(4 << 20)
	if err := p.EvalJS(ctx, "window.__triggerDownload(4194304, 'big.bin')", nil); err != nil {
		t.Fatalf("trigger first download: %v", err)
	}
	time.Sleep(120 * time.Millisecond)
	if got := p.Downloads(); len(got) != 0 {
		t.Fatalf("下载尚未完成或仅有临时文件时不应有完成记录：%+v", got)
	}
	first, err := p.WaitForDownload(ctx, pwcore.DownloadWaitOptions{
		FileName: "big.bin", Size: firstSize, Timeout: 30 * time.Second,
	})
	if err != nil {
		t.Fatalf("等待第一个下载: %v", err)
	}
	if !filepath.IsAbs(first.Path) {
		t.Fatalf("下载路径不是绝对路径：%q", first.Path)
	}
	firstBytes, err := os.ReadFile(first.Path)
	if err != nil {
		t.Fatalf("独立读取第一个下载失败：%v", err)
	}
	firstSum := sha256.Sum256(firstBytes)
	if int64(len(firstBytes)) != firstSize || first.Size != firstSize ||
		first.SHA256 != hex.EncodeToString(firstSum[:]) || first.Artifact.Path != first.Path ||
		first.Artifact.Bytes != first.Size || first.Artifact.SHA256 != first.SHA256 {
		t.Fatalf("第一个下载记录与独立读取不一致：rec=%+v size=%d sha=%s", first, len(firstBytes), hex.EncodeToString(firstSum[:]))
	}

	deadline := time.Now().Add(2 * time.Second)
	var phaseView []pwcore.DownloadEvent
	for {
		eventsMu.Lock()
		phaseView = append([]pwcore.DownloadEvent(nil), events...)
		eventsMu.Unlock()
		hasBegin, hasCompleted, progressCount := false, false, 0
		for _, ev := range phaseView {
			if ev.ID != first.ID {
				continue
			}
			switch ev.Phase {
			case pwcore.DownloadPhaseWillBegin:
				hasBegin = true
			case pwcore.DownloadPhaseProgress:
				progressCount++
			case pwcore.DownloadPhaseCompleted:
				hasCompleted = true
			}
		}
		if hasBegin && hasCompleted && progressCount >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("真实下载未观察到 willBegin + 多次 progress + completed：%+v", phaseView)
		}
		time.Sleep(20 * time.Millisecond)
	}
	lastRank := -1
	for _, ev := range phaseView {
		if ev.ID != first.ID {
			continue
		}
		if ev.TargetID == "" || ev.PageID != p.ID() || ev.FrameID == "" {
			t.Fatalf("下载事件归属异常：%+v", ev)
		}
		if ev.Phase.Rank() < lastRank {
			t.Fatalf("下载事件阶段倒退：%+v", phaseView)
		}
		lastRank = ev.Phase.Rank()
	}

	// 同名第二次下载不得覆盖第一次文件。
	const secondSize = int64(1 << 20)
	if err := p.EvalJS(ctx, "window.__triggerDownload(1048576, 'big.bin')", nil); err != nil {
		t.Fatalf("trigger second download: %v", err)
	}
	second, err := p.WaitForDownload(ctx, pwcore.DownloadWaitOptions{
		FileName: "big.bin", Size: secondSize, Timeout: 30 * time.Second,
	})
	if err != nil {
		t.Fatalf("等待第二个下载: %v", err)
	}
	if second.Path == first.Path {
		t.Fatalf("同名下载返回了同一路径：%q", first.Path)
	}
	secondBytes, err := os.ReadFile(second.Path)
	if err != nil {
		t.Fatalf("独立读取第二个下载失败：%v", err)
	}
	secondSum := sha256.Sum256(secondBytes)
	if int64(len(secondBytes)) != secondSize || second.SHA256 != hex.EncodeToString(secondSum[:]) {
		t.Fatalf("第二个下载记录不一致：rec=%+v size=%d sha=%s", second, len(secondBytes), hex.EncodeToString(secondSum[:]))
	}
	firstAgain, err := os.ReadFile(first.Path)
	if err != nil || string(firstAgain) != string(firstBytes) {
		t.Fatalf("第二次同名下载覆盖了第一次文件：err=%v len=%d", err, len(firstAgain))
	}
	listed := p.Downloads()
	if len(listed) != 2 {
		t.Fatalf("Downloads 记录数=%d，期望 2：%+v", len(listed), listed)
	}
	for _, rec := range listed {
		low := strings.ToLower(filepath.Base(rec.Path))
		if strings.HasSuffix(low, ".crdownload") || strings.HasSuffix(low, ".tmp") {
			t.Fatalf("临时文件被登记为完成记录：%+v", rec)
		}
	}
	// 同 Context 的其他页面继承 Browser 下载配置，且各自事件仍归属正确页面。
	cpB, err := c.NewPage(ctx, pwcore.PageOptions{URL: srv.URL + "/download.html", WaitUntil: pwcore.WaitUntilLoad})
	if err != nil {
		t.Fatalf("NewPage B: %v", err)
	}
	pB := cpB.(*page.Page)
	const pageBSize = int64(512 << 10)
	if err := pB.EvalJS(ctx, "window.__triggerDownload(524288, 'big.bin')", nil); err != nil {
		t.Fatalf("trigger page B download: %v", err)
	}
	third, err := pB.WaitForDownload(ctx, pwcore.DownloadWaitOptions{
		FileName: "big.bin", Size: pageBSize, Timeout: 15 * time.Second,
	})
	if err != nil {
		t.Fatalf("等待同 Context 其他页面下载: %v", err)
	}
	if third.PageID != pB.ID() || third.PageID == p.ID() || third.Path == first.Path || third.Path == second.Path {
		t.Fatalf("同 Context 其他页面下载归属或路径异常：%+v", third)
	}
	t.Logf("E2E download ok: first=%s (%d bytes) second=%s (%d bytes) pageB=%s (%d bytes)",
		first.Path, first.Size, second.Path, second.Size, third.Path, third.Size)
}

// SPEC-044 AC-6：真实只读引擎无需调用 ConfigureDownload 也拒绝自然下载并保持目录无文件。
func TestM3E2EDownloadReadOnly(t *testing.T) {
	srv := m3DownloadFixtureServer(t)
	requireChromium109(t)
	m := e2eManager(t)
	cfg := e2eConfig()
	cfg.Mode = "readonly"
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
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
	cp, err := c.NewPage(ctx, pwcore.PageOptions{URL: srv.URL + "/download.html", WaitUntil: pwcore.WaitUntilLoad})
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	p := cp.(*page.Page)
	if err := p.EvalJS(ctx, "window.__triggerDownload(262144, 'denied.bin')", nil); err != nil {
		t.Fatalf("trigger read-only download: %v", err)
	}
	time.Sleep(500 * time.Millisecond)
	if got := p.Downloads(); len(got) != 0 {
		t.Fatalf("只读模式不应产生完成记录：%+v", got)
	}
	root := DownloadsDir()
	_ = filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info == nil || info.IsDir() {
			return nil
		}
		t.Fatalf("只读模式意外落入下载文件：%s", path)
		return nil
	})
}
