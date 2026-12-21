# 兼容性 / Compatibility

本文汇总 WIN7 Harness 的运行环境、构建约束和已知限制。

## 1. 支持矩阵

| 环境 | 状态 |
| :--- | :--- |
| Windows 7 SP1 x64 原生 | ✅ amd64 产物、UI 探针、自检、托盘、安装包实测 |
| Windows 7 SP1 x64 上的 WOW64 | ✅ 386 产物、WebView2 x86、UI 探针、自检实测 |
| 原生 32 位 Windows 7 SP1 | ⏭ 已明确跳过，不在验证基线内；386 产物在 Win7 x64 的 WOW64 实测 |
| Windows 10 / 11 | ✅ 共用同一套二进制 |

建议补丁：KB2533623、KB4474419、KB4490628、KB3140245（TLS / 根证书 / 更新相关）。

## 2. 构建与运行时

- **Go 1.20.14**：最后一个支持 Windows 7 的 Go 版本；`go.mod` 锁定 1.20。该版本已不再获得安全更新（见 [已知限制](known-limitations.md)），高风险场景建议隔离运行。
- **WebView2 Fixed 109**：随包分发，不安装系统 Evergreen；CSP 为 `default-src 'none'` + nonce。
- **架构**：amd64 / 386 分开打包；安装包只包含对应架构的 exe 与 WebView2。
- **插件**：标准 MCP stdio 子进程；支持本地 ZIP 和签名索引，插件以当前用户权限运行，不是沙箱。
- **浏览器自动化**：独立 WebView2 host 与 `browser-profile`；受域名白名单、只读/交互策略和受控下载限制。
- **TLS**：Win7 根证书库较旧；支持系统 CA、补充 CA 文件、代理与 `TLSInsecure`（高风险，需用户显式开启）。
- **模型接口协议**：支持 OpenAI Chat Completions（默认，兼容端点）、OpenAI Responses API、Anthropic Messages（Claude）与 Google Gemini generateContent；统一流式、工具调用、思考与 token 用量。Gemini 原生协议仅支持内联 data URL 图片，远程图片 URL 会以占位文本提示。
- **跨会话记忆**：项目级记忆在工作区 `.harness/memory.md`；用户级记忆在本机数据目录 `user-memory.md`（纯文本，随数据目录/便携模式保存），跨会话与工作区共享，支持设置页管理、`/remember` 与 `memory_save/search/list` 的 `scope` 参数。
- **离线**：本地模型 / 私有 OpenAI 兼容端点（以及其他协议兼容网关）可用；程序不内置遥测。

## 3. 安全与沙箱

- 权限模式：`ask`（默认）/ `auto` / `plan`。
- 命令守卫：只读白名单自动放行；未知/写命令默认询问；高危命令强制确认或拒绝。
- 沙箱：新配置默认 `restricted`（受限令牌），另有 `low`（+ Low IL）与 `off`（兼容）；覆盖命令、后台任务、MCP、LSP，hooks 走命令执行；不是 AppContainer，不提供文件系统强隔离。
- 子进程：Job Object 限制内存、进程数、优先级与总用户态 CPU 时间；取消/超时会收整棵进程树。Win7 不支持 CPU rate control。
- 路径：`Clean + EvalSymlinks`，junction/符号链接越界按工作区外处理。
- 更新：`signature_v2`（Ed25519）+ SHA256SUMS；v1 signature 兼容已移除。

## 4. 已知限制

- 无容器级隔离；在不可信项目里执行代码前请先看确认弹窗。
- 插件和浏览器自动化不是沙箱；插件以当前用户权限运行，浏览器自动化受白名单/只读策略约束但仍可能被恶意页面诱导。
- Low IL 下部分写操作会失败，这是预期行为。
- 原生 32 位 Win7 已明确跳过，不作为验证要求；WOW64 已覆盖 386 产物。
- 远程指挥台、MCP、自动更新依赖网络与代理环境；企业网络需补充 CA。
- 详细清单见 [known-limitations.md](known-limitations.md)。

## 5. 验证

- `go test ./... -count=1`
- `go run ./cmd/evalrun`（base pass@1）
- `scripts/win7_validation.ps1`（Win7 真机/VM）
- `scripts/webui_probe.ps1`（WebView2 UI）
- 安装包/便携包根目录 `selfcheck.bat`（离线自检，报告写入 `selftest-report\`）

当前 Win7 证据见 [win7-validation.md](win7-validation.md)。
