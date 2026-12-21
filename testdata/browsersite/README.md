# browsersite fixture 页面

浏览器核心迭代（SPEC-017）用的离线测试站。由 `cmd/browsersite` 提供，只监听
loopback，不访问外网。

```powershell
go run ./cmd/browsersite -addr 127.0.0.1:18080 -alt 127.0.0.1:18081
```

## 页面

| 页面 | 用途 | 关键钩子 |
| :--- | :--- | :--- |
| `form.html` | 表单、点击、输入、选择器 | `#name` `#email` `#pwd` `#controlled` `#city` `#agree` `#color-*` `#notes` `#login-btn`(aria-label=登录, data-testid=login-btn) `#dblclick` `#rightclick` `#hover-target`/`#hover-menu` `#far-btn`（视口外）；`window.__events` `window.__lastEvent` `window.__moveXY` `window.__formState()` |
| `multipart.html` | 上传 | `#one`（单）`#many`（multiple）`#hidden-file`（display:none）`#upload-result`；`window.__uploadResult` |
| `download.html` | 下载 | `#dl-link`（20MB）`#dl-small`（1KB）`#dl-js`；`window.__triggerDownload(size,name)` |
| `pdf.html` | printToPDF / 全页截图 | 12 个 300px 区块（`#pdf-block-1..12`，固定高度保证 A4/Letter 4 页）、红色打印背景标记 `#pdf-background-marker`（文本 `PDF-BACKGROUND-045`） |
| `screenshot.html` | 全页 / 元素 / DPR 截图 | 1600px 高页面（视口 400×300 时高于视口）、固定元素 `#shot-target`（left:40px/top:120px/200×100）、底部标记 `#shot-marker`（top:1500px） |
| `shadow.html` | Shadow DOM | `#open-widget`（open root，`#shadow-open-btn`，`data-testid=shadow-open-btn`）、`#closed-widget`（closed root，`#shadow-closed-btn`，页面侧保留 `window.__closedRootRef()`） |
| `oopif.html` | 跨域 iframe / OOPIF | `#cross-frame` 指向 `{{ALT_ORIGIN}}/oopif-child.html`；默认主站为 `127.0.0.1`、子站为 `localhost`，确保跨站点而非仅跨端口，`#same-frame` 为同源对照 |
| `oopif-child.html` | 子页面（子资源） | `#child-text` `#child-input` `#child-btn`；`window.__childSubmitted` |
| `slow.html` | 慢加载 | `#late-btn` 在 1500ms 后插入；`window.__lateButtonReady` |
| `animated.html` | 动画稳定性 | `#mover` 800ms 位移；`#static-btn`；`window.__animationDone` |
| `blocked.html` | 遮挡 | `#overlay` 覆盖 `#target`；`window.__removeOverlay()` |
| `auth.html` | Basic Auth | `/auth/basic`、`/auth/check`；`#auth-check` `#auth-check-creds` |
| `api.html` | M4 网络事件与 API 桩（SPEC-049/056） | 加载时 fetch `/auth/check`（omit credentials）、`/sw.js`、`/download/big.bin?size=4096`、`/api/data` 并读完响应体；`#cross-frame` 指向 `{{ALT_ORIGIN}}/oopif-child.html`（OOPIF 载体）；`#api-refresh`；`window.__apiState` `window.__apiStatus` `window.__callApi()` |
| `secure.html` | 敏感字段脱敏 E2E（SPEC-056 AC-3） | 加载时带 `Authorization` fetch `/secure`（响应含 `Set-Cookie` 与 token/secret 字段）；`#secure-status`；`window.__secureState` `window.__secureStatus` |
| `sw.html` | Service Worker | `#sw-register` `#sw-unregister`；`window.__swState` |
| `canvas.html` | 画布像素 | `#board`；`window.__canvasPixel(x,y)` |
| `popup.html` | 新标签 | `#open-popup` → `window.open('/form.html?from=popup')` |
| `dialog.html` | alert/confirm/prompt | `#btn-alert` `#btn-confirm` `#btn-prompt`；`window.__confirmResult` `window.__promptResult` |
| `longpoll.html` | networkidle 反例（SPEC-025 AC-2） | 每 300ms XHR，500ms 静默窗口永不满足；`window.__longpollTicks` |
| `table.html` | 表格导出回归 | `#bugs`（4 列 5 行）+ `#pagination`（含"下一页"） |
| `context.html` | Context 隔离（Cookie / localStorage / cache / 权限） | `#ctx-value` `#ctx-write-cookie` `#ctx-write-local` `#ctx-write-both` `#ctx-refresh` `#ctx-cookie` `#ctx-local` `#ctx-permission`；`window.__contextProbe`（`writeCookie`/`writeLocal`/`writeBoth`/`refresh`/`snapshot`） |
| `emulation.html` | M5 仿真（viewport/DPR/touch/UA/语言/时区/媒体/权限/地理位置） | `<meta name="viewport">`；`#emu-box` 120×80；`window.__emuState` `window.__emuRefresh()` `window.__emuPermission(name)` `window.__emuGeo()`（返回 Promise） |
| `trace.html` | M6 Trace 采集与脱敏（动作/console/网络/DOM 敏感值，SPEC-070） | `#trace-action`、`#trace-pw`/`#trace-input`/`#trace-ta` 固定测试秘密值、`#trace-status`；点击后输出含 Authorization 的 console 并带 `token` 请求 `/m5/echo`；`window.__traceState` `window.__traceFetched` `window.__traceReady` |
| `visual.html` | M6 视觉回归（稳定整数像素布局，1px 位移检出） | `#visual-target` 160×100（left:40/top:30）、内部 `#visual-mark` 40×24（left:20/top:38）；`window.__visualShift(px)` 精确移动内部标记 `left += px`、`window.__visualShiftNow()`、`window.__visualReady` |
| `screencast.html` | M6 录屏帧捕获（rAF 持续动画，SPEC-070） | `#sc-box` 经 `transform`/背景色每帧变化；`window.__scReady` `window.__scFrames` `window.__scDone`（≥700ms 置真）`window.__scReset()` |
| `sensitive.html` | 敏感日志与失败产物脱敏（SPEC-047） | password/input/textarea 固定秘密值、`console.log('Authorization: Bearer …')`；`window.__sensitiveReady` |

