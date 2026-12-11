# Win7 插件功能验证（2026-12-10）

> 状态：**Win7 SP1 x64 VM 实测完成**。`win7_verified=true`。
> 宿主机是 Windows 11（10.0.26200），但本文件只在 VirtualBox `win7agent`（Windows 7 Ultimate SP1，6.1.7601，x64）上的结果算 Win7 通过；不把 Windows 11 预检当成 Win7 结果。

## 1. 环境与产物

| 项 | 值 |
| :--- | :--- |
| VM | VirtualBox `win7agent`，VirtualBox 7.0.20r163906，4 GB |
| 客户机 | Windows 7 Ultimate SP1，6.1.7601，x64（VirtualBox 显示 build 7601） |
| 构建工具链 | Go 1.20.14，`CGO_ENABLED=0`，`GOOS=windows` |
| amd64 产物 | `dist/WIN7Harness-amd64.exe`，SHA256 `0f21a641e1256c843505d6b7c73c2b40ccc45bce5bfb0072dc37da94751c27db` |
| 386 产物 | `dist/WIN7Harness-386.exe`，SHA256 `623c8a10ad087b7f51897461840ee4af7e9690b24b7ed5a5b4248441b6d1cab7` |
| WebView2 | 109.0.1518.78；x64 随安装包，x86 由 `scripts/fetch_webview2.ps1 -Arch x86` 获取 |
| 测试隔离 | 新 exe 以 `Win7Harness-plugin-test*.exe` 运行；自检/探针/插件使用独立 `WIN7HARNESS_HOME` |

## 2. 实测结果

| 用例 | 结果 |
| :--- | :--- |
| 离线自检 amd64 | **75 pass / 0 fail / 2 skip（77）** |
| 离线自检 386（WOW64） | **75 pass / 0 fail / 2 skip（77）** |
| UI 探针 amd64 | **269/269**，failures=0，errors=0；含 `plugin-market-entry`、`plugin-market-offline-empty` |
| UI 探针 386 | **269/269**，failures=0，errors=0；同上 |
| 插件生命周期 amd64 | **PASS**：安装 → 启用 → `echo:hi` → 升级 → `echo:hi` → 回滚 → `echo:hi` → 禁用 → 卸载 |
| 插件生命周期 386 | **PASS**，同上 |
| 真实模型对话 amd64/386 | **PASS**：DeepSeek `deepseek-chat` 通过同一 Agent 循环调用 `mcp_plugin_example-echo_echo`，返回 `echo:hi` |
| 物理断网 UI 探针 amd64 | **269/269**；`ping 8.8.8.8` 100% 丢包；市场页与本地安装均不阻塞 |
| 断网市场错误横幅 amd64 | **270/270**；错误文案可见，滚动到插件市场卡片截图 |
| 物理断网本地插件 amd64 | **PASS**：安装/启用/工具/升级/回滚/禁用/卸载全链路 |
| `internal/plugin` 测试 amd64 | **35 pass / 0 fail** |
| `internal/plugin` 测试 386 | **35 pass / 0 fail** |
| `internal/webchat` 插件测试 amd64 | **8 pass / 0 fail / 1 skip**（无 Python，跳过 MCP e2e） |
| `internal/webchat` 插件测试 386 | **8 pass / 0 fail / 1 skip** |
| 评测基线 amd64 | **37 pass / 0 fail / 7 skip**，pass@1 100%（base）；agent/model 未运行 |
| 评测基线 386 | **37 pass / 0 fail / 7 skip**，pass@1 100%（base） |
| 宿主机全量测试 | `go test ./... -p 2` 全绿 |

2 个自检 skip 是环境原因：ST16 未启用模型连通性探测，ST40 未安装 Git。没有新增 FAIL。

## 3. 执行方式

### 3.1 启动与自检

```powershell
Z:\pluginval\selftest-amd64.exe -out C:\Users\agent\AppData\Local\Temp\w7h-selftest-amd64 C:\Users\agent\AppData\Local\Temp\w7h-ws-amd64
Z:\pluginval\selftest-386.exe   -out C:\Users\agent\AppData\Local\Temp\w7h-selftest-386   C:\Users\agent\AppData\Local\Temp\w7h-ws-386
```

记录 `PASS/FAIL/SKIP`；要求无新增 FAIL。结果见证据目录 `selftest-amd64-win7.*` 与 `selftest-386-win7.*`。

### 3.2 UI 探针

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File Z:\pluginval\webui_probe.ps1 `
  -Exe C:\Users\agent\AppData\Local\Programs\WIN7Harness\Win7Harness-plugin-test.exe `
  -Runtime C:\Users\agent\AppData\Local\Programs\WIN7Harness\WebView2\109.0.1518.78\x64 `
  -ProbeHome C:\Users\agent\AppData\Local\Temp\w7h-ui-amd64 `
  -Report Z:\pluginval\ui-amd64.json
