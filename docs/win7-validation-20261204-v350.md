# Win7 SP1 验证 — v3.5.0

- 日期：2026-12-04
- 环境：Windows 7 Ultimate SP1 x64（build 7601），VirtualBox 7.0.20
- 版本：v3.5.0 源码构建
- 方式：Guest Additions `guestcontrol` 调用命令行自检

## 自检结果

| 架构 | PASS | FAIL | SKIP | TOTAL | 退出码 |
| :--- | ---: | ---: | ---: | ---: | ---: |
| amd64 | 75 | 0 | 2 | 77 | 0 |
| 386（WOW64） | 75 | 0 | 2 | 77 | 0 |

跳过项：ST16 模型连通性、ST40 Git（VM 未安装 Git）。

> 首次 amd64 从 VirtualBox 共享盘加载 exe 时出现一次 `0xc0000006` 页错误；同路径重试通过，未复现。386 一次通过。

## 构建哈希

| 文件 | SHA-256 |
| :--- | :--- |
| `selftest-v350-amd64.exe` | `3d0963512962d92a0e48e5ce5584c7e7c48fd839a91d5a60fab5f307b982edd9` |
| `selftest-v350-386.exe` | `ed9ddbd1a73e630a38e10714b282cb0fb3455a86dd03bdbffbc0639404a309fe` |

## 评测

```text
go run ./cmd/evalrun
通过 43 / 失败 0 / 跳过 1
base pass@1 100%；agent pass@1 100%；model 用例默认跳过
```

真实模型用例 A03 需要显式 `-model` 和本机已配置端点/Key，会产生费用，未在自动验证中执行。

## MCP / 沙箱

- MCP Boot 链路已恢复；启动、设置保存、模板安装和 UI 重连都会刷新连接。
- `restricted` / `low` 由 `internal/sandbox` 提供给命令、后台任务、MCP、LSP；hooks 继续走命令执行路径。
- host UI smoke：**130/130**，新增 MCP 重连入口检查；Win7 历史 UI 基线仍为 **123/123**。

## 报告

```text
Z:\selftest-v350-amd64-retry\selftest-20261204-203355.json
Z:\selftest-v350-amd64-retry\selftest-20261204-203355.md
Z:\selftest-v350-386\selftest-20261204-203321.json
Z:\selftest-v350-386\selftest-20261204-203321.md
```

## 结论

v3.5.0 的 amd64 / 386 自检在 Win7 SP1 上全部通过；MCP 启动与沙箱加固未引入回归。
