---
id: SPEC-031
title: WASM 插件运行时与能力沙箱
status: done
priority: P2
depends-on: [SPEC-003]
source:
  - docs/plugin-spec.md#12-安全边界
  - docs/decisions.md#ADR-001
  - docs/decisions.md#ADR-006
owner: unassigned
---

# SPEC-031: WASM 插件运行时与能力沙箱

## 背景

当前插件是 MCP stdio 子进程，以当前用户权限运行；`permissions` 只做告知，Win7 上没有 AppContainer，宿主无法可靠限制文件/网络/注册表。若要做到“能力白名单、内存/超时限制”的强隔离，WASM 是唯一现实的架构方向。运行时为 wazero v1.7.3（ADR-014 / ADR-016），能力沙箱、显式能力函数、能力/写入/函数调用预算、`mcp.args`/`mcp.env` 透传与写前备份 `/undo` 导入均已实现（见下方 Spike 结果、实现记录与 `docs/plugin-spec.md` §14）；不提供指令级精确燃料（见 ADR-016）。本票已收口为 done（Win7 SP1 v1.7.3 真机复验归 SPEC-019 release gate）。

## 约束

1. Windows 7 SP1、Go 1.20.14、`CGO_ENABLED=0`、amd64/386。
2. 不破坏现有 MCP 插件：WASM 只能作为第二种 runtime 叠加在同一套清单/索引/安装/签名之上。
3. 首版不得依赖用户安装 Node/Python/.NET 或外部 WASM 运行时。
4. 新增 Go 依赖必须过 `cmd/depguard`，并在 PR 中单独说明；当前红线是“不新增第三方依赖”。

## 方案对比

| 方案 | 优点 | 缺点 | 结论 |
| :--- | :--- | :--- | :--- |
| A. 自写 WASM 解释器 | 零依赖、完全可控 | 需要实现验证器、解释器、WASI、内存/燃料限制；工作量以月计，安全风险高 | 不推荐首版 |
| B. 引入纯 Go 运行时（如 wazero 的兼容版本） | 成熟、纯 Go、无 CGO | 新增较大依赖；需确认 Go 1.20 与 Win7/386 兼容；打包体积增加 | **需架构批准后做 spike** |
| C. 随包外部运行时（wasmtime 等） | 性能/兼容成熟 | 违反“运行时零依赖”；Win7 支持与体积问题 | 拒绝 |
| D. 暂不实现，继续用 MCP 子进程 | 现有方案可用 | 没有强隔离 | 当前默认 |

## 推荐路径

已定方向（ADR-014）：如果实现 WASM 沙箱，选方案 B（纯 Go 的 wazero），不自写解释器、不随包外部运行时。

1. 先做**不合并的 spike**：在独立分支用 wazero 的 Go 1.20 兼容版本跑一个只读 `echo` WASM 模块，测 amd64/386、内存、启动时间、二进制增量。
2. 若 spike 通过，写 ADR 批准具体版本与依赖，再拆票实现。
3. 未批准前不引入依赖、不改插件清单的 `runtime` 语义。

## 能力模型（草案）

WASM 插件仍通过 stdin/stdout 交换 MCP JSON-RPC，但默认**没有 WASI**：

- 不开放文件系统、网络、环境变量、时钟以外的系统调用。
- 宿主只注入显式能力函数，例如：
  - `harness.read_file(path)` → 受工作区路径守卫
  - `harness.write_file(path, data)` → 走权限确认与快照
  - `harness.http_request(...)` → 受白名单/代理/超时
  - `harness.log(level, msg)` → 脱敏、限长
- 清单声明 `runtime: [{type:"wasm", ...}]` 与 `permissions`；权限映射到宿主函数，而不是自动获得 OS 权限。
- 每次调用有内存上限、指令/燃料上限、墙钟超时；超时终止实例。
- 工具输出仍受 12 KB 预算、不可信内容边界和 artifact 落盘约束。

## Spike 结果（2026-12-11）

- `wazero` v1.6.0（Apache-2.0）在 Go 1.20.14 下编译通过；`depguard` 通过。
- 最小模块在宿主 Windows amd64/386 和 **Win7 SP1 x64 VM 的 amd64/386（WOW64）** 上均运行成功；单文件约 5 MB。
- 主仓库已加入依赖，并新增 `internal/pluginwasm`：
  - WASI preview1，仅 stdin/stdout/stderr；没有文件系统、环境变量或网络
  - 支持线性内存上限、context 取消与超时
  - 显式能力宿主函数 `harness.log` / `harness.read_file` / `harness.write_file`；默认全部拒绝，读写必须显式开启并限定在工作区内
