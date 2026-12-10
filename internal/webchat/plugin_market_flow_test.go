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
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"win7harness/internal/core"
	"win7harness/internal/plugin"
)

type mktPkg struct {
	id, version string
	deps        []map[string]string
	zip         []byte
	pub         string
	download    string
}

// makeMktPkg 生成一个带签名的市场插件包（每次新公钥）。
func makeMktPkg(t *testing.T, id, version string, deps []map[string]string) ([]byte, string) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return makeMktPkgWithKey(t, id, version, deps, priv)
}

// makeMktPkgWithKey 用固定私钥签名，便于构造“同一作者升级”用例。
func makeMktPkgWithKey(t *testing.T, id, version string, deps []map[string]string, priv ed25519.PrivateKey) ([]byte, string) {
	t.Helper()
	m := map[string]interface{}{
		"schema_version": 1, "id": id, "name": id, "version": version,
		"description": id, "author": "example", "api_version": 1, "min_app_version": "3.7.0",
		"permissions": []string{"process.exec"},
		"mcp":         map[string]interface{}{"command": ".\\server.exe", "args": []string{}, "env": []string{}, "cwd": "."},
	}
	if len(deps) > 0 {
		m["dependencies"] = deps
	}
	rawManifest, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	pub := priv.Public().(ed25519.PublicKey)
	sum := sha256.Sum256(rawManifest)
	sig, _ := json.Marshal(map[string]interface{}{
		"schema_version": 1, "algo": "ed25519",
		"manifest_sha256": hex.EncodeToString(sum[:]),
		"pubkey":          base64.StdEncoding.EncodeToString(pub),
		"signature":       base64.StdEncoding.EncodeToString(ed25519.Sign(priv, rawManifest)),
	})
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range []struct {
		name string
		body []byte
	}{{plugin.ManifestFile, rawManifest}, {plugin.SignatureFile, sig}, {"server.exe", []byte("fake")}} {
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

// serveMarket 起一个静态服务器并写入已签名索引缓存，返回后端与刷新索引的函数。
func serveMarket(t *testing.T, pkgs []*mktPkg) (*Backend, func([]*mktPkg)) {
	t.Helper()
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	t.Setenv("NO_PROXY", "127.0.0.1,localhost")
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	var indexRaw, indexSig []byte
	keys := map[string]string{}
	pubName := "market"
	ipub, ipriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	keys[pubName] = base64.StdEncoding.EncodeToString(ipub)

	// 所有包共用一个静态文件表，避免重复注册同一路径导致 panic。
	files := map[string][]byte{}
	register := func(p *mktPkg) {
		p.download = srv.URL + "/" + p.id + "-" + p.version + ".zip"
		files["/"+p.id+"-"+p.version+".zip"] = p.zip
	}

	buildIndex := func(list []*mktPkg) []byte {
		byID := map[string]*[]map[string]interface{}{}
		order := []string{}
		for _, p := range list {
			if _, ok := byID[p.id]; !ok {
				byID[p.id] = &[]map[string]interface{}{}
				order = append(order, p.id)
			}
			sum := sha256.Sum256(p.zip)
			versions := map[string]interface{}{
				"version": p.version, "min_app_version": "3.7.0",
				"download": p.download, "sha256": hex.EncodeToString(sum[:]),
				"size": len(p.zip), "permissions": []string{"process.exec"},
				"author_pubkey": p.pub,
			}
			if len(p.deps) > 0 {
				versions["dependencies"] = p.deps
			}
			*byID[p.id] = append(*byID[p.id], versions)
		}
		plugins := make([]map[string]interface{}, 0, len(order))
		for _, id := range order {
			plugins = append(plugins, map[string]interface{}{
				"id": id, "name": id, "summary": id, "author": "example",
				"versions": *byID[id],
			})
		}
		raw, err := json.MarshalIndent(map[string]interface{}{
			"schema_version": 1, "generated_at": "2026-12-10T00:00:00Z", "plugins": plugins,
		}, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		isum := sha256.Sum256(raw)
		sig, _ := json.Marshal(map[string]interface{}{
			"schema_version": 1, "key_id": pubName,
			"index_sha256": hex.EncodeToString(isum[:]),
			"signature":    base64.StdEncoding.EncodeToString(ed25519.Sign(ipriv, raw)),
		})
		indexRaw, indexSig = raw, sig
		return raw
	}

	for _, p := range pkgs {
		register(p)
	}
	mux.HandleFunc("/index.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(indexRaw)
	})
	mux.HandleFunc("/index.sig.json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(indexSig)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		body, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(body)
	})
	buildIndex(pkgs)

	cfg := &core.Config{
		PluginIndexURL: srv.URL + "/index.json",
		PluginIndexKeys: []core.PluginIndexKey{
			{KeyID: pubName, Pubkey: keys[pubName]},
		},
	}
	seed := func() {
		opts := plugin.DefaultIndexOptions()
		opts.HTTPClient = srv.Client()
		opts.Keys = keys
		opts.Force = true
		if _, _, err := plugin.FetchIndex(context.Background(), cfg, opts); err != nil {
			t.Fatalf("seed index: %v", err)
		}
	}
	seed()
	refresh := func(list []*mktPkg) {
		for _, p := range list {
			register(p)
		}
		buildIndex(list)
		seed()
	}

	b := &Backend{cfg: cfg, workDir: t.TempDir(), runtimes: map[string]*sessionRuntime{}}
	return b, refresh
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("%s 超时", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func pluginByID(b *Backend, id string) (core.PluginConfig, bool) {
	b.pluginMu.RLock()
	defer b.pluginMu.RUnlock()
	return findInstalledPlugin(b.cfg.Plugins, id)
}

// 市场安装遇到缺失依赖时必须在下载前拒绝；一键补依赖已明确延期（SPEC-009）。
func TestMarketInstallRejectsMissingDependency(t *testing.T) {
	depZip, depPub := makeMktPkg(t, "dep-runtime", "1.0.0", nil)
	appZip, appPub := makeMktPkg(t, "example-weather", "1.0.0", []map[string]string{{"id": "dep-runtime", "version": "^1.0.0"}})
	b, _ := serveMarket(t, []*mktPkg{
		{id: "dep-runtime", version: "1.0.0", zip: depZip, pub: depPub},
		{id: "example-weather", version: "1.0.0", zip: appZip, pub: appPub,
			deps: []map[string]string{{"id": "dep-runtime", "version": "^1.0.0"}}},
	})

	pv, err := b.pluginMarketPreview("example-weather", "1.0.0")
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	issues, _ := pv["dependency_issues"].([]string)
	if len(issues) == 0 || !strings.Contains(strings.Join(issues, "；"), "dep-runtime") {
		t.Fatalf("预览应列出缺失依赖：%+v", pv["dependency_issues"])
	}

	if _, err := b.pluginMarketInstall("example-weather", "1.0.0"); err == nil {
		t.Fatal("缺失依赖应在下载前拒绝市场安装")
	} else if !strings.Contains(err.Error(), "dep-runtime") {
		t.Fatalf("错误应包含缺失依赖 ID：%v", err)
	}
	if len(b.cfg.Plugins) != 0 {
		t.Fatalf("失败不应写配置：%+v", b.cfg.Plugins)
	}
}

// 同一作者升级后保留上一版，供回滚使用。
func TestMarketUpgradeKeepsPrevious(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	appZip1, appPub := makeMktPkgWithKey(t, "example-weather", "1.0.0", nil, priv)
	b, refresh := serveMarket(t, []*mktPkg{
		{id: "example-weather", version: "1.0.0", zip: appZip1, pub: appPub},
	})
	if _, err := b.pluginMarketInstall("example-weather", "1.0.0"); err != nil {
		t.Fatalf("install start: %v", err)
	}
	waitFor(t, "首次安装", func() bool {
		rec, ok := pluginByID(b, "example-weather")
		return ok && rec.Version == "1.0.0" && !b.pluginInstallBusy.Load()
	})

	appZip2, appPub2 := makeMktPkgWithKey(t, "example-weather", "1.1.0", nil, priv)
	if appPub2 != appPub {
		t.Fatalf("同一私钥应产生同一公钥：%s vs %s", appPub, appPub2)
	}
	refresh([]*mktPkg{
		{id: "example-weather", version: "1.0.0", zip: appZip1, pub: appPub},
		{id: "example-weather", version: "1.1.0", zip: appZip2, pub: appPub2},
	})

	pv, err := b.pluginMarketPreview("example-weather", "1.1.0")
	if err != nil {
		t.Fatalf("upgrade preview: %v", err)
	}
	if pv["update"] != true || pv["current_version"] != "1.0.0" {
		t.Fatalf("预览应识别为升级：%+v", pv)
	}
	if _, err := b.pluginMarketInstall("example-weather", "1.1.0"); err != nil {
		t.Fatalf("upgrade start: %v", err)
	}
	waitFor(t, "升级完成", func() bool {
		rec, ok := pluginByID(b, "example-weather")
		return ok && rec.Version == "1.1.0"
	})
	rec, _ := pluginByID(b, "example-weather")
	if rec.Previous != "1.0.0" {
		t.Fatalf("升级后应保留上一版：%+v", rec)
	}
}
