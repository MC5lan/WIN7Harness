package page

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"win7harness/internal/browser/core"
)

var _ core.CookieStore = (*Context)(nil)

func (c *Context) checkStorageOpen(op string) error {
	if c == nil {
		return core.NewStorageFailed(op, "上下文未初始化", nil)
	}
	c.touch()
	c.mu.Lock()
	if c.closed {
		err := c.closedErrorLocked(op)
		c.mu.Unlock()
		return err
	}
	c.mu.Unlock()
	return c.engine.requireCapability(op, "Cookie/Storage 读写", core.CapabilityStorage)
}

func storageCallError(op, method string, err error) error {
	if err == nil {
		return nil
	}
	if core.IsCode(err, core.CodeUnsupported) || core.IsCode(err, core.CodeCanceled) || core.IsCode(err, core.CodeDetached) {
		return err
	}
	return core.NewStorageFailed(op, "CDP "+method+" 失败", err)
}

func (c *Context) browserContextParams() map[string]interface{} {
	params := map[string]interface{}{}
	if c != nil && c.browserContextID != "" {
		params["browserContextId"] = c.browserContextID
	}
	return params
}

type cdpCookie struct {
	Name     string  `json:"name"`
	Value    string  `json:"value"`
	Domain   string  `json:"domain"`
	Path     string  `json:"path"`
	Expires  float64 `json:"expires"`
	HTTPOnly bool    `json:"httpOnly"`
	Secure   bool    `json:"secure"`
	SameSite string  `json:"sameSite,omitempty"`
}

func cookieParamMap(c core.Cookie) map[string]interface{} {
	m := map[string]interface{}{
		"name":     c.Name,
		"value":    c.Value,
		"domain":   c.Domain,
		"path":     c.Path,
		"httpOnly": c.HTTPOnly,
		"secure":   c.Secure,
	}
	if c.Expires > 0 {
		m["expires"] = c.Expires
	}
	if c.SameSite != "" {
		m["sameSite"] = c.SameSite
	}
	return m
}

func cookieParamMapFromCDP(c cdpCookie) map[string]interface{} {
	return cookieParamMap(core.Cookie{
		Name:     c.Name,
		Value:    c.Value,
		Domain:   c.Domain,
		Path:     c.Path,
		Expires:  c.Expires,
		HTTPOnly: c.HTTPOnly,
		Secure:   c.Secure,
		SameSite: c.SameSite,
	})
}

func coreCookieFromCDP(c cdpCookie) core.Cookie {
	sameSite, err := core.NormalizeSameSite(c.SameSite)
	if err != nil {
		sameSite = c.SameSite
	}
	return core.Cookie{
		Name:     c.Name,
		Value:    c.Value,
		Domain:   c.Domain,
		Path:     c.Path,
		Expires:  c.Expires,
		HTTPOnly: c.HTTPOnly,
		Secure:   c.Secure,
		SameSite: sameSite,
	}
}

func (c *Context) rawCookies(ctx context.Context, op string) ([]cdpCookie, error) {
	params := c.browserContextParams()
	var res struct {
		Cookies []cdpCookie `json:"cookies"`
	}
	if err := c.engine.callBrowser(ctx, "Storage.getCookies", params, &res); err != nil {
		return nil, storageCallError(op, "Storage.getCookies", err)
	}
	return res.Cookies, nil
}

// GetCookies 返回当前 Context 全部 Cookie（core.CookieStore，SPEC-059）。
func (c *Context) GetCookies(ctx context.Context) ([]core.Cookie, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, core.NewCanceled("get_cookies", "", err)
	}
	if err := c.checkStorageOpen("get_cookies"); err != nil {
		return nil, err
	}
	raw, err := c.rawCookies(ctx, "get_cookies")
	if err != nil {
		return nil, err
	}
	out := make([]core.Cookie, 0, len(raw))
	for _, ck := range raw {
		out = append(out, coreCookieFromCDP(ck))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		if out[i].Domain != out[j].Domain {
			return out[i].Domain < out[j].Domain
		}
		return out[i].Path < out[j].Path
	})
	return out, nil
}

