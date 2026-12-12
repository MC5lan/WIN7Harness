---
id: SPEC-018
title: 支持 engine=chromium109 的配置与路径解析
status: done
priority: P1
depends-on: [SPEC-015]
source:
  - docs/browser-core-requirements.md#FR-0.8
  - docs/browser-core-decisions.md#ADR-005
owner: unassigned
---

# SPEC-018: 支持 engine=chromium109 的配置与路径解析

## 背景

`BrowserConfig.Engine` 现只接受 `auto|webview2|chrome|edge|cdp_url`（`internal/core/config_types.go`，白名单在 `internal/core/config_validate.go:307`）。需要在不新增开关字段的前提下灰度新引擎，并保证未就绪时给出可读错误。

## 范围

- 包含：
  - `internal/core/config_types.go`：`Engine` 注释增加 `chromium109`
  - `internal/core/config_validate.go`：白名单增加 `chromium109`
  - `internal/browser/manager_windows.go`：`pickEngine` 与 `resolveBrowserExe` 增加 `chromium109` 分支（外部路径 > 内置）
  - `internal/browser/manager_other.go`：非 Windows 返回 `ErrUnsupportedPlatform`
  - 新错误值：`ErrChromium109NotFound`、`ErrEngineNotReady`
  - `Status.EngineDetected` 能显示解析到的 109 路径
- 不包含：真正用 109 驱动 CDP（M1 由 `core` + `cdp` 包接管；本票只保证配置可选中且行为可预期）

## 验收标准

- [x] AC-1：`browser.engine=chromium109` 通过配置校验；`chromium108` 被拒绝且错误信息列出合法取值
- [x] AC-2：未安装 109 时 `browser_open` 返回错误文本包含期望路径与获取命令（`scripts\fetch_chromium109.ps1`），不 panic、不启动其它浏览器
- [x] AC-3：`BrowserConfig.ExecutablePath` 指定时优先于内置路径（单测覆盖三种组合：仅内置、仅外部、两者都有）
- [x] AC-4：非 Windows 平台用法返回 `ErrUnsupportedPlatform`（与现有 `manager_other.go` 行为一致）
- [x] AC-5：`engine=auto` 的现有探测顺序不变（回归：`internal/browser` 现有测试全通过）
- [x] AC-6：配置校验单测新增 3 例（`chromium109` 合法、`chromium108` 非法、空值默认 `auto`）

## 技术说明

- 回滚开关就是配置本身：改回 `webview2` 即回滚，不需要代码回退（ADR-005）。
- 路径解析逻辑放 `internal/browser/chromium/resolve.go`（SPEC-015），`manager_windows.go` 只调用它，避免两处各写一份优先级。
- 错误信息里必须含绝对路径，方便 Win7 现场排查。

## 依赖与风险

- 依赖：SPEC-015（需要内置目录约定与 resolve 实现）
- 风险：`pickEngine` 现有分支与 `startHeadlessBrowser` 参数拼装耦合，改动可能影响 chrome/edge 路径；用回归测试兜住

## 验证方式

```powershell
go test ./internal/core/... ./internal/browser/... -count=1
# 手工：config.json 设 engine=chromium109 后
# browser_open 返回 ErrChromium109NotFound（未 fetch 时）
```

## 未决问题

- [x] `ErrEngineNotReady` 与 `ErrChromium109NotFound` 是否合并为一个错误码 — 已定：**合并为 `ErrChromium109NotFound`**。本票把 109 的启动链路完整接到 `startHeadlessBrowser`，不存在"已安装但驱动未接"的状态，`ErrEngineNotReady` 没有可返回的时机，因此不引入（见实现记录·偏差 1）。

## 实现记录

### 改动

