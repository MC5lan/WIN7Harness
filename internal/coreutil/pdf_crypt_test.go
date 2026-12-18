package coreutil

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rc4"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
)

func pdfTestHex(b []byte) string { return "<" + hex.EncodeToString(b) + ">" }

func pdfPadPKCS7(data []byte, blockSize int) []byte {
	pad := blockSize - len(data)%blockSize
	out := append([]byte(nil), data...)
	for i := 0; i < pad; i++ {
		out = append(out, byte(pad))
	}
	return out
}

func pdfTestEncryptRC4(t *testing.T, key, data []byte) []byte {
	t.Helper()
	c, err := rc4.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]byte, len(data))
	c.XORKeyStream(out, data)
	return out
}

func pdfTestEncryptAES(t *testing.T, key, iv, data []byte, pad bool) []byte {
	t.Helper()
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	pt := data
	if pad {
		pt = pdfPadPKCS7(data, aes.BlockSize)
	}
	out := make([]byte, len(pt))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, pt)
	return out
}

func pdfTestObjKey(fileKey []byte, objNum, gen int, aesMode bool) []byte {
	h := md5.New()
	h.Write(fileKey)
	h.Write([]byte{byte(objNum), byte(objNum >> 8), byte(objNum >> 16), byte(gen), byte(gen >> 8)})
	if aesMode {
		h.Write([]byte("sAlT"))
	}
	sum := h.Sum(nil)
	n := len(fileKey) + 5
	if n > 16 {
		n = 16
	}
	return sum[:n]
}

func pdfTestLegacyKey(o, id0 []byte, p int32, r, n int) []byte {
	h := md5.New()
	h.Write(pdfPasswordPadding)
	h.Write(o)
	h.Write([]byte{byte(p), byte(p >> 8), byte(p >> 16), byte(p >> 24)})
	h.Write(id0)
	digest := h.Sum(nil)
	if r >= 3 {
		for i := 0; i < 50; i++ {
			sum := md5.Sum(digest[:n])
			digest = sum[:]
		}
	}
	return append([]byte(nil), digest[:n]...)
}

func pdfTestUserEntry(t *testing.T, key, id0 []byte, r int) []byte {
	t.Helper()
	if r == 2 {
		return pdfTestEncryptRC4(t, key, pdfPasswordPadding)
	}
	h := md5.New()
	h.Write(pdfPasswordPadding)
	h.Write(id0)
	out := make([]byte, 16)
	c, err := rc4.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	c.XORKeyStream(out, h.Sum(nil))
	for i := 1; i < 20; i++ {
		k := make([]byte, len(key))
		for j := range key {
			k[j] = key[j] ^ byte(i)
		}
		c, err := rc4.NewCipher(k)
		if err != nil {
			t.Fatal(err)
		}
		c.XORKeyStream(out, out)
	}
	u := make([]byte, 32)
	copy(u, out)
	return u
}

func TestExtractPDFTextEncryptedRC4ObjStm(t *testing.T) {
	id0 := bytes.Repeat([]byte{0x5A}, 16)
	o := bytes.Repeat([]byte{0x42}, 32)
	p := int32(-4)
	const r, n = 3, 16
	fileKey := pdfTestLegacyKey(o, id0, p, r, n)
	u := pdfTestUserEntry(t, fileKey, id0, r)

	content := "BT /F1 12 Tf 72 720 Td (RC4 secret text) Tj ET"
	z := flateBytes(t, content)
	encContent := pdfTestEncryptRC4(t, pdfTestObjKey(fileKey, 4, 0, false), z)

	objData := "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>"
	zObj := flateBytes(t, "3 0 "+objData)
	encObj := pdfTestEncryptRC4(t, pdfTestObjKey(fileKey, 6, 0, false), zObj)

	var b bytes.Buffer
	b.WriteString("%PDF-1.5\n")
	b.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	b.WriteString("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n")
	fmt.Fprintf(&b, "4 0 obj\n<< /Length %d /Filter /FlateDecode >>\nstream\n", len(encContent))
	b.Write(encContent)
	b.WriteString("\nendstream\nendobj\n")
	b.WriteString("5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>\nendobj\n")
	fmt.Fprintf(&b, "6 0 obj\n<< /Type /ObjStm /N 1 /First 4 /Length %d /Filter /FlateDecode >>\nstream\n", len(encObj))
	b.Write(encObj)
	b.WriteString("\nendstream\nendobj\n")
	fmt.Fprintf(&b, "9 0 obj\n<< /Filter /Standard /V 2 /R %d /Length %d /O %s /U %s /P %d >>\nendobj\n",
		r, n*8, pdfTestHex(o), pdfTestHex(u), p)
	fmt.Fprintf(&b, "trailer\n<< /Root 1 0 R /Encrypt 9 0 R /ID [%s %s] >>\n%%%%EOF\n", pdfTestHex(id0), pdfTestHex(id0))

	got, err := ExtractPDFText(b.Bytes())
	if err != nil {
		t.Fatalf("ExtractPDFText: %v", err)
	}
	if got != "RC4 secret text" {
		t.Fatalf("got=%q", got)
	}
}

