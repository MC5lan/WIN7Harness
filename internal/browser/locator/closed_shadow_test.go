package locator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"

	"win7harness/internal/browser/core"
)

type closedFake struct {
	mu         sync.Mutex
	calls      []string
	params     map[string][]map[string]interface{}
	contextID  int
	root       map[string]interface{}
	ownerDocs  map[int64]map[string]interface{}
	searchIDs  []int64
	nodeDescs  map[int64]map[string]interface{}
	matches    map[int64]bool
	failMethod map[string]error
}

func newClosedFake() *closedFake {
	return &closedFake{
		contextID:  42,
		params:     map[string][]map[string]interface{}{},
		root:       closedDocumentTree(),
		ownerDocs:  map[int64]map[string]interface{}{},
		nodeDescs:  map[int64]map[string]interface{}{},
		matches:    map[int64]bool{},
		failMethod: map[string]error{},
	}
}

func (f *closedFake) ContextID() int { return f.contextID }

func (f *closedFake) record(method string, params interface{}) {
	m := map[string]interface{}{}
	if params != nil {
		b, _ := json.Marshal(params)
		_ = json.Unmarshal(b, &m)
	}
	f.mu.Lock()
	f.calls = append(f.calls, method)
	f.params[method] = append(f.params[method], m)
	f.mu.Unlock()
}

func (f *closedFake) Call(ctx context.Context, method string, params, out interface{}) error {
	f.record(method, params)
	f.mu.Lock()
	if err := f.failMethod[method]; err != nil {
		f.mu.Unlock()
		return err
	}
	var reply interface{}
	switch method {
	case "DOM.getDocument":
		reply = map[string]interface{}{"root": f.root}
	case "DOM.getFrameOwner":
		reply = map[string]interface{}{"backendNodeId": 50}
	case "DOM.describeNode":
		pm := map[string]interface{}{}
		b, _ := json.Marshal(params)
		_ = json.Unmarshal(b, &pm)
		if id := int64Value(pm["nodeId"]); id > 0 {
			node := f.nodeDescs[id]
			if node == nil {
				f.mu.Unlock()
				return errors.New("Could not find node")
			}
			reply = map[string]interface{}{"node": node}
		} else if id := int64Value(pm["backendNodeId"]); id > 0 {
			reply = map[string]interface{}{"node": map[string]interface{}{
				"nodeId": 50, "backendNodeId": id, "nodeType": 1, "nodeName": "IFRAME",
				"contentDocument": f.ownerDocs[id],
			}}
		} else {
			f.mu.Unlock()
			return errors.New("missing node")
		}
	case "DOM.performSearch":
		reply = map[string]interface{}{"searchId": "search-1", "resultCount": len(f.searchIDs)}
	case "DOM.getSearchResults":
		pm := map[string]interface{}{}
		b, _ := json.Marshal(params)
		_ = json.Unmarshal(b, &pm)
		from := int(int64Value(pm["fromIndex"]))
		to := int(int64Value(pm["toIndex"]))
		if from < 0 {
			from = 0
		}
		if to > len(f.searchIDs) {
			to = len(f.searchIDs)
		}
		var ids []int64
		if from < to {
			ids = append(ids, f.searchIDs[from:to]...)
		}
		reply = map[string]interface{}{"nodeIds": ids}
	case "DOM.pushNodesByBackendIdsToFrontend":
		pm := map[string]interface{}{}
		b, _ := json.Marshal(params)
		_ = json.Unmarshal(b, &pm)
		ids, _ := pm["backendNodeIds"].([]interface{})
		outIDs := make([]int64, 0, len(ids))
		for i := range ids {
			outIDs = append(outIDs, int64(100+i))
		}
		reply = map[string]interface{}{"nodeIds": outIDs}
	case "DOM.resolveNode":
		pm := map[string]interface{}{}
		b, _ := json.Marshal(params)
		_ = json.Unmarshal(b, &pm)
		id := int64Value(pm["backendNodeId"])
		reply = map[string]interface{}{"object": map[string]interface{}{"objectId": fmt.Sprintf("obj-%d", id)}}
	case "Runtime.releaseObject", "DOM.discardSearchResults":
		reply = nil
	default:
		reply = nil
	}
	f.mu.Unlock()
	if out != nil && reply != nil {
		b, err := json.Marshal(reply)
		if err != nil {
			return err
		}
		return json.Unmarshal(b, out)
	}
	return nil
}

