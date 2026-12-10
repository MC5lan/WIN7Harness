---
id: SPEC-011
title: 支持同 ID 升级与一版回滚
status: done
priority: P2
depends-on: [SPEC-003, SPEC-006, SPEC-009]
source:
  - docs/requirements.md#FR-13
  - docs/requirements.md#NFR-9
  - docs/decisions.md#ADR-010
owner: unassigned
---

# SPEC-011: 支持同 ID 升级与一版回滚

## 背景

插件需要修复与迭代，但升级失败不能丢可用版本。首版采用“可升级 + 保留一版回滚”。

## 范围

- 包含：
  - `internal/plugin/lifecycle.go`：升级检查、目录保留、配置 `previous`、回滚。
  - 启用状态在升级/回滚后的处理。
  - `min_app_version` / `api_version` 兼容拦截。
- 不包含：
  - 多版本并存、按项目选版本、自动升级。

## 验收标准

- [x] AC-1：同 ID 新版本 SemVer 更高、公钥不变、签名有效时允许升级。
- [x] AC-2：新版本 SemVer 不高于当前时拒绝，提示“版本未提升”。
- [x] AC-3：作者公钥变化时拒绝自动升级，要求走 SPEC-006 的发布者变更确认。
- [x] AC-4：升级后旧版本目录保留，配置记录 `previous=<old>`。
- [x] AC-5：回滚后当前版本恢复为 `previous`，目录、配置、启用状态一致。
- [x] AC-6：`min_app_version` 高于当前客户端或 `api_version` 不兼容时拒绝升级，旧版本继续可用。
- [x] AC-7：升级或回滚失败时不改变当前可用版本，错误可读。
- [x] AC-8：运行中拒绝升级/回滚（复用 SPEC-004）。
- [x] AC-9：只保留一版；再次升级时删除更旧的版本，磁盘不无限增长。
- [x] AC-10：升级后工具集反映新版本工具，冲突/预算行为与 SPEC-003 一致。

## 技术说明

- 目录结构：`plugins/<id>/<version>/`；配置 `Version` 与 `Previous`。
- 升级顺序：下载/校验新版本 → 停旧进程 → 切换配置 → 启动新版本 → 成功后删除更旧版本。
- 回滚顺序：停当前 → 配置切回 `Previous` → 启动 → 成功后清理失败版本。
- 任一步失败：配置与目录回退到升级前状态。
- 与 SPEC-009 联动：升级前确认所有依赖者范围仍被满足。
- 本票依赖 SPEC-009；2026-12-10 依赖检查落地后解除阻塞并实现。

## 依赖与风险

- 依赖：SPEC-003、SPEC-006、SPEC-009。
- 风险：Windows 文件锁导致旧版本目录删不掉；失败不视为致命，记录待清理。
- 风险：回滚后插件配置/数据格式不兼容；首版只回滚程序与配置，不迁移插件自有数据。

## 验证方式

```powershell
go test ./internal/plugin -run "Upgrade|Rollback"
```

构造 v1→v2→回滚、v2 签名坏、公钥变化、依赖者范围不满足等用例。

## 未决问题

- [ ] Q3：`api_version` 兼容窗口。
- [ ] 回滚是否保留插件数据目录？与 Q5 一并确认。

## 实现记录（2026-12-10）

- 新增 `internal/plugin/upgrade.go`：`UpgradeLocalWithOptions`、`Rollback`、上一版信任信息恢复、旧版本清理。
- 升级检查：SemVer 必须提升、公钥不变/签名有效、`min_app_version`/`api_version`、新版本依赖、依赖者范围。
- 配置 `PluginConfig` 新增 `PreviousVerified` / `PreviousPubkeyFingerprint`；回滚恢复上一版信任状态。
- Webchat：市场更新按钮调用升级；升级完成后 `pluginReloadAfterUpgrade` 重载 MCP/引擎；已安装插件提供“回滚”按钮，运行中拒绝。
- 失败安全：配置保存失败删除新目录；回滚失败不改当前版本；旧目录删除失败只记录，不回滚成功结果。
- 测试：`go test ./internal/plugin -run "Upgrade|Rollback"`、`go test ./internal/webchat -run "PluginMarketUpgrade"`。
- 说明：首版只回滚程序与配置，不迁移插件自有数据；`api_version` 兼容窗口（Q3）仍待定。
