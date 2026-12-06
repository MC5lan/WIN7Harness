# WebView2 UI（Fixed Version 109）

状态：**唯一 GUI。主界面、会话、工作区分组、设置、助理/专家、资料库、深度研究、任务看板、自动化、扩展、用量、诊断、通知和比较页均已迁移；GDI 自绘界面已移除，Fixed 109 运行时随完整包分发。**

目标是用 WebView2 承载新的聊天/设置 UI，Go 继续负责 Agent、工具、会话和命令。
Win7 SP1 最后支持的是 WebView2 109，因此使用 **Fixed Version 109.0.1518.78**，随安装包分发，不依赖用户机器上的 Evergreen Runtime。

启动主程序：

```powershell
.\dist\WIN7Harness-amd64.exe
```

`-ui=webview2` 仍被兼容接受，但 WebView2 已是唯一界面；`-ui=gdi` 会报错。当前已接入：发送、流式正文、代码块一键复制、工具开始/结束卡片、停止、危险操作确认、diff hunk 审阅、模型/工作区状态（含多自定义内网端点、`NoAuth` 与表单直测连接）、会话列表和会话持久化、工作区分组与 `@`/`/` 输入助手、设置页（含资料库 `.xlsx` 导入/深度研究/浏览器自动化试抓页面结构）、任务看板、自动化（可视化排期/OA 周报模板/受控报告目录/Markdown 结果复制与导出/目录守护/后台任务）、助理与专家页（技能/子代理/MCP）、扩展（技能/子代理/MCP 安装模板/设备）、远程指挥台（启动/停止/配对码/二维码）、用量与成本（本会话上下文/Token/耗时可视化 + 跨会话洞察与热力图）、离线自检/诊断、通知和并列比较。会话保存在 `%LOCALAPPDATA%\Win7Harness\webui-sessions`。WebUI 通知页已接入更新检查、下载、校验和安装重启；便携模式 U 盘密码、系统托盘、首次欢迎引导、命令面板、全屏切换已迁移；原生 x86/amd64 页面均已完成 96/120/144 DPI 布局回归。

## 交付形态与依赖

- **完整包不是单文件、也不是零依赖。** 安装包/整合包包含 Go exe 与 WebView2 Fixed 109 Chromium 运行时。
- x64 运行时约 465 MB，x86/双架构包含在整合包中；Release 整合包约 0.7 GB 下载、约 0.9 GB 安装。
- 不依赖系统安装的 WebView2 Evergreen、.NET 或 Electron；但缺少随包运行时，GUI 不能启动。
- 便携模式必须复制整个 `WIN7Harness` 目录（包含 `WebView2`），不能只复制 exe。

## 功能探针

仓库内置 `internal/webchat/web/test_probe.js`，通过 `WIN7H_WEBCHAT_TEST_REPORT` 启用。程序启动后会在临时配置中自动检查主入口、17 个设置分区、命令面板、模态框、主题、模型保存、工作区分组、`@`/`/`、资料库、深度研究、任务看板和主要 Go 绑定，写完 JSON 报告后退出。

```powershell
powershell -ExecutionPolicy Bypass -File scripts\webui_probe.ps1 `
  -Exe .\dist\WIN7Harness-amd64.exe `
  -Runtime .\dist\WebView2\109.0.1518.78\x64 `
  -ProbeHome $env:TEMP\win7h-probe `
  -Report $env:TEMP\win7h-probe\report.json
```

> `-ProbeHome` 的旧参数名 `-Home` 仍通过 Alias 兼容；不要直接写 `$Home`，Windows PowerShell 把它当只读自动变量。

2026-12-06 v3.6.0 已在 **Win7 SP1 x64 VM** 实测：**amd64 215/215、386（WOW64）215/215，0 failures**，两架构自检均为 **75 PASS / 0 FAIL / 2 SKIP**；开发机复核同样 215/215。`verify_ui.js` 69/0，`scripts/audit_ui.js` 0 致命。原始报告与运行日志见 [win7-validation-20261206-v360.md](win7-validation-20261206-v360.md) 和 `evidence-v3.6.0/`。

## 页面布局

