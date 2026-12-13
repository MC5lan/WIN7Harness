---
id: SPEC-040
title: 交付 M2 回归套件与并行稳定性验证
status: draft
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
  - 新生产代码（本票只写测试与 fixture；发现缺陷回到对应票据修）

## 验收标准

- [ ] AC-1：`context.html` 可写读 cookie 与 localStorage，并能回显"当前可见值"，供两个 Context 对比
- [ ] AC-2：两个 Context 各写 cookie/localStorage/cache 后互不可见（四项隔离：Cookie、cache、localStorage、默认权限）
- [ ] AC-3：`oopif.html` 的 `#cross-frame` 内填表 + 提交成功；事件 `TargetID/PageID/FrameID` 正确
- [ ] AC-4：`#shadow-open-btn` 可点且状态文案更新；`#shadow-closed-btn` 可点且 `__shadowClosedClicks` 为 1
- [ ] AC-5：刷新后旧句柄返回 `detached`，重新定位成功且只点一次
- [ ] AC-6：强制关闭 auto-attach 时，跨域 frame 返回 `unsupported_capability`，不重试、不回退主文档
- [ ] AC-7：2 Context + 4 Page 并行操作，事件不串号（每个动作的事件归属可与发起方对应）
- [ ] AC-8：跨域用例起双监听（`-addr 127.0.0.1:18080 -alt 127.0.0.1:18081`），否则用例自检失败并提示
- [ ] AC-9：`go test ./internal/browser -run 'TestM2' -race -count=20` 零失败；无 Chromium 环境整包 skip 并打印原因
- [ ] AC-10：记录开发机在 2 Context + 4 Page 下的峰值内存；**不声称 Win7 4GB 达标**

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

- [ ] 并行用例是否进 CI required——影响：CI 时长；建议进，超时阈值单独放宽
