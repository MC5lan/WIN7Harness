<p align="center">
  <img src="assets/banner-v3.png" alt="WIN7 Harness" width="100%">
</p>

<p align="center">
  A local AI coding agent for Windows 7 SP1
</p>

<p align="center">
  <a href="https://github.com/MC5lan/WIN7Harness/releases/latest"><img src="https://img.shields.io/github/v/release/MC5lan/WIN7Harness?style=flat-square&color=E0663B" alt="Release"></a>
  <a href="https://github.com/MC5lan/WIN7Harness/actions/workflows/ci.yml"><img src="https://github.com/MC5lan/WIN7Harness/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue?style=flat-square" alt="License: MIT"></a>
</p>

<p align="center">
  <sub>Go 1.20.14 · WebView2 Fixed 109 · no .NET, Electron or system runtime dependency</sub>
</p>

<p align="center">
  <a href="README.md">中文</a> · English · <a href="GUIDE.md">User guide (Chinese)</a> · <a href="CHANGELOG.md">Changelog</a>
</p>

---

## Overview

WIN7 Harness brings a modern AI coding agent to **Windows 7 SP1**. A single static Go core hosts the agent, tools and sessions; the UI runs on a bundled WebView2 Fixed 109 runtime, with no system Evergreen, .NET or Electron install required. Separate x64 and x86 installers are provided, along with a small downloader that detects the architecture, downloads through mirrors and verifies the package.

- Platforms: Windows 7 SP1 x64 (native and WOW64) and Windows 10/11; native 32-bit Windows 7 is outside the validation baseline.
- License and support: MIT License, free for personal and commercial use, modification and private deployment; commercial support in [COMMERCIAL.md](COMMERCIAL.md).
- Security note: Windows 7 and Go 1.20 no longer receive upstream security updates. Run high-risk workloads in an isolated VM or under a low-privilege account; see [SECURITY.md](SECURITY.md) and [known limitations](docs/known-limitations.md).

---

## Download

**Recommended: small downloader (~5 MB)**

[`WIN7Harness-Downloader.exe`](https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-Downloader.exe) · [Direct GitHub](https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-Downloader.exe)

Detects amd64 / 386 automatically, downloads the matching installer from the multi-mirror chain, verifies its SHA-256 and launches the setup wizard.

**Direct download**

| System | Installer | Portable |
| :--- | :--- | :--- |
| **Windows 7 x64** | [Mirror](https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-amd64-Setup.exe) · [GitHub](https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-amd64-Setup.exe) | [Mirror](https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-amd64-win7.zip) · [GitHub](https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-amd64-win7.zip) |
| **Windows 7 x86** | [Mirror](https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-386-Setup.exe) · [GitHub](https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-386-Setup.exe) | [Mirror](https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-386-win7.zip) · [GitHub](https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/WIN7Harness-v1.1.0-386-win7.zip) |

Each installer contains only the matching architecture's executable and WebView2 runtime. Checksums: [SHA256SUMS.txt (mirror)](https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/SHA256SUMS.txt) · [GitHub](https://github.com/MC5lan/WIN7Harness/releases/download/v1.1.0/SHA256SUMS.txt); full assets on the [v1.1.0 release](https://github.com/MC5lan/WIN7Harness/releases/tag/v1.1.0).

> In mainland China, prefer the mirror prefix; in-app updates and the official plugin marketplace also try mirrors first and fall back to direct GitHub.

---

## Plugin marketplace

