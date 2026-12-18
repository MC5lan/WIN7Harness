package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

// m4Methods 是 SPEC-049 点名实测的 M4 方法清单；创建探测页失败时整体标 not_probed。
var m4Methods = []string{
	"Network.enable",
	"Network.getResponseBody",
	"Network.emulateNetworkConditions",
	"Network.setBypassServiceWorker",
	"Fetch.enable",
	"Fetch.failRequest",
	"Fetch.continueRequest",
	"Fetch.fulfillRequest",
	"Fetch.continueWithAuth",
	"ServiceWorker.enable",
	"ServiceWorker.unregister",
}

var m4Events = []string{
	"Fetch.requestPaused",
	"Fetch.authRequired",
	"ServiceWorker.workerRegistrationUpdated",
}

// probeM4 在真实 Chromium 上实测 M4 网络域关键方法与事件可达性（SPEC-049 AC-1/AC-2）。
// pageURL 指向 fixture 站的 api.html；auth/sw 页面从同一 origin 推导。
// 探测只作用于本命令创建的临时 target，结束即关闭，不污染其他页面。
func (p *prober) probeM4(pageURL string) {
	origin := originOf(pageURL)

	var created struct {
		TargetID string `json:"targetId"`
	}
	if err := p.conn.Call(p.ctx, "Target.createTarget", map[string]interface{}{"url": "about:blank"}, &created); err != nil {
		p.m.Probes = append(p.m.Probes, Probe{Name: "m4.createTarget", OK: false, Error: err.Error()})
		p.markM4NotProbed("创建 M4 探测 target 失败: " + err.Error())
		return
	}
	targetID := created.TargetID
	defer func() {
		_ = p.conn.Call(context.Background(), "Target.closeTarget", map[string]interface{}{"targetId": targetID}, nil)
	}()

	ps, err := p.hub.attach(p.ctx, targetID)
	if err != nil {
		p.m.Probes = append(p.m.Probes, Probe{Name: "m4.attach", OK: false, Error: err.Error()})
		p.markM4NotProbed("附着 M4 探测会话失败: " + err.Error())
		return
	}
	defer func() { _ = ps.Close(context.Background()) }()

	c := newM4Collector()
	ps.setEventHandler(c.handle)

	p.probeM4Network(ps, c, pageURL)
	p.probeM4FetchRoute(ps, c, pageURL)
	p.probeM4FetchMock(ps, c, pageURL)
	p.probeM4Auth(ps, c, origin)
	p.probeM4ServiceWorker(ps, c, origin)
}

// markM4NotProbed 在探测无法进行时把全部 M4 方法/事件标为 not_probed，不静默留空。
func (p *prober) markM4NotProbed(reason string) {
	for _, m := range m4Methods {
		p.mark(m, statusNotProbed, reason)
	}
	for _, e := range m4Events {
		p.markEvent(e, statusNotProbed, reason)
	}
}

// markEvent 写入事件可达性结论（事件单列，不进域 method 计数）。
func (p *prober) markEvent(event, status, evidence string) {
	p.m.setEvent(event, status, evidence)
}

// originOf 取 URL 的 scheme://host:port 部分。
func originOf(rawURL string) string {
	i := strings.Index(rawURL, "://")
	if i <= 0 {
		return strings.TrimRight(rawURL, "/")
	}
	rest := rawURL[i+3:]
	if j := strings.IndexAny(rest, "/?#"); j >= 0 {
		return rawURL[:i+3+j]
	}
	return rawURL
}

// m4Navigate 导航探测页。注意：目标文档被 Fetch 拦截时 Page.navigate 会阻塞到放行为止，
// 拦截文档的场景必须用 m4EvalJS 导航（location.href），不能用本方法。
func (p *prober) m4Navigate(ps *pageSession, url string) error {
	ctx, cancel := context.WithTimeout(p.ctx, 15*time.Second)
	defer cancel()
	return ps.Call(ctx, "Page.navigate", map[string]interface{}{"url": url}, nil)
}

// m4Eval 在探测页执行同步表达式并返回 value（JSON 原文）。
func (p *prober) m4Eval(ps *pageSession, expr string, await bool) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
	defer cancel()
	var res struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *json.RawMessage `json:"exceptionDetails"`
	}
	err := ps.Call(ctx, "Runtime.evaluate", map[string]interface{}{
		"expression":    expr,
		"returnByValue": true,
		"awaitPromise":  await,
	}, &res)
	if err != nil {
		return nil, err
	}
	if res.ExceptionDetails != nil {
		return nil, fmt.Errorf("Runtime.evaluate 异常: %s", string(*res.ExceptionDetails))
	}
	return res.Result.Value, nil
}

