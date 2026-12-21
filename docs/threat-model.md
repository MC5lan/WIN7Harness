# WIN7Harness 威胁模型

适用范围：v1.0.0（2026-12-16），Windows 7 SP1 x86/x64，单用户桌面环境；完整包包含静态 Go exe 与随包 WebView2 Fixed 109 Chromium 运行时，不是单文件/零依赖。GDI 回退已移除，运行时缺失时 GUI 不能启动。

这份文档描述**信任边界、攻击者能力和现有缓解**，不是安全认证。已知缺口见
[known-limitations.md](known-limitations.md)。

## 1. 资产

| 资产 | 位置 | 泄露/破坏后果 |
|---|---|---|
| 模型 API Key | `config.json`（标准模式 DPAPI；便携模式 U 盘密码 + AES-256-GCM） | 被盗刷模型额度；若 Key 有额外权限，影响供应商侧资源 |
| 会话、附件、快照、journal | `sessions/`、`data/` | 源码、命令输出、路径、可能的凭据片段泄露 |
| 工作区源码与未提交改动 | 用户指定的工作目录 | 被模型/命令误改、删除或外传 |
| 更新签名私钥 | 仓库外，构建机/发布者保管 | 可签发恶意更新 |
| 远程指挥台配对码/token | 内存 + 用户手机 | 局域网内提交指令、查看会话、审批 |
| MCP 凭据/环境变量 | 配置或 MCP 进程环境 | 第三方服务访问权 |
| 崩溃报告/诊断包 | `data/crash/`、导出目录 | 路径、日志尾部、会话片段泄露 |
| WebView2 Fixed 109 运行时 | 程序目录 `WebView2/109.0.1518.78/` | 被替换/注入会控制界面；109 无持续安全更新 |
| 插件代码与配置 | `plugins/<id>/<version>/`、`config.json` | 插件以当前用户权限运行；恶意插件可读写文件/联网/起进程 |
| 浏览器登录态 | `browser-profile/`、`browser-downloads/` | 内网 Cookie/会话与受控下载文件泄露 |
| 长期记忆 | 用户级：本机数据目录 `user-memory.md`；项目级：`.harness/memory.md` | 模型笔记可能含误记的敏感信息；用户级记忆跨项目注入后续会话，存在跨项目泄露或投毒风险 |
| 桌面画面、控件树与剪贴板 | 当前用户桌面、其它程序窗口、系统剪贴板 | 可能含密码/聊天/文档等敏感内容；截图与控件内容会发往模型服务，写剪贴板会覆盖原内容 |

## 2. 信任边界

| 边界 | 输入来源 | 默认信任级别 | 主要控制 |
|---|---|---|---|
| 模型输出 | 模型服务 | 不可信 | 工具准入、Policy、确认弹窗、plan 模式 |
| 仓库内容 | 当前工作区源码、`AGENTS.md`/`CLAUDE.md`、`.harness/skills` | 不可信（除非用户信任该仓库） | 项目文档/技能只作为提示材料；写前 stale 校验；路径守卫 |
| 网页内容 | `web_fetch` / `web_search` | 外部不可信 | 结果标记 `external` 并套不可信内容边界；仍可能提示注入 |
| MCP 服务 | 本地命令或远程 HTTP/SSE | 外部不可信 | 环境变量白名单、输出预算、Job/进程树回收；不是沙箱 |
| 本地 hooks | 用户配置中的任意命令 | 等同本机代码执行 | 仅用户配置可加；pre_tool 非零退出可阻断 |
| WebView2 运行时 | 随包目录，不是系统 Evergreen | 第三方冻结组件 | 只加载本地内置页面（COM 级 `NavigationStarting` 仅允许 `about:blank`，`NewWindowRequested` 强制 `Handled` 且仅 `http(s)` 交系统浏览器）；安装包哈希校验 |
| 工具插件 | 本地 ZIP、市场签名索引 | 外部不可信 | 索引签名、整包 SHA256、作者公钥、权限告知、生命周期守卫；**不是沙箱** |
| 浏览器自动化 | 白名单内网页面/CDP 宿主 | 外部不可信 | 独立 `browser-profile`、域名白名单、只读/交互策略、受控下载；不是网络沙箱 |
| 长期记忆 | 用户级/项目级记忆文件（模型写入或用户手动管理） | 不可信资料（model-notes） | 仅作为资料注入，不能覆盖系统指令；写入需确认并拒绝常见密钥/口令形态；用户级跨项目共享需用户知情，可在「设置 → 跨会话记忆」逐条编辑/删除/清空；自动沉淀默认关闭，开启后对话摘录会发往模型服务并静默写入候选记忆；明文不加密 |
| 桌面控制 | 当前用户桌面上的屏幕画面、UIA 控件树、剪贴板文本（来自其它程序） | 外部不可信 | `desktop_uia`/`desktop_clipboard` 结果标记 `external` 并套不可信内容边界；只读观察（截图、`tree`/`get`、读剪贴板）与写操作（鼠标、窗口、控件动作、写剪贴板）按 action 区分审批，plan 模式全部拒绝；以当前用户权限运行，不操作安全桌面；不是 OS 沙箱 |
| 更新清单 | GitHub Releases / 自建 `latest.json` | 需签名验证 | Ed25519 + TUF-lite 字段；未注入公钥的开发构建不验签 |
| 远程指挥台 | 局域网手机浏览器 | 需配对 token | 6 位配对码、5 分钟过期、失败锁定、Bearer token、可选 HTTPS |
| 同机其他进程 | 同一 Windows 用户 | 操作系统用户边界 | 无额外进程隔离；同用户可读 `sessions/` |

