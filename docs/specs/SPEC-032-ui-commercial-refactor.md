# SPEC-032：WIN7Harness 界面布局、功能分类与双主题商用级重构工作文档

- **状态**：已完成（2026-12-21 复核；主体实现已随 1.0.0 基线落地，后续布局与导航演化以 `docs/webview2-ui.md` 为准）
- **目标执行者**：前端 / 全栈开发 Agent
- **核心范围**：`internal/webchat/web/`（`index.html`、`app.css`、`app.js`、`verify_ui.js`）及配套文档 `docs/webview2-ui.md`（不改 Go 后端核心业务逻辑与 Win32 API）
- **交付原则**：按本文档逐项落地并通过全部静态审计、单元测试与 UI 探针回归；**严禁自动执行 `git commit` 或 `git push`**。

---

## 0. 硬性红线（执行前必读，违反即返工）

### 0.1 Windows 7 与运行时兼容基线（`AGENTS.md §1`）
1. **Go 工具链**：锁定 Go `1.20.14`、`CGO_ENABLED=0`，保持 `amd64` / `386` 双架构可编译；本次原则上不修改 Go 源码（除非需同步极少量测试断言）。
2. **WebView2 Fixed 109（Chromium 109）**：
   - 允许：`@layer`、`:has()`、`@container`、`:focus-visible`、`<details>`、`flex`、`grid`、`CSS Custom Properties`。
   - **严禁**：原生 CSS 嵌套（`& {}`）、`color-mix()`、`oklch()`、`text-wrap: balance/pretty`、`popover`、`subgrid`、任何 Chromium 110+ JS/CSS API。
3. **严格 CSP 与离线约束**：
   - `default-src 'none'; style-src 'nonce-{{APP_NONCE}}'; script-src 'nonce-{{APP_NONCE}}'`。
   - **严禁**任何外链字体/CSS/图标库、**严禁** HTML 中出现 `style="..."` 内联属性、**严禁**在 HTML/JS 中使用 emoji 或彩色 Unicode 符号（Win7 SP1 缺彩色字体，所有图标一律走 SVG `<symbol>` 精灵）。

### 0.2 Windows 7 运行性能红线（`AGENTS.md §1.4`）
面向老旧 CPU、4GB 内存、32 位 WOW64 及 `--disable-gpu` 软渲染 Win7 虚拟机：
- **绝对禁止引入**：`backdrop-filter`（毛玻璃）、大半径多层 `box-shadow`、持续无限 CSS 动画、新增定时器/轮询、高频整树 `innerHTML` 重建。
- **必须完成的主动降负项**：
  1. 移除 `.hero-logo` 上的 `filter: drop-shadow(var(--logo-shadow))`（软渲染会触发离屏光栅化），改为轻 `box-shadow` 且在 `body.vm-mode` 下为 `none`。
  2. 将**扩展页（原 7 张大卡）**与**自动化页（原 6 张大卡）**重构为**分段 Tab 面板**，非激活面板用 `[hidden]`（`display: none`）隐藏，让 Chromium 109 跳过隐藏面板的 Layout 与 Paint（单屏排版面积降 60%–75%），同时保留 DOM 节点以 100% 兼容 272 项探针。
  3. 模型配置页将 5 项低频高级参数收进原生 `<details>`，降低表单首屏高度与重排成本。

---

## 1. 架构与布局重构规范

### 1.1 首页左侧双栏结构：极窄图标轨（52px）+ 独立会话栏（248px）

参考现代桌面 AI 工作台（Kiro 风格），将原单列 280px 侧栏重构为 `<aside class="side" id="side">` 内部的**横向双栏**（`display: flex; flex-direction: row;`）：

```text
+------+------------------------+----------------------------------------------+
| 52px |        248px           |                  Main Area                   |
| Rail |     Session Drawer     |                                              |
+------+------------------------+----------------------------------------------+
| [W7] | [◧] 会话   [···] [+新建] | 顶栏 (50px)：标题 · 工作区胶囊 | Ctrl K · 工具  |
| [💬]  +------------------------+----------------------------------------------+
|      | [⌕ 搜索会话…      全文 ] |                                              |
|      |                        |                                              |
| (预留 |  ● 📁 WIN7Harness   3  |               主对话 / 空态首页              |
|  后续 |   ┌──────────────────┐ |          (或全窗口设置中心 / 工作台)           |
|  功能 |   │ 当前会话高亮卡    │ |                                              |
|  图标 |   └──────────────────┘ |                                              |
|  扩展 |   · 会话 2             |                                              |
|  槽位)|   · 会话 3             |                                              |
|      |                        |                                              |
|      |  ▸ 📁 其他分组       2  |                                              |
|      +------------------------+                                              |
|      | ▸ 已归档 (N)           |                                              |
| [⚙]  | ● deepseek-r1   已就绪 |                                              |
+------+------------------------+----------------------------------------------+
```

