package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
)

// StorageStateFormat 是 StorageState 文件格式名（SPEC-060）。
type StorageStateFormat string

const (
	// StorageStateFormatPlaywright 是 Playwright 兼容的 storageState JSON（默认）。
	StorageStateFormatPlaywright StorageStateFormat = "playwright"
	// StorageStateFormatNetscape 是 Netscape Cookie 文件（仅 cookies，不保存 origins）。
	StorageStateFormatNetscape StorageStateFormat = "netscape"
)

// NormalizeStorageStateFormat 规范化格式名并接受常见别名。
func NormalizeStorageStateFormat(format StorageStateFormat) (StorageStateFormat, error) {
	switch strings.ToLower(strings.TrimSpace(string(format))) {
	case "", "playwright", "json", "storage-state", "storage_state":
		return StorageStateFormatPlaywright, nil
	case "netscape", "netscape-cookies", "cookiefile":
		return StorageStateFormatNetscape, nil
	default:
		return "", fmt.Errorf("未知存储态格式 %q（支持 playwright/netscape）", format)
	}
}

// NormalizeOrigin 校验并规范化 origin（scheme://host[:port]，无路径/查询/片段/userinfo）。
func NormalizeOrigin(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", fmt.Errorf("origin 不能为空")
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", fmt.Errorf("origin 无法解析：%w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("origin 仅支持 http/https，实际 %q", scheme)
	}
	if u.Host == "" {
		return "", fmt.Errorf("origin 缺少 host")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", fmt.Errorf("origin 不能包含 userinfo/路径/查询/片段")
	}
	return scheme + "://" + strings.ToLower(u.Host), nil
}

// NormalizeStorageState 校验并规范化 storageState 的副本；非法输入返回 storage_state_invalid。
func NormalizeStorageState(state *StorageState) (*StorageState, error) {
	if state == nil {
		return nil, NewStorageStateInvalid("storage_state", "StorageState 不能为空")
	}
	cookies, err := NormalizeCookies(state.Cookies)
	if err != nil {
		return nil, NewStorageStateInvalid("storage_state", err.Error())
	}
	out := &StorageState{Cookies: cookies, Origins: make([]OriginStorage, 0, len(state.Origins))}
	seenOrigins := map[string]bool{}
	for i, origin := range state.Origins {
		canonical, err := NormalizeOrigin(origin.Origin)
		if err != nil {
			return nil, NewStorageStateInvalid("storage_state", fmt.Sprintf("origins[%d] %v", i, err))
		}
		if seenOrigins[canonical] {
			return nil, NewStorageStateInvalid("storage_state", fmt.Sprintf("origins 重复：%s", canonical))
		}
		seenOrigins[canonical] = true
		items := make([]KeyValue, 0, len(origin.LocalStorage))
		seenKeys := map[string]bool{}
		for j, kv := range origin.LocalStorage {
			if kv.Name == "" {
				return nil, NewStorageStateInvalid("storage_state", fmt.Sprintf("origins[%d].localStorage[%d] name 不能为空", i, j))
			}
			if seenKeys[kv.Name] {
				return nil, NewStorageStateInvalid("storage_state", fmt.Sprintf("origins[%d] localStorage 键重复：%s", i, kv.Name))
			}
			seenKeys[kv.Name] = true
			items = append(items, KeyValue{Name: kv.Name, Value: kv.Value})
		}
		sort.SliceStable(items, func(a, b int) bool { return items[a].Name < items[b].Name })
		out.Origins = append(out.Origins, OriginStorage{Origin: canonical, LocalStorage: items})
	}
	sort.SliceStable(out.Origins, func(i, j int) bool { return out.Origins[i].Origin < out.Origins[j].Origin })
	return out, nil
}

