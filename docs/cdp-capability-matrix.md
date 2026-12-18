# CDP 能力矩阵 · chromium109

> 本文件由 `go run ./cmd/cdp_probe` 生成，是手工/按需运行的诊断产物，不参与自动化回归。

| 字段 | 值 |
| :--- | :--- |
| 引擎 | `chromium109` |
| 版本 | `HeadlessChrome/109.0.5414.0` |
| 调试地址 | `http://127.0.0.1:9222` |
| 探测模式 | `all` |
| 目标页 | `http://127.0.0.1:18080/api.html` |
| 协议版本 | `1.3` |
| 探测命令 | `go run ./cmd/cdp_probe -base=http://127.0.0.1:9222 -out=docs -probe=all -url=http://127.0.0.1:18080/api.html` |
| 生成时间 | `2026-12-18T16:37:19+08:00` |

## 1. 关键能力结论

| 方法 | 结论 | 用途 | 证据 |
| :--- | :--- | :--- | :--- |
| `Target.createBrowserContext` | `supported` | M2 隔离上下文 | browserContextId=F8B2D983 |
| `Target.disposeBrowserContext` | `supported` | M2 上下文回收 | browserContextId=F8B2D983 已销毁 |
| `Target.createTarget` | `supported` | 多 Page / 新窗口 | targetId=20FBA680（about:blank） |
| `Target.attachToTarget` | `supported` | session 路由 | flatten=true 返回 sessionId=3F0C9DF7；随后 detachFromTarget |
| `Target.setAutoAttach(flatten:true)` | `supported` | OOPIF 自动纳管 | autoAttach=true/flatten=true 被接受；随后以 flatten=true 关闭并 detach 自动会话 |
| `Page.createIsolatedWorld` | `supported` | 每 frame 注入引擎 | 主 frame + 1/1 子 session 建 world 成功 |
| `DOM.getDocument(pierce:true)` | `supported` | closed shadow root 遍历 | pierce=true 返回 root=#document childNodeCount=1 shadowRoots=0 |
| `DOM.performSearch` | `supported` | shadow/canvas 节点检索 | query=body resultCount=1 |
| `Page.setInterceptFileChooserDialog` | `supported` | M3 上传文件选择器拦截 | enabled=true 被接受；随后恢复 enabled=false |
| `DOM.setFileInputFiles` | `supported` | M3 上传设置文件 | 临时文件通过 objectId 写入成功，input.files.length=1；随后移除 input 并释放 objectId |
| `Page.fileChooserOpened(event)` | `declared` | M3 上传文件选择器事件 | 协议声明存在（事件，未触发） |
| `Browser.setDownloadBehavior` | `supported` | M3 下载目录 | allowAndName + 临时 downloadPath + eventsEnabled=true 被接受；随后恢复 default/eventsEnabled=false |
| `Page.setDownloadBehavior` | `supported` | M3 下载目录（旧 API） | behavior=allow + 临时 downloadPath 被接受；随后恢复 default（deprecated API） |
| `Browser.downloadWillBegin(event)` | `declared` | M3 下载开始事件 | 协议声明存在（事件，未触发） |
| `Browser.downloadProgress(event)` | `declared` | M3 下载进度事件 | 协议声明存在（事件，未触发） |
| `Page.printToPDF` | `supported` | M3 PDF | 默认参数与 transferMode=ReturnAsStream 均可用 |
| `Page.getLayoutMetrics` | `supported` | M3 截图布局尺寸 | contentSize=800.0x600.0（cssContentSize 优先，回退 contentSize） |
| `Page.captureScreenshot` | `supported` | M3 截图（全页/clip/格式） | viewport PNG 3249 字节；clip 16x16 + captureBeyondViewport=true 返回 132 字节 |
| `Fetch.enable(patterns)` | `supported` | M4 路由/拦截 | patterns=[{urlPattern:*/sw.js*, requestStage:Request}] 下仅 /sw.js 触发 requestPaused（文档未暂停）→ 109 支持服务端 pattern 过滤；urlPattern=* 全量拦截已在基线验证 |
| `Fetch.requestPaused(event)` | `supported` | M4 拦截事件 | pattern */sw.js* 下事件可达（url=http://127.0.0.1:18080/sw.js） |
| `Fetch.authRequired(event)` | `supported` | M4 Auth 挑战事件 | 401 挑战事件可达（realm=browsersite source=Server） |
| `Network.enable` | `supported` | M4 网络事件采集 | enable 被接受；requestWillBeSent=5（api.html,oopif-child.html,check,sw.js,big.bin?size=4096）、responseReceived=5、loadingFinished=4、loadingFailed=0；页面 __apiState=done |
| `Network.getResponseBody` | `supported` | M4 HAR 响应体 | requestId=29936.3（/sw.js）返回 body=283 字节 base64=false |
| `Network.emulateNetworkConditions` | `supported` | M4 离线/限速 | latency/download/upload 数值被接受；offline=true 导航失败 errorText=net::ERR_INTERNET_DISCONNECTED；已恢复 neutral |
| `Network.setBypassServiceWorker` | `supported` | M4 SW bypass | bypass true/false 均被接受；行为级效果（请求绕过 SW）由 SPEC-054 E2E 验证 |
| `Fetch.failRequest` | `supported` | M4 路由 block | BlockedByClient 生效：Network.loadingFailed errorText=net::ERR_BLOCKED_BY_CLIENT |
| `Fetch.continueRequest` | `supported` | M4 路由放行/改写 | requestId=intercep 放行后请求完成（信号=loadingFinished） |
| `Fetch.fulfillRequest` | `supported` | M4 Mock 应答 | 文档请求被 fulfill(200, text/html, body) 应答，页面呈现 #w7h-mock |
| `Fetch.continueWithAuth` | `supported` | M4 Auth 自动应答 | 文档 401 → ProvideCredentials(user/pass) → 200 #protected；Default 放行 401 形态已另行验证 |
| `ServiceWorker.enable` | `supported` | M4 SW 事件 | enable 被接受；sw.html 触发注册后收到 workerRegistrationUpdated |
| `ServiceWorker.workerRegistrationUpdated(event)` | `supported` | M4 SW 注册事件 | 注册事件可达（scope=http://127.0.0.1:18080/） |
| `ServiceWorker.unregister` | `supported` | M4 SW 注销 | unregister（scopeURL）后 getRegistrations()=0，注册清空 |
| `Network.getAllCookies` | `supported` | M5 storageState | cookies=0 |
| `Page.startScreencast` | `supported` | M6 录屏 | startScreencast(jpeg) 被接受，随后 stopScreencast |

