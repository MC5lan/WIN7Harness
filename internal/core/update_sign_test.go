package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func signedTestManifest(t *testing.T) (*UpdateManifest, ed25519.PrivateKey, string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	m := &UpdateManifest{
		Version: "1.36.0",
		Notes:   "signed test manifest",
		Files: map[string]UpdateFile{
			"amd64": {
				URL:    "https://example.com/WIN7Harness-amd64.exe",
				SHA256: strings.Repeat("a", 64),
				Size:   12345678,
			},
		},
	}
	if err := SignUpdateManifest(m, priv); err != nil {
		t.Fatal(err)
	}
	return m, priv, base64.StdEncoding.EncodeToString(pub)
}

func TestUpdateManifestSignatureRoundTrip(t *testing.T) {
	m, _, pub := signedTestManifest(t)
	old := UpdatePublicKey
	UpdatePublicKey = pub
	defer func() { UpdatePublicKey = old }()

	body, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	fetch := func(string) ([]byte, error) { return body, nil }
	got, newer, err := CheckUpdate("1.35.0", "http://example.com/latest.json", fetch)
	if err != nil {
		t.Fatalf("签名清单被拒绝：%v", err)
	}
	if !newer || got.Version != "1.36.0" {
		t.Fatalf("newer=%v version=%q", newer, got.Version)
	}
}

func TestUpdateManifestTamperRejected(t *testing.T) {
	m, _, pub := signedTestManifest(t)
	old := UpdatePublicKey
	UpdatePublicKey = pub
	defer func() { UpdatePublicKey = old }()

	// 签名后改版本号：SHA/URL 都没变，但 canonical payload 变了。
	m.Version = "9.9.9"
	body, _ := json.Marshal(m)
	fetch := func(string) ([]byte, error) { return body, nil }
	if _, _, err := CheckUpdate("1.35.0", "http://example.com/latest.json", fetch); err == nil {
		t.Fatal("篡改后的清单应验签失败")
	}
}

func TestUpdateManifestMissingSignatureRejectedWhenKeySet(t *testing.T) {
	m, _, pub := signedTestManifest(t)
	m.Signature = ""
	m.SignatureV2 = ""
	old := UpdatePublicKey
	UpdatePublicKey = pub
	defer func() { UpdatePublicKey = old }()

	if err := VerifyUpdateManifest(m, pub); err == nil {
		t.Fatal("缺签名应失败")
	}
}

func TestVerifyUpdateManifestRejectsBadKey(t *testing.T) {
	m, _, _ := signedTestManifest(t)
	if err := VerifyUpdateManifest(m, "not-base64"); err == nil {
		t.Fatal("非法公钥应失败")
	}
}

func TestSignUpdateManifestRejectsShortKey(t *testing.T) {
	m := &UpdateManifest{Version: "1.36.0"}
	if err := SignUpdateManifest(m, ed25519.PrivateKey{1, 2, 3}); err == nil {
		t.Fatal("短私钥应失败")
	}
}

func resignManifest(t *testing.T, m *UpdateManifest, priv ed25519.PrivateKey) {
	t.Helper()
	m.Signature = ""
	m.SignatureV2 = ""
	if err := SignUpdateManifest(m, priv); err != nil {
		t.Fatal(err)
	}
}

func checkSignedManifest(t *testing.T, m *UpdateManifest, pub, current string) error {
	t.Helper()
	body, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	old := UpdatePublicKey
	UpdatePublicKey = pub
	defer func() { UpdatePublicKey = old }()
	_, _, err = CheckUpdate(current, "http://example.com/latest.json", func(string) ([]byte, error) {
		return body, nil
	})
	return err
}

func TestSignUpdateManifestSignsBothVersions(t *testing.T) {
	m, _, pub := signedTestManifest(t)
	if m.Signature == "" || m.SignatureV2 == "" {
		t.Fatal("应同时生成 v1/v2 签名")
	}
	pubKey, _ := base64.StdEncoding.DecodeString(pub)
	v1, _ := canonicalManifestPayload(m)
	sig, _ := base64.StdEncoding.DecodeString(m.Signature)
	if !ed25519.Verify(ed25519.PublicKey(pubKey), v1, sig) {
		t.Fatal("v1 签名应能被老 canonical payload 验证")
	}
	v2, _ := canonicalManifestPayloadV2(m)
	sig2, _ := base64.StdEncoding.DecodeString(m.SignatureV2)
	if !ed25519.Verify(ed25519.PublicKey(pubKey), v2, sig2) {
		t.Fatal("v2 签名应能被扩展 canonical payload 验证")
	}
}