func (f *closedFake) EvaluateObject(ctx context.Context, expr string, byValue bool) (RemoteObject, error) {
	return RemoteObject{}, nil
}

func (f *closedFake) CallFunctionOn(ctx context.Context, objectID, declaration string, args []interface{}, byValue bool) (RemoteObject, error) {
	f.record("Runtime.callFunctionOn", map[string]interface{}{"objectId": objectID, "declaration": declaration})
	f.mu.Lock()
	defer f.mu.Unlock()
	backend := int64(0)
	_, _ = fmt.Sscanf(objectID, "obj-%d", &backend)
	matched := f.matches[backend]
	value := map[string]interface{}{"ok": true, "matches": matched}
	if matched {
		value["info"] = map[string]interface{}{
			"index": 0, "tag": "button", "text": "Closed", "id": "closed",
			"testid": "", "name": "", "type": "button", "placeholder": "",
			"role": "button", "a11y": "Closed", "value": "", "checked": false,
			"visible": true, "enabled": true, "editable": false,
			"rect":    map[string]interface{}{"x": 1, "y": 2, "w": 30, "h": 20},
			"blocker": "", "stable_sel": "#closed",
		}
	}
	b, _ := json.Marshal(value)
	return RemoteObject{Value: b}, nil
}

func int64Value(v interface{}) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	case string:
		var out int64
		_, _ = fmt.Sscanf(n, "%d", &out)
		return out
	}
	return 0
}

func closedDocumentTree() map[string]interface{} {
	text := map[string]interface{}{"nodeId": 22, "backendNodeId": 22, "nodeType": 3, "nodeName": "#text"}
	closedBtn := map[string]interface{}{
		"nodeId": 21, "backendNodeId": 21, "nodeType": 1, "nodeName": "BUTTON",
		"children": []interface{}{text},
	}
	closedRoot := map[string]interface{}{
		"nodeId": 20, "backendNodeId": 20, "nodeType": 11, "nodeName": "#document-fragment",
		"shadowRootType": "closed", "children": []interface{}{closedBtn},
	}
	host := map[string]interface{}{
		"nodeId": 10, "backendNodeId": 10, "nodeType": 1, "nodeName": "DIV",
		"shadowRoots": []interface{}{closedRoot},
	}
	light := map[string]interface{}{"nodeId": 11, "backendNodeId": 11, "nodeType": 1, "nodeName": "BUTTON"}
	body := map[string]interface{}{
		"nodeId": 3, "backendNodeId": 3, "nodeType": 1, "nodeName": "BODY",
		"children": []interface{}{host, light},
	}
	html := map[string]interface{}{
		"nodeId": 2, "backendNodeId": 2, "nodeType": 1, "nodeName": "HTML",
		"children": []interface{}{body},
	}
	return map[string]interface{}{
		"nodeId": 1, "backendNodeId": 1, "nodeType": 9, "nodeName": "#document",
		"frameId": "root", "children": []interface{}{html},
	}
}

func (f *closedFake) callsOf(method string) []map[string]interface{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]interface{}(nil), f.params[method]...)
}

