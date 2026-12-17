# CDP 能力矩阵 · chromium109

> 本文件由 `go run ./cmd/cdp_probe` 生成，是手工/按需运行的诊断产物，不参与自动化回归。

| 字段 | 值 |
| :--- | :--- |
| 引擎 | `chromium109` |
| 版本 | `HeadlessChrome/109.0.5414.0` |
| 调试地址 | `http://127.0.0.1:9222` |
| 探测模式 | `all` |
| 目标页 | `http://127.0.0.1:18080/oopif.html` |
| 协议版本 | `1.3` |
| 生成时间 | `2026-12-17T14:58:54+08:00` |

## 1. 关键能力结论

| 方法 | 结论 | 用途 | 证据 |
| :--- | :--- | :--- | :--- |
| `Target.createBrowserContext` | `supported` | M2 隔离上下文 | browserContextId=C8E2BBE2 |
| `Target.disposeBrowserContext` | `supported` | M2 上下文回收 | browserContextId=C8E2BBE2 已销毁 |
| `Target.createTarget` | `supported` | 多 Page / 新窗口 | targetId=DEE977A9（about:blank） |
| `Target.attachToTarget` | `supported` | session 路由 | flatten=true 返回 sessionId=8D6E50E1；随后 detachFromTarget |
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
| `Fetch.enable` | `supported` | M4 路由/拦截 | Fetch.enable(urlPattern=*) 被接受，随后 Fetch.disable |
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
| `Fetch` | 9 | 1 | `supported` | 协议声明 9 个 method，实测成功 1 个 |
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
| `Network` | 33 | 1 | `supported` | 协议声明 33 个 method，实测成功 1 个 |
| `Overlay` | 28 | 0 | `declared` | 协议声明 28 个 method，实测成功 0 个 |
| `Page` | 59 | 7 | `supported` | 协议声明 59 个 method，实测成功 7 个 |
| `Performance` | 4 | 0 | `declared` | 协议声明 4 个 method，实测成功 0 个 |
| `PerformanceTimeline` | 1 | 0 | `declared` | 协议声明 1 个 method，实测成功 0 个 |
| `Profiler` | 9 | 0 | `declared` | 协议声明 9 个 method，实测成功 0 个 |
| `Runtime` | 23 | 1 | `supported` | 协议声明 23 个 method，实测成功 1 个 |
| `Schema` | 1 | 0 | `declared` | 协议声明 1 个 method，实测成功 0 个 |
| `Security` | 5 | 1 | `supported` | 协议声明 5 个 method，实测成功 1 个 |
| `ServiceWorker` | 13 | 0 | `declared` | 协议声明 13 个 method，实测成功 0 个 |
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
| `Browser.getVersion` | ok | 1 | Browser= Protocol=1.3 |
| `Target.getTargets` | ok | 0 | targetInfos=1 |
| `Target.createTarget` | ok | 2 | targetId=DEE977A9（about:blank） |
| `Target.attachToTarget(flatten=true)` | ok | 1 | flatten=true 返回 sessionId=8D6E50E1 |
| `Target.setAutoAttach(flatten=true)` | ok | 2 | autoAttach=true/flatten=true 被接受；随后以 flatten=true 关闭并 detach 自动会话 |
| `Browser.setDownloadBehavior` | ok | 1 | allowAndName + 临时 downloadPath + eventsEnabled=true 被接受；随后恢复 default/eventsEnabled=false |
| `page.attach(flatten=false)` | ok | 0 | sessionId=F7937328 |
| `Page.createIsolatedWorld` | ok | 1 | frameId=DEE977A9 executionContextId=1 |
| `DOM.getDocument(pierce=true)` | ok | 1 | pierce=true 返回 root=#document childNodeCount=1 shadowRoots=0 |
| `DOM.performSearch` | ok | 2 | query=body resultCount=1 |
| `Page.printToPDF` | ok | 2 | 默认参数返回 base64 PDF 880 字节 |
| `Page.printToPDF(transferMode=ReturnAsStream)` | ok | 1 | transferMode=ReturnAsStream 被接受，stream=1 |
| `Page.setDownloadBehavior` | ok | 1 | behavior=allow + 临时 downloadPath 被接受；随后恢复 default（deprecated API） |
| `Network.getAllCookies` | ok | 64 | cookies=0 |
| `Runtime.evaluate` | ok | 2 | expression=1+1 → 2 |
| `Input.dispatchKeyEvent` | ok | 0 | keyUp(Shift) 被接受 |
| `Emulation.setDeviceMetricsOverride` | ok | 1 | 800x600/DPR1 被接受，随后 clearDeviceMetricsOverride |
| `Storage.getCookies` | ok | 0 | cookies=0 |
| `Security.enable` | ok | 1 | Security.enable 被接受，随后 disable |
| `Page.startScreencast` | ok | 1 | startScreencast(jpeg) 被接受，随后 stopScreencast |
| `Fetch.enable` | ok | 1 | Fetch.enable(urlPattern=*) 被接受，随后 Fetch.disable |
| `Page.setInterceptFileChooserDialog` | ok | 0 | enabled=true 被接受；随后恢复 enabled=false |
| `DOM.setFileInputFiles` | ok | 64 | 临时文件通过 objectId 写入成功，input.files.length=1；随后移除 input 并释放 objectId |
| `Page.getLayoutMetrics` | ok | 0 | contentSize=800.0x600.0（cssContentSize 优先，回退 contentSize） |
| `Page.captureScreenshot` | ok | 80 | viewport PNG 3249 字节；clip 16x16 + captureBeyondViewport=true 返回 132 字节 |
| `Target.createBrowserContext` | ok | 0 | browserContextId=C8E2BBE2 |
| `Target.createTarget@isolated` | ok | 2 | 隔离 context 内 targetId=484CC4BF |
| `Target.closeTarget@isolated` | ok | 5 | 已关闭隔离 context 内的 target |
| `Target.disposeBrowserContext` | ok | 1 | browserContextId=C8E2BBE2 已销毁 |
| `Target.setAutoAttach(flatten=false)@browser` | fail | 0 | 预期失败：109 的 browser 级 auto-attach 只支持 flatten=true；错误：CDP 错误 (-32602): Only flatten protocol is supported with browser level auto-attach |
| `frames.createTarget` | ok | 2 | targetId=077DB563 |
| `Target.setDiscoverTargets` | ok | 0 | discover=true |
| `frames.navigate` | ok | 37 | http://127.0.0.1:18080/oopif.html |
| `frames.isolatedWorld` | ok | 33 | http://localhost:18081/oopif-child.html frameId=1DFB75AF executionContextId=2 |
| `frames.attachedToTarget` | ok | 0 | Target.attachedToTarget(iframe)=1 urls=http://localhost:18081/oopif-child.html |

## 4. 结论与后续

- 实测成功 method：25 / 声明 method：541；探测成功 35 条、失败 1 条（失败也保留在矩阵里，不阻断退出）。
- 子会话命令在本探测器里通过 `Target.sendMessageToTarget`（flatten=false）发送；M2 已由 `internal/browser/cdp` 接管（sessionId 路由）。
- 跨域 iframe 只有真正跨 site 时才产生 OOPIF；用本机 loopback fixture 复测时给 chrome 加 `--site-per-process`（详见 ADR-001 证据）。
