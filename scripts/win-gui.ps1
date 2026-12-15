# WIN7Harness Win7 GUI 辅助脚本（window_list / send_keys）。
#
# 目标：在没有 WebView2 的原生 Win32 界面上也能干活（安装器、对话框、记事本等）。
# 只依赖 Win7 自带的 .NET 3.5 + PowerShell 2.0；C# 由 Add-Type 调用系统自带 csc 编译，
# 不需要 csc 在 PATH 里。
#
# 例（仓库根目录）：
#   powershell -ExecutionPolicy Bypass -File scripts\win-gui.ps1
#   powershell -ExecutionPolicy Bypass -File scripts\win-gui.ps1 -Action list -Window 记事本
#   powershell -ExecutionPolicy Bypass -File scripts\win-gui.ps1 -Action focus -ProcessId 1234
#   powershell -ExecutionPolicy Bypass -File scripts\win-gui.ps1 -Action keys -Window 记事本 -Keys "{ENTER}"
#   powershell -ExecutionPolicy Bypass -File scripts\win-gui.ps1 -Action text -Window 记事本 -Text "hello"
#   powershell -ExecutionPolicy Bypass -File scripts\win-gui.ps1 -Action post -Window 0x000A0B2C -Text "hello"
#
# 说明：
# - list 默认只列可见窗口，-All 包含隐藏窗口。标题/类名里的非 ASCII 转义成 \uXXXX
#   （-Raw 输出原文）。hwnd 接受 0x 十六进制或十进制。
# - keys/text 会先把目标窗口切到前台再走 SendKeys；切换失败时直接报错、不发送按键，
#   避免把按键打进别的窗口。UAC 提权窗口在安全桌面上，普通权限进程无法驱动。
# - post 不切前台，直接向目标句柄 PostMessage WM_CHAR；对经典 EDIT/RichEdit 有效，
#   对 DirectUI/需要 IME 的控件无效。目标可以是子窗口句柄（list 只枚举顶层窗口）。

param(
    [ValidateSet("list", "focus", "keys", "text", "post")]
    [string]$Action = "list",
    [string]$Window = "",
    [int]$ProcessId = 0,
    [string]$Keys = "",
    [string]$Text = "",
    [int]$Wait = 300,
    [switch]$All,
    [switch]$Raw
)

$ErrorActionPreference = "Stop"

# 与 env-probe.ps1 保持一致：报告保持 ASCII 安全，非 ASCII 转成 \uXXXX。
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

# SendKeys 里 + ^ % ~ ( ) { } 是元字符，字面量要用花括号包起来。
function Escape-SendKeys([string]$s) {
    if ($null -eq $s) { return "" }
    $sb = New-Object System.Text.StringBuilder
    foreach ($ch in [char[]]$s) {
        if ("+^%~(){}".IndexOf($ch) -ge 0) { [void]$sb.Append("{" + $ch + "}") } else { [void]$sb.Append($ch) }
    }
    return $sb.ToString()
}

$guiCode = @'
using System;
using System.Collections.Generic;
using System.Globalization;
using System.Runtime.InteropServices;
using System.Text;

public class WinInfo
{
    public IntPtr Hwnd;
    public uint Pid;
    public string Title;
    public string Class;
    public bool Visible;
    public bool Enabled;
    public int Left;
    public int Top;
    public int Right;
    public int Bottom;
}

public static class Win32Gui
{
    public delegate bool EnumWindowsProc(IntPtr hWnd, IntPtr lParam);

    [StructLayout(LayoutKind.Sequential)]
    public struct RECT { public int Left; public int Top; public int Right; public int Bottom; }

