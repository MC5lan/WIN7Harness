// Package common provides shared OOXML validation, CJK layout metrics,
// color normalization, image decoding, and Office/WPS capability probing.
package common

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// LintReport summarizes structural and content checks on a generated OOXML package.
type LintReport struct {
	Valid    bool           `json:"valid"`
	Warnings []string       `json:"warnings,omitempty"`
	Errors   []string       `json:"errors,omitempty"`
	Stats    map[string]int `json:"stats,omitempty"`
}

// Summary returns a concise human-readable summary of warnings/errors.
func (r LintReport) Summary() string {
	if r.Valid && len(r.Warnings) == 0 {
		return ""
	}
	var b strings.Builder
	for _, e := range r.Errors {
		b.WriteString("LINT_ERROR: " + e + "\n")
	}
	for _, w := range r.Warnings {
		b.WriteString("LINT_WARN: " + w + "\n")
	}
	return strings.TrimSpace(b.String())
}

var (
	placeholderRe  = regexp.MustCompile(`\{\{[^{}]{1,64}\}\}`)
	txBodyBlockRe  = regexp.MustCompile(`(?s)<p:txBody\b[^>]*>(.*?)</p:txBody>`)
	calcPrTagRe    = regexp.MustCompile(`<calcPr(?:[\s>/]|$)`)
)

type relsDoc struct {
	Relationships []relEntry `xml:"Relationship"`
}

type relEntry struct {
	ID         string `xml:"Id,attr"`
	Type       string `xml:"Type,attr"`
	Target     string `xml:"Target,attr"`
	TargetMode string `xml:"TargetMode,attr"`
}

// LintOOXMLZip validates zip structure, required parts, well-formed XML,
// internal .rels target integrity, and optionally leftover {{placeholder}} tokens.
func LintOOXMLZip(zipPath string, requiredParts []string, checkPlaceholders ...bool) LintReport {
	rep := LintReport{
		Valid: true,
		Stats: map[string]int{},
	}
	checkPH := len(checkPlaceholders) > 0 && checkPlaceholders[0]

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		rep.Valid = false
		rep.Errors = append(rep.Errors, fmt.Sprintf("无法作为 ZIP 打开 %s: %v", filepath.Base(zipPath), err))
		return rep
	}
	defer zr.Close()

	entries := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		cleanName := strings.TrimPrefix(path.Clean(strings.ReplaceAll(f.Name, "\\", "/")), "/")
		entries[cleanName] = f
	}
	rep.Stats["entries"] = len(entries)

	for _, req := range requiredParts {
		req = strings.TrimPrefix(path.Clean(req), "/")
		if _, ok := entries[req]; !ok {
			rep.Valid = false
			rep.Errors = append(rep.Errors, fmt.Sprintf("缺少必要 OOXML 部件: %s", req))
		}
	}

	seenPlaceholders := map[string]bool{}
	slideMasterThemes := map[string]string{}
	notesMasterThemes := map[string]string{}
	budget := NewZipBudget()

	for name, f := range entries {
		low := strings.ToLower(name)
		if !strings.HasSuffix(low, ".xml") && !strings.HasSuffix(low, ".rels") {
			continue
		}
		raw, rerr := budget.ReadEntry(f)
		if rerr != nil {
			rep.Valid = false
			rep.Errors = append(rep.Errors, fmt.Sprintf("读取 %s 失败: %v", name, rerr))
			continue
		}

		// Parse every XML token to ensure well-formedness.
		dec := xml.NewDecoder(bytes.NewReader(raw))
		for {
			tok, derr := dec.Token()
			if derr == io.EOF {
				break
			}
			if derr != nil {
				rep.Valid = false
				rep.Errors = append(rep.Errors, fmt.Sprintf("%s XML 格式非法: %v", name, derr))
				break
			}
			if checkPH && !strings.HasSuffix(low, ".rels") {
				if cd, ok := tok.(xml.CharData); ok {
					for _, m := range placeholderRe.FindAllString(string(cd), -1) {
						if !seenPlaceholders[m] {
							seenPlaceholders[m] = true
							rep.Warnings = append(rep.Warnings, fmt.Sprintf("发现未替换占位符 %s（位于 %s）", m, name))
						}
					}
				}
			}
		}

		// Verify semantic rules for PPTX / XLSX OOXML compatibility (e.g. Office 2013).
		if (strings.HasPrefix(low, "ppt/slides/slide") || strings.HasPrefix(low, "ppt/notesslides/notesslide")) && strings.HasSuffix(low, ".xml") {
			for _, m := range txBodyBlockRe.FindAllStringSubmatch(string(raw), -1) {
				if !strings.Contains(m[1], "<a:p") {
					rep.Valid = false
					rep.Errors = append(rep.Errors, fmt.Sprintf("%s 中存在不含 <a:p> 的空 <p:txBody>（PowerPoint 2013 会报错打不开）", name))
					break
				}
			}
		}
		if low == "xl/workbook.xml" {
			if n := len(calcPrTagRe.FindAllStringIndex(string(raw), -1)); n > 1 {
				rep.Valid = false
				rep.Errors = append(rep.Errors, fmt.Sprintf("%s 中存在 %d 个 <calcPr> 节点（Excel 2013 会提示文件损坏）", name, n))
			}
		}

		// Verify .rels internal targets exist in the zip archive.
		if strings.HasSuffix(low, ".rels") {
			var rd relsDoc
			if err := xml.Unmarshal(raw, &rd); err == nil {
				baseDir := relBaseDir(name)
				isSlideMasterRel := strings.HasPrefix(low, "ppt/slidemasters/_rels/slidemaster") && strings.HasSuffix(low, ".xml.rels")
				isNotesMasterRel := strings.HasPrefix(low, "ppt/notesmasters/_rels/notesmaster") && strings.HasSuffix(low, ".xml.rels")
				for _, rel := range rd.Relationships {
					if strings.EqualFold(strings.TrimSpace(rel.TargetMode), "External") {
						continue
					}
					tgt := strings.TrimSpace(rel.Target)
					if tgt == "" || strings.HasPrefix(tgt, "#") {
						continue
					}
					if idx := strings.IndexByte(tgt, '#'); idx >= 0 {
						tgt = tgt[:idx]
					}
					var resolved string
					if strings.HasPrefix(tgt, "/") {
						resolved = strings.TrimPrefix(path.Clean(tgt), "/")
					} else {
						resolved = strings.TrimPrefix(path.Clean(path.Join(baseDir, tgt)), "/")
					}
					if resolved == "." || resolved == "" {
						continue
					}
					if _, ok := entries[resolved]; !ok {
						rep.Valid = false
						rep.Errors = append(rep.Errors, fmt.Sprintf("%s 中的关系 %s 指向不存在的部件: %s", name, rel.ID, resolved))
					}
					if strings.HasSuffix(strings.ToLower(rel.Type), "/relationships/theme") {
						if isSlideMasterRel {
							slideMasterThemes[resolved] = name
						} else if isNotesMasterRel {
							notesMasterThemes[resolved] = name
						}
					}
				}
			}
		}
	}
	for themePath, smRel := range slideMasterThemes {
		if nmRel, dup := notesMasterThemes[themePath]; dup {
			rep.Valid = false
			rep.Errors = append(rep.Errors, fmt.Sprintf("slideMaster (%s) 与 notesMaster (%s) 共用了同一个主题部件 %s（PowerPoint 2013 会报错打不开）", smRel, nmRel, themePath))
		}
	}
	return rep
}

