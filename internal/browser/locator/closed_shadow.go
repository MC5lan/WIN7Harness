package locator

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"

	"win7harness/internal/browser/core"
)

// closed_shadow.go 负责 closed shadow root 的 CDP 旁路定位。
//
// 选择器到 DOM.performSearch 的映射（performSearch 不是 CSS/XPath 引擎，
// 它按节点名、属性和文本做普通文本检索；下列 query 仅用于取候选，最终
// 语义由目标 isolated world 中的 closedCandidate() 精确过滤）：
//
//   - css：取最右侧复合选择器中的 id、属性值、class、属性名或标签名作为
//     query；完整 CSS 由 Element.matches() 校验。带逗号的并集、只含
//     :is/:where/pseudo 的复合选择器没有安全的单一 token，会退回 closed
//     root 树枚举，而不是退回主文档。
//   - text：以 text= 的原文作为 query；performSearch 可能只返回 #text 节点，
//     这里把节点提升到最近的元素父级，再按 inject.js 的 compact 子串和
//     “最深匹配”语义过滤。
//   - role：有 name 时以 name 为 query；没有 name 时无法用一个标签 token
//     覆盖全部同 role 标签，退回 closed root 树枚举。精确匹配使用隐式 role 与可访问名。
//   - label：以标签文本作为 query；目标控件通过 root 内 label[for] 或
//     closest(label) 关联，再按标签子串语义过滤。
//   - placeholder：以 placeholder 值作为 query，并按与 open 路径一致的包含语义校验属性。
//   - alt：以 alt 值作为 query，并精确校验 alt 属性。
//   - title：以 title 值作为 query，并精确校验 title 属性。
//   - testid：以 data-testid 值作为 query，并精确校验 data-testid。
//   - xpath：从 XPath 的最后一步提取标签名或谓词字面量作为 query；
//     常见单步 //tag[predicate]（@attr、text()、contains()、位置）在
//     closed root 候选上由 JS 校验；多步路径/复杂轴不支持并 fail closed。
//
// 未决项：performSearch 对长文本、复杂 :has/:not 组合和跨 closed root 的
// label[for] 关联的候选召回不保证完整；这些情况宁可返回无匹配，再由调用方
// 等待超时/报 not_visible，也不拿宿主或主文档元素替代。
//
// 路径约束见 SPEC-038 AC-1：getDocument → performSearch → getSearchResults
// → pushNodesByBackendIdsToFrontend → resolveNode(executionContextId)。

// CDPConn 是 closed shadow 查找所需的 CDP 调用能力。page 层的 frameSession.conn
// 直接满足它；locator 不依赖 page 包。
type CDPConn interface {
	Call(ctx context.Context, method string, params, out interface{}) error
}

// ClosedMatch 是一条 closed shadow 匹配及其真实 backendNodeId。
// 调用方必须使用 BackendNodeID 建立 backend 句柄，不能把前端 nodeId 当 backend。
type ClosedMatch struct {
	Match         Match `json:"match"`
	BackendNodeID int64 `json:"backendNodeId"`
}

// ClosedFindResult 是 closed shadow 候选查找结果。
type ClosedFindResult struct {
	Matches []ClosedMatch `json:"matches"`
}

const (
	maxClosedSearchResults = 2000
	maxClosedCandidates    = 500
	closedCleanupTimeout   = 100 * time.Millisecond
	closedCandidateDecl    = "function(spec){return window.__w7h_sel && window.__w7h_sel.closedCandidate ? window.__w7h_sel.closedCandidate(this, spec) : null;}"
)

type closedDOMNode struct {
	NodeID          int64           `json:"nodeId"`
	BackendNodeID   int64           `json:"backendNodeId"`
	NodeType        int             `json:"nodeType"`
	ShadowRootType  string          `json:"shadowRootType"`
	FrameID         string          `json:"frameId"`
	Children        []closedDOMNode `json:"children"`
	ShadowRoots     []closedDOMNode `json:"shadowRoots"`
	ContentDocument *closedDOMNode  `json:"contentDocument"`
}

