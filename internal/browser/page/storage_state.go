package page

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"win7harness/internal/browser/core"
)

const (
	// maxStorageStateFileBytes 限制 storageState 文件读取上限，避免异常大文件耗尽内存。
	maxStorageStateFileBytes = 16 << 20
	// storageStateDPAPIPrefix 标识 DPAPI 加密的 storageState 文件内容。
	storageStateDPAPIPrefix = "w7hstate:dpapi:v1:"
	storageCDPTimeout       = 3 * time.Second
)

type contextStorageState struct {
	mu      sync.Mutex
	pending map[string][]core.KeyValue
}

var _ core.StorageStateManager = (*Context)(nil)

func cloneKeyValues(items []core.KeyValue) []core.KeyValue {
	if items == nil {
		return nil
	}
	out := make([]core.KeyValue, len(items))
	copy(out, items)
	return out
}

func clonePendingOrigins(src map[string][]core.KeyValue) map[string][]core.KeyValue {
	out := make(map[string][]core.KeyValue, len(src))
	for origin, items := range src {
		out[origin] = cloneKeyValues(items)
	}
	return out
}

func originsToMap(origins []core.OriginStorage) map[string][]core.KeyValue {
	out := make(map[string][]core.KeyValue, len(origins))
	for _, o := range origins {
		out[o.Origin] = cloneKeyValues(o.LocalStorage)
	}
	return out
}

func (c *Context) initStorageState(ctx context.Context, state *core.StorageState) error {
	if state == nil {
		return nil
	}
	norm, err := core.NormalizeStorageState(state)
	if err != nil {
		return err
	}
	if len(norm.Cookies) > 0 {
		if err := c.SetCookies(ctx, norm.Cookies); err != nil {
			return err
		}
	}
	if len(norm.Origins) > 0 {
		c.storage.mu.Lock()
		if c.storage.pending == nil {
			c.storage.pending = map[string][]core.KeyValue{}
		}
		for origin, items := range originsToMap(norm.Origins) {
			if len(items) == 0 {
				continue
			}
			c.storage.pending[origin] = items
		}
		c.storage.mu.Unlock()
	}
	return nil
}

func rootConnForPage(p *Page) Conn {
	if p == nil {
		return nil
	}
	if p.frames != nil {
		p.frames.mu.Lock()
		if p.frames.root != nil && p.frames.root.conn != nil {
			conn := p.frames.root.conn
			p.frames.mu.Unlock()
			return conn
		}
		p.frames.mu.Unlock()
	}
	return p.conn
}

func storageCDPCall(ctx context.Context, conn Conn, method string, params interface{}) error {
	if conn == nil {
		return core.NewStorageFailed("storage", "页面连接不可用", nil)
	}
	callCtx, cancel := context.WithTimeout(ctx, storageCDPTimeout)
	defer cancel()
	if err := conn.Call(callCtx, method, params, nil); err != nil {
		return core.NewStorageFailed("storage", "CDP "+method+" 失败", err)
	}
	return nil
}