```

386 使用 `Win7Harness-plugin-test-386.exe` 和 `WebView2\109.0.1518.78\x86`。双架构报告均为 269/269。

### 3.3 本地插件全流程（AC-3）

在 VM 内用 `cmd/plugine2e` 走与对话共用的 MCP 工具注册表：

```powershell
Z:\pluginval\plugine2e-amd64.exe -zip Z:\pluginval\example-echo-1.0.0.zip `
  -upgrade-zip Z:\pluginval\example-echo-2.0.0.zip `
  -id example-echo -tool echo -text hi `
  -home C:\Users\agent\AppData\Local\Temp\w7h-plugin-e2e-amd64
```

输出：

```text
PASS install
PASS enable
PASS v1 tool echo:hi
PASS upgrade
PASS v2 tool echo:hi
PASS rollback
PASS rolled-back tool echo:hi
PASS disable
PASS uninstall
PASS plugin lifecycle
```

真实模型对话（同一 Agent 循环，不经过 WebView2 按钮）：

```powershell
# DEEPSEEK_API_KEY 只放在临时命令环境里，不写盘、不进仓库
Z:\pluginval\pluginchat-amd64.exe -zip Z:\pluginval\example-echo-1.0.0.zip `
  -id example-echo -tool echo -text hi `
  -home C:\Users\agent\AppData\Local\Temp\w7h-plugin-chat-amd64 `
  -base https://api.deepseek.com/v1 -model deepseek-chat -timeout 180s
```

输出包含：

```text
EVENT tool_start mcp_plugin_example-echo_echo {"text": "hi"}
EVENT tool_end mcp_plugin_example-echo_echo err= false ... echo:hi
PASS model tool_call mcp_plugin_example-echo_echo
PASS tool result echo:hi
PASS real-model plugin chat
```

386 使用 `pluginchat-386.exe` 和 `example-echo-1.0.0-386.zip`，结果相同。模型端点返回真实 `tool_calls`，Harness 执行 MCP 工具并把结果回灌给模型；模型不是 mock。

### 3.4 升级与回滚（AC-4）

上面的 `plugine2e` 在 v1 上执行 `UpgradeLocalWithOptions`（要求签名）到 v2，再 `Rollback` 到 v1；每一步都重启 MCP 并调用工具，均返回 `echo:hi`。另外 `internal/plugin` 的 `Upgrade|Rollback` 测试在 Win7 双架构上通过。

### 3.5 离线与运行态（AC-5/6）

- 物理断网：`VBoxManage controlvm win7agent setlinkstate1 off` 后 `ping 8.8.8.8` 100% 丢包。
- 断网下 UI 探针仍 **269/269**；`plugin-market-entry` 与 `plugin-market-offline-empty` 通过。
- 断网下本地插件生命周期仍 **PASS**（本地 ZIP 不依赖网络）。
- 缓存/失败路径：`internal/plugin` 的 `TestFetchIndexOfflineModeUsesCache`、`TestFetchIndexNoCacheFailure`、`TestFetchIndexTimeoutFallsBackToCache` 在 Win7 双架构通过；`internal/webchat` 的 `TestPluginRecentErrorViews` 覆盖错误展示。
- 运行中启停：`internal/webchat` 的 `TestPluginLifecycleBlockedByScheduler`、`TestPluginLifecycleBlockedByOneSession`、`TestPluginLifecycleBlockedByManySessions` 在 Win7 双架构通过；空闲时 `TestPluginLifecycleAllowedWhenIdle` 通过。
- 错误横幅：配置 `http://127.0.0.1:1/index.json` 并断网/拒绝连接，UI 探针滚到插件市场卡片，显示“检查失败：插件下载失败（index）… connection refused”，报告 **270/270**，见 `win7-offline-error-amd64.png` 与 `ui-probe-offline-error-amd64-win7.json`。

### 3.6 评测与测试二进制

```powershell
Z:\pluginval\plugin.test-amd64.exe  -test.run "Depend|Upgrade|Rollback|Runtime|Index|Error|Offline" -test.v
Z:\pluginval\webchat.test-amd64.exe -test.run "Plugin|RecentError" -test.v
Z:\pluginval\evalrun-amd64.exe -out Z:\pluginval\eval-amd64 -tmp C:\Users\agent\AppData\Local\Temp\harness-eval-amd64
```

386 对应 `*-386.exe`。`evalrun` 不带 `-model`，模型用例按设计跳过；base 用例 37/37 通过。

## 4. SPEC-014 验收对照

