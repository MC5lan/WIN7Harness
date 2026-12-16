# 浏览器自动化 Playwright-core 施工清单（M0–M7）

- 文档版本：1.0
- 日期：2026-12-10
- 目标仓库：`MC5lan/WIN7Harness`
- 适用范围：Win7 SP1 32/64 位，兼容 Win10/11
- 技术路线：CDP 原生 Playwright-core + 独立 Chromium 109；WebView2 保留为轻量/登录适配器
- 状态：待执行

---

## 1. 目标与边界

### 1.1 目标

在 Win7 上达到 Playwright 级别 80–90% 的网页自动化能力，并保留未来接 Sidecar Playwright 的接口。

核心能力：

- Playwright 式 `Engine → Context → Page → Frame → Locator` 抽象
- 多上下文、多标签、并行会话
- 跨域 iframe / OOPIF、Shadow DOM
- 文件上传/下载、打印 PDF、截图、录屏
- HAR、请求拦截/改写、Mock
- 登录态保存/复用、Cookie/Storage 导入导出
- 移动端仿真、地理位置、时区、UA/网络限速
- 可访问性树 + DOM 双通道定位
- 自动等待、失败重试、选择器自愈、视觉回归对比
- Trace、HTML/JUnit 报告、场景 runner

### 1.2 不做

- 不追求 100% Playwright API 兼容
- M1–M7 内不做 WebKit
- M1–M7 内不做完整 Playwright codegen/test runner 替代品
- 不把 Node/Playwright 塞进 Win7 主程序
- 不在本轮做移动原生 App 自动化

### 1.3 关键决策

1. 主引擎使用独立 Chromium 109（Win7 最后可用版本），而不是只依赖 WebView2。
2. WebView2 保留用于登录窗口、轻量抓取和兼容回退。
3. 所有能力通过 `Engine/Context/Page/Locator` 接口暴露，未来可替换为 Sidecar Playwright。
4. 新能力用 feature flag 灰度：`browser.engine=chromium109|webview2`。
5. 现有 `browser_open/observe/act/tabs/export_table/downloads/close` 必须保持兼容。

---

## 2. 目标架构

```text
Engine
  └─ Context
       └─ Page
            └─ Frame
                 └─ Locator
```

建议目录：

```text
internal/browser/
  engine/       接口、错误、选项
  cdp/          CDP transport/session
  chromium/     独立 Chromium 109 进程与 profile
  webview2/     现有适配器
  locator/      选择器、actionability
  page/         页面、Frame、Dialog、事件
  network/      HAR、Fetch、Mock、Auth
  storage/      Cookie、storageState
  emulation/    设备、时区、UA、网络
  trace/        Trace、录屏、视觉回归
  runner/       场景 runner、报告
internal/tools/  browser_* 高层工具
```

---

## 3. M0：前置验证（1 周）

### 目标

验证 Win7 + Chromium 109 + CDP 的能力边界，确定主引擎。

### 施工项

- [ ] **M0-01** 锁定 Chromium 109 独立构建，验证 32/64 位启动
- [ ] **M0-02** 验证 `/json/version`、`/json/protocol`，列出实际支持的 CDP 域/方法
- [ ] **M0-03** 验证 `Target.createBrowserContext` 在独立 Chromium 与 WebView2 上的可用性
- [ ] **M0-04** 验证 OOPIF、`Target.setAutoAttach(flatten)`、`Page.createIsolatedWorld`
- [ ] **M0-05** 搭本地测试站：跨域 iframe、Shadow DOM、上传、下载、PDF、Auth、Service Worker、Canvas
- [ ] **M0-06** 建 Win7 VM 自动化测试入口（32/64 位、DPI）
- [ ] **M0-07** 写 ADR：独立 Chromium 为主引擎，WebView2 为登录/轻量适配器
- [ ] **M0-08** 加 feature flag：`browser.engine=chromium109|webview2`

### 验收

- [ ] Chromium 109 在 Win7 32/64 启动成功
- [ ] CDP 能创建 target、截图、执行 JS
- [ ] 测试站可被自动化打开
- [ ] CDP 能力矩阵落盘

### 依赖

无。

---

## 4. M1：Locator + actionability + 多 Page（2–3 周）

