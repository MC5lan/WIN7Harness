# Win7 插件功能验证（2026-12-10）

> 状态：**预检完成；Win7 SP1 VM 实测待跑**。
> 本机是 Windows 11（10.0.26200），没有 VirtualBox/VMware/Hyper-V 的 Win7 VM，因此本文不把“Windows 11 通过”写成 Win7 通过。预检报告里的 `win7_verified` 均为 `false`。

## 1. 预检环境与产物

| 项 | 值 |
| :--- | :--- |
| 预检系统 | Windows 11 家庭中文版 10.0.26200，x64 |
| 构建工具链 | Go 1.20.14，`CGO_ENABLED=0`，`GOOS=windows` |
| amd64 产物 | `dist/WIN7Harness-amd64.exe`，SHA256 `0f21a641e1256c843505d6b7c73c2b40ccc45bce5bfb0072dc37da94751c27db` |
| 386 产物 | `dist/WIN7Harness-386.exe`，SHA256 `623c8a10ad087b7f51897461840ee4af7e9690b24b7ed5a5b4248441b6d1cab7` |
| 完整包 | 本次只构建 EXE（`-SkipInstaller`，未带 WebView2）；VM 请用完整包 |

## 2. 预检结果（Windows 11，不能替代 Win7）

- 离线自检 amd64：**PASS=76 / FAIL=0 / SKIP=1 / TOTAL=77**
- 离线自检 386（WOW64）：**PASS=76 / FAIL=0 / SKIP=1 / TOTAL=77**
- UI 探针 amd64：**269/269**，failures=0，errors=0；包含「插件市场入口」「离线空态」检查
- 全量 Go 测试：`go test ./... -p 2` 全绿
- 示例索引校验：
  ```text
  index signature OK (demo-index)
  OK example-echo 1.0.0 sha256=97d2837fd290
  OK
  ```
- 示例插件核心链路：安装 → 启用 → MCP 启动 → `mcp_plugin_example-echo_echo` 返回 `echo:hi`（`cmd/plugincheck` 测试）
- 未跑：386 UI 探针（本机只有 Fixed 109 x64 运行时，缺 x86）

证据：

- [`docs/evidence-v3.7.0-plugin-preflight/selftest-amd64-win11.md`](evidence-v3.7.0-plugin-preflight/selftest-amd64-win11.md)
- [`docs/evidence-v3.7.0-plugin-preflight/selftest-386-win11.md`](evidence-v3.7.0-plugin-preflight/selftest-386-win11.md)
- [`docs/evidence-v3.7.0-plugin-preflight/ui-probe-amd64-win11.json`](evidence-v3.7.0-plugin-preflight/ui-probe-amd64-win11.json)

## 3. Win7 SP1 VM 实测清单

> 用 Win7 SP1 x64 VM；先打快照。每个架构用完整包（带对应 WebView2 x86/x64）。

### 3.1 启动与自检

```powershell
# amd64
powershell -ExecutionPolicy Bypass -File scripts\win7_validation.ps1 -Go C:\go1.20\bin\go.exe
# 386（WOW64）
powershell -ExecutionPolicy Bypass -File scripts\win7_validation.ps1 -Go C:\go1.20\bin\go.exe -Exe dist\WIN7Harness-386.exe
```

记录 `PASS/FAIL/SKIP`；要求无新增 FAIL，`win7_verified=true`。

### 3.2 UI 探针

```powershell
powershell -ExecutionPolicy Bypass -File scripts\win7_ui_probe.ps1 -Exe dist\WIN7Harness-amd64.exe
powershell -ExecutionPolicy Bypass -File scripts\win7_ui_probe.ps1 -Exe dist\WIN7Harness-386.exe
```

要求双架构通过，且包含 `plugin-market-entry` / `plugin-market-offline-empty`。

### 3.3 本地插件全流程（AC-3）

1. 复制 `docs\examples\example-echo-1.0.0.zip` 到 VM。
2. 打开 设置 → 扩展 → 工具插件 → 本地插件 ZIP，填该路径。
3. 预览 → 确认安装；列表出现 `example-echo`，默认禁用。
4. 启用 → 确认权限与“不是沙箱”；状态显示已连接/工具数。
5. 配置模型后，在对话里让模型调用 `mcp_plugin_example-echo_echo`，参数 `{"text":"hi"}`，应返回 `echo:hi`。
6. 禁用 → 工具消失；卸载 → 插件目录与配置记录删除。

### 3.4 升级与回滚（AC-4）

核心脚本用例（在 VM 上执行，使用真实目录/配置）：

```powershell
go test ./internal/plugin -run "Upgrade|Rollback" -count=1
```

若要在界面里走完整市场升级：

1. 用示例构建脚本生成 v2：
   ```powershell
   powershell -File docs\examples\build-example.ps1 -Version 2.0.0 -Go C:\go1.20\bin\go.exe
   ```
2. 托管 `docs\examples\build`（任意本地 HTTP 静态服务器），设置 `plugin_index_url` 指向 `index.json`，`plugin_index_keys` 用 `build\index.keys`。
3. 市场检查 → 安装 v1 → 更新到 v2 → 确认工具集切换 → 回滚到 v1。
4. 记录升级/回滚后 `config.json` 的 `version`/`previous` 与插件目录。

### 3.5 离线与运行态（AC-5/6）

- 断网后打开市场：显示离线/缓存或错误，不阻塞对话与设置其他页。
- 本地 ZIP 安装仍可用。
- 启动一个长任务，尝试禁用/卸载/升级插件：应被拒绝，任务继续。

### 3.6 证据

- 双架构自检报告（`win7-validation.md/json`）
- 双架构 UI 探针报告
- 插件安装/启用/工具调用/卸载截图或日志
- 升级/回滚前后 `config.json` 脱敏片段与目录列表
- 记录时间、VM 快照名、完整包 SHA256

## 4. SPEC-014 验收对照

| AC | 结果 | 证据 |
| :--- | :--- | :--- |
| AC-1 双架构启动/自检 | 预检通过；Win7 待跑 | 第 2 节 / VM 3.1 |
| AC-2 UI 探针含插件市场 | amd64 预检通过；386/Win7 待跑 | UI 报告 / VM 3.2 |
| AC-3 安装→启用→调用→禁用→卸载 | 核心脚本预检通过；Win7 UI 待跑 | `cmd/plugincheck` / VM 3.3 |
| AC-4 升级/回滚 | 单测通过；Win7 待跑 | VM 3.4 |
| AC-5 离线 | 预检空态通过；Win7 待跑 | VM 3.5 |
| AC-6 运行中拒绝 | 单测通过；Win7 待跑 | VM 3.5 |
| AC-7 证据归档 | 预检已归档；Win7 待补 | 本文 + evidence |
| AC-8 `go test`/`evalrun` | `go test -p 2` 通过；`evalrun` 待跑 | VM |

> 只有第 3 节在 Win7 SP1 VM 上全部完成后，才能把 SPEC-014 标为 `done`。
