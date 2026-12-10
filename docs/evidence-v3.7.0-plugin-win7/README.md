# Win7 插件验证证据（v3.7.0，2026-12-10）

本目录是 SPEC-014 在 **Win7 SP1 x64 VM** 上的实测证据。结论：`win7_verified=true`。

## 1. 环境

| 项 | 值 |
| :--- | :--- |
| VM | VirtualBox `win7agent`，VirtualBox 7.0.20r163906 |
| 客户机 | Windows 7 Ultimate SP1，6.1.7601，x64，4 GB |
| 账号 | `agent`（管理员，自动登录） |
| 共享目录 | `wh` → `D:\win7harness\vm-share`，客户机 `Z:` |
| 测试程序 | `dist/WIN7Harness-amd64.exe` / `dist/WIN7Harness-386.exe`，v3.7.0 |
| WebView2 | 109.0.1518.78：x64 为安装包自带；x86 由 `scripts/fetch_webview2.ps1 -Arch x86` 拉取后放入 VM |
| 安装目录 | `C:\Users\agent\AppData\Local\Programs\WIN7Harness`（原 v3.6.0 保留） |
| 测试隔离 | 新 exe 以 `Win7Harness-plugin-test*.exe` 运行；自检/探针/插件用独立 `WIN7HARNESS_HOME` 或 `%TEMP%` 目录 |

## 2. 结果总览

| 用例 | 结果 | 证据 |
| :--- | :--- | :--- |
| 自检 amd64 | **75 pass / 0 fail / 2 skip（77）** | `selftest-amd64-win7.md/json` |
| 自检 386（WOW64） | **75 pass / 0 fail / 2 skip（77）** | `selftest-386-win7.md/json` |
| UI 探针 amd64 | **269/269**，failures=0，errors=0 | `ui-probe-amd64-win7.json` |
| UI 探针 386 | **269/269**，failures=0，errors=0 | `ui-probe-386-win7.json` |
| 物理断网 UI 探针 amd64 | **269/269**，`ping 8.8.8.8` 100% 丢包 | `ui-probe-offline-amd64-win7.json`、`offline-ping.txt` |
| 断网市场错误横幅 amd64 | **270/270**，错误文案可见并截图 | `ui-probe-offline-error-amd64-win7.json`、`win7-offline-error-amd64.png` |
| 物理断网本地插件 amd64 | **PASS**，全生命周期 | `plugin-lifecycle-offline-amd64-win7.log` |
| 真实模型对话 amd64 | **PASS**：DeepSeek 调用插件工具，返回 `echo:hi` | `pluginchat-deepseek-amd64-win7.log` |
| 真实模型对话 386 | **PASS**，同上 | `pluginchat-deepseek-386-win7.log` |
| 插件生命周期 amd64 | **PASS**：install → enable → `echo:hi` → upgrade → `echo:hi` → rollback → `echo:hi` → disable → uninstall | `plugin-lifecycle-amd64-win7.log` |
| 插件生命周期 386 | **PASS**，同上 | `plugin-lifecycle-386-win7.log` |
| `internal/plugin` 测试 amd64 | **35 pass / 0 fail** | `plugin-tests-amd64-win7.log` |
| `internal/plugin` 测试 386 | **35 pass / 0 fail** | `plugin-tests-386-win7.log` |
| `internal/webchat` 插件测试 amd64 | **8 pass / 0 fail / 1 skip**（无 Python，跳过 MCP e2e） | `webchat-tests-amd64-win7.log` |
| `internal/webchat` 插件测试 386 | **8 pass / 0 fail / 1 skip** | `webchat-tests-386-win7.log` |
| 评测基线 amd64 | **37 pass / 0 fail / 7 skip**，pass@1 100%（base），agent/model 未运行 | `evalrun-amd64-win7.md/json` |
| 评测基线 386 | **37 pass / 0 fail / 7 skip**，pass@1 100%（base） | `evalrun-386-win7.md/json` |
| 运行截图 | v3.7.0 在 Win7 桌面运行 | `win7-app-v3.7.0.png` |

自检的 2 个 skip 均为环境原因：ST16 未启用模型连通性探测；ST40 未安装 Git。没有新增 FAIL。

## 3. 关键命令

在宿主机通过 VirtualBox Guest Additions 执行：

```powershell
# 自检（amd64 / 386）
Z:\pluginval\selftest-amd64.exe -out C:\Users\agent\AppData\Local\Temp\w7h-selftest-amd64 C:\Users\agent\AppData\Local\Temp\w7h-ws-amd64
Z:\pluginval\selftest-386.exe   -out C:\Users\agent\AppData\Local\Temp\w7h-selftest-386   C:\Users\agent\AppData\Local\Temp\w7h-ws-386

# UI 探针（amd64；386 使用 -386.exe 和 WebView2 x86）
powershell -NoProfile -ExecutionPolicy Bypass -File Z:\pluginval\webui_probe.ps1 `
  -Exe C:\Users\agent\AppData\Local\Programs\WIN7Harness\Win7Harness-plugin-test.exe `
  -Runtime C:\Users\agent\AppData\Local\Programs\WIN7Harness\WebView2\109.0.1518.78\x64 `
  -ProbeHome C:\Users\agent\AppData\Local\Temp\w7h-ui-amd64 `
  -Report Z:\pluginval\ui-amd64.json

# 插件生命周期（v1/v2 由 build-example.ps1 用同一临时作者密钥生成）
Z:\pluginval\plugine2e-amd64.exe -zip Z:\pluginval\example-echo-1.0.0.zip `
  -upgrade-zip Z:\pluginval\example-echo-2.0.0.zip `
  -id example-echo -tool echo -text hi `
  -home C:\Users\agent\AppData\Local\Temp\w7h-plugin-e2e-amd64

