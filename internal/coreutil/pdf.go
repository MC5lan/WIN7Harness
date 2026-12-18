package coreutil

// PDF 文本层提取：零第三方依赖，只读文本，不渲染。
// 支持：间接对象扫描、对象流 (/ObjStm)、FlateDecode / ASCIIHexDecode、
// 页面树与继承资源、简单字体的 WinAnsi 文本、ToUnicode CMap（含中文）、
// 空口令加密 PDF 的流解密（Standard，RC4 / AES-128 / AES-256）。
// 不支持：需要打开密码的加密 PDF、扫描件 OCR、Type3/复杂字形、注释与表单值。

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

const (
	maxPDFBytes        = 25 << 20
	maxPDFStreamBytes  = 32 << 20
	maxPDFObjects      = 200000
	maxPDFPages        = 500
	maxPDFTextBytes    = 8 << 20
	maxPDFToUnicodeRun = 1 << 16
)

type pdfName string
type pdfNum float64
type pdfRef struct{ Num, Gen int }
type pdfString []byte
type pdfArray []pdfValue
type pdfDict map[string]pdfValue
type pdfOp string

type pdfStream struct {
	Dict   pdfDict
	Data   []byte
	ObjNum int
	ObjGen int
}

type pdfValue interface{}

type pdfParser struct {
	data []byte
	pos  int
}

func (p *pdfParser) eof() bool { return p.pos >= len(p.data) }

func pdfSpace(c byte) bool {
	return c == 0 || c == '\t' || c == '\n' || c == '\f' || c == '\r' || c == ' '
}

