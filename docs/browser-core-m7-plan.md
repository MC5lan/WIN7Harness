# 浏览器核心 M7 实施计划（Runner / 断言 / 报告 / Agent 工具）

- 文档版本：1.0
- 日期：2026-12-21
- 配套：`docs/browser-core-requirements.md`、`docs/browser-core-implementation-path.md`、`docs/browser-core-decisions.md`、`docs/specs/browser-core-index.md`、`docs/browser-playwright-core-construction.md` §10
- 状态：**已完成（v1.0，2026-12-21 收尾；SPEC-072..078 全部 done，CI-20261221-05 真机 run `50744187310` 8/8 job success）**
- 排期：单人串行，**9 个工作日**（含 0.5 天契约地基）
- 覆盖：FR-7.1 / FR-7.2 / FR-7.3 / FR-7.4 / FR-7.5 / FR-7.6、M7-01..M7-13、NFR-4/5/6/7/8、M7 dev gate；新增 ADR-012

---

## 0. 开工口径记录（2026-12-21）

本表是 M7 范围与口径的**唯一决策来源**；沿用 requirements、ADR-001..011 与既有里程碑流程口径。后续变更只能追加新行并注明日期，不覆盖旧行。

| # | 议题 | 决策 | 影响章节 |
| ---: | --- | --- | --- |
| ① | M7 范围 | FR-7.1（YAML/JSON 场景 + Runner worker 池/并行/重试/超时/失败停止/变量/fixture/setup-teardown/标签/分片）、FR-7.2（visible/hidden/text/url/count/value/attribute 断言与软断言聚合）、FR-7.3（HTML 报告 + JUnit XML）、FR-7.4（Agent 高层工具 + 稳定 schema）、FR-7.5（只读/白名单/路径/危险动作确认）、FR-7.6（`browser-run` CLI）全部落地，覆盖 M7-01..M7-13；不实现 WebView2 的 M7 能力（保持 fail closed） | §1、§3 |
| ② | 工具预算（更新旧“9/11”口径） | 按 M7-08 施工清单落地**全部 10 个新工具**：`browser_context`、`browser_find`、`browser_expect`、`browser_upload`、`browser_download`、`browser_pdf`、`browser_storage`、`browser_emulate`、`browser_trace`、`browser_run`；`browser_act`/`browser_network` 复用既有 M1/M4 工具不改 schema。浏览器工具总数 **9 → 19**，旧 9 个工具 schema/行为/审批语义保持不变。旧 ADR/计划中“M7 的 11 个 Agent 工具预算占用记 9 / 9/11”属于 M4–M6 阶段的预估口径，**ADR-012 追加说明更新**（不改旧 ADR 原文）：以 M7-08 实际清单为准；`toolcatalog` 防膨胀：full profile 展示全部，core profile 仅默认暴露旧 5 个 + `browser_find`/`browser_expect`（浏览器启用时），其余 12 个经 `tool_search`/`tool_load` 按需加载 | §1、§3 WP2/WP4 |
| ③ | 场景格式与 YAML 解析 | 场景支持 YAML/JSON；不引入第三方 YAML 依赖（保持标准库/离线可构建），在 `internal/runner/yaml.go` 实现最小 YAML 子集：缩进块映射/序列、`- key: value`、行内 `[]`/`{}`、普通/单双引号标量、布尔/整数/浮点/null、注释、`\|`/`>` 块标量；锚点/别名/标签/多文档/制表符缩进明确报 `invalid_scenario`。JSON 用 `encoding/json`（UseNumber）。场景/上下文/步骤未知字段一律拒绝，保证拼写错误不被静默忽略 | §3 WP1 |
| ④ | 场景语义与变量 | 顶层字段：`name`（必填/唯一）、`tags`、`timeout_ms`、`retries`、`vars`、`fixture`、`url`（可选初始导航）、`context`、`setup`、`teardown`、`steps`。变量优先级：`fixture` < `vars` < Options.Vars（CLI `--var` 覆盖），内建 `${scenario.dir}`、`${scenario.name}`、`${report.dir}`（未显式覆盖时）；`${name}` 递归展开（深度上限、循环报错、未定义变量报错，不回显变量值）。标签过滤 `--tag`/`--exclude-tag`，分片 `--shard i/n`（1 基、按输入稳定顺序 `index % n == i-1`）。每个 scenario 每次 attempt 创建**独立隔离 Context**（`Isolated=true`）+ 新 Page，结束后关闭；支持 `context.storage_state`（Playwright JSON 路径相对场景目录或内联对象）复用登录态 | §3 WP1/WP2 |
| ⑤ | 步骤与断言口径 | 步骤支持 `goto`、`action`（click/fill/type/press/select/check/uncheck/hover/focus/scroll/wait）、`wait`/`wait_ms`、`expect`、`upload`/`download`/`pdf`、`mock`/`mock_clear`、`storage`/`expect_storage`；断言支持 `visible`/`hidden`/`attached`/`detached`/`text`/`url`/`count`/`value`/`attribute`，`match=exact\|contains\|regex`（默认 exact；text 比较 trim 后字符串；count 精确整数），带 `timeout_ms` 轮询等待。新增可选 Locator 扩展接口 `core.ValueReader`（`Value(ctx) (string, error)`）并在 page/fake Locator 实现，供 value 断言使用，不改冻结的 `Locator` 接口。`soft: true` 仅允许断言步骤：失败记入结果与报告后继续执行后续步骤，最终 scenario 仍判失败并聚合全部软错误；硬失败停止剩余主步骤但 teardown 仍执行。步骤失败保留稳定 core 错误码 | §3 WP0/WP2 |
| ⑥ | Runner 执行模型 | `internal/runner`：`Parse/Load/LoadFile/Validate` + `Run(ctx, engine, scenarios, Options)`。Options：`Workers`（默认 1，上限 16）、`Retries`（默认 0，重试整个 scenario 并记录 attempts）、`ScenarioTimeout`（默认 60s）、`StepTimeout`（默认 15s）、`FailFast`、`Tags/ExcludeTags`、`ShardIndex/ShardTotal`、`Vars`、`ReportDir`、`CaptureVideo`、`DisableArtifacts`。worker 池并发跑互不共享 Context/Page，结果按输入顺序返回；超时通过 context deadline 中止当前步骤并标记 `timeout`；fail-fast 后未开始的场景标 `skipped` 并在报告说明。失败自动证据：默认启用时，在支持能力的引擎上对每个场景启动 Trace + HAR（以及可选 Screencast），失败后 best-effort 导出 `artifacts/<scenario>/trace.zip`、`har.har`、`screenshot.png`（有帧时 `video.zip`），并写入结果与报告；证据导出失败不覆盖原失败错误，只记 artifact error | §3 WP2/WP3 |
| ⑦ | 报告 | Runner 输出目录写入 `report.html`（自包含离线 HTML，无外部资源，`html/template` 转义；含汇总、每个场景状态/耗时/尝试次数/tags/错误/软错误、步骤表、产物相对链接与截图预览）、`junit.xml`（每场景一个 testcase，failure/skipped 正确映射）、`report.json`（结构化结果，不含变量值与凭据）。报告目录若配置了浏览器本地白名单则由 CLI 追加，Trace/HAR 导出走既有白名单/只读/审计 | §3 WP3 |
| ⑧ | CLI | `cmd/browser_run` 二进制名 `browser-run`：`browser-run scenario.yaml [more.yaml] --workers N --report out`，支持 `--retries`、`--timeout`、`--step-timeout`、`--fail-fast`、`--tag`、`--exclude-tag`、`--shard i/n`、`--var k=v`、`--engine`、`--mode`、`--allow-host`、`--allow-path`、`--artifact-dir`、`--video`、`--no-artifacts`、`--list`、`--validate`。退出码：0 全通过、1 有场景失败、2 参数/加载/配置错误。CLI 只负责装配 config/engine、调用 runner、打印摘要并落盘报告；报告目录自动加入 `AllowedLocalPaths` 以便失败证据导出 | §3 WP3 |
| ⑨ | Agent 工具与权限（M7-08..10） | 10 个新工具按“单工具多 action + 稳定参数名”设计：所有结果输出 `context_id`/`page_id`（可用时）；locator 统一 `locator` + 可选 `nth`（0 基）；超时统一 `timeout_ms`；错误沿用 core 稳定码并新增 `invalid_scenario`/`scenario_failed`/`expectation_failed`/`runner_failed`。`browser_context` 管理隔离 Context/Page 并切换 Manager 活动目标，使旧 `browser_open/observe/act/tabs` 与新工具共享当前页面；`browser_upload`/`browser_download`/`browser_pdf`/`browser_storage`/`browser_emulate`/`browser_trace` 通过 Manager M7 适配调用 core 可选接口。权限：只读模式拒绝会修改页面/本地文件的动作（upload/download/PDF/storage 写/trace 导出/visual 审批/run），允许观察/断言/读取；上传、下载、PDF、storage 写、trace 导出/审批、run 进入 `NeedsApproval` 确认；本地路径全部走既有白名单/只读/审计；危险动作确认复用 `authorizeToolCall`（`PreApproved` 防重复弹窗），工具内部再兜底 `Mode != interactive` 拒绝；`permTarget`/`permDetail` 覆盖新工具 | §3 WP4 |
| ⑩ | 验收环境与票据 | 20 个场景在 `testdata/runner/` 落盘，真实 Chromium 109.0.5414.0 上由 GitHub Actions `e2e-browser` 零 Skip 门禁串行（workers=1）与并行（workers=4）通过；另测失败场景产出 trace/screenshot/HAR、HTML/JUnit 可解析、软断言聚合、CLI 真机运行与 Agent 高层工具登录/填表/下载/PDF 流程；`Win7` 真机 `deferred: release gate`（ADR-006/SPEC-019）；20 轮 `-race` 压测不冒充已执行。拆票 SPEC-072..078（7 票）：契约 → 场景解析 → Runner/断言 → 报告/CLI → 工具与权限 → 20 E2E → 收尾；每票先写失败测试再实现 | §3、§4、§5、§8 |