func (f *closedFake) callSequence() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func TestClosedShadowSearchPathAndBackendID(t *testing.T) {
	f := newClosedFake()
	// 999 不在 getDocument 返回的 nodeId 树中，覆盖 describeNode 兜底映射。
	f.nodeDescs[999] = map[string]interface{}{
		"nodeId": 0, "backendNodeId": 21, "nodeType": 1, "nodeName": "BUTTON",
	}
	f.searchIDs = []int64{11, 999}
	f.matches[21] = true

	res, err := FindClosedShadow(context.Background(), f, f, Spec{Kind: KindCSS, Value: "#closed"}, "root", "root", 42)
	if err != nil {
		t.Fatalf("FindClosedShadow: %v", err)
	}
	if len(res.Matches) != 1 || res.Matches[0].BackendNodeID != 21 {
		t.Fatalf("结果应只含 closed button backend 21：%+v", res.Matches)
	}
	seq := f.callSequence()
	want := []string{
		"DOM.getDocument", "DOM.performSearch", "DOM.getSearchResults",
		"DOM.describeNode", "DOM.pushNodesByBackendIdsToFrontend",
		"DOM.resolveNode", "Runtime.callFunctionOn", "DOM.discardSearchResults",
	}
	pos := 0
	for _, method := range want {
		found := false
		for pos < len(seq) {
			if seq[pos] == method {
				found = true
				pos++
				break
			}
			pos++
		}
		if !found {
			t.Fatalf("缺少 AC-1 调用 %s；顺序=%v", method, seq)
		}
	}
	docParams := f.callsOf("DOM.getDocument")[0]
	if int64Value(docParams["depth"]) != -1 || docParams["pierce"] != true {
		t.Fatalf("getDocument 参数异常：%+v", docParams)
	}
	searchParams := f.callsOf("DOM.performSearch")[0]
	if searchParams["query"] != "closed" || searchParams["includeUserAgentShadowDOM"] != true {
		t.Fatalf("performSearch 参数异常：%+v", searchParams)
	}
	push := f.callsOf("DOM.pushNodesByBackendIdsToFrontend")[0]
	ids, _ := push["backendNodeIds"].([]interface{})
	if len(ids) != 1 || int64Value(ids[0]) != 21 {
		t.Fatalf("push backendNodeIds 异常：%+v", push)
	}
	resolve := f.callsOf("DOM.resolveNode")[0]
	if int64Value(resolve["backendNodeId"]) != 21 || int64Value(resolve["executionContextId"]) != 42 {
		t.Fatalf("resolveNode 未指定目标 frame world：%+v", resolve)
	}
}

func TestClosedShadowFrameAndScopeFailClosed(t *testing.T) {
	// 同进程 iframe 通过 getFrameOwner 取得子 frame 文档；不能让主文档结果混入。
	f := newClosedFake()
	f.root = map[string]interface{}{
		"nodeId": 1, "backendNodeId": 1, "nodeType": 9, "nodeName": "#document",
		"frameId": "root",
	}
	child := closedDocumentTree()
	f.ownerDocs[50] = child
	f.nodeDescs[21] = map[string]interface{}{"nodeId": 0, "backendNodeId": 21, "nodeType": 1, "nodeName": "BUTTON"}
	f.searchIDs = []int64{21}
	f.matches[21] = true
	res, err := FindClosedShadow(context.Background(), f, f, Spec{Kind: KindCSS, Value: "button"}, "child", "root", 42)
	if err != nil || len(res.Matches) != 1 {
		t.Fatalf("子 frame closed 查找失败：res=%+v err=%v", res, err)
	}
	if len(f.callsOf("DOM.getFrameOwner")) != 1 {
		t.Fatalf("同进程 iframe 应查询 frame owner：%v", f.callSequence())
	}

	scoped := newClosedFake()
	_, err = FindClosedShadow(context.Background(), scoped, scoped,
		Spec{Kind: KindCSS, Value: "#closed", Scope: []core.ScopeStep{{Kind: "shadow", Selector: "#host"}}}, "root", "root", 42)
	if !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("非空 scope 应 fail closed unsupported，实际 %v", err)
	}
	if len(scoped.calls) != 0 {
		t.Fatalf("非空 scope 不应发出 CDP 查找：%v", scoped.calls)
	}

	missing := newClosedFake()
	missing.failMethod["DOM.getDocument"] = errors.New("Method not found")
	_, err = FindClosedShadow(context.Background(), missing, missing, Spec{Kind: KindCSS, Value: "#closed"}, "root", "root", 42)
	if !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺失 DOM 能力应返回 unsupported，实际 %v", err)
	}
}

