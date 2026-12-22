# Win7 真机验证

Windows 7 SP1 x86/x64 是产品承诺的核心，但 GitHub Actions 的 `windows-2022` runner 不是 Win7，
也不能假设 Win7 能稳定运行新版 self-hosted runner。因此这里采用**真机/VM 本地执行 + 报告归档**：

- CI 继续跑 windows-2022 + 386 单测；
- 一台 Win7 SP1 真机或 VM 定时跑 `scripts/win7_validation.ps1`；
- 报告 JSON/Markdown 落在本机目录，按需复制到共享盘/发布附件。

当前范围：原生 32 位 Win7 已明确跳过，不作为验证要求；386 产物在 Win7 x64 的 WOW64 上验证。

## 覆盖范围

`scripts/win7_validation.ps1` 会做：

1. 读取真实 OS 版本、build、Service Pack、CPU 架构；
2. 校验产品 exe 是否存在并计算 SHA-256；
3. 跑 `selftest_run.exe`（默认 89 项，含浏览器核心 M2/M3/M4/M5/M6/M7 冒烟 ST78–ST89；无 Chromium 109 时浏览器用例自动 skip 并保留原因），解析 PASS/FAIL/SKIP/TOTAL；
4. 可选跑 `cmd/bench` 的 22 个任务，并对照 `docs/bench-baseline-v1.0.0-win7.json`；
5. 可选带 `-BrowserSmoke` 启动 Chromium 109，headless 打开本地 fixture 页并校验截图；
6. 输出 `win7-validation.json` / `win7-validation.md` 和完整 stdout/stderr 日志。

`win7_verified:true` 只在**真实 Win7 SP1 + 产品 exe 存在 + selftest 通过 +（可选）bench 通过 +（带 `-BrowserSmoke` 时）浏览器冒烟 `pass`**时出现。请求了冒烟但站点不可达（`skip`）不算通过。
在 Windows 10/11 上跑 `-AllowNonWin7` 只能证明脚本/Chromium/fixture 链路，不能当 Win7 证据。

## 准备

在 Win7 机器上准备：

- Windows 7 SP1（build 7601），x86 或 x64；
- PowerShell 5.1（WMF 5.1）推荐；脚本避开 `ConvertTo-Json`/`Get-FileHash`，但老 PS 2.0 未做完整回归；
- 如果要 `-Build`：Go 1.20.14（Win7 最后支持版本）；
- 产品 exe：`dist\WIN7Harness-amd64.exe` 或 `dist\WIN7Harness-386.exe`；
- `selftest_run.exe`：可从源码构建：
  ```bat
  go build -trimpath -o dist\selftest_run.exe .\cmd\selftest_run
  ```
- 可选 `bench.exe`：
  ```bat
  go build -trimpath -o dist\bench.exe .\cmd\bench
  ```
- 可选浏览器冒烟：Chromium 109 的 `chrome.exe`（默认按 `-Chromium` > `WIN7H_CHROMIUM109_DIR` > 产品 exe 同级 > `dist\chromium109\x64` > `third_party` 的顺序解析）与运行中的 `cmd/browsersite`（见「浏览器冒烟」一节）。

## 运行

在仓库根目录：

```powershell
powershell -ExecutionPolicy Bypass -File scripts\win7_validation.ps1 `
  -Exe dist\WIN7Harness-amd64.exe `
  -Selftest dist\selftest_run.exe `
  -OutDir D:\win7-validation\amd64
```

如果机器只有源码和 Go：

```powershell
powershell -ExecutionPolicy Bypass -File scripts\win7_validation.ps1 `
  -Build -Exe dist\WIN7Harness-amd64.exe -OutDir D:\win7-validation\amd64
```

如果脚本被单独复制到 Win7 的 `C:\win7val`，用 `-Repo` 指向仓库根，脚本才能找到 `dist\version.txt` 和 `docs\bench-baseline-v1.0.0-win7.json`：

```powershell
powershell -ExecutionPolicy Bypass -File C:\win7val\win7_validation.ps1 `
  -Repo C:\win7val `
  -Exe C:\win7val\WIN7Harness-amd64.exe `
  -Selftest C:\win7val\selftest_run.exe `
  -OutDir C:\win7val\out
```

`-Build` 只构建 `selftest_run.exe` 和（带 `-Bench` 时）`bench.exe`，不构建 GUI exe。

### WebView2 UI 探针（可选）

