# Windows 7 SP1 统一验证（2026-12-04）

范围：P0 评测、P1 状态机/恢复、P2 命令守卫、P3 安装包/UI 重构在真实 Win7 SP1 VM 上的回归。

## 环境

- OS：Windows 7 Ultimate SP1 x64（6.1.7601，AMD64）
- 虚拟机：VirtualBox 7.0.20，Guest Additions 7.0.20
- 构建：Go 1.20.14，`main` + 本次 UI 探针修复
- 网络：离线自检；未配置模型 Key

## 结果

| 项 | 结果 |
| :--- | :--- |
| amd64 自检 | **75 PASS / 0 FAIL / 2 SKIP / 77** |
| 386（WOW64）自检 | **75 PASS / 0 FAIL / 2 SKIP / 77** |
| amd64 WebView2 UI 探针 | **123 checks / 0 failures / ok=true** |
| 386（WOW64）WebView2 UI 探针 | **123 checks / 0 failures / ok=true** |
| Win7 SP1 判定 | `win7_verified=true` |

跳过项：

- ST16 模型连通性：本次离线运行，未配置模型。
- ST40 Git 提交/回滚：VM 未安装 Git。

构建哈希：

- `WIN7Harness-amd64.exe`：`6db699680d0bec00dbaafc3431850c4d43642ef61572aa316112b9fd56179a89`
- `WIN7Harness-386.exe`：`93760370ce7c81aeae464af11ebac24a659791d0f04119f28a50406b9b8f625b`

## 发现并修复

1. **UI 工具卡崩溃**：`toolCard()` 把 `ico()` 返回的 SVG 字符串直接传给 `appendChild`，触发 `TypeError: parameter 1 is not of type 'Node'`，UI 探针在第一个 `tool_start` 即失败。改为 `insertAdjacentHTML('beforeend', ...)`，并在 `verify_ui.js` 增加静态回归检查。
2. **Win7 PowerShell 2.0 兼容**：`win7_ui_probe.ps1` 使用 `[string]::IsNullOrWhiteSpace`，Win7 自带 PowerShell 2.0 不支持这个方法；改为 `-not $x -or $x.Trim() -eq ""`。
3. **探针脚本自身错误**：新增的快捷键检查误用了未定义的 `section()`；已移除，实际检查改为直接 `check()`。

## 复现

在 Win7 SP1 上：

```powershell
# 自检（离线）
.\WIN7Harness-amd64.exe -selftest --offline
.\selftest_run-386.exe -out selftest386 .\workspace386

# UI 探针（需要固定版 WebView2 109）
powershell -ExecutionPolicy Bypass -File scripts\win7_ui_probe.ps1 `
  -Exe .\WIN7Harness-amd64.exe -OutDir .\ui-amd64
powershell -ExecutionPolicy Bypass -File scripts\win7_ui_probe.ps1 `
  -Exe .\WIN7Harness-386.exe -OutDir .\ui-386 -Runtime .\webview2-109-x86
```

UI 探针报告的关键字段：

```json
{ "ok": true, "checks": 123, "failures": [], "errors": [] }
```