#### A. 极窄图标轨 `.side-rail`（宽度 `52px`；`≤1100px` 缩为 `48px`）
> **严格按项目负责人当前定稿收敛范围执行——不擅自添加多余图标！**

- **顶部区**：
  1. **品牌 Logo 按钮**（`.rail-logo`）：内嵌 `<img class="brand-logo" src="{{APP_LOGO}}" alt="">`（32×32，圆角 9px，满足 `verify_ui.js` 对 `{{APP_LOGO}}` 与 `.brand-logo` 的检查），点击调用 `showView('chat')`。
  2. **会话图标按钮**（`.rail-btn.navitem`，`data-view="chat"`，`data-onclick="showView('chat')"`）：使用 `#i-chat` 图标，`title="会话"`、`aria-label="会话"`，在对话视图下处于 `.active` 高亮态（`background: var(--accent-soft); border-color: var(--accent-border); color: var(--accent);`）。
- **中部扩展槽（本次保持空置）**：
  - 预留 `<div class="rail-group" id="railExtraGroup" data-slot="extensions"></div>` 并加清晰 HTML 注释，明确后续迭代可按需追加「助理 / 定时任务 / 扩展 / 资料库 / 研究 / 用量」图标按钮，本次**不得**在此渲染其他按钮。
- **底部贴底区（`.rail-bottom`）**：
  - 仅放置 1 个按钮：**设置中心**（`.rail-btn.navitem`，`data-view="settings"`，`data-onclick="showView('settings')"`），使用 `#i-gear` 图标，`title="设置中心 (Ctrl ,)"`、`aria-label="设置中心"`。
- **悬停提示**：使用原生 `title` 属性（必要时辅以纯 CSS `::after` 轻量气泡，`vm-mode` 零过渡延迟），保证在 Chromium 109 与 Win7 DPI 缩放下无裁切遮挡。

#### B. 独立会话栏 `.side-drawer`（宽度 `248px`；`≤1100px` 缩为 `212px`）
- **顶行（`.drawer-head`，高 `50px`，与右侧 `.top` 顶栏严格等高对齐）**：
  - 左：收起侧栏按钮（`.iconbtn.side-close-btn`，`data-onclick="toggleSide(false)"`，`title="收起侧栏 (Ctrl+B)"`）+ 标题 `<b>会话</b>`。
  - 右：工作区分组管理图标按钮（`.iconbtn`，`#i-more`，`data-onclick="openWorkspaceManager()"`，`title="管理工作区分组"`）+ 主色新建按钮（`.newchat.primary`，`data-onclick="newSession()"`，文案 `+ 新建`）。
- **搜索行（`.side-search`）**：
  - 改为一体化圆角组合输入框（外层承担边框与焦点高亮，内部 `#sessionSearch` 无独立边框，左侧 `#i-search`，右侧内嵌 `.side-search-btn`「全文」切换/搜索按钮），下方紧接 `#sessionSearchResults`。
- **中部主区**：
  - 100% 垂直剩余空间归 `#sessions`（工作区分组树与会话列表），保持拖拽排序、悬停 `···` 菜单、组内新建 `+`、运行态指示点等全部既有能力不变。
- **底行（`.drawer-foot`，贴底 `border-top: 1px solid var(--border-subtle)`）**：
  - 折叠区 `#archivedBox`（已归档会话）。
  - 单行可点击状态条 `.side-foot`（内含状态圆点 + `#sideModel`，点击调用 `openSettingsTab('model')`，去除原无交互死文字）。

