package page

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"win7harness/internal/browser/core"
)

func stateCookies(cookies []map[string]interface{}) m5BrowserHandler {
	return func(method string, params map[string]interface{}, out interface{}) (bool, error) {
		switch method {
		case "Storage.getCookies":
			if out != nil {
				return true, m5JSON(out, map[string]interface{}{"cookies": cookies})
			}
			return true, nil
		case "Storage.setCookies", "Storage.clearCookies":
			return true, nil
		}
		return false, nil
	}
}

func TestStorageStateExportImportAndPending(t *testing.T) {
	logs := captureLogs(t)
	tr := newM5Transport()
	e := newCtxEngine(core.EngineOptions{}, tr, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4|core.CapabilitiesM5)
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	ctx := context.Background()
	cRaw, err := e.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext A: %v", err)
	}
	cA := cRaw.(*Context)
	p, conn := m5NewPage(t, cA, tr)
	conn.url = "http://app.test/index"
	fake := newFakeWebStorages()
	conn.setEvalHook(fake.hook)
	tr.setBrowserHook(stateCookies([]map[string]interface{}{
		{"name": "sid", "value": "secret-cookie-value", "domain": "app.test", "path": "/", "expires": 1700000000, "httpOnly": true, "sameSite": "Lax"},
	}))

	if err := p.SetLocalStorage(ctx, "token", "secret-token-value"); err != nil {
		t.Fatalf("SetLocalStorage: %v", err)
	}
	state, err := cA.ExportStorageState(ctx)
	if err != nil {
		t.Fatalf("ExportStorageState: %v", err)
	}
	if len(state.Cookies) != 1 || state.Cookies[0].Name != "sid" || len(state.Origins) != 1 ||
		state.Origins[0].Origin != "http://app.test" || len(state.Origins[0].LocalStorage) != 1 ||
		state.Origins[0].LocalStorage[0].Name != "token" || state.Origins[0].LocalStorage[0].Value != "secret-token-value" {
		t.Fatalf("导出 state 异常：%+v", state)
	}

	// 无页面 Context 导出：只有 cookies，origins 为空切片。
	tr.setBrowserHook(stateCookies([]map[string]interface{}{
		{"name": "other", "value": "v2", "domain": "example.test", "path": "/"},
	}))
	cNoPageRaw, err := e.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext no page: %v", err)
	}
	noPageState, err := cNoPageRaw.(*Context).ExportStorageState(ctx)
	if err != nil {
		t.Fatalf("Export no pages: %v", err)
	}
	if len(noPageState.Cookies) != 1 || noPageState.Origins == nil || len(noPageState.Origins) != 0 {
		t.Fatalf("无页面导出异常：%+v", noPageState)
	}

	// 隔离 Context 创建时导入 StorageState：Cookie 立即写（带 browserContextId），localStorage 挂起至首个 NewPage。
	tr2 := newM5Transport()
	e2 := newCtxEngine(core.EngineOptions{}, tr2, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4|core.CapabilitiesM5)
	t.Cleanup(func() { _ = e2.Close(context.Background()) })
	tr2.setBrowserHook(stateCookies(nil))
	cBRaw, err := e2.NewContext(ctx, core.ContextOptions{Isolated: true, StorageState: state})
	if err != nil {
		t.Fatalf("NewContext B with StorageState: %v", err)
	}
	cB := cBRaw.(*Context)
	setCalls := tr2.browserCallsBy("Storage.setCookies")
	if len(setCalls) != 1 || setCalls[0].Params["browserContextId"] != "ctx-1" {
		t.Fatalf("初始 StorageState Cookie 导入参数异常：%+v", setCalls)
	}
	pB, connB := m5NewPage(t, cB, tr2)
	_ = pB
	// 首个页面收到 DOMStorage clear + set（pending 在导航前应用）。
	if got := len(connB.callsBy("DOMStorage.enable")); got != 1 {
		t.Fatalf("新页应收到 1 次 DOMStorage.enable，实际 %d", got)
	}
	if got := len(connB.callsBy("DOMStorage.clear")); got != 1 {
		t.Fatalf("新页应收到 1 次 DOMStorage.clear，实际 %d", got)
	}
	setItems := connB.callsBy("DOMStorage.setDOMStorageItem")
	if len(setItems) != 1 {
		t.Fatalf("新页应收到 1 次 DOMStorage.setDOMStorageItem，实际 %d", len(setItems))
	}
	sid, _ := setItems[0].Params["storageId"].(map[string]interface{})
	if sid["securityOrigin"] != "http://app.test" || sid["isLocalStorage"] != true ||
		setItems[0].Params["key"] != "token" || setItems[0].Params["value"] != "secret-token-value" {
		t.Fatalf("DOMStorage 参数异常：storageId=%+v params=%+v", sid, setItems[0].Params)
	}
	// 第二个页面不应重复收到挂起写入。
	pB2, connB2 := m5NewPage(t, cB, tr2)
	_ = pB2
	if got := len(connB2.callsBy("DOMStorage.setDOMStorageItem")); got != 0 {
		t.Fatalf("pending 应在首 page 清空，第二页调用 %d 次", got)
	}

	// 运行时 ImportStorageState 写到已有页 root session 并更新 Cookie。
	if err := cB.ImportStorageState(ctx, &core.StorageState{
		Cookies: []core.Cookie{{Name: "new", Value: "v", Domain: "app.test"}},
		Origins: []core.OriginStorage{{Origin: "http://runtime.test", LocalStorage: []core.KeyValue{{Name: "k", Value: "v"}}}},
	}); err != nil {
		t.Fatalf("ImportStorageState: %v", err)
	}
	if got := len(connB.callsBy("DOMStorage.setDOMStorageItem")); got != 2 {
		t.Fatalf("已有页应再收到 1 次 DOMStorage.setDOMStorageItem，实际共 %d", got)
	}
	setCalls = tr2.browserCallsBy("Storage.setCookies")
	if len(setCalls) != 2 || setCalls[1].Params["browserContextId"] != "ctx-1" {
		t.Fatalf("运行时导入 Cookie 参数异常：%+v", setCalls)
	}

	// 非法 StorageState 零副作用。
	before := len(tr2.browserSnapshot())
	bad := &core.StorageState{Origins: []core.OriginStorage{{Origin: "not-an-origin"}}}
	if err := cB.ImportStorageState(ctx, bad); !core.IsCode(err, core.CodeStorageStateInvalid) {
		t.Fatalf("非法 state 应 storage_state_invalid：%v", err)
	}
	if got := len(tr2.browserSnapshot()); got != before {
		t.Fatalf("非法导入不应调用 browser CDP：%d -> %d", before, got)
	}

	// 非法 StorageState 在 NewContext 校验阶段拒绝且不留下 Context。
	cBefore := len(e2.Contexts())
	badState := &core.StorageState{Cookies: []core.Cookie{{Name: "", Domain: "a.test"}}}
	if _, err := e2.NewContext(ctx, core.ContextOptions{Isolated: true, StorageState: badState}); !core.IsCode(err, core.CodeStorageStateInvalid) {
		t.Fatalf("NewContext 非法 StorageState 应 storage_state_invalid：%v", err)
	}
	if got := len(e2.Contexts()); got != cBefore {
		t.Fatalf("校验失败不应留下 Context：%d -> %d", cBefore, got)
	}

	// 凭据不进入日志。
	for _, line := range *logs {
		for _, secret := range []string{"secret-cookie-value", "secret-token-value"} {
			if strings.Contains(line, secret) {
				t.Fatalf("日志泄漏存储值 %q：%s", secret, line)
			}
		}
	}
}

