# 浏览器核心 Spec 索引 / Browser Core Spec Index

状态：**SPEC-015/016/017/018/019/020/021/022/023/024/025/027/028 已完成（done）；SPEC-026 done（Chromium 109 实测，WebView2 AC-7 待复测）； M2 已拆票（SPEC-033…038 done；SPEC-039 done（2026-12-21：`browser_tabs`/`browser_close`/`browser_export_table`/`browser_downloads(list)` 全部迁移；downloads list 聚合 core `DownloadPage.Downloads()` 完成记录并保留旧顶层目录兼容）；SPEC-040 done、SPEC-041 done（AC-1–AC-8 已完成并验证；CI 阻断由 stage-ci CI-20261215-01 解除））；M3 已完成（SPEC-042…048 done；SPEC-047 CI 阻断由 CI-20261217-01 解除；覆盖 FR-3.1…FR-3.3、M3-01..M3-13、NFR-4/5/7/8；M3 收尾实现证据见各票实现记录与 `docs/browser-core-decisions.md` M3 实测补充证据）；M4 已完成（2026-12-18 拆票：SPEC-049 done——12 方法+3 事件 Chromium 109 实测全 supported、只读决策表与错误码已定稿；SPEC-050 done——网络脱敏引擎共享包 `internal/browser/redact` 落地，SPEC-027 行为原样迁移不退化，`go list -deps` 无违禁包，NFR-6 样例扫描零命中；SPEC-051 done（网络采集与 HAR 1.2 生成导出，2026-12-19）；SPEC-052 done（Fetch 路由/Mock/请求改写与只读守卫集成，2026-12-20——四阶段 TDD，core 契约 `Router`/`RouteRule` 与 `route_failed`/`route_pattern_invalid` 稳定错误码、`CapabilityRoute` 能力位、glob 匹配器、Context 级注册表与 Fetch 扇出、requestPaused 有界队列分发与动态只读降级全部落地，`-race` 全绿，真机冒烟 `TestM4RouteSmoke` 已补跑通过（Windows 开发机 Chromium 109），证据见该票实现记录）；SPEC-053 done（HTTP Auth 自动应答，2026-12-21——`CapabilityAuth`/`Authenticator`、`auth_failed`、Fetch.authRequired 自动应答与同 realm 3 次上限后放行 401、只读拒绝与凭据零泄漏）；SPEC-054 done（Service Worker 控制与离线/限速仿真，2026-12-21——`CapabilityNetworkEmulation`/`NetworkEmulator`、offline/slow-3g/fast-3g 预设与自定义数值、neutral 复位、bypass/unregister 与只读决策表 R7–R11）；SPEC-055 done（`browser_har`/`browser_network` 两工具落地，工具总数 7→9，schema 冻结基线记录于票据，旧 7 工具零回归）；SPEC-056 done（fixture 增量 `api.html`/`/api/*`、`secure.html`/`/secure` 与 `internal/browser/m4_e2e_test.go` 五组 M4 E2E 用例交付；CI-20261221-02 已将 `TestM4E2E*` 纳入 `e2e-browser` 并在 run `50708937053` 用 Chromium 109.0.5414.0 真机通过（单轮，158 用例 0 skip；20 轮 `-race` 仍未执行））；SPEC-057 done（能力声明/ST82-ST83 自检/文档与索引一致性收尾，selftest 总数 81→83，ST82/ST83 在 staged Chromium 下自检通过；20 轮 `-race` 稳定性压测尚未执行，Win7 真机结论仍待 release gate））；口径见 `docs/browser-core-m4-plan.md` §0 与 ADR-009；M5 已完成（2026-12-21 拆票：SPEC-058 done（M5 契约与能力位——`CapabilityStorage`/`CapabilityEmulation`、五个 M5 错误码、ContextOptions 扩展字段与 BrowserCaller）；SPEC-059 done（CookieStore 与 JSON/Netscape/Playwright storageState Cookie 格式）；SPEC-060 done（WebStoragePage、StorageState 导出/导入/文件保存加载与 Windows DPAPI）；SPEC-061 done（EmulationController、设备预设与仿真参数校验）；SPEC-062 done（PermissionManager 与默认拒绝/显式授予）；SPEC-063 done（`emulation.html`、`/m5/echo` 与三组 `TestM5E2E*` 真机回归）；SPEC-064 done（ST84/ST85 自检总 85、文档/索引/CI 评审、`TestM5E2E` 纳入 `e2e-browser`；CI-20261221-03 的 run `50719940810`（head `37f5941`）8/8 job success：Chromium 109.0.5414.0 下 `E2E 通过：162 个用例，0 skip`，三组 `TestM5E2E*` 全 PASS，staged selftest `PASS=84 FAIL=0 SKIP=1 TOTAL=85`、ST84/ST85 真机通过，无 Chromium selftest `PASS=76 FAIL=0 SKIP=9 TOTAL=85`；20 轮 `-race` 与 Win7 真机仍 `deferred: release gate`））；口径见 `docs/browser-core-m5-plan.md` §0；M6 已完成（2026-12-21 拆票：SPEC-065 done（M6 契约与能力位——`CapabilitiesM6`/六个错误码/产物与本地动作/trace/video/visual 类型与纯 Go PNG diff）；SPEC-066 done（Trace 采集/脱敏/zip/离线查看器）；SPEC-067 done（Screencast 帧序列与可选外部 ffmpeg WebM）；SPEC-068 done（视觉回归 locator clip/baseline diff/阈值/审批）；SPEC-069 done（失败自动归档 screenshot/trace/HAR/活动录屏帧）；SPEC-070 done（fixture `trace.html`/`visual.html`/`screencast.html` 与三组 `TestM6E2E*`）；SPEC-071 done（ST86/ST87 自检总 87、文档/索引/CI 评审、`TestM6E2E` 纳入 `e2e-browser`；CI-20261221-04 的 run `50729138433`（head `13b66f1`）8/8 job success：Chromium 109.0.5414.0 下 `E2E 通过：168 个用例，0 skip`，三组 M6 E2E 全 PASS，staged selftest `PASS=86 FAIL=0 SKIP=1 TOTAL=87` 且 ST86/ST87 真机通过，无 Chromium selftest `PASS=76 FAIL=0 SKIP=11 TOTAL=87`；20 轮 `-race`/1080p 60s 未测与 Win7 真机仍 deferred））；口径见 `docs/browser-core-m6-plan.md` §0；M7 已完成（2026-12-21 拆票并完成 SPEC-072..078：`core.ValueReader`/`ElementFinder` 与 4 个 M7 错误码；Manager 命名隔离 Context 适配与 `InspectTarget` 活动 core.Page 修复；`internal/runner` 最小 YAML/JSON 场景、worker 池并行保序、重试/超时/fail-fast、7 类断言与软断言、失败证据与 HTML/JUnit/JSON 报告；`cmd/browser_run` CLI；复用旧 `browser_act`/`browser_network` 并新增 10 个高层工具（总数 9→19，ADR-012 更新旧 9/11 口径；core profile 默认旧 5 + `browser_find`/`browser_expect`，其余 `tool_search`/`tool_load`）；20 个 YAML 场景与浏览器/工具/CLI 真机 E2E；ST88/ST89 自检总 87→89；CI-20261221-05 最终 run `50744187310`（run_number 447，head `93db637`）8/8 job success：Chromium 109.0.5414.0 下 `E2E 通过：179 个用例，0 skip`，五个 M7 顶层用例全 PASS（serial 20/20 20.33s、parallel workers=4 20/20 8.05s），staged selftest `PASS=88 FAIL=0 SKIP=1 TOTAL=89` 且 ST88/ST89 真机通过，无 Chromium selftest `PASS=76 FAIL=0 SKIP=13 TOTAL=89`；M4–M7 20 轮 `-race` 与 1080p/60s 基线已由 CI-20261221-06（run `50756251492`，head `ca8e803`）补测：M4/M5/M6/M7/M7CLI/M7Tools 各 20/20 零 race/skip/fail，1080p/60s 默认上限 300 帧/约 5fps/zip 13.04MiB/Go 堆 14.15MiB、最大上限 2000 帧/约 33.33fps/zip 86.92MiB/Go 堆 67.19MiB；Win7 真机仍 deferred）**
需求来源：[../browser-core-requirements.md](../browser-core-requirements.md)
实施路径：[../browser-core-implementation-path.md](../browser-core-implementation-path.md)
决策记录：[../browser-core-decisions.md](../browser-core-decisions.md)
上游清单：[../browser-playwright-core-construction.md](../browser-playwright-core-construction.md)
插件市场票据（另一条线）：[index.md](index.md)

> 编号 015–028 为浏览器核心专用；插件市场线在 014 之后新增的官方索引票据已改用 SPEC-029，两线不复用编号。

## 1. 票据列表

