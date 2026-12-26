# OPT-001～OPT-008 性能与稳定性工作总结

> **文档状态**：交付总结（基于当前工作树与各 OPT README/validation 原始记录）  
> **工作目录**：`C:\Users\zarak\Desktop\harness`  
> **分支 / 基线**：`main` / `6bee0835cc4f341df957212070fd5fd3a8fa3c57`  
> **记录环境**：Windows amd64、Go 1.20.14、`CGO_ENABLED=0`、AMD Ryzen 9 8940HX（32 逻辑 CPU）。

本文件汇总 OPT-001～OPT-008 的**实际修改、已取得证据和明确缺口**。各项结果均来自固定本地 fixture、定向测试或浏览器夹具；除特别注明外，均不代表真实模型网络、WebView2 绘制、Win7 真机或外部 CI 的性能结论。

## 1. 总结结论

- OPT-001 建立了不依赖外部模型凭据的 Agent 基准与阶段观测口径；后续 OPT 以此为可复现 fixture，但没有把 localhost/mock 数值当作真实端到端性能。
- OPT-002～008 已分别交付最小行为/稳定性修复，并有对应定向验证。修复覆盖 Agent 收尾、上下文预算、LLM 重试/SSE、目标取消传播、后台任务句柄竞态、WebChat 流合并和 Session 索引/快照开销。
- **没有证据证明整体性能提升**：OPT-002、OPT-003 的前后样本受主机调度漂移影响；OPT-004 只保留修改后解析基线；OPT-006/005 是正确性门禁；OPT-007 是 DOM 操作夹具；OPT-008 没有修改前同命令对照。
- 当前工作树仍是 `main` 上的**多项未提交修改**，包含用户/其他 OPT 的交错改动；未执行提交、推送或整仓恢复。任何回滚都必须按文件、按 OPT 反向操作，不得使用 `git restore .` 覆盖其他改动。

## 2. 已实施修改与证据

