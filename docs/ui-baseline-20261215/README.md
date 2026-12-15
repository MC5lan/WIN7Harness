# UI 视觉基线（2026-12-15）

- 环境：Windows amd64，WebView2 Fixed `109.0.1518.78`（x64），应用窗口 1280×860，桌面 1920×1080，系统 DPI **96（100%）**。
- 来源：真实运行 `dist\WIN7Harness-amd64.exe`。探针跑完后用 `WIN7H_WEBCHAT_PROBE_STAY=1` 保持窗口不关，停在 `WIN7H_WEBCHAT_PROBE_VIEW` 指定的页面，再从屏幕抓取窗口矩形。
  - 注意：WebView2 用 DirectComposition 渲染，`PrintWindow` 抓到的是空白表面，必须屏幕抓取（窗口需置前）。
- 文件：
  - `chat.png`：对话页
  - `settings-model.png`：设置 · 模型与端点
  - `settings-prefs.png`：设置 · 模式与偏好
  - `settings-look.png`：设置 · 外观与交互
  - `extensions.png`：扩展与插件 Sheet
- 局限：
  - 只有 **96 DPI**；120 / 144 DPI 需要在 Win7 VM 或改系统缩放后重拍。
  - 只覆盖静态页面，不覆盖悬停、焦点、动画中间态和错误横幅。
  - 不是 Win7 真机截图；Win7 的字体渲染与软渲染会略有差异。
- 重新生成：
  1. 设置 `WIN7HARNESS_HOME` 到临时目录、`WIN7H_WEBCHAT_TEST_REPORT` 到报告路径、`WIN7H_WEBCHAT_PROBE_STAY=1`、`WIN7H_WEBCHAT_PROBE_VIEW=settings:prefs`（或 `sheet:extensions`、`chat`、`extensions-view`）。
  2. 启动 `dist\WIN7Harness-amd64.exe -ui=webview2`，等报告写出。
  3. 置前窗口，用屏幕抓取工具截取窗口区域，保存为 PNG。
  4. 结束进程（探针在 STAY 模式下不会自动关窗）。
