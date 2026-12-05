# Windows 7 SP1 验证（2026-12-06，v3.6.0）

## 环境

- OS：Windows 7 Ultimate SP1 x64（6.1.7601）
- 虚拟机：VirtualBox 7.0.20 r163906，Guest Additions 7.0.20
- 构建：v3.6.0，Go 1.20.14；amd64 + 386（WOW64）
- 运行时：随包 WebView2 Fixed 109.0.1518.78（x64 / x86）
- 网络：离线自检；未配置模型 Key
- 说明：UI 探针从 guest 本地 `C:\w7h-v360\local` 运行。此前直接从 VirtualBox 共享目录 `Z:` 启动 exe 时 WebView2 未在 60 秒内出报告；复制到本地盘后两架构均通过。这不是产品缺陷，但共享盘/网络盘不是推荐运行位置。

## 结果

| 项 | amd64 | 386（WOW64） |
| :--- | :--- | :--- |
| 自检 | **75 PASS / 0 FAIL / 2 SKIP / 77**（5.86s） | **75 PASS / 0 FAIL / 2 SKIP / 77**（7.07s） |
| WebView2 Fixed 109 UI 探针 | **215 / 215，0 failures，ok=true** | **215 / 215，0 failures，ok=true** |
| 安装包 | **标准安装/卸载 exit=0；GUIDE/README/version 就位** | 32 位专用安装包，x64 VM 不能执行（WOW64 exe 已验证） |
| 版本 | 3.6.0 | 3.6.0 |

跳过项：ST16 模型连通性（未配置 Key）、ST40 Git 提交/回滚（VM 未装 Git）。

UI 探针覆盖：主入口、17 个设置分区、工作区分组、`@`/`/`、资料库、深度研究、任务看板、
全屏/收托盘、通知、权限 chip、命令面板、模态框、主题、附件等 215 项。

## 证据

原始报告已随仓库保存：

- 自检 amd64：[evidence-v3.6.0/selftest-amd64.json](evidence-v3.6.0/selftest-amd64.json)、[md](evidence-v3.6.0/selftest-amd64.md)
- 自检 386：[evidence-v3.6.0/selftest-386.json](evidence-v3.6.0/selftest-386.json)、[md](evidence-v3.6.0/selftest-386.md)
- UI amd64：[evidence-v3.6.0/ui-amd64.json](evidence-v3.6.0/ui-amd64.json)、[md](evidence-v3.6.0/ui-amd64.md)
- UI 386：[evidence-v3.6.0/ui-386.json](evidence-v3.6.0/ui-386.json)、[md](evidence-v3.6.0/ui-386.md)
- 运行日志：[selftest-run.log](evidence-v3.6.0/selftest-run.log)、[ui-run.log](evidence-v3.6.0/ui-run.log)、[install-amd64.log](evidence-v3.6.0/install-amd64.log)

## 复现

```powershell
# 在 Win7 SP1 guest 内
WIN7Harness-amd64.exe -selftest --offline -out C:\w7h-v360\selftest-amd64
WIN7Harness-386.exe   -selftest --offline -out C:\w7h-v360\selftest-386

powershell -ExecutionPolicy Bypass -File win7_ui_probe.ps1 `
  -Exe C:\w7h-v360\local\WIN7Harness-amd64.exe `
  -Runtime C:\w7h-v360\local\WebView2\109.0.1518.78\x64 `
  -OutDir C:\w7h-v360\ui-local-amd64

powershell -ExecutionPolicy Bypass -File win7_ui_probe.ps1 `
  -Exe C:\w7h-v360\local\WIN7Harness-386.exe `
  -Runtime C:\w7h-v360\local\WebView2\109.0.1518.78\x86 `
  -OutDir C:\w7h-v360\ui-local-386
```

## 结论

v3.6.0 在真实 Windows 7 SP1 VM 上：amd64 / 386 自检通过，WebView2 Fixed 109 UI 探针
两架构均 215/215。386 安装包本身仍是 32 位专用（Inno `ArchitecturesAllowed=x86`），
不能在 x64 宿主/VM 上跑安装回归；386 exe 已在 WOW64 下验证。amd64 安装器回归在
开发机 Windows 上通过（标准安装/卸载/便携/覆盖升级/自检）；Win7 VM 上额外验证了
标准安装/卸载以及 GUIDE/README/version 落盘。
