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
  <a href="https://gitee.com/mc5lan/WIN7Harness"><img src="https://img.shields.io/badge/Gitee-镜像-C71D23?style=flat-square&logo=gitee" alt="Gitee 镜像"></a>
</p>

<p align="center">
  <b>把现代 AI 编程智能体带到 Windows 7 SP1。</b><br>
  静态 Go 核心 + 随包分发的 WebView2 Fixed 109 界面；不装系统 Evergreen、.NET 或 Electron。<br>
  32/64 位分架构安装包，单架构单文件下载。
</p>

<p align="center">
  <a href="GUIDE.md"><b>📖 完整使用指南</b></a> · 每个功能怎么用、参数、限制与故障排查
</p>

> [!NOTE]
> **项目状态：v3.6.0，活跃维护。** 中文是主文档，English README 见 [README.en.md](README.en.md)。
> **先读：[完整使用指南 GUIDE.md](GUIDE.md)**——每个功能怎么用、参数、限制和故障排查。
> 使用 **MIT License**，可个人/商业使用、修改、私有部署；保留 `LICENSE` 与版权声明即可。
> 商业支持与定制见 [COMMERCIAL.md](COMMERCIAL.md)。

---

## ⬇️ 下载

### GitHub（推荐，单文件）

| 系统 | 安装包 | 便携包 |
| :--- | :--- | :--- |
| **64 位 Windows 7** | [`WIN7Harness-v3.6.0-amd64-Setup.exe`](https://github.com/MC5lan/WIN7Harness/releases/latest/download/WIN7Harness-v3.6.0-amd64-Setup.exe) · 约 151 MB | [`WIN7Harness-v3.6.0-amd64-win7.zip`](https://github.com/MC5lan/WIN7Harness/releases/latest/download/WIN7Harness-v3.6.0-amd64-win7.zip) |
| **32 位 Windows 7** | [`WIN7Harness-v3.6.0-386-Setup.exe`](https://github.com/MC5lan/WIN7Harness/releases/latest/download/WIN7Harness-v3.6.0-386-Setup.exe) · 约 137 MB | [`WIN7Harness-v3.6.0-386-win7.zip`](https://github.com/MC5lan/WIN7Harness/releases/latest/download/WIN7Harness-v3.6.0-386-win7.zip) |

每个 GitHub 安装包只包含**对应架构**的 exe 和 WebView2：amd64 包带 x64 运行时，386 包带 x86 运行时。没有双架构合并包，也不需要再下载另一套架构。

### Gitee（国内代码镜像）

Gitee 仓库已同步源码和 `v3.6.0` tag；Release 大附件受 100 MB 限制，安装包/便携包以 GitHub 为准。

- [Gitee 镜像仓库](https://gitee.com/mc5lan/WIN7Harness)
- [GitHub Release v3.6.0](https://github.com/MC5lan/WIN7Harness/releases/tag/v3.6.0)

> 源码、版本号和许可证与 GitHub 一致；大附件通过 `Sync Gitee Release` workflow 从 GitHub Release 自动切分并上传。也可手动触发该 workflow 同步指定 tag。

---

## 🆕 v3.6.0：工作台版

这一版把 WebView2 界面从“聊天 + 设置”扩展成完整工作台：

- **工作区分组**：会话按本地目录分组；输入框“选择分组”支持搜索、新建、选择本地文件夹；切分组即切工作区，打开会话自动回到对应目录。
- **输入助手**：`@` 引用文件 / 会话 / 技能 / 资料库 / 指令，`/` 调命令；附件支持拖拽/粘贴/多图。
- **定时任务与目录守护**：创建、立即运行、停用/删除；独立引擎后台执行，不打断当前会话；错过窗口只补跑一次；失败进通知与运行记录。
- **资料库**：导入 UTF-8/GBK 纯文本、Markdown 和代码文件；去重、全文搜索、查看/删除；`@资料库:` 按需注入正文。
- **助理与专家**：内置技能作为助理，自定义技能作为专家，`.harness/agents` 子代理和 MCP 连接器分栏；可在页面内新建/删除子代理。
- **任务看板**：顶栏实时显示 `todo_write` 清单、进度、当前阶段、子任务数和目标收敛结论。
- **深度研究**：快速/标准/深入三档，后台多轮搜索、抓正文、交叉核对，生成带引用 Markdown 报告，可导出离线 HTML。
- **界面与窗口**：文案/字号/对比度更新，回答一键复制、双击会话改名、双击建议直接发送、`Ctrl+S` 保存；启动全屏、`F11` 切换、X 收托盘。
- **修复**：`openKnown` / `deleteResearch` / `exportResearch` 绑定撞名导致“打开目录/删除/导出”失效；诊断自检按钮未禁用；用量状态行缺失。
- **文档**：新增 [完整使用指南 GUIDE.md](GUIDE.md)，并随安装包/便携 ZIP 分发。

> 验证：`go test ./...` 全绿；UI 静态检查 69/0、绑定审计 0 致命；WebView2 Fixed 109 UI 探针 amd64 **215/215**、386（WOW64）**215/215**。**已在本机 Win7 SP1 VM 实测**：两架构自检 **75 PASS / 0 FAIL / 2 SKIP**，UI 探针 **215/215 ×2**；证据见 [2026-12-06 Win7 验证](docs/win7-validation-20261206-v360.md)。

## 🆕 v3.5.0：MCP 接通与安全加固

补上 WebView2 迁移时丢失的 MCP 启动链路，并把沙箱扩展到更多子进程：

- **MCP 真正启动**：配置里的 MCP 服务现在会在启动时连接，设置保存/安装模板/“重连 MCP”按钮都会重载；扩展页显示连接状态和错误。
- **沙箱覆盖 MCP / LSP**：`internal/sandbox` 抽出受限令牌实现，`run_command`、后台任务、MCP、LSP 共用。
- **默认 restricted**：新配置默认启用去最高权限令牌；`low` 仍是只读模式，`off` 保留为兼容选项。
- **真实模型评测**：新增 A03，只有显式 `go run ./cmd/evalrun -model` 且本机已配置端点/Key 才运行，会产生真实费用；默认/CI 自动跳过。
- **边界仍然清楚**：这不是 AppContainer；ACL、网络出口仍未做。Job Object 已限制内存/进程数/总 CPU 时间，但 Win7 不支持 CPU rate control，详见已知限制。
- UI 探针新增 MCP 重连入口检查，host smoke **130/130**。

## 🆕 v3.4.1：会话 Markdown 完整渲染

修掉“聊天里 Codex/模型输出看起来像纯文本”的问题：

- **围栏代码块**：``` 和 ~~~ 都支持，保留语言标签，`pre` 横向滚动，不再把反引号当正文。
- **块级语法**：标题、无序/有序列表、引用、分隔线、表格。
- **行内语法**：粗体、斜体、删除线、行内代码、http(s) 链接。
- **安全渲染**：全部用 DOM `textContent` 构建，不把模型输出当 HTML；链接只接受 http(s)。
- **流式不丢**：仍按 40ms 合并增量重绘，长回答和自动滚动行为保留。
- UI 探针新增代码块/标题/表格检查，host smoke 为 **129/129**。

## 🆕 v3.4.0：Agent 层评测

之前 41 个 base case 主要验证“工具本身对不对”。这版补上真实 Agent 循环：

- **A01 从零建项目**：脚本化本地 OpenAI 端点驱动 Agent 新建 `go.mod`、`hello.go`、测试文件，调用 `run_command` 跑 `go test ./...`，最后检查文件与测试结果。
- **A02 修复失败测试**：预置一个故意写错的 Go 项目，Agent 读文件、改实现、跑测试，外部再独立验证。
- **不依赖外部模型**：mock 端点在本机进程内启动，不需要 API Key、不联网，CI 可稳定执行。
- **失败归因**：报告区分 `tool` / `agent` / `timeout`；工具失败和“Agent 没完成任务”不再混成一个红叉。
- **报告升级**：`evalrun` 同时输出 base / agent / model 的 pass@1；当前**离线套件 43 个用例（41 base + 2 脚本化 agent）100% 通过，约 21s**；真实模型 A03 不在这个 100% 里。
- **测试**：Agent 场景走真实 `Engine`、权限确认、工具执行和工作区验证，不是直接调用工具函数的伪端到端。

## 🆕 v3.3.0：输入框支持拖拽/粘贴附件

这版补上了最常用的交互缺口：不用先保存到工作区，直接把文件拖进输入框。

- **拖拽**：图片、文本、日志、代码文件都可以从资源管理器拖到输入框；拖入时输入框有高亮提示。
- **粘贴**：截图或复制的图片可以直接 `Ctrl+V` 进输入框。
- **选择文件**：输入框左下角新增回形针按钮，支持多选。
- **附件条**：已添加的文件显示缩略图/文件名/大小，可单独移除，不会误发。
- **图片走多模态**：PNG/JPEG/GIF/BMP 会压缩后作为 `image_url` 发送；最多 4 张。
- **文本内联**：UTF-8 文本最多 256 KB 会作为 `<attachment>` 块发给模型，模型不需要额外读取。
- **其他文件**：保存到会话附件目录并在消息里给出本机路径，由模型按权限使用工具读取。
- **限制**：单文件 8 MB、单次最多 8 个、总计 16 MB；图片仍受多模态数量和内存档位约束。
- **隐私**：附件只保存在本机 `%LOCALAPPDATA%\Win7Harness\attachments\<会话ID>`，不会自动上传到任何服务器。
- **设置页清理**：设置/自动化视图下隐藏无目标的侧栏按钮；设置中心齿轮改为可点击，回到“模型与上下文”。

> 界面探针新增真实拖拽回归：合成一个 `File` 拖入输入框，确认附件条出现；本机 smoke 为 **128/128**。

## 🆕 v3.2.0：把“崩溃后怎么办”做成闭环

这版不是只修一个按钮，而是把**本地可观测、用户可操作、维护者可复现**连成一条链路：

- **本地 minidump**：Windows 崩溃时在 `data/crash/` 同时写文本报告和 `.dmp`，使用系统 `MiniDumpWriteDump`，不引入 Win8+ API；旧报告清理同时覆盖两类文件。
- **一键诊断包**：设置 → 通知 → 异常报告 → “导出诊断包”。生成 zip 后自动打开 `%LOCALAPPDATA%\Win7Harness\exports`，用户直接拖进 Issue/聊天窗口。
- **默认不碰隐私**：zip 包含脱敏配置、日志、自检、最近崩溃报告；minidump 可勾选、默认勾选但可取消，**绝不自动上传**。
- **失败有反馈**：导出成功显示 zip 路径，失败显示错误；不再出现“点了没反应”。
- **Win7 探针兼容**：`win7_ui_probe.ps1` 加 UTF-8 BOM，移除 PowerShell 3.0+ 的 `Get-Content -Raw`，Win7 自带 PowerShell 2.0 也能跑。
- **维护成本低**：README、Issue 模板、CHANGELOG、验证脚本同步更新；不需要自建崩溃接收服务器。

诊断包内容：

```text
%LOCALAPPDATA%\Win7Harness\exports\harness-diag-<时间>.zip
  crash.txt             最近一次崩溃报告
  crash.dmp             可选 minidump（可能含内存片段）
  env.txt               系统、架构、路径
  checks.txt            77 项自检结果
  config.redacted.json  API Key 已脱敏
  logs.txt              最近日志
  sessions.txt          会话文件名与大小（不含正文）
  README.txt            说明与隐私提示
```

HTTP 自动上传仍然**刻意不做**：当前没有接收端、保留期和限流策略，手动回传 zip 对用户和维护者都更划算。以后若做，必须是每次显式同意、默认不上传 dump。

---

## 🧭 最近迭代：P0 → P4

这不是一次性重构。每一步都配套测试、CI 或 Win7 真机/VM 证据，避免“功能写完但不可验证”。

| 阶段 | 交付 | 可验证结果 | PR |
| :--- | :--- | :--- | :--- |
| **P0 基线** | 41 个 base eval case、pass@1、token 估算、CommandContext 清理 | `go run ./cmd/evalrun`：41/41，pass@1 100% | [#19](https://github.com/MC5lan/WIN7Harness/pull/19) |
| **P1 可恢复** | 显式 Agent 状态机、turnlog phase、`/resume`、预算轮次、无进展检测、输出投影 | `go test ./internal/agent`；断点恢复测试 | [#20](https://github.com/MC5lan/WIN7Harness/pull/20) |
| **UI 重构** | WorkBuddy 风格界面、全窗口设置、工具轮次折叠、会话恢复交互 | 前端回归与 UI 探针 | [#21](https://github.com/MC5lan/WIN7Harness/pull/21) |
| **P2 默认安全** | 默认询问、只读白名单、危险命令扩展、junction 越界测试 | `go test ./internal/policy`；命令边界用例 | [#22](https://github.com/MC5lan/WIN7Harness/pull/22) |
| **P3 分发** | 移除 v1 更新签名、文档入口、`selfcheck.bat`、前端回归 | CI 双架构构建；离线自检 | [#23](https://github.com/MC5lan/WIN7Harness/pull/23) |
| **core 拆分** | 抽出 `internal/update`、`internal/policy`、`internal/session` | 子包测试全绿；`internal/core` 依赖下降 | [#24](https://github.com/MC5lan/WIN7Harness/pull/24) [#25](https://github.com/MC5lan/WIN7Harness/pull/25) [#26](https://github.com/MC5lan/WIN7Harness/pull/26) |
| **Win7 统一验证** | 修复 toolCard SVG 崩溃、PS2 探针兼容，归档统一报告 | amd64/386 自检 **75/0/2**；UI **123/123** | [#27](https://github.com/MC5lan/WIN7Harness/pull/27) |
| **P4 可观测** | 可验证差异化、两周发布节奏、known-limitations 更新 | README/发布流程落地 | [#28](https://github.com/MC5lan/WIN7Harness/pull/28) |
| **P4 minidump** | `MiniDumpWriteDump`、崩溃报告记录 dump 路径、旧 dump 清理 | Go 单测；Win7 产物构建 | [#29](https://github.com/MC5lan/WIN7Harness/pull/29) |
| **P4 诊断包** | 一键 zip、脱敏配置/日志/自检、可选 dump、自动打开目录 | core 测试；前端静态检查 | [#30](https://github.com/MC5lan/WIN7Harness/pull/30) |
| **P4 收尾** | 导出反馈、Win7 探针兼容、README/Issue 模板、CHANGELOG | host UI smoke **124/124**；CI 全绿 | [#31](https://github.com/MC5lan/WIN7Harness/pull/31) [#32](https://github.com/MC5lan/WIN7Harness/pull/32) |

**读法**：P0 先让质量有数字，P1 让长任务能恢复，P2 把默认权限收紧，P3 把更新/自检做成可分发产品，P4 把崩溃和诊断做成用户自己能完成的动作。

---

## ✅ 可验证的差异

| 差异化 | 怎么验证（不靠口号） |
| :--- | :--- |
| 真 Win7 SP1 可跑，不只是“交叉编译通过” | Win7 SP1 x64 VM：amd64/386 自检 **75 PASS / 0 FAIL / 2 SKIP**；见 [2026-12-04 验证汇总](docs/win7-validation-20261204.md)（v3.2.0–v3.5.0） |
| 自带 WebView2 Fixed 109，不装 Evergreen | 同一 VM 上 amd64/386 UI 探针 **123/123、0 failures**；完整包内含 `WebView2\109.0.1518.78\{x64|x86}` |
| 32/64 位分架构交付 | amd64 与 386 分别有独立 Setup/ZIP；386 在 Win7 x64 的 WOW64 实测 |
| 命令默认询问，不拿 `auto` 当安全模式 | `go test ./internal/policy` + `TestRunCommandUnknownRequiresConfirm` |
| 崩溃/断点可恢复 | `/resume` 重建 turnlog；`go test ./internal/agent -run TestRecover` |
| 崩溃后可一键取证 | 设置 → 通知 → 异常报告 → 导出诊断包；core 测试验证 zip 内容；不自动上传 |
| 评测可复现，不是“感觉变好了” | `go run ./cmd/evalrun`：离线 41 base + 2 脚本化 agent = 43 个用例、base/agent pass@1 均 100%、约 21s；真实模型 A03 单独用 `-model`，不计入 |
| 更新链路不降级 | `latest.json` 只接受 `signature_v2`；v1-only 清单拒绝 |

> host UI smoke 在 v3.2.0–v3.5.0 间从 **124** 增至 **130**；Win7 真机基线仍记录 **123/123**。新增检查不依赖联网，下一次 Win7 交互桌面回归可直接补齐 130 项证据。

---

## 🧪 评测基线

v3.1.2 首次固定 base 基线；v3.4.0 新增 Agent 层；v3.5.0 新增可选真实模型层：

| 层级 | 用例 | 默认运行 | 计入 43/100% | 说明 |
| :--- | ---: | :--- | :--- | :--- |
| base | 41 | 是 | 是 | 文件读写、补丁、检索、命令边界、路径守卫等工具链 |
| agent | 2 | 是 | 是 | 脚本化本地端点驱动真实 `Engine`/工具；**不是真实模型** |
| model | 1（A03） | 否 | 否 | 需 `-model` + 已配置端点/Key，会产生费用 |

```bash
# CI / 默认本地：离线套件，41 base + 2 脚本化 agent = 43 个用例
go run ./cmd/evalrun

# 可选：额外跑真实模型用例（需要已配置端点/Key，会产生费用）
go run ./cmd/evalrun -model
```

**口径**：对外引用请写“离线套件 43/43；真实模型未跑”。43/100% 只代表工具链和
Agent 循环可复现，不代表端到端模型能力；A03 默认/CI 跳过，不混进这个数字。

**bench 是独立的模型层门**：22 个 Go fixture。Win7 SP1 VM 上最近一次真实运行是
v2.1.0（22/22，deepseek-flash，258.2s，2026-11-30）；v3.5.0 已于 2026-12-05 用
opencode-go / deepseek-v4.1-flash 在本机 Windows（非 Win7 VM）重跑：22/22，
1196.6s，约 99.2 万 token。公开 CI 没有 `BENCH_BASE_URL` / `BENCH_API_KEY` 时
只校验基线结构与任务集，不产生模型成绩。

---

## 🚀 快速开始

1. **下载安装包**：64 位用 `-amd64-Setup.exe`，32 位用 `-386-Setup.exe`。
2. **安装**：选择“仅当前用户”（免管理员）、“所有用户”或“便携安装（U 盘）”。
3. **配置模型**：首次启动打开设置，填 Base URL / API Key / 模型 ID；也可以点“拉取模型”从 `/models` 获取。本地模型（Ollama 等）通常不需要 Key。
4. **选工作区**：选择代码目录，不要把程序目录或 `data` 目录选成工作区。
5. **开始对话**：例如“看一下 `D:\proj` 里有哪些 Go 文件，帮我加个 Makefile。”

常用命令：

```text
/help      帮助
/doctor    端点/Key/工具诊断
/status    当前状态
/context   上下文与压缩情况
/model     切换模型
/dir       工作区
/resume    恢复上次中断的轮次
/update    检查更新
/selftest  离线自检
```

`Ctrl+K` 打开命令面板；完整功能用法见 **[GUIDE.md](GUIDE.md)**，安装与历史说明见 [docs/使用说明.txt](docs/使用说明.txt)。

---

## 🧠 核心能力

| 类别 | 能力 |
| :--- | :--- |
| 🤖 **模型** | OpenAI Chat Completions 兼容端点；支持流式、思考强度、提示缓存、模型列表拉取、自动降级。 |
| 🛠️ **编程智能体** | 文件读写/搜索、代码索引、命令执行、测试、Git、补丁逐段审阅、长期记忆、技能包、MCP、子代理、并发任务。 |
| 🎨 **会话 UI** | 拖拽/粘贴/选择附件、图片缩略图、Markdown 安全渲染、emoji 工具状态、可折叠工具卡、最终结论标签、历史窗口化、自动滚动、浅色/深色/高对比主题。 |
| 🛡️ **安全** | 权限模式（ask/auto/plan）、默认询问、高危命令确认、补丁 diff 审阅、API Key DPAPI/密码加密、更新 SHA256 + Ed25519。 |
| 💾 **部署** | 标准安装、当前用户安装、便携 U 盘模式、U 盘密码、托盘最近任务、单实例窗口激活。 |
| 🩺 **可运维** | 77 项自检、`/doctor`、崩溃/卡顿转储、一键诊断包、用量成本、预算限制、自动验证、LSP/MCP 环境隔离。 |
| 📴 **离线** | 本地模型不需要云 Key；程序不内置遥测，只在你配置端点、检查更新或使用远程 MCP 时联网。 |

---

## 🩺 崩溃与诊断

### 本地优先

- 未捕获 panic / 致命错误：写 `data/crash/crash-*.txt`，Windows 上同时尝试 `crash-*.dmp`。
- 报告记录版本、架构、运行环境、恢复提示和 dump 路径；不含对话正文。
- 旧报告按数量/时间清理，避免长期运行把磁盘塞满。

### 用户怎么回传

1. 打开 **设置 → 通知 → 异常报告**。
2. 点 **导出诊断包**；需要更深现场时勾选 **包含 minidump**。
3. 程序生成 zip 并打开 `%LOCALAPPDATA%\Win7Harness\exports`。
4. 把 zip 附到 Issue/聊天窗口，不要只贴“它崩了”。

> `crash.dmp` 可能包含进程内存片段。只发给可信支持方；不需要时取消勾选。程序不会自动上传任何诊断数据。

### 维护者怎么定位

- 先看 `checks.txt` 与 `env.txt`，区分环境问题、配置问题和代码问题。
- 再看 `crash.txt` 的 panic 栈和 `logs.txt` 的最后阶段。
- 需要复现内存现场时，才让用户提供 `crash.dmp`。
- Win7 问题优先用 `scripts/win7_validation.ps1` / `scripts/win7_ui_probe.ps1` 在真机复验。

---

## 🧱 架构

```mermaid
flowchart LR
  UI["WebView2 Fixed 109 界面"]
  RT["随包 WebView2 运行时"]
  CORE["配置 · 路径 · 存储基座"]
  SESSION["会话 · turnlog · 快照"]
  POLICY["权限 · 命令风险"]
  UPDATE["更新 · 签名 · 回滚"]
  AGENT["Agent 状态机"]
  TOOLS["28+ 工具"]
  LLM["OpenAI 兼容端点"]
  FS["文件 · Git · 测试"]
  MCP["MCP · 子代理"]

  RT --> UI
  UI --> AGENT
  AGENT --> TOOLS
  AGENT --> LLM
  CORE --> UI
  CORE --> SESSION
  SESSION --> AGENT
  POLICY --> AGENT
  UPDATE --> UI
  TOOLS --> FS
  TOOLS --> MCP
```

静态 Go exe 负责配置、会话、工具和 Agent 循环；WebView2 只负责界面。程序不依赖系统 WebView2 Evergreen、.NET 或 Electron。最近的 core 拆分把更新、权限和会话从 `internal/core` 抽成独立子包，降低耦合，也让测试边界更清楚。

---

## 🪟 为什么是 Windows 7

Windows 7 仍存在于老机器、内网、离线环境和专用设备上，但现代 AI 编程工具几乎都要求 Win10+。WIN7 Harness 的目标是：

- **Win7 SP1 是底线**：Go 1.20.14 + Win32 API，不使用新系统 API。
- **自带浏览器运行时**：随包 WebView2 Fixed 109，不要求系统安装 Evergreen。
- **可离线/可内网**：本地模型、私有 OpenAI 兼容网关、企业代理与补充 CA 都能接入。
- **可诊断**：自检、端点诊断、一键诊断包（可选 minidump）、Win7 VM 验证脚本，而不是“打不开就重装”。

### 兼容性

| 环境 | 状态 |
| :--- | :--- |
| Windows 7 SP1 x64 原生 | ✅ amd64 产物、UI 探针、自检、托盘、安装包实测 |
| Windows 7 SP1 x64 上的 WOW64 | ✅ 386 产物、WebView2 x86、UI 探针、自检实测 |
| 原生 32 位 Windows 7 SP1 | ⚠️ 已构建并做兼容设计，尚未在原生 32 位 VM 实跑 |
| Windows 10 / 11 | ✅ 共用同一套二进制 |

建议补丁：KB2533623、KB4474419、KB4490628、KB3140245（TLS / 根证书 / 更新相关）。

---

## 📦 安装细节

### 标准安装

- 仅当前用户：`%LOCALAPPDATA%\Programs\Win7Harness`，免管理员。
- 所有用户：`C:\Program Files\Win7Harness`，需要 UAC。
- 配置：`%APPDATA%\Win7Harness`
- 会话 / 日志 / 缓存：`%LOCALAPPDATA%\Win7Harness`

### 启动自检

安装包和便携包根目录都带 `selfcheck.bat`。双击运行会执行一次离线自检，并把 Markdown/JSON 报告写入同目录的 `selftest-report\`；出问题时把这个目录一起回传即可。

### 便携安装

```text
X:\WIN7Harness\
  Win7Harness.exe
  portable.flag
  win7harness.ico
  WebView2\109.0.1518.78\{x64|x86}\
  data\
    config.json
    sessions\
    ...
```

便携模式不写注册表、不建快捷方式；换电脑要复制**整个目录**，不能只拷 exe。API Key 在便携模式下用 U 盘密码 + AES-256-GCM 加密，密码不保存在 U 盘。

---

## ⬆️ 更新与安全

- 默认更新源：GitHub Releases + `SHA256SUMS.txt` 校验；可配置 GitHub `owner/repo`。
- 签名清单：Ed25519 `latest.json`，客户端校验 `signature_v2`、有效期、最低版本和 SHA256。
- v3.x 已移除 v1-only 兼容路径；只接受 `signature_v2`，避免旧清单降级。
- 更新只下载并暂存，不直接覆盖运行中的 exe；安装失败会回滚。
- 程序目录不可写（所有用户安装/只读介质）时，提示使用安装包升级。
- 不内置遥测；诊断包会脱敏 Key、URL 和 MCP 命令。
- 安全边界请阅读 [docs/threat-model.md](docs/threat-model.md) 与 [docs/known-limitations.md](docs/known-limitations.md)。

---

## 🛠️ 构建与测试

要求：**Go 1.20.14**、`rsrc.exe`、**Inno Setup 6.7.x**（只在 Windows 编译安装包）、Windows PowerShell。

```powershell
# 全量单元测试
go test ./...

# 下载/刷新 WebView2 Fixed 109（仓库已有缓存时可跳过）
powershell -ExecutionPolicy Bypass -File scripts\fetch_webview2.ps1

# 构建双架构 exe + 两个分架构安装包
powershell -ExecutionPolicy Bypass -File build\build-release.ps1 -Test -WebView2

# 安装器回归（标准安装 / 便携 / 覆盖升级 / 卸载）
powershell -ExecutionPolicy Bypass -File scripts\installer_regression.ps1 -Arch amd64

# 离线自检
.\dist\WIN7Harness-amd64.exe -selftest --offline
```

Win7 真机/VM 验证：

```powershell
powershell -ExecutionPolicy Bypass -File scripts\win7_validation.ps1 `
  -Exe dist\WIN7Harness-amd64.exe `
  -Selftest dist\selftest_run.exe `
  -OutDir D:\win7-validation\amd64

powershell -ExecutionPolicy Bypass -File scripts\win7_ui_probe.ps1 `
  -Exe dist\WIN7Harness-amd64.exe `
  -OutDir D:\win7-validation\ui
```

v3.6.0 当前证据：**Win7 SP1 VM 实测** amd64/386 自检 **75 PASS / 0 FAIL / 2 SKIP**，WebView2 Fixed 109 UI 探针 **amd64 215/215、386（WOW64）215/215**。完整记录见 [2026-12-06 Win7 验证](docs/win7-validation-20261206-v360.md)，原始报告在 `docs/evidence-v3.6.0/`。

---

## 📚 文档导航

| 文档 | 说明 |
| :--- | :--- |
| **[完整使用指南](GUIDE.md)** | **每个功能怎么用：安装、输入框、权限、自动化、资料库、研究、CLI、排障** |
| [文档索引](docs/README.md) | 当前文档与历史版本化文档入口 |
| [架构](docs/ARCHITECTURE.md) | 分层、Agent 状态机、工具/权限、数据目录、更新 |
| [兼容性](docs/COMPATIBILITY.md) | Win7/Go/WebView2、安全沙箱、已知限制、验证 |
| [使用说明](docs/使用说明.txt) | 命令、配置、安装与常见问题 |
| [WebView2 UI](docs/webview2-ui.md) | 页面、Win7 验证与打包说明 |
| [发布流程](docs/release-process.md) | 版本、tag、签名、Gitee 镜像与分片 |
| [威胁模型](docs/threat-model.md) | 信任边界、攻击者能力与缓解 |
| [已知限制](docs/known-limitations.md) | 沙箱、远程台、MCP、更新与 UI 当前缺口 |
| [Win7 验证](docs/win7-validation.md) | 真机/VM 判定口径、脚本与证据 |
| **[v3.6.0 Win7 VM 验证](docs/win7-validation-20261206-v360.md)** | **真实 Win7 SP1 VM：自检 75/0/2 ×2；UI 215/215 ×2** |
| [依赖审计](docs/deps-audit.md) | 直接/间接依赖与许可证 |
| [更新日志](CHANGELOG.md) | 版本演进 |
| [贡献指南](CONTRIBUTING.md) | 红线、构建、验证与 PR 规范 |
| [安全策略](SECURITY.md) | 漏洞报告与数据处理 |

---

## 🧩 项目结构

```text
assets/               README 图标、横幅与截图
cmd/win7harness/      程序入口、CLI、自检/评测
cmd/giteebootstrap/   Gitee 分片引导下载器
internal/webchat/     WebView2 页面、会话、设置、绑定与托盘
internal/agent/       对话-工具循环、子代理、验证、成本
internal/llm/         OpenAI 兼容客户端、TLS/代理/端点诊断
internal/tools/       文件、命令、Git、测试、MCP、索引等工具
internal/update/      更新清单、签名验证、GitHub/Gitee 源、下载与替换
internal/policy/      命令风险分级、权限策略、审批规则
internal/session/     会话索引、轮次日志、快照/撤销、checkpoint
internal/core/        配置、路径、存储基座与通用基础
build/                图标、Inno Setup、语言文件
scripts/              安装器/UI/Win7 验证脚本
docs/                 使用说明、设计、审计与兼容性文档
```

---

## 📄 授权

本项目使用 **MIT License**：允许个人与商业使用、修改、私有部署、二次分发；保留 [LICENSE](LICENSE) 与版权声明即可。不得使用项目名称/图标暗示官方背书。第三方组件仍遵循各自许可证，见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。商业支持见 [COMMERCIAL.md](COMMERCIAL.md)。

第三方组件与构建工具许可见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

---

## ⚠️ 免责声明

本软件按“现状”提供，不附带任何明示或暗示担保。模型输出、工具执行和命令运行可能出错；请在重要项目上使用版本控制并自行审查改动。API 调用费用由你的服务商账户承担。

<p align="center">
  <sub>Built with Go 1.20.14 · WebView2 Fixed 109 · Windows 7 SP1 · 无 .NET / Electron</sub>
</p>