| ID | 标题 | 状态 | 优先级 | 依赖 | 覆盖需求 | 文件 |
| :-- | :--- | :--- | :-- | :--- | :--- | :--- |
| SPEC-015 | 内置并启动独立 Chromium 109 | done | P1 | — | FR-0.1；NFR-4 | [SPEC-015](SPEC-015-chromium109-distribution.md) |
| SPEC-016 | 产出 CDP 能力矩阵并回填主引擎决策证据 | done | P1 | 015 | FR-0.2/0.3/0.4/0.7 | [SPEC-016](SPEC-016-cdp-capability-matrix.md) |
| SPEC-017 | 提供本地 fixture 测试站 | done | P1 | — | FR-0.5 | [SPEC-017](SPEC-017-local-fixture-site.md) |
| SPEC-018 | 支持 engine=chromium109 的配置与路径解析 | done | P1 | 015 | FR-0.8；NFR-4 | [SPEC-018](SPEC-018-engine-chromium109-flag.md) |
| SPEC-019 | 增加 Win7 浏览器冒烟验证入口 | done | P2 | 015, 017 | FR-0.6；NFR-3（release gate） | [SPEC-019](SPEC-019-win7-browser-smoke.md) |
| SPEC-020 | 定义浏览器核心接口与错误模型 | done | P1 | — | FR-1.1/1.11/1.12；NFR-8/10 | [SPEC-020](SPEC-020-core-interfaces-errors.md) |
| SPEC-021 | 支持九类选择器语法与 frame 注入引擎 | done | P1 | 020 | FR-1.2/1.3/1.4/1.5 | [SPEC-021](SPEC-021-selector-engine.md) |
| SPEC-022 | 实现 actionability 检查与自动滚动 | done | P1 | 021 | FR-1.6/1.7/1.8 | [SPEC-022](SPEC-022-actionability-scroll.md) |
| SPEC-023 | 实现点击与输入动作 | done | P1 | 022 | FR-1.9/1.10 | [SPEC-023](SPEC-023-click-and-input.md) |
| SPEC-024 | 支持多 Page、页面事件与弹窗处理 | done | P1 | 023 | FR-1.13/1.14/1.15 | [SPEC-024](SPEC-024-multi-page-events-dialog.md) |
| SPEC-025 | 支持导航与等待条件 | done | P1 | 020, 024 | FR-1.16 | [SPEC-025](SPEC-025-navigation-waiting.md) |
| SPEC-026 | 将 browser_observe/act 迁移到 Locator 且保持参数兼容 | done（WebView2 待复测） | P1 | 023, 025 | FR-1.17/1.18；NFR-5 | [SPEC-026](SPEC-026-tools-migration.md) |
| SPEC-027 | 动作失败时归档截图与 DOM 摘要 | done | P2 | 026 | FR-1.19；NFR-6（部分） | [SPEC-027](SPEC-027-failure-artifacts.md) |
| SPEC-028 | 交付 30 个 fixture 场景与性能基线 | done（2026-12-15 重测通过；AC-1/AC-4 由 SPEC-033 交付） | P1 | 021…027 | FR-1.1/1.20；NFR-1/2/5 | [SPEC-028](SPEC-028-fixture-suite-perf-baseline.md) |
| SPEC-033 | 交付 30 个 fixture 与旧工具回归网，作为 M2 开工资格 | done | P1 | 021…027 | SPEC-028 AC-1/AC-4；FR-1.20；NFR-5 | [SPEC-033](SPEC-033-m2-baseline-fixture-net.md) |
| SPEC-034 | 建立 browser 级 CDP 会话路由 | done | P1 | 033 | FR-2.2（M2-04/05）；NFR-8 | [SPEC-034](SPEC-034-browser-level-session-routing.md) |
| SPEC-035 | 支持隔离 BrowserContext 的创建、列举与销毁 | done | P1 | 034 | FR-2.1（M2-01..03/14）；NFR-9 | [SPEC-035](SPEC-035-isolated-browser-context.md) |
| SPEC-036 | 支持 frame tree、OOPIF 纳管与每 frame isolated world | done | P1 | 035 | FR-2.2（M2-06/07）、FR-2.3（M2-08/09） | [SPEC-036](SPEC-036-frame-tree-oopif-isolated-world.md) |
| SPEC-037 | 管理元素句柄生命周期并在失效后重试 | done | P1 | 036 | FR-2.3（M2-12/13） | [SPEC-037](SPEC-037-element-handle-lifecycle.md) |
| SPEC-038 | 支持 closed shadow root 内元素定位 | done | P1 | 036, 037 | FR-2.4（M2-11） | [SPEC-038](SPEC-038-closed-shadow-root.md) |
| SPEC-039 | 将 tabs/close/export_table/downloads 迁移到 core 接口 | done | P1 | 035 | NFR-5 | [SPEC-039](SPEC-039-legacy-tools-migration.md) |
| SPEC-040 | 交付 M2 回归套件与并行稳定性验证 | done | P1 | 037, 038, 039 | M2-15；NFR-9 | [SPEC-040](SPEC-040-m2-regression-suite.md) |
| SPEC-041 | 完成 M2 收尾：能力声明、CI 与文档一致性 | done | P2 | 040 | NFR-4；NFR-8；C-01..C-07 | [SPEC-041](SPEC-041-m2-closeout.md) |
| SPEC-042 | 建立统一产物记录、路径白名单与操作审计 | done | P1 | — | NFR-7/8；M3-12 | [SPEC-042](SPEC-042-m3-artifacts-path-audit.md) |
| SPEC-043 | 支持文件选择器拦截与多文件上传 | done | P1 | 042 | FR-3.1；NFR-7/8；M3-01..04/12/13 | [SPEC-043](SPEC-043-m3-file-upload.md) |
| SPEC-044 | 实现受控下载、完成等待与文件校验 | done | P1 | 042 | FR-3.2；NFR-7/8；M3-05..08/12 | [SPEC-044](SPEC-044-m3-controlled-download.md) |
| SPEC-045 | 支持按参数打印 PDF 并落盘 | done | P1 | 042 | FR-3.3；NFR-7/8；M3-09/12 | [SPEC-045](SPEC-045-m3-pdf.md) |
| SPEC-046 | 支持全页/元素截图并校验 DPR 尺寸 | done | P1 | 042 | FR-3.3；NFR-7/8；M3-10..13 | [SPEC-046](SPEC-046-m3-screenshot.md) |
| SPEC-047 | 交付 M3 端到端场景与双架构回归验证 | done | P1 | 043, 044, 045, 046 | NFR-4/5/7/8；M3-13 | [SPEC-047](SPEC-047-m3-e2e-regression.md) |
| SPEC-048 | 完成 M3 收尾：能力矩阵、selftest 与文档一致性 | done | P2 | 047 | NFR-4/8；M3-13 | [SPEC-048](SPEC-048-m3-closeout.md) |
| SPEC-049 | 实测 M4 CDP 能力矩阵并定稿只读决策表与错误码 | done | P1 | — | 前置（解除 §2.6 挂起条件）；M4-05/09/10/11 证据；决策表/错误码定稿 | [SPEC-049](SPEC-049-m4-capability-matrix-readonly-policy.md) |
| SPEC-050 | 建立网络脱敏引擎（共享契约） | done | P1 | 049 | M4-05；NFR-6 | [SPEC-050](SPEC-050-network-redaction-engine.md) |
| SPEC-051 | 支持网络采集与 HAR 1.2 生成导出 | done | P1 | 049, 050 | FR-4.1（M4-01..04）；M4-12 数据源 | [SPEC-051](SPEC-051-network-har.md) |
| SPEC-052 | 支持 Fetch 路由、Mock 与请求改写并集成只读守卫 | done | P1 | 049, 050 | FR-4.2（M4-06..08）；需求 §6.2 | [SPEC-052](SPEC-052-fetch-route-mock.md) |
| SPEC-053 | 支持 HTTP Auth 自动应答 | done | P1 | 049, 052 | FR-4.3（M4-09） | [SPEC-053](SPEC-053-http-auth.md) |
| SPEC-054 | 支持 Service Worker 控制与离线/限速仿真 | done | P1 | 049 | FR-4.3（M4-10/11） | [SPEC-054](SPEC-054-service-worker-emulation.md) |
| SPEC-055 | 交付 browser_har 与 browser_network 工具 | done | P1 | 051, 052, 053, 054 | M4-12；NFR-5/8 | [SPEC-055](SPEC-055-m4-tools.md) |
| SPEC-056 | 交付 fixture 增量与 M4 端到端回归套件 | done | P1 | 051, 052, 053, 054, 055 | M4-13；NFR-6 端到端证据 | [SPEC-056](SPEC-056-m4-fixture-regression.md) |
| SPEC-057 | 完成 M4 收尾：能力声明、selftest 与文档一致 | done | P2 | 056 | NFR-4/8；dev gate 汇总；M7 预算 9/11 | [SPEC-057](SPEC-057-m4-closeout.md) |
| SPEC-058 | M5 契约：能力位、错误码、ContextOptions 扩展与 BrowserCaller | done | P1 | — | FR-5.1/5.2 前置；NFR-8 | [SPEC-058](SPEC-058-m5-contracts-capabilities.md) |
| SPEC-059 | 实现 Cookie 读写、删除与多格式导入导出（M5-01/M5-02） | done | P1 | 058 | FR-5.1（M5-01/02） | [SPEC-059](SPEC-059-cookie-store.md) |
| SPEC-060 | 实现 localStorage/sessionStorage 与 storageState 保存加载及 DPAPI（M5-03..M5-06） | done | P1 | 058, 059 | FR-5.1（M5-03..06） | [SPEC-060](SPEC-060-storage-state-dpapi.md) |
| SPEC-061 | 实现设备/UA/语言/时区/地理位置/媒体/CPU 仿真与设备预设（M5-07..M5-10、M5-12） | done | P1 | 058 | FR-5.2（M5-07..10/12） | [SPEC-061](SPEC-061-emulation.md) |
| SPEC-062 | 实现权限授予与重置（M5-11） | done | P1 | 058, 061 | FR-5.2（M5-11） | [SPEC-062](SPEC-062-permissions.md) |
| SPEC-063 | 交付 M5 fixture 增量与端到端回归套件（M5-13） | done | P1 | 059..062 | M5-13；NFR-6/8 | [SPEC-063](SPEC-063-m5-fixture-e2e.md) |
| SPEC-064 | 完成 M5 收尾：能力声明、selftest 与文档一致 | done | P2 | 063 | NFR-4/5/6/7/8；dev gate 汇总 | [SPEC-064](SPEC-064-m5-closeout.md) |
| SPEC-065 | M6 契约地基：能力位、错误码、产物种类与 trace/video/visual 类型校验 | done | P1 | — | FR-6.1..6.4 前置；NFR-4/8 | [SPEC-065](SPEC-065-m6-contracts-capabilities.md) |
| SPEC-066 | 实现 Trace 采集、脱敏、zip 打包与 HTML 查看器（M6-01..M6-04） | done | P1 | 065 | FR-6.1（M6-01..04） | [SPEC-066](SPEC-066-trace-recorder-viewer.md) |
| SPEC-067 | 实现 Screencast 帧捕获与可选 WebM 编码（M6-05..M6-06） | done | P1 | 065 | FR-6.2（M6-05..06） | [SPEC-067](SPEC-067-screencast-video.md) |
| SPEC-068 | 实现视觉回归：locator clip、baseline/diff/阈值与审批（M6-07..M6-09） | done | P1 | 065 | FR-6.3（M6-07..09） | [SPEC-068](SPEC-068-visual-regression.md) |
| SPEC-069 | 扩展失败自动归档：自动保存 screenshot/trace/video/HAR（M6-10） | done | P1 | 066, 067 | FR-6.4（M6-10） | [SPEC-069](SPEC-069-failure-auto-archive.md) |
| SPEC-070 | 交付 M6 fixture 增量与端到端回归套件（M6-11） | done | P1 | 066..069 | M6-11；NFR-6/8 | [SPEC-070](SPEC-070-m6-fixture-e2e.md) |
| SPEC-071 | 完成 M6 收尾：能力声明、selftest ST86/ST87、文档与 CI 一致 | done | P2 | 070 | NFR-4/5/6/7/8；dev gate 汇总 | [SPEC-071](SPEC-071-m6-closeout.md) |
| SPEC-072 | M7 契约地基：ValueReader、M7 错误码与 Manager 隔离上下文适配 | done | P1 | — | FR-7.4/7.5 前置；NFR-4/8 | [SPEC-072](SPEC-072-m7-contracts.md) |
| SPEC-073 | M7 场景格式与解析：最小 YAML/JSON、严格校验、变量与标签/分片 | done | P1 | 072 | FR-7.1（M7-01/M7-03） | [SPEC-073](SPEC-073-m7-scenario-format.md) |
| SPEC-074 | M7 Runner 执行器与断言：worker 池、重试/超时、步骤执行、软断言聚合 | done | P1 | 073 | FR-7.1/7.2（M7-02/04/05） | [SPEC-074](SPEC-074-m7-runner-assertions.md) |
| SPEC-075 | M7 报告与 CLI：HTML/JUnit/JSON 报告、失败证据链接与 browser-run | done | P1 | 074 | FR-7.3/7.6（M7-06/07/11） | [SPEC-075](SPEC-075-m7-report-cli.md) |
| SPEC-076 | M7 Agent 工具与权限：10 个高层 browser_* 工具、稳定 schema、审批与只读矩阵 | done | P1 | 072, 074 | FR-7.4/7.5（M7-08/09/10） | [SPEC-076](SPEC-076-m7-tools-permissions.md) |
| SPEC-077 | M7 20 个 E2E 场景与真机回归：串/并行 Runner、失败报告证据、CLI 与 Agent 工具流程 | done | P1 | 074, 075, 076 | M7-12；NFR-4/6/8 | [SPEC-077](SPEC-077-m7-e2e.md) |
| SPEC-078 | M7 收尾：selftest ST88/ST89、文档/索引/ADR-012、CI 真机门禁与证据回填 | done | P2 | 077 | NFR-4/5/6/7/8；dev gate 汇总 | [SPEC-078](SPEC-078-m7-closeout.md) |

## 2. 需求覆盖表

### 2.1 M0 功能需求

