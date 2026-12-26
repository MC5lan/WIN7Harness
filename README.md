<p align="center">
  <img src="assets/banner-v3.png" alt="WIN7 Harness" width="100%">
</p>

<p align="center">
  面向 Windows 7 SP1 的本地 AI 编程智能体
</p>

<p align="center">
  <a href="https://github.com/MC5lan/WIN7Harness/releases/latest"><img src="https://img.shields.io/github/v/release/MC5lan/WIN7Harness?style=flat-square&color=E0663B" alt="Release"></a>
  <a href="https://github.com/MC5lan/WIN7Harness/actions/workflows/ci.yml"><img src="https://github.com/MC5lan/WIN7Harness/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue?style=flat-square" alt="License: MIT"></a>
</p>

<p align="center">
  <sub>Go 1.20.14 · WebView2 Fixed 109 · 无 .NET / Electron / 系统运行时依赖</sub>
</p>

<p align="center">
  中文 · <a href="README.en.md">English</a> · <a href="GUIDE.md">使用指南</a> · <a href="CHANGELOG.md">更新日志</a>
</p>

---

## 简介

WIN7 Harness 把现代 AI 编程智能体带到 **Windows 7 SP1**。单一 Go 静态核心承载 Agent、工具与会话，界面使用随包分发的 WebView2 Fixed 109，无需安装系统 Evergreen、.NET 或 Electron。提供 x64 与 x86 分架构安装包，以及自动识别架构、从镜像站下载并校验的小分发包。

- 运行平台：Windows 7 SP1 x64（原生 / WOW64）与 Windows 10/11；原生 32 位 Win7 不在验证基线内。
- 授权与支持：MIT License，可个人/商业使用、修改与私有部署；商业支持见 [COMMERCIAL.md](COMMERCIAL.md)。
- 安全提示：Windows 7 与 Go 1.20 已停止上游安全更新，高风险环境请使用隔离 VM 或低权限账户；详见 [SECURITY.md](SECURITY.md) 与 [已知限制](docs/known-limitations.md)。

---

## 下载

**推荐：小分发包（约 5 MB）**

[`WIN7Harness-Downloader.exe`](https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-Downloader.exe) · [GitHub 直连](https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-Downloader.exe)

自动识别 amd64 / 386，从多线镜像站下载对应架构的安装包，校验 SHA-256 后启动安装向导。

**直接下载**

| 系统 | 安装包 | 便携包 |
| :--- | :--- | :--- |
| **Windows 7 x64** | [镜像](https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-amd64-Setup.exe) · [GitHub](https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-amd64-Setup.exe) | [镜像](https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-amd64-win7.zip) · [GitHub](https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-amd64-win7.zip) |
| **Windows 7 x86** | [镜像](https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-386-Setup.exe) · [GitHub](https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-386-Setup.exe) | [镜像](https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-386-win7.zip) · [GitHub](https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-386-win7.zip) |

