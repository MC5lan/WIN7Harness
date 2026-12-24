//go:build windows

package webchat

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"win7harness/internal/core"
	"win7harness/pkg/plugin"
)

func testMarketPackage(t *testing.T) ([]byte, string) {
	t.Helper()
	manifest := map[string]interface{}{
		"schema_version": 1, "id": "example-weather", "name": "Weather",
		"version": "1.0.0", "description": "Weather tools", "author": "example",
		"api_version": 1, "min_app_version": "1.0.0",
		"permissions": []string{"process.exec"},
		"mcp":         map[string]interface{}{"command": ".\\server.exe", "args": []string{}, "env": []string{}, "cwd": "."},
		"tags":        []string{"weather"},
	}
	rawManifest, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(rawManifest)
	sigObj := map[string]interface{}{
		"schema_version":  1,
		"algo":            "ed25519",
		"manifest_sha256": hex.EncodeToString(sum[:]),
		"pubkey":          base64.StdEncoding.EncodeToString(pub),
		"signature":       base64.StdEncoding.EncodeToString(ed25519.Sign(priv, rawManifest)),
	}
	rawSig, _ := json.Marshal(sigObj)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range []struct {
		name string
		body []byte
	}{
		{plugin.ManifestFile, rawManifest},
		{plugin.SignatureFile, rawSig},
		{"server.exe", []byte("fake")},
	} {
		w, err := zw.Create(e.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(e.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), base64.StdEncoding.EncodeToString(pub)
}

func testMarketIndex(t *testing.T, download string, zipBytes []byte, authorPub string) (raw, sigRaw []byte, keys map[string]string) {
	t.Helper()
	return testMarketIndexVersion(t, "1.0.0", download, zipBytes, authorPub)
}

func testMarketIndexVersion(t *testing.T, version, download string, zipBytes []byte, authorPub string) (raw, sigRaw []byte, keys map[string]string) {
	t.Helper()
	sum := sha256.Sum256(zipBytes)
	doc := map[string]interface{}{
		"schema_version": 1,
		"generated_at":   "2026-12-10T00:00:00Z",
		"plugins": []map[string]interface{}{{
			"id": "example-weather", "name": "Weather", "summary": "Weather tools",
			"author": "example", "homepage": "https://example.com", "tags": []string{"weather"},
			"versions": []map[string]interface{}{{
				"version": version, "min_app_version": "1.0.0",
				"download": download, "sha256": hex.EncodeToString(sum[:]),
				"size": len(zipBytes), "permissions": []string{"process.exec"},
				"author_pubkey": authorPub, "published_at": "2026-12-10T00:00:00Z",
			}},
		}},
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	ipub, ipriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	isum := sha256.Sum256(raw)
	sigObj := map[string]interface{}{
		"schema_version": 1, "key_id": "market",
		"index_sha256": hex.EncodeToString(isum[:]),
		"signature":    base64.StdEncoding.EncodeToString(ed25519.Sign(ipriv, raw)),
	}
	sigRaw, _ = json.Marshal(sigObj)
	return raw, sigRaw, map[string]string{"market": base64.StdEncoding.EncodeToString(ipub)}
}

func marketPackageVersion(t *testing.T, version string, pub ed25519.PublicKey, priv ed25519.PrivateKey) []byte {
	t.Helper()
	manifest := map[string]interface{}{
		"schema_version": 1, "id": "example-weather", "name": "Weather",
		"version": version, "description": "Weather tools", "author": "example",
		"api_version": 1, "min_app_version": "1.0.0",
		"permissions": []string{"process.exec"},
		"mcp":         map[string]interface{}{"command": ".\\server.exe", "args": []string{}, "env": []string{}, "cwd": "."},
		"tags":        []string{"weather"},
	}
	rawManifest, _ := json.Marshal(manifest)
	sum := sha256.Sum256(rawManifest)
	sigObj := map[string]interface{}{
		"schema_version": 1, "algo": "ed25519",
		"manifest_sha256": hex.EncodeToString(sum[:]),
		"pubkey":          base64.StdEncoding.EncodeToString(pub),
		"signature":       base64.StdEncoding.EncodeToString(ed25519.Sign(priv, rawManifest)),
	}
	rawSig, _ := json.Marshal(sigObj)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range []struct {
		name string
		body []byte
	}{{plugin.ManifestFile, rawManifest}, {plugin.SignatureFile, rawSig}, {"server.exe", []byte("fake")}} {
		w, _ := zw.Create(e.name)
		_, _ = w.Write(e.body)
	}
	_ = zw.Close()
	return buf.Bytes()
}

func TestPluginMarketUpgradeAndRollback(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	t.Setenv("NO_PROXY", "127.0.0.1,localhost")
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	v1zip := marketPackageVersion(t, "1.0.0", pub, priv)
	v2zip := marketPackageVersion(t, "2.0.0", pub, priv)
	v1Path := filepath.Join(t.TempDir(), "v1.zip")
	if err := os.WriteFile(v1Path, v1zip, 0o644); err != nil {
		t.Fatal(err)
	}
	authorPub := base64.StdEncoding.EncodeToString(pub)
	cfg := &core.Config{WorkDir: t.TempDir()}
	if _, err := plugin.InstallLocalWithOptions(v1Path, plugin.InstallOptions{
		Source: "local", RequireSignature: true,
	}, cfg, func(c *core.Config) error { return c.Save() }); err != nil {
		t.Fatalf("install v1: %v", err)
	}

	var indexRaw, indexSig []byte
	var keys map[string]string
	mux := http.NewServeMux()
	mux.HandleFunc("/plugin.zip", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(v2zip)
	})
	mux.HandleFunc("/index.json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(indexRaw)
	})
	mux.HandleFunc("/index.sig.json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(indexSig)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	indexRaw, indexSig, keys = testMarketIndexVersion(t, "2.0.0", srv.URL+"/plugin.zip", v2zip, authorPub)
	cfg.PluginIndexURL = srv.URL + "/index.json"
	cfg.PluginIndexKeys = []core.PluginIndexKey{{KeyID: "market", Pubkey: keys["market"]}}
	opts := plugin.DefaultIndexOptions()
	opts.HTTPClient = srv.Client()
	opts.Keys = keys
	if _, _, err := plugin.FetchIndex(context.Background(), cfg, opts); err != nil {
		t.Fatalf("seed index: %v", err)
	}

	b := &Backend{cfg: cfg, workDir: t.TempDir(), runtimes: map[string]*sessionRuntime{}}
	pv, err := b.pluginMarketPreview("example-weather", "2.0.0")
	if err != nil {
		t.Fatalf("preview update: %v", err)
	}
	if pv["update"] != true || pv["current_version"] != "1.0.0" {
		t.Fatalf("preview=%+v", pv)
	}
	if _, err := b.pluginMarketInstall("example-weather", "2.0.0"); err != nil {
		t.Fatalf("start upgrade: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		b.pluginMu.RLock()
		version := ""
		if len(b.cfg.Plugins) > 0 {
			version = b.cfg.Plugins[0].Version
		}
		b.pluginMu.RUnlock()
		if version == "2.0.0" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("upgrade timeout, version=%q", version)
		}
		time.Sleep(20 * time.Millisecond)
	}
	b.pluginMu.RLock()
	rec := b.cfg.Plugins[0]
	b.pluginMu.RUnlock()
	if rec.Previous != "1.0.0" || rec.PreviousVerified != true {
		t.Fatalf("upgraded record=%+v", rec)
	}
	if view, err := b.rollbackPlugin("example-weather"); err != nil {
		t.Fatalf("rollback: %v", err)
	} else if got := view["installed"].([]map[string]interface{}); len(got) != 1 || got[0]["version"] != "1.0.0" {
		t.Fatalf("view=%+v", view)
	}
	b.pluginMu.RLock()
	rec = b.cfg.Plugins[0]
	b.pluginMu.RUnlock()
	if rec.Version != "1.0.0" || rec.Previous != "2.0.0" {
		t.Fatalf("rolled record=%+v", rec)
	}
}

func TestPluginMarketCachedPreviewAndInstall(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	t.Setenv("NO_PROXY", "127.0.0.1,localhost")
	zipBytes, authorPub := testMarketPackage(t)

	// 先建服务器，再生成引用 srv.URL 的索引；handler 闭包读取后填入的切片。
	var indexRaw, indexSig []byte
	var keys map[string]string
	mux := http.NewServeMux()
	mux.HandleFunc("/plugin.zip", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(zipBytes)
	})
	mux.HandleFunc("/index.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(indexRaw)
	})
	mux.HandleFunc("/index.sig.json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(indexSig)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	indexRaw, indexSig, keys = testMarketIndex(t, srv.URL+"/plugin.zip", zipBytes, authorPub)

	cfg := &core.Config{
		PluginIndexURL: srv.URL + "/index.json",
		PluginIndexKeys: []core.PluginIndexKey{
			{KeyID: "market", Pubkey: keys["market"]},
		},
	}
	opts := plugin.DefaultIndexOptions()
	opts.HTTPClient = srv.Client()
	opts.Keys = keys
	if _, _, err := plugin.FetchIndex(context.Background(), cfg, opts); err != nil {
		t.Fatalf("seed index: %v", err)
	}

	b := &Backend{cfg: cfg, workDir: t.TempDir(), runtimes: map[string]*sessionRuntime{}}
	market := b.pluginMarketCached()
	items, _ := market["plugins"].([]map[string]interface{})
	if len(items) != 1 || items[0]["id"] != "example-weather" || items[0]["compatible"] != true {
		t.Fatalf("market=%+v", market)
	}
	if _, err := b.pluginMarketPreview("example-weather", "1.0.0"); err != nil {
		t.Fatalf("preview: %v", err)
	}
	if _, err := b.pluginMarketInstall("example-weather", "1.0.0"); err != nil {
		t.Fatalf("install start: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		b.pluginMu.RLock()
		n := len(b.cfg.Plugins)
		b.pluginMu.RUnlock()
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("market install timeout")
		}
		time.Sleep(20 * time.Millisecond)
	}
	b.pluginMu.RLock()
	rec := b.cfg.Plugins[0]
	b.pluginMu.RUnlock()
	if rec.ID != "example-weather" || rec.Version != "1.0.0" || rec.Source != "registry" || rec.Enabled || !rec.Verified {
		t.Fatalf("plugin record=%+v", rec)
	}
	m, err := plugin.ManifestFor(rec)
	if err != nil {
		t.Fatalf("ManifestFor: %v", err)
	}
	if m.MCP.Command != ".\\server.exe" {
		t.Fatalf("manifest=%+v", m)
	}
	if _, err := b.pluginMarketPreview("example-weather", "1.0.0"); err == nil {
		t.Fatal("已安装版本不应再次预览安装")
	}
}

func TestPluginRecentErrorViews(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	cfg := &core.Config{Plugins: []core.PluginConfig{{ID: "example-weather", Version: "1.0.0"}}}
	b := &Backend{cfg: cfg, runtimes: map[string]*sessionRuntime{}}
	b.recordPluginError("example-weather", plugin.NewError(plugin.StageDeps, "example-weather", "1.0.0", "enable",
		errors.New("missing dep token=SECRET")))
	view := b.pluginView()
	items, _ := view["installed"].([]map[string]interface{})
	if len(items) != 1 || items[0]["last_error_stage"] != "deps" || items[0]["last_error_at"] == "" {
		t.Fatalf("plugin view=%+v", view)
	}
	if strings.Contains(items[0]["last_error"].(string), "SECRET") {
		t.Fatalf("last_error not redacted: %v", items[0]["last_error"])
	}

	idx := &plugin.Index{SchemaVersion: 1, Plugins: []plugin.IndexPlugin{{
		ID: "example-weather", Name: "Weather",
		Versions: []plugin.IndexVersion{{
			Version: "1.0.0", MinAppVersion: "1.0.0",
			Download: "https://example.com/p.zip", SHA256: strings.Repeat("a", 64), AuthorPubkey: "x",
		}},
	}}}
	market := b.pluginMarketView(idx, plugin.IndexStatus{Verified: true, Count: 1}, nil, "")
	mitems, _ := market["plugins"].([]map[string]interface{})
	if len(mitems) != 1 || mitems[0]["last_error_stage"] != "deps" {
		t.Fatalf("market view=%+v", market)
	}
}

func TestPluginMarketDefaultsToOfficialIndex(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	b := &Backend{cfg: &core.Config{}}
	view := b.pluginMarketCached()
	if view["url"] != plugin.DefaultIndexURL || view["default_url"] != plugin.DefaultIndexURL {
		t.Fatalf("market view=%+v", view)
	}
	if view["configured"] != true {
		t.Fatalf("官方默认索引应视为已配置：%+v", view)
	}
}

func TestPluginMarketInstallDepsNoSteps(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	t.Setenv("NO_PROXY", "127.0.0.1,localhost")
	zipBytes, authorPub := testMarketPackage(t)

	var indexRaw, indexSig []byte
	var keys map[string]string
	mux := http.NewServeMux()
	mux.HandleFunc("/plugin.zip", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(zipBytes) })
	mux.HandleFunc("/index.json", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(indexRaw) })
	mux.HandleFunc("/index.sig.json", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(indexSig) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	indexRaw, indexSig, keys = testMarketIndex(t, srv.URL+"/plugin.zip", zipBytes, authorPub)

	cfg := &core.Config{
		PluginIndexURL:  srv.URL + "/index.json",
		PluginIndexKeys: []core.PluginIndexKey{{KeyID: "market", Pubkey: keys["market"]}},
	}
	opts := plugin.DefaultIndexOptions()
	opts.HTTPClient = srv.Client()
	opts.Keys = keys
	if _, _, err := plugin.FetchIndex(context.Background(), cfg, opts); err != nil {
		t.Fatalf("seed index: %v", err)
	}

	b := &Backend{cfg: cfg, workDir: t.TempDir(), runtimes: map[string]*sessionRuntime{}}
	out, err := b.pluginMarketInstallDeps("example-weather", "1.0.0")
	if err != nil {
		t.Fatalf("install deps: %v", err)
	}
	if out["started"] != false {
		t.Fatalf("no dependencies should not start a task: %+v", out)
	}
	if b.pluginInstallBusy.Load() {
		t.Fatal("busy flag should remain clear")
	}
}