---

## 1. 范围

### 1.1 本阶段交付

| 需求 | 内容 | 对应清单 |
| --- | --- | --- |
| FR-7.1 | YAML/JSON 场景（goto/locator/action/expect/wait/upload/download/pdf/mock/storage）；worker 池、并行、重试、超时、失败停止/继续；变量、fixture、setup/teardown、标签/分片 | M7-01..M7-03 |
| FR-7.2 | visible/hidden/text/url/count/value/attribute 断言；软断言与错误聚合 | M7-04..M7-05 |
| FR-7.3 | HTML 报告（步骤、截图、trace、video、HAR、耗时）与 JUnit XML | M7-06..M7-07 |
| FR-7.4 | 高层 Agent 工具与稳定 schema（元素引用、context/page ID、超时、错误码） | M7-08..M7-09 |
| FR-7.5 | 只读/白名单/上传下载路径/危险动作确认 | M7-10 |
| FR-7.6 | `browser-run scenario.yaml --workers N --report out` | M7-11 |
| 测试与收尾 | 20 场景串/并行、失败证据、CLI/工具真机 E2E、ST88/ST89、文档/索引/ADR-012/CI 评审 | M7-12..M7-13、NFR-4/5/6/7/8 |

### 1.2 明确不做（防止范围蔓延）

