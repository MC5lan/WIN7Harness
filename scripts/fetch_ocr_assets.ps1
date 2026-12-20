# 获取可选的桌面 OCR 资产（来自 restoria 仓库的 ai/ 目录）
#
# 用法（仓库根目录）：
#   powershell -ExecutionPolicy Bypass -File scripts\fetch_ocr_assets.ps1 -Source D:\path\to\restoria
#   powershell -ExecutionPolicy Bypass -File scripts\fetch_ocr_assets.ps1 -Source D:\path\to\restoria\ai
#
# 复制到 third_party\ocr\ai（已加入 .gitignore，不提交二进制）：
#   ai\onnxruntime.dll                     Win8+ 原版 ONNX Runtime 1.14.1
#   ai\win7\*                              Win7 兼容层（垫片 DLL + 补丁版 onnxruntime.dll）
#   ai\ocr\ch_PP-OCRv3_det_infer.onnx      文本检测
#   ai\ocr\ch_PP-OCRv3_rec_infer.onnx      文本识别
#   ai\ocr\keys.txt                        字典
#
# 运行时可被 WIN7H_OCR_DIR 覆盖；默认搜索程序旁 ai/、third_party\ocr\ai 等目录。

param(
    [string]$Source = "",
    [string]$OutDir = ""
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
if (-not $OutDir) { $OutDir = Join-Path $root "third_party\ocr\ai" }

function Resolve-AiDir([string]$src) {
    $candidates = @()
    if ($src) {
        $candidates = @($src, (Join-Path $src "ai"))
    } else {
        $candidates = @(
            (Join-Path $root "ai"),
            (Join-Path (Split-Path -Parent $root) "restoria\ai"),
            (Join-Path (Split-Path -Parent $root) "restoria-inspect\ai"),
            (Join-Path $env:USERPROFILE "restoria\ai")
        )
    }
    foreach ($c in $candidates) {
        if ($c -and (Test-Path (Join-Path $c "ocr\keys.txt") -PathType Leaf)) {
            return (Resolve-Path $c).Path
        }
    }
    throw "未找到 restoria ai 资产（需要 ocr\keys.txt）；请用 -Source 指向 restoria 仓库根目录或其 ai 目录"
}

$src = Resolve-AiDir $Source
Write-Host "OCR asset source: $src"
Write-Host "OCR asset target: $OutDir"

$required = @(
    "ocr\ch_PP-OCRv3_det_infer.onnx",
    "ocr\ch_PP-OCRv3_rec_infer.onnx",
    "ocr\keys.txt"
)
foreach ($rel in $required) {
    if (-not (Test-Path (Join-Path $src $rel) -PathType Leaf)) {
        throw "缺少必要文件：$(Join-Path $src $rel)"
    }
}
$hasModern = Test-Path (Join-Path $src "onnxruntime.dll") -PathType Leaf
$hasWin7 = Test-Path (Join-Path $src "win7\onnxruntime.dll") -PathType Leaf
if (-not $hasModern -and -not $hasWin7) {
    throw "缺少 onnxruntime.dll（原版或 win7 兼容层至少需要一个）：$src"
}

New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
New-Item -ItemType Directory -Force -Path (Join-Path $OutDir "ocr") | Out-Null
New-Item -ItemType Directory -Force -Path (Join-Path $OutDir "win7") | Out-Null

foreach ($rel in $required) {
    Copy-Item (Join-Path $src $rel) (Join-Path $OutDir $rel) -Force
}
if ($hasModern) {
    Copy-Item (Join-Path $src "onnxruntime.dll") (Join-Path $OutDir "onnxruntime.dll") -Force
}
if ($hasWin7) {
    $srcWin7 = Join-Path $src "win7"
    foreach ($f in (Get-ChildItem $srcWin7 -File)) {
        Copy-Item $f.FullName (Join-Path $OutDir "win7\$($f.Name)") -Force
    }
}

$files = @(Get-ChildItem $OutDir -Recurse -File)
$bytes = 0
foreach ($f in $files) { $bytes += $f.Length }
Write-Host ("OCR assets staged: {0} files, {1:N1} MB -> {2}" -f $files.Count, ($bytes / 1MB), $OutDir)
if ($hasModern) { Write-Host "  原版 onnxruntime.dll: yes" }
if ($hasWin7) { Write-Host "  win7 兼容层: yes" }
if (-not $hasWin7) { Write-Host "  警告：未包含 win7 兼容层，Win7 SP1 上 OCR 将不可用" -ForegroundColor Yellow }
if (-not $hasModern) { Write-Host "  提示：未包含原版 onnxruntime.dll，仅 Win7 兼容层（Win7 上可用）" -ForegroundColor Yellow }
