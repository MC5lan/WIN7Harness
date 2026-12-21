package runner

import (
	"fmt"
	"strconv"
	"strings"
)

// parseYAML 解析受支持的最小 YAML 子集（SPEC-073）。
//
// 支持：缩进块映射/序列、`- key: value`、行内 `[]`/`{}`、普通/单双引号标量、
// 布尔/整数/浮点/null、注释、`|`/`>` 块标量（含 -/+ chomp）。
// 明确拒绝锚点/别名/标签/多文档/制表符缩进。
func parseYAML(src string) (interface{}, error) {
	p := &yamlParser{}
	if err := p.init(src); err != nil {
		return nil, err
	}
	v, err := p.parseNode(p.peek().indent)
	if err != nil {
		return nil, err
	}
	if _, ok := p.peekLine(); ok {
		return nil, p.errAt(p.peek().lineNo, "存在未消费的缩进或内容")
	}
	return v, nil
}

type yamlLine struct {
	lineNo int
	indent int
	raw    string // 不含行尾换行
}

type yamlParser struct {
	lines    []yamlLine
	rawSplit []string
	idx      int
}

func (p *yamlParser) init(src string) error {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	src = strings.ReplaceAll(src, "\r", "\n")
	rawLines := strings.Split(src, "\n")
	p.rawSplit = rawLines
	for i, raw := range rawLines {
		lineNo := i + 1
		indent := 0
		for _, r := range raw {
			if r == ' ' {
				indent++
				continue
			}
			if r == '\t' {
				return fmt.Errorf("第 %d 行：不允许制表符缩进，请使用空格", lineNo)
			}
			break
		}
		content := raw[indent:]
		trimmed := strings.TrimSpace(stripYAMLComment(content))
		if trimmed == "" {
			continue
		}
		if trimmed == "---" || trimmed == "..." || strings.HasPrefix(trimmed, "--- ") {
			return fmt.Errorf("第 %d 行：不支持 YAML 多文档标记", lineNo)
		}
		// 顶层（缩进为 0）的文档内容才检查指令/节点标签；缩进内容由标量解析检查。
		if indent == 0 && (strings.HasPrefix(trimmed, "%YAML") || strings.HasPrefix(trimmed, "%TAG")) {
			return fmt.Errorf("第 %d 行：不支持 YAML 指令", lineNo)
		}
		p.lines = append(p.lines, yamlLine{lineNo: lineNo, indent: indent, raw: raw})
	}
	if len(p.lines) == 0 {
		return fmt.Errorf("YAML 内容为空")
	}
	return nil
}

func (p *yamlParser) errAt(lineNo int, format string, args ...interface{}) error {
	return fmt.Errorf("第 %d 行：%s", lineNo, fmt.Sprintf(format, args...))
}

func (p *yamlParser) peek() yamlLine {
	if p.idx >= len(p.lines) {
		return yamlLine{indent: -1}
	}
	return p.lines[p.idx]
}

func (p *yamlParser) peekLine() (yamlLine, bool) {
	if p.idx >= len(p.lines) {
		return yamlLine{}, false
	}
	return p.lines[p.idx], true
}

func (p *yamlParser) parseNode(indent int) (interface{}, error) {
	line, ok := p.peekLine()
	if !ok {
		return nil, nil
	}
	if line.indent < indent {
		return nil, nil
	}
	if line.indent > indent {
		return nil, p.errAt(line.lineNo, "缩进不一致：期望 %d 个空格，实际 %d 个", indent, line.indent)
	}
	content := strings.TrimSpace(line.raw[line.indent:])
	if isSeqItem(content) {
		return p.parseSequence(indent)
	}
	if _, _, ok := splitYAMLMapping(content); ok {
		return p.parseMapping(indent, nil)
	}
	p.idx++
	return parseYAMLScalar(content, line.lineNo)
}

func isSeqItem(content string) bool {
	return content == "-" || strings.HasPrefix(content, "- ")
}

// stripYAMLComment 去掉引号外的注释（# 前必须是空白或行首）。
func stripYAMLComment(s string) string {
	inSingle, inDouble := false, false
	escaped := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inDouble {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				inDouble = false
			}
			continue
		}
		if inSingle {
			if ch == '\'' {
				if i+1 < len(s) && s[i+1] == '\'' {
					i++
					continue
				}
				inSingle = false
			}
			continue
		}
		switch ch {
		case '"':
			inDouble = true
		case '\'':
			inSingle = true
		case '#':
			if i == 0 || s[i-1] == ' ' || s[i-1] == '\t' {
				return s[:i]
			}
		}
	}
	return s
}