func TestPluginMarketFallsBackToMirror(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	t.Setenv("NO_PROXY", "127.0.0.1,localhost")
	zipBytes, authorPub := testMarketPackage(t)

	var mirrorIndex, mirrorSig []byte
	var mirrorKeys map[string]string
	mux := http.NewServeMux()
	mux.HandleFunc("/plugin.zip", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(zipBytes) })
	mux.HandleFunc("/index.json", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(mirrorIndex) })
	mux.HandleFunc("/index.sig.json", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(mirrorSig) })
	mirror := httptest.NewServer(mux)
	defer mirror.Close()
	mirrorIndex, mirrorSig, mirrorKeys = testMarketIndex(t, mirror.URL+"/plugin.zip", zipBytes, authorPub)

	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer primary.Close()

	oldURL, oldMirror := plugin.DefaultIndexURL, plugin.DefaultIndexMirrorURL
	plugin.DefaultIndexURL = primary.URL + "/index.json"
	plugin.DefaultIndexMirrorURL = mirror.URL + "/index.json"
	defer func() { plugin.DefaultIndexURL, plugin.DefaultIndexMirrorURL = oldURL, oldMirror }()

	cfg := &core.Config{
		PluginIndexURL:  primary.URL + "/index.json",
		PluginIndexKeys: []core.PluginIndexKey{{KeyID: "market", Pubkey: mirrorKeys["market"]}},
	}
	b := &Backend{cfg: cfg, runtimes: map[string]*sessionRuntime{}}
	if _, err := b.pluginMarketRefresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		c, _ := plugin.LoadVerifiedCachedIndex(plugin.TrustedIndexKeys(cfg), false)
		if c != nil && c.Meta.URL == mirror.URL+"/index.json" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("mirror was not used; cache=%+v", c)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestPluginIndexSaveAndReset(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	_, authorPub := testMarketPackage(t)
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	keyLine := "my-key=" + base64.StdEncoding.EncodeToString(pub)
	b := &Backend{cfg: &core.Config{WorkDir: t.TempDir()}}
	m, err := b.pluginIndexSave("https://example.com/index.json", keyLine)
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if m["url"] != "https://example.com/index.json" {
		t.Fatalf("market=%+v", m)
	}
	if len(b.cfg.PluginIndexKeys) != 1 || b.cfg.PluginIndexKeys[0].KeyID != "my-key" {
		t.Fatalf("keys=%+v", b.cfg.PluginIndexKeys)
	}
	if _, err := b.pluginIndexSave("ftp://example.com/index.json", ""); err == nil {
		t.Fatal("ftp 索引应拒绝")
	}
	if _, err := b.pluginIndexSave("https://example.com/index.json", "official="+authorPub); err == nil {
		t.Fatal("official 为保留 key_id")
	}
	if _, err := b.pluginIndexReset(); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if b.cfg.PluginIndexURL != plugin.DefaultIndexURL {
		t.Fatalf("url=%q", b.cfg.PluginIndexURL)
	}
	if len(b.cfg.PluginIndexKeys) != 1 {
		t.Fatalf("reset 不应清空公钥：%+v", b.cfg.PluginIndexKeys)
	}
}