// applyOriginsLocalStorage 通过 DOMStorage 把各 origin 的 localStorage 写入当前 Context 的页面会话。
func applyOriginsLocalStorage(ctx context.Context, conn Conn, origins map[string][]core.KeyValue, clearExisting bool) error {
	if len(origins) == 0 {
		return nil
	}
	if err := storageCDPCall(ctx, conn, "DOMStorage.enable", nil); err != nil {
		return err
	}
	list := make([]string, 0, len(origins))
	for origin := range origins {
		list = append(list, origin)
	}
	sort.Strings(list)
	for _, origin := range list {
		storageID := map[string]interface{}{"securityOrigin": origin, "isLocalStorage": true}
		if clearExisting {
			if err := storageCDPCall(ctx, conn, "DOMStorage.clear", map[string]interface{}{"storageId": storageID}); err != nil {
				return err
			}
		}
		items := append([]core.KeyValue(nil), origins[origin]...)
		sort.SliceStable(items, func(i, j int) bool { return items[i].Name < items[j].Name })
		for _, kv := range items {
			params := map[string]interface{}{
				"storageId": storageID,
				"key":       kv.Name,
				"value":     kv.Value,
			}
			if err := storageCDPCall(ctx, conn, "DOMStorage.setDOMStorageItem", params); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *Context) applyPendingStorageToPage(ctx context.Context, p *Page) error {
	if c == nil || p == nil {
		return nil
	}
	c.storage.mu.Lock()
	if len(c.storage.pending) == 0 {
		c.storage.mu.Unlock()
		return nil
	}
	pending := clonePendingOrigins(c.storage.pending)
	c.storage.mu.Unlock()
	conn := rootConnForPage(p)
	if conn == nil {
		return core.NewStorageFailed("import_storage_state", "页面连接不可用", nil)
	}
	if err := applyOriginsLocalStorage(ctx, conn, pending, true); err != nil {
		return err
	}
	c.storage.mu.Lock()
	for origin := range pending {
		delete(c.storage.pending, origin)
	}
	c.storage.mu.Unlock()
	return nil
}

// ExportStorageState 导出当前 Context 的 Cookie 与 open pages 的 localStorage（SPEC-060）。
func (c *Context) ExportStorageState(ctx context.Context) (*core.StorageState, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, core.NewCanceled("export_storage_state", "", err)
	}
	if err := c.checkStorageOpen("export_storage_state"); err != nil {
		return nil, err
	}
	cookies, err := c.GetCookies(ctx)
	if err != nil {
		return nil, err
	}
	origins := make([]core.OriginStorage, 0)
	seen := map[string]bool{}
	for _, p := range c.liveRoutePages() {
		origin, ok := pageOriginFromURL(p.currentURL())
		if !ok || seen[origin] {
			continue
		}
		seen[origin] = true
		items, err := p.LocalStorage(ctx)
		if err != nil {
			if core.IsCode(err, core.CodeDetached) {
				continue
			}
			return nil, err
		}
		if len(items) == 0 {
			continue
		}
		origins = append(origins, core.OriginStorage{Origin: origin, LocalStorage: items})
	}
	sort.SliceStable(origins, func(i, j int) bool { return origins[i].Origin < origins[j].Origin })
	return core.NormalizeStorageState(&core.StorageState{Cookies: cookies, Origins: origins})
}

// ImportStorageState 把 Cookie 与 localStorage 导入当前 Context（SPEC-060）。
// 已存在页面时经 DOMStorage 写入；尚无页面时 localStorage 挂起，在首个 NewPage 导航前生效。
func (c *Context) ImportStorageState(ctx context.Context, state *core.StorageState) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return core.NewCanceled("import_storage_state", "", err)
	}
	if err := c.checkStorageOpen("import_storage_state"); err != nil {
		return err
	}
	norm, err := core.NormalizeStorageState(state)
	if err != nil {
		return err
	}
	if len(norm.Cookies) > 0 {
		if err := c.SetCookies(ctx, norm.Cookies); err != nil {
			return err
		}
	}
	origins := originsToMap(norm.Origins)
	if len(origins) == 0 {
		return nil
	}
	var conn Conn
	for _, p := range c.liveRoutePages() {
		if rc := rootConnForPage(p); rc != nil {
			conn = rc
			break
		}
	}
	if conn == nil {
		c.storage.mu.Lock()
		if c.storage.pending == nil {
			c.storage.pending = map[string][]core.KeyValue{}
		}
		for origin, items := range origins {
			c.storage.pending[origin] = items
		}
		c.storage.mu.Unlock()
		return nil
	}
	return applyOriginsLocalStorage(ctx, conn, origins, true)
}

func (c *Context) auditStorageStateFile(start time.Time, result core.AuditResult, err error) {
	if c != nil && c.engine != nil {
		c.engine.auditLocalFile(core.LocalFileStorageState, start, result, err, "", "", "")
	}
}

