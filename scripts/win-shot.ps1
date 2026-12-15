# WIN7Harness Win7 截图脚本（全屏 / 指定窗口，DPI 感知）。
#
# 目标：给 Win7 真机验证回路提供独立的截图工具，不依赖产品 exe 内部的 --ui-shot 钩子。
# 只依赖 Win7 自带的 .NET 3.5 + PowerShell 2.0；C# 由 Add-Type 调用系统自带 csc 编译。
#
# 例（仓库根目录）：
#   powershell -ExecutionPolicy Bypass -File scripts\win-shot.ps1
#   powershell -ExecutionPolicy Bypass -File scripts\win-shot.ps1 -Out C:\shots\desktop.png
#   powershell -ExecutionPolicy Bypass -File scripts\win-shot.ps1 -Window 记事本
#   powershell -ExecutionPolicy Bypass -File scripts\win-shot.ps1 -ProcessId 1234 -Out C:\shots\app.png
#   powershell -ExecutionPolicy Bypass -File scripts\win-shot.ps1 -Window 0x000A0B2C -Client
#
# 说明：
# - 不带 -Window/-ProcessId 时截整个虚拟桌面（多显示器合并，含负坐标）。
# - 窗口截图优先 PrintWindow（窗口被遮挡也能截）；PrintWindow 失败或整张全黑时，
#   若窗口可见则回退到屏幕 BitBlt，并在报告里记录 fallback=screen。
# - 先调用 SetProcessDPIAware()，在 Win7 上得到的是系统 DPI 感知的物理像素，
#   避免高分屏下 BitBlt 被 DWM 拉伸。
# - 标题/类名里的非 ASCII 转义成 \uXXXX，报告保持 ASCII 安全；-Raw 输出原文。
# - 输出是 PNG；报告包含尺寸、字节数、SHA256、是否走了回退。

param(
    [string]$Window = "",
    [int]$ProcessId = 0,
    [string]$Out = "",
    [switch]$Client,
    [switch]$Raw
)

$ErrorActionPreference = "Stop"
Add-Type -AssemblyName System.Drawing

function Escape-NonAscii([string]$s) {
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

$shotCode = @'
using System;
using System.Collections.Generic;
using System.Globalization;
using System.Runtime.InteropServices;
using System.Text;

public class ShotWin
{
    public IntPtr Hwnd;
    public uint Pid;
    public string Title;
    public bool Visible;
    public int Left;
    public int Top;
    public int Right;
    public int Bottom;
}

public static class Win32Shot
{
    public delegate bool EnumWindowsProc(IntPtr hWnd, IntPtr lParam);

    [StructLayout(LayoutKind.Sequential)]
    public struct RECT { public int Left; public int Top; public int Right; public int Bottom; }

    [DllImport("user32.dll")]
    static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")]
    static extern int GetSystemMetrics(int index);
    [DllImport("user32.dll")]
    static extern bool EnumWindows(EnumWindowsProc cb, IntPtr lParam);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)]
    static extern int GetWindowText(IntPtr hWnd, StringBuilder text, int count);
    [DllImport("user32.dll")]
    static extern int GetWindowTextLength(IntPtr hWnd);
    [DllImport("user32.dll")]
    static extern bool IsWindowVisible(IntPtr hWnd);
    [DllImport("user32.dll")]
    static extern bool IsWindow(IntPtr hWnd);
    [DllImport("user32.dll")]
    static extern bool GetWindowRect(IntPtr hWnd, out RECT rect);
    [DllImport("user32.dll")]
    static extern bool GetClientRect(IntPtr hWnd, out RECT rect);
    [DllImport("user32.dll")]
    static extern bool PrintWindow(IntPtr hWnd, IntPtr hdc, uint flags);
    [DllImport("user32.dll")]
    static extern IntPtr GetForegroundWindow();
    [DllImport("user32.dll")]
    static extern uint GetWindowThreadProcessId(IntPtr hWnd, out uint pid);

    public static bool DpiAware() { return SetProcessDPIAware(); }
    public static int VirtualX() { return GetSystemMetrics(76); }
    public static int VirtualY() { return GetSystemMetrics(77); }
    public static int VirtualWidth() { return GetSystemMetrics(78); }
    public static int VirtualHeight() { return GetSystemMetrics(79); }

    public static string Handle(IntPtr h) { return "0x" + h.ToInt64().ToString("X8"); }

    public static IntPtr ParseHandle(string s)
    {
        if (s == null) throw new ArgumentNullException("s");
        s = s.Trim();
        long v;
        if (s.StartsWith("0x") || s.StartsWith("0X"))
            v = long.Parse(s.Substring(2), NumberStyles.HexNumber);
        else
            v = long.Parse(s, NumberStyles.Integer);
        return new IntPtr(v);
    }

    public static string Title(IntPtr h)
    {
        int len = GetWindowTextLength(h);
        if (len <= 0) return "";
        StringBuilder sb = new StringBuilder(len + 1);
        GetWindowText(h, sb, sb.Capacity);
        return sb.ToString();
    }

    public static ShotWin Describe(IntPtr h)
    {
        ShotWin w = new ShotWin();
        w.Hwnd = h;
        uint pid;
        GetWindowThreadProcessId(h, out pid);
        w.Pid = pid;
        w.Title = Title(h);
        w.Visible = IsWindowVisible(h);
        RECT r;
        GetWindowRect(h, out r);
        w.Left = r.Left;
        w.Top = r.Top;
        w.Right = r.Right;
        w.Bottom = r.Bottom;
        return w;
    }

    public static ShotWin[] ListWindows()
    {
        List<ShotWin> list = new List<ShotWin>();
        EnumWindows(delegate(IntPtr h, IntPtr l)
        {
            list.Add(Describe(h));
            return true;
        }, IntPtr.Zero);
        return list.ToArray();
    }

    public static bool Exists(IntPtr h) { return IsWindow(h); }
    public static IntPtr Foreground() { return GetForegroundWindow(); }

    public static bool GetRect(IntPtr h, out int left, out int top, out int width, out int height)
    {
        RECT r;
        left = 0; top = 0; width = 0; height = 0;
        if (!GetWindowRect(h, out r)) return false;
        left = r.Left;
        top = r.Top;
        width = r.Right - r.Left;
        height = r.Bottom - r.Top;
        return true;
    }

    public static bool GetClient(IntPtr h, out int width, out int height)
    {
        RECT r;
        width = 0; height = 0;
        if (!GetClientRect(h, out r)) return false;
        width = r.Right - r.Left;
        height = r.Bottom - r.Top;
        return true;
    }

    public static bool Print(IntPtr h, IntPtr hdc, uint flags) { return PrintWindow(h, hdc, flags); }
}
'@

