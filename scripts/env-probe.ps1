# WIN7Harness 环境探针 / environment probe.
#
# 在一台机器（尤其是 Win7 SP1 + PowerShell 2.0）上一次性回答三个问题：
#   1. 路径和编码的实际状态（中文目录、全角括号、短路径、TEMP 本身是否含非 ASCII）；
#   2. 哪些工具/框架能力存在（curl/tar/go/csc/Expand-Archive/BITS/WebClient ...）；
#   3. 编码修复方案（chcp 65001、[Console]::OutputEncoding、cmd /u）在这台机器上是否真的有效。
#
# 报告全部是 ASCII 安全的 key=value：非 ASCII 字符一律转义成 \uXXXX，
# 所以即使控制台代码页/解码器是错的，报告本身也不会被破坏。
#
# 兼容 PowerShell 2.0（Win7 自带）与 5.1；不依赖 csc、python、rg、curl、tar。
#
# 用法（仓库根目录）：
#   powershell -ExecutionPolicy Bypass -File scripts\env-probe.ps1
#   powershell -ExecutionPolicy Bypass -File scripts\env-probe.ps1 -OutFile C:\win7env.txt
#   powershell -ExecutionPolicy Bypass -File scripts\env-probe.ps1 -Net
#   powershell -ExecutionPolicy Bypass -File scripts\env-probe.ps1 -TryUtf8
#   powershell -ExecutionPolicy Bypass -File scripts\env-probe.ps1 -Keep
#
# -Net       额外对 https://github.com 做一次 HEAD 请求，验证 TLS/根证书是否可用。
# -TryUtf8   在报告末尾绕过 Console.Out、直接向 stdout 写一行 UTF-8 原始字节：
#            上层按 UTF-8 解码就能正常显示，按 GBK 解码就会乱码，用于确认解码链路。
# -Keep      保留 %TEMP% 下的探针目录，便于事后查看。
# -OutFile   把同一份报告以 UTF-8（无 BOM）写盘。

param(
    [string]$OutFile = "",
    [switch]$Net,
    [switch]$TryUtf8,
    [switch]$Keep
)

$ErrorActionPreference = "Continue"

$script:lines = @()
function Add-Line([string]$s) { $script:lines += $s }

function HexOf([string]$s) {
    if ($null -eq $s) { return "" }
    $parts = @()
    foreach ($ch in [char[]]$s) { $parts += ([int]$ch).ToString("X4") }
    return ($parts -join " ")
}

function Escape-NonAscii([string]$s) {
    # ASCII 原样保留，控制字符与非 ASCII 转成 \uXXXX，报告在任何代码页下都可读、可复原。
    if ($null -eq $s) { return "" }
    $sb = New-Object System.Text.StringBuilder
    foreach ($ch in [char[]]$s) {
        $c = [int]$ch
        if ($c -ge 32 -and $c -lt 127) {
            [void]$sb.Append($ch)
        } else {
            [void]$sb.Append(("\u{0:X4}" -f $c))
        }
    }
    return $sb.ToString()
}

function First-Line([string]$s) {
    if ($null -eq $s) { return "" }
    $s = $s.Trim()
    $i = $s.IndexOf("`n")
    if ($i -ge 0) { $s = $s.Substring(0, $i) }
    return $s.Trim()
}

function Mark([string]$name, [bool]$ok, [string]$firstLine) {
    Add-Line ($name + " ok=" + [int]$ok + " first=" + (Escape-NonAscii (First-Line $firstLine)))
}

# ---------------------------------------------------------------- OS / 进程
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
$arch = $env:PROCESSOR_ARCHITECTURE
if ($env:PROCESSOR_ARCHITEW6432) { $arch = $env:PROCESSOR_ARCHITEW6432 }
if (-not $arch) { $arch = "unknown" }

Add-Line "WIN7Harness env probe"
Add-Line "generated=$((Get-Date).ToString('yyyy-MM-dd HH:mm:ss'))"
Add-Line ""
Add-Line "[os]"
Add-Line ("caption=" + (Escape-NonAscii $osCaption))
Add-Line ("version=" + $osVersion.ToString())
Add-Line ("build=" + $osBuild)
Add-Line ("service_pack=" + $spMajor)
Add-Line ("is_win7_sp1=" + [int]($isWin7 -and $spMajor -ge 1))
Add-Line ("arch=" + $arch)
Add-Line ("wow64=" + [int]([bool]$env:PROCESSOR_ARCHITEW6432))
try {
    $id = [Security.Principal.WindowsIdentity]::GetCurrent()
    $pr = New-Object Security.Principal.WindowsPrincipal($id)
    Add-Line ("is_admin=" + [int]$pr.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator))
    Add-Line ("user=" + (Escape-NonAscii ([string]$id.Name)))
} catch {
    Add-Line "is_admin=n/a"
}