### 目标

把现有“元素编号/坐标点击”升级成 Playwright 式定位、自动等待、重试和多页面。

### 交付物

- `engine.Locator`、`engine.Page`、`engine.Frame` 接口
- 选择器解析器 + 注入式 selector engine
- actionability 检查器
- 多 Page 管理器
- 现有 `browser_observe/act` 迁移到新 Locator
- 30 个 fixture 场景

### 施工项

- [ ] **M1-01** 定义 `Locator` 接口：`Click/Fill/Type/Press/Select/Check/Hover/Focus/Scroll/Wait/Count/Text/Attribute`
- [ ] **M1-02** 选择器类型：`css`、`xpath`、`text`、`role`、`label`、`placeholder`、`alt`、`title`、`testid`
- [ ] **M1-03** 严格模式：多个匹配时报错；支持 `nth/first/last`
- [ ] **M1-04** 注入 selector engine 到 frame：`Runtime.evaluate` + `Runtime.callFunctionOn`
- [ ] **M1-05** open shadow root 遍历（`element.shadowRoot`）
- [ ] **M1-06** actionability：attached / visible / stable / enabled / editable / receives events
- [ ] **M1-07** 元素被遮挡检测：`document.elementFromPoint` + 祖先链
- [ ] **M1-08** 自动滚动到元素：`DOM.scrollIntoViewIfNeeded`
- [ ] **M1-09** 点击：左/右/中、单击/双击、修饰键、相对坐标
- [ ] **M1-10** 输入：`fill`（直接设值+事件）、`type`（逐字符）、`press`、`selectOption`
- [ ] **M1-11** 自动等待与超时：selector/action/navigation 三类超时
- [ ] **M1-12** 重试与错误类型：Timeout、StrictMode、NotVisible、Detached、Blocked
- [ ] **M1-13** 多 Page：创建/关闭/列出、active page、并行操作
- [ ] **M1-14** 页面事件：load、DOMContentLoaded、console、pageerror、popup、dialog
- [ ] **M1-15** Dialog：alert/confirm/prompt 自动处理策略
- [ ] **M1-16** 导航：`goto(waitUntil)`、reload、back/forward、waitForURL
- [ ] **M1-17** 改造 `browser_observe`：元素清单带 role/name/label/testid
- [ ] **M1-18** 改造 `browser_act`：支持 locator，不再只靠编号
- [ ] **M1-19** 失败截图 + 页面 URL/标题 + 最后 DOM 摘要
- [ ] **M1-20** 30 个 fixture 测试：表单、按钮、下拉、弹窗、多标签、慢加载、动画、遮挡

### CDP 要点

`Runtime.evaluate`、`DOM.getDocument/querySelectorAll/describeNode/resolveNode`、`DOM.getBoxModel`、`DOM.scrollIntoViewIfNeeded`、`Input.dispatchMouseEvent`、`Input.dispatchKeyEvent`、`Input.insertText`、`Page.navigate/reload/getNavigationHistory`、`Page.setLifecycleEventsEnabled`、`Page.javascriptDialogOpening/handleJavaScriptDialog`、`Target.*`。

### 验收

- [ ] 30/30 场景通过
- [ ] 慢元素、动画元素、遮挡元素能自动等待或明确报错
- [ ] 同一选择器多匹配时 strict 模式报错
- [ ] P95 本地 action 延迟 < 150ms（不含显式 wait）
- [ ] Win7 32/64 通过

---

## 5. M2：Context + Frame + Shadow DOM（2 周）

### 目标

支持浏览器上下文隔离、跨域 iframe / OOPIF、Shadow DOM，多会话并行不串数据。

### 施工项

