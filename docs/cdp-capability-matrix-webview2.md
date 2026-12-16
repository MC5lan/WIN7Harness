# CDP 能力矩阵 · webview2

> 本文件由 `go run ./cmd/cdp_probe` 生成，是手工/按需运行的诊断产物，不参与自动化回归。

| 字段 | 值 |
| :--- | :--- |
| 引擎 | `webview2` |
| 版本 | `Edg/158.0.4370.61` |
| 调试地址 | `http://127.0.0.1:9223` |
| 探测模式 | `all` |
| 目标页 | `http://127.0.0.1:18080/oopif.html` |
| 协议版本 | `1.3` |
| 生成时间 | `2026-12-15T18:33:20+08:00` |
| 说明 | 本机 WebView2 为常青版（Edg/158.0.4370.61），非 Fixed 109；本次经 `cmd/webview2probe -runtime <dir>` + `WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS=--remote-debugging-port=...` 采集，宿主模式 `go run ./cmd/win7harness --browser-host -port <port>` 等价；Fixed 109 用 `scripts/fetch_webview2.ps1` 获取后在 Win7 侧复测。browser 级 webSocketDebuggerUrl 已暴露。 |

## 1. 关键能力结论

| 方法 | 结论 | 用途 | 证据 |
| :--- | :--- | :--- | :--- |
| `Target.createBrowserContext` | `supported` | M2 隔离上下文 | browserContextId=EDCFFE08 |
| `Target.disposeBrowserContext` | `supported` | M2 上下文回收 | browserContextId=EDCFFE08 已销毁 |
| `Target.createTarget` | `supported` | 多 Page / 新窗口 | targetId=2712FC6B（about:blank） |
| `Target.attachToTarget` | `supported` | session 路由 | flatten=true 返回 sessionId=23422708；随后 detachFromTarget |
| `Target.setAutoAttach(flatten:true)` | `supported` | OOPIF 自动纳管 | autoAttach=true/flatten=true 被接受；随后以 flatten=true 关闭并 detach 自动会话 |
| `Page.createIsolatedWorld` | `supported` | 每 frame 注入引擎 | 主 frame + 1/1 子 session 建 world 成功 |
| `DOM.getDocument(pierce:true)` | `supported` | closed shadow root 遍历 | pierce=true 返回 root=#document childNodeCount=1 shadowRoots=0 |
| `DOM.performSearch` | `supported` | shadow/canvas 节点检索 | query=body resultCount=1 |
| `Page.printToPDF` | `supported` | M3 PDF | 默认参数与 transferMode=ReturnAsStream 均可用 |
| `Browser.setDownloadBehavior` | `supported` | M3 下载目录 | behavior=default 被接受 |
| `Page.setDownloadBehavior` | `supported` | M3 下载目录（旧 API） | behavior=default 被接受（deprecated API） |
| `Fetch.enable` | `supported` | M4 路由/拦截 | Fetch.enable(urlPattern=*) 被接受，随后 Fetch.disable |
| `Network.getAllCookies` | `supported` | M5 storageState | cookies=0 |
| `Page.startScreencast` | `supported` | M6 录屏 | startScreencast(jpeg) 被接受，随后 stopScreencast |

## 2. 域 method 计数

