package tools

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"win7harness/internal/coreutil"
	"win7harness/internal/office/common"
	"win7harness/internal/office/xlsx"
)

func init() {
	register(Tool{
		Name: "excel_sheet",
		Desc: "读写与生成高标准 Excel 工作簿（.xlsx），支持多表、公式缓存、商务样式、条件格式、原生图表、模板填充与导 PDF。",
		Schema: `{
  "type":"object",
  "properties":{
    "action":{"type":"string","enum":["probe","read","create","template","to_pdf"],"description":"操作类型：probe 检测本机 Excel/WPS，read 读取工作表，create 生成高标准多表工作簿，template 基于模板填充，to_pdf 导出 PDF"},
    "path":{"type":"string","description":"文件路径（read/to_pdf 时为源工作簿；create 时可作 output_path 的别名）"},
    "template_path":{"type":"string","description":"template 动作的模板 .xlsx 路径"},
    "output_path":{"type":"string","description":"输出 .xlsx 或 .pdf 路径"},
    "theme":{"type":"string","enum":["corporate_blue","finance_green","slate_minimal"],"description":"商务配色主题，默认 corporate_blue"},
    "sheet_name":{"type":"string","description":"单表模式工作表名，默认 Sheet1"},
    "title":{"type":"string","description":"单表模式顶部标题横幅（可选）"},
    "subtitle":{"type":"string","description":"单表模式副标题说明（可选）"},
    "headers":{"type":"array","items":{"type":"string"},"description":"单表模式表头"},
    "column_formats":{"type":"array","items":{"type":"string"},"description":"各列格式：text/integer/decimal/currency_cny/currency_usd/percent/date"},
    "column_widths":{"type":"array","items":{"type":"number"},"description":"可选自定义列宽数组"},
    "rows":{"type":"array","items":{"type":"array"},"description":"单表模式数据行（支持数字、布尔、=公式、字符串或 {value,formula,format,style,bold,align} 对象）"},
    "summary_row":{"type":"array","description":"单表模式底部合计行（支持 =SUM(...) 等公式）"},
    "merges":{"type":"array","items":{"type":"string"},"description":"合并单元格列表，如 [\"A1:E1\"]"},
    "freeze_pane":{"type":"string","description":"冻结窗格位置，如 A3 或 auto"},
    "auto_filter":{"type":"boolean","description":"是否开启表头筛选"},
    "conditional_formats":{"type":"array","description":"条件格式数组：{range,type(gt/lt/between/data_bar/color_scale),values,style(good/warn/bad),color}","items":{"type":"object"}},
    "charts":{"type":"array","description":"原生图表数组：{type(col/bar/line/pie/doughnut/area),title,anchor_cell,categories_range,series:[{name,values,categories}],show_data_labels}","items":{"type":"object"}},
    "sheets":{"type":"array","description":"多工作表数组，每项包含 name,title,subtitle,headers,column_formats,rows,summary_row,merges,freeze_pane,auto_filter,conditional_formats,charts","items":{"type":"object"}},
    "cell_values":{"type":"object","description":"template 动作按坐标写值，如 {\"B2\":\"2026-Q4\",\"汇总!C5\":\"=SUM(明细!C2:C20)\"}"},
    "replacements":{"type":"object","description":"template 动作占位符替换映射，如 {\"{{dept}}\":\"研发部\"}"},
    "start_row":{"type":"integer","description":"template 动作追加行的起始行号（从 1 开始）"},
    "append_rows":{"type":"array","items":{"type":"array"},"description":"template 动作追加的明细行"},
    "recalc_with_com":{"type":"boolean","description":"保存后是否尝试用本机 Excel/WPS 轻量打开重算公式缓存值（默认 false）"},
    "export_pdf":{"type":"boolean","description":"create/template 保存后是否同时导出同名 .pdf（需本机 Excel/WPS）"}
  },
  "required":["action"]
}`,
		Run: runExcelSheet,
	})
}

type excelJobXML struct {
	XMLName    xml.Name `xml:"excel_job"`
	Action     string   `xml:"action"`
	InputPath  string   `xml:"input_path,omitempty"`
	OutputPath string   `xml:"output_path,omitempty"`
	PDFPath    string   `xml:"pdf_path,omitempty"`
	Recalc     int      `xml:"recalc,omitempty"`
}

