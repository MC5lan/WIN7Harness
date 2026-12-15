# WIN7Harness 脚本自测（env-probe / win-gui / win-shot 的统一冒烟）。
#
# 在本机（开发机或 Win7 真机）上跑一遍三个辅助脚本，输出 PASS/FAIL/SKIP 汇总。
# 需要交互式桌面才能测 GUI 部分；没有桌面时 GUI 用例记 SKIP，其余照跑。
#
# 例（仓库根目录）：
#   powershell -ExecutionPolicy Bypass -File scripts\win-selftest.ps1
#   powershell -ExecutionPolicy Bypass -File scripts\win-selftest.ps1 -OutDir D:\win7-validation\selftest
#   powershell -ExecutionPolicy Bypass -File scripts\win-selftest.ps1 -TimeoutSeconds 40
#
# 产物：-OutDir 下的 env-probe.txt、window.png、desktop.png、selftest.txt。
# 退出码：0 全部通过（允许 SKIP）；1 有 FAIL。

param(
    [string]$OutDir = "",
    [int]$TimeoutSeconds = 20
)

$ErrorActionPreference = "Stop"

$scriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$envProbe = Join-Path $scriptDir "env-probe.ps1"
$winGui = Join-Path $scriptDir "win-gui.ps1"
$winShot = Join-Path $scriptDir "win-shot.ps1"
foreach ($p in @($envProbe, $winGui, $winShot)) {
    if (-not (Test-Path -LiteralPath $p -PathType Leaf)) { throw "缺少脚本：$p" }
}

$stamp = Get-Date -Format "yyyyMMdd-HHmmss"
if (-not $OutDir) { $OutDir = Join-Path $env:TEMP ("win7h-selftest-" + $stamp) }
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
$OutDir = (Resolve-Path -LiteralPath $OutDir -ErrorAction Stop).Path

$script:log = @()
$script:pass = 0
$script:fail = 0
$script:skip = 0

function Write-Result([string]$name, [string]$status, [string]$detail) {
    $line = $status + " " + $name + " " + $detail
    Write-Host $line
    $script:log += $line
    if ($status -eq "PASS") { $script:pass++ }
    elseif ($status -eq "FAIL") { $script:fail++ }
    elseif ($status -eq "SKIP") { $script:skip++ }
}

function Invoke-HarnessScript([string]$path, [string[]]$scriptArgs) {
    # 子进程 stderr 经 2>&1 会变成 ErrorRecord；脚本全局是 Stop，
    # 不临时改成 Continue 会在子脚本报错时把自测本身终止。
    $oldEAP = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try {
        $out = (& powershell -NoProfile -ExecutionPolicy Bypass -File $path @scriptArgs 2>&1 | Out-String)
        $code = $LASTEXITCODE
    } finally {
        $ErrorActionPreference = $oldEAP
    }
    return (New-Object PSObject -Property @{ ExitCode = $code; Output = $out })
}

function Read-TextRetry([string]$path) {
    for ($i = 0; $i -lt 20; $i++) {
        try { return [System.IO.File]::ReadAllText($path) } catch { Start-Sleep -Milliseconds 100 }
    }
    return ""
}

function Get-PngSize([string]$path) {
    if (-not (Test-Path -LiteralPath $path -PathType Leaf)) { return $null }
    $bytes = [System.IO.File]::ReadAllBytes($path)
    if ($bytes.Length -lt 24) { return $null }
    if ($bytes[0] -ne 0x89 -or $bytes[1] -ne 0x50 -or $bytes[2] -ne 0x4E -or $bytes[3] -ne 0x47) { return $null }
    $w = [System.BitConverter]::ToUInt32([byte[]]@($bytes[19], $bytes[18], $bytes[17], $bytes[16]), 0)
    $h = [System.BitConverter]::ToUInt32([byte[]]@($bytes[23], $bytes[22], $bytes[21], $bytes[20]), 0)
    return @($w, $h)
}

