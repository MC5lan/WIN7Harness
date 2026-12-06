package coreutil

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"
)

const (
	maxOOXMLBytes    = 16 << 20
	maxOOXMLXMLBytes = 24 << 20
)

// ExtractDOCXText 使用 Go 标准库提取 .docx 正文与表格（零第三方依赖）。
func ExtractDOCXText(data []byte) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("DOCX 内容为空")
	}
	if len(data) > maxOOXMLBytes {
		return "", fmt.Errorf("DOCX 体积超过 %s 上限", HumanSize(maxOOXMLBytes))
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("不是有效的 .docx 文件（旧版 .doc 请先另存为 .docx）：%v", err)
	}
	var docFile *zip.File
	for _, f := range zr.File {
		if strings.EqualFold(strings.TrimPrefix(path.Clean(f.Name), "/"), "word/document.xml") {
			docFile = f
			break
		}
	}
	if docFile == nil {
		return "", fmt.Errorf("未在 .docx 中找到 word/document.xml")
	}
	rc, err := docFile.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()

	dec := xml.NewDecoder(io.LimitReader(rc, maxOOXMLXMLBytes))
	var out strings.Builder
	var inTbl, inRow, inCell, inPara, inT bool
	var cellBuf strings.Builder
	var rowCells []string
	var paraBuf strings.Builder

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("解析 DOCX XML 失败：%v", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "tbl":
				inTbl = true
			case "tr":
				if inTbl {
					inRow = true
					rowCells = rowCells[:0]
				}
			case "tc":
				if inRow {
					inCell = true
					cellBuf.Reset()
				}
			case "p":
				inPara = true
				paraBuf.Reset()
			case "t":
				if inPara {
					inT = true
				}
			case "tab":
				if inPara {
					paraBuf.WriteByte('\t')
				}
			case "br", "cr":
				if inPara {
					paraBuf.WriteByte('\n')
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inT = false
			case "p":
				if inPara {
					txt := strings.TrimSpace(paraBuf.String())
					if inCell {
						if txt != "" {
							if cellBuf.Len() > 0 {
								cellBuf.WriteByte(' ')
							}
							cellBuf.WriteString(txt)
						}
					} else if txt != "" {
						out.WriteString(txt)
						out.WriteString("\n\n")
					}
					inPara = false
				}
			case "tc":
				if inCell {
					rowCells = append(rowCells, strings.TrimSpace(cellBuf.String()))
					inCell = false
				}
			case "tr":
				if inRow {
					if !isAllEmptyRow(rowCells) {
						out.WriteString("| " + strings.Join(rowCells, " | ") + " |\n")
					}
					inRow = false
				}
			case "tbl":
				if inTbl {
					out.WriteByte('\n')
					inTbl = false
				}
			}
		case xml.CharData:
			if inPara && inT {
				paraBuf.Write(t)
			}
		}
	}

	res := strings.TrimSpace(out.String())
	if res == "" {
		return "", fmt.Errorf("DOCX 未提取到文本内容")
	}
	return res, nil
}

// ExtractPPTXText 使用 Go 标准库按页码顺序提取 .pptx 幻灯片文本。
func ExtractPPTXText(data []byte) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("PPTX 内容为空")
	}
	if len(data) > maxOOXMLBytes {
		return "", fmt.Errorf("PPTX 体积超过 %s 上限", HumanSize(maxOOXMLBytes))
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("不是有效的 .pptx 文件（旧版 .ppt 请先另存为 .pptx）：%v", err)
	}
	type slideEntry struct {
		num int
		f   *zip.File
	}
	var slides []slideEntry
	for _, f := range zr.File {
		clean := strings.ToLower(strings.TrimPrefix(path.Clean(f.Name), "/"))
		if strings.HasPrefix(clean, "ppt/slides/slide") && strings.HasSuffix(clean, ".xml") {
			numStr := strings.TrimSuffix(strings.TrimPrefix(clean, "ppt/slides/slide"), ".xml")
			n, convErr := strconv.Atoi(numStr)
			if convErr == nil {
				slides = append(slides, slideEntry{num: n, f: f})
			}
		}
	}
	if len(slides) == 0 {
		return "", fmt.Errorf("未在 .pptx 中找到幻灯片正文")
	}
	sort.Slice(slides, func(i, j int) bool { return slides[i].num < slides[j].num })

	var out strings.Builder
	for _, sl := range slides {
		txt, err := extractPPTXSlide(sl.f)
		if err != nil || strings.TrimSpace(txt) == "" {
			continue
		}
		fmt.Fprintf(&out, "## 第 %d 页\n\n%s\n\n", sl.num, txt)
	}
	res := strings.TrimSpace(out.String())
	if res == "" {
		return "", fmt.Errorf("PPTX 未提取到文本内容")
	}
	return res, nil
}

