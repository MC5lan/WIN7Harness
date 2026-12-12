package browser

import (
	"fmt"
	"strings"
)

// Rect 描述元素在视口内的边界框（逻辑像素）。
type Rect struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// ElementInfo 描述一个已编号的可交互页面元素。
type ElementInfo struct {
	ID     int    `json:"id"`
	Tag    string `json:"tag"`
	Type   string `json:"type,omitempty"`
	Role   string `json:"role,omitempty"`
	Name   string `json:"name,omitempty"`
	TestID string `json:"testid,omitempty"`
	Stable string `json:"stable,omitempty"`
	// IsFrame/HasShadow 表示该元素只是 iframe/嵌入对象或 shadow host（含 closed root）。
	// 对这类元素的 click，坐标命中会落入内部控件，只读守卫据此 fail closed。
	IsFrame      bool     `json:"is_frame,omitempty"`
	HasShadow    bool     `json:"has_shadow,omitempty"`
	Label        string   `json:"label,omitempty"`
	Value        string   `json:"value,omitempty"`
	Options      []string `json:"options,omitempty"`
	Href         string   `json:"href,omitempty"`
	FramePath    string   `json:"frame_path,omitempty"`
	InSearchForm bool     `json:"in_search_form,omitempty"`
	InModal      bool     `json:"in_modal,omitempty"`
	IsPagination bool     `json:"is_pagination,omitempty"`
	Disabled     bool     `json:"disabled,omitempty"`
	Rect         Rect     `json:"rect"`
}

// TableData 描述从 DOM 中提取的结构化表格。
type TableData struct {
	Caption   string     `json:"caption,omitempty"`
	FramePath string     `json:"frame_path,omitempty"`
	Headers   []string   `json:"headers,omitempty"`
	Rows      [][]string `json:"rows,omitempty"`
}

// PageSnapshot 是当前网页的结构化纯文本快照。
type PageSnapshot struct {
	URL           string        `json:"url"`
	Title         string        `json:"title"`
	ScrollY       float64       `json:"scroll_y"`
	ScrollHeight  float64       `json:"scroll_height"`
	ViewportH     float64       `json:"viewport_h"`
	FramesCount   int           `json:"frames_count"`
	LoginDetected bool          `json:"login_detected"`
	LoginReason   string        `json:"login_reason,omitempty"`
	Text          string        `json:"text"`
	Tables        []TableData   `json:"tables"`
	Elements      []ElementInfo `json:"elements"`
	TotalElements int           `json:"total_elements"`
}

// ObserveOptions 控制页面快照的输出内容与字数预算。
type ObserveOptions struct {
	IncludeText     bool
	IncludeTables   bool
	IncludeElements bool
	MaxChars        int
}

// IsMutatingElement 判断页面控件是否属于“提交/修改/删除/审批”等写操作控件。
// 明确查询/搜索/筛选/翻页类控件会优先豁免，确保只读抓取模式能正常筛选与翻页。
func IsMutatingElement(el ElementInfo) bool {
	tag := strings.ToLower(strings.TrimSpace(el.Tag))
	typ := strings.ToLower(strings.TrimSpace(el.Type))
	label := strings.ToLower(strings.TrimSpace(el.Label))

	// 1. 明确只读导航/查询/翻页关键词豁免（除非是 type=file 等危险控件）
	if typ != "file" && !isExplicitWriteKeyword(label) {
		for _, kw := range safeReadKeywords {
			if strings.Contains(label, kw) {
				return false
			}
		}
	}
	// 1b. 无宾语的纯弹窗关闭/取消/日期确定按钮豁免（保留“关闭 Bug”“确认提交”等带宾语写操作拦截）
	if typ != "file" && isBenignDismissOrConfirm(label, el.InSearchForm || el.InModal) {
		return false
	}

	// 2. 控件类型直接判定
	if typ == "file" || typ == "reset" {
		return true
	}
	// type=image 与 submit 一样会提交表单；空 label/alt 时不能靠关键词兜底。
	if (typ == "submit" || typ == "image") && !el.InSearchForm {
		return true
	}

	// 3. 文本输入框/下拉框本身不是提交动作（在 readonly 下允许填筛选条件），
	// 除非是密码框或明确写操作按钮。
	if (tag == "input" && typ != "submit" && typ != "button" && typ != "image") || tag == "select" || tag == "textarea" {
		return false
	}

	// 4. 按钮/链接/菜单项上的写操作关键词
	return isExplicitWriteKeyword(label)
}

