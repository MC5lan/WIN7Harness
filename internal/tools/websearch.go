package tools

// 联网搜索：web_fetch 只能抓"已经知道地址"的页面，模型没有地址就无从下手。
// 本工具补上入口——用公开的 HTML 搜索结果页做检索，再把候选地址交给 web_fetch 精读。
//
// 设计取舍：
//   - 不依赖任何 API Key。Win7 用户多半没条件申请搜索 API，开箱即用才是硬指标；
//   - 可选：环境变量配置 Serper / SearXNG API 后优先走 API（见 websearch_api.go），失败回退 HTML；
//   - 含汉字的查询优先搜狗，各引擎串行尝试，共用时间预算；
//   - 只抓结果列表，不自动抓正文，避免一次调用把上下文塞满、也把选择权留给模型；
//   - 解析函数与网络分离，可脱网用固定 HTML 断言，自检不依赖外网。

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"win7harness/internal/core"
)

func init() {
	register(Tool{
		Name: "web_search",
		Desc: "联网搜索：给出关键词，返回标题 / 链接 / 摘要列表，用于查最新资料、找官网、找报错出处。" +
			"拿到结果后挑最相关的地址再用 web_fetch 精读。不需要 API Key，默认走公开搜索结果页。" +
			"查新闻时核对正文和发布日期。各来源均失败时说明限制，不要反复换词或抓取搜索页。",
		Schema: `{
  "type":"object",
  "properties":{
    "query":{"type":"string","description":"搜索关键词，带上关键实体、版本号、错误码会更准"},
    "max_results":{"type":"integer","description":"返回几条结果，默认 8，最多 15"},
    "site":{"type":"string","description":"限定站点域名，如 github.com / go.dev，可留空"}
  },
  "required":["query"]
}`,
		Run: runWebSearch,
	})
}

const (
	webSearchDefault = 8
	webSearchMax     = 15
	// 结果页最多读 1MB：搜索页本身不大，超了基本是异常页。
	webSearchBodyLimit   = 1 << 20
	webSearchTimeout     = 20 * time.Second
	webSearchPageTimeout = 4 * time.Second
	webSearchAPITimeout  = 6 * time.Second
)

// searchHit 一条搜索结果。
type searchHit struct {
	Title   string
	URL     string
	Snippet string
	Date    string // 搜索页标注的日期，仍需核实原文
}

func runWebSearch(ctx *Context, args map[string]interface{}) (Result, error) {
	if cfg := core.Get(); cfg != nil && cfg.OfflineMode {
		return Result{}, fmt.Errorf("当前已开启「纯内网 / 离线模式」，公网搜索已禁用；请改用本地文件、资料库或白名单内网浏览器")
	}
	q := strings.TrimSpace(Get(args, "query"))
	if q == "" {
		return Result{}, fmt.Errorf("query 为空")
	}
	n := GetInt(args, "max_results", webSearchDefault)
	if n <= 0 {
		n = webSearchDefault
	}
	if n > webSearchMax {
		n = webSearchMax
	}
	site := strings.TrimSpace(Get(args, "site"))
	query := q
	if site != "" {
		query = q + " site:" + strings.TrimPrefix(strings.TrimPrefix(site, "http://"), "https://")
	}

	if ctx != nil && ctx.Progress != nil {
		ctx.Progress("搜索：" + query)
	}

	hits, engine, err := searchWithFallback(baseContext(ctx), query, n, webSearchSources(q))
	if err != nil {
		return Result{}, err
	}

	var b strings.Builder
	fmt.Fprintf(&b, "关键词：%s\n来源：%s\n结果：%d 条\n---\n", query, engine, len(hits))
	for i, h := range hits {
		fmt.Fprintf(&b, "%d. %s", i+1, truncateRunes(h.Title, 200))
		if h.Date != "" {
			fmt.Fprintf(&b, "（搜索页标注 %s）", h.Date)
		}
		b.WriteByte('\n')
		fmt.Fprintf(&b, "   %s\n", h.URL)
		if h.Snippet != "" {
			fmt.Fprintf(&b, "   %s\n", truncateRunes(h.Snippet, 240))
		}
	}
	b.WriteString("---\n以上仅为搜索线索，用 web_fetch 核实原文；涉及最新消息时核对发布日期，不要把旧闻当新消息。")
	return Result{Output: b.String(), Title: "搜索"}, nil
}

type searchSource struct {
	name   string
	search func(context.Context, string, int) ([]searchHit, error)
}

func webSearchSources(q string) []searchSource {
	sources := configuredSearchAPIs()
	for _, page := range publicSearchEngines(q) {
		sources = append(sources, searchSource{name: page.name, search: page.search})
	}
	return sources
}

