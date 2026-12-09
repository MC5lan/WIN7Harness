# 交接：插件第一阶段已实现并推送 PR，等待 CI 审批

> 写于 2026-12-09 22:21 ｜ 仓库：`C:\Users\zarak\Desktop\win7harness`（源工作区，非 Git 仓库）｜ PR 仓库：`C:\Users\zarak\Desktop\pr\WIN7Harness` ｜ 分支：`feat/plugin-m1` ｜ 状态：已完成待验收

## 一句话现状

SPEC-001~006 已实现并通过本地测试，代码已提交并推送到 Fork 的 `feat/plugin-m1`（提交 `94e7e60`，27 个文件，+2834/-5）。上游 PR 已创建，但 GitHub 显示 “1 workflow awaiting approval”，需要维护者批准后 CI 才会跑。PR 提交里**没有包含** `docs/plugin-spec.md` 与 `docs/decisions.md`。

## 下一步第一件事

1. 决定是否把文档补进 PR；若要补：
   ```powershell
   cd C:\Users\zarak\Desktop\pr\WIN7Harness
   Copy-Item C:\Users\zarak\Desktop\win7harness\docs\plugin-spec.md docs\plugin-spec.md -Force
   Copy-Item C:\Users\zarak\Desktop\win7harness\docs\decisions.md docs\decisions.md -Force
   git add docs
   git commit -m "docs: 补充插件规范与 ADR"
   git push
   ```
2. 若决定单独开文档 PR，则在现有 PR 下留言说明即可。

## 已完成（含证据）

| # | 做了什么 | 证据 |
| --- | --- | --- |
| 1 | 新增 `internal/plugin` 包：清单、SemVer、路径、安装/卸载、生命周期 | `internal/plugin/{manifest,semver,paths,install,lifecycle}.go` |
| 2 | 权限展示、安装/启用预览 | `internal/plugin/permissions.go`、`preview.go` |
| 3 | 作者签名与包哈希校验 | `internal/plugin/verify.go`、`InstallLocalWithOptions` |
| 4 | 配置模型：`PluginConfig`、`Config.Plugins`、`verified`、`pubkey_fp` | `internal/core/config_types.go`、`config_defaults.go`、`config_validate.go` |
| 5 | MCP 本地进程支持工作目录 | `core.MCPServer.Dir`、`internal/mcp/client.go` |
| 6 | 插件 MCP 合并、命名冲突、单插件失败隔离 | `internal/webchat/mcp_boot.go` `mcpSpecs` |
| 7 | 启停/卸载动作、运行态守卫、安装预览绑定 | `internal/webchat/plugin.go`、`webchat_windows.go` |
| 8 | 扩展页「工具插件」卡片：预览安装、权限确认、启停、卸载 | `internal/webchat/web/app.js` `renderPluginSection` |
| 9 | 单元与端到端测试 | `internal/plugin/*_test.go`、`internal/webchat/plugin_*_test.go` |
| 10 | 需求/架构/规范/ADR/14 张票据 | `docs/requirements.md`、`docs/architecture.md`、`docs/plugin-spec.md`、`docs/decisions.md`、`docs/specs/` |
| 11 | 代码提交并推送 Fork | `git log -1`：`94e7e60 新增了插件功能`；`git ls-remote origin feat/plugin-m1` 返回同一提交 |
| 12 | 上游 PR 已创建，等待 CI 审批 | 用户提供的 GitHub 截图：“1 workflow awaiting approval” |

测试结果（本次会话实际执行）：

- `go build ./...`：amd64、386 均通过。
- `go test ./internal/plugin ./internal/core ./internal/mcp ./internal/agent ./internal/webchat`：全部 `ok`。
- `go vet ./internal/plugin ./internal/webchat ./internal/core`：通过。
- `node internal\webchat\web\verify_ui.js`：77/0。
- `node scripts\audit_ui.js`：0 致命（2 条历史待确认：`send`、`probeEndpoint`）。
- 端到端：Python 最小 MCP 进程启动，`mcp_plugin_e2e-demo_echo` 注册，`Trust=external`，调用返回 `echo:hi`。
- `go test ./...`：仅 ST64「指挥台自签 HTTPS」失败，原因是本机主机名为中文“卡门卡斯特”，`x509` 无法编码为 IA5String；与插件改动无关。

## 待办

按顺序做，做完一条划掉一条。

- [ ] **把文档补进 PR 或单独开文档 PR** — 入口 `docs/plugin-spec.md`、`docs/decisions.md`；验证：PR 文件列表出现两份文档。
- [ ] **等待维护者批准 CI** — PR 页面 “Approve and run”；批准后检查 `go test` / 双架构构建结果。
- [ ] **实现 SPEC-007（索引读取、缓存、索引验签）** — 入口 `docs/specs/SPEC-007-market-index.md`；验证：`go test ./internal/plugin -run "Index|Cache|Offline"`。
- [ ] **实现 SPEC-010（外部运行时检测）** — 入口 `docs/specs/SPEC-010-runtime-detection.md`。
- [ ] **实现 SPEC-012（错误模型与可观测性）** — 入口 `docs/specs/SPEC-012-error-observability.md`。
- [ ] **SPEC-008/009/011** — 依赖 SPEC-007 完成，当前 `blocked`。
- [ ] **SPEC-014（Win7 双架构验证）** — 入口 `docs/specs/SPEC-014-win7-validation.md`。

