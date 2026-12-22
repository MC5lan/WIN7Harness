# 插件市场 Spec 索引 / Spec Index

> 浏览器核心（Playwright-core 路线）票据是另一条线，见 [browser-core-index.md](browser-core-index.md)：M2（SPEC-033…041）、M3（SPEC-042…048）、M4（SPEC-049…057）、M5（SPEC-058…064）、M6（SPEC-065…071）、M7（SPEC-072…078）与 SPEC-039 迁移均已完成（done）；SPEC-026 AC-7 的 WebView2 路径待复测；Win7 SP1 x64 VM 已归档自检（ST78–ST89）与 Chromium 109 冒烟（2026-12-21），完整 M2–M7 E2E 与 20 轮 `-race` 在开发机 / GitHub Actions 验证；插件市场线最新票据为 SPEC-029。

状态：**M1 已落地；索引/缓存（SPEC-007）、市场浏览/安装（SPEC-008）、依赖检查（SPEC-009）、运行时检测（SPEC-010）、升级/回滚（SPEC-011）、错误模型（SPEC-012）、工具链/示例（SPEC-013）已完成；Win7 双架构实机验证（SPEC-014）已通过；官方静态签名索引、registry 托管服务/审核后台（SPEC-030）及插件源码/文档/工具已整体迁至独立官方插件仓库 `zarakane1337-arch/WIN7Harness-Official-Plugins`（本仓库仅保留客户端插件运行时 `pkg/plugin/` 等）；官方市场已发布 7 个插件（`example-echo` 已 yank，仅作链路冒烟）；SPEC-031 WASM 插件运行时已收口 done（wazero v1.7.3 + 函数调用预算，2026-12-18）**
需求来源：[../requirements.md](../requirements.md)
架构：[../ARCHITECTURE.md](../ARCHITECTURE.md) · 规范：官方插件仓库 <https://github.com/zarakane1337-arch/WIN7Harness-Official-Plugins> · 决策：[../decisions.md](../decisions.md)
实现状态：插件规范与工具链已迁至官方插件仓库；本仓库客户端插件运行时见 `pkg/plugin/`。

## 1. 票据列表

