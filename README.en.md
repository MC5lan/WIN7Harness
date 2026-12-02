# WIN7 Harness

[中文文档（主语言）](README.md)

<p align="center">
  <img src="assets/banner-v3.png" alt="WIN7 Harness — a Win7 coding agent with bundled WebView2" width="100%">
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Windows-7%20SP1-0078D6?style=flat-square&logo=windows" alt="Windows 7 SP1">
  <img src="https://img.shields.io/badge/Go-1.20.14-00ADD8?style=flat-square&logo=go" alt="Go 1.20.14">
  <img src="https://img.shields.io/github/v/release/MC5lan/WIN7Harness?style=flat-square&color=E0663B" alt="Latest release">
  <img src="https://github.com/MC5lan/WIN7Harness/actions/workflows/ci.yml/badge.svg" alt="CI">
  <img src="https://img.shields.io/github/license/MC5lan/WIN7Harness?style=flat-square&color=blue" alt="License">
</p>

**A local AI coding agent that runs on Windows 7 SP1.** Static Go core plus WebView2 Fixed 109 bundled with the app (no system Evergreen install needed). Per-architecture installers are about 143–156 MB; **not single-file and not zero-dependency**. No .NET or Electron.

> This repository is the **v3.1.0** snapshot. Chinese (`README.md`) is the primary documentation language; this English file is a convenience translation. Licensed under [Apache 2.0](LICENSE).

## Screenshots

<p align="center">
  <img src="assets/screenshots/webui-chat-light.png" alt="WebView2 chat (light)" width="49%">
  <img src="assets/screenshots/webui-chat-dark.png" alt="WebView2 chat (dark)" width="49%">
</p>
<p align="center"><sub>WebView2 chat: warm-paper / dark themes, bundled Fixed 109 runtime</sub></p>

<p align="center">
  <img src="assets/screenshots/webui-settings-light.png" alt="WebView2 settings (light)" width="49%">
  <img src="assets/screenshots/webui-settings-dark.png" alt="WebView2 settings (dark)" width="49%">
</p>
<p align="center"><sub>Settings: model, appearance, permissions, network, budget, tools and maintenance</sub></p>

<p align="center">
  <img src="assets/screenshots/webui-onboarding.png" alt="WebView2 welcome on Windows 7 SP1" width="70%">
</p>
<p align="center"><sub>Real Windows 7 SP1 WebView2 welcome; the GDI-drawn UI has been removed</sub></p>

## Why Windows 7

Windows 7 is still the only option on many old, air-gapped, or offline machines, while modern AI coding tools require Win10+, WebView2, or Electron. WIN7 Harness targets:

- **Win7 SP1 baseline** — built with Go 1.20.14, amd64 and 386 binaries.
- **Bundled WebView2** — Fixed 109 ships with the app; copy the whole portable folder, not just the EXE.
- **Local-first** — config, sessions, and snapshots stay on your machine; network access is limited to the endpoints you configure.
- **Diagnosable** — built-in self-test, endpoint doctor, crash/stall dumps, and support bundles.

## Highlights

| Area | What you get |
| :--- | :--- |
| Model access | Any OpenAI Chat Completions compatible endpoint, or local models (Ollama / LM Studio / vLLM). |
| Coding agent | File read/write/edit, code search, command execution, tests, Git, MCP, sub-agents, skills. |
| WebView2 UI | Single sidebar, warm-paper theme, high-DPI, streaming chat, tool cards, diff review, command palette. |
| Auto-update | GitHub Releases + `SHA256SUMS.txt` verification by default; Ed25519 signed manifest optionally. Downloaded packages are staged, never auto-replace the running EXE. |
| Tray | Persistent system-tray icon with notifications and balloon messages. |
| Stress-tested | Win7 VM stress runs on both amd64 and 386 (240 sessions, 600 files, 5 window sizes, force-kill/restart): zero crashes, zero stalls, zero session loss. |

## Install