# ---------------------------------------------------------------- env-probe
$envReport = Join-Path $OutDir "env-probe.txt"
$r = Invoke-HarnessScript $envProbe @("-OutFile", $envReport)
$cp = [regex]::Match([string]$r.Output, "console_out_cp=(\d+)").Groups[1].Value
$matrix = @()
foreach ($k in @("cmd_dir_default", "cmd_dir_chcp65001_only", "cmd_dir_chcp65001_utf8", "cmd_u_utf16")) {
    $m = [regex]::Match([string]$r.Output, $k + " ok=(\d)")
    $matrix += ($k.Replace("cmd_dir_", "").Replace("cmd_", "") + ":" + $m.Groups[1].Value)
}
if ($r.ExitCode -ne 0) {
    Write-Result "env-probe" "FAIL" ("exit=" + $r.ExitCode)
} elseif (-not (Test-Path -LiteralPath $envReport -PathType Leaf)) {
    Write-Result "env-probe" "FAIL" "没有生成报告文件"
} elseif ([string]$r.Output -notmatch "\[encoding\]") {
    Write-Result "env-probe" "FAIL" "报告缺少 [encoding] 段"
} else {
    Write-Result "env-probe" "PASS" ("console_out_cp=" + $cp + " matrix=" + ($matrix -join ","))
}