// m4WaitEval 轮询表达式直到返回非空字符串值；超时返回最后观察值。
func (p *prober) m4WaitEval(ps *pageSession, expr string, timeout time.Duration) (string, error) {
	deadline := time.Now().Add(timeout)
	var last string
	for time.Now().Before(deadline) {
		val, err := p.m4Eval(ps, expr, false)
		if err != nil {
			last = "error: " + err.Error()
		} else {
			var s string
			_ = json.Unmarshal(val, &s)
			last = s
			if s != "" {
				return s, nil
			}
		}
		select {
		case <-p.ctx.Done():
			return last, p.ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	return last, fmt.Errorf("等待表达式结果超时（最后观察: %s）", last)
}

// probeM4Network 验证 Network.enable / getResponseBody / emulateNetworkConditions。
// Network 域在本 M4 探测全程保持开启（后续 Fetch 步骤也依赖事件断言）。
func (p *prober) probeM4Network(ps *pageSession, c *m4Collector, pageURL string) {
	from := c.mark()
	enableOK := p.step("m4.Network.enable", func(ctx context.Context) (string, error) {
		if err := ps.Call(ctx, "Network.enable", nil, nil); err != nil {
			p.mark("Network.enable", statusDeclaredOnly, err.Error())
			return "", err
		}
		if err := p.m4Navigate(ps, pageURL); err != nil {
			p.mark("Network.enable", statusPartial, "enable 被接受但导航失败: "+err.Error())
			return "", err
		}
		if _, ok := c.wait(ctx, from, "Network.requestWillBeSent", 10*time.Second, func(params json.RawMessage) bool {
			return strings.Contains(string(params), pageURL)
		}); !ok {
			p.mark("Network.enable", statusPartial, "enable 被接受，但 10 秒内未见主文档 requestWillBeSent")
			return "", fmt.Errorf("未见主文档 requestWillBeSent")
		}
		// 等子请求完成（CDP loadingFinished 与页面侧 __apiState 双信号）。
		pageDone := false
		waiter := time.Now()
		for time.Since(waiter) < 10*time.Second && !pageDone {
			if st, _ := p.m4Eval(ps, `window.__apiState === 'done' ? 'done' : ''`, false); string(st) == `"done"` {
				pageDone = true
				break
			}
			select {
			case <-ctx.Done():
				pageDone = false
			case <-time.After(200 * time.Millisecond):
			}
		}
		_ = c.waitCount(ctx, from, "Network.loadingFinished", 3, 2*time.Second)
		detail := fmt.Sprintf("enable 被接受；requestWillBeSent=%d（%s）、responseReceived=%d、loadingFinished=%d、loadingFailed=%d；页面 __apiState=%s",
			c.countSince(from, "Network.requestWillBeSent"),
			strings.Join(shortList(c.requestURLsSince(from)), ","),
			c.countSince(from, "Network.responseReceived"),
			c.countSince(from, "Network.loadingFinished"),
			c.countSince(from, "Network.loadingFailed"),
			map[bool]string{true: "done", false: "未完成"}[pageDone])
		p.mark("Network.enable", statusSupported, detail)
		return detail, nil
	})
	if !enableOK {
		p.mark("Network.getResponseBody", statusNotProbed, "Network.enable 探测失败，跳过")
		p.mark("Network.emulateNetworkConditions", statusNotProbed, "Network.enable 探测失败，跳过")
		return
	}

	p.step("m4.Network.getResponseBody", func(ctx context.Context) (string, error) {
		requestID := m4RequestIDForURL(c, from, "/sw.js")
		if requestID == "" {
			p.mark("Network.getResponseBody", statusNotProbed, "未捕获 /sw.js 的 responseReceived")
			return "", fmt.Errorf("未捕获 /sw.js 的 responseReceived")
		}
		// loadingFinished 或页面完成任一信号满足即尝试读取；-32602 时短暂重试。
		var res struct {
			Body   string `json:"body"`
			Base64 bool   `json:"base64Encoded"`
		}
		var lastErr error
		for i := 0; i < 5; i++ {
			if i > 0 {
				select {
				case <-ctx.Done():
				case <-time.After(500 * time.Millisecond):
				}
			}
			lastErr = ps.Call(ctx, "Network.getResponseBody", map[string]interface{}{"requestId": requestID}, &res)
			if lastErr == nil && res.Body != "" {
				break
			}
			if res.Body == "" && lastErr == nil {
				lastErr = fmt.Errorf("返回空 body")
			}
		}
		if lastErr == nil && res.Body != "" {
			detail := fmt.Sprintf("requestId=%s（/sw.js）返回 body=%d 字节 base64=%t", shortID(requestID), len(res.Body), res.Base64)
			p.mark("Network.getResponseBody", statusSupported, detail)
			return detail, nil
		}
		// 降级路径：109 对部分子资源不保留 Network 侧 body（No data found）；
		// 用 Fetch 响应阶段拦截 + Fetch.getResponseBody 复核，作为 SPEC-051 的降级依据。
		fetchDetail, fetchErr := p.m4BodyViaFetch(ps, c)
		if fetchErr == nil {
			detail := fmt.Sprintf("Network.getResponseBody 返回 %q；降级路径可用：Fetch(requestStage=Response) 拦截后 Fetch.getResponseBody 成功（%s）",
				errString(lastErr), fetchDetail)
			p.mark("Network.getResponseBody", statusPartial, detail)
			return detail, nil
		}
		p.mark("Network.getResponseBody", statusDeclaredOnly, "Network 与 Fetch 两条路径均失败: "+errString(lastErr)+"；Fetch 路径: "+fetchErr.Error())
		return "", fmt.Errorf("getResponseBody 两条路径均失败: %v / %v", lastErr, fetchErr)
	})

	p.step("m4.Network.emulateNetworkConditions", func(ctx context.Context) (string, error) {
		// 协议要求 latency/downloadThroughput/uploadThroughput 必填；无论后续成败都恢复 neutral。
		reset := func() {
			_ = ps.Call(context.Background(), "Network.emulateNetworkConditions", map[string]interface{}{
				"offline":            false,
				"latency":            0,
				"downloadThroughput": 10000000,
				"uploadThroughput":   10000000,
			}, nil)
		}
		defer reset()
		if err := ps.Call(ctx, "Network.emulateNetworkConditions", map[string]interface{}{
			"offline":            false,
			"latency":            100,
			"downloadThroughput": 512 * 1024,
			"uploadThroughput":   512 * 1024,
		}, nil); err != nil {
			p.mark("Network.emulateNetworkConditions", statusDeclaredOnly, err.Error())
			return "", err
		}
		if err := ps.Call(ctx, "Network.emulateNetworkConditions", map[string]interface{}{
			"offline":            true,
			"latency":            0,
			"downloadThroughput": 0,
			"uploadThroughput":   0,
		}, nil); err != nil {
			p.mark("Network.emulateNetworkConditions", statusPartial, "限速参数被接受；offline=true 失败: "+err.Error())
			return "", err
		}
		navFrom := c.mark()
		// 离线下文档请求被暂停，用 JS 导航避免 Page.navigate 阻塞。
		if _, err := p.m4Eval(ps, `location.href=`+jsString(pageURL+"?m4-offline=1")+`; 'nav'`, false); err != nil {
			return "", err
		}
		params, ok := c.wait(ctx, navFrom, "Network.loadingFailed", 12*time.Second, func(prm json.RawMessage) bool {
			return strings.Contains(string(prm), "ERR_INTERNET_DISCONNECTED") ||
				strings.Contains(string(prm), "ERR_NETWORK_ACCESS_DENIED") ||
				strings.Contains(string(prm), "ERR_NAME_NOT_RESOLVED")
		})
		if !ok {
			p.mark("Network.emulateNetworkConditions", statusPartial, "参数（含 offline=true）被接受，但未观察到离线导航失败")
			return "参数被接受；离线效果未确认", nil
		}
		var ev struct {
			ErrorText string `json:"errorText"`
		}
		_ = json.Unmarshal(params, &ev)
		detail := fmt.Sprintf("latency/download/upload 数值被接受；offline=true 导航失败 errorText=%s；已恢复 neutral",
			strings.TrimSpace(ev.ErrorText))
		p.mark("Network.emulateNetworkConditions", statusSupported, detail)
		return detail, nil
	})
}

// m4BodyViaFetch 用 Fetch 响应阶段拦截读取 /sw.js 的响应体（Network.getResponseBody 的降级路径）。
func (p *prober) m4BodyViaFetch(ps *pageSession, c *m4Collector) (string, error) {
	if err := ps.Call(p.ctx, "Fetch.enable", map[string]interface{}{
		"patterns": []map[string]interface{}{{"urlPattern": "*/sw.js*", "requestStage": "Response"}},
	}, nil); err != nil {
		return "", err
	}
	defer func() { _ = ps.Call(context.Background(), "Fetch.disable", nil, nil) }()
	from := c.mark()
	if _, err := p.m4Eval(ps, `location.href=location.pathname+'?m4-body='+Date.now(); 'nav'`, false); err != nil {
		return "", err
	}
	params, ok := c.wait(p.ctx, from, "Fetch.requestPaused", 12*time.Second, func(prm json.RawMessage) bool {
		return strings.Contains(string(prm), "/sw.js")
	})
	if !ok {
		return "", fmt.Errorf("未见 /sw.js 的响应阶段暂停")
	}
	var paused struct {
		RequestID string `json:"requestId"`
	}
	_ = json.Unmarshal(params, &paused)
	var res struct {
		Body   string `json:"body"`
		Base64 bool   `json:"base64Encoded"`
	}
	if err := ps.Call(p.ctx, "Fetch.getResponseBody", map[string]interface{}{"requestId": paused.RequestID}, &res); err != nil {
		_ = ps.Call(p.ctx, "Fetch.continueRequest", map[string]interface{}{"requestId": paused.RequestID}, nil)
		return "", err
	}
	if err := ps.Call(p.ctx, "Fetch.continueRequest", map[string]interface{}{"requestId": paused.RequestID}, nil); err != nil {
		return "", err
	}
	if res.Body == "" {
		return "", fmt.Errorf("Fetch.getResponseBody 返回空 body")
	}
	return fmt.Sprintf("body=%d 字节 base64=%t", len(res.Body), res.Base64), nil
}

// probeM4FetchRoute 验证 Fetch.enable(patterns) 的服务端过滤、Fetch.requestPaused 事件
// 与 Fetch.continueRequest 放行。这是 m4-plan §10-4（pattern 形态）的直接证据：
// 过滤生效则 SPEC-052 可依赖服务端过滤，否则需客户端过滤。
func (p *prober) probeM4FetchRoute(ps *pageSession, c *m4Collector, pageURL string) {
	p.step("m4.Fetch.enable(patterns)+continueRequest", func(ctx context.Context) (string, error) {
		if err := ps.Call(ctx, "Fetch.enable", map[string]interface{}{
			"patterns": []map[string]interface{}{{"urlPattern": "*/sw.js*", "requestStage": "Request"}},
		}, nil); err != nil {
			if st, _ := p.m.methodStatus("Fetch.enable"); st == statusSupported {
				p.mark("Fetch.enable", statusPartial, "基线 urlPattern=* 可用；patterns={*/sw.js*, requestStage:Request} 失败: "+err.Error())
			} else {
				p.mark("Fetch.enable", statusDeclaredOnly, err.Error())
			}
			return "", err
		}
		defer func() { _ = ps.Call(context.Background(), "Fetch.disable", nil, nil) }()
		from := c.mark()
		if err := p.m4Navigate(ps, pageURL); err != nil {
			p.markEvent("Fetch.requestPaused", statusNotProbed, "pattern 下导航失败: "+err.Error())
			return "", err
		}
		params, ok := c.wait(ctx, from, "Fetch.requestPaused", 12*time.Second, nil)
		if !ok {
			p.markEvent("Fetch.requestPaused", statusDeclaredOnly, "pattern */sw.js* 下 12 秒未收到事件")
			p.mark("Fetch.enable", statusPartial, "pattern 被接受但未触发 requestPaused")
			return "", fmt.Errorf("未收到 requestPaused")
		}
		var first struct {
			RequestID string `json:"requestId"`
			Request   struct {
				URL string `json:"url"`
			} `json:"request"`
		}
		_ = json.Unmarshal(params, &first)

		patternHonored := strings.Contains(first.Request.URL, "/sw.js")
		swRequestID := ""
		if patternHonored {
			swRequestID = first.RequestID
		} else {
			// pattern 未生效（或语义不同）：先放行首条（文档），再等 /sw.js 的暂停。
			if err := ps.Call(ctx, "Fetch.continueRequest", map[string]interface{}{"requestId": first.RequestID}, nil); err != nil {
				p.markEvent("Fetch.requestPaused", statusPartial, "事件可达但放行首条失败: "+err.Error())
				return "", err
			}
			swParams, ok := c.wait(ctx, from, "Fetch.requestPaused", 12*time.Second, func(prm json.RawMessage) bool {
				return strings.Contains(string(prm), "/sw.js")
			})
			if !ok {
				p.markEvent("Fetch.requestPaused", statusSupported, fmt.Sprintf("事件可达（首条=%s）", first.Request.URL))
				p.mark("Fetch.enable", statusPartial, "pattern 被接受但未按 urlPattern 过滤（首条暂停为文档）")
				return "", fmt.Errorf("未见 /sw.js 暂停")
			}
			var sw struct {
				RequestID string `json:"requestId"`
			}
			_ = json.Unmarshal(swParams, &sw)
			swRequestID = sw.RequestID
		}
		p.markEvent("Fetch.requestPaused", statusSupported, fmt.Sprintf("pattern */sw.js* 下事件可达（url=%s）", first.Request.URL))

		if err := ps.Call(ctx, "Fetch.continueRequest", map[string]interface{}{"requestId": swRequestID}, nil); err != nil {
			p.mark("Fetch.continueRequest", statusDeclaredOnly, err.Error())
			return "", err
		}
		// 双信号：CDP loadingFinished 或页面侧三个 fetch 全部 settle。
		finished := c.waitCount(ctx, from, "Network.loadingFinished", 1, 8*time.Second)
		pageDone := false
		if _, err := p.m4WaitEval(ps, `(window.__apiStatus||'').split(',').length === 3 && window.__apiState === 'done' ? 'done' : ''`, 8*time.Second); err == nil {
			pageDone = true
		}
		if !finished && !pageDone {
			p.mark("Fetch.continueRequest", statusPartial, "调用被接受但 CDP loadingFinished 与页面完成信号均未观察")
			return "", fmt.Errorf("continueRequest 后未见完成")
		}
		signal := "loadingFinished"
		if !finished {
			signal = "页面 __apiStatus"
		}
		detail := "patterns=[{urlPattern:*/sw.js*, requestStage:Request}] 下仅 /sw.js 触发 requestPaused（文档未暂停）→ 109 支持服务端 pattern 过滤"
		if !patternHonored {
			detail = "pattern 参数被接受但未按 urlPattern 过滤（文档同样暂停）→ SPEC-052 需客户端过滤兜底"
			p.mark("Fetch.enable", statusPartial, detail)
		} else {
			p.mark("Fetch.enable", statusSupported, detail+"；urlPattern=* 全量拦截已在基线验证")
		}
		p.mark("Fetch.continueRequest", statusSupported, fmt.Sprintf("requestId=%s 放行后请求完成（信号=%s）", shortID(swRequestID), signal))
		return detail, nil
	})
}

// probeM4FetchMock 验证 fulfillRequest（Mock 应答）与 failRequest（block）。
// 文档被拦截时 Page.navigate 会阻塞，导航一律用 location.href。
func (p *prober) probeM4FetchMock(ps *pageSession, c *m4Collector, pageURL string) {
	p.step("m4.Fetch.fulfillRequest", func(ctx context.Context) (string, error) {
		if err := ps.Call(ctx, "Fetch.enable", map[string]interface{}{
			"patterns": []map[string]interface{}{{"urlPattern": "*api.html*"}},
		}, nil); err != nil {
			p.mark("Fetch.fulfillRequest", statusNotProbed, "Fetch.enable(*api.html*) 失败: "+err.Error())
			return "", err
		}
		defer func() { _ = ps.Call(context.Background(), "Fetch.disable", nil, nil) }()
		from := c.mark()
		if _, err := p.m4Eval(ps, `location.href=`+jsString(pageURL+"?m4-mock="+time.Now().Format("150405"))+`; 'nav'`, false); err != nil {
			return "", err
		}
		params, ok := c.wait(ctx, from, "Fetch.requestPaused", 12*time.Second, nil)
		if !ok {
			p.mark("Fetch.fulfillRequest", statusNotProbed, "未收到文档 requestPaused")
			return "", fmt.Errorf("未收到 requestPaused")
		}
		var paused struct {
			RequestID string `json:"requestId"`
		}
		_ = json.Unmarshal(params, &paused)
		body := base64.StdEncoding.EncodeToString([]byte(`<h1 id="w7h-mock">mock-ok</h1>`))
		if err := ps.Call(ctx, "Fetch.fulfillRequest", map[string]interface{}{
			"requestId":       paused.RequestID,
			"responseCode":    200,
			"responseHeaders": []map[string]interface{}{{"name": "Content-Type", "value": "text/html; charset=utf-8"}},
			"body":            body,
		}, nil); err != nil {
			p.mark("Fetch.fulfillRequest", statusDeclaredOnly, err.Error())
			return "", err
		}
		marker, err := p.m4WaitEval(ps, `document.getElementById('w7h-mock') ? 'mock-ok' : ''`, 10*time.Second)
		if err != nil || marker != "mock-ok" {
			p.mark("Fetch.fulfillRequest", statusPartial, "调用被接受但页面未见 mock 内容: "+marker)
			return "", fmt.Errorf("fulfillRequest 后页面未见 #w7h-mock（%s）", marker)
		}
		detail := "文档请求被 fulfill(200, text/html, body) 应答，页面呈现 #w7h-mock"
		p.mark("Fetch.fulfillRequest", statusSupported, detail)
		return detail, nil
	})

	p.step("m4.Fetch.failRequest", func(ctx context.Context) (string, error) {
		if err := ps.Call(ctx, "Fetch.enable", map[string]interface{}{
			"patterns": []map[string]interface{}{{"urlPattern": "*api.html*"}},
		}, nil); err != nil {
			p.mark("Fetch.failRequest", statusNotProbed, "Fetch.enable(*api.html*) 失败: "+err.Error())
			return "", err
		}
		defer func() { _ = ps.Call(context.Background(), "Fetch.disable", nil, nil) }()
		from := c.mark()
		if _, err := p.m4Eval(ps, `location.href=`+jsString(pageURL+"?m4-block="+time.Now().Format("150405"))+`; 'nav'`, false); err != nil {
			return "", err
		}
		params, ok := c.wait(ctx, from, "Fetch.requestPaused", 12*time.Second, nil)
		if !ok {
			p.mark("Fetch.failRequest", statusNotProbed, "未收到文档 requestPaused")
			return "", fmt.Errorf("未收到 requestPaused")
		}
		var paused struct {
			RequestID string `json:"requestId"`
		}
		_ = json.Unmarshal(params, &paused)
		if err := ps.Call(ctx, "Fetch.failRequest", map[string]interface{}{
			"requestId":   paused.RequestID,
			"errorReason": "BlockedByClient",
		}, nil); err != nil {
			p.mark("Fetch.failRequest", statusDeclaredOnly, err.Error())
			return "", err
		}
		// 正向信号：Network.loadingFailed(BlockedByClient)。
		failParams, failOK := c.wait(ctx, from, "Network.loadingFailed", 10*time.Second, func(prm json.RawMessage) bool {
			return strings.Contains(string(prm), "BlockedByClient") || strings.Contains(string(prm), "ERR_BLOCKED_BY_CLIENT")
		})
		if !failOK {
			p.mark("Fetch.failRequest", statusPartial, "调用被接受但未见 loadingFailed(BlockedByClient)")
			return "", fmt.Errorf("failRequest 后未见 loadingFailed(BlockedByClient)")
		}
		var ev struct {
			ErrorText string `json:"errorText"`
		}
		_ = json.Unmarshal(failParams, &ev)
		detail := "BlockedByClient 生效：Network.loadingFailed errorText=" + strings.TrimSpace(ev.ErrorText)
		p.mark("Fetch.failRequest", statusSupported, detail)
		return detail, nil
	})
	// 恢复正常页面状态，供后续 auth/sw 探测使用。
	_ = p.m4Navigate(ps, "about:blank")
}

// probeM4Auth 验证 Fetch.authRequired 事件与 Fetch.continueWithAuth 两种应答形态：
// 先 Default（放行 401，凭据缓存风险最小），再 ProvideCredentials（自动登录）。
// 注意：Chrome 会把成功应答过的 Basic 凭据缓存在 profile 的认证缓存里（109 无对应清除命令）；
// 同一 profile 复跑 auth 探测时 401 不再触发挑战。需要干净的 authRequired 证据时
// 必须用全新 user-data-dir 启动引擎重跑——这也是 SPEC-053 的设计输入（凭据缓存语义）。
func (p *prober) probeM4Auth(ps *pageSession, c *m4Collector, origin string) {
	p.step("m4.Fetch.authRequired(Default)", func(ctx context.Context) (string, error) {
		// authRequired 只在 handleAuthRequests=true 时发出（协议 Fetch.enable 参数）。
		if err := ps.Call(ctx, "Fetch.enable", map[string]interface{}{
			"patterns":           []map[string]interface{}{{"urlPattern": "*/auth/check*"}},
			"handleAuthRequests": true,
		}, nil); err != nil {
			p.mark("Fetch.continueWithAuth", statusNotProbed, "Fetch.enable(*auth/check*) 失败: "+err.Error())
			return "", err
		}
		defer func() { _ = ps.Call(context.Background(), "Fetch.disable", nil, nil) }()
		if err := p.m4Navigate(ps, origin+"/auth.html"); err != nil {
			return "", err
		}
		if _, err := p.m4WaitEval(ps, `typeof window.__probeAuth === 'function' ? 'ready' : ''`, 10*time.Second); err != nil {
			return "", fmt.Errorf("auth.html 未就绪: %w", err)
		}
		from := c.mark()
		if _, err := p.m4Eval(ps, `window.__authXhrStatus=null; fetch('/auth/check').then(function(r){window.__authXhrStatus=r.status;}); 'started'`, false); err != nil {
			return "", err
		}
		// pattern 默认在 Request 阶段拦截：先放行 fetch 的 requestPaused，401 到达后才触发 authRequired。
		pauseParams, ok := c.wait(ctx, from, "Fetch.requestPaused", 12*time.Second, func(prm json.RawMessage) bool {
			return strings.Contains(string(prm), "/auth/check")
		})
		if !ok {
			p.mark("Fetch.continueWithAuth", statusNotProbed, "未见 /auth/check 的 requestPaused")
			return "", fmt.Errorf("未见 /auth/check 的 requestPaused")
		}
		var pause struct {
			RequestID string `json:"requestId"`
		}
		_ = json.Unmarshal(pauseParams, &pause)
		if err := ps.Call(ctx, "Fetch.continueRequest", map[string]interface{}{"requestId": pause.RequestID}, nil); err != nil {
			return "", err
		}
		params, ok := c.wait(ctx, from, "Fetch.authRequired", 12*time.Second, nil)
		if !ok {
			p.markEvent("Fetch.authRequired", statusDeclaredOnly, "*/auth/check* 同源 fetch 401 挑战 12 秒未收到事件")
			p.mark("Fetch.continueWithAuth", statusNotProbed, "未收到 authRequired")
			return "", fmt.Errorf("未收到 authRequired")
		}
		var auth struct {
			RequestID     string `json:"requestId"`
			AuthChallenge struct {
				Realm  string `json:"realm"`
				Source string `json:"source"`
			} `json:"authChallenge"`
		}
		_ = json.Unmarshal(params, &auth)
		p.markEvent("Fetch.authRequired", statusSupported, fmt.Sprintf("401 挑战事件可达（realm=%s source=%s）", auth.AuthChallenge.Realm, auth.AuthChallenge.Source))
		if err := ps.Call(ctx, "Fetch.continueWithAuth", map[string]interface{}{
			"requestId":             auth.RequestID,
			"authChallengeResponse": map[string]interface{}{"response": "Default"},
		}, nil); err != nil {
			p.mark("Fetch.continueWithAuth", statusDeclaredOnly, err.Error())
			return "", err
		}
		status, err := p.m4WaitEval(ps, `window.__authXhrStatus === 401 ? '401' : ''`, 10*time.Second)
		if err != nil || status != "401" {
			p.mark("Fetch.continueWithAuth", statusPartial, "Default 应答被接受但页面未观察到 401: "+status)
			return "", fmt.Errorf("Default 放行后未观察到 401（%s）", status)
		}
		detail := "authRequired 事件可达；continueWithAuth(Default) 放行 401，页面 __authXhrStatus=401"
		p.mark("Fetch.continueWithAuth", statusPartial, detail+"（ProvideCredentials 形态见下一探测）")
		return detail, nil
	})

	p.step("m4.Fetch.continueWithAuth(ProvideCredentials)", func(ctx context.Context) (string, error) {
		if err := ps.Call(ctx, "Fetch.enable", map[string]interface{}{
			"patterns":           []map[string]interface{}{{"urlPattern": "*auth/basic*"}},
			"handleAuthRequests": true,
		}, nil); err != nil {
			p.mark("Fetch.continueWithAuth", statusNotProbed, "Fetch.enable(*auth/basic*) 失败: "+err.Error())
			return "", err
		}
		defer func() { _ = ps.Call(context.Background(), "Fetch.disable", nil, nil) }()
		from := c.mark()
		// 文档请求会被拦截，必须用 JS 导航（Page.navigate 会阻塞）。
		if _, err := p.m4Eval(ps, `location.href=`+jsString(origin+"/auth/basic")+`; 'nav'`, false); err != nil {
			return "", err
		}
		params, ok := c.wait(ctx, from, "Fetch.requestPaused", 12*time.Second, nil)
		if !ok {
			p.mark("Fetch.continueWithAuth", statusPartial, "未收到文档 requestPaused，无法验证 ProvideCredentials")
			return "", fmt.Errorf("未收到 requestPaused")
		}
		var paused struct {
			RequestID string `json:"requestId"`
		}
		_ = json.Unmarshal(params, &paused)
		if err := ps.Call(ctx, "Fetch.continueRequest", map[string]interface{}{"requestId": paused.RequestID}, nil); err != nil {
			return "", err
		}
		authParams, ok := c.wait(ctx, from, "Fetch.authRequired", 12*time.Second, nil)
		if !ok {
			p.mark("Fetch.continueWithAuth", statusPartial, "放行文档请求后未收到 authRequired")
			return "", fmt.Errorf("未收到 authRequired")
		}
		var auth struct {
			RequestID string `json:"requestId"`
		}
		_ = json.Unmarshal(authParams, &auth)
		if err := ps.Call(ctx, "Fetch.continueWithAuth", map[string]interface{}{
			"requestId": auth.RequestID,
			"authChallengeResponse": map[string]interface{}{
				"response": "ProvideCredentials",
				"username": "user",
				"password": "pass",
			},
		}, nil); err != nil {
			p.mark("Fetch.continueWithAuth", statusDeclaredOnly, err.Error())
			return "", err
		}
		marker, err := p.m4WaitEval(ps, `document.getElementById('protected') ? 'ok' : (document.getElementById('need-auth') ? '401' : '')`, 12*time.Second)
		if err != nil || marker != "ok" {
			p.mark("Fetch.continueWithAuth", statusPartial, "ProvideCredentials 被接受但页面未进入受保护页: "+marker)
			return "", fmt.Errorf("凭据应答后页面未见 #protected（%s）", marker)
		}
		detail := "文档 401 → ProvideCredentials(user/pass) → 200 #protected；Default 放行 401 形态已另行验证"
		p.mark("Fetch.continueWithAuth", statusSupported, detail)
		return detail, nil
	})
}

// probeM4ServiceWorker 验证 ServiceWorker.enable / workerRegistrationUpdated 事件、
// Network.setBypassServiceWorker 与 ServiceWorker.unregister。
// 109 的参数名：unregister 用 scopeURL；workerRegistrationUpdated 的 scope 字段为 scopeURL。
func (p *prober) probeM4ServiceWorker(ps *pageSession, c *m4Collector, origin string) {
	var registered bool
	p.step("m4.ServiceWorker.enable", func(ctx context.Context) (string, error) {
		if err := ps.Call(ctx, "ServiceWorker.enable", nil, nil); err != nil {
			p.mark("ServiceWorker.enable", statusDeclaredOnly, err.Error())
			return "", err
		}
		if err := p.m4Navigate(ps, origin+"/sw.html"); err != nil {
			p.mark("ServiceWorker.enable", statusPartial, "enable 被接受但 sw.html 导航失败: "+err.Error())
			return "", err
		}
		if _, err := p.m4WaitEval(ps, `document.getElementById('sw-register') ? 'ready' : ''`, 10*time.Second); err != nil {
			return "", fmt.Errorf("sw.html 未就绪: %w", err)
		}
		from := c.mark()
		if _, err := p.m4Eval(ps, `document.getElementById('sw-register').click(); 'clicked'`, false); err != nil {
			return "", err
		}
		params, ok := c.wait(ctx, from, "ServiceWorker.workerRegistrationUpdated", 12*time.Second, func(prm json.RawMessage) bool {
			return strings.Contains(string(prm), `"isDeleted":false`) || strings.Contains(string(prm), origin)
		})
		if !ok {
			state, _ := p.m4Eval(ps, `String(window.__swState)`, false)
			var stateStr string
			_ = json.Unmarshal(state, &stateStr)
			p.markEvent("ServiceWorker.workerRegistrationUpdated", statusDeclaredOnly, "注册点击后 12 秒未收到事件（__swState="+stateStr+"）")
			p.mark("ServiceWorker.enable", statusPartial, "enable 被接受但未收到 workerRegistrationUpdated（__swState="+stateStr+"）")
			return "", fmt.Errorf("未收到 workerRegistrationUpdated（__swState=%s）", stateStr)
		}
		registered = true
		var ev struct {
			Registrations []struct {
				ScopeURL       string `json:"scopeURL"`
				RegistrationID string `json:"registrationId"`
			} `json:"registrations"`
		}
		_ = json.Unmarshal(params, &ev)
		scope := ""
		if len(ev.Registrations) > 0 {
			scope = ev.Registrations[0].ScopeURL
		}
		p.markEvent("ServiceWorker.workerRegistrationUpdated", statusSupported, "注册事件可达（scope="+scope+"）")
		p.mark("ServiceWorker.enable", statusSupported, "enable 被接受；sw.html 触发注册后收到 workerRegistrationUpdated")
		return "注册事件可达 scope=" + scope, nil
	})

	if registered {
		p.step("m4.Network.setBypassServiceWorker", func(ctx context.Context) (string, error) {
			if err := ps.Call(ctx, "Network.setBypassServiceWorker", map[string]interface{}{"bypass": true}, nil); err != nil {
				p.mark("Network.setBypassServiceWorker", statusDeclaredOnly, err.Error())
				return "", err
			}
			if err := ps.Call(ctx, "Network.setBypassServiceWorker", map[string]interface{}{"bypass": false}, nil); err != nil {
				p.mark("Network.setBypassServiceWorker", statusPartial, "bypass=true 被接受；恢复 false 失败: "+err.Error())
				return "", err
			}
			detail := "bypass true/false 均被接受；行为级效果（请求绕过 SW）由 SPEC-054 E2E 验证"
			p.mark("Network.setBypassServiceWorker", statusSupported, detail)
			return detail, nil
		})
	} else {
		p.mark("Network.setBypassServiceWorker", statusNotProbed, "SW 未注册，跳过（见 ServiceWorker.enable 证据）")
	}

	p.step("m4.ServiceWorker.unregister", func(ctx context.Context) (string, error) {
		// 109 的参数名是 scopeURL；若失败依次尝试历史形态并如实记录。
		forms := []struct {
			name   string
			params map[string]interface{}
		}{
			{"scopeURL", map[string]interface{}{"scopeURL": origin + "/"}},
			{"scopeOrigin", map[string]interface{}{"scopeOrigin": origin}},
			{"origin+scope", map[string]interface{}{"origin": origin, "scope": origin + "/"}},
		}
		usedForm := ""
		var callErr error
		for _, f := range forms {
			if err := ps.Call(ctx, "ServiceWorker.unregister", f.params, nil); err != nil {
				callErr = err
				continue
			}
			usedForm = f.name
			callErr = nil
			break
		}
		if callErr != nil {
			p.mark("ServiceWorker.unregister", statusDeclaredOnly, callErr.Error())
			return "", callErr
		}
		if !registered {
			detail := "unregister 被接受（参数形态 " + usedForm + "）；本环境无注册，效果验证归 SPEC-054"
			p.mark("ServiceWorker.unregister", statusSupported, detail)
			return detail, nil
		}
		countJSON, err := p.m4Eval(ps, `(function(){return navigator.serviceWorker.getRegistrations().then(function(rs){return rs.length;});})()`, true)
		if err != nil {
			p.mark("ServiceWorker.unregister", statusPartial, "调用被接受但 getRegistrations 回读失败: "+err.Error())
			return "", err
		}
		var count int
		_ = json.Unmarshal(countJSON, &count)
		// CDP unregister 异步生效，注册可能延迟消失；有界轮询最多 5 秒。
		deadline := time.Now().Add(5 * time.Second)
		for count != 0 && time.Now().Before(deadline) {
			select {
			case <-ctx.Done():
			case <-time.After(500 * time.Millisecond):
			}
			countJSON, err = p.m4Eval(ps, `(function(){return navigator.serviceWorker.getRegistrations().then(function(rs){return rs.length;});})()`, true)
			if err != nil {
				break
			}
			_ = json.Unmarshal(countJSON, &count)
		}
		if count != 0 {
			p.mark("ServiceWorker.unregister", statusPartial, fmt.Sprintf("调用被接受但注册未清空（5 秒后仍剩 %d 条）", count))
			return "", fmt.Errorf("unregister 后仍有 %d 条注册", count)
		}
		detail := fmt.Sprintf("unregister（%s）后 getRegistrations()=0，注册清空", usedForm)
		p.mark("ServiceWorker.unregister", statusSupported, detail)
		return detail, nil
	})

	_ = ps.Call(p.ctx, "ServiceWorker.disable", nil, nil)
}

// jsString 生成一个 JS 字符串字面量（本探测 URL 只含 ASCII，转义引号与反斜杠足够）。
func jsString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `'`, `\'`)
	return "'" + s + "'"
}

