# PR 发布文档：feat/plugin-m2（插件生态 M1+M2 落地 + WebUI 体验修复）

> 用途：本文件是这次 PR 的**提交说明底稿**。正文直接对应 `.github/pull_request_template.md` 的每个小节，
> 复制过去后把 `<!-- ... -->` 占位替换成你机器上的真实输出即可。
> 生成时间：2026-12-10 · 基线：`origin/main`（fdd8c5d，2026-12-07）

---

## 0. 基本信息

| 项 | 值 |
| --- | --- |
| 源分支 | `feat/plugin-m2` |
| 目标分支 | `main` |
| 基线 commit | `fdd8c5d Update 开发者留言（入仓必看）` |
| 提交数 | 20 |
| 变更规模 | 91 个文件，+10212 / −96 |
| 新增文件 | 56 |
| 新增第三方依赖 | 无（`go.mod` / `go.sum` 零 diff） |
| 触碰红线文件 | 无（`.gitattributes`、`internal/win32/`、`go.mod` 均未改动） |

核对命令：

```powershell
git rev-list --count origin/main..HEAD
git diff --stat origin/main...HEAD
git diff --name-status origin/main...HEAD -- .gitattributes internal/win32 go.mod go.sum   # 必须为空
```

---

## 1. 变更说明（PR 正文第一段）

一句话：**在 Win7 约束下补齐插件生态的运行时与市场链路（SPEC-001~008），并修掉一组 WebUI 会话/流式体验问题。**

拆成两件事看（PR 会因此偏大，可按需拆成两个 PR，见 §8）：

1. **插件生态 M1+M2**：清单/安装/签名校验/权限确认/MCP 接入/生命周期守卫 → 市场索引（缓存+验签）→ 市场浏览、搜索、一键安装。
2. **WebUI 修复**：附件选择失效、流式空闲超时误杀、切换会话丢正文、会话拖动排序。

---

## 2. 变更类型

- [x] `feat` 新功能（插件运行时 + 插件市场）
- [x] `fix` 修复（WebUI 附件 / 流式 / 会话切换）
- [x] `docs` 文档（需求、规范、ADR、SPEC 票据、README/GUIDE）

> 模板要求"一个 PR 只做一件事"。若坚持单 PR 提交，请在正文显式说明为什么合并（两条链路共用 `internal/plugin` 的 manifest/semver/verify 基础件，拆开会产生重复编译与冲突）。

---

## 3. 变更范围（按模块）

### 3.1 插件运行时（`internal/plugin/`，新增 23 个 .go：12 实现 + 11 测试）

| 文件 | 作用 | 对应票据 |
| --- | --- | --- |
| `manifest.go` | 插件清单解析与严格校验、未知字段策略 | SPEC-001 |
| `install.go` / `preview.go` | ZIP 安全解包、版本化目录、原子落盘、安装预览数据 | SPEC-002 / SPEC-005 |
| `verify.go` | Ed25519 签名 + 整包 SHA256 校验 | SPEC-006 |
| `permissions.go` | 权限声明到人类可读的确认项 | SPEC-005 |
| `lifecycle.go` | 运行中拒绝启用/卸载/升级 | SPEC-004 |
| `runtime.go` | 外部运行时只检测不安装 | SPEC-010（支撑件） |
| `semver.go` | 版本比较与约束求解 | SPEC-007/009 共用 |
| `index.go` | 索引结构、条件请求、缓存、验签、SemVer 选版、离线回退 | SPEC-007 |
| `deps.go` | 依赖解析、卸载守卫、升级影响面 | SPEC-009（支撑件） |
| `errors.go` | 阶段化错误模型、脱敏、日志收敛 | SPEC-012（支撑件） |
| `paths.go` | `plugins/` 目录布局 | 基础设施 |

关键设计（与 ADR 对齐）：`ADR-001` 独立 MCP 子进程、`ADR-003` 作者自签+索引固定公钥、`ADR-004` 版本化目录+原子落盘、`ADR-005` 运行中拒绝生命周期操作、`ADR-006` 权限是声明式告知不是沙箱、`ADR-008` 不做后台静默更新、`ADR-013` 市场索引强制签名。

