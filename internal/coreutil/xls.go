package coreutil

// 旧版 Excel (.xls) 读取：OLE 复合文档里的 BIFF8 Workbook 流。
// 只做“读数据”，不计算公式、不应用数字/日期格式，和 xlsx 读取路径保持同样的口径。
// mscfb 是 excelize 已经带入依赖图的纯 Go OLE 读取器，不新增第三方依赖。

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/richardlehane/mscfb"
)

const (
	maxXLSBytes    = 24 << 20
	maxXLSStrings  = 1 << 20
	maxXLSStringCC = 1 << 20
)

const (
	biffBOF        = 0x0809
	biffEOF        = 0x000A
	biffContinue   = 0x003C
	biffFilePass   = 0x002F
	biffBoundsheet = 0x0085
	biffSST        = 0x00FC
	biffLabelSST   = 0x00FD
	biffLabel      = 0x0204
	biffNumber     = 0x0203
	biffRK         = 0x027E
	biffMulRK      = 0x00BD
	biffBoolErr    = 0x0205
	biffFormula    = 0x0006
	biffString     = 0x0207
)

type xlsSheetRef struct {
	Name string
	Pos  uint32
}

type biffRecord struct {
	id   uint16
	off  int
	data []byte
}

func u16le(b []byte) (uint16, bool) {
	if len(b) < 2 {
		return 0, false
	}
	return binary.LittleEndian.Uint16(b), true
}

func u32le(b []byte) (uint32, bool) {
	if len(b) < 4 {
		return 0, false
	}
	return binary.LittleEndian.Uint32(b), true
}

// LoadXLSFile 读取本地 .xls 的指定工作表（sheetName 为空时读第一张）。
func LoadXLSFile(filePath, sheetName string) (*Table, []string, error) {
	st, err := os.Stat(filePath)
	if err != nil {
		return nil, nil, err
	}
	if st.Size() > maxXLSBytes {
		return nil, nil, fmt.Errorf("XLS 文件过大（%s，上限 %s），请先拆分或另存为 CSV", HumanSize(st.Size()), HumanSize(maxXLSBytes))
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, nil, err
	}
	return ParseXLSBytes(data, sheetName)
}

// ParseXLSBytes 从内存字节解析 BIFF8 .xls，返回指定工作表的 Table 与全部工作表名。
func ParseXLSBytes(data []byte, sheetName string) (*Table, []string, error) {
	if len(data) == 0 {
		return nil, nil, fmt.Errorf("XLS 内容为空")
	}
	if len(data) > maxXLSBytes {
		return nil, nil, fmt.Errorf("XLS 体积超过 %s 上限", HumanSize(maxXLSBytes))
	}
	book, err := xlsWorkbookStream(data)
	if err != nil {
		return nil, nil, err
	}
	return parseXLSWorkbook(book, sheetName)
}

// xlsWorkbookStream 从 OLE 复合文档中取出 Workbook/Book 流。
func xlsWorkbookStream(data []byte) ([]byte, error) {
	doc, err := mscfb.New(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("不是有效的 .xls（OLE 复合文档）：%v", err)
	}
	var book []byte
	for entry, ferr := doc.Next(); ferr == nil; entry, ferr = doc.Next() {
		if entry == nil || entry.Size <= 0 {
			continue
		}
		if strings.EqualFold(entry.Name, "Workbook") || strings.EqualFold(entry.Name, "Book") {
			book, err = io.ReadAll(io.LimitReader(entry, maxXLSBytes+1))
			if err != nil {
				return nil, fmt.Errorf("读取 Workbook 流失败：%v", err)
			}
			break
		}
	}
	if len(book) == 0 {
		return nil, fmt.Errorf("未在 .xls 中找到 Workbook 流")
	}
	if len(book) > maxXLSBytes {
		return nil, fmt.Errorf("Workbook 流超过 %s 上限", HumanSize(maxXLSBytes))
	}
	return book, nil
}