func runExcelSheet(ctx *Context, args map[string]interface{}) (Result, error) {
	action := strings.ToLower(strings.TrimSpace(Get(args, "action")))
	switch action {
	case "probe":
		return Result{
			Output:  common.ProbeSuite(false).FormatReport(),
			Display: true,
			Title:   "Excel 本机环境检测",
		}, nil

	case "read":
		p, err := prepareOfficeReadPath(ctx, firstNonBlank(Get(args, "path"), Get(args, "output_path")), "读取 Excel 工作簿")
		if err != nil {
			return Result{}, err
		}
		table, sheets, err := coreutil.LoadTableSheet(p, Get(args, "sheet_name"))
		if err != nil {
			return Result{}, err
		}
		var b strings.Builder
		b.WriteString("工作表：" + strings.Join(sheets, " / ") + "\n")
		if table != nil {
			if len(table.Columns) > 0 {
				b.WriteString(strings.Join(table.Columns, "\t") + "\n")
			}
			for _, row := range table.Rows {
				b.WriteString(strings.Join(row, "\t") + "\n")
			}
			if table.Truncated {
				b.WriteString("\n[提示] 行数过多，已截断显示；请用 datatable 工具分页读取。")
			}
		}
		return Result{Output: b.String(), Display: true, Title: "读取 Excel：" + filepath.Base(p)}, nil

	case "create":
		rawOut := firstNonBlank(Get(args, "output_path"), Get(args, "path"))
		outPath, err := prepareOfficeWritePath(ctx, rawOut, ".xlsx", "生成 Excel 工作簿")
		if err != nil {
			return Result{}, err
		}
		spec, err := parseWorkbookSpec(args)
		if err != nil {
			return Result{}, err
		}
		res, err := xlsx.WriteWorkbook(outPath, spec)
		if err != nil {
			return Result{}, err
		}
		return finalizeExcelResult(ctx, args, res, "已生成 Excel 工作簿")

	case "template":
		rawTpl := firstNonBlank(Get(args, "template_path"), Get(args, "path"))
		tplPath, err := prepareOfficeReadPath(ctx, rawTpl, "读取 Excel 模板")
		if err != nil {
			return Result{}, err
		}
		rawOut := Get(args, "output_path")
		if strings.TrimSpace(rawOut) == "" {
			return Result{}, fmt.Errorf("template 动作必须指定 output_path（避免直接覆盖模板）")
		}
		outPath, err := prepareOfficeWritePath(ctx, rawOut, ".xlsx", "基于模板生成 Excel 工作簿")
		if err != nil {
			return Result{}, err
		}
		var tspec xlsx.TemplateSpec
		tspec.SheetName = strings.TrimSpace(Get(args, "sheet_name"))
		tspec.StartRow = GetInt(args, "start_row", 0)
		if m, ok := args["cell_values"].(map[string]interface{}); ok {
			tspec.CellValues = m
		}
		if m, ok := args["replacements"].(map[string]interface{}); ok {
			tspec.Replacements = map[string]string{}
			for k, v := range m {
				tspec.Replacements[k] = fmt.Sprint(v)
			}
		}
		if arr, ok := args["append_rows"].([]interface{}); ok {
			tspec.AppendRows = toInterfaceRows(arr)
		}
		res, err := xlsx.FillTemplate(tplPath, outPath, tspec)
		if err != nil {
			return Result{}, err
		}
		return finalizeExcelResult(ctx, args, res, "已基于模板生成 Excel 工作簿")

	case "to_pdf":
		srcPath, err := prepareOfficeReadPath(ctx, Get(args, "path"), "读取 Excel 工作簿以导出 PDF")
		if err != nil {
			return Result{}, err
		}
		rawOut := strings.TrimSpace(Get(args, "output_path"))
		if rawOut == "" {
			rawOut = strings.TrimSuffix(srcPath, filepath.Ext(srcPath)) + ".pdf"
		}
		outPath, err := prepareOfficeWritePath(ctx, rawOut, ".pdf", "导出 Excel PDF")
		if err != nil {
			return Result{}, err
		}
		out, err := runOfficeScript(ctx, excelPSScript, excelJobXML{
			Action:     "to_pdf",
			InputPath:  srcPath,
			OutputPath: outPath,
		}, 90*time.Second)
		if err != nil {
			return Result{}, err
		}
		return Result{Output: out, Display: true, Title: "已导出 Excel PDF：" + filepath.Base(outPath)}, nil

	default:
		return Result{}, fmt.Errorf("不支持的 excel_sheet action=%q（支持 probe/read/create/template/to_pdf）", action)
	}
}

func finalizeExcelResult(ctx *Context, args map[string]interface{}, res *xlsx.BuildResult, prefix string) (Result, error) {
	var msg strings.Builder
	fmt.Fprintf(&msg, "%s：%s\n工作表数：%d，数据行数：%d", prefix, res.OutputPath, res.Sheets, res.TotalRows)
	if res.Streamed {
		msg.WriteString("（已启用 32 位低内存流式写入）")
	}
	if ls := res.Lint.Summary(); ls != "" {
		msg.WriteString("\n\n" + ls)
	}

	recalc := GetBool(args, "recalc_with_com", false)
	exportPDF := GetBool(args, "export_pdf", false)
	if recalc || exportPDF {
		pdfPath := ""
		if exportPDF {
			pdfPath = strings.TrimSuffix(res.OutputPath, filepath.Ext(res.OutputPath)) + ".pdf"
		}
		job := excelJobXML{
			Action:     "post",
			InputPath:  res.OutputPath,
			OutputPath: res.OutputPath,
			PDFPath:    pdfPath,
			Recalc:     boolToInt(recalc),
		}
		if out, err := runOfficeScript(ctx, excelPSScript, job, 90*time.Second); err != nil {
			msg.WriteString("\n\n[提示] .xlsx 已成功生成，但本机 Excel/WPS 后处理未执行：" + err.Error())
		} else if strings.TrimSpace(out) != "" {
			msg.WriteString("\n" + strings.TrimSpace(out))
		}
	}

	return Result{
		Output:  msg.String(),
		Display: true,
		Title:   "已生成 Excel：" + filepath.Base(res.OutputPath),
	}, nil
}

