package common

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildTestZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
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
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLintOOXMLZip(t *testing.T) {
	dir := t.TempDir()

	// 1. Valid package
	good := filepath.Join(dir, "good.docx")
	buildTestZip(t, good, map[string]string{
		"[Content_Types].xml":          `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>`,
		"_rels/.rels":                  `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="t" Target="word/document.xml"/></Relationships>`,
		"word/document.xml":            `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Hello {{leftover}}</w:t></w:r></w:p></w:body></w:document>`,
		"word/_rels/document.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId2" Type="h" Target="https://example.com" TargetMode="External"/></Relationships>`,
	})
	rep := LintOOXMLZip(good, []string{"[Content_Types].xml", "word/document.xml"}, true)
	if !rep.Valid || len(rep.Errors) != 0 {
		t.Fatalf("expected valid zip, got errors: %v", rep.Errors)
	}
	if len(rep.Warnings) != 1 || !strings.Contains(rep.Warnings[0], "{{leftover}}") {
		t.Fatalf("expected leftover placeholder warning, got: %v", rep.Warnings)
	}

	// 2. Broken relationship target
	badRel := filepath.Join(dir, "badrel.docx")
	buildTestZip(t, badRel, map[string]string{
		"[Content_Types].xml": `<Types/>`,
		"_rels/.rels":         `<Relationships><Relationship Id="rId1" Type="t" Target="word/missing.xml"/></Relationships>`,
	})
	rep2 := LintOOXMLZip(badRel, []string{"[Content_Types].xml"})
	if rep2.Valid || len(rep2.Errors) == 0 {
		t.Fatalf("expected broken rel error, got valid=%v", rep2.Valid)
	}

	// 3. Malformed XML
	badXML := filepath.Join(dir, "badxml.docx")
	buildTestZip(t, badXML, map[string]string{
		"word/document.xml": `<w:document><w:body></w:document>`,
	})
	rep3 := LintOOXMLZip(badXML, nil)
	if rep3.Valid || len(rep3.Errors) == 0 {
		t.Fatalf("expected malformed XML error, got valid=%v", rep3.Valid)
	}

	// 4. Shared theme between slideMaster and notesMaster (PowerPoint 2013 fails to open)
	sharedTheme := filepath.Join(dir, "shared_theme.pptx")
	buildTestZip(t, sharedTheme, map[string]string{
		"[Content_Types].xml":                       `<Types/>`,
		"ppt/theme/theme1.xml":                      `<a:theme xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"/>`,
		"ppt/slideMasters/_rels/slideMaster1.xml.rels": `<Relationships><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/theme" Target="../theme/theme1.xml"/></Relationships>`,
		"ppt/notesMasters/_rels/notesMaster1.xml.rels": `<Relationships><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/theme" Target="../theme/theme1.xml"/></Relationships>`,
	})
	rep4 := LintOOXMLZip(sharedTheme, nil)
	if rep4.Valid || !strings.Contains(strings.Join(rep4.Errors, "\n"), "共用了同一个主题部件") {
		t.Fatalf("expected shared theme lint error, got: %+v", rep4)
	}

	// 5. Empty <p:txBody> without <a:p> (PowerPoint 2013 fails to open)
	emptyTx := filepath.Join(dir, "empty_tx.pptx")
	buildTestZip(t, emptyTx, map[string]string{
		"[Content_Types].xml":   `<Types/>`,
		"ppt/slides/slide1.xml": `<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><p:cSld><p:spTree><p:sp><p:txBody><a:bodyPr/><a:lstStyle/></p:txBody></p:sp></p:spTree></p:cSld></p:sld>`,
	})
	rep5 := LintOOXMLZip(emptyTx, nil)
	if rep5.Valid || !strings.Contains(strings.Join(rep5.Errors, "\n"), "空 <p:txBody>") {
		t.Fatalf("expected empty txBody lint error, got: %+v", rep5)
	}

	// 6. Duplicate <calcPr> in xl/workbook.xml (Excel 2013 prompts repair)
	dupCalc := filepath.Join(dir, "dup_calc.xlsx")
	buildTestZip(t, dupCalc, map[string]string{
		"[Content_Types].xml": `<Types/>`,
		"xl/workbook.xml":     `<workbook><calcPr calcId="122211"></calcPr><calcPr calcId="152511" fullCalcOnLoad="1"/></workbook>`,
	})
	rep6 := LintOOXMLZip(dupCalc, nil)
	if rep6.Valid || !strings.Contains(strings.Join(rep6.Errors, "\n"), "<calcPr>") {
		t.Fatalf("expected duplicate calcPr lint error, got: %+v", rep6)
	}
}

