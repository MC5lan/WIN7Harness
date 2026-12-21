# Win7 SP1 x64 虚拟机验证与 WebView2 UI 探针 · 2026-12-21

## 环境

| 项 | 值 |
|---|---|
| 虚拟机 | 本机 QEMU 11.2.0（`D:\environment`，Win7 qcow2 的临时覆盖层） |
| 加速 / 配置 | TCG 软件模拟，2 vCPU（Nehalem），4 GB 内存 |
| 客户机 | Windows 7 Ultimate SP1，6.1.7601.65536（build 7601，AMD64） |
| 显示 | 1024×768，32 位色（经测试辅助工具 `setres.exe` 通过 `ChangeDisplaySettingsW` 设置） |
| 账户 | `User`（管理员，本地自动登录） |
| 产品版本 | 1.0.0（Go 1.20.14，`CGO_ENABLED=0`，开发构建：未注入 `UPDATE_PUBKEY`） |
| amd64 exe SHA-256 | `e7f7b06bc045b776c3c681cfa5911aa8720c649d85617c717e33fec336cebc97` |
| 386 exe SHA-256 | `65b2722c15e79942d4480a74ed15b9792dabf1d24bbc9dea7459ef3aa0c2f434` |
| 浏览器 | WebView2 Fixed 109.0.1518.78（x64 / x86，slim conservative）；Chromium 109.0.5414.0（revision 1070054，x64） |
| 运行方式 | QEMU 内 PowerShell 2.0 执行 `scripts\win7_validation.ps1 -BrowserSmoke` 与 `scripts\win7_ui_probe.ps1 -TimeoutSec 600` |

说明：

- 本次是 Win7 SP1 **虚拟机（TCG 软件模拟）** 证据，不是硬件 Win7 真机；QEMU 挂载的是原始 `win7.qcow2` 的临时覆盖层，原镜像未改动。
- UI 探针以 `WIN7H_DISABLE_GPU=1`（`--disable-gpu` 软渲染）运行，模拟 Win7 低资源/无 GPU 的受限环境。
- UI 探针阶段将 `chromium109\` 移出 `WIN7HARNESS_HOME` 所在 exe 目录，使应用内 `diagnostics()` 自检跳过 Chromium 浏览器用例（与宿主 Win11 探针基线一致）；完整浏览器自检由独立的 `win7_validation.ps1` 阶段执行。
- 386 产物是在 Win7 x64 的 WOW64 下运行，**不等同于原生 32 位 Win7**；按 ADR-008，386 不提供独立 Chromium，浏览器用例在 386 自检中按设计 skip，浏览器冒烟使用显式指定的 x64 Chromium 在 x64 客户机上执行。

## 结果

| 架构 | UI 探针（WebView2 Fixed 109） | 自检（离线 89 项） | Chromium 109 浏览器冒烟 | `win7_verified` |
|---|---|---|---|---|
| amd64 | **334 项 / 0 失败**（42,417 ms，UA `Edg/109.0.1518.78`） | **87 通过 / 0 失败 / 2 跳过 / 89**（86.09s） | pass，109.0.5414.0，3910 ms，PNG 1280×800、28646 字节 | **true** |
| 386（WOW64） | **334 项 / 0 失败**（69,926 ms，UA `Edg/109.0.1518.78`，WOW64） | **75 通过 / 0 失败 / 14 跳过 / 89**（28.11s） | pass，109.0.5414.0，3842 ms，PNG 1280×800、28646 字节 | **true** |

跳过项：

- amd64：`ST16 模型连通性`（未配置模型端点/Key）、`ST40 Git 提交与回滚闭环`（客户机未安装 Git）。
- 386：`ST16`、`ST40`，以及 `ST78–ST89`（386 程序按 ADR-008 不提供 Chromium 109，浏览器核心自检按设计 skip）。

未运行项：`bench`（需要模型凭据）；未在原生 32 位 Win7 上运行（见上）。

## 本次验证顺带修复

- `internal/webchat/web/app.css`：`.sq-btn` 使用了未定义变量 `var(--surface)`，改为 `var(--surface-raised)`；CSS 变量扫描 0 未定义。
- `internal/webchat/web/test_probe.js`：加固慢速 Win7 / 软件渲染下的时序断言——首屏 `page-loaded` 改为先 `waitFor` 页面就绪、分组/审批胶囊箭头过渡改为轮询 `transform`、自动化中心改为等待分段 Tab 与排期表单渲染完成；断言内容不变，检查总数仍为 334。
- `scripts/win7_ui_probe.ps1`：新增 `-TimeoutSec`（默认 600 秒，原固定 180 秒），并将报告顶层 `ok` 解析改为匹配独立 `"ok": true` 行，避免被内部检查项的 `"ok": true` 误匹配。

## 复现命令（在 Win7 客户机内）

```powershell
# UI 探针（x64 示例；386 换 exe 与 x86 运行时）
powershell -ExecutionPolicy Bypass -File D:\scripts\win7_ui_probe.ps1 `
  -Exe C:\win7val\app\dist\WIN7Harness-amd64.exe `
  -Runtime C:\win7val\app\dist\WebView2\109.0.1518.78\x64 `
  -OutDir C:\win7val\out\amd64 -TimeoutSec 600

# 自检 + Chromium 冒烟
powershell -ExecutionPolicy Bypass -File D:\scripts\win7_validation.ps1 `
  -Repo C:\win7val\app -Exe C:\win7val\app\dist\WIN7Harness-amd64.exe `
  -Selftest C:\win7val\app\dist\selftest_run.exe -OutDir C:\win7val\out\amd64 `
  -BrowserSmoke -Chromium C:\win7val\chromium109\x64
```

## 证据文件

- amd64：[win7-validation.md](win7-validation-20261221/amd64/win7-validation.md)、[win7-validation.json](win7-validation-20261221/amd64/win7-validation.json)、`selftest/selftest-20261221-202627.{md,json}`、[UI 探针 JSON](win7-validation-20261221/amd64/webview2-ui-probe-WIN7Harness-amd64.exe.json)、[浏览器冒烟截图](win7-validation-20261221/amd64/browser-smoke.png)
- 386（WOW64）：[win7-validation.md](win7-validation-20261221/386/win7-validation.md)、[win7-validation.json](win7-validation-20261221/386/win7-validation.json)、`selftest/selftest-20261221-202709.{md,json}`、[UI 探针 JSON](win7-validation-20261221/386/webview2-ui-probe-WIN7Harness-386.exe.json)、[浏览器冒烟截图](win7-validation-20261221/386/browser-smoke.png)
- 作业日志：[job10.log](win7-validation-20261221/job10.log)

人工检查：`browser-smoke.png` 为 fixture 表单页面（标题、输入框、按钮均可见），非白屏；x64 与 x86 两张截图 SHA-256 相同（`2a237a01f20d99a8b1e83bec6699885dd5ea13ada812cd5774bc8eb0b2b1aa99`）。
