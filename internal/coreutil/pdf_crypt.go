package coreutil

// 空口令加密 PDF 的纯 Go 解密（Standard 安全处理器）。
// 支持 RC4（V1/V2/V4 V2 过滤器）、AES-128（V4 AESV2）、AES-256（V5 R5/R6 AESV3）。
// 只处理“无密码即可打开”的 PDF（用户口令为空）；需要打开密码的文档明确报错。
// 只解密文本提取所需的流；不写文件、不做权限/签名验证。

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rc4"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
)

type pdfCryptMethod int

const (
	pdfCryptNone pdfCryptMethod = iota
	pdfCryptRC4
	pdfCryptAES128
	pdfCryptAES256
)

type pdfEncryption struct {
	v, r          int
	key           []byte
	stmMethod     pdfCryptMethod
	encryptObjNum int
}

var pdfPasswordPadding = []byte{
	0x28, 0xBF, 0x4E, 0x5E, 0x4E, 0x75, 0x8A, 0x41,
	0x64, 0x00, 0x4E, 0x56, 0xFF, 0xFA, 0x01, 0x08,
	0x2E, 0x2E, 0x00, 0xB6, 0xD0, 0x68, 0x3E, 0x80,
	0x2F, 0x0C, 0xA9, 0xFE, 0x64, 0x53, 0x69, 0x7A,
}

func (d *pdfDoc) initEncryption(raw []byte, password string) error {
	trailer := findPDFTrailer(raw, d.objects)
	if trailer == nil {
		return nil
	}
	encVal, ok := trailer["Encrypt"]
	if !ok {
		return nil
	}
	encDict := d.dict(encVal)
	if encDict == nil {
		return errors.New("PDF 加密字典缺失或损坏")
	}
	encObjNum := 0
	if r, ok := encVal.(pdfRef); ok {
		encObjNum = r.Num
	}
	enc, err := buildPDFEncryption(encDict, trailer, d, password)
	if err != nil {
		return err
	}
	enc.encryptObjNum = encObjNum
	d.enc = enc
	return nil
}

// findPDFTrailer 优先取经典 trailer；没有时在对象里找带 /Encrypt 的字典（如 xref 流字典）。
func findPDFTrailer(raw []byte, objects map[int]pdfValue) pdfDict {
	var found pdfDict
	from := 0
	for {
		i := bytes.Index(raw[from:], []byte("trailer"))
		if i < 0 {
			break
		}
		i += from
		p := &pdfParser{data: raw, pos: i + len("trailer")}
		if v, err := p.parseValue(); err == nil {
			if dd, ok := v.(pdfDict); ok {
				if _, has := dd["Encrypt"]; has {
					found = dd
				}
			}
		}
		from = i + len("trailer")
	}
	if found != nil {
		return found
	}
	nums := make([]int, 0, len(objects))
	for n := range objects {
		nums = append(nums, n)
	}
	sort.Ints(nums)
	var fallback pdfDict
	for _, n := range nums {
		var dd pdfDict
		switch v := objects[n].(type) {
		case pdfDict:
			dd = v
		case pdfStream:
			dd = v.Dict
		default:
			continue
		}
		if _, has := dd["Encrypt"]; !has {
			continue
		}
		if _, hasID := dd["ID"]; hasID || pdfNameOf(dd["Type"]) == "XRef" {
			return dd
		}
		if fallback == nil {
			fallback = dd
		}
	}
	return fallback
}

