package coreutil

// 旧版 Word (.doc, Word 97-2003) 文本提取：OLE 复合文档里的 WordDocument 流 +
// 表流（0Table/1Table）中的分片表（CLX）读取正文。只读纯文本，不解析样式、
// 图片、批注和域代码；加密文档与 Word 6.0/95 旧格式明确报错。

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf16"

	"github.com/richardlehane/mscfb"
)

const (
	maxDOCBytes     = 64 << 20
	maxDOCStream    = 64 << 20
	maxDOCTextRunes = 4 << 20
)

type docPiece struct {
	cpStart    uint32
	cpEnd      uint32
	fc         uint32
	compressed bool
}

// ExtractDOCText 提取 Word 97-2003 .doc 的正文纯文本（零新增依赖，复用 mscfb）。
func ExtractDOCText(data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New("DOC 内容为空")
	}
	if len(data) > maxDOCBytes {
		return "", fmt.Errorf("DOC 体积超过 %s 上限", HumanSize(maxDOCBytes))
	}
	r, err := mscfb.New(bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf("不是有效的 Word 97-2003 .doc 文件（%v）；新版请另存为 .docx", err)
	}
	var wordDoc, table0, table1 []byte
	for _, f := range r.File {
		var target *[]byte
		switch f.Name {
		case "WordDocument":
			target = &wordDoc
		case "0Table":
			target = &table0
		case "1Table":
			target = &table1
		default:
			continue
		}
		if f.Size <= 0 || f.Size > maxDOCStream {
			return "", fmt.Errorf("DOC 流 %s 大小异常", f.Name)
		}
		b, rerr := io.ReadAll(io.LimitReader(f, maxDOCStream+1))
		if rerr != nil {
			return "", fmt.Errorf("读取 DOC 流 %s 失败：%v", f.Name, rerr)
		}
		if len(b) > maxDOCStream {
			return "", fmt.Errorf("DOC 流 %s 超过大小上限", f.Name)
		}
		*target = b
	}
	if len(wordDoc) < 0x1AA {
		return "", errors.New("不是有效的 Word 97-2003 .doc 文件（WordDocument 流过短）")
	}
	if wIdent := binary.LittleEndian.Uint16(wordDoc[0:2]); wIdent != 0xA5EC {
		return "", errors.New("不是有效的 Word .doc 文件（FIB 标识不符）")
	}
	flags := binary.LittleEndian.Uint16(wordDoc[0x0A:0x0C])
	if flags&0x0100 != 0 {
		return "", errors.New("该 .doc 已加密，暂不支持读取")
	}
	nFib := binary.LittleEndian.Uint16(wordDoc[0x02:0x04])
	if nFib < 0x00C1 {
		return "", errors.New("Word 6.0/95 (.doc) 旧格式暂不支持读取，请另存为 .docx 或用本机 Word/WPS")
	}
	table := table0
	if flags&0x0200 != 0 {
		table = table1
	}
	if len(table) == 0 {
		return "", errors.New("DOC 缺少表流（0Table/1Table）")
	}
	ccpText := binary.LittleEndian.Uint32(wordDoc[0x4C:0x50])
	fcClx := binary.LittleEndian.Uint32(wordDoc[0x1A2:0x1A6])
	lcbClx := binary.LittleEndian.Uint32(wordDoc[0x1A6:0x1AA])
	if lcbClx == 0 || int64(fcClx)+int64(lcbClx) > int64(len(table)) {
		return "", errors.New("DOC 分片表（CLX）缺失或越界")
	}
	pieces, err := docPieceTable(table[int(fcClx) : int(fcClx)+int(lcbClx)])
	if err != nil {
		return "", err
	}
	text, err := extractDocPieces(wordDoc, pieces, ccpText)
	if err != nil {
		return "", err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", errors.New("DOC 未提取到正文文本")
	}
	return text, nil
}

// docPieceTable 解析 CLX：跳过前置 Prc 块，找到 Pcdt 并解析 PlcPcd。
func docPieceTable(clx []byte) ([]docPiece, error) {
	pos := 0
	for pos < len(clx) {
		switch clx[pos] {
		case 0x01: // Prc：1 字节类型 + 2 字节长度 + 数据
			if pos+3 > len(clx) {
				return nil, errors.New("DOC CLX 中的 Prc 截断")
			}
			cb := int(int16(binary.LittleEndian.Uint16(clx[pos+1 : pos+3])))
			if cb < 0 {
				return nil, errors.New("DOC CLX 中的 Prc 长度非法")
			}
			pos += 3 + cb
			if pos > len(clx) {
				return nil, errors.New("DOC CLX 中的 Prc 越界")
			}
		case 0x02: // Pcdt：1 字节类型 + 4 字节长度 + PlcPcd
			if pos+5 > len(clx) {
				return nil, errors.New("DOC CLX 中的 Pcdt 截断")
			}
			lcb := int(binary.LittleEndian.Uint32(clx[pos+1 : pos+5]))
			pos += 5
			if lcb < 4 || pos+lcb > len(clx) {
				return nil, errors.New("DOC CLX 中的 Pcdt 长度非法")
			}
			return parseDocPlcPcd(clx[pos : pos+lcb])
		default:
			return nil, fmt.Errorf("DOC CLX 含未知块类型 0x%02X", clx[pos])
		}
	}
	return nil, errors.New("DOC 分片表缺少 Pcdt")
}

