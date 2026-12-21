package page

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"time"

	"win7harness/internal/browser/core"
)

const traceViewerMarker = "W7H Trace Viewer"

// buildTraceViewerHTML 生成离线静态查看器：内嵌转义后的 trace JSON，使用相对步骤文件引用。
// 查看器不加载外部资源，动态渲染统一使用 textContent/createElement 避免 XSS。
func buildTraceViewerHTML(doc core.TraceDocument) ([]byte, error) {
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("Trace 查看器 JSON 序列化失败: %w", err)
	}
	// 防止 DOM 文本中出现 </script> 或 HTML 注释起始符破坏内联脚本。
	jsonText := strings.ReplaceAll(string(raw), "<", "\\u003c")
	jsonText = strings.ReplaceAll(jsonText, ">", "\\u003e")
	jsonText = strings.ReplaceAll(jsonText, "&", "\\u0026")
	page := strings.Replace(traceViewerTemplate, "__TRACE_JSON__", jsonText, 1)
	return []byte(page), nil
}

const traceViewerTemplate = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>W7H Trace Viewer</title>
<style>
  body { margin: 0; padding: 20px; font: 14px/1.5 -apple-system, "Segoe UI", "Microsoft YaHei", sans-serif; background: #f5f7fa; color: #1f2933; }
  h1 { margin: 0 0 4px; font-size: 20px; }
  h2 { margin: 18px 0 8px; font-size: 16px; border-bottom: 1px solid #d9e2ec; padding-bottom: 4px; }
  .muted { color: #616e7c; font-size: 12px; }
  .card { background: #fff; border: 1px solid #d9e2ec; border-radius: 6px; padding: 12px; margin: 8px 0; box-shadow: 0 1px 2px rgba(0,0,0,.04); }
  .step-head { display: flex; flex-wrap: wrap; gap: 8px; align-items: baseline; margin-bottom: 8px; }
  .badge { display: inline-block; padding: 1px 6px; border-radius: 3px; font-size: 12px; background: #e3f8e9; color: #0b6b2f; }
  .badge.fail { background: #fde8e8; color: #9b1c1c; }
  .step-body { display: flex; flex-wrap: wrap; gap: 12px; }
  .shot { max-width: 520px; max-height: 360px; border: 1px solid #d9e2ec; background: #fff; }
  pre { background: #f0f4f8; padding: 8px; border-radius: 4px; overflow: auto; max-height: 220px; margin: 6px 0; font-size: 12px; white-space: pre-wrap; word-break: break-all; }
  table { width: 100%; border-collapse: collapse; font-size: 12px; }
  th, td { border: 1px solid #d9e2ec; padding: 4px 6px; text-align: left; vertical-align: top; word-break: break-all; }
  th { background: #f0f4f8; }
  .event-row { padding: 2px 0; font-size: 12px; border-bottom: 1px dashed #e4e7eb; word-break: break-all; }
  code { background: #f0f4f8; padding: 0 3px; border-radius: 2px; }
</style>
</head>
<body>
<h1>W7H Trace Viewer</h1>
<div id="traceMeta" class="muted"></div>
<h2>Steps</h2>
<div id="traceSteps"></div>
<h2>Timeline</h2>
<div id="traceEvents"></div>
<h2>Network Summary</h2>
<div id="traceNetwork"></div>
<script>window.__W7H_TRACE__ = __TRACE_JSON__;</script>
<script>
(function () {
  'use strict';
  var T = window.__W7H_TRACE__ || {};
  function el(tag, text, cls) {
    var n = document.createElement(tag);
    if (text !== undefined && text !== null && text !== '') n.textContent = String(text);
    if (cls) n.className = cls;
    return n;
  }
  function clear(id) {
    var host = document.getElementById(id);
    if (host) { while (host.firstChild) host.removeChild(host.firstChild); }
    return host;
  }
  var s = T.summary || {};
  var meta = document.getElementById('traceMeta');
  if (meta) {
    meta.textContent = 'version=' + (T.version || '') + ' | page=' + (T.page_id || '') +
      ' | url=' + (T.url || '') + ' | steps=' + (s.steps || 0) + ' | events=' + (s.events || 0) +
      ' | screenshots=' + (s.screenshots || 0) + ' | network=' + (s.network || 0) +
      ' | dropped=' + ((s.dropped_events || 0) + (s.dropped_steps || 0) + (s.dropped_network || 0));
  }
  var stepsHost = clear('traceSteps');
  var steps = T.steps || [];
  if (stepsHost) {
    if (!steps.length) stepsHost.appendChild(el('div', '（无步骤）', 'muted'));
    steps.forEach(function (st) {
      var card = el('div', '', 'card');
      var head = el('div', '', 'step-head');
      head.appendChild(el('b', '#' + st.index + ' ' + (st.step_name || st.action || 'step')));
      head.appendChild(el('span', st.action || '', 'muted'));
      head.appendChild(el('span', st.success ? 'PASS' : 'FAIL', 'badge' + (st.success ? '' : ' fail')));
      if (st.error_code) head.appendChild(el('span', st.error_code, 'muted'));
      head.appendChild(el('span', (st.duration_ms || 0).toFixed(1) + ' ms', 'muted'));
      card.appendChild(head);
      if (st.selector) card.appendChild(el('div', 'selector: ' + st.selector, 'muted'));
      if (st.url) card.appendChild(el('div', 'url: ' + st.url, 'muted'));
      var body = el('div', '', 'step-body');
      if (st.screenshot) {
        var img = document.createElement('img');
        img.className = 'shot';
        img.alt = 'step screenshot';
        img.src = st.screenshot;
        body.appendChild(img);
      } else if (st.screenshot_error) {
        body.appendChild(el('div', 'screenshot_error: ' + st.screenshot_error, 'muted'));
      }
      var textCol = el('div');
      if (st.dom_file) {
        var a = document.createElement('a');
        a.href = st.dom_file;
        a.textContent = st.dom_file;
        a.target = '_blank';
        textCol.appendChild(a);
        textCol.appendChild(document.createElement('br'));
      }
      if (st.dom_excerpt) textCol.appendChild(el('pre', st.dom_excerpt));
      if (st.console_count || (st.console_tail && st.console_tail.length)) {
        var cTitle = el('div', 'console (' + (st.console_count || 0) + ')', 'muted');
        textCol.appendChild(cTitle);
        textCol.appendChild(el('pre', (st.console_tail || []).join('\n')));
      }
      if (st.network_count || (st.network_brief && st.network_brief.length)) {
        textCol.appendChild(el('div', 'network (' + (st.network_count || 0) + ')', 'muted'));
        textCol.appendChild(el('pre', (st.network_brief || []).join('\n')));
      }
      if (st.meta) {
        var lines = [];
        Object.keys(st.meta).forEach(function (k) { lines.push(k + '=' + st.meta[k]); });
        if (lines.length) textCol.appendChild(el('pre', lines.join('\n')));
      }
      body.appendChild(textCol);
      card.appendChild(body);
      stepsHost.appendChild(card);
    });
  }
  var evHost = clear('traceEvents');
  var events = T.events || [];
  if (evHost) {
    if (!events.length) evHost.appendChild(el('div', '（无事件）', 'muted'));
    events.forEach(function (ev) {
      var row = el('div', '', 'event-row');
      var parts = ['#' + (ev.seq || '') , ev.time || '', ev.type || ''];
      if (ev.step) parts.push('step=' + ev.step);
      if (ev.action) parts.push(ev.action);
      if (ev.step_name) parts.push(ev.step_name);
      if (ev.selector) parts.push('selector=' + ev.selector);
      if (ev.url) parts.push('url=' + ev.url);
      if (ev.error_code) parts.push('error=' + ev.error_code);
      if (ev.duration_ms) parts.push('duration_ms=' + Number(ev.duration_ms).toFixed(2));
      if (ev.message) parts.push('message=' + ev.message);
      row.textContent = parts.join(' | ');
      evHost.appendChild(row);
    });
  }
  var netHost = clear('traceNetwork');
  var nets = T.network || [];
  if (netHost) {
    if (!nets.length) {
      netHost.appendChild(el('div', '（无网络摘要）', 'muted'));
    } else {
      var table = document.createElement('table');
      var head = document.createElement('tr');
      ['#', 'request_id', 'method', 'url', 'type', 'status', 'mime', 'duration_ms', 'bytes', 'error'].forEach(function (h) {
        head.appendChild(el('th', h));
      });
      table.appendChild(head);
      nets.forEach(function (ne, i) {
        var tr = document.createElement('tr');
        var vals = [String(i + 1), ne.request_id || '', ne.method || '', ne.url || '', ne.resource_type || '',
          ne.failed ? 'FAILED' : String(ne.status || 0), ne.mime_type || '', Number(ne.duration_ms || 0).toFixed(2),
          String(Math.round(ne.encoded_data_length || 0)), ne.error_text || ''];
        vals.forEach(function (v) { tr.appendChild(el('td', v)); });
        table.appendChild(tr);
      });
      netHost.appendChild(table);
    }
  }
})();
</script>
</body>
</html>
`

// buildTraceZipBytes 生成可离线打开的 trace zip（trace.json + viewer.html + steps 文件）。
func buildTraceZipBytes(doc core.TraceDocument, files map[string][]byte) ([]byte, error) {
	if err := doc.Validate(); err != nil {
		return nil, core.NewInvalidTrace("trace", "Trace 文档校验失败: "+err.Error())
	}
	docData, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, core.NewInvalidTrace("trace", "Trace JSON 序列化失败")
	}
	viewer, err := buildTraceViewerHTML(doc)
	if err != nil {
		return nil, core.NewInvalidTrace("trace", "Trace 查看器生成失败")
	}
	names := make([]string, 0, len(files))
	for name := range files {
		if err := traceZipPathSafeForExport(name); err != nil {
			return nil, core.NewInvalidTrace("trace", "Trace 步骤文件路径无效: "+err.Error())
		}
		names = append(names, name)
	}
	sort.Strings(names)
	// 文档引用的步骤文件必须存在，避免查看器/解压后出现悬空引用。
	for _, st := range doc.Steps {
		for _, ref := range []string{st.Screenshot, st.DOMFile} {
			if ref == "" {
				continue
			}
			if _, ok := files[ref]; !ok {
				return nil, core.NewInvalidTrace("trace", "Trace 文档引用的步骤文件缺失: "+ref)
			}
		}
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeEntry := func(name string, data []byte, store bool) error {
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
		if store {
			hdr.Method = zip.Store
		}
		hdr.SetMode(0o600)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	if err := writeEntry("trace.json", docData, false); err != nil {
		_ = zw.Close()
		return nil, core.NewTraceFailed("trace", "写入 trace.json 失败", err)
	}
	if err := writeEntry("viewer.html", viewer, false); err != nil {
		_ = zw.Close()
		return nil, core.NewTraceFailed("trace", "写入 viewer.html 失败", err)
	}
	for _, name := range names {
		store := strings.HasSuffix(strings.ToLower(name), ".png") || strings.HasSuffix(strings.ToLower(name), ".jpg") || strings.HasSuffix(strings.ToLower(name), ".jpeg")
		if err := writeEntry(name, files[name], store); err != nil {
			_ = zw.Close()
			return nil, core.NewTraceFailed("trace", "写入步骤文件失败", err)
		}
	}
	if err := zw.Close(); err != nil {
		return nil, core.NewTraceFailed("trace", "关闭 Trace zip 失败", err)
	}
	return buf.Bytes(), nil
}

func traceZipPathSafeForExport(p string) error {
	if p == "" || strings.ContainsAny(p, "\\\x00") || strings.HasPrefix(p, "/") {
		return errors.New("路径必须是安全相对路径")
	}
	if path.Clean(p) != p || p == ".." || strings.HasPrefix(p, "../") || strings.Contains(p, "/../") {
		return errors.New("路径不能包含 .. 或未规范化段")
	}
	return nil
}

// ExportTrace 把最近一次已停止的 Trace 校验后经白名单落盘并写审计（SPEC-066）。
func (p *Page) ExportTrace(ctx context.Context, opt core.TraceExportOptions) (core.TraceResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if p == nil {
		return core.TraceResult{}, core.NewTraceFailed("trace", "浏览器页面未初始化", nil)
	}
	if err := ctx.Err(); err != nil {
		return core.TraceResult{}, core.NewCanceled("trace", "", err)
	}
	if err := p.requireCapability("trace", "Trace 采集与导出", core.CapabilityTrace); err != nil {
		return core.TraceResult{}, err
	}
	norm, err := opt.Normalize()
	if err != nil {
		return core.TraceResult{}, core.NewInvalidTrace("trace", err.Error())
	}
	if p.trace == nil {
		return core.TraceResult{}, core.NewTraceFailed("trace", "Trace 尚未开始录制，无法导出", nil)
	}
	r := p.trace
	r.mu.Lock()
	state := r.state
	if state != traceStopped {
		r.mu.Unlock()
		if state == traceRecording {
			return core.TraceResult{}, core.NewTraceFailed("trace", "Trace 正在录制中，请先 stop 再导出", nil)
		}
		return core.TraceResult{}, core.NewTraceFailed("trace", "Trace 尚未开始录制，无法导出", nil)
	}
	doc, files := r.snapshotLocked(time.Now())
	r.mu.Unlock()
	data, err := buildTraceZipBytes(doc, files)
	if err != nil {
		return core.TraceResult{}, err
	}
	record, err := p.SaveUserArtifact(core.ArtifactTrace, norm.Path, norm.FrameID, data)
	if err != nil {
		return core.TraceResult{}, err
	}
	result := core.TraceResult{
		Path:     record.Path,
		Size:     record.Bytes,
		SHA256:   record.SHA256,
		Artifact: record,
		Summary:  doc.Summary,
	}
	if err := result.Validate(); err != nil {
		return core.TraceResult{}, core.NewTraceFailed("trace", "Trace 结果校验失败", err)
	}
	return result, nil
}
