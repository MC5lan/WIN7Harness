# WebView2 UI（Fixed Version 109）

状态：**唯一 GUI。主界面、会话、工作区分组、设置、扩展与插件（含助理/专家）、资料库、深度研究、任务看板、自动化、用量、诊断、通知和比较页均已迁移；GDI 自绘界面已移除，Fixed 109 运行时随完整包分发。**

目标是用 WebView2 承载新的聊天/设置 UI，Go 继续负责 Agent、工具、会话和命令。
Win7 SP1 最后支持的是 WebView2 109，因此使用 **Fixed Version 109.0.1518.78**，随安装包分发，不依赖用户机器上的 Evergreen Runtime。

启动主程序：

```powershell
.\dist\WIN7Harness-amd64.exe
```

`-ui=webview2` 仍被兼容接受，但 WebView2 已是唯一界面；`-ui=gdi` 会报错。当前已接入：发送、流式正文、代码块一键复制、工具开始/结束卡片、停止、危险操作确认、diff hunk 审阅、模型/工作区状态（含多自定义内网端点、`NoAuth` 与表单直测连接）、会话列表和会话持久化、工作区分组与 `@`/`/` 输入助手、设置页（含资料库 `.xlsx` 导入/深度研究/浏览器自动化试抓页面结构）、任务看板、自动化（可视化排期/OA 周报模板/受控报告目录/Markdown 结果复制与导出/目录守护/后台任务）、扩展与插件（技能/子代理/MCP/插件/设备，含角色开始入口）、远程指挥台（启动/停止/配对码/二维码）、用量与成本（本会话上下文/Token/耗时可视化 + 跨会话洞察与热力图）、离线自检/诊断、通知和并列比较。会话保存在 `%LOCALAPPDATA%\Win7Harness\webui-sessions`。WebUI 通知页已接入更新检查、下载、校验和安装重启；便携模式 U 盘密码、系统托盘、首次欢迎引导、命令面板、全屏切换已迁移；原生 x86/amd64 页面均已完成 96/120/144 DPI 布局回归。

## 交付形态与依赖

- **完整包不是单文件、也不是零依赖。** 安装包/整合包包含 Go exe 与 WebView2 Fixed 109 Chromium 运行时。
- x64 运行时约 465 MB，x86/双架构包含在整合包中；Release 整合包约 0.7 GB 下载、约 0.9 GB 安装。
- 不依赖系统安装的 WebView2 Evergreen、.NET 或 Electron；但缺少随包运行时，GUI 不能启动。
- 便携模式必须复制整个 `WIN7Harness` 目录（包含 `WebView2`），不能只复制 exe。

## 功能探针

仓库内置 `internal/webchat/web/test_probe.js`，通过 `WIN7H_WEBCHAT_TEST_REPORT` 启用。程序启动后会在临时配置中自动检查主入口、18 个设置分区、命令面板、模态框、主题、模型保存、工作区分组、`@`/`/`、资料库、深度研究、任务看板和主要 Go 绑定，写完 JSON 报告后退出。

```powershell
powershell -ExecutionPolicy Bypass -File scripts\webui_probe.ps1 `
  -Exe .\dist\WIN7Harness-amd64.exe `
  -Runtime .\dist\WebView2\109.0.1518.78\x64 `
  -ProbeHome $env:TEMP\win7h-probe `
  -Report $env:TEMP\win7h-probe\report.json
```

> `-ProbeHome` 的旧参数名 `-Home` 仍通过 Alias 兼容；不要直接写 `$Home`，Windows PowerShell 把它当只读自动变量。

当前标准 UI 探针内置 **371 项**检查（以报告 JSON 的 `checks` 为准）。

2026-12-23 修复语音输入在 WebView2 中始终提示“当前环境不支持麦克风”：主界面不再用 `SetHtml`（`about:blank` 非安全上下文，Chromium 会隐藏 `navigator.mediaDevices`），改由随机 token 路径的 `http://127.0.0.1` 回环页面服务提供，导航守卫只放行该精确地址；探针新增 `voice-secure-context`（校验 `isSecureContext`、`location.origin`、`mediaDevices.getUserMedia`、`AudioContext` 与 `#micBtn`），检查数 343→344；宿主机 Windows 开发机 WebView2 Fixed 109 探针 amd64 与 386 均 **344 项 / 0 failures**。