| 需求 | 票据 | 状态 |
| :--- | :--- | :--- |
| FR-0.1 Chromium 109 分发与启动 | SPEC-015 | 覆盖 |
| FR-0.2 CDP 能力矩阵 | SPEC-016 | 覆盖 |
| FR-0.3 createBrowserContext 可用性 | SPEC-016 | 覆盖 |
| FR-0.4 OOPIF/flatten/isolated world | SPEC-016 | 覆盖 |
| FR-0.5 本地测试站 | SPEC-017 | 覆盖 |
| FR-0.6 Win7 验证入口 | SPEC-019 | 覆盖（release gate） |
| FR-0.7 主引擎 ADR 与证据 | SPEC-016 | 覆盖 |
| FR-0.8 engine=chromium109 | SPEC-018 | 覆盖（含真实 109 启动 E2E） |

### 2.2 M1 功能需求

| 需求 | 票据 | 状态 |
| :--- | :--- | :--- |
| FR-1.1 Locator 方法集 | SPEC-020（接口）、SPEC-028（方法级用例） | 覆盖 |
| FR-1.2 九类选择器 | SPEC-021 | 覆盖 |
| FR-1.3 严格模式 | SPEC-021 | 覆盖 |
| FR-1.4 注入引擎 | SPEC-021 | 覆盖 |
| FR-1.5 open shadow root | SPEC-021 | 覆盖 |
| FR-1.6 actionability 六条件 | SPEC-022 | 覆盖 |
| FR-1.7 遮挡检测 | SPEC-022 | 覆盖 |
| FR-1.8 自动滚动 | SPEC-022 | 覆盖 |
| FR-1.9 点击变体 | SPEC-023 | 覆盖 |
| FR-1.10 输入方式 | SPEC-023 | 覆盖 |
| FR-1.11 三类超时 | SPEC-020 | 覆盖 |
| FR-1.12 错误类型 | SPEC-020 | 覆盖 |
| FR-1.13 多 Page | SPEC-024 | 覆盖 |
| FR-1.14 页面事件 | SPEC-024 | 覆盖 |
| FR-1.15 Dialog | SPEC-024 | 覆盖 |
| FR-1.16 导航与等待 | SPEC-025 | 覆盖 |
| FR-1.17 observe 带 role/name/testid | SPEC-026 | 覆盖 |
| FR-1.18 act 支持 locator | SPEC-026 | 覆盖 |
| FR-1.19 失败产物 | SPEC-027 | 覆盖 |
| FR-1.20 30 个 fixture | SPEC-028（拆分后 AC-1 在 SPEC-033） | 覆盖 |

### 2.3 非功能需求

| 需求 | 票据 | 状态 |
| :--- | :--- | :--- |
| NFR-1 P95 < 150ms | SPEC-028 | 覆盖（2026-12-15 新传输层开发机基线：click P95 68.30ms / fill P95 73.73ms；Win7 待 release gate） |
| NFR-2 flake < 1% | SPEC-028 | 覆盖（2026-12-15 新传输层 20 轮零失败，flake 0%） |
| NFR-3 Win7 兼容 | SPEC-019（release gate） | 部分覆盖；M0–M7 全量待 M2+ |
| NFR-4 amd64/386 构建 | SPEC-015/018/028、SPEC-041、SPEC-047/048 | 覆盖（M3 amd64/386 构建通过） |
| NFR-5 旧工具不退化 | SPEC-026、SPEC-028、SPEC-033、SPEC-039、SPEC-047 | 覆盖 |
| NFR-6 无明文密钥 | SPEC-027（DOM 摘要脱敏） | 部分覆盖；HAR 脱敏待 M4 |
| NFR-7 上传下载白名单 | SPEC-042..046 | 覆盖（042、043、044、045、046 done） |
| NFR-8 结构化日志 | SPEC-020（Observer）、SPEC-027、SPEC-034、SPEC-036、SPEC-037、SPEC-042..048 | 覆盖（M2/M3 全部 done） |
| NFR-9 并行资源上限 | SPEC-035、SPEC-040 | 覆盖（M2） |
| NFR-10 引擎可替换 | SPEC-020 | 覆盖 |

### 2.4 M2 功能需求

| 需求 | 票据 | 状态 |
| :--- | :--- | :--- |
| FR-2.1 Context 创建/列举/销毁与四项隔离 | SPEC-035、SPEC-040 | 覆盖 |
| FR-2.2 多 target、sessionId 路由、OOPIF | SPEC-034、SPEC-036 | 覆盖 |
| FR-2.3 FrameLocator、每 frame isolated world、句柄生命周期 | SPEC-036、SPEC-037 | 覆盖（均已完成；句柄生命周期含事件失效、同归属重试与日志） |
| FR-2.4 closed shadow root | SPEC-038 | 覆盖 |
| M2-10 open shadow（已有能力） | SPEC-021（实现）、SPEC-040（回归） | 覆盖 |
| M2-15 跨域/隔离/shadow/并行测试 | SPEC-040 | 覆盖 |

### 2.5 M3 功能需求

| 需求 | 票据 | 状态 |
| :--- | :--- | :--- |
| FR-3.1 文件选择器拦截、多文件上传与路径白名单 | SPEC-043（共享策略 042） | 覆盖（043 done；共享 042 done） |
| FR-3.2 下载行为、事件、等待完成与 SHA256 校验 | SPEC-044（共享策略 042） | 覆盖（044 done；共享 042 done） |
| FR-3.3 `printToPDF`、全页/元素截图、格式/质量/DPR | SPEC-045、SPEC-046（共享产物 042） | 覆盖（045、046 done；共享 042 done） |
| M3-12 上传/下载/PDF/截图的权限与审计日志 | SPEC-042、SPEC-043、SPEC-044、SPEC-045、SPEC-046 | 覆盖（042、043、044、045、046 done） |
| M3-13 M3 端到端场景与双架构回归 | SPEC-047、SPEC-048 | 覆盖（047、048 done；CI-20261217-01） |

### 2.6 M4 功能需求（2026-12-18 拆票，口径见 `docs/browser-core-m4-plan.md` §0 与 ADR-009）

| 需求 | 票据 | 状态 |
| :--- | :--- | :--- |
| FR-4.1 采集 / HAR 1.2 / 生成时脱敏 | SPEC-050（脱敏）、SPEC-051（采集与 HAR） | 覆盖（050、051 done） |
| FR-4.2 路由 / Mock / 改写 + 只读共存（需求 §6.2） | SPEC-049（决策表）、SPEC-052 | 覆盖（049、052 done） |
| FR-4.3 HTTP Auth / Service Worker / 离线限速 | SPEC-053、SPEC-054 | 覆盖（053、054 done） |
| M4-12 请求日志与 HAR 导出工具 | SPEC-055 | 覆盖（055 done；`browser_har`/`browser_network` 落地，工具总数 7→9，schema 冻结基线见票据） |
| M4-13 测试（HAR 校验器 / Mock / 401 / SW / 离线） | SPEC-056 | 覆盖（056 done；fixture 增量与五组 `TestM4E2E*` 用例已由 CI run `50708937053` 在 Chromium 109.0.5414.0 上真机通过，单轮 `E2E 通过：158 个用例，0 skip`；20 轮 `-race` 未执行） |
| NFR-4 双架构构建 | SPEC-051..055、SPEC-057 | 覆盖（M4 期间 amd64/386 `go build ./...` 通过） |
| NFR-5 旧工具不退化 | SPEC-055、SPEC-056 | 覆盖（旧 7 个浏览器工具 schema/行为零变更，`go test ./internal/tools -run TestBrowser` 通过） |
| NFR-6 无明文密钥 | SPEC-050、SPEC-056 | 覆盖（050 单测级样例扫描零命中；056 fixture 固定测试敏感值与 `TestM4E2EHARPipeline` 零明文/`[REDACTED]` 断言已在 CI run `50708937053` 真机通过；原"部分覆盖"结论由 SPEC-057 收口更新） |
| NFR-8 结构化日志 | SPEC-049..056 | 覆盖（M4 全部 done；稳定错误码与审计日志落地） |

### 2.7 M5 功能需求（2026-12-21 拆票，口径见 `docs/browser-core-m5-plan.md` §0）

| 需求 | 票据 | 状态 |
| :--- | :--- | :--- |
| FR-5.1 Cookie / localStorage / sessionStorage / storageState / 登录态复用 / DPAPI | SPEC-058（契约）、SPEC-059（Cookie）、SPEC-060（StorageState/DPAPI） | 覆盖（058、059、060 done） |
| FR-5.2 设备/UA/语言/时区/地理位置/颜色方案/CPU 网络限速/权限授予与预设 | SPEC-058（契约）、SPEC-061（仿真/预设）、SPEC-062（权限） | 覆盖（061、062 done；网络限速复用 M4 SPEC-054） |
| M5-13 测试（登录态跨 Context、仿真截图、时区、离线） | SPEC-063（fixture+E2E）、SPEC-064（收尾） | 覆盖（063、064 done；fixture `emulation.html` + `/m5/echo`、CI 真机补跑见 CI 评审记录） |
| NFR-4 双架构构建 | SPEC-058..064 | 覆盖（amd64/386 构建通过） |
| NFR-5 旧工具不退化 | SPEC-064 | 覆盖（旧 7 个 + M4 两工具行为不变） |
| NFR-6 无明文密钥 | SPEC-059、SPEC-060、SPEC-062 | 覆盖（Cookie/localStorage/坐标/密文不入日志与审计；DPAPI 密文不含明文） |
| NFR-7 路径白名单 | SPEC-060 | 覆盖（storageState 文件保存/加载复用 LocalPathPolicy 与 `storage_state` 审计） |
| NFR-8 结构化日志 | SPEC-058..064 | 覆盖（`storage_failed`/`storage_state_invalid`/`invalid_emulation`/`emulation_failed`/`permission_failed` 稳定错误码） |

### 2.8 M6 功能需求（2026-12-21 拆票，口径见 `docs/browser-core-m6-plan.md` §0 与 ADR-011）

| 需求 | 票据 | 状态 |
| :--- | :--- | :--- |
| FR-6.1 Trace 事件模型 + 每步截图/DOM/console/网络摘要 + zip/查看器 | SPEC-065（契约）、SPEC-066（采集/脱敏/zip/viewer） | 覆盖（066 done） |
| FR-6.2 录屏（`Page.startScreencast`）与可选 WebM | SPEC-067 | 覆盖（067 done；WebM 需调用方显式外部 ffmpeg，不内置） |
| FR-6.3 视觉回归（locator clip、baseline/diff/阈值/审批） | SPEC-068 | 覆盖（068 done） |
| FR-6.4 失败自动归档 screenshot/trace/video/HAR | SPEC-069 | 覆盖（069 done；仅 CapabilityTrace 引擎启用，旧引擎不变） |
| M6-11 测试（trace 可打开、视频可播放、1px 改动能检测、失败一键归档） | SPEC-070（fixture+E2E）、SPEC-071（收尾） | 覆盖（070、071 done；fixture `trace.html`/`visual.html`/`screencast.html`、CI 真机见 CI 评审记录） |
| NFR-4 双架构构建 | SPEC-065..071 | 覆盖（amd64/386 构建通过） |
| NFR-5 旧工具不退化 | SPEC-071 | 覆盖（旧 9 工具行为不变，工具预算仍 9/11） |
| NFR-6 无明文密钥 | SPEC-066、SPEC-068、SPEC-069 | 覆盖（Trace 生成时脱敏 URL/console/DOM/网络；viewer 转义；最小 HAR 脱敏；截图像素不打码列入限制） |
| NFR-7 路径白名单 | SPEC-065、SPEC-066、SPEC-067、SPEC-068、SPEC-069 | 覆盖（`trace`/`video`/`visual_baseline`/`visual_diff` 动作；显式写只读拒绝；baseline 审批原子替换受策略约束） |
| NFR-8 结构化日志 | SPEC-065..071 | 覆盖（`trace_failed`/`invalid_trace`/`video_failed`/`invalid_video`/`visual_failed`/`invalid_visual` 稳定错误码与固定字段审计） |