| ID | 标题 | 状态 | 优先级 | 依赖 | 覆盖需求 | 文件 |
| :-- | :--- | :--- | :-- | :--- | :--- | :--- |
| SPEC-001 | 定义插件清单与配置数据模型 | done | P1 | — | FR-1/2/17；NFR-2/10 | [SPEC-001](SPEC-001-plugin-manifest-config.md) |
| SPEC-002 | 安全安装与卸载本地插件包 | done | P1 | 001 | FR-3/12；NFR-4/9 | [SPEC-002](SPEC-002-safe-install-uninstall.md) |
| SPEC-003 | 将启用插件接入 MCP 并注册工具 | done | P1 | 001 | FR-11/14；NFR-6/10 | [SPEC-003](SPEC-003-plugin-mcp-registration.md) |
| SPEC-004 | 在任务运行中拒绝插件生命周期操作 | done | P1 | 003 | FR-11/12；ADR-005 | [SPEC-004](SPEC-004-lifecycle-runtime-guard.md) |
| SPEC-005 | 展示插件权限并在安装启用前确认 | done | P1 | 001, 002 | FR-10；NFR-7；ADR-006 | [SPEC-005](SPEC-005-permissions-consent.md) |
| SPEC-006 | 校验作者签名与插件包哈希 | done | P1 | 001, 002 | FR-7；NFR-7 | [SPEC-006](SPEC-006-signature-hash.md) |
| SPEC-007 | 读取并缓存市场索引（含离线与私有源） | done | P2 | 006 | FR-4/15；NFR-3/5 | [SPEC-007](SPEC-007-market-index.md) |
| SPEC-008 | 提供市场浏览搜索与一键安装更新 | done | P2 | 002, 007 | FR-5/6/16；NFR-5 | [SPEC-008](SPEC-008-market-ui.md) |
| SPEC-009 | 解析插件间依赖并保护被依赖项 | done | P2 | 007 | FR-8；ADR-007 | [SPEC-009](SPEC-009-plugin-dependencies.md) |
| SPEC-010 | 检测插件所需外部运行时 | done | P2 | 001 | FR-9；ADR-007 | [SPEC-010](SPEC-010-runtime-detection.md) |
| SPEC-011 | 支持同 ID 升级与一版回滚 | done | P2 | 003, 006, 009 | FR-13；NFR-9；ADR-010 | [SPEC-011](SPEC-011-upgrade-rollback.md) |
| SPEC-012 | 统一插件错误模型与可观测性 | done | P2 | 002 | FR-16；NFR-7/8 | [SPEC-012](SPEC-012-error-observability.md) |
| SPEC-013 | 产出索引规范校验工具与示例插件 | done | P2 | 007 | M4；FR-4/7/8 | [SPEC-013](SPEC-013-registry-tooling-examples.md) |
| SPEC-014 | 完成插件功能 Win7 双架构验证 | done | P3 | 全部 | NFR-1/2；M5 | [SPEC-014](SPEC-014-win7-validation.md) |
| SPEC-029 | 官方签名索引与默认市场源 | done | P1 | 007, 008, 013 | FR-4；ADR-009 | [SPEC-029](SPEC-029-official-index.md) |
| SPEC-030 | 官方 registry 托管服务与审核后台 | done | P1 | 029 | FR-4/5/6；ADR-009 | [SPEC-030](SPEC-030-registry-service.md) |
| SPEC-031 | WASM 插件运行时与能力沙箱 | done | P2 | 003 | ADR-001/006 | [SPEC-031](SPEC-031-wasm-plugin-runtime.md) |

## 2. 需求覆盖表

### 2.1 功能需求

| 需求 | 票据 | 状态 |
| :--- | :--- | :--- |
| FR-1 插件包格式 | SPEC-001, SPEC-002 | 覆盖 |
| FR-2 清单解析 | SPEC-001 | 覆盖 |
| FR-3 本地 ZIP 安装 | SPEC-002 | 覆盖 |
| FR-4 官方索引 | SPEC-007, SPEC-013, SPEC-029 | 覆盖（Q1 已确认：强制签名；官方静态索引已落地） |
| FR-5 市场浏览与搜索 | SPEC-008 | 覆盖 |
| FR-6 一键安装与更新 | SPEC-008 | 覆盖 |
| FR-7 签名与哈希 | SPEC-006, SPEC-013 | 覆盖 |
| FR-8 插件间依赖 | SPEC-009, SPEC-013 | 覆盖 |
| FR-9 外部运行时检测 | SPEC-010 | 覆盖 |
| FR-10 权限声明与展示 | SPEC-005 | 覆盖（Q2 未决） |
| FR-11 启用与禁用 | SPEC-003, SPEC-004 | 覆盖 |
| FR-12 卸载 | SPEC-002, SPEC-004 | 覆盖 |
| FR-13 升级与回滚 | SPEC-011 | 覆盖 |
| FR-14 MCP 注册与工具可见性 | SPEC-003 | 覆盖 |
| FR-15 离线与私有源 | SPEC-007 | 覆盖 |
| FR-16 错误与可观测性 | SPEC-012, SPEC-008 | 覆盖 |
| FR-17 兼容旧配置 | SPEC-001 | 覆盖 |

### 2.2 非功能需求