// SaveStorageStateFile 导出 storageState 并按白名单原子写入文件（不覆盖已有文件，0600）。
func (c *Context) SaveStorageStateFile(ctx context.Context, rawPath string, opt core.StorageStateFileOptions) (*core.StorageStateFileResult, error) {
	start := time.Now()
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, core.NewCanceled("save_storage_state", "", err)
	}
	if err := c.checkStorageOpen("save_storage_state"); err != nil {
		return nil, err
	}
	format, err := core.NormalizeStorageStateFormat(core.StorageStateFormat(opt.Format))
	if err != nil {
		inv := core.NewStorageStateInvalid("save_storage_state", err.Error())
		c.auditStorageStateFile(start, core.AuditResultDenied, inv)
		return nil, inv
	}
	if opt.Encrypt && !storageStateDPAPISupported() {
		return nil, core.NewUnsupported("save_storage_state", "storageState DPAPI 加密（仅 Windows）")
	}
	canonical, err := c.engine.localPathDecision(core.LocalFileStorageState, core.LocalFileWrite, rawPath)
	if err != nil {
		c.auditStorageStateFile(start, core.AuditResultDenied, err)
		return nil, err
	}
	state, err := c.ExportStorageState(ctx)
	if err != nil {
		c.auditStorageStateFile(start, core.AuditResultFailed, err)
		return nil, err
	}
	data, err := core.FormatStorageState(state, format)
	if err != nil {
		c.auditStorageStateFile(start, core.AuditResultFailed, err)
		return nil, err
	}
	if opt.Encrypt {
		data, err = sealStorageStateDPAPI(data)
		if err != nil {
			sf := core.NewStorageFailed("save_storage_state", "DPAPI 加密 storageState 失败", err)
			c.auditStorageStateFile(start, core.AuditResultFailed, sf)
			return nil, sf
		}
	}
	if err := os.MkdirAll(filepath.Dir(canonical), 0o755); err != nil {
		sf := core.NewStorageFailed("save_storage_state", "创建 storageState 目录失败", err)
		c.auditStorageStateFile(start, core.AuditResultFailed, sf)
		return nil, sf
	}
	rechecked, reErr := c.engine.localPathPolicy().resolve(string(core.LocalFileStorageState), rawPath)
	if reErr != nil || !sameLocalPath(rechecked, canonical) {
		if reErr == nil {
			reErr = core.NewPathNotAllowed(string(core.LocalFileStorageState), "输出路径在写入前发生变化")
		}
		c.auditStorageStateFile(start, core.AuditResultDenied, reErr)
		return nil, reErr
	}
	outFile, openErr := os.OpenFile(canonical, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if openErr != nil {
		if os.IsExist(openErr) {
			perr := core.NewPathNotAllowed(string(core.LocalFileStorageState), "目标文件已存在，拒绝覆盖")
			c.auditStorageStateFile(start, core.AuditResultDenied, perr)
			return nil, perr
		}
		sf := core.NewStorageFailed("save_storage_state", "创建 storageState 文件失败", openErr)
		c.auditStorageStateFile(start, core.AuditResultFailed, sf)
		return nil, sf
	}
	_, writeErr := outFile.Write(data)
	closeErr := outFile.Close()
	if writeErr == nil {
		writeErr = closeErr
	}
	if writeErr != nil {
		_ = os.Remove(canonical)
		sf := core.NewStorageFailed("save_storage_state", "写入 storageState 文件失败", writeErr)
		c.auditStorageStateFile(start, core.AuditResultFailed, sf)
		return nil, sf
	}
	info, err := os.Stat(canonical)
	if err != nil {
		sf := core.NewStorageFailed("save_storage_state", "读取 storageState 元数据失败", err)
		c.auditStorageStateFile(start, core.AuditResultFailed, sf)
		return nil, sf
	}
	digest, err := fileSHA256(canonical)
	if err != nil {
		sf := core.NewStorageFailed("save_storage_state", "计算 storageState SHA256 失败", err)
		c.auditStorageStateFile(start, core.AuditResultFailed, sf)
		return nil, sf
	}
	result := &core.StorageStateFileResult{
		Path:      canonical,
		Bytes:     info.Size(),
		SHA256:    digest,
		Encrypted: opt.Encrypt,
		Format:    string(format),
		Cookies:   len(state.Cookies),
		Origins:   len(state.Origins),
	}
	c.auditStorageStateFile(start, core.AuditResultAllowed, nil)
	return result, nil
}

