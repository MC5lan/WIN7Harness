package llm

import (
	"encoding/json"
	"strings"

	"win7harness/internal/core"
)

// degradeBody 按当前协议选择降级规则：去掉被上游明确拒绝的高级参数后重发一次。
func (c *Client) degradeBody(body []byte, errMsg string) ([]byte, []string, bool) {
	switch c.protocol() {
	case core.ProtocolResponses:
		return degradeResponses(body, errMsg)
	case core.ProtocolAnthropic:
		return degradeAnthropic(body, errMsg)
	case core.ProtocolGemini:
		return degradeGemini(body, errMsg)
	default:
		return degrade(body, errMsg)
	}
}

func decodeJSONObject(body []byte) (map[string]json.RawMessage, bool) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil || m == nil {
		return nil, false
	}
	return m, true
}

func marshalJSONObject(m map[string]json.RawMessage) ([]byte, bool) {
	out, err := json.Marshal(m)
	if err != nil {
		return nil, false
	}
	return out, true
}

func lowContainsAny(low string, subs ...string) bool {
	for _, s := range subs {
		if strings.Contains(low, s) {
			return true
		}
	}
	return false
}

func deleteTopKey(m map[string]json.RawMessage, key string) bool {
	if _, ok := m[key]; !ok {
		return false
	}
	delete(m, key)
	return true
}

func degradeResponses(body []byte, errMsg string) ([]byte, []string, bool) {
	m, ok := decodeJSONObject(body)
	if !ok {
		return body, nil, false
	}
	low := strings.ToLower(errMsg)
	var stripped []string
	changed := false
	drop := func(key string) {
		if deleteTopKey(m, key) {
			stripped = append(stripped, key)
			changed = true
		}
	}
	if strings.Contains(low, "temperature") {
		drop("temperature")
	}
	if lowContainsAny(low, "reasoning", "thinking") {
		drop("reasoning")
	}
	if lowContainsAny(low, "tools", "tool_choice", "tool choice", "function") {
		drop("tools")
		drop("tool_choice")
	}
	if lowContainsAny(low, "max_output_tokens", "max_tokens", "max_completion") {
		drop("max_output_tokens")
	}
	if strings.Contains(low, "store") {
		drop("store")
	}
	if strings.Contains(low, "stream_options") {
		drop("stream_options")
	}
	if lowContainsAny(low, "streaming is not supported", "stream parameter", "stream is not supported") {
		drop("stream")
	}
	if !changed {
		return body, nil, false
	}
	out, ok := marshalJSONObject(m)
	if !ok {
		return body, nil, false
	}
	return out, stripped, true
}

func degradeAnthropic(body []byte, errMsg string) ([]byte, []string, bool) {
	m, ok := decodeJSONObject(body)
	if !ok {
		return body, nil, false
	}
	low := strings.ToLower(errMsg)
	var stripped []string
	changed := false
	drop := func(key string) {
		if deleteTopKey(m, key) {
			stripped = append(stripped, key)
			changed = true
		}
	}
	if lowContainsAny(low, "thinking", "budget_tokens", "reasoning") {
		drop("thinking")
	}
	if lowContainsAny(low, "cache_control", "cachecontrol") ||
		(strings.Contains(low, "cache") && strings.Contains(low, "control")) {
		if raw, ok := m["system"]; ok {
			var blocks []map[string]json.RawMessage
			if json.Unmarshal(raw, &blocks) == nil {
				removed := false
				for _, b := range blocks {
					if _, has := b["cache_control"]; has {
						delete(b, "cache_control")
						removed = true
					}
				}
				if removed {
					if nb, err := json.Marshal(blocks); err == nil {
						m["system"] = nb
						stripped = append(stripped, "system.cache_control")
						changed = true
					}
				}
			}
		}
	}
	if strings.Contains(low, "temperature") {
		drop("temperature")
	}
	if lowContainsAny(low, "tools", "tool_choice", "tool use is not supported", "tool calling", "function calling") {
		drop("tools")
		drop("tool_choice")
	}
	if lowContainsAny(low, "streaming is not supported", "stream is not supported", "stream parameter") {
		drop("stream")
	}
	if !changed {
		return body, nil, false
	}
	out, ok := marshalJSONObject(m)
	if !ok {
		return body, nil, false
	}
	return out, stripped, true
}

func degradeGemini(body []byte, errMsg string) ([]byte, []string, bool) {
	m, ok := decodeJSONObject(body)
	if !ok {
		return body, nil, false
	}
	low := strings.ToLower(errMsg)
	var stripped []string
	changed := false

	var gc map[string]json.RawMessage
	var gcDirty bool
	loadGC := func() {
		if gc != nil {
			return
		}
		gc = map[string]json.RawMessage{}
		if raw, ok := m["generationConfig"]; ok {
			_ = json.Unmarshal(raw, &gc)
		}
	}
	dropGC := func(key, label string) {
		loadGC()
		if deleteTopKey(gc, key) {
			gcDirty = true
			changed = true
			stripped = append(stripped, label)
		}
	}
	dropTop := func(key string) {
		if deleteTopKey(m, key) {
			stripped = append(stripped, key)
			changed = true
		}
	}

	if lowContainsAny(low, "thinkingconfig", "thinkingbudget", "thinking config", "thinking budget") {
		dropGC("thinkingConfig", "generationConfig.thinkingConfig")
	}
	if strings.Contains(low, "temperature") {
		dropGC("temperature", "generationConfig.temperature")
	}
	if lowContainsAny(low, "maxoutputtokens", "max_output_tokens") {
		dropGC("maxOutputTokens", "generationConfig.maxOutputTokens")
	}
	if lowContainsAny(low, "tools", "functiondeclarations", "function_declarations", "function calling", "toolconfig", "tool config") {
		dropTop("tools")
		dropTop("toolConfig")
	}
	if gcDirty {
		if len(gc) == 0 {
			delete(m, "generationConfig")
		} else if b, err := json.Marshal(gc); err == nil {
			m["generationConfig"] = b
		}
	}
	if !changed {
		return body, nil, false
	}
	out, ok := marshalJSONObject(m)
	if !ok {
		return body, nil, false
	}
	return out, stripped, true
}
