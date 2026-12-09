---
id: SPEC-012
title: 统一插件错误模型与可观测性
status: ready
priority: P2
depends-on: [SPEC-002]
source:
  - docs/requirements.md#FR-16
  - docs/requirements.md#NFR-7
  - docs/requirements.md#NFR-8
owner: unassigned
---

# SPEC-012: 统一插件错误模型与可观测性

## 背景

插件链路涉及下载、验签、解压、依赖、启动多个阶段。没有统一错误模型时，UI 只能显示“失败”，维护者也无法定位。

## 范围

- 包含：
  - `internal/plugin/errors.go`：阶段枚举、结构化错误、中文文案。
  - 日志字段与脱敏。
  - UI 错误展示与最近错误记录。
- 不包含：
  - 遥测、自动上传、远程日志。

## 验收标准

- [ ] AC-1：错误包含 `stage`（download/verify/extract/install/deps/runtime/config/start）与 `plugin_id`。
- [ ] AC-2：每个阶段有稳定中文文案，UI 可直接展示，不需要前端拼接。
- [ ] AC-3：日志包含阶段、插件 ID、版本、原因；不包含 API Key、私钥、签名原文。
- [ ] AC-4：下载 URL 中的 query token 在日志中脱敏。
- [ ] AC-5：同一插件连续失败时市场页显示最近一次错误与时间。
- [ ] AC-6：不内置遥测，不上传安装列表或错误内容。
- [ ] AC-7：错误可被 `errors.Is/As` 判定阶段，便于测试。
- [ ] AC-8：panic 兜底：插件安装/启动路径的 panic 转为阶段错误，不拖垮主程序。

## 技术说明

- 定义：
  ```go
  type Stage string
  type Error struct {
      Stage Stage
      PluginID string
      Version string
      Op string
      Err error
  }
  func (e *Error) Error() string
  func (e *Error) Unwrap() error
  ```
- UI 只依赖 `Stage` + `Message`；细节放 `Detail`，默认折叠。
- 日志脱敏规则：键名包含 `KEY/TOKEN/SECRET/PASSWORD/SIG` 时替换为 `***`；URL query 中 `token/key/sig` 同理。
- 不在错误里保存完整包内容或大段 stderr；只保留尾部 ≤ 2 KB。

## 依赖与风险

- 依赖：SPEC-002（安装阶段）。
- 风险：错误信息泄露本地路径；路径可展示，但用户主目录可选择性省略。
- 风险：前端文案与后端不一致；文案集中在后端。

## 验证方式

```powershell
go test ./internal/plugin -run "Error|Redact"
go test ./internal/webchat -run "PluginError"
```

## 未决问题

- [ ] 是否需要“导出插件诊断包”？当前不做，复用现有诊断包即可。