- **WebView2**：不实现 Runner/新工具所需 M2–M6 能力；对未声明能力的引擎返回 `unsupported_capability`（不静默降级）。
- **完整 YAML 1.2**：不支持锚点/别名、标签、多文档、复杂块折叠（仅最小常用子集）；复杂结构请用 JSON。
- **Playwright 兼容层/全部 API**：不实现 `playwright test` 替代品、`codegen`、视觉 AI 比较、并行进程间共享浏览器 profile。
- **Win7 真机**：不伪造 Win7 结论，`deferred: release gate`。
- **20 轮 `-race` 压测**：单轮真机 + Linux CI race 档，不宣称 20 轮 baseline 达标。
- **危险动作语义猜测**：Runner 不推断业务语义（点击“删除”是否危险），只执行场景作者显式动作；权限由浏览器配置（只读）、路径白名单、confirm（Agent）与 CLI 运行者控制。

### 1.3 与 M1–M6 的交界

- Runner 只依赖 `core.Engine/Context/Page/Locator` 与 M3–M6 可选扩展接口（`FileUploader`/`DownloadPage`/`PDFPrinter`/`Router`/`WebStoragePage`/`TraceRecorder`/`ScreencastRecorder`/`HARRecorder`），不 import `page`/CDP 实现，便于 fake 单测。
- `browser_context` 复用 `page.Engine.NewContext` 隔离 Context 与 `Manager.activeTarget`/`Engine.SetActiveTarget`，使旧工具（`CorePage`/`ObserveCore`/`ActCore`/`CoreTabs`）与新工具共享活动页。
- 工具层通过 `internal/browser/m7_adapter.go` 适配 core 接口，保持旧 Manager 冻结字段/方法只增不改；`tools` 不新增 CDP 依赖。
- 失败证据复用 M6 Trace/HAR/Screencast 导出与脱敏；上传/下载/PDF/视觉/存储/仿真完全复用 M3–M5 的路径白名单、只读拒绝、审计与脱敏语义。
- 工具目录复用 `toolcatalog` 按需加载；审批复用 `tools.NeedsApproval` + `agent.authorizeToolCall` + `permTarget/permDetail`。

