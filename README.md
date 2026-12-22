<p align="center">
  <img src="assets/banner-v3.png" alt="WIN7 Harness — 自带 WebView2 的 Win7 编程智能体" width="100%">
</p>

<p align="center">
  <img src="assets/logo.png" alt="WIN7 Harness 图标" width="28">
  <img src="https://img.shields.io/badge/Windows-7%20SP1-0078D6?style=flat-square&logo=windows" alt="Windows 7 SP1">
  <img src="https://img.shields.io/badge/Go-1.20.14-00ADD8?style=flat-square&logo=go" alt="Go 1.20.14">
  <img src="https://img.shields.io/github/v/release/MC5lan/WIN7Harness?style=flat-square&color=E0663B" alt="Latest release">
  <img src="https://img.shields.io/github/stars/MC5lan/WIN7Harness?style=flat-square&color=FFB300" alt="Stars">
  <img src="https://github.com/MC5lan/WIN7Harness/actions/workflows/ci.yml/badge.svg" alt="CI">
  <img src="https://img.shields.io/badge/license-MIT-blue?style=flat-square" alt="License: MIT">
</p>

<p align="center">
  <b>把现代 AI 编程智能体带到 Windows 7 SP1。</b><br>
  静态 Go 核心 + 随包分发的 WebView2 Fixed 109 界面；不装系统 Evergreen、.NET 或 Electron。<br>
  32/64 位分架构安装包，单架构单文件下载。
</p>

<p align="center">
  <a href="GUIDE.md"><b>📖 完整使用指南</b></a> ·
  <a href="docs/README.md">文档索引</a> ·
  <a href="CHANGELOG.md">更新日志</a>
</p>

> [!NOTE]
> **项目状态：v1.1.0，活跃维护。** 中文是主文档，English README 见 [README.en.md](README.en.md)。
> 使用 **MIT License**，可个人/商业使用、修改与私有部署；商业支持见 [COMMERCIAL.md](COMMERCIAL.md)。
> 支持 Win7 SP1 x64 原生与 WOW64、Windows 10/11；原生 32 位 Win7 不在验证基线内。详见 [兼容性](docs/COMPATIBILITY.md)。
> **安全**：Win7 与 Go 1.20 均已停止上游安全更新，高风险环境请使用隔离 VM / 低权限用户；见 [SECURITY.md](SECURITY.md) 与 [已知限制](docs/known-limitations.md)。

---

##  下载

### 小分发包（推荐首次安装，约 5 MB）

[`WIN7Harness-Downloader.exe`](https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-Downloader.exe)（[GitHub 直连](https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-Downloader.exe)）会自动识别系统架构（amd64 / 386），从多线镜像站下载对应架构的 Setup 安装包，校验 SHA-256 后自动启动安装向导；界面与主程序保持同一套设计风格，单文件即可运行。

### GitHub（推荐，单文件）

| 系统 | 安装包 | 便携包 |
| :--- | :--- | :--- |
| **64 位 Windows 7** | [`WIN7Harness-v1.1.0-amd64-Setup.exe`](https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-amd64-Setup.exe) | [`WIN7Harness-v1.1.0-amd64-win7.zip`](https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-amd64-win7.zip) |
| **32 位 Windows 7** | [`WIN7Harness-v1.1.0-386-Setup.exe`](https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-386-Setup.exe) | [`WIN7Harness-v1.1.0-386-win7.zip`](https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-386-win7.zip) |

