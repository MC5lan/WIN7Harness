# Win7 SP1 x64 真机验证 · 2026-11-30

## 环境

| 项 | 值 |
|---|---|
| 虚拟机 | VirtualBox 7.0.20，`win7agent` |
| 客户机 | Windows 7 Ultimate SP1，6.1.7601.65536，x64 |
| 配置 | 4 vCPU / 4GB RAM / 128MB VRAM |
| Guest Additions | 7.0.20 r163906 |
| 构建工具链 | Go 1.20.14 windows/amd64 |
| 产品版本 | 2.2.0（发布前复验；2.1.0 首轮证据仍保留） |
| exe SHA-256 | `ecc9ee52ddf8afcdbb391baa171b6e87fb3ee01bd284b323503c1eb1aeb930a7` |
| bench.exe SHA-256 | `4d91388772ead074cf0790c14b4c6693424d1df8b13ba326d25e0ff53d5df01e` |
| bench 模型 | `deepseek-flash`（DeepSeek 公共端点） |
| 运行方式 | `scripts/win7_validation.ps1`，Guest Additions `guestcontrol` 执行 |

## 结果

```text
win7_sp1: true
app_ok: true
selftest: PASS=75 FAIL=0 SKIP=2 TOTAL=77
bench: 22/22 PASS（-baseline -gate，295.2s，deepseek-flash）
win7_verified: true
```

这是 **2.2.0 发布前复验**（Go 1.20.14 amd64）。2.1.0 首轮/合并脚本复跑也通过了 22/22（258.2s / 264.4s）；旧的 2.1.0 报告仍保留在证据目录。

同一台 Win7 x64 上还跑了一次 **386 产物（WoW64）**：

```text
app: WIN7Harness-386.exe
app_sha256: b7079767e53930ff8d70d407dd96f77dab378d319a0f2d43c31f210de3d09d23
selftest: PASS=75 FAIL=0 SKIP=2 TOTAL=77
win7_verified: true
```

注意：386 是在 x64 的 WoW64 下运行，不等于原生 32 位 Win7；该 386 结果对应 2.1.0，尚未跑 2.2.0/bench。x86 原生仍需单独验证。

跳过的 2 项：

- `ST16 模型连通性`：产品配置未设置模型端点/Key，自检按设计跳过；bench 通过临时环境变量单独运行。
- `ST40 Git 提交与回滚闭环`：客户机未安装 Git，按设计跳过。

## 证据

- [win7-validation-2.2.0.md](win7-validation-20261130/win7-validation-2.2.0.md)
- [win7-validation-2.2.0.json](win7-validation-20261130/win7-validation-2.2.0.json)
- [bench-report-2.2.0.md](win7-validation-20261130/bench-report-2.2.0.md)
- [bench-report-2.2.0.json](win7-validation-20261130/bench-report-2.2.0.json)
- [bench-2.2.0.log](win7-validation-20261130/bench-2.2.0.log)
- [win7-validation-bench.md](win7-validation-20261130/win7-validation-bench.md)
- [win7-validation-bench.json](win7-validation-20261130/win7-validation-bench.json)
- [bench-report-script.md](win7-validation-20261130/bench-report-script.md)
- [bench-report-script.json](win7-validation-20261130/bench-report-script.json)
- [bench-script.log](win7-validation-20261130/bench-script.log)
- [win7-validation.md](win7-validation-20261130/win7-validation.md)
- [win7-validation.json](win7-validation-20261130/win7-validation.json)
- [bench-report.md](win7-validation-20261130/bench-report.md)
- [bench-report.json](win7-validation-20261130/bench-report.json)
- [bench.log](win7-validation-20261130/bench.log)
- [bench-baseline-v2.1.0-win7.json](bench-baseline-v2.1.0-win7.json)
- [win7-validation-386.md](win7-validation-20261130/win7-validation-386.md)
- [win7-validation-386.json](win7-validation-20261130/win7-validation-386.json)
- [selftest.md](win7-validation-20261130/selftest.md)
- [selftest.json](win7-validation-20261130/selftest.json)

## 发现并修复

- **Win7 TLS 根证书顺序**：在 VM 中可 ping/建 TCP 443，但 Go 1.20 以“系统根 + 内置根”顺序创建证书池时，DeepSeek 的 TrustAsia 证书链验证失败，表现为 HTTPS 连接被关闭；仅用内置根或“内置根优先、系统根追加”均正常。`internal/llm/tls.go` 与 `ca.go` 已改为内置根优先，修复后 bench 22/22。
- 该修复只在这台 x64 VM 上验证过；386 原生/WoW64 的 bench 还未重跑。

## 未覆盖

- **x86 原生 Win7 尚未跑**：本次是 x64 客户机；x86 exe 需要 32 位 Win7 真机/VM 单独验证。
- **bench 只在单一模型/端点跑了三次**：固定 `deepseek-flash` / 单一公共端点，未覆盖其他模型、限流/断网重试或长时间稳定性；386 原生与 WoW64 未跑 bench。
- **sandbox `restricted/low` 未在 Win7 客户机验证**：API 是 Win7 可用的，但本次验证只覆盖产品 selftest 与普通 bench。
- UI 视觉/输入法/混合 DPI 仍需 `ui_regression.ps1` + 人工验收。

## 复现

```powershell
# 在 Win7 客户机内，把 win7_validation.ps1、WIN7Harness-amd64.exe、
# selftest_run.exe 放到 C:\win7val，并把 docs\bench-baseline-v2.1.0-win7.json
# 放到 C:\win7val\docs，然后：
powershell -ExecutionPolicy Bypass -File C:\win7val\win7_validation.ps1 `
  -Repo C:\win7val `
  -Exe C:\win7val\WIN7Harness-amd64.exe `
  -Selftest C:\win7val\selftest_run.exe `
  -OutDir C:\win7val\out `
  -Bench -BenchExe C:\win7val\bench.exe -Go C:\go1.20\bin\go.exe
```

报告里的 `app_sha256` 必须与发布产物一致；不能用 Win10/11 的结果替代。