type closedTreeNode struct {
	backend       int64
	nodeType      int
	parentElement int64
	closed        bool
}

type closedTree struct {
	nodes          map[int64]closedTreeNode
	byNodeID       map[int64]int64
	closedElements []int64
}

// FindClosedShadow 仅在普通页面引擎已经找不到元素时由 page 层调用。
// 它只搜索 frameID 对应的文档；rootFrameID 是当前 CDP session 的根 frame，
// 用于区分同进程 iframe（需要 DOM.getFrameOwner）和 OOPIF/主 frame。
func FindClosedShadow(ctx context.Context, conn CDPConn, ev ObjectEvaluator, spec Spec, frameID, rootFrameID string, executionContextID int) (ClosedFindResult, error) {
	if conn == nil || ev == nil {
		return ClosedFindResult{}, core.NewUnsupported("locator", "closed shadow root CDP 能力")
	}
	// Scope 的 shadow 步骤针对 open shadow；closed root 不在页面脚本可见范围，
	// 忽略 Scope 会扩大搜索范围。这里 fail closed，绝不回退主文档。
	if len(spec.Scope) != 0 || len(spec.Frames) != 0 {
		return ClosedFindResult{}, core.NewUnsupported("locator", "closed shadow root 作用域链")
	}

	query, _ := closedSearchQuery(spec)
	if strings.TrimSpace(query) == "" {
		query = "*"
	}

	var doc struct {
		Root closedDOMNode `json:"root"`
	}
	if err := conn.Call(ctx, "DOM.getDocument", map[string]interface{}{
		"depth": -1, "pierce": true,
	}, &doc); err != nil {
		return ClosedFindResult{}, closedCapabilityError("DOM.getDocument", err)
	}
	root, direct, err := closedFrameRoot(ctx, conn, doc.Root, frameID, rootFrameID)
	if err != nil {
		return ClosedFindResult{}, err
	}
	// 全量文档索引将 getSearchResults 的前端 nodeId 直接映射为 backendNodeId，
	// 避免逐个候选额外发起 DOM.describeNode；目标 frame 与当前文档一致时直接复用。
	documentIndex := newClosedTree(doc.Root)
	tree := documentIndex
	if !direct {
		tree = newClosedTree(root)
	}
	if len(tree.closedElements) == 0 {
		// 目标 frame 没有 closed root，不存在可定位的 closed 候选。
		return ClosedFindResult{}, nil
	}
	if executionContextID <= 0 {
		// 已有 closed 候选时必须指定目标 frame 的 executionContextId，
		// 不得退回到默认执行上下文解析。
		return ClosedFindResult{}, core.NewUnsupported("locator", "closed shadow root 缺少目标 frame executionContextId")
	}

	var search struct {
		SearchID    string `json:"searchId"`
		ResultCount int    `json:"resultCount"`
	}
	if err := conn.Call(ctx, "DOM.performSearch", map[string]interface{}{
		"query": query, "includeUserAgentShadowDOM": true,
	}, &search); err != nil {
		return ClosedFindResult{}, closedCapabilityError("DOM.performSearch", err)
	}
	if search.SearchID != "" {
		defer func() {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), closedCleanupTimeout)
			defer cancel()
			_ = conn.Call(cleanupCtx, "DOM.discardSearchResults", map[string]interface{}{"searchId": search.SearchID}, nil)
		}()
	}

	searchBackends := make([]int64, 0)
	if search.ResultCount > 0 {
		ids, err := closedSearchNodeIDs(ctx, conn, search.SearchID, search.ResultCount)
		if err != nil {
			return ClosedFindResult{}, err
		}
		for _, id := range ids {
			backend, ok := closedBackendForSearchID(ctx, conn, tree, documentIndex, id)
			if ok {
				searchBackends = appendUniqueBackend(searchBackends, backend)
			}
		}
	}

	matches, err := closedEvaluateBackends(ctx, conn, ev, spec, searchBackends, executionContextID)
	if err != nil {
		return ClosedFindResult{}, err
	}
	if len(matches) > 0 {
		return ClosedFindResult{Matches: matches}, nil
	}

	// 普通 query（例如仅由 pseudo 构成的 CSS、复杂 XPath）可能召回不到目标。
	// 只在已经调用完整 AC-1 路径且没有任何精确匹配时，才对目标 frame 的
	// closed root 树做一次有上限的枚举；仍然不搜索主文档或宿主元素。
	fallback := make([]int64, 0)
	for _, backend := range tree.closedElements {
		if !containsBackend(searchBackends, backend) {
			fallback = append(fallback, backend)
			if len(fallback) >= maxClosedCandidates {
				break
			}
		}
	}
	if len(fallback) == 0 {
		return ClosedFindResult{}, nil
	}
	matches, err = closedEvaluateBackends(ctx, conn, ev, spec, fallback, executionContextID)
	if err != nil {
		return ClosedFindResult{}, err
	}
	return ClosedFindResult{Matches: matches}, nil
}

