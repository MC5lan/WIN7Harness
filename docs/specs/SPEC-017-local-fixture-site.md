---
id: SPEC-017
title: 提供本地 fixture 测试站覆盖 M0–M5 关键场景
status: done
priority: P1
depends-on: []
source:
  - docs/browser-core-requirements.md#FR-0.5
owner: unassigned
---

# SPEC-017: 提供本地 fixture 测试站覆盖 M0–M5 关键场景

## 背景

现有测试依赖真实内网站点（`internal/browser/e2e_windows_test.go` 走 `TestRealWebView2IntranetE2E`），无法稳定验证跨域 iframe、Shadow DOM、上传下载、Auth、Service Worker。M1 的 30 个 fixture 也必须有稳定宿主。

## 范围

- 包含：
  - `cmd/browsersite`：两个监听端口（默认 `:18080` / `:18081`，第二个用于跨域 iframe），`-addr`/`-alt`/`-root` 参数
  - `testdata/browsersite/` 页面：`form.html`、`multipart.html`、`download.html`、`pdf.html`、`shadow.html`、`oopif.html`、`slow.html`、`animated.html`、`blocked.html`、`auth.html`、`sw.html`、`canvas.html`、`popup.html`、`dialog.html`、`table.html`
  - 最小服务端行为：`/auth/basic` 返回 401 + `WWW-Authenticate`；`/download/big.bin` 流式 20MB；`/upload` 回显文件名与字节数；`/sw.js` 注册用的 Service Worker 脚本
- 不包含：自动化断言（SPEC-028）、TLS/证书场景（M5 之后）、真实第三方资源

## 验收标准

- [x] AC-1：`go run ./cmd/browsersite` 后 15 个页面全部可打开，浏览器控制台无报错
- [x] AC-2：`oopif.html` 通过 `127.0.0.1:18081` 嵌入跨域 iframe，能读到 iframe 内元素文本（手动或脚本）
- [x] AC-3：`shadow.html` 同时含 open 与 closed shadow root，closed 内至少 1 个可交互按钮
- [x] AC-4：`/upload` 回显 `files: [{name,size}]`；`download.html` 触发的下载完成后文件大小等于声明值
- [x] AC-5：`auth.html` 触发 Basic 401，正确凭据后进入受保护页
- [x] AC-6：`table.html` 的分页表格与现有 `browser_export_table` 导出路径兼容（导出 CSV 行数正确）
- [x] AC-7：测试站只监听 `127.0.0.1`，默认拒绝外部访问；无外网依赖

## 技术说明

- 只用标准库 `net/http`，不引第三方。
- 静态文件从 `testdata/browsersite` 读，支持 `-root` 覆盖，便于日后在 `selftest` 中复用同一目录。
- 页面需稳定可断言：元素 id 固定、慢加载页固定延迟 1500ms、动画页固定 800ms 位移、遮挡页遮罩可被 JS 移除（`#overlay.remove()`）。
- 端口被占用时报错退出，不要静默换端口（否则跨域 origin 变化会破坏 fixture 断言）。

## 依赖与风险

- 依赖：无（可与 SPEC-015 并行）
- 风险：Service Worker 在 Chromium 109 对 `127.0.0.1` 是否允许非安全上下文——不允许则该页改用 `localhost` 域名并记录

## 验证方式

```powershell
go run ./cmd/browsersite -addr :18080 -alt :18081
# 另开终端
curl -I http://127.0.0.1:18080/form.html
curl -i -u user:pass http://127.0.0.1:18080/auth/basic
go test ./cmd/browsersite/... -count=1
```

## 实现记录

### 改动

