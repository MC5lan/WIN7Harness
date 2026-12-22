<p align="center">
  <img src="assets/banner-v3.png" alt="WIN7 Harness — a coding agent for Windows 7" width="100%">
</p>

<p align="center">
  <img alt="Windows 7 SP1" src="https://img.shields.io/badge/Windows-7%20SP1-0078D6?style=flat-square&logo=windows">
  <img alt="Go 1.20.14" src="https://img.shields.io/badge/Go-1.20.14-00ADD8?style=flat-square&logo=go">
  <img alt="Latest release" src="https://img.shields.io/github/v/release/MC5lan/WIN7Harness?style=flat-square&color=E0663B">
  <img alt="CI" src="https://github.com/MC5lan/WIN7Harness/actions/workflows/ci.yml/badge.svg">
  <img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-blue?style=flat-square">
</p>

<p align="center">
  <b>A modern local AI coding agent for Windows 7 SP1.</b><br>
  Static Go core + bundled WebView2 Fixed 109 UI. No system Evergreen, .NET or Electron required.<br>
  Separate 32-bit and 64-bit installers; one file per architecture.
</p>

<p align="center">
  <a href="GUIDE.md"><b>📖 Full user guide (Chinese)</b></a> ·
  <a href="docs/README.md">Docs index</a> ·
  <a href="CHANGELOG.md">Changelog</a>
</p>

> [!NOTE]
> **Status: v1.1.0, actively maintained.** Chinese is the primary documentation language; this file is the English entry point.
> **MIT licensed**; commercial support: [COMMERCIAL.md](COMMERCIAL.md).
> Runs on Win7 SP1 x64 (native and WOW64) and Windows 10/11; native 32-bit Win7 is outside the validation baseline. See [compatibility](docs/COMPATIBILITY.md).
> **Security**: Windows 7 and Go 1.20 no longer receive upstream security updates. Run high-risk workloads in an isolated VM or under a dedicated low-privilege user; see [SECURITY.md](SECURITY.md) and [known limitations](docs/known-limitations.md).

---

## Download

### Small downloader (recommended for first install, ~5 MB)

[`WIN7Harness-Downloader.exe`](https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-Downloader.exe) ([direct GitHub](https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-Downloader.exe)) auto-detects your Windows architecture (amd64 / 386), downloads the matching Setup installer from the multi-mirror chain, verifies its SHA-256, and launches the installer wizard. Its UI shares the main app's visual style and it runs as a single file.

### GitHub (recommended, single file)

| Platform | Installer | Portable |
| :--- | :--- | :--- |
| **Windows 7 x64** | [`WIN7Harness-v1.1.0-amd64-Setup.exe`](https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-amd64-Setup.exe) | [`WIN7Harness-v1.1.0-amd64-win7.zip`](https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-amd64-win7.zip) |
| **Windows 7 x86** | [`WIN7Harness-v1.1.0-386-Setup.exe`](https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-386-Setup.exe) | [`WIN7Harness-v1.1.0-386-win7.zip`](https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-386-win7.zip) |