`scripts\win7_ui_probe.ps1` 会启动产品 exe、载入页面内置的 `test_probe.js`，等待页面把当前标准 343 项 UI 检查结果写到报告（断网错误横幅场景再加 1 项；每次运行会清理 `out\data-<exe>` 保证未配置初始状态），并输出 `webview2-ui-probe-*.json/md`：

```powershell
powershell -ExecutionPolicy Bypass -File scripts\win7_ui_probe.ps1 `
  -Exe dist\WIN7Harness-amd64.exe `
  -OutDir D:\win7-validation\amd64
```

脚本默认要求真实 Win7/2008 R2；开发机只做 smoke 时可加 `-AllowNonWin7`，结果不能作为 Win7 证据。运行时默认取 exe 同级的 `WebView2\109.0.1518.78\x64`（386 为 `x86`），也可以显式传 `-Runtime`。窗口图标要显示，需把 `win7harness.ico` 放在 exe 同级或上一级；发布包已包含。

### 浏览器冒烟（`-BrowserSmoke`）

这是 ADR-006 的 release gate 入口：在 Win7 侧证明独立 Chromium 109 能启动、能打开本地 fixture 并产出截图。它不跑完整 fixture 套件（后者是开发机的 dev gate）。

准备：

1. 准备 Chromium 109 的 `chrome.exe`。冒烟按产品同样的顺序解析：
   `-Chromium` > `WIN7H_CHROMIUM109_DIR` > `<产品 exe 目录>\chromium109\x64` >
   `dist\chromium109\x64` > `third_party\chromium109\runtime\1070054\x64`。
   源码树里通常先 stage 到 `dist\chromium109\x64`：
   ```powershell
   powershell -File scripts\fetch_chromium109.ps1 -Arch x64
   powershell -File scripts\stage_chromium109.ps1 -Dist dist -Arch x64
   ```
   也可以直接指定：`-Chromium D:\chromium109\x64`（目录或 `chrome.exe` 均可）。
2. 启动 fixture 站并保持运行（另一个窗口）：
   ```powershell
   go run ./cmd/browsersite -addr 127.0.0.1:18080 -alt 127.0.0.1:18081
   ```
   冒烟只访问 `http://127.0.0.1:18080/form.html`；连接失败/超时记 `skip`，不拉起浏览器；
   站点在跑但页面返回非 200 记 `fail`。

真实 Win7（不要加 `-AllowNonWin7`）：

```powershell
powershell -ExecutionPolicy Bypass -File scripts\win7_validation.ps1 `
  -BrowserSmoke `
  -Exe dist\WIN7Harness-amd64.exe `
  -Selftest dist\selftest_run.exe `
  -OutDir D:\win7-validation\amd64
```

开发机（Win10/11，只验证脚本链路）：

```powershell
powershell -ExecutionPolicy Bypass -File scripts\win7_validation.ps1 `
  -AllowNonWin7 -BrowserSmoke `
  -Selftest dist\selftest_run.exe `
  -OutDir .\win7val
```

冒烟步骤：读取 `chrome.exe` 版本；以 `--headless --screenshot=<OutDir>\browser-smoke.png --window-size=1280,800` 打开 fixture；校验 PNG 非空、宽高均大于 0。报告新增字段：

| 字段 | 含义 |
|---|---|
| `browser_smoke` | `pass` / `fail` / `skip` |
| `browser_smoke_requested` | 是否请求了浏览器冒烟（`-BrowserSmoke`），用于区分“未请求”和“请求了但站点不可达” |
| `browser_smoke_version` | `chrome.exe` 版本号 |
| `browser_smoke_version_source` | `headless_version` 或 `file_version`；版本不可读时为空 |
| `browser_smoke_screenshot` | 实际生成的截图绝对路径；未生成时为空 |
| `browser_smoke_elapsed_ms` | 截图进程耗时（毫秒） |
| `browser_smoke_detail` | 通过时的尺寸/字节数，或失败/跳过原因 |

判读：

- `pass`：fixture 返回 200、版本可读、chrome 在 30 秒内退出且截图是有效 PNG；
- `fail`：找不到 Chromium（`browser_smoke_detail` 列出尝试过的路径）、版本不可读、fixture 已启动但页面返回非 200、截图未生成/为空/不是 PNG/尺寸为 0，或进程 30 秒超时。`fail` 会让 `smoke_ok=false`；带 `-BrowserSmoke` 时也让 `win7_verified=false`；
- `skip`：未带 `-BrowserSmoke`，或 fixture 连接失败/超时；`browser_smoke_detail` 写明原因。**请求了 `-BrowserSmoke` 时 `skip` 不算通过**：`smoke_ok=false`、`win7_verified=false`，退出码 1；只有未请求时 `skip` 不影响门禁；
- 32 位 Win7 没有独立 Chromium（ADR-008），`-BrowserSmoke` 不适用；脚本会记 `skip` 并说明原因，但同样不算通过。不要在 386 产物上期待 `pass`；
- 截图只能证明「PNG 非空且尺寸 > 0」，仍需人工看一眼确认不是白屏。

> **无 Win7 环境时本开关只能证明脚本可用，不能替代 Win7 证据。** 在 Win10/11 上加 `-AllowNonWin7` 只验证脚本、Chromium 与 fixture 链路，报告仍是 `win7_verified:false`。

带模型跑 bench（Key 只放环境变量，不放到命令行）：

```powershell
$env:BENCH_BASE_URL = "https://your-endpoint/v1"
$env:BENCH_API_KEY  = "..."
$env:BENCH_MODEL    = "deepseek-flash"
powershell -ExecutionPolicy Bypass -File scripts\win7_validation.ps1 `
  -Build -Bench -Go C:\go1.20\bin\go.exe `
  -Exe dist\WIN7Harness-amd64.exe -OutDir D:\win7-validation\amd64