### 2.9 M7 功能需求（2026-12-21 拆票，口径见 `docs/browser-core-m7-plan.md` §0 与 ADR-012）

| 需求 | 覆盖票据 | 覆盖情况 |
| :--- | :--- | :--- |
| FR-7.1 场景格式与 Runner（M7-01..M7-03） | SPEC-073、SPEC-074 | 覆盖：最小 YAML 子集/JSON、严格校验、变量/fixture/setup-teardown/tags/shard；worker 池并行保序、重试 attempts、场景/步骤超时、fail-fast；每场景每次尝试独立隔离 Context/Page；upload/download/pdf/mock/storage/storage_state |
| FR-7.2 断言（M7-04..M7-05） | SPEC-072、SPEC-074 | 覆盖：visible/hidden/attached/detached/text/url/count/value/attribute（exact/contains/regex + 轮询等待）；`ValueReader` 可选扩展；软断言失败继续并聚合，敏感期望/实际不回显 |
| FR-7.3 HTML/JUnit 报告（M7-06..M7-07） | SPEC-075、SPEC-077 | 覆盖：离线自包含 `report.html`（步骤/耗时/软错误/截图/trace/HAR/可选 video 链接、模板转义）、`junit.xml`、`report.json`；不写 vars/凭据 |
| FR-7.4 Agent 工具与稳定 schema（M7-08..M7-09） | SPEC-072、SPEC-076 | 覆盖：复用 `browser_act`/`browser_network`，新增 10 个工具（`browser_context/find/expect/upload/download/pdf/storage/emulate/trace/run`），总数 9→19（ADR-012 更新旧 9/11 预估）；稳定 `locator/nth/context_id/page_id/timeout_ms` 与错误码；core profile 按需加载 |
| FR-7.5 权限模型（M7-10） | SPEC-076 | 覆盖：NeedsApproval action 级矩阵、只读拒绝、确认通道/PreApproved、路径白名单/防覆盖/只读/审计、permTarget/permDetail 不泄漏凭据 |
| FR-7.6 CLI（M7-11） | SPEC-075、SPEC-077 | 覆盖：`cmd/browser_run`（`browser-run scenario.yaml --workers N --report out` 等全部参数、退出码 0/1/2、真机 E2E） |
| M7-12 20 E2E + 并发稳定性 | SPEC-077、SPEC-078 | 覆盖：`testdata/runner/` 20 YAML 场景真实 Chromium 109 串行（workers=1）与并行（workers=4）全通过；失败证据、CLI、高层工具 E2E；ST88/ST89（单轮，20 轮 `-race` 未执行） |
| M7-13 文档 | SPEC-078 | 覆盖：GUIDE §14.5.1 工具参考/迁移/限制、CHANGELOG、known-limitations、`testdata/runner/README.md`、requirements 注记、ADR-012、索引与 CI 评审 |
| NFR-4 双架构 | SPEC-072..078 | 覆盖：amd64/386 `go build ./...` 与测试编译通过（CI build 矩阵） |
| NFR-5 旧工具回归 | SPEC-076、SPEC-078 | 覆盖：旧 9 个浏览器工具 schema/行为不变，`TestBrowser*` 回归通过 |
| NFR-6 安全/脱敏 | SPEC-074..076 | 覆盖：报告/错误/value-text-attribute 断言不回显敏感值；trace/HAR 生成时脱敏；`permDetail` 不显示 Cookie/内联场景正文 |
| NFR-7 路径白名单 | SPEC-074、SPEC-076 | 覆盖：upload/download/pdf/storage/trace/visual/run 全部走既有 LocalPathPolicy + 工具兜底拦截 |
| NFR-8 结构化日志/错误码 | SPEC-072..077 | 覆盖：`invalid_scenario`/`scenario_failed`/`expectation_failed`/`runner_failed` 与步骤/场景结果固定字段 |

## 3. 依赖关系与建议实施顺序

```text
M0（可与 M1 接口工作并行）
  SPEC-015 ──> SPEC-016
     │
     ├──> SPEC-018
     └──> SPEC-019  <── SPEC-017
                          ╲
M1（接口先行，行为串行）    ╲（fixture 站被 M1 集成测试使用）
  SPEC-020 ──> SPEC-021 ──> SPEC-022 ──> SPEC-023 ──> SPEC-024 ──> SPEC-025
                                                                    │
                                              SPEC-026 <───────────┤
                                                 │                  │
                                              SPEC-027              │
                                                 │                  │
                                              SPEC-028 <────────────┘（全量）

M2（回归网先行，单链串行）
  SPEC-033 ──> SPEC-034 ──> SPEC-035 ─┬─> SPEC-036 ──> SPEC-037 ──> SPEC-038 ─┐
                                      └─> SPEC-039 ───────────────────────────┤
                                                                              └──> SPEC-040 ──> SPEC-041

M3（共享契约先行，四条能力分支可并行）
                                      ┌─> SPEC-043 ─┐
  SPEC-042 ───────────────────────────┼─> SPEC-044 ─┼─> SPEC-047 ──> SPEC-048
                                      ├─> SPEC-045 ─┤
                                      └─> SPEC-046 ─┘

M4（前置先行，能力分支可并行，工具/回归/收口串行）
  SPEC-049 ──> SPEC-050 ──┬─> SPEC-051 ──────┐
       │                  └─> SPEC-052 ──> SPEC-053 ─┤
       └──────────────────────> SPEC-054 ─────────────┴─> SPEC-055 ──> SPEC-056 ──> SPEC-057
```

拓扑序（同层可交错）：

1. `SPEC-015`、`SPEC-017`、`SPEC-020`（三条独立起点）
2. `SPEC-016`、`SPEC-018`、`SPEC-019`、`SPEC-021`
3. `SPEC-022` → `SPEC-023` → `SPEC-024` → `SPEC-025`
4. `SPEC-026` → `SPEC-027`
5. `SPEC-028`（M1 收口，2026-12-15 已在新传输层重测并 done）
6. `SPEC-033` → `SPEC-034` → `SPEC-035` → `SPEC-036`
7. `SPEC-037`、`SPEC-039`（可交错）
8. `SPEC-038`（依赖 037）
9. `SPEC-040` → `SPEC-041`
10. `SPEC-042` → `SPEC-043`、`SPEC-044`、`SPEC-045`、`SPEC-046`（四条能力分支可并行）
11. `SPEC-047` → `SPEC-048`
12. `SPEC-049` → `SPEC-050`；`SPEC-054` 仅依赖 049，可与 050..053 并行推进
13. `SPEC-051`、`SPEC-052`（两条并行）→ `SPEC-053`（依赖 052）
14. `SPEC-055`（依赖 051..054）→ `SPEC-056` → `SPEC-057`
15. `SPEC-058` → `SPEC-059`/`SPEC-060`/`SPEC-061`/`SPEC-062`（M5，均已完成）
16. `SPEC-065`（M6 契约）→ SPEC-066/067/068 → `SPEC-069` → `SPEC-070` → `SPEC-071`（均已完成）
17. `SPEC-072`（M7 契约）→ `SPEC-073` → `SPEC-074` → `SPEC-075`/`SPEC-076` → `SPEC-077` → `SPEC-078`（均已完成）

无循环依赖。`SPEC-019` 已完成（脚本入口交付，真机 release gate 由用户侧执行）；`SPEC-039` 已于 2026-12-21 完成（`browser_downloads(list)` 聚合 `core.DownloadPage.Downloads()` 完成记录并保留旧目录兼容）；M3 的 `SPEC-042`…`SPEC-046` 已完成并验证，`SPEC-047` 已由 `CI-20261217-01` 解除 CI 阻断并结票，`SPEC-048` 已完成 M3 收尾；M3 全部票据 done。

## 4. 就绪条件检查

| 票据 | 范围清楚 | 验收可测 | 依赖已识别 | 无阻断问题 | 结论 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| 015 | 是 | 是 | 是 | 否（Q1 已关闭） | done |
| 016 | 是 | 是 | 是 | 否 | done |
| 017 | 是 | 是 | 是 | 否 | done |
| 018 | 是 | 是 | 是 | 否（Q1 已关闭） | done |
| 019 | 是 | 是 | 是 | 否 | done |
| 020 | 是 | 是 | 是 | Q3（是否暴露 Locator）非阻断 | done |
| 021 | 是 | 是 | 是 | 否 | done |
| 022 | 是 | 是 | 是 | 否 | done |
| 023 | 是 | 是 | 是 | 否 | done |
| 024 | 是 | 是 | 是 | 否（page 级直连 ≤4，已实测定稿） | done |
| 025 | 是 | 是 | 是 | 否 | done |
| 026 | 是 | 是 | 是 | WebView2 待复测 | done（Chromium109） |
| 027 | 是 | 是 | 是 | 否（默认写 LocalDataDir + 3 天保留，已可配置） | done |
| 028 | 是 | 是 | 是 | 30 fixture 与旧工具回归已由 SPEC-033 完成；性能/flake 基线已于新传输层重测 | done |
| 033 | 是 | 是 | 是 | 否 | done |
| 034 | 是 | 是 | 是 | `setAutoAttach.filter` 待探测，非阻断 | done |
| 035 | 是 | 是 | 是 | 否 | done |
| 036 | 是 | 是 | 是 | `--site-per-process` 为测试前置，非阻断 | done |
| 037 | 是 | 是 | 是 | 否 | done |
| 038 | 是 | 是 | 是 | 否（九类选择器转换范围已在 `closed_shadow.go` 列明） | done |
| 039 | 是 | 是 | 是 | downloads list 已接入 core 下载记录并保留旧目录兼容 | done |
| 040 | 是 | 是 | 是 | CI 时长待观察，非阻断 | done |
| 041 | 是 | 是 | 是 | selftest 版本文件已定，非阻断 | done |
| 042 | 是 | 是 | 是 | 否（用户明确重启实现；无阻断问题） | done |
| 043 | 是 | 是 | 是 | 否 | done |
| 044 | 是 | 是 | 是 | 否 | done |
| 045 | 是 | 是 | 是 | 否 | done |
| 046 | 是 | 是 | 是 | 否 | done |
| 047 | 是 | 是 | 是 | CI-20261217-01 已解除 CI 阻断 | done |
| 048 | 是 | 是 | 是 | 否（Win7 真机与 GitHub 实跑按边界另行验证） | done |
| 049 | 是 | 是 | 是 | 保守 deny 项已按默认定稿（见票据附录 A，待用户复核） | done |
| 050 | 是 | 是 | 是 | 依赖 049 决策表落盘 | done |
| 051 | 是 | 是 | 是 | `Network` 缓冲上限以 049 实测为准 | done |
| 052 | 是 | 是 | 是 | `Fetch.enable` patterns 形态以 049 实测为准 | done |
| 053 | 是 | 是 | 是 | `continueWithAuth` 缺失时的降级路径由 049 写明 | done |
| 054 | 是 | 是 | 是 | 预设档位数值已定稿并写入票据附录 | done |
| 055 | 是 | 是 | 是 | schema 冻结基线已记录于票据（M7 预算 9/11） | done |
| 056 | 是 | 是 | 是 | SW/限速时序敏感；CI 单轮真机已通过（run 50708937053），20 轮 `-race` 未执行 | done |
| 057 | 是 | 是 | 是 | selftest 版本文件按实际落盘（cases_v132.go，ST82/ST83，总 83） | done |
| 058 | 是 | 是 | 是 | 能力位与错误码独立于 M2–M4；BrowserCaller 可选传输扩展 | done |
| 059 | 是 | 是 | 是 | Cookie 格式表驱动单测覆盖 JSON/Netscape/Playwright；Storage.* 109 行为由真机 E2E 验证 | done |
| 060 | 是 | 是 | 是 | storageState 文件白名单/只读/审计与 DPAPI 仅 Windows；localStorage 挂起写入改用 `Page.addScriptToEvaluateOnNewDocument` 初始化脚本，由真机 E2E 验证 | done |
| 061 | 是 | 是 | 是 | 仿真作用于 root session；网络限速复用 M4 NetworkEmulator | done |
| 062 | 是 | 是 | 是 | 仅映射 4 个权限名；默认拒绝、显式授予/重置 | done |
| 063 | 是 | 是 | 是 | fixture 增量 `emulation.html` + `/m5/echo`；三组 `TestM5E2E*` 真实 Chromium 109 回归 | done |
| 064 | 是 | 是 | 是 | selftest ST84/ST85 总 85；文档/索引/CI 评审同步；Win7 真机仍 deferred | done |
| 065 | 是 | 是 | 是 | 能力位与错误码独立于 M2–M5；trace/video/visual 类型与纯 Go PNG diff/上限校验 | done |
| 066 | 是 | 是 | 是 | Trace 步骤覆盖 locator 动作（含失败步）；有界上限丢新计数；生成时脱敏与离线 viewer | done |
| 067 | 是 | 是 | 是 | 默认 PNG 帧序列 zip + index.json + viewer；WebM 仅外部显式 ffmpeg，不内置 | done |
| 068 | 是 | 是 | 是 | compare 不自动改 baseline；ApproveBaseline 唯一原子写审批入口；阈值 OR 语义与仅 PNG/尺寸字节上限 | done |
| 069 | 是 | 是 | 是 | 仅 CapabilityTrace 引擎启用失败自动归档；活动录制非停止快照或最小合法回退；旧引擎行为不变 | done |
| 070 | 是 | 是 | 是 | fixture `trace.html`/`visual.html`/`screencast.html`；三组 `TestM6E2E*` 真实 Chromium 109 回归 | done |
| 071 | 是 | 是 | 是 | selftest ST86/ST87 总 87；文档/索引/CI 评审/证据回填；Win7 真机仍 deferred | done |
| 072 | 是 | 是 | 是 | ValueReader/ElementFinder 为可选扩展不改冻结接口；M7 错误码追加；Manager 命名隔离 Context 适配 | done |
| 073 | 是 | 是 | 是 | 自研最小 YAML 子集（无第三方依赖）；严格校验/变量/分片 | done |
| 074 | 是 | 是 | 是 | Runner 仅依赖 core + 可选扩展；fake/stub 单测；失败证据 best-effort | done |
| 075 | 是 | 是 | 是 | 报告自包含转义；CLI 报告目录自动加入白名单；退出码 0/1/2 | done |
| 076 | 是 | 是 | 是 | 工具预算按 M7-08 更新为总数 19（ADR-012）；旧 9 工具不变；写门禁+审批矩阵 | done |
| 077 | 是 | 是 | 是 | 20 场景 YAML；真实 Chromium 109 串/并行、失败证据、CLI、工具流程真机回归 | done |
| 078 | 是 | 是 | 是 | selftest ST88/ST89 总 89；文档/索引/ADR-012/CI 评审/证据回填；Win7 真机仍 deferred | done |