| 需求 | 票据 | 状态 |
| :--- | :--- | :--- |
| NFR-1 平台 | SPEC-014 | 覆盖 |
| NFR-2 构建 | SPEC-001, SPEC-014 | 覆盖 |
| NFR-3 离线 | SPEC-007 | 覆盖 |
| NFR-4 压缩包安全 | SPEC-002 | 覆盖 |
| NFR-5 启动性能 | SPEC-007, SPEC-008 | 覆盖 |
| NFR-6 工具预算 | SPEC-003 | 覆盖 |
| NFR-7 日志 | SPEC-005, SPEC-006, SPEC-012 | 覆盖 |
| NFR-8 隐私 | SPEC-012 | 覆盖 |
| NFR-9 可回滚 | SPEC-002, SPEC-011 | 覆盖 |
| NFR-10 命名 | SPEC-001, SPEC-003 | 覆盖 |

## 3. 明确延期 / 不做

| 项 | 原因 | 来源 |
| :--- | :--- | :--- |
| UI 面板/主题/技能/命令/Hook 混合包 | 范围外，仅工具插件 | requirements §3.2 |
| 自动下载/安装运行时 | 明确不做，只检测 | ADR-007 |
| 后台静默更新 | 与离线/无遥测原则冲突 | ADR-008 |
| 原生 32 位 Win7 VM | 已明确跳过；386 在 Win7 x64 WOW64 验证 | SPEC-014 |
| 插件市场评分/下载量/付费 | 不在首版范围 | requirements §3.2 |

> 注：官方 registry 运营后台与自助上传原列为本表延期项，后续已由 SPEC-030 交付（`cmd/registryserve` + `internal/registryservice`，见 ADR-015）。

## 4. 依赖顺序（建议实施顺序）

```text
批次 1（基础 M1）
  SPEC-001 → SPEC-002 → SPEC-003 → SPEC-004
  并行：SPEC-005、SPEC-006、SPEC-010、SPEC-012（均在 001/002 之后）

批次 2（市场 M2/M3，Q1 已确认）
  SPEC-007 → SPEC-008
  SPEC-007 → SPEC-009 → SPEC-011
  SPEC-007 → SPEC-013

批次 3（验证 M5 / 官方源）
  SPEC-014（全部完成后）
  SPEC-029（官方静态索引与默认市场源；合并浏览器核心票据时由 SPEC-015 重编号）
```

依赖无环；`007/008/009/010/011/012/013/015` 已实现为 `done`，`014` 已在 Win7 SP1 x64 VM 完成双架构实测并标为 `done`。`015` 的默认 raw URL 首次拉取仍需在推送后做 Win7 VM 网络回归。

## 5. 就绪条件检查

| 票据 | 范围清楚 | 验收可测 | 依赖已识别 | 无阻断未决 | 结论 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| 001 | 是 | 是 | — | Q2/Q3 有默认 | done |
| 002 | 是 | 是 | 001 | Q5/Q8 有默认 | done |
| 003 | 是 | 是 | 001 | 无 | done |
| 004 | 是 | 是 | 003 | 无 | done |
| 005 | 是 | 是 | 001/002 | Q2 有默认 | done |
| 006 | 是 | 是 | 001/002 | Q1 已确认 | done |
| 007 | 是 | 是 | 006 | Q1/Q4 已确认 | done |
| 008 | 是 | 是 | 002/007 | 更新已接 011 | done |
| 009 | 是 | 是 | 007 | 依赖已满足 | done |
| 010 | 是 | 是 | 001 | 无 | done |
| 011 | 是 | 是 | 003/006/009 | 依赖已满足 | done |
| 012 | 是 | 是 | 002 | 无 | done |
| 013 | 是 | 是 | 007 | 依赖已满足 | done |
| 014 | 是 | 是 | 全部 | 依赖全部 | done（Win7 VM 实测） |
| 015 | 是 | 是 | 007/008/013 | 推送后补 Win7 网络回归 | done（实现/本机验证） |

## 6. 未决问题汇总

