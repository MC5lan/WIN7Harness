package docx

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"win7harness/internal/office/common"
)

// TemplateSpec defines inputs for pure-Go .docx template filling.
type TemplateSpec struct {
	Replacements map[string]string `json:"replacements,omitempty"`
	TableIndex   int               `json:"table_index,omitempty"` // 1-based
	AppendRows   [][]string        `json:"append_rows,omitempty"`
}

// FillResult summarizes a pure-Go .docx template fill operation.
type FillResult struct {
	OutputPath   string            `json:"output_path"`
	Replacements int               `json:"replacements"`
	AppendedRows int               `json:"appended_rows"`
	Lint         common.LintReport `json:"lint"`
}

var (
	pBlockRe = regexp.MustCompile(`(?s)<w:p\b[^>]*>.*?</w:p>`)
	rBlockRe = regexp.MustCompile(`(?s)<w:r\b[^>]*>.*?</w:r>`)
	tTextRe  = regexp.MustCompile(`(?s)<w:t\b[^>]*>(.*?)</w:t>`)
	rPrRe    = regexp.MustCompile(`(?s)<w:rPr\b[^>]*>.*?</w:rPr>`)
	tblRe    = regexp.MustCompile(`(?s)<w:tbl\b[^>]*>.*?</w:tbl>`)
	trRe     = regexp.MustCompile(`(?s)<w:tr\b[^>]*>.*?</w:tr>`)
	tcRe     = regexp.MustCompile(`(?s)<w:tc\b[^>]*>.*?</w:tc>`)
)

// FillTemplate unzips a .docx template, coalesces fragmented XML runs so
// {{placeholders}} split across multiple <w:r> tags still match, replaces keys
// across document.xml and header/footer XMLs, appends rows to tableIndex by
// cloning the last row's XML formatting, and validates the resulting zip.
func FillTemplate(templatePath, outPath string, spec TemplateSpec) (*FillResult, error) {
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
		return nil, fmt.Errorf("打开 Word 模板失败: %v", err)
	}
	defer zr.Close()

	res := &FillResult{OutputPath: outPath}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		raw, rerr := io.ReadAll(rc)
		rc.Close()
		if rerr != nil {
			return nil, rerr
		}

		low := strings.ToLower(f.Name)
		isBody := low == "word/document.xml"
		isHF := strings.HasPrefix(low, "word/header") || strings.HasPrefix(low, "word/footer")

		if (isBody || isHF) && len(spec.Replacements) > 0 {
			updated, hits := replacePlaceholdersInXML(string(raw), spec.Replacements)
			res.Replacements += hits
			raw = []byte(updated)
		}

		if isBody && len(spec.AppendRows) > 0 {
			updated, added := appendTableRowsInXML(string(raw), spec.TableIndex, spec.AppendRows)
			res.AppendedRows += added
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
		"word/document.xml",
	}, true)
	return res, nil
}

