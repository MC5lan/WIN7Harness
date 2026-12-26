package tools

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"win7harness/internal/coreutil"
	"win7harness/internal/office/common"
	"win7harness/internal/office/pptx"
)

func init() {
	register(Tool{
		Name: "ppt_deck",
		Desc: "读写与生成高标准 16:9 PowerPoint 演示文稿（.pptx），支持 5 套主题、11 种版式、原生图表/表格、质检与导 PDF/PNG。",
		Schema: `{
  "type":"object",
  "properties":{
    "action":{"type":"string","enum":["probe","read","create","template","export"],"description":"probe 检测本机 PowerPoint/WPS，read 提取文字，create 生成高标准演示文稿，template 基于模板替换占位符，export 导出 PDF 或逐页 PNG 预览"},
    "path":{"type":"string","description":"文件路径（read/export 时为源 .pptx；create 时可作 output_path 的别名）"},
    "template_path":{"type":"string","description":"template 动作的模板 .pptx 路径"},
    "output_path":{"type":"string","description":"输出 .pptx 或 .pdf 路径"},
    "theme":{"type":"string","enum":["executive_navy","consulting_slate","tech_dark","editorial_warm","gov_formal"],"description":"视觉主题，默认 executive_navy"},
    "title":{"type":"string","description":"演示文稿标题"},
    "subtitle":{"type":"string","description":"副标题"},
    "author":{"type":"string","description":"汇报人/作者"},
    "date":{"type":"string","description":"日期"},
    "footer":{"type":"string","description":"页脚版权/标题"},
    "slide_numbers":{"type":"boolean","description":"是否显示页码（默认 true）"},
    "slides":{"type":"array","description":"幻灯片数组：{layout(cover/section/bullets/two_column/kpi_cards/table/chart/timeline/matrix/image_text/closing),title,subtitle,section_num,bullets,left,right,cards,table,chart,steps,cells,image_path,image_caption,notes}","items":{"type":"object"}},
    "replacements":{"type":"object","description":"template 动作占位符映射，如 {\"{{title}}\":\"Q4 汇报\"}"},
    "export_pdf":{"type":"boolean","description":"create/template 保存后是否同时导出同名 .pdf（需本机 PowerPoint/WPS）"},
    "export_preview":{"type":"boolean","description":"create/template 保存后是否导出逐页 PNG 缩略图到 <文件名>_slides/ 目录供 read_image 视觉复核"}
  },
  "required":["action"]
}`,
		Run: runPPTDeck,
	})
}

type pptJobXML struct {
	XMLName    xml.Name `xml:"ppt_job"`
	Action     string   `xml:"action"`
	InputPath  string   `xml:"input_path,omitempty"`
	PDFPath    string   `xml:"pdf_path,omitempty"`
	PreviewDir string   `xml:"preview_dir,omitempty"`
}

