# WIN7 Harness 完整使用指南

> 适用版本：v1.0.0 及之后。
> 这是一份“每个功能到底怎么用”的用户手册；安装包、开发、架构和威胁模型分别在
> [README.md](README.md)、[docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)、
> [docs/threat-model.md](docs/threat-model.md)。

WIN7 Harness 是一个能在 **Windows 7 SP1** 上运行的本地 AI 编程智能体：

- Go 核心 + 随包分发的 **WebView2 Fixed 109** 界面，不依赖系统 WebView2、.NET 或 Electron。
- 模型支持 OpenAI Chat Completions 兼容端点，以及 OpenAI Responses API、Anthropic Messages（Claude）与 Google Gemini 原生协议；配置、会话、资料库、报告都保存在本机。
- 能读写工作区文件、跑命令/测试、查代码、开子代理、定时执行任务、做资料库和深度研究。

---

## 目录

1. [安装、升级与卸载](#1-安装升级与卸载)
2. [第一次启动配置](#2-第一次启动配置)
3. [界面总览](#3-界面总览)
4. [会话与工作区分组](#4-会话与工作区分组)
5. [输入框完整用法](#5-输入框完整用法)
6. [模型与生成设置](#6-模型与生成设置)
7. [权限、安全与确认](#7-权限安全与确认)
8. [自动化：定时任务、目录守护、后台任务](#8-自动化定时任务目录守护后台任务)
9. [扩展与插件：技能、子代理、MCP](#9-扩展与插件技能子代理mcp)
10. [资料库](#10-资料库)
11. [深度研究与报告](#11-深度研究与报告)
12. [任务看板](#12-任务看板)
13. [通知、更新、诊断与自检](#13-通知更新诊断与自检)
14. [扩展、远程指挥台、并列比较、会话归档](#14-扩展远程指挥台并列比较会话归档)
15. [用量与成本](#15-用量与成本)
16. [界面、全屏与托盘](#16-界面全屏与托盘)
17. [键盘快捷键](#17-键盘快捷键)
18. [命令行模式](#18-命令行模式)
19. [数据位置与隐私](#19-数据位置与隐私)
20. [故障排查](#20-故障排查)
21. [已知限制与安全建议](#21-已知限制与安全建议)

---

## 1. 安装、升级与卸载

### 1.1 下载哪个包

| 系统 | 安装包 | 便携包 |
| :--- | :--- | :--- |
| 64 位 Windows 7 | `WIN7Harness-v<版本>-amd64-Setup.exe` | `WIN7Harness-v<版本>-amd64-win7.zip` |
| 32 位 Windows 7 | `WIN7Harness-v<版本>-386-Setup.exe` | `WIN7Harness-v<版本>-386-win7.zip` |

- **不确定架构 / 访问 GitHub 不稳定**：下载约 5 MB 的小分发包 `WIN7Harness-Downloader.exe`。它会自动识别 32/64 位架构，从多线镜像站（github.akams.cn 代理列表，github.tbap.top 优先）下载对应的 Setup 安装包并校验 SHA-256，然后自动启动安装向导；下载失败会自动回退 GitHub 直连。
- 每个包只带**对应架构**的 exe 与 WebView2，不要混用。
- 安装包约 150 MB，安装后约 0.5–0.9 GB；请预留空间。
- 完整包不是单文件：便携模式必须复制整个程序目录（含 `WebView2`），不能只复制 exe。
- 32 位包在 Win7 x64 的 WOW64 实测；原生 32 位 Win7 已明确跳过，不在验证基线内。

### 1.2 安装向导

1. **安装范围**
   - “仅安装给我”：不需要管理员权限，装到 `%LOCALAPPDATA%\Programs\WIN7Harness`。
   - “安装给所有用户”：需要管理员权限，装到 `C:\Program Files\WIN7Harness`。
2. **安装方式**
   - **标准安装**：写入开始菜单/桌面快捷方式，可在“程序和功能”卸载。
   - **便携安装**：程序和数据放进 U 盘/移动硬盘，不写注册表、不建快捷方式；换电脑插上即用。
3. **安装位置**：标准安装可改；便携安装选择盘符和目录。
4. 安装完成后勾选“启动 WIN7 Harness”。

### 1.3 便携模式与 U 盘密码

便携模式下，程序目录下会有 `data\`，配置和会话跟着 U 盘走。

- 首次使用可设置 **U 盘密码**，用于加密保存在 U 盘上的 API Key。
- 启动时如果已加密，会先弹出解锁框；密码只在本机内存中使用。
- 忘记密码时可“忘记密码/清除密钥”，然后重新配置 API Key。
- 注意：密码只保护 Key；会话正文、资料库和研究报告是普通文件，丢失 U 盘应按数据泄露处理。

### 1.4 升级与卸载

- **当前用户安装 / 便携安装**：输入 `/update`，或设置 → 通知 → 更新卡片 → 检查更新；可下载、校验并安装重启。
- **所有用户安装**：程序目录不可写时，请下载新版安装包覆盖升级，升级时会弹一次 UAC。
- 配置和会话默认保留，升级不会丢。
- 卸载默认保留 `%APPDATA%\WIN7Harness` 与 `%LOCALAPPDATA%\Win7Harness`；要彻底清理请手动删除。

---

## 2. 第一次启动配置

首次启动会显示引导页；之后可随时按 `Ctrl + ,` 或点左下角齿轮进入设置。

最少需要配置三项：

1. **接入协议 / Base URL**
   - 内置 OpenAI Chat Completions 兼容预设，并支持 OpenAI Responses API、Anthropic Messages（Claude）、Google Gemini 原生协议；也可添加自定义端点。
   - 示例：OpenAI 兼容 `https://api.example.com/v1`、Anthropic `https://api.anthropic.com`、Gemini `https://generativelanguage.googleapis.com`。
   - 本地 Ollama / LM Studio / vLLM 也可以填本机地址（协议保持默认 OpenAI Chat Completions）。
2. **API Key**
   - 只保存在本机；再次保存时留空表示保持原 Key，勾选“清除已保存的 Key”才会删除。
   - 内网免密网关（如 Ollama / LM Studio / 无鉴权 vLLM）可勾选 **无需 API Key**，也支持点击提供方旁的 **新增 / 删除** 管理多个自定义内网端点。
3. **模型 ID & 测试连接**
   - 可直接手输，也可点 **拉取模型** 从端点 `/models` 获取后选择；点 **测试连接** 可直接用当前表单（无需先保存）做 `/models`、基础对话与工具调用三步诊断。

建议同时设置：

- **默认工作目录**：Agent 实际读写文件的目录。
- **权限模式**：第一次用建议保持“每次确认”。
- **上下文窗口 / 最大回复长度**：按模型实际能力调整；不确定就用默认。

---

## 3. 界面总览

### 3.1 左侧栏

左侧是 **52px 极窄图标轨 + 248px 会话栏** 的双栏结构（≤1100px 时为 48 + 212px）：

- **图标轨**：顶部品牌 Logo（`#railToggleBtn`，就在会话图标上方），下方依次是会话、自动化（时钟图标，进入定时任务 / 目录守护）、扩展与插件、深度研究、资料库、用量统计、工作区等常用入口，底部是设置中心。**点击顶部 Logo** 可把 52px 纯图标轨展开为 132px 宽轨，图标旁常显各自名称文字（窄窗为 104px），再点收起；不设独立箭头按钮，Logo 用左对齐固定 6px 的锚点，展开/收起时它的位置完全不变（悬停气泡提示「展开/收起导航文字」）；状态尽力持久化到 `win7h.rail.expanded`。各入口统一以浮层 Sheet 打开（设置中心也是弹窗），不切换主视图、不打断对话。
- **会话栏顶部**：“会话”标题、管理工作区分组、主色“新建”。会话列收起/展开使用图标轨右侧固定锚点的面板按钮（位置不随收起状态变化）。
- **搜索会话**：一体化圆角输入框，右侧内嵌“全文”按钮做跨会话全文搜索。
- **分组**：按工作目录组织会话；分组标题可点击切换工作区。
- **会话列表**：单击切换；拖动可调整组内顺序（搜索时暂不可拖）；右键可重命名、移动到分组、导出 Markdown、归档、删除。
- **底部已精简**：不再显示“已归档”折叠区与连接状态；归档会话由右键菜单与后端管理，连接/模型信息见顶栏运行时胶囊。

扩展与插件、自动化、资料库、用量统计、工作区现在也能从图标轨直达：以浮层 Sheet 打开（背景对话保留，点遮罩 / Esc / 页头「关闭」收起，再点同一图标可切换），也可从 `Ctrl+K` 命令面板置顶的「工作台直达」进入；深度研究从图标轨或命令面板打开弹窗。设置中心同样是弹窗，且不再重复列出这些页面。

### 3.2 顶栏

- 左侧：侧栏开关（窄窗或桌面端收起态）、紧凑“新会话”按钮（收起态）、会话标题、当前工作区按钮。
- 右侧：命令/跳转按钮（文字“命令/跳转” + `Ctrl+K` 键帽，点击或按 `Ctrl+K` 打开全局命令 / 跳转面板；窄窗 ≤760px 隐藏文字只留图标与键帽）、任务看板、通知铃铛。全屏与主题切换不再占用顶栏：全屏用 `F11` 或命令面板「切换全屏」，主题在设置页「外观与交互」或命令面板「切换主题」。原“对话/用量/工作区”页签已移除（用量/工作区从设置页或命令面板进入）。
- 桌面端可用图标轨右侧固定锚点的面板按钮只收起 248px 会话列（52px 图标轨保留，按钮位置不变）；**`Ctrl+B`** 则收起/展开整个左侧双栏。收起与分组折叠状态以内存态为准（同一次运行内保持），并尽力写入 `localStorage` 持久化。收起后顶栏出现展开按钮与“新会话”快捷按钮。窄窗（≤760px）仍是抽屉逻辑。

### 3.3 对话区

- 用户消息、模型回答、思考过程（默认折叠）、工具调用卡片。
- 工具卡片显示工具名、参数、状态、耗时、结果摘要；默认折叠（点开查看参数与结果），手动展开的状态按会话记忆。
- 回答结束后有“回答”标签和“复制”按钮；等待首个 token 时显示三点占位。
- 自动滚动只在你靠近底部时生效；往上翻不会强行拉回。
- v3.7 起支持多会话并行：每个会话有独立引擎与历史，切走不会打断后台任务；侧栏会话行会显示运行中状态。同一工作区的文件不做隔离，两个会话改同一文件仍可能互相覆盖。

### 3.4 输入区

- 输入框、附件条、`@`/`/` 候选（键盘输入 `@` 或 `/` 触发；工具栏不再有 `@` 按钮）、分组 chip、审批模式选择器（`#permChip`，盾牌图标 + 文字 + 下拉箭头，点击弹出三项下拉）、上下文占用胶囊（`#ctxPill`，位于模型胶囊左侧）、合并的模型/思考强度胶囊（`#runtimeChip`，点击弹出模型搜索 + 列表 + 思考强度分段浮层）、发送/停止。三个选择器样式统一；次要按钮与 chip 默认为无边框“幽灵态”，悬停才显形。
- 状态栏左侧仅在有动作时显示当前状态与耗时，空闲时为空（状态点与「就绪 · 随时可以开工」均已移除）；右侧为实时遥测：生成中显示 `约 xx.x tok/s · TTFT x.xs · 秒数`，完成后显示均速、token 计数（in/out），开启成本看板时附带预估费用。可点击的“上下文占用”胶囊（≥75% 黄色、≥90% 红色，点击跳转“用量与成本”）已移到模型胶囊左侧，窄窗 ≤760px 隐藏以免挤压；原状态栏中间的“配置只存在这台电脑上”隐私说明也已移除。
- 新会话空态为居中的欢迎组：品牌标识、标题、建议按钮，以及按钮下方的活跃度摘要（一行统计 + 最近 7 日迷你格，点「展开」在欢迎组内展开全年橙色热力图与月份轴，再点「收起」还原；展开时欢迎组随内容重新居中，输入框仍贴底）。原「读代码、改文件、跑测试、看 diff、提交 Git」单行副标题已移除。输入框（含状态栏）与对话态一样贴底，与会话栏“已连接”上方横线所标识的底部区域齐平。迷你格与全年格悬停均显示当天的会话数与 token 数。已移除“会话数 / Token 数”指标切换与“全部分组”筛选；点击全年网格区域进入用量与成本页。
- 左侧栏会话按工作区分组渲染为分组树：分组头（折叠箭头、文件夹图标、计数、悬停 `+` 在该分组新建会话）+ 缩进引导线下的会话列表；当前工作区分组带强调色圆点。会话行右侧显示相对时间，悬停变为 `···` 菜单按钮（右键菜单与双击改名保留）。最左为 52px 图标轨：顶部品牌 Logo，会话 / 自动化 / 扩展与插件 / 深度研究 / 资料库，底部设置（悬停显示名称气泡；点击顶部 Logo 可展开为带文字宽轨，Logo 位置不变）；扩展与插件、自动化也保留 `Ctrl+K` 全局命令面板置顶的“工作台直达”入口。

---

## 4. 会话与工作区分组

### 4.1 新建、切换、重命名

- 点“新会话”、分组头悬停 `+` 或输入 `/new`：每个分组内最多保留 1 条未提问且未改名的空白“新会话”；新建会话仅检查当前所在分组（或所点分组 `+`）是否已有空白会话，有则直接复用/切换，无则在该分组新建，不影响其他分组。
- 单击会话切换；v3.7 起每个会话有独立引擎和历史，切走不会打断正在运行的任务，侧栏会显示运行中标记。同一工作区的文件仍可能互相覆盖，并行改同一文件前先看 diff；需要真正隔离时用右键的“创建隔离工作区”。
- 拖动会话可调整组内顺序；搜索会话时先清空搜索再拖。顺序保存在本机 `session-order.json`，重命名、发消息不会改变位置；新会话仍按“最新在前”置顶。
- 双击会话标题可直接改名；右键 → 重命名也有同样效果。

### 4.2 归档、导出、删除

- 右键 → **归档会话**：归档后不在侧栏显示，不会删除。
- 右键 → **导出 Markdown**：导出到本机会话导出目录，并提示路径。
- 右键 → **删除会话**：不可撤销，会二次确认。
- 按 `Ctrl+K` 打开命令面板 →「会话归档与比较」（或输入 `/compare`）可搜索、恢复、导出、删除已归档会话。

### 4.3 分组 = 工作目录

这是本版本最重要的组织方式：

- 每个分组绑定一个本地工作目录。
- 会话属于某个分组；打开会话时会自动切回该分组的工作目录。
- 切换分组（点击侧栏分组标题、输入框“选择分组”下拉或管理面板“切换”）会切到该分组的工作目录并打开该分组最近一条会话（无会话则在该分组新建空白会话），**不会把当前会话搬走**；要把会话移到别的分组，请右键或点 `···` → **移动到分组…**。生成中请先停止再切换。
- 分组配置保存在本机 `workgroups.json`；首次启动会把当前工作目录登记为默认分组。

**输入框旁“选择分组”下拉：**

- 搜索分组；点击切换。
- 底部“新建分组”：打开管理面板，目录默认当前工作区。
- 底部“选择本地文件夹”：选目录后自动用文件夹名建组并切换。
- 侧栏“分组”标题旁的“管理”也能打开同一个管理面板。
- 图标轨 → 工作区 → 工作区分组 里可以新增、编辑、切换、删除分组。

### 4.4 设置页改工作目录

设置 → 模型与端点 → 默认工作目录会同步到当前分组，避免切分组后又被旧路径拉回去。

### 4.5 会话隔离工作区（git worktree）

同一仓库里并行多个会话时，默认仍共享一个工作目录，两个会话改同一文件会互相覆盖。需要隔离时：

- 右键会话（或 `···` 菜单）→ **创建隔离工作区…**：在仓库同级的 `.w7h-worktrees` 下创建独立 git worktree，并起一条 `w7h/<会话>` 分支；该会话的引擎只在这个目录里读写文件，其它会话不受影响。
- 隔离后的会话行会显示“隔离”标记；右键可 **打开隔离目录** 或 **移除隔离工作区…**。
- 移除时有未提交改动的 git worktree 默认拒绝删除，确认后可强制删除；分支会保留，方便之后手动合并。删除会话前也会先做同样的保护。
- 隔离只改变该会话引擎的工作目录，不做自动合并；完成后到隔离目录提交，再回到主仓库合并。

---

## 5. 输入框完整用法

### 5.1 发送

- 默认 **Enter 发送，Shift+Enter 换行**；可在设置 → 外观与交互里改成 `Ctrl+Enter` 发送。
- 生成中发送键变成停止键。
- 只有附件/上下文、没有文字时也可以发送。

#### 生成中插话（Interrupt & Steer）

- 模型流式输出期间输入框保持可用，直接输入并按 Enter 即可按当前模式发送；输入栏右下角在生成中会多出「插话 / 排队」切换钮（`#steerMode`，状态记在 `localStorage` 的 `win7h.steer.mode`）。生成中按 **`Alt+Enter`** 可临时以相反模式发送（当前「插话」→「排队」，反之亦然），无需先切全局模式。
  - **插话（默认）**：文本流式/思考阶段立即取消当前上游请求，把已经输出的正文作为「已截断的草稿」（`interrupted`）保留进历史，再把你的插话（`is_steer`）追加到同一会话，然后在同一引擎内开启新一轮重新生成。界面会显示「已截断的草稿」徽标与「插话 · 已打断上一条回复」分界线，刷新后仍可回溯。
  - **工具边界软转向（Soft Steer）**：模型正在执行工具（写文件/命令/子代理）时，「插话」默认不强杀正在运行的工具，而是接受为软转向并提示「已收到插话，当前工具完成后立即转向」；当前工具安全收尾后跳过后续尚未开始的工具调用（回填「（因用户中途插话，跳过后续未执行工具）」），随即带着已完成工具的结果与你的插话进入下一轮模型调用，不破坏 `tool_calls`/`tool` 配对。工具卡住太久可直接点「停止」硬中断；绑定接口也接受 `force_interrupt: true` 强制立即取消当前 turn。
  - **排队**：当前轮结束后自动把这条消息作为下一条用户消息发送（仅内存保存，应用退出后不保留；单会话上限 16 条，满时提示「排队消息已达上限」）。输入框上方会出现轻量「排队消息条」（`#steerQueueBar`）：最多展示前 3 条（超出显示「还有 N 条…」），每条带「插话」「删除」按钮，底部提供「清空」。点击「停止」后残留队列保留在暂停态，状态栏提示「已停止（队列中仍有 N 条待发消息，点击可发送或清空）」，队列条额外出现「继续发送」按钮，**不会自动续跑**。
- **停止绝对优先**：点「停止」永远优先于插话与排队（即使本轮正处于插话打断/软转向途中，也会转为用户停止并丢弃尚未消费的插话，不再自动开启新一轮）；停止、错误或插话打断时仍在转圈的工具卡会静态收尾为「已停止」/「已打断」。
- 不做 assistant 前缀续写：发给模型时统一采用「截断草稿 + 插话 + 重新生成」。`SteerInstruction` 只在发往模型前的本地序列化阶段注入，且仅最新一条（尚未被后续完整回复消费的）插话带完整指令，历史插话只保留 `[途中插话] ` 静态标签以保护 Prompt Cache 与多轮语义；连续的 user 消息会合并为一条并保留各自的多模态图片段，不会改写会话正文与导出内容。
- 生成中插话支持 `@` 上下文引用（与普通发送一致，先解析 `contextResolve` 再拼进消息）；暂不支持文件/图片附件——若附件栏有内容会提示「生成中插话暂不支持文件/图片附件，已为你保留在附件栏」并**保留附件**，只清空输入框与已消费的 `@` 引用。正在编辑历史提问时需先取消编辑重发或等本轮结束；等待确认弹窗或计划审批时插话会自动转为排队；插话**不会回滚**已经执行的写文件/命令副作用。
- 竞态保护：插话/排队到达时若本轮刚好自然结束，会自动降级为普通新消息发送（`sent_as_new`，由后端在 `turn_start` 之前保序下发 `steer_sent` 绘制用户气泡），不丢消息、不重复写入，也不会困死在队列里；队列自动消费与并发发送抢跑时同样不会重复发气泡。同一页面重复提交会按幂等键忽略。

### 5.2 附件

三种方式：

1. 点输入框左下角回形针，在菜单里选「图片或文件」或「从本机选图片（读取原路径）」。
2. 把文件直接拖进输入框（有高亮提示）。
3. 截图/复制图片后 `Ctrl+V`。

限制与行为：

- 单文件 ≤ 8 MB；一次最多 8 个；总计 ≤ 16 MB。
- PNG/JPEG/GIF/BMP 会压缩后以多模态图片发送，最多 4 张。
- 「从本机选图片」会记录原图路径：模型只读核对原图，任何修改只写会话附件副本。
- 拖入、粘贴和「图片或文件」只保存会话副本，不涉及原始文件。
- UTF-8 文本 ≤ 256 KB 会作为 `<attachment>` 块直接内联给模型。
- 其他文件保存到本机会话附件目录，消息里给出路径，由模型按权限用工具读取。
- 附件只存在本机，不会自动上传。
- 已发送的图片与工具截图在会话中以轻量芯片显示，点击弹窗按需限边预览（弹窗支持「定位文件」）；对话正文及工具卡中的非图片产出物左键点击可在右侧预览（Markdown 支持源码/渲染切换），右键可选择「打开文件 / 打开方式… / 复制文件路径 / 在资源管理器中打开」（可执行与脚本后缀禁止直接打开，改由资源管理器定位）。

### 5.3 `@` 添加上下文

在输入框输入 `@`，或点输入框旁的 `@` 按钮，会弹出候选：

| 类型 | 选中后发生什么 |
| :--- | :--- |
| 文件 | 后端读取工作区内文件正文；目录给列表；越界路径拒绝 |
| 会话 | 取该会话最近 8 条消息作为上下文 |
| 技能 | 读取技能正文（`SKILL.md`） |
| 资料库 | 读取资料库文档正文 |
| 指令 | 读取自定义命令正文 |

- 可同时添加多个上下文，输入框内会对 `@...` 引用做蓝色胶囊内联高亮（自动排除邮箱如 `user@example.com`），输入框上方同步显示上下文 chip，支持与正文双向同步删除（点 `×` 同步移除正文引用，删净正文引用同步移除 chip）。
- 工作区文件候选采用受控浅层 BFS 扫描（最大深度 4 层、上限 400 条、时间预算 150ms），自动跳过 `.git`、`node_modules`、`dist`、`third_party`、`vendor` 等构建/依赖目录，兼顾深层源码引用与 Win7 机械硬盘性能。
- 联想面板支持 `Enter` / `Tab` 补全、方向键滚动高亮与点击外部收起。
- 文件正文最多 12k 字，总上下文最多 24k 字；超长截断。
- 二进制、超大文件只给提示，不注入正文。
- 上下文会放在本轮消息最前面；用户消息里会显示“含 N 项上下文”。

### 5.4 `/` 调用指令

输入 `/` 会弹出内置命令和自定义命令候选；输入框内位于开头或空白后的独立 `/指令` 会显示紫色胶囊内联高亮（自动排除 `/usr/bin/env` 等路径）：

| 命令 | 作用 |
| :--- | :--- |
| `/help` | 显示命令帮助 |
| `/new` | 新会话 |
| `/settings`、`/model` | 打开模型设置 |
| `/dir`、`/workspace` | 打开工作区设置 |
| `/doctor`、`/diagnostics`、`/selftest` | 自检与诊断 |
| `/update`、`/crash` | 更新/通知页 |
| `/status`、`/usage`、`/cost` | 用量与成本 |
| `/context` | 上下文设置 |
| `/perm` | 权限设置 |
| `/remote`、`/phone` | 远程指挥台 |
| `/browser` | 浏览器自动化 |
| `/theme [描述]`、`/font` | 无参数打开外观设置；带描述时由 AI 生成并保存 JSON 主题（`<DataDir>/themes/*.json`） |
| `/compare` | 并列比较 |
| `/export` | 导出当前会话 Markdown |
| `/resume` | 恢复上次中断任务 |
| `/undo` | 撤销当前会话最近一次文件改动（与工作区页“撤销到此版本”同一套快照） |
| `/compact` | 把早期对话压缩成摘要，释放上下文并立即落盘 |
| `/plan` | 进入/退出只读计划模式（`/plan on` / `/plan off` 显式指定） |
| `/goal <目标>` | 启动“拆解 → 逐步执行 → 整体验证”目标收敛循环；不带参数回看上次结果 |

自定义命令：

- 项目目录：`<工作区>\.harness\commands\<名字>.md`
- 全局目录：`<数据目录>\commands\<名字>.md`
- 支持 frontmatter 的 `name`/`description`；正文里的 `{{args}}` 或 `$ARGUMENTS` 会替换成命令后面的参数。

### 5.5 模型与思考强度

- 输入框右下角的运行时胶囊（模型短名 · 思考强度等级，如「模型 · 自动」「模型 · 高」，不显示“思考”二字）：点击弹出统一浮层，顶部可过滤模型并从端点重新拉取 `/models`（刷新小图标），中部按端点分组列出各端点的模型（组标题标注“当前端点”），底部“思考强度”分段（自动/低/中/高）；选中其他端点的模型会同时切换活动端点，选择会保存到配置，对所有会话生效（不是只影响当前会话），切换后立即重建当前会话引擎。
- 多个模型端点可在设置 → 模型与端点里保存（协议可选 OpenAI Chat Completions / OpenAI Responses / Anthropic Messages / Google Gemini）：每张端点卡显示名称、协议、Base URL、Key 状态与模型数，可测试连接、拉取模型、删除或点选编辑；新增端点支持 Ollama / LM Studio / vLLM / OpenCode Go / Anthropic Claude / Google Gemini 预设，并可直接填写 Key 与默认模型。
- “思考”下拉：自动/低/中/高；端点不支持时会自动降级并提示。
- 切换模型/强度会重建当前会话引擎；生成中不允许切换。

### 5.6 审批模式选择器

输入框旁的审批模式选择器与分组、模型选择器统一为「盾牌图标 + 当前模式文字 + 下拉箭头」胶囊；点击向上弹出下拉（与分组下拉同款浮层），列出「每次确认 / 自动执行 / 只读计划」三项并高亮当前项，选中即切换，不再点击循环。浮层底部可直接进入「权限与审批设置」，右键胶囊同样打开完整权限设置。

### 5.7 语音输入

点输入框左下角的麦克风按钮开始录音，再点一次停止并转写；最长 2 分钟。转写文字会插入光标处，确认后再发送。

- 语音能力由插件提供：在「扩展与插件 → 已装插件」安装并启用一个语音插件，再在「服务引擎」里设为默认引擎。
- 本地插件（如 Vosk）离线可用，但需要随包分发几十 MB 的模型；云端插件需要自己填 API Key，Key 加密保存在本机。
- 音频只交给你选择的插件，临时文件在转写后立即删除，程序不会保存录音。
- 没有安装语音插件时，麦克风按钮会引导你到扩展页。

---

## 6. 模型与生成设置

设置 → 模型与端点：

> 设置页已改为自动保存：文本输入约 1–1.2 秒防抖，失焦、切换设置页或离开设置页时立即落盘；保存成功后不会重建整个表单。清除 Key、启用远程/离线、沙箱切到 `low`、禁用 GPU 等敏感项会先弹确认。`Ctrl+S` 可立即触发保存。

- **提供方**：切换预设/自定义接入。
- **接入协议**：OpenAI Chat Completions（默认，`/chat/completions`）、OpenAI Responses API（`/responses`）、Anthropic Messages（`/v1/messages`，`x-api-key`）或 Google Gemini（`/v1beta/models/{模型}:streamGenerateContent`，`x-goog-api-key`）；按端点实际提供的 API 协议选择。
- **API Key**：留空保持，填写覆盖，勾选清除。
- **Base URL**：按协议自动拼接端点路径；OpenAI 兼容地址会自动规范化 `/v1`，Anthropic/Gemini 可直接填官网地址或对应 API 根路径。
- **模型 ID**：手输或从 `/models` 选择；可过滤。
- **默认工作目录**：新会话/Agent 默认目录；会同步当前分组。

设置 → 模式与偏好：

- **创造力（温度）**：0 最稳定，1+ 更发散。
- **思考强度**：自动/低/中/高；与输入框运行胶囊联动，这里是默认值。
- **用户全局指令**：追加到系统提示的长期要求（例如“回答用中文，先给结论”）。
- **运行模式**：对话 / 工程 / 深度 / 计划四张预设卡片，一键套用回复长度、工具档位与轮次；计划模式同时切换审批模式。改动任一参数会自动归为「自定义」。
- **自定义参数**：单次回复长度、记忆窗口（上下文）、工具定义 profile、提示缓存、工具调用轮数上限。
  - 单次回复长度：选「自动」时按所选模型自动决定（默认软顶 `32,768` token；手动选择则优先按手选值）。
  - 记忆窗口：选「自动」时优先读 `/models` 元数据，否则按模型系列或本地端点自动适配（默认 128K 兜底）。
  - 工具定义 profile：`auto` / `core` / `full` / `plan`；`auto` 会在窗口小于 64K 时自动切换为精简 `core`。
  - 提示缓存：`auto` / `off` / `anthropic cache_control`。
  - 工具调用轮数上限：0 表示自动（默认最多 40 轮，撞顶后会保留进度并暂停，发「继续」可接着做）。

### 6.1 跨会话记忆（用户级 / 项目级）

- **两种作用域**：项目级记忆保存在当前工作区的 `.harness/memory.md`，只在该工作区的会话里共享；用户级记忆保存在本机数据目录（标准模式 `%LOCALAPPDATA%\Win7Harness\user-memory.md`，便携模式在 `data\user-memory.md`），跨全部会话与工作区共享，适合回答偏好、长期约定和跨项目事实。
- **自动注入与动态召回**：每次请求会把最近若干条用户级与项目级记忆摘要放进系统提示（小窗口/低内存模式会自动收紧）；同时按当前用户问题的关键词从旧记忆中召回最多 4 条相关条目，追加在动态提示尾部（不破坏稳定前缀缓存、不额外调用模型）。记忆是模型笔记，可能过时，与代码/命令结果冲突时以现状为准。
- **自动沉淀（默认关闭）**：在「设置 → 跨会话记忆」可打开“每轮对话结束后静默 15 秒自动沉淀”。开启后，每轮最终回答结束 15 秒内没有新消息时，会额外调用一次模型从最近对话摘录中提取候选（开启“轻任务模型路由”时优先用快速模型）；重复/高相似候选跳过，同作用域更完整的包含候选合并更新，过时/冲突条目按模型返回的 `replace_id` 更新或迁移作用域；消耗的 token 计入当前会话用量，子代理不触发。仍可能误记，请定期核对。
- **模型工具**：`memory_save` 默认写项目级，传 `scope=user` 写用户级；`memory_search` / `memory_list` 默认查全部（`scope=all`），也可限定 `user` / `project`。写入需要经过确认；单条建议不超过 400 字，疑似密钥/口令/令牌的内容会被拒绝保存。
- **可视化管理**：设置 → 跨会话记忆（或输入 `/memory`）可按作用域查看、添加、编辑、删除、清空记忆，并显示用户级/项目级文件位置；清空/删除不可撤销。每个作用域最多保留 500 条，超出自动丢弃最旧条目。
- **快捷命令**：`/remember <内容>` 直接写入一条用户级记忆（例如 `/remember 回答先给结论，代码用中文注释`）；重复内容不会重复写入。
- **隐私边界**：用户级记忆会跨工作区进入后续会话提示词，且是明文文件、不加密。不要把密钥、客户敏感信息或只属于单个项目的内容写入用户级记忆；项目级记忆随仓库保存，公开仓库前请检查 `.harness/memory.md`。

---

## 7. 权限、安全与确认

设置 → 权限与执行：

### 7.1 审批模式

| 模式 | 行为 |
| :--- | :--- |
| **每次确认** | 写操作、危险命令逐次弹确认 |
| **自动执行** | 低风险自动放行；删除、复制、解释器等高危操作仍逐次确认 |
| **只读计划** | 只读工具可用，写操作被拒绝；桌面控制工具（`desktop_*`）全部拒绝 |

桌面控制工具（`desktop_*`，见 §9.8）按动作区分读写：`desktop_screenshot`、`desktop_uia` 的 `tree`/`get`、`desktop_clipboard` 的 `get` 视为只读观察；鼠标动作、窗口修改、控件动作与写剪贴板按写类操作走确认策略。

### 7.2 子进程沙箱

- `restricted`（推荐）：去掉最高权限令牌。
- `low`：Low IL，只读，不能写普通工作区。
- `off`：兼容旧行为。

### 7.3 权限规则

每行一条，例如：

```text
allow:run_command:go *
deny:run_command:rm -rf *
ask:write_file:*.env
```

支持 `allow` / `deny` / `ask`，工具名和目标用 `:` 分隔。

### 7.4 额外可写目录

默认只能写工作区；确需写工作区外目录时，在这里逐行添加。

### 7.5 确认框怎么点

- **允许一次**：只放行这次调用。
- **本会话允许此工具**：本会话内同名工具不再问。
- **始终允许此工具**：写入配置，长期生效（按钮需要二次确认）。
- **拒绝**：模型会收到“被拒绝”，不会假装成功。
- **差异审阅**：修改文件时可按 hunk 勾选，允许全部或只应用选中片段。

### 7.6 文件快照

- 写入、修改、删除文件前程序会自动保存快照；在 图标轨 → 工作区 → 文件修改快照 中可按记录“撤销到此版本”，列表默认只显示最近 3 条，点「显示全部」展开、再点「收起」还原。删除/覆盖前仍建议先看 diff。
- 快照不是备份系统；重要文件请自己用 Git 或版本库管理。

---

## 8. 自动化：定时任务、目录守护、后台任务

侧栏 → 自动化。

### 8.1 定时任务

**添加：**

1. 填写“排期”，例如：
   - `30s` / `5m` / `2h` / `1d`
   - `daily 09:30`
   - `weekly mon 09:00`
   - `每天 09:30`
2. 填写提示词，例如“运行 go test，修复失败并汇报”。
3. 点“添加定时任务”。

**规则：**

- 最小间隔 30 秒。
- 到点用独立引擎在后台跑，不打断当前会话。
- 错过多个窗口只补跑一次，并在提示词里注明漏跑次数。
- 同时只跑一个后台任务；用户正在生成时会让路。
- 任务需要程序保持运行（可最小化到托盘）。
- 无人值守时遇到需要人工确认的高危操作会**直接拒绝并记录**；要放行可把权限模式切到“自动执行”。

**操作：**

- **运行**：立即执行一次，不改变原排期。
- **停用/启用**：暂停或恢复。
- **删除**：删除任务。
- **最近运行**：查看状态、耗时、token；点“查看”支持 Markdown 排版渲染、切换原文、一键复制 Markdown/纯文本及导出 Markdown 报告。
- **排期助手与模板**：提供可视化排期选择（每周/每天/间隔）及「填入 OA 周报模板」「填入 Bug 统计模板」；支持指定工作区内的 **报告自动保存目录**（如 `reports`），无人值守时仅对授权目录放行 `.md`/`.csv`/`.txt` 报告落盘。顶部提供「内网浏览器状态」快捷栏，可一键打开内网登录窗口。

### 8.2 目录守护

1. 选择要守护的目录。
2. 可选文件过滤：`*.go, src/**`（逗号/空格/换行分隔；空表示全部）。
3. 填写提示词，例如“目录变化后运行相关测试并汇报”。
4. 点“添加守护规则”。

行为：轮询发现变化后等待静默窗口，把新增/修改/删除清单注入提示词再执行；默认防抖 3 秒、两次触发最小间隔 30 秒。失败/停用状态在列表中可见。

### 8.3 后台任务与任务队列

- **后台任务**：由工具启动的后台命令，显示状态、开始时间、备注；可“终止”。
- **任务队列**：用于排队任务；普通定时任务直接由独立引擎执行，不占队列。可移除/清空。

---

## 9. 扩展与插件：技能、子代理、MCP

入口：左侧图标轨「扩展与插件」以 Sheet 打开该页（或 `Ctrl+K` → 工作台直达 →「扩展与插件」）；点遮罩 / Esc / 页头「关闭」收起。按 4 段 Tab 组织（非激活面板不渲染绘制，但数据全部保留）：

### 9.1 助理（内置技能）

11 个内置技能默认启用、无需安装，可在「扩展与插件」页随时启用/禁用（持久化到 `disabled_skills`）：

`bug-repro`、`context-recovery`、`go-fix-loop`、`incident-triage`、`release-check`、`repo-onboarding`、`review-diff`、`safe-refactor`、`win7-compat`、`word-authoring`、`visio-diagramming`。

点“开始”会新建会话并预填角色提示词；补充具体任务后发送。

### 9.2 专家（自定义技能）

项目技能：`<工作区>\.harness\skills\<名字>\SKILL.md`（或 `<名字>.md`）  
全局技能：`<数据目录>\skills\...`

格式：

```markdown
---
name: my-skill
description: 一句话说明
when: 什么时候用
category: 分类
tags: 标签
---

正文：步骤、检查清单、约束。
```

- 「扩展与插件」页的技能表支持为任意技能（含内置、全局与项目技能）切换“启用 / 禁用”，下轮对话立即生效；项目技能可“复制到全局”，全局技能可“复制到项目”（同名不覆盖）。
- 技能表点“开始”只是预填提示词；模型会按技能清单用 `skill_use` 加载正文。

### 9.3 子代理

项目目录：`<工作区>\.harness\agents\*.md`

格式：

```markdown
---
name: reviewer
description: 只读代码审查，输出问题清单
tools: read_file, code_search, run_command
model: fast
rounds: 8
---

你是一名严格的代码审查者……
```

- 工具留空表示继承父级全部工具；`model: fast` 可选快速模型。
- 「扩展与插件」页可“新建子代理”“删除子代理”；点“开始”预填角色提示词。
- 子代理在独立上下文里跑，主对话只收到结构化结论；会写文件的子代理受同一权限策略约束。

### 9.4 MCP 连接器

- 「扩展与插件」页可安装文件系统、fetch、Git、SQLite、GitHub、memory、time 等模板，或接入远程 MCP URL。
- 多个启用服务在启动/重连时并行握手（总耗时取决于最慢的一个）；同一服务的多个工具调用可并发在途。单次调用超时或用户点停止只取消该请求（向服务端发送 `notifications/cancelled`），不会杀掉被其他会话共享的 MCP 进程。
- MCP 以当前用户运行，属于任意代码执行；只连可信服务，不要把 MCP 当沙箱。

### 9.5 语言服务器（`lsp` 工具）

模型可调用 `lsp` 工具做 IDE 级诊断、定义跳转、引用查找与悬停提示；需要本机已安装对应语言服务器，并在 `PATH` 中可找到：

| 语言 | 服务器命令 | 说明 |
| :--- | :--- | :--- |
| Go | `gopls` | Win7 上须使用 ≤ 0.15.3（Go 1.20 构建）；更高版本无法在 Win7 启动 |
| Python | `pylsp`（或 `python -m pylsp`） | 支持 `.py`/`.pyi`；需自备 Python 与 python-lsp-server |
| TypeScript/JavaScript | `typescript-language-server --stdio` | 覆盖 `.ts/.tsx/.mts/.cts/.js/.jsx/.mjs/.cjs`；需自备 Node.js |
| Rust | `rust-analyzer` | — |
| C/C++ | `clangd` | 项目根优先识别 `compile_commands.json` / `CMakeLists.txt` |
| Java | `jdtls` | 项目根识别 `pom.xml` / `build.gradle` / `settings.gradle` |
| Lua | `lua-language-server` | — |
| YAML | `yaml-language-server --stdio` | 需自备 Node.js |
| Shell | `bash-language-server start` | 需自备 Node.js |
| PHP | `intelephense --stdio` | 需自备 Node.js |
| Ruby | `solargraph stdio` | — |
| Zig | `zls` | — |

- 动作：`diagnostics`、`definition`、`references`、`hover`（后三者需提供 `line`，`column` 可选，1-based）。
- 语言服务器以当前用户凭据运行，受会话沙箱（`restricted`/`low`）与进程限额约束；没装对应服务器时返回安装提示，可先用 `diagnostics` 工具（Go 走 `go vet`、Rust 走 `cargo check`）做编译诊断。

### 9.6 读图与 OCR（`read_image`）

- 模型用 `read_image` 读取工作区内图片（png/jpg/jpeg/gif/bmp/webp），默认压缩到长边 1568 像素后以多模态图片交给模型；`detail` 可选 `low`/`high`，`max_side` 可调压缩边长，`save_compressed` 可另存压缩结果。
- 可选 OCR：传 `ocr: true` 调用本机 tesseract 识别文字（`ocr_lang` 默认 `chi_sim+eng`，可写如 `chi_sim+eng` 的组合）。tesseract 不随程序分发，需自行安装（`PATH` 或 `C:\Program Files\Tesseract-OCR` 等常见目录）；未安装时返回安装提示，图片仍可直接交给视觉模型阅读。
- 「设置 → 诊断与关于 → 运行自检」的结果下方会显示本机 OCR 引擎是否可用。

### 9.7 联网搜索（`web_search`）与可选搜索 API

- 默认无需 API Key。使用公开搜索页时，含汉字的查询会先发送给搜狗，失败、无结果或明显偏题时再依次尝试 DuckDuckGo HTML、DuckDuckGo Lite 和 Bing。其他查询从 DuckDuckGo HTML 开始。搜索词会发送给实际尝试的来源，请勿输入机密信息。
- 各来源依次尝试，每个公开入口最多 4 秒，每个 API 最多 6 秒，单次搜索共用 20 秒预算。短中文主题按标题和摘要做初步匹配，可能漏掉只用别名的结果。所有入口失败时，工具会列出各自的原因。
- 搜索只返回线索。搜狗结果如有页面标注日期，查询含“最新”“近期”或“近况”时按日期从新到旧排列。日期和内容仍需用 `web_fetch` 核对原文。若抓到搜狗静态跳转页，工具会提示可识别的目标链接，不执行脚本。
- 精简工具模式下，可在同一轮分别调用 `tool_load` 加载 `web_search` 和 `web_fetch`，下一轮再使用。也可用 `tool_search` 输入“web 搜索 网页”等多个词，命中词数较多的工具排在前面。
- 可选 API（只从环境变量读取，不写入配置或日志）：
  - Serper：设置 `WIN7HARNESS_SERPER_API_KEY`（或 `SERPER_API_KEY`）。
  - SearXNG：设置 `WIN7HARNESS_SEARXNG_URL`（或 `SEARXNG_URL`），如 `http://127.0.0.1:8080`；实例需允许 `format=json`。
  - `WIN7HARNESS_SEARCH_PROVIDER=serper|searxng|html` 可强制来源（`html` 关闭 API）。
- 配置了 API 时优先走 API，失败或为空自动回退公开 HTML 结果页；离线/纯内网模式下 `web_search` 整体禁用。
- 如果多个搜索来源都提示“指向内网地址，已拒绝”，且地址集中在 `198.18.x.x` 或 `198.19.x.x`，请检查 DNS 或代理的虚拟地址（Fake IP）设置。项目会拦截这段保留地址，改写关键词通常无效。请让网络管理员确认搜索和原文域名能否解析到真实公网地址。

### 9.8 桌面控制（Computer Use 闭环）

模型可操作本机原生界面（安装器、对话框、记事本、桌面软件），按「看屏幕 → 操作 → 验证」闭环执行：

- `desktop_screenshot`：截取主屏、虚拟屏幕（`all_monitors=true`）、屏幕区域（`x/y/width/height`）或指定窗口（`window`），默认压到最长边 1568 像素（`max_side` 可调，最大 2560；超过 1.5 MB 自动转 JPEG）后以多模态图片交给模型。结果附带截取区域的屏幕坐标、原始/发送尺寸与坐标换算比例、光标位置和前台窗口；`wait_ms` 可先等界面稳定再截。被其它窗口遮挡时截到的是屏幕上可见内容（先用 `desktop_window activate` 置前）；最小化窗口不能截。
- `desktop_uia`：通过系统 UI Automation（Win7 自带 `uiautomationcore.dll`）读取控件树并按控件操作。`action=tree` 列控件树（默认深度 4、最多 100 节点，跳过离屏节点；`depth`/`max_nodes`/`include_offscreen` 可调）；`action=get` 查看单个控件属性、值和可用模式；动作支持 `invoke`（按钮/链接/菜单项）、`set_value`（输入框，配 `text`）、`toggle`（勾选框）、`select`（列表项/标签页/单选项）、`expand`/`collapse`（树/菜单/下拉）与 `focus`。定位可用 `path`（来自 tree 输出，如 `0.1.2` 或 `root`）、`name`/`automation_id`/`control_type` 精确匹配，或 `focused=true` 取当前焦点控件。优先用 UIA，控件不支持时再退回鼠标/键盘。
- `desktop_mouse`：`action` 支持 `move`/`click`/`right_click`/`middle_click`/`double_click`/`drag`/`down`/`up`/`scroll`。不传 `window` 时 `x/y` 是屏幕绝对坐标（与截图返回一致）；传 `window` 时先把窗口置前，`x/y` 相对窗口外框左上角（省略坐标的点击/滚轮落在窗口中心）。`drag` 需 `x,y,to_x,to_y`；`scroll` 的 `dy/dx` 为滚轮刻度（正数向上/向右）。
- `desktop_window`：`activate`（置前并恢复最小化）/`minimize`/`maximize`/`restore`/`close`（发送 `WM_CLOSE` 礼貌关闭，可能弹保存确认）/`move`（按 `x/y/width/height` 移动或调整大小，省略项保持原值）。`window` 为 hwnd 或标题子串，省略则用当前前台窗口。
- `desktop_clipboard`：`action=get` 读取剪贴板文本；`action=set` 写入 `text`（覆盖剪贴板文本，需要授权；只支持文本，不保留图片/文件列表）。`window_list` 与 `send_keys` 继续用于窗口枚举与键盘输入。
- 每次操作后模型会用 `desktop_screenshot` 或 `desktop_uia` 复看验证。屏幕画面、控件树与剪贴板文字来自其它程序，会作为不可信外部资料注入（`desktop_uia`/`desktop_clipboard` 标记 `external`），也会发送给模型服务，涉及密码等敏感内容时不要截图或读取剪贴板。
- 边界：只能操作当前用户的交互桌面，UAC 提权窗口在安全桌面无法驱动；截图基于 GDI 屏幕可见内容（硬件叠加层/受保护内容可能空白）；UIA 只覆盖常用属性与模式，不解析复杂文档正文或虚拟化列表全部项；Win7 真机复验见发布门禁。

---

## 10. 资料库

入口：左侧图标轨「资料库」或 `Ctrl+K` →「资料库」，以 Sheet 打开资料库页；资料库的文档管理、导入与搜索都在这里，设置导航不再重复。

### 10.1 导入

- 点“导入文档”，选择多个文件；或把文件拖到输入框（不会自动进资料库，需在资料库页导入）。
- 支持 UTF-8 / GBK 纯文本、Markdown、代码文件，以及 `.xlsx`（最多前 5 个工作表）、`.xls`（BIFF8，旧版 Excel）、`.docx`（Word 正文与表格）、`.doc`（Word 97-2003 正文纯文本）、`.pptx`（幻灯片文本）、`.vsdx`（Visio 页面节点与连接关系）与 `.pdf`（文本层；支持空口令加密 PDF 的 RC4/AES 解密；带打开密码的 PDF 在资料库不解析，可用 `read_file` 的 `password` 参数读取；扫描件需 OCR）；旧版 `.vsd`、Word 6.0/95 与加密 `.doc` 仍需本机 Word/Visio 工具处理。
- 统计工具 `datatable` 支持 CSV / TSV / JSON / JSONL / `.xlsx` / `.xls`（自动识别 GBK 编码 CSV 与多工作表 `sheet` 参数）。
- 四件套高标准办公工具（纯 Go 零依赖主写 + 本机 MS Office / WPS 轻量后处理联动，配套 `word-authoring` / `excel-authoring` / `ppt-authoring` / `visio-diagramming` 内置技能）：
  - `word_doc`：支持 4 套主题（含 GB/T 9704 公文红头）、独立封面、自动目录、页眉页脚页码、行内富文本/Callout、横竖页混排与合并表格、本地插图、纯 Go XML Run 归并模板填充；纯 Go 可读取旧版 `.doc` 正文文本；装有 Word/WPS 时可刷新目录域、读写旧版 `.doc` 与导出 PDF。
  - `excel_sheet`：支持多工作表、动态公式与强类型数字、3 套商务配色、CJK 自适应列宽、冻结筛选、条件格式、原生图表、模板填充，以及 >5,000 行低内存流式写入（32 位 Win7 安全）；装有 Excel/WPS 时可重算公式缓存并导出 PDF。
  - `ppt_deck`：支持 16:9 5 套主题与 11 种专业版式（封面/章节/要点/双栏/KPI 卡片/原生表格/原生图表/时间轴/矩阵/图文/致谢）、演讲者备注、CJK 密度溢出质检与模板填充；装有 PowerPoint/WPS 时可导出 PDF 与逐页 PNG 供 `read_image` 视觉复核。
  - `visio_draw`：支持 10 类标准矢量图元、1D 正交曼哈顿连接线、跨部门泳道与分层架构布局、多页图纸，并同步生成纯 Go `.svg` 预览；装有 Visio 时可导出高清 PNG/PDF 与读写旧版 `.vsd`。
  - 注意不要将沙箱模式设为 `low`（Low IL 下禁止写入 Office 文件及调用 COM 自动化）。
- 单文件 ≤ 4 MB；一次最多 20 个/24 MB；最多 200 个文档。
- 按内容 SHA256 去重，重复内容不会重复入库。
- 导入后显示名称、大小、字数、导入时间和预览。

### 10.2 搜索、查看、删除

- 名称过滤即时搜索；点“全文搜索”在正文中查找并显示片段。
- “查看”打开全文；“删除”移除索引和本机文件；“打开目录”打开资料库根目录。

### 10.3 `@资料库` 引用

- 输入 `@` → 资料库 → 选文档；或在正文里输入 `@资料库:文档名`。
- 注入正文最多 12k 字；总上下文仍受 24k 字限制。
- 资料库只存本机，不会上传。

---

## 11. 深度研究与报告

入口：

- 空会话的“深度研究”按钮；
- 设置 → 深度研究 → “新建研究”；
- 命令面板 → 深度研究。

### 11.1 开始研究

1. 填写研究问题（可具体到时间、版本、对比对象）。
2. 选择深度与信息来源（自动 / 公网搜索 / 仅内网 / 仅本地工作区与资料库）：
   - 快速：至少 3 次搜索，约 5–8 分钟。
   - 标准：至少 6 次搜索，约 10–15 分钟。
   - 深入：至少 10 次搜索，约 20–25 分钟。
3. 点“开始研究”。

研究使用**独立引擎**在后台跑，不打断当前会话；同一时间只允许一个研究。研究过程只读，需要确认的写操作会被拒绝。

### 11.2 报告

- 完成后进入“研究进行中/空闲”列表；状态为“完成/部分完成/失败/超时”。
- “查看”打开 Markdown 报告（摘要、关键发现、证据、分歧、结论、参考来源）。
- “导出”生成无外链独立 HTML，自动打开所在目录。
- “删除”移除报告和文件。
- 报告保存在本机 `research/reports`；重要结论请按引用人工复核。

---

## 12. 任务看板

顶栏任务按钮（未完成 todo 数显示为角标）。

- 打开右侧看板，显示 `todo_write` 清单、完成进度、当前阶段、在跑子任务数、目标收敛结论。
- 生成期间每 1.5 秒刷新；`tool_end` / `turn_end` 额外刷新。
- 非对话视图自动隐藏按钮并关闭面板；Esc 或点面板外关闭。
- 只反映主引擎；后台定时任务/深度研究在各自页面查看结果。

---

## 13. 通知、更新、诊断与自检

### 13.1 通知铃铛

- 未读角标：启动恢复提示、配置错误、异常报告、后台任务失败、发现新版本。
- 点开可看摘要；点“打开通知页”进入完整列表。
- 已读状态只存本机。

### 13.2 更新

设置 → 诊断与关于 → 更新卡片（更新源等选项也在同一页）：

- 更新源：GitHub Releases / 签名清单；两者对 GitHub 地址均默认走多线镜像站（github.tbap.top / gh.dpik.top / github-proxy.memory-echoes.cn / gh-proxy.com 依次尝试）、GitHub 直连兜底（清单、SHA256SUMS、更新包都适用），签名与 SHA256 校验不变。纯内网/离线模式可跳过联网检查，并直接点“导入本地更新包”选择 `.exe` 或 `.zip` 离线升级。
- 检查更新、自动下载、安装并重启。
- 程序目录不可写时，会提示改用新版安装包。
- 更新包会校验 SHA256/签名；失败时替换脚本会回滚。

### 13.3 异常报告与诊断包

- 崩溃时在 `crash/` 写文本报告和 `.dmp`。
- 设置 → 网络与通知 → 异常报告：可导出诊断包（zip），勾选是否包含 minidump（默认勾选，可取消）。
- zip 包含：脱敏配置、日志、自检结果、最近崩溃报告、可选 dump；**不会自动上传**。
- 需要报 Issue 时，把 zip 拖进对话/Issue 即可。

### 13.4 自检

设置 → 诊断与关于 → 运行自检：跑 89 项离线检查（沙箱、工具、权限、索引、后台任务、远程台、更新校验、浏览器核心），不调用模型；无 Chromium 109 时浏览器核心用例自动跳过。

命令行自检见[第 18 节](#18-命令行模式)。

---

## 14. 扩展、远程指挥台、并列比较、会话归档

### 14.1 扩展

入口：左侧图标轨「扩展与插件」Sheet，或 `Ctrl+K` →「扩展与插件」；按 4 段 Tab 组织（非激活面板不渲染绘制，但数据全部保留）：

- **插件市场**：签名索引、搜索与安装/更新。
- **已装插件**：本地 ZIP 预览安装、启用/禁用、回滚、卸载。
- **技能与子代理**：列出内置/项目/全局技能（可开始、互相复制、启停）与 `.harness/agents` 定义（可新建、开始、删除）。
- **MCP 与设备**：安装模板、远程 MCP、重连、连接状态与错误；远程指挥台已配对设备及过期状态。

### 14.2 远程指挥台

设置 → 远程指挥台：

1. 设置端口（默认 8765）、访问范围（仅本机/局域网）、是否 HTTPS；启用后自动开始监听。
2. 启动后显示配对码、配对链接、二维码。
3. 手机与电脑需在同一局域网；默认高危操作仍回到电脑确认；手机审批与电脑确认双向竞速，任一方先答复或超时都会取消另一端的待审批。
4. 远程端能查看会话详情、实时输出/工具调用、查看计划/审批、发指令、停止任务；底部可选目标会话，在会话列表点开某会话后发送即投递到该会话（会同步切换电脑端活动会话，但不打断后台运行中的会话）；目标会话运行中时发送区会多出「插话 / 排队」选择（默认插话）：插话走工具边界软转向，等待确认或正在中断时自动转为排队，排队消息在本轮结束后发送，结果会以通知回告手机端；设置变更会热同步到手机端，事件断线后按 `epoch` 游标自动续传（电脑重启后清零重传）；不能直接改配置或调工具。
5. 手机端界面跟随桌面主题（浅色/深色/高对比）与 `Accept-Language` 中英文，页头显示应用真实 logo。
6. 不用时停止；手机丢失立即吊销设备（同步作废内存 token）/关远程。

### 14.3 并列比较

并列比较与归档管理不在设置导航中（设置导航当前为 9 页）；入口为 `Ctrl+K` 命令面板「会话归档与比较」或 `/compare`。

### 14.4 会话归档

已归档会话不在侧栏展示；可在 `Ctrl+K` →「会话归档与比较」或 `/compare` 页面搜索、恢复、导出或删除，归档数据仍保存在本机。

### 14.5 浏览器自动化（内网网页抓取与周报统计）

设置 → 浏览器自动化（或输入 `/browser`）：

1. **开启与白名单**：勾选“启用浏览器自动化”，把需要访问的内网域名或网段加入白名单（如 `oa.corp.local`、`*.dev.local`、`10.20.*`），修改后自动保存。未配置白名单时禁止访问任何网页。若内网系统使用自签或私有 HTTPS 证书，可勾选“允许白名单内网忽略 HTTPS 证书错误”。
2. **手动登录态持久化**：点击“打开浏览器登录内网”，在弹出窗口完成账号密码、SSO 或验证码登录后直接关闭窗口，Cookie 与登录态会保存在 `%LOCALAPPDATA%\Win7Harness\browser-profile`，与主界面完全隔离。登录窗口右下角提供浮动导航栏（后退/刷新/网址栏/白名单快捷切换），可一次连续登录多个内网系统。
3. **试抓页面结构 & 同源 iframe / 分体表格**：在配置页粘贴 OA 列表页网址点 **试抓页面结构**，无需消耗模型 Token 即可查看登录态是否有效、`iframe` 数量、识别到的表格行数与翻页控件。`browser_observe` 会自动穿透同源 `iframe`、合并固定表头分体表格并优先保留翻页/筛选控件；检测到登录态失效时会自动提醒重新登录。
4. **表格导出与精确统计**：遇到多页 OA 列表时，模型可调用 `browser_export_table` 将表格导出（或翻页 `append=true` 续写）为工作区内 CSV，再配合 `datatable` 工具精确分组计数与求和，避免长列表统计漏行。
5. **只读与交互双模式**：默认“只读抓取”允许浏览、筛选、翻页及关闭纯提示弹窗，硬拦截提交/删除/审批控件与 `PUT`/`DELETE`/`PATCH` 请求；切到“交互模式”后写入/提交动作需弹窗确认（无人值守定时任务仍拒绝写提交）。
6. **定时周报**：在对话测试通过后，到左侧 **自动化** 使用「填入 OA 周报模板」或新建定时任务（如 `weekly fri 17:30` / `每周五 17:30`），即可后台定时抓取并汇总生成本地周报。
7. **M2 浏览器核心能力（仅 Chromium 109）**：支持隔离 BrowserContext（Cookie/cache/localStorage/默认权限互不影响）、跨域 iframe/OOPIF、元素句柄失效重试和 closed shadow root 定位。需要这些能力时使用 `browser.engine=chromium109`；显式定位 closed shadow 使用 `closed=` 前缀（如 `closed=#submit`），WebView2 调用 Context/OOPIF 或 `closed=` 会返回 `unsupported_capability`，不会静默降级；普通选择器零命中仍按正常无匹配/等待语义处理。`browser_observe` 对 iframe 的自动穿透仍以同源为主，跨域场景需使用 M2 的 frame/OOPIF 能力。Win7 真机结果待发布门禁复验。

8. **M3 上传、下载、PDF 与截图（Go core API，仅 Chromium 109）**：M3 不新增面向模型的 `browser_*` 工具，新增能力通过 `internal/browser/core` 的可选 Page 扩展与 `internal/browser/page` 实现（`FileUploader`、`DownloadPage`、`PDFPrinter`；截图直接扩展现有 `Page.Screenshot`）。需要这些能力时使用 `browser.engine=chromium109`（x64），并把 `browser.mode` 切到 `interactive`；`readonly`（默认）会拒绝上传读取、下载/PDF/截图落盘。未声明 M3 能力的引擎（如 WebView2）调用增强接口返回 `unsupported_capability`，不会静默降级；但默认当前视口失败截图（`Screenshot(ctx, {Format:"png"})`）仍按 `SPEC-027` 可用。

9. **M4 网络观测、Mock、Auth 与 SW/离线限速（Chromium 109，新增 `browser_har` / `browser_network`）**：新增两个模型工具（浏览器工具总数 7→9，旧 7 个参数与行为不变），均通过 `browser.engine=chromium109` 提供；WebView2/未声明引擎调用返回 `unsupported_capability`（fail closed）。`browser_har` 用于显式录制当前页网络请求并生成 HAR 1.2：`action=start`（默认采集响应体、单条 1 MiB 截断）→ 操作页面 → `action=stop`（返回 entries 统计）→ `action=export`（必须传白名单内相对 `path`，如 `har/oa.har`，导出前校验 HAR 1.2 且已在生成时脱敏 Authorization/Cookie/Set-Cookie/token/secret 等敏感字段）或 `action=list`（分页查询已停止录制日志，`limit` 默认 100 最大 500、`offset` 默认 0）。`browser_network` 控制当前 Context 网络行为：`route_add` 注册 Fetch 规则（`pattern` 对完整 URL glob 匹配，`**` 跨 `/`、`*` 段内，建议写 `**/api/**` 或完整 URL；`route_action=allow|block|fulfill|continue`，`fulfill` 用 `response_code/body/headers/content_type/delay_ms`，`continue` 用 `rewrite_url/rewrite_method/rewrite_headers/rewrite_post_data`，相对 `rewrite_url` 按原请求 URL 解析）、`route_clear`、`mock`、`auth`（HTTP Basic 凭据，仅内存持有不落盘，同一 realm 最多自动应答 3 次后放行 401，`clear=true` 注销）、`offline`（默认 true；false 恢复 neutral）、`throttle`（`preset=slow-3g|fast-3g|neutral` 或 `latency_ms/download_bps/upload_bps`）、`sw_bypass`（默认 true 绕过 SW；false 恢复）、`sw_unregister`（`scope_url`/`origin`，缺省取当前页 origin）。**只读决策**：`readonly`（默认）下允许被动录制/HAR 导出、`allow`/`block` 规则与恢复 neutral/bypass=false/clear；`fulfill`/Mock、请求改写、`auth`、`sw_bypass=true`、`sw_unregister`、`offline`、限速均返回 `read_only` 并写审计。审批：`browser_har` 仅 `export` 需审批，`browser_network` 所有 action 需审批；凭据与敏感字段不写入日志/审计。**调用示例**：`browser_har {"action":"start"}` → 操作页面 → `browser_har {"action":"stop"}` → `browser_har {"action":"export","path":"har/oa.har"}`；`browser_network {"action":"mock","pattern":"**/api/data","response_code":200,"body":"{\"ok\":true}"}`、`browser_network {"action":"auth","username":"user","password":"pass"}`、`browser_network {"action":"offline"}`（`{"action":"offline","offline":false}` 恢复）。限制：HAR 作用域为单 page、默认最多 5000 条、二进制响应体 base64、不做 HAR 保留期清理（归 M6）；规则/凭据/仿真状态挂在当前 Context 会话内，重启失效；SW 与离线/限速时序敏感，建议独立隔离 Context 测试并在结束恢复 neutral。Win7 真机与 4GB 内存结论仍待 `SPEC-019` 发布门禁复验。

10. **M5 Cookie / Storage / 设备仿真与权限（Go core API，仅 Chromium 109）**：M5 不新增模型工具（`browser_storage`/`browser_emulate` 仍归 M7），能力通过 `internal/browser/core` 的可选扩展接口暴露：Context 级 `CookieStore`（`GetCookies/SetCookies/DeleteCookies/ClearCookies`，作用于当前 Context，支持 JSON/Netscape/Playwright storageState Cookie 格式）、`StorageStateManager`（`ExportStorageState/ImportStorageState/SaveStorageStateFile/LoadStorageStateFile`）、`EmulationController`（`SetViewport/SetUserAgent/SetGeolocation/SetTimezone/SetLocale/SetEmulatedMedia/SetCPUThrottlingRate`）、`PermissionManager`（`GrantPermissions/ResetPermissions`），以及 Page 级 `WebStoragePage`（当前 origin 的 localStorage/sessionStorage 读写删清）。`ContextOptions` 支持 `StorageState`、`Viewport`、`Permissions`、`Locale`、`TimezoneID`、`UserAgent`、`AcceptLanguage`、`Platform`、`Geolocation`、`ColorScheme`、`ReducedMotion`、`CPUThrottlingRate`，在首个页面导航前生效；设备预设 `iphone-13`/`pixel-5`/`win7-small` 可经 `core.LookupDevicePreset` 取得并 `Apply` 到选项。**安全与限制**：storageState 文件默认为明文（含 Cookie/localStorage，按敏感资料保管），`StorageStateFileOptions.Encrypt=true` 使用 Windows DPAPI 加密（仅当前 Windows 用户/机器可解，非 Windows 返回 `unsupported_capability`）；文件保存/加载受本地路径白名单、防覆盖、只读（`read_only`）与 `storage_state` 审计约束；Cookie/StorageState/仿真/权限的上下文 API 在只读模式可用，凭据/存储值/坐标/密文不进入日志与审计。仿真作用于页面 root session；网络限速继续复用 M4 `NetworkEmulator`；权限默认拒绝，仅支持 `geolocation`/`notifications`/`clipboard-read`/`clipboard-write`（CDP 映射见 SPEC-062）。`AcceptLanguage` 为空时由 `Locale` 推导 `acceptLanguage`（显式 `AcceptLanguage` 优先）；运行时 `SetLocale` 即时更新 `Intl` locale 并刷新后续请求的 `Accept-Language`，已加载页面的 `navigator.language` 随重载或新页刷新。WebView2/未声明引擎对全部 M5 能力与 `ContextOptions` 新字段返回 `unsupported_capability`。Win7 真机结论仍待 `SPEC-019` 发布门禁复验。

11. **M6 Trace / 录屏 / 视觉回归 / 失败自动归档（Go core API，仅 Chromium 109）**：M6 不新增模型工具（工具预算维持 9/11），能力通过 `internal/browser/core` 的可选 Page 扩展接口暴露：`TraceRecorder`（`StartTrace/StopTrace/ExportTrace`，采集 action/navigation/load/console/pageerror/dialog 时间线、每步 PNG 截图 + 脱敏 DOM 摘要 + console 尾部 + 网络摘要，zip 含 `trace.json`/`viewer.html`/`steps/`，生成时脱敏 URL/console/DOM/网络且不可关闭）、`ScreencastRecorder`（`StartScreencast/StopScreencast/ExportScreencast`，`Page.startScreencast` 有界帧捕获 + `Page.screencastFrameAck`，默认导出 PNG 帧序列 zip 含 `frames/`/`index.json`/`viewer.html` 离线播放器；`WebMPath` + 显式 `FFmpegPath` 才调用外部 ffmpeg 编码 WebM，不内置 ffmpeg）、`VisualRegression`（`CaptureLocator/CompareVisual/ApproveBaseline`，按 locator clip 截图、纯 Go PNG 像素 diff/阈值/差分图、缺失 baseline 拒绝、`ApproveBaseline` 是唯一原子创建/更新入口且要求非空 `Approver`，compare 不自动改 baseline）。新增稳定错误码 `trace_failed`/`invalid_trace`/`video_failed`/`invalid_video`/`visual_failed`/`invalid_visual`、产物 `trace`/`video`/`baseline`/`diff` 与本地动作 `trace`/`video`/`visual_baseline`/`visual_diff`（显式导出/审批/差分图走白名单、防覆盖、只读拒绝与审计；`visual_baseline` 是唯一允许显式原子更新的例外）。声明 `CapabilityTrace` 的引擎失败时自动在失败产物目录追加 `trace.zip`（活动录制快照或最小失败 trace）、`har.har`（活动 HAR 非停止快照或最小合法 HAR 1.2）与已有帧时的 `video.zip`，`artifacts.json` 增加 `trace/trace_error/video/video_error/har/har_error` 字段，单类失败只记脱敏错误且不改变原动作错误；旧引擎行为不变。**限制与安全**：截图像素不做敏感内容打码/OCR；Trace 默认有界 `MaxEvents=2000`/`MaxSteps=200`/`MaxNetworkEntries=500`（超限丢新计数，上限 10000/2000/5000）；Screencast 默认 `MaxFrames=300`/`MaxBytes=64MiB`（上限 2000/256MiB）；视觉 diff 仅 PNG、最大维度 4096/32MiB/像素上限，阈值 `Matched = !DimensionMismatch && (DiffPixels<=MaxDiffPixels || DiffRatio<=MaxDiffRatio)`（默认全 0 精确匹配），跨环境字体抗锯齿差异建议放宽阈值或固定稳定环境；自动归档位于失败产物目录并按 `artifacts_retention_days` 清理，用户显式导出产物不自动清理。WebView2/未声明引擎对全部 M6 接口返回 `unsupported_capability`；Win7 真机结论仍待 `SPEC-019` 发布门禁复验。

   **配置与产物边界**：
   - 本地路径默认白名单根为 `DownloadsDir()`：`<LocalDataDir>\\browser-downloads`；`browser.allowed_local_paths` 只追加额外根目录（相对路径相对 `LocalDataDir()`，也可填绝对路径）。相对输出路径以第一项（默认 `DownloadsDir()`）为基准。所有读写路径都会规范化并拒绝 `..`、相似前缀、符号链接/目录联接逃逸；已有目标文件不会被覆盖。
   - `browser.artifacts_dir` 是**失败产物**目录（空值默认 `<LocalDataDir>\\browser-artifacts`）；`browser.artifacts_retention_days` 默认 3 天（0 等价 3，负数表示不自动清理）。用户请求的下载/PDF/截图是显式产物，必须位于白名单目录且不能落入失败产物目录，不参与失败产物自动清理；上传只记录来源快照（路径/文件名/大小/类型），不复制文件内容。
   - 上传选项 `core.UploadOptions.MaxFileSize` 为 `0` 时不限制单文件大小；`AllowedTypes`、`AllowedExtensions` 为空时不启用对应限制。超限、类型/扩展名不允许、非 `multiple` 多文件或白名单外路径都在设置 input 前拒绝，不产生部分上传。

   **可用示例（`p` 为真实 `*page.Page`，`ctx` 带超时；错误应逐个处理）**：
   ```go
   // 1) 上传：trigger 为目标 frame 中正常打开文件选择器的元素（支持隐藏 input 的触发按钮、open/closed shadow 与 OOPIF）。
   up := p // 实现 core.FileUploader
   res, err := up.Upload(ctx, p.Locator("#upload"), []string{"report.csv"},
       core.UploadOptions{Timeout: 8 * time.Second, MaxFileSize: 0})
   _ = res.Snapshots // 来源快照；res.Artifacts 为统一产物记录

   // 2) 下载：先配置行为并订阅事件，再触发页面下载；等待完成会校验最终大小、落稳与 SHA256。
   dl := p // 实现 core.DownloadPage
   if err := dl.ConfigureDownload(ctx, core.DownloadOptions{}); err != nil { /* 处理 */ }
   unsub := dl.OnDownload(func(ev core.DownloadEvent) { /* willBegin/progress/completed；URL 已脱敏 */ })
   defer unsub()
   // 触发页面下载后：
   rec, err := dl.WaitForDownload(ctx, core.DownloadWaitOptions{
       FileName: "report.bin", Size: 0, Timeout: 60 * time.Second,
   })
   // rec.Path / rec.Size / rec.SHA256 / rec.Artifact；dl.Downloads() 返回已完成记录副本。
   // Size=0 表示不限制大小；部分文件/临时后缀/超时/校验失败不会登记为完成。

   // 3) PDF：纸张与边距单位为英寸；纸张为 0 时默认 Letter 8.5×11，边距 0 表示无边距。
   pdf := p // 实现 core.PDFPrinter
   out, err := pdf.PrintToPDF(ctx, core.PDFOptions{
       Path: "reports/report.pdf", PaperWidth: 8.27, PaperHeight: 11.69,
       MarginTop: 0.4, MarginBottom: 0.4, MarginLeft: 0.4, MarginRight: 0.4,
       PageRanges: "1-2", PrintBackground: true,
   })
   _ = out.Path // 绝对路径；out.Size / out.SHA256 / out.Artifact，数据流先写同目录临时文件，校验 %PDF- 后无覆盖发布。

   // 4) 截图与显式落盘：PNG/JPEG、JPEG Quality 0..100、FullPage/Clip/Scale。
   //    顶层 Scale 仅用于全页缩放；Clip.X/Y/Width/Height 是页面文档坐标（CSS 像素），
   //    从 getBoundingClientRect() 得到视口坐标时需加上 window.scrollX/window.scrollY。
   png, err := p.Screenshot(ctx, core.ScreenshotOptions{FullPage: true, Format: "png", Scale: 1})
   shot, err := p.SaveUserArtifact(core.ArtifactScreenshot, "shots/page.png", "", png)
   // shot.Path（绝对路径）/ shot.Bytes / shot.SHA256；SaveUserArtifact 复用白名单、只读与审计。
   clipped, err := p.Screenshot(ctx, core.ScreenshotOptions{
       Format: "jpeg", Quality: 80,
       Clip: &core.Clip{X: 40, Y: 120, Width: 200, Height: 100, Scale: 1.5},
   })
   ```
   **截图语义与限制**：`FullPage=true` 先读 `Page.getLayoutMetrics`（优先 `cssContentSize`，回退 `contentSize`，向上取整），以 `captureBeyondViewport=true` 覆盖完整滚动内容；元素区域通过 `Clip` 传入页面文档坐标（CSS 像素；`getBoundingClientRect()` 等视口坐标需加 `window.scrollX/window.scrollY`），`Clip.Scale` 默认 1（0 也按 1），顶层 `Scale` 仅用于全页缩放（0/1 默认 1；非全页且未设置 `Clip` 时传入其他值返回 `invalid_screenshot`）。输出像素尺寸按 `CSS 尺寸 × DPR × scale` 计（`Scale=1` 时全页高度等于 `scrollHeight × DPR`）。全页/clip/非 1 scale 需要引擎声明 `CapabilityScreenshot`；格式非法、Quality 越界、clip 负坐标/非正宽高或非有限/负 scale 会在调用 CDP 前返回 `invalid_screenshot`。DPR 校验测试使用 CDP 临时设置，不把设备仿真当成 M5 产品能力；图像差异/视觉回归属于 M6，录屏属于 M6，系统窗口截图/跨窗口拼接及 M7 工具不在 M3 范围。Win7 SP1 真机结论仍由 `SPEC-019` 发布门禁负责，当前仅在 Windows 开发机 + Chromium 109 上验证。


### 14.5.1 M7 Runner、报告与 Agent 工具（Chromium 109）

**Runner 与 CLI（`cmd/browser_run`）**：场景为 YAML/JSON（`internal/runner` 内置最小 YAML 子集：缩进块映射/序列、`- key: value`、行内 `[]`/`{}`、引号标量、注释、`|`/`>` 块标量；不支持锚点/别名/标签/多文档，复杂结构可用 JSON）。顶层字段：`name`（必填且同批唯一）、`tags`、`timeout_ms`、`retries`、`vars`、`fixture`、`url`、`context`、`setup`、`teardown`、`steps`。变量优先级 `fixture < vars < --var`，内置 `${scenario.name}`/`${scenario.dir}`/`${report.dir}`，支持 `${name}` 递归展开、`$${` 转义文字面量。每个场景每次尝试创建**独立隔离 Context + 新 Page**（不复用登录窗口持久 profile；登录态通过 `context.storage_state` Playwright 明文 JSON 文件/内联对象或 `--report` 场景外导入）。步骤类型：`goto`；`action`=`click/fill/type/press/select/check/uncheck/hover/focus/scroll/wait/upload/download/pdf`；`wait`（数字毫秒或 `{locator,state,timeout_ms}`）与 `wait_ms`；`expect`（`visible/hidden/attached/detached/text/url/count/value/attribute`，`match=exact/contains/regex`，`value/count/attribute`，`timeout_ms`，`soft: true` 仅断言步骤）；`mock`/`mock_clear`；`storage`/`expect_storage`；可选 `frame` 进入 iframe/OOPIF、`nth` 收窄多匹配。`setup`/`steps`/`teardown` 顺序执行，硬失败后跳过剩余主步骤但仍执行 teardown；软断言失败继续执行并聚合到结果/报告，场景最终判失败。

```powershell
go build -o dist/browser-run.exe ./cmd/browser_run
dist/browser-run.exe testdata/runner/01_navigate_expect.yaml `
  --var base_url=http://127.0.0.1:18080 `
  --workers 2 --retries 1 --timeout 30s --step-timeout 10s `
  --tag smoke --shard 1/2 --allow-host 127.0.0.1 --allow-path C:\temp\out `
  --engine chromium109 --mode interactive --report out
```

常用参数：`--workers 1..16`、`--retries 0..10`、`--timeout`/`--step-timeout`（Go duration）、`--fail-fast`、`--tag`/`--exclude-tag`（可重复）、`--shard I/N`、`--var KEY=VALUE`（参数可放在场景文件前后）、`--report DIR`、`--engine`/`--mode`、`--allow-host`/`--allow-path`、`--artifact-dir`、`--video`、`--no-artifacts`、`--list`、`--validate`。退出码：`0` 全通过或 list/validate 成功；`1` 存在失败场景（报告仍写出）；`2` 参数/场景加载/启动/报告错误。`--report out` 自动把绝对报告目录加入本次运行的本地白名单以允许失败证据导出，写入 `out/report.html`（离线自包含、无外链/脚本、模板转义）、`out/junit.xml`（每场景一个 testcase）与 `out/report.json`（不含 vars/凭据值；步骤输出/截图可能含页面业务数据，按敏感资料保管）；失败场景在 `out/artifacts/<scenario>-<hash>/` 自动导出 `screenshot.png`、`trace.zip`、`har.har`，`--video` 且抓到帧时追加 `video.zip`（best-effort，导出失败只记录在证据错误里，不覆盖原失败错误）。默认不导出成功场景产物；场景/步骤超时、重试（记录 attempts）与 `--fail-fast` 跳过均写入结果。固定 20 个示例见 `testdata/runner/README.md`。

**Agent 工具（M7 新增 10 个；旧 9 个 schema/行为不变；总数 19）**：

| 工具 | 作用与关键参数 | 权限/审批 |
| --- | --- | --- |
| `browser_context` | `list`；`create`（`id`、`viewport`、`locale/timezone/user_agent/accept_language/platform/color_scheme/reduced_motion`、`permissions`、`geolocation`、`cpu_throttling_rate`、`storage_state`/`storage_state_format`/`storage_state_encrypt`）；`use`；`close`。管理命名隔离 Context/Page 并切换活动页，旧 `browser_open/observe/act/tabs` 与新工具共享当前页 | 创建/切换/关闭/列只读；带 `storage_state` 导入登录态需交互+确认 |
| `browser_find` | `locator`（别名 `selector`）、`limit`（默认 50 最大 200）；输出 `context_id/page_id/count` 与 `ref`（选择器）、`nth`、tag/text/value/id/testid/visible/enabled/checked；password 输入值显示 `[REDACTED]` | 只读 |
| `browser_expect` | `assertion`（别名 `expect`）、`locator`、`frame`、`nth`、`expected`（别名 `value/text`）、`count`、`attribute`、`match`、`timeout_ms`（默认 5000）；失败返回 `expectation_failed`（value/text/attribute 错误仅报长度，不回显敏感值） | 只读 |
| `browser_upload` | `locator`、`files`、`timeout_ms`、`max_file_size`、`allowed_extensions`、`allowed_types`；触发文件选择器上传白名单文件 | 交互+确认；只读拒绝；路径白名单/大小/类型 |
| `browser_download` | `action=download`（默认）/`list`/`configure`、`locator`、`file_name`、`size`、`directory`、`timeout_ms`（默认 30000） | download/configure 交互+确认；list 只读；路径白名单 |
| `browser_pdf` | `path`、纸张/边距（英寸）、`print_background`、`display_header_footer`、header/footer 模板、`page_ranges`、`frame_id`、`timeout_ms` | 交互+确认；只读拒绝；白名单/防覆盖；返回路径/大小/SHA256 |
| `browser_storage` | `get_cookies/set_cookies/delete_cookies/clear_cookies`、`get_local/set_local/remove_local/clear_local`、`get_session/set_session/remove_session/clear_session`、`export_state/import_state`、`save_state/load_state`（`path` 白名单，`format=playwright/netscape`，`encrypt` Windows DPAPI）；只读动作 `get_*/export_state`，写入/导入/文件动作需交互+确认；`get/export` 输出含敏感值勿写入日志 | 按 action 审批；存储值不显示在确认框 |
| `browser_emulate` | `viewport`、`device`（`iphone-13/pixel-5/win7-small`）、`user_agent`、`geolocation`（缺省/空重置）、`timezone`、`locale`、`media`、`cpu`、`permissions`/`reset_permissions`、`list_devices` | 除 `list_devices` 外交互+确认；只读模式拒绝 |
| `browser_trace` | `trace_start/trace_stop/trace_export`、`video_start/video_stop/video_export`（可选 `webm_path` 需显式 `ffmpeg_path`）、`visual_capture`、`visual_compare`（`baseline_path`、`diff_path`、阈值；mismatch 返回 `matched=false` 不报错）、`visual_approve`（`approver` 必填）、`status` | start/stop/capture/compare（无 diff_path）/status 只读；export/approve/写 diff 需交互+确认+白名单；HAR 仍用 `browser_har` |
| `browser_run` | `action=run`（默认）/`validate`/`list`；`scenario`（内联 YAML/JSON）或 `path`（工作区内），`report_dir`（工作区内），`workers`/`retries`/`timeout_ms`/`step_timeout_ms`/`fail_fast`/`tags`/`exclude_tags`/`vars`/`video`；run 使用独立隔离 profile 启动专用运行浏览器，不干扰当前活动浏览器；失败以 `[FAIL]` 摘要返回而非工具错误 | validate/list 只读；run 交互+确认；路径不得逃逸工作区 |

- **上下文与权限矩阵**：写动作统一先检查浏览器启用状态与 `mode=interactive`（只读返回中文“只读抓取模式”拒绝，不弹确认），再走上层策略审批（`PreApproved` 时不重复弹窗），无确认通道/用户拒绝均拒绝；本地路径继续走 `LocalPathPolicy`（白名单、规范化、防覆盖、只读、失败保留目录保护）与审计。`browser_find`/`browser_expect`/`browser_storage get/export` 可能输出页面业务数据/凭据，模型与日志应视作敏感外部数据；`permDetail` 不会显示 Cookie/Storage 值或内联场景正文。
- **按需加载（工具预算更新）**：full profile 展示全部 19 个浏览器工具；core profile 在浏览器启用时默认只暴露旧 `browser_open/observe/act/tabs/close` + `browser_find` + `browser_expect`（共 7 个），其余 12 个经 `tool_search` 找到后 `tool_load` 加入下一轮。旧 ADR/计划中的“M7 预算 9/11”为 M4–M6 阶段预估，已由 ADR-012 更新为“新增 10、总数 19”，旧 9 个工具参数、schema 与行为保持不变。
- **迁移说明**：现有 `browser_open/observe/act/tabs/close/export_table/downloads/har/network` 用法不变；需要隔离测试环境时先 `browser_context create`（返回 `context_id/page_id`），再照旧调用 `browser_open/observe/act/tabs`，它们会操作同一活动页；如需结合新工具可用 `browser_find` 的 `ref`+`nth` 或 `locator` 传给 `browser_expect`。`browser_network` 仍负责 Fetch 路由/Mock/HTTP Auth/离线限速与 SW，`browser_har` 负责 HAR；M7 的 `browser_trace` 负责 Trace/录屏/视觉，`browser_storage`/`browser_emulate` 暴露 M5 能力。
- **M7 限制**：仅 Chromium 109 支持 Runner/新工具所需 M2–M6 能力，WebView2/未声明引擎返回 `unsupported_capability`；YAML 仅支持上述子集；场景固定隔离 Context、单一主 Page（弹窗/多标签仅能经旧 `browser_tabs` 手工查看，不参与场景步骤）；`context.storage_state` 仅支持 Playwright 明文 JSON，DPAPI 加密文件请用 `browser_storage load_state` 或 Go API；`browser_run` 工具仅在传入 `report_dir` 时写报告与失败证据（CLI 默认导出失败证据，可用 `--no-artifacts` 关闭）；HTML 报告为静态文件（无实时刷新）；截图/录屏像素不做敏感内容擦除；Win7 SP1 真机为 `deferred: release gate`；M4–M7 真机 20 轮 `-race` 稳定性与 1080p/60s 录屏基线已由 CI run `50756251492` 补测（默认上限 1080p/60s 约 5fps / zip 13.04MiB，最大上限约 33.33fps / zip 86.92MiB，详见 `docs/browser-core-perf.md` §5）；selftest 总数为 89（无 Chromium 109 时 ST78–ST89 自动 skip）。

### 14.6 工具插件

图标轨 → 扩展与插件 → 工具插件：

1. **本地 ZIP**：填本地插件包路径 → 预览（名称、版本、作者、权限、启动命令、依赖、验签状态）→ 确认安装。安装后默认禁用。
2. **启用**：再次确认权限和“不是沙箱”。插件以当前用户权限运行；`permissions` 是告知，不是运行时拦截。WASM 插件会在安装预览和启用确认里列出能力（读写工作区、HTTP 白名单、清单 `mcp.env` 声明的环境变量键），需要勾选或确认。
3. **市场 / 私有源**：默认索引指向官方插件仓库 `zarakane1337-arch/WIN7Harness-Official-Plugins` 的 `registry/index.json`（签名公钥内置），打开扩展页会自动检查一次；索引必须带 `index.sig.json` 签名，安装时还会校验整包 SHA256、作者公钥和 `min_app_version`。当前官方市场已发布 `csv-tools`、`hash-verify`、`image-tools`、`json-tools`、`log-analyzer`、`pdf-tools`、`text-encode` 7 个插件（`example-echo` 已 yank，仅作市场链路冒烟）；私有源填地址和 `key_id=BASE64` 公钥后点“保存并检查”。默认索引与官方插件包走多线镜像站（`https://github.tbap.top/` 优先，依次回退） 、GitHub 直连兜底（官方公钥与整包 SHA256 校验不变；私有源地址不会发往镜像站）；也可手动填写私有源地址与 `key_id=BASE64` 公钥后点“保存并检查”。
4. **升级 / 回滚**：同 ID 只允许一个启用版本；升级保留上一版，失败可回滚到上一版。
5. **依赖**：预览提示依赖不满足时，可点「安装缺失依赖」：按依赖顺序安装缺失插件并启用；失败会回滚本次新增。版本冲突、跨索引源或依赖环仍会拒绝。
6. **运行中限制**：有会话或后台任务运行时，启停、升级、回滚、卸载会被拒绝；等任务结束后再操作。
7. **卸载**：先停 MCP、释放文件锁，再删除插件目录和配置记录；失败会回滚。

插件是 MCP stdio 子进程，不是 DLL/SO；签名只覆盖清单，代码安全依赖索引整包哈希、市场审核和用户判断。插件规范与开发文档已迁至官方插件仓库：<https://github.com/zarakane1337-arch/WIN7Harness-Official-Plugins>。

---

## 15. 用量与成本

设置 → 用量与成本（支持 **本会话** 与 **跨会话洞察** 双视图及 `$ USD / ¥ CNY` 币种切换）：

- **本会话**：
  - **会话统计**：调用轮次、执行步数、技能加载、模型回答、上下文事件（稳定前缀/压缩/断开次数），以及输入与文件活动、工具调用、命令执行与主对话/轻任务路由/子代理费用拆分和缓存节省提示。
  - **Token 统计**：环形图展示系统提示词、工具定义、用户消息、工具调用、模型思考与模型回复占比，右上角显示缓存命中率。
  - **耗时统计**：环形图与时间条展示模型等待（TTFT）、模型思考、模型回复、工具参数、工具执行与其他开销占比及输出速度（tok/s）。
  - **当前上下文**：堆叠占比条对比记忆窗口与自动压缩阈值，支持展开查看系统提示各分段估算 token。
  - **工具耗时明细**：按总耗时降序展示调用次数、失败次数、平均/最大/总耗时。
- **跨会话洞察**：
  - 支持按 **今天 / 近 7 天 / 近 30 天 / 全部** 与归档范围聚合全部历史会话（会话级用量与耗时随会话持久化）。
  - **6 项 KPI + 近 7 天用量双轴柱状图 + 12 周活跃度热力图**（点击日期格子可直接筛选会话）。
  - **汇总 Token / 耗时环形图**、**工作区分组 / 工具调用 / 命令执行** 排行卡片，以及支持搜索、排序与点击直达的会话卡片。

预算设置在设置 → 预算与成本：

- 单会话花费上限、token 上限、80% 提示。
- 输入/输出单价（用于本地估算）。
- 子代理超时、快速模型 ID、轻任务路由。

说明：费用是估算值，不等于账单；缓存命中由网关决定。

---

## 16. 界面、全屏与托盘

### 16.1 外观

设置 → 外观与交互：

- 主题：**浅色 · Studio Light / 深色 · Studio Dark** 双主力主题（可视化预览卡即时生效，不重建会话引擎）；`高对比` 保留用于老配置兼容。支持**声明式 JSON 自定义主题**：保存在 `<DataDir>/themes/*.json`（纯 CSS 颜色令牌，零壁纸零动画），可在「自定义」调色卡直接「保存为预设」，或输入 `/theme <描述>` 由内置 `theme` 技能调用 `theme_save` 生成后在「已保存的主题」中一键应用/删除。
- **界面语言**：支持 简体中文 / English / 跟随系统（`auto`，按系统 UI 语言选择）。设置 → 外观与交互的「界面语言」下拉或命令面板「切换界面语言」均可即时切换并保存；只更新轻量偏好，不覆盖主题、不重建会话引擎。界面文案与设置/面板/弹窗/toast、后端返回的常见错误消息、托盘菜单、手机远程页（按浏览器 `Accept-Language`）都会跟随切换；模型回复、会话标题、用户输入以及未收录的错误原文保持原样（中文）。`WIN7H_LANG=zh-CN|en` 可覆盖系统语言探测。
- 对话字号：80%–200%。
- Enter 发送 / Shift+Enter 换行。
- 显示思考过程、成本、低内存模式。
- 虚拟机低资源模式（禁用动画、模糊与阴影）与禁用 WebView2 GPU 硬件加速（`--disable-gpu`）；窗口位置、尺寸与最大化状态退出或收托盘时自动记住。
- 差异预览：关闭 / 大块变更 / 始终。
- 对话交互：超过 24 行的代码块自动折叠且标题栏支持「自动换行」切换、助手“重新生成”、错误气泡一键“重试”、工具参数/输出一键复制、图片附件点击放大预览、用户“复制 / 编辑并重发”（`Esc` 可取消编辑态）、已发送用户气泡保留 `@`/`/` 胶囊高亮与上下文徽标、按会话隔离输入草稿、切换会话自动聚焦输入框、空输入框 `↑`/`↓` 回填已发提示词、`Ctrl+N` 新建会话、消息区与输入框极简右键菜单（复制选中/复制整条消息/复制代码；输入框剪切/复制/粘贴/全选）、浮动“回到底部”按钮、对话内 `Ctrl+F` 防抖查找（`Enter` / `Shift+Enter` 跳转）、侧栏搜索框回车跨会话全文搜索、设置侧栏关键词过滤，以及工作区快照按记录撤销。

### 16.2 全屏

- **F11** 或命令面板「切换全屏」切换。
- 默认普通窗口启动；进入全屏后退出时恢复进入前的窗口位置、尺寸、最大化状态。
- 环境变量 `WIN7H_FULLSCREEN=1` 可开启启动全屏。

### 16.3 托盘与关闭

- 标题栏 X / Alt+F4 默认**收进托盘**，首次会弹气泡说明。
- 真正退出：托盘菜单“退出 WIN7 Harness”，或安装更新。
- `WIN7H_CLOSE_TO_TRAY=0` 可恢复“点 X 退出”。
- 托盘图标创建失败或尚未就绪时会自动退回原行为，不会把窗口藏到找不到。

---

## 17. 键盘快捷键

| 快捷键 | 作用 |
| :--- | :--- |
| `Ctrl+K` | 命令面板 |
| `Ctrl+F` | 在当前对话中查找并高亮 |
| `Ctrl+,` | 打开设置 |
| `Ctrl+S` | 立即触发自动保存（仅设置页、有改动时） |
| `F11` | 全屏/窗口切换 |
| `Ctrl+B` | 收起/展开左侧栏（设置页不响应） |
| `Enter` | 发送（可在设置改为 Ctrl+Enter） |
| `Alt+Enter` | 生成中以相反的「插话/排队」模式发送 |
| `Shift+Enter` | 换行 |
| `Esc` | 关闭面板/对话框/候选 |

命令面板还提供：新建会话、复制最后一条回答、切换主题、各设置页跳转。

---

## 18. 命令行模式

程序默认打开图形界面；以下参数用于无人值守/自动化。

### 18.1 版本与自检

```powershell
WIN7Harness-amd64.exe -version
WIN7Harness-amd64.exe -selftest --offline
WIN7Harness-amd64.exe -selftest --json --out .\selftest-report
```

- `-version`：输出版本、平台、buildTime。
- `-selftest`：跑端到端自检并退出；`--offline` 跳过模型连通性；`--json` stdout JSON；`-out` 报告目录；`--keep` 保留沙箱。
- 自检退出码可用于脚本判断。

### 18.2 单任务

```powershell
WIN7Harness-amd64.exe -run "整理 src 目录，把 TODO 汇总到 todo.md" --workdir D:\proj
```

可选：

- `--yes` / `-y`：放行写操作（仍受高危规则约束）。
- `--plan`：只读模式。
- `--quiet` / `-q`：只输出最终答复。
- `--json`：输出 JSON。
- `--timeout 900`：单任务超时秒数。
- `-run -`：任务从标准输入读取。

### 18.3 批量任务清单

```powershell
WIN7Harness-amd64.exe -script .\tasks.txt --workdir D:\proj --keep-going
```

- 一行一个任务；默认遇错即停，`--keep-going` 继续。
- `--shared` 让所有任务共用同一段上下文；默认隔离。

### 18.4 评测

`-eval` 运行离线工具链/索引/技能底座评测，不调用模型；适合发版前后对比，不建议普通用户日常使用。

### 18.5 插件管理 CLI

交互式可用主程序：

```powershell
WIN7Harness-amd64.exe plugin list
```

脚本请用控制台版 `pluginctl.exe`（GUI 子系统的 exe 在部分 shell 里不会被等待）：

```powershell
pluginctl list
pluginctl install D:\plugins\my-plugin.zip
pluginctl enable my-plugin
pluginctl check my-plugin
pluginctl disable my-plugin
pluginctl uninstall my-plugin
pluginctl rollback my-plugin
```

运行插件命令前先退出正在运行的界面，避免配置和插件目录被同时占用。

### 18.6 图形界面参数与环境变量

- `-ui=webview2`：兼容接受；GDI 已移除。
- `WIN7H_WEBVIEW2_RUNTIME`：指定 Fixed 109 运行时目录。
- `WIN7HARNESS_HOME`：覆盖数据目录（测试/多实例隔离）。
- `WIN7H_FULLSCREEN=1`、`WIN7H_CLOSE_TO_TRAY=0`：开启启动全屏/关闭收托盘。

---

## 19. 数据位置与隐私

默认路径（便携模式改为程序目录下 `data\`）：

| 内容 | 位置 |
| :--- | :--- |
| 配置（含加密 Key） | `%APPDATA%\WIN7Harness` |
| WebUI 会话 | `%LOCALAPPDATA%\Win7Harness\webui-sessions` |
| 工作区分组 | `%LOCALAPPDATA%\Win7Harness\workgroups.json` |
| 会话手动排序 | `%LOCALAPPDATA%\Win7Harness\session-order.json` |
| 附件 | `%LOCALAPPDATA%\Win7Harness\attachments\<会话ID>` |
| 资料库 | `%LOCALAPPDATA%\Win7Harness\knowledge` |
| 深度研究报告 | `%LOCALAPPDATA%\Win7Harness\research\reports` |
| 后台任务运行记录 | `%LOCALAPPDATA%\Win7Harness\task-runs.json` |
| 定时任务/守护规则 | `%APPDATA%\Win7Harness`（`schedules.json` / `watches.json`） |
| 日志/崩溃/快照 | `%LOCALAPPDATA%\Win7Harness` |
| 项目技能/命令/子代理 | `<工作区>\.harness\...` |

隐私要点：

- 配置、会话、资料库、报告都只在本机，不会自动上传。
- API Key 使用 DPAPI/AES-GCM 加密；会话正文和研究报告是普通文件，需要保密请用 BitLocker/VeraCrypt 或共享机清理。
- 诊断包不会自动上传，minidump 可能含内存片段，默认随包但可取消。
- 项目技能、`AGENTS.md`、MCP 返回内容都属于不可信输入，打开陌生仓库要审查。

---

## 20. 故障排查

| 现象 | 检查 |
| :--- | :--- |
| 启动提示 WebView2 未找到 | 用完整安装包，或运行 `scripts\fetch_webview2.ps1` 并把 `WebView2\109.0.1518.78` 放到程序目录 |
| 模型未配置 / 发送跳设置 | 填 Base URL、API Key、模型 ID；本地端点可无 Key |
| 401/403 | Key 错误/过期/权限不足；检查提供方与模型 |
| 404 / 模型不存在 | 用“拉取模型”选择实际模型 ID；检查 `/v1` 前缀 |
| 连接超时/TLS | 检查代理、系统根证书、补充 CA；`TLSInsecure` 只用于排障 |
| 工具总被拒绝 | 检查权限模式是否“只读计划”、规则是否 deny、路径是否越界、沙箱是否 `low` |
| 定时任务不跑 | 程序需保持运行；模型已配置；任务未停用；看“最近运行”原因 |
| 深度研究失败 | 模型可用、网络可访问搜索/抓取；先跑快速档；看报告错误 |
| 资料库导入失败 | 支持 UTF-8/GBK 纯文本及 `.xlsx`/`.xls`/`.docx`/`.doc`/`.pptx`/`.vsdx`/`.pdf` 文本提取（空口令加密 PDF 与 `.doc` 可直接读正文）；检查 4 MB/200 个限制，需打开密码的加密文件、扫描件与旧版 `.vsd` 需先转换或 OCR |
| 更新失败 | 程序目录是否可写；改用新版安装包；看通知页错误 |
| 点 X 没退出 | 已收进托盘；托盘菜单退出，或 `WIN7H_CLOSE_TO_TRAY=0` |
| 启动异常/崩溃 | 设置 → 通知 → 异常报告；导出诊断包；输入 `/crash` |

仍然无法解决时，导出诊断包并附上：系统版本（Win7 SP1 32/64）、操作步骤、截图、复现命令。

---

## 21. 已知限制与安全建议

- Win7 已停止支持，WebView2 109 不再有安全更新；只把本程序当本地工具，不要当公网浏览器。
- M2 的隔离 Context、跨域 OOPIF 与 closed shadow 仅在 Chromium 109 x64 上承诺；WebView2 上调用 Context/OOPIF 或显式 `closed=` 选择器会返回 `unsupported_capability`。M2 尚未在 Win7 真机复验，发布前以 `scripts\win7_validation.ps1` 归档为准。
- 沙箱不是 OS 级隔离；`auto` 不是安全模式；高危操作逐条确认。
- 后台任务/定时任务需要程序运行；无人值守时写操作默认被拒绝。
- 资料库支持纯文本、Markdown、代码，以及 `.xlsx`/`.xls`/`.docx`/`.doc`/`.pptx`/`.vsdx`/`.pdf` 文本提取；空口令加密的 PDF（RC4/AES-128/AES-256）与 `.doc`（Word 97-2003）可直接读取正文文本；带打开密码的加密 PDF 在资料库/附件不解析，但模型可对单文件用 `read_file` 的 `password` 参数（用户或 owner 密码，仅内存使用）读取；图片、扫描件 PDF 与 Word 6.0/95/加密 `.doc` 不解析（扫描件需要 OCR）。
- 深度研究依赖外部搜索/抓取，不能保证事实正确；重要结论按引用复核。
- 任务看板只反映主引擎；后台任务在各自页面看结果。
- 全屏只覆盖窗口所在显示器；托盘气泡受系统通知策略影响。
- bench / 评测口径见 [docs/win7-validation.md](docs/win7-validation.md)；
  详细安全边界见 [docs/known-limitations.md](docs/known-limitations.md)。

---

## 快速上手清单

1. 安装对应架构包，启动。
2. 填 Base URL / API Key / 模型 ID，选工作目录。
3. 在输入框说“梳理这个仓库的结构”，回车。
4. 需要具体文件时输入 `@`；需要固定流程时输入 `/` 或去扩展与插件页选角色。
5. 多项目就把文件夹建成“分组”，输入框旁切换；切之前先停止生成。
6. 需要定时跑测试/整理资料，去“自动化”加任务，保持程序在托盘运行。
7. 需要查资料或做调研，用“资料库”和“深度研究”；报告可导出 HTML。
8. 出问题先看通知页和诊断包，再带着日志/截图反馈。