    [DllImport("user32.dll")]
    static extern bool EnumWindows(EnumWindowsProc cb, IntPtr lParam);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)]
    static extern int GetWindowText(IntPtr hWnd, StringBuilder text, int count);
    [DllImport("user32.dll")]
    static extern int GetWindowTextLength(IntPtr hWnd);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)]
    static extern int GetClassName(IntPtr hWnd, StringBuilder text, int count);
    [DllImport("user32.dll")]
    static extern bool IsWindowVisible(IntPtr hWnd);
    [DllImport("user32.dll")]
    static extern bool IsWindowEnabled(IntPtr hWnd);
    [DllImport("user32.dll")]
    static extern bool IsWindow(IntPtr hWnd);
    [DllImport("user32.dll")]
    static extern bool IsIconic(IntPtr hWnd);
    [DllImport("user32.dll")]
    static extern bool ShowWindow(IntPtr hWnd, int cmd);
    [DllImport("user32.dll")]
    static extern bool SetForegroundWindow(IntPtr hWnd);
    [DllImport("user32.dll")]
    static extern void SwitchToThisWindow(IntPtr hWnd, bool fAltTab);
    [DllImport("user32.dll")]
    static extern IntPtr GetForegroundWindow();
    [DllImport("user32.dll")]
    static extern uint GetWindowThreadProcessId(IntPtr hWnd, out uint pid);
    [DllImport("user32.dll")]
    static extern bool AttachThreadInput(uint idAttach, uint idAttachTo, bool attach);
    [DllImport("kernel32.dll")]
    static extern uint GetCurrentThreadId();
    [DllImport("user32.dll")]
    static extern bool GetWindowRect(IntPtr hWnd, out RECT rect);
    [DllImport("user32.dll")]
    static extern bool PostMessage(IntPtr hWnd, uint msg, IntPtr wParam, IntPtr lParam);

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

    public static string Class(IntPtr h)
    {
        StringBuilder sb = new StringBuilder(256);
        GetClassName(h, sb, sb.Capacity);
        return sb.ToString();
    }

    public static WinInfo Describe(IntPtr h)
    {
        WinInfo w = new WinInfo();
        w.Hwnd = h;
        uint pid;
        GetWindowThreadProcessId(h, out pid);
        w.Pid = pid;
        w.Title = Title(h);
        w.Class = Class(h);
        w.Visible = IsWindowVisible(h);
        w.Enabled = IsWindowEnabled(h);
        RECT r;
        GetWindowRect(h, out r);
        w.Left = r.Left;
        w.Top = r.Top;
        w.Right = r.Right;
        w.Bottom = r.Bottom;
        return w;
    }

    public static WinInfo[] ListWindows()
    {
        List<WinInfo> list = new List<WinInfo>();
        EnumWindows(delegate(IntPtr h, IntPtr l)
        {
            list.Add(Describe(h));
            return true;
        }, IntPtr.Zero);
        return list.ToArray();
    }

    public static bool Exists(IntPtr h) { return IsWindow(h); }

    public static IntPtr Foreground() { return GetForegroundWindow(); }

    public static bool ForceForeground(IntPtr h)
    {
        if (IsIconic(h)) ShowWindow(h, 9);
        IntPtr fg = GetForegroundWindow();
        uint pid;
        uint fgThread = GetWindowThreadProcessId(fg, out pid);
        uint myThread = GetCurrentThreadId();
        bool attached = false;
        if (fgThread != 0 && fgThread != myThread)
            attached = AttachThreadInput(fgThread, myThread, true);
        bool ok = SetForegroundWindow(h);
        if (!ok)
        {
            // 前台锁会拒绝后台进程；SwitchToThisWindow 是 Win7 上仍在的兜底。
            SwitchToThisWindow(h, true);
            ok = (GetForegroundWindow() == h);
        }
        if (attached) AttachThreadInput(fgThread, myThread, false);
        return ok;
    }

    public static int PostText(IntPtr h, string text)
    {
        if (text == null) return 0;
        int sent = 0;
        foreach (char c in text)
        {
            if (PostMessage(h, 0x0102, new IntPtr((int)c), IntPtr.Zero)) sent++;
        }
        return sent;
    }
}
'@

$loaded = $false
try { $null = [Win32Gui]; $loaded = $true } catch { $loaded = $false }
if (-not $loaded) {
    Add-Type -TypeDefinition $guiCode -ErrorAction Stop
}

$script:procCache = @{}
function Get-ProcName([uint32]$processId) {
    $key = [int]$processId
    if ($script:procCache.ContainsKey($key)) { return $script:procCache[$key] }
    $name = "?"
    $p = Get-Process -Id $key -ErrorAction SilentlyContinue
    if ($p) { $name = [string]$p.ProcessName }
    $script:procCache[$key] = $name
    return $name
}

function Format-Win($w) {
    $title = [string]$w.Title
    if (-not $Raw) { $title = Escape-NonAscii $title }
    return ("hwnd=" + [Win32Gui]::Handle($w.Hwnd) +
        " pid=" + $w.Pid +
        " proc=" + (Get-ProcName $w.Pid) +
        " visible=" + [int]$w.Visible +
        " enabled=" + [int]$w.Enabled +
        " class=" + (Escape-NonAscii ([string]$w.Class)) +
        " rect=" + $w.Left + "," + $w.Top + "," + $w.Right + "," + $w.Bottom +
        " title=" + $title)
}

function Test-WindowMatch($w) {
    if (-not $Window) { return $true }
    if ($Window -match '^0[xX][0-9a-fA-F]+$' -or $Window -match '^\d+$') {
        $h = [IntPtr]::Zero
        try { $h = [Win32Gui]::ParseHandle($Window) } catch { $h = [IntPtr]::Zero }
        if ($h -ne [IntPtr]::Zero) { return ($w.Hwnd -eq $h) }
    }
    return ($w.Title.IndexOf($Window, [StringComparison]::OrdinalIgnoreCase) -ge 0)
}

