---
id: SPEC-031
title: WASM 插件运行时与能力沙箱
status: draft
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

当前插件是 MCP stdio 子进程，以当前用户权限运行；`permissions` 只做告知，Win7 上没有 AppContainer，宿主无法可靠限制文件/网络/注册表。若要做到“能力白名单、内存/超时限制”的强隔离，WASM 是唯一现实的架构方向。运行时已选定 wazero v1.6.0（ADR-014），能力沙箱与显式能力函数已有实验性实现（见下方 Spike 结果与 `docs/plugin-spec.md` §14）；指令级燃料上限与验收收口未完成，本票仍为 draft。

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
- **仍未实现**：指令级燃料计数（wazero v1.6 没有 fuel API，纯计算仍靠内存上限 + 墙钟超时终止）；写前备份尚未接入会话 `/undo` 快照（宿主进程拿不到 session ID）；WASM 插件默认仍无文件/网络/环境能力。

## 验收标准（草案）

- [ ] AC-1：模块校验失败、导入未允许的函数、超过内存/燃料/时间上限时被拒绝，主程序不崩溃。
- [x] AC-2：默认模块不能读文件、联网、读环境变量；只有显式能力函数可用。
- [ ] AC-3：`read_file`/`write_file` 能力复用现有路径守卫、权限确认和快照。
- [ ] AC-4：amd64/386 Win7 SP1 上启动、调用、超时终止、退出清理均通过。
- [ ] AC-5：同一套安装/签名/索引/启停/卸载流程可管理 WASM 插件与 MCP 插件。
- [ ] AC-6：二进制体积、启动时间、内存有基线，并写进验证文档。
- [x] AC-7：不新增 CGO；新增依赖通过 depguard 与 ADR。

## 安全边界

- WASM 沙箱只限制模块代码；宿主函数若过宽（例如任意 `run_command`）等于没有沙箱。
- 仍需防侧信道、资源耗尽、恶意输出与供应链攻击。
- Win7 没有现代缓解措施；不要把 WASM 当作操作系统级隔离。

## 未决问题

- [ ] 选哪个运行时？许可证、Go 1.20、386、Win7 兼容性要先确认。
- [ ] 是否允许 WASI 的子集（例如只读 stdin/stdout）？
- [ ] 清单如何区分 `mcp` 与 `wasm` runtime？
- [ ] 性能/体积预算上限。
- [ ] 旧 MCP 插件是否长期保留？计划保留。
