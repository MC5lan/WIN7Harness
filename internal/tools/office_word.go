package tools

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"win7harness/internal/coreutil"
	"win7harness/internal/office/common"
	"win7harness/internal/office/docx"
)

func init() {
	register(Tool{
		Name: "word_doc",
		Desc: "读写与生成高标准 Word 文档（.docx/.doc），支持主题/公文红头、封面目录、表格插图、模板填充与导 PDF。",
		Schema: `{
  "type":"object",
  "properties":{
    "action":{"type":"string","enum":["probe","read","create","template","to_pdf"],"description":"操作类型：probe 检测本机 Word/WPS，read 读取文档，create 生成高标准文档，template 基于模板替换占位符/追加表格行，to_pdf 导出 PDF"},
    "path":{"type":"string","description":"源文件或目标文件路径（read/to_pdf 时为源文档；create 时也可作 output_path 的别名）"},
    "template_path":{"type":"string","description":"template 动作的模板 .docx/.doc 路径"},
    "output_path":{"type":"string","description":"输出文件路径（默认 .docx 或 .pdf）"},
    "theme":{"type":"string","enum":["business_blue","gov_gb9704","tech_spec","executive_clean"],"description":"排版主题，默认 business_blue（gov_gb9704 为 GB/T 9704 公文红头规范）"},
    "title":{"type":"string","description":"文档标题（create 可选）"},
    "subtitle":{"type":"string","description":"文档副标题（create 可选）"},
    "cover":{"type":"object","description":"可选独立封面或公文红头：{title,subtitle,author,department,date,classification,issuer,doc_no,logo_path}"},
    "toc":{"type":"boolean","description":"是否插入自动目录域（默认 false）"},
    "header":{"type":"string","description":"页眉文字（可选）"},
    "footer":{"type":"string","description":"页脚文字（可选）"},
    "page_numbers":{"type":"boolean","description":"是否显示页码（默认 true）"},
    "markdown":{"type":"string","description":"create 时要写入的 Markdown 正文（支持标题、行内粗斜体/代码/链接、Callout、多级列表、表格、代码块、图片）"},
    "blocks":{"type":"array","description":"可选的结构化内容块数组：{type,level,text,title,tone,items,headers,rows,col_widths,aligns,merges,path,caption,orientation}。其中 table 块的 col_widths 为列宽相对权重数字数组（支持整数或小数）；merges 为合并单元格数组，支持 {\"row\":0,\"col\":0,\"colspan\":2,\"rowspan\":1}（0 基索引，第 0 行为表头）或 \"A5:B5\"（1 基区域字符串，第 1 行为表头）","items":{"type":"object"}},
    "replacements":{"type":"object","description":"template 动作的占位符键值映射，如 {\"{{week}}\": \"第49周\"}"},
    "table_index":{"type":"integer","description":"template 动作要追加行的表格序号（从 1 开始）"},
    "append_rows":{"type":"array","description":"template 动作向指定表格追加的行数据（二维字符串数组）","items":{"type":"array","items":{"type":"string"}}},
    "update_fields":{"type":"boolean","description":"保存后是否尝试调用本机 Word/WPS 刷新目录与页码域（默认 false）"},
    "export_pdf":{"type":"boolean","description":"create/template 保存后是否同时导出同名 .pdf（需本机 Word/WPS）"}
  },
  "required":["action"]
}`,
		Run: runWordDoc,
	})
}

type wordJobXML struct {
	XMLName      xml.Name             `xml:"word_job"`
	Action       string               `xml:"action"`
	InputPath    string               `xml:"input_path,omitempty"`
	TemplatePath string               `xml:"template_path,omitempty"`
	OutputPath   string               `xml:"output_path,omitempty"`
	PDFPath      string               `xml:"pdf_path,omitempty"`
	SaveFormat   int                  `xml:"save_format,omitempty"`
	Title        string               `xml:"title,omitempty"`
	Subtitle     string               `xml:"subtitle,omitempty"`
	TableIndex   int                  `xml:"table_index,omitempty"`
	Blocks       []wordBlockXML       `xml:"blocks>block,omitempty"`
	Replacements []wordReplacementXML `xml:"replacements>item,omitempty"`
	AppendRows   []wordRowXML         `xml:"append_rows>row,omitempty"`
}

