# 依赖审计（Go 模块，2026-12-18）

审计时间：2026-12-18
工具：`go run ./cmd/depguard -json`、`go list -m all`、`go mod graph`
结论：**10 个直接依赖全部为纯 Go/Windows 系统调用，无 CGO，Go 1.20 可构建；无需裁剪。**

## 总览

| 指标 | 数值 |
| --- | --- |
| `go list -m all` 模块数 | 26（含主模块与测试/工具链传递依赖） |
| `go.mod` 直接依赖 | 10 |
| `go.mod` 间接依赖 | 6 |
| `go mod graph` 边数 | 51 |

## 直接依赖

| 模块 | 版本 | 许可证 | 用途 | Win7 影响 |
| --- | --- | --- | --- | --- |
| `go.etcd.io/bbolt` | v1.3.8 | MIT | 会话/索引/任务队列的嵌入式 KV | 纯 Go，无 CGO，Win7 可用 |
| `github.com/alexbrainman/sspi` | v0.0.0-20250919150558 | BSD-3-Clause | NTLM/Negotiate 企业代理转发桥 | 只调用 Win7 已有的 SSPI，无新 DLL |
| `github.com/jchv/go-webview2` | local fork | MIT | WebView2 宿主（Win32/COM） | 随包 Fixed 109；无系统 Evergreen |
| `github.com/richardlehane/mscfb` | v1.0.4 | Apache-2.0 | 旧版 `.xls`/`.doc` OLE 复合文档读取 | 纯 Go |
| `github.com/tetratelabs/wazero` | v1.7.3 | Apache-2.0 | 纯 Go WASM 运行时（`internal/pluginwasm`） | 无 CGO；Go 1.20；v1.6.0 已过 Win7 spike，2026-12-18 按 ADR-016 升级到 v1.7.3（amd64/386 构建通过，Win7 复验待 release gate） |
| `github.com/xuri/excelize/v2` | v2.9.0 | BSD-3-Clause | `.xlsx` 读写、公式与图表 | 纯 Go |
| `golang.org/x/image` | v0.18.0 | BSD-3-Clause | 图片缩放、字体/栅格辅助 | 纯 Go |
| `golang.org/x/net` | v0.35.0 | BSD-3-Clause | HTTP/2、代理、IDNA | 纯 Go |
| `golang.org/x/sys` | v0.30.0 | BSD-3-Clause | Windows syscall 封装（Win32/WebView2/Job 等） | 纯 Go 绑定 |
| `golang.org/x/text` | v0.22.0 | BSD-3-Clause | GBK/UTF-16 编码、宽度计算 | 纯 Go |

## GDI / Canvas 依赖

v3.0.0 移除了自绘 GDI UI，`tdewolff/canvas` 及其 textlayout/freetype 传递依赖已从
`go.mod`/`go.sum` 删除。当前 UI 由 WebView2 渲染；`golang.org/x/image` 仅保留给图片工具使用。
完整包额外携带 WebView2 Fixed 109 Chromium 运行时（见上一节），因此不再是零依赖/单文件。

## 间接依赖与依赖链

`go mod graph` 共 51 条边；GDI 时期的 canvas/textlayout/freetype 链已删除：

```text
win7harness
  -> go.etcd.io/bbolt
  -> github.com/alexbrainman/sspi
  -> github.com/jchv/go-webview2 (local fork)
  -> github.com/richardlehane/mscfb
  -> github.com/tetratelabs/wazero
  -> github.com/xuri/excelize/v2
  -> golang.org/x/{image,net,sys,text}
```

说明：

- 没有 `vendor/`；`go-webview2` 通过本地 `replace` 指向 `third_party/go-webview2`。
- 所有 Go 模块的 `go` 指令 ≤ 1.20，未触发 Go 1.21+ 的构建约束。
- WebView2 是随包的第三方二进制运行时，不属于 Go module，但仍是完整包的硬依赖。

## 复现命令

```bash
go run ./cmd/depguard -json
go list -m all | wc -l
go mod graph | wc -l
go mod why -m go.etcd.io/bbolt
go mod why -m github.com/alexbrainman/sspi
go mod why -m github.com/jchv/go-webview2
```

## 结论

1. 没有需要替换或裁剪的直接 Go 依赖。
2. 没有 CGO 依赖；Go 程序本体仍是静态链接的 Windows exe，但**完整发行包不是单文件、也不是零依赖**。
3. 自 v3.0.0 起，完整的 Win7 安装包/整合包随包分发 WebView2 Fixed 109 Chromium 运行时（x64/x86），它是第三方二进制，不计入 Go module 审计。GDI 回退已移除，因此运行时缺失时 GUI 不能启动。
4. `tdewolff/canvas` 随 GDI 界面一并移除；当前只保留 `golang.org/x/image` 供图片工具使用。
5. 插件系统复用现有 MCP/Go 依赖；WASM 沙箱按 ADR-014 新增了纯 Go 的 `wazero`（Apache-2.0），已过 `depguard`、Go 1.20 与 amd64/386 构建。插件本身是外部程序，不计入本审计。

## WebView2 运行时例外

| 项目 | 事实 |
| --- | --- |
| 版本 | Fixed `109.0.1518.78`（Win7 最后可用版本） |
| 分发 | 随安装包/整合包，不依赖系统 Evergreen |
| 体积 | x64 运行时约 465 MB；整合包下载约 0.7 GB，安装约 0.9 GB |
| 安全 | 109 已冻结，不能视为持续获得安全更新的浏览器 |
| 构建 | `build\build-release.ps1 -WebView2`；Release workflow 必须先 fetch 再构建 |