- [ ] **M2-01** `BrowserContext`：create/list/dispose
- [ ] **M2-02** Context 隔离：Cookie、cache、localStorage、permissions
- [ ] **M2-03** `Target.createBrowserContext` / `disposeBrowserContext`
- [ ] **M2-04** `Target.createTarget` + `Target.attachToTarget(flatten)`
- [ ] **M2-05** sessionId 路由：一个 CDP 连接管理多 target
- [ ] **M2-06** `Target.setAutoAttach` 处理 OOPIF / 子 target
- [ ] **M2-07** Frame tree：`Page.getFrameTree` + frameAttached/Detached/Navigated
- [ ] **M2-08** `FrameLocator`：`page.Frame("iframe").Locator(...)`
- [ ] **M2-09** 每个 frame 独立 isolated world
- [ ] **M2-10** Shadow DOM：open root 注入遍历
- [ ] **M2-11** Shadow DOM：closed root 走 `DOM.getDocument(pierce:true)` + `performSearch`
- [ ] **M2-12** 跨 frame 元素句柄：backendNodeId/objectId 生命周期管理
- [ ] **M2-13** 页面跳转/刷新后句柄失效检测与重试
- [ ] **M2-14** 持久 profile 与临时 context 的边界：登录用 user-data-dir，隔离用 context
- [ ] **M2-15** 测试：跨域 iframe 表单、OOPIF、Shadow DOM 组件、两个 context 登录隔离、两页并行

### CDP 要点

`Target.createBrowserContext`、`Target.createTarget`、`Target.attachToTarget`、`Target.setAutoAttach`、`Target.attachedToTarget`、`Page.getFrameTree`、`Page.createIsolatedWorld`、`Runtime.executionContextCreated`、`DOM.getDocument(pierce)`、`DOM.performSearch`。

### 验收

- [ ] 跨域 iframe 内可定位/点击/输入
- [ ] OOPIF 页面不超时
- [ ] open/closed shadow root 都能操作
- [ ] 两个 context 的 Cookie/localStorage 互不影响
- [ ] 两个页面并行执行不串事件
- [ ] Win7 32/64 通过

---

## 6. M3：文件上传 / 下载 / PDF / 截图（1–2 周）

### 施工项

- [ ] **M3-01** 拦截文件选择器：`Page.setInterceptFileChooserDialog`
- [ ] **M3-02** `Page.fileChooserOpened` → `DOM.setFileInputFiles`
- [ ] **M3-03** 支持多文件、隐藏 input、`multiple`
- [ ] **M3-04** 上传路径白名单、大小/类型限制、快照
- [ ] **M3-05** 下载行为：`Browser.setDownloadBehavior`（不可用则 `Page.setDownloadBehavior`）
- [ ] **M3-06** 下载事件：willBegin/progress/completed
- [ ] **M3-07** 下载等待：按文件名/大小/超时确认完成
- [ ] **M3-08** 下载隔离目录、文件名冲突、完成后校验
- [ ] **M3-09** `Page.printToPDF`：纸张、边距、背景、页眉页脚、页码范围
- [ ] **M3-10** 截图：全页、元素 clip、格式/质量/scale
- [ ] **M3-11** 截图尺寸/DPR 校验
- [ ] **M3-12** 上传/下载/PDF 的权限与审计日志
- [ ] **M3-13** 测试：单/多文件上传、下载大文件、PDF 页数、全页截图高度

### 验收

- [ ] 上传后页面能读到文件名/内容
- [ ] 下载能等待完成并给出路径/大小/SHA256
- [ ] PDF 可打开且页数正确
- [ ] 全页截图覆盖完整滚动高度
- [ ] Win7 32/64 通过

---

## 7. M4：HAR / 请求拦截 / Mock / Auth（2 周）

### 施工项

- [ ] **M4-01** `Network.enable` 收集请求/响应/失败/重定向
- [ ] **M4-02** 捕获 request/response headers、cookies、query、postData
- [ ] **M4-03** `Network.getResponseBody`，文本/base64，大小上限
- [ ] **M4-04** HAR 1.2 生成器：pages/entries/timings
- [ ] **M4-05** HAR 脱敏：Authorization、Cookie、Set-Cookie、token 字段
- [ ] **M4-06** `Fetch.enable` 路由规则：allow/block/fulfill/continue
- [ ] **M4-07** Mock：JSON/HTML/文本，状态码/响应头/延迟
- [ ] **M4-08** 修改请求：URL/method/headers/postData
- [ ] **M4-09** HTTP Auth：`Fetch.authRequired` / `continueWithAuth`
- [ ] **M4-10** Service Worker：enable/bypass/unregister
- [ ] **M4-11** 离线 / 网络限速 / 高延迟：`Network.emulateNetworkConditions`
- [ ] **M4-12** 请求日志与 HAR 导出工具
- [ ] **M4-13** 测试：HAR 校验器、Mock 接口、401 登录、Service Worker 页面、离线页

