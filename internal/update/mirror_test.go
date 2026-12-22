package update

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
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
	const mirror = "https://gh-proxy.com/" + original

	var calls []string
	fetch := func(u string) ([]byte, error) {
		calls = append(calls, u)
		if u == mirror {
			return nil, errors.New("mirror down")
		}
		if u == original {
			return body, nil
		}
		return nil, errors.New("unexpected " + u)
	}
	m, newer, err := CheckUpdate("1.1.0", original, fetch)
	if err != nil || !newer || m.Version != "1.2.0" {
		t.Fatalf("m=%+v newer=%v err=%v", m, newer, err)
	}
	if len(calls) != 2 || calls[0] != mirror || calls[1] != original {
		t.Fatalf("应先镜像后直连，实际调用：%v", calls)
	}

	// 镜像可用时不应再请求原始 GitHub 地址。
	calls = nil
	fetch = func(u string) ([]byte, error) {
		calls = append(calls, u)
		if u == mirror {
			return body, nil
		}
		return nil, errors.New("should not fall back")
	}
	if _, newer, err := CheckUpdate("1.1.0", original, fetch); err != nil || !newer {
		t.Fatalf("mirror ok: newer=%v err=%v", newer, err)
	}
	if len(calls) != 1 || calls[0] != mirror {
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
	const mirror = "https://gh-proxy.com/" + original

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
