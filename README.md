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
> **项目状态：v3.7.0，活跃维护。** 中文是主文档，English README 见 [README.en.md](README.en.md)。
> 当前 main 还包含**尚未发版的工具插件系统**、官方签名索引和 Win7 双架构实测证据，见 [插件规范](docs/plugin-spec.md)、[官方索引](registry/README.md) 和 [Win7 插件验证](docs/win7-plugin-validation-20261210.md)。
> **先读：[完整使用指南 GUIDE.md](GUIDE.md)**——每个功能怎么用、参数、限制和故障排查。
> 使用 **MIT License**，可个人/商业使用、修改、私有部署；保留 `LICENSE` 与版权声明即可。
> 商业支持与定制见 [COMMERCIAL.md](COMMERCIAL.md)。

---

## ✨ v3.7.0 亮点

- **多会话并行**：每个会话独立引擎、历史和运行态；切走再切回不会打断正在跑的任务，侧栏直接显示「运行中」。
- **会话拖动排序**：侧栏会话可拖动调整组内顺序，顺序持久化到本机 `session-order.json`；新会话仍按“最新在前”置顶，归档或换组不会串位。
- **任务中保存设置**：设置先暂存，下一条消息开始时生效，当前回合不被打断。
- **高标准办公文档双引擎**：Word（4 套主题含 GB/T 9704 公文红头、封面、目录、合并表格、插图与纯 Go 模板填充）、Excel（多表、动态公式、商务样式、条件格式、原生图表、5000+ 行低内存流式写入）、PowerPoint（5 套主题、11 种版式、原生图表/表格、密度质检与视觉自检）、Visio（10 类矢量图元、1D 正交布线、泳道/多页与纯 Go SVG 预览）均以纯 Go 高标准直出为主，本机装有 MS Office 或 WPS 时可轻量联动重算公式、刷新目录并导出 PDF/PNG。
- **Win7 界面修复**：中文字体优先、测试连接不再卡界面、分组能真正删除、设置保存不再丢字段、权限确认少点几次。
- **可观测性**：命令非零退出会显示退出码和 stderr 尾部；文件改动显示 diff 卡片（+N/-N、红绿行）；代码块支持语法高亮和行号。
- **消息操作**：复制、重新生成、编辑并重发改成图标按钮；修复「编辑并重发后左侧会话消失」。

> v3.7.0 已由 GitHub Actions 完成双架构构建与发布；本次未在 Win7 VM 重跑全量自检/UI 探针，最近一次完整 Win7 证据仍是 v3.6.0（见文末）。

## ⬇️ 下载

### GitHub（推荐，单文件）

