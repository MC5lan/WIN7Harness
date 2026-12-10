# WIN7 Harness — 独立 Chromium 109

本目录保存独立 Chromium 109 运行时的下载/校验约定。**二进制不入库**，由
`scripts/fetch_chromium109.ps1` 下载到 `runtime/`（已被 `.gitignore` 忽略）。

## 为什么是 109

- 109 是**最后支持 Windows 7 SP1** 的 Chromium 里程碑；110 起在 Win7 上无法启动。
- 109 已冻结：不再有安全更新。只能当"本地渲染器/自动化引擎"用，不能当通用浏览器。
- 需要 Playwright 级能力（隔离上下文、OOPIF、Fetch 拦截）时由它承担；WebView2
  只保留登录窗口、轻量抓取与兼容回退（ADR-001）。

## 钉死的构建

| 项 | 值 |
| :--- | :--- |
| 来源 | 官方快照桶 `chromium-browser-snapshots`（`Win_x64`） |
| revision | `1070054`（M109 分支点 `main@{#1070088}` 之前最后一个可用 x64 构建） |
| 版本 | `109.0.5414.0`（`chrome.exe` FileVersion 实测） |
| 压缩包 | `chrome-win.zip`，201,714,520 字节 |
| SHA256 | `21796533e57b51ed8c6d20918a8735b2c0c794522255a1e34183e2d48ed9e19d` |

选择依据（实测）：

- `1070525` 的构建是 **110.0.5415.0** ——V8 分支号不等于里程碑，不能按 V8 猜。
- 只有 `revision < 1070088` 的构建才是 109。
- 官方快照桶**没有 `Win_x86` 前缀**（连 `LAST_CHANGE` 都不存在），所以 32 位
  Win7 无法从这里拿到 Chromium，见 ADR-008。

## 布局

```text
third_party/chromium109/
  LICENSE                         # Chromium BSD-3-Clause 原文（随包分发时需保留）
  README.md
  runtime/                        # 不提交
    .cache/                       # 下载的 zip（校验后可复用）
    1070054/x64/chrome.exe ...
```

发布时由 `scripts/stage_chromium109.ps1` 复制到 `dist/chromium109/x64/`，
程序按 `dist` 布局或 `third_party/chromium109/runtime` 布局自动解析。

## 命令

```powershell
powershell -ExecutionPolicy Bypass -File scripts\fetch_chromium109.ps1
powershell -ExecutionPolicy Bypass -File scripts\stage_chromium109.ps1 -Dist dist
```

## 许可与合规

Chromium 以 BSD-3-Clause 发布（见 [LICENSE](LICENSE)）。分发时必须：

1. 随包保留 `LICENSE` 与版权声明；
2. 在 `THIRD_PARTY_NOTICES.md` 中登记 Chromium 及其版本；
3. 在用户文档中说明：内置的 109 不再接收安全更新，仅用于本地自动化，
   不要用它浏览不可信站点。

## 32 位策略（ADR-008）

| 平台 | 浏览器引擎 |
| :--- | :--- |
| Win7 SP1 x64 | 独立 Chromium 109（本目录） |
| Win7 SP1 x86 | WebView2 Fixed Version 109.0.1518.78（`third_party/webview2`） |
| Win10/11 | 同 x64 路径，可外部覆盖任意 Chrome/Chromium |
