---
id: SPEC-010
title: 检测插件所需外部运行时
status: done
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

- [x] AC-1：`runtime` 为空时检测通过。
- [x] AC-2：命令不存在时返回“缺少运行时 <command>”，阻止安装/启用。
- [x] AC-3：命令存在但版本低于 `min_version` 时返回当前版本与要求版本，阻止。
- [x] AC-4：版本解析兼容 `node v18.20.0`、`Python 3.11.4` 等常见输出格式。
- [x] AC-5：检测超时（>5s）视为失败，不阻塞 UI 无限等待。
- [x] AC-6：随包可执行文件使用相对路径且落在插件目录内时通过；逃逸时拒绝。
- [x] AC-7：检测结果可缓存到本次安装/启用流程，避免重复执行命令。
- [x] AC-8：不修改系统环境、不写入 PATH、不下载任何文件。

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

- [x] 是否支持声明 `runtime.command` 为绝对路径？首版不支持，返回明确错误；只允许 PATH 命令或插件内相对路径。

## 实现记录（2026-12-10）

- 新增 `internal/plugin/runtime.go`：`RuntimeChecker`、PATH 检测、随包相对路径校验、版本命令探测、版本正则解析、5 秒总超时、单次流程缓存。
- 版本探测依次尝试 `--version` / `-v` / `version`，兼容 `node v18.20.0`、`Python 3.11.4`、`go version go1.20.14`；解析失败按不满足处理。
- 集成：本地/ZIP 预览、市场预览后的安装、已安装插件启用预览、`SetEnabled`、安装与升级（解压后基于真实目录检测）。
- 随包运行时使用相对路径并做目录逃逸校验；绝对路径拒绝；`.cmd`/`.bat` 通过 `cmd.exe /c` 且逐参数引用。
- 不自动下载/安装运行时、不修改 PATH、不写系统环境；检测输出只保留命令名与版本。
- 测试：`go test ./internal/plugin -run "Runtime"`；覆盖缺失、低版本、超时、缓存、随包路径/逃逸、安装/启用/升级拦截。
