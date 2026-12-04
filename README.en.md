<p align="center">
  <img src="assets/banner-v3.png" alt="WIN7 Harness — a coding agent for Windows 7" width="100%">
</p>

<p align="center">
  <img alt="Windows 7 SP1" src="https://img.shields.io/badge/Windows-7%20SP1-0078D6?style=flat-square&logo=windows">
  <img alt="Go 1.20.14" src="https://img.shields.io/badge/Go-1.20.14-00ADD8?style=flat-square&logo=go">
  <img alt="Latest release" src="https://img.shields.io/github/v/release/MC5lan/WIN7Harness?style=flat-square&color=E0663B">
  <img alt="CI" src="https://github.com/MC5lan/WIN7Harness/actions/workflows/ci.yml/badge.svg">
  <img alt="License" src="https://img.shields.io/github/license/MC5lan/WIN7Harness?style=flat-square&color=blue">
  <a href="https://gitee.com/mc5lan/WIN7Harness"><img alt="Gitee mirror" src="https://img.shields.io/badge/Gitee-mirror-C71D23?style=flat-square&logo=gitee"></a>
</p>

<p align="center">
  <b>A modern local AI coding agent for Windows 7 SP1.</b><br>
  Static Go core + bundled WebView2 Fixed 109 UI. No system Evergreen, .NET or Electron required.<br>
  Separate 32-bit and 64-bit installers; one file per architecture.
</p>

> [!NOTE]
> **Status: v3.1.2, actively maintained.** Chinese is the primary documentation language. Apache-2.0 licensed; commercial use is allowed under the license.

---

## Download

### GitHub (recommended, single file)

