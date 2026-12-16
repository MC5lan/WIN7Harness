package coreutil

import (
	"encoding/binary"
	"math"
	"strings"
	"testing"
)

func biffRec(id uint16, payload []byte) []byte {
	out := make([]byte, 4, 4+len(payload))
	binary.LittleEndian.PutUint16(out, id)
	binary.LittleEndian.PutUint16(out[2:], uint16(len(payload)))
	return append(out, payload...)
}

func le16(v uint16) []byte { b := make([]byte, 2); binary.LittleEndian.PutUint16(b, v); return b }
func le32(v uint32) []byte { b := make([]byte, 4); binary.LittleEndian.PutUint32(b, v); return b }
func lef64(v float64) []byte {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint64(b, math.Float64bits(v))
	return b
}
func cat(parts ...[]byte) []byte {
	var out []byte
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// xlsString 生成 XLUnicodeString；utf16=false 时按压缩 8 位存储。
func xlsString(s string, utf16 bool) []byte {
	if !utf16 {
		return cat(le16(uint16(len(s))), []byte{0}, []byte(s))
	}
	chars := make([]byte, 0, len(s)*2)
	for _, r := range s {
		chars = append(chars, le16(uint16(r))...)
	}
	return cat(le16(uint16(len([]rune(s)))), []byte{1}, chars)
}

func bofRecord() []byte {
	return biffRec(0x0809, cat(le16(0x0600), le16(0x0005), make([]byte, 12)))
}

func TestParseXLSWorkbook(t *testing.T) {
	// 共享字符串：3 个，其中第 3 个是 UTF-16。
	sstPayload := cat(le32(3), le32(3),
		xlsString("Name", false), xlsString("Score", false), xlsString("中文", true))
	sst := biffRec(0x00FC, sstPayload)

	sheet := cat(
		bofRecord(),
		biffRec(0x00FD, cat(le16(0), le16(0), le16(0), le32(0))), // A1 = Name
		biffRec(0x00FD, cat(le16(0), le16(1), le16(0), le32(1))), // B1 = Score
		biffRec(0x00FD, cat(le16(0), le16(2), le16(0), le32(2))), // C1 = 中文
		biffRec(0x00FD, cat(le16(1), le16(0), le16(0), le32(0))), // A2 = Name（复用）
		biffRec(0x027E, cat(le16(1), le16(1), le16(0), le32(uint32(95<<2)|2))),
		biffRec(0x0205, cat(le16(1), le16(2), le16(0), []byte{1, 0})),
		biffRec(0x0204, cat(le16(2), le16(0), le16(0), xlsString("Bob", false))),
		biffRec(0x00BD, cat(le16(2), le16(1), le16(0), le32(uint32(88<<2)|2), le16(0), le32(uint32(77<<2)|2), le16(2))),
		biffRec(0x0006, cat(le16(2), le16(2), le16(0), lef64(42), []byte{0, 0}, le32(0), le16(0))),
		biffRec(0x0006, cat(le16(3), le16(0), le16(0), []byte{0, 0, 0, 0, 0, 0, 0xFF, 0xFF}, []byte{0, 0}, le32(0), le16(0))),
		biffRec(0x0207, xlsString("公式文本", false)),
		biffRec(0x0205, cat(le16(3), le16(1), le16(0), []byte{0x07, 1})),
		biffRec(0x000A, nil),
	)

	globals := cat(bofRecord(), biffRec(0x0085, cat(le32(0), []byte{0, 0, 4, 0}, []byte("Data"))), sst, biffRec(0x000A, nil))
	// 回填 BOUNDSHEET 的流位置：BOF 长度 + BOUNDSHEET 头 4 字节。
	pos := len(globals)
	binary.LittleEndian.PutUint32(globals[len(bofRecord())+4:], uint32(pos))

	book := cat(globals, sheet)
	tbl, sheets, err := parseXLSWorkbook(book, "")
	if err != nil {
		t.Fatalf("parseXLSWorkbook: %v", err)
	}
	if len(sheets) != 1 || sheets[0] != "Data" {
		t.Fatalf("sheets=%v", sheets)
	}
	if strings.Join(tbl.Columns, ",") != "Name,Score,中文" {
		t.Fatalf("columns=%v", tbl.Columns)
	}
	want := [][]string{
		{"Name", "95", "TRUE"},
		{"Bob", "88", "42"},
		{"公式文本", "#DIV/0!", ""},
	}
	if len(tbl.Rows) != len(want) {
		t.Fatalf("rows=%v", tbl.Rows)
	}
	for i := range want {
		for j := range want[i] {
			if tbl.Rows[i][j] != want[i][j] {
				t.Fatalf("row %d col %d = %q, want %q（all: %v）", i, j, tbl.Rows[i][j], want[i][j], tbl.Rows)
			}
		}
	}

	if _, _, err := parseXLSWorkbook(book, "missing"); err == nil {
		t.Fatal("未知工作表应报错")
	}
}

func TestParseSSTAcrossContinue(t *testing.T) {
	// 一个 4 字符字符串：SST 里只有前 2 个字符，CONTINUE 以新的 grbit 开头再给 2 个。
	sst := cat(le32(1), le32(1), le16(4), []byte{0}, []byte("AB"))
	cont := cat([]byte{0}, []byte("CD"))
	got, err := parseSST([][]byte{sst, cont})
	if err != nil {
		t.Fatalf("parseSST: %v", err)
	}
	if len(got) != 1 || got[0] != "ABCD" {
		t.Fatalf("got=%v", got)
	}
}

func TestParseXLSWorkbookRejectsOldBIFF(t *testing.T) {
	book := cat(biffRec(0x0809, cat(le16(0x0500), le16(0x0005), make([]byte, 12))), biffRec(0x000A, nil))
	if _, _, err := parseXLSWorkbook(book, ""); err == nil {
		t.Fatal("BIFF5 应被拒绝并提示另存")
	}
}