// splitYAMLMapping 在引号/嵌套括号之外查找 key: value 分隔冒号（冒号后必须空白或行尾）。
func splitYAMLMapping(content string) (key, rest string, ok bool) {
	inSingle, inDouble := false, false
	escaped := false
	depth := 0
	for i := 0; i < len(content); i++ {
		ch := content[i]
		if inDouble {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				inDouble = false
			}
			continue
		}
		if inSingle {
			if ch == '\'' {
				if i+1 < len(content) && content[i+1] == '\'' {
					i++
					continue
				}
				inSingle = false
			}
			continue
		}
		switch ch {
		case '"':
			inDouble = true
		case '\'':
			inSingle = true
		case '[', '{':
			depth++
		case ']', '}':
			if depth > 0 {
				depth--
			}
		case ':':
			if depth == 0 && (i+1 == len(content) || content[i+1] == ' ' || content[i+1] == '\t') {
				k := strings.TrimSpace(content[:i])
				r := strings.TrimSpace(stripYAMLComment(content[i+1:]))
				if k == "" {
					return "", "", false
				}
				return k, r, true
			}
		}
	}
	return "", "", false
}

func (p *yamlParser) parseMapping(indent int, initial map[string]interface{}) (map[string]interface{}, error) {
	out := initial
	if out == nil {
		out = map[string]interface{}{}
	}
	for {
		line, ok := p.peekLine()
		if !ok || line.indent < indent {
			break
		}
		if line.indent > indent {
			return nil, p.errAt(line.lineNo, "映射缩进不一致：期望 %d 个空格，实际 %d 个", indent, line.indent)
		}
		content := strings.TrimSpace(line.raw[line.indent:])
		if isSeqItem(content) {
			if initial == nil {
				return nil, p.errAt(line.lineNo, "映射位置出现序列项")
			}
			break
		}
		key, rest, ok := splitYAMLMapping(content)
		if !ok {
			return nil, p.errAt(line.lineNo, "缺少 key: value 结构")
		}
		key, err := parseYAMLKey(key, line.lineNo)
		if err != nil {
			return nil, err
		}
		if _, dup := out[key]; dup {
			return nil, p.errAt(line.lineNo, "重复键 %q", key)
		}
		p.idx++
		val, err := p.parseMappingValue(indent, rest, line.lineNo)
		if err != nil {
			return nil, err
		}
		out[key] = val
	}
	return out, nil
}

func (p *yamlParser) parseMappingValue(parentIndent int, rest string, lineNo int) (interface{}, error) {
	if rest == "" {
		next, ok := p.peekLine()
		if !ok {
			return nil, nil
		}
		if next.indent > parentIndent {
			return p.parseNode(next.indent)
		}
		if next.indent == parentIndent && isSeqItem(strings.TrimSpace(next.raw[next.indent:])) {
			return p.parseSequence(parentIndent)
		}
		return nil, nil
	}
	if isBlockScalarHeader(rest) {
		return p.parseBlockScalar(parentIndent, rest, lineNo)
	}
	return p.parseInlineValue(rest, lineNo)
}

func parseYAMLKey(raw string, lineNo int) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("第 %d 行：映射键为空", lineNo)
	}
	if strings.HasPrefix(raw, `"`) || strings.HasPrefix(raw, `'`) {
		v, err := parseQuotedScalar(raw, lineNo)
		if err != nil {
			return "", err
		}
		return v, nil
	}
	if strings.HasPrefix(raw, "&") || strings.HasPrefix(raw, "*") || strings.HasPrefix(raw, "!") {
		return "", fmt.Errorf("第 %d 行：不支持 YAML 锚点/别名/标签", lineNo)
	}
	return raw, nil
}