// parseXLSWorkbook 解析已取出的 BIFF8 Workbook 流。
func parseXLSWorkbook(book []byte, sheetName string) (*Table, []string, error) {
	recs, err := parseBIFFRecords(book)
	if err != nil {
		return nil, nil, err
	}
	sheets, sst, err := parseXLSGlobals(recs)
	if err != nil {
		return nil, nil, err
	}
	if len(sheets) == 0 {
		return nil, nil, fmt.Errorf("未在 .xls 中找到工作表")
	}
	names := make([]string, len(sheets))
	for i, s := range sheets {
		names[i] = s.Name
	}
	chosen := sheets[0]
	if q := strings.TrimSpace(sheetName); q != "" {
		found := false
		for _, s := range sheets {
			if strings.EqualFold(strings.TrimSpace(s.Name), q) {
				chosen = s
				found = true
				break
			}
		}
		if !found {
			return nil, names, fmt.Errorf("未找到工作表 %q，可用工作表：%s", sheetName, strings.Join(names, ", "))
		}
	}
	tbl, err := parseXLSSheet(recs, chosen.Pos, sst)
	if err != nil {
		return nil, names, err
	}
	return tbl, names, nil
}

func parseBIFFRecords(data []byte) ([]biffRecord, error) {
	var out []biffRecord
	for off := 0; off+4 <= len(data); {
		id := binary.LittleEndian.Uint16(data[off:])
		n := int(binary.LittleEndian.Uint16(data[off+2:]))
		if off+4+n > len(data) {
			return nil, fmt.Errorf("XLS 记录在偏移 %d 处截断", off)
		}
		out = append(out, biffRecord{id: id, off: off, data: data[off+4 : off+4+n]})
		off += 4 + n
	}
	return out, nil
}

func parseXLSGlobals(recs []biffRecord) ([]xlsSheetRef, []string, error) {
	if len(recs) == 0 || recs[0].id != biffBOF {
		return nil, nil, fmt.Errorf("XLS 缺少 BOF 记录")
	}
	ver, ok := u16le(recs[0].data)
	if !ok {
		return nil, nil, fmt.Errorf("XLS BOF 记录过短")
	}
	if ver != 0x0600 {
		return nil, nil, fmt.Errorf("仅支持 Excel 97-2003 (BIFF8) .xls，请另存为 .xlsx 或 .csv")
	}
	var sheets []xlsSheetRef
	var sst []string
	for i := 0; i < len(recs); i++ {
		r := recs[i]
		switch r.id {
		case biffEOF:
			return sheets, sst, nil
		case biffFilePass:
			return nil, nil, fmt.Errorf("该 .xls 已加密，请先用 Excel/WPS 解密或另存为 .xlsx")
		case biffBoundsheet:
			if len(r.data) < 8 {
				continue
			}
			pos := binary.LittleEndian.Uint32(r.data)
			typ := r.data[5]
			name, _, ok := parseShortXLUnicodeString(r.data[6:])
			if !ok || strings.TrimSpace(name) == "" {
				name = fmt.Sprintf("Sheet%d", len(sheets)+1)
			}
			// dt=0 是工作表；图表页/宏表跳过。
			if typ == 0 {
				sheets = append(sheets, xlsSheetRef{Name: name, Pos: pos})
			}
		case biffSST:
			segs := [][]byte{r.data}
			for i+1 < len(recs) && recs[i+1].id == biffContinue {
				i++
				segs = append(segs, recs[i].data)
			}
			s, err := parseSST(segs)
			if err != nil {
				return nil, nil, err
			}
			sst = s
		}
	}
	return sheets, sst, nil
}

// sstCursor 顺序读取 SST 及其 CONTINUE 段。
type sstCursor struct {
	segs [][]byte
	si   int
	off  int
}

func (c *sstCursor) readByte() (byte, bool) {
	for c.si < len(c.segs) {
		if c.off < len(c.segs[c.si]) {
			b := c.segs[c.si][c.off]
			c.off++
			return b, true
		}
		c.si++
		c.off = 0
	}
	return 0, false
}

func (c *sstCursor) read(n int) ([]byte, bool) {
	if n < 0 {
		return nil, false
	}
	out := make([]byte, 0, n)
	for len(out) < n {
		if c.si >= len(c.segs) {
			return nil, false
		}
		if c.off >= len(c.segs[c.si]) {
			c.si++
			c.off = 0
			continue
		}
		take := n - len(out)
		if rest := len(c.segs[c.si]) - c.off; take > rest {
			take = rest
		}
		out = append(out, c.segs[c.si][c.off:c.off+take]...)
		c.off += take
	}
	return out, true
}