func pdfDelim(c byte) bool {
	switch c {
	case '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	}
	return false
}

func (p *pdfParser) skipSpace() {
	for !p.eof() {
		c := p.data[p.pos]
		if pdfSpace(c) {
			p.pos++
			continue
		}
		if c == '%' {
			for !p.eof() && p.data[p.pos] != '\n' && p.data[p.pos] != '\r' {
				p.pos++
			}
			continue
		}
		return
	}
}

func (p *pdfParser) parseValue() (pdfValue, error) {
	p.skipSpace()
	if p.eof() {
		return nil, io.ErrUnexpectedEOF
	}
	c := p.data[p.pos]
	switch {
	case c == '<' && p.pos+1 < len(p.data) && p.data[p.pos+1] == '<':
		return p.parseDict()
	case c == '<':
		return p.parseHexString()
	case c == '(':
		return p.parseLiteralString()
	case c == '[':
		return p.parseArray()
	case c == '/':
		return p.parseName()
	case c == '+' || c == '-' || c == '.' || (c >= '0' && c <= '9'):
		return p.parseNumberOrRef()
	case c == 't':
		if p.hasPrefix("true") {
			p.pos += 4
			return true, nil
		}
	case c == 'f':
		if p.hasPrefix("false") {
			p.pos += 5
			return false, nil
		}
	case c == 'n':
		if p.hasPrefix("null") {
			p.pos += 4
			return nil, nil
		}
	}
	return nil, fmt.Errorf("PDF 语法错误：偏移 %d 的 %q", p.pos, p.peekWord())
}

func (p *pdfParser) hasPrefix(s string) bool {
	return p.pos+len(s) <= len(p.data) && string(p.data[p.pos:p.pos+len(s)]) == s
}

func (p *pdfParser) peekWord() string {
	end := p.pos
	for end < len(p.data) && end < p.pos+16 && !pdfSpace(p.data[end]) && !pdfDelim(p.data[end]) {
		end++
	}
	return string(p.data[p.pos:end])
}

func (p *pdfParser) parseDict() (pdfDict, error) {
	p.pos += 2 // <<
	d := pdfDict{}
	for {
		p.skipSpace()
		if p.eof() {
			return nil, io.ErrUnexpectedEOF
		}
		if p.data[p.pos] == '>' && p.pos+1 < len(p.data) && p.data[p.pos+1] == '>' {
			p.pos += 2
			return d, nil
		}
		key, err := p.parseName()
		if err != nil {
			return nil, err
		}
		val, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		d[string(key)] = val
	}
}

func (p *pdfParser) parseArray() (pdfArray, error) {
	p.pos++ // [
	var arr pdfArray
	for {
		p.skipSpace()
		if p.eof() {
			return nil, io.ErrUnexpectedEOF
		}
		if p.data[p.pos] == ']' {
			p.pos++
			return arr, nil
		}
		v, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		arr = append(arr, v)
	}
}

func (p *pdfParser) parseName() (pdfName, error) {
	p.skipSpace()
	if p.eof() || p.data[p.pos] != '/' {
		return "", fmt.Errorf("PDF 语法错误：期望名称")
	}
	p.pos++
	var b strings.Builder
	for !p.eof() {
		c := p.data[p.pos]
		if pdfSpace(c) || pdfDelim(c) {
			break
		}
		if c == '#' && p.pos+2 < len(p.data) {
			if v, err := strconv.ParseUint(string(p.data[p.pos+1:p.pos+3]), 16, 8); err == nil {
				b.WriteByte(byte(v))
				p.pos += 3
				continue
			}
		}
		b.WriteByte(c)
		p.pos++
	}
	return pdfName(b.String()), nil
}

func (p *pdfParser) parseHexString() (pdfString, error) {
	p.pos++ // <
	var b strings.Builder
	for !p.eof() && p.data[p.pos] != '>' {
		c := p.data[p.pos]
		if pdfSpace(c) {
			p.pos++
			continue
		}
		b.WriteByte(c)
		p.pos++
	}
	if p.eof() {
		return nil, io.ErrUnexpectedEOF
	}
	p.pos++ // >
	h := b.String()
	if len(h)%2 == 1 {
		h += "0"
	}
	out, err := hex.DecodeString(h)
	if err != nil {
		return nil, err
	}
	return pdfString(out), nil
}

func (p *pdfParser) parseLiteralString() (pdfString, error) {
	p.pos++ // (
	var out []byte
	depth := 1
	for !p.eof() {
		c := p.data[p.pos]
		p.pos++
		switch c {
		case '\\':
			if p.eof() {
				break
			}
			e := p.data[p.pos]
			p.pos++
			switch e {
			case 'n':
				out = append(out, '\n')
			case 'r':
				out = append(out, '\r')
			case 't':
				out = append(out, '\t')
			case 'b':
				out = append(out, '\b')
			case 'f':
				out = append(out, '\f')
			case '(', ')', '\\':
				out = append(out, e)
			case '\r':
				if !p.eof() && p.data[p.pos] == '\n' {
					p.pos++
				}
			case '\n':
				// 行继续
			default:
				if e >= '0' && e <= '7' {
					v := int(e - '0')
					for k := 0; k < 2 && !p.eof() && p.data[p.pos] >= '0' && p.data[p.pos] <= '7'; k++ {
						v = v*8 + int(p.data[p.pos]-'0')
						p.pos++
					}
					out = append(out, byte(v))
				} else {
					out = append(out, e)
				}
			}
		case '(':
			depth++
			out = append(out, c)
		case ')':
			depth--
			if depth == 0 {
				return pdfString(out), nil
			}
			out = append(out, c)
		default:
			out = append(out, c)
		}
	}
	return nil, io.ErrUnexpectedEOF
}

func (p *pdfParser) parseNumberOrRef() (pdfValue, error) {
	start := p.pos
	if p.data[p.pos] == '+' || p.data[p.pos] == '-' {
		p.pos++
	}
	digits := 0
	for !p.eof() && p.data[p.pos] >= '0' && p.data[p.pos] <= '9' {
		p.pos++
		digits++
	}
	isInt := digits > 0
	if !p.eof() && p.data[p.pos] == '.' {
		isInt = false
		p.pos++
		for !p.eof() && p.data[p.pos] >= '0' && p.data[p.pos] <= '9' {
			p.pos++
			digits++
		}
	}
	if digits == 0 {
		return nil, fmt.Errorf("PDF 数字格式错误")
	}
	text := string(p.data[start:p.pos])
	f, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return nil, err
	}
	if !isInt {
		return pdfNum(f), nil
	}
	// 间接引用：<num> <gen> R
	save := p.pos
	p.skipSpace()
	genStart := p.pos
	for !p.eof() && p.data[p.pos] >= '0' && p.data[p.pos] <= '9' {
		p.pos++
	}
	if p.pos > genStart {
		gen, _ := strconv.Atoi(string(p.data[genStart:p.pos]))
		p.skipSpace()
		if !p.eof() && p.data[p.pos] == 'R' && (p.pos+1 >= len(p.data) || pdfSpace(p.data[p.pos+1]) || pdfDelim(p.data[p.pos+1])) {
			p.pos++
			return pdfRef{Num: int(f), Gen: gen}, nil
		}
	}
	p.pos = save
	return pdfNum(f), nil
}

