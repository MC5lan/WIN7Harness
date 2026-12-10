# 下载并校验独立 Chromium 109（Win7 SP1 最后可用里程碑）的官方快照构建。
#
# 为什么是这个 revision：
#   - Chromium 官方快照桶（chromium-browser-snapshots）只发布连续构建；
#     M109 的分支点是 main@{#1070088}，之后 main 已是 110。
#   - revision 1070054 是分支点之前最后一个可用的 x64 构建，实测
#     chrome.exe FileVersion = 109.0.5414.0。
#   - 官方快照桶的 Win_x86 前缀下没有任何对象：32 位 Win7 不提供 Chromium，
#     走 WebView2 x86（见 docs/browser-core-decisions.md#ADR-008）。
#
# 哈希固定，保证发布可重建，不信任镜像后续内容。
#
# 用法：
#   powershell -ExecutionPolicy Bypass -File scripts\fetch_chromium109.ps1
#   powershell -ExecutionPolicy Bypass -File scripts\fetch_chromium109.ps1 -Force
#   powershell -ExecutionPolicy Bypass -File scripts\fetch_chromium109.ps1 -OutDir D:\cx109

[CmdletBinding()]
param(
    [string]$Revision = "1070054",
    [ValidateSet("x64", "x86")]
    [string]$Arch = "x64",
    [string]$OutDir = "",
    [switch]$Force
)

$ErrorActionPreference = "Stop"
$repo = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
if (-not $OutDir) {
    $OutDir = Join-Path $repo "third_party\chromium109\runtime"
}
$OutDir = [System.IO.Path]::GetFullPath($OutDir)
$cache = Join-Path $OutDir ".cache"

if ($Arch -ne "x64") {
    throw ("官方 Chromium 快照不提供 Win_{0} 构建（桶里没有该前缀）。" -f $Arch) +
          "`n32 位 Win7 请使用 WebView2 x86 固定版本运行时，见 docs/browser-core-decisions.md#ADR-008。"
}

# 快照 zip 的 SHA256。换 revision 时必须同步更新这里与 README。
$hashes = @{
    "1070054-x64" = "21796533e57b51ed8c6d20918a8735b2c0c794522255a1e34183e2d48ed9e19d"
}
$key = "{0}-{1}" -f $Revision, $Arch
if (-not $hashes.ContainsKey($key)) {
    throw "没有为 $key 固定 SHA256；先在 scripts\fetch_chromium109.ps1 与 README 中登记。"
}

New-Item -ItemType Directory -Force -Path $cache | Out-Null
$zip = Join-Path $cache ("chromium-snapshot.Win_{0}.{1}.chrome-win.zip" -f $Arch, $Revision)
$url = "https://storage.googleapis.com/chromium-browser-snapshots/Win_{0}/{1}/chrome-win.zip" -f $Arch, $Revision

if ($Force -or -not (Test-Path $zip -PathType Leaf)) {
    Write-Host "下载 Chromium $Revision ($Arch)..."
    $ok = $false
    try {
        Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $zip -TimeoutSec 900
        $ok = $true
    } catch {
        Write-Warning "Invoke-WebRequest 失败：$($_.Exception.Message)；尝试 curl.exe"
    }
    if (-not $ok) {
        & curl.exe --ssl-no-revoke -L --fail --retry 2 -o $zip $url
        if ($LASTEXITCODE -ne 0) { throw "下载失败：$url" }
    }
}

$actual = (Get-FileHash $zip -Algorithm SHA256).Hash.ToLowerInvariant()
if ($actual -ne $hashes[$key]) {
    throw ("SHA256 不匹配：`n  {0}`n  期望 {1}`n  实际 {2}" -f $zip, $hashes[$key], $actual)
}

$tmp = Join-Path $cache ("extract.{0}.{1}" -f $Revision, $Arch)
if (Test-Path $tmp) { Remove-Item -Recurse -Force $tmp }
New-Item -ItemType Directory -Force -Path $tmp | Out-Null
Expand-Archive -Path $zip -DestinationPath $tmp -Force

$src = Join-Path $tmp "chrome-win"
$exe = Join-Path $src "chrome.exe"
if (-not (Test-Path $exe -PathType Leaf)) {
    throw "包内没有 chrome.exe：$src"
}

# 版本闸门：钉死的 revision 必须真的是 109，否则 Win7 上根本起不来。
$ver = (Get-Item $exe).VersionInfo.FileVersion
if (-not ($ver -like "109.*")) {
    throw ("版本不符：{0} 的 chrome.exe 是 {1}，期望 109.x。`n" -f $Revision, $ver) +
          "  revision 必须在 M109 分支点 1070088 之前。"
}

$dst = Join-Path $OutDir (Join-Path $Revision $Arch)
if (Test-Path $dst) { Remove-Item -Recurse -Force $dst }
New-Item -ItemType Directory -Force -Path $dst | Out-Null
Copy-Item -Recurse -Force (Join-Path $src "*") $dst
Remove-Item -Recurse -Force $tmp

Write-Host "已写入 $dst"
Write-Host ("版本 {0}；revision {1}；SHA256 {2}" -f $ver, $Revision, $hashes[$key])
Write-Host "完成。运行时目录：$OutDir"
