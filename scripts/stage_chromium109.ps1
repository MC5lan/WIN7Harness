# 把 Chromium 109 运行时复制到发布目录（dist\chromium109\<arch>）。
#
# 与 stage_webview2.ps1 同策略：下载与打包分开，普通 CLI 构建不会意外带上
# ~200MB 的浏览器。
#
# 用法：
#   powershell -ExecutionPolicy Bypass -File scripts\stage_chromium109.ps1 -Dist dist
#   powershell -ExecutionPolicy Bypass -File scripts\stage_chromium109.ps1 -Dist dist -Revision 1070054 -Arch x64

[CmdletBinding()]
param(
    [string]$Dist = "dist",
    [string]$Revision = "1070054",
    [ValidateSet("x64")]
    [string]$Arch = "x64",
    [string]$RuntimeRoot = ""
)

$ErrorActionPreference = "Stop"
$repo = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
if (-not $RuntimeRoot) {
    $RuntimeRoot = Join-Path $repo "third_party\chromium109\runtime"
}
if (-not [System.IO.Path]::IsPathRooted($Dist)) {
    $Dist = Join-Path (Get-Location) $Dist
}
$Dist = [System.IO.Path]::GetFullPath($Dist)

if (-not (Test-Path $Dist -PathType Container)) {
    throw "dist 目录不存在：$Dist"
}

$src = Join-Path $RuntimeRoot (Join-Path $Revision $Arch)
if (-not (Test-Path (Join-Path $src "chrome.exe") -PathType Leaf)) {
    throw ("Chromium 109 运行时缺失：{0}`n先运行 scripts\fetch_chromium109.ps1。" -f $src)
}

$dst = Join-Path $Dist (Join-Path "chromium109" $Arch)
if (Test-Path $dst) { Remove-Item -Recurse -Force $dst }
New-Item -ItemType Directory -Force -Path $dst | Out-Null
Copy-Item -Recurse -Force (Join-Path $src "*") $dst

Write-Host "staged $Arch -> $dst"
