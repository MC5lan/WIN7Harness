'use strict';

// data-onclick / data-onchange 等属性替代内联 on*：事件委托在 document 上，
// 静态与动态渲染的按钮/表单都覆盖，不受 innerHTML 插入时机影响。
function splitInlineArgs(s){
  const out=[]; let cur=''; let quote='';
  for(let i=0;i<s.length;i++){
    const c=s[i];
    if(quote){
      cur+=c;
      if(c===quote && s[i-1]!=='\\') quote='';
    }else if(c==="'"||c==='"'){
      quote=c; cur+=c;
    }else if(c===','){
      out.push(cur); cur='';
    }else{
      cur+=c;
    }
  }
  if(cur.trim()!=='') out.push(cur);
  return out;
}
function parseInlineArg(t, el, event){
  t=String(t||'').trim();
  if(t==='true') return true;
  if(t==='false') return false;
  if(/^-?\d+(\.\d+)?$/.test(t)) return Number(t);
  if(t==='this') return el;
  if(t==='this.value') return el.value;
  if(t.startsWith('this.dataset.')) return (el&&el.dataset)?(el.dataset[t.slice(13)]||''):'';
  if(t==='event') return event;
  if(t.length>=2 && (t[0]==="'"||t[0]==='"') && t[t.length-1]===t[0]){
    return t.slice(1,-1).replace(/\\'/g,"'").replace(/\\"/g,'"');
  }
  return t;
}
function runInlineCall(expr, el, event){
  const m=expr.match(/^([A-Za-z_$][\w$]*)\(([\s\S]*)\)$/);
  if(!m) return false;
  const fn=window[m[1]];
  if(typeof fn!=='function'){ console.error('missing action', m[1]); return false; }
  const args=m[2].trim()===''?[]:splitInlineArgs(m[2]).map(x=>parseInlineArg(x,el,event));
  const ret=fn.apply(el,args);
  if(ret && typeof ret.then==='function') ret.catch(err=>console.error('action error', m[1], err));
  return ret===false;
}
function runInlineStatements(code, el, event){
  let prevent=false;
  for(const part of code.split(';').map(x=>x.trim()).filter(Boolean)){
    if(runInlineCall(part, el, event)) prevent=true;
  }
  return prevent;
}
function runInline(el, attr, event){
  if(!el) return false;
  const code=el.getAttribute(attr);
  if(!code) return false;
  try{
    if(code.startsWith("if(event.key==='Enter')")){
      if(event.key!=='Enter') return false;
      event.preventDefault();
      const start=code.indexOf('{'), end=code.lastIndexOf('}');
      return runInlineStatements(code.slice(start+1,end).replace(/event\.preventDefault\(\);?/g,''), el, event);
    }
    return runInlineStatements(code, el, event);
  }catch(err){ console.error('inline handler error', attr, err); return false; }
}
for(const [attr, ev] of [['data-onclick','click'],['data-ondblclick','dblclick'],['data-oninput','input'],['data-onchange','change'],['data-onkeydown','keydown']]){
  document.addEventListener(ev, e => {
    const el = e.target && e.target.closest ? e.target.closest('['+attr+']') : null;
    if(el && runInline(el, attr, e)) e.preventDefault();
  });
}
document.addEventListener('mouseover', e => {
  const el = e.target && e.target.closest ? e.target.closest('[data-onmouseenter]') : null;
  if(el && !el.contains(e.relatedTarget) && runInline(el, 'data-onmouseenter', e)) e.preventDefault();
});

const $=id=>document.getElementById(id);
const uiPrefs=Object.assign(Object.create(null),window.__w7hPrefs||{});
let uiPrefWrites=Promise.resolve();
function lsGet(k){
  if(Object.prototype.hasOwnProperty.call(uiPrefs,k))return uiPrefs[k];
  try{return localStorage.getItem(k)||''}catch(e){return ''}
}
function lsSet(k,v){
  v=String(v);uiPrefs[k]=v;
  try{if(v)localStorage.setItem(k,v);else localStorage.removeItem(k)}catch(e){}
  if(typeof window.saveUIPref==='function'){
    uiPrefWrites=uiPrefWrites.then(()=>window.saveUIPref(k,v)).catch(e=>console.warn('saveUIPref',e));
  }
}
// 前端串行化配置写入：自动保存、浏览器配置、端点增删都走同一条队列，避免并发写 config.json。
function queueSave(fn){
  const p=saveQueue.then(fn,fn);
  saveQueue=p.catch(()=>{});
  return p;
}
window.onerror=(m,s,l,c,e)=>{try{window.uiError(String(m)+' @'+l+':'+c)}catch(_){}};
const chat=$('chat'), input=$('input'), sendBtn=$('send'), stopBtn=$('stop');
let appState={}, appSettings={}, busy=false, assistantEl=null, currentTool={}, historyLimit=120, historyLoadingOlder=false, toolOpenState={}, currentView='chat', settingsTab='model', mcpCatalog=[], sessionManagerQuery='', autoScroll=true, updateInfo=null, settingsDirty=false, settingsBaseline=null, settingsChanged=[], sideOpen=false, elapsedTimer=null, elapsedStart=0, attachments=[], attachSessionID='';
// 流式插话：activeTurnId 是当前渲染的 turn（服务端下发），旧 turn 的迟到帧按它丢弃；
// steerMode 是生成中发送消息的方式（inject=直接插话并重算 / queue=排入下一轮）。
let activeTurnId='', steerMode=lsGet('win7h.steer.mode')==='queue'?'queue':'inject', steerPending=false;
let lastToolCard=null, lastImageToolCard=null, imgPreviewCurrentPath='', imgPreviewSeq=0;
let filePreviewOpen=false, filePreviewSeq=0, filePreviewData=null, filePreviewRawMode=false;
let steerQueueItems=[], steerQueuePaused=false;
let settingsAutoTimer=null, settingsAutoInFlight=false, settingsAutoQueued=false, settingsAutoPromise=null, settingsAutoError='';
let browserAutoTimer=null, browserAutoInFlight=false, browserAutoQueued=false, browserAutoPending=false, browserAutoPendingPayload=null, browserBaseline=null;
let saveQueue=Promise.resolve();
let genStartAt=0, firstTokenAt=0, genChars=0, genTok=0, runtimeMenuOpen=false;
let dragSessionId='', dragSessionGroup='', sessionDragMovedAt=0;
let heroCache=null, heroCacheAt=0, heroLoading=false;
// 热力图收起状态以内存为准，lsSet 只尽力持久化。
// 默认收起：只有显式存过 '0'（展开）才展示全年网格，避免空态一次性渲染 52×7 个节点。
let heroActCollapsed=lsGet('win7h.hero.act.collapsed')!=='0';
let sideCollapsed=lsGet('win7h.side.collapsed')==='1';
if(sideCollapsed)document.body.classList.add('side-collapsed');
let drawerCollapsed=lsGet('win7h.drawer.collapsed')==='1';
if(drawerCollapsed)document.body.classList.add('drawer-collapsed');
let railExpanded=lsGet('win7h.rail.expanded')==='1';
if(railExpanded)document.body.classList.add('rail-expanded');
// localStorage 异常时：折叠状态以内存对象为准，lsSet 只是尽力持久化。
let collapsedGroups=groupCollapsedMap();
let pwdMode='unlock', pwdAfterSave=false, pwdVisible=false, paletteOpen=false, paletteItems=[], paletteIndex=0;
let groupID='', defaultGroup=lsGet('win7h.default.group'), contextCache=null, assistSeq=0, assistMode='', assistItems=[], assistIndex=0, assistStart=0, mentions=[];
let noticeData=null, noticePopOpen=false;
let kbDocs=[], kbResults=null, kbQuery='';
let kbvDocs=[], kbvResults=null, kbvQuery='';
let assistantCache={skills:[],agents:[],mcp:[]};
let taskTimer=null, taskPanelOpen=false, taskData=null, taskPollCounter=0, lastSessionsSig='';
let researchReports=[], currentResearchID='', researchPoll=null;
let confirmResolve=null, currentRunID='', currentRunRaw='', runShowRaw=false;
let usageMode='session', usageCurrency=lsGet('win7h.usage.currency')||'usd', usageRange='30d', usageCoverage='all', usageHeatMetric='tokens', usageDay='', usageGroup='', usagePick=null, usageQuery='', usageSort='recent', usageOverviewCache=null;
const sessionsEl=$('sessions'), sessionMenu=$('sessionMenu'), sessionSearch=$('sessionSearch');
const TOOL_SETTINGS={
  perm:{title:'权限与执行',content:'permContent',extra:['autoContent'],sub:'审批模式、沙箱、权限规则、执行策略与工具钩子',save:true,render:()=>{ensureToolSection('permContent').innerHTML=settingsPermHTML();ensureToolSection('autoContent').innerHTML=settingsAutoHTML()}},
  browser:{title:'浏览器',content:'browserContent',sub:'内网浏览器配置、登录态与抓取',render:()=>renderBrowser()},
  remote:{title:'远程指挥台',content:'remoteContent',sub:'手机配对、监听范围与远程审批',render:()=>renderRemote()},
  workspace:{title:'工作区',content:'workspaceContent',sub:'当前工作目录、顶层文件、修改快照与工作区分组',render:()=>renderWorkspace()},
  knowledge:{title:'资料库与研究',content:'knowledgeContent',extra:['researchContent'],sub:'本机资料库文档与后台研究报告',render:()=>{renderKnowledge();renderResearch()}},
  sessions:{title:'会话与比较',content:'sessionManagerContent',extra:['compareContent'],sub:'已归档会话管理与两个会话的并列比较',render:()=>{renderSessionManager();renderCompare()}},
  extensions:{title:'扩展与插件',content:'extensionsContent',sub:'技能、子代理、MCP 连接与插件；与图标轨共用同一页面',render:()=>renderExtensions()},
  usage:{title:'预算与单价',content:'budgetContent',sub:'花费上限、单价与子代理超时',save:true,render:()=>{ensureToolSection('budgetContent').innerHTML=settingsBudgetHTML()}},
  network:{title:'网络与通知',content:'networkContent',extra:['noticesContent'],sub:'代理、证书与通知',save:true,render:()=>{ensureToolSection('networkContent').innerHTML=settingsNetworkHTML();renderNotices()}},
  diagnostics:{title:'诊断与关于',content:'diagnosticsContent',extra:['toolsContent'],sub:'离线自检、版本与配置文件',render:()=>{ensureToolSection('toolsContent').innerHTML=settingsToolsHTML();renderDiagnosticIntro()}},
  memory:{title:'跨会话记忆',content:'memoryContent',sub:'用户级记忆（跨工作区共享）与当前项目记忆管理',render:()=>renderMemory()}
};
// 旧入口名 → 合并后的页面；openSettingsTab / showView 仍接受旧名字。
const SETTINGS_ALIASES={auto:'perm',research:'knowledge',compare:'sessions',budget:'usage',notices:'network',tools:'diagnostics'};
const SETTINGS_TITLES={model:'模型与端点',prefs:'模式与偏好',look:'外观与交互'};
const SETTINGS_SUBS={
  model:'多个端点、API Key 与模型接入',
  prefs:'温度、思考强度、全局指令与运行模式预设',
  look:'主题、字号与交互偏好'
};
// 主题注册表：主力双主题（Studio Light / Studio Dark）；后续新增主题只需追加条目。
const THEME_CATALOG=[
  {id:'light',name:'浅色 · Studio Light',desc:'极净中性灰与暖橙强调，明朗通透',primary:true,swatch:['#FFFFFF','#F4F5F7','#D97757']},
  {id:'dark',name:'深色 · Studio Dark',desc:'纯粹石墨炭黑与暖橙强调，低噪护眼',primary:true,swatch:['#121316','#0D0E11','#E08A6B']},
  {id:'hc',name:'高对比',desc:'纯黑底与高对比描边，兼容保留',primary:false,swatch:['#000000','#0A0A0A','#FF9E7A']}
];
const THEME_NAMES={light:'浅色 · Studio Light',dark:'深色 · Studio Dark',hc:'高对比'};
let extSubTab='market', autoSubTab='sched';
// 图标全部走 SVG 精灵：Win7 SP1 没有彩色 emoji 字体，Unicode 符号也会缺字。
function ico(name,cls){return '<svg class="ico'+(cls?' '+cls:'')+'" aria-hidden="true"><use href="#'+name+'"/></svg>'}
function toolIcon(name){
  const n=String(name||'');
  if(/read_file|list_dir|read_artifact|datatable|word_doc/.test(n))return 'i-file';
  if(/write_file|edit_file|apply_patch|delete_path/.test(n))return 'i-edit';
  if(/run_command/.test(n))return 'i-terminal';
  if(/run_tests|diagnostics|quality/.test(n))return 'i-flask';
  if(/grep|glob|code_search|calls|repo_map|history_search/.test(n))return 'i-search';
  if(/web_fetch|web_search/.test(n))return 'i-globe';
  if(/read_image|ocr|visio_draw/.test(n))return 'i-image';
  if(/skill|memory/.test(n))return 'i-spark';
  if(/task|spawn/.test(n))return 'i-bot';
  return 'i-tool'
}
function isToolTab(tab){return !!TOOL_SETTINGS[SETTINGS_ALIASES[tab]||tab]}
function appendText(el,text){if(text)el.appendChild(document.createTextNode(text))}
// 统一空态 / 错误态 / 加载态卡片；hint 自动转义，action 传已构造的 HTML。
function stateBlock(kind,title,hint,action){
  const cls=kind==='error'?'is-error':kind==='empty'?'is-empty':'is-loading';
  const body=String(hint||'').trim()?`<p class="help">${esc(hint)}</p>`:'';
  return `<div class="settings-card state-block ${cls}"><h2>${esc(title)}</h2>${body}${action||''}</div>`;
}
function scroll(){if(autoScroll)chat.scrollTop=chat.scrollHeight;syncScrollBottomBtn()}
function syncScrollBottomBtn(){
  const b=$('scrollBottomBtn');if(!b)return;
  if(chat.hidden){b.hidden=true;return}
  const dist=chat.scrollHeight-chat.scrollTop-chat.clientHeight;
  b.hidden=dist<=180;
}
function scrollChatToBottom(){autoScroll=true;chat.scrollTop=chat.scrollHeight;syncScrollBottomBtn()}
chat.addEventListener('scroll',()=>{autoScroll=chat.scrollTop+chat.clientHeight>=chat.scrollHeight-40;syncScrollBottomBtn()},{passive:true});
function setBusy(v){
  busy=v;
  // 生成中输入框保持可用：发送按钮在 busy 时变为「插话/排队」发送，由 steerMode 决定语义。
  sendBtn.hidden=false;sendBtn.disabled=false;
  stopBtn.hidden=!v;stopBtn.disabled=!v;input.disabled=false;
  input.placeholder=v
    ? (steerMode==='queue'?t('生成中 · Enter 排队，Alt+Enter 立即插话'):t('生成中 · Enter 插话并重算，Alt+Enter 排队'))
    : t(appState.ready?'有什么要我做的？直接说就行（@ 引用文件 · / 调指令 · Enter 发送）':'还没配置模型——先在设置里填好端点和 API Key，就能开始');
  const chip=$('runtimeChip');if(chip)chip.disabled=!!v;
  renderSteerMode();
  const pane=$('chatpane');if(pane)pane.classList.toggle('working',!!v);
  if(v){elapsedStart=Date.now();genStartAt=Date.now();firstTokenAt=0;genChars=0;genTok=0;renderBusyTelemetry();if(!elapsedTimer)elapsedTimer=setInterval(tickElapsed,1000);startTaskPolling()}
  else{if(elapsedTimer){clearInterval(elapsedTimer);elapsedStart=0;elapsedTimer=null}genStartAt=0;stopTaskPolling();refreshTaskBoard();focusComposer();if(browserAutoPending){browserAutoPending=false;setTimeout(()=>saveBrowserCfg(),120)}}
}
function renderSteerMode(){
  const btn=$('steerMode');if(!btn)return;
  btn.hidden=!busy;
  btn.classList.toggle('queue',steerMode==='queue');
  const lab=$('steerModeLabel');if(lab)lab.textContent=steerMode==='queue'?t('排队'):t('插话');
  if(busy){
    sendBtn.title=steerMode==='queue'?t('排入下一轮（Enter；Alt+Enter 临时插话）'):t('直接插话并重算（Enter；Alt+Enter 临时排队）');
    sendBtn.setAttribute('aria-label',steerMode==='queue'?t('排入下一轮'):t('直接插话'));
  }else{
    sendBtn.title=t('发送');sendBtn.setAttribute('aria-label',t('发送'));
  }
}
function toggleSteerMode(){
  steerMode=steerMode==='queue'?'inject':'queue';
  lsSet('win7h.steer.mode',steerMode);
  renderSteerMode();
  if(busy){input.placeholder=steerMode==='queue'?t('生成中 · Enter 排队，Alt+Enter 立即插话'):t('生成中 · Enter 插话并重算，Alt+Enter 排队')}
  input.focus();
}
function markSteerUser(el,label){if(!el||!el.root)return;el.root.classList.add('steer');const w=el.root.querySelector('.who');if(w)w.textContent=label||t('你 · 插话')}
function markInterrupted(el,label){if(!el||!el.root)return;el.root.classList.add('interrupted');const b=el.root.querySelector('.bubble');if(b&&!b.querySelector('.interrupted-label')){const lab=document.createElement('div');lab.className='interrupted-label';lab.textContent=label||t('已截断的草稿');b.insertBefore(lab,b.firstChild)}}
function steerDividerEl(label){
  const d=document.createElement('div');d.className='steer-divider';
  const s=document.createElement('span');s.textContent=label||t('插话 · 已打断上一条回复');
  d.appendChild(s);return d
}
function addSteerDivider(label){setEmpty(false);chat.appendChild(steerDividerEl(label));scroll()}
// 把仍停留在“运行中”的工具卡片静态收尾，避免插话/停止后卡片永远转圈。
function settlePendingTools(label){
  for(const id in currentTool){
    const card=currentTool[id];if(!card)continue;
    const st=card.querySelector('.tstatus');
    if(st&&st.classList.contains('run')){
      setToolStatus(card,'bad',label||t('已打断'));
    }
  }
}
// ── 排队消息条（Queue Tray）：纯静态局部更新，仅在队列事件 / applyState 时重建本条 ──
function updateSteerQueueStatus(){
  if(!steerQueuePaused||!steerQueueItems.length||busy)return;
  setStatus(t('已停止（队列中仍有 {n} 条待发消息，点击可发送或清空）',{n:steerQueueItems.length}));
}
function setSteerQueueState(items,paused){
  steerQueueItems=Array.isArray(items)?items:[];
  steerQueuePaused=!!paused&&steerQueueItems.length>0;
  renderSteerQueueBar();
}
function renderSteerQueueBar(){
  const bar=$('steerQueueBar');if(!bar)return;
  if(!steerQueueItems.length){
    bar.hidden=true;bar.textContent='';steerQueuePaused=false;return
  }
  bar.hidden=false;bar.textContent='';
  const head=document.createElement('span');head.className='sq-head';
  head.textContent=steerQueuePaused?t('已暂停 · 排队消息'):t('排队消息 {n} 条',{n:steerQueueItems.length});
  bar.appendChild(head);
  const list=document.createElement('div');list.className='sq-list';bar.appendChild(list);
  const shown=steerQueueItems.slice(0,3);
  for(const it of shown){
    const row=document.createElement('div');row.className='sq-item';
    const txt=document.createElement('span');txt.className='sq-text';txt.textContent=String(it.text||'');txt.title=String(it.text||'');
    const go=document.createElement('button');go.type='button';go.className='sq-btn sq-go';go.textContent=t('插话');go.title=t('立即插话（工具执行中会等当前工具完成）');
    go.onclick=()=>steerQueuePromoteItem(it.id);
    const del=document.createElement('button');del.type='button';del.className='sq-btn sq-del';del.textContent=t('删除');del.title=t('删除这条排队消息');
    del.onclick=()=>steerQueueRemoveItem(it.id);
    row.appendChild(txt);row.appendChild(go);row.appendChild(del);list.appendChild(row);
  }
  const foot=document.createElement('div');foot.className='sq-foot';
  if(steerQueueItems.length>3){
    const more=document.createElement('span');more.className='sq-more';more.textContent=t('还有 {n} 条…',{n:steerQueueItems.length-3});foot.appendChild(more);
  }
  if(steerQueuePaused){
    const resume=document.createElement('button');resume.type='button';resume.className='sq-btn sq-resume';resume.textContent=t('继续发送');resume.title=t('继续发送排队的消息');
    resume.onclick=()=>steerQueueResume();
    foot.appendChild(resume);
  }
  const clr=document.createElement('button');clr.type='button';clr.className='sq-btn sq-clear';clr.textContent=t('清空');clr.title=t('清空全部排队消息');
  clr.onclick=()=>steerQueueClearAll();
  foot.appendChild(clr);
  if(foot.childNodes.length)bar.appendChild(foot);
  updateSteerQueueStatus();
}
async function steerQueuePromoteItem(id){
  const sid=appState.session_id||'';
  try{
    const r=await window.steerQueuePromote(sid,id)||{};
    if(r.status==='soft_accepted'){
      setStatus(t('已收到插话，当前工具完成后立即转向'));
    }else if(r.status==='accepted'){
      setStatus(t('已插话，正在停止旧回复…'));
    }else if(r.status==='queued'){
      showToast(t('当前无法立即插话，仍留在队列中'));
    }else if(r.status==='sent_as_new'){
      resetAssistant();setBusy(true);setStatus(t('正在发送排队的插话…'));
    }else if(r.status==='session_busy'){
      showToast(t('会话正忙，请稍后重试'),true);
    }
  }catch(e){showToast(t('立即插话失败：')+e,true)}
}
async function steerQueueRemoveItem(id){
  try{
    const r=await window.steerQueueRemove(appState.session_id||'',id)||{};
    if(r.items)setSteerQueueState(r.items,r.paused);
  }catch(e){showToast(t('删除排队消息失败：')+e,true)}
}
async function steerQueueClearAll(){
  try{
    const r=await window.steerQueueClear(appState.session_id||'')||{};
    setSteerQueueState(r.items||[],r.paused);
  }catch(e){showToast(t('清空排队消息失败：')+e,true)}
}
async function steerQueueResume(){
  try{
    const r=await window.steerQueueDrain(appState.session_id||'')||{};
    if(r.items)setSteerQueueState(r.items,r.paused);
    if(r.status==='started'){resetAssistant();setBusy(true);setStatus(t('正在发送排队的插话…'))}
    else if(r.status==='pending'){setStatus(t('本轮结束后将自动发送排队消息'))}
    else setStatus(t('已停止'));
  }catch(e){showToast(t('继续发送失败：')+e,true)}
}
window.steerQueueChanged=data=>{
  if(!data)return;
  if(data.session_id&&appState.session_id&&data.session_id!==appState.session_id)return;
  setSteerQueueState(data.items||[],!!data.paused);
};
async function steerMsg(overrideMode){
  if(editingUserIdx>=0){showToast(t('正在编辑历史提问：请先取消编辑重发，或等本轮结束后再发送'),true);setStatus(t('请先取消编辑重发'));return}
  const text=input.value.trim();
  if(!text){showToast(t('生成中插话目前只支持文字消息'),true);return}
  if(steerPending||!appState.ready)return;
  const sid=appState.session_id||'';
  const tid=activeTurnId||appState.turn_id||'';
  const eff=overrideMode==='queue'?'queue':(overrideMode==='inject'?'inject':steerMode);
  const mode=eff==='queue'?'queue':'inject_now';
  const hadAttach=attachments.length>0;
  const mentionCount=mentions.length;
  const cid='c'+Date.now().toString(36)+Math.random().toString(36).slice(2,8);
  steerPending=true;
  setStatus(mode==='queue'?t('正在排入下一轮…'):t('正在插话…'));
  try{
    let contextText='';
    if(mentionCount>0){contextText=await resolveMentionContext()}
    const payload=contextText?contextText+'\n\n'+text:text;
    const r=await window.steer(JSON.stringify({session_id:sid,turn_id:tid,mode:mode,message:payload,client_msg_id:cid}))||{};
    const st=r.status||'';
    if(st==='accepted'||st==='soft_accepted'||st==='queued'||st==='sent_as_new'){
      recordSentPrompt(text);
      input.value='';autoGrowInput();clearMentions();closeAssist();
      if(hadAttach){
        // 生成中插话暂不支持附件：明确提示并保留在附件栏，等本条结束后可继续使用。
        showToast(t('生成中插话暂不支持文件/图片附件，已为你保留在附件栏'));
      }else{
        clearAttachments();
      }
    }
    if(st==='accepted'){
      // 旧气泡收尾、分界线和插话气泡由 turn_interrupted 事件统一渲染（服务端权威草稿）。
      setStatus(t('已插话，正在停止旧回复…'));
    }else if(st==='soft_accepted'){
      showToast(t('已收到插话，当前工具完成后立即转向'));
      setStatus(t('已收到插话，当前工具完成后立即转向'));
    }else if(st==='queued'){
      if(r.reason==='needs_user_input')showToast(t('当前等待确认，已改为排到本轮结束后发送'));
      else if(r.reason==='interrupting')showToast(t('上一条插话正在生效，已排入下一轮'));
      else showToast(t('已排入下一轮，本轮结束后自动发送'));
      setStatus(t('已排入下一轮'));
      appState.steer_queue=(appState.steer_queue||0)+1;
    }else if(st==='sent_as_new'){
      // 用户气泡由后端在启动前保序下发的 steer_sent 事件绘制，这里绝不重复 addMsg。
      if(r.turn_id)activeTurnId=r.turn_id;
      resetAssistant();setBusy(true);setStatus(t('原回复已结束，已作为新消息发送'));
    }else if(st==='queue_full'){
      showToast(r.message||t('排队消息已达上限'),true);setStatus(t('排队已满'));
    }else if(st==='duplicate'){
      setStatus(t('已提交过，忽略重复插话'));
    }else if(st==='stale_turn_id'){
      activeTurnId=r.turn_id||'';showToast(t('本轮状态已变化，请重试'),true);setStatus(t('插话未发送'));
    }else if(st==='session_busy'){
      showToast(t('会话正忙，请稍后重试'),true);setStatus(t('插话未发送'));
    }else if(st==='empty'){
      showToast(t('插话内容为空'),true);
    }else{
      showToast(t('插话失败：')+(r.message||st||t('未知错误')),true);setStatus(t('插话失败'));
    }
  }catch(e){
    showToast(t('插话失败：')+e,true);setStatus(t('插话失败'));
  }finally{
    steerPending=false;
  }
}
function tickElapsed(){
  if(!busy||!elapsedStart)return;
  const el=$('status');if(!el)return;
  const base=el.dataset.base||'';
  const s=Math.floor((Date.now()-elapsedStart)/1000);
  el.textContent=base?(base+' · '+s+'s'):(s+'s');
  renderBusyTelemetry();
}
// 流式生成中的实时遥测：中文约 1 token/字、其他约 1 token/4 字符。
// 旧实现把中英混合一律按 2 字符 1 token 算，中文输出会被低估一半。
function estChunkTokens(s){
  const str=String(s||'');
  const cjk=(str.match(/[\u3400-\u9fff\u3040-\u30ff\uac00-\ud7af]/g)||[]).length;
  return cjk+(str.length-cjk)/4;
}
function noteStreamChunk(t){
  if(!genStartAt)return;
  if(!firstTokenAt)firstTokenAt=Date.now();
  genChars+=String(t||'').length;
  genTok+=estChunkTokens(t);
}
function renderBusyTelemetry(){
  const el=$('usage');if(!el)return;
  const pill=$('ctxPill');if(pill)pill.hidden=true;
  if(!genStartAt){return}
  const now=Date.now();
  const parts=[];
  if(firstTokenAt&&genChars>0){
    const genS=Math.max(0.2,(now-firstTokenAt)/1000);
    const estTok=Math.max(1,Math.round(genTok));
    parts.push(t('约 {n} tok/s',{n:(estTok/genS).toFixed(1)}));
    parts.push('TTFT '+((firstTokenAt-genStartAt)/1000).toFixed(1)+'s');
  }
  parts.push(Math.floor((now-genStartAt)/1000)+'s');
  el.textContent=parts.join(' · ');
}
function setStatus(s){
  const el=$('status');if(!el)return;
  // 空闲态左下角不留文案，右侧遥测条继续显示用量信息。
  let t=s||'';
  el.dataset.base=t;
  el.textContent=t;
  if(busy&&elapsedStart)tickElapsed()
}
function syncTop(){
  const tb=$('taskBtn');if(tb)tb.hidden=currentView!=='chat';
  if(currentView!=='chat'&&taskPanelOpen)toggleTaskPanel(false);
  if(currentView!=='chat'&&filePreviewOpen)closeFilePreview();
}
function setUsage(u){
  const el=$('usage');if(!el)return;
  if(!u){el.textContent='';return}
  const t=u.total_tokens||0;const p=u.prompt_tokens||0;const c=u.completion_tokens||0;
  el.textContent=t?(fmtNum(t)+' tok (in '+fmtNum(p)+' / out '+fmtNum(c)+')'):'';
  refreshIdleTelemetry();
}
// 空闲态遥测：均速 + token 计数 + 上下文占用胶囊（+ 可选费用），数据来自后端 usage()。
// 每次从 usage() 完整重建文本，避免前导点号或重复拼接。
async function refreshIdleTelemetry(){
  if(busy)return;
  try{
    const u=await window.usage()||{};
    if(busy)return;
    const el=$('usage');
    if(el&&u.ready){
      const parts=[];
      const tps=(u.timing&&u.timing.tps)||0;
      if(tps>0)parts.push(tps.toFixed(1)+' tok/s');
      const tok=(u.tok_in||0)+(u.tok_out||0);
      if(tok>0)parts.push(fmtNum(tok)+' tok (in '+fmtNum(u.tok_in||0)+' / out '+fmtNum(u.tok_out||0)+')');
      if(appSettings&&appSettings.cost_board&&(u.cost||0)>0)parts.push(fmtCost(u.cost));
      el.textContent=parts.join(' · ');
    }
    const pill=$('ctxPill');
    if(pill){
      const cc=(u&&u.current_context)||{};
      const pct=cc.occupancy_pct||0;
      if(u.ready&&(cc.window||0)>0&&pct>0){
        pill.hidden=false;
        pill.textContent=t('上下文 {n}%',{n:Math.round(pct)});
        pill.classList.toggle('warn',pct>=75&&pct<90);
        pill.classList.toggle('bad',pct>=90);
        const hit=u.hit_rate||0;
        pill.title=(hit>0?t('缓存命中率 {n}% · ',{n:hit.toFixed(0)}):'')+t('上下文占用 · 点击查看用量与成本');
      }else{pill.hidden=true}
    }
  }catch(e){}
}
function addMsg(role,text,cls){
  setEmpty(false);
  const d=document.createElement('div');
  const user=role==='你'||role==='user';
  d.className='msg'+(user?' user':'');
  if(user)autoScroll=true;
  const av=document.createElement('div');av.className='avatar '+(user?'user':'bot');
  av.innerHTML=ico(user?'i-user':'i-bot');
  const b=document.createElement('div');b.className='bubble';
  const who=document.createElement('div');who.className='who';who.textContent=user?t('你'):'WIN7 Harness';
  const tx=document.createElement('div');tx.className='text'+(cls?' '+cls:'');
  if(user)renderUserTextInto(tx,text);else formatMarkdownInto(tx,text);
  b.appendChild(who);b.appendChild(tx);d.appendChild(av);d.appendChild(b);chat.appendChild(d);scroll();
  const obj={root:d,text:tx};
  d._msgObj=obj;
  return obj
}
function ensureAssistant(){
  if(assistantEl)return assistantEl;
  assistantEl=addMsg('WIN7 Harness','');
  assistantEl.text.remove();
  assistantEl.text=document.createElement('div');assistantEl.text.className='text';
  const b=assistantEl.root.querySelector('.bubble');
  b.appendChild(assistantEl.text);
  // 等第一个 token 时显示「思考中…」占位，避免出现「空气泡」。
  const th=document.createElement('div');th.className='thinking';th.setAttribute('role','status');
  th.innerHTML='<span class="thinking-label">'+esc(t('思考中…'))+'</span>';
  b.appendChild(th);assistantEl.thinking=th;
  return assistantEl
}
function clearThinking(a){if(a&&a.thinking){try{a.thinking.remove()}catch(e){}a.thinking=null}}
// 思考过程：折叠为一行摘要（耗时 + 字数），展开才看内容。
function ensureReasoning(a){
  if(a.reason)return a.reason;
  const d=document.createElement('details');d.className='reasoning';d.open=false;
  const s=document.createElement('summary');
  s.innerHTML=ico('i-think','ico-sm')+'<span class="rlabel">'+esc(t('思考中…'))+'</span>'+ico('i-chevron','ico-sm chev');
  const rt=document.createElement('div');rt.className='reasoningtext';
  d.appendChild(s);d.appendChild(rt);
  a.root.querySelector('.bubble').insertBefore(d,a.text);
  a.reason=d;a.reasonText=rt;a.reasonStart=Date.now();a.reasonChars=0;
  return d
}
function setReasonLabel(a,text){
  if(!a||!a.reason)return;
  const lab=a.reason.querySelector('.rlabel');if(lab)lab.textContent=text
}
function settleReasoning(a){
  if(!a||!a.reason)return;
  a.reasoningActive=false;
  const secs=a.reasonStart?((Date.now()-a.reasonStart)/1000).toFixed(1):'0.0';
  setReasonLabel(a,t('思考 {s}s · {n} 字',{s:secs,n:fmtNum(a.reasonChars||0)}))
}
function resetAssistant(){clearThinking(assistantEl);assistantEl=null;currentTool={}}
function isImageFilePath(p){
  const clean=String(p||'').trim().split('#')[0].split('?')[0];
  return /\.(png|jpe?g|gif|bmp|webp)$/i.test(clean);
}
function isLocalFileLink(url){
  const s=String(url||'').trim();
  if(!s||s.charAt(0)==='#')return false;
  if(/^(https?|javascript|data|mailto|vbscript|blob):/i.test(s))return false;
  if(/^file:\/\//i.test(s))return true;
  if(/^[A-Za-z]:[\\/]/.test(s))return true;
  if(/^\\\\[^\\]+\\[^\\]+/.test(s))return true;
  if(/^[A-Za-z][A-Za-z0-9+.-]*:/.test(s))return false;
  return /[\\/]/.test(s)||/\.[A-Za-z][A-Za-z0-9]{0,7}(?:#L?\d+(?:-L?\d+)?|:\d+(?::\d+)?)?$/.test(s);
}
function pathBaseName(p){
  let s=String(p||'').trim().split('#')[0].split('?')[0];
  s=s.replace(/[\\/]+$/,'');
  if(!s)return '';
  const parts=s.split(/[\\/]/);
  return parts[parts.length-1]||s;
}
function isToolImageName(name){
  switch(String(name||'').trim().toLowerCase()){
    case 'read_image':case 'browser_observe':case 'desktop_screenshot':case 'desktop_clipboard':
    case 'desktop_mouse':case 'desktop_window':case 'desktop_uia':case 'send_keys':
      return true;
  }
  return false;
}
function resolveDisplayAbsPath(raw){
  let s=String(raw||'').trim();
  if(!s)return '';
  if(/^file:\/\//i.test(s)){
    try{
      const u=new URL(s);
      let p=decodeURIComponent(u.pathname||'');
      if(u.hostname&&u.hostname.toLowerCase()!=='localhost'){
        s='\\\\'+u.hostname+p.replace(/\//g,'\\');
      }else{
        if(/^\/[A-Za-z]:/.test(p))p=p.slice(1);
        s=p.replace(/\//g,'\\');
      }
    }catch(e){}
  }else{
    s=s.replace(/#L?\d+(?:-L?\d+)?$/,'');
    const m=s.match(/^(.*):(\d+)(?::\d+)?$/);
    if(m&&m[1].length>2)s=m[1];
    s=s.replace(/\//g,'\\');
  }
  const isAbs=/^[A-Za-z]:\\/.test(s)||/^\\\\/.test(s);
  if(!isAbs&&appState&&appState.workdir){
    const wd=String(appState.workdir).replace(/[\\/]+$/,'');
    s=wd+'\\'+s.replace(/^[\\/]+/,'');
  }
  return s;
}
function makeFileChip(path,label){
  const btn=document.createElement('button');
  btn.type='button';
  btn.className='chat-chip chat-file-chip';
  const show=String(label||pathBaseName(path)||path||'');
  btn.dataset.path=String(path||'');
  btn.title=String(path||'')+'\n'+t('左键右侧预览 · 右键更多操作');
  btn.innerHTML=ico('i-file','ico-sm')+'<span class="chip-name">'+esc(show)+'</span>';
  btn.addEventListener('click',e=>{e.preventDefault();e.stopPropagation();openFilePreviewUI(path)});
  return btn;
}
function makeImageChip(spec){
  const sp=Object.assign({},spec||{});
  const btn=document.createElement('button');
  btn.type='button';
  btn.className='chat-chip chat-img-chip';
  const show=String(sp.name||pathBaseName(sp.path)||t('查看图片'));
  if(sp.path)btn.dataset.path=String(sp.path);
  btn.title=(sp.path?sp.path+'\n':'')+t(sp.path?'点击预览图片 · 右键更多操作':'点击预览图片');
  btn.innerHTML=ico('i-image','ico-sm')+'<span class="chip-name">'+esc(show)+'</span>';
  btn.addEventListener('click',e=>{e.preventDefault();e.stopPropagation();previewChatImage(sp)});
  return btn;
}
function renderChatMediaChips(bubble,images,files){
  if(!bubble)return;
  const imgs=Array.isArray(images)?images:[];
  const fls=Array.isArray(files)?files:[];
  if(!imgs.length&&!fls.length)return;
  const row=document.createElement('div');
  row.className='chat-chip-row';
  imgs.forEach(sp=>{if(sp)row.appendChild(makeImageChip(sp))});
  fls.forEach(f=>{if(f&&f.path)row.appendChild(makeFileChip(f.path,f.name||pathBaseName(f.path)))});
  if(!row.childNodes.length)return;
  const actions=bubble.querySelector('.msg-actions');
  if(actions)bubble.insertBefore(row,actions);
  else bubble.appendChild(row);
}
const TOOL_ARTIFACT_ARGS=new Set([
  'write_file','edit_file','patch_file','word_doc','excel_sheet','ppt_deck',
  'visio_draw','read_image','desktop_screenshot','browser_observe','browser_act','read_artifact'
]);
const TOOL_OUTPUT_PATH_KEYS=['output_path','path','file_path','file','pdf_path','save_compressed'];
function extractToolArtifactPaths(name,args,text,isErr){
  const seen=new Set();
  const out=[];
  const add=raw=>{
    const p=String(raw||'').trim();
    if(!p||p.length>512||!isLocalFileLink(p))return;
    const key=p.toLowerCase();
    if(seen.has(key))return;
    seen.add(key);
    out.push(p);
  };
  const n=String(name||'').trim().toLowerCase();
  if(!isErr&&TOOL_ARTIFACT_ARGS.has(n)&&args&&typeof args==='string'&&args.trim().charAt(0)==='{'){
    try{
      const obj=JSON.parse(args);
      if(obj&&typeof obj==='object'&&!Array.isArray(obj)){
        for(const k of TOOL_OUTPUT_PATH_KEYS){
          if(typeof obj[k]==='string'&&obj[k].trim()){add(obj[k]);if(out.length>=3)return out}
        }
      }
    }catch(e){}
  }
  const sample=String(text||'').slice(0,2000);
  if(sample){
    const patterns=[
      /^\s*artifact:\s*([^\r\n]+)/gim,
      /"screenshot_path"\s*:\s*"([^"]+)"/gi
    ];
    if(!isErr)patterns.push(/(?:已写入|已生成|已导出|已保存|PDF)\s*[：:]\s*([^\r\n（(]+)/gi);
    for(const re of patterns){
      let m;
      while((m=re.exec(sample))){
        let val=String(m[1]||'').trim();
        if(re.source.indexOf('screenshot_path')>=0)val=val.replace(/\\\\/g,'\\');
        add(val);
        if(out.length>=3)return out;
      }
    }
  }
  return out;
}
function ensureToolChipRow(card){
  if(!card)return null;
  const bubble=card.parentNode;
  if(!bubble)return null;
  let row=card.nextElementSibling;
  if(row&&row.classList&&row.classList.contains('tool-chips'))return row;
  row=document.createElement('div');
  row.className='tool-chips';
  bubble.insertBefore(row,card.nextSibling);
  return row;
}
function appendToolArtifactChips(card,name,args,text,images,isErr){
  if(!card)return;
  const paths=extractToolArtifactPaths(name,args,text,isErr);
  const imgs=Array.isArray(images)?images:[];
  if(!paths.length&&!imgs.length)return;
  const row=ensureToolChipRow(card);
  if(!row)return;
  paths.forEach(p=>{
    const key=p.toLowerCase();
    if(row.querySelector('[data-path]')){
      const exists=Array.from(row.querySelectorAll('[data-path]')).some(el=>String(el.dataset.path||'').toLowerCase()===key);
      if(exists)return;
    }
    if(isImageFilePath(p))row.appendChild(makeImageChip({path:p,name:pathBaseName(p)}));
    else row.appendChild(makeFileChip(p,pathBaseName(p)));
  });
  imgs.forEach(sp=>{
    if(!sp)return;
    const spec=Object.assign({},sp);
    if(!spec.session_id&&appState&&appState.session_id)spec.session_id=appState.session_id;
    row.appendChild(makeImageChip(spec));
  });
}
function mdInline(container,text){
  const s=String(text==null?'':text);
  const re=/(!\[[^\]]*\]\([^)]+\)|`[^`\n]+`|\*\*[^*\n]+\*\*|__[^_\n]+__|~~[^~\n]+~~|\*[^*\n]+\*|_[^_\n]+_|\[[^\]]+\]\([^)]+\))/g;
  let last=0,m;
  while((m=re.exec(s))){
    if(m.index>last)container.appendChild(document.createTextNode(s.slice(last,m.index)));
    const tok=m[0];
    if(tok.indexOf('![')===0){
      const mm=tok.match(/^!\[([^\]]*)\]\(([^)]+)\)$/);
      const alt=mm?mm[1].trim():'';
      const url=mm?mm[2].trim():'';
      if(isLocalFileLink(url)){
        container.appendChild(makeImageChip({path:url,name:alt||pathBaseName(url)||t('查看图片')}));
      }else if(/^https?:\/\//i.test(url)){
        const a=document.createElement('a');a.textContent=alt||url;a.href=url;a.rel='noreferrer';a.onclick=(e)=>{e.preventDefault();openExternal(url)};container.appendChild(a);
      }else{
        container.appendChild(document.createTextNode(alt||tok));
      }
    }else if(tok.charAt(0)==='`'){
      const c=document.createElement('code');c.textContent=tok.slice(1,-1);container.appendChild(c);
    }else if(tok.indexOf('**')===0||tok.indexOf('__')===0){
      const st=document.createElement('strong');st.textContent=tok.slice(2,-2);container.appendChild(st);
    }else if(tok.indexOf('~~')===0){
      const d=document.createElement('del');d.textContent=tok.slice(2,-2);container.appendChild(d);
    }else if(tok.indexOf('[')===0){
      const mm=tok.match(/^\[([^\]]+)\]\(([^)]+)\)$/);
      const label=mm?mm[1]:tok;
      const url=mm?mm[2].trim():'';
      if(/^https?:\/\//i.test(url)){
        const a=document.createElement('a');a.textContent=label;a.href=url;a.rel='noreferrer';a.onclick=(e)=>{e.preventDefault();openExternal(url)};container.appendChild(a);
      }else if(isLocalFileLink(url)){
        if(isImageFilePath(url)){
          container.appendChild(makeImageChip({path:url,name:label||pathBaseName(url)||t('查看图片')}));
        }else{
          container.appendChild(makeFileChip(url,label));
        }
      }else{
        container.appendChild(document.createTextNode(label));
      }
    }else{
      const em=document.createElement('em');em.textContent=tok.slice(1,-1);container.appendChild(em);
    }
    last=re.lastIndex;
  }
  if(last<s.length)container.appendChild(document.createTextNode(s.slice(last)));
}
function mdSplitRow(line){
  let s=String(line||'').trim();
  if(s.charAt(0)==='|')s=s.slice(1);
  if(s.charAt(s.length-1)==='|')s=s.slice(0,-1);
  return s.split('|').map(x=>x.trim());
}
function formatMarkdownInto(container,text,appendMode){
  if(!appendMode)container.textContent='';
  const lines=String(text||'').replace(/\r\n/g,'\n').split('\n');
  let i=0,para=[];
  const flush=()=>{
    if(!para.length)return;
    const p=document.createElement('div');p.className='md-p';mdInline(p,para.join('\n'));container.appendChild(p);para=[];
  };
  while(i<lines.length){
    const line=lines[i];
    if(!line.trim()){
      flush();
      const gap=document.createElement('div');gap.className='md-gap';gap.appendChild(document.createTextNode(' '));container.appendChild(gap);i++;continue;
    }
    const fence=line.match(/^\s*(```+|~~~+)\s*([A-Za-z0-9_+.-]*)\s*$/);
    if(fence){
      flush();
      const marker=fence[1].charAt(0),lang=fence[2]||'';
      const buf=[];i++;
      const close=new RegExp('^\\s*'+marker+'{3,}\\s*$');
      while(i<lines.length&&!close.test(lines[i])){buf.push(lines[i]);i++}
      if(i<lines.length)i++;
      // 代码块：外层 .md-code(div) → 独立 header 行(.md-code-head: 语言 + 复制) → pre>code → 可选折叠按钮。
      // 这样 .md-lang/.md-copy 不再盖住首行代码，且 .md-code.is-collapsed pre 的 max-height 折叠规则能真正生效。
      const wrap=document.createElement('div');wrap.className='md-code';
      const head=document.createElement('div');head.className='md-code-head';
      const lab=document.createElement('span');lab.className='md-lang';lab.textContent=lang||'';head.appendChild(lab);
      const actions=document.createElement('div');actions.className='md-code-actions';
      const wbtn=document.createElement('button');wbtn.type='button';wbtn.className='md-wrap';wbtn.title=t('自动换行');wbtn.setAttribute('aria-pressed','false');
      wbtn.textContent=t('自动换行');
      wbtn.addEventListener('click',()=>{
        const on=wrap.classList.toggle('is-wrapped');
        wbtn.classList.toggle('is-active',on);
        wbtn.setAttribute('aria-pressed',on?'true':'false');
      });
      const cbtn=document.createElement('button');cbtn.type='button';cbtn.className='md-copy';cbtn.title=t('复制代码');
      cbtn.innerHTML=ico('i-copy','ico-sm')+'<span>'+esc(t('复制'))+'</span>';
      const raw=buf.join('\n');
      const pre=document.createElement('pre');
      const code=document.createElement('code');
      if(lang&&lang!=='text'&&lang!=='plain'){code.innerHTML=codeWithLines(highlightCode(raw,lang))}
      else{code.textContent=raw}
      pre.appendChild(code);
      cbtn.addEventListener('click',()=>{copyText(raw).then(ok=>showToast(ok?t('已复制代码'):t('复制失败'),!ok))});
      actions.appendChild(wbtn);
      actions.appendChild(cbtn);
      head.appendChild(actions);
      wrap.appendChild(head);
      wrap.appendChild(pre);
      if(buf.length>24){
        wrap.classList.add('is-collapsed');
        const fbtn=document.createElement('button');fbtn.type='button';fbtn.className='md-fold-btn';
        fbtn.textContent=t('展开全部 ({n} 行)',{n:buf.length});
        fbtn.addEventListener('click',()=>{
          const collapsed=wrap.classList.toggle('is-collapsed');
          fbtn.textContent=collapsed?t('展开全部 ({n} 行)',{n:buf.length}):t('收起代码');
        });
        wrap.appendChild(fbtn);
      }
      container.appendChild(wrap);continue;
    }
    const h=line.match(/^(#{1,6})\s+(.*)$/);
    if(h){
      flush();
      const d=document.createElement('div');d.className='md-h md-h'+h[1].length;mdInline(d,h[2]);container.appendChild(d);i++;continue;
    }
    if(/^\s*([-*_])(?:\s*\1){2,}\s*$/.test(line)){
      flush();const hr=document.createElement('div');hr.className='md-hr';container.appendChild(hr);i++;continue;
    }
    if(/^\s*>\s?/.test(line)){
      flush();
      const buf=[];while(i<lines.length&&/^\s*>\s?/.test(lines[i])){buf.push(lines[i].replace(/^\s*>\s?/,''));i++}
      const q=document.createElement('blockquote');q.className='md-quote';mdInline(q,buf.join('\n'));container.appendChild(q);continue;
    }
    const lm=line.match(/^\s*(?:([-*+])|(\d+)\.)\s+(.*)$/);
    if(lm){
      flush();
      const list=document.createElement('div');list.className='md-list';
      while(i<lines.length){
        const m=lines[i].match(/^\s*(?:([-*+])|(\d+)\.)\s+(.*)$/);
        if(!m)break;
        const item=document.createElement('div');item.className='md-li';
        item.appendChild(document.createTextNode(m[2]?m[2]+'. ':'• '));
        mdInline(item,m[3]);list.appendChild(item);i++;
      }
      container.appendChild(list);continue;
    }
    if(line.indexOf('|')>=0&&i+1<lines.length&&/^\s*\|?\s*:?-{3,}/.test(lines[i+1])){
      flush();
      const head=mdSplitRow(line),sep=mdSplitRow(lines[i+1]);
      if(head.length>=2&&sep.length>=2){
        const table=document.createElement('table');table.className='md-table';
        const thead=document.createElement('thead'),tr=document.createElement('tr');
        head.forEach(cell=>{const th=document.createElement('th');mdInline(th,cell);tr.appendChild(th)});thead.appendChild(tr);table.appendChild(thead);
        i+=2;const tbody=document.createElement('tbody');
        while(i<lines.length&&lines[i].indexOf('|')>=0&&lines[i].trim()){
          const cells=mdSplitRow(lines[i]);const row=document.createElement('tr');
          for(let k=0;k<head.length;k++){const td=document.createElement('td');mdInline(td,cells[k]||'');row.appendChild(td)}
          tbody.appendChild(row);i++;
        }
        table.appendChild(tbody);container.appendChild(table);continue;
      }
    }
    para.push(line);i++;
  }
  flush();
}

// ── 轻量语法高亮：不引入 Shiki/Prism，Win7 软渲染也能扛 ──
function escHTML(s){return String(s).replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;')}
const HL_KEYWORDS={
  go:'package import func type struct interface var const return if else for range go defer chan map select case switch default break continue nil true false string int int64 bool error make new len append',
  js:'const let var function return if else for while class extends new this async await try catch finally throw import from export default typeof instanceof null undefined true false',
  ts:'const let var function return if else for while class extends new this async await try catch finally throw import from export default typeof instanceof null undefined true false interface type enum public private readonly',
  py:'def class import from return if elif else for while try except finally with as pass raise in is not and or None True False lambda yield async await',
  sh:'if then else fi for while do done case esac function return export local echo cd mkdir rm cp mv cat grep sed awk',
  json:'true false null',
  xml:'',
  css:'important media supports keyframes font face import'
};
function highlightCode(src,lang){
  const l=String(lang||'').toLowerCase();
  if(l==='xml'||l==='html'||l==='vue'||l==='svg'){
    // XML/HTML：标签名 + 属性名 + 属性值，足够看清 Shape/Cell 这类结构。
    let out='';const re=/(&lt;\/?)([A-Za-z_][\w:.-]*)|([A-Za-z_][\w:.-]*)(=)(&quot;.*?&quot;)/g;
    let last=0,m;
    const raw=escHTML(src);
    while((m=re.exec(raw))){
      out+=raw.slice(last,m.index);
      if(m[1])out+='<span class="tok-tag">'+m[1]+m[2]+'</span>';
      else out+='<span class="tok-attr">'+m[3]+'</span>'+m[4]+'<span class="tok-str">'+m[5]+'</span>';
      last=re.lastIndex;
    }
    out+=raw.slice(last);return out;
  }
  const kws=(HL_KEYWORDS[l]||HL_KEYWORDS.js).split(/\s+/).filter(Boolean);
  if(!kws.length)return escHTML(src);
  const kwRe=new RegExp('\\b(?:'+kws.map(k=>k.replace(/[.*+?^${}()|[\]\\]/g,'\\$&')).join('|')+')\\b');
  const pattern=[
    "(\\/\\/[^\\n]*|#[^\\n]*|\\/\\*[\\s\\S]*?\\*\\/)",
    "(\"(?:\\\\.|[^\"\\\\])*\"|'(?:\\\\.|[^'\\\\])*'|`(?:\\\\.|[^`\\\\])*`)",
    "(\\b\\d+(?:\\.\\d+)?\\b)",
    "("+kwRe.source+")"
  ].join("|");
  const re=new RegExp(pattern,'g');
  let out='',last=0,m;
  while((m=re.exec(src))){
    out+=escHTML(src.slice(last,m.index));
    if(m[1])out+='<span class="tok-com">'+escHTML(m[1])+'</span>';
    else if(m[2])out+='<span class="tok-str">'+escHTML(m[2])+'</span>';
    else if(m[3])out+='<span class="tok-num">'+escHTML(m[3])+'</span>';
    else out+='<span class="tok-kw">'+escHTML(m[4])+'</span>';
    last=re.lastIndex;
  }
  out+=escHTML(src.slice(last));return out;
}
function codeWithLines(html){
  const lines=String(html||'').split('\n');
  return lines.map((l,i)=>'<span class="cl"><span class="ln">'+(i+1)+'</span><span class="lc">'+(l||' ')+'</span></span>').join('\n');
}
function unifiedDiffStats(text){
  let add=0,del=0;
  for(const l of String(text||'').split('\n')){
    if(l.startsWith('+')&&!l.startsWith('+++'))add++;
    else if(l.startsWith('-')&&!l.startsWith('---'))del++;
  }
  return {add,del};
}
function isUnifiedDiff(text){
  const s=String(text||'');
  return /^---\s/m.test(s)&&/^\+\+\+\s/m.test(s)&&/\n@@/m.test(s);
}
function renderUnifiedDiffInto(container,text){
  const lines=String(text||'').split('\n');
  let path='';let oldNo=0,newNo=0;
  for(const l of lines){if(l.startsWith('+++ ')){path=l.slice(4).replace(/^b\//,'');break}}
  const st=unifiedDiffStats(text);
  const head=document.createElement('div');head.className='tdiff-head';
  head.innerHTML='<span class="tname">'+escHTML(path||t('改动'))+'</span><span class="tadd">+'+st.add+'</span><span class="tdel">-'+st.del+'</span>';
  const box=document.createElement('div');box.className='diffbox tdiffbox';
  const rows=[];
  for(const l of lines){
    if(l.startsWith('---')||l.startsWith('+++'))continue;
    if(l.startsWith('@@')){
      const m=l.match(/@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/);
      if(m){oldNo=parseInt(m[1],10);newNo=parseInt(m[2],10)}
      rows.push('<div class="dline meta"><span class="no"></span><span class="no"></span><span class="mark"></span><span>'+escHTML(l)+'</span></div>');
      continue;
    }
    const mark=l[0]||' ';
    if(mark==='+'||mark==='-'||mark===' '){
      const o=(mark==='+')?'':oldNo++;
      const n=(mark==='-')?'':newNo++;
      rows.push('<div class="dline '+(mark==='+'?'add':mark==='-'?'del':'')+'"><span class="no">'+o+'</span><span class="no">'+n+'</span><span class="mark">'+escHTML(mark)+'</span><span>'+escHTML(l.slice(1))+'</span></div>');
    }else if(l.trim()){
      rows.push('<div class="dline meta"><span class="no"></span><span class="no"></span><span class="mark"></span><span>'+escHTML(l)+'</span></div>');
    }
  }
  box.innerHTML=rows.join('');
  container.appendChild(head);container.appendChild(box);
}
// 流式渲染节流：文本越长刷新越疏，vm-mode 再放宽 1.8 倍（上限 480ms），避免老 CPU / 软渲染下高频重排掉帧。
function streamDelay(a){
  const n=(a&&a.mdRaw)?a.mdRaw.length:0;
  let d=n<2000?50:(n<=8000?140:260);
  if(document.body.classList.contains('vm-mode'))d=Math.min(480,Math.round(d*1.8));
  return d;
}
// 找到已稳定的前缀长度：代码围栏外最后一个空行、或已闭合围栏之后的位置。
// 该前缀内的块不会再增长，可一次渲染后冻结复用；其后是仍在增长的尾块。
function stablePrefixLen(text){
  const s=String(text||'');
  const lines=s.split('\n');
  let inFence=false, fenceMarker='', pos=0, lastSafe=0;
  // 永不冻结尚未换行的尾行（lines.length - 1），避免跨块无换行时切片越界丢字符。
  for(let i=0;i<lines.length-1;i++){
    const line=lines[i];
    if(!inFence){
      const fence=line.match(/^\s*(```+|~~~+)\s*([A-Za-z0-9_+.-]*)\s*$/);
      if(fence){inFence=true;fenceMarker=fence[1].charAt(0)}
      else if(!line.trim()){lastSafe=pos+line.length+1}
    }else{
      const close=new RegExp('^\\s*'+fenceMarker+'{3,}\\s*$');
      if(close.test(line)){inFence=false;fenceMarker='';lastSafe=pos+line.length+1}
    }
    pos+=line.length+1;
  }
  return lastSafe;
}
// 增量流式渲染：冻结前缀块（a.mdStable）只渲染新增稳定段，尾块（a.mdTail）每次整体重绘。
// 总开销从每帧全量重解析的 O(n^2) 降到 O(n)；turn_end 时 renderBubbleMarkdown 再做一次完整收尾渲染保证准确。
function renderMarkdownStreaming(a){
  if(!a||!a.text)return;
  clearThinking(a);
  const norm=String(a.mdRaw||'').replace(/\r\n/g,'\n');
  const safe=stablePrefixLen(norm);
  if(!a.mdStable){a.mdStable=document.createElement('div');a.text.appendChild(a.mdStable);a.mdFrozenLen=0}
  if(!a.mdTail){a.mdTail=document.createElement('div');a.text.appendChild(a.mdTail)}
  if(safe>(a.mdFrozenLen||0)){
    formatMarkdownInto(a.mdStable,norm.slice(a.mdFrozenLen,safe),true);
    a.mdFrozenLen=safe;
  }
  formatMarkdownInto(a.mdTail,norm.slice(a.mdFrozenLen||0));
}
function renderMarkdownAndFollow(a){
  const follow=autoScroll;
  clearThinking(a);
  if(a&&a.text){
    // 收尾：丢弃流式子容器，整条完整重渲染，确保表格/嵌套语法 100% 准确。
    a.mdStable=null;a.mdTail=null;a.mdFrozenLen=0;
    formatMarkdownInto(a.text,a.mdRaw||'');
  }
  if(follow){autoScroll=true;scroll()}
}
function renderMarkdownStreamingAndFollow(a){const follow=autoScroll;renderMarkdownStreaming(a);if(follow){autoScroll=true;scroll()}}
function appendMarkdownText(a,text){a.mdRaw=(a.mdRaw||'')+text;if(!a.mdFrame)a.mdFrame=setTimeout(()=>{a.mdFrame=null;renderMarkdownStreamingAndFollow(a)},streamDelay(a))}
function renderBubbleMarkdown(a){if(!a)return;if(a.mdFrame){clearTimeout(a.mdFrame);a.mdFrame=null}renderMarkdownAndFollow(a)}
function toolKey(key){return appState.session_id+':'+key}
function getToolOpen(key,def){const k=toolKey(key);if(k in toolOpenState)return toolOpenState[k];try{const raw=lsGet('w7h.tools.'+appState.session_id);if(raw){const m=JSON.parse(raw);if(k in m)return m[k]}}catch(e){}return def}
function setToolOpen(key,val){const k=toolKey(key);toolOpenState[k]=val;try{let m={};const raw=lsGet('w7h.tools.'+appState.session_id);if(raw)m=JSON.parse(raw);m[k]=val;lsSet('w7h.tools.'+appState.session_id,JSON.stringify(m))}catch(e){}}
function setToolStatus(card,kind,text){
  const st=card&&card.querySelector('.tstatus');if(!st)return;
  st.className='tstatus '+kind;
  const icon=kind==='bad'?'i-x':kind==='run'?'i-spin':'i-check';
  st.innerHTML=ico(icon,'ico-sm'+(kind==='run'?' ico-spin':''))+'<span>'+esc(text)+'</span>'
}
function summarizeToolArgs(name,args){
  const raw=String(args||'').trim();
  if(!raw)return '';
  const clip=s=>{
    const one=String(s||'').replace(/\s+/g,' ').trim();
    return one.length>120?one.slice(0,119)+'…':one;
  };
  if(raw.charAt(0)==='{'){
    try{
      const obj=JSON.parse(raw);
      if(obj&&typeof obj==='object'&&!Array.isArray(obj)){
        if(obj.op!=null&&obj.path!=null)return clip(String(obj.op)+' · '+String(obj.path));
        const keys=['cmd','command','path','file','file_path','pattern','query','url','target','dir','workdir','name','title','action','op'];
        for(const k of keys){
          const v=obj[k];
          if(typeof v==='string'&&v.trim())return clip(v);
          if(typeof v==='number'||typeof v==='boolean')return clip(String(v));
        }
        for(const k of Object.keys(obj)){
          const v=obj[k];
          if(typeof v==='string'&&v.trim())return clip(k+'='+v);
          if(typeof v==='number'||typeof v==='boolean')return clip(k+'='+v);
        }
      }
    }catch(e){}
  }
  return clip(raw);
}
function makeToolCopyBtn(getText,labelText){
  const btn=document.createElement('button');
  btn.type='button';btn.className='tool-copy-btn';
  btn.title=labelText;btn.setAttribute('aria-label',labelText);
  btn.innerHTML=ico('i-copy','ico-sm')+'<span>'+esc(t('复制'))+'</span>';
  btn.addEventListener('click',e=>{
    e.preventDefault();e.stopPropagation();
    const val=typeof getText==='function'?String(getText()||''):'';
    copyText(val).then(ok=>{
      if(ok){
        if(btn._copyTimer)clearTimeout(btn._copyTimer);
        btn.classList.add('is-copied');
        btn.innerHTML=ico('i-check','ico-sm')+'<span>'+esc(t('已复制'))+'</span>';
        btn._copyTimer=setTimeout(()=>{
          btn.classList.remove('is-copied');
          btn.innerHTML=ico('i-copy','ico-sm')+'<span>'+esc(t('复制'))+'</span>';
          btn._copyTimer=null;
        },1400);
      }
      showToast(ok?t('已复制到剪贴板'):t('复制失败'),!ok);
    }).catch(()=>showToast(t('复制失败'),true));
  });
  return btn;
}
// 工具轮次渲染成单行步骤条：图标 + 名称 + 参数摘要 + 状态徽标。
function toolCard(tool,name,args,open,key){
  const card=document.createElement('details');card.className='tool'+(tool.err?' bad':'');card.dataset.tool=name||'';card.open=key?getToolOpen(key,open):!!open;
  if(key)card.addEventListener('toggle',()=>setToolOpen(key,card.open));
  const h=document.createElement('summary');
  const n=document.createElement('span');n.className='tname';
  n.innerHTML=ico(toolIcon(name),'ico-sm')+'<span class="tlabel">'+esc(name||'tool')+'</span>';
  const pv=document.createElement('span');pv.className='tpreview';pv.textContent=summarizeToolArgs(name,args);if(args)pv.title=args;
  const st=document.createElement('span');st.className='tstatus';
  h.appendChild(n);h.appendChild(pv);h.appendChild(st);h.insertAdjacentHTML('beforeend',ico('i-chevron','ico-sm chev'));
  card.appendChild(h);
  const body=document.createElement('div');body.className='tbody';card.appendChild(body);
  if(args){
    const aw=document.createElement('div');aw.className='targs-wrap';
    const a=document.createElement('div');a.className='targs';a.textContent=args;
    aw.appendChild(a);
    aw.appendChild(makeToolCopyBtn(()=>args,t('复制参数')));
    body.appendChild(aw);
  }
  setToolStatus(card,tool.err?'bad':'ok',tool.err?t('失败'):t('完成'));
  return card
}
function startToolRound(ev,id){
  // 一轮工具调用独占一条消息：之前的思考/正文收尾，下一轮内容会新建气泡。
  renderBubbleMarkdown(assistantEl);if(assistantEl){settleReasoning(assistantEl);clearThinking(assistantEl);assistantEl=null}
  const row=document.createElement('div');row.className='msg toolmsg';
  const av=document.createElement('div');av.className='avatar bot';
  const bubble=document.createElement('div');bubble.className='bubble';
  const card=toolCard({},ev.name,ev.args||'',false,id);
  card._rawArgs=ev.args||'';
  card._toolName=ev.name||'';
  setToolStatus(card,'run',t('运行中'));
  bubble.appendChild(card);row.appendChild(av);row.appendChild(bubble);chat.appendChild(row);scroll();
  currentTool[id]=card
}
function setEmpty(on){const h=$('emptyHero');if(h)h.hidden=!on;if(chat)chat.hidden=on;const pane=$('chatpane');if(pane)pane.classList.toggle('is-empty',on);if(on)refreshHeroActivity();syncTop()}
let modalMode='confirm', diffAllowPartial=true, diffCount=0, alwaysArmed=false, alwaysArmTimer=null, modalReturnFocus=null;
function focusModal(id,sel){
  const m=$(id);if(!m)return;
  const prev=document.activeElement;
  if(prev&&prev!==document.body&&!m.contains(prev))modalReturnFocus=prev;
  setTimeout(()=>{try{const el=(sel&&m.querySelector(sel))||m.querySelector('button:not([hidden]),input,select,textarea');if(el)el.focus()}catch(e){}},20)
}
function releaseModalFocus(){if(modalReturnFocus&&document.body.contains(modalReturnFocus)){try{modalReturnFocus.focus()}catch(e){}}modalReturnFocus=null}
function disarmAlways(){alwaysArmed=false;if(alwaysArmTimer){clearTimeout(alwaysArmTimer);alwaysArmTimer=null}const b=$('mAlwaysTool');if(b)b.textContent=t('始终允许此工具')}
function showModal(title,detail,tool){
  modalMode='confirm';diffAllowPartial=true;diffCount=0;disarmAlways();
  $('mTitle').textContent=title||t('确认操作');
  const d=$('mDetail');d.textContent=detail||'';d.classList.remove('diffmode');
  const hasTool=!!(tool&&String(tool).trim());
  $('mCancel').textContent=t('拒绝');
  $('mOk').textContent=t('允许一次');
  $('mSessionTool').hidden=!hasTool;$('mAlwaysTool').hidden=!hasTool;
  if(hasTool){$('mSessionTool').textContent=t('本会话不再询问');$('mAlwaysTool').textContent=t('始终允许（写入规则）')}
  $('modal').classList.add('on');
  // 默认焦点落在「拒绝」：误触键盘回车不会直接放行。
  focusModal('modal','#mCancel')
}
async function onConfirmChoice(choice){
  // 一次点击即生效：用户已经明确选了「本会话允许 / 始终允许」，
  // 再要求点第二次是反馈里最直接的「点击太频繁」来源。
  disarmAlways();hideModal();
  try{const err=await window.confirmChoice(choice);if(err)showToast(String(err),true)}catch(e){showToast(t('确认失败：')+e,true)}
}
function diffHunkLine(l){const p=l.prefix||' ';const cls=p==='+'?'add':p==='-'?'del':p==='@'?'meta':'';return '<div class="dline '+cls+'"><span class="no">'+(l.old||'')+'</span><span class="no">'+(l.new||'')+'</span><span class="mark">'+esc(p)+'</span><span>'+esc(l.text)+'</span></div>'}
function diffCountUpdate(){
  const boxes=Array.from(document.querySelectorAll('#mDetail input[data-hunk]'));
  const sel=boxes.filter(b=>b.checked).length;
  const c=$('diffCount');if(c)c.textContent=diffAllowPartial?t('已选 {sel} / {total} 个片段',{sel:sel,total:boxes.length}):t('{n} 个片段（必须整体接受）',{n:boxes.length});
  const ok=$('mOk');if(ok&&diffAllowPartial){ok.disabled=sel===0;ok.textContent=sel===0?t('请至少选择一个片段'):t('应用选中的 {n} 个片段',{n:sel})}
  boxes.forEach(b=>{const lab=b.closest('.hunkcheck');if(lab)lab.classList.toggle('sel',b.checked)})
}
function diffToggleAll(on){document.querySelectorAll('#mDetail input[data-hunk]').forEach(el=>{el.checked=!!on});diffCountUpdate()}
function showDiff(req){
  modalMode='diff';diffAllowPartial=!!(req&&req.allow_partial);disarmAlways();
  const hunks=(req&&req.hunks)||[];diffCount=hunks.length;
  $('mTitle').textContent=(req&&req.title||t('审阅差异'))+(req&&req.path?' · '+req.path:'');
  const head=diffAllowPartial
    ?'<div class="diff-head"><span class="diff-count" id="diffCount"></span><span class="diff-tools"><button data-onclick="diffToggleAll(true)">'+esc(t('全选'))+'</button><button data-onclick="diffToggleAll(false)">'+esc(t('全不选'))+'</button></span></div>'
    :'<div class="diff-head"><span class="diff-count" id="diffCount"></span></div>';
  const body=hunks.map((h,i)=>{
    const lines=(h.lines||[]).map(diffHunkLine).join('');
    const title=esc(h.title||t('片段 {n}',{n:i+1}))+(diffAllowPartial?'':t('（必须整体接受）'));
    const head2=diffAllowPartial
      ?'<label class="hunkcheck"><input type="checkbox" data-hunk="'+i+'" checked data-onchange="diffCountUpdate()"> '+title+'</label>'
      :'<div class="hunkcheck">'+title+'</div>';
    return head2+'<div class="diffbox">'+lines+'</div>'
  }).join('');
  const d=$('mDetail');d.innerHTML=head+(body||'<p class="help">'+esc(t('没有可显示的差异。'))+'</p>');d.classList.add('diffmode');
  $('mCancel').textContent=t('拒绝');
  $('mSessionTool').hidden=true;$('mAlwaysTool').hidden=true;
  if(!diffAllowPartial)$('mOk').textContent=t('全部允许');
  $('modal').classList.add('on');
  diffCountUpdate();
  focusModal('modal','#mCancel')
}
function hideModal(){const m=$('modal');if(m)m.classList.remove('on');disarmAlways();releaseModalFocus()}
async function answerConfirm(ok){
  hideModal();
  if(modalMode==='diff'){
    let sel=[];
    if(ok){if(diffAllowPartial){document.querySelectorAll('#mDetail input[data-hunk]').forEach(el=>{if(el.checked)sel.push(parseInt(el.dataset.hunk,10))})}else{for(let i=0;i<diffCount;i++)sel.push(i)}}
    try{await window.diffResult(sel)}catch(e){}
  }else{try{await window.confirmResult(!!ok)}catch(e){}}
}
function clearSessionDropMarks(){
  document.querySelectorAll('#sessions .session.drop-before,#sessions .session.drop-after').forEach(el=>el.classList.remove('drop-before','drop-after'));
}
async function reorderSessionDrop(draggedId,targetId,after){
  const list=appState.sessions||[];
  const dragged=list.find(s=>s.id===draggedId), target=list.find(s=>s.id===targetId);
  if(!dragged||!target||(dragged.group||'')!==(target.group||''))return;
  const ids=list.filter(s=>!s.archived&&(s.group||'')===(dragged.group||'')).map(s=>s.id).filter(id=>id!==draggedId);
  let idx=ids.indexOf(targetId);
  if(idx<0)return;
  if(after)idx++;
  ids.splice(idx,0,draggedId);
  sessionDragMovedAt=Date.now();
  try{
    const st=await window.sessionReorder(JSON.stringify(ids));
    applyState(st||{});
  }catch(e){showToast(t('调整会话顺序失败：')+e,true)}
}
function sessionRow(s,archived){
  const d=document.createElement('div');d.className='session'+(archived?' archived':'')+(s.id===appState.session_id?' active':'')+(s.running?' running':'');d.title=(s.title||t('新会话'))+'\n'+t('单击打开 · 双击改名 · 右键')+(archived?t('可恢复'):t('可归档'))+(s.running?'\n'+t('该会话正在后台运行'):'')+(s.isolated?'\n'+t('隔离工作区：')+(s.isolated_dir||''):'');
  d.dataset.sessionId=s.id;
  const canDrag=!archived&&!((sessionSearch&&sessionSearch.value||'').trim());
  d.draggable=canDrag;
  if(canDrag){
    d.title+='\n'+t('拖动可调整组内顺序');
    d.addEventListener('mousedown',e=>{d.draggable=!(e.target&&e.target.closest&&e.target.closest('button'))});
    d.addEventListener('dragstart',e=>{
      if(e.target&&e.target.closest&&e.target.closest('button')){e.preventDefault();return}
      dragSessionId=s.id;dragSessionGroup=s.group||'';d.classList.add('dragging');clearSessionDropMarks();
      if(e.dataTransfer){e.dataTransfer.effectAllowed='move';try{e.dataTransfer.setData('text/plain',s.id)}catch(err){}}
    });
    d.addEventListener('dragend',()=>{
      if(dragSessionId)sessionDragMovedAt=Date.now();
      dragSessionId='';dragSessionGroup='';d.classList.remove('dragging');clearSessionDropMarks();
    });
    d.addEventListener('dragover',e=>{
      if(!dragSessionId||dragSessionId===s.id||(s.group||'')!==dragSessionGroup)return;
      e.preventDefault();e.stopPropagation();
      if(e.dataTransfer)e.dataTransfer.dropEffect='move';
      const r=d.getBoundingClientRect(),after=e.clientY>r.top+r.height/2;
      clearSessionDropMarks();d.classList.add(after?'drop-after':'drop-before');
    });
    d.addEventListener('dragleave',e=>{if(!d.contains(e.relatedTarget))d.classList.remove('drop-before','drop-after')});
    d.addEventListener('drop',e=>{
      if(!dragSessionId||dragSessionId===s.id||(s.group||'')!==dragSessionGroup)return;
      e.preventDefault();e.stopPropagation();
      const r=d.getBoundingClientRect(),after=e.clientY>r.top+r.height/2;
      const id=dragSessionId;clearSessionDropMarks();reorderSessionDrop(id,s.id,after);
    });
  }
  if(s.running){const dot=document.createElement('span');dot.className='session-running-dot';dot.title=t('运行中');d.appendChild(dot)}
  const label=document.createElement('span');label.className='session-title';label.textContent=s.title||t('新会话');d.appendChild(label);
  if(!archived&&s.running){const tm=document.createElement('span');tm.className='session-time';tm.textContent=t('运行中');d.appendChild(tm)}
  else if(!archived&&s.updated){const tm=document.createElement('span');tm.className='session-time';tm.textContent=(s.isolated?t('隔离 · '):'')+fmtRelTime(s.updated);d.appendChild(tm)}
  if(archived){
    const restore=document.createElement('button');restore.className='session-restore';restore.textContent=t('恢复');restore.onclick=e=>{e.stopPropagation();archiveSession(s.id,false)};d.appendChild(restore);
  }else{
    const more=document.createElement('button');more.type='button';more.className='session-more';more.title=t('更多操作');more.setAttribute('aria-label',t('更多操作'));
    more.innerHTML=ico('i-more','ico-sm');
    more.addEventListener('click',e=>{e.stopPropagation();const r=more.getBoundingClientRect();showSessionMenu(s,r.left,r.bottom+4)});
    d.appendChild(more);
  }
  d.onclick=()=>{if(Date.now()-sessionDragMovedAt<300)return;selectSession(s.id)};
  d.ondblclick=e=>{e.preventDefault();e.stopPropagation();showRename(s)};
  d.oncontextmenu=e=>{e.preventDefault();e.stopPropagation();showSessionMenu(s,e.clientX,e.clientY)};
  return d
}
function groupCollapsedMap(){try{return JSON.parse(lsGet('win7h.side.collapsedgroups')||'{}')||{}}catch(e){return {}}}
function toggleGroupCollapse(name){
  if(collapsedGroups[name])delete collapsedGroups[name];else collapsedGroups[name]=1;
  lsSet('win7h.side.collapsedgroups',JSON.stringify(collapsedGroups));
  renderSessions();
}
// 侧栏渲染签名：涵盖影响输出的全部输入；与上次一致则跳过整树重建，避免 applyState/sessionsChanged 高频触发重排。
function sessionsSignature(){
  const list=appState.sessions||[];
  const sq=(sessionSearch&&sessionSearch.value||'');
  const wg=((appState.workgroups&&appState.workgroups.groups)||[]).map(g=>g.name+':'+(g.workdir||'')).join(',');
  const cur=(appState.workgroups&&appState.workgroups.current)||'';
  const coll=Object.keys(collapsedGroups).filter(k=>collapsedGroups[k]).sort().join(',');
  const rows=list.map(s=>[s.id,s.title,s.updated,s.group,s.archived?1:0,s.running?1:0,s.isolated?1:0,s.isolated_dir||''].join('|')).join(';');
  return [appState.session_id,sq,wg,cur,defaultGroup,coll,rows].join('\u0001');
}
async function sessionIsolateForm(id,isolated){
  if(!isolated){
    const ok=await openConfirmModal(t('创建隔离工作区'),t('为这个会话创建一个独立 git worktree？\n\n目录在主仓库同级的 .w7h-worktrees 下，本会话的改动不会影响其他会话。'),t('创建'));
    if(!ok)return;
    try{const st=await window.sessionIsolate(id);applyState(st);showToast(t('隔离工作区已创建'))}
    catch(e){showToast(t('创建失败：')+e,true)}
    return
  }
  const ok=await openConfirmModal(t('移除隔离工作区'),t('未提交的改动默认不会被删除。确定移除？'),t('移除'));
  if(!ok)return;
  try{const st=await window.sessionUnisolate(id,false);applyState(st);showToast(t('隔离工作区已移除'))}
  catch(e){
    const force=await openConfirmModal(t('无法移除隔离工作区'),String(e)+'\n\n'+t('强制删除会丢失未提交的改动，确定继续？'),t('强制删除'));
    if(!force)return;
    try{const st=await window.sessionUnisolate(id,true);applyState(st);showToast(t('已强制移除隔离工作区'))}
    catch(e2){showToast(t('移除失败：')+e2,true)}
  }
}
function renderSessions(){
  const sig=sessionsSignature();
  if(sig===lastSessionsSig&&sessionsEl&&sessionsEl.childNodes.length)return;
  lastSessionsSig=sig;
  const list=appState.sessions||[];
  const active=list.filter(s=>!s.archived);
  const archived=list.filter(s=>s.archived);
  const sq=(sessionSearch&&sessionSearch.value||'').trim().toLowerCase();
  const shownActive=sq?active.filter(s=>String(s.title||'').toLowerCase().includes(sq)):active;
  const groups=new Map();
  if(!sq){for(const g of ((appState.workgroups&&appState.workgroups.groups)||[]))if(g.name)groups.set(g.name,[])}
  for(const s of shownActive){
    const g=s.group||'未分组';
    if(!groups.has(g))groups.set(g,[]);
    groups.get(g).push(s);
  }
  const keys=Array.from(groups.keys()).sort((a,b)=>{
    if(a==='未分组')return 1;
    if(b==='未分组')return -1;
    return String(a).localeCompare(String(b),'zh-CN');
  });
  const collapsedMap=collapsedGroups;
  const currentGroup=((appState.workgroups&&appState.workgroups.current)||'')||currentGroupName();
  sessionsEl.textContent='';
  if(keys.length){
    for(const g of keys){
      const items=groups.get(g);
      const wg=(appState.workgroups&&appState.workgroups.groups||[]).find(x=>x.name===g);
      const block=document.createElement('div');
      block.className='groupblock'+(g===currentGroup?' is-current':'')+(collapsedMap[g]?' is-collapsed':'');
      const head=document.createElement('div');head.className='grouphead';
      if(wg){head.title=t('切换到 ')+wg.workdir;head.classList.add('switchable');head.addEventListener('click',()=>switchWorkspaceGroup(g))}
      else if(g==='未分组'){head.title=t('未分组会话')}
      const chev=document.createElement('button');chev.type='button';chev.className='groupchev';
      chev.title=collapsedMap[g]?t('展开分组'):t('折叠分组');chev.setAttribute('aria-label',chev.title);
      chev.innerHTML=ico('i-chevron','ico-sm');
      chev.addEventListener('click',e=>{e.stopPropagation();toggleGroupCollapse(g)});
      head.appendChild(chev);
      const ficon=document.createElement('span');ficon.className='groupicon';ficon.innerHTML=ico('i-folder','ico-sm');head.appendChild(ficon);
      const name=document.createElement('b');name.textContent=g==='未分组'?t('未分组'):g;head.appendChild(name);
      const cnt=document.createElement('span');cnt.className='groupcount';cnt.textContent=items.length;head.appendChild(cnt);
      const add=document.createElement('button');add.type='button';add.className='groupadd';add.title=t('在该分组新建会话');add.setAttribute('aria-label',t('在该分组新建会话'));
      add.innerHTML=ico('i-plus','ico-sm');
      add.addEventListener('click',e=>{e.stopPropagation();newSession(g==='未分组'?'':g)});
      head.appendChild(add);
      block.appendChild(head);
      const itemsBox=document.createElement('div');itemsBox.className='group-items';
      for(const s of items)itemsBox.appendChild(sessionRow(s,false));
      block.appendChild(itemsBox);
      sessionsEl.appendChild(block);
    }
  }else{
    const empty=document.createElement('div');empty.className='side-empty';empty.textContent=sq?t('没有匹配的会话'):t('还没有会话。点上方「新会话」开始。');sessionsEl.appendChild(empty)
  }
  renderGroupOptions(active);
  const cur=list.find(s=>s.id===appState.session_id);
  if(currentView==='chat')$('title').textContent=(cur&&cur.title)||t('会话')
}
function renderGroupOptions(active){
  const names=[];
  // 分组只能在 workgroups 里登记；不要从会话反推，否则删掉的分组会从旧会话里复活。
  for(const g of ((appState.workgroups&&appState.workgroups.groups)||[]))if(g.name&&!names.includes(g.name))names.push(g.name);
  const cur=active&&active.find(s=>s.id===appState.session_id);
  const wanted=(cur&&cur.group)||defaultGroup||'';
  const current=names.includes(wanted)?wanted:'';
  const chip=$('groupChipLabel');if(chip)chip.textContent=current||t('选择分组');
  if($('groupChip'))$('groupChip').title=current?(t('当前分组：')+current):t('选择分组（对应工作目录）');
  const dl=$('groupOptions');if(dl)dl.innerHTML=names.map(g=>`<option value="${esc(g)}"></option>`).join('');
  const rm=$('groupRemoveBtn');if(rm)rm.hidden=!current;
  renderGroupMenu();
}
function currentGroupName(){
  const cur=(appState.sessions||[]).find(s=>s.id===appState.session_id);
  return (cur&&cur.group)||defaultGroup||'';
}
function renderGroupMenu(){
  const box=$('groupMenuList');if(!box)return;
  const q=($('groupSearch')&&$('groupSearch').value||'').trim().toLowerCase();
  // 已删除的分组不能从会话记录里重建（幽灵分组）。
  const groups=((appState.workgroups&&appState.workgroups.groups)||[]).map(g=>Object.assign({},g));
  const current=currentGroupName();
  const shown=groups.filter(g=>!q||String(g.name||'').toLowerCase().includes(q)||String(g.workdir||'').toLowerCase().includes(q));
  box.innerHTML=shown.length?shown.map(g=>`<button type="button" class="groupmenu-item ${g.name===current?'current':''}" data-name="${esc(g.name)}" data-onclick="selectGroupFromMenu()">${ico('i-folder','ico-sm')}<span class="gname">${esc(g.name)}</span><small title="${esc(g.workdir||'')}">${esc(g.workdir||'')}</small>${g.name===current?ico('i-check','ico-sm'):''}</button>`).join(''):'<div class="groupmenu-empty">'+esc(t('没有匹配的分组'))+'</div>';
}
function closeComposerPopups(except){
  if(except!=='attach')closeAttachMenu();
  if(except!=='group')closeGroupMenu();
  if(except!=='perm')closePermMenu();
  if(except!=='runtime')closeRuntimeMenu();
  if(except!=='assist')closeAssist();
  closeNotices();
}
function toggleGroupMenu(){
  const m=$('groupMenu');if(!m)return;
  if(!m.hidden){closeGroupMenu();return}
  closeComposerPopups('group');
  renderGroupMenu();m.hidden=false;
  if($('groupChip'))$('groupChip').classList.add('open');
  const s=$('groupSearch');if(s){s.value='';s.focus()}
}
function closeGroupMenu(){const m=$('groupMenu');if(m)m.hidden=true;if($('groupChip'))$('groupChip').classList.remove('open')}
function selectGroupFromMenu(){return selectGroupByName(this.dataset.name)}
async function selectGroupByName(name){
  closeGroupMenu();
  if(!name)return;
  await switchWorkspaceGroup(name);
}
function newGroupFromMenu(){
  closeGroupMenu();openWorkspaceManager();
  if($('wsGroupDir')&&appState.workdir)$('wsGroupDir').value=appState.workdir;
}
async function pickLocalFolderGroup(){
  closeGroupMenu();
  if(busy){showToast(t('正在生成，先停止当前任务'),true);return}
  try{
    const p=await window.browseWorkDir();
    if(!p)return;
    const parts=String(p).split(/[\\/]+/).filter(Boolean);
    const base=parts.length?parts[parts.length-1]:t('新分组');
    const existing=new Set(((appState.workgroups&&appState.workgroups.groups)||[]).map(g=>g.name));
    let name=base,n=2;
    while(existing.has(name)){name=base+' '+n;n++}
    await window.workGroupAdd(name,p);
    const st=await window.workGroupSwitch(name);
    defaultGroup=name;lsSet('win7h.default.group',name);
    applyState(st);renderHistory(st.history);refreshIdleTelemetry();
    showToast(t('已新建分组：')+name+' · '+p);
  }catch(e){showToast(t('选择文件夹失败：')+e,true)}
}
function hideSessionMenu(){if(sessionMenu)sessionMenu.hidden=true}
const textCtxMenu=$('textCtxMenu');
function hideTextCtxMenu(){if(textCtxMenu){textCtxMenu.hidden=true;textCtxMenu.textContent=''}}
function showTextCtxMenu(items,x,y){
  if(!textCtxMenu||!items||!items.length)return;
  hideSessionMenu();
  textCtxMenu.textContent='';
  items.forEach(it=>{
    const b=document.createElement('button');
    b.type='button';
    b.setAttribute('role','menuitem');
    b.textContent=it.label;
    if(it.disabled)b.disabled=true;
    b.addEventListener('mousedown',e=>e.preventDefault());
    b.addEventListener('click',e=>{
      e.stopPropagation();
      hideTextCtxMenu();
      if(!it.disabled&&typeof it.run==='function')it.run();
    });
    textCtxMenu.appendChild(b);
  });
  textCtxMenu.hidden=false;
  const w=textCtxMenu.offsetWidth||150,h=textCtxMenu.offsetHeight||44;
  textCtxMenu.style.left=Math.max(8,Math.min(x,innerWidth-w-8))+'px';
  textCtxMenu.style.top=Math.max(8,Math.min(y,innerHeight-h-8))+'px';
}
function isEditableTextInput(el){
  if(!el||!el.tagName)return false;
  const tag=el.tagName.toLowerCase();
  if(tag==='textarea')return true;
  if(tag!=='input')return false;
  const ty=String(el.type||'text').toLowerCase();
  return ty==='text'||ty==='search'||ty==='url'||ty==='email'||ty==='tel'||ty==='number'||ty==='password';
}
function readSelectionText(){
  try{return String((typeof getSelection==='function'&&getSelection().toString())||'')}catch(e){return ''}
}
function pasteIntoInput(el,start,end){
  if(!el)return;
  try{el.focus({preventScroll:true})}catch(e){try{el.focus()}catch(_){}}
  const insertText=txt=>{
    try{
      if(typeof el.setRangeText==='function'){
        el.setRangeText(txt,start,end,'end');
      }else{
        const v=String(el.value||'');
        el.value=v.slice(0,start)+txt+v.slice(end);
      }
      el.dispatchEvent(new Event('input',{bubbles:true}));
      return true;
    }catch(e){return false}
  };
  const fallback=()=>{
    try{
      if(typeof el.setSelectionRange==='function')el.setSelectionRange(start,end);
      if(document.execCommand&&document.execCommand('paste'))return;
    }catch(e){}
    showToast(t('请使用 Ctrl+V 粘贴'));
  };
  try{
    if(navigator.clipboard&&navigator.clipboard.readText){
      navigator.clipboard.readText().then(txt=>{
        if(!insertText(String(txt==null?'':txt)))fallback();
      },fallback);
      return;
    }
  }catch(e){}
  fallback();
}
function showSessionMenu(s,x,y){hideTextCtxMenu();sessionMenu.textContent='';const head=document.createElement('div');head.className='ctxhead';head.textContent=s.title||t('新会话');sessionMenu.appendChild(head);const rename=document.createElement('button');rename.textContent=t('重命名');rename.onclick=e=>{e.stopPropagation();hideSessionMenu();showRename(s)};sessionMenu.appendChild(rename);const grp=document.createElement('button');grp.textContent=t('移动到分组…');grp.onclick=e=>{e.stopPropagation();hideSessionMenu();showGroup(s)};sessionMenu.appendChild(grp);const b=document.createElement('button');b.textContent=s.archived?t('恢复会话'):t('归档会话');b.onclick=e=>{e.stopPropagation();archiveSession(s.id,!s.archived)};sessionMenu.appendChild(b);const exp=document.createElement('button');exp.textContent=t('导出 Markdown');exp.onclick=e=>{e.stopPropagation();exportSessionById(s.id)};sessionMenu.appendChild(exp);const iso=document.createElement('button');iso.textContent=s.isolated?t('移除隔离工作区…'):t('创建隔离工作区…');iso.onclick=e=>{e.stopPropagation();hideSessionMenu();sessionIsolateForm(s.id,!!s.isolated)};sessionMenu.appendChild(iso);if(s.isolated){const od=document.createElement('button');od.textContent=t('打开隔离目录');od.onclick=e=>{e.stopPropagation();hideSessionMenu();window.openPath(s.isolated_dir).catch(err=>showToast(t('打开目录失败：')+err,true))};sessionMenu.appendChild(od)}const del=document.createElement('button');del.className='danger';del.textContent=t('删除会话');del.onclick=e=>{e.stopPropagation();hideSessionMenu();showDelete(s)};sessionMenu.appendChild(del);sessionMenu.hidden=false;const w=sessionMenu.offsetWidth||170,h=sessionMenu.offsetHeight||48;sessionMenu.style.left=Math.max(8,Math.min(x,innerWidth-w-8))+'px';sessionMenu.style.top=Math.max(8,Math.min(y,innerHeight-h-8))+'px'}
let renameID='';
function showRename(s){renameID=s.id;const modal=$('renameModal'),input=$('renameInput'),err=$('renameError');if(!modal||!input)return;input.value=s.title||'';if(err)err.textContent='';modal.classList.add('on');focusModal('renameModal','#renameInput');setTimeout(()=>{try{input.select()}catch(e){}},40)}
function closeRename(){const modal=$('renameModal');if(modal)modal.classList.remove('on');renameID='';releaseModalFocus()}
async function submitRename(){if(!renameID)return;const input=$('renameInput'),err=$('renameError');const title=input?input.value.trim():'';if(!title){if(err)err.textContent=t('会话名称不能为空');return}try{const st=await window.sessionRename(renameID,title);closeRename();applyState(st)}catch(e){if(err)err.textContent=t('重命名失败：')+e}}
let deleteID='';
function showDelete(s){deleteID=s.id;const modal=$('deleteModal'),text=$('deleteText');if(!modal)return;if(text)text.textContent=t('确定删除“{title}”？此操作不可撤销。',{title:s.title||t('新会话')});modal.classList.add('on');focusModal('deleteModal','.danger')}
function closeDelete(){const modal=$('deleteModal');if(modal)modal.classList.remove('on');deleteID='';releaseModalFocus()}
const SHORTCUTS=[
 ['Ctrl+K','命令面板 / 页面跳转'],
 ['Ctrl+N','新建会话'],
 ['Ctrl+S','立即保存设置'],
 ['Ctrl+B','收起 / 展开左侧栏'],
 ['Ctrl+,','打开设置'],
 ['Ctrl+F','对话内查找'],
 ['Enter','发送消息（可在外观与交互里改为 Ctrl+Enter）'],
 ['Shift+Enter','换行'],
 ['↑ / ↓','在命令面板与联想列表中选择'],
 ['Esc','关闭弹窗 / 浮层 / 菜单'],
 ['F11','全屏 / 窗口切换'],
 ['?','打开快捷键帮助']
];
function renderShortcutList(){
 const box=$('shortcutList');if(!box)return;
 box.innerHTML=SHORTCUTS.map(x=>`<div class="shortcut-row"><kbd>${esc(x[0])}</kbd><span>${esc(t(x[1]))}</span></div>`).join('');
}
function openShortcutHelp(){
 renderShortcutList();
 const m=$('shortcutModal');if(!m)return;
 m.classList.add('on');focusModal('shortcutModal','.actions-right button');
}
function closeShortcutHelp(){
 const m=$('shortcutModal');if(m)m.classList.remove('on');
 releaseModalFocus();
}
async function submitDelete(){if(!deleteID)return;const deleted=deleteID,before=appState.session_id;try{const st=await window.sessionDelete(deleted);sessionDrafts.delete(deleted);closeDelete();applyState(st);if(st.session_id!==before){renderHistory(st.history||[]);showView('chat')}else if(currentView==='settings'){renderSettings()}}catch(e){const text=$('deleteText');if(text)text.textContent=t('删除失败：')+e}}
async function restoreAllArchived(){try{const st=await window.sessionRestoreAll();applyState(st);if(currentView==='settings')renderSettings()}catch(e){if(currentView==='chat')addMsg('WIN7 Harness',t('恢复失败：')+e,'error')}}

// ── 工作目录分组 ──
function showGroup(s){
  groupID=s&&s.id||'';
  const title=$('groupTitle'),name=$('groupInput'),dir=$('groupDirInput'),err=$('groupError');
  if(title)title.textContent=(s&&s.group)?t('调整分组'):t('移动到分组');
  if(name)name.value=(s&&s.group)||defaultGroup||'';
  if(dir)dir.value='';
  if(err)err.textContent='';
  const modal=$('groupModal');if(!modal)return;
  modal.classList.add('on');focusModal('groupModal','#groupInput');
  renderGroupOptions(appState.sessions&&appState.sessions.filter(x=>!x.archived)||[]);
}
function closeGroup(){const m=$('groupModal');if(m)m.classList.remove('on');groupID='';releaseModalFocus()}
async function pickGroupDir(){try{const p=await window.browseWorkDir();if(p&&$('groupDirInput'))$('groupDirInput').value=p}catch(e){const err=$('groupError');if(err)err.textContent=t('选择目录失败：')+e}}
async function submitGroup(){
  const name=($('groupInput')&&$('groupInput').value||'').trim();
  const dir=($('groupDirInput')&&$('groupDirInput').value||'').trim();
  const err=$('groupError');
  if(!name){if(err)err.textContent=t('请填写分组名');return}
  const id=groupID||appState.session_id;
  if(!id){if(err)err.textContent=t('当前没有会话');return}
  try{
    if(dir)await window.workGroupAdd(name,dir);
    const st=await window.sessionGroup(id,name);
    defaultGroup=name;lsSet('win7h.default.group',name);
    applyState(st);closeGroup();showToast(t('已加入分组：')+name);
  }catch(e){if(err)err.textContent=t('保存失败：')+e}
}
async function clearGroup(){
  const id=groupID||appState.session_id;if(!id){closeGroup();return}
  try{const st=await window.sessionGroup(id,'');applyState(st);closeGroup();showToast(t('已移出分组'))}catch(e){const err=$('groupError');if(err)err.textContent=t('移出失败：')+e}
}
async function removeGroup(){
  const name=($('groupInput')&&$('groupInput').value||'').trim();if(!name)return;
  if(!await openConfirmModal(t('删除分组'),t('删除「{name}」后，该分组下的会话会变成未分组；此操作不会删除会话。',{name}),t('确认删除')))return;
  try{
    const st=await window.workGroupRemove(name);
    if(defaultGroup===name){defaultGroup='';lsSet('win7h.default.group','')}
    applyState(st);closeGroup();showToast(t('已删除分组：')+name);
  }catch(e){const err=$('groupError');if(err)err.textContent=t('删除失败：')+e}
}
// ── 审批模式选择器：与分组 / 模型选择器共用「图标 + 文字 + 下拉箭头」胶囊与浮层 ──
function applyPermChip(){
  const m=(appSettings&&appSettings.perm_mode)||'ask',lab=$('permChipLabel'),chip=$('permChip');
  if(lab)lab.textContent=t(permLabel(m));
  if(chip){chip.title=t('审批模式：')+t(permLabel(m))+t('（右键打开权限设置）');chip.setAttribute('aria-label',t('审批模式：')+t(permLabel(m)))}
  const menu=$('permMenu');if(menu&&!menu.hidden)renderPermMenu();
}
function renderPermMenu(){
  const m=(appSettings&&appSettings.perm_mode)||'ask';
  document.querySelectorAll('#permMenu [data-mode]').forEach(b=>{
    const on=b.dataset.mode===m;
    b.classList.toggle('current',on);
    b.setAttribute('aria-checked',on?'true':'false');
  });
}
function togglePermMenu(){
  const m=$('permMenu');if(!m)return;
  if(!m.hidden){closePermMenu();return}
  closeComposerPopups('perm');
  renderPermMenu();m.hidden=false;
  const c=$('permChip');if(c){c.classList.add('open');c.setAttribute('aria-expanded','true')}
}
function closePermMenu(){
  const m=$('permMenu');if(m)m.hidden=true;
  const c=$('permChip');if(c){c.classList.remove('open');c.setAttribute('aria-expanded','false')}
}
function selectPermFromMenu(){return choosePermMode(this.dataset.mode)}
function openPermSettingsFromMenu(){closePermMenu();openSettingsTab('perm')}
async function choosePermMode(mode){
  closePermMenu();
  if(busy)return;
  if(['ask','auto','plan'].indexOf(mode)<0)return;
  const cur=(appSettings&&appSettings.perm_mode)||'ask';
  if(mode===cur)return;
  try{
    const r=await window.setPermMode(mode)||{};
    appSettings.perm_mode=r.perm_mode||mode;
    applyPermChip();
    const sel=$('s_permmode');if(sel)sel.value=appSettings.perm_mode;
    showToast(t('权限：')+t(permLabel(appSettings.perm_mode)));
  }catch(e){showToast(t('切换权限失败：')+e,true)}
}
// ── 工作区分组管理 ──
function openWorkspaceManager(){
  const m=$('workspaceModal');if(!m)return;
  resetWorkspaceForm();renderWorkspaceManager();
  m.classList.add('on');focusModal('workspaceModal','#wsGroupName');
}
function closeWorkspaceManager(){const m=$('workspaceModal');if(m)m.classList.remove('on');releaseModalFocus()}
function resetWorkspaceForm(){
  const n=$('wsGroupName'),d=$('wsGroupDir'),e=$('wsGroupError');
  if(n)n.value='';if(d)d.value='';if(e)e.textContent='';
}
function renderWorkspaceManager(){
  const box=$('workspaceGroupList');if(!box)return;
  const groups=((appState.workgroups&&appState.workgroups.groups)||[]);
  if(!groups.length){box.innerHTML='<p class="help">'+esc(t('还没有分组。在下方填分组名并选择工作目录。'))+'</p>';return}
  box.innerHTML=groups.map(g=>`<div class="wsgrouprow ${g.current?'current':''}"><div class="wsgroupmeta"><b>${esc(g.name)}${g.current?' · '+esc(t('当前')):''}</b><small title="${esc(g.workdir)}">${esc(g.workdir)}</small></div><div class="wsgroupactions"><button data-name="${esc(g.name)}" data-onclick="switchWorkspaceFromButton()">${esc(t('切换'))}</button><button data-name="${esc(g.name)}" data-dir="${esc(g.workdir)}" data-onclick="editWorkspaceFromButton()">${esc(t('编辑'))}</button><button class="danger" data-name="${esc(g.name)}" data-onclick="removeWorkspaceFromButton()">${esc(t('删除'))}</button></div></div>`).join('');
}
function refreshWorkspaceIfVisible(){if(currentView==='settings'&&settingsTab==='workspace')renderWorkspace()}
async function pickWorkspaceDir(){try{const p=await window.browseWorkDir();if(p&&$('wsGroupDir'))$('wsGroupDir').value=p}catch(e){const err=$('wsGroupError');if(err)err.textContent=t('选择目录失败：')+e}}
async function saveWorkspaceGroup(){
  const name=($('wsGroupName')&&$('wsGroupName').value||'').trim();
  const dir=($('wsGroupDir')&&$('wsGroupDir').value||'').trim();
  const err=$('wsGroupError');
  if(!name){if(err)err.textContent=t('请填写分组名');return}
  if(!dir){if(err)err.textContent=t('请选择工作目录');return}
  try{
    const wasCurrent=((appState.workgroups&&appState.workgroups.current)||'')===name;
    const existed=((appState.workgroups&&appState.workgroups.groups)||[]).some(g=>g.name===name);
    const st=await window.workGroupAdd(name,dir);
    applyState(st);renderWorkspaceManager();resetWorkspaceForm();refreshWorkspaceIfVisible();showToast(t('已保存分组：')+name);
    // 新分组直接切过去；改当前分组目录时也立刻切，避免"界面改了、实际还在旧目录"。
    if(!busy&&appState.session_id&&(!existed||(wasCurrent&&appState.workdir!==dir)))await switchWorkspaceGroup(name);
  }catch(e){if(err)err.textContent=t('保存失败：')+e}
}
function switchWorkspaceFromButton(){return switchWorkspaceGroup(this.dataset.name)}
async function switchWorkspaceGroup(name){
  if(busy){showToast(t('正在生成，先停止当前任务'),true);return}
  if(!name)return;
  try{
    const st=await window.workGroupSwitch(name);
    defaultGroup=name;lsSet('win7h.default.group',name);
    applyState(st);renderHistory(st.history);renderWorkspaceManager();refreshWorkspaceIfVisible();refreshIdleTelemetry();
    showToast(t('已切换到 ')+name+' · '+(appState.workdir||''));
  }catch(e){showToast(t('切换失败：')+e,true)}
}
function editWorkspaceFromButton(){
  if($('wsGroupName'))$('wsGroupName').value=this.dataset.name||'';
  if($('wsGroupDir'))$('wsGroupDir').value=this.dataset.dir||'';
  const e=$('wsGroupError');if(e)e.textContent='';
}
async function removeWorkspaceFromButton(){
  const name=this.dataset.name||'';if(!name)return;
  if(!await openConfirmModal(t('删除分组'),t('删除「{name}」后，该分组下的会话会变成未分组；此操作不会删除会话。',{name}),t('确认删除')))return;
  try{
    const st=await window.workGroupRemove(name);
    if(defaultGroup===name){defaultGroup='';lsSet('win7h.default.group','')}
    applyState(st);renderWorkspaceManager();refreshWorkspaceIfVisible();showToast(t('已删除分组：')+name);
  }catch(e){const err=$('wsGroupError');if(err)err.textContent=t('删除失败：')+e}
}
// ── 任务看板 ──
function startTaskPolling(){
  if(taskTimer)return;
  taskPollCounter=0;
  refreshTaskBoard();
  // vm-mode 下放宽到 3s，常规 1.5s；仅在 busy 期间运行（setBusy(false) 会 stopTaskPolling）。
  const interval=document.body.classList.contains('vm-mode')?3000:1500;
  taskTimer=setInterval(taskPollTick,interval);
}
function taskPollTick(){
  taskPollCounter++;
  if(document.hidden)return; // 窗口最小化/不可见时跳过本次后端读取
  if(!taskPanelOpen&&(taskPollCounter%2!==0))return; // 看板未打开时隔次刷新角标即可
  refreshTaskBoard();
}
function stopTaskPolling(){if(taskTimer){clearInterval(taskTimer);taskTimer=null}}
async function refreshTaskBoard(){
  if(typeof window.taskBoard!=='function')return;
  try{renderTaskBoard(await window.taskBoard()||{})}catch(e){}
}
function toggleTaskPanel(force){
  const open=(force===false)?false:(force===true?true:!taskPanelOpen);
  if(open&&filePreviewOpen)closeFilePreview();
  taskPanelOpen=open;
  const p=$('taskPanel');if(p)p.hidden=!open;
  if(open)refreshTaskBoard();
}
function renderTaskBoard(d){
  taskData=d||{};
  const todos=d.todos||[];
  const total=d.total||0, done=d.done||0;
  const active=!!(d.phase||d.goal_run||d.running);
  const remaining=Math.max(0,total-done);
  const badge=$('taskBadge');
  if(badge){
    badge.hidden=!active&&remaining===0;
    badge.textContent=remaining>0?(remaining>9?'9+':String(remaining)):'•';
  }
  if(!taskPanelOpen)return;
  const body=$('taskPanelBody');if(!body)return;
  let html='';
  if(total>0||active){
    html+=`<div class="task-summary">${esc(t('{done}/{total} 已完成',{done,total}))}${d.running?t(' · {n} 个子任务在跑',{n:d.running}):''}</div>`;
    if(total>0)html+=`<progress class="task-progress" value="${done}" max="${total}"></progress>`;
  }
  if(d.phase)html+=`<div class="task-summary">${esc(t('当前：'))}${esc(d.phase)}</div>`;
  if(d.goal_run)html+=`<div class="task-summary">${esc(t('目标收敛：'))}${esc(d.goal_run)}</div>`;
  if(todos.length){
    html+=todos.map(t=>{
      const st=(t.status==='done'||t.status==='doing')?t.status:'pending';
      const icon=st==='done'?ico('i-check','ico-sm'):st==='doing'?ico('i-spin','ico-sm ico-spin'):ico('i-clock','ico-sm');
      return `<div class="task-todo ${st}"><span class="tstate">${icon}</span><span>${esc(t.text)}</span></div>`;
    }).join('');
  }else if(!active){
    html='<p class="task-empty">'+esc(t('当前没有任务清单。多步骤任务会让模型用 todo_write 列出计划，进度会实时显示在这里。'))+'</p>';
  }
  if(d.goal&&d.goal.summary)html+=`<div class="task-goal">${esc(d.goal.summary)}</div>`;
  body.innerHTML=html;
}
// toast：右下角、可多行、点击可关闭；失败用语义色。
function showToast(text,bad){
  const el=document.createElement('div');
  el.className='toast'+(bad?' bad':'');
  el.textContent=text;
  el.setAttribute('role',bad?'alert':'status');
  // 贴在输入框上方，而不是覆盖输入框或贴视口最底部。
  const comp=document.querySelector('.composer');
  if(comp){const r=comp.getBoundingClientRect();if(r.height>0&&r.top>0)el.style.bottom=(innerHeight-r.top+8)+'px'}
  el.onclick=()=>{el.classList.remove('on');setTimeout(()=>el.remove(),220)};
  document.body.appendChild(el);
  setTimeout(()=>el.classList.add('on'),10);
  const life=bad?5200:2800;
  setTimeout(()=>{el.classList.remove('on');setTimeout(()=>el.remove(),220)},life)
}
async function exportSessionById(id){hideSessionMenu();try{const path=await window.sessionExport(id);if(path)showToast(t('已导出：')+path)}catch(e){showToast(t('导出失败：')+e,true)}}

// ── 通知中心：复用设置页的通知数据，铃铛只做入口和未读角标 ──
function noticeSignature(n){
  const d=n||{};
  return JSON.stringify([d.startup||'',d.config_error||'',(d.crashes||[]).map(x=>x.name).join(','),(d.task_failures||[]).map(x=>x.id).join(','),updateInfo&&updateInfo.newer?updateInfo.version||'':'' ]);
}
function noticeCount(n){
  const d=n||{};
  return (d.startup?1:0)+(d.config_error?1:0)+(updateInfo&&updateInfo.newer?1:0)+(d.crashes||[]).length+(d.task_failures||[]).length;
}
async function refreshBell(){
  if(typeof window.notices!=='function')return;
  try{noticeData=await window.notices()||{}}catch(e){return}
  const badge=$('bellBadge');if(!badge)return;
  const seen=lsGet('win7h.notice.seen')===noticeSignature(noticeData);
  const n=noticeCount(noticeData);
  badge.hidden=seen||n===0;
  badge.textContent=n>9?'9+':String(n);
  if(noticePopOpen)renderNoticePop();
}
function noticeRows(){
  const d=noticeData||{},rows=[];
  if(d.startup)rows.push({icon:'i-alert',text:t('启动恢复：')+d.startup});
  if(d.config_error)rows.push({icon:'i-alert',text:t('配置错误：')+d.config_error});
  if(updateInfo&&updateInfo.newer)rows.push({icon:'i-refresh',text:t('发现新版本 {v}，可在通知页下载',{v:updateInfo.version||''})});
  for(const c of (d.crashes||[]))rows.push({icon:'i-alert',text:t('异常报告：')+c.name+' · '+c.mod});
  for(const tf of (d.task_failures||[]))rows.push({icon:'i-clock',text:t('后台任务')+t(taskStatusLabel(tf.status))+t('：')+tf.title+' · '+tf.started});
  return rows;
}
function renderNoticePop(){
  const p=$('noticePop');if(!p)return;
  const rows=noticeRows();
  const body=rows.length?rows.map(r=>`<button class="notice-row" data-onclick="openNoticeSettings()">${ico(r.icon,'ico-sm')}<span>${esc(r.text)}</span></button>`).join(''):'<p class="notice-empty">'+esc(t('没有未处理的通知。更新、异常报告和诊断包都在通知页。'))+'</p>';
  p.innerHTML='<h4>'+esc(t('通知'))+'</h4>'+body+'<div class="notice-foot"><button data-onclick="openNoticeSettings()">'+esc(t('打开通知页'))+'</button><button data-onclick="closeNotices()">'+esc(t('关闭'))+'</button></div>';
}
async function toggleNotices(){
  const p=$('noticePop');if(!p)return;
  if(noticePopOpen){closeNotices();return}
  await refreshBell();
  noticePopOpen=true;p.hidden=false;renderNoticePop();
  const scrim=$('noticeScrim');if(scrim)scrim.hidden=false;
  lsSet('win7h.notice.seen',noticeSignature(noticeData||{}));
  const badge=$('bellBadge');if(badge)badge.hidden=true;
}
function closeNotices(){const p=$('noticePop');if(p)p.hidden=true;const scrim=$('noticeScrim');if(scrim)scrim.hidden=true;noticePopOpen=false}
function openNoticeSettings(){closeNotices();openSettingsTab('notices')}
function sessionByID(id){return (appState.sessions||[]).find(s=>s.id===id)}
function deleteSessionByID(id){const s=sessionByID(id);if(s)showDelete(s)}
function sessionManagerSearchChanged(v){sessionManagerQuery=v||'';renderSessionManager();const el=$('sessionManagerSearch');if(el){el.focus();try{el.setSelectionRange(el.value.length,el.value.length)}catch(e){}}}
function renderSessionManager(){const c=sectionTarget('sessionManagerContent');if(!c)return;const archived=(appState.sessions||[]).filter(s=>s.archived);const q=sessionManagerQuery.trim().toLowerCase();const shown=archived.filter(s=>!q||String(s.title||'').toLowerCase().includes(q));const rows=shown.map(s=>{const when=s.updated?new Date(s.updated).toLocaleString():'';return `<div class="session-manager-row"><div class="session-manager-meta"><b>${esc(s.title||t('新会话'))}</b><span>${esc(when)}</span></div><div class="session-manager-actions"><button data-id="${esc(s.id)}" data-onclick="archiveSessionFromButton()">${esc(t('恢复'))}</button><button data-id="${esc(s.id)}" data-onclick="exportSessionFromButton()">${esc(t('导出'))}</button><button class="danger" data-id="${esc(s.id)}" data-onclick="deleteSessionFromButton()">${esc(t('删除'))}</button></div></div>`}).join('');c.innerHTML=`<div class="settings-card"><h2>${esc(t('会话归档'))} <small>${esc(t('{n} 个',{n:archived.length}))}</small></h2><div class="session-manager-tools"><input id="sessionManagerSearch" type="search" placeholder="${esc(t('搜索已归档会话'))}" value="${esc(sessionManagerQuery)}" data-oninput="sessionManagerSearchChanged(this.value)"><button data-onclick="restoreAllFromButton()" ${archived.length?'':'disabled'}>${esc(t('全部恢复'))}</button></div><div class="session-manager-list">${rows||'<div class="archive-empty">'+esc(t('没有匹配的已归档会话'))+'</div>'}</div></div>`}
function archiveSessionFromButton(){return archiveSession(this.dataset.id,false)}
function exportSessionFromButton(){return exportSessionById(this.dataset.id)}
function deleteSessionFromButton(){return deleteSessionByID(this.dataset.id)}
function restoreAllFromButton(){return restoreAllArchived()}
async function archiveSession(id,archived){hideSessionMenu();const before=appState.session_id;try{const st=await window.sessionArchive(id,archived);applyState(st);if(st.session_id!==before){renderHistory(st.history||[]);showView('chat')}else if(currentView==='settings'){renderSettings()}}catch(e){if(currentView==='chat')addMsg('WIN7 Harness',t('归档失败：')+e,'error');else setMsg(t('归档失败：')+e,'bad')}}const sessionDrafts=new Map();
const SESSION_DRAFT_LIMIT=20;
function saveSessionDraft(sid){
  if(!sid||!input)return;
  const text=input.value||'';
  const list=mentions.map(m=>Object.assign({},m));
  sessionDrafts.delete(sid);
  if(!text&&!list.length)return;
  sessionDrafts.set(sid,{text,mentions:list});
  while(sessionDrafts.size>SESSION_DRAFT_LIMIT){
    const oldest=sessionDrafts.keys().next().value;
    sessionDrafts.delete(oldest);
  }
}
function restoreSessionDraft(sid){
  if(!input)return;
  const d=(sid&&sessionDrafts.get(sid))||null;
  input.value=d?d.text:'';
  mentions=d&&Array.isArray(d.mentions)?d.mentions.map(m=>Object.assign({},m)):[];
  sentHistoryIdx=-1;
  if(typeof cancelEditResend==='function')cancelEditResend();
  if(typeof closeAssist==='function')closeAssist();
  renderMentions();
  autoGrowInput();
}
function applyState(st){
  const prevWD=appState&&appState.workdir;
  const prevSID=appState&&appState.session_id;
  if(st&&st.session_id&&attachSessionID&&st.session_id!==attachSessionID)clearAttachments();
  if(st&&st.session_id)attachSessionID=st.session_id;
  if(prevSID&&st&&st.session_id&&prevSID!==st.session_id){
    saveSessionDraft(prevSID);
    appState=st||{};
    restoreSessionDraft(st.session_id);
  }else{
    appState=st||{};
  }
  if(appState.history_has_more===undefined)appState.history_has_more=false;
  if($('sideWork')){const p=String(appState.workdir||'').replace(/[\\/]+$/,'');$('sideWork').textContent=p?p.split(/[\\/]/).pop():t('未设置工作区');$('sideWork').title=appState.workdir||t('点击设置工作区')}
  applyPermChip();
  if(prevWD&&appState.workdir!==prevWD){contextCache=null;closeAssist()}
  populateRuntime();renderSessions();setBusy(!!appState.running);
  if(st&&Object.prototype.hasOwnProperty.call(st,'steer_queue_items')){
    setSteerQueueState(st.steer_queue_items||[],!!st.steer_queue_paused);
  }else if(prevSID&&prevSID!==appState.session_id){
    setSteerQueueState([],false);
  }
}
function permLabel(m){return m==='auto'?'自动执行':m==='plan'?'只读计划':'每次确认'}
function appendToolDetail(card,detail){
  if(!detail)return;
  const body=card.querySelector('.tbody')||card;
  if(isUnifiedDiff(detail)){
    const d=document.createElement('div');d.className='tdiff';renderUnifiedDiffInto(d,detail);body.appendChild(d);return
  }
  const d=document.createElement('div');d.className='tdetail';d.textContent=detail;body.appendChild(d);
}
function addHistoryTool(t,key){const row=document.createElement('div');row.className='msg toolmsg';const av=document.createElement('div');av.className='avatar bot';const bubble=document.createElement('div');bubble.className='bubble';const card=toolCard(t,t.name,t.args||'',false,key);appendToolDetail(card,t.detail);bubble.appendChild(card);appendToolArtifactChips(card,t.name,t.args||'',t.detail||'',t.images||[],!!t.err);row.appendChild(av);row.appendChild(bubble);chat.appendChild(row)}
async function loadOlderHistory(){
  if(historyLoadingOlder)return;
  if(!appState||!appState.session_id)return;
  const sid=appState.session_id;
  const before=Number(appState.history_start||0);
  if(before<=0){appState.history_has_more=false;renderHistory(appState.history||[],true);return}
  historyLoadingOlder=true;
  try{
    const st=await window.sessionHistory(sid,before,120)||{};
    if(!appState||appState.session_id!==sid)return;
    const older=Array.isArray(st.history)?st.history:[];
    appState.history=older.concat(appState.history||[]);
    appState.history_start=Number(st.history_start||0);
    appState.history_has_more=!!st.history_has_more;
    appState.history_user_offset=Number(st.history_user_offset||0);
    historyLimit=Math.max(historyLimit,appState.history.length);
    renderHistory(appState.history,true);
  }catch(e){showToast(t('加载更早消息失败：')+e,true)}
  finally{historyLoadingOlder=false}
}
function renderHistory(hist,keepScroll){
  const oldH=chat.scrollHeight,oldT=chat.scrollTop;
  chat.textContent='';resetAssistant();lastToolCard=null;lastImageToolCard=null;activeTurnId='';autoScroll=true;
  const list=hist||[];const paged=!!(hist&&hist===appState.history);const start=Math.max(0,list.length-historyLimit);
  if(paged&&appState.history_has_more){
    const btn=document.createElement('button');btn.className='older-btn';btn.textContent=t('加载更早消息');btn.onclick=()=>{loadOlderHistory()};chat.appendChild(btn)
  }else if(start>0){
    const btn=document.createElement('button');btn.className='older-btn';btn.textContent=t('显示更早 {n} 条',{n:start});btn.onclick=()=>{historyLimit+=100;renderHistory(list,true)};chat.appendChild(btn)
  }
  let uIdx;
  if(paged){uIdx=Number(appState.history_user_offset||0)}
  else{let n=0;for(let k=0;k<start;k++){if(list[k].role==='user'||list[k].role==='你')n++}uIdx=n}
  let lastAstIdx=-1;
  for(let k=start;k<list.length;k++){if(list[k].role!=='user'&&list[k].role!=='你'&&String(list[k].text||'').trim())lastAstIdx=k}
  for(let i=start;i<list.length;i++){
    const m=list[i];
    const isUser=m.role==='user'||m.role==='你';
    const hasText=String(m.text||'').trim();
    const hasTools=!!(m.tools&&m.tools.length>0);
    const hasImages=!!(m.images&&m.images.length>0);
    // 纯工具轮次（无正文、无思考、无图片、只有工具）不制造空气泡，直接按序渲染工具卡；
    // 有前导正文/思考时仍走「正文 → 工具卡」的原时序。
    if(!isUser&&!hasText&&!m.reasoning&&!hasImages&&hasTools){
      for(let ti=0;ti<m.tools.length;ti++)addHistoryTool(m.tools[ti],appState.session_id+':'+i+':'+ti);
      continue;
    }
    if(isUser&&m.steer){
      // 刷新回放：与实时流一致，在插话气泡前补画静态分界线（前一条为 assistant 回复或上一次插话）。
      const prev=i>0?list[i-1]:null;
      const prevIsUser=!!(prev&&(prev.role==='user'||prev.role==='你'));
      if(prev&&(!prevIsUser||prev.steer)){chat.appendChild(steerDividerEl())}
    }
    const a=addMsg(m.role||'WIN7 Harness',m.text||'');
    if(hasImages){
      const imgSpecs=m.images.map(sp=>Object.assign({},sp,{session_id:sp.session_id||appState.session_id||''}));
      renderChatMediaChips(a.root.querySelector('.bubble'),imgSpecs,[]);
    }
    if(isUser&&m.steer)markSteerUser(a);
    if(!isUser&&m.interrupted)markInterrupted(a);
    if(m.reasoning){const r=ensureReasoning(a);r.open=false;a.reasonChars=m.reasoning.length;setReasonLabel(a,t('思考过程 · {n} 字',{n:fmtNum(m.reasoning.length)}));a.reasonText.textContent=m.reasoning}
    for(let ti=0;ti<(m.tools||[]).length;ti++)addHistoryTool(m.tools[ti],appState.session_id+':'+i+':'+ti)
    if(isUser){
      addUserMsgActions(a,m.text||'',uIdx++,false);
    }else if(hasText){
      addMsgActions(a,i===lastAstIdx);
    }
  }
  syncLastUserMsg();
  setEmpty(list.length===0);
  if(keepScroll)chat.scrollTop=chat.scrollHeight-oldH+oldT;else chat.scrollTop=chat.scrollHeight;
  syncScrollBottomBtn();
  return list.length>0
}
function restoreSessionLive(st){
  if(!st)return;
  activeTurnId=st.running?(st.turn_id||appState.turn_id||''):'';
  if(st.running){
    if(st.live_reasoning||st.live_content){
      const a=ensureAssistant();
      clearThinking(a);
      if(st.live_reasoning){
        ensureReasoning(a);
        a.reasonText.textContent=st.live_reasoning;
        a.reasonChars=String(st.live_reasoning).length;
        setReasonLabel(a,st.live_content?t('思考过程 · {n} 字',{n:fmtNum(a.reasonChars)}):t('思考中…'));
      }
      if(st.live_content){
        a.mdRaw=st.live_content;
        renderMarkdownStreamingAndFollow(a);
      }
    }else{
      ensureAssistant();
    }
    setStatus(st.live_status?t(st.live_status):t('思考中…'));
    scroll();
    return;
  }
  if(st.last_error){
    addErrorRetryAction(addMsg('WIN7 Harness',st.last_error,'error'));
    setStatus(t('出错'));
    return;
  }
  setStatus(st.ready?t('就绪'):t('模型未配置'));
}
function esc(s){return String(s==null?'':s).replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]))}
function selOpts(list,cur){return (list||[]).map(x=>'<option value="'+esc(x[0])+'"'+(x[0]===cur?' selected':'')+'>'+esc(x[1])+'</option>').join('')}
function presetOpts(list,cur){const vals=(list||[]).map(x=>[String(x[0]),x[1]]);const c=cur==null?'':String(cur);if(c!==''&&!vals.some(x=>x[0]===c))vals.push([c,t('当前值 ')+c]);return selOpts(vals,c)}
function setMsg(text,cls){const el=$('settingsMsg');if(!el)return;el.textContent=text||'';el.className='settings-foot settings-headmsg'+(cls?' '+cls:'')}
// ── 声明式 JSON 主题（<DataDir>/themes/*.json）与三色自定义 ──
const CUSTOM_THEME_KEY='win7h.theme.custom';
const CUSTOM_VARS=['--surface-page','--surface-raised','--surface-sunken','--surface-overlay','--text-primary','--text-secondary','--text-tertiary','--border-subtle','--border-strong','--accent','--accent-hover','--accent-soft','--accent-border','--composer-at-fg','--composer-at-bg','--composer-at-ring','--composer-slash-fg','--composer-slash-bg','--composer-slash-ring','--composer-sel-bg'];
const THEME_TOKEN_ALLOWLIST=new Set([
  '--surface-page','--surface-raised','--surface-sunken','--surface-overlay',
  '--border-subtle','--border-strong',
  '--text-primary','--text-secondary','--text-tertiary','--text-on-accent',
  '--accent','--accent-hover','--accent-soft','--accent-border',
  '--status-ok','--status-ok-soft','--status-bad','--status-bad-soft','--status-warn','--status-warn-soft',
  '--tok-kw','--tok-str','--tok-num','--tok-tag','--tok-attr'
]);
let customThemeValue=null;
let userThemes=[];
let activeThemeInlineKeys=[];
let activeUserThemeId='';
function isHexColor(v){return /^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$/.test(String(v||'').trim())}
function findUserTheme(ref){
  const s=String(ref||'').trim().toLowerCase();
  if(!s.startsWith('custom:'))return null;
  const id=s.slice(7);
  return userThemes.find(x=>String(x.id||'').toLowerCase()===id)||null;
}
function clearThemeInlineVars(){
  const st=document.body.style;
  CUSTOM_VARS.forEach(k=>st.removeProperty(k));
  activeThemeInlineKeys.forEach(k=>st.removeProperty(k));
  activeThemeInlineKeys=[];
}
function applyTheme(theme){
  const raw=String(theme||'light').trim();
  const low=raw.toLowerCase();
  if(low.startsWith('custom:')){
    const ut=findUserTheme(low);
    if(ut){
      const base=ut.base==='dark'?'dark':(ut.base==='hc'?'hc':'light');
      document.body.dataset.theme=base;
      clearThemeInlineVars();
      if(ut.seeds&&isHex(ut.seeds.bg)&&isHex(ut.seeds.panel)&&isHex(ut.seeds.accent)){
        applyThemeSeeds(ut.seeds);
      }
      if(ut.tokens&&typeof ut.tokens==='object'){
        const st=document.body.style;
        for(const k in ut.tokens){
          const val=String(ut.tokens[k]||'').trim();
          if(THEME_TOKEN_ALLOWLIST.has(k)&&isHexColor(val)){
            st.setProperty(k,val);
            activeThemeInlineKeys.push(k);
          }
        }
      }
      activeUserThemeId=ut.id;
      return;
    }
    activeUserThemeId='';
    clearThemeInlineVars();
    document.body.dataset.theme='light';
    return;
  }
  activeUserThemeId='';
  clearThemeInlineVars();
  document.body.dataset.theme=low==='dark'?'dark':(low==='hc'||low==='high-contrast')?'hc':'light';
  applySavedAccent();
}
function applyUiPrefs(){
  const scale=Math.max(80,Math.min(200,Number(appSettings.font_scale||100)));
  document.documentElement.style.setProperty('--fs-scale',(scale/100).toFixed(3));
  document.body.classList.toggle('vm-mode',!!(appSettings&&appSettings.vm_mode));
  // 「显示思考过程」：默认显示；关掉时用 CSS 统一隐藏实时与历史思考块。
  document.body.classList.toggle('hide-thinking',!!(appSettings&&appSettings.show_thinking===false));
}
function previewTheme(v){applyTheme(v);if(appSettings)appSettings.theme=v}
// ── 界面语言：作为外观偏好保存，走 saveLookPrefs 不重建引擎 ──
function applyUiLanguage(pref){
  APP_LANG_PREF=normalizeLangPref(pref);
  APP_LANG=resolveLang(APP_LANG_PREF);
  document.documentElement.lang=APP_LANG==='en'?'en':'zh-CN';
  document.body.dataset.lang=APP_LANG==='en'?'en':'zh';
  applyStaticI18n();
  if(typeof syncRailToggle==='function')syncRailToggle();
  return APP_LANG;
}
function refreshLanguageView(){
  if(currentView==='settings'&&typeof renderSettings==='function')renderSettings();
  if(currentView==='chat'&&!busy&&typeof renderHistory==='function'&&appState)renderHistory(appState.history||[],true);
  if(currentView!=='chat'&&currentView!=='settings'&&typeof showViewNow==='function')showViewNow(currentView);
  if(typeof renderGroupMenu==='function'&&$('groupMenu')&&!$('groupMenu').hidden)renderGroupMenu();
  if(typeof renderRuntimeMenu==='function'&&$('runtimeMenu')&&!$('runtimeMenu').hidden)renderRuntimeMenu();
  if(typeof syncTop==='function')syncTop();
}
async function pickLanguage(value){
  const pref=normalizeLangPref(value);
  if(currentView==='settings'&&typeof captureSettings==='function')captureSettings();
  if(appSettings)appSettings.language=pref;
  if(settingsBaseline)settingsBaseline.language=pref;
  applyUiLanguage(pref);
  refreshLanguageView();
  try{
    await window.saveLookPrefs({language:pref});
    showToast(APP_LANG==='en'?t('界面语言：English'):t('界面语言：中文'));
  }catch(e){
    showToast(t('保存失败：')+e,true);
  }
}
async function cycleLanguage(){return pickLanguage(APP_LANG==='en'?'zh-CN':'en')}
// 主题一键切换（命令面板 / 设置）：仅在主推主题 light ↔ dark 之间切换（当前为 hc 时回到 light）。
async function cycleTheme(){
  const cur=document.body.dataset.theme||'light';
  const next=cur==='light'?'dark':'light';
  previewTheme(next);
  const sel=$('s_theme');if(sel)sel.value=next;
  syncThemeCards();
  if(appSettings)appSettings.theme=next;
  try{
    await queueSave(()=>window.saveLookPrefs({theme:next}));
    resetSettingsBaseline();
    showToast(t('主题：{name}（已立即保存）',{name:t(THEME_NAMES[next])}));
  }catch(e){
    if(appSettings)markSettingsDirty();
    if(settingsDirty)scheduleSettingsAutoSave(250);
    showToast(t('主题：{name}（将自动保存）',{name:t(THEME_NAMES[next])}));
  }
}
// ── 自定义主题：背景 / 面板 / 强调三色，存 localStorage（尽力持久化） ──
function isHex(v){return /^#[0-9a-fA-F]{6}$/.test(String(v||'').trim())}
function hexToRgb(h){const s=String(h||'').replace('#','');if(s.length!==6)return null;const n=parseInt(s,16);return [(n>>16)&255,(n>>8)&255,n&255]}
function mixHex(a,b,ratio){
  const A=hexToRgb(a),B=hexToRgb(b);if(!A||!B)return a;
  const r=Math.max(0,Math.min(1,ratio));
  const c=A.map((v,i)=>Math.round(v+(B[i]-v)*r));
  return '#'+c.map(v=>v.toString(16).padStart(2,'0')).join('').toUpperCase();
}
function relLum(h){
  const r=hexToRgb(h);if(!r)return 1;
  const c=r.map(v=>{v/=255;return v<=0.04045?v/12.92:Math.pow((v+0.055)/1.055,2.4)});
  return 0.2126*c[0]+0.7152*c[1]+0.0722*c[2];
}
function customTheme(){
  if(customThemeValue)return customThemeValue;
  try{
    const o=JSON.parse(lsGet(CUSTOM_THEME_KEY)||'null');
    if(o&&isHex(o.bg)&&isHex(o.panel)&&isHex(o.accent)){customThemeValue=o;return o}
  }catch(e){}
  return null;
}
function customAccent(){const t=customTheme();return (t&&t.accent)||lsGet('win7h.accent')||''}
function curToken(name,fallback){const v=getComputedStyle(document.body).getPropertyValue(name).trim();return isHex(v)?v:fallback}
function applyAccentVars(hex,base){
  const b=base||curToken('--surface-page','#FFFFFF');
  const dark=relLum(b)<0.5;
  const st=document.body.style;
  st.setProperty('--accent',hex);
  st.setProperty('--accent-hover',mixHex(hex,dark?'#FFFFFF':'#000000',0.18));
  st.setProperty('--accent-soft',mixHex(hex,b,dark?0.78:0.9));
  st.setProperty('--accent-border',mixHex(hex,b,dark?0.55:0.62));
}
function applyThemeSeeds(t){
  if(!t||!isHex(t.bg)||!isHex(t.panel)||!isHex(t.accent))return false;
  const dark=relLum(t.bg)<0.5;
  const txt=dark?'#F3F4F6':'#111827';
  const st=document.body.style;
  st.setProperty('--surface-page',t.bg);
  st.setProperty('--surface-raised',t.panel);
  st.setProperty('--surface-sunken',mixHex(t.bg,dark?'#000000':'#FFFFFF',0.05));
  st.setProperty('--surface-overlay',t.panel);
  st.setProperty('--text-primary',txt);
  st.setProperty('--text-secondary',mixHex(txt,t.bg,0.32));
  st.setProperty('--text-tertiary',mixHex(txt,t.bg,0.5));
  st.setProperty('--border-subtle',mixHex(txt,t.bg,0.86));
  st.setProperty('--border-strong',mixHex(txt,t.bg,0.74));
  st.setProperty('--composer-at-fg',dark?'#93C5FD':'#1D4ED8');
  st.setProperty('--composer-at-bg',dark?'#1A2B45':'#EAF2FF');
  st.setProperty('--composer-at-ring',dark?'#2B4670':'#BFDBFE');
  st.setProperty('--composer-slash-fg',dark?'#C4B5FD':'#6D28D9');
  st.setProperty('--composer-slash-bg',dark?'#291F42':'#F3EEFF');
  st.setProperty('--composer-slash-ring',dark?'#473373':'#DDD6FE');
  st.setProperty('--composer-sel-bg',dark?'rgba(96, 165, 250, .32)':'rgba(37, 99, 235, .24)');
  applyAccentVars(t.accent,t.bg);
  return true;
}
// 把自定义主题写成 body 的内联令牌：背景/面板由用户选，文字与描边按背景明度推导，保证可读。
function applyCustomTheme(){
  const t=customTheme();
  if(!t)return false;
  applyThemeSeeds(t);
  syncCustomPreview();
  return true;
}
function applyCustomAccent(v){
  const hex=String(v||'').trim();
  if(!isHex(hex))return;
  const t=customTheme()||{bg:curToken('--surface-page','#FFFFFF'),panel:curToken('--surface-raised','#F4F5F7'),accent:hex};
  t.accent=hex.toLowerCase();
  customThemeValue=t;
  lsSet(CUSTOM_THEME_KEY,JSON.stringify(t));
  applyCustomTheme();
  syncThemeCards();
}
function applyCustomThemeFields(){
  const bg=($('s_accent_bg')||{}).value,panel=($('s_accent_panel')||{}).value,accent=($('s_accent')||{}).value;
  if(!isHex(bg)||!isHex(panel)||!isHex(accent))return;
  customThemeValue={bg:bg.toLowerCase(),panel:panel.toLowerCase(),accent:accent.toLowerCase()};
  lsSet(CUSTOM_THEME_KEY,JSON.stringify(customThemeValue));
  applyCustomTheme();
  syncThemeCards();
}
function syncCustomPreview(){
  const t=customTheme();
  const sw=document.querySelectorAll('#themeCustomCard .theme-swatch i');
  if(sw.length===3){
    sw[0].style.background=t?t.bg:curToken('--surface-page','#FFFFFF');
    sw[1].style.background=t?t.panel:curToken('--surface-raised','#F4F5F7');
    sw[2].style.background=t?t.accent:curToken('--accent','#D97757');
  }
  const vals={s_accent_bg:t?t.bg:curToken('--surface-page','#FFFFFF'),s_accent_panel:t?t.panel:curToken('--surface-raised','#F4F5F7'),s_accent:t?t.accent:curToken('--accent','#D97757')};
  for(const id in vals){const el=$(id);if(el)el.value=vals[id]}
  const cc=$('themeCustomCard');if(cc)cc.classList.toggle('is-active',!!t);
}
function resetCustomAccent(){
  customThemeValue=null;
  lsSet(CUSTOM_THEME_KEY,'');lsSet('win7h.accent','');
  clearThemeInlineVars();
  syncCustomPreview();
  syncThemeCards();
}
function applySavedAccent(){applyCustomTheme()}
function selectThemeCard(id){
  if(customTheme())resetCustomAccent();
  const t=THEME_CATALOG.some(x=>x.id===id)?id:'light';
  const changed=!!activeUserThemeId||(document.body.dataset.theme||'light')!==t;
  activeUserThemeId='';
  previewTheme(t);
  const sel=$('s_theme');if(sel)sel.value=t;
  syncThemeCards();
  if(changed){markSettingsDirty();scheduleSettingsAutoSave(250)}
}
function selectUserThemeCard(id){
  const ref='custom:'+String(id||'').trim().toLowerCase();
  if(!findUserTheme(ref))return;
  if(customTheme())resetCustomAccent();
  const changed=(appSettings&&appSettings.theme)!==ref;
  previewTheme(ref);
  const sel=$('s_theme');if(sel)sel.value=ref;
  syncThemeCards();
  if(changed){markSettingsDirty();scheduleSettingsAutoSave(250)}
}
function syncUserThemeSwatches(){
  document.querySelectorAll('.user-theme-card[data-user-theme-id]').forEach(card=>{
    const id=card.getAttribute('data-user-theme-id');
    const ut=userThemes.find(x=>x.id===id);
    if(ut&&ut.seeds){
      const sw=card.querySelectorAll('.theme-swatch i');
      if(sw.length===3){
        sw[0].style.background=ut.seeds.bg;
        sw[1].style.background=ut.seeds.panel;
        sw[2].style.background=ut.seeds.accent;
      }
    }
    const on=!!activeUserThemeId&&activeUserThemeId===id&&!customAccent();
    card.classList.toggle('is-active',on);
    const btn=card.querySelector('.user-theme-apply');
    if(btn)btn.textContent=on?t('当前使用'):t('应用');
  });
}
function isLookSettingsVisible(){
  return (currentView==='settings'||(sheetOpen()&&sheetView==='settings'))&&settingsTab==='look';
}
async function refreshUserThemes(rerender){
  if(typeof window.themeList!=='function')return userThemes;
  try{
    const r=await window.themeList()||{};
    userThemes=Array.isArray(r.themes)?r.themes:[];
    if(appSettings)appSettings.user_themes=userThemes;
    if(appSettings&&String(appSettings.theme||'').toLowerCase().startsWith('custom:')){
      applyTheme(appSettings.theme);
    }
    if(rerender&&isLookSettingsVisible())renderSettings();
    else syncThemeCards();
    return userThemes;
  }catch(e){
    showToast(t('读取主题列表失败：')+e,true);
    return userThemes;
  }
}
function makeThemeSlug(name){
  const s=String(name||'').toLowerCase().replace(/[^a-z0-9_-]+/g,'-').replace(/^[-_]+|[-_]+$/g,'').slice(0,40);
  if(s&&['light','dark','hc','high-contrast','highcontrast','contrast','custom','default'].indexOf(s)<0)return s;
  return 'theme-'+Date.now().toString(36);
}
async function saveQuickCustomTheme(){
  const bg=String(($('s_accent_bg')||{}).value||'').trim();
  const panel=String(($('s_accent_panel')||{}).value||'').trim();
  const accent=String(($('s_accent')||{}).value||'').trim();
  if(!isHex(bg)||!isHex(panel)||!isHex(accent)){showToast(t('请选择有效的三色色值'),true);return}
  const rawName=String(($('s_theme_save_name')||{}).value||'').trim();
  const name=rawName||(t('自定义主题')+' '+(userThemes.length+1));
  const id=makeThemeSlug(rawName);
  const base=relLum(bg)<0.5?'dark':'light';
  try{
    const res=await window.themeSave({id,name,base,seeds:{bg,panel,accent}});
    if(!res||!res.theme){showToast(t('保存主题失败'),true);return}
    userThemes=Array.isArray(res.themes)?res.themes:userThemes;
    const ref='custom:'+res.theme.id;
    resetCustomAccent();
    if(appSettings){appSettings.user_themes=userThemes;appSettings.theme=ref}
    applyTheme(ref);
    await queueSave(()=>window.saveLookPrefs({theme:ref}));
    resetSettingsBaseline();
    if(isLookSettingsVisible())renderSettings();
    showToast(t('已保存主题：{name}',{name:res.theme.name}));
  }catch(e){showToast(t('保存主题失败：')+e,true)}
}
async function deleteUserThemeUI(id){
  if(!id)return;
  try{
    const res=await window.themeDelete(id)||{};
    userThemes=Array.isArray(res.themes)?res.themes:[];
    if(appSettings)appSettings.user_themes=userThemes;
    if(res.active&&appSettings&&appSettings.theme!==res.active){
      appSettings.theme=res.active;
      if(settingsBaseline)settingsBaseline.theme=res.active;
      applyTheme(res.active);
    }
    if(isLookSettingsVisible())renderSettings();
    else syncThemeCards();
    showToast(t('已删除主题'));
  }catch(e){showToast(t('删除主题失败：')+e,true)}
}
function promptAIThemeUI(){
  if(sheetOpen())closeSheet();
  showView('chat');
  fillPrompt('/theme ');
}
function syncThemeCards(){
  const cur=document.body.dataset.theme||'light';
  const hasQuick=!!customAccent();
  const hasUser=!!activeUserThemeId&&!hasQuick;
  document.querySelectorAll('.theme-card[data-theme-id]').forEach(b=>{
    const on=!hasQuick&&!hasUser&&b.getAttribute('data-theme-id')===cur;
    b.classList.toggle('is-active',on);
    b.setAttribute('aria-pressed',on?'true':'false');
  });
  const cc=$('themeCustomCard');if(cc)cc.classList.toggle('is-active',hasQuick);
  syncUserThemeSwatches();
}
// 设置脏值：以"上次保存/加载时的值"为基准，逐字段比对当前表单值。
// 之前的实现是单向锁存器，任何 input/change（包括改回原值）都会永久点亮"未保存"，
// 这里改成真正的 diff：100%→90%→100% 归零，并且明确列出改了哪些字段。
const SETTING_CTRL={
  provider_id:'s_provider',base_url:'s_base',protocol:'s_protocol',model:'s_model',work_dir:'s_workdir',api_key:'s_key',no_auth:'s_noauth',temperature:'s_temp',max_tokens:'s_maxtok',context_window:'s_ctx',tool_profile:'s_toolprofile',prompt_cache:'s_promptcache',reasoning_effort:'s_effort',system_prompt:'s_sysprompt',max_tool_rounds:'s_maxrounds',param_mode:'s_parammode',
  theme:'s_theme',font_scale:'s_fontscale',send_on_enter:'s_sendenter',show_thinking:'s_think',cost_board:'s_costboard',low_memory:'s_lowmem',vm_mode:'s_vmmode',disable_gpu:'s_disablegpu',diff_preview:'s_diff',
  perm_mode:'s_permmode',auto_approve:'s_autoapprove',sandbox_mode:'s_sandbox',perm_rules:'s_permrules',perm_dirs:'s_permdirs',trusted_unc:'s_trustedunc',
  proxy_mode:'s_proxymode',proxy_url:'s_proxyurl',tls_extra_ca:'s_tlsca',tls_insecure:'s_tlsinsecure',offline_mode:'s_offline',web_fetch_allow_intranet:'s_webfetch_intra',timeout_sec:'s_timeout',update_source:'s_updsource',update_repo:'s_updrepo',update_url:'s_updurl',check_update_on_start:'s_updcheck',auto_download_update:'s_updauto',remote_enabled:'s_remote',remote_port:'s_remoteport',remote_lan:'s_remotelan',remote_https:'s_remotehttps',remote_approval:'s_remoteapproval',
  max_cost:'s_maxcost',budget_tokens:'s_budget',budget_warn:'s_budgetwarn',price_in:'s_pricein',price_out:'s_priceout',subagent_timeout_sec:'s_subto',router_on:'s_router',fast_model:'s_fastmodel',
  verify_mode:'s_verify',max_sub_tasks:'s_maxtasks'
};
const SETTING_LABELS={
  provider_id:'提供方',base_url:'Base URL',protocol:'接入协议',model:'模型 ID',work_dir:'工作目录',api_key:'API Key',no_auth:'免鉴权',temperature:'温度',max_tokens:'最大输出',context_window:'上下文窗口',tool_profile:'工具档位',prompt_cache:'提示词缓存',reasoning_effort:'思考强度',system_prompt:'系统提示词',max_tool_rounds:'最大工具轮次',param_mode:'运行模式',
  theme:'主题',font_scale:'字号',send_on_enter:'Enter 发送',show_thinking:'显示思考',cost_board:'成本看板',low_memory:'低内存',vm_mode:'虚拟机模式',disable_gpu:'禁用 GPU',diff_preview:'差异预览',
  perm_mode:'审批模式',auto_approve:'低风险自动放行',sandbox_mode:'沙箱',perm_rules:'权限规则',perm_dirs:'可写目录',trusted_unc:'UNC 前缀',
  proxy_mode:'代理',proxy_url:'代理地址',tls_extra_ca:'根证书',tls_insecure:'跳过证书校验',offline_mode:'离线模式',web_fetch_allow_intranet:'内网抓取',timeout_sec:'超时',update_source:'更新源',update_repo:'GitHub 仓库',update_url:'清单地址',check_update_on_start:'启动检查更新',auto_download_update:'自动下载更新',remote_enabled:'远程指挥台',remote_port:'远程端口',remote_lan:'局域网监听',remote_https:'远程 HTTPS',remote_approval:'远程审批',
  max_cost:'花费上限',budget_tokens:'Token 上限',budget_warn:'预算提醒',price_in:'输入单价',price_out:'输出单价',subagent_timeout_sec:'子代理超时',router_on:'轻任务路由',fast_model:'快速模型',
  verify_mode:'自动验证',max_sub_tasks:'并行上限',hooks:'工具钩子'
};
// 后端用空串表示"走默认"，但表单 select 会显示第一项（auto/ask/light 等）。
// 比对时把空串归一到同一默认值，否则切一次 tab 就会误报"思考强度/审批模式被改"。
const SETTING_DEFAULTS={
  theme:'light',protocol:'chat',reasoning_effort:'auto',tool_profile:'auto',prompt_cache:'auto',
  perm_mode:'ask',sandbox_mode:'restricted',diff_preview:'large',
  proxy_mode:'system',update_source:'github',verify_mode:'auto'
};
function cloneSettings(o){try{return JSON.parse(JSON.stringify(o||{}))}catch(e){return Object.assign({},o||{})}}
function normSetting(key,ref,v){
  const def=SETTING_DEFAULTS[key];
  if(def!==undefined){
    if(ref==null||ref==='')ref=def;
    if(v==null||v==='')v=def;
  }
  if(ref==null){
    if(v==null||v===''||v===false)return '';
    return typeof v==='object'?JSON.stringify(v):String(v);
  }
  if(Array.isArray(ref))return JSON.stringify(v||[]);
  if(typeof ref==='object')return JSON.stringify(v||{});
  if(typeof ref==='number')return Number(v)||0;
  if(typeof ref==='boolean'){
    // 下拉框给的是字符串 '0'/'1'，直接 !! 会把 'false'/'0' 误判成 true。
    if(typeof v==='string')return v==='1'||v.toLowerCase()==='true'||v==='on';
    return !!v;
  }
  return v==null?'':String(v);
}
function captureFormCandidate(){
  const c=cloneSettings(appSettings);
  Object.keys(SETTING_CTRL).forEach(k=>{
    const el=$(SETTING_CTRL[k]);if(!el)return;
    c[k]=el.type==='checkbox'?!!el.checked:el.value;
  });
  return c;
}
function diffSettings(baseline,candidate){
  const keys=new Set([...Object.keys(SETTING_CTRL),'hooks']);
  const out=[];
  keys.forEach(k=>{
    const a=normSetting(k,baseline[k],baseline[k]),b=normSetting(k,baseline[k],candidate[k]);
    if(a!==b)out.push(k);
  });
  return out;
}
function updateDirtyUI(){
  const b=$('dirtyBadge');
  if(b){
    b.hidden=!settingsDirty;
    if(settingsDirty){
      const txt=settingsAutoError?t('自动保存失败'):(settingsAutoInFlight?t('正在自动保存…'):t('待自动保存…'));
      b.innerHTML=ico('i-alert','ico-sm')+' '+esc(txt);
      b.title=settingsAutoError||(settingsChanged.map(k=>t(SETTING_LABELS[k]||k)).join(isEnLang()?', ':'、')||txt);
    }else b.title='';
  }
  document.querySelectorAll('#settingsContent .sfield.is-dirty').forEach(el=>el.classList.remove('is-dirty'));
  if(settingsDirty)settingsChanged.forEach(k=>{
    const el=$(SETTING_CTRL[k]);if(el&&el.closest){const f=el.closest('.sfield');if(f)f.classList.add('is-dirty')}
  });
}
function setAutoSaveStatus(kind,text){
  const el=$('autosaveStatus');if(!el)return;
  el.textContent=text||'';
  const cls=kind==='saved'?'ok':kind==='error'?'bad':(kind==='pending'||kind==='saving')?'warn':kind;
  el.className='settings-foot settings-headmsg autosave-status'+(cls?' '+cls:'');
}
function syncSettingsDirty(){
  if(!settingsBaseline){settingsDirty=!!settingsDirty;updateDirtyUI();return}
  const changed=diffSettings(settingsBaseline,captureFormCandidate());
  settingsChanged=changed;settingsDirty=changed.length>0;
  updateDirtyUI();
}
// 供程序化改动（选目录、加钩子等）复用：改完值再调一次即可重新比对。
function markSettingsDirty(){syncSettingsDirty()}
function resetSettingsBaseline(){settingsBaseline=cloneSettings(appSettings);settingsChanged=[];settingsDirty=false;updateDirtyUI()}
// 保存/删除提供方等真正落盘后的收尾：把当前值设为新基准。
function clearSettingsDirty(){settingsAutoError='';resetSettingsBaseline()}
function discardSettingsChanges(){
  appSettings=cloneSettings(settingsBaseline);
  resetSettingsBaseline();
  applyTheme(appSettings.theme);applyUiPrefs();renderSettings();
  setMsg(t('已丢弃未保存的修改'),'ok');
}
// ── 自动保存：防抖、串行化、敏感项确认 ──
const ENGINE_SETTING_KEYS=new Set(['provider_id','base_url','protocol','model','api_key','no_auth','work_dir','tool_profile','prompt_cache','system_prompt','reasoning_effort','low_memory','perm_mode','auto_approve','sandbox_mode','perm_rules','perm_dirs','trusted_unc','proxy_mode','proxy_url','tls_extra_ca','tls_insecure','timeout_sec','offline_mode','web_fetch_allow_intranet','verify_mode','router_on','fast_model','max_tokens','context_window','max_tool_rounds','subagent_timeout_sec','max_sub_tasks']);
const SENSITIVE_SETTING_IDS=new Set(['s_remote','s_remote_lan','s_remotehttps','s_offline','s_disablegpu','s_tlsinsecure','s_updauto','s_autoapprove','s_sandbox']);
const SENSITIVE_CONFIRM={
  s_remote:'启用远程指挥台会开放本机监听端口，确定继续？',
  s_remote_lan:'允许局域网访问后，同一网络内的设备可以访问远程指挥台，确定继续？',
  s_remotehttps:'启用自签 HTTPS 后，客户端需要接受自签证书，确定继续？',
  s_offline:'启用离线模式会禁用公网搜索和联网检查更新，确定继续？',
  s_disablegpu:'禁用 WebView2 GPU 硬件加速需要重启应用才能生效，确定继续？',
  s_tlsinsecure:'跳过 TLS 证书校验会降低连接安全性，确定继续？',
  s_updauto:'启用自动下载更新后，发现新版本会自动下载安装包，确定继续？',
  s_autoapprove:'自动放行低风险操作会减少确认步骤，确定继续？',
  s_sandbox:'Low IL 沙箱会限制写入与 Office/COM 能力，确定切换？'
};
const BROWSER_CFG_IDS=new Set(['b_enabled','b_shot','b_mode','b_engine','b_blockPost','b_ignoreCert','b_idle','b_exe','b_cdp','b_hosts','b_allowedLocalPaths']);
const SENSITIVE_BROWSER_IDS=new Set(['b_enabled','b_ignoreCert','b_mode']);
const SENSITIVE_BROWSER_CONFIRM={
  b_enabled:'启用浏览器自动化会给模型开放 browser_* 工具，确定继续？',
  b_ignoreCert:'允许忽略内网 HTTPS 证书错误会降低连接安全性，确定继续？',
  b_mode:'交互模式允许在确认后提交网页操作，确定切换？'
};
function settingKeyById(id){for(const k in SETTING_CTRL)if(SETTING_CTRL[k]===id)return k;return ''}
function isSettingsField(el){return !!(el&&el.closest&&(el.closest('#settingsContent')||el.closest('#browserContent')))}
function isBrowserField(el){return !!(el&&BROWSER_CFG_IDS.has(el.id))}
function settingsAutoDelay(el){
  if(!el)return 900;
  if(el.id==='s_key')return 0;
  if(el.tagName==='TEXTAREA')return 0;
  if(el.type==='checkbox'||el.tagName==='SELECT')return 250;
  const key=settingKeyById(el.id);
  return ENGINE_SETTING_KEYS.has(key)?1200:900;
}
function browserAutoDelay(el){
  if(!el)return 800;
  if(el.tagName==='TEXTAREA')return 0;
  if(el.type==='checkbox'||el.tagName==='SELECT')return 250;
  return 800;
}
function sensitiveSettingNeedsConfirm(el){
  if(!SENSITIVE_SETTING_IDS.has(el.id)||!settingsBaseline)return false;
  const b=settingsBaseline;
  if(el.id==='s_remote')return !!el.checked&&!b.remote_enabled;
  if(el.id==='s_remote_lan')return el.value==='1'&&!b.remote_lan;
  if(el.id==='s_remotehttps')return !!el.checked&&!b.remote_https;
  if(el.id==='s_offline')return !!el.checked&&!b.offline_mode;
  if(el.id==='s_disablegpu')return !!el.checked&&!b.disable_gpu;
  if(el.id==='s_tlsinsecure')return !!el.checked&&!b.tls_insecure;
  if(el.id==='s_updauto')return !!el.checked&&!b.auto_download_update;
  if(el.id==='s_autoapprove')return !!el.checked&&!b.auto_approve;
  if(el.id==='s_sandbox')return el.value==='low'&&(b.sandbox_mode||'restricted')!=='low';
  return false;
}
function sensitiveBrowserNeedsConfirm(el){
  if(!SENSITIVE_BROWSER_IDS.has(el.id)||!browserBaseline)return false;
  if(el.id==='b_enabled')return !!el.checked&&!browserBaseline.enabled;
  if(el.id==='b_ignoreCert')return !!el.checked&&!browserBaseline.ignore_cert_errors;
  if(el.id==='b_mode')return el.value==='interactive'&&browserBaseline.mode!=='interactive';
  return false;
}
function revertSettingField(el){
  const key=settingKeyById(el.id);if(!key||!settingsBaseline)return;
  const v=settingsBaseline[key];
  if(el.type==='checkbox')el.checked=!!v;
  else if(el.id==='s_remote_lan')el.value=v?'1':'0';
  else el.value=v==null?'':String(v);
  syncSettingsDirty();
}
function revertBrowserField(el){
  if(!browserBaseline)return;
  if(el.id==='b_enabled')el.checked=!!browserBaseline.enabled;
  else if(el.id==='b_ignoreCert')el.checked=!!browserBaseline.ignore_cert_errors;
  else if(el.id==='b_mode')el.value=browserBaseline.mode||'readonly';
}
function scheduleSettingsAutoSave(delay){
  if(settingsAutoTimer){clearTimeout(settingsAutoTimer);settingsAutoTimer=null}
  settingsAutoError='';
  updateDirtyUI();
  setAutoSaveStatus('pending',t('修改后自动保存…'));
  const wait=Math.max(0,delay||0);
  if(wait===0){flushSettingsAutoSave();return}
  settingsAutoTimer=setTimeout(()=>{settingsAutoTimer=null;flushSettingsAutoSave()},wait);
}
function scheduleBrowserAutoSave(delay){
  if(browserAutoTimer){clearTimeout(browserAutoTimer);browserAutoTimer=null}
  const wait=Math.max(0,delay||0);
  if(wait===0){saveBrowserCfg();return}
  browserAutoTimer=setTimeout(()=>{browserAutoTimer=null;saveBrowserCfg()},wait);
}
async function flushSettingsAutoSave(force){
  if(settingsAutoTimer){clearTimeout(settingsAutoTimer);settingsAutoTimer=null}
  syncSettingsDirty();
  if(!settingsDirty){settingsAutoError='';updateDirtyUI();return true}
  if(settingsAutoInFlight){settingsAutoQueued=true;return settingsAutoPromise||false}
  settingsAutoInFlight=true;settingsAutoError='';updateDirtyUI();
  setAutoSaveStatus('saving',t('正在自动保存…'));
  settingsAutoPromise=(async()=>{
    try{return await saveSettingsForm({auto:true,force:!!force})}
    catch(e){settingsAutoError=String(e||t('未知错误'));setAutoSaveStatus('error',t('自动保存失败：')+settingsAutoError);return false}
  })();
  try{return await settingsAutoPromise}
  finally{
    settingsAutoInFlight=false;settingsAutoPromise=null;
    if(settingsAutoQueued){settingsAutoQueued=false;setTimeout(()=>flushSettingsAutoSave(),150)}
    updateDirtyUI();
  }
}
async function handleSettingsFieldInput(el){
  if(!isSettingsField(el))return;
  if(isBrowserField(el)){const d=browserAutoDelay(el);if(!SENSITIVE_BROWSER_IDS.has(el.id)&&d>0)scheduleBrowserAutoSave(d);return}
  if(!settingKeyById(el.id))return;
  syncSettingsDirty();
  if(!settingsDirty){if(settingsAutoError){settingsAutoError='';setAutoSaveStatus('idle',t('修改后自动保存'));updateDirtyUI()}return}
  if(SENSITIVE_SETTING_IDS.has(el.id))return;
  const d=settingsAutoDelay(el);
  if(d>0)scheduleSettingsAutoSave(d);
}
async function handleSettingsFieldChange(el){
  if(!isSettingsField(el))return;
  if(isBrowserField(el)){await handleBrowserFieldChange(el);return}
  const key=settingKeyById(el.id);if(!key)return;
  if(sensitiveSettingNeedsConfirm(el)){
    const ok=await openConfirmModal(t('确认修改'),t(SENSITIVE_CONFIRM[el.id]||'确定应用此修改？'),t('确认'));
    if(!ok){revertSettingField(el);settingsAutoError='';setAutoSaveStatus('idle',t('已取消修改'));return}
  }
  syncSettingsDirty();
  if(settingsDirty){
    if(el.id==='s_key'||el.tagName==='TEXTAREA')flushSettingsAutoSave(true);
    else scheduleSettingsAutoSave(0);
  }else{settingsAutoError='';setAutoSaveStatus('idle',t('修改后自动保存'));updateDirtyUI()}
}
async function handleBrowserFieldChange(el){
  if(!BROWSER_CFG_IDS.has(el.id))return;
  if(sensitiveBrowserNeedsConfirm(el)){
    const ok=await openConfirmModal(t('确认修改'),t(SENSITIVE_BROWSER_CONFIRM[el.id]||'确定应用此修改？'),t('确认'));
    if(!ok){revertBrowserField(el);setMsg(t('已取消浏览器配置修改'),'ok');return}
  }
  scheduleBrowserAutoSave(0);
}
function handleSettingsFocusOut(el){
  if(!isSettingsField(el))return;
  if(isBrowserField(el)){if(el.tagName==='TEXTAREA')saveBrowserCfg(browserCfgPayload());return}
  if(el.id==='s_key'||el.tagName==='TEXTAREA'||SENSITIVE_SETTING_IDS.has(el.id))flushSettingsAutoSave(true);
}
// 离开设置页前的闸门：自动保存失败时才阻止继续，避免带着未落盘的修改切走。
let dirtyResolve=null;
function openDirtyModal(changed){
  return new Promise(resolve=>{
    dirtyResolve=resolve;
    const names=(changed||[]).map(k=>t(SETTING_LABELS[k]||k));
    const dc=$('dirtyChanged');if(dc)dc.textContent=names.length?t('改动：')+names.join(isEnLang()?', ':'、'):t('有未保存的修改');
    const m=$('dirtyModal');if(m)m.classList.add('on');
    focusModal('dirtyModal','#dirtyCancel');
  });
}
function closeDirtyModal(choice){
  const m=$('dirtyModal');if(m)m.classList.remove('on');
  releaseModalFocus();
  const fn=dirtyResolve;dirtyResolve=null;
  if(fn)fn(choice);
}
async function guardDirty(next){
  if(settingsDirty){
    if(settingsAutoPromise){try{await settingsAutoPromise}catch(e){}}
    if(settingsDirty){
      const ok=await flushSettingsAutoSave(true);
      if(!ok&&settingsDirty){showToast(t('自动保存失败，请先修正设置错误'),true);return false}
    }
  }
  await next();return true;
}
// 侧栏开合：桌面端 = 收起/展开（body.side-collapsed，持久化）；窄窗 = 抽屉（body.side-open）。
function setSideCollapsed(v){
  sideCollapsed=!!v;
  document.body.classList.toggle('side-collapsed',sideCollapsed);
  lsSet('win7h.side.collapsed',sideCollapsed?'1':'');
}
function toggleSideCollapsed(){setSideCollapsed(!sideCollapsed)}
// 图标轨展开/收起：顶部 Logo 即开关（位置固定），只切换轨道宽度与「会话」「设置」文字标签，不改变图标的视图导航行为。
function setRailExpanded(v){
  railExpanded=!!v;
  document.body.classList.toggle('rail-expanded',railExpanded);
  lsSet('win7h.rail.expanded',railExpanded?'1':'0');
  syncRailToggle();
}
function toggleRailExpanded(){setRailExpanded(!railExpanded)}
function syncRailToggle(){
  const b=$('railToggleBtn');
  if(b){
    const label=railExpanded?t('收起导航文字'):t('展开导航文字');
    b.setAttribute('data-label',label);
    b.setAttribute('aria-label','WIN7 Harness · '+label);
    b.setAttribute('aria-expanded',railExpanded?'true':'false');
  }
}
// 会话栏收起：只隐藏 248px 会话列，52px 图标轨保留；窄窗仍走整栏抽屉。
function setDrawerCollapsed(v){
  drawerCollapsed=!!v;
  document.body.classList.toggle('drawer-collapsed',drawerCollapsed);
  lsSet('win7h.drawer.collapsed',drawerCollapsed?'1':'0');
  syncDrawerButtons();
}
function toggleSessionDrawer(){
  if(innerWidth<=760){toggleSide(false);return}
  setDrawerCollapsed(!drawerCollapsed);
}
function syncDrawerButtons(){
  const b=$('sessionToggleBtn');
  if(b){
    const label=drawerCollapsed?t('展开会话'):t('收起会话');
    b.title=label;b.setAttribute('aria-label',label);
  }
}
function toggleSide(open){
  if(innerWidth>760){setSideCollapsed(!open);return}
  sideOpen=!!open;
  document.body.classList.toggle('side-open',sideOpen);
  const sc=$('sideScrim');if(sc)sc.hidden=!sideOpen
}
syncDrawerButtons();
syncRailToggle();
function fillPrompt(text){if(!input)return;if(isEnLang()&&text)text=t(text);input.value=text;input.focus();try{input.setSelectionRange(text.length,text.length)}catch(e){}autoGrowInput()}
// 懒人路径：双击起手建议 = 填入并立刻发送；未配置模型时 sendMsg 会自己把人带去设置页。
function sendPrompt(text){if(!text)return;if(!input)return;if(isEnLang())text=t(text);input.value=text;autoGrowInput();sendMsg()}
// 少一次点击：回到对话、切换会话、答完之后，光标自己回到输入框。
function focusComposer(){
  if(!input||input.disabled||busy)return;
  if(currentView!=='chat')return;
  if(paletteOpen)return;
  if(document.querySelector('.modal.on'))return;
  try{input.focus({preventScroll:true})}catch(e){try{input.focus()}catch(_){}}
}
// 复制：优先剪贴板 API，WebView2 里失败就退回 execCommand。
function copyText(s){
  const t=String(s==null?'':s);
  if(!t)return Promise.resolve(false);
  const legacy=()=>{
    try{
      const ta=document.createElement('textarea');
      ta.value=t;ta.setAttribute('readonly','');
      ta.style.position='fixed';ta.style.top='-1000px';ta.style.opacity='0';
      document.body.appendChild(ta);ta.select();
      const done=document.execCommand('copy');
      ta.remove();return !!done;
    }catch(e){return false}
  };
  try{
    if(navigator.clipboard&&navigator.clipboard.writeText){
      return navigator.clipboard.writeText(t).then(()=>true,()=>legacy());
    }
  }catch(e){}
  return Promise.resolve(legacy());
}
function bubbleText(a){
  if(a&&a.mdRaw)return String(a.mdRaw);
  const el=a&&a.text;
  if(!el)return '';
  return String(el.innerText||el.textContent||'');
}
function markCopiedFeedback(btn){
  if(!btn)return;
  if(btn._copyTimer)clearTimeout(btn._copyTimer);
  btn.classList.add('is-copied');
  btn.innerHTML=ico('i-check','ico-sm');
  btn.title=t('已复制');
  btn.setAttribute('aria-label',t('已复制'));
  btn._copyTimer=setTimeout(()=>{
    btn.classList.remove('is-copied');
    btn.innerHTML=ico('i-copy','ico-sm');
    btn.title=t('复制');
    btn.setAttribute('aria-label',t('复制'));
    btn._copyTimer=null;
  },1500);
}
function syncLastUserMsg(){
  document.querySelectorAll('#chat .msg.user.is-last-user').forEach(el=>el.classList.remove('is-last-user'));
  const users=document.querySelectorAll('#chat .msg.user');
  if(users.length)users[users.length-1].classList.add('is-last-user');
}
function addMsgActions(a,isLast){
  if(!a||!a.root)return;
  if(isLast){
    document.querySelectorAll('#chat .msg.is-last').forEach(el=>el.classList.remove('is-last'));
    a.root.classList.add('is-last');
  }
  const b=a.root.querySelector('.bubble');if(!b)return;
  let bar=b.querySelector('.msg-actions');
  if(!bar){
    bar=document.createElement('div');bar.className='msg-actions';
    const btn=document.createElement('button');btn.type='button';btn.className='msg-act-btn';btn.title=t('复制');btn.setAttribute('aria-label',t('复制'));btn.innerHTML=ico('i-copy','ico-sm');
    btn.addEventListener('click',()=>{
      copyText(bubbleText(a)).then(ok=>{if(ok)markCopiedFeedback(btn);showToast(ok?t('已复制到剪贴板'):t('复制失败，请手动选中'),!ok)}).catch(()=>showToast(t('复制失败，请手动选中'),true));
    });
    bar.appendChild(btn);
    b.appendChild(bar);
  }
  if(isLast&&!bar.querySelector('.msg-regen-btn')){
    const rbtn=document.createElement('button');rbtn.type='button';rbtn.className='msg-act-btn msg-regen-btn';rbtn.title=t('重新生成');rbtn.setAttribute('aria-label',t('重新生成'));rbtn.innerHTML=ico('i-refresh','ico-sm');
    rbtn.addEventListener('click',()=>regenerateUI());
    bar.appendChild(rbtn);
  }
}
function addUserMsgActions(a,text,userIdx,syncLast){
  if(!a||!a.root||a.root.querySelector('.msg-actions'))return;
  if(!a.root.querySelector('.bubble'))return;
  const idx=typeof userIdx==='number'?userIdx:Math.max(0,document.querySelectorAll('#chat .msg.user').length-1);
  const copyVal=text!=null?String(text):String((a.text&&a.text.textContent)||'');
  a.root._copyText=copyVal;
  const bar=document.createElement('div');bar.className='msg-actions';
  const cbtn=document.createElement('button');cbtn.type='button';cbtn.className='msg-act-btn msg-copy-btn';cbtn.title=t('复制');cbtn.setAttribute('aria-label',t('复制'));cbtn.innerHTML=ico('i-copy','ico-sm');
  cbtn.addEventListener('click',()=>{
    copyText(copyVal).then(ok=>{if(ok)markCopiedFeedback(cbtn);showToast(ok?t('已复制提问'):t('复制失败'),!ok)}).catch(()=>showToast(t('复制失败'),true));
  });
  const ebtn=document.createElement('button');ebtn.type='button';ebtn.className='msg-act-btn msg-edit-btn';ebtn.title=t('编辑并重发');ebtn.setAttribute('aria-label',t('编辑并重发'));ebtn.innerHTML=ico('i-edit','ico-sm');
  ebtn.addEventListener('click',()=>startEditResend(idx,copyVal));
  bar.appendChild(cbtn);bar.appendChild(ebtn);a.root.appendChild(bar);
  if(syncLast!==false)syncLastUserMsg();
}
async function regenerateUI(){
  if(busy)return;
  try{
    setBusy(true);setStatus(t('正在重新生成…'));
    const st=await window.regenerate();
    if(st){applyState(st);renderHistory(st.history||[])}
  }catch(e){setBusy(false);setStatus(t('重新生成失败'));showToast(t('重新生成失败：')+e,true)}
}
let editingUserIdx=-1;
function startEditResend(userIdx,text){
  if(busy)return;
  editingUserIdx=userIdx;
  if($('editResendBar'))$('editResendBar').hidden=false;
  if($('editResendLabel'))$('editResendLabel').textContent=t('正在编辑第 {n} 条提问并重发（将截断其后对话）',{n:userIdx+1});
  fillPrompt(text);
}
function cancelEditResend(){
  editingUserIdx=-1;
  if($('editResendBar'))$('editResendBar').hidden=true;
}
function copyLastAnswer(){
  const list=Array.from(document.querySelectorAll('#chat .msg:not(.toolmsg):not(.user)'));
  const last=list[list.length-1];
  const lastText=last&&last.querySelector('.text');
  if(!lastText||!lastText.textContent.trim()){showToast(t('还没有回答可以复制'),true);return}
  copyText(lastText.textContent).then(ok=>showToast(ok?t('已复制最后一条回答'):t('复制失败，请手动选中'),!ok)).catch(()=>showToast(t('复制失败，请手动选中'),true));
}
// 全屏 / 窗口：启动默认全屏，F11 或命令面板切回进入全屏前的窗口状态。
function applyFullscreenState(full){
  const b=$('fsBtn');
  if(b){
    b.innerHTML=ico(full?'i-contract':'i-expand');
    b.title=full?t('退出全屏（回到原来的窗口状态，F11）'):t('全屏（F11）');
    b.setAttribute('aria-label',full?t('退出全屏'):t('全屏'));
  }
  document.body.classList.toggle('is-fullscreen',!!full);
}
async function toggleFullscreen(){
  if(typeof window.toggleWindowFullscreen!=='function'){showToast(t('当前版本不支持全屏切换'),true);return}
  try{
    const r=await window.toggleWindowFullscreen()||{};
    if(r.error){showToast(String(r.error),true);return}
    applyFullscreenState(!!r.fullscreen);
  }catch(e){showToast(t('切换全屏失败：')+e,true)}
}
async function syncFullscreenState(){
  if(typeof window.windowFullscreenState!=='function')return;
  try{applyFullscreenState(!!((await window.windowFullscreenState()||{}).fullscreen))}catch(e){}
}
function autoGrowInput(){if(!input)return;input.style.height='auto';input.style.height=Math.min(200,input.scrollHeight)+'px';if(typeof syncInputBackdrop==='function')syncInputBackdrop()}
function showView(view){
  // 自动保存：离开设置页前先捕获并落盘，避免切页丢修改；保存失败会保留脏值并在下次进入时提示。
  if(currentView==='settings'&&view!=='settings'&&settingsDirty)flushSettingsAutoSave(true);
  if(currentView==='settings'&&view!=='settings'&&(browserAutoTimer||browserAutoPending))saveBrowserCfg($('b_hosts')?browserCfgPayload():undefined);
  showViewNow(view);
}
function showViewNow(view){
  closeNotices();
  // Sheet 打开时跳转到其它视图（含“关闭/返回对话”）先收起浮层。
  if(sheetView&&view!==sheetView)tearDownSheet();
  // knowledge / extensions 同时是设置分区名，但这里作为首页右侧的独立视图存在；其余旧工具名仍回落到设置页。
  if(view==='assistants')view='extensions';
  if(view==='settings'){openSettingsSheet();return}
  if(view==='browser'){if(!(sheetOpen()&&sheetView==='automation'))openSheet('automation');setAutoSubTab('browser');return}
  if(view!=='knowledge'&&view!=='extensions'&&isToolTab(view)){showView('settings');setSettingsTab(view);return}
  if(view==='settings'&&appSettings&&!appSettings.model){const m=runtimeModelValue();if(m)appSettings.model=m}
  currentView=view;
  document.body.dataset.view=view;
  const panes={chat:$('chatpane'),settings:$('settingspane'),automation:$('automationpane'),extensions:$('extensionspane'),knowledge:$('knowledgepane')};
  for(const k in panes){if(panes[k])panes[k].hidden=(k!==view)}
  document.querySelectorAll('.navitem').forEach(b=>b.classList.toggle('active',b.dataset.view===view));
  if(view==='settings'){renderSettings();$('title').textContent=t('设置')}
  else if(view==='automation'){$('title').textContent=t('自动化');renderAutomation()}
  else if(view==='extensions'){$('title').textContent=t('扩展与插件');renderExtensionsView()}
  else if(view==='knowledge'){$('title').textContent=t('资料库');renderKnowledgeView()}
  else{const list=appState.sessions||[];const a=list.find(s=>s.id===appState.session_id);$('title').textContent=(a&&a.title)||t('会话')}
  if(innerWidth<=760)toggleSide(false);
  syncTop();
  if(view==='chat')setTimeout(focusComposer,0)
}

// ── 浮层 Sheet：图标轨入口与设置都以浮层打开，主视图（对话）保留在背景 ──
let sheetView='', sheetPaneEl=null;
const TOOL_SHEETS={
  usage:{title:'用量统计',sub:'本会话与跨会话的 Token、成本、活跃度与工具用量',sections:['usageContent'],render:()=>renderUsage()},
  workspace:{title:'工作区',sub:'当前工作目录、顶层文件、修改快照与工作区分组',sections:['workspaceContent'],render:()=>renderWorkspace()}
};
function sheetOpen(){return document.body.classList.contains('sheet-open')}
function openSheet(view){
  const pane=$(view+'pane');
  if(!pane||currentView===view)return;
  if(sheetOpen()&&sheetView===view){tearDownSheet();return}
  if(sheetOpen())tearDownSheet();
  sheetView=view;sheetPaneEl=pane;
  document.body.classList.add('sheet-open');
  const sc=$('sheetScrim');if(sc)sc.hidden=false;
  pane.hidden=false;
  pane.classList.add('as-sheet');
  if(view==='automation')renderAutomation();
  else if(view==='extensions')renderExtensionsView();
  else if(view==='knowledge')renderKnowledgeView();
  else if(view==='settings')renderSettings();
  pane.querySelectorAll('.settingshead button').forEach(b=>{
    if(b.getAttribute('data-onclick')==="showView('chat')"&&!b.dataset.sheetLabel){
      b.dataset.sheetLabel=b.textContent;
      b.textContent=t('关闭');
    }
  });
  document.querySelectorAll('.navitem').forEach(b=>b.classList.toggle('active',b.dataset.view===view));
}
function openSettingsSheet(){
  if(sheetOpen()&&sheetView==='settings')return;
  openSheet('settings');
}
function openToolSheet(kind){
  const cfg=TOOL_SHEETS[kind];if(!cfg)return;
  const key='tool:'+kind;
  if(sheetOpen()&&sheetView===key){tearDownSheet();return}
  if(sheetOpen())tearDownSheet();
  const pane=$('toolpane');if(!pane)return;
  sheetView=key;sheetPaneEl=pane;
  document.body.classList.add('sheet-open');
  const sc=$('sheetScrim');if(sc)sc.hidden=false;
  pane.hidden=false;
  pane.classList.add('as-sheet');
  if($('toolSheetTitle'))$('toolSheetTitle').textContent=t(cfg.title);
  if($('toolSheetSub'))$('toolSheetSub').textContent=t(cfg.sub);
  const body=$('toolSheetBody');
  if(body)body.replaceChildren(...cfg.sections.map(ensureToolSection));
  cfg.render();
  document.querySelectorAll('.navitem').forEach(b=>b.classList.remove('active'));
}
function tearDownSheet(){
  const pane=sheetPaneEl;
  if(pane){
    pane.classList.remove('as-sheet');
    pane.hidden=true;
    pane.querySelectorAll('button[data-sheet-label]').forEach(b=>{b.textContent=b.dataset.sheetLabel;delete b.dataset.sheetLabel});
  }
  sheetView='';sheetPaneEl=null;
  document.body.classList.remove('sheet-open');
  const sc=$('sheetScrim');if(sc)sc.hidden=true;
  document.querySelectorAll('.navitem').forEach(b=>b.classList.toggle('active',b.dataset.view===currentView));
}
function closeSheet(){tearDownSheet()}
function openSettingsTab(tab){
  tab=SETTINGS_ALIASES[tab]||tab;
  if(tab==='workspace'){openToolSheet('workspace');return}
  if(tab==='knowledge'||tab==='extensions'){openSheet(tab);return}
  if(tab==='browser'){if(!(sheetOpen()&&sheetView==='automation'))openSheet('automation');setAutoSubTab('browser');return}
  showView('settings');setSettingsTab(tab);
}
function setSettingsTab(tab){
  tab=SETTINGS_ALIASES[tab]||tab;
  if(tab==='workspace'){openToolSheet('workspace');return}
  if(tab==='knowledge'||tab==='extensions'){openSheet(tab);return}
  if(tab==='browser'){if(!(sheetOpen()&&sheetView==='automation'))openSheet('automation');setAutoSubTab('browser');return}
  if(!(sheetOpen()&&sheetView==='settings'))openSettingsSheet();
  if(settingsTab!==tab){
    captureSettings();
    if(settingsDirty)flushSettingsAutoSave(true);
    settingsTab=tab;
  }
  renderSettings()
}
function providerChanged(){
  const id=$('s_provider')&&$('s_provider').value;
  const p=(appSettings.providers||[]).find(x=>x.id===id);
  if(!p)return;
  if($('s_protocol'))$('s_protocol').value=p.protocol||'chat';
  if($('s_base'))$('s_base').value=p.base_url||'';
  if($('s_model'))$('s_model').value=p.model||'';
  if($('s_noauth'))$('s_noauth').checked=!!p.no_auth;
  // 表单跟着所选端点走：标题、Key 占位符都要同步，避免“卡片说已配置、输入框说未配置”。
  if($('s_editProvName'))$('s_editProvName').textContent=p.name||p.id;
  if($('s_key'))$('s_key').placeholder=p.no_auth?t('当前提供方免鉴权，可留空'):(p.has_key?t('已配置；留空保持，填写覆盖'):t('尚未配置'));
  updateProtocolUI();
  populateSettingsModels();updateModelAutoHints();
}
// 端点卡片：点主体切换编辑对象；测试 / 拉取 / 删除各自独立，避免嵌套按钮。
async function selectProviderCard(id){
  const cur=$('s_provider')?$('s_provider').value:'';
  if(cur===id)return;
  if(settingsDirty){
    const ok=await flushSettingsAutoSave(true);
    if(!ok&&settingsDirty){showToast(t('自动保存失败，请先修正设置错误'),true);return}
  }
  if($('s_provider'))$('s_provider').value=id;
  document.querySelectorAll('#provList .prov-card').forEach(c=>c.classList.toggle('is-selected',c.dataset.providerId===id));
  providerChanged();
  clearSettingsDirty();
  syncSettingsDirty();
  if(settingsDirty)await flushSettingsAutoSave(true);
}
async function testProviderFromCard(id){
  const p=(appSettings.providers||[]).find(x=>x.id===id);if(!p)return;
  setDoctorOut('loading','',t('正在测试 {name} …',{name:p.name}));
  probeAsync({provider_id:id,base_url:p.base_url,protocol:p.protocol||'chat',model:p.model,no_auth:!!p.no_auth,models_only:false},(r,err)=>{
    setDoctorOut(err?'bad':(r.ok?'ok':'bad'),err?'':(r.text||''),err?t('测试失败：')+err:((r.ok?t('端点连接正常'):t('端点探测未完全通过'))+' · '+p.name));
    setMsg(err?t('测试失败：')+err:(r.ok?t('端点连接正常'):t('端点探测未完全通过')),(err||!r.ok)?'bad':'ok');
  });
}
async function fetchProviderModelsFromCard(id){
  if(busy)return;
  const p=(appSettings.providers||[]).find(x=>x.id===id);if(!p)return;
  probeAsync({provider_id:id,base_url:p.base_url,protocol:p.protocol||'chat',model:p.model,no_auth:!!p.no_auth,models_only:true},(r,err)=>{
    if(err){setMsg(t('拉取模型失败：')+err,'bad');return}
    const list=(r&&r.models)||[];
    if(list.length){p.models=list;if(r.model_caps)p.model_caps=r.model_caps;populateRuntime();renderSettings();}
    setMsg(list.length?t('已获取 {n} 个模型',{n:list.length}):t('端点未返回模型；请检查 Base URL / Key'),'ok');
  });
}
async function removeProviderById(id){
  const p=(appSettings.providers||[]).find(x=>x.id===id);
  const ok=await openConfirmModal(t('删除端点'),t('确定删除「{name}」吗？该端点的 Key 与模型列表会一并移除。',{name:(p&&p.name)||id}),t('删除'));
  if(!ok)return;
  try{
    const next=await queueSave(()=>window.removeProvider(id));
    appSettings=next||appSettings;
    clearSettingsDirty();renderSettings();populateRuntime();
    setMsg(t('已删除端点'),'ok');
  }catch(e){setMsg(t('删除失败：')+e,'bad')}
}
function gv(id,fallback){const e=$(id);return e?e.value:fallback}
function gc(id,fallback){const e=$(id);return e?!!e.checked:!!fallback}
function nm(id,fallback){const n=parseFloat(gv(id,''));return isNaN(n)?fallback:n}
function ni(id,fallback){const n=parseInt(gv(id,''),10);return isNaN(n)?fallback:n}
function splitLines(s){return String(s||'').split(/\r?\n/).map(x=>x.trim()).filter(Boolean)}
async function pickWorkDir(){try{const p=await window.browseWorkDir();if(p&&$('s_workdir')){$('s_workdir').value=p;markSettingsDirty();scheduleSettingsAutoSave(0)}}catch(e){setMsg(t('选择目录失败：')+e,'bad')}}
async function pickCA(){try{const p=await window.browseCA();if(p&&$('s_tlsca')){$('s_tlsca').value=p;markSettingsDirty();scheduleSettingsAutoSave(0)}}catch(e){setMsg(t('选择证书失败：')+e,'bad')}}
function captureSettings(){
 if(!appSettings)appSettings={};
 switch(SETTINGS_ALIASES[settingsTab]||settingsTab){
  case 'model': appSettings.provider_id=gv('s_provider',appSettings.provider_id||'');appSettings.base_url=gv('s_base',appSettings.base_url||'');appSettings.protocol=gv('s_protocol',appSettings.protocol||'chat');appSettings.model=gv('s_model',appSettings.model||'');appSettings.work_dir=gv('s_workdir',appSettings.work_dir||'');appSettings.api_key=gv('s_key','');appSettings.no_auth=gc('s_noauth');break;
  case 'prefs': appSettings.temperature=nm('s_temp',appSettings.temperature||0);appSettings.max_tokens=ni('s_maxtok',appSettings.max_tokens||0);appSettings.context_window=ni('s_ctx',appSettings.context_window||0);appSettings.tool_profile=gv('s_toolprofile',appSettings.tool_profile||'auto');appSettings.prompt_cache=gv('s_promptcache',appSettings.prompt_cache||'auto');appSettings.reasoning_effort=gv('s_effort',appSettings.reasoning_effort||'auto');appSettings.system_prompt=gv('s_sysprompt',appSettings.system_prompt||'');appSettings.max_tool_rounds=ni('s_maxrounds',appSettings.max_tool_rounds||0);appSettings.param_mode=gv('s_parammode',appSettings.param_mode||'');break;
  case 'look': appSettings.theme=gv('s_theme',appSettings.theme||'light');appSettings.font_scale=ni('s_fontscale',appSettings.font_scale||100);appSettings.send_on_enter=gc('s_sendenter');appSettings.show_thinking=gc('s_think');appSettings.cost_board=gc('s_costboard');appSettings.low_memory=gc('s_lowmem');appSettings.vm_mode=gc('s_vmmode');appSettings.disable_gpu=gc('s_disablegpu');appSettings.diff_preview=gv('s_diff',appSettings.diff_preview||'large');break;
  case 'perm': appSettings.perm_mode=gv('s_permmode',appSettings.perm_mode||'ask');appSettings.auto_approve=gc('s_autoapprove');appSettings.sandbox_mode=gv('s_sandbox',appSettings.sandbox_mode||'restricted');appSettings.perm_rules=gv('s_permrules',appSettings.perm_rules||'');appSettings.perm_dirs=gv('s_permdirs',appSettings.perm_dirs||'');appSettings.trusted_unc=gv('s_trustedunc',appSettings.trusted_unc||'');appSettings.verify_mode=gv('s_verify',appSettings.verify_mode||'auto');appSettings.max_sub_tasks=ni('s_maxtasks',appSettings.max_sub_tasks||3);break;
  case 'network': appSettings.proxy_mode=gv('s_proxymode',appSettings.proxy_mode||'system');appSettings.proxy_url=gv('s_proxyurl',appSettings.proxy_url||'');appSettings.tls_extra_ca=gv('s_tlsca',appSettings.tls_extra_ca||'');appSettings.tls_insecure=gc('s_tlsinsecure');appSettings.offline_mode=gc('s_offline');appSettings.web_fetch_allow_intranet=gc('s_webfetch_intra');appSettings.timeout_sec=ni('s_timeout',appSettings.timeout_sec||0);appSettings.remote_enabled=gc('s_remote');appSettings.remote_port=ni('s_remoteport',appSettings.remote_port||8765);appSettings.remote_lan=gv('s_remotelan','0')==='1';appSettings.remote_https=gc('s_remotehttps');appSettings.remote_approval=gc('s_remoteapproval');break;
  case 'diagnostics': appSettings.update_source=gv('s_updsource',appSettings.update_source||'github');appSettings.update_repo=gv('s_updrepo',appSettings.update_repo||'');appSettings.update_url=gv('s_updurl',appSettings.update_url||'');appSettings.check_update_on_start=gc('s_updcheck');appSettings.auto_download_update=gc('s_updauto');break;
  case 'usage': appSettings.max_cost=nm('s_maxcost',appSettings.max_cost||0);appSettings.budget_tokens=ni('s_budget',appSettings.budget_tokens||0);appSettings.budget_warn=gc('s_budgetwarn');appSettings.price_in=nm('s_pricein',appSettings.price_in||0);appSettings.price_out=nm('s_priceout',appSettings.price_out||0);appSettings.subagent_timeout_sec=ni('s_subto',appSettings.subagent_timeout_sec||0);appSettings.router_on=gc('s_router');appSettings.fast_model=gv('s_fastmodel',appSettings.fast_model||'');break;
 }
}
// ── 设置页统一组件：分组 + 行（标题/说明在左，控件在右，行间细分隔线） ──
function setRowHTML(label,control,help,cls){
  return `<div class="setrow${cls?' '+cls:''}"><div class="setrow-main">${label?`<div class="setrow-label">${label}</div>`:''}${help?`<div class="setrow-help">${help}</div>`:''}</div><div class="setrow-control">${control||''}</div></div>`;
}
function setBlockRowHTML(label,control,help){
  return `<div class="setrow setrow-block"><div class="setrow-main">${label?`<div class="setrow-label">${label}</div>`:''}${help?`<div class="setrow-help">${help}</div>`:''}</div><div class="setrow-control setrow-control-wide">${control||''}</div></div>`;
}
function setGroupHTML(title,rows,foot){
  const body=(rows||[]).filter(Boolean).join('');
  return `<div class="setgroup">${title?`<div class="setgroup-title">${title}</div>`:''}<div class="setgroup-box">${body}${foot?`<div class="setgroup-foot">${foot}</div>`:''}</div></div>`;
}
function switchRowHTML(label,id,checked,help){
  return setRowHTML(label,`<input id="${id}" type="checkbox" role="switch" aria-label="${esc(label)}" ${checked?'checked':''}>`,help);
}
// ── 运行模式：一组参数预设，真正生效的仍是底下的原始字段 ──
const PARAM_MODES=[
  {id:'chat',name:'对话模式',desc:'闲聊、问答、查资料',max_tokens:0,context_window:0,tool_profile:'core',max_tool_rounds:40},
  {id:'engineering',name:'工程模式',desc:'写代码、改仓库',max_tokens:16384,context_window:0,tool_profile:'full',max_tool_rounds:120},
  {id:'deep',name:'深度模式',desc:'大型重构、长链路任务',max_tokens:32768,context_window:0,tool_profile:'full',max_tool_rounds:240},
  {id:'plan',name:'计划模式',desc:'只读分析、方案评审',max_tokens:8192,context_window:0,tool_profile:'plan',max_tool_rounds:60,perm_mode:'plan'}
];
const TOOL_PROFILE_SHORT={auto:'工具自动',core:'精简工具',full:'全部工具',plan:'只读工具'};
function paramModeByID(id){return PARAM_MODES.find(m=>m.id===id)||null}
function paramValues(v){return {max_tokens:Number(v.max_tokens)||0,context_window:Number(v.context_window)||0,tool_profile:v.tool_profile||'auto',max_tool_rounds:Number(v.max_tool_rounds)||0}}
function modeMatches(m,v){return m.max_tokens===v.max_tokens&&m.context_window===v.context_window&&m.tool_profile===v.tool_profile&&m.max_tool_rounds===v.max_tool_rounds}
function matchParamMode(v){const hit=PARAM_MODES.find(m=>modeMatches(m,v));return hit?hit.id:'custom'}
function paramModeOf(p){const v=paramValues(p),saved=p.param_mode&&paramModeByID(p.param_mode);if(saved&&modeMatches(saved,v))return saved.id;return matchParamMode(v)}
function currentParamValues(){return paramValues({max_tokens:ni('s_maxtok',appSettings.max_tokens||0),context_window:ni('s_ctx',appSettings.context_window||0),tool_profile:gv('s_toolprofile',appSettings.tool_profile||'auto'),max_tool_rounds:ni('s_maxrounds',appSettings.max_tool_rounds||0)})}
function modeSpecText(m){return [m.max_tokens?t('{n} 输出',{n:fmtNum(m.max_tokens)}):t('输出自动'),m.context_window?fmtCtxTokens(m.context_window):t('窗口自动'),t(TOOL_PROFILE_SHORT[m.tool_profile]||m.tool_profile),t('{n} 轮',{n:m.max_tool_rounds})].join(' · ')}
function syncParamModeCards(){
  const grid=$('paramModeGrid');if(!grid)return;
  const cur=matchParamMode(currentParamValues());
  const hid=$('s_parammode');if(hid)hid.value=cur;
  grid.querySelectorAll('.mode-card').forEach(b=>{const on=b.dataset.modeId===cur;b.classList.toggle('is-active',on);b.setAttribute('aria-pressed',on?'true':'false')});
  const adv=$('paramAdvanced');if(adv&&cur==='custom')adv.open=true;
}
function paramFieldChanged(){syncParamModeCards();updateModelAutoHints()}
async function selectParamMode(id){
  const m=paramModeByID(id);if(!m)return;
  const set=(elId,val)=>{const el=$(elId);if(el)el.value=String(val)};
  set('s_maxtok',m.max_tokens);set('s_ctx',m.context_window);set('s_toolprofile',m.tool_profile);set('s_maxrounds',m.max_tool_rounds);
  syncParamModeCards();updateModelAutoHints();
  if(m.perm_mode)await choosePermMode(m.perm_mode);
  else if((appSettings.perm_mode||'ask')==='plan')await choosePermMode('ask');
  if(m.perm_mode&&(appSettings.perm_mode||'ask')!==m.perm_mode)showToast(t('任务运行中，审批模式未能切换'),true);
  markSettingsDirty();scheduleSettingsAutoSave(250);
}
const PROTOCOL_LABELS={chat:'OpenAI Chat',responses:'OpenAI Responses',anthropic:'Anthropic Messages',gemini:'Google Gemini'};
const PROTOCOL_HINTS={
  chat:'OpenAI Chat Completions：POST {BaseURL}/chat/completions，兼容 OpenAI、DeepSeek、Ollama、vLLM 等；Base URL 如 https://api.example.com/v1。',
  responses:'OpenAI Responses API：POST {BaseURL}/responses；Base URL 常用 https://api.openai.com/v1。',
  anthropic:'Anthropic Messages：POST {BaseURL}/v1/messages（x-api-key + anthropic-version）；Base URL 常用 https://api.anthropic.com。',
  gemini:'Google Gemini：POST {BaseURL}/v1beta/models/{模型}:streamGenerateContent（x-goog-api-key）；Base URL 常用 https://generativelanguage.googleapis.com。'
};
const PROTOCOL_PLACEHOLDERS={chat:'https://api.example.com/v1',responses:'https://api.openai.com/v1',anthropic:'https://api.anthropic.com',gemini:'https://generativelanguage.googleapis.com'};
function protocolLabel(v){return PROTOCOL_LABELS[v]||PROTOCOL_LABELS.chat}
function updateProtocolUI(){
  const v=gv('s_protocol','chat');
  if($('s_base'))$('s_base').placeholder=PROTOCOL_PLACEHOLDERS[v]||PROTOCOL_PLACEHOLDERS.chat;
  const hint=$('s_protocolHint');if(hint)hint.textContent=t(PROTOCOL_HINTS[v]||PROTOCOL_HINTS.chat);
}
function protocolChanged(){updateProtocolUI()}
function settingsModelHTML(){
  const p=appSettings||{};
  // 表单显示的是“正在编辑的端点”（可能是非活动端点），而不是始终显示活动端点。
  // s_provider 里的旧值可能指向已删除的端点，必须校验后再用。
  const selVal=($('s_provider')&&$('s_provider').value)||'';
  const editID=(p.providers||[]).some(x=>x.id===selVal)?selVal:(p.provider_id||'');
  const curProv=(p.providers||[]).find(x=>x.id===editID)||((p.providers||[])[0]||{});
  const proto=curProv.protocol||'chat';
  const noAuth=!!curProv.no_auth;
  const provCards=(p.providers||[]).map(x=>{
    const active=x.id===p.provider_id, selected=x.id===editID;
    const meta=[protocolLabel(x.protocol),x.has_key?t('Key 已配置'):t('无 Key'),t('{n} 个模型',{n:(x.models||[]).length})].join(' · ');
    return `<div class="prov-card${active?' is-active':''}${selected?' is-selected':''}" data-provider-id="${esc(x.id)}"><button type="button" class="prov-main" data-onclick="selectProviderCard('${esc(x.id)}')" title="${esc(t('选择此端点进行编辑'))}"><span class="prov-name">${esc(x.name)}${active?'<em class="prov-badge">'+esc(t('当前'))+'</em>':''}</span><span class="prov-url">${esc(x.base_url||t('（未填写 Base URL）'))}</span><span class="prov-meta">${esc(meta)}</span></button><span class="prov-actions"><button type="button" data-onclick="testProviderFromCard('${esc(x.id)}')" ${x.base_url?'':'disabled'}>${esc(t('测试'))}</button><button type="button" data-onclick="fetchProviderModelsFromCard('${esc(x.id)}')" ${x.base_url?'':'disabled'}>${esc(t('拉取'))}</button>${((p.providers||[]).length>1)?`<button type="button" class="danger" data-onclick="removeProviderById('${esc(x.id)}')">${esc(t('删除'))}</button>`:''}</span></div>`;
  }).join('');
  const providers=setGroupHTML(t('端点 / 提供方'),[
    setBlockRowHTML(t('已保存的端点'),`<div class="prov-list" id="provList">${provCards}</div>`,t('支持 OpenAI Chat/Responses、Anthropic Messages、Gemini 原生协议与兼容 /chat/completions 的端点；点卡片切换编辑对象，保存后生效。')),
    setRowHTML('',`<button type="button" class="primary" data-onclick="openProviderModal()">${esc(t('新增端点'))}</button><input type="hidden" id="s_provider" value="${esc(curProv.id||editID||'')}">`)
  ]);
  const endpoint=setGroupHTML(`${esc(t('端点与模型接入'))} <small>${esc(t('当前编辑：'))}<span id="s_editProvName">${esc(curProv.name||t('未选择'))}</span></small>`,[
    setBlockRowHTML('API Key',`<div class="srow"><input id="s_key" type="password" autocomplete="off" class="flex1" placeholder="${esc(noAuth?t('当前提供方免鉴权，可留空'):(curProv.has_key?t('已保存；留空保持不变，填写即覆盖'):t('尚未配置')))}"><button type="button" id="s_keyToggle" class="ghost" data-onclick="toggleKeyVisible()">${esc(t('显示'))}</button></div><div class="srow mt10"><label class="check p0"><input id="s_noauth" type="checkbox" ${noAuth?'checked':''}>${esc(t('无需 API Key（免鉴权内网网关 / 本地模型）'))}</label></div>`,t('已保存的 Key 留空不变，填写即覆盖。')),
    setBlockRowHTML(t('接入协议'),`<select id="s_protocol" data-onchange="protocolChanged()">${selOpts([['chat',t('OpenAI Chat Completions（兼容默认）')],['responses','OpenAI Responses API'],['anthropic',t('Anthropic Messages（Claude）')],['gemini',t('Google Gemini（generateContent）')]],proto)}</select><div class="help mt10" id="s_protocolHint">${esc(t(PROTOCOL_HINTS[proto]||PROTOCOL_HINTS.chat))}</div>`,t('按端点实际提供的 API 协议选择；鉴权头、请求体与流解析会随之切换。')),
    setBlockRowHTML('Base URL',`<div class="srow"><input id="s_base" class="flex1" value="${esc(curProv.base_url)}" placeholder="${esc(PROTOCOL_PLACEHOLDERS[proto]||'https://api.example.com/v1')}" data-oninput="modelInputChanged()"><button type="button" id="s_doctorBtn" data-onclick="runEndpointDoctor()">${esc(t('测试连接'))}</button></div><div id="s_doctorOut" class="diag-out mt10" hidden></div>`),
    setBlockRowHTML(t('模型 ID'),`<div class="model-picker"><div class="srow"><input id="s_model" value="${esc(curProv.model)}" placeholder="${esc(t('模型 ID（可直接手输）'))}" class="flex1" data-oninput="modelInputChanged()"><button data-onclick="refreshModelsUI()">${esc(t('拉取模型'))}</button></div><div class="srow mt10"><input id="s_modelFilter" type="search" autocomplete="off" placeholder="${esc(t('过滤模型…'))}" data-oninput="filterModelsUI()" class="flex1"><select id="s_modelList" title="${esc(t('已获取的模型：选择即填入上方模型 ID'))}" data-onchange="settingsModelSelected()"></select></div><div id="s_modelCatalog" class="help mt10"></div></div>`,t('可从端点的 /models 拉取列表；下拉选择会填入上方模型 ID，仍可手输自定义 ID。')),
    setRowHTML(t('默认工作目录'),`<div class="srow"><input id="s_workdir" value="${esc(p.work_dir)}" placeholder="C:\\Users\\me\\project" class="flex1"><button data-onclick="pickWorkDir()">${esc(t('选择'))}</button></div>`,t('新会话 / Agent 的默认工作区；会同步到当前分组。'))
  ]);
  return providers+endpoint;
}
function settingsPrefsHTML(){
  const p=appSettings||{};
  const modeNow=paramModeOf(p);
  return setGroupHTML(t('生成偏好与指令'),[
    setRowHTML(t('创造力（温度）'),`<select id="s_temp">${presetOpts([[0,t('0.0 · 稳定精确')],[0.2,t('0.2 · 很稳健')],[0.3,t('0.3 · 稳健')],[0.5,t('0.5 · 平衡')],[0.7,t('0.7 · 稍微灵活')],[1,t('1.0 · 发散')],[1.3,t('1.3 · 很有创意')],[1.5,t('1.5 · 高创意')],[2,t('2.0 · 最大发散')]],p.temperature)}</select>`,t('越低越稳定，越高越发散；不确定就选 0.5–0.7。')),
    setRowHTML(t('思考强度'),`<select id="s_effort">${selOpts([['auto',t('自动')],['low',t('低')],['medium',t('中')],['high',t('高')]],p.reasoning_effort||'auto')}</select>`,t('与输入框运行胶囊联动；这里设置的是默认值。')),
    setBlockRowHTML(t('用户全局指令'),`<textarea id="s_sysprompt" placeholder="${esc(t('回答用中文，先给结论，不要寒暄…'))}">${esc(p.system_prompt)}</textarea>`),
    setBlockRowHTML(t('运行模式'),`<div class="mode-grid" id="paramModeGrid">${PARAM_MODES.map(m=>`<button type="button" class="mode-card${modeNow===m.id?' is-active':''}" data-mode-id="${m.id}" data-onclick="selectParamMode('${m.id}')" aria-pressed="${modeNow===m.id?'true':'false'}"><b>${esc(t(m.name))}</b><small>${esc(t(m.desc))}</small><span class="mode-spec">${esc(modeSpecText(m))}</span></button>`).join('')}</div><input type="hidden" id="s_parammode" value="${esc(p.param_mode||'')}"><details class="settings-advanced" id="paramAdvanced"${modeNow==='custom'?' open':''}><summary>${esc(t('自定义参数（回复长度、上下文窗口、工具档位、提示缓存与轮次）'))}</summary><div class="setgroup-box">${setRowHTML(t('单次回复长度'),`<select id="s_maxtok" data-onchange="paramFieldChanged()">${presetOpts([[0,t('自动（按模型）')],[1024,t('1,024 · 短回答')],[2048,t('2,048 · 简短')],[4096,t('4,096 · 常规')],[8192,t('8,192 · 较长')],[16384,t('16,384 · 长回答')],[32768,t('32,768 · 很长')],[65536,t('65,536 · 超长')]],p.max_tokens)}</select>`,`<span id="s_maxtokHint">${esc(t('选「自动」会根据所选模型自动决定；手动选择则优先按你的设置。'))}</span>`)}${setRowHTML(t('记忆窗口（上下文）'),`<select id="s_ctx" data-onchange="paramFieldChanged()">${presetOpts([[0,t('自动（按模型）')],[32768,'32K'],[65536,'64K'],[128000,'128K'],[200000,'200K'],[262144,'256K'],[524288,'512K'],[1048576,'1M']],p.context_window)}</select>`,`<span id="s_ctxHint">${esc(t('选「自动」会根据 /models 元数据或模型名自动适配。'))}</span>`)}${setRowHTML(t('工具定义 profile'),`<select id="s_toolprofile" data-onchange="paramFieldChanged()">${selOpts([['auto',t('auto（按窗口）')],['core',t('core（精简）')],['full',t('full（全部）')],['plan',t('plan（只读）')]],p.tool_profile)}</select>`,`<span id="s_toolprofileHint"></span>`)}${setRowHTML(t('提示缓存'),`<select id="s_promptcache" data-onchange="paramFieldChanged()">${selOpts([['auto','auto'],['off','off'],['anthropic','anthropic cache_control']],p.prompt_cache)}</select>`)}${setRowHTML(t('工具调用最大轮次'),`<select id="s_maxrounds" data-onchange="paramFieldChanged()">${presetOpts([[0,t('自动（40 轮）')],[20,t('20 · 短任务')],[40,t('40 · 常规')],[60,'60'],[80,'80'],[120,t('120 · 推荐')],[160,'160'],[240,t('240 · 长任务')]],p.max_tool_rounds)}</select>`,t('一次对话最多允许「模型 → 工具 → 模型」的循环轮次。'))}</div></details>`,t('模式只是一组参数预设；改动任一参数会自动归为「自定义」。'))
  ]);
}
function settingsLookHTML(){
  const p=appSettings||{};
  const themeCards=THEME_CATALOG.map(th=>`<button type="button" class="theme-card" data-theme-id="${th.id}" data-onclick="selectThemeCard('${th.id}')" aria-pressed="false"><span class="theme-swatch"><i></i><i></i><i></i></span><b>${esc(t(th.name))}</b><small>${esc(t(th.desc))}</small></button>`).join('');
  const customCard=`<div class="theme-card theme-card-custom" id="themeCustomCard"><span class="theme-swatch theme-swatch-custom"><i></i><i></i><i></i></span><b>${esc(t('自定义'))}</b><small>${esc(t('背景 / 面板 / 强调色，立即预览'))}</small><div class="theme-custom-controls"><input id="s_accent_bg" type="color" title="${esc(t('背景色'))}" aria-label="${esc(t('自定义背景色'))}" data-oninput="applyCustomThemeFields()"><input id="s_accent_panel" type="color" title="${esc(t('面板色'))}" aria-label="${esc(t('自定义面板色'))}" data-oninput="applyCustomThemeFields()"><input id="s_accent" type="color" title="${esc(t('强调色'))}" aria-label="${esc(t('自定义强调色'))}" data-oninput="applyCustomThemeFields()"><input id="s_theme_save_name" class="theme-save-name" type="text" maxlength="32" placeholder="${esc(t('名称（可选）'))}" aria-label="${esc(t('主题名称'))}"><button type="button" data-onclick="saveQuickCustomTheme()">${esc(t('保存为预设'))}</button><button type="button" data-onclick="resetCustomAccent()">${esc(t('恢复默认'))}</button></div></div>`;
  const userCards=userThemes.length?userThemes.map(th=>{
    const baseLabel=th.base==='dark'?t('深色'):th.base==='hc'?t('高对比'):t('浅色');
    return `<div class="user-theme-card" data-user-theme-id="${esc(th.id)}"><span class="theme-swatch"><i></i><i></i><i></i></span><div class="user-theme-head"><b>${esc(th.name||th.id)}</b><span class="user-theme-badge">${esc(baseLabel)}</span></div>${th.description?`<small>${esc(th.description)}</small>`:''}<div class="user-theme-actions"><button type="button" class="user-theme-apply" data-onclick="selectUserThemeCard('${esc(th.id)}')">${esc(t('应用'))}</button><button type="button" class="iconbtn" title="${esc(t('删除主题'))}" aria-label="${esc(t('删除主题'))}" data-onclick="deleteUserThemeUI('${esc(th.id)}')">${ico('i-x','ico-sm')}</button></div></div>`;
  }).join(''):`<div class="user-theme-empty">${esc(t('暂无已保存的自定义主题。可在上方调色后点「保存为预设」，或点「用 AI 生成（/theme）」让助手创建。'))}</div>`;
  const userToolbar=`<div class="user-theme-toolbar"><button type="button" data-onclick="promptAIThemeUI()">${ico('i-spark','ico-sm')} ${esc(t('用 AI 生成（/theme）'))}</button><button type="button" class="ghost" data-onclick="refreshUserThemes(true)">${ico('i-refresh','ico-sm')} ${esc(t('刷新'))}</button></div>`;
  const theme=[
    setBlockRowHTML(t('主题'),`<div class="theme-grid">${themeCards}${customCard}</div><input type="hidden" id="s_theme" value="${esc(p.theme||'light')}">`,t('主题令牌集中在 app.css 的 tokens 层；切换主题只改配色，不重建会话引擎。')),
    setBlockRowHTML(t('已保存的主题'),`${userToolbar}<div class="user-theme-grid">${userCards}</div>`,t('声明式 JSON 主题保存在数据目录 themes/ 下；仅使用纯 CSS 颜色令牌，零壁纸零动画，兼顾 Win7 流畅度。'))
  ];
  const langNow=normalizeLangPref(p.language||'auto');
  const ui=[
    setRowHTML(t('界面语言'),`<select id="s_lang" data-onchange="pickLanguage(this.value)">${selOpts([['auto',t('跟随系统')],['zh-CN',t('简体中文')],['en','English']],langNow)}</select>`,t('切换后立即生效并保存，不重建当前会话；也可在命令面板中快速切换。')),
    setRowHTML(t('对话字号'),`<select id="s_fontscale">${presetOpts([[80,t('80% · 紧凑')],[90,'90%'],[100,t('100% · 默认')],[110,'110%'],[125,t('125% · 舒适')],[150,'150%'],[175,'175%'],[200,t('200% · 最大')]],p.font_scale)}</select>`,t('只调整聊天内容字号，不改变 Windows 系统 DPI。')),
    setRowHTML(t('差异预览'),`<select id="s_diff">${selOpts([['off',isEnLang()?'Off':t('关闭')],['large',t('大块变更')],['always',t('始终')]],p.diff_preview)}</select>`),
    switchRowHTML(t('Enter 发送，Shift+Enter 换行'),'s_sendenter',p.send_on_enter),
    switchRowHTML(t('显示思考过程'),'s_think',p.show_thinking),
    switchRowHTML(t('在状态栏显示成本'),'s_costboard',p.cost_board)
  ];
  const compat=[
    switchRowHTML(t('低内存模式'),'s_lowmem',p.low_memory,t('压缩历史保留并降低缓存占用')),
    switchRowHTML(t('虚拟机低资源模式'),'s_vmmode',p.vm_mode,t('禁用动画、模糊与阴影，并自动启用软件渲染')),
    switchRowHTML(t('禁用 WebView2 GPU 硬件加速'),'s_disablegpu',p.disable_gpu,t('--disable-gpu，重启生效'))
  ];
  return setGroupHTML(t('主题与外观'),theme)+setGroupHTML(t('界面与交互'),ui)+setGroupHTML(t('性能与 Win7 兼容'),compat);
}
function settingsPermHTML(){
  const p=appSettings||{};
  const approval=[
    setRowHTML(t('审批模式'),`<select id="s_permmode">${selOpts([['ask',t('每次确认')],['auto',t('自动执行')],['plan',t('只读计划')]],p.perm_mode)}</select>`,t('auto 仍会对删除、复制、解释器等中高危操作确认。确认弹窗里点「本会话不再询问」可记住当前工具的低风险确认；「始终允许」会写入 allow 规则（可放行中危，高危始终逐次确认）。')),
    switchRowHTML(t('自动放行低风险操作'),'s_autoapprove',p.auto_approve),
    setRowHTML(t('子进程沙箱'),`<select id="s_sandbox">${selOpts([['off',t('off（兼容）')],['restricted',t('restricted（推荐，去最高权限）')],['low',t('low（Low IL，只读）')]],p.sandbox_mode)}</select>`)
  ];
  const rules=[
    setBlockRowHTML(t('权限规则（每行一条）'),`<textarea id="s_permrules" placeholder="allow:run_command:go *&#10;deny:run_command:rm -rf *">${esc(p.perm_rules)}</textarea>`),
    setBlockRowHTML(t('额外可写目录（每行一条）'),`<textarea id="s_permdirs">${esc(p.perm_dirs)}</textarea>`),
    setBlockRowHTML(t('受信任的 UNC 共享前缀（每行一条，如 \\\\fileserver\\docs）'),`<textarea id="s_trustedunc" placeholder="\\\\fileserver\\docs&#10;\\\\10.0.0.5\\shared">${esc(p.trusted_unc)}</textarea>`)
  ];
  return setGroupHTML(t('权限与审批'),approval)+setGroupHTML(t('权限规则'),rules);
}
function settingsNetworkHTML(){
  const p=appSettings||{};
  const proxy=[
    setRowHTML(t('代理'),`<select id="s_proxymode">${selOpts([['system',t('跟随系统')],['direct',t('直连')],['manual',t('手动')]],p.proxy_mode)}</select>`),
    setRowHTML(t('手动代理地址'),`<input id="s_proxyurl" value="${esc(p.proxy_url)}" placeholder="http://127.0.0.1:7890">`),
    setRowHTML(t('补充根证书（PEM）'),`<div class="srow"><input id="s_tlsca" value="${esc(p.tls_extra_ca)}" placeholder="C:\\certs\\corp-root.pem" class="flex1"><button data-onclick="pickCA()">${esc(t('选择证书'))}</button></div>`),
    setRowHTML(t('网络超时'),`<select id="s_timeout">${presetOpts([[30,t('30 秒 · 快速失败')],[60,t('1 分钟')],[120,t('2 分钟')],[300,t('5 分钟 · 默认')],[600,t('10 分钟')],[900,t('15 分钟')]],p.timeout_sec)}</select>`,t('连接模型端点或下载资源的超时时间；网络慢可适当调高。')),
    switchRowHTML(t('跳过 TLS 证书校验'),'s_tlsinsecure',p.tls_insecure,t('仅排障时使用')),
    switchRowHTML(t('纯内网/离线模式'),'s_offline',p.offline_mode,t('禁用公网搜索与联网检查更新')),
    switchRowHTML(t('允许 web_fetch 访问内网域名'),'s_webfetch_intra',p.web_fetch_allow_intranet,t('支持自定义 CA 与 GBK 解码'))
  ];
  return setGroupHTML(t('网络与证书'),proxy);
}
function settingsBudgetHTML(){
  const p=appSettings||{};
  const toUsage=`<div class="settings-actions"><button type="button" data-onclick="openToolSheet('usage')">${ico('i-spark','ico-sm')} ${esc(t('打开用量统计'))}</button></div>`;
  return setGroupHTML(t('预算与成本'),[
    setRowHTML(t('单会话花费上限（美元，0=不限）'),`<input id="s_maxcost" type="number" min="0" step="0.01" value="${esc(p.max_cost)}">`),
    setRowHTML(t('单会话 token 上限'),`<select id="s_budget">${presetOpts([[0,t('不限')],[100000,t('100K · 轻量')],[250000,'250K'],[500000,t('500K · 常规')],[1000000,t('1M · 长会话')],[2000000,'2M'],[5000000,t('5M · 超大')]],p.budget_tokens)}</select>`,t('达到上限会停止本轮并提示；不确定就选不限。')),
    setRowHTML(t('输入单价（美元/百万 token）'),`<input id="s_pricein" type="number" min="0" step="0.01" value="${esc(p.price_in)}">`),
    setRowHTML(t('输出单价（美元/百万 token）'),`<input id="s_priceout" type="number" min="0" step="0.01" value="${esc(p.price_out)}">`),
    setRowHTML(t('子代理超时'),`<select id="s_subto">${presetOpts([[0,t('自动（20 分钟）')],[300,t('5 分钟')],[600,t('10 分钟')],[1200,t('20 分钟 · 默认')],[1800,t('30 分钟')],[3600,t('60 分钟')],[7200,t('120 分钟')]],p.subagent_timeout_sec)}</select>`,t('单个子代理任务的最长运行时间；超过后自动终止。')),
    setRowHTML(t('快速模型 ID（可空）'),`<input id="s_fastmodel" value="${esc(p.fast_model)}" placeholder="${esc(t('用于压缩/只读子代理'))}">`),
    switchRowHTML(t('达到 80% 时提示'),'s_budgetwarn',p.budget_warn),
    switchRowHTML(t('启用轻任务模型路由'),'s_router',p.router_on)
  ])+toUsage;
}
function settingsAutoHTML(){
  const p=appSettings||{},hooks=p.hooks||[];
  const hookRows=hooks.map((h,i)=>`<div class="hookrow"><code>${esc(h.event)}</code><span>${esc(h.match)}</span><span title="${esc(h.command)}">${esc(h.command)}</span><button class="iconbtn" title="${esc(t('删除钩子'))}" aria-label="${esc(t('删除钩子'))}" data-onclick="removeHook(${i})">${ico('i-x','ico-sm')}</button></div>`).join('');
  const exec=[
    setRowHTML(t('自动验证'),`<select id="s_verify">${selOpts([['auto',t('auto（改完跑构建/测试）')],['off','off']],p.verify_mode)}</select>`),
    setRowHTML(t('子任务并行上限'),`<select id="s_maxtasks">${presetOpts([[1,t('1 · 串行')],[2,'2'],[3,t('3 · 推荐')],[4,'4'],[6,'6'],[8,t('8 · 最多')]],p.max_sub_tasks)}</select>`,t('并行越多越快，但也更吃网络与 token 预算。'))
  ];
  const hooksGroup=[
    setBlockRowHTML(t('已配置的钩子'),hooks.length?`<div class="hooks">${hookRows}</div>`:'<span class="help">'+esc(t('还没有钩子。钩子可以在工具执行前后自动跑本地命令，例如 gofmt。'))+'</span>',t('pre_tool 非零退出会阻止本次调用；默认超时 30 秒。')),
    setRowHTML(t('事件'),`<select id="hook_event">${selOpts([['post_tool','post_tool'],['pre_tool','pre_tool'],['turn_end','turn_end']],'post_tool')}</select>`),
    setRowHTML(t('工具匹配'),`<input id="hook_match" placeholder="write_file,edit_file" value="*">`),
    setRowHTML(t('命令'),`<input id="hook_cmd" placeholder="gofmt -w .">`),
    setRowHTML('',`<button data-onclick="addHook()">${esc(t('添加钩子'))}</button>`)
  ];
  return setGroupHTML(t('执行策略'),exec)+setGroupHTML(t('工具钩子'),hooksGroup);
}
function settingsToolsHTML(){
  const p=appSettings||{};
  const update=[
    setRowHTML(t('更新源'),`<select id="s_updsource">${selOpts([['github','GitHub Releases'],['manifest',t('签名清单')]],p.update_source)}</select>`),
    setRowHTML(t('GitHub 仓库'),`<input id="s_updrepo" value="${esc(p.update_repo)}" placeholder="owner/repo">`),
    setRowHTML(t('清单地址'),`<input id="s_updurl" value="${esc(p.update_url)}" placeholder="https://…/latest.json">`),
    switchRowHTML(t('启动时检查更新'),'s_updcheck',p.check_update_on_start),
    switchRowHTML(t('发现新版本时自动下载'),'s_updauto',p.auto_download_update)
  ];
  return `${updateCardHTML()}${setGroupHTML(t('更新'),update)}<div class="setgroup"><div class="setgroup-title">${esc(t('关于'))}</div><div class="setgroup-box">${setRowHTML(t('版本'),`<span class="aboutline">WIN7 Harness v${esc(p.version)}</span>`)}${setRowHTML(t('WebView2 运行时'),`<span class="aboutline">${esc(p.runtime)}</span>`)}${setRowHTML(t('配置文件'),`<span class="aboutline">${esc(p.config_path)}</span>`)}</div></div><div class="settings-actions"><button data-onclick="showView('chat')">${esc(t('返回对话'))}</button></div>`;
}
function fmtNum(n){n=Number(n||0);if(n>=1e9)return (n/1e9).toFixed(1)+'B';if(n>=1e6)return (n/1e6).toFixed(1)+'M';if(n>=1e3)return (n/1e3).toFixed(1)+'k';return String(n)}
function money(n){return '$'+(Number(n||0)).toFixed(4)}
const UC_CNY_RATE=7.2;
function fmtCost(usd){
  const v=Number(usd||0)*(usageCurrency==='cny'?UC_CNY_RATE:1);
  const sym=usageCurrency==='cny'?'¥':'$';
  if(!(v>0))return sym+'0';
  if(v<0.01)return sym+v.toFixed(4);
  if(v<1)return sym+v.toFixed(3);
  return sym+v.toFixed(2);
}
function fmtDur(ms){
  ms=Math.max(0,Number(ms||0));
  if(ms===0)return '0s';
  if(ms<1000)return Math.round(ms)+'ms';
  const s=ms/1000;
  if(s<60)return (s>=10?Math.round(s):s.toFixed(1))+'s';
  const m=Math.floor(s/60);
  const remS=Math.round(s%60);
  if(m<60)return remS>0?(m+'m'+remS+'s'):(m+'m');
  const h=Math.floor(m/60);
  const remM=m%60;
  return remM>0?(h+'h'+remM+'m'):(h+'h');
}
function fmtRelTime(iso){
  if(!iso)return '—';
  const ts=Date.parse(iso);
  if(!Number.isFinite(ts))return '—';
  const diff=Math.max(0,Date.now()-ts);
  const min=Math.floor(diff/60000);
  if(min<1)return t('刚刚');
  if(min<60)return t('{n} 分钟前',{n:min});
  const hr=Math.floor(min/60);
  if(hr<24)return t('{n} 小时前',{n:hr});
  const day=Math.floor(hr/24);
  if(day<30)return t('{n} 天前',{n:day});
  return iso.slice(0,10);
}
function fmtPct(part,total){
  if(!(total>0)||!(part>0))return '0%';
  const p=part*100/total;
  if(p<0.1)return '<0.1%';
  return p.toFixed(1)+'%';
}
const UC_CAT_META={
  system:{label:'系统提示词',color:'var(--uc-indigo)'},
  tools_schema:{label:'工具定义',color:'var(--uc-orange)'},
  user:{label:'用户消息',color:'var(--uc-green)'},
  tool_calls:{label:'工具调用',color:'var(--uc-teal)'},
  reasoning:{label:'模型思考',color:'var(--uc-violet)'},
  answers:{label:'模型回复',color:'var(--uc-pink)'},
  ttft:{label:'模型等待',color:'var(--uc-blue)'},
  text:{label:'模型回复',color:'var(--uc-pink)'},
  toolarg:{label:'工具参数',color:'var(--uc-amber)'},
  tools:{label:'工具执行',color:'var(--uc-teal)'},
  other:{label:'其他开销',color:'var(--uc-slate)'}
};
const UC_PALETTE=['var(--uc-blue)','var(--uc-teal)','var(--uc-orange)','var(--uc-violet)','var(--uc-green)','var(--uc-pink)','var(--uc-indigo)','var(--uc-amber)'];
function ucColorClass(key){
  if(UC_CAT_META[key])return 'uc-c-'+key;
  let h=0;const s=String(key||'');
  for(let i=0;i<s.length;i++)h=(h*31+s.charCodeAt(i))|0;
  return 'uc-p-'+(Math.abs(h)%8);
}
function ucColorVar(key){
  if(UC_CAT_META[key])return UC_CAT_META[key].color;
  let h=0;const s=String(key||'');
  for(let i=0;i<s.length;i++)h=(h*31+s.charCodeAt(i))|0;
  return UC_PALETTE[Math.abs(h)%UC_PALETTE.length];
}
function renderDonutSVG(segments,centerTop,centerSub,small){
  const valid=(segments||[]).filter(s=>Number(s.value)>0);
  const total=valid.reduce((a,b)=>a+Number(b.value),0);
  let arcs=[];
  if(total>0){
    let acc=0;
    for(const s of valid){
      const pct=Number(s.value)/total*100;
      arcs.push({key:s.key,color:s.color||ucColorVar(s.key),len:pct,offset:100-acc+25});
      acc+=pct;
    }
    if(arcs.length>1){
      for(const a of arcs){
        const cut=Math.min(0.25,a.len/4);
        a.len=Math.max(0.1,a.len-cut*2);
        a.offset-=cut;
      }
    }
  }
  const circles=arcs.length
    ? arcs.map(a=>`<circle class="uc-donut-seg" data-uc-key="${esc(a.key)}" cx="21" cy="21" r="15.9155" stroke="${a.color}" stroke-dasharray="${a.len.toFixed(3)} ${(100-a.len).toFixed(3)}" stroke-dashoffset="${a.offset.toFixed(3)}"></circle>`).join('')
    : '<circle class="uc-donut-track" cx="21" cy="21" r="15.9155"></circle>';
  return `<div class="uc-donut${small?' uc-donut-sm':''}"><svg viewBox="0 0 42 42" aria-hidden="true">${circles}</svg><div class="uc-donut-center"><b>${esc(centerTop)}</b>${centerSub?`<span>${esc(centerSub)}</span>`:''}</div></div>`;
}
function renderSliceListHTML(rows){
  if(!rows||!rows.length)return '<div class="uc-empty">'+esc(t('暂无统计数据'))+'</div>';
  return `<div class="uc-sl">${rows.map(r=>`<div class="uc-sl-row${r.dim?' uc-chip-dim':''}" data-uc-key="${esc(r.key)}"><div class="uc-sl-main"><i class="uc-dot ${ucColorClass(r.key)}"></i><span class="uc-sl-label">${esc(r.label)}</span><span class="uc-sl-pct">${esc(r.pct)}</span></div><div class="uc-sl-sub">${esc(r.sub)}</div></div>`).join('')}</div>`;
}
function renderTimingStripSVG(spans,totalMs){
  const valid=(spans||[]).filter(s=>s&&Number(s.end_ms)>Number(s.start_ms));
  if(!valid.length)return '';
  let sum=0;for(const s of valid)sum+=Number(s.end_ms)-Number(s.start_ms);
  if(!(sum>0))return '';
  let x=0;
  const rects=valid.map(s=>{
    const dur=Number(s.end_ms)-Number(s.start_ms);
    const w=dur/sum*1000;
    const rx=x;x+=w;
    const meta=UC_CAT_META[s.kind]||{label:s.kind,color:'var(--uc-slate)'};
    return `<rect class="uc-tstrip-seg" data-uc-key="${esc(s.kind)}" x="${rx.toFixed(2)}" y="0" width="${Math.max(0.8,w).toFixed(2)}" height="12" fill="${meta.color}"><title>${esc(t(meta.label)+' '+fmtDur(dur))}</title></rect>`;
  }).join('');
  const axisTotal=totalMs>0?totalMs:sum;
  const ticks=[0,0.25,0.5,0.75,1].map(f=>`<span>${f===0?'0':fmtDur(axisTotal*f)}</span>`).join('');
  return `<div class="uc-tstrip"><svg class="uc-tstrip-svg" viewBox="0 0 1000 12" preserveAspectRatio="none" aria-label="${esc(t('耗时时间条'))}">${rects}</svg><div class="uc-tstrip-axis">${ticks}</div></div>`;
}
function renderStackedBarSVG(parts,winTokens,limitTokens){
  const denom=winTokens>0?winTokens:Math.max(1,(parts||[]).reduce((a,b)=>a+Number(b.value||0),0));
  let x=0;
  const rects=(parts||[]).filter(p=>Number(p.value)>0).map(p=>{
    const w=Math.min(1000-x,Number(p.value)/denom*1000);
    const rx=x;x+=w;
    const meta=UC_CAT_META[p.key]||{label:p.key,color:ucColorVar(p.key)};
    return `<rect class="uc-stacked-seg" data-uc-key="${esc(p.key)}" x="${rx.toFixed(2)}" y="0" width="${Math.max(1,w).toFixed(2)}" height="14" fill="${meta.color}"><title>${esc(t(meta.label)+' ≈'+fmtNum(p.value))}</title></rect>`;
  }).join('');
  let limitLine='';
  if(limitTokens>0&&winTokens>0&&limitTokens<winTokens){
    const lx=(limitTokens/winTokens*1000).toFixed(2);
    limitLine=`<line x1="${lx}" y1="0" x2="${lx}" y2="14" stroke="var(--status-warn)" stroke-width="2"><title>${esc(t('自动压缩阈值 ≈{n}',{n:fmtNum(limitTokens)}))}</title></line>`;
  }
  return `<svg class="uc-stacked-svg" viewBox="0 0 1000 14" preserveAspectRatio="none" aria-label="${esc(t('当前上下文占比条'))}">${rects}${limitLine}</svg>`;
}
function shiftDayStr(dayStr,deltaDays){
  const parts=String(dayStr||'').split('-').map(Number);
  if(parts.length!==3||!parts[0])return '';
  const dt=new Date(parts[0],parts[1]-1,parts[2]);
  dt.setDate(dt.getDate()+deltaDays);
  const y=dt.getFullYear(),m=String(dt.getMonth()+1).padStart(2,'0'),d=String(dt.getDate()).padStart(2,'0');
  return y+'-'+m+'-'+d;
}
function render7DayChartSVG(daysList,todayStr){
  const byKey={};for(const d of (daysList||[]))byKey[d.key]=d;
  const cols=[];
  for(let i=-6;i<=0;i++){
    const k=shiftDayStr(todayStr,i);
    cols.push({key:k,entry:byKey[k]||{tokens:0,cost_usd:0,sessions:0}});
  }
  const hasData=cols.some(c=>Number(c.entry.tokens)>0||Number(c.entry.cost_usd)>0);
  if(!hasData)return '<div class="uc-empty">'+esc(t('近 7 天暂无用量数据'))+'</div>';
  let maxTok=0,maxCost=0;
  for(const c of cols){
    if(Number(c.entry.tokens)>maxTok)maxTok=Number(c.entry.tokens);
    if(Number(c.entry.cost_usd)>maxCost)maxCost=Number(c.entry.cost_usd);
  }
  const top=16,bot=126,h=bot-top,left=42,right=316,w=right-left,step=w/cols.length;
  const grids=[0,0.25,0.5,0.75,1].map(f=>{
    const y=(bot-h*f).toFixed(1);
    const tLbl=f===0?'0':fmtNum(Math.round(maxTok*f));
    const cLbl=maxCost>0?(f===0?'0':fmtCost(maxCost*f)):'—';
    return `<line class="uc-7d-grid" x1="${left}" y1="${y}" x2="${right}" y2="${y}"></line><text class="uc-7d-axis" x="${left-4}" y="${Number(y)+3}" text-anchor="end">${esc(tLbl)}</text><text class="uc-7d-axis" x="${right+4}" y="${Number(y)+3}" text-anchor="start">${esc(cLbl)}</text>`;
  }).join('');
  const bars=cols.map((c,idx)=>{
    const cx=left+idx*step+step/2;
    const tok=Number(c.entry.tokens||0),cost=Number(c.entry.cost_usd||0);
    const th=maxTok>0&&tok>0?Math.max(3,tok/maxTok*h):0;
    const ch=maxCost>0&&cost>0?Math.max(3,cost/maxCost*h):0;
    const tip=`${c.key}\nToken ${fmtNum(tok)}\n${t('费用')} ${fmtCost(cost)}`;
    return `<g><title>${esc(tip)}</title><rect class="uc-7d-bar-tok" x="${(cx-10).toFixed(1)}" y="${(bot-th).toFixed(1)}" width="9" height="${th.toFixed(1)}" rx="2"></rect><rect class="uc-7d-bar-cost" x="${(cx+1).toFixed(1)}" y="${(bot-ch).toFixed(1)}" width="9" height="${ch.toFixed(1)}" rx="2"></rect><text class="uc-7d-axis" x="${cx.toFixed(1)}" y="142" text-anchor="middle">${esc(c.key.slice(5))}</text></g>`;
  }).join('');
  return `<svg class="uc-7d-svg" viewBox="0 0 364 150" aria-label="${esc(t('近 7 天用量柱状图'))}">${grids}${bars}</svg><div class="uc-7d-key"><span class="uc-7d-key-item"><i class="uc-dot uc-7d-sw-tok"></i>Token</span><span class="uc-7d-key-item"><i class="uc-dot uc-7d-sw-cost"></i>${esc(t('费用'))}</span></div>`;
}
function renderHeatmapHTML(daysList,metric,selectedDay,todayStr){
  const byKey={};for(const d of (daysList||[]))byKey[d.key]=d;
  const parts=String(todayStr||'').split('-').map(Number);
  const todayDt=parts.length===3?new Date(parts[0],parts[1]-1,parts[2]):new Date();
  const wd=(todayDt.getDay()+6)%7; // Monday=0
  const endSun=new Date(todayDt);endSun.setDate(todayDt.getDate()+(6-wd));
  const totalWeeks=12;
  const startMon=new Date(endSun);startMon.setDate(endSun.getDate()-(totalWeeks*7-1));
  const cols=[];let maxVal=0;
  for(let w=0;w<totalWeeks;w++){
    const col=[];
    for(let r=0;r<7;r++){
      const dt=new Date(startMon);dt.setDate(startMon.getDate()+w*7+r);
      const y=dt.getFullYear(),m=String(dt.getMonth()+1).padStart(2,'0'),d=String(dt.getDate()).padStart(2,'0');
      const k=y+'-'+m+'-'+d;
      const future=k>todayStr;
      const entry=byKey[k];
      const val=entry?(metric==='sessions'?Number(entry.sessions||0):Number(entry.tokens||0)):0;
      if(!future&&val>maxVal)maxVal=val;
      col.push({key:k,future,entry,val});
    }
    cols.push(col);
  }
  const lvlOf=v=>!(v>0)||!(maxVal>0)?0:Math.min(4,Math.ceil(v/maxVal*4));
  // 列宽只有 14px+4px，相邻月份的绝对定位标签会叠成"9月10月"；
  // 至少隔 3 列再标一次月份，保证文字不越界。
  let lastMonCol=-99;
  const colsHTML=cols.map((col,wi)=>{
    const opens=wi===0||col[0].key.slice(0,7)!==col[6].key.slice(0,7)||col[0].key.slice(8)==='01';
    const showMon=opens&&wi-lastMonCol>=3;
    if(showMon)lastMonCol=wi;
    const monLbl=showMon?`<span class="uc-heat-mon">${esc(t('{m}月',{m:Number(col[6].key.slice(5,7))}))}</span>`:'';
    const cells=col.map(c=>{
      if(c.future)return '<span class="uc-heat-cell uc-heat-future" aria-hidden="true"></span>';
      if(!c.entry||!(c.val>0))return `<span class="uc-heat-cell uc-heat-0" title="${esc(c.key)}"></span>`;
      const lvl=lvlOf(c.val);
      const on=selectedDay===c.key?' uc-heat-on':'';
      const tip=t('{d} · {n} 会话 · {t} tok',{d:c.key,n:c.entry.sessions||0,t:fmtNum(c.entry.tokens||0)});
      return `<button type="button" class="uc-heat-cell uc-heat-${lvl}${on}" data-day="${esc(c.key)}" title="${esc(tip)}" aria-label="${esc(tip)}" data-onclick="toggleUsageHeatDay(this.dataset.day)"></button>`;
    }).join('');
    return `<div class="uc-heat-col">${monLbl}${cells}</div>`;
  }).join('');
  return `<div class="uc-heat-wrap"><div class="uc-heat-grid"><div class="uc-heat-wds"><span class="uc-heat-wd">${esc(t('一'))}</span><span class="uc-heat-wd"></span><span class="uc-heat-wd">${esc(t('三'))}</span><span class="uc-heat-wd"></span><span class="uc-heat-wd">${esc(t('五'))}</span><span class="uc-heat-wd"></span><span class="uc-heat-wd"></span></div>${colsHTML}</div><div class="uc-heat-legend"><span>${esc(t('少'))}</span><span class="uc-heat-cell uc-heat-0"></span><span class="uc-heat-cell uc-heat-1"></span><span class="uc-heat-cell uc-heat-2"></span><span class="uc-heat-cell uc-heat-3"></span><span class="uc-heat-cell uc-heat-4"></span><span>${esc(t('多'))}</span></div></div>`;
}
function renderTallyCardHTML(title,iconName,items,kind,selectedName,summaryText){
  const list=(items||[]).slice(0,24);
  const maxV=list.reduce((m,x)=>Math.max(m,Number(x.count!=null?x.count:x.tokens||0)),0);
  const rows=list.length?list.map(x=>{
    const val=Number(x.count!=null?x.count:x.tokens||0);
    const pct=maxV>0?Math.max(4,Math.round(val*100/maxV)):0;
    const on=selectedName===x.name?' active':'';
    const countTxt=x.count!=null?('×'+fmtNum(val)):(fmtNum(val)+' · '+t('{n} 会话',{n:x.sessions}));
    const color=ucColorVar(x.name);
    return `<button type="button" class="uc-tally-row${on}" data-kind="${esc(kind)}" data-name="${esc(x.name)}" data-onclick="toggleUsageOvPick(this.dataset.kind,this.dataset.name)"><div class="uc-tally-top"><i class="uc-dot uc-dot-round ${ucColorClass(x.name)}"></i><span class="uc-tally-name">${esc(x.name)}</span><span class="uc-tally-count">${esc(countTxt)}</span></div><svg class="uc-tally-bar-svg" viewBox="0 0 100 3" preserveAspectRatio="none" aria-hidden="true"><rect x="0" y="0" width="${pct}" height="3" rx="1.5" fill="${color}" opacity="0.55"></rect></svg></button>`;
  }).join(''):'<div class="uc-empty">'+esc(t('暂无记录'))+'</div>';
  return `<div class="uc-card uc-ov-tile"><div class="uc-card-head"><span class="uc-card-title">${ico(iconName,'ico-sm')}${esc(title)}</span><span class="uc-card-meta">${esc(summaryText)}</span></div><div class="uc-ov-tile-body">${rows}</div></div>`;
}
function renderSessionCardHTML(s){
  const pct=s.context_window>0?Math.min(100,Math.round((s.context_total||0)*100/s.context_window)):0;
  const donut=renderDonutSVG((s.parts||[]).map(p=>({key:p.key,value:p.value})),pct+'%',fmtNum(s.context_total||0),true);
  const curTag=s.current?'<span class="uc-sess-tag uc-sess-tag-cur">'+esc(t('当前'))+'</span>':'';
  const archTag=s.archived?'<span class="uc-sess-tag">'+esc(t('已归档'))+'</span>':'';
  const grpTag=s.group?`<span class="uc-sess-tag">${esc(s.group)}</span>`:'';
  const prev=s.last_user?`<div class="uc-sess-preview">${esc(t('最后消息：'))}${esc(s.last_user)}</div>`:'';
  return `<button type="button" class="uc-sess-card${s.current?' current':''}" data-id="${esc(s.id)}" data-onclick="openUsageSession(this.dataset.id)"><div class="uc-sess-head"><span class="uc-sess-title">${esc(s.title||t('未命名会话'))}</span><span class="uc-sess-time">${esc(fmtRelTime(s.updated))}</span></div><div class="uc-sess-tags">${curTag}${archTag}${grpTag}</div><div class="uc-sess-body">${donut}<div class="uc-sess-stats"><div class="uc-sess-stat"><span>${esc(t('轮次 / 步数'))}</span><b>${esc(t('{a} 轮 · {b} 步',{a:s.turns||0,b:s.steps||0}))}</b></div><div class="uc-sess-stat"><span>${esc(t('Token 总用量'))}</span><b>${fmtNum(s.tokens||0)}</b></div><div class="uc-sess-stat"><span>${esc(t('预估费用'))}</span><b>${fmtCost(s.cost_usd||0)}</b></div></div></div>${prev}</button>`;
}
function bindUsageHoverSync(root){
  if(!root||root._ucHoverBound)return;
  root._ucHoverBound=true;
  root.addEventListener('mouseover',e=>{
    const box=e.target&&e.target.closest?e.target.closest('[data-uc-hover]'):null;
    const item=e.target&&e.target.closest?e.target.closest('[data-uc-key]'):null;
    if(!box||!item)return;
    const key=item.getAttribute('data-uc-key');
    box.classList.add('uc-hover-on');
    box.querySelectorAll('[data-uc-key]').forEach(el=>el.classList.toggle('is-active',el.getAttribute('data-uc-key')===key));
  });
  root.addEventListener('mouseout',e=>{
    const box=e.target&&e.target.closest?e.target.closest('[data-uc-hover]'):null;
    if(!box)return;
    if(e.relatedTarget&&box.contains(e.relatedTarget)){
      if(!e.relatedTarget.closest||!e.relatedTarget.closest('[data-uc-key]')){
        box.classList.remove('uc-hover-on');
        box.querySelectorAll('.is-active').forEach(el=>el.classList.remove('is-active'));
      }
      return;
    }
    box.classList.remove('uc-hover-on');
    box.querySelectorAll('.is-active').forEach(el=>el.classList.remove('is-active'));
  });
}
function setUsageMode(m){usageMode=m==='overview'?'overview':'session';renderUsage()}
function setUsageCurrency(c){usageCurrency=c==='cny'?'cny':'usd';lsSet('win7h.usage.currency',usageCurrency);renderUsage()}
function setUsageRange(r){usageRange=r||'30d';usageOverviewCache=null;renderUsage()}
function setUsageHeatMetric(m){usageHeatMetric=m==='sessions'?'sessions':'tokens';renderUsageOverviewView()}
function toggleUsageHeatDay(d){usageDay=(usageDay===d?'':d);renderUsageOverviewView()}
function setUsageOvCoverage(v){usageCoverage=v||'all';usageOverviewCache=null;renderUsage()}
function setUsageOvSort(s){usageSort=s||'recent';renderUsageOverviewView()}
function setUsageOvSearch(v){usageQuery=v||'';renderUsageOverviewList()}
function toggleUsageOvGroup(g){usageGroup=(usageGroup===g?'':g);renderUsageOverviewView()}
function toggleUsageOvPick(kind,name){
  if(kind==='group'){toggleUsageOvGroup(name);return}
  if(usagePick&&usagePick.kind===kind&&usagePick.name===name)usagePick=null;
  else usagePick={kind,name};
  renderUsageOverviewView();
}
function clearUsageOvFilters(){usageDay='';usageGroup='';usagePick=null;usageQuery='';renderUsageOverviewView()}
async function openUsageSession(id){
  if(!id)return;
  if(busy){showToast(t('当前会话正在生成，请先停止后再切换'),true);return}
  await selectSession(id);
}
function renderUsageHeaderHTML(showRange){
  const rangeBtns=showRange?`<div class="uc-seg" role="group" aria-label="${esc(t('时间范围'))}">${[['today',t('今天')],['7d',t('近 7 天')],['30d',t('近 30 天')],['all',t('全部')]].map(([k,lbl])=>`<button type="button" class="uc-seg-btn${usageRange===k?' active':''}" data-range="${k}" data-onclick="setUsageRange(this.dataset.range)">${esc(lbl)}</button>`).join('')}</div>`:'';
  return `<div class="uc-head"><div class="uc-seg" role="group" aria-label="${esc(t('视图模式'))}"><button type="button" class="uc-seg-btn${usageMode==='session'?' active':''}" data-onclick="setUsageMode('session')">${esc(t('本会话'))}</button><button type="button" class="uc-seg-btn${usageMode==='overview'?' active':''}" data-onclick="setUsageMode('overview')">${esc(t('跨会话洞察'))}</button></div><div class="uc-head-right">${rangeBtns}<div class="uc-seg" role="group" aria-label="${esc(t('币种'))}"><button type="button" class="uc-seg-btn${usageCurrency==='usd'?' active':''}" data-onclick="setUsageCurrency('usd')">$ USD</button><button type="button" class="uc-seg-btn${usageCurrency==='cny'?' active':''}" data-onclick="setUsageCurrency('cny')">¥ CNY</button></div><button type="button" class="uc-pill uc-pill-btn" data-onclick="setSettingsTab('budget')">${ico('i-gear','ico-sm')}${esc(t('单价与预算'))}</button></div></div>`;
}
function renderUsageTokenCardHTML(parts,tokIn,tokOut,hitRate,subMeta){
  const list=(parts||[]).filter(p=>Number(p.value)>0);
  const total=list.reduce((a,b)=>a+Number(b.value),0)||((tokIn||0)+(tokOut||0));
  const segs=list.map(p=>({key:p.key,value:p.value}));
  const rows=list.map(p=>{
    const meta=UC_CAT_META[p.key]||{label:p.key};
    return {key:p.key,label:t(meta.label),pct:fmtPct(p.value,total),sub:'≈'+fmtNum(p.value)};
  });
  const hitTxt=hitRate!=null?t('缓存命中 {n}%',{n:Number(hitRate).toFixed(1)}):(subMeta||'');
  return `<div class="uc-card" data-uc-hover="tokens"><div class="uc-card-head"><span class="uc-card-title">${ico('i-spark','ico-sm')}${esc(t('Token 统计'))}</span>${hitTxt?`<span class="uc-card-meta">${esc(hitTxt)}</span>`:''}</div><div class="uc-donut-row">${renderDonutSVG(segs,fmtNum(total),t('总用量'),false)}${renderSliceListHTML(rows)}</div></div>`;
}
function renderUsageTimingCardHTML(tm,note){
  tm=tm||{};
  const wall=Number(tm.wall_ms||0);
  const ttft=Number(tm.ttft_ms||0),reason=Number(tm.reasoning_ms||0),txt=Number(tm.text_ms||0),targ=Number(tm.tool_arg_ms||0),tools=Number(tm.tool_ms||0);
  const known=ttft+reason+txt+targ+tools;
  const other=Math.max(0,wall-known);
  const segs=[
    {key:'ttft',value:ttft,label:t('模型等待'),sub:`${fmtDur(ttft)} · ${t('{n} 次',{n:tm.model_calls||0})}`},
    {key:'reasoning',value:reason,label:t('模型思考'),sub:`${fmtDur(reason)} · ${t('{n} 段',{n:tm.reasoning_blocks||0})}`},
    {key:'text',value:txt,label:t('模型回复'),sub:`${fmtDur(txt)} · ${t('{n} 段',{n:tm.text_blocks||0})}`},
    {key:'toolarg',value:targ,label:t('工具参数'),sub:`${fmtDur(targ)} · ${t('{n} 次',{n:tm.tool_arg_blocks||0})}`},
    {key:'tools',value:tools,label:t('工具执行'),sub:`${fmtDur(tools)} · ${t('{n} 次',{n:tm.tool_calls||0})}`},
    {key:'other',value:other,label:t('其他开销'),sub:fmtDur(other)}
  ];
  const rows=segs.map(s=>({key:s.key,label:s.label,pct:fmtPct(s.value,wall),sub:wall>0?s.sub:'—',dim:!(s.value>0)}));
  const tps=Number(tm.tps||0);
  const meta=tps>0?t('输出速度 {n} tok/s',{n:tps>=10?Math.round(tps):tps.toFixed(1)}):(note||'');
  return `<div class="uc-card" data-uc-hover="timing"><div class="uc-card-head"><span class="uc-card-title">${ico('i-clock','ico-sm')}${esc(t('耗时统计'))}</span>${meta?`<span class="uc-card-meta">${esc(meta)}</span>`:''}</div><div class="uc-donut-row">${renderDonutSVG(segs.filter(s=>s.value>0),wall>0?fmtDur(wall):'—',t('活跃时长'),false)}${renderSliceListHTML(rows)}</div>${renderTimingStripSVG(tm.spans,wall)}</div>`;
}
function renderUsageSessionView(u){
  const c=sectionTarget('usageContent');if(!c)return;
  if(!u.ready){
    const sc=u.session_count||0;
    c.innerHTML=renderUsageHeaderHTML(false)+`<div class="uc-card"><div class="uc-card-head"><span class="uc-card-title">${ico('i-spark','ico-sm')}${esc(t('本会话用量与成本'))}</span></div><p class="help">${esc(u.note||t('尚未配置模型或当前会话没有可用引擎。'))}</p><div class="settings-actions mt12"><button type="button" class="primary" data-onclick="setSettingsTab('model')">${esc(t('去配置模型'))}</button>${sc>0?'<button type="button" data-onclick="setUsageMode(\'overview\')">'+esc(t('查看跨会话洞察（{n} 个会话）',{n:sc}))+'</button>':''}</div></div><p id="usageMsg" class="settings-foot"></p>`;
    return;
  }
  const cs=u.context_stats||{};
  const topTools=(cs.top_tools||[]).slice(0,5);
  const topCmds=(cs.top_commands||[]).slice(0,5);
  const toolChips=topTools.length?topTools.map(x=>`<span class="uc-chip"><i class="uc-dot ${ucColorClass(x.name)}"></i><span>${esc(x.name)}</span><b>${x.count}</b></span>`).join(''):'<span class="help">'+esc(t('暂无工具调用'))+'</span>';
  const cmdChips=topCmds.length?topCmds.map(x=>`<span class="uc-chip"><i class="uc-dot ${ucColorClass(x.name)}"></i><span>${esc(x.name)}</span><b>${x.count}</b></span>`).join(''):'<span class="help">'+esc(t('暂无命令执行'))+'</span>';
  const ioTotal=(cs.user_inputs||0)+(cs.file_reads||0)+(cs.file_writes||0)+(cs.file_searches||0)+(cs.images||0);
  const totalTok=(u.tok_in||0)+(u.tok_out||0);
  const subTok=(u.sub_tok_in||0)+(u.sub_tok_out||0);
  const fastTok=(u.fast_tok_in||0)+(u.fast_tok_out||0);
  const totalCost=(u.cost||0)+(u.sub_cost||0)+(u.fast_cost||0);
  const pr=u.pricing||{};
  const priceTag=pr.precise?t('自定义单价（输入 {in}/M · 输出 {out}/M）',{in:fmtCost(pr.in),out:fmtCost(pr.out)}):t('按保守默认价估算（输入 {in}/M · 输出 {out}/M）',{in:fmtCost(pr.in||1),out:fmtCost(pr.out||3)});
  const savedCost=Math.max(0,(u.cost_plain||0)-(u.cost||0));
  const bg=u.budget||{};
  const budgetNote=bg.limit_cost>0||bg.limit_tokens>0?`<span class="uc-pill${bg.exceeded?' uc-pill-bad':(bg.warn?' uc-pill-warn':'')}">${esc(t('预算已用 {n}%',{n:Math.round((bg.used_ratio||0)*100)}))}</span>`:'';

  const statsCard=`<div class="uc-card"><div class="uc-card-head"><span class="uc-card-title">${ico('i-list','ico-sm')}${esc(t('会话统计'))}</span><span class="uc-card-meta">${esc(u.model||'—')}</span>${budgetNote}</div><div class="uc-core"><div class="uc-core-tile uc-core-turns"><b>${u.turns||0}</b><span>${esc(t('调用轮次'))}</span></div><div class="uc-core-tile uc-core-steps"><b>${cs.steps||0}</b><span>${esc(t('执行步数'))}</span></div><div class="uc-core-tile uc-core-skills"><b>${cs.skill_loads||0}</b><span>${esc(t('技能加载'))}</span></div><div class="uc-core-tile uc-core-answers"><b>${cs.answers||0}</b><span>${esc(t('模型回答'))}</span></div><div class="uc-core-tile uc-core-events"><span>${esc(t('上下文事件'))}</span><div class="uc-core-events-row"><span class="uc-ev-inject">${esc(t('前缀稳定 {a}/{b}',{a:fmtNum(u.prefix_chars||0),b:fmtNum(u.prefix_total||0)}))}</span><span class="uc-ev-sep">/</span><span class="uc-ev-compact">${esc(t('压缩 {n}',{n:u.compact_count||0}))}</span><span class="uc-ev-sep">/</span><span class="uc-ev-prune">${esc(t('断开 {n}',{n:u.prefix_breaks||0}))}</span></div></div></div><div class="uc-ledger"><div class="uc-ledger-block"><div class="uc-ledger-head"><b>${esc(t('输入与文件活动'))}</b><span class="uc-ledger-total">${ioTotal}</span></div><div class="uc-chips"><span class="uc-chip"><i class="uc-dot uc-c-user"></i><span>${esc(t('用户输入'))}</span><b>${cs.user_inputs||0}</b></span><span class="uc-chip"><i class="uc-dot uc-c-read"></i><span>${esc(t('读文件'))}</span><b>${cs.file_reads||0}</b></span><span class="uc-chip"><i class="uc-dot uc-c-write"></i><span>${esc(t('写文件'))}</span><b>${cs.file_writes||0}</b></span><span class="uc-chip${cs.file_searches?'':' uc-chip-dim'}"><i class="uc-dot uc-c-search"></i><span>${esc(t('搜索'))}</span><b>${cs.file_searches||0}</b></span>${cs.images?`<span class="uc-chip"><i class="uc-dot uc-c-image"></i><span>${esc(t('图片'))}</span><b>${cs.images}</b></span>`:''}</div></div><div class="uc-ledger-block"><div class="uc-ledger-head"><b>${esc(t('工具调用'))}</b><span class="uc-ledger-total">${cs.tool_calls||0}</span></div><div class="uc-chips">${toolChips}</div></div><div class="uc-ledger-block"><div class="uc-ledger-head"><b>${esc(t('命令执行'))}</b><span class="uc-ledger-total">${cs.command_runs||0}</span></div><div class="uc-chips">${cmdChips}</div></div><div class="uc-ledger-block"><div class="uc-ledger-head"><b>${esc(t('用量与费用'))}</b><span class="uc-ledger-total">${fmtNum(totalTok+subTok+fastTok)} / ${fmtCost(totalCost)}</span></div><div class="uc-fleet-rows"><div class="uc-fleet-row"><span>${esc(t('主对话（输入 {a} / 输出 {b}）',{a:fmtNum(u.tok_in||0),b:fmtNum(u.tok_out||0)}))}</span><b>${fmtNum(totalTok)} / ${fmtCost(u.cost||0)}</b></div><div class="uc-fleet-row"><span>${esc(t('轻任务路由（{state} · {n} 轮）',{state:u.router_on?(u.fast_model||t('已开启')):t('关闭'),n:u.fast_turns||0}))}</span><b>${fastTok?fmtNum(fastTok)+' / '+fmtCost(u.fast_cost||0):'—'}</b></div><div class="uc-fleet-row"><span>${esc(t('子代理（{n} 轮）',{n:u.sub_turns||0}))}</span><b>${subTok?fmtNum(subTok)+' / '+fmtCost(u.sub_cost||0):'—'}</b></div></div></div></div><div class="uc-billing-strip"><span>${esc(t('缓存命中：'))}<b>${((u.hit_rate||0)*100).toFixed(1)}%</b> ${esc(t('累计（最近 {a}%，命中 {b} tok）',{a:((u.last_hit||0)*100).toFixed(1),b:fmtNum(u.cached||0)}))}</span><span>${esc(t('无缓存需'))} <b>${fmtCost(u.cost_plain||0)}</b>${esc(t('，已省'))} <b>${fmtCost(savedCost)}</b></span><span>${esc(priceTag)}</span></div></div>`;

  const twoCol=`<div class="uc-two-col">${renderUsageTokenCardHTML(u.token_parts,u.tok_in,u.tok_out,(u.hit_rate||0)*100)}${renderUsageTimingCardHTML(u.timing,u.throughput)}</div>`;

  const cc=u.current_context||{};
  const ccParts=cc.parts||[];
  const ccTotal=Number(cc.total||0);
  const ccWin=Number(cc.window||0);
  const ccLegend=ccParts.map(p=>{
    const meta=UC_CAT_META[p.key]||{label:p.key};
    return `<div class="uc-legend-item" data-uc-key="${esc(p.key)}"><i class="uc-dot ${ucColorClass(p.key)}"></i><span class="uc-legend-name">${esc(t(meta.label))}</span><span class="uc-legend-val">≈${fmtNum(p.value)} · ${fmtPct(p.value,ccWin||ccTotal)}</span></div>`;
  }).join('');
  const secs=(cc.prompt_sections||[]).map(s=>`<div class="uc-prompt-sec"><span>${esc(s.title||s.id)}</span><small>≈${fmtNum(s.tokens||0)} tok · ${esc(s.stable?t('稳定'):t('动态'))}</small></div>`).join('');
  const ctxCard=`<div class="uc-card" data-uc-hover="ctx"><div class="uc-card-head"><span class="uc-card-title">${ico('i-panel','ico-sm')}${esc(t('当前上下文'))}</span><span class="uc-card-meta">${esc(u.model||'—')}${cc.limit?' · '+esc(t('压缩阈值 ≈{n}',{n:fmtNum(cc.limit)})):''}</span></div><div class="uc-ctx-hero"><b>≈${fmtNum(ccTotal)}</b><span>/ ${ccWin?fmtNum(ccWin):'—'} tokens</span><span class="uc-ctx-pct"><b>${Number(cc.occupancy_pct||0).toFixed(1)}%</b>${esc(t('已占用'))}</span></div>${renderStackedBarSVG(ccParts,ccWin,cc.limit)}<div class="uc-legend">${ccLegend||'<span class="help">'+esc(t('暂无上下文内容'))+'</span>'}</div>${secs?`<details class="uc-prompt-details"><summary>${esc(t('系统提示分段明细（{n} 段）',{n:cc.prompt_sections.length}))}</summary><div class="uc-prompt-list">${secs}</div></details>`:''}</div>`;

  const tools=u.tool_stats||[];
  const toolRows=tools.map(t=>`<tr><td><code class="txt-accent2">${esc(t.name)}</code></td><td>${t.calls}</td><td>${t.fails}</td><td>${t.avg_ms}ms</td><td>${t.max_ms}ms</td><td>${t.total_ms}ms</td></tr>`).join('')||'<tr><td colspan="6" class="txt-muted">'+esc(t('还没有工具调用数据。'))+'</td></tr>';
  const toolTable=`<div class="uc-card"><div class="uc-card-head"><span class="uc-card-title">${ico('i-tool','ico-sm')}${esc(t('工具耗时明细'))}</span><span class="uc-card-meta">${esc(t('按总耗时降序'))}</span></div><div class="table-wrap"><table class="usage-table"><thead><tr><th>${esc(t('工具'))}</th><th>${esc(t('调用'))}</th><th>${esc(t('失败'))}</th><th>${esc(t('平均'))}</th><th>${esc(t('最大'))}</th><th>${esc(t('总计'))}</th></tr></thead><tbody>${toolRows}</tbody></table></div></div>`;

  c.innerHTML=renderUsageHeaderHTML(false)+statsCard+twoCol+ctxCard+toolTable+'<p id="usageMsg" class="settings-foot"></p>';
  c.querySelectorAll('[data-uc-hover]').forEach(bindUsageHoverSync);
  setUsageMsg('');
}
function renderUsageOverviewView(){
  const c=sectionTarget('usageContent');const ov=usageOverviewCache;
  if(!c||!ov)return;
  const sum=ov.summary||{};
  const tm=ov.timing||{};
  const kpis=`<div class="uc-ov-kpis"><div class="uc-ov-kpi"><span class="uc-ov-kpi-label">${esc(t('全部会话'))}</span><span class="uc-ov-kpi-val">${sum.sessions||0}</span><span class="uc-ov-kpi-sub">${esc(t('已归档 {n} 个',{n:sum.archived_count||0}))}</span></div><div class="uc-ov-kpi"><span class="uc-ov-kpi-label">${esc(t('Token 消耗'))}</span><span class="uc-ov-kpi-val">${fmtNum(sum.tokens||0)}</span><span class="uc-ov-kpi-sub">${esc(t('轮次 {n}',{n:fmtNum(sum.turns||0)}))}</span></div><div class="uc-ov-kpi"><span class="uc-ov-kpi-label">${esc(t('预估费用'))}</span><span class="uc-ov-kpi-val">${fmtCost(sum.cost_usd||0)}</span><span class="uc-ov-kpi-sub">${esc(t('{a}/{b} 个会话',{a:sum.priced_sessions||0,b:sum.sessions||0}))}</span></div><div class="uc-ov-kpi"><span class="uc-ov-kpi-label">${esc(t('缓存命中'))}</span><span class="uc-ov-kpi-val">${Number(sum.cache_hit||0).toFixed(1)}%</span><span class="uc-ov-kpi-sub">${esc(t('含 {n} 个会话',{n:sum.usage_sessions||0}))}</span></div><div class="uc-ov-kpi"><span class="uc-ov-kpi-label">${esc(t('工具调用'))}</span><span class="uc-ov-kpi-val">${fmtNum(sum.tool_calls||0)}</span><span class="uc-ov-kpi-sub">${esc(t('耗时 {v}',{v:fmtDur(sum.tools_ms||0)}))}</span></div><div class="uc-ov-kpi"><span class="uc-ov-kpi-label">${esc(t('活跃时长'))}</span><span class="uc-ov-kpi-val">${fmtDur(sum.wall_ms||0)}</span><span class="uc-ov-kpi-sub">${esc(t('模型调用 {n}',{n:fmtNum(sum.model_calls||0)}))}</span></div></div>`;
  const chartCard=`<div class="uc-card"><div class="uc-card-head"><span class="uc-card-title">${ico('i-spark','ico-sm')}${esc(t('近 7 天用量'))}</span></div>${render7DayChartSVG(ov.days,ov.today)}</div>`;
  const heatCard=`<div class="uc-card"><div class="uc-card-head"><span class="uc-card-title">${ico('i-clock','ico-sm')}${esc(t('活跃度'))}</span><div class="uc-seg uc-card-meta"><button type="button" class="uc-seg-btn${usageHeatMetric==='sessions'?' active':''}" data-onclick="setUsageHeatMetric('sessions')">${esc(t('会话'))}</button><button type="button" class="uc-seg-btn${usageHeatMetric==='tokens'?' active':''}" data-onclick="setUsageHeatMetric('tokens')">Token</button></div></div>${renderHeatmapHTML(ov.days,usageHeatMetric,usageDay,ov.today)}</div>`;
  const firstRow=`<div class="uc-ov-first">${kpis}${chartCard}${heatCard}</div>`;

  const twoCol=`<div class="uc-two-col">${renderUsageTokenCardHTML(ov.token_parts,0,0,null,t('跨会话汇总'))}${renderUsageTimingCardHTML(tm,t('跨会话汇总'))}</div>`;

  const grpItems=(ov.groups||[]).map(g=>({name:g.name,tokens:g.tokens,sessions:g.sessions}));
  const grpTotalTok=grpItems.reduce((a,b)=>a+Number(b.tokens||0),0);
  const toolItems=ov.tools||[];
  const toolTotal=toolItems.reduce((a,b)=>a+Number(b.count||0),0);
  const cmdItems=ov.commands||[];
  const cmdTotal=cmdItems.reduce((a,b)=>a+Number(b.count||0),0);
  const tilesRow=`<div class="uc-ov-tiles">${renderTallyCardHTML(t('工作区分组'),'i-folder',grpItems,'group',usageGroup,t('{a} 个分组 · {b}',{a:grpItems.length,b:fmtNum(grpTotalTok)}))}${renderTallyCardHTML(t('工具调用'),'i-tool',toolItems,'tool',usagePick&&usagePick.kind==='tool'?usagePick.name:'',t('{a} 个工具 · {b} 次',{a:toolItems.length,b:fmtNum(toolTotal)}))}${renderTallyCardHTML(t('命令执行'),'i-terminal',cmdItems,'cmd',usagePick&&usagePick.kind==='cmd'?usagePick.name:'',t('{a} 个程序 · {b} 次',{a:cmdItems.length,b:fmtNum(cmdTotal)}))}</div>`;

  const bar=`<div class="uc-ov-bar"><span class="uc-ov-bar-title">${esc(t('会话'))}</span><span id="ucOvCount" class="uc-ov-count">0</span><input id="ucOvSearch" class="uc-ov-search" type="search" placeholder="${esc(t('搜索会话标题、分组或消息…'))}" value="${esc(usageQuery)}" data-oninput="setUsageOvSearch(this.value)"><select class="uc-ov-select" aria-label="${esc(t('会话范围'))}" data-onchange="setUsageOvCoverage(this.value)">${selOpts([['all',t('全部会话')],['active',t('仅未归档')],['archived',t('仅已归档')]],usageCoverage)}</select><div class="uc-seg"><button type="button" class="uc-seg-btn${usageSort==='recent'?' active':''}" data-onclick="setUsageOvSort('recent')">${esc(t('最近更新'))}</button><button type="button" class="uc-seg-btn${usageSort==='tokens'?' active':''}" data-onclick="setUsageOvSort('tokens')">${esc(t('Token 总用量'))}</button><button type="button" class="uc-seg-btn${usageSort==='context'?' active':''}" data-onclick="setUsageOvSort('context')">${esc(t('当前上下文'))}</button></div></div>`;

  c.innerHTML=renderUsageHeaderHTML(true)+firstRow+twoCol+tilesRow+bar+'<div id="ucOvListWrap"></div><p id="usageMsg" class="settings-foot"></p>';
  c.querySelectorAll('[data-uc-hover]').forEach(bindUsageHoverSync);
  renderUsageOverviewList();
  setUsageMsg('');
}
function renderUsageOverviewList(){
  const ov=usageOverviewCache;const wrap=$('ucOvListWrap');
  if(!ov||!wrap)return;
  let list=(ov.sessions||[]).slice();
  const q=usageQuery.trim().toLowerCase();
  if(q)list=list.filter(s=>String(s.title||'').toLowerCase().includes(q)||String(s.group||'').toLowerCase().includes(q)||String(s.last_user||'').toLowerCase().includes(q));
  if(usageDay)list=list.filter(s=>String(s.updated||'').slice(0,10)===usageDay||s.created_day===usageDay);
  if(usageGroup)list=list.filter(s=>s.group===usageGroup);
  if(usagePick){
    if(usagePick.kind==='tool')list=list.filter(s=>(s.tools||[]).includes(usagePick.name));
    if(usagePick.kind==='cmd')list=list.filter(s=>(s.commands||[]).includes(usagePick.name));
  }
  if(usageSort==='tokens')list.sort((a,b)=>(b.tokens||0)-(a.tokens||0));
  else if(usageSort==='context')list.sort((a,b)=>(b.context_total||0)-(a.context_total||0));
  else list.sort((a,b)=>(b.updated_ms||0)-(a.updated_ms||0));

  const cnt=$('ucOvCount');
  if(cnt)cnt.textContent=String(list.length);
  const filterChips=(usageDay?`<button type="button" class="uc-ov-filter-chip" data-onclick="toggleUsageHeatDay('')">${esc(t('日期 {d} ×',{d:usageDay}))}</button>`:'')+(usagePick?`<button type="button" class="uc-ov-filter-chip" data-onclick="clearUsageOvFilters()">${esc((usagePick.kind==='tool'?t('工具'):t('命令'))+' '+usagePick.name)} ×</button>`:'');
  const filterBar=filterChips?`<div class="uc-ov-chips">${filterChips}</div>`:'';
  const groupChips=`<div class="uc-ov-chips"><button type="button" class="uc-ov-chip${!usageGroup?' active':''}" data-onclick="toggleUsageOvGroup('')">${esc(t('全部 {n}',{n:ov.sessions?ov.sessions.length:0}))}</button>${(ov.groups||[]).map(g=>`<button type="button" class="uc-ov-chip${usageGroup===g.name?' active':''}" data-group="${esc(g.name)}" data-onclick="toggleUsageOvGroup(this.dataset.group)">${esc(g.name)} (${g.sessions})</button>`).join('')}</div>`;
  const cardsGrid=list.length?`<div class="uc-ov-grid">${list.map(renderSessionCardHTML).join('')}</div>`:'<div class="uc-card"><div class="uc-empty">'+esc(t('没有符合当前筛选条件的会话'))+'</div></div>';
  wrap.innerHTML=filterBar+groupChips+cardsGrid;
}
async function renderUsage(){
  const c=sectionTarget('usageContent');if(!c)return;
  c.innerHTML='<div class="settings-card">'+esc(t('正在读取用量…'))+'</div>';
  try{
    if(usageMode==='overview'){
      usageOverviewCache=await window.usageOverview(usageRange,usageCoverage)||{};
      renderUsageOverviewView();
    }else{
      const u=await window.usage()||{};
      renderUsageSessionView(u);
    }
  }catch(e){
    c.innerHTML=renderUsageHeaderHTML(usageMode==='overview')+stateBlock('error',t('用量读取失败'),e);
  }
}
function setUsageMsg(s){const e=$('usageMsg');if(e)e.textContent=s||''}
function renderDiagnosticIntro(){const c=sectionTarget('diagnosticsContent');if(!c)return;c.innerHTML='<div class="settings-card"><h2>'+esc(t('离线自检'))+'</h2><p class="help">'+esc(t('在客户机当前环境中运行 89 项自检，覆盖沙箱、工具、权限、索引、后台任务、远程台和更新校验。自检不会调用模型，可能创建一个临时工作区。'))+'</p><div class="settings-actions mt12" ><button id="diagBtn" class="primary" data-onclick="runDiagnostics()">'+esc(t('运行自检'))+'</button></div></div>'}
async function runDiagnostics(){const btn=$('diagBtn');if(btn)btn.disabled=true;const c=sectionTarget('diagnosticsContent');if(c)c.innerHTML='<div class="settings-card">'+esc(t('正在运行自检，请稍候…'))+'</div>';try{const r=await window.diagnostics()||{};if(c)c.innerHTML=`<div class="settings-card"><h2>${esc(t('自检结果'))} <small>${esc(r.ok?t('通过'):t('有失败'))}</small></h2><div class="sgrid three"><div class="sfield"><label>${esc(t('通过'))}</label><div class="aboutline stat-ok" >${r.pass}</div></div><div class="sfield"><label>${esc(t('失败'))}</label><div class="aboutline stat-bad" >${r.fail}</div></div><div class="sfield"><label>${esc(t('跳过 / 总计'))}</label><div class="aboutline stat" >${r.skip} / ${r.total}</div></div></div>${r.ocr?`<p class="help mt10">${esc(t('OCR 引擎：'))}${esc(r.ocr)}</p>`:''}</div><div class="settings-card"><h2>${esc(t('明细'))}</h2><pre class="diag-pre">${esc(r.text)}</pre></div>`}catch(e){if(c)c.innerHTML=stateBlock('error',t('自检失败'),e)}finally{if(btn)btn.disabled=false}}
let snapShowAll=false;
function toggleSnapShowAll(){snapShowAll=!snapShowAll;renderWorkspace()}
async function renderWorkspace(){const c=sectionTarget('workspaceContent');if(!c)return;c.innerHTML='<div class="settings-card">'+esc(t('正在读取工作区…'))+'</div>';try{const w=await window.workspace()||{};const rows=(w.entries||[]).map(e=>`<tr><td>${ico(e.dir?'i-folder':'i-file','ico-sm')} ${esc(e.name)}</td><td>${e.dir?t('目录'):fmtNum(e.size)+' B'}</td><td>${esc(e.mod)}</td></tr>`).join('')||'<tr><td colspan="3" class="txt-muted">'+esc(t('目录为空或不可读。'))+'</td></tr>';const wg=appState.workgroups||{};const wgroups=wg.groups||[];const grow=wgroups.map(g=>`<tr><td>${esc(g.name)}</td><td>${esc(g.workdir)}</td><td>${g.current?t('当前'):''}</td></tr>`).join('')||'<tr><td colspan="3" class="txt-muted">'+esc(t('还没有工作区分组。'))+'</td></tr>';const uncWarn=w.is_unc?`<div class="settings-card"><h2>${esc(t('UNC 网络共享提示'))}</h2><p class="help">${esc(t('当前工作区为 UNC 路径，大仓库遍历或执行脚本可能较慢；建议映射为本地盘符（如'))} <code>net use Z: \\\\server\\share</code>${esc(t('），或在「权限与安全」中添加受信任的 UNC 前缀。'))}</p></div>`:'';const snapAll=w.snapshots||[];const snaps=((snapShowAll?snapAll:snapAll.slice(0,3)).map(s=>`<div class="snap-row"><div class="snap-meta"><div class="snap-path">${esc(s.path||'')}</div><div class="snap-sub">${esc(s.time||'')} · ${esc(s.op||'')}</div></div><button type="button" data-path="${esc(s.path||'')}" data-onclick="openSnapshotDir(this.dataset.path)">${esc(t('打开目录'))}</button><button type="button" data-onclick="undoSnapshotUI('${esc(s.id)}')">${esc(t('撤销到此版本'))}</button></div>`).join('')||'<p class="help">'+esc(t('暂无文件修改快照。'))+'</p>')+(snapAll.length>3?`<div class="settings-actions mt10 snap-more"><button type="button" data-onclick="toggleSnapShowAll()">${esc(snapShowAll?t('收起'):t('显示全部 {n} 条',{n:snapAll.length}))}</button></div>`:'');c.innerHTML=`${uncWarn}<div class="settings-card"><h2>${esc(t('工作区'))} <small>${esc(w.workdir)}</small></h2><div class="sgrid"><div class="sfield"><label>Git</label><div class="aboutline">${esc(w.git_ok?t('已检测'):t('未检测到 Git 或不是仓库'))}</div></div><div class="sfield"><label>${esc(t('配置文件'))}</label><div class="aboutline">${esc(w.config)}</div></div></div>${w.git_ok?`<pre class="diag-pre mt12" >${esc(w.git)}</pre>`:''}</div><div class="settings-card"><h2>${esc(t('顶层文件'))} <small>${esc(t('最多显示 200 项'))}</small></h2><div class="table-wrap"><table class="usage-table"><thead><tr><th>${esc(t('名称'))}</th><th>${esc(t('大小'))}</th><th>${esc(t('修改'))}</th></tr></thead><tbody>${rows}</tbody></table></div></div><div class="settings-card"><h2>${esc(t('文件修改快照'))} <small>${esc(t('支持按记录撤回改写'))}</small></h2><div class="snap-list">${snaps}</div></div><div class="settings-card"><h2>${esc(t('工作区分组'))} <small>${esc(t('{n} 个 · 当前 {cur}',{n:wgroups.length,cur:wg.current||t('未分组')}))}</small></h2><div class="table-wrap"><table class="usage-table"><thead><tr><th>${esc(t('分组'))}</th><th>${esc(t('工作目录'))}</th><th>${esc(t('状态'))}</th></tr></thead><tbody>${grow}</tbody></table></div><div class="settings-actions mt10"><button class="primary" data-onclick="openWorkspaceManager()">${esc(t('管理工作区分组'))}</button></div><p class="help">${esc(t('每个分组绑定一个目录；切换分组会切换引擎工作区，打开会话时自动回到对应目录。'))}</p></div>`;setMsgTo('workspaceMsg','')}catch(e){c.innerHTML=stateBlock('error',t('工作区读取失败'),e)}}
async function openSnapshotDir(path){
  if(!path)return;
  try{await window.openPath(path)}catch(e){showToast(t('打开目录失败：')+e,true)}
}
async function undoSnapshotUI(id){
  if(!id)return;
  const ok=await openConfirmModal(t('撤销文件修改'),t('确定将文件恢复到该快照记录时的内容吗？'),t('确认撤销'));
  if(!ok)return;
  try{
    const r=await window.undoSnapshot(id)||{};
    showToast(t('已恢复：')+(r.path||id));
    await renderWorkspace();
  }catch(e){showToast(t('撤销失败：')+e,true)}
}
function setMsgTo(id,s,cls){const e=$(id);if(e){e.textContent=s||'';e.className='settings-foot'+(cls?' '+cls:'')}}
async function renderKnowledge(){
  const c=sectionTarget('knowledgeContent');if(!c)return;
  c.innerHTML='<div class="settings-card">'+esc(t('正在读取资料库…'))+'</div>';
  try{
    const k=await window.knowledge()||{};
    kbDocs=k.docs||[];kbResults=null;c.innerHTML=knowledgeHTML(k);renderKnowledgeRows();setMsgTo('knowledgeMsg','');
  }catch(e){c.innerHTML=stateBlock('error',t('资料库读取失败'),e)}
}
function knowledgeHTML(k){
  return `<div class="settings-card"><h2>${esc(t('资料库'))} <small>${esc(t('{n} 个文档',{n:(k.docs||[]).length}))}</small></h2><p class="help">${esc(t('支持 UTF-8 / GBK 纯文本、Markdown、代码文件，以及 .xlsx/.xls/.docx/.pptx/.vsdx/.pdf；单文件 ≤ {n} MB。导入会复制到本机资料库，输入',{n:esc(k.max_mb||4)}))} <code>@资料库:</code> ${esc(t('时按需读取正文。'))}</p><div class="kb-tools"><input id="kbSearch" type="search" placeholder="${esc(t('搜索名称或全文'))}" value="${esc(kbQuery)}" data-oninput="filterKnowledge(this.value)"><button data-onclick="importKnowledgeFiles()">${esc(t('导入文档'))}</button><button data-onclick="kbFullSearch()">${esc(t('全文搜索'))}</button><button data-onclick="openKnown('knowledge')">${esc(t('打开目录'))}</button></div><input id="kbFileInput" type="file" multiple hidden data-onchange="kbFilesChanged(this)"><div class="table-wrap"><table class="usage-table"><thead><tr><th>${esc(t('文档'))}</th><th>${esc(t('大小'))}</th><th>${esc(t('字数'))}</th><th>${esc(t('导入'))}</th><th>${esc(t('操作'))}</th></tr></thead><tbody id="kbRows"></tbody></table></div><p id="knowledgeMsg" class="settings-foot"></p></div>`;
}
function kbRow(d,snippet,scope){
  const desc=snippet||d.preview||'';
  const view=scope==='view';
  return `<tr><td><b>${esc(d.name)}</b>${desc?`<br><small class="txt-muted">${esc(desc)}</small>`:''}</td><td>${d.size!=null?fmtNum(d.size)+' B':'—'}</td><td>${d.chars!=null?fmtNum(d.chars)+' '+esc(t('字')):'—'}</td><td>${esc(d.added||'—')}</td><td><button data-id="${esc(d.id)}" data-onclick="${view?'viewKbViewFromButton()':'viewKbFromButton()'}">${esc(t('查看'))}</button> <button class="danger" data-id="${esc(d.id)}" data-onclick="${view?'deleteKbViewFromButton()':'deleteKbFromButton()'}">${esc(t('删除'))}</button></td></tr>`;
}
function renderKnowledgeRows(){
  const box=$('kbRows');if(!box)return;
  const q=kbQuery.trim().toLowerCase();
  let list;
  if(kbResults)list=kbResults;
  else list=(kbDocs||[]).filter(d=>!q||String(d.name||'').toLowerCase().includes(q)||String(d.preview||'').toLowerCase().includes(q));
  box.innerHTML=list.length?list.map(d=>kbRow(d,d.snippet)).join(''):`<tr><td colspan="5" class="txt-muted">${esc(q?t('没有匹配的文档'):t('还没有文档。点“导入文档”添加。'))}</td></tr>`;
}
function filterKnowledge(v){kbQuery=v||'';kbResults=null;renderKnowledgeRows()}
async function kbFullSearch(){
  const q=kbQuery.trim();
  if(!q){kbResults=null;renderKnowledgeRows();return}
  try{kbResults=await window.searchKnowledge(q)||[];renderKnowledgeRows();setMsgTo('knowledgeMsg',t('全文搜索：{n} 条结果',{n:kbResults.length}),'ok')}
  catch(e){setMsgTo('knowledgeMsg',t('搜索失败：')+e,'bad')}
}
function importKnowledgeFiles(){const el=$('kbFileInput');if(el)el.click()}
// ── 资料库独立视图（首页右侧）：与设置页共用后端，DOM 使用 kbv 前缀避免与设置页重复 ID。
async function renderKnowledgeView(){
  const c=$('knowledgeViewContent');if(!c)return;
  c.innerHTML='<div class="settings-card">'+esc(t('正在读取资料库…'))+'</div>';
  try{
    const k=await window.knowledge()||{};
    kbvDocs=k.docs||[];kbvResults=null;c.innerHTML=knowledgeViewHTML(k);renderKnowledgeViewRows();setMsgTo('kbvMsg','');
  }catch(e){c.innerHTML=stateBlock('error',t('资料库读取失败'),e)}
}
function knowledgeViewHTML(k){
  return `<div class="settings-card"><h2>${esc(t('资料库'))} <small>${esc(t('{n} 个文档',{n:(k.docs||[]).length}))}</small></h2><p class="help">${esc(t('支持 UTF-8 / GBK 纯文本、Markdown、代码文件，以及 .xlsx/.xls/.docx/.pptx/.vsdx/.pdf；单文件 ≤ {n} MB。导入会复制到本机资料库，输入',{n:esc(k.max_mb||4)}))} <code>@资料库:</code> ${esc(t('时按需读取正文。'))}</p><div class="kb-tools"><input id="kbvSearch" type="search" placeholder="${esc(t('搜索名称或全文'))}" value="${esc(kbvQuery)}" data-oninput="filterKnowledgeView(this.value)"><button data-onclick="importKnowledgeViewFiles()">${esc(t('导入文档'))}</button><button data-onclick="kbvFullSearch()">${esc(t('全文搜索'))}</button><button data-onclick="openKnown('knowledge')">${esc(t('打开目录'))}</button></div><input id="kbvFileInput" type="file" multiple hidden data-onchange="kbvFilesChanged(this)"><div class="table-wrap"><table class="usage-table"><thead><tr><th>${esc(t('文档'))}</th><th>${esc(t('大小'))}</th><th>${esc(t('字数'))}</th><th>${esc(t('导入'))}</th><th>${esc(t('操作'))}</th></tr></thead><tbody id="kbvRows"></tbody></table></div><p id="kbvMsg" class="settings-foot"></p></div>`;
}
function renderKnowledgeViewRows(){
  const box=$('kbvRows');if(!box)return;
  const q=kbvQuery.trim().toLowerCase();
  let list;
  if(kbvResults)list=kbvResults;
  else list=(kbvDocs||[]).filter(d=>!q||String(d.name||'').toLowerCase().includes(q)||String(d.preview||'').toLowerCase().includes(q));
  box.innerHTML=list.length?list.map(d=>kbRow(d,d.snippet,'view')).join(''):`<tr><td colspan="5" class="txt-muted">${esc(q?t('没有匹配的文档'):t('还没有文档。点“导入文档”添加。'))}</td></tr>`;
}
function filterKnowledgeView(v){kbvQuery=v||'';kbvResults=null;renderKnowledgeViewRows()}
async function kbvFullSearch(){
  const q=kbvQuery.trim();
  if(!q){kbvResults=null;renderKnowledgeViewRows();return}
  try{kbvResults=await window.searchKnowledge(q)||[];renderKnowledgeViewRows();setMsgTo('kbvMsg',t('全文搜索：{n} 条结果',{n:kbvResults.length}),'ok')}
  catch(e){setMsgTo('kbvMsg',t('搜索失败：')+e,'bad')}
}
function importKnowledgeViewFiles(){const el=$('kbvFileInput');if(el)el.click()}
async function kbvFilesChanged(el){
  const files=Array.from(el&&el.files||[]);if(el)el.value='';
  if(!files.length)return;
  const payload=[];let total=0;
  for(const f of files){
    if(f.size>4*1024*1024){showToast((f.name||t('文件'))+t('：超过 4 MB'),true);continue}
    if(total+f.size>24*1024*1024){showToast(t('单次导入总大小不能超过 24 MB'),true);break}
    try{const data=await fileToBase64(f);payload.push({name:f.name||'document.txt',data});total+=f.size}
    catch(e){showToast((f.name||t('文件'))+t('：读取失败'),true)}
  }
  if(!payload.length)return;
  setMsgTo('kbvMsg',t('正在导入…'));
  try{
    const k=await window.importKnowledge(JSON.stringify(payload))||{};
    contextCache=null;
    kbvDocs=k.docs||[];kbvResults=null;kbvQuery='';kbDocs=k.docs||[];kbResults=null;kbQuery='';
    const s=$('kbvSearch');if(s)s.value='';
    renderKnowledgeViewRows();
    const errs=k.errors||[];
    setMsgTo('kbvMsg',t('已导入 {n} 个文档',{n:k.added||0})+(errs.length?t('；')+errs.join(t('；')):''),errs.length?'bad':'ok');
  }catch(e){setMsgTo('kbvMsg',t('导入失败：')+e,'bad')}
}
async function kbFilesChanged(el){
  const files=Array.from(el&&el.files||[]);if(el)el.value='';
  if(!files.length)return;
  const payload=[];let total=0;
  for(const f of files){
    if(f.size>4*1024*1024){showToast((f.name||t('文件'))+t('：超过 4 MB'),true);continue}
    if(total+f.size>24*1024*1024){showToast(t('单次导入总大小不能超过 24 MB'),true);break}
    try{const data=await fileToBase64(f);payload.push({name:f.name||'document.txt',data});total+=f.size}
    catch(e){showToast((f.name||t('文件'))+t('：读取失败'),true)}
  }
  if(!payload.length)return;
  setMsgTo('knowledgeMsg',t('正在导入…'));
  try{
    const k=await window.importKnowledge(JSON.stringify(payload))||{};
    contextCache=null;
    kbDocs=k.docs||[];kbResults=null;kbQuery='';
    const s=$('kbSearch');if(s)s.value='';
    renderKnowledgeRows();
    const errs=k.errors||[];
    setMsgTo('knowledgeMsg',t('已导入 {n} 个文档',{n:k.added||0})+(errs.length?t('；')+errs.join(t('；')):''),errs.length?'bad':'ok');
  }catch(e){setMsgTo('knowledgeMsg',t('导入失败：')+e,'bad')}
}
function viewKbFromButton(){return viewKb(this.dataset.id)}
function viewKbViewFromButton(){return viewKb(this.dataset.id,'kbvMsg')}
async function viewKb(id,msgId){
  try{
    const d=await window.knowledgeDoc(id)||{};
    if($('kbTitle'))$('kbTitle').textContent=t('资料库 · ')+(d.name||'');
    if($('kbMeta'))$('kbMeta').textContent=(d.added||'')+' · '+fmtNum(d.chars||0)+' '+t('字');
    if($('kbText'))$('kbText').textContent=d.text||t('（空文档）');
    const m=$('kbModal');if(m)m.classList.add('on');focusModal('kbModal','.actions-right button');
  }catch(e){setMsgTo(msgId||'knowledgeMsg',t('读取失败：')+e,'bad')}
}
function closeKbDoc(){const m=$('kbModal');if(m)m.classList.remove('on');releaseModalFocus()}
function deleteKbFromButton(){return deleteKb(this.dataset.id)}
async function deleteKb(id){
  try{const k=await window.deleteKnowledge(id)||{};contextCache=null;kbDocs=k.docs||[];kbResults=null;renderKnowledgeRows();setMsgTo('knowledgeMsg',t('已删除'),'ok')}
  catch(e){setMsgTo('knowledgeMsg',t('删除失败：')+e,'bad')}
}
function deleteKbViewFromButton(){return deleteKbView(this.dataset.id)}
async function deleteKbView(id){
  try{
    const k=await window.deleteKnowledge(id)||{};contextCache=null;
    kbvDocs=k.docs||[];kbvResults=null;kbDocs=k.docs||[];kbResults=null;
    renderKnowledgeViewRows();setMsgTo('kbvMsg',t('已删除'),'ok');
  }catch(e){setMsgTo('kbvMsg',t('删除失败：')+e,'bad')}
}
function taskStatusLabel(s){return ({running:'运行中',ok:'完成',partial:'部分完成',failed:'失败',denied:'被拒绝',timeout:'超时','no-model':'未配置模型',error:'错误'}[s]||s||'—')}
function autoStatusPill(status){
  const raw=taskStatusLabel(status);
  const cls=/失败|错误|超时|拒绝|failed|error|timeout|denied/i.test(String(raw))?'is-bad':(/进行|运行|running/i.test(String(raw))?'is-accent':(/部分|等待|partial|wait/i.test(String(raw))?'is-warn':'is-ok'));
  return `<span class="status-pill ${cls}">${esc(t(raw))}</span>`;
}
// 插件市场 / 后台任务这类自由文本状态：按语义归类，未知状态保持中性灰。
function statusPillText(text){
  const raw=String(text==null?'':text);
  let cls='is-muted';
  if(/失败|错误|超时|拒绝|不兼容|不满足|异常|崩溃|退出码\s*[1-9]/.test(raw))cls='is-bad';
  else if(/运行中|正在|进行/.test(raw))cls='is-accent';
  else if(/等待|安装中|部分|停用|未连接|未配置|禁用|过期|需要|已终止/.test(raw))cls='is-warn';
  else if(/启用|已连接|正常|成功|完成|已安装|可安装|有效|就绪|已结束|空闲/.test(raw))cls='is-ok';
  return `<span class="status-pill ${cls}">${esc(t(raw))}</span>`;
}
function setAutoSubTab(v){autoSubTab=(v==='watch'||v==='runs'||v==='browser')?v:'sched';applyAutoSubTab()}
function applyAutoSubTab(){
  document.querySelectorAll('#automationContent .auto-panel[data-auto-panel]').forEach(p=>{p.hidden=p.getAttribute('data-auto-panel')!==autoSubTab});
  document.querySelectorAll('#automationContent .seg-tab[data-auto-tab]').forEach(b=>{
    const on=b.getAttribute('data-auto-tab')===autoSubTab;
    b.classList.toggle('active',on);
    b.setAttribute('aria-selected',on?'true':'false');
  });
}
function renderAutomationData(a){
  const c=$('automationContent');if(!c)return;
  const br=a.browser||{};
  const brState=br.enabled?(br.profile_exists?t('已启用 · 已保存内网登录态'):t('已启用 · 尚未登录内网')):t('未启用');
  const brHint=br.enabled?t('引擎：{e} · 白名单 {n} 条',{e:br.engine_detected||t('自动'),n:br.allowed_count||0}):t('请先启用浏览器自动化并添加 OA 域名白名单');
  const sched=(a.schedules||[]).map(s=>`<tr><td>${esc(s.prompt)}${s.workdir?`<br><small class="txt-muted">${esc(t('工作区：'))}${esc(s.workdir)}</small>`:''}${s.output_dir?`<br><small class="txt-muted">${esc(t('报告目录：'))}${esc(s.output_dir)}</small>`:''}</td><td>${esc(s.when)}</td><td>${s.enabled?'<span class="status-pill is-ok">'+esc(t('启用'))+'</span>':'<span class="status-pill is-muted">'+esc(t('停用'))+'</span>'}</td><td>${esc(s.next)}</td><td>${s.runs}</td><td><button data-onclick="runScheduleNowUI('${esc(s.id)}')">${esc(t('运行'))}</button> <button data-onclick="autoAction('toggleSchedule','${esc(s.id)}',${s.enabled?'false':'true'})">${s.enabled?t('停用'):t('启用')}</button> <button data-onclick="autoAction('removeSchedule','${esc(s.id)}')">${esc(t('删除'))}</button></td></tr>`).join('')||'<tr><td colspan="6" class="txt-muted">'+esc(t('还没有定时任务。'))+'</td></tr>';
  const watch=(a.watches||[]).map(w=>`<tr><td>${esc(w.path)}</td><td>${esc(w.prompt)}</td><td>${w.enabled?'<span class="status-pill is-ok">'+esc(t('启用'))+'</span>':'<span class="status-pill is-muted">'+esc(t('停用'))+'</span>'}</td><td>${w.fires}</td><td><button data-onclick="autoAction('toggleWatch','${esc(w.id)}',${w.enabled?'false':'true'})">${w.enabled?t('停用'):t('启用')}</button> <button data-onclick="autoAction('removeWatch','${esc(w.id)}')">${esc(t('删除'))}</button></td></tr>`).join('')||'<tr><td colspan="5" class="txt-muted">'+esc(t('还没有目录守护规则。'))+'</td></tr>';
  const runs=(a.runs||[]).map(r=>`<tr><td>${esc(r.started)}</td><td>${esc(r.source)}</td><td>${esc(r.title)}</td><td>${autoStatusPill(r.status)}</td><td>${((r.duration_ms||0)/1000).toFixed(1)}s</td><td><button data-id="${esc(r.id)}" data-onclick="showTaskRunFromButton()">${esc(t('查看'))}</button></td></tr>`).join('')||'<tr><td colspan="6" class="txt-muted">'+esc(t('还没有后台任务运行记录。'))+'</td></tr>';
  const bg=(a.background||[]).map(bgIt=>`<tr><td>${esc(bgIt.cmd)}</td><td>${statusPillText(bgIt.status)}</td><td>${esc(bgIt.started)}</td><td>${esc(bgIt.note)}</td><td><button data-onclick="autoAction('killBackground','${esc(bgIt.id)}')">${esc(t('终止'))}</button></td></tr>`).join('')||'<tr><td colspan="5" class="txt-muted">'+esc(t('没有运行中的后台任务。'))+'</td></tr>';
  const queue=(a.queue||[]).map(qIt=>`<tr><td>${esc(qIt.prompt)}</td><td>${esc(qIt.source)}</td><td>${esc(qIt.at)}</td><td>${esc(qIt.note)}</td><td><button data-onclick="autoAction('removeQueue','${esc(qIt.id)}')">${esc(t('移除'))}</button></td></tr>`).join('')||'<tr><td colspan="5" class="txt-muted">'+esc(t('任务队列为空。'))+'</td></tr>';
  const schedPanel=`<div class="settings-card"><h2>${esc(t('定时任务'))} <small>${esc(a.sched_err||'')}</small></h2><div class="sched-builder mt10"><span class="help">${esc(t('排期助手：'))}</span><select id="schedKind" data-onchange="schedBuilderChanged()"><option value="weekly">${esc(t('每周'))}</option><option value="daily">${esc(t('每天'))}</option><option value="every">${esc(t('每隔'))}</option></select><select id="schedWeekday" data-onchange="schedBuilderChanged()"><option value="mon">${esc(t('周一'))}</option><option value="tue">${esc(t('周二'))}</option><option value="wed">${esc(t('周三'))}</option><option value="thu">${esc(t('周四'))}</option><option value="fri" selected>${esc(t('周五'))}</option><option value="sat">${esc(t('周六'))}</option><option value="sun">${esc(t('周日'))}</option></select><input id="schedTime" type="time" value="17:30" data-onchange="schedBuilderChanged()"><select id="schedEvery" hidden data-onchange="schedBuilderChanged()"><option value="30m">${esc(t('30 分钟'))}</option><option value="1h">${esc(t('1 小时'))}</option><option value="4h">${esc(t('4 小时'))}</option><option value="1d">${esc(t('1 天'))}</option></select><button type="button" class="ghost" data-onclick="applySchedulePreset('weekly_oa')">${esc(t('填入 OA 周报模板'))}</button><button type="button" class="ghost" data-onclick="applySchedulePreset('bug_stats')">${esc(t('填入 Bug 统计模板'))}</button></div><div class="sgrid mt10"><div class="sfield"><label>${esc(t('排期表达式'))}</label><input id="schedSpec" placeholder="30m / daily 09:30 / weekly fri 17:30"></div><div class="sfield"><label>${esc(t('报告自动保存目录（可选，工作区内）'))}</label><input id="schedOutDir" placeholder="${esc(t('例如：reports（填写后无人值守自动放行写报告）'))}"></div></div><div class="sfield mt10"><label>${esc(t('提示词'))}</label><textarea id="schedPrompt" rows="3" placeholder="${esc(t('例如：用浏览器抓取内网 OA 本周任务和 Bug，导出表格统计后生成 Markdown 周报'))}"></textarea></div><div class="settings-actions mt10"><button class="primary" data-onclick="addScheduleForm()">${esc(t('添加定时任务'))}</button><span class="help">${esc(t('无人值守执行；未授权目录的写操作仍会被拒绝。'))}</span></div><div class="table-wrap mt12"><table class="usage-table"><thead><tr><th>${esc(t('任务'))}</th><th>${esc(t('排期'))}</th><th>${esc(t('状态'))}</th><th>${esc(t('下次'))}</th><th>${esc(t('次数'))}</th><th>${esc(t('操作'))}</th></tr></thead><tbody>${sched}</tbody></table></div></div>`;
  const watchPanel=`<div class="settings-card"><h2>${esc(t('目录守护'))} <small>${esc(a.watch_err||'')}</small></h2><div class="sgrid"><div class="sfield"><label>${esc(t('目录'))}</label><div class="srow"><input id="watchPath" class="flex1" placeholder="${esc(t('要守护的本地目录'))}"><button data-onclick="pickWatchDir()">${esc(t('选择'))}</button></div></div><div class="sfield"><label>${esc(t('文件过滤（可空）'))}</label><input id="watchPatterns" placeholder="*.go, src/**"></div></div><div class="sfield mt10"><label>${esc(t('提示词'))}</label><textarea id="watchPrompt" rows="2" placeholder="${esc(t('目录有变化后要做什么'))}"></textarea></div><div class="settings-actions mt10"><button class="primary" data-onclick="addWatchForm()">${esc(t('添加守护规则'))}</button></div><div class="table-wrap mt12"><table class="usage-table"><thead><tr><th>${esc(t('目录'))}</th><th>${esc(t('提示'))}</th><th>${esc(t('状态'))}</th><th>${esc(t('触发'))}</th><th>${esc(t('操作'))}</th></tr></thead><tbody>${watch}</tbody></table></div></div>`;
  const runsPanel=`<div class="settings-card"><h2>${esc(t('最近运行'))} <small>${esc(a.busy?t('有任务运行中'):t('空闲'))}</small></h2><div class="table-wrap"><table class="usage-table"><thead><tr><th>${esc(t('时间'))}</th><th>${esc(t('来源'))}</th><th>${esc(t('任务'))}</th><th>${esc(t('状态'))}</th><th>${esc(t('耗时'))}</th><th>${esc(t('操作'))}</th></tr></thead><tbody>${runs}</tbody></table></div></div><div class="settings-card"><h2>${esc(t('任务队列'))}</h2><div class="table-wrap"><table class="usage-table"><thead><tr><th>${esc(t('任务'))}</th><th>${esc(t('来源'))}</th><th>${esc(t('入队'))}</th><th>${esc(t('备注'))}</th><th>${esc(t('操作'))}</th></tr></thead><tbody>${queue}</tbody></table></div><div class="settings-actions mt10" ><button data-onclick="autoAction('clearQueue')">${esc(t('清空队列'))}</button></div></div><div class="settings-card"><h2>${esc(t('后台任务'))}</h2><div class="table-wrap"><table class="usage-table"><thead><tr><th>${esc(t('命令'))}</th><th>${esc(t('状态'))}</th><th>${esc(t('开始'))}</th><th>${esc(t('备注'))}</th><th>${esc(t('操作'))}</th></tr></thead><tbody>${bg}</tbody></table></div></div>`;
  const schedN=(a.schedules||[]).length,watchN=(a.watches||[]).length,runN=(a.runs||[]).length;
  c.innerHTML=`<div class="settings-card"><div class="auto-browser-bar"><div><h2>${esc(t('内网浏览器状态'))} <span class="status-pill ${br.enabled?'is-ok':'is-muted'}">${esc(brState)}</span></h2><p class="help">${esc(brHint)}</p></div><div class="settings-actions"><button type="button" class="primary" data-onclick="openAutomationBrowserLogin()">${esc(t('登录内网'))}</button><button type="button" class="ghost" data-onclick="setAutoSubTab('browser')">${esc(t('浏览器设置'))}</button></div></div></div><div class="seg-tabs" role="tablist" aria-label="${esc(t('自动化分区'))}"><button type="button" class="seg-tab ${autoSubTab==='sched'?'active':''}" role="tab" data-auto-tab="sched" data-onclick="setAutoSubTab('sched')">${esc(t('定时任务'))}<span class="seg-badge">${schedN}</span></button><button type="button" class="seg-tab ${autoSubTab==='watch'?'active':''}" role="tab" data-auto-tab="watch" data-onclick="setAutoSubTab('watch')">${esc(t('目录守护'))}<span class="seg-badge">${watchN}</span></button><button type="button" class="seg-tab ${autoSubTab==='runs'?'active':''}" role="tab" data-auto-tab="runs" data-onclick="setAutoSubTab('runs')">${esc(t('运行记录与队列'))}<span class="seg-badge">${runN}</span></button><button type="button" class="seg-tab ${autoSubTab==='browser'?'active':''}" role="tab" data-auto-tab="browser" data-onclick="setAutoSubTab('browser')">${esc(t('内网浏览器'))}</button></div><div class="auto-panel" data-auto-panel="sched" ${autoSubTab!=='sched'?'hidden':''}>${schedPanel}</div><div class="auto-panel" data-auto-panel="watch" ${autoSubTab!=='watch'?'hidden':''}>${watchPanel}</div><div class="auto-panel" data-auto-panel="runs" ${autoSubTab!=='runs'?'hidden':''}>${runsPanel}</div><div class="auto-panel" data-auto-panel="browser" ${autoSubTab!=='browser'?'hidden':''}><div id="browserContent"></div></div>`;
  setMsgTo('automationMsg','');
  renderBrowser();
}
function schedBuilderChanged(){
  const kind=($('schedKind')&&$('schedKind').value)||'weekly';
  const wd=$('schedWeekday'), tm=$('schedTime'), ev=$('schedEvery'), sp=$('schedSpec');
  if(wd)wd.hidden=kind!=='weekly';
  if(tm)tm.hidden=kind==='every';
  if(ev)ev.hidden=kind!=='every';
  if(!sp)return;
  if(kind==='every'){sp.value=(ev&&ev.value)||'30m';}
  else if(kind==='daily'){sp.value='daily '+((tm&&tm.value)||'09:30');}
  else{sp.value='weekly '+((wd&&wd.value)||'fri')+' '+((tm&&tm.value)||'17:30');}
}
function applySchedulePreset(kind){
  if(kind==='weekly_oa'){
    if($('schedKind'))$('schedKind').value='weekly';
    if($('schedWeekday'))$('schedWeekday').value='fri';
    if($('schedTime'))$('schedTime').value='17:30';
    schedBuilderChanged();
    if($('schedOutDir'))$('schedOutDir').value='reports';
    if($('schedPrompt'))$('schedPrompt').value=isEnLang()?'1. Use browser_open / browser_observe to open the intranet OA task list and bug list (auto page through pagination; if needed, use browser_export_table to export reports/oa_data.csv and summarize with datatable).\n2. Summarize tasks completed this week, in-progress items, new/open bug counts and blockers.\n3. Generate a clear Markdown weekly report and save it to reports/weekly_report.md.':'1. 用 browser_open / browser_observe 打开内网 OA 任务列表与 Bug 列表（如有分页自动翻页，必要时用 browser_export_table 导出到 reports/oa_data.csv 并用 datatable 统计）。\n2. 汇总本周已完成任务、进行中事项、新增/待修复 Bug 数量及阻塞项。\n3. 生成结构清晰的 Markdown 周报并保存到 reports/weekly_report.md。';
  }else{
    if($('schedKind'))$('schedKind').value='daily';
    if($('schedTime'))$('schedTime').value='18:00';
    schedBuilderChanged();
    if($('schedOutDir'))$('schedOutDir').value='reports';
    if($('schedPrompt'))$('schedPrompt').value=isEnLang()?'1. Use the browser to fetch open items from the intranet bug/task system for today, use browser_export_table to export reports/bugs_today.csv, and count by status and priority with datatable.\n2. Report today\'s key risks and follow-up list and save to reports/daily_bugs.md.':'1. 用浏览器抓取内网 Bug/任务系统当日未关闭条目，使用 browser_export_table 导出到 reports/bugs_today.csv 并用 datatable 按状态、优先级分组计数。\n2. 输出今日重点风险与待跟进清单并保存到 reports/daily_bugs.md。';
  }
}
async function openAutomationBrowserLogin(){
  try{await window.browserLogin('');showToast(t('已打开内网登录窗口；登录完成后关闭该窗口即可'))}
  catch(e){setMsgTo('automationMsg',t('打开登录窗口失败：')+e,'bad')}
}
async function renderAutomation(){
  const c=$('automationContent');if(!c)return;
  c.innerHTML='<div class="settings-card">'+esc(t('正在读取自动化状态…'))+'</div>';
  try{
    renderAutomationData(await window.automation()||{});
    // 后台任务失败明细属于自动化：并入「运行记录与队列」面板，不再散落在设置页。
    try{
      const n=await window.notices()||{};
      const panel=document.querySelector('#automationContent .auto-panel[data-auto-panel="runs"]');
      if(panel){const box=document.createElement('div');box.innerHTML=taskFailCardHTML(n.task_failures||[]);while(box.firstChild)panel.appendChild(box.firstChild)}
    }catch(e){}
  }catch(e){c.innerHTML=stateBlock('error',t('自动化读取失败'),e)}
}
async function autoAction(name,id,on){try{let a;if(name==='toggleSchedule'||name==='toggleWatch')a=await window[name](id,!!on);else if(name==='clearQueue')a=await window.clearQueue();else a=await window[name](id);renderAutomationData(a||{})}catch(e){setMsgTo('automationMsg',t('操作失败：')+e,'bad')}}
async function addScheduleForm(){
  const spec=($('schedSpec')&&$('schedSpec').value||'').trim();
  const prompt=($('schedPrompt')&&$('schedPrompt').value||'').trim();
  const outDir=($('schedOutDir')&&$('schedOutDir').value||'').trim();
  if(!spec||!prompt){setMsgTo('automationMsg',t('排期和提示词都要填'),'bad');return}
  try{const a=await window.addSchedule(spec,prompt,outDir);renderAutomationData(a||{});showToast(t('已添加定时任务'))}
  catch(e){setMsgTo('automationMsg',t('添加失败：')+e,'bad')}
}
async function pickWatchDir(){try{const p=await window.browseWorkDir();if(p&&$('watchPath'))$('watchPath').value=p}catch(e){setMsgTo('automationMsg',t('选择目录失败：')+e,'bad')}}
async function addWatchForm(){
  const path=($('watchPath')&&$('watchPath').value||'').trim();
  const prompt=($('watchPrompt')&&$('watchPrompt').value||'').trim();
  const patterns=($('watchPatterns')&&$('watchPatterns').value||'').trim();
  if(!path||!prompt){setMsgTo('automationMsg',t('目录和提示词都要填'),'bad');return}
  try{const a=await window.addWatch(path,prompt,patterns);renderAutomationData(a||{});showToast(t('已添加守护规则'))}
  catch(e){setMsgTo('automationMsg',t('添加失败：')+e,'bad')}
}
async function runScheduleNowUI(id){
  try{const a=await window.runScheduleNow(id);renderAutomationData(a||{});showToast(t('后台任务已开始'))}
  catch(e){setMsgTo('automationMsg',t('启动失败：')+e,'bad')}
}
function showTaskRunFromButton(){return showTaskRun(this.dataset.id)}
function syncRunOutputView(){
  const md=$('runOutputMd'), pre=$('runOutput'), btn=$('runRawToggle');
  if(md)md.hidden=!!runShowRaw;
  if(pre)pre.hidden=!runShowRaw;
  if(btn)btn.textContent=runShowRaw?t('查看排版'):t('查看原文');
}
function toggleRunRaw(){runShowRaw=!runShowRaw;syncRunOutputView()}
function copyTaskRunOutput(asMarkdown){
  const txt=asMarkdown?currentRunRaw:(($('runOutputMd')&&($('runOutputMd').innerText||$('runOutputMd').textContent))||currentRunRaw);
  if(!String(txt||'').trim()){showToast(t('没有可复制的内容'),true);return}
  copyText(txt).then(ok=>showToast(ok?(asMarkdown?t('已复制 Markdown'):t('已复制纯文本')):t('复制失败'),!ok));
}
async function exportTaskRunUI(){
  if(!currentRunID)return;
  try{
    const p=await window.exportTaskRun(currentRunID);
    if(p)showToast(t('已导出：')+p);
  }catch(e){showToast(t('导出失败：')+e,true)}
}
async function showTaskRun(id){
  try{
    const r=await window.taskRun(id)||{};
    currentRunID=r.id||id||'';
    currentRunRaw=r.output||r.error||t('（没有输出）');
    runShowRaw=false;
    if($('runTitle'))$('runTitle').textContent=t('任务运行 · ')+t(taskStatusLabel(r.status));
    if($('runMeta'))$('runMeta').textContent=(r.source||'')+' · '+(r.started||'')+' · '+(((r.duration_ms||0)/1000).toFixed(1))+'s'+(r.error?' · '+r.error:'');
    if($('runOutput'))$('runOutput').textContent=currentRunRaw;
    if($('runOutputMd'))formatMarkdownInto($('runOutputMd'),currentRunRaw);
    syncRunOutputView();
    const m=$('runModal');if(m)m.classList.add('on');focusModal('runModal','.actions-right button');
  }catch(e){showToast(t('读取运行记录失败：')+e,true)}
}
function closeTaskRun(){const m=$('runModal');if(m)m.classList.remove('on');releaseModalFocus()}
// ── 深度研究与报告 ──
function openResearchModal(){
  if($('researchQuery'))$('researchQuery').value='';
  if($('researchDepth'))$('researchDepth').value='standard';
  const err=$('researchError');if(err)err.textContent='';
  const m=$('researchModal');if(m)m.classList.add('on');focusModal('researchModal','#researchQuery');
}
function closeResearchModal(){const m=$('researchModal');if(m)m.classList.remove('on');releaseModalFocus()}
async function submitResearch(){
  const query=($('researchQuery')&&$('researchQuery').value||'').trim();
  const depth=($('researchDepth')&&$('researchDepth').value||'standard');
  const source=($('researchSource')&&$('researchSource').value||'auto');
  const err=$('researchError');
  if(!query){if(err)err.textContent=t('请填写研究问题');return}
  try{
    const v=await (source==='auto'?window.startResearch(query,depth):window.startResearchWithSource(query,depth,source))||{};
    researchReports=v.reports||[];
    closeResearchModal();
    showToast(t('深度研究已开始，完成后会通知'));
    if(currentView==='settings'&&settingsTab==='research')renderResearch();
  }catch(e){if(err)err.textContent=t('启动失败：')+e}
}
async function renderResearch(){
  const c=sectionTarget('researchContent');if(!c)return;
  c.innerHTML='<div class="settings-card">'+esc(t('正在读取研究报告…'))+'</div>';
  try{const v=await window.researchList()||{};renderResearchData(v)}catch(e){c.innerHTML=stateBlock('error',t('研究报告读取失败'),e)}
}
function renderResearchData(v){
  const c=sectionTarget('researchContent');if(!c)return;
  const reports=v.reports||[];
  researchReports=reports;
  if(researchPoll){clearTimeout(researchPoll);researchPoll=null}
  if(v.busy)researchPoll=setTimeout(()=>{if(currentView==='settings'&&settingsTab==='research')renderResearch()},2500);
  const rows=reports.map(r=>`<tr><td><b>${esc(r.query)}</b><br><small class="txt-muted">${esc(r.summary||r.error||'')}</small></td><td>${esc(r.depth)}</td><td>${autoStatusPill(r.status)}</td><td>${esc(r.started)}</td><td>${((r.duration_ms||0)/1000).toFixed(1)}s</td><td>${r.has_report?`<button data-id="${esc(r.id)}" data-onclick="viewResearchFromButton()">${esc(t('查看'))}</button> <button data-id="${esc(r.id)}" data-onclick="exportResearchFromButton()">${esc(t('导出'))}</button> `:''}<button class="danger" data-id="${esc(r.id)}" data-onclick="deleteResearchFromButton()">${esc(t('删除'))}</button></td></tr>`).join('')||'<tr><td colspan="6" class="txt-muted">'+esc(t('还没有研究报告。点“新建研究”开始。'))+'</td></tr>';
  c.innerHTML=`<div class="settings-card"><h2>${esc(t('深度研究'))} <small>${esc(v.busy?t('研究进行中'):t('空闲'))}</small></h2><p class="help">${esc(t('后台用独立引擎搜索和抓取来源，生成带引用的 Markdown 报告；不会打断当前会话。研究过程只读，报告保存到本机。'))}</p><div class="kb-tools"><button class="primary" data-onclick="openResearchModal()">${esc(t('新建研究'))}</button><button data-onclick="openKnown('research')">${esc(t('打开报告目录'))}</button></div><div class="table-wrap"><table class="usage-table"><thead><tr><th>${esc(t('问题 / 摘要'))}</th><th>${esc(t('深度'))}</th><th>${esc(t('状态'))}</th><th>${esc(t('开始'))}</th><th>${esc(t('耗时'))}</th><th>${esc(t('操作'))}</th></tr></thead><tbody>${rows}</tbody></table></div><p id="researchMsg" class="settings-foot"></p></div>`;
  setMsgTo('researchMsg','');
}
function viewResearchFromButton(){return viewResearch(this.dataset.id)}
async function viewResearch(id){
  try{
    const r=await window.researchReport(id)||{};
    currentResearchID=r.id||id;
    if($('researchReportTitle'))$('researchReportTitle').textContent=t('研究报告 · ')+clipText(r.query||'',60);
    if($('researchReportMeta'))$('researchReportMeta').textContent=(r.depth||'')+' · '+(r.started||'')+' · '+(((r.duration_ms||0)/1000).toFixed(1))+'s'+(r.tokens?(' · '+fmtNum(r.tokens)+' tokens'):'');
    const body=$('researchReportBody');
    if(body)formatMarkdownInto(body,r.markdown||r.summary||t('（报告为空）'));
    const m=$('researchReportModal');if(m)m.classList.add('on');focusModal('researchReportModal','#researchExportBtn');
  }catch(e){setMsgTo('researchMsg',t('读取失败：')+e,'bad')}
}
function closeResearchReport(){const m=$('researchReportModal');if(m)m.classList.remove('on');currentResearchID='';releaseModalFocus()}
async function exportResearchFromButton(){return exportResearch(this.dataset.id)}
async function exportResearch(id){
  try{
    const r=await window.researchReport(id)||{};
    const body=document.createElement('div');formatMarkdownInto(body,r.markdown||'');
    const path=await window.researchExport(id,body.innerHTML);
    if(path)showToast(t('已导出：')+path);
  }catch(e){showToast(t('导出失败：')+e,true)}
}
async function exportResearchReport(){
  if(!currentResearchID)return;
  try{
    const html=$('researchReportBody')?$('researchReportBody').innerHTML:'';
    const path=await window.researchExport(currentResearchID,html);
    if(path)showToast(t('已导出：')+path);
  }catch(e){showToast(t('导出失败：')+e,true)}
}
function deleteResearchFromButton(){return deleteResearch(this.dataset.id)}
async function deleteResearch(id){
  try{const v=await window.researchDelete(id)||{};renderResearchData(v);showToast(t('已删除报告'))}
  catch(e){setMsgTo('researchMsg',t('删除失败：')+e,'bad')}
}
function clipText(s,n){s=String(s||'');const r=Array.from(s);return r.length>n?r.slice(0,n).join('')+'…':s}

// ── 助理 / 专家 / 连接器：统一并入扩展与插件页，这里只保留“开始”动作 ──
async function startAssistant(prompt){
  if(busy){showToast(t('正在生成，先停止当前任务'),true);return}
  try{
    await newSession();
    fillPrompt(prompt);
    showView('chat');
    showToast(t('已在新会话准备好角色，补充任务后发送'));
  }catch(e){showToast(t('准备会话失败：')+e,true)}
}
function startBuiltinAssistantFromButton(){return startBuiltinAssistant(this.dataset.name)}
function startBuiltinAssistant(name){
  const sk=(assistantCache.skills||[]).find(s=>s.name===name);
  if(!sk)return;
  startAssistant(t('请使用「{name}」技能完成任务：{desc}\n\n任务：\n',{name:sk.name,desc:sk.desc}));
}
function startCustomSkillFromButton(){return startCustomSkill(this.dataset.name)}
function startCustomSkill(name){
  const sk=(assistantCache.skills||[]).find(s=>s.name===name);
  if(!sk)return;
  startAssistant(t('请使用技能「{name}」完成任务：{desc}\n\n任务：\n',{name:sk.name,desc:sk.desc}));
}
function startSkillFromButton(){
  const name=this.dataset.name;
  const sk=(assistantCache.skills||[]).find(s=>s.name===name);
  if(!sk)return;
  if(sk.scope==='builtin')startBuiltinAssistant(name);else startCustomSkill(name);
}
function startAgentFromButton(){return startAgent(this.dataset.name)}
function startAgent(name){
  const a=(assistantCache.agents||[]).find(x=>x.name===name);
  if(!a)return;
  startAssistant(t('请使用子代理「{name}」完成任务：{desc}\n\n任务：\n',{name:a.name,desc:a.desc||''}));
}
function startMCPFromButton(){return startMCP(this.dataset.name)}
function startMCP(name){
  startAssistant(t('请使用 MCP 连接器「{name}」完成任务；需要时先用 tool_search 查找它提供的工具。\n\n任务：\n',{name}));
}
function deleteAgentFromButton(){return deleteAgentByName(this.dataset.name)}
async function deleteAgentByName(name){
  try{await window.deleteAgent(name);await refreshExtensionsUI();showToast(t('已删除子代理：')+name)}
  catch(e){showToast(t('删除失败：')+e,true)}
}
function openAgentModal(){
  for(const id of ['agentName','agentDesc','agentTools','agentBody']){const el=$(id);if(el)el.value=''}
  const err=$('agentError');if(err)err.textContent='';
  const m=$('agentModal');if(m)m.classList.add('on');focusModal('agentModal','#agentName');
}
function closeAgentModal(){const m=$('agentModal');if(m)m.classList.remove('on');releaseModalFocus()}
async function submitAgent(){
  const name=($('agentName')&&$('agentName').value||'').trim();
  const desc=($('agentDesc')&&$('agentDesc').value||'').trim();
  const tools=($('agentTools')&&$('agentTools').value||'').trim();
  const body=($('agentBody')&&$('agentBody').value||'').trim();
  const err=$('agentError');
  if(!name||!body){if(err)err.textContent=t('名称和职责说明不能为空');return}
  try{await window.saveAgent(name,desc,tools,body);closeAgentModal();await refreshExtensionsUI();showToast(t('已保存子代理：')+name)}
  catch(e){if(err)err.textContent=t('保存失败：')+e}
}

// 扩展与插件：设置页和图标轨共用同一个内容节点，避免两套列表/两套开关状态。
async function renderExtensionsView(){
  const host=$('extensionsViewContent');if(!host)return;
  host.replaceChildren(ensureToolSection('extensionsContent'));
  await renderExtensions();
}
async function refreshExtensionsUI(){
  if(currentView==='extensions'||(currentView==='settings'&&settingsTab==='extensions'))await renderExtensions();
}
function setExtSubTab(v){extSubTab=(v==='installed'||v==='skills'||v==='mcp')?v:'market';applyExtSubTab()}
function applyExtSubTab(){
  // 设置中心里的工具分区由 ensureToolSection 生成，只有 data-section 没有 id，不能只按 #extensionsContent 查。
  const root=document.getElementById('extensionsContent')||document.querySelector('.settings-content[data-section="extensionsContent"]')||document;
  root.querySelectorAll('.ext-panel[data-ext-panel]').forEach(p=>{p.hidden=p.getAttribute('data-ext-panel')!==extSubTab});
  root.querySelectorAll('.seg-tab[data-ext-tab]').forEach(b=>{
    const on=b.getAttribute('data-ext-tab')===extSubTab;
    b.classList.toggle('active',on);
    b.setAttribute('aria-selected',on?'true':'false');
  });
}
async function renderExtensions(){
  const c=sectionTarget('extensionsContent');if(!c)return;
  c.innerHTML='<div class="settings-card">'+esc(t('正在读取扩展…'))+'</div>';
  try{
    const [x,mcpTpl]=await Promise.all([window.extensions(),window.mcpTemplates()]);
    mcpCatalog=mcpTpl||[];
    assistantCache={skills:x.skills||[],agents:x.agents||[],mcp:x.mcp_config||[],mcpStatus:x.mcp_status||[]};
    const skills=(x.skills||[]).map(s=>{
      const on=s.enabled!==false;
      const start=on?`<button data-name="${esc(s.name)}" data-onclick="startSkillFromButton()">${esc(t('开始'))}</button>`:'';
      const tog=`<button class="iconbtn" title="${esc(on?t('禁用'):t('启用'))}${esc(t('技能'))}" aria-label="${esc(on?t('禁用'):t('启用'))}${esc(t('技能'))}" data-onclick="toggleSkillUI('${esc(s.name)}',${on?'false':'true'})">${ico(on?'i-x':'i-check','ico-sm')}</button>`;
      let copy='';
      if(s.scope!=='builtin'&&!s.readonly){
        if(s.scope==='project'){copy=`<button class="iconbtn" title="${esc(t('复制到全局'))}" aria-label="${esc(t('复制到全局'))}" data-onclick="copySkillForm('${esc(s.name)}','global')">${ico('i-copy','ico-sm')}</button>`}
        else{copy=`<button class="iconbtn" title="${esc(t('复制到项目'))}" aria-label="${esc(t('复制到项目'))}" data-onclick="copySkillForm('${esc(s.name)}','project')">${ico('i-copy','ico-sm')}</button>`}
      }
      const stLabel=on?'<span class="status-pill is-ok">'+esc(t('已启用'))+'</span>':'<span class="status-pill is-muted">'+esc(t('已禁用'))+'</span>';
      return `<tr class="${on?'':'is-disabled'}"><td>${esc(s.name)}</td><td>${esc(s.scope)}</td><td>${stLabel}</td><td>${esc(s.desc)}</td><td><div class="row-actions">${start}${tog}${copy}</div></td></tr>`;
    }).join('')||'<tr><td colspan="5" class="txt-muted">'+esc(t('没有技能。'))+'</td></tr>';
    const agents=(x.agents||[]).map(a=>`<tr><td>${esc(a.name)}</td><td>${esc(a.model||'inherit')}</td><td>${esc(a.desc)}</td><td>${esc(a.tools)}</td><td><div class="row-actions"><button data-name="${esc(a.name)}" data-onclick="startAgentFromButton()">${esc(t('开始'))}</button><button class="danger" data-name="${esc(a.name)}" data-onclick="deleteAgentFromButton()">${esc(t('删除'))}</button></div></td></tr>`).join('')||'<tr><td colspan="5" class="txt-muted">'+esc(t('没有子代理定义。'))+'</td></tr>';
    const mcp=(x.mcp_config||[]).map(m=>{
      const st=(x.mcp_status||[]).find(s=>s.name===m.name);
      const cls=!m.enabled?'is-muted':(!st?'is-warn':(st.alive?'is-ok':'is-bad'));
      const state=!m.enabled?t('停用'):(!st?t('未连接'):(st.alive?t('已连接 {n} 工具',{n:st.tools}):t('失败')));
      const use=(m.enabled&&st&&st.alive)?`<button data-name="${esc(m.name)}" data-onclick="startMCPFromButton()">${esc(t('使用'))}</button>`:'';
      return `<tr><td>${esc(m.name)}</td><td>${esc(m.target)}</td><td><span class="status-pill ${cls}">${esc(state)}</span></td><td>${esc(st&&st.err||'')}</td><td>${use}</td></tr>`;
    }).join('')||'<tr><td colspan="5" class="txt-muted">'+esc(t('未配置 MCP 服务。'))+'</td></tr>';
    const dev=(x.devices||[]).map(d=>`<tr><td>${esc(d.name)}</td><td>${esc(d.created)}</td><td>${esc(d.last)}</td><td>${d.expired?'<span class="status-pill is-bad">'+esc(t('已过期'))+'</span>':'<span class="status-pill is-ok">'+esc(t('有效'))+'</span>'}</td></tr>`).join('')||'<tr><td colspan="4" class="txt-muted">'+esc(t('没有已配对设备。'))+'</td></tr>';
    const tplOpts=mcpCatalog.map(tp=>`<option value="${esc(tp.id)}" ${tp.installed?'disabled':''}>${esc(tp.name)}${tp.installed?esc(t('（已安装）')):''}</option>`).join('');
    const mcpInstall=`<div class="settings-card"><h2>${esc(t('安装 MCP'))} <small>${esc(t('模板'))}</small></h2><div class="sgrid"><div class="sfield"><label>${esc(t('模板'))}</label><select id="mcpTpl" data-onchange="renderMCPParams()">${tplOpts}</select></div></div><div id="mcpParams"></div><div class="settings-actions mt10" ><button class="primary" data-onclick="installMCPForm()">${esc(t('安装'))}</button><span class="help" id="mcpInstallMsg"></span></div></div>`;
    const onCnt=(x.skills||[]).filter(s=>s.enabled!==false).length;
    const skillN=(x.skills||[]).length,agentN=(x.agents||[]).length,mcpN=(x.mcp_config||[]).length,instN=(x.plugins||[]).length,devN=(x.devices||[]).length;
    c.innerHTML=`<div class="seg-tabs" role="tablist" aria-label="${esc(t('扩展分区'))}"><button type="button" class="seg-tab" role="tab" data-ext-tab="market" data-onclick="setExtSubTab('market')">${esc(t('插件市场'))}</button><button type="button" class="seg-tab" role="tab" data-ext-tab="installed" data-onclick="setExtSubTab('installed')">${esc(t('已装插件'))}<span class="seg-badge">${instN}</span></button><button type="button" class="seg-tab" role="tab" data-ext-tab="skills" data-onclick="setExtSubTab('skills')">${esc(t('技能与子代理'))}<span class="seg-badge">${skillN+agentN}</span></button><button type="button" class="seg-tab" role="tab" data-ext-tab="mcp" data-onclick="setExtSubTab('mcp')">${esc(t('MCP 与设备'))}<span class="seg-badge">${mcpN+devN}</span></button></div><div class="ext-panel" data-ext-panel="market"><div id="extMarketPanel"></div></div><div class="ext-panel" data-ext-panel="installed"><div class="settings-card"><h2>${esc(t('已安装插件'))} <small>${esc(t('本地 ZIP / MCP'))}</small></h2><p class="help">${esc(x.plugin_warning||t('插件以当前用户权限运行，不是沙箱。'))}</p><div id="extInstalledPanel"></div><div class="sgrid mt10"><div class="sfield"><label>${esc(t('本地插件 ZIP'))}</label><input id="pluginZipPath" placeholder="C:\\path\\plugin.zip"></div></div><div class="settings-actions"><button class="primary" data-onclick="pluginPreviewForm()">${esc(t('预览安装'))}</button><span class="help" id="pluginMsg"></span></div><div id="pluginPreviewBox"></div></div></div><div class="ext-panel" data-ext-panel="skills"><div class="settings-card"><h2>${esc(t('技能'))} <small>${esc(t('{a}/{b} 个已启用',{a:onCnt,b:skillN}))}</small></h2><p class="help">${esc(t('点“开始”会新建会话并预填角色提示词；右侧可启用/禁用或复制技能。'))}</p><div class="table-wrap"><table class="usage-table"><thead><tr><th>${esc(t('名称'))}</th><th>${esc(t('范围'))}</th><th>${esc(t('状态'))}</th><th>${esc(t('说明'))}</th><th>${esc(t('操作'))}</th></tr></thead><tbody>${skills}</tbody></table></div></div><div class="settings-card"><h2>${esc(t('子代理'))} <small>${esc(x.agent_warn||'')}</small></h2><div class="table-wrap"><table class="usage-table"><thead><tr><th>${esc(t('名称'))}</th><th>${esc(t('模型'))}</th><th>${esc(t('说明'))}</th><th>${esc(t('工具'))}</th><th>${esc(t('操作'))}</th></tr></thead><tbody>${agents}</tbody></table></div><div class="settings-actions mt10"><button class="primary" data-onclick="openAgentModal()">${esc(t('新建子代理'))}</button><span class="help">${esc(t('保存在 .harness/agents，随项目进版本库。'))}</span></div></div></div><div class="ext-panel" data-ext-panel="mcp"><div class="settings-card"><h2>${esc(t('MCP 服务'))}</h2><div class="table-wrap"><table class="usage-table"><thead><tr><th>${esc(t('名称'))}</th><th>${esc(t('目标'))}</th><th>${esc(t('状态'))}</th><th>${esc(t('错误'))}</th><th>${esc(t('操作'))}</th></tr></thead><tbody>${mcp}</tbody></table></div><div class="settings-actions mt10" ><button data-onclick="reloadMCPUI()">${esc(t('重连 MCP'))}</button></div></div>${mcpInstall}<div class="settings-card"><h2>${esc(t('已配对设备'))} <small>${esc(t('{n} 个',{n:devN}))}</small></h2><div class="table-wrap"><table class="usage-table"><thead><tr><th>${esc(t('名称'))}</th><th>${esc(t('配对'))}</th><th>${esc(t('最后使用'))}</th><th>${esc(t('状态'))}</th></tr></thead><tbody>${dev}</tbody></table></div><p class="help mt10" >${esc(t('记忆条目：{a}（其中用户级 {b} 条）',{a:x.memory||0,b:x.user_memory||0}))}</p></div></div>`;
    renderMCPParams();
    setMsgTo('extensionsMsg','');
    renderPluginSection(c,x);
    applyExtSubTab();
  }catch(e){c.innerHTML=stateBlock('error',t('扩展读取失败'),e)}
}

let pluginPendingZip='', pluginMarketData={}, pluginMarketQuery='', pluginMarketInstalling='', pluginMarketAutoChecked=false, pluginPreviewTarget=null, pluginPreviewBlocked=false, pluginPreviewWasm=false;
function renderPluginSection(host,x){
 const list=x.plugins||[];
 const rows=list.map(p=>{
  const on=p.enabled;
  const perms=p.permission_summary||t('未声明额外权限');
  const verified=p.verified?'<span class="status-pill is-ok">'+esc(t('清单已签名'))+'</span>':'<span class="status-pill is-warn">'+esc(t('未验证来源'))+'</span>';
  const state=on?(p.connected?t('已连接 {n} 工具',{n:p.tools}):t('已启用 / 未连接')):t('已禁用');
  const statePill=`<span class="status-pill ${on?(p.connected?'is-ok':'is-warn'):'is-muted'}">${esc(state)}</span>`;
  const err=p.error?'<div class="help txt-bad">'+esc(p.error)+'</div>':'';
  const lastErr=p.last_error?'<div class="help txt-bad">'+esc(t('最近错误'))+(p.last_error_stage?' ['+esc(p.last_error_stage)+']':'')+t('：')+esc(p.last_error)+' · '+esc(p.last_error_at||'')+'</div>':'';
  const rollback=p.previous?`<button data-onclick="pluginRollbackForm('${esc(p.id)}')">${esc(t('回滚 v{v}',{v:p.previous}))}</button>`:'';
  const settingsBtn=p.has_settings?`<button data-onclick="pluginSettingsForm('${esc(p.id)}')">${esc(t('配置'))}</button>`:'';
  const svc=(p.provides||[]).length?`<div class="help">${esc(t('服务：'))}${p.provides.map(esc).join(isEnLang()?', ':'、')}</div>`:'';
  const grants=(p.grants||[]).map(g=>`<div class="help">${esc(g.label)}${esc(t('：'))}${g.granted?esc(t('已授予')):'<span class="txt-bad">'+esc(t('已撤销'))+'</span>'} <button data-onclick="pluginCapabilityForm('${esc(p.id)}','${esc(g.code)}',${g.granted?'false':'true'})">${esc(g.granted?t('撤销'):t('授予'))}</button></div>`).join('');
  return `<tr><td>${esc(p.name||p.id)}<div class="help">${esc(p.id)} · ${esc(p.version)}</div>${svc}</td><td>${verified}<div class="help">${esc(p.pubkey_fp||'')}${p.verified?' · '+esc(t('签名仅覆盖清单')):''}</div></td><td>${esc(perms)}${grants}</td><td>${statePill}${err}${lastErr}</td><td><div class="settings-actions"><button data-onclick="pluginToggleForm('${esc(p.id)}',${on?'false':'true'})">${esc(on?t('禁用'):t('启用'))}</button>${settingsBtn}${rollback}<button data-onclick="pluginUninstallForm('${esc(p.id)}')">${esc(t('卸载'))}</button></div></td></tr>`;
 }).join('')||'<tr><td colspan="5" class="txt-muted">'+esc(t('还没有安装插件。'))+'</td></tr>';
 const installed=$('extInstalledPanel');
 if(installed){
  installed.innerHTML=`<div class="table-wrap"><table class="usage-table"><thead><tr><th>${esc(t('插件'))}</th><th>${esc(t('来源'))}</th><th>${esc(t('权限'))}</th><th>${esc(t('状态'))}</th><th>${esc(t('操作'))}</th></tr></thead><tbody>${rows}</tbody></table></div><div id="pluginSettingsBox"></div><div class="settings-card"><h2>${esc(t('服务引擎'))} <small>${esc(t('插件提供的能力'))}</small></h2><div id="extServicePanel"></div><span class="help" id="pluginServiceMsg"></span></div>`;
  renderPluginServicePanel(x.plugin_services||[]);
 }
 const market=$('extMarketPanel');
 if(market){market.replaceChildren(pluginMarketCard(x.plugin_market||{}))}
 renderPluginMarketList();
 if(!pluginMarketAutoChecked&&pluginMarketData.url&&!(pluginMarketData.status&&pluginMarketData.status.fetched_at)&&typeof window.probeStay!=='function'){
   pluginMarketAutoChecked=true;
   try{Promise.resolve(window.pluginMarketRefresh()).catch(()=>{})}catch(_){}
 }
}
function renderPluginServicePanel(list){
 const host=$('extServicePanel');if(!host)return;
 const items=list||[];
 if(!items.length){host.innerHTML='<p class="help">'+esc(t('没有可用的服务契约。'))+'</p>';return}
 host.innerHTML=items.map(s=>{
  const cands=s.candidates||[];
  const opts=cands.map(c=>`<option value="${esc(c.id)}" ${s.selected===c.id?'selected':''}>${esc(c.name)} v${esc(c.version)}${c.enabled?'':esc(t('（已禁用）'))}</option>`).join('');
  const sel=cands.length?`<select data-onchange="pluginServiceSelectChange('${esc(s.service)}',this.value)"><option value="">${esc(t('未选择'))}</option>${opts}</select>`:'<p class="help">'+esc(t('还没有插件提供该服务，去插件市场安装。'))+'</p>';
  return `<div class="sfield"><label>${esc(s.service)} <small>${esc(s.summary||'')}</small></label>${sel}<div class="settings-actions mt10"><button data-onclick="pluginServiceRunTest('${esc(s.service)}')">${esc(t('测试引擎'))}</button>${s.sensitive?'<span class="help">'+esc(t('该服务会接触你的录音等敏感数据。'))+'</span>':''}</div></div>`;
 }).join('');
}
async function pluginServiceSelectChange(service,id){
 try{await window.pluginServiceSet(service,id);await renderExtensions();setMsgTo('pluginServiceMsg',t('已更新服务引擎'),'ok')}
 catch(e){setMsgTo('pluginServiceMsg',t('切换失败：')+e,'bad')}
}
async function pluginServiceRunTest(service){
 setMsgTo('pluginServiceMsg',t('正在调用插件…'),'');
 try{const out=await window.pluginServiceTest(service);setMsgTo('pluginServiceMsg',t('插件返回：')+(out||t('（空文本）')),'ok')}
 catch(e){setMsgTo('pluginServiceMsg',t('调用失败：')+e,'bad')}
}
async function pluginSettingsForm(id){
 const box=$('pluginSettingsBox');if(!box)return;
 box.innerHTML='<div class="settings-card">'+esc(t('正在读取插件设置…'))+'</div>';
 try{
  const d=await window.pluginSettingsGet(id);
  const fields=(d.settings||[]).map(f=>{
   let input='';
   if(f.type==='enum'){input=`<select data-setting-key="${esc(f.key)}">${(f.enum||[]).map(o=>`<option ${o===(f.value||'')?'selected':''}>${esc(o)}</option>`).join('')}</select>`}
   else if(f.type==='bool'){input=`<select data-setting-key="${esc(f.key)}"><option value="false">false</option><option value="true" ${f.value==='true'?'selected':''}>true</option></select>`}
   else if(f.type==='secret'){input=`<input type="password" data-setting-key="${esc(f.key)}" placeholder="${esc(f.has_value?t('已设置；留空保持不变'):t('未设置'))}" autocomplete="new-password">`}
   else{input=`<input data-setting-key="${esc(f.key)}" value="${esc(f.value||'')}">`}
   return `<div class="sfield"><label>${esc(f.label)}${f.required?' *':''}</label>${input}${f.help?`<div class="help">${esc(f.help)}</div>`:''}</div>`;
  }).join('')||'<p class="help">'+esc(t('该插件没有声明设置项。'))+'</p>';
  box.innerHTML=`<div class="settings-card"><h2>${esc(t('配置'))} ${esc(d.name||d.id)} <small>${esc(d.id)}</small></h2>${(d.provides||[]).length?`<p class="help">${esc(t('提供：'))}${d.provides.map(esc).join(isEnLang()?', ':'、')}</p>`:''}<div class="sgrid">${fields}</div><div class="settings-actions mt10"><button class="primary" data-onclick="pluginSettingsSubmit('${esc(d.id)}')">${esc(t('保存设置'))}</button><button data-onclick="pluginSettingsClose()">${esc(t('关闭'))}</button><span class="help" id="pluginSettingsMsg"></span></div></div>`;
 }catch(e){box.innerHTML='';setMsgTo('pluginMsg',t('读取设置失败：')+e,'bad')}
}
function pluginSettingsClose(){const box=$('pluginSettingsBox');if(box)box.innerHTML=''}
async function pluginSettingsSubmit(id){
 const values={};
 document.querySelectorAll('#pluginSettingsBox [data-setting-key]').forEach(el=>{
  if(el.type==='password'&&!el.value)return; // secret 留空表示保持不变
  values[el.dataset.settingKey]=el.value;
 });
 try{await window.pluginSettingsSave(id,values);setMsgTo('pluginSettingsMsg',t('已保存，插件将重连'),'ok');await renderExtensions()}
 catch(e){setMsgTo('pluginSettingsMsg',t('保存失败：')+e,'bad')}
}
// ── 语音输入：WebView2 采集 → 16 kHz 单声道 WAV → 服务插件转写 ──
let voiceStream=null, voiceCtx=null, voiceNode=null, voiceGain=null, voiceChunks=[], voiceLimitTimer=null, voiceStarting=false, voiceGen=0;
function voiceSupported(){return !!(navigator.mediaDevices&&navigator.mediaDevices.getUserMedia&&(window.AudioContext||window.webkitAudioContext))}
function voiceMsg(text,kind){
 const el=$('voiceMsg'),box=$('voiceStatus');if(!el)return;
 const msg=text||'';
 el.textContent=msg;
 el.title=msg;
 const bad=kind==='bad',rec=kind==='recording';
 el.classList.toggle('txt-bad',bad);
 if(box){box.hidden=!msg;box.classList.toggle('is-bad',bad);box.classList.toggle('is-recording',rec)}
}
function dismissVoiceMsg(){voiceMsg('')}
async function toggleVoiceInput(){
 if(voiceStarting)return;
 if(voiceStream){await stopVoiceInput(true);return}
 if(!voiceSupported()){voiceMsg(t('当前环境不支持麦克风'),'bad');return}
 voiceStarting=true;
 const gen=++voiceGen;
 try{
  let eng={};try{eng=await window.voiceEngine()||{}}catch(_){}
  if(gen!==voiceGen)return;
  if(!eng.id||eng.enabled===false){openToolSheet('extensions');setMsgTo('pluginServiceMsg',t('请先安装并启用语音插件'),'bad');return}
  const stream=await navigator.mediaDevices.getUserMedia({audio:true});
  if(gen!==voiceGen||!$('micBtn')){try{stream.getTracks().forEach(x=>x.stop())}catch(_){}return}
  voiceStream=stream;
  const AC=window.AudioContext||window.webkitAudioContext;
  voiceCtx=new AC();
  const src=voiceCtx.createMediaStreamSource(voiceStream);
  const node=voiceCtx.createScriptProcessor(4096,1,1);
  const gain=voiceCtx.createGain();
  gain.gain.value=0; // 静音接地，避免部分 Win7 声卡驱动产生回放底噪
  voiceChunks=[];
  node.onaudioprocess=e=>{voiceChunks.push(new Float32Array(e.inputBuffer.getChannelData(0)))};
  src.connect(node);node.connect(gain);gain.connect(voiceCtx.destination);
  voiceNode=node;
  voiceGain=gain;
  $('micBtn').classList.add('recording');
  $('micBtn').title=t('停止并转写');
  voiceMsg(t('录音中，点击停止…最长 2 分钟'),'recording');
  voiceLimitTimer=setTimeout(()=>stopVoiceInput(true),120000);
 }catch(e){releaseVoice();const btn=$('micBtn');if(btn)btn.classList.remove('recording');voiceMsg(t('麦克风不可用：')+e,'bad')}
 finally{voiceStarting=false}
}
function releaseVoice(){
 voiceGen++;
 if(voiceLimitTimer){clearTimeout(voiceLimitTimer);voiceLimitTimer=null}
 if(voiceNode){try{voiceNode.disconnect()}catch(_){} voiceNode=null}
 if(voiceGain){try{voiceGain.disconnect()}catch(_){} voiceGain=null}
 if(voiceCtx){try{voiceCtx.close()}catch(_){} voiceCtx=null}
 if(voiceStream){try{voiceStream.getTracks().forEach(x=>x.stop())}catch(_){} voiceStream=null}
 voiceChunks=[];
}
async function stopVoiceInput(transcribe){
 const chunks=voiceChunks, rate=voiceCtx?voiceCtx.sampleRate:44100;
 releaseVoice();
 const btn=$('micBtn');if(btn){btn.classList.remove('recording');btn.title=t('语音输入（点击开始/停止）')}
 if(!transcribe||!chunks.length){chunks.length=0;voiceMsg('');return}
 if(btn)btn.disabled=true;
 voiceMsg(t('正在转写…'));
 try{
  const pcm=mergeVoiceChunks(chunks);
  const wav=encodeVoiceWAV(downsamplePCM(pcm,rate,16000),16000);
  const text=await window.transcribeAudio(bytesToBase64(wav));
  insertTranscription(text);
  voiceMsg('');
 }catch(e){voiceMsg(t('转写失败：')+e,'bad')}
 finally{chunks.length=0;if(btn)btn.disabled=false}
}
function mergeVoiceChunks(chunks){
 let n=0;for(const c of chunks)n+=c.length;
 const out=new Float32Array(n);let o=0;
 for(const c of chunks){out.set(c,o);o+=c.length}
 return out;
}
function downsamplePCM(data,from,to){
 if(from===to)return data;
 const ratio=from/to, outLen=Math.floor(data.length/ratio), out=new Float32Array(outLen);
 for(let i=0;i<outLen;i++){
  const pos=i*ratio, idx=Math.floor(pos), frac=pos-idx;
  const a=data[idx]||0, b=idx+1<data.length?data[idx+1]:a;
  out[i]=a+(b-a)*frac;
 }
 return out;
}
function encodeVoiceWAV(samples,rate){
 const buf=new ArrayBuffer(44+samples.length*2), v=new DataView(buf);
 const w=(o,s)=>{for(let i=0;i<s.length;i++)v.setUint8(o+i,s.charCodeAt(i))};
 w(0,'RIFF');v.setUint32(4,36+samples.length*2,true);w(8,'WAVE');w(12,'fmt ');
 v.setUint32(16,16,true);v.setUint16(20,1,true);v.setUint16(22,1,true);
 v.setUint32(24,rate,true);v.setUint32(28,rate*2,true);v.setUint16(32,2,true);v.setUint16(34,16,true);
 w(36,'data');v.setUint32(40,samples.length*2,true);
 for(let i=0,o=44;i<samples.length;i++,o+=2){
  const s=Math.max(-1,Math.min(1,samples[i]));
  v.setInt16(o,s<0?s*0x8000:s*0x7FFF,true);
 }
 return new Uint8Array(buf);
}
function bytesToBase64(bytes){
 let bin='';const step=0x8000;
 for(let i=0;i<bytes.length;i+=step)bin+=String.fromCharCode.apply(null,bytes.subarray(i,i+step));
 return btoa(bin);
}
function insertTranscription(text){
 const t=String(text||'').trim();if(!t)return;
 const el=$('input');if(!el)return;
 const start=el.selectionStart??el.value.length, end=el.selectionEnd??start;
 const before=el.value.slice(0,start), after=el.value.slice(end);
 const insert=(before&&!/\s$/.test(before)?' ':'')+t+(after&&!/^\s/.test(after)?' ':'');
 el.value=before+insert+after;
 const pos=start+insert.length;
 try{el.setSelectionRange(pos,pos)}catch(_){}
 el.dispatchEvent(new Event('input',{bubbles:true}));
 el.focus();
}
async function pluginPreviewForm(){
 const el=$('pluginZipPath');const p=el?el.value.trim():'';
 if(!p){setMsgTo('pluginMsg',t('请填写 ZIP 路径'),'bad');return}
 try{
  const pv=await window.pluginPreview(p);pluginPendingZip=p;
  const perms=(pv.permissions||[]).map(x=>`${esc(x.label)}（${esc(x.code)}）`).join('<br>')||esc(t('未声明额外权限'));
  const depIssues=pv.dependency_issues||[];
  const depBlock=depIssues.length?'<p class="help txt-bad">'+esc(t('依赖不满足：'))+'<br>'+depIssues.map(esc).join('<br>')+'</p>':'';
  const runtimeIssues=pv.runtime_issues||[];
  const runtimeBlock=runtimeIssues.length?'<p class="help txt-bad">'+esc(t('运行时检测失败：'))+'<br>'+runtimeIssues.map(esc).join('<br>')+'</p>':'';
  const runtimeInfo=(pv.runtimes||[]).filter(r=>r&&r.command).map(r=>r.command+(r.version?' '+r.version:(r.bundled?t('（随包）'):''))).join(isEnLang()?', ':'、');
  const runtimeLine=runtimeInfo?'<p class="help">'+esc(t('运行时：'))+esc(runtimeInfo)+'</p>':'';
  const blocked=depIssues.length||runtimeIssues.length;
  pluginPreviewBlocked=!!blocked; pluginPreviewWasm=!!pv.wasm;
  const blockLabel=depIssues.length?t('依赖不满足'):t('运行时不满足');
  const installBtn=blocked?'<button disabled>'+blockLabel+'</button>':(pv.wasm?'<button class="primary" id="pluginInstallBtn" disabled data-onclick="pluginInstallConfirm()">'+esc(t('确认安装'))+'</button>':'<button class="primary" data-onclick="pluginInstallConfirm()">'+esc(t('确认安装'))+'</button>');
  const wasmCaps=(pv.capabilities||[]);
  const wasmBlock=pv.wasm?`<div class="mt10"><p class="help"><b>${esc(t('WASM 能力'))}</b>${esc(t('：'))}${wasmCaps.length?wasmCaps.map(esc).join(isEnLang()?', ':'、'):esc(t('无额外能力'))}</p>${(pv.http_hosts||[]).length?'<p class="help">'+esc(t('HTTP 白名单：'))+pv.http_hosts.map(esc).join(isEnLang()?', ':'、')+'</p>':''}<label class="check p0"><input type="checkbox" id="pluginCapConfirm" data-onchange="pluginCapChanged()"> ${esc(t('我理解 WASM 沙箱只限制模块代码，宿主能力由我确认'))}</label></div>`:'';
  const box=$('pluginPreviewBox');
  box.innerHTML=`<div class="settings-card"><h2>${esc(t('确认安装'))} ${esc(pv.name)} <small>v${esc(pv.version)}</small></h2><p class="help">${esc(t('作者：'))}${esc(pv.author)} · ${esc(pv.verified?t('清单已签名（整包未校验）'):t('未验证来源'))} ${esc(pv.pubkey_fp||'')}</p><p class="help">${esc(t('权限：'))}<br>${perms}</p><p class="help">${esc(t('命令：'))}${esc(pv.command)} ${esc((pv.args||[]).join(' '))}</p>${runtimeLine}${depBlock}${runtimeBlock}${wasmBlock}<p class="help">${esc(pv.warning)}</p><div class="settings-actions">${installBtn}<button data-onclick="pluginCancelPreview()">${esc(t('取消'))}</button></div></div>`;
 }catch(e){setMsgTo('pluginMsg',t('预览失败：')+e,'bad')}
}
function pluginCancelPreview(){pluginPendingZip='';pluginPreviewBlocked=false;pluginPreviewWasm=false;const box=$('pluginPreviewBox');if(box)box.innerHTML='';setMsgTo('pluginMsg',t('已取消'),'')}
function pluginCapChanged(){const cb=$('pluginCapConfirm'),btn=$('pluginInstallBtn');if(cb&&btn&&!pluginPreviewBlocked)btn.disabled=!cb.checked}
async function pluginInstallConfirm(){
 if(!pluginPendingZip){setMsgTo('pluginMsg',t('请先预览插件包'),'bad');return}
 try{await window.pluginInstallLocal(pluginPendingZip);pluginPendingZip='';setMsgTo('pluginMsg',t('已安装（默认禁用）'),'ok');await renderExtensions()}
 catch(e){setMsgTo('pluginMsg',t('安装失败：')+e,'bad')}
}
async function pluginCapabilityForm(id,code,granted){
  const ok=await openConfirmModal(t('WASM 能力管理'),t('{act}插件 {id} 的能力 {code}？{extra}',{act:granted?t('授予'):t('撤销'),id,code,extra:granted?'':t('撤销后插件会失去该能力，MCP 将重启。')}),t('确定'));
  if(!ok)return;
  try{await window.pluginCapabilityToggle(id,code,granted);await renderExtensions();setMsgTo('pluginMsg',t('能力已更新'),'ok')}
  catch(e){setMsgTo('pluginMsg',t('能力修改失败：')+e,'bad')}
}
async function pluginToggleForm(id,enable){
 try{
  if(enable){const pv=await window.pluginEnablePreview(id);const blocked=[].concat(pv.dependency_issues||[],pv.runtime_issues||[]);if(blocked.length){setMsgTo('pluginMsg',t('无法启用：')+blocked.join(isEnLang()?'; ':'；'),'bad');return}const caps=(pv.capabilities||[]).join(isEnLang()?', ':'、');const hosts=(pv.http_hosts||[]).join(isEnLang()?', ':'、');const wasmInfo=pv.wasm?`\n\n${t('WASM 能力：')}${caps||t('无额外能力')}${hosts?`\n${t('HTTP 白名单：')}${hosts}`:''}\n${t('注意：WASM 沙箱只限制模块代码。')}`:'';const ok=await openConfirmModal(t('启用插件 {name} v{v}',{name:pv.name,v:pv.version}),`${t('权限：')}${pv.permission_summary}${wasmInfo}\n\n${pv.warning}`,t('启用'));if(!ok)return}
  await window.pluginToggle(id,enable);await renderExtensions();
 }catch(e){setMsgTo('pluginMsg',t('操作失败：')+e,'bad')}
}
async function pluginUninstallForm(id){
 try{if(!await openConfirmModal(t('卸载插件'),t('卸载插件 {id}？插件目录与配置记录都会被删除。',{id}),t('卸载')))return;await window.pluginUninstall(id);await renderExtensions()}
 catch(e){setMsgTo('pluginMsg',t('卸载失败：')+e,'bad')}
}
async function pluginRollbackForm(id){
 try{
  if(!await openConfirmModal(t('回滚插件'),t('回滚插件 {id} 到上一版？当前版本会保留为回滚目标。',{id}),t('回滚')))return;
  setMsgTo('pluginMsg',t('正在回滚…'),'');
  await window.pluginRollback(id);
  setMsgTo('pluginMsg',t('已回滚'),'ok');
  await renderExtensions();
 }catch(e){setMsgTo('pluginMsg',t('回滚失败：')+e,'bad')}
}
function pluginFmtBytes(n){n=Number(n)||0;if(n>=1048576)return (n/1048576).toFixed(1)+' MB';if(n>=1024)return Math.round(n/1024)+' KB';return n+' B'}
function pluginMarketStatusText(m){
 const st=(m&&m.status)||{};const bits=[];
 if(!m||!m.url)bits.push(t('未配置索引地址'));
 else if(!st.fetched_at)bits.push(t('尚未检查市场'));
 else if(st.verified)bits.push(t('索引已验签')+(st.key_id?'（'+st.key_id+'）':''));
 else bits.push(t('索引未验签'));
 if(st.from_cache)bits.push(t('缓存')+(st.stale?' / '+t('过期'):''));
 if(st.offline)bits.push(t('离线'));
 if(st.count)bits.push(t('{n} 个插件',{n:st.count}));
 if(st.fetched_at)bits.push(t('检查于 ')+st.fetched_at);
 if(st.warning)bits.push(st.warning);
 return bits.join(' · ')||t('尚未检查市场');
}
function pluginMarketCard(m){
 pluginMarketData=m||{};
 const card=document.createElement('div');
 card.className='settings-card';
 card.innerHTML=`<h2>${esc(t('插件市场'))} <small>${esc(t('签名索引'))}</small></h2><p class="help">${esc(t('从签名索引安装工具插件；安装前会校验整包 SHA256、作者公钥与权限。插件仍以当前用户权限运行，不是沙箱。'))}</p><div class="sgrid"><div class="sfield"><label>${esc(t('索引地址'))}</label><input id="pluginIndexUrl" value="${esc(pluginMarketData.url||'')}" placeholder="https://…/index.json"></div></div><details class="mt10"><summary class="help">${esc(t('私有源公钥（key_id=BASE64，每行一个）'))}</summary><div class="sfield"><textarea id="pluginIndexKeys" rows="3" placeholder="my-key=BASE64_ED25519_PUBLIC_KEY">${esc(pluginMarketData.keys||'')}</textarea></div></details><div class="settings-actions"><button class="primary" data-onclick="pluginMarketSaveCheck()">${esc(t('保存并检查'))}</button><button data-onclick="pluginMarketReset()">${esc(t('恢复默认'))}</button><span class="help" id="pluginMarketMsg">${esc(pluginMarketStatusText(pluginMarketData))}</span></div><div class="sgrid mt10"><div class="sfield"><label>${esc(t('搜索'))}</label><input id="pluginMarketSearch" placeholder="${esc(t('按名称 / ID / 描述过滤'))}" data-oninput="filterPluginMarket()"></div></div><div id="pluginMarketList"></div><div id="pluginMarketPreviewBox"></div>`;
 return card;
}
function renderPluginMarketList(){
 const box=$('pluginMarketList');if(!box)return;
 const all=pluginMarketData.plugins||[];const q=(pluginMarketQuery||'').trim().toLowerCase();
 const list=q?all.filter(p=>[p.id,p.name,p.summary,p.author].join(' ').toLowerCase().indexOf(q)>=0):all;
 if(!all.length){
  const st=pluginMarketStatusText(pluginMarketData);
  box.innerHTML='<div class="market-empty"><b>'+esc(t('插件市场'))+'</b><span>'+esc(st===t('尚未检查市场')?t('点击「保存并检查」获取签名插件列表。'):st)+'</span></div>';
  return;
 }
 if(!list.length){box.innerHTML='<p class="help">'+esc(t('没有匹配的插件。'))+'</p>';return}
 const rows=list.map(p=>{
  const latest=p.latest||'';const perms=p.permission_summary||t('未声明额外权限');
  const deps=p.dependency_summary?(' · '+t('依赖 ')+p.dependency_summary):'';
  const depIssues=p.dependency_issues||[];
  const depBlock=depIssues.length?'<div class="help txt-bad">'+esc(depIssues.join(isEnLang()?'; ':'；'))+'</div>':'';
  const lastErr=p.last_error?'<div class="help txt-bad">'+esc(t('最近错误'))+(p.last_error_stage?' ['+esc(p.last_error_stage)+']':'')+t('：')+esc(p.last_error)+' · '+esc(p.last_error_at||'')+'</div>':'';
  let state='',action='';
  if(p.installed){
   state=t('已安装 ')+(p.installed_version||'');
   if(p.update){action=depIssues.length?'<button disabled title="'+esc(depIssues.join(isEnLang()?'; ':'；'))+'">'+esc(t('更新'))+'</button>':`<button class="primary" data-onclick="pluginMarketPreviewForm('${esc(p.id)}','${esc(latest)}')">${esc(t('更新'))}</button>`}
   else{action='<button disabled>'+esc(t('已安装'))+'</button>'}
  }
  else if(!p.compatible){state=t('需要 Harness ≥ ')+(p.min_app||'?');action='<button disabled>'+esc(t('不兼容'))+'</button>'}
  else if(depIssues.length){state=t('依赖不满足');action='<button disabled title="'+esc(depIssues.join(isEnLang()?'; ':'；'))+'">'+esc(t('依赖不满足'))+'</button>'}
  else if(pluginMarketInstalling){state=pluginMarketInstalling===p.id?t('正在安装…'):t('等待其他安装');action='<button disabled>'+(pluginMarketInstalling===p.id?t('安装中…'):t('等待'))+'</button>'}
  else{state=t('可安装');action=`<button class="primary" data-onclick="pluginMarketPreviewForm('${esc(p.id)}','${esc(latest)}')">${esc(t('安装'))}</button>`}
  return `<tr><td>${esc(p.name||p.id)}<div class="help">${esc(p.id)}${latest?' · v'+esc(latest):''}${esc(deps)}</div>${depBlock}${lastErr}</td><td>${esc(p.summary||'')}</td><td>${esc(perms)}</td><td>${esc(p.author||'')}</td><td>${statusPillText(state)}</td><td>${action}</td></tr>`;
 }).join('');
 box.innerHTML=`<div class="table-wrap"><table class="usage-table"><thead><tr><th>${esc(t('插件'))}</th><th>${esc(t('说明'))}</th><th>${esc(t('权限'))}</th><th>${esc(t('作者'))}</th><th>${esc(t('状态'))}</th><th>${esc(t('操作'))}</th></tr></thead><tbody>${rows}</tbody></table></div>`;
}
function filterPluginMarket(){const el=$('pluginMarketSearch');pluginMarketQuery=el?el.value:'';renderPluginMarketList()}
async function pluginMarketSaveCheck(){
 const url=($('pluginIndexUrl')||{}).value||'',keys=($('pluginIndexKeys')||{}).value||'';
 try{
  const m=await window.pluginIndexSave(url,keys);pluginMarketData=m||pluginMarketData;renderPluginMarketList();
  setMsgTo('pluginMarketMsg',t('已保存，正在检查市场…'),'');
  await window.pluginMarketRefresh();
 }catch(e){setMsgTo('pluginMarketMsg',t('保存/检查失败：')+e,'bad')}
}
async function pluginMarketReset(){
 try{const m=await window.pluginIndexReset();pluginMarketData=m||pluginMarketData;const u=$('pluginIndexUrl');if(u)u.value=pluginMarketData.url||'';renderPluginMarketList();setMsgTo('pluginMarketMsg',t('已恢复默认索引地址，正在检查…'),'');await window.pluginMarketRefresh()}
 catch(e){setMsgTo('pluginMarketMsg',t('恢复失败：')+e,'bad')}
}
async function pluginMarketPreviewForm(id,version){
 try{
  const pv=await window.pluginMarketPreview(id,version);
  pluginPreviewTarget={id:pv.id||id,version:pv.version||version};
  const perms=(pv.permissions||[]).map(x=>`${esc(x.label)}（${esc(x.code)}）`).join('<br>')||esc(t('未声明额外权限'));
  const size=pv.size>0?pluginFmtBytes(pv.size):t('未知');
  const deps=pv.dependency_summary?`<p class="help">${esc(t('依赖：'))}${esc(pv.dependency_summary)}</p>`:'';
  const depIssues=pv.dependency_issues||[];
  const depBlock=depIssues.length?'<p class="help txt-bad">'+esc(t('依赖不满足：'))+'<br>'+depIssues.map(esc).join('<br>')+'</p>':'';
  const actionText=pv.update?t('确认下载并升级'):t('确认下载并安装');
  const title=pv.update?t('确认升级'):t('确认安装');
  const current=pv.update&&pv.current_version?`<p class="help">${esc(t('当前版本'))} ${esc(pv.current_version)} → v${esc(pv.version)}</p>`:'';
  const added=(pv.permission_added||[]).map(x=>`${esc(x.label)}（${esc(x.code)}）`).join('<br>');
  const addedBlock=added?`<p class="help txt-bad">${esc(t('新版本新增权限，需要你明确确认：'))}<br>${added}</p>`:'';
  const installBtn=depIssues.length?'<button disabled>'+esc(t('依赖不满足'))+'</button>':`<button class="primary" data-onclick="pluginMarketInstallConfirm('${esc(pv.id)}','${esc(pv.version)}',${added?'true':'false'})">${esc(actionText)}</button>`;
  const depsBtn=depIssues.length?`<button data-onclick="pluginMarketInstallDepsUI('${esc(pv.id)}','${esc(pv.version)}')">${esc(t('安装缺失依赖'))}</button>`:'';
  const box=$('pluginMarketPreviewBox');
  box.innerHTML=`<div class="settings-card"><h2>${esc(title)} ${esc(pv.name)} <small>v${esc(pv.version)}</small></h2>${current}<p class="help">${esc(t('作者：'))}${esc(pv.author||'')} · ${esc(t('大小：'))}${esc(size)} · ${esc(t('整包 SHA256：'))}${esc((pv.sha256||'').slice(0,16))}…</p><p class="help">${esc(t('权限：'))}<br>${perms}</p>${addedBlock}${deps}${depBlock}<p class="help">${esc(pv.warning)}</p><div class="settings-actions">${installBtn}${depsBtn}<button data-onclick="pluginMarketCancelPreview()">${esc(t('取消'))}</button></div></div>`;
 }catch(e){setMsgTo('pluginMarketMsg',t('预览失败：')+e,'bad')}
}
function pluginMarketCancelPreview(){const box=$('pluginMarketPreviewBox');if(box)box.innerHTML='';pluginPreviewTarget=null;setMsgTo('pluginMarketMsg',t('已取消'),'')}
async function pluginMarketInstallDepsUI(id,version){
 try{
  setMsgTo('pluginMarketMsg',t('正在准备依赖…'),'');
  const r=await window.pluginMarketInstallDeps(id,version);
  if(r&&r.started===false)setMsgTo('pluginMarketMsg',r.message||t('依赖已满足'),'ok');
 }catch(e){setMsgTo('pluginMarketMsg',t('依赖安装失败：')+e,'bad')}
}
async function pluginMarketInstallConfirm(id,version,allowExpansion){
 try{
  const box=$('pluginMarketPreviewBox');if(box)box.innerHTML='';
  pluginMarketInstalling=id;renderPluginMarketList();
  setMsgTo('pluginMarketMsg',t('正在下载并校验…'),'');
  if(allowExpansion)await window.pluginMarketInstallConfirmed(id,version);
  else await window.pluginMarketInstall(id,version);
 }catch(e){pluginMarketInstalling='';renderPluginMarketList();setMsgTo('pluginMarketMsg',t('安装启动失败：')+e,'bad')}
}
window.pluginMarketChanged=m=>{
 if(m&&m.market){pluginMarketData=m.market;if(currentView==='settings'&&settingsTab==='extensions')renderPluginMarketList()}
 if(m&&m.error)setMsgTo('pluginMarketMsg',t('检查失败：')+m.error,'bad');
 else if(m&&m.ok)setMsgTo('pluginMarketMsg',t('市场已更新'),'ok');
};
window.pluginInstallProgress=p=>{
 if(!p||currentView!=='settings'||settingsTab!=='extensions')return;
 if(p.phase==='deps'){setMsgTo('pluginMarketMsg',t('正在安装依赖 {id} {v}…',{id:p.id,v:p.version}),'');return}
 const got=Number(p.received||0),total=Number(p.total||0);
 const pct=total>0?Math.min(100,Math.round(got*100/total)):0;
 setMsgTo('pluginMarketMsg',t('下载中 ')+(total>0?pct+'% ':'')+'('+pluginFmtBytes(got)+(total>0?' / '+pluginFmtBytes(total):'')+')','');
};
window.pluginInstallDone=async r=>{
 if(!r)return;
 pluginMarketInstalling='';
 if(r.deps){
  renderPluginMarketList();
  if(r.ok){
   setMsgTo('pluginMarketMsg',t('依赖已安装/启用，正在刷新预览…'),'ok');
   if(pluginPreviewTarget){try{await pluginMarketPreviewForm(pluginPreviewTarget.id,pluginPreviewTarget.version)}catch(_){}}
  }else{
   setMsgTo('pluginMarketMsg',t('依赖安装失败：')+(r.error||t('未知错误')),'bad');
  }
  return;
 }
 if(r.ok){
  if(r.upgrade){try{await window.pluginReloadAfterUpgrade()}catch(e){showToast(t('升级完成，但重载失败：')+e,true)}}
  setMsgTo('pluginMarketMsg',t(r.upgrade?'升级完成：':'安装完成：')+r.id+' '+r.version,'ok');
  showToast(r.upgrade?t('插件已升级'):t('插件已安装（默认禁用）'));
  renderExtensions();
 }else{
  setMsgTo('pluginMarketMsg',t(r.upgrade?'升级失败：':'安装失败：')+(r.error||t('未知错误')),'bad');
  renderPluginMarketList();
 }
};
function renderMCPParams(){const box=$('mcpParams');if(!box)return;const tpl=mcpCatalog.find(x=>x.id===($('mcpTpl')?$('mcpTpl').value:''));if(!tpl){box.innerHTML='';return}box.innerHTML=`<div class="sgrid">${(tpl.params||[]).map(p=>`<div class="sfield"><label>${esc(p.prompt)}${p.required?' *':''}</label><input id="mcp_p_${esc(p.key)}" type="${p.sensitive?'password':'text'}"></div>`).join('')||'<p class="help">'+esc(t('该模板无需参数。'))+'</p>'}</div><p class="help">${esc(tpl.needs||'')}${tpl.net?' · '+esc(t('安装/首次运行可能需要联网')):''}</p>`}
async function reloadMCPUI(){try{const st=await window.reloadMCP()||[];setMsgTo('extensionsMsg',t('MCP 已重连：')+st.map(s=>s.name+(s.alive?'(ok)':'(fail)')).join(isEnLang()?', ':'、'),'ok');await renderExtensions()}catch(e){setMsgTo('extensionsMsg',t('重连失败：')+e,'bad')}}
async function installMCPForm(){const tpl=mcpCatalog.find(x=>x.id===($('mcpTpl')?$('mcpTpl').value:''));if(!tpl){setMsgTo('mcpInstallMsg',t('请选择模板'),'bad');return}const vals={};(tpl.params||[]).forEach(p=>{const el=$('mcp_p_'+p.key);if(el)vals[p.key]=el.value});try{await window.installMCP(tpl.id,vals);setMsgTo('mcpInstallMsg',t('已安装；重启/重载后连接'),'ok');await renderExtensions()}catch(e){setMsgTo('mcpInstallMsg',t('安装失败：')+e,'bad')}}
async function copySkillForm(name,scope){
  try{
    const p=await window.copySkill(name,scope);
    setMsgTo('extensionsMsg',t('已复制：')+p,'ok');showToast(t('已复制技能：')+name);
    contextCache=null;await renderExtensions();
  }catch(e){setMsgTo('extensionsMsg',t('复制失败：')+e,'bad')}
}
async function toggleSkillUI(name,enabled){
  try{
    await window.toggleSkill(name,!!enabled);
    contextCache=null;
    const msg=t(enabled?'已启用技能：':'已禁用技能：')+name+t('（下轮对话立即生效）');
    showToast(msg);
    await refreshExtensionsUI();
  }catch(e){showToast(t('切换技能失败：')+e,true)}
}
function taskFailCardHTML(list){
  const rows=(list||[]).map(tf=>`<tr><td>${esc(tf.started)}</td><td>${esc(tf.title)}</td><td>${esc(t(taskStatusLabel(tf.status)))}</td><td>${esc(tf.error||'')}</td></tr>`).join('')||'<tr><td colspan="4" class="txt-muted">'+esc(t('没有失败的后台任务。'))+'</td></tr>';
  return `<div class="settings-card"><h2>${esc(t('后台任务失败'))}</h2><div class="table-wrap"><table class="usage-table"><thead><tr><th>${esc(t('时间'))}</th><th>${esc(t('任务'))}</th><th>${esc(t('状态'))}</th><th>${esc(t('原因'))}</th></tr></thead><tbody>${rows}</tbody></table></div><div class="settings-actions mt10"><button data-onclick="renderAutomation()">${esc(t('刷新'))}</button></div></div>`;
}
async function renderNotices(){const c=sectionTarget('noticesContent');if(!c)return;c.innerHTML='<div class="settings-card">'+esc(t('正在读取通知…'))+'</div>';try{const n=await window.notices()||{};const crashes=(n.crashes||[]).map(x=>`<tr><td>${esc(x.name)}</td><td>${fmtNum(x.size)} B</td><td>${esc(x.mod)}</td></tr>`).join('')||'<tr><td colspan="3" class="txt-muted">'+esc(t('没有异常报告。'))+'</td></tr>';c.innerHTML=`<div class="settings-card"><h2>${esc(t('启动与配置'))}</h2>${n.startup?`<p class="help txt-bad" >${esc(n.startup)}</p>`:'<p class="help">'+esc(t('没有未处理的启动恢复提示。'))+'</p>'}${n.config_error?`<p class="help txt-bad" >${esc(t('配置错误：'))}${esc(n.config_error)}</p>`:''}</div><div class="settings-card"><h2>${esc(t('异常报告'))}</h2><div class="table-wrap"><table class="usage-table"><thead><tr><th>${esc(t('文件'))}</th><th>${esc(t('大小'))}</th><th>${esc(t('时间'))}</th></tr></thead><tbody>${crashes}</tbody></table></div><div class="settings-actions mt10" ><button class="primary" data-onclick="exportDiagnosticsUI()">${esc(t('导出诊断包'))}</button><label class="check"><input id="diagDump" type="checkbox" checked>${esc(t('包含 minidump（可能含内存片段）'))}</label><button data-onclick="openKnown('crash')">${esc(t('打开报告目录'))}</button><button data-onclick="openKnown('logs')">${esc(t('打开日志'))}</button></div><p id="noticesMsg" class="settings-foot"></p></div>`;setMsgTo('noticesMsg','')}catch(e){c.innerHTML=stateBlock('error',t('通知读取失败'),e)}}async function exportDiagnosticsUI(){const dump=!!($('diagDump')&&$('diagDump').checked);setMsgTo('noticesMsg',t('正在导出诊断包…'));try{const p=await window.exportDiagnostics(dump);setMsgTo('noticesMsg',t('已导出：')+p+t('（已打开所在目录）'),'ok')}catch(e){setMsgTo('noticesMsg',t('导出失败：')+e,'bad')}}
function updateCardHTML(){
  const u=updateInfo||{},p=appSettings||{};
  const repo=String(p.update_repo||'').trim()||'MC5lan/WIN7Harness';
  const gh='https://github.com/'+repo;
  const mirror='https://github.tbap.top/'+gh;
  let primary='';
  if(u.staged&&u.install_dir_writable!==false){
    primary=u.confirmInstall
      ?'<button class="primary" data-onclick="installUpdateUI(true)">'+esc(t('确认安装并重启'))+'</button><button data-onclick="cancelUpdateInstall()">'+esc(t('取消'))+'</button>'
      :'<button class="primary" data-onclick="installUpdateUI()">'+esc(t('安装并重启'))+'</button>';
  }else if(u.newer&&u.install_dir_writable!==false){
    primary='<button class="primary update-cta" data-onclick="downloadUpdateUI()">'+esc(t('更新到 v{v}',{v:u.version||''}))+'</button>';
  }else{
    primary='<button data-onclick="checkUpdateUI()">'+esc(t('检查更新'))+'</button>';
  }
  let msg='';
  if(u.checking)msg=t('正在检查…');
  else if(u.downloading)msg=t('正在下载并校验更新包…');
  else if(u.installing)msg=t('正在退出并安装，程序会自动重启…');
  else if(u.error)msg='<span class="txt-bad">'+esc(u.error)+'</span>';
  else if(u.staged)msg=t('版本 {v} 已校验就绪，可以安装。',{v:u.version||t('本地包')});
  else if(u.newer)msg=t('检测到新版本：')+esc(u.version||'');
  else if(u.checked)msg=t('当前已是最新版本。');
  const help=u.install_dir_writable===false?t('当前程序目录不可写（通常是“所有用户”安装或只读介质），请使用新版安装包升级。'):t('更新包会校验 SHA256/签名或架构；纯内网可导入本地 .exe/.zip 更新包。安装会关闭当前程序并自动重启。');
  // 用应用真实图标（图标轨品牌图已由模板注入），取不到时退回精灵示意图标。
  const logoSrc=(document.querySelector('.brand-logo')||{}).src||'';
  return `<div class="settings-card update-card" id="updateCard"><div class="update-head"><span class="update-mark">${logoSrc?`<img src="${esc(logoSrc)}" alt="">`:ico('i-logo')}</span><div class="update-meta"><b>WIN7 Harness</b><small>${esc(t('版本'))} v${esc(p.version||'')}</small></div><div class="update-actions">${primary}</div></div>${msg?`<div class="update-status">${msg}</div>`:''}<div class="update-links"><button data-onclick="openExternal('${esc(gh)}')">${ico('i-globe','ico-sm')}GitHub</button><button data-onclick="openExternal('${esc(mirror)}/releases')">${ico('i-folder','ico-sm')}${esc(t('镜像站'))}</button><button data-onclick="openExternal('${esc(gh)}/blob/main/CHANGELOG.md')">${ico('i-edit','ico-sm')}${esc(t('更新日志'))}</button><button data-onclick="openExternal('${esc(gh)}/releases')">${ico('i-download','ico-sm')}${esc(t('近期更新'))}</button></div><div class="update-foot"><button data-onclick="importLocalUpdateUI()">${esc(t('导入本地更新包'))}</button><span class="help">${esc(help)}</span></div></div>`
}
// 外链一律交给系统默认浏览器；Go 侧只接受 http/https。
async function openExternal(url){try{await window.openExternalURL(String(url||''))}catch(e){showToast(t('打开链接失败：')+e,true)}}
// 主界面只应停留在本地页面：http(s) 链接统一交给系统浏览器，避免 WebView 导航离开 UI 或弹出新窗口。
document.addEventListener('click',e=>{
  const a=e.target&&e.target.closest?e.target.closest('a[href]'):null;
  if(!a)return;
  const href=a.getAttribute('href')||'';
  if(/^https?:\/\//i.test(href)){e.preventDefault();openExternal(href)}
},true);
window.open=function(url){if(url)openExternal(String(url));return null};
async function importLocalUpdateUI(){try{const r=await window.importLocalUpdate()||{};if(r.canceled)return;updateInfo=Object.assign({},updateInfo,{staged:true,version:r.file||t('本地包'),error:''});refreshUpdateCard();showToast(t('已导入更新包：')+(r.file||''))}catch(e){updateInfo=Object.assign({},updateInfo,{error:t('导入失败：')+e});refreshUpdateCard();showToast(t('导入失败：')+e,true)}}
function refreshUpdateCard(){const c=$('updateCard');if(c)c.outerHTML=updateCardHTML()}
async function checkUpdateUI(){updateInfo={checking:true};refreshUpdateCard();try{const r=await window.checkUpdate()||{};updateInfo=Object.assign({},r,{checked:true});refreshUpdateCard();if(r.newer)showToast(t('发现新版本 ')+(r.version||''))}catch(e){updateInfo={error:t('检查失败：')+e,checked:true};refreshUpdateCard()}}
async function downloadUpdateUI(){if(updateInfo)updateInfo.downloading=true;refreshUpdateCard();try{const r=await window.downloadUpdate()||{};updateInfo=Object.assign({},updateInfo,{downloading:false,staged:true,version:r.version||updateInfo.version});refreshUpdateCard();showToast(t('更新包已下载并通过校验'))}catch(e){updateInfo=Object.assign({},updateInfo,{downloading:false,error:t('下载失败：')+e});refreshUpdateCard()}}
function cancelUpdateInstall(){if(updateInfo)updateInfo.confirmInstall=false;refreshUpdateCard()}
async function installUpdateUI(confirmed){if(!updateInfo||!updateInfo.staged)return;if(!confirmed){updateInfo.confirmInstall=true;refreshUpdateCard();return}updateInfo.installing=true;refreshUpdateCard();try{await window.installUpdate()}catch(e){updateInfo=Object.assign({},updateInfo,{installing:false,error:t('安装失败：')+e});refreshUpdateCard()}}async function openKnown(kind){try{if(!await window.openKnownPath(kind))setMsgTo('noticesMsg',t('打开失败'),'bad')}catch(e){setMsgTo('noticesMsg',t('打开失败：')+e,'bad')}}
async function renderCompare(left,right){const c=sectionTarget('compareContent');if(!c)return;c.innerHTML='<div class="settings-card">'+esc(t('正在读取会话…'))+'</div>';try{const d=await window.compareSessions(left||'',right||'')||{};const opts=(d.sessions||[]).map(s=>`<option value="${esc(s.id)}" ${s.id===(left||d.active)?'selected':''}>${esc(s.title||t('新会话'))} · ${esc(s.updated)}</option>`).join('');const rightID=right||(d.right&&d.right.id)||'';const optsR=(d.sessions||[]).map(s=>`<option value="${esc(s.id)}" ${s.id===rightID?'selected':''}>${esc(s.title||t('新会话'))} · ${esc(s.updated)}</option>`).join('');const pane=(x,label)=>{if(!x)return `<div class="settings-card compare-col"><h2>${label}</h2><p class="help">${esc(t('没有选择会话。'))}</p></div>`;const msgs=(x.messages||[]).map(m=>`<div class="compare-msg"><b>${esc(m.role)}</b>${esc(m.text)}</div>`).join('')||'<p class="help">'+esc(t('空会话。'))+'</p>';return `<div class="settings-card compare-col"><h2>${esc(x.title||t('新会话'))} <small>${esc(label)}</small></h2>${msgs}</div>`};c.innerHTML=`<div class="settings-card"><div class="sgrid"><div class="sfield"><label>${esc(t('左侧会话'))}</label><select id="cmpLeft">${opts}</select></div><div class="sfield"><label>${esc(t('右侧会话'))}</label><select id="cmpRight">${optsR}</select></div></div><div class="settings-actions mt10" ><button class="primary" data-onclick="cmpLoad()">${esc(t('比较'))}</button></div></div><div class="compare-grid">${pane(d.left,t('左侧'))}${pane(d.right,t('右侧'))}</div>`}catch(e){c.innerHTML=stateBlock('error',t('会话读取失败'),e)}}
async function cmpLoad(){const l=$('cmpLeft')?$('cmpLeft').value:'';const r=$('cmpRight')?$('cmpRight').value:'';await renderCompare(l,r)}
function qrHTML(q){if(!q||!q.length)return '';return `<div class="qr">${q.map(row=>`<div class="qrrow">${row.map(on=>`<div class="qrcell ${on?'on':'off'}"></div>`).join('')}</div>`).join('')}</div>`}
async function renderRemote(){
  const c=sectionTarget('remoteContent');if(!c)return;
  c.innerHTML='<div class="settings-card">'+esc(t('正在读取远程指挥台…'))+'</div>';
  try{
    const r=await window.remoteState()||{};
    const p=appSettings||{};
    const btn=r.running?`<button data-onclick="remoteAction('remoteStop')">${esc(t('停止指挥台'))}</button>`:`<button class="primary" data-onclick="remoteAction('remoteStart')">${esc(t('启动指挥台'))}</button>`;
    const confirmHint=p.remote_approval?t('已开启手机同步审批：高危确认会同时推到手机，电脑端弹窗照常保留，两边谁先点谁生效。'):t('高危操作仍会回到电脑前的确认框；可在下方开启“把高危确认同步推到手机”。');
    const httpsHint=(r.running&&r.https)?t('（自签 HTTPS 首次打开会提示“不安全/证书不受信任”，选择继续访问即可）'):'';
    const localWarn=(r.running&&String(r.url||'').indexOf('127.0.0.1')>=0)?'<p class="help txt-bad">'+esc(t('当前只监听本机 127.0.0.1，手机扫码或打开链接会连不上；请把“访问范围”改为“局域网（手机可访问）”并保存。'))+'</p>':'';
    const info=r.running?`<div class="sgrid"><div class="sfield"><label>${esc(t('地址'))}</label><div class="aboutline">${esc(r.url)}</div></div><div class="sfield"><label>${esc(t('配对码'))}</label><div class="aboutline stat-code" >${esc(r.code)}</div></div><div class="sfield"><label>${esc(t('配对链接'))}</label><div class="aboutline">${esc(r.pair)}</div></div></div><p class="help">${esc(t('手机与电脑需在同一局域网：用手机浏览器打开上面的地址（或扫码），输入配对码即可连接；'))}${esc(confirmHint)}${esc(httpsHint)}</p>${localWarn}${qrHTML(r.qr)}`:`<p class="help">${esc(t('当前未启动。配置端口 {port}，监听范围：{scope}，协议：{proto}。启动后用手机扫码或打开配对链接即可连接；',{port:r.port,scope:r.lan?t('局域网'):t('仅本机'),proto:r.https?'HTTPS':'HTTP'}))}${esc(confirmHint)}</p>`;
    c.innerHTML=`<div class="settings-card"><h2>${esc(t('远程指挥台'))} <small>${esc(r.running?t('运行中'):t('已停止'))}</small></h2>${info}<div class="settings-actions mt12" >${btn}</div><p id="remoteMsg" class="settings-foot"></p></div><div class="settings-card" id="remoteSettingsCard"><h2>${esc(t('连接与监听'))}</h2>${setGroupHTML('',[
      setRowHTML(t('端口'),`<input id="s_remoteport" type="number" min="1" max="65535" value="${esc(p.remote_port)}">`),
      setRowHTML(t('访问范围'),`<select id="s_remotelan">${selOpts([['0',t('仅本机 127.0.0.1')],['1',t('局域网（手机可访问）')]],p.remote_lan?'1':'0')}</select>`),
      switchRowHTML(t('启用远程指挥台'),'s_remote',p.remote_enabled),
      switchRowHTML(t('使用自签 HTTPS'),'s_remotehttps',p.remote_https),
      switchRowHTML(t('把高危确认同步推到手机'),'s_remoteapproval',p.remote_approval)
    ],t('默认关闭；打开局域网监听前请确认 Wi-Fi 与防火墙环境。'))}<div class="settings-actions mt12"><button class="primary" data-onclick="saveRemoteSettings()">${esc(t('保存远程设置'))}</button><span id="remoteSettingsMsg" class="help"></span></div></div><div class="settings-card"><h2>${esc(t('安全边界'))}</h2><p class="help">${esc(t('远程端可查看状态与会话、发送指令、停止任务、管理定时计划与已配对设备；开启手机同步审批时，高危确认也可由已配对手机答复；不能直接改配置或调用工具。'))}</p></div>`;
    setMsgTo('remoteMsg','');
  }catch(e){c.innerHTML=stateBlock('error',t('远程状态读取失败'),e)}
}
async function saveRemoteSettings(){
  const p=appSettings||{};
  p.remote_enabled=gc('s_remote');
  p.remote_port=ni('s_remoteport',p.remote_port||8765);
  p.remote_lan=gv('s_remotelan','0')==='1';
  p.remote_https=gc('s_remotehttps');
  p.remote_approval=gc('s_remoteapproval');
  try{
    const st=await window.saveSettings(Object.assign({},p,{hooks:p.hooks||[]}));
    appSettings=await window.settings()||appSettings;
    applyState(st||{});
    await renderRemote();
    setMsgTo('remoteSettingsMsg',t('已保存并已应用'),'ok');
  }catch(e){setMsgTo('remoteSettingsMsg',t('保存失败：')+e,'bad')}
}
async function remoteAction(name){try{const r=await window[name]();setMsgTo('remoteMsg','');await renderRemote();if(r&&r.running)setMsgTo('remoteMsg',t('指挥台已启动，配对码：')+r.pair,'ok')}catch(e){setMsgTo('remoteMsg',t('操作失败：')+e,'bad')}}
async function renderBrowser(){
  const c=sectionTarget('browserContent');if(!c)return;
  c.innerHTML='<div class="settings-card">'+esc(t('正在读取浏览器自动化状态…'))+'</div>';
  try{
    const b=await window.browserStatus()||{};
    browserBaseline={enabled:!!b.enabled,ignore_cert_errors:!!b.ignore_cert_errors,mode:b.mode||'readonly'};
    const hosts=(b.allowed_hosts||[]).join('\n');
    const allowedLocalPaths=(b.allowed_local_paths||[]).join('\n');
    const stateText=b.login_open?t('内网登录窗口已打开'):(b.running?t('后台浏览器运行中'):t('未启动（按需拉起）'));
    const profText=b.profile_exists?t('已保存本机登录态'):t('尚无保存的登录态');
    c.innerHTML=`
      <div class="settings-card">
        <h2>${esc(t('运行状态'))} <span class="status-pill ${b.login_open?'is-accent':(b.running?'is-ok':'is-muted')}">${esc(stateText)}</span></h2>
        <div class="sgrid">
          <div class="sfield"><label>${esc(t('可用引擎'))}</label><div class="aboutline">${esc(b.engine_detected||t('未知'))}</div></div>
          <div class="sfield"><label>${esc(t('登录态目录'))}</label><div class="aboutline">${esc(profText)} · ${esc(b.profile_dir||'')}</div></div>
        </div>
        ${b.last_url?`<p class="help mt10">${esc(t('最近访问：'))}${esc(b.last_url)}</p>`:''}
        ${b.last_error?`<p class="help mt10">${esc(t('最近拦截/提示：'))}${esc(b.last_error)}</p>`:''}
        ${b.last_blocked_host?`<div class="settings-actions mt10"><button type="button" class="primary" data-onclick="browserAddHostUI('${esc(b.last_blocked_host)}')">${esc(t('将 {host} 加入白名单',{host:b.last_blocked_host}))}</button></div>`:''}
        <div class="sfield mt12">
          <label for="b_loginUrl">${esc(t('登录起始网址（可选，留空自动取首个白名单地址或打开引导页）'))}</label>
          <div class="srow">
            <input id="b_loginUrl" class="flex1" placeholder="http://oa.corp.local">
            <button type="button" class="primary" data-onclick="openBrowserLogin()">${esc(t('打开浏览器登录内网'))}</button>
            <button type="button" class="ghost" data-onclick="testBrowserConn()">${esc(t('测试连接'))}</button>
            <button type="button" class="ghost" data-onclick="stopBrowserProc()">${esc(t('关闭后台浏览器'))}</button>
            <button type="button" class="ghost" data-onclick="clearBrowserData()">${esc(t('清除登录态'))}</button>
          </div>
        </div>
      </div>
      <div class="settings-card">
        <h2>${esc(t('内网抓取与安全设置'))}</h2>
        <div class="sgrid">
          <div class="sfield">
            <label for="b_mode">${esc(t('操作模式'))}</label>
            <select id="b_mode">
              <option value="readonly" ${b.mode!=='interactive'?'selected':''}>${esc(t('只读抓取（推荐：允许筛选/翻页，拦截提交与删除）'))}</option>
              <option value="interactive" ${b.mode==='interactive'?'selected':''}>${esc(t('交互模式（写入/提交前弹窗确认；无人值守仍拒绝）'))}</option>
            </select>
          </div>
          <div class="sfield">
            <label for="b_engine">${esc(t('浏览器引擎'))}</label>
            <select id="b_engine">
              <option value="auto" ${b.engine==='auto'?'selected':''}>${esc(t('自动（优先随包 WebView2 109）'))}</option>
              <option value="webview2" ${b.engine==='webview2'?'selected':''}>${esc(t('随包 WebView2 109'))}</option>
              <option value="chromium109" ${b.engine==='chromium109'?'selected':''}>${esc(t('随包 Chromium 109（独立引擎，灰度）'))}</option>
              <option value="chrome" ${b.engine==='chrome'?'selected':''}>${esc(t('本机 Chrome（109）'))}</option>
              <option value="edge" ${b.engine==='edge'?'selected':''}>${esc(t('本机 Edge（109）'))}</option>
              <option value="cdp_url" ${b.engine==='cdp_url'?'selected':''}>${esc(t('连接已有本机 CDP 端口'))}</option>
            </select>
          </div>
        </div>
        <div class="sgrid mt12">
          <label class="check"><input id="b_enabled" type="checkbox" ${b.enabled?'checked':''}> ${esc(t('启用浏览器自动化（给模型开放 browser_* 工具）'))}</label>
          <label class="check"><input id="b_shot" type="checkbox" ${b.screenshot_default?'checked':''}> ${esc(t('默认附带页面截图（纯文本模型请保持关闭，省 Token）'))}</label>
          <label class="check"><input id="b_blockPost" type="checkbox" ${b.block_post_in_readonly?'checked':''}> ${esc(t('严格只读：额外拦截所有 HTTP POST（若内网查询/翻页依赖 POST 请勿勾选）'))}</label>
          <label class="check"><input id="b_ignoreCert" type="checkbox" ${b.ignore_cert_errors?'checked':''}> ${esc(t('允许白名单内网忽略 HTTPS 证书错误（自签/私有 CA）'))}</label>
        </div>
        <details class="settings-advanced">
          <summary>${esc(t('高级 · 空闲超时、自定义浏览器路径与本机 CDP 地址'))}</summary>
          <div class="sgrid">
            <div class="sfield">
              <label for="b_idle">${esc(t('空闲自动关闭（秒，60~3600）'))}</label>
              <input id="b_idle" type="number" min="60" max="3600" value="${esc(String(b.idle_timeout_sec||300))}">
            </div>
            <div class="sfield">
              <label for="b_exe">${esc(t('自定义 Chrome/Edge 路径（可选）'))}</label>
              <input id="b_exe" placeholder="${esc(t('留空自动检测'))}" value="${esc(b.executable_path||'')}">
            </div>
            <div class="sfield">
              <label for="b_cdp">${esc(t('本机 CDP 地址（仅引擎为“已有 CDP 端口”时使用）'))}</label>
              <input id="b_cdp" placeholder="http://127.0.0.1:9222" value="${esc(b.cdp_url||'')}">
            </div>
            <div class="sfield">
              <label for="b_artifacts_dir">${esc(t('失败产物目录（留空=本地数据目录下的 browser-artifacts）'))}</label>
              <input id="b_artifacts_dir" placeholder="${esc(t('留空使用默认目录'))}" value="${esc(b.artifacts_dir||'')}">
            </div>
            <div class="sfield">
              <label for="b_artifacts_days">${esc(t('失败产物保留天数（0=默认 3 天，负数=不自动清理）'))}</label>
              <input id="b_artifacts_days" type="number" value="${esc(String(b.artifacts_retention_days||3))}">
            </div>
          </div>
          <div class="sfield mt12">
            <label for="b_allowedLocalPaths">${esc(t('额外允许的本地文件目录（每行一个；默认始终允许浏览器下载目录）'))}</label>
            <textarea id="b_allowedLocalPaths" rows="3" placeholder="${esc(t('可填绝对路径或相对本地数据目录的路径；留空仅使用默认下载目录'))}">${esc(allowedLocalPaths)}</textarea>
          </div>
        </details>
        <div class="sfield mt12">
          <label for="b_hosts">${esc(t('内网域名 / 网段白名单（每行或逗号分隔；未配置时禁止访问任何网页）'))}</label>
          <textarea id="b_hosts" rows="4" placeholder="oa.corp.local&#10;*.dev.local&#10;10.20.*&#10;192.168.10.0/24">${esc(hosts)}</textarea>
        </div>
        <div class="settings-actions mt12">
          <span class="help">${esc(t('修改后自动保存；任务运行中会延后到任务结束。'))}</span>
        </div>
        <p id="browserAutoMsg" class="settings-foot"></p>
      </div>
      <div class="settings-card">
        <h2>${esc(t('试抓页面结构'))} <small>${esc(t('不消耗模型 Token，2 秒验证登录态、iframe 与表格识别'))}</small></h2>
        <div class="srow">
          <input id="b_previewUrl" class="flex1" placeholder="${esc(t('粘贴 OA 任务或 Bug 列表页网址，例如 http://oa.corp.local/tasks'))}" value="${esc(b.last_url||'')}">
          <button type="button" id="b_previewBtn" data-onclick="previewBrowserPage()">${esc(t('试抓页面结构'))}</button>
        </div>
        <div id="b_previewBox" class="browser-preview-box" hidden></div>
      </div>
      <div class="settings-card">
        <h2>${esc(t('4 步上手（内网日报 / 周报 / Bug 统计）'))}</h2>
        <p class="help">${esc(t('1. 在上方勾选「启用浏览器自动化」，把内网日报/Bug/代码检视域名加入白名单（修改后自动保存）。'))}<br>
        ${esc(t('2. 点击「打开浏览器登录内网」，在弹出窗口完成登录/SSO/验证码后直接关闭窗口即可持久保存登录态。'))}<br>
        ${esc(t('3. 回「对话」页直接说：例如“打开 http://oa.corp.local/daily 统计本周日报与 Bug，生成 weekly_report.md”。'))}<br>
        ${esc(t('4. 验证无误后，前往「自动化」创建定时任务（如'))} <code>weekly fri 17:30</code>${esc(t('），即可无人值守按周生成报告。'))}</p>
        <div class="settings-actions mt10"><button type="button" class="ghost" data-onclick="goBrowserAutomation()">${esc(t('前往「自动化」创建定时任务'))}</button></div>
      </div>`;
  }catch(e){
    c.innerHTML=stateBlock('error',t('浏览器状态读取失败'),e);
  }
}
function browserCfgPayload(){
  return {
    enabled:!!($('b_enabled')&&$('b_enabled').checked),
    screenshot_default:!!($('b_shot')&&$('b_shot').checked),
    mode:($('b_mode')&&$('b_mode').value)||'readonly',
    engine:($('b_engine')&&$('b_engine').value)||'auto',
    idle_timeout_sec:parseInt(($('b_idle')&&$('b_idle').value)||'300',10)||300,
    block_post_in_readonly:!!($('b_blockPost')&&$('b_blockPost').checked),
    ignore_cert_errors:!!($('b_ignoreCert')&&$('b_ignoreCert').checked),
    executable_path:(($('b_exe')&&$('b_exe').value)||'').trim(),
    cdp_url:(($('b_cdp')&&$('b_cdp').value)||'').trim(),
    artifacts_dir:(($('b_artifacts_dir')&&$('b_artifacts_dir').value)||'').trim(),
    artifacts_retention_days:parseInt(($('b_artifacts_days')&&$('b_artifacts_days').value)||'3',10)||3,
    allowed_hosts_text:(($('b_hosts')&&$('b_hosts').value)||''),
    allowed_local_paths_text:(($('b_allowedLocalPaths')&&$('b_allowedLocalPaths').value)||'')
  };
}
function setBrowserAutoMsg(text,cls){const el=$('browserAutoMsg');if(!el)return;el.textContent=text||'';el.className='settings-foot'+(cls?' '+cls:'')}
async function saveBrowserCfg(payloadArg){
  if(browserAutoTimer){clearTimeout(browserAutoTimer);browserAutoTimer=null}
  const pendingPayload=payloadArg||browserAutoPendingPayload;
  if(!payloadArg&&!pendingPayload&&!busy){
    const ae=document.activeElement;
    if(ae&&ae.id==='b_hosts'){browserAutoTimer=setTimeout(()=>{browserAutoTimer=null;saveBrowserCfg()},500);return false}
  }
  if(!pendingPayload&&!$('b_enabled')&&!$('b_hosts'))return true;
  if(browserAutoInFlight){browserAutoQueued=true;if(pendingPayload)browserAutoPendingPayload=pendingPayload;return false}
  if(busy){browserAutoPending=true;browserAutoPendingPayload=pendingPayload||browserCfgPayload();setBrowserAutoMsg(t('任务运行中，停止后自动保存'),'warn');return false}
  browserAutoInFlight=true;browserAutoPending=false;
  setBrowserAutoMsg(t('正在自动保存…'),'');
  const payload=pendingPayload||browserCfgPayload();
  const nextBaseline={enabled:payload.enabled,ignore_cert_errors:payload.ignore_cert_errors,mode:payload.mode};
  try{
    await queueSave(()=>window.browserSave(payload));
    browserBaseline=nextBaseline;browserAutoPendingPayload=null;
    setBrowserAutoMsg(t('已自动保存 ')+new Date().toLocaleTimeString(),'ok');
    return true;
  }catch(e){
    browserAutoPendingPayload=null;
    setBrowserAutoMsg(t('自动保存失败：')+e,'bad');
    return false;
  }finally{
    browserAutoInFlight=false;
    if(browserAutoQueued){browserAutoQueued=false;setTimeout(()=>saveBrowserCfg(),200)}
  }
}
async function openBrowserLogin(){
  const url=(($('b_loginUrl')&&$('b_loginUrl').value)||'').trim();
  try{
    await window.browserLogin(url);
    setMsg(t('已打开内网登录窗口；登录完成后关闭该窗口即可保存登录态'),'ok');
    await renderBrowser();
  }catch(e){setMsg(t('打开登录窗口失败：')+e,'bad')}
}
async function testBrowserConn(){
  setMsg(t('正在测试浏览器引擎与本机 CDP 连接…'),'');
  try{
    const msg=await window.browserTest();
    setMsg(msg||t('连接成功'),'ok');
    await renderBrowser();
  }catch(e){setMsg(t('连接测试失败：')+e,'bad')}
}
async function stopBrowserProc(){
  try{
    await window.browserStop();
    setMsg(t('已关闭后台自动化浏览器进程'),'ok');
    await renderBrowser();
  }catch(e){setMsg(t('关闭失败：')+e,'bad')}
}
async function clearBrowserData(){
  const ok=await openConfirmModal(t('清除内网登录态'),t('清除本机保存的内网浏览器登录态（Cookie / LocalStorage）？之后需要重新登录一次。'),t('清除'));
  if(!ok)return;
  try{
    await window.browserClearProfile();
    setMsg(t('已清除浏览器登录态'),'ok');
    await renderBrowser();
  }catch(e){setMsg(t('清除失败：')+e,'bad')}
}
async function previewBrowserPage(){
  const url=(($('b_previewUrl')&&$('b_previewUrl').value)||'').trim();
  const box=$('b_previewBox'), btn=$('b_previewBtn');
  if(!url){setMsg(t('请先填写要试抓的白名单内网网址'),'bad');return}
  if(btn)btn.disabled=true;
  if(box){box.hidden=false;box.innerHTML='<span class="help">'+esc(t('正在打开页面并提取结构…'))+'</span>';}
  try{
    const r=await window.browserPreview(url)||{};
    if(r.error){
      const addBtn=r.blocked_host?`<div class="settings-actions mt10"><button type="button" class="primary" data-onclick="browserAddHostUI('${esc(r.blocked_host)}')">${esc(t('将 {host} 加入白名单',{host:r.blocked_host}))}</button></div>`:'';
      if(box){box.hidden=false;box.innerHTML='<p class="help txt-bad">'+esc(t('试抓失败：'))+esc(r.error)+'</p>'+addBtn;}
      setMsg(t('试抓失败：')+r.error,'bad');
      return;
    }
    const badges=[
      `<span class="pbadge ${r.login_detected?'warn':'ok'}">${r.login_detected?esc(t('疑似登录页（{reason}）',{reason:r.login_reason||t('需重登')})):esc(t('登录态正常'))}</span>`,
      `<span class="pbadge">${esc(t('同源 iframe：'))}${r.frames_count||0}</span>`,
      `<span class="pbadge">${esc(t('表格：{t} 张（共 {r} 行）',{t:r.tables_count||0,r:r.total_rows||0}))}</span>`,
      `<span class="pbadge">${esc(t('可交互控件：'))}${r.elements_count||0}</span>`,
      `<span class="pbadge">${esc(t('耗时'))} ${r.duration_ms||0} ms</span>`
    ];
    if(r.pagination_hints&&r.pagination_hints.length){
      badges.push(`<span class="pbadge ok">${esc(t('翻页/筛选：'))}${esc(r.pagination_hints.join(' / '))}</span>`);
    }
    const bodyHTML=r.markdown_preview?'<div class="text mt10" id="b_previewMd"></div>':'<p class="help mt10">'+esc(t('未识别到结构化表格（可检查是否需要登录或页面是否为纯图片）。'))+'</p>';
    if(box){
      box.innerHTML=`<div class="preview-badges">${badges.join('')}</div><div class="help"><b>${esc(r.title||t('（无标题）'))}</b> · ${esc(r.url||'')}</div>${bodyHTML}`;
      if(r.markdown_preview&&$('b_previewMd'))formatMarkdownInto($('b_previewMd'),r.markdown_preview);
    }
    setMsg(t('试抓完成'),'ok');
  }catch(e){
    if(box){box.hidden=false;box.innerHTML='<p class="help">'+esc(t('试抓失败：'))+esc(e)+'</p>';}
    setMsg(t('试抓失败：')+e,'bad');
  }finally{if(btn)btn.disabled=false;}
}
async function browserAddHostUI(host){
  if(!host)return;
  try{
    await window.browserAddHost(host);
    showToast(t('已将 {host} 加入白名单',{host}));
    await renderBrowser();
  }catch(e){setMsg(t('加入白名单失败：')+e,'bad')}
}
function goBrowserAutomation(){setAutoSubTab('sched')}
const toolSections={};
function ensureToolSection(id){if(!toolSections[id]){toolSections[id]=document.createElement('div');toolSections[id].className='settings-content';toolSections[id].id=id;toolSections[id].dataset.section=id}return toolSections[id]}
// 静态 id 优先（同一分区可能同时存在于主页或 Sheet 里），否则按需创建。
function sectionTarget(id){return $(id)||ensureToolSection(id)}
let memoryData=null, memoryEditing=null;
function memoryRowHTML(scope,rows){
  if(!rows||!rows.length)return `<tr><td colspan="4" class="txt-muted">${esc(t('暂无{scope}记忆。',{scope:scope==='user'?t('用户级'):t('项目')}))}</td></tr>`;
  return rows.map(e=>{
    const id=esc(e.id||''), sc=scope==='user'?'user':'project';
    return `<tr><td>${esc(e.at||'—')}</td><td>[${esc(e.tag||'note')}]</td><td class="mem-text">${esc(e.text||'')}</td><td><div class="srow"><button type="button" data-onclick="memoryEdit('${sc}','${id}')">${esc(t('编辑'))}</button><button type="button" class="danger" data-onclick="memoryDeleteEntry('${sc}','${id}')">${esc(t('删除'))}</button></div></td></tr>`;
  }).join('');
}
function memoryPageHTML(){
  const user=(memoryData&&memoryData.user)||[], project=(memoryData&&memoryData.project)||[];
  let editing=memoryEditing, editEntry=null;
  if(editing){
    const list=editing.scope==='user'?user:project;
    editEntry=list.find(x=>x.id===editing.id)||null;
    if(!editEntry){memoryEditing=null;editing=null}
  }
  const scope=editing?editing.scope:'user';
  const tag=editing&&editEntry?(editEntry.tag||'note'):'note';
  const text=editing&&editEntry?(editEntry.text||''):'';
  const projectPath=(memoryData&&memoryData.project_file)||'';
  const userPath=(memoryData&&memoryData.user_file)||'';
  return `
    <div class="settings-card">
      <h2>${esc(t('长期记忆'))} <small>${esc(t('用户级 {a} 条 · 当前项目 {b} 条',{a:user.length,b:project.length}))}</small></h2>
      <p class="help">${esc(t('用户级记忆保存在本机数据目录，跨全部会话与工作区共享；项目记忆保存在当前工作区的'))} <code>.harness/memory.md</code>${esc(t('。模型通过'))} <code>memory_save(scope=user|project)</code> ${esc(t('写入、'))}<code>memory_search</code> ${esc(t('检索；记忆属于模型笔记，可能过时，冲突时以代码和命令结果为准。请勿记录密钥、口令或访问令牌。'))}</p>
      <div class="sgrid">
        <div class="sfield"><label>${esc(t('用户级记忆文件'))}</label><div class="aboutline">${esc(userPath||t('不可用'))}</div></div>
        <div class="sfield"><label>${esc(t('项目记忆文件'))}</label><div class="aboutline">${esc(projectPath||t('尚未设置工作区'))}</div></div>
      </div>
    </div>
    <div class="settings-card">
      <h2>${esc(t('自动沉淀与动态召回'))}</h2>
      <p class="help">${esc(t('动态召回已启用：每轮会根据当前问题从长期记忆中挑选相关条目追加到提示词尾部（最多 4 条，不额外调用模型）。'))}</p>
      <label class="check p0 mt10"><input id="memAutoSummary" type="checkbox" data-onchange="memoryAutoChanged(this.checked)" ${(memoryData&&memoryData.auto_summary)?'checked':''}> ${esc(t('每轮对话结束后静默 15 秒，自动调用模型沉淀长期记忆（默认关闭）'))}</label>
      <p class="help mt10">${esc(t('开启后会额外调用模型并消耗 token（若开启“轻任务模型路由”会优先使用快速模型）；重复内容自动跳过，过时/冲突条目通过模型返回的 replace_id 更新；仍可能误记，请定期在下方核对。'))}</p>
    </div>
    <div class="settings-card">
      <h2>${esc(editing?t('编辑记忆'):t('添加记忆'))} <small>${esc(t('单条 ≤ 400 字'))}</small></h2>
      <div class="sgrid">
        <div class="sfield"><label for="memScope">${esc(t('作用域'))}</label><select id="memScope" ${editing?'disabled':''}>${selOpts([['user',t('用户级（跨会话/跨工作区共享）')],['project',t('项目级（仅当前工作区）')]],scope)}</select></div>
        <div class="sfield"><label for="memTag">${esc(t('标签'))}</label><input id="memTag" maxlength="24" placeholder="pref / build / env" value="${esc(tag)}"></div>
      </div>
      <div class="sfield mt10"><label for="memText">${esc(t('记忆内容'))}</label><textarea id="memText" rows="3" maxlength="400" placeholder="${esc(t('一条可独立理解的事实或偏好，例如：回答先给结论，代码示例优先用中文注释'))}">${esc(text)}</textarea></div>
      <div class="settings-actions mt10">
        <button type="button" class="primary" data-onclick="memorySubmit()">${esc(editing?t('保存修改'):t('添加记忆'))}</button>
        ${editing?'<button type="button" data-onclick="memoryCancelEdit()">'+esc(t('取消编辑'))+'</button>':''}
        <span class="help" id="memFormMsg"></span>
      </div>
    </div>
    <div class="settings-card">
      <h2>${esc(t('用户级记忆'))} <small>${esc(t('{n} 条 · 跨工作区共享',{n:user.length}))}</small></h2>
      <div class="table-wrap"><table class="usage-table"><thead><tr><th>${esc(t('日期'))}</th><th>${esc(t('标签'))}</th><th>${esc(t('内容'))}</th><th>${esc(t('操作'))}</th></tr></thead><tbody>${memoryRowHTML('user',user)}</tbody></table></div>
      <div class="settings-actions mt10">
        <button type="button" data-onclick="renderMemory()">${esc(t('刷新'))}</button>
        <button type="button" class="danger" data-onclick="memoryClearScope('user')" ${user.length?'':'disabled'}>${esc(t('清空用户级记忆'))}</button>
      </div>
    </div>
    <div class="settings-card">
      <h2>${esc(t('项目记忆'))} <small>${esc(t('{n} 条 · 当前工作区',{n:project.length}))}</small></h2>
      ${projectPath?'':'<p class="help">'+esc(t('尚未设置工作区，项目记忆暂不可用。'))+'</p>'}
      <div class="table-wrap"><table class="usage-table"><thead><tr><th>${esc(t('日期'))}</th><th>${esc(t('标签'))}</th><th>${esc(t('内容'))}</th><th>${esc(t('操作'))}</th></tr></thead><tbody>${memoryRowHTML('project',project)}</tbody></table></div>
      <div class="settings-actions mt10">
        <button type="button" class="danger" data-onclick="memoryClearScope('project')" ${(project.length&&projectPath)?'':'disabled'}>${esc(t('清空项目记忆'))}</button>
      </div>
    </div>`;
}
function renderMemoryContent(){
  const c=sectionTarget('memoryContent');if(!c)return;
  if(!memoryData){c.innerHTML='<div class="settings-card">'+esc(t('正在读取长期记忆…'))+'</div>';return}
  c.innerHTML=memoryPageHTML();
}
async function renderMemory(){
  const c=sectionTarget('memoryContent');if(!c)return;
  memoryEditing=null;
  c.innerHTML='<div class="settings-card">'+esc(t('正在读取长期记忆…'))+'</div>';
  try{
    memoryData=await window.memoryList()||{};
    renderMemoryContent();
  }catch(e){
    c.innerHTML=stateBlock('error',t('长期记忆读取失败'),e);
  }
}
function memoryEdit(scope,id){
  if(!memoryData)return;
  const list=(scope==='user'?memoryData.user:memoryData.project)||[];
  const entry=list.find(x=>x.id===id);if(!entry)return;
  memoryEditing={scope:scope==='user'?'user':'project',id:id};
  renderMemoryContent();
  const el=$('memText');
  if(el){try{el.focus();el.setSelectionRange(el.value.length,el.value.length)}catch(_){}}
}
function memoryCancelEdit(){memoryEditing=null;renderMemoryContent()}
async function memorySubmit(){
  const editing=memoryEditing;
  const scope=editing?editing.scope:gv('memScope','user');
  const tag=gv('memTag','').trim()||'note';
  const text=gv('memText','').trim();
  if(!text){if($('memFormMsg'))$('memFormMsg').textContent=t('请输入记忆内容');setMsg(t('请输入记忆内容'),'bad');return}
  try{
    const next=editing?await window.memoryUpdate(scope,editing.id,tag,text):await window.memoryAdd(scope,tag,text);
    memoryData=next||memoryData;
    memoryEditing=null;
    renderMemoryContent();
    setMsg(editing?t('记忆已更新'):t('记忆已添加'),'ok');
  }catch(e){
    const msg=$('memFormMsg');if(msg)msg.textContent=String(e||t('保存失败'));
    setMsg(t('保存失败：')+e,'bad');
  }
}
async function memoryDeleteEntry(scope,id){
  const label=scope==='user'?t('用户级'):t('项目级');
  const ok=await openConfirmModal(t('删除记忆'),t('确定删除这条{label}记忆吗？',{label}),t('删除'));
  if(!ok)return;
  try{
    const next=await window.memoryDelete(scope,id);
    memoryData=next||memoryData;
    if(memoryEditing&&memoryEditing.id===id&&memoryEditing.scope===scope)memoryEditing=null;
    renderMemoryContent();
    setMsg(t('已删除记忆'),'ok');
  }catch(e){setMsg(t('删除失败：')+e,'bad')}
}
async function memoryClearScope(scope){
  const label=scope==='user'?t('用户级'):t('当前项目');
  const ok=await openConfirmModal(t('清空记忆'),t('确定清空全部{label}记忆吗？该操作不可撤销。',{label}),t('清空'));
  if(!ok)return;
  try{
    const next=await window.memoryClear(scope);
    memoryData=next||memoryData;
    memoryEditing=null;
    renderMemoryContent();
    setMsg(t('已清空{label}记忆',{label}),'ok');
  }catch(e){setMsg(t('清空失败：')+e,'bad')}
}
async function memoryAutoChanged(checked){
  try{
    const next=await window.memorySetConfig(!!checked);
    memoryData=next||memoryData;
    if(memoryData)memoryData.auto_summary=!!checked;
    renderMemoryContent();
    setMsg(checked?t('已开启自动沉淀记忆（每轮结束静默后额外调用模型）'):t('已关闭自动沉淀记忆'),'ok');
  }catch(e){
    renderMemoryContent();
    setMsg(t('保存自动沉淀设置失败：')+e,'bad');
  }
}
function updateSettingsActions(tool){
  const open=$('settingsOpen');
  if(open){const can=settingsTab==='workspace'||settingsTab==='extensions';open.hidden=!can;if(can){open.textContent=settingsTab==='extensions'?t('打开配置'):t('打开目录');open.onclick=()=>openKnown(settingsTab==='extensions'?'config':'workdir')}}
  const title=tool?tool.title:(SETTINGS_TITLES[settingsTab]||'设置');
  if($('settingsTitle'))$('settingsTitle').textContent=t(title);
  const sub=$('settingsSub');
  if(sub)sub.textContent=t(tool?(tool.sub||'读取当前状态；此分区无需保存'):(SETTINGS_SUBS[settingsTab]||'模型、上下文、界面、安全、网络与工具'));
  document.querySelectorAll('.snavitem').forEach(b=>b.classList.toggle('active',b.dataset.tab===settingsTab))
}
function renderSettings(){const c=$('settingsContent');if(!c)return;const tool=TOOL_SETTINGS[settingsTab];updateSettingsActions(tool);updateDirtyUI();setMsg('');const editable=!tool||!!tool.save;if(settingsAutoError)setAutoSaveStatus('error',t('自动保存失败：')+settingsAutoError);else if(!settingsDirty)setAutoSaveStatus('idle',editable?t('修改后自动保存'):'');if(tool){c.replaceChildren(ensureToolSection(tool.content),...((tool.extra||[]).map(ensureToolSection)));tool.render();return}if(!appSettings||!appSettings.providers){c.innerHTML='<div class="settings-card">'+esc(t('设置加载失败。'))+'</div>';return}switch(settingsTab){case 'prefs':c.innerHTML=settingsPrefsHTML();populateSettingsModels();break;case 'look':c.innerHTML=settingsLookHTML();syncThemeCards();syncCustomPreview();break;default:c.innerHTML=settingsModelHTML();populateSettingsModels()}}async function refreshSettingsSection(){
  await flushSettingsAutoSave(true);
  try{appSettings=await window.settings()||appSettings;resetSettingsBaseline()}catch(e){}
  clearSettingsDirty();
  renderSettings();
}
function providerModelGroups(){
  return (appSettings&&appSettings.providers||[]).map(p=>{
    const models=[];
    for(const m of [...(p.models||[]),p.model])if(m&&!models.includes(m))models.push(m);
    return {id:p.id,name:p.name,models};
  });
}
function collectProviderModels(){const providers=appSettings.providers||[];const pid=($('s_provider')&&$('s_provider').value)||appSettings.provider_id;const active=providers.find(p=>p.id===pid)||providers[0];const list=[];for(const m of [...(active&&active.models||[]),appState.model,active&&active.model]){if(m&&!list.includes(m))list.push(m)}return list}
function runtimeModelValue(){return appState.model||(appSettings&&appSettings.model)||''}
function runtimeEffortValue(){return appState.reasoning_effort||(appSettings&&appSettings.reasoning_effort)||'auto'}
const EFFORT_LABELS={auto:'自动',low:'低',medium:'中',high:'高'};
function populateRuntime(){
  const chip=$('runtimeChip');if(!chip)return;
  const model=runtimeModelValue();
  const eff=runtimeEffortValue();
  const short=model?(model.indexOf('/')>=0?model.slice(model.lastIndexOf('/')+1):model):t('未配置模型');
  const lab=$('runtimeChipLabel');
  if(lab)lab.textContent=short+' · '+t(EFFORT_LABELS[eff]||'自动');
  chip.title=model?(t('当前模型：')+model+((((appSettings||{}).providers||[]).find(x=>x.id===(appSettings||{}).provider_id)||{}).name?' · '+t('端点：')+((appSettings||{}).providers||[]).find(x=>x.id===(appSettings||{}).provider_id).name:'')+' · '+t('点击切换模型与思考强度')):t('未配置模型 · 点击查看');
  if(runtimeMenuOpen)renderRuntimeMenu();
}
function toggleRuntimeMenu(){
  const m=$('runtimeMenu');if(!m)return;
  if(!m.hidden){closeRuntimeMenu();return}
  closeComposerPopups('runtime');
  runtimeMenuOpen=true;m.hidden=false;
  const f=$('runtimeModelFilter');if(f)f.value='';
  renderRuntimeMenu();
  const chip=$('runtimeChip');if(chip)chip.classList.add('open');
  if(f)setTimeout(()=>{try{f.focus()}catch(e){}},0);
}
function closeRuntimeMenu(){
  const m=$('runtimeMenu');if(m)m.hidden=true;
  runtimeMenuOpen=false;
  const chip=$('runtimeChip');if(chip)chip.classList.remove('open');
}
function renderRuntimeMenu(){
  const box=$('runtimeModelList');if(!box)return;
  const q=((($('runtimeModelFilter')||{}).value)||'').toLowerCase().trim();
  const groups=providerModelGroups().map(g=>({id:g.id,name:g.name,models:q?g.models.filter(m=>m.toLowerCase().includes(q)):g.models})).filter(g=>g.models.length);
  const total=providerModelGroups().reduce((n,g)=>n+g.models.length,0);
  const cur=runtimeModelValue(),curProv=(appSettings&&appSettings.provider_id)||'';
  box.innerHTML=groups.length?groups.map(g=>`<div class="runtimemenu-group"><div class="runtimemenu-grouphead">${esc(g.name)}${g.id===curProv?' · '+esc(t('当前端点')):''}</div>${g.models.map(m=>`<button type="button" class="runtimemenu-item${m===cur&&g.id===curProv?' current':''}" data-provider="${esc(g.id)}" data-model="${esc(m)}" data-onclick="runtimeModelPick()"><span class="rmname">${esc(m)}</span>${m===cur&&g.id===curProv?ico('i-check','ico-sm'):''}</button>`).join('')}</div>`).join(''):'<div class="runtimemenu-empty">'+esc(total?t('没有匹配的模型'):t('尚未获取模型，点上方刷新按钮拉取'))+'</div>';
  const eff=runtimeEffortValue();
  document.querySelectorAll('#runtimeEffortSeg button').forEach(b=>b.classList.toggle('active',b.dataset.effort===eff));
}
function runtimeModelPick(){return applyRuntime(this.dataset.provider||'',this.dataset.model||'',runtimeEffortValue())}
function runtimeEffortPick(){return applyRuntime((appSettings&&appSettings.provider_id)||'',runtimeModelValue(),this.dataset.effort||'auto')}
async function applyRuntime(provider,model,effort){
  if(busy){showToast(t('正在生成，先停止当前任务'),true);return false}
  // 先让设置页的自动保存落盘，避免稍后保存表单时把运行时刚切换的模型/思考强度覆盖回旧值。
  if(settingsAutoPromise){try{await settingsAutoPromise}catch(e){}}
  if(settingsDirty){try{await flushSettingsAutoSave(true)}catch(e){}}
  closeRuntimeMenu();
  effort=effort||'auto';
  try{
    const st=await window.updateRuntime(provider||'',model,effort);
    applyState(st);
    const eff=(st&&st.reasoning_effort)||effort;
    const mdl=(st&&st.model)||model;
    if(appSettings){
      appSettings.model=mdl;
      appSettings.reasoning_effort=eff;
      if(provider){appSettings.provider_id=provider;const act=(appSettings.providers||[]).find(x=>x.id===provider);if(act)act.model=appSettings.model}
      const sp=$('s_provider');if(sp&&provider)sp.value=provider;
      const sm=$('s_model');if(sm)sm.value=mdl;
      const se=$('s_effort');if(se)se.value=eff;
      if(settingsBaseline){settingsBaseline.model=mdl;settingsBaseline.reasoning_effort=eff;if(provider)settingsBaseline.provider_id=provider}
      syncSettingsDirty();
    }
    setStatus('');refreshIdleTelemetry();return true;
  }catch(e){
    setStatus(t('切换失败：')+e);showToast(t('切换失败：')+e,true);return false;
  }
}
function renderSettingsModelOptions(){const sel=$('s_modelList');if(!sel)return;const q=(($('s_modelFilter')||{}).value||'').toLowerCase().trim();const all=collectProviderModels();const models=q?all.filter(m=>m.toLowerCase().includes(q)):all;const current=$('s_model')&&$('s_model').value.trim();sel.innerHTML=models.length?('<option value="">'+esc(t('选择模型…'))+'</option>'+models.map(m=>`<option value="${esc(m)}">${esc(m)}</option>`).join('')):'<option value="">'+esc(t('（没有匹配的模型）'))+'</option>';sel.value=models.includes(current)?current:'';sel.disabled=!models.length;const cat=$('s_modelCatalog');if(cat){cat.textContent=all.length?t('已获取 {n} 个模型{m}；从下拉选择或直接手输 ID。',{n:all.length,m:q?t('，匹配 {n} 个',{n:models.length}):''}):t('尚未获取模型；点“拉取模型”从 /models 获取，或手动填写模型 ID。')}}
function fmtCtxTokens(n){if(!n||n<=0)return'128K';if(n===1000000||n===1048576)return'1M';if(n>1000000)return (Math.round(n/100000)/10)+'M';if(n>=1024&&n%1024===0)return (n/1024)+'K';if(n>=1000&&n%1000===0)return (n/1000)+'K';if(n>=1000)return Math.round(n/1024)+'K';return String(n)}
function inferModelCaps(baseURL,model,capsMap){
  const m=String(model||'').trim(),lm=m.toLowerCase(),lb=String(baseURL||'').toLowerCase().trim();
  let ctx=0,maxOut=0,rawMaxOut=0,source='';
  if(capsMap&&m){
    let meta=capsMap[m];
    if(!meta){for(const k of Object.keys(capsMap)){if(k.toLowerCase()===lm){meta=capsMap[k];break}}}
    if(meta){ctx=meta.context_window||0;maxOut=meta.max_output||0;rawMaxOut=maxOut;if(ctx>0||maxOut>0)source=meta.source||'端点 /models 元数据'}
  }
  let sCtx=0,sOut=0,sSrc='';
  if(lm){
    const tail=lm.includes('/')?lm.slice(lm.indexOf('/')+1):lm;
    if(lm.includes('gemini')){sCtx=1000000;sOut=8192;sSrc='Gemini 系列常见 1M'}
    else if(lm.includes('claude')){sCtx=200000;sOut=8192;sSrc='Claude 系列常见 200k'}
    else if(lm.includes('kimi')||lm.includes('moonshot')){sCtx=256000;sOut=8192;sSrc='Kimi/Moonshot 常见 256k'}
    else if(lm.includes('qwen')||lm.includes('qwq')){sCtx=131072;sOut=8192;sSrc='Qwen 系列常见 128k'}
    else if(lm.includes('deepseek')){sCtx=128000;sOut=8192;sSrc='DeepSeek 系列常见 128k'}
    else if(lm.includes('glm')){sCtx=128000;sOut=8192;sSrc='GLM 系列常见 128k'}
    else if(lm.includes('minimax')){sCtx=1000000;sOut=8192;sSrc='MiniMax 系列常见 1M'}
    else if(lm.includes('gpt-4.1')||lm.includes('gpt-5')){sCtx=1000000;sOut=16384;sSrc='GPT-4.1/5 系列常见 1M'}
    else if(lm.includes('gpt-4o')||lm.includes('gpt-4')){sCtx=128000;sOut=8192;sSrc='GPT-4 系列常见 128k'}
    else if(/^(o1|o3|o4)($|-)/.test(tail)){sCtx=200000;sOut=16384;sSrc='OpenAI o 系列常见 200k'}
    else if(lb.includes('11434')||lb.includes('1234')||lm.includes('ollama')){sCtx=32768;sOut=4096;sSrc='本地模型保守按 32k'}
  }
  if(ctx<=0&&sCtx>0){ctx=sCtx;if(!source)source=sSrc}
  if(maxOut<=0&&sOut>0)maxOut=sOut;
  if(ctx<=0){ctx=128000;if(!source)source='默认兜底 128k'}
  if(maxOut<=0)maxOut=ctx<64000?4096:8192;
  const autoMaxCap=32768;
  const capOut=Math.min(autoMaxCap,Math.max(512,Math.floor(ctx/3)));
  if(maxOut>capOut)maxOut=capOut;
  return {context_window:ctx,max_output:maxOut,raw_max_output:rawMaxOut,capped:rawMaxOut>maxOut,source}
}
function updateModelAutoHints(){
  const pid=$('s_provider')?$('s_provider').value:(appSettings.provider_id||'');
  const prov=(appSettings.providers||[]).find(x=>x.id===pid);
  const base=$('s_base')?$('s_base').value:(prov?prov.base_url:'');
  // “模式与偏好”页没有模型输入框，回退到当前配置的模型而不是提供方的默认模型。
  const model=$('s_model')?$('s_model').value:(appSettings.model||(prov?prov.model:''));
  const caps=inferModelCaps(base,model,prov&&prov.model_caps);
  const ctxSel=ni('s_ctx',appSettings.context_window||0);
  const effCtx=ctxSel>0?ctxSel:caps.context_window;
  const maxSel=ni('s_maxtok',appSettings.max_tokens||0);
  const effMax=maxSel>0?Math.min(maxSel,Math.max(512,Math.floor(effCtx/3))):caps.max_output;
  const tpSel=gv('s_toolprofile',appSettings.tool_profile||'auto');
  const ctxOpt=$('s_ctx')&&$('s_ctx').querySelector('option[value="0"]');
  if(ctxOpt){ctxOpt.textContent=t('自动（当前：{v}）',{v:fmtCtxTokens(caps.context_window)})}
  const maxOpt=$('s_maxtok')&&$('s_maxtok').querySelector('option[value="0"]');
  if(maxOpt){maxOpt.textContent=t('自动（当前：{v}）',{v:fmtNum(caps.max_output)})+(caps.capped?t(' · 软顶保护'):'')+''}
  const tpOpt=$('s_toolprofile')&&$('s_toolprofile').querySelector('option[value="auto"]');
  if(tpOpt){tpOpt.textContent=t('auto（当前：{v}）',{v:effCtx<64000?t('core 精简'):t('full 全部')})}
  const ch=$('s_ctxHint');
  if(ch){ch.textContent=ctxSel===0?t('当前按模型自动选用：{v}（随模型自动适配）。',{v:fmtCtxTokens(caps.context_window)}):t('当前已手动固定为 {v}；选「自动」可随模型变化。',{v:fmtCtxTokens(ctxSel)})}
  const mh=$('s_maxtokHint');
  if(mh){
    if(maxSel===0){
      mh.textContent=caps.capped
        ?t('当前按模型自动选用：{v} token（已按自动软顶保护；端点声明 {raw}，如需更长可手动选择）。',{v:fmtNum(caps.max_output),raw:fmtNum(caps.raw_max_output)})
        :t('当前按模型自动选用：{v} token。',{v:fmtNum(caps.max_output)});
    }else{
      mh.textContent=t('当前已手动固定为 {v} token（受窗口/3 上限保护为 {max}）；选「自动」可按模型采用 {auto}。',{v:fmtNum(maxSel),max:fmtNum(effMax),auto:fmtNum(caps.max_output)});
    }
  }
  const th=$('s_toolprofileHint');
  if(th){
    if(tpSel==='auto'){th.textContent=t('当前记忆窗口 {v}，auto 将使用 {p}。',{v:fmtCtxTokens(effCtx),p:effCtx<64000?t('core（精简工具集）'):t('full（全部工具）')})}
    else{th.textContent=t('固定使用 {v} 工具集（只读计划模式下强制只读）。',{v:tpSel})}
  }
}
function modelInputChanged(){markSettingsDirty();updateModelAutoHints()}
function populateSettingsModels(){renderSettingsModelOptions();updateModelAutoHints()}
function filterModelsUI(){renderSettingsModelOptions()}
function settingsModelSelected(){const sel=$('s_modelList'),input=$('s_model');if(sel&&input&&sel.value){input.value=sel.value;updateModelAutoHints();markSettingsDirty();scheduleSettingsAutoSave(250)}}
function openConfirmModal(title,text,okLabel){
  return new Promise(resolve=>{
    confirmResolve=resolve;
    if($('confirmTitle'))$('confirmTitle').textContent=title||t('确认操作');
    if($('confirmText'))$('confirmText').textContent=text||'';
    if($('confirmOkBtn'))$('confirmOkBtn').textContent=okLabel||t('确认');
    const m=$('confirmModal');if(m)m.classList.add('on');
    focusModal('confirmModal','.actions-right button:not(.danger)');
  });
}
function closeConfirmModal(ok){
  const m=$('confirmModal');if(m)m.classList.remove('on');
  releaseModalFocus();
  const fn=confirmResolve;confirmResolve=null;
  if(fn)fn(!!ok);
}
const PROVIDER_PRESETS={
  ollama:{name:'Ollama 本地',base:'http://127.0.0.1:11434/v1',protocol:'chat'},
  lmstudio:{name:'LM Studio',base:'http://127.0.0.1:1234/v1',protocol:'chat'},
  vllm:{name:'vLLM',base:'http://127.0.0.1:8000/v1',protocol:'chat'},
  opencodego:{name:'OpenCode Go',base:'https://opencode.ai/zen/go/v1',protocol:'chat'},
  anthropic:{name:'Anthropic Claude',base:'https://api.anthropic.com',protocol:'anthropic'},
  gemini:{name:'Google Gemini',base:'https://generativelanguage.googleapis.com',protocol:'gemini'}
};
function applyProviderPreset(){
  const k=($('provPreset')||{}).value||'';
  const p=PROVIDER_PRESETS[k];if(!p)return;
  if($('provNameInput'))$('provNameInput').value=p.name;
  if($('provBaseInput'))$('provBaseInput').value=p.base;
  if($('provProtocolInput'))$('provProtocolInput').value=p.protocol||'chat';
}
function openProviderModal(){
  ['provNameInput','provBaseInput','provKeyInput','provModelInput'].forEach(id=>{if($(id))$(id).value=''});
  if($('provPreset'))$('provPreset').value='';
  if($('provProtocolInput'))$('provProtocolInput').value='chat';
  if($('provNoAuthCheck'))$('provNoAuthCheck').checked=false;
  if($('provError'))$('provError').textContent='';
  const m=$('providerModal');if(m)m.classList.add('on');
  focusModal('providerModal','#provNameInput');
}
function closeProviderModal(){
  const m=$('providerModal');if(m)m.classList.remove('on');
  releaseModalFocus();
}
async function submitProviderModal(){
  const name=gv('provNameInput','').trim(), base=gv('provBaseInput','').trim(), noAuth=gc('provNoAuthCheck'), protocol=gv('provProtocolInput','chat')||'chat';
  const key=noAuth?'':gv('provKeyInput','').trim(), model=gv('provModelInput','').trim();
  const err=$('provError');
  if(!name){if(err)err.textContent=t('请填写提供方名称');return}
  try{
    const next=await queueSave(()=>window.addProvider(name,base,noAuth,key,model,protocol));
    closeProviderModal();
    appSettings=next||appSettings;
    clearSettingsDirty();
    renderSettings();populateRuntime();
    setMsg(t('已新增并切换到端点：')+name,'ok');
  }catch(e){if(err)err.textContent=String(e||t('新增失败'))}
}
// 探测在后台协程跑，结果经消息循环回调；绑定本身立即返回，UI 不会被 25s HTTP 卡住。
let probeSeq=0, probeCallbacks={};
window.probeEndpointResult=function(r){
  if(!r)return;
  const cb=probeCallbacks[r.token];if(!cb)return;
  delete probeCallbacks[r.token];cb(r.result||{},r.error||'');
};
function probeAsync(form,cb){
  const token=++probeSeq;probeCallbacks[token]=cb;
  window.probeEndpointAsync(form,token).catch(e=>{const f=probeCallbacks[token];delete probeCallbacks[token];if(f)f({},String(e))});
  return token;
}
function endpointForm(modelsOnly){return {
  provider_id:gv('s_provider',appSettings&&appSettings.provider_id||''),
  base_url:gv('s_base',''),
  protocol:gv('s_protocol','chat'),
  api_key:gv('s_key',''),
  no_auth:gc('s_noauth'),
  model:gv('s_model',''),
  models_only:!!modelsOnly
}}
function applyProbeModels(r){
  const list=(r&&r.models)||[];
  if(list.length){
    const pid=gv('s_provider',appSettings&&appSettings.provider_id||'');
    const p=(appSettings.providers||[]).find(x=>x.id===pid);
    if(p){p.models=list;if(r.model_caps)p.model_caps=r.model_caps}
    populateRuntime();populateSettingsModels();
  }
  return list.length;
}
async function runEndpointDoctor(){
  if(!gv('s_model','').trim()){setMsg(t('先在「模型 ID」里选择或填写一个模型，再测试连接'),'bad');showToast(t('先选择或填写模型 ID'),true);return}
  const btn=$('s_doctorBtn');
  if(btn)btn.disabled=true;
  setDoctorOut('loading','',t('正在测试连接并探测 /models、基础对话与工具调用…'));
  probeAsync(endpointForm(false),(r,err)=>{
    if(btn)btn.disabled=false;
    if(err){setDoctorOut('bad','',t('测试失败：')+err);setMsg(t('测试失败：')+err,'bad');return}
    setDoctorOut(r.ok?'ok':'bad',r.text||'',r.ok?t('端点连接正常'):t('端点探测未完全通过'));
    applyProbeModels(r);
    setMsg(r.ok?t('端点连接正常'):t('端点探测未完全通过，请展开下方诊断结果'),r.ok?'ok':'bad');
  });
}
// 端点诊断输出：外面只留一行简述（状态 + 说明 + 时间），完整输出收进可展开的 details。
function setDoctorOut(kind,text,label){
  const out=$('s_doctorOut');if(!out)return;
  out.hidden=false;
  if(kind==='loading'){out.innerHTML=`<div class="diag-loading">${esc(label||t('正在测试连接…'))}</div>`;return}
  const ok=kind==='ok';
  out.innerHTML=`<details class="diag-details"><summary><span class="status-pill ${ok?'is-ok':'is-bad'}">${esc(ok?t('连接正常'):t('需要检查'))}</span><span class="diag-summary">${esc(label||t('端点诊断'))}</span><span class="diag-time">${new Date().toLocaleTimeString()}</span></summary>${text?`<pre class="diag-pre">${esc(text)}</pre>`:''}</details>`;
}
async function refreshModelsUI(){
  if(busy)return;
  const finish=(r,err)=>{
    if(err){const cat=$('s_modelCatalog');if(cat)cat.textContent=t('拉取模型失败：')+err;showToast(t('拉取模型失败：')+err);return}
    const n=applyProbeModels(r);markSettingsDirty();if(settingsDirty)scheduleSettingsAutoSave(250);
    showToast(n?t('已获取 {n} 个模型',{n}):t('端点未返回模型；请检查 Base URL / Key，或手动填写模型 ID'));
  };
  if(currentView==='settings'&&settingsTab==='model'&&$('s_base')){
    probeAsync(endpointForm(true),finish);
  }else{
    try{finish(await window.fetchModels()||{})}catch(e){finish({},String(e))}
  }
}
function addHook(){captureSettings();const ev=gv('hook_event','post_tool'),m=gv('hook_match','*').trim()||'*',cmd=gv('hook_cmd','').trim();if(!cmd){setMsg(t('钩子命令不能为空'),'bad');return}appSettings.hooks=appSettings.hooks||[];appSettings.hooks.push({event:ev,match:m,command:cmd,timeout:30});renderSettings();markSettingsDirty();scheduleSettingsAutoSave(0);setMsg(t('已添加钩子，将自动保存'),'ok')}
function removeHook(i){captureSettings();if(!appSettings.hooks)return;appSettings.hooks.splice(i,1);markSettingsDirty();scheduleSettingsAutoSave(0);renderSettings()}
async function saveSettingsForm(opts){
  opts=opts||{};
  const auto=!!opts.auto;
  if(auto&&!opts.force){
    const ae=document.activeElement;
    if(ae&&isSettingsField(ae)&&!isBrowserField(ae)&&(ae.id==='s_key'||ae.tagName==='TEXTAREA')){
      // 用户还在输入 Key / 长文本时不要保存半截内容；失焦、切页或 Ctrl+S 会带 force 立即落盘。
      settingsAutoTimer=setTimeout(()=>{settingsAutoTimer=null;flushSettingsAutoSave()},600);
      return false;
    }
  }
  const tabAtSave=settingsTab;
  captureSettings();
  const savedForm=captureFormCandidate();
  const payload=Object.assign({},appSettings,{hooks:appSettings.hooks||[]});
  try{
    const st=await queueSave(()=>window.saveSettings(payload));
    appSettings=await window.settings()||appSettings;
    applyTheme(appSettings.theme);applyUiPrefs();applyState(st);ensurePortableControls();
    if(auto){
      // API Key 是一次性输入：保存后清空输入框，避免后续自动保存反复提交同一把 Key。
      const keyEl=$('s_key');if(keyEl&&savedForm.api_key&&keyEl.value===savedForm.api_key)keyEl.value='';
      savedForm.api_key='';
      if(currentView==='settings'&&settingsTab===tabAtSave){
        settingsBaseline=cloneSettings(savedForm);
        settingsChanged=[];settingsDirty=false;
        updateDirtyUI();
        syncSettingsDirty();
      }else{
        resetSettingsBaseline();
        syncSettingsDirty();
      }
      settingsAutoError='';
      const msg=(st&&st.pending_settings)?t('已暂存，下次会话生效'):((st&&st.restarted===false)?t('已自动保存'):t('已自动保存（引擎已重建）'));
      setAutoSaveStatus('saved',msg+' · '+new Date().toLocaleTimeString());
      if(settingsDirty)scheduleSettingsAutoSave(300);
      return true;
    }
    settingsAutoError='';
    clearSettingsDirty();renderSettings();
    const msg=(st&&st.pending_settings)?t('设置已保存，将在下一条消息开始时生效（当前任务不受影响）'):((st&&st.restarted===false)?t('已保存（未重启引擎，立即生效）'):t('设置已保存。注意：当前会话已重建。'));
    setMsg(msg,'ok');showToast(msg);return true;
  }catch(e){
    settingsAutoError=String(e||t('未知错误'));
    if(auto){setAutoSaveStatus('error',t('自动保存失败：')+settingsAutoError);updateDirtyUI()}
    else setMsg(t('保存失败：')+e,'bad');
    return false;
  }
}
async function init(){try{const st=await window.state()||{};appSettings=await window.settings()||{};userThemes=Array.isArray(appSettings.user_themes)?appSettings.user_themes:[];resetSettingsBaseline();const wg=st.workgroups||{};if(!defaultGroup&&wg.current)defaultGroup=wg.current;applyUiLanguage(appSettings.language||'auto');applyTheme(appSettings.theme);applyUiPrefs();applyState(st);renderMentions();renderSettings();const has=renderHistory(st.history);if(st.running||st.last_error)restoreSessionLive(st);else if(!st.ready)setStatus(st.note?t(st.note):t('模型未配置'));else setStatus('');showView('chat');refreshIdleTelemetry();refreshBell();refreshTaskBoard();syncFullscreenState();if(appSettings.check_update_on_start&&!appSettings.offline_mode)setTimeout(()=>{checkUpdateUI()},1500);const pc=$('permChip');if(pc)pc.addEventListener('contextmenu',ev=>{ev.preventDefault();closePermMenu();openSettingsTab('perm')})}catch(e){setStatus(t('初始化失败：')+e)}}
async function newSession(groupName){
  if(!(await guardDirty(()=>{})))return appState;
  try{
    showView('chat');
    const st=(typeof groupName==='string')
      ? await window.sessionNewInGroup(groupName==='未分组'?'':groupName)
      : await window.sessionNew();
    applyState(st);
    renderHistory(st.history);
    setStatus(st.ready?(st.reused?t('当前分组已有空白会话，已切换复用'):t('就绪 · 新会话')):t('模型未配置'));
    refreshIdleTelemetry();
    focusComposer();
    return st;
  }catch(e){setStatus(t('新建会话失败：')+e);throw e}
}
async function selectSession(id){
  // 多会话：别的会话在跑时也允许切过去，后端的运行态会随 state 恢复。
  if(id===appState.session_id)return appState;
  if(!(await guardDirty(()=>{})))return appState;
  try{
    showView('chat');
    const st=await window.sessionSelect(id);
    applyState(st);
    renderHistory(st.history);
    restoreSessionLive(st);
    refreshIdleTelemetry();
    focusComposer();
    return st;
  }catch(e){setStatus(t('切换会话失败：')+e);throw e}
}
function renderAttachments(){
  const bar=$('attachBar');if(!bar)return;
  if(!attachments.length){bar.hidden=true;bar.innerHTML='';return}
  bar.hidden=false;
  bar.innerHTML=attachments.map((a,i)=>{
    const thumb=a.preview
      ?`<button type="button" class="attachthumb is-previewable" title="${esc(t('点击预览图片'))}" aria-label="${esc(t('预览图片'))}" data-onclick="previewAttachment(${i})"><img src="${esc(a.preview)}" alt=""></button>`
      :`<span class="attachthumb">${ico(a.kind==='image'?'i-image':'i-file','ico-sm')}</span>`;
    const tip=a.originalPath?(t('原图：')+a.originalPath+'\n'+t('工作副本：')+a.path+t('（修改只写此文件）')):a.path;
    return `<span class="attachitem" title="${esc(tip)}">${thumb}<span class="attachname">${esc(a.name)}</span><span class="attachsize">${fmtNum(a.size)} B</span><button type="button" class="attachremove" title="${esc(t('移除附件'))}" aria-label="${esc(t('移除附件'))}" data-onclick="removeAttachment(${i})">${ico('i-x','ico-sm')}</button></span>`;
  }).join('');
}
function previewAttachment(i){
  const a=attachments[i];
  if(!a||!a.preview)return;
  const m=$('imgPreviewModal'),img=$('imgPreviewImg'),meta=$('imgPreviewMeta'),title=$('imgPreviewTitle'),rev=$('imgPreviewRevealBtn');
  if(!m||!img)return;
  imgPreviewSeq++;
  imgPreviewCurrentPath=a.originalPath||a.path||'';
  img.src=a.preview;
  img.alt=a.name||'';
  if(title)title.textContent=a.name||t('图片预览');
  if(meta)meta.textContent=fmtNum(a.size||0)+' B'+(a.originalPath?' · '+a.originalPath:'');
  if(rev)rev.hidden=!imgPreviewCurrentPath;
  m.classList.add('on');
  focusModal('imgPreviewModal','.actions-right button');
}
async function previewChatImage(spec){
  const m=$('imgPreviewModal'),img=$('imgPreviewImg'),meta=$('imgPreviewMeta'),title=$('imgPreviewTitle'),rev=$('imgPreviewRevealBtn');
  if(!m||!img||!spec)return;
  const reqSeq=++imgPreviewSeq;
  imgPreviewCurrentPath='';
  img.removeAttribute('src');
  img.alt=spec.name||'';
  if(title)title.textContent=spec.name||pathBaseName(spec.path)||t('图片预览');
  if(meta)meta.textContent=t('正在加载图片…');
  if(rev)rev.hidden=true;
  m.classList.add('on');
  focusModal('imgPreviewModal','.actions-right button');
  try{
    if(!window.previewImage)throw new Error(t('当前版本不支持图片预览'));
    const res=await window.previewImage(JSON.stringify(spec))||{};
    if(reqSeq!==imgPreviewSeq||!m.classList.contains('on'))return;
    if(!res.data_url)throw new Error(t('未找到该图片'));
    img.src=res.data_url;
    img.alt=res.name||spec.name||'';
    imgPreviewCurrentPath=(res.can_reveal&&res.path)?res.path:'';
    if(title)title.textContent=res.name||spec.name||t('图片预览');
    const parts=[];
    if(res.size)parts.push(fmtNum(res.size)+' B');
    if(res.path)parts.push(res.path);
    if(meta)meta.textContent=parts.join(' · ');
    if(rev)rev.hidden=!imgPreviewCurrentPath;
  }catch(e){
    if(reqSeq!==imgPreviewSeq)return;
    closeImgPreview();
    showToast(t('预览图片失败：')+e,true);
  }
}
async function revealLocalPath(path){
  const p=String(path||'').trim();
  if(!p)return;
  try{await window.revealPath(p)}catch(e){showToast(t('定位文件失败：')+e,true)}
}
function revealPreviewedImage(){
  if(imgPreviewCurrentPath)revealLocalPath(imgPreviewCurrentPath);
}
async function openFileExternalUI(path){
  const p=String(path||'').trim();
  if(!p)return;
  try{await window.openFileDefault(p)}catch(e){showToast(t('打开文件失败：')+e,true)}
}
async function openFileWithUI(path){
  const p=String(path||'').trim();
  if(!p)return;
  try{await window.openFileWith(p)}catch(e){showToast(t('打开方式失败：')+e,true)}
}
function copyFilePathUI(path){
  const abs=resolveDisplayAbsPath(path);
  if(!abs)return;
  copyText(abs).then(ok=>showToast(ok?t('已复制文件路径'):t('复制失败'),!ok)).catch(()=>showToast(t('复制失败'),true));
}
async function openFilePreviewUI(path){
  const raw=String(path||'').trim();
  const panel=$('filePreviewPanel'),title=$('filePreviewTitle'),pathEl=$('filePreviewPath'),meta=$('filePreviewMeta'),body=$('filePreviewBody'),modeBtn=$('filePreviewModeBtn'),openBtn=$('filePreviewOpenBtn');
  if(!panel||!body||!raw)return;
  if(taskPanelOpen)toggleTaskPanel(false);
  const reqSeq=++filePreviewSeq;
  filePreviewOpen=true;
  filePreviewData=null;
  filePreviewRawMode=false;
  panel.hidden=false;
  document.body.classList.add('file-preview-open');
  if(title)title.textContent=pathBaseName(raw)||t('文件预览');
  if(pathEl){pathEl.textContent=raw;pathEl.title=raw;pathEl.dataset.path=raw}
  if(meta)meta.textContent=t('正在加载文件…');
  if(modeBtn)modeBtn.hidden=true;
  if(openBtn)openBtn.disabled=true;
  body.textContent='';
  try{
    if(!window.previewFile)throw new Error(t('当前版本不支持文件预览'));
    const res=await window.previewFile(JSON.stringify({path:raw}))||{};
    if(reqSeq!==filePreviewSeq||!filePreviewOpen)return;
    filePreviewData=res;
    renderFilePreviewBody();
  }catch(e){
    if(reqSeq!==filePreviewSeq||!filePreviewOpen)return;
    if(meta)meta.textContent='';
    const box=document.createElement('div');
    box.className='filepanel-empty';
    const p=document.createElement('p');
    p.textContent=t('预览文件失败：')+e;
    const acts=document.createElement('div');
    acts.className='filepanel-empty-actions';
    const rbtn=document.createElement('button');
    rbtn.type='button';rbtn.textContent=t('在资源管理器中打开');
    rbtn.onclick=()=>revealLocalPath(raw);
    acts.appendChild(rbtn);
    box.appendChild(p);box.appendChild(acts);
    body.textContent='';body.appendChild(box);
    showToast(t('预览文件失败：')+e,true);
  }
}
function renderFilePreviewBody(){
  const d=filePreviewData;
  const title=$('filePreviewTitle'),pathEl=$('filePreviewPath'),meta=$('filePreviewMeta'),body=$('filePreviewBody'),modeBtn=$('filePreviewModeBtn'),openBtn=$('filePreviewOpenBtn');
  if(!d||!body)return;
  if(title)title.textContent=d.name||t('文件预览');
  if(pathEl){pathEl.textContent=d.path||'';pathEl.title=d.path||'';pathEl.dataset.path=d.path||''}
  const metaParts=[];
  if(d.kind==='dir')metaParts.push(t('文件夹'));
  else if(d.size!=null)metaParts.push(fmtNum(d.size)+' B');
  if(d.mod)metaParts.push(d.mod);
  if(d.truncated)metaParts.push(t('文件较大，仅预览前部分内容'));
  if(meta)meta.textContent=metaParts.join(' · ');
  if(modeBtn){
    modeBtn.hidden=d.kind!=='markdown';
    modeBtn.textContent=filePreviewRawMode?t('渲染'):t('源码');
  }
  if(openBtn)openBtn.disabled=!d.can_open;
  body.textContent='';
  if(d.kind==='markdown'&&!filePreviewRawMode){
    const wrap=document.createElement('div');
    wrap.className='filepanel-md';
    formatMarkdownInto(wrap,d.content||'');
    body.appendChild(wrap);
    return;
  }
  if(d.kind==='markdown'||d.kind==='code'||d.kind==='text'){
    const text=String(d.content||'');
    const pre=document.createElement('pre');
    pre.className='filepanel-pre';
    const lines=text.split('\n').length;
    const maxHl=document.body.classList.contains('vm-mode')?200:400;
    if(d.lang&&d.kind==='code'&&lines<=maxHl){
      const code=document.createElement('code');
      code.innerHTML=codeWithLines(highlightCode(text,d.lang));
      pre.appendChild(code);
    }else{
      pre.textContent=text;
    }
    body.appendChild(pre);
    return;
  }
  if(d.kind==='image'&&d.data_url){
    const img=document.createElement('img');
    img.className='filepanel-img';
    img.src=d.data_url;
    img.alt=d.name||'';
    body.appendChild(img);
    return;
  }
  const box=document.createElement('div');
  box.className='filepanel-empty';
  const p=document.createElement('p');
  p.textContent=d.kind==='dir'?t('文件夹'):(d.note||t('二进制文件，不支持直接预览文本'));
  const acts=document.createElement('div');
  acts.className='filepanel-empty-actions';
  const rbtn=document.createElement('button');
  rbtn.type='button';rbtn.textContent=t('在资源管理器中打开');
  rbtn.onclick=()=>revealLocalPath(d.path);
  acts.appendChild(rbtn);
  if(d.can_open){
    const obtn=document.createElement('button');
    obtn.type='button';obtn.textContent=t('打开文件');
    obtn.onclick=()=>openFileExternalUI(d.path);
    acts.appendChild(obtn);
    if(d.kind!=='dir'){
      const wbtn=document.createElement('button');
      wbtn.type='button';wbtn.textContent=t('打开方式…');
      wbtn.onclick=()=>openFileWithUI(d.path);
      acts.appendChild(wbtn);
    }
  }
  const cbtn=document.createElement('button');
  cbtn.type='button';cbtn.textContent=t('复制文件路径');
  cbtn.onclick=()=>copyFilePathUI(d.path);
  acts.appendChild(cbtn);
  box.appendChild(p);box.appendChild(acts);
  body.appendChild(box);
}
function toggleFilePreviewMode(){
  if(!filePreviewData||filePreviewData.kind!=='markdown')return;
  filePreviewRawMode=!filePreviewRawMode;
  renderFilePreviewBody();
}
function copyPreviewedFilePath(){
  const p=(filePreviewData&&filePreviewData.path)||($('filePreviewPath')&&$('filePreviewPath').dataset.path)||'';
  if(p)copyFilePathUI(p);
}
function openPreviewedFileDefault(){
  const p=(filePreviewData&&filePreviewData.path)||'';
  if(p)openFileExternalUI(p);
}
function revealPreviewedFile(){
  const p=(filePreviewData&&filePreviewData.path)||($('filePreviewPath')&&$('filePreviewPath').dataset.path)||'';
  if(p)revealLocalPath(p);
}
function closeFilePreview(){
  filePreviewSeq++;
  filePreviewOpen=false;
  filePreviewData=null;
  filePreviewRawMode=false;
  const panel=$('filePreviewPanel'),body=$('filePreviewBody');
  if(panel)panel.hidden=true;
  if(body)body.textContent='';
  document.body.classList.remove('file-preview-open');
}
function closeImgPreview(){
  imgPreviewSeq++;
  imgPreviewCurrentPath='';
  const m=$('imgPreviewModal'),img=$('imgPreviewImg'),rev=$('imgPreviewRevealBtn');
  if(m)m.classList.remove('on');
  if(rev)rev.hidden=true;
  if(img){img.removeAttribute('src');img.alt=''}
  releaseModalFocus();
}
function onImgPreviewBackdrop(e){
  if(e&&e.target&&e.target.id==='imgPreviewModal')closeImgPreview();
}
function removeAttachment(i){
  const a=attachments[i];if(!a)return;
  if(a.preview)try{URL.revokeObjectURL(a.preview)}catch(e){}
  attachments.splice(i,1);renderAttachments();
}
function clearAttachments(){
  attachments.forEach(a=>{if(a.preview)try{URL.revokeObjectURL(a.preview)}catch(e){}});
  attachments=[];renderAttachments();
}
function toggleAttachMenu(){
  const m=$('attachMenu');if(!m)return;
  if(!m.hidden){closeAttachMenu();return}
  closeComposerPopups('attach');
  m.hidden=false;
  const b=$('attachBtn');if(b){b.classList.add('open');b.setAttribute('aria-expanded','true')}
}
function closeAttachMenu(){
  const m=$('attachMenu');if(m)m.hidden=true;
  const b=$('attachBtn');if(b){b.classList.remove('open');b.setAttribute('aria-expanded','false')}
}
function pickAttachFilesFromMenu(){closeAttachMenu();pickAttachFiles()}
function pickImageFilesFromMenu(){closeAttachMenu();pickImageFilesNative()}
function pickAttachFiles(){const el=$('attachInput');if(el)el.click()}
function attachInputChanged(el){
  const files=el&&el.files?Array.from(el.files):[];
  if(el)el.value='';
  addAttachments(files);
}
function fileToBase64(file){
  return new Promise((resolve,reject)=>{
    const r=new FileReader();
    r.onload=()=>{const s=String(r.result||'');const i=s.indexOf(',');resolve(i>=0?s.slice(i+1):s)};
    r.onerror=()=>reject(r.error||new Error(t('读取失败')));
    r.readAsDataURL(file);
  });
}
async function addAttachments(files){
  let list=Array.from(files||[]);
  if(!list.length)return;
  if(list.length>8){showToast(t('一次最多添加 8 个附件'));list=list.slice(0,8)}
  const payload=[];let total=0;
  for(let i=0;i<list.length;i++){
    const f=list[i];
    if(!f||!f.size){showToast((f&&f.name||t('附件'))+t('：文件为空'),true);continue}
    if(f.size>8*1024*1024){showToast((f.name||t('附件'))+t('：超过单文件 8 MB 上限'),true);continue}
    if(total+f.size>16*1024*1024){showToast(t('附件总大小不能超过 16 MB'),true);break}
    try{
      const data=await fileToBase64(f);
      payload.push({index:i,name:f.name||'attachment',data});
      total+=f.size;
    }catch(e){showToast((f.name||t('附件'))+t('：读取失败'),true)}
  }
  if(!payload.length)return;
  setStatus(t('正在添加附件…'));
  try{
    if(!window.attachFiles)throw new Error(t('当前版本不支持附件'));
    const res=await window.attachFiles(JSON.stringify(payload))||{};
    let added=0;
    (res.items||[]).forEach(it=>{
      if(attachments.some(a=>a.path===it.path))return;
      const f=list[it.index];
      // 优先用后端基于已保存附件生成的 data URL：WebView2 里 blob URL 对拖入文件不稳定，
      // 容易出现坏缩略图；createObjectURL 只作降级兜底。
      const preview=it.kind==='image'?(it.thumb||(f?URL.createObjectURL(f):'')):'';
      attachments.push(Object.assign({},it,{preview}));
      added++;
    });
    (res.errors||[]).forEach(msg=>showToast(msg,true));
    renderAttachments();
    setStatus('');
    if(added)showToast(t('已添加 {n} 个附件',{n:added}));
  }catch(e){
    setStatus('');
    showToast(t('添加附件失败：')+e,true);
  }
}
// 原生选图：拿到真实磁盘路径，由后端直接读原图信息，副本写入会话附件目录。
async function pickImageFilesNative(){
  try{
    if(!window.pickImageFiles||!window.attachLocalPaths){showToast(t('当前版本不支持原生选图'),true);return}
    const paths=await window.pickImageFiles()||[];
    if(!paths.length)return;
    setStatus(t('正在读取本机图片…'));
    const res=await window.attachLocalPaths(JSON.stringify(paths))||{};
    let added=0;
    (res.items||[]).forEach(it=>{
      if(attachments.some(a=>a.path===it.path))return;
      const preview=it.kind==='image'?(it.thumb||''):'';
      attachments.push(Object.assign({},it,{preview}));
      added++;
    });
    (res.errors||[]).forEach(msg=>showToast(msg,true));
    renderAttachments();setStatus('');
    if(added)showToast(t('已添加 {n} 张图片（读取原路径，副本仅用于修改）',{n:added}));
  }catch(e){setStatus('');showToast(t('选择图片失败：')+e,true)}
}
// ── @ 上下文 与 / 指令候选 ──
let inputComposing=false, lastBackdropKey='';
const COMPOSER_KIND_PREFIX={file:'@文件:',session:'@会话:',skill:'@技能:',knowledge:'@资料库:'};
function addErrorRetryAction(a){
  if(!a||!a.root)return;
  if(!chat||!chat.querySelector('.msg.user'))return;
  const b=a.root.querySelector('.bubble');
  if(!b||b.querySelector('.err-actions'))return;
  const row=document.createElement('div');row.className='err-actions';
  const btn=document.createElement('button');btn.type='button';btn.className='err-retry-btn';
  btn.innerHTML=ico('i-refresh','ico-sm')+'<span>'+esc(t('重试'))+'</span>';
  btn.addEventListener('click',()=>{if(!busy)regenerateUI()});
  row.appendChild(btn);b.appendChild(row);
}
function mentionLiteral(m){
  const pre=COMPOSER_KIND_PREFIX[m&&m.kind];
  const lab=String((m&&m.label)||'');
  return (pre&&lab)?pre+lab:'';
}
function findMentionRange(text,lit){
  if(!lit)return -1;
  const len=text.length;
  let from=0;
  while(from<=len-lit.length){
    const idx=text.indexOf(lit,from);
    if(idx<0)return -1;
    const prev=idx>0?text.charAt(idx-1):'';
    const next=idx+lit.length<len?text.charAt(idx+lit.length):'';
    const prevOk=!prev||!/[A-Za-z0-9._%+-]/.test(prev);
    const nextOk=!next||/[\s,.;:!?)}\]"'，。；：！？、）】》」』]/.test(next);
    if(prevOk&&nextOk)return idx;
    from=idx+1;
  }
  return -1;
}
function composerMentionLiterals(){
  if(!mentions.length)return [];
  const seen=new Set(),out=[];
  for(const m of mentions){
    const lit=mentionLiteral(m);
    if(!lit)continue;
    if(!seen.has(lit)){seen.add(lit);out.push(lit)}
  }
  out.sort((a,b)=>b.length-a.length);
  return out;
}
const sentHistory=[];
const SENT_HISTORY_LIMIT=30;
let sentHistoryIdx=-1;
function recordSentPrompt(text){
  const s=String(text||'').trim();
  if(!s)return;
  if(sentHistory.length&&sentHistory[sentHistory.length-1]===s){sentHistoryIdx=-1;return}
  sentHistory.push(s);
  if(sentHistory.length>SENT_HISTORY_LIMIT)sentHistory.shift();
  sentHistoryIdx=-1;
}
function renderUserTextInto(container,text){
  const s=String(text==null?'':text);
  const ctxMatch=s.match(/^(（含 \d+ 项上下文）|\(\d+ context items\))\n\n/);
  const body=ctxMatch?s.slice(ctxMatch[0].length):s;
  const hasTokenMarker=body.indexOf('@')>=0||body.indexOf('/')>=0;
  const tokens=hasTokenMarker?tokenizeComposerText(body,-1,'',false):null;
  if(!ctxMatch&&(!tokens||!tokens.length)){
    container.textContent=s;
    return;
  }
  const frag=document.createDocumentFragment();
  if(ctxMatch){
    const badge=document.createElement('div');
    badge.className='user-ctx-badge';
    badge.textContent=ctxMatch[1];
    frag.appendChild(badge);
  }
  if(!tokens||!tokens.length){
    if(body)frag.appendChild(document.createTextNode(body));
  }else{
    let pos=0;
    for(let k=0;k<tokens.length;k++){
      const tok=tokens[k];
      if(tok.start>pos)frag.appendChild(document.createTextNode(body.slice(pos,tok.start)));
      const sp=document.createElement('span');
      sp.className=tok.kind==='slash'?'composer-tok composer-tok-slash':'composer-tok composer-tok-at';
      sp.textContent=body.slice(tok.start,tok.end);
      frag.appendChild(sp);
      pos=tok.end;
    }
    if(pos<body.length)frag.appendChild(document.createTextNode(body.slice(pos)));
  }
  container.textContent='';
  container.appendChild(frag);
}
function tokenizeComposerText(text,activeStart,activeMarker,useMentions){
  const vm=document.body&&document.body.classList.contains('vm-mode');
  const maxLen=vm?2000:4000;
  if(text.length>maxLen)return null;
  const literals=useMentions===false?[]:composerMentionLiterals();
  const tokens=[];
  const len=text.length;
  let i=0;
  const isAtPrevBad=ch=>ch!==''&&/[A-Za-z0-9._%+-]/.test(ch);
  const isLitEndOk=pos=>pos>=len||/[\s,.;:!?)}\]"'，。；：！？、）】》」』]/.test(text.charAt(pos));
  while(i<len){
    const ch=text.charAt(i);
    const prev=i>0?text.charAt(i-1):'';
    if(ch==='@'&&!isAtPrevBad(prev)){
      let end=-1;
      for(let k=0;k<literals.length;k++){
        const lit=literals[k];
        if(text.startsWith(lit,i)&&isLitEndOk(i+lit.length)){
          end=i+lit.length;break;
        }
      }
      if(end<0){
        let j=i+1;
        while(j<len&&!/[\s@]/.test(text.charAt(j)))j++;
        if(j>i+1||(activeMarker==='@'&&i===activeStart))end=j;
      }
      if(end>i){
        tokens.push({start:i,end:end,kind:'at'});
        if(tokens.length>60)return null;
        i=end;continue;
      }
    }else if(ch==='/'&&(i===0||/\s/.test(prev))){
      let j=i+1;
      while(j<len&&!/[\s/@]/.test(text.charAt(j)))j++;
      const endOk=j===len||/\s/.test(text.charAt(j));
      if(endOk&&(j>i+1||(activeMarker==='/'&&i===activeStart))){
        tokens.push({start:i,end:j,kind:'slash'});
        if(tokens.length>60)return null;
        i=j;continue;
      }
    }
    i++;
  }
  return tokens;
}
function syncInputBackdropMetrics(){
  const bd=$('inputBackdrop');
  if(!input||!bd||bd.hidden)return;
  if(input.clientWidth>0){
    bd.style.width=input.clientWidth+'px';
    bd.style.height=input.clientHeight+'px';
  }else{
    bd.style.width='';
    bd.style.height='';
  }
  bd.scrollTop=input.scrollTop;
  bd.scrollLeft=input.scrollLeft;
}
function syncInputBackdrop(force){
  const wrap=$('inputWrap'),bd=$('inputBackdrop');
  if(!input||!wrap||!bd)return;
  const text=input.value||'';
  if(!text||(text.indexOf('@')<0&&text.indexOf('/')<0)){
    wrap.classList.remove('has-tokens');
    if(!bd.hidden||bd.firstChild){bd.hidden=true;bd.textContent=''}
    lastBackdropKey='';
    return;
  }
  const q=assistQuery();
  const activeStart=q?q.start:-1;
  const activeMarker=q?q.marker:'';
  const vm=document.body&&document.body.classList.contains('vm-mode')?'1':'0';
  const mKey=mentions.map(m=>(m.kind||'')+':'+(m.label||'')).join('|');
  const key=vm+'\0'+activeMarker+':'+activeStart+'\0'+mKey+'\0'+text;
  if(!force&&key===lastBackdropKey){
    if(wrap.classList.contains('has-tokens'))syncInputBackdropMetrics();
    return;
  }
  lastBackdropKey=key;
  const tokens=tokenizeComposerText(text,activeStart,activeMarker);
  if(!tokens||!tokens.length){
    wrap.classList.remove('has-tokens');
    bd.hidden=true;bd.textContent='';
    return;
  }
  const frag=document.createDocumentFragment();
  let pos=0;
  for(let k=0;k<tokens.length;k++){
    const tok=tokens[k];
    if(tok.start>pos)frag.appendChild(document.createTextNode(text.slice(pos,tok.start)));
    const sp=document.createElement('span');
    sp.className=tok.kind==='slash'?'composer-tok composer-tok-slash':'composer-tok composer-tok-at';
    sp.textContent=text.slice(tok.start,tok.end);
    frag.appendChild(sp);
    pos=tok.end;
  }
  if(pos<text.length)frag.appendChild(document.createTextNode(text.slice(pos)));
  if(text.charAt(text.length-1)==='\n')frag.appendChild(document.createTextNode('\u200b'));
  bd.textContent='';
  bd.appendChild(frag);
  bd.hidden=false;
  wrap.classList.add('has-tokens');
  syncInputBackdropMetrics();
}
function renderMentions(){
  const bar=$('mentionBar');if(!bar)return;
  if(!mentions.length){bar.hidden=true;bar.innerHTML='';syncInputBackdrop();return}
  bar.hidden=false;
  const kinds={file:t('文件'),session:t('会话'),skill:t('技能'),knowledge:t('资料库'),command:t('指令')};
  bar.innerHTML=mentions.map((m,i)=>`<span class="mentionchip"><span class="mentionkind">@${esc(kinds[m.kind]||m.kind)}</span><span class="attachname">${esc(m.label||m.ref)}</span><button type="button" class="attachremove" title="${esc(t('移除'))}" aria-label="${esc(t('移除上下文'))}" data-onclick="removeMention(${i})">${ico('i-x','ico-sm')}</button></span>`).join('');
  syncInputBackdrop();
}
function removeMention(i){
  const m=mentions[i];
  mentions.splice(i,1);
  if(m&&input){
    const lit=mentionLiteral(m);
    const v=input.value||'';
    const idx=findMentionRange(v,lit);
    if(idx>=0){
      let start=idx,end=idx+lit.length;
      if(v.charAt(end)===' ')end++;
      else if(start>0&&v.charAt(start-1)===' ')start--;
      input.value=v.slice(0,start)+v.slice(end);
      try{input.setSelectionRange(start,start)}catch(e){}
    }
  }
  renderMentions();
  autoGrowInput();
  if(input)input.focus();
}
function pruneRemovedMentions(){
  if(!mentions.length||!input)return;
  const v=input.value||'';
  let changed=false;
  const kept=[];
  for(const m of mentions){
    const lit=mentionLiteral(m);
    if(lit&&findMentionRange(v,lit)<0){changed=true;continue}
    kept.push(m);
  }
  if(changed){mentions=kept;renderMentions()}
}
function clearMentions(){if(!mentions.length)return;mentions=[];renderMentions()}
async function ensureContextData(force){
  if(contextCache&&!force)return contextCache;
  try{
    const [list,slash]=await Promise.all([window.contextList(),window.slashList()]);
    // 后端返回的 name 已带前导 "/"，这里统一去掉，避免面板里出现 "//help"。
    const cmds=(slash||[]).map(c=>{
      const name=String((c&&c.name)||'').replace(/^\/+/,'');
      return Object.assign({},c,{name});
    }).filter(c=>c.name);
    contextCache=Object.assign({},list||{},{commands:cmds});
  }catch(e){
    contextCache={files:[],sessions:[],skills:[],commands:[]};
    showToast(t('上下文列表读取失败：')+e,true);
  }
  return contextCache;
}
function assistQuery(){
  const v=input.value||'';
  const pos=(input.selectionStart==null)?v.length:input.selectionStart;
  const before=v.slice(0,pos);
  // @ 的查询允许路径分隔符；/ 查询不允许，避免把路径误当命令。
  const at=before.match(/(^|\s)@([^\s@]*)$/);
  const slash=before.match(/(^|\s)\/([^\s/@]*)$/);
  if(at&&(!slash||at.index>=slash.index))return {marker:'@',query:at[2],start:at.index+at[1].length};
  if(slash)return {marker:'/',query:slash[2],start:slash.index+slash[1].length};
  return null;
}
function closeAssist(){const p=$('assistPanel');if(p){p.hidden=true;p.innerHTML=''}assistItems=[];assistIndex=0;assistMode=''}
function assistOpen(){const p=$('assistPanel');return !!(p&&!p.hidden&&assistItems.length)}
async function updateAssist(){
  const q=assistQuery();
  if(!q){closeAssist();return}
  closeComposerPopups('assist');
  const seq=++assistSeq;
  assistMode=q.marker;assistStart=q.start;
  const data=await ensureContextData();
  if(seq!==assistSeq)return;
  const needle=String(q.query||'').toLowerCase();
  const items=[];
  const hit=(text)=>!needle||String(text||'').toLowerCase().includes(needle);
  if(q.marker==='@'){
    for(const f of (data.files||[])){
      if(hit(f.name))items.push({kind:'file',label:f.name,ref:f.name,hint:f.dir?t('目录'):t('文件'),insert:'@文件:'+(f.name||'')+' '});
    }
    for(const s of (data.sessions||[])){
      if(hit(s.title)||hit(s.group))items.push({kind:'session',label:s.title||t('新会话'),ref:s.id,hint:s.group||t('会话'),insert:'@会话:'+(s.title||'')+' '});
    }
    for(const s of (data.skills||[])){
      if(hit(s.name)||hit(s.desc))items.push({kind:'skill',label:s.name,ref:s.name,hint:s.desc||t('技能'),insert:'@技能:'+(s.name||'')+' '});
    }
    for(const k of (data.knowledge||[])){
      if(hit(k.name)||hit(k.desc))items.push({kind:'knowledge',label:k.name,ref:k.id,hint:k.desc||t('资料库'),insert:'@资料库:'+(k.name||'')+' '});
    }
    for(const c of (data.commands||[])){
      if(hit(c.name)||hit(c.desc))items.push({kind:'command',label:'/'+c.name,ref:c.name,hint:c.desc||t('指令'),insert:'/'+c.name+' '});
    }
  }else{
    for(const c of (data.commands||[])){
      if(hit(c.name)||hit(c.desc))items.push({kind:'command',label:'/'+c.name,ref:c.name,hint:c.desc||t('指令'),insert:'/'+c.name+' '});
    }
  }
  assistItems=items.slice(0,40);assistIndex=0;renderAssist();
}
function renderAssist(){
  const p=$('assistPanel');if(!p)return;
  if(!assistItems.length){p.hidden=true;p.innerHTML='';return}
  p.hidden=false;
  p.innerHTML=assistItems.map((x,i)=>`<button type="button" class="aitem ${x.kind==='command'?'aitem-slash':'aitem-at'} ${i===assistIndex?'sel':''}" data-onmouseenter="assistHover(${i})" data-onclick="insertAssist(${i})"><span>${ico(x.kind==='file'?'i-file':x.kind==='session'?'i-chat':x.kind==='skill'?'i-spark':x.kind==='knowledge'?'i-archive':'i-terminal','ico-sm')} <span class="alabel">${esc(x.label)}</span></span><small>${esc(x.hint||'')}</small></button>`).join('');
}
function syncAssistSel(scrollInto){
  const p=$('assistPanel');if(!p)return;
  const items=p.querySelectorAll('.aitem');
  for(let i=0;i<items.length;i++){
    const on=i===assistIndex;
    items[i].classList.toggle('sel',on);
    if(on&&scrollInto){try{items[i].scrollIntoView({block:'nearest'})}catch(e){}}
  }
}
function assistHover(i){if(i===assistIndex)return;assistIndex=i;syncAssistSel(false)}
function assistMove(d){if(!assistItems.length)return;assistIndex=(assistIndex+d+assistItems.length)%assistItems.length;syncAssistSel(true)}
function insertAssist(i){
  const it=assistItems[i];if(!it)return;
  const pos=(input.selectionStart==null)?input.value.length:input.selectionStart;
  const before=input.value.slice(0,assistStart),after=input.value.slice(pos);
  input.value=before+it.insert+after;
  const caret=before.length+it.insert.length;
  try{input.setSelectionRange(caret,caret)}catch(e){}
  if(it.kind!=='command'){
    const exists=mentions.some(m=>m.kind===it.kind&&m.ref===it.ref);
    if(!exists)mentions.push({kind:it.kind,ref:it.ref,label:it.label});
    renderMentions();
  }
  closeAssist();input.focus();autoGrowInput();
}
function openAssist(marker){
  if(!input)return;
  const pos=(input.selectionStart==null)?input.value.length:input.selectionStart;
  input.value=input.value.slice(0,pos)+marker+input.value.slice(pos);
  try{input.setSelectionRange(pos+1,pos+1)}catch(e){}
  input.focus();autoGrowInput();updateAssist();
}
async function resolveMentionContext(){
  if(!mentions.length)return '';
  try{return await window.contextResolve(JSON.stringify(mentions))||''}
  catch(e){showToast(t('上下文读取失败：')+e,true);return ''}
}

async function sendMsg(overrideMode){
  // 生成中发送 = 插话/排队（不进入普通发送路径）；overrideMode 供 Alt+Enter 临时切换模式。
  if(busy){return steerMsg(overrideMode)}
  const text=input.value.trim();
  if((!text&&!attachments.length&&!mentions.length)||!appState.ready)return;
  if(editingUserIdx>=0){
    const idx=editingUserIdx;
    cancelEditResend();
    setBusy(true);setStatus(t('正在重发…'));
    try{
      const st=await window.editResend(idx,text);
      recordSentPrompt(text);
      input.value='';autoGrowInput();clearAttachments();clearMentions();closeAssist();
      if(st){applyState(st);renderHistory(st.history||[])}
    }catch(e){
      addMsg('WIN7 Harness',t('重发失败：')+e,'error');
      setBusy(false);setStatus(t('重发失败'));
    }
    return;
  }
  const wantModel=runtimeModelValue();
  const wantEffort=runtimeEffortValue();
  if(wantModel&&(wantModel!==appState.model||(wantEffort||'auto')!==(appState.reasoning_effort||'auto'))){
    if(!(await applyRuntime('',wantModel,wantEffort)))return;
    if(!appState.ready)return;
  }
  const refs=attachments.map(a=>({path:a.path,name:a.name,kind:a.kind}));
  const sentImages=attachments.filter(a=>a.kind==='image'&&a.path).map(a=>({path:a.path,name:a.name}));
  const sentFiles=attachments.filter(a=>a.kind!=='image'&&a.path).map(a=>({path:a.path,name:a.name}));
  const names=attachments.map(a=>a.name).join(isEnLang()?', ':'、');
  const contextText=await resolveMentionContext();
  const payload=contextText?contextText+'\n\n'+text:text;
  const displayUserText=(contextText?t('（含 {n} 项上下文）',{n:mentions.length})+'\n\n':'')+(text||t('（附件）'))+(names?'\n\n'+t('附件：')+names:'');
  const userBubble=addMsg('你',displayUserText);
  renderChatMediaChips(userBubble.root.querySelector('.bubble'),sentImages,sentFiles);
  addUserMsgActions(userBubble,text||displayUserText);
  resetAssistant();activeTurnId='';setBusy(true);setStatus(t('思考中…'));ensureAssistant();
  try{
    const sr=await window.sendWithAttachments(payload,JSON.stringify(refs));
    if(sr&&sr.turn_id)activeTurnId=sr.turn_id;
    recordSentPrompt(text);
    input.value='';autoGrowInput();clearAttachments();clearMentions();closeAssist();
  }catch(e){
    // 发送请求在进入引擎前失败：撤回乐观插入的用户气泡，避免看起来已经发送成功。
    resetAssistant();
    try{if(userBubble&&userBubble.root&&userBubble.root.parentNode)userBubble.root.remove()}catch(_){}
    syncLastUserMsg();
    if(chat&&!chat.children.length)setEmpty(true);
    addMsg('WIN7 Harness',t('发送失败：')+e,'error');
    setBusy(false);setStatus(t('发送失败'));
  }
}
async function stopGen(){
  try{
    await window.stopGeneration();
    activeTurnId='';
    if(assistantEl)settleReasoning(assistantEl);
    settlePendingTools(t('已停止'));
    setBusy(false);resetAssistant();refreshIdleTelemetry();
    if(steerQueueItems.length>0){
      steerQueuePaused=true;renderSteerQueueBar();
      setStatus(t('已停止（队列中仍有 {n} 条待发消息，点击可发送或清空）',{n:steerQueueItems.length}));
    }else{
      setStatus(t('已停止'));
    }
  }catch(e){setBusy(false);setStatus(t('停止失败：')+e);refreshIdleTelemetry();if(currentView==='chat')addMsg('WIN7 Harness',t('停止失败：')+e,'error')}
}
// 将连续的流式正文/思考帧合并到一个短批次后再触碰 DOM。后端通常已经按
// 60ms 合并，但本地桥/旧版本仍可能在一个 JS 回合内吐出几十个小帧；逐帧
// appendText + scroll 会强制读取/写入布局，导致 Win7 软渲染掉帧。控制事件
// （turn_end/error/停止/工具边界）到达时先同步 flush，保证事件顺序和收尾语义。
let pendingStreamFrames=[], pendingStreamTimer=null;
const streamBatchDelay=16;
function flushPendingStreamFrames(){
  if(pendingStreamTimer){clearTimeout(pendingStreamTimer);pendingStreamTimer=null}
  if(!pendingStreamFrames.length)return;
  const batch=pendingStreamFrames;
  pendingStreamFrames=[];
  for(const frame of batch)dispatchAgentEvent(frame);
}
function queueStreamFrame(ev){
  const text=String(ev.text||'');
  const last=pendingStreamFrames[pendingStreamFrames.length-1];
  // 只合并同一 session/turn、同一种帧，避免并行会话串帧或 reasoning→content 的语义切换被吞掉。
  if(last&&last.kind===ev.kind&&(last.turn_id||'')===(ev.turn_id||'')&&(last.session_id||'')===(ev.session_id||'')){
    last.text=String(last.text||'')+text;
  }else{
    pendingStreamFrames.push(Object.assign({},ev,{text:text}));
  }
  if(!pendingStreamTimer)pendingStreamTimer=setTimeout(flushPendingStreamFrames,streamBatchDelay);
}
function onEvent(ev){
  if(!ev||!ev.kind)return;
  if(ev.kind==='content'||ev.kind==='reasoning'){
    queueStreamFrame(ev);
    return;
  }
  // 非流式控制事件必须观察到此前所有文本，尤其是 turn_end/error/停止。
  flushPendingStreamFrames();
  dispatchAgentEvent(ev);
}
function dispatchAgentEvent(ev){
  if(!ev||!ev.kind)return;
  // 多会话并行：后台会话的事件只更新侧栏运行态，不写进当前正在看的会话。
  if(ev.session_id&&appState.session_id&&ev.session_id!==appState.session_id){
    if(ev.kind==='turn_end'){
      showToast(t('后台会话已完成'));
      window.state().then(st=>{if(st){appState.sessions=st.sessions||[];renderSessions()}}).catch(()=>{});
    }else if(ev.kind==='error'){
      showToast(t('后台会话出错：')+(ev.text||''),true);
    }
    return;
  }
  // 流式帧按 turn_id 隔离：插话后旧 turn 的迟到帧（含合并缓冲残帧）一律丢弃，防止双流串字。
  if(ev.turn_id&&(ev.kind==='content'||ev.kind==='reasoning'||ev.kind==='tool_start'||ev.kind==='tool_end'||ev.kind==='tool_images')){
    if(activeTurnId&&ev.turn_id!==activeTurnId)return;
    if(!activeTurnId)activeTurnId=ev.turn_id;
  }
  switch(ev.kind){
    case 'turn_start':{
      if(ev.turn_id)activeTurnId=ev.turn_id;
      if(ev.steer){
        resetAssistant();
        if(ev.steer_message){addSteerDivider();const sb=addMsg('你',ev.steer_message);markSteerUser(sb);addUserMsgActions(sb,ev.steer_message)}
        setBusy(true);setStatus(t('已插话，继续生成…'))
      }
      if(!assistantEl)ensureAssistant();
      break
    }
    case 'turn_soft_steered':{
      // 工具边界软转向：工具已安全收尾，不产生截断草稿，直接插入插话并开启下一轮。
      if(ev.new_turn_id)activeTurnId=ev.new_turn_id;
      settlePendingTools(t('已打断'));
      addSteerDivider(t('插话 · 工具完成后转向'));
      if(ev.steer_message){const sb=addMsg('你',ev.steer_message);markSteerUser(sb);addUserMsgActions(sb,ev.steer_message)}
      resetAssistant();setBusy(true);setStatus(t('已收到插话，正在调整方向…'));ensureAssistant();
      break
    }
    case 'turn_interrupted':{
      // 旧 turn 被插话打断：用服务端权威草稿对当前气泡做一次收尾渲染（不整树重绘历史）。
      settlePendingTools(t('已打断'));
      const partial=String(ev.partial_text||'');
      const a=assistantEl;
      if(a){
        if(a.mdFrame){clearTimeout(a.mdFrame);a.mdFrame=null}
        a.mdRaw=partial;
        if(a.text)renderMarkdownAndFollow(a);
        clearThinking(a);
        if(a.reason)settleReasoning(a);
        markInterrupted(a,partial.trim()?t('已截断的草稿'):t('已打断（尚无正文）'));
        addMsgActions(a,false);
      }else if(partial.trim()){
        markInterrupted(addMsg('WIN7 Harness',partial));
      }
      addSteerDivider();
      if(ev.steer_message){const sb=addMsg('你',ev.steer_message);markSteerUser(sb);addUserMsgActions(sb,ev.steer_message)}
      activeTurnId=ev.new_turn_id||'';
      resetAssistant();
      setBusy(true);setStatus(t('已插话，正在修正方向…'));ensureAssistant();
      break
    }
    case 'steer_sent':{
      // 排队消息在本轮自然结束后被后端自动发送（后端保证先于 turn_start 下发）。
      const sb=addMsg('你',ev.text||'');
      addUserMsgActions(sb,ev.text||'');
      resetAssistant();setBusy(true);setStatus(t('正在发送排队的插话…'));ensureAssistant();
      break
    }
    case 'content':{const a=ensureAssistant();clearThinking(a);if(a.reason)settleReasoning(a);noteStreamChunk(ev.text);appendMarkdownText(a,ev.text||'');scroll();break}
    case 'reasoning':{const a=ensureAssistant();clearThinking(a);ensureReasoning(a);noteStreamChunk(ev.text);appendText(a.reasonText,ev.text||'');a.reasonChars=(a.reasonChars||0)+String(ev.text||'').length;if(!a.reasoningActive){a.reasoningActive=true;setReasonLabel(a,t('思考中…'));setStatus(t('思考中…'))}scroll();break}
    case 'tool_start':{
      // 工具轮次开始前移除尚未产生内容的「思考中…」占位，工具卡之后再由正文创建回复气泡。
      if(assistantEl&&!assistantEl.reason&&!String(assistantEl.mdRaw||'').trim())resetAssistant();
      const id=ev.id||('t'+Math.random());startToolRound(ev,id);setStatus(t('正在运行 {name}',{name:ev.name||t('工具')}));scroll();break
    }
    case 'tool_end':{
      const card=currentTool[ev.id];
      const toolName=ev.name||(card&&card._toolName)||'';
      if(card){
        lastToolCard=card;
        if(isToolImageName(toolName))lastImageToolCard=card;
        if(ev.err)card.classList.add('bad');
        setToolStatus(card,ev.err?'bad':'ok',ev.err?t('失败'):(ev.dur_ms?(ev.dur_ms/1000).toFixed(1)+'s':t('完成')));
        appendToolDetail(card,ev.detail);
        appendToolArtifactChips(card,toolName,card._rawArgs||'',ev.text||ev.detail||'',[],!!ev.err);
        if(ev.text&&(ev.err||['run_command','run_tests','word_doc','visio_draw','excel_sheet','ppt_deck'].includes(ev.name))){
          const body=card.querySelector('.tbody')||card;
          const det=document.createElement('details');det.className='toutput';det.open=!!ev.err;
          const sum=document.createElement('summary');
          const sumLab=document.createElement('span');sumLab.className='toutput-label';sumLab.textContent=ev.err?t('错误输出'):t('查看输出');
          sum.appendChild(sumLab);
          const outText=String(ev.text||'');
          sum.appendChild(makeToolCopyBtn(()=>outText,t('复制输出')));
          const p=document.createElement('pre');p.className='tresult';p.textContent=outText.slice(0,20000);
          det.appendChild(sum);det.appendChild(p);body.appendChild(det);
        }
      }
      setStatus((ev.name||t('工具'))+(ev.err?' '+t('失败'):' '+t('完成')));
      if(ev.name==='todo_write'||ev.name==='task'||ev.name==='task_list')refreshTaskBoard();
      if((ev.name==='theme_save'||ev.name==='theme_delete')&&!ev.err){
        refreshUserThemes(true);
        if(ev.name==='theme_save')showToast(t('新主题已保存，可在「设置 → 外观与交互」中应用'));
      }
      scroll();break
    }
    case 'tool_images':{
      const count=Number(ev.count||0);
      const msgIdx=Number(ev.msg_idx);
      if(count>0&&!Number.isNaN(msgIdx)&&msgIdx>=0){
        const imgs=[];
        for(let k=1;k<=count;k++){
          imgs.push({session_id:appState.session_id||'',msg_idx:msgIdx,part_idx:k,name:t('工具图片 {n}',{n:k})});
        }
        const target=lastImageToolCard||lastToolCard;
        if(target&&target.parentNode){
          appendToolArtifactChips(target,'','','',imgs,false);
        }else{
          const a=addMsg('WIN7 Harness','');
          renderChatMediaChips(a.root.querySelector('.bubble'),imgs,[]);
        }
        scroll();
      }
      break
    }
    case 'turn_end':
      lastToolCard=null;lastImageToolCard=null;
      setBusy(false);setUsage(ev.usage||{});setStatus(t('完成'));
      if(ev.effort_fallback){appState.reasoning_effort='auto';if(appSettings)appSettings.reasoning_effort='auto';populateRuntime();showToast(t('当前端点不支持所选思考强度，已自动降级'))}
      if(assistantEl)renderBubbleMarkdown(assistantEl);
      if(assistantEl){
        settleReasoning(assistantEl);
        clearThinking(assistantEl);
        const b=assistantEl.root.querySelector('.bubble');
        if(b&&!b.querySelector('.final-label')){const lab=document.createElement('div');lab.className='final-label';lab.innerHTML=ico('i-check','ico-sm')+'<span>'+esc(t('回答'))+'</span>';b.insertBefore(lab,b.firstChild)}
        assistantEl.root.classList.add('final');
        addMsgActions(assistantEl,true);
      }
      resetAssistant();activeTurnId='';
      if(currentView==='settings'&&settingsTab==='usage')renderUsage();
      if($('chatpane')&&$('chatpane').classList.contains('is-empty'))refreshHeroActivity(true);
      break;
    case 'notice':{const nt=ev.text||'';if(nt){setStatus(t(nt));showToast(t(nt))}refreshBell();break}
    case 'budget':{addMsg('WIN7 Harness',ev.text||t('预算已超限，已停止继续调用模型'),'error');settlePendingTools(t('已停止'));setBusy(false);setStatus(t('预算超限'));resetAssistant();activeTurnId='';refreshIdleTelemetry();break}
    case 'error':addErrorRetryAction(addMsg('WIN7 Harness',ev.text||t('发生错误'),'error'));settlePendingTools(t('已停止'));setBusy(false);setStatus(t('出错'));resetAssistant();activeTurnId='';refreshIdleTelemetry();break;
    case 'status':{
      const stText=ev.text||'';
      if(stText==='已停止'||stText.indexOf('已停止（')===0||/^已停止/.test(stText)){
        if(assistantEl)settleReasoning(assistantEl);
        settlePendingTools(t('已停止'));
        setBusy(false);resetAssistant();activeTurnId='';
        if(steerQueuePaused&&steerQueueItems.length>0){
          setStatus(t('已停止（队列中仍有 {n} 条待发消息，点击可发送或清空）',{n:steerQueueItems.length}));
        }else{
          setStatus(t(stText));
        }
        break
      }
      setStatus(t(stText));break
    }
    case 'plan':{const a=ensureAssistant();appendMarkdownText(a,ev.text||'');scroll();break}
  }
}
window.agentEvent=onEvent;
window.sessionsChanged=list=>{appState.sessions=list||[];renderSessions()};
window.automationChanged=data=>{if(currentView==='automation')renderAutomationData(data||{})};
window.researchChanged=data=>{if(currentView==='settings'&&settingsTab==='research')renderResearchData(data||{})};
window.researchProgress=p=>{if(currentView==='settings'&&settingsTab==='research')setMsgTo('researchMsg',(p&&p.text)||'')};
window.confirmRequest=req=>showModal(req&&req.title,req&&req.detail,req&&req.tool);
window.confirmClosed=()=>{if(modalMode!=='confirm')return;const m=$('modal');if(m&&m.classList.contains('on'))hideModal()};
window.sessionState=st=>{applyState(st||{});renderHistory(appState.history||[],false);restoreSessionLive(st||{});showView('chat')};
window.diffRequest=req=>showDiff(req);
input.addEventListener('keydown',e=>{
  if(assistOpen()){
    if(e.key==='ArrowDown'){e.preventDefault();assistMove(1);return}
    if(e.key==='ArrowUp'){e.preventDefault();assistMove(-1);return}
    if(e.key==='Escape'){e.preventDefault();closeAssist();return}
    if((e.key==='Enter'||e.key==='Tab')&&!e.shiftKey&&!e.isComposing){e.preventDefault();insertAssist(assistIndex);return}
  }
  if(!assistOpen()&&!e.shiftKey&&!e.ctrlKey&&!e.metaKey&&!e.altKey&&!e.isComposing&&sentHistory.length){
    const singleLine=input.value.indexOf('\n')<0;
    if(e.key==='ArrowUp'&&(input.value===''||(sentHistoryIdx>=0&&(singleLine||(input.selectionStart===0&&input.selectionEnd===0))))){
      e.preventDefault();
      if(sentHistoryIdx<0)sentHistoryIdx=sentHistory.length-1;
      else if(sentHistoryIdx>0)sentHistoryIdx--;
      input.value=sentHistory[sentHistoryIdx];
      try{input.setSelectionRange(input.value.length,input.value.length)}catch(_){}
      autoGrowInput();return;
    }
    if(e.key==='ArrowDown'&&sentHistoryIdx>=0&&(singleLine||(input.selectionStart===input.value.length&&input.selectionEnd===input.value.length))){
      e.preventDefault();
      if(sentHistoryIdx<sentHistory.length-1){
        sentHistoryIdx++;
        input.value=sentHistory[sentHistoryIdx];
        try{input.setSelectionRange(input.value.length,input.value.length)}catch(_){}
      }else{
        sentHistoryIdx=-1;
        input.value='';
      }
      autoGrowInput();return;
    }
  }
  if(e.key==='Enter'&&!e.shiftKey&&!e.isComposing){
    if(appSettings.send_on_enter===false&&!e.ctrlKey&&!e.metaKey&&!e.altKey)return;
    e.preventDefault();
    // 生成中 Alt+Enter 临时以相反模式发送（插话↔排队），无需先切全局模式。
    if(busy&&e.altKey){sendMsg(steerMode==='queue'?'inject':'queue');return}
    sendMsg()
  }
});
input.addEventListener('input',e=>{sentHistoryIdx=-1;pruneRemovedMentions();autoGrowInput();updateAssist()});
input.addEventListener('scroll',()=>{const bd=$('inputBackdrop');if(bd&&!bd.hidden){bd.scrollTop=input.scrollTop;bd.scrollLeft=input.scrollLeft}});
input.addEventListener('compositionstart',()=>{inputComposing=true;const w=$('inputWrap');if(w)w.classList.add('is-composing')});
input.addEventListener('compositionend',()=>{inputComposing=false;const w=$('inputWrap');if(w)w.classList.remove('is-composing');syncInputBackdrop(true)});
input.addEventListener('click',()=>{if(assistOpen())updateAssist();syncInputBackdrop()});
input.addEventListener('keyup',e=>{if(e.key==='ArrowLeft'||e.key==='ArrowRight'||e.key==='ArrowUp'||e.key==='ArrowDown'||e.key==='Home'||e.key==='End')syncInputBackdrop()});
(function bindInputBackdropResize(){
  const w=$('inputWrap');if(!w)return;
  const onResize=()=>{if(w.classList.contains('has-tokens'))syncInputBackdropMetrics()};
  if(typeof ResizeObserver==='function'){try{new ResizeObserver(onResize).observe(w);return}catch(e){}}
  window.addEventListener('resize',onResize);
})();
input.addEventListener('paste',e=>{
  const dt=e.clipboardData;if(!dt)return;
  let files=Array.from(dt.files||[]);
  if(!files.length&&dt.items)for(const it of dt.items){if(it.kind==='file'){const f=it.getAsFile();if(f)files.push(f)}}
  if(files.length){e.preventDefault();addAttachments(files)}
});
(function bindAttachmentDrop(){
  const box=$('composerBox');if(!box)return;
  let depth=0;
  const hasFiles=e=>!!(e.dataTransfer&&Array.from(e.dataTransfer.types||[]).includes('Files'));
  box.addEventListener('dragenter',e=>{if(!hasFiles(e))return;e.preventDefault();e.stopPropagation();depth++;box.classList.add('dragover')});
  box.addEventListener('dragover',e=>{if(!hasFiles(e))return;e.preventDefault();e.stopPropagation();e.dataTransfer.dropEffect='copy';box.classList.add('dragover')});
  box.addEventListener('dragleave',e=>{if(!hasFiles(e))return;e.preventDefault();depth=Math.max(0,depth-1);if(!depth)box.classList.remove('dragover')});
  box.addEventListener('drop',e=>{if(!hasFiles(e))return;e.preventDefault();e.stopPropagation();depth=0;box.classList.remove('dragover');addAttachments(e.dataTransfer.files)});
  document.addEventListener('dragover',e=>{if(hasFiles(e))e.preventDefault()});
  document.addEventListener('drop',e=>{if(!hasFiles(e))return;e.preventDefault();if(!e.target.closest||!e.target.closest('#composerBox'))addAttachments(e.dataTransfer.files)});
})();
$('renameInput').addEventListener('keydown',e=>{if(e.key==='Enter'){e.preventDefault();submitRename()}if(e.key==='Escape'){e.preventDefault();closeRename()}});
// 设置页脏值：每次输入/选择后按基准重新比对，改回原值会自动熄灭提示。
document.addEventListener('input',e=>{if(isSettingsField(e.target))handleSettingsFieldInput(e.target)},true);
document.addEventListener('change',e=>{if(isSettingsField(e.target))handleSettingsFieldChange(e.target)},true);
document.addEventListener('focusout',e=>{if(isSettingsField(e.target))handleSettingsFocusOut(e.target)},true);
// 关窗/刷新也拦一道，避免未保存的设置被直接丢掉。
window.addEventListener('beforeunload',e=>{if(settingsDirty||browserAutoPending||browserAutoTimer){e.preventDefault();e.returnValue=''}});
window.addEventListener('pagehide',()=>{if(settingsDirty)flushSettingsAutoSave(true);if(browserAutoTimer||browserAutoPending)saveBrowserCfg($('b_hosts')?browserCfgPayload():undefined)});
function toggleKeyVisible(){const el=$('s_key'),b=$('s_keyToggle');if(!el)return;const show=el.type==='password';el.type=show?'text':'password';if(b)b.textContent=show?t('隐藏'):t('显示')}
// 模态框焦点陷阱：Tab 只在当前对话框内循环。
function trapFocus(e){
  if(e.key!=='Tab')return;
  const m=document.querySelector('.modal.on .dialog')||document.querySelector('.palette:not([hidden]) .palette-box');
  if(!m)return;
  const nodes=Array.from(m.querySelectorAll('button:not([disabled]):not([hidden]),input:not([disabled]),select:not([disabled]),textarea:not([disabled]),[tabindex]:not([tabindex="-1"])')).filter(el=>el.offsetParent!==null);
  if(!nodes.length)return;
  const first=nodes[0],last=nodes[nodes.length-1];
  if(e.shiftKey&&document.activeElement===first){e.preventDefault();last.focus()}
  else if(!e.shiftKey&&document.activeElement===last){e.preventDefault();first.focus()}
}
document.addEventListener('keydown',e=>{
  trapFocus(e);
  if((e.ctrlKey||e.metaKey)&&e.key===','){e.preventDefault();showView('settings');return}
  if(e.key==='Escape'){
    if(sideOpen){toggleSide(false);return}
    const m=$('modal');if(m&&m.classList.contains('on'))answerConfirm(false);
    hideModal();hideSessionMenu();hideTextCtxMenu();closeRename();closeDelete();
  }
});
document.addEventListener('click',e=>{
  if(sessionMenu&&!sessionMenu.hidden&&!sessionMenu.contains(e.target))hideSessionMenu();
  if(textCtxMenu&&!textCtxMenu.hidden&&!textCtxMenu.contains(e.target))hideTextCtxMenu();
});
document.addEventListener('contextmenu',e=>{
  if(e.defaultPrevented)return;
  const target=e.target&&e.target.nodeType===1?e.target:(e.target&&e.target.parentElement);
  if(!target)return;
  if(isEditableTextInput(target)){
    e.preventDefault();
    const val=String(target.value||'');
    const isPwd=String(target.type||'').toLowerCase()==='password';
    let start=val.length,end=val.length;
    try{
      if(typeof target.selectionStart==='number'&&typeof target.selectionEnd==='number'){
        start=target.selectionStart;end=target.selectionEnd;
      }
    }catch(_){}
    const sel=val.slice(start,end);
    const ro=!!(target.readOnly||target.disabled);
    const items=[
      {label:t('剪切'),disabled:!sel||ro||isPwd,run:()=>{
        copyText(sel).then(ok=>{
          if(!ok){showToast(t('复制失败'),true);return}
          try{
            if(typeof target.setRangeText==='function')target.setRangeText('',start,end,'end');
            else target.value=val.slice(0,start)+val.slice(end);
            target.dispatchEvent(new Event('input',{bubbles:true}));
          }catch(_){}
        });
      }},
      {label:t('复制'),disabled:!sel||isPwd,run:()=>{
        copyText(sel).then(ok=>showToast(ok?t('已复制到剪贴板'):t('复制失败'),!ok)).catch(()=>showToast(t('复制失败'),true));
      }},
      {label:t('粘贴'),disabled:ro,run:()=>pasteIntoInput(target,start,end)},
      {label:t('全选'),disabled:!val.length,run:()=>{
        try{target.focus({preventScroll:true})}catch(_){try{target.focus()}catch(__){}}
        try{target.select()}catch(_){}
      }}
    ];
    showTextCtxMenu(items,e.clientX,e.clientY);
    return;
  }
  const chipEl=target.closest('.chat-chip[data-path], #filePreviewPath[data-path]');
  if(chipEl&&chipEl.dataset.path){
    const rawPath=chipEl.dataset.path;
    const isImg=chipEl.classList.contains('chat-img-chip');
    const isPathHead=chipEl.id==='filePreviewPath';
    const items=[];
    if(!isPathHead){
      items.push({
        label:isImg?t('预览图片'):t('右侧预览'),
        run:()=>isImg?previewChatImage({path:rawPath,name:pathBaseName(rawPath)}):openFilePreviewUI(rawPath)
      });
    }
    items.push(
      {label:t('打开文件'),run:()=>openFileExternalUI(rawPath)},
      {label:t('打开方式…'),run:()=>openFileWithUI(rawPath)},
      {label:t('复制文件路径'),run:()=>copyFilePathUI(rawPath)},
      {label:t('在资源管理器中打开'),run:()=>revealLocalPath(rawPath)}
    );
    e.preventDefault();
    showTextCtxMenu(items,e.clientX,e.clientY);
    return;
  }
  const msgEl=target.closest('#chat .msg:not(.toolmsg)');
  if(msgEl){
    const sel=readSelectionText();
    const codeEl=target.closest('.md-code');
    const codePre=codeEl&&codeEl.querySelector('pre code');
    const codeRaw=codePre?String(codePre.textContent||''):'';
    const isUser=msgEl.classList.contains('user');
    const fullText=isUser
      ?(typeof msgEl._copyText==='string'?msgEl._copyText:String((msgEl.querySelector('.text')&&msgEl.querySelector('.text').textContent)||''))
      :(msgEl._msgObj?bubbleText(msgEl._msgObj):String((msgEl.querySelector('.text')&&(msgEl.querySelector('.text').innerText||msgEl.querySelector('.text').textContent))||''));
    const items=[];
    if(sel)items.push({label:t('复制'),run:()=>copyText(sel).then(ok=>showToast(ok?t('已复制选中内容'):t('复制失败'),!ok)).catch(()=>showToast(t('复制失败'),true))});
    if(fullText&&fullText.trim())items.push({label:t('复制整条消息'),run:()=>copyText(fullText).then(ok=>showToast(ok?(isUser?t('已复制提问'):t('已复制到剪贴板')):t('复制失败'),!ok)).catch(()=>showToast(t('复制失败'),true))});
    if(codeRaw)items.push({label:t('复制代码'),run:()=>copyText(codeRaw).then(ok=>showToast(ok?t('已复制代码'):t('复制失败'),!ok)).catch(()=>showToast(t('复制失败'),true))});
    if(items.length){
      e.preventDefault();
      showTextCtxMenu(items,e.clientX,e.clientY);
    }
    return;
  }
  const sel=readSelectionText();
  if(sel){
    e.preventDefault();
    showTextCtxMenu([{label:t('复制'),run:()=>copyText(sel).then(ok=>showToast(ok?t('已复制选中内容'):t('复制失败'),!ok)).catch(()=>showToast(t('复制失败'),true))}],e.clientX,e.clientY);
  }
});
document.addEventListener('scroll',()=>{hideSessionMenu();hideTextCtxMenu()},true);
window.addEventListener('resize',()=>{hideSessionMenu();hideTextCtxMenu();if(innerWidth>760&&sideOpen)toggleSide(false)});
function portablePrompt(mode, afterSave){
  pwdMode=mode==='set'?'set':'unlock';
  pwdAfterSave=!!afterSave;
  const title=$('pwdTitle'),detail=$('pwdDetail'),ok=$('pwdOk'),forget=$('pwdForget'),wrap=$('pwd2wrap');
  if(pwdMode==='set'){
    title.textContent=t('设置 U 盘密码');
    detail.textContent=t('便携模式会把 API Key 加密保存在 U 盘里。密码不会写回 U 盘；忘记密码只能清空密钥后重新填写。');
    ok.textContent=t('设置密码');
    forget.hidden=true;
    wrap.hidden=false;
  }else{
    title.textContent=t('解锁 U 盘密钥');
    detail.textContent=t('这个 U 盘上的 API Key 用 U 盘密码加密。输入密码后才能调用模型。密码只在本机内存中使用。');
    ok.textContent=t('解锁');
    forget.hidden=false;
    wrap.hidden=true;
  }
  $('pwdError').textContent=''; $('pwd1').value=''; $('pwd2').value=''; $('pwdModal').classList.add('on');
  focusModal('pwdModal','#pwd1');
}
function hidePortable(){const m=$('pwdModal');if(m)m.classList.remove('on');$('pwd1').value='';$('pwd2').value='';$('pwdError').textContent='';releaseModalFocus()}
function togglePwdVisible(){pwdVisible=!pwdVisible;for(const id of ['pwd1','pwd2']){const el=$(id);if(el)el.type=pwdVisible?'text':'password'}}
async function submitPortable(){
  const pw=$('pwd1').value.trim(), err=$('pwdError');
  if(pw.length<8){err.textContent=t('密码至少 8 个字符');return}
  if(pwdMode==='set'&&pw!==$('pwd2').value.trim()){err.textContent=t('两次输入的密码不一致');return}
  try{
    if(pwdMode==='set'){
      await window.setPortablePassword(pw);
      hidePortable();
      showToast(t('U 盘密码已设置，请记牢'));
      appSettings=await window.settings()||appSettings;
      renderSettings(); ensurePortableControls();
      if(pwdAfterSave){pwdAfterSave=false;await saveSettingsForm()}
    }else{
      const st=await window.unlockPortable(pw);
      hidePortable();
      appSettings=await window.settings()||appSettings;
      applyState(st||{});
      renderSettings(); ensurePortableControls();
      showToast(t('U 盘密钥已解锁'));
    }
  }catch(e){err.textContent=String(e||t('操作失败'))}
}
async function forgetPortable(){
  const ok=await openConfirmModal(t('清空 U 盘密钥'),t('清空这个 U 盘上的 API Key 密文？之后需要重新填写 Key。'),t('清空'));
  if(!ok)return;
  try{
    const st=await window.clearPortableSecrets();
    hidePortable();
    appSettings=await window.settings()||appSettings;
    applyState(st||{}); renderSettings(); ensurePortableControls();
    showToast(t('已清空 U 盘密钥，请重新填写 API Key'));
  }catch(e){$('pwdError').textContent=String(e||t('操作失败'))}
}
function ensurePortableControls(){
  const p=appSettings&&appSettings.portable;
  const actions=document.querySelector('.settingshead .settings-actions');
  if(!actions)return;
  let b=$('portableBtn');
  if(!p||!p.mode){if(b)b.hidden=true;return}
  if(!b){b=document.createElement('button');b.id='portableBtn';b.className='ghost';actions.insertBefore(b,actions.firstChild)}
  b.hidden=false;
  b.textContent=p.locked?t('解锁 U 盘密钥'):t('U 盘密码');
  b.onclick=()=>portablePrompt(p.locked?'unlock':'set');
}
function showOnboard(){$('onboardModal').classList.add('on');focusModal('onboardModal','.primary')}
function closeOnboard(openSettings){
  const m=$('onboardModal');if(m)m.classList.remove('on');
  releaseModalFocus();
  if(openSettings){showView('settings');setSettingsTab('model')}
}
function paletteCommands(){
  return [
    // Ctrl+K 是全局命令 / 跳转入口：「工作台直达」置顶；扩展与自动化不占设置导航的重复入口。
    {label:t('扩展与插件'),hint:t('技能 / 子代理 / MCP / 插件'),group:t('工作台直达'),run:()=>openSheet('extensions')},
    {label:t('定时任务与自动化'),hint:t('定时任务 / 目录守护'),group:t('工作台直达'),run:()=>openSheet('automation')},
    {label:t('新建会话'),hint:t('新会话'),group:t('快捷操作'),run:()=>newSession()},
    {label:t('对话'),hint:t('返回当前会话'),group:t('快捷操作'),run:()=>showView('chat')},
    {label:t('复制最后一条回答'),hint:t('不用鼠标选中'),group:t('快捷操作'),run:()=>copyLastAnswer()},
    {label:t('切换主题'),hint:t('浅色 / 深色'),group:t('快捷操作'),run:()=>cycleTheme()},
    {label:t('切换界面语言'),hint:t('中文 / English'),group:t('快捷操作'),run:()=>cycleLanguage()},
    {label:t('切换全屏'),hint:'F11',group:t('快捷操作'),run:()=>toggleFullscreen()},
    {label:t('快捷键帮助'),hint:t('? · 全部快捷键'),group:t('快捷操作'),run:()=>openShortcutHelp()},
    {label:t('工作区'),hint:t('文件 / Git'),group:t('工作台'),run:()=>openSettingsTab('workspace')},
    {label:t('资料库'),hint:t('导入 / 搜索 / @ 引用文档'),group:t('工作台'),run:()=>openSheet('knowledge')},
    {label:t('深度研究'),hint:t('搜索 / 核对 / 生成报告'),group:t('工作台'),run:()=>openResearchModal()},
    {label:t('会话归档与比较'),hint:t('恢复 / 导出 / 删除已归档会话'),group:t('工作台'),run:()=>openSettingsTab('sessions')},
    {label:t('跨会话记忆'),hint:t('用户级 / 项目级记忆管理'),group:t('工作台'),run:()=>openSettingsTab('memory')},
    {label:t('用量与成本'),hint:t('token / 工具耗时'),group:t('工作台'),run:()=>openToolSheet('usage')},
    {label:t('远程指挥台'),hint:t('手机配对'),group:t('工作台'),run:()=>openSettingsTab('remote')},
    {label:t('浏览器自动化'),hint:t('内网抓取 / 登录态 / 白名单'),group:t('工作台'),run:()=>openSettingsTab('browser')},
    {label:t('设置 · 模型与端点'),hint:t('端点 / Key / 模型'),group:t('系统设置'),run:()=>openSettingsTab('model')},
    {label:t('设置 · 模式与偏好'),hint:t('温度 / 思考强度 / 运行模式'),group:t('系统设置'),run:()=>openSettingsTab('prefs')},
    {label:t('设置 · 外观与交互'),hint:t('主题 / 字号'),group:t('系统设置'),run:()=>openSettingsTab('look')},
    {label:t('设置 · 权限与执行'),hint:t('审批 / 沙箱 / 钩子'),group:t('系统设置'),run:()=>openSettingsTab('perm')},
    {label:t('设置 · 网络与通知'),hint:t('代理 / 证书 / 通知 / 更新'),group:t('系统设置'),run:()=>openSettingsTab('network')},
    {label:t('设置 · 预算与单价'),hint:t('价格 / 预算'),group:t('系统设置'),run:()=>openSettingsTab('budget')},
    {label:t('自检与诊断'),hint:t('离线自检 / 关于 / 工具'),group:t('系统设置'),run:()=>openSettingsTab('diagnostics')}
  ];
}
function openPalette(){
  paletteOpen=true;$('palette').hidden=false;$('paletteInput').value='';
  paletteIndex=0;
  renderPalette('');focusModal('palette','#paletteInput');
}
function closePalette(){if(!paletteOpen)return;paletteOpen=false;$('palette').hidden=true;releaseModalFocus()}
function renderPalette(q){
  const needle=String(q||'').toLowerCase(); const all=paletteCommands();
  paletteItems=all.filter(x=>!needle||x.label.toLowerCase().includes(needle)||String(x.hint||'').toLowerCase().includes(needle));
  if(!paletteItems.length)paletteItems=all.slice(0,8);
  paletteIndex=Math.min(paletteIndex,Math.max(0,paletteItems.length-1));
  if(!needle){
    // 空搜索词时按分组渲染标题；索引仍按 paletteItems 顺序，键盘上下移动不受影响。
    let last='',html='';
    paletteItems.forEach((x,i)=>{
      if(x.group&&x.group!==last){html+=`<div class="palette-group">${esc(x.group)}</div>`;last=x.group}
      html+=`<button class="pitem ${i===paletteIndex?'sel':''}" data-onmouseenter="paletteHover(${i})" data-onclick="runPalette(${i})"><span>${esc(x.label)}</span><small>${esc(x.hint||'')}</small></button>`;
    });
    $('paletteList').innerHTML=html;
  }else{
    $('paletteList').innerHTML=paletteItems.map((x,i)=>`<button class="pitem ${i===paletteIndex?'sel':''}" data-onmouseenter="paletteHover(${i})" data-onclick="runPalette(${i})"><span>${esc(x.label)}</span><small>${esc(x.hint||'')}</small></button>`).join('');
  }
}
function syncPaletteSel(scrollInto){
  const list=$('paletteList');if(!list)return;
  const items=list.querySelectorAll('.pitem');
  for(let i=0;i<items.length;i++){
    const on=i===paletteIndex;
    items[i].classList.toggle('sel',on);
    if(on&&scrollInto){try{items[i].scrollIntoView({block:'nearest'})}catch(e){}}
  }
}
function paletteHover(i){if(i===paletteIndex)return;paletteIndex=i;syncPaletteSel(false)}
function paletteMove(d){if(!paletteItems.length)return;paletteIndex=(paletteIndex+d+paletteItems.length)%paletteItems.length;syncPaletteSel(true)}
function runPalette(i){const item=paletteItems[i];closePalette();if(item&&item.run)item.run()}
async function afterStartup(){
  ensurePortableControls();
  try{const ps=await window.portableStatus()||{};if(ps.mode&&ps.locked){portablePrompt('unlock');return}}catch(e){}
  if(!appSettings.onboarded)showOnboard();
}
document.addEventListener('keydown',e=>{
  if((e.ctrlKey||e.metaKey)&&String(e.key||'').toLowerCase()==='s'){
    e.preventDefault();
    if(currentView!=='settings'){showToast(t('设置页修改后会自动保存'));return}
    if(settingsDirty)flushSettingsAutoSave(true);else showToast(t('没有需要保存的修改'));
    return;
  }
  const keyTag=String((e.target&&e.target.tagName)||'').toLowerCase();
  const typingTarget=['input','textarea','select'].indexOf(keyTag)>=0||!!(e.target&&e.target.isContentEditable);
  if(e.key==='?'&&!typingTarget&&!e.ctrlKey&&!e.metaKey&&!e.altKey){e.preventDefault();openShortcutHelp();return}
  if((e.ctrlKey||e.metaKey)&&String(e.key||'').toLowerCase()==='k'){e.preventDefault();if(paletteOpen)closePalette();else openPalette();return}
  if((e.ctrlKey||e.metaKey)&&String(e.key||'').toLowerCase()==='n'&&!paletteOpen&&!document.querySelector('.modal.on')){e.preventDefault();newSession();return}
  if((e.ctrlKey||e.metaKey)&&String(e.key||'').toLowerCase()==='f'&&currentView==='chat'){e.preventDefault();openChatFind();return}
  if(e.key==='F11'){e.preventDefault();toggleFullscreen();return}
  if(e.key==='Escape'&&$('chatFindBar')&&!$('chatFindBar').hidden){e.preventDefault();closeChatFind();return}
  if(paletteOpen){
    if(e.key==='Escape'){e.preventDefault();closePalette()}
    else if(e.key==='ArrowDown'){e.preventDefault();paletteMove(1)}
    else if(e.key==='ArrowUp'){e.preventDefault();paletteMove(-1)}
    else if(e.key==='Enter'){e.preventDefault();runPalette(paletteIndex)}
  }else if(taskPanelOpen&&e.key==='Escape'){e.preventDefault();toggleTaskPanel(false)}
  else if(filePreviewOpen&&e.key==='Escape'){e.preventDefault();closeFilePreview()}
  else if($('researchModal').classList.contains('on')&&e.key==='Escape'){e.preventDefault();closeResearchModal()}
  else if($('researchReportModal').classList.contains('on')&&e.key==='Escape'){e.preventDefault();closeResearchReport()}
  else if($('agentModal').classList.contains('on')&&e.key==='Escape'){e.preventDefault();closeAgentModal()}
  else if($('kbModal').classList.contains('on')&&e.key==='Escape'){e.preventDefault();closeKbDoc()}
  else if($('shortcutModal')&&$('shortcutModal').classList.contains('on')&&e.key==='Escape'){e.preventDefault();closeShortcutHelp()}
  else if($('runModal').classList.contains('on')&&e.key==='Escape'){e.preventDefault();closeTaskRun()}
  else if($('confirmModal')&&$('confirmModal').classList.contains('on')&&e.key==='Escape'){e.preventDefault();closeConfirmModal(false)}
  else if($('providerModal')&&$('providerModal').classList.contains('on')){
    if(e.key==='Escape'){e.preventDefault();closeProviderModal()}
    else if(e.key==='Enter'){e.preventDefault();submitProviderModal()}
  }
  else if($('attachMenu')&&!$('attachMenu').hidden&&e.key==='Escape'){e.preventDefault();closeAttachMenu()}
  else if($('groupMenu')&&!$('groupMenu').hidden&&e.key==='Escape'){e.preventDefault();closeGroupMenu()}
  else if($('runtimeMenu')&&!$('runtimeMenu').hidden&&e.key==='Escape'){e.preventDefault();closeRuntimeMenu()}
  else if($('permMenu')&&!$('permMenu').hidden&&e.key==='Escape'){e.preventDefault();closePermMenu()}
  else if($('workspaceModal').classList.contains('on')){
    if(e.key==='Escape'){e.preventDefault();closeWorkspaceManager()}
    else if(e.key==='Enter'){e.preventDefault();saveWorkspaceGroup()}
  }else if($('groupModal').classList.contains('on')){
    if(e.key==='Escape'){e.preventDefault();closeGroup()}
    else if(e.key==='Enter'){e.preventDefault();submitGroup()}
  }else if(noticePopOpen&&e.key==='Escape'){e.preventDefault();closeNotices()}
  else if($('pwdModal').classList.contains('on')){
    if(e.key==='Escape'){e.preventDefault();hidePortable()}
    else if(e.key==='Enter'){e.preventDefault();submitPortable()}
  }else if($('onboardModal').classList.contains('on')&&e.key==='Escape'){e.preventDefault();closeOnboard(false)}
  else if($('imgPreviewModal')&&$('imgPreviewModal').classList.contains('on')&&e.key==='Escape'){e.preventDefault();closeImgPreview()}
  else if(sheetOpen()&&e.key==='Escape'){e.preventDefault();closeSheet()}
  else if(editingUserIdx>=0&&e.key==='Escape'){e.preventDefault();cancelEditResend()}
},true);
$('paletteInput').addEventListener('input',e=>renderPalette(e.target.value));
document.addEventListener('click',e=>{if(paletteOpen&&!e.target.closest('.palette-box'))closePalette()});
document.addEventListener('click',e=>{if(noticePopOpen&&!e.target.closest('#noticePop')&&!e.target.closest('#bellBtn'))closeNotices()});
document.addEventListener('click',e=>{const m=$('attachMenu');if(m&&!m.hidden&&!e.target.closest('#attachMenu')&&!e.target.closest('#attachBtn'))closeAttachMenu()});
document.addEventListener('click',e=>{const m=$('groupMenu');if(m&&!m.hidden&&!e.target.closest('#groupMenu')&&!e.target.closest('#groupChip'))closeGroupMenu()});
document.addEventListener('click',e=>{const m=$('permMenu');if(m&&!m.hidden&&!e.target.closest('#permMenu')&&!e.target.closest('#permChip'))closePermMenu()});
document.addEventListener('click',e=>{if(taskPanelOpen&&!e.target.closest('#taskPanel')&&!e.target.closest('#taskBtn'))toggleTaskPanel(false)});
document.addEventListener('click',e=>{if(assistOpen()&&!e.target.closest('#assistPanel')&&!e.target.closest('#inputWrap'))closeAssist()});
const _sendMsg=sendMsg;
sendMsg=async function(){
  const text=input.value.trim();
  if(!text&&!attachments.length&&!mentions.length)return;
  if(!attachments.length&&text.startsWith('/')){
    try{
      const r=await window.slash(text)||{};
      recordSentPrompt(text);
      input.value='';autoGrowInput();clearMentions();closeAssist();
      if(r.send){input.value=r.send;return _sendMsg()}
      if(r.action==='new'){showView('chat');await newSession();return}
      if(r.action&&r.action.startsWith('perm:')){
        const mode=r.action.slice(5)||'ask';
        if(appSettings)appSettings.perm_mode=mode;
        applyPermChip();
        const sel=$('s_permmode');if(sel)sel.value=mode;
        if(r.text){addMsg('WIN7 Harness',r.text);setStatus('')}
        return;
      }
      if(r.action==='goal'){
        setBusy(true);setStatus(t('目标收敛中…'));
        if(r.text)addMsg('WIN7 Harness',r.text);
        refreshTaskBoard();
        return;
      }
      if(r.action&&r.action.startsWith('settings:')){openSettingsTab(r.action.slice(9)||'model');return}
      if(r.text){addMsg('WIN7 Harness',r.text);setStatus('');return}
    }catch(e){addMsg('WIN7 Harness',t('命令执行失败：')+e,'error')}
    return;
  }
  if(!appState.ready){showView('settings');setSettingsTab('model');showToast(t('还没配置模型，先填端点和 API Key'));focusFirstMissing();return}
  return _sendMsg();
};
// 未配置时把人直接放到第一个还空着的必填框上：少一次点击、少一次找。
function focusFirstMissing(){
  setTimeout(()=>{
    const base=$('s_base'),model=$('s_model'),key=$('s_key');
    const target=(base&&!base.value.trim())?base:((model&&!model.value.trim())?model:(key||base));
    if(!target)return;
    try{target.focus();if(target.select)target.select()}catch(e){}
  },60);
}
// ── 新会话空态：活跃度热力图（数据来自 usageOverview('year')） ──
// 默认收起态只渲染一行统计 + 最近 7 日迷你格；点「展开」才生成全年网格，
// 收起时清空全年节点，避免 52×7 个 span 常驻 32 位地址空间与软渲染重排。
function heroCollapsedNow(){return heroActCollapsed}
function applyHeroCollapsed(){
  const card=$('heroActivity');if(!card)return;
  const on=heroCollapsedNow();
  card.classList.toggle('is-collapsed',on);
  const btn=$('heroActToggle');
  if(btn){btn.textContent=on?t('展开'):t('收起');btn.title=on?t('展开全年热力图'):t('收起全年热力图')}
}
function toggleHeroActivity(){
  const wasCollapsed=heroActCollapsed;
  heroActCollapsed=!heroActCollapsed;
  lsSet('win7h.hero.act.collapsed',heroActCollapsed?'1':'0');
  anchorHeroOnExpand(wasCollapsed);
  applyHeroCollapsed();
  renderHeroActivity();
}
// 展开热力图时把欢迎组锚定在当前位置（记录为顶部外边距），让它向下生长而不是整体上移。
// 收起时清除锚点，恢复垂直居中。
function anchorHeroOnExpand(wasCollapsed){
  const hero=$('emptyHero'),wrap=$('chatWrap');
  if(!hero||!wrap)return;
  if(wasCollapsed&&!heroActCollapsed&&!hero.dataset.anchorTop){
    const wr=wrap.getBoundingClientRect(),hr=hero.getBoundingClientRect();
    hero.dataset.anchorTop='1';
    // top:-24px 是视觉偏移：锚定时归零，用 margin-top 精确复刻当前视觉位置。
    hero.style.top='0';
    hero.style.marginTop=Math.max(0,Math.round(hr.top-wr.top+wrap.scrollTop))+'px';
    hero.style.marginBottom='auto';
  }else if(heroActCollapsed&&hero.dataset.anchorTop){
    delete hero.dataset.anchorTop;
    hero.style.top='';
    hero.style.marginTop='';
    hero.style.marginBottom='';
  }
}
async function refreshHeroActivity(force){
  const card=$('heroActivity');if(!card)return;
  if(!force&&heroCache&&(Date.now()-heroCacheAt)<30000){renderHeroActivity();return}
  if(heroLoading)return;
  heroLoading=true;
  try{
    heroCache=await window.usageOverview('year','all')||null;
    heroCacheAt=Date.now();
    renderHeroActivity();
  }catch(e){}
  finally{heroLoading=false}
}
function heroDayKey(dt){return dt.getFullYear()+'-'+String(dt.getMonth()+1).padStart(2,'0')+'-'+String(dt.getDate()).padStart(2,'0')}
function heroLevel(v,maxV){
  if(!(v>0)||!(maxV>0))return 0;
  const r=v/maxV;return r>=0.75?4:(r>=0.4?3:(r>=0.15?2:1))
}
function renderHeroActivity(){
  const card=$('heroActivity'),grid=$('heroGrid'),months=$('heroMonths'),mini=$('heroMini'),sum=$('heroSummary');
  if(!card||!grid||!months||!mini||!sum)return;
  if(!heroCache){card.hidden=true;applyHeroCollapsed();return}
  card.hidden=false;
  applyHeroCollapsed();
  const ov=heroCache;
  const year=ov.year||new Date().getFullYear();
  const yearPrefix=year+'-';
  const dayMap={};
  // 只统计当年数据：days 聚合不受时间窗过滤，可能含往年记录。
  for(const d of (ov.days||[]))if(String(d.key||'').indexOf(yearPrefix)===0)dayMap[d.key]={s:d.sessions||0,t:d.tokens||0};
  let maxV=0;
  for(const k in dayMap){const v=dayMap[k].s;if(v>maxV)maxV=v}
  // 收起态：一行统计（本周一至今天）+ 最近 7 日迷你格（仅 7 个节点，全年网格不生成）
  const today=new Date(),cells7=[];
  let weekS=0,weekT=0;
  const weekStartOffset=(today.getDay()+6)%7;
  for(let i=weekStartOffset;i>=0;i--){
    const dt=new Date(today.getFullYear(),today.getMonth(),today.getDate()-i);
    const d=dayMap[heroDayKey(dt)];
    if(d){weekS+=d.s;weekT+=d.t}
  }
  for(let i=6;i>=0;i--){
    const dt=new Date(today.getFullYear(),today.getMonth(),today.getDate()-i);
    const key=heroDayKey(dt),d=dayMap[key],v=d?d.s:0,tok=d?d.t:0;
    cells7.push('<span class="hero-cell h'+heroLevel(v,maxV)+'" title="'+esc(t('{d} · {n} 个会话 · {m} tokens',{d:key,n:v,m:fmtNum(tok)}))+'"></span>');
  }
  mini.innerHTML=cells7.join('');
  sum.textContent=t('本周 {n} 个会话 · {m} tokens',{n:weekS,m:fmtNum(weekT)});
  if(heroCollapsedNow()){
    grid.innerHTML='';months.textContent='';months.style.gridTemplateColumns='';
    return
  }
  // 展开态：全年 52~53 周 × 7 天蓝阶网格 + 月份轴；网格按周一为每周第一行，首列补齐 1 月 1 日前空位。
  const jan1=new Date(year,0,1);
  const startOffset=(jan1.getDay()+6)%7;
  const start=new Date(year,0,1-startOffset);
  const totalCols=Math.ceil((startOffset+Math.round((new Date(year,11,31)-jan1)/86400000)+1)/7);
  const cells=[];
  const monthWeek=new Array(12).fill(-1);
  for(let w=0;w<totalCols;w++){
    for(let dow=0;dow<7;dow++){
      const dt=new Date(start.getFullYear(),start.getMonth(),start.getDate()+w*7+dow);
      if(dt.getFullYear()!==year){cells.push('<span class="hero-cell out"></span>');continue}
      const key=heroDayKey(dt);
      if(monthWeek[dt.getMonth()]<0&&dt.getDate()<=7)monthWeek[dt.getMonth()]=w;
      const d=dayMap[key],v=d?d.s:0,tok=d?d.t:0;
      cells.push('<span class="hero-cell h'+heroLevel(v,maxV)+'" title="'+esc(t('{d} · {n} 个会话 · {m} tokens',{d:key,n:v,m:fmtNum(tok)}))+'"></span>');
    }
  }
  grid.innerHTML=cells.join('');
  months.textContent='';
  for(let m=0;m<12;m++){
    const w=monthWeek[m];
    if(w<0)continue;
    const lab=document.createElement('span');
    lab.className='hero-month';
    lab.textContent=isEnLang()?['Jan','Feb','Mar','Apr','May','Jun','Jul','Aug','Sep','Oct','Nov','Dec'][m]:((m+1)+'月');
    lab.style.gridColumn=String(w+1);
    months.appendChild(lab);
  }
  months.style.gridTemplateColumns='repeat('+totalCols+', 9px)';
}

// Ctrl+B：切换侧栏收起/展开（设置页侧栏本就隐藏，不响应避免误触）。
document.addEventListener('keydown',e=>{
  if((e.ctrlKey||e.metaKey)&&String(e.key||'').toLowerCase()==='b'){
    if(currentView==='settings')return;
    e.preventDefault();
    if(innerWidth<=760)toggleSide(!sideOpen);else toggleSideCollapsed();
  }
});
document.addEventListener('click',e=>{const m=$('runtimeMenu');if(m&&!m.hidden&&!e.target.closest('#runtimeMenu')&&!e.target.closest('#runtimeChip'))closeRuntimeMenu()});
init().then(afterStartup);

function filterSettingsNav(){
  const q=(($('settingsNavFilter')&&$('settingsNavFilter').value)||'').toLowerCase().trim();
  document.querySelectorAll('#settingsNav .snav-group').forEach(grp=>{
    let vis=0;
    grp.querySelectorAll('.snavitem').forEach(btn=>{
      const ok=!q||String(btn.textContent||'').toLowerCase().includes(q);
      btn.hidden=!ok;
      if(ok)vis++;
    });
    grp.hidden=vis===0;
  });
}

function onSessionSearchKeydown(e){
  if(e&&e.key==='Enter'&&!e.isComposing){e.preventDefault();searchSessionsUI()}
}
function onSessionSearchInput(){
  renderSessions();
  const q=(($('sessionSearch')&&$('sessionSearch').value)||'').trim();
  const box=$('sessionSearchResults');
  if(!q&&box){box.hidden=true;box.innerHTML=''}
}

async function searchSessionsUI(){
  const q=(($('sessionSearch')&&$('sessionSearch').value)||'').trim();
  const box=$('sessionSearchResults');
  if(!box)return;
  if(!q){box.hidden=true;box.innerHTML='';showToast(t('请先输入搜索关键词'));return}
  box.hidden=false;box.innerHTML='<div class="ssr-item"><div class="ssr-snip">'+esc(t('正在全文搜索…'))+'</div></div>';
  try{
    const list=await window.searchSessions(q)||[];
    if(!list.length){box.innerHTML='<div class="ssr-item"><div class="ssr-snip">'+esc(t('没有匹配的会话内容'))+'</div></div>';return}
    box.innerHTML=list.map(it=>`<button type="button" class="ssr-item" data-onclick="pickSearchSession('${esc(it.id)}')"><div class="ssr-title"><span>${esc(it.title||t('新会话'))}</span><small>${esc(t('{n} 处',{n:it.hits||1}))}</small></div><div class="ssr-snip">${esc(it.snippet||'')}</div></button>`).join('');
  }catch(e){box.innerHTML='<div class="ssr-item"><div class="ssr-snip">'+esc(t('搜索失败：'))+esc(e)+'</div></div>'}
}

function pickSearchSession(id){
  const box=$('sessionSearchResults');
  if(box){box.hidden=true;box.innerHTML=''}
  selectSession(id);
}

let chatFindHits=[], chatFindCur=-1, chatFindTimer=null, chatFindCapped=false;
const CHAT_FIND_MAX_HITS=500;
function scheduleChatFind(){
  if(chatFindTimer){clearTimeout(chatFindTimer);chatFindTimer=null}
  const delay=(document.body&&document.body.classList.contains('vm-mode'))?240:150;
  chatFindTimer=setTimeout(()=>{chatFindTimer=null;runChatFind()},delay);
}
function onChatFindKeydown(e){
  if(!e||e.key!=='Enter'||e.isComposing)return;
  e.preventDefault();
  if(chatFindTimer){clearTimeout(chatFindTimer);chatFindTimer=null;runChatFind();return}
  stepChatFind(e.shiftKey?-1:1);
}
function openChatFind(){
  const bar=$('chatFindBar'), inp=$('chatFindInput');
  if(!bar||!inp)return;
  bar.hidden=false;inp.focus();inp.select();
  if(inp.value)runChatFind();
}
function closeChatFind(){
  if(chatFindTimer){clearTimeout(chatFindTimer);chatFindTimer=null}
  chatFindCapped=false;
  clearChatFindMarks();
  const bar=$('chatFindBar');if(bar)bar.hidden=true;
  if($('chatFindCount'))$('chatFindCount').textContent='';
}
function clearChatFindMarks(){
  chat.querySelectorAll('mark.chat-hit').forEach(m=>{
    const p=m.parentNode;if(!p)return;
    p.replaceChild(document.createTextNode(m.textContent),m);
    p.normalize();
  });
  chatFindHits=[];chatFindCur=-1;
}
function runChatFind(){
  if(chatFindTimer){clearTimeout(chatFindTimer);chatFindTimer=null}
  chatFindCapped=false;
  clearChatFindMarks();
  const q=(($('chatFindInput')&&$('chatFindInput').value)||'').trim();
  const cnt=$('chatFindCount');
  if(!q){if(cnt)cnt.textContent='';return}
  const lowQ=q.toLowerCase();
  const walker=document.createTreeWalker(chat,NodeFilter.SHOW_TEXT,{
    acceptNode(n){
      if(!n.nodeValue||!n.parentElement)return NodeFilter.FILTER_REJECT;
      const tag=n.parentElement.tagName;
      if(tag==='SCRIPT'||tag==='STYLE'||tag==='MARK')return NodeFilter.FILTER_REJECT;
      return n.nodeValue.toLowerCase().includes(lowQ)?NodeFilter.FILTER_ACCEPT:NodeFilter.FILTER_SKIP;
    }
  });
  const nodes=[];
  while(walker.nextNode())nodes.push(walker.currentNode);
  for(let ni=0;ni<nodes.length;ni++){
    if(chatFindHits.length>=CHAT_FIND_MAX_HITS){chatFindCapped=true;break}
    const node=nodes[ni];
    const text=node.nodeValue, low=text.toLowerCase();
    let idx=0, pos=low.indexOf(lowQ,idx);
    if(pos<0)continue;
    const frag=document.createDocumentFragment();
    while(pos>=0){
      if(chatFindHits.length>=CHAT_FIND_MAX_HITS){chatFindCapped=true;break}
      if(pos>idx)frag.appendChild(document.createTextNode(text.slice(idx,pos)));
      const mk=document.createElement('mark');mk.className='chat-hit';mk.textContent=text.slice(pos,pos+q.length);
      frag.appendChild(mk);chatFindHits.push(mk);
      idx=pos+q.length;pos=low.indexOf(lowQ,idx);
    }
    if(idx<text.length)frag.appendChild(document.createTextNode(text.slice(idx)));
    node.parentNode.replaceChild(frag,node);
  }
  if(chatFindHits.length){stepChatFind(1)}
  else if(cnt){cnt.textContent='0/0'}
}
function stepChatFind(delta){
  if(!chatFindHits.length){if($('chatFindCount'))$('chatFindCount').textContent='0/0';return}
  if(chatFindCur>=0&&chatFindHits[chatFindCur])chatFindHits[chatFindCur].classList.remove('cur');
  chatFindCur=(chatFindCur+delta+chatFindHits.length)%chatFindHits.length;
  const cur=chatFindHits[chatFindCur];
  cur.classList.add('cur');
  try{cur.scrollIntoView({block:'center',behavior:'auto'})}catch(e){}
  if($('chatFindCount'))$('chatFindCount').textContent=(chatFindCur+1)+'/'+chatFindHits.length+(chatFindCapped?'+':'');
}
