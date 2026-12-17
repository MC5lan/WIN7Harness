package browser

import (
	"bytes"
	"compress/zlib"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"win7harness/internal/coreutil"
)

type testPDFSummary struct {
	PageCount  int
	MediaBoxes [][4]float64
	Text       string
	Streams    [][]byte
}

var (
	testPDFObjRe      = regexp.MustCompile(`(?m)(\d+)\s+(\d+)\s+obj\b`)
	testPDFPageRe     = regexp.MustCompile(`/Type\s*/Page(?:[^A-Za-z]|$)`)
	testPDFMediaBoxRe = regexp.MustCompile(`/MediaBox\s*\[\s*([-+0-9.]+)\s+([-+0-9.]+)\s+([-+0-9.]+)\s+([-+0-9.]+)\s*\]`)
	testPDFStreamRe   = regexp.MustCompile(`(?s)stream\r?\n(.*?)\r?\nendstream`)
)

func inspectTestPDF(t *testing.T, data []byte) testPDFSummary {
	t.Helper()
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		t.Fatalf("PDF 缺少 %%PDF- 头：%q", data[:minInt(len(data), 16)])
	}
	summary := testPDFSummary{}
	if text, err := coreutil.ExtractPDFText(data); err == nil {
		summary.Text = text
	} else {
		t.Logf("ExtractPDFText 失败（继续做对象/流断言）：%v", err)
	}

	// 逐个对象检查字典里的 /Type /Page 与 /MediaBox；不把压缩内容流当作对象。
	locs := testPDFObjRe.FindAllSubmatchIndex(data, -1)
	for _, loc := range locs {
		start := loc[1]
		end := len(data)
		if next := bytes.Index(data[start:], []byte("endobj")); next >= 0 {
			end = start + next
		}
		body := data[start:end]
		if si := bytes.Index(body, []byte("stream")); si >= 0 {
			body = body[:si]
		}
		if testPDFPageRe.Match(body) {
			summary.PageCount++
		}
		for _, mb := range testPDFMediaBoxRe.FindAllSubmatch(body, -1) {
			var box [4]float64
			for i := 0; i < 4; i++ {
				v, err := strconv.ParseFloat(string(mb[i+1]), 64)
				if err != nil {
					t.Fatalf("解析 MediaBox 失败：%q", mb[i+1])
				}
				box[i] = v
			}
			summary.MediaBoxes = append(summary.MediaBoxes, box)
		}
	}

	// 提取 FlateDecode 内容流供背景/页眉页脚生成内容检查。
	for _, m := range testPDFStreamRe.FindAllSubmatchIndex(data, -1) {
		raw := data[m[2]:m[3]]
		dictStart := bytes.LastIndex(data[:m[0]], []byte("<<"))
		dictEnd := bytes.LastIndex(data[:m[0]], []byte(">>"))
		isFlate := false
		if dictStart >= 0 && dictEnd > dictStart {
			isFlate = bytes.Contains(data[dictStart:dictEnd], []byte("/FlateDecode"))
		}
		if isFlate {
			zr, err := zlib.NewReader(bytes.NewReader(raw))
			if err != nil {
				continue
			}
			decoded, err := io.ReadAll(zr)
			_ = zr.Close()
			if err == nil {
				summary.Streams = append(summary.Streams, decoded)
			}
		} else {
			summary.Streams = append(summary.Streams, append([]byte(nil), raw...))
		}
	}
	return summary
}

func pdfSummaryHasRedFill(summary testPDFSummary) bool {
	for _, stream := range summary.Streams {
		s := string(stream)
		if strings.Contains(s, "1 0 0 rg") || strings.Contains(s, "1 0 0 RG") ||
			strings.Contains(s, "1 0 0 sc") || strings.Contains(s, "1 0 0 SC") ||
			strings.Contains(s, "1 0 0 scn") || strings.Contains(s, "1 0 0 SCN") {
			return true
		}
	}
	return false
}

func pdfSummaryHasOnlyPaperBox(summary testPDFSummary, width, height float64) bool {
	if len(summary.MediaBoxes) == 0 {
		return false
	}
	for _, b := range summary.MediaBoxes {
		w, h := b[2]-b[0], b[3]-b[1]
		if absFloat(w-width) > 2 || absFloat(h-height) > 2 {
			return false
		}
	}
	return true
}

func absFloat(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
