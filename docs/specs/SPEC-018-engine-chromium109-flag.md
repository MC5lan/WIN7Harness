---
id: SPEC-018
title: 支持 engine=chromium109 的配置与路径解析
status: ready
priority: P1
depends-on: [SPEC-015]
source:
  - docs/browser-core-requirements.md#FR-0.8
  - docs/browser-core-decisions.md#ADR-005
owner: unassigned
---

# SPEC-018: 支持 engine=chromium109 的配置与路径解析

## 背景

`BrowserConfig.Engine` 现只接受 `auto|webview2|chrome|edge|cdp_url`（`internal/core/config_types.go`，白名单在 `internal/core/config_validate.go:307`）。需要在不新增开关字段的前提下灰度新引擎，并保证未就绪时给出可读错误。

## 范围

- 包含：
  - `internal/core/config_types.go`：`Engine` 注释增加 `chromium109`
  - `internal/core/config_validate.go`：白名单增加 `chromium109`
  - `internal/browser/manager_windows.go`：`pickEngine` 与 `resolveBrowserExe` 增加 `chromium109` 分支（外部路径 > 内置）
  - `internal/browser/manager_other.go`：非 Windows 返回 `ErrUnsupportedPlatform`
  - 新错误值：`ErrChromium109NotFound`、`ErrEngineNotReady`
  - `Status.EngineDetected` 能显示解析到的 109 路径
- 不包含：真正用 109 驱动 CDP（M1 由 `core` + `cdp` 包接管；本票只保证配置可选中且行为可预期）

## 验收标准

- [ ] AC-1：`browser.engine=chromium109` 通过配置校验；`chromium108` 被拒绝且错误信息列出合法取值
- [ ] AC-2：未安装 109 时 `browser_open` 返回错误文本包含期望路径与获取命令（`scripts\fetch_chromium109.ps1`），不 panic、不启动其它浏览器
- [ ] AC-3：`BrowserConfig.ExecutablePath` 指定时优先于内置路径（单测覆盖三种组合：仅内置、仅外部、两者都有）
- [ ] AC-4：非 Windows 平台用法返回 `ErrUnsupportedPlatform`（与现有 `manager_other.go` 行为一致）
- [ ] AC-5：`engine=auto` 的现有探测顺序不变（回归：`internal/browser` 现有测试全通过）
- [ ] AC-6：配置校验单测新增 3 例（`chromium109` 合法、`chromium108` 非法、空值默认 `auto`）

## 技术说明

- 回滚开关就是配置本身：改回 `webview2` 即回滚，不需要代码回退（ADR-005）。
- 路径解析逻辑放 `internal/browser/chromium/resolve.go`（SPEC-015），`manager_windows.go` 只调用它，避免两处各写一份优先级。
- 错误信息里必须含绝对路径，方便 Win7 现场排查。

## 依赖与风险

- 依赖：SPEC-015（需要内置目录约定与 resolve 实现）
- 风险：`pickEngine` 现有分支与 `startHeadlessBrowser` 参数拼装耦合，改动可能影响 chrome/edge 路径；用回归测试兜住

## 验证方式

```powershell
go test ./internal/core/... ./internal/browser/... -count=1
# 手工：config.json 设 engine=chromium109 后
# browser_open 返回 ErrChromium109NotFound（未 fetch 时）
```

## 未决问题

- [ ] `ErrEngineNotReady` 与 `ErrChromium109NotFound` 是否合并为一个错误码 — 建议分开，前者表示"已安装但驱动未接"