## 关键决策

- 插件 = 独立 MCP 进程，不做进程内 `.dll`/`.so`。理由：Win7、静态单文件、双架构、崩溃隔离。见 `docs/decisions.md` ADR-001/002。
- 作者自签 + 索引固定公钥/哈希（ADR-003）；索引强制签名（ADR-013，Q1 已确认）。
- 运行中拒绝启停/卸载，不做热切换（ADR-005）。
- 权限采用声明式告知，不改造 sandbox（ADR-006）。
- 本地无签名安装允许，但标记“未验证来源”（SPEC-006）。

## 坑（不要重踩）

- 源工作区 `C:\Users\zarak\Desktop\win7harness` **不是 Git 仓库**，不要在这里 `git init` 后直接 push；应使用 `C:\Users\zarak\Desktop\pr\WIN7Harness`。
- `C:\Users\zarak\Desktop\pr` 只是外层目录，真正的仓库在 `pr\WIN7Harness`；在 `pr` 里执行 `git status` 会报 not a git repository。
- 之前的 `pr-win7harness` 是复制失败留下的半成品（只有 `internal/plugin`，没有 `.git`）。`Copy-Item` 不会自动创建目标父目录；复制前必须 `New-Item -ItemType Directory -Force -Path (Split-Path -Parent $to)`。
- 本机没有 Go；本次使用 `%TEMP%\opencode\go12014\go\bin\go.exe`（Go 1.20.14）。不要用 1.21+。
- Go 模块代理：`goproxy.cn` / `aliyun` 在本机出现 TLS handshake timeout；`https://goproxy.io,direct` 可用。
- PR 的 GitHub Actions 对 Fork 贡献者要求维护者手动批准；你无法自己批准。
- 全量 `go test ./...` 的 ST64 失败是中文主机名导致，不是代码问题。

## 外部状态

- 服务：无。
- 后台任务：无（之前的临时 `pr-win7harness` 克隆已终止）。
- PR 仓库：`C:\Users\zarak\Desktop\pr\WIN7Harness`，分支 `feat/plugin-m1`，工作区干净，已与 `origin` 同步。
- PR 状态：已创建；workflow 等待维护者批准；PR 编号/URL 未记录。
- 未提交改动：源工作区不是 Git 仓库，无法用 `git status` 表示；PR 仓库工作区干净。
- 依赖/凭据：无需额外密钥；GitHub 推送使用本机已有凭据。

## 验证命令

```powershell
# 1. 插件包测试
cd C:\Users\zarak\Desktop\win7harness
go test ./internal/plugin ./internal/core ./internal/mcp ./internal/agent ./internal/webchat

# 2. 双架构构建
$env:CGO_ENABLED="0"; $env:GOOS="windows"
$env:GOARCH="amd64"; go build ./...
$env:GOARCH="386";   go build ./...
Remove-Item Env:GOARCH

# 3. UI 静态检查
node internal\webchat\web\verify_ui.js
node scripts\audit_ui.js

# 4. 查看 PR 提交内容
cd C:\Users\zarak\Desktop\pr\WIN7Harness
git show --stat --oneline HEAD
```

## 事实 / 推断 / 未知

- **事实**：SPEC-001~006 状态为 `done`；SPEC-007/010/012 为 `ready`；008/009/011 为 `blocked`；013/014 为 `draft`。
- **事实**：PR 提交 `94e7e60` 只包含 `internal/` 下 27 个文件，不含 `docs/plugin-spec.md` 与 `docs/decisions.md`（`git show --stat` 可复核）。
- **事实**：Fork 分支 `feat/plugin-m1` 已推送到 `origin`，远端哈希与本地一致。
- **推断**：上游维护者尚未批准 CI，因此 PR checks 还没有结果。
- **未知**：PR 编号/URL；维护者是否接受把 `docs/specs` 一起入仓；上游 `main` 是否在 PR 基线之后有冲突。

## 相关文件

- `internal/plugin/` — 插件清单、安装、生命周期、权限、预览、验签。
- `internal/webchat/plugin.go` — 后端动作与运行态守卫。
- `internal/webchat/web/app.js` — 扩展页插件区域。
- `docs/plugin-spec.md` — 插件包/清单/签名/索引规范。
- `docs/specs/index.md` — 14 张票据与覆盖表。
- `C:\Users\zarak\Desktop\pr\WIN7Harness` — 已推送的 PR 仓库。
