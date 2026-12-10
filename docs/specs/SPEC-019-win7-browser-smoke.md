---
id: SPEC-019
title: 增加 Win7 浏览器冒烟验证入口
status: ready
priority: P2
depends-on: [SPEC-015, SPEC-017]
source:
  - docs/browser-core-requirements.md#FR-0.6
  - docs/browser-core-decisions.md#ADR-006
owner: unassigned
---

# SPEC-019: 增加 Win7 浏览器冒烟验证入口

## 背景

`scripts/win7_validation.ps1` 现在只验产品 exe、selftest、bench，没有浏览器条目。由于开发侧无 Win7 环境（ADR-006），浏览器兼容只能在发布前由用户侧执行，因此脚本必须能独立跑一段浏览器冒烟并产出可归档结论。

## 范围

- 包含：
  - `scripts/win7_validation.ps1` 新增 `-BrowserSmoke` 开关
  - 冒烟内容：`chromium109\chrome.exe --version` 输出解析；以 headless 打开本地 fixture 页并截图；校验截图非空且尺寸 > 0
  - 报告新增字段 `browser_smoke: pass|fail|skip`，附版本号、截图路径、耗时
  - `docs/win7-validation.md` 增加"浏览器冒烟"章节：如何准备 fixture、如何判读、`-AllowNonWin7` 时的语义
- 不包含：跑完整 fixture 套件（那是 dev gate，在 CI/开发机跑）、真机自动化调度

## 验收标准

- [ ] AC-1：不带 `-BrowserSmoke` 时行为与现在完全一致（报告字段不新增或为 `skip`）
- [ ] AC-2：在 Win10/11 上 `-AllowNonWin7 -BrowserSmoke` 得到 `browser_smoke: pass` 且 `smoke_ok: true`
- [ ] AC-3：Chromium 目录缺失时 `browser_smoke: fail`，报告写明缺失路径，且不使整份报告崩溃
- [ ] AC-4：报告 JSON 通过现有 `ConvertTo-Json` 替代路径（脚本避开 cmdlet 的既有约束）生成，字段可被 `Get-Content | ConvertFrom-Json` 读取
- [ ] AC-5：文档章节包含"无 Win7 环境时本开关只能证明脚本可用，不能替代 Win7 证据"的明确说明

## 技术说明

- 沿用脚本既有约束：不依赖 `Get-FileHash` / `ConvertTo-Json`（见 `docs/win7-validation.md` 准备章节）。
- 截图用 `--headless --screenshot=<path> --window-size=1280,800 <url>`，避免引入 CDP 依赖。
- fixture 页默认取 `testdata/browsersite/form.html` 经 `cmd/browsersite` 提供；若未启动测试站则跳过并标 `skip` + 原因。

## 依赖与风险

- 依赖：SPEC-015（exe 与目录约定）、SPEC-017（可打开的 fixture 页）
- 风险：Chromium 109 的 `--screenshot` 参数在 headless 旧模式下行为差异；截图可能为空白但仍非零字节，需要尺寸校验兜底

## 验证方式

```powershell
go build -trimpath -o dist\selftest_run.exe .\cmd\selftest_run
powershell -ExecutionPolicy Bypass -File scripts\win7_validation.ps1 -AllowNonWin7 -BrowserSmoke
# 检查报告
Get-Content win7-validation.json | Select-String -Pattern 'browser_smoke'
```

## 未决问题

- [ ] 冒烟截图是否需要在报告里内联 base64（体积 vs 可追溯）— 建议只存路径