func TestExtractPDFTextEncryptedAES128(t *testing.T) {
	id0 := bytes.Repeat([]byte{0x3C}, 16)
	o := bytes.Repeat([]byte{0x24}, 32)
	p := int32(-4)
	const r, n = 4, 16
	fileKey := pdfTestLegacyKey(o, id0, p, r, n)
	u := pdfTestUserEntry(t, fileKey, id0, r)

	content := "BT /F1 12 Tf 72 720 Td (AES-128 secret) Tj ET"
	z := flateBytes(t, content)
	iv := bytes.Repeat([]byte{0x11}, 16)
	encContent := append(append([]byte(nil), iv...), pdfTestEncryptAES(t, pdfTestObjKey(fileKey, 4, 0, true), iv, z, true)...)

	var b bytes.Buffer
	b.WriteString("%PDF-1.6\n")
	b.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	b.WriteString("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n")
	b.WriteString("3 0 obj\n<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>\nendobj\n")
	fmt.Fprintf(&b, "4 0 obj\n<< /Length %d /Filter /FlateDecode >>\nstream\n", len(encContent))
	b.Write(encContent)
	b.WriteString("\nendstream\nendobj\n")
	b.WriteString("5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>\nendobj\n")
	fmt.Fprintf(&b, "9 0 obj\n<< /Filter /Standard /V 4 /R %d /Length 128 /O %s /U %s /P %d /EncryptMetadata true /CF << /StdCF << /CFM /AESV2 /Length 16 /AuthEvent /DocOpen >> >> /StmF /StdCF /StrF /StdCF >>\nendobj\n",
		r, pdfTestHex(o), pdfTestHex(u), p)
	fmt.Fprintf(&b, "trailer\n<< /Root 1 0 R /Encrypt 9 0 R /ID [%s %s] >>\n%%%%EOF\n", pdfTestHex(id0), pdfTestHex(id0))

	got, err := ExtractPDFText(b.Bytes())
	if err != nil {
		t.Fatalf("ExtractPDFText: %v", err)
	}
	if got != "AES-128 secret" {
		t.Fatalf("got=%q", got)
	}
}

