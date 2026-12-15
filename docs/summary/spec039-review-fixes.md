# SPEC-039 代码审查与修复记录

审查日期：2026-12-15
审查范围：当前工作区 relative to `HEAD` 的 SPEC-039 代码、测试与文档改动（`internal/browser/core_adapter.go`、`internal/browser/page/engine.go`、`internal/tools/browser.go` 及对应测试）。

## 结论

原始实现存在 1 个生命周期阻断问题与 1 个白名单校验缺口，且 CSV 导出/下载读路径存在大段重复实现。修复后阻断项清零，相关测试通过；建议合入前让 CI 实际跑一遍 `e2e-browser`（本机已验证）。

## 问题与修复

### 阻断：关闭活动标签页后活动状态悬挂

- 位置：`internal/browser/core_adapter.go:1073`（`CoreTools.Tabs` 的 `close` 分支）、`internal/browser/core_adapter.go:1263`（`switchAfterActiveClose`）
- 问题：`close` 只调用 `Engine.ClosePage`，没有同步旧 `Manager.activeTarget` 与 `Manager.conn`。当被关闭的是当前活动标签页时，列表不再标记当前页，后续 `CorePage`/`browser_open` 仍引用已关闭 target，或在下一次 `CoreEngine` 发现旧连接失效后重启整个浏览器、丢失其余标签页。
- 触发证据：在修复前扩展 `TestBrowserTabsCoreContext`，关闭活动标签页后执行 `browser_tabs list`，输出缺少当前页 `*` 标记（测试失败）；`TestCoreE2ELegacyToolsAdapter` 增加 `CorePage` 断言。
- 修复：新增 `switchAfterActiveClose`，关闭活动页后依次选择剩余且通过白名单校验的标签页，调用 `switchLegacyGuard` 重建旧守卫连接并同步 `Manager.activeTarget`、`Engine.activeTarget`；没有可用页面时清空活动状态并关闭旧连接。

### 重要（C-01）：切换白名单依赖可能过期的缓存 URL

- 位置：`internal/browser/core_adapter.go:1156`（`validateTabURL`）、`internal/browser/core_adapter.go:1197`（`switchLegacyGuard`）
- 问题：`livePageURL` 在 `EvalJS("location.href")` 失败时回落到 `Page.URL()` 事件缓存，页面导航中或上下文销毁时可能读到旧的白名单内 URL，进而放行已导航到白名单外地址的标签页切换。
- 修复：`switchLegacyGuard` 在 `DiscoverTargets` 拿到目标的新鲜 URL 后再次执行 `validateTabURL`（`about:blank` 与旧语义一致放行），失败闭合；新增 `TestValidateTabURL` 覆盖白名单/非白名单与特殊协议。

### 维护性/死代码：旧 Manager 与 CoreTools 重复实现 CSV 与下载逻辑

- 位置：`internal/browser/manager.go:1215`、`internal/browser/manager.go:1243`、`internal/browser/manager.go:1248`；`internal/browser/core_adapter.go:1333`、`internal/browser/core_adapter.go:1445`、`internal/browser/core_adapter.go:1450`
- 问题：`ExportTablesCSV` 的表格选择、BOM/append/CSV 写入以及 `ListDownloads`/`CopyDownloadTo` 的目录过滤与路径校验在 `Manager` 和 `CoreTools` 各复制一份，后续容易分叉。
- 修复：抽取包级共用函数 `selectExportTable`/`writeTableCSV`、`listDownloads`/`copyDownloadTo`；`Manager` 与 `CoreTools` 只做薄委托。未向 `Manager` 新增字段或方法，旧 API 保留作兼容（AC-6）。

### 次要：原回归测试掩盖了活动标签关闭缺陷

- 位置：`internal/tools/browser_regression_test.go:225`、`internal/browser/core_adapter_legacy_tools_windows_test.go:16`
- 问题：原用例关闭 active tab 后只断言被关闭 ID 不再出现，没有断言其余页仍在、当前标记与 `CorePage` 仍可用，因而无法发现状态悬挂。
- 修复：补充上述断言。

## 运行验证

以下命令在 Windows/amd64 + Chromium 109 下执行；因受限沙箱无法启动浏览器进程，Chromium 相关测试在获准的沙箱外运行：

| 命令 | 结果 |
| :--- | :--- |
| `go test ./internal/tools -run TestBrowser -count=1`（`W7H_REQUIRE_BROWSER=1`） | ok，4.501s |
| `go test ./internal/tools -count=1` | ok，16.327s |
| `$env:W7H_REQUIRE_BROWSER='1'; go test ./internal/browser/... -count=1 -timeout 15m` | 全部包 ok（browser 52.683s、page 18.175s） |
| `go test -race ./internal/browser/page -run 'TestContext|TestEngineClosePage' -count=1` | ok，1.704s |
| `go test -race ./internal/browser -run "TestCoreE2ELegacyToolsAdapter|TestCoreTools|TestValidateTabURL" -count=1` | ok，2.976s |
| `go vet -unsafeptr=false ./...` | ok |
| `go build ./...` 与 `GOARCH=386 go build ./...` | 均 ok |
| `python scripts/check.py` | 退出码 0，forbidden 通过（41 条既有非阻断 review 项） |

## 未验证项与限制

- GitHub Actions 未实际触发；仅在本地完成上述验证。
- WebView2 侧按 SPEC-039 已知限制未复测。
- `browser_downloads` 仍为 M3 前的受控下载目录兼容读路径，未扩 core 接口。

## 恢复方法

本轮修复前的 5 个相关文件备份保存在 `C:\Users\zarak\AppData\Local\Temp\spec039-review-backup-20261215`；若需撤销本轮审查修复，可将备份文件复制回原路径后重新执行 `go test`。原始文件 SHA256（修复前）：

- `internal/browser/core_adapter.go`：`8BBC869D4CEE1C0F523819444EE017827EDC49395474FBF99472E8D4D3000376`
- `internal/browser/manager.go`：`1A710AF555D36D6DF0A9A3A79C6E92E6D6BADD9DB85208D0C6F2892D3ABFE2B3`
- `internal/tools/browser_regression_test.go`：`9E7C8CC99396793E43EABD07FB0C98AE7003DC8969A8BE0D22117635A053703E`
- `internal/browser/core_adapter_legacy_tools_windows_test.go`：`A4AB88AF5C5390891EE1A1EEECA80ED5D20818A01FD891E5AABC4DCA45F21387`
- `internal/browser/page/engine.go`：`3BCAF68AA996F61EC8AA451DF95B08B4CFEBF69BF9C104A3643F416821E9DE18`