## 5. 与需求文档的差异

- M4 拆票（2026-12-18）：九项访谈决策与拆票结构记录于 `docs/browser-core-m4-plan.md`（其 §0 决策表为 M4 口径的唯一来源）与 ADR-009；只读下离线/限速与 SW bypass 按保守 deny 设计，由 SPEC-049 决策表定稿；HAR 保留期归 M6（需求 Q5 开放），M4 只管导出不管清理。
- M5 拆票（2026-12-21）：范围与开工口径记录于 `docs/browser-core-m5-plan.md` §0（用户「继续按照流程开工」指示；沿用 requirements/ADR 既有决策与本轮默认），拆为 SPEC-058..064；M5 不新增模型工具（`browser_storage`/`browser_emulate` 归 M7），仅 Chromium 109 声明 `CapabilitiesM5`，WebView2 fail closed；storageState 默认明文/可选 Windows DPAPI、文件保存加载复用白名单与只读策略，Cookie/存储/仿真/权限上下文配置 API 允许只读。
- M6 拆票（2026-12-21）：范围与口径记录于 `docs/browser-core-m6-plan.md` §0 与 ADR-011（ADR-007 状态 Accepted），拆为 SPEC-065..071；不新增模型工具（预算仍 9/11），仅 Chromium 109 声明 `CapabilitiesM6`，WebView2 fail closed；Trace 生成时脱敏、显式导出只读拒绝；Screencast 默认 PNG 帧序列 zip、WebM 需显式外部 ffmpeg；视觉回归 compare 不改 baseline、`ApproveBaseline` 唯一原子更新；失败自动归档仅 `CapabilityTrace` 引擎启用并保留旧引擎行为；显式 trace/video/baseline/diff 产物由用户管理，失败自动归档随 `ArtifactsRetentionDays` 清理。
- M7 拆票（2026-12-21）：范围与口径记录于 `docs/browser-core-m7-plan.md` §0 与 ADR-012，拆为 SPEC-072..078；工具预算按施工清单 M7-08 落地为复用 `browser_act`/`browser_network` + 新增 10 个工具（总数 9→19），更新旧“9/11”预估口径但不改旧工具 schema/行为；Runner 使用标准库最小 YAML 子集 + JSON，不引入第三方依赖；场景每次尝试固定隔离 Context/Page，失败证据默认仅失败场景 best-effort 导出；`browser_run` 使用独立隔离 profile；只读/审批/路径策略见 GE §14.5.1 与 ADR-012。

- 需求文档 Q1/Q2 已关闭；Q3/Q4/Q5/Q6 已于 2026-12-21 全部关闭（Q3：M7 高层工具间接暴露 Locator，见 ADR-012/SPEC-076；Q4：上传/下载白名单默认 `DownloadsDir()` 且可配置追加，见 SPEC-042/043/044；Q5：失败自动归档 trace/HAR/video 默认 3 天清理、显式导出用户管理，见 M6 计划 §0/ADR-011；Q6：保留 `cmd/browsersite` 为长期 fixture 站，selftest 使用内嵌 httptest 页面）。
- M3 补充确认：上传最大大小与允许类型/扩展名可配置，`0`/空表示不启用限制；上传快照记录来源路径、文件名、大小、类型且不复制内容；用户请求产物不参与失败产物自动清理。
- M3-12 按需求文档范围落地路径白名单、只读守卫与审计日志；M3 不新增交互式确认，危险动作确认仍归 M7-10。
- NFR-7 已由 SPEC-042..046 覆盖；NFR-9 已由 SPEC-035/040 覆盖。
- WebView2 矩阵本机采集于常青版 158（`docs/cdp-capability-matrix-webview2.md`）；Fixed 109 的 host 复测留给 SPEC-019 的 Win7 release gate。
- SPEC-028 于 2026-12-13 拆分：AC-1/AC-4 移入 SPEC-033（M2 前置），AC-2/AC-3 延后至传输层定稿后重测；2026-12-15 已在新传输层重测并结票（flake 0%，P95 < 150ms，selftest ST78/ST79）。

## 6. 状态变更记录

