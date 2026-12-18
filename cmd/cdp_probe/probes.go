package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"win7harness/internal/browser"
)

// runProbes 依次执行基线/上下文/frames 探测，把结果写进矩阵。
// 返回值只用于提示（矩阵已生成时始终返回 0）。
func runProbes(ctx context.Context, opt options, m *Matrix) int {
	v, err := browser.DiscoverVersion(ctx, opt.base)
	if err != nil {
		m.Reachable = false
		m.Reason = "GET /json/version 失败: " + err.Error()
		m.Note = "未建立 browser 级会话；按下方获取方式启动引擎后重跑。"
		m.Probes = append(m.Probes, Probe{Name: "browser.version", OK: false, Error: err.Error()})
		return 0
	}
	m.Version = v.Browser
	if opt.engine == engineWebView2 {
		if strings.Contains(v.Browser, "109.") {
			m.Note = "获取方式：`go run ./cmd/win7harness --browser-host -port <port>` 或 `go run ./cmd/webview2probe -runtime <dir>`。"
		} else {
			m.Note = "本机 WebView2 为常青版（" + v.Browser + "），非 Fixed 109；本次经 `cmd/webview2probe -runtime <dir>` + `WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS=--remote-debugging-port=...` 采集，宿主模式 `go run ./cmd/win7harness --browser-host -port <port>` 等价；Fixed 109 用 `scripts/fetch_webview2.ps1` 获取后在 Win7 侧复测。"
		}
	} else if !strings.Contains(v.Browser, "109.") {
		m.Note = "注意：实测版本不是 109（" + v.Browser + "），结论只代表该构建。"
	}

	if proto, pv, err := fetchProtocol(ctx, opt.base); err != nil {
		m.Probes = append(m.Probes, Probe{Name: "browser.protocol", OK: false, Error: err.Error()})
	} else {
		m.Protocol = pv
		m.setDomains(buildDomains(proto))
		m.Probes = append(m.Probes, Probe{
			Name:   "browser.protocol",
			OK:     true,
			Detail: fmt.Sprintf("/json/protocol 声明 %d 个域", len(proto.Domains)),
		})
	}

	if strings.TrimSpace(v.WebSocketDebuggerURL) == "" {
		m.Reachable = false
		m.Reason = "/json/version 未返回 browser 级 webSocketDebuggerUrl（WebView2 host 可能只暴露 page 级）"
		if opt.engine == engineWebView2 {
			m.Note += " browser 级 webSocketDebuggerUrl 未暴露。"
		}
		return 0
	}

	conn, err := browser.DialCDP(ctx, v.WebSocketDebuggerURL)
	if err != nil {
		m.Reachable = false
		m.Reason = "连接 browser 级 WebSocket 失败: " + err.Error()
		return 0
	}
	defer conn.Close()
	m.Reachable = true
	if opt.engine == engineWebView2 {
		m.Note += "browser 级 webSocketDebuggerUrl 已暴露。"
	}

	p := &prober{ctx: ctx, conn: conn, hub: newSessionHub(conn), m: m}
	p.baseline()
	if opt.probe == modeContext || opt.probe == modeAll {
		p.probeBrowserContext()
	}
	if opt.probe == modeFrames || opt.probe == modeAll {
		if strings.TrimSpace(opt.url) == "" {
			m.Probes = append(m.Probes, Probe{Name: "frames", OK: false, Detail: "已跳过：缺少 -url"})
		} else {
			p.probeFrames(opt.url)
		}
	}
	if opt.probe == modeM4 || opt.probe == modeAll {
		if strings.TrimSpace(opt.url) == "" {
			m.Probes = append(m.Probes, Probe{Name: "m4", OK: false, Detail: "已跳过：缺少 -url"})
		} else {
			p.probeM4(opt.url)
		}
	}
	return 0
}

type prober struct {
	ctx  context.Context
	conn *browser.CDPConn
	hub  *sessionHub
	m    *Matrix
	// mainIsolated 记录基线是否已对主 frame 验证过 createIsolatedWorld。
	mainIsolated bool
	// lastErr 是最近一次 step 的错误；broken 非空表示子会话已不可用，后续步骤跳过。
	lastErr error
	broken  error
}

// step 记录一条探测（耗时 + 原始错误），返回是否成功。
func (p *prober) step(name string, fn func(context.Context) (string, error)) bool {
	start := time.Now()
	detail, err := fn(p.ctx)
	pr := Probe{Name: name, OK: err == nil, MS: time.Since(start).Milliseconds(), Detail: detail}
	if err != nil {
		pr.Error = err.Error()
	}
	p.m.Probes = append(p.m.Probes, pr)
	p.lastErr = err
	return err == nil
}

// stepPage 执行子会话探测；会话已坏（超时/断开）时置 broken，后续步骤不再发命令。
func (p *prober) stepPage(name, method string, fn func(context.Context) (string, error)) bool {
	if p.broken != nil {
		p.mark(method, statusNotProbed, "子会话失效，跳过: "+p.broken.Error())
		return false
	}
	ok := p.step(name, fn)
	if !ok && sessionBroken(p.lastErr) {
		p.broken = p.lastErr
	}
	return ok
}

// sessionBroken 判断错误是否意味着子会话已不可继续使用。
func sessionBroken(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, context.Canceled) ||
		errors.Is(err, errSessionClosed) ||
		errors.Is(err, errSessionDetached) ||
		errors.Is(err, errSessionBroken)
}

// mark 写入 method 结论。
func (p *prober) mark(method, status, evidence string) {
	p.m.setMethod(method, status, evidence)
}

