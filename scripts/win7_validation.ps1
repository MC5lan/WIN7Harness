# WIN7Harness Win7 validation.
#
# Runs on a real Windows 7 SP1 machine (x86 or x64). It does not pretend that
# windows-2022 CI is Win7: the report records the actual OS and marks
# win7_verified=false when run elsewhere.
#
# Examples (from the repo root):
#   powershell -ExecutionPolicy Bypass -File scripts\win7_validation.ps1
#   powershell -ExecutionPolicy Bypass -File scripts\win7_validation.ps1 -Build
#   powershell -ExecutionPolicy Bypass -File scripts\win7_validation.ps1 -Bench -Build
#   powershell -ExecutionPolicy Bypass -File scripts\win7_validation.ps1 -AllowNonWin7
#   powershell -ExecutionPolicy Bypass -File scripts\win7_validation.ps1 -AllowNonWin7 -BrowserSmoke
#
# -BrowserSmoke opens dist\chromium109\x64\chrome.exe to take a headless
# screenshot of the local fixture site (http://127.0.0.1:18080/form.html).
# Start `go run ./cmd/browsersite` first; if it is not running the report
# records browser_smoke=skip with the reason.
#
# -Repo points at the repository root when the script is copied outside it
# (for example C:\win7val). It is only needed for dist\version.txt, the bench
# baseline under docs\, and dist\chromium109 when -BrowserSmoke is used.
#
# -Build uses the local Go 1.20.x toolchain to build selftest_run.exe and,
# with -Bench, bench.exe. It does not build the GUI exe.
#
# Bench credentials come from BENCH_BASE_URL / BENCH_API_KEY / BENCH_MODEL
# (or -BaseURL / -Model). Do not pass API keys on the command line.
# On Win7, pass -Go C:\go1.20\bin\go.exe when go.exe is not on PATH.

[CmdletBinding()]
param(
    [string]$Exe = "",
    [string]$Selftest = "",
    [string]$OutDir = "",
    [string]$Workspace = "",
    [string]$Repo = "",
    [switch]$Bench,
    [string]$BenchExe = "",
    [string]$Go = "",
    [string]$BaseURL = "",
    [string]$Model = "",
    [switch]$Build,
    [switch]$AllowNonWin7,
    [switch]$BrowserSmoke,
    [switch]$Keep
)

$ErrorActionPreference = "Stop"
$scriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
if ($Repo) {
    $repo = (Resolve-Path -LiteralPath $Repo -ErrorAction Stop).Path
} else {
    $repo = Split-Path -Parent $scriptDir
}
$stamp = Get-Date -Format "yyyyMMdd-HHmmss"

if (-not $OutDir) {
    $OutDir = Join-Path $env:TEMP ("win7h-validation-" + $stamp)
}
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
if (-not $Workspace) {
    $Workspace = Join-Path $OutDir "workspace"
}
New-Item -ItemType Directory -Force -Path $Workspace | Out-Null
$homeDir = Join-Path $OutDir "home"
New-Item -ItemType Directory -Force -Path $homeDir | Out-Null