func closedSearchQuery(spec Spec) (string, bool) {
	switch spec.Kind {
	case KindCSS:
		return cssSearchToken(spec.Value)
	case KindText:
		return spec.Value, true
	case KindRole:
		if strings.TrimSpace(spec.Name) != "" {
			return spec.Name, true
		}
		// 无 name 的 role 可能对应多种标签，不能只猜一个 query token。
		return "", false
	case KindLabel, KindPlaceholder, KindAlt, KindTitle, KindTestID:
		return spec.Value, true
	case KindXPath:
		return xpathSearchToken(spec.Value)
	default:
		return "", false
	}
}

func closedFrameRoot(ctx context.Context, conn CDPConn, root closedDOMNode, frameID, rootFrameID string) (closedDOMNode, bool, error) {
	if frameID == "" || frameID == rootFrameID || root.FrameID == frameID {
		return root, true, nil
	}
	var owner struct {
		BackendNodeID int64 `json:"backendNodeId"`
	}
	if err := conn.Call(ctx, "DOM.getFrameOwner", map[string]interface{}{"frameId": frameID}, &owner); err != nil {
		return closedDOMNode{}, false, closedCapabilityError("DOM.getFrameOwner", err)
	}
	if owner.BackendNodeID <= 0 {
		return closedDOMNode{}, false, core.NewNotVisible("locator", frameID, "frame owner 没有 backendNodeId")
	}
	var described struct {
		Node closedDOMNode `json:"node"`
	}
	if err := conn.Call(ctx, "DOM.describeNode", map[string]interface{}{
		"backendNodeId": owner.BackendNodeID, "depth": -1, "pierce": true,
	}, &described); err != nil {
		return closedDOMNode{}, false, closedCapabilityError("DOM.describeNode", err)
	}
	if described.Node.ContentDocument == nil {
		return closedDOMNode{}, false, core.NewNotVisible("locator", frameID, "目标 frame 文档不可用")
	}
	return *described.Node.ContentDocument, false, nil
}

func newClosedTree(root closedDOMNode) *closedTree {
	t := &closedTree{
		nodes:    map[int64]closedTreeNode{},
		byNodeID: map[int64]int64{},
	}
	t.walk(root, false, 0)
	return t
}

func (t *closedTree) walk(node closedDOMNode, inClosed bool, parentElement int64) {
	closed := inClosed || strings.EqualFold(node.ShadowRootType, "closed")
	if node.NodeID > 0 {
		if node.BackendNodeID > 0 {
			t.byNodeID[node.NodeID] = node.BackendNodeID
		} else if _, ok := t.byNodeID[node.NodeID]; !ok && node.BackendNodeID == 0 {
			t.byNodeID[node.NodeID] = 0
		}
	}
	if node.BackendNodeID > 0 {
		if node.NodeType == 1 {
			if closed {
				t.closedElements = append(t.closedElements, node.BackendNodeID)
			}
		}
		t.nodes[node.BackendNodeID] = closedTreeNode{
			backend: node.BackendNodeID, nodeType: node.NodeType,
			parentElement: parentElement, closed: closed,
		}
		if node.NodeType == 1 {
			parentElement = node.BackendNodeID
		}
	}
	for _, child := range node.Children {
		t.walk(child, closed, parentElement)
	}
	for _, shadow := range node.ShadowRoots {
		t.walk(shadow, closed, parentElement)
	}
}

