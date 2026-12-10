---
id: SPEC-005
title: 展示插件权限并在安装启用前确认
status: done
priority: P1
depends-on: [SPEC-001, SPEC-002]
source:
  - docs/requirements.md#FR-10
  - docs/requirements.md#NFR-7
  - docs/decisions.md#ADR-006
owner: unassigned
---

# SPEC-005: 展示插件权限并在安装启用前确认

## 背景

插件以当前用户权限执行任意代码，不是沙箱。用户必须在安装和启用前看到权限声明与将执行的命令，才能做出知情决定。

## 范围

- 包含：
  - 权限枚举与中文说明映射。
  - 安装确认数据：名称、版本、作者、公钥指纹、权限、命令、参数、依赖。
  - 启用确认与“以当前用户权限执行”提示。
  - 启动命令日志（脱敏）。
- 不包含：
  - 运行时强制拦截（ADR-006 明确不做）。
  - 权限撤销、按权限禁用工具。

## 验收标准

- [x] AC-1：安装前返回结构化确认数据，包含全部声明权限及中文说明；无权限时显示“未声明额外权限”。
- [x] AC-2：用户取消确认时，不下载、不解压、不写配置（本地安装路径同样适用）。
- [x] AC-3：启用前必须再次确认；确认文案明确“插件以当前用户权限运行，不是沙箱”。
- [x] AC-4：未知权限值在清单解析阶段被拒绝（与 SPEC-001 一致），不会静默忽略。
- [x] AC-5：日志记录插件 ID、版本、启动命令与参数，但不记录环境变量值中形似密钥的内容。
- [x] AC-6：UI 在插件详情中持续展示权限，不只在安装时展示一次。
- [x] AC-7：权限展示文本可被单元测试断言，避免文案回退成空白。
- [x] AC-8：本地 ZIP 与市场安装走同一确认数据结构，行为一致。

## 技术说明

- 权限白名单与文案集中在 `internal/plugin/permissions.go`，避免 UI/后端各写一份。
- 确认数据结构建议：
  ```go
  type InstallPreview struct {
      ID, Name, Version, Author, PubkeyFingerprint string
      Permissions []PermissionInfo // Code, Label, Desc
      Command     string
      Args        []string
      Dependencies []string
  }
  ```
- UI 复用现有确认模态框（`Modal`）或扩展页内联确认；不新增 WebView2 页面。
- 日志脱敏复用 `core` 现有脱敏逻辑；没有则在本票补最小实现（键名含 `KEY/TOKEN/SECRET/PASSWORD`）。

## 依赖与风险

- 依赖：SPEC-001（权限枚举）、SPEC-002（安装流程）。
- 风险：文案与实际能力不符会误导用户；需在评审时逐条核对。
- 风险：权限声明是告知，文档必须避免“安全隔离”表述。

## 验证方式

```powershell
go test ./internal/plugin ./internal/webchat -run "Permission|Preview"
```

手工：安装一个声明 `process.exec,fs.read` 的示例插件，确认对话框与详情页展示一致。

## 未决问题

- [ ] Q2：权限枚举最终清单（是否加 `clipboard`/`ui.notify`）。

## 实现记录（2026-12-09）

- 新增 `internal/plugin/permissions.go`：权限中文说明、摘要、`SandboxWarning`、环境变量脱敏。
- 新增 `internal/plugin/preview.go`：`InstallPreview`、`PreviewArchive`、`PreviewInstalled`；安装与市场共用同一结构。
- 扩展页新增「工具插件」卡片：常驻展示权限摘要、验签状态、指纹、状态；ZIP 路径 → 预览 → 确认安装；启用前 `confirm` 展示权限与“不是沙箱”；卸载确认。
- 启用时记录插件 ID、版本、命令与参数（不记录环境变量值）；`RedactedEnv` 对密钥类键打码。
- 验证：`go test ./internal/plugin ./internal/webchat` 通过；`node verify_ui.js` 77/0；`node scripts/audit_ui.js` 0 致命。
- 说明：ZIP 选择使用路径输入框，未接入系统文件选择器；UI 属于最小可用入口。