#### C. 与现有视图 / 响应式 / 探针的精确兼容
1. **设置页全窗口**：由于 `.side-rail` 和 `.side-drawer` 均在 `<aside class="side" id="side">` 内，原有 `body[data-view="settings"] .side { display: none; }` 自动隐藏整个双栏侧栏，`test_probe.js` 的 `settings-full-window` 100% 通过。
2. **桌面端收起侧栏（`Ctrl+B`）**：原有 `body.side-collapsed .side { display: none; }` 保持不变，展开后恢复双栏，顶栏左侧保留 `.side-open-btn` 与 `.top-newchat-btn`。
3. **窄窗（`≤760px`）**：`.side` 整体作为固定抽屉滑出（`width: min(300px, 88vw)`），保持 `body.side-open .side { transform: none; }` 逻辑不变。
4. **助理 / 自动化视图入口**：
   - 虽然图标轨本次不放「助理」「自动化」图标，但 `#assistantspane`、`#automationpane`、`showView('assistants')`、`showView('automation')` **完整保留**；
   - 在**设置中心「工作台与运维」域**顶部增加快捷跳转项（或在 `Ctrl+K` 分组命令面板的「工作台直达」置顶展示「助理与专家」「定时任务与自动化」），确保老用户与所有业务入口可达；
   - 进入 `assistants` 或 `automation` 视图时，`.side` 保持可见（符合 `verify_ui.js` 第 93 行），可额外隐藏 `.side-drawer` 只留 52px `.side-rail`（`body[data-view="assistants"] .side-drawer, body[data-view="automation"] .side-drawer { display: none; }`）以释放宽屏空间。

---

## 2. 全新双主力主题体系 + 可扩展主题底座

> **核心指示**：弃用原「暖纸 + 珊瑚色」配色；以**全新商用级浅色（Studio Light）与深色（Studio Dark）**作为主力双主题，建立标准化 Token 架构便于后续平滑扩展更多风格主题。

### 2.1 标准语义色板（`internal/webchat/web/app.css` `@layer tokens`）

| 语义令牌 | 浅色主力 `:root` (`light` · Studio Light) | 深色主力 `body[data-theme="dark"]` (`dark` · Studio Dark) | 用途 |
| :--- | :--- | :--- | :--- |
| `--surface-page` | `#FFFFFF` | `#121316` | 主画布、输入框内底 |
| `--surface-raised` | `#FAFBFD` | `#181A1F` | 卡片、会话栏、抬升表面 |
| `--surface-sunken` | `#F4F5F7` | `#0D0E11` | 图标轨、表头、分段底槽 |
| `--surface-overlay` | `#FFFFFF` | `#1E2128` | 浮层、命令面板、弹窗、选中态 |
| `--border-subtle` | `#E5E7EB` | `#262932` | 分隔线、卡片细边框 |
| `--border-strong` | `#D1D5DB` | `#353945` | 控件描边、弹窗边框 |
| `--text-primary` | `#111827` | `#F3F4F6` | 主标题、正文（对比度 ≥ 12:1） |
| `--text-secondary` | `#4B5563` | `#A1A7B5` | 次级正文、表单标签 |
| `--text-tertiary` | `#6B7280` | `#737A8A` | 辅助说明、时间戳、占位符 |
| `--text-on-accent` | `#FFFFFF` | `#FFFFFF` | 主色按钮文字 |
| `--accent` | `#2563EB` | `#3B82F6` | 主操作、激活指示、发送键 |
| `--accent-hover` | `#1D4ED8` | `#60A5FA` | 主操作悬停 |
| `--accent-soft` | `#EFF6FF` | `#172542` | 激活底色、轻提示底 |
| `--accent-border` | `#BFDBFE` | `#25437A` | 激活描边 |
| `--status-ok` / `-soft` | `#15803D` / `#ECFDF3` | `#4ADE80` / `#0F291E` | 成功、已连接、已启用 |
| `--status-warn` / `-soft` | `#B45309` / `#FEF3C7` | `#FBBF24` / `#2B210E` | 警告、脏值、未连接 |
| `--status-bad` / `-soft` | `#DC2626` / `#FEF2F2` | `#F87171` / `#2E1618` | 错误、失败、危险操作 |
| `--shadow-1` | `0 1px 2px rgba(15, 23, 42, .05)` | `0 1px 2px rgba(0, 0, 0, .42)` | 卡片微阴影 |
| `--shadow-2` | `0 4px 12px rgba(15, 23, 42, .07)` | `0 4px 14px rgba(0, 0, 0, .52)` | 浮钮、下拉菜单 |
| `--shadow-3` | `0 14px 36px rgba(15, 23, 42, .12)` | `0 16px 40px rgba(0, 0, 0, .65)` | 模态弹窗、命令面板 |
| `--scrim` | `rgba(15, 23, 42, .42)` | `rgba(0, 0, 0, .62)` | 模态遮罩 |
| `--act-heat-0..4` | `#EEF0F4`, `#C7D9FE`, `#93B4FC`, `#4F83F8`, `#1D4ED8` | `#1A1D24`, `#1A2B4C`, `#1E3E78`, `#2558B0`, `#3B82F6` | 空态全年热力图（蓝阶统一） |