// 串行执行，保留各来源的失败原因，避免最后一个空页掩盖网络故障。
func searchWithFallback(parent context.Context, query string, n int, sources []searchSource) ([]searchHit, string, error) {
	ctx, cancel := context.WithTimeout(parent, webSearchTimeout)
	defer cancel()
	var failures []string
	for _, src := range sources {
		if ctx.Err() != nil {
			break
		}
		hits, err := src.search(ctx, query, n)
		if err != nil {
			failures = append(failures, src.name+" "+searchFailure(err))
			continue
		}
		if len(hits) == 0 {
			failures = append(failures, src.name+" 未解析到结果")
			continue
		}
		if strings.Contains(query, "最新") || strings.Contains(query, "近期") || strings.Contains(query, "近况") {
			sort.SliceStable(hits, func(i, j int) bool { return hits[i].Date > hits[j].Date })
		}
		if len(hits) > n {
			hits = hits[:n]
		}
		return hits, src.name, nil
	}
	if parent.Err() != nil {
		return nil, "", parent.Err()
	}
	if ctx.Err() != nil {
		failures = append(failures, "搜索总时限已到")
	}
	return nil, "", fmt.Errorf("搜索失败：%s。请说明未能核实，勿反复改词或抓搜索页；如有已知原文地址，可用 web_fetch 核实", strings.Join(failures, "；"))
}

// 聚合错误时去掉 HTTP 请求地址，避免回显自建 API 地址或重复整段查询。
func searchFailure(err error) string {
	var requestErr *url.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "请求超时"
	case errors.As(err, &requestErr):
		return "请求失败：" + truncateRunes(requestErr.Err.Error(), 120)
	default:
		return truncateRunes(err.Error(), 120)
	}
}

// 只对以中文主题开头的短查询做保守检查。忽略空格和高亮标签带来的断词，
// 不用年份、新闻等通用词判定命中。中英混合技术查询可能只有英文原文。
func relevantSearchHits(query string, hits []searchHit) []searchHit {
	var topic string
	for _, word := range strings.Fields(query) {
		if strings.HasPrefix(word, "site:") {
			continue
		}
		if strings.IndexFunc(word, func(r rune) bool { return unicode.Is(unicode.Latin, r) }) >= 0 {
			return hits
		}
		if topic == "" {
			word = strings.Trim(word, "\"'“”")
			switch word {
			case "新闻", "最新", "最新的", "最新消息", "近期", "近况":
				continue
			}
			topic = word
		}
	}
	for _, suffix := range []string{"最新消息", "最新新闻", "新闻", "近况", "近期"} {
		if strings.HasSuffix(topic, suffix) {
			topic = strings.TrimSuffix(strings.TrimSuffix(topic, suffix), "的")
			break
		}
	}
	r := []rune(topic)
	if len(r) < 2 || len(r) > 6 || strings.IndexFunc(topic, func(r rune) bool { return !unicode.Is(unicode.Han, r) }) >= 0 {
		return hits
	}
	// 较长的自然语言提问可能只有核心词出现在标题里。
	if len(r) >= 4 {
		for i := 0; i+1 < len(r); i++ {
			pair := string(r[i : i+2])
			for _, hit := range hits {
				if strings.Contains(hit.Title, pair) || strings.Contains(hit.Snippet, pair) {
					return hits
				}
			}
		}
		return nil
	}
	out := hits[:0]
	for _, hit := range hits {
		text := strings.ReplaceAll(hit.Title+"\n"+hit.Snippet, " ", "")
		if strings.Contains(text, topic) {
			out = append(out, hit)
		}
	}
	return out
}

// searchEngine 一家可回退的搜索来源。
type searchEngine struct {
	name  string
	build func(query string) string
	parse func(html string, limit int) []searchHit
}

var sogouSearch = searchEngine{
	name: "sogou",
	build: func(q string) string {
		return "https://www.sogou.com/web?query=" + url.QueryEscape(q)
	},
	parse: parseSogou,
}

var defaultSearchEngines = []searchEngine{
	{
		name: "duckduckgo",
		build: func(q string) string {
			return "https://html.duckduckgo.com/html/?q=" + url.QueryEscape(q)
		},
		parse: parseDDGHtml,
	},
	{
		name: "duckduckgo-lite",
		build: func(q string) string {
			return "https://lite.duckduckgo.com/lite/?q=" + url.QueryEscape(q)
		},
		parse: parseDDGLite,
	},
	{
		name: "bing",
		build: func(q string) string {
			return "https://www.bing.com/search?q=" + url.QueryEscape(q) + "&setlang=zh-CN"
		},
		parse: parseBing,
	},
}

