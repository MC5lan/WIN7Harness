---
id: SPEC-040
title: 交付 M2 回归套件与并行稳定性验证
status: done
priority: P1
depends-on: [SPEC-037, SPEC-038, SPEC-039]
source:
  - docs/browser-core-m2-plan.md#WP6-fixture-与回归1d
  - docs/browser-core-m2-plan.md#0-访谈确认记录
  - docs/browser-core-requirements.md#NFR-9
owner: unassigned
---

# SPEC-040: 交付 M2 回归套件与并行稳定性验证

## 背景

M2 的四块能力必须端到端证明，而不是只靠单测。已有 fixture 覆盖了 open/closed shadow 与跨域 iframe，但缺"两个 Context 的 Cookie/localStorage 互不影响"的页面，也没有并行事件归属的断言。

本票是 M2 的验收票：跑不通就不能宣布 M2 完成。

## 范围

- 包含：
  - 新增 `testdata/browsersite/context.html`（写读 cookie + localStorage + 权限探针）
  - 新增 `internal/browser/m2_e2e_test.go`
  - 7 组场景：Context 隔离、跨域 iframe、open shadow、closed shadow、句柄重试、能力缺失、并行
  - 开发机内存观察记录
- 不包含：
  - SPEC-028 的 AC-2（flake）、AC-3（P95）——传输层定稿后重测
  - Win7 真机结论（SPEC-019 release gate）
  - 与 M2 验收无关的新生产代码；验收暴露缺陷按对应票据修复，修复范围与验证记录在实现记录及对应票据中列明

## 验收标准

- [x] AC-1：`context.html` 可写读 cookie 与 localStorage，并能回显"当前可见值"，供两个 Context 对比
- [x] AC-2：两个 Context 各写 cookie/localStorage/cache 后互不可见（四项隔离：Cookie、cache、localStorage、默认权限）
- [x] AC-3：`oopif.html` 的 `#cross-frame` 内填表 + 提交成功；事件 `TargetID/PageID/FrameID` 正确
- [x] AC-4：`#shadow-open-btn` 可点且状态文案更新；`#shadow-closed-btn` 可点且 `__shadowClosedClicks` 为 1
- [x] AC-5：刷新后旧句柄返回 `detached`，重新定位成功且只点一次
- [x] AC-6：强制关闭 auto-attach 时，跨域 frame 返回 `unsupported_capability`，不重试、不回退主文档
- [x] AC-7：2 Context + 4 Page 并行操作，事件不串号（每个动作的事件归属可与发起方对应）
- [x] AC-8：跨域用例起双监听（`-addr 127.0.0.1:18080 -alt 127.0.0.1:18081`），否则用例自检失败并提示
- [x] AC-9：`go test ./internal/browser -run 'TestM2' -race -count=20` 零失败；无 Chromium 环境整包 skip 并打印原因
- [x] AC-10：记录开发机在 2 Context + 4 Page 下的峰值内存；**不声称 Win7 4GB 达标**

## 技术说明

- 本票的 `-count=20` 只证明 M2 新用例稳定，**不替代** SPEC-028 AC-2 的 flake 基线（定义不同：一个是新用例稳定性，一个是整体套件 flake 率）。
- 并行用例的断言不能靠"看日志没报错"，要断言每个事件带正确的 `PageID/FrameID` 且动作结果属于发起方。
- 内存记录用 `Get-Process` 采样，写入本票验证结果；标注"开发机"与机器配置。

## 依赖与风险

- 依赖：037（句柄）、038（closed shadow）、039（工具迁移，保证旧路径不干扰测试）
- 风险：并行用例在 CI 小机器上超时 → 单独标记、可在 CI 排除，但本地必须跑
- 风险：`-count=20` 与完整 `go test ./...` 时间叠加过长 → 压测只在 `internal/browser` 包内跑

## 验证方式

```powershell
go run ./cmd/browsersite -addr 127.0.0.1:18080 -alt 127.0.0.1:18081
go test ./internal/browser -run 'TestM2' -race -count=20
go test ./internal/browser -run 'TestM2' -count=1 -v
```

## 未决问题

- [ ] 并行用例是否进 CI required——影响：CI 时长；建议进，超时阈值单独放宽（由 SPEC-041 / 阶段 CI 统一处理，本票不修改 workflow）

## 实现记录（2026-12-15）