- 左侧 292px 侧栏：品牌、全宽“新会话”、底部“助理 / 自动化 / 设置”三列紧凑 Dock 与单行模型/token 摘要；中部是工作区分组树与会话列表。分组树按工作区分组渲染：分组头含折叠箭头（折叠状态以内存对象为准，`localStorage` 键 `win7h.side.collapsedgroups` 仅尽力持久化，`SetHtml` 环境不保证跨重启保留）、文件夹图标、计数徽标与悬停 `+`（在该分组直接新建会话），当前工作区分组带强调色圆点；分组下会话整体缩进并有 1px 树形引导线。会话行右侧默认显示相对时间，悬停切换为 `···` 菜单按钮；右键重命名/移动到分组/导出 Markdown/归档/恢复/删除保留。输入框旁的分组下拉支持搜索、新建分组和选择本地文件夹。已归档收进可折叠分组并提供标题搜索、逐条恢复和全部恢复；归档或删除当前会话时自动切到最近一个未归档会话。设置页的“会话归档”页提供同样的搜索、恢复、导出和删除管理。
- 桌面端支持收起/展开左侧栏：侧栏右上“收起侧栏”按钮或 `Ctrl+B`（设置页不响应），收起状态以内存态为准并尽力写 `localStorage`（键 `win7h.side.collapsed`；WebView2 `SetHtml` 环境下不保证跨重启保留）；收起后 `.app` 网格变单列，顶栏最左出现“展开侧栏”与紧凑“新会话”图标按钮。窄窗（≤760px）仍走抽屉 `body.side-open` + 遮罩逻辑。
- 对话页顶部只保留会话标题；原“对话 / 用量 / 工作区”分段页签已移除（用量/工作区经设置页、命令面板或状态栏上下文胶囊进入）。
- 空会话只保留居中的品牌标识、短标题和大尺寸输入框；有消息后切换为窄栏对话流和吸底输入框。主页面不显示 Fixed 109 等技术标识、模型标签或重复说明。
- 设置页使用二级垂直导航：通用（模型与上下文、界面与体验、权限与安全、网络与更新、预算与成本、自动化）、工具（工作区、扩展、用量与成本、会话归档、远程指挥台）、维护（自检与诊断、通知、并列比较、关于与工具）。原来“更多”里的页面全部收进设置页，不再占用主侧栏。工具页按需生成独立内容容器，不再复用旧页面的隐藏 DOM。窗口变窄时导航自动折成多行，避免隐藏设置项；设置表单在可用内容宽度不足时切换为单列。
- 输入框右下角为合并的运行时胶囊：模型短名 + 思考等级摘要，点击向上弹出统一浮层（模型过滤搜索 + 刷新 `/models` 小图标 + 可滚动模型列表 + “思考强度”自动/低/中/高分段）。原独立模型 `<select>`、刷新按钮与思考强度 `<select>` 已移除；工具栏 `@` 按钮也已移除（键盘输入 `@` / `/` 的联想与 `contextList`/`contextResolve` 引用逻辑完整保留）。选择后立即重建当前会话引擎；若端点只返回 reasoning 且降级成功，本会话会缓存该能力并提示已自动降级。胶囊与分组/权限 chip 默认无边框透明底（幽灵态），hover 或菜单展开才显示背景与描边。
- 输入框下方状态栏为实时遥测条：左侧状态点 + 动作文本；右侧等宽数字遥测。生成中每秒刷新 `约 xx.x tok/s · TTFT x.xs · 已用秒数`（首字延迟从第一个 content/reasoning chunk 计时，速率按流式字符估算）；完成/空闲态结合 `turn_end` 与 `window.usage()` 显示均速、`token 计数 (in/out)`、可点击的“上下文 xx%”胶囊（≥75% `--status-warn`、≥90% `--status-bad`，点击跳转设置“用量与成本”，tooltip 附缓存命中率），开启 `cost_board` 且有费用时附预估费用。原 `.ai-note` 长提示已移除。
- 新会话空态为居中聚合布局：标题区、输入框（含遥测条）、建议胶囊与全年活跃度热力图卡片（`#heroActivity`）整体垂直居中于主视口（统一 `max-width: var(--read-w)`），发送后输入框回归贴底。热力图卡片为细描边圆角卡：顶栏左侧“会话 | Tokens”轻文字切换、右侧无边框分组筛选（数据来自 `usageOverview('year','all')` 的 `days` / `days_by_group`，切换分组即时重绘）；网格为全年 52~53 周 × 7 天小圆角方格，低饱和自然绿 5 档色阶（`--act-heat-0..4`，三主题各自定义）；底部月份轴对齐各月第一周；悬停 `title` 显示 `YYYY-MM-DD · X 个会话 · Y tokens`，点击热力图网格/月份轴区域进入用量与成本页（顶栏指标切换与分组筛选下拉不触发跳转）；网格与月份轴包在同一个横向滚动容器内，窄窗下始终对齐。仅空态加载，30 秒内复用缓存，不阻塞初始化。
- 思考事件在助手消息内以默认折叠的流式“思考过程”显示，避免长推理占据整页；工具卡带终端图标和状态；显式思考强度只返回 reasoning 而没有正文/工具时，会自动去掉该参数重试一次。正文/思考流使用增量文本节点，滚动仅在用户接近底部时自动跟随。
- 停止按钮与发送键共用输入框右下位置（生成中切换为停止）；停止后立即解除忙碌态。输入框下方不再显示重复状态行，避免输入区上下跳。滚动条跟随浅色/深色主题，不显示黑色系统滚动条。
- 应用图标使用 `build/win7harness.ico` 的同一套图形：窗口图标、侧栏品牌、空态标识和助手头像一致；用户头像使用内联矢量人像 SVG。
- 配色沿用原有的暖纸 + 珊瑚色令牌（`data-theme="light"` 与其他主题共用同一套变量），没有改成参考图的蓝白配色。
- 初始窗口会夹取到主显示器工作区（宽高各留 20px 边距），不再在 1024×768 或高 DPI 下把左侧栏挤出屏幕；窄窗口下运行时胶囊与幽灵 chip 自适应收窄，保证“每次确认”和发送键不被截断。
- **内网 Win7 VM 与交互增强**：支持“虚拟机低资源模式”（禁用动画/模糊/阴影并启用 `--disable-gpu` 软渲染）、窗口位置/尺寸/最大化状态记忆、仅改外观选项不重启会话引擎、设置侧栏过滤、技能（含内置技能）独立启用/禁用开关、纯内网/离线模式、通知页本地更新包导入（`.exe`/`.zip`）、`web_fetch` 白名单内网域名与 GBK/自定义 CA 解码、浏览器受控下载目录与拦截域名一键加白、`.docx`/`.pptx`/`.vsdx` 解析、受信任 UNC 前缀与工作区快照按记录撤销、深度研究来源选择器（自动/公网/内网/本地）、长代码块（>24 行）自动折叠、助手“重新生成”、用户“复制/编辑并重发”、对话内 `Ctrl+F` 查找高亮、侧栏跨会话全文搜索、浮动“回到底部”按钮，以及远程指挥台桌面宽屏侧栏伴侣视图。