| 域 | 声明 method 数 | 实测成功 | 域结论 | 证据 |
| :--- | ---: | ---: | :--- | :--- |
| `Accessibility` | 8 | 0 | `declared` | 协议声明 8 个 method，实测成功 0 个 |
| `Ads` | 2 | 0 | `declared` | 协议声明 2 个 method，实测成功 0 个 |
| `Animation` | 10 | 0 | `declared` | 协议声明 10 个 method，实测成功 0 个 |
| `Audits` | 4 | 0 | `declared` | 协议声明 4 个 method，实测成功 0 个 |
| `Autofill` | 4 | 0 | `declared` | 协议声明 4 个 method，实测成功 0 个 |
| `BackgroundService` | 4 | 0 | `declared` | 协议声明 4 个 method，实测成功 0 个 |
| `BluetoothEmulation` | 15 | 0 | `declared` | 协议声明 15 个 method，实测成功 0 个 |
| `Browser` | 22 | 2 | `supported` | 协议声明 22 个 method，实测成功 2 个 |
| `CSS` | 40 | 0 | `declared` | 协议声明 40 个 method，实测成功 0 个 |
| `CacheStorage` | 5 | 0 | `declared` | 协议声明 5 个 method，实测成功 0 个 |
| `Cast` | 6 | 0 | `declared` | 协议声明 6 个 method，实测成功 0 个 |
| `Console` | 3 | 0 | `declared` | 协议声明 3 个 method，实测成功 0 个 |
| `CrashReportContext` | 1 | 0 | `declared` | 协议声明 1 个 method，实测成功 0 个 |
| `DOM` | 57 | 2 | `supported` | 协议声明 57 个 method，实测成功 2 个 |
| `DOMDebugger` | 10 | 0 | `declared` | 协议声明 10 个 method，实测成功 0 个 |
| `DOMSnapshot` | 4 | 0 | `declared` | 协议声明 4 个 method，实测成功 0 个 |
| `DOMStorage` | 6 | 0 | `declared` | 协议声明 6 个 method，实测成功 0 个 |
| `Debugger` | 33 | 0 | `declared` | 协议声明 33 个 method，实测成功 0 个 |
| `DeviceAccess` | 4 | 0 | `declared` | 协议声明 4 个 method，实测成功 0 个 |
| `DeviceOrientation` | 2 | 0 | `declared` | 协议声明 2 个 method，实测成功 0 个 |
| `DigitalCredentials` | 1 | 0 | `declared` | 协议声明 1 个 method，实测成功 0 个 |
| `EdgeDOMMemory` | 4 | 0 | `declared` | 协议声明 4 个 method，实测成功 0 个 |
| `EdgeDevToolsSnapshot` | 2 | 0 | `declared` | 协议声明 2 个 method，实测成功 0 个 |
| `EdgeTesting` | 8 | 0 | `declared` | 协议声明 8 个 method，实测成功 0 个 |
| `Emulation` | 49 | 1 | `supported` | 协议声明 49 个 method，实测成功 1 个 |
| `EventBreakpoints` | 3 | 0 | `declared` | 协议声明 3 个 method，实测成功 0 个 |
| `Extensions` | 8 | 0 | `declared` | 协议声明 8 个 method，实测成功 0 个 |
| `FedCm` | 7 | 0 | `declared` | 协议声明 7 个 method，实测成功 0 个 |
| `Fetch` | 9 | 1 | `supported` | 协议声明 9 个 method，实测成功 1 个 |
| `FileSystem` | 1 | 0 | `declared` | 协议声明 1 个 method，实测成功 0 个 |
| `FindInPage` | 4 | 0 | `declared` | 协议声明 4 个 method，实测成功 0 个 |
| `HeadlessExperimental` | 3 | 0 | `declared` | 协议声明 3 个 method，实测成功 0 个 |
| `HeapProfiler` | 12 | 0 | `declared` | 协议声明 12 个 method，实测成功 0 个 |
| `IO` | 3 | 0 | `declared` | 协议声明 3 个 method，实测成功 0 个 |
| `IndexedDB` | 9 | 0 | `declared` | 协议声明 9 个 method，实测成功 0 个 |
| `Input` | 13 | 1 | `supported` | 协议声明 13 个 method，实测成功 1 个 |
| `Inspector` | 2 | 0 | `declared` | 协议声明 2 个 method，实测成功 0 个 |
| `LayerTree` | 9 | 0 | `declared` | 协议声明 9 个 method，实测成功 0 个 |
| `Log` | 5 | 0 | `declared` | 协议声明 5 个 method，实测成功 0 个 |
| `Media` | 2 | 0 | `declared` | 协议声明 2 个 method，实测成功 0 个 |
| `Memory` | 11 | 0 | `declared` | 协议声明 11 个 method，实测成功 0 个 |
| `Network` | 35 | 1 | `supported` | 协议声明 35 个 method，实测成功 1 个 |
| `Overlay` | 31 | 0 | `declared` | 协议声明 31 个 method，实测成功 0 个 |
| `PWA` | 7 | 0 | `declared` | 协议声明 7 个 method，实测成功 0 个 |
| `Page` | 67 | 4 | `supported` | 协议声明 67 个 method，实测成功 4 个 |
| `Performance` | 4 | 0 | `declared` | 协议声明 4 个 method，实测成功 0 个 |
| `PerformanceTimeline` | 1 | 0 | `declared` | 协议声明 1 个 method，实测成功 0 个 |
| `Preload` | 2 | 0 | `declared` | 协议声明 2 个 method，实测成功 0 个 |
| `Profiler` | 9 | 0 | `declared` | 协议声明 9 个 method，实测成功 0 个 |
| `Runtime` | 23 | 1 | `supported` | 协议声明 23 个 method，实测成功 1 个 |
| `Schema` | 1 | 0 | `declared` | 协议声明 1 个 method，实测成功 0 个 |
| `Security` | 5 | 1 | `supported` | 协议声明 5 个 method，实测成功 1 个 |
| `ServiceWorker` | 12 | 0 | `declared` | 协议声明 12 个 method，实测成功 0 个 |
| `SmartCardEmulation` | 12 | 0 | `declared` | 协议声明 12 个 method，实测成功 0 个 |
| `Storage` | 27 | 1 | `supported` | 协议声明 27 个 method，实测成功 1 个 |
| `SystemInfo` | 3 | 0 | `declared` | 协议声明 3 个 method，实测成功 0 个 |
| `Target` | 19 | 6 | `supported` | 协议声明 19 个 method，实测成功 6 个 |
| `Tethering` | 2 | 0 | `declared` | 协议声明 2 个 method，实测成功 0 个 |
| `Tracing` | 6 | 0 | `declared` | 协议声明 6 个 method，实测成功 0 个 |
| `WebAudio` | 3 | 0 | `declared` | 协议声明 3 个 method，实测成功 0 个 |
| `WebAuthn` | 13 | 0 | `declared` | 协议声明 13 个 method，实测成功 0 个 |
| `WebMCP` | 4 | 0 | `declared` | 协议声明 4 个 method，实测成功 0 个 |