2026-12-12 商用级界面重构（SPEC-032：52px 图标轨 + 248px 会话栏、Studio Light/Dark 双主题、设置弹窗扁平 6 页、扩展 4 段 Tab、自动化 4 段 Tab、主题可视化卡）及后续修正后，开发机 WebView2 Fixed 109 探针为 **334 项 / 0 failures**（含 `side-rail-*`、`rail-tooltip-*`、`rail-expand-*`、`rail-toggle-anchor`、`rail-extra-icons`、`sheet-open-from-rail`、`sheet-close-restores`、`sheet-extensions-renders`、`tool-sheet-workspace`、`settings-sheet-overlay`、`nav-settings-keeps-sidebar`、`drawer-collapsed-settings-sheet`、`drawer-collapsed-side-full`、`settings-table-wrap-*`、`settings-theme-active-initial`、`theme-hc-card-active`、`automation-browser-tab`、`automation-browser-panel`、`hero-collapse-*`、`palette-groups`、`assist-slash-*`、`perm-chip-selector`、`perm-menu-*`、`permchip-chevron-direction`、`empty-composer-bottom`、`hero-no-subtitle`、`hero-in-welcome`、`hero-expand-anchored`、`fullscreen-entry`、`usage-*` 等断言），amd64 与 386 双架构均通过；`node verify_ui.js` **118 通过 / 0 失败**，`scripts/audit_ui.js` **0 致命**，`app.css` 未定义变量 **0**。2026-12-21 在 Win7 Ultimate SP1 x64 QEMU VM（1024×768、32 位色、`WIN7H_DISABLE_GPU=1` 软渲染）补跑：amd64 与 386（WOW64）UI 探针均 **334 项 / 0 failures**，双架构 `win7_verified=true` 与 Chromium 109.0.5414.0 冒烟通过；证据见 [docs/archive/validation/win7-validation-20261221.md](archive/validation/win7-validation-20261221.md)。

2026-12-22 新增中英文界面切换（`internal/webchat/web/i18n.js`，`assets.go` 内联到 `app.js` 之前；设置→外观与交互「界面语言」/命令面板切换），探针新增 `i18n-toggle-cycle`、英文面板与后端报错翻译断言，检查数 334→343；宿主机 Windows 开发机 WebView2 Fixed 109 探针 **343 项 / 0 failures**。2026-12-22 在 Win7 Ultimate SP1 x64 QEMU VM（1024×768、32 位色、`WIN7H_DISABLE_GPU=1` 软渲染）复验：amd64 与 386（WOW64）UI 探针均 **343 项 / 0 failures**，离线自检均 75 通过 / 0 失败 / 14 跳过（未传 Chromium 109，ST78–ST89 跳过）；小分发包 `WIN7Harness-Downloader.exe` 也在 VM 中完成识别架构→下载→SHA-256 校验→启动测试安装包的全流程；证据见 [docs/archive/validation/win7-validation-20261222.md](archive/validation/win7-validation-20261222.md)。

## 页面布局

