# Win7 SP1 验证 — v3.4.0

- 日期：2026-12-04
- 环境：Windows 7 Ultimate SP1 x64（build 7601），VirtualBox 7.0.20
- 版本：v3.4.0 源码构建
- 方式：Guest Additions `guestcontrol` 调用命令行自检

## 自检结果

| 架构 | PASS | FAIL | SKIP | TOTAL | 退出码 |
| :--- | ---: | ---: | ---: | ---: | ---: |
| amd64 | 75 | 0 | 2 | 77 | 0 |
| 386（WOW64） | 75 | 0 | 2 | 77 | 0 |

跳过项：

- ST16 模型连通性：未配置模型的命令行自检主动跳过。
- ST40 Git 提交/回滚：VM 未安装 Git。

## 构建哈希

| 文件 | SHA-256 |
| :--- | :--- |
| `selftest-v340-amd64.exe` | `b3bcfa96f112472a9d6f5d6a3f27f578c86308b30b354403ab578d9153972620` |
| `selftest-v340-386.exe` | `6a255420fdafbfc4e810abb2942a84bf2637e4a6322cfd48574628942e4df224` |

## 评测

v3.4.0 新增 Agent 层用例（脚本化本地 OpenAI 端点驱动真实 Agent 循环）：

```text
go run ./cmd/evalrun
通过 43 / 失败 0 / 跳过 0
pass@1：base 100.0%（41/41）；agent 100.0%（2/2）
```

Agent 用例覆盖：

- A01 从零创建 Go module、实现、测试并运行 `go test ./...`
- A02 读取故意写错的 Go 项目、修复实现、重跑测试

## UI

v3.3.0 的附件拖拽/粘贴 host UI smoke 为 **128/128**；Win7 历史 UI 基线仍为 **123/123**。
本轮 VM 的无头 WebView2 渲染未产出新的 UI 报告，不把 host 结果冒充 Win7 证据。

## 报告

```text
Z:\selftest-v340-amd64\selftest-20261204-184548.json
Z:\selftest-v340-amd64\selftest-20261204-184548.md
Z:\selftest-v340-386\selftest-20261204-184556.json
Z:\selftest-v340-386\selftest-20261204-184556.md
```

## 结论

v3.4.0 的 amd64 / 386 自检在 Win7 SP1 上全部通过；Agent 层评测在本机重复执行为 43/43。