The official plugin marketplace lives in the separate **[WIN7Harness-Official-Plugins](https://github.com/zarakane1337-arch/WIN7Harness-Official-Plugins)** repository. The client reads the signed official index by default:

- Official index: `https://raw.githubusercontent.com/zarakane1337-arch/WIN7Harness-Official-Plugins/main/registry/index.json`
- Mirror index: `https://github.tbap.top/https://raw.githubusercontent.com/zarakane1337-arch/WIN7Harness-Official-Plugins/main/registry/index.json`
- Plugin repository: `https://github.com/zarakane1337-arch/WIN7Harness-Official-Plugins`

---

## Quick start

1. Download and install the installer matching your architecture (or run the small downloader).
2. Open **Settings → Models & endpoints**, enter Base URL, API key and model ID, or click “Fetch models”; local models such as Ollama usually need no key.
3. Choose a project directory as the workspace; do not choose the app directory or `data` directory.
4. Start a conversation, for example: “List the Go files in `D:\proj` and add a Makefile.”

Useful commands: `/help`, `/doctor`, `/status`, `/context`, `/model`, `/dir`, `/resume`, `/update`, `/selftest`; `Ctrl+K` opens the command palette. Full usage is in [GUIDE.md](GUIDE.md) (Chinese).

---

## Highlights

- **Multi-protocol models** — OpenAI Chat Completions / Responses, Anthropic Messages and Google Gemini; streaming, tool calls, reasoning effort, prompt cache, model discovery and automatic degradation.
- **Coding agent** — file read/write/search, shell, tests, Git, LSP, code index, patch review, MCP, subagents, skills, parallel tasks and background goal loops.
- **Web search** — Optional Serper or SearXNG support. Public search sends queries containing Han characters to Sogou first and starts other queries with DuckDuckGo. Each source has a time limit. Verify news dates against the original articles.
- **Desktop and browser** — screenshots, mouse, windows, clipboard and UIA control trees; a dedicated WebView2/CDP browser core with isolated contexts, HAR, route mocks, device emulation, traces, screencasts and visual regression.
- **Sessions and memory** — independent multi-session runs with mid-stream steer and queueing; project-level and user-level long-term memory with management UI, dynamic recall and optional auto-distillation.
- **Plugins and voice** — a separate official plugin repository with a signed index, local ZIP / marketplace install, upgrade rollback and permission consent; WASM sandbox with capability grants; cloud and local Vosk voice plugins.
- **Office documents** — generate and read Word / Excel / PowerPoint / Visio, extract text from legacy `.doc` / `.xls` and PDF; pure-Go fallback when Office is unavailable.
- **Remote and UI** — mobile remote console with reconnect, bidirectional approvals, multi-session commands and mid-run interject/queue; Chinese/English UI and light / dark / high-contrast themes.
- **Safety and delivery** — permission modes and high-risk confirmations, local API key encryption, Ed25519 update signatures; per-user, all-users and portable USB installs; 89 offline self-checks.

---

## Architecture

```text
WebView2 Fixed 109 UI
└─ internal/webchat             UI · settings · tray · remote console
   └─ internal/agent            agent state machine · tool turns · compaction · verification
      ├─ internal/llm           multi-protocol model client · streaming · proxy · retries
      ├─ internal/tools         files / shell / Git / LSP / MCP / desktop / office
      ├─ internal/browser       browser automation core (dedicated host and isolated profile)
      ├─ pkg/plugin             MCP service plugins · signed index · lifecycle
      ├─ internal/pluginwasm    WASM sandbox (wazero)
      └─ internal/session       session logs · snapshots · undo · checkpoints
```

- **Static core**: Go 1.20.14, `CGO_ENABLED=0`, direct Win32 APIs, no system runtime dependency.
- **UI**: bundled WebView2 Fixed 109 served from a local loopback page with a strict CSP and COM-level navigation guard.
- **Extensions**: plugins are standard MCP stdio subprocesses; WASM plugins run in a wazero sandbox where file and network access require explicit grants.
- **Data**: session messages use append-only `.jsonl` logs with metadata separated; images are stored out of line and history loads in pages.

See [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) for layers, the agent state machine, permissions and data directories.

---

## Documentation

- [Full user guide (Chinese)](GUIDE.md) — install, composer, permissions, automation, library, research, CLI and troubleshooting
- [Architecture](docs/ARCHITECTURE.md) · [Compatibility](docs/COMPATIBILITY.md) · [Threat model](docs/threat-model.md)
- [Known limitations](docs/known-limitations.md) · [Win7 validation](docs/win7-validation.md) · [Changelog](CHANGELOG.md)
- [Official plugin repository](https://github.com/zarakane1337-arch/WIN7Harness-Official-Plugins) · [Plugin SPECs](docs/specs/index.md) · [WebView2 UI](docs/webview2-ui.md)
- [Release process](docs/release-process.md) · [Contributing](CONTRIBUTING.md) · [Security policy](SECURITY.md)
- [Docs index](docs/README.md) — all documents and historical archives

---

## Build

Requirements: **Go 1.20.14**, `rsrc.exe`, **Inno Setup 6.7.x** (Windows only, for installers).

```powershell
# Full test suite
go test ./...

# Refresh the WebView2 Fixed 109 runtime (skip when cached)
powershell -ExecutionPolicy Bypass -File scripts\fetch_webview2.ps1

# Build both architectures and installers
powershell -ExecutionPolicy Bypass -File build\build-release.ps1 -Test -WebView2
```

Win7 VM validation scripts and criteria are in [CONTRIBUTING.md](CONTRIBUTING.md) and [docs/win7-validation.md](docs/win7-validation.md).

---

## License and disclaimer

**MIT License**: personal and commercial use, modification, private deployment and redistribution are allowed with [LICENSE](LICENSE) and the copyright notice. Do not use the project name or logo to imply official endorsement. Third-party components keep their own licenses; see [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

Provided “as is”, without express or implied warranty. Model output, tool execution and commands can be wrong; use version control and review changes on important projects. API usage is billed by your provider.