- 状态：已完成（AC-1～AC-10），`SPEC-040` -> done；关联提交/PR：无（未 commit）。
- 依赖说明：`SPEC-037` / `SPEC-038` 为 done；`SPEC-039` 保持 `blocked`（仅 `browser_downloads(list)` 的 core 数据源待 M3）。联调确认四个工具用户可见功能齐全：`go test ./internal/tools -run TestBrowser -count=1 -v` 全绿（含 7 个旧工具回归与 `TestBrowserMigrationE2E`）。按用户指示先完成 M2 验收，不改写 `SPEC-039` 状态。
- 改动/产物：
  - 新增 `testdata/browsersite/context.html`：可写读 Cookie / localStorage，提供 geolocation 权限探针，页面回显 `#ctx-cookie`、`#ctx-local`、`#ctx-permission`、`#ctx-state` 并暴露 `window.__contextProbe`。
  - 新增 `internal/browser/m2_e2e_test.go`：`TestM2RegressionSuite` 包含 7 个子测试（`ContextIsolation`、`CrossOriginIframe`、`OpenShadow`、`ClosedShadow`、`HandleRetry`、`AutoAttachDisabled`、`Parallel`）。跨域用例自检或启动固定双监听 `browsersite -addr 127.0.0.1:18080 -alt 127.0.0.1:18081`，失败时带启动提示；`requireChromium109` 在无 Chromium 环境整包 skip 并打印原因；并行用例断言事件 `PageID` 与 `TargetID`/`FrameID` 以及动作结果归属发起方。
  - 同步 `cmd/browsersite/main_test.go` 将 `context.html` 纳入可服务 fixture 清单，`testdata/browsersite/README.md` 增加页面说明。
  - 验收缺陷修复（归属 `SPEC-035` Context 容量与 `SPEC-024` 事件归属，详见对应票据记录）：
    - `internal/browser/page/engine.go` 增加显式 `SharedBrowserSessionTransport` 能力判据：仅共享 browser session 的传输将 Context owned 页面按 `MaxContexts × MaxPagesPerContext` 单独限额，非 Context 页面保持 3 页 LRU，active 外部页面不再挤占 Context 配额；`Dial` 后持锁二次复核，配额满且无 victim 时关闭连接并返回 `unsupported_capability`。
    - `internal/browser/page/page.go`、`frame.go`、`frame_events.go` 为 console/load/pageerror 等事件补充 `frameId`，按 `executionContextId` 映射到实际 frame。
    - `internal/browser/page/engine_limit_test.go` 和 `page_test.go` 增加容量分离、并发复核、非共享传输上限、console frameId 映射测试；`m2_e2e_test.go` 的 Context 清理统一 5 秒超时并报告错误。