---

## 2. 开工基线（2026-12-21 已核对）

### 2.1 仓库事实

| 事实 | 证据 | 对计划的影响 |
| --- | --- | --- |
| 现有 9 个 `browser_*` 工具 | `internal/tools/browser.go`、`browser_m4.go`、`browser_m4_test.go`（计数 9） | M7 新增 10 个并更新计数到 19，旧 schema/行为不变 |
| 工具框架支持 action 级审批与按需加载 | `internal/tools/registry.go`、`toolcatalog.go`、`internal/agent/{toolset.go,perm.go,engine_tool_context.go}` | 新工具沿用 `defaultToolMeta`/`NeedsApproval`/`permTarget`/`permDetail`，core profile 显式放行 `browser_find`/`browser_expect` |
| `core.Locator` 无 value 读取 | `internal/browser/core/locator.go`（Count/Text/Attribute） | 新增可选 `ValueReader` 扩展接口（不改冻结方法集）；page/fake 实现 |
| 可选扩展接口齐备 | `core/{upload,download,pdf,har,route,storage_state,cookies,emulation,permissions,trace,screencast,visual}.go` | M7 工具/runner 直接类型断言使用；缺失能力返回 `unsupported_capability` |
| Manager 的 core 适配与活动页机制 | `internal/browser/core_adapter.go`（`CoreEngine/CorePage/OpenCore/ObserveCore/ActCore/CoreTabs/CoreClose`） | 新增 `m7_adapter.go` 创建/切换隔离 Context，同步 `activeTarget`/`SetActiveTarget` |
| 失败证据与脱敏已有实现 | `page/{trace,har,screencast,artifacts}.go`、`redact` | Runner 失败导出直接调用可选接口；测试断言无敏感明文 |
| 无 YAML 第三方依赖可离线使用 | `go.mod` 无 yaml；本机模块缓存无源码 | 自研最小 YAML 子集解析器，仅标准库 |
| fixture 站可复用 | `testdata/browsersite`、`m5FixturePair`（`/m5/echo`、跨域 alt）、`m6_e2e_test.go` | 20 场景复用 fixture 页面；上传/下载/PDF 写临时白名单目录 |
| CI 真机零 Skip 门禁 | `.github/workflows/ci.yml` `e2e-browser`（run `'...|TestM6E2E'` + `$required`） | 最小增量追加 `TestM7E2E`/`TestM7CLI` 与 required 列表 |
| selftest 当前 87 项 | `internal/selftest/cases.go`、`cases_v134_test.go` | 新增 ST88/ST89；`cases_v134_test.go` 改为下限兼容，`cases_v135_test.go` 精确断言 89 |

### 2.2 既有边界（不得声称已完成）

| 项 | 状态 | 处理 |
| --- | --- | --- |
| Win7 SP1 真机 | `deferred: release gate` | M7 同口径，不伪造 Win7 通过 |
| `TestM5E2E -race -count=20` 等 20 轮压测 | 未验证 | M7 不声称该项达标；本地/CI 只跑单轮/常规测试 |
| WebView2 M2–M6 能力 | fail closed | M7 工具/runner 遇未声明能力返回 `unsupported_capability` |
| 浏览器工具预算旧口径 9/11 | 被 M7-08 清单替代 | ADR-012 写明 19 个工具与 core/full 加载策略，旧文档不改原文 |

---

## 3. 工作包与工票