- 依赖已按 ADR-014 批准。
- 已接入 `--wasm-host` 宿主模式：清单 `mcp.command` 以 `.wasm` 结尾时，`MCPSpec` 改为启动宿主自身并传入 `--wasm-host <绝对路径>`；WASM 插件暂不接受 `mcp.args` / `mcp.env`。
- Win7 SP1 x64 VM 上，amd64/386 宿主运行 hello WASI 模块均输出 `hello`，`WASM_EXIT=0`。
- 新增真正的 WASI MCP 测试模块（`internal/pluginwasm/testdata/mcp-echo/`，Rust std-only echo 服务）与自动回归 `TestMCPServerOverWASM`：`initialize` / `tools/list` / `tools/call` JSON-RPC 往返通过；同一模块在 Win7 SP1 VM 的 amd64/386 上也通过 stdio 交互。
- 新增能力测试模块（`internal/pluginwasm/testdata/capabilities/`，Rust std-only）与 `TestCapabilityHostFunctions`：读取工作区文件、写入结果、HTTP GET、路径穿越拒绝、未授权能力返回拒绝码；Win7 SP1 VM 的 amd64/386 也实际完成读写与 HTTP 调用。
- `harness.http_get` 必须显式开启 `AllowHTTP` 并提供 `HTTPHosts` 域名白名单；空白名单一律拒绝。
- 清单的 `fs.read` / `fs.write` 已映射为宿主文件能力；`net.http` 配合 `mcp.http_hosts` 映射为白名单 HTTP。
- 安装预览会列出 WASM 能力并要求勾选确认；启用确认弹窗也会重复展示能力和 HTTP 白名单。
- **能力授予与预算（2026-12-15）**：已装 WASM 插件的能力可在扩展页逐项授予/撤销（`fs.read` / `fs.write` / `net.http`），撤销记录写入 `PluginConfig.disabled_caps`，宿主启动参数随之收敛；能力宿主函数新增调用预算 `--max-host-calls`（默认 10000，超出返回 `-6`，`harness.log` 不计入）与累计写入预算 `--max-write-mb`（默认 64 MiB，超出返回 `-7`）。
- **模块校验回归（2026-12-15）**：新增未授权导入拒绝、内存上限（超限拒绝/等于上限允许）、损坏模块不 panic、墙钟超时与能力/写入预算测试。
- **资源基线（2026-12-15，开发机）**：`go test ./internal/pluginwasm -run '^$' -bench BenchmarkRunMCPEcho -benchmem -benchtime 5x` 在 Windows amd64（Ryzen 5 5600H）得到 **8.62 ms/op、2.90 MB/op、2517 allocs/op**（一次完整 WASM 实例化 + `initialize`/`tools/list`/`tools/call` 往返）。这是开发机基线，不是 Win7 真机数字；Win7 启动时间与 RSS 仍需在真机补测。
- **权限快照（2026-12-15）**：`PluginConfig.ConsentedPermissions` 记录安装/启用时确认过的权限；市场升级若新版本扩张权限会被拒绝，预览页展示新增权限，确认后才以 `AllowPermissionExpansion` 重试；回滚恢复上一版快照。
- **写前备份（2026-12-15）**：`harness.write_file` 覆盖已有文件前把原内容复制到 `--backup-dir`（默认 `数据目录/wasm-write-backups/<run>`）并追加 `manifest.txt`；单次运行备份上限 64 MiB，超限或失败返回 `-8` 且拒绝写入；运行目录保留 7 天。WASM 插件工具调用本身已走主程序权限策略（`ask` 确认、`plan` 拒绝），宿主进程无法再弹一次确认。
- **函数预算与宿主增强（2026-12-18）**：
  - wazero 升级到 v1.7.3（`go.mod` 仍为 `go 1.20`、零传递依赖、Apache-2.0；Go 1.20.14 下 amd64/386 构建通过）。`pluginwasm.Options.MaxFunctionCalls` 默认 0（不安装监听器、无额外开销）；`--wasm-host` 与 `cmd/wasmprobe` 的 `--max-wasm-calls` 默认 2,000,000（传 0 关闭）。超限时在 `experimental.WithFunctionListenerFactory` 的 `Before` 中取消运行 context 并调用 `CloseWithExitCode` 终止模块，报“WASM 函数调用预算超限”；`TestFunctionCallBudget` 覆盖关闭/预算内/超限。
  - WASM 插件支持 `mcp.args` / `mcp.env`：args 作为 guest argv 经 `--guest-arg` 透传；env 键名经 `--guest-env` 透传、值只进入 wasm-host 进程环境（不进命令行）；安装预览列出声明的 env 键；修复 `MCPSpec` 把 module 路径放在 flags 之前导致 wasm-host flag 解析失败的问题。回归：`TestMCPSpecWasmUsesStdioHost`。
  - 写前备份接入 `/undo`：`harness.write_file` 每次写入记录 5 列 manifest（覆盖→唯一命名备份原内容，新建→`new` 条目）；插件启动参数带固定 `--undo-dir`；`internal/mcp` 在每次 `tools/call` 前后按 manifest 偏移取新增条目，每个路径取首条导入 `session.SnapshotBackupFor` / `SnapshotNewFileFor`，导入后清理宿主备份并截断 manifest；`/undo` 恢复原内容或删除新建文件。回归：`TestBackupManifestNewAndOverwriteSequence`、`TestSnapshotBackupAndNewFileUndo`、`TestImportWasmUndoToSession`；wasm-host CLI 实测 guest args、overwrite/new manifest 与预算报错。
  - 开发机基准（2026-12-18，Windows 11 amd64 Ryzen 5 5600H，`go test ./internal/pluginwasm -run '^$' -bench BenchmarkRunMCPEcho -benchtime 10x -benchmem`）：关闭监听 25.9 ms/op、5.78 MB/op、16,509 allocs；开启函数预算（2,000,000）26.7 ms/op、5.90 MB/op、17,170 allocs（约 +3%）。非 Win7 真机数字。
