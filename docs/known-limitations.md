# 已知限制

对应 v1.1.0（2026-12-21；含 2026-12-22 未发布改动）。这里列的是**当前实现事实**，不是待办愿望；威胁模型见
[threat-model.md](threat-model.md)。

## 安全边界

| 限制 | 影响 | 现状/建议 |
|---|---|---|
| Windows 7 已停止支持 | 系统、TLS 根证书、浏览器内核都没有新补丁 | 不要把 Win7 当作可安全暴露在公网的客户端；高风险场景用隔离 VM/独立用户 |
| Go 工具链固定在 1.20.14 | 这是最后支持 Win7 的 Go 版本，`govulncheck` 会报出若干标准库已知问题（后续版本才修复） | 继续支持 Win7 就无法升级；`x/net`、`excelize` 已升到仍兼容 Go 1.20 的最高版本（v0.35.0 / v2.9.0），更新的修复版本要求 Go 1.23+。不要把本程序当作安全边界，高风险场景用隔离 VM/独立用户 |
| WebView2 Fixed 109 已冻结 | UI 使用随包 Chromium 109，不能获得持续安全更新；完整包不是零依赖/单文件 | 只加载内置本地页面，禁止外部导航；不要把它当通用浏览器；高风险场景放隔离 VM |
| 完整包体积较大 | 随包 x64/x86 运行时，下载约 0.7 GB、安装约 0.9 GB；缺少运行时 GUI 无法启动 | 预留磁盘空间；从官方 Release/安装包获取完整目录，不要只复制 exe |
| 默认受限令牌不是 OS 沙箱 | 新配置默认 `restricted`：子进程去掉最高权限，但仍以当前用户运行，可读写工作区外文件、访问网络 | 只打开可信仓库；不可信任务放 VM/低权限用户。`/sandbox restricted|low` 覆盖命令、后台任务、MCP、LSP，hooks 走命令执行；`low` 不能写普通工作区；没有 ACL/网络出口控制 |
| 命令风险是启发式 | `guard.go` 的关键词/分段判断、`exec_guard.go` 的少量规则可被变量拼接、别名、编码、写脚本再执行绕过 | 高危任务逐条看命令；不要把 `auto` 当安全模式 |
| CPU 限额是总量而非速率 | Job Object 设 `PerJobUserTimeLimit`（命令/后台任务按超时折算，MCP/LSP 宽限 4 小时）；Win7 不支持 Job CPU rate control | 总 CPU 时间超限会终止整棵进程树；瞬时吃满多核不受限，仍靠 `timeout`/手动停止 |
| 没有网络出口控制 | 模型可通过 `run_command`、MCP、web 工具任意外联 | 企业环境用防火墙/代理/断网机；不要把 Key 和敏感仓库放在可外联的同一环境 |
| 目录 ACL/WFP 未做 | 受限令牌只去权限/可加 Low IL，不收紧目录 ACL，也不按进程做网络规则 | 见 [threat-model.md](threat-model.md) 的非目标 |
| 路径守卫不是子进程边界 | 文件工具会解析 junction/符号链接、拦截越界；但 `run_command` 启动的程序不受此限制 | 不要用“文件工具安全”推断“命令安全” |
| 写前 stale 校验有作用域 | 只跟踪本进程内 `read_file` 读过的文件；重启后基线丢失；未读过的文件不拦；确认后仍有 TOCTOU 窗口 | 重要改动前重新读文件；不要把 stale 当原子事务 |
| 删除只做确认/快照 | `delete_path` 在确认框中提示 stale，但仍由用户决定；删除后靠快照 `/undo` | 删除前确认路径；不要把回收站当备份 |

## 数据与恢复

| 限制 | 影响 | 现状/建议 |
|---|---|---|
| API Key 加密 ≠ 数据加密 | DPAPI/AES-GCM 只保护 Key；`sessions/`、journal、快照、日志是普通文件 | 共享机器/打包诊断前清理 `data/`；U 盘用 BitLocker/VeraCrypt |
| 便携模式密码只保护 Key | 会话正文、路径、工具结果不加密 | 丢失 U 盘按数据泄露处理，轮换 Key |
| journal 含完整工具参数/结果 | 可能包含源码、命令输出、路径，甚至用户误贴的凭据 | 不要把 `sessions/*.turn.jsonl` 当脱敏日志外发 |
| 会话文件含思考过程 | `webui-sessions/*.json` 保留模型 reasoning 全文（重开会话与 `/export` 需要），可能包含模型复述的敏感上下文；journal 只记长度摘要，不记全文 | 共享机器/打包诊断前清理 `data/`；不要把会话文件当脱敏日志外发 |
| 详细 journal 只覆盖主 Agent | `/goal` 的子代理循环不写 `turn.jsonl`；崩溃恢复只覆盖 `Send`/`Retry` | 长任务优先用普通对话；`/goal` 崩溃后按核心 journal 提示重查 |
| 恢复不是硬保证 | 已完成工具结果会回放；中断的调用标“结果未知”，模型仍可能重试写操作 | 恢复后先看 diff；stale 守卫只能降低不能消除重复写风险 |
| 崩溃遥测仍不完整 | 有本地 `data/crash/` 文本报告和 minidump（Windows），但没有自动上传 | minidump 可能含内存片段，默认只留本机；需要时手动导出诊断包，不要公开上传 |
| 日志可能截断 | 工具输出预算/上下文压缩会截断长输出；journal 记录的是回灌模型的摘要 | 需要完整输出时重定向到文件再 `read_file` |
| 日志脱敏是启发式 | `Logf`、`LogTail`、诊断包、崩溃报告会对常见凭据形态（`sk-`/`ghp_`/Bearer/Authorization/key=value/JSON 字段/URL userinfo 等）做脱敏，诊断配置 API Key 完全打码；但无法识别所有自定义格式的敏感值，日志/会话仍可能包含源码、路径、命令输出或用户内容；日志运行期超过 2MB 自动轮转并只保留 1 份备份（`harness.log.1`） | 不要把日志/诊断包/会话文件当脱敏数据公开外发；共享机器前清理 `data/`；遇到新凭据格式请补充脱敏规则 |
| 会话历史采用追加式 JSONL | 元数据在 `<id>.json`（含 `message_count`）与 `.meta` 侧车，消息追加到 `<id>.jsonl`；截断/编辑/重生成/压缩或旧内联布局迁移时整份原子重写消息日志，图片外置到 `.assets` 并在重写或删除会话时回收孤儿资源；崩溃留下的半截尾行/损坏行加载时会被跳过并在下次保存修复；统计/标题等元数据仍是整份小文件重写 | 不要在手工程序运行时修改 `data/webui-sessions` 下的文件；需要手工恢复时先备份整个目录 |

