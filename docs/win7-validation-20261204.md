# Windows 7 SP1 验证汇总（2026-12-04，v3.2.0–v3.5.0）

范围：P0–P3 回归、v3.2.0–v3.5.0 连续发布验证、UI/附件/Markdown/MCP 变更在真实
Windows 7 SP1 VM 上的自检与探针结果。

> 本文合并原 `win7-validation-20261204-v320/v330/v340/v341/v350.md` 五份单版本记录
> 与 P0–P3 统一验证记录，避免 `docs/` 继续按版本膨胀。原始报告路径保留在文末；
> 更早的 2026-11-30 证据仍归档在 [win7-validation-20261130.md](archive/validation/win7-validation-20261130.md)。

## 环境

- OS：Windows 7 Ultimate SP1 x64（6.1.7601，AMD64）
- 虚拟机：VirtualBox 7.0.20，Guest Additions 7.0.20
- 构建：Go 1.20.14，源码构建；amd64 + 386（WOW64）
- 网络：命令行自检离线运行；未配置模型 Key
- UI：host smoke 在开发机 WebView2 上执行；Win7 UI 探针基线来自 P0–P3 统一验证

## 结果总表

| 版本 | amd64 自检 | 386（WOW64）自检 | host UI smoke | 评测 | 备注 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| v3.2.0 | 75 / 0 / 2 | 75 / 0 / 2 | 124/124 | — | 诊断包导出 |
| v3.3.0 | 75 / 0 / 2 | 75 / 0 / 2 | 128/128 | — | 附件拖拽/粘贴 |
| v3.4.0 | 75 / 0 / 2 | 75 / 0 / 2 | 128/128（沿用） | 43/43 | A01/A02 脚本化 Agent |
| v3.4.1 | 75 / 0 / 2 | 75 / 0 / 2 | 129/129 | — | Markdown 代码块/表格 |
| v3.5.0 | 75 / 0 / 2 | 75 / 0 / 2 | 130/130 | 43 / 0 / 1 | MCP + 沙箱；A03 跳过 |

自检格式为 PASS / FAIL / SKIP，总计 77 项。所有版本退出码均为 0。

**UI 口径**：host smoke 数字（124–130）是开发机 WebView2 结果，不是 Win7 证据。
Win7 真机 UI 探针基线为 amd64/386 各 **123/123、0 failures**（见 P0–P3 统一验证）。
后续新增的 124–130 项检查仍需在可交互 Win7 桌面会话补一轮真机证据。

## 构建哈希

| 版本 | 文件 | SHA-256 |
| :--- | :--- | :--- |
| v3.2.0 | `selftest-v320-amd64.exe` | `a7173085a90038049ef7801c76ff39942c84e7bf1332406dcc8c785db6787550` |
| v3.2.0 | `selftest-v320-386.exe` | `0463873d7d9ce1759af82830e5b48e89a64129e6a550e4f13f77f25adb8e6f3d` |
| v3.3.0 | `selftest-v330-amd64.exe` | `c341669f3f9951f8668d799925ec4415cae3ac52e61f1146049d658a95e39984` |
| v3.3.0 | `selftest-v330-386.exe` | `086ff4244606b0558da993614e46cfe85f0431dcd25f5be3458a2a96ec54dfbe` |
| v3.4.0 | `selftest-v340-amd64.exe` | `b3bcfa96f112472a9d6f5d6a3f27f578c86308b30b354403ab578d9153972620` |
| v3.4.0 | `selftest-v340-386.exe` | `6a255420fdafbfc4e810abb2942a84bf2637e4a6322cfd48574628942e4df224` |
| v3.4.1 | `selftest-v341-amd64.exe` | `28143bbb831dedcd4aac4556f46ed790d279b1bdec0842eff2e7aa496c1f64d7` |
| v3.4.1 | `selftest-v341-386.exe` | `0ec226559194aecbd23ce915b50f62fd891925fbe5b4201cb7bb8ad937c0b2e3` |
| v3.5.0 | `selftest-v350-amd64.exe` | `3d0963512962d92a0e48e5ce5584c7e7c48fd839a91d5a60fab5f307b982edd9` |
| v3.5.0 | `selftest-v350-386.exe` | `ed9ddbd1a73e630a38e10714b282cb0fb3455a86dd03bdbffbc0639404a309fe` |
| P0–P3 | `WIN7Harness-amd64.exe` | `6db699680d0bec00dbaafc3431850c4d43642ef61572aa316112b9fd56179a89` |
| P0–P3 | `WIN7Harness-386.exe` | `93760370ce7c81aeae464af11ebac24a659791d0f04119f28a50406b9b8f625b` |