```

报告示例：

```text
D:\win7-validation\amd64\
  win7-validation.md
  win7-validation.json
  selftest.log
  selftest\selftest-*.md
  selftest\selftest-*.json
  bench.log
  bench\<时间>\report.{md,json}
  browser-smoke.png
  browser-smoke.stdout.log
  browser-smoke.stderr.log
  browser-smoke-version.log
  browser-smoke-version.stderr.log
```

### WASM 运行时复验（wazero v1.7.3 升级后必跑，2026-12-18）

ADR-016 升级 wazero v1.7.3 后，Win7 SP1 x64 VM（amd64 与 WOW64 386）需重跑 WASM MCP、能力函数、函数预算与插件生命周期验证（v1.6.0 的旧结论不能替代）：

```powershell
# 在 Win7 VM 仓库/解压的源码目录，Go 1.20.14
go build -trimpath -o dist\wasmprobe.exe ./cmd/wasmprobe
# 1) MCP echo 往返（预期退出码 0，stdout 含 "echo:hi"）
dist\wasmprobe.exe -wasm internal\pluginwasm\testdata\mcp-echo\mcp-echo.wasm `
  -stdin internal\pluginwasm\testdata\mcp-echo\mcp-input.jsonl -timeout 30s
# 2) 函数预算（预期退出码 1，stderr 含“WASM 函数调用预算超限”）
dist\wasmprobe.exe -wasm internal\pluginwasm\testdata\mcp-echo\mcp-echo.wasm `
  -stdin internal\pluginwasm\testdata\mcp-echo\mcp-input.jsonl -max-wasm-calls 2
# 3) 能力函数与写前备份（workdir 下预先放 input.txt；允许读/写）
dist\wasmprobe.exe -wasm internal\pluginwasm\testdata\capabilities\capabilities.wasm `
  -workdir D:\win7-validation\wasm-work -allow-read -allow-write `
  input.txt output.txt http.txt ""
```

- 386 产物（WOW64）用 `GOARCH=386 go build` 重复以上命令；在 Win7 真机上安装并启停任一 WASM 插件，确认安装/签名/索引/启停/卸载与 MCP 插件走同一流程。
- 开发机基线（2026-12-18，Windows 11 amd64 Ryzen 5 5600H，`BenchmarkRunMCPEcho -benchtime 10x`）：关闭函数监听约 25.9 ms/op（5.78 MB/op），开启函数预算（2,000,000）约 26.7 ms/op（5.90 MB/op，约 +3%）；非 Win7 真机数字，Win7 启动时间与 RSS 需在 VM 中补测并归档。
- 结果（PASS/FAIL、构建 SHA256、命令输出）归档到本文件「已验证」节；不要用开发机结果代替 Win7 结论。

## 定时执行

Win7 自带 `schtasks.exe`，不需要新版 Task Scheduler 模块。先手工确认上面的命令能跑通，再注册每日任务：

```bat
schtasks /Create /SC DAILY /ST 03:00 /TN "WIN7Harness Validation" ^
  /TR "powershell.exe -NoProfile -ExecutionPolicy Bypass -File D:\WIN7Harness\scripts\win7_validation.ps1 -Exe D:\WIN7Harness\dist\WIN7Harness-amd64.exe -Selftest D:\WIN7Harness\dist\selftest_run.exe -OutDir D:\win7-validation\amd64" ^
  /F