// baseline 执行只读/可回滚的基线探测。
func (p *prober) baseline() {
	p.step("Browser.getVersion", func(ctx context.Context) (string, error) {
		var res struct {
			Browser         string `json:"Browser"`
			ProtocolVersion string `json:"ProtocolVersion"`
		}
		if err := p.conn.Call(ctx, "Browser.getVersion", map[string]interface{}{}, &res); err != nil {
			p.mark("Browser.getVersion", statusDeclaredOnly, err.Error())
			return "", err
		}
		detail := "Browser=" + res.Browser + " Protocol=" + res.ProtocolVersion
		p.mark("Browser.getVersion", statusSupported, detail)
		return detail, nil
	})

	p.step("Target.getTargets", func(ctx context.Context) (string, error) {
		var res struct {
			TargetInfos []struct {
				TargetID string `json:"targetId"`
				Type     string `json:"type"`
			} `json:"targetInfos"`
		}
		if err := p.conn.Call(ctx, "Target.getTargets", map[string]interface{}{}, &res); err != nil {
			p.mark("Target.getTargets", statusDeclaredOnly, err.Error())
			return "", err
		}
		detail := fmt.Sprintf("targetInfos=%d", len(res.TargetInfos))
		p.mark("Target.getTargets", statusSupported, detail)
		return detail, nil
	})

	var pageTargetID string
	createOK := p.step("Target.createTarget", func(ctx context.Context) (string, error) {
		var res struct {
			TargetID string `json:"targetId"`
		}
		if err := p.conn.Call(ctx, "Target.createTarget", map[string]interface{}{"url": "about:blank"}, &res); err != nil {
			p.mark("Target.createTarget", statusDeclaredOnly, err.Error())
			return "", err
		}
		pageTargetID = res.TargetID
		detail := "targetId=" + shortID(res.TargetID) + "（about:blank）"
		p.mark("Target.createTarget", statusSupported, detail)
		return detail, nil
	})
	if !createOK {
		p.mark("Target.attachToTarget", statusNotProbed, "createTarget 失败，未继续")
		p.mark("Target.setAutoAttach", statusNotProbed, "createTarget 失败，未继续")
		for _, m := range []string{
			"Page.createIsolatedWorld", "DOM.getDocument", "DOM.performSearch", "Page.printToPDF",
			"Page.setInterceptFileChooserDialog", "DOM.setFileInputFiles",
			"Page.getLayoutMetrics", "Page.captureScreenshot",
			"Browser.setDownloadBehavior", "Page.setDownloadBehavior", "Fetch.enable",
			"Network.getAllCookies", "Page.startScreencast",
			"Runtime.evaluate", "Input.dispatchKeyEvent", "Emulation.setDeviceMetricsOverride",
			"Storage.getCookies", "Security.enable",
		} {
			p.mark(m, statusNotProbed, "缺少可用 page target")
		}
		return
	}

	p.step("Target.attachToTarget(flatten=true)", func(ctx context.Context) (string, error) {
		var res struct {
			SessionID string `json:"sessionId"`
		}
		if err := p.conn.Call(ctx, "Target.attachToTarget", map[string]interface{}{
			"targetId": pageTargetID,
			"flatten":  true,
		}, &res); err != nil {
			p.mark("Target.attachToTarget", statusDeclaredOnly, err.Error())
			return "", err
		}
		_ = p.conn.Call(ctx, "Target.detachFromTarget", map[string]interface{}{"sessionId": res.SessionID}, nil)
		detail := "flatten=true 返回 sessionId=" + shortID(res.SessionID)
		p.mark("Target.attachToTarget", statusSupported, detail+"；随后 detachFromTarget")
		return detail, nil
	})

	p.step("Target.setAutoAttach(flatten=true)", func(ctx context.Context) (string, error) {
		from := p.hub.since()
		err := p.conn.Call(ctx, "Target.setAutoAttach", map[string]interface{}{
			"autoAttach":             true,
			"waitForDebuggerOnStart": false,
			"flatten":                true,
		}, nil)
		if err != nil {
			p.mark("Target.setAutoAttach", statusDeclaredOnly, err.Error())
			return "", err
		}
		// 关闭也必须带 flatten=true：browser 级 auto-attach 在 109/Chromium 系谱上
		// 只接受 flatten=true，flatten=false 会返回 -32602 且 auto-attach 仍然开着。
		closeErr := p.conn.Call(ctx, "Target.setAutoAttach", map[string]interface{}{
			"autoAttach":             false,
			"waitForDebuggerOnStart": false,
			"flatten":                true,
		}, nil)
		// autoAttach 会自动建立子会话；显式 detach，避免影响后续 flatten=false 转发。
		for _, ev := range p.hub.eventsSince(from) {
			_ = p.conn.Call(ctx, "Target.detachFromTarget", map[string]interface{}{"sessionId": ev.SessionID}, nil)
		}
		detail := "autoAttach=true/flatten=true 被接受；随后以 flatten=true 关闭并 detach 自动会话"
		if closeErr != nil {
			detail = "autoAttach=true/flatten=true 被接受；以 flatten=true 关闭失败: " + closeErr.Error()
			p.m.Probes = append(p.m.Probes, Probe{Name: "Target.setAutoAttach(disable)", OK: false, Error: closeErr.Error()})
			p.mark("Target.setAutoAttach", statusPartial, detail)
			return detail, nil
		}
		p.mark("Target.setAutoAttach", statusSupported, detail)
		return detail, nil
	})

	p.step("Browser.setDownloadBehavior", func(ctx context.Context) (string, error) {
		dir, dirErr := os.MkdirTemp("", "w7h-cdp-probe-download-*")
		if dirErr != nil {
			p.mark("Browser.setDownloadBehavior", statusDeclaredOnly, "创建临时下载目录失败: "+dirErr.Error())
			return "", dirErr
		}
		defer os.RemoveAll(dir)
		callErr := p.conn.Call(ctx, "Browser.setDownloadBehavior", map[string]interface{}{
			"behavior":      "allowAndName",
			"downloadPath":  dir,
			"eventsEnabled": true,
		}, nil)
		restoreErr := p.conn.Call(ctx, "Browser.setDownloadBehavior", map[string]interface{}{
			"behavior":      "default",
			"eventsEnabled": false,
		}, nil)
		if callErr != nil {
			p.mark("Browser.setDownloadBehavior", statusDeclaredOnly, "allowAndName/eventsEnabled=true 失败: "+callErr.Error())
			return "", callErr
		}
		if restoreErr != nil {
			detail := "allowAndName + 临时 downloadPath + eventsEnabled=true 被接受；恢复 default 失败: " + restoreErr.Error()
			p.mark("Browser.setDownloadBehavior", statusPartial, detail)
			return "", restoreErr
		}
		detail := "allowAndName + 临时 downloadPath + eventsEnabled=true 被接受；随后恢复 default/eventsEnabled=false"
		p.mark("Browser.setDownloadBehavior", statusSupported, detail)
		return detail, nil
	})

	ps, err := p.hub.attach(p.ctx, pageTargetID)
	if err != nil {
		p.m.Probes = append(p.m.Probes, Probe{Name: "page.attach(flatten=false)", OK: false, Error: err.Error()})
		p.mark("Page.createIsolatedWorld", statusDeclaredOnly, "无法附着 page 会话: "+err.Error())
		return
	}
	p.m.Probes = append(p.m.Probes, Probe{Name: "page.attach(flatten=false)", OK: true, Detail: "sessionId=" + shortID(ps.SessionID)})
	defer func() { _ = ps.Close(p.ctx) }()

	frameID, frameErr := p.frameID(ps)
	p.stepPage("Page.createIsolatedWorld", "Page.createIsolatedWorld", func(ctx context.Context) (string, error) {
		if frameErr != nil {
			return "", fmt.Errorf("取主 frameId 失败: %w", frameErr)
		}
		if frameID == "" {
			return "", fmt.Errorf("未取到主 frameId")
		}
		var res struct {
			ExecutionContextID int `json:"executionContextId"`
		}
		err := ps.Call(ctx, "Page.createIsolatedWorld", map[string]interface{}{
			"frameId":             frameID,
			"worldName":           "w7h-probe",
			"grantUniveralAccess": false,
		}, &res)
		if err != nil {
			p.mark("Page.createIsolatedWorld", statusDeclaredOnly, err.Error())
			return "", err
		}
		detail := fmt.Sprintf("frameId=%s executionContextId=%d", shortID(frameID), res.ExecutionContextID)
		p.mark("Page.createIsolatedWorld", statusSupported, detail)
		p.mainIsolated = true
		return detail, nil
	})

	p.stepPage("DOM.getDocument(pierce=true)", "DOM.getDocument", func(ctx context.Context) (string, error) {
		var res struct {
			Root struct {
				NodeName       string            `json:"nodeName"`
				ChildNodeCount int               `json:"childNodeCount"`
				ShadowRoots    []json.RawMessage `json:"shadowRoots"`
			} `json:"root"`
		}
		err := ps.Call(ctx, "DOM.getDocument", map[string]interface{}{
			"depth":  -1,
			"pierce": true,
		}, &res)
		if err != nil {
			p.mark("DOM.getDocument", statusDeclaredOnly, err.Error())
			return "", err
		}
		detail := fmt.Sprintf("pierce=true 返回 root=%s childNodeCount=%d shadowRoots=%d", res.Root.NodeName, res.Root.ChildNodeCount, len(res.Root.ShadowRoots))
		p.mark("DOM.getDocument", statusSupported, detail)
		return detail, nil
	})

	p.stepPage("DOM.performSearch", "DOM.performSearch", func(ctx context.Context) (string, error) {
		_ = ps.Call(ctx, "DOM.enable", nil, nil)
		var res struct {
			SearchID    string `json:"searchId"`
			ResultCount int    `json:"resultCount"`
		}
		err := ps.Call(ctx, "DOM.performSearch", map[string]interface{}{"query": "body", "includeUserAgentShadowDOM": false}, &res)
		if err != nil {
			p.mark("DOM.performSearch", statusDeclaredOnly, err.Error())
			return "", err
		}
		_ = ps.Call(ctx, "DOM.discardSearchResults", map[string]interface{}{"searchId": res.SearchID}, nil)
		detail := fmt.Sprintf("query=body resultCount=%d", res.ResultCount)
		p.mark("DOM.performSearch", statusSupported, detail)
		return detail, nil
	})

	var pdfOK bool
	p.stepPage("Page.printToPDF", "Page.printToPDF", func(ctx context.Context) (string, error) {
		var res struct {
			Data string `json:"data"`
		}
		err := ps.Call(ctx, "Page.printToPDF", map[string]interface{}{}, &res)
		if err != nil {
			p.mark("Page.printToPDF", statusDeclaredOnly, err.Error())
			return "", err
		}
		pdfOK = true
		detail := fmt.Sprintf("默认参数返回 base64 PDF %d 字节", len(res.Data))
		p.mark("Page.printToPDF", statusSupported, detail)
		return detail, nil
	})
	p.stepPage("Page.printToPDF(transferMode=ReturnAsStream)", "Page.printToPDF", func(ctx context.Context) (string, error) {
		var res struct {
			Stream string `json:"stream"`
		}
		err := ps.Call(ctx, "Page.printToPDF", map[string]interface{}{"transferMode": "ReturnAsStream"}, &res)
		if err != nil {
			if pdfOK {
				p.mark("Page.printToPDF", statusPartial, "默认参数可用；transferMode=ReturnAsStream 失败: "+err.Error())
			}
			return "", err
		}
		if res.Stream != "" {
			_ = ps.Call(ctx, "IO.close", map[string]interface{}{"handle": res.Stream}, nil)
		}
		detail := "transferMode=ReturnAsStream 被接受，stream=" + shortID(res.Stream)
		if pdfOK {
			p.mark("Page.printToPDF", statusSupported, "默认参数与 transferMode=ReturnAsStream 均可用")
		}
		return detail, nil
	})

	p.stepPage("Page.setDownloadBehavior", "Page.setDownloadBehavior", func(ctx context.Context) (string, error) {
		dir, dirErr := os.MkdirTemp("", "w7h-cdp-probe-page-download-*")
		if dirErr != nil {
			p.mark("Page.setDownloadBehavior", statusDeclaredOnly, "创建临时下载目录失败: "+dirErr.Error())
			return "", dirErr
		}
		defer os.RemoveAll(dir)
		callErr := ps.Call(ctx, "Page.setDownloadBehavior", map[string]interface{}{
			"behavior":     "allow",
			"downloadPath": dir,
		}, nil)
		restoreErr := ps.Call(ctx, "Page.setDownloadBehavior", map[string]interface{}{"behavior": "default"}, nil)
		if callErr != nil {
			p.mark("Page.setDownloadBehavior", statusDeclaredOnly, "behavior=allow 失败: "+callErr.Error())
			return "", callErr
		}
		if restoreErr != nil {
			detail := "behavior=allow + 临时 downloadPath 被接受；恢复 default 失败: " + restoreErr.Error()
			p.mark("Page.setDownloadBehavior", statusPartial, detail)
			return "", restoreErr
		}
		detail := "behavior=allow + 临时 downloadPath 被接受；随后恢复 default（deprecated API）"
		p.mark("Page.setDownloadBehavior", statusSupported, detail)
		return detail, nil
	})

	p.stepPage("Network.getAllCookies", "Network.getAllCookies", func(ctx context.Context) (string, error) {
		var res struct {
			Cookies []json.RawMessage `json:"cookies"`
		}
		err := ps.Call(ctx, "Network.getAllCookies", nil, &res)
		if err != nil {
			p.mark("Network.getAllCookies", statusDeclaredOnly, err.Error())
			return "", err
		}
		detail := fmt.Sprintf("cookies=%d", len(res.Cookies))
		p.mark("Network.getAllCookies", statusSupported, detail)
		return detail, nil
	})

	p.stepPage("Runtime.evaluate", "Runtime.evaluate", func(ctx context.Context) (string, error) {
		var res struct {
			Result struct {
				Value json.RawMessage `json:"value"`
			} `json:"result"`
		}
		err := ps.Call(ctx, "Runtime.evaluate", map[string]interface{}{
			"expression":    "1+1",
			"returnByValue": true,
		}, &res)
		if err != nil {
			p.mark("Runtime.evaluate", statusDeclaredOnly, err.Error())
			return "", err
		}
		detail := "expression=1+1 → " + string(res.Result.Value)
		p.mark("Runtime.evaluate", statusSupported, detail)
		return detail, nil
	})

	p.stepPage("Input.dispatchKeyEvent", "Input.dispatchKeyEvent", func(ctx context.Context) (string, error) {
		err := ps.Call(ctx, "Input.dispatchKeyEvent", map[string]interface{}{
			"type":                  "keyUp",
			"key":                   "Shift",
			"windowsVirtualKeyCode": 16,
			"nativeVirtualKeyCode":  16,
		}, nil)
		if err != nil {
			p.mark("Input.dispatchKeyEvent", statusDeclaredOnly, err.Error())
			return "", err
		}
		detail := "keyUp(Shift) 被接受"
		p.mark("Input.dispatchKeyEvent", statusSupported, detail)
		return detail, nil
	})

	p.stepPage("Emulation.setDeviceMetricsOverride", "Emulation.setDeviceMetricsOverride", func(ctx context.Context) (string, error) {
		err := ps.Call(ctx, "Emulation.setDeviceMetricsOverride", map[string]interface{}{
			"width":             800,
			"height":            600,
			"deviceScaleFactor": 1,
			"mobile":            false,
		}, nil)
		if err == nil {
			_ = ps.Call(ctx, "Emulation.clearDeviceMetricsOverride", nil, nil)
		}
		if err != nil {
			p.mark("Emulation.setDeviceMetricsOverride", statusDeclaredOnly, err.Error())
			return "", err
		}
		detail := "800x600/DPR1 被接受，随后 clearDeviceMetricsOverride"
		p.mark("Emulation.setDeviceMetricsOverride", statusSupported, detail)
		return detail, nil
	})

	p.stepPage("Storage.getCookies", "Storage.getCookies", func(ctx context.Context) (string, error) {
		var res struct {
			Cookies []json.RawMessage `json:"cookies"`
		}
		err := ps.Call(ctx, "Storage.getCookies", nil, &res)
		if err != nil {
			p.mark("Storage.getCookies", statusDeclaredOnly, err.Error())
			return "", err
		}
		detail := fmt.Sprintf("cookies=%d", len(res.Cookies))
		p.mark("Storage.getCookies", statusSupported, detail)
		return detail, nil
	})

	p.stepPage("Security.enable", "Security.enable", func(ctx context.Context) (string, error) {
		err := ps.Call(ctx, "Security.enable", nil, nil)
		if err == nil {
			_ = ps.Call(ctx, "Security.disable", nil, nil)
		}
		if err != nil {
			p.mark("Security.enable", statusDeclaredOnly, err.Error())
			return "", err
		}
		detail := "Security.enable 被接受，随后 disable"
		p.mark("Security.enable", statusSupported, detail)
		return detail, nil
	})

	p.stepPage("Page.startScreencast", "Page.startScreencast", func(ctx context.Context) (string, error) {
		err := ps.Call(ctx, "Page.startScreencast", map[string]interface{}{
			"format":    "jpeg",
			"quality":   40,
			"maxWidth":  320,
			"maxHeight": 200,
		}, nil)
		if err == nil {
			_ = ps.Call(ctx, "Page.stopScreencast", nil, nil)
		}
		if err != nil {
			p.mark("Page.startScreencast", statusDeclaredOnly, err.Error())
			return "", err
		}
		detail := "startScreencast(jpeg) 被接受，随后 stopScreencast"
		p.mark("Page.startScreencast", statusSupported, detail)
		return detail, nil
	})

	p.stepPage("Fetch.enable", "Fetch.enable", func(ctx context.Context) (string, error) {
		err := ps.Call(ctx, "Fetch.enable", map[string]interface{}{
			"patterns": []map[string]interface{}{{"urlPattern": "*"}},
		}, nil)
		if err == nil {
			_ = ps.Call(ctx, "Fetch.disable", nil, nil)
		}
		if err != nil {
			p.mark("Fetch.enable", statusDeclaredOnly, err.Error())
			return "", err
		}
		detail := "Fetch.enable(urlPattern=*) 被接受，随后 Fetch.disable"
		p.mark("Fetch.enable", statusSupported, detail)
		return detail, nil
	})

	p.probeM3Upload(ps)
	p.probeM3Screenshot(ps)

	_ = p.conn.Call(p.ctx, "Target.closeTarget", map[string]interface{}{"targetId": pageTargetID}, nil)
}