## 窗口与托盘

- 顶栏提供全屏图标按钮（与其他顶栏图标同一视觉体系，全屏态切换图标），F11 也可切换；默认普通窗口启动，退出全屏时恢复进入前的窗口位置、尺寸和最大化状态。`WIN7H_FULLSCREEN=1` 可开启启动全屏。
- 标题栏 X / Alt+F4 默认把窗口收进系统托盘，首次会弹气泡说明；真正退出走托盘菜单“退出 WIN7 Harness”或安装更新。`WIN7H_CLOSE_TO_TRAY=0` 可恢复“点 X 退出”。托盘图标创建失败或尚未就绪时自动退回原行为，不会把窗口藏到找不到。
- 实施方式是给 go-webview2 主窗口做窗口过程子类化，只拦 `WM_CLOSE` / `SC_CLOSE`；安装后读回窗口过程校验，失败则不启用收托盘。
- 任务看板从顶栏打开，右侧抽屉显示 `todo_write` 进度、当前阶段、子任务数和目标收敛结论；非对话视图自动关闭。通知铃铛显示启动/配置/异常/后台任务失败等未读。

## 为什么固定 109

- Microsoft 已停止 Win7/8.1 的 WebView2 支持，109 是最后可运行版本。
- 109 不再有安全更新，只能当作**本地 UI 渲染器**使用。
- 页面只允许本地资源；禁用外部导航、DevTools、模型输出中的脚本和远程资源。
- 不把主界面 WebView2 当作通用浏览器，不打开用户/模型提供的 URL；“浏览器自动化”功能通过独立的 `--browser-host` 子进程和隔离目录 `browser-profile` 运行，并受内网域名白名单与只读策略限制。

## 目录与构建

运行时由脚本下载，不提交到 git：

```powershell
powershell -ExecutionPolicy Bypass -File scripts\fetch_webview2.ps1
```

产物：

```text
third_party/webview2/runtime/109.0.1518.78/
  x64/  (约 440MB)
  x86/  (约 400MB)
```

编译 PoC：

```powershell
$env:GOTOOLCHAIN = "go1.20.14"
$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$env:GOARCH = "amd64"
go build -trimpath -o dist\webview2probe.exe .\cmd\webview2probe

# 386 / WoW64
$env:GOARCH = "386"
go build -trimpath -o dist\webview2probe-386.exe .\cmd\webview2probe
```