> **兼容保留**：`body[data-theme="hc"]` 块在 `app.css` 中保留定义（避免老用户已保存 `"theme":"hc"` 崩溃，并满足 `verify_ui.js` 第 65 行检查），但不再作为主推主题。

### 2.2 可扩展主题架构与交互规范
1. **前端主题注册表（`app.js`）**：
   ```js
   const THEME_CATALOG = [
     { id: 'light', name: '浅色 · Studio Light', desc: '极净中性灰与钴蓝强调，明朗通透', primary: true, swatch: ['#FFFFFF', '#F4F5F7', '#2563EB'] },
     { id: 'dark',  name: '深色 · Studio Dark',  desc: '纯粹石墨炭黑与电光蓝，低噪护眼', primary: true, swatch: ['#121316', '#0D0E11', '#3B82F6'] }
     // 后续新增主题只需在此追加条目，并在 app.css 中补一段 body[data-theme="<id>"] 令牌及 Go 侧白名单
   ];
   ```
2. **顶栏主题一键切换（`cycleTheme()`）**：
   - 仅在主推主题 `light ↔ dark` 之间切换（当前为 `hc` 时切回 `light`）；
   - SVG 精灵新增 `#i-sun` 与 `#i-moon` 两个线性图标，顶栏按钮随主题动态切换图标（浅色显示月亮、深色显示太阳），提示文案“切换为深色主题 / 切换为浅色主题”。
3. **设置页「界面与体验」可视化主题选择卡**：
   - 保留 `settingsLookHTML()` 输出 **恰好 2 张 `.settings-card`**（卡片一「外观与交互」、卡片二「性能与 Win7 兼容」，严格满足 `test_probe.js` 第 322 行 `settings-look-split-cards` 断言！）。
   - 在卡片一顶部渲染 `.theme-grid`（浅色预览卡 + 深色预览卡），点击卡片即时调用 `selectThemeCard(id)`，同步更新隐藏/联动的 `<select id="s_theme">` 值并触发 `previewTheme(id)` 与 `markSettingsDirty()`。
   - `<select id="s_theme">` 保留在 DOM 中（可置于紧凑行或视觉同步区，含 `light` / `dark` / `hc` 选项），确保 `test_probe.js` 第 453–460 行 `theme-dark-preview` / `theme-light-preview` 通过。
   - **文案清理**：删除原“与 GDI 暖纸 / 深色 / 高对比主题同源”和“使用同一套暖纸色板和珊瑚强调色”等过时文案。

---

## 3. 必修缺陷清单（实锤 Bug）

### 3.1 修复 `app.css` 中 7 个未定义 CSS 变量（第 3531–3650 行）

以下变量目前在 `:root` 中根本未定义，导致相关组件透明穿透、圆角与阴影失效，必须全部替换为正式语义令牌：

| 原未定义变量 | 正确替换令牌 | 受影响选择器 |
| :--- | :--- | :--- |
| `var(--bg-surface)` | `var(--surface-sunken)`（或按钮/卡片处 `var(--surface-raised)`） | `.side-search-btn`, `.md-fold-btn`, `.snav-filter`, `.snap-row` |
| `var(--bg-elevated)` | `var(--surface-overlay)` | `.session-search-results`, `.chat-findbar`, `.scroll-bottom-btn` |
| `var(--bg-hover)` | `var(--surface-sunken)` | `.ssr-item:hover`, `.md-fold-btn:hover` |
| `var(--r-sm)` | `var(--r-control)` | `.side-search-btn`, `.edit-resend-bar`, `.snav-filter`, `.snap-row` |
| `var(--r-md)` | `var(--r-card)` | `.session-search-results` |
| `var(--fs-xs)` | `var(--fs-sm)` | `.ssr-title`, `.snav-filter input`, `.snap-row` |
| `var(--shadow-md)` | `var(--shadow-2)` | `.scroll-bottom-btn` |

