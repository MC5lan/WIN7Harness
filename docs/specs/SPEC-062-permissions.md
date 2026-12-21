---
id: SPEC-062
title: 实现权限授予与重置（M5-11）
status: draft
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

- [ ] AC-1：默认（未配置/未调用）不发送任何 `Browser.grantPermissions`/`resetPermissions`，页面默认权限状态保持 prompt/deny。
- [ ] AC-2：`ContextOptions.Permissions` 在隔离 Context 上发送 `Browser.grantPermissions{permissions:[映射后名称], browserContextId:...}`；默认持久 Context 省略 browserContextId；失败时 Context 不残留。
- [ ] AC-3：运行时 `GrantPermissions` 支持可选 origin（校验后作为 `origin` 参数；空则不传），`ResetPermissions` 发送 `Browser.resetPermissions{browserContextId?}` 并清空状态；重复调用幂等语义明确。
- [ ] AC-4：未知权限名/非法 origin 返回 `permission_failed` 且零 CDP 副作用；未声明 `CapabilityEmulation` 引擎返回 `unsupported_capability`；关闭 Context 返回 `detached`；只读模式允许（上下文配置）。
- [ ] AC-5：`gofmt`、双架构构建与定向 `go test` 通过。

## 技术说明

- `Browser.grantPermissions`/`resetPermissions` 在 109 协议清单声明，浏览器级调用通过 SPEC-058 `BrowserCaller`；`origin` 为空表示作用于当前 Context 所有 origin（Chromium 语义），E2E 以 geolocation 验证。
- 权限状态仅保存映射后的名称与 origin 供诊断/文档，不写审计敏感信息。

## 验证方式

```powershell
go test ./internal/browser/core ./internal/browser/page -run 'TestPermission' -count=1
go build ./...
```
