[CmdletBinding()]
param(
  [string]$Tag = $env:TAG,
  [string]$AssetsDir = 'release-assets'
)

$ErrorActionPreference = 'Stop'
if (-not $Tag) { throw 'TAG is required' }
if (-not $env:GITEE_TOKEN) { throw 'GITEE_TOKEN is required' }
$ver = $Tag -replace '^v', ''
$repo = 'mc5lan/WIN7Harness'
$api = "https://gitee.com/api/v5/repos/$repo"
$root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$dir = Join-Path $root $AssetsDir
if (-not (Test-Path $dir)) { throw "assets dir not found: $dir" }

function Invoke-Gitee([string]$Method, [string]$Path) {
  $h = @{ Authorization = "token $env:GITEE_TOKEN" }
  $r = & curl.exe --ssl-no-revoke -sS -X $Method -H "Authorization: token $env:GITEE_TOKEN" "$api$Path" 2>&1
  if ($LASTEXITCODE -ne 0) { throw "gitee api failed: $r" }
  $text = ($r -join '')
  if (-not $text -or $text -eq 'null') { return $null }
  return ($text | ConvertFrom-Json)
}

function Split-ReleaseFile([string]$Path, [int]$ChunkBytes) {
  $parts = @(Get-ChildItem -Path (Split-Path $Path -Parent) -Filter ([System.IO.Path]::GetFileName($Path) + '.*') -File | Where-Object { $_.Name -match '\.\d{3}$' })
  if ($parts.Count -gt 0) { return @($parts | Sort-Object Name) }
  $in = [System.IO.File]::OpenRead($Path)
  $buf = New-Object byte[] (4 * 1024 * 1024)
  $idx = 1
  $out = $null
  $made = @()
  try {
    while (($n = $in.Read($buf, 0, $buf.Length)) -gt 0) {
      if ($null -eq $out) {
        $partPath = '{0}.{1}' -f $Path, $idx.ToString('000')
        $out = [System.IO.File]::Create($partPath)
        $made += Get-Item $partPath
        Write-Host "part $partPath"
      }
      $out.Write($buf, 0, $n)
      if ($out.Length -ge $ChunkBytes) { $out.Dispose(); $out = $null; $idx++ }
    }
  } finally {
    if ($null -ne $out) { $out.Dispose() }
    $in.Dispose()
  }
  return @($made)
}

$big = @(
  "WIN7Harness-v$ver-amd64-Setup.exe",
  "WIN7Harness-v$ver-386-Setup.exe",
  "WIN7Harness-v$ver-amd64-win7.zip",
  "WIN7Harness-v$ver-386-win7.zip"
)
$partsMap = @{}
foreach ($name in $big) {
  $path = Join-Path $dir $name
  if (-not (Test-Path $path)) { throw "missing asset: $name" }
  # 80MB: 控制附件总数；引导器按运行时发现的片数下载。
  $partsMap[$name] = @(Split-ReleaseFile $path (80 * 1024 * 1024))
}

function Write-JoinScript([string]$Out, [string[]]$Targets) {
  $lines = @('@echo off', 'cd /d "%~dp0"')
  foreach ($t in $Targets) {
    $ps = @($partsMap[$t])
    if ($ps.Count -eq 0) { continue }
    $line = 'copy /b ' + (($ps | ForEach-Object { '"' + $_.Name + '"' }) -join ' + ') + ' "' + $t + '"'
    $lines += $line
  }
  $lines += 'echo Merge complete.'
  Set-Content -Path (Join-Path $dir $Out) -Value $lines -Encoding ASCII
}
Write-JoinScript 'JOIN-amd64.bat' @("WIN7Harness-v$ver-amd64-Setup.exe", "WIN7Harness-v$ver-amd64-win7.zip")
Write-JoinScript 'JOIN-386.bat' @("WIN7Harness-v$ver-386-Setup.exe", "WIN7Harness-v$ver-386-win7.zip")