## 2. 域 method 计数

| 域 | 声明 method 数 | 实测成功 | 域结论 | 证据 |
| :--- | ---: | ---: | :--- | :--- |
| `Accessibility` | 8 | 0 | `declared` | 协议声明 8 个 method，实测成功 0 个 |
| `Animation` | 10 | 0 | `declared` | 协议声明 10 个 method，实测成功 0 个 |
| `Audits` | 4 | 0 | `declared` | 协议声明 4 个 method，实测成功 0 个 |
| `BackgroundService` | 4 | 0 | `declared` | 协议声明 4 个 method，实测成功 0 个 |
| `Browser` | 17 | 2 | `supported` | 协议声明 17 个 method，实测成功 2 个 |
| `CSS` | 29 | 0 | `declared` | 协议声明 29 个 method，实测成功 0 个 |
| `CacheStorage` | 5 | 0 | `declared` | 协议声明 5 个 method，实测成功 0 个 |
| `Cast` | 6 | 0 | `declared` | 协议声明 6 个 method，实测成功 0 个 |
| `Console` | 3 | 0 | `declared` | 协议声明 3 个 method，实测成功 0 个 |
| `DOM` | 49 | 3 | `supported` | 协议声明 49 个 method，实测成功 3 个 |
| `DOMDebugger` | 10 | 0 | `declared` | 协议声明 10 个 method，实测成功 0 个 |
| `DOMSnapshot` | 4 | 0 | `declared` | 协议声明 4 个 method，实测成功 0 个 |
| `DOMStorage` | 6 | 0 | `declared` | 协议声明 6 个 method，实测成功 0 个 |
| `Database` | 4 | 0 | `declared` | 协议声明 4 个 method，实测成功 0 个 |
| `Debugger` | 32 | 0 | `declared` | 协议声明 32 个 method，实测成功 0 个 |
| `DeviceOrientation` | 2 | 0 | `declared` | 协议声明 2 个 method，实测成功 0 个 |
| `Emulation` | 29 | 1 | `supported` | 协议声明 29 个 method，实测成功 1 个 |
| `EventBreakpoints` | 2 | 0 | `declared` | 协议声明 2 个 method，实测成功 0 个 |
| `Fetch` | 9 | 5 | `supported` | 协议声明 9 个 method，实测成功 5 个 |
| `HeadlessExperimental` | 3 | 0 | `declared` | 协议声明 3 个 method，实测成功 0 个 |
| `HeapProfiler` | 12 | 0 | `declared` | 协议声明 12 个 method，实测成功 0 个 |
| `IO` | 3 | 0 | `declared` | 协议声明 3 个 method，实测成功 0 个 |
| `IndexedDB` | 9 | 0 | `declared` | 协议声明 9 个 method，实测成功 0 个 |
| `Input` | 12 | 1 | `supported` | 协议声明 12 个 method，实测成功 1 个 |
| `Inspector` | 2 | 0 | `declared` | 协议声明 2 个 method，实测成功 0 个 |
| `LayerTree` | 9 | 0 | `declared` | 协议声明 9 个 method，实测成功 0 个 |
| `Log` | 5 | 0 | `declared` | 协议声明 5 个 method，实测成功 0 个 |
| `Media` | 2 | 0 | `declared` | 协议声明 2 个 method，实测成功 0 个 |
| `Memory` | 10 | 0 | `declared` | 协议声明 10 个 method，实测成功 0 个 |
| `Network` | 33 | 5 | `supported` | 协议声明 33 个 method，实测成功 5 个 |
| `Overlay` | 28 | 0 | `declared` | 协议声明 28 个 method，实测成功 0 个 |
| `Page` | 59 | 7 | `supported` | 协议声明 59 个 method，实测成功 7 个 |
| `Performance` | 4 | 0 | `declared` | 协议声明 4 个 method，实测成功 0 个 |
| `PerformanceTimeline` | 1 | 0 | `declared` | 协议声明 1 个 method，实测成功 0 个 |
| `Profiler` | 9 | 0 | `declared` | 协议声明 9 个 method，实测成功 0 个 |
| `Runtime` | 23 | 1 | `supported` | 协议声明 23 个 method，实测成功 1 个 |
| `Schema` | 1 | 0 | `declared` | 协议声明 1 个 method，实测成功 0 个 |
| `Security` | 5 | 1 | `supported` | 协议声明 5 个 method，实测成功 1 个 |
| `ServiceWorker` | 13 | 2 | `supported` | 协议声明 13 个 method，实测成功 2 个 |
| `Storage` | 24 | 1 | `supported` | 协议声明 24 个 method，实测成功 1 个 |
| `SystemInfo` | 2 | 0 | `declared` | 协议声明 2 个 method，实测成功 0 个 |
| `Target` | 17 | 6 | `supported` | 协议声明 17 个 method，实测成功 6 个 |
| `Tethering` | 2 | 0 | `declared` | 协议声明 2 个 method，实测成功 0 个 |
| `Tracing` | 5 | 0 | `declared` | 协议声明 5 个 method，实测成功 0 个 |
| `WebAudio` | 3 | 0 | `declared` | 协议声明 3 个 method，实测成功 0 个 |
| `WebAuthn` | 12 | 0 | `declared` | 协议声明 12 个 method，实测成功 0 个 |

