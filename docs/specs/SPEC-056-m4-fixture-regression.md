---
id: SPEC-056
title: 交付 fixture 增量与 M4 端到端回归套件
status: draft
priority: P1
depends-on: [SPEC-051, SPEC-052, SPEC-053, SPEC-054, SPEC-055]
source:
  - docs/browser-playwright-core-construction.md#M4-13
  - docs/browser-core-m4-plan.md
  - docs/browser-core-requirements.md#NFR-6
owner: unassigned
---

# SPEC-056: 交付 fixture 增量与 M4 端到端回归套件

## 背景

M4 的 dev gate 是"HAR 校验 + Mock + 401"（需求 §8），需要 fixture 站提供可 Mock 的 JSON 端点与可断言脱敏的敏感字段端点。访谈 ⑧ 已定增量范围：`api.html` + `/api/*`、`secure.html` + `/secure`；401 与 SW 复用既有 fixture，不重建。

## 范围

- 包含：
  - `cmd/browsersite`：新增 `api.html` + `/api/*` JSON 端点（供路由/Mock/fulfill/HAR body 断言）、`secure.html` + `/secure` 端点（页面 fetch 携带 `Authorization` 头，服务端响应含 `Set-Cookie` 与 token/secret 字段，供脱敏端到端断言）；`main_test.go` 同步覆盖。
  - `internal/browser/m4_e2e_test.go`：九组用例（见验收标准），无 Chromium 整包 `t.Skip` 并打印原因（沿用既有模式）。
- 不包含：
  - 重建 auth/sw/longpoll/slow（已存在，SPEC-017）。
  - 大响应体/重定向链/慢速链路等额外 fixture（超出 M4-13 验收所需，访谈 ⑧ 已裁剪）。
  - CI workflow 修改（stage-ci 统一评估，沿用 M2/M3 口径）。

## 验收标准

- [ ] AC-1：`api.html` 与 `/api/*`、`secure.html` 与 `/secure` 可在 fixture 站启动后被自动化打开与请求，`main_test.go` 断言路由与响应形态。
- [ ] AC-2：HAR 全链路：start → 浏览 api/secure/oopif → stop → 导出 → 自研校验器通过，timings/frameId 齐全。
- [ ] AC-3：HAR 脱敏：`/secure` 场景的 `Authorization`/`Cookie`/`Set-Cookie`/token 字段在导出 HAR 中零明文（NFR-6 端到端证据）。
- [ ] AC-4：大响应体截断并带 `_w7hTruncated`。
- [ ] AC-5：Mock/改写：`/api/*` fulfill 自定义 status/headers/body/delay；改写 URL/method/headers/postData；未匹配放行。
- [ ] AC-6：401：正确凭据登录成功；错误凭据 3 次后 `#need-auth`。
- [ ] AC-7：SW：bypass 后绕过；unregister 后注册清空。离线/限速：offline 失败可观察、slow-3G 耗时落区间、恢复 neutral 正常。
- [ ] AC-8：只读组：SPEC-049 决策表全部 deny 项返回 `read_only` + 审计；被动项（采集、allow/block、HAR 导出）不受影响。
- [ ] AC-9：隔离：context 级规则对多 page/新 page/OOPIF 全生效；HAR 按 page 不串号。
- [ ] AC-10：`go test ./internal/browser -run 'TestM4' -race -count=20` 零失败；无 Chromium 环境 skip 而非 fail。该 `-count=20` 只证明 M4 新用例稳定，不替代 NFR-2 全量 flake 基线。

## 技术说明

- 跨域用例须起双监听（`-addr 127.0.0.1:18080 -alt 127.0.0.1:18081`），且 Chromium 加 `--site-per-process`。
- SW 用例独立 context/page 并在结束后 unregister 清理。
- 新增测试与 fixture 均为独立文件，删除即回滚。

## 依赖与风险

- 依赖：SPEC-051..055 全部能力就位。
- 风险：SW/限速用例对时序敏感——等待状态稳定后再断言，flake 即视为未达标（AC-10 的 20 轮）。
- 风险：`Fetch` 与 `Network` 并存的时序问题在此票暴露——按 m4-plan §7 约定回 SPEC-051/052 修，不在本票打补丁。

## 验证方式

```powershell
go test ./cmd/browsersite -count=1
go test ./internal/browser -run 'TestM4' -race -count=20
go test ./... -count=1 -timeout 15m
```

## 未决问题

- 无阻断问题。若 20 轮压测暴露既有偶发失败，按失败归属票回修，不放宽轮数。