// probeM3Upload 验证 M3 上传所需方法：文件选择器拦截开关与 DOM.setFileInputFiles。
// 只操作探测用的 about:blank 临时页与临时文件，不触发页面导航或文件选择器事件。
func (p *prober) probeM3Upload(ps *pageSession) {
	p.stepPage("Page.setInterceptFileChooserDialog", "Page.setInterceptFileChooserDialog", func(ctx context.Context) (string, error) {
		if err := ps.Call(ctx, "Page.setInterceptFileChooserDialog", map[string]interface{}{"enabled": true}, nil); err != nil {
			p.mark("Page.setInterceptFileChooserDialog", statusDeclaredOnly, err.Error())
			return "", err
		}
		if err := ps.Call(ctx, "Page.setInterceptFileChooserDialog", map[string]interface{}{"enabled": false}, nil); err != nil {
			detail := "enabled=true 被接受；恢复 enabled=false 失败: " + err.Error()
			p.mark("Page.setInterceptFileChooserDialog", statusPartial, detail)
			return "", err
		}
		detail := "enabled=true 被接受；随后恢复 enabled=false"
		p.mark("Page.setInterceptFileChooserDialog", statusSupported, detail)
		return detail, nil
	})

	p.stepPage("DOM.setFileInputFiles", "DOM.setFileInputFiles", func(ctx context.Context) (string, error) {
		tmp, tmpErr := os.CreateTemp("", "w7h-cdp-probe-upload-*.txt")
		if tmpErr != nil {
			p.mark("DOM.setFileInputFiles", statusDeclaredOnly, "创建临时上传文件失败: "+tmpErr.Error())
			return "", tmpErr
		}
		tmpPath := tmp.Name()
		defer os.Remove(tmpPath)
		if _, err := tmp.WriteString("cdp-probe"); err != nil {
			_ = tmp.Close()
			p.mark("DOM.setFileInputFiles", statusDeclaredOnly, "写入临时上传文件失败: "+err.Error())
			return "", err
		}
		if err := tmp.Close(); err != nil {
			p.mark("DOM.setFileInputFiles", statusDeclaredOnly, "关闭临时上传文件失败: "+err.Error())
			return "", err
		}

		var created struct {
			Result struct {
				ObjectID string          `json:"objectId"`
				Value    json.RawMessage `json:"value"`
			} `json:"result"`
			ExceptionDetails *json.RawMessage `json:"exceptionDetails"`
		}
		createExpr := `(()=>{const i=document.createElement('input');i.type='file';i.id='__w7h_cdp_probe_file';i.multiple=true;(document.body||document.documentElement).appendChild(i);return i;})()`
		if err := ps.Call(ctx, "Runtime.evaluate", map[string]interface{}{
			"expression": createExpr, "returnByValue": false,
		}, &created); err != nil {
			p.mark("DOM.setFileInputFiles", statusDeclaredOnly, "创建临时文件 input 失败: "+err.Error())
			return "", err
		}
		objectID := created.Result.ObjectID
		if objectID == "" || created.ExceptionDetails != nil {
			err := fmt.Errorf("Runtime.evaluate 未返回临时文件 input 的 objectId")
			p.mark("DOM.setFileInputFiles", statusDeclaredOnly, err.Error())
			return "", err
		}
		defer func() {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = ps.Call(cleanupCtx, "Runtime.evaluate", map[string]interface{}{
				"expression":    `(()=>{const e=document.getElementById('__w7h_cdp_probe_file');if(e)e.remove();})()`,
				"returnByValue": true,
			}, nil)
			_ = ps.Call(cleanupCtx, "Runtime.releaseObject", map[string]interface{}{"objectId": objectID}, nil)
		}()

		if err := ps.Call(ctx, "DOM.setFileInputFiles", map[string]interface{}{
			"files":    []string{tmpPath},
			"objectId": objectID,
		}, nil); err != nil {
			p.mark("DOM.setFileInputFiles", statusDeclaredOnly, err.Error())
			return "", err
		}
		var countRes struct {
			Result struct {
				Value json.RawMessage `json:"value"`
			} `json:"result"`
		}
		if err := ps.Call(ctx, "Runtime.evaluate", map[string]interface{}{
			"expression":    "document.getElementById('__w7h_cdp_probe_file').files.length",
			"returnByValue": true,
		}, &countRes); err != nil {
			p.mark("DOM.setFileInputFiles", statusPartial, "files.length 回读失败: "+err.Error())
			return "", err
		}
		var count int
		_ = json.Unmarshal(countRes.Result.Value, &count)
		if count != 1 {
			err := fmt.Errorf("DOM.setFileInputFiles 后 files.length=%d，期望 1", count)
			p.mark("DOM.setFileInputFiles", statusPartial, err.Error())
			return "", err
		}
		detail := "临时文件通过 objectId 写入成功，input.files.length=1；随后移除 input 并释放 objectId"
		p.mark("DOM.setFileInputFiles", statusSupported, detail)
		return detail, nil
	})
}

