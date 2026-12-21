package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// CookieFormat 是 Cookie 可交换文件的格式名（SPEC-059）。
type CookieFormat string

const (
	// CookieFormatJSON 是 Cookie 数组 JSON（StorageState 的 cookies 子集）。
	CookieFormatJSON CookieFormat = "json"
	// CookieFormatNetscape 是 Netscape HTTP Cookie File（7 列 tab 分隔）。
	CookieFormatNetscape CookieFormat = "netscape"
	// CookieFormatStorageState 是 Playwright storageState JSON（{cookies,origins}）。
	CookieFormatStorageState CookieFormat = "storage-state"
)

// NormalizeCookieFormat 规范化格式名并接受常见别名；未知格式返回可见错误。
func NormalizeCookieFormat(format CookieFormat) (CookieFormat, error) {
	switch strings.ToLower(strings.TrimSpace(string(format))) {
	case "", "json":
		return CookieFormatJSON, nil
	case "netscape", "netscape-cookies", "cookiefile":
		return CookieFormatNetscape, nil
	case "storage-state", "storage_state", "playwright", "storage":
		return CookieFormatStorageState, nil
	default:
		return "", fmt.Errorf("未知 Cookie 格式 %q（支持 json/netscape/storage-state）", format)
	}
}

// NormalizeSameSite 把 SameSite 归一到 CDP 取值（Strict/Lax/None）；空串表示未指定。
func NormalizeSameSite(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "unspecified":
		return "", nil
	case "strict":
		return "Strict", nil
	case "lax":
		return "Lax", nil
	case "none", "no_restriction":
		return "None", nil
	default:
		return "", fmt.Errorf("不支持的 SameSite %q（支持 Strict/Lax/None）", raw)
	}
}

// Normalize 校验并规范化单条 Cookie：Name 必填、Domain 必填、Path 缺省 "/"、
// SameSite 归一、Expires 必须为有限数。
func (c Cookie) Normalize() (Cookie, error) {
	out := c
	if strings.TrimSpace(out.Name) == "" {
		return Cookie{}, fmt.Errorf("Cookie name 不能为空")
	}
	if strings.ContainsAny(out.Name, "\t\r\n;= ") {
		return Cookie{}, fmt.Errorf("Cookie name 含非法字符")
	}
	out.Domain = strings.TrimSpace(out.Domain)
	if out.Domain == "" {
		return Cookie{}, fmt.Errorf("Cookie domain 不能为空")
	}
	if strings.ContainsAny(out.Domain, "\t\r\n /") {
		return Cookie{}, fmt.Errorf("Cookie domain 非法")
	}
	out.Path = strings.TrimSpace(out.Path)
	if out.Path == "" {
		out.Path = "/"
	}
	if !strings.HasPrefix(out.Path, "/") {
		return Cookie{}, fmt.Errorf("Cookie path 必须以 / 开头")
	}
	if strings.ContainsAny(out.Path, "\t\r\n") {
		return Cookie{}, fmt.Errorf("Cookie path 含非法字符")
	}
	if math.IsNaN(out.Expires) || math.IsInf(out.Expires, 0) {
		return Cookie{}, fmt.Errorf("Cookie expires 必须为有限数")
	}
	sameSite, err := NormalizeSameSite(out.SameSite)
	if err != nil {
		return Cookie{}, err
	}
	out.SameSite = sameSite
	if strings.ContainsAny(out.Value, "\r\n") {
		return Cookie{}, fmt.Errorf("Cookie value 不能包含换行")
	}
	return out, nil
}

// NormalizeCookies 复制并逐条规范化 Cookie 列表。
func NormalizeCookies(cookies []Cookie) ([]Cookie, error) {
	out := make([]Cookie, 0, len(cookies))
	for i, c := range cookies {
		n, err := c.Normalize()
		if err != nil {
			return nil, fmt.Errorf("第 %d 条 Cookie 无效: %w", i+1, err)
		}
		out = append(out, n)
	}
	return out, nil
}

// ParseCookies 解析指定格式的 Cookie 数据；非法输入返回 storage_state_invalid。
func ParseCookies(data []byte, format CookieFormat) ([]Cookie, error) {
	norm, err := NormalizeCookieFormat(format)
	if err != nil {
		return nil, NewStorageStateInvalid("parse_cookies", err.Error())
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, NewStorageStateInvalid("parse_cookies", "Cookie 数据为空")
	}
	switch norm {
	case CookieFormatJSON:
		if bytes.Equal(trimmed, []byte("null")) {
			return nil, NewStorageStateInvalid("parse_cookies", "Cookie JSON 必须为数组")
		}
		var raw []Cookie
		if err := json.Unmarshal(trimmed, &raw); err != nil {
			return nil, NewStorageStateInvalid("parse_cookies", "Cookie JSON 无效: "+err.Error())
		}
		if raw == nil {
			raw = []Cookie{}
		}
		out, err := NormalizeCookies(raw)
		if err != nil {
			return nil, NewStorageStateInvalid("parse_cookies", err.Error())
		}
		return out, nil
	case CookieFormatStorageState:
		var probe map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &probe); err != nil {
			return nil, NewStorageStateInvalid("parse_cookies", "storageState JSON 无效: "+err.Error())
		}
		if _, ok := probe["cookies"]; !ok {
			return nil, NewStorageStateInvalid("parse_cookies", "storageState 缺少 cookies 字段")
		}
		var doc struct {
			Cookies []Cookie `json:"cookies"`
		}
		if err := json.Unmarshal(trimmed, &doc); err != nil {
			return nil, NewStorageStateInvalid("parse_cookies", "storageState cookies 字段无效: "+err.Error())
		}
		out, err := NormalizeCookies(doc.Cookies)
		if err != nil {
			return nil, NewStorageStateInvalid("parse_cookies", err.Error())
		}
		return out, nil
	case CookieFormatNetscape:
		return parseNetscapeCookies(string(data))
	default:
		return nil, NewStorageStateInvalid("parse_cookies", "未知 Cookie 格式")
	}
}

