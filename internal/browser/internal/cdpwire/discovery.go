package cdpwire

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var localHTTPClient = &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil}}

// VersionInfo 描述 /json/version 返回的浏览器信息。
type VersionInfo struct {
	Browser              string `json:"Browser"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

// DiscoverVersion 查询本机 CDP /json/version。
func DiscoverVersion(ctx context.Context, baseURL string) (VersionInfo, error) {
	u, err := CheckCDPURL(baseURL)
	if err != nil {
		return VersionInfo{}, err
	}
	u.Path = "/json/version"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return VersionInfo{}, err
	}
	resp, err := localHTTPClient.Do(req)
	if err != nil {
		return VersionInfo{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return VersionInfo{}, fmt.Errorf("CDP /json/version 返回 %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return VersionInfo{}, err
	}
	var v VersionInfo
	if err := json.Unmarshal(body, &v); err != nil {
		return VersionInfo{}, err
	}
	return v, nil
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