### 验收

- [ ] HAR 能被标准 HAR 工具解析
- [ ] Mock 能稳定返回指定响应
- [ ] Auth 流程能自动完成
- [ ] 离线/限速下行为可预期
- [ ] HAR 中无明文密钥/Cookie
- [ ] Win7 32/64 通过

---

## 8. M5：Cookie / Storage / 仿真（1–2 周）

### 施工项

- [ ] **M5-01** Cookie 读取/写入/删除：`Network.getAllCookies` / `setCookies` / `deleteCookies`
- [ ] **M5-02** Cookie 导入/导出：Netscape / JSON / Playwright storageState
- [ ] **M5-03** localStorage/sessionStorage 读写/清空
- [ ] **M5-04** `storageState` 保存/加载：cookies + origins/localStorage
- [ ] **M5-05** 登录态复用：保存一次，多个 context 导入
- [ ] **M5-06** storageState 加密/权限（可选 DPAPI）
- [ ] **M5-07** 设备仿真：viewport、deviceScaleFactor、mobile、touch
- [ ] **M5-08** UA / Accept-Language / platform
- [ ] **M5-09** 地理位置/时区/颜色方案/减少动画
- [ ] **M5-10** CPU/网络限速
- [ ] **M5-11** 权限授予/重置：geolocation、notifications、clipboard
- [ ] **M5-12** 设备预设：iPhone/Android/小屏 Win7
- [ ] **M5-13** 测试：登录态跨 context、仿真截图、时区、离线

### 验收

- [ ] storageState 导入后无需重新登录
- [ ] 仿真 viewport/UA 生效
- [ ] 时区/地理位置正确
- [ ] 权限默认拒绝，显式授予才生效
- [ ] Win7 32/64 通过

---

## 9. M6：Trace / 录屏 / 视觉回归（2 周）

### 施工项

- [ ] **M6-01** Trace 事件模型：action/locator/URL/时间/结果
- [ ] **M6-02** 每步截图 + DOM 摘要 + console/network 摘要
- [ ] **M6-03** Trace zip 打包与简单 HTML 查看器
- [ ] **M6-04** Trace 脱敏（密码、Cookie、Authorization）
- [ ] **M6-05** `Page.startScreencast` 帧捕获
- [ ] **M6-06** 帧序列保存；可选内置 ffmpeg 编码 WebM
- [ ] **M6-07** 视觉回归：按 locator clip 截图
- [ ] **M6-08** baseline 存储、像素 diff、阈值、diff 图
- [ ] **M6-09** baseline 更新/审批流程
- [ ] **M6-10** 失败自动保存 screenshot/trace/video/HAR
- [ ] **M6-11** 测试：trace 可打开、视频可播放、1px 改动能检测

### 验收

- [ ] 失败用例能一键拿到 trace + 截图 + HAR
- [ ] 视频时长/帧率正确
- [ ] 视觉回归有 baseline/diff/阈值
- [ ] trace 中无明文敏感信息
- [ ] Win7 32/64 通过

---

## 10. M7：Runner / Agent 工具 / 报告（2 周）

### 施工项

- [ ] **M7-01** 场景格式：YAML/JSON（goto/locator/action/expect/wait/upload/download/pdf/mock/storage）
- [ ] **M7-02** Runner：worker 池、并行、重试、超时、失败停止/继续
- [ ] **M7-03** 变量、fixture、setup/teardown、标签/分片
- [ ] **M7-04** 断言：visible/hidden/text/url/count/value/attribute
- [ ] **M7-05** 软断言与错误聚合
- [ ] **M7-06** HTML 报告：步骤、截图、trace、video、HAR、耗时
- [ ] **M7-07** JUnit XML（CI）
- [ ] **M7-08** Agent 工具：
  - [ ] `browser_context`
  - [ ] `browser_find`
  - [ ] `browser_act`
  - [ ] `browser_expect`
  - [ ] `browser_upload` / `browser_download` / `browser_pdf`
  - [ ] `browser_network`
  - [ ] `browser_storage`
  - [ ] `browser_emulate`
  - [ ] `browser_trace`
  - [ ] `browser_run`
