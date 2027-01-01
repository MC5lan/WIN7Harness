package tools

import (
	"context"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestToolSearchMultiwordWeb(t *testing.T) {
	r, err := runToolSearch(nil, map[string]interface{}{"query": "WEB 搜索 网页"})
	if err != nil || !strings.Contains(r.Output, "- web_search（") || !strings.Contains(r.Output, "- web_fetch（") {
		t.Fatalf("tool_search: %v %s", err, r.Output)
	}
}

func TestWebSearchDuckLiteMarkup(t *testing.T) {
	page := `<a href="https://example.com/a" class='result-link'>A</a>
	<a href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fexample.com%2Fb&amp;rut=x" class='result-link'>赵<b>本山</b></a>
	<td class='result-snippet'>B &amp; C</td>
	<a href="javascript:alert(1)" class='result-link'>bad</a>`
	got := parseDDGLite(page, 5)
	if len(got) != 2 || got[0].Snippet != "" || got[1].Title != "赵本山" ||
		got[1].URL != "https://example.com/b" || got[1].Snippet != "B & C" {
		t.Fatalf("lite: %+v", got)
	}
}

func TestWebSearchSogou(t *testing.T) {
	page := `<h3 class="vr-title ellipsis"><a href="/link?url=abc">赵<em><!--red_beg-->本山<!--red_end--></em>新消息</a></h3>
	<div class="fz-mid space-txt">摘要</div><a class="citeLinkClass"><span class="cite-date">2026-11-18</span></a>
	<h3 class="vr-title"><a href="https://example.com/a"><div>赵本山近况</div></a></h3>
	<div class="card_normal_result__summary_abc">其他内容</div><a class="cite-exp__citeLink_abc"><span>2026-07-14</span></a>
	<h3 class="vr-title"><a href="data:text/html,bad">bad</a></h3>`
	hits := parseSogou(page, 10)
	if len(hits) != 2 || hits[0].URL != "https://example.com/a" || hits[0].Snippet != "其他内容" ||
		hits[0].Date != "2026-07-14" || hits[1].URL != sogouRedirectPrefix+"abc" ||
		hits[1].Date != "2026-11-18" || hits[1].Title != "赵本山新消息" || hits[1].Snippet != "摘要" {
		t.Fatalf("sogou: %+v", hits)
	}
	latest, _, err := searchWithFallback(context.Background(), "赵本山 最新消息 2026", 1, []searchSource{
		{"sogou", func(_ context.Context, q string, _ int) ([]searchHit, error) {
			return sogouSearch.parseResults(q, page)
		}},
	})
	if err != nil || len(latest) != 1 || latest[0].Date != "2026-11-18" {
		t.Fatalf("latest: %+v %v", latest, err)
	}
}

func TestSogouStaticRedirect(t *testing.T) {
	u, _ := url.Parse(sogouRedirectPrefix + "abc")
	page := `<noscript><META http-equiv="refresh" content="0;URL='https://example.com/a?b=1&amp;c=2'"></noscript>`
	if got := sogouRedirectTarget(u, page); got != "https://example.com/a?b=1&c=2" {
		t.Fatal(got)
	}
	if got := sogouRedirectTarget(u, strings.Replace(page, "https:", "javascript:", 1)); got != "" {
		t.Fatal(got)
	}
	u.Host = "example.com"
	if got := sogouRedirectTarget(u, page); got != "" {
		t.Fatal(got)
	}
}

func TestWebSearchBingLink(t *testing.T) {
	wrap := func(target string) string {
		return "https://www.bing.com/ck/a?!&&u=a1" + base64.RawURLEncoding.EncodeToString([]byte(target))
	}
	const dest = "https://example.com/a?x=1&y=2"
	if got := cleanBingURL(wrap(dest)); got != dest {
		t.Fatal(got)
	}
	for _, bad := range []string{"javascript:alert(1)", wrap("data:text/html,bad"), "https://www.bing.com/ck/a?u=a1%%%"} {
		if got := cleanBingURL(bad); got != "" {
			t.Fatalf("unexpected URL %q", got)
		}
	}
}

func TestWebSearchFallback(t *testing.T) {
	const query = "赵本山 最新消息 2026 site:example.com"
	t.Setenv("WIN7HARNESS_SEARCH_PROVIDER", "html")
	if webSearchSources(query)[0].name != "sogou" || webSearchSources("Go 1.20")[0].name != "duckduckgo" {
		t.Fatal("unexpected provider order")
	}
	for _, e := range publicSearchEngines(query) {
		u, err := url.Parse(e.build(query))
		if err != nil || (u.Query().Get("q") != query && u.Query().Get("query") != query) {
			t.Fatalf("query lost: %s %v", e.name, u)
		}
	}
	bing := searchEngine{parse: parseBing}
	unrelated := `<li class="b_algo"><h2><a href="https://example.com/z">赵的字典解释</a></h2><p>最新消息 2026</p></li>`
	sources := []searchSource{
		{"blocked", func(ctx context.Context, _ string, _ int) ([]searchHit, error) {
			if end, ok := ctx.Deadline(); !ok || time.Until(end) > webSearchTimeout {
				t.Fatal("missing search deadline")
			}
			return nil, context.DeadlineExceeded
		}},
		{"bing", func(_ context.Context, q string, _ int) ([]searchHit, error) {
			return bing.parseResults(q, unrelated)
		}},
		{"ok", func(_ context.Context, q string, _ int) ([]searchHit, error) {
			return bing.parseResults(q, unrelated+strings.Replace(unrelated, "赵的字典解释", "赵<strong>本山</strong>近况", 1))
		}},
		{"unused", func(context.Context, string, int) ([]searchHit, error) {
			t.Fatal("continued after a good result")
			return nil, nil
		}},
	}
	for _, q := range []string{query, "赵本山 新闻 本山传媒 近期", "赵本山近况"} {
		got, name, err := searchWithFallback(context.Background(), q, 1, sources)
		if err != nil || name != "ok" || len(got) != 1 || !strings.Contains(got[0].Title, "本山") {
			t.Fatalf("%s: %s %+v %v", q, name, got, err)
		}
	}
	if _, _, err := searchWithFallback(context.Background(), query, 1, sources[:2]); err == nil ||
		!strings.Contains(err.Error(), "blocked") || !strings.Contains(err.Error(), "结果与中文关键词不符") {
		t.Fatalf("lost failure details: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := searchWithFallback(ctx, query, 1, sources[3:]); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
	if got, err := bing.parseResults("Go 1.20 兼容性", bingSample); err != nil || len(got) != 2 {
		t.Fatalf("mixed technical query: %+v %v", got, err)
	}
}

func TestWebSearchFailureHidesRequestURL(t *testing.T) {
	err := &url.Error{Op: "Get", URL: "https://example.com/private-token/search", Err: errors.New("network unavailable")}
	if got := searchFailure(err); strings.Contains(got, "private-token") || !strings.Contains(got, "network unavailable") {
		t.Fatal(got)
	}
}
