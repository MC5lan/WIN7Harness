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
> **Status: v3.7.0, actively maintained.** Chinese is the primary documentation language. MIT licensed; commercial use is allowed under the license.
> Current `main` also contains the **unreleased tool plugin system**, the official signed index and its Win7 validation evidence: [plugin spec](docs/plugin-spec.md), [official index](registry/README.md), [Win7 plugin validation](docs/win7-plugin-validation-20261210.md).
> **Start here: [full user guide (Chinese)](GUIDE.md)** — every feature, parameter, limit and troubleshooting step.

---

## What's new in v3.7.0

- **Parallel sessions**: each session has its own engine, history and running state; switching away no longer interrupts a running turn.
- **Drag-to-reorder sessions**: drag sessions in the sidebar to reorder them within a group. The order is persisted in `session-order.json`; new sessions still appear first by recency, and archiving or moving groups does not mix up the order.
- **Deferred settings**: saving while a task is running stages the change and applies it at the next message.
- **High-standard Office dual-engine**: Pure-Go primary OOXML engines for Word (4 themes incl. GB/T 9704, cover/TOC, merged tables, images, run-coalescing templates), Excel (`excelize` v2.8.0 multi-sheet, formulas, styles, conditional formatting, native charts, 32-bit streaming >5,000 rows), PowerPoint (5 themes, 11 archetypes, native charts/tables, density linter, visual QA), and Visio (10 shape geometries, 1D orthogonal routing, swimlanes, multi-page, pure-Go SVG preview), with optional lightweight MS Office / WPS COM post-processing for formula recalc, TOC update, and PDF/PNG export.
- **Win7 UI fixes**: Chinese font priority, non-blocking endpoint test, reliable group deletion, settings persistence and fewer permission clicks.
- **Observability**: non-zero exit codes now show the exit code and stderr tail; file edits render as diff cards; code blocks get syntax highlighting and line numbers.
- **Message actions**: copy, regenerate and edit-and-resend are icon buttons; fixed the sidebar session disappearing after edit-and-resend.

> v3.7.0 was built by GitHub Actions for both architectures. This release did not re-run the full Win7 VM selftest/UI probe; the latest complete Win7 evidence remains v3.6.0.

## Download

### GitHub (recommended, single file)