- [ ] **M7-09** 工具 schema 稳定化：元素引用、context/page ID、超时、错误码
- [ ] **M7-10** 权限：只读/白名单/上传下载路径/危险动作确认
- [ ] **M7-11** CLI / 应用入口：`browser-run scenario.yaml --workers 2 --report out`
- [ ] **M7-12** 20 个端到端场景 + 并发稳定性
- [ ] **M7-13** 文档：用户指南、工具参考、迁移说明、限制

### 验收

- [ ] 20 个场景串行/并行都通过
- [ ] HTML/JUnit 报告可用
- [ ] Agent 通过高层工具完成登录、填表、下载、导出 PDF
- [ ] 失败有 trace/screenshot/HAR
- [ ] Win7 32/64 通过

---

## 11. 横切工作（贯穿 M1–M7）

- [ ] **C-01 安全**：白名单、只读模式、上传/下载路径限制、HAR 脱敏、context 隔离、急停
- [ ] **C-02 兼容**：Chromium 109 能力探测、WebView2 fallback、Win7 32/64、DPI
- [ ] **C-03 可观测**：动作日志、延迟、失败率、错误分类、trace
- [ ] **C-04 性能**：context 复用、浏览器生命周期、内存上限、并行上限
- [ ] **C-05 回归**：现有 `browser_*` 工具不退化
- [ ] **C-06 文档**：每个能力有示例和限制
- [ ] **C-07 发布**：feature flag 灰度、版本说明、回滚开关

---

## 12. 总体验收矩阵

| 维度 | 目标 |
| :--- | :--- |
| 场景套件 | 50 个 fixture + 20 个 E2E，100% 通过 |
| 稳定性 | flake < 1% |
| 性能 | 本地 P95 action < 150ms（不含显式等待） |
| 兼容 | Win7 SP1 32/64 + Win10/11 |
| 安全 | 无明文密钥/Cookie 进入 HAR/trace；上传下载受限 |
| 回归 | 现有 browser_open/observe/act/tabs/downloads 全部保留 |
| 可维护 | 引擎接口可替换，未来可接 Sidecar Playwright |

---

## 13. 工期与并行

| 阶段 | 单人 | 可并行 |
| :--- | ---: | :--- |
| M0 | 1 周 | — |
| M1 | 2–3 周 | M2 可同步设计 |
| M2 | 2 周 | M3/M4 可并行 |
| M3 | 1–2 周 | M4 可并行 |
| M4 | 2 周 | M5 可并行 |
| M5 | 1–2 周 | M6 可并行 |
| M6 | 2 周 | M7 可并行 |
| M7 | 2 周 | — |
| **合计** | **12–15 周** | **并行约 8–10 周** |

建议加 20% buffer。第一阶段先完成 M0 + M1，做成可演示的 vertical slice。

---

## 14. 主要风险与对策

| 风险 | 影响 | 对策 |
| :--- | :--- | :--- |
| WebView2 对 context/CDP 支持不足 | M2 无法按计划 | M0 先验证；不支持则独立 Chromium 109 为主引擎 |
| Win7 Chromium 109 与 CDP 方法缺失 | 功能不可用 | `/json/protocol` 能力探测；按可用方法降级 |
| 跨域 iframe/OOPIF 超时 | 内网 OA 场景失败 | `Target.setAutoAttach(flatten)` + frame 独立 session |
| Shadow DOM closed root | 组件无法定位 | CDP DOM pierce + performSearch |
| 下载/上传路径安全 | 数据泄露/写入任意目录 | 路径白名单、隔离目录、权限确认 |
| HAR/Trace 泄密 | Cookie/Token 泄露 | 强制脱敏、大小截断、审计 |
| 并行 context 资源占用 | Win7 内存不足 | 并发上限、空闲关闭、profile 复用 |
| Sidecar Playwright 体积/启动 | 体验差 | 作为可选增强包，不默认安装 |

---

## 15. 变更记录

| 版本 | 日期 | 说明 |
| :--- | :--- | :--- |
| 1.0 | 2026-12-10 | 初版，M0–M7 完整施工清单 |