func parseNetscapeCookies(text string) ([]Cookie, error) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")
	out := make([]Cookie, 0)
	for idx, rawLine := range lines {
		line := rawLine
		if strings.TrimSpace(line) == "" {
			continue
		}
		httpOnly := false
		if strings.HasPrefix(line, "#HttpOnly_") {
			httpOnly = true
			line = strings.TrimPrefix(line, "#HttpOnly_")
		} else if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		fields := strings.SplitN(line, "\t", 7)
		if len(fields) != 7 {
			return nil, NewStorageStateInvalid("parse_cookies", fmt.Sprintf("Netscape Cookie 第 %d 行字段数不是 7", idx+1))
		}
		domain := strings.TrimSpace(fields[0])
		domainFlag := strings.ToUpper(strings.TrimSpace(fields[1]))
		path := strings.TrimSpace(fields[2])
		secureFlag := strings.ToUpper(strings.TrimSpace(fields[3]))
		expiresRaw := strings.TrimSpace(fields[4])
		name := fields[5]
		value := fields[6]
		if domainFlag != "TRUE" && domainFlag != "FALSE" {
			return nil, NewStorageStateInvalid("parse_cookies", fmt.Sprintf("Netscape Cookie 第 %d 行 domain flag 非法", idx+1))
		}
		if secureFlag != "TRUE" && secureFlag != "FALSE" {
			return nil, NewStorageStateInvalid("parse_cookies", fmt.Sprintf("Netscape Cookie 第 %d 行 secure 标记非法", idx+1))
		}
		expires, err := strconv.ParseFloat(expiresRaw, 64)
		if err != nil || math.IsNaN(expires) || math.IsInf(expires, 0) {
			return nil, NewStorageStateInvalid("parse_cookies", fmt.Sprintf("Netscape Cookie 第 %d 行 expires 非法", idx+1))
		}
		c, err := Cookie{
			Name:     name,
			Value:    value,
			Domain:   domain,
			Path:     path,
			Expires:  expires,
			HTTPOnly: httpOnly,
			Secure:   secureFlag == "TRUE",
		}.Normalize()
		if err != nil {
			return nil, NewStorageStateInvalid("parse_cookies", fmt.Sprintf("Netscape Cookie 第 %d 行无效: %v", idx+1, err))
		}
		out = append(out, c)
	}
	return out, nil
}

// FormatCookies 按指定格式序列化 Cookie 列表；非法 Cookie/格式返回 storage_state_invalid。
func FormatCookies(cookies []Cookie, format CookieFormat) ([]byte, error) {
	norm, err := NormalizeCookieFormat(format)
	if err != nil {
		return nil, NewStorageStateInvalid("format_cookies", err.Error())
	}
	cookies, err = NormalizeCookies(cookies)
	if err != nil {
		return nil, NewStorageStateInvalid("format_cookies", err.Error())
	}
	if cookies == nil {
		cookies = []Cookie{}
	}
	switch norm {
	case CookieFormatJSON:
		b, err := json.Marshal(cookies)
		if err != nil {
			return nil, NewStorageStateInvalid("format_cookies", "JSON 序列化失败: "+err.Error())
		}
		return b, nil
	case CookieFormatStorageState:
		b, err := json.Marshal(StorageState{Cookies: cookies, Origins: []OriginStorage{}})
		if err != nil {
			return nil, NewStorageStateInvalid("format_cookies", "storageState 序列化失败: "+err.Error())
		}
		return b, nil
	case CookieFormatNetscape:
		var b strings.Builder
		b.WriteString("# Netscape HTTP Cookie File\n")
		for i, c := range cookies {
			if strings.ContainsAny(c.Name, "\t\r\n") || strings.ContainsAny(c.Value, "\t\r\n") ||
				strings.ContainsAny(c.Domain, "\t\r\n") || strings.ContainsAny(c.Path, "\t\r\n") {
				return nil, NewStorageStateInvalid("format_cookies", fmt.Sprintf("第 %d 条 Cookie 含无法写入 Netscape 格式的控制字符", i+1))
			}
			domainFlag := "FALSE"
			if strings.HasPrefix(c.Domain, ".") {
				domainFlag = "TRUE"
			}
			secureFlag := "FALSE"
			if c.Secure {
				secureFlag = "TRUE"
			}
			expires := int64(0)
			if c.Expires > 0 {
				expires = int64(c.Expires)
			}
			line := strings.Join([]string{c.Domain, domainFlag, c.Path, secureFlag, strconv.FormatInt(expires, 10), c.Name, c.Value}, "\t")
			if c.HTTPOnly {
				line = "#HttpOnly_" + line
			}
			b.WriteString(line)
			b.WriteByte('\n')
		}
		return []byte(b.String()), nil
	default:
		return nil, NewStorageStateInvalid("format_cookies", "未知 Cookie 格式")
	}
}

// CookieStore 是 Context 级 Cookie 读写的可选扩展接口（SPEC-059，M5-01）。
type CookieStore interface {
	GetCookies(ctx context.Context) ([]Cookie, error)
	SetCookies(ctx context.Context, cookies []Cookie) error
	DeleteCookies(ctx context.Context, filters []Cookie) error
	ClearCookies(ctx context.Context) error
}