var searchEngines = append([]searchEngine{sogouSearch}, defaultSearchEngines...)

func publicSearchEngines(q string) []searchEngine {
	if strings.IndexFunc(q, func(r rune) bool { return unicode.Is(unicode.Han, r) }) >= 0 {
		return searchEngines
	}
	return defaultSearchEngines
}

func (e searchEngine) search(parent context.Context, query string, _ int) ([]searchHit, error) {
	const timeout = webSearchPageTimeout
	reqCtx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	addr := e.build(query)
	u, err := url.Parse(addr)
	if err != nil {
		return nil, err
	}
	if err := checkPublicURLContext(reqCtx, u); err != nil {
		return nil, err
	}
	client := &http.Client{
		Timeout:   timeout,
		Transport: safeTransport(),
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("重定向超过 5 次")
			}
			return checkPublicURLContext(reqCtx, req.URL)
		},
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, addr, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 6.1; Win64; x64) Win7Harness/"+core.Version)
	req.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.5")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("返回 HTTP %s", resp.Status)
	}
	body, _, err := readLimited(resp.Body, webSearchBodyLimit)
	if err != nil {
		return nil, fmt.Errorf("读取失败: %v", err)
	}
	return e.parseResults(query, decodeFetchBody(body, charsetOf(resp.Header.Get("Content-Type"), body)))
}

// 只检查公开页面，已配置 API 的非空结果不会因启发式过滤而触发公网回退。
func (e searchEngine) parseResults(query, page string) ([]searchHit, error) {
	hits := e.parse(page, webSearchMax)
	if len(hits) == 0 {
		return nil, nil
	}
	if hits = relevantSearchHits(query, hits); len(hits) == 0 {
		return nil, fmt.Errorf("结果与中文关键词不符")
	}
	return hits, nil
}

var (
	reBingItem = regexp.MustCompile(`(?is)<li class="b_algo".*?</li>`)
	reBingLink = regexp.MustCompile(`(?is)<h2[^>]*>\s*<a[^>]+href="([^"]+)"[^>]*>(.*?)</a>`)
	reBingSnip = regexp.MustCompile(`(?is)<p[^>]*>(.*?)</p>`)
	reTagStrip = regexp.MustCompile(`(?s)<[^>]*>`)
)

// parseBing 解析 bing.com 结果页。
func parseBing(page string, limit int) []searchHit {
	items := reBingItem.FindAllString(page, limit)
	if len(items) == 0 {
		return nil
	}
	out := make([]searchHit, 0, len(items))
	for _, it := range items {
		lm := reBingLink.FindStringSubmatch(it)
		if lm == nil {
			continue
		}
		hit := searchHit{Title: normText(lm[2]), URL: cleanBingURL(htmlUnescape(strings.TrimSpace(lm[1])))}
		if hit.URL == "" || hit.Title == "" {
			continue
		}
		if sm := reBingSnip.FindStringSubmatch(it); sm != nil {
			hit.Snippet = normText(sm[1])
		}
		out = append(out, hit)
	}
	return out
}

// Bing /ck/a 链接的 u=a1... 是 URL-safe base64 编码的原文地址。
func cleanBingURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if (u.Hostname() == "www.bing.com" || u.Hostname() == "bing.com") && u.Path == "/ck/a" {
		v := u.Query().Get("u")
		if !strings.HasPrefix(v, "a1") {
			return ""
		}
		b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(v[2:], "="))
		if err != nil {
			return ""
		}
		raw = string(b)
	}
	return searchHTTPURL(raw)
}

// normText 去标签、解实体、压空白，得到一行可读文本。
func normText(s string) string {
	s = reTagStrip.ReplaceAllString(s, " ")
	s = htmlUnescape(s)
	return normalizeSpace(s)
}

// htmlUnescape 只处理搜索结果页会出现的少量实体，避免为它拉一整套解析。
func htmlUnescape(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	return decodeEntities(s)
}

// WebSearchEngines 返回可用引擎名，供 /help 与自检展示。
func WebSearchEngines() []string {
	out := make([]string, 0, len(searchEngines))
	for _, e := range searchEngines {
		out = append(out, e.name)
	}
	return out
}

// ParseSearchPageForTest 暴露解析入口给自检：按引擎名解析一段固定 HTML。
func ParseSearchPageForTest(engine, page string, limit int) []searchHit {
	for _, e := range searchEngines {
		if e.name == engine {
			if limit <= 0 {
				limit = webSearchDefault
			}
			return e.parse(page, limit)
		}
	}
	return nil
}