## 更新与分发

| 限制 | 影响 | 现状/建议 |
|---|---|---|
| 更新信任根自持 | Ed25519 公钥由构建注入；私钥/发布流程在同一项目维护者手里 | 保护私钥/构建机；关键环境固定版本并核对 SHA256 |
| 更新/插件下载依赖镜像站 | 软件更新（清单/GitHub API/校验文件/更新包）与官方插件索引、插件包默认按 github.akams.cn 代理列表的多线镜像前缀（`github.tbap.top` 优先，最后保留 `gh-proxy.com`）逐级尝试、GitHub 直连兜底；镜像站与 GitHub 都不可达时更新检查和官方市场会失败 | 网络受限时稍后重试，或在设置里手动填可用清单/私有索引/导入本地更新包；签名与 SHA256 校验不变，私有源不会发给镜像站 |
| 无 Authenticode | Windows 不会显示受信任发布者；SmartScreen/企业策略可能拦截 | 商业分发前购买证书并签名；不要只看文件名 |
| 无灰度/强制回滚服务 | 更新失败靠本地替换脚本/健康标记回滚 | 保留旧版本；发版前在 Win7 真机验证 |
| GitHub Actions 不直接跑 Win7 | CI 跑 windows-2022 + 386 单测；Win7 runner 不受官方稳定支持 | 用 `scripts/win7_validation.ps1` 在 Win7 SP1 真机/VM 定时跑 selftest（可选 bench），归档 `win7-validation.json/md`；不要用 Win10 结果代替 |

## 远程与集成

| 限制 | 影响 | 现状/建议 |
|---|---|---|
| 远程台默认 HTTP | 可选自签 HTTPS；同网嗅探可看到配对/会话流量 | 只在可信局域网开；开 HTTPS 或走 VPN；不用公网端口映射 |
| 手机审批默认开启 | 高危确认可由手机端批准，不再保证“必须回到电脑” | 不需要时执行 `/remote approval off`；手机丢失立即吊销设备/关远程 |
| token 7 天有效 | 配对后 token 在内存中保留 7 天（重启丢失）；吊销设备会同步作废内存 token | 不在共享手机/浏览器保留；定期关远程；手机丢失立即吊销设备 |
| 手机端页面随桌面端设置 | 手机端语言按请求头 `Accept-Language`（`zh*` 中文，其余英文），主题跟随桌面端（浅色/深色/高对比）；事件断线重连依赖 `epoch`/`max_seq` 游标，电脑端重启后旧游标作废并从新 epoch 续传，停机期间的事件不会补发 | 需要最新完整状态时刷新手机页/重新进入会话；电脑端需保持运行 |
| MCP 是任意代码 | 本地 `command`/`npx`/`uvx` 以当前用户运行；远程 MCP 可返回恶意内容 | 只连可信 MCP；固定版本/锁定包；不要把 MCP 当沙箱 |
| MCP 环境白名单不等于隔离 | 只继承 PATH/SystemRoot 等基础变量；显式 `env` 仍可传凭据 | 不要给 MCP 传长期高权限 token；按最小权限配置 |
| hooks 是本地代码执行 | `config.json` 的 hooks 可运行任意命令；pre_tool 可阻断 | 把配置当代码审查；不要加载不可信配置 |
| 项目技能/AGENTS.md 可注入 | `.harness/skills`、`AGENTS.md`/`CLAUDE.md` 会进入提示词 | 打开陌生仓库先看这些文件；不要盲目信任项目级技能 |
| 远程台能力有限但不为零 | 可提交指令、查看会话/状态、停止/计划/审批；不能直接改配置/调工具 | 按“半可信操作员”对待手机端 |

## 插件系统