$loaded = $false
try { $null = [Win32Shot]; $loaded = $true } catch { $loaded = $false }
if (-not $loaded) {
    Add-Type -TypeDefinition $shotCode -ErrorAction Stop
}

# DPI 感知必须在创建任何位图/DC 之前设置。
$dpiAware = [int][Win32Shot]::DpiAware()

function Get-ProcName([uint32]$processId) {
    $p = Get-Process -Id ([int]$processId) -ErrorAction SilentlyContinue
    if ($p) { return [string]$p.ProcessName }
    return "?"
}

function Format-ShotWin($w) {
    $title = [string]$w.Title
    if (-not $Raw) { $title = Escape-NonAscii $title }
    return ("hwnd=" + [Win32Shot]::Handle($w.Hwnd) +
        " pid=" + $w.Pid +
        " proc=" + (Get-ProcName $w.Pid) +
        " visible=" + [int]$w.Visible +
        " rect=" + $w.Left + "," + $w.Top + "," + $w.Right + "," + $w.Bottom +
        " title=" + $title)
}

function Test-WindowMatch($w) {
    if (-not $Window) { return $true }
    if ($Window -match '^0[xX][0-9a-fA-F]+$' -or $Window -match '^\d+$') {
        $h = [IntPtr]::Zero
        try { $h = [Win32Shot]::ParseHandle($Window) } catch { $h = [IntPtr]::Zero }
        if ($h -ne [IntPtr]::Zero) { return ($w.Hwnd -eq $h) }
    }
    return ($w.Title.IndexOf($Window, [StringComparison]::OrdinalIgnoreCase) -ge 0)
}

function Resolve-Target {
    if ($Window -and ($Window -match '^0[xX][0-9a-fA-F]+$' -or $Window -match '^\d+$')) {
        $h = [IntPtr]::Zero
        try { $h = [Win32Shot]::ParseHandle($Window) } catch { $h = [IntPtr]::Zero }
        if ($h -ne [IntPtr]::Zero -and [Win32Shot]::Exists($h)) { return [Win32Shot]::Describe($h) }
    }
    if (-not $Window -and $ProcessId -eq 0) {
        $fg = [Win32Shot]::Foreground()
        if ($fg -eq [IntPtr]::Zero) { throw "没有前台窗口，也没有指定 -Window/-ProcessId" }
        return [Win32Shot]::Describe($fg)
    }
    $matches = @()
    foreach ($w in [Win32Shot]::ListWindows()) {
        if ($ProcessId -ne 0 -and $w.Pid -ne $ProcessId) { continue }
        if ($Window -and -not (Test-WindowMatch $w)) { continue }
        $matches += $w
    }
    if ($matches.Count -eq 1) { return $matches[0] }
    if ($matches.Count -eq 0) {
        throw ("没有窗口匹配 Window='" + (Escape-NonAscii $Window) + "' ProcessId=" + $ProcessId)
    }
    $lines = @()
    foreach ($w in $matches) { $lines += ("  " + (Format-ShotWin $w)) }
    throw ("匹配到 " + $matches.Count + " 个窗口，请用 hwnd 精确指定：`r`n" + ($lines -join "`r`n"))
}

