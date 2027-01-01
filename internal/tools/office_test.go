package tools

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeTestZip(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestParseMarkdownToWordBlocks(t *testing.T) {
	md := "# 周报总结\n\n本周完成两项核心任务。\n\n## 进度表\n\n| 模块 | 状态 |\n| --- | --- |\n| OA 抓取 | 完成 |\n\n- 项一\n- 项二\n\n1. 第一步\n2. 第二步\n\n```go\nfmt.Println(\"ok\")\n```"
	blocks := parseMarkdownToWordBlocks(md)
	if len(blocks) < 6 {
		t.Fatalf("expected >= 6 blocks, got %d: %+v", len(blocks), blocks)
	}
	if blocks[0].Type != "heading" || blocks[0].Level != 1 || blocks[0].Text != "周报总结" {
		t.Fatalf("unexpected first block: %+v", blocks[0])
	}
	if blocks[1].Type != "paragraph" || !strings.Contains(blocks[1].Text, "本周完成") {
		t.Fatalf("unexpected paragraph block: %+v", blocks[1])
	}
	if blocks[3].Type != "table" || len(blocks[3].Rows) != 2 {
		t.Fatalf("unexpected table block: %+v", blocks[3])
	}
	if blocks[4].Type != "bullet" || len(blocks[4].Items) != 2 {
		t.Fatalf("unexpected bullet block: %+v", blocks[4])
	}
	if blocks[5].Type != "numbered" || len(blocks[5].Items) != 2 {
		t.Fatalf("unexpected numbered block: %+v", blocks[5])
	}
	if blocks[6].Type != "code" || !strings.Contains(blocks[6].Text, "Println") {
		t.Fatalf("unexpected code block: %+v", blocks[6])
	}
}

func TestLayoutVisioDiagram(t *testing.T) {
	spec := visioDiagramSpec{
		DiagramType: "flowchart",
		Direction:   "TB",
		PageName:    "主流程",
		Nodes: []visioNodeSpec{
			{ID: "start", Label: "开始", Shape: "start", Group: "g1"},
			{ID: "check", Label: "是否通过", Shape: "decision", Group: "g1"},
			{ID: "done", Label: "结束", Shape: "end"},
		},
		Edges: []visioEdgeSpec{
			{From: "start", To: "check", Label: "提交"},
			{From: "check", To: "done", Label: "是"},
			{From: "check", To: "start", Label: "驳回", Dashed: true}, // intentional cycle
		},
		Groups: []visioGroupSpec{
			{ID: "g1", Label: "审批阶段"},
		},
	}
	job := layoutVisioDiagram(spec)
	if len(job.Nodes) != 3 || len(job.Edges) != 3 || len(job.Groups) != 1 {
		t.Fatalf("unexpected layout counts: nodes=%d edges=%d groups=%d", len(job.Nodes), len(job.Edges), len(job.Groups))
	}
	if job.PageWidth < 11.69 || job.PageHeight < 8.27 {
		t.Fatalf("page too small: %vx%v", job.PageWidth, job.PageHeight)
	}
	// In TB layout with Visio bottom-left origin, start (layer 0) has higher PinY than check (layer 1).
	if job.Nodes[0].PinY <= job.Nodes[1].PinY {
		t.Fatalf("expected layer 0 higher than layer 1: y0=%v y1=%v", job.Nodes[0].PinY, job.Nodes[1].PinY)
	}
	g := job.Groups[0]
	if g.X2 <= g.X1 || g.Y2 <= g.Y1 {
		t.Fatalf("invalid group bounds: %+v", g)
	}

	// LR direction check
	spec.Direction = "LR"
	lr := layoutVisioDiagram(spec)
	if lr.Nodes[0].PinX >= lr.Nodes[1].PinX {
		t.Fatalf("expected LR layer 0 left of layer 1: x0=%v x1=%v", lr.Nodes[0].PinX, lr.Nodes[1].PinX)
	}
}

func TestReadFileAndOfficeFastPaths(t *testing.T) {
	dir := t.TempDir()
	docxPath := filepath.Join(dir, "weekly.docx")
	vsdxPath := filepath.Join(dir, "flow.vsdx")

	docxBytes := makeTestZip(t, map[string]string{
		"word/document.xml": `<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Word 测试正文</w:t></w:r></w:p></w:body></w:document>`,
	})
	vsdxBytes := makeTestZip(t, map[string]string{
		"visio/pages/pages.xml": `<Pages><Page ID="0" Name="架构页"/></Pages>`,
		"visio/pages/page1.xml": `<PageContents><Shapes><Shape ID="1" Name="A"><Text>网关</Text></Shape><Shape ID="2" Name="B"><Text>服务</Text></Shape><Shape ID="3" Name="Dynamic connector"><Text>调用</Text></Shape></Shapes><Connects><Connect FromSheet="3" FromCell="BeginX" ToSheet="1"/><Connect FromSheet="3" FromCell="EndX" ToSheet="2"/></Connects></PageContents>`,
	})
	if err := os.WriteFile(docxPath, docxBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(vsdxPath, vsdxBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	pdfPath := filepath.Join(dir, "memo.pdf")
	pdfContent := "BT /F1 12 Tf 72 720 Td (PDF text body) Tj ET"
	pdf := fmt.Sprintf("%%PDF-1.4\n"+
		"1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n"+
		"2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n"+
		"3 0 obj\n<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>\nendobj\n"+
		"4 0 obj\n<< /Length %d >>\nstream\n%s\nendstream\nendobj\n"+
		"5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n%%%%EOF\n",
		len(pdfContent), pdfContent)
	if err := os.WriteFile(pdfPath, []byte(pdf), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx := &Context{WorkDir: dir, PreApproved: true}
	r1, err := runReadFile(ctx, map[string]interface{}{"path": "weekly.docx"})
	if err != nil || !strings.Contains(r1.Output, "Word 测试正文") {
		t.Fatalf("read_file docx failed: err=%v out=%q", err, r1.Output)
	}
	r2, err := runReadFile(ctx, map[string]interface{}{"path": "flow.vsdx"})
	if err != nil || !strings.Contains(r2.Output, "网关 --(调用)--> 服务") {
		t.Fatalf("read_file vsdx failed: err=%v out=%q", err, r2.Output)
	}
	r3, err := runReadFile(ctx, map[string]interface{}{"path": "memo.pdf"})
	if err != nil || !strings.Contains(r3.Output, "PDF text body") {
		t.Fatalf("read_file pdf failed: err=%v out=%q", err, r3.Output)
	}

	wRes, err := runWordDoc(ctx, map[string]interface{}{"action": "read", "path": "weekly.docx"})
	if err != nil || !strings.Contains(wRes.Output, "Word 测试正文") {
		t.Fatalf("word_doc read failed: err=%v out=%q", err, wRes.Output)
	}
	vRes, err := runVisioDraw(ctx, map[string]interface{}{"action": "read", "path": "flow.vsdx"})
	if err != nil || !strings.Contains(vRes.Output, "网关 --(调用)--> 服务") {
		t.Fatalf("visio_draw read failed: err=%v out=%q", err, vRes.Output)
	}
}

func TestOfficeToolsLowILGuardAndSearch(t *testing.T) {
	dir := t.TempDir()
	lowCtx := &Context{WorkDir: dir, PreApproved: true, SandboxMode: "low"}

	if _, err := runWordDoc(lowCtx, map[string]interface{}{
		"action":      "create",
		"output_path": "out.docx",
		"markdown":    "# 标题",
	}); err == nil || !strings.Contains(err.Error(), "Low IL") {
		t.Fatalf("expected Low IL guard error on word_doc, got: %v", err)
	}

	if _, err := runVisioDraw(lowCtx, map[string]interface{}{
		"action":      "create",
		"output_path": "out.vsdx",
		"nodes":       []interface{}{map[string]interface{}{"id": "a", "label": "A"}},
	}); err == nil || !strings.Contains(err.Error(), "Low IL") {
		t.Fatalf("expected Low IL guard error on visio_draw, got: %v", err)
	}

	if _, ok := Find("word_doc"); !ok {
		t.Fatal("word_doc must be registered")
	}
	if _, ok := Find("visio_draw"); !ok {
		t.Fatal("visio_draw must be registered")
	}
	if IsReadOnly("word_doc") || IsReadOnly("visio_draw") {
		t.Fatal("word_doc and visio_draw must not be read-only")
	}
}

func TestHighStandardOfficeToolsEndToEnd(t *testing.T) {
	dir := t.TempDir()
	ctx := &Context{WorkDir: dir, PreApproved: true}

	// 1. Excel create with formulas & chart
	xRes, err := runExcelSheet(ctx, map[string]interface{}{
		"action":      "create",
		"output_path": "report.xlsx",
		"theme":       "corporate_blue",
		"title":       "季度汇总",
		"headers":     []interface{}{"项目", "金额"},
		"rows": []interface{}{
			[]interface{}{"A", 100},
			[]interface{}{"B", 200},
		},
		"summary_row": []interface{}{"合计", "=SUM(B3:B4)"},
	})
	if err != nil || !strings.Contains(xRes.Output, "report.xlsx") {
		t.Fatalf("excel_sheet create failed: err=%v out=%q", err, xRes.Output)
	}

	// 2. Word create with theme & TOC
	wRes, err := runWordDoc(ctx, map[string]interface{}{
		"action":      "create",
		"output_path": "spec.docx",
		"theme":       "gov_gb9704",
		"title":       "技术规范",
		"toc":         true,
		"markdown":    "# 一、总则\n\n包含 **加粗** 正文。\n\n| 列1 | 列2 |\n| --- | --- |\n| 值1 | 100 |",
	})
	if err != nil || !strings.Contains(wRes.Output, "spec.docx") {
		t.Fatalf("word_doc create failed: err=%v out=%q", err, wRes.Output)
	}

	// 3. PPT create with kpi_cards & bullets
	pRes, err := runPPTDeck(ctx, map[string]interface{}{
		"action":      "create",
		"output_path": "deck.pptx",
		"theme":       "executive_navy",
		"title":       "汇报材料",
		"slides": []interface{}{
			map[string]interface{}{"layout": "cover", "title": "汇报材料", "subtitle": "2026"},
			map[string]interface{}{
				"layout": "kpi_cards",
				"title":  "核心指标",
				"cards":  []interface{}{map[string]interface{}{"label": "营收", "value": "¥1,000万", "delta": "+15%", "trend": "up"}},
			},
		},
	})
	if err != nil || !strings.Contains(pRes.Output, "deck.pptx") {
		t.Fatalf("ppt_deck create failed: err=%v out=%q", err, pRes.Output)
	}

	// 4. Visio create with swimlane + SVG preview
	vRes, err := runVisioDraw(ctx, map[string]interface{}{
		"action":       "create",
		"output_path":  "arch.vsdx",
		"diagram_type": "swimlane",
		"direction":    "LR",
		"groups":       []interface{}{map[string]interface{}{"id": "g1", "label": "前端"}, map[string]interface{}{"id": "g2", "label": "后端"}},
		"nodes": []interface{}{
			map[string]interface{}{"id": "n1", "label": "页面", "shape": "start", "group": "g1"},
			map[string]interface{}{"id": "n2", "label": "接口", "shape": "service", "group": "g2"},
		},
		"edges": []interface{}{map[string]interface{}{"from": "n1", "to": "n2", "label": "请求"}},
	})
	if err != nil || !strings.Contains(vRes.Output, "arch.vsdx") || !strings.Contains(vRes.Output, "arch.svg") {
		t.Fatalf("visio_draw create failed: err=%v out=%q", err, vRes.Output)
	}
}

func TestWordDocCreateA1MergesFloatWidthsAndValidation(t *testing.T) {
	dir := t.TempDir()
	ctx := &Context{WorkDir: dir, PreApproved: true}

	res, err := runWordDoc(ctx, map[string]interface{}{
		"action":      "create",
		"output_path": "plan.docx",
		"blocks": []interface{}{
			map[string]interface{}{
				"type":       "table",
				"headers":    []interface{}{"阶段", "周期", "任务"},
				"col_widths": []interface{}{1.8, 1.8, 5.2},
				"rows": []interface{}{
					[]interface{}{"第一阶段", "1-4周", "接入"},
					[]interface{}{"整体", "", "总结"},
				},
				"merges": []interface{}{"A3:B3"},
			},
		},
	})
	if err != nil {
		t.Fatalf("runWordDoc create with A1 merges & float widths failed: %v", err)
	}
	if !strings.Contains(res.Output, "plan.docx") {
		t.Fatalf("unexpected output: %q", res.Output)
	}

	if _, err := runWordDoc(ctx, map[string]interface{}{
		"action":      "create",
		"output_path": "bad.docx",
		"blocks": []interface{}{
			map[string]interface{}{
				"type":    "table",
				"headers": []interface{}{"A", "B"},
				"rows":    []interface{}{[]interface{}{"1", "2"}},
				"merges":  []interface{}{"BAD"},
			},
		},
	}); err == nil {
		t.Fatal("expected parseDocxSpec error for invalid merges, got nil")
	}
}

func TestOfficePowerShellScriptsDoNotAssignReadOnlyPID(t *testing.T) {
	scripts := map[string]string{
		"wordPSScript":  wordPSScript,
		"excelPSScript": excelPSScript,
		"pptPSScript":   pptPSScript,
		"visioPSScript": visioPSScript,
	}
	for name, body := range scripts {
		lower := strings.ToLower(body)
		if strings.Contains(lower, "foreach ($pid") || strings.Contains(lower, "$pid =") || strings.Contains(lower, "$pid=") {
			t.Fatalf("%s assigns to PowerShell read-only automatic variable $PID", name)
		}
	}
	if !strings.Contains(pptPSScript, "$script:startedOwnApp") || !strings.Contains(pptPSScript, "if ($script:startedOwnApp)") {
		t.Fatalf("pptPSScript must guard $app.Quit() with $script:startedOwnApp so existing user PowerPoint is not closed")
	}
}
