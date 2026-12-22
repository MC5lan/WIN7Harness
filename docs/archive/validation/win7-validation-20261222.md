# Win7 SP1 x64 虚拟机复验（v1.1.0 未发布改动）· 2026-12-22

## 环境

| 项 | 值 |
|---|---|
| 虚拟机 | 本机 QEMU 11.2.0（`D:\environment`，Win7 qcow2 的临时覆盖层，原镜像未改动） |
| 加速 / 配置 | TCG 软件模拟，4 vCPU（Nehalem），4 GB 内存 |
| 客户机 | Windows 7 Ultimate SP1，6.1.7601.65536（build 7601，AMD64） |
| 显示 | 1024×768，32 位色（经测试辅助工具 `setres32.exe` 通过 `ChangeDisplaySettingsW` 设置） |
| 产品版本 | 1.1.0（Go 1.20.14，`CGO_ENABLED=0`，开发构建，含远程页/镜像站改动） |
| amd64 exe SHA-256 | `9434b0c5af90c5f52cde76b87d3e11d6bf492de950b595945f5e96f4df459fdd` |
| 386 exe SHA-256 | `1846e62eb4cacafa4515ea7970645d950363fe9150ddf649209b3a58dc677cb8` |
| 浏览器 | 仅 WebView2 Fixed 109.0.1518.78（x64 / x86，conservative slim）；本轮未传 Chromium 109 |
| 运行方式 | QEMU 内 PowerShell 2.0 执行 `scripts\win7_validation.ps1` 与 `scripts\win7_ui_probe.ps1 -TimeoutSec 600`，探针设置 `WIN7H_DISABLE_GPU=1`（软渲染） |

说明：

- 本轮 VM 镜像未预装 `C:\win7val`，测试文件经 QEMU user-net `10.0.2.2` 本地 HTTP 服务传入，结束后覆盖层已删除。
- 386 产物是在 Win7 x64 的 WOW64 下运行，**不等同于原生 32 位 Win7**；按 ADR-008，386 不提供独立 Chromium，浏览器用例在 386 自检中按设计 skip。
- 本轮未传 Chromium 109，因此 amd64 的 `ST78–ST89` 浏览器核心自检与 `-BrowserSmoke` 未执行（12-21 归档已覆盖浏览器冒烟；本轮聚焦 12-22 新增的 i18n、远程页与镜像站改动）。
- 修复了 `scripts\win7_ui_probe.ps1` 两处问题：探针前清理 `out\data-<exe>` 避免旧配置残留影响 `initial-not-ready`/`composer-send-before-config-opens-settings`；顶层 `ok` 解析只匹配两空格缩进的顶层字段，避免把嵌套 checks 的 `ok` 误判为通过。

## 结果

| 架构 | UI 探针（WebView2 Fixed 109） | 自检（离线 89 项） | `win7_verified` |
|---|---|---|---|
| amd64 | **343 项 / 0 失败**（57,027 ms） | **75 通过 / 0 失败 / 14 跳过 / 89**（ST16 未配置模型、ST40 无 Git、ST78–ST89 无 Chromium 109） | **true** |
| 386（WOW64） | **343 项 / 0 失败**（71,714 ms） | **75 通过 / 0 失败 / 14 跳过 / 89**（同上） | **true** |

小分发包 `WIN7Harness-Downloader.exe`（386 单文件测试构建，自定义 `-base-url` 指向本机 HTTP 测试源）：

- 在 Win7 桌面运行，正确识别 64 位系统（WOW64 下 `PROCESSOR_ARCHITEW6432=AMD64` → `amd64`），界面显示真实应用 logo 与 Studio 风格卡片。
- 点击「开始下载并安装」后从镜像式地址下载对应架构测试安装包、校验 SHA-256、通过 `ShellExecute` 启动安装程序；界面进入「安装程序已启动」状态（绿色完成条），随后可再次运行或打开下载目录。
- 截图：`downloader-win7-idle.png`、`downloader-win7-launched.png`。

未覆盖（仍待人工/发布前处理）：桌面控制（`desktop_*`）在 Win7 真机/VM 的实窗口复验、带 Chromium 109 的 `-BrowserSmoke` 与完整浏览器自检、`bench`（无模型凭据）、原生 32 位 Win7。

## 证据文件

- amd64：`win7-validation-20261222/amd64/{win7-validation.json,win7-validation.md}`、`amd64/selftest/`、`amd64/webview2-ui-probe-WIN7Harness-amd64.exe.{json,md}`
- 386（WOW64）：`win7-validation-20261222/386/{win7-validation.json,win7-validation.md}`、`386/selftest/`、`386/webview2-ui-probe-WIN7Harness-386.exe.{json,md}`
- 下载器界面：`win7-validation-20261222/downloader-win7-idle.png`、`win7-validation-20261222/downloader-win7-launched.png`