func (t *closedTree) candidateBackend(backend int64) (int64, bool) {
	n, ok := t.nodes[backend]
	if !ok {
		return 0, false
	}
	if n.nodeType == 1 && n.closed {
		return n.backend, true
	}
	if n.parentElement > 0 {
		if p, ok := t.nodes[n.parentElement]; ok && p.nodeType == 1 && p.closed {
			return p.backend, true
		}
	}
	return 0, false
}

func closedSearchNodeIDs(ctx context.Context, conn CDPConn, searchID string, count int) ([]int64, error) {
	if count > maxClosedSearchResults {
		count = maxClosedSearchResults
	}
	out := make([]int64, 0, count)
	const pageSize = 100
	for from := 0; from < count; from += pageSize {
		to := from + pageSize
		if to > count {
			to = count
		}
		var res struct {
			NodeIDs []int64 `json:"nodeIds"`
		}
		if err := conn.Call(ctx, "DOM.getSearchResults", map[string]interface{}{
			"searchId": searchID, "fromIndex": from, "toIndex": to,
		}, &res); err != nil {
			return nil, closedCapabilityError("DOM.getSearchResults", err)
		}
		out = append(out, res.NodeIDs...)
	}
	return out, nil
}

func closedBackendForSearchID(ctx context.Context, conn CDPConn, tree, documentIndex *closedTree, id int64) (int64, bool) {
	if documentIndex != nil {
		if backend, ok := documentIndex.byNodeID[id]; ok && backend > 0 {
			return tree.candidateBackend(backend)
		}
	}
	var described struct {
		Node closedDOMNode `json:"node"`
	}
	err := conn.Call(ctx, "DOM.describeNode", map[string]interface{}{"nodeId": id, "depth": 0}, &described)
	if err != nil {
		// 某些 Chromium 版本的 search result 已带 backend id；只有它确实
		// 属于目标 frame 的 closed root 时才能继续，绝不把无法验证的节点
		// 交给 resolveNode。
		if b, ok := tree.byNodeID[id]; ok && b > 0 {
			return tree.candidateBackend(b)
		}
		return tree.candidateBackend(id)
	}
	backend := described.Node.BackendNodeID
	if backend == 0 {
		if b, ok := tree.byNodeID[described.Node.NodeID]; ok {
			backend = b
		}
	}
	if backend == 0 {
		if b, ok := tree.byNodeID[id]; ok {
			backend = b
		}
	}
	if backend == 0 {
		backend = id
	}
	return tree.candidateBackend(backend)
}

func closedEvaluateBackends(ctx context.Context, conn CDPConn, ev ObjectEvaluator, spec Spec, backends []int64, executionContextID int) ([]ClosedMatch, error) {
	if len(backends) == 0 {
		return nil, nil
	}
	backends = uniqueBackends(backends)
	if err := conn.Call(ctx, "DOM.pushNodesByBackendIdsToFrontend", map[string]interface{}{
		"backendNodeIds": backends,
	}, nil); err != nil {
		return nil, closedCapabilityError("DOM.pushNodesByBackendIdsToFrontend", err)
	}

	out := make([]ClosedMatch, 0)
	for _, backend := range backends {
		params := map[string]interface{}{
			"backendNodeId":      backend,
			"executionContextId": executionContextID,
		}
		var resolved struct {
			Object struct {
				ObjectID string `json:"objectId"`
			} `json:"object"`
		}
		if err := conn.Call(ctx, "DOM.resolveNode", params, &resolved); err != nil {
			if isClosedUnsupported(err) {
				return nil, closedCapabilityError("DOM.resolveNode", err)
			}
			continue
		}
		objectID := resolved.Object.ObjectID
		if objectID == "" {
			continue
		}
		remote, err := ev.CallFunctionOn(ctx, objectID, closedCandidateDecl, []interface{}{spec}, true)
		cleanupCtx, cancel := context.WithTimeout(context.Background(), closedCleanupTimeout)
		_ = conn.Call(cleanupCtx, "Runtime.releaseObject", map[string]interface{}{"objectId": objectID}, nil)
		cancel()
		if err != nil {
			if isClosedUnsupported(err) {
				return nil, closedCapabilityError("Runtime.callFunctionOn", err)
			}
			continue
		}
		if len(remote.Value) == 0 || string(remote.Value) == "null" {
			continue
		}
		var candidate struct {
			OK      bool   `json:"ok"`
			Matches bool   `json:"matches"`
			Info    *Match `json:"info"`
		}
		if err := json.Unmarshal(remote.Value, &candidate); err != nil {
			return nil, fmt.Errorf("closed shadow 候选结果无法解析: %w", err)
		}
		if !candidate.OK || !candidate.Matches || candidate.Info == nil || candidate.Info.Tag == "" {
			continue
		}
		m := *candidate.Info
		m.Index = len(out)
		out = append(out, ClosedMatch{Match: m, BackendNodeID: backend})
		if len(out) >= maxClosedCandidates {
			break
		}
	}
	return out, nil
}