func TestHelpersAndImageValidation(t *testing.T) {
	if w := CJKDisplayWidth("AB中文"); w < 6.0 || w > 6.2 {
		t.Fatalf("unexpected CJKDisplayWidth: %v", w)
	}
	if c := NormalizeHexColor("#abc", "000000"); c != "AABBCC" {
		t.Fatalf("unexpected NormalizeHexColor #abc: %s", c)
	}
	if c := NormalizeHexColor("navy", "000000"); c != "0F294A" {
		t.Fatalf("unexpected NormalizeHexColor navy: %s", c)
	}
	if c := NormalizeHexColor("bad!", "123456"); c != "123456" {
		t.Fatalf("unexpected fallback NormalizeHexColor: %s", c)
	}

	dir := t.TempDir()
	imgPath := filepath.Join(dir, "sample.png")
	img := image.NewRGBA(image.Rect(0, 0, 120, 60))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imgPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	ext, w, h, data, err := ValidateImageFile(imgPath)
	if err != nil || ext != "png" || w != 120 || h != 60 || len(data) == 0 {
		t.Fatalf("ValidateImageFile failed: ext=%s w=%d h=%d len=%d err=%v", ext, w, h, len(data), err)
	}

	// ProbeSuite should not panic and should return a report.
	capReport := ProbeSuite(false).FormatReport()
	if !strings.Contains(capReport, "Word") || !strings.Contains(capReport, "Excel") {
		t.Fatalf("unexpected ProbeSuite report: %s", capReport)
	}
}

func TestLintPPTXGeometryBoundsAndOverlap(t *testing.T) {
	dir := t.TempDir()
	pptxPath := filepath.Join(dir, "geom.pptx")
	buildTestZip(t, pptxPath, map[string]string{
		"ppt/presentation.xml": `<p:presentation xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"><p:sldSz cx="12192000" cy="6858000"/></p:presentation>`,
		"ppt/slides/slide1.xml": `<p:sld xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"><p:cSld><p:spTree>
<p:sp><p:nvSpPr><p:cNvPr id="2" name="BoxA"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm><a:off x="500000" y="500000"/><a:ext cx="4000000" cy="2000000"/></a:xfrm></p:spPr></p:sp>
<p:sp><p:nvSpPr><p:cNvPr id="3" name="BoxB"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm><a:off x="1000000" y="800000"/><a:ext cx="4000000" cy="2000000"/></a:xfrm></p:spPr></p:sp>
<p:sp><p:nvSpPr><p:cNvPr id="4" name="OutOfBounds"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm><a:off x="11000000" y="6000000"/><a:ext cx="3000000" cy="1000000"/></a:xfrm></p:spPr></p:sp>
</p:spTree></p:cSld></p:sld>`,
	})
	warns := LintPPTXGeometry(pptxPath)
	joined := strings.Join(warns, "\n")
	if !strings.Contains(joined, "OutOfBounds") || !strings.Contains(joined, "超出画布边界") {
		t.Fatalf("expected out-of-bounds warning, got: %v", warns)
	}
	if !strings.Contains(joined, "BoxA") || !strings.Contains(joined, "重叠率") {
		t.Fatalf("expected overlap warning, got: %v", warns)
	}
}
