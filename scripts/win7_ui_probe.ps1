# Win7 真机/VM 上的 WebView2 UI 探针。
# 使用内置 test_probe.js：启动产品 exe，等待页面把报告写到 WIN7H_WEBCHAT_TEST_REPORT。
# 用法：
#   powershell -ExecutionPolicy Bypass -File scripts\win7_ui_probe.ps1 -Exe dist\WIN7Harness-amd64.exe -OutDir D:\win7-validation\amd64
#   -TimeoutSec 等待报告的最长秒数（默认 600；慢速 Win7 VM 可再调大）。
#   -AllowNonWin7 仅用于开发机 smoke，不能作为 Win7 验证证据。

param(
  [Parameter(Mandatory=$true)][string]$Exe,
  [string]$Runtime = "",
  [string]$OutDir = "",
  [string]$Report = "",
  [int]$TimeoutSec = 600,
  [switch]$AllowNonWin7
)

$ErrorActionPreference = "Stop"

if (-not (Test-Path $Exe)) { throw "找不到产品 exe：$Exe" }
$exeFull = (Resolve-Path $Exe).Path
$exeDir = Split-Path $exeFull -Parent
$exeName = Split-Path $exeFull -Leaf

$os = [Environment]::OSVersion.Version
$isWin7 = ($os.Major -eq 6 -and $os.Minor -eq 1)
if (-not $isWin7 -and -not $AllowNonWin7) {
  throw "当前系统不是 Windows 7/2008 R2（$($os.ToString())）。真机验证请直接在 Win7 SP1 上运行；开发机 smoke 请加 -AllowNonWin7。"
}

if ((-not $OutDir -or $OutDir.Trim() -eq "")) { $OutDir = Join-Path (Get-Location) "win7-ui-probe" }
if (-not (Test-Path $OutDir)) { New-Item -ItemType Directory -Force -Path $OutDir | Out-Null }
$outFull = (Resolve-Path $OutDir).Path

if ((-not $Report -or $Report.Trim() -eq "")) { $Report = Join-Path $outFull "webview2-ui-probe-$exeName.json" }
$reportFull = $Report

if ((-not $Runtime -or $Runtime.Trim() -eq "")) {
  if ($exeName -match "386|x86") { $arch = "x86" } else { $arch = "x64" }
  $Runtime = Join-Path $exeDir ("WebView2\109.0.1518.78\" + $arch)
}
if (-not (Test-Path (Join-Path $Runtime "msedgewebview2.exe"))) {
  throw "WebView2 Fixed 109 运行时未找到：$Runtime"
}

$homeDir = Join-Path $outFull ("data-" + $exeName)
if (Test-Path $homeDir) { Remove-Item -Recurse -Force $homeDir }
New-Item -ItemType Directory -Force -Path $homeDir | Out-Null
if (Test-Path $reportFull) { Remove-Item $reportFull -Force }

$env:WIN7H_WEBCHAT_TEST_REPORT = $reportFull
$env:WIN7HARNESS_HOME = $homeDir
$env:WIN7H_WEBVIEW2_RUNTIME = (Resolve-Path $Runtime).Path

$proc = Start-Process -FilePath $exeFull -PassThru
$deadline = (Get-Date).AddSeconds($TimeoutSec)
while ((Get-Date) -lt $deadline -and -not (Test-Path $reportFull)) {
  Start-Sleep -Milliseconds 500
}
if (-not $proc.HasExited) {
  Stop-Process -Id $proc.Id -Force -ErrorAction SilentlyContinue
}

if (-not (Test-Path $reportFull)) {
  throw "60 秒内没有收到 UI 探针报告。检查 exe 是否能启动、运行时版本与 %LOCALAPPDATA% 权限。"
}

$raw = [IO.File]::ReadAllText($reportFull)
$ok = [regex]::IsMatch($raw, '(?m)^  "ok"\s*:\s*true\b')
$failures = [regex]::Match($raw, '"failures"\s*:\s*\[([\s\S]*?)\]').Groups[1].Value
$checkCount = [regex]::Match($raw, '"checks"\s*:\s*\[([\s\S]*?)\]\s*,\s*"failures"').Groups[1].Value
$failCount = ([regex]::Matches($failures, '"name"\s*:')).Count
$checkTotal = ([regex]::Matches($checkCount, '"name"\s*:')).Count

$md = Join-Path $outFull ("webview2-ui-probe-" + $exeName + ".md")
$lines = @(
  "# WebView2 UI 探针",
  "",
  "- OS: $($os.ToString())",
  "- Win7 SP1: $isWin7",
  "- Exe: $exeFull",
  "- Runtime: $($env:WIN7H_WEBVIEW2_RUNTIME)",
  "- Report: $reportFull",
  "- Checks: $checkTotal",
  "- Failures: $failCount",
  "- OK: $ok",
  ""
)
$lines | Set-Content -Encoding UTF8 $md

Write-Host ("UI probe: ok=$ok checks=$checkTotal failures=$failCount")
Write-Host ("Report: $reportFull")
Write-Host ("Summary: $md")

if (-not $ok -or $failCount -gt 0) { exit 1 }
exit 0