// parseToken 按内容流/CMap 的规则解析：值之外，裸关键字作为操作符返回。
func (p *pdfParser) parseToken() (pdfValue, error) {
	p.skipSpace()
	if p.eof() {
		return nil, io.EOF
	}
	c := p.data[p.pos]
	if c == '/' || c == '(' || c == '<' || c == '[' || c == '+' || c == '-' || c == '.' ||
		(c >= '0' && c <= '9') {
		return p.parseValue()
	}
	start := p.pos
	for !p.eof() {
		c = p.data[p.pos]
		if pdfSpace(c) || pdfDelim(c) {
			break
		}
		p.pos++
	}
	if p.pos == start {
		p.pos++
		return pdfOp(string(p.data[start:p.pos])), nil
	}
	return pdfOp(string(p.data[start:p.pos])), nil
}

// ── 文档对象 ─────────────────────────────────────────────────────────

type pdfDoc struct {
	objects map[int]pdfValue
	enc     *pdfEncryption
}

func (d *pdfDoc) resolve(v pdfValue) pdfValue {
	for i := 0; i < 8; i++ {
		r, ok := v.(pdfRef)
		if !ok {
			return v
		}
		nv, ok := d.objects[r.Num]
		if !ok {
			return nil
		}
		v = nv
	}
	return nil
}

func (d *pdfDoc) dict(v pdfValue) pdfDict {
	if dd, ok := d.resolve(v).(pdfDict); ok {
		return dd
	}
	if s, ok := d.resolve(v).(pdfStream); ok {
		return s.Dict
	}
	return nil
}

func pdfNameOf(v pdfValue) string {
	if n, ok := v.(pdfName); ok {
		return string(n)
	}
	return ""
}

func pdfNumOf(v pdfValue) (float64, bool) {
	n, ok := v.(pdfNum)
	return float64(n), ok
}

// ExtractPDFText 提取 PDF 文本层的纯文本（未加密或空口令加密 PDF）。
func ExtractPDFText(data []byte) (string, error) {
	return ExtractPDFTextWithPassword(data, "")
}