type wordBlockXML struct {
	Type  string       `xml:"type"`
	Level int          `xml:"level,omitempty"`
	Text  string       `xml:"text,omitempty"`
	Items []string     `xml:"items>item,omitempty"`
	Rows  []wordRowXML `xml:"rows>row,omitempty"`
}

type wordRowXML struct {
	Cells []string `xml:"cell"`
}

type wordReplacementXML struct {
	Key   string `xml:"key"`
	Value string `xml:"value"`
}

func runWordDoc(ctx *Context, args map[string]interface{}) (Result, error) {
	action := strings.ToLower(strings.TrimSpace(Get(args, "action")))
	switch action {
	case "probe":
		return Result{Output: common.ProbeSuite(false).FormatReport(), Display: true, Title: "Word 本机环境检测"}, nil

	case "read":
		rawPath := firstNonBlank(Get(args, "path"), Get(args, "template_path"))
		p, err := prepareOfficeReadPath(ctx, rawPath, "读取 Word 文档")
		if err != nil {
			return Result{}, err
		}
		if strings.EqualFold(filepath.Ext(p), ".docx") {
			raw, rerr := os.ReadFile(p)
			if rerr != nil {
				return Result{}, rerr
			}
			txt, derr := coreutil.ExtractDOCXText(raw)
			if derr != nil {
				return Result{}, derr
			}
			return Result{Output: txt, Display: true, Title: "读取 Word：" + filepath.Base(p)}, nil
		}
		out, err := runOfficeScript(ctx, wordPSScript, wordJobXML{Action: "read", InputPath: p}, 60*time.Second)
		if err != nil {
			return Result{}, err
		}
		return Result{Output: out, Display: true, Title: "读取 Word：" + filepath.Base(p)}, nil

	case "create":
		rawOut := firstNonBlank(Get(args, "output_path"), Get(args, "path"))
		outPath, err := prepareOfficeWritePath(ctx, rawOut, ".docx", "生成 Word 文档")
		if err != nil {
			return Result{}, err
		}
		if strings.EqualFold(filepath.Ext(outPath), ".docx") {
			spec, err := parseDocxSpec(ctx, args)
			if err != nil {
				return Result{}, err
			}
			res, err := docx.WriteDocument(outPath, spec)
			if err != nil {
				return Result{}, err
			}
			var msg strings.Builder
			fmt.Fprintf(&msg, "已生成 Word 文档：%s\n段落：%d，表格：%d，图片：%d", res.OutputPath, res.Paragraphs, res.Tables, res.Images)
			if ls := res.Lint.Summary(); ls != "" {
				msg.WriteString("\n\n" + ls)
			}
			exportPDF := GetBool(args, "export_pdf", false)
			updateFields := GetBool(args, "update_fields", false)
			if exportPDF || updateFields {
				pdfPath := ""
				if exportPDF {
					pdfPath = strings.TrimSuffix(outPath, filepath.Ext(outPath)) + ".pdf"
				}
				if out, cerr := runOfficeScript(ctx, wordPSScript, wordJobXML{
					Action:     "post",
					InputPath:  outPath,
					OutputPath: outPath,
					PDFPath:    pdfPath,
				}, 90*time.Second); cerr != nil {
					msg.WriteString("\n\n[提示] .docx 已成功生成，但本机 Word/WPS 刷新域或导出 PDF 未执行：" + cerr.Error())
				} else if strings.TrimSpace(out) != "" {
					msg.WriteString("\n" + strings.TrimSpace(out))
				}
			}
			return Result{Output: msg.String(), Display: true, Title: "已生成 Word：" + filepath.Base(outPath)}, nil
		}

		// Legacy .doc path via COM
		blocks := collectWordBlocks(args)
		if len(blocks) == 0 && strings.TrimSpace(Get(args, "title")) == "" {
			return Result{}, fmt.Errorf("create 动作需要提供 markdown、blocks 或 title")
		}
		job := wordJobXML{
			Action:     "create",
			OutputPath: outPath,
			SaveFormat: wordSaveFormat(outPath),
			Title:      strings.TrimSpace(Get(args, "title")),
			Subtitle:   strings.TrimSpace(Get(args, "subtitle")),
			Blocks:     blocks,
		}
		if GetBool(args, "export_pdf", false) {
			job.PDFPath = strings.TrimSuffix(outPath, filepath.Ext(outPath)) + ".pdf"
		}
		out, err := runOfficeScript(ctx, wordPSScript, job, 120*time.Second)
		if err != nil {
			return Result{}, err
		}
		return Result{Output: out, Display: true, Title: "已生成 Word：" + filepath.Base(outPath)}, nil

	case "template":
		rawTpl := firstNonBlank(Get(args, "template_path"), Get(args, "path"))
		tplPath, err := prepareOfficeReadPath(ctx, rawTpl, "读取 Word 模板")
		if err != nil {
			return Result{}, err
		}
		rawOut := Get(args, "output_path")
		if strings.TrimSpace(rawOut) == "" {
			return Result{}, fmt.Errorf("template 动作必须指定 output_path（避免直接覆盖模板）")
		}
		outPath, err := prepareOfficeWritePath(ctx, rawOut, filepath.Ext(tplPath), "基于模板生成 Word 文档")
		if err != nil {
			return Result{}, err
		}
		if strings.EqualFold(filepath.Ext(tplPath), ".docx") && strings.EqualFold(filepath.Ext(outPath), ".docx") {
			reps := map[string]string{}
			if m, ok := args["replacements"].(map[string]interface{}); ok {
				for k, v := range m {
					if strings.TrimSpace(k) != "" {
						reps[k] = fmt.Sprint(v)
					}
				}
			}
			var appendRows [][]string
			for _, r := range collectWordRows(args["append_rows"]) {
				appendRows = append(appendRows, r.Cells)
			}
			res, err := docx.FillTemplate(tplPath, outPath, docx.TemplateSpec{
				Replacements: reps,
				TableIndex:   GetInt(args, "table_index", 1),
				AppendRows:   appendRows,
			})
			if err != nil {
				return Result{}, err
			}
			var msg strings.Builder
			fmt.Fprintf(&msg, "已基于模板生成 Word 文档：%s（替换 %d 处，追加表格行 %d 行）", res.OutputPath, res.Replacements, res.AppendedRows)
			if ls := res.Lint.Summary(); ls != "" {
				msg.WriteString("\n\n" + ls)
			}
			exportPDF := GetBool(args, "export_pdf", false)
			updateFields := GetBool(args, "update_fields", false)
			if exportPDF || updateFields {
				pdfPath := ""
				if exportPDF {
					pdfPath = strings.TrimSuffix(outPath, filepath.Ext(outPath)) + ".pdf"
				}
				if out, cerr := runOfficeScript(ctx, wordPSScript, wordJobXML{
					Action:     "post",
					InputPath:  outPath,
					OutputPath: outPath,
					PDFPath:    pdfPath,
				}, 90*time.Second); cerr != nil {
					msg.WriteString("\n\n[提示] .docx 已成功生成，但本机 Word/WPS 刷新域或导出 PDF 未执行：" + cerr.Error())
				} else if strings.TrimSpace(out) != "" {
					msg.WriteString("\n" + strings.TrimSpace(out))
				}
			}
			return Result{Output: msg.String(), Display: true, Title: "已套模板生成：" + filepath.Base(outPath)}, nil
		}

		job := wordJobXML{
			Action:       "template",
			TemplatePath: tplPath,
			OutputPath:   outPath,
			SaveFormat:   wordSaveFormat(outPath),
			TableIndex:   GetInt(args, "table_index", 0),
			Blocks:       collectWordBlocks(args),
			Replacements: collectWordReplacements(args),
			AppendRows:   collectWordRows(args["append_rows"]),
		}
		if GetBool(args, "export_pdf", false) {
			job.PDFPath = strings.TrimSuffix(outPath, filepath.Ext(outPath)) + ".pdf"
		}
		out, err := runOfficeScript(ctx, wordPSScript, job, 120*time.Second)
		if err != nil {
			return Result{}, err
		}
		return Result{Output: out, Display: true, Title: "已套模板生成：" + filepath.Base(outPath)}, nil

	case "to_pdf":
		srcPath, err := prepareOfficeReadPath(ctx, Get(args, "path"), "读取 Word 文档以导出 PDF")
		if err != nil {
			return Result{}, err
		}
		rawOut := strings.TrimSpace(Get(args, "output_path"))
		if rawOut == "" {
			rawOut = strings.TrimSuffix(srcPath, filepath.Ext(srcPath)) + ".pdf"
		}
		outPath, err := prepareOfficeWritePath(ctx, rawOut, ".pdf", "导出 PDF")
		if err != nil {
			return Result{}, err
		}
		out, err := runOfficeScript(ctx, wordPSScript, wordJobXML{
			Action:     "to_pdf",
			InputPath:  srcPath,
			OutputPath: outPath,
		}, 90*time.Second)
		if err != nil {
			return Result{}, err
		}
		return Result{Output: out, Display: true, Title: "已导出 PDF：" + filepath.Base(outPath)}, nil

	default:
		return Result{}, fmt.Errorf("不支持的 word_doc action=%q（支持 probe/read/create/template/to_pdf）", action)
	}
}