每个安装包只包含**对应架构**的 exe 与 WebView2 运行时（amd64 带 x64，386 带 x86），没有双架构合并包。下载后建议核对 [`SHA256SUMS.txt`](https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/SHA256SUMS.txt)，完整资产见 [v1.1.0 Release](https://github.com/MC5lan/WIN7Harness/releases/tag/v1.1.0)。

### 镜像站（github.akams.cn 列表，国内推荐）

访问 GitHub 不稳定时，可通过镜像前缀下载同一 Release 资产（优先 `https://github.tbap.top/`，候选域名来自 github.akams.cn 代理列表，客户端自动按多线顺序回退；签名与 SHA256 校验不变，已全面替代原 Gitee 镜像。github.akams.cn 本身是导航页，不支持直接拼路径）：

| 系统 | 安装包（镜像） | 便携包（镜像） |
| :--- | :--- | :--- |
| **64 位 Windows 7** | [`WIN7Harness-v1.1.0-amd64-Setup.exe`](https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-amd64-Setup.exe) | [`WIN7Harness-v1.1.0-amd64-win7.zip`](https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-amd64-win7.zip) |
| **32 位 Windows 7** | [`WIN7Harness-v1.1.0-386-Setup.exe`](https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-386-Setup.exe) | [`WIN7Harness-v1.1.0-386-win7.zip`](https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-386-win7.zip) |

校验文件：[`SHA256SUMS.txt`（镜像）](https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/SHA256SUMS.txt)。软件内自动更新与官方插件市场同样默认镜像优先、GitHub 直连兜底。

---

## 快速开始

1. **下载安装包**：64 位用 `-amd64-Setup.exe`，32 位用 `-386-Setup.exe`。
2. **安装**：可选“仅当前用户”（免管理员）、“所有用户”或“便携安装（U 盘）”。
3. **配置模型**：首次启动打开设置，填 Base URL / API Key / 模型 ID，或点“拉取模型”；本地模型（Ollama 等）通常不需要 Key。
4. **选工作区**：选择代码目录，不要把程序目录或 `data` 目录选成工作区。
5. **开始对话**：例如“看一下 `D:\proj` 里有哪些 Go 文件，帮我加个 Makefile。”

常用命令：`/help` `/doctor` `/status` `/context` `/model` `/dir` `/resume` `/update` `/selftest`；`Ctrl+K` 打开命令面板。

安装路径、便携模式、CLI 参数与排障见 **[GUIDE.md](GUIDE.md)**。

---

##  核心能力

| 类别 | 能力 |
| :--- | :--- |
|  **模型** | 支持 OpenAI Chat Completions（兼容端点）、OpenAI Responses API、Anthropic Messages（Claude）与 Google Gemini 原生协议；支持流式、工具调用、思考强度、提示缓存、模型列表拉取、自动降级。可保存多个端点随时切换。 |
|  **多会话** | 每会话独立引擎/历史/运行态；可同时运行多个会话，切换不打断；后台任务有并发上限。 |
|  **编程智能体** | 文件读写/搜索、代码索引、命令执行、测试、Git、补丁逐段审阅、跨会话长期记忆（用户级/项目级）与可视化管理、技能包、MCP、子代理、并发任务。 |
|  **办公文档** | Word / Excel / PowerPoint / Visio 生成与读取；无 Office 时纯 Go 兜底，有 Office 时可套模板、导出 PDF。 |
|  **工具插件** | 本地 ZIP / 签名索引安装、权限确认、启停/升级/回滚、MCP 工具注入；插件不是沙箱。 |
|  **浏览器自动化** | 独立 WebView2 host、内网域名白名单、登录态隔离、同源 iframe、表格导出、受控下载。 |
|  **会话 UI** | 附件拖拽/粘贴、Markdown 安全渲染、SVG 工具状态、可折叠工具卡、历史窗口化、生成中插话/排队（截断草稿 + 工具边界软转向 + 队列条 + 插话分界线）、浅色/深色/高对比主题、中英文界面切换。 |
|  **安全** | 权限模式（ask/auto/plan）、默认询问、高危命令确认、补丁 diff 审阅、Key DPAPI/密码加密、更新 SHA256 + Ed25519。 |
|  **部署** | 标准安装、当前用户安装、便携 U 盘模式、U 盘密码、托盘、单实例窗口激活。 |
|  **可运维** | 89 项自检、`/doctor`、崩溃转储、一键诊断包、用量成本、预算限制、自动验证、LSP/MCP 受限令牌与 Job 限额。 |

---

##  文档导航

| 文档 | 说明 |
| :--- | :--- |
| **[完整使用指南](GUIDE.md)** | 每个功能怎么用：安装、输入框、权限、自动化、资料库、研究、CLI、排障 |
| [文档索引](docs/README.md) | 当前文档与历史版本化文档入口 |
| [架构](docs/ARCHITECTURE.md) | 分层、Agent 状态机、工具/权限、数据目录、更新 |
| [兼容性](docs/COMPATIBILITY.md) | Win7/Go/WebView2、安全沙箱、已知限制、验证 |
| [插件规范](https://github.com/zarakane1337-arch/WIN7Harness-Official-Plugins) | 插件包、清单、签名、索引与生命周期（已迁至官方插件仓库） |
| [官方插件索引](https://github.com/zarakane1337-arch/WIN7Harness-Official-Plugins) | 签名索引、信任根、构建/签名/上架流程（已迁至官方插件仓库） |
| [插件 SPEC](docs/specs/index.md) | 插件与浏览器核心票据、覆盖表与实现状态 |
| [WebView2 UI](docs/webview2-ui.md) | 页面结构、探针、Win7 验证与打包 |
| [发布流程](docs/release-process.md) | 版本、tag、签名与镜像站下载 |
| [威胁模型](docs/threat-model.md) | 信任边界、攻击者能力与缓解 |
| [已知限制](docs/known-limitations.md) | 沙箱、插件、远程台、MCP、更新与 UI 当前缺口 |
| [Win7 验证](docs/win7-validation.md) | 真机/VM 判定口径、脚本与证据 |
| [更新日志](CHANGELOG.md) | 版本演进 |
| [贡献指南](CONTRIBUTING.md) | 红线、构建、验证与 PR 规范 |
| [安全策略](SECURITY.md) | 漏洞报告与数据处理 |

---

##  构建

要求：**Go 1.20.14**、`rsrc.exe`、**Inno Setup 6.7.x**（仅 Windows 打包安装器）。

```powershell
# 全量单元测试
go test ./...

# 下载/刷新 WebView2 Fixed 109（仓库已有缓存时可跳过）
powershell -ExecutionPolicy Bypass -File scripts\fetch_webview2.ps1

# 构建双架构 exe + 分架构安装包
powershell -ExecutionPolicy Bypass -File build\build-release.ps1 -Test -WebView2
```

Win7 真机/VM 验证脚本（`scripts\win7_validation.ps1`、`scripts\win7_ui_probe.ps1`）与更多细节见 [CONTRIBUTING.md](CONTRIBUTING.md) 和 [docs/win7-validation.md](docs/win7-validation.md)。

---

##  授权

**MIT License**：允许个人与商业使用、修改、私有部署、二次分发；保留 [LICENSE](LICENSE) 与版权声明即可。不得使用项目名称/图标暗示官方背书。第三方组件遵循各自许可证，见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)；商业支持见 [COMMERCIAL.md](COMMERCIAL.md)。

---

##  免责声明

本软件按“现状”提供，不附带任何明示或暗示担保。模型输出、工具执行和命令运行可能出错；请在重要项目上使用版本控制并自行审查改动。API 调用费用由你的服务商账户承担。

<p align="center">
  <sub>Built with Go 1.20.14 · WebView2 Fixed 109 · Windows 7 SP1 · 无 .NET / Electron</sub>
</p>
