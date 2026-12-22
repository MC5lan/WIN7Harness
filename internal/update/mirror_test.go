package update

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"win7harness/internal/core"
)

func TestCheckUpdateMirrorFirstWithDirectFallback(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	oldKey := UpdatePublicKey
	UpdatePublicKey = ""
	defer func() { UpdatePublicKey = oldKey }()

	body, err := json.Marshal(UpdateManifest{
		Version: "1.2.0",
		Files: map[string]UpdateFile{
			"amd64": {URL: "https://github.com/owner/repo/releases/download/v1.2.0/app.exe", SHA256: strings.Repeat("a", 64)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	const original = "https://github.com/owner/repo/releases/latest/download/latest.json"
	wantCalls := make([]string, 0, len(core.GitHubMirrorPrefixes)+1)
	for _, p := range core.GitHubMirrorPrefixes {
		wantCalls = append(wantCalls, p+original)
	}
	wantCalls = append(wantCalls, original)

	var calls []string
	fetch := func(u string) ([]byte, error) {
		calls = append(calls, u)
		if u == original {
			return body, nil
		}
		return nil, errors.New("mirror down")
	}
	m, newer, err := CheckUpdate("1.1.0", original, fetch)
	if err != nil || !newer || m.Version != "1.2.0" {
		t.Fatalf("m=%+v newer=%v err=%v", m, newer, err)
	}
	if strings.Join(calls, "|") != strings.Join(wantCalls, "|") {
		t.Fatalf("应先按顺序尝试镜像再直连，实际调用：%v", calls)
	}

	// 首选镜像可用时不应再请求其它地址。
	calls = nil
	firstMirror := core.GitHubMirrorPrefix + original
	fetch = func(u string) ([]byte, error) {
		calls = append(calls, u)
		if u == firstMirror {
			return body, nil
		}
		return nil, errors.New("should not fall back")
	}
	if _, newer, err := CheckUpdate("1.1.0", original, fetch); err != nil || !newer {
		t.Fatalf("mirror ok: newer=%v err=%v", newer, err)
	}
	if len(calls) != 1 || calls[0] != firstMirror {
		t.Fatalf("镜像成功时只应请求镜像，实际：%v", calls)
	}
}

func TestDownloadUpdateMirrorFirst(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	payload := make([]byte, 2048)
	for i := range payload {
		payload[i] = byte(i)
	}
	sum := sha256.Sum256(payload)
	const original = "https://github.com/owner/repo/releases/download/v1.2.0/app.exe"
	mirror := core.GitHubMirrorPrefix + original

	var calls []string
	fetch := func(u string) ([]byte, error) {
		calls = append(calls, u)
		if u == mirror {
			return payload, nil
		}
		return nil, errors.New("should not fall back")
	}
	p, err := DownloadUpdate(UpdateFile{URL: original, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(payload))}, "amd64", fetch)
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	if p == "" {
		t.Fatal("未返回本地路径")
	}
	if len(calls) != 1 || calls[0] != mirror {
		t.Fatalf("下载应优先走镜像，实际：%v", calls)
	}
}
