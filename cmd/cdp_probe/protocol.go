package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"win7harness/internal/browser"
)

// method 状态取值。静态判定与真实调用分开记录：
//   - supported     协议声明存在，且本轮真实调用成功
//   - partial       协议声明存在，调用成功但部分能力/参数不可用（如 printToPDF transferMode）
//   - declared_only 协议声明存在，但真实调用失败
//   - unsupported   协议未声明该 method
//   - not_probed    协议声明存在，但本轮探测没有覆盖（如 version 模式下的 createBrowserContext）
//   - declared      仅协议声明，尚未探测（矩阵中每个域的全量 method 默认值）
const (
	statusSupported    = "supported"
	statusPartial      = "partial"
	statusDeclaredOnly = "declared_only"
	statusUnsupported  = "unsupported"
	statusNotProbed    = "not_probed"
	statusDeclared     = "declared"
)

type protocolDescription struct {
	Version struct {
		Major string `json:"major"`
		Minor string `json:"minor"`
	} `json:"version"`
	Domains []protocolDomain `json:"domains"`
}

type protocolDomain struct {
	Domain   string `json:"domain"`
	Commands []struct {
		Name       string `json:"name"`
		Parameters []struct {
			Name string `json:"name"`
		} `json:"parameters"`
	} `json:"commands"`
	Events []struct {
		Name string `json:"name"`
	} `json:"events"`
}

// fetchProtocol 读取 /json/protocol 的静态声明。
func fetchProtocol(ctx context.Context, baseURL string) (*protocolDescription, string, error) {
	u, err := browser.CheckCDPURL(baseURL)
	if err != nil {
		return nil, "", err
	}
	u.Path = "/json/protocol"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", err
	}
	client := &http.Client{
		Timeout: 15 * time.Second,
		// 本机调试端口不走系统/企业代理，与 internal/browser 的约定一致。
		Transport: &http.Transport{Proxy: nil},
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("CDP /json/protocol 返回 %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, "", err
	}
	var proto protocolDescription
	if err := json.Unmarshal(body, &proto); err != nil {
		return nil, "", fmt.Errorf("解析 /json/protocol 失败: %w", err)
	}
	if len(proto.Domains) == 0 {
		return nil, "", fmt.Errorf("/json/protocol 未返回任何域")
	}
	return &proto, strings.TrimSpace(proto.Version.Major + "." + proto.Version.Minor), nil
}

// buildDomains 把协议声明转成矩阵域列表，method 初始状态为 declared。
func buildDomains(proto *protocolDescription) []Domain {
	domains := make([]Domain, 0, len(proto.Domains))
	for _, d := range proto.Domains {
		methods := make([]Method, 0, len(d.Commands))
		for _, cmd := range d.Commands {
			methods = append(methods, Method{
				Name:      d.Domain + "." + cmd.Name,
				Supported: statusDeclared,
				Evidence:  "协议声明存在（未探测）",
			})
		}
		events := make([]Method, 0, len(d.Events))
		for _, ev := range d.Events {
			events = append(events, Method{
				Name:      d.Domain + "." + ev.Name,
				Supported: statusDeclared,
				Evidence:  "协议声明存在（事件，未触发）",
			})
		}
		domains = append(domains, Domain{
			Name:      d.Domain,
			Total:     len(methods),
			Supported: 0,
			Status:    domainStatus(methods),
			Methods:   methods,
			Events:    events,
		})
	}
	sort.SliceStable(domains, func(i, j int) bool { return domains[i].Name < domains[j].Name })
	return domains
}

// domainStatus 根据域内 method 状态计算域结论。
func domainStatus(methods []Method) string {
	if len(methods) == 0 {
		return statusUnsupported
	}
	supported := 0
	failed := false
	for _, m := range methods {
		switch m.Supported {
		case statusSupported:
			supported++
		case statusPartial, statusDeclaredOnly, statusUnsupported:
			failed = true
		}
	}
	if failed {
		return statusPartial
	}
	if supported > 0 {
		return statusSupported
	}
	return statusDeclared
}

