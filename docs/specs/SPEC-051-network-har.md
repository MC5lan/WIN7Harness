---
id: SPEC-051
title: 支持网络采集与 HAR 1.2 生成导出
status: done
priority: P1
depends-on: [SPEC-049, SPEC-050]
source:
  - docs/browser-core-requirements.md#FR-4.1
  - docs/browser-playwright-core-construction.md#M4-01
  - docs/browser-playwright-core-construction.md#M4-02
  - docs/browser-playwright-core-construction.md#M4-03
  - docs/browser-playwright-core-construction.md#M4-04
  - docs/browser-core-m4-plan.md
owner: unassigned
---

# SPEC-051: 支持网络采集与 HAR 1.2 生成导出

## 背景

运维/CI 场景要求失败可复现（需求 §2），安全/合规要求 HAR 无明文凭据。现有 `Network` 域从未启用，采集、聚合、HAR 1.2 生成与导出全部从零建。访谈 ③ 已定：显式开启、作用域单 page、响应体默认采集、单条 1 MiB 上限。

## 范围

- 包含：
  - 新建 `internal/browser/page/har.go`（采集器 + 事件聚合）与 `internal/browser/core/har.go`（`HAROptions/HARResult/HARRecorder` 类型与能力位）；复用 `cdp.Session`（SPEC-034）与 `frame_events.go` 分发模式。
  - 显式 start/stop：按该 page 的 root session 与全部 OOPIF session 启用 `Network` 域；entries 标注 frameId；stop 或 page 关闭时结束录制。
  - 事件聚合：`requestWillBeSent / responseReceived / loadingFailed / loadingFinished` 与重定向链；事件队列有界（SPEC-044 慢消费者隔离模式）；单次录制 entries 上限（默认 5000，可配置，超限丢最旧并计数告警）。
  - 响应体：`Network.getResponseBody`，单条 1 MiB 上限，超限截断并记 `_w7hTruncated` 元数据；文本直存、二进制 base64。
  - HAR 1.2 生成：`log{version, creator, pages, entries}`、timings、`_resourceType`；写入前过 SPEC-050 脱敏引擎。
  - 导出：路径必须通过 SPEC-042 `AuthorizeLocalPath` 白名单，经 `SaveUserArtifact` 落盘并写审计；沿用既有防覆盖语义。
- 不包含：
  - `browser_har` 工具（SPEC-055）。
  - HAR 保留期清理（归 M6，需求 Q5）——2026-12-21 Q5 已关闭：显式 HAR 导出由用户管理；失败自动归档 HAR 随失败产物目录默认 3 天清理，见 M6 计划 §0/ADR-011。
  - 请求拦截/Mock（SPEC-052）。
  - WebView2（ADR-009：`unsupported_capability`）。

## 验收标准

- [x] AC-1：显式 start/stop 语义成立；未 start 即 stop、重复 start 返回结构化错误；停止/关闭后采集终止且事件订阅清理干净。
- [x] AC-2：事件聚合覆盖成功、失败、重定向链三类条目，timings 与 `frameId` 齐全；事件队列有界、entries 达上限后丢最旧并计数告警，不阻塞 reader。
- [x] AC-3：响应体默认采集，超 1 MiB 截断并带 `_w7hTruncated`；文本与二进制（base64）两种形态都正确落盘。
- [x] AC-4：生成的 HAR 通过自研 HAR 1.2 校验器（必填字段、数值类型、条目数与采集记录一致）；写入前脱敏，样例流经 NFR-6 grep 零命中。
- [x] AC-5：导出路径越界（白名单外、`..`、符号链接/联接逃逸）被拒绝并写审计；合法导出记录产物与审计。
- [x] AC-6：只读模式允许采集与导出（被动能力）；未声明 M4 能力位的引擎 fail closed 返回 `unsupported_capability`。

## 技术说明

- 先写失败测试：假 transport 回放事件流，断言 entries/timings/重定向链、body 截断、entries 上限、未 start 报错。
- `Fetch` 域同时启用时对 `Network` 事件时序的影响在 SPEC-052 处理（无规则不启用 Fetch），本票不假设二者并存。
- 端到端真实浏览器用例归 SPEC-056；本票验收以假 transport 单测 + 最小真机冒烟为准。

## 依赖与风险

