---
id: SPEC-062
title: 实现权限授予与重置（M5-11）
status: done
priority: P1
depends-on: [SPEC-058, SPEC-061]
source:
  - docs/browser-core-m5-plan.md
  - docs/browser-core-requirements.md#FR-5.2
  - docs/browser-playwright-core-construction.md#M5-11
owner: unassigned
---

# SPEC-062: 实现权限授予与重置（M5-11）

## 背景

需求要求权限默认拒绝、显式授予才生效（M5-11）：支持 geolocation、notifications、clipboard。ContextOptions.Permissions 在创建时授予；运行时通过 `PermissionManager` 授予/重置，作用于当前 Context。

## 范围

- 包含：
  - `core/permissions.go`（新增）：`PermissionManager` 可选 Context 接口（`GrantPermissions(ctx, permissions, origin)` / `ResetPermissions(ctx)`）与权限名列表常量/合法名说明（映射在 page 实现或 core 导出）。
  - `page/permissions.go`（新增）：Context 实现 `PermissionManager`，基于 browser-level `Browser.grantPermissions`/`Browser.resetPermissions` + `browserContextId`；名称映射 `geolocation→geolocation`、`notifications→notifications`、`clipboard-read→clipboardReadWrite`、`clipboard-write→clipboardSanitizedWrite`；origin 可选并校验（scheme+host，规范化）；未知权限/非法 origin 返回 `permission_failed` 且零 CDP 调用；CDP 失败返回 `permission_failed`。
  - `page/engine.go`：Context 创建时对非空 `Permissions` 自动授予（在 Context 注册/返回前完成，失败清理 Context）；内容为空不发任何 CDP（默认拒绝零副作用）。
  - 测试：`page/permissions_test.go`（假 BrowserCaller 断言参数/无调用/错误/能力门禁/只读允许/关闭 detached）。
- 不包含：
  - `Browser.setPermission` 逐权限三元组（denied/prompt 设置）；只做 grant/reset。
  - 全量 CDP PermissionType 枚举；仅 4 个映射名。
  - 浏览器 UI 权限弹窗交互。

## 验收标准

- [x] AC-1：默认（未配置/未调用）不发送任何 `Browser.grantPermissions`/`resetPermissions`，页面默认权限状态保持 prompt/deny。（`TestPermissionsGrantResetDefaultAndIsolated` 仅显式调用才发 CDP；`TestPermissionsErrorsCapabilityAndReadOnly` 非法参数零调用；M2 既有默认 prompt 断言回归通过；M5 E2E 独立 Context 默认 prompt）
- [x] AC-2：`ContextOptions.Permissions` 在隔离 Context 上发送 `Browser.grantPermissions{permissions:[映射后名称], browserContextId:...}`；默认持久 Context 省略 browserContextId；失败时 Context 不残留。（`TestPermissionsGrantResetDefaultAndIsolated` 断言隔离 `ctx-1` 与默认省略；`TestPermissionsErrorsCapabilityAndReadOnly` 注入 `grantPermissions` 失败断言返回 `permission_failed` 且 `Contexts()==0`）
- [x] AC-3：运行时 `GrantPermissions` 支持可选 origin（校验后作为 `origin` 参数；空则不传），`ResetPermissions` 发送 `Browser.resetPermissions{browserContextId?}` 并清空状态；重复调用幂等语义明确。（`TestPermissionsGrantResetDefaultAndIsolated` 断言 origin 规范化 `https://example.test`、browserContextId、reset 参数；`TestPermissionCDPNames`/`TestNormalizePermissionOrigin` 表驱动；重复调用为再次授予/重置并下发对应 CDP）
- [x] AC-4：未知权限名/非法 origin 返回 `permission_failed` 且零 CDP 副作用；未声明 `CapabilityEmulation` 引擎返回 `unsupported_capability`；关闭 Context 返回 `detached`；只读模式允许（上下文配置）。（`TestPermissionsErrorsCapabilityAndReadOnly` 全部覆盖，含取消 `canceled`、CDP 错误 `permission_failed` 保留 cause、ContextOptions 非法权限创建前拒绝）
- [x] AC-5：`gofmt`、双架构构建与定向 `go test` 通过。（本地 `go test ./internal/browser/core ./internal/browser/page -run TestPermission -count=1` 与双架构构建通过）

## 技术说明

- `Browser.grantPermissions`/`resetPermissions` 在 109 协议清单声明，浏览器级调用通过 SPEC-058 `BrowserCaller`；`origin` 为空表示作用于当前 Context 所有 origin（Chromium 语义），E2E 以 geolocation 验证。
- 权限状态仅保存映射后的名称与 origin 供诊断/文档，不写审计敏感信息。

## 验证方式

```powershell
go test ./internal/browser/core ./internal/browser/page -run 'TestPermission' -count=1
go build ./...
```

## 实现记录

- 日期：2026-12-21
- 状态：**done**
- 代码改动：
  - `internal/browser/core/permissions.go`（新增）：`PermissionManager`、4 个 Permission 常量、`PermissionCDPNames`（`geolocation→geolocation`、`notifications→notifications`、`clipboard-read→clipboardReadWrite`、`clipboard-write→clipboardSanitizedWrite`，去重保序）、`NormalizePermissionOrigin`（复用 `NormalizeOrigin`）。
  - `internal/browser/page/permissions.go`（新增）：`Context` 实现 `GrantPermissions`/`ResetPermissions`（browser-level `Browser.grantPermissions`/`Browser.resetPermissions` + `browserContextId`，origin 可空）、`initPermissions`（Context 创建时按 `ContextOptions.Permissions` 授予，失败清理 Context）、`validatePermissionOptions`（创建前校验）。
  - `internal/browser/page/engine.go`：`NewContext` 默认/隔离路径在存储态初始化后调用 `initPermissions`；`validateM5ContextOptions` 接入权限参数校验。
  - 测试：`core/permissions_test.go`、`page/permissions_test.go`。
- 设计注记：空权限列表 `GrantPermissions` 返回 `permission_failed`（重置需调用 ResetPermissions）；ContextOptions 非法权限在创建前拒绝且零 Context；权限配置 API 在只读模式允许，默认拒绝语义由不调用 CDP 保证。
- 验证命令与结果（Windows 开发机，实际执行）：
  - `go test ./internal/browser/core ./internal/browser/page -run 'TestPermission' -count=1` → 通过
  - `go test ./internal/browser/core ./internal/browser/page ./internal/browser -count=1` → 通过；双架构构建通过
- 未验证项：真实 Chromium 109 的 `navigator.permissions` granted/prompt 与 geolocation 坐标由 SPEC-063 CI 真机 E2E 覆盖；已于 CI run `50719940810`（Chromium 109.0.5414.0）验证通过——`TestM5E2EDeviceAndLocaleEmulation` PASS 2.86s（geolocation granted、坐标 31.2304/121.4737 与运行时更新 40.7128/-74.006、`ResetPermissions` 后 prompt）与 `TestM5E2EDevicePresetsAndIsolation` PASS 2.93s（权限不跨 Context 泄漏），详见 SPEC-064/`CI-20261221-03`。