| 票据 | 工作包 | 工期 | 依赖 | 主要落点 |
| --- | --- | ---: | --- | --- |
| SPEC-072 | WP0 契约地基：`ValueReader`、M7 错误码、page/fake 实现、Manager M7 上下文适配接口 | 0.5d | — | `core/locator_value.go`（或 locator.go）、`core/errors.go`、`page/locator_actions.go`、`core/fake/fake.go`、`m7_adapter.go`、`core_adapter.go` |
| SPEC-073 | WP1 场景格式：最小 YAML/JSON 解析器、Scenario/Step/ContextSpec 类型、严格校验、变量展开、标签/分片、fixture/setup/teardown | 1.25d | 072 | `internal/runner/{yaml.go,scenario.go,vars.go,filter.go}` + 单测 |
| SPEC-074 | WP2 Runner 执行器与断言：worker 池/并行/重试/超时/fail-fast、步骤执行器、断言（含 ValueReader/软断言聚合）、ContextOptions/storageState | 2d | 073 | `internal/runner/{runner.go,steps.go,expect.go,artifacts.go}` + 单测 |
| SPEC-075 | WP3 报告与 CLI：HTML/JUnit/JSON 报告、失败证据导出、`cmd/browser_run` | 1.25d | 074 | `internal/runner/{report_html.go,report_junit.go,report_json.go}`、`cmd/browser_run/main.go` + 单测 |
| SPEC-076 | WP4 Agent 工具与权限：10 个新工具、M7 Manager 适配、审批/权限/工具集/工具目录、E2E 工具流程（登录/填表/下载/PDF） | 2d | 072、074 | `m7_adapter.go`、`internal/tools/browser_m7*.go`、`registry.go`、`agent/{toolset.go,perm.go}` + 单测 |
| SPEC-077 | WP5 20 个 E2E 场景与 fixture：`testdata/runner/*.yaml`、真实 Chromium 109 串/并行、失败报告证据、CLI/工具真机回归 | 1.25d | 074、075、076 | `testdata/runner/`、`internal/browser/m7_e2e_test.go`、`internal/tools/browser_m7_e2e_windows_test.go`、`cmd/browser_run/m7_cli_e2e_windows_test.go` |
| SPEC-078 | WP6 收尾：selftest ST88/ST89、文档/GUIDE/CHANGELOG/known-limitations/索引/ADR-012/CI 评审与真机回填 | 1d | 077 | `internal/selftest/cases_v135.go`、`cases_v135_test.go`、文档、`.github/workflows/ci.yml`、`docs/ci-reviews.md` |

依赖顺序固定：`SPEC-072 → 073 → 074 → 075/076（可并行顺序实施）→ 077 → 078`；合计约 9 个工作日（单人串行估算，不表示真实日历耗时）。每个工作包**先写失败测试再实现**，没有可观察失败的新测试不算完成。

### 验收标准（dev gate）

M7 判定完成需同时满足：

1. SPEC-072：`ValueReader` 在 page/fake 实现；4 个 M7 错误码稳定可识别；旧错误码/旧 Locator 接口不回归；Manager M7 上下文适配可创建/切换/关闭隔离 Context 并让旧/新工具共享活动页。
2. SPEC-073：YAML/JSON 场景解析通过嵌套映射/序列/引号/注释/行内集合/块标量/错误用例；未知字段、重复键、非法步骤、未定义变量、循环变量、非法 shard 均返回 `invalid_scenario`；变量优先级、fixture、tags/shard 过滤正确。
3. SPEC-074：Runner 对 fake engine 完成并行 worker 结果保序、重试/attempts、步骤/场景超时、fail-fast、setup/teardown 必跑；断言 7 类 + 3 种 match 模式 + 软断言聚合全部可测；步骤支持 goto/action/wait/expect/upload/download/pdf/mock/storage/expect_storage/context options/storage_state。
4. SPEC-075：HTML 报告含步骤/耗时/状态/截图与 trace/video/HAR 链接且转义安全、无外部资源；JUnit XML 可被 `encoding/xml` 解析且失败/跳过映射正确；`report.json` 无变量/凭据值；CLI 支持 `--list/--validate/--workers/--report/--retries/--timeout/--fail-fast/--tag/--shard/--var` 并返回约定退出码。
5. SPEC-076：10 个新工具注册且 schema 合法；旧 9 个 schema/行为不变、总数 19；`NeedsApproval`/只读拒绝/路径白名单/确认通道矩阵正确；`browser_context` 创建的隔离 Context 可被旧 `browser_open/observe/act/tabs` 与新工具共享；`browser_upload`/`browser_download`/`browser_pdf`/`browser_storage`/`browser_emulate`/`browser_trace`/`browser_run` 经真机验证；Agent 可通过高层工具完成登录/填表/下载/PDF 导出。
6. SPEC-077：`testdata/runner/` 20 个场景在真实 Chromium 109.0.5414.0 上 workers=1 与 workers=4 均全部通过、0 skip；失败场景自动产出 screenshot+trace+HAR，HTML/JUnit 可解析；CLI 真机 `browser-run ... --workers 2 --report out` 通过；`go build ./...` amd64/386 通过；全量单测/双构建/gofmt/vet 干净。
7. SPEC-078：selftest 新增 ST88/ST89 并同步总数 87→89（无 Chromium 109 时 skip）；文档/GUIDE/CHANGELOG/known-limitations/索引/需求注记/ci-reviews/ADR-012 同步；Win7 结论标 `deferred: release gate`；20 轮 `-race` 与未测项如实记录。