## 跳过项

- **ST16 模型连通性**：命令行自检未配置模型，主动跳过。
- **ST40 Git 提交/回滚**：VM 未安装 Git。

## 版本要点

### v3.2.0

- 诊断包导出与设置页检查；host smoke **124/124**。
- Win7 真机 UI 仍沿用 **123/123** 基线，未把 host 结果冒充真机证据。

### v3.3.0

- 输入框拖拽/粘贴附件；真实合成 `File` 触发 `drop`，host smoke **128/128**。

### v3.4.0

- 新增 Agent 层评测 A01/A02：脚本化本地 OpenAI 端点驱动真实 `Engine`、权限确认、
  工具执行和工作区验证；本机重复执行 43/43。
- 这 2 个 agent 用例不调用真实模型，不能当成模型能力证据。

### v3.4.1

- 会话 Markdown：围栏代码块、标题、表格；host smoke **129/129**。

### v3.5.0

- MCP 启动链路恢复，`restricted` / `low` 覆盖命令、后台任务、MCP、LSP；
  host smoke **130/130**。
- 首次 amd64 从 VirtualBox 共享盘加载 exe 时出现一次 `0xc0000006` 页错误；
  同路径重试通过，未复现。386 一次通过。
- 评测 `43 / 0 / 1`：model 用例 A03 默认跳过，未执行。

## P0–P3 统一验证

| 项 | 结果 |
| :--- | :--- |
| amd64 自检 | **75 PASS / 0 FAIL / 2 SKIP / 77** |
| 386（WOW64）自检 | **75 PASS / 0 FAIL / 2 SKIP / 77** |
| amd64 WebView2 UI 探针 | **123 checks / 0 failures / ok=true** |
| 386（WOW64）WebView2 UI 探针 | **123 checks / 0 failures / ok=true** |
| Win7 SP1 判定 | `win7_verified=true` |

本轮发现并修复：

1. **UI 工具卡崩溃**：`toolCard()` 把 SVG 字符串直接传给 `appendChild`，触发
   `TypeError`；改为 `insertAdjacentHTML('beforeend', ...)`，并在 `verify_ui.js`
   增加静态回归检查。
2. **Win7 PowerShell 2.0 兼容**：`win7_ui_probe.ps1` 使用
   `[string]::IsNullOrWhiteSpace`，PowerShell 2.0 不支持；改为
   `-not $x -or $x.Trim() -eq ""`。
3. **探针脚本自身错误**：快捷键检查误用未定义的 `section()`；已移除。

## 评测与 bench 口径

- **离线评测**：`41 base + 2 脚本化 agent = 43`，默认执行，pass@1 100%。
  它证明工具链和 Agent 循环可工作，不代表真实模型能力。
- **真实模型**：A03 需要显式 `go run ./cmd/evalrun -model` 和本机端点/Key，
  默认/CI 跳过，不计入 43/100%。
- **bench**：独立的外部模型端到端门。Win7 SP1 VM 上最近一次真实运行是 **v2.1.0**
  （22/22，deepseek-flash，258.2s，2026-11-30）；**v3.5.0 已于 2026-12-05 用
  opencode-go / deepseek-v4.1-flash 在本机 Windows（非 Win7 VM）重跑：22/22，
  1196.6s，约 99.2 万 token**。没有 `BENCH_BASE_URL` / `BENCH_API_KEY` 时，
  公开 CI 只校验基线结构与任务集，不产生成绩。