func errString(err error) string {
	if err == nil {
		return "空 body"
	}
	return err.Error()
}

func shortList(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if i := strings.LastIndex(s, "/"); i >= 0 && len(s)-i < 32 {
			s = s[i+1:]
		} else if len(s) > 24 {
			s = "…" + s[len(s)-24:]
		}
		out = append(out, s)
	}
	return out
}

// m4RequestIDForURL 从 responseReceived 事件里找 URL 含给定子串的 requestId。
func m4RequestIDForURL(c *m4Collector, from int, sub string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := from; i < len(c.events); i++ {
		if c.events[i].Method != "Network.responseReceived" {
			continue
		}
		if !strings.Contains(string(c.events[i].Params), sub) {
			continue
		}
		var ev struct {
			RequestID string `json:"requestId"`
		}
		if json.Unmarshal(c.events[i].Params, &ev) == nil && ev.RequestID != "" {
			return ev.RequestID
		}
	}
	return ""
}

// m4Collector 收集子会话事件，供 M4 探测断言事件可达性。
type m4Collector struct {
	mu     sync.Mutex
	events []m4Event
	notify chan struct{}
}

type m4Event struct {
	Method string
	Params json.RawMessage
}

func newM4Collector() *m4Collector {
	return &m4Collector{notify: make(chan struct{}, 1)}
}