- 左侧采用两级结构：**52px 极窄图标轨（`.side-rail`）** + **248px 独立会话栏（`.side-drawer`）**，整体仍在 `<aside class="side">` 内，设置页隐藏 `.side` 时自动全窗口。图标轨收敛为：顶部品牌 Logo（点击回会话），下方依次是会话、自动化（时钟图标）、扩展与插件、深度研究、资料库、用量统计、工作区等常用入口，扩展槽 `#railExtraGroup` 承载这些按钮，底部为“设置中心”；资料库按钮以浮层 Sheet 打开独立资料库视图（`#knowledgepane`，遮罩之上、背景对话保留，按需读取文档列表，不跳设置页）；扩展与插件按钮同样以 Sheet 打开独立扩展视图（`#extensionspane`），技能/子代理/MCP/插件管理都在这一个视图里，不再保留单独的“助理与专家”页；自动化也以 Sheet 打开（`#automationpane`，4 段 Tab：定时任务 / 目录守护 / 运行记录 / 内网浏览器，内网浏览器配置在这里；远程指挥台在设置页），点遮罩、Esc 或页头「关闭」收起，再点图标轨同一按钮可切换；用量统计与工作区以工具 Sheet 打开；扩展与插件 / 自动化也仍可由 `Ctrl+K` 命令面板置顶的「工作台直达」进入。顶部品牌 Logo（`#railToggleBtn`，紧挨会话图标上方）**本身即展开/收起开关**，不另设箭头按钮：`.rail-logo` 用 `align-self: flex-start; margin-left: 6px` 固定左对齐锚点，展开/收起时其几何位置完全不变，悬停气泡与 `aria-label` 由 `syncRailToggle()` 同步为「展开/收起导航文字」，展开态另给 Logo 一个静态选中底色。默认 52px 纯图标轨（悬停/聚焦显示名称气泡），点击 Logo 后 `body.rail-expanded` 把 `--rail-w` 改为 132px 并同步重算 `--side-w`（网格第一列与轨道同宽；窄窗 ≤760px 收窄为 104px 避免挤掉会话列），`.rail-btn.navitem` 改为横向「图标 + 文字」布局，复用 `data-label` 的 `::after` 伪元素常显各按钮名称文字（展开态伪元素改为 `position: static`、`visibility: visible`，气泡样式归零），**不新增 DOM 节点、定时器或动画**；再点 Logo 收起还原。状态以内存态为准并尽力写 `localStorage`（键 `win7h.rail.expanded`），会话 / 设置图标点击仍照常切换视图。会话栏顶行与右侧顶栏同为 50px：收起侧栏 + “会话” + 管理工作区分组 + 主色“新建”；一体化圆角搜索框内嵌“全文”按钮；中部 100% 剩余高度给 `#sessions`（分组树/拖拽排序/悬停 `···`/组内 `+`/运行态指示点保持不变）；底部不再显示“已归档”折叠区与连接状态条。分组头含折叠箭头（折叠状态以内存对象为准，`localStorage` 键 `win7h.side.collapsedgroups` 仅尽力持久化）、文件夹图标、计数徽标与悬停 `+`（每个分组内最多保留 1 条未提问且未改名的空白“新会话”；新建会话仅按当前分组或所点分组 `+` 判断是否已有空白会话，有则复用、无则在该分组新建，不影响其他分组），当前工作区分组带强调色圆点；点击分组标题或输入框分组下拉调用 `workGroupSwitch` 切换到目标分组的工作目录与最近一条会话（无会话则新建），**不会修改原会话的归属分组**；分组下会话整体缩进并有 1px 树形引导线。会话行右侧默认显示相对时间，悬停切换为 `···` 菜单按钮；支持拖动调整组内顺序（搜索时暂不可拖，顺序存本机 `session-order.json`）；右键重命名/移动到分组（显式修改归属）/导出 Markdown/归档/恢复/删除保留。输入框旁的分组下拉支持搜索、新建分组和选择本地文件夹。归档或删除当前会话时自动切到最近一个未归档会话；归档数据仍保留在本机，但不再有侧栏折叠区和设置页管理入口。
- 桌面端支持两级收起：图标轨右侧固定锚点的面板按钮只隐藏 248px 会话列并保留 52px 图标轨（按钮位置不随收起/展开变化，窄窗改由会话栏内按钮关闭），`Ctrl+B` 则收起/展开整个左侧双栏；收起状态以内存态为准并尽力写 `localStorage`（键 `win7h.drawer.collapsed` / `win7h.side.collapsed`）。整个侧栏收起后 `.app` 网格变单列，顶栏最左出现“展开侧栏”与紧凑“新会话”图标按钮。窄窗（≤760px）仍走抽屉 `body.side-open` + 遮罩逻辑；`≤1100px` 时图标轨 52→48px、会话栏 248→212px。
- 对话页顶部只保留会话标题；原“对话 / 用量 / 工作区”分段页签已移除（用量/工作区经设置页、命令面板或输入栏上下文胶囊进入）。顶栏右侧的面板入口显示文字“命令/跳转”与 `Ctrl+K` 键帽（`.cmdbtn` + `.cmdlabel`，`title`/`aria-label` 同为“命令/跳转（Ctrl+K）”），点明它是全局命令与页面跳转入口；窄窗 ≤760px 隐藏文字标签，仅保留搜索图标与键帽以免挤压会话标题。
- 空会话为居中欢迎组：44×44 品牌标识、标题、带 SVG 图标的建议胶囊，以及胶囊下方的活跃度摘要（默认收起为一行统计 + 7 日迷你格，点「展开」才在欢迎组内展开全年热力图）；原单行价值说明副标题已移除（原“配置只存在这台电脑上”的隐私说明与状态栏状态点也已移除，不新增 JS 或定时器）；有消息后切换为窄栏对话流和吸底输入框。主页面不显示 Fixed 109 等技术标识、模型标签或重复说明。
- 设置以**弹窗 Sheet** 打开（图标轨齿轮触发，`#settingspane.as-sheet` + 遮罩，Esc / 关闭 / 遮罩点击可退出），内部是**扁平 8 页**导航（无域标题）：模型与端点、模式与偏好、外观与交互、权限与执行、网络与通知、远程指挥台、预算与单价、诊断与关于（更新设置与更新卡都在这里）。图标轨已有独立入口的功能页（扩展与插件、资料库与研究、工作区、用量统计）不再出现在设置导航里，避免重复；旧的独立页名（执行策略、预算、通知、比较、远程、研究、关于）经 `SETTINGS_ALIASES` 合并到上述页面或改跳图标轨 Sheet，旧入口名仍可跳转。每个合并页可承载多个动态分区容器（`TOOL_SETTINGS.content/extra`），带表单的分区改为修改后自动保存（防抖 + 失焦/切页落盘），不再显示全局“保存设置/重新载入”按钮；敏感项切换前弹确认。工具页按需生成独立内容容器。窗口变窄时导航自动折成多行，设置表单在可用内容宽度不足时切换为单列。视觉上采用 iOS / DSH 风格的分组行布局：`.setgroup` 分组（小标题 + 圆角容器）内按 `.setrow` 排列，标题与说明在左、控件在右，行间细分隔线；布尔项渲染为开关，枚举为右侧下拉，复杂内容（表格、插件市场、主题卡、端点卡）保留富区块。主题区除浅色/深色/高对比三张卡外，还有自定义三色取色器（背景 / 面板 / 强调色；文字与描边按背景明度推导，`localStorage` 尽力持久化）。
- 设置页分层细节：模型与端点拆为“端点 / 提供方”“端点与模型接入”卡片；生成偏好、运行模式与自定义参数独立到“模式与偏好”页，端点以可点选卡片列出（名称、Base URL、Key 状态、模型数、当前标记，附测试 / 拉取 / 删除），新增弹窗支持预设、Key 与默认模型；回复长度、上下文窗口、工具档位、提示缓存与工具轮数收进原生 `<details class="settings-advanced">`；浏览器自动化把 4 个复选框统一为 `.check` 复选区，自定义路径、CDP 地址与空闲超时收进高级折叠区，副标题明确“本页配置独立保存，修改后自动生效”；远程指挥台提供“修改端口与监听设置”直达网络页。扩展中心改为 4 段 Tab（插件市场 / 已装插件 / 技能与子代理 / MCP 与设备），技能表提供“开始 / 启停 / 复制”，子代理可新建/开始/删除，MCP 可安装/重连/使用；图标轨与设置入口共用同一页面。自动化中心改为 3 段 Tab（定时任务 / 目录守护 / 运行记录与队列），非激活面板仅用 `[hidden]` 隐藏、DOM 全部保留；原“助理与专家”页已并入扩展与插件页，不再单独提供筛选。插件启用/卸载/回滚统一走 `#confirmModal`，不再调用原生 `window.confirm`。状态改用 `.status-pill`，表格统一包 `.table-wrap` 横向滚动容器。`Ctrl+K` 命令面板定位为全局命令 / 跳转入口：空搜索时按“工作台直达 / 快捷操作 / 工作台 / 系统设置”分组显示，「扩展与插件」「定时任务与自动化」置顶，输入关键词即时扁平过滤。
- 输入框内联高亮与联想：保留原生 `<textarea id="input">`，外包 `#inputWrap` 并在底层叠加同步镜像层 `#inputBackdrop`（纯文本不含 `@`/`/` 时隐藏并清空，退回原生单层渲染；`compositionstart` 暂停高亮以兼容 Win7 中文输入法；长度超过 4000 字、`vm-mode` 超过 2000 字或命中超过 60 个 token 时自动降级回原生纯文本）。`@` 引用与独立 `/指令` 分别以蓝色/紫色胶囊样式区分（自动排除邮箱与普通路径），候选面板、上下文 chip 与已发送用户气泡复用同一套语义令牌（含 `.user-ctx-badge` 上下文徽标），兼容浅色、深色、高对比与自定义主题。`@` 文件候选采用有界浅层 BFS 扫描（深度 ≤ 4、上限 400 条、时间预算 150ms，跳过 `.git`/`node_modules`/`dist`/`third_party`/`vendor` 等目录）；输入框 5 个浮层（附件/分组/审批/运行时/联想）经 `closeComposerPopups()` 统一互斥收口。`@` 引用胶囊与正文双向同步删除（斜杠命令清空输入时同步清除引用），切换会话按有界内存缓存（最多 20 条）隔离输入草稿与 `@` 引用并自动聚焦输入框；空输入框支持 `↑`/`↓` 回填最近 30 条已发提示词，`Ctrl+N` 新建会话，`Esc` 取消编辑重发；图片附件缩略图与会话内轻量图片芯片支持点击弹窗按需限边预览（`previewImage`，32 位/低内存/`vm-mode` 上限 1024px，关闭即清 `src`；历史与事件流仅传轻量元数据不传 base64），对话正文与工具卡中的非图片产出物芯片左键点击在右侧 `#filePreviewPanel` 侧栏按需限额预览（Markdown 支持「源码/渲染」切换，代码超行数自动降级纯文本，Office/PDF 支持文本提取，宽屏并排、与任务看板互斥、关闭即清空 DOM），右键文件芯片或带本地路径的图片芯片弹出菜单提供「打开文件 / 打开方式… / 复制文件路径 / 在资源管理器中打开」（`openFileDefault` / `openFileWith` 禁止直接拉起可执行/脚本/快捷方式后缀，`revealPath` 调用 `explorer.exe /select` 高亮选中，均受工作区与受控数据目录白名单校验），工具参数与输出支持一键复制；联想面板支持 `Enter`/`Tab` 补全、点击外部收起，错误气泡提供一键「重试」。
- 输入框右下角为合并的运行时胶囊：文案为「模型短名 · 思考强度等级」（如「模型 · 自动 / 低 / 中 / 高」，不再带“思考”二字），其左侧紧邻上下文占用胶囊 `#ctxPill`（窄窗 ≤760px 隐藏，避免挤压左侧选择器）；点击向上弹出统一浮层（模型过滤搜索 + 刷新 `/models` 小图标 + 按端点分组的可滚动模型列表 + “思考强度”自动/低/中/高分段），点其他端点的模型会连同活动端点一起切换（`updateRuntime(providerID, model, effort)`）。原独立模型 `<select>`、刷新按钮与思考强度 `<select>` 已移除；工具栏 `@` 按钮也已移除（键盘输入 `@` / `/` 的联想与 `contextList`/`contextResolve` 引用逻辑完整保留）。选择后立即重建当前会话引擎；若端点只返回 reasoning 且降级成功，本会话会缓存该能力并提示已自动降级。胶囊与分组 / 审批模式选择器默认无边框透明底（幽灵态），hover 或菜单展开才显示背景与描边；三者统一为「SVG 图标 + 文字 + 下拉箭头」胶囊（`.groupchip` / `.permchip` / `.runtimechip` 共用同一套规则，箭头展开时由朝下旋转为朝上）。审批模式不再点击循环：点 `#permChip` 弹出 `.permmenu`（复用 `.groupmenu` 浮层，宽 248px），列出「每次确认 / 自动执行 / 只读计划」三项，当前项高亮并打勾，选中调用 `setPermMode` 后立即同步胶囊文字与设置页 `<select>`；浮层底部提供「权限与审批设置…」，右键胶囊同样进入权限设置。打开任一浮层会关闭其它三个，`Escape` 与点击外部均可关闭。
- 输入框下方状态栏为实时遥测条：左侧仅在有动作时出现状态文本（状态点已移除；空闲态 `#status` 为空并由 `:empty` 隐藏，已移除「就绪 · 随时可以开工」兜底文案，不再留空白占位）；右侧等宽数字遥测。生成中每秒刷新 `约 xx.x tok/s · TTFT x.xs · 已用秒数`（首字延迟从第一个 content/reasoning chunk 计时，速率按流式字符估算）；完成/空闲态结合 `turn_end` 与 `window.usage()` 显示均速、`token 计数 (in/out)`，开启 `cost_board` 且有费用时附预估费用。可点击的“上下文 xx%”胶囊（≥75% `--status-warn`、≥90% `--status-bad`，点击跳转设置“用量与成本”，tooltip 附缓存命中率）已移到输入栏模型胶囊左侧，不再属于状态栏；生成中由 `renderBusyTelemetry()` 隐藏，空闲态由 `refreshIdleTelemetry()` 恢复。原 `.ai-note` 长提示已移除。
- 新会话空态：`.chatwrap` 撑开剩余空间（`flex: 1 1 auto`）并以 `justify-content: flex-start` 排列；欢迎组 `.emptyhero`（44×44 品牌标识、标题、建议按钮、活跃度摘要）用 `margin-top/bottom: auto` 以整个 `chatWrap` 为基准居中，再以 `position: relative; top: -24px` 相对上移一点（不新增节点或动画）。活跃度 `#heroActivity` 是欢迎组内建议按钮之后的普通流内元素（`margin: var(--sp-4) auto 0`、`max-width: var(--read-w)`，不再绝对定位），展开/收起只改变自身高度并让欢迎组重新居中；输入框（含遥测条）仍与对话态一样贴底，落在会话栏「已连接」上方横线所标识的底部区域。空态副标题 `<p>` 与 `.emptyhero p` 样式已删除，`.emptychips` 改为 `margin: var(--sp-4) auto 0`、`gap: var(--sp-3)`、`max-width: 660px`，胶囊自然换行。摘要默认无边框低调显示，展开时才呈现细描边圆角卡：默认收起（状态尽力持久化 `win7h.hero.act.collapsed`，仅显式 `'0'` 为展开）；收起态一行显示统计 `#heroSummary`（本周一至今天的会话数 · tokens，token 数用 `fmtNum` 缩写）、最近 7 日迷你格 `#heroMini`（7 个蓝阶小格）与「展开」按钮，此时不生成全年节点；点「展开」才生成 `#heroGrid` 全年 52~53 周 × 7 天小圆角方格与 `#heroMonths` 月份轴（对齐各月第一周），再点「收起」立即清空两者。已移除“会话数 / Token 数”指标切换与“全部分组”下拉，色阶固定按会话数统计（数据来自 `usageOverview('year','all')` 的 `days`，只统计当年）；橙阶统一 5 档色阶（`--act-heat-0..4`，三主题各自定义），迷你格与全年格悬停 `title` 均显示 `YYYY-MM-DD · X 个会话 · Y tokens`；点击全年网格/月份轴区域进入用量与成本页（迷你格与展开按钮不触发跳转）；网格与月份轴包在同一个横向滚动容器内，窄窗下始终对齐。仅空态加载，30 秒内复用缓存，不阻塞初始化。
- **Win7 渲染性能优化（AGENTS.md §1.4 红线）**：流式正文改为「自适应节流 + 冻结块增量渲染」——刷新延迟随已收文本长度放宽（`<2000` 字 50ms、`2000~8000` 字 140ms、`>8000` 字 260ms，`vm-mode` 再乘 1.8，上限 480ms），并按空行/闭合围栏把已稳定前缀块冻结复用（`a.mdStable`），每帧只重绘仍在增长的尾块（`a.mdTail`），把长回复的每帧全量重解析从 O(n²) 降到 O(n)；`turn_end` 再做一次完整收尾渲染保证表格/嵌套语法 100% 准确。联想面板（`#assistPanel`）与命令面板（`#paletteList`）悬停/方向键改为原地切换 `.sel` 并滚动到可视区，不再整树重建 `innerHTML`；对话内 `Ctrl+F` 查找改为 150ms 防抖（`vm-mode` 240ms）、单次上限 500 处命中并支持 `Enter`/`Shift+Enter` 跳转；侧栏搜索框支持 `Enter` 触发跨会话全文搜索。侧栏 `renderSessions()` 先比对渲染签名（会话 id/标题/updated/分组/归档、当前分组与选中、搜索词、折叠集合），一致则跳过整树重建；任务看板轮询仅在 `busy` 期间运行，`document.hidden` 时跳过后端读取，`vm-mode` 放宽到 3s，看板未打开时隔次只刷角标。历史回放对「无正文、无思考、仅工具」的轮次不再制造空气泡，直接渲染工具卡。首页活跃度卡片按同一红线做默认低开销：收起态只生成 7 个格子 + 一行文本，不建立全年约 364 个 `span`；全年网格仅在用户点「展开」时一次性生成、点「收起」即清空，避免 32 位进程常驻大批量节点与 `--disable-gpu` 软渲染下的反复重排/重绘；格子信息用原生 `title` 属性提供，不新增悬停 JS 监听或高频事件；审批模式下拉为 3 项静态 DOM、仅切换 `current` 类与 `aria-checked`，不重建节点、不加定时器或轮询；`vm-mode` 下动画与阴影归零。
- 代码块使用独立 header 行结构：`.md-code`(div) → `.md-code-head`（左语言标签、右 `.md-code-actions` 含「自动换行」切换与复制按钮）→ `pre > code` → 可选折叠按钮；语言/复制不再绝对定位盖住首行代码，且 `>24` 行的 `.md-code.is-collapsed pre { max-height: 360px }` 折叠规则随结构修正后真正生效（点「展开全部/收起代码」切换）；点「自动换行」切换 `.is-wrapped`（含行号续行对齐，纯 CSS 类切换零性能成本）。胶囊下拉箭头（分组、运行时）默认朝下、展开朝上，契合向上弹出的浮层方向。消息操作条（复制/重新生成/编辑重发）平时隐去、悬停或聚焦时显现，最后一条助手回复保持常显；工具调用卡片默认折叠（运行中的卡片也不再自动展开，点 summary 查看参数与结果，展开状态按会话记忆），工具卡片头部摘要提炼 `cmd` / `path` / `pattern` 等关键参数，完整原始 JSON 收进展开区。
- 思考事件在助手消息内以默认折叠的流式“思考过程”显示，避免长推理占据整页；工具卡带终端图标和状态；显式思考强度只返回 reasoning 而没有正文/工具时，会自动去掉该参数重试一次。正文/思考流使用增量文本节点，滚动仅在用户接近底部时自动跟随。
- 停止按钮与发送键共用输入框右下位置（生成中切换为停止）；停止后立即解除忙碌态。输入框下方不再显示重复状态行，避免输入区上下跳。滚动条跟随浅色/深色主题，不显示黑色系统滚动条。
- 生成中插话：输入框不再禁用，发送键与停止键并存；右下角出现「插话 / 排队」切换钮 `#steerMode`（`steerModeLabel` 显示当前模式，`localStorage` 键 `win7h.steer.mode`）。生成中 `Enter` 按当前模式发送，`Alt+Enter` 临时以相反模式发送。所有流式/工具事件都带 `turn_id`，前端只接受当前 turn 的帧；插话被接受后由 `turn_interrupted` 事件携带服务端权威草稿（`partial_text`）对当前气泡做**一次**收尾渲染并加 `.interrupted-label`「已截断的草稿」徽标，随后插入 `.steer-divider` 分界线与带 `.steer` 类的用户插话气泡，再由 `turn_start(steer:true)` 开启新气泡——**不调用 `renderHistory()` 整树重绘**、不新增定时器或动画，样式仅静态边框/色块，`vm-mode` 下无额外开销。工具执行阶段的插话走 Soft Steer：接口返回 `soft_accepted` 并在状态栏提示「已收到插话，当前工具完成后立即转向」；工具收尾后由 `turn_soft_steered`（`new_turn_id` / `steer_message` / `reason:"soft_steered"`）插入分界线与插话气泡并切入新一轮，`turn_interrupted`、`turn_soft_steered`、`stopGen()` 与 `status:"已停止"` 都会把仍在运行态的工具卡静态收尾为「已打断」/「已停止」。历史回放按 `historyView` 的 `interrupted` / `steer` 字段渲染同样的徽标与插话气泡样式，并在插话气泡前补画静态 `.steer-divider`（前一条为 assistant 回复或上一次插话时），保持刷新回放与实时流一致。排队消息由后端在 `turn_end` 后自动发送：`steer_sent` 由后端在确认引擎空闲、真正启动新一轮之前下发（严格早于 `turn_start`/流式帧），`sent_as_new` 响应不再由前端重复 `addMsg`。输入框上方新增默认 `hidden` 的静态队列条 `#steerQueueBar`：仅当 `items.length > 0` 时显示，最多展示前 3 条摘要与「插话」（`steerQueuePromote`，title「立即插话」）/「删除」（`steerQueueRemove`）按钮，超出显示「还有 N 条…」，底部「清空」（`steerQueueClear`）；用户点「停止」后残留队列保持暂停态并显示「继续发送」（`steerQueueDrain`），状态栏提示「已停止（队列中仍有 N 条待发消息，点击可发送或清空）」，同时 `b.stop()` 后 `onSessionRunDone` 不再自动消费队列。队列变化仅通过轻量 `steerQueueChanged` 事件（`{session_id, items, paused}`）与 `applyState` 局部更新 `#steerQueueBar`，不触发 `sessionsChanged` 全量重绘，零动画、零 `backdrop-filter`、零定时轮询。后端 `emitFor` 在 `turn_interrupted` / `turn_soft_steered` 时丢弃合并缓冲里旧 turn 的残帧（权威草稿已随事件下发），并对插话后的会话保存做异步单飞限流，避免机械硬盘上在 UI/引擎线程同步写整份 JSON。
- 应用图标使用 `build/win7harness.ico` 的同一套图形：窗口图标、侧栏品牌、空态标识和助手头像一致；用户头像使用内联矢量人像 SVG。
- 配色采用 **Studio Light / Studio Dark 双主力主题**（`tokens` 层统一语义令牌：表面四级、描边两级、文字三级、暖橙强调、状态语义词、三档阴影与 scrim；`--act-heat` 为橙阶）。支持**声明式 JSON 主题**（`<DataDir>/themes/*.json`，单文件 ≤ 32 KiB，纯 CSS 颜色令牌白名单，无壁纸/动画/`backdrop-filter`，零 Win7 性能开销），由 `theme_list` / `theme_save` / `theme_delete` 工具、内置 `theme` 技能及 `/theme <描述>` 斜杠命令联动生成，在设置页「外观与交互」中一键应用或删除；配置值兼容 `custom:<id>`，缺失时自动回退 `light`。顶栏不再放主题按钮：主题可在设置页「外观与交互」的可视化主题卡选择，或命令面板「切换主题」一键在浅色与深色间切换并即时保存；`hc` 高对比令牌块保留用于老配置兼容。`body.vm-mode` 下动画/阴影/毛玻璃全部归零，空态 Logo 使用轻 `box-shadow` 而非 `drop-shadow` 滤镜。设置中心与工具 Sheet 采用居中的圆角对话框（设置页固定高度可滚动，独立工具 Sheet 随内容收紧），左侧导航使用中性灰选中态，分组行采用平铺细分隔线、白底细边框输入控件与描边危险按钮，避免多层灰色卡片堆叠。
- 初始窗口会夹取到主显示器工作区（宽高各留 20px 边距），不再在 1024×768 或高 DPI 下把左侧栏挤出屏幕；窄窗口下运行时胶囊与幽灵 chip 自适应收窄，上下文占用胶囊在 ≤760px 时隐藏，保证“每次确认”和发送键不被截断。
- **内网 Win7 VM 与交互增强**：支持“虚拟机低资源模式”（禁用动画/模糊/阴影并启用 `--disable-gpu` 软渲染）、窗口位置/尺寸/最大化状态记忆、仅改外观选项不重启会话引擎、设置侧栏过滤、技能（含内置技能）独立启用/禁用开关、纯内网/离线模式、通知页本地更新包导入（`.exe`/`.zip`）、`web_fetch` 白名单内网域名与 GBK/自定义 CA 解码、浏览器受控下载目录与拦截域名一键加白、`.docx`/`.pptx`/`.vsdx` 解析、受信任 UNC 前缀与工作区快照按记录撤销（快照列表默认 3 条、可展开全部）、深度研究来源选择器（自动/公网/内网/本地）、长代码块（>24 行）自动折叠、助手“重新生成”、用户“复制/编辑并重发”、消息区与输入框自定义极简右键菜单（`#textCtxMenu`，兼容非 Debug 模式 WebView2 禁用原生菜单，零动画零性能负担）、对话内 `Ctrl+F` 查找高亮、侧栏跨会话全文搜索、浮动“回到底部”按钮、远程指挥台桌面宽屏侧栏伴侣视图，以及更新卡的 GitHub / 镜像站 / 更新日志 / 近期更新外链。

## 窗口与托盘

- 全屏不再占顶栏图标：`F11` 或命令面板「切换全屏」切换；默认普通窗口启动，退出全屏时恢复进入前的窗口位置、尺寸和最大化状态。`WIN7H_FULLSCREEN=1` 可开启启动全屏。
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
`build-release.ps1 -WebView2 -WebView2Slim` 构建，安装器和 ZIP 都会带运行时。只构建 exe 只能用于 CLI/自检，不能作为可发布的 GUI。

`-Slim` 默认使用 `conservative` 档：只保留 `en-US`/`zh-CN` 语言包，移除
`WidevineCdm`、`mspdf.dll`、`PdfPreview`。`-SlimProfile full` 会继续移除
Edge 遥测/AI/服务 DLL、NaCl、100%/200% 资源包等（Win11 探针已验证可启动渲染），
但必须先通过 Win7 SP1 真机回归（字体、原生下拉、右键菜单、输入法、剪贴板、滚动、弹窗）
才允许在发布 workflow 中切换。`EBWebView`、`libsmartscreenn.dll`、`ffmpeg.dll`、
`msedge_elf.dll`、`v8_context_snapshot.bin` 删除后无法启动，脚本会校验保留。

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