func buildPDFEncryption(encDict pdfDict, trailer pdfDict, d *pdfDoc, password string) (*pdfEncryption, error) {
	filter := pdfNameOf(d.resolve(encDict["Filter"]))
	if filter != "" && filter != "Standard" {
		return nil, fmt.Errorf("加密 PDF 使用了不支持的加密处理器 %s", filter)
	}
	v := int(pdfNumOr(d.resolve(encDict["V"]), 0))
	r := int(pdfNumOr(d.resolve(encDict["R"]), 0))
	encryptMetadata := true
	if b, ok := d.resolve(encDict["EncryptMetadata"]).(bool); ok {
		encryptMetadata = b
	}
	// /P 可能写成有符号负数（如 -4）或无符号 32 位值（如 4294967292），统一按低 32 位截断。
	p := int32(uint32(int64(pdfNumOr(d.resolve(encDict["P"]), 0))))
	id0 := pdfFirstID(trailer, d)
	o := pdfStringBytes(d.resolve(encDict["O"]))
	u := pdfStringBytes(d.resolve(encDict["U"]))
	if v == 5 {
		return buildPDFEncryptionV5(encDict, v, r, o, u, d, password)
	}
	if v < 1 || v > 4 || r < 2 || r > 4 {
		return nil, fmt.Errorf("加密 PDF 的版本不受支持（V=%d R=%d）", v, r)
	}
	lengthBits := int(pdfNumOr(d.resolve(encDict["Length"]), 40))
	method := pdfCryptRC4
	keyLen := lengthBits / 8
	if v == 4 {
		m, kl, err := pdfCryptFilterMethod(encDict, d, "StmF")
		if err != nil {
			return nil, err
		}
		method = m
		if kl > 0 {
			keyLen = kl
		}
	}
	if r == 2 {
		keyLen = 5
		method = pdfCryptRC4
	}
	if keyLen < 5 || keyLen > 16 {
		return nil, fmt.Errorf("加密 PDF 的密钥长度不受支持（%d 字节）", keyLen)
	}
	if method == pdfCryptAES128 || method == pdfCryptAES256 {
		keyLen = 16
	}
	if len(o) < 32 {
		return nil, errors.New("加密 PDF 的 O 字段长度非法")
	}
	key := pdfLegacyFileKey(pdfPadPassword(password), o[:32], p, id0, r, keyLen, encryptMetadata)
	if pdfValidateUserPassword(key, u, id0, r) {
		return &pdfEncryption{v: v, r: r, key: key, stmMethod: method}, nil
	}
	if password == "" {
		return nil, errors.New("该 PDF 已加密且需要打开密码，请先用查看器解密或另存后再读取")
	}
	if recovered := pdfLegacyRecoverUserPad(o[:32], password, r, keyLen); recovered != nil {
		key = pdfLegacyFileKey(recovered, o[:32], p, id0, r, keyLen, encryptMetadata)
		if pdfValidateUserPassword(key, u, id0, r) {
			return &pdfEncryption{v: v, r: r, key: key, stmMethod: method}, nil
		}
	}
	return nil, errors.New("PDF 打开密码不正确")
}

func buildPDFEncryptionV5(encDict pdfDict, v, r int, o, u []byte, d *pdfDoc, password string) (*pdfEncryption, error) {
	if r != 5 && r != 6 {
		return nil, fmt.Errorf("加密 PDF 的 AES-256 版本不受支持（R=%d）", r)
	}
	if len(u) < 48 {
		return nil, errors.New("加密 PDF 的 U 字段长度非法")
	}
	pw := []byte(password)
	tryUser := bytes.Equal(pdfV5Hash(pw, u[32:40], nil, r), u[:32])
	var ikey, wrapped []byte
	if tryUser {
		ikey = pdfV5Hash(pw, u[40:48], nil, r)
		wrapped = pdfStringBytes(d.resolve(encDict["UE"]))
	} else {
		if password == "" {
			return nil, errors.New("该 PDF 已加密且需要打开密码，请先用查看器解密或另存后再读取")
		}
		if len(o) < 48 {
			return nil, errors.New("PDF 打开密码不正确")
		}
		if !bytes.Equal(pdfV5Hash(pw, o[32:40], u[:48], r), o[:32]) {
			return nil, errors.New("PDF 打开密码不正确")
		}
		ikey = pdfV5Hash(pw, o[40:48], u[:48], r)
		wrapped = pdfStringBytes(d.resolve(encDict["OE"]))
	}
	if len(wrapped) < 32 {
		return nil, errors.New("加密 PDF 的密钥密文字段缺失")
	}
	key, err := aesCBCDecryptNoPad(ikey, make([]byte, 16), wrapped[:32])
	if err != nil || len(key) != 32 {
		return nil, errors.New("加密 PDF 的密钥解包失败")
	}
	m, _, err := pdfCryptFilterMethod(encDict, d, "StmF")
	if err != nil {
		return nil, err
	}
	return &pdfEncryption{v: v, r: r, key: key, stmMethod: m}, nil
}

func pdfV5Hash(pw, salt, userKey []byte, r int) []byte {
	if r == 5 {
		h := sha256.New()
		h.Write(pw)
		h.Write(salt)
		h.Write(userKey)
		return h.Sum(nil)
	}
	return pdfR6Hash(pw, salt, userKey)
}

func pdfPadPassword(password string) []byte {
	b := []byte(password)
	if len(b) > 32 {
		b = b[:32]
	}
	out := make([]byte, 32)
	copy(out, b)
	copy(out[len(b):], pdfPasswordPadding[:32-len(b)])
	return out
}