func parseDocxSpec(ctx *Context, args map[string]interface{}) (docx.DocumentSpec, error) {
	var spec docx.DocumentSpec
	raw, err := json.Marshal(args)
	if err != nil {
		return spec, fmt.Errorf("word_doc 参数序列化失败: %w", err)
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		return spec, fmt.Errorf("word_doc 参数格式错误: %w", err)
	}
	if md := strings.TrimSpace(Get(args, "markdown")); md != "" {
		mdBlocks := docx.ParseMarkdown(md)
		spec.Blocks = append(mdBlocks, spec.Blocks...)
	}
	if spec.Cover != nil && strings.TrimSpace(spec.Cover.LogoPath) != "" {
		p, err := prepareOfficeReadPath(ctx, spec.Cover.LogoPath, "嵌入封面 Logo 到 Word")
		if err != nil {
			return spec, err
		}
		spec.Cover.LogoPath = p
	}
	for i := range spec.Blocks {
		if strings.EqualFold(strings.TrimSpace(spec.Blocks[i].Type), "image") && strings.TrimSpace(spec.Blocks[i].Path) != "" {
			p, err := prepareOfficeReadPath(ctx, spec.Blocks[i].Path, "嵌入图片到 Word")
			if err != nil {
				return spec, err
			}
			spec.Blocks[i].Path = p
		}
	}
	if len(spec.Blocks) == 0 && strings.TrimSpace(spec.Title) == "" && spec.Cover == nil {
		return spec, fmt.Errorf("create 动作需要提供 markdown、blocks、title 或 cover")
	}
	return spec, nil
}