- 验收标准逐条证据：
  - AC-1：`context.html` 可写读 Cookie / localStorage 并回显；`ContextIsolation` 断言写入 alpha / beta 后页面可见值分别为 alpha / beta。
  - AC-2：`ContextIsolation` 两个 `Isolated` Context 分别写入 Cookie、localStorage、cache；A 仅授予 geolocation 后为 `granted`，B 保持默认 `prompt`；A 同 Context cache 命中不产生第二次服务端请求，B 请求同一 URL 得到不同响应；刷新后仍互不可见。
  - AC-3：`CrossOriginIframe` 断言 `#cross-frame` src 为 `http://localhost:18081/oopif-child.html`；OOPIF 导航事件 `PageID` 为主页 ID，`targetId` / `frameId` 非空、相等且异于主页目标；填表提交后子 frame 文本为 `submitted:<value>`，主文档无子页状态。
  - AC-4：`OpenShadow` 点击 `#shadow-open-btn` 后 `#shadow-status` 为 `open root clicked`、`__shadowClicks==1`；`ClosedShadow` 点击 `#shadow-closed-btn` 后 `__shadowClosedClicks==1`。
  - AC-5：`HandleRetry` 刷新前取得带 session / frame / loader / world / objectId 的句柄，刷新后等待导航事件使旧句柄失效；旧句柄 `Click` 返回 `detached` 且点击数为 0；重新定位点击成功且 `__shadowClicks==1`。
  - AC-6：`AutoAttachDisabled` 通过测试内包装传输让 `Target.setAutoAttach` 返回 `unsupported_capability`，跨域 frame 动作返回 `unsupported_capability`；`DOM.describeNode` 仅 1 次（无重试），主文档同 id 孪生按钮点击数为 0（不回退主文档）。
  - AC-7：`Parallel` 使用 2 个隔离 Context、共 4 个 Page，并行各执行 5 轮填表 / 点击 / console；逐页断言输入值归属、点击计数为 5，导航事件 `PageID/TargetID/FrameID` 均属于本页，console 事件的 `PageID`、`frameId` 与每轮精确消息 `m2-event:<tag>:0..4` 均恰好归属发起页且各出现一次，无串号、重复或丢失。
  - AC-8：跨域用例先执行 `m2DualSiteReady` 自检 `127.0.0.1:18080/oopif.html`、`127.0.0.1:18081/oopif-child.html`、`http://localhost:18081/oopif-child.html` 与 iframe src；未运行则按固定参数启动 `cmd/browsersite`，自检失败输出 `go run ./cmd/browsersite -addr 127.0.0.1:18080 -alt 127.0.0.1:18081` 提示并失败。
  - AC-9：`go test ./internal/browser -run 'TestM2' -race -count=20 -timeout 20m`：PASS（修复后复跑：`ok win7harness/internal/browser 124.645s`，零失败、无 race 报告）；`go test ./internal/browser -run 'TestM2' -count=1 -v`：PASS（7/7 子测试，8.551s）。无 Chromium 环境验证：将测试二进制复制到仓库外空目录运行 `browser-nobrowser.test.exe -test.run=TestM2 -test.v`，输出 `--- SKIP: TestM2RegressionSuite` 并打印 Chromium 109 运行时不可用原因，退出码 0。
  - AC-10：开发机内存采样（2026-12-15；Microsoft Windows 11 专业版 10.0.26300；ASUS TX Gaming FA608PM；AMD Ryzen 9 8940HX 16C/32T；32 GB RAM；NVIDIA GeForce RTX 5060 Laptop GPU + AMD Radeon 610M）：在 `TestM2RegressionSuite/Parallel` 运行期间用 PowerShell `Get-Process -Name chrome` 过滤路径含 `third_party\chromium109` 的进程，每 20ms 对 `WorkingSet64` 求和，共 202 个样本；峰值 `561,774,592` 字节（约 `535.8 MiB`），峰值样本 10 个进程（最大观察 11 个）。**仅为开发机观察值，不声称 Win7 4GB 达标**；Win7 真机结论仍归 SPEC-019 release gate。
- 其他实际验证：
  - `go test ./internal/browser/page -run 'TestEngine|TestConsoleEvent' -race -count=1 -v`：PASS（含容量分离、并发复核、非共享传输上限与 console frameId 映射）。
  - `go test ./internal/browser/page ./internal/browser/cdp -race -count=1`：PASS（`page 20.027s`、`cdp 2.418s`）。
  - `go test ./cmd/browsersite -count=1`：PASS。
  - `go test ./internal/tools -run TestBrowser -count=1 -v`：PASS（5.316s）。
  - `go test ./internal/browser -run '^(TestCoreE2EMultiPage|TestCoreE2EOOPIF|TestCoreE2EDetached|TestCoreE2EParallelPages|TestCoreE2ETabs|TestCoreE2EClosedShadow)$' -count=1`：PASS（13.674s）。
  - `go build ./...`、`GOARCH=386 go build ./...`、`go vet -unsafeptr=false ./internal/browser ./internal/browser/page ./cmd/browsersite`：退出码均 0；`gofmt -l` 无输出；`git diff --check` 通过。
- CI 影响：待评估
  - 变更：新增 `internal/browser` 的 `TestM2RegressionSuite`、新增 `testdata/browsersite/context.html` 并加入 `cmd/browsersite` fixture 测试；新增 page 容量单测；未修改 `.github/workflows/`。
  - 命令与出处：`go test ./internal/browser -run 'TestM2' -race -count=20 -timeout 20m`（SPEC-040 验证方式）；`go test ./internal/browser/page -race -count=1`；`go test ./cmd/browsersite -count=1`。
  - 本地结果：上述命令均 PASS（详见 AC-9 / 其他实际验证）。
  - 影响范围：`internal/browser`、`internal/browser/page`、`cmd/browsersite`；`.github/workflows/ci.yml` 的 `e2e-browser` 当前 `-run` 正则尚未包含 `TestM2`，required 列表也未包含该套件；是否纳入及超时阈值由阶段 CI / SPEC-041 统一评估，本票未改 workflow。