func (p *yamlParser) parseSequence(indent int) ([]interface{}, error) {
	out := []interface{}{}
	for {
		line, ok := p.peekLine()
		if !ok || line.indent < indent {
			break
		}
		if line.indent > indent {
			return nil, p.errAt(line.lineNo, "序列缩进不一致：期望 %d 个空格，实际 %d 个", indent, line.indent)
		}
		content := strings.TrimSpace(line.raw[line.indent:])
		if !isSeqItem(content) {
			break
		}
		if content == "-" {
			p.idx++
			next, ok := p.peekLine()
			if !ok || next.indent <= indent {
				out = append(out, nil)
				continue
			}
			v, err := p.parseNode(next.indent)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
			continue
		}
		rest := strings.TrimSpace(content[2:])
		if rest == "" {
			p.idx++
			next, ok := p.peekLine()
			if !ok || next.indent <= indent {
				out = append(out, nil)
				continue
			}
			v, err := p.parseNode(next.indent)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
			continue
		}
		p.idx++
		if isBlockScalarHeader(rest) {
			v, err := p.parseBlockScalar(indent, rest, line.lineNo)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
			continue
		}
		if _, _, isMap := splitYAMLMapping(rest); isMap {
			baseIndent := indent + 2
			item, err := p.parseMappingItem(rest, line.lineNo, indent, baseIndent)
			if err != nil {
				return nil, err
			}
			out = append(out, item)
			continue
		}
		v, err := p.parseInlineValue(rest, line.lineNo)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// parseMappingItem 解析序列首项为映射的条目：`- key: value` 后续映射键在 baseIndent。
func (p *yamlParser) parseMappingItem(firstRest string, lineNo, seqIndent, baseIndent int) (map[string]interface{}, error) {
	key, rest, ok := splitYAMLMapping(firstRest)
	if !ok {
		return nil, fmt.Errorf("第 %d 行：序列映射项无效", lineNo)
	}
	key, err := parseYAMLKey(key, lineNo)
	if err != nil {
		return nil, err
	}
	out := map[string]interface{}{}
	// 首项随后的嵌套内容：若为空值，子节点缩进只要 > seqIndent 即可（通常为 baseIndent）。
	if rest == "" {
		next, ok := p.peekLine()
		if ok && next.indent > baseIndent {
			v, err := p.parseNode(next.indent)
			if err != nil {
				return nil, err
			}
			out[key] = v
		} else if ok && next.indent == baseIndent && isSeqItem(strings.TrimSpace(next.raw[next.indent:])) {
			v, err := p.parseSequence(baseIndent)
			if err != nil {
				return nil, err
			}
			out[key] = v
		} else {
			out[key] = nil
		}
	} else {
		v, err := p.parseMappingValue(seqIndent, rest, lineNo)
		if err != nil {
			return nil, err
		}
		out[key] = v
	}
	// 后续映射键（同 baseIndent）。
	for {
		line, ok := p.peekLine()
		if !ok || line.indent < baseIndent {
			break
		}
		if line.indent > baseIndent {
			return nil, p.errAt(line.lineNo, "序列映射项缩进不一致：期望 %d 个空格，实际 %d 个", baseIndent, line.indent)
		}
		content := strings.TrimSpace(line.raw[line.indent:])
		if isSeqItem(content) {
			break
		}
		k, r, ok := splitYAMLMapping(content)
		if !ok {
			return nil, p.errAt(line.lineNo, "缺少 key: value 结构")
		}
		k, err := parseYAMLKey(k, line.lineNo)
		if err != nil {
			return nil, err
		}
		if _, dup := out[k]; dup {
			return nil, p.errAt(line.lineNo, "重复键 %q", k)
		}
		p.idx++
		v, err := p.parseMappingValue(baseIndent, r, line.lineNo)
		if err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, nil
}

func isBlockScalarHeader(rest string) bool {
	if rest == "" {
		return false
	}
	r := rest[0]
	if r != '|' && r != '>' {
		return false
	}
	if len(rest) == 1 {
		return true
	}
	if len(rest) == 2 && (rest[1] == '-' || rest[1] == '+') {
		return true
	}
	return false
}

func (p *yamlParser) parseBlockScalar(parentIndent int, header string, lineNo int) (string, error) {
	style := header[0]
	chomp := byte(0)
	if len(header) > 1 {
		chomp = header[1]
	}
	// 使用原始行继续消费，包含空行。
	rawAll := p.rawSplit
	// 下一行在 rawAll 中的 0 基索引等于 header 的 1 基行号。
	rawIdx := lineNo
	contentIndent := -1
	var collected []string
	for rawIdx < len(rawAll) {
		raw := rawAll[rawIdx]
		if strings.TrimSpace(raw) == "" {
			collected = append(collected, "")
			rawIdx++
			continue
		}
		ind := 0
		for ind < len(raw) && raw[ind] == ' ' {
			ind++
		}
		if ind < len(raw) && raw[ind] == '\t' {
			return "", fmt.Errorf("第 %d 行：块标量不允许制表符缩进", rawIdx+1)
		}
		if ind <= parentIndent {
			break
		}
		if contentIndent < 0 {
			contentIndent = ind
		}
		if ind < contentIndent {
			break
		}
		collected = append(collected, raw[contentIndent:])
		rawIdx++
	}
	// 推进解析器到 rawIdx 对应的下一个有效行。
	for p.idx < len(p.lines) && p.lines[p.idx].lineNo <= rawIdx {
		p.idx++
	}
	// 去掉尾部空行（按 chomp 处理）。
	for len(collected) > 0 && collected[len(collected)-1] == "" {
		collected = collected[:len(collected)-1]
	}
	var out string
	if style == '|' {
		out = strings.Join(collected, "\n")
	} else {
		var b strings.Builder
		for i, l := range collected {
			if l == "" {
				b.WriteString("\n")
				continue
			}
			if i > 0 && collected[i-1] != "" {
				b.WriteByte(' ')
			}
			b.WriteString(l)
		}
		out = b.String()
	}
	switch chomp {
	case '-':
		// strip：不加尾部换行
	case '+':
		out += "\n"
	default:
		if out != "" {
			out += "\n"
		}
	}
	return out, nil
}

func (p *yamlParser) parseInlineValue(rest string, lineNo int) (interface{}, error) {
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return nil, nil
	}
	if strings.HasPrefix(rest, "[") || strings.HasPrefix(rest, "{") {
		v, pos, err := parseFlowValue(rest, 0, lineNo)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(rest[pos:]) != "" {
			return nil, fmt.Errorf("第 %d 行：行内集合后存在多余内容", lineNo)
		}
		return v, nil
	}
	if strings.HasPrefix(rest, "&") || strings.HasPrefix(rest, "*") || strings.HasPrefix(rest, "!") {
		return nil, fmt.Errorf("第 %d 行：不支持 YAML 锚点/别名/标签", lineNo)
	}
	return parseYAMLScalar(rest, lineNo)
}

func parseFlowValue(s string, pos, lineNo int) (interface{}, int, error) {
	pos = skipFlowSpaces(s, pos)
	if pos >= len(s) {
		return nil, pos, fmt.Errorf("第 %d 行：行内集合不完整", lineNo)
	}
	switch s[pos] {
	case '[':
		pos++
		out := []interface{}{}
		pos = skipFlowSpaces(s, pos)
		if pos < len(s) && s[pos] == ']' {
			return out, pos + 1, nil
		}
		for {
			v, next, err := parseFlowValue(s, pos, lineNo)
			if err != nil {
				return nil, next, err
			}
			out = append(out, v)
			pos = skipFlowSpaces(s, next)
			if pos >= len(s) {
				return nil, pos, fmt.Errorf("第 %d 行：行内序列缺少 ]", lineNo)
			}
			if s[pos] == ',' {
				pos++
				pos = skipFlowSpaces(s, pos)
				if pos < len(s) && s[pos] == ']' {
					return out, pos + 1, nil
				}
				continue
			}
			if s[pos] == ']' {
				return out, pos + 1, nil
			}
			return nil, pos, fmt.Errorf("第 %d 行：行内序列元素间缺少逗号", lineNo)
		}
	case '{':
		pos++
		out := map[string]interface{}{}
		pos = skipFlowSpaces(s, pos)
		if pos < len(s) && s[pos] == '}' {
			return out, pos + 1, nil
		}
		for {
			pos = skipFlowSpaces(s, pos)
			k, next, err := parseFlowKey(s, pos, lineNo)
			if err != nil {
				return nil, next, err
			}
			pos = skipFlowSpaces(s, next)
			if pos >= len(s) || s[pos] != ':' {
				return nil, pos, fmt.Errorf("第 %d 行：行内映射缺少 :", lineNo)
			}
			pos = skipFlowSpaces(s, pos+1)
			v, next, err := parseFlowValue(s, pos, lineNo)
			if err != nil {
				return nil, next, err
			}
			if _, dup := out[k]; dup {
				return nil, pos, fmt.Errorf("第 %d 行：重复键 %q", lineNo, k)
			}
			out[k] = v
			pos = skipFlowSpaces(s, next)
			if pos >= len(s) {
				return nil, pos, fmt.Errorf("第 %d 行：行内映射缺少 }", lineNo)
			}
			if s[pos] == ',' {
				pos++
				pos = skipFlowSpaces(s, pos)
				if pos < len(s) && s[pos] == '}' {
					return out, pos + 1, nil
				}
				continue
			}
			if s[pos] == '}' {
				return out, pos + 1, nil
			}
			return nil, pos, fmt.Errorf("第 %d 行：行内映射元素间缺少逗号", lineNo)
		}
	case '"', '\'':
		end, err := scanQuotedRaw(s, pos, lineNo)
		if err != nil {
			return nil, pos, err
		}
		v, err := parseQuotedScalar(s[pos:end], lineNo)
		if err != nil {
			return nil, end, err
		}
		return v, end, nil
	default:
		start := pos
		for pos < len(s) && s[pos] != ',' && s[pos] != ']' && s[pos] != '}' {
			pos++
		}
		raw := strings.TrimSpace(s[start:pos])
		if raw == "" {
			return nil, pos, fmt.Errorf("第 %d 行：行内集合存在空值", lineNo)
		}
		v, err := parseYAMLScalar(raw, lineNo)
		return v, pos, err
	}
}

func parseFlowKey(s string, pos, lineNo int) (string, int, error) {
	pos = skipFlowSpaces(s, pos)
	if pos >= len(s) {
		return "", pos, fmt.Errorf("第 %d 行：行内映射缺少键", lineNo)
	}
	if s[pos] == '"' || s[pos] == '\'' {
		end, err := scanQuotedRaw(s, pos, lineNo)
		if err != nil {
			return "", pos, err
		}
		v, err := parseQuotedScalar(s[pos:end], lineNo)
		return v, end, err
	}
	start := pos
	for pos < len(s) && s[pos] != ':' && s[pos] != ',' && s[pos] != '}' {
		pos++
	}
	raw := strings.TrimSpace(s[start:pos])
	if raw == "" {
		return "", pos, fmt.Errorf("第 %d 行：行内映射键为空", lineNo)
	}
	if strings.HasPrefix(raw, "&") || strings.HasPrefix(raw, "*") || strings.HasPrefix(raw, "!") {
		return "", pos, fmt.Errorf("第 %d 行：不支持 YAML 锚点/别名/标签", lineNo)
	}
	return raw, pos, nil
}

func skipFlowSpaces(s string, pos int) int {
	for pos < len(s) && (s[pos] == ' ' || s[pos] == '\t') {
		pos++
	}
	return pos
}

// scanQuotedRaw 返回包含结尾引号之后的切片结束下标（exclusive）。
func scanQuotedRaw(s string, pos, lineNo int) (int, error) {
	quote := s[pos]
	i := pos + 1
	escaped := false
	for i < len(s) {
		ch := s[i]
		if quote == '"' {
			if escaped {
				escaped = false
				i++
				continue
			}
			if ch == '\\' {
				escaped = true
				i++
				continue
			}
			if ch == '"' {
				return i + 1, nil
			}
			i++
			continue
		}
		if ch == '\'' {
			if i+1 < len(s) && s[i+1] == '\'' {
				i += 2
				continue
			}
			return i + 1, nil
		}
		i++
	}
	return 0, fmt.Errorf("第 %d 行：引号未闭合", lineNo)
}

func parseQuotedScalar(raw string, lineNo int) (string, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) < 2 {
		return "", fmt.Errorf("第 %d 行：引号字符串无效", lineNo)
	}
	quote := raw[0]
	if raw[len(raw)-1] != quote {
		return "", fmt.Errorf("第 %d 行：引号未闭合或存在多余内容", lineNo)
	}
	inner := raw[1 : len(raw)-1]
	if quote == '\'' {
		return strings.ReplaceAll(inner, "''", "'"), nil
	}
	var b strings.Builder
	for i := 0; i < len(inner); i++ {
		ch := inner[i]
		if ch != '\\' {
			b.WriteByte(ch)
			continue
		}
		i++
		if i >= len(inner) {
			return "", fmt.Errorf("第 %d 行：转义序列不完整", lineNo)
		}
		switch inner[i] {
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case '"':
			b.WriteByte('"')
		case '\\':
			b.WriteByte('\\')
		case '/':
			b.WriteByte('/')
		case '0':
			b.WriteByte(0)
		default:
			return "", fmt.Errorf("第 %d 行：不支持的转义 \\%c", lineNo, inner[i])
		}
	}
	return b.String(), nil
}

func parseYAMLScalar(raw string, lineNo int) (interface{}, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if strings.HasPrefix(raw, `"`) || strings.HasPrefix(raw, `'`) {
		return parseQuotedScalar(raw, lineNo)
	}
	if strings.HasPrefix(raw, "&") || strings.HasPrefix(raw, "*") || strings.HasPrefix(raw, "!") {
		return nil, fmt.Errorf("第 %d 行：不支持 YAML 锚点/别名/标签", lineNo)
	}
	if strings.HasPrefix(raw, "[") || strings.HasPrefix(raw, "{") {
		v, pos, err := parseFlowValue(raw, 0, lineNo)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(raw[pos:]) != "" {
			return nil, fmt.Errorf("第 %d 行：行内集合后存在多余内容", lineNo)
		}
		return v, nil
	}
	switch strings.ToLower(raw) {
	case "null", "~":
		return nil, nil
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
		return n, nil
	}
	if strings.ContainsAny(raw, ".eE") {
		if f, err := strconv.ParseFloat(raw, 64); err == nil {
			return f, nil
		}
	}
	return raw, nil
}
