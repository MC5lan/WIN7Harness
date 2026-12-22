# 更新日志

本项目遵循 [语义化版本](https://semver.org/lang/zh-CN/)。

从 1.0.0 起版本线重新起算：此前 3.x 及更早的发布记录已随 1.0.0 发布删除。

## [1.1.0] - 2026-12-21

### 语音输入麦克风权限修复（2026-12-23）

- **根因**：主界面此前通过 `WebView2.SetHtml` 载入，页面 origin 为 `null`（`about:blank`）且 `isSecureContext=false`，Chromium 隐藏 `navigator.mediaDevices`，导致安装并启用语音输入插件后点击麦克风仍提示“当前环境不支持麦克风”。实测 Chromium 启动参数无法把 `about:blank` 标为安全来源。
- **修复**：新增 `internal/webchat/local_page_windows.go`，在 `127.0.0.1` 随机端口 + 一次性随机 token 路径上提供主界面 HTML，`Run()` 改用 `w.Navigate` 打开该回环地址；页面属于安全上下文，`mediaDevices.getUserMedia`、`AudioContext` 与 `localStorage` 恢复正常。`nav_guard_windows.go` 只额外放行这一精确本地 URL（及其 query/hash），其余顶层导航仍硬拦截；退出时关闭本地服务。
- **插件服务自动绑定**：启用声明了服务契约的插件时，若该类服务尚未选择引擎或原选择已失效，自动把该插件设为默认服务引擎；启动时也会补齐升级前已启用但未绑定的服务。语音按钮在引擎未安装或未启用时分别给出明确提示。
- **验证**：新增回环页面与导航守卫测试；`test_probe.js` 新增 `voice-secure-context`（`isSecureContext`、回环 origin、`mediaDevices.getUserMedia`、`AudioContext`、`#micBtn`），检查数 343→344；宿主机 WebView2 Fixed 109 探针 amd64 与 386 均 **344 项 / 0 failures**，`internal/webchat` 全量测试通过。

### 镜像站切换至 github.akams.cn 代理列表（2026-12-23）

- **多线镜像回退**：`internal/core/mirror.go` 改为按 `github.tbap.top` → `gh.dpik.top` → `github-proxy.memory-echoes.cn` → `gh-proxy.com` 顺序尝试（候选域名来自 `github.akams.cn` 导航站；该站本身是导航页、不支持直接拼路径），最后回退 GitHub 直连；`api.github.com` 因共享出口匿名限流问题优先走实测可用的 `gh-proxy.com`。
- **全链路同步**：`internal/update` 更新清单/API/校验文件/更新包、官方插件索引与插件包（`MirrorDownloadURLs` 多候选）、`tools/make_manifest` 默认镜像地址、`WIN7Harness-Downloader.exe` 镜像候选与界面文案、更新卡「镜像站」外链全部切换；README/GUIDE/发布文档同步说明，`gh-proxy.com` 保留为最后备用镜像。
- **实测与评估**：`github.tbap.top` / `gh.dpik.top` 下载 Release 大文件约 120–190 KB/s（原 `gh-proxy.com` 约 33–38 KB/s），raw 插件索引/signature 与 `latest.json` 均可用；`github.akams.cn` 直接前缀请求返回 404。清华 TUNA、中科大、南大、SJTUG 等高校镜像站只镜像常见发行版/包仓库，不代理任意 GitHub Release/raw，且未收录本项目资产，不适用。


### 镜像站下载与全面弃用 Gitee（2026-12-22）

- **全面弃用 Gitee**：删除 `.github/workflows/gitee-sync.yml`、`scripts/sync-gitee-release.{ps1,sh}` 与 `cmd/giteebootstrap`（含 Gitee 引导下载器源码及 CA 证书）；Release workflow 不再构建/上传 `WIN7Harness-Gitee-Downloader.exe`；README/README.en/GUIDE/发布文档移除 Gitee 徽章与下载入口，改列镜像站下载链接。
- **软件更新走镜像站**：新增 `internal/core/mirror.go`（`GitHubMirrorURL` / `GitHubMirrorCandidates`，仅映射 github.com / raw.githubusercontent.com / api.github.com 的 https 地址，私有/第三方地址不映射）；`internal/update` 对清单、GitHub API、`SHA256SUMS.txt`、`latest.json` 与更新包统一按“镜像优先、GitHub 直连兜底”请求，HTTPFetcher 超时 15 秒→30 秒；`tools/make_manifest` 默认生成镜像站资产 URL。
- **插件市场走镜像站**：`pkg/plugin.DefaultIndexMirrorURL` 指向 github.tbap.top 官方索引地址（多镜像回退），`MirrorDownloadURL` 只映射官方插件仓库 raw / Release 下载地址（非官方与私有地址返回空）；`pluginMarketRefresh` 与 `fetchMarketPackage` 改为镜像优先、直连兜底，`index.sig.json` 验签、整包 SHA256 与私有源不外发保持不变。
- **小分发包 `WIN7Harness-Downloader.exe`**：新增 `cmd/downloader`（386 单文件，约 5 MB）：win32 GDI 自绘 Studio 风格界面（品牌珊瑚色、圆角卡片、进度条/状态点/按钮悬停），按 `PROCESSOR_ARCHITEW6432`/`PROCESSOR_ARCHITECTURE` 自动识别 amd64/386，从多镜像站下载对应架构 Setup（失败自动回退 GitHub 直连），流式进度 + SHA-256 校验通过后自动启动安装向导，支持 `-download-only`/`-dir`/`-arch`/`-base-url` 参数；`build-release.ps1` 在安装包生成后自动注入版本与双架构 Setup SHA-256 构建并随 Release 上传；新增逻辑单测（架构识别、候选顺序、镜像优先/直连回退、SHA-256 校验失败清理、构建参数校验）。
- **前端/测试/文档**：更新卡「Gitee 镜像」按钮改为「镜像站」外链；新增 `internal/core/mirror_test.go`、`internal/update/mirror_test.go` 与插件镜像单测；GUIDE/README/docs 同步镜像站说明。

### 中英文界面语言切换（2026-12-22）

- **语言配置**：`core.Config` 新增 `language`（`auto` / `zh-CN` / `en`，默认 `auto`，按系统 UI 语言自动选择中文或英文）；`saveLookPrefs` 改为按字段独立保存，切换语言不覆盖主题、不重建会话引擎；设置 → 外观与交互新增「界面语言」下拉框，命令面板新增「切换界面语言」。
- **前端全量双语**：新增 `internal/webchat/web/i18n.js`（`t()` 插值 + 1600+ 条英文词典，缺词自动回落中文），主界面、侧栏、输入区、设置中心、自动化/扩展/资料库/用量/工作区面板、命令面板、弹窗、toast 与快捷键文案全量接入；`index.html` 静态文案使用 `data-i18n*` 标注；`body[data-lang="en"]` 使用英文优先字体栈。
- **Go 端本地化**：新增 `core.LanguageIsEnglish`（显式配置或 `WIN7H_LANG`/`LANG`/Windows 系统语言）；WebView 绑定层在英文模式下按词典与模板自动翻译后端错误消息（未命中回落原文）；托盘菜单按配置语言显示；手机远程页按 `Accept-Language` 注入中英文，远程 API 错误同步本地化。
- **验证**：新增 `language_test.go`、`errtext_test.go`、`settings_test.go`、远程语言注入测试与探针 `i18n-toggle-cycle`（中英来回切换 6 次）；`test_probe.js` 检查数 334→343，宿主机 WebView2 Fixed 109 探针 343 项 / 0 失败；`core`、`webchat`、`remote` 全量测试通过；同步更新 `scripts/audit_ui.js`（识别 `bindLocalized` 绑定包装）与 `verify_ui.js`（i18n 文案断言），恢复审计 0 致命与 118 项全部通过。

### 远程指挥台修复与手机端改版（2026-12-22）

- **断链修复**：PC 端接入引擎事件推送（流式增量合并下发），手机端补齐发送指令、会话详情渲染、实时输出/工具调用展示与失败提示；启用远程指挥台后自动开始监听；事件游标增加 `epoch`/`max_seq`，电脑重启或服务重启后旧游标自动失效并从头续传。
- **审批与设备**：手机审批与电脑确认双向竞速，电脑先答复或超时会取消手机端待审批，反之亦然；设置变更热同步到手机端；吊销设备时同步作废内存中的设备 token。
- **手机端界面**：按桌面端设计令牌重做页面风格，跟随桌面主题（浅色 / 深色 / 高对比）；支持中英文双语（按 `Accept-Language`）；页头与配对页品牌图标改为内嵌真实应用 logo。
- **多会话指令**：手机端底部新增目标会话选择器（也可在会话列表/历史详情中选定会话），`/api/send` 携带 `session_id`，后端切换到目标会话后投递指令，可在手机上向不同会话分别发起任务；未知会话 ID 不改动当前活动会话。
- **验证**：`internal/remote` 与 `internal/webchat` 相关测试通过；手机端内联脚本语法检查通过；`0b0b470` CI 8/8 全绿；2026-12-22 Win7 SP1 x64 VM 复验双架构 UI 探针 343/0、离线自检 75 通过/0 失败/14 跳过（缺 Chromium 109 跳过浏览器自检），证据见 `docs/archive/validation/win7-validation-20261222.md`。

### 浏览器核心隔离页面竞态修复（2026-12-22）

- **discovery 复用竞态**：修复 `NewPage` 复用 discovery 已注册页面时 `start` 尚未完成即返回的问题（`Page.start` 增加 `startOnce/startDone` 等待、`adoptAttachedPage`/`claimOwner` 原子归属判定），消除 M7 并行场景 `12_pdf` 偶发 `unsupported_capability`；新增 T1a 回归测试。
- **下载作用域继承**：`Page.downloadScope` 改为 `atomic.Pointer`，接管 discovery 页面时重绑隔离 Context 下载作用域，并在 `waitStarted` 后补发继承的下载配置与只读守卫，修复 `11_download` 在并行稳定性循环中偶发超时；新增 `TestEngineDiscoveryFirstPageInheritsRunnerDownloadScope`。
- **验证**：相关包全量、竞态回归多轮、M7 E2E 连续多轮通过，CI（含 `[stability]` 20 轮 `-race` 稳定性步骤）8/8 全绿。

### 插件市场迁移至独立官方插件仓库（2026-12-21）

- **插件生态剥离**：插件源码（`plugins/`）、官方签名索引与信任根（`registry/`）、发布/校验工具（`cmd/pluginsign`、`cmd/plugincheck`、`cmd/submissioncheck`、`cmd/registryadmin`、`cmd/registryserve`、`internal/registryservice`、`scripts/build-registry.ps1`）以及插件文档/示例（`docs/plugin-development.md`、`docs/plugin-spec.md`、`docs/plugin-review-checklist.md`、`docs/examples/`）整体迁至独立官方插件仓库 `zarakane1337-arch/WIN7Harness-Official-Plugins`；本仓库保留客户端插件运行时（`pkg/plugin/`、`cmd/plugine2e/`、`cmd/pluginctl/`、`cmd/pluginchat/`、`cmd/marketprobe/` 等）。
- **客户端指向切换**：`pkg/plugin.DefaultIndexURL` 改为官方插件仓库索引地址 `https://raw.githubusercontent.com/zarakane1337-arch/WIN7Harness-Official-Plugins/main/registry/index.json`；`DefaultIndexMirrorURL` 与 `MirrorDownloadURL` 改走多镜像站（见下方「镜像站下载」）；`OfficialIndexPubkey` 随官方索引密钥轮换更新。
- **breaking**：旧版客户端的插件市场在主仓库 `registry/` 移除后失效（拉不到索引/插件包），请通过自更新升级到新版恢复。

### 浏览器核心稳定性与录屏基线（2026-12-21）

- **长时录屏基线**：新增 `TestM6LongScreencast1080p60s`（`W7H_LONG_SCREENCAST=1` 门控），在 1920×1080/DPR1 下录制 60s，测默认上限（300 帧/64MiB）与最大上限（2000 帧/256MiB）两档帧数/丢弃/字节/zip/Go 堆指标并校验 `index.json` 与首末帧 PNG 尺寸。
- **20 轮 `-race` 真机稳定性**：CI `e2e-browser` 增加仅提交信息含 `[stability]` 时运行的条件稳定性步骤（windows-2022 + Chromium 109 + MinGW gcc + `CGO_ENABLED=1`）；run `50756251492` 完成 `M4/M5/M6/M7/M7CLI/M7Tools` 六组 `go test -race -count=20`，各探针 20/20、0 skip/0 fail/无 race，合计约 33m50s，并上传 `stability-report` 日志 artifact。
- **ADR-007 待验证项**：1080p/60s 合成 fixture 基线实测——默认上限保留 300 帧（约 5fps，丢弃 3298）、zip 13.04MiB、Go 堆差值 14.15MiB；最大上限 2000 帧（约 33.33fps，丢弃 1598）、zip 86.92MiB、Go 堆差值 67.19MiB；60fps 全量保留超出当前上限，未测 Chromium 总 RSS/高纹理最坏占用/Win7 4GB 真机。证据见 `docs/browser-core-perf.md` §5、`docs/ci-reviews.md` CI-20261221-06 与 `docs/browser-core-decisions.md` 实测补充。

### 浏览器核心 M7（Runner / 断言 / 报告 / Agent 工具，Chromium 109）

- **Runner 与场景格式**：新增 `internal/runner`，内置最小 YAML 子集与 JSON 场景解析（严格字段校验、未知字段拒绝、变量递归展开与循环/未定义检测、fixture/setup/teardown/tags/shard）；步骤支持 goto/click/fill/type/press/select/check/uncheck/hover/focus/scroll/wait/upload/download/pdf/mock/mock_clear/storage/expect_storage 与 `frame`/`nth`；断言支持 visible/hidden/attached/detached/text/url/count/value/attribute（exact/contains/regex 轮询等待）与软断言聚合（错误不回显 value/text/attribute 敏感值）。新增 `core.ValueReader`/`ElementFinder` 可选扩展与 `invalid_scenario`/`scenario_failed`/`expectation_failed`/`runner_failed` 稳定错误码。
- **执行模型与报告**：worker 池并行（结果按输入保序、每场景每次尝试独立隔离 Context/Page 并关闭）、整场景重试与 attempts、场景/步骤超时、fail-fast 跳过、setup/teardown 必跑；失败场景 best-effort 导出 `screenshot.png`/`trace.zip`/`har.har`（`--video` 且抓到帧时 `video.zip`）；输出离线自包含 `report.html`、`junit.xml` 与不含 vars/凭据的 `report.json`。
- **CLI**：新增 `cmd/browser_run`（`browser-run`）：支持场景文件后置参数、`--workers/--retries/--timeout/--step-timeout/--fail-fast/--tag/--exclude-tag/--shard/--var/--report/--engine/--mode/--allow-host/--allow-path/--artifact-dir/--video/--no-artifacts/--list/--validate`，退出码 0/1/2；报告目录自动加入本次白名单。
- **Agent 工具与权限**：新增 10 个 `browser_*` 工具（`browser_context`、`browser_find`、`browser_expect`、`browser_upload`、`browser_download`、`browser_pdf`、`browser_storage`、`browser_emulate`、`browser_trace`、`browser_run`），复用旧 `browser_act`/`browser_network`，浏览器工具总数 9→19（ADR-012 更新旧 9/11 预估口径，旧 9 个 schema/行为不变）；`browser_context` 的命名隔离 Context/Page 与旧工具共享活动页；按 action 的 `NeedsApproval`、只读拒绝/确认通道/路径白名单与 `permTarget/permDetail` 脱敏；core profile 在浏览器启用时默认只加 `browser_find`/`browser_expect`，其余经 `tool_search`/`tool_load` 按需加载；`browser_run` 使用独立隔离 profile，不干扰活动浏览器。
- **测试与自检**：新增 `testdata/runner/` 20 个 YAML 场景、`TestM7E2E*` 串/并行与失败证据真机 E2E、`TestBrowserM7E2E` 高层工具流程、`TestM7CLI*` 真机 CLI、Runner/报告/工具/权限/Agent 单测；CI `e2e-browser` 零 Skip 门禁纳入 M7；新增自检 ST88/ST89（总数 87→89，无 Chromium 109 时 skip）；GUIDE 新增 §14.5.1 工具参考/迁移/限制，`testdata/runner/README.md` 记录 20 场景清单。

### 稳定性与可观测性

- **MCP 客户端并发与取消**：改为每连接一个常驻读协程按响应 id 分发，多个工具调用可并发在途（不再持锁串行）；单次调用超时/上下文取消只删除该 pending 请求并向服务端发送 `notifications/cancelled`，不再标记连接关闭或杀掉多会话共享的 MCP 子进程；读取失败/显式 Close 才唤醒全部在途请求；支持服务端主动 `ping` 请求应答；`Boot` 改为并行启动握手并保持按配置顺序注册工具预算。
- **斜杠命令补齐**：实现 `/undo`（按当前会话快照撤销最近一次文件改动）、`/compact`（调用引擎压缩并立即落盘）、`/plan [on|off]`（切换只读计划模式，同时同步所有会话运行时引擎的 `PlanMode` 与 Policy；新建引擎也按 `PermMode=plan` 初始化 PlanMode）与 `/goal <目标>`（启动后台目标收敛循环、无参数回看结果）；修复关闭自动验证时目标收敛永不达成、被误判 stalled 的问题；`/` 候选与帮助、GUIDE 同步更新。
- **日志/诊断/崩溃脱敏与运行期轮转**：新增 `core.RedactText` 统一脱敏常见凭据（`sk-`/`AIza`/`ghp_`/`github_pat_`/`xox`/`AKIA`/JWT、Bearer、Authorization/key=value、JSON 敏感字段、URL userinfo/query），`Logf` 写盘/内存队列、`LogTail`/`RecentLogs`、崩溃报告明细与日志尾部、诊断包 `logs.txt`/`crash.txt` 均经过脱敏；`config.redacted.json` 的 API Key 改为完全打码；`Logf` 运行期超过 2MB 自动轮转 `harness.log.1`，不再只在启动时检查。
- **代理绕过与本地网桥修复**：`internal/llm` 的代理绕过列表支持 WinINET 风格的 `*` 通配符（如 `127.*`、`192.168.*`、`*.corp.example`），并对回环地址（含 PAC 解析路径）强制直连，修复本机系统代理启用时本地模型/测试服务被误送上游代理、请求取消无法传播的问题；`internal/netbridge` 本机 HTTP 代理桥对非 407 响应显式下发 `Connection: close`，修复客户端复用已被桥关闭的连接导致紧随其后的 `POST` 偶发 `EOF`。

### 数据层与性能

- **追加式会话消息日志**：元数据与消息彻底拆分——`<id>.json` 只保存标题/分组/归档/隔离目录/时间/统计/`message_count`，消息逐条追加到 `<id>.jsonl`；消息前缀一致时只写增量行并 `Sync`，仅改标题/归档/统计等元数据保存完全不触碰日志。截断/编辑重发/重生成/上下文压缩导致前缀变化，或旧版内联 `messages` 布局首次保存时，原子重写日志并自动迁移；崩溃留下的半截尾行/损坏行加载时跳过，下次保存自动重写修复。
- **孤儿图片资源回收**：整份重写（截断/重生成/迁移）与删除会话时按当前引用集合清理 `.assets` 中的孤儿图片；追加路径只登记新引用，不再每轮扫描旧资源。
- **会话摘要侧车与内存缓存**：`<会话>.json.meta` 保存标题/分组/归档/更新时间和消息数，`sessionStore.list()` 只读摘要（带 mtime+size 校验与内存缓存，旧会话首次扫描自动补写侧车；无侧车时直接读元数据里的 `message_count`），不再在每次 turn_end/发送/切会话时全量解析所有会话历史；`listFull()` 仅供用量跨会话分析与全文搜索等确实需要正文的路径。摘要记录（`MetaOnly`）拒绝被直接保存覆盖磁盘历史。
- **多会话快照串账修复**：`SnapshotFileFor(conv, ...)` 的内容去重与局部保留改用局部 `conv`，不再误用全局 `currentSnapConv`；后台会话写入不会引用/误裁其它会话的撤销快照；补跨会话回归测试。
- **图片外置与上下文剪裁**：保存会话时把内联 base64 图片外置到 `webui-sessions/.assets/<会话>/<sha256>.<ext>` 内容寻址文件，消息日志只存 `w7h-img:` 引用，加载时还原 data URL（资源缺失自动跳过图片段，不影响正文）；兼容上一版内联引用的旧会话并自动迁移。模型请求上下文只保留最近一条工具图片消息里的图片，更早的工具截图替换为文字占位（用户上传图片不受影响），避免多轮截图重复占用 token/带宽/内存。
- **保存去重**：turn_end 不再与 `onSessionRunDone` 连续保存两遍；error/budget 即时保存后通过 `endSaved` 标记避免重复写盘；`state()` 只下发最近 120 条历史（附 `history_start`/`history_has_more`/`history_user_offset`），新增 `sessionHistory` 绑定与前端的「加载更早消息」按需分页，编辑/重发索引带偏移保持正确。

### 桌面控制（Computer Use）

- **看屏幕与多模态回灌**：新增 `desktop_screenshot`，支持主屏、虚拟屏幕（`all_monitors`）、屏幕区域（`x/y/width/height`）与指定窗口截图，默认缩到最长边 1568 像素、超过 1.5MB 自动转 JPEG，以 `[[img:...]]` 送入模型；结果附带截取区域屏幕坐标、原始/发送尺寸与换算比例、光标位置、前台窗口与屏幕信息。图片回灌泛化到 `read_image`/`browser_observe`/`desktop_screenshot` 并在回灌前统一剥离载荷。
- **鼠标与窗口管理**：新增 `desktop_mouse`（`move`/`click`/`right_click`/`middle_click`/`double_click`/`drag`/`down`/`up`/`scroll`，支持屏幕绝对坐标或先置前按窗口外框相对坐标，拖拽带插值与异常释放保护）与 `desktop_window`（`activate`/`minimize`/`maximize`/`restore`/`close`/`move`）；剪贴板文本读写 `desktop_clipboard`（`get`/`set`）。
- **UI Automation 控件树与按控件操作**：新增 `desktop_uia`，经 Win7 自带的 `uiautomationcore.dll` COM 接口（`IUIAutomation` / `IUIAutomationElement` / `ControlViewWalker`）读取控件树（类型/名称/AutomationId/值/位置/焦点/离屏）与详细属性，支持按 `path`/`name`/`automation_id`/`control_type`/`focused` 定位并执行 `invoke`/`set_value`/`toggle`/`select`/`expand`/`collapse`/`focus`；密码框值始终隐藏；COM 调用在锁定 OS 线程的 STA 套间内成对初始化/释放。
- **安全与闭环**：`desktop_uia`/`desktop_clipboard` 输出标记 `external` 不可信边界；权限判定统一走 `tools.NeedsApproval`，按 action 区分只读观察与写操作（`desktop_clipboard set`、`desktop_uia` 动作、鼠标/窗口动作需授权，plan 模式全部拒绝），并对 `browser_act` 保留原有写类语义；桌面动作不标 `EffectWrite`，避免触发无意义的代码构建验证。系统提示与工具描述加入「看屏幕/读控件树 → 操作 → 复看验证」闭环指引；新增 `SetCursorPos`/`SendInput`/`IsWindow`/`SendInput` 鼠标与 `SysAllocStringLen`/`SysFreeString`/`CoCreateInstance` 等统一进 `pcall` 自检清单。
- **验证**：新增跨平台与 Windows 单测（工具元数据/按 action 审批/UIA 控件类型解析/INPUT 与 VARIANT 结构大小/截屏冒烟/图片回灌）；在 Windows 开发机用独立 WinForms 窗口完成真实联调（截图、UIA 树/改值/勾选/调用、鼠标点击/拖拽/滚轮、窗口移动/最小化/还原/关闭）；Win7 SP1 真机复验仍待 release gate。

### 跨会话记忆

- **用户级长期记忆**：新增本机数据目录 `user-memory.md`，跨全部会话与工作区共享；项目记忆保持 `.harness/memory.md`。`memory_save` 支持 `scope=project`（默认）/`user`，`memory_search` / `memory_list` 支持 `scope=all`（默认）/`project`/`user`；系统提示同时注入用户级与项目级摘要，即使暂无记忆也会提示用法。
- **可视化管理**：设置中心新增「跨会话记忆」页，可按作用域查看、添加、编辑、删除、清空条目并显示文件位置；新增 `/remember <内容>` 与 `/memory` 斜杠命令；扩展页记忆计数改为包含用户级条目。
- **安全与治理**：写入/编辑拒绝常见密钥、口令、令牌形态，单条 ≤ 400 字，每个作用域最多保留 500 条（超出裁剪最旧）；编辑/删除/清空使用原子重写并保留文件注释；用户级文件权限 0600，忘记/过期 ID 返回刷新提示。文档补充隐私与明文边界说明。
- **动态召回与自动沉淀**：每轮按用户问题关键词（中英文切词/中文二元组）从用户级与项目级记忆中召回最多 4 条相关旧条目，追加到动态提示尾部，不打断稳定前缀缓存且不额外调用模型；系统提示已包含的近期条目不重复注入。新增默认关闭的自动沉淀开关（设置 → 跨会话记忆）：每轮最终回答结束后静默 15 秒（期间有新消息会取消重排）调用模型提取候选（路由开启时优先快速模型），自动跳过精确/高相似重复、合并同作用域包含项、按 `replace_id` 更新/纠正/跨作用域迁移，额外 token 计入当前会话用量，子代理不触发。

### 模型协议

- **多协议模型接入**：`core.Provider` 新增 `protocol` 字段；客户端支持 OpenAI Chat Completions（默认，兼容旧配置与现有端点）、OpenAI Responses API、Anthropic Messages（Claude）与 Google Gemini generateContent/streamGenerateContent；统一流式、工具调用、思考、提示缓存与 token 用量归一。
- **协议感知设置与诊断**：设置 → 模型与端点新增接入协议选择、协议说明与 Base URL 占位提示；新增端点弹窗支持 Anthropic / Gemini 预设与协议字段；测试连接、拉取 `/models`（Gemini 过滤非生成模型并剥离 `models/` 前缀、读取窗口/输出上限）与三步诊断按协议发请求，诊断报告显示当前协议。
- **思考与自动降级**：Responses 发送 `reasoning`，Anthropic 发送 `thinking`（按 `max_tokens` 约束预算，启用时省略温度），Gemini 发送 `thinkingConfig`；上游拒绝高级参数时按协议剥离后重试一次。Gemini 工具调用的 `thoughtSignature` 随会话持久化并在历史中原样回放；Anthropic 支持 system 块 `cache_control`。

### 办公文档

- **旧版 Word `.doc` 纯 Go 文本提取**：`read_file`、`word_doc read`、资料库与附件导入支持 Word 97-2003（`.doc`）正文纯文本提取（解析 WordDocument 流与分片表，复用已有 `mscfb` 依赖，零新增依赖）；加密 `.doc` 与 Word 6.0/95 给出明确错误，`.vsd` 仍走本机 Visio COM。
- **加密 PDF 文本提取**：`read_file`、资料库与附件支持空口令加密 PDF（Standard 安全处理器，RC4 / AES-128 / AES-256，含对象流与 ToUnicode）；需要打开密码的 PDF 可用 `read_file` 的 `password` 参数（用户密码或 owner 密码，仅本次调用内存使用）读取，资料库/附件仍给出明确提示。

### 工具

- **LSP 语言扩展**：`lsp` 增加 clangd（C/C++）、jdtls（Java）、lua-language-server、yaml-language-server、bash-language-server、intelephense（PHP）、solargraph（Ruby）、zls（Zig）及 `.pyi/.mts/.cts/.mjs/.cjs` 映射；项目根标记补充 `pom.xml`/`build.gradle`/`compile_commands.json` 等。
- **web_search 可选搜索 API**：设置环境变量 `WIN7HARNESS_SERPER_API_KEY`（或 `SERPER_API_KEY`）或 `WIN7HARNESS_SEARXNG_URL`（或 `SEARXNG_URL`）后优先调用 API，失败自动回退 DuckDuckGo/Bing HTML；`WIN7HARNESS_SEARCH_PROVIDER=serper|searxng|html` 可指定来源。

### WASM 插件

- **wazero v1.7.3 与函数调用预算**：升级 wazero 到 v1.7.3（仍为 `go 1.20`、零传递依赖、Apache-2.0）；`pluginwasm.Options.MaxFunctionCalls` 默认 0（不安装监听器），`--wasm-host`/`wasmprobe` 的 `--max-wasm-calls` 默认 2,000,000（传 0 关闭）；超限时终止模块并报“WASM 函数调用预算超限”。仍不提供指令级燃料，单函数紧循环由墙钟超时兜底。
- **WASM 插件支持 `mcp.args` / `mcp.env`**：args 作为 guest argv 经 `--guest-arg` 透传；env 键名经 `--guest-env` 透传、值只进入 wasm-host 进程环境（不进命令行）；安装预览列出声明的 env 键。修复 wasm-host 启动参数中 module 路径须位于所有 flag 之后的问题。
- **写前备份接入 `/undo`**：wasm-host 每次 `write_file` 记录 5 列 manifest（覆盖→唯一命名备份原内容，新建→new 条目）；MCP 调用层在每次工具调用结束后按偏移导入当前会话快照，WASM 插件的写入可用 `/undo` 回滚；导入后清理宿主备份并截断 manifest。

### 安全

- **主界面外链导航 COM 级硬拦截**：扩展本地 `go-webview2` 绑定（`ICoreWebView2NavigationStartingEventArgs`、`ICoreWebView2NewWindowRequestedEventArgs` 及事件处理器），注册 `NavigationStarting` / `NewWindowRequested`；顶层导航仅允许应用自带的 `about:blank` 文档，其它一律 `Cancel`；新窗口请求始终 `Handled=true`，仅 `http(s)` 链接交给系统默认浏览器、其它协议丢弃。与现有 JS 点击 / `window.open` 拦截形成两道防线。

### 诊断与文档

- 诊断页自检结果下方显示本机 OCR 引擎（tesseract）是否可用；`read_image` 的 `ocr` 用法与 `lsp` 语言服务器用法补入 GUIDE。
- **`build.sh` 打包修复**：`build/setup.bat` 改为按 UTF-8 读写（原按 ASCII 解码含中文注释的模板会抛 `UnicodeDecodeError`、中断后续打包），并补齐 ZIP 清单内 `GUIDE.md` 的复制；`build.sh` 可完整产出便携 ZIP。

## [1.0.0] - 2026-12-16

> 全新起点：包含插件系统、Registry 服务、WASM 沙箱、办公文档与浏览器核心的当前实现。

### 插件系统

- **本地插件**：ZIP 安装/卸载、严格清单、路径穿越防护、清单 Ed25519 验签、整包 SHA256、权限确认与持续展示、启用/禁用与 MCP 工具注册。
- **插件市场**：签名索引读取/缓存/离线回退、浏览/搜索/安装、同 ID 升级与一版回滚、依赖检查与卸载保护、外部运行时只检测不安装、统一阶段错误与最近错误。
- **工具链与示例**：`cmd/plugincheck`、`cmd/pluginsign`、`docs/examples/` 示例插件与作者/审核文档；`cmd/plugine2e`、`cmd/pluginchat` 验证辅助工具。
- **Win7 验证**：Win7 SP1 x64 VM 双架构自检与 UI 探针通过，插件生命周期、断网本地安装、真实模型工具调用和 evalrun 已验证。
- **依赖来源**：`PluginConfig.IndexURL` / `PreviousIndexURL` 记录插件来源索引；安装、启用、预览、升级、回滚都会拒绝跨索引源依赖。
- **缺失依赖一键安装**：市场预览新增「安装缺失依赖」，按拓扑顺序安装并启用依赖，失败回滚本次新增；版本冲突、跨源和依赖环仍拒绝。插件 CLI 由 `pluginctl` 与主程序 `plugin` 子命令提供。
- **权限快照与升级确认**：安装/启用时记录 `ConsentedPermissions`；市场升级若新版本申请更多权限会被拒绝，预览页红色列出新增权限，用户确认后才带 `AllowPermissionExpansion` 重试；回滚同步恢复上一版权限快照。
- **边界**：插件不是沙箱；清单签名不覆盖代码；官方市场已发布 `csv-tools`、`hash-verify`、`image-tools`、`json-tools`、`log-analyzer`、`pdf-tools`、`text-encode` 7 个插件（`example-echo` 已 yank，仅作链路冒烟）；registry 托管服务/审核后台由 `cmd/registryserve` 提供，病毒扫描引擎与审核运营仍属部署配置。

### Registry 服务

- **MVP 后端**：新增 `cmd/registryserve` + `internal/registryservice`：bbolt 元数据/审计、隔离区上传、签名校验、维护者审核、公开索引与插件下载、可选 GitHub OAuth。索引签名仍由离线 `registryadmin` 完成。
- **审核 SLA 与显式替换**：`-review-sla` 记录到期时间，新增 `/api/v1/queue` 和 `/api/v1/metrics`；维护者可用 `replace=1` + 原因 + 旧 SHA256 发起同版本替换，旧包归档、pending 记录新旧哈希，替换同样走多审核者批准。
- **边界**：已带每 IP 限流、上传大小限制、可配置扫描钩子、备份/恢复和多审核者批准；GitHub OAuth 已用真实账号联调成功。

### WASM 沙箱

- **wazero 接入**：按 ADR-014 新增纯 Go `wazero` v1.6.0 依赖，新增 `internal/pluginwasm`：WASI 仅 stdin/stdout/stderr，无文件系统/环境变量/网络，支持内存上限与超时。已通过 Go 1.20、宿主 amd64/386 与 Win7 amd64/386 spike。
- **WASM 宿主模式**：新增 `--wasm-host`；清单 `mcp.command` 以 `.wasm` 结尾时自动由宿主沙箱启动，暂不接受 `mcp.args`/`mcp.env`。
- **WASM MCP 回归**：新增 Rust WASI echo MCP 测试模块（源码与预编译 wasm 入库），`TestMCPServerOverWASM` 覆盖 `initialize`/`tools/list`/`tools/call`；Win7 amd64/386 已跑通 hello WASI 与 MCP 模块。
- **官方索引镜像回退**：官方默认源网络失败时自动尝试 Gitee 镜像；签名仍用同一把官方公钥校验。私有源不会自动外发。
- **HTTP 白名单与能力确认**：清单新增可选 `mcp.http_hosts`；`net.http` 只在该白名单存在时开放。安装预览会列出 WASM 能力并要求勾选确认，启用确认弹窗重复展示能力与 HTTP 白名单。
- **显式能力函数**：`harness.log` / `harness.read_file` / `harness.write_file` / `harness.http_get`；默认拒绝，读写需显式开启且限制在工作区内（解析符号链接/junction），HTTP 需开启并配置域名白名单。清单 `fs.read`/`fs.write` 映射到文件能力，`net.http` 暂不自动开放。新增 Rust 能力测试模块与 `TestCapabilityHostFunctions`（含路径穿越与域名白名单拒绝），Win7 amd64/386 实测。
- **能力授予与调用预算**：扩展页可对已装 WASM 插件逐项授予/撤销 `fs.read` / `fs.write` / `net.http`，撤销记录写入 `disabled_caps`，宿主启动参数同步收敛；`--wasm-host` 新增 `--max-host-calls`（默认 10000，超出返回 `-6`，`harness.log` 不计入）与 `--max-write-mb`（默认 64 MiB，超出返回 `-7`）。新增未授权导入、内存上限、损坏模块与写预算回归，并记录开发机基准（8.62 ms/op、2.90 MB/op）。wazero v1.6 没有指令级 fuel API，纯计算仍由墙钟超时终止。
- **WASM 写前备份**：`write_file` 覆盖已有文件前把原内容备份到 `数据目录/wasm-write-backups/<run>`（含 `manifest.txt`，保留 7 天），单次运行备份上限 64 MiB，失败返回 `-8` 并拒绝写入；工具调用本身仍走主程序 `ask`/`plan` 权限策略。

### 办公文档

- **旧版 Excel `.xls` 读取**：新增 BIFF8 解析（OLE 复合文档复用 excelize 已带入的 `mscfb` 依赖），支持共享字符串（含 CONTINUE 跨段）、LABELSST/LABEL/NUMBER/RK/MULRK/BOOLERR/FORMULA 缓存值与 STRING；`datatable`、`read_file`、`excel_sheet`、资料库与附件导入均可读，加密文件和 BIFF5 给出明确错误。
- **PDF 文本层提取**：新增零依赖 PDF 读取（间接对象、对象流、Flate/ASCIIHex、PNG 预测器、页面树资源继承、WinAnsi 与 ToUnicode CMap），`read_file`、资料库与附件可提取 PDF 文本；加密 PDF 与扫描件（需要 OCR）明确不支持。

### 界面与交互

- **UI 一致性批次 A**：设置页空态/错误态统一为状态卡片 `stateBlock`；新增快捷键帮助面板（`?` 或命令面板打开，含 `<kbd>` 样式与快捷键总表）；语法高亮颜色改为主题令牌（`--tok-*`，浅色/深色/高对比各一套）；命令面板补充“设置 · 模式与偏好”。静态 UI 校验增至 118 项。

### 设置

- **拆分“模式与偏好”**：创造力（温度）、思考强度、用户全局指令、运行模式卡片与自定义参数从“模型与端点”独立成一页，设置导航变为 8 页；模型页只保留端点接入与默认工作目录。

### 模型与端点兼容

- **多条 system 消息自动合并**：部分 OpenAI 兼容端点只接受一条、且必须位于开头的 system 消息（400 `system message must be at the beginning`）。稳定段/动态段两条 system 消息被拒绝时，自动合并为一条重发一次，并在本次会话记住该端点，后续请求直接合并；正常端点仍保持两段，以命中提示缓存。

### MCP 与子进程

- **关闭路径去重**：MCP 客户端的 `Close`/`reap` 共享同一个 `exec.Cmd.Wait` 完成信号，并且只在 `taskkill`/Job 终止都失败时才兜底 `Process.Kill`，避免对已退出进程重复 `TerminateProcess`。

### 输入框

- **附件入口合并**：回形针改为两项菜单（图片或文件 / 从本机选图片），移除重复的图片按钮；原生选图保留原图路径，消息中明确原图只读、修改只写会话副本。

### 流式与会话恢复

- **附件选择修复**：输入框回形针与资料库导入的文件选择恢复可用。
- **流式空闲超时**：持续吐字的慢速流不再被总超时误杀；首包/中途静默超时会给出明确提示，5xx/504 错误文案更可读。
- **切换会话不丢正文**：切走再切回正在运行的会话会恢复已生成的正文与思考内容，避免看起来像“回复不完整”。

### 会话与侧栏

- **切换会话不再移动侧栏位置**：切换前落盘只保存内容、不刷新 `Updated`，来回切换不会把未手动排序的会话顶到“最新在前”的位置。
- **会话拖动排序**：侧栏会话支持拖动调整组内顺序，顺序持久化到本机 `session-order.json`；新会话仍按“最新在前”置顶，归档或换组不会串位。
- **会话隔离工作区**：会话右键可创建独立 git worktree（主仓库同级 `.w7h-worktrees`，分支 `w7h/<会话>`），该会话的引擎只在隔离目录里读写，并行会话不再互相覆盖；隔离标记、打开目录、移除（未提交改动默认拒绝，可强制删除）与删除会话前的保护一并接入。

### 浏览器核心

- **M2 能力落地（Chromium 109 x64）**：browser 级 CDP `sessionId` 路由；隔离 BrowserContext（Cookie/cache/localStorage/默认权限）；跨域 iframe/OOPIF；元素句柄失效重试；closed shadow root 定位。
- **WebView2 能力边界**：Context 隔离、OOPIF、closed shadow（显式 `closed=` 选择器）返回 `unsupported_capability`，不静默降级；普通选择器零命中保持正常无匹配/等待语义；需要 M2 能力时使用 `browser.engine=chromium109`。
- **回归与限制**：M2 的 7 组回归场景已覆盖（`-race -count=20` 零失败）；Win7 真机与 4GB 内存结论仍归 SPEC-019 release gate，SPEC-028 的 flake/P95 基线仍待传输层定稿后重测。
- **M3 文件与文档能力（Chromium 109 x64）**：文件选择器拦截与单/多文件上传（隐藏 input、frame/shadow/OOPIF）；受控流式下载（Browser/Page 双路径、进度事件、等待落稳、大小与 SHA256 校验、同名防覆盖、只读拒绝）；`Page.printToPDF` 按参数打印并通过 `IO.read` 流读取、原子发布；全页/元素 clip/PNG/JPEG/scale 截图与 DPR 尺寸校验；统一产物记录、白名单/链接逃逸防护、只读策略、结构化审计与用户产物保留。默认本地白名单根为 `DownloadsDir()`，`browser.allowed_local_paths` 可追加；用户产物不受 `browser.artifacts_retention_days` 清理。
- **M3 能力边界与回归**：M3 增强能力仅 Chromium 109 声明，WebView2/未声明引擎 fail closed 返回 `unsupported_capability`，默认当前视口失败截图保持兼容；未新增模型工具、M5 仿真或 M6 视觉回归/录屏。新增 `TestM3E2E*` 真实 Chromium 109 回归、敏感日志脱敏/产物保留验证、ST80/ST81 自检用例与重生成的能力矩阵；Win7 真机结论仍归 SPEC-019 release gate。
- **M4 网络观测/HAR、Fetch 路由 Mock 与改写（Chromium 109）**：新增 `CapabilityHAR`/`CapabilityRoute`、`HARRecorder`/`Router` 可选接口与 `har_failed`/`route_failed`/`route_pattern_invalid` 稳定错误码；`page/har.go` 采集 Network 事件生成 HAR 1.2（显式 start/stop、单 page、响应体默认采集且单条 1 MiB 截断 `_w7hTruncated`、有界队列与 entries 上限丢最旧计数、生成时脱敏、导出走白名单/防覆盖/审计）；`page/route.go` 实现 Context 级 Fetch 规则表（glob `**`/`*`、method/resourceType 过滤、allow/block/fulfill/continue、fulfill 延迟与 Content-Type 推断、改写 URL/method/headers/postData、相对改写 URL 解析、OOPIF/新页自动对齐、单所有者 guard 仲裁与只读动态降级）；`browser_network` 提供 `route_add/route_clear/mock`，`browser_har` 提供 `start/stop/export/list`（分页默认 100 最大 500）。
- **M4 HTTP Auth、Service Worker 与离线/限速（Chromium 109）**：新增 `CapabilityAuth`/`CapabilityNetworkEmulation`、`Authenticator`/`NetworkEmulator` 可选接口与 `auth_failed`；Fetch `authRequired` 自动应答（凭据仅内存、按 `(origin,scheme,realm)` 3 次上限后放行 401、日志零凭据）、`ClearHTTPAuth` 恢复默认；`Network.setBypassServiceWorker`、`ServiceWorker.enable/unregister(scopeURL)`、`Network.emulateNetworkConditions`（offline/slow-3g/fast-3g + 自定义 latency/download/upload，neutral 复位，Context 级对现有/新页/OOPIF 生效）；只读下按 SPEC-049 决策表拒绝 R4–R10 并审计、允许 R3/R11/清理/被动观测；活动附加页（`Manager.CorePage`）纳入引擎隐式 Context，保证工具链稳定。
- **M4 工具、fixture 与回归**：`browser_har`/`browser_network` 注册（工具总数 7→9，旧 7 个不变；按 action 审批，`browser_network` 需审批、`browser_har export` 需审批）；fixture 站新增 `/api/data`、`/api/large`、`/secure`（固定测试敏感字段）、`/sw-marker` 与 `secure.html`；新增 `TestM4E2E*` 五组真实浏览器回归（HAR/脱敏/截断/OOPIF、Mock/改写、401、SW/离线/限速、只读组）、ST82/ST83 自检用例（无 Chromium 109 时 skip，总数 81→83）、单元/工具/fixture 回归与双架构构建；`TestM4E2E*` 已纳入 CI `e2e-browser` 零 Skip 门禁并在 GitHub Actions run `50708937053` 用 Chromium 109.0.5414.0 真机通过（`E2E 通过：158 个用例，0 skip`，ST82/ST83 也在 staged Chromium 下通过；`TestM4 -race -count=20` 20 轮压测尚未执行）；Win7 真机结论仍归 release gate。
- **M5 Cookie/Storage/storageState（Chromium 109）**：新增 `CapabilityStorage` 与 M5 稳定错误码；Context 级 `CookieStore`（`Storage.*` + `browserContextId` 隔离，Cookie JSON/Netscape/Playwright storageState 导入导出）、`StorageStateManager`（Export/Import + 文件保存/加载，白名单/防覆盖/只读/审计，默认 Playwright JSON / Netscape cookies，可选 Windows DPAPI 加密）、Page 级 `WebStoragePage`（localStorage/sessionStorage 读写删清）；`ContextOptions.StorageState` 创建期导入 Cookie 并在首个导航前写入 localStorage，支持跨隔离 Context 登录态复用；凭据/存储值不进入日志与审计。
- **M5 设备仿真与权限（Chromium 109）**：新增 `CapabilityEmulation`、`ContextOptions` 扩展字段（Viewport/UA/Accept-Language/Platform/Locale/Timezone/Geolocation/ColorScheme/ReducedMotion/CPUThrottlingRate）；Context 级 `EmulationController` 创建时应用 + 运行时更新 + 新页继承（`AcceptLanguage` 为空时由 `Locale` 推导 `acceptLanguage`，运行时 `SetLocale` 同步刷新后续请求头，已加载页 `navigator.language` 随重载/新页刷新），`DevicePreset` 提供 `iphone-13`/`pixel-5`/`win7-small`；`PermissionManager` 与 `ContextOptions.Permissions`（默认拒绝，支持 geolocation/notifications/clipboard-read/clipboard-write 映射，`ResetPermissions` 复位）；网络限速复用 M4 `NetworkEmulator`。
- **M5 fixture、自检与回归**：fixture 站新增 `emulation.html` 与 `/m5/echo`；新增 `TestM5E2E*` 三组真实 Chromium 109 回归（storageState 复用与 DPAPI、设备/语言/时区/地理/权限/离线、设备预设与隔离）与 ST84/ST85 自检（无 Chromium 109 时 skip，总数 83→85）；新增 `docs/browser-core-m5-plan.md` 与 SPEC-058..064 票据；三组 `TestM5E2E*` 已纳入 CI `e2e-browser` 零 Skip 门禁，在 GitHub Actions run `50719940810` 用 Chromium 109.0.5414.0 真机通过（`E2E 通过：162 个用例，0 skip`；staged selftest `PASS=84 FAIL=0 SKIP=1 TOTAL=85`，ST84/ST85 真机通过；首跑/二轮问题已由 `a809620`/`37f5941` 修复：localStorage 初始化脚本、`emulation.html` CSS、内嵌 `time/tzdata`、Locale→AcceptLanguage 推导）；`TestM5E2E -race -count=20` 20 轮压测尚未执行；M5 不新增模型工具，Win7 真机结论仍归 release gate。
- **M6 Trace / 离线查看器（Chromium 109）**：新增 `CapabilityTrace`、`TraceRecorder`、`trace_failed`/`invalid_trace` 与 `trace` 产物/本地动作；采集 action/navigation/load/console/pageerror/dialog 时间线，每个 locator 动作步骤（含失败）记录 PNG 截图、脱敏 DOM 摘要、console 尾部与网络计数/摘要；默认有界 `MaxEvents=2000`/`MaxSteps=200`/`MaxNetworkEntries=500` 超限丢新计数；生成时对 URL/console/DOM/网络摘要强制脱敏；zip 含 `trace.json`、离线 `viewer.html` 与 `steps/`，显式导出走白名单/防覆盖/只读拒绝/审计。
- **M6 Screencast 帧序列与可选 WebM（Chromium 109）**：新增 `CapabilityVideo`、`ScreencastRecorder`、`video_failed`/`invalid_video` 与 `video` 产物/本地动作；`Page.startScreencast` 默认 PNG 有界帧捕获（`MaxFrames=300`/`MaxBytes=64MiB`）、逐帧 ack、离线帧序列 zip（`frames/` + `index.json` + `viewer.html`）；WebM 仅由调用方显式提供 `FFmpegPath` 时通过外部 ffmpeg 编码（不内置 ffmpeg）。
- **M6 视觉回归与失败自动归档（Chromium 109）**：新增 `CapabilityVisual`、`VisualRegression`、`visual_failed`/`invalid_visual` 与 `baseline`/`diff` 产物及本地动作；纯 Go PNG 像素 diff/阈值/差分图/尺寸不一致检测，`CaptureLocator` locator clip 截图，缺失 baseline 拒绝、`ApproveBaseline` 要求非空 `Approver` 并原子创建/更新、compare 不自动改 baseline；声明 `CapabilityTrace` 的引擎失败时自动归档 `trace.zip`/`har.har`（活动录制非停止快照或最小合法回退）与活动录屏 `video.zip`；新增 `trace.html`/`visual.html`/`screencast.html`、三组 `TestM6E2E*`（纳入 `e2e-browser` 零 Skip 门禁）、ST86/ST87 自检（总数 85→87）、`docs/browser-core-m6-plan.md` 与 SPEC-065..071；GitHub Actions run `50729138433`（Chromium 109.0.5414.0）真机通过（`E2E 通过：168 个用例，0 skip`；staged selftest `PASS=86 FAIL=0 SKIP=1 TOTAL=87`，ST86/ST87 真机通过；首轮问题由 `13b66f1` 修复），`TestM6E2E -race -count=20` 未执行、Win7 真机结论仍归 release gate。