### 回滚策略

M7 新增代码集中在 `internal/runner`、`cmd/browser_run`、`internal/tools/browser_m7*.go`、`internal/browser/m7_adapter.go` 与新增 core 可选类型/错误码；旧工具 schema/行为不变。关闭/移除新增工具注册即可回到 M6 的 9 工具面；Runner/CLI 独立于旧链路，不影响既有浏览器核心与 `browser_*` 工具。若 CI 真机发现 Chromium 109 行为差异，按票据回修并追加实测证据，不静默降级。

---

## 4. 排期（9 个工作日）

| 累计工作日 | 工作包 | 产出 |
| ---: | --- | --- |
| 0 – 0.5 | WP0 | SPEC-072 契约、ValueReader、错误码、Manager M7 上下文适配 |
| 0.5 – 1.75 | WP1 | SPEC-073 YAML 子集/JSON 解析、场景校验、变量/过滤 |
| 1.75 – 3.75 | WP2 | SPEC-074 Runner 执行器、步骤、断言与软断言 |
| 3.75 – 5 | WP3 | SPEC-075 HTML/JUnit/JSON 报告与 CLI |
| 5 – 7 | WP4 | SPEC-076 10 个 Agent 工具、权限/审批/工具集 |
| 7 – 8.25 | WP5 | SPEC-077 20 场景 + 真机 E2E/CLI/工具回归 |
| 8.25 – 9 | WP6 | SPEC-078 selftest ST88/ST89、文档、CI 评审/回填 |

---

## 5. 追踪矩阵

| 需求/清单 | 票据 | 测试 | 证据 |
| --- | --- | --- | --- |
| M7-01 场景格式 | SPEC-073/074 | `runner/scenario_test.go`、`runner/yaml_test.go`、`runner/steps_test.go` | YAML/JSON 解析与步骤执行单测；20 场景覆盖 |
| M7-02 Runner 池/并行/重试/超时/失败停止 | SPEC-074 | `runner/runner_test.go` | worker 保序、重试 attempts、超时、fail-fast 单测 + E2E 串并行 |
| M7-03 变量/fixture/setup-teardown/标签/分片 | SPEC-073/074 | `runner/vars_test.go`、`runner/filter_test.go`、`runner/runner_test.go` | 优先级/循环/未定义/标签/shard/setup-teardown 断言 |
| M7-04 断言 | SPEC-072/074/076 | `runner/expect_test.go`、`tools/browser_m7_test.go` | 7 类断言 + page/fake ValueReader + `browser_expect` E2E |
| M7-05 软断言聚合 | SPEC-074 | `runner/expect_test.go`、`runner/runner_test.go`、M7 失败 E2E | 继续执行、聚合错误、报告含全部软错误 |
| M7-06 HTML 报告 | SPEC-075/077 | `runner/report_test.go`、`TestM7E2E*` | 报告含步骤/耗时/截图/trace/video/HAR 链接、转义/无外链 |
| M7-07 JUnit XML | SPEC-075 | `runner/report_test.go` | XML 解析、failure/skipped/time 映射 |
| M7-08 Agent 工具 | SPEC-076 | `tools/browser_m7_test.go`、`tools/browser_m7_e2e_windows_test.go` | 10 个工具注册/schema/行为/真机 E2E；登录/填表/下载/PDF |
| M7-09 稳定 schema | SPEC-072/076 | `tools/browser_m7_test.go`、`core/m7_contract_test.go` | 固定参数名/错误码/context_id/page_id 输出断言 |
| M7-10 权限模型 | SPEC-076 | `tools/browser_m7_test.go`、`agent/prompt_test.go`/权限测试 | NeedsApproval 矩阵、只读拒绝、白名单/确认通道/permTarget/permDetail |
| M7-11 CLI/应用入口 | SPEC-075/077 | `cmd/browser_run/main_test.go`、`m7_cli_e2e_windows_test.go` | `--list/--validate` 单测 + 真机 `--workers 2 --report` |
| M7-12 20 E2E + 并发稳定 | SPEC-077/078 | `internal/browser/m7_e2e_test.go`、ST88/ST89 | CI 真机 workers=1/4 通过、0 skip |
| M7-13 文档 | SPEC-078 | 文档审查 | GUIDE/工具参考/迁移说明/限制/CHANGELOG/index/ADR-012/ci-reviews |
| NFR-4 双架构 | SPEC-078 | `go build ./...` amd64/386 | CI build 矩阵 |
| NFR-5 旧工具 | SPEC-076/078 | `internal/tools -run TestBrowser`、`browser_migration_test.go` | 旧 9 工具回归通过（总数 19） |
| NFR-6 安全 | SPEC-074/075/076 | 脱敏断言、报告无凭据值、只读/确认测试 | trace/HAR/报告/错误无固定秘密值明文 |
| NFR-7 路径 | SPEC-074/076 | upload/download/pdf/storage/trace 白名单/只读/审计测试 | 既有 `LocalPathPolicy` + 工具兜底检查 |
| NFR-8 结构化日志 | SPEC-072..077 | `PwError` 稳定码 + `step.ErrorCode`/`Result.ErrorCode` | `invalid_scenario`/`scenario_failed`/`expectation_failed`/`runner_failed` 等 |