// relBaseDir maps "_rels/.rels" -> "" and "word/_rels/document.xml.rels" -> "word".
func relBaseDir(relsPath string) string {
	dir := path.Dir(relsPath) // e.g. "_rels" or "word/_rels"
	if dir == "_rels" || dir == "." {
		return ""
	}
	return strings.TrimSuffix(dir, "/_rels")
}

// CJKDisplayWidth estimates terminal/document display column width:
// ASCII = 1.0, CJK / fullwidth = 2.05.
func CJKDisplayWidth(s string) float64 {
	var w float64
	for _, r := range s {
		switch {
		case r == '\r' || r == '\n':
			continue
		case r <= 0x7f:
			w += 1.0
		case isWideRune(r):
			w += 2.05
		default:
			w += 1.2
		}
	}
	return w
}

func isWideRune(r rune) bool {
	return (r >= 0x1100 && r <= 0x115F) ||
		(r >= 0x2E80 && r <= 0x9FFF) ||
		(r >= 0xAC00 && r <= 0xD7AF) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFE10 && r <= 0xFE6F) ||
		(r >= 0xFF01 && r <= 0xFF60) ||
		(r >= 0xFFE0 && r <= 0xFFE6) ||
		(r >= 0x20000 && r <= 0x2FFFF)
}

var semanticColors = map[string]string{
	"navy":     "0F294A",
	"blue":     "2563EB",
	"darkblue": "1B365D",
	"sky":      "0284C7",
	"teal":     "0D9488",
	"green":    "16A34A",
	"amber":    "D97706",
	"yellow":   "CA8A04",
	"orange":   "EA580C",
	"red":      "DC2626",
	"crimson":  "C00000",
	"purple":   "7C3AED",
	"slate":    "334155",
	"gray":     "64748B",
	"grey":     "64748B",
	"black":    "111827",
	"white":    "FFFFFF",
}