func (c *sstCursor) u16() (uint16, bool) {
	b, ok := c.read(2)
	if !ok {
		return 0, false
	}
	return binary.LittleEndian.Uint16(b), true
}

func (c *sstCursor) u32() (uint32, bool) {
	b, ok := c.read(4)
	if !ok {
		return 0, false
	}
	return binary.LittleEndian.Uint32(b), true
}

// parseSST 解析共享字符串表。字符串可以跨 CONTINUE；字符数据续段开头
// 会重新给出一个 grbit 字节说明剩余字符是单字节还是 UTF-16。
func parseSST(segs [][]byte) ([]string, error) {
	c := &sstCursor{segs: segs}
	if _, ok := c.u32(); !ok { // total
		return nil, fmt.Errorf("SST 记录过短")
	}
	unique, ok := c.u32()
	if !ok {
		return nil, fmt.Errorf("SST 记录过短")
	}
	if unique > maxXLSStrings {
		return nil, fmt.Errorf("SST 字符串数量异常（%d）", unique)
	}
	out := make([]string, 0, unique)
	for i := uint32(0); i < unique; i++ {
		cch, ok := c.u16()
		if !ok {
			return nil, fmt.Errorf("SST 第 %d 个字符串截断", i)
		}
		grbit, ok := c.readByte()
		if !ok {
			return nil, fmt.Errorf("SST 第 %d 个字符串缺少标志", i)
		}
		if int(cch) > maxXLSStringCC {
			return nil, fmt.Errorf("SST 字符串过长（%d）", cch)
		}
		rich := grbit&0x08 != 0
		ext := grbit&0x04 != 0
		var cRun uint16
		var cbExt uint32
		if rich {
			cRun, _ = c.u16()
		}
		if ext {
			cbExt, _ = c.u32()
		}
		high := grbit&0x01 != 0
		seg := c.si
		var sb strings.Builder
		for j := uint16(0); j < cch; j++ {
			// 字符数据跨 CONTINUE 时，续段开头会重新给出 grbit。
			if c.si < len(c.segs) && c.off >= len(c.segs[c.si]) {
				c.si++
				c.off = 0
				if c.si < len(c.segs) && c.si != seg {
					f, ok := c.readByte()
					if !ok {
						return nil, fmt.Errorf("SST 第 %d 个字符串字符截断", i)
					}
					high = f&0x01 != 0
					seg = c.si
				}
			}
			if high {
				ch, ok := c.u16()
				if !ok {
					return nil, fmt.Errorf("SST 第 %d 个字符串字符截断", i)
				}
				sb.WriteRune(rune(ch))
			} else {
				ch, ok := c.readByte()
				if !ok {
					return nil, fmt.Errorf("SST 第 %d 个字符串字符截断", i)
				}
				sb.WriteRune(rune(ch))
			}
		}
		if rich {
			if _, ok := c.read(int(cRun) * 4); !ok {
				return nil, fmt.Errorf("SST 第 %d 个字符串的富文本段截断", i)
			}
		}
		if ext {
			if _, ok := c.read(int(cbExt)); !ok {
				return nil, fmt.Errorf("SST 第 %d 个字符串的扩展段截断", i)
			}
		}
		out = append(out, sb.String())
	}
	return out, nil
}

func parseShortXLUnicodeString(b []byte) (string, int, bool) {
	if len(b) < 2 {
		return "", 0, false
	}
	cch := int(b[0])
	high := b[1]&0x01 != 0
	p := 2
	if high {
		if p+cch*2 > len(b) {
			return "", 0, false
		}
		var sb strings.Builder
		for i := 0; i < cch; i++ {
			sb.WriteRune(rune(binary.LittleEndian.Uint16(b[p+i*2:])))
		}
		return sb.String(), p + cch*2, true
	}
	if p+cch > len(b) {
		return "", 0, false
	}
	return string(b[p : p+cch]), p + cch, true
}

