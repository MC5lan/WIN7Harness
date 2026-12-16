/*
 * WIN7 Harness 选择器引擎（SPEC-021）。
 *
 * 约束：ES5、单文件、无依赖、幂等注入（window.__w7h_sel.version 已存在即跳过）。
 * 由 Go 端通过 Runtime.evaluate 注入，再用 __w7h_sel.findAll(spec) 调用。
 * 普通选择器只遍历文档与 open shadow root；closed shadow root 由 CDP
 * closedCandidate() 在目标 isolated world 内做候选精确校验（SPEC-038）。
 */
(function () {
  'use strict';
  var VERSION = 7;
  if (window.__w7h_sel && window.__w7h_sel.version === VERSION) {
    return { injected: false, version: VERSION };
  }

  function norm(s) {
    return String(s || '').replace(/\s+/g, ' ').replace(/^\s+|\s+$/g, '');
  }
  function lower(s) { return norm(s).toLowerCase(); }
  function compact(s) { return lower(s).replace(/\s+/g, ''); }
  function clip(s, n) { s = String(s || ''); return s.length > n ? s.slice(0, n) + '…' : s; }

  function textOf(el) {
    if (!el) return '';
    var t = el.innerText;
    if (t === undefined || t === null) t = el.textContent;
    return norm(t).slice(0, 4000);
  }

  function isVisible(el, win) {
    if (!el || el.nodeType !== 1) return false;
    try {
      var st = win.getComputedStyle(el);
      if (!st) return false;
      if (st.display === 'none' || st.visibility === 'hidden' || st.visibility === 'collapse') return false;
      if (parseFloat(st.opacity) === 0) return false;
    } catch (e) { return false; }
    var r = el.getBoundingClientRect();
    return r.width > 0 && r.height > 0;
  }

  function isEnabled(el) {
    if (!el) return false;
    if (el.disabled === true) return false;
    if (String(el.getAttribute('aria-disabled') || '').toLowerCase() === 'true') return false;
    return true;
  }

  function isEditable(el) {
    if (!el) return false;
    var tag = (el.tagName || '').toLowerCase();
    if (tag === 'input' || tag === 'textarea') {
      if (el.disabled || el.readOnly) return false;
      var tp = String(el.type || '').toLowerCase();
      return tp !== 'checkbox' && tp !== 'radio' && tp !== 'button' && tp !== 'submit' && tp !== 'reset' && tp !== 'file';
    }
    if (el.isContentEditable) return true;
    return String(el.getAttribute('contenteditable') || '').toLowerCase() === 'true';
  }

  function rectOf(el) {
    var r = el.getBoundingClientRect();
    return { x: r.left, y: r.top, w: r.width, h: r.height };
  }

  function explicitRole(el) {
    return lower(el.getAttribute('role') || '');
  }

  function implicitRole(el) {
    var r = explicitRole(el);
    if (r) return r;
    var tag = (el.tagName || '').toLowerCase();
    var tp = String(el.getAttribute('type') || '').toLowerCase();
    if (tag === 'button') return 'button';
    if (tag === 'a') return el.getAttribute('href') !== null ? 'link' : '';
    if (tag === 'img') return 'img';
    if (tag === 'li') return 'listitem';
    if (tag === 'table') return 'table';
    if (tag === 'select') return 'combobox';
    if (tag === 'textarea') return 'textbox';
    if (/^h[1-6]$/.test(tag)) return 'heading';
    if (tag === 'input') {
      if (tp === 'checkbox') return 'checkbox';
      if (tp === 'radio') return 'radio';
      if (tp === 'button' || tp === 'submit' || tp === 'reset' || tp === 'image') return 'button';
      if (tp === 'search') return 'searchbox';
      if (tp === 'range') return 'slider';
      return 'textbox';
    }
    if (String(el.getAttribute('contenteditable') || '').toLowerCase() === 'true') return 'textbox';
    return '';
  }

  function labelFor(el) {
    var id = el.getAttribute && el.getAttribute('id');
    if (!id) return '';
    var doc = el.ownerDocument;
    if (!doc) return '';
    try {
      var lbl = doc.querySelector('label[for="' + id.replace(/"/g, '\\"') + '"]');
      if (lbl) return textOf(lbl);
    } catch (e) {}
    return '';
  }

  function closestLabel(el) {
    var cur = el;
    while (cur && cur.nodeType === 1) {
      if ((cur.tagName || '').toLowerCase() === 'label') return textOf(cur);
      cur = cur.parentNode;
    }
    return '';
  }

  function labelName(el) {
    var v = el.getAttribute('aria-label');
    if (v) return norm(v);
    v = labelFor(el);
    if (v) return v;
    return closestLabel(el);
  }

  function accessibleName(el) {
    var v = el.getAttribute('aria-label');
    if (v) return norm(v);
    v = labelFor(el);
    if (v) return v;
    v = closestLabel(el);
    if (v) return v;
    v = el.getAttribute('alt');
    if (v) return norm(v);
    v = el.getAttribute('title');
    if (v) return norm(v);
    var tag = (el.tagName || '').toLowerCase();
    if (tag === 'input') {
      var tp = String(el.type || '').toLowerCase();
      if (tp === 'button' || tp === 'submit' || tp === 'reset') return norm(el.value);
    }
    return textOf(el);
  }

  // 收集当前 root 及全部 open shadow root（深度 ≤ 10）。
  function rootsOf(root) {
    var roots = [root];
    function walk(node, depth) {
      if (!node || depth > 10) return;
      var kids = node.querySelectorAll ? node.querySelectorAll('*') : [];
      for (var i = 0; i < kids.length; i++) {
        var k = kids[i];
        if (k.shadowRoot) {
          roots.push(k.shadowRoot);
          walk(k.shadowRoot, depth + 1);
        }
      }
    }
    walk(root, 1);
    return roots;
  }

  function allElements(root) {
    var out = [];
    var roots = rootsOf(root);
    for (var i = 0; i < roots.length; i++) {
      var r = roots[i];
      var els;
      try { els = r.querySelectorAll('*'); } catch (e) { els = []; }
      for (var j = 0; j < els.length; j++) out.push(els[j]);
    }
    return out;
  }

  function frameOwner(selector) {
    var el;
    try { el = document.querySelector(selector); } catch (e) { return null; }
    return el && (el.tagName === 'IFRAME' || el.tagName === 'FRAME') ? el : null;
  }

  function frameLocal(selector) {
    var el = frameOwner(selector);
    return !!(el && el.contentDocument);
  }

  function frameOffset(selector) {
    var el = frameOwner(selector);
    if (!el) return {present: false};
    var rect = el.getBoundingClientRect();
    var sx = el.offsetWidth ? rect.width / el.offsetWidth : 1;
    var sy = el.offsetHeight ? rect.height / el.offsetHeight : 1;
    return {present: true, x: rect.left + el.clientLeft * sx,
            y: rect.top + el.clientTop * sy, scaleX: sx, scaleY: sy};
  }

  function scrollFrameOwner(selector) {
    var el = frameOwner(selector);
    if (!el) return false;
    el.scrollIntoView({block: 'nearest', inline: 'nearest'});
    return true;
  }

  function resolveRoot(frames) {
    var root = document;
    if (!frames || !frames.length) return root;
    for (var i = 0; i < frames.length; i++) {
      var fr;
      try { fr = root.querySelector(frames[i]); } catch (e) { return null; }
      if (!fr) return null;
      var doc = fr.contentDocument || (fr.contentWindow && fr.contentWindow.contentDocument);
      if (!doc) return null;
      root = doc;
    }
    return root;
  }

  // resolveScoped 按有序作用域链进入 frame / open shadow root。
  // 无法进入（跨界、closed shadow、元素不存在）时返回 null，调用方报 frame_not_found，
  // 绝不回退到主文档（否则会命中同构元素）。
  function resolveScoped(scope) {
    var root = document;
    for (var i = 0; i < scope.length; i++) {
      var step = scope[i] || {};
      var q = String(step.selector || '');
      var host;
      try { host = root.querySelector(q); } catch (e) { return null; }
      if (!host) return null;
      if (String(step.kind || 'frame') === 'shadow') {
        if (!host.shadowRoot) return null;
        root = host.shadowRoot;
      } else {
        var doc = host.contentDocument || (host.contentWindow && host.contentWindow.contentDocument);
        if (!doc) return null;
        root = doc;
      }
    }
    return root;
  }

  function rootOf(spec) {
    if (spec.scope && spec.scope.length) return resolveScoped(spec.scope);
    return resolveRoot(spec.frames);
  }

  function cssMatches(root, selector) {
    var out = [];
    var roots = rootsOf(root);
    for (var i = 0; i < roots.length; i++) {
      var got;
      try { got = roots[i].querySelectorAll(selector); } catch (e) { continue; }
      for (var j = 0; j < got.length; j++) out.push(got[j]);
    }
    return out;
  }

  function xpathMatches(root, expr) {
    var out = [];
    try {
      var res = root.evaluate ? root.evaluate(expr, root, null, 7, null) : null;
      if (!res) {
        var doc = root.ownerDocument || root;
        res = doc.evaluate(expr, root, null, 7, null);
      }
      for (var i = 0; i < res.snapshotLength; i++) {
        var n = res.snapshotItem(i);
        if (n && n.nodeType === 1) out.push(n);
        else if (n && n.parentElement) out.push(n.parentElement);
      }
    } catch (e) {}
    return out;
  }

  function matchElements(spec) {
    var root = rootOf(spec);
    if (!root) return null;
    var kind = String(spec.kind || 'css');
    var value = String(spec.value || '');
    if (kind === 'css') return cssMatches(root, value);
    if (kind === 'xpath') return xpathMatches(root, value);
    var all = allElements(root);
    var out = [];
    var want = lower(value);
    for (var i = 0; i < all.length; i++) {
      var el = all[i];
      if (kind === 'role') {
        if (implicitRole(el) !== lower(spec.role)) continue;
        if (spec.name && lower(accessibleName(el)) !== lower(spec.name)) continue;
        out.push(el);
      } else if (kind === 'text') {
        if (compact(textOf(el)).indexOf(compact(value)) >= 0) out.push(el);
      } else if (kind === 'label') {
        var ltag = (el.tagName || '').toLowerCase();
        if (ltag !== 'input' && ltag !== 'select' && ltag !== 'textarea' && String(el.getAttribute('contenteditable') || '').toLowerCase() !== 'true') continue;
        if (lower(labelName(el)).indexOf(want) >= 0) out.push(el);
      } else if (kind === 'placeholder') {
        if (lower(el.getAttribute('placeholder') || '').indexOf(want) >= 0) out.push(el);
      } else if (kind === 'alt') {
        if (lower(el.getAttribute('alt') || '').indexOf(want) >= 0) out.push(el);
      } else if (kind === 'title') {
        if (lower(el.getAttribute('title') || '').indexOf(want) >= 0) out.push(el);
      } else if (kind === 'testid') {
        if (lower(el.getAttribute('data-testid') || '') === want) out.push(el);
      }
    }
    if (kind === 'text') out = deepestTextMatches(out);
    return out;
  }

  // deepestTextMatches 只保留"没有匹配后代"的最深元素（Playwright 语义）。
  //
  // 否则 html/body/容器都会命中；严格模式下首个匹配会变成 <html>，
  // 调用方按 hint 用 first() 收窄时会点到整页。
  function deepestTextMatches(list) {
    var keep = [];
    for (var i = 0; i < list.length; i++) {
      var nested = false;
      for (var j = 0; j < list.length; j++) {
        if (i === j) continue;
        if (list[i] !== list[j] && list[i].contains && list[i].contains(list[j])) { nested = true; break; }
      }
      if (!nested) keep.push(list[i]);
    }
    return keep;
  }

  // 结构路径的段数上限。现实页面很少超过几十层；超限时返回空串，
  // 由调用方按 "元素缺少稳定选择器" fail closed，绝不返回截断路径。
  // ---- SPEC-038 closed shadow root 候选校验 ----
  //
  // 这里只被 CDP 旁路解析出的候选元素调用。closed root 不能通过页面脚本
  // 遍历，因此不依赖 element.shadowRoot；用 getRootNode() 的 host 链和
  // ShadowRoot.mode 判断候选是否位于 closed root 内。
  function inClosedRoot(el) {
    if (!el || el.nodeType !== 1 || !el.getRootNode) return false;
    var root = el.getRootNode();
    while (root && root.host) {
      if (root.mode === 'closed') return true;
      var host = root.host;
      root = host.getRootNode ? host.getRootNode() : null;
    }
    return false;
  }

  function closedLabelFor(el) {
    var id = el.getAttribute && el.getAttribute('id');
    if (!id) return '';
    var root = el.getRootNode ? el.getRootNode() : null;
    var scope = root && root.querySelector ? root : (el.ownerDocument || document);
    try {
      var lbl = scope.querySelector('label[for="' + id.replace(/"/g, '\\"') + '"]');
      if (lbl) return textOf(lbl);
    } catch (e) {}
    return '';
  }

  function closedLabelName(el) {
    var v = el.getAttribute('aria-label');
    if (v) return norm(v);
    v = closedLabelFor(el);
    if (v) return v;
    return closestLabel(el);
  }

  function closedAccessibleName(el) {
    var v = el.getAttribute('aria-label');
    if (v) return norm(v);
    v = closedLabelFor(el);
    if (v) return v;
    v = closestLabel(el);
    if (v) return v;
    v = el.getAttribute('alt');
    if (v) return norm(v);
    v = el.getAttribute('title');
    if (v) return norm(v);
    var tag = (el.tagName || '').toLowerCase();
    if (tag === 'input') {
      var tp = String(el.type || '').toLowerCase();
      if (tp === 'button' || tp === 'submit' || tp === 'reset') return norm(el.value);
    }
    return textOf(el);
  }

  function closedXPathTrim(s) {
    return String(s || '').replace(/^\s+|\s+$/g, '');
  }

  function closedXPathSplit(s, sep) {
    var out = [], start = 0, quote = 0, brackets = 0;
    for (var i = 0; i < s.length; i++) {
      var c = s.charAt(i);
      if (quote) {
        if (c === quote) quote = 0;
        continue;
      }
      if (c === '\'' || c === '"') { quote = c; continue; }
      if (c === '[') { brackets++; continue; }
      if (c === ']') { if (brackets > 0) brackets--; continue; }
      if (c === sep && brackets === 0) {
        out.push(s.slice(start, i));
        start = i + 1;
      }
    }
    out.push(s.slice(start));
    return out;
  }

  function closedXPathTextValue(el) {
    return el && el.textContent !== undefined && el.textContent !== null ? String(el.textContent) : '';
  }

  function closedXPathNormalizeSpace(s) {
    return String(s || '').replace(/[\t\r\n ]+/g, ' ').replace(/^ | $/g, '');
  }

  function closedXPathFirstTextNode(el) {
    if (!el || !el.childNodes) return null;
    for (var i = 0; i < el.childNodes.length; i++) {
      if (el.childNodes[i] && el.childNodes[i].nodeType === 3) return el.childNodes[i];
    }
    return null;
  }

  function closedXPathHasTextNodeEqual(el, want) {
    if (!el || !el.childNodes) return false;
    for (var i = 0; i < el.childNodes.length; i++) {
      var n = el.childNodes[i];
      if (n && n.nodeType === 3 && String(n.nodeValue || '') === want) return true;
    }
    return false;
  }

  function closedXPathPosition(el, want, wildcard) {
    var parent = el.parentNode;
    if (!parent || !parent.children || want < 1) return false;
    var idx = 0;
    for (var i = 0; i < parent.children.length; i++) {
      var sib = parent.children[i];
      if (wildcard || sib.tagName === el.tagName) {
        idx++;
        if (sib === el) return idx === want;
      }
    }
    return false;
  }

  function closedXPathPredicate(el, pred) {
    pred = closedXPathTrim(pred);
    if (!pred) return false;
    var m;
    m = pred.match(/^contains\s*\(\s*text\s*\(\s*\)\s*,\s*(['"])(.*)\1\s*\)$/);
    if (m) {
      var first = closedXPathFirstTextNode(el);
      return (first ? String(first.nodeValue || '') : '').indexOf(m[2]) >= 0;
    }
    m = pred.match(/^contains\s*\(\s*\.\s*,\s*(['"])(.*)\1\s*\)$/);
    if (m) return closedXPathTextValue(el).indexOf(m[2]) >= 0;
    m = pred.match(/^contains\s*\(\s*@([A-Za-z0-9_:-]+)\s*,\s*(['"])(.*)\2\s*\)$/);
    if (m) return String(el.getAttribute(m[1]) || '').indexOf(m[3]) >= 0;
    m = pred.match(/^normalize-space\s*\(\s*text\s*\(\s*\)\s*\)\s*=\s*(['"])(.*)\1$/);
    if (m) {
      var nfirst = closedXPathFirstTextNode(el);
      return closedXPathNormalizeSpace(nfirst ? nfirst.nodeValue : '') === m[2];
    }
    m = pred.match(/^text\s*\(\s*\)\s*=\s*(['"])(.*)\1$/);
    if (m) return closedXPathHasTextNodeEqual(el, m[2]);
    m = pred.match(/^@([A-Za-z0-9_:-]+)\s*=\s*(['"])(.*)\2$/);
    if (m) return el.hasAttribute(m[1]) && String(el.getAttribute(m[1])) === m[3];
    m = pred.match(/^@([A-Za-z0-9_:-]+)\s*!=\s*(['"])(.*)\2$/);
    if (m) return !el.hasAttribute(m[1]) || String(el.getAttribute(m[1])) !== m[3];
    m = pred.match(/^@([A-Za-z0-9_:-]+)$/);
    if (m) return el.hasAttribute(m[1]);
    m = pred.match(/^not\s*\((.*)\)$/);
    if (m) return !closedXPathPredicate(el, m[1]);
    return false;
  }

  function closedXPathBranch(el, branch) {
    branch = closedXPathTrim(branch);
    if (!branch) return false;
    // 支持常见 descendant step：//tag[predicate]；遇到多步路径/未知轴时失败关闭。
    if (branch.slice(0, 2) === '//') branch = branch.slice(2);
    else if (branch.charAt(0) === '/') branch = branch.slice(1);
    else if (branch.slice(0, 2) === './') branch = branch.slice(2);
    else if (branch.charAt(0) !== '*') {
      // 非 / 开头的相对 XPath 只允许单步 tag 或 *。
    }
    var depth = 0, quote = 0, slash = -1;
    for (var i = 0; i < branch.length; i++) {
      var c = branch.charAt(i);
      if (quote) {
        if (c === quote) quote = 0;
        continue;
      }
      if (c === '\'' || c === '"') { quote = c; continue; }
      if (c === '[') { depth++; continue; }
      if (c === ']') { if (depth > 0) depth--; continue; }
      if (c === '/' && depth === 0) { slash = i; break; }
    }
    if (slash >= 0) return false;
    var tag = branch, rest = '';
    var p = branch.indexOf('[');
    if (p >= 0) {
      tag = branch.slice(0, p);
      rest = branch.slice(p);
    }
    tag = closedXPathTrim(tag);
    if (tag !== '*' && String(el.localName || el.tagName || '').toLowerCase() !== tag.toLowerCase()) {
      return false;
    }
    var preds = [];
    var pos = 0;
    while (pos < rest.length) {
      while (pos < rest.length && /\s/.test(rest.charAt(pos))) pos++;
      if (pos >= rest.length) break;
      if (rest.charAt(pos) !== '[') return false;
      var start = ++pos, d = 1, q = 0;
      for (; pos < rest.length; pos++) {
        var ch = rest.charAt(pos);
        if (q) {
          if (ch === q) q = 0;
          continue;
        }
        if (ch === '\'' || ch === '"') { q = ch; continue; }
        if (ch === '[') d++;
        else if (ch === ']') {
          d--;
          if (d === 0) break;
        }
      }
      if (d !== 0) return false;
      preds.push(rest.slice(start, pos));
      pos++;
    }
    var numeric = /^[0-9]+$/;
    for (var ni = 0; ni < preds.length; ni++) {
      var ptrim = closedXPathTrim(preds[ni]);
      if (!numeric.test(ptrim)) continue;
      // 位置谓词只支持单步且作为唯一谓词，避免近似实现误判复合谓词。
      if (preds.length !== 1) return false;
      return closedXPathPosition(el, parseInt(ptrim, 10), tag === '*');
    }
    for (var pi = 0; pi < preds.length; pi++) {
      if (!closedXPathPredicate(el, preds[pi])) return false;
    }
    return true;
  }

  function closedXPathMatches(el, expr) {
    var branches = closedXPathSplit(String(expr || ''), '|');
    for (var i = 0; i < branches.length; i++) {
      if (closedXPathBranch(el, branches[i])) return true;
    }
    return false;
  }
  function matchesClosedSpec(el, spec) {
    var kind = String(spec.kind || 'css');
    var value = String(spec.value || '');
    if (kind === 'css') {
      try { return !!(el.matches && el.matches(value)); } catch (e) { return false; }
    }
    if (kind === 'xpath') {
      var root = el.getRootNode ? el.getRootNode() : null;
      if (!root) return false;
      var got = xpathMatches(root, value);
      for (var i = 0; i < got.length; i++) if (got[i] === el) return true;
      return closedXPathMatches(el, value);
    }
    var want = lower(value);
    if (kind === 'text') {
      return compact(textOf(el)).indexOf(compact(value)) >= 0;
    }
    if (kind === 'role') {
      if (implicitRole(el) !== lower(spec.role)) return false;
      if (spec.name && lower(closedAccessibleName(el)) !== lower(spec.name)) return false;
      return true;
    }
    if (kind === 'label') {
      var ltag = (el.tagName || '').toLowerCase();
      if (ltag !== 'input' && ltag !== 'select' && ltag !== 'textarea' &&
          String(el.getAttribute('contenteditable') || '').toLowerCase() !== 'true') return false;
      return lower(closedLabelName(el)).indexOf(want) >= 0;
    }
    if (kind === 'placeholder') return lower(el.getAttribute('placeholder') || '').indexOf(want) >= 0;
    if (kind === 'alt') return lower(el.getAttribute('alt') || '').indexOf(want) >= 0;
    if (kind === 'title') return lower(el.getAttribute('title') || '').indexOf(want) >= 0;
    if (kind === 'testid') return lower(el.getAttribute('data-testid') || '') === want;
    return false;
  }

  // text= 的 deepest 语义：候选有匹配后代时，它不能作为最终目标。
  function closedHasTextDescendant(el, value) {
    var want = compact(value);
    var roots = rootsOf(el);
    for (var i = 0; i < roots.length; i++) {
      var kids;
      try { kids = roots[i].querySelectorAll('*'); } catch (e) { kids = []; }
      for (var j = 0; j < kids.length; j++) {
        var child = kids[j];
        if (child !== el && compact(textOf(child)).indexOf(want) >= 0) return true;
      }
    }
    return false;
  }

  // closedCandidate 由 Go 端通过 Runtime.callFunctionOn 以候选元素为 this
  // 调用；返回 info() 供句柄身份校验和后续 actionability 使用。
  function closedCandidate(el, spec) {
    if (!liveElement(el) || !inClosedRoot(el)) return { ok: false, matches: false };
    var matched = false;
    try { matched = matchesClosedSpec(el, spec); } catch (e) { matched = false; }
    if (!matched) return { ok: true, matches: false };
    if (String((spec || {}).kind || '') === 'text' &&
        closedHasTextDescendant(el, String((spec || {}).value || ''))) {
      return { ok: true, matches: false };
    }
    return { ok: true, matches: true, info: info(el, eventWindow(el), 0) };
  }
  var MAX_STABLE_PATH_DEPTH = 64;

  function stableSelector(el) {
    var v = el.getAttribute('data-testid');
    if (v) return '[data-testid="' + String(v).replace(/"/g, '\\"') + '"]';
    var id = el.getAttribute('id');
    if (id && !/^(?::r[0-9a-z]+:?|react-select-[0-9]+|mui-[0-9]+|[0-9]+|ext-[a-z]?[0-9]+|ember[0-9]+|__[A-Za-z0-9_-]+)$/.test(id)) {
      return '#' + (window.CSS && CSS.escape ? CSS.escape(id) : id.replace(/([^\w-])/g, '\\$1'));
    }
    var name = el.getAttribute('name');
    var tag = (el.tagName || '*').toLowerCase();
    if (name) return tag + '[name="' + String(name).replace(/"/g, '\\"') + '"]';
    var aria = el.getAttribute('aria-label');
    if (aria) return tag + '[aria-label="' + String(aria).replace(/"/g, '\\"') + '"]';
    var path = [];
    var cur = el;
    while (cur && cur.parentElement) {
      if (path.length >= MAX_STABLE_PATH_DEPTH) return '';
      var p = cur.parentElement;
      var idx = 0;
      for (var i = 0; i < p.children.length; i++) {
        if (p.children[i].tagName === cur.tagName) {
          idx++;
          if (p.children[i] === cur) break;
        }
      }
      path.unshift((cur.tagName || '*').toLowerCase() + ':nth-of-type(' + idx + ')');
      cur = p;
    }
    return path.join(' > ');
  }

  function describe(el) {
    if (!el) return '';
    var tag = (el.tagName || '').toLowerCase();
    var id = el.getAttribute('id');
    var txt = clip(textOf(el), 40);
    var s = tag;
    if (id) s += '#' + id;
    if (txt) s += ' "' + txt + '"';
    return s;
  }

  function blockerAt(el, win) {
    var r = el.getBoundingClientRect();
    if (r.width <= 0 || r.height <= 0) return '';
    var cx = r.left + r.width / 2;
    var cy = r.top + r.height / 2;
    if (cx < 0 || cy < 0 || cx > (win.innerWidth || 1e9) || cy > (win.innerHeight || 1e9)) return '';
    var hit = null;
    try {
      var root = el.getRootNode ? el.getRootNode() : null;
      if (root && root.elementFromPoint) hit = root.elementFromPoint(cx, cy);
      if (!hit) hit = win.document.elementFromPoint(cx, cy);
    } catch (e) {}
    if (!hit) return '';
    if (hit === el || el.contains(hit)) return '';
    // shadow DOM：elementFromPoint 在文档层返回的是宿主元素，宿主包含被测元素，
    // 不是遮挡。
    if (hit.contains && hit.contains(el)) return '';
    if (hit.shadowRoot && hit.shadowRoot.contains && hit.shadowRoot.contains(el)) return '';
    var cur = hit;
    while (cur && cur !== el) {
      try {
        var st = win.getComputedStyle(cur);
        if (st && st.pointerEvents === 'none') return '';
      } catch (e) {}
      cur = cur.parentNode;
    }
    return describe(hit);
  }

  function info(el, win, index) {
    var r = rectOf(el);
    return {
      index: index,
      tag: (el.tagName || '').toLowerCase(),
      text: clip(textOf(el), 200),
      id: el.getAttribute('id') || '',
      testid: el.getAttribute('data-testid') || '',
      name: el.getAttribute('name') || '',
      type: String(el.getAttribute('type') || el.type || '').toLowerCase(),
      placeholder: el.getAttribute('placeholder') || '',
      role: implicitRole(el),
      a11y: clip(accessibleName(el), 120),
      value: el.value === undefined ? '' : String(el.value),
      checked: !!el.checked,
      visible: isVisible(el, win),
      enabled: isEnabled(el),
      editable: isEditable(el),
      rect: r,
      blocker: blockerAt(el, win),
      stable_sel: stableSelector(el)
    };
  }

  function findAll(spec) {
    var root = rootOf(spec);
    if (!root) return { ok: false, error: 'frame_not_found', matches: [] };
    var els = matchElements(spec);
    if (els === null) return { ok: false, error: 'frame_not_found', matches: [] };
    var win = root.defaultView || window;
    var out = [];
    for (var i = 0; i < els.length && i < 500; i++) {
      out.push(info(els[i], win, i));
    }
    return { ok: true, matches: out };
  }

  function pick(spec, index) {
    var res = findAll(spec);
    if (!res.ok) return null;
    var idx = index || 0;
    if (idx < 0) idx = res.matches.length + idx;
    if (idx < 0 || idx >= res.matches.length) return null;
    var els = matchElements(spec);
    return els && els[idx] ? els[idx] : null;
  }

  // SPEC-037：返回真实 DOM 节点的远端对象引用（不序列化成值），
  // 供 Go 侧在所属 session/world 内建立并校验 backendNodeId/objectId 句柄。
  function resolveElement(spec, index) {
    return pick(spec, index);
  }

  // infoElement 由 Runtime.callFunctionOn 以节点为 this 调用，用于验证
  // 已捕获句柄仍然附着、可操作且语义身份未变化。
  function infoElement(el) {
    if (!el || el.nodeType !== 1 || el.isConnected === false) return null;
    var win = (el.ownerDocument && el.ownerDocument.defaultView) || window;
    return info(el, win, 0);
  }

  function liveElement(el) {
    return !!(el && el.nodeType === 1 && el.isConnected !== false);
  }

  function eventWindow(el) {
    return (el.ownerDocument && el.ownerDocument.defaultView) || window;
  }

  function scrollElementIntoView(el) {
    if (!liveElement(el)) return { ok: false };
    try {
      el.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' });
    } catch (e) {
      try { el.scrollIntoView(true); } catch (e2) { return { ok: false }; }
    }
    return { ok: true, rect: rectOf(el) };
  }

  function scroll(spec, index) {
    var el = pick(spec, index);
    return el ? scrollElementIntoView(el) : { ok: false };
  }

  // scrollContainerElement 滚动元素自身（容器/可滚动区域），not window。
  function scrollContainerElement(el, dir, amount) {
    if (!liveElement(el)) return { ok: false };
    var delta = (typeof amount === 'number' && amount > 0) ? amount : 600;
    if (dir === 'top') el.scrollTop = 0;
    else if (dir === 'bottom') el.scrollTop = el.scrollHeight;
    else if (dir === 'up') el.scrollTop = el.scrollTop - delta;
    else el.scrollTop = el.scrollTop + delta;
    return { ok: true, scrollTop: el.scrollTop };
  }

  function scrollElement(spec, index, dir, amount) {
    var el = pick(spec, index);
    return el ? scrollContainerElement(el, dir, amount) : { ok: false };
  }

  function centerElement(el, ox, oy) {
    if (!liveElement(el)) return { ok: false };
    var r = el.getBoundingClientRect();
    var x = r.left + r.width / 2;
    var y = r.top + r.height / 2;
    if (typeof ox === 'number' && typeof oy === 'number') {
      x = r.left + ox;
      y = r.top + oy;
    }
    return { ok: true, x: x, y: y, rect: rectOf(el) };
  }

  function center(spec, index, ox, oy) {
    var el = pick(spec, index);
    return el ? centerElement(el, ox, oy) : { ok: false };
  }

  function prepareFillElement(el) {
    if (!liveElement(el)) return { ok: false };
    try { el.scrollIntoView({ block: 'center', inline: 'center' }); } catch (e) {}
    try { el.focus(); } catch (e) {}
    var tag = (el.tagName || '').toLowerCase();
    if (tag === 'input' || tag === 'textarea') {
      try { el.select(); } catch (e) {
        try { el.setSelectionRange(0, String(el.value || '').length); } catch (e2) {}
      }
    } else if (el.isContentEditable) {
      try {
        var win = eventWindow(el);
        var doc = el.ownerDocument || document;
        var range = doc.createRange();
        range.selectNodeContents(el);
        var sel = win.getSelection();
        sel.removeAllRanges();
        sel.addRange(range);
      } catch (e) {}
    }
    return { ok: true, tag: tag, rect: rectOf(el) };
  }

  function prepareFill(spec, index) {
    var el = pick(spec, index);
    return el ? prepareFillElement(el) : { ok: false };
  }

  function textElement(el) {
    if (!liveElement(el)) return { ok: false };
    return { ok: true, text: textOf(el) };
  }

  function text(spec, index) {
    var el = pick(spec, index);
    return el ? textElement(el) : { ok: false };
  }

  function attributeElement(el, name) {
    if (!liveElement(el)) return { ok: false };
    var v = el.getAttribute(name);
    return { ok: true, found: v !== null, value: v === null ? '' : String(v) };
  }

  function attribute(spec, index, name) {
    var el = pick(spec, index);
    return el ? attributeElement(el, name) : { ok: false };
  }

  function checkedStateElement(el) {
    if (!liveElement(el)) return { ok: false };
    return { ok: true, checked: !!el.checked };
  }

  function checkedState(spec, index) {
    var el = pick(spec, index);
    return el ? checkedStateElement(el) : { ok: false };
  }

  function selectOptionElement(el, by, want) {
    if (!liveElement(el)) return { ok: false, error: 'detached' };
    if ((el.tagName || '').toLowerCase() !== 'select') return { ok: false, error: 'not_select' };
    var target = -1;
    var wanted = String(want);
    for (var i = 0; i < el.options.length; i++) {
      var opt = el.options[i];
      if (by === 'legacy') {
        // 旧 browser_act{action:"select"} 的单遍历语义：文档顺序优先，
        // 每个 option 依次比较 trim(text) / value / 原始 text 子串。
        var rawText = String(opt.text || '');
        var trimmedText = rawText.replace(/^\s+|\s+$/g, '');
        if (trimmedText === wanted || String(opt.value) === wanted || rawText.indexOf(wanted) >= 0) {
          target = i;
          break;
        }
        continue;
      }
      if (by === 'index' && i === Number(want)) { target = i; break; }
      if (by === 'value' && String(opt.value) === wanted) { target = i; break; }
      if (by === 'label' && norm(opt.text) === norm(want)) { target = i; break; }
    }
    if (target < 0) return { ok: false, error: 'option_not_found' };
    el.selectedIndex = target;
    // 标准 Locator.Select 仍派发 input + change；旧工具链路只派发 change。
    var win = eventWindow(el);
    if (by !== 'legacy') {
      try { el.dispatchEvent(new win.Event('input', { bubbles: true })); } catch (e) {}
    }
    try { el.dispatchEvent(new win.Event('change', { bubbles: true })); } catch (e) {}
    return { ok: true, value: el.value, label: norm(el.options[target].text) };
  }

  function selectOption(spec, index, by, want) {
    var el = pick(spec, index);
    return el ? selectOptionElement(el, by, want) : { ok: false, error: 'detached' };
  }

  function focusElement(el) {
    if (!liveElement(el)) return { ok: false };
    try { el.focus(); } catch (e) { return { ok: false }; }
    return { ok: true };
  }

  function focus(spec, index) {
    var el = pick(spec, index);
    return el ? focusElement(el) : { ok: false };
  }

  function setEmptyElement(el) {
    if (!liveElement(el)) return { ok: false };
    var tag = (el.tagName || '').toLowerCase();
    try { el.focus(); } catch (e) {}
    try {
      if (tag === 'input' || tag === 'textarea') {
        var win = eventWindow(el);
        var proto = tag === 'textarea' ? win.HTMLTextAreaElement.prototype : win.HTMLInputElement.prototype;
        var desc = Object.getOwnPropertyDescriptor(proto, 'value');
        if (desc && desc.set) desc.set.call(el, '');
        else el.value = '';
      } else if (el.isContentEditable) {
        el.textContent = '';
      }
    } catch (e) { return { ok: false }; }
    fireElement(el, 'input');
    return { ok: true };
  }

  function setEmpty(spec, index) {
    var el = pick(spec, index);
    return el ? setEmptyElement(el) : { ok: false };
  }

  function fireElement(el, kind) {
    if (!liveElement(el)) return { ok: false };
    var win = eventWindow(el);
    try { el.dispatchEvent(new win.Event(kind, { bubbles: true })); } catch (e) { return { ok: false }; }
    return { ok: true };
  }

  function fire(spec, index, kind) {
    var el = pick(spec, index);
    return el ? fireElement(el, kind) : { ok: false };
  }

  function keyTargetElement(el) {
    if (!liveElement(el)) return { ok: false };
    try { el.focus(); } catch (e) {}
    return { ok: true };
  }

  function keyTarget(spec, index) {
    var el = pick(spec, index);
    return el ? keyTargetElement(el) : { ok: false };
  }

  // describeTarget 返回守卫判定所需的元数据（表单上下文/弹窗/禁用/外框）。
  // 字段与 Go 侧 ElementInfo 对齐；selector 语法任意，均由同一套匹配逻辑得出。
  function describeTarget(spec, index) {
    var el = pick(spec, index);
    if (!el) return { ok: false };
    var r = el.getBoundingClientRect();
    var tag = (el.tagName || '').toLowerCase();
    var tp = (tag === 'input' || tag === 'button') ? String(el.type || '') : '';
    var f = el.closest ? el.closest('form') : null;
    var inSearch = false;
    if (f) {
      var method = String(f.getAttribute('method') || 'get').toLowerCase();
      var action = String(f.getAttribute('action') || '').toLowerCase();
      var cls = (String(f.className || '') + ' ' + String(f.id || '')).toLowerCase();
      inSearch = (method === 'get' && action.indexOf('delete') < 0 && action.indexOf('save') < 0 && action.indexOf('submit') < 0) ||
        /search|query|filter/.test(cls);
    }
    var inModal = !!(el.closest && el.closest('dialog,[role="dialog"],.modal,.el-dialog,.ant-modal,.ivu-modal,.layui-layer,.el-picker-panel,.ant-picker-dropdown,.datepicker'));
    var label = String(el.getAttribute('aria-label') || el.innerText || el.value || el.getAttribute('placeholder') || '');
    label = label.replace(/\s+/g, ' ').replace(/^\s+|\s+$/g, '').slice(0, 80);
    return {
      ok: true,
      id: index,
      tag: tag,
      type: tp,
      role: implicitRole(el),
      label: label,
      in_search_form: inSearch,
      in_modal: inModal,
      disabled: !!el.disabled,
      // 这两项供只读守卫判断"点击宿主会不会落入内部控件"。
      is_frame: tag === 'iframe' || tag === 'frame' || tag === 'object' || tag === 'embed',
      has_shadow: !!el.shadowRoot,
      rect: { x: r.left, y: r.top, w: r.width, h: r.height }
    };
  }

  function frameURL() {
    try { return location.href; } catch (e) { return ''; }
  }

  function ping() { return { version: VERSION, url: frameURL() }; }

  window.__w7h_sel = {
    frameOwner: frameOwner,
    frameLocal: frameLocal,
    frameOffset: frameOffset,
    scrollFrameOwner: scrollFrameOwner,
    version: VERSION,
    findAll: findAll,
    resolveElement: resolveElement,
    infoElement: infoElement,
    closedCandidate: closedCandidate,
    scrollElementIntoView: scrollElementIntoView,
    scrollContainerElement: scrollContainerElement,
    centerElement: centerElement,
    prepareFillElement: prepareFillElement,
    textElement: textElement,
    attributeElement: attributeElement,
    checkedStateElement: checkedStateElement,
    selectOptionElement: selectOptionElement,
    focusElement: focusElement,
    setEmptyElement: setEmptyElement,
    fireElement: fireElement,
    keyTargetElement: keyTargetElement,
    scroll: scroll,
    scrollElement: scrollElement,
    center: center,
    prepareFill: prepareFill,
    text: text,
    attribute: attribute,
    checkedState: checkedState,
    selectOption: selectOption,
    focus: focus,
    setEmpty: setEmpty,
    fire: fire,
    keyTarget: keyTarget,
    describeTarget: describeTarget,
    roleOf: implicitRole,
    describe: describe,
    stableSelector: stableSelector,
    ping: ping
  };
  return { injected: true, version: VERSION };
})()