| 限制 | 影响 | 现状/建议 |
|---|---|---|
| 插件不是沙箱 | 插件以当前用户权限运行；`permissions` 只用于告知，不会阻止它读写工作区外文件、访问网络或改注册表 | 只安装可信来源；高风险插件放隔离 VM/低权限用户；不要把权限声明当运行时限制 |
| 清单签名不覆盖代码 | Ed25519 只签 `harness-plugin.json`；代码和资源由索引固定的整包 SHA256 覆盖 | 本地无索引安装会显示“清单已签名 / 整包未校验”；市场安装依赖索引签名与审核 |
| 官方市场运营仍有缺口 | 官方签名索引、插件源码与发布/审核工具已迁至官方插件仓库 `zarakane1337-arch/WIN7Harness-Official-Plugins`，索引里已发布 csv-tools、hash-verify、image-tools、json-tools、log-analyzer、pdf-tools、text-encode 等插件；病毒扫描引擎、审核人力与对外 SLA 仍属运营配置 | 市场安装依赖索引签名与人工审核；高风险插件先在隔离环境验证 |
| 依赖一键安装有边界 | 市场预览可一键安装缺失依赖、启用已安装依赖；但版本不满足、跨索引源、依赖环仍会拒绝，需要手动升级/回滚或换源 | 尽量使用同一索引源、版本兼容的依赖图；失败时看预览里的具体原因 |
| 运行时只检测不安装 | 插件声明的 Python/Node 等外部运行时缺失时只报错，不会自动下载或改 PATH | 插件作者优先自带 exe；用户按提示手动安装运行时 |
| 运行中拒绝生命周期操作 | 会话或后台任务运行时，启用/禁用/升级/回滚/卸载会被拒绝；没有热切换 | 等任务结束后再操作；安装本身可以在运行中进行 |
| WASM 插件仍是实验性 | `mcp.command` 以 `.wasm` 结尾时由 `--wasm-host` 在 wazero v1.7.3 WASI 沙箱运行；默认无文件系统/网络/环境变量（仅透传清单声明的 `mcp.args` 与 `mcp.env` 键值，env 值不进命令行）。已有 `harness.log/read_file/write_file/http_get/config` 显式能力（默认关闭，读写限工作区，HTTP 需 `mcp.http_hosts` 白名单）；安装预览和启用确认会展示能力与声明的 env 键，已装插件可逐项授予/撤销。能力宿主函数有调用预算（`--max-host-calls`，默认 10000）与累计写入预算（`--max-write-mb`，默认 64 MiB），函数调用预算 `--max-wasm-calls` 默认 2,000,000（0 关闭监听）；写前备份记录 manifest（含新建文件），由主进程在调用结束后导入会话 `/undo`；仍没有指令级燃料上限：函数预算按 guest 函数调用次数计，单函数内紧循环只靠墙钟超时终止 | 只跑可信 WASM；需要强资源限制时不要依赖它；MCP stdio、能力函数、函数预算与 `/undo` 都有回归；Win7 SP1 v1.7.3 真机复验待 release gate |

## 能力与 UI

