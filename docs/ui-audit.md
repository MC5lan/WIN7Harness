# UI 审计基线（Phase 0）

> 注：本文是 2026-12-15 的历史基线记录，部分数字已过期：设置导航现为 9 页（新增跨会话记忆），`verify_ui.js` 仍为 118 项静态断言，真实 WebView2 探针仍未接入 CI。当前 UI 事实以 `internal/webchat/web/` 与 `GUIDE.md` 为准。

- 日期：2026-12-15
- 范围：WebView2 主界面（`internal/webchat/web/`）的静态结构、样式、交互与可访问性基线
- 结论：**基础不差，问题集中在“入口过多、状态不统一、细节漂移”，不需要重写 UI**

## 1. 方法与证据

本机可复现的静态检查：

```powershell
node scripts\audit_ui.js
node internal\webchat\web\verify_ui.js
go test ./internal/webchat ./internal/core -count=1
go build ./...
```

当前结果：

| 检查 | 结果 |
| --- | --- |
| `audit_ui.js` | 致命 0 项；2 项人工复核（`send` / `probeEndpoint` 绑定前端未调用，疑似历史或测试专用） |
| `verify_ui.js` | 118 项通过 / 0 失败（批次 A 后） |
| `go test ./internal/webchat ./internal/core` | 通过 |
| amd64 / 386 `go build ./...` | 通过 |
| `scripts\webui_probe.ps1`（真实 WebView2 Fixed 109 x64） | **332 项检查 / 0 失败 / 0 错误**，251 个按钮，约 45 秒（2026-12-15，本机 Windows amd64） |

**本轮未覆盖**：真实截图、96/120/144 DPI 视觉对比、真人可用性测试。这些需要交互式桌面运行，留给 Phase 0.5（见 §8）。

## 2. 界面清单

| 层 | 数量 | 说明 |
| --- | --- | --- |
| 主视图 | 2 | `chat`、`settings` |
| Sheet 视图 | 4 | `automation`、`extensions`、`knowledge`、`settings` |
| 设置分区 | 8 | 模型与端点、模式与偏好、外观与交互、权限与执行、网络与通知、远程指挥台、预算与单价、诊断与关于 |
| 弹窗 | 15 | `agent/confirm/delete/dirty/group/kb/modal/onboard/provider/pwd/rename/research/researchReport/run/workspace` |
| 工具设置页 | 10 | `perm/browser/remote/workspace/knowledge/sessions/extensions/usage/network/diagnostics`（部分与设置分区共用） |
| 静态 ID | 215 | `index.html` 内无重复 ID |
| Go 绑定 | 124 | 前端调用 122（`audit_ui` 统计） |
| 事件处理函数 | 208 | `data-on*` 共 307 处 |

规模：`app.css` 135 KB、`app.js` 320 KB、`index.html` 42 KB。

## 3. 设计系统现状

| 维度 | 数据 | 判断 |
| --- | --- | --- |
| 主题令牌 | 182 条自定义属性声明，1722 次 `var(--…)` 使用 | 基础扎实 |
| 颜色 | 148 行含十六进制色；其中 22 行不在令牌声明里 | 大部分已令牌化，剩语法高亮/二维码/主题色卡等 |
| 字号 | 仅 1 处裸值（`.92em`），其余走 `--fs-*` | 好 |
| 间距 | padding：151 令牌 vs 128 裸数值；margin：93 vs 57 | 约 55–62% 令牌化，仍有漂移 |
| 圆角 | 19 种取值（含 9 种令牌形式 + `1/2/3/4/5/7/8/9/11/14px/50%/999px`） | 需要收敛 |
| 动效 | 3 个 `@keyframes`、4 处 animation、23 处 transition、55 处 box-shadow、1 处 backdrop-filter | 已克制，但 Win7 软渲染仍需实测 |
| 响应式 | 5 条媒体查询：760/761/1020/1100 + reduced-motion | 断点偏少，1024×768 专项依赖现有规则 |
| 减少动效 | 已有 `prefers-reduced-motion` | 好 |

22 行非令牌颜色的分类：

- **应令牌化**：Markdown 语法高亮 10 行（浅色/深色各 5）、`mark.chat-hit.cur`、`.toast.bad` 的文字色
- **可保留**：二维码黑白（`.qr/.qrcell`，功能色）、主题色卡 6 行（它们展示的就是主题本身）

## 4. 交互与可访问性

| 指标 | 数据 | 判断 |
| --- | --- | --- |
| 焦点样式 | 18 处 `:focus-visible` vs 7 处普通 `:focus`；3 处 `outline:none` | 基本有，但需要逐页核对键盘可达性 |
| ARIA | `index.html` 45 处、`app.js` 31 处 `aria-label` | 图标按钮大多有标签，需全量核对 |
| 键盘 | JS 中仅 6 个按键字面量（`Enter/Escape/ArrowUp/ArrowDown/F11`），6 处 `ctrlKey`、6 处 `metaKey`；`index.html` 没有 `<kbd>` | 快捷键存在但**不可发现**，缺总表 |
| 原生弹窗 | `window.confirm` 0 处、`alert` 0 处 | 好，统一走 `#confirmModal` |
| 弹窗模式 | 15 个独立弹窗 ID | 结构/行为可能不一致，是重复来源 |

## 5. 问题清单（按优先级）

### P0 · 影响“傻瓜化”或改 UI 前必须先有基线

