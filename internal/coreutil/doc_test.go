package coreutil

import (
	"encoding/binary"
	"strings"
	"testing"
	"unicode/utf16"
)

type docPieceSpec struct {
	text       string
	compressed bool
}

type cfbStream struct {
	name string
	data []byte
}

// buildSyntheticDOC 生成最小 Word 97-2003 .doc（OLE 复合文档）用于测试。
func buildSyntheticDOC(t *testing.T, pieces []docPieceSpec, ccpOverride int, flags, nFib uint16) []byte {
	t.Helper()
	wordDoc := make([]byte, 0x200)
	binary.LittleEndian.PutUint16(wordDoc[0:2], 0xA5EC)
	binary.LittleEndian.PutUint16(wordDoc[2:4], nFib)
	binary.LittleEndian.PutUint16(wordDoc[0x0A:0x0C], flags)

	// 可选 Prc 块，验证 CLX 解析会跳过它。
	clx := []byte{0x01, 0x04, 0x00, 0xAA, 0xBB, 0xCC, 0xDD}
	cps := []uint32{0}
	var pcds []byte
	cp := uint32(0)
	for _, pc := range pieces {
		start := len(wordDoc)
		var count uint32
		if pc.compressed {
			b := make([]byte, 0, len(pc.text))
			for _, r := range pc.text {
				b = append(b, byte(r))
			}
			count = uint32(len(b))
			wordDoc = append(wordDoc, b...)
			raw := uint32(start*2) | 0x40000000
			pcds = append(pcds, 0, 0, byte(raw), byte(raw>>8), byte(raw>>16), byte(raw>>24), 0, 0)
		} else {
			u := utf16.Encode([]rune(pc.text))
			count = uint32(len(u))
			for _, v := range u {
				wordDoc = append(wordDoc, byte(v), byte(v>>8))
			}
			raw := uint32(start)
			pcds = append(pcds, 0, 0, byte(raw), byte(raw>>8), byte(raw>>16), byte(raw>>24), 0, 0)
		}
		cp += count
		cps = append(cps, cp)
	}
	ccpText := cp
	if ccpOverride >= 0 {
		ccpText = uint32(ccpOverride)
	}
	binary.LittleEndian.PutUint32(wordDoc[0x4C:0x50], ccpText)

	plc := make([]byte, 0, 4*len(cps)+len(pcds))
	for _, v := range cps {
		plc = append(plc, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
	}
	plc = append(plc, pcds...)
	clx = append(clx, 0x02)
	clx = append(clx, byte(len(plc)), byte(len(plc)>>8), byte(len(plc)>>16), byte(len(plc)>>24))
	clx = append(clx, plc...)
	binary.LittleEndian.PutUint32(wordDoc[0x1A2:0x1A6], 0)
	binary.LittleEndian.PutUint32(wordDoc[0x1A6:0x1AA], uint32(len(clx)))

	table := make([]byte, 4096)
	copy(table, clx)
	if len(wordDoc) < 4096 {
		wordDoc = append(wordDoc, make([]byte, 4096-len(wordDoc))...)
	}
	tableName := "1Table"
	if flags&0x0200 == 0 {
		tableName = "0Table"
	}
	return buildSyntheticCFB(t, []cfbStream{{"WordDocument", wordDoc}, {tableName, table}})
}

func buildSyntheticCFB(t *testing.T, streams []cfbStream) []byte {
	t.Helper()
	const (
		sectorSize = 512
		endOfChain = uint32(0xFFFFFFFE)
		freeSect   = uint32(0xFFFFFFFF)
		fatSect    = uint32(0xFFFFFFFD)
		noStream   = uint32(0xFFFFFFFF)
	)
	for i := range streams {
		if len(streams[i].data) < 4096 || len(streams[i].data)%sectorSize != 0 {
			t.Fatalf("fixture stream %s must be >= 4096 bytes and sector aligned", streams[i].name)
		}
	}
	dirSectors := (128*(len(streams)+1) + sectorSize - 1) / sectorSize
	totalData := 0
	for _, s := range streams {
		totalData += len(s.data) / sectorSize
	}
	totalSectors := dirSectors + totalData + 1
	if totalSectors > 128 {
		t.Fatal("fixture too large for a single FAT sector")
	}
	fat := make([]uint32, totalSectors)
	for i := range fat {
		fat[i] = freeSect
	}
	for s := 0; s < dirSectors; s++ {
		if s == dirSectors-1 {
			fat[s] = endOfChain
		} else {
			fat[s] = uint32(s + 1)
		}
	}
	cursor := dirSectors
	starts := make([]uint32, len(streams))
	for i, s := range streams {
		starts[i] = uint32(cursor)
		n := len(s.data) / sectorSize
		for k := 0; k < n; k++ {
			if k == n-1 {
				fat[cursor] = endOfChain
			} else {
				fat[cursor] = uint32(cursor + 1)
			}
			cursor++
		}
	}
	fatStart := uint32(totalSectors - 1)
	fat[fatStart] = fatSect

	hdr := make([]byte, sectorSize)
	binary.LittleEndian.PutUint64(hdr[0:8], 0xE11AB1A1E011CFD0)
	binary.LittleEndian.PutUint16(hdr[24:26], 0x003E)
	binary.LittleEndian.PutUint16(hdr[26:28], 0x0003)
	binary.LittleEndian.PutUint16(hdr[28:30], 0xFFFE)
	binary.LittleEndian.PutUint16(hdr[30:32], 0x0009)
	binary.LittleEndian.PutUint16(hdr[32:34], 0x0006)
	binary.LittleEndian.PutUint32(hdr[44:48], 1)
	binary.LittleEndian.PutUint32(hdr[48:52], 0)
	binary.LittleEndian.PutUint32(hdr[56:60], 4096)
	binary.LittleEndian.PutUint32(hdr[60:64], endOfChain)
	binary.LittleEndian.PutUint32(hdr[64:68], 0)
	binary.LittleEndian.PutUint32(hdr[68:72], endOfChain)
	binary.LittleEndian.PutUint32(hdr[72:76], 0)
	for i := 0; i < 109; i++ {
		binary.LittleEndian.PutUint32(hdr[76+i*4:76+i*4+4], freeSect)
	}
	binary.LittleEndian.PutUint32(hdr[76:80], fatStart)

	dir := make([]byte, dirSectors*sectorSize)
	writeEntry := func(idx int, name string, typ byte, left, right, child, start uint32, size uint64) {
		e := dir[idx*128 : idx*128+128]
		u := utf16.Encode([]rune(name))
		for i := 0; i < len(u) && i < 32; i++ {
			binary.LittleEndian.PutUint16(e[i*2:i*2+2], u[i])
		}
		binary.LittleEndian.PutUint16(e[64:66], uint16((len(u)+1)*2))
		e[66] = typ
		e[67] = 1
		binary.LittleEndian.PutUint32(e[68:72], left)
		binary.LittleEndian.PutUint32(e[72:76], right)
		binary.LittleEndian.PutUint32(e[76:80], child)
		binary.LittleEndian.PutUint32(e[116:120], start)
		binary.LittleEndian.PutUint64(e[120:128], size)
	}
	writeEntry(0, "Root Entry", 5, noStream, noStream, 1, endOfChain, 0)
	for i, s := range streams {
		idx := i + 1
		right := noStream
		if idx < len(streams) {
			right = uint32(idx + 1)
		}
		writeEntry(idx, s.name, 2, noStream, right, noStream, starts[i], uint64(len(s.data)))
	}

	out := make([]byte, sectorSize+totalSectors*sectorSize)
	copy(out, hdr)
	copy(out[sectorSize:], dir)
	cursor = dirSectors
	for _, s := range streams {
		copy(out[sectorSize+cursor*sectorSize:], s.data)
		cursor += len(s.data) / sectorSize
	}
	for i, v := range fat {
		binary.LittleEndian.PutUint32(out[sectorSize+int(fatStart)*sectorSize+i*4:], v)
	}
	return out
}

func TestExtractDOCTextMixedPieces(t *testing.T) {
	pieces := []docPieceSpec{
		{text: "Hello, ", compressed: true},
		{text: "世界你好！\r第二行\x07单元格\x0B软换行\rA\x13 HYPERLINK \"x\" \x14链接\x15B\x1Esoft\x1Fend\r", compressed: false},
		{text: "TAIL", compressed: true},
	}
	doc := buildSyntheticDOC(t, pieces, -1, 0x0200|0x1000, 0x00C1)
	got, err := ExtractDOCText(doc)
	if err != nil {
		t.Fatalf("ExtractDOCText: %v", err)
	}
	want := "Hello, 世界你好！\n第二行\t单元格\n软换行\nA链接B-softend\nTAIL"
	if got != want {
		t.Fatalf("text = %q, want %q", got, want)
	}
}

func TestExtractDOCTextTableSelectionAndCCPText(t *testing.T) {
	pieces := []docPieceSpec{
		{text: "AB", compressed: true},
		{text: "CD", compressed: true},
	}
	// 0Table + ccpText 截断：只取前 2 个字符。
	doc := buildSyntheticDOC(t, pieces, 2, 0x1000, 0x00C1)
	got, err := ExtractDOCText(doc)
	if err != nil {
		t.Fatalf("ExtractDOCText(0Table/clip): %v", err)
	}
	if got != "AB" {
		t.Fatalf("0Table + ccpText 截断结果 = %q, want %q", got, "AB")
	}
	// 1Table 且不截断。
	doc = buildSyntheticDOC(t, pieces, -1, 0x0200|0x1000, 0x00C1)
	got, err = ExtractDOCText(doc)
	if err != nil {
		t.Fatalf("ExtractDOCText(1Table): %v", err)
	}
	if got != "ABCD" {
		t.Fatalf("1Table 结果 = %q, want %q", got, "ABCD")
	}
}

func TestExtractDOCTextRejectsInvalid(t *testing.T) {
	if _, err := ExtractDOCText(nil); err == nil || !strings.Contains(err.Error(), "为空") {
		t.Fatalf("empty error = %v", err)
	}
	if _, err := ExtractDOCText([]byte("not a compound file")); err == nil {
		t.Fatal("garbage should fail")
	}
	enc := buildSyntheticDOC(t, []docPieceSpec{{text: "secret\r", compressed: false}}, -1, 0x0100|0x0200, 0x00C1)
	if _, err := ExtractDOCText(enc); err == nil || !strings.Contains(err.Error(), "加密") {
		t.Fatalf("encrypted error = %v", err)
	}
	old := buildSyntheticDOC(t, []docPieceSpec{{text: "old\r", compressed: false}}, -1, 0x0200, 0x0065)
	if _, err := ExtractDOCText(old); err == nil || !strings.Contains(err.Error(), "Word 6.0/95") {
		t.Fatalf("old format error = %v", err)
	}
}
