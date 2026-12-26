# OPT-003：上下文构建与 token 预算

> 状态：已完成本地确定性审查、最小修复与定向验证。结果只代表当前 Windows 宿主机和固定本地 fixture，不是外部模型、真实网络或 Win7 性能结论。

## 发现

`buildContext` 原先只按 `contextTokenLimit()`（窗口约一半）裁历史，但系统提示和工具定义虽计入内部 `total`，当它们自身已经超过半窗时仍会返回超预算请求。`ContextWindow=8000`、core profile 的固定 fixture 可复现：系统提示约 2803 token、19 个工具定义约 3112 token，返回消息+工具估算约 6265 token，而旧半窗预算为 4000。原有测试只检查消息，没有把工具定义加入断言。

此外，模型调用原先固定使用 `window/3` 的输出上限；同一小窗口输入可能使 `input + max_tokens` 超过窗口，最终由上游返回 400。

## 改动

- `contextTokenBudget` 将系统稳定/动态段、工具定义和历史放入同一预算；小窗口固定开销超过半窗时，不再错误地认为仍有历史空间。
- `compactNeeded` 在历史达到可压缩条数时使用同一固定开销预算；短历史不反复进入空压缩状态。
- `callModelTurn` 在发 HTTP 前一次性估算消息+工具定义；输入无法在窗口内容纳时返回明确错误，不调用模型；可容纳时按剩余窗口收紧 `max_tokens`（保留 128 token 误差余量）。工具定义只构造/估算一次后复用。
- 新增 `internal/agent/context_opt003_test.go`：固定上下文 benchmark、工具定义预算断言、小窗口 no-HTTP over-window 回归、compact 判定和正常窗口输出上限回归。

## 验证

定向测试（全部退出码 0）：

```text
go test ./internal/agent -run '^TestOPT003|^TestToolDefs|^TestBuildContext|^TestPrompt' -count=3 -timeout=5m
go test ./internal/agent -run '^(TestBuildContextTrimsByTokenBudget|TestShrinkLargeToolMessages|TestEstimateTokensScripts|TestTokenCalibrationSmoothsAndClamps|TestEngineSendBaseline|TestEngineLoopWritesTurnLog|TestOPT003)' -count=3 -timeout=5m
```

`TestOPT003OutputBudgetIncludesTools` 记录：8k 窗口输入+工具约 6265 token，动态输出上限 1607，合计加 128 token 余量不超过 8000。`TestOPT003RejectsInputThatCannotFitWindowBeforeHTTP` 记录：固定提示无法容纳时请求数为 0，错误包含“上下文超出模型窗口”。

固定上下文 benchmark（同一 fixture，`-benchtime=100x -count=3`）摘录：

| 场景 | 修改前 | 修改后 | 解释 |
| --- | ---: | ---: | --- |
| 128k/8 turns `buildContext` | 3.82–4.18 ms/op；343 KB；577 allocs | 3.99–4.11 ms/op；375 KB；582 allocs | 预算修复增加少量计算/字段，未宣称提速 |
| 128k/160 turns `buildContext` | 4.23–4.43 ms/op；437 KB；578 allocs | 4.23–5.35 ms/op；468 KB；582 allocs | 受宿主调度漂移影响，不能归因性能收益 |
| 8k/8 turns `buildContext` | 5.62–5.88 ms/op；437 KB；780 allocs | 5.60–6.18 ms/op；454 KB；783 allocs | 小窗口会先构造完整提示再切 minimal，行为保持 |

OPT-001 同一 SSE fixture 的重新采样（当前修改后，3 组各 20 次）为 TextOnly 7.15–7.76 ms/op、ReadFile 18.31–18.88 ms/op；OPT-001 原始五组范围和本次范围不是同一采样计划，且宿主调度会漂移，不能据此声称 OPT-003 提速。

完整 `go test ./internal/agent -count=1` 在受限宿主机仍有既存失败（快照 rename Access denied、写入准入用例），与本改动无关；定向集合通过。未验证真实模型、WebView2、Win7 VM 或外部 CI。

## 回退与边界

修改前已记录目标源码 SHA256：`engine.go 44FEE3C95CA63F49958A4A38E098777A6F253C8989168B0F01A0C223FA23E4CC`、`compact.go 42DAA959A9B4604C0E34E3D48336FD1B83C8AC20B980C8198CC2FDBEFED19102`、`toolset.go 678E6CDB31C444027917FBAB5F30AECA6A0B22ABEEA78B3962D56AF0288B99BE`、`engine_model_turn.go 5C5FA7A3DA4A2752C00C37AD0060BE04253FFB73C5A293E33EBF462E9058312C`、`loop_state.go FB9310AB6623D5F717CABEDF525BFC234562554387417AD61D6EC840866F471C`。恢复时按文件核对 SHA，再从版本控制/手工反向补丁恢复；不要整仓覆盖其他 OPT 产物。当前改动未提交、未推送。

实际调用在 `callModelTurn` 中复用同一批工具定义和输入估算。若 tokenizer 校准比例严重偏离真实端点，仍应以端点返回的 usage/400 作为后续诊断依据。
