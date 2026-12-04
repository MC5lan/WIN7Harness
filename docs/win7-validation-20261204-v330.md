# Win7 SP1 验证 — v3.3.0

- 日期：2026-12-04
- 环境：Windows 7 Ultimate SP1 x64（build 7601），VirtualBox 7.0.20
- 版本：v3.3.0 源码构建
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
| `selftest-v330-amd64.exe` | `c341669f3f9951f8668d799925ec4415cae3ac52e61f1146049d658a95e39984` |
| `selftest-v330-386.exe` | `086ff4244606b0558da993614e46cfe85f0431dcd25f5be3458a2a96ec54dfbe` |

## UI / 附件验证

v3.3.0 的 UI 探针增加了真实合成拖拽：构造 `File` 并触发 `drop`，确认附件条出现和移除。结果为：

- amd64 host UI smoke：**128/128，0 failures**
- Win7 历史 UI 基线：**123/123**（v3.2.0 及之前）
- 本轮 Win7 VM 的无头 WebView2 渲染仍未产出新的 UI 报告；不把 host smoke 冒充 Win7 证据

## 报告

原始报告：

```text
Z:\selftest-v330-amd64\selftest-20261204-175957.json
Z:\selftest-v330-amd64\selftest-20261204-175957.md
Z:\selftest-v330-386\selftest-20261204-180007.json
Z:\selftest-v330-386\selftest-20261204-180007.md
```

## 结论

v3.3.0 的 amd64 / 386 自检在 Win7 SP1 上全部通过；附件拖拽/粘贴的 UI 逻辑已在本机 WebView2 smoke 中验证。