func TestExtractPDFTextEncryptedAES256(t *testing.T) {
	for _, r := range []int{5, 6} {
		r := r
		t.Run(fmt.Sprintf("R%d", r), func(t *testing.T) {
			fileKey := make([]byte, 32)
			for i := range fileKey {
				fileKey[i] = byte(i + 1)
			}
			u := make([]byte, 48)
			copy(u[32:40], []byte{1, 2, 3, 4, 5, 6, 7, 8})
			copy(u[40:48], []byte{9, 10, 11, 12, 13, 14, 15, 16})
			var h, ik []byte
			if r == 5 {
				s := sha256.Sum256(u[32:40])
				h = s[:]
				s2 := sha256.Sum256(u[40:48])
				ik = s2[:]
			} else {
				h = pdfR6Hash(nil, u[32:40], nil)
				ik = pdfR6Hash(nil, u[40:48], nil)
			}
			copy(u[:32], h)
			ue := pdfTestEncryptAES(t, ik, make([]byte, 16), fileKey, false)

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
			encIV := bytes.Repeat([]byte{0x22}, 16)
			encContent := append(append([]byte(nil), encIV...), pdfTestEncryptAES(t, fileKey, encIV, []byte(content), true)...)
			cmapIV := bytes.Repeat([]byte{0x33}, 16)
			encCmap := append(append([]byte(nil), cmapIV...), pdfTestEncryptAES(t, fileKey, cmapIV, []byte(cmap), true)...)

			var b bytes.Buffer
			b.WriteString("%PDF-1.7\n")
			b.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
			b.WriteString("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n")
			b.WriteString("3 0 obj\n<< /Type /Page /Parent 2 0 R /Resources << /Font << /F2 5 0 R >> >> /Contents 4 0 R >>\nendobj\n")
			fmt.Fprintf(&b, "4 0 obj\n<< /Length %d >>\nstream\n", len(encContent))
			b.Write(encContent)
			b.WriteString("\nendstream\nendobj\n")
			b.WriteString("5 0 obj\n<< /Type /Font /Subtype /Type0 /BaseFont /SimSun /Encoding /Identity-H /ToUnicode 6 0 R >>\nendobj\n")
			fmt.Fprintf(&b, "6 0 obj\n<< /Length %d >>\nstream\n", len(encCmap))
			b.Write(encCmap)
			b.WriteString("\nendstream\nendobj\n")
			fmt.Fprintf(&b, "9 0 obj\n<< /Filter /Standard /V 5 /R %d /Length 256 /O %s /U %s /OE %s /UE %s /P -4 /EncryptMetadata true /CF << /StdCF << /CFM /AESV3 /Length 32 /AuthEvent /DocOpen >> >> /StmF /StdCF /StrF /StdCF >>\nendobj\n",
				r, pdfTestHex(bytes.Repeat([]byte{0x66}, 48)), pdfTestHex(u), pdfTestHex(bytes.Repeat([]byte{0x77}, 32)), pdfTestHex(ue))
			fmt.Fprintf(&b, "trailer\n<< /Root 1 0 R /Encrypt 9 0 R /ID [%s %s] >>\n%%%%EOF\n", pdfTestHex(bytes.Repeat([]byte{0x44}, 16)), pdfTestHex(bytes.Repeat([]byte{0x44}, 16)))
			got, err := ExtractPDFText(b.Bytes())
			if err != nil {
				t.Fatalf("ExtractPDFText: %v", err)
			}
			if got != "中文" {
				t.Fatalf("got=%q", got)
			}
		})
	}
}

func TestExtractPDFTextEncryptedNeedsPassword(t *testing.T) {
	id0 := bytes.Repeat([]byte{0x5A}, 16)
	o := bytes.Repeat([]byte{0x42}, 32)
	fileKey := pdfTestLegacyKey(o, id0, -4, 3, 16)
	u := pdfTestUserEntry(t, fileKey, id0, 3)
	u[0] ^= 0xFF // 破坏 U，模拟需要打开密码

	var b bytes.Buffer
	b.WriteString("%PDF-1.5\n")
	b.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	b.WriteString("2 0 obj\n<< /Type /Pages /Kids [] /Count 0 >>\nendobj\n")
	fmt.Fprintf(&b, "9 0 obj\n<< /Filter /Standard /V 2 /R 3 /Length 128 /O %s /U %s /P -4 >>\nendobj\n", pdfTestHex(o), pdfTestHex(u))
	fmt.Fprintf(&b, "trailer\n<< /Root 1 0 R /Encrypt 9 0 R /ID [%s %s] >>\n%%%%EOF\n", pdfTestHex(id0), pdfTestHex(id0))
	if _, err := ExtractPDFText(b.Bytes()); err == nil || !bytes.Contains([]byte(err.Error()), []byte("打开密码")) {
		t.Fatalf("err=%v", err)
	}
}