// SetCookies 将 Cookie 写入当前 Context（core.CookieStore，SPEC-059）。
func (c *Context) SetCookies(ctx context.Context, cookies []core.Cookie) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return core.NewCanceled("set_cookies", "", err)
	}
	if err := c.checkStorageOpen("set_cookies"); err != nil {
		return err
	}
	norm, err := core.NormalizeCookies(cookies)
	if err != nil {
		return core.NewStorageStateInvalid("set_cookies", err.Error())
	}
	if len(norm) == 0 {
		return nil
	}
	params := c.browserContextParams()
	list := make([]map[string]interface{}, 0, len(norm))
	for _, ck := range norm {
		list = append(list, cookieParamMap(ck))
	}
	params["cookies"] = list
	if err := c.engine.callBrowser(ctx, "Storage.setCookies", params, nil); err != nil {
		return storageCallError("set_cookies", "Storage.setCookies", err)
	}
	return nil
}

func cookieFilterMatches(c cdpCookie, filter core.Cookie) bool {
	if filter.Name == "" || c.Name != filter.Name {
		return false
	}
	if filter.Domain != "" {
		a := strings.ToLower(strings.TrimSpace(c.Domain))
		b := strings.ToLower(strings.TrimSpace(filter.Domain))
		if a != b {
			return false
		}
	}
	if filter.Path != "" {
		cp := c.Path
		if cp == "" {
			cp = "/"
		}
		fp := filter.Path
		if fp == "" {
			fp = "/"
		}
		if cp != fp {
			return false
		}
	}
	return true
}

// DeleteCookies 按 name（必填）+ 可选 domain/path 过滤删除当前 Context 的 Cookie（SPEC-059）。
func (c *Context) DeleteCookies(ctx context.Context, filters []core.Cookie) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return core.NewCanceled("delete_cookies", "", err)
	}
	if err := c.checkStorageOpen("delete_cookies"); err != nil {
		return err
	}
	for i, f := range filters {
		if strings.TrimSpace(f.Name) == "" {
			return core.NewStorageStateInvalid("delete_cookies", fmt.Sprintf("第 %d 条删除过滤器缺少 name", i+1))
		}
	}
	if len(filters) == 0 {
		return nil
	}
	raw, err := c.rawCookies(ctx, "delete_cookies")
	if err != nil {
		return err
	}
	remaining := make([]cdpCookie, 0, len(raw))
	removed := 0
	for _, ck := range raw {
		matched := false
		for _, f := range filters {
			if cookieFilterMatches(ck, f) {
				matched = true
				break
			}
		}
		if matched {
			removed++
		} else {
			remaining = append(remaining, ck)
		}
	}
	if removed == 0 {
		return nil
	}
	params := c.browserContextParams()
	if err := c.engine.callBrowser(ctx, "Storage.clearCookies", params, nil); err != nil {
		return storageCallError("delete_cookies", "Storage.clearCookies", err)
	}
	if len(remaining) == 0 {
		return nil
	}
	setParams := c.browserContextParams()
	list := make([]map[string]interface{}, 0, len(remaining))
	for _, ck := range remaining {
		list = append(list, cookieParamMapFromCDP(ck))
	}
	setParams["cookies"] = list
	if err := c.engine.callBrowser(ctx, "Storage.setCookies", setParams, nil); err != nil {
		return storageCallError("delete_cookies", "Storage.setCookies", err)
	}
	return nil
}

// ClearCookies 清空当前 Context 全部 Cookie（core.CookieStore，SPEC-059）。
func (c *Context) ClearCookies(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return core.NewCanceled("clear_cookies", "", err)
	}
	if err := c.checkStorageOpen("clear_cookies"); err != nil {
		return err
	}
	if err := c.engine.callBrowser(ctx, "Storage.clearCookies", c.browserContextParams(), nil); err != nil {
		return storageCallError("clear_cookies", "Storage.clearCookies", err)
	}
	return nil
}