| 系统 | 安装包 | 便携包 |
| :--- | :--- | :--- |
| **64 位 Windows 7** | [`WIN7Harness-v3.7.0-amd64-Setup.exe`](https://github.com/MC5lan/WIN7Harness/releases/latest/download/WIN7Harness-v3.7.0-amd64-Setup.exe) · 150.8 MB | [`WIN7Harness-v3.7.0-amd64-win7.zip`](https://github.com/MC5lan/WIN7Harness/releases/latest/download/WIN7Harness-v3.7.0-amd64-win7.zip) · 210.7 MB |
| **32 位 Windows 7** | [`WIN7Harness-v3.7.0-386-Setup.exe`](https://github.com/MC5lan/WIN7Harness/releases/latest/download/WIN7Harness-v3.7.0-386-Setup.exe) · 137.7 MB | [`WIN7Harness-v3.7.0-386-win7.zip`](https://github.com/MC5lan/WIN7Harness/releases/latest/download/WIN7Harness-v3.7.0-386-win7.zip) · 189.7 MB |

每个 GitHub 安装包只包含**对应架构**的 exe 和 WebView2：amd64 包带 x64 运行时，386 包带 x86 运行时。没有双架构合并包，也不需要再下载另一套架构。

下载后建议核对 [`SHA256SUMS.txt`](https://github.com/MC5lan/WIN7Harness/releases/latest/download/SHA256SUMS.txt)；完整资产列表见 [v3.7.0 Release](https://github.com/MC5lan/WIN7Harness/releases/tag/v3.7.0)。

### Gitee（国内代码镜像）

Gitee 仓库已同步源码和 `v3.7.0` tag。Gitee Release 提供按 80 MB 分片的安装包/便携包，以及 `WIN7Harness-Gitee-Downloader.exe`：自动识别 x64/x86、下载分片、校验 SHA-256 并启动安装。完整单文件仍以 GitHub 为准。

- [Gitee Release v3.7.0](https://gitee.com/mc5lan/WIN7Harness/releases/tag/v3.7.0)
- [Gitee 镜像仓库](https://gitee.com/mc5lan/WIN7Harness)
- [GitHub Release v3.7.0](https://github.com/MC5lan/WIN7Harness/releases/tag/v3.7.0)

> 源码、版本号和许可证与 GitHub 一致；大附件通过 `Sync Gitee Release` workflow 从 GitHub Release 自动切分并上传。也可手动触发该 workflow 同步指定 tag。

---

<details>
<summary><b>v3.6.0 工作台版详情（历史，点击展开）</b></summary>

这一版把 WebView2 界面从“聊天 + 设置”扩展成完整工作台：

- **工作区分组**：会话按本地目录分组；输入框“选择分组”支持搜索、新建、选择本地文件夹；切分组即切工作区，打开会话自动回到对应目录。
- **输入助手**：`@` 引用文件 / 会话 / 技能 / 资料库 / 指令，`/` 调命令；附件支持拖拽/粘贴/多图。
- **定时任务与目录守护**：创建、立即运行、停用/删除；支持可视化排期、OA 周报/Bug 统计模板、工作区内受控报告自动保存目录，以及运行结果 Markdown 排版渲染/复制/导出。
- **资料库、表格与 Word/Visio 办公集成**：导入 UTF-8/GBK 纯文本、Markdown、代码、`.xlsx`、`.docx`、`.pptx` 与 `.vsdx`；`read_file` 与附件直接提取 `.docx`/`.pptx`/`.vsdx`；`datatable` 支持 CSV(含 GBK)/JSON/XLSX 统计；新增 `word_doc` 与 `visio_draw` 专用工具及配套内置技能（`word-authoring` / `visio-diagramming`），可在本机安装 Word/Visio 时直接生成排版文档、套用周报模板、导出 PDF、绘制流程图/架构图并导出 PNG 预览。
- **助理与专家**：内置技能作为助理，自定义技能作为专家，`.harness/agents` 子代理和 MCP 连接器分栏；可在页面内新建/删除子代理。
- **任务看板**：顶栏实时显示 `todo_write` 清单、进度、当前阶段、子任务数和目标收敛结论。
- **深度研究**：快速/标准/深入三档，后台多轮搜索、抓正文、交叉核对，生成带引用 Markdown 报告，可导出离线 HTML。
- **浏览器自动化（内网抓取）**：内置轻量 CDP 浏览器控制（`browser_open` / `browser_observe` / `browser_act` / `browser_export_table` / `browser_downloads` / `browser_tabs` / `browser_close`），自动穿透同源 `iframe`、合并分体表格、检测登录态失效、支持受控下载、白名单内网自签 HTTPS 与「试抓页面结构」预览，拦截域名可一键加入白名单，登录窗口带多站点快捷导航，可配合「自动化」定时整理周报与统计 Bug/代码检视。
- **内网 Win7 VM 与交互增强**：支持虚拟机低资源模式（禁用动画/阴影并自动 `--disable-gpu`）、窗口位置/尺寸记忆、纯内网/离线模式与本地 `.exe`/`.zip` 更新包导入、`web_fetch` 白名单内网域名与 GBK/自定义 CA、`.docx`/`.pptx` 原生提取、受信任 UNC 共享前缀与工作区快照撤销、深度研究来源筛选、仅改外观不重启引擎、设置侧栏过滤、长代码折叠、重新生成、编辑并重发、`Ctrl+F` 对话查找、跨会话全文搜索、浮动回到底部，以及远程指挥台桌面宽屏双栏伴侣视图。
- **界面与窗口**：文案/字号/对比度更新，回答一键复制、双击会话改名、双击建议直接发送、`Ctrl+S` 保存；启动全屏、`F11` 切换、X 收托盘。
- **首页布局重构**：顶栏去重（移除“对话/用量/工作区”页签；全屏与主题不再占顶栏图标，改由 `F11` / 命令面板与设置页提供）；输入框合并模型/思考强度为单个运行时胶囊浮层（模型搜索 + 刷新 + 思考强度分段），工具栏移除 `@` 按钮（键盘 `@`/`/` 联想保留），分组 / 审批模式 / 模型三个选择器统一为「图标 + 文字 + 下拉箭头」胶囊（幽灵态降噪，审批模式由点击循环改为下拉选择）；输入框下方实时遥测条（生成中 tok/s + TTFT + 耗时，空闲态均速/token 计数/预估费用），可点击的上下文占用胶囊移到模型胶囊左侧，模型胶囊文案精简为「模型 · 自动/低/中/高」（不再显示「思考」二字）；新会话欢迎组（品牌标识/标题/建议按钮 + 活跃度摘要）在会话区内居中后相对上移一点，活跃度摘要并入欢迎组且展开/收起随内容回流（副标题已移除，按钮与各段间距加大），输入框与对话态一样贴底；活跃度摘要默认收起为一行统计（本周会话数 · tokens）+ 最近 7 日迷你格，点「展开」再看全年橙阶 5 档热力图与月份轴（格子悬停显示当天会话数与 token 数；已去掉指标切换与分组筛选）；左侧改为 52px 图标轨（顶部 Logo + 会话 / 自动化 / 助理 / 深度研究 / 资料库，底部设置，悬停显示名称；点击会话图标上方的顶部 Logo 可展开为带文字的 132px 宽轨，再点收起，Logo 位置始终不变）+ 248px 分组树会话栏（折叠记忆、组内新建、相对时间 + `···` 菜单、一体化搜索），助理/自动化等入口同时保留 `Ctrl+K` 命令面板置顶的“工作台直达”；桌面端支持 `Ctrl+B` 收起/展开侧栏。设置页合并为 **4 域 11 页**（模型与端点、用量与预算、外观与交互、权限与自动化、浏览器与远程、工作区、资料库与研究、会话与比较、扩展与插件、网络更新与通知、诊断与关于），旧入口名仍可跳转；端点可保存多个（Ollama / LM Studio / vLLM / OpenCode Go / 自定义 OpenAI 兼容），输入栏模型菜单按端点分组，选中即切换活动端点；更新卡提供 GitHub / Gitee 镜像 / 更新日志 / 近期更新外链，工作区文件快照默认只列 3 条可展开。
- **修复**：`openKnown` / `deleteResearch` / `exportResearch` 绑定撞名导致“打开目录/删除/导出”失效；诊断自检按钮未禁用；用量状态行缺失。
- **文档**：新增 [完整使用指南 GUIDE.md](GUIDE.md)，并随安装包/便携 ZIP 分发。

> 验证：`go test ./...` 全绿；UI 静态检查 77/0、绑定审计 0 致命；WebView2 Fixed 109 UI 探针 v3.6.0 为 amd64 **215/215**、386（WOW64）**215/215**。**已在本机 Win7 SP1 VM 实测**：两架构自检 **75 PASS / 0 FAIL / 2 SKIP**，UI 探针 **215/215 ×2**；证据见 [2026-12-06 Win7 验证](docs/win7-validation-20261206-v360.md)。

</details>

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


## ✅ 可验证的差异

| 差异化 | 怎么验证（不靠口号） |
| :--- | :--- |
| 真 Win7 SP1 可跑，不只是“交叉编译通过” | Win7 SP1 x64 VM：amd64/386 自检 **75 PASS / 0 FAIL / 2 SKIP**；见 [2026-12-04 验证汇总](docs/win7-validation-20261204.md)（v3.2.0–v3.5.0） |
| 自带 WebView2 Fixed 109，不装 Evergreen | v3.6.0 时 amd64/386 UI 探针 **215/215、0 failures**；当前标准探针 **272 项**（断网错误横幅场景再加 1 项）。插件验证当时在 Win7 SP1 x64 VM 实测 **269/269 ×2**，见 [Win7 插件验证](docs/win7-plugin-validation-20261210.md)；完整包内含 `WebView2\109.0.1518.78\{x64|x86}` |
| 32/64 位分架构交付 | amd64 与 386 分别有独立 Setup/ZIP；386 在 Win7 x64 的 WOW64 实测 |
| 命令默认询问，不拿 `auto` 当安全模式 | `go test ./internal/policy` + `TestRunCommandUnknownRequiresConfirm` |
| 崩溃/断点可恢复 | `/resume` 重建 turnlog；`go test ./internal/agent -run TestRecover` |
| 崩溃后可一键取证 | 设置 → 通知 → 异常报告 → 导出诊断包；core 测试验证 zip 内容；不自动上传 |
| 评测可复现，不是“感觉变好了” | `go run ./cmd/evalrun`：离线 41 base + 2 脚本化 agent = 43 个用例、base/agent pass@1 均 100%、约 21s；真实模型 A03 单独用 `-model`，不计入 |
| 更新链路不降级 | `latest.json` 只接受 `signature_v2`；v1-only 清单拒绝 |

> 当前标准 UI 探针为 **349** 项（断网错误横幅场景再加 1 项；v3.6.0 时为 215）；Win7 插件验证当时实测 **269/269 ×2**，并包含插件市场入口、离线空态与断网错误横幅。下一版发布前仍应按最终产物重跑一次并归档哈希。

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
| 🧵 **多会话** | 每会话独立引擎/历史/运行态；可同时运行多个会话，切换不打断；后台任务有并发上限。 |
| 🛠️ **编程智能体** | 文件读写/搜索、代码索引、命令执行、测试、Git、补丁逐段审阅、长期记忆、技能包、MCP、子代理、并发任务。 |
| 📄 **办公文档** | Word / Excel / PowerPoint / Visio 基础生成与读取；无 Office 时走纯 Go 兜底，有 Office 时可套模板/导出 PDF。 |
| 🧩 **工具插件** | 本地 ZIP / 签名索引安装、权限确认、启停/升级/回滚、MCP 工具注入；插件不是沙箱（main 已包含，尚未发版）。 |
| 🌐 **浏览器自动化** | 独立 WebView2 host、内网域名白名单、登录态隔离、同源 iframe/分体表格、表格导出、受控下载与断网错误提示。 |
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
| 原生 32 位 Windows 7 SP1 | ⏭ 已明确跳过（不在项目验证基线内）；386 产物已在 Win7 x64 的 WOW64 实测 |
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

最近一次完整 Win7 **发布产物**证据仍是 **v3.6.0**：Win7 SP1 VM 实测 amd64/386 自检 **75 PASS / 0 FAIL / 2 SKIP**，WebView2 Fixed 109 UI 探针 **amd64 215/215、386（WOW64）215/215**。完整记录见 [2026-12-06 Win7 验证](docs/win7-validation-20261206-v360.md)，原始报告在 `docs/evidence-v3.6.0/`。

**v3.7.0 说明**：本次发布由 GitHub Actions 在 Windows 上完成双架构构建与安装包/便携包打包，并在宿主 WebView2 做了 UI 回归；未在 Win7 VM 重跑全量自检和 215 项 UI 探针。Win7 实机证据按上一版记录引用，不冒充 v3.7.0 成绩。

**插件验证补充（2026-12-10，main，未发版）**：Win7 SP1 x64 VM 上 amd64/386 自检 **75/0/2**、UI 探针 **269/269 ×2**（断网错误横幅场景 270/270），插件生命周期、断网本地安装、真实模型工具调用与 evalrun 均通过。证据见 [Win7 插件验证](docs/win7-plugin-validation-20261210.md) 和 `docs/evidence-v3.7.0-plugin-win7/`。该证据对应 main 的插件功能，不是 v3.7.0 Release 产物。

---

## 📚 文档导航

| 文档 | 说明 |
| :--- | :--- |
| **[完整使用指南](GUIDE.md)** | **每个功能怎么用：安装、输入框、权限、自动化、资料库、研究、CLI、排障** |
| [文档索引](docs/README.md) | 当前文档与历史版本化文档入口 |
| [架构](docs/ARCHITECTURE.md) | 分层、Agent 状态机、工具/权限、数据目录、更新 |
| [兼容性](docs/COMPATIBILITY.md) | Win7/Go/WebView2、安全沙箱、已知限制、验证 |
| [使用说明](docs/使用说明.txt) | v3.6.0 历史手册；当前功能以 GUIDE 为准 |
| [插件规范](docs/plugin-spec.md) | 插件包、清单、签名、索引与生命周期 |
| [官方插件索引](registry/README.md) | 签名索引、信任根、构建/签名/上架流程 |
| [插件需求与 SPEC](docs/specs/index.md) | 插件与浏览器核心票据、覆盖表与实现状态 |
| [插件开发](docs/plugin-development.md) | 作者打包、签名、上架与审核 |
| [WebView2 UI](docs/webview2-ui.md) | 页面、Win7 验证与打包说明 |
| [发布流程](docs/release-process.md) | 版本、tag、签名、Gitee 镜像与分片 |
| [威胁模型](docs/threat-model.md) | 信任边界、攻击者能力与缓解 |
| [已知限制](docs/known-limitations.md) | 沙箱、插件、远程台、MCP、更新与 UI 当前缺口 |
| [Win7 验证](docs/win7-validation.md) | 真机/VM 判定口径、脚本与证据 |
| **[Win7 插件验证](docs/win7-plugin-validation-20261210.md)** | **Win7 SP1 x64 VM：双架构自检 75/0/2；UI 269/269 ×2；插件生命周期/断网/真实模型通过** |
| [v3.6.0 Win7 VM 验证](docs/win7-validation-20261206-v360.md) | 历史证据：自检 75/0/2 ×2；UI 215/215 ×2 |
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
internal/tools/       文件、命令、Git、测试、MCP、索引、浏览器等工具
internal/browser/     WebView2 CDP 自动化宿主、白名单、登录态与受控下载
internal/plugin/      插件包、清单、索引、验签、依赖与生命周期
internal/update/      更新清单、签名验证、GitHub/Gitee 源、下载与替换
internal/policy/      命令风险分级、权限策略、审批规则
internal/session/     会话索引、轮次日志、快照/撤销、checkpoint
internal/core/        配置、路径、存储基座与通用基础
build/                图标、Inno Setup、语言文件
registry/             官方插件签名索引、信任根与示例包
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