```

注意：

- 定时任务的环境变量与交互式桌面不同。`-Build` 依赖 Go 在 PATH；建议预构建 exe，任务里只传绝对路径，不加 `-Build`。
- Win7 任务计划程序默认“只在用户登录时运行”；需要开机即跑时，在任务属性里改成“不管用户是否登录都运行”，并妥善保存凭据。
- 报告不会自动上传。可用共享盘、`robocopy` 或发布流程手工收集；不要为了上传引入新的常驻服务。

x86 机器/VM 用 `WIN7Harness-386.exe` 和 `GOARCH=386` 构建的 `selftest_run.exe`，单独产出一份报告。

## 判定口径

| 字段 | 含义 |
|---|---|
| `win7_sp1` | 真实 OS 是否为 6.1 + SP1 |
| `app_ok` | 产品 exe 存在 |
| `selftest_ok` | `selftest_run` 退出码 0 |
| `bench_ok` | 未跑 bench，或 bench 退出码 0 |
| `browser_smoke` | 浏览器冒烟：`pass` / `fail` / `skip`（判读见上一节） |
| `browser_smoke_requested` | 是否带 `-BrowserSmoke`；请求后只有 `pass` 才满足门禁 |
| `win7_verified` | `win7_sp1 && app_ok && selftest_ok && bench_ok`；带 `-BrowserSmoke` 时还要求 `browser_smoke=pass`（`skip`/`fail` 都不算），可作为发版证据 |
| `smoke_ok` | 自检/bench 通过；带 `-BrowserSmoke` 时还要求 `browser_smoke=pass`（`skip`/`fail` 都不算）。在非 Win7 上只用于冒烟 |
| `app_sha256` | 被验证的确切二进制，避免“报告和产物不是同一份” |

发版前建议的顺序：

1. `scripts\installer_regression.ps1`（安装/卸载/便携/覆盖升级）
2. Win7 VM 内启动完整包，人工检查空态、设置、会话和 96/120/144 DPI 布局
3. `scripts\win7_validation.ps1 -BrowserSmoke`（selftest + 浏览器冒烟 + 可选 bench；冒烟前先起 `cmd/browsersite`）
4. 把 `win7-validation.json/md`、`selftest` 报告、`browser-smoke.png`、截图和 `bench` 报告作为发版附件归档

## 桌面控制真机复验（Win7 SP1）

桌面控制在 Windows 11 开发机已完成真实窗口联调（PrintWindow、UIA TextPattern、剪贴板 DIB/CF_HDROP），Win7 SP1 需按下表人工/半自动复验并归档结果：

1. **截图**：`desktop_screenshot` 全屏/区域/多屏；用其他窗口遮挡记事本后 `window=` 仍能通过 PrintWindow 截到内容；最小化窗口给出明确错误或 `method=print` 成功；`method=screen` 回退正常；`annotate=true` 能叠加控件编号并输出清单。
2. **UIA**：在记事本/控制面板/文件对话框执行 `tree`、`get`、`text`、`find_text`、`invoke`/`toggle`/`select`/`expand`/`collapse`/`scroll`/`scroll_into_view`/`set_window_state`/`close_window`、`focus`；确认无 COM 崩溃、密码框不回显正文、`get` 展示 rangevalue/scroll/selection/window 状态；`desktop_batch` 串行执行多步动作并汇总成功/失败。
3. **剪贴板**：`set/get/clear` 文本；资源管理器复制多个文件后 `get_files` 路径完整；`set_files` 后在资源管理器可粘贴；截图工具图片 `get_image` 能显示且 `set_image` 后可在画图/Word 粘贴。
4. **鼠标/键盘**：click/right_click/double_click/drag/scroll、`send_keys` 中文与组合键；`return_screenshot=true` 自动返回验证截图；目标窗口无法切到前台时拒绝发送而不是打到别的窗口。
5. **DPI/多屏**：100%/125%（Win7 自定义 DPI）与双屏负坐标下，截图返回的坐标换算与鼠标实际落点一致。
6. **权限与限制**：plan 模式拒绝写操作、审批详情正确；UAC 提权窗口/锁屏等安全桌面按文档不支持。
7. 归档截图/命令输出到 `win7-validation` 报告附件；Windows 10/11 结果不能替代 Win7 证据。

## 已验证

- **2026-12-22，Win7 Ultimate SP1 x64 VM（QEMU 11.2.0 TCG，1024×768 32 位色，`WIN7H_DISABLE_GPU=1` 软渲染），1.1.0 未发布构建**：
  amd64 与 386（WOW64）UI 探针均 **343 项 / 0 failures**（57,027 ms / 71,714 ms）；离线自检均
  **75 PASS / 0 FAIL / 14 SKIP / 89**（ST16 未配置模型、ST40 无 Git、ST78–ST89 无 Chromium 109 跳过），
  `win7_verified=true`。小分发包 `WIN7Harness-Downloader.exe` 在 Win7 桌面完成识别架构（amd64）→
  本地 HTTP 测试源下载→SHA-256 校验→`ShellExecute` 启动测试安装包的界面全流程（截图与 JSON/MD 证据见
  [archive/validation/win7-validation-20261222.md](archive/validation/win7-validation-20261222.md)）。
  本轮未带 Chromium 109，`-BrowserSmoke` 与完整浏览器自检未执行；桌面控制实窗口复验仍未做。
- **2026-12-03，Win7 Ultimate SP1 x64 VM（VirtualBox 7.0.20），3.1.2 当前构建**：
  amd64（WebView2 x64）UI 探针 **116/116 通过**，自动滚动实测 `scrollTop=2168/2599`，
  设置页全窗口宽度 968px；386（WOW64 + WebView2 x86）UI 探针 116/116 通过。两者
  `-selftest --offline` 均为 **75 PASS / 0 FAIL / 2 SKIP**；实际 Win7 桌面截图确认托盘
  右键菜单、全窗口设置页；分架构 amd64 安装包静默安装后，安装目录只含 `Win7Harness.exe`、
  `WebView2\109.0.1518.78\x64` 和图标，安装版 UI 探针同样通过，运行时和图标自动从
  安装目录解析。使用 `/TASKS=desktopicon` 静默安装后，`C:\Users\agent\Desktop\WIN7 Harness.lnk`
  存在，确认安装器不再误删刚创建的桌面快捷方式。Gitee 引导下载器在 Win7 上实际下载两段并
  校验 SHA-256 成功（该组件已于 2026-12-22 随 Gitee 弃用一并移除）。386 仍是在 x64 的 WOW64 上验证，原生 32 位 Win7 未跑。
- **2026-12-01，Win7 Ultimate SP1 x64 VM（VirtualBox），3.0.0**：amd64/386 均通过 `-selftest --offline` **76 PASS / 0 FAIL / 1 SKIP**；WebView2-only 完整包在 96/120/144 DPI 完成空态回归，96 DPI 验证设置页、欢迎引导、命令面板、托盘和 U 盘模式入口。
- **2026-12-02，3.0.2**：修复未配置模型时输入框被 disabled、只填 API Key 后模型未回填导致引擎无法启动；Win7 VM 实测未配置状态可输入，发送会打开设置，配置后输入框保持可编辑。
- **2026-12-01，3.0.1**：仅 README/banner/截图和打包附带文件更新，运行时无变化；amd64/386 重新通过同一套离线自检。
- **2026-11-30，Win7 Ultimate SP1 x64 VM（VirtualBox）**：2.2.0 发布前复验 `win7_sp1=true`、`app_ok=true`、selftest **75 PASS / 0 FAIL / 2 SKIP**、bench **22/22（deepseek-flash，295.2s，`-baseline -gate`）**、`win7_verified=true`。2.1.0 首轮/合并脚本复跑也为 22/22（258.2s / 264.4s）。同一 VM 的 WoW64 也跑过 386 产物（2.1.0）的 selftest，结果相同；x86 原生仍未跑。证据见 [win7-validation-20261130.md](archive/validation/win7-validation-20261130.md)。
- 386 原生 Win7 与 WoW64 上的 bench 仍未覆盖。

## 不覆盖

- 真实用户操作的 UI 视觉/输入法/高 DPI 细节（人工验收 WebView2 页面）；
- 安装包签名/Authenticode（当前无）；
- 恶意仓库/提示注入的沙箱隔离（见 [threat-model.md](threat-model.md)）；
- 7×24 无人值守的崩溃遥测（当前没有遥测）。