# ---------------------------------------------------------------- GUI 子窗口
$guiDir = Join-Path $OutDir "gui"
New-Item -ItemType Directory -Force -Path $guiDir | Out-Null
$textFile = Join-Path $guiDir "text.txt"
$hwndFile = Join-Path $guiDir "hwnd.txt"
$childPath = Join-Path $guiDir "child.ps1"
$title = "win7h-selftest-" + $PID
$childCode = @'
Add-Type -AssemblyName System.Windows.Forms
$outText = $env:WIN7H_SELFTEST_TEXT
$outHwnd = $env:WIN7H_SELFTEST_HWND
$form = New-Object System.Windows.Forms.Form
$form.Text = $env:WIN7H_SELFTEST_TITLE
$form.Width = 500
$form.Height = 300
$form.StartPosition = 'CenterScreen'
$tb = New-Object System.Windows.Forms.TextBox
$tb.Multiline = $true
$tb.Dock = 'Fill'
$form.Controls.Add($tb)
$form.Add_Shown({ $tb.Focus() })
$timer = New-Object System.Windows.Forms.Timer
$timer.Interval = 200
$timer.Add_Tick({
    [System.IO.File]::WriteAllText($outText, $tb.Text)
    [System.IO.File]::WriteAllText($outHwnd, ('0x{0:X8}' -f $tb.Handle.ToInt64()))
})
$timer.Start()
[System.Windows.Forms.Application]::Run($form)
'@
[System.IO.File]::WriteAllText($childPath, $childCode)
$env:WIN7H_SELFTEST_TITLE = $title
$env:WIN7H_SELFTEST_TEXT = $textFile
$env:WIN7H_SELFTEST_HWND = $hwndFile
$childProc = $null
$guiReady = $false
try {
    $childProc = Start-Process powershell -ArgumentList "-NoProfile", "-Sta", "-ExecutionPolicy", "Bypass", "-File", $childPath -PassThru
    $deadline = (Get-Date).AddSeconds($TimeoutSeconds)
    while ((Get-Date) -lt $deadline -and -not (Test-Path -LiteralPath $hwndFile)) {
        Start-Sleep -Milliseconds 250
    }
    $guiReady = Test-Path -LiteralPath $hwndFile

    if (-not $guiReady) {
        Write-Result "win-gui child" "SKIP" "子窗口未出现（没有交互式桌面？）"
        Write-Result "win-gui list" "SKIP" "依赖子窗口"
        Write-Result "win-gui post" "SKIP" "依赖子窗口"
        Write-Result "win-gui text" "SKIP" "依赖子窗口"
        Write-Result "win-gui keys" "SKIP" "依赖子窗口"
        Write-Result "win-shot window" "SKIP" "依赖子窗口"
    } else {
        # list
        $r = Invoke-HarnessScript $winGui @("-Action", "list", "-Window", $title)
        if ($r.ExitCode -eq 0 -and [string]$r.Output -match "count=1") {
            Write-Result "win-gui list" "PASS" "count=1"
        } else {
            Write-Result "win-gui list" "FAIL" ("exit=" + $r.ExitCode + " out=" + (([regex]::Split([string]$r.Output, "`r?`n"))[0..2] -join " | "))
        }

        # post 到子控件句柄：不依赖前台
        $editHandle = (Read-TextRetry $hwndFile).Trim()
        $r = Invoke-HarnessScript $winGui @("-Action", "post", "-Window", $editHandle, "-Text", "selftest-POST")
        Start-Sleep -Milliseconds 500
        $txt = Read-TextRetry $textFile
        if ($r.ExitCode -eq 0 -and $txt.Contains("selftest-POST")) {
            Write-Result "win-gui post" "PASS" ("hwnd=" + $editHandle)
        } else {
            Write-Result "win-gui post" "FAIL" ("exit=" + $r.ExitCode + " text=" + $txt.Replace("`r", "").Replace("`n", "|"))
        }

        # text/keys 需要前台权限；后台进程会得到明确的“前台切换失败”并拒绝发送
        $r = Invoke-HarnessScript $winGui @("-Action", "text", "-Window", $title, "-Text", "abc123")
        $textStatus = ""
        if ($r.ExitCode -ne 0 -and [string]$r.Output -match "前台切换失败") {
            Write-Result "win-gui text" "SKIP" "没有前台权限（后台进程）；交互式控制台里应可运行"
            $textStatus = "SKIP"
        } elseif ($r.ExitCode -ne 0) {
            Write-Result "win-gui text" "FAIL" ("exit=" + $r.ExitCode)
            $textStatus = "FAIL"
        } else {
            Start-Sleep -Milliseconds 500
            $txt = Read-TextRetry $textFile
            if ($txt.Contains("abc123")) { Write-Result "win-gui text" "PASS" "" }
            else { Write-Result "win-gui text" "FAIL" ("text=" + $txt.Replace("`r", "").Replace("`n", "|")) }
            $textStatus = "PASS"
        }

        if ($textStatus -ne "PASS") {
            Write-Result "win-gui keys" "SKIP" "依赖 win-gui text 通过"
        } else {
            $r = Invoke-HarnessScript $winGui @("-Action", "keys", "-Window", $title, "-Keys", "{ENTER}")
            Start-Sleep -Milliseconds 500
            $txt = Read-TextRetry $textFile
            if ($r.ExitCode -eq 0 -and $txt.Contains("`r`n")) { Write-Result "win-gui keys" "PASS" "" }
            else { Write-Result "win-gui keys" "FAIL" ("exit=" + $r.ExitCode) }
        }

        # 窗口截图
        $winPng = Join-Path $OutDir "window.png"
        $r = Invoke-HarnessScript $winShot @("-Window", $title, "-Out", $winPng)
        $dims = Get-PngSize $winPng
        $reported = [regex]::Match([string]$r.Output, "image=(\d+x\d+)").Groups[1].Value
        $actual = ""
        if ($dims) { $actual = ($dims[0].ToString() + "x" + $dims[1].ToString()) }
        if ($r.ExitCode -eq 0 -and $dims -and $actual -eq $reported) {
            Write-Result "win-shot window" "PASS" ("image=" + $actual + " " + [regex]::Match([string]$r.Output, "print_window=(\d)").Value + " fallback=" + [regex]::Match([string]$r.Output, "fallback=(\w+)").Groups[1].Value)
        } else {
            Write-Result "win-shot window" "FAIL" ("exit=" + $r.ExitCode + " reported=" + $reported + " actual=" + $actual)
        }
    }
} finally {
    if ($childProc -and -not $childProc.HasExited) {
        Stop-Process -Id $childProc.Id -Force -ErrorAction SilentlyContinue
    }
    foreach ($n in @("WIN7H_SELFTEST_TITLE", "WIN7H_SELFTEST_TEXT", "WIN7H_SELFTEST_HWND")) {
        Remove-Item ("Env:" + $n) -ErrorAction SilentlyContinue
    }
}

# ---------------------------------------------------------------- 桌面截图
$deskPng = Join-Path $OutDir "desktop.png"
$r = Invoke-HarnessScript $winShot @("-Out", $deskPng)
$dims = Get-PngSize $deskPng
if ($r.ExitCode -eq 0 -and $dims -and $dims[0] -gt 0 -and $dims[1] -gt 0) {
    Write-Result "win-shot desktop" "PASS" ("image=" + $dims[0] + "x" + $dims[1])
} else {
    Write-Result "win-shot desktop" "FAIL" ("exit=" + $r.ExitCode)
}

# ---------------------------------------------------------------- 汇总
$total = $script:pass + $script:fail + $script:skip
$summary = "PASS=" + $script:pass + " FAIL=" + $script:fail + " SKIP=" + $script:skip + " TOTAL=" + $total
Write-Host ""
Write-Host $summary
$utf8 = New-Object System.Text.UTF8Encoding -ArgumentList $false
[System.IO.File]::WriteAllText((Join-Path $OutDir "selftest.txt"), (($script:log + $summary) -join "`r`n") + "`r`n", $utf8)
Write-Host ("report_dir=" + $OutDir)

if ($script:fail -gt 0) { exit 1 }
exit 0