| 日期 | 变更 |
| :--- | :--- |
| 2026-12-21（稳定性与 1080p/60s 补跑 / CI-20261221-06） | 新增 `TestM6LongScreencast1080p60s`（`W7H_LONG_SCREENCAST=1` 门控）与 `e2e-browser` 条件稳定性步骤（push 提交信息含 `[stability]` 时运行，job timeout 30→180；workflow LF SHA256 `9aa1099b2c4f5ecc6f467e8d2494751507fb3d1eda616ee928bfeca2f8f3fa32` / git blob `37246bbae68ec333a75043325a5687ab3fd65a71`）；run `50756251492`（run_number 453，head `ca8e803`）8/8 job success，稳定性步骤 36m01s：1080p/60s 默认上限 300 帧/丢弃 3298/约 5fps/bytes 13.61MB/zip 13.04MiB/Go 堆 14.15MiB，最大上限 2000 帧/丢弃 1598/33.33fps/bytes 90.79MB/zip 86.92MiB/Go 堆 67.19MiB；`M4/M5/M6/M7/M7CLI/M7Tools` `-race -count=20` 各 20/20、0 skip/0 fail/无 race（合计 2,029,809ms）；`docs/browser-core-perf.md` §5、`docs/browser-core-decisions.md` 实测补充证据与 `known-limitations` 同步；Win7 真机 release gate 仍未验证 |
| 2026-12-21（需求开放问题关闭） | 关闭 `docs/browser-core-requirements.md` 最后开放问题：Q3（不直接暴露 Locator，M7 经 `browser_find/expect/act` 间接暴露，ADR-012/SPEC-076）、Q4（上传/下载白名单默认 `DownloadsDir()` + 可配置追加，SPEC-042/043/044）、Q5（失败自动归档 trace/HAR/video 默认 3 天清理，显式导出用户管理，M6 计划 §0/ADR-011）、Q6（保留 `cmd/browsersite` 长期 fixture 站；selftest 使用内嵌 httptest 页面）；同步 SPEC-017/020/051 的关联开放问题注记 |
| 2026-12-21（SPEC-039 完成） | 最后一张 blocked 浏览器票据结票：`CoreListDownloads` 新增 `downloadItemsFromPages` 聚合 `Manager.CoreEnginePages()` 上各 Page 的 `DownloadPage.Downloads()` 完成记录（含 Context 隔离/自定义目录下载），并保留旧 `DownloadsDir` 顶层文件兼容扫描、规范化路径去重与稳定排序；`browser_tabs`/`browser_close`/`browser_export_table`/`browser_downloads(list)` 四个旧工具 schema/输出外壳不变；新增 `TestCoreListDownloadsMergesCoreRecordsAndLegacy` 与 `TestBrowserM7E2E` 旧工具 list 断言；首轮 run `50750556510`（`7678182`）暴露 `TestBrowserM7E2E` 视觉回归首帧绘制抖动，`e706dd1` 加显式可见断言与 200ms 绘制等待后，最终 run `50751862680`（run_number 450，head `e706dd1`）8/8 job success：`E2E 通过：179 个用例，0 skip`，`TestBrowserM7E2E` PASS 6.84s、`TestBrowserMigrationE2E` PASS 3.06s、`TestBrowserToolsRegression` PASS 1.66s；`browser_downloads(copy)` 仍为旧顶层目录复制行为，Win7 真机仍 deferred；详见 `docs/specs/SPEC-039-legacy-tools-migration.md` |
| 2026-12-21（M7 完成 / CI-20261221-05） | M7 按 `docs/browser-core-m7-plan.md` 拆票并完成 SPEC-072..078：core 新增 `ValueReader`/`ElementFinder` 可选扩展与 `invalid_scenario`/`scenario_failed`/`expectation_failed`/`runner_failed`；Manager 新增命名隔离 Context `m7_adapter.go`（旧/新工具共享活动页）并在首轮真机后把 `InspectTarget`/`inspectSelector` 切到活动 core.Page；`internal/runner` 实现最小 YAML 子集 + JSON 场景、严格校验/变量/fixture/tags/shard、worker 池并行保序/重试 attempts/场景步骤超时/fail-fast、步骤 goto/action/wait/expect/upload/download/pdf/mock/storage、7 类断言 + 软断言聚合（不泄漏 value/text/attribute 明文）、失败证据 screenshot/trace/har（可选 video）与离线自包含 HTML/JUnit/JSON 报告；`cmd/browser_run` CLI（退出码 0/1/2、报告目录自动加入白名单）；新增 10 个 `browser_*` 工具并复用旧 `browser_act`/`browser_network`（总数 9→19，ADR-012 更新旧 9/11 口径；core profile 默认旧 5 + `browser_find`/`browser_expect`，其余 `tool_search`/`tool_load`；写门禁/只读/确认/路径/审计与 `permDetail` 脱敏）；`testdata/runner/` 20 个场景；ST88/ST89 自检（总 87→89）；`.github/workflows/ci.yml` 在 `2e3554a` 以最小增量纳入 `./cmd/browser_run`、`TestM7E2E`/`TestM7CLI`/`TestBrowserM7E2E` 与 5 个 `$required`（修改后 LF blob SHA256 `f6edc9550e800b3cac9ce50949ca78bcb0d6198c95dc7e689e2ff5ae377ee643` / git blob `4f6b739a7d560efcfa227a0345b8594dcf7b4ba0`）；首轮 run `50742757941`（head `2e3554a`）7/8 job success，e2e 的 3 处失败（旧 browser_act 守卫 legacy 连接、`html` 根元素 scroll 句柄、下载文件名场景预期）由 `93db637` 修复；最终 run `50744187310`（run_number 447，head `93db637`）8/8 job success：Chromium 109.0.5414.0 下 `E2E 通过：179 个用例，0 skip`，`TestM7E2E20ScenariosSerialAndParallel` PASS 30.55s（serial 20.33s / parallel 8.05s）、`TestM7E2EFailureReportArtifacts` PASS 3.44s、`TestBrowserM7E2E` PASS 5.96s、`TestM7CLIEndToEnd` PASS 1.81s、`TestM7CLIFailureArtifacts` PASS 1.63s，staged selftest `PASS=88 FAIL=0 SKIP=1 TOTAL=89`（ST88/ST89 真机通过，唯一 skip ST16）、`browser_smoke=pass version=109.0.5414.0 (file_version)`，无 Chromium selftest `PASS=76 FAIL=0 SKIP=13 TOTAL=89`；文档同步 GUIDE §14.5.1/CHANGELOG/known-limitations/requirements 注记/README/webchat/win7-validation 计数 89、ADR-012 与 M7 实测补充证据；`TestM7E2E -race -count=20` 未执行与 Win7 真机仍列未验证项（deferred: release gate）；详见 `docs/ci-reviews.md` CI-20261221-05 |
| 2026-12-21（CI 纳入 M4 E2E 真机补跑 / CI-20261221-02） | 按用户确认「纳入并补跑」更新 `.github/workflows/ci.yml`：`e2e-browser` 的 `-run` 正则追加 `TestM4E2E` 分支、`$required` 追加 5 个顶层用例（`TestM4E2EHARPipeline`/`TestM4E2ERouteMockAndRewrite`/`TestM4E2EAuthBasic`/`TestM4E2EServiceWorkerAndEmulation`/`TestM4E2EReadOnlyPolicy`）；首跑 run `50707888183`（`7479930`）暴露两处测试缺陷（rewrite pattern 未覆盖 `?orig=1`、`m4WaitJSState` 被 SW 初始 `idle` 截断），修复提交 `6abccd5` 后 run `50708937053` 8/8 job `success`：Chromium 109.0.5414.0（revision 1070054）下 `E2E 通过：158 个用例，0 skip`，五个 M4 E2E 全 PASS（3.18s/3.16s/5.34s/5.87s/2.76s），e2e job 的 Win7 脚本步骤 selftest `PASS=82 FAIL=0 SKIP=1 TOTAL=83` 且 `browser_smoke=pass`，无 Chromium 的 `selftest (windows)` job `PASS=76 FAIL=0 SKIP=7 TOTAL=83`；SPEC-053..057 的 CI 影响由待评估更新为已覆盖；`TestM4 -race -count=20` 20 轮压测与 Win7 真机仍列未验证项；详见 `docs/ci-reviews.md` CI-20261221-02 |
| 2026-12-21（M5 完成 / CI-20261221-03） | M5 按 `docs/browser-core-m5-plan.md` 拆票并完成 SPEC-058..064：core 新增 `CapabilityStorage`/`CapabilityEmulation`、`CapabilitiesM5` 与 `storage_failed`/`storage_state_invalid`/`invalid_emulation`/`emulation_failed`/`permission_failed` 及可选扩展 `CookieStore`/`StorageStateManager`/`EmulationController`/`PermissionManager`/`WebStoragePage`/`BrowserCaller`；page 实现 browser-level `Storage.*` Cookie 与 JSON/Netscape/Playwright storageState 格式、localStorage/sessionStorage、storageState 文件（白名单/防覆盖/只读/审计 + Windows DPAPI）、仿真（Viewport/UA/AcceptLanguage/Platform/Locale/Timezone/Geolocation/ColorScheme/ReducedMotion/CPU 限速与 3 预设，AcceptLanguage 为空由 Locale 推导，运行时 SetLocale 同步 acceptLanguage 覆盖）、权限（4 个映射名，默认拒绝）；fixture 新增 `emulation.html` 与 `/m5/echo`；新增三组 `TestM5E2E*` 与 ST84/ST85（自检总 83→85）；`.github/workflows/ci.yml` 在 `0ea7cc7` 以最小增量将 `TestM5E2E` 纳入 `e2e-browser`（`-run` 追加 `|TestM5E2E`、`$required` 追加 3 个顶层用例，修改后 LF blob SHA256 `7700b2b5b0e61bc75c1737f62ff22c8951b31bceadaea4f01a16224399cd5cb1`）；真机首轮 run `50715689260`（`0ea7cc7`）失败与二轮 run `50717795687`（`a809620`）残余失败分别由 `a809620`（DOMStorage→初始化脚本、emulation.html CSS、内嵌 tzdata）与 `37f5941`（Locale 推导/运行时 SetLocale 语义）修复；最终 run `50719940810`（head `37f5941`，run_number 441）8/8 job `success`，Chromium 109.0.5414.0（revision 1070054）下 `E2E 通过：162 个用例，0 skip`，`TestM5E2EStorageStateReuse` PASS 3.10s、`TestM5E2EDeviceAndLocaleEmulation` PASS 2.86s、`TestM5E2EDevicePresetsAndIsolation` PASS 2.93s，staged Chromium selftest `PASS=84 FAIL=0 SKIP=1 TOTAL=85`（ST84/ST85 真机通过，唯一 skip 为 ST16）、`browser_smoke=pass version=109.0.5414.0`，无 Chromium `selftest (windows)` `PASS=76 FAIL=0 SKIP=9 TOTAL=85`；文档同步 README/GUIDE/CHANGELOG/known-limitations/requirements/win7-validation/webchat 计数 85、ADR-010 与 M5 实测补充证据；`TestM5E2E -race -count=20` 20 轮压测与 Win7 真机仍列未验证项（deferred: release gate）；详见 `docs/ci-reviews.md` CI-20261221-03 |
| 2026-12-21（M6 完成 / CI-20261221-04） | M6 按 `docs/browser-core-m6-plan.md` 拆票并完成 SPEC-065..071：core 新增 `CapabilityTrace`/`CapabilityVideo`/`CapabilityVisual`、`CapabilitiesM6`、`trace_failed`/`invalid_trace`/`video_failed`/`invalid_video`/`visual_failed`/`invalid_visual` 与 `trace`/`video`/`baseline`/`diff` 产物/本地动作；page 实现 Trace（action/navigation/console/网络时间线、每步 PNG 截图+脱敏 DOM+console/网络摘要、`trace.json`+离线 `viewer.html`+`steps/` zip、有界丢新计数）、Screencast（`Page.startScreencast` PNG 帧捕获+ack、帧序列 zip+`index.json`+离线播放器、可选外部 ffmpeg WebM 不内置）、视觉回归（locator clip、纯 Go PNG 像素 diff/阈值/差分图、compare 不自动改 baseline、`ApproveBaseline` 唯一原子审批入口）、失败自动归档（仅 `CapabilityTrace` 引擎：screenshot+trace+HAR+活动录屏帧，活动录制非停止快照或最小合法回退，旧引擎不变）；fixture 新增 `trace.html`/`visual.html`/`screencast.html`；三组 `TestM6E2E*` 与 ST86/ST87（自检总 85→87）；`.github/workflows/ci.yml` 在 `d0664ef` 以最小增量将 `TestM6E2E` 纳入 `e2e-browser`（修改后 LF blob SHA256 `b713da3b8ac969db508629ac953c24366df3c559fb53fa1f40eab5a8f3bc69b9`）；首轮 run `50728137399`（`d0664ef`）因 vet/测试路径规范化/ack 顺序/视觉 E2E 路径预期失败，修复提交 `13b66f1` 后最终 run `50729138433`（run_number 444，head `13b66f1`）8/8 job `success`：Chromium 109.0.5414.0（revision 1070054）下 `E2E 通过：168 个用例，0 skip`，`TestM6E2ETraceAndViewer` PASS 2.84s、`TestM6E2EScreencastAndVideo` PASS 3.27s、`TestM6E2EVisualRegressionAndFailureArchive` PASS 4.87s，staged Chromium selftest `PASS=86 FAIL=0 SKIP=1 TOTAL=87`（ST86/ST87 真机通过，唯一 skip 为 ST16）、`browser_smoke=pass version=109.0.5414.0`，无 Chromium selftest `PASS=76 FAIL=0 SKIP=11 TOTAL=87`；文档同步 README/GUIDE/CHANGELOG/known-limitations/requirements/win7-validation/webchat 计数 87、ADR-007 Accepted/ADR-011 与 M6 实测补充证据；`TestM6E2E -race -count=20`、1080p/60s 性能基线未测与 Win7 真机仍列未验证项（deferred: release gate）；详见 `docs/ci-reviews.md` CI-20261221-04 |
| 2026-12-21（SPEC-053..057 / M4 收尾） | 完成 M4 剩余五票并收口：SPEC-053 HTTP Auth（`CapabilityAuth`/`Authenticator`、`auth_failed`，Fetch.authRequired 自动应答、同 realm 3 次上限后 Default 放行 401、只读 `read_only`+审计、凭据仅内存且日志零泄漏、Context 关闭清除）；SPEC-054 SW 与离线/限速（`CapabilityNetworkEmulation`/`NetworkEmulator`、offline/slow-3g/fast-3g 预设与自定义数值、neutral 复位、bypass/unregister、新页/OOPIF 继承与 R7–R11 只读行为）；SPEC-055 `browser_har`/`browser_network` 两工具（总数 7→9，schema 冻结基线、`browser_har` 仅 export 审批、`browser_network` 全审批、旧 7 工具回归通过）；SPEC-056 fixture 增量（`/api/data`、`/api/large`、`/secure`、`/sw-marker`、`secure.html`）与 `internal/browser/m4_e2e_test.go` 五组 E2E；SPEC-057 ST82/ST83 自检（总 81→83）、能力位/文档/索引/CHANGELOG/GUIDE/known-limitations/需求 §4.3 注记/ci-reviews 待评估项同步；修复 `Manager.CorePage` 非 owned 附加页无归属 Context 问题（引擎隐式 `attachedCtx`）与相对改写 URL 解析；本地 core/page/tools/browsersite/selftest 测试与 amd64/386 构建通过，因本机无 Chromium 109 运行时 `TestM4E2E*` 与 ST82/ST83 真机路径按门控 skip（待 CI/有运行时环境补跑，Win7 结论 deferred: release gate） |
| 2026-12-19（SPEC-051） | 完成网络采集与 HAR 1.2 生成导出：core 新增 `CapabilityHAR`/`CapabilitiesM4`、`har_failed`、`ArtifactHAR`/`LocalFileHAR`、HAR 类型与自研校验器 `ValidateHAR`、可选接口 `HARRecorder`；page 新增 `har.go` 采集器（有界事件队列丢最旧计数、entries 上限默认 5000 丢最旧计数、成功/失败/重定向链聚合与 timings/`_w7hFrameId`、响应体默认采集/1 MiB 截断/`_w7hTruncated`/`_w7hBodyError`/文本与 base64、生成时脱敏、root+全部 OOPIF session 启用 Network、关闭即终结），导出经 `ValidateHAR`+`SaveUserArtifact` 白名单/防覆盖/审计；`localPathDecision` 按 SPEC-049 附录 A R2 对 HAR 动作豁免只读 deny（其他动作不变）；`chromium109` 声明 `CapabilitiesM4`；core/page 定向与全量 `-race`、browser/selftest 回归、amd64/386 build、gofmt、vet 通过；真机冒烟 `TestM4HARSmoke` 因本机无 Chromium 109 运行时 skip（仅验编译）；CI 影响：待评估（未改 workflow，`TestM4HARSmoke` 是否纳入 `e2e-browser` 交 stage-ci） |
| 2026-12-18（SPEC-049） | 实测 M4 CDP 能力矩阵并定稿只读决策表与错误码：cmd/cdp_probe 新增 M4 探测（事件路由、12 方法/3 事件、patterns 服务端过滤验证）与 -probe=m4 模式，矩阵由生成器再生成（46/47，唯一失败为预期内 flatten=false），M4 关键能力 14 行全 supported；新增 testdata/browsersite/api.html 最小桩（含 OOPIF 载体）；只读决策表（票据附录 A，R1–R11）与 M4 错误码清单（附录 B）定稿；ADR-009 转 Accepted、追加 M4 实测补充证据；实测发现：Fetch.enable 需显式 handleAuthRequests 才发 authRequired、Basic 凭据被 profile 缓存（同 realm 不重复挑战）、ServiceWorker.unregister 参数名为 scopeURL——均为 SPEC-051..055 设计输入；无缺方法项、无降级路径；CI 影响：无 |
| 2026-12-18（M4 拆票） | 按 `docs/browser-core-m4-plan.md` v1.0 拆出 SPEC-049..057（9 票，覆盖 FR-4.1..4.3、M4-01..13、NFR-4/5/6/8）。SPEC-049 为开工资格（12 方法矩阵实测 + 只读决策表 + 错误码清单）置 `ready`；其余 `draft`，依赖见 §3。M3 收尾（SPEC-046..048 done）的实现与证据由 SPEC046 分支合入本分支，index M3 状态行与覆盖表随之刷新（实现证据见各票实现记录与 `docs/browser-core-decisions.md` M3 实测补充证据） |
| 2026-12-17（SPEC-048 / M3 收尾） | 完成 M3 收尾：`cmd/cdp_probe` 增加上传（`Page.setInterceptFileChooserDialog`/`DOM.setFileInputFiles`）、下载（`Browser.setDownloadBehavior` allowAndName/events 与 `Page.setDownloadBehavior`）、PDF 与截图（`Page.getLayoutMetrics`/`Page.captureScreenshot`）探测，协议事件单列 `events` 并区分 `declared`；实际 Chromium 109.0.5414.0 `-probe=all` 重生成 JSON/MD 矩阵（probes 35/36，唯一失败为预期 flatten=false）；新增 selftest ST80/ST81（总 81），有运行时通过、无运行时 skip 且打印原因；同步 GUIDE/CHANGELOG/ADR 补充证据/known-limitations/索引，SPEC-039 仅更新 M3 下载数据源依赖已解除、仍保持 blocked；双架构构建、全量 go test、M3/M2 E2E、scripts/check.py 与 selftest 双条件通过；未在 GitHub Actions 或 Win7 真机实跑（VSCode GitHub Actions 扩展由用户侧运行）。 |
| 2026-12-17（SPEC-047 + CI） | 新增 `TestM3E2ERegression` 与 `sensitive.html`，覆盖上传/流式下载/PDF/截图汇合、四类审计、敏感日志脱敏、失败产物清理与用户产物保留；CI 阻断由 `docs/ci-reviews.md` 的 `CI-20261217-01` 解除：`e2e-browser` 的 `-run` 与 `$required` 加入 `TestM3E2EScreenshot`、`TestM3E2ERegression`，保留任意 skip 判红；本地同款命令 required 41/missing 0/新增两项 pass（本机既有 symlink 子用例因权限 skip），全量 go test、M3 E2E `-race`、tools TestBrowser、双架构构建通过。 |
| 2026-12-17（SPEC-046） | 全页/元素截图与 DPR 校验落地：新增 `CapabilityScreenshot`、`invalid_screenshot`/`screenshot_failed`、`ScreenshotOptions.Scale`，实现 PNG/JPEG 校验透传、`getLayoutMetrics` 全页尺寸、clip/scale、默认失败截图兼容与能力门禁；新增截图 fixture、协议单测与 `TestM3E2EScreenshot` 真实 Chromium 109 E2E（DPR1/2、全页/元素/scale、落盘/白名单/只读/审计）；定向 `-race`、core/page 全量 `-race`、SPEC-027 回归与双架构构建通过；审查修复：非全页且无 Clip 的非 1 Scale 返回 `invalid_screenshot`，Clip 明确为页面文档坐标并增加 scrollY=100 真实 E2E，统一 Clip.Scale 语义并修正 `Page.getLayoutMetrics` 错误文案，定向单测/-race/真实截图与汇合 E2E/双架构构建通过。 |
| 2026-12-17（SPEC-045） | 实现按参数打印 PDF 并落盘：core 新增 `PDFOptions`/`PDFResult`/`PDFPrinter` 与 `CapabilityPDF`，page 新增 `pdf.go`，支持纸张/边距/背景/页眉页脚模板/页码范围透传，`transferMode=ReturnAsStream` 64KiB 分块读取与 `IO.close`，同目录临时文件校验 `%PDF-`/大小/SHA256 后无覆盖原子发布，失败清理且保留同目录用户文件；复用只读/白名单/链接逃逸门禁与固定字段审计。真实 Chromium 109 `TestM3E2EPDF`（4 页总页数、2-3 页码 2 页、纸张盒、模板文本、背景开关、越界/目录联接、只读）通过；core/page 全量 `-race`、M3 E2E 全套、tools TestBrowser、amd64/386 build 通过；符号链接子用例因本机权限 skip。CI 影响待评估（`e2e-browser` 尚未包含 `TestM3E2EPDF`，未改 workflow）。 |
| 2026-12-15（SPEC-040） | M2 回归套件交付并完成代码审查修复：新增 `testdata/browsersite/context.html` 与 `internal/browser/m2_e2e_test.go`，覆盖 Context 四项隔离、跨域 iframe、open/closed shadow、句柄重试、能力缺失与 2 Context+4 Page 并行事件归属；`TestM2 -race -count=20` 通过，无 Chromium 整包 skip 已验，开发机峰值 WorkingSet 约 535.8 MiB（不声称 Win7 4GB 达标）；修复共享 session 判据、Context/非 Context 独立容量与并发二次复核，console 事件补 `frameId` 并按轮次精确断言，记入 SPEC-035/SPEC-024；CI 影响待评估（未改 workflow），SPEC-039 保持 blocked、SPEC-041 仍 draft |
| 2026-12-15（SPEC-041） | M2 收尾除 CI workflow 外完成：core 能力位集声明仅 `chromium109` 支持 Context 隔离/OOPIF/closed shadow，WebView2 在三类调用前返回 `unsupported_capability`（真实宿主验证）；新增 ST78/ST79，`selftest_run` 总计 79 项且无 Chromium 时 skip；矩阵生成器文案更新并重生成两份矩阵 JSON/MD；implementation-path、ADR-004 补充证据、known-limitations、GUIDE、CHANGELOG 同步；AC-1/3/4/5/6/7/8 通过，AC-2 待 `stage-ci` 更新 `e2e-browser`，SPEC-028 保持 draft；CI 影响：阻断（待 stage-ci 处理） |
| 2026-12-16（SPEC-044） | 实现受控下载、完成等待与文件校验：core 新增 DownloadPhase/DownloadEvent/DownloadOptions/DownloadWaitOptions/DownloadRecord 与可选 DownloadPage，新增 download_failed/validation_failed 稳定错误码；page 新增 download.go，支持 Browser.setDownloadBehavior（allowAndName+eventsEnabled）优先与 Page.setDownloadBehavior 回退、双失败结构化能力错误且能力确认前不建目录、Context 作用域目录（Isolated 独立、默认 profile 多包装共享真实作用域）、Page 回退唯一空子目录轮换防覆盖、Browser/Page 双域事件去重与单调阶段、慢消费者隔离、按名/大小/超时等待、两次 stat+哈希后稳定性校验、临时文件与冲突后缀拦截、统一产物与 Downloads 查询、URL 脱敏及 SPEC-042 审计；只读启动/动态策略下发 deny 并取消实际下载；fixture 下载增加分块 Flush。独立审查指出的默认 Context、只读未配置下载、等待取消/大小不符占用、预置同名文件与回退取消错误均已修复并补测。core/page TestDownload -race、全量 core/page -race、browser 全量测试、真实 Chromium 109 的 TestM3E2EDownload/TestM3E2EDownloadReadOnly、tools TestBrowser、双架构 build、vet/gofmt 均通过；依赖审查 depguard 因 proxy.golang.org TLS 超时未能完成，go.mod/go.sum 未改。已将 TestM3E2EDownload/TestM3E2EDownloadReadOnly 接入 e2e-browser 的 `-run` 与 required 门禁；第二轮复核修复策略双向恢复、配置串行化、作用域发布竞态、等待失败消费/认领唤醒/软超时重试、allowAndName 同名旧文件误认与回退目录重校验，并补回归测试。定向下载 -race、page 其余单测、core/browsersite、amd64/386 构建、vet/diff 检查通过；非沙箱宿主环境中真实 Chromium 109 的 TestM3E2EDownload/TestM3E2EDownloadReadOnly 及完整 e2e-browser 筛选集合通过（GitHub Actions 尚未实跑）。SPEC-039 保持 blocked，未迁移 browser_downloads。 |
| 2026-12-16（SPEC-042） | 建立统一产物记录、路径白名单与操作审计：core 新增 ArtifactRecord/UploadSnapshot/LocalFileAction、稳定错误码、固定字段 AuditEvent 与 Recorder.Audits；page 新增 LocalPathPolicy 与 AuthorizeLocalPath/SnapshotUpload/SaveUserArtifact，覆盖相对路径、..、相似前缀、绝对路径、Windows 大小写/尾随空格点、符号链接与目录联接逃逸、只读门禁、二次解析与 O_EXCL 防覆盖，并禁止用户产物进入失败产物保留目录；配置/装配/WebChat 透传 AllowedLocalPaths（默认 DownloadsDir()）。AC-1～AC-7 已实现并验证，go test core/page -race、失败产物回归、browser/webchat 相关单测、双架构 build、vet、gofmt 与 JS 语法检查通过；未修改 workflow，CI 影响待 stage-ci 评估；SPEC-043..048 仍 draft。 |
| 2026-12-16（SPEC-043） | 文件选择器拦截与多文件上传落地：core 新增 FileChooserMode/UploadOptions/UploadResult/FileUploader、CapabilityFileUpload/CapabilitiesM3 与上传稳定错误码；`page/filechooser.go` 复用 SPEC-042 的路径白名单、二次解析、快照与审计，先预校验全部文件，再通过 `Page.setInterceptFileChooserDialog` 和既有 `Locator` 触发并处理根/OOPIF session 的 `Page.fileChooserOpened`，按 `mode` 拒绝非 multiple 多文件请求，在事件所属 session 调 `DOM.setFileInputFiles`，所有退出路径关闭拦截并清理等待/导航状态；支持隐藏 input 的正常页面触发、严格模式与 frame/open/closed shadow 作用域。新增 core/page 单测与 `TestM3E2EUpload`（真实 Chromium 109 11 场景）通过；`-race`、全量 browser 回归、amd64/386 build、vet、gofmt、diff check 通过；未改 workflow，CI 影响待评估（`e2e-browser` 的 `-run`/`$required` 尚未纳入新 E2E，交 stage-ci 统一评估）。 |
| 2026-12-16（SPEC-043 复审） | 修复代码审查发现：frame 取消范围限定根/目标/祖先 frame 或目标 session 脱离；chooser 事件按本次 Upload Click 绑定的 frame/session 过滤；设置文件前二次校验（TOCTOU）并比对快照；后置 click 失败/取消回滚已设置文件；动态 OOPIF session 就绪补启拦截并新增 `oopif_session` 真实 E2E。修复 `..` 用例被 `filepath.Join` Clean、Windows 审计 JSON 转义断言与拒绝快照/审计字段断言，新增 frame/session/重校验/回滚单测。目标与全量 core/page `-race`、真实 Chromium 109 E2E 12/12、双架构/ Linux 交叉 build、vet、gofmt、diff check 通过；CI 由 `docs/ci-reviews.md` `CI-20261216-01` 将 `TestM3E2EUpload` 纳入 `e2e-browser` `-run`/`$required`（本地 e2e 命令退出码 0、skip=0、required 36 项全 pass；未在 GitHub 实跑）。 |
| 2026-12-15（SPEC-041 完成） | SPEC-041 AC-2 由阶段 CI 专项修复解除（`docs/ci-reviews.md` 的 `CI-20261215-01`）：`.github/workflows/ci.yml` 的 `e2e-browser` `-run` 加入 `TestM2`，`$required` 加入 `TestM2RegressionSuite` 与 7 个完整子测试名，保留任意 skip 判红；本地复跑修改后的 e2e 命令退出码 0、required 34 项全通过、测试 skip=0（未在 GitHub 实跑）。AC-1–AC-8 全部完成并验证，SPEC-041 标记 done；SPEC-028 保持 draft，SPEC-039 保持 blocked。 |
| 2026-12-15 | SPEC-028 完成（传输层定稿后重测）：新增 `TestPerf`（新传输层，click/fill 各 210 样本，丢弃前 5 次预热），实测 click P50/P95/P99=63.30/68.30/76.36ms、fill=62.27/73.73/75.28ms（P95 < 150ms）；`TestFixtures` 连续 20 轮 `-count=1` 全绿，flake 0%（600/600 场景）；新增 selftest ST78/ST79（有 Chromium 时 pass、无运行时 skip，总数 77→79）；`TestChromiumRequirementSkipDecision` 断言缺运行时 skip；amd64/386 构建通过；结果落盘 `docs/browser-core-perf.md`。未修改 workflow，CI 影响待 `stage-ci` 评估。 |
| 2026-12-15 | SPEC-039 修复审查问题并调整为 blocked：`browser_tabs` 改用完整实时目标快照枚举并仅在切换/回落时附加 core Page，修复多标签漏页/驱逐与非白名单求值；切换/回落统一白名单校验与原子状态提交；`CoreClose` 通过真实 Context.Close + Engine.Close + 进程回收幂等关闭；`ObserveCore`/`InspectTarget`/`ActCore` 补实时 URL 白名单校验；`corePagesContext` 不再越权关闭引擎。`browser_downloads(list)` 仍为目录扫描兼容实现，core 数据源待 M3，本票不再标记 done。 |
| 2026-12-15 | SPEC-038 完成 closed shadow root 定位：新增 `locator/closed_shadow.go` 的 pierce + performSearch 候选链路、`getRootNode().mode` closed 校验与目标 frame `executionContextId` 解析；page 层 open 失败后才回退 closed，并复用 SPEC-037 backend 句柄与 actionability；OOPIF/同源 iframe 与九类选择器 E2E 通过。CI `e2e-browser` required 清单加入 `TestCoreE2EClosedShadow`。 |
| 2026-12-14 | SPEC-037 完成元素句柄生命周期：`ElementHandle` 绑定 session/frame/loader/world 与 backendNodeId/objectId，动作按 objectId 执行；导航与 Runtime context 事件按旧 state/session/context 精确失效，总超时内首次解析后最多 3 次同归属重试，能力缺失不重试及结构化来源日志落地。补齐同构目标强身份校验、iframe owner 路由、inspect/清理超时约束、OOPIF 延迟 swap 与日志边界回归；21 个 `TestHandle*`、page 全量 race、全部 Chromium 109 E2E 与双架构构建通过；CI `e2e-browser` 必跑清单加入 `TestCoreE2EDetached`。 |
| 2026-12-14 | SPEC-036 完成 frame 树、OOPIF 扁平子会话、每 frame `w7h` isolated world，以及按 loader 归并和限量回放。Chromium 109 验证同源和跨域 iframe 的定位、填表、提交与重新导航。Windows E2E 增加 `TestCoreE2EOOPIF` 必跑校验。 |
| 2026-12-14 | SPEC-035 完成隔离 BrowserContext：`Target.createBrowserContext` / `getBrowserContexts` / `disposeBrowserContext` 封装、默认持久 Context 独立包装、Page 归属与关闭失效、4/8/10 分钟资源上限与空闲回收、M5 字段显式 `unsupported_capability`；6 个 Context 测试与 4 个 Target CDP 测试、page/core race、全 browser race、双架构构建通过。CI 在 Linux 单测 job 增加 AC-8 的 `-race` 步骤。 |
| 2026-12-14 | SPEC-034 完成 browser 级 CDP session 路由：单 browser socket、flatten sessionId、attach 幂等、detach/断连失效、有界事件队列、结构化日志；race/稳定性/Chromium 109 冒烟/双架构构建通过。CI 增量加入 cdp 单测、旧隧道 API 门禁和 required E2E。 |
| 2026-12-14（SPEC-019 复审） | 收紧浏览器冒烟门禁：请求 `-BrowserSmoke` 后只有 `pass` 满足 `smoke_ok`/`win7_verified`；fixture 非 200 归 `fail`，连接失败/超时才 `skip`；新增 `browser_smoke_requested`；新增 `-Chromium` 并支持 `WIN7H_CHROMIUM109_DIR`/产品 exe 同级解析；CI 断言 `smoke_ok`、`109.*`、截图与退出码并加 `if: always()`；修复 Win7 示例与截图字段文档。pass/fail/skip、404、超时、32 位模拟与 JSON 解析本机复验通过 |
| 2026-12-14（SPEC-019） | Win7 浏览器冒烟入口落地：`scripts/win7_validation.ps1` 新增 `-BrowserSmoke`（版本解析、fixture 探测、headless 截图、PNG 宽高校验、30s 超时），报告新增 `browser_smoke*` 字段；`docs/win7-validation.md` 补准备/判读/32 位限制；`e2e-browser` CI 增加非 Win7 脚本链路步骤。pass/skip/fail 与 JSON 解析本机验证通过；Win7 真机 release gate 仍待用户侧执行 |
| 2026-12-13（SPEC-033） | M2 前置回归网落地：新增 `internal/browser/page/fixtures_test.go`（30 场景表驱动，缺 Chromium 整包 skip）与 `internal/tools/browser_regression_test.go`（7 个旧工具各 ≥1 条回归）；`e2e-browser` job 扩展测试范围并把 `TestFixtures`、`TestBrowserToolsRegression` 纳入 required，skip 仍判红。30/30 fixture 与 7/7 工具回归本机通过；amd64/386 build 通过；12 条基线复核写入票据附录。 |
| 2026-12-13（M2 拆票） | 按 `docs/browser-core-m2-plan.md` v1.1 拆出 SPEC-033…041（9 票，覆盖 FR-2.1…2.4、M2-15、NFR-4/5/8/9）。SPEC-033 为 M2 开工资格（承接 SPEC-028 AC-1/AC-4），置 `ready`；其余保持 `draft`，按依赖推进。SPEC-028 仍为 `draft` |
| 2026-12-13（SPEC-033 复核） | 依 SPEC-033 实现记录勾选 SPEC-028 的 AC-1（30/30 fixture）与 AC-4（7/7 旧工具回归）；AC-2/AC-3 仍延后，SPEC-028 保持 `draft` |
| 2026-12-12 | SPEC-021/022/023/024/025/026 实现并验收：选择器引擎、actionability、点击/输入、多 Page/dialog、四档导航、open/observe/act 切 core。Chromium 109 本机 E2E 全通过；`go test ./internal/browser/... ./internal/tools`、`-race`、amd64/386 build 通过。SPEC-024 由 draft 定稿为 page 级直连（≤4 连接）。SPEC-026 AC-7 的 WebView2 一半待 Fixed 109 运行时复测。 |
| 2026-12-12（复查） | 修复阻断 2 项（写操作守卫只认 CSS、守卫与动作目标优先级相反）、重要 8 项、次要 11 项；新增 `e2e-browser` CI job（缺运行时/任意 skip/关键用例未跑都会红）；`internal/browser/page` 新增协议测试，Linux 侧也执行 |
| 2026-12-13（第二轮复核） | 修复重要/次要项：iframe/shadow/自定义元素宿主 click 按写操作处理、`input type=image`、元素引用文本校验、`Tabs switch` guard 实时快照、`SetGuardPolicy` 对已安装页面生效、`CloseTarget` HTTP 优先、role name 空格解析；CI 白名单补 5 个回归测试。两个阻断遗留（select 子串匹配、深 DOM 稳定选择器）未修，待单独立项 |
| 2026-12-13（SPEC-027） | 失败产物落地：`page/artifacts.go`、动作失败钩子、默认 `<LocalDataDir>/browser-artifacts` + 3 天保留（可配置）、DOM/console 双层脱敏、`failure_artifacts` 工具结果；新增 page 单测与 Chromium 109 E2E，AC-1～AC-7 通过 |
| 2026-12-13（第三轮） | 修复两个阻断：`inject.js` v4 增加 legacy select 单遍历（`trim(text)`/`value`/`text` 子串，仅 `change`）；结构路径上限 4→64 段，超限仍 fail closed。新增 `TestCoreE2ELegacySelect`、`TestCoreE2EDeepElementRef` 并纳入 `e2e-browser` required；CI 同款 E2E 22 pass / 0 skip / 0 fail |
| 2026-12-13（SPEC-027 复核修复） | 脱敏改用 HTML 解析器并补 URL userinfo/`api_key`/fragment/截图错误；stale element 归为 `detached`，参数错误不抓；legacy select 只抓一次；工具回灌压缩到 8KB 预算；补齐 `Wait`/`WaitForURL`/无目标 scroll 钩子。新增密码含 `>`、URL 凭证、Wait 运行时失败、select 目录计数等回归测试，E2E required 增加 `TestCoreE2ELegacySelectFailureArtifactsOnce` |
