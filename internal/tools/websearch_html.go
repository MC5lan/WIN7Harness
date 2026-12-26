package tools

import (
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// 结果页按标签流式读取，不建整页 DOM。属性顺序、单双引号、高亮标签
// 都由 tokenizer 处理，摘要只绑定到其前一条标题，避免空摘要导致错位。
func searchAttrs(z *html.Tokenizer) (class, href string) {
	for {
		key, val, more := z.TagAttr()
		switch string(key) {
		case "class":
			class = string(val)
		case "href":
			href = string(val)
		}
		if !more {
			return
		}
	}
}

func searchText(z *html.Tokenizer, tag string) string {
	var b strings.Builder
	depth := 1
	for depth > 0 {
		switch z.Next() {
		case html.ErrorToken:
			return ""
		case html.TextToken:
			b.Write(z.Text())
		case html.StartTagToken:
			if name, _ := z.TagName(); string(name) == tag {
				depth++
			}
		case html.EndTagToken:
			if name, _ := z.TagName(); string(name) == tag {
				depth--
			}
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func parseDDGHtml(page string, limit int) []searchHit {
	return parseDuckPage(page, limit, "result__a", "result__snippet")
}

func parseDDGLite(page string, limit int) []searchHit {
	return parseDuckPage(page, limit, "result-link", "result-snippet")
}

func parseDuckPage(page string, limit int, linkClass, snippetClass string) []searchHit {
	z := html.NewTokenizer(strings.NewReader(page))
	var out []searchHit
	var current *searchHit
	for {
		switch z.Next() {
		case html.ErrorToken:
			return out
		case html.StartTagToken:
			tag, _ := z.TagName()
			if string(tag) != "a" && string(tag) != "td" {
				continue
			}
			class, href := searchAttrs(z)
			for _, c := range strings.Fields(class) {
				if c == linkClass && string(tag) == "a" {
					if len(out) >= limit {
						return out
					}
					current = nil
					target, title := cleanDuckURL(href), searchText(z, "a")
					if target != "" && title != "" {
						out = append(out, searchHit{Title: title, URL: target})
						current = &out[len(out)-1]
					}
					break
				}
				if c == snippetClass && current != nil {
					current.Snippet = searchText(z, string(tag))
					current = nil
					break
				}
			}
		}
	}
}

func cleanDuckURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host == "duckduckgo.com" || strings.HasSuffix(host, ".duckduckgo.com") || (host == "" && u.Path == "/l/") {
		q := u.Query()
		if target := q.Get("uddg"); target != "" {
			return searchHTTPURL(target)
		}
		return searchHTTPURL(q.Get("u"))
	}
	return searchHTTPURL(raw)
}

func searchHTTPURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return raw
}

// 只读取标题及同一条结果的摘要和来源栏日期。优先给出能直接抓正文的链接。
func parseSogou(page string, limit int) []searchHit {
	z := html.NewTokenizer(strings.NewReader(page))
	var out []searchHit
	var current *searchHit
	inTitle, inCite := false, false
scan:
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		if tt != html.StartTagToken && tt != html.EndTagToken {
			continue
		}
		tag, _ := z.TagName()
		if tt == html.EndTagToken {
			switch string(tag) {
			case "h3":
				inTitle = false
			case "a":
				inCite = false
			}
			continue
		}
		switch string(tag) {
		case "h3":
			if len(out) >= webSearchMax {
				break scan
			}
			current = nil
			class, _ := searchAttrs(z)
			inTitle = strings.Contains(class, "vr-title")
		case "a":
			class, href := searchAttrs(z)
			if !inTitle {
				inCite = strings.Contains(class, "citeLink")
				continue
			}
			inTitle = false
			title := searchText(z, "a")
			if strings.HasPrefix(href, "/link?url=") {
				href = "https://www.sogou.com" + href
			}
			if target := searchHTTPURL(href); target != "" && title != "" {
				out = append(out, searchHit{Title: title, URL: target})
				current = &out[len(out)-1]
			}
		case "div":
			if current != nil && current.Snippet == "" {
				class, _ := searchAttrs(z)
				if strings.Contains(class, "space-txt") || strings.Contains(class, "card_normal_result__summary") {
					current.Snippet = searchText(z, "div")
				}
			}
		case "span":
			if current != nil && inCite {
				date := searchText(z, "span")
				if _, err := time.Parse("2006-01-02", date); err == nil {
					current.Date = date
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return !strings.HasPrefix(out[i].URL, sogouRedirectPrefix) && strings.HasPrefix(out[j].URL, sogouRedirectPrefix)
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

const sogouRedirectPrefix = "https://www.sogou.com/link?url="

var sogouRefresh = regexp.MustCompile(`(?i)<meta\s+http-equiv=["']refresh["']\s+content="0;\s*url='([^']+)'"`)

// 仅提示页面声明的地址，既不执行脚本，也不代替下一次 web_fetch 的 URL 校验。
func sogouRedirectTarget(u *url.URL, page string) string {
	if u.Hostname() != "www.sogou.com" || u.Path != "/link" {
		return ""
	}
	if m := sogouRefresh.FindStringSubmatch(page); m != nil {
		return searchHTTPURL(html.UnescapeString(m[1]))
	}
	return ""
}