func pdfCryptFilterMethod(encDict pdfDict, d *pdfDoc, key string) (pdfCryptMethod, int, error) {
	name := pdfNameOf(d.resolve(encDict[key]))
	if name == "" || name == "Identity" {
		return pdfCryptNone, 0, nil
	}
	cf := d.dict(encDict["CF"])
	fd := d.dict(cf[name])
	if fd == nil {
		return pdfCryptNone, 0, fmt.Errorf("加密 PDF 缺少密码过滤器 %s", name)
	}
	switch cfm := pdfNameOf(d.resolve(fd["CFM"])); cfm {
	case "AESV2":
		return pdfCryptAES128, 16, nil
	case "AESV3":
		return pdfCryptAES256, 32, nil
	case "V2":
		n := 0
		if l, ok := pdfNumOf(d.resolve(fd["Length"])); ok {
			n = int(l)
			if n > 16 {
				n /= 8
			}
		}
		return pdfCryptRC4, n, nil
	case "None", "":
		return pdfCryptNone, 0, nil
	default:
		return 0, 0, fmt.Errorf("不支持的密码过滤器算法 %q", cfm)
	}
}

func pdfFirstID(trailer pdfDict, d *pdfDoc) []byte {
	arr, ok := d.resolve(trailer["ID"]).(pdfArray)
	if !ok || len(arr) == 0 {
		return nil
	}
	if s, ok := d.resolve(arr[0]).(pdfString); ok {
		return []byte(s)
	}
	return nil
}

func pdfStringBytes(v pdfValue) []byte {
	if s, ok := v.(pdfString); ok {
		return []byte(s)
	}
	return nil
}

func pdfNumOr(v pdfValue, def float64) float64 {
	if n, ok := pdfNumOf(v); ok {
		return n
	}
	return def
}

func pdfLegacyFileKey(userPad, o []byte, p int32, id0 []byte, r, keyLen int, encryptMetadata bool) []byte {
	h := md5.New()
	h.Write(userPad)
	h.Write(o)
	var pb [4]byte
	binary.LittleEndian.PutUint32(pb[:], uint32(p))
	h.Write(pb[:])
	h.Write(id0)
	if r >= 4 && !encryptMetadata {
		h.Write([]byte{0xFF, 0xFF, 0xFF, 0xFF})
	}
	digest := h.Sum(nil)
	if r >= 3 {
		for i := 0; i < 50; i++ {
			sum := md5.Sum(digest[:keyLen])
			digest = sum[:]
		}
	}
	key := make([]byte, keyLen)
	copy(key, digest[:keyLen])
	return key
}

// pdfLegacyRecoverUserPad 用 owner 密码从 O 字段恢复用户填充串（R2–R4）。
func pdfLegacyRecoverUserPad(o []byte, password string, r, keyLen int) []byte {
	h := md5.Sum(pdfPadPassword(password))
	digest := h[:]
	if r >= 3 {
		for i := 0; i < 50; i++ {
			sum := md5.Sum(digest[:keyLen])
			digest = sum[:]
		}
	}
	key := make([]byte, keyLen)
	copy(key, digest[:keyLen])
	data := make([]byte, 32)
	copy(data, o[:32])
	if r == 2 {
		c, err := rc4.NewCipher(key)
		if err != nil {
			return nil
		}
		c.XORKeyStream(data, data)
		return data
	}
	for i := 19; i >= 0; i-- {
		k := make([]byte, len(key))
		for j := range key {
			k[j] = key[j] ^ byte(i)
		}
		c, err := rc4.NewCipher(k)
		if err != nil {
			return nil
		}
		c.XORKeyStream(data, data)
	}
	return data
}

func pdfValidateUserPassword(key, u, id0 []byte, r int) bool {
	if r == 2 {
		if len(u) < 32 {
			return false
		}
		out := make([]byte, 32)
		c, err := rc4.NewCipher(key)
		if err != nil {
			return false
		}
		c.XORKeyStream(out, pdfPasswordPadding)
		return bytes.Equal(out, u[:32])
	}
	if len(u) < 16 {
		return false
	}
	h := md5.New()
	h.Write(pdfPasswordPadding)
	h.Write(id0)
	out := make([]byte, 16)
	c, err := rc4.NewCipher(key)
	if err != nil {
		return false
	}
	c.XORKeyStream(out, h.Sum(nil))
	for i := 1; i < 20; i++ {
		k := make([]byte, len(key))
		for j := range key {
			k[j] = key[j] ^ byte(i)
		}
		c, err := rc4.NewCipher(k)
		if err != nil {
			return false
		}
		c.XORKeyStream(out, out)
	}
	return bytes.Equal(out[:16], u[:16])
}