| Platform | Installer | Portable |
| :--- | :--- | :--- |
| **Windows 7 x64** | [`WIN7Harness-v3.1.2-amd64-Setup.exe`](https://github.com/MC5lan/WIN7Harness/releases/latest/download/WIN7Harness-v3.1.2-amd64-Setup.exe) (~156 MB) | [`...-amd64-win7.zip`](https://github.com/MC5lan/WIN7Harness/releases/latest/download/WIN7Harness-v3.1.2-amd64-win7.zip) |
| **Windows 7 x86** | [`WIN7Harness-v3.1.2-386-Setup.exe`](https://github.com/MC5lan/WIN7Harness/releases/latest/download/WIN7Harness-v3.1.2-386-Setup.exe) (~143 MB) | [`...-386-win7.zip`](https://github.com/MC5lan/WIN7Harness/releases/latest/download/WIN7Harness-v3.1.2-386-win7.zip) |

Each installer contains only the matching EXE and WebView2 runtime. There is no combined dual-architecture package.

### Gitee (China mirror)

Gitee limits each release attachment to 100 MB. Use the small bootstrap:

- [`WIN7Harness-Gitee-Downloader.exe`](https://gitee.com/mc5lan/WIN7Harness/releases/download/v3.1.2/WIN7Harness-Gitee-Downloader.exe) (~5 MB)
- It detects 64/32-bit Windows, downloads the matching Setup parts from Gitee, verifies SHA-256, and starts the installer.
- Manual `.001/.002/.003` parts and `JOIN-*.bat` helpers are also published in the Gitee Release.

---

## Highlights

| Area | What you get |
| :--- | :--- |
| **Models** | Any OpenAI Chat Completions compatible endpoint: OpenCode Go, DeepSeek, Moonshot, GLM, Qwen, SiliconFlow, Ollama, LM Studio, vLLM, llama.cpp server. |
| **Agent** | Read/write/search files, run commands and tests, Git operations, patch review, long-term memory, bundled skills, MCP, subagents, parallel tasks. |
| **UI** | Bundled WebView2 Fixed 109; warm-paper/dark/high-contrast themes, safe Markdown, emoji tool states, collapsible tool rounds, virtualized long sessions, full-window settings. |
| **Safety** | Permission modes, high-risk confirmations, per-hunk diff review, DPAPI/password-encrypted API keys, SHA256 + Ed25519 update verification. |
| **Deployment** | Per-user/all-users install, portable USB mode, USB password, tray recent-task menu, single-instance activation. |
| **Operations** | 77-item selftest, `/doctor`, crash/hang dumps, redacted support bundles, usage/cost tracking, budget limits, auto verification, LSP/MCP isolation. |
| **Offline** | Local models need no cloud key. No telemetry; network access only to configured endpoints, update checks and remote MCP. |

---

## Screenshots

<p align="center">
  <img src="assets/screenshots/webui-chat-light.png" alt="Light chat" width="49%">
  <img src="assets/screenshots/webui-chat-dark.png" alt="Dark chat" width="49%">
</p>
<p align="center"><sub>Streaming chat, reasoning, collapsible tool rounds and final answer</sub></p>

<p align="center">
  <img src="assets/screenshots/webui-settings-light.png" alt="Settings light" width="49%">
  <img src="assets/screenshots/webui-settings-dark.png" alt="Settings dark" width="49%">
</p>
<p align="center"><sub>Full-window settings since v3.1.1</sub></p>

---

## Quick start

1. Download the installer matching your Windows architecture.
2. Install for the current user, all users, or as a portable USB app.
3. Open Settings and configure Base URL, API key and model ID (or use a local model such as Ollama).
4. Choose a project directory; do not select the app directory or `data/`.
5. Ask the agent to inspect the project, make a change, or run tests.

Useful commands: `/help`, `/doctor`, `/status`, `/context`, `/model`, `/dir`, `/update`, `/selftest`; `Ctrl+K` opens the command palette.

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

## Upgrade and security

- Default update source: GitHub Releases + `SHA256SUMS.txt`; configurable repository owner/name.
- Optional Ed25519-signed `latest.json`; verifies signature, expiry, minimum version and SHA256.
- Updates are staged, not applied over a running EXE; failed installs roll back.
- No built-in telemetry; diagnostic bundles redact keys, URLs and MCP commands.
- Read [the threat model](docs/threat-model.md) and [known limitations](docs/known-limitations.md) before deploying in sensitive environments.

## Crash diagnostics

If the app crashes or hangs, open **Settings → Notifications → Crash reports → Export diagnostics bundle**, optionally include the minidump, and attach the resulting zip to the issue. The app opens `%LOCALAPPDATA%\Win7Harness\exports` automatically.

- The bundle contains redacted config, logs, selftest results and the latest crash report; it is **never uploaded automatically**.
- `crash.dmp` may contain process memory fragments; share it only with trusted support and uncheck it when unnecessary.
- Do not paste API keys, chat contents or the full `config.json` into a public issue.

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
```

Current Win7 evidence: amd64 UI probe **123/123**, 386 (WOW64) UI probe **123/123**, selftest **75 PASS / 0 FAIL / 2 SKIP**. Details: [docs/win7-validation.md](docs/win7-validation.md).

---

## Documentation

| Document | Contents |
| :--- | :--- |
| [Chinese user guide](docs/使用说明.txt) | Commands, config, install and FAQ |
| [WebView2 UI](docs/webview2-ui.md) | Pages, Win7 validation and packaging |
| [Release process](docs/release-process.md) | Versioning, tags, signatures and Gitee mirror |
| [Threat model](docs/threat-model.md) | Assets, trust boundaries and mitigations |
| [Known limitations](docs/known-limitations.md) | Current gaps |
| [Win7 validation](docs/win7-validation.md) | Test criteria and evidence |
| [Changelog](CHANGELOG.md) | Version history |
| [Contributing](CONTRIBUTING.md) | Build, validation and PR rules |
| [Security](SECURITY.md) | Vulnerability reporting |

---

## License

Apache License 2.0. Personal and commercial use, modification, private deployment and redistribution are allowed with `LICENSE` / `NOTICE` and attribution. Do not imply official endorsement with the project name or logo. Commercial support: [COMMERCIAL.md](COMMERCIAL.md). Third-party notices: [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

## Disclaimer

Provided “as is”, without warranty. Model output and tool execution can be wrong; use version control and review changes. API usage is billed by your provider.

<p align="center">
  <sub>Built with Go 1.20.14 · WebView2 Fixed 109 · Windows 7 SP1 · no .NET / Electron</sub>
</p>