# 交叉编译的测试二进制
Z:\pluginval\plugin.test-amd64.exe  -test.run "Depend|Upgrade|Rollback|Runtime|Index|Error|Offline" -test.v
Z:\pluginval\webchat.test-amd64.exe -test.run "Plugin|RecentError" -test.v

# 真实模型对话（API Key 只在临时环境变量里，不落盘）
set DEEPSEEK_API_KEY=<由宿主机注入>
Z:\pluginval\pluginchat-amd64.exe -zip Z:\pluginval\example-echo-1.0.0.zip ^
  -id example-echo -tool echo -text hi ^
  -home C:\Users\agent\AppData\Local\Temp\w7h-plugin-chat-amd64 ^
  -base https://api.deepseek.com/v1 -model deepseek-chat -timeout 180s

# 评测基线（不带 -model，模型用例跳过）
Z:\pluginval\evalrun-amd64.exe -out Z:\pluginval\eval-amd64 -tmp C:\Users\agent\AppData\Local\Temp\harness-eval-amd64
```

386 版本使用 `*-386.exe`、`WebView2\...\x86` 和 `example-echo-*-386.zip`。

## 4. 测试包说明

`plugin-lifecycle-*` 使用的 v1/v2 ZIP 是本次用 `docs/examples/build-example.ps1` 在 `docs/examples/build` 生成的临时包，v1/v2 使用**同一作者密钥**，因此升级不会触发“发布者变更”拒绝。它们不是仓库里已提交的示例 ZIP；构建目录和私钥已被 `.gitignore` 忽略。测试包 SHA256：

```text
example-echo-1.0.0.zip  a89276a781125fdf0bcce3f1e22de940c831912474955867a7f8f78a41b18d2d
example-echo-2.0.0.zip  5db108929be9af1cfd498813bec16715e6853de789bef1f0a6c8c8e131366feb
```

发布产物 SHA256：

```text
WIN7Harness-amd64.exe  0f21a641e1256c843505d6b7c73c2b40ccc45bce5bfb0072dc37da94751c27db
WIN7Harness-386.exe    623c8a10ad087b7f51897461840ee4af7e9690b24b7ed5a5b4248441b6d1cab7
```

## 5. 物理断网

```powershell
VBoxManage controlvm win7agent setlinkstate1 off
# 客户机 ping 8.8.8.8：100% loss
Z:\pluginval\run-ui-offline-amd64.cmd          # UI 探针 269/269
Z:\pluginval\run-plugine2e-amd64.cmd          # 本地 ZIP 全生命周期 PASS
VBoxManage controlvm win7agent setlinkstate1 on
```

断网只影响市场刷新；本地 ZIP 安装、启用、工具调用和升级/回滚不依赖网络。UI 探针的 `plugin-market-entry` / `plugin-market-offline-empty` 均通过。

错误横幅用例：在断网环境把市场地址设为 `http://127.0.0.1:1/index.json`，探针触发刷新并滚到插件市场卡片；报告 `plugin-market-offline-error=pass`，总检查数 **270/270**，截图 `win7-offline-error-amd64.png`。错误文案为 `检查失败：插件下载失败（index）… connection refused`。

## 6. 边界与说明

- AC-3 的“对话调用”由 `cmd/pluginchat` 驱动同一 Agent 循环，使用真实 DeepSeek 端点（`deepseek-chat`）返回 `tool_calls`，Harness 执行 `mcp_plugin_example-echo_echo` 并得到 `echo:hi`；不是 mock。它没有在 WebView2 输入框里手动点击发送，界面侧由现有 269 项探针覆盖。
- AC-5 的断网/缓存行为由物理断网 UI 探针、`plugin-market-offline-error`（270/270 + 截图）和 `internal/plugin` 的 `TestFetchIndexOfflineModeUsesCache`、`TestFetchIndexNoCacheFailure` 等在 Win7 上覆盖；本地 ZIP 安装不依赖网络。
- AC-6 的“运行中拒绝”由 `internal/webchat` 的 `TestPluginLifecycleBlockedByScheduler/OneSession/ManySessions` 在 Win7 上覆盖。
- 未在 VM 内安装 Go 工具链，因此 AC-8 的“全量 `go test ./...`”使用宿主机全量结果（预检）加 VM 内交叉编译的插件/会话测试二进制；`evalrun` 在 VM 内双架构实跑，模型用例按设计跳过。
- VM 未使用快照；测试只新增了测试 exe 和 x86 WebView2 运行时，没有覆盖原安装的 v3.6.0 exe。
- 错误横幅截图使用 `WIN7H_WEBCHAT_PROBE_STAY` 测试钩子：仅在探针环境绑定 `probeStay` 并禁止自动关窗；正常启动不设置该变量，不改变产品行为。
- 真实模型 API Key 只经临时环境变量传给 `cmd/pluginchat`，未写入配置、证据或仓库。
