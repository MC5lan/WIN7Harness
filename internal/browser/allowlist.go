package browser

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// ParseAllowedHosts 解析用户在设置框输入的白名单文本（支持换行、逗号、分号、空格分隔）。
func ParseAllowedHosts(text string) []string {
	fields := strings.FieldsFunc(text, func(r rune) bool {
		return r == ',' || r == '，' || r == ';' || r == '；' || r == '\n' || r == '\r' || r == '\t' || r == ' '
	})
	seen := make(map[string]bool, len(fields))
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		key := strings.ToLower(f)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, f)
	}
	return out
}

// CheckURL 校验目标网页地址是否合法且命中内网白名单。
func CheckURL(rawURL string, allowedHosts []string) (*url.URL, error) {
	raw := strings.TrimSpace(rawURL)
	if raw == "" {
		return nil, fmt.Errorf("网页地址不能为空")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("网页地址不合法: %v", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("仅支持 http:// 或 https:// 协议，已拒绝 %q", u.Scheme)
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return nil, fmt.Errorf("网页地址缺少主机名: %s", raw)
	}
	if len(allowedHosts) == 0 {
		return nil, fmt.Errorf("尚未配置内网域名白名单，请先在「设置 → 浏览器自动化」中添加允许访问的内网域名或网段")
	}
	port := u.Port()
	for _, pat := range allowedHosts {
		if matchHostPattern(host, port, pat) {
			return u, nil
		}
	}
	return nil, fmt.Errorf("地址 %s 不在浏览器白名单内（如需访问请将其域名加入「设置 → 浏览器自动化」白名单）", u.Host)
}

// CheckCDPURL 校验外部 CDP 调试地址，仅允许本机回环地址。
func CheckCDPURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("CDP 地址不能为空")
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("CDP 地址不合法: %v", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" && scheme != "ws" && scheme != "wss" {
		return nil, fmt.Errorf("CDP 地址协议不支持: %s", u.Scheme)
	}
	h := strings.ToLower(u.Hostname())
	if h != "127.0.0.1" && h != "localhost" && h != "::1" {
		return nil, fmt.Errorf("出于安全限制，CDP 地址仅允许连接本机 (127.0.0.1 / localhost)，拒绝 %s", h)
	}
	return u, nil
}

func matchHostPattern(targetHost, targetPort, rawPattern string) bool {
	pat := strings.TrimSpace(rawPattern)
	if pat == "" {
		return false
	}
	if strings.Contains(pat, "://") {
		if pu, err := url.Parse(pat); err == nil && pu.Host != "" {
			pat = pu.Host
		}
	}
	if i := strings.IndexByte(pat, '/'); i >= 0 {
		// 仅当不是 CIDR 时才裁掉路径
		if _, _, err := net.ParseCIDR(pat); err != nil {
			pat = pat[:i]
		}
	}
	pat = strings.ToLower(strings.TrimSpace(pat))
	if pat == "" {
		return false
	}

	// CIDR 网段（如 10.20.0.0/16）
	if _, ipNet, err := net.ParseCIDR(pat); err == nil {
		ip := net.ParseIP(targetHost)
		return ip != nil && ipNet.Contains(ip)
	}

	patHost, patPort := splitPatternHostPort(pat)
	if patPort != "" && targetPort != patPort {
		return false
	}
	if patHost == targetHost {
		return true
	}
	// 泛域名 *.corp.local
	if strings.HasPrefix(patHost, "*.") {
		suffix := patHost[1:] // ".corp.local"
		return strings.HasSuffix(targetHost, suffix) && len(targetHost) > len(suffix)
	}
	// IP 通配前缀 10.20.* / 192.168.1.*
	if strings.HasSuffix(patHost, ".*") {
		prefix := strings.TrimSuffix(patHost, "*") // "10.20."
		return net.ParseIP(targetHost) != nil && strings.HasPrefix(targetHost, prefix)
	}
	return false
}

func splitPatternHostPort(pat string) (host, port string) {
	if strings.HasPrefix(pat, "[") {
		if h, p, err := net.SplitHostPort(pat); err == nil {
			return h, p
		}
		return strings.Trim(pat, "[]"), ""
	}
	if strings.Count(pat, ":") == 1 {
		if h, p, err := net.SplitHostPort(pat); err == nil {
			return h, p
		}
	}
	return pat, ""
}
