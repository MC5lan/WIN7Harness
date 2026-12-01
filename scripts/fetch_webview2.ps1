# Fetches the WebView2 Fixed Version runtime used by the WebView2 UI.
#
# Win7 SP1 is supported only by WebView2 109.x. The runtime is large (~440 MB
# extracted per architecture), so it is downloaded into a gitignored cache and
# copied into the release package by the packaging step.
#
# Examples:
#   powershell -ExecutionPolicy Bypass -File scripts\fetch_webview2.ps1
#   powershell -ExecutionPolicy Bypass -File scripts\fetch_webview2.ps1 -Arch x64
#   powershell -ExecutionPolicy Bypass -File scripts\fetch_webview2.ps1 -Force

[CmdletBinding()]
param(
    [string]$Version = "109.0.1518.78",
    [ValidateSet("x64", "x86")]
    [string[]]$Arch = @("x64", "x86"),
    [string]$OutDir = "",
    [switch]$Force
)

$ErrorActionPreference = "Stop"
$repo = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
if (-not $OutDir) {
    $OutDir = Join-Path $repo "third_party\webview2\runtime"
}
$OutDir = [System.IO.Path]::GetFullPath($OutDir)
$cache = Join-Path $OutDir ".cache"

# NuGet package hashes. They pin the exact runtime bytes so a release can be
# rebuilt without trusting whatever the package feed serves later.
$hashes = @{
    x64 = "7016c03ed2ec423fe68c187f4068ccdfafd49a52e59e7c55792142e8d8334906"
    x86 = "6686674da8f48b4ee6e90df85fa68a1c717311cd29d88e950ff7f0fdbd12e05b"
}
$pkgNames = @{ x64 = "WebView2.Runtime.X64"; x86 = "WebView2.Runtime.X86" }

New-Item -ItemType Directory -Force -Path $cache | Out-Null

foreach ($a in $Arch) {
    $pkg = $pkgNames[$a]
    $nupkg = Join-Path $cache ("{0}.{1}.nupkg" -f $pkg, $Version)
    $url = "https://www.nuget.org/api/v2/package/{0}/{1}" -f $pkg, $Version
    if ($Force -or -not (Test-Path $nupkg -PathType Leaf)) {
        Write-Host "下载 $pkg $Version ($a)..."
        $ok = $false
        try {
            Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $nupkg -TimeoutSec 600
            $ok = $true
        } catch {
            Write-Warning "Invoke-WebRequest 失败：$($_.Exception.Message)；尝试 curl.exe"
        }
        if (-not $ok) {
            & curl.exe --ssl-no-revoke -L --fail --retry 2 -o $nupkg $url
            if ($LASTEXITCODE -ne 0) { throw "下载失败：$url" }
        }
    }

    $actual = (Get-FileHash $nupkg -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($actual -ne $hashes[$a]) {
        throw "SHA256 不匹配：$nupkg`n期望 $($hashes[$a])`n实际 $actual"
    }

    $zip = Join-Path $cache ("{0}.{1}.zip" -f $pkg, $Version)
    Copy-Item $nupkg $zip -Force
    $tmp = Join-Path $cache ("{0}.{1}.extract" -f $pkg, $Version)
    if (Test-Path $tmp) { Remove-Item -Recurse -Force $tmp }
    New-Item -ItemType Directory -Force -Path $tmp | Out-Null
    Expand-Archive -Path $zip -DestinationPath $tmp -Force

    $src = Join-Path $tmp "contentFiles\any\any\WebView2"
    if (-not (Test-Path (Join-Path $src "msedgewebview2.exe") -PathType Leaf)) {
        throw "包内没有找到 WebView2 运行时：$src"
    }
    $dst = Join-Path $OutDir (Join-Path $Version $a)
    if (Test-Path $dst) { Remove-Item -Recurse -Force $dst }
    New-Item -ItemType Directory -Force -Path $dst | Out-Null
    Copy-Item -Recurse -Force (Join-Path $src "*") $dst
    $lic = Join-Path $tmp "LICENSE.txt"
    if (Test-Path $lic -PathType Leaf) {
        Copy-Item $lic (Join-Path $dst "LICENSE.txt") -Force
    }
    Remove-Item -Recurse -Force $tmp
    Write-Host "已写入 $dst"
}

Write-Host "完成。运行时目录：$OutDir"
