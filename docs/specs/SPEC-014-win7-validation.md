---
id: SPEC-014
title: 完成插件功能 Win7 双架构验证
status: done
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
  - 原生 32 位 Win7（已明确跳过，不在项目验证基线内）。
  - 性能基准（除非出现明显回归）。

## 验收标准

- [x] AC-1：amd64 与 386 产物均能启动，自检无新增 FAIL。
- [x] AC-2：UI 探针覆盖插件市场页与已安装列表，双架构通过。
- [x] AC-3：本地 ZIP 安装 → 启用 → 对话调用插件工具 → 禁用 → 卸载，全流程通过。
- [x] AC-4：升级与回滚各执行一次，版本与工具集正确。
- [x] AC-5：离线（断网）下市场页不阻塞、错误可见、本地安装可用。
- [x] AC-6：运行中启停被拒绝，且任务不中断。
- [x] AC-7：证据文档包含命令、截图/日志摘要、通过数与失败数。
- [x] AC-8：`go test ./...` 与 `go run ./cmd/evalrun` 全绿。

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

- [x] 是否需要原生 32 位 Win7 VM？已确认跳过；386 产物在 Win7 x64 的 WOW64 验证。

## Win7 VM 实测记录（2026-12-10）

- 环境：VirtualBox `win7agent`，Windows 7 Ultimate SP1 x64（6.1.7601），4 GB；VirtualBox 7.0.20。
- amd64 / 386 自检均 **75 PASS / 0 FAIL / 2 SKIP**（ST16 模型未启用、ST40 无 Git）；无新增 FAIL。
- amd64 / 386 UI 探针均 **269/269**，failures=0，errors=0；含 `plugin-market-entry` / `plugin-market-offline-empty`。
- 示例插件生命周期在双架构上 **PASS**：安装 → 启用 → `mcp_plugin_example-echo_echo` 返回 `echo:hi` → 升级 → `echo:hi` → 回滚 → `echo:hi` → 禁用 → 卸载。
- 真实模型对话双架构 **PASS**：DeepSeek `deepseek-chat` 通过 `tool_calls` 调用同一插件工具并拿到 `echo:hi`。
- 物理断网（`ping` 100% 丢包）下 UI 探针仍 269/269，本地 ZIP 全生命周期仍 PASS；断网错误横幅用例 270/270 并已截图。
- `internal/plugin` 测试 35 PASS / 0 FAIL（双架构）；`internal/webchat` 插件测试 8 PASS / 0 FAIL / 1 SKIP（双架构）。
- `evalrun` 双架构 37 PASS / 0 FAIL / 7 SKIP（base 37/37，模型用例按设计跳过）。
- `win7_verified=true`；完整证据、命令、限制与 AC 对照见 [`docs/win7-plugin-validation-20261210.md`](../win7-plugin-validation-20261210.md) 和 [`docs/evidence-v3.7.0-plugin-win7/`](../evidence-v3.7.0-plugin-win7/README.md)。
