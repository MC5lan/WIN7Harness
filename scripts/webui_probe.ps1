param(
  [string]$Exe = (Join-Path (Split-Path -Parent $PSScriptRoot) 'dist\WIN7Harness-amd64.exe'),
  [string]$Runtime = '',
  # 不要叫 $Home：Windows PowerShell 的 $HOME 是只读自动变量，参数绑定会直接失败。
  [Alias('Home')][string]$ProbeHome = '',
  [string]$Report = '',
  [int]$TimeoutSec = 180
)

$ErrorActionPreference = 'Stop'
if (-not $ProbeHome) { $ProbeHome = Join-Path $env:TEMP ('win7h-webui-probe-' + [guid]::NewGuid().ToString('N')) }
if (-not $Report) { $Report = Join-Path $ProbeHome 'webui-probe-report.json' }
New-Item -ItemType Directory -Force -Path $ProbeHome | Out-Null
Remove-Item $Report -Force -ErrorAction SilentlyContinue
if ($Runtime) { $env:WIN7H_WEBVIEW2_RUNTIME = $Runtime }
$env:WIN7HARNESS_HOME = $ProbeHome
$env:WIN7H_WEBCHAT_TEST_REPORT = $Report
$p = Start-Process -FilePath $Exe -ArgumentList '-ui=webview2' -PassThru
$deadline = (Get-Date).AddSeconds($TimeoutSec)
while ((Get-Date) -lt $deadline) {
  if (Test-Path $Report) { break }
  if ($p.HasExited) { break }
  Start-Sleep -Milliseconds 500
}
if (Test-Path $Report) {
  Write-Output ('REPORT=' + $Report)
  Write-Output ('SIZE=' + (Get-Item $Report).Length)
  exit 0
}
if (-not $p.HasExited) { Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue }
Write-Error 'WebUI probe timed out before writing a report.'
exit 1