// ExtractPDFTextWithPassword 提取 PDF 文本层的纯文本。password 为加密 PDF 的
// 打开密码（用户密码或 owner 密码均可；仅本次调用在内存中使用，不落盘）。
func ExtractPDFTextWithPassword(data []byte, password string) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("PDF 内容为空")
	}
	if len(data) > maxPDFBytes {
		return "", fmt.Errorf("PDF 体积超过 %s 上限", HumanSize(maxPDFBytes))
	}
	if !bytes.Contains(data[:minInt(len(data), 1024)], []byte("%PDF")) {
		return "", fmt.Errorf("不是有效的 PDF（缺少 %%PDF 头）")
	}
	objects := parsePDFObjects(data)
	if len(objects) == 0 {
		return "", fmt.Errorf("PDF 中没有可解析的对象")
	}
	doc := &pdfDoc{objects: objects}
	if err := doc.initEncryption(data, password); err != nil {
		return "", err
	}
	expandObjectStreams(doc)

	var out strings.Builder
	for _, pg := range doc.pages() {
		txt := doc.pageText(pg)
		if strings.TrimSpace(txt) == "" {
			continue
		}
		if out.Len() > 0 {
			out.WriteString("\n\n")
		}
		out.WriteString(txt)
		if out.Len() > maxPDFTextBytes {
			out.WriteString("\n…[文本过长，已截断]")
			break
		}
	}
	return strings.TrimSpace(out.String()), nil
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func parsePDFObjects(data []byte) map[int]pdfValue {
	objs := map[int]pdfValue{}
	from := 0
	for from < len(data) && len(objs) < maxPDFObjects {
		num, gen, body, ok := findObjectHeader(data, from)
		if !ok {
			break
		}
		p := &pdfParser{data: data, pos: body}
		val, err := p.parseValue()
		if err != nil {
			from = body
			continue
		}
		if d, ok := val.(pdfDict); ok {
			p.skipSpace()
			if p.hasPrefix("stream") {
				p.pos += len("stream")
				if !p.eof() && p.data[p.pos] == '\r' {
					p.pos++
				}
				if !p.eof() && p.data[p.pos] == '\n' {
					p.pos++
				}
				raw, next := readStreamBody(data, p.pos, d)
				p.pos = next
				val = pdfStream{Dict: d, Data: raw, ObjNum: num, ObjGen: gen}
			}
		}
		objs[num] = val
		if idx := bytes.Index(data[p.pos:], []byte("endobj")); idx >= 0 {
			from = p.pos + idx + len("endobj")
		} else {
			from = p.pos
		}
	}
	return objs
}

func readStreamBody(data []byte, start int, d pdfDict) ([]byte, int) {
	if n, ok := pdfNumOf(d["Length"]); ok && n >= 0 {
		end := start + int(n)
		if end <= len(data) {
			pos := end
			for pos < len(data) && pdfSpace(data[pos]) {
				pos++
			}
			if bytes.HasPrefix(data[pos:], []byte("endstream")) {
				return data[start:end], pos + len("endstream")
			}
		}
	}
	idx := bytes.Index(data[start:], []byte("endstream"))
	if idx < 0 {
		return data[start:], len(data)
	}
	raw := data[start : start+idx]
	// 去掉 endstream 前的换行，但保留数据本身的其它字节。
	raw = bytes.TrimSuffix(raw, []byte("\n"))
	raw = bytes.TrimSuffix(raw, []byte("\r"))
	return raw, start + idx + len("endstream")
}

func findObjectHeader(data []byte, from int) (int, int, int, bool) {
	for from < len(data) {
		i := bytes.Index(data[from:], []byte("obj"))
		if i < 0 {
			return 0, 0, 0, false
		}
		i += from
		if i+3 < len(data) && !pdfSpace(data[i+3]) && !pdfDelim(data[i+3]) {
			from = i + 3
			continue
		}
		j := i - 1
		for j >= 0 && pdfSpace(data[j]) {
			j--
		}
		genEnd := j
		for j >= 0 && data[j] >= '0' && data[j] <= '9' {
			j--
		}
		if j == genEnd {
			from = i + 3
			continue
		}
		gen, gerr := strconv.Atoi(string(data[j+1 : genEnd+1]))
		if gerr != nil {
			from = i + 3
			continue
		}
		for j >= 0 && pdfSpace(data[j]) {
			j--
		}
		numEnd := j
		for j >= 0 && data[j] >= '0' && data[j] <= '9' {
			j--
		}
		if j == numEnd {
			from = i + 3
			continue
		}
		num, err := strconv.Atoi(string(data[j+1 : numEnd+1]))
		if err != nil {
			from = i + 3
			continue
		}
		return num, gen, i + 3, true
	}
	return 0, 0, 0, false
}

