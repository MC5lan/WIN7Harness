---
id: SPEC-015
title: 内置并启动独立 Chromium 109
status: done
priority: P1
depends-on: []
source:
  - docs/browser-core-requirements.md#FR-0.1
  - docs/browser-core-decisions.md#ADR-002
  - docs/browser-core-decisions.md#ADR-008
owner: unassigned
---

# SPEC-015: 内置并启动独立 Chromium 109

## 背景

M0 的第一个前提：Win7 上存在一个可被我们完全控制的浏览器进程。现有分发先例只有 WebView2（`scripts/fetch_webview2.ps1` / `stage_webview2.ps1` + `third_party/webview2`），不存在 Chromium 109 的获取、校验、落盘与启动代码。

## 范围

- 包含：
  - `scripts/fetch_chromium109.ps1`：下载 Chromium 109 指定 build，按 SHA256 校验，解压到 `third_party/chromium109/runtime/<rev>/<arch>/`
  - `scripts/stage_chromium109.ps1`：把 runtime 复制到 `dist/chromium109/<arch>/`（产物布局固定）
  - `third_party/chromium109/README.md`：版本、许可（Chromium BSD）、"109 冻结、无安全更新"披露
  - `.gitignore` 增加 `/third_party/chromium109/runtime/`
  - `internal/browser/chromium/resolve.go`：解析可执行文件路径（外部覆盖 > 内置）
  - `internal/browser/chromium/launch.go`：启动进程（headless、调试端口、独立 profile、退出清理）
- 不包含：`BrowserConfig.Engine` 接入（SPEC-018）、CDP 连接与协议能力（SPEC-016）、32 位 Chromium（ADR-008：官方无此产物）

## 验收标准

- [x] AC-1：`powershell -File scripts\fetch_chromium109.ps1 -Arch x64` 在无残留目录的机器上成功取得运行时，SHA256 不匹配时报错并退出非 0
- [x] AC-2：`powershell -File scripts\stage_chromium109.ps1 -Dist dist -Arch x64` 后 `dist\chromium109\x64\chrome.exe` 存在，且不再复制其它无关文件
- [x] AC-3：手工启动该 exe 加 `--remote-debugging-port=9222` 后，`GET http://127.0.0.1:9222/json/version` 返回 200 且 `Browser` 字段以 `Chrome/109.` 开头
- [x] AC-4：`chromium.Launch` 返回端口与 ws 调试地址，`Close` 后进程退出、profile 目录可删除（无文件占用）
- [x] AC-5：`BrowserConfig.ExecutablePath` 指向其它 chrome 时优先使用该路径（单测覆盖解析顺序）
- [x] AC-6：`go build ./...` 与 `GOARCH=386 go build ./...` 通过

## 技术说明

- 版本固定为 `109.0.5414.120`（待 Q1 确认），版本号只出现在 `scripts/fetch_chromium109.ps1` 与 `third_party/chromium109/README.md` 各一处。
- 启动参数基线：`--user-data-dir=<profile> --remote-debugging-port=<port> --no-first-run --no-default-browser-check --disable-background-networking --disable-sync`；headless 参数形式待 AC-3 实测后固定。
- 端口分配复用现有 `freeLocalPort()` 思路（`internal/browser/manager.go`），不要另写一份。
- 进程存活检测复用 `manager_windows.go` 的 `procHandle` 抽象或等价实现。

## 依赖与风险

- 依赖：无
- 风险：Chromium 109 的 headless 参数在 109 上版本差异较大；下载源可用性与体积（x64 约 150MB）；Win7 x86 内存限制未验证

## 验证方式

```powershell
powershell -File scripts\fetch_chromium109.ps1 -Arch x64
powershell -File scripts\stage_chromium109.ps1 -Dist dist -Arch x64
dist\chromium109\x64\chrome.exe --remote-debugging-port=9222 --user-data-dir=%TEMP%\w7h109 about:blank
curl http://127.0.0.1:9222/json/version
go test ./internal/browser/chromium/... -count=1
```

证据：`/json/version` 原始输出、`dist\chromium109` 目录树截图或 `Get-ChildItem -Recurse | Measure-Object` 输出，归档到 SPEC-016 的 ADR-001 证据小节。

## 实现记录

### 关键结论（推翻原计划的 part）

原技术说明写的是"版本固定为 `109.0.5414.120`"。实测后修正：

| 事实 | 结果 |
| :--- | :--- |
| 官方快照桶 `Win_x86` | **不存在**（`LAST_CHANGE` NoSuchKey、zip 全 404）→ 32 位 Win7 无 Chromium（ADR-008） |
| `Win_x64/1070525` 的 chrome.exe | `110.0.5415.0`——V8 分支号 10.9 不能用来判断里程碑 |
| `Win_x64/1070054` 的 chrome.exe | `109.0.5414.0`（M109 分支点 `1070088` 之前最后一个可用 x64 构建） |
| `109.0.5414.120/.121` | 是 Chrome stable 版本号；官方**不**提供对应独立 chromium 二进制 |

因此钉死 **revision 1070054 = 109.0.5414.0**，并在 fetch 脚本里加"版本必须是 109.*"的闸门，防止换 revision 时误钉成 110。

### 改动