Download the installer matching your OS from [Releases](https://github.com/MC5lan/WIN7Harness/releases/latest): `WIN7Harness-v*-amd64-Setup.exe` for 64-bit Windows 7, or `WIN7Harness-v*-386-Setup.exe` for 32-bit. For a portable build, download `WIN7Harness-v*-amd64-win7.zip` or `WIN7Harness-v*-386-win7.zip`; each ZIP contains only that architecture's EXE and WebView2 runtime (about 190–215 MB). Combined dual-architecture ZIPs are no longer published.

## Build from source

```bash
# Go 1.20.14 required; Win7 compatibility depends on this version
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags "-s -w -H=windowsgui" -o WIN7Harness-amd64.exe ./cmd/win7harness
CGO_ENABLED=0 GOOS=windows GOARCH=386   go build -ldflags "-s -w -H=windowsgui" -o WIN7Harness-386.exe   ./cmd/win7harness
```

The EXE alone cannot open the GUI: stage the matching WebView2 Fixed 109 runtime next to it (see `docs/webview2-ui.md`). For a full package run `scripts\fetch_webview2.ps1` and `build\build-release.ps1 -Test -WebView2`.

`-H=windowsgui` is required for GUI builds; without it Windows opens a console window next to the app. CLI modes such as `-run` and `-selftest` attach to the caller console (or allocate one) when needed.

## Benchmark baseline

`internal/bench` contains 22 end-to-end repair tasks that measure the model + tools + prompts together.

```bash
go run ./cmd/bench -list-tasks
go run ./cmd/bench -baseline docs/bench-baseline-v2.1.0-win7.json -gate
```

The public baseline is 22/22 from a real Win7 SP1 x64 VM run on 2026-11-30 (deepseek-flash, 258.2s); the v1.34.0 historical baseline remains in `docs/bench-baseline-v1.34.0.json`. Runs below the baseline fail the gate; the weekly `bench` workflow uploads JSON/Markdown reports as artifacts.

## Win7 validation

CI runs on windows-2022, so Win7 compatibility is validated on a real Win7 SP1 x86/x64 machine/VM:

```powershell
powershell -ExecutionPolicy Bypass -File scripts\win7_validation.ps1 `
  -Exe dist\WIN7Harness-amd64.exe `
  -Selftest dist\selftest_run.exe `
  -OutDir D:\win7-validation\amd64
```

It records the real OS/SP/architecture, app SHA-256, selftest results and optional bench results. `win7_verified:true` is only emitted on a real Win7 SP1 run with the product exe present. See [docs/win7-validation.md](docs/win7-validation.md).

Verified 2026-12-03 on a Win7 Ultimate SP1 x64 VM: the 3.1.0 amd64 and 386 (WOW64) UI probes both passed **111/111**, and both `-selftest --offline` runs passed **75 PASS / 0 FAIL / 2 SKIP**. The tray menu and settings dropdowns were confirmed by real VM screenshots; the amd64 per-architecture installer also passed the UI probe after silent installation. Native 32-bit Win7 is not covered yet. See [docs/win7-validation.md](docs/win7-validation.md).

## Documentation

- [CHANGELOG.md](CHANGELOG.md) — release history
- [docs/](docs/) — design notes, Win32 API notes, stress-test methodology and results
- [docs/threat-model.md](docs/threat-model.md) — assets, trust boundaries and non-goals
- [docs/known-limitations.md](docs/known-limitations.md) — current security and capability limits
- [docs/win7-validation.md](docs/win7-validation.md) — real Win7 SP1 validation and scheduling
- [docs/webview2-ui.md](docs/webview2-ui.md) — WebView2 Fixed 109 chat/session/settings/workspace/automation/extensions/remote/usage/diagnostics/notices/compare UI, Win7 notes and packaging
- [COMMERCIAL.md](COMMERCIAL.md) — commercial support

Chinese remains the primary language of this project; translated docs may lag behind.
