# 交接：SPEC-021~026 代码审查与缺陷修复（CI 正式跑浏览器 E2E）

> 写于 2026-12-13 00:10 ｜ 会话 `ses_d953d7adaffe0tRZaBwUhryTzD` ｜ 仓库 `WIN7Harness`（相对根 `.`）｜ 分支 `spec-021-026` ｜ 状态 `已完成待验收（工作区未提交）`

## 一句话现状

对 SPEC-021~026 实现的审查结论（2 阻断 / 8 重要 / 11 次要）**已全部修复**，并新增 `e2e-browser` CI job 让浏览器 E2E 真正执行（缺运行时/出现任何 skip/关键用例没跑都会红）。本机（Chromium 109 在 `third_party/chromium109/runtime/1070054/x64`）实测：单测、race、amd64/386 构建全绿，E2E `pass=19 skip=0 fail=0`。改动全部留在工作区，**未 commit / 未 push**。

## 下一步第一件事

1. 先在真实 GitHub PR 上验证新增的 `e2e-browser` job（本地无法验证 GH 缓存与 runner 行为）；推送后确认该 job 出现且不 skip。
   ```powershell
   # 本地等价命令（先设置运行时，再跑 CI 同款门禁）
   $env:WIN7H_CHROMIUM109_DIR = "$PWD\third_party\chromium109\runtime\1070054\x64"
   $env:W7H_REQUIRE_BROWSER = "1"
   go test ./internal/browser/... -count=1 -timeout 20m -v -json `
     -run 'TestCoreE2E|TestRealChromium109Open|TestLaunch|TestFormatSnapshot|TestSnapshot' |
     Tee-Object -FilePath e2e.jsonl
   # 期望：19 个 pass、0 个 skip、0 个 fail
   ```

## 已完成（含证据）

本轮改动分两类：**A. 审查修复**（本会话新增）；**B. 分支原有未提交实现**（SPEC-021~026 初版，非本会话）。以下只列 A。

| # | 代码项 | 入口 | 证据 |
| :-- | :--- | :--- | :--- |
| 1 | CI 新增 `e2e-browser` job：缓存运行时（key 跟随 fetch 脚本 hash）、零 skip 门禁、10 个关键用例必须出现 pass、失败上传日志 | `.github/workflows/ci.yml:180` | 本机同款命令 `pass=19 skip=0 fail=0`；YAML 已用 PyYAML 解析通过 |
| 2 | 缺运行时不再静默 skip：`W7H_REQUIRE_BROWSER=1` 时 `Fatalf` | `internal/browser/core_e2e_windows_test.go:27`、`internal/browser/e2e_chromium109_windows_test.go:23`、`internal/browser/chromium/launch_test.go:35` | 代码路径 + CI env（ci.yml:222） |
| 3 | 去掉 E2E 墙钟顺序断言（实测 `load=48ms < dcl=55ms`），改 readyState 状态断言；事件等待放宽到 10s | `internal/browser/core_e2e_windows_test.go:534` | `go test ... TestCoreE2ENavigation` 日志 |
| 4 | 阻断 B1：`InspectTarget` 的 selector 改走选择器引擎（新增 `describeTarget`），不再用 `document.querySelector` 解析 `role=/text=/testid=/xpath=`；目标不存在 fail closed | `internal/browser/manager.go:678`、`internal/browser/locator/inject.js:546` | E2E `TestCoreE2EInspectAndPrecedence` PASS |
| 5 | 阻断 B2：目标优先级唯一实现 `element > selector > x/y`，守卫与执行共用 | `internal/browser/core_adapter.go:359`（定义）、`internal/browser/manager.go:604` 与 `core_adapter.go:372`（调用） | 同上 E2E：同时传两者只点 element |
| 6 | 重要 I1：`text=` 只保留最深匹配（JS + Go 离线匹配器），注入版本升 v2 | `internal/browser/locator/inject.js:10,282`、`internal/browser/locator/match_test.go` | `TestCoreE2ESelectors` 断言 `text=登录` Count=1 且点到 `login-btn` |
| 7 | 重要 I2：guard 读实时配置（独立锁，不抢 `m.mu`）；Engine 支持动态 `GuardPolicy` | `manager.go:383,438`、`internal/browser/page/engine.go:71,91`、`core_adapter.go:237,246` | `TestManagerGuardSnapshotFollowsConfig`、`TestProtocolPageGuardReadsLatestPolicy` PASS |
| 8 | 重要 I3：编号元素保存作用域链（frame/shadow），校验与动作在同一作用域；testid/id 查不到不再跳过校验 | `internal/browser/core/locator.go:134,151`、`snapshot.go:410,530,571`、`core_adapter.go:564` | `TestCoreE2EElementRefMissingTestIDFailsDetached`、`TestCoreE2EShadowScopeLocator` PASS |
| 9 | 重要 I4：显式 `Timeout` 为两阶段共享总预算（sleep 夹剩余预算） | `internal/browser/page/locator_actions.go:64,184` | `TestProtocolActionTimeoutIsSharedBudget` PASS（≤420ms，原先 2×） |
| 10 | 重要 I5：读操作 `AttachedOnly`（可读隐藏元素、不滚屏） | `internal/browser/locator/actionability.go:44`、`locator_actions.go:624,641` | `TestProtocolReadsHiddenElementWithoutScroll` PASS |
| 11 | 重要 I6：点击错误分类，不再一律 `detached` | `locator_actions.go:260` | `TestProtocolClickPreservesPermanentInputError` / `TestProtocolClickClosedConnectionIsDetached` PASS |
| 12 | 重要 I7：跨 frame 动作 fail closed（`unsupported_capability`），不发鼠标事件 | `internal/browser/page/page.go:817`、`locator_actions.go:49`、`core_adapter.go:538` | `TestProtocolFrameActionFailsBeforeInput`、`TestCoreE2EFrameElementRefFailsClosed` PASS（新增 `testdata/browsersite/frame.html` 同 id 孪生） |
| 13 | 重要 I8：page 连接上限 3（+Manager 1 条），active/owned 不淘汰，其余 LRU 只断 WS、不关用户标签 | `internal/browser/page/engine.go:21,274,351` | `internal/browser/page/engine_limit_test.go` 5 个用例 PASS；MultiPage/ParallelPages/Tabs E2E PASS |
| 14 | 次要清理：删死代码（`loadFired/dclFired/navEpoch`、`dispatchChar`）；`match.go`/`stable.go` 改 `_test.go` 不进二进制 | `internal/browser/page/page.go`、`page/keys.go`、`locator/match_test.go`、`locator/stable_test.go` | `go build ./...` 通过；`match.go` 非测试引用已为 0 |
| 15 | 次要：JS/Go 自动 id 正则对齐；snapshot 复用引擎 `roleOf` | `inject.js:299`、`snapshot.go:371` | `TestStableSelector`、`TestFormatSnapshotSelectors` PASS |
| 16 | 次要：事件与 dialog handler recover（panic 不崩进程） | `internal/browser/page/page.go`（`dispatchLoop`/`handleDialog`） | `TestProtocolEventHandlerPanicDoesNotStopDispatch`、`TestProtocolDialogHandlerPanicDismisses` PASS |
| 17 | 次要：`pickMatch` 越界立即 detached；无历史记录改 `navigation_failed`；back/forward 走 `GoBack/GoForward` | `locator_actions.go`、`page.go`（history）、`core_adapter.go:431,497` | `TestProtocolNthOutOfRangeReturnsDetached`、`TestProtocolHistoryUsesCDPNavigation` PASS |
| 18 | 次要：`Scroll` 滚元素自身（`scrollElement`，attached-only） | `locator_actions.go:464`、`inject.js:422` | `TestProtocolScrollUsesElementScroll` PASS |
| 19 | 次要：关闭 target 保留状态码/正文/双错误 | `manager.go`（Tabs close）、`core_adapter.go`（CloseTarget） | `go build` + `TestCoreE2ETabs` PASS |
| 20 | 文档：7 张票追加「修订（2026-12-12 复查）」；索引去 BOM、补换行、登记 CI gate | `docs/specs/SPEC-020..026`、`docs/specs/browser-core-index.md` | `git diff --check` 干净 |
| 21 | 新增测试底座（可 Linux 运行） | `internal/browser/page/protocol_test.go`（20 例）、`engine_limit_test.go`（5 例）、`internal/browser/core_adapter_guard_test.go`（3 例）、`internal/tools/browser_act_guard_test.go`（5 例） | 见「验证命令」全部通过 |

**改动文件清单（本轮 A 部分）**

- 配置/文档：`.github/workflows/ci.yml`、`docs/specs/SPEC-020…026*.md`、`docs/specs/browser-core-index.md`
- 生产代码：`internal/browser/manager.go`、`internal/browser/core_adapter.go`、`internal/browser/core/locator.go`、`internal/browser/page/{page.go,engine.go,locator_actions.go,keys.go}`、`internal/browser/locator/{inject.go,inject.js,actionability.go}`、`internal/browser/snapshot.go`（作用域+roleOf）、`internal/tools/browser.go`
- 文件重命名：`internal/browser/locator/match.go → match_test.go`、`stable.go → stable_test.go`
- 新增：`internal/browser/page/{protocol_test.go,engine_limit_test.go}`、`internal/browser/core_adapter_guard_test.go`、`internal/tools/browser_act_guard_test.go`、`testdata/browsersite/frame.html`
- E2E 测试：`internal/browser/core_e2e_windows_test.go`、`e2e_chromium109_windows_test.go`、`chromium/launch_test.go`

> 分支原有未提交实现（非本轮）：`core/locator.go` 解析器、`core/fake/fake.go`、`core/engine.go`、`snapshot.go` 的 role/name/testid、`locator/*`、`page/*`、`core_e2e_windows_test.go` 初版、`testdata/browsersite/{popup,shadow,longpoll}.html`、6 张票的初版实现记录。

## 待办

- [ ] **在真实 PR 上验证 `e2e-browser` job** — 入口 `.github/workflows/ci.yml:180`；预期：job 出现、缓存命中时约 2–3 分钟、`skip=0`；验证：PR 检查列表 + job 日志中的「E2E 通过：N 个用例，0 skip」。
- [ ] **复核 depguard** — 本机 `go run ./cmd/depguard` 因到 `proxy.golang.org` TLS 超时失败（`go list -m all` 拉不到 `.info`）；本次零新增依赖，需在有网环境跑一次：`go run ./cmd/depguard`。
- [ ] **确认 `docs/specs/SPEC-027-failure-artifacts.md` 的 `status: draft → ready` 是否有意** — 该改动不是本会话做的（mtime 2026/12/12 23:19），若是误改请回退为 `draft`。
- [ ] **SPEC-026 AC-7（WebView2）复测** — 需要 Fixed 109 WebView2 运行时；未勾选，不要提前标 done。
- [ ] **决定是否收窄 CI 触发范围** — 当前 `e2e-browser` 每个 PR 都跑；若分钟数吃紧，可加 `dorny/paths-filter` 只在 `internal/browser/**`、`testdata/browsersite/**`、`scripts/fetch_chromium109.ps1` 变更时运行。

## 关键决策

- **新增 `W7H_REQUIRE_BROWSER` 而不是删掉 skip**：开发机仍要能无运行时跑单测；CI 用环境变量把 skip 变成 fail。
- **CI 零 skip + 关键用例白名单双保险**：只查 skip 无法发现"正则写错导致一个测试都没跑"，所以额外要求 10 个测试名出现 `Action=pass`。
- **`text=` 采用 Playwright 的"最深匹配"语义**：否则 html/body/容器都命中，严格模式首个匹配是 `<html>`，错误 hint 还会引导用户用 `first()` 点到整页。
- **跨 frame 动作 fail closed 而非补坐标**：完整换算涉及嵌套 frame、border offset、frame 滚动与 transform，留 M2；M1 宁可报 `unsupported_capability` 也不误点。
- **连接上限只断 WS，不 `Target.closeTarget`**：自动化不能替用户关标签页；被淘汰页面保留 `known`，避免 discovery 反复回连。
- **显式 `Timeout` 视为总预算**：与 Playwright 一致；零值仍走引擎的 Locator/Action 分阶段默认值，避免把所有默认动作突然压成一个预算。

## 坑（不要重踩）

- **E2E 墙钟顺序断言必抖** → 实测 `load(48ms) < dcl(55ms)`；改状态断言（readyState），确定性顺序放协议测试。
- **`data/summary` 里不要写绝对路径**；仓库根用 `.`。
- **旧页面注入 v1 不会自动升级** → 本轮已把 `inject.js` 的 `VERSION` 与 Go `locator.Version` 同步到 2，改脚本必须两边一起改，否则幂等跳过导致新函数缺失。
- **`document.querySelector` 不能校验 shadow/iframe 元素** → 必须走 `LocatorScoped` + `Scope`；主文档同构元素会造成静默点错（已加 `frame.html` fixture 防回归）。
- **PowerShell `Set-Content -Encoding utf8` 会写 BOM** → 改 Go/Markdown 时用 `[System.IO.File]::WriteAllText(..., UTF8Encoding($false))`；`browser-core-index.md` 曾因此带 BOM。
- **`go test -json` 的 skip 事件需要逐行解析**（`Action=skip`），不要 grep 文本「SKIP」——包级输出格式不稳定。
- **`internal/selftest` 本机 FAIL 与本次无关**：`x509: "卡门卡斯特" cannot be encoded as an IA5String`（机器名中文），不要试图修它。

## 外部状态

- 服务：无（E2E 用 `httptest` 起本地 fixture 站）。
- 后台任务：无。
- 依赖/凭据：E2E 需要 Chromium 109 运行时，路径 `third_party/chromium109/runtime/1070054/x64/chrome.exe`（已被 `.gitignore` 忽略）；或设 `WIN7H_CHROMIUM109_DIR`。
- 未提交改动：`git status --short` 显示 24 个已跟踪修改 + 9 项未跟踪（含两个新目录），未 commit/push。

## 验证命令

```powershell
# 1. 构建（amd64 + 386）
go build ./...; $env:GOARCH='386'; go build ./...; Remove-Item Env:GOARCH

# 2. 静态检查
gofmt -l internal/browser internal/tools
go vet ./internal/browser/... ./internal/tools
git diff --check

# 3. 单测（无需浏览器）
go test ./internal/browser/core/... ./internal/browser/locator ./internal/browser/page ./internal/tools -count=1

# 4. race
go test -race ./internal/browser/page ./internal/browser/locator -count=1

# 5. 浏览器 E2E（CI 同款，零 skip）
$env:WIN7H_CHROMIUM109_DIR = "$PWD\third_party\chromium109\runtime\1070054\x64"
$env:W7H_REQUIRE_BROWSER = "1"
go test ./internal/browser/... -count=1 -timeout 20m -v -json `
  -run 'TestCoreE2E|TestRealChromium109Open|TestLaunch|TestFormatSnapshot|TestSnapshot'

# 6. Linux 可移植性（协议测试要能跨平台编译）
$env:GOOS='linux'; go vet ./internal/browser/page ./internal/browser/locator ./internal/browser/core/...; Remove-Item Env:GOOS
```

本次实测结果：构建 0；gofmt 空；vet 0；`core/locator/page/tools` 全 ok；race ok；E2E `pass=19 skip=0 fail=0`；Linux vet 0；`git diff --check` 0。

## 事实 / 推断 / 未知

- **事实**：E2E 19 个用例真实执行且全通过（含 `TestRealChromium109Open`、`TestLaunchReportsVersionAndCloses`）。
- **事实**：`go run ./cmd/depguard` 本机失败仅因网络（`TLS handshake timeout` 拉模块元数据），不是代码问题。
- **推断**：`e2e-browser` 在 GitHub windows-2022 上可跑通——依赖与 fixture 均已本机验证，但 GH runner 的缓存/沙箱行为未实测。
- **未知**：WebView2 Fixed 109 下的行为（AC-7 未复测）；真实企业页面上 `role=/text=` 的命中质量（fixture 只覆盖基础形态）。

## 相关文件

- `.github/workflows/ci.yml` — 新增 `e2e-browser` job（缓存/零 skip/关键用例校验）
- `internal/browser/manager.go` — `inspectSelector`、目标归一化、guard 实时状态、Tabs 关闭错误
- `internal/browser/core_adapter.go` — `normalizeActRequest`、Engine 动态 policy、`LocatorScoped`、作用域校验、back/forward、CloseTarget
- `internal/browser/page/{page.go,engine.go,locator_actions.go}` — 共享超时预算、读操作、错误分类、连接上限与 LRU、frame fail closed
- `internal/browser/locator/{inject.js,inject.go,actionability.go}` — v2 注入、最深 text 匹配、scope 解析、`scrollElement`、`describeTarget`
- `internal/browser/core/locator.go` — `ScopeStep` 与 `Selector.Scope`
- `internal/browser/snapshot.go` — 记录 frame 作用域链、复用引擎 roleOf
- `internal/tools/browser.go` — selector schema、`confirmBrowserWrite`
- `internal/browser/page/protocol_test.go`、`engine_limit_test.go`、`core_adapter_guard_test.go`、`internal/tools/browser_act_guard_test.go` — 新增测试
- `internal/browser/core_e2e_windows_test.go` — 新增 4 个 E2E + 宽松时间断言
- `docs/specs/browser-core-index.md`、`docs/specs/SPEC-020..026*.md` — 修订记录与状态
- `docs/browser-core-requirements.md` — FR-1.x 需求来源（未改）

## 第二轮复核修正（2026-12-13）

- **实际工作区**：本轮开始时为 25 个已跟踪修改 + 10 项未跟踪（8 个文件 + `internal/browser/locator/`、`internal/browser/page/` 两个新目录）；SPEC-027 回退 draft 后为 24 个已跟踪修改 + 10 项未跟踪。不是上文“24 + 9”。
- **已修复（重要/次要）**：
  - 只读守卫识别 `iframe/frame/object/embed`、open shadow host、tag 含 `-` 的自定义元素宿主；selector/x/y/element 三条 click 路径都 fail closed。
  - `input type=image` 按 submit 处理；元素引用校验对所有 kind 比较文本前缀，testid/id 复用不再静默点错。
  - `Tabs switch` guard 改读实时快照；`SetGuardPolicy` 对已安装页面生效；`InstallGuard` 的 `Fetch.enable` 加 5s 超时。
  - `CloseTarget` 统一 HTTP 优先并保留响应正文；`role=...[name = "..."]` 空格写法可解析。
  - CI `$required` 补入本轮 5 个回归测试；SPEC-027 回退 draft；SPEC-026 优先级文字纠正为 `element > selector > x/y`。
- **明确未修（阻断，需单独立项；第三轮已修复，见文末）**：
  - `browser_act{action:"select"}` 丢失旧实现的 `option.text` 子串匹配。
  - 无 testid/id/name/aria-label 且结构路径超过 4 段的元素没有稳定选择器，`element` 动作直接 `detached`。
- 本文档上文的“2 阻断 + 8 重要 + 11 次要已全部修复”应理解为第一轮结论；第二轮复核后两个阻断仍开放。

## 第三轮修复（2026-12-13）

- **select 旧语义**：`inject.js` v4 为 `browser_act{action:"select"}` 增加 `legacy` 单遍历分支，按 option 文档顺序依次比较 `trim(text)`、`value`、原始 `text` 子串，首个命中即选中；只派发 `change`。标准 `Locator.Select` 的精确 label/value/index 与 `input`+`change` 语义不变。
- **深 DOM 稳定选择器**：结构路径上限由 4 段提升到 64 段；65 段及以上返回空选择器并保持 `detached`，不返回截断路径。
- **回归**：
  - `TestCoreE2ELegacySelect`：子串命中、文档顺序优先（`bj` 冲突 option）、精确文本/value、无匹配不改变状态、legacy 仅 `change`、标准 Select `input`+`change`、v3→v4 注入升级。
  - `TestCoreE2EDeepElementRef`：14 段深层元素可观察并点击成功；72 段超深元素稳定选择器为空且 `ActCore` 返回 `detached`，不误点。
  - 两个测试已加入 `.github/workflows/ci.yml` 的 `e2e-browser` required 列表。
- **验证**：`go test ./internal/browser/... ./internal/tools`、`go vet ./internal/browser/... ./internal/tools`、amd64/386 `go build ./...` 通过；CI 同款 E2E **22 pass / 0 skip / 0 fail**。