| 文件 | 说明 |
| :--- | :--- |
| `scripts/fetch_chromium109.ps1` | 新增。下载官方快照 zip（缓存到 `runtime/.cache`，命中则不重下）、校验 SHA256（篡改即 throw）、`Expand-Archive`、**版本闸门**（chrome.exe FileVersion 必须 `109.*`）、落盘到 `runtime/<rev>/x64/`；`-Arch x86` 直接报错并指向 ADR-008 |
| `scripts/stage_chromium109.ps1` | 新增。`runtime/<rev>/x64` → `dist/chromium109/x64`；缺文件时提示先跑 fetch |
| `third_party/chromium109/README.md` | 新增。钉死表（revision/版本/大小/SHA256）、为什么是 109、布局、许可与合规、32 位策略 |
| `third_party/chromium109/LICENSE` | 新增。Chromium BSD-3-Clause 原文（随包必须保留） |
| `.gitignore` | 新增 `/third_party/chromium109/runtime/` |
| `internal/browser/chromium/resolve.go` | 新增。解析优先级：`ExecutablePath` > `WIN7H_CHROMIUM109_DIR` > 发布布局 `<exeDir>/chromium109/x64` > 仓库布局 `third_party/chromium109/runtime/<rev>/x64`（含扁平布局兼容）；`x86` 返回 `ErrUnsupportedArch`；未找到返回 `ErrNotFound` 且信息含 fetch 命令与 revision |
| `internal/browser/chromium/launch.go` | 新增。`Launch` 选空闲端口、自动 profile、`--headless`、**轮询 `/json/version` 直到就绪**（并检测进程早退，附 stderr 尾部）、`Close` 用 `taskkill /T /F` 杀进程树并清理自建 profile |
| `internal/browser/chromium/launch_windows.go` / `launch_other.go` | 新增。按平台区分终止策略（Windows 杀进程树，避免渲染器孤儿） |
| `internal/browser/chromium/resolve_test.go` | 新增。7 个优先级子测试 + x86 拒绝 + 未找到文案 + 仓库根自检 + 启动参数断言 + Describe |
| `internal/browser/chromium/launch_test.go` | 新增（windows）。真实启动 109：断言版本 `Chrome/109.`、Close 后端口不可连、自动 profile 被清理；缺失运行时自动 `Skip` |
| `docs/browser-core-decisions.md` | ADR-001 证据小节回填实测；ADR-002 更新钉死值与解析顺序；新增 **ADR-008**（32 位走 WebView2） |
| `docs/browser-core-requirements.md` | FR-0.1 与 NFR-3 明确 x64/x86 分工；Q1/Q2 标记关闭 |
| `docs/browser-core-implementation-path.md` | M0-01 改为 revision 1070054 + 版本闸门 + 32 位说明 |
| `THIRD_PARTY_NOTICES.md` | 新增 Chromium 109 独立运行时条目（来源、版本、SHA256、许可、x86 缺失、冻结提示） |

### 验证

| 命令 | 结果 |
| :--- | :--- |
| `powershell -File scripts\fetch_chromium109.ps1` | 成功；输出 `版本 109.0.5414.0；revision 1070054；SHA256 21796533…e19d` |
| 篡改缓存 zip 后再跑 fetch | 报 `SHA256 不匹配`（期望 vs 实际），恢复后哈希回到 `21796533…`（AC-1 负例） |
| `powershell -File scripts\stage_chromium109.ps1 -Dist dist` | `dist\chromium109\x64\chrome.exe` 存在，FileVersion `109.0.5414.0`（AC-2） |
| 手工 headless 启动 + `GET /json/version` | 200，`Browser=HeadlessChrome/109.0.5414.0`、`Protocol-Version=1.3`（AC-3） |
| `go test ./internal/browser/chromium/... -count=1` | `ok`；真实启动耗时 1.1s，Close 后端口不可连、自动 profile 已删除（AC-4） |
| `go test` 中 `TestResolvePrecedence` 等 | 7 个优先级子用例全过（AC-5） |
| `go build ./...` | exit 0 |
| `GOARCH=386 go build ./...` | exit 0（AC-6） |
| `go vet ./internal/browser/chromium/...` | exit 0 |
| `gofmt -l internal/browser/chromium` | 空 |
| `python scripts/check.py` | `forbidden 检查通过` |
| `git check-ignore -v third_party/chromium109/runtime/…` | 命中 `.gitignore:60`，运行时不入库 |

### 与票据原文的偏差（已记录，不改验收标准）

1. **版本号**：从 `109.0.5414.120` 改为 `109.0.5414.0`（revision 1070054）——官方不提供 stable 109 的独立 chromium 二进制。
2. **x86**：不提供，走 WebView2（ADR-008）。
3. **错误值**：用 `chromium.ErrNotFound` / `ErrUnsupportedArch`，而不是 `ErrChromium109NotFound`；S18 接入 `BrowserConfig` 时直接复用这两个。
4. **额外能力**：增加了 `WIN7H_CHROMIUM109_DIR` 环境变量覆盖（测试/内网布署用），优先级低于 `ExecutablePath`、高于发布布局。
5. **`freeLocalPort` 复用**：没有复用 `manager.go` 里的同名函数（它是包内私有的），在 `chromium` 包内实现了等价 `freePort()`；两处都在 20 行以内，暂不抽象，M2 统一进程管理时再合并。

### CI

未改动 `.github/workflows/`：本票据的验证命令是 `go build ./...`（双架构）与 `go test ./internal/browser/chromium/...`，都已被 `ci.yml` 的 `build` 与 `test` job 覆盖；真实启动测试在没有运行时的机器上自动 `Skip`，不会让 CI 变红。本地校验通过，**未在 GitHub 实际运行**。

### 未决问题

- [x] Q1：精确 build 号 → 已定 revision 1070054 / 109.0.5414.0
- [x] Q2：x86 是否单独发布 → 不发布（ADR-008）
- [ ] headless 使用 `--headless`（旧模式）：实测可用；`--headless=new` 在 109 上未验证，暂不切换。
- [ ] Win7 真机启动仍未跑（release gate，用户侧执行 `scripts\win7_validation.ps1 -BrowserSmoke`，见 SPEC-019）
- [ ] 进程树清理用 `taskkill`：若后续发现残留，M2 统一到 Job Object