// probeM3Screenshot 验证 M3 截图所需的布局指标、当前视口截图与 clip/captureBeyondViewport 参数。
func (p *prober) probeM3Screenshot(ps *pageSession) {
	p.stepPage("Page.getLayoutMetrics", "Page.getLayoutMetrics", func(ctx context.Context) (string, error) {
		var res struct {
			CSSContentSize struct {
				Width  float64 `json:"width"`
				Height float64 `json:"height"`
			} `json:"cssContentSize"`
			ContentSize struct {
				Width  float64 `json:"width"`
				Height float64 `json:"height"`
			} `json:"contentSize"`
		}
		err := ps.Call(ctx, "Page.getLayoutMetrics", nil, &res)
		if err != nil {
			p.mark("Page.getLayoutMetrics", statusDeclaredOnly, err.Error())
			return "", err
		}
		w, h := res.CSSContentSize.Width, res.CSSContentSize.Height
		if w <= 0 || h <= 0 {
			w, h = res.ContentSize.Width, res.ContentSize.Height
		}
		if w <= 0 || h <= 0 {
			err := fmt.Errorf("Page.getLayoutMetrics 未返回正的内容尺寸")
			p.mark("Page.getLayoutMetrics", statusPartial, err.Error())
			return "", err
		}
		detail := fmt.Sprintf("contentSize=%.1fx%.1f（cssContentSize 优先，回退 contentSize）", w, h)
		p.mark("Page.getLayoutMetrics", statusSupported, detail)
		return detail, nil
	})

	p.stepPage("Page.captureScreenshot", "Page.captureScreenshot", func(ctx context.Context) (string, error) {
		var res struct {
			Data string `json:"data"`
		}
		err := ps.Call(ctx, "Page.captureScreenshot", map[string]interface{}{
			"format": "png", "captureBeyondViewport": false,
		}, &res)
		if err != nil {
			p.mark("Page.captureScreenshot", statusDeclaredOnly, err.Error())
			return "", err
		}
		pngData, decodeErr := base64.StdEncoding.DecodeString(res.Data)
		if decodeErr != nil || len(pngData) < 8 || pngData[0] != 0x89 || string(pngData[1:4]) != "PNG" {
			if decodeErr == nil {
				decodeErr = fmt.Errorf("返回数据不是 PNG")
			}
			p.mark("Page.captureScreenshot", statusDeclaredOnly, "PNG 解码失败: "+decodeErr.Error())
			return "", decodeErr
		}

		var clipRes struct {
			Data string `json:"data"`
		}
		clipErr := ps.Call(ctx, "Page.captureScreenshot", map[string]interface{}{
			"format":                "png",
			"captureBeyondViewport": true,
			"clip":                  map[string]interface{}{"x": 0, "y": 0, "width": 16, "height": 16, "scale": 1},
		}, &clipRes)
		if clipErr != nil {
			detail := fmt.Sprintf("viewport PNG %d 字节可用；clip+captureBeyondViewport=true 失败: %v", len(pngData), clipErr)
			p.mark("Page.captureScreenshot", statusPartial, detail)
			return "", clipErr
		}
		detail := fmt.Sprintf("viewport PNG %d 字节；clip 16x16 + captureBeyondViewport=true 返回 %d 字节", len(pngData), len(clipRes.Data))
		p.mark("Page.captureScreenshot", statusSupported, detail)
		return detail, nil
	})
}

