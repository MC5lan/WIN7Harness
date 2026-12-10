---
id: SPEC-014
title: 完成插件功能 Win7 双架构验证
status: ready
priority: P3
depends-on: [SPEC-001, SPEC-002, SPEC-003, SPEC-004, SPEC-005, SPEC-006, SPEC-007, SPEC-008, SPEC-009, SPEC-010, SPEC-011, SPEC-012, SPEC-013]
source:
  - docs/requirements.md#NFR-1
  - docs/requirements.md#NFR-2
  - docs/requirements.md#里程碑与交付物
owner: unassigned
---

# SPEC-014: 完成插件功能 Win7 双架构验证

## 背景

项目底线是 Win7 SP1 真机可跑，不能只靠交叉编译通过。插件功能新增进程管理、文件操作与网络，必须在目标系统验证。

## 范围

- 包含：
  - 在 Win7 SP1 x64 VM 上验证 amd64 与 386（WOW64）。
  - 离线自检、UI 探针、插件安装/启用/禁用/卸载/升级/回滚手工或脚本用例。
  - 证据归档到 `docs/`。
- 不包含：
  - 原生 32 位 Win7（当前项目也未实跑）。
  - 性能基准（除非出现明显回归）。

## 验收标准

- [ ] AC-1：amd64 与 386 产物均能启动，自检无新增 FAIL。
- [ ] AC-2：UI 探针覆盖插件市场页与已安装列表，双架构通过。
- [ ] AC-3：本地 ZIP 安装 → 启用 → 对话调用插件工具 → 禁用 → 卸载，全流程通过。
- [ ] AC-4：升级与回滚各执行一次，版本与工具集正确。
- [ ] AC-5：离线（断网）下市场页不阻塞、错误可见、本地安装可用。
- [ ] AC-6：运行中启停被拒绝，且任务不中断。
- [ ] AC-7：证据文档包含命令、截图/日志摘要、通过数与失败数。
- [ ] AC-8：`go test ./...` 与 `go run ./cmd/evalrun` 全绿。

## 技术说明

- 复用：
  ```powershell
  powershell -File scripts\win7_validation.ps1 -Exe dist\WIN7Harness-amd64.exe ...
  powershell -File scripts\win7_ui_probe.ps1 -Exe dist\WIN7Harness-amd64.exe ...
  ```
- 386 用对应产物与 WebView2 x86 运行时。
- 验证前用 `scripts\fetch_webview2.ps1` 与 `build\build-release.ps1 -Test -WebView2` 构建完整包。
- 证据文件命名：`docs/win7-plugin-validation-<date>.md`，原始报告放 `docs/evidence-<version>/`。

## 依赖与风险

- 依赖：全部实现票据。
- 风险：Win7 VM 环境不可用会阻塞发布；需提前准备快照。
- 风险：插件测试进程在 386 下的兼容性；示例插件优先用 Go 编译对应架构。

## 验证方式

见 AC-1..8；以双架构自检与 UI 探针输出为准，不以“本机 Windows 11 通过”代替。

## 未决问题

- [ ] 是否需要原生 32 位 Win7 VM？当前与项目基线一致，暂不要求。

## 预检记录（2026-12-10）

- 本机为 Windows 11，未安装 Win7 VM；只做了预检，`win7_verified=false`，不把预检当 Win7 通过。
- amd64 / 386 自检均 76 PASS / 0 FAIL / 1 SKIP；amd64 UI 探针 269/269（含插件市场入口/离线空态）。
- 示例插件安装→启用→MCP 调用 `echo:hi` 通过；`go test ./... -p 2` 全绿。
- VM 实测步骤、证据要求与 AC 对照见 [`docs/win7-plugin-validation-20261210.md`](../win7-plugin-validation-20261210.md)。