Each installer contains only the matching EXE and WebView2 runtime; there is no combined dual-architecture package. Verify downloads against [`SHA256SUMS.txt`](https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/SHA256SUMS.txt); full asset list: [v1.1.0 release](https://github.com/MC5lan/WIN7Harness/releases/tag/v1.1.0).

### Mirror (github.akams.cn proxy list, recommended in mainland China)

If GitHub is slow or unreachable, prefix the release URL with a mirror from the github.akams.cn proxy list (preferred: `https://github.tbap.top/`; the app tries mirrors in order and falls back to GitHub direct; same assets, same SHA256 and signature verification; github.akams.cn itself is a directory page, not a prefix proxy):

| Platform | Installer (mirror) | Portable (mirror) |
| :--- | :--- | :--- |
| **Windows 7 x64** | [`WIN7Harness-v1.1.0-amd64-Setup.exe`](https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-amd64-Setup.exe) | [`WIN7Harness-v1.1.0-amd64-win7.zip`](https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-amd64-win7.zip) |
| **Windows 7 x86** | [`WIN7Harness-v1.1.0-386-Setup.exe`](https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-386-Setup.exe) | [`WIN7Harness-v1.1.0-386-win7.zip`](https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-386-win7.zip) |

Checksums: [`SHA256SUMS.txt` (mirror)](https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/SHA256SUMS.txt). In-app updates and the official plugin marketplace also prefer the mirror and fall back to direct GitHub.

---

## Quick start

1. Download the installer matching your Windows architecture.
2. Install for the current user, all users, or as a portable USB app.
3. Open Settings and configure Base URL, API key and model ID (or point at a local model such as Ollama).
4. Choose a project directory; do not select the app directory or `data/`.
5. Ask the agent to inspect the project, make a change, or run tests.

Useful commands: `/help`, `/doctor`, `/status`, `/context`, `/model`, `/dir`, `/resume`, `/update`, `/selftest`; `Ctrl+K` opens the command palette. Install paths, portable mode and CLI flags are in **[GUIDE.md](GUIDE.md)** (Chinese).

---

## Highlights

| Area | What you get |
| :--- | :--- |
| **Models** | OpenAI Chat Completions compatible endpoints (OpenCode Go, DeepSeek, Moonshot, GLM, Qwen, SiliconFlow, Ollama, LM Studio, vLLM, llama.cpp server) plus native OpenAI Responses API, Anthropic Messages (Claude) and Google Gemini generateContent protocols; streaming, tool calls, reasoning effort, prompt cache, model discovery and automatic parameter degradation. Multiple endpoints can be saved and switched quickly. |
| **Agent** | Read/write/search files, run commands and tests, Git operations, patch review, cross-session memory (user-level and project-level with management UI), bundled skills, MCP, subagents, parallel tasks. |
| **Office documents** | Word / Excel / PowerPoint / Visio generation and reading; pure-Go fallback without Office, optional local Office/WPS for templates and PDF export. |
| **Plugins** | Local ZIP / signed-index install, permission consent, enable/disable/upgrade/rollback, MCP tool injection; plugins are not a sandbox. |
| **Browser automation** | Dedicated WebView2 host, intranet allowlist, isolated login state, same-origin iframes, table export, controlled downloads. |
| **UI** | Bundled WebView2 Fixed 109; 52px icon rail + session drawer, drag/drop/paste attachments, mid-stream steer/queue (truncated draft, soft steer at tool boundaries, queue tray, steer divider), Studio Light / Studio Dark themes, Chinese/English UI switching, safe Markdown, collapsible tool cards, full-window settings. |
| **Safety** | Permission modes, ask-by-default, high-risk confirmations, per-hunk diff review, DPAPI/password-encrypted API keys, SHA256 + Ed25519 update verification. |
| **Deployment** | Per-user/all-users install, portable USB mode, USB password, tray, single-instance activation. |
| **Operations** | 81-item selftest, `/doctor`, crash dumps, one-click redacted diagnostics, usage/cost tracking, budget limits, auto verification, LSP/MCP isolation. |
| **Offline** | Local models need no cloud key. No telemetry; network access only to configured endpoints, update checks and remote MCP. |

---

## Documentation

| Document | Contents |
| :--- | :--- |
| **[Full user guide (Chinese)](GUIDE.md)** | Every feature, setting, limit, CLI flag and troubleshooting step |
| [Docs index](docs/README.md) | Current and historical documentation entry points |
| [Architecture](docs/ARCHITECTURE.md) | Layers, agent state machine, tools/policy, data directories, updates |
| [Compatibility](docs/COMPATIBILITY.md) | Win7/Go/WebView2, sandboxing, known limitations, validation |
| [Plugin spec](https://github.com/zarakane1337-arch/WIN7Harness-Official-Plugins) | Package, manifest, signature, index and lifecycle (moved to the official plugins repository) |
| [Official plugin index](https://github.com/zarakane1337-arch/WIN7Harness-Official-Plugins) | Signed index, trust root, build/sign/review flow (moved to the official plugins repository) |
| [Plugin SPECs](docs/specs/index.md) | Plugin and browser-core tickets, coverage and status |
| [WebView2 UI](docs/webview2-ui.md) | Page structure, probes, Win7 validation and packaging |
| [Release process](docs/release-process.md) | Versioning, tags, signatures and mirror downloads |
| [Threat model](docs/threat-model.md) | Trust boundaries, attacker capabilities and mitigations |
| [Known limitations](docs/known-limitations.md) | Current gaps |
| [Win7 validation](docs/win7-validation.md) | Criteria, scripts and evidence |
| [Changelog](CHANGELOG.md) | Version history |
| [Contributing](CONTRIBUTING.md) | Red lines, build, validation and PR rules |
| [Security policy](SECURITY.md) | Vulnerability reporting and data handling |

---

## Build

Requirements: **Go 1.20.14**, `rsrc.exe`, **Inno Setup 6.7.x** (Windows only, for the installer).

```powershell
# Full unit test suite
go test ./...

# Download/refresh the WebView2 Fixed 109 runtime (skip when cached)
powershell -ExecutionPolicy Bypass -File scripts\fetch_webview2.ps1

# Build both architectures and the installers
powershell -ExecutionPolicy Bypass -File build\build-release.ps1 -Test -WebView2
```

Win7 VM validation scripts (`scripts\win7_validation.ps1`, `scripts\win7_ui_probe.ps1`) and more details are in [CONTRIBUTING.md](CONTRIBUTING.md) and [docs/win7-validation.md](docs/win7-validation.md).

---

## License

MIT License: personal and commercial use, modification, private deployment and redistribution are allowed with [LICENSE](LICENSE) and the copyright notice. Do not imply official endorsement with the project name or logo. Third-party components keep their own licenses; see [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md). Commercial support: [COMMERCIAL.md](COMMERCIAL.md).

---

## Disclaimer

Provided “as is”, without express or implied warranty. Model output, tool execution and commands can be wrong; use version control and review changes on important projects. API usage is billed by your provider.