| # | 问题 | 影响票据 | 建议默认 |
| :-- | :--- | :--- | :--- |
| Q1 | 索引是否强制签名 | 007, 008, 009, 011, 013 | **已确认：强制（ADR-013）** |
| Q2 | 权限枚举最终清单 | 001, 005 | 首版 5 项 |
| Q3 | `api_version` 兼容窗口 | 001, 011 | N 与 N-1 |
| Q4 | 私有源自定义公钥 | 007 | **已确认：允许显式导入（key_id）** |
| Q5 | 卸载保留数据 | 002, 011 | 默认删除 |
| Q6 | 是否提供 CLI | 008 | **已确认：提供 `pluginctl` 本地管理命令** |
| Q7 | 审核 SLA / 审核者 | 013 | 单人 7 天 |
| Q8 | 包最大体积 | 002 | 64 MB |

## 7. 状态变更记录

| 日期 | 变更 |
| :--- | :--- |
| 2026-12-09 | 创建 14 张票据；8 张 ready，4 张 blocked（Q1），2 张 draft |
| 2026-12-09 | SPEC-001/002/003/004 实现并验收为 done；`go test ./internal/plugin ./internal/core ./internal/mcp ./internal/agent ./internal/webchat` 通过 |
| 2026-12-09 | Q1 确认：索引强制签名（ADR-013）；SPEC-007 解除 blocked，008/009/011 仍等待依赖完成 |
| 2026-12-09 | SPEC-005/006 实现并验收为 done；扩展页插件 UI、权限确认、签名与哈希校验完成 |
| 2026-12-10 | 补齐 `requirements.md` / `plugin-spec.md` / `decisions.md`；M1 文档收口，索引/市场仍按 SPEC-007/008 推进 |
| 2026-12-10 | SPEC-007 索引/缓存/验签实现并验收为 done；SPEC-008/009 解除依赖阻塞为 ready，SPEC-011 仍等待 009 |
| 2026-12-10 | SPEC-008 市场浏览/搜索/安装实现并验收为 done；更新动作仍等待 SPEC-011 |
| 2026-12-10 | SPEC-009 依赖检查/卸载保护/环检测实现并验收为 done；SPEC-011 解除依赖阻塞为 ready |
| 2026-12-10 | SPEC-011 同 ID 升级/一版回滚实现并验收为 done；市场更新按钮接通 |
| 2026-12-10 | SPEC-010 运行时检测实现并验收为 done；安装/启用/升级接入 |
| 2026-12-10 | SPEC-012 阶段错误/脱敏/最近错误/panic 兜底实现并验收为 done |
| 2026-12-10 | SPEC-013 plugincheck/pluginsign/示例插件与作者文档完成；SPEC-014 解除依赖阻塞为 ready |
| 2026-12-10 | SPEC-014 Win7 SP1 x64 VM 实测完成：双架构自检 75/0/2、UI 269/269、插件生命周期/升级回滚/离线通过；补 DeepSeek 真实模型 `tool_call` 与断网错误横幅 270/270 截图；`win7_verified=true`，标为 done |
| 2026-12-10 | 新增官方签名索引票据（初编 SPEC-015，合并浏览器核心票据时重编号为 SPEC-029）：官方签名索引 `registry/`、默认 URL/公钥、双架构示例插件、`build-registry.ps1`、CI/Release 校验落地；本机 `plugincheck` 与 amd64/386 WOW64 生命周期通过，标为 done（Win7 raw URL 网络回归待推送后补） |
| 2026-12-11 | SPEC-009 AC-9 跨索引源检查落地：`PluginConfig.IndexURL` / `PreviousIndexURL` 记录来源，安装/启用/预览/升级/回滚统一校验 |
| 2026-12-11 | SPEC-009 AC-3 缺失依赖一键安装落地：`PlanDependencyInstall` 规划拓扑顺序，市场预览按钮执行安装/启用，失败回滚；版本冲突/跨源/环仍拒绝 |
| 2026-12-11 | 新增 SPEC-030（registry 托管服务/审核后台）与 SPEC-031（WASM 插件运行时）设计草案；两者 status=draft，未实现 |
| 2026-12-11 | ADR-014/015：WASM 若实现选纯 Go wazero（待 depguard 与 Win7 双架构 spike）；registry 服务端选单二进制 Go + bbolt + 本地磁盘 + GitHub OAuth |
| 2026-12-11 | wazero v1.6.0 spike 通过：Go 1.20、宿主 amd64/386、Win7 SP1 VM amd64/386；依赖已入主仓库，`internal/pluginwasm` 提供无文件/网络/环境变量的 WASI 沙箱与超时。MCP 集成仍未完成 |
| 2026-12-11 | WASM 宿主模式 `--wasm-host` 接入：`.wasm` 插件由宿主沙箱启动；新增 Rust WASI MCP echo 模块与 `TestMCPServerOverWASM`，Win7 amd64/386 的 hello WASI 与 MCP JSON-RPC 均通过 |
| 2026-12-11 | WASM 显式能力函数 `harness.log/read_file/write_file/http_get` 落地：默认拒绝，读写限工作区并解析链接，HTTP 需域名白名单；清单 `fs.read`/`fs.write` 已映射。Rust 能力模块 + `TestCapabilityHostFunctions`（含路径穿越/白名单拒绝），Win7 amd64/386 实测 |
| 2026-12-12 | WASM 权限收口：清单新增 `mcp.http_hosts`，`net.http` 只在白名单存在时开放；安装预览要求能力确认勾选，启用确认弹窗重复展示能力和 HTTP 白名单。燃料上限和独立能力管理 UI 仍未完成 |
| 2026-12-12 | Registry 服务补 SLA 与替换：`-review-sla`、`/api/v1/queue`、`/api/v1/metrics`；维护者用 `replace=1` + 原因 + 旧 SHA256 显式替换同版本，旧包归档、pending 记录新旧哈希，替换走多审核者批准 |
| 2026-12-12 | 官方索引增加 Gitee 镜像自动回退：默认源网络失败时尝试镜像，签名仍用官方公钥；私有源不自动外发。VM 本身仍受 DNS 限制 |
| 2026-12-15 | SPEC-031 补 WASM 能力授予 UI 与能力调用预算：`PluginConfig.disabled_caps`、扩展页逐项授予/撤销、`--max-host-calls`（默认 10000，超出返回 -6）；wazero v1.6 仍无指令级燃料 API，纯计算靠墙钟超时。`pluginctl` 本地 CLI 与 registry 审核后台按现状确认已落地，清理过期文档 |
| 2026-12-18 | SPEC-031 收口 done：wazero 升级到 v1.7.3（Go 1.20、零传递依赖）并实现函数调用预算（`--max-wasm-calls` 默认 2,000,000，0 关闭监听；超限终止并报“函数调用预算超限”）；WASM 插件支持 `mcp.args`/`mcp.env` 透传；写前备份（含新建文件 manifest）由 MCP 调用层导入会话 `/undo` 快照；修复 wasm-host module 参数须位于 flags 之后的问题。dev gate 测试与双架构构建通过；Win7 SP1 v1.7.3 真机复验归 SPEC-019 release gate |
| 2026-12-22 | 全面弃用 Gitee 镜像：删除 Gitee 同步工作流/分片脚本/引导下载器与 README Gitee 入口；软件更新与官方插件索引/插件包统一改走 `https://gh-proxy.com/` 前缀镜像（镜像优先、GitHub 直连兜底），签名与 SHA256 校验不变，私有源不外发 |
| 2026-12-23 | 镜像站从单一 gh-proxy.com 切换为 github.akams.cn 代理列表多线回退（github.tbap.top → gh.dpik.top → github-proxy.memory-echoes.cn → gh-proxy.com → GitHub 直连）；更新/插件/下载器全链路同步；高校镜像站不代理任意 GitHub Release/raw，不适用 |
