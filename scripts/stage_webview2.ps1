# Copies the WebView2 Fixed Version runtime next to the built exe.
#
# The final UI will call this from build-release.ps1 / the installer staging
# step. It is kept separate so a normal CLI-only build does not accidentally ship
# ~900MB of browser runtime before the WebView2 UI is enabled.
#
# Usage:
#   powershell -ExecutionPolicy Bypass -File scripts\stage_webview2.ps1 -Dist dist

[CmdletBinding()]
param(
    [string]$Dist = "dist",
    [string]$Version = "109.0.1518.78",
    [string]$RuntimeRoot = "",
    [ValidateSet("x64", "x86")]
    [string[]]$Arch = @("x64", "x86")
)

$ErrorActionPreference = "Stop"
$repo = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
if (-not $RuntimeRoot) {
    $RuntimeRoot = Join-Path $repo "third_party\webview2\runtime"
}
if (-not [System.IO.Path]::IsPathRooted($Dist)) {
    $Dist = Join-Path (Get-Location) $Dist
}
$Dist = [System.IO.Path]::GetFullPath($Dist)
if (-not (Test-Path $Dist -PathType Container)) {
    throw "dist directory not found: $Dist"
}
foreach ($a in $Arch) {
    $src = Join-Path $RuntimeRoot (Join-Path $Version $a)
    if (-not (Test-Path (Join-Path $src "msedgewebview2.exe") -PathType Leaf)) {
        throw "WebView2 runtime missing: $src`nRun scripts\fetch_webview2.ps1 first."
    }
    $dst = Join-Path $Dist (Join-Path "WebView2" (Join-Path $Version $a))
    if (Test-Path $dst) { Remove-Item -Recurse -Force $dst }
    New-Item -ItemType Directory -Force -Path $dst | Out-Null
    Copy-Item -Recurse -Force (Join-Path $src "*") $dst
    Write-Host "staged $a -> $dst"
}