func closedCapabilityError(method string, err error) error {
	if isClosedUnsupported(err) {
		return core.NewUnsupported("locator", "closed shadow root: "+method)
	}
	return err
}

func isClosedUnsupported(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "-32601") || strings.Contains(msg, "method not found") ||
		strings.Contains(msg, "not supported") || strings.Contains(msg, "unsupported") ||
		strings.Contains(msg, "not implemented")
}

func appendUniqueBackend(list []int64, id int64) []int64 {
	if id <= 0 || containsBackend(list, id) {
		return list
	}
	return append(list, id)
}

func containsBackend(list []int64, id int64) bool {
	for _, got := range list {
		if got == id {
			return true
		}
	}
	return false
}

func uniqueBackends(list []int64) []int64 {
	out := make([]int64, 0, len(list))
	for _, id := range list {
		out = appendUniqueBackend(out, id)
	}
	return out
}

// cssSearchToken 只从最右侧复合选择器提取一个可安全用于 performSearch 的
// 普通文本 token。它不尝试实现完整 CSS 解析器；完整语义仍由 matches() 校验。
func cssSearchToken(selector string) (string, bool) {
	if cssTopLevelComma(selector) {
		// 并集必须同时覆盖多个分支；单个 token 会静默漏掉另一个分支。
		// 交给 closed root 树枚举，由 matches() 校验完整选择器。
		return "", false
	}
	subject := cssRightmostCompound(selector)
	if subject == "" {
		return "", false
	}
	var (
		id, class, attrName, attrValue, tag string
	)
	for i := 0; i < len(subject); {
		switch subject[i] {
		case '#':
			i++
			v, next := cssIdent(subject, i)
			if v != "" && id == "" {
				id = v
			}
			i = next
		case '.':
			i++
			v, next := cssIdent(subject, i)
			if v != "" && class == "" {
				class = v
			}
			i = next
		case '[':
			end := cssBracketEnd(subject, i)
			if end < 0 {
				return "", false
			}
			name, value := cssAttributeToken(subject[i+1 : end])
			if name != "" && attrName == "" {
				attrName = name
			}
			if value != "" && attrValue == "" {
				attrValue = value
			}
			i = end + 1
		case ':':
			// pseudo 段不属于普通属性 token；停止即可，已有 token 仍然有效。
			i = len(subject)
		default:
			if isCSSIdentStart(subject[i]) && tag == "" {
				v, next := cssIdent(subject, i)
				if v != "" {
					tag = v
				}
				i = next
			} else {
				i++
			}
		}
	}
	for _, v := range []string{id, attrValue, class, attrName, tag} {
		if v != "" {
			return v, true
		}
	}
	return "", false
}