func runPPTDeck(ctx *Context, args map[string]interface{}) (Result, error) {
	action := strings.ToLower(strings.TrimSpace(Get(args, "action")))
	switch action {
	case "probe":
		return Result{Output: common.ProbeSuite(false).FormatReport(), Display: true, Title: "PowerPoint 本机环境检测"}, nil

	case "read":
		p, err := prepareOfficeReadPath(ctx, firstNonBlank(Get(args, "path"), Get(args, "output_path")), "读取 PowerPoint 演示文稿")
		if err != nil {
			return Result{}, err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return Result{}, err
		}
		txt, err := coreutil.ExtractPPTXText(raw)
		if err != nil {
			return Result{}, err
		}
		return Result{Output: txt, Display: true, Title: "读取 PowerPoint：" + filepath.Base(p)}, nil

	case "create":
		rawOut := firstNonBlank(Get(args, "output_path"), Get(args, "path"))
		outPath, err := prepareOfficeWritePath(ctx, rawOut, ".pptx", "生成 PowerPoint 演示文稿")
		if err != nil {
			return Result{}, err
		}
		var deck pptx.DeckSpec
		if raw, err := json.Marshal(args); err == nil {
			_ = json.Unmarshal(raw, &deck)
		}
		if len(deck.Slides) == 0 {
			title := strings.TrimSpace(Get(args, "title"))
			if title == "" {
				return Result{}, fmt.Errorf("create 动作需要提供 slides 或 title")
			}
			deck.Slides = []pptx.SlideSpec{{Layout: "cover", Title: title, Subtitle: deck.Subtitle}}
		}
		for i := range deck.Slides {
			if strings.TrimSpace(deck.Slides[i].ImagePath) != "" {
				p, err := prepareOfficeReadPath(ctx, deck.Slides[i].ImagePath, "嵌入图片到 PowerPoint")
				if err != nil {
					return Result{}, err
				}
				deck.Slides[i].ImagePath = p
			}
		}
		res, err := pptx.WriteDeck(outPath, deck)
		if err != nil {
			return Result{}, err
		}

		var msg strings.Builder
		fmt.Fprintf(&msg, "已生成 PowerPoint：%s\n共 %d 页（原生图表 %d 个，插图 %d 张）", res.OutputPath, res.Slides, res.Charts, res.Images)
		if ls := res.Lint.Summary(); ls != "" {
			msg.WriteString("\n\n" + ls)
		}
		handlePPTPostExport(ctx, args, outPath, &msg)
		return Result{Output: msg.String(), Display: true, Title: "已生成 PowerPoint：" + filepath.Base(outPath)}, nil

	case "template":
		rawTpl := firstNonBlank(Get(args, "template_path"), Get(args, "path"))
		tplPath, err := prepareOfficeReadPath(ctx, rawTpl, "读取 PowerPoint 模板")
		if err != nil {
			return Result{}, err
		}
		rawOut := Get(args, "output_path")
		if strings.TrimSpace(rawOut) == "" {
			return Result{}, fmt.Errorf("template 动作必须指定 output_path")
		}
		outPath, err := prepareOfficeWritePath(ctx, rawOut, ".pptx", "基于模板生成 PowerPoint")
		if err != nil {
			return Result{}, err
		}
		reps := map[string]string{}
		if m, ok := args["replacements"].(map[string]interface{}); ok {
			for k, v := range m {
				if strings.TrimSpace(k) != "" {
					reps[k] = fmt.Sprint(v)
				}
			}
		}
		res, err := pptx.FillTemplate(tplPath, outPath, reps)
		if err != nil {
			return Result{}, err
		}
		var msg strings.Builder
		fmt.Fprintf(&msg, "已基于模板生成 PowerPoint：%s（替换 %d 处）", res.OutputPath, res.Replacements)
		if ls := res.Lint.Summary(); ls != "" {
			msg.WriteString("\n\n" + ls)
		}
		handlePPTPostExport(ctx, args, outPath, &msg)
		return Result{Output: msg.String(), Display: true, Title: "已套模板生成 PPT：" + filepath.Base(outPath)}, nil

	case "export":
		srcPath, err := prepareOfficeReadPath(ctx, Get(args, "path"), "读取 PowerPoint 以导出")
		if err != nil {
			return Result{}, err
		}
		pdfPath := ""
		previewDir := ""
		if rawOut := strings.TrimSpace(Get(args, "output_path")); rawOut != "" {
			p, err := prepareOfficeWritePath(ctx, rawOut, ".pdf", "导出 PowerPoint PDF")
			if err != nil {
				return Result{}, err
			}
			pdfPath = p
		}
		if GetBool(args, "export_preview", false) || pdfPath == "" {
			previewDir = strings.TrimSuffix(srcPath, filepath.Ext(srcPath)) + "_slides"
			_ = os.MkdirAll(previewDir, 0o755)
		}
		out, err := runOfficeScript(ctx, pptPSScript, pptJobXML{
			Action:     "export",
			InputPath:  srcPath,
			PDFPath:    pdfPath,
			PreviewDir: previewDir,
		}, 120*time.Second)
		if err != nil {
			return Result{}, err
		}
		return Result{Output: out, Display: true, Title: "已导出 PowerPoint：" + filepath.Base(srcPath)}, nil

	default:
		return Result{}, fmt.Errorf("不支持的 ppt_deck action=%q（支持 probe/read/create/template/export）", action)
	}
}