AC-2 要求的域：`Browser`、`Target`、`Page`、`DOM`、`Runtime`、`Input`、`Network`、`Fetch`、`Storage`、`Emulation`、`Security`。

## 3. 探测明细

| 探测 | 结果 | 耗时(ms) | 细节 |
| :--- | :--- | ---: | :--- |
| `browser.protocol` | ok | 0 | /json/protocol 声明 62 个域 |
| `Browser.getVersion` | ok | 0 | Browser= Protocol=1.3 |
| `Target.getTargets` | ok | 0 | targetInfos=1 |
| `Target.createTarget` | ok | 52 | targetId=2712FC6B（about:blank） |
| `Target.attachToTarget(flatten=true)` | ok | 4 | flatten=true 返回 sessionId=23422708 |
| `Target.setAutoAttach(flatten=true)` | ok | 12 | autoAttach=true/flatten=true 被接受；随后以 flatten=true 关闭并 detach 自动会话 |
| `Browser.setDownloadBehavior` | ok | 0 | behavior=default 被接受 |
| `page.attach(flatten=false)` | ok | 0 | sessionId=2B19B861 |
| `Page.createIsolatedWorld` | ok | 1 | frameId=2712FC6B executionContextId=2 |
| `DOM.getDocument(pierce=true)` | ok | 0 | pierce=true 返回 root=#document childNodeCount=1 shadowRoots=0 |
| `DOM.performSearch` | ok | 1 | query=body resultCount=1 |
| `Page.printToPDF` | ok | 26 | 默认参数返回 base64 PDF 1152 字节 |
| `Page.printToPDF(transferMode=ReturnAsStream)` | ok | 25 | transferMode=ReturnAsStream 被接受，stream=2 |
| `Page.setDownloadBehavior` | ok | 0 | behavior=default 被接受（deprecated API） |
| `Network.getAllCookies` | ok | 0 | cookies=0 |
| `Runtime.evaluate` | ok | 0 | expression=1+1 → 2 |
| `Input.dispatchKeyEvent` | ok | 0 | keyUp(Shift) 被接受 |
| `Emulation.setDeviceMetricsOverride` | ok | 4 | 800x600/DPR1 被接受，随后 clearDeviceMetricsOverride |
| `Storage.getCookies` | ok | 0 | cookies=0 |
| `Security.enable` | ok | 0 | Security.enable 被接受，随后 disable |
| `Page.startScreencast` | ok | 0 | startScreencast(jpeg) 被接受，随后 stopScreencast |
| `Fetch.enable` | ok | 1 | Fetch.enable(urlPattern=*) 被接受，随后 Fetch.disable |
| `Target.createBrowserContext` | ok | 14 | browserContextId=EDCFFE08 |
| `Target.createTarget@isolated` | ok | 52 | 隔离 context 内 targetId=632EA949 |
| `Target.closeTarget@isolated` | ok | 1 | 已关闭隔离 context 内的 target |
| `Target.disposeBrowserContext` | ok | 15 | browserContextId=EDCFFE08 已销毁 |
| `Target.setAutoAttach(flatten=false)@browser` | fail | 0 | 预期失败：109 的 browser 级 auto-attach 只支持 flatten=true；错误：CDP 错误 (-32602): Only flatten protocol is supported with browser level auto-attach |
| `frames.createTarget` | ok | 65 | targetId=82E0ED05 |
| `Target.setDiscoverTargets` | ok | 0 | discover=true |
| `frames.navigate` | ok | 8 | http://127.0.0.1:18080/oopif.html |
| `frames.isolatedWorld` | ok | 40 | http://localhost:18081/oopif-child.html frameId=B00A88BE executionContextId=2 |
| `frames.attachedToTarget` | ok | 0 | Target.attachedToTarget(iframe)=1 urls=http://localhost:18081/oopif-child.html |

