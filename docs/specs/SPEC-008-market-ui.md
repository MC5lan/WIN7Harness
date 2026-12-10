---
id: SPEC-008
title: 提供市场浏览搜索与一键安装更新
status: blocked
priority: P2
depends-on: [SPEC-002, SPEC-007]
source:
  - docs/requirements.md#FR-5
  - docs/requirements.md#FR-6
  - docs/requirements.md#FR-16
  - docs/requirements.md#NFR-5
owner: unassigned
---

# SPEC-008: 提供市场浏览搜索与一键安装更新

## 背景

用户需要在客户端内发现插件、查看权限、安装和更新，而不是手动找 ZIP。

## 范围

- 包含：
  - `internal/webchat/pages.go`：`pluginMarket()`、`installPlugin(id)`、`checkPluginUpdates()`。
  - `internal/webchat/web/app.js`：扩展页「插件市场」区域。
  - 下载到临时文件、校验、调用 SPEC-002 安装、进度与错误展示。
- 不包含：
  - 依赖自动安装（SPEC-009）、升级/回滚（SPEC-011）、索引签名（Q1）。

## 验收标准

- [ ] AC-1：市场页展示名称、描述、版本、作者、权限摘要、依赖、安装状态。
- [ ] AC-2：搜索按 ID/名称/描述过滤，空结果有提示。
- [ ] AC-3：点击安装先展示 SPEC-005 确认数据，确认后才下载。
- [ ] AC-4：下载中断、哈希/签名失败时不改变已安装版本，错误可见。
- [ ] AC-5：已安装插件有新版本时显示“更新”，点击走升级流程（SPEC-011）。
- [ ] AC-6：索引不可达时显示错误与“重试”，不阻塞对话与设置其他页。
- [ ] AC-7：市场页首次加载不阻塞主窗口；索引请求异步，超时 ≤10s。
- [ ] AC-8：不做后台静默更新；只有用户点击时联网。
- [ ] AC-9：安装中禁用重复点击，操作完成刷新市场与已安装列表。
- [ ] AC-10：UI 探针覆盖市场页入口与主要绑定，不因缺少索引而失败。

## 技术说明

- 复用现有 `w.Bind` 绑定方式与 `dispatch` 事件。
- 下载临时文件放 `plugins/.tmp/`，完成后交给 SPEC-002；失败删除。
- 市场页是扩展页的一部分，不新增 WebView2 页面或导航项。
- 列表数据由后端一次性返回，前端本地过滤；不依赖服务端搜索。
- 更新检查返回 `[]UpdateInfo{ID, Current, Latest, Compatible}`，与 SPEC-011 共用。

## 依赖与风险

- 依赖：SPEC-002、SPEC-007。
- 风险：索引/网络慢导致 UI 等待；必须异步并显示加载态。
- 风险：UI 探针在离线环境运行；用空索引/缓存测试。

## 验证方式

```powershell
go test ./internal/webchat -run "PluginMarket|InstallPlugin"
powershell -ExecutionPolicy Bypass -File scripts\webui_probe.ps1 ...
```

手工：离线启动 → 市场页显示缓存/错误 → 本地导入安装 → 启用后对话可见工具。

## 未决问题

- [x] Q1：索引签名强制（ADR-013），安装前按验签后的条目执行。
- [ ] Q6：是否需要 CLI 安装入口（首版不做）。