// parseXLUnicodeString 解析 BIFF8 XLUnicodeString（含可选富文本/扩展段）。
func parseXLUnicodeString(b []byte) (string, int, bool) {
	if len(b) < 3 {
		return "", 0, false
	}
	cch := int(binary.LittleEndian.Uint16(b))
	grbit := b[2]
	p := 3
	rich := grbit&0x08 != 0
	ext := grbit&0x04 != 0
	cRun := 0
	cbExt := 0
	if rich {
		if p+2 > len(b) {
			return "", 0, false
		}
		cRun = int(binary.LittleEndian.Uint16(b[p:]))
		p += 2
	}
	if ext {
		if p+4 > len(b) {
			return "", 0, false
		}
		cbExt = int(binary.LittleEndian.Uint32(b[p:]))
		p += 4
	}
	high := grbit&0x01 != 0
	var sb strings.Builder
	if high {
		if p+cch*2 > len(b) {
			return "", 0, false
		}
		for i := 0; i < cch; i++ {
			sb.WriteRune(rune(binary.LittleEndian.Uint16(b[p+i*2:])))
		}
		p += cch * 2
	} else {
		if p+cch > len(b) {
			return "", 0, false
		}
		sb.Write(b[p : p+cch])
		p += cch
	}
	p += cRun*4 + cbExt
	if p > len(b) {
		return "", 0, false
	}
	return sb.String(), p, true
}

func parseXLSSheet(recs []biffRecord, pos uint32, sst []string) (*Table, error) {
	start := -1
	for i, r := range recs {
		if uint32(r.off) == pos {
			start = i
			break
		}
	}
	if start < 0 {
		return nil, fmt.Errorf("工作表位置 %d 无效", pos)
	}
	cells := map[uint32]string{}
	maxRow, maxCol := -1, -1
	var pending uint32 = math.MaxUint32
	set := func(row, col int, v string) {
		if row < 0 || col < 0 || row > 65535 || col > 65535 {
			return
		}
		if v == "" {
			return
		}
		cells[uint32(row)<<16|uint32(col)] = v
		if row > maxRow {
			maxRow = row
		}
		if col > maxCol {
			maxCol = col
		}
	}
	depth := 0
	for i := start; i < len(recs); i++ {
		r := recs[i]
		switch r.id {
		case biffBOF:
			depth++
		case biffEOF:
			depth--
			if depth <= 0 {
				return tableFromXLSCells(cells, maxRow, maxCol)
			}
		case biffLabelSST:
			if len(r.data) < 10 {
				continue
			}
			row := int(binary.LittleEndian.Uint16(r.data))
			col := int(binary.LittleEndian.Uint16(r.data[2:]))
			idx := int(binary.LittleEndian.Uint32(r.data[6:]))
			if idx >= 0 && idx < len(sst) {
				set(row, col, sst[idx])
			}
		case biffLabel:
			if len(r.data) < 6 {
				continue
			}
			row := int(binary.LittleEndian.Uint16(r.data))
			col := int(binary.LittleEndian.Uint16(r.data[2:]))
			v, _, ok := parseXLUnicodeString(r.data[6:])
			if ok {
				set(row, col, v)
			}
		case biffNumber:
			if len(r.data) < 14 {
				continue
			}
			row := int(binary.LittleEndian.Uint16(r.data))
			col := int(binary.LittleEndian.Uint16(r.data[2:]))
			set(row, col, xlsNumber(math.Float64frombits(binary.LittleEndian.Uint64(r.data[6:]))))
		case biffRK:
			if len(r.data) < 10 {
				continue
			}
			row := int(binary.LittleEndian.Uint16(r.data))
			col := int(binary.LittleEndian.Uint16(r.data[2:]))
			set(row, col, xlsNumber(decodeRK(binary.LittleEndian.Uint32(r.data[6:]))))
		case biffMulRK:
			if len(r.data) < 6 {
				continue
			}
			row := int(binary.LittleEndian.Uint16(r.data))
			first := int(binary.LittleEndian.Uint16(r.data[2:]))
			n := (len(r.data) - 6) / 6
			for k := 0; k < n; k++ {
				base := 4 + k*6
				if base+6 > len(r.data) {
					break
				}
				rk := binary.LittleEndian.Uint32(r.data[base+2:])
				set(row, first+k, xlsNumber(decodeRK(rk)))
			}
		case biffBoolErr:
			if len(r.data) < 8 {
				continue
			}
			row := int(binary.LittleEndian.Uint16(r.data))
			col := int(binary.LittleEndian.Uint16(r.data[2:]))
			v := r.data[6]
			if r.data[7] != 0 {
				set(row, col, xlsErrorText(v))
			} else if v != 0 {
				set(row, col, "TRUE")
			} else {
				set(row, col, "FALSE")
			}
		case biffFormula:
			if len(r.data) < 20 {
				continue
			}
			row := int(binary.LittleEndian.Uint16(r.data))
			col := int(binary.LittleEndian.Uint16(r.data[2:]))
			res := r.data[6:14]
			if res[6] == 0xFF && res[7] == 0xFF {
				switch res[0] {
				case 0: // 字符串，值在随后的 STRING 记录
					pending = uint32(row)<<16 | uint32(col)
				case 1:
					if res[2] != 0 {
						set(row, col, "TRUE")
					} else {
						set(row, col, "FALSE")
					}
				case 2:
					set(row, col, xlsErrorText(res[2]))
				case 3:
					set(row, col, "")
				}
			} else {
				set(row, col, xlsNumber(math.Float64frombits(binary.LittleEndian.Uint64(res))))
			}
		case biffString:
			if pending == math.MaxUint32 {
				continue
			}
			v, _, ok := parseXLUnicodeString(r.data)
			if ok {
				set(int(pending>>16), int(pending&0xFFFF), v)
			}
			pending = math.MaxUint32
		}
	}
	return tableFromXLSCells(cells, maxRow, maxCol)
}