### 3.2 市场链路（`internal/webchat/`）

- `plugin.go`：扩展页的本地安装/启用/卸载/确认预览绑定。
- `plugin_market.go`：市场视图缓存、异步刷新、索引地址与私有源公钥保存/恢复默认、安装预览、异步下载→校验→装、进度事件。
- 新增绑定：`pluginPreview`、`pluginEnablePreview`、`pluginInstallLocal`、`pluginToggle`、`pluginUninstall`、`pluginMarketRefresh`、`pluginIndexSave`、`pluginIndexReset`、`pluginMarketPreview`、`pluginMarketInstall`。
- 新增事件：`pluginMarketChanged`、`pluginInstallProgress`、`pluginInstallDone`。
- 前端：`web/app.js` 扩展页新增「插件市场」卡片；`web/app.css`、`web/index.html` 配套。

### 3.3 配置模型（`internal/core/`）

新增 `Config.Plugins []PluginConfig`、`PluginIndexURL string`、`PluginIndexKeys []PluginIndexKey`，并在 `config_validate.go` 做归一化（`official` 键保留、非法公钥拒绝）。

### 3.4 会话与流式修复（`internal/agent`、`internal/llm`、`internal/webchat`）

- `internal/llm/client.go` / `retry.go` / `resume.go`：区分首包超时与中途静默超时，持续吐字的慢速流不再被总超时误杀；5xx/504 文案可读。
- `internal/agent/*`：错误友好化、统计口径、状态恢复。
- `internal/webchat/session.go` / `webchat_windows.go`：切换会话恢复已生成正文与思考内容。
- `internal/webchat/attachments.go`：回形针与资料库导入的文件选择恢复可用。
- `internal/webchat/reorder.go` / `sessionorder.go`：侧栏拖动排序，持久化到 `%LOCALAPPDATA%\Win7Harness\session-order.json`，新会话仍置顶。

### 3.5 文档

- 新增 `docs/requirements.md`、`docs/plugin-spec.md`、`docs/decisions.md`（ADR-001~013）、`docs/specs/SPEC-001~014` + `docs/specs/index.md` 追踪表、`docs/summary/2026-12-09-2221-plugin-m1-handoff.md`。
- 更新 `README.md` / `README.en.md` / `GUIDE.md` / `docs/webview2-ui.md` / `CHANGELOG.md`。

---

## 4. 红线自查（逐项勾选，勾之前先跑对应命令）

- [x] **Go 1.20.14，`go.mod` 的 `go 1.20` 未改** — `git diff origin/main...HEAD -- go.mod` 为空
- [x] **`CGO_ENABLED=0`** — 全部构建命令显式设置
- [ ] **amd64 与 386 都能编译** — 待本地/CI 复跑（见 §6）
- [x] **无新增系统级运行时依赖；WebView2 仅使用随包 Fixed 109** — 未引入新 DLL/运行时
- [x] **只使用 Win7 SP1 存在的 Win32 API** — `internal/win32/` 零 diff
- [x] **未新增第三方依赖** — `go.mod`/`go.sum` 零 diff，`go run ./cmd/depguard` 需复跑确认
- [x] **未改 `.gitattributes` 行尾规则** — 零 diff
- [x] **未改更新签名 payload 结构** — `core.canonicalManifestPayload` 未触碰

> 注意事项：新增文件都是 `.go`/`.md`/`.js`/`.json`，按 `.gitattributes` 走 LF；新增 `.ps1` 若以后补脚本，必须 CRLF。

---

## 5. 安全要点（Reviewer 重点）

1. **索引强制签名**：`index.sig.json` 的 Ed25519 验签 + `index_sha256` 固定；签名缺失、未知 `key_id`、验签失败一律拒绝使用该索引，仅在开发模式放行并在 UI 标记"未验证来源"。
2. **安装二次校验**：市场安装前固定索引给出的 SHA256 与作者公钥；下载完成后再次校验整包哈希、清单签名、索引 ID/版本一致性；任一步失败**不改变已安装版本**。
3. **ZIP 解包**：路径穿越、绝对路径、符号链接、超限条目均拒绝（见 `install.go` 与 `install_test.go`）。
4. **不写日志全文**：索引内容不进日志，只记条目数与耗时；错误经 `RedactSecrets`/`RedactURL` 脱敏。
5. **不启动静默联网**：只有打开市场页或用户点"检查"才发请求，超时 ≤10s，失败回退缓存并标记离线/过期。

