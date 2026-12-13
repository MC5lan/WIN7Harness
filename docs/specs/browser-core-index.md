# 浏览器核心 Spec 索引 / Browser Core Spec Index

状态：**SPEC-015/016/017/018/020/021/022/023/024/025/027 已完成（done）；SPEC-026 done（Chromium 109 实测，WebView2 AC-7 待复测）；SPEC-019 为 ready；SPEC-028 保持 draft（fixture/性能基线未完成）；M2–M7 待拆解**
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
| SPEC-019 | 增加 Win7 浏览器冒烟验证入口 | ready | P2 | 015, 017 | FR-0.6；NFR-3（release gate） | [SPEC-019](SPEC-019-win7-browser-smoke.md) |
| SPEC-020 | 定义浏览器核心接口与错误模型 | done | P1 | — | FR-1.1/1.11/1.12；NFR-8/10 | [SPEC-020](SPEC-020-core-interfaces-errors.md) |
| SPEC-021 | 支持九类选择器语法与 frame 注入引擎 | done | P1 | 020 | FR-1.2/1.3/1.4/1.5 | [SPEC-021](SPEC-021-selector-engine.md) |
| SPEC-022 | 实现 actionability 检查与自动滚动 | done | P1 | 021 | FR-1.6/1.7/1.8 | [SPEC-022](SPEC-022-actionability-scroll.md) |
| SPEC-023 | 实现点击与输入动作 | done | P1 | 022 | FR-1.9/1.10 | [SPEC-023](SPEC-023-click-and-input.md) |
| SPEC-024 | 支持多 Page、页面事件与弹窗处理 | done | P1 | 023 | FR-1.13/1.14/1.15 | [SPEC-024](SPEC-024-multi-page-events-dialog.md) |
| SPEC-025 | 支持导航与等待条件 | done | P1 | 020, 024 | FR-1.16 | [SPEC-025](SPEC-025-navigation-waiting.md) |
| SPEC-026 | 将 browser_observe/act 迁移到 Locator 且保持参数兼容 | done（WebView2 待复测） | P1 | 023, 025 | FR-1.17/1.18；NFR-5 | [SPEC-026](SPEC-026-tools-migration.md) |
| SPEC-027 | 动作失败时归档截图与 DOM 摘要 | done | P2 | 026 | FR-1.19；NFR-6（部分） | [SPEC-027](SPEC-027-failure-artifacts.md) |
| SPEC-028 | 交付 30 个 fixture 场景与性能基线 | draft | P1 | 021…027 | FR-1.1/1.20；NFR-1/2/5 | [SPEC-028](SPEC-028-fixture-suite-perf-baseline.md) |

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
| FR-1.20 30 个 fixture | SPEC-028 | 覆盖 |

### 2.3 非功能需求

| 需求 | 票据 | 状态 |
| :--- | :--- | :--- |
| NFR-1 P95 < 150ms | SPEC-028 | 覆盖（开发机基线） |
| NFR-2 flake < 1% | SPEC-028 | 覆盖 |
| NFR-3 Win7 兼容 | SPEC-019（release gate） | 部分覆盖；M0–M7 全量待 M2+ |
| NFR-4 amd64/386 构建 | SPEC-015/018/028 | 覆盖 |
| NFR-5 旧工具不退化 | SPEC-026、SPEC-028 | 覆盖 |
| NFR-6 无明文密钥 | SPEC-027（DOM 摘要脱敏） | 部分覆盖；HAR 脱敏待 M4 |
| NFR-7 上传下载白名单 | — | **延期到 M3** |
| NFR-8 结构化日志 | SPEC-020（Observer）、SPEC-027 | 覆盖 |
| NFR-9 并行资源上限 | — | **延期到 M2** |
| NFR-10 引擎可替换 | SPEC-020 | 覆盖 |

### 2.4 M2–M7（待拆解，暂不建票）

