package tools

// 可选搜索 API：配置环境变量后 web_search 优先调用 API；未配置或失败时回退公开 HTML 结果页。
//   - Serper：WIN7HARNESS_SERPER_API_KEY（或 SERPER_API_KEY）
//   - SearXNG：WIN7HARNESS_SEARXNG_URL（或 SEARXNG_URL），需实例允许 format=json
//   - WIN7HARNESS_SEARCH_PROVIDER=serper|searxng|html 可强制来源（html 关闭 API）
// API Key 只从环境变量读取，不写配置/日志；错误信息不回显 Key。

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"win7harness/internal/core"
)

type apiSearchEngine struct {
	name   string
	search func(parent context.Context, query string, timeout time.Duration, limit int) ([]searchHit, error)
}

func webSearchEnv(names ...string) string {
	for _, n := range names {
		if v := strings.TrimSpace(os.Getenv(n)); v != "" {
			return v
		}
	}
	return ""
}

func configuredSearchAPIs() []apiSearchEngine {
	pref := strings.ToLower(strings.TrimSpace(os.Getenv("WIN7HARNESS_SEARCH_PROVIDER")))
	if pref == "html" || pref == "off" || pref == "none" {
		return nil
	}
	var out []apiSearchEngine
	if pref == "" || pref == "serper" {
		if key := webSearchEnv("WIN7HARNESS_SERPER_API_KEY", "SERPER_API_KEY"); key != "" {
			k := key
			out = append(out, apiSearchEngine{name: "serper", search: func(parent context.Context, query string, timeout time.Duration, limit int) ([]searchHit, error) {
				return searchSerper(parent, k, query, timeout, limit)
			}})
		}
	}
	if pref == "" || pref == "searxng" || pref == "searx" {
		if base := webSearchEnv("WIN7HARNESS_SEARXNG_URL", "SEARXNG_URL"); base != "" {
			b := base
			out = append(out, apiSearchEngine{name: "searxng", search: func(parent context.Context, query string, timeout time.Duration, limit int) ([]searchHit, error) {
				return searchSearXNG(parent, b, query, timeout, limit)
			}})
		}
	}
	return out
}

const webSearchAPIBodyLimit = 2 << 20

func searchSerper(parent context.Context, key, query string, timeout time.Duration, limit int) ([]searchHit, error) {
	const addr = "https://google.serper.dev/search"
	u, err := url.Parse(addr)
	if err != nil {
		return nil, err
	}
	if err := checkPublicURL(u); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(map[string]interface{}{"q": query, "num": limit})
	if err != nil {
		return nil, err
	}
	reqCtx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, addr, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-API-KEY", key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Win7Harness/"+core.Version)
	client := &http.Client{Timeout: timeout, Transport: safeTransport()}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("serper 请求失败: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("serper 返回 HTTP %s", resp.Status)
	}
	body, _, err := readLimited(resp.Body, webSearchAPIBodyLimit)
	if err != nil {
		return nil, fmt.Errorf("serper 读取失败: %v", err)
	}
	return parseSerperJSON(body, limit)
}

func searchSearXNG(parent context.Context, base, query string, timeout time.Duration, limit int) ([]searchHit, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		return nil, fmt.Errorf("SearXNG 地址需以 http:// 或 https:// 开头")
	}
	addr := base + "/search?q=" + url.QueryEscape(query) + "&format=json"
	reqCtx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, addr, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Win7Harness/"+core.Version)
	req.Header.Set("Accept", "application/json")
	// 地址来自本机环境变量（可指向自建/内网实例），不走面向模型输入的私网拦截。
	client := &http.Client{Timeout: timeout, Transport: &http.Transport{Proxy: http.ProxyFromEnvironment}}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("searxng 请求失败: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("searxng 返回 HTTP %s", resp.Status)
	}
	body, _, err := readLimited(resp.Body, webSearchAPIBodyLimit)
	if err != nil {
		return nil, fmt.Errorf("searxng 读取失败: %v", err)
	}
	return parseSearXNGJSON(body, limit)
}

func parseSerperJSON(data []byte, limit int) ([]searchHit, error) {
	var r struct {
		Organic []struct {
			Title   string `json:"title"`
			Link    string `json:"link"`
			Snippet string `json:"snippet"`
		} `json:"organic"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("serper 响应解析失败: %v", err)
	}
	hits := make([]searchHit, 0, len(r.Organic))
	for _, it := range r.Organic {
		link := strings.TrimSpace(it.Link)
		if link == "" {
			continue
		}
		hits = append(hits, searchHit{Title: normText(it.Title), URL: link, Snippet: normText(it.Snippet)})
		if limit > 0 && len(hits) >= limit {
			break
		}
	}
	return hits, nil
}

func parseSearXNGJSON(data []byte, limit int) ([]searchHit, error) {
	var r struct {
		Results []struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			Content string `json:"content"`
		} `json:"results"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("searxng 响应解析失败: %v", err)
	}
	hits := make([]searchHit, 0, len(r.Results))
	for _, it := range r.Results {
		link := strings.TrimSpace(it.URL)
		if link == "" {
			continue
		}
		hits = append(hits, searchHit{Title: normText(it.Title), URL: link, Snippet: normText(it.Content)})
		if limit > 0 && len(hits) >= limit {
			break
		}
	}
	return hits, nil
}
