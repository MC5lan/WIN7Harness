<p align="center">
  <img src="assets/banner-v3.png" alt="WIN7 Harness — a coding agent for Windows 7" width="100%">
</p>

<p align="center">
  <img alt="Windows 7 SP1" src="https://img.shields.io/badge/Windows-7%20SP1-0078D6?style=flat-square&logo=windows">
  <img alt="Go 1.20.14" src="https://img.shields.io/badge/Go-1.20.14-00ADD8?style=flat-square&logo=go">
  <img alt="Latest release" src="https://img.shields.io/github/v/release/MC5lan/WIN7Harness?style=flat-square&color=E0663B">
  <img alt="CI" src="https://github.com/MC5lan/WIN7Harness/actions/workflows/ci.yml/badge.svg">
  <img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-blue?style=flat-square">
  <a href="https://gitee.com/mc5lan/WIN7Harness"><img alt="Gitee mirror" src="https://img.shields.io/badge/Gitee-mirror-C71D23?style=flat-square&logo=gitee"></a>
</p>

<p align="center">
  <b>A modern local AI coding agent for Windows 7 SP1.</b><br>
  Static Go core + bundled WebView2 Fixed 109 UI. No system Evergreen, .NET or Electron required.<br>
  Separate 32-bit and 64-bit installers; one file per architecture.
</p>

<p align="center">
  <a href="GUIDE.md"><b>📖 Full user guide (Chinese)</b></a> · every feature, setting, limit and troubleshooting step
</p>

> [!NOTE]
> **Status: v3.6.0, actively maintained.** Chinese is the primary documentation language. MIT licensed; commercial use is allowed under the license.
> **Start here: [full user guide (Chinese)](GUIDE.md)** — every feature, parameter, limit and troubleshooting step.

---

## Download

### GitHub (recommended, single file)

