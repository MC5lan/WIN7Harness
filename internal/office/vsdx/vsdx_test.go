package vsdx

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteHighStandardVSDXSwimlaneAndMultiPage(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "跨部门审批.vsdx")
	svg := filepath.Join(dir, "跨部门审批.svg")

	spec := DiagramSpec{
		Pages: []PageSpec{
			{
				PageName:    "泳道流程",
				DiagramType: "swimlane",
				Direction:   "LR",
				Groups: []GroupSpec{
					{ID: "biz", Label: "业务部门", Color: "blue"},
					{ID: "risk", Label: "风控审批", Color: "amber"},
					{ID: "ops", Label: "运维上线", Color: "green"},
				},
				Nodes: []NodeSpec{
					{ID: "s", Label: "发起申请", Shape: "start", Group: "biz"},
					{ID: "chk", Label: "风控审核", Shape: "decision", Group: "risk"},
					{ID: "db", Label: "写入台账", Shape: "database", Group: "ops"},
					{ID: "doc", Label: "归档报告", Shape: "document", Group: "ops"},
					{ID: "n1", Label: "合规提示", Shape: "note", Group: "risk"},
					{ID: "e", Label: "完成", Shape: "end", Group: "ops"},
				},
				Edges: []EdgeSpec{
					{From: "s", To: "chk", Label: "提交"},
					{From: "chk", To: "db", Label: "通过"},
					{From: "chk", To: "s", Label: "驳回", Dashed: true},
					{From: "db", To: "doc"},
					{From: "doc", To: "e"},
				},
			},
			{
				PageName:    "系统架构",
				DiagramType: "architecture",
				Direction:   "TB",
				Nodes: []NodeSpec{
					{ID: "gw", Label: "API 网关", Shape: "service"},
					{ID: "core", Label: "核心引擎", Shape: "component"},
					{ID: "inp", Label: "外部报文", Shape: "data"},
				},
				Edges: []EdgeSpec{
					{From: "inp", To: "gw"},
					{From: "gw", To: "core"},
				},
			},
		},
	}

	res, layouts, err := WriteDiagram(out, svg, spec)
	if err != nil {
		t.Fatalf("WriteDiagram failed: %v", err)
	}
	if !res.Lint.Valid {
		t.Fatalf("Lint errors: %v", res.Lint.Errors)
	}
	if res.Pages != 2 || res.Nodes != 9 || res.Edges != 7 {
		t.Fatalf("unexpected stats: %+v", res)
	}

	// Verify swimlanes do not overlap
	l0 := layouts[0]
	if len(l0.Groups) != 3 {
		t.Fatalf("expected 3 swimlanes, got %d", len(l0.Groups))
	}
	for i := 0; i < len(l0.Groups)-1; i++ {
		if l0.Groups[i].Y1 < l0.Groups[i+1].Y2-0.01 {
			// In LR mode, groups stack top-to-bottom (higher Y1..Y2 down to lower Y1..Y2)
			t.Fatalf("swimlane %d and %d overlap/misordered: %+v vs %+v", i, i+1, l0.Groups[i], l0.Groups[i+1])
		}
	}

	// Verify page1.xml has real Geometry sections, 1D ObjType=2 connectors, transform cells, and Connects
	page1 := readZipFile(t, out, "visio/pages/page1.xml")
	for _, want := range []string{`<Section N="Geometry" IX="0">`, `<Cell N="ObjType" V="2"/>`, `<Cell N="LocPinX"`, `<Cell N="Angle" V="0"/>`, `<Connects>`, `FromCell="BeginX"`, `FromCell="EndX"`} {
		if !strings.Contains(page1, want) {
			t.Fatalf("page1.xml missing %q", want)
		}
	}

	// Verify document.xml defines default StyleSheet ID="0"
	docXML := readZipFile(t, out, "visio/document.xml")
	if !strings.Contains(docXML, `<StyleSheet ID="0"`) {
		t.Fatalf("visio/document.xml missing default StyleSheet ID=\"0\": %s", docXML)
	}

	// Verify SVG preview was generated
	svgBytes, err := os.ReadFile(svg)
	if err != nil || !strings.Contains(string(svgBytes), "<svg") || !strings.Contains(string(svgBytes), "<polyline") {
		t.Fatalf("invalid SVG preview: err=%v", err)
	}
}

func readZipFile(t *testing.T, zipPath, name string) string {
	t.Helper()
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name == name {
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			rc.Close()
			return string(b)
		}
	}
	t.Fatalf("%s not found", name)
	return ""
}