---

## 6. 测试方式（贴真实命令与输出，不要写"已修复"）

> 当前开发机**没有安装 Go 工具链**（`go`/`gofmt` 不在 PATH，`C:\` 下也未找到），所以本文件里的输出栏必须由你在有 Go 1.20.14 的机器上补跑后粘贴。
> CI 会在 `pull_request` 上自动跑 `build (amd64)`、`build (386)`、`vet`、`test (ubuntu/windows)`、`selftest (windows)`、`meta`，但**不跑** Windows 本机的 PS 回归脚本。

### 6.1 必跑（CONTRIBUTING.md 门禁）

```powershell
gofmt -l .                                    # 期望：空输出
go run ./cmd/depguard                         # 期望：通过，依赖清单无新增
$env:GOOS="windows"; $env:CGO_ENABLED="0"
$env:GOARCH="amd64"; go build ./...
$env:GOARCH="386";   go build ./...
go vet -unsafeptr=false ./...
./scripts/vet.sh                             # 需要 bash（Git Bash / WSL），PowerShell 里直接跑会报错
go test ./... -count=1
python scripts/check.py
```

```text
<!-- 粘贴 go test ./... -count=1 的末尾输出与耗时 -->
```

### 6.2 本 PR 的核心用例（建议单独贴，说明覆盖点）

```powershell
go test ./internal/plugin -count=1 -v -run "Manifest|Install|Verify|Permission|Lifecycle|Semver|Index|Deps|Upgrade|Error"
go test ./internal/core   -count=1 -run "Plugin"
go test ./internal/webchat -count=1 -run "Plugin|PluginMarket|PluginIndex|Session|Reorder|Attachment"
go test ./internal/llm    -count=1 -run "Stream|Retry|Resume"
go test ./internal/agent  -count=1 -run "Friendly"
```

```text
<!-- 粘贴实际输出 -->
```

### 6.3 Windows 侧回归（CI 不覆盖，必须自己贴）

```powershell
powershell -ExecutionPolicy Bypass -File scripts\installer_regression.ps1

powershell -ExecutionPolicy Bypass -File scripts\webui_probe.ps1 `
  -Exe .\dist\WIN7Harness-amd64.exe `
  -Runtime .\dist\WebView2\109.0.1518.78\x64 `
  -ProbeHome $env:TEMP\win7h-probe `
  -Report $env:TEMP\win7h-probe\report.json
