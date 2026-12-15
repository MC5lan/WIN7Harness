package page

import (
	"context"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/locator"
)

// findMatches 先走页面内 open shadow 引擎；只有它完全没有匹配时才启用
// closed shadow root 的 CDP 旁路。这样 open shadow 行为与既有 TestCoreE2E
// 保持完全不变，也避免为普通选择器承担 pierce/performSearch 开销。
func (l *Locator) findMatches(ctx context.Context, route locatorRoute, spec locator.Spec) ([]locator.Match, []locator.ClosedMatch, error) {
	res, err := locator.FindAll(ctx, route.evaluator, spec)
	if err != nil {
		// 显式 Scope 进入 closed host 时，页面脚本只能看到 frame_not_found；
		// closed 旁路无法在保持作用域的前提下进入 closed root，按能力缺失
		// fail closed，避免误退到主文档或最终伪装成普通超时。
		if len(spec.Scope) != 0 && core.IsCode(err, core.CodeNotVisible) {
			return nil, nil, core.NewUnsupported("locator", "closed shadow root 作用域链")
		}
		return nil, nil, err
	}
	if len(res.Matches) > 0 {
		return res.Matches, nil, nil
	}
	if route.world.session == nil || route.world.session.conn == nil {
		return nil, nil, core.NewUnsupported("locator", "closed shadow root 所属 frame session")
	}
	closed, err := locator.FindClosedShadow(ctx, route.world.session.conn, route.world,
		spec, route.frameID, route.world.session.root, route.world.contextID)
	if err != nil {
		return nil, nil, err
	}
	return nil, closed.Matches, nil
}

func closedMatchList(matches []locator.ClosedMatch) []locator.Match {
	out := make([]locator.Match, 0, len(matches))
	for _, m := range matches {
		out = append(out, m.Match)
	}
	return out
}

func (l *Locator) strictClosedError(op string, matches []locator.ClosedMatch) error {
	return l.strictError(op, closedMatchList(matches))
}

func (l *Locator) pickClosedMatch(matches []locator.ClosedMatch) (locator.ClosedMatch, bool) {
	if !l.narrowed {
		if len(matches) == 0 {
			return locator.ClosedMatch{}, false
		}
		return matches[0], true
	}
	idx := l.index
	if idx < 0 {
		idx = len(matches) + idx
	}
	if idx < 0 || idx >= len(matches) {
		return locator.ClosedMatch{}, false
	}
	return matches[idx], true
}

// captureClosedHandle 把 closed shadow 的候选 backendNodeId 复用 SPEC-037
// 的 backend 句柄生命周期。closed 命中不能用 captureSelectorHandle：
// 后者会再次调用页面内 __w7h_sel.resolveElement，而 closed root 对页面脚本
// 不可见。句柄固定 specOK=false，失效后不能跨 world 重新按选择器解析。
func captureClosedHandle(ctx context.Context, p *Page, route locatorRoute, original locator.Spec, raw string, cm locator.ClosedMatch, narrowed bool, narrowIndex int) (*ElementHandle, error) {
	h, err := captureBackendHandle(ctx, p, route, cm.BackendNodeID)
	if err != nil {
		return nil, err
	}
	if !identityOfMatch(cm.Match).sameTarget(h.identity, false) {
		p.disposeHandle(ctx, h)
		return nil, core.NewDetached("locator", raw, "closed shadow 候选与解析后的语义身份不一致")
	}
	h.raw = raw
	h.spec = cloneSpec(original)
	h.specOK = false
	h.index = cm.Match.Index
	h.narrowed = narrowed
	h.narrowIndex = narrowIndex
	return h, nil
}