| 文件 | 说明 |
| :--- | :--- |
| `internal/core/config_types.go` | `Engine` 注释补 `chromium109`；`ExecutablePath` 注释说明对 109 同样优先 |
| `internal/core/config_validate.go` | 新增 `BrowserEngines`（`auto\|webview2\|chromium109\|chrome\|edge\|cdp_url`，顺序同 ADR-005）、`IsValidBrowserEngine`、`NormalizeBrowserEngine`、`(*BrowserConfig).ValidateEngine`；`Normalize` 改为复用归一函数 |
| `internal/core/config_browser_engine_test.go` | 新增。`TestBrowserEngineValidation` 4 个子用例（109 合法 / 108 非法并列出取值 / 空值 auto / 大小写空白归一） |
| `internal/browser/manager_windows.go` | `pickEngine` 增加 `chromium109`（仅显式，auto 分支不动）；`resolveBrowserExe` 改为返回 `(string, error)` 并支持 109；抽出 `launchHeadlessChromium` / `launchVisibleChromium`（chrome/edge/109 共用同一套参数，避免复制）；新增 `chromium109Options`（按 `runtime.GOARCH` 映射架构：386→x86，走 ADR-008 的 `ErrUnsupportedArch`）与 `startHeadlessBrowserWithChromium109`（显式解析参数，单测注入隔离目录，无包级可变状态） |
| `internal/browser/manager.go` | 导出别名 `ErrChromium109NotFound = chromium.ErrNotFound`；`detectEngineLabel` 增加 109 分支，`Status.EngineDetected` 显示解析到的绝对路径，非 Windows 显示"仅 Windows 支持"，386 显示"32 位不提供，请用随包 WebView2"；新增 `profileDirOverride` + `(*Manager).profileDir()`，ProfileDir 的四处取用改走它（E2E 注入临时目录） |
| `internal/browser/manager_other.go` | `resolveChromium109Path` / `startHeadlessBrowserWithChromium109` 返回 `ErrUnsupportedPlatform`（与其它 start 函数一致） |
| `internal/browser/chromium/resolve.go` | 未找到时的错误信息改为用 `reportOptions` 补上实际探测到的 `ExeDir`/`RepoRoot`，保证默认配置下也打印期望绝对路径（AC-2）；`attemptedPaths` 补上扁平仓库布局 `runtime/<arch>` 候选 |
| `internal/browser/engine_select_windows_test.go` | 新增。`pickEngine` 显式选中且 auto 不选 109；`chromium109Options` 架构映射（386→x86 并断言 `ErrUnsupportedArch`）；解析优先级三组合（仅内置 / 仅外部且内置不存在 / 两者都有）；未安装时的错误文本与不启动断言 |
| `internal/browser/manager_other_test.go` | 新增（`!windows`）。109 的解析与两个 start 函数（含 `startHeadlessBrowserWithChromium109`）都返回 `ErrUnsupportedPlatform` |
| `internal/browser/e2e_chromium109_windows_test.go` | 新增。真实拉起内置 109，跑通 `Open`/`Observe`，并断言 `Status.EngineDetected` 含绝对路径；用独立 `Manager` + 临时 profile，不碰真实登录态；无运行时（含 386 进程）自动 `Skip` |
| `internal/webchat/browser.go` | 设置页保存前先 `ValidateEngine`，非法值直接报错而不是静默回落 auto（AC-1 的用户入口） |
| `internal/webchat/browser_settings_test.go` | 新增。保存 `chromium108` 被拒绝、错误列出合法取值、配置未被改写 |
| `internal/webchat/web/app.js` | 引擎下拉增加「随包 Chromium 109（独立引擎，灰度）」选项 |

### 验证

| 命令 | 结果 |
| :--- | :--- |
| `go test ./internal/core/... ./internal/browser/... ./internal/webchat/... -count=1` | 全部 `ok`（core 5.6s、browser 2.2s、chromium 4.5s、browser/core 1.1s、webchat 3.0s） |
| `go test ./internal/browser/ -run TestRealChromium109Open -v` | PASS 1.83s：真实启动 `HeadlessChrome/109`，`Open` 标题、`Observe` 表格、`Status.EngineDetected` 断言全过（AC-2/AC-3 正向） |
| `go test ./internal/browser/ -run "Chromium109\|PickEngine" -v` | 8 个子用例全过（含 auto 不选 109、架构映射、三组合优先级） |
| `go test ./internal/browser/ -run TestStartHeadlessChromium109Missing -v` | PASS；错误文本=`chromium109: 未找到可用的 Chromium 109。已尝试：<dist>\chromium109\x64, <repo>\third_party\chromium109\runtime\1070054\x64, <repo>\third_party\chromium109\runtime\x64\n先运行 scripts\fetch_chromium109.ps1 获取 Chromium 109.0.5414.0（revision 1070054），或用 WIN7H_CHROMIUM109_DIR 指定目录`（AC-2） |
| `GOARCH=386 go test ./internal/browser/ -run "Chromium109\|PickEngine" -v` | PASS（0.3s）：386 进程解析阶段返回 `ErrUnsupportedArch`（含 ADR-008 文案），真实 109 E2E 自动 `Skip`，不启动任何浏览器（ADR-008） |
| `go test ./internal/core/ -run TestBrowserEngineValidation -v` | 4 子测试全过；`chromium108` 错误含 `chromium108`/`chromium109`/`webview2`/`cdp_url`（AC-1/AC-6） |
| `go test ./internal/webchat/ -run TestBrowserSaveRejectsInvalidEngine -v` | PASS：保存 `chromium108` 被拒绝、错误列出合法取值、配置未改写（AC-1 用户入口） |
| `go build ./...` / `GOARCH=386 go build ./...` | 均 exit 0（NFR-4） |
| `GOOS=linux go vet ./internal/browser ./internal/core` + `GOOS=linux go test -c ./internal/browser` | 通过（`manager_other_test.go` 可编译）；**未在非 Windows 机器执行**（本机无 WSL/容器） |
| `go vet -unsafeptr=false ./internal/core/... ./internal/browser/... ./internal/webchat/... ./internal/tools/...` | exit 0 |
| `gofmt -l`（改动文件） | 空（含 `internal/browser/manager.go`；`internal/core/schedule.go`、`internal/webchat/knowledge_test.go` 为既有未格式化文件，与本票无关，未动） |
| `node scripts/audit_ui.js` | 致命 0 · 待确认 2（两条 `Bind` 未调用，既有告警） |
| `node internal/webchat/web/verify_ui.js` | 通过 77 · 失败 0 |
| `python scripts/check.py` | `forbidden 检查通过`（28 处非原子写入为既有提示） |