// frameID 取主 frame 的 id（Page.getFrameTree）。
func (p *prober) frameID(ps *pageSession) (string, error) {
	ctx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
	defer cancel()
	var res struct {
		FrameTree struct {
			Frame struct {
				ID string `json:"id"`
			} `json:"frame"`
		} `json:"frameTree"`
	}
	if err := ps.Call(ctx, "Page.getFrameTree", nil, &res); err != nil {
		return "", err
	}
	if res.FrameTree.Frame.ID == "" {
		return "", fmt.Errorf("Page.getFrameTree 未返回 frameId")
	}
	return res.FrameTree.Frame.ID, nil
}

// probeBrowserContext 验证 Target.createBrowserContext / disposeBrowserContext。
func (p *prober) probeBrowserContext() {
	var contextID string
	p.step("Target.createBrowserContext", func(ctx context.Context) (string, error) {
		var res struct {
			BrowserContextID string `json:"browserContextId"`
		}
		err := p.conn.Call(ctx, "Target.createBrowserContext", map[string]interface{}{
			"disposeOnDetach": false,
		}, &res)
		if err != nil {
			p.mark("Target.createBrowserContext", statusDeclaredOnly, err.Error())
			return "", err
		}
		contextID = res.BrowserContextID
		detail := "browserContextId=" + shortID(res.BrowserContextID)
		p.mark("Target.createBrowserContext", statusSupported, detail)
		return detail, nil
	})

	if contextID == "" {
		p.m.Probes = append(p.m.Probes, Probe{Name: "Target.disposeBrowserContext", OK: false, Error: "未创建 context，跳过销毁"})
		p.mark("Target.disposeBrowserContext", statusDeclaredOnly, "未创建 context")
		return
	}

	// M0-03 步骤 3：在隔离 context 内建一个 target，确认真隔离上下文可用；
	// 先关掉 target 再 dispose，否则 dispose 会因 context 非空而失败。
	var targetID string
	p.step("Target.createTarget@isolated", func(ctx context.Context) (string, error) {
		var res struct {
			TargetID string `json:"targetId"`
		}
		err := p.conn.Call(ctx, "Target.createTarget", map[string]interface{}{
			"url":              "about:blank",
			"browserContextId": contextID,
		}, &res)
		if err != nil {
			return "", err
		}
		targetID = res.TargetID
		return "隔离 context 内 targetId=" + shortID(res.TargetID), nil
	})
	if targetID != "" {
		p.step("Target.closeTarget@isolated", func(ctx context.Context) (string, error) {
			if err := p.conn.Call(ctx, "Target.closeTarget", map[string]interface{}{"targetId": targetID}, nil); err != nil {
				return "", err
			}
			return "已关闭隔离 context 内的 target", nil
		})
	}

	p.step("Target.disposeBrowserContext", func(ctx context.Context) (string, error) {
		err := p.conn.Call(ctx, "Target.disposeBrowserContext", map[string]interface{}{
			"browserContextId": contextID,
		}, nil)
		if err != nil {
			p.mark("Target.disposeBrowserContext", statusDeclaredOnly, err.Error())
			return "", err
		}
		detail := "browserContextId=" + shortID(contextID) + " 已销毁"
		p.mark("Target.disposeBrowserContext", statusSupported, detail)
		return detail, nil
	})
}