func cssTopLevelComma(selector string) bool {
	var quote byte
	brackets, parens := 0, 0
	for i := 0; i < len(selector); i++ {
		c := selector[i]
		if quote != 0 {
			if c == '\\' && i+1 < len(selector) {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '[':
			brackets++
		case ']':
			if brackets > 0 {
				brackets--
			}
		case '(':
			parens++
		case ')':
			if parens > 0 {
				parens--
			}
		case ',':
			if brackets == 0 && parens == 0 {
				return true
			}
		}
	}
	return false
}
func cssRightmostCompound(selector string) string {
	start := 0
	brackets, parens := 0, 0
	var quote byte
	for i := 0; i < len(selector); i++ {
		c := selector[i]
		if quote != 0 {
			if c == '\\' && i+1 < len(selector) {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '[':
			brackets++
		case ']':
			if brackets > 0 {
				brackets--
			}
		case '(':
			parens++
		case ')':
			if parens > 0 {
				parens--
			}
		case '>', '+', '~', ',':
			if brackets == 0 && parens == 0 {
				start = i + 1
			}
		case ' ', '\t', '\r', '\n':
			if brackets == 0 && parens == 0 {
				start = i + 1
			}
		}
	}
	return strings.TrimSpace(selector[start:])
}

func cssBracketEnd(s string, start int) int {
	var quote byte
	for i := start + 1; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && i+1 < len(s) {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case ']':
			return i
		}
	}
	return -1
}

func cssAttributeToken(body string) (name, value string) {
	body = strings.TrimSpace(body)
	if body == "" {
		return "", ""
	}
	i := 0
	for i < len(body) && (unicode.IsLetter(rune(body[i])) || unicode.IsDigit(rune(body[i])) || body[i] == '-' || body[i] == '_' || body[i] == ':' || body[i] == '.') {
		i++
	}
	name = strings.TrimSpace(body[:i])
	rest := strings.TrimSpace(body[i:])
	if rest == "" {
		return name, ""
	}
	if strings.HasPrefix(rest, "=") {
		rest = strings.TrimSpace(rest[1:])
	} else if len(rest) >= 2 && strings.ContainsRune("~|^$*", rune(rest[0])) && rest[1] == '=' {
		rest = strings.TrimSpace(rest[2:])
	} else {
		return name, ""
	}
	if len(rest) >= 2 && rest[len(rest)-2] == ' ' && (rest[len(rest)-1] == 'i' || rest[len(rest)-1] == 'I') {
		rest = strings.TrimSpace(rest[:len(rest)-1])
	}
	if n := len(rest); n >= 2 && ((rest[0] == '"' && rest[n-1] == '"') || (rest[0] == '\'' && rest[n-1] == '\'')) {
		rest = rest[1 : n-1]
	}
	return name, cssUnescape(rest)
}

func cssIdent(s string, start int) (string, int) {
	var b strings.Builder
	i := start
	for i < len(s) {
		c := s[i]
		if c == '\\' && i+1 < len(s) {
			i++
			b.WriteByte(s[i])
			i++
			continue
		}
		if isCSSIdentPart(c) {
			b.WriteByte(c)
			i++
			continue
		}
		break
	}
	return b.String(), i
}

func cssUnescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isCSSIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}

func isCSSIdentPart(c byte) bool {
	return isCSSIdentStart(c) || (c >= '0' && c <= '9') || c == '-'
}

func xpathSearchToken(expr string) (string, bool) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return "", false
	}
	// 先取引号内的字面量；它通常来自 @id/@name/contains(text(),...)。
	var literals []string
	for i := 0; i < len(expr); i++ {
		if expr[i] != '\'' && expr[i] != '"' {
			continue
		}
		q := expr[i]
		start := i + 1
		j := start
		for j < len(expr) && expr[j] != q {
			j++
		}
		if j > start {
			literals = append(literals, expr[start:j])
		}
		i = j
	}
	if len(literals) > 0 {
		return literals[len(literals)-1], true
	}
	// 取最后一个 / 或 // 后的元素名，去掉谓词/函数。
	last := expr
	if i := strings.LastIndex(last, "/"); i >= 0 {
		last = last[i+1:]
	}
	last = strings.TrimSpace(last)
	if i := strings.IndexAny(last, "[( "); i >= 0 {
		last = last[:i]
	}
	last = strings.TrimSpace(last)
	if last != "" && last != "*" && last != "text()" {
		return last, true
	}
	return "", false
}