| OPT | 已实施修改（生产代码/测试） | 已验证证据 | 证据边界与未验证 |
| --- | --- | --- | --- |
| **001 基准与观测** | 新增 `internal/agent/engine_baseline_test.go` 的 `TextOnly`/`ReadFile` 确定性基准；记录 Agent 模型、工具、首 content、事件和总耗时口径。 | `go test ./internal/agent -run '^TestEngineSendBaseline$' -count=10` 通过；`BenchmarkEngineSendBaseline`（5 组×20 次）输出：TextOnly Send→OnRunDone 组均值中位数 **7.061 ms**，ReadFile **18.772 ms**；相关定向 Agent/LLM/Tools 回归退出 0。 | 不经过 WebChat dispatch/coalescer、Session 保存或 WebView2 DOM/绘制；`first-content` 不是页面首字；不测真实模型/网络 TTFT、Win7 或 UI。完整 `internal/agent ./llm ./tools` 在受限环境有既存快照 rename、低完整性沙箱和浏览器进程失败，不能宣称全包绿。 |
| **002 Agent/WebChat 生命周期** | Agent 增加 `finishing` 收尾所有权：拒绝忙时 Send 不破坏 active turn，先完成 `turn_end`/日志/hook 再释放；Stop 可取消 finishing hook。WebChat 延后 idle/sidebar 刷新、正确消费 pending settings，并返回重建 runtime 的实际 turn ID。 | Agent 生命周期 4 类测试 `-count=5` 通过；WebChat 选定 25 项回归、turn ID 回归 `-count=3`、gofmt/diff-check 通过；其他列出的 Agent/LLM/CLI 包定向命令退出 0。 | WebChat 25 项不是全包；未证明 Stop 后每个 hook 都不会启动（`RunHooks` 启动前检查仍有限）；`app.js` 会在 `turn_end` 隐藏 Stop，因此 hook 取消能力不等同 UI 可点击；无真实模型、Win7/WebView2/完整 `go test ./...`。性能前后值（TextOnly 9.570→7.403 ms，ReadFile 35.227→19.718 ms）伴随工具耗时漂移，不能归因于 lifecycle 修复。 |
| **003 上下文与 token 预算** | `contextTokenBudget` 将系统提示、工具定义、历史放入统一预算；修复小窗口超预算；HTTP 前估算输入，无法容纳时提前返回明确错误；按剩余窗口收紧 `max_tokens`，工具定义复用一次；加入 compact/预算回归。 | OPT003/ToolDefs/BuildContext/Prompt 定向集合 `-count=3/5` 通过；8k fixture 输入+工具约 6265 token 时输出上限 1607，含 128 余量不越 8000；无法容纳时请求数为 0；固定上下文 benchmark 可重复。 | benchmark 只显示预算修复带来的少量计算/分配变化，不声称提速；完整 Agent 包仍有受限宿主既存失败（快照 rename、写入准入）；token 估算仍需真实端点 usage 校准；未测真实 API、Win7/WebView2/外部 CI。 |
| **004 LLM 重试与 SSE** | 错误响应诊断仍限 8 KiB，但关闭前排空剩余响应体以复用连接；Chat/Responses 等 SSE 多行 `data:` 改用 `bytes.Buffer`；保留 8 MiB 正文上限并补大单行/多行回归。 | 429/503 重试、Chat resume/stream/ReadSSE 定向回归和 `go test ./internal/llm -count=1` 通过；64 KiB 503 fixture 只建立一个连接；`BenchmarkOPT004StreamParser` 约 **163～173 µs/op、239.4 KiB/op、1701～1702 allocs/op**；Agent 相关定向回归及 diff-check 通过。 | 只有交付后 benchmark，没有同命令 pre-fix 数值，不能宣称绝对提速；不测真实 API/代理/TLS、Win7/WebView2、race/CGO、完整仓库和外部 CI。 |
| **005 Agent 目标取消** | `RunGoalAsync` 将 coordinator context 写入 `e.runCtx`，使 `spawnSub` 子 Agent/工具继承 Stop 取消信号；coordinator 结束清理 `runCtx`。 | 旧实现确定性 8 秒超时；修复后 `TestOPT005RunGoalAsyncCancelsNestedSubAgent -count=3`、GoalRunner/round-limit 组合回归通过；diff-check 通过。 | `go test -race` 因 Windows 启动时报 `Illegal System DLL Relocation`，没有 race 报告；不测真实长连接、并发多子任务策略、完整 Agent/全仓、Win7/WebView2/外部 CI。 |
| **006 后台任务竞态** | `bgTask.setProc` 在同一锁中发布句柄并返回早到的 killed 标记；`StartBackgroundSandboxed` 在挂接后补发 `p.kill()`，避免 task_kill 与进程启动竞态丢失终止信号。 | `TestOPT006* -count=10`、后台 TTL/调度/部分失败组合 `-count=3` 通过；diff-check 通过。 | race 二进制同样被 Windows `Illegal System DLL Relocation` 阻止；没有启动真实不安全 shell 扩大竞态；未测 OS 进程树、Job Object 失败回退、真实长跑、完整 tools/全仓、Win7/WebView2/CI。 |
| **007 WebChat 流式 UI** | `app.js` 在同一 `turn_id`/同类 reasoning/content 帧内做 16ms 批量合并；控制事件（turn_end/error/status/工具边界）先 flush，保持顺序与终态可见。 | 真实 `index.html`/CSS/i18n/app.js 的 headless Chrome/Edge 夹具退出 0：100 帧 `appendChild` **141→42**，文本长度 100，turn_end/error/停止状态均可见；diff-check 通过。 | 是确定性 DOM 响应性门禁，不是 TTFT/FPS/吞吐/内存结论；未连接模型、WebView2、Win7 或外部 CI；未跑完整 Go 测试（本轮未改 Go）。 |
| **008 Session 索引/快照** | `SessionIndex` 在候选截断后再建清理集合（默认最多 `limit*4`）；快照写入引入最多 256 会话根的有界计数，稳态递增、超限/ prune 时磁盘校准；补索引缓存、句柄释放、gzip 和 benchmark 回归。 | `go test ./internal/session -count=1` 通过；修正后的 3 项定向回归 `-count=3` 通过；benchmark 约 **10.7～12.0 ms/op、260 KiB/op、约2139 allocs/op**；Snapshot 组回归、`go vet ./internal/session`、diff-check 通过。原始第一次正则命令退出 255，随后使用明确 PowerShell 正则重跑并通过，已保留该失败记录。 | benchmark 没有修改前同命令对照；未跑 race/CGO、完整 `go test ./...`、真实用户会话/磁盘、Win7/WebView2/外部 CI。 |

