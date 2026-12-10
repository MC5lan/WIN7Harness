package plugin

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"strings"
	"testing"

	"win7harness/internal/core"
)

func manifestForVersion(version string) string {
	return strings.Replace(validManifestJSON(), `"version": "1.2.3"`, `"version": "`+version+`"`, 1)
}

func zipForVersion(t *testing.T, version string, priv ed25519.PrivateKey) string {
	t.Helper()
	manifest := manifestForVersion(version)
	entries := []zipEntry{
		{name: ManifestFile, body: manifest},
		{name: "server.js", body: "console.log('ok')"},
	}
	if priv != nil {
		pub := priv.Public().(ed25519.PublicKey)
		sum := sha256.Sum256([]byte(manifest))
		sig := ed25519.Sign(priv, []byte(manifest))
		body := fmt.Sprintf(`{"schema_version":1,"algo":"ed25519","manifest_sha256":%q,"pubkey":%q,"signature":%q}`,
			fmt.Sprintf("%x", sum), base64.StdEncoding.EncodeToString(pub), base64.StdEncoding.EncodeToString(sig))
		entries = append(entries, zipEntry{name: SignatureFile, body: body})
	}
	return writeTestZip(t, entries)
}

func installVersion(t *testing.T, cfg *core.Config, version string, priv ed25519.PrivateKey) {
	t.Helper()
	if _, err := InstallLocal(zipForVersion(t, version, priv), cfg, func(*core.Config) error { return nil }); err != nil {
		t.Fatalf("安装 %s: %v", version, err)
	}
}

func upgradeTo(t *testing.T, cfg *core.Config, version string, priv ed25519.PrivateKey) error {
	t.Helper()
	_, err := Upgrade(zipForVersion(t, version, priv), InstallOptions{Source: "local"}, cfg,
		func(*core.Config) error { return nil })
	return err
}

func TestUpgradeKeepsPreviousAndPrunesOlder(t *testing.T) {
	cfg := newTestConfig(t)
	installVersion(t, cfg, "1.0.0", nil)
	if err := upgradeTo(t, cfg, "1.1.0", nil); err != nil {
		t.Fatalf("升级 1.1.0: %v", err)
	}
	if err := upgradeTo(t, cfg, "1.2.0", nil); err != nil {
		t.Fatalf("升级 1.2.0: %v", err)
	}
	if len(cfg.Plugins) != 1 {
		t.Fatalf("升级不应新增记录：%+v", cfg.Plugins)
	}
	rec := cfg.Plugins[0]
	if rec.Version != "1.2.0" || rec.Previous != "1.1.0" {
		t.Fatalf("版本/回滚记录不对：%+v", rec)
	}
	if _, err := os.Stat(VersionDir("demo-plugin", "1.0.0")); !os.IsNotExist(err) {
		t.Fatalf("更旧版本目录应被清理：%v", err)
	}
	for _, v := range []string{"1.1.0", "1.2.0"} {
		if _, err := os.Stat(VersionDir("demo-plugin", v)); err != nil {
			t.Fatalf("应保留版本 %s：%v", v, err)
		}
	}
}

func TestUpgradeRejectsLowerVersion(t *testing.T) {
	cfg := newTestConfig(t)
	installVersion(t, cfg, "1.2.0", nil)
	err := upgradeTo(t, cfg, "1.1.0", nil)
	if err == nil || !strings.Contains(err.Error(), "版本未提升") {
		t.Fatalf("低版本应拒绝：%v", err)
	}
	if cfg.Plugins[0].Version != "1.2.0" {
		t.Fatal("失败后不应改变当前版本")
	}
}

func TestUpgradeRejectsUnsignedWhenOldSigned(t *testing.T) {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := newTestConfig(t)
	installVersion(t, cfg, "1.0.0", priv)
	err := upgradeTo(t, cfg, "1.1.0", nil)
	if err == nil || !strings.Contains(err.Error(), "缺少作者签名") {
		t.Fatalf("应拒绝无签名升级：%v", err)
	}
}

func TestUpgradeRejectsPublisherChange(t *testing.T) {
	_, privA, _ := ed25519.GenerateKey(rand.Reader)
	_, privB, _ := ed25519.GenerateKey(rand.Reader)
	cfg := newTestConfig(t)
	installVersion(t, cfg, "1.0.0", privA)
	err := upgradeTo(t, cfg, "1.1.0", privB)
	if err == nil || !strings.Contains(err.Error(), "发布者变更") {
		t.Fatalf("应拒绝发布者变更：%v", err)
	}
}

func TestRollbackRestoresPrevious(t *testing.T) {
	cfg := newTestConfig(t)
	installVersion(t, cfg, "1.0.0", nil)
	if err := upgradeTo(t, cfg, "1.1.0", nil); err != nil {
		t.Fatal(err)
	}
	cfg.Plugins[0].Enabled = true
	if err := Rollback(cfg, "demo-plugin", func(*core.Config) error { return nil }); err != nil {
		t.Fatalf("回滚: %v", err)
	}
	rec := cfg.Plugins[0]
	if rec.Version != "1.0.0" || rec.Previous != "1.1.0" || !rec.Enabled {
		t.Fatalf("回滚后状态不对：%+v", rec)
	}
	if _, err := os.Stat(VersionDir("demo-plugin", "1.0.0")); err != nil {
		t.Fatalf("回滚目标目录应存在：%v", err)
	}
}

func TestRollbackWithoutPreviousFails(t *testing.T) {
	cfg := newTestConfig(t)
	installVersion(t, cfg, "1.0.0", nil)
	err := Rollback(cfg, "demo-plugin", func(*core.Config) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "没有可回滚") {
		t.Fatalf("无 previous 应拒绝：%v", err)
	}
}

func TestRollbackMissingTargetKeepsCurrent(t *testing.T) {
	cfg := newTestConfig(t)
	installVersion(t, cfg, "1.0.0", nil)
	cfg.Plugins[0].Previous = "9.9.9"
	err := Rollback(cfg, "demo-plugin", func(*core.Config) error { return nil })
	if err == nil {
		t.Fatal("目标不存在应拒绝")
	}
	if cfg.Plugins[0].Version != "1.0.0" || cfg.Plugins[0].Previous != "9.9.9" {
		t.Fatalf("失败后不应改配置：%+v", cfg.Plugins[0])
	}
}