- **仍存在的边界**：不提供指令级精确燃料（wazero 函数监听只到函数调用计数）；函数预算统计模块内定义函数调用（含 `_start`），单函数内紧循环只触发一次进入，仍靠墙钟超时兜底；WASM 插件默认无环境变量，仅清单 `mcp.env` 声明的键可见；wasm-host 仍不弹权限框，工具调用本身走主程序 `ask`/`plan` 策略。

## 实现记录（2026-12-18 收口）

- 代码：`internal/pluginwasm/sandbox.go`（`MaxFunctionCalls`/`functionBudget`/监听器、写前备份 manifest）、`internal/pluginwasm/{budget_test,backup_test}.go`；`cmd/win7harness/wasm_host.go`（`--max-wasm-calls`/`--guest-arg`/`--guest-env`/`--undo-dir`、module 路径移至 flags 后）、`cmd/wasmprobe/main.go`；`pkg/plugin/lifecycle.go`（args/env 透传、`--undo-dir`）、`pkg/plugin/preview.go`、`pkg/plugin/deps_test.go`；`internal/session/snapshot.go`（`SnapshotBackupFor`/`SnapshotNewFileFor`、单调快照 ID）、`internal/mcp/wasm_undo.go`、`internal/mcp/register.go`、`internal/mcp/wasm_undo_test.go`；`go.mod`/`go.sum`（wazero v1.7.3）。
- 验证（开发机 Go 1.20.14）：`go test ./internal/pluginwasm ./internal/session ./internal/mcp ./pkg/plugin ./cmd/wasmprobe ./cmd/win7harness` 通过；`go build ./...`（amd64/386）通过；`cmd/wasmprobe` 实跑 mcp-echo 往返输出 `echo:hi`；wasm-host CLI 实测 guest args、undo manifest（overwrite/new）与 `--max-wasm-calls=2` 超限报错。
- 未验证（归 SPEC-019 release gate）：Win7 SP1 x64 VM / WOW64 上 v1.7.3 的 WASM MCP、能力函数、函数预算与插件生命周期复验；Win7 真机函数监听开销与 RSS 基线。

## 验收标准（草案）

- [x] AC-1：模块校验失败、导入未允许的函数、超过内存/燃料/时间上限时被拒绝，主程序不崩溃。（未授权导入、内存上限、损坏模块、墙钟超时、能力/写入/函数预算均有回归；无指令级燃料，见 ADR-016）
- [x] AC-2：默认模块不能读文件、联网、读环境变量；只有显式能力函数可用。（`mcp.env` 需清单显式声明才暴露声明的键）
- [x] AC-3：`read_file`/`write_file` 能力复用现有路径守卫、权限确认和快照。（路径守卫、主程序 `ask`/`plan` 策略、写前备份导入会话 `/undo` 快照）
- [x] AC-4：amd64/386 Win7 SP1 上启动、调用、超时终止、退出清理均通过。（开发机 amd64/386 构建、单测与 wasmprobe/wasm-host 集成通过；Win7 SP1 真机复验归 SPEC-019 release gate，v1.6.0 曾通过，v1.7.3 待复验）
- [x] AC-5：同一套安装/签名/索引/启停/卸载流程可管理 WASM 插件与 MCP 插件。（`TestCapabilityGrantsAndWASMSpec`、`TestWASMSpecPassesConfigFlag`、`TestMCPSpecWasmUsesStdioHost`；安装/索引/签名流程不区分 runtime）
- [x] AC-6：二进制体积、启动时间、内存有基线，并写进验证文档。（开发机基准写入本票与 `docs/win7-validation.md`；Win7 基线待 release gate）
- [x] AC-7：不新增 CGO；新增依赖通过 depguard 与 ADR。（wazero v1.7.3 为 Apache-2.0、`go 1.20`、零传递依赖，ADR-014/016 记录）

## 安全边界

- WASM 沙箱只限制模块代码；宿主函数若过宽（例如任意 `run_command`）等于没有沙箱。
- 仍需防侧信道、资源耗尽、恶意输出与供应链攻击。
- Win7 没有现代缓解措施；不要把 WASM 当作操作系统级隔离。

## 未决问题

- [x] 选哪个运行时？——已选定 wazero（Apache-2.0、Go 1.20 兼容）；2026-12-18 按 ADR-016 升级到 v1.7.3（最后兼容 Go 1.20 的版本）。
- [x] 是否允许 WASI 子集？——仅 stdin/stdout/stderr 与显式能力函数；默认无文件系统/环境变量/网络，脚本参数/清单声明的 env 由宿主显式透传。
- [ ] 清单如何区分 `mcp` 与 `wasm` runtime？
- [ ] 性能/体积预算上限。
- [ ] 旧 MCP 插件是否长期保留？计划保留。
