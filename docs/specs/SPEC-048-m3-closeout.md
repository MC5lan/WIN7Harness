---
id: SPEC-048
title: 完成 M3 收尾：能力矩阵、selftest 与文档一致性
status: draft
priority: P2
depends-on: [SPEC-047]
source:
  - docs/browser-core-requirements.md#NFR-4
  - docs/browser-core-requirements.md#NFR-8
  - docs/browser-core-implementation-path.md
  - docs/browser-playwright-core-construction.md
owner: unassigned
---

# SPEC-048: 完成 M3 收尾：能力矩阵、selftest 与文档一致性

## 背景

M3 功能与端到端回归通过后，还需要把实测能力、自检入口、限制说明与用户文档同步。能力矩阵、发布说明和票据状态若停留在 M2，会把规划或未探测方法误报成已支持能力。

## 范围

- 包含：
  - 更新 `cmd/cdp_probe` 的 M3 探测项并重新生成 `docs/cdp-capability-matrix.json/.md`，覆盖上传、下载、PDF、截图所需方法与实际证据。
  - 在 `internal/selftest` 新增至少 2 个浏览器核心 M3 冒烟 case，归入届时 release 计划对应版本的 `cases_v1xx.go`。
  - 更新 `GUIDE.md` 的浏览器章节与 `CHANGELOG.md`，写明 M3 用法、配置、白名单、限制和产物保留口径。
  - 在 `docs/browser-core-decisions.md` 追加 M3 实测结论；在 `docs/known-limitations.md` 记录未支持引擎/未验证项。
  - 更新 `docs/specs/browser-core-index.md`、各 M3 票据勾选项与实现记录；`SPEC-039` 仅标注其 M3 数据源依赖已解除，不替它改完成状态。
  - 完成双架构构建、全量测试与静态检查，并记录实际命令和结果。
- 不包含：
  - 新增业务能力、扩大 M3 范围或改写旧 ADR 原文。
  - 声称 Win7 真机通过；release gate 仍由用户侧按 `SPEC-019` 执行并归档。
  - M4–M7 的 HAR、trace、Runner、Agent 工具或交互式确认。
  - 手动伪造矩阵输出或把“协议声明”写成“实测支持”。

## 验收标准

- [ ] AC-1：`cmd/cdp_probe` 能探测并输出 M3 关键 CDP 方法/事件相关能力；两份矩阵由生成器重新产出，旧证据不被覆盖，新增结论明确区分 supported/declared/不支持及实测条件。
- [ ] AC-2：selftest 新增至少 2 个 `ST..` 浏览器核心 M3 case；有 Chromium 109 时执行通过，无运行时返回 `skip` 并打印原因，不使 `selftest_run` 总数减少或 panic。
- [ ] AC-3：`GUIDE.md` 给出上传、下载等待、PDF、截图的可用示例与限制；`CHANGELOG.md` 汇总 M3 变更；文档中的路径默认值、配置项与代码行为一致。
- [ ] AC-4：`docs/browser-core-decisions.md` 追加 ADR 补充证据，至少记录 Chromium 109 实测结果与选择依据；`known-limitations.md` 明确 M3 新能力的能力声明边界及 Win7 未验证状态。
- [ ] AC-5：M3 票据状态、验收证据与索引覆盖表一致；`SPEC-039` 仍由原票据负责，只解除其 M3 downloads 数据源依赖说明，不越权标 done。
- [ ] AC-6：`go build ./...`、`GOARCH=386 go build ./...`、`go test ./... -count=1 -timeout 15m`、`python scripts/check.py` 与 M3 关键 E2E 通过；结果以本次实际执行输出为准。
- [ ] AC-7：收尾报告明确区分开发机已验证项、无 Chromium 的 skip、未在 GitHub 实跑项与 Win7 真机待验证项，不把发布门禁写成已通过。

## 技术说明

- 当前最新 selftest 版本文件以开工时实际状态为准（M2 收尾已新增到 `cases_v130.go`，下一文件按 release 计划命名，不预先写死）。
- 矩阵只改生成器和重新生成，不手改生成文档；如新增关键方法只能在特定引擎实测，保留引擎与运行条件字段。
- `GUIDE.md` 只描述已交付 API/配置，不宣传 M7 工具；配置说明沿用 `DownloadsDir()` 默认根、追加白名单、上传限制 `0`/空值语义和用户产物不自动清理规则。
- Win7 release gate 与无 Chromium CI 的 skip 规则保持一致，不伪造截图、日志或真机结论。

## 依赖与风险

- 依赖：`SPEC-047` 的 M3 端到端回归通过，且 `SPEC-043..046` 已完成。
- 风险：能力矩阵可能把协议声明误写为实测；必须查看生成器探测结果和运行日志。
- 风险：selftest case 若依赖网络、固定端口或大文件会拖慢或污染环境，应复用本地 fixture、临时目录和唯一端口并在结束时清理。
- 风险：文档与实现漂移，收尾时以代码、配置校验和命令输出重新核对。

## 验证方式

```powershell
go run ./cmd/cdp_probe -base http://127.0.0.1:9222 -out docs -probe=all -url http://127.0.0.1:18080/
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
go test ./... -count=1 -timeout 15m
go test ./internal/browser -run 'TestM3E2E|TestM2' -count=1 -v
python scripts/check.py
```

selftest 另在有/无 Chromium 两种条件下各执行一次，抽查总数增加、通过/skip 原因和退出码；Win7 真机验证不改写为本地通过。

## 未决问题

- 无阻断问题。Win7 SP1 x86/x64 真机执行与报告归档按发布计划由用户侧触发，不属于本票完成条件。