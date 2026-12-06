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
	ID           int      `json:"id"`
	Tag          string   `json:"tag"`
	Type         string   `json:"type,omitempty"`
	Role         string   `json:"role,omitempty"`
	Label        string   `json:"label,omitempty"`
	Value        string   `json:"value,omitempty"`
	Options      []string `json:"options,omitempty"`
	Href         string   `json:"href,omitempty"`
	InSearchForm bool     `json:"in_search_form,omitempty"`
	Disabled     bool     `json:"disabled,omitempty"`
	Rect         Rect     `json:"rect"`
}

// TableData 描述从 DOM 中提取的结构化表格。
type TableData struct {
	Caption string     `json:"caption,omitempty"`
	Headers []string   `json:"headers,omitempty"`
	Rows    [][]string `json:"rows,omitempty"`
}

// PageSnapshot 是当前网页的结构化纯文本快照。
type PageSnapshot struct {
	URL           string        `json:"url"`
	Title         string        `json:"title"`
	ScrollY       float64       `json:"scroll_y"`
	ScrollHeight  float64       `json:"scroll_height"`
	ViewportH     float64       `json:"viewport_h"`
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

	// 2. 控件类型直接判定
	if typ == "file" || typ == "reset" {
		return true
	}
	if typ == "submit" && !el.InSearchForm {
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

// snapshotJS 是兼容 Chromium 109 的纯文本 DOM + 表格 + 交互元素编号提取脚本。
const snapshotJS = `(function(){
  function vis(el){
    if(!el||el.nodeType!==1)return false;
    var st=window.getComputedStyle(el);
    if(!st||st.display==='none'||st.visibility==='hidden'||parseFloat(st.opacity)===0)return false;
    var r=el.getBoundingClientRect();
    return r.width>1&&r.height>1;
  }
  function norm(s){return String(s||'').replace(/\s+/g,' ').trim();}
  function clip(s,n){s=norm(s);return s.length>n?s.slice(0,n)+'…':s;}
  function labelOf(el){
    var lbl=el.getAttribute('aria-label')||el.getAttribute('title')||'';
    if(!lbl&&el.id){
      try{
        var l=document.querySelector('label[for="'+CSS.escape(el.id)+'"]');
        if(l)lbl=l.innerText||l.textContent||'';
      }catch(e){}
    }
    if(!lbl){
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
    var f=el.closest('form');
    if(!f)return false;
    var act=(f.getAttribute('action')||'').toLowerCase();
    var m=(f.getAttribute('method')||'get').toLowerCase();
    var cls=((f.className||'')+' '+(f.id||'')).toLowerCase();
    if(m==='get'&&act.indexOf('delete')<0&&act.indexOf('save')<0&&act.indexOf('submit')<0)return true;
    return /search|query|filter|find/.test(cls)||/search|query|filter/.test(act);
  }

  var sel='a[href],button,input,select,textarea,[role="button"],[role="link"],[role="tab"],[role="menuitem"],[onclick]';
  var nodes=Array.prototype.slice.call(document.querySelectorAll(sel));
  var vh=window.innerHeight||800;
  var vw=window.innerWidth||1200;
  var cand=[];
  for(var i=0;i<nodes.length;i++){
    var el=nodes[i];
    if(!vis(el))continue;
    if((el.tagName||'').toLowerCase()==='input'&&(el.type||'').toLowerCase()==='hidden')continue;
    var r=el.getBoundingClientRect();
    var inView=(r.bottom>=0&&r.top<=vh&&r.right>=0&&r.left<=vw);
    cand.push({el:el,r:r,inView:inView,idx:i});
  }
  cand.sort(function(a,b){
    if(a.inView!==b.inView)return a.inView?-1:1;
    return a.idx-b.idx;
  });

  var maxEls=80;
  var kept=cand.slice(0,maxEls);
  var refMap={};
  var elements=[];
  for(var j=0;j<kept.length;j++){
    var id=j+1;
    var item=kept[j];
    var el=item.el;
    refMap[id]=el;
    var tag=(el.tagName||'').toLowerCase();
    var info={
      id:id,
      tag:tag,
      type:(tag==='input'||tag==='button')?(el.type||''):'',
      role:el.getAttribute('role')||'',
      label:labelOf(el),
      in_search_form:isSearchForm(el),
      disabled:!!el.disabled,
      rect:{x:Math.round(item.r.left),y:Math.round(item.r.top),w:Math.round(item.r.width),h:Math.round(item.r.height)}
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

  // 提取结构化表格
  var tables=[];
  var tNodes=document.querySelectorAll('table');
  for(var ti=0;ti<tNodes.length&&tables.length<8;ti++){
    var t=tNodes[ti];
    if(!vis(t))continue;
    var cap='';
    var capEl=t.querySelector('caption');
    if(capEl)cap=clip(capEl.innerText||capEl.textContent||'',80);
    var headers=[];
    var rows=[];
    var trs=t.querySelectorAll('tr');
    for(var ri=0;ri<trs.length&&rows.length<120;ri++){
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
      tables.push({caption:cap,headers:headers,rows:rows});
    }
  }

  // 提取页面正文（避开脚本样式）
  var rawText='';
  if(document.body){
    rawText=document.body.innerText||'';
  }
  var lines=rawText.split(/\r?\n/);
  var cleanLines=[];
  for(var li=0;li<lines.length&&cleanLines.length<400;li++){
    var ln=norm(lines[li]);
    if(ln)cleanLines.push(ln);
  }

  return {
    url:location.href,
    title:document.title||'',
    scroll_y:window.scrollY||window.pageYOffset||0,
    scroll_height:document.documentElement?document.documentElement.scrollHeight:0,
    viewport_h:vh,
    text:cleanLines.join('\n').slice(0,18000),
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
  var els=window.__w7h_els||{};
  var box=document.createElement('div');
  box.id='__w7h_marks';
  box.style.cssText='position:fixed;left:0;top:0;width:100%;height:100%;pointer-events:none;z-index:2147483647;';
  var keys=Object.keys(els);
  for(var i=0;i<keys.length;i++){
    var id=keys[i];
    var el=els[id];
    if(!el||!el.getBoundingClientRect)continue;
    var r=el.getBoundingClientRect();
    if(r.width<2||r.height<2||r.bottom<0||r.top>window.innerHeight)continue;
    var tag=document.createElement('span');
    tag.textContent=id;
    tag.style.cssText='position:fixed;left:'+Math.max(0,Math.round(r.left))+'px;top:'+Math.max(0,Math.round(r.top))+'px;background:#d92b2b;color:#fff;font:bold 11px/14px monospace;padding:1px 3px;border-radius:3px;box-shadow:0 1px 2px rgba(0,0,0,.4);';
    box.appendChild(tag);
  }
  document.documentElement.appendChild(box);
})()`
}