func (c *m4Collector) handle(method string, params json.RawMessage) {
	c.mu.Lock()
	c.events = append(c.events, m4Event{Method: method, Params: append(json.RawMessage(nil), params...)})
	c.mu.Unlock()
	c.signal()
}

func (c *m4Collector) signal() {
	select {
	case c.notify <- struct{}{}:
	default:
	}
}

// mark 返回当前事件游标。
func (c *m4Collector) mark() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.events)
}

// find 自游标起找一条满足条件的事件。
// 注意：谓词在持有 c.mu 时执行，谓词内不得再调用任何加锁方法（会自锁）。
func (c *m4Collector) find(from int, method string, match func(json.RawMessage) bool) (json.RawMessage, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := from; i < len(c.events); i++ {
		if c.events[i].Method != method {
			continue
		}
		if match == nil || match(c.events[i].Params) {
			return c.events[i].Params, true
		}
	}
	return nil, false
}

// countSince 统计自游标以来某事件的出现次数。
func (c *m4Collector) countSince(from int, method string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for i := from; i < len(c.events); i++ {
		if c.events[i].Method == method {
			n++
		}
	}
	return n
}

// requestURLsSince 取自游标以来 requestWillBeSent 的 request.url 列表（锁外安全调用）。
func (c *m4Collector) requestURLsSince(from int) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, 0, 4)
	for i := from; i < len(c.events); i++ {
		if c.events[i].Method != "Network.requestWillBeSent" {
			continue
		}
		var ev struct {
			Request struct {
				URL string `json:"url"`
			} `json:"request"`
		}
		if json.Unmarshal(c.events[i].Params, &ev) == nil && ev.Request.URL != "" {
			out = append(out, ev.Request.URL)
		}
	}
	return out
}

// waitCount 等待某事件达到指定次数。与 wait(predicate) 的区别：
// 计数判断在锁外轮询，不会像谓词内调用 countSince 那样自锁。
func (c *m4Collector) waitCount(ctx context.Context, from int, method string, want int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if c.countSince(from, method) >= want {
			return true
		}
		remain := time.Until(deadline)
		if remain <= 0 {
			return c.countSince(from, method) >= want
		}
		select {
		case <-c.notify:
		case <-ctx.Done():
			return c.countSince(from, method) >= want
		case <-time.After(remain):
		}
	}
}

// wait 轮询等待一条满足条件的事件，直到超时或 ctx 结束。
func (c *m4Collector) wait(ctx context.Context, from int, method string, timeout time.Duration, match func(json.RawMessage) bool) (json.RawMessage, bool) {
	deadline := time.Now().Add(timeout)
	for {
		if params, ok := c.find(from, method, match); ok {
			return params, true
		}
		remain := time.Until(deadline)
		if remain <= 0 {
			return nil, false
		}
		select {
		case <-c.notify:
		case <-ctx.Done():
			return c.find(from, method, match)
		case <-time.After(remain):
		}
	}
}