func expandObjectStreams(doc *pdfDoc) {
	nums := make([]int, 0, len(doc.objects))
	for n := range doc.objects {
		nums = append(nums, n)
	}
	sort.Ints(nums)
	for _, n := range nums {
		s, ok := doc.objects[n].(pdfStream)
		if !ok || pdfNameOf(s.Dict["Type"]) != "ObjStm" {
			continue
		}
		data := doc.decodeStream(s)
		if len(data) == 0 {
			continue
		}
		countF, _ := pdfNumOf(s.Dict["N"])
		firstF, _ := pdfNumOf(s.Dict["First"])
		count, first := int(countF), int(firstF)
		if count <= 0 || first < 0 || first > len(data) || count > maxPDFObjects {
			continue
		}
		p := &pdfParser{data: data}
		type pair struct{ num, off int }
		pairs := make([]pair, 0, count)
		for i := 0; i < count; i++ {
			a, err1 := p.parseValue()
			b, err2 := p.parseValue()
			if err1 != nil || err2 != nil {
				break
			}
			an, ok1 := pdfNumOf(a)
			bn, ok2 := pdfNumOf(b)
			if !ok1 || !ok2 {
				break
			}
			pairs = append(pairs, pair{int(an), int(bn)})
		}
		for _, pr := range pairs {
			if _, exists := doc.objects[pr.num]; exists {
				continue
			}
			q := &pdfParser{data: data, pos: first + pr.off}
			if v, err := q.parseValue(); err == nil {
				doc.objects[pr.num] = v
			}
		}
	}
}

func decodePDFStream(s pdfStream) []byte {
	data := s.Data
	if len(data) > maxPDFStreamBytes {
		return nil
	}
	filters := pdfFilterList(s.Dict["Filter"])
	parms := s.Dict["DecodeParms"]
	for _, f := range filters {
		switch f {
		case "FlateDecode", "Fl":
			zr, err := zlib.NewReader(bytes.NewReader(data))
			if err != nil {
				return nil
			}
			out, err := io.ReadAll(io.LimitReader(zr, maxPDFStreamBytes+1))
			_ = zr.Close()
			if err != nil || len(out) > maxPDFStreamBytes {
				return nil
			}
			data = out
		case "ASCIIHexDecode", "AHx":
			clean := make([]byte, 0, len(data))
			for _, c := range data {
				if !pdfSpace(c) && c != '>' {
					clean = append(clean, c)
				}
			}
			if len(clean)%2 == 1 {
				clean = append(clean, '0')
			}
			out, err := hex.DecodeString(string(clean))
			if err != nil {
				return nil
			}
			data = out
		default:
			return nil
		}
		if pp := pdfPredictorParams(parms); pp != nil {
			if out, err := unpredictPDF(data, pp); err == nil {
				data = out
			}
		}
	}
	return data
}

func pdfFilterList(v pdfValue) []string {
	switch f := v.(type) {
	case pdfName:
		return []string{string(f)}
	case pdfArray:
		out := make([]string, 0, len(f))
		for _, e := range f {
			if n, ok := e.(pdfName); ok {
				out = append(out, string(n))
			}
		}
		return out
	}
	return nil
}

type pdfPredictor struct {
	Predictor, Columns, Colors, Bits int
}

func pdfPredictorParams(v pdfValue) *pdfPredictor {
	d, ok := v.(pdfDict)
	if !ok {
		return nil
	}
	pp := &pdfPredictor{Columns: 1, Colors: 1, Bits: 8}
	if n, ok := pdfNumOf(d["Predictor"]); ok {
		pp.Predictor = int(n)
	}
	if n, ok := pdfNumOf(d["Columns"]); ok {
		pp.Columns = int(n)
	}
	if n, ok := pdfNumOf(d["Colors"]); ok {
		pp.Colors = int(n)
	}
	if n, ok := pdfNumOf(d["BitsPerComponent"]); ok {
		pp.Bits = int(n)
	}
	if pp.Predictor < 10 {
		return nil
	}
	return pp
}

