---
id: SPEC-010
title: 检测插件所需外部运行时
status: ready
priority: P2
depends-on: [SPEC-001]
source:
  - docs/requirements.md#FR-9
  - docs/decisions.md#ADR-007
owner: unassigned
---

# SPEC-010: 检测插件所需外部运行时

## 背景

插件常用 Node/Python 等运行时。Win7 上不能假设存在，也不能由客户端自动下载。安装与启用前必须检测并给出可操作提示。

## 范围

- 包含：
  - `internal/plugin/runtime.go`：PATH 检测、版本解析、满足性判断。
  - 安装预览与启用前调用检测。
  - 随包可执行文件的相对路径校验。
- 不包含：
  - 自动下载/安装运行时、修改 PATH、版本管理。

## 验收标准

- [ ] AC-1：`runtime` 为空时检测通过。
- [ ] AC-2：命令不存在时返回“缺少运行时 <command>”，阻止安装/启用。
- [ ] AC-3：命令存在但版本低于 `min_version` 时返回当前版本与要求版本，阻止。
- [ ] AC-4：版本解析兼容 `node v18.20.0`、`Python 3.11.4` 等常见输出格式。
- [ ] AC-5：检测超时（>5s）视为失败，不阻塞 UI 无限等待。
- [ ] AC-6：随包可执行文件使用相对路径且落在插件目录内时通过；逃逸时拒绝。
- [ ] AC-7：检测结果可缓存到本次安装/启用流程，避免重复执行命令。
- [ ] AC-8：不修改系统环境、不写入 PATH、不下载任何文件。

## 技术说明

- 使用 `exec.LookPath` + `exec.CommandContext`，5s 超时。
- 版本提取用正则取第一个 `\d+\.\d+(\.\d+)?`，按 SemVer 数值比较。
- 清单格式见 `docs/plugin-spec.md` §6。
- 检测命令本身不写入日志的完整输出，只记录命令名与版本。
- 运行 Windows 时注意 `.exe`/`.cmd` 解析；不通过 shell 拼接。

## 依赖与风险

- 依赖：SPEC-001（清单字段）。
- 风险：不同运行时版本输出格式差异；解析失败按“不满足”处理。
- 风险：PATH 中存在同名恶意程序；检测只保证可执行，不保证可信。

## 验证方式

```powershell
go test ./internal/plugin -run "Runtime|Version"
```

用临时目录放入假的 `node.cmd`/脚本模拟存在/缺失/低版本。

## 未决问题

- [ ] 是否支持声明 `runtime.command` 为绝对路径？首版只允许 PATH 命令或插件内相对路径。