function Test-BitmapBlank($bmp) {
    # 抽样检查：PrintWindow 对某些 DWM/硬件加速窗口会返回全黑。
    $stepX = [Math]::Max([int]($bmp.Width / 8), 1)
    $stepY = [Math]::Max([int]($bmp.Height / 8), 1)
    for ($x = 0; $x -lt $bmp.Width; $x += $stepX) {
        for ($y = 0; $y -lt $bmp.Height; $y += $stepY) {
            $c = $bmp.GetPixel($x, $y)
            if ($c.R -ne 0 -or $c.G -ne 0 -or $c.B -ne 0) { return $false }
        }
    }
    return $true
}

$stamp = Get-Date -Format "yyyyMMdd-HHmmss"
if (-not $Out) { $Out = Join-Path $env:TEMP ("win7h-shot-" + $stamp + ".png") }
$outDir = Split-Path -Parent $Out
if ($outDir -and -not (Test-Path $outDir)) { New-Item -ItemType Directory -Force -Path $outDir | Out-Null }

$mode = "desktop"
$target = $null
$printOk = 0
$fallback = "none"
$bmp = $null
$g = $null
try {
    if ($Window -or $ProcessId -ne 0) {
        $mode = "window"
        $target = Resolve-Target
        if ($Client) {
            $w = 0; $h = 0
            if (-not [Win32Shot]::GetClient($target.Hwnd, [ref]$w, [ref]$h)) { throw "GetClientRect 失败" }
            $x = 0; $y = 0
        } else {
            $x = 0; $y = 0; $w = 0; $h = 0
            if (-not [Win32Shot]::GetRect($target.Hwnd, [ref]$x, [ref]$y, [ref]$w, [ref]$h)) { throw "GetWindowRect 失败" }
        }
        if ($w -le 0 -or $h -le 0) { throw ("窗口尺寸无效：" + $w + "x" + $h + "（最小化或尚未创建？）") }

        $bmp = New-Object System.Drawing.Bitmap -ArgumentList @($w, $h)
        $g = [System.Drawing.Graphics]::FromImage($bmp)
        $hdc = $g.GetHdc()
        try {
            if ($Client) { $printOk = [int][Win32Shot]::Print($target.Hwnd, $hdc, 1) }
            else { $printOk = [int][Win32Shot]::Print($target.Hwnd, $hdc, 0) }
        } finally {
            $g.ReleaseHdc($hdc)
        }
        # 先释放 Graphics 再读像素，避免 GDI+ 锁冲突；回退时重新创建。
        $g.Dispose()
        $g = $null
        $blank = Test-BitmapBlank $bmp
        if ((-not $Client) -and ($printOk -eq 0 -or $blank) -and $target.Visible) {
            # PrintWindow 失败或全黑：窗口可见时退回屏幕抓取。
            $g = [System.Drawing.Graphics]::FromImage($bmp)
            $g.CopyFromScreen($x, $y, 0, 0, $bmp.Size)
            $fallback = "screen"
        }
    } else {
        $x = [Win32Shot]::VirtualX()
        $y = [Win32Shot]::VirtualY()
        $w = [Win32Shot]::VirtualWidth()
        $h = [Win32Shot]::VirtualHeight()
        if ($w -le 0 -or $h -le 0) { throw ("虚拟桌面尺寸无效：" + $w + "x" + $h) }
        $bmp = New-Object System.Drawing.Bitmap -ArgumentList @($w, $h)
        $g = [System.Drawing.Graphics]::FromImage($bmp)
        $g.CopyFromScreen($x, $y, 0, 0, $bmp.Size)
    }

    $bmp.Save($Out, [System.Drawing.Imaging.ImageFormat]::Png)
} finally {
    if ($g) { $g.Dispose() }
    if ($bmp) { $bmp.Dispose() }
}

$sha = Get-Sha256 $Out
$size = 0
if (Test-Path $Out -PathType Leaf) { $size = (Get-Item $Out).Length }

"[shot]"
"mode=" + $mode
"dpi_aware=" + $dpiAware
"virtual_screen=" + ([Win32Shot]::VirtualX()) + "," + ([Win32Shot]::VirtualY()) + "," + ([Win32Shot]::VirtualWidth()) + "x" + ([Win32Shot]::VirtualHeight())
if ($target) {
    Format-ShotWin $target
    "client_only=" + [int][bool]$Client
    "print_window=" + $printOk
    "fallback=" + $fallback
}
"path=" + (Escape-NonAscii $Out)
"image=" + $w + "x" + $h
"bytes=" + $size
"sha256=" + $sha

exit 0
