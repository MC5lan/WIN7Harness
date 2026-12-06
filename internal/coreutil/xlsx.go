package coreutil

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path"
	"strconv"
	"strings"
)

const (
	// maxXLSXBytes 限制单个 .xlsx 体积，避免 32 位进程解压过多 XML 导致 OOM。
	maxXLSXBytes    = 24 << 20
	maxXLSXXMLBytes = 32 << 20
)

type xlsxSheetRef struct {
	Name string
	Path string
}

// LoadXLSXFile 读取本地 .xlsx 文件指定工作表（sheetName 为空时读取第一个工作表）。
func LoadXLSXFile(filePath, sheetName string) (*Table, []string, error) {
	st, err := os.Stat(filePath)
	if err != nil {
		return nil, nil, err
	}
	if st.Size() > maxXLSXBytes {
		return nil, nil, fmt.Errorf("XLSX 文件过大（%s，上限 %s），请先拆分或导出 CSV", HumanSize(st.Size()), HumanSize(maxXLSXBytes))
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, nil, err
	}
	return ParseXLSXBytes(data, sheetName)
}

// ParseXLSXBytes 从内存字节解析 .xlsx，返回指定工作表的 Table 与全部工作表名列表。
func ParseXLSXBytes(data []byte, sheetName string) (*Table, []string, error) {
	if len(data) == 0 {
		return nil, nil, fmt.Errorf("XLSX 内容为空")
	}
	if int64(len(data)) > maxXLSXBytes {
		return nil, nil, fmt.Errorf("XLSX 体积超过 %s 上限", HumanSize(maxXLSXBytes))
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, fmt.Errorf("不是有效的 .xlsx 文件（如果是旧版 .xls 请先另存为 .xlsx 或 .csv）：%v", err)
	}
	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		files[strings.ToLower(strings.TrimPrefix(path.Clean(f.Name), "/"))] = f
	}

	shared, _ := readXLSXSharedStrings(files["xl/sharedstrings.xml"])
	sheets := readXLSXSheets(files)
	if len(sheets) == 0 {
		return nil, nil, fmt.Errorf("未在 .xlsx 中找到工作表")
	}
	names := make([]string, len(sheets))
	for i, s := range sheets {
		names[i] = s.Name
	}

	chosen := sheets[0]
	if q := strings.TrimSpace(sheetName); q != "" {
		found := false
		for _, s := range sheets {
			if strings.EqualFold(strings.TrimSpace(s.Name), q) {
				chosen = s
				found = true
				break
			}
		}
		if !found {
			return nil, names, fmt.Errorf("未找到工作表 %q，可用工作表：%s", sheetName, strings.Join(names, ", "))
		}
	}

	zf := files[strings.ToLower(strings.TrimPrefix(path.Clean(chosen.Path), "/"))]
	if zf == nil {
		return nil, names, fmt.Errorf("工作表 %q 对应的 XML 不存在（%s）", chosen.Name, chosen.Path)
	}
	rc, err := zf.Open()
	if err != nil {
		return nil, names, err
	}
	defer rc.Close()

	tbl, err := parseXLSXWorksheet(io.LimitReader(rc, maxXLSXXMLBytes), shared)
	if err != nil {
		return nil, names, err
	}
	return tbl, names, nil
}

func readZIPBytes(f *zip.File) ([]byte, error) {
	if f == nil {
		return nil, os.ErrNotExist
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, maxXLSXXMLBytes))
}

func readXLSXSharedStrings(f *zip.File) ([]string, error) {
	raw, err := readZIPBytes(f)
	if err != nil {
		return nil, err
	}
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var out []string
	var inSI, inT bool
	var cur strings.Builder
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return out, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "si":
				inSI = true
				cur.Reset()
			case "t":
				if inSI {
					inT = true
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inT = false
			case "si":
				out = append(out, cur.String())
				inSI = false
			}
		case xml.CharData:
			if inSI && inT {
				cur.Write(t)
			}
		}
	}
	return out, nil
}