### 与票据原文的偏差（已记录，不改验收标准）

1. **`ErrEngineNotReady` 未新增**：109 的启动链路在本票内已完整接通（`chromium.Resolve` → 共用 headless 参数 → 现有 CDP 连接），不存在"已安装但驱动未接"的中间态；按 SPEC-015 的实现约定只保留 `ErrChromium109NotFound`（`chromium.ErrNotFound` 的导出别名）。未决问题已勾选关闭。
2. **`auto` 不包含 `chromium109`**：ADR-005 明确 109 需显式指定，auto 只保持既有 `webview2 → chrome → edge` 顺序；单测里用"即使内置 109 可用 auto 也不选它"钉住这一点。
3. **`resolveBrowserExe` 签名改为 `(string, error)`**：为了让"未找到 Chrome/Edge"与"未找到 109（含获取命令）"都带原因返回，而不是让调用方各自拼错误。旧的 `exe == ""` 判断点只有两处 start 函数，已同步。
4. **`chromium109` 的解析参数改为显式传入**：`chromium109Options` 负责构造参数（含按 `runtime.GOARCH` 的架构映射），`startHeadlessBrowserWithChromium109` 接受显式参数供单测注入隔离 `ExeDir/RepoRoot/LookupEnv`；不使用包级可变变量，避免并行测试/状态串味（评审建议 7）。
5. **`chromium/resolve.go` 顺带修错误信息**：原先 `attemptedPaths` 只回显入参，默认配置下会打印"（未提供显式路径、环境变量、仓库根）"，不满足 AC-2 的"包含期望路径"；现在补上实际探测到的目录，并补齐扁平仓库布局 `runtime/<arch>` 候选（评审建议 10）。
6. **错误文本不再套第二层前缀**：原 `resolveChromium109Path` 用 `"chromium109 引擎不可用: %w"` 包装，输出 `chromium109 引擎不可用: chromium109: 未找到…`；现在直接返回 `chromium.Resolve` 的错误（评审建议 6）。
7. **E2E 使用隔离 profile**：`Manager` 新增 `profileDirOverride`，测试传临时目录，避免与运行中的主程序抢 `browser-profile` 锁、也不污染真实登录态（评审次要问题 5）。
8. **AC-3 三组合真正分开**："仅外部"改为发布目录不存在 + 只给 `ExecutablePath`，"两者都有"保留内置存在时外部优先（评审次要问题 3）。
9. **补 `webchat` 保存拒绝用例**：`browser_settings_test.go` 覆盖 `chromium108` 被拒、错误列出合法取值、配置未改写（评审次要问题 4）。

### CI

未改动 `.github/workflows/`：本票的验证命令均已被 `ci.yml` 覆盖（`test (windows)` 的 `go test ./...`、`test (ubuntu)` 的 `go test ./internal/core/...`、`vet` 的 `go vet ./...`）。

- 真实 109 启动测试在没有运行时的 runner 上自动 `Skip`（windows-2022 未 fetch 109），不会让 CI 变红。
- 非 Windows 的 `manager_other_test.go` 在 ubuntu runner 上不会被执行（该 job 只跑 core/llm/eval/coreutil），但 `go vet ./...`（`GOOS=windows`）与本地 `GOOS=linux go test -c` 已确认可编译。

本地校验通过，**未在 GitHub 实际运行**。

### 剩余工作 / 风险

- 非 Windows 行为只有编译级证据；若后续 CI 增加 Linux 浏览器包 job，该测试可直接生效。
- Win7 真机（x64）上的实际 109 启动仍归 SPEC-019 release gate；本票只在本机 Windows 上验证。
- 32 位进程不提供 109（ADR-008）：`chromium109Options` 按 `runtime.GOARCH` 映射 `386 → x86`，`chromium.Resolve` 随即返回 `ErrUnsupportedArch` 并提示改用 WebView2（`browser_open` 直接报该错误，不启动浏览器）；`ValidateEngine` 不拦截（架构不是配置字段，设置页仍可选中），保持现状。
- 已知既有问题（与本票无关，SPEC-020 已记录）：386 下 `cdp.go:193` 的 `atomic.Xadd64` 未对齐会 panic；本票的架构闸门让 `engine=chromium109` 在 386 上不再走到 CDP 连接，但 `engine=webview2` 等路径仍受影响，归 SPEC-019/025。