func parseDocPlcPcd(b []byte) ([]docPiece, error) {
	if len(b) < 16 || (len(b)-4)%12 != 0 {
		return nil, errors.New("DOC 分片表（PlcPcd）长度非法")
	}
	n := (len(b) - 4) / 12
	cps := b[:4*(n+1)]
	pcdBase := 4 * (n + 1)
	pieces := make([]docPiece, 0, n)
	for i := 0; i < n; i++ {
		cpStart := binary.LittleEndian.Uint32(cps[i*4 : i*4+4])
		cpEnd := binary.LittleEndian.Uint32(cps[(i+1)*4 : (i+1)*4+4])
		if cpEnd < cpStart {
			return nil, errors.New("DOC 分片表字符位置倒序")
		}
		if cpEnd == cpStart {
			continue
		}
		pcd := b[pcdBase+i*8 : pcdBase+i*8+8]
		raw := binary.LittleEndian.Uint32(pcd[2:6])
		compressed := raw&0x40000000 != 0
		fc := raw & 0x3FFFFFFF
		if compressed {
			fc /= 2
		}
		pieces = append(pieces, docPiece{cpStart: cpStart, cpEnd: cpEnd, fc: fc, compressed: compressed})
	}
	return pieces, nil
}

func extractDocPieces(wordDoc []byte, pieces []docPiece, ccpText uint32) (string, error) {
	var out strings.Builder
	var fieldStates []bool // 每个未闭合域的当前阶段：true=域代码（丢弃），false=域结果（保留）
	written := 0
	for _, p := range pieces {
		cpStart, cpEnd := p.cpStart, p.cpEnd
		if cpEnd > ccpText {
			cpEnd = ccpText
		}
		if cpEnd <= cpStart {
			continue
		}
		count := int(cpEnd - cpStart)
		var runes []rune
		start := int(p.fc)
		if p.compressed {
			if start < 0 || count > len(wordDoc)-start {
				return "", errors.New("DOC 分片数据越界")
			}
			runes = make([]rune, 0, count)
			for _, b := range wordDoc[start : start+count] {
				runes = append(runes, cp1252Rune(b))
			}
		} else {
			if start < 0 || count > (len(wordDoc)-start)/2 {
				return "", errors.New("DOC 分片数据越界")
			}
			u := make([]uint16, count)
			for i := 0; i < count; i++ {
				u[i] = binary.LittleEndian.Uint16(wordDoc[start+i*2 : start+i*2+2])
			}
			runes = utf16.Decode(u)
		}
		// utf16.Decode 会把代理对合并成一个 rune；若存在代理对，CP 与实际 rune 数
		// 的对应关系会变化，但 ccpText 截断已在上面按 CP 完成，这里不需要再换算。
		for _, r := range runes {
			switch r {
			case 0x13:
				fieldStates = append(fieldStates, true)
				continue
			case 0x14:
				if len(fieldStates) > 0 {
					fieldStates[len(fieldStates)-1] = false
				}
				continue
			case 0x15:
				if len(fieldStates) > 0 {
					fieldStates = fieldStates[:len(fieldStates)-1]
				}
				continue
			}
			inCode := false
			for _, st := range fieldStates {
				if st {
					inCode = true
					break
				}
			}
			if inCode {
				continue
			}
			var emit byte
			switch r {
			case '\r', 0x0B, 0x0C:
				emit = '\n'
			case 0x07:
				emit = '\t'
			case 0x1E:
				emit = '-'
			case 0x1F, 0x01, 0x02, 0x03, 0x04, 0x05, 0x08:
				continue
			default:
				if r < 0x20 && r != '\t' && r != '\n' {
					continue
				}
			}
			if emit != 0 {
				out.WriteByte(emit)
			} else {
				out.WriteRune(r)
			}
			written++
			if written >= maxDOCTextRunes {
				out.WriteString("\n…（文档过长，已截断）")
				return out.String(), nil
			}
		}
	}
	return strings.ReplaceAll(out.String(), "\r\n", "\n"), nil
}

func cp1252Rune(b byte) rune {
	if b < 0x80 || b >= 0xA0 {
		return rune(b)
	}
	return cp1252High[b-0x80]
}

var cp1252High = [32]rune{
	0x20AC, 0x0081, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021,
	0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0x008D, 0x017D, 0x008F,
	0x0090, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014,
	0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0x009D, 0x017E, 0x0178,
}