1. **没有视觉回归基线**：目前只有静态断言，没有各页面截图、DPI 对比。任何视觉打磨前应先补基线，否则改一处坏一处。
2. **入口重复**：扩展与插件、资料库、工作区、用量、自动化、浏览器同时存在于图标轨 Sheet 与设置导航。用户不知道“该去哪里”，维护也要两套状态。
3. **首次使用链路长且分散**：启动/欢迎 → 配置端点 → Key → 模型 → 工作区 → 发第一条消息，跨弹窗、设置页与输入框。
4. **空态 / 错误态 / 加载态是各页面各写各的**：缺少统一模式，失败信息经常只有一句“失败”，没有下一步。

### P1 · 一致性与可访问性

5. 间距/圆角漂移（§3 数据）：同一张卡片里混用裸值和令牌。
6. 15 个弹窗缺少统一 primitive：确认、表单、选择器、查看器应各收敛成一个。
7. 快捷键不可发现：没有帮助面板或 `<kbd>` 提示；焦点陷阱/返回没有系统回归。
8. 可访问性细节：普通 `:focus`、`outline:none`、对比度、读屏标签仍需逐页过一遍。

### P2 · 打磨项

9. Win7 软渲染下的阴影/过渡/动画需要实测并设预算。
10. 文案与术语统一（“设置/配置”“启用/开启”等）。
11. 表格横向滚动、长路径、超长标题等边角展示。

## 6. 核心任务走查（静态推算，未经真人验证）

| 任务 | 主要路径 | 估算交互 | 摩擦点 |
| --- | --- | --- | --- |
| 首次配置并开始对话 | 启动 → 欢迎/配置 → 端点+Key+模型 → 工作区 → 输入发送 | 8–12 | 跨多个界面，无“一步到位”引导 |
| 新建/切换会话 | 侧栏“新建”或分组 `+` → 输入 → 发送 | 3 | 侧栏信息密度高 |
| 切换运行模式 | 设置 → 模式与偏好 → 模式卡 | 3 | 不在输入框旁，易忘记 |
| 修改审批模式 | 输入框审批胶囊 → 选项 | 2 | 好 |
| 安装并启用插件 | 扩展 → 市场 → 搜索 → 安装 → 预览 → 启用确认 | 6–8 | 安装与启用是两段确认 |
| 浏览器导出表格 | 自动化 → 浏览器 → 白名单/登录 → 打开页面 → 导出 → datatable | 多步 | 前提配置重 |
| 导入资料库 | 资料库 → 导入 → 选文件 | 3 | 好 |
| 查看用量/预算 | 图标轨用量或设置 → 预算与单价 | 2 | 两个入口 |
| 创建定时任务 | 自动化 → 定时任务 → 表单 → 保存 | 5 | 表单字段多 |
| 排障 | 设置 → 诊断与关于 → 自检 | 3 | 结果展示偏长 |

## 7. 建议的 Phase 1 批次

**批次 A（不需要 GUI，可立即做）**

- 弹窗 primitive 收敛：确认 / 表单 / 查看器三套，统一标题、滚动、焦点、Escape。
- 空态/错误态模式：一个 `stateBlock(icon, title, hint, action)` 组件，先替换最高频的 10 处。
- 快捷键帮助面板 + `<kbd>` 展示，补一份快捷键总表。
- 令牌清理：语法高亮颜色入令牌，间距/圆角裸值收敛到最近令牌。

**批次 B（需要交互式桌面）**

- 截图基线：8 个设置页 + 4 个 Sheet + 关键弹窗，96/120/144 DPI。
- 首次使用链路实测：找 3–5 个真人走一遍，记录卡点。
- 入口去重方案：画出“唯一主入口”信息架构图，再改导航。

## 8. 待人类验证 / 环境限制

- 截图与 DPI 对比：需要运行 `dist\WIN7Harness-amd64.exe` 并用 `scripts\webui_probe.ps1` 或手工截图。
- 真人可用性测试：本环境无法代替。
- 读屏（Win7）与高对比主题：需要真机/VM 专项。

## 9. 批次 A 进展（2026-12-15）

- [x] 统一状态卡片 `stateBlock`：设置页的空态/错误态改为同一组件（左侧状态色条）。
- [x] 快捷键帮助面板：`?` 或命令面板“快捷键帮助”打开，含 `<kbd>` 样式与全部快捷键表。
- [x] 语法高亮颜色入主题令牌（`--tok-*`，浅色/深色/高对比三套）。
- [x] 命令面板补充“设置 · 模式与偏好”。
- [x] `verify_ui.js` 增加对应断言（114 → 118）。
- [x] 弹窗尺寸类收敛为 `dialog-xs/sm/md/lg/xl`，正文统一 `max-height: 62vh` 滚动。
- [x] 41 处间距/圆角裸值改为现有令牌（仅等值替换，无视觉变化）。
- [x] 运行时探针跑通并修正“模式与偏好”拆分后的断言：332 项 / 0 失败。
- [ ] 截图与 DPI 基线。
- [ ] 真人可用性走查。
- [ ] 入口去重方案。

## 10. 复现

```powershell
# 静态 UI 审计
node scripts\audit_ui.js
node internal\webchat\web\verify_ui.js

# WebUI 探针（会启动 GUI，写入 JSON 报告）
powershell -ExecutionPolicy Bypass -File scripts\webui_probe.ps1 `
  -Exe dist\WIN7Harness-amd64.exe `
  -Report dist\webui-probe-report.json
```