- 依赖：SPEC-049（矩阵结论：`Network.enable/getResponseBody`）、SPEC-050（脱敏）、SPEC-042（路径白名单/审计，已 done）。
- 风险：网络事件量远超既有域——有界队列与 entries 上限是硬约束；`getResponseBody` 在导航后可能不可得，失败条目记 `_w7hBodyError` 而非中断导出。

## 验证方式

```powershell
go test ./internal/browser/core ./internal/browser/page -run 'TestHAR|TestHar' -race -count=1
go test ./internal/browser/core ./internal/browser/page -race -count=1
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
```

## 未决问题

- 无阻断问题。entries 上限默认 5000 与队列容量沿 SPEC-044 量级，SPEC-049 矩阵结论如显示更保守的 `maxResourceBufferSize` 约束则按实测调整。

## 实现记录

- 日期：2026-12-19
- 状态：**done**（开票时 front matter 为 `draft`，用户显式指定本票实现；依赖 SPEC-049/050 均 done、无阻断未决问题，沿 SPEC-050 先例由 `in-progress` 推进并结票）
- 代码改动（`.github/workflows/` 未动）：
  - `internal/browser/core/har.go`（新增）：`HAROptions`（`MaxEntries` 默认 5000、`SkipBodies` 默认 false 即响应体默认采集）、`HARExportOptions`、`HARSummary`、`HARResult`（含 `Validate` 产物一致性）、可选 Page 接口 `HARRecorder`（`StartHAR/StopHAR/ExportHAR`）、HAR 1.2 文档类型与自研校验器 `ValidateHAR`/`HAR.Validate`（必填字段、数值类型/取值范围、timings、`_w7hTruncated` 与 `_w7hOriginalSize` 配对、条目数/页面数与摘要一致）。
  - `internal/browser/core/engine.go`、`errors.go`、`artifacts.go`：新增 `CapabilityHAR` 与 `CapabilitiesM4 = CapabilityHAR`；新增 `CodeHarFailed`（`har_failed`）+ `NewHarFailed`（SPEC-049 附录 B，本票一次加齐）；新增 `ArtifactHAR`（`har`）与 `LocalFileHAR`（`har`）并接入 `Valid()`。
  - `internal/browser/page/har.go`（新增）：HAR 采集器实现——有界事件队列（容量 1024，满则丢最旧 + `DroppedEvents` 计数 + `logf` 告警，`enqueue` 非阻塞）；消费 goroutine 聚合 `requestWillBeSent/responseReceived/loadingFinished/loadingFailed` 与重定向链（每跳一条 entry，`_w7hRedirectFrom` 关联上一跳）；entries 上限丢最旧 + `DroppedEntries` 计数告警；timings 由 CDP 单调时间戳差计算（未知项 -1），条目带 `_resourceType`/`_w7hFrameId`；**生成时脱敏**（URL→`redact.URL`、headers→`redact.Headers`、query 敏感键占位、postData/响应体 JSON→`redact.JSON`、文本→`redact.Text`）；`Network.getResponseBody` 独立 5s 超时，文本与 base64 二进制两形态，解码字节超 1 MiB 截断并记 `_w7hTruncated`/`_w7hOriginalSize`，抓取失败记 `_w7hBodyError` 不中断；`StartHAR` 对 root session 与全部 OOPIF session 启用 `Network` 域，重复 start/未 start 即 stop 返回 `har_failed`；`StopHAR` 幂等返回摘要；`markClosed` 结束录制（此后可导出已终结数据）；`ExportHAR` 自动终结进行中录制→`ValidateHAR`→`SaveUserArtifact(ArtifactHAR)` 落盘与审计→`HARResult.Validate`。
  - `internal/browser/page/page.go`、`frame_events.go`：Page 新增 `har` 字段；`handleEvent`（无 frameRegistry 旧直连）/`handleFrameEvent`（root 与 OOPIF 子 session）把 4 类 `Network.*` 事件送入采集器；录制期间新挂载的子 session 在 `startFrameSession` 补 `Network.enable`；`markClosed` 调用 `stopOnClose`。
  - `internal/browser/page/localpath.go`：`artifactKindAction` 映射 `ArtifactHAR→LocalFileHAR`、`validLocalActionAccess` 允许 HAR 写；`localPathDecision` 对 `LocalFileHAR` 豁免只读 deny（依据 SPEC-049 附录 A R2 定稿只读决策表"只读模式允许 HAR 导出"与 SPEC-051 AC-6），白名单/规范化/链接逃逸/ADS/防覆盖/审计全部保留；既有 download/pdf/screenshot 只读行为不变。
  - `internal/browser/core_adapter.go`：`engine=chromium109` 能力声明追加 `CapabilitiesM4`（含 `CapabilityHAR`）；WebView2/其他引擎保持零能力 fail closed。
  - 测试：`internal/browser/core/har_test.go`、`internal/browser/page/har_test.go`（假 transport 回放事件流）、`internal/browser/m4_har_e2e_windows_test.go`（最小真机冒烟，`requireChromium109` 门控）；`internal/browser/page/localpath_test.go` 表测试补充 HAR 动作。