## 4. 结论与后续

- 实测成功 method：21 / 声明 method：691；探测成功 31 条、失败 1 条（失败也保留在矩阵里，不阻断退出）。
- WebView2 侧只作为适配器：缺失能力由 `core.ErrUnsupportedCapability` 表达，M2–M7 新能力不保证可用（ADR-001）。
- 子会话命令在本探测器里通过 `Target.sendMessageToTarget`（flatten=false）发送；M2 已由 `internal/browser/cdp` 接管（sessionId 路由）。
- 跨域 iframe 只有真正跨 site 时才产生 OOPIF；用本机 loopback fixture 复测时给 chrome 加 `--site-per-process`（详见 ADR-001 证据）。

## 5. 获取方式 / 复测

获取方式（任选其一，需 WebView2 Fixed 109 运行时）：

```powershell
# 1) 宿主模式：暴露 browser 级 webSocketDebuggerUrl
go run ./cmd/win7harness --browser-host -port 9223 -runtime third_party\webview2\runtime\109.0.1518.78\x64
go run ./cmd/cdp_probe -engine webview2 -base http://127.0.0.1:9223 -out docs
# 2) 探针程序（仅有可用 WebView2 运行时的 Win7/Win10 桌面会话）
go run ./cmd/webview2probe -runtime <dir> -debug -auto-close 5s
```

运行时通过 `scripts/fetch_webview2.ps1` 获取；未安装时本引擎标记 `unreachable`，原因见上。
若宿主未暴露 browser 级 ws（只有 page 级），记录该结论本身即可——它决定 M2 适配器上限（ADR-001 / FR-0.3）。