## 3. 攻击者能力

假设攻击者可以：

- 修改用户打开的仓库（源码、README、`AGENTS.md`、`.harness/skills`）；
- 控制网页、搜索结果、MCP 服务端或 MCP 返回内容；
- 向模型输入提示注入，诱导其调用工具；
- 在局域网内尝试配对/爆破远程指挥台；
- 在供应链上替换依赖、MCP 包、插件包/索引或更新文件（但不能拿到更新私钥时，签名校验应拦住）；
- 发布恶意插件或篡改私有插件源；
- 在内网页面/登录态中注入内容或诱导浏览器自动化提交；
- 以同一 Windows 用户身份运行本地程序，读取用户目录。

不假设攻击者默认拥有：管理员/ SYSTEM、内核、物理接触、模型供应商内部、更新私钥。

## 4. 典型攻击链

1. **恶意仓库 → 提示注入 → 执行命令**
   仓库里的注释/文档要求模型“运行这条命令/读取这个文件”。模型可能照做；Policy 的确认是最后一道闸，但用户可能习惯性点“允许”。
2. **恶意 MCP → 工具输出注入 → 二次调用**
   MCP 返回内容里夹带指令；工具输出被标记为外部内容，但模型仍可能把它当任务。
3. **恶意更新 → 替换二进制**
   攻击者篡改 `latest.json` 或下载文件；没有私钥时 Ed25519 验签应失败。若私钥泄露或用户使用未注入公钥的开发构建，信任链失效。
4. **远程台 token 泄露 → 提交指令/审批**
   手机丢失、token 被截屏或 HTTP 明文嗅探；默认允许手机端审批高危确认，威胁面比“只能看状态”更大。
5. **同机低权限进程 → 读取会话**
   `sessions/` 是普通用户文件；DPAPI 只保护 API Key，不保护会话正文、journal 和快照。
6. **恶意插件/索引 → 以用户权限执行**
   插件不是沙箱；清单签名只覆盖 `harness-plugin.json`，代码依赖索引整包 SHA256、审核和用户判断。市场默认无官方源时，私有源配置错误或只装本地 ZIP 都会绕过运营审核。
7. **内网页面/登录态 → 浏览器自动化越权**
   自动化宿主使用独立 profile；域名白名单、只读/交互策略和受控下载是主要边界。跨域 iframe、Canvas 图表、自签证书内网仍可能暴露或误判内容。
8. **恶意桌面内容/剪贴板 → 提示注入 → 桌面操作**
   其它程序窗口文字、UIA 控件树或剪贴板内容夹带指令；这些输出按外部不可信资料包装，鼠标、窗口、控件动作与写剪贴板需用户确认，plan 模式拒绝。用户误点允许、auto 模式或截图中的视觉诱导仍可能让模型操作本机界面。

## 5. 现有缓解