- 验收标准证据：
  - AC-1：`TestHARStartStopSemantics`（未 start 即 stop/export 返回 `har_failed`、重复 start 返回 `har_failed`、StartHAR 调用 `Network.enable`、stop 后事件不再入队、幂等 stop、消费 goroutine 退出后可重启）、`TestHARCloseEndsRecordingAndKeepsExportable`（关闭即终结录制、关闭后导出仍成功）、`TestHAROOPIFSessionsEnableNetworkAndTagFrameID`（root + OOPIF 子 session 启用 Network，录制中新挂载子 session 自动补启用）。
  - AC-2：`TestHAREventAggregationSuccessFailureRedirect`（成功/失败/重定向链 4 条 entries、timings 数值、`_w7hFrameId`/`_resourceType`/`_w7hRedirectFrom`/`_w7hError`、序列化过校验器）、`TestHARQueueBoundedDropOldestDoesNotBlockReader`（容量 2 时投递 4 条丢最旧 2 条且 reader 不阻塞）、`TestHAREntryCapDropsOldest`（MaxEntries=3 洪泛 5 条保留最新 3 条、DroppedEntries=2）。
  - AC-3：`TestHARResponseBodiesTextJSONBinaryTruncationAndError`（文本/JSON 脱敏/base64 二进制、文本与二进制 >1 MiB 截断并带 `_w7hTruncated`+`_w7hOriginalSize`、`getResponseBody` 失败记 `_w7hBodyError` 且不丢条目、导出 JSON 含元数据键）。
  - AC-4：`TestValidateHAR*`（有效文档、必填字段缺失/非法时间/越界状态/负数/NaN/Inf/非法编码、数值字段为字符串、条目数/页面数与摘要不一致均被拒）、`TestHARExportRedactionZeroNFR6Hits`（植入 Authorization/Cookie/Set-Cookie/X-Auth-Token/query token·sign·api_key/postData/响应体 token·secret/URL userinfo 共 14 个敏感值，导出文件关键字 grep 零命中 + 方案令牌正则零命中，非敏感标记与 `[REDACTED]` 保留防假通过）。
  - AC-5：`TestHARExportPathPolicyAndAudit`（白名单外、`..` 逃逸、符号链接/目录联接逃逸、已存在文件拒绝覆盖 → `path_not_allowed` + denied 审计 + 无文件副作用；合法导出 → 产物记录与磁盘一致 + allowed 审计 + 校验器通过）。
  - AC-6：`TestHARReadOnlyAllowsCollectAndExport`（只读模式采集/stop/导出成功并写 allowed 审计、只读下白名单外仍拒绝、同页 screenshot 导出仍 `read_only` 不回归）、`TestHARCapabilityFailClosed`（能力位缺失 Start/Stop/Export 均 `unsupported_capability` 且不调用 `Network.enable`，仅声明 M3 同 fail closed）。
