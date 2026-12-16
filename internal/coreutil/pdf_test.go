package coreutil

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"strings"
	"testing"
)

func flateBytes(t *testing.T, s string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zlib.NewWriter(&b)
	if _, err := zw.Write([]byte(s)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestExtractPDFTextSimple(t *testing.T) {
	content := "BT /F1 12 Tf 72 720 Td (Hello PDF) Tj 0 -14 Td (Second line) Tj ET"
	z := flateBytes(t, content)
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	b.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	b.WriteString("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n")
	b.WriteString("3 0 obj\n<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>\nendobj\n")
	fmt.Fprintf(&b, "4 0 obj\n<< /Length %d /Filter /FlateDecode >>\nstream\n", len(z))
	b.Write(z)
	b.WriteString("\nendstream\nendobj\n")
	b.WriteString("5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>\nendobj\n")
	b.WriteString("trailer\n<< /Root 1 0 R >>\n%%EOF\n")

	got, err := ExtractPDFText(b.Bytes())
	if err != nil {
		t.Fatalf("ExtractPDFText: %v", err)
	}
	if got != "Hello PDF\nSecond line" {
		t.Fatalf("got=%q", got)
	}
}

func TestExtractPDFTextToUnicode(t *testing.T) {
	cmap := `/CIDInit /ProcSet findresource begin
12 dict begin
begincmap
1 begincodespacerange
<0000> <FFFF>
endcodespacerange
2 beginbfchar
<0001> <4E2D>
<0002> <6587>
endbfchar
endcmap
CMapName currentdict /CMap defineresource pop
end
end`
	content := "BT /F2 12 Tf 72 700 Td <00010002> Tj ET"
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	b.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	b.WriteString("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n")
	b.WriteString("3 0 obj\n<< /Type /Page /Parent 2 0 R /Resources << /Font << /F2 5 0 R >> >> /Contents 4 0 R >>\nendobj\n")
	fmt.Fprintf(&b, "4 0 obj\n<< /Length %d >>\nstream\n%s\nendstream\nendobj\n", len(content), content)
	b.WriteString("5 0 obj\n<< /Type /Font /Subtype /Type0 /BaseFont /SimSun /Encoding /Identity-H /ToUnicode 6 0 R >>\nendobj\n")
	fmt.Fprintf(&b, "6 0 obj\n<< /Length %d >>\nstream\n%s\nendstream\nendobj\n", len(cmap), cmap)
	b.WriteString("trailer\n<< /Root 1 0 R >>\n%%EOF\n")

	got, err := ExtractPDFText(b.Bytes())
	if err != nil {
		t.Fatalf("ExtractPDFText: %v", err)
	}
	if got != "中文" {
		t.Fatalf("got=%q", got)
	}
}

func TestExtractPDFTextObjectStream(t *testing.T) {
	content := "BT /F1 12 Tf 72 720 Td (From ObjStm) Tj ET"
	objData := "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>"
	header := "3 0 "
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	b.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	b.WriteString("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n")
	fmt.Fprintf(&b, "4 0 obj\n<< /Length %d >>\nstream\n%s\nendstream\nendobj\n", len(content), content)
	b.WriteString("5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n")
	stream := header + objData
	fmt.Fprintf(&b, "6 0 obj\n<< /Type /ObjStm /N 1 /First %d /Length %d >>\nstream\n%s\nendstream\nendobj\n", len(header), len(stream), stream)
	b.WriteString("trailer\n<< /Root 1 0 R >>\n%%EOF\n")

	got, err := ExtractPDFText(b.Bytes())
	if err != nil {
		t.Fatalf("ExtractPDFText: %v", err)
	}
	if got != "From ObjStm" {
		t.Fatalf("got=%q", got)
	}
}

func TestExtractPDFTextEncryptedAndEmpty(t *testing.T) {
	enc := "%PDF-1.4\n1 0 obj\n<< /Encrypt 9 0 R >>\nendobj\n%%EOF\n"
	if _, err := ExtractPDFText([]byte(enc)); err == nil || !strings.Contains(err.Error(), "加密") {
		t.Fatalf("err=%v", err)
	}

	content := "q Q"
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	b.WriteString("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n")
	b.WriteString("3 0 obj\n<< /Type /Page /Parent 2 0 R /Contents 4 0 R >>\nendobj\n")
	fmt.Fprintf(&b, "4 0 obj\n<< /Length %d >>\nstream\n%s\nendstream\nendobj\n", len(content), content)
	b.WriteString("%%EOF\n")
	got, err := ExtractPDFText(b.Bytes())
	if err != nil || got != "" {
		t.Fatalf("got=%q err=%v", got, err)
	}
}
