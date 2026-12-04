# Win7 SP1 验证 — v3.4.1

- 日期：2026-12-04
- 环境：Windows 7 Ultimate SP1 x64（build 7601），VirtualBox 7.0.20
- 版本：v3.4.1 源码构建
- 方式：Guest Additions `guestcontrol` 调用命令行自检

## 自检结果

| 架构 | PASS | FAIL | SKIP | TOTAL | 退出码 |
| :--- | ---: | ---: | ---: | ---: | ---: |
| amd64 | 75 | 0 | 2 | 77 | 0 |
| 386（WOW64） | 75 | 0 | 2 | 77 | 0 |

跳过项：ST16 模型连通性（未配置模型）、ST40 Git（VM 未安装 Git）。

## 构建哈希

| 文件 | SHA-256 |
| :--- | :--- |
| `selftest-v341-amd64.exe` | `28143bbb831dedcd4aac4556f46ed790d279b1bdec0842eff2e7aa496c1f64d7` |
| `selftest-v341-386.exe` | `0ec226559194aecbd23ce915b50f62fd891925fbe5b4201cb7bb8ad937c0b2e3` |

## UI / Markdown

v3.4.1 的 UI 探针新增：

- 围栏代码块（`<pre class="md-code"><code>...</code></pre>`）
- 标题（`.md-h`）
- 表格（`.md-table`）

host UI smoke：**129/129，0 failures**。Win7 历史 UI 基线仍为 **123/123**；本轮无头 WebView2 未产出新的 Win7 UI 报告。

## 报告

```text
Z:\selftest-v341-amd64\selftest-20261204-192003.json
Z:\selftest-v341-amd64\selftest-20261204-192003.md
Z:\selftest-v341-386\selftest-20261204-192012.json
Z:\selftest-v341-386\selftest-20261204-192012.md
```

## 结论

v3.4.1 的 amd64 / 386 自检在 Win7 SP1 上全部通过；Markdown 代码块/标题/表格渲染已由 host UI smoke 覆盖。
