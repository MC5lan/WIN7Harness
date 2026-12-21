---
id: SPEC-060
title: 实现 localStorage/sessionStorage 与 storageState 保存加载及 DPAPI（M5-03..M5-06）
status: done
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
  - `page/storage_state.go`（新增）：`Context` 实现 `StorageStateManager`；Cookie 导入立即、localStorage 对 origin 匹配的已有页直接 JS 写入、无页/无匹配页的 origin 挂起并在新建页面通过 `Page.addScriptToEvaluateOnNewDocument` 在文档脚本执行前写入；导出收集 Cookie 与当前页 origins/localStorage；文件保存/加载走 `localPathDecision`+审计、原子写入、防覆盖、大小上限与 DPAPI 可选。
  - `page/storage_state_dpapi_windows.go`/`_other.go`（新增）：Windows `CryptProtectData/CryptUnprotectData` 封装与密文前缀；非 Windows 加密请求返回 `unsupported_capability`。
  - `page/localpath.go` 扩展 `LocalFileStorageState` 的读写访问与只读/白名单/审计语义。
  - `page/engine.go`：`Context.NewContext` 校验/应用 `StorageState`（Cookie 立即、origins 挂起）并在失败时清理 Context；`NewPage` 应用挂起状态与 M5 仿真（仿真调用由 SPEC-061 实现）。
  - 测试：`core/storage_state_test.go`、`page/storage_page_test.go`、`page/storage_state_test.go`（假传输/临时白名单目录；Windows DPAPI 往返；日志零值泄漏；路径策略/只读/覆盖/审计）。
- 不包含：
  - Cookie 格式与 `CookieStore` 基础实现（SPEC-059）。
  - 仿真字段与权限（SPEC-061/062）。
  - 新工具/配置持久化/自动清理。

## 验收标准

- [x] AC-1：localStorage/sessionStorage 的读取（键排序）、写入、删除、清空在真实页面当前 origin 生效；非法/关闭页面返回结构化错误；未声明能力 fail closed。（`page/storage_page_test.go::TestWebStoragePageCRUDAndErrors` 覆盖 8 个方法、脚本异常 `storage_failed`、取消 `canceled`、关闭 `detached`；`TestWebStorageCapabilityFailClosed` 覆盖缺少 `CapabilityStorage` 零版本行为；真实页面生效由 SPEC-063 CI 真机 E2E 覆盖）
- [x] AC-2：`ExportStorageState` 返回 Cookie + 各 open page origin 的 localStorage（去重排序）；`ImportStorageState` 导入 Cookie 并设置各 origin localStorage，新隔离 Context 设置 `StorageState` 后首个页面在导航前即带登录态；无页导入的状态在首个 `NewPage` 生效。（`TestStorageStateExportImportAndPending` 断言导出 origin/localStorage、无页导出空 origins、隔离 Context 创建期 Cookie 导入带 `browserContextId`、新页 `Page.addScriptToEvaluateOnNewDocument` 初始化脚本内容、匹配 origin load 后移除脚本并清 pending、第二页不重复、运行时有匹配页 JS 直写、无匹配页 origin 挂起至下一新页；真实 109 由 SPEC-063 E2E 验证）
- [x] AC-3：文件保存/加载支持 Playwright JSON（默认）与 Netscape（仅 cookies，origins 非空拒绝）；往返一致；非法 JSON/字段/Netscape 行返回 `storage_state_invalid`；文件读取大小有上限。（`core/storage_state_test.go::TestNormalizeOrigin`、`TestStorageStateNormalizeParseFormat`；`TestStorageStateFileSaveLoadPolicyAndDPAPI` 覆盖明文/Netscape 往返、错误格式、缺失/目录/超 16MiB 文件）
- [x] AC-4：文件保存/加载受白名单、链接逃逸、防覆盖、只读（`read_only`）与 `LocalFileStorageState` 审计约束；拒绝时不产生部分文件；日志/审计/错误消息不含 Cookie/localStorage 值或密文明文。（`TestStorageStateFileSaveLoadPolicyAndDPAPI` 覆盖防覆盖、`../` 逃逸、白名单外、只读保存/加载 `read_only` + denied 审计、日志零值泄漏；`LocalFileStorageState` 审计 action）
- [x] AC-5：Windows 下 `Encrypt=true` 的 DPAPI 保存→加载往返一致，密文不含明文；非 Windows 请求加密返回 `unsupported_capability`；未加密文件按明文格式往返且文档警示敏感。（`TestStorageStateFileSaveLoadPolicyAndDPAPI` 在本机 Windows 实跑 DPAPI 往返、前缀/无明文/明文读密文拒绝/密文读明文拒绝/损坏密文 `storage_failed`；`_other.go` 编译标签与非 Windows 分支断言 unsupported；GUIDE/known-limitations 警示明文敏感）
- [x] AC-6：`gofmt`、双架构构建、定向 `go test` 通过。（本地 `go test ./internal/browser/core ./internal/browser/page ./internal/browser -count=1`、双架构构建通过）

## 技术说明