func parseWorkbookSpec(args map[string]interface{}) (xlsx.WorkbookSpec, error) {
	var spec xlsx.WorkbookSpec
	spec.Theme = strings.TrimSpace(Get(args, "theme"))

	if rawSheets, ok := args["sheets"].([]interface{}); ok && len(rawSheets) > 0 {
		rawBytes, err := json.Marshal(rawSheets)
		if err != nil {
			return spec, fmt.Errorf("解析 sheets 参数失败: %v", err)
		}
		if err := json.Unmarshal(rawBytes, &spec.Sheets); err != nil {
			return spec, fmt.Errorf("sheets 结构不合法: %v", err)
		}
		return spec, nil
	}

	// Single-sheet mode (backward compatible + enhanced fields)
	rawBytes, err := json.Marshal(args)
	if err != nil {
		return spec, err
	}
	var single xlsx.SheetSpec
	if err := json.Unmarshal(rawBytes, &single); err != nil {
		return spec, fmt.Errorf("工作表参数解析失败: %v", err)
	}
	if strings.TrimSpace(single.Name) == "" {
		single.Name = strings.TrimSpace(Get(args, "sheet_name"))
	}
	if strings.TrimSpace(single.Name) == "" {
		single.Name = "Sheet1"
	}
	if len(single.Rows) == 0 && len(single.Headers) == 0 {
		return spec, fmt.Errorf("create 动作需要提供 sheets、rows 或 headers")
	}
	spec.Sheets = []xlsx.SheetSpec{single}
	return spec, nil
}

func toInterfaceRows(arr []interface{}) [][]interface{} {
	out := make([][]interface{}, 0, len(arr))
	for _, item := range arr {
		if r, ok := item.([]interface{}); ok {
			out = append(out, r)
		}
	}
	return out
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

const excelPSScript = `param([string]$XmlPath, [string]$OutPath, [string]$PidPath)
$ErrorActionPreference = "Stop"

function Write-Out([string]$Text) {
  [System.IO.File]::WriteAllText($OutPath, $Text, [System.Text.Encoding]::UTF8)
}

$xml = New-Object System.Xml.XmlDocument
$xml.Load($XmlPath)
$job = $xml.excel_job
$action = [string]$job.action

$excel = $null
$wb = $null

function Release-Com($obj) {
  if ($obj -ne $null) {
    try { [void][System.Runtime.InteropServices.Marshal]::ReleaseComObject($obj) } catch {}
  }
}

function Create-ExcelApp() {
  $names = @("EXCEL", "et")
  $before = @{}
  foreach ($p in (Get-Process -Name $names -ErrorAction SilentlyContinue)) { $before[$p.Id] = $true }
  foreach ($progId in @("Excel.Application", "KET.Application")) {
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
      try { $app.Visible = $false } catch {}
      try { $app.DisplayAlerts = $false } catch {}
      return $app
    } catch {}
  }
  throw "未检测到本机 Microsoft Excel 或 WPS 表格 COM 组件"
}

try {
  $excel = Create-ExcelApp
  $wb = $excel.Workbooks.Open([string]$job.input_path)

  if ($action -eq "to_pdf") {
    $wb.ExportAsFixedFormat(0, [string]$job.output_path)
    Write-Out ("已导出 Excel PDF: " + [string]$job.output_path)
    exit 0
  }

  if ($action -eq "post") {
    $notes = @()
    if ([string]$job.recalc -eq "1") {
      try { $excel.CalculateFull() } catch {}
      $wb.Save()
      $notes += "已通过本机 Excel/WPS 重算并缓存公式结果"
    }
    if ([string]$job.pdf_path -ne "") {
      $wb.ExportAsFixedFormat(0, [string]$job.pdf_path)
      $notes += ("已同时导出 PDF: " + [string]$job.pdf_path)
    }
    Write-Out ($notes -join [Environment]::NewLine)
    exit 0
  }

  throw ("未知 action: " + $action)
} catch {
  Write-Out ("ERROR: " + $_.Exception.Message)
  exit 1
} finally {
  if ($wb -ne $null) {
    try { $wb.Close($false) } catch {}
    Release-Com $wb
  }
  if ($excel -ne $null) {
    try { $excel.Quit() } catch {}
    Release-Com $excel
  }
  [GC]::Collect()
  [GC]::WaitForPendingFinalizers()
}
`