主程序构建：

```powershell
go build -trimpath -ldflags "-s -w -H=windowsgui" -o dist\WIN7Harness-amd64.exe .\cmd\win7harness
.\dist\WIN7Harness-amd64.exe
```

exe 本身复用现有 Agent；要启动 GUI，必须把匹配架构的 Fixed 109 目录取到 exe 旁的 `WebView2\109.0.1518.78\x64`（或 x86）。

运行（开发期缓存）：

```powershell
.\dist\webview2probe.exe -runtime third_party\webview2\runtime\109.0.1518.78\x64
```

主程序直接从 exe 旁的 `WebView2\109.0.1518.78\x64`（安装包布局）启动。
`-auto-close 8s` 可用于 probe 的无交互 smoke test。

> GUI 构建必须加 `-H=windowsgui`（正式构建脚本已包含）。漏掉时 Windows 会把它当成控制台程序，启动界面时会同时弹出一个黑色终端窗口；`-run` / `-selftest` 等命令行模式仍会按需附着或分配控制台。

## Win7 验证

2026-12-01 在同一台 Win7 Ultimate SP1 x64 VM（1024×768）上：

| 架构 | 结果 | 浏览器 UA |
|---|---|---|
| amd64 | 页面启动，Go 绑定正常 | `Edg/109.0.1518.78` |
| 386（WoW64） | 页面启动，Go 绑定正常 | `Edg/109.0.1518.78` |

主程序 `WIN7Harness-amd64.exe -ui=webview2` 和 386 产物也在同一 VM 上启动成功，
运行时分别通过 `WIN7H_WEBVIEW2_RUNTIME` 指向 x64/x86 固定版本。在宿主 Windows 11 上
接入真实模型测试过发送、流式正文、`turn_end` 和 token 用量。

v3.0.0 另外在 96 DPI 验证了欢迎引导、命令面板、系统托盘和设置页；DPI 视觉回归（同一 Win7 VM，原生 96/120/144 系统缩放，非宿主缩放）：

| LogPixels | 缩放 | 验证内容 | 结果 |
|---|---|---|---|
| 96 | 100% | amd64/386 启动、空态、设置页 | 通过；984×728 窗口完整落在工作区内 |
| 120 | 125% | amd64/x86 空态、设置页、侧栏与底部设置入口 | 通过；设置页单列，无字段截断 |
| 144 | 150% | amd64 空态/设置页；x86 空态与输入区 | 通过；侧栏保留 210px，设置导航折行，模型刷新按钮收起，“每次确认”和发送键完整可见 |

验证页包含会话侧栏、消息区、输入框和“调用 Go”按钮；主程序聊天页复用现有
`agent.Engine`，会显示工具开始/结束卡片并弹出确认框。

## 打包

安装包/便携 zip 应包含与 exe 同架构的运行时：

```text
WIN7Harness.exe
WebView2/
  109.0.1518.78/
    x64/
      msedgewebview2.exe
      LICENSE.txt
      ...
```

x86 包对应 `x86/`。宿主通过 `BrowserExecutableFolder` 显式指向该目录，不使用
Evergreen 搜索；这样不会误用用户机器上的新版 WebView2。
运行时由 `scripts/fetch_webview2.ps1` 下载，`scripts/stage_webview2.ps1`
把对应架构复制到 `dist/WebView2/`。Release workflow 会先 fetch 再用
`build-release.ps1 -WebView2` 构建，安装器和 ZIP 都会带运行时。只构建 exe 只能用于 CLI/自检，不能作为可发布的 GUI。

`third_party/go-webview2` 是上游 MIT 项目的小型 fork，增加了
`BrowserExecutableFolder` 选项。上游通过环境变量覆盖固定运行时在当前加载器上
不稳定，显式参数更可靠。

## 当前收尾

1. 用新 Release 资产完整跑一次 WebUI 更新下载、校验、暂存和安装重启闭环。
2. 每次发布前重跑全量测试、`-selftest --offline` 和双架构 GUI 构建。

## 安全边界

- 固定运行时 109 已冻结，不能视为安全浏览器。
- 本地 HTML 只允许由 `go:embed`/本地资源加载；禁止 `http(s)`、`file` 导航和弹窗。
- 外部工具/模型输出按不可信文本处理；Markdown/HTML 必须消毒。
- 后续接入时关闭 DevTools、默认上下文菜单、下载、权限请求和外部协议。