function Resolve-Target {
    # 显式句柄优先，允许是子窗口（EnumWindows 只看顶层）。
    if ($Window -and ($Window -match '^0[xX][0-9a-fA-F]+$' -or $Window -match '^\d+$')) {
        $h = [IntPtr]::Zero
        try { $h = [Win32Gui]::ParseHandle($Window) } catch { $h = [IntPtr]::Zero }
        if ($h -ne [IntPtr]::Zero -and [Win32Gui]::Exists($h)) { return [Win32Gui]::Describe($h) }
    }
    if (-not $Window -and $ProcessId -eq 0) {
        $fg = [Win32Gui]::Foreground()
        if ($fg -eq [IntPtr]::Zero) { throw "没有前台窗口，也没有指定 -Window/-ProcessId" }
        return [Win32Gui]::Describe($fg)
    }
    $matches = @()
    foreach ($w in [Win32Gui]::ListWindows()) {
        if ($ProcessId -ne 0 -and $w.Pid -ne $ProcessId) { continue }
        if ($Window -and -not (Test-WindowMatch $w)) { continue }
        $matches += $w
    }
    if ($matches.Count -eq 1) { return $matches[0] }
    if ($matches.Count -eq 0) {
        throw ("没有窗口匹配 Window='" + (Escape-NonAscii $Window) + "' ProcessId=" + $ProcessId)
    }
    $lines = @()
    foreach ($w in $matches) { $lines += ("  " + (Format-Win $w)) }
    throw ("匹配到 " + $matches.Count + " 个窗口，请用 hwnd 精确指定：`r`n" + ($lines -join "`r`n"))
}

function Set-ForegroundOrThrow($w) {
    $null = [Win32Gui]::ForceForeground($w.Hwnd)
    Start-Sleep -Milliseconds ([Math]::Min([Math]::Max($Wait, 0), 5000))
    $fg = [Win32Gui]::Foreground()
    if ($fg -ne $w.Hwnd) {
        throw ("前台切换失败：目标是 " + [Win32Gui]::Handle($w.Hwnd) + "，当前前台是 " + [Win32Gui]::Handle($fg) +
            "；已放弃发送按键，避免打进别的窗口。可先把脚本窗口放到前台，或以相同权限级别运行。")
    }
}

switch ($Action) {
    "list" {
        $wins = @()
        foreach ($w in [Win32Gui]::ListWindows()) {
            if (-not $All -and -not $w.Visible) { continue }
            if ($ProcessId -ne 0 -and $w.Pid -ne $ProcessId) { continue }
            if (-not (Test-WindowMatch $w)) { continue }
            $wins += $w
        }
        "[windows]"
        "count=" + $wins.Count
        foreach ($w in $wins) { Format-Win $w }
    }
    "focus" {
        $t = Resolve-Target
        $null = [Win32Gui]::ForceForeground($t.Hwnd)
        Start-Sleep -Milliseconds ([Math]::Min([Math]::Max($Wait, 0), 5000))
        $fg = [Win32Gui]::Foreground()
        "[target]"
        Format-Win $t
        "[result]"
        "focus_ok=" + [int]($fg -eq $t.Hwnd)
        "foreground=" + [Win32Gui]::Handle($fg)
        if ($fg -ne $t.Hwnd) { "hint=当前进程没有前台权限（常见于被 agent/服务在后台拉起）。请在交互式控制台里运行本脚本，或改用 -Action post 直接向控件句柄投递。" }
    }
    "keys" {
        if (-not $Keys) { throw "keys 动作需要 -Keys（SendKeys 语法，例如 {ENTER}、^c、%{F4}）" }
        Add-Type -AssemblyName System.Windows.Forms
        $t = Resolve-Target
        Set-ForegroundOrThrow $t
        [System.Windows.Forms.SendKeys]::SendWait($Keys)
        "[target]"
        Format-Win $t
        "[result]"
        "sent_keys=" + (Escape-NonAscii $Keys)
        "apartment=" + [Threading.Thread]::CurrentThread.ApartmentState.ToString()
    }
    "text" {
        if (-not $Text) { throw "text 动作需要 -Text（按字面量发送，元字符会自动转义）" }
        Add-Type -AssemblyName System.Windows.Forms
        $t = Resolve-Target
        Set-ForegroundOrThrow $t
        [System.Windows.Forms.SendKeys]::SendWait((Escape-SendKeys $Text))
        "[target]"
        Format-Win $t
        "[result]"
        "sent_text=" + (Escape-NonAscii $Text)
        "apartment=" + [Threading.Thread]::CurrentThread.ApartmentState.ToString()
    }
    "post" {
        if (-not $Text) { throw "post 动作需要 -Text" }
        $t = Resolve-Target
        $n = [Win32Gui]::PostText($t.Hwnd, $Text)
        "[target]"
        Format-Win $t
        "[result]"
        "posted_chars=" + $n
        "note=PostMessage 只表示消息投递成功，目标控件是否处理取决于控件类型。"
    }
}

exit 0
