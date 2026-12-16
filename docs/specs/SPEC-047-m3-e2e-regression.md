---
id: SPEC-047
title: 交付 M3 端到端场景与双架构回归验证
status: draft
priority: P1
depends-on: [SPEC-043, SPEC-044, SPEC-045, SPEC-046]
source:
  - docs/browser-core-requirements.md#NFR-4
  - docs/browser-core-requirements.md#NFR-5
  - docs/browser-core-requirements.md#NFR-7
  - docs/browser-core-requirements.md#NFR-8
  - docs/browser-core-implementation-path.md
  - docs/browser-playwright-core-construction.md
owner: unassigned
---

# SPEC-047: 交付 M3 端到端场景与双架构回归验证

## 背景

单个能力通过单测不代表上传、下载、PDF 与截图能在真实 Chromium 109 上共同工作，也不代表既有七个浏览器工具和安全策略没有退化。M3 完成前需要一套可重复的端到端回归网，并把新增用例纳入 CI 的必跑门禁。

## 范围

- 包含：
  - 在 `testdata/browsersite` 复用或补齐上传、流式下载、多页 PDF、长页面截图与敏感日志 fixture。
  - 新增 `internal/browser/m3_e2e_test.go`（名称可按现有测试约定落位），覆盖单/多文件上传、隐藏与 `multiple` input、下载完成与事件、PDF 选项/页数、全页/元素截图及 DPR。
  - 覆盖白名单越界、只读拒绝、审计字段、用户产物不自动清理，以及缺少 Chromium 时整包 skip 且打印原因。
  - 运行现有 `internal/browser` 回归、七个 `browser_*` 工具回归与 amd64/386 构建。
  - 将新增 M3 关键用例加入 `.github/workflows/ci.yml` 的 `e2e-browser` required 列表；关键用例 skip 仍判红。
- 不包含：
  - 生产能力修复之外的新功能；验收发现缺陷时回到对应 SPEC-042..046 修复并记录。
  - M4–M7 测试场景、Win7 真机执行或发布门禁。
  - 新的模型工具或对外 CLI。
  - 重新定义 `SPEC-028` 的 P95/flake 目标；本票不替代其延后重测。

## 验收标准

- [ ] AC-1：本地 Chromium 109 E2E 完成单文件、多文件、隐藏 input 与不满足 `multiple` 的错误路径；成功时页面能读取正确文件名与内容，拒绝时不产生部分上传。
- [ ] AC-2：流式大文件下载产生多个进度事件；等待完成后返回绝对路径、实际大小和 SHA256，并与独立读取结果一致；超时/临时文件不得误报完成。
- [ ] AC-3：PDF E2E 生成有效 `%PDF-` 文件，页数、页码范围与纸张尺寸符合 fixture；页眉页脚/背景选项有可重复断言。
- [ ] AC-4：全页 PNG/JPEG 高度等于 `scrollHeight × DPR`；元素 clip 与 scale 尺寸正确；格式、质量、DPR 校验在真实浏览器中通过。
- [ ] AC-5：上传/下载/PDF/截图的白名单拒绝、只读拒绝与审计字段均有 E2E 或协议级断言；用户产物在失败产物清理后仍存在。
- [ ] AC-6：现有 `go test ./internal/tools -run TestBrowser -count=1` 的七个工具回归全部通过；`SPEC-039` 依赖的下载记录可被读取，未替 `SPEC-039` 勾选完成。
- [ ] AC-7：`go test ./... -count=1 -timeout 15m`、相关 `-race` 回归、`go build ./...` 与 `GOARCH=386 go build ./...` 全部通过。
- [ ] AC-8：CI `e2e-browser` 纳入全部 M3 关键用例并保留“任意 skip 判红”；本地按 workflow 同款命令验证 required 用例出现通过事件。无 Chromium 环境可按约定 skip，但 CI 目标 job 不得因此通过。

## 技术说明

- 本地 fixture 现有上传/下载/PDF 页面由 M0 建立，本票优先复用；仅在当前断言不足时补充确定尺寸、分页或事件延迟，避免依赖外网和睡眠时长。
- 真实尺寸使用固定 viewport/DPR 与可整除的 fixture 高度；下载使用本地流式响应制造多事件，不提交大二进制测试文件。
- CI 记录与本地验证必须区分；未在 GitHub 实际运行时只报告本地同款命令结果。
- Win7 x86/x64 真机验证仍由 `SPEC-019` release gate 负责，本票仅证明开发机 Chromium 109 与双架构构建。

## 依赖与风险

- 依赖：`SPEC-043` 上传、`SPEC-044` 下载、`SPEC-045` PDF、`SPEC-046` 截图均完成实现与单测。
- 风险：PDF 页眉页脚可能因字体环境不同产生稳定文本差异，断言应选用 fixture 可识别标记而不是整文件哈希。
- 风险：截图取整与滚动条宽度会引入 1px 差异，fixture 应固定视口、禁用动画并使用匹配 DPR 的整数尺寸。
- 风险：下载完成事件偶发先后变化或临时文件滞后，测试不能靠固定 sleep，需用确定性等待与超时断言。
- 风险：CI 时长增长；M3 用例集中在 Chromium 109 job，避免在无浏览器 job 误跑或把 skip 当成功。

## 验证方式

```powershell
go test ./internal/browser/... ./internal/tools -count=1 -timeout 15m
go test ./internal/browser -run 'TestM3E2E' -race -count=1 -v
go test ./internal/browser/page -run 'TestFixtures' -count=1
go test ./internal/tools -run TestBrowser -count=1
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
```

另按 `.github/workflows/ci.yml` 的 `e2e-browser` 同款测试正则与 required 清单复核 JSON 事件；无 Chromium 环境检查整包 skip 原因。

## 未决问题

- 无阻断问题。Win7 真机结果不在本票验收范围内。