| Platform | Installer | Portable |
| :--- | :--- | :--- |
| **Windows 7 x64** | [`WIN7Harness-v3.7.0-amd64-Setup.exe`](https://github.com/MC5lan/WIN7Harness/releases/latest/download/WIN7Harness-v3.7.0-amd64-Setup.exe) (~151 MB) | [`...-amd64-win7.zip`](https://github.com/MC5lan/WIN7Harness/releases/latest/download/WIN7Harness-v3.7.0-amd64-win7.zip) |
| **Windows 7 x86** | [`WIN7Harness-v3.7.0-386-Setup.exe`](https://github.com/MC5lan/WIN7Harness/releases/latest/download/WIN7Harness-v3.7.0-386-Setup.exe) (~137 MB) | [`...-386-win7.zip`](https://github.com/MC5lan/WIN7Harness/releases/latest/download/WIN7Harness-v3.7.0-386-win7.zip) |

Each installer contains only the matching EXE and WebView2 runtime. There is no combined dual-architecture package.

Verify downloads against [`SHA256SUMS.txt`](https://github.com/MC5lan/WIN7Harness/releases/latest/download/SHA256SUMS.txt). Full asset list: [v3.7.0 release](https://github.com/MC5lan/WIN7Harness/releases/tag/v3.7.0).

### Gitee (China code mirror)

The Gitee repository mirrors the source and the `v3.7.0` tag. Its release provides 80 MB split parts plus `WIN7Harness-Gitee-Downloader.exe`, which detects x64/x86, downloads the matching parts, verifies SHA-256 and starts the installer. GitHub remains the home of the complete single-file installers.

- [Gitee Release v3.7.0](https://gitee.com/mc5lan/WIN7Harness/releases/tag/v3.7.0)
- [Gitee mirror](https://gitee.com/mc5lan/WIN7Harness)
- [GitHub Release v3.7.0](https://github.com/MC5lan/WIN7Harness/releases/tag/v3.7.0)

> Source, version and license match GitHub. Large assets are split and mirrored by the `Sync Gitee Release` workflow; it can also be triggered manually for any tag.

---

## What's new in v3.6.0: the workspace release

- **Workspace groups**: sessions are grouped by local directories; the composer picker can search, create groups, or pick a folder; switching a group switches the working directory and restores it when reopening a session.
- **Composer helpers**: `@` references files/sessions/skills/knowledge documents/commands; `/` opens built-in and custom commands; attachments support drag-drop/paste/images.
- **Scheduled tasks and directory watches**: create, run now, pause/delete; schedule builder, OA weekly/bug report presets, optional workspace-scoped report output directory, and Markdown report rendering/copy/export.
- **Knowledge base, tables & Word/Visio automation**: import UTF-8/GBK text, Markdown, code, `.xlsx`, `.docx`, `.pptx` and `.vsdx`; `read_file` and chat attachments extract `.docx`/`.pptx`/`.vsdx` directly; `datatable` analyzes CSV (incl. GBK), JSON and `.xlsx`; built-in `word_doc` and `visio_draw` tools (with `word-authoring` / `visio-diagramming` skills) drive local Word/Visio COM safely to create formatted `.docx`, fill templates, export PDF, and draw `.vsdx` flowcharts/architecture diagrams with `.png` previews.
- **Assistants and experts**: built-in skills as assistants, custom skills as experts, `.harness/agents` subagents and MCP connectors in one page; create/delete subagents there.
- **Task board**: a top-bar drawer shows `todo_write` items, progress, current phase, running subagents and goal status.
- **Deep research**: quick/standard/deep modes; background search, fetch, cross-check, cited Markdown reports, offline HTML export.
- **Browser automation (intranet scraping)**: built-in lightweight CDP browser tools (`browser_open` / `browser_observe` / `browser_act` / `browser_export_table` / `browser_downloads` / `browser_tabs` / `browser_close`) with same-origin `iframe` traversal, split-table merging, login-page detection, controlled downloads, optional self-signed HTTPS bypass and one-click allowlist for blocked SSO hosts, page structure preview, and a floating nav bar in the login window; pairs with scheduled tasks for weekly reports.
- **Intranet Win7 VM & UI/UX**: VM low-resource mode (disables animations/shadows and enables `--disable-gpu`), window placement persistence, pure intranet/offline mode + local `.exe`/`.zip` update package import, allowlisted intranet `web_fetch` with GBK & custom CA support, zero-dep `.docx`/`.pptx` extraction, trusted UNC share prefixes & workspace snapshot undo, Deep Research source selector, instant appearance save without engine restart, settings nav filter, collapsible long code blocks, regenerate, edit & resend, `Ctrl+F` in-chat search, cross-session full-text search, scroll-to-bottom button, and desktop wide-screen companion layout in Remote Console.
- **Window/UI**: default fullscreen and F11 toggle, close-to-tray, answer copy, double-click rename/send, `Ctrl+S`, refreshed copy/typography.
- **Fixes**: binding/function name collisions that broke open directory/delete/export; diagnostics button ID; usage status line.
- **Docs**: full Chinese [GUIDE.md](GUIDE.md) shipped in installers and portable ZIPs.

> Validation: `go test ./...`; UI static check 77/0; binding audit 0 fatal; WebView2 Fixed 109 UI probe was **215/215** on amd64 and **215/215** on 386 WOW64 in v3.6.0. **Verified on a real Win7 SP1 VM**: both architectures passed 75/0/2 selftest and 215/215 UI probe; see [2026-12-06 Win7 validation](docs/win7-validation-20261206-v360.md).


## Verifiable differentiation

| Claim | How to verify |
| :--- | :--- |
| Runs on real Win7 SP1, not just cross-compiled | Win7 SP1 x64 VM: amd64/386 selftest **75 PASS / 0 FAIL / 2 SKIP**; see [2026-12-04 validation summary](docs/win7-validation-20261204.md) (v3.2.0–v3.5.0) |
| Bundled WebView2 Fixed 109, no Evergreen | v3.6.0: amd64/386 UI probe **215/215, 0 failures**; current standard probe is **272** checks (one more with the offline error banner). Plugin validation at the time: **269/269 ×2** on Win7 SP1 x64 VM, see [Win7 plugin validation](docs/win7-plugin-validation-20261210.md); package contains `WebView2\109.0.1518.78\{x64|x86}` |
| 32/64-bit separate delivery | Separate Setup/ZIP; 386 tested under WOW64 on Win7 x64 |
| Ask-by-default command policy | `go test ./internal/policy` + `TestRunCommandUnknownRequiresConfirm` |
| Crash/interruption recovery | `/resume` rebuilds turnlog; `go test ./internal/agent -run TestRecover` |
| One-click crash evidence | Export bundle from Notifications; core test verifies zip contents; no auto-upload |
| Reproducible eval, not vibes | `go run ./cmd/evalrun`: offline 41 base + 2 scripted agent = 43 cases, base/agent pass@1 100%, ~21s; live model A03 is separate and not counted |
| No update downgrade | `latest.json` requires `signature_v2`; v1-only manifests are rejected |

The current standard UI probe has **272** checks (one more with the offline error banner; 215 in v3.6.0). The Win7 plugin validation ran it at **269/269 ×2** at the time, including plugin market entry, offline empty state and offline error banner. Re-run it against the final release artifact before publishing.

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
| **Plugins** | Local ZIP / signed-index install, permission consent, enable/disable/upgrade/rollback, MCP tool injection; not a sandbox (on `main`, unreleased). |
| **Browser automation** | Dedicated WebView2 host, intranet allowlist, isolated login state, same-origin iframe/split tables, table export, controlled downloads and offline error banner. |
| **UI** | Bundled WebView2 Fixed 109; 52px icon rail (click the top logo above the chat icon to expand text labels) + session drawer, drag/drop/paste attachments, image thumbnails, Studio Light / Studio Dark themes (high-contrast kept for compatibility), safe Markdown, SVG tool states, collapsible tool rounds, virtualized long sessions, full-window settings. |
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
| Native 32-bit Windows 7 SP1 | ⏭ Explicitly skipped (not in the project validation baseline); the 386 build is tested under WOW64 on Win7 x64 |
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

Plugin validation (2026-12-10, `main`, unreleased): on the same class of **Win7 SP1 x64 VM**, both architectures passed selftest **75/0/2**, UI probe **269/269 ×2** (offline error banner 270/270), plugin lifecycle, offline local install, live-model tool call and evalrun. Evidence: [Win7 plugin validation](docs/win7-plugin-validation-20261210.md), `docs/evidence-v3.7.0-plugin-win7/`. This is evidence for the plugin feature on `main`, not for the v3.7.0 release artifact.

---

## Documentation

| Document | Contents |
| :--- | :--- |
| **[Full user guide (Chinese)](GUIDE.md)** | **Every feature, setting, limit, CLI flag and troubleshooting step** |
| [Chinese install notes](docs/使用说明.txt) | v3.6.0 historical manual; current features are in GUIDE |
| [Plugin spec](docs/plugin-spec.md) | Package, manifest, signature, index and lifecycle |
| [Official plugin index](registry/README.md) | Signed index, trust root, build/sign/review flow |
| [Plugin requirements / SPECs](docs/specs/index.md) | 15 tickets, coverage and implementation status |
| [Plugin development](docs/plugin-development.md) | Author packaging, signing and review |
| [Architecture](docs/ARCHITECTURE.md) | Layers, agent state machine, tools/policy, data directories, updates |
| [WebView2 UI](docs/webview2-ui.md) | Pages, Win7 validation and packaging |
| [Release process](docs/release-process.md) | Versioning, tags, signatures and Gitee mirror |
| [Threat model](docs/threat-model.md) | Assets, trust boundaries and mitigations |
| [Known limitations](docs/known-limitations.md) | Current gaps |
| [Win7 validation](docs/win7-validation.md) | Test criteria and evidence |
| **[Win7 plugin validation](docs/win7-plugin-validation-20261210.md)** | **Win7 SP1 x64 VM: selftest 75/0/2 ×2; UI 269/269 ×2; lifecycle/offline/live model passed** |
| [v3.6.0 Win7 VM validation](docs/win7-validation-20261206-v360.md) | Historical: selftest 75/0/2 ×2; UI probe 215/215 ×2 |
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
internal/tools/       file, command, Git, test, MCP, index and browser tools
internal/browser/     WebView2 CDP automation host, allowlist, login state, downloads
internal/plugin/      plugin packages, manifests, index, signatures, dependencies, lifecycle
internal/update/      manifests, signatures, GitHub/Gitee sources, download/replace
internal/policy/      command risk, permission policy, approval rules
internal/session/     session index, turnlog, snapshots/undo, checkpoints
internal/core/        config, paths, storage base and shared primitives
build/                icons, Inno Setup, language files
registry/             official plugin signed index, trust root and example package
scripts/              installer/UI/Win7 validation scripts
docs/                 guides, designs, audits and compatibility notes
```

---

## License

MIT License. Personal and commercial use, modification, private deployment and redistribution are allowed with `LICENSE` and the copyright notice. Do not imply official endorsement with the project name or logo. Third-party components retain their own licenses; see [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md). Commercial support: [COMMERCIAL.md](COMMERCIAL.md).

---

## Disclaimer

Provided “as is”, without express or implied warranty. Model output, tool execution and commands can be wrong; use version control and review changes on important projects. API usage is billed by your provider.