Add-Line ""
Add-Line "[powershell]"
Add-Line ("ps_version=" + $PSVersionTable.PSVersion.ToString())
if ($PSVersionTable.CLRVersion) { Add-Line ("clr_version=" + $PSVersionTable.CLRVersion.ToString()) }
try { Add-Line ("execution_policy=" + (Get-ExecutionPolicy)) } catch { Add-Line "execution_policy=n/a" }
try {
    $netVer = ""
    $ndp = Get-ItemProperty "HKLM:\SOFTWARE\Microsoft\NET Framework Setup\NDP\v4\Full" -ErrorAction SilentlyContinue
    if ($ndp -and $ndp.Release) { $netVer = "4.x release " + $ndp.Release }
    if (-not $netVer) { $netVer = [Environment]::Version.ToString() }
    Add-Line ("dotnet=" + $netVer)
} catch {
    Add-Line ("dotnet=n/a " + (Escape-NonAscii ([string]$_.Exception.Message)))
}

# ---------------------------------------------------------------- 路径
Add-Line ""
Add-Line "[paths]"
Add-Line ("cwd=" + (Escape-NonAscii ((Get-Location).Path)))
Add-Line ("temp=" + (Escape-NonAscii ([string]$env:TEMP)))
Add-Line ("userprofile=" + (Escape-NonAscii ([string]$env:USERPROFILE)))
Add-Line ("windir=" + (Escape-NonAscii ([string]$env:WINDIR)))
try {
    $fso = New-Object -ComObject Scripting.FileSystemObject
    Add-Line ("temp_short=" + (Escape-NonAscii ([string]$fso.GetFolder($env:TEMP).ShortPath)))
} catch {
    Add-Line "temp_short=n/a"
}

# ---------------------------------------------------------------- 工具链
Add-Line ""
Add-Line "[tools]"
foreach ($n in @("curl.exe", "tar.exe", "rg.exe", "python.exe", "csc.exe", "go.exe", "git.exe", "where.exe", "7z.exe", "bitsadmin.exe")) {
    $c = Get-Command $n -ErrorAction SilentlyContinue
    if ($c) {
        $src = ""
        try { $src = [string]$c.Definition } catch { }
        if (-not $src) { try { $src = [string]$c.Path } catch { } }
        Add-Line ($n + "=" + (Escape-NonAscii $src))
    } else {
        Add-Line ($n + "=MISSING")
    }
}

Add-Line ""
Add-Line "[framework]"
$fwRoot = [string]$env:WINDIR
foreach ($p in @(
    "Microsoft.NET\Framework\v3.5\csc.exe",
    "Microsoft.NET\Framework64\v3.5\csc.exe",
    "Microsoft.NET\Framework\v4.0.30319\csc.exe",
    "Microsoft.NET\Framework64\v4.0.30319\csc.exe"
)) {
    $full = Join-Path $fwRoot $p
    Add-Line ("csc " + $p + " exists=" + [int](Test-Path -Path $full))
}
foreach ($n in @("Expand-Archive", "Compress-Archive", "Invoke-WebRequest", "Start-BitsTransfer", "Get-BitsTransfer")) {
    $c = Get-Command $n -ErrorAction SilentlyContinue
    if ($c) { Add-Line ($n + "=" + [string]$c.CommandType) } else { Add-Line ($n + "=MISSING") }
}
try {
    $wc = New-Object System.Net.WebClient
    Add-Line "WebClient=available"
} catch {
    Add-Line "WebClient=MISSING"
}

# ---------------------------------------------------------------- 网络/TLS
Add-Line ""
Add-Line "[network]"
try {
    $sp = [Net.ServicePointManager]::SecurityProtocol
    Add-Line ("security_protocol=" + [string]$sp + " value=" + [int]$sp)
} catch {
    Add-Line "security_protocol=n/a"
}
if ($Net) {
    try {
        $req = [Net.WebRequest]::Create("https://github.com")
        $req.Method = "HEAD"
        $req.Timeout = 8000
        $resp = $req.GetResponse()
        $resp.Close()
        Add-Line "tls_probe=ok"
    } catch {
        Add-Line ("tls_probe=fail " + (Escape-NonAscii ([string]$_.Exception.Message)))
    }
} else {
    Add-Line "tls_probe=skip (-Net not set)"
}

