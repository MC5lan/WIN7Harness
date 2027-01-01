package pptx

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"win7harness/internal/office/common"
)

// TemplateFillResult summarizes a pure-Go .pptx template fill operation.
type TemplateFillResult struct {
	OutputPath   string            `json:"output_path"`
	Replacements int               `json:"replacements"`
	Lint         common.LintReport `json:"lint"`
}

var (
	aPRe   = regexp.MustCompile(`(?s)<a:p\b[^>]*>.*?</a:p>`)
	aRRe   = regexp.MustCompile(`(?s)<a:r\b[^>]*>.*?</a:r>`)
	aTRe   = regexp.MustCompile(`(?s)<a:t\b[^>]*>(.*?)</a:t>`)
	aRPrRe = regexp.MustCompile(`(?s)<a:rPr\b[^>]*>.*?</a:rPr>|<a:rPr\b[^>]*/>`)
)

// FillTemplate opens an existing .pptx template, preserves all slide masters/themes/logos,
// replaces {{placeholders}} across slides (coalescing fragmented <a:r> runs), and validates.
func FillTemplate(templatePath, outPath string, replacements map[string]string) (*TemplateFillResult, error) {
	templatePath = strings.TrimSpace(templatePath)
	outPath = strings.TrimSpace(outPath)
	if templatePath == "" || outPath == "" {
		return nil, fmt.Errorf("模板路径与输出路径不能为空")
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return nil, err
	}

	zr, err := zip.OpenReader(templatePath)
	if err != nil {
		return nil, fmt.Errorf("打开 PowerPoint 模板失败: %v", err)
	}
	defer zr.Close()

	res := &TemplateFillResult{OutputPath: outPath}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	budget := common.NewZipBudget()

	for _, f := range zr.File {
		raw, rerr := budget.ReadEntry(f)
		if rerr != nil {
			return nil, rerr
		}

		low := strings.ToLower(f.Name)
		if (strings.HasPrefix(low, "ppt/slides/slide") || strings.HasPrefix(low, "ppt/notesslides/notesslide")) &&
			strings.HasSuffix(low, ".xml") && len(replacements) > 0 {
			updated, hits := replacePPTXPlaceholders(string(raw), replacements)
			res.Replacements += hits
			raw = []byte(updated)
		}

		w, err := zw.Create(f.Name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(raw); err != nil {
			return nil, err
		}
	}

	if err := zw.Close(); err != nil {
		return nil, err
	}
	if err := os.WriteFile(outPath, buf.Bytes(), 0o644); err != nil {
		return nil, err
	}

	res.Lint = common.LintOOXMLZip(outPath, []string{
		"[Content_Types].xml",
		"ppt/presentation.xml",
	}, true)
	return res, nil
}

func replacePPTXPlaceholders(xmlStr string, reps map[string]string) (string, int) {
	hits := 0
	out := aPRe.ReplaceAllStringFunc(xmlStr, func(para string) string {
		ms := aTRe.FindAllStringSubmatch(para, -1)
		if len(ms) == 0 {
			return para
		}
		var joined strings.Builder
		for _, m := range ms {
			joined.WriteString(unescapeXMLText(m[1]))
		}
		full := joined.String()
		need := false
		for k := range reps {
			if k != "" && strings.Contains(full, k) {
				need = true
				break
			}
		}
		if !need {
			return para
		}

		// Try direct per-<a:t> text replacement first so XML tags/attributes are never mutated.
		directHits := 0
		direct := aTRe.ReplaceAllStringFunc(para, func(tag string) string {
			m := aTRe.FindStringSubmatchIndex(tag)
			if len(m) < 4 {
				return tag
			}
			txt := unescapeXMLText(tag[m[2]:m[3]])
			updated := txt
			for k, v := range reps {
				if k != "" && strings.Contains(updated, k) {
					directHits += strings.Count(updated, k)
					updated = strings.ReplaceAll(updated, k, v)
				}
			}
			if updated == txt {
				return tag
			}
			return tag[:m[2]] + xmlAttr(updated) + tag[m[3]:]
		})
		stillSplit := false
		ms2 := aTRe.FindAllStringSubmatch(direct, -1)
		var jb strings.Builder
		for _, m := range ms2 {
			jb.WriteString(unescapeXMLText(m[1]))
		}
		for k := range reps {
			if k != "" && strings.Contains(jb.String(), k) {
				stillSplit = true
				break
			}
		}
		if !stillSplit {
			hits += directHits
			return direct
		}

		// Coalesce runs
		newText := full
		for k, v := range reps {
			if k != "" && strings.Contains(newText, k) {
				hits += strings.Count(newText, k)
				newText = strings.ReplaceAll(newText, k, v)
			}
		}
		firstR := aRRe.FindString(para)
		rPr := aRPrRe.FindString(firstR)
		coalesced := `<a:r>` + rPr + `<a:t>` + xmlAttr(newText) + `</a:t></a:r>`
		replaced := false
		return aRRe.ReplaceAllStringFunc(para, func(_ string) string {
			if !replaced {
				replaced = true
				return coalesced
			}
			return ""
		})
	})
	return out, hits
}

func unescapeXMLText(s string) string {
	s = strings.ReplaceAll(s, "&lt;", "<")
	s = strings.ReplaceAll(s, "&gt;", ">")
	s = strings.ReplaceAll(s, "&quot;", `"`)
	s = strings.ReplaceAll(s, "&apos;", `'`)
	s = strings.ReplaceAll(s, "&amp;", "&")
	return s
}