// keyCapability 是需求明确点名的方法；矩阵与 Markdown 都按这张表展示结论。
type keyCapability struct {
	Method  string // 协议里的 method 名（Domain.command）
	Display string // 表格中展示的名字，含关键参数
	Role    string
}

var keyCapabilities = []keyCapability{
	{"Target.createBrowserContext", "Target.createBrowserContext", "M2 隔离上下文"},
	{"Target.disposeBrowserContext", "Target.disposeBrowserContext", "M2 上下文回收"},
	{"Target.createTarget", "Target.createTarget", "多 Page / 新窗口"},
	{"Target.attachToTarget", "Target.attachToTarget", "session 路由"},
	{"Target.setAutoAttach", "Target.setAutoAttach(flatten:true)", "OOPIF 自动纳管"},
	{"Page.createIsolatedWorld", "Page.createIsolatedWorld", "每 frame 注入引擎"},
	{"DOM.getDocument", "DOM.getDocument(pierce:true)", "closed shadow root 遍历"},
	{"DOM.performSearch", "DOM.performSearch", "shadow/canvas 节点检索"},
	{"Page.setInterceptFileChooserDialog", "Page.setInterceptFileChooserDialog", "M3 上传文件选择器拦截"},
	{"DOM.setFileInputFiles", "DOM.setFileInputFiles", "M3 上传设置文件"},
	{"Page.fileChooserOpened", "Page.fileChooserOpened(event)", "M3 上传文件选择器事件"},
	{"Browser.setDownloadBehavior", "Browser.setDownloadBehavior", "M3 下载目录"},
	{"Page.setDownloadBehavior", "Page.setDownloadBehavior", "M3 下载目录（旧 API）"},
	{"Browser.downloadWillBegin", "Browser.downloadWillBegin(event)", "M3 下载开始事件"},
	{"Browser.downloadProgress", "Browser.downloadProgress(event)", "M3 下载进度事件"},
	{"Page.printToPDF", "Page.printToPDF", "M3 PDF"},
	{"Page.getLayoutMetrics", "Page.getLayoutMetrics", "M3 截图布局尺寸"},
	{"Page.captureScreenshot", "Page.captureScreenshot", "M3 截图（全页/clip/格式）"},
	{"Fetch.enable", "Fetch.enable(patterns)", "M4 路由/拦截"},
	{"Fetch.requestPaused", "Fetch.requestPaused(event)", "M4 拦截事件"},
	{"Fetch.authRequired", "Fetch.authRequired(event)", "M4 Auth 挑战事件"},
	{"Network.enable", "Network.enable", "M4 网络事件采集"},
	{"Network.getResponseBody", "Network.getResponseBody", "M4 HAR 响应体"},
	{"Network.emulateNetworkConditions", "Network.emulateNetworkConditions", "M4 离线/限速"},
	{"Network.setBypassServiceWorker", "Network.setBypassServiceWorker", "M4 SW bypass"},
	{"Fetch.failRequest", "Fetch.failRequest", "M4 路由 block"},
	{"Fetch.continueRequest", "Fetch.continueRequest", "M4 路由放行/改写"},
	{"Fetch.fulfillRequest", "Fetch.fulfillRequest", "M4 Mock 应答"},
	{"Fetch.continueWithAuth", "Fetch.continueWithAuth", "M4 Auth 自动应答"},
	{"ServiceWorker.enable", "ServiceWorker.enable", "M4 SW 事件"},
	{"ServiceWorker.workerRegistrationUpdated", "ServiceWorker.workerRegistrationUpdated(event)", "M4 SW 注册事件"},
	{"ServiceWorker.unregister", "ServiceWorker.unregister", "M4 SW 注销"},
	{"Network.getAllCookies", "Network.getAllCookies", "M5 storageState"},
	{"Page.startScreencast", "Page.startScreencast", "M6 录屏"},
}

// capabilityDomains 是 AC-2 要求必须给出 method 计数的域。
var capabilityDomains = []string{
	"Browser", "Target", "Page", "DOM", "Runtime", "Input",
	"Network", "Fetch", "Storage", "Emulation", "Security",
}
