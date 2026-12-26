param(
  [string]$ChromePath = ''
)

$ErrorActionPreference = 'Stop'
$root = (Resolve-Path (Join-Path $PSScriptRoot '..\..\..')).Path
if (-not $ChromePath) {
  $cmd = Get-Command chrome.exe -ErrorAction SilentlyContinue
  if ($cmd) { $ChromePath = $cmd.Source }
  if (-not $ChromePath) {
    $candidates = @(
      "$env:ProgramFiles\Google\Chrome\Application\chrome.exe",
      "$env:ProgramFiles(x86)\Google\Chrome\Application\chrome.exe",
      "$env:ProgramFiles\Microsoft\Edge\Application\msedge.exe",
      "$env:ProgramFiles(x86)\Microsoft\Edge\Application\msedge.exe"
    )
    $ChromePath = $candidates | Where-Object { Test-Path -LiteralPath $_ } | Select-Object -First 1
  }
}
if (-not $ChromePath -or -not (Test-Path -LiteralPath $ChromePath)) {
  throw '未找到 Chrome/Edge；请通过 -ChromePath 指定可执行文件。'
}

$index = Get-Content (Join-Path $root 'internal\webchat\web\index.html') -Raw
$css = Get-Content (Join-Path $root 'internal\webchat\web\app.css') -Raw
$i18n = Get-Content (Join-Path $root 'internal\webchat\web\i18n.js') -Raw

$bridge = @'
window.state=async()=>({ready:true,session_id:'s',sessions:[],history:[],workgroups:{groups:[],current:''}});
window.settings=async()=>({language:'zh-CN',send_on_enter:true});
window.usage=async()=>({ready:false});
window.contextList=async()=>({files:[],sessions:[],skills:[]});
window.slashList=async()=>[];
window.taskBoard=async()=>({});
window.notices=async()=>({});
window.saveUIPref=async()=>{};
window.uiError=()=>{};
'@
$probe = @'
setTimeout(()=>{
  const out=document.createElement('pre');out.id='opt007';document.body.appendChild(out);
  window.renderHistory([]);
  let adds=0;
  const old=Node.prototype.appendChild;
  Node.prototype.appendChild=function(){adds++;return old.apply(this,arguments)};
  for(let i=0;i<100;i++)window.agentEvent({kind:'reasoning',text:'x'});
  window.agentEvent({kind:'turn_end',usage:{total_tokens:1}});
  // 控制事件必须先 flush 待处理帧，并保持错误/取消在 UI 上可见。
  window.agentEvent({kind:'content',text:'draft'});
  window.agentEvent({kind:'error',text:'probe error'});
  const errorVisible=!!document.querySelector('.msg .text.error');
  window.agentEvent({kind:'content',text:'cancelled draft'});
  window.agentEvent({kind:'status',text:'已停止'});
  const reason=document.querySelector('.reasoningtext');
  out.textContent=JSON.stringify({
    text:reason?reason.textContent:'',
    adds:adds,
    final:!!document.querySelector('.msg.final .final-label'),
    status:document.getElementById('status').textContent,
    errorVisible:errorVisible,
    cancelStatus:document.getElementById('status').textContent==='已停止'
  });
},100);
'@

function Invoke-Probe([string]$app) {
  $nonce = [guid]::NewGuid().ToString('N')
  $body = $index.Replace('{{APP_CSS}}', $css).
    Replace('{{APP_NONCE}}', $nonce).
    Replace('{{APP_LOGO}}', 'data:image/png;base64,AA==').
    Replace('{{APP_JS}}', ("'use strict';`n" + $bridge + $i18n + $app + $probe))
  $htmlPath = Join-Path $env:TEMP ('win7h-opt007-' + [guid]::NewGuid().ToString('N') + '.html')
  $outPath = Join-Path $env:TEMP ('win7h-opt007-' + [guid]::NewGuid().ToString('N') + '.out')
  try {
    Set-Content -LiteralPath $htmlPath -Value $body -Encoding utf8
    # Chrome 在受限 Windows 环境可能把统计注册表失败写到 stderr；这不是探针失败。
    $savedEap = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    & $ChromePath --headless=new --disable-gpu --no-sandbox --allow-file-access-from-files --dump-dom --virtual-time-budget=2000 $htmlPath 2>$null | Set-Content -LiteralPath $outPath -Encoding utf8
    $ErrorActionPreference = $savedEap
    $dom = Get-Content -LiteralPath $outPath -Raw
    $m = [regex]::Match($dom, '<pre id="opt007">([^<]+)</pre>')
    if (-not $m.Success) { throw '浏览器未输出 opt007 探针结果。' }
    return ($m.Groups[1].Value | ConvertFrom-Json)
  } finally {
    Remove-Item -LiteralPath $htmlPath,$outPath -Force -ErrorAction SilentlyContinue
  }
}

$currentApp = Get-Content (Join-Path $root 'internal\webchat\web\app.js') -Raw
$current = Invoke-Probe $currentApp
if ($current.text.Length -ne 100 -or -not $current.final -or -not $current.errorVisible -or -not $current.cancelStatus) {
  throw "当前前端流式收尾异常：$($current | ConvertTo-Json -Compress)"
}
if ($current.adds -gt 48) {
  throw "当前前端仍产生过多 DOM appendChild：$($current.adds)"
}

# 以 HEAD 中未优化的 app.js 做同一浏览器夹具，确认本轮确实减少了逐帧 DOM 写入。
$oldApp = (& git -C $root show 'HEAD:internal/webchat/web/app.js') -join "`n"
$old = Invoke-Probe $oldApp
if ($old.text.Length -ne 100 -or -not $old.final -or -not $old.errorVisible -or -not $old.cancelStatus) {
  throw "HEAD 前端流式收尾异常：$($old | ConvertTo-Json -Compress)"
}
if ($old.adds -le $current.adds) {
  throw "未观察到 DOM 写入下降：HEAD=$($old.adds)，当前=$($current.adds)"
}

[pscustomobject]@{
  current_appendChild = [int]$current.adds
  baseline_appendChild = [int]$old.adds
  merged_text_length = $current.text.Length
  turn_finalized = [bool]$current.final
  error_visible = [bool]$current.errorVisible
  cancel_status = [bool]$current.cancelStatus
  status = [string]$current.status
} | ConvertTo-Json -Compress