- 验证命令与结果（Windows 开发机，实际执行）：
  - `go test ./internal/browser/core ./internal/browser/page -run 'TestHAR|TestHar' -count=1` → **ok**（page 0.898s）
  - `go test ./internal/browser/core ./internal/browser/page -run 'TestHAR|TestHar|TestValidateHAR|TestLocalPath|TestPageLocalPath|TestPageSaveUserArtifact' -race -count=1` → **ok**（core 1.341s / page 5.995s）
  - `go test ./internal/browser/core ./internal/browser/page -race -count=1` → **ok**（core 2.215s / page 16.509s）
  - `go test ./internal/browser -count=1` → **ok**（0.496s，含 `TestCoreEngineOptionsCapabilities` 期望值同步）；`go test ./internal/selftest/... -count=1` → **ok**
  - `go build ./...` → 通过；`GOARCH=386 go build ./...` → 通过；`gofmt -l internal/browser` → 无输出；`go vet ./internal/browser/...` → 无告警
  - `go test ./internal/tools/... -count=1` → `TestSandboxLowIntegrityToken` 失败（低完整性沙箱中 Git Bash `whoami` 报 `NtCreateDirectoryObject 0xC0000022`，为本机环境问题，与本票改动无关；本票未触碰该包）
- 未验证项：真机最小冒烟 `TestM4HARSmoke` 因本机无 Chromium 109 运行时（`dist/`/`third_party/chromium109` 不存在）按门控 SKIP，仅确认编译通过与 skip 行为；完整真机 E2E（含 `/secure` 脱敏扫描、OOPIF 真机采集）归 SPEC-056；未在 GitHub Actions 实跑；Win7 真机 release gate 归 SPEC-019。
- 设计说明：响应体抓取在消费 goroutine 内同步执行（独立 5s 超时），事件 reader 侧只做非阻塞入队，慢响应体只导致有界队列丢最旧事件并计数，不阻塞 CDP 事件分发；只读豁免仅限新增 `LocalFileHAR` 动作，是对共享门禁的语义性变更（有既有测试锁定其他动作行为）。
- 验收审查修复（2026-12-19）：按 code-review 结论修复 2 处次要问题——`enqueue` 丢弃告警日志此前把 session 键传给 `%d`（计数未入日志），改为在锁内捕获 `droppedCount` 后打印；删除 `handleLoadingFinished` 中被无条件赋值覆盖的死存储。修复后 `go build ./...`、`go vet ./internal/browser/page/`、定向 `-race` 复跑通过；审查同时确认内存峰值风险（5000×1 MiB 理论 ~5 GiB）为票据既有上限组合，未改行为，留 SPEC-056 实测评估。
- CI 修复（2026-12-19，PR #2 首轮 `test (windows-2022)` 红后）：`TestHARQueueBoundedDropOldestDoesNotBlockReader` 曾把队列容量设为 2，小于 setup 所需的 3 个事件（req/resp/fin）；单核或受约束调度下消费 goroutine 在 3 次投递间不被调度，`requestWillBeSent` 被丢最旧挤出队列，后续事件成孤儿、body 抓取不发生，轮询 3s 超时（本地多核不可复现，`GOMAXPROCS=1 -count=30` 可稳定复现）。产品行为符合设计（有界队列丢最旧 + 孤儿事件忽略），属测试自身缺陷：容量改为 3（setup 恰好装满、时序无关确定），洪泛改为 5 个未知事件（保留 3 丢 2，断言不变）。`GOMAXPROCS=1 -count=30` 复跑全绿；`-race -count=3`、page 全量 `count=1` 通过。同轮 CI 的 `TestM3E2EScreenshot/DPR1` 失败为 main 分支既有问题（CI runner `runneradmin` 目录长名 vs 8.3 短名 `RUNNER~1` 路径比较，PR #1 合并轮已红），与本票无关，记为候选新票据。
- CI 影响：**待评估**。
  - 变更：新增 core/page 的 HAR 测试面与 `internal/browser` 的 `TestM4HARSmoke`（真机门控，无运行时 skip）。
  - 命令与出处：票据验证命令 `go test ./internal/browser/core ./internal/browser/page -run 'TestHAR|TestHar' -race -count=1` 本地通过；CI 现行 `go test ./... -count=1 -timeout 15m` 自动覆盖新单测；`e2e-browser` 的 `-run`/`$required` 尚未纳入 `TestM4HARSmoke`（与 M3 各票同口径，交阶段收口由 `stage-ci` 评估）；`-race` 白名单是否加入 `./internal/browser/page` 同样由 `stage-ci` 评估。
  - 本地结果：见上，除环境相关的 `TestSandboxLowIntegrityToken` 外全部退出码 0。
  - 影响范围：`internal/browser/core`、`internal/browser/page`、`internal/browser`（E2E 门控新增用例）；本技能未修改 workflow。