func readXLSXSheets(files map[string]*zip.File) []xlsxSheetRef {
	rels := map[string]string{}
	if relRaw, err := readZIPBytes(files["xl/_rels/workbook.xml.rels"]); err == nil {
		dec := xml.NewDecoder(bytes.NewReader(relRaw))
		for {
			tok, err := dec.Token()
			if err != nil {
				break
			}
			if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "Relationship" {
				var id, target string
				for _, a := range se.Attr {
					switch a.Name.Local {
					case "Id":
						id = a.Value
					case "Target":
						target = a.Value
					}
				}
				if id != "" && target != "" {
					target = strings.TrimPrefix(target, "/")
					if !strings.HasPrefix(strings.ToLower(target), "xl/") {
						target = path.Join("xl", target)
					}
					rels[id] = path.Clean(target)
				}
			}
		}
	}

	var sheets []xlsxSheetRef
	if wbRaw, err := readZIPBytes(files["xl/workbook.xml"]); err == nil {
		dec := xml.NewDecoder(bytes.NewReader(wbRaw))
		idx := 0
		for {
			tok, err := dec.Token()
			if err != nil {
				break
			}
			if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "sheet" {
				idx++
				var name, rid string
				for _, a := range se.Attr {
					switch a.Name.Local {
					case "name":
						name = a.Value
					case "id":
						rid = a.Value
					}
				}
				target := rels[rid]
				if target == "" {
					target = fmt.Sprintf("xl/worksheets/sheet%d.xml", idx)
				}
				if name == "" {
					name = fmt.Sprintf("Sheet%d", idx)
				}
				sheets = append(sheets, xlsxSheetRef{Name: name, Path: target})
			}
		}
	}

	if len(sheets) == 0 && files["xl/worksheets/sheet1.xml"] != nil {
		sheets = append(sheets, xlsxSheetRef{Name: "Sheet1", Path: "xl/worksheets/sheet1.xml"})
	}
	return sheets
}

func parseXLSXWorksheet(r io.Reader, shared []string) (*Table, error) {
	dec := xml.NewDecoder(r)
	var rows [][]string
	maxCols := 0
	truncated := false

	var inRow, inCell, inV, inT bool
	var curRow []string
	var cellType string
	var cellCol int
	var valBuf strings.Builder

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("解析工作表 XML 失败：%v", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "row":
				if len(rows) >= tableMaxRows+1 {
					truncated = true
					continue
				}
				inRow = true
				curRow = curRow[:0]
			case "c":
				if !inRow {
					continue
				}
				inCell = true
				cellType = ""
				cellCol = len(curRow)
				valBuf.Reset()
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "r":
						if idx := xlsxColIndex(a.Value); idx >= 0 {
							cellCol = idx
						}
					case "t":
						cellType = a.Value
					}
				}
			case "v":
				if inCell {
					inV = true
				}
			case "t":
				if inCell && cellType == "inlineStr" {
					inT = true
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "v":
				inV = false
			case "t":
				inT = false
			case "c":
				if inRow && inCell {
					val := decodeXLSXCell(cellType, valBuf.String(), shared)
					for len(curRow) <= cellCol {
						curRow = append(curRow, "")
					}
					curRow[cellCol] = strings.TrimSpace(val)
					if len(curRow) > maxCols {
						maxCols = len(curRow)
					}
				}
				inCell = false
			case "row":
				if inRow {
					if !isAllEmptyRow(curRow) {
						cp := make([]string, len(curRow))
						copy(cp, curRow)
						rows = append(rows, cp)
					}
					inRow = false
				}
			}
		case xml.CharData:
			if inCell && (inV || inT) {
				valBuf.Write(t)
			}
		}
	}

	if len(rows) == 0 {
		return nil, fmt.Errorf("工作表为空")
	}
	if len(rows) > tableMaxRows {
		truncated = true
		rows = rows[:tableMaxRows]
	}

	if maxCols < len(rows[0]) {
		maxCols = len(rows[0])
	}
	cols := make([]string, maxCols)
	for i := 0; i < maxCols; i++ {
		if i < len(rows[0]) && strings.TrimSpace(rows[0][i]) != "" {
			cols[i] = strings.TrimSpace(rows[0][i])
		} else {
			cols[i] = fmt.Sprintf("列%d", i+1)
		}
	}

	tbl := &Table{Columns: cols, Truncated: truncated}
	for _, r := range rows[1:] {
		row := make([]string, maxCols)
		for i := 0; i < maxCols && i < len(r); i++ {
			row[i] = r[i]
		}
		tbl.Rows = append(tbl.Rows, row)
	}
	return tbl, nil
}

func decodeXLSXCell(cellType, raw string, shared []string) string {
	switch cellType {
	case "s":
		idx, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || idx < 0 || idx >= len(shared) {
			return raw
		}
		return shared[idx]
	case "b":
		if strings.TrimSpace(raw) == "1" {
			return "TRUE"
		}
		return "FALSE"
	default:
		return raw
	}
}

func xlsxColIndex(ref string) int {
	col := 0
	seen := false
	for i := 0; i < len(ref); i++ {
		c := ref[i]
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		if c < 'A' || c > 'Z' {
			break
		}
		seen = true
		col = col*26 + int(c-'A'+1)
	}
	if !seen {
		return -1
	}
	return col - 1
}

func isAllEmptyRow(row []string) bool {
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}