## 3. 已验证证据清单（按可复现性分级）

### A. 本地确定性/单元与夹具（已通过）

- Agent：OPT-001 基准 fixture、OPT-002 收尾竞态、OPT-003 预算/no-HTTP、OPT-005 子 Agent 取消。
- LLM：OPT-004 重试连接复用、大 SSE 单行/多行解析及完整 `internal/llm` 单测。
- Tools：OPT-006 `setProc` 早到终止标记和既有调度组合。
- Session：OPT-008 索引候选上限、文件句柄释放/gzip、快照与索引 benchmark。
- WebChat UI：OPT-007 headless 真实页面夹具；OPT-002 WebChat 选定生命周期/队列/coalescer 回归。

### B. 仅局部通过、不能外推

- OPT-001 完整 Agent/LLM/Tools 组合在受限宿主出现既存失败；批准的沙箱外重跑个别 11 项通过，但不等于完整包通过。
- OPT-002 的 25 项 WebChat、OPT-003/005/006 的定向测试以及 OPT-008 的 Session 包测试，都不能替代 `go test ./...`、双架构构建或 CI。
- OPT-004 的解析 benchmark 只有修改后采样；OPT-008 只有修改后 Session benchmark；OPT-007 只统计 DOM append。

### C. 尚未取得的高等级证据

- 当前任务没有运行完整 `go test ./...`、`go vet ./...`、依赖准入、双架构（386/amd64）构建、安装器回归或发布门禁。
- 没有真实外部模型/API、固定网络条件、WebView2 Fixed 109 宿主绘制、Win7 SP1 x86/x64 真机或外部 CI 证据。
- 没有 race/CGO 矩阵通过证据；OPT-005/006 race 尝试被受限 Windows 系统 DLL relocation 阻断。

## 4. 下一步改进方向

1. **先补观测链路**：沿 OPT-001 的阶段边界继续记录 `Send → buildContext → HTTP 首事件/首正文 → tool round wall time → WebChat dispatch → save → DOM 首次可见`，明确每段 wall-clock 与并发墙钟，不把并行工具 duration 求和当整体耗时。
2. **真实条件校准**：固定模型、端点、代理/TLS、提示/工具 fixture 和机器，分别采样 pre/post、P50/P95/P99；将真实模型/网络数据与 deterministic fixture 分开归档。
3. **UI 侧证据**：为 WebView2 109 增加页面 `performance.mark`（提交、首个正文 DOM 可见、首帧/完成）并与后端 turn/event 时间对齐；在 Win7 VM/真机重复，单列宿主和 Win7 结果。
4. **取消与并发**：补 `RunHooks` 每个 hook 启动前的取消检查；增加多子任务、Stop/Steer/Retry 交错、后台任务 OS 进程树和句柄关闭时序测试；在可用环境运行 race。
5. **预算与持久化**：用真实端点 usage 校准 tokenizer；增加不同历史规模/工具数量的 pre/post benchmark；为 Session 编码、锁等待、写盘、prune 分段打标，检查计数溢出/异常恢复。
6. **回归门禁**：在干净工作树分批运行 `go test ./... -count=1`、`go vet ./...`、`go run ./cmd/depguard`、amd64/386 `CGO_ENABLED=0` 构建，再运行安装器/UI 探针和必要的 Chromium/WebView2 E2E；失败需归因到具体宿主能力，不用 smoke 代替真机结论。