func unpredictPDF(data []byte, pp *pdfPredictor) ([]byte, error) {
	if pp.Columns <= 0 || pp.Colors <= 0 || pp.Bits <= 0 {
		return nil, fmt.Errorf("预测器参数无效")
	}
	bpp := (pp.Colors*pp.Bits + 7) / 8
	rowLen := (pp.Columns*pp.Colors*pp.Bits + 7) / 8
	if rowLen <= 0 || bpp <= 0 {
		return nil, fmt.Errorf("预测器行宽无效")
	}
	out := make([]byte, 0, len(data))
	prev := make([]byte, rowLen)
	for i := 0; i+1+rowLen <= len(data); {
		ft := data[i]
		row := append([]byte(nil), data[i+1:i+1+rowLen]...)
		for j := 0; j < rowLen; j++ {
			left := byte(0)
			if j >= bpp {
				left = row[j-bpp]
			}
			up := prev[j]
			ul := byte(0)
			if j >= bpp {
				ul = prev[j-bpp]
			}
			switch ft {
			case 0:
			case 1:
				row[j] += left
			case 2:
				row[j] += up
			case 3:
				row[j] += byte((int(left) + int(up)) / 2)
			case 4:
				row[j] += paeth(left, up, ul)
			default:
				return nil, fmt.Errorf("未知 PNG 预测器 %d", ft)
			}
		}
		out = append(out, row...)
		prev = row
		i += 1 + rowLen
	}
	return out, nil
}

