package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
	"win7harness/internal/office/common"
)

// collectFormulaCaches evaluates all recorded formula cells in pure Go using
// excelize's built-in CalcCellValue before SaveAs.
func collectFormulaCaches(f *excelize.File, formulaCells map[string][]string) map[string]map[string]string {
	if len(formulaCells) == 0 {
		return nil
	}
	out := make(map[string]map[string]string, len(formulaCells))
	for sheet, cells := range formulaCells {
		if len(cells) == 0 {
			continue
		}
		m := make(map[string]string, len(cells))
		for _, cell := range cells {
			val, err := f.CalcCellValue(sheet, cell, excelize.Options{RawCellValue: true})
			if err != nil || strings.TrimSpace(val) == "" {
				continue
			}
			m[cell] = val
		}
		if len(m) > 0 {
			out[sheet] = m
		}
	}
	return out
}

var (
	cellWithFormulaRe = regexp.MustCompile(`(?s)<c\b([^>]*\br="([A-Z]+\d+)"[^>]*)>(<f\b[^>]*>.*?</f>)(?:<v>.*?</v>)?(</c>)`)
	tAttrRe           = regexp.MustCompile(`\s+t="[^"]*"`)
	calcPrRe          = regexp.MustCompile(`(?s)<calcPr\b[^>]*/>|<calcPr\b[^>]*>.*?</calcPr>`)
)

// injectFormulaCaches patches saved worksheet XMLs so formula cells carry
// precomputed <v> cached values for bare-Win7 / non-COM viewers, while keeping
// <f> and setting <calcPr fullCalcOnLoad="1"/>.
func injectFormulaCaches(xlsxPath string, sheetOrder []string, cached map[string]map[string]string) error {
	if len(cached) == 0 {
		return nil
	}

	zr, err := zip.OpenReader(xlsxPath)
	if err != nil {
		return err
	}
	budget := common.NewZipBudget()

	var wbRaw, wbRelsRaw []byte
	for _, f := range zr.File {
		switch f.Name {
		case "xl/workbook.xml":
			wbRaw, _ = budget.ReadEntry(f)
		case "xl/_rels/workbook.xml.rels":
			wbRelsRaw, _ = budget.ReadEntry(f)
		}
	}
	partBySheet := resolveSheetParts(wbRaw, wbRelsRaw)

	sheetPartByName := make(map[string]map[string]string, len(sheetOrder))
	for i, name := range sheetOrder {
		m, ok := cached[name]
		if !ok || len(m) == 0 {
			continue
		}
		part := partBySheet[name]
		if part == "" {
			part = fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1)
		}
		sheetPartByName[part] = m
	}
	if len(sheetPartByName) == 0 {
		zr.Close()
		return nil
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	budget = common.NewZipBudget()

	for _, f := range zr.File {
		raw, rerr := budget.ReadEntry(f)
		if rerr != nil {
			zr.Close()
			return rerr
		}

		if cellVals, ok := sheetPartByName[f.Name]; ok {
			raw = []byte(patchWorksheetFormulaXML(string(raw), cellVals))
		} else if f.Name == "xl/workbook.xml" {
			raw = []byte(ensureFullCalcOnLoad(string(raw)))
		}

		w, err := zw.Create(f.Name)
		if err != nil {
			zr.Close()
			return err
		}
		if _, err := w.Write(raw); err != nil {
			zr.Close()
			return err
		}
	}
	zr.Close()
	if err := zw.Close(); err != nil {
		return err
	}
	return os.WriteFile(xlsxPath, buf.Bytes(), 0o644)
}

func patchWorksheetFormulaXML(xmlStr string, cellVals map[string]string) string {
	return cellWithFormulaRe.ReplaceAllStringFunc(xmlStr, func(full string) string {
		m := cellWithFormulaRe.FindStringSubmatch(full)
		if len(m) != 5 {
			return full
		}
		attrs, cellRef, fElem, closeTag := m[1], m[2], m[3], m[4]
		val, ok := cellVals[cellRef]
		if !ok {
			return full
		}

		up := strings.ToUpper(strings.TrimSpace(val))
		var vElem string
		if _, err := strconv.ParseFloat(val, 64); err == nil {
			attrs = tAttrRe.ReplaceAllString(attrs, "")
			vElem = "<v>" + xmlEscapeText(val) + "</v>"
		} else if up == "TRUE" || up == "FALSE" {
			attrs = tAttrRe.ReplaceAllString(attrs, "") + ` t="b"`
			if up == "TRUE" {
				vElem = "<v>1</v>"
			} else {
				vElem = "<v>0</v>"
			}
		} else {
			if !strings.Contains(attrs, ` t=`) {
				attrs += ` t="str"`
			}
			vElem = "<v>" + xmlEscapeText(val) + "</v>"
		}
		return "<c" + attrs + ">" + fElem + vElem + closeTag
	})
}

type wbXMLSheets struct {
	Sheets []struct {
		Name string `xml:"name,attr"`
		RID  string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
	} `xml:"sheets>sheet"`
}

type wbRelsXML struct {
	Relationships []struct {
		ID     string `xml:"Id,attr"`
		Target string `xml:"Target,attr"`
	} `xml:"Relationship"`
}

func resolveSheetParts(wbXML, relsXML []byte) map[string]string {
	out := map[string]string{}
	if len(wbXML) == 0 || len(relsXML) == 0 {
		return out
	}
	var wb wbXMLSheets
	if err := xml.Unmarshal(wbXML, &wb); err != nil {
		return out
	}
	var rels wbRelsXML
	if err := xml.Unmarshal(relsXML, &rels); err != nil {
		return out
	}
	targetByID := make(map[string]string, len(rels.Relationships))
	for _, r := range rels.Relationships {
		tgt := strings.TrimSpace(r.Target)
		if tgt == "" {
			continue
		}
		if strings.HasPrefix(tgt, "/") {
			tgt = strings.TrimPrefix(path.Clean(tgt), "/")
		} else {
			tgt = strings.TrimPrefix(path.Clean(path.Join("xl", tgt)), "/")
		}
		targetByID[r.ID] = tgt
	}
	for _, s := range wb.Sheets {
		if tgt, ok := targetByID[s.RID]; ok && tgt != "" {
			out[s.Name] = tgt
		}
	}
	return out
}

func ensureFullCalcOnLoad(wbXML string) string {
	const replacement = `<calcPr calcId="152511" fullCalcOnLoad="1"/>`
	if calcPrRe.MatchString(wbXML) {
		seen := false
		return calcPrRe.ReplaceAllStringFunc(wbXML, func(_ string) string {
			if !seen {
				seen = true
				return replacement
			}
			return ""
		})
	}
	return strings.Replace(wbXML, "</workbook>", replacement+"</workbook>", 1)
}

func xmlEscapeText(s string) string {
	var b bytes.Buffer
	if err := xml.EscapeText(&b, []byte(s)); err != nil {
		return s
	}
	return b.String()
}