func TestStorageStateCapabilityGateAndClosed(t *testing.T) {
	tr := newM5Transport()
	e := newCtxEngine(core.EngineOptions{}, tr, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4)
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	ctx := context.Background()
	cRaw, err := e.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	c := cRaw.(*Context)
	if _, err := c.ExportStorageState(ctx); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺少 CapabilityStorage 导出应 unsupported：%v", err)
	}
	if err := c.ImportStorageState(ctx, &core.StorageState{}); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺少 CapabilityStorage 导入应 unsupported：%v", err)
	}
	if _, err := c.SaveStorageStateFile(ctx, "a.json", core.StorageStateFileOptions{}); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺少 CapabilityStorage 保存应 unsupported：%v", err)
	}
	if _, err := c.LoadStorageStateFile(ctx, "a.json", core.StorageStateFileOptions{}); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺少 CapabilityStorage 加载应 unsupported：%v", err)
	}
	if len(tr.browserSnapshot()) != 0 {
		t.Fatalf("能力门禁拒绝不应有 browser CDP：%+v", tr.browserSnapshot())
	}

	// 关闭 Context 后返回 detached。
	tr2 := newM5Transport()
	e2 := newCtxEngine(core.EngineOptions{}, tr2, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4|core.CapabilitiesM5)
	t.Cleanup(func() { _ = e2.Close(context.Background()) })
	c2raw, err := e2.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext2: %v", err)
	}
	c2 := c2raw.(*Context)
	_ = c2.Close(ctx)
	if _, err := c2.ExportStorageState(ctx); !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("关闭 Context 导出应 detached：%v", err)
	}
	if err := c2.ImportStorageState(ctx, &core.StorageState{}); !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("关闭 Context 导入应 detached：%v", err)
	}
}