| AC | 结果 | 证据 |
| :--- | :--- | :--- |
| AC-1 双架构启动/自检 | **通过**：amd64/386 均 75 pass / 0 fail / 2 skip | 第 2 节；`selftest-*-win7.*` |
| AC-2 UI 探针含插件市场 | **通过**：双架构 269/269，含市场入口/离线空态 | `ui-probe-*-win7.json` |
| AC-3 安装→启用→调用→禁用→卸载 | **通过**：脚本用例 + DeepSeek 真实模型 `tool_call` 都调用同一注册表并得到 `echo:hi` | `plugin-lifecycle-*-win7.log`、`pluginchat-deepseek-*-win7.log` |
| AC-4 升级/回滚 | **通过**：v1→v2→v1，每一步工具调用正确 | `plugin-lifecycle-*`；`plugin-tests-*` |
| AC-5 离线 | **通过**：物理断网 UI 探针 269/269；错误横幅 270/270 可见；本地生命周期 PASS；离线缓存/失败单测通过 | `ui-probe-offline-amd64-win7.json`、`ui-probe-offline-error-amd64-win7.json`、`win7-offline-error-amd64.png`、`offline-ping.txt`、`plugin-lifecycle-offline-amd64-win7.log` |
| AC-6 运行中拒绝 | **通过**：三组运行态守卫测试在 Win7 双架构通过 | `webchat-tests-*-win7.log` |
| AC-7 证据归档 | **通过**：命令、日志、通过数/失败数、截图均在证据目录 | `docs/evidence-v3.7.0-plugin-win7/` |
| AC-8 `go test` / `evalrun` | **通过（范围说明）**：宿主机全量 `go test ./... -p 2` 绿；VM 内交叉测试二进制与 `evalrun` 双架构绿；VM 未装 Go，未在 guest 内执行全量 `go test` | 第 2/3 节；`evalrun-*-win7.*` |

## 5. 边界

- AC-3 的真实模型对话由 `cmd/pluginchat` 驱动同一 Agent 循环完成，没有在 WebView2 输入框里手动点击发送；模型是真实 DeepSeek 端点，不是 mock。
- 没有原生 32 位 Win7 VM；386 是 Win7 x64 的 WOW64。
- VM 没有使用快照；测试只新增了测试 exe 和 x86 WebView2 运行时，没有覆盖原安装的 v3.6.0 exe。
- Win7 VM 没有 Go 工具链；AC-8 的全量 `go test ./...` 是宿主机结果，VM 内是交叉编译的测试二进制结果。

## 6. 证据

- [`docs/evidence-v3.7.0-plugin-win7/README.md`](evidence-v3.7.0-plugin-win7/README.md)
- 自检：`selftest-amd64-win7.md/json`、`selftest-386-win7.md/json`
- UI：`ui-probe-amd64-win7.json`、`ui-probe-386-win7.json`、`ui-probe-offline-amd64-win7.json`、`ui-probe-offline-error-amd64-win7.json`、`win7-offline-error-amd64.png`
- 插件：`plugin-lifecycle-amd64-win7.log`、`plugin-lifecycle-386-win7.log`、`plugin-lifecycle-offline-amd64-win7.log`
- 真实模型：`pluginchat-deepseek-amd64-win7.log`、`pluginchat-deepseek-386-win7.log`
- 测试：`plugin-tests-*-win7.log`、`webchat-tests-*-win7.log`
- 评测：`evalrun-amd64-win7.md/json`、`evalrun-386-win7.md/json`
- 环境：`vm-os.txt`、`offline-ping.txt`、`win7-app-v3.7.0.png`

## 7. 官方索引补充验证（2026-12-11）

该 VM 的公网 DNS 把 GitHub 解析到 `127.0.0.1`，Gitee CDN 的 HTTPS 也超时（百度正常），因此通过 VirtualBox NAT 宿主地址 `10.0.2.2:8642` 提供 `registry/` 的本地 HTTP 镜像，验证客户端真实拉取、官方公钥验签和缓存路径：

```text
# 在线（amd64 / 386 WOW64）
marketprobe -url http://10.0.2.2:8642/index.json -keys index.keys -home <tmp>
OK verified=true key_id=official count=1 from_cache=false offline=false plugins=1

# 断网缓存（amd64，同 home）
marketprobe ... -offline
OK verified=true key_id=official count=1 from_cache=true offline=true plugins=1
```

- 官方示例包在同一 VM 上的生命周期：amd64 / 386（WOW64）均 PASS。
- 证据：`docs/evidence-v3.7.0-plugin-win7/marketprobe-win7.txt`。
- 未完成：默认公网 URL 在该 VM 的可达性；这是 VM 网络限制，不是索引验签失败。