// NormalizeHexColor returns a 6-digit uppercase RRGGBB hex string.
func NormalizeHexColor(raw, fallback string) string {
	s := strings.TrimSpace(strings.TrimPrefix(raw, "#"))
	if s == "" {
		return strings.TrimPrefix(strings.ToUpper(fallback), "#")
	}
	if mapped, ok := semanticColors[strings.ToLower(s)]; ok {
		return mapped
	}
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return strings.TrimPrefix(strings.ToUpper(fallback), "#")
	}
	for i := 0; i < 6; i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return strings.TrimPrefix(strings.ToUpper(fallback), "#")
		}
	}
	return strings.ToUpper(s)
}

// ValidateImageFile reads a PNG or JPEG file and returns its normalized extension
// ("png" or "jpg"), pixel dimensions, and raw bytes.
func ValidateImageFile(imgPath string) (ext string, widthPx, heightPx int, data []byte, err error) {
	imgPath = strings.TrimSpace(imgPath)
	if imgPath == "" {
		return "", 0, 0, nil, fmt.Errorf("图片路径为空")
	}
	data, err = os.ReadFile(imgPath)
	if err != nil {
		return "", 0, 0, nil, fmt.Errorf("读取图片失败: %v", err)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", 0, 0, nil, fmt.Errorf("不支持的图片格式或文件损坏 (%s): %v", filepath.Base(imgPath), err)
	}
	switch strings.ToLower(format) {
	case "png":
		ext = "png"
	case "jpeg", "jpg":
		ext = "jpg"
	default:
		return "", 0, 0, nil, fmt.Errorf("仅支持 PNG/JPG 图片嵌入（当前为 %s）", format)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return "", 0, 0, nil, fmt.Errorf("图片尺寸无效: %dx%d", cfg.Width, cfg.Height)
	}
	return ext, cfg.Width, cfg.Height, data, nil
}

type pptxBox struct {
	Name       string
	X, Y       int64
	CX, CY     int64
	Foreground bool
}

type pptxPresXML struct {
	SldSz struct {
		CX int64 `xml:"cx,attr"`
		CY int64 `xml:"cy,attr"`
	} `xml:"sldSz"`
}

type pptxSldXML struct {
	CSld struct {
		SpTree struct {
			Shapes []struct {
				NvSpPr struct {
					CNvPr struct {
						Name string `xml:"name,attr"`
					} `xml:"cNvPr"`
					CNvSpPr struct {
						TxBox string `xml:"txBox,attr"`
					} `xml:"cNvSpPr"`
				} `xml:"nvSpPr"`
				SpPr struct {
					Xfrm struct {
						Off struct {
							X int64 `xml:"x,attr"`
							Y int64 `xml:"y,attr"`
						} `xml:"off"`
						Ext struct {
							CX int64 `xml:"cx,attr"`
							CY int64 `xml:"cy,attr"`
						} `xml:"ext"`
					} `xml:"xfrm"`
				} `xml:"spPr"`
			} `xml:"sp"`
			Pics []struct {
				NvPicPr struct {
					CNvPr struct {
						Name string `xml:"name,attr"`
					} `xml:"cNvPr"`
				} `xml:"nvPicPr"`
				SpPr struct {
					Xfrm struct {
						Off struct {
							X int64 `xml:"x,attr"`
							Y int64 `xml:"y,attr"`
						} `xml:"off"`
						Ext struct {
							CX int64 `xml:"cx,attr"`
							CY int64 `xml:"cy,attr"`
						} `xml:"ext"`
					} `xml:"xfrm"`
				} `xml:"spPr"`
			} `xml:"pic"`
			Frames []struct {
				NvGraphicFramePr struct {
					CNvPr struct {
						Name string `xml:"name,attr"`
					} `xml:"cNvPr"`
				} `xml:"nvGraphicFramePr"`
				Xfrm struct {
					Off struct {
						X int64 `xml:"x,attr"`
						Y int64 `xml:"y,attr"`
					} `xml:"off"`
					Ext struct {
						CX int64 `xml:"cx,attr"`
						CY int64 `xml:"cy,attr"`
					} `xml:"ext"`
				} `xml:"xfrm"`
			} `xml:"graphicFrame"`
		} `xml:"spTree"`
	} `xml:"cSld"`
}

var slideFileRe = regexp.MustCompile(`^ppt/slides/slide(\d+)\.xml$`)

