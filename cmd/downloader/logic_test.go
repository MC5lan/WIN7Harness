package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestArchFor(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"native x86", map[string]string{"PROCESSOR_ARCHITECTURE": "x86"}, "386"},
		{"native x64", map[string]string{"PROCESSOR_ARCHITECTURE": "AMD64"}, "amd64"},
		{"wow64", map[string]string{"PROCESSOR_ARCHITECTURE": "x86", "PROCESSOR_ARCHITEW6432": "AMD64"}, "amd64"},
		{"case insensitive", map[string]string{"PROCESSOR_ARCHITECTURE": " amd64 "}, "amd64"},
	}
	for _, tc := range cases {
		got := archFor(func(k string) string { return tc.env[k] })
		if got != tc.want {
			t.Fatalf("%s: archFor()=%q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestDownloadCandidatesMirrorFirst(t *testing.T) {
	c := downloadCandidates("1.2.3", "amd64", "")
	if len(c) != len(defaultMirrorPrefixes)+1 {
		t.Fatalf("candidates=%+v", c)
	}
	wantAsset := "WIN7Harness-v1.2.3-amd64-Setup.exe"
	wantDirect := "https://github.com/MC5lan/WIN7Harness/releases/download/v1.2.3/" + wantAsset
	for i, prefix := range defaultMirrorPrefixes {
		if c[i].URL != prefix+wantDirect || !c[i].mirror || !strings.Contains(c[i].Label, "镜像站") {
			t.Fatalf("第 %d 候选应为镜像站 %s：%+v", i+1, prefix, c[i])
		}
	}
	last := c[len(c)-1]
	if last.URL != wantDirect || last.mirror {
		t.Fatalf("最后候选应为 GitHub 直连：%+v", last)
	}

	over := downloadCandidates("1.2.3", "386", "http://127.0.0.1:9000/v1.2.3/")
	if len(over) != 1 || over[0].URL != "http://127.0.0.1:9000/v1.2.3/WIN7Harness-v1.2.3-386-Setup.exe" {
		t.Fatalf("自定义基址 candidates=%+v", over)
	}
}

func withTestEndpoints(t *testing.T, mirror, direct http.Handler) {
	t.Helper()
	ms := httptest.NewServer(mirror)
	t.Cleanup(ms.Close)
	ds := httptest.NewServer(direct)
	t.Cleanup(ds.Close)
	oldMirror, oldBase, oldRepo := defaultMirrorPrefixes, githubBase, releaseRepo
	defaultMirrorPrefixes = []string{ms.URL + "/"}
	githubBase = ds.URL
	releaseRepo = "repo"
	t.Cleanup(func() {
		defaultMirrorPrefixes, githubBase, releaseRepo = oldMirror, oldBase, oldRepo
	})
}

func payloadAndSHA() ([]byte, string) {
	payload := make([]byte, 4096)
	for i := range payload {
		payload[i] = byte(i * 7)
	}
	sum := sha256.Sum256(payload)
	return payload, hex.EncodeToString(sum[:])
}

func TestDownloadInstallerMirrorPreferredAndReuse(t *testing.T) {
	payload, sha := payloadAndSHA()
	var mirrorHits, directHits int32
	handler := func(hits *int32, body []byte) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(hits, 1)
			if !strings.HasSuffix(r.URL.Path, "WIN7Harness-v1.2.3-amd64-Setup.exe") {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(body)
		})
	}
	withTestEndpoints(t, handler(&mirrorHits, payload), handler(&directHits, payload))

	var phases []string
	dir := t.TempDir()
	opt := DownloadOptions{
		Version: "1.2.3", Arch: "amd64", SHA: sha, Dir: dir,
		Progress: func(p Progress) { phases = append(phases, p.Phase) },
	}
	got, err := downloadInstaller(context.Background(), opt)
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	wantPath := filepath.Join(dir, "WIN7Harness-v1.2.3-amd64-Setup.exe")
	if got != wantPath {
		t.Fatalf("path=%q want %q", got, wantPath)
	}
	if atomic.LoadInt32(&mirrorHits) != 1 || atomic.LoadInt32(&directHits) != 0 {
		t.Fatalf("应只走镜像站：mirror=%d direct=%d", mirrorHits, directHits)
	}
	data, err := os.ReadFile(got)
	if err != nil || !bytes.Equal(data, payload) {
		t.Fatalf("文件内容不一致：err=%v len=%d", err, len(data))
	}
	joined := strings.Join(phases, ",")
	if !strings.Contains(joined, "downloading") || !strings.Contains(joined, "verifying") || !strings.Contains(joined, "ready") {
		t.Fatalf("进度阶段不完整：%s", joined)
	}
	if _, err := os.Stat(got + ".download"); !os.IsNotExist(err) {
		t.Fatal("临时文件应已重命名清理")
	}

	// 第二次应直接复用已校验文件，不再发请求。
	phases = nil
	if _, err := downloadInstaller(context.Background(), opt); err != nil {
		t.Fatalf("reuse: %v", err)
	}
	if atomic.LoadInt32(&mirrorHits) != 1 || atomic.LoadInt32(&directHits) != 0 {
		t.Fatalf("复用不应重新下载：mirror=%d direct=%d", mirrorHits, directHits)
	}
	if len(phases) == 0 || phases[0] != "ready" {
		t.Fatalf("复用应直接 ready：%v", phases)
	}
}

func TestDownloadInstallerFallsBackToDirect(t *testing.T) {
	payload, sha := payloadAndSHA()
	var mirrorHits, directHits int32
	mirror := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&mirrorHits, 1)
		http.Error(w, "mirror down", http.StatusServiceUnavailable)
	})
	direct := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&directHits, 1)
		_, _ = w.Write(payload)
	})
	withTestEndpoints(t, mirror, direct)

	path, err := downloadInstaller(context.Background(), DownloadOptions{
		Version: "1.2.3", Arch: "386", SHA: sha, Dir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("应回退直连成功：%v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("文件不存在：%v", err)
	}
	if atomic.LoadInt32(&mirrorHits) != 1 || atomic.LoadInt32(&directHits) != 1 {
		t.Fatalf("mirror=%d direct=%d", mirrorHits, directHits)
	}
}

func TestDownloadInstallerRejectsBadSHA(t *testing.T) {
	payload, _ := payloadAndSHA()
	bad := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(payload) })
	withTestEndpoints(t, bad, bad)

	dir := t.TempDir()
	_, err := downloadInstaller(context.Background(), DownloadOptions{
		Version: "1.2.3", Arch: "amd64", SHA: strings.Repeat("0", 64), Dir: dir,
	})
	if err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("应报 SHA-256 校验失败：%v", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("失败后不应残留文件：%v", entries)
	}
}

func TestDownloadInstallerRequiresBuildParams(t *testing.T) {
	if _, err := downloadInstaller(context.Background(), DownloadOptions{Arch: "amd64", SHA: "x"}); err == nil {
		t.Fatal("缺版本号应失败")
	}
	if _, err := downloadInstaller(context.Background(), DownloadOptions{Version: "1.2.3", Arch: "amd64"}); err == nil {
		t.Fatal("缺 SHA 应失败")
	}
	if _, err := downloadInstaller(context.Background(), DownloadOptions{Version: "1.2.3", Arch: "arm64", SHA: "x"}); err == nil {
		t.Fatal("不支持架构应失败")
	}
}