| 文件 | 说明 |
| :--- | :--- |
| `cmd/browsersite/main.go` | 新增。`-addr`/`-alt`/`-root`；loopback 校验（拒绝 `0.0.0.0`/空 host/非环回 IP）；端口占用直接报错；双 `http.Server` + `signal.NotifyContext` 优雅退出；静态页 `{{ALT_ORIGIN}}` 注入（每个监听器视角不同）；`/auth/basic`、`/auth/check`、`/download/big.bin`、`/upload`、`/sw.js`、`/favicon.ico`(204) |
| `cmd/browsersite/main_test.go` | 新增。17 个用例：15 页 200、跨域注入、shadow 双根、Basic 401/200、上传回显、下载字节数、越界与非法参数、路径穿越不外泄、方法限制、loopback 黑白名单、无外网资源、表格结构、时间常量 |
| `testdata/browsersite/*.html` | 新增 16 个页面（15 个 fixture + `oopif-child.html`），全部带稳定 id 与 `window.__*` 冲锚 |
| `testdata/browsersite/README.md` | 新增。页面/端点/约束说明，供 M1–M5 查表使用 |

页面隔离设计：每页只用内联 `<script>`/`<style>`，不引用任何外部 CDN；`oopif.html` 用 `{{ALT_ORIGIN}}` 占位，由服务端按监听器替换，保证两个 origin 真实不同源。

### 验证

| 命令 | 结果 |
| :--- | :--- |
| `go build ./...` | 通过 |
| `GOARCH=386 go build ./...` | 通过 |
| `go vet ./cmd/browsersite/...` | 通过 |
| `go test ./cmd/browsersite/... -count=1` | `ok` 17/17 通过 |
| `python scripts/check.py` | `forbidden 检查通过`，新增文件无 review 项 |

手工/浏览器证据：

- 启动真实 exe，`Invoke-WebRequest` 遍历 15 页全部 200；`/oopif.html` 内容含 `http://127.0.0.1:18081/oopif-child.html`，`18081/oopif-child.html` 200。
- `curl -F one=@a.txt -F two=@b.txt http://127.0.0.1:18080/upload` → `{"files":[{"name":"a.txt","size":5},{"name":"b.txt","size":10}],"ok":true}`。
- `curl /download/big.bin?size=2048` → `Content-Disposition: attachment; filename="big.bin"`、`Content-Length: 2048`、落盘 2048 字节。
- 无凭据 `/auth/basic` → 401 + `WWW-Authenticate: Basic realm="browsersite"`；`-u user:pass` → 200。
- `Get-NetTCPConnection -LocalPort 18080,18081` → 只有 `127.0.0.1` 两个监听项（AC-7）。
- Chrome headless + CDP（`Runtime.exceptionThrown` / `Log.entryAdded(level=error)`）逐页打开 15 页：无异常、无 error 日志（AC-1）。发现的唯一噪音是 `/favicon.ico` 404，已改为 204 并加单测。
- AC-6：临时用 `internal/browser.Manager`（`engine=chrome`，本机 Chrome 158）打开 `table.html` 并走 `ExportTablesCSV`，得到 `rows=5 headers=[编号 标题 状态 负责人]`，CSV 含 `BUG-003`。临时测试文件运行后已删除，未留在仓库。

### CI

未改动 `.github/workflows/`：现有 `ci.yml` 的 `build` job（ubuntu-22.04，amd64/386 `go build ./...`）与 `test` job（windows-2022 `go test ./... -count=1 -timeout 15m`）已覆盖本票据的编译与测试命令，`cmd/browsersite` 会被自动纳入。本地校验通过，未在 GitHub 上实际运行。

### 未决问题

- [ ] 是否需要 HTTPS（自签）端口以覆盖 `IgnoreCertErrors` 现有行为 — 建议 M5 前再加
- [x] 是否把该命令纳入 `selftest` 常规 case（Q6，2026-12-21 关闭）：保留 `cmd/browsersite` 为长期 fixture 站供 E2E/`win7_validation.ps1 -BrowserSmoke` 使用；selftest 使用内嵌 `httptest` 最小页面，不直接启动该命令
- [ ] Chromium 109 上 `127.0.0.1` 注册 Service Worker 的行为待 SPEC-016 联调确认（现代 Chrome 将 127.0.0.1 视为可信来源，可注册）