func handlePPTPostExport(ctx *Context, args map[string]interface{}, outPath string, msg *strings.Builder) {
	exportPDF := GetBool(args, "export_pdf", false)
	exportPreview := GetBool(args, "export_preview", false)
	if !exportPDF && !exportPreview {
		return
	}
	pdfPath := ""
	if exportPDF {
		pdfPath = strings.TrimSuffix(outPath, filepath.Ext(outPath)) + ".pdf"
	}
	previewDir := ""
	if exportPreview {
		previewDir = strings.TrimSuffix(outPath, filepath.Ext(outPath)) + "_slides"
		_ = os.MkdirAll(previewDir, 0o755)
	}
	out, err := runOfficeScript(ctx, pptPSScript, pptJobXML{
		Action:     "export",
		InputPath:  outPath,
		PDFPath:    pdfPath,
		PreviewDir: previewDir,
	}, 120*time.Second)
	if err != nil {
		msg.WriteString("\n\n[提示] .pptx 已成功生成，但本机 PowerPoint/WPS 导出未执行：" + err.Error())
		return
	}
	if strings.TrimSpace(out) != "" {
		msg.WriteString("\n" + strings.TrimSpace(out))
	}
}

const pptPSScript = `param([string]$XmlPath, [string]$OutPath, [string]$PidPath)
$ErrorActionPreference = "Stop"

function Write-Out([string]$Text) {
  [System.IO.File]::WriteAllText($OutPath, $Text, [System.Text.Encoding]::UTF8)
}

$xml = New-Object System.Xml.XmlDocument
$xml.Load($XmlPath)
$job = $xml.ppt_job

$app = $null
$pres = $null
$script:startedOwnApp = $false

function Release-Com($obj) {
  if ($obj -ne $null) {
    try { [void][System.Runtime.InteropServices.Marshal]::ReleaseComObject($obj) } catch {}
  }
}

function Create-PPTApp() {
  $names = @("POWERPNT", "wpp")
  $before = @{}
  foreach ($p in (Get-Process -Name $names -ErrorAction SilentlyContinue)) { $before[$p.Id] = $true }
  $script:startedOwnApp = ($before.Count -eq 0)
  foreach ($progId in @("PowerPoint.Application", "KWPP.Application")) {
    try {
      $p = New-Object -ComObject $progId
      if ($PidPath -ne "") {
        $newPids = @()
        foreach ($proc in (Get-Process -Name $names -ErrorAction SilentlyContinue)) {
          if (-not $before.ContainsKey($proc.Id)) { $newPids += [string]$proc.Id }
        }
        if ($newPids.Count -gt 0) {
          [System.IO.File]::WriteAllText($PidPath, ($newPids -join [Environment]::NewLine), [System.Text.Encoding]::UTF8)
        }
      }
      try { $p.DisplayAlerts = 1 } catch {}
      return $p
    } catch {}
  }
  throw "未检测到本机 Microsoft PowerPoint 或 WPS 演示 COM 组件"
}

try {
  $app = Create-PPTApp
  # WithWindow=$false (msoFalse = 0)
  $pres = $app.Presentations.Open([string]$job.input_path, $true, $false, $false)
  $notes = @()

  if ([string]$job.pdf_path -ne "") {
    # ppSaveAsPDF = 32
    $pres.SaveAs([string]$job.pdf_path, 32)
    $notes += ("已导出 PDF: " + [string]$job.pdf_path)
  }
  if ([string]$job.preview_dir -ne "") {
    $dir = [string]$job.preview_dir
    if (-not (Test-Path $dir)) { New-Item -ItemType Directory -Force -Path $dir | Out-Null }
    $idx = 0
    foreach ($sl in $pres.Slides) {
      $idx++
      $png = Join-Path $dir ("slide_" + $idx.ToString("00") + ".png")
      $sl.Export($png, "PNG", 1280, 720)
    }
    $notes += ("已导出 " + $idx + " 张预览图到: " + $dir)
  }
  Write-Out ($notes -join [Environment]::NewLine)
  exit 0
} catch {
  Write-Out ("ERROR: " + $_.Exception.Message)
  exit 1
} finally {
  if ($pres -ne $null) {
    try { $pres.Close() } catch {}
    Release-Com $pres
  }
  if ($app -ne $null) {
    if ($script:startedOwnApp) {
      try { $app.Quit() } catch {}
    }
    Release-Com $app
  }
  [GC]::Collect()
  [GC]::WaitForPendingFinalizers()
}
`