func TestStorageStateFileSaveLoadPolicyAndDPAPI(t *testing.T) {
	expectSaved := map[string]interface{}{
		"cookies": []map[string]interface{}{
			{"name": "sid", "value": "file-secret-cookie", "domain": "app.test", "path": "/", "expires": 1700000000, "httpOnly": true, "sameSite": "Lax"},
		},
	}
	root := t.TempDir()
	rec := &core.Recorder{}
	tr := newM5Transport()
	tr.setBrowserHook(stateCookies(expectSaved["cookies"].([]map[string]interface{})))
	e := newCtxEngine(core.EngineOptions{AllowedLocalPaths: []string{root}, Observer: rec}, tr,
		core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4|core.CapabilitiesM5)
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	ctx := context.Background()
	cRaw, err := e.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	c := cRaw.(*Context)
	logs := captureLogs(t)

	res, err := c.SaveStorageStateFile(ctx, "state.json", core.StorageStateFileOptions{})
	if err != nil {
		t.Fatalf("SaveStorageStateFile: %v", err)
	}
	if res.Format != "playwright" || res.Encrypted || res.Cookies != 1 || res.Origins != 0 ||
		res.Bytes <= 0 || len(res.SHA256) != 64 || !filepath.IsAbs(res.Path) || filepath.Base(res.Path) != "state.json" {
		t.Fatalf("保存结果异常：%+v", res)
	}
	raw, err := os.ReadFile(res.Path)
	if err != nil {
		t.Fatalf("读取文件：%v", err)
	}
	if !strings.Contains(string(raw), `"cookies"`) || !strings.Contains(string(raw), "file-secret-cookie") {
		t.Fatalf("明文 storageState 文件内容异常：%s", raw)
	}
	loaded, err := c.LoadStorageStateFile(ctx, "state.json", core.StorageStateFileOptions{})
	if err != nil {
		t.Fatalf("LoadStorageStateFile: %v", err)
	}
	if len(loaded.Cookies) != 1 || loaded.Cookies[0].Name != "sid" || loaded.Cookies[0].Value != "file-secret-cookie" ||
		loaded.Origins == nil || len(loaded.Origins) != 0 {
		t.Fatalf("加载内容异常：%+v", loaded)
	}
	// 审计动作是 storage_state，且不含值。
	var allowed, denied int
	for _, ev := range rec.Audits() {
		if ev.Action == string(core.LocalFileStorageState) {
			switch ev.Result {
			case core.AuditResultAllowed:
				allowed++
			case core.AuditResultDenied, core.AuditResultFailed:
				denied++
			}
		}
	}
	if allowed < 2 || denied != 0 {
		t.Fatalf("审计结果异常：allowed=%d denied=%d events=%+v", allowed, denied, rec.Audits())
	}
	for _, line := range *logs {
		if strings.Contains(line, "file-secret-cookie") {
			t.Fatalf("日志泄漏 cookie 值：%s", line)
		}
	}

	// 防覆盖。
	if _, err := c.SaveStorageStateFile(ctx, "state.json", core.StorageStateFileOptions{}); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("覆盖已有文件应 path_not_allowed：%v", err)
	}
	// 白名单外与目录逃逸。
	if _, err := c.SaveStorageStateFile(ctx, "../escape.json", core.StorageStateFileOptions{}); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("目录逃逸应 path_not_allowed：%v", err)
	}
	outside := filepath.Join(t.TempDir(), "outside.json")
	if _, err := c.SaveStorageStateFile(ctx, outside, core.StorageStateFileOptions{}); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("白名单外应 path_not_allowed：%v", err)
	}
	// 非法格式。
	if _, err := c.SaveStorageStateFile(ctx, "bad.yaml", core.StorageStateFileOptions{Format: "yaml"}); !core.IsCode(err, core.CodeStorageStateInvalid) {
		t.Fatalf("非法格式应 storage_state_invalid：%v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "bad.yaml")); !os.IsNotExist(err) {
		t.Fatalf("非法格式不应创建文件：%v", err)
	}

	// Playwright 状态带 origins 时 Netscape 导出拒绝；无 origins 时可导出/加载。
	if _, err := c.SaveStorageStateFile(ctx, "cookies.txt", core.StorageStateFileOptions{Format: "netscape"}); err != nil {
		t.Fatalf("无 origins 的 Netscape 导出失败：%v", err)
	}
	nsState, err := c.LoadStorageStateFile(ctx, "cookies.txt", core.StorageStateFileOptions{Format: "netscape"})
	if err != nil || len(nsState.Cookies) != 1 || nsState.Cookies[0].Name != "sid" {
		t.Fatalf("Netscape 加载异常：%+v err=%v", nsState, err)
	}
	if _, err := c.LoadStorageStateFile(ctx, "cookies.txt", core.StorageStateFileOptions{Format: "playwright"}); !core.IsCode(err, core.CodeStorageStateInvalid) {
		t.Fatalf("用 Playwright 格式读 Netscape 文件应 storage_state_invalid：%v", err)
	}

	// 读不存在文件、目录、超限文件。
	if _, err := c.LoadStorageStateFile(ctx, "missing.json", core.StorageStateFileOptions{}); !core.IsCode(err, core.CodeStorageFailed) {
		t.Fatalf("不存在文件应 storage_failed：%v", err)
	}
	dirPath := filepath.Join(root, "somedir")
	if err := os.Mkdir(dirPath, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := c.LoadStorageStateFile(ctx, "somedir", core.StorageStateFileOptions{}); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("目录路径应 path_not_allowed：%v", err)
	}
	bigPath := filepath.Join(root, "big.json")
	if f, err := os.Create(bigPath); err == nil {
		_ = f.Truncate(maxStorageStateFileBytes + 1)
		_ = f.Close()
	}
	if _, err := c.LoadStorageStateFile(ctx, "big.json", core.StorageStateFileOptions{}); !core.IsCode(err, core.CodeStorageStateInvalid) {
		t.Fatalf("超限文件应 storage_state_invalid：%v", err)
	}

	// 格式往返：Netscape 带 origins 应拒绝（构造一个页面让 state 带 origins）。
	tr.setBrowserHook(stateCookies(nil))
	p, conn := m5NewPage(t, c, tr)
	conn.url = "http://origin.test/"
	fake := newFakeWebStorages()
	conn.setEvalHook(fake.hook)
	_ = p.SetLocalStorage(ctx, "k", "v")
	if _, err := c.SaveStorageStateFile(ctx, "with-origins.txt", core.StorageStateFileOptions{Format: "netscape"}); !core.IsCode(err, core.CodeStorageStateInvalid) {
		t.Fatalf("Netscape 带 origins 应拒绝：%v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "with-origins.txt")); !os.IsNotExist(err) {
		t.Fatalf("拒绝时不应创建文件：%v", err)
	}

	// DPAPI。
	tr.setBrowserHook(stateCookies([]map[string]interface{}{
		{"name": "sid", "value": "file-secret-cookie", "domain": "app.test", "path": "/", "expires": 1700000000, "httpOnly": true, "sameSite": "Lax"},
	}))
	if storageStateDPAPISupported() {
		encRes, err := c.SaveStorageStateFile(ctx, "state.dpapi", core.StorageStateFileOptions{Encrypt: true})
		if err != nil {
			t.Fatalf("DPAPI 保存失败：%v", err)
		}
		if !encRes.Encrypted {
			t.Fatalf("结果应标记 Encrypted：%+v", encRes)
		}
		encRaw, err := os.ReadFile(encRes.Path)
		if err != nil {
			t.Fatalf("读取密文：%v", err)
		}
		if !strings.HasPrefix(string(encRaw), storageStateDPAPIPrefix) || strings.Contains(string(encRaw), "file-secret-cookie") {
			t.Fatalf("密文格式异常或含明文：%s", encRaw)
		}
		encLoaded, err := c.LoadStorageStateFile(ctx, "state.dpapi", core.StorageStateFileOptions{Encrypt: true})
		if err != nil {
			t.Fatalf("DPAPI 加载失败：%v", err)
		}
		if len(encLoaded.Cookies) != 1 || encLoaded.Cookies[0].Value != "file-secret-cookie" {
			t.Fatalf("DPAPI 往返内容异常：%+v", encLoaded)
		}
		if _, err := c.LoadStorageStateFile(ctx, "state.dpapi", core.StorageStateFileOptions{}); !core.IsCode(err, core.CodeStorageStateInvalid) {
			t.Fatalf("明文方式读密文应 storage_state_invalid：%v", err)
		}
		if _, err := c.LoadStorageStateFile(ctx, "state.json", core.StorageStateFileOptions{Encrypt: true}); !core.IsCode(err, core.CodeStorageStateInvalid) {
			t.Fatalf("Encrypt=true 读明文应 storage_state_invalid：%v", err)
		}
		corruptPath := filepath.Join(root, "corrupt.dpapi")
		if err := os.WriteFile(corruptPath, []byte(storageStateDPAPIPrefix+"not-base64!!"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := c.LoadStorageStateFile(ctx, "corrupt.dpapi", core.StorageStateFileOptions{Encrypt: true}); !core.IsCode(err, core.CodeStorageFailed) {
			t.Fatalf("损坏密文应 storage_failed：%v", err)
		}
	} else {
		if _, err := c.SaveStorageStateFile(ctx, "state.dpapi", core.StorageStateFileOptions{Encrypt: true}); !core.IsCode(err, core.CodeUnsupported) {
			t.Fatalf("非 Windows 加密应 unsupported：%v", err)
		}
		if _, err := c.LoadStorageStateFile(ctx, "state.json", core.StorageStateFileOptions{Encrypt: true}); !core.IsCode(err, core.CodeUnsupported) {
			t.Fatalf("非 Windows 解密应 unsupported：%v", err)
		}
	}

	// 只读模式拒绝文件保存/加载（路径在白名单内也 read_only）。
	roRoot := t.TempDir()
	roTr := newM5Transport()
	roTr.setBrowserHook(stateCookies([]map[string]interface{}{{"name": "sid", "value": "v", "domain": "app.test", "path": "/"}}))
	roRec := &core.Recorder{}
	roEngine := newCtxEngine(core.EngineOptions{ReadOnly: true, AllowedLocalPaths: []string{roRoot}, Observer: roRec}, roTr,
		core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4|core.CapabilitiesM5)
	t.Cleanup(func() { _ = roEngine.Close(context.Background()) })
	roRaw, err := roEngine.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("ro NewContext: %v", err)
	}
	roCtx := roRaw.(*Context)
	if _, err := roCtx.SaveStorageStateFile(ctx, "readonly.json", core.StorageStateFileOptions{}); !core.IsCode(err, core.CodeReadOnly) {
		t.Fatalf("只读保存应 read_only：%v", err)
	}
	// 用交互引擎先写一个文件，再用只读引擎加载。
	seedTr := newM5Transport()
	seedTr.setBrowserHook(stateCookies(nil))
	seedEngine := newCtxEngine(core.EngineOptions{AllowedLocalPaths: []string{roRoot}}, seedTr,
		core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4|core.CapabilitiesM5)
	t.Cleanup(func() { _ = seedEngine.Close(context.Background()) })
	seedRaw, _ := seedEngine.NewContext(ctx, core.ContextOptions{})
	seedCtx := seedRaw.(*Context)
	if _, err := seedCtx.SaveStorageStateFile(ctx, "seed.json", core.StorageStateFileOptions{}); err != nil {
		t.Fatalf("seed save: %v", err)
	}
	if _, err := roCtx.LoadStorageStateFile(ctx, "seed.json", core.StorageStateFileOptions{}); !core.IsCode(err, core.CodeReadOnly) {
		t.Fatalf("只读加载应 read_only：%v", err)
	}
	for _, ev := range roRec.Audits() {
		if ev.Action == string(core.LocalFileStorageState) && ev.Result != core.AuditResultDenied {
			t.Fatalf("只读拒绝应记 denied 审计：%+v", ev)
		}
	}
	if runtime.GOOS == "windows" {
		// Windows 下保持 0600 语义由 OpenFile 传入，运行结果文件可读。
		if fi, err := os.Stat(filepath.Join(roRoot, "seed.json")); err != nil || !fi.Mode().IsRegular() {
			t.Fatalf("seed 文件应存在：%v", err)
		}
	}
}