func extractPPTXSlide(f *zip.File) (string, error) {
	rc, err := f.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	dec := xml.NewDecoder(io.LimitReader(rc, maxOOXMLXMLBytes))
	var out strings.Builder
	var paraBuf strings.Builder
	var inP, inT bool
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "p":
				inP = true
				paraBuf.Reset()
			case "t":
				if inP {
					inT = true
				}
			case "br":
				if inP {
					paraBuf.WriteByte('\n')
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inT = false
			case "p":
				if inP {
					if ln := strings.TrimSpace(paraBuf.String()); ln != "" {
						out.WriteString(ln)
						out.WriteByte('\n')
					}
					inP = false
				}
			}
		case xml.CharData:
			if inP && inT {
				paraBuf.Write(t)
			}
		}
	}
	return strings.TrimSpace(out.String()), nil
}

// ExtractVSDXText 使用 Go 标准库提取 .vsdx 各页面的形状文本与连接关系（零第三方依赖）。
func ExtractVSDXText(data []byte) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("VSDX 内容为空")
	}
	if len(data) > maxOOXMLBytes {
		return "", fmt.Errorf("VSDX 体积超过 %s 上限", HumanSize(maxOOXMLBytes))
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("不是有效的 .vsdx 文件（旧版 .vsd 请使用 visio_draw 工具读取）：%v", err)
	}

	var pagesMeta *zip.File
	type pageEntry struct {
		num int
		f   *zip.File
	}
	var pages []pageEntry
	for _, f := range zr.File {
		norm := strings.ToLower(strings.TrimPrefix(path.Clean(f.Name), "/"))
		if norm == "visio/pages/pages.xml" {
			pagesMeta = f
			continue
		}
		if strings.HasPrefix(norm, "visio/pages/page") && strings.HasSuffix(norm, ".xml") {
			numStr := strings.TrimSuffix(strings.TrimPrefix(norm, "visio/pages/page"), ".xml")
			if n, convErr := strconv.Atoi(numStr); convErr == nil && n > 0 {
				pages = append(pages, pageEntry{num: n, f: f})
			}
		}
	}
	if len(pages) == 0 {
		return "", fmt.Errorf("未在 .vsdx 中找到 visio/pages/page*.xml")
	}
	sort.Slice(pages, func(i, j int) bool { return pages[i].num < pages[j].num })

	pageNames := parseVSDXPageNames(pagesMeta)

	var out strings.Builder
	for idx, p := range pages {
		name := ""
		if idx < len(pageNames) {
			name = pageNames[idx]
		}
		if name == "" {
			name = fmt.Sprintf("第 %d 页", p.num)
		}
		sec, err := extractVSDXPage(p.f, name)
		if err != nil || strings.TrimSpace(sec) == "" {
			continue
		}
		out.WriteString(sec)
		out.WriteString("\n\n")
	}
	res := strings.TrimSpace(out.String())
	if res == "" {
		return "", fmt.Errorf("VSDX 未提取到形状或连接内容")
	}
	return res, nil
}

func parseVSDXPageNames(f *zip.File) []string {
	if f == nil {
		return nil
	}
	rc, err := f.Open()
	if err != nil {
		return nil
	}
	defer rc.Close()
	dec := xml.NewDecoder(io.LimitReader(rc, maxOOXMLXMLBytes))
	var names []string
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "Page" {
			continue
		}
		var name, nameU string
		for _, a := range se.Attr {
			switch a.Name.Local {
			case "Name":
				name = strings.TrimSpace(a.Value)
			case "NameU":
				nameU = strings.TrimSpace(a.Value)
			}
		}
		if name != "" {
			names = append(names, name)
		} else {
			names = append(names, nameU)
		}
	}
	return names
}