| 里程碑 | 需求 | 为什么暂不建票 |
| :--- | :--- | :--- |
| M2 | FR-2.1…FR-2.4 | 依赖 SPEC-016 的能力矩阵结论；`storageState`/`Permissions` 字段虽在 SPEC-020 预留，但隔离实现需要先知道 `createBrowserContext` 是否可用 |
| M3 | FR-3.1…FR-3.3 | `Page.printToPDF`/`setDownloadBehavior` 在 109 的支持情况由 SPEC-016 决定 |
| M4 | FR-4.1…FR-4.3 | 需先确认 `Fetch`/`Network` 矩阵，且要与现有只读 guard 共存方案定稿 |
| M5 | FR-5.1…FR-5.2 | 依赖 M2 的 Context 与 M4 的网络事件（storageState 保存时机） |
| M6 | FR-6.1…FR-6.4 | 依赖 SPEC-027 的 Artifacts 结构稳定 |
| M7 | FR-7.1…FR-7.6 | 依赖 M1–M6 工具 schema 冻结 |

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
```

拓扑序（同层可交错）：

1. `SPEC-015`、`SPEC-017`、`SPEC-020`（三条独立起点）
2. `SPEC-016`、`SPEC-018`、`SPEC-019`、`SPEC-021`
3. `SPEC-022` → `SPEC-023` → `SPEC-024` → `SPEC-025`
4. `SPEC-026` → `SPEC-027`
5. `SPEC-028`（收口）

无循环依赖。`SPEC-019` 是唯一 P2 且仅 release gate 使用，可最后补。

## 4. 就绪条件检查

| 票据 | 范围清楚 | 验收可测 | 依赖已识别 | 无阻断问题 | 结论 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| 015 | 是 | 是 | 是 | 否（Q1 已关闭） | done |
| 016 | 是 | 是 | 是 | 否 | done |
| 017 | 是 | 是 | 是 | 否 | done |
| 018 | 是 | 是 | 是 | 否（Q1 已关闭） | done |
| 019 | 是 | 是 | 是 | 否 | ready |
| 020 | 是 | 是 | 是 | Q3（是否暴露 Locator）非阻断 | done |
| 021 | 是 | 是 | 是 | 否 | done |
| 022 | 是 | 是 | 是 | 否 | done |
| 023 | 是 | 是 | 是 | 否 | done |
| 024 | 是 | 是 | 是 | 否（page 级直连 ≤4，已实测定稿） | done |
| 025 | 是 | 是 | 是 | 否 | done |
| 026 | 是 | 是 | 是 | WebView2 待复测 | done（Chromium109） |
| 027 | 是 | 是 | 是 | 否（默认写 LocalDataDir + 3 天保留，已可配置） | done |
| 028 | 是 | 是 | 是 | 已解决：e2e-browser job；30 fixture 与性能基线仍未完成 | draft |

## 5. 与需求文档的差异

- 需求文档 Q1–Q6 仍开放，票据中对应写成"未决问题"，未被当作事实。
- NFR-7、NFR-9 明确延后到 M3/M2，不建票。
- WebView2 矩阵本机采集于常青版 158（`docs/cdp-capability-matrix-webview2.md`）；Fixed 109 的 host 复测留给 SPEC-019 的 Win7 release gate。
## 6. 状态变更记录

| 日期 | 变更 |
| :--- | :--- |
| 2026-12-12 | SPEC-021/022/023/024/025/026 实现并验收：选择器引擎、actionability、点击/输入、多 Page/dialog、四档导航、open/observe/act 切 core。Chromium 109 本机 E2E 全通过；`go test ./internal/browser/... ./internal/tools`、`-race`、amd64/386 build 通过。SPEC-024 由 draft 定稿为 page 级直连（≤4 连接）。SPEC-026 AC-7 的 WebView2 一半待 Fixed 109 运行时复测。 |
| 2026-12-12（复查） | 修复阻断 2 项（写操作守卫只认 CSS、守卫与动作目标优先级相反）、重要 8 项、次要 11 项；新增 `e2e-browser` CI job（缺运行时/任意 skip/关键用例未跑都会红）；`internal/browser/page` 新增协议测试，Linux 侧也执行 |
| 2026-12-13（第二轮复核） | 修复重要/次要项：iframe/shadow/自定义元素宿主 click 按写操作处理、`input type=image`、元素引用文本校验、`Tabs switch` guard 实时快照、`SetGuardPolicy` 对已安装页面生效、`CloseTarget` HTTP 优先、role name 空格解析；CI 白名单补 5 个回归测试。两个阻断遗留（select 子串匹配、深 DOM 稳定选择器）未修，待单独立项 |
| 2026-12-13（SPEC-027） | 失败产物落地：`page/artifacts.go`、动作失败钩子、默认 `<LocalDataDir>/browser-artifacts` + 3 天保留（可配置）、DOM/console 双层脱敏、`failure_artifacts` 工具结果；新增 page 单测与 Chromium 109 E2E，AC-1～AC-7 通过 |
| 2026-12-13（第三轮） | 修复两个阻断：`inject.js` v4 增加 legacy select 单遍历（`trim(text)`/`value`/`text` 子串，仅 `change`）；结构路径上限 4→64 段，超限仍 fail closed。新增 `TestCoreE2ELegacySelect`、`TestCoreE2EDeepElementRef` 并纳入 `e2e-browser` required；CI 同款 E2E 22 pass / 0 skip / 0 fail |
| 2026-12-13（SPEC-027 复核修复） | 脱敏改用 HTML 解析器并补 URL userinfo/`api_key`/fragment/截图错误；stale element 归为 `detached`，参数错误不抓；legacy select 只抓一次；工具回灌压缩到 8KB 预算；补齐 `Wait`/`WaitForURL`/无目标 scroll 钩子。新增密码含 `>`、URL 凭证、Wait 运行时失败、select 目录计数等回归测试，E2E required 增加 `TestCoreE2ELegacySelectFailureArtifactsOnce` |
