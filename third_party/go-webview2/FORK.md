# Local fork of go-webview2

This directory is a pin of
`github.com/jchv/go-webview2@v0.0.0-20260205173254-56598839c808`
plus one small patch:

- `webview.go`: add `WebViewOptions.BrowserExecutableFolder`.
- `pkg/edge/chromium.go`: pass that folder to
  `CreateCoreWebView2EnvironmentWithOptions` as `browserExecutableFolder`.

The upstream loader only exposed a process-global
`WEBVIEW2_BROWSER_EXECUTABLE_FOLDER` override. Setting it after Go package
initialization was unreliable, and a packaged application must explicitly
select the Fixed Version 109 runtime shipped in its own directory.

The upstream MIT license is retained in `LICENSE`. The fork is needed only
until the upstream project exposes the same option; remove the `replace`
directive in the root `go.mod` when it does.