// LoadStorageStateFile 从白名单内文件读取并解析 storageState（不自动导入 Context）。
func (c *Context) LoadStorageStateFile(ctx context.Context, rawPath string, opt core.StorageStateFileOptions) (*core.StorageState, error) {
	start := time.Now()
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, core.NewCanceled("load_storage_state", "", err)
	}
	if err := c.checkStorageOpen("load_storage_state"); err != nil {
		return nil, err
	}
	format, err := core.NormalizeStorageStateFormat(core.StorageStateFormat(opt.Format))
	if err != nil {
		inv := core.NewStorageStateInvalid("load_storage_state", err.Error())
		c.auditStorageStateFile(start, core.AuditResultDenied, inv)
		return nil, inv
	}
	if opt.Encrypt && !storageStateDPAPISupported() {
		return nil, core.NewUnsupported("load_storage_state", "storageState DPAPI 解密（仅 Windows）")
	}
	canonical, err := c.engine.localPathDecision(core.LocalFileStorageState, core.LocalFileRead, rawPath)
	if err != nil {
		c.auditStorageStateFile(start, core.AuditResultDenied, err)
		return nil, err
	}
	info, err := os.Stat(canonical)
	if err != nil {
		sf := core.NewStorageFailed("load_storage_state", "读取 storageState 文件失败", err)
		c.auditStorageStateFile(start, core.AuditResultFailed, sf)
		return nil, sf
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		perr := core.NewPathNotAllowed(string(core.LocalFileStorageState), "storageState 文件必须是普通文件")
		c.auditStorageStateFile(start, core.AuditResultDenied, perr)
		return nil, perr
	}
	if info.Size() > maxStorageStateFileBytes {
		inv := core.NewStorageStateInvalid("load_storage_state", "storageState 文件超过 16 MiB 上限")
		c.auditStorageStateFile(start, core.AuditResultFailed, inv)
		return nil, inv
	}
	data, err := os.ReadFile(canonical)
	if err != nil {
		sf := core.NewStorageFailed("load_storage_state", "读取 storageState 文件失败", err)
		c.auditStorageStateFile(start, core.AuditResultFailed, sf)
		return nil, sf
	}
	trimmed := bytes.TrimSpace(data)
	if opt.Encrypt {
		if !bytes.HasPrefix(trimmed, []byte(storageStateDPAPIPrefix)) {
			inv := core.NewStorageStateInvalid("load_storage_state", "已设置 Encrypt=true，但文件不是 DPAPI 密文")
			c.auditStorageStateFile(start, core.AuditResultFailed, inv)
			return nil, inv
		}
		plain, derr := openStorageStateDPAPI(data)
		if derr != nil {
			sf := core.NewStorageFailed("load_storage_state", "DPAPI 解密 storageState 失败", derr)
			c.auditStorageStateFile(start, core.AuditResultFailed, sf)
			return nil, sf
		}
		data = plain
	} else if bytes.HasPrefix(trimmed, []byte(storageStateDPAPIPrefix)) {
		inv := core.NewStorageStateInvalid("load_storage_state", "文件为 DPAPI 密文，请设置 Encrypt=true")
		c.auditStorageStateFile(start, core.AuditResultFailed, inv)
		return nil, inv
	}
	state, err := core.ParseStorageState(data, format)
	if err != nil {
		c.auditStorageStateFile(start, core.AuditResultFailed, err)
		return nil, err
	}
	c.auditStorageStateFile(start, core.AuditResultAllowed, nil)
	return state, nil
}

func storageStateErrorf(op, format string, args ...interface{}) error {
	return core.NewStorageFailed(op, fmt.Sprintf(format, args...), nil)
}