每个安装包只包含对应架构的 exe 与 WebView2 运行时。校验文件：[SHA256SUMS.txt（镜像）](https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/SHA256SUMS.txt) · [GitHub](https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/SHA256SUMS.txt)；完整资产见 [v1.1.0 Release](https://github.com/MC5lan/WIN7Harness/releases/tag/v1.1.0)。

> 国内网络可优先使用镜像前缀下载；软件内更新与官方插件市场同样按多线镜像优先、GitHub 直连兜底。

---

## 插件市场

官方插件市场托管在独立仓库 **[WIN7Harness-Official-Plugins](https://github.com/zarakane1337-arch/WIN7Harness-Official-Plugins)**，客户端默认读取已签名的官方索引：

- 官方索引：`https://raw.githubusercontent.com/zarakane1337-arch/WIN7Harness-Official-Plugins/main/registry/index.json`
- 镜像索引：`https://github.tbap.top/https://raw.githubusercontent.com/zarakane1337-arch/WIN7Harness-Official-Plugins/main/registry/index.json`
- 插件仓库：`https://github.com/zarakane1337-arch/WIN7Harness-Official-Plugins`

---

## 快速开始

1. 下载并安装对应架构的安装包（或运行小分发包）。
2. 启动后打开 **设置 → 模型与端点**，填写 Base URL、API Key 与模型 ID，或点击“拉取模型”；本地模型（Ollama 等）通常无需 Key。
3. 选择一个代码目录作为工作区，不要把程序目录或 `data` 目录选为工作区。
4. 开始对话，例如：“看一下 `D:\proj` 里有哪些 Go 文件，帮我加个 Makefile。”

常用命令：`/help` `/doctor` `/status` `/context` `/model` `/dir` `/resume` `/update` `/selftest`；`Ctrl+K` 打开命令面板。详细用法见 [GUIDE.md](GUIDE.md)。

---

## 核心能力

- **多协议模型** — OpenAI Chat Completions / Responses、Anthropic Messages、Google Gemini；流式、工具调用、思考强度、提示缓存、模型发现与自动降级。
- **编程智能体** — 文件读写与搜索、命令执行、测试、Git、LSP、代码索引、补丁审阅、MCP、子代理、技能包、并行任务与后台目标循环。
- **联网搜索** — 可选 Serper 或 SearXNG。使用公开搜索页时，含汉字的查询优先发给搜狗，其他查询从 DuckDuckGo 开始。支持限时回退，新闻日期需结合原文核实。详见 [使用指南第 9.7 节](GUIDE.md)。
- **桌面与浏览器** — 截图、鼠标、窗口、剪贴板与 UIA 控件树；独立 WebView2/CDP 浏览器核心，支持隔离上下文、HAR、路由 Mock、设备仿真、Trace、录屏与视觉回归。
- **会话与记忆** — 多会话独立运行、流式插话与排队；项目级与用户级长期记忆、可视化管理、动态召回与可选自动沉淀。
- **插件与语音** — 独立官方插件仓库与签名索引，支持本地 ZIP / 市场安装、升级回滚、权限确认、WASM 沙箱与能力授权；语音插件支持云端与本地 Vosk 转写。
- **办公文档** — Word / Excel / PowerPoint / Visio 生成与读取，旧版 `.doc` / `.xls` 与 PDF 文本提取；无 Office 时纯 Go 兜底。
- **远程与界面** — 手机远程指挥台，支持断线续传、双向审批、多会话指令与运行中插话/排队；中英文界面、浅色 / 深色 / 高对比主题。
- **安全与交付** — 权限模式与高危确认、API Key 本机加密、更新 Ed25519 验签；支持当前用户、所有用户与便携 U 盘模式，内置 89 项离线自检。

---

## 架构

```text
WebView2 Fixed 109 UI
└─ internal/webchat             界面 · 设置 · 托盘 · 远程指挥台
   └─ internal/agent            Agent 状态机 · 工具轮次 · 上下文压缩 · 自动验证
      ├─ internal/llm           多协议模型客户端 · 流式 · 代理 · 重试
      ├─ internal/tools         文件 / 命令 / Git / LSP / MCP / 桌面 / 办公
      ├─ internal/browser       浏览器自动化核心（独立 host 与隔离 profile）
      ├─ pkg/plugin             MCP 服务插件 · 签名索引 · 生命周期
      ├─ internal/pluginwasm    WASM 沙箱（wazero）
      └─ internal/session       会话日志 · 快照 · 撤销 · checkpoint
```

- **静态核心**：Go 1.20.14、`CGO_ENABLED=0`，直接使用 Win32 API，无系统运行时依赖。
- **界面**：随包分发 WebView2 Fixed 109，由本地回环页面承载，启用严格 CSP 与 COM 级导航守卫。
- **扩展**：插件是标准 MCP stdio 子进程；WASM 插件运行在 wazero 沙箱中，文件与网络能力需显式授权。
- **数据**：会话消息采用追加式 `.jsonl`，元数据与正文分离；图片外置存储，历史按需分页加载。

完整分层、Agent 状态机、权限模型与数据目录见 [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)。

---

## 文档

- [完整使用指南](GUIDE.md) — 安装、输入框、权限、自动化、资料库、研究、CLI 与排障
- [架构](docs/ARCHITECTURE.md) · [兼容性](docs/COMPATIBILITY.md) · [威胁模型](docs/threat-model.md)
- [已知限制](docs/known-limitations.md) · [Win7 验证](docs/win7-validation.md) · [更新日志](CHANGELOG.md)
- [官方插件仓库](https://github.com/zarakane1337-arch/WIN7Harness-Official-Plugins) · [插件 SPEC](docs/specs/index.md) · [WebView2 UI](docs/webview2-ui.md)
- [发布流程](docs/release-process.md) · [贡献指南](CONTRIBUTING.md) · [安全策略](SECURITY.md)
- [文档索引](docs/README.md) — 全部文档与历史归档

---

## 构建

要求：**Go 1.20.14**、`rsrc.exe`、**Inno Setup 6.7.x**（仅 Windows 打包安装器）。

```powershell
# 全量测试
go test ./...

# 刷新 WebView2 Fixed 109（仓库已有缓存时可跳过）
powershell -ExecutionPolicy Bypass -File scripts\fetch_webview2.ps1

# 构建双架构 exe 与分架构安装包
powershell -ExecutionPolicy Bypass -File build\build-release.ps1 -Test -WebView2
```

Win7 真机 / VM 验证脚本与判定口径见 [CONTRIBUTING.md](CONTRIBUTING.md) 与 [docs/win7-validation.md](docs/win7-validation.md)。

---

## 授权与免责

**MIT License**：允许个人与商业使用、修改、私有部署与二次分发；保留 [LICENSE](LICENSE) 与版权声明即可，不得使用项目名称或图标暗示官方背书。第三方组件遵循各自许可证，见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

本软件按“现状”提供，不附带任何明示或暗示担保。模型输出、工具执行与命令运行可能出错；请在重要项目上使用版本控制并自行审查改动。API 调用费用由你的服务商账户承担。