func TestUpdateManifestNotAfter(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	m, priv, _ := signedTestManifest(t)
	m.NotAfter = time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	resignManifest(t, m, priv)
	if err := checkSignedManifest(t, m, mustPub(t, priv), "1.35.0"); err == nil || !strings.Contains(err.Error(), "过期") {
		t.Fatalf("过期清单应拒绝：%v", err)
	}

	m.NotAfter = time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	resignManifest(t, m, priv)
	if err := checkSignedManifest(t, m, mustPub(t, priv), "1.35.0"); err != nil {
		t.Fatalf("未过期清单应通过：%v", err)
	}
}

func TestUpdateManifestMinVersion(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	m, priv, _ := signedTestManifest(t)
	m.Version = "1.37.0"
	m.MinVersion = "1.36.0"
	resignManifest(t, m, priv)
	pub := mustPub(t, priv)
	if err := checkSignedManifest(t, m, pub, "1.35.0"); err == nil || !strings.Contains(err.Error(), "最低升级版本") {
		t.Fatalf("低于 min_version 应拒绝：%v", err)
	}
	if err := checkSignedManifest(t, m, pub, "1.36.0"); err != nil {
		t.Fatalf("达到 min_version 应通过：%v", err)
	}
}

func TestUpdateManifestSequenceReplay(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	m, priv, _ := signedTestManifest(t)
	m.Version = "1.37.0"
	m.Sequence = 100
	resignManifest(t, m, priv)
	pub := mustPub(t, priv)
	if err := checkSignedManifest(t, m, pub, "1.36.0"); err != nil {
		t.Fatalf("首次清单应通过：%v", err)
	}
	if err := checkSignedManifest(t, m, pub, "1.36.0"); err != nil {
		t.Fatalf("同序号同版本重复检查应幂等：%v", err)
	}

	old := *m
	old.Version = "1.38.0"
	old.Sequence = 99
	resignManifest(t, &old, priv)
	if err := checkSignedManifest(t, &old, pub, "1.36.0"); err == nil || !strings.Contains(err.Error(), "序号回退") {
		t.Fatalf("序号回退应拒绝：%v", err)
	}

	newer := *m
	newer.Version = "1.38.0"
	newer.Sequence = 101
	resignManifest(t, &newer, priv)
	if err := checkSignedManifest(t, &newer, pub, "1.36.0"); err != nil {
		t.Fatalf("递增序号应通过：%v", err)
	}
}

func TestVerifyUpdateManifestRequiresV2ForNewFields(t *testing.T) {
	m, _, pub := signedTestManifest(t)
	m.NotAfter = time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	m.SignatureV2 = ""
	if err := VerifyUpdateManifest(m, pub); err == nil {
		t.Fatal("扩展字段没有 signature_v2 应拒绝")
	}
}

func TestParseUpdateManifestRejectsBadTUF(t *testing.T) {
	cases := []string{
		`{"version":"1.2.3","not_after":"not-a-time"}`,
		`{"version":"1.2.3","min_version":"bad"}`,
		`{"version":"1.2.3","sequence":-1}`,
	}
	for _, body := range cases {
		if _, err := ParseUpdateManifest([]byte(body)); err == nil {
			t.Fatalf("坏清单应拒绝：%s", body)
		}
	}
}

// 新客户端（v2.1+）只接受带 signature_v2 的清单；v1 仅用于更老客户端兼容。
func TestV1OnlyRejected(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	m, priv, _ := signedTestManifest(t)
	m.Version = "2.1.0"
	resignManifest(t, m, priv)
	m.SignatureV2 = ""
	if err := checkSignedManifest(t, m, mustPub(t, priv), "2.0.3"); err == nil || !strings.Contains(err.Error(), "signature_v2") {
		t.Fatalf("v1-only 清单应拒绝：%v", err)
	}
}

// 本地已经见过 v2 序号后，同样不能退回 v1-only 清单。
func TestV1OnlyRejectedAfterSequenceStored(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	if err := saveUpdateState(updateState{Sequence: 100, Version: "2.0.4"}); err != nil {
		t.Fatal(err)
	}
	m, priv, _ := signedTestManifest(t)
	m.Version = "2.1.0"
	resignManifest(t, m, priv)
	m.SignatureV2 = ""
	if err := checkSignedManifest(t, m, mustPub(t, priv), "2.0.3"); err == nil || !strings.Contains(err.Error(), "signature_v2") {
		t.Fatalf("已有序号后应拒绝 v1-only：%v", err)
	}
}

func mustPub(t *testing.T, priv ed25519.PrivateKey) string {
	t.Helper()
	return base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey))
}