$readme = @"
WIN7 Harness $Tag - Gitee mirror
================================

Download WIN7Harness-Gitee-Downloader.exe and run it. It detects x64/x86,
downloads the matching split parts, verifies SHA-256 and starts the installer.

Manual merge: run JOIN-amd64.bat or JOIN-386.bat in this directory.
Do not mix parts from different files.

GitHub original: https://github.com/MC5lan/WIN7Harness/releases/tag/$Tag
"@
Set-Content -Path (Join-Path $dir 'README-GITEE.txt') -Value $readme -Encoding UTF8

$bodyFile = Join-Path $dir 'gitee-body.txt'
$body = @"
WIN7 Harness $Tag

GitHub mirror: https://github.com/MC5lan/WIN7Harness/releases/tag/$Tag
See README-GITEE.txt for split installers and join scripts.
"@
Set-Content -Path $bodyFile -Value $body -Encoding UTF8

$upload = @(
  'latest.json',
  'SHA256SUMS.txt',
  'WIN7Harness-386.exe',
  'WIN7Harness-amd64.exe',
  'WIN7Harness-Gitee-Downloader.exe',
  'README-GITEE.txt',
  'JOIN-amd64.bat',
  'JOIN-386.bat'
)
foreach ($k in $partsMap.Keys) { $upload += @($partsMap[$k] | ForEach-Object { $_.Name }) }

$sumLines = foreach ($n in $upload) {
  $f = Join-Path $dir $n
  if (Test-Path $f) { '{0}  {1}' -f (Get-FileHash $f -Algorithm SHA256).Hash.ToLower(), $n }
}
Set-Content -Path (Join-Path $dir 'GITEE-SHA256SUMS.txt') -Value $sumLines -Encoding UTF8
$upload += 'GITEE-SHA256SUMS.txt'

$release = Invoke-Gitee 'GET' "/releases/tags/$Tag"
if (-not $release -or -not $release.id) {
  $cid = & curl.exe --ssl-no-revoke -sS -X POST `
    --data-urlencode "access_token=$env:GITEE_TOKEN" `
    --data-urlencode "tag_name=$Tag" `
    --data-urlencode "name=WIN7 Harness $Tag" `
    --data-urlencode "target_commitish=main" `
    --data-urlencode "prerelease=false" `
    --data-urlencode "body@$bodyFile" `
    "$api/releases" 2>&1
  if ($LASTEXITCODE -ne 0) { throw "create release failed: $cid" }
  $release = ($cid -join '') | ConvertFrom-Json
  if (-not $release.id) { throw "create release returned no id: $cid" }
}
Write-Host "Gitee release id=$($release.id)"

$existing = @($release.assets | ForEach-Object { $_.name })
foreach ($n in $upload) {
  $f = Join-Path $dir $n
  if (-not (Test-Path $f)) { Write-Host "missing $n"; continue }
  if ($existing -contains $n) { Write-Host "skip existing $n"; continue }
  Write-Host "uploading $n ($([math]::Round((Get-Item $f).Length / 1MB, 1)) MB)"
  $resp = & curl.exe --ssl-no-revoke -sS --connect-timeout 30 --max-time 900 --retry 2 --retry-delay 5 -X POST -F "access_token=$env:GITEE_TOKEN" -F "file=@$f" "$api/releases/$($release.id)/attach_files" 2>&1
  if ($LASTEXITCODE -ne 0) { throw "upload $n failed: $resp" }
  $j = ($resp -join '') | ConvertFrom-Json
  Write-Host "uploaded $($j.name)"
}

$final = Invoke-Gitee 'GET' "/releases/$($release.id)"
$names = @($final.assets | ForEach-Object { $_.name })
$missing = @($upload | Where-Object { $names -notcontains $_ })
if ($missing.Count -gt 0) { throw "Gitee assets missing: $($missing -join ', ')" }
Write-Host "Gitee sync complete: $($names.Count) assets"
