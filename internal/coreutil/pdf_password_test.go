package coreutil

import (
	"bytes"
	"crypto/md5"
	"crypto/rc4"
	"fmt"
	"testing"
)

func pdfTestLegacyKeyPad(userPad, o, id0 []byte, p int32, r, n int) []byte {
	h := md5.New()
	h.Write(userPad)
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

func pdfTestOwnerEntry(t *testing.T, userPad []byte, ownerPw string, r, n int) []byte {
	t.Helper()
	h := md5.Sum(pdfPadPassword(ownerPw))
	digest := h[:]
	if r >= 3 {
		for i := 0; i < 50; i++ {
			sum := md5.Sum(digest[:n])
			digest = sum[:]
		}
	}
	key := append([]byte(nil), digest[:n]...)
	data := append([]byte(nil), userPad...)
	c, err := rc4.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	c.XORKeyStream(data, data)
	if r >= 3 {
		for i := 1; i < 20; i++ {
			k := make([]byte, len(key))
			for j := range key {
				k[j] = key[j] ^ byte(i)
			}
			c, err := rc4.NewCipher(k)
			if err != nil {
				t.Fatal(err)
			}
			c.XORKeyStream(data, data)
		}
	}
	return data
}

func pdfTestPasswordMatchesEntry(t *testing.T, pdf []byte, password, want string) {
	t.Helper()
	got, err := ExtractPDFTextWithPassword(pdf, password)
	if err != nil {
		t.Fatalf("ExtractPDFTextWithPassword(%q): %v", password, err)
	}
	if got != want {
		t.Fatalf("password %q: got=%q want=%q", password, got, want)
	}
}

func TestExtractPDFTextLegacyUserAndOwnerPassword(t *testing.T) {
	id0 := bytes.Repeat([]byte{0x2B}, 16)
	p := int32(-4)
	const r, n = 3, 16
	userPad := pdfPadPassword("secret")
	o := pdfTestOwnerEntry(t, userPad, "owner-pass", r, n)
	fileKey := pdfTestLegacyKeyPad(userPad, o, id0, p, r, n)
	u := pdfTestUserEntry(t, fileKey, id0, r)

	content := "BT /F1 12 Tf 72 720 Td (Legacy password secret) Tj ET"
	z := flateBytes(t, content)
	encContent := pdfTestEncryptRC4(t, pdfTestObjKey(fileKey, 4, 0, false), z)

	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	b.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	b.WriteString("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n")
	b.WriteString("3 0 obj\n<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>\nendobj\n")
	fmt.Fprintf(&b, "4 0 obj\n<< /Length %d /Filter /FlateDecode >>\nstream\n", len(encContent))
	b.Write(encContent)
	b.WriteString("\nendstream\nendobj\n")
	b.WriteString("5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>\nendobj\n")
	fmt.Fprintf(&b, "9 0 obj\n<< /Filter /Standard /V 2 /R %d /Length %d /O %s /U %s /P %d >>\nendobj\n",
		r, n*8, pdfTestHex(o), pdfTestHex(u), uint32(p))
	fmt.Fprintf(&b, "trailer\n<< /Root 1 0 R /Encrypt 9 0 R /ID [%s %s] >>\n%%%%EOF\n", pdfTestHex(id0), pdfTestHex(id0))
	pdf := b.Bytes()

	if _, err := ExtractPDFText(pdf); err == nil || !bytes.Contains([]byte(err.Error()), []byte("打开密码")) {
		t.Fatalf("empty password err=%v", err)
	}
	pdfTestPasswordMatchesEntry(t, pdf, "secret", "Legacy password secret")
	pdfTestPasswordMatchesEntry(t, pdf, "owner-pass", "Legacy password secret")
	if _, err := ExtractPDFTextWithPassword(pdf, "wrong-pass"); err == nil || !bytes.Contains([]byte(err.Error()), []byte("密码不正确")) {
		t.Fatalf("wrong password err=%v", err)
	}
}

func TestExtractPDFTextR6UserAndOwnerPassword(t *testing.T) {
	fileKey := make([]byte, 32)
	for i := range fileKey {
		fileKey[i] = byte(0xA0 + i)
	}
	// 用户密码 foo，owner 密码 bar（与 pypdf r6-both-passwords 样本同构）。
	u := make([]byte, 48)
	copy(u[32:40], []byte{0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17})
	copy(u[40:48], []byte{0x20, 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27})
	copy(u[:32], pdfR6Hash([]byte("foo"), u[32:40], nil))
	ue := pdfTestEncryptAES(t, pdfR6Hash([]byte("foo"), u[40:48], nil), make([]byte, 16), fileKey, false)

	o := make([]byte, 48)
	copy(o[32:40], []byte{0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x37})
	copy(o[40:48], []byte{0x40, 0x41, 0x42, 0x43, 0x44, 0x45, 0x46, 0x47})
	copy(o[:32], pdfR6Hash([]byte("bar"), o[32:40], u[:48]))
	oe := pdfTestEncryptAES(t, pdfR6Hash([]byte("bar"), o[40:48], u[:48]), make([]byte, 16), fileKey, false)

	content := "BT /F1 12 Tf 72 720 Td (R6 password secret) Tj ET"
	iv := bytes.Repeat([]byte{0x55}, 16)
	encContent := append(append([]byte(nil), iv...), pdfTestEncryptAES(t, fileKey, iv, []byte(content), true)...)

	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	b.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	b.WriteString("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n")
	b.WriteString("3 0 obj\n<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>\nendobj\n")
	fmt.Fprintf(&b, "4 0 obj\n<< /Length %d >>\nstream\n", len(encContent))
	b.Write(encContent)
	b.WriteString("\nendstream\nendobj\n")
	b.WriteString("5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>\nendobj\n")
	fmt.Fprintf(&b, "9 0 obj\n<< /Filter /Standard /V 5 /R 6 /Length 256 /O %s /U %s /OE %s /UE %s /P -4 /EncryptMetadata true /CF << /StdCF << /CFM /AESV3 /Length 32 /AuthEvent /DocOpen >> >> /StmF /StdCF /StrF /StdCF >>\nendobj\n",
		pdfTestHex(o), pdfTestHex(u), pdfTestHex(oe), pdfTestHex(ue))
	fmt.Fprintf(&b, "trailer\n<< /Root 1 0 R /Encrypt 9 0 R /ID [%s %s] >>\n%%%%EOF\n", pdfTestHex(bytes.Repeat([]byte{0x77}, 16)), pdfTestHex(bytes.Repeat([]byte{0x77}, 16)))
	pdf := b.Bytes()

	if _, err := ExtractPDFText(pdf); err == nil || !bytes.Contains([]byte(err.Error()), []byte("打开密码")) {
		t.Fatalf("empty password err=%v", err)
	}
	pdfTestPasswordMatchesEntry(t, pdf, "foo", "R6 password secret")
	pdfTestPasswordMatchesEntry(t, pdf, "bar", "R6 password secret")
	if _, err := ExtractPDFTextWithPassword(pdf, "baz"); err == nil || !bytes.Contains([]byte(err.Error()), []byte("密码不正确")) {
		t.Fatalf("wrong password err=%v", err)
	}
}
