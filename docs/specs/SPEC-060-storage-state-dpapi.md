---
id: SPEC-060
title: 实现 localStorage/sessionStorage 与 storageState 保存加载及 DPAPI（M5-03..M5-06）
status: draft
priority: P1
depends-on: [SPEC-058, SPEC-059]
source:
  - docs/browser-core-m5-plan.md
  - docs/browser-core-requirements.md#FR-5.1
  - docs/browser-playwright-core-construction.md#M5-03..M5-06
owner: unassigned
---

# SPEC-060: 实现 localStorage/sessionStorage 与 storageState 保存加载及 DPAPI（M5-03..M5-06）

## 背景

登录态除 Cookie 外常含 localStorage；业务上下文应使用临时隔离 Context 导入 `storageState` 实现一次登录多 Context 复用。敏感文件由调用方显式保存/加载，可选 DPAPI 加密，并复用既有白名单/只读/审计。

## 范围

- 包含：
  - `core/storage_state.go`（新增）：`StorageState` 校验/格式化（Playwright JSON + Netscape cookies）、`StorageStateManager`（`ExportStorageState/ImportStorageState/SaveStorageStateFile/LoadStorageStateFile`）与 `WebStoragePage`（localStorage/sessionStorage 读写删清）可选接口、`StorageStateFileOptions/Result`；`LocalFileStorageState` 本地动作常量。
  - `page/storage_page.go`（新增）：`Page` 实现 `WebStoragePage`（当前顶层 origin 的 JS localStorage/sessionStorage 操作，能力门禁/错误包装/键排序）。
  - `page/storage_state.go`（新增）：`Context` 实现 `StorageStateManager`；Cookie 导入立即、localStorage 已有页经 JS/DOMStorage 写入、无页时挂起至首个 `NewPage` 导航前；导出收集 Cookie 与当前页 origins/localStorage；文件保存/加载走 `localPathDecision`+审计、原子写入、防覆盖、大小上限与 DPAPI 可选。
  - `page/storage_state_dpapi_windows.go`/`_other.go`（新增）：Windows `CryptProtectData/CryptUnprotectData` 封装与密文前缀；非 Windows 加密请求返回 `unsupported_capability`。
  - `page/localpath.go` 扩展 `LocalFileStorageState` 的读写访问与只读/白名单/审计语义。
  - `page/engine.go`：`Context.NewContext` 校验/应用 `StorageState`（Cookie 立即、origins 挂起）并在失败时清理 Context；`NewPage` 应用挂起状态与 M5 仿真（仿真调用由 SPEC-061 实现）。
  - 测试：`core/storage_state_test.go`、`page/storage_page_test.go`、`page/storage_state_test.go`（假传输/临时白名单目录；Windows DPAPI 往返；日志零值泄漏；路径策略/只读/覆盖/审计）。
- 不包含：
  - Cookie 格式与 `CookieStore` 基础实现（SPEC-059）。
  - 仿真字段与权限（SPEC-061/062）。
  - 新工具/配置持久化/自动清理。

## 验收标准

- [ ] AC-1：localStorage/sessionStorage 的读取（键排序）、写入、删除、清空在真实页面当前 origin 生效；非法/关闭页面返回结构化错误；未声明能力 fail closed。
- [ ] AC-2：`ExportStorageState` 返回 Cookie + 各 open page origin 的 localStorage（去重排序）；`ImportStorageState` 导入 Cookie 并设置各 origin localStorage，新隔离 Context 设置 `StorageState` 后首个页面在导航前即带登录态；无页导入的状态在首个 `NewPage` 生效。
- [ ] AC-3：文件保存/加载支持 Playwright JSON（默认）与 Netscape（仅 cookies，origins 非空拒绝）；往返一致；非法 JSON/字段/Netscape 行返回 `storage_state_invalid`；文件读取大小有上限。
- [ ] AC-4：文件保存/加载受白名单、链接逃逸、防覆盖、只读（`read_only`）与 `LocalFileStorageState` 审计约束；拒绝时不产生部分文件；日志/审计/错误消息不含 Cookie/localStorage 值或密文明文。
- [ ] AC-5：Windows 下 `Encrypt=true` 的 DPAPI 保存→加载往返一致，密文不含明文；非 Windows 请求加密返回 `unsupported_capability`；未加密文件按明文格式往返且文档警示敏感。
- [ ] AC-6：`gofmt`、双架构构建、定向 `go test` 通过。

## 技术说明

- 文件保存采用临时文件或 O_EXCL 直接写入并校验 0644/0600（敏感文件 0600）；不覆盖已有文件，失败清理。
- 导出/导入 localStorage 优先对同 origin 页面直接 JS 操作；跨 origin 或无页挂起场景用 `DOMStorage.enable` + `DOMStorage.setDOMStorageItem`（storageId `{securityOrigin, isLocalStorage:true}`）；真实 109 行为由 SPEC-063 E2E 验证。
- DPAPI 密文格式 `w7hstate:dpapi:v1:<base64>`；`Encrypt=false` 遇到该前缀或 `Encrypt=true` 遇到明文均返回 `storage_state_invalid`。
- 审计固定字段仅 `action=storage_state`/result/error_code，不包含路径内容以外的敏感值（路径按既有审计约定）。

## 验证方式

```powershell
go test ./internal/browser/core ./internal/browser/page -run 'TestStorage|TestLocalStorage|TestDPAPI' -count=1
go test ./internal/browser/page -count=1
go build ./...
```