// wordDocxBlocks 把 Word 任务块转成纯 Go DOCX 生成器的内容块。
func wordDocxBlocks(blocks []wordBlockXML) []coreutil.DocxBlock {
	out := make([]coreutil.DocxBlock, 0, len(blocks))
	for _, b := range blocks {
		rows := make([][]string, 0, len(b.Rows))
		for _, r := range b.Rows {
			rows = append(rows, append([]string(nil), r.Cells...))
		}
		out = append(out, coreutil.DocxBlock{
			Type:  b.Type,
			Level: b.Level,
			Text:  b.Text,
			Items: append([]string(nil), b.Items...),
			Rows:  rows,
		})
	}
	return out
}

func wordSaveFormat(p string) int {
	if strings.EqualFold(filepath.Ext(p), ".doc") {
		return 0 // wdFormatDocument
	}
	return 16 // wdFormatXMLDocument (.docx)
}

func firstNonBlank(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func collectWordReplacements(args map[string]interface{}) []wordReplacementXML {
	raw, ok := args["replacements"].(map[string]interface{})
	if !ok || len(raw) == 0 {
		return nil
	}
	out := make([]wordReplacementXML, 0, len(raw))
	for k, v := range raw {
		if strings.TrimSpace(k) == "" {
			continue
		}
		out = append(out, wordReplacementXML{Key: k, Value: fmt.Sprint(v)})
	}
	return out
}

func collectWordRows(raw interface{}) []wordRowXML {
	arr, ok := raw.([]interface{})
	if !ok || len(arr) == 0 {
		return nil
	}
	var rows []wordRowXML
	for _, item := range arr {
		r, ok := item.([]interface{})
		if !ok {
			continue
		}
		cells := make([]string, len(r))
		for i, c := range r {
			cells[i] = fmt.Sprint(c)
		}
		rows = append(rows, wordRowXML{Cells: cells})
	}
	return rows
}

func collectWordBlocks(args map[string]interface{}) []wordBlockXML {
	var out []wordBlockXML
	if md := strings.TrimSpace(Get(args, "markdown")); md != "" {
		out = append(out, parseMarkdownToWordBlocks(md)...)
	}
	if rawBlocks, ok := args["blocks"].([]interface{}); ok {
		for _, item := range rawBlocks {
			m, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			b := wordBlockXML{
				Type: strings.ToLower(strings.TrimSpace(fmt.Sprint(m["type"]))),
				Text: strings.TrimSpace(fmt.Sprint(m["text"])),
				Rows: collectWordRows(m["rows"]),
			}
			if b.Text == "<nil>" {
				b.Text = ""
			}
			if lv, err := strconv.Atoi(fmt.Sprint(m["level"])); err == nil {
				b.Level = lv
			}
			if rawItems, ok := m["items"].([]interface{}); ok {
				for _, it := range rawItems {
					b.Items = append(b.Items, fmt.Sprint(it))
				}
			}
			if b.Type != "" {
				out = append(out, b)
			}
		}
	}
	return out
}

var numberedListRe = regexp.MustCompile(`^\s*\d+\.\s+(.*)$`)
var bulletListRe = regexp.MustCompile(`^\s*[-*+]\s+(.*)$`)
var headingLineRe = regexp.MustCompile(`^(#{1,4})\s+(.*)$`)
var tableSepRe = regexp.MustCompile(`^\s*\|?\s*:?-{3,}`)

// parseMarkdownToWordBlocks 把常见 Markdown 文本拆分为适合 Word 排版的结构化块。
func parseMarkdownToWordBlocks(md string) []wordBlockXML {
	md = strings.ReplaceAll(md, "\r\n", "\n")
	lines := strings.Split(md, "\n")
	var blocks []wordBlockXML
	var para []string

	flushPara := func() {
		if len(para) == 0 {
			return
		}
		blocks = append(blocks, wordBlockXML{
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
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			flushPara()
			fence := trimmed[:3]
			i++
			var codeLines []string
			for i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), fence) {
				codeLines = append(codeLines, lines[i])
				i++
			}
			if i < len(lines) {
				i++
			}
			blocks = append(blocks, wordBlockXML{Type: "code", Text: strings.Join(codeLines, "\n")})
			continue
		}
		if hm := headingLineRe.FindStringSubmatch(trimmed); hm != nil {
			flushPara()
			lv := len(hm[1])
			if lv > 3 {
				lv = 3
			}
			blocks = append(blocks, wordBlockXML{Type: "heading", Level: lv, Text: strings.TrimSpace(hm[2])})
			i++
			continue
		}
		if strings.Contains(line, "|") && i+1 < len(lines) && tableSepRe.MatchString(lines[i+1]) {
			flushPara()
			var rows []wordRowXML
			rows = append(rows, wordRowXML{Cells: splitMDTableRow(line)})
			i += 2
			for i < len(lines) && strings.Contains(lines[i], "|") && strings.TrimSpace(lines[i]) != "" {
				rows = append(rows, wordRowXML{Cells: splitMDTableRow(lines[i])})
				i++
			}
			blocks = append(blocks, wordBlockXML{Type: "table", Rows: rows})
			continue
		}
		if bm := bulletListRe.FindStringSubmatch(line); bm != nil {
			flushPara()
			var items []string
			for i < len(lines) {
				if m := bulletListRe.FindStringSubmatch(lines[i]); m != nil {
					items = append(items, strings.TrimSpace(m[1]))
					i++
					continue
				}
				break
			}
			blocks = append(blocks, wordBlockXML{Type: "bullet", Items: items})
			continue
		}
		if nm := numberedListRe.FindStringSubmatch(line); nm != nil {
			flushPara()
			var items []string
			for i < len(lines) {
				if m := numberedListRe.FindStringSubmatch(lines[i]); m != nil {
					items = append(items, strings.TrimSpace(m[1]))
					i++
					continue
				}
				break
			}
			blocks = append(blocks, wordBlockXML{Type: "numbered", Items: items})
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

const wordPSScript = `param([string]$XmlPath, [string]$OutPath, [string]$PidPath)
$ErrorActionPreference = "Stop"

function Write-Out([string]$Text) {
  [System.IO.File]::WriteAllText($OutPath, $Text, [System.Text.Encoding]::UTF8)
}

$xml = New-Object System.Xml.XmlDocument
$xml.Load($XmlPath)
$job = $xml.word_job
$action = [string]$job.action

$word = $null
$doc = $null

function Release-Com($obj) {
  if ($obj -ne $null) {
    try { [void][System.Runtime.InteropServices.Marshal]::ReleaseComObject($obj) } catch {}
  }
}

function Set-RangeStyle($rng, [int]$styleId, [string]$fallbackFont, [single]$fallbackSize, [bool]$bold) {
  try {
    $rng.Style = $styleId
  } catch {
    if ($fallbackFont -ne "") { $rng.Font.Name = $fallbackFont }
    if ($fallbackSize -gt 0) { $rng.Font.Size = $fallbackSize }
    $rng.Font.Bold = [int]$bold
  }
}

function Append-Blocks($doc, $blocksNode) {
  if ($blocksNode -eq $null) { return }
  foreach ($b in $blocksNode.block) {
    $t = [string]$b.type
    $rng = $doc.Content
    $rng.Collapse(0) # wdCollapseEnd
    switch ($t) {
      "heading" {
        $lv = 1
        try { $lv = [int]$b.level } catch {}
        if ($lv -lt 1) { $lv = 1 }
        if ($lv -gt 3) { $lv = 3 }
        $styleMap = @{ 1 = -2; 2 = -3; 3 = -4 }
        $sizeMap = @{ 1 = 16; 2 = 13.5; 3 = 11.5 }
        $rng.Text = [string]$b.text + [char]13
        Set-RangeStyle $rng $styleMap[$lv] "微软雅黑" $sizeMap[$lv] $true
      }
      "paragraph" {
        $rng.Text = [string]$b.text + [char]13
        try { $rng.Style = -1 } catch {}
      }
      "code" {
        $rng.Text = [string]$b.text + [char]13
        $rng.Font.Name = "Consolas"
        $rng.Font.Size = 9.5
        try { $rng.Shading.BackgroundPatternColor = 15921906 } catch {} # #F2F2F2
      }
      "bullet" {
        if ($b.items -ne $null) {
          foreach ($it in $b.items.item) {
            $ir = $doc.Content; $ir.Collapse(0)
            $ir.Text = [string]$it + [char]13
            try { $ir.ListFormat.ApplyBulletDefault() } catch {}
          }
        }
      }
      "numbered" {
        if ($b.items -ne $null) {
          foreach ($it in $b.items.item) {
            $ir = $doc.Content; $ir.Collapse(0)
            $ir.Text = [string]$it + [char]13
            try { $ir.ListFormat.ApplyNumberDefault() } catch {}
          }
        }
      }
      "table" {
        if ($b.rows -ne $null -and $b.rows.row.Count -gt 0) {
          $rCount = $b.rows.row.Count
          $cCount = $b.rows.row[0].cell.Count
          if ($cCount -gt 0) {
            $tbl = $doc.Tables.Add($rng, $rCount, $cCount)
            try { $tbl.Borders.Enable = 1 } catch {}
            for ($ri = 0; $ri -lt $rCount; $ri++) {
              $rowNode = $b.rows.row[$ri]
              for ($ci = 0; $ci -lt $cCount; $ci++) {
                $val = ""
                if ($ci -lt $rowNode.cell.Count) { $val = [string]$rowNode.cell[$ci] }
                $cellRng = $tbl.Cell($ri + 1, $ci + 1).Range
                $cellRng.Text = $val
                if ($ri -eq 0) {
                  $cellRng.Font.Bold = 1
                  try { $tbl.Rows.Item(1).Shading.BackgroundPatternColor = 15657704 } catch {}
                }
              }
            }
            $after = $doc.Content; $after.Collapse(0); $after.Text = [char]13
          }
        }
      }
    }
  }
}

function Replace-InRange($rng, [string]$findText, [string]$repText) {
  if ($rng -eq $null -or $findText -eq "") { return 0 }
  $hits = 0
  $cur = $rng.Duplicate
  $find = $cur.Find
  $find.ClearFormatting()
  $find.Text = $findText
  $find.Forward = $true
  $find.Wrap = 0 # wdFindStop
  $find.MatchCase = $false
  $find.MatchWholeWord = $false
  while ($find.Execute()) {
    $cur.Text = $repText
    $cur.Collapse(0)
    $hits++
    if ($hits -gt 500) { break }
  }
  return $hits
}

function Create-WordApp() {
  $names = @("WINWORD", "wps")
  $before = @{}
  foreach ($p in (Get-Process -Name $names -ErrorAction SilentlyContinue)) { $before[$p.Id] = $true }
  foreach ($progId in @("Word.Application", "KWPS.Application")) {
    try {
      $app = New-Object -ComObject $progId
      if ($PidPath -ne "") {
        $newPids = @()
        foreach ($p in (Get-Process -Name $names -ErrorAction SilentlyContinue)) {
          if (-not $before.ContainsKey($p.Id)) { $newPids += [string]$p.Id }
        }
        if ($newPids.Count -gt 0) {
          [System.IO.File]::WriteAllText($PidPath, ($newPids -join [Environment]::NewLine), [System.Text.Encoding]::UTF8)
        }
      }
      $app.Visible = $false
      try { $app.DisplayAlerts = 0 } catch {}
      return $app
    } catch {}
  }
  throw "未检测到本机 Microsoft Word 或 WPS 文字 COM 组件"
}

function Save-WordDoc($app, $doc, [string]$outPath, [int]$fmt) {
  $ver = 14.0
  try { $ver = [double]($app.Version -replace '[^0-9.]', '') } catch {}
  if ($ver -lt 14.0) {
    $doc.SaveAs($outPath, $fmt)
  } else {
    try { $doc.SaveAs2($outPath, $fmt) } catch { $doc.SaveAs($outPath, $fmt) }
  }
}

try {
  $word = Create-WordApp

  if ($action -eq "probe") {
    Write-Out ("Word COM 可用，版本: " + $word.Version)
    exit 0
  }

  if ($action -eq "post") {
    $doc = $word.Documents.Open([string]$job.input_path)
    try { $doc.Fields.Update() } catch {}
    try { foreach ($toc in $doc.TablesOfContents) { $toc.Update() } } catch {}
    $doc.Save()
    $notes = @("已刷新文档域与目录")
    if ([string]$job.pdf_path -ne "") {
      $doc.ExportAsFixedFormat([string]$job.pdf_path, 17)
      $notes += ("已同时导出 PDF: " + [string]$job.pdf_path)
    }
    Write-Out ($notes -join [Environment]::NewLine)
    exit 0
  }

  if ($action -eq "read") {
    $doc = $word.Documents.Open([string]$job.input_path, $false, $true)
    $sb = New-Object System.Text.StringBuilder
    foreach ($p in $doc.Paragraphs) {
      $t = $p.Range.Text.Trim([char]13, [char]10, [char]7)
      if ($t -ne "") { [void]$sb.AppendLine($t) }
    }
    if ($doc.Tables.Count -gt 0) {
      [void]$sb.AppendLine("")
      $ti = 0
      foreach ($tbl in $doc.Tables) {
        $ti++
        [void]$sb.AppendLine("### 表格 " + $ti)
        for ($r = 1; $r -le $tbl.Rows.Count; $r++) {
          $cells = @()
          for ($c = 1; $c -le $tbl.Columns.Count; $c++) {
            try {
              $txt = $tbl.Cell($r, $c).Range.Text.Trim([char]13, [char]10, [char]7).Replace("|", "\|")
              $cells += $txt
            } catch { $cells += "" }
          }
          [void]$sb.AppendLine("| " + ($cells -join " | ") + " |")
          if ($r -eq 1) {
            $sep = @(); for ($c = 1; $c -le $cells.Count; $c++) { $sep += "---" }
            [void]$sb.AppendLine("| " + ($sep -join " | ") + " |")
          }
        }
        [void]$sb.AppendLine("")
      }
    }
    Write-Out $sb.ToString().Trim()
    exit 0
  }

  if ($action -eq "to_pdf") {
    $doc = $word.Documents.Open([string]$job.input_path, $false, $true)
    $doc.ExportAsFixedFormat([string]$job.output_path, 17) # wdExportFormatPDF
    Write-Out ("已导出 PDF: " + [string]$job.output_path)
    exit 0
  }

  if ($action -eq "create") {
    $doc = $word.Documents.Add()
    try {
      $doc.Styles.Item(-1).Font.Name = "微软雅黑"
      $doc.Styles.Item(-1).Font.Size = 10.5
    } catch {}
    if ([string]$job.title -ne "") {
      $r = $doc.Content; $r.Collapse(0)
      $r.Text = [string]$job.title + [char]13
      Set-RangeStyle $r -63 "微软雅黑" 20 $true
    }
    if ([string]$job.subtitle -ne "") {
      $r = $doc.Content; $r.Collapse(0)
      $r.Text = [string]$job.subtitle + [char]13
      Set-RangeStyle $r -75 "微软雅黑" 12 $false
    }
    Append-Blocks $doc $job.blocks
    $fmt = 16
    try { $fmt = [int]$job.save_format } catch {}
    Save-WordDoc $word $doc ([string]$job.output_path) $fmt
    $msg = "已生成 Word 文档: " + [string]$job.output_path
    if ([string]$job.pdf_path -ne "") {
      $doc.ExportAsFixedFormat([string]$job.pdf_path, 17)
      $msg += [Environment]::NewLine + "已同时导出 PDF: " + [string]$job.pdf_path
    }
    Write-Out $msg
    exit 0
  }

  if ($action -eq "template") {
    $doc = $word.Documents.Open([string]$job.template_path, $false, $true)
    $repCount = 0
    if ($job.replacements -ne $null) {
      foreach ($it in $job.replacements.item) {
        $k = [string]$it.key
        $v = [string]$it.value
        foreach ($story in $doc.StoryRanges) {
          $curStory = $story
          while ($curStory -ne $null) {
            $repCount += (Replace-InRange $curStory $k $v)
            $curStory = $curStory.NextStoryRange
          }
        }
        foreach ($sec in $doc.Sections) {
          foreach ($hf in $sec.Headers) { $repCount += (Replace-InRange $hf.Range $k $v) }
          foreach ($hf in $sec.Footers) { $repCount += (Replace-InRange $hf.Range $k $v) }
        }
      }
    }
    $appended = 0
    if ($job.append_rows -ne $null -and $job.append_rows.row.Count -gt 0 -and $doc.Tables.Count -gt 0) {
      $tIdx = 1
      try { if ([int]$job.table_index -gt 0) { $tIdx = [int]$job.table_index } } catch {}
      if ($tIdx -le $doc.Tables.Count) {
        $tbl = $doc.Tables.Item($tIdx)
        foreach ($rowNode in $job.append_rows.row) {
          $newRow = $tbl.Rows.Add()
          for ($ci = 0; $ci -lt $tbl.Columns.Count -and $ci -lt $rowNode.cell.Count; $ci++) {
            $newRow.Cells.Item($ci + 1).Range.Text = [string]$rowNode.cell[$ci]
          }
          $appended++
        }
      }
    }
    Append-Blocks $doc $job.blocks
    $fmt = 16
    try { $fmt = [int]$job.save_format } catch {}
    Save-WordDoc $word $doc ([string]$job.output_path) $fmt
    $msg = "已基于模板生成 Word 文档: " + [string]$job.output_path + "（替换 " + $repCount + " 处，追加表格行 " + $appended + " 行）"
    if ([string]$job.pdf_path -ne "") {
      $doc.ExportAsFixedFormat([string]$job.pdf_path, 17)
      $msg += [Environment]::NewLine + "已同时导出 PDF: " + [string]$job.pdf_path
    }
    Write-Out $msg
    exit 0
  }

  throw ("未知 action: " + $action)
} catch {
  Write-Out ("ERROR: " + $_.Exception.Message)
  exit 1
} finally {
  if ($doc -ne $null) {
    try { $doc.Close($false) } catch {}
    Release-Com $doc
  }
  if ($word -ne $null) {
    try { $word.Quit($false) } catch {}
    Release-Com $word
  }
  [GC]::Collect()
  [GC]::WaitForPendingFinalizers()
}
`
