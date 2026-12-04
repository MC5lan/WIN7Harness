# Win7 SP1 验证 — v3.2.0

- 日期：2026-12-04
- 环境：Windows 7 Ultimate SP1 x64（build 7601），VirtualBox 7.0.20
- 版本：v3.2.0 源码构建
- 方式：Guest Additions `guestcontrol` 调用命令行自检，不依赖 WebView2/桌面会话

## 自检结果

| 架构 | PASS | FAIL | SKIP | TOTAL | 退出码 |
| :--- | ---: | ---: | ---: | ---: | ---: |
| amd64 | 75 | 0 | 2 | 77 | 0 |
| 386（WOW64） | 75 | 0 | 2 | 77 | 0 |

跳过项与上一轮一致：

- ST16 模型连通性：本次为未配置模型的命令行自检，主动跳过。
- ST40 Git 提交/回滚：VM 未安装 Git。

## 构建哈希

| 文件 | SHA-256 |
| :--- | :--- |
| `selftest-v320-amd64.exe` | `a7173085a90038049ef7801c76ff39942c84e7bf1332406dcc8c785db6787550` |
| `selftest-v320-386.exe` | `0463873d7d9ce1759af82830e5b48e89a64129e6a550e4f13f77f25adb8e6f3d` |

## 报告

原始报告在验证目录：

```text
Z:\selftest-v320-amd64\selftest-20261204-163057.json
Z:\selftest-v320-amd64\selftest-20261204-163057.md
Z:\selftest-v320-386\selftest-20261204-163105.json
Z:\selftest-v320-386\selftest-20261204-163105.md
```

## UI 说明

v3.2.0 新增了设置页诊断导出检查，host UI smoke 为 **124/124**。Win7 真机的历史 UI 基线仍是
**123/123**（[2026-12-04 统一验证](win7-validation-20261204.md)）；本轮 VM 的无头 WebView2
渲染未产出新的 UI 报告，因此不把 host 结果冒充 Win7 证据。

## 结论

v3.2.0 的 amd64 / 386 自检在 Win7 SP1 上全部通过，可以进入发布构建；诊断包和 UI 新增检查
仍需在可交互 Win7 桌面会话下补一轮 **124/124** 证据。
