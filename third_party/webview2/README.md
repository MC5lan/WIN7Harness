# WIN7 Harness WebView2 fixed runtime

This directory contains the **WebView2 Fixed Version 109** runtime used by the
experimental WebView2 UI. The binaries are downloaded by
`scripts/fetch_webview2.ps1`; they are intentionally not committed.

Win7 support:

- WebView2 Runtime **109.0.1518.78** is the last known fixed-version runtime
  that starts on Windows 7 SP1.
- Version 109 is frozen: Microsoft no longer ships security updates for it on
  Windows 7. Treat the embedded browser as a local renderer, not as a general
  web browser.
- The UI must only load local assets, must disable external navigation, and
  must not execute HTML from model output without sanitization.

Fetch both architectures:

```powershell
powershell -ExecutionPolicy Bypass -File scripts\fetch_webview2.ps1
```

Resulting layout:

```text
third_party/webview2/runtime/109.0.1518.78/
  x64/
    msedgewebview2.exe
    ...
  x86/
    msedgewebview2.exe
    ...
```

The installer or portable zip should copy the architecture matching the
running executable next to `WIN7Harness.exe` under `WebView2/109.0.1518.78/`
and pass that directory as `BrowserExecutableFolder`.

Release packaging uses `scripts/stage_webview2.ps1 -Slim` (default
`conservative`: keep only `en-US`/`zh-CN` locale packs, drop Widevine/PDF;
`-SlimProfile full` additionally drops telemetry/AI/service DLLs, NaCl and
software-GL bits after Win7 SP1 validation).

## Sources and licenses

- Runtime source: NuGet packages `WebView2.Runtime.X64` and
  `WebView2.Runtime.X86`, version `109.0.1518.78`.
- These packages repackage the Microsoft WebView2 Fixed Version runtime.
  The Microsoft license is copied to each runtime directory as `LICENSE.txt`.
- The pure-Go host is a local fork of
  `github.com/jchv/go-webview2` (MIT), pinned in `third_party/go-webview2`.
  The fork adds an explicit `BrowserExecutableFolder` option; the upstream
  loader's `WEBVIEW2_BROWSER_EXECUTABLE_FOLDER` override was unreliable when
  set after process start.

Keep `THIRD_PARTY_NOTICES.md` and the runtime `LICENSE.txt` with every
distributed package.
