# PR 标题

fix: 收敛 OPT-004～OPT-008 的 LLM、取消、任务、流式 UI 与会话稳定性问题

## 变更说明

本 PR 汇总 OPT-004～OPT-008 的最小稳定性修复，保持现有协议和用户入口不变：

- **OPT-004**：排空重试错误响应以复用连接；用 `bytes.Buffer` 聚合 Chat/通用 SSE 多行 `data:`；覆盖大单行/多行事件。
- **OPT-005**：将 `RunGoalAsync` coordinator context 写入 `e.runCtx`，使 `Stop` 能传播到派生子 Agent/工具，并在目标结束后清理。
- **OPT-006**：修复 `task_kill` 早于进程句柄挂接时的竞态；挂接后若已收到 kill 请求，立即补发终止信号。
- **OPT-007**：对同一回合、同一语义的连续流式帧做 16 ms 批量合并；控制事件先 flush，保证完成、错误和停止状态可见。
- **OPT-008**：将 Session 索引缓存限制在候选集合；为快照 prune 引入有界会话计数；补普通/gzip 会话读取后的句柄释放门禁。

## 变更类型

- [x] `fix` 修复
- [x] `test` 测试
- [ ] `feat` 新功能
- [ ] `refactor` 重构（无行为变更）
- [ ] `docs` 文档

## 关键验证

已在 Windows amd64、Go 1.20.14、`CGO_ENABLED=0`、Ryzen 9 8940HX 上完成定向验证：

```text
go test ./internal/llm -run 'TestDoDrainsRetryBodyForConnectionReuse|TestReadSSEAcceptsLargeSingleDataLine|TestReadSSESupportsMultilineDataEvent' -count=3 -timeout=5m  # 通过
go test ./internal/llm -count=1 -timeout=5m                                                                         # 通过
go test ./internal/agent -run '^(TestOPT005RunGoalAsyncCancelsNestedSubAgent|TestGoalRunner|TestEnforceRoundLimit)' -count=3 -timeout=2m # 通过
go test ./internal/tools -run '^TestOPT006' -count=10 -timeout=30s                                                   # 通过
go test ./internal/session -count=1 -timeout=5m                                                                      # 通过
go test ./internal/session -run '^(TestSessionIndexCacheBoundedToCandidates|TestSessionLinesReleasesFileHandle|TestSessionIndexGzipFixture)$' -count=3 -timeout=2m # 通过
powershell -NoProfile -ExecutionPolicy Bypass -File internal/webchat/web/opt007_stream_test.ps1                    # 退出 0
git diff --check                                                                                                    # 通过
```

可观察的确定性结果：OPT-007 的 100 帧 fixture 中 `appendChild` 由 141 降至 42，文本长度仍为 100；OPT-004 64 KiB 503 fixture 只建立一个连接；OPT-008 旧实现的缓存 200 条对照在新实现中限制到候选上限。

## 未验证项与风险声明

- 本 PR 没有真实模型/API、真实代理/TLS、WebView2 Fixed 109、Win7 SP1 真机或外部 CI 证据。
- 尚未取得完整 `go test ./...`、完整 `go vet ./...`、race/CGO 矩阵、amd64/386 构建和安装器回归证据。
- OPT-004/008 的 benchmark 只有交付后采样，不能据此宣称绝对性能提升；OPT-007 的计数是 DOM 响应性指标，不等同 TTFT/FPS/吞吐。
- `go test -race` 在当前 Windows 受限宿主启动时遇到 `Illegal System DLL Relocation`，未形成 race 报告。

## 红线自查

- [x] 未改变 `go.mod` 的 Go 版本
- [x] 未新增第三方依赖
- [x] 未修改更新签名 payload
- [ ] amd64 与 386 均已构建（待合并前门禁）
- [ ] 完整仓库测试已通过（待合并前门禁）

## UI 变更

有 WebChat 前端流式批处理逻辑变更，但未改变事件协议；当前仅有 headless Chrome/Edge 夹具证据，未提供 WebView2/Win7 截图。

## 关联文档

- `docs/performance/opt-004/README.md` ～ `docs/performance/opt-008/README.md`
- `docs/performance/OPT_SUMMARY.md`
- 详细审查报告：`docs/progress/opt004-008_pr_report.md`

## 提交前说明

当前工作树包含其他 OPT/用户已有未提交改动。创建 PR 前请按 OPT 拆分并显式暂存文件，核对 `git diff --cached`、测试日志和 SHA256；不要直接提交整个工作树。

