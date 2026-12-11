package docx

import (
	"regexp"
	"strings"
)

var (
	headingRe  = regexp.MustCompile(`^(#{1,4})\s+(.*)$`)
	bulletRe   = regexp.MustCompile(`^(\s*)[-*+]\s+(.*)$`)
	numberedRe = regexp.MustCompile(`^(\s*)\d+\.\s+(.*)$`)
	tableSepRe = regexp.MustCompile(`^\s*\|?\s*:?-{2,}`)
	imageRe    = regexp.MustCompile(`^!\[([^\]]*)\]\(([^)]+)\)\s*$`)
	calloutRe  = regexp.MustCompile(`^>\s*\[!(NOTE|TIP|WARN|WARNING|IMPORTANT|SUMMARY)\]\s*(.*)$`)
)

// ParseMarkdown converts rich Markdown into structured Word BlockSpecs.
func ParseMarkdown(md string) []BlockSpec {
	md = strings.ReplaceAll(md, "\r\n", "\n")
	lines := strings.Split(md, "\n")
	var blocks []BlockSpec
	var para []string

	flushPara := func() {
		if len(para) == 0 {
			return
		}
		blocks = append(blocks, BlockSpec{
			Type: "paragraph",
			Text: strings.Join(para, "\n"),
		})
		para = para[:0]
	}

	for i := 0; i < len(lines); {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			flushPara()
			i++
			continue
		}
		if trimmed == "---" || trimmed == "***" {
			flushPara()
			blocks = append(blocks, BlockSpec{Type: "divider"})
			i++
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			flushPara()
			fence := trimmed[:3]
			lang := strings.TrimSpace(trimmed[3:])
			i++
			var codeLines []string
			for i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), fence) {
				codeLines = append(codeLines, lines[i])
				i++
			}
			if i < len(lines) {
				i++
			}
			blocks = append(blocks, BlockSpec{
				Type:     "code",
				Language: lang,
				Text:     strings.Join(codeLines, "\n"),
			})
			continue
		}
		if hm := headingRe.FindStringSubmatch(trimmed); hm != nil {
			flushPara()
			lv := len(hm[1])
			if lv > 4 {
				lv = 4
			}
			blocks = append(blocks, BlockSpec{
				Type:  "heading",
				Level: lv,
				Text:  strings.TrimSpace(hm[2]),
			})
			i++
			continue
		}
		if im := imageRe.FindStringSubmatch(trimmed); im != nil {
			flushPara()
			blocks = append(blocks, BlockSpec{
				Type:    "image",
				Caption: strings.TrimSpace(im[1]),
				Path:    strings.TrimSpace(im[2]),
			})
			i++
			continue
		}
		if strings.HasPrefix(trimmed, ">") {
			flushPara()
			tone := "info"
			title := ""
			var qLines []string
			for i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), ">") {
				raw := strings.TrimSpace(lines[i])
				if cm := calloutRe.FindStringSubmatch(raw); cm != nil {
					switch strings.ToUpper(cm[1]) {
					case "TIP":
						tone = "tip"
					case "WARN", "WARNING", "IMPORTANT":
						tone = "warn"
					case "SUMMARY":
						tone = "summary"
					default:
						tone = "info"
					}
					if strings.TrimSpace(cm[2]) != "" {
						title = strings.TrimSpace(cm[2])
					}
				} else {
					content := strings.TrimSpace(strings.TrimPrefix(raw, ">"))
					if content != "" {
						qLines = append(qLines, content)
					}
				}
				i++
			}
			blocks = append(blocks, BlockSpec{
				Type:  "callout",
				Tone:  tone,
				Title: title,
				Text:  strings.Join(qLines, "\n"),
			})
			continue
		}
		if strings.Contains(line, "|") && i+1 < len(lines) && tableSepRe.MatchString(lines[i+1]) {
			flushPara()
			headers := splitMDTableRow(line)
			aligns := parseMDTableAligns(lines[i+1], len(headers))
			i += 2
			var rows [][]string
			for i < len(lines) && strings.Contains(lines[i], "|") && strings.TrimSpace(lines[i]) != "" {
				rows = append(rows, splitMDTableRow(lines[i]))
				i++
			}
			blocks = append(blocks, BlockSpec{
				Type:    "table",
				Headers: headers,
				Rows:    rows,
				Aligns:  aligns,
			})
			continue
		}
		if bm := bulletRe.FindStringSubmatch(line); bm != nil {
			flushPara()
			var items []string
			var levels []int
			for i < len(lines) {
				if m := bulletRe.FindStringSubmatch(lines[i]); m != nil {
					items = append(items, strings.TrimSpace(m[2]))
					levels = append(levels, len(m[1])/2)
					i++
					continue
				}
				break
			}
			blocks = append(blocks, BlockSpec{Type: "bullet", Items: items, ItemLevels: levels})
			continue
		}
		if nm := numberedRe.FindStringSubmatch(line); nm != nil {
			flushPara()
			var items []string
			var levels []int
			for i < len(lines) {
				if m := numberedRe.FindStringSubmatch(lines[i]); m != nil {
					items = append(items, strings.TrimSpace(m[2]))
					levels = append(levels, len(m[1])/2)
					i++
					continue
				}
				break
			}
			blocks = append(blocks, BlockSpec{Type: "numbered", Items: items, ItemLevels: levels})
			continue
		}
		para = append(para, trimmed)
		i++
	}
	flushPara()
	return blocks
}