// pdfR6Hash 实现 ISO 32000-2 Algorithm 2.B（R=6 的密码哈希）。pw 为空表示空口令。
func pdfR6Hash(pw, salt, userKey []byte) []byte {
	h := sha256.New()
	h.Write(pw)
	h.Write(salt)
	h.Write(userKey)
	k := h.Sum(nil)
	round := 0
	for {
		k1 := make([]byte, 0, 64*(len(pw)+len(k)+len(userKey)))
		for i := 0; i < 64; i++ {
			k1 = append(k1, pw...)
			k1 = append(k1, k...)
			k1 = append(k1, userKey...)
		}
		block, err := aes.NewCipher(k[:16])
		if err != nil {
			return nil
		}
		e := make([]byte, len(k1))
		cipher.NewCBCEncrypter(block, k[16:32]).CryptBlocks(e, k1)
		mod := 0
		for _, b := range e[:16] {
			mod = (mod*256 + int(b)) % 3
		}
		switch mod {
		case 0:
			s := sha256.Sum256(e)
			k = append([]byte(nil), s[:]...)
		case 1:
			s := sha512.Sum384(e)
			k = append([]byte(nil), s[:]...)
		default:
			s := sha512.Sum512(e)
			k = append([]byte(nil), s[:]...)
		}
		round++
		if round >= 64 && int(e[len(e)-1]) <= round-32 {
			break
		}
		if round > 4096 {
			return nil
		}
	}
	out := make([]byte, 32)
	copy(out, k[:32])
	return out
}

func aesCBCDecryptNoPad(key, iv, ct []byte) ([]byte, error) {
	if len(ct)%16 != 0 {
		return nil, errors.New("AES 块长度非法")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(ct))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, ct)
	return out, nil
}

func decryptPDFAES(key, data []byte) ([]byte, error) {
	if len(data) < 32 || (len(data)-16)%16 != 0 {
		return nil, errors.New("AES 加密流长度非法")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	ct := data[16:]
	out := make([]byte, len(ct))
	cipher.NewCBCDecrypter(block, data[:16]).CryptBlocks(out, ct)
	pad := int(out[len(out)-1])
	if pad < 1 || pad > 16 || pad > len(out) {
		return nil, errors.New("AES 填充非法")
	}
	for _, b := range out[len(out)-pad:] {
		if int(b) != pad {
			return nil, errors.New("AES 填充非法")
		}
	}
	return out[:len(out)-pad], nil
}

func (e *pdfEncryption) decryptStream(objNum, gen int, data []byte) ([]byte, error) {
	if e == nil || e.stmMethod == pdfCryptNone || objNum == e.encryptObjNum {
		return data, nil
	}
	switch e.stmMethod {
	case pdfCryptRC4:
		c, err := rc4.NewCipher(e.objectKey(objNum, gen, false))
		if err != nil {
			return nil, err
		}
		out := make([]byte, len(data))
		c.XORKeyStream(out, data)
		return out, nil
	case pdfCryptAES128:
		return decryptPDFAES(e.objectKey(objNum, gen, true), data)
	case pdfCryptAES256:
		return decryptPDFAES(e.key, data)
	}
	return data, nil
}

func (e *pdfEncryption) objectKey(objNum, gen int, aes bool) []byte {
	if e.v >= 5 {
		return e.key
	}
	h := md5.New()
	h.Write(e.key)
	h.Write([]byte{byte(objNum), byte(objNum >> 8), byte(objNum >> 16), byte(gen), byte(gen >> 8)})
	if aes {
		h.Write([]byte("sAlT"))
	}
	sum := h.Sum(nil)
	n := len(e.key) + 5
	if n > 16 {
		n = 16
	}
	return sum[:n]
}

// decodeStream 按文档加密状态先解密再解压缩；未加密或解密失败返回 nil。
func (d *pdfDoc) decodeStream(s pdfStream) []byte {
	data := s.Data
	if d.enc != nil && s.ObjNum > 0 {
		dec, err := d.enc.decryptStream(s.ObjNum, s.ObjGen, data)
		if err != nil {
			return nil
		}
		data = dec
	}
	return decodePDFStream(pdfStream{Dict: s.Dict, Data: data})
}