function JsonEscape([string]$s) {
    if ($null -eq $s) { return "" }
    $s = $s.Replace("\", "\\").Replace('"', '\"')
    $s = $s.Replace("`r", "\r").Replace("`n", "\n").Replace("`t", "\t")
    return $s
}

function JsonBool([bool]$b) {
    if ($b) { return "true" }
    return "false"
}

function Get-Sha256([string]$path) {
    if (-not $path -or -not (Test-Path $path -PathType Leaf)) { return "" }
    $sha = [System.Security.Cryptography.SHA256]::Create()
    $fs = [System.IO.File]::OpenRead($path)
    try {
        $hash = $sha.ComputeHash($fs)
        return (($hash | ForEach-Object { $_.ToString("x2") }) -join "")
    } finally {
        $fs.Close()
        $sha.Clear()
    }
}

function Get-ChromiumVersion([string]$chrome) {
    $result = @{ version = ""; source = "" }
    $verOut = Join-Path $OutDir "browser-smoke-version.log"
    $verErr = Join-Path $OutDir "browser-smoke-version.stderr.log"
    $verProfile = Join-Path $OutDir "browser-smoke-version-profile"
    # Windows 上 chrome.exe 是 GUI 子系统程序，裸 --version 既不打印也会拉起
    # 浏览器进程；用 --headless 让它立即退出。109 在该模式下 stdout 仍为空，
    # 因此再回退到 exe 的文件版本信息。
    try {
        Remove-Item $verOut -Force -ErrorAction SilentlyContinue
        Remove-Item $verErr -Force -ErrorAction SilentlyContinue
        $verArgs = @(
            "--headless",
            "--no-first-run",
            "--no-default-browser-check",
            "--user-data-dir=`"$verProfile`"",
            "--version"
        )
        $p = Start-Process -FilePath $chrome -ArgumentList $verArgs -PassThru -NoNewWindow `
            -RedirectStandardOutput $verOut -RedirectStandardError $verErr
        if (-not $p.WaitForExit(10000)) {
            $oldEAP = $ErrorActionPreference
            $ErrorActionPreference = "Continue"
            try { & taskkill.exe /PID $p.Id /T /F | Out-Null } catch { }
            $ErrorActionPreference = $oldEAP
            $p.WaitForExit(5000) | Out-Null
        }
        if (Test-Path $verOut -PathType Leaf) {
            $text = [System.IO.File]::ReadAllText($verOut)
            $m = [regex]::Match($text, "(\d+\.\d+\.\d+\.\d+)")
            if ($m.Success) {
                $result["version"] = $m.Groups[1].Value
                $result["source"] = "headless_version"
                return $result
            }
        }
    } catch {
    } finally {
        Remove-Item $verProfile -Recurse -Force -ErrorAction SilentlyContinue
    }
    try {
        $vi = [System.Diagnostics.FileVersionInfo]::GetVersionInfo($chrome)
        $m = [regex]::Match([string]$vi.FileVersion, "(\d+\.\d+\.\d+\.\d+)")
        if (-not $m.Success) {
            $m = [regex]::Match([string]$vi.ProductVersion, "(\d+\.\d+\.\d+\.\d+)")
        }
        if ($m.Success) {
            $result["version"] = $m.Groups[1].Value
            $result["source"] = "file_version"
        }
    } catch {
    }
    return $result
}

function Test-FixtureSite([string]$url) {
    try {
        $req = [System.Net.WebRequest]::Create($url)
        $req.Method = "GET"
        $req.Timeout = 3000
        $req.ReadWriteTimeout = 3000
        $req.Proxy = $null
        $resp = $req.GetResponse()
        try {
            return ([int]$resp.StatusCode -eq 200)
        } finally {
            $resp.Close()
        }
    } catch {
        return $false
    }
}

function Get-PngSize([string]$path) {
    $bytes = [System.IO.File]::ReadAllBytes($path)
    if ($bytes.Length -lt 24) { return $null }
    if ($bytes[0] -ne 0x89 -or $bytes[1] -ne 0x50 -or $bytes[2] -ne 0x4E -or $bytes[3] -ne 0x47 -or
        $bytes[4] -ne 0x0D -or $bytes[5] -ne 0x0A -or $bytes[6] -ne 0x1A -or $bytes[7] -ne 0x0A) {
        return $null
    }
    # PNG IHDR：宽高是大端 32 位，位置固定 16..23。
    $w = [System.BitConverter]::ToUInt32([byte[]]@($bytes[19], $bytes[18], $bytes[17], $bytes[16]), 0)
    $h = [System.BitConverter]::ToUInt32([byte[]]@($bytes[23], $bytes[22], $bytes[21], $bytes[20]), 0)
    return @($w, $h)
}

function Invoke-BrowserSmoke([string]$chrome) {
    $result = @{
        status = "fail"
        version = ""
        version_source = ""
        screenshot = ""
        elapsed_ms = 0
        detail = ""
    }
    $fixtureUrl = "http://127.0.0.1:18080/form.html"
    if (-not (Test-FixtureSite $fixtureUrl)) {
        $result["status"] = "skip"
        $result["detail"] = "fixture 站点未启动：$fixtureUrl（先运行 go run ./cmd/browsersite）"
        return $result
    }

    $ver = Get-ChromiumVersion $chrome
    $result["version"] = $ver["version"]
    $result["version_source"] = $ver["source"]
    if (-not $ver["version"]) {
        $result["detail"] = "无法读取 Chromium 版本：$chrome"
        return $result
    }

    $shot = Join-Path $OutDir "browser-smoke.png"
    $profile = Join-Path $OutDir "browser-smoke-profile"
    $stdout = Join-Path $OutDir "browser-smoke.stdout.log"
    $stderr = Join-Path $OutDir "browser-smoke.stderr.log"
    $result["screenshot"] = $shot
    Remove-Item $shot -Force -ErrorAction SilentlyContinue
    Remove-Item $profile -Recurse -Force -ErrorAction SilentlyContinue
    Remove-Item $stdout -Force -ErrorAction SilentlyContinue
    Remove-Item $stderr -Force -ErrorAction SilentlyContinue

    $smokeArgs = @(
        "--headless",
        "--disable-gpu",
        "--no-first-run",
        "--no-default-browser-check",
        "--disable-background-networking",
        "--disable-sync",
        "--user-data-dir=`"$profile`"",
        "--screenshot=`"$shot`"",
        "--window-size=1280,800",
        $fixtureUrl
    )
    $sw = [System.Diagnostics.Stopwatch]::StartNew()
    try {
        $p = Start-Process -FilePath $chrome -ArgumentList $smokeArgs -PassThru -NoNewWindow `
            -RedirectStandardOutput $stdout -RedirectStandardError $stderr
        $exited = $p.WaitForExit(30000)
        $sw.Stop()
        $result["elapsed_ms"] = [int]$sw.ElapsedMilliseconds
        if (-not $exited) {
            $oldEAP = $ErrorActionPreference
            $ErrorActionPreference = "Continue"
            try { & taskkill.exe /PID $p.Id /T /F | Out-Null } catch { }
            $ErrorActionPreference = $oldEAP
            $p.WaitForExit(5000) | Out-Null
            $result["detail"] = "截图超时（30s）：$fixtureUrl"
            return $result
        }
        # Start-Process 在重定向 + WaitForExit(timeout) 组合下拿不到 ExitCode
        # （PowerShell 5.1 返回空），因此以截图是否存在且可解析为准；失败时
        # 把 stderr 尾部带进报告，便于判断是启动失败还是页面/参数问题。
        $tail = ""
        if (Test-Path $stderr -PathType Leaf) {
            $tail = ((Get-Content $stderr -ErrorAction SilentlyContinue | Select-Object -Last 3) -join " | ")
        }
        if (-not (Test-Path $shot -PathType Leaf)) {
            $result["detail"] = "截图未生成：$shot；stderr: $tail"
            return $result
        }
        $size = (Get-Item $shot).Length
        if ($size -le 0) {
            $result["detail"] = "截图文件为空：$shot；stderr: $tail"
            return $result
        }
        $dims = Get-PngSize $shot
        if ($null -eq $dims) {
            $result["detail"] = "截图不是有效 PNG：$shot；stderr: $tail"
            return $result
        }
        if ($dims[0] -le 0 -or $dims[1] -le 0) {
            $result["detail"] = "截图尺寸无效：$($dims[0])x$($dims[1])"
            return $result
        }
        $result["status"] = "pass"
        $result["detail"] = "PNG $($dims[0])x$($dims[1])，$size 字节"
        return $result
    } catch {
        $sw.Stop()
        $result["elapsed_ms"] = [int]$sw.ElapsedMilliseconds
        $result["detail"] = "启动 chrome 失败：$($_.Exception.Message)"
        return $result
    } finally {
        Remove-Item $profile -Recurse -Force -ErrorAction SilentlyContinue
    }
}

function Find-AppExe() {
    $dist = Join-Path $repo "dist"
    if (-not (Test-Path $dist)) { return "" }
    $items = @(Get-ChildItem -Path $dist -Filter "WIN7Harness-*.exe" |
        Where-Object { -not $_.PSIsContainer -and $_.Name -notmatch "Setup|selftest" })
    if ($items.Count -eq 0) { return "" }
    return $items[0].FullName
}

function Invoke-GoBuild([string]$out, [string]$pkg) {
    $go = Get-Command "go.exe" -ErrorAction SilentlyContinue
    if (-not $go) {
        throw "go.exe not found; put Go 1.20.x on PATH or pass -Selftest/-BenchExe"
    }
    Push-Location $repo
    try {
        & $go.Source build -trimpath -o $out $pkg
        if ($LASTEXITCODE -ne 0) {
            throw "go build failed for $pkg (exit=$LASTEXITCODE)"
        }
    } finally {
        Pop-Location
    }
}

# Actual OS info; registry works on PowerShell 2.0 too.
$osVersion = [Environment]::OSVersion.Version
$osCaption = "Windows"
$osBuild = 0
$spMajor = 0
try {
    $cv = Get-ItemProperty "HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion"
    if ($cv.ProductName) { $osCaption = [string]$cv.ProductName }
    if ($cv.CurrentBuildNumber) { $osBuild = [int]$cv.CurrentBuildNumber }
    if ($cv.CSDVersion -match "Service Pack (\d+)") { $spMajor = [int]$Matches[1] }
} catch {
    $osCaption = [string]$osVersion
}
$isWin7 = ($osVersion.Major -eq 6 -and $osVersion.Minor -eq 1)
if ($spMajor -eq 0 -and $isWin7 -and $osBuild -ge 7601) { $spMajor = 1 }
$spOK = ($spMajor -ge 1)
$arch = $env:PROCESSOR_ARCHITECTURE
if ($env:PROCESSOR_ARCHITEW6432) { $arch = $env:PROCESSOR_ARCHITEW6432 }
if (-not $arch) { $arch = "unknown" }

if (-not $isWin7 -and -not $AllowNonWin7) {
    Write-Host "This is not Windows 7 (OS $osVersion). Use -AllowNonWin7 for a smoke run." -ForegroundColor Red
    exit 2
}
if ($isWin7 -and -not $spOK -and -not $AllowNonWin7) {
    Write-Host "Windows 7 Service Pack 1 is required." -ForegroundColor Red
    exit 2
}

if ($Build) {
    $binDir = Join-Path $OutDir "bin"
    New-Item -ItemType Directory -Force -Path $binDir | Out-Null
    if (-not $Selftest) {
        $Selftest = Join-Path $binDir "selftest_run.exe"
        Invoke-GoBuild $Selftest "./cmd/selftest_run"
    }
    if ($Bench -and -not $BenchExe) {
        $BenchExe = Join-Path $binDir "bench.exe"
        Invoke-GoBuild $BenchExe "./cmd/bench"
    }
}
if (-not $Selftest) {
    $candidate = Join-Path $repo "dist\selftest_run.exe"
    if (Test-Path $candidate -PathType Leaf) { $Selftest = $candidate }
}
if (-not $Exe) { $Exe = Find-AppExe }
$appOK = [bool]($Exe -and (Test-Path $Exe -PathType Leaf))
if ($Bench -and -not $BenchExe) {
    $candidate = Join-Path $repo "dist\bench.exe"
    if (Test-Path $candidate -PathType Leaf) { $BenchExe = $candidate }
}

$selftestRan = $false
$selftestExit = -1
$stPass = 0
$stFail = 0
$stSkip = 0
$stTotal = 0
$selftestLog = Join-Path $OutDir "selftest.log"
$selftestReport = Join-Path $OutDir "selftest"

$oldHome = $env:WIN7HARNESS_HOME
$env:WIN7HARNESS_HOME = $homeDir
try {
    if ($Selftest -and (Test-Path $Selftest -PathType Leaf)) {
        $stdout = Join-Path $OutDir "selftest.stdout.log"
        $stderr = Join-Path $OutDir "selftest.stderr.log"
        $argLine = "-out `"$selftestReport`" `"$Workspace`""
        $p = Start-Process -FilePath $Selftest -ArgumentList $argLine -Wait -PassThru -NoNewWindow `
            -RedirectStandardOutput $stdout -RedirectStandardError $stderr
        $selftestRan = $true
        $selftestExit = $p.ExitCode
        if (Test-Path $stdout) {
            Copy-Item $stdout $selftestLog -Force
            $m = Select-String -Path $stdout -Pattern "PASS=(\d+) FAIL=(\d+) SKIP=(\d+) TOTAL=(\d+)" | Select-Object -First 1
            if ($m) {
                $stPass = [int]$m.Matches[0].Groups[1].Value
                $stFail = [int]$m.Matches[0].Groups[2].Value
                $stSkip = [int]$m.Matches[0].Groups[3].Value
                $stTotal = [int]$m.Matches[0].Groups[4].Value
            }
        }
    } elseif ($Exe -and (Test-Path $Exe -PathType Leaf)) {
        # Fallback: GUI exe has no reliable stdout, but its selftest exit code
        # still catches crashes. Prefer selftest_run.exe.
        $p = Start-Process -FilePath $Exe -ArgumentList "-selftest", "--offline" -Wait -PassThru
        $selftestRan = $true
        $selftestExit = $p.ExitCode
    } else {
        Write-Host "No selftest_run.exe and no app exe found. Pass -Build or -Selftest." -ForegroundColor Red
        $selftestExit = 2
    }
} finally {
    if ($null -eq $oldHome) {
        Remove-Item Env:WIN7HARNESS_HOME -ErrorAction SilentlyContinue
    } else {
        $env:WIN7HARNESS_HOME = $oldHome
    }
}

$benchRan = $false
$benchExit = -1
$benchLog = Join-Path $OutDir "bench.log"
if ($Bench) {
    if (-not $BenchExe -or -not (Test-Path $BenchExe -PathType Leaf)) {
        Write-Host "Bench requested but bench.exe not found. Pass -Build or -BenchExe." -ForegroundColor Red
        $benchExit = 2
    } else {
        if ($BaseURL) { $env:BENCH_BASE_URL = $BaseURL }
        if ($Model) { $env:BENCH_MODEL = $Model }
        $baseline = Join-Path $repo "docs\bench-baseline-v3.5.0-win7.json"
        $benchOut = Join-Path $OutDir "bench"
        $benchArgs = @("-baseline", $baseline, "-gate", "-out", $benchOut)
        if ($Go) {
            $benchArgs += @("-go", $Go)
        } else {
            $goCmd = Get-Command "go.exe" -ErrorAction SilentlyContinue
            if ($goCmd) { $benchArgs += @("-go", $goCmd.Source) }
        }
        $benchRan = $true
        # PowerShell 2.0/5.1 会把子进程 stderr 包装成 ErrorRecord；脚本全局是
        # Stop，直接 `2>&1 | Out-File` 会在 bench 打印警告时把整个验证脚本终止。
        # 只在这段临时改为 Continue，并保留 bench 的真实退出码。
        $oldEAP = $ErrorActionPreference
        $ErrorActionPreference = "Continue"
        try {
            & $BenchExe @benchArgs 2>&1 | Out-File -FilePath $benchLog -Encoding utf8
            $benchExit = $LASTEXITCODE
        } finally {
            $ErrorActionPreference = $oldEAP
        }
    }
}

$browserSmokeStatus = "skip"
$browserSmokeVersion = ""
$browserSmokeVersionSource = ""
$browserSmokeScreenshot = ""
$browserSmokeElapsed = 0
$browserSmokeDetail = "未请求（-BrowserSmoke 未开启）"
if ($BrowserSmoke) {
    $chromiumExe = Join-Path $repo "dist\chromium109\x64\chrome.exe"
    if (-not (Test-Path $chromiumExe -PathType Leaf)) {
        $browserSmokeStatus = "fail"
        $browserSmokeDetail = "Chromium 109 缺失：$chromiumExe（先运行 scripts\fetch_chromium109.ps1 与 scripts\stage_chromium109.ps1）"
    } else {
        $browserSmokeResult = Invoke-BrowserSmoke $chromiumExe
        $browserSmokeStatus = $browserSmokeResult["status"]
        $browserSmokeVersion = $browserSmokeResult["version"]
        $browserSmokeVersionSource = $browserSmokeResult["version_source"]
        $browserSmokeScreenshot = $browserSmokeResult["screenshot"]
        $browserSmokeElapsed = $browserSmokeResult["elapsed_ms"]
        $browserSmokeDetail = $browserSmokeResult["detail"]
    }
}

$exeHash = Get-Sha256 $Exe
$version = ""
$versionFile = Join-Path $repo "dist\version.txt"
if (Test-Path $versionFile -PathType Leaf) {
    $version = ([System.IO.File]::ReadAllText($versionFile)).Trim()
}

$selftestOK = ($selftestRan -and $selftestExit -eq 0)
$benchOK = ((-not $Bench) -or ($benchRan -and $benchExit -eq 0))
# skip 表示未请求或 fixture 站未启动，不算产品失败；fail 才拉低冒烟门。
$browserSmokeOK = ($browserSmokeStatus -ne "fail")
$evidenceOK = ($isWin7 -and $spOK -and $appOK -and $selftestOK -and $benchOK -and $browserSmokeOK)
$smokeOK = ($selftestOK -and $benchOK -and $browserSmokeOK)
$exitCode = 0
if (-not $smokeOK) { $exitCode = 1 }
if ($isWin7 -and -not $appOK -and -not $AllowNonWin7) { $exitCode = 1 }
if (-not $isWin7 -and -not $AllowNonWin7) { $exitCode = 2 }

$osText = "$osCaption $osVersion (build $osBuild, SP$spMajor, $arch)"
$md = @"
# WIN7Harness Win7 validation

- time: $stamp
- os: $osText
- win7_sp1: $(JsonBool ($isWin7 -and $spOK))
- app: $Exe
- app_sha256: $exeHash
- app_ok: $(JsonBool $appOK)
- version: $version
- selftest: ran=$selftestRan exit=$selftestExit PASS=$stPass FAIL=$stFail SKIP=$stSkip TOTAL=$stTotal
- bench: ran=$benchRan exit=$benchExit
- browser_smoke: $browserSmokeStatus
- browser_smoke_version: $browserSmokeVersion
- browser_smoke_version_source: $browserSmokeVersionSource
- browser_smoke_screenshot: $browserSmokeScreenshot
- browser_smoke_elapsed_ms: $browserSmokeElapsed
- browser_smoke_detail: $browserSmokeDetail
- selftest_ok: $(JsonBool $selftestOK)
- bench_ok: $(JsonBool $benchOK)
- win7_verified: $(JsonBool $evidenceOK)
- smoke_ok: $(JsonBool $smokeOK)
- report_dir: $OutDir
"@
$json = @"
{
  "at": "$(JsonEscape $stamp)",
  "os": "$(JsonEscape $osText)",
  "is_win7": $(JsonBool $isWin7),
  "service_pack": $spMajor,
  "win7_sp1": $(JsonBool ($isWin7 -and $spOK)),
  "arch": "$(JsonEscape $arch)",
  "app": "$(JsonEscape $Exe)",
  "app_sha256": "$(JsonEscape $exeHash)",
  "app_ok": $(JsonBool $appOK),
  "version": "$(JsonEscape $version)",
  "selftest": {
    "ran": $(JsonBool $selftestRan),
    "exit": $selftestExit,
    "pass": $stPass,
    "fail": $stFail,
    "skip": $stSkip,
    "total": $stTotal,
    "log": "$(JsonEscape $selftestLog)"
  },
  "bench": {
    "ran": $(JsonBool $benchRan),
    "exit": $benchExit,
    "log": "$(JsonEscape $benchLog)"
  },
  "browser_smoke": "$(JsonEscape $browserSmokeStatus)",
  "browser_smoke_version": "$(JsonEscape $browserSmokeVersion)",
  "browser_smoke_version_source": "$(JsonEscape $browserSmokeVersionSource)",
  "browser_smoke_screenshot": "$(JsonEscape $browserSmokeScreenshot)",
  "browser_smoke_elapsed_ms": $browserSmokeElapsed,
  "browser_smoke_detail": "$(JsonEscape $browserSmokeDetail)",
  "selftest_ok": $(JsonBool $selftestOK),
  "bench_ok": $(JsonBool $benchOK),
  "win7_verified": $(JsonBool $evidenceOK),
  "smoke_ok": $(JsonBool $smokeOK),
  "report_dir": "$(JsonEscape $OutDir)"
}
"@
$mdPath = Join-Path $OutDir "win7-validation.md"
$jsonPath = Join-Path $OutDir "win7-validation.json"
$utf8 = New-Object System.Text.UTF8Encoding -ArgumentList $false
[System.IO.File]::WriteAllText($mdPath, $md, $utf8)
[System.IO.File]::WriteAllText($jsonPath, $json, $utf8)

if ($browserSmokeStatus -eq "fail") {
    Write-Host "Browser smoke failed: $browserSmokeDetail" -ForegroundColor Red
}

Write-Host ""
Write-Host $md
Write-Host "Report: $mdPath"
Write-Host "Report: $jsonPath"

if (-not $Keep) {
    Remove-Item -Recurse -Force $Workspace -ErrorAction SilentlyContinue
    Remove-Item -Recurse -Force $homeDir -ErrorAction SilentlyContinue
}
if ($exitCode -ne 0) { exit $exitCode }