# ---------------------------------------------------------------- 编码实测
# 在 %TEMP% 下建一个中文+全角括号目录和一个中文文件名，然后用不同方案让 cmd 列目录，
# 对比输出是否还能还原出原名。这直接验证“chcp 够不够、cmd /u 是否可行”。
Add-Line ""
Add-Line "[encoding]"
$origEnc = [Console]::OutputEncoding
$probeRoot = Join-Path $env:TEMP ("win7h-env-probe-" + $PID)
$dirName = "测试（全角）目录"
$fileName = "中文文件.txt"
$probeDir = Join-Path $probeRoot $dirName
$probeFile = Join-Path $probeDir $fileName
New-Item -ItemType Directory -Force -Path $probeDir | Out-Null
[IO.File]::WriteAllText($probeFile, "x")

Add-Line ("console_out_cp=" + $origEnc.CodePage)
try { Add-Line ("console_in_cp=" + [Console]::InputEncoding.CodePage) } catch { Add-Line "console_in_cp=n/a" }
Add-Line ("expected_dir=" + (Escape-NonAscii $dirName))
Add-Line ("expected_dir_hex=" + (HexOf $dirName))
Add-Line ("probe_dir=" + (Escape-NonAscii $probeRoot))

Push-Location $probeRoot
try {
    # 1) 默认代码页 + cmd 内建命令
    $o = (& cmd.exe /c dir /b 2>$null | Out-String)
    Mark "cmd_dir_default" ($o.Contains($dirName)) $o

    # 2) 只注入 chcp 65001（上层仍按原代码页解码）
    # chcp 改的是共享控制台代码页，跑完必须恢复，否则会污染后面的用例。
    try {
        $o = (& cmd.exe /c "chcp 65001>nul & dir /b" 2>$null | Out-String)
    } finally {
        [Console]::OutputEncoding = $origEnc
    }
    Mark "cmd_dir_chcp65001_only" ($o.Contains($dirName)) $o

    # 3) chcp 65001 + [Console]::OutputEncoding=UTF8（推荐的完整组合）
    try {
        [Console]::OutputEncoding = [Text.Encoding]::UTF8
        $o = (& cmd.exe /c "chcp 65001>nul & dir /b" 2>$null | Out-String)
    } finally {
        [Console]::OutputEncoding = $origEnc
    }
    Mark "cmd_dir_chcp65001_utf8" ($o.Contains($dirName)) $o

    # 4) cmd /u：内建命令输出 UTF-16LE，上层按 UTF-16LE 解码
    $uOK = $false
    $uOut = ""
    try {
        [Console]::OutputEncoding = [Text.Encoding]::Unicode
        $uOut = (& cmd.exe /u /c dir /b 2>$null | Out-String)
        $uOK = $uOut.Contains($dirName)
    } catch {
        $uOut = [string]$_.Exception.Message
    } finally {
        [Console]::OutputEncoding = $origEnc
    }
    Mark "cmd_u_utf16" $uOK $uOut

    # 5) cd /d 拼接路径（含引号，路径带空格时属于 best-effort）
    $o = (& cmd.exe /c "cd /d `"$probeDir`" && cd" 2>$null | Out-String)
    Mark "cd_d" ($o.Contains($dirName)) $o

    # 6) where /r 在中文目录里找中文文件
    $o = (& cmd.exe /c where /r $probeDir $fileName 2>&1 | Out-String)
    $whereExit = $LASTEXITCODE
    Mark "where_r" ($o.Contains($fileName)) $o
    Add-Line ("where_r_exit=" + $whereExit)
} finally {
    Pop-Location
}

if (-not $Keep) {
    Remove-Item -Recurse -Force $probeRoot -ErrorAction SilentlyContinue
    Add-Line "probe_dir_kept=0"
} else {
    Add-Line "probe_dir_kept=1"
}

# ---------------------------------------------------------------- 输出
$text = ($script:lines -join "`r`n")
Write-Host $text
if ($OutFile) {
    $utf8 = New-Object System.Text.UTF8Encoding -ArgumentList $false
    [IO.File]::WriteAllText($OutFile, $text + "`r`n", $utf8)
    Write-Host ("written=" + (Escape-NonAscii $OutFile))
}

if ($TryUtf8) {
    # 故意绕过 Console.Out（它的编码在首次输出时就已缓存），直接写原始 UTF-8 字节：
    # 上层解码器是 UTF-8 就能读，是 GBK 就会乱码，这才是真实的链路测试。
    Write-Host ""
    try {
        $marker = "utf8 marker: 中文输出测试（能正常显示说明上层按 UTF-8 解码）"
        $bytes = [Text.Encoding]::UTF8.GetBytes($marker + "`r`n")
        $stdout = [Console]::OpenStandardOutput()
        $stdout.Write($bytes, 0, $bytes.Length)
        $stdout.Flush()
    } catch {
        Write-Host ("utf8 marker: failed " + $_.Exception.Message)
    }
}

exit 0