---

## 6. 风险与回滚

| 风险 | 触发信号 | 处置 |
| --- | --- | --- |
| YAML 子集解析边界覆盖不足 | 20 场景或用户场景出现解析错误 | 保持语法子集文档化；测试覆盖常见块/行内/引号/块标量；复杂场景鼓励 JSON；错误信息带行号 |
| worker 池并发竞争/结果乱序/死锁 | `-race`、E2E workers=4 或单测不稳定 | 每个场景独立 Context+Page；结果按索引槽位写入并 `WaitGroup`；不共享可变状态；失败/跳过计数 atomic |
| 失败证据导出拖慢或写白名单被拒 | E2E 超时、报告缺证据 | 证据导出 best-effort + 短超时；CLI 将报告目录加入 `AllowedLocalPaths`；场景失败后独立短上下文导出 |
| 20 场景在 Windows CI 超时/flaky | `TestM7E2E*` 超时或偶发失败 | 场景使用稳定 fixture 与显式等待；并行 workers=4 限制 max contexts（默认 4，需提高/注意 MaxContexts）+ 每个场景关闭 Context；runner 为每场景设置合理超时；按首跑证据调整 |
| 工具数量膨胀挤占小模型上下文 | core profile schema 过多 | core profile 只增加 `browser_find`/`browser_expect`（共 7 个 browser 工具），其余仅 `tool_load`；full profile 全量 19；工具描述保持简洁 |
| 工具层绕过只读/白名单/审批 | 绕过测试/安全评审 | 所有写路径先过工具层只读检查 + core 路径策略；`NeedsApproval` action 级矩阵测试；`permTarget/Detail` 完整；确认通道缺失拒绝 |
| 旧工具行为/测试回归 | `TestBrowser*` 失败 | 不改旧工具 schema/Run；`browser_context` 切换 activeTarget 时保持 `CorePage` 兼容；旧计数断言更新口径但旧行为测试原样保留 |
| 报告 XSS/外部资源/泄漏 | 报告断言失败 | `html/template` 自动转义；无外链 CSS/JS；报告不写入 vars 值/密码；产物路径用相对链接 |
| true Win7/32 位运行 | 未验证 | 双架构编译通过；`deferred: release gate`；不伪造 |

---

## 7. 验证命令

单包（每完成一步就跑）：

```powershell
go test ./internal/runner -count=1
go test ./internal/browser/core ./internal/browser/page -count=1
go test ./internal/tools -run 'TestBrowser' -count=1
go test ./internal/agent -count=1
go test ./cmd/browser_run -count=1
```

M7 验收：

```powershell
go test ./internal/runner ./cmd/browser_run -count=1
go test ./internal/browser -run 'TestM7' -count=1
go test ./internal/tools -run 'TestBrowserM7' -count=1
go test ./... -count=1 -timeout 20m
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
```

> 本地无 Chromium 109 时真机用例 skip；CI `e2e-browser` 以 `W7H_REQUIRE_BROWSER=1` 零 Skip 门禁运行 `TestM7E2E*`/`TestM7CLI*`/`TestBrowserM7E2E`，证据回填 `docs/browser-core-decisions.md` 与 `docs/ci-reviews.md`。