> **自检要求**：改造后执行 PowerShell 变量扫描脚本，确保 `app.css` 中未定义 CSS 变量数量严格为 **0**。

### 3.2 消除 3 处原生 `window.confirm()`（`app.js` 第 2460 / 2465 / 2470 行）
将 `pluginToggleForm`、`pluginUninstallForm`、`pluginRollbackForm` 中的 `window.confirm(...)` 全部改为调用现有统一异步模态框 `await openConfirmModal(title, message, okLabel)`（复用 `#confirmModal`，保持桌面应用一致性）。

### 3.3 修复浏览器自动化页复选框对齐（`app.js` `renderBrowser`）
`app.js` 第 2675 / 2676 / 2698 / 2699 行的 4 个复选框未套用 `.check` 样式且直接混排在 `.sgrid` 中，改为独立的复选区容器（`<div class="sgrid mt12"><label class="check">...</label>...</div>`），并将低频字段（自定义 Chrome 路径 `#b_exe`、本机 CDP 地址 `#b_cdp`、空闲超时 `#b_idle`）收进 `<details class="settings-advanced">` 折叠区（DOM ID 保持不变）。

---

## 4. 功能分类、信息架构与核心视图优化明细

### 4.1 统一商用级基础组件（`app.css` `@layer components`）
1. **分段标签栏（`.seg-tabs` / `.seg-tab` / `.seg-badge`）**：灰底圆角槽 + 白底/抬升激活胶囊 + 数量角标。
2. **统一语义状态徽标（`.status-pill` + `.is-ok` / `.is-warn` / `.is-bad` / `.is-accent` / `.is-muted`）**：圆角胶囊 + 6px 状态圆点，替换扩展/插件/自动化/MCP/研究页中的纯文本状态。
3. **表格横向滚动容器（`.table-wrap`）**：包裹所有 `.usage-table`，配置 `overflow-x: auto; border: 1px solid var(--border-subtle); border-radius: var(--r-control);` 与淡底表头，解决 1024×768 及 150% DPI 下多列表格撑破卡片问题。
4. **高级参数折叠区（`.settings-advanced`）**：原生 `<details>` 轻量化描边容器样式。
5. **设置双域分隔标题（`.snav-domain`）**：左侧带主色域标签 + 右侧 1px 延伸细线。

### 4.2 空态首页（`index.html` `#emptyHero`）—— 1024×768 一屏呼吸感
- Logo 缩至 `44×44`（移除 `filter: drop-shadow`，改为轻 `box-shadow`）；压缩纵向边距。
- 精简副标题为单行核心价值说明；删除冗长的 `.emptyhint` 段落（保留每个建议胶囊的 `title="单击填入，双击直接发送"`），并为 5 枚 `.emptychips` 按钮配齐语义 SVG 图标。
- `#heroActivity` 顶栏右侧增加一键「收起/展开」按钮（`toggleHeroActivity()`，状态尽力持久化 `win7h.hero.act.collapsed`），保持 `#heroActivity` 和 `#heroGrid` 节点及点击热力图跳 `usage` 的逻辑不变。

### 4.3 设置中心双域重分层（`index.html` `#settingsNav` + `app.js` `TOOL_SETTINGS`）
保留全部 18 个 `.snavitem[data-tab]`（不删减任何分区，100% 通过 `settings-tabs-count` 及逐 Tab 遍历探针），按两大域重新归类：

- **域一：系统偏好（统一顶部脏值徽标 + 「保存设置」按钮）**
  - **连接与模型**：`model`（模型与上下文）、`network`（网络与更新）
  - **安全与策略**：`perm`（权限与安全）、`auto`（**改名为「执行策略与钩子」**，消除与自动化命名冲突）、`budget`（预算与单价）
  - **外观与兼容**：`look`（界面与体验）
