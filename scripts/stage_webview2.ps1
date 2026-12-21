# Copies the WebView2 Fixed Version runtime next to the built exe.
#
# The final UI will call this from build-release.ps1 / the installer staging
# step. It is kept separate so a normal CLI-only build does not accidentally ship
# ~900MB of browser runtime before the WebView2 UI is enabled.
#
# Usage:
#   powershell -ExecutionPolicy Bypass -File scripts\stage_webview2.ps1 -Dist dist
#   powershell -ExecutionPolicy Bypass -File scripts\stage_webview2.ps1 -Dist dist -Slim
#   powershell -ExecutionPolicy Bypass -File scripts\stage_webview2.ps1 -Dist dist -Slim -SlimProfile full
#
# Slim profiles:
#   conservative (default): keep zh-CN/en-US locales; drop WidevineCdm, mspdf.dll,
#     PdfPreview. Safe for Win7 UI rendering (verified on Win11 probe).
#   full: additionally drop Edge telemetry/AI/service DLLs, NaCl, 100%/200% paks,
#     dwritemin, vulkan-1 and libEGL. Must pass a Win7 SP1 regression gate before
#     switching the release workflow to this profile.

[CmdletBinding()]
param(
    [string]$Dist = "dist",
    [string]$Version = "109.0.1518.78",
    [string]$RuntimeRoot = "",
    [ValidateSet("x64", "x86")]
    [string[]]$Arch = @("x64", "x86"),
    # Copy only the files the local app needs (zh-CN/en-US locales, no PDF/DRM;
    # full profile additionally drops telemetry/AI/services/NaCl/software-GL bits).
    [switch]$Slim,
    [ValidateSet("conservative", "full")]
    [string]$SlimProfile = "conservative"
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
$SlimKeepLocales = @("en-US.pak", "zh-CN.pak")
$SlimFilesBase = @("mspdf.dll")
$SlimDirsBase = @("WidevineCdm", "PdfPreview")
$SlimFilesFull = @(
    "dual_engine_adapter_x64.dll", "dual_engine_adapter_x86.dll",
    "onnxruntime.dll", "learning_tools.dll", "oneauth.dll", "oneds.dll",
    "mip_core.dll", "mip_protection_sdk.dll", "telclient.dll", "wdag.dll",
    "augloop_client.dll", "wns_push_client.dll", "microsoft_shell_integration.dll",
    "onramp.dll", "microsoft_apis.dll", "notification_helper.exe",
    "msedge_wer.dll", "eventlog_provider.dll", "delegatedWebFeatures.sccd",
    "prefs_enclave_x64.dll", "dwritemin.dll", "vulkan-1.dll", "libEGL.dll",
    "nacl64.exe", "nacl_irt_x86_64.nexe", "nacl_irt_x86_32.nexe",
    "msedge_100_percent.pak", "msedge_200_percent.pak"
)
$RequiredFiles = @(
    "msedgewebview2.exe", "msedge.dll", "msedge_elf.dll", "ffmpeg.dll",
    "libsmartscreenn.dll", "v8_context_snapshot.bin", "resources.pak", "icudtl.dat",
    "Locales\en-US.pak", "Locales\zh-CN.pak"
)
$RequiredFilesPerArch = @{
    x64 = "EBWebView\x64\EmbeddedBrowserWebView.dll"
    x86 = "EBWebView\x86\EmbeddedBrowserWebView.dll"
}
function Get-DirBytes([string]$Path) {
    if (-not (Test-Path $Path -PathType Container)) { return 0 }
    $sum = 0
    foreach ($f in (Get-ChildItem $Path -Recurse -File -ErrorAction SilentlyContinue)) { $sum += $f.Length }
    return $sum
}
function Remove-SlimItems([string]$Root, [string]$Profile) {
    foreach ($name in $SlimFilesBase) {
        $p = Join-Path $Root $name
        if (Test-Path $p -PathType Leaf) { Remove-Item $p -Force }
    }
    foreach ($name in $SlimDirsBase) {
        $p = Join-Path $Root $name
        if (Test-Path $p -PathType Container) { Remove-Item $p -Recurse -Force }
    }
    $locales = Join-Path $Root "Locales"
    if (Test-Path $locales -PathType Container) {
        foreach ($f in (Get-ChildItem $locales -Filter "*.pak" -File -ErrorAction SilentlyContinue)) {
            if ($SlimKeepLocales -notcontains $f.Name) { Remove-Item $f.FullName -Force }
        }
    }
    if ($Profile -eq "full") {
        foreach ($name in $SlimFilesFull) {
            $p = Join-Path $Root $name
            if (Test-Path $p -PathType Leaf) { Remove-Item $p -Force }
        }
    }
}
function Assert-SlimRuntime([string]$Root, [string]$ArchName) {
    $missing = @()
    foreach ($rel in $RequiredFiles) {
        if (-not (Test-Path (Join-Path $Root $rel) -PathType Leaf)) { $missing += $rel }
    }
    $archRel = $RequiredFilesPerArch[$ArchName]
    if ($archRel -and -not (Test-Path (Join-Path $Root $archRel) -PathType Leaf)) { $missing += $archRel }
    if ($missing.Count -gt 0) {
        throw ("裁剪后的 WebView2 运行时缺少必需文件（" + $ArchName + "）：" + ($missing -join ", "))
    }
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
    if ($Slim) {
        $before = Get-DirBytes $dst
        Remove-SlimItems $dst $SlimProfile
        Assert-SlimRuntime $dst $a
        $after = Get-DirBytes $dst
        $saved = [math]::Round(($before - $after) / 1MB, 1)
        $final = [math]::Round($after / 1MB, 1)
        Write-Host ("staged {0} -> {1} (slim={2}, {3} MB -> {4} MB, saved {5} MB)" -f $a, $dst, $SlimProfile, [math]::Round($before / 1MB, 1), $final, $saved)
    } else {
        Write-Host "staged $a -> $dst"
    }
}