## 5. 测试与回归方向

### 5.1 短周期（每个 OPT 变更后）

```powershell
# 格式与差异
 gofmt -l <changed-go-files>
 git diff --check

# 定向行为（按改动包）
 go test ./internal/agent -run '^(TestOPT003|TestOPT005|TestEngineSendBaseline|TestEngineFinishesJournalBeforeAdmittingNextTurn)' -count=3 -timeout=5m
 go test ./internal/llm -run '^(TestDoDrainsRetryBodyForConnectionReuse|TestReadSSEAcceptsLargeSingleDataLine|TestReadSSESupportsMultilineDataEvent)' -count=3 -timeout=5m
 go test ./internal/tools -run '^TestOPT006' -count=3 -timeout=2m
 go test ./internal/session -run '^(TestSessionIndexCacheBoundedToCandidates|TestSessionLinesReleasesFileHandle|TestSessionIndexGzipFixture)' -count=3 -timeout=2m
 powershell -NoProfile -ExecutionPolicy Bypass -File internal/webchat/web/opt007_stream_test.ps1
```

### 5.2 合入前（干净工作树/具备宿主能力时）

```powershell
 go run ./cmd/depguard
 $env:GOOS='windows'; $env:CGO_ENABLED='0'; $env:GOARCH='amd64'; go build ./...
 $env:GOARCH='386'; go build ./...
 Remove-Item Env:GOARCH,Env:GOOS,Env:CGO_ENABLED
 go vet ./...
 go test ./... -count=1 -timeout 20m
 powershell -ExecutionPolicy Bypass -File scripts\installer_regression.ps1
 powershell -ExecutionPolicy Bypass -File scripts\webui_probe.ps1
 node scripts\audit_ui.js
 node internal\webchat\web\verify_ui.js
```

这些命令是**建议门禁**，本轮没有执行，不能写成通过。

## 6. 架构重构顺序

### 6.1 性能/稳定性修改顺序（OPT 依赖）

按当前代码分层和已完成工作，建议继续保持以下串行顺序：

1. **观测地基（OPT-001）**：先定义指标、边界和 fixture，再讨论优化收益。
2. **Agent/WebChat 生命周期（OPT-002）**：先保证 turn 所有权、收尾、保存和 UI 状态不会竞态错乱。
3. **上下文预算（OPT-003）**：在生命周期稳定后限制输入/输出窗口，避免把 400 错误误判成网络/性能问题。
4. **LLM 传输与解析（OPT-004）**：再处理连接复用、SSE 分配和大事件，保持协议行为不变。
5. **Agent 取消传播（OPT-005）**：让目标/子 Agent/工具共享正确取消边界。
6. **工具进程竞态（OPT-006）**：修复句柄挂接与 kill 时序，确保权限语义真正落地。
7. **前端流合并（OPT-007）**：后端事件语义稳定后再降低 DOM/滚动压力。
8. **Session 索引/快照（OPT-008）**：最后处理持久化扫描和缓存写放大，避免掩盖前面阶段的逻辑问题。

### 6.2 与全仓浏览器核心计划的交界

仓库当前架构仍遵循 `docs/ARCHITECTURE.md` 的分层（WebView2 → WebChat → Agent → LLM/Tools/Session/Core）。若后续进入浏览器核心/Runner 重构，应遵循 `docs/browser-core-m7-plan.md` 的已完成依赖顺序：

`SPEC-072 → SPEC-073 → SPEC-074 → SPEC-075 / SPEC-076 → SPEC-077 → SPEC-078`