func tableFromXLSCells(cells map[uint32]string, maxRow, maxCol int) (*Table, error) {
	if len(cells) == 0 || maxRow < 0 {
		return nil, fmt.Errorf("工作表为空")
	}
	rows := make([]int, 0, maxRow+1)
	for r := 0; r <= maxRow; r++ {
		for c := 0; c <= maxCol; c++ {
			if _, ok := cells[uint32(r)<<16|uint32(c)]; ok {
				rows = append(rows, r)
				break
			}
		}
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("工作表为空")
	}
	headerRow := rows[0]
	cols := maxCol + 1
	columns := make([]string, cols)
	for c := 0; c < cols; c++ {
		if v := strings.TrimSpace(cells[uint32(headerRow)<<16|uint32(c)]); v != "" {
			columns[c] = v
		} else {
			columns[c] = fmt.Sprintf("列%d", c+1)
		}
	}
	tbl := &Table{Columns: columns}
	for _, r := range rows[1:] {
		row := make([]string, cols)
		for c := 0; c < cols; c++ {
			row[c] = cells[uint32(r)<<16|uint32(c)]
		}
		tbl.Rows = append(tbl.Rows, row)
	}
	if len(tbl.Rows) > tableMaxRows {
		tbl.Rows = tbl.Rows[:tableMaxRows]
		tbl.Truncated = true
	}
	return tbl, nil
}

func decodeRK(rk uint32) float64 {
	var f float64
	if rk&0x02 != 0 {
		f = float64(int32(rk) >> 2)
	} else {
		f = math.Float64frombits(uint64(rk&0xFFFFFFFC) << 32)
	}
	if rk&0x01 != 0 {
		f /= 100
	}
	return f
}

func xlsNumber(f float64) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return ""
	}
	if f == 0 {
		return "0"
	}
	if f == math.Trunc(f) && math.Abs(f) < 1e15 {
		return strconv.FormatInt(int64(f), 10)
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func xlsErrorText(code byte) string {
	switch code {
	case 0x00:
		return "#NULL!"
	case 0x07:
		return "#DIV/0!"
	case 0x0F:
		return "#VALUE!"
	case 0x17:
		return "#REF!"
	case 0x1D:
		return "#NAME?"
	case 0x24:
		return "#NUM!"
	case 0x2A:
		return "#N/A"
	default:
		return fmt.Sprintf("#ERR(0x%02X)", code)
	}
}