- **域二：工作台与运维（各分区配备精准专属 `sub` 副标题）**
  - **知识与项目**：`workspace`（工作区）、`knowledge`（资料库）、`research`（深度研究）、`sessions`（会话归档）、`compare`（并列比较）
  - **扩展与连接**：`extensions`（扩展与插件）、`browser`（浏览器自动化 — **专属副标题明确写“本页配置独立保存，保存后立即生效”，消除原“此分区无需保存”的自相矛盾！**）、`remote`（远程指挥台 — 卡片内加「修改端口与监听设置」按钮直达 `network`）
  - **洞察与运维**：`usage`（用量概览）、`diagnostics`（自检与诊断）、`notices`（通知与更新）、`tools`（关于与工具 — 删除“已纳入设置页统一管理”等开发日志口吻）
  - 可在域二顶栏或底部提供轻量快捷按钮直达 `showView('assistants')` 与 `showView('automation')`（不干扰 `.snavitem` 遍历探针）。

### 4.4 模型与上下文页分层（`app.js` `settingsModelHTML`）
将原单卡 13 字段拆为清晰两张卡：
- **卡片 1 · 端点与模型接入（核心必填）**：提供方、API Key（含免鉴权/清除 Key）、Base URL + 测试连接、模型 ID + 拉取/过滤列表、默认工作目录。
- **卡片 2 · 生成偏好与指令**：默认展示 温度（`#s_temp`）、思考强度（`#s_effort`）、用户全局指令（`#s_sysprompt`）；将 单次回复长度（`#s_maxtok`）、记忆窗口（`#s_ctx`）、工具定义档位（`#s_toolprofile`）、提示缓存（`#s_promptcache`）、工具轮数上限（`#s_maxrounds`）收敛进 `<details class="settings-advanced">` 中。
- **硬约束**：所有 `s_*` 控件仍保持在 DOM 中且 ID 不变，确保 `captureSettings()`、脏值 diff 与 `test_probe.js` 100% 兼容。

### 4.5 扩展中心 4 段 Tab 重构（`app.js` `renderExtensions` + `renderPluginSection`）
将原纵向 7 张大卡片收拢为 4 段 Tab（状态保存在内存变量 `extSubTab`，默认 `'market'`）：
1. `插件市场`（`pluginMarketCard` + 搜索 + 表格）
2. `已装插件 (N)`（已安装插件表 + 本地 ZIP 预览安装）
3. `技能与子代理 (N)`（技能表 + 子代理表）
4. `MCP 与设备 (N)`（MCP 服务表 + 安装模板 + 已配对设备）
- **实现硬约束**：4 个 Tab 对应面板容器均渲染在 `#extensionsContent` 中，非激活面板用 `hidden` 隐藏（**禁止销毁未激活面板的 DOM**），以保证 `test_probe.js` 第 211–218 行一次性断言 `skill-builtin-no-copy`、`plugin-market-entry`、`plugin-market-default-url`、`plugin-market-offline-empty` 全部通过，同时浏览器跳过隐藏面板的排版与绘制。
- 全部状态改用 `.status-pill`，全部表格包 `.table-wrap`。

### 4.6 自动化中心 3 段 Tab 重构（`app.js` `renderAutomationData`）
- 顶部保留精简的一行式「内网浏览器状态横幅」（状态徽标 + 登录内网 + 浏览器设置）。
- 下方拆为 3 段 Tab（内存变量 `autoSubTab`，默认 `'sched'`，非激活面板同样用 `hidden` 保留 DOM）：
  1. `定时任务 (N)`（排期构建器 + 模板按钮 + 定时任务表）
  2. `目录守护 (N)`（守护规则表单 + 守护表）
  3. `运行记录与队列 (N)`（最近运行表 + 任务队列 + 后台进程）
- 确保 `test_probe.js` 第 135–148 行对 `schedSpec` / `schedPrompt` / `watchPath` / `watchPrompt` / `watchPatterns` / `最近运行` 的断言 100% 通过。

### 4.7 助理与专家页筛选栏 + 分组版 `Ctrl+K` 命令面板
- `renderAssistants()` 顶部增加轻量 `.seg-tabs` 分类筛选（`全部` / `内置助理` / `自定义技能` / `子代理` / `连接器`），默认 `全部`（保证 `test_probe.js` 第 157–158 行 `assistants-page` 和 `assistants-cards >= 9` 一次通过）。
- `paletteCommands()` 为每条命令补充 `group` 字段（`快捷操作` / `工作台` / `系统设置`）；`renderPalette(q)` 在搜索词为空时渲染 `.palette-group` 分组标题，输入关键词时即时扁平过滤，确保键盘上下移动和 `test_probe.js` 第 342–355 行 `palette-*` 断言全部通过。