// probeFrames 打开跨域 iframe 页，统计 attachedToTarget，并在子 session 建 isolated world。
//
// 109 的 browser 级 auto-attach 只接受 flatten=true；而冻结的 CDPConn 没有
// sessionId 路由，因此这里改为：导航后用 Target.getTargets 找出 OOPIF target，
// 逐个 Target.attachToTarget(flatten=false) 拿到 sessionId，再经 sendMessageToTarget 转发。
func (p *prober) probeFrames(targetURL string) {
	// 记录一条预期失败：browser 级 auto-attach 在 109 必须 flatten=true（M2 设计输入）。
	if err := p.conn.Call(p.ctx, "Target.setAutoAttach", map[string]interface{}{
		"autoAttach":             true,
		"waitForDebuggerOnStart": false,
		"flatten":                false,
	}, nil); err != nil {
		p.m.Probes = append(p.m.Probes, Probe{
			Name:   "Target.setAutoAttach(flatten=false)@browser",
			OK:     false,
			Error:  err.Error(),
			Detail: "预期失败：109 的 browser 级 auto-attach 只支持 flatten=true",
		})
	} else {
		// 若引擎意外接受 flatten=false，也要用 flatten=true 关掉，避免 auto-attach 常开。
		if err := p.conn.Call(p.ctx, "Target.setAutoAttach", map[string]interface{}{
			"autoAttach":             false,
			"waitForDebuggerOnStart": false,
			"flatten":                true,
		}, nil); err != nil {
			p.m.Probes = append(p.m.Probes, Probe{Name: "Target.setAutoAttach(disable)@browser", OK: false, Error: err.Error()})
		}
	}

	createStart := time.Now()
	var created struct {
		TargetID string `json:"targetId"`
	}
	if err := p.conn.Call(p.ctx, "Target.createTarget", map[string]interface{}{"url": "about:blank"}, &created); err != nil {
		p.m.Probes = append(p.m.Probes, Probe{Name: "frames.createTarget", OK: false, MS: time.Since(createStart).Milliseconds(), Error: err.Error()})
		return
	}
	targetID := created.TargetID
	p.m.Probes = append(p.m.Probes, Probe{Name: "frames.createTarget", OK: true, MS: time.Since(createStart).Milliseconds(), Detail: "targetId=" + shortID(targetID)})
	defer func() {
		_ = p.conn.Call(context.Background(), "Target.closeTarget", map[string]interface{}{"targetId": targetID}, nil)
	}()

	ps, err := p.hub.attach(p.ctx, targetID)
	if err != nil {
		p.m.Probes = append(p.m.Probes, Probe{Name: "frames.attach", OK: false, Error: err.Error()})
		return
	}
	defer func() { _ = ps.Close(context.Background()) }()

	if err := p.conn.Call(p.ctx, "Target.setDiscoverTargets", map[string]interface{}{"discover": true}, nil); err != nil {
		p.m.Probes = append(p.m.Probes, Probe{Name: "Target.setDiscoverTargets", OK: false, Error: err.Error()})
	} else {
		p.m.Probes = append(p.m.Probes, Probe{Name: "Target.setDiscoverTargets", OK: true, Detail: "discover=true"})
		defer func() {
			_ = p.conn.Call(context.Background(), "Target.setDiscoverTargets", map[string]interface{}{"discover": false}, nil)
		}()
	}
	discoverFrom := p.hub.discoveredMark()

	navStart := time.Now()
	if err := ps.Call(p.ctx, "Page.navigate", map[string]interface{}{"url": targetURL}, nil); err != nil {
		p.m.Probes = append(p.m.Probes, Probe{Name: "frames.navigate", OK: false, MS: time.Since(navStart).Milliseconds(), Error: err.Error()})
		return
	}
	p.m.Probes = append(p.m.Probes, Probe{Name: "frames.navigate", OK: true, MS: time.Since(navStart).Milliseconds(), Detail: targetURL})

	// 等跨域 iframe 以独立 target 出现（OOPIF）。setDiscoverTargets 才会报告 iframe。
	iframes := p.waitIframes(discoverFrom, 12*time.Second)
	if len(iframes) > 0 {
		// targetCreated 时 iframe 的 url 可能还是空的，等 targetInfoChanged 补齐。
		iframes = p.settleIframeURLs(discoverFrom, iframes, 2*time.Second)
	}
	if len(iframes) == 0 {
		iframes = p.iframeTargets()
	}

	// 显式 attach 每个 OOPIF，并统计 Target.attachedToTarget 事件。
	attachStart := p.hub.since()
	detached := make([]*pageSession, 0, len(iframes))
	success := 0
	for _, f := range iframes {
		start := time.Now()
		child, err := p.hub.attach(p.ctx, f.TargetID)
		if err != nil {
			p.m.Probes = append(p.m.Probes, Probe{Name: "frames.attach", OK: false, MS: time.Since(start).Milliseconds(), Error: err.Error(), Detail: f.URL})
			continue
		}
		detached = append(detached, child)
		frameID, ferr := p.frameID(child)
		if ferr != nil {
			p.m.Probes = append(p.m.Probes, Probe{Name: "frames.isolatedWorld", OK: false, MS: time.Since(start).Milliseconds(), Error: ferr.Error(), Detail: f.URL})
			continue
		}
		var res struct {
			ExecutionContextID int `json:"executionContextId"`
		}
		err = child.Call(p.ctx, "Page.createIsolatedWorld", map[string]interface{}{
			"frameId":             frameID,
			"worldName":           "w7h-probe",
			"grantUniveralAccess": false,
		}, &res)
		if err != nil {
			p.m.Probes = append(p.m.Probes, Probe{Name: "frames.isolatedWorld", OK: false, MS: time.Since(start).Milliseconds(), Error: err.Error(), Detail: f.URL})
			continue
		}
		success++
		p.m.Probes = append(p.m.Probes, Probe{
			Name:   "frames.isolatedWorld",
			OK:     true,
			MS:     time.Since(start).Milliseconds(),
			Detail: fmt.Sprintf("%s frameId=%s executionContextId=%d", f.URL, shortID(frameID), res.ExecutionContextID),
		})
	}
	for _, s := range detached {
		_ = s.Close(context.Background())
	}

	attachedEvents := collectIframes(p.hub.eventsSince(attachStart))
	urls := make([]string, 0, len(iframes))
	for _, f := range iframes {
		urls = append(urls, f.URL)
	}
	detail := fmt.Sprintf("Target.attachedToTarget(iframe)=%d", len(attachedEvents))
	if len(urls) > 0 {
		detail += " urls=" + strings.Join(urls, ",")
	}
	if len(iframes) == 0 {
		detail = "未发现 OOPIF target；发现的目标: " + p.describeDiscovered(discoverFrom)
	}
	p.m.Probes = append(p.m.Probes, Probe{
		Name:   "frames.attachedToTarget",
		OK:     len(attachedEvents) > 0,
		Detail: detail,
	})

	if len(iframes) > 0 {
		switch {
		case success > 0 && p.mainIsolated:
			p.mark("Page.createIsolatedWorld", statusSupported, fmt.Sprintf("主 frame + %d/%d 子 session 建 world 成功", success, len(iframes)))
		case success > 0:
			p.mark("Page.createIsolatedWorld", statusSupported, fmt.Sprintf("%d/%d 子 session 建 world 成功（未探测主 frame）", success, len(iframes)))
		default:
			p.mark("Page.createIsolatedWorld", statusPartial, "子 session 建 world 全部失败")
		}
	}
}