```

```text
<!-- 粘贴通过/失败结论与 report.json 的 summary -->
```

> 注意：`CONTRIBUTING.md` 里写的 `scripts\ui_regression.ps1` **在本仓不存在**（脚本已并入 `scripts\webui_probe.ps1` + `internal/webchat/web/test_probe.js`）。上面按实际存在的脚本写；顺手在 PR 里提一句文档过期，属加分项。

### 6.4 手工验收（建议逐条截图）

| # | 步骤 | 期望 |
| --- | --- | --- |
| 1 | 断网启动 → 打开扩展 → 插件市场 | 显示缓存或"离线/过期"标记，页面可用，不卡主界面 |
| 2 | 配置私有索引地址 + 公钥 → 保存并检查 | 返回条目数，列表出现插件 |
| 3 | 篡改 `index.sig.json` 公钥 | 拒绝使用，提示验签失败；开发模式才放行并标记未验证 |
| 4 | 预览 → 确认权限 → 安装 | 下载进度可见；安装后出现在已安装列表 |
| 5 | 安装中手动破坏 ZIP（改一个字节） | 报哈希失败，已安装版本不变 |
| 6 | 任务运行中点卸载 | 被拒绝并给出"运行中不可操作"提示 |
| 7 | 侧栏拖动会话 → 重启 | 顺序保持；新会话仍置顶 |
| 8 | 慢速流（长输出） | 不被总超时打断；真正静默超时有明确提示 |
| 9 | 切走再切回正在运行的会话 | 已生成正文与思考内容完整恢复 |
| 10 | 回形针 / 资料库导入 | 文件选择生效 |

---

## 7. UI 变更

有。截图清单：插件市场卡片（在线 + 离线空态）、安装进度、权限确认弹窗、会话拖动中与拖动后、慢速流超时提示。

UI 探针已扩展（`internal/webchat/web/test_probe.js`）：新增 `composer-attachment-input`、`plugin-market-entry`、`plugin-market-offline-empty`、`session-drag-enabled` 四项断言。

```text
<!-- 粘贴 webui_probe 输出中的新增断言结果 -->
```

---

## 8. 已知限制 / 风险（PR 里要主动写，别等 reviewer 问）

1. **SPEC-008 AC-5 未完成**：已安装插件有新版本时只显示"更新"标记，按钮禁用，等 SPEC-011 升级/回滚落地。
2. **票据状态与代码不完全对齐**：`SPEC-009`（依赖）、`SPEC-010`（运行时检测）、`SPEC-012`（错误模型）在 `docs/specs/index.md` 仍是 `ready`，但 `deps.go` / `runtime.go` / `errors.go` 已随本分支合入（作为市场安装的前置校验）。PR 描述必须写明"支撑件已合入，票据未收口"，否则会被质疑虚报完成度。
3. **Win7 SP1 实测（SPEC-014）未做**：CI 只做交叉编译 + PE 结构校验，真机启动、WebView2 Fixed 109、安装包回归仍需 Windows 7 环境验证。
4. **索引缓存过期策略**：当前"有缓存即可用，标记过期"，无强制 TTL。
5. **PR 体积**：91 文件 / +10212。如果维护者倾向小 PR，可按 §1 拆为「插件生态」与「WebUI 修复」两个 PR，拆分点是 `internal/plugin` + `internal/webchat/plugin*.go` + 文档 vs `internal/llm` + `internal/agent` + `internal/webchat/{reorder,sessionorder,attachments,session}.go`。

### 待补事项（提交前）

- [ ] **`CHANGELOG.md` 的 `[Unreleased]` 没有插件条目**：当前只写了流式/会话两类。插件是这次的主体功能，必须补一段（市场、安装、签名、权限、离线）。
- [ ] `docs/specs/index.md` 顶部状态说明与 SPEC-009/010/012 的 `status: ready` 保持一致，或在 PR 里说明为何代码先合。
- [ ] 若目标仓是 fork，PR 指向 `upstream:main` 而不是自己的 `origin:main`。

---

## 9. 回滚方案

- 纯新增能力，**默认关闭**：`Config.Plugins` 为空、`PluginIndexURL` 为空时不联网、不加载任何插件，行为等价于旧版本。
- 代码级回滚：`git revert` 本 PR 的合并提交即可；不涉及配置迁移，旧 `config.json` 未新增必填字段（新字段均 `omitempty`）。
- 数据级残留：`%LOCALAPPDATA%\Win7Harness\plugins\`、`session-order.json`、`webui-sessions` 为新增目录/文件，回滚后残留不影响启动，可手工删除。
- 更新签名 payload 结构未变，**不影响既有客户端自动更新链路**。

---

## 10. Reviewer 阅读顺序（建议写进 PR 正文）

1. `docs/requirements.md` + `docs/specs/index.md` → 看范围与追踪表
2. `docs/decisions.md` ADR-001~013 → 看为什么这么设计
3. `internal/plugin/manifest.go` → `verify.go` → `install.go` → `lifecycle.go`（安全主链路）
4. `internal/plugin/index.go`（验签 + 缓存 + 选版）
5. `internal/webchat/plugin_market.go`（下载→校验→装，最容易被攻的点）
6. `internal/llm/client.go`（流式超时语义变更）
7. `internal/webchat/reorder.go` + `sessionorder.go`（持久化与置顶规则）

---

## 11. 关联

- 票据：SPEC-001~008（done）、SPEC-009/010/012（支撑件已合入，票据未收口）、SPEC-011（blocked）、SPEC-013/014（draft）
- 需求：FR-1~FR-17、NFR-1~NFR-10（见 `docs/requirements.md`）
- ADR：ADR-001~ADR-013
- Issue：`<!-- Closes #___ -->`