即：契约地基（`ValueReader`/错误码/适配）→ YAML/JSON 场景与校验 → Runner/断言执行器 → 报告/CLI 与 Agent 工具权限 → Chromium 109 串并行 E2E → selftest/文档/CI 收尾。该计划记录 M7 已完成及 CI 真机证据，但 Win7 SP1 真机仍标记 `deferred: release gate`；不要把 OPT 本地证据替代该发布门禁。

## 7. 当前工作树、保护与回滚

### 7.1 当前状态（实际检查）

- `git status --short` 显示：`internal/agent`、`internal/llm`、`internal/session`、`internal/tools`、`internal/webchat` 多个生产/测试文件已修改，`docs/performance/` 及各 OPT 测试为未跟踪文件。
- 当前分支 `main`，HEAD 为 `6bee0835cc4f341df957212070fd5fd3a8fa3c57`；OPT 报告均注明未提交/未推送。
- 本文只新增 `docs/performance/OPT_SUMMARY.md`；不改变任何代码或既有 OPT 证据。

### 7.2 回滚原则

- 回滚前先保存 `git diff`、检查各 OPT 报告列出的原始 SHA256/`.orig` 备份及 `.gocache` durable backup；报告中的“修改前”哈希按 OPT 交接时记录，可能已经包含更早 OPT 的交付，不能直接恢复到 HEAD。
- 按 OPT 逐文件反向，优先使用报告中的原始 SHA256 对照：
  - OPT-001：移除 `internal/agent/engine_baseline_test.go`（fixture/日志保留以便审计）。
  - OPT-002：从 `.gocache/opt002-agent-original-*`、`.gocache/opt002-webchat-original` 按文件恢复；包含 Agent lifecycle 与 WebChat attachments/webchat/steer 改动及各新增测试。
  - OPT-003：恢复 `engine.go`、`compact.go`、`toolset.go`、`engine_model_turn.go`、`loop_state.go` 的 OPT-003 前版本；删除 `context_opt003_test.go`。
  - OPT-004：用 `docs/performance/opt-004/*.orig` 恢复 `internal/llm/client.go`、`protocol.go`，并移除新增 retry/stream/opt004 测试。
  - OPT-005：反向 `goal_engine.go` 的两处 `runCtx` 变更，删除 `internal/agent/opt005_test.go`。
  - OPT-006：反向 `bgtask.go` 的 `setProc` 返回值/挂接后补杀，删除 `internal/tools/opt006_test.go`。
  - OPT-007：反向 `app.js` 批处理逻辑，删除 `opt007_stream_test.ps1`。
  - OPT-008：恢复 `sessindex.go`、`sessindex_test.go`、`snapshot.go`、删除 `opt008_test.go`；报告目录和 `.orig` 仅按审计需要保留。
- **禁止**：`git restore .`、整目录覆盖、删除其他 OPT/用户文件、把局部定向通过写成全仓通过。回滚后应按相同定向命令复验并重新计算 SHA256。

## 8. 引用文件与审计入口

本总结直接引用以下当前工作树文件（其原始日志应优先于本汇总中的压缩表述）：

- `docs/performance/opt-001/README.md`、`validation-raw.txt`
- `docs/performance/opt-002/README.md`、`agent-validation.txt`、`webchat-validation.txt`
- `docs/performance/opt-003/README.md`、`validation.txt`
- `docs/performance/opt-004/README.md`、`validation.txt`
- `docs/performance/opt-005/README.md`、`validation.txt`
- `docs/performance/opt-006/README.md`、`validation.txt`
- `docs/performance/opt-007/README.md`、`validation.txt`
- `docs/performance/opt-008/README.md`、`validation.txt`
- `docs/ARCHITECTURE.md`
- `docs/browser-core-m7-plan.md`（最新全仓浏览器核心计划，状态行记录 M7 已完成）
- `CONTRIBUTING.md`

> 若本文件与某项原始 validation transcript 的细节冲突，以原始 transcript、实际源码和重新运行结果为准。本总结不替代发布门禁或 Win7 验收记录。