---

## 5. 静态校验与探针适配清单（防踩坑对照）

接手 Agent 改动完成后，需核对以下关键契约：

| 文件 | 关键检查项 | 本次适配说明 |
| :--- | :--- | :--- |
| `scripts/audit_ui.js` | Go 绑定、全部 `data-on*`、全部 `#i-*` 图标、`$(id)` | 新增 `#i-sun`、`#i-moon` 等精灵符号；不得残留未使用的死图标（否则报 warn）；所有新增 `data-onclick` 函数必须定义 |
| `internal/webchat/web/verify_ui.js` | 第 101 行 `.navitem 三个视图` | 同步更新为校验图标轨核心视图 `['chat', 'settings']`（因助理/自动化本次移出图标轨） |
| `internal/webchat/web/verify_ui.js` | 第 30–37 行 `!important ≤ 5`、无 10/11px 字号、无死类 | 严格遵守最小字号 `12px`（`--fs-micro`），不滥用 `!important` |
| `internal/webchat/web/verify_ui.js` | 第 57 行 `{{APP_LOGO}}` & `.brand-logo` & `.hero-logo` | 图标轨顶部保留 `<img class="brand-logo" src="{{APP_LOGO}}">`，空态保留 `.hero-logo` |
| `internal/webchat/web/test_probe.js` | 第 188 行 `settings-full-window` | `.side-rail` + `.side-drawer` 均在 `.side` 内，设置页隐藏 `.side` 自动通过 |
| `internal/webchat/web/test_probe.js` | 第 211–218 行 `extensions` 检查 | 4 段 Tab 用 `[hidden]` 隐藏非激活面板，不销毁 DOM，全部断言自动通过 |
| `internal/webchat/web/test_probe.js` | 第 322 / 453–460 行 `look` & `theme` | 保持 2 张 `.settings-card` 且保留同步的 `<select id="s_theme">` |

---

## 6. 文档同步要求（`AGENTS.md §2`）

完成源码修改后，**必须同步更新**：
- `docs/webview2-ui.md`：更新“页面布局”章节中关于 52px 图标轨 + 独立会话栏、全新 Studio Light / Studio Dark 双主力主题、设置中心双域分层、扩展 4 段 Tab / 自动化 3 段 Tab 与样式变量修复的描述。
- 如 `GUIDE.md` 中对界面左侧导航、主题切换有直接文字描述，同步校正对应段落。
- **不要改动** `CHANGELOG.md`、`docs/evidence-*`、`docs/win7-validation-*`。

---

## 7. 验证与验收步骤（必须全部跑通）

### 7.1 静态审计与 CSS 令牌完整性校验
```powershell
node scripts/audit_ui.js
node internal/webchat/web/verify_ui.js

# 检查 0 未定义 CSS 变量
$css = Get-Content -Raw internal/webchat/web/app.css
$defs = [regex]::Matches($css, '(--[a-z0-9-]+)\s*:') | ForEach-Object { $_.Groups[1].Value } | Sort-Object -Unique
$uses = [regex]::Matches($css, 'var\((--[a-z0-9-]+)') | ForEach-Object { $_.Groups[1].Value } | Sort-Object -Unique
$undef = $uses | Where-Object { $defs -notcontains $_ }
if ($undef) { throw "Undefined CSS vars: $($undef -join ', ')" } else { "CSS vars OK (0 undefined)" }
```

### 7.2 Go 静态检查与单元测试
```powershell
go vet -unsafeptr=false ./...
go test ./internal/webchat/...
```

### 7.3 双架构构建、272 项 WebView2 UI 探针与产物校验
```powershell
# 如有本地 Go 1.20.14 与 Fixed 109 运行时，执行完整便携打包与探针验证：
powershell -ExecutionPolicy Bypass -File build\build-release.ps1 -SkipInstaller -WebView2
python tools\verify_exe.py dist\WIN7Harness-amd64.exe
python tools\verify_exe.py dist\WIN7Harness-386.exe
powershell -ExecutionPolicy Bypass -File scripts\webui_probe.ps1 `
  -Exe .\dist\WIN7Harness-amd64.exe `
  -Runtime .\dist\WebView2\109.0.1518.78\x64 `
  -ProbeHome $env:TEMP\win7h-probe `
  -Report $env:TEMP\win7h-probe\report.json
```