AC-2 要求的域：`Browser`、`Target`、`Page`、`DOM`、`Runtime`、`Input`、`Network`、`Fetch`、`Storage`、`Emulation`、`Security`。事件声明列于各域 JSON `events` 并以关键能力表中的 `declared` 状态展示，未触发不会标成实测支持。

## 3. 探测明细

| 探测 | 结果 | 耗时(ms) | 细节 |
| :--- | :--- | ---: | :--- |
| `browser.protocol` | ok | 0 | /json/protocol 声明 46 个域 |
| `Browser.getVersion` | ok | 0 | Browser= Protocol=1.3 |
| `Target.getTargets` | ok | 0 | targetInfos=1 |
| `Target.createTarget` | ok | 2 | targetId=20FBA680（about:blank） |
| `Target.attachToTarget(flatten=true)` | ok | 1 | flatten=true 返回 sessionId=3F0C9DF7 |
| `Target.setAutoAttach(flatten=true)` | ok | 1 | autoAttach=true/flatten=true 被接受；随后以 flatten=true 关闭并 detach 自动会话 |
| `Browser.setDownloadBehavior` | ok | 1 | allowAndName + 临时 downloadPath + eventsEnabled=true 被接受；随后恢复 default/eventsEnabled=false |
| `page.attach(flatten=false)` | ok | 0 | sessionId=69E71C96 |
| `Page.createIsolatedWorld` | ok | 2 | frameId=20FBA680 executionContextId=1 |
| `DOM.getDocument(pierce=true)` | ok | 0 | pierce=true 返回 root=#document childNodeCount=1 shadowRoots=0 |
| `DOM.performSearch` | ok | 2 | query=body resultCount=1 |
| `Page.printToPDF` | ok | 2 | 默认参数返回 base64 PDF 880 字节 |
| `Page.printToPDF(transferMode=ReturnAsStream)` | ok | 2 | transferMode=ReturnAsStream 被接受，stream=1 |
| `Page.setDownloadBehavior` | ok | 2 | behavior=allow + 临时 downloadPath 被接受；随后恢复 default（deprecated API） |
| `Network.getAllCookies` | ok | 36 | cookies=0 |
| `Runtime.evaluate` | ok | 1 | expression=1+1 → 2 |
| `Input.dispatchKeyEvent` | ok | 0 | keyUp(Shift) 被接受 |
| `Emulation.setDeviceMetricsOverride` | ok | 1 | 800x600/DPR1 被接受，随后 clearDeviceMetricsOverride |
| `Storage.getCookies` | ok | 0 | cookies=0 |
| `Security.enable` | ok | 0 | Security.enable 被接受，随后 disable |
| `Page.startScreencast` | ok | 1 | startScreencast(jpeg) 被接受，随后 stopScreencast |
| `Fetch.enable` | ok | 1 | Fetch.enable(urlPattern=*) 被接受，随后 Fetch.disable |
| `Page.setInterceptFileChooserDialog` | ok | 1 | enabled=true 被接受；随后恢复 enabled=false |
| `DOM.setFileInputFiles` | ok | 6 | 临时文件通过 objectId 写入成功，input.files.length=1；随后移除 input 并释放 objectId |
| `Page.getLayoutMetrics` | ok | 1 | contentSize=800.0x600.0（cssContentSize 优先，回退 contentSize） |
| `Page.captureScreenshot` | ok | 70 | viewport PNG 3249 字节；clip 16x16 + captureBeyondViewport=true 返回 132 字节 |
| `Target.createBrowserContext` | ok | 0 | browserContextId=F8B2D983 |
| `Target.createTarget@isolated` | ok | 3 | 隔离 context 内 targetId=47C2CEAA |
| `Target.closeTarget@isolated` | ok | 8 | 已关闭隔离 context 内的 target |
| `Target.disposeBrowserContext` | ok | 0 | browserContextId=F8B2D983 已销毁 |
| `Target.setAutoAttach(flatten=false)@browser` | fail | 0 | 预期失败：109 的 browser 级 auto-attach 只支持 flatten=true；错误：CDP 错误 (-32602): Only flatten protocol is supported with browser level auto-attach |
| `frames.createTarget` | ok | 2 | targetId=F0ED79FB |
| `Target.setDiscoverTargets` | ok | 0 | discover=true |
| `frames.navigate` | ok | 18 | http://127.0.0.1:18080/api.html |
| `frames.isolatedWorld` | ok | 36 | http://localhost:18081/oopif-child.html frameId=22C15C70 executionContextId=2 |
| `frames.attachedToTarget` | ok | 0 | Target.attachedToTarget(iframe)=1 urls=http://localhost:18081/oopif-child.html |
| `m4.Network.enable` | ok | 226 | enable 被接受；requestWillBeSent=5（api.html,oopif-child.html,check,sw.js,big.bin?size=4096）、responseReceived=5、loadingFinished=4、loadingFailed=0；页面 __apiState=done |
| `m4.Network.getResponseBody` | ok | 0 | requestId=29936.3（/sw.js）返回 body=283 字节 base64=false |
| `m4.Network.emulateNetworkConditions` | ok | 11 | latency/download/upload 数值被接受；offline=true 导航失败 errorText=net::ERR_INTERNET_DISCONNECTED；已恢复 neutral |
| `m4.Fetch.enable(patterns)+continueRequest` | ok | 286 | patterns=[{urlPattern:*/sw.js*, requestStage:Request}] 下仅 /sw.js 触发 requestPaused（文档未暂停）→ 109 支持服务端 pattern 过滤 |
| `m4.Fetch.fulfillRequest` | ok | 218 | 文档请求被 fulfill(200, text/html, body) 应答，页面呈现 #w7h-mock |
| `m4.Fetch.failRequest` | ok | 4 | BlockedByClient 生效：Network.loadingFailed errorText=net::ERR_BLOCKED_BY_CLIENT |
| `m4.Fetch.authRequired(Default)` | ok | 431 | authRequired 事件可达；continueWithAuth(Default) 放行 401，页面 __authXhrStatus=401 |
| `m4.Fetch.continueWithAuth(ProvideCredentials)` | ok | 219 | 文档 401 → ProvideCredentials(user/pass) → 200 #protected；Default 放行 401 形态已另行验证 |
| `m4.ServiceWorker.enable` | ok | 274 | 注册事件可达 scope=http://127.0.0.1:18080/ |
| `m4.Network.setBypassServiceWorker` | ok | 2 | bypass true/false 均被接受；行为级效果（请求绕过 SW）由 SPEC-054 E2E 验证 |
| `m4.ServiceWorker.unregister` | ok | 526 | unregister（scopeURL）后 getRegistrations()=0，注册清空 |

## 4. 结论与后续

- 实测成功 method：35 / 声明 method：541；探测成功 46 条、失败 1 条（失败也保留在矩阵里，不阻断退出）。
- 子会话命令在本探测器里通过 `Target.sendMessageToTarget`（flatten=false）发送；M2 已由 `internal/browser/cdp` 接管（sessionId 路由）。
- 跨域 iframe 只有真正跨 site 时才产生 OOPIF；用本机 loopback fixture 复测时给 chrome 加 `--site-per-process`（详见 ADR-001 证据）。