- 文件保存采用临时文件或 O_EXCL 直接写入并校验 0644/0600（敏感文件 0600）；不覆盖已有文件，失败清理。
- 导出/导入 localStorage 优先对同 origin 页面直接 JS 操作；无匹配页或无页时挂起为每 origin 一条 `Page.addScriptToEvaluateOnNewDocument` 初始化脚本，在导航到该 origin 的文档脚本执行前写入 localStorage，页面 load 事件后移除脚本并清对应 pending；首次真机尝试的 `DOMStorage.clear` 在 about:blank 会话报 `Security origin cannot access local storage`，已按 `a809620` 修复为初始化脚本方案并由 SPEC-063 E2E 验证。
- DPAPI 密文格式 `w7hstate:dpapi:v1:<base64>`；`Encrypt=false` 遇到该前缀或 `Encrypt=true` 遇到明文均返回 `storage_state_invalid`。
- 审计固定字段仅 `action=storage_state`/result/error_code，不包含路径内容以外的敏感值（路径按既有审计约定）。

## 验证方式

```powershell
go test ./internal/browser/core ./internal/browser/page -run 'TestStorage|TestLocalStorage|TestDPAPI' -count=1
go test ./internal/browser/page -count=1
go build ./...
```

## 实现记录

- 日期：2026-12-21
- 状态：**done**
- 代码改动：
  - `internal/browser/core/storage_state.go`（新增）：`NormalizeOrigin`/`NormalizeStorageState`（cookies + origins 去重排序/localStorage 键非空且不重复）、`ParseStorageState`/`FormatStorageState`（Playwright JSON 默认 + Netscape 仅 cookies）、`WebStoragePage`、`StorageStateManager`、`StorageStateFileOptions/Result`。
  - `internal/browser/core/artifacts.go` + `page/localpath.go`：新增 `LocalFileStorageState`（读写双向；只读模式拒绝；复用白名单/链接逃逸/防覆盖/审计）。
  - `internal/browser/page/storage_page.go`（新增）：Page 实现 localStorage/sessionStorage 8 个方法（JS 表达式带 `/*w7h-storage:* */` 标记，键排序、错误包装、能力门禁）。
  - `internal/browser/page/storage_state.go`（新增）：`Context` 实现 `ExportStorageState`（Cookie + 各 open page origin 的 localStorage 去重）与 `ImportStorageState`（Cookie 立即、匹配 origin 的已有页经 JS `localStorage.setItem` 写入；无匹配页/无页 origin 挂起并在 `NewPage` 通过 `Page.addScriptToEvaluateOnNewDocument` 注入初始化脚本，匹配 origin load 后 `Page.removeScriptToEvaluateOnNewDocument` 并清 pending）；`SaveStorageStateFile`（`FormatStorageState` → 可选 DPAPI → 白名单/防覆盖/0600/O_EXCL/防重解析/SHA256/审计）、`LoadStorageStateFile`（白名单/普通文件/16 MiB 上限/DPAPI 前缀校验/解析/审计）。
  - `internal/browser/page/storage_state_dpapi_windows.go`/`_other.go`（新增）：Windows `CryptProtectData/CryptUnprotectData`（`crypt32.dll`，`CRYPTPROTECT_UI_FORBIDDEN`），密文前缀 `w7hstate:dpapi:v1:`；非 Windows 返回不支持。
  - `internal/browser/page/engine.go`：`Context.NewContext` 创建后应用 `ContextOptions.StorageState`（失败清理 Context）；`NewPage` 在可选导航前应用挂起 localStorage。
  - 测试：`core/storage_state_test.go`、`page/storage_page_test.go`、`page/storage_state_test.go`。
- 设计注记：
  - 导入 localStorage 采用按键写入语义（同键覆盖、不清空同 origin 其他已有键）；初始化脚本按 origin 注入并在对应 origin load 后移除，避免后续重复覆盖用户修改。
  - 真机首跑修复（`a809620`）：`DOMStorage.clear` 在 about:blank 会话报 `Security origin cannot access local storage`，已放弃 DOMStorage 方案改用 `Page.addScriptToEvaluateOnNewDocument` + 匹配页直接 JS 写入；`time.LoadLocation` 在 CI 独立二进制中因缺 zoneinfo 失败，`core/emulation.go` 增加空白导入 `time/tzdata`。
- 验证命令与结果（Windows 开发机，实际执行）：
  - `go test ./internal/browser/core ./internal/browser/page -run 'TestStorageState|TestNormalizeOrigin|TestWebStorage' -count=1` → 通过（含本机 Windows DPAPI 往返）
  - `go test ./internal/browser/core ./internal/browser/page ./internal/browser -count=1` → 通过；双架构构建通过
- 未验证项：真实 Chromium 109 的初始化脚本导入与文件导入复用由 SPEC-063 的 CI 真机 E2E 覆盖；已于 CI run `50719940810`（Chromium 109.0.5414.0）验证通过——`TestM5E2EStorageStateReuse` PASS 3.10s（初始化脚本写入 localStorage、跨隔离 Context 导入、明文/DPAPI 文件往返、白名单/防覆盖拒绝）与 ST84 真机通过（staged selftest `PASS=84 FAIL=0 SKIP=1 TOTAL=85`），详见 SPEC-064/`CI-20261221-03`。
