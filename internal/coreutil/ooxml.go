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