func isBenignDismissOrConfirm(label string, inSearchOrModal bool) bool {
	if label == "" {
		return false
	}
	switch label {
	case "关闭", "关闭弹窗", "关闭提示", "知道了", "我知道了", "取消", "返回",
		"close", "cancel", "dismiss", "back":
		return true
	case "确定", "ok":
		return inSearchOrModal
	}
	return false
}

func isExplicitWriteKeyword(label string) bool {
	if label == "" {
		return false
	}
	for _, kw := range mutatingKeywords {
		if strings.Contains(label, kw) {
			return true
		}
	}
	return false
}

var safeReadKeywords = []string{
	"查询", "搜索", "检索", "筛选", "过滤", "重置筛选", "刷新",
	"上一页", "下一页", "首页", "末页", "跳转", "展开", "收起", "查看", "详情",
	"search", "query", "filter", "refresh", "prev", "next", "detail", "view",
}

var mutatingKeywords = []string{
	"提交", "保存", "删除", "移除", "清空", "销毁", "作废", "关闭",
	"审批", "通过", "驳回", "拒绝", "同意", "退回", "指派", "转交",
	"发布", "新建", "创建", "添加", "修改", "更新", "编辑", "确认",
	"发送", "回复", "评论", "上传", "导入", "归档", "撤销",
	"submit", "save", "delete", "remove", "clear", "destroy", "close",
	"approve", "reject", "assign", "publish", "create", "update", "edit",
	"confirm", "send", "reply", "comment", "upload", "import", "archive",
}

// FormatSnapshot 把 PageSnapshot 格式化为纯文本模型易读、省 Token 的文本。
func FormatSnapshot(s *PageSnapshot, opt ObserveOptions) string {
	if s == nil {
		return ""
	}
	maxChars := opt.MaxChars
	if maxChars <= 0 {
		maxChars = 12000
	}

	var b strings.Builder
	fmt.Fprintf(&b, "标题: %s\nURL: %s\n", fallbackText(s.Title, "（无标题）"), s.URL)
	if s.FramesCount > 0 {
		fmt.Fprintf(&b, "同源 iframe: %d 个（已自动穿透提取内容）\n", s.FramesCount)
	}
	if s.LoginDetected {
		fmt.Fprintf(&b, "【登录态提醒】检测到疑似登录页/SSO 跳转（%s）。若内网登录态已过期，请停止继续尝试并提示用户在「设置 → 浏览器自动化」重新登录。\n", fallbackText(s.LoginReason, "需要登录"))
	}
	if s.ScrollHeight > 0 && s.ViewportH > 0 {
		pct := int(((s.ScrollY + s.ViewportH) / s.ScrollHeight) * 100)
		if pct > 100 {
			pct = 100
		}
		fmt.Fprintf(&b, "滚动进度: %d%% (y=%.0f / total=%.0f)\n", pct, s.ScrollY, s.ScrollHeight)
	}

	if opt.IncludeElements && len(s.Elements) > 0 {
		b.WriteString("\n### 可交互元素（用 browser_act 的 element 编号操作）\n")
		if s.TotalElements > len(s.Elements) {
			fmt.Fprintf(&b, "（共 %d 个，已展示前 %d 个视口优先控件）\n", s.TotalElements, len(s.Elements))
		}
		for _, el := range s.Elements {
			b.WriteString(formatElementLine(el))
			b.WriteByte('\n')
		}
	}

	if opt.IncludeTables && len(s.Tables) > 0 {
		b.WriteString("\n### 页面表格\n")
		for idx, tbl := range s.Tables {
			fmt.Fprintf(&b, "#### 表格 %d", idx+1)
			if tbl.Caption != "" {
				fmt.Fprintf(&b, "：%s", tbl.Caption)
			}
			if tbl.FramePath != "" {
				fmt.Fprintf(&b, " [iframe:%s]", tbl.FramePath)
			}
			b.WriteByte('\n')
			b.WriteString(formatMarkdownTable(tbl))
			b.WriteByte('\n')
		}
	}

	if opt.IncludeText && strings.TrimSpace(s.Text) != "" {
		b.WriteString("\n### 页面正文\n")
		b.WriteString(strings.TrimSpace(s.Text))
		b.WriteByte('\n')
	}

	return clipRunes(b.String(), maxChars)
}

