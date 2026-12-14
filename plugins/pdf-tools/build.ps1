# 鏋勫缓 pdf-tools 鎻掍欢锛屽苟鎵撳寘鎴愬彲鏈湴瀹夎鐨?ZIP
$ErrorActionPreference = 'Stop'
Push-Location $PSScriptRoot
try {
    $env:CGO_ENABLED = '0'
    go build -trimpath -ldflags "-s -w" -o pdf-tools.exe .
    if ($LASTEXITCODE -ne 0) { throw '鏋勫缓澶辫触' }
    $ver = (Get-Content harness-plugin.json -Raw -Encoding UTF8 | ConvertFrom-Json).version
    $zip = "pdf-tools-$ver.zip"
    Remove-Item $zip -ErrorAction SilentlyContinue
    $files = @('harness-plugin.json', 'pdf-tools.exe')
    if (Test-Path plugin.sig.json) { $files += 'plugin.sig.json' }
    Compress-Archive -Path $files -DestinationPath $zip -Force
    Write-Host "宸茬敓鎴?pdf-tools.exe 涓?$zip"
} finally {
    Pop-Location
}