type targetInfo struct {
	TargetID string `json:"targetId"`
	Type     string `json:"type"`
	URL      string `json:"url"`
}

// waitIframes 等 OOPIF target 出现；超时或 ctx 取消时返回当前快照。
func (p *prober) waitIframes(from int, timeout time.Duration) []targetInfo {
	ctx, cancel := context.WithTimeout(p.ctx, timeout)
	defer cancel()
	for {
		if iframes := p.iframesFrom(from); len(iframes) > 0 {
			return iframes
		}
		select {
		case <-p.hub.notify:
		case <-ctx.Done():
			return p.iframesFrom(from)
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// settleIframeURLs 等 targetInfoChanged 把 iframe 的 URL 补齐。
func (p *prober) settleIframeURLs(from int, iframes []targetInfo, timeout time.Duration) []targetInfo {
	ctx, cancel := context.WithTimeout(p.ctx, timeout)
	defer cancel()
	for !allURLsFilled(iframes) {
		select {
		case <-p.hub.notify:
		case <-ctx.Done():
			return p.iframesFrom(from)
		case <-time.After(100 * time.Millisecond):
		}
		iframes = p.iframesFrom(from)
	}
	return iframes
}

// iframesFrom 从 targetCreated 事件里取出 OOPIF（type=iframe）。
func (p *prober) iframesFrom(from int) []targetInfo {
	seen := make(map[string]bool)
	out := make([]targetInfo, 0)
	for _, t := range p.hub.discoveredSince(from) {
		if t.Type != "iframe" || seen[t.TargetID] {
			continue
		}
		seen[t.TargetID] = true
		out = append(out, targetInfo{TargetID: t.TargetID, Type: t.Type, URL: t.URL})
	}
	return out
}

// iframeTargets 是 getTargets 兜底：setDiscoverTargets 不可用时直接列出。
func (p *prober) iframeTargets() []targetInfo {
	var res struct {
		TargetInfos []targetInfo `json:"targetInfos"`
	}
	ctx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
	defer cancel()
	if err := p.conn.Call(ctx, "Target.getTargets", map[string]interface{}{}, &res); err != nil {
		return nil
	}
	out := make([]targetInfo, 0, len(res.TargetInfos))
	for _, t := range res.TargetInfos {
		if t.Type == "iframe" {
			out = append(out, t)
		}
	}
	return out
}

// allURLsFilled 判断所有 iframe target 的 URL 是否已由 targetInfoChanged 补齐。
func allURLsFilled(in []targetInfo) bool {
	for _, t := range in {
		if strings.TrimSpace(t.URL) == "" {
			return false
		}
	}
	return len(in) > 0
}

// describeDiscovered 汇总发现的目标类型，便于诊断 OOPIF 是否出现。
func (p *prober) describeDiscovered(from int) string {
	counts := map[string]int{}
	urls := make([]string, 0, 4)
	for _, t := range p.hub.discoveredSince(from) {
		counts[t.Type]++
		if t.Type == "iframe" && len(urls) < 4 {
			urls = append(urls, t.URL)
		}
	}
	types := make([]string, 0, len(counts))
	for k, v := range counts {
		types = append(types, fmt.Sprintf("%s×%d", k, v))
	}
	sortStrings(types)
	detail := strings.Join(types, " ")
	if detail == "" {
		detail = "无 targetCreated 事件"
	}
	if len(urls) > 0 {
		detail += " iframe_urls=" + strings.Join(urls, ",")
	}
	return detail
}

func sortStrings(in []string) {
	for i := 1; i < len(in); i++ {
		for j := i; j > 0 && in[j] < in[j-1]; j-- {
			in[j], in[j-1] = in[j-1], in[j]
		}
	}
}

func collectIframes(events []AttachedTarget) []AttachedTarget {
	seen := make(map[string]bool, len(events))
	out := make([]AttachedTarget, 0, len(events))
	for _, ev := range events {
		if ev.Type != "iframe" || seen[ev.SessionID] {
			continue
		}
		seen[ev.SessionID] = true
		out = append(out, ev)
	}
	return out
}

func shortID(id string) string {
	if len(id) <= 8 {
		return id
	}
	return id[:8]
}