// LintPPTXGeometry performs static EMU bounding-box checks on a .pptx archive:
//  1. Flags shapes extending outside the slide canvas.
//  2. Flags foreground content elements (text boxes, images, charts, tables)
//     whose pairwise overlap exceeds 15% of the smaller element's area.
func LintPPTXGeometry(zipPath string) []string {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil
	}
	defer zr.Close()

	var sldCX, sldCY int64 = 12192000, 6858000
	type slideItem struct {
		num int
		f   *zip.File
	}
	var slides []slideItem
	budget := NewZipBudget()

	for _, f := range zr.File {
		if f.Name == "ppt/presentation.xml" {
			if raw, rerr := budget.ReadEntry(f); rerr == nil {
				var px pptxPresXML
				if xml.Unmarshal(raw, &px) == nil && px.SldSz.CX > 0 && px.SldSz.CY > 0 {
					sldCX = px.SldSz.CX
					sldCY = px.SldSz.CY
				}
			}
		} else if m := slideFileRe.FindStringSubmatch(f.Name); m != nil {
			n, _ := strconv.Atoi(m[1])
			slides = append(slides, slideItem{num: n, f: f})
		}
	}
	sort.Slice(slides, func(i, j int) bool { return slides[i].num < slides[j].num })

	const tolEMU = 10000
	var warnings []string

	for _, sl := range slides {
		raw, rerr := budget.ReadEntry(sl.f)
		if rerr != nil {
			continue
		}
		var sx pptxSldXML
		if err := xml.Unmarshal(raw, &sx); err != nil {
			continue
		}

		var boxes []pptxBox
		for _, sp := range sx.CSld.SpTree.Shapes {
			cx, cy := sp.SpPr.Xfrm.Ext.CX, sp.SpPr.Xfrm.Ext.CY
			if cx <= 0 || cy <= 0 {
				continue
			}
			boxes = append(boxes, pptxBox{
				Name:       sp.NvSpPr.CNvPr.Name,
				X:          sp.SpPr.Xfrm.Off.X,
				Y:          sp.SpPr.Xfrm.Off.Y,
				CX:         cx,
				CY:         cy,
				Foreground: sp.NvSpPr.CNvSpPr.TxBox == "1",
			})
		}
		for _, pic := range sx.CSld.SpTree.Pics {
			cx, cy := pic.SpPr.Xfrm.Ext.CX, pic.SpPr.Xfrm.Ext.CY
			if cx <= 0 || cy <= 0 {
				continue
			}
			boxes = append(boxes, pptxBox{
				Name:       pic.NvPicPr.CNvPr.Name,
				X:          pic.SpPr.Xfrm.Off.X,
				Y:          pic.SpPr.Xfrm.Off.Y,
				CX:         cx,
				CY:         cy,
				Foreground: true,
			})
		}
		for _, fr := range sx.CSld.SpTree.Frames {
			cx, cy := fr.Xfrm.Ext.CX, fr.Xfrm.Ext.CY
			if cx <= 0 || cy <= 0 {
				continue
			}
			boxes = append(boxes, pptxBox{
				Name:       fr.NvGraphicFramePr.CNvPr.Name,
				X:          fr.Xfrm.Off.X,
				Y:          fr.Xfrm.Off.Y,
				CX:         cx,
				CY:         cy,
				Foreground: true,
			})
		}

		for _, b := range boxes {
			if b.X < -tolEMU || b.Y < -tolEMU || b.X+b.CX > sldCX+tolEMU || b.Y+b.CY > sldCY+tolEMU {
				warnings = append(warnings, fmt.Sprintf("第 %d 页元素 %q 超出画布边界", sl.num, b.Name))
			}
		}

		for i := 0; i < len(boxes); i++ {
			if !boxes[i].Foreground {
				continue
			}
			for j := i + 1; j < len(boxes); j++ {
				if !boxes[j].Foreground {
					continue
				}
				a, b := boxes[i], boxes[j]
				ox := min64(a.X+a.CX, b.X+b.CX) - max64(a.X, b.X)
				oy := min64(a.Y+a.CY, b.Y+b.CY) - max64(a.Y, b.Y)
				if ox <= 0 || oy <= 0 {
					continue
				}
				overlap := ox * oy
				minArea := min64(a.CX*a.CY, b.CX*b.CY)
				if minArea > 0 && float64(overlap)/float64(minArea) > 0.15 {
					pct := int(float64(overlap) * 100.0 / float64(minArea))
					warnings = append(warnings, fmt.Sprintf("第 %d 页前景元素 %q 与 %q 重叠率达 %d%%，建议调整版式或精简内容", sl.num, a.Name, b.Name, pct))
				}
			}
		}
	}
	return warnings
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