func extractVSDXPage(f *zip.File, pageName string) (string, error) {
	rc, err := f.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	dec := xml.NewDecoder(io.LimitReader(rc, maxOOXMLXMLBytes))

	type vsdxShape struct {
		id    string
		name  string
		text  string
		isCon bool
	}
	type vsdxConn struct {
		fromSheet string
		fromCell  string
		toSheet   string
	}

	var shapes []*vsdxShape
	shapeByID := map[string]*vsdxShape{}
	var conns []vsdxConn

	var stack []*vsdxShape
	inText := false
	var textBuf strings.Builder

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "Shape":
				sh := &vsdxShape{}
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "ID":
						sh.id = strings.TrimSpace(a.Value)
					case "Name":
						sh.name = strings.TrimSpace(a.Value)
					case "NameU":
						if sh.name == "" {
							sh.name = strings.TrimSpace(a.Value)
						}
					}
				}
				if strings.Contains(strings.ToLower(sh.name), "connector") || strings.Contains(sh.name, "连接") {
					sh.isCon = true
				}
				stack = append(stack, sh)
			case "Text":
				if len(stack) > 0 {
					inText = true
					textBuf.Reset()
				}
			case "Connect":
				var c vsdxConn
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "FromSheet":
						c.fromSheet = strings.TrimSpace(a.Value)
					case "FromCell":
						c.fromCell = strings.TrimSpace(a.Value)
					case "ToSheet":
						c.toSheet = strings.TrimSpace(a.Value)
					}
				}
				if c.fromSheet != "" && c.toSheet != "" {
					conns = append(conns, c)
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "Text":
				if inText && len(stack) > 0 {
					top := stack[len(stack)-1]
					txt := strings.Join(strings.Fields(textBuf.String()), " ")
					if txt != "" {
						if top.text != "" {
							top.text += " "
						}
						top.text += txt
					}
					inText = false
				}
			case "Shape":
				if len(stack) > 0 {
					sh := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					if sh.id != "" {
						shapes = append(shapes, sh)
						shapeByID[sh.id] = sh
					}
				}
			}
		case xml.CharData:
			if inText {
				textBuf.Write(t)
			}
		}
	}

	type edge struct {
		fromID string
		toID   string
		label  string
	}
	connEnds := map[string]*edge{}
	for _, c := range conns {
		e := connEnds[c.fromSheet]
		if e == nil {
			e = &edge{}
			if cs := shapeByID[c.fromSheet]; cs != nil {
				e.label = cs.text
				cs.isCon = true
			}
			connEnds[c.fromSheet] = e
		}
		if strings.EqualFold(c.fromCell, "BeginX") || strings.EqualFold(c.fromCell, "BeginY") {
			e.fromID = c.toSheet
		} else if strings.EqualFold(c.fromCell, "EndX") || strings.EqualFold(c.fromCell, "EndY") {
			e.toID = c.toSheet
		}
	}

	var nodes []string
	for _, sh := range shapes {
		if sh.isCon || sh.text == "" {
			continue
		}
		nodes = append(nodes, fmt.Sprintf("- #%s: %s", sh.id, sh.text))
	}

	labelOf := func(id string) string {
		if sh := shapeByID[id]; sh != nil {
			if sh.text != "" {
				return sh.text
			}
			if sh.name != "" {
				return sh.name
			}
		}
		return "#" + id
	}
	var edges []string
	for _, e := range connEnds {
		if e.fromID == "" || e.toID == "" {
			continue
		}
		if e.label != "" {
			edges = append(edges, fmt.Sprintf("- %s --(%s)--> %s", labelOf(e.fromID), e.label, labelOf(e.toID)))
		} else {
			edges = append(edges, fmt.Sprintf("- %s --> %s", labelOf(e.fromID), labelOf(e.toID)))
		}
	}
	sort.Strings(edges)

	if len(nodes) == 0 && len(edges) == 0 {
		return "", nil
	}
	var out strings.Builder
	fmt.Fprintf(&out, "## 页面：%s\n", pageName)
	if len(nodes) > 0 {
		out.WriteString("\n### 节点与文本\n")
		out.WriteString(strings.Join(nodes, "\n"))
		out.WriteByte('\n')
	}
	if len(edges) > 0 {
		out.WriteString("\n### 连接关系\n")
		out.WriteString(strings.Join(edges, "\n"))
		out.WriteByte('\n')
	}
	return strings.TrimSpace(out.String()), nil
}