| 限制 | 影响 | 现状/建议 |
|---|---|---|
| 多会话并行的文件边界 | 每个会话有独立引擎、历史和运行态，可同时运行；默认仍共享工作区文件，两个会话改同一文件可能互相覆盖。会话右键可创建独立 git worktree 做隔离，但没有自动合并回主工作区的流程 | 并行会话尽量绑定不同工作分组/目录，或对需要的会话开启隔离；同一文件改动先看 diff；完成后在隔离目录提交再回主仓库合并 |
| 子代理并行有合并冲突 | 写子任务在隔离副本跑，按文件合并；同文件冲突另存 `.conflict` | 拆分文件边界；合并后看报告/diff |
| 模型协议差异 | 四种协议统一映射到同一工具/思考/用量模型，但各家能力不同：Anthropic 思考需要足够的 `max_tokens`，部分模型可能拒绝 `thinking`/`budget_tokens`；Gemini 原生协议仅内联 data URL 图片，不支持远程图片 URL；Responses/Anthropic 的提示缓存与思考字段不被网关识别时只剥离参数重试一次 | 在设置里选择与端点实际 API 一致的协议；失败时看诊断与上游错误并调整思考强度，或切换 OpenAI 兼容网关；详见 [COMPATIBILITY.md](COMPATIBILITY.md) |
| 长期记忆是明文笔记 | 用户级记忆保存在本机数据目录（纯文本、不加密、不随配置备份），项目记忆在工作区 `.harness/memory.md`（可能随仓库提交）；模型可能记错或写入过时信息，用户级记忆还会跨项目注入后续会话提示词，存在跨项目信息带出与投毒风险；密钥/口令拦截仅覆盖常见形态，不能保证识别所有敏感内容；每个作用域最多保留 500 条、超出丢弃最旧条目。动态召回按关键词/中文二元组评分匹配，不是语义向量检索；自动沉淀默认关闭，开启后每轮结束静默 15 秒会额外调用一次模型（计入会话 token 用量，可能产生误记或重复整理；子代理不触发） | 重要结论以代码和命令结果为准；不要把密钥、客户敏感信息或只属于单个项目的内容写入用户级记忆；自动沉淀按需开启并定期在「设置 → 跨会话记忆」检查、编辑、删除或清空；公开仓库前检查 `.harness/memory.md` |
| 上下文压缩仍有损 | 模型摘要 + 保留尾部；v2 增加确定性事实（文件/命令/失败/待办）。DeepSeek V4.1 已用真实 BPE 计数，其它模型仍是分语种估算 + 真实 `prompt_tokens` 校准 | 长任务关键结论写进文件/待办；不要依赖早期对话原文；口径见 [token-budget.md](token-budget.md) |
| 提示缓存只做尽力而为 | 前缀统计不等于网关一定命中 | 长会话关注成本；换模型/端点后缓存会失效 |
| 无障碍仍是浏览器级 | WebView2 自带可访问性，但未做 Win7 读屏专项回归；旧 GDI/MSAA 路径已删除 | 读屏用户先在目标 Win7 VM 实测；复杂操作仍需人工验证 |
| 高 DPI 受系统限制 | Win7 没有 per-monitor DPI v2；WebView2 页面随系统缩放 | 多显示器混合 DPI 可能模糊/错位；已在 96/120/144 DPI 做页面回归，仍需按具体场景反馈 |
| 全屏/托盘是窗口级行为 | 全屏只覆盖窗口所在显示器；托盘气泡受系统通知策略影响；托盘图标创建前点 X 仍会退出 | F11 切回；`WIN7H_FULLSCREEN=1` 开启启动全屏、`WIN7H_CLOSE_TO_TRAY=0` 关闭收托盘；不要把“收托盘”当后台服务保证 |
| 资料库与表格/办公文档支持 | 资料库、附件与 `read_file` 支持 UTF-8/GBK 纯文本、`.xlsx`（最多前 5 个工作表）、`.xls`（BIFF8）、`.docx`、`.doc`（Word 97-2003 正文文本）、`.pptx`、`.vsdx`、`.pdf` 文本层（零依赖原生提取；加密 PDF 支持 RC4/AES-128/AES-256 解密，带密码的由 `read_file` 传 `password`），`datatable` 支持 CSV(含 GBK)/JSON/JSONL/XLSX/XLS；`word_doc`/`excel_sheet`/`ppt_deck`/`visio_draw` 均以纯 Go 高标准 OOXML 引擎主写（支持主题、公式、原生图表、多版式、泳道与 SVG 预览），若本机安装 MS Office 或 WPS（`KWPS`/`KET`/`KWPP`），可通过轻量 COM 刷新目录/重算公式、导出 PDF/PNG 或读写旧版 `.doc`/`.vsd`（`low` Low IL 沙箱下禁止写入 Office 文件与调用 COM）；资料库/附件的带密码 PDF、扫描件 OCR、Word 6.0/95 与加密 `.doc`、旧版 `.vsd` 仍不直接解析 | 优先使用 `.docx`/`.doc`/`.pptx`/`.vsdx`/`.xlsx`/`.xls`/`.pdf`/`.csv`；使用办公文档生成与 COM 联动时保持沙箱为 `restricted` 或 `off` |
| 定时/守护任务需要程序在运行 | 关机或退出程序不执行；无人值守时默认拒绝未授权写操作 | 保持托盘运行；可为定时任务设置工作区内的“报告自动保存目录”放行 `.md`/`.csv`/`.txt` 落盘，或切换 `auto` 权限模式 |
| 浏览器自动化受白名单与登录态限制 | 依赖手工配置内网域名白名单与独立 `browser-profile` 登录态；支持同源 `iframe`、分体表格、受控下载（`browser_downloads`）与白名单自签 HTTPS 证书（可选开启），但跨域 `iframe` 与无 DOM 文字的纯图片/Canvas 图表仍受限 | 在“设置 → 浏览器自动化”配置白名单（支持拦截域名一键加白）、先手动登录一次并用“试抓页面结构”验证；登录态失效时重新登录即可 |
| WebView2 的 M2 能力缺口 | WebView2 对隔离 Context、跨域 OOPIF、closed shadow 不提供 M2 能力；调用隔离 Context、跨域 OOPIF 或显式 `closed=` 选择器返回 `unsupported_capability`，不会静默降级；普通选择器零命中仍按正常无匹配处理；仅 Chromium 109 主引擎提供完整 M2 能力 | 需要 M2 能力时显式使用 `browser.engine=chromium109`（x64）；不要在 Win7 x86 或 WebView2 上依赖这些能力 |
| M2 的 Win7 真机结论未验证 | M2 回归在 Windows 11 开发机 + Chromium 109 上通过（含 `-race -count=20`，峰值约 535.8 MiB 观察值）；尚未在 Win7 SP1 真机复验，不能据此宣称 Win7 4GB 达标或 NFR-9 达标 | 发布前在 Win7 SP1 x64 运行 `scripts\win7_validation.ps1` 并归档；x86 按 ADR-008 仅用于 WebView2 轻量场景 |
| M3 能力仅在 Chromium 109 声明 | M3 上传/下载/PDF 与全页/clip/缩放截图在 `chromium109` 声明能力位；WebView2/未声明引擎调用增强接口返回 `unsupported_capability`（fail closed），不会静默降级；默认当前视口失败截图保持兼容。M3 不提供 M5 设备仿真 API、M6 视觉回归/录屏或 M7 模型工具 | 需要 M3 能力时使用 x64 的 `browser.engine=chromium109` 与 `browser.mode=interactive`；本地文件仅操作 `DownloadsDir()` 或 `browser.allowed_local_paths` 内路径，用户下载/PDF/截图不会自动清理 |
| M3 的 Win7 真机结论未验证 | M3 真实 Chromium 109 E2E、cdp_probe 与 ST80/ST81 在 Windows 开发机通过（DPR=1/2、上传/下载/PDF/截图与敏感日志脱敏），但尚未在 Win7 SP1 真机复验；不能据此宣称 Win7 达标或 4GB 内存目标达标 | 发布前在 Win7 SP1 x64 运行 `scripts\win7_validation.ps1` 并归档（由 SPEC-019 release gate 负责）；x86 按 ADR-008 仍仅 WebView2 轻量场景 |
| M3 截图与 PDF 的环境边界 | 小数 DPR/元素小数坐标会按 CDP 像素取整，页面滚动条/固定定位元素可能造成 1px 或内容差异；PDF 字体与打印版式受本机环境与页面 CSS 影响；截图不做 baseline/视觉差异（M6），不录屏/不截取操作系统窗口 | 用固定整数尺寸 fixture、禁用动画并检查文件头/尺寸/关键区域颜色；需要视觉回归/录屏时等待 M6；关键版式在本机目标环境人工复核 |
| M4 能力仅在 Chromium 109 声明 | M4 HAR/路由 Mock/HTTP Auth/SW 控制/离线限速仅在 `chromium109` 声明（`CapabilitiesM4`）；WebView2/未声明引擎对全部 M4 接口与 `browser_har`/`browser_network` 调用返回 `unsupported_capability`（fail closed），不会静默降级。M4 不提供规则持久化（归 M7）、HAR 保留期清理（归 M6）、SW worker 列表/消息注入、表单登录自动化 | 需要 M4 能力时使用 x64 的 `browser.engine=chromium109`（Win7 x86 仅 WebView2）；规则/凭据/仿真状态为 Context 会话级、重启失效；Mock/改写/Auth/SW bypass/unregister/离线/限速在只读模式被拒绝（`read_only` + 审计），只有 allow/block、HAR 采集导出、恢复 neutral/bypass=false 与清理允许 |
| M4 的 Win7 真机结论未验证（deferred: release gate） | M4 单测/工具/fixture 测试与 CI run `50708937053`（Chromium 109.0.5414.0，`e2e-browser` 158 用例 0 skip）已通过，五组 `TestM4E2E*` 与 ST82/ST83 真机路径均已实跑通过（单轮）；`TestM4 -race -count=20` 已于 run `50756251492`（`[stability]` 提交，GitHub Actions windows-2022 + Chromium 109.0.5414.0 + MinGW gcc）通过：20/20、0 skip/0 fail/无 race，634,298 ms；Win7 SP1 真机未复验，不能据此宣称 Win7 达标或 4GB 内存目标达标 | 发布前在 Win7 SP1 x64 运行 `scripts\win7_validation.ps1` 并归档（SPEC-019 release gate，ADR-006）；需要复跑稳定性时用含 `[stability]` 的提交触发 e2e job 条件步骤（约 36 分钟） |
| M4 HAR 与调试产物的边界 | HAR 显式 start/stop、作用域单 page（含其 OOPIF）、默认 entries 上限 5000、响应体单条 1 MiB 截断（`_w7hTruncated`），二进制 base64；生成时脱敏 Authorization/Cookie/Set-Cookie/token/secret/password 等字段，不提供保留原文开关；不负责 HAR 自动清理/失败自动归档 | 需要复现网络问题时先 `browser_har action=start` 再操作页面，`action=stop` 后 `action=list` 查询或 `action=export` 到白名单路径；导出不含真实凭据，但 HAR 仍可能含业务数据，按敏感资料保管 |
| M4 网络行为的时序与边界 | 路由/Mock/Auth/SW/离线限速依赖 CDP Fetch/Network/ServiceWorker 域，SW 注册与限速断网生效存在异步时序；HTTP Auth 凭据仅内存绑定当前 Context 且同 realm 最多自动应答 3 次后放行 401（防错误凭据死循环）；`rewrite_url` 相对路径按原请求 URL 解析，pattern 对完整 URL 匹配（`**/api/**` 或完整 URL） | 涉及 SW/离线/限速用例使用独立隔离 Context 并在结束恢复 neutral/unregister 清理；错误凭据场景预期页面落入 401；Mock/改写规则按注册序首条命中，清空用 `route_clear` |
| M5 能力仅在 Chromium 109 声明 | M5 Cookie/WebStorage/storageState/设备仿真/权限在 `chromium109` 声明 `CapabilitiesM5`；WebView2/未声明引擎对全部 M5 接口与 `ContextOptions` 新字段返回 `unsupported_capability`（fail closed）。M5 不新增模型工具（`browser_storage`/`browser_emulate` 归 M7），不提供完整 Playwright device registry、不映射 `Browser.PermissionType` 全量权限、不做 Cookie Partitioned/CHIPS 专用建模 | 需要 M5 能力时使用 x64 的 `browser.engine=chromium109`；权限仅支持 `geolocation`/`notifications`/`clipboard-read`/`clipboard-write`；设备预设仅 `iphone-13`/`pixel-5`/`win7-small` |
| M5 的 Win7 真机结论未验证（deferred: release gate） | M5 单测/fixture/CI 真机回归在 Windows 开发机与 GitHub Actions `e2e-browser`（Chromium 109.0.5414.0，run `50719940810`：`E2E 通过：162 个用例，0 skip`、三组 `TestM5E2E*` 全 PASS、staged selftest `PASS=84 FAIL=0 SKIP=1 TOTAL=85`）验证；Win7 SP1 真机尚未复验，不能据此宣称 Win7 达标或 4GB 内存目标达标；`TestM5 -race -count=20` 已于 run `50756251492` 通过（20/20、0 skip/0 fail/无 race，189,160 ms） | 发布前在 Win7 SP1 x64 运行 `scripts\win7_validation.ps1` 并归档（SPEC-019 release gate，ADR-006）；需要复跑稳定性时用含 `[stability]` 的提交触发 e2e job 条件步骤 |
| M5 storageState 敏感文件边界 | storageState 含 Cookie 与 localStorage 明文（默认 Playwright JSON；另支持 Cookie JSON/Netscape），按敏感资料保管；`Encrypt=true` 使用 Windows DPAPI（仅当前 Windows 用户/机器可解，非 Windows 返回 `unsupported_capability`，跨机器/用户不可解密）；文件保存/加载受本地路径白名单、防覆盖、只读（`read_only`）与 `storage_state` 审计约束；持久 profile 只给登录窗口，业务 Context 应使用临时隔离 Context + StorageState | 不要把明文 storageState 提交到仓库或共享目录；需要落盘时显式指定白名单路径并按需开启 DPAPI；导入/导出/审计日志不记录 Cookie/localStorage 值；文件加载不自动导入（需 `ImportStorageState` 或 `ContextOptions.StorageState`） |
| M5 仿真与权限边界 | 仿真（viewport/DPR/mobile/touch、UA/Accept-Language/platform、Locale、Timezone、Geolocation、ColorScheme/ReducedMotion、CPUThrottlingRate）下发到页面 root session；OOPIF 子 session 不单独补发；`AcceptLanguage` 为空时由 `Locale` 推导 `acceptLanguage`，运行时 `SetLocale` 即时更新 `Intl` locale 并刷新后续请求头，但已加载页面的 `navigator.language` 仍缓存在重载/新页后刷新；CPU 限速仅验证应用与页面可用，不做固定耗时断言；网络离线/限速复用 M4 `NetworkEmulator`；权限默认拒绝，授予/重置为 Context 级且不做逐请求弹窗 | 跨域 iframe 需要独立仿真时请以 root page 行为准或在测试中显式校验；运行时切换语言后如需页面脚本读取新 `navigator.language` 请重载页面；权限授予使用 `ContextOptions.Permissions`/`GrantPermissions`，结束时 `ResetPermissions`；设备预设和参数详见 SPEC-061/062 |
| M6 能力仅在 Chromium 109 声明 | M6 Trace/录屏/视觉回归/失败自动归档在 `chromium109` 声明 `CapabilitiesM6`（`CapabilityTrace`/`CapabilityVideo`/`CapabilityVisual`）；WebView2/未声明引擎对全部 M6 接口返回 `unsupported_capability`，失败自动归档旧行为不变。M6 不新增模型工具（工具预算仍 9/11）；Trace 步骤覆盖 locator 动作（含失败步），页面级导航/console/pageerror/dialog 进入时间线；无活动 HAR/录屏时失败归档回退为最小合法 HAR 1.2（空 entries）且不生成 video.zip；Trace 截图像素内容不做 OCR/敏感打码 | 需要 M6 能力时使用 x64 的 `browser.engine=chromium109`；敏感页面不要依赖截图脱敏（DOM/console/URL/网络摘要均已脱敏，像素仍按原图保管）；需要失败视频请在失败前显式 `StartScreencast` |
| M6 的 Win7 真机结论未验证（deferred: release gate） | M6 单测/fixture/CI 真机回归在 Windows 开发机与 GitHub Actions `e2e-browser`（Chromium 109.0.5414.0）验证，run `50729138433`（head `13b66f1`）：`E2E 通过：168 个用例，0 skip`、staged selftest `PASS=86 FAIL=0 SKIP=1 TOTAL=87`；Win7 SP1 真机尚未复验，不能据此宣称 Win7 达标或 4GB 内存目标达标；`TestM6E2E -race -count=20` 已于 run `50756251492` 通过（20/20、0 skip/0 fail/无 race，230,419 ms）；ADR-007 1080p/60s 录屏基线已补测（合成 fixture，`screencast.html` 1920×1080/DPR1/60s）：默认上限保留 300 帧（约 5 fps，丢弃 3298）、zip 13.04 MiB、Go `HeapAlloc` 差值 14.15 MiB；最大上限保留 2000 帧（约 33.33 fps，丢弃 1598）、zip 86.92 MiB、Go 堆差值 67.19 MiB；60 fps 全量保留超出当前上限，未测 Chromium 进程总 RSS/高纹理最坏占用/WebM 编码基线 | 发布前在 Win7 SP1 x64 运行 `scripts\win7_validation.ps1` 并归档（SPEC-019 release gate，ADR-006）；长时间 1080p 录屏前按 `MaxFrames/MaxBytes` 预估体积与帧率折损（默认 60s 仅约 5 fps，需提高上限并接受更大内存/磁盘） |
| M6 Trace / 录屏 / 视觉回归边界 | Trace 默认有界 `MaxEvents=2000`/`MaxSteps=200`/`MaxNetworkEntries=500`（上限 10000/2000/5000），超限丢新并计数；DOM 摘要上限 8KiB，网络摘要不含请求头/响应体；`viewer.html` 需解压后离线打开（无外部资源）。Screencast 默认 PNG 帧、`MaxFrames=300`/`MaxBytes=64MiB`（上限 2000/256MiB），帧存内存直至导出/失败归档；WebM 仅在调用方显式提供 `FFmpegPath` 时由外部 ffmpeg 编码，不内置/不下载 ffmpeg。视觉回归仅支持 PNG（最大 4096 维度/32MiB/像素上限），阈值为 `PixelThreshold` 单像素通道容忍 + `MaxDiffPixels`/`MaxDiffRatio` 任一满足（默认全 0 精确匹配），跨环境字体抗锯齿可能误报；baseline 为单 PNG，审批人/备注不持久化进文件（仅在返回结果与审计流程中体现），显式 trace/video/baseline/diff 写入在只读模式拒绝并走白名单/防覆盖/审计 | 超大页面/长流程调大 Trace 上限并注意内存；trace zip 解压后打开 `viewer.html`；需要 WebM 时在调用方提供受信任的 ffmpeg 可执行文件路径；视觉基线建议在稳定渲染环境生成，按需设置阈值或通过 `ApproveBaseline` 显式审批更新；失败自动归档位于 `browser.artifacts_dir` 下并随 `browser.artifacts_retention_days` 清理，用户显式导出产物需自行管理 |
| M7 能力仅在 Chromium 109 声明（WebView2 缺口） | M7 Runner/CLI 与 10 个新工具依赖 Chromium 109 的 M2–M6 能力；WebView2/未声明引擎对扩展接口返回 `unsupported_capability`（fail closed）。M7 工具预算按 M7-08 更新为新增 10、总数 19（旧 9 工具 schema/行为不变；ADR-012 更新旧“9/11”预估口径）；core profile 仅在浏览器启用时默认暴露旧 5 个 + `browser_find`/`browser_expect`，其余经 `tool_search`/`tool_load` 按需加载 | 需要 M7 能力时使用 x64 的 `browser.engine=chromium109` 与 `browser.mode=interactive`（只读动作除外）；旧工具调用方式不变，命名隔离上下文由 `browser_context` 管理 |
| M7 场景与 Runner 边界 | YAML 仅支持最小子集（块映射/序列、行内 `[]`/`{}`、引号标量、注释、`|`/`>` 块标量；不支持锚点/别名/标签/多文档）；`context.storage_state` 仅支持 Playwright 明文 JSON（DPAPI 加密文件请用 `browser_storage load_state` 或 Go API）；每个场景每次尝试固定创建隔离 Context + 单一主 Page，不支持场景内弹窗/多标签；`frame` 仅单个 iframe 选择器，多级嵌套 frame 未暴露；`mock` 只作用于当前 Context；场景运行不推断业务危险动作，只执行场景作者显式步骤（只读/安全由浏览器配置、白名单与交互模式控制） | 复杂场景/多标签流程拆分或改用 Go API/旧工具；场景文件内不要写真实凭据，使用 `--var`/fixture 注入并按敏感资料保管报告；需要更丰富语法时优先使用 JSON 场景或分步调用 |
| M7 报告与失败证据边界 | `report.html`/`junit.xml`/`report.json` 写入 `--report` 目录（或 `browser_run report_dir`），HTML 为静态离线文件、无实时刷新/外部资源；失败证据（screenshot/trace/HAR，`--video` 且录到帧时 video.zip）best-effort 导出到 `artifacts/<scenario>-<hash>/`，导出失败只记到证据错误不覆盖原失败；成功场景不导出产物；`report.json` 不写 vars 值/凭据，报告与截图/步骤输出仍可能含业务数据；`browser_run` 使用独立隔离 profile 启动专用浏览器进程，不共享当前活动浏览器会话 | 报告目录需在 CLI 传入（CLI 自动加入本次白名单）；`browser_run report_dir` 必须在工作区内；按敏感资料保管报告目录；失败重跑同目录会覆盖该场景旧证据文件；需要视频时加 `--video`/`video=true` |
| M7 工具权限与数据边界 | 写动作（上传/下载/PDF/storage 写/导入/文件、emulate 非 list_devices、trace 导出/视觉审批/写差分图、context 带 storage_state、run）要求交互模式与用户确认（上层策略已确认时不重复弹窗；无确认通道或用户拒绝即拒绝），只读模式拒绝；本地路径走既有白名单/防覆盖/只读/失败目录保护与审计；`browser_find`/`browser_storage get/export`/`browser_run` 输出可能含页面数据、Cookie/Storage 值或凭据，错误/确认框不回显敏感值；`browser_upload`/`browser_pdf`/`browser_trace` 等写工具在 `readonly` 不会启动浏览器即可拒绝 | 不要把包含凭据的 `browser_storage` 输出写入日志/报告/长期记忆；上传仅限白名单内的普通文件；`browser_run` 场景变量（密码等）不要写死在内联 YAML 中，必要时用 `vars` 参数并可随后清理会话记录 |
| M7 的 Win7 真机结论未验证（deferred: release gate） | M7 单测/fixture/CI 真机回归在 Windows 开发机与 GitHub Actions `e2e-browser`（Chromium 109.0.5414.0）验证；Win7 SP1 真机尚未复验，不能据此宣称 Win7 达标或 4GB 内存目标达标；`TestM7E2E -race -count=20`（755,143 ms）、`TestM7CLI -race -count=20`（76,460 ms）与 `TestBrowserM7E2E -race -count=20`（144,329 ms）已于 run `50756251492` 通过（各达探针 20/20、0 skip/0 fail/无 race）；selftest 总数为 89（无 Chromium 109 时 ST78–ST89 自动 skip） | 发布前在 Win7 SP1 x64/x86 运行 `scripts\win7_validation.ps1` 并归档（SPEC-019 release gate，ADR-006）；需要复跑时用含 `[stability]` 的提交触发 e2e job 条件步骤 |
| 桌面控制仅限当前交互桌面 | 主 WebView 通过 COM 级 `NavigationStarting` 仅允许应用自带的 `about:blank` 文档（其它顶层导航一律 `Cancel`），`NewWindowRequested` 始终 `Handled=true` 且仅把 `http(s)` 链接交给系统默认浏览器；页面 CSP 为 `default-src 'none'`，JS 层点击/`window.open` 拦截保留为第一道防线 | 不要在页面注入远程脚本；需要外部内容请走系统浏览器或浏览器自动化 |
| 桌面控制仅限当前交互桌面 | `desktop_*` 以当前用户权限注入输入并读取屏幕/控件树，不能驱动 UAC 提权窗口/锁屏/安全桌面；窗口截图默认走 PrintWindow 离屏捕获（被其他窗口遮挡时仍可截，可用 `method=screen/print` 指定方式），但最小化窗口或硬件加速渲染的应用可能得到空白帧，需先恢复/激活窗口，硬件叠加层/受保护内容仍可能缺失；屏幕与区域截图仍基于 GDI 可见内容，鼠标/键盘坐标为物理像素，多显示器混合 DPI 或 Win7 无 per-monitor DPI 时可能有偏差；UIA 覆盖常用属性与 Invoke/Value/RangeValue/Selection/SelectionItem/ExpandCollapse/Window/Scroll/Text 模式（`action=text` 可读取控件的 TextPattern 正文，`action=find_text` 可查找并选中/滚入视野，`action=scroll` 可按 small/large 步长滚动容器，`action=scroll_into_view` 可把条目滚入视野），但不支持 TextPattern 范围编辑/多选区操作，也不枚举虚拟化列表全部项，复杂自绘界面可能没有控件树；剪贴板支持读取文本/图片（`get_image` 会发送给模型）/资源管理器复制的文件列表（`get_files`）、写入文本/本地图片文件（`set_image`）/文件路径列表（`set_files`）与清空，写入会覆盖现有剪贴板内容；屏幕画面、控件树与剪贴板内容会发送给模型服务，且作为不可信外部资料处理；Win7 SP1 真机尚未复验（已在 Windows 开发机完成真实窗口联调） | 不依赖桌面控制处理提权/锁屏场景；被遮挡或最小化窗口优先 `desktop_window activate` 或 `desktop_screenshot method=print`；复杂界面用 `desktop_screenshot annotate=true`（叠加 UIA 可交互控件编号与清单）或视觉定位 + `desktop_mouse`，动作类工具可传 `return_screenshot=true` 自动附带验证截图；读文档正文优先 `desktop_uia action=text`，列表项先 `scroll_into_view`；涉及敏感内容时不要截图或读取剪贴板；发版前在 Win7 SP1 真机复验 |
| 深度研究依赖外部搜索/抓取 | 结果受网络、搜索质量和页面可访问性影响；不能保证事实正确，报告只存本机 | 重要结论按引用人工复核；不要把研究输出直接当决策依据 |
| 任务看板只反映主引擎 | 后台定时任务/深度研究使用独立引擎，不进入当前会话的 todo 看板 | 后台任务结果看“最近运行/研究报告”页，不要等主看板 |
| 长路径受外部工具限制 | Go 文件工具会自动加 `\\?\`；Git/编译器/脚本不一定认 | 项目路径尽量短；外部命令失败时先怀疑 260 限制 |
| 中英文界面覆盖范围 | 英文模式翻译前端 UI 文案（`i18n.js` 1600+ 条词典，缺词回落中文）、WebView 绑定常见错误（`errtext.go` 词典/模板，未命中回落原文）、托盘菜单与手机远程页静态文案；模型输出、会话标题、用户输入、文件/命令结果、原生系统对话框与系统级弹窗仍按原语言显示 | 英文模式下看到残留中文时先确认是否属于模型/用户内容或未收录错误；可补充 `i18n.js` 词典或 `errtext.go` 条目 |
| UI 性能没有固定 Win7 基线 | 大 transcript 可测，但不同 Win7 机器/VM 的绝对耗时差异大 | 在参考 Win7 VM 上手动跑空态/长会话/设置页并归档截图与日志；不要用 Win10 数字替代 |
| 生成中插话只做截断重算 | 不做 assistant 前缀续写（Chat Completions / Responses / Anthropic / Gemini 协议统一走截断草稿 + 插话指令 + 重算；插话指令在发往模型前注入，本地标记不会发给端点），插话后旧回复停止在已输出位置并作为「已截断草稿」入历史，然后整轮重新生成；截断草稿持久化上限 64 KB（超出保留头部并标注），截断后的草稿不计入模型侧缓存前缀；只有最新且尚未被后续完整回复消费的插话注入完整 `SteerInstruction`，历史插话仅保留 `[途中插话] ` 标签；生成中插话支持 `@` 上下文引用，但暂不支持文件/图片附件（附件会保留在附件栏并提示） | 需要严格续写时等本轮结束再发消息；长回答尽量在输出早期插话以减少重算成本；需要带图/文件请等本轮结束后发送，或先用 `@` 引用文件路径让模型自行读取 |
| 插话不会回滚工具副作用 | 工具执行阶段插话默认走 Soft Steer：不取消正在运行的工具，等其安全收尾后跳过后续未开始的工具（未执行记为「（因用户中途插话，跳过后续未执行工具）」）；若要立即终止卡住的工具需点「停止」（或接口传 `force_interrupt: true`），未执行工具记为「错误：任务已停止，未执行」/「（因用户插话跳过未执行的工具调用）」；无论软硬打断，已写入的文件与已执行的命令都不会撤销 | 插话前先用停止按钮确认现场；需要撤销已改文件时用工作区快照 `/undo` 或手动还原；工具长时间无响应时直接点「停止」硬中断 |
| 排队插话不跨重启且有序上限 | 生成中选「排队」的消息只保存在内存队列（单会话上限 16 条，超出提示「排队消息已达上限」），本轮自然结束后按序发送；应用退出/崩溃后未消费的排队消息会丢失；等待确认弹窗或计划审批期间插话会自动转为排队；点击「停止」后残留队列进入暂停态，需手动点队列条「继续发送」或「清空」，不会自动续跑；引擎空闲时的排队请求会直接作为新消息发送 | 重要补充内容尽量用「插话」立即生效，或等本轮结束后再发；关机前先确认状态栏无排队提示；停止后如需继续发送，点队列条里的「继续发送」 |
| 插话按会话内存态生效 | 插话/滚屏隔离依赖 `turn_id`，只在当前 WebView2 页面与同一会话引擎运行时有效；多端同时连接（如远程指挥台）或页面刷新后仅能看到已落盘的截断草稿与插话记录，不能接管旧 turn | 刷新页面后等当前轮结束再操作；不要在两个窗口同时操作同一会话的生成过程 |
| 远程指挥台插话/排队与桌面端共享内存队列 | 手机端在目标会话运行中可选择「插话」或「排队」（默认插话），分别复用桌面端 steer 语义：工具执行阶段插话走 Soft Steer，等待确认或正在中断时自动转为排队；排队消息只保存在内存队列、不跨重启，单会话上限 16 条；远程插话同样不能回滚已在执行的工具副作用；同一会话被多端同时操作时仍以电脑端引擎内存态为准 | 发关键指令前先确认状态栏忙碌状态与目标会话；需要持久可靠请等本轮结束后再发；停止后残留队列需在电脑端点「继续发送」或「清空」 |

## 评测

| 限制 | 影响 | 现状/建议 |
|---|---|---|
| bench 有两条真实基线：v2.1.0（Win7 SP1 VM）与 v3.5.0（本机 Windows，opencode-go/deepseek-v4.1-flash） | 固定了模型/端点，不能代表其他模型或网络条件；v3.5.0 不是 Win7 VM 环境 | 发版前固定模型/端点重跑；不同环境/结果另存基线，不要覆盖历史证据 |
| bench 依赖模型/端点 | 不同模型、温度、网关会导致分数波动 | 比较时固定模型/端点/提示词；报告里记录 model/version |
| bench 只有 22 个短任务 | 不能代表大型仓库、长链路、真实用户任务 | 把它当回归烟雾测试，不当能力上限；补充真实任务集 |
| Agent eval 使用脚本化端点 | A01/A02 验证编排、工具执行和验证闭环，不代表真实模型能力 | 真实模型能力另跑 model 层或人工任务集；不要用 43/43 宣称模型能力 |
| 无公开 pass@1 对比 | 不能直接和 Codex/Claude Code 公开分数比 | README 只展示本项目基线；跨产品对比需统一任务/模型/评分 |

## 建议的最小安全用法

1. 只在可信仓库、可信 MCP、可信 hooks 下使用；陌生仓库先隔离。
2. 不需要手机审批时关闭：`/remote approval off`；不用远程时关掉指挥台。
3. 重要改动前重新读文件；写后看 diff，不依赖“模型说改好了”。
4. 发版前在 Win7 SP1 x86/x64 真机跑 selftest + bench，并核对更新签名。
5. 共享机器/外发诊断包前清理 `data/`、`sessions/`、`*.turn.jsonl`。
6. 插件只装可信来源；市场索引必须验签；不要把插件 `permissions` 当沙箱；高风险插件放隔离 VM。
