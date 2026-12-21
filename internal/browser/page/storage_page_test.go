package page

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"testing"

	"win7harness/internal/browser/core"
)

// fakeWebStorages 模拟页面 JS localStorage/sessionStorage。
type fakeWebStorages struct {
	mu      sync.Mutex
	local   map[string]string
	session map[string]string
	fail    error
}

func newFakeWebStorages() *fakeWebStorages {
	return &fakeWebStorages{local: map[string]string{}, session: map[string]string{}}
}

func (f *fakeWebStorages) hook(expr string, out interface{}) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return f.fail
	}
	kind := "local"
	if strings.Contains(expr, "/*w7h-storage:session:") {
		kind = "session"
	}
	store := f.local
	if kind == "session" {
		store = f.session
	}
	switch {
	case strings.Contains(expr, ":list*/"):
		keys := make([]string, 0, len(store))
		for k := range store {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		items := make([]core.KeyValue, 0, len(keys))
		for _, k := range keys {
			items = append(items, core.KeyValue{Name: k, Value: store[k]})
		}
		return m5JSON(out, items)
	case strings.Contains(expr, ":set*/"):
		key, value, ok := parseStorageSetArgs(expr)
		if !ok {
			return errors.New("坏 set 表达式")
		}
		store[key] = value
		return nil
	case strings.Contains(expr, ":remove*/"):
		key, ok := parseStorageOneArg(expr, ".removeItem(")
		if !ok {
			return errors.New("坏 remove 表达式")
		}
		delete(store, key)
		return nil
	case strings.Contains(expr, ":clear*/"):
		for k := range store {
			delete(store, k)
		}
		return nil
	}
	return nil
}

func parseStorageSetArgs(expr string) (string, string, bool) {
	idx := strings.Index(expr, ".setItem(")
	if idx < 0 {
		return "", "", false
	}
	rest := expr[idx+len(".setItem("):]
	dec := json.NewDecoder(strings.NewReader(rest))
	var key, value string
	if err := dec.Decode(&key); err != nil {
		return "", "", false
	}
	tail := strings.TrimSpace(rest[dec.InputOffset():])
	tail = strings.TrimPrefix(tail, ",")
	tail = strings.TrimSpace(tail)
	if err := json.NewDecoder(strings.NewReader(tail)).Decode(&value); err != nil {
		return "", "", false
	}
	return key, value, true
}

func parseStorageOneArg(expr, marker string) (string, bool) {
	idx := strings.Index(expr, marker)
	if idx < 0 {
		return "", false
	}
	dec := json.NewDecoder(strings.NewReader(expr[idx+len(marker):]))
	var key string
	if err := dec.Decode(&key); err != nil {
		return "", false
	}
	return key, true
}

func TestWebStoragePageCRUDAndErrors(t *testing.T) {
	_, tr, c := m5NewContextEngine(t, core.EngineOptions{})
	p, conn := m5NewPage(t, c, tr)
	fake := newFakeWebStorages()
	conn.setEvalHook(fake.hook)
	ctx := context.Background()

	if err := p.SetLocalStorage(ctx, "b", "2"); err != nil {
		t.Fatalf("SetLocalStorage: %v", err)
	}
	if err := p.SetLocalStorage(ctx, "a", "1"); err != nil {
		t.Fatalf("SetLocalStorage: %v", err)
	}
	items, err := p.LocalStorage(ctx)
	if err != nil {
		t.Fatalf("LocalStorage: %v", err)
	}
	if len(items) != 2 || items[0].Name != "a" || items[0].Value != "1" || items[1].Name != "b" {
		t.Fatalf("LocalStorage 结果异常：%+v", items)
	}
	if err := p.RemoveLocalStorage(ctx, "a"); err != nil {
		t.Fatalf("RemoveLocalStorage: %v", err)
	}
	if items, _ := p.LocalStorage(ctx); len(items) != 1 || items[0].Name != "b" {
		t.Fatalf("RemoveLocalStorage 后异常：%+v", items)
	}
	if err := p.ClearLocalStorage(ctx); err != nil {
		t.Fatalf("ClearLocalStorage: %v", err)
	}
	if items, _ := p.LocalStorage(ctx); len(items) != 0 {
		t.Fatalf("ClearLocalStorage 后应为空：%+v", items)
	}
	if err := p.SetSessionStorage(ctx, "s", `{"k":"v"}`); err != nil {
		t.Fatalf("SetSessionStorage: %v", err)
	}
	if items, _ := p.SessionStorage(ctx); len(items) != 1 || items[0].Value != `{"k":"v"}` {
		t.Fatalf("SessionStorage 异常：%+v", items)
	}
	if err := p.RemoveSessionStorage(ctx, "s"); err != nil {
		t.Fatalf("RemoveSessionStorage: %v", err)
	}
	if err := p.SetSessionStorage(ctx, "x", "y"); err != nil {
		t.Fatalf("SetSessionStorage2: %v", err)
	}
	if err := p.ClearSessionStorage(ctx); err != nil {
		t.Fatalf("ClearSessionStorage: %v", err)
	}
	if items, _ := p.SessionStorage(ctx); len(items) != 0 {
		t.Fatalf("SessionStorage 应清空：%+v", items)
	}

	// 脚本异常包装为 storage_failed；取消返回 canceled；关闭页面返回 detached。
	fake.mu.Lock()
	fake.fail = errors.New("security error")
	fake.mu.Unlock()
	if _, err := p.LocalStorage(ctx); !core.IsCode(err, core.CodeStorageFailed) {
		t.Fatalf("脚本异常应 storage_failed：%v", err)
	}
	fake.mu.Lock()
	fake.fail = nil
	fake.mu.Unlock()
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if err := p.SetLocalStorage(cctx, "k", "v"); !core.IsCode(err, core.CodeCanceled) {
		t.Fatalf("取消应 canceled：%v", err)
	}
	_ = p.Close(ctx)
	if err := p.ClearLocalStorage(ctx); !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("关闭页面应 detached：%v", err)
	}
}

func TestWebStorageCapabilityFailClosed(t *testing.T) {
	tr := newM5Transport()
	e := newCtxEngine(core.EngineOptions{}, tr, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4)
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	cRaw, err := e.NewContext(context.Background(), core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	raw, err := cRaw.(*Context).NewPage(context.Background(), core.PageOptions{})
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	p := raw.(*Page)
	if _, err := p.LocalStorage(context.Background()); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺少 CapabilityStorage 应 unsupported_capability：%v", err)
	}
	if err := p.SetSessionStorage(context.Background(), "k", "v"); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺少 CapabilityStorage 应 unsupported_capability：%v", err)
	}
}
