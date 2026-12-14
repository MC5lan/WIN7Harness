package common

import (
	"archive/zip"
	"bytes"
	"testing"
)

func makeTestZip(t *testing.T, name string, size int) *zip.Reader {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(bytes.Repeat([]byte("x"), size)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	return zr
}

func TestZipBudgetReadsWithinLimit(t *testing.T) {
	zr := makeTestZip(t, "word/document.xml", 1024)
	b := NewZipBudget()
	data, err := b.ReadEntry(zr.File[0])
	if err != nil {
		t.Fatalf("ReadEntry: %v", err)
	}
	if len(data) != 1024 {
		t.Fatalf("len=%d，期望 1024", len(data))
	}
}

func TestZipBudgetRejectsOverTotal(t *testing.T) {
	zr := makeTestZip(t, "word/document.xml", 1024)
	b := &ZipBudget{left: 512}
	if _, err := b.ReadEntry(zr.File[0]); err == nil {
		t.Fatal("超过总预算应报错")
	}
}

func TestZipBudgetRejectsEntryOverLimit(t *testing.T) {
	zr := makeTestZip(t, "word/document.xml", 16)
	b := &ZipBudget{left: MaxOfficeTotalBytes}
	zr.File[0].UncompressedSize64 = uint64(MaxOfficeEntryBytes) + 1 // 声明超过单条目上限
	if _, err := b.ReadEntry(zr.File[0]); err == nil {
		t.Fatal("单条目超过上限应报错")
	}
}