func formatElementLine(el ElementInfo) string {
	kind := el.Tag
	if el.Type != "" {
		kind += ":" + el.Type
	} else if el.Role != "" {
		kind += ":" + el.Role
	}
	var parts []string
	parts = append(parts, fmt.Sprintf("[%d] <%s>", el.ID, kind))
	if el.Label != "" {
		parts = append(parts, fmt.Sprintf("%q", clipRunes(el.Label, 60)))
	}
	if el.Value != "" {
		parts = append(parts, fmt.Sprintf("当前值=%q", clipRunes(el.Value, 40)))
	}
	if len(el.Options) > 0 {
		opts := el.Options
		if len(opts) > 8 {
			opts = append(append([]string(nil), opts[:8]...), "…")
		}
		parts = append(parts, "选项=["+strings.Join(opts, ", ")+"]")
	}
	if el.Href != "" && len(el.Href) < 120 {
		parts = append(parts, "href="+el.Href)
	}
	// SPEC-026：有值才输出，避免 observe 输出无谓变长。
	if el.Role != "" {
		parts = append(parts, "role="+el.Role)
	}
	if el.Name != "" {
		parts = append(parts, "name="+clipRunes(el.Name, 40))
	}
	if el.TestID != "" {
		parts = append(parts, "testid="+el.TestID)
	}
	if el.FramePath != "" {
		parts = append(parts, "[iframe:"+el.FramePath+"]")
	}
	if el.Disabled {
		parts = append(parts, "(禁用)")
	}
	if IsMutatingElement(el) {
		parts = append(parts, "[写/提交类]")
	}
	return strings.Join(parts, " ")
}

func formatMarkdownTable(t TableData) string {
	cols := len(t.Headers)
	for _, r := range t.Rows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	if cols == 0 {
		return ""
	}
	headers := make([]string, cols)
	for i := 0; i < cols; i++ {
		if i < len(t.Headers) && strings.TrimSpace(t.Headers[i]) != "" {
			headers[i] = cleanCell(t.Headers[i])
		} else {
			headers[i] = fmt.Sprintf("列%d", i+1)
		}
	}
	var b strings.Builder
	b.WriteString("| " + strings.Join(headers, " | ") + " |\n")
	sep := make([]string, cols)
	for i := range sep {
		sep[i] = "---"
	}
	b.WriteString("| " + strings.Join(sep, " | ") + " |\n")
	for _, r := range t.Rows {
		cells := make([]string, cols)
		for i := 0; i < cols; i++ {
			if i < len(r) {
				cells[i] = cleanCell(r[i])
			}
		}
		b.WriteString("| " + strings.Join(cells, " | ") + " |\n")
	}
	return b.String()
}

func cleanCell(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "|", "\\|")
	return clipRunes(strings.Join(strings.Fields(s), " "), 120)
}

func fallbackText(s, def string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return def
	}
	return s
}

