package runner

import (
	"path/filepath"
	"strings"
)

// BuildVars 合并变量：fixture < vars < overrides，并补齐内建变量（已显式定义时不覆盖）。
func BuildVars(sc *Scenario, overrides map[string]string, reportDir string) map[string]string {
	out := make(map[string]string)
	if sc != nil {
		for k, v := range sc.Fixture {
			out[k] = v
		}
		for k, v := range sc.Vars {
			out[k] = v
		}
	}
	for k, v := range overrides {
		out[k] = v
	}
	if sc != nil {
		if _, ok := out["scenario.name"]; !ok {
			out["scenario.name"] = sc.Name
		}
		if _, ok := out["scenario.dir"]; !ok {
			out["scenario.dir"] = sc.BaseDir
		}
	}
	if _, ok := out["report.dir"]; !ok && strings.TrimSpace(reportDir) != "" {
		if abs, err := filepath.Abs(reportDir); err == nil {
			out["report.dir"] = abs
		} else {
			out["report.dir"] = reportDir
		}
	}
	return out
}

// ExpandString 展开 `${name}` 变量（SPEC-073）。
//
// 支持 `$${` 产生字面量 `${`；递归展开变量值，检测循环并限制深度；
// 未定义变量/未闭合占位符返回 invalid_scenario，错误不回显变量值。
func ExpandString(raw string, vars map[string]string) (string, error) {
	return expandStringDepth(raw, vars, map[string]bool{}, 0)
}

const maxVarDepth = 8

func expandStringDepth(raw string, vars map[string]string, stack map[string]bool, depth int) (string, error) {
	if depth > maxVarDepth {
		return "", invalid("变量展开嵌套超过 %d 层", maxVarDepth)
	}
	var b strings.Builder
	for i := 0; i < len(raw); {
		if strings.HasPrefix(raw[i:], "$${") {
			b.WriteString("${")
			i += 3
			continue
		}
		if raw[i] != '$' || i+1 >= len(raw) || raw[i+1] != '{' {
			b.WriteByte(raw[i])
			i++
			continue
		}
		end := strings.IndexByte(raw[i+2:], '}')
		if end < 0 {
			return "", invalid("变量占位符未闭合（缺少 }）")
		}
		name := strings.TrimSpace(raw[i+2 : i+2+end])
		if name == "" {
			return "", invalid("变量占位符名称为空")
		}
		val, ok := vars[name]
		if !ok {
			return "", invalid("未定义变量 ${%s}", name)
		}
		if stack[name] {
			return "", invalid("变量 ${%s} 存在循环引用", name)
		}
		stack[name] = true
		expanded, err := expandStringDepth(val, vars, stack, depth+1)
		delete(stack, name)
		if err != nil {
			return "", err
		}
		b.WriteString(expanded)
		i += 2 + end + 1
	}
	return b.String(), nil
}

// ExpandAll 展开字符串切片中的每个元素。
func ExpandAll(items []string, vars map[string]string) ([]string, error) {
	if len(items) == 0 {
		return items, nil
	}
	out := make([]string, len(items))
	for i, it := range items {
		v, err := ExpandString(it, vars)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

// ExpandMap 展开 map 的键与值（用于 storage/headers 等）。
func ExpandMap(m map[string]string, vars map[string]string) (map[string]string, error) {
	if len(m) == 0 {
		return m, nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		ek, err := ExpandString(k, vars)
		if err != nil {
			return nil, err
		}
		ev, err := ExpandString(v, vars)
		if err != nil {
			return nil, err
		}
		out[ek] = ev
	}
	return out, nil
}
