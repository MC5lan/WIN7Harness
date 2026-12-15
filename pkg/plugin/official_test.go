package plugin

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"win7harness/internal/core"
)

func TestOfficialIndexDefaults(t *testing.T) {
	u, err := url.Parse(DefaultIndexURL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		t.Fatalf("DefaultIndexURL=%q", DefaultIndexURL)
	}
	raw, err := base64.StdEncoding.DecodeString(OfficialIndexPubkey)
	if err != nil || len(raw) != 32 {
		t.Fatalf("OfficialIndexPubkey 不是 32 字节 Ed25519 公钥：%v", err)
	}
	keys := TrustedIndexKeys(nil)
	if keys[OfficialIndexKeyID] != OfficialIndexPubkey {
		t.Fatalf("官方公钥没有进入 TrustedIndexKeys：%+v", keys)
	}
}

// TestOfficialTrustFilesMatch 保证仓库里的信任根与内置公钥一致。
func TestOfficialTrustFilesMatch(t *testing.T) {
	root := filepath.Join("..", "..", "registry", "trust")
	pub, err := os.ReadFile(filepath.Join(root, "index.pub"))
	if err != nil {
		t.Fatalf("读取 index.pub 失败：%v", err)
	}
	if got := strings.TrimSpace(string(pub)); got != OfficialIndexPubkey {
		t.Fatalf("registry/trust/index.pub=%q，内置公钥=%q", got, OfficialIndexPubkey)
	}
	keysRaw, err := os.ReadFile(filepath.Join(root, "index.keys"))
	if err != nil {
		t.Fatalf("读取 index.keys 失败：%v", err)
	}
	want := OfficialIndexKeyID + "=" + OfficialIndexPubkey
	found := false
	for _, line := range strings.Split(strings.ReplaceAll(string(keysRaw), "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == want {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("registry/trust/index.keys 缺少 %q", want)
	}
}

func TestCommittedOfficialIndex(t *testing.T) {
	root := filepath.Join("..", "..", "registry")
	raw, err := os.ReadFile(filepath.Join(root, "index.json"))
	if err != nil {
		t.Fatalf("读取官方索引失败：%v", err)
	}
	sigRaw, err := os.ReadFile(filepath.Join(root, "index.sig.json"))
	if err != nil {
		t.Fatalf("读取官方索引签名失败：%v", err)
	}
	sig, err := ParseIndexSignature(sigRaw)
	if err != nil {
		t.Fatalf("解析官方索引签名失败：%v", err)
	}
	keyID, err := VerifyIndexSignature(raw, sig, map[string]string{OfficialIndexKeyID: OfficialIndexPubkey})
	if err != nil {
		t.Fatalf("官方索引验签失败：%v", err)
	}
	if keyID != OfficialIndexKeyID {
		t.Fatalf("keyID=%q", keyID)
	}
	idx, warnings, err := ParseIndex(raw)
	if err != nil {
		t.Fatalf("解析官方索引失败：%v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("官方索引有警告：%v", warnings)
	}
	for _, p := range idx.Plugins {
		for _, v := range p.Versions {
			u, err := url.Parse(v.Download)
			if err != nil || path.Base(u.Path) == "" {
				t.Fatalf("%s 下载地址无效：%q", p.ID, v.Download)
			}
			zipPath := filepath.Join(root, "plugins", path.Base(u.Path))
			data, err := os.ReadFile(zipPath)
			if err != nil {
				t.Fatalf("读取 %s 失败：%v", zipPath, err)
			}
			sum := sha256.Sum256(data)
			if got := hex.EncodeToString(sum[:]); got != v.SHA256 {
				t.Fatalf("%s 官方包 SHA256=%s，索引=%s", p.ID, got, v.SHA256)
			}
			if int64(len(data)) != v.Size {
				t.Fatalf("%s 官方包大小=%d，索引=%d", p.ID, len(data), v.Size)
			}
		}
	}
}

// TestCommittedOfficialIndexFetch 用真实官方索引/签名走客户端 HTTP 拉取与验签路径。
func TestCommittedOfficialIndexFetch(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	root := filepath.Join("..", "..", "registry")
	raw, err := os.ReadFile(filepath.Join(root, "index.json"))
	if err != nil {
		t.Fatalf("读取官方索引失败：%v", err)
	}
	sigRaw, err := os.ReadFile(filepath.Join(root, "index.sig.json"))
	if err != nil {
		t.Fatalf("读取官方索引签名失败：%v", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/index.json", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(raw) })
	mux.HandleFunc("/index.sig.json", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(sigRaw) })
	srv := httptest.NewServer(mux)
	defer srv.Close()

	opts := DefaultIndexOptions()
	opts.URL = srv.URL + "/index.json"
	opts.HTTPClient = srv.Client()
	opts.Keys = map[string]string{OfficialIndexKeyID: OfficialIndexPubkey}
	idx, st, err := FetchIndex(context.Background(), &core.Config{}, opts)
	if err != nil {
		t.Fatalf("FetchIndex: %v", err)
	}
	if !st.Verified || st.KeyID != OfficialIndexKeyID || st.Count == 0 {
		t.Fatalf("status=%+v", st)
	}
	if idx == nil || len(idx.Plugins) == 0 {
		t.Fatalf("index=%+v", idx)
	}
}