func clipRunes(s string, max int) string {
	if max <= 0 {
		return s
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + fmt.Sprintf("\n…（已截断，原文共 %d 字）", len(r))
}

// snapshotJS 是兼容 Chromium 109 的纯文本 DOM + 同源 iframe + 分体表格 + 交互元素编号提取脚本。
const snapshotJS = `(function(){
  function vis(el, win){
    if(!el||el.nodeType!==1)return false;
    var st=win.getComputedStyle(el);
    if(!st||st.display==='none'||st.visibility==='hidden'||parseFloat(st.opacity)===0)return false;
    var r=el.getBoundingClientRect();
    return r.width>1&&r.height>1;
  }
  function norm(s){return String(s||'').replace(/\s+/g,' ').trim();}
  function clip(s,n){s=norm(s);return s.length>n?s.slice(0,n)+'…':s;}
  function labelOf(el, doc){
    var lbl=el.getAttribute('aria-label')||el.getAttribute('title')||'';
    if(!lbl&&el.id&&doc){
      try{
        var l=doc.querySelector('label[for="'+CSS.escape(el.id)+'"]');
        if(l)lbl=l.innerText||l.textContent||'';
      }catch(e){}
    }
    if(!lbl&&el.closest){
      var p=el.closest('label');
      if(p)lbl=p.innerText||p.textContent||'';
    }
    if(!lbl)lbl=el.getAttribute('placeholder')||'';
    if(!lbl){
      var tag=(el.tagName||'').toLowerCase();
      if(tag==='input'){
        var tp=(el.type||'').toLowerCase();
        if(tp==='button'||tp==='submit'||tp==='reset')lbl=el.value||'';
      }else{
        lbl=el.innerText||el.textContent||'';
      }
    }
    return clip(lbl,80);
  }
  function isSearchForm(el){
    var f=el.closest?el.closest('form'):null;
    if(!f)return false;
    var act=(f.getAttribute('action')||'').toLowerCase();
    var m=(f.getAttribute('method')||'get').toLowerCase();
    var cls=((f.className||'')+' '+(f.id||'')).toLowerCase();
    if(m==='get'&&act.indexOf('delete')<0&&act.indexOf('save')<0&&act.indexOf('submit')<0)return true;
    return /search|query|filter|find/.test(cls)||/search|query|filter/.test(act);
  }
  function isInModal(el){
    if(!el||!el.closest)return false;
    return !!el.closest('dialog,[role="dialog"],.modal,.el-dialog,.ant-modal,.ivu-modal,.layui-layer,.el-picker-panel,.ant-picker-dropdown,.datepicker');
  }
  function roleOf(el){
    // 隐式角色以注入引擎为准（单一实现）；旧页面没有该 helper 时退回本地规则。
    if(window.__w7h_sel&&__w7h_sel.roleOf)return __w7h_sel.roleOf(el);
    var r=el.getAttribute('role');
    if(r)return String(r).toLowerCase();
    var tag=(el.tagName||'').toLowerCase();
    var tp=String(el.getAttribute('type')||'').toLowerCase();
    if(tag==='button')return 'button';
    if(tag==='a')return el.getAttribute('href')!==null?'link':'';
    if(tag==='img')return 'img';
    if(tag==='li')return 'listitem';
    if(tag==='table')return 'table';
    if(tag==='select')return 'combobox';
    if(tag==='textarea')return 'textbox';
    if(/^h[1-6]$/.test(tag))return 'heading';
    if(tag==='input'){
      if(tp==='checkbox')return 'checkbox';
      if(tp==='radio')return 'radio';
      if(tp==='button'||tp==='submit'||tp==='reset'||tp==='image')return 'button';
      if(tp==='search')return 'searchbox';
      if(tp==='range')return 'slider';
      return 'textbox';
    }
    return '';
  }
  function isPagOrFilter(lbl, el){
    var s=(lbl||'').toLowerCase();
    if(/上一页|下一页|首页|末页|查询|搜索|筛选|过滤|重置|导出|prev|next|search|query|filter|export/.test(s))return true;
    var cls=((el.className||'')+' '+(el.id||'')).toLowerCase();
    return /pag|pager|next|prev|search|filter|query|export/.test(cls);
  }

  var vh=window.innerHeight||800;
  var vw=window.innerWidth||1200;
  var cand=[];
  var rawTables=[];
  var textBlocks=[];
  var framesCount=0;
  var hasPasswordInput=false;

  // selectorFor 生成"在父文档内能重新定位该元素"的选择器（稳定 id > name > 结构路径）。
  function selectorFor(el){
    var id=el.getAttribute&&el.getAttribute('id');
    if(id)return '#'+(window.CSS&&CSS.escape?CSS.escape(id):id.replace(/([^\w-])/g,'\\$1'));
    var tag=(el.tagName||'iframe').toLowerCase();
    var name=el.getAttribute&&el.getAttribute('name');
    if(name)return tag+'[name="'+String(name).replace(/"/g,'\\"')+'"]';
    var p=el.parentElement;var idx=0;
    if(p){for(var i=0;i<p.children.length;i++){if(p.children[i].tagName===el.tagName){idx++;if(p.children[i]===el)break;}}}
    return tag+':nth-of-type('+idx+')';
  }

  function scanDoc(doc, win, framePath, offX, offY, depth, scope){
    if(!doc||!win||depth>3)return;
    try{
      var pw=doc.querySelectorAll('input[type="password"]');
      for(var pi=0;pi<pw.length;pi++){if(vis(pw[pi],win)){hasPasswordInput=true;break;}}
    }catch(e){}

    var sel='a[href],button,input,select,textarea,[role="button"],[role="link"],[role="tab"],[role="menuitem"],[onclick]';
    var nodes=[];
    try{nodes=Array.prototype.slice.call(doc.querySelectorAll(sel));}catch(e){}
    for(var i=0;i<nodes.length;i++){
      var el=nodes[i];
      if(!vis(el,win))continue;
      if((el.tagName||'').toLowerCase()==='input'&&(el.type||'').toLowerCase()==='hidden')continue;
      var r=el.getBoundingClientRect();
      var absX=r.left+offX, absY=r.top+offY;
      var inView=(absY+r.height>=0&&absY<=vh&&absX+r.width>=0&&absX<=vw);
      var lbl=labelOf(el,doc);
      var prio=isPagOrFilter(lbl,el);
      cand.push({el:el,doc:doc,r:r,absX:absX,absY:absY,offX:offX,offY:offY,inView:inView,prio:prio,framePath:framePath,scope:scope,lbl:lbl,idx:cand.length});
    }

    // 原生 table 提取
    try{
      var tNodes=doc.querySelectorAll('table');
      for(var ti=0;ti<tNodes.length&&rawTables.length<20;ti++){
        var t=tNodes[ti];
        if(!vis(t,win))continue;
        var cap='';
        var capEl=t.querySelector('caption');
        if(capEl)cap=clip(capEl.innerText||capEl.textContent||'',80);
        var headers=[];
        var rows=[];
        var trs=t.querySelectorAll('tr');
        for(var ri=0;ri<trs.length&&rows.length<200;ri++){
          var tr=trs[ri];
          var cells=tr.querySelectorAll('th,td');
          if(!cells.length)continue;
          var vals=[];
          var allTh=true;
          for(var ci=0;ci<cells.length;ci++){
            if((cells[ci].tagName||'').toLowerCase()!=='th')allTh=false;
            vals.push(clip(cells[ci].innerText||cells[ci].textContent||'',120));
          }
          if(ri===0&&allTh&&headers.length===0){headers=vals;}
          else{rows.push(vals);}
        }
        if(headers.length>0||rows.length>0){
          rawTables.push({caption:cap,frame_path:framePath,headers:headers,rows:rows});
        }
      }
    }catch(e){}

    // 现代前端 ARIA table/grid 提取
    try{
      var gNodes=doc.querySelectorAll('[role="table"],[role="grid"]');
      for(var gi=0;gi<gNodes.length&&rawTables.length<20;gi++){
        var g=gNodes[gi];
        if(!vis(g,win)||g.closest('table'))continue;
        var gHeaders=[];
        var gRows=[];
        var rNodes=g.querySelectorAll('[role="row"]');
        for(var gri=0;gri<rNodes.length&&gRows.length<200;gri++){
          var gr=rNodes[gri];
          var gCells=gr.querySelectorAll('[role="columnheader"],[role="gridcell"],[role="cell"]');
          if(!gCells.length)continue;
          var gVals=[];
          var gAllHdr=true;
          for(var gci=0;gci<gCells.length;gci++){
            if(gCells[gci].getAttribute('role')!=='columnheader')gAllHdr=false;
            gVals.push(clip(gCells[gci].innerText||gCells[gci].textContent||'',120));
          }
          if(gAllHdr&&gHeaders.length===0){gHeaders=gVals;}
          else{gRows.push(gVals);}
        }
        if(gHeaders.length>0||gRows.length>0){
          rawTables.push({caption:'',frame_path:framePath,headers:gHeaders,rows:gRows});
        }
      }
    }catch(e){}

    // 页面正文
    try{
      var rawText=doc.body?(doc.body.innerText||''):'';
      var lines=rawText.split(/\r?\n/);
      var cleanLines=[];
      for(var li=0;li<lines.length&&cleanLines.length<350;li++){
        var ln=norm(lines[li]);
        if(ln)cleanLines.push(ln);
      }
      var joined=cleanLines.join('\n');
      if(joined){
        textBlocks.push(framePath?('--- [iframe:'+framePath+'] ---\n'+joined):joined);
      }
    }catch(e){}

    // 递归穿透同源 iframe / frame
    try{
      var fNodes=doc.querySelectorAll('iframe,frame');
      for(var fi=0;fi<fNodes.length;fi++){
        var fr=fNodes[fi];
        try{
          var fDoc=fr.contentDocument||(fr.contentWindow&&fr.contentWindow.document);
          var fWin=fr.contentWindow;
          if(!fDoc||!fWin)continue;
          framesCount++;
          var frRect=fr.getBoundingClientRect();
          var fName=clip(fr.name||fr.id||('#'+framesCount),24);
          var nextPath=framePath?(framePath+'>'+fName):fName;
          var nextScope=(scope||[]).concat([{kind:'frame',selector:selectorFor(fr)}]);
          scanDoc(fDoc,fWin,nextPath,offX+frRect.left,offY+frRect.top,depth+1,nextScope);
        }catch(e){}
      }
    }catch(e){}
  }

  scanDoc(document,window,'',0,0,0,[]);

  // 合并固定表头分体表格（前表仅有 headers，后表仅有同列数 rows）
  var tables=[];
  for(var ti=0;ti<rawTables.length&&tables.length<12;ti++){
    var cur=rawTables[ti];
    if(cur.headers.length>0&&cur.rows.length===0&&ti+1<rawTables.length){
      var nxt=rawTables[ti+1];
      if(nxt.headers.length===0&&nxt.rows.length>0&&nxt.rows[0].length===cur.headers.length&&nxt.frame_path===cur.frame_path){
        tables.push({caption:cur.caption||nxt.caption,frame_path:cur.frame_path,headers:cur.headers,rows:nxt.rows});
        ti++;
        continue;
      }
    }
    tables.push(cur);
  }

  // 排序优先级：分页/查询/导出控件 > 视口内 > 视口外
  cand.sort(function(a,b){
    if(a.prio!==b.prio)return a.prio?-1:1;
    if(a.inView!==b.inView)return a.inView?-1:1;
    return a.idx-b.idx;
  });

  var maxEls=100;
  var kept=cand.slice(0,maxEls);
  var refMap={};
  var refMeta={};
  var elements=[];
  for(var j=0;j<kept.length;j++){
    var id=j+1;
    var item=kept[j];
    var el=item.el;
    refMap[id]=el;
    refMeta[id]={el:el,offX:item.offX,offY:item.offY,framePath:item.framePath,scope:item.scope||[]};
    var tag=(el.tagName||'').toLowerCase();
    var info={
      id:id,
      tag:tag,
      type:(tag==='input'||tag==='button')?(el.type||''):'',
      role:roleOf(el),
      name:item.lbl,
      testid:(el.getAttribute('data-testid')||''),
      stable:(window.__w7h_sel&&__w7h_sel.stableSelector)?__w7h_sel.stableSelector(el):'',
      label:item.lbl,
      frame_path:item.framePath,
      in_search_form:isSearchForm(el),
      in_modal:isInModal(el),
      is_pagination:item.prio,
      disabled:!!el.disabled,
      rect:{x:Math.round(item.absX),y:Math.round(item.absY),w:Math.round(item.r.width),h:Math.round(item.r.height)}
    };
    if(tag==='input'||tag==='textarea'){
      var tp=(el.type||'').toLowerCase();
      if(tp==='password'){info.value=el.value?'***':'';}
      else if(tp==='checkbox'||tp==='radio'){info.value=el.checked?'checked':'unchecked';}
      else if(tp!=='button'&&tp!=='submit'&&tp!=='reset'){info.value=clip(el.value||'',60);}
    }else if(tag==='select'){
      var opts=[];
      for(var oi=0;oi<el.options.length&&oi<20;oi++){
        opts.push(clip(el.options[oi].text||el.options[oi].value,30));
      }
      info.options=opts;
      if(el.selectedIndex>=0&&el.options[el.selectedIndex]){
        info.value=clip(el.options[el.selectedIndex].text||el.value,40);
      }
    }
    if(tag==='a'){
      var href=el.getAttribute('href')||'';
      if(href&&href.indexOf('javascript:')!==0)info.href=clip(href,120);
    }
    elements.push(info);
  }
  window.__w7h_els=refMap;
  window.__w7h_refs=refMeta;

  // 登录页检测
  var loginDetected=false, loginReason='';
  var lowURL=(location.href||'').toLowerCase();
  var lowTitle=(document.title||'').toLowerCase();
  if(hasPasswordInput){loginDetected=true;loginReason='页面包含密码输入框';}
  else if(/\/(login|signin|sso|cas\/login|auth\/login)/.test(lowURL)||/统一身份认证|用户登录|请登录|登录超时|会话已过期/.test(lowTitle)){
    loginDetected=true;loginReason='URL 或标题命中登录页特征';
  }

  return {
    url:location.href,
    title:document.title||'',
    scroll_y:window.scrollY||window.pageYOffset||0,
    scroll_height:document.documentElement?document.documentElement.scrollHeight:0,
    viewport_h:vh,
    frames_count:framesCount,
    login_detected:loginDetected,
    login_reason:loginReason,
    text:textBlocks.join('\n\n').slice(0,22000),
    tables:tables,
    elements:elements,
    total_elements:cand.length
  };
})()`

// setMarksJS 在页面上临时绘制/移除编号角标，供截图视觉定位使用。
func setMarksJS(show bool) string {
	if !show {
		return `(function(){var m=document.getElementById('__w7h_marks');if(m)m.remove();})()`
	}
	return `(function(){
  var old=document.getElementById('__w7h_marks');if(old)old.remove();
  var refs=window.__w7h_refs||{};
  var els=window.__w7h_els||{};
  var box=document.createElement('div');
  box.id='__w7h_marks';
  box.style.cssText='position:fixed;left:0;top:0;width:100%;height:100%;pointer-events:none;z-index:2147483647;';
  var keys=Object.keys(els);
  for(var i=0;i<keys.length;i++){
    var id=keys[i];
    var meta=refs[id];
    var el=(meta&&meta.el)||els[id];
    if(!el||!el.getBoundingClientRect)continue;
    var r=el.getBoundingClientRect();
    var ax=r.left+(meta?meta.offX:0), ay=r.top+(meta?meta.offY:0);
    if(r.width<2||r.height<2||ay+r.height<0||ay>window.innerHeight)continue;
    var tag=document.createElement('span');
    tag.textContent=id;
    tag.style.cssText='position:fixed;left:'+Math.max(0,Math.round(ax))+'px;top:'+Math.max(0,Math.round(ay))+'px;background:#d92b2b;color:#fff;font:bold 11px/14px monospace;padding:1px 3px;border-radius:3px;box-shadow:0 1px 2px rgba(0,0,0,.4);';
    box.appendChild(tag);
  }
  document.documentElement.appendChild(box);
})()`
}