---

## 8. 收尾清单（SPEC-078）

- [x] SPEC-072..078 状态/AC/实现记录/真机证据回填。
- [x] `docs/specs/browser-core-index.md`：状态行、票据表、覆盖表、就绪表、变更记录。
- [x] `docs/browser-core-decisions.md`：新增 ADR-012（工具预算 19 + core/full 按需加载、YAML 子集、Runner/失败证据、权限矩阵）+ M7 实测补充证据。
- [x] `docs/browser-core-requirements.md` §4.3 追加 M7 计划注记（不改 FR 原文）。
- [x] `internal/selftest` ST88/ST89、总数 87→89、测试计数与 README/GUIDE/webchat/win7-validation 同步。
- [x] `GUIDE.md`/`CHANGELOG.md`/`docs/known-limitations.md`/`testdata/runner/README.md` 更新。
- [x] `.github/workflows/ci.yml` 最小增量纳入 `TestM7E2E`/`TestM7CLI`/`TestBrowserM7E2E`；`docs/ci-reviews.md` 新增 `CI-20261221-05`（workflow 哈希、真机 run 证据）。
- [x] 清理临时文件/后台任务；未验证项如实记录（Win7 deferred、20 轮 `-race` 未执行等）。

---

## 9. 执行结果（2026-12-21 收尾记录）

- **范围交付**：SPEC-072..078 全部 done。新增 `core.ValueReader`/`ElementFinder` 与 `invalid_scenario`/`scenario_failed`/`expectation_failed`/`runner_failed` 错误码；`internal/runner`（最小 YAML/JSON、严格校验、变量/fixture/tags/shard、worker 池并行保序、重试/超时/fail-fast、setup/teardown、步骤 goto/action/wait/expect/upload/download/pdf/mock/storage、7 类断言 + 软断言、失败证据 trace/HAR/screenshot/video 可选、HTML/JUnit/JSON 报告）；`cmd/browser_run` CLI；10 个新 `browser_*` 工具（总数 9→19，旧 9 个 schema/行为不变；ADR-012 更新旧 9/11 口径）；Manager 命名隔离 Context 适配与 `InspectTarget` 改用活动 core.Page；`testdata/runner/` 20 个场景；ST88/ST89 自检（总 87→89）；ADR-012/索引/需求注记/GUIDE §14.5.1/CHANGELOG/known-limitations/CI-20261221-05。
- **真机 CI（CI-20261221-05）**：
  - 首轮 run `50742757941`（head `2e3554a`）7/8 job success，e2e 仅 3 处失败：`TestBrowserM7E2E`（旧 browser_act 守卫读 legacy 连接，修复为活动 core.Page）、`07_hover_scroll`（`html` 根元素 scroll 句柄语义 → 改滚普通元素）、`11_download`（file_name 与服务端 Content-Disposition 不一致 → 改按 size 匹配）；`TestM7E2EFailureReportArtifacts` 与 CLI 真机用例首轮通过。
  - 修复提交 `93db637` 后 run `50744187310`（run_number 447，head `93db637`）8/8 job success：Chromium 109.0.5414.0 下 `E2E 通过：179 个用例，0 skip`；`TestM7E2E20ScenariosSerialAndParallel` PASS 30.55s（serial 20.33s 20/20，parallel workers=4 8.05s 20/20）、`TestM7E2EFailureReportArtifacts` PASS 3.44s、`TestBrowserM7E2E` PASS 5.96s、`TestM7CLIEndToEnd` PASS 1.81s、`TestM7CLIFailureArtifacts` PASS 1.63s；staged selftest `PASS=88 FAIL=0 SKIP=1 TOTAL=89`（ST88/ST89 真机通过，唯一 skip ST16）；无 Chromium selftest `PASS=76 FAIL=0 SKIP=13 TOTAL=89`。
- **未验证项**：`TestM7E2E -race -count=20` 20 轮压测在 M7 收尾时未执行，**后续补测（2026-12-21，CI-20261221-06 / run `50756251492`）**：`TestM7`（755,143 ms）、`TestM7CLI`（76,460 ms）、`TestBrowserM7E2E`（144,329 ms）均 20/20、0 skip/0 fail/无 race；Win7 SP1 x64/x86 真机 `deferred: release gate`（SPEC-019/ADR-006）；本地无 Chromium 109 运行时，真机行为均由 CI 证据覆盖；不宣称 4GB 内存目标达标。