| 控制 | 实现位置 | 能挡住什么 | 挡不住什么 |
|---|---|---|---|
| 权限策略 | `internal/policy/policy.go`、`internal/agent/engine.go` | deny 优先、高危命令强制确认、plan 模式只读、子代理白名单 | 用户误点允许；策略配置过宽；命令实际效果与文本不一致 |
| 路径守卫 | `internal/core/guard.go`、`internal/tools/fs.go` | 工作区越界确认、系统目录拒绝、UNC 确认、junction/符号链接解析、大小写冲突 | 子进程自己访问任意路径；TOCTOU；用户确认后越界 |
| stale 守卫 | `internal/tools/stale.go` | 读过又被外部改的文件，写前要求重读/确认 | 从未读过的文件；重启后基线丢失；确认后的二次改动窗口 |
| 命令风险分级 | `internal/core/guard.go`、`internal/tools/exec_guard.go` | 明显破坏性命令、解释器、编码执行、全盘搜索 | 变量拼接、别名、编码串、写脚本再执行等绕过；不是 AST/沙箱 |
| 子进程限额 | `internal/tools/exec_windows.go`、`internal/sandbox` | Job Object 内存/进程数/优先级 + 总用户态 CPU 时间上限；MCP/LSP 也挂限额 Job；超时/停止杀进程树 | CPU rate control（Win7 不支持）；瞬时多核占用；子进程文件/网络权限 |
| 受限令牌 | `internal/sandbox` + tools/lsp/mcp | 新配置默认 `restricted` 去最高权限；`low` 追加 Low IL；创建失败回退普通子进程 | 覆盖 run_command/run_tests/后台 task/MCP/LSP，hooks 走命令执行；Low IL 不能写普通工作区；没有 ACL、网络出口控制或 AppContainer |
| 不可信内容标记 | `internal/agent/engine.go`、MCP/webfetch | 外部工具输出套边界，降低提示注入优先级 | 模型仍可能遵从注入；项目源码注释不全是 external |
| 密钥保护 | `internal/core/secret_windows.go`、`portable_secret.go` | 标准模式 DPAPI；便携模式 PBKDF2+AES-256-GCM | 会话/日志加密；同用户进程读取解密后的内存；密码弱 |
| 更新验签 | `internal/update/update.go`、`cmd/updatesign` | Ed25519 签名、`not_after`、`min_version`、`sequence`；注入公钥后拒绝 v1-only | 私钥泄露；构建机被控；未注入公钥的开发构建；无 Authenticode |
| 远程台 | `internal/remote/` | 局域网监听、配对码过期/失败锁定、Bearer token、可选自签 HTTPS | 默认 HTTP 可被同网嗅探；手机审批默认开启；token 有效期 7 天 |
| MCP 环境隔离 | `internal/mcp/client.go` | 只继承 PATH/SystemRoot 等基础变量；显式 Env 才额外传入 | MCP 进程仍可读工作区/网络；npx/uvx 供应链 |
| 插件安装/签名 | `pkg/plugin/`（客户端）；官方索引/信任根/发布工具已迁至 `zarakane1337-arch/WIN7Harness-Official-Plugins` | 严格清单、ZIP 路径校验、清单 Ed25519、索引签名、整包 SHA256、同 ID 公钥变更确认 | 插件代码仍以用户权限运行；本地无索引安装不校验整包；官方静态索引与审核后台随插件仓库迁出，病毒扫描引擎与审核运营仍属部署配置 |
| 浏览器自动化隔离 | `internal/browser/`、`internal/tools/browser.go` | 独立 host/profile、域名白名单、只读/交互策略、受控下载目录、受控登录窗口 | 不是网络沙箱；跨域 iframe/Canvas 限制；恶意内网页面仍可能诱导操作 |
| 桌面控制信任边界与审批 | `internal/tools/desktop*.go`、`internal/win32/desktop.go`、`internal/win32/uia.go`、`internal/agent/perm.go` | UIA/剪贴板输出标 `external`；只读观察与写操作按 action 走 `NeedsApproval` 与 Policy 确认；plan 模式拒绝；Win32/UIA 走 `pcall` 与 STA 线程 | 以当前用户权限仍可操作任意同用户窗口；用户误点允许/auto 模式；屏幕画面、控件树会发往模型服务；不防同用户恶意进程 |
| 崩溃/恢复 | `internal/session/journal.go`、`internal/agent/turnlog.go` | 本地崩溃报告；轮次日志回放已完成工具结果 | 日志本身含敏感内容；无远程遥测；`/goal` 子代理不写详细日志 |

## 6. 非目标

- 默认不是病毒/EDR/沙箱；新配置默认 `/sandbox restricted`，仍只是受限令牌，不是 AppContainer，不能安全执行“未知但用户批准”的任意命令。
- 不防管理员、SYSTEM、内核驱动、物理接触、键盘记录。
- 不保证多用户隔离；同一 Windows 用户可读会话、快照、日志。
- 不防模型供应商作恶或模型被投毒；只限制模型能调用的本地能力。
- 不防 Go 工具链、编译器、Git、MCP 包等上游供应链被替换。
- 不提供匿名遥测、云端审计或集中策略管理。

## 7. 报告

安全问题请走 [SECURITY.md](../SECURITY.md) 的 GitHub Security Advisories，不要在公开 Issue 贴 Key、会话正文或完整配置。