### 7.4 人工视觉回归检查表
- [ ] **浅色（Studio Light）与深色（Studio Dark）**：顶栏一键互切，图标随太阳/月亮变化，设置页可视化主题卡与下拉框同步。
- [ ] **极窄图标轨检查**：上方仅见品牌 Logo + 会话图标，最下方仅见设置图标，无多余图标，悬停提示准确。
- [ ] **会话栏检查**：顶行「收起 + 会话 + 更多 + 主色新建」，一体化搜索栏 + 内嵌「全文」，底行归档与可点击模型状态条。
- [ ] **7 个修复组件检查**：全文搜索结果框、Ctrl+F 查找条、浮动「回到底部」按钮、长代码折叠条、设置侧栏过滤框、工作区快照行均具备完整底色、圆角与对比度。
- [ ] **1024×768（100% / 125% / 150% DPI）与窄窗（≤760px）**：空态首屏无溢出、表格不撑破卡片、窄窗抽屉滑出正常。
- [ ] **VM 低资源模式**：开启后零动画、零阴影、Tab 切换流畅无闪烁。
- [ ] **弹窗一致性**：插件启用/卸载/回滚均弹自定义 `#confirmModal`，无原生 `window.confirm`。

---

## 8. 交付与版本控制约束
- **严禁**自动运行 `git commit` 或 `git push`，所有变更保留在本地工作区等待项目负责人验收。
- 在最终汇报中明确列出：修改文件清单、同步更新的文档清单、各项自动化验证命令的实际结果，以及任何遗留风险说明。

---

## 9. 执行记录（2026-12-21 复核）

- **实现现状**：本规格主体已在 1.0.0 基线中落地（`scripts/audit_ui.js` 0 致命、`verify_ui.js` 118 通过 / 0 失败），随后又按实际使用迭代了部分导航与设置布局：设置中心为扁平 9 项、助理/专家并入扩展与插件页、图标轨增加常用入口、自动化中心 4 段（含内网浏览器）。2026-12-21 UI 精修保持原有暖橙强调色，将设置中心与 Sheet 改为居中对话框、平铺分组行、白底细边框控件与描边危险按钮，并修正插件市场空态与自动化页复选对齐。当前行为以 `docs/webview2-ui.md` 为准，不回退后续优化。
- **本次复核修复**：`internal/webchat/web/app.css` 的 `.sq-btn` 使用了未定义变量 `var(--surface)`，改为 `var(--surface-raised)`；CSS 未定义变量扫描为 0。
- **自动化验证**：
  - `node scripts/audit_ui.js`：致命 0、待确认 2（`Bind("send")` / `Bind("probeEndpoint")` 为历史绑定）；
  - `node internal/webchat/web/verify_ui.js`：通过 118 · 失败 0；
  - `go vet -unsafeptr=false ./...`：通过；
  - `go test ./internal/webchat/... -count=1`：通过；
  - Win11 宿主 WebView2 Fixed 109.0.1518.78 UI 探针：amd64 334 项 / 0 失败，386 334 项 / 0 失败；
  - Win7 Ultimate SP1 x64（QEMU TCG 虚拟机，1024×768 / 32 位色、`WIN7H_DISABLE_GPU=1` 软渲染）：amd64 与 386（WOW64）UI 探针均 **334 项 / 0 失败**；`win7_validation.ps1 -BrowserSmoke` 双架构 `win7_verified=true`（amd64 自检 87/0/2，386 自检 75/0/14，Chromium 109.0.5414.0 冒烟通过），证据见 `docs/archive/validation/win7-validation-20261221.md` 与 `docs/webview2-ui.md`。
- **慢速 Win7 兼容加固**：`test_probe.js` 的 `page-loaded`、分组/审批箭头过渡、自动化中心渲染断言改用 `waitFor` 轮询；`scripts/win7_ui_probe.ps1` 新增 `-TimeoutSec`（默认 600 秒）并修正报告顶层 `ok` 解析。