func TestClosedShadowSelectorQueryMapping(t *testing.T) {
	cases := []struct {
		spec Spec
		want string
	}{
		{Spec{Kind: KindCSS, Value: "#closed"}, "closed"},
		{Spec{Kind: KindText, Value: "hello"}, "hello"},
		{Spec{Kind: KindRole, Role: "button", Name: "提交"}, "提交"},
		{Spec{Kind: KindLabel, Value: "姓名"}, "姓名"},
		{Spec{Kind: KindPlaceholder, Value: "请输入"}, "请输入"},
		{Spec{Kind: KindAlt, Value: "图标"}, "图标"},
		{Spec{Kind: KindTitle, Value: "提示"}, "提示"},
		{Spec{Kind: KindTestID, Value: "item-1"}, "item-1"},
		{Spec{Kind: KindXPath, Value: "//button[@id='closed']"}, "closed"},
	}
	for _, tc := range cases {
		got, ok := closedSearchQuery(tc.spec)
		if !ok || got != tc.want {
			t.Fatalf("%s query=%q ok=%t，期望 %q", tc.spec.Kind, got, ok, tc.want)
		}
	}
	if got, ok := closedSearchQuery(Spec{Kind: KindRole, Role: "heading"}); ok || got != "" {
		t.Fatalf("无 name role 应退回树枚举，query=%q ok=%t", got, ok)
	}
}
func TestClosedShadowUsesDocumentIndexWithoutDescribeNode(t *testing.T) {
	f := newClosedFake()
	f.searchIDs = []int64{21}
	f.matches[21] = true

	res, err := FindClosedShadow(context.Background(), f, f, Spec{Kind: KindCSS, Value: "#closed"}, "root", "root", 42)
	if err != nil {
		t.Fatalf("FindClosedShadow: %v", err)
	}
	if len(res.Matches) != 1 || res.Matches[0].BackendNodeID != 21 {
		t.Fatalf("结果应含 closed button backend 21：%+v", res)
	}
	if got := len(f.callsOf("DOM.describeNode")); got != 0 {
		t.Fatalf("已知 nodeId 不应逐个 describeNode：%d", got)
	}
}

func TestClosedShadowTreeWithoutClosedRootSkipsSearch(t *testing.T) {
	f := newClosedFake()
	f.root = map[string]interface{}{
		"nodeId": 1, "backendNodeId": 1, "nodeType": 9, "nodeName": "#document",
		"frameId": "root", "children": []interface{}{
			map[string]interface{}{"nodeId": 2, "backendNodeId": 2, "nodeType": 1, "nodeName": "BODY"},
		},
	}
	res, err := FindClosedShadow(context.Background(), f, f, Spec{Kind: KindCSS, Value: "#closed"}, "root", "root", 42)
	if err != nil || len(res.Matches) != 0 {
		t.Fatalf("无 closed root 应返回空结果：res=%+v err=%v", res, err)
	}
	if got := len(f.callsOf("DOM.performSearch")); got != 0 {
		t.Fatalf("无 closed root 不应 performSearch：%d", got)
	}
	if got := len(f.callsOf("DOM.getDocument")); got != 1 {
		t.Fatalf("应读取文档树一次：%d", got)
	}
}

func TestClosedShadowRequiresExecutionContextID(t *testing.T) {
	f := newClosedFake()
	_, err := FindClosedShadow(context.Background(), f, f, Spec{Kind: KindCSS, Value: "#closed"}, "root", "root", 0)
	if !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("有 closed 候选但 executionContextId=0 应 fail closed unsupported，实际 %v", err)
	}
	if got := len(f.callsOf("DOM.performSearch")); got != 0 {
		t.Fatalf("缺少 executionContextId 不应继续搜索：%d", got)
	}
	if got := len(f.callsOf("DOM.resolveNode")); got != 0 {
		t.Fatalf("缺少 executionContextId 不应解析节点：%d", got)
	}
}