func paeth(a, b, c byte) byte {
	p := int(a) + int(b) - int(c)
	pa, pb, pc := absInt(p-int(a)), absInt(p-int(b)), absInt(p-int(c))
	if pa <= pb && pa <= pc {
		return a
	}
	if pb <= pc {
		return b
	}
	return c
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// ── 页面与字体 ───────────────────────────────────────────────────────

type pdfPage struct {
	dict      pdfDict
	resources pdfValue
}

func (d *pdfDoc) pages() []pdfPage {
	var out []pdfPage
	seen := map[int]bool{}
	var walk func(v pdfValue, inherited pdfValue, depth int)
	walk = func(v pdfValue, inherited pdfValue, depth int) {
		if depth > 64 || len(out) >= maxPDFPages {
			return
		}
		if r, ok := v.(pdfRef); ok {
			if seen[r.Num] {
				return
			}
			seen[r.Num] = true
		}
		dd := d.dict(v)
		if dd == nil {
			return
		}
		res := inherited
		if r, ok := dd["Resources"]; ok {
			res = r
		}
		switch pdfNameOf(dd["Type"]) {
		case "Pages":
			if kids, ok := d.resolve(dd["Kids"]).(pdfArray); ok {
				for _, k := range kids {
					walk(k, res, depth+1)
				}
			}
		case "Page":
			out = append(out, pdfPage{dict: dd, resources: res})
		}
	}
	var root pdfValue
	for _, obj := range d.objects {
		if dd, ok := obj.(pdfDict); ok && pdfNameOf(dd["Type"]) == "Catalog" {
			root = dd["Pages"]
			break
		}
	}
	if root != nil {
		walk(root, nil, 0)
	}
	if len(out) == 0 {
		nums := make([]int, 0)
		for n, obj := range d.objects {
			if dd, ok := obj.(pdfDict); ok && pdfNameOf(dd["Type"]) == "Page" {
				nums = append(nums, n)
			}
		}
		sort.Ints(nums)
		for _, n := range nums {
			if len(out) >= maxPDFPages {
				break
			}
			dd := d.dict(pdfRef{Num: n})
			out = append(out, pdfPage{dict: dd, resources: dd["Resources"]})
		}
	}
	return out
}

type pdfFont struct {
	subtype   string
	codeLen   int
	toUnicode map[string]string
}

func (d *pdfDoc) loadFont(v pdfValue) *pdfFont {
	fd := d.dict(v)
	if fd == nil {
		return nil
	}
	f := &pdfFont{subtype: pdfNameOf(fd["Subtype"])}
	if tu, ok := d.resolve(fd["ToUnicode"]).(pdfStream); ok {
		f.toUnicode, f.codeLen = parseCMap(d.decodeStream(tu))
	}
	if f.codeLen <= 0 {
		if f.subtype == "Type0" {
			f.codeLen = 2
		} else {
			f.codeLen = 1
		}
	}
	return f
}

func (d *pdfDoc) pageText(pg pdfPage) string {
	res := d.dict(pg.resources)
	var fonts map[string]*pdfFont
	if res != nil {
		if fdict := d.dict(res["Font"]); fdict != nil {
			fonts = make(map[string]*pdfFont, len(fdict))
			for name, ref := range fdict {
				fonts[name] = d.loadFont(ref)
			}
		}
	}
	var content bytes.Buffer
	var appendContent func(pdfValue)
	appendContent = func(v pdfValue) {
		switch c := d.resolve(v).(type) {
		case pdfStream:
			data := d.decodeStream(c)
			if len(data) > 0 {
				if content.Len() > 0 {
					content.WriteByte('\n')
				}
				content.Write(data)
			}
		case pdfArray:
			for _, e := range c {
				appendContent(e)
			}
		}
	}
	appendContent(pg.dict["Contents"])
	if content.Len() == 0 {
		return ""
	}
	return extractPDFContentText(content.Bytes(), fonts)
}

func extractPDFContentText(data []byte, fonts map[string]*pdfFont) string {
	p := &pdfParser{data: data}
	var operands []pdfValue
	var out strings.Builder
	var font *pdfFont
	var lastY float64
	haveY := false
	lastByte := byte(0)
	newline := func() {
		if out.Len() > 0 && lastByte != '\n' {
			out.WriteByte('\n')
			lastByte = '\n'
		}
	}
	show := func(v pdfValue) {
		s, ok := v.(pdfString)
		if !ok {
			return
		}
		text := decodePDFText(s, font)
		if text == "" {
			return
		}
		out.WriteString(text)
		lastByte = text[len(text)-1]
	}
	for {
		tok, err := p.parseToken()
		if err != nil {
			break
		}
		op, isOp := tok.(pdfOp)
		if !isOp {
			operands = append(operands, tok)
			if len(operands) > 32 {
				operands = operands[len(operands)-32:]
			}
			continue
		}
		switch string(op) {
		case "Tf":
			if len(operands) >= 2 {
				if n, ok := operands[len(operands)-2].(pdfName); ok {
					font = fonts[string(n)]
				}
			}
		case "Td", "TD":
			if len(operands) >= 2 {
				ty, _ := pdfNumOf(operands[len(operands)-1])
				if ty != 0 {
					newline()
				} else if tx, ok := pdfNumOf(operands[len(operands)-2]); ok && tx > 0 && out.Len() > 0 && lastByte != ' ' {
					out.WriteByte(' ')
					lastByte = ' '
				}
			}
		case "Tm":
			if len(operands) >= 6 {
				y, _ := pdfNumOf(operands[5])
				if !haveY || y != lastY {
					newline()
				}
				lastY, haveY = y, true
			}
		case "T*", "ET":
			newline()
		case "Tj":
			if len(operands) > 0 {
				show(operands[len(operands)-1])
			}
		case "'", "\"":
			newline()
			if len(operands) > 0 {
				show(operands[len(operands)-1])
			}
		case "TJ":
			if len(operands) > 0 {
				if arr, ok := operands[len(operands)-1].(pdfArray); ok {
					for _, el := range arr {
						switch e := el.(type) {
						case pdfString:
							show(e)
						case pdfNum:
							if e < -200 && out.Len() > 0 && lastByte != ' ' {
								out.WriteByte(' ')
								lastByte = ' '
							}
						}
					}
				}
			}
		}
		operands = operands[:0]
	}
	return normalizePDFText(out.String())
}

func normalizePDFText(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	blank := 0
	for _, line := range lines {
		line = strings.TrimRight(line, " \t")
		if strings.TrimSpace(line) == "" {
			blank++
			if blank > 1 || len(out) == 0 {
				continue
			}
		} else {
			blank = 0
		}
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func decodePDFText(s pdfString, font *pdfFont) string {
	if font == nil {
		font = &pdfFont{codeLen: 1}
	}
	n := font.codeLen
	if n <= 0 {
		n = 1
	}
	var b strings.Builder
	for i := 0; i+n <= len(s); i += n {
		code := hex.EncodeToString(s[i : i+n])
		if font.toUnicode != nil {
			if u, ok := font.toUnicode[code]; ok {
				b.WriteString(u)
				continue
			}
		}
		if n == 1 {
			b.WriteRune(winAnsiRune(s[i]))
		}
	}
	return b.String()
}

// winAnsiRune 把单字节映射到 Unicode；cp1252 的 0x80–0x9F 与 Latin-1 不同。
func winAnsiRune(b byte) rune {
	if b >= 0x80 && b <= 0x9F {
		var table = [32]rune{
			0x20AC, 0, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021,
			0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0, 0x017D, 0,
			0, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014,
			0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0, 0x017E, 0x0178,
		}
		if r := table[b-0x80]; r != 0 {
			return r
		}
	}
	return rune(b)
}

// ── ToUnicode CMap ──────────────────────────────────────────────────

func parseCMap(data []byte) (map[string]string, int) {
	out := map[string]string{}
	codeLen := 0
	p := &pdfParser{data: data}
	state := ""
	var pending []pdfValue
	for {
		tok, err := p.parseToken()
		if err != nil {
			break
		}
		if op, ok := tok.(pdfOp); ok {
			switch string(op) {
			case "begincodespacerange":
				state, pending = "cs", nil
			case "beginbfchar":
				state, pending = "bfchar", nil
			case "beginbfrange":
				state, pending = "bfrange", nil
			case "endcodespacerange", "endbfchar", "endbfrange":
				state, pending = "", nil
			default:
				if state != "" {
					pending = pending[:0]
				}
			}
			continue
		}
		if state == "" {
			continue
		}
		pending = append(pending, tok)
		switch state {
		case "cs":
			if len(pending) == 2 {
				if lo, ok := pending[0].(pdfString); ok && codeLen == 0 {
					codeLen = len(lo)
				}
				pending = nil
			}
		case "bfchar":
			if len(pending) == 2 {
				if code, ok := pending[0].(pdfString); ok {
					if dst, ok := pending[1].(pdfString); ok {
						out[hex.EncodeToString(code)] = unicodeFromPDFBytes(dst)
					}
				}
				pending = nil
			}
		case "bfrange":
			if len(pending) == 3 {
				lo, ok1 := pending[0].(pdfString)
				hi, ok2 := pending[1].(pdfString)
				if ok1 && ok2 {
					addBFRange(out, lo, hi, pending[2])
				}
				pending = nil
			}
		}
	}
	return out, codeLen
}

func addBFRange(out map[string]string, lo, hi []byte, dst pdfValue) {
	a, b := pdfCodeInt(lo), pdfCodeInt(hi)
	if b < a || b-a > maxPDFToUnicodeRun {
		return
	}
	n := len(lo)
	switch d := dst.(type) {
	case pdfString:
		base := pdfCodeInt(d)
		for c := a; c <= b; c++ {
			code := encodePDFCode(c, n)
			out[hex.EncodeToString(code)] = unicodeFromCodeInt(base + (c - a))
		}
	case pdfArray:
		for i, el := range d {
			if a+uint32(i) > b {
				break
			}
			s, ok := el.(pdfString)
			if !ok {
				continue
			}
			out[hex.EncodeToString(encodePDFCode(a+uint32(i), n))] = unicodeFromPDFBytes(s)
		}
	}
}

func pdfCodeInt(b []byte) uint32 {
	var v uint32
	for _, c := range b {
		v = v<<8 | uint32(c)
	}
	return v
}

func encodePDFCode(v uint32, n int) []byte {
	out := make([]byte, n)
	for i := n - 1; i >= 0; i-- {
		out[i] = byte(v)
		v >>= 8
	}
	return out
}

func unicodeFromPDFBytes(b []byte) string {
	switch len(b) {
	case 1:
		return string(rune(b[0]))
	case 2:
		return string(rune(binary.BigEndian.Uint16(b)))
	case 4:
		u := utf16.Decode([]uint16{binary.BigEndian.Uint16(b), binary.BigEndian.Uint16(b[2:])})
		var s strings.Builder
		for _, r := range u {
			s.WriteRune(r)
		}
		return s.String()
	}
	return string(b)
}

func unicodeFromCodeInt(v uint32) string {
	if v <= 0xFFFF {
		return string(rune(v))
	}
	u := utf16.Decode([]uint16{uint16(v >> 16), uint16(v)})
	var s strings.Builder
	for _, r := range u {
		s.WriteRune(r)
	}
	return s.String()
}