## 服务端端点

| 端点 | 行为 |
| :--- | :--- |
| `GET /auth/basic` | 无凭据 401 + `WWW-Authenticate: Basic realm="browsersite"`；`user`/`pass` 通过后返回受保护页 |
| `GET /auth/check` | 同上，成功返回 `{"ok":true}` |
| `GET\|POST /api/echo` | 回显 `{method,url,headers(仅 X-*),body}`（CORS 全开，OPTIONS 预检 204）；SPEC-052 真机冒烟与 SPEC-056 api fixture 的最小种子 |
| `GET\|POST /api/data` | 返回 JSON `{ok,source,method,url,headers(仅 X-*),body,items[2]}`（CORS 全开，OPTIONS 204）；未知 `/api/*` 返回 404 JSON |
| `GET /api/large?size=N` | 返回 N 字节纯文本（默认 1200 KiB，>1MiB，供 HAR 截断断言；上限 4 MiB） |
| `GET /secure` | 需 `Authorization`（否则 401）；成功返回 `Set-Cookie: session_secret=…` 与 `{ok,user,token,api_secret}` 测试敏感字段（HAR 脱敏零明文断言） |
| `GET\|POST /m5/echo` | 回显 `{ok,method,url,headers(全量小写键),body}`（CORS 全开，OPTIONS 204）；供 M5 仿真的 UA/Accept-Language/Cookie HTTP 层断言 |
| `GET /download/big.bin?size=N` | 流式返回 N 字节（默认 20971520，上限 64MB），`Content-Disposition: attachment` |
| `POST /upload` | multipart 回显 `{"ok":true,"files":[{"name","size"}]}`；请求体超过 32MB 返回 413 |
| `GET /sw.js` | 最小 Service Worker 脚本；拦截 `/sw-marker` 返回 `sw-hit`（绕过 SW/注销后由网络返回 `network-hit`） |
| `GET /sw-marker` | 返回 `network-hit`，供 SW bypass/unregister 行为断言 |
| `GET /favicon.ico` | 204，避免控制台 404 噪音 |

## 约束

- 两个监听地址必须是 loopback（`127.0.0.1` / `localhost` / `::1`），否则启动即报错。
- 端口被占用直接失败，不静默换端口（跨域 origin 变化会让断言失效）。
- `-root` 可指向别处的页面目录；默认自动向上查找 `testdata/browsersite`。
- 页面不得引用外网资源（`cmd/browsersite` 的单测会检查）。
