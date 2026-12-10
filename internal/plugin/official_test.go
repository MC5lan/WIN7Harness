package plugin

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"testing"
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