func splitMDTableRow(line string) []string {
	s := strings.TrimSpace(line)
	s = strings.TrimPrefix(s, "|")
	s = strings.TrimSuffix(s, "|")
	parts := strings.Split(s, "|")
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = strings.TrimSpace(p)
	}
	return out
}

func parseMDTableAligns(sepLine string, cols int) []string {
	parts := splitMDTableRow(sepLine)
	aligns := make([]string, cols)
	for i := 0; i < cols; i++ {
		if i >= len(parts) {
			aligns[i] = "left"
			continue
		}
		p := strings.TrimSpace(parts[i])
		left := strings.HasPrefix(p, ":")
		right := strings.HasSuffix(p, ":")
		switch {
		case left && right:
			aligns[i] = "center"
		case right:
			aligns[i] = "right"
		default:
			aligns[i] = "left"
		}
	}
	return aligns
}

// inlineSpan represents a styled run produced by ParseInlineRichText.
type inlineSpan struct {
	Text   string
	Bold   bool
	Italic bool
	Code   bool
	Strike bool
	Link   string
}

// ParseInlineRichText tokenizes **bold**, *italic*, `code`, ~~strike~~, and [text](url).
func ParseInlineRichText(s string) []inlineSpan {
	if s == "" {
		return []inlineSpan{{Text: ""}}
	}
	var out []inlineSpan
	var buf strings.Builder
	flushBuf := func() {
		if buf.Len() > 0 {
			out = append(out, inlineSpan{Text: buf.String()})
			buf.Reset()
		}
	}
	for i := 0; i < len(s); {
		if s[i] == '`' {
			if end := strings.IndexByte(s[i+1:], '`'); end >= 0 {
				flushBuf()
				out = append(out, inlineSpan{Text: s[i+1 : i+1+end], Code: true})
				i = i + 1 + end + 1
				continue
			}
		}
		if strings.HasPrefix(s[i:], "**") {
			if end := strings.Index(s[i+2:], "**"); end >= 0 {
				flushBuf()
				out = append(out, inlineSpan{Text: s[i+2 : i+2+end], Bold: true})
				i = i + 2 + end + 2
				continue
			}
		}
		if strings.HasPrefix(s[i:], "~~") {
			if end := strings.Index(s[i+2:], "~~"); end >= 0 {
				flushBuf()
				out = append(out, inlineSpan{Text: s[i+2 : i+2+end], Strike: true})
				i = i + 2 + end + 2
				continue
			}
		}
		if s[i] == '*' && (i+1 < len(s) && s[i+1] != ' ') {
			if end := strings.IndexByte(s[i+1:], '*'); end > 0 {
				flushBuf()
				out = append(out, inlineSpan{Text: s[i+1 : i+1+end], Italic: true})
				i = i + 1 + end + 1
				continue
			}
		}
		if s[i] == '[' {
			if closeB := strings.IndexByte(s[i+1:], ']'); closeB >= 0 {
				rest := s[i+1+closeB+1:]
				if strings.HasPrefix(rest, "(") {
					if closeP := strings.IndexByte(rest[1:], ')'); closeP >= 0 {
						flushBuf()
						label := s[i+1 : i+1+closeB]
						url := rest[1 : 1+closeP]
						out = append(out, inlineSpan{Text: label, Link: url})
						i = i + 1 + closeB + 1 + 1 + closeP + 1
						continue
					}
				}
			}
		}
		buf.WriteByte(s[i])
		i++
	}
	flushBuf()
	if len(out) == 0 {
		out = append(out, inlineSpan{Text: ""})
	}
	return out
}