// ParseStorageState 解析 storageState 文件；非法输入返回 storage_state_invalid。
func ParseStorageState(data []byte, format StorageStateFormat) (*StorageState, error) {
	norm, err := NormalizeStorageStateFormat(format)
	if err != nil {
		return nil, NewStorageStateInvalid("parse_storage_state", err.Error())
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, NewStorageStateInvalid("parse_storage_state", "storageState 数据为空")
	}
	switch norm {
	case StorageStateFormatNetscape:
		cookies, err := ParseCookies(trimmed, CookieFormatNetscape)
		if err != nil {
			return nil, err
		}
		return &StorageState{Cookies: cookies, Origins: []OriginStorage{}}, nil
	case StorageStateFormatPlaywright:
		if trimmed[0] != '{' {
			return nil, NewStorageStateInvalid("parse_storage_state", "storageState 顶层必须是 JSON 对象")
		}
		var state StorageState
		if err := json.Unmarshal(trimmed, &state); err != nil {
			return nil, NewStorageStateInvalid("parse_storage_state", "storageState JSON 无效: "+err.Error())
		}
		return NormalizeStorageState(&state)
	default:
		return nil, NewStorageStateInvalid("parse_storage_state", "未知存储态格式")
	}
}

// FormatStorageState 序列化 storageState；Netscape 格式遇到 origins 返回 storage_state_invalid。
func FormatStorageState(state *StorageState, format StorageStateFormat) ([]byte, error) {
	norm, err := NormalizeStorageStateFormat(format)
	if err != nil {
		return nil, NewStorageStateInvalid("format_storage_state", err.Error())
	}
	normalized, err := NormalizeStorageState(state)
	if err != nil {
		return nil, err
	}
	switch norm {
	case StorageStateFormatNetscape:
		if len(normalized.Origins) > 0 {
			return nil, NewStorageStateInvalid("format_storage_state", "Netscape 格式只保存 Cookie，不能保存 localStorage origins")
		}
		return FormatCookies(normalized.Cookies, CookieFormatNetscape)
	case StorageStateFormatPlaywright:
		if normalized.Cookies == nil {
			normalized.Cookies = []Cookie{}
		}
		if normalized.Origins == nil {
			normalized.Origins = []OriginStorage{}
		}
		for i := range normalized.Origins {
			if normalized.Origins[i].LocalStorage == nil {
				normalized.Origins[i].LocalStorage = []KeyValue{}
			}
		}
		b, err := json.Marshal(normalized)
		if err != nil {
			return nil, NewStorageStateInvalid("format_storage_state", "storageState 序列化失败: "+err.Error())
		}
		return b, nil
	default:
		return nil, NewStorageStateInvalid("format_storage_state", "未知存储态格式")
	}
}

// WebStoragePage 是 Page 级 localStorage/sessionStorage 操作的可选扩展接口（SPEC-060，M5-03）。
type WebStoragePage interface {
	LocalStorage(ctx context.Context) ([]KeyValue, error)
	SetLocalStorage(ctx context.Context, key, value string) error
	RemoveLocalStorage(ctx context.Context, key string) error
	ClearLocalStorage(ctx context.Context) error

	SessionStorage(ctx context.Context) ([]KeyValue, error)
	SetSessionStorage(ctx context.Context, key, value string) error
	RemoveSessionStorage(ctx context.Context, key string) error
	ClearSessionStorage(ctx context.Context) error
}

// StorageStateFileOptions 是 storageState 文件保存/加载选项（SPEC-060）。
type StorageStateFileOptions struct {
	// Format 为空等价 playwright JSON。
	Format string `json:"format,omitempty"`
	// Encrypt 为 true 时使用 Windows DPAPI 加密/解密（非 Windows 返回 unsupported_capability）。
	Encrypt bool `json:"encrypt,omitempty"`
}

// StorageStateFileResult 是 storageState 文件保存结果（不含文件内容/凭据）。
type StorageStateFileResult struct {
	Path      string `json:"path"`
	Bytes     int64  `json:"bytes"`
	SHA256    string `json:"sha256"`
	Encrypted bool   `json:"encrypted"`
	Format    string `json:"format"`
	Cookies   int    `json:"cookies"`
	Origins   int    `json:"origins"`
}

// StorageStateManager 是 Context 级 storageState 导入/导出与文件保存/加载的可选扩展接口（SPEC-060）。
type StorageStateManager interface {
	ExportStorageState(ctx context.Context) (*StorageState, error)
	ImportStorageState(ctx context.Context, state *StorageState) error
	SaveStorageStateFile(ctx context.Context, rawPath string, opt StorageStateFileOptions) (*StorageStateFileResult, error)
	LoadStorageStateFile(ctx context.Context, rawPath string, opt StorageStateFileOptions) (*StorageState, error)
}