// replacePlaceholdersInXML coalesces text across runs inside each paragraph
// when a placeholder candidate is present, preserving the first run's <w:rPr>.
func replacePlaceholdersInXML(xmlStr string, reps map[string]string) (string, int) {
	totalHits := 0
	out := pBlockRe.ReplaceAllStringFunc(xmlStr, func(para string) string {
		// Quick check: does concatenated text in this paragraph contain any key?
		matches := tTextRe.FindAllStringSubmatch(para, -1)
		if len(matches) == 0 {
			return para
		}
		var joined strings.Builder
		for _, m := range matches {
			joined.WriteString(unescapeXMLText(m[1]))
		}
		fullText := joined.String()
		needReplace := false
		for k := range reps {
			if k != "" && strings.Contains(fullText, k) {
				needReplace = true
				break
			}
		}
		if !needReplace {
			return para
		}

		// Try direct per-run replacement first if no key is split across runs.
		directPara := para
		directHits := 0
		for k, v := range reps {
			if k == "" {
				continue
			}
			escK := xmlAttr(k)
			escV := xmlAttr(v)
			if strings.Contains(directPara, escK) {
				directHits += strings.Count(directPara, escK)
				directPara = strings.ReplaceAll(directPara, escK, escV)
			}
		}
		// Check if any key remains split across runs in directPara.
		stillSplit := false
		for k := range reps {
			if k == "" {
				continue
			}
			// Re-check concatenated text of directPara
			ms := tTextRe.FindAllStringSubmatch(directPara, -1)
			var jb strings.Builder
			for _, m := range ms {
				jb.WriteString(unescapeXMLText(m[1]))
			}
			if strings.Contains(jb.String(), k) {
				stillSplit = true
				break
			}
		}
		if !stillSplit {
			totalHits += directHits
			return directPara
		}

		// Coalesce runs in this paragraph into the first run (preserving its rPr)
		newText := fullText
		for k, v := range reps {
			if k != "" && strings.Contains(newText, k) {
				totalHits += strings.Count(newText, k)
				newText = strings.ReplaceAll(newText, k, v)
			}
		}
		firstRun := rBlockRe.FindString(para)
		rPr := rPrRe.FindString(firstRun)
		coalescedRun := "<w:r>" + rPr + `<w:t xml:space="preserve">` + xmlAttr(newText) + `</w:t></w:r>`
		replacedFirst := false
		return rBlockRe.ReplaceAllStringFunc(para, func(r string) string {
			if !replacedFirst {
				replacedFirst = true
				return coalescedRun
			}
			return ""
		})
	})
	return out, totalHits
}

func appendTableRowsInXML(docXML string, tableIdx int, rows [][]string) (string, int) {
	if tableIdx <= 0 {
		tableIdx = 1
	}
	locs := tblRe.FindAllStringIndex(docXML, -1)
	if tableIdx > len(locs) {
		return docXML, 0
	}
	tblLoc := locs[tableIdx-1]
	tblXML := docXML[tblLoc[0]:tblLoc[1]]
	trLocs := trRe.FindAllStringIndex(tblXML, -1)
	if len(trLocs) == 0 {
		return docXML, 0
	}
	lastTR := tblXML[trLocs[len(trLocs)-1][0]:trLocs[len(trLocs)-1][1]]

	var appended strings.Builder
	added := 0
	for _, row := range rows {
		newTR := populateRowCells(lastTR, row)
		appended.WriteString(newTR)
		added++
	}

	closeIdx := strings.LastIndex(tblXML, "</w:tbl>")
	if closeIdx < 0 {
		return docXML, 0
	}
	newTbl := tblXML[:closeIdx] + appended.String() + tblXML[closeIdx:]
	return docXML[:tblLoc[0]] + newTbl + docXML[tblLoc[1]:], added
}

func populateRowCells(templateTR string, values []string) string {
	ci := 0
	return tcRe.ReplaceAllStringFunc(templateTR, func(tc string) string {
		val := ""
		if ci < len(values) {
			val = values[ci]
		}
		ci++
		// Replace text in first <w:p> inside cell, preserving tcPr & pPr & rPr
		firstR := rBlockRe.FindString(tc)
		rPr := rPrRe.FindString(firstR)
		newRun := "<w:r>" + rPr + `<w:t xml:space="preserve">` + xmlAttr(val) + `</w:t></w:r>`
		replaced := false
		return rBlockRe.ReplaceAllStringFunc(tc, func(_ string) string {
			if !replaced {
				replaced = true
				return newRun
			}
			return ""
		})
	})
}

func unescapeXMLText(s string) string {
	s = strings.ReplaceAll(s, "&lt;", "<")
	s = strings.ReplaceAll(s, "&gt;", ">")
	s = strings.ReplaceAll(s, "&quot;", `"`)
	s = strings.ReplaceAll(s, "&apos;", `'`)
	s = strings.ReplaceAll(s, "&amp;", "&")
	return s
}