| Platform | Installer | Portable |
| :--- | :--- | :--- |
| **Windows 7 x64** | [`WIN7Harness-v3.6.0-amd64-Setup.exe`](https://github.com/MC5lan/WIN7Harness/releases/latest/download/WIN7Harness-v3.6.0-amd64-Setup.exe) (~151 MB) | [`...-amd64-win7.zip`](https://github.com/MC5lan/WIN7Harness/releases/latest/download/WIN7Harness-v3.6.0-amd64-win7.zip) |
| **Windows 7 x86** | [`WIN7Harness-v3.6.0-386-Setup.exe`](https://github.com/MC5lan/WIN7Harness/releases/latest/download/WIN7Harness-v3.6.0-386-Setup.exe) (~137 MB) | [`...-386-win7.zip`](https://github.com/MC5lan/WIN7Harness/releases/latest/download/WIN7Harness-v3.6.0-386-win7.zip) |

Each installer contains only the matching EXE and WebView2 runtime. There is no combined dual-architecture package.

### Gitee (China code mirror)

The Gitee repository mirrors the source and the `v3.6.0` tag. Large release attachments remain on GitHub because Gitee limits each attachment to 100 MB.

- [Gitee mirror](https://gitee.com/mc5lan/WIN7Harness)
- [GitHub Release v3.6.0](https://github.com/MC5lan/WIN7Harness/releases/tag/v3.6.0)

> Source, version and license match GitHub. Large assets are split and mirrored by the `Sync Gitee Release` workflow; it can also be triggered manually for any tag.

---

## What's new in v3.6.0: the workspace release

- **Workspace groups**: sessions are grouped by local directories; the composer picker can search, create groups, or pick a folder; switching a group switches the working directory and restores it when reopening a session.
- **Composer helpers**: `@` references files/sessions/skills/knowledge documents/commands; `/` opens built-in and custom commands; attachments support drag-drop/paste/images.
- **Scheduled tasks and directory watches**: create, run now, pause/delete; an isolated engine runs in the background without interrupting chats; missed windows are caught up once; failures appear in notifications and run history.
- **Knowledge base**: import UTF-8/GBK text, Markdown and code; dedupe, full-text search, view/delete; `@知识库` injects document text on demand.
- **Assistants and experts**: built-in skills as assistants, custom skills as experts, `.harness/agents` subagents and MCP connectors in one page; create/delete subagents there.
- **Task board**: a top-bar drawer shows `todo_write` items, progress, current phase, running subagents and goal status.
- **Deep research**: quick/standard/deep modes; background search, fetch, cross-check, cited Markdown reports, offline HTML export.
- **Window/UI**: default fullscreen and F11 toggle, close-to-tray, answer copy, double-click rename/send, `Ctrl+S`, refreshed copy/typography.
- **Fixes**: binding/function name collisions that broke open directory/delete/export; diagnostics button ID; usage status line.
- **Docs**: full Chinese [GUIDE.md](GUIDE.md) shipped in installers and portable ZIPs.

> Validation: `go test ./...`; UI static check 69/0; binding audit 0 fatal; WebView2 Fixed 109 UI probe **215/215** on amd64 and **215/215** on 386 WOW64. **Verified on a real Win7 SP1 VM**: both architectures passed 75/0/2 selftest and 215/215 UI probe; see [2026-12-06 Win7 validation](docs/win7-validation-20261206-v360.md).

## What's new in v3.5.0: MCP wiring and sandbox hardening

- **MCP actually boots**: configured MCP servers connect at startup, on settings save, on template install and via the new Reconnect MCP button; the extensions page shows status/errors.
- **Sandbox covers MCP / LSP**: restricted-token logic moved to `internal/sandbox` and shared by commands, background tasks, MCP and LSP.
- **restricted by default**: new configs strip max privileges; `low` stays read-only and `off` remains the compatibility mode.
- **Live-model eval**: A03 runs only with explicit `go run ./cmd/evalrun -model` and a configured endpoint/key; it incurs real cost and is skipped by default/CI.
- **Boundaries remain clear**: no AppContainer, ACL tightening or egress control. Job Objects now cap memory, process count and total CPU time, but Win7 has no CPU rate control.
- UI probe adds MCP reconnect checks; host smoke is **130/130**.

## What's new in v3.4.1: proper Markdown rendering

- Fenced code blocks (``` and ~~~) with language label, preserved whitespace and horizontal scrolling.
- Block syntax: headings, ordered/unordered lists, blockquotes, horizontal rules and tables.
- Inline syntax: bold, italic, strikethrough, inline code and http(s) links.
- Safe rendering: builds DOM with `textContent`; model output is never treated as HTML. Links are limited to http(s).
- Streaming still batches deltas every 40ms, preserving auto-scroll and long-answer behavior.
- UI probe adds code-block/heading/table checks; host smoke is **129/129**.

## What's new in v3.4.0: agent-level eval

The previous 41 base cases mostly checked individual tools. v3.4.0 adds real agent-loop scenarios:

- **A01 build from scratch**: a scripted local OpenAI-compatible endpoint drives the Agent to create `go.mod`, `hello.go` and a test file, run `go test ./...`, then external verification checks the workspace.
- **A02 fix a failing test**: the Agent reads a deliberately broken Go file, edits it, runs tests, and an independent verifier confirms the result.
- **No external model**: the mock endpoint runs in-process; no API key or network required, so CI can run it deterministically.
- **Failure attribution**: reports distinguish `tool`, `agent` and `timeout` failures instead of treating every red case as “the model is bad”.
- **Report upgrade**: `evalrun` prints base / agent / model pass@1. Current **offline suite: 43 cases (41 base + 2 scripted agent), 100%, ~21s**; live model A03 is not part of that 100%.

## What's new in v3.3.0: drag, drop and paste attachments

- Drag images, text, logs and code files from Explorer into the composer; the input highlights during drag.
- Paste screenshots/images with `Ctrl+V`, or use the new paperclip button to pick multiple files.
- Attachments appear as removable chips with thumbnail, name and size.
- PNG/JPEG/GIF/BMP images use the multimodal path (up to 4 per message).
- UTF-8 text up to 256 KB is inlined as `<attachment>` blocks; other files are saved locally and the model gets a path for tool-based reading.
- Limits: 8 MB per file, 8 files per drop, 16 MB total. Attachments stay under `%LOCALAPPDATA%\Win7Harness\attachments\<session>` and are never uploaded automatically.
- The UI probe now performs a real synthetic drop and checks for the attachment chip; host smoke is **128/128**.
- Settings/automation now hide the sidebar toggle when there is no sidebar target; the settings gear is a real button that returns to Model & Context.

## What's new in v3.2.0: crash diagnostics that close the loop

- **Local minidumps**: Windows crashes now write a text report plus a `.dmp` under `data/crash/`, using the system `MiniDumpWriteDump` API with no Win8+ dependency.
- **One-click diagnostic bundle**: Settings → Notifications → Crash reports → Export diagnostics. The zip opens in `%LOCALAPPDATA%\Win7Harness\exports`.
- **Privacy by default**: redacted config, logs, selftest results and the latest crash report; minidump is optional and **never uploaded automatically**.
- **Visible feedback**: success shows the zip path, failure shows the error. No more “I clicked and nothing happened”.
- **Win7 probe compatibility**: UTF-8 BOM and no PowerShell 3.0+ `Get-Content -Raw`; runs on Windows 7's built-in PowerShell 2.0.
- **Low maintenance cost**: no crash-ingest server; README, issue template, changelog and validation scripts are updated together.

```text
%LOCALAPPDATA%\Win7Harness\exports\harness-diag-<time>.zip
  crash.txt              latest crash report
  crash.dmp              optional minidump (may contain memory fragments)
  env.txt                OS, architecture, paths
  checks.txt             77-item selftest
  config.redacted.json  keys redacted
  logs.txt               recent logs
  sessions.txt           session file names/sizes only
  README.txt             privacy notes
```

HTTP upload is deliberately not implemented: there is no receiver, retention policy or rate limit yet. If added later, it must be explicit opt-in per upload and must default to excluding dumps.

---

## Iteration log: P0 → P4

Each step shipped with tests, CI or real Win7 VM evidence.

| Phase | Delivered | Verification | PR |
| :--- | :--- | :--- | :--- |
| **P0 baseline** | 41-case base eval, pass@1, token estimates, CommandContext cleanup | `go run ./cmd/evalrun`: 41/41, pass@1 100% | [#19](https://github.com/MC5lan/WIN7Harness/pull/19) |
| **P1 recovery** | Explicit agent state machine, turnlog phases, `/resume`, budget rounds, no-progress guard, output projection | Agent recovery tests | [#20](https://github.com/MC5lan/WIN7Harness/pull/20) |
| **UI rebuild** | WorkBuddy-style UI, full-window settings, collapsible tool rounds, session recovery flow | Frontend regression + UI probe | [#21](https://github.com/MC5lan/WIN7Harness/pull/21) |
| **P2 secure default** | Ask-by-default, read-only allowlist, dangerous-command rules, junction escape tests | Policy and command-boundary tests | [#22](https://github.com/MC5lan/WIN7Harness/pull/22) |
| **P3 distribution** | Removed v1 update signatures, docs entry, `selfcheck.bat`, frontend regression | Dual-arch CI + offline selftest | [#23](https://github.com/MC5lan/WIN7Harness/pull/23) |
| **core split** | Extracted `internal/update`, `internal/policy`, `internal/session` | Subpackage tests; lower core coupling | [#24](https://github.com/MC5lan/WIN7Harness/pull/24) [#25](https://github.com/MC5lan/WIN7Harness/pull/25) [#26](https://github.com/MC5lan/WIN7Harness/pull/26) |
| **Win7 validation** | Fixed toolCard SVG crash and PowerShell 2.0 probe issue; unified evidence | amd64/386 selftest **75/0/2**; UI **123/123** | [#27](https://github.com/MC5lan/WIN7Harness/pull/27) |
| **P4 observability** | Verifiable differentiation, two-week release cadence, known limitations | README/release process | [#28](https://github.com/MC5lan/WIN7Harness/pull/28) |
| **P4 minidump** | `MiniDumpWriteDump`, dump path in crash report, old dump cleanup | Go tests; Win7 build | [#29](https://github.com/MC5lan/WIN7Harness/pull/29) |
| **P4 bundle** | One-click zip, redacted config/logs/selftest, optional dump, auto-open folder | Core tests + frontend static checks | [#30](https://github.com/MC5lan/WIN7Harness/pull/30) |
| **P4 polish** | Export feedback, Win7 probe compatibility, README/issue template, changelog | Host UI smoke **124/124**; CI green | [#31](https://github.com/MC5lan/WIN7Harness/pull/31) [#32](https://github.com/MC5lan/WIN7Harness/pull/32) |

The point: P0 made quality measurable, P1 made long sessions recoverable, P2 tightened defaults, P3 made distribution/self-check real, and P4 made crashes actionable for users without a backend.

---

## Verifiable differentiation

| Claim | How to verify |
| :--- | :--- |
| Runs on real Win7 SP1, not just cross-compiled | Win7 SP1 x64 VM: amd64/386 selftest **75 PASS / 0 FAIL / 2 SKIP**; see [2026-12-04 validation summary](docs/win7-validation-20261204.md) (v3.2.0–v3.5.0) |
| Bundled WebView2 Fixed 109, no Evergreen | Same VM: amd64/386 UI probe **123/123, 0 failures**; package contains `WebView2\109.0.1518.78\{x64|x86}` |
| 32/64-bit separate delivery | Separate Setup/ZIP; 386 tested under WOW64 on Win7 x64 |
| Ask-by-default command policy | `go test ./internal/policy` + `TestRunCommandUnknownRequiresConfirm` |
| Crash/interruption recovery | `/resume` rebuilds turnlog; `go test ./internal/agent -run TestRecover` |
| One-click crash evidence | Export bundle from Notifications; core test verifies zip contents; no auto-upload |
| Reproducible eval, not vibes | `go run ./cmd/evalrun`: offline 41 base + 2 scripted agent = 43 cases, base/agent pass@1 100%, ~21s; live model A03 is separate and not counted |
| No update downgrade | `latest.json` requires `signature_v2`; v1-only manifests are rejected |

Host UI smoke grew from **124** to **130** checks between v3.2.0 and v3.5.0. The archived Win7 baseline remains **123/123**; the new checks are offline and can be included in the next interactive Win7 run.

---

## Eval baseline

v3.1.2 established the fixed base eval; v3.4.0 added an agent layer; v3.5.0 adds an optional live-model layer:

| Layer | Cases | Runs by default | Counted in 43/100% | Notes |
| :--- | ---: | :--- | :--- | :--- |
| base | 41 | yes | yes | Toolchain: file I/O, patch, search, command boundaries, path guards |
| agent | 2 | yes | yes | Scripted local endpoint drives the real `Engine`; **not a live model** |
| model | 1 (A03) | no | no | Requires `-model` + endpoint/key; incurs real cost |

```bash
# CI / default local: offline suite, 41 base + 2 scripted agent = 43 cases
go run ./cmd/evalrun

# Optional: add the live-model case (requires configured endpoint/key, incurs cost)
go run ./cmd/evalrun -model
```

**Reporting rule**: quote this as “offline suite 43/43; live model not run”. The 43/100%
result covers tooling and the Agent loop, not end-to-end model capability; A03 is skipped
by default/CI and is not folded into that number.

**bench is the separate model-layer gate**: 22 Go fixtures. Its latest real Win7 SP1 VM
run was v2.1.0 (22/22, deepseek-flash, 258.2s, 2026-11-30). v3.5.0 was re-run on
2026-12-05 on local Windows (not a Win7 VM) with opencode-go / deepseek-v4.1-flash:
22/22, 1196.6s, ~992k tokens. Without `BENCH_BASE_URL` / `BENCH_API_KEY`, public CI only
validates baseline structure and the task set; it does not produce a model score.

---

## Quick start

1. Download the installer matching your Windows architecture.
2. Install for the current user, all users, or as a portable USB app.
3. Open Settings and configure Base URL, API key and model ID (or use a local model such as Ollama).
4. Choose a project directory; do not select the app directory or `data/`.
5. Ask the agent to inspect the project, make a change, or run tests.

Useful commands: `/help`, `/doctor`, `/status`, `/context`, `/model`, `/dir`, `/resume`, `/update`, `/selftest`; `Ctrl+K` opens the command palette. Full feature guide: **[GUIDE.md](GUIDE.md)**.

---

## Highlights

| Area | What you get |
| :--- | :--- |
| **Models** | Any OpenAI Chat Completions compatible endpoint: OpenCode Go, DeepSeek, Moonshot, GLM, Qwen, SiliconFlow, Ollama, LM Studio, vLLM, llama.cpp server. |
| **Agent** | Read/write/search files, run commands and tests, Git operations, patch review, long-term memory, bundled skills, MCP, subagents, parallel tasks. |
| **UI** | Bundled WebView2 Fixed 109; drag/drop/paste attachments, image thumbnails, warm-paper/dark/high-contrast themes, safe Markdown, emoji tool states, collapsible tool rounds, virtualized long sessions, full-window settings. |
| **Safety** | Permission modes, ask-by-default, high-risk confirmations, per-hunk diff review, DPAPI/password-encrypted API keys, SHA256 + Ed25519 update verification. |
| **Deployment** | Per-user/all-users install, portable USB mode, USB password, tray recent-task menu, single-instance activation. |
| **Operations** | 77-item selftest, `/doctor`, crash/hang dumps, one-click redacted diagnostics, usage/cost tracking, budget limits, auto verification, LSP/MCP isolation. |
| **Offline** | Local models need no cloud key. No telemetry; network access only to configured endpoints, update checks and remote MCP. |

---

## Crash diagnostics and privacy

- Uncaught panics write `data/crash/crash-*.txt` and, on Windows, a `crash-*.dmp`.
- The report records version, architecture, environment, recovery hints and dump path; it does not include chat text.
- Settings → Notifications → Crash reports → Export diagnostics creates a zip and opens `%LOCALAPPDATA%\Win7Harness\exports`.
- `crash.dmp` may contain process memory fragments. Share it only with trusted support and uncheck it when unnecessary.
- The app never uploads diagnostics automatically.
- Do not paste API keys, chat contents or the full `config.json` into a public issue.

---

## Architecture

```mermaid
flowchart LR
  UI["WebView2 Fixed 109 UI"]
  RT["Bundled WebView2 runtime"]
  CORE["Config · paths · storage"]
  SESSION["Sessions · turnlog · snapshots"]
  POLICY["Permissions · command risk"]
  UPDATE["Updates · signatures · rollback"]
  AGENT["Agent state machine"]
  TOOLS["28+ tools"]
  LLM["OpenAI-compatible endpoint"]
  FS["Files · Git · tests"]
  MCP["MCP · subagents"]

  RT --> UI
  UI --> AGENT
  AGENT --> TOOLS
  AGENT --> LLM
  CORE --> UI
  CORE --> SESSION
  SESSION --> AGENT
  POLICY --> AGENT
  UPDATE --> UI
  TOOLS --> FS
  TOOLS --> MCP
```

The static Go exe owns config, sessions, tools and the agent loop; WebView2 is only the UI. The recent core split moved updates, policy and sessions into focused packages with clearer test boundaries.

---

## Compatibility

| Environment | Status |
| :--- | :--- |
| Windows 7 SP1 x64 native | ✅ amd64 build, UI probe, selftest, tray and installer tested |
| Windows 7 SP1 x64 + WOW64 | ✅ 386 build, WebView2 x86, UI probe and selftest tested |
| Native 32-bit Windows 7 SP1 | ⚠️ Build and compatibility work done; native x86 VM not yet available |
| Windows 10 / 11 | ✅ Same binaries |

Suggested updates: KB2533623, KB4474419, KB4490628, KB3140245 (TLS / root certificates / updates).

---

## Install details

- Current user: `%LOCALAPPDATA%\Programs\Win7Harness`, no admin required.
- All users: `C:\Program Files\Win7Harness`, requires UAC.
- Config: `%APPDATA%\Win7Harness`.
- Sessions / logs / cache: `%LOCALAPPDATA%\Win7Harness`.
- Portable mode writes no registry entries; copy the entire directory, not just the EXE.
- The installer and portable package include `selfcheck.bat`; its Markdown/JSON report goes to `selftest-report\`.

---

## Upgrade and security

- Default update source: GitHub Releases + `SHA256SUMS.txt`; configurable repository owner/name.
- Signed `latest.json`: Ed25519 `signature_v2`, expiry, minimum version and SHA256 are verified.
- v3.x rejects v1-only manifests; no silent downgrade path.
- Updates are staged, not applied over a running EXE; failed installs roll back.
- No built-in telemetry; diagnostic bundles redact keys, URLs and MCP commands.
- Read [the threat model](docs/threat-model.md) and [known limitations](docs/known-limitations.md) before deploying in sensitive environments.

---

## Build and test

Requirements: **Go 1.20.14**, `rsrc.exe`, **Inno Setup 6.7.x** (Windows only), Windows PowerShell.

```powershell
go test ./...

powershell -ExecutionPolicy Bypass -File scripts\fetch_webview2.ps1
powershell -ExecutionPolicy Bypass -File build\build-release.ps1 -Test -WebView2

powershell -ExecutionPolicy Bypass -File scripts\installer_regression.ps1 -Arch amd64
.\dist\WIN7Harness-amd64.exe -selftest --offline
```

Win7 VM verification:

```powershell
powershell -ExecutionPolicy Bypass -File scripts\win7_validation.ps1 `
  -Exe dist\WIN7Harness-amd64.exe `
  -Selftest dist\selftest_run.exe `
  -OutDir D:\win7-validation\amd64

powershell -ExecutionPolicy Bypass -File scripts\win7_ui_probe.ps1 `
  -Exe dist\WIN7Harness-amd64.exe `
  -OutDir D:\win7-validation\ui
```

v3.6.0 current evidence: on a **real Win7 SP1 VM**, both amd64 and 386 passed selftest **75/0/2** and the WebView2 Fixed 109 UI probe **215/215**. Full record: [2026-12-06 Win7 validation](docs/win7-validation-20261206-v360.md); raw reports are under `docs/evidence-v3.6.0/`.

---

## Documentation

| Document | Contents |
| :--- | :--- |
| **[Full user guide (Chinese)](GUIDE.md)** | **Every feature, setting, limit, CLI flag and troubleshooting step** |
| [Chinese install notes](docs/使用说明.txt) | Commands, config, install and FAQ |
| [Architecture](docs/ARCHITECTURE.md) | Layers, agent state machine, tools/policy, data directories, updates |
| [WebView2 UI](docs/webview2-ui.md) | Pages, Win7 validation and packaging |
| [Release process](docs/release-process.md) | Versioning, tags, signatures and Gitee mirror |
| [Threat model](docs/threat-model.md) | Assets, trust boundaries and mitigations |
| [Known limitations](docs/known-limitations.md) | Current gaps |
| [Win7 validation](docs/win7-validation.md) | Test criteria and evidence |
| **[v3.6.0 Win7 VM validation](docs/win7-validation-20261206-v360.md)** | **Real Win7 SP1 VM: selftest 75/0/2 ×2; UI probe 215/215 ×2** |
| [Changelog](CHANGELOG.md) | Version history |
| [Contributing](CONTRIBUTING.md) | Build, validation and PR rules |

---

## Project layout

```text
assets/               icons, banners and screenshots
cmd/win7harness/      entry point, CLI, selftest/eval
cmd/giteebootstrap/   Gitee chunked downloader
internal/webchat/     WebView2 pages, sessions, settings, bindings, tray
internal/agent/       chat-tool loop, subagents, verification, cost
internal/llm/         OpenAI-compatible client, TLS/proxy/endpoint diagnostics
internal/tools/       file, command, Git, test, MCP and index tools
internal/update/      manifests, signatures, GitHub/Gitee sources, download/replace
internal/policy/      command risk, permission policy, approval rules
internal/session/     session index, turnlog, snapshots/undo, checkpoints
internal/core/        config, paths, storage base and shared primitives
build/                icons, Inno Setup, language files
scripts/              installer/UI/Win7 validation scripts
docs/                 guides, designs, audits and compatibility notes
```

---

## License

MIT License. Personal and commercial use, modification, private deployment and redistribution are allowed with `LICENSE` and the copyright notice. Do not imply official endorsement with the project name or logo. Third-party components retain their own licenses; see [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md). Commercial support: [COMMERCIAL.md](COMMERCIAL.md).

---

## Disclaimer

Provided “as is”, without express or implied warranty. Model output, tool execution and commands can be wrong; use version control and review changes on important projects. API usage is billed by your provider.
