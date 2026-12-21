package page

import (
	"context"
	"encoding/json"
	"net/url"
	"sort"
	"strings"

	"win7harness/internal/browser/core"
)

var _ core.WebStoragePage = (*Page)(nil)

func storageExprPrefix(kind string) string {
	if kind == "sessionStorage" {
		return "session"
	}
	return "local"
}

func storageEntriesExpr(kind string) string {
	return "/*w7h-storage:" + storageExprPrefix(kind) + ":list*/" +
		"(function(){var s=window." + kind + ";var out=[];for(var i=0;i<s.length;i++){var k=s.key(i);out.push({name:k,value:s.getItem(k)});}" +
		"out.sort(function(a,b){return a.name<b.name?-1:(a.name>b.name?1:0);});return out;})()"
}

func storageSetExpr(kind, key, value string) string {
	k, _ := json.Marshal(key)
	v, _ := json.Marshal(value)
	return "/*w7h-storage:" + storageExprPrefix(kind) + ":set*/" +
		"(function(){window." + kind + ".setItem(" + string(k) + "," + string(v) + ");return true;})()"
}

func storageRemoveExpr(kind, key string) string {
	k, _ := json.Marshal(key)
	return "/*w7h-storage:" + storageExprPrefix(kind) + ":remove*/" +
		"(function(){window." + kind + ".removeItem(" + string(k) + ");return true;})()"
}

func storageClearExpr(kind string) string {
	return "/*w7h-storage:" + storageExprPrefix(kind) + ":clear*/" +
		"(function(){window." + kind + ".clear();return true;})()"
}

func (p *Page) storagePageEval(ctx context.Context, op, expr string, out interface{}) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return core.NewCanceled(op, "", err)
	}
	if p == nil {
		return core.NewStorageFailed(op, "页面未初始化", nil)
	}
	if err := p.requireCapability(op, "Cookie/Storage 读写", core.CapabilityStorage); err != nil {
		return err
	}
	if err := p.checkOpen(op); err != nil {
		return err
	}
	if err := p.conn.Eval(ctx, expr, out); err != nil {
		return core.NewStorageFailed(op, "页面存储脚本执行失败", err)
	}
	return nil
}

func (p *Page) storageEntries(ctx context.Context, op, kind string) ([]core.KeyValue, error) {
	var items []core.KeyValue
	if err := p.storagePageEval(ctx, op, storageEntriesExpr(kind), &items); err != nil {
		return nil, err
	}
	if items == nil {
		items = []core.KeyValue{}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items, nil
}

func (p *Page) storageSet(ctx context.Context, op, kind, key, value string) error {
	return p.storagePageEval(ctx, op, storageSetExpr(kind, key, value), nil)
}

func (p *Page) storageRemove(ctx context.Context, op, kind, key string) error {
	return p.storagePageEval(ctx, op, storageRemoveExpr(kind, key), nil)
}

func (p *Page) storageClear(ctx context.Context, op, kind string) error {
	return p.storagePageEval(ctx, op, storageClearExpr(kind), nil)
}

// LocalStorage 返回当前顶层 origin 的全部 localStorage 键值（按 name 排序）。
func (p *Page) LocalStorage(ctx context.Context) ([]core.KeyValue, error) {
	return p.storageEntries(ctx, "get_local_storage", "localStorage")
}

// SetLocalStorage 写入当前 origin 的一条 localStorage 键值。
func (p *Page) SetLocalStorage(ctx context.Context, key, value string) error {
	return p.storageSet(ctx, "set_local_storage", "localStorage", key, value)
}

// RemoveLocalStorage 删除当前 origin 的一条 localStorage 键。
func (p *Page) RemoveLocalStorage(ctx context.Context, key string) error {
	return p.storageRemove(ctx, "remove_local_storage", "localStorage", key)
}

// ClearLocalStorage 清空当前 origin 的全部 localStorage。
func (p *Page) ClearLocalStorage(ctx context.Context) error {
	return p.storageClear(ctx, "clear_local_storage", "localStorage")
}

// SessionStorage 返回当前页面 sessionStorage 键值（按 name 排序）。
func (p *Page) SessionStorage(ctx context.Context) ([]core.KeyValue, error) {
	return p.storageEntries(ctx, "get_session_storage", "sessionStorage")
}

// SetSessionStorage 写入当前页面的一条 sessionStorage 键值。
func (p *Page) SetSessionStorage(ctx context.Context, key, value string) error {
	return p.storageSet(ctx, "set_session_storage", "sessionStorage", key, value)
}

// RemoveSessionStorage 删除当前页面的一条 sessionStorage 键。
func (p *Page) RemoveSessionStorage(ctx context.Context, key string) error {
	return p.storageRemove(ctx, "remove_session_storage", "sessionStorage", key)
}

// ClearSessionStorage 清空当前页面 sessionStorage。
func (p *Page) ClearSessionStorage(ctx context.Context) error {
	return p.storageClear(ctx, "clear_session_storage", "sessionStorage")
}

// pageOriginFromURL 从页面当前 URL 提取 canonical origin（scheme://host[:port]）。
func pageOriginFromURL(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "about:blank" {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", false
	}
	origin, err := core.NormalizeOrigin(u.Scheme + "://" + u.Host)
	if err != nil {
		return "", false
	}
	return origin, true
}