func TestParseIndexKeysTextRejectsBadKey(t *testing.T) {
	if _, err := parseIndexKeysText("bad-line"); err == nil {
		t.Fatal("缺少 = 应失败")
	}
	if _, err := parseIndexKeysText("k=not-base64"); err == nil {
		t.Fatal("坏 base64 应失败")
	}
	if _, err := parseIndexKeysText("k=" + base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", 16)))); err == nil {
		t.Fatal("非 Ed25519 32 字节公钥应失败")
	}
}

// A verified cache may rescue an offline refresh, but it must not suppress a live origin.
func TestMarketRefreshTriesOriginBeforeStaleMirrorCache(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	t.Setenv("NO_PROXY", "127.0.0.1,localhost")
	pkg, author := testMarketPackage(t)
	raw, sig, keys := testMarketIndex(t, "https://example.invalid/plugin.zip", pkg, author)
	var hits int32
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/index.sig.json" {
			w.Write(sig)
			return
		}
		atomic.AddInt32(&hits, 1)
		w.Write(raw)
	}))
	defer origin.Close()
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	defer mirror.Close()
	old, oldMirror := plugin.DefaultIndexURL, plugin.DefaultIndexMirrorURL
	plugin.DefaultIndexURL = origin.URL + "/index.json"
	plugin.DefaultIndexMirrorURL = mirror.URL + "/index.json"
	defer func() { plugin.DefaultIndexURL = old; plugin.DefaultIndexMirrorURL = oldMirror }()
	cfg := &core.Config{PluginIndexURL: plugin.DefaultIndexURL, PluginIndexKeys: []core.PluginIndexKey{{KeyID: "market", Pubkey: keys["market"]}}}
	opts := plugin.DefaultIndexOptions()
	opts.HTTPClient = origin.Client()
	if _, _, e := plugin.FetchIndex(context.Background(), cfg, opts); e != nil {
		t.Fatal(e)
	}
	b := &Backend{cfg: cfg}
	if _, e := b.pluginMarketRefresh(); e != nil {
		t.Fatal(e)
	}
	deadline := time.Now().Add(5 * time.Second)
	for b.marketBusy.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond * 10)
	}
	if b.marketBusy.Load() || atomic.LoadInt32(&hits) != 2 {
		t.Fatalf("refresh failed to try live origin: hits=%d", hits)
	}
	cfg.PluginIndexURL = mirror.URL + "/other.json"
	if c, e := b.loadMarketIndex(); e == nil || c != nil {
		t.Fatal("install accepted cache from previous site")
	}
}
