package coreutil

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

func buildTestXLSX(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeEntry := func(name, content string) {
		t.Helper()
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}

	writeEntry("xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets>
    <sheet name="任务统计" sheetId="1" r:id="rId1"/>
    <sheet name="Bug明细" sheetId="2" r:id="rId2"/>
  </sheets>
</workbook>`)

	writeEntry("xl/_rels/workbook.xml.rels", `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
  <Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet2.xml"/>
</Relationships>`)

	writeEntry("xl/sharedStrings.xml", `<?xml version="1.0" encoding="UTF-8"?>
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <si><t>单号</t></si>
  <si><t>模块</t></si>
  <si><r><t>工时</t></r><r><t>(h)</t></r></si>
  <si><t>OA-101</t></si>
  <si><t>登录</t></si>
  <si><t>OA-102</t></si>
  <si><t>报表</t></si>
</sst>`)

	writeEntry("xl/worksheets/sheet1.xml", `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="D1" t="s"><v>2</v></c></row>
    <row r="2"><c r="A2" t="s"><v>3</v></c><c r="B2" t="s"><v>4</v></c><c r="D2"><v>6.5</v></c></row>
    <row r="3"><c r="A3" t="s"><v>5</v></c><c r="B3" t="s"><v>6</v></c><c r="D3"><v>3.5</v></c></row>
  </sheetData>
</worksheet>`)

	writeEntry("xl/worksheets/sheet2.xml", `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1"><c r="A1" t="inlineStr"><is><t>BugID</t></is></c><c r="B1" t="inlineStr"><is><t>状态</t></is></c><c r="C1" t="inlineStr"><is><t>是否阻塞</t></is></c></row>
    <row r="2"><c r="A2" t="inlineStr"><is><t>BUG-9</t></is></c><c r="B2" t="inlineStr"><is><t>待修复</t></is></c><c r="C2" t="b"><v>1</v></c></row>
  </sheetData>
</worksheet>`)

	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestParseXLSXAndOperations(t *testing.T) {
	raw := buildTestXLSX(t)
	p := filepath.Join(t.TempDir(), "oa.xlsx")
	if err := os.WriteFile(p, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	tbl, sheets, err := LoadTableSheet(p, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(sheets) != 2 || sheets[0] != "任务统计" || sheets[1] != "Bug明细" {
		t.Fatalf("unexpected sheets: %v", sheets)
	}
	if len(tbl.Columns) != 4 || tbl.Columns[0] != "单号" || tbl.Columns[2] != "列3" || tbl.Columns[3] != "工时(h)" {
		t.Fatalf("unexpected columns: %v", tbl.Columns)
	}
	sum, n, err := tbl.Sum("工时(h)")
	if err != nil || n != 2 || sum != 10 {
		t.Fatalf("Sum=%v n=%d err=%v", sum, n, err)
	}

	tbl2, _, err := LoadTableSheet(p, "bug明细")
	if err != nil {
		t.Fatal(err)
	}
	if len(tbl2.Rows) != 1 || tbl2.Rows[0][0] != "BUG-9" || tbl2.Rows[0][2] != "TRUE" {
		t.Fatalf("unexpected sheet2 rows: %+v", tbl2.Rows)
	}
	filtered, err := tbl2.Filter("状态", "=", "待修复")
	if err != nil || len(filtered.Rows) != 1 {
		t.Fatalf("Filter failed: rows=%v err=%v", filtered, err)
	}
}

func TestLoadTableGBKCSV(t *testing.T) {
	csvUTF8 := "编号,标题,状态\n1,内网登录超时,待修复\n2,导出正常,已关闭\n"
	gbkBytes, _, err := transform.Bytes(simplifiedchinese.GBK.NewEncoder(), []byte(csvUTF8))
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "gbk.csv")
	if err := os.WriteFile(p, gbkBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	tbl, err := LoadTable(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(tbl.Columns) != 3 || tbl.Columns[1] != "标题" {
		t.Fatalf("GBK header decode failed: %v", tbl.Columns)
	}
	if tbl.Rows[0][1] != "内网登录超时" {
		t.Fatalf("GBK row decode failed: %v", tbl.Rows[0])
	}
	if !strings.Contains(tbl.Markdown(10), "内网登录超时") {
		t.Fatal("Markdown output missing decoded text")
	}
}
