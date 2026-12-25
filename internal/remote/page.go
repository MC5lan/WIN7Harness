package remote

// indexHTML 手机端页面（v1.28 指挥台 2.0）。
// 仍然刻意做成单文件、无外部资源：现场可能只有 2G/3G 信号，
// 少一个请求就少一次"白屏等半天"。
//
// 2.0 相比 1.x 多了四件事：
//  1. 会话列表与增量输出查看（不再只能看事件流）
//  2. 电脑端的确认框可以在这里点
//  3. 断线自动重连，并用 localStorage 记住进度，回来不重复不丢
//  4. 扫二维码直接进来自动配对（配对码通过 URL hash 带过来）
const indexHTML = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Win7 Harness 指挥台</title>
<style>
:root{
  color-scheme:light;
  --surface-page:#FFFFFF;
  --surface-raised:#FAFBFD;
  --surface-sunken:#F4F5F7;
  --surface-overlay:#FFFFFF;
  --border-subtle:#E5E7EB;
  --border-strong:#D1D5DB;
  --text-primary:#111827;
  --text-secondary:#4B5563;
  --text-tertiary:#6B7280;
  --text-on-accent:#FFFFFF;
  --accent:#D97757;
  --accent-hover:#C4633F;
  --accent-soft:#FBF0EB;
  --accent-border:#EFC9BA;
  --status-ok:#15803D;
  --status-ok-soft:#ECFDF3;
  --status-bad:#DC2626;
  --status-bad-soft:#FEF2F2;
  --status-warn:#B45309;
  --status-warn-soft:#FEF3C7;
  --shadow-1:0 1px 2px rgba(15,23,42,.05);
  --shadow-2:0 4px 12px rgba(15,23,42,.07);
  --shadow-3:0 14px 36px rgba(15,23,42,.12);
  --font-sans:"Microsoft YaHei","Segoe UI","PingFang SC","Helvetica Neue",Arial,sans-serif;
  --font-mono:Consolas,"Microsoft YaHei","Courier New",monospace;
  --r-control:8px;
  --r-card:10px;
  --r-panel:12px;
  --r-pill:999px;
}
html[data-theme="dark"]{
  color-scheme:dark;
  --surface-page:#121316;
  --surface-raised:#181A1F;
  --surface-sunken:#0D0E11;
  --surface-overlay:#1E2128;
  --border-subtle:#262932;
  --border-strong:#353945;
  --text-primary:#F3F4F6;
  --text-secondary:#A1A7B5;
  --text-tertiary:#737A8A;
  --accent:#E08A6B;
  --accent-hover:#EDA98F;
  --accent-soft:#33211A;
  --accent-border:#5C3628;
  --status-ok:#4ADE80;
  --status-ok-soft:#0F291E;
  --status-bad:#F87171;
  --status-bad-soft:#2E1618;
  --status-warn:#FBBF24;
  --status-warn-soft:#2B210E;
  --shadow-1:0 1px 2px rgba(0,0,0,.42);
  --shadow-2:0 4px 14px rgba(0,0,0,.52);
  --shadow-3:0 16px 40px rgba(0,0,0,.65);
}
html[data-theme="hc"]{
  color-scheme:dark;
  --surface-page:#000000;
  --surface-raised:#000000;
  --surface-sunken:#000000;
  --surface-overlay:#0A0A0A;
  --border-subtle:#FFFFFF;
  --border-strong:#FFFFFF;
  --text-primary:#FFFFFF;
  --text-secondary:#E0E0E0;
  --text-tertiary:#B8B8B8;
  --text-on-accent:#000000;
  --accent:#FF9E7A;
  --accent-hover:#FFB99C;
  --accent-soft:#3A1F14;
  --accent-border:#FF9E7A;
  --status-ok:#40E060;
  --status-ok-soft:#00200C;
  --status-bad:#FF4040;
  --status-bad-soft:#200000;
  --status-warn:#FFC040;
  --status-warn-soft:#201800;
  --shadow-1:none;
  --shadow-2:none;
  --shadow-3:none;
}
*{box-sizing:border-box}
html,body{margin:0}
body{font:14px/1.7 var(--font-sans);background:var(--surface-page);color:var(--text-primary);padding-bottom:132px;-webkit-text-size-adjust:100%}
header{position:sticky;top:0;z-index:10;display:flex;align-items:center;justify-content:space-between;gap:10px;min-height:50px;padding:8px 16px;background:var(--surface-page);border-bottom:1px solid var(--border-subtle)}
.brandrow{display:flex;align-items:center;gap:10px;min-width:0}
.brand{display:grid;place-items:center;flex:none;width:30px;height:30px;border-radius:8px;background:var(--accent);color:var(--text-on-accent);font-size:15px;font-weight:700;letter-spacing:-.5px}
img.brand{display:block;object-fit:contain;background:transparent}
#targetSel{flex:1;min-width:0;height:34px;padding:0 6px;border:1px solid var(--border-subtle);border-radius:8px;background:var(--surface-raised);color:var(--text-primary);font:500 12px/1.4 var(--font-sans);text-overflow:ellipsis}
#sendMode{flex:none;height:34px;padding:0 6px;border:1px solid var(--border-subtle);border-radius:8px;background:var(--surface-raised);color:var(--text-primary);font:500 12px/1.4 var(--font-sans)}
#targetSel:focus-visible{outline:2px solid var(--accent);outline-offset:2px}
.brandtext{min-width:0}
.h1{font-size:14px;font-weight:600;line-height:1.35;white-space:nowrap}
.subtitle{font-size:12px;color:var(--text-tertiary);line-height:1.4}
.conn{display:inline-flex;align-items:center;gap:6px;max-width:56vw;padding:3px 10px;border-radius:var(--r-pill);background:var(--surface-sunken);color:var(--text-secondary);font-size:12px;line-height:1.5;white-space:nowrap;overflow:hidden}
#st{overflow:hidden;text-overflow:ellipsis}
.small{font-weight:normal;color:var(--text-secondary);font-size:12px}
.help{color:var(--text-secondary);font-size:13px;line-height:1.7}
.tabs{display:flex;gap:2px;margin:12px 16px 0;padding:3px;border-radius:9px;background:var(--surface-sunken)}
.tab{flex:1;display:flex;align-items:center;justify-content:center;min-height:32px;padding:0 11px;border:1px solid transparent;border-radius:7px;color:var(--text-secondary);font-size:13px;font-weight:500;cursor:pointer;user-select:none}
.tab.on{background:var(--surface-page);border-color:var(--border-subtle);color:var(--text-primary);box-shadow:var(--shadow-1)}
#log,#convs,#lines,#plans{min-width:0}
#log{padding:16px}
.msg{margin:0 0 12px;padding:10px 12px;border:1px solid var(--border-subtle);border-radius:var(--r-card);background:var(--surface-raised);color:var(--text-primary);font-size:14px;line-height:1.7;white-space:pre-wrap;word-break:break-word;box-shadow:var(--shadow-1)}
.msg.me{margin-left:auto;width:fit-content;max-width:82%;padding:8px 12px;border-radius:var(--r-card) var(--r-card) 3px var(--r-card);background:var(--surface-sunken);box-shadow:none}
.msg.sys{border-color:var(--border-subtle);background:var(--surface-sunken);color:var(--text-secondary);font-size:13px;box-shadow:none}
.msg.err{border-color:var(--status-bad);background:var(--status-bad-soft);color:var(--status-bad);font-size:13px;box-shadow:none}
.msg.tool{padding:8px 12px;background:var(--surface-sunken);border-color:var(--border-subtle);font-size:13px;box-shadow:none}
.msg details{margin:0}
.msg details summary{cursor:pointer;color:var(--accent);font-size:13px;font-weight:500}
.msg pre{position:relative;margin:8px 0;padding:10px 12px;border:1px solid var(--border-subtle);border-radius:8px;background:var(--surface-sunken);color:var(--text-primary);overflow:auto;font-family:var(--font-mono);font-size:12px;line-height:1.6;white-space:pre}
.msg pre button.cp{position:absolute;top:6px;right:6px;min-height:24px;padding:0 8px;border:1px solid var(--border-subtle);border-radius:6px;background:var(--surface-page);color:var(--text-secondary);font-size:12px;line-height:1;box-shadow:var(--shadow-1)}
.msg pre button.cp:hover{color:var(--text-primary);border-color:var(--border-strong)}
button{display:inline-flex;align-items:center;justify-content:center;min-height:34px;padding:0 12px;border:1px solid var(--border-subtle);border-radius:8px;background:var(--surface-raised);color:var(--text-primary);font:inherit;font-size:13px;font-weight:500;line-height:1.5;cursor:pointer;white-space:nowrap;transition:background .12s ease,border-color .12s ease,color .12s ease}
button:hover{background:var(--surface-sunken);border-color:var(--border-strong)}
button:disabled{opacity:.45;cursor:default}
button.primary{background:var(--accent);border-color:var(--accent);color:var(--text-on-accent);font-weight:500}
button.primary:hover{background:var(--accent-hover);border-color:var(--accent-hover)}
button.ghost{background:transparent;border-color:transparent;color:var(--text-secondary)}
button.ghost:hover{background:var(--surface-sunken);border-color:transparent;color:var(--text-primary)}
button.no{background:var(--surface-page);border-color:var(--border-subtle);color:var(--status-bad)}
button.no:hover{background:var(--status-bad-soft);border-color:var(--status-bad);color:var(--status-bad)}
button:focus-visible,.tab:focus-visible,input:focus-visible,textarea:focus-visible{outline:2px solid var(--accent);outline-offset:2px}
.hide{display:none!important}
#pair{display:flex;justify-content:center;padding:28px 16px 16px}
.paircard{width:100%;max-width:420px;padding:22px;border:1px solid var(--border-subtle);border-radius:var(--r-panel);background:var(--surface-raised);box-shadow:var(--shadow-2)}
.paircard .brand{width:42px;height:42px;margin:0 auto 12px;border-radius:11px;font-size:20px}
.paircard h2{margin:0 0 6px;text-align:center;font-size:16px;font-weight:600;line-height:1.35}
.paircard .help{margin:0 0 16px;text-align:center}
#pair input{display:block;width:100%;height:54px;padding:0 12px;border:1px solid var(--border-strong);border-radius:10px;background:var(--surface-page);color:var(--text-primary);font:600 22px/1.2 var(--font-mono);letter-spacing:8px;text-align:center;outline:none}
#pair input:focus{border-color:var(--accent);box-shadow:0 0 0 3px var(--accent-soft)}
#pair input::placeholder{color:var(--text-tertiary);font-weight:400}
.pairrow{display:flex;align-items:center;gap:12px;margin-top:14px}
.pairrow button{flex:none;min-width:110px}
.pairrow .help{flex:1;margin:0}
#bar{position:fixed;left:0;right:0;bottom:0;z-index:8;padding:10px 12px calc(10px + env(safe-area-inset-bottom));background:var(--surface-page);border-top:1px solid var(--border-subtle)}
.composerbox{padding:10px 10px 8px;border:1px solid var(--border-strong);border-radius:12px;background:var(--surface-overlay);box-shadow:var(--shadow-1);transition:border-color .12s ease,box-shadow .12s ease}
.composerbox:focus-within{border-color:var(--accent);box-shadow:var(--shadow-1),0 0 0 3px var(--accent-soft)}
#txt{display:block;width:100%;min-height:44px;max-height:140px;padding:0;border:0;border-radius:0;background:transparent;color:var(--text-primary);font:14px/1.7 var(--font-sans);resize:none;outline:none}
#txt::placeholder{color:var(--text-tertiary)}
.composerbar{display:flex;align-items:center;justify-content:flex-end;gap:8px;margin-top:8px}
.conv{padding:10px 12px;margin-bottom:8px;border:1px solid var(--border-subtle);border-radius:var(--r-card);background:var(--surface-raised);box-shadow:var(--shadow-1);cursor:pointer}
.conv:hover{border-color:var(--border-strong)}
.conv .t{font-size:14px;font-weight:500;line-height:1.5;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.conv .p{margin-top:2px;font-size:12px;color:var(--text-secondary);line-height:1.5;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.dot{display:inline-block;flex:none;width:7px;height:7px;border-radius:50%;background:var(--status-ok)}
.dot.off{background:var(--status-bad)}
#convs,#lines{padding:12px 16px}
#plans{padding:12px 16px 24px}
.card{padding:12px 14px;margin:0 0 10px;border:1px solid var(--border-subtle);border-radius:var(--r-card);background:var(--surface-raised);box-shadow:var(--shadow-1)}
.card .t{font-size:14px;font-weight:500;line-height:1.5}
.card .p{margin-top:4px;font-size:12px;color:var(--text-secondary);line-height:1.6;white-space:pre-wrap;word-break:break-word}
.card .r{display:flex;gap:8px;margin-top:10px}
.card .r button{min-height:30px;padding:0 12px;font-size:12px}
.sec{margin:16px 0 8px;color:var(--text-secondary);font-size:12px;font-weight:500}
#ask{position:fixed;top:12px;left:12px;right:12px;z-index:20;padding:14px;border:1px solid var(--accent-border);border-radius:var(--r-panel);background:var(--surface-overlay);box-shadow:var(--shadow-3)}
#ask .t{margin-bottom:4px;color:var(--text-primary);font-size:14px;font-weight:600}
#ask .d{margin-bottom:10px;max-height:30vh;overflow:auto;color:var(--text-secondary);font-size:13px;line-height:1.6;white-space:pre-wrap;word-break:break-word}
#ask .row{display:flex;gap:8px;justify-content:flex-end}
#stopTip{position:fixed;left:50%;bottom:128px;z-index:9;transform:translateX(-50%);max-width:86vw;padding:5px 12px;border:1px solid var(--border-subtle);border-radius:var(--r-pill);background:var(--surface-overlay);color:var(--text-secondary);font-size:12px;line-height:1.5;text-align:center;box-shadow:var(--shadow-2);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
#stopTip:empty{display:none}
#deskSide{display:none}
@media (min-width:900px){
  body{height:100vh;display:flex;flex-direction:column;overflow:hidden;padding-bottom:0}
  #main{flex:1;display:grid;grid-template-columns:280px minmax(0,1fr);grid-template-rows:auto minmax(0,1fr);min-height:0;width:100%}
  #deskSide{display:flex;flex-direction:column;grid-column:1;grid-row:1/3;min-height:0;overflow:auto;padding:12px;border-right:1px solid var(--border-subtle);background:var(--surface-raised)}
  #deskSide .ds-head{display:flex;align-items:center;justify-content:space-between;margin-bottom:10px;font-size:13px;font-weight:600;color:var(--text-primary)}
  #deskSide .ds-head button{min-height:30px;padding:0 10px;font-size:12px}
  #deskSide .conv{margin-bottom:4px;padding:8px 10px;border:0;border-radius:8px;background:transparent;box-shadow:none}
  #deskSide .conv:hover{background:var(--surface-sunken)}
  #deskSide .conv.on{background:var(--surface-sunken);box-shadow:inset 2px 0 0 var(--accent)}
  .tabs{grid-column:2;grid-row:1;margin:12px 20px 0}
  #log,#convs,#lines,#plans{grid-column:2;grid-row:2;width:100%;max-width:820px;margin:0 auto;overflow:auto;padding:16px 20px}
  #bar{position:static;padding:12px 20px 16px;border-top:0}
  .composerbox{width:100%;max-width:820px;margin:0 auto}
  #stopTip{bottom:96px}
}
</style>
</head>
<body>
<header>
  <div class="brandrow">
    <img class="brand" src="__REMOTE_LOGO__" alt="" aria-hidden="true">
    <div class="brandtext"><div class="h1">WIN7 Harness</div><div class="subtitle" data-en="Remote Console">远程指挥台</div></div>
  </div>
  <div class="conn"><span id="dot" class="dot off"></span><span id="st" data-en="Disconnected">未连接</span></div>
</header>

<div id="ask" class="hide">
  <div class="t" id="askTitle" data-en="Confirmation needed">需要确认</div>
  <div class="d" id="askDetail"></div>
  <div class="row">
    <button id="btnAllow" class="primary" type="button" data-en="Allow">允许</button>
    <button id="btnDeny" class="no" type="button" data-en="Deny">拒绝</button>
  </div>
</div>

<div id="pair">
  <div class="paircard">
    <img class="brand" src="__REMOTE_LOGO__" alt="" aria-hidden="true">
    <h2 data-en="Pair device">配对连接</h2>
    <p class="help" data-en="Open and start Remote Console on your PC, then scan the QR code with your phone; you can also enter the 6-digit pairing code.">在电脑上打开「远程指挥台」并启动，用手机扫码即配对；也可手输 6 位配对码。</p>
    <input id="code" inputmode="numeric" maxlength="6" placeholder="000000" autocomplete="off">
    <div class="pairrow"><button id="btnPair" class="primary" type="button" data-en="Pair">配对</button><span class="help" id="pairTip"></span></div>
  </div>
</div>

<div id="main" class="hide">
  <aside id="deskSide">
    <div class="ds-head"><b data-en="Chats">会话列表</b><button id="btnDeskNew" type="button" data-en="New chat">新会话</button></div>
    <div id="deskConvs"></div>
  </aside>
  <div class="tabs">
    <div class="tab on" id="tabLive" data-en="Live">实时</div>
    <div class="tab" id="tabConvs" data-en="Chats">会话</div>
    <div class="tab" id="tabPlans" data-en="Plans">计划</div>
  </div>
  <div id="log"></div>
  <div id="convs" class="hide"></div>
  <div id="lines" class="hide"></div>
  <div id="plans" class="hide"></div>
</div>

<div id="bar" class="hide">
  <div class="composerbox">
    <textarea id="txt" rows="1" placeholder="让它干点什么…（Ctrl+Enter 发送）" data-en="Tell it what to do… (Ctrl+Enter to send)"></textarea>
    <div class="composerbar">
      <select id="targetSel" aria-label="发送到会话" title="发送到会话"></select>
      <select id="sendMode" class="hide" aria-label="发送方式" title="发送方式">
        <option value="inject_now" data-en="Interject">插话</option>
        <option value="queue" data-en="Queue">排队</option>
      </select>
      <button id="btnSend" class="primary" type="button" data-en="Send">发送</button>
      <button id="btnStop" class="ghost" type="button" data-en="Stop">停止</button>
    </div>
  </div>
</div>
<div id="stopTip"></div>

<script>
var LANG = "__REMOTE_LANG__";
if(LANG !== "en") LANG = "zh";
var EN = {
  "复制":"Copy","已复制":"Copied","工具调用":"Tool call","（":" (","）":")",
  "需要配对":"Pairing required","请填配对码":"Enter the pairing code","配对中…":"Pairing…","配对失败":"Pairing failed",
  "连不上电脑":"Cannot reach the PC","运行中":"Running","空闲":"Idle","待办 ":"pending ","需要确认：":"Confirm: ",
  "正在停止…":"Stopping…","已停止":"Stopped","当前没有正在跑的任务":"No task is running",
  "定时计划":"Scheduled plans","加载中…":"Loading…","还没有定时计划。在电脑上执行 /sched add 登记一条。":"No scheduled plans yet. Run /sched add on the PC to create one.",
  "  · 下次 ":" · next ","  · 上次 ":" · last ","  · 已跑 ":" · runs "," 次":"×","暂停":"Pause","启用":"Enable","加载失败":"Load failed",
  "已配对设备":"Paired devices","没有登记的设备（本次配对会自动登记）":"No devices registered (this pairing will register automatically)",
  "最近使用 ":"Last used ","  · 到期 ":" · expires ","下线":"Revoke","还没有会话":"No chats yet",
  "← 返回会话列表":"← Back to chats","[工具] ":"[tool] ",
  "当前会话（跟随电脑）":"Current chat (follow PC)","已发送到：":"Sent to: ",
  "发送到会话":"Send to chat","切换会话失败：":"Switch chat failed：",
  "插话":"Interject","排队":"Queue","发送方式":"Send mode"
};
function tr(s){ if(LANG !== "en") return s; return Object.prototype.hasOwnProperty.call(EN, s) ? EN[s] : s; }
function applyLang(){
  if(LANG !== "en") return;
  document.title = "WIN7 Harness Console";
  var nodes = document.querySelectorAll("[data-en]");
  for(var i=0;i<nodes.length;i++){
    var el = nodes[i], v = el.getAttribute("data-en");
    if(el.tagName === "TEXTAREA" || el.tagName === "INPUT") el.placeholder = v; else el.textContent = v;
  }
  var sm = $("sendMode");
  if(sm){ sm.title = tr("发送方式"); sm.setAttribute("aria-label", tr("发送方式")); }
}
var tok = localStorage.getItem("harness_token") || "";
applyLang();
var last = parseInt(localStorage.getItem("harness_seq") || "0", 10) || 0;
var epoch = localStorage.getItem("harness_epoch") || "";
var liveAt = true, curConv = "", convTotal = 0, askId = "";
var livePolling = false, askPolling = false, liveContentEl = null, tipTimer = null;
var targetSid = "";
try { targetSid = localStorage.getItem("harness_target") || ""; } catch(e) {}
var convCache = [], convSig = "";
function $(id){return document.getElementById(id)}
function convTitle(id){
  for(var i=0;i<convCache.length;i++){ if(convCache[i].id === id) return convCache[i].title || tr("新会话"); }
  return id;
}
function syncTargetSelect(){
  var sel = $("targetSel"); if(!sel) return;
  if(targetSid && convCache.length && !convCache.some(function(c){return c.id === targetSid})){
    targetSid = "";
    try { localStorage.removeItem("harness_target"); } catch(e) {}
  }
  sel.value = targetSid;
  sel.title = tr("发送到会话") + (targetSid ? "：" + convTitle(targetSid) : "");
}
function renderTargetOptions(list){
  convCache = list || [];
  var sel = $("targetSel"); if(!sel) return;
  var sig = convCache.map(function(c){ return c.id + ":" + c.title + ":" + c.msgs }).join("|");
  if(sig !== convSig){
    convSig = sig;
    sel.innerHTML = "";
    var o0 = document.createElement("option");
    o0.value = ""; o0.textContent = tr("当前会话（跟随电脑）");
    sel.appendChild(o0);
    convCache.forEach(function(c){
      var o = document.createElement("option");
      o.value = c.id; o.textContent = (c.title || tr("新会话")) + "（" + c.msgs + "）";
      sel.appendChild(o);
    });
  }
  syncTargetSelect();
}
function setTarget(id){
  targetSid = id || "";
  try { if(targetSid) localStorage.setItem("harness_target", targetSid); else localStorage.removeItem("harness_target"); } catch(e) {}
  syncTargetSelect();
}
function syncSendMode(busy){
  var sel = $("sendMode"); if(!sel) return;
  sel.className = busy ? "" : "hide";
}
$("targetSel").onchange = function(){ setTarget(this.value); };
function setDot(on){$("dot").className = "dot" + (on?"":" off")}
function tip(text, ms){
  var el = $("stopTip"); if(!el) return;
  if(tipTimer){ clearTimeout(tipTimer); tipTimer = null }
  el.textContent = text || "";
  if(text) tipTimer = setTimeout(function(){ el.textContent = ""; tipTimer = null }, ms || 3000);
}
function renderMD(el, text){
  var re = new RegExp("\\x60\\x60\\x60([a-zA-Z0-9_-]*)\\n([\\s\\S]*?)\\x60\\x60\\x60", "g");
  var parts = String(text||"").split(re);
  for(var i=0;i<parts.length;i++){
    if(i%3===0){
      if(parts[i]){
        var p=document.createElement("div"); p.textContent=parts[i]; el.appendChild(p);
      }
    }else if(i%3===2){
      var pre=document.createElement("pre"), code=document.createElement("code");
      code.textContent=parts[i]; pre.appendChild(code);
      var cp=document.createElement("button"); cp.type="button"; cp.className="cp"; cp.textContent=tr("复制");
      cp.onclick=(function(txt,b){return function(){
        if(navigator.clipboard) navigator.clipboard.writeText(txt).then(function(){b.textContent=tr("已复制");setTimeout(function(){b.textContent=tr("复制")},1500)});
      }})(parts[i],cp);
      pre.appendChild(cp); el.appendChild(pre);
    }
  }
}
function renderMsgContent(el, text){
  el.innerHTML = "";
  if(String(text||"").indexOf("\x60\x60\x60")>=0){ renderMD(el, text); }
  else{ var d=document.createElement("div"); d.textContent=text||""; el.appendChild(d); }
}
function scrollLog(){
  var log=$("log");
  if(liveAt){ log.scrollTop = log.scrollHeight; window.scrollTo(0, document.body.scrollHeight); }
  while(log.childNodes.length > 300) log.removeChild(log.firstChild);
}
function add(text, cls, box){
  box = box || $("log");
  var d = document.createElement("div");
  d.className = "msg" + (cls?" "+cls:"");
  if(cls==="tool"){
    var det=document.createElement("details"), sum=document.createElement("summary"), pre=document.createElement("div");
    var first=(String(text||"").split("\n")[0]||tr("工具调用")).slice(0,80);
    sum.textContent=first; pre.textContent=text;
    det.appendChild(sum); det.appendChild(pre); d.appendChild(det);
  }else{
    renderMsgContent(d, text);
  }
  box.appendChild(d);
  if(box===$("log")) scrollLog();
  return d;
}
function addLiveEvent(e){
  var kind=e.kind||"", text=e.text||"";
  if(kind==="reasoning") return;
  if(kind==="turn"){ liveContentEl = null; return; }
  if(kind==="content"){
    if(!liveContentEl || liveContentEl.parentNode!==$("log")){
      liveContentEl = document.createElement("div");
      liveContentEl.className = "msg";
      $("log").appendChild(liveContentEl);
    }
    liveContentEl.dataset.raw = (liveContentEl.dataset.raw||"") + text;
    renderMsgContent(liveContentEl, liveContentEl.dataset.raw);
    scrollLog();
    return;
  }
  liveContentEl = null;
  var cls = (kind==="err"||kind==="error") ? "err" : (kind==="tool" ? "tool" : ((kind==="notice"||kind==="ask"||kind==="status") ? "sys" : ""));
  add(text, cls);
}
function loadDeskConvs(){
  if(!$("deskConvs")||!tok) return;
  get("/api/convs").then(function(j){
    var list=j.convs||[], box=$("deskConvs"); box.innerHTML="";
    renderTargetOptions(list);
    list.forEach(function(c){
      var d=document.createElement("div");
      d.className="conv"+(curConv===c.id?" on":"");
      var t=document.createElement("div"); t.className="t"; t.textContent=c.title+tr("（")+c.msgs+tr("）");
      var p=document.createElement("div"); p.className="p"; p.textContent=c.preview||"";
      d.appendChild(t); d.appendChild(p);
      d.onclick=function(){
        api("/api/session/switch",{id:c.id}).then(function(r){
          if(r.error){ add(r.error,"err"); return; }
          curConv=c.id; loadDeskConvs(); openConv(c.id);
        });
      };
      box.appendChild(d);
    });
  });
}
$("btnDeskNew").onclick=function(){
  api("/api/session/new",{}).then(function(r){
    if(r.error){ add(r.error,"err"); return; }
    curConv=""; $("log").innerHTML=""; liveContentEl=null; loadDeskConvs(); setTab("Live");
  });
};
$("txt").addEventListener("keydown",function(e){
  if((e.ctrlKey||e.metaKey)&&e.key==="Enter"){ e.preventDefault(); $("btnSend").click(); }
});
function api(path, body, method){
  return fetch(path, {
    method: method || "POST",
    headers: {"Content-Type":"application/json","Authorization":"Bearer "+tok},
    body: body===null?null:JSON.stringify(body||{})
  }).then(function(r){
    return r.json().catch(function(){return {}}).then(function(j){
      j.__status = r.status;
      if(r.status === 401 && path !== "/api/pair" && tok) needPair();
      return j;
    });
  });
}
function get(path){
  return fetch(path, {headers:{"Authorization":"Bearer "+tok}})
    .then(function(r){ return r.json().catch(function(){return {}}).then(function(j){
      j.__status=r.status;
      if(r.status === 401 && tok) needPair();
      return j;
    }); });
}
function showMain(){
  $("pair").className = "hide";
  $("main").className = "";
  $("bar").className = "";
}
function needPair(){
  localStorage.removeItem("harness_token");
  tok = "";
  livePolling = false; askPolling = false; liveContentEl = null;
  $("pair").className = "";
  $("main").className = "hide";
  $("bar").className = "hide";
  $("ask").className = "hide";
  setDot(false);
  $("st").textContent = tr("需要配对");
}

/* ---------- 配对 ---------- */
function doPair(code){
  if(!code){$("pairTip").textContent = tr("请填配对码"); return}
  $("pairTip").textContent = tr("配对中…");
  api("/api/pair", {code: code}).then(function(j){
    if(j.token){
      tok = j.token;
      localStorage.setItem("harness_token", tok);
      $("pairTip").textContent = "";
      location.hash = "";
      showMain();
      startLoops();
    } else {
      $("pairTip").textContent = j.error || tr("配对失败");
    }
  }).catch(function(){ $("pairTip").textContent = tr("连不上电脑"); });
}
$("btnPair").onclick = function(){ doPair($("code").value.trim()) };

/* ---------- 发送指令 ---------- */
function sendText(){
  var box = $("txt"), text = String(box.value || "").trim();
  if(!text || !tok) return;
  var btn = $("btnSend"); if(btn) btn.disabled = true;
  var payload = {text: text};
  if(targetSid) payload.session_id = targetSid;
  var modeSel = $("sendMode");
  if(modeSel) payload.mode = modeSel.value;
  api("/api/send", payload).then(function(j){
    if(btn) btn.disabled = false;
    if(j.error){ tip(j.error, 4000); return }
    box.value = "";
    liveContentEl = null;
    add(text, "me");
    if(targetSid) tip(tr("已发送到：") + convTitle(targetSid), 2500);
  }).catch(function(){
    if(btn) btn.disabled = false;
    tip(tr("连不上电脑"), 4000);
  });
}
$("btnSend").onclick = sendText;

/* ---------- 实时事件流 ---------- */
function pollLive(){
  if(!tok){ livePolling = false; return; }
  livePolling = true;
  fetch("/api/poll?after="+last+"&wait=20", {headers:{"Authorization":"Bearer "+tok}})
    .then(function(r){
      if(r.status === 401){ needPair(); throw new Error("401") }
      return r.json().catch(function(){return {}}).then(function(j){ j.__status = r.status; return j; });
    })
    .then(function(j){
      if(!tok) return;
      if(j && j.__status === 429){ setDot(false); setTimeout(pollLive, 2000); return; }
      if(j && j.max_seq !== undefined && last > j.max_seq){
        // 电脑端重启/重启指挥台后事件序号从头开始：清掉旧游标，从头接收。
        last = 0; localStorage.setItem("harness_seq", 0);
        pollLive();
        return;
      }
      if(j && j.epoch && j.epoch !== epoch){
        epoch = j.epoch; localStorage.setItem("harness_epoch", epoch);
        if(last !== 0){ last = 0; localStorage.setItem("harness_seq", 0); pollLive(); return; }
      }
      setDot(true);
      (j.events||[]).forEach(function(e){
        last = Math.max(last, e.seq);
        localStorage.setItem("harness_seq", last);
        addLiveEvent(e);
      });
      if(j.status){
        var s = j.status;
        syncSendMode(!!s.busy);
        $("st").textContent = (s.busy?tr("运行中"):tr("空闲")) + " · " + (s.model||"-") + " · " + tr("待办 ") + s.pending + (s.note?(" · "+s.note):"");
      }
      pollLive();
    })
    .catch(function(){ setDot(false); setTimeout(pollLive, 3000) });
}

/* ---------- 审批 ---------- */
function pollAsk(){
  if(!tok){ askPolling = false; return; }
  askPolling = true;
  get("/api/approvals?wait=20").then(function(j){
    if(!tok) return;
    if(j.__status === 401){ needPair(); return }
    var list = j.approvals || [];
    if(list.length > 0){
      var a = list[0];
      askId = a.id;
      $("askTitle").textContent = tr("需要确认：") + a.title;
      $("askDetail").textContent = a.detail || "";
      $("ask").className = "";
    } else if(askId){
      askId = "";
      $("ask").className = "hide";
    }
    pollAsk();
  }).catch(function(){ setTimeout(pollAsk, 4000) });
}
function answer(allow){
  if(!askId) return;
  var id = askId; askId = "";
  $("ask").className = "hide";
  api("/api/approve", {id: id, allow: allow}).then(function(j){
    if(j.error) tip(j.error, 4000);
  }).catch(function(){ tip("连不上电脑", 4000) });
}
$("btnAllow").onclick = function(){ answer(true) };
$("btnDeny").onclick = function(){ answer(false) };

/* ---------- 会话列表与输出 ---------- */
function setTab(name){
  ["Live","Convs","Plans"].forEach(function(k){
    $("tab"+k).className = "tab" + (k===name ? " on" : "");
  });
  $("log").className = (name==="Live") ? "" : "hide";
  $("convs").className = "hide";
  $("lines").className = "hide";
  $("plans").className = "hide";
}
$("tabLive").onclick = function(){ liveAt = true; curConv = ""; setTarget(""); setTab("Live") };
$("tabConvs").onclick = function(){ liveAt = false; curConv = ""; setTab("Convs"); loadConvs() };
$("tabPlans").onclick = function(){ liveAt = false; curConv = ""; setTab("Plans"); loadPlans() };

/* ---------- 停止：手机上直接掐掉正在跑的任务 ---------- */
$("btnStop").onclick = function(){
  $("stopTip").textContent = tr("正在停止…");
  api("/api/stop", {}).then(function(j){
    if(j.__status === 401){ needPair(); return }
    tip(j.note || (j.stopped ? tr("已停止") : tr("当前没有正在跑的任务")), 4000);
  }).catch(function(){ tip("连不上电脑", 4000) });
};

/* ---------- 计划 tab：定时任务开关 + 设备管理 ---------- */
function loadPlans(){
  $("plans").className = "";
  $("plans").innerHTML = '<div class="sec">'+tr("定时计划")+'</div><div class="card"><div class="p">'+tr("加载中…")+'</div></div>';
  get("/api/plans").then(function(j){
    var html = '<div class="sec">'+tr("定时计划")+'</div>';
    var list = j.plans || [];
    if(!list.length){
      html += '<div class="card"><div class="p">'+tr("还没有定时计划。在电脑上执行 /sched add 登记一条。")+'</div></div>';
    }
    $("plans").innerHTML = html;
    list.forEach(function(pl){
      var d = document.createElement("div");
      d.className = "card";
      var t = document.createElement("div");
      t.className = "t"; t.textContent = (pl.on?"● ":"○ ") + pl.name;
      var p = document.createElement("div");
      p.className = "p";
      p.textContent = pl.spec + (pl.next?(tr("  · 下次 ") + pl.next):"") + (pl.last?(tr("  · 上次 ") + pl.last):"") + tr("  · 已跑 ") + pl.runs + tr(" 次");
      var r = document.createElement("div");
      r.className = "r";
      var b = document.createElement("button");
      b.className = pl.on ? "ghost" : "";
      b.textContent = pl.on ? tr("暂停") : tr("启用");
      b.onclick = function(){ switchPlan(pl.id, !pl.on) };
      r.appendChild(b);
      d.appendChild(t); d.appendChild(p); d.appendChild(r);
      $("plans").appendChild(d);
    });
    loadDevices();
  }).catch(function(){
    $("plans").innerHTML = '<div class="sec">'+tr("定时计划")+'</div><div class="card"><div class="p">'+tr("加载失败")+'</div></div>';
  });
}
function switchPlan(id, on){
  api("/api/plan", {id: id, on: on}).then(function(j){
    if(j.note) tip(j.note, j.ok ? 3000 : 4000);
    loadPlans();
  }).catch(function(){ tip("连不上电脑", 4000) });
}
function loadDevices(){
  get("/api/devices").then(function(j){
    var sec = document.createElement("div");
    sec.className = "sec"; sec.textContent = tr("已配对设备");
    $("plans").appendChild(sec);
    var list = j.devices || [];
    if(!list.length){
      var d0 = document.createElement("div");
      d0.className = "card";
      d0.innerHTML = '<div class="p">'+tr("没有登记的设备（本次配对会自动登记）")+'</div>';
      $("plans").appendChild(d0);
      return
    }
    list.forEach(function(dv){
      var d = document.createElement("div");
      d.className = "card";
      var t = document.createElement("div");
      t.className = "t"; t.textContent = dv.name;
      var p = document.createElement("div");
      p.className = "p";
      p.textContent = tr("最近使用 ") + dv.seen + tr("  · 到期 ") + dv.expires;
      var r = document.createElement("div");
      r.className = "r";
      var b = document.createElement("button");
      b.className = "no"; b.textContent = tr("下线");
      b.onclick = function(){
        if(!confirm(LANG==="en" ? ("Take " + dv.name + " offline? It will need to rescan the QR code.") : ("让 " + dv.name + " 下线？它需要重新扫码才能用。"))) return;
        api("/api/revoke", {key: dv.id}).then(function(x){
          if(x.note) tip(x.note, x.ok ? 3000 : 4000);
          loadPlans();
        }).catch(function(){ tip("连不上电脑", 4000) });
      };
      r.appendChild(b);
      d.appendChild(t); d.appendChild(p); d.appendChild(r);
      $("plans").appendChild(d);
    });
  });
}
function loadConvs(){
  $("convs").className = ""; $("lines").className = "hide";
  $("convs").innerHTML = '<div class="conv"><div class="p">'+tr("加载中…")+'</div></div>';
  get("/api/convs").then(function(j){
    $("convs").innerHTML = "";
    var list = j.convs || [];
    renderTargetOptions(list);
    if(!list.length){ $("convs").innerHTML = '<div class="conv"><div class="p">'+tr("还没有会话")+'</div></div>'; return }
    list.forEach(function(c){
      var d = document.createElement("div");
      d.className = "conv";
      var t = document.createElement("div");
      t.className = "t"; t.textContent = c.title + tr("（") + c.msgs + tr("）");
      var p = document.createElement("div");
      p.className = "p"; p.textContent = (c.preview || "") + "  " + (c.at || "").replace("T"," ").slice(0,16);
      d.appendChild(t); d.appendChild(p);
      d.onclick = function(){ openConv(c.id) };
      $("convs").appendChild(d);
    });
  }).catch(function(){ $("convs").innerHTML = '<div class="conv"><div class="p">'+tr("加载失败")+'</div></div>' });
}
function convBackLink(){
  $("lines").innerHTML = '<div class="small" style="padding:4px 0"><a href="#" id="backConvs" style="color:#8ab4ff">'+tr("← 返回会话列表")+'</a></div>';
  $("backConvs").onclick = function(e){ e.preventDefault(); curConv = ""; loadConvs(); };
}
function openConv(id){
  curConv = id; convTotal = 0; liveContentEl = null;
  setTarget(id);
  $("convs").className = "hide"; $("log").className = "hide"; $("plans").className = "hide";
  $("lines").className = ""; $("lines").innerHTML = "";
  convBackLink();
  fetchConv();
}
function fetchConv(){
  if(!curConv) return;
  var id = curConv;
  get("/api/conv?id="+encodeURIComponent(id)+"&from="+convTotal).then(function(j){
    if(j.__status !== 200 || id !== curConv){ return }
    if(j.total < convTotal){ // 会话被截断/重置：清空重来
      convTotal = 0;
      $("lines").innerHTML = "";
      convBackLink();
      fetchConv();
      return;
    }
    var lines = j.lines || [];
    convTotal = j.total;
    lines.forEach(function(l){
      var cls = l.role === "user" ? "me" : (l.err ? "err" : (l.tool ? "tool" : ""));
      add(l.tool ? (tr("[工具] ") + l.tool) : l.text, cls, $("lines"));
    });
    if(lines.length && $("lines").className === "") window.scrollTo(0, document.body.scrollHeight);
  }).catch(function(){});
}
function startLoops(){
  if(!livePolling) pollLive();
  if(!askPolling) pollAsk();
  loadDeskConvs();
}
setInterval(function(){ if(curConv) fetchConv() }, 2500);
setInterval(function(){ if(!curConv && $("convs").className === "") loadConvs(); loadDeskConvs(); }, 10000);

/* 扫码进来时 hash 里带配对码：自动配对，省掉手输 */
(function(){
  var m = /#p=(\d{6})/.exec(location.hash || "");
  if(m && !tok){ $("code").value = m[1]; doPair(m[1]); return }
  if(tok){ showMain(); startLoops(); }
})();
</script>
</body>
</html>
`
