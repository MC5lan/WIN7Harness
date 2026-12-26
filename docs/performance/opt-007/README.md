# OPT-007：流式输出与界面响应

> 状态：已完成本地浏览器夹具复现、最小前端修复和定向验证。此轮只改
> `internal/webchat/web/app.js` 以及独立的 WebChat 浏览器探针；未改 Agent、
> LLM、会话存储或 WebChat 后端事件协议。

## 范围与前置状态

- 工作目录：`C:\Users\zarak\Desktop\harness`
- 分支：`main`；保留 OPT-001~006 及用户已有未提交修改，未执行整仓恢复、提交或推送。
- 验收重点：连续流式事件合并、刷新/DOM 写入频率、`turn_end` 收尾，以及错误/取消在界面上的可见状态。
- 夹具使用本机 Chrome/Edge headless 加载真实 `index.html`、`app.css`、`i18n.js`、`app.js`，桥接仅提供 `state/settings/usage` 等确定性最小返回值；不连接模型或外部网络。

## 复现与根因

原来的 `window.agentEvent` 直接同步处理每一个 `reasoning`/`content` 帧。对于同一 JS 回合内连续 100 个思考小帧，每帧都会 `appendChild` 并调用 `scroll()`；即使 Markdown 正文已有自己的定时器，思考文本仍逐帧触碰 DOM，并触发布局读写。Chrome headless 夹具在旧版本观察到 **141** 次 `appendChild`。

## 最小改动

`app.js` 新增一个仅在前端事件入口工作的短批次：

1. 连续且同一 `turn_id`/同一种类的正文或思考帧，先在内存中拼接；不同种类（reasoning→content）不跨语义合并。
2. 以 16ms 定时器批量 dispatch，降低本地桥突发小帧对 DOM/滚动的压力。
3. `turn_end`、`error`、`status`（停止）及工具边界等控制事件到达时，先同步 flush，保证文本顺序、终态收尾和错误/取消显示不被延迟帧吞掉。

没有修改服务端事件字段、后端合并间隔或 Markdown 收尾逻辑；`turn_end` 仍执行完整渲染，`error` 仍生成错误气泡，`status: 已停止` 仍结束运行态。

## 验证结果

运行：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File internal/webchat/web/opt007_stream_test.ps1
```

输出（退出码 0）：

```json
{"current_appendChild":42,"baseline_appendChild":141,"merged_text_length":100,"turn_finalized":true,"error_visible":true,"cancel_status":true,"status":"已停止"}
```

同一夹具、同一 100 帧输入下，当前版本相较 HEAD 基线减少约 70% 的 DOM append 操作；100 个字符未丢失，`turn_end` 仍添加完成标记，错误气泡可见，停止状态为「已停止」。该计数是确定性响应性门禁，不是吞吐或真实模型 TTFT 基线。

## 文件、校验与恢复

- 修改：`internal/webchat/web/app.js`
- 新增独立探针：`internal/webchat/web/opt007_stream_test.ps1`
- 文档：本目录 `README.md`、`validation.txt`
- `app.js` 修改前（HEAD blob）SHA256：`2FC81555938BC932A0C045AB28D34D809AB09EC1FBA60B9635504BA37855651E`
- `app.js` 交付后 SHA256：`F6356489D84FB51CEA1FC77D6E259CC1AD4D40B094A65C8BABC0F879AE0BFC3E`
- 探针 SHA256：`9E39855DA6173C7F1053B3FE73535D515B91ECEFC07DD8F78CCD60B3FF212892`

恢复时先检查工作树并保留其他 OPT/用户改动，只反向删除本轮新增的事件批处理代码、`opt007_stream_test.ps1` 和本目录文档；禁止使用 `git restore .` 覆盖共享工作树。

## 未验证项

- 未连接真实模型、真实长流、WebView2/Win7 VM 或外部 CI；
- 未将 DOM 计数解释为端到端 TTFT、FPS、内存或吞吐提升；
- 未运行整仓 `go test ./...`（本轮未改 Go 代码），也未改变后端流式合并策略。