## 原始报告

| 版本 | amd64 | 386（WOW64） |
| :--- | :--- | :--- |
| v3.2.0 | `Z:\selftest-v320-amd64\selftest-20261204-163057.json` | `Z:\selftest-v320-386\selftest-20261204-163105.json` |
| v3.3.0 | `Z:\selftest-v330-amd64\selftest-20261204-175957.json` | `Z:\selftest-v330-386\selftest-20261204-180007.json` |
| v3.4.0 | `Z:\selftest-v340-amd64\selftest-20261204-184548.json` | `Z:\selftest-v340-386\selftest-20261204-184556.json` |
| v3.4.1 | `Z:\selftest-v341-amd64\selftest-20261204-192003.json` | `Z:\selftest-v341-386\selftest-20261204-192012.json` |
| v3.5.0 | `Z:\selftest-v350-amd64-retry\selftest-20261204-203355.json` | `Z:\selftest-v350-386\selftest-20261204-203321.json` |

每个目录同时保留同名 `.md` 报告与完整 stdout/stderr 日志。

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

```text
# 评测
go run ./cmd/evalrun

# bench 基线结构（不调用模型）
go run ./cmd/bench -check-baseline -baseline docs/bench-baseline-v3.5.0-win7.json
```

## 结论

v3.2.0–v3.5.0 的 amd64 / 386 自检在 Win7 SP1 上全部通过，未发现新的阻断性回归。
UI 的 124–130 项新增检查目前只有 host smoke；bench 的 v3.5.0 模型层成绩已于
2026-12-05 在本机 Windows 用 opencode-go / deepseek-v4.1-flash 重跑（22/22），
见 `docs/bench-baseline-v3.5.0-win7.json`。

---

## 2026-12-06 追加：v3.6.0 发布前验证（开发机 + Win7 SP1 VM）

本轮新增工作区分组、`@` 上下文、定时任务/目录守护、资料库、助理/专家页、任务看板、
深度研究与报告导出，以及界面/全屏/托盘改造。开发机与 Win7 SP1 x64 VM 均已完成验证；
原始报告见 [win7-validation-20261206-v360.md](win7-validation-20261206-v360.md)。

| 项 | 结果 | 口径 |
| :--- | :--- | :--- |
| `go build ./...` | 通过 | 开发机 Go 1.20.14 |
| `go test ./...` | 全绿 | 含 webchat 新增单测 |
| UI 静态检查 `verify_ui.js` | **69 / 0** | 开发机 |
| 绑定审计 `scripts/audit_ui.js` | **0 致命 / 1 提示** | 提示为历史遗留 `send` 绑定 |
| WebView2 Fixed 109 UI 探针（amd64） | **215 / 215，0 errors** | 开发机复核 |
| WebView2 Fixed 109 UI 探针（386 WOW64） | **215 / 215，0 errors** | 开发机复核 |
| Win7 SP1 VM 自检 amd64 | **75 PASS / 0 FAIL / 2 SKIP** | 真机证据 |
| Win7 SP1 VM 自检 386 | **75 PASS / 0 FAIL / 2 SKIP** | 真机证据 |
| Win7 SP1 VM UI 探针 amd64 | **215 / 215，0 failures** | 真机证据，Fixed 109 x64 |
| Win7 SP1 VM UI 探针 386 WOW64 | **215 / 215，0 failures** | 真机证据，Fixed 109 x86 |
| 关闭收托盘 | `WM_CLOSE` 后进程存活、窗口隐藏 | 托盘图标就绪后实测 |
| 全屏切换 | 启动全屏/退出恢复原窗口状态 | Fixed 109 探针覆盖 |

发布前仍按 `docs/release-process.md` 更新版本号、真机报告、SHA256 与 `latest.json`